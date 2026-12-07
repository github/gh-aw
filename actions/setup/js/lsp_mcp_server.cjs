// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { randomUUID } = require("node:crypto");
const { fileURLToPath, pathToFileURL } = require("node:url");
const { emitLspDiagnostic } = require("./lsp_client.cjs");
const { RefactorError, refactorTool, validateArguments, captureWorkspace, computeEdit, applyWorkspaceEdit, offsetOf: refactorOffset } = require("./lsp_refactor.cjs");
const { LspMcpUnavailableError, isRecord, isSourcePath, MAX_PATH_LENGTH, LSP_WARMUP_ID, LSP_STALE_ID, LSP_INITIALIZING } = require("./lsp_mcp_common.cjs");

const MAX_FILE_BYTES = 128 * 1024;
const MAX_SNAPSHOT_BYTES = 8 * 1024 * 1024;
const MAX_SNAPSHOT_FILES = 2000;
const MAX_INDEXED_FILES = 32;
const MAX_SYMBOLS = 500;
const PAGE_SIZE = 50;
const MAX_REQUEST_BYTES = 16 * 1024;
const PROTOCOLS = ["2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"];
const ID_PATTERN = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/u;
const WORKSPACE_ROOT = "/workspace";
const MAX_WORKSPACE_FILE_BYTES = 1024 * 1024;
const MAX_PROJECT_STARTS = 3;
const MAX_WORKSPACE_QUERIES = 128;
const MAX_QUERY_LENGTH = 256;
const PROJECT_LOAD_WAIT_MS = 20000;
// Stay well under the gateway's default 60-second tool timeout; slow work keeps running for a retry.
const CALL_DEADLINE_MS = 40000;
const QUERY_RETRY = "LSP workspace query is still running; retry shortly";
const MAX_SYMBOL_KIND = 26;

/**
 * @typedef {{
 *   action: "rename",
 *   path: string,
 *   position: import("./lsp_client.cjs").Position,
 *   new_name: string,
 *   range?: never,
 *   destination?: never,
 *   kind?: never
 * } | {
 *   action: "move",
 *   path: string,
 *   range: import("./lsp_client.cjs").Range,
 *   destination: string,
 *   position?: never,
 *   new_name?: never,
 *   kind?: never
 * } | {
 *   action: "extract",
 *   path: string,
 *   range: import("./lsp_client.cjs").Range,
 *   kind: "function" | "method" | "variable" | "constant",
 *   position?: never,
 *   new_name?: never,
 *   destination?: never
 * }} RefactorArguments
 */

/** @type {(args: Record<string, unknown>) => asserts args is RefactorArguments} */
const assertRefactorArguments = args => validateArguments(args);

/**
 * Built-in backends, selected by the compiler through fixed entrypoint arguments. Each module is
 * loaded only when enabled, so a backend's trusted tool mount is needed only for enabled languages.
 * @type {Record<string, () => import("./lsp_mcp_common.cjs").LspMcpBackend>}
 */
const BACKENDS = {
  csharp: () => require("./lsp_mcp_csharp.cjs").backend,
  go: () => require("./lsp_mcp_go.cjs").backend,
  java: () => require("./lsp_mcp_java.cjs").backend,
  markdown: () => require("./lsp_mcp_markdown.cjs").backend,
  python: () => require("./lsp_mcp_python.cjs").backend,
  rust: () => require("./lsp_mcp_rust.cjs").backend,
  typescript: () => require("./lsp_mcp_typescript.cjs").backend,
  yaml: () => require("./lsp_mcp_yaml.cjs").backend,
};

/** @param {string[]} names */
function loadBackends(names) {
  const selected = names.length ? names : ["typescript"];
  if (new Set(selected).size !== selected.length || selected.some(name => !Object.hasOwn(BACKENDS, name))) throw new Error("Unknown LSP MCP backend");
  return selected.map(name => BACKENDS[name]());
}

class ToolError extends Error {}

const tools = [
  {
    name: "list_symbols",
    description: "List document symbols and opaque IDs in a tracked source file from the start-of-session snapshot.",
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
    description: "Search symbols by name across the live primary checkout in every enabled language. Returns opaque IDs usable with get_symbol and find_references.",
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
  refactorTool,
];

/** @typedef {import("./lsp_mcp_common.cjs").Source} Source */
/** @typedef {import("./lsp_mcp_common.cjs").LspMcpBackend} LspMcpBackend */
/** @typedef {import("./lsp_mcp_common.cjs").ProjectState} ProjectState */
/** @typedef {import("./lsp_mcp_common.cjs").LspProject} LspProject */
/** @typedef {{id: string, path: string, name: string, kind: number, range: import("./lsp_client.cjs").Range, selectionRange: import("./lsp_client.cjs").Range, parent_id?: string}} SymbolEntry */
/** @template T @typedef {{pending: Promise<T>, delivered: boolean}} CachedQuery */

/** @param {unknown} snapshot @param {Set<string>} languages */
function readSources(snapshot, languages) {
  if (!Array.isArray(snapshot) || snapshot.length > MAX_SNAPSHOT_FILES) throw new Error("Invalid source snapshot");
  /** @type {Map<string, Source>} */
  const sources = new Map();
  for (const source of snapshot) {
    if (
      !isRecord(source) ||
      !isSourcePath(source.path) ||
      typeof source.languageId !== "string" ||
      !languages.has(source.languageId) ||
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

/** @param {Source} source @param {any[]} symbols */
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

/** @param {string} workspace @param {string} relative @returns {string | undefined} */
function readWorkspaceFile(workspace, relative) {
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
 * @typedef {{
 *   workspace?: string,
 *   backends?: LspMcpBackend[],
 *   openProject?: (workspace: string, backend: LspMcpBackend) => Promise<ProjectState>,
 *   callDeadlineMs?: number,
 *   protectedFiles?: string[],
 *   protectedPrefixes?: string[],
 *   mutationsAllowed?: boolean,
 * }} SessionOptions
 */

/**
 * Serve symbol tools and guarded semantic refactoring over language backends. Snapshot listing routes by file
 * extension; workspace search fans out to every backend; references route to the symbol's backend.
 * @param {unknown} snapshot
 * @param {(source: Source) => Promise<any[]>} [collect] Overrides each backend's snapshot document symbols.
 * @param {SessionOptions} [options]
 */
function createSymbolSession(snapshot, collect, options = {}) {
  const {
    workspace = WORKSPACE_ROOT,
    backends = [BACKENDS.typescript()],
    openProject = (root, backend) => backend.openProject(root),
    callDeadlineMs = CALL_DEADLINE_MS,
    protectedFiles = ["AGENTS.md", "README.md", "CODEOWNERS"],
    protectedPrefixes = [],
    mutationsAllowed = true,
  } = options;
  /** @type {Map<string, {backend: LspMcpBackend, languageId: string}>} */
  const languages = new Map();
  for (const backend of backends) {
    for (const [extension, languageId] of Object.entries(backend.extensions)) {
      if (languages.has(extension.toLowerCase())) throw new Error("Overlapping LSP MCP backend extensions");
      languages.set(extension.toLowerCase(), { backend, languageId });
    }
  }
  const sources = readSources(snapshot, new Set([...languages.values()].map(language => language.languageId)));
  /** @type {Map<string, ReturnType<typeof indexSymbols>>} */
  const indexed = new Map();
  /** @type {Map<string, SymbolEntry>} */
  const ids = new Map();
  let attempts = 0;
  /** @type {Map<string, CachedQuery<{entries: SymbolEntry[], truncated: boolean}>>} */
  const found = new Map();
  /** @type {Map<string, CachedQuery<{entries: {path: string, range: import("./lsp_client.cjs").Range}[], truncated: boolean}>>} */
  const referenced = new Map();
  let queries = 0;
  /** @typedef {{pending?: Promise<void>, current?: ProjectState, failure?: Error, launches: number, opened: Set<string>}} ProjectSlot */
  /** @type {Map<LspMcpBackend, ProjectSlot>} */
  const projects = new Map(backends.map(backend => [backend, { launches: 0, opened: new Set() }]));
  let warming = false;

  /** @param {LspMcpBackend} backend @returns {ProjectSlot} */
  function slotOf(backend) {
    const slot = projects.get(backend);
    if (!slot) throw new ToolError("LSP workspace server is unavailable for this session");
    return slot;
  }

  /** @param {LspMcpBackend} backend @param {LspProject} project @param {string} uri */
  const ready = (backend, project, uri) => (backend.ready ? backend.ready(project, uri, PROJECT_LOAD_WAIT_MS) : project.analyzed(uri, PROJECT_LOAD_WAIT_MS));

  /** @param {LspMcpBackend} backend */
  const needsWorkspace = backend => backend.workspaceSymbols !== false || backend.references !== false;

  /** @param {string} relative */
  const languageOf = relative => languages.get(path.posix.extname(relative).toLowerCase());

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
    return !path.isAbsolute(relative) && isSourcePath(relative) && languageOf(relative) ? relative : undefined;
  }

  /** @param {string} relative */
  function readSource(relative) {
    return isSourcePath(relative) && languageOf(relative) ? readWorkspaceFile(workspace, relative) : undefined;
  }

  /** @param {LspMcpBackend} backend @param {ProjectState["project"]} project @param {string} relative */
  function refresh(backend, project, relative) {
    const language = languageOf(relative);
    const text = readSource(relative);
    if (!language || language.backend !== backend || text === undefined) throw new ToolError("File is not available in the workspace");
    const document = { uri: uriOf(relative), languageId: language.languageId, text };
    const { opened } = slotOf(backend);
    if (opened.has(document.uri)) project.change(document);
    else project.open(document);
    opened.add(document.uri);
    return document;
  }

  /** @param {LspMcpBackend} backend */
  function startProject(backend) {
    const slot = slotOf(backend);
    if (!slot.pending && !slot.failure && !slot.current?.project.alive()) {
      if (slot.launches >= MAX_PROJECT_STARTS) {
        slot.failure = new ToolError("LSP workspace server is unavailable for this session");
        return slot;
      }
      const previous = slot.current;
      slot.current = undefined;
      slot.launches++;
      slot.opened.clear();
      emitLspDiagnostic("workspace_start", "started");
      /** @type {ProjectState | undefined} */
      let state;
      slot.pending = new Promise(resolve => setImmediate(resolve))
        .then(async () => {
          if (previous) await previous.project.close();
          state = await openProject(workspace, backend);
          const uris = [];
          for (const anchor of state.anchors) {
            try {
              uris.push(refresh(backend, state.project, anchor).uri);
            } catch {
              // An unreadable anchor only reduces project coverage.
            }
          }
          const project = state.project;
          if (!uris.length) {
            emitLspDiagnostic("workspace_start", "no_readable_anchors");
            throw new Error("LSP workspace has no readable anchors");
          }
          const readiness = await Promise.all(uris.map(uri => ready(backend, project, uri)));
          if (!project.alive()) throw new Error("LSP workspace server stopped during startup");
          if (readiness.includes(false)) {
            emitLspDiagnostic("workspace_start", "readiness_unconfirmed");
            throw new ToolError("LSP workspace server did not become ready within the startup limit");
          }
          emitLspDiagnostic("workspace_start", "ready");
          slot.current = state;
        })
        .catch(async error => {
          emitLspDiagnostic("workspace_start", "failed");
          slot.failure = error instanceof Error ? error : new Error("LSP workspace startup failed");
          if (state) await state.project.close().catch(() => {});
        })
        .finally(() => {
          slot.pending = undefined;
        });
    }
    return slot;
  }

  /** @param {LspMcpBackend[]} selected */
  function requireReady(selected) {
    // Start all applicable projects even if the first one is still loading.
    const slots = selected.map(startProject);
    if (slots.some(slot => slot.pending && !slot.failure)) throw new ToolError(LSP_INITIALIZING);
  }

  /**
   * Shares in-flight work for retries and completed results for pagination. A new first-page
   * request after a delivered page starts a fresh query against the live checkout.
   * @template T
   * @param {Map<string, CachedQuery<T>>} cache @param {string} key
   * @param {() => Promise<T>} start @param {boolean} firstPage
   * @returns {Promise<T>}
   */
  function bounded(cache, key, start, firstPage) {
    let entry = cache.get(key);
    if (firstPage && entry?.delivered) {
      cache.delete(key);
      entry = undefined;
    }
    if (!entry) {
      const created = start();
      const current = { pending: created, delivered: false };
      created.catch(() => {
        if (cache.get(key) === current) cache.delete(key);
      });
      cache.set(key, current);
      entry = current;
    }
    /** @type {ReturnType<typeof setTimeout> | undefined} */
    let timer;
    /** @type {Promise<T>} */
    const deadline = new Promise((_, reject) => {
      timer = setTimeout(() => reject(new ToolError(QUERY_RETRY)), callDeadlineMs);
    });
    const current = entry;
    return Promise.race([current.pending, deadline])
      .then(result => {
        current.delivered = true;
        return result;
      })
      .finally(() => clearTimeout(timer));
  }

  /**
   * @template T
   * @param {LspMcpBackend} backend @param {(state: ProjectState) => Promise<T>} run @param {string} failure
   */
  async function withProject(backend, run, failure) {
    if (queries >= MAX_WORKSPACE_QUERIES) throw new ToolError(`LSP session has reached its ${MAX_WORKSPACE_QUERIES}-query workspace limit`);
    queries++;
    const slot = slotOf(backend);
    try {
      if (slot.failure) throw slot.failure;
      if (!slot.current) throw new ToolError(LSP_INITIALIZING);
      return await run(slot.current);
    } catch (error) {
      if (error instanceof ToolError) throw error;
      throw new ToolError(error instanceof LspMcpUnavailableError || error instanceof RefactorError ? error.message : failure);
    }
  }

  /** @param {Map<string, string | undefined>} texts @param {string} relative */
  function cachedText(texts, relative) {
    if (!texts.has(relative)) texts.set(relative, readSource(relative));
    return texts.get(relative);
  }

  /**
   * Locate the symbol's name inside its range. Some servers qualify workspace symbol names
   * (`pkg.Func`, `Type.Method`), so fall back to the last segment.
   * @param {string} text @param {number} start @param {number} end @param {string} name
   */
  function nameOffset(text, start, end, name) {
    const candidates = [name, name.split(".").at(-1) ?? ""];
    for (const candidate of candidates) {
      if (!candidate) continue;
      const escaped = candidate.replace(/[.*+?^${}()|[\]\\]/gu, "\\$&");
      const match = new RegExp(`(?<![\\p{L}\\p{N}_$])${escaped}(?![\\p{L}\\p{N}_$])`, "u").exec(text.slice(start, end));
      if (match) return { index: start + match.index, length: candidate.length };
    }
    return undefined;
  }

  /**
   * @param {LspMcpBackend} backend @param {string} query @param {string | undefined} scope @param {number | undefined} kind @param {boolean} firstPage
   * @returns {Promise<{entries: SymbolEntry[], truncated: boolean}>}
   */
  function searchBackend(backend, query, scope, kind, firstPage) {
    const key = JSON.stringify([backend.name, query, scope ?? null, kind ?? null]);
    const start = async () => {
      const symbols = await withProject(
        backend,
        async ({ project, anchors }) => {
          const results = [];
          // A server may search only the projects of its most recently opened file, so visit each project in turn.
          for (const anchor of anchors) {
            try {
              refresh(backend, project, anchor);
            } catch (error) {
              emitLspDiagnostic("workspace_refresh", "failed");
              throw error;
            }
            results.push(...(await project.workspaceSymbols(query)));
          }
          return results;
        },
        "Language server could not find workspace symbols"
      );
      /** @type {SymbolEntry[]} */
      const entries = [];
      const seen = new Set();
      /** @type {Map<string, string | undefined>} */
      const texts = new Map();
      let truncated = false;
      for (const symbol of symbols) {
        const relative = pathOf(symbol.location.uri);
        if (!relative || languageOf(relative)?.backend !== backend || (scope && relative !== scope && !relative.startsWith(`${scope}/`)) || (kind !== undefined && symbol.kind !== kind)) continue;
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
        const name = nameOffset(text, start, end, symbol.name);
        const selectionRange = name ? { start: positionOf(starts, name.index), end: positionOf(starts, name.index + name.length) } : range;
        const entry = { id: randomUUID(), path: relative, name: symbol.name.slice(0, 256), kind: symbol.kind, range, selectionRange };
        entries.push(entry);
        ids.set(entry.id, entry);
      }
      return { entries, truncated };
    };
    return bounded(found, key, start, firstPage);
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
    // A file scope only needs the backend that owns that file.
    const owner = scope ? languageOf(scope)?.backend : undefined;
    const searchable = (owner ? [owner] : backends).filter(backend => backend.workspaceSymbols !== false);
    if (!searchable.length) {
      const names = (owner ? [owner] : backends).map(backend => backend.name).join(", ");
      throw new ToolError(`find_symbol is not supported for ${names} files`);
    }
    const selected = searchable;
    requireReady(selected);
    const settled = await Promise.allSettled(selected.map(backend => searchBackend(backend, query, scope, /** @type {number | undefined} */ kind, offset === 0)));
    /** @type {SymbolEntry[]} */
    const entries = [];
    /** @type {{language: string, error: string}[]} */
    const unavailable = [];
    let truncated = false;
    settled.forEach((result, index) => {
      if (result.status === "fulfilled") {
        entries.push(...result.value.entries);
        truncated ||= result.value.truncated;
      } else {
        unavailable.push({ language: selected[index].name, error: result.reason instanceof ToolError ? result.reason.message : "Language server could not find workspace symbols" });
      }
    });
    // Report a single backend's failure as before; with several, keep the available results.
    if (unavailable.length === selected.length) throw new ToolError(unavailable[0].error);
    if (entries.length > MAX_SYMBOLS) {
      entries.length = MAX_SYMBOLS;
      truncated = true;
    }
    const next = offset + PAGE_SIZE;
    return { symbols: entries.slice(offset, next), next_offset: next < entries.length ? next : null, truncated, ...(unavailable.length ? { unavailable } : {}) };
  }

  /** @param {Record<string, unknown>} args */
  async function findReferences(args) {
    const offset = args.offset === undefined ? 0 : args.offset;
    if (Object.keys(args).some(key => key !== "id" && key !== "offset") || typeof args.id !== "string" || !ID_PATTERN.test(args.id) || typeof offset !== "number" || !Number.isInteger(offset) || offset < 0 || offset > MAX_SYMBOLS) {
      throw new ToolError("Expected a symbol ID from list_symbols or find_symbol and an optional valid offset");
    }
    const symbol = ids.get(args.id);
    if (!symbol) throw new ToolError("Unknown or stale symbol ID; call list_symbols or find_symbol again");
    const backend = languageOf(symbol.path)?.backend;
    if (!backend) throw new ToolError("File is not available in the workspace");
    const unsupported = `find_references is not supported for ${backend.name} files`;
    if (backend.references === false) throw new ToolError(unsupported);
    requireReady([backend]);
    const start = async () => {
      const locations = await withProject(
        backend,
        async ({ project, anchors }) => {
          if (project.supportsReferences === false) throw new ToolError(unsupported);
          const { opened } = slotOf(backend);
          const loaded = opened.has(uriOf(symbol.path));
          const document = refresh(backend, project, symbol.path);
          try {
            // A newly opened file may belong to a project the server has not loaded yet.
            if (!loaded) await ready(backend, project, document.uri);
            return await project.references(document.uri, symbol.selectionRange.start);
          } finally {
            if (!anchors.includes(symbol.path) && project.alive()) {
              project.closeDocument(document.uri);
              opened.delete(document.uri);
            }
          }
        },
        "Language server could not find references"
      );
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
    };
    const record = await bounded(referenced, symbol.id, start, offset === 0);
    const next = offset + PAGE_SIZE;
    return { references: record.entries.slice(offset, next), next_offset: next < record.entries.length ? next : null, truncated: record.truncated };
  }

  /** @param {string} name @param {unknown} args */
  async function call(name, args) {
    if (!isRecord(args)) throw new ToolError("Tool arguments must be an object");
    if (name === "refactor") {
      try {
        assertRefactorArguments(args);
        if (!mutationsAllowed) throw new RefactorError("Refactoring is denied by the workflow filesystem restrictions");
        const relative = args.path;
        const backend = languageOf(relative)?.backend;
        if (!backend || backend.workspaceSymbols === false) return { status: "not_supported" };
        requireReady([backend]);
        return await withProject(
          backend,
          async ({ project }) => {
            const accepts = file => languageOf(file)?.backend === backend;
            const baseline = captureWorkspace(workspace, accepts);
            const source = baseline.get(relative);
            if (!source) throw new RefactorError("Refactor source is not available in the workspace");
            if (protectedFiles.includes(path.basename(relative)) || protectedPrefixes.some(prefix => relative === prefix || relative.startsWith(`${prefix}/`))) throw new RefactorError("Refactor source is a protected file");
            if (args.action === "rename") refactorOffset(source.text, args.position);
            else {
              const range = args.range;
              refactorOffset(source.text, range.start);
              refactorOffset(source.text, range.end);
            }
            // Synchronize every source before native computation, including formerly unopened
            // reference files. Closed-document edits are checked against the captured bytes.
            for (const [file, state] of baseline) {
              const language = languageOf(file);
              if (!language) throw new RefactorError("Refactor source language is not available");
              const document = { uri: uriOf(file), languageId: language.languageId, text: state.text };
              const opened = slotOf(backend).opened;
              if (opened.has(document.uri)) project.change(document);
              else {
                project.open(document);
                opened.add(document.uri);
              }
            }
            const versions = new Map([...baseline.keys()].map(file => [uriOf(file), project.documentVersion?.(uriOf(file))]));
            const edit = await computeEdit(project, backend.name, uriOf(relative), args, args.action === "move" ? path.join(workspace, args.destination) : undefined, new Map([...baseline].map(([file, state]) => [uriOf(file), state.text])));
            if (edit === null || edit === undefined) return { status: "not_supported" };
            for (const [uri, version] of versions) {
              if (project.documentVersion?.(uri) !== version) throw new RefactorError("Stale workspace document version");
            }
            let editApplied = false;
            try {
              const result = applyWorkspaceEdit(workspace, edit, baseline, accepts, protectedFiles, uri => project.documentVersion?.(uri), protectedPrefixes);
              editApplied = true;
              found.clear();
              referenced.clear();
              // Restart workspace indexing after mutations (synthetic projects may have gained files).
              const slot = slotOf(backend);
              slot.current = undefined;
              slot.opened.clear();
              try {
                await project.close();
              } catch (error) {
                throw new RefactorError("Workspace edit was applied, but language-server shutdown failed; stop before retrying", { cause: error });
              }
              return result;
            } catch (error) {
              if (editApplied && !(error instanceof RefactorError && error.message.includes("was applied"))) {
                throw new RefactorError("Workspace edit was applied, but a post-commit guard failed; stop before retrying", { cause: error });
              }
              throw error;
            }
          },
          "Language server could not refactor source"
        );
      } catch (error) {
        if (error instanceof RefactorError) throw new ToolError(error.message);
        throw error;
      }
    }
    if (name === "find_symbol") return findSymbol(args);
    if (name === "find_references") return findReferences(args);
    if (name === "get_symbol") {
      if (Object.keys(args).length !== 1 || typeof args.id !== "string" || !ID_PATTERN.test(args.id)) throw new ToolError("Expected a symbol ID from list_symbols or find_symbol");
      if (args.id === LSP_WARMUP_ID) call.warm();
      const symbol = ids.get(args.id);
      if (!symbol) throw new ToolError(LSP_STALE_ID);
      return { symbol };
    }
    if (name !== "list_symbols") throw new ToolError("Unknown LSP tool");
    const offset = args.offset === undefined ? 0 : args.offset;
    if (Object.keys(args).some(key => key !== "path" && key !== "offset") || !isSourcePath(args.path) || typeof offset !== "number" || !Number.isInteger(offset) || offset < 0 || offset > MAX_SYMBOLS) {
      throw new ToolError("Expected a checkout-relative source path and an optional valid offset");
    }
    const source = sources.get(args.path);
    const language = source && languageOf(source.path);
    if (!source || !language) throw new ToolError("File is not available in the LSP source snapshot");
    let record = indexed.get(source.path);
    if (!record) {
      const slot = slotOf(language.backend);
      // Let the live server finish its initial load before starting a second server
      // for the snapshot. A workspace failure does not make the snapshot unavailable.
      if (slot.pending && !slot.failure) throw new ToolError(LSP_INITIALIZING);
      if (attempts >= MAX_INDEXED_FILES) throw new ToolError(`LSP session has reached its ${MAX_INDEXED_FILES}-request indexing limit`);
      attempts++;
      try {
        record = indexSymbols(source, await (collect ? collect(source) : language.backend.documentSymbols(source)));
      } catch {
        throw new ToolError("Language server could not list document symbols");
      }
      indexed.set(source.path, record);
      for (const entry of record.entries) ids.set(entry.id, entry);
    }
    const next = offset + PAGE_SIZE;
    return { symbols: record.entries.slice(offset, next), next_offset: next < record.entries.length ? next : null, truncated: record.truncated };
  }

  /** Start once in the authenticated backend, not in the gateway's discovery process. */
  call.warm = () => {
    if (!warming) {
      warming = true;
      for (const backend of backends.filter(needsWorkspace)) startProject(backend);
    }
  };
  call.close = async () => {
    await Promise.all(
      [...projects.values()].map(async slot => {
        await slot.pending;
        if (slot.current) await slot.current.project.close().catch(() => {});
      })
    );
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
  const policy = JSON.parse(fs.readFileSync("/refactor-policy.json", "utf8"));
  const protectedPrefixes = isRecord(policy) && policy.protectedPathPrefixes === undefined ? [] : policy?.protectedPathPrefixes;
  if (
    !isRecord(policy) ||
    !Array.isArray(policy.protectedFiles) ||
    !policy.protectedFiles.every(file => typeof file === "string") ||
    !Array.isArray(protectedPrefixes) ||
    !protectedPrefixes.every(prefix => typeof prefix === "string") ||
    typeof policy.mutationsAllowed !== "boolean"
  )
    throw new Error("Invalid LSP refactoring policy");
  const session = createSymbolSession(snapshot, undefined, { backends: loadBackends(process.argv.slice(2)), protectedFiles: policy.protectedFiles, protectedPrefixes, mutationsAllowed: policy.mutationsAllowed });
  try {
    await serve(session);
  } finally {
    await session.close();
  }
}

if (require.main === module) {
  main().catch(() => {
    process.stderr.write("LSP MCP stopped: invalid source snapshot, refactoring policy, or MCP transport\n");
    process.exitCode = 1;
  });
}

module.exports = { BACKENDS, createSymbolSession, loadBackends, serve, isSourcePath, MAX_FILE_BYTES, MAX_SNAPSHOT_BYTES, MAX_SNAPSHOT_FILES };
