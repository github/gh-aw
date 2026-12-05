// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { collectLspDocumentSymbols } = require("./lsp_client.cjs");

const MAX_FILE_BYTES = 128 * 1024;
const MAX_SNAPSHOT_BYTES = 8 * 1024 * 1024;
const MAX_SNAPSHOT_FILES = 2000;
const MAX_INDEXED_FILES = 32;
const MAX_SYMBOLS = 500;
const PAGE_SIZE = 50;
const MAX_PATH_LENGTH = 512;
const MAX_REQUEST_BYTES = 16 * 1024;
const PROTOCOLS = ["2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"];
const LANGUAGES = new Set(["typescript", "typescriptreact", "javascript", "javascriptreact"]);
const ID_PATTERN = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/u;
const TS_ROOT = "/typescript/node_modules";

class ToolError extends Error {}

/** @param {unknown} value @returns {value is Record<string, unknown>} */
function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** @param {unknown} value @returns {value is string} */
function isSourcePath(value) {
  return (
    typeof value === "string" &&
    value.length > 0 &&
    value.length <= MAX_PATH_LENGTH &&
    !/[\x00-\x1f\x7f\\:]/u.test(value) &&
    value.split("/").every(part => part && !part.startsWith(".") && !["node_modules", "vendor"].includes(part.toLowerCase()))
  );
}

const tools = [
  {
    name: "list_symbols",
    description: "List document symbols and opaque IDs in a tracked TypeScript or JavaScript file from the start-of-session snapshot.",
    inputSchema: {
      type: "object",
      properties: { path: { type: "string", maxLength: MAX_PATH_LENGTH, description: "Path relative to the primary checkout" }, offset: { type: "integer", minimum: 0, maximum: MAX_SYMBOLS } },
      required: ["path"],
      additionalProperties: false,
    },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
  {
    name: "get_symbol",
    description: "Resolve a previously issued symbol ID to its location in the session snapshot.",
    inputSchema: {
      type: "object",
      properties: { id: { type: "string", pattern: ID_PATTERN.source } },
      required: ["id"],
      additionalProperties: false,
    },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
];

/** @typedef {{path: string, languageId: string, text: string}} Source */
/** @typedef {{id: string, path: string, name: string, kind: number, range: import("./lsp_client.cjs").Range, selectionRange: import("./lsp_client.cjs").Range, parent_id?: string}} SymbolEntry */

/** @param {unknown} snapshot */
function readSources(snapshot) {
  if (!Array.isArray(snapshot) || snapshot.length > MAX_SNAPSHOT_FILES) throw new Error("Invalid source snapshot");
  /** @type {Map<string, Source>} */
  const sources = new Map();
  for (const source of snapshot) {
    if (
      !isRecord(source) ||
      !isSourcePath(source.path) ||
      typeof source.languageId !== "string" ||
      !LANGUAGES.has(source.languageId) ||
      typeof source.text !== "string" ||
      Buffer.byteLength(source.text) > MAX_FILE_BYTES ||
      source.text.includes("\0") ||
      sources.has(source.path)
    ) {
      throw new Error("Invalid source in snapshot");
    }
    sources.set(source.path, { path: source.path, languageId: source.languageId, text: source.text });
  }
  return sources;
}

/** @param {Source} source */
function documentSymbols(source, toolRoot = TS_ROOT, scratch = "/tmp") {
  return collectLspDocumentSymbols({
    command: `${toolRoot}/.bin/typescript-language-server`,
    args: ["--stdio"],
    cwd: scratch,
    env: { HOME: scratch, TMPDIR: scratch, PATH: `${path.dirname(process.execPath)}:/usr/local/bin:/usr/bin:/bin` },
    uri: `file:///virtual/document${path.posix.extname(source.path).toLowerCase()}`,
    languageId: source.languageId,
    text: source.text,
    initializationOptions: {
      disableAutomaticTypingAcquisition: true,
      tsserver: { path: `${toolRoot}/typescript/lib/tsserver.js` },
    },
  });
}

/** @param {Source} source @param {Awaited<ReturnType<typeof documentSymbols>>} symbols */
function indexSymbols(source, symbols) {
  /** @type {SymbolEntry[]} */
  const entries = [];
  const lines = source.text.split(/\r\n|\r|\n/u);
  let truncated = false;
  /** @param {import("./lsp_client.cjs").Position} point */
  const inDocument = ({ line, character }) => line < lines.length && character <= lines[line].length;

  /** @param {typeof symbols} items @param {string} [parentID] */
  function visit(items, parentID) {
    for (const item of items) {
      if (entries.length >= MAX_SYMBOLS) {
        truncated = true;
        return;
      }
      const range = "location" in item ? item.location.range : item.range;
      const selectionRange = "location" in item ? range : item.selectionRange;
      if (!inDocument(range.start) || !inDocument(range.end)) continue;
      const id = randomUUID();
      entries.push({ id, path: source.path, name: item.name.slice(0, 256), kind: item.kind, range, selectionRange, ...(parentID ? { parent_id: parentID } : {}) });
      if ("children" in item && item.children) visit(item.children, id);
    }
  }

  visit(symbols);
  return { entries, truncated };
}

/** @param {unknown} snapshot */
function createSymbolSession(snapshot, collect = documentSymbols) {
  const sources = readSources(snapshot);
  /** @type {Map<string, Awaited<ReturnType<typeof indexSymbols>>>} */
  const indexed = new Map();
  /** @type {Map<string, SymbolEntry>} */
  const ids = new Map();
  let attempts = 0;

  /** @param {string} name @param {unknown} args */
  return async function call(name, args) {
    if (!isRecord(args)) throw new ToolError("Tool arguments must be an object");
    if (name === "get_symbol") {
      if (Object.keys(args).length !== 1 || typeof args.id !== "string" || !ID_PATTERN.test(args.id)) throw new ToolError("Expected a symbol ID from list_symbols");
      const symbol = ids.get(args.id);
      if (!symbol) throw new ToolError("Unknown or stale symbol ID; call list_symbols again");
      return { symbol };
    }
    if (name !== "list_symbols") throw new ToolError("Unknown LSP tool");
    const offset = args.offset === undefined ? 0 : args.offset;
    if (Object.keys(args).some(key => key !== "path" && key !== "offset") || !isSourcePath(args.path) || typeof offset !== "number" || !Number.isInteger(offset) || offset < 0 || offset > MAX_SYMBOLS) {
      throw new ToolError("Expected a checkout-relative source path and an optional valid offset");
    }
    const source = sources.get(args.path);
    if (!source) throw new ToolError("File is not available in the LSP source snapshot");
    let record = indexed.get(source.path);
    if (!record) {
      if (attempts >= MAX_INDEXED_FILES) throw new ToolError(`LSP session has reached its ${MAX_INDEXED_FILES}-request indexing limit`);
      attempts++;
      try {
        record = indexSymbols(source, await collect(source));
      } catch {
        throw new ToolError("Language server could not list document symbols");
      }
      indexed.set(source.path, record);
      for (const entry of record.entries) ids.set(entry.id, entry);
    }
    const next = offset + PAGE_SIZE;
    return { symbols: record.entries.slice(offset, next), next_offset: next < record.entries.length ? next : null, truncated: record.truncated };
  };
}

/** @param {ReturnType<typeof createSymbolSession>} call */
async function serve(call, input = process.stdin, output = process.stdout) {
  const decoder = new TextDecoder("utf-8", { fatal: true });
  /** @param {Buffer} line */
  async function dispatch(line) {
    /** @type {unknown} */
    let request;
    try {
      request = JSON.parse(decoder.decode(line));
    } catch {
      output.write('{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Invalid JSON"}}\n');
      return;
    }
    if (!isRecord(request) || request.jsonrpc !== "2.0" || typeof request.method !== "string" || (Object.hasOwn(request, "id") && !Number.isSafeInteger(request.id) && !(typeof request.id === "string" && request.id.length <= 128))) {
      output.write('{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"Invalid request"}}\n');
      return;
    }
    if (!Object.hasOwn(request, "id")) return;
    const reply = { jsonrpc: "2.0", id: request.id };
    let result;
    switch (request.method) {
      case "initialize": {
        const version = isRecord(request.params) ? request.params.protocolVersion : undefined;
        result = { protocolVersion: typeof version === "string" && PROTOCOLS.includes(version) ? version : PROTOCOLS.at(-1), serverInfo: { name: "lsp", version: "1.0.0" }, capabilities: { tools: {} } };
        break;
      }
      case "ping":
        result = {};
        break;
      case "tools/list":
        result = { tools };
        break;
      case "tools/call":
        try {
          if (!isRecord(request.params) || typeof request.params.name !== "string") throw new ToolError("Expected a tool name and arguments");
          const value = await call(request.params.name, request.params.arguments);
          result = { content: [{ type: "text", text: JSON.stringify(value) }] };
        } catch (error) {
          result = { isError: true, content: [{ type: "text", text: error instanceof ToolError ? error.message : "LSP symbol operation failed" }] };
        }
        break;
      default:
        output.write(JSON.stringify({ ...reply, error: { code: -32601, message: "Method not supported" } }) + "\n");
        return;
    }
    output.write(JSON.stringify({ ...reply, result }) + "\n");
  }

  let pending = Buffer.alloc(0);
  for await (const chunk of input) {
    const data = Buffer.from(chunk);
    let start = 0;
    for (let i = data.indexOf(10); i !== -1; i = data.indexOf(10, start)) {
      if (pending.length + i - start > MAX_REQUEST_BYTES) throw new Error("Oversized LSP MCP request");
      const line = Buffer.concat([pending, data.subarray(start, i)]);
      pending = Buffer.alloc(0);
      start = i + 1;
      if (line.length) await dispatch(line);
    }
    if (pending.length + data.length - start > MAX_REQUEST_BYTES) throw new Error("Oversized LSP MCP request");
    pending = Buffer.concat([pending, data.subarray(start)]);
  }
  if (pending.length) throw new Error("Incomplete LSP MCP request");
}

async function main() {
  const fd = fs.openSync("/snapshot.json", fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
  let snapshot;
  try {
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || stat.size > MAX_SNAPSHOT_BYTES) throw new Error("Invalid LSP snapshot");
    const bytes = Buffer.alloc(stat.size + 1);
    let size = 0;
    while (size < bytes.length) {
      const count = fs.readSync(fd, bytes, size, bytes.length - size, null);
      if (!count) break;
      size += count;
    }
    if (size !== stat.size) throw new Error("Invalid LSP snapshot size");
    snapshot = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(bytes.subarray(0, size)));
  } finally {
    fs.closeSync(fd);
  }
  return serve(createSymbolSession(snapshot));
}

if (require.main === module) {
  main().catch(() => {
    process.stderr.write("Read-only LSP MCP stopped: invalid source snapshot or MCP transport\n");
    process.exitCode = 1;
  });
}

module.exports = { createSymbolSession, documentSymbols, serve, isSourcePath, MAX_FILE_BYTES, MAX_SNAPSHOT_BYTES, MAX_SNAPSHOT_FILES };
