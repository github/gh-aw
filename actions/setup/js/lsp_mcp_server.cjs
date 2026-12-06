// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { fileURLToPath, pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");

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
const WORKSPACE_ROOT = "/workspace";
const MAX_WORKSPACE_FILE_BYTES = 1024 * 1024;
const MAX_WALK_ENTRIES = 50000;
const MAX_PROJECTS = 8;
const MAX_PROJECT_STARTS = 3;
const MAX_WORKSPACE_QUERIES = 128;
const MAX_QUERY_LENGTH = 256;
const PROJECT_LOAD_WAIT_MS = 20000;
// Stay well under the gateway's default 60-second tool timeout; slow work keeps running for a retry.
const CALL_DEADLINE_MS = 40000;
const STARTUP_RETRY = "LSP workspace server is still loading the project; retry shortly";
const QUERY_RETRY = "LSP workspace query is still running; retry shortly";
const MAX_SYMBOL_KIND = 26;
const EXTENSION_LANGUAGES = new Map([
  [".ts", "typescript"],
  [".mts", "typescript"],
  [".cts", "typescript"],
  [".tsx", "typescriptreact"],
  [".js", "javascript"],
  [".mjs", "javascript"],
  [".cjs", "javascript"],
  [".jsx", "javascriptreact"],
]);
const PROJECT_CONFIGS = ["tsconfig.json", "jsconfig.json"];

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
  {
    name: "find_symbol",
    description: "Search TypeScript and JavaScript symbols by name across the live primary checkout. Returns opaque IDs usable with get_symbol and find_references.",
    inputSchema: {
      type: "object",
      properties: {
        query: { type: "string", minLength: 1, maxLength: MAX_QUERY_LENGTH, description: "Symbol name or fuzzy name fragment" },
        path: { type: "string", maxLength: MAX_PATH_LENGTH, description: "Optional checkout-relative file or directory prefix" },
        kind: { type: "integer", minimum: 1, maximum: MAX_SYMBOL_KIND, description: "Optional LSP SymbolKind filter" },
        offset: { type: "integer", minimum: 0, maximum: MAX_SYMBOLS },
      },
      required: ["query"],
      additionalProperties: false,
    },
    annotations: { readOnlyHint: true, openWorldHint: false },
  },
  {
    name: "find_references",
    description: "List references to a symbol ID from list_symbols or find_symbol across the live primary checkout, excluding its declaration.",
    inputSchema: {
      type: "object",
      properties: { id: { type: "string", pattern: ID_PATTERN.source }, offset: { type: "integer", minimum: 0, maximum: MAX_SYMBOLS } },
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

/** @param {string} relative */
function languageOf(relative) {
  return EXTENSION_LANGUAGES.get(path.posix.extname(relative).toLowerCase());
}

/** @param {string} relative */
function isWorkspaceSource(relative) {
  return isSourcePath(relative) && languageOf(relative) !== undefined;
}

/**
 * Choose one source file per TypeScript/JavaScript project so the server loads each project.
 * The walk is breadth-first, bounded, and skips links, hidden, vendored, and dependency trees.
 * @param {string} workspace
 */
function findProjectAnchors(workspace) {
  /** @type {string[]} */
  const projectDirs = [];
  /** @type {string[]} */
  const sources = [];
  const queue = [""];
  let seen = 0;
  while (queue.length && seen < MAX_WALK_ENTRIES) {
    const dir = queue.shift() ?? "";
    let entries;
    try {
      entries = fs.readdirSync(path.join(workspace, dir), { withFileTypes: true });
    } catch {
      continue;
    }
    entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    for (const entry of entries) {
      if (++seen > MAX_WALK_ENTRIES) break;
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isSourcePath(relative)) continue;
      if (entry.isDirectory()) queue.push(relative);
      else if (entry.isFile() && PROJECT_CONFIGS.includes(entry.name) && !projectDirs.includes(dir)) projectDirs.push(dir);
      else if (entry.isFile() && languageOf(relative) && !/\.d\.[cm]?ts$/iu.test(relative)) sources.push(relative);
    }
  }
  /** @type {string[]} */
  const anchors = [];
  /** @param {string} source */
  const projectOf = source => projectDirs.filter(dir => !dir || source.startsWith(`${dir}/`)).reduce((a, b) => (b.length > a.length ? b : a), "");
  for (const dir of projectDirs) {
    const anchor = sources.find(source => projectOf(source) === dir);
    if (anchor && !anchors.includes(anchor)) anchors.push(anchor);
    if (anchors.length >= MAX_PROJECTS) break;
  }
  if (!anchors.length && sources.length) anchors.push(sources[0]);
  return anchors;
}

/** @param {string} workspace @param {string} relative @returns {string | undefined} */
function readWorkspaceFile(workspace, relative) {
  if (!isWorkspaceSource(relative)) return undefined;
  let fd;
  try {
    const real = fs.realpathSync(path.join(workspace, relative));
    if (!real.startsWith(fs.realpathSync(workspace) + path.sep)) return undefined;
    fd = fs.openSync(real, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || stat.size > MAX_WORKSPACE_FILE_BYTES) return undefined;
    const text = new TextDecoder("utf-8", { fatal: true }).decode(fs.readFileSync(fd));
    return text.includes("\0") ? undefined : text;
  } catch {
    return undefined;
  } finally {
    if (fd !== undefined) fs.closeSync(fd);
  }
}

/** @param {string} text */
function lineStarts(text) {
  const starts = [0];
  for (const match of text.matchAll(/\r\n|\r|\n/gu)) starts.push(/** @type {number} */ match.index + match[0].length);
  return starts;
}

/** @param {number[]} starts @param {string} text @param {import("./lsp_client.cjs").Position} point */
function offsetOf(starts, text, { line, character }) {
  if (line >= starts.length) return -1;
  const end = line + 1 < starts.length ? starts[line + 1] : text.length;
  const lineText = text.slice(starts[line], end).replace(/(?:\r\n|\r|\n)$/u, "");
  return character <= lineText.length ? starts[line] + character : -1;
}

/** @param {number[]} starts @param {number} offset */
function positionOf(starts, offset) {
  let line = 0;
  while (line + 1 < starts.length && starts[line + 1] <= offset) line++;
  return { line, character: offset - starts[line] };
}

/**
 * Open the live checkout as one long-lived TypeScript project server.
 * @param {string} workspace
 */
async function openTypeScriptProject(workspace = WORKSPACE_ROOT, toolRoot = TS_ROOT, scratch = "/tmp") {
  const anchors = findProjectAnchors(workspace);
  if (!anchors.length) throw new Error("No TypeScript or JavaScript sources in the workspace");
  const project = await openLspProject({
    command: `${toolRoot}/.bin/typescript-language-server`,
    args: ["--stdio"],
    cwd: scratch,
    env: { HOME: scratch, TMPDIR: scratch, PATH: `${path.dirname(process.execPath)}:/usr/local/bin:/usr/bin:/bin` },
    rootUri: pathToFileURL(workspace).href,
    initializationOptions: {
      disableAutomaticTypingAcquisition: true,
      tsserver: { path: `${toolRoot}/typescript/lib/tsserver.js` },
    },
  });
  return { project, anchors };
}

/** @typedef {Awaited<ReturnType<typeof openTypeScriptProject>>} ProjectState */

/**
 * @param {unknown} snapshot
 * @param {{workspace?: string, openProject?: (workspace: string) => Promise<ProjectState>, callDeadlineMs?: number}} [options]
 */
function createSymbolSession(snapshot, collect = documentSymbols, options = {}) {
  const { workspace = WORKSPACE_ROOT, openProject = openTypeScriptProject, callDeadlineMs = CALL_DEADLINE_MS } = options;
  const sources = readSources(snapshot);
  /** @type {Map<string, Awaited<ReturnType<typeof indexSymbols>>>} */
  const indexed = new Map();
  /** @type {Map<string, SymbolEntry>} */
  const ids = new Map();
  let attempts = 0;
  /** @type {Map<string, Promise<{entries: SymbolEntry[], truncated: boolean}>>} */
  const found = new Map();
  /** @type {Map<string, Promise<{entries: {path: string, range: import("./lsp_client.cjs").Range}[], truncated: boolean}>>} */
  const referenced = new Map();
  let loading = false;
  /** @type {Promise<ProjectState> | undefined} */
  let projectState;
  let launches = 0;
  let queries = 0;
  /** @type {Set<string>} */
  const opened = new Set();

  /** @param {string} relative */
  const uriOf = relative => pathToFileURL(path.join(workspace, relative)).href;

  /** @param {string} uri @returns {string | undefined} */
  function pathOf(uri) {
    let absolute;
    try {
      absolute = fileURLToPath(uri);
    } catch {
      return undefined;
    }
    const relative = path.relative(workspace, absolute).split(path.sep).join("/");
    return !path.isAbsolute(relative) && isWorkspaceSource(relative) ? relative : undefined;
  }

  /** @param {string} relative */
  function documentOf(relative) {
    const text = readWorkspaceFile(workspace, relative);
    if (text === undefined) throw new ToolError("File is not available in the workspace");
    return { uri: uriOf(relative), languageId: languageOf(relative) ?? "typescript", text };
  }

  /** @param {ProjectState["project"]} project @param {string} relative */
  function refresh(project, relative) {
    const document = documentOf(relative);
    if (opened.has(document.uri)) project.change(document);
    else project.open(document);
    opened.add(document.uri);
    return document;
  }

  function startProject() {
    if (!projectState) {
      if (launches >= MAX_PROJECT_STARTS) throw new ToolError("LSP workspace server is unavailable for this session");
      launches++;
      loading = true;
      opened.clear();
      const pending = openProject(workspace).then(async state => {
        const uris = [];
        for (const anchor of state.anchors) {
          try {
            uris.push(refresh(state.project, anchor).uri);
          } catch {
            // An unreadable anchor only reduces project coverage.
          }
        }
        await Promise.all(uris.map(uri => state.project.analyzed(uri, PROJECT_LOAD_WAIT_MS)));
        return state;
      });
      pending.then(
        () => {
          if (projectState === pending) loading = false;
        },
        () => {
          if (projectState === pending) {
            projectState = undefined;
            loading = false;
          }
        }
      );
      projectState = pending;
    }
    return projectState;
  }

  /**
   * Shares one in-flight query per key and bounds how long a tool call waits for it, so slow
   * project loading returns a retryable error instead of hitting the gateway's tool timeout.
   * @template T
   * @param {Map<string, Promise<T>>} cache @param {string} key @param {() => Promise<T>} start
   * @returns {Promise<T>}
   */
  function bounded(cache, key, start) {
    let pending = cache.get(key);
    if (!pending) {
      const created = start();
      created.catch(() => {
        if (cache.get(key) === created) cache.delete(key);
      });
      cache.set(key, created);
      pending = created;
    }
    /** @type {ReturnType<typeof setTimeout> | undefined} */
    let timer;
    const deadline = new Promise((_, reject) => {
      timer = setTimeout(() => reject(new ToolError(loading ? STARTUP_RETRY : QUERY_RETRY)), callDeadlineMs);
    });
    return Promise.race([pending, deadline]).finally(() => clearTimeout(timer));
  }

  /**
   * @template T
   * @param {(state: ProjectState) => Promise<T>} run @param {string} failure
   */
  async function withProject(run, failure) {
    if (queries >= MAX_WORKSPACE_QUERIES) throw new ToolError(`LSP session has reached its ${MAX_WORKSPACE_QUERIES}-query workspace limit`);
    queries++;
    /** @type {ProjectState | undefined} */
    let state;
    try {
      state = await startProject();
      return await run(state);
    } catch (error) {
      if (state && !state.project.alive()) {
        projectState = undefined;
        await state.project.close();
      }
      throw error instanceof ToolError ? error : new ToolError(failure);
    }
  }

  /** @param {Map<string, string | undefined>} texts @param {string} relative */
  function cachedText(texts, relative) {
    if (!texts.has(relative)) texts.set(relative, readWorkspaceFile(workspace, relative));
    return texts.get(relative);
  }

  /** @param {Record<string, unknown>} args */
  async function findSymbol(args) {
    const { query, path: prefix, kind } = args;
    const offset = args.offset === undefined ? 0 : args.offset;
    if (
      Object.keys(args).some(key => !["query", "path", "kind", "offset"].includes(key)) ||
      typeof query !== "string" ||
      !query.trim() ||
      query.length > MAX_QUERY_LENGTH ||
      /[\x00-\x1f\x7f]/u.test(query) ||
      (prefix !== undefined && (typeof prefix !== "string" || !isSourcePath(prefix.replace(/\/$/u, "")))) ||
      (kind !== undefined && (typeof kind !== "number" || !Number.isInteger(kind) || kind < 1 || kind > MAX_SYMBOL_KIND)) ||
      typeof offset !== "number" ||
      !Number.isInteger(offset) ||
      offset < 0 ||
      offset > MAX_SYMBOLS
    ) {
      throw new ToolError("Expected a symbol query, optional checkout-relative path prefix, optional symbol kind, and an optional valid offset");
    }
    const scope = typeof prefix === "string" ? prefix.replace(/\/$/u, "") : undefined;
    const key = JSON.stringify([query, scope ?? null, kind ?? null]);
    const record = await bounded(found, key, async () => {
      const symbols = await withProject(async ({ project, anchors }) => {
        const results = [];
        // The server searches the projects of its most recently opened file, so visit each project in turn.
        for (const anchor of anchors) {
          refresh(project, anchor);
          results.push(...(await project.workspaceSymbols(query)));
        }
        return results;
      }, "Language server could not find workspace symbols");
      /** @type {SymbolEntry[]} */
      const entries = [];
      const seen = new Set();
      /** @type {Map<string, string | undefined>} */
      const texts = new Map();
      let truncated = false;
      for (const symbol of symbols) {
        const relative = pathOf(symbol.location.uri);
        if (!relative || (scope && relative !== scope && !relative.startsWith(`${scope}/`)) || (kind !== undefined && symbol.kind !== kind)) continue;
        const { range } = symbol.location;
        const identity = JSON.stringify([relative, range, symbol.name, symbol.kind]);
        if (seen.has(identity)) continue;
        const text = cachedText(texts, relative);
        if (text === undefined) continue;
        const starts = lineStarts(text);
        const start = offsetOf(starts, text, range.start);
        const end = offsetOf(starts, text, range.end);
        if (start < 0 || end < start) continue;
        if (entries.length >= MAX_SYMBOLS) {
          truncated = true;
          break;
        }
        seen.add(identity);
        const escaped = symbol.name.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");
        const match = symbol.name ? new RegExp(`(?<![\\p{L}\\p{N}_$])${escaped}(?![\\p{L}\\p{N}_$])`, "u").exec(text.slice(start, end)) : null;
        const name = match ? match.index : -1;
        const selectionRange = name < 0 ? range : { start: positionOf(starts, start + name), end: positionOf(starts, start + name + symbol.name.length) };
        const entry = { id: randomUUID(), path: relative, name: symbol.name.slice(0, 256), kind: symbol.kind, range, selectionRange };
        entries.push(entry);
        ids.set(entry.id, entry);
      }
      return { entries, truncated };
    });
    const next = offset + PAGE_SIZE;
    return { symbols: record.entries.slice(offset, next), next_offset: next < record.entries.length ? next : null, truncated: record.truncated };
  }

  /** @param {Record<string, unknown>} args */
  async function findReferences(args) {
    const offset = args.offset === undefined ? 0 : args.offset;
    if (Object.keys(args).some(key => key !== "id" && key !== "offset") || typeof args.id !== "string" || !ID_PATTERN.test(args.id) || typeof offset !== "number" || !Number.isInteger(offset) || offset < 0 || offset > MAX_SYMBOLS) {
      throw new ToolError("Expected a symbol ID from list_symbols or find_symbol and an optional valid offset");
    }
    const symbol = ids.get(args.id);
    if (!symbol) throw new ToolError("Unknown or stale symbol ID; call list_symbols or find_symbol again");
    const record = await bounded(referenced, symbol.id, async () => {
      const locations = await withProject(async ({ project, anchors }) => {
        const loaded = opened.has(uriOf(symbol.path));
        const document = refresh(project, symbol.path);
        try {
          // A newly opened file may belong to a project the server has not loaded yet.
          if (!loaded) await project.analyzed(document.uri, PROJECT_LOAD_WAIT_MS);
          return await project.references(document.uri, symbol.selectionRange.start);
        } finally {
          if (!anchors.includes(symbol.path) && project.alive()) {
            project.closeDocument(document.uri);
            opened.delete(document.uri);
          }
        }
      }, "Language server could not find references");
      /** @type {{path: string, range: import("./lsp_client.cjs").Range}[]} */
      const entries = [];
      const seen = new Set();
      /** @type {Map<string, string | undefined>} */
      const texts = new Map();
      let truncated = false;
      for (const { uri, range } of locations) {
        const relative = pathOf(uri);
        if (!relative) continue;
        const identity = JSON.stringify([relative, range]);
        if (seen.has(identity)) continue;
        const text = cachedText(texts, relative);
        if (text === undefined) continue;
        const starts = lineStarts(text);
        if (offsetOf(starts, text, range.start) < 0 || offsetOf(starts, text, range.end) < 0) continue;
        if (entries.length >= MAX_SYMBOLS) {
          truncated = true;
          break;
        }
        seen.add(identity);
        entries.push({ path: relative, range });
      }
      entries.sort((a, b) => (a.path < b.path ? -1 : a.path > b.path ? 1 : a.range.start.line - b.range.start.line || a.range.start.character - b.range.start.character));
      return { entries, truncated };
    });
    const next = offset + PAGE_SIZE;
    return { references: record.entries.slice(offset, next), next_offset: next < record.entries.length ? next : null, truncated: record.truncated };
  }

  /** @param {string} name @param {unknown} args */
  async function call(name, args) {
    if (!isRecord(args)) throw new ToolError("Tool arguments must be an object");
    if (name === "find_symbol") return findSymbol(args);
    if (name === "find_references") return findReferences(args);
    if (name === "get_symbol") {
      if (Object.keys(args).length !== 1 || typeof args.id !== "string" || !ID_PATTERN.test(args.id)) throw new ToolError("Expected a symbol ID from list_symbols or find_symbol");
      const symbol = ids.get(args.id);
      if (!symbol) throw new ToolError("Unknown or stale symbol ID; call list_symbols or find_symbol again");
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
  }

  /** Start the workspace server without waiting so it preloads while the agent starts. */
  call.warm = () => {
    try {
      startProject().catch(() => {});
    } catch {
      // The first tool call reports the unavailable server.
    }
  };
  call.close = async () => {
    const pending = projectState;
    projectState = undefined;
    if (pending) await pending.then(state => state.project.close()).catch(() => {});
  };
  return call;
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
  const session = createSymbolSession(snapshot);
  session.warm();
  try {
    await serve(session);
  } finally {
    await session.close();
  }
}

if (require.main === module) {
  main().catch(() => {
    process.stderr.write("Read-only LSP MCP stopped: invalid source snapshot or MCP transport\n");
    process.exitCode = 1;
  });
}

module.exports = { createSymbolSession, documentSymbols, findProjectAnchors, openTypeScriptProject, serve, isSourcePath, MAX_FILE_BYTES, MAX_SNAPSHOT_BYTES, MAX_SNAPSHOT_FILES };
