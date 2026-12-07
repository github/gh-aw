const { spawn } = require("node:child_process");
const { TextDecoder } = require("node:util");
const { createLogger, debugEnabled } = require("./mcp_logger.cjs");

const MAX_HEADER_BYTES = 8192;
const MAX_FRAME_BYTES = 2 * 1024 * 1024;
const MAX_STDOUT_BYTES = 16 * 1024 * 1024;
const MAX_MESSAGES = 512;
const MAX_DEPTH = 64;
const MAX_PROBES = 64;
const MAX_REFERENCE_PROBES = 8;
const DEFAULT_TIMEOUT_MS = 5000;
const PROJECT_REQUEST_TIMEOUT_MS = 30000;
const MAX_TIMEOUT_MS = 60000;
const SHUTDOWN_GRACE_MS = 200;

const LSP_DIAGNOSTICS_NAMESPACE = "lsp:workspace";
const MAX_LSP_DIAGNOSTICS = 64;
const diagnosticOutcomes = {
  workspace_start: ["started", "ready", "no_readable_anchors", "readiness_unconfirmed", "failed"],
  workspace_refresh: ["failed"],
  initialize: ["started", "rpc_error", "timeout", "send_error", "invalid_capabilities", "unsupported"],
  workspace_symbol: ["started", "rpc_error", "timeout", "send_error", "invalid_result", "no_located_symbols", "received_symbols"],
  server: ["spawn_error", "request_stream_error", "response_stream_error", "response_stream_closed", "invalid_response_stream", "exit_zero", "exit_nonzero", "signaled", "client_killed"],
  container: ["exit_nonzero", "exit_137", "signaled"],
};
/** @param {string} phase @param {string} outcome */
const lspDiagnosticMessage = (phase, outcome) => JSON.stringify({ phase, outcome });
const lspDiagnosticMessages = new Set(Object.entries(diagnosticOutcomes).flatMap(([phase, outcomes]) => outcomes.map(outcome => lspDiagnosticMessage(phase, outcome))));
const log = createLogger(LSP_DIAGNOSTICS_NAMESPACE);
let diagnosticsEmitted = 0;

/** @param {keyof typeof diagnosticOutcomes} phase @param {string} outcome */
function emitLspDiagnostic(phase, outcome) {
  if (diagnosticsEmitted >= MAX_LSP_DIAGNOSTICS || typeof phase !== "string" || typeof outcome !== "string" || !debugEnabled(LSP_DIAGNOSTICS_NAMESPACE)) return;
  if (!Object.hasOwn(diagnosticOutcomes, phase) || !diagnosticOutcomes[phase].includes(outcome)) return;
  diagnosticsEmitted++;
  log.debug(lspDiagnosticMessage(phase, outcome));
}

/** @typedef {{line: number, character: number}} Position */
/** @typedef {{start: Position, end: Position}} Range */
/** @typedef {{uri: string, range: Range}} Location */
/** @typedef {{name: string, kind: number, range: Range, selectionRange: Range, detail?: string, children?: DocumentSymbol[]}} DocumentSymbol */
/** @typedef {{name: string, kind: number, location: Location, containerName?: string}} SymbolInformation */
/** @typedef {{range: Range, parent?: SelectionRange}} SelectionRange */
/** @typedef {{tokenTypes: string[], tokenModifiers: string[]}} SemanticTokensLegend */
/** @typedef {"collected" | "unsupported" | "error"} Coverage */
/** @typedef {{
 *   symbols: (DocumentSymbol | SymbolInformation)[],
 *   semanticTokens: {legend: SemanticTokensLegend, data: number[]} | null,
 *   selectionRanges: SelectionRange[],
 *   references: Location[],
 *   coverage: Record<"symbols" | "semanticTokens" | "selectionRanges" | "references", Coverage>
 * }} Evidence */

/** @param {unknown} value @returns {value is Record<string, unknown>} */
function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** @param {unknown} value @returns {value is number} */
function isUInteger(value) {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 && value <= 0x7fffffff;
}

/** @param {unknown} value @returns {value is Position} */
function isPosition(value) {
  return isRecord(value) && isUInteger(value.line) && isUInteger(value.character);
}

/** @param {Position} a @param {Position} b */
function atOrBefore(a, b) {
  return a.line < b.line || (a.line === b.line && a.character <= b.character);
}

/** @param {unknown} value @returns {value is Range} */
function isRange(value) {
  return isRecord(value) && isPosition(value.start) && isPosition(value.end) && atOrBefore(value.start, value.end);
}

/** @param {Range} outer @param {Range} inner */
function contains(outer, inner) {
  return atOrBefore(outer.start, inner.start) && atOrBefore(inner.end, outer.end);
}

/** @param {Range} range @returns {Range} */
function copyRange({ start, end }) {
  return { start: { line: start.line, character: start.character }, end: { line: end.line, character: end.character } };
}

/** @param {unknown} value @returns {Location} */
function readLocation(value) {
  if (!isRecord(value) || typeof value.uri !== "string" || !isRange(value.range)) {
    throw new Error("Invalid LSP location");
  }
  return { uri: value.uri, range: copyRange(value.range) };
}

/** @param {unknown} value */
function asArray(value) {
  if (value === null) return [];
  if (Array.isArray(value)) return value;
  throw new Error("Expected an LSP array response");
}

/** @param {Record<string, unknown>} item @param {number} depth @returns {DocumentSymbol} */
function readDocumentSymbol(item, depth) {
  if (depth >= MAX_DEPTH || typeof item.name !== "string" || !isUInteger(item.kind) || !isRange(item.range) || !isRange(item.selectionRange) || !contains(item.range, item.selectionRange)) {
    throw new Error("Invalid LSP document symbol");
  }
  /** @type {DocumentSymbol} */
  const symbol = { name: item.name, kind: item.kind, range: copyRange(item.range), selectionRange: copyRange(item.selectionRange) };
  if (typeof item.detail === "string") symbol.detail = item.detail;
  if (item.children !== undefined) {
    if (!Array.isArray(item.children)) throw new Error("Invalid LSP symbol children");
    symbol.children = item.children.map(child => {
      if (!isRecord(child)) throw new Error("Invalid LSP symbol child");
      return readDocumentSymbol(child, depth + 1);
    });
  }
  return symbol;
}

/** @param {unknown} value @param {string} uri @returns {(DocumentSymbol | SymbolInformation)[]} */
function readSymbols(value, uri) {
  /** @type {(DocumentSymbol | SymbolInformation)[]} */
  const symbols = [];
  for (const item of asArray(value)) {
    if (!isRecord(item)) throw new Error("Invalid LSP symbol");
    if (!Object.hasOwn(item, "location")) {
      symbols.push(readDocumentSymbol(item, 0));
      continue;
    }
    if (typeof item.name !== "string" || !isUInteger(item.kind)) throw new Error("Invalid LSP symbol information");
    const location = readLocation(item.location);
    if (location.uri !== uri) continue;
    /** @type {SymbolInformation} */
    const symbol = { name: item.name, kind: item.kind, location };
    if (typeof item.containerName === "string") symbol.containerName = item.containerName;
    symbols.push(symbol);
  }
  return symbols;
}

/** @param {unknown} value @param {Position[]} probes @returns {SelectionRange[]} */
function readSelectionRanges(value, probes) {
  /** @param {unknown} item @param {Range} inner @param {number} depth @returns {SelectionRange} */
  function read(item, inner, depth) {
    if (depth >= MAX_DEPTH || !isRecord(item) || !isRange(item.range) || !contains(item.range, inner)) {
      throw new Error("Invalid LSP selection range");
    }
    const range = copyRange(item.range);
    return item.parent === undefined ? { range } : { range, parent: read(item.parent, range, depth + 1) };
  }

  if (value === null) return [];
  const ranges = asArray(value);
  if (ranges.length !== probes.length) throw new Error("Unexpected LSP selection range count");
  return ranges.map((item, i) => read(item, { start: probes[i], end: probes[i] }, 0));
}

/** @param {unknown} provider */
function fullSemanticTokensProvider(provider) {
  return isRecord(provider) && (provider.full === true || isRecord(provider.full)) ? provider : undefined;
}

/** @param {Record<string, unknown>} provider @returns {SemanticTokensLegend} */
function readLegend(provider) {
  if (!isRecord(provider.legend)) throw new Error("Missing LSP semantic tokens legend");
  const { tokenTypes, tokenModifiers } = provider.legend;
  if (!Array.isArray(tokenTypes) || !tokenTypes.every(item => typeof item === "string") || !Array.isArray(tokenModifiers) || !tokenModifiers.every(item => typeof item === "string")) {
    throw new Error("Invalid LSP semantic tokens legend");
  }
  return { tokenTypes, tokenModifiers };
}

/** @param {unknown} value @param {SemanticTokensLegend} legend */
function readSemanticTokens(value, legend) {
  if (value === null) return { legend, data: [] };
  if (!isRecord(value) || !Array.isArray(value.data) || value.data.length % 5 !== 0 || !value.data.every(isUInteger)) {
    throw new Error("Invalid LSP semantic tokens");
  }
  const { data } = value;
  for (let i = 0; i < data.length; i += 5) {
    if (data[i + 2] === 0 || data[i + 3] >= legend.tokenTypes.length) throw new Error("Invalid LSP semantic token");
  }
  return { legend, data };
}

/** @param {string[]} lines @returns {Position[]} */
function documentProbes(lines) {
  const count = Math.min(lines.length, MAX_PROBES);
  const positions = [];
  for (let i = 0; i < count; i++) {
    const end = Math.floor(((i + 1) * lines.length) / count);
    for (let line = Math.floor((i * lines.length) / count); line < end; line++) {
      const character = lines[line].search(/\S/);
      if (character < 0) continue;
      positions.push({ line, character });
      break;
    }
  }
  return positions;
}

/** @param {Position} position */
function positionKey({ line, character }) {
  return `${line}:${character}`;
}

/** @param {Evidence["symbols"]} symbols @param {Position[]} probes @param {string[]} lines */
function referenceProbes(symbols, probes, lines) {
  /** @type {Map<string, Position>} */
  const positions = new Map();
  /** @param {Position} position */
  function add(position) {
    if (positions.size < MAX_REFERENCE_PROBES && position.line < lines.length && position.character < lines[position.line].length) {
      positions.set(positionKey(position), position);
    }
  }
  /** @param {Evidence["symbols"]} items */
  function visit(items) {
    for (const item of items) {
      if (positions.size >= MAX_REFERENCE_PROBES) break;
      if ("location" in item) {
        add(item.location.range.start);
      } else {
        add(item.selectionRange.start);
        if (item.children) visit(item.children);
      }
    }
  }
  visit(symbols);
  if (positions.size === 0) probes.slice(0, MAX_REFERENCE_PROBES).forEach(add);
  return [...positions.values()];
}

/** @param {unknown} value */
function isProvider(value) {
  return value === true || isRecord(value);
}

/** @param {unknown} params @returns {string[]} */
function readConfigurationItems(params) {
  const items = isRecord(params) && Array.isArray(params.items) ? params.items.slice(0, MAX_PROBES) : [];
  return items.map(item => (isRecord(item) && typeof item.section === "string" ? item.section : ""));
}

/**
 * @typedef {(method: string, params: unknown) => {result: unknown} | undefined} RequestResponder
 * Answers selected server-to-client requests; unanswered requests get "Method not supported".
 */

/** @param {string} command @param {string[]} args @param {string | undefined} cwd
 * @param {NodeJS.ProcessEnv} env @param {number} timeoutMs
 * @param {"process" | "request" | "document"} [budget] scope the deadline and stream limits
 * @param {(method: string, params: unknown) => void} [onNotification]
 * @param {Record<string, unknown>} [configuration] fallback settings for workspace/configuration
 * @param {RequestResponder} [onRequest] */
function launch(command, args, cwd, env, timeoutMs, budget = "process", onNotification = undefined, configuration = undefined, onRequest = undefined) {
  const child = spawn(command, args, { cwd, env, shell: false, stdio: ["pipe", "pipe", "ignore"], windowsHide: true });
  /** @typedef {"initialize" | "workspace_symbol"} RequestPhase */
  /** @type {Map<number, {resolve: (value: unknown) => void, reject: (error: Error) => void, phase?: RequestPhase}>} */
  const pending = new Map();
  let nextId = 0;
  /** @type {Error | undefined} */
  let failure;
  let exiting = false;
  let clientKilled = false;
  let stdoutBytes = 0;
  let messageCount = 0;
  const header = Buffer.alloc(MAX_HEADER_BYTES);
  let headerLength = 0;
  /** @type {Buffer | undefined} */
  let body;
  let bodyLength = 0;
  const decoder = new TextDecoder("utf-8", { fatal: true });
  const stopped = new Promise(resolve => child.once("close", resolve));
  const deadline = budget === "process" ? setTimeout(() => fail("LSP deadline exceeded"), timeoutMs) : undefined;

  /** @param {string} reason @param {string} [outcome] */
  function fail(reason, outcome) {
    if (failure) return;
    if (budget === "request" && outcome) emitLspDiagnostic("server", outcome);
    failure = new Error(reason);
    clearTimeout(deadline);
    for (const { reject } of pending.values()) reject(failure);
    pending.clear();
    child.stdin.destroy();
    child.stdout.destroy();
    if (child.pid !== undefined && child.exitCode === null && child.signalCode === null) clientKilled = child.kill("SIGKILL");
  }

  /** @param {object} contents */
  function send(contents) {
    if (failure) throw failure;
    const payload = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...contents }));
    const prefix = Buffer.from(`Content-Length: ${payload.length}\r\n\r\n`);
    if (payload.length > MAX_FRAME_BYTES || child.stdin.writableLength + prefix.length + payload.length > MAX_STDOUT_BYTES) {
      throw new Error("LSP request byte limit exceeded");
    }
    child.stdin.write(Buffer.concat([prefix, payload]));
  }

  /** @param {unknown} message */
  function receive(message) {
    if (!isRecord(message) || message.jsonrpc !== "2.0") throw new Error("Invalid LSP envelope");
    const { method, id } = message;
    if (Object.hasOwn(message, "method")) {
      if (typeof method !== "string") throw new Error("Invalid LSP method");
      if (Object.hasOwn(message, "id")) {
        if (!Number.isSafeInteger(id) && !(typeof id === "string" && id.length <= 256)) throw new Error("Invalid LSP server request ID");
        const answer = onRequest?.(method, message.params);
        if (answer) send({ id, result: answer.result });
        else if (method === "workspace/configuration" && configuration) send({ id, result: readConfigurationItems(message.params).map(section => (Object.hasOwn(configuration, section) ? configuration[section] : null)) });
        else send({ id, error: { code: -32601, message: "Method not supported" } });
      } else if (onNotification) {
        onNotification(method, message.params);
      }
      return;
    }
    const hasResult = Object.hasOwn(message, "result");
    const hasError = Object.hasOwn(message, "error");
    if (hasResult === hasError || (hasError && !isRecord(message.error)) || (typeof id !== "number" && typeof id !== "string" && id !== null)) {
      throw new Error("Invalid LSP response");
    }
    if (typeof id !== "number") return;
    const waiter = pending.get(id);
    if (!waiter) return;
    pending.delete(id);
    if (hasError) {
      if (waiter.phase) emitLspDiagnostic(waiter.phase, "rpc_error");
      waiter.reject(Object.assign(new Error("LSP request failed"), { code: isRecord(message.error) ? message.error.code : undefined }));
    } else waiter.resolve(message.result);
  }

  function readContentLength() {
    let length = 0;
    for (const line of header.toString("latin1", 0, headerLength - 4).split("\r\n")) {
      const field = /^([A-Za-z0-9-]+):[ \t]*([\t\x20-\x7e]*)$/.exec(line);
      if (!field) throw new Error("Invalid LSP header");
      if (field[1].toLowerCase() !== "content-length") continue;
      const value = field[2].trim();
      if (length !== 0 || !/^\d+$/.test(value)) throw new Error("Invalid LSP content length");
      length = Number(value);
      if (length <= 0 || length > MAX_FRAME_BYTES) throw new Error("LSP frame byte limit exceeded");
    }
    if (length === 0) throw new Error("Missing LSP content length");
    return length;
  }

  /** @param {Buffer} chunk */
  function read(chunk) {
    stdoutBytes += chunk.length;
    if (stdoutBytes > MAX_STDOUT_BYTES) throw new Error("LSP stream byte limit exceeded");
    let offset = 0;
    while (offset < chunk.length) {
      if (!body) {
        if (headerLength === header.length) throw new Error("LSP header byte limit exceeded");
        header[headerLength++] = chunk[offset++];
        if (headerLength < 4 || header.readUInt32BE(headerLength - 4) !== 0x0d0a0d0a) continue;
        body = Buffer.allocUnsafe(readContentLength());
        headerLength = 0;
      }
      const count = Math.min(chunk.length - offset, body.length - bodyLength);
      bodyLength += chunk.copy(body, bodyLength, offset, offset + count);
      offset += count;
      if (bodyLength !== body.length) continue;
      if (++messageCount > MAX_MESSAGES) throw new Error("LSP message limit exceeded");
      receive(JSON.parse(decoder.decode(body)));
      body = undefined;
      bodyLength = 0;
    }
  }

  if (budget === "request") {
    child.once("exit", (code, signal) => {
      if (!exiting || code !== 0) emitLspDiagnostic("server", signal ? (signal === "SIGKILL" && clientKilled ? "client_killed" : "signaled") : code === 0 ? "exit_zero" : "exit_nonzero");
    });
  }
  child.once("error", () => fail("LSP server process failed", "spawn_error"));
  child.stdin.on("error", () => fail("LSP request stream failed", "request_stream_error"));
  child.stdout.on("error", () => fail("LSP response stream failed", "response_stream_error"));
  child.stdout.once("end", () => {
    if (!exiting) fail("LSP response stream closed", "response_stream_closed");
  });
  child.stdout.on("data", chunk => {
    if (failure) return;
    try {
      read(chunk);
    } catch {
      fail("Invalid or oversized LSP response stream", "invalid_response_stream");
    }
  });

  /** @param {string} method @param {object | undefined} [params] */
  function request(method, params) {
    const id = ++nextId;
    const phase = budget === "request" ? (method === "initialize" ? "initialize" : method === "workspace/symbol" ? "workspace_symbol" : undefined) : undefined;
    /** @type {ReturnType<typeof setTimeout> | undefined} */
    let timer;
    if (budget === "request" && !failure) {
      stdoutBytes = 0;
      messageCount = 0;
      timer = setTimeout(() => {
        if (!failure && phase) emitLspDiagnostic(phase, "timeout");
        fail("LSP request deadline exceeded");
      }, timeoutMs);
    }
    /** @type {Promise<unknown>} */
    const result = new Promise((resolve, reject) => {
      try {
        send({ id, method, params });
        pending.set(id, { resolve, reject, phase });
        if (phase) emitLspDiagnostic(phase, "started");
      } catch (error) {
        if (phase) emitLspDiagnostic(phase, "send_error");
        reject(error);
      }
    });
    if (timer)
      result.then(
        () => clearTimeout(timer),
        () => clearTimeout(timer)
      );
    return result;
  }

  /** @param {string} method @param {object | undefined} [params] */
  function notify(method, params) {
    send({ method, params });
  }

  /** @param {boolean} initialized @param {string | undefined} openedUri */
  async function close(initialized, openedUri) {
    // A shutdown reply is optional for collection, and must not extend its deadline.
    let grace;
    try {
      if (!failure && initialized) {
        grace = setTimeout(() => fail("LSP shutdown deadline exceeded"), SHUTDOWN_GRACE_MS);
        if (openedUri !== undefined) notify("textDocument/didClose", { textDocument: { uri: openedUri } });
        await request("shutdown");
        notify("exit");
        exiting = true;
        await stopped;
      }
    } catch {
      // Transport failures are reflected in the affected evidence, not cleanup.
    } finally {
      clearTimeout(grace);
      fail("LSP client closed");
      await stopped;
    }
  }

  return {
    request,
    notify,
    close,
    abort: fail,
    alive: () => !failure,
    stopReason: () => failure?.message,
    /** @param {number} milliseconds */
    beginDocument(milliseconds) {
      stdoutBytes = 0;
      messageCount = 0;
      const timer = setTimeout(() => fail("LSP document deadline exceeded"), milliseconds);
      return () => clearTimeout(timer);
    },
  };
}

/** @typedef {{uri: string, languageId: string, text: string, timeoutMs?: number}} EvidenceDocument */
/** @typedef {{command: string, args?: string[], cwd?: string, env?: NodeJS.ProcessEnv, workspaceCapabilities?: object, onRequest?: RequestResponder, beforeOpen?: () => Promise<void>, ignoreSemanticTokens?: boolean, ignoreReferences?: boolean}} EvidenceCommand */

/** @param {EvidenceDocument} document */
function validEvidenceDocument({ uri, languageId, text, timeoutMs = DEFAULT_TIMEOUT_MS }) {
  return (
    typeof uri === "string" && URL.canParse(uri) && typeof languageId === "string" && typeof text === "string" && Buffer.byteLength(text) <= MAX_FRAME_BYTES && Number.isSafeInteger(timeoutMs) && timeoutMs > 0 && timeoutMs <= MAX_TIMEOUT_MS
  );
}

/** URI/position data is untrusted; only matching UTF-16 document locations are retained.
 * @param {ReturnType<typeof launch>["request"]} request
 * @param {Record<string, unknown>} capabilities
 * @param {EvidenceDocument} document
 * @param {Evidence} evidence
 * @param {boolean} ignoreSemanticTokens
 * @param {boolean} ignoreReferences
 */
async function gatherDocumentEvidence(request, capabilities, { uri, text }, evidence, ignoreSemanticTokens, ignoreReferences) {
  /**
   * @template {keyof Evidence["coverage"]} K
   * @param {K} feature @param {boolean} supported @param {() => Promise<Evidence[K]>} collect
   */
  async function gather(feature, supported, collect) {
    if (!supported) {
      evidence.coverage[feature] = "unsupported";
      return;
    }
    try {
      evidence[feature] = await collect();
      evidence.coverage[feature] = "collected";
    } catch {
      evidence.coverage[feature] = "error";
    }
  }
  const textDocument = { uri };
  const lines = text.split(/\r\n|\r|\n/);
  const probes = documentProbes(lines);
  const symbols = gather("symbols", isProvider(capabilities.documentSymbolProvider), async () => readSymbols(await request("textDocument/documentSymbol", { textDocument }), uri));
  const provider = !ignoreSemanticTokens && fullSemanticTokensProvider(capabilities.semanticTokensProvider);
  if (!provider) evidence.coverage.semanticTokens = "unsupported";
  const semanticTokens =
    provider &&
    gather("semanticTokens", true, async () => {
      const legend = readLegend(provider);
      return readSemanticTokens(await request("textDocument/semanticTokens/full", { textDocument }), legend);
    });
  const selectionRanges = gather("selectionRanges", isProvider(capabilities.selectionRangeProvider), async () => {
    if (probes.length === 0) return [];
    return readSelectionRanges(await request("textDocument/selectionRange", { textDocument, positions: probes }), probes);
  });
  const references = gather("references", !ignoreReferences && isProvider(capabilities.referencesProvider), async () => {
    await symbols;
    const batches = await Promise.all(
      referenceProbes(evidence.symbols, probes, lines).map(async position => asArray(await request("textDocument/references", { textDocument, position, context: { includeDeclaration: false } })).map(readLocation))
    );
    const locations = new Map();
    for (const batch of batches) {
      for (const { uri: target, range } of batch) {
        if (target === uri) locations.set(`${positionKey(range.start)}-${positionKey(range.end)}`, { uri, range });
      }
    }
    return [...locations.values()];
  });
  await Promise.all([symbols, semanticTokens, selectionRanges, references]);
}

/** @returns {Evidence} */
function emptyEvidence() {
  /** @type {Evidence} */
  const evidence = {
    symbols: [],
    semanticTokens: null,
    selectionRanges: [],
    references: [],
    coverage: { symbols: "error", semanticTokens: "error", selectionRanges: "error", references: "error" },
  };

  return evidence;
}

/** @param {ReturnType<typeof launch>["request"]} request @param {object} [workspaceCapabilities] */
async function initializeEvidence(request, workspaceCapabilities) {
  const result = await request("initialize", {
    processId: null,
    rootUri: null,
    workspaceFolders: null,
    capabilities: {
      general: { positionEncodings: ["utf-16"] },
      ...(workspaceCapabilities ? { workspace: workspaceCapabilities } : {}),
      textDocument: {
        documentSymbol: { hierarchicalDocumentSymbolSupport: true },
        semanticTokens: {
          requests: { full: true },
          tokenTypes: [
            "namespace",
            "type",
            "class",
            "enum",
            "interface",
            "struct",
            "typeParameter",
            "parameter",
            "variable",
            "property",
            "enumMember",
            "event",
            "function",
            "method",
            "macro",
            "keyword",
            "modifier",
            "comment",
            "string",
            "number",
            "regexp",
            "operator",
            "decorator",
          ],
          tokenModifiers: ["declaration", "definition", "readonly", "static", "deprecated", "abstract", "async", "modification", "documentation", "defaultLibrary"],
          formats: ["relative"],
        },
        selectionRange: {},
        references: {},
      },
    },
  });
  if (!isRecord(result) || !isRecord(result.capabilities)) throw new Error("Invalid LSP capabilities");
  return result.capabilities;
}

/** Run sequential documents through one standalone server.
 * @param {EvidenceCommand} options
 * @param {number} [oneShotTimeout] apply one deadline to the entire process for the one-document collector
 */
function startLspEvidenceSession({ command, args = [], cwd, env = {}, workspaceCapabilities, onRequest, beforeOpen, ignoreSemanticTokens = false, ignoreReferences = false }, oneShotTimeout) {
  const client = launch(command, args, cwd, env, oneShotTimeout ?? DEFAULT_TIMEOUT_MS, oneShotTimeout === undefined ? "document" : "process", undefined, undefined, onRequest);
  /** @type {Record<string, unknown> | undefined} */
  let capabilities;
  let initialized = false;
  let busy = false;
  return {
    alive: client.alive,
    stopReason: client.stopReason,
    /** @param {EvidenceDocument} document */
    async collect(document) {
      const evidence = emptyEvidence();
      if (!validEvidenceDocument(document) || !client.alive()) return evidence;
      if (busy) throw new Error("LSP evidence session already has an active document");
      busy = true;
      const { uri, languageId, text, timeoutMs = DEFAULT_TIMEOUT_MS } = document;
      const finish = oneShotTimeout === undefined ? client.beginDocument(timeoutMs) : undefined;
      let opened = false;
      let failure = "LSP initialization failed";
      try {
        if (!capabilities) {
          capabilities = await initializeEvidence(client.request, workspaceCapabilities);
          client.notify("initialized", {});
          initialized = true;
          if (capabilities.positionEncoding !== undefined && capabilities.positionEncoding !== "utf-16") throw new Error("Unsupported LSP position encoding");
          failure = "LSP pre-open configuration failed";
          await beforeOpen?.();
        }
        failure = "LSP document collection failed";
        client.notify("textDocument/didOpen", { textDocument: { uri, languageId, version: 1, text } });
        opened = true;
        await gatherDocumentEvidence(client.request, capabilities, document, evidence, ignoreSemanticTokens, ignoreReferences);
      } catch {
        client.abort(failure);
      } finally {
        if (opened && client.alive()) {
          try {
            client.notify("textDocument/didClose", { textDocument: { uri } });
          } catch {
            client.abort("LSP document close failed");
          }
        }
        finish?.();
        busy = false;
      }
      return evidence;
    },
    close: () => client.close(initialized, undefined),
  };
}

/** @param {EvidenceCommand & EvidenceDocument} options */
async function collectLspEvidence(options) {
  if (!validEvidenceDocument(options)) return emptyEvidence();
  /** @type {ReturnType<typeof startLspEvidenceSession> | undefined} */
  let session;
  try {
    session = startLspEvidenceSession(options, options.timeoutMs ?? DEFAULT_TIMEOUT_MS);
    return await session.collect(options);
  } catch {
    return emptyEvidence();
  } finally {
    await session?.close();
  }
}

/**
 * Collect only document symbols for a caller-isolated virtual document.
 * `onRequest` answers server requests, and `beforeOpen` runs after initialization and before the document is opened.
 * @param {{command: string, args: string[], cwd: string, env: NodeJS.ProcessEnv, uri: string, languageId: string, text: string, initializationOptions?: object, configuration?: Record<string, unknown>, workspaceCapabilities?: object, onRequest?: RequestResponder, beforeOpen?: () => Promise<void>, timeoutMs?: number}} options
 */
async function collectLspDocumentSymbols({ command, args, cwd, env, uri, languageId, text, initializationOptions, configuration, workspaceCapabilities, onRequest, beforeOpen, timeoutMs = DEFAULT_TIMEOUT_MS }) {
  if (!Number.isSafeInteger(timeoutMs) || timeoutMs <= 0 || timeoutMs > MAX_TIMEOUT_MS) throw new Error("Invalid LSP request timeout");
  const client = launch(command, args, cwd, env, timeoutMs, "process", undefined, configuration, onRequest);
  let initialized = false;
  let opened = false;
  try {
    const result = await client.request("initialize", {
      processId: process.pid,
      rootUri: null,
      workspaceFolders: null,
      capabilities: {
        general: { positionEncodings: ["utf-16"] },
        ...(configuration || workspaceCapabilities ? { workspace: { ...workspaceCapabilities, ...(configuration ? { configuration: true } : {}) } } : {}),
        textDocument: { documentSymbol: { hierarchicalDocumentSymbolSupport: true } },
      },
      initializationOptions,
    });
    if (!isRecord(result) || !isRecord(result.capabilities)) throw new Error("Invalid LSP capabilities");
    client.notify("initialized", {});
    initialized = true;
    if (result.capabilities.positionEncoding !== undefined && result.capabilities.positionEncoding !== "utf-16") throw new Error("Unsupported LSP position encoding");
    if (!isProvider(result.capabilities.documentSymbolProvider)) throw new Error("LSP document symbols are unsupported");
    await beforeOpen?.();
    client.notify("textDocument/didOpen", { textDocument: { uri, languageId, version: 1, text } });
    opened = true;
    return readSymbols(await client.request("textDocument/documentSymbol", { textDocument: { uri } }), uri);
  } finally {
    await client.close(initialized, opened ? uri : undefined);
  }
}

/** @param {unknown} value @returns {SymbolInformation[]} */
function readWorkspaceSymbols(value) {
  /** @type {SymbolInformation[]} */
  const symbols = [];
  for (const item of asArray(value)) {
    if (!isRecord(item) || typeof item.name !== "string" || !isUInteger(item.kind) || !isRecord(item.location)) throw new Error("Invalid LSP workspace symbol");
    // WorkspaceSymbol results may omit the range; they cannot be located without a resolve round trip.
    if (!Object.hasOwn(item.location, "range")) continue;
    /** @type {SymbolInformation} */
    const symbol = { name: item.name, kind: item.kind, location: readLocation(item.location) };
    if (typeof item.containerName === "string") symbol.containerName = item.containerName;
    symbols.push(symbol);
  }
  return symbols;
}

/**
 * Start one long-lived project server for workspace-wide symbol and reference queries.
 * Each request has its own deadline and stream budget; a failed server stays failed.
 * Returned locations are untrusted and must be confined by the caller.
 * `workspaceFolders: null` keeps the server from discovering projects in the root. `onRequest` answers
 * server requests, `onNotification` observes notifications, and `afterInitialize` runs before the
 * project is returned, with a notifier for server-specific project setup.
 * @param {{command: string, args: string[], cwd: string, env: NodeJS.ProcessEnv, rootUri: string | null, workspaceFolders?: null, initializationOptions?: object, configuration?: Record<string, unknown>, workspaceCapabilities?: object, experimentalCapabilities?: object, onRequest?: RequestResponder, onNotification?: (method: string, params: unknown) => void, afterInitialize?: (notify: (method: string, params: object) => void) => Promise<void>, timeoutMs?: number}} options
 */
async function openLspProject({
  command,
  args,
  cwd,
  env,
  rootUri,
  workspaceFolders,
  initializationOptions,
  configuration,
  workspaceCapabilities,
  experimentalCapabilities,
  onRequest,
  onNotification,
  afterInitialize,
  timeoutMs = PROJECT_REQUEST_TIMEOUT_MS,
}) {
  if (!Number.isSafeInteger(timeoutMs) || timeoutMs <= 0 || timeoutMs > MAX_TIMEOUT_MS) throw new Error("Invalid LSP request timeout");
  /** @type {Set<string>} */
  const diagnosed = new Set();
  /** @type {Map<string, Set<() => void>>} */
  const diagnosisWaiters = new Map();
  /** @param {string} method @param {unknown} params */
  const handleNotification = (method, params) => {
    onNotification?.(method, params);
    if (method !== "textDocument/publishDiagnostics" || !isRecord(params) || typeof params.uri !== "string") return;
    diagnosed.add(params.uri);
    for (const resolve of diagnosisWaiters.get(params.uri) ?? []) resolve();
    diagnosisWaiters.delete(params.uri);
  };
  const client = launch(command, args, cwd, env, timeoutMs, "request", handleNotification, configuration, onRequest);
  let initialized = false;
  let supportsReferences = false;
  /** @type {Record<string, unknown>} */
  let providers = {};
  try {
    const result = await client.request("initialize", {
      processId: process.pid,
      rootUri,
      workspaceFolders: workspaceFolders === null || rootUri === null ? null : [{ uri: rootUri, name: "workspace" }],
      capabilities: {
        general: { positionEncodings: ["utf-16"] },
        workspace: { ...workspaceCapabilities, symbol: {}, workspaceEdit: { documentChanges: true, resourceOperations: ["create"] }, ...(configuration ? { configuration: true } : {}) },
        textDocument: {
          references: {},
          publishDiagnostics: {},
          rename: { prepareSupport: true },
          codeAction: { codeActionLiteralSupport: { codeActionKind: { valueSet: ["refactor.extract", "refactor.move"] } }, resolveSupport: { properties: ["edit"] }, dataSupport: true, disabledSupport: true },
        },
        ...(experimentalCapabilities ? { experimental: experimentalCapabilities } : {}),
      },
      initializationOptions,
    });
    if (!isRecord(result) || !isRecord(result.capabilities)) {
      emitLspDiagnostic("initialize", "invalid_capabilities");
      throw new Error("Invalid LSP capabilities");
    }
    client.notify("initialized", {});
    initialized = true;
    const { capabilities } = result;
    providers = capabilities;
    if (capabilities.positionEncoding !== undefined && capabilities.positionEncoding !== "utf-16") {
      emitLspDiagnostic("initialize", "unsupported");
      throw new Error("Unsupported LSP position encoding");
    }
    if (!isProvider(capabilities.workspaceSymbolProvider)) {
      emitLspDiagnostic("initialize", "unsupported");
      throw new Error("LSP workspace queries are unsupported");
    }
    supportsReferences = isProvider(capabilities.referencesProvider);
    await afterInitialize?.((method, params) => client.notify(method, params));
  } catch (error) {
    await client.close(initialized, undefined);
    throw error;
  }
  let version = 0;
  const versions = new Map();
  return {
    alive: client.alive,
    // Some backends (for example, parser-only servers) offer symbols without semantic references.
    supportsReferences,
    refactorCapabilities: providers,
    /** @param {string} uri */
    documentVersion: uri => versions.get(uri),
    /** @param {{uri: string, languageId: string, text: string}} document */
    open({ uri, languageId, text }) {
      diagnosed.delete(uri);
      versions.set(uri, version + 1);
      client.notify("textDocument/didOpen", { textDocument: { uri, languageId, version: ++version, text } });
    },
    /** @param {{uri: string, text: string}} document */
    change({ uri, text }) {
      diagnosed.delete(uri);
      versions.set(uri, version + 1);
      client.notify("textDocument/didChange", { textDocument: { uri, version: ++version }, contentChanges: [{ text }] });
    },
    /**
     * Wait until the server publishes diagnostics for an opened document, which TypeScript does only after loading its project.
     * @param {string} uri @param {number} waitMs @returns {Promise<boolean>}
     */
    analyzed(uri, waitMs) {
      if (diagnosed.has(uri)) return Promise.resolve(true);
      return new Promise(resolve => {
        const waiters = diagnosisWaiters.get(uri) ?? new Set();
        diagnosisWaiters.set(uri, waiters);
        const done = () => {
          clearTimeout(timer);
          waiters.delete(done);
          resolve(diagnosed.has(uri));
        };
        const timer = setTimeout(done, waitMs);
        waiters.add(done);
      });
    },
    /** @param {string} uri */
    closeDocument(uri) {
      versions.delete(uri);
      client.notify("textDocument/didClose", { textDocument: { uri } });
    },
    /** @param {string} query */
    async workspaceSymbols(query) {
      const result = await client.request("workspace/symbol", { query });
      try {
        const symbols = readWorkspaceSymbols(result);
        emitLspDiagnostic("workspace_symbol", symbols.length ? "received_symbols" : "no_located_symbols");
        return symbols;
      } catch (error) {
        emitLspDiagnostic("workspace_symbol", "invalid_result");
        throw error;
      }
    },
    /** @param {string} uri @param {Position} position */
    async references(uri, position) {
      if (!supportsReferences) throw new Error("LSP references are unsupported");
      return asArray(await client.request("textDocument/references", { textDocument: { uri }, position, context: { includeDeclaration: false } })).map(readLocation);
    },
    /** @param {string} uri @param {Position} position @param {string} newName */
    async rename(uri, position, newName) {
      if (!isProvider(providers.renameProvider)) return null;
      try {
        if (isRecord(providers.renameProvider) && providers.renameProvider.prepareProvider === true) {
          const prepared = await client.request("textDocument/prepareRename", { textDocument: { uri }, position });
          if (prepared === null) throw new Error("Symbol cannot be renamed");
          if (!isRange(prepared) && !(isRecord(prepared) && (isRange(prepared.range) || prepared.defaultBehavior === true))) throw new Error("Invalid prepareRename result");
        }
        return await client.request("textDocument/rename", { textDocument: { uri }, position, newName });
      } catch (error) {
        if (error.code === -32601) return null;
        throw error;
      }
    },
    /** @param {string} uri @param {Range} range @param {string} kind */
    async codeActions(uri, range, kind) {
      if (!isProvider(providers.codeActionProvider)) return [];
      try {
        return asArray(await client.request("textDocument/codeAction", { textDocument: { uri }, range, context: { diagnostics: [], only: [kind], triggerKind: 1 } }));
      } catch (error) {
        if (error.code === -32601) return [];
        throw error;
      }
    },
    /** @param {Record<string, unknown>} action */
    async resolveCodeAction(action) {
      if (!isRecord(providers.codeActionProvider) || providers.codeActionProvider.resolveProvider !== true) return action;
      try {
        return await client.request("codeAction/resolve", action);
      } catch (error) {
        if (error.code === -32601) return null;
        throw error;
      }
    },
    // This computes edits only. In particular, _typescript.applyRefactoring creates files
    // before workspace/applyEdit and must never be invoked by the refactoring service.
    /** @param {Record<string, unknown>} args */
    async typeScriptRefactorEdits(args) {
      const commands = isRecord(providers.executeCommandProvider) ? providers.executeCommandProvider.commands : undefined;
      if (!Array.isArray(commands) || !commands.includes("typescript.tsserverRequest")) return null;
      try {
        return await client.request("workspace/executeCommand", { command: "typescript.tsserverRequest", arguments: ["getEditsForRefactor", args] });
      } catch (error) {
        if (error.code === -32601) return null;
        throw error;
      }
    },
    close: () => client.close(initialized, undefined),
  };
}

module.exports = {
  collectLspEvidence,
  collectLspDocumentSymbols,
  openLspProject,
  startLspEvidenceSession,
  emitLspDiagnostic,
  LSP_DIAGNOSTICS_NAMESPACE,
  MAX_LSP_DIAGNOSTICS,
  isLspDiagnosticMessage: (/** @type {string} */ message) => lspDiagnosticMessages.has(message),
  isPosition,
  isRange,
};
