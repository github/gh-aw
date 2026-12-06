// @ts-check
"use strict";

/**
 * check_mcp_servers.cjs
 *
 * Performs basic functionality checks on MCP servers configured by the MCP gateway.
 * Sends an MCP ping + initialize + tools/list request to each server to verify backend connectivity.
 *
 * Resilience:
 * - Progressive timeout: 10s, 20s, 30s across retry attempts
 * - Progressive delay: 2s, 4s between retry attempts
 * - Up to 3 attempts per server
 * Protocol: ping verifies basic connectivity; initialize establishes the session (capturing
 * Mcp-Session-Id); tools/list checks registered tool discovery. With the pinned gateway,
 * discovery and authenticated tool calls use different stdio connections.
 *
 * Usage: node check_mcp_servers.cjs GATEWAY_CONFIG_PATH
 *
 * Optional environment variables:
 * - GH_AW_MCP_OPTIONAL_SERVERS: comma-separated names of non-critical servers. The gateway output
 *   does not echo the `required` flag, so the caller forwards servers declared `required: false`.
 * - GH_AW_MCP_DEFERRED_SERVERS: comma-separated deferred servers (only `awf-enclave` is honored).
 * - GH_AW_MCP_GITHUB_CHECK_AGENT_ID: Authorization value used to probe the `github` server.
 * - GH_AW_MCP_GATEWAY_WARM_LSP: compiler-owned switch to prewarm the authenticated `lsp` backend.
 *
 * Exit codes:
 *   0 - At least one server connected and no required servers failed (optional failures are warnings)
 *   1 - Invalid arguments, configuration file issues, no successful connections, or required server failures
 */

// Ensures global.core is available when running outside github-script context
require("./shim.cjs");

const fs = require("fs");
const { createHash } = require("crypto");
const { LSP_WARMUP_ID, LSP_STALE_ID } = require("./lsp_mcp_common.cjs");

const MAX_RETRIES = 3;
const DEFERRABLE_SERVER = "awf-enclave";
const PING_PAYLOAD = '{"jsonrpc":"2.0","id":1,"method":"ping"}';
const INIT_PAYLOAD = '{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"capabilities":{},"clientInfo":{"name":"check-mcp-servers","version":"1.0.0"},"protocolVersion":"2024-11-05"}}';
const TOOLS_LIST_PAYLOAD = '{"jsonrpc":"2.0","id":3,"method":"tools/list"}';
const INITIALIZED_PAYLOAD = '{"jsonrpc":"2.0","method":"notifications/initialized"}';
const LSP_WARMUP_PAYLOAD = JSON.stringify({ jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "get_symbol", arguments: { id: LSP_WARMUP_ID } } });

/** @param {string} body */
function isLspWarmupResponse(body) {
  for (const candidate of [
    body,
    ...body
      .split(/\r?\n/u)
      .filter(line => line.startsWith("data:"))
      .map(line => line.slice(5)),
  ]) {
    try {
      const { id, result } = JSON.parse(candidate);
      if (id === 4 && result?.isError === true && result.content?.[0]?.text === LSP_STALE_ID) return true;
    } catch {
      // The gateway can wrap the JSON-RPC result in an SSE event.
    }
  }
  return false;
}

/**
 * @typedef {Object} CheckOptions
 * @property {NodeJS.ProcessEnv} [env]
 * @property {(line: string) => void} [log]
 * @property {(line: string) => void} [logError]
 * @property {typeof postJSON} [postImpl]
 * @property {(ms: number) => Promise<void>} [sleep]
 */

/**
 * @param {string | undefined} list
 * @returns {Set<string>}
 */
function parseServerList(list) {
  return new Set((list || "").split(",").filter(Boolean));
}

/**
 * Parses the gateway output with the same JSON parser used at gateway startup.
 * Diagnostics never include configuration contents, which may contain credentials.
 * @param {string} configPath
 * @returns {{ servers: Record<string, any> | null } | { error: string }}
 */
function readGatewayConfig(configPath) {
  /** @type {Buffer} */
  let bytes;
  try {
    bytes = fs.readFileSync(configPath);
  } catch (error) {
    const code = error && typeof error === "object" && "code" in error ? error.code : "unknown error";
    return { error: `cannot read file (${code})` };
  }

  let config;
  try {
    config = JSON.parse(bytes.toString("utf8"));
  } catch {
    // SyntaxError messages can quote configuration values, including credentials.
    return { error: `invalid JSON (bytes=${bytes.length}, sha256=${createHash("sha256").update(bytes).digest("hex")})` };
  }

  const servers = config?.mcpServers;
  if (servers == null) return { servers: null };
  if (typeof servers !== "object" || Array.isArray(servers)) return { error: "mcpServers must be an object" };
  return { servers };
}

/**
 * @param {any} err
 * @returns {string}
 */
function describeConnectionError(err) {
  if (err?.name === "TimeoutError" || err?.name === "AbortError") return "Connection timeout";
  const code = err?.cause?.code || err?.code;
  if (code === "ECONNREFUSED") return "Connection refused";
  if (code === "ETIMEDOUT" || code === "UND_ERR_CONNECT_TIMEOUT") return "Connection timeout";
  if (code === "ENOTFOUND" || code === "EAI_AGAIN") return "DNS resolution failed";
  const message = String(err?.cause?.message || err?.message || err);
  return `Connection error: ${message.slice(0, 100)}`;
}

/**
 * Sends one JSON-RPC request. Network failures resolve with status "000".
 * @param {string} url
 * @param {Record<string, string>} headers
 * @param {string} payload
 * @param {number} timeoutSeconds
 * @returns {Promise<{ status: string, headers: import("http").IncomingHttpHeaders | null, body: string, error?: unknown }>}
 */
async function postJSON(url, headers, payload, timeoutSeconds) {
  try {
    const target = new URL(url);
    if (target.protocol !== "http:" && target.protocol !== "https:") throw new Error("Unsupported protocol");
    const response = await fetch(target, {
      method: "POST",
      headers: { "Content-Type": "application/json", Accept: "application/json, text/event-stream", ...headers },
      body: payload,
      redirect: "manual",
      signal: AbortSignal.timeout(timeoutSeconds * 1000),
    });
    return { status: String(response.status), headers: Object.fromEntries(response.headers), body: await response.text() };
  } catch (error) {
    return { status: "000", headers: null, body: "", error };
  }
}

/**
 * Runs ping → initialize → tools/list against one server with retries.
 * @param {string} url
 * @param {string} authorization
 * @param {typeof postJSON} postImpl
 * @param {(ms: number) => Promise<void>} sleep
 * @param {(line: string) => void} log
 * @param {boolean} warmLsp
 * @returns {Promise<{ success: boolean, lastError: string }>}
 */
async function probeServer(url, authorization, postImpl, sleep, log, warmLsp) {
  let lastError = "";
  for (let attempt = 0; attempt < MAX_RETRIES; attempt++) {
    const timeout = 10 + attempt * 10;
    if (attempt > 0) {
      const delay = 2 * attempt;
      log(`  Retry ${attempt}/${MAX_RETRIES} after ${delay}s delay (timeout: ${timeout}s)...`);
      await sleep(delay * 1000);
    } else {
      log(`  Attempting connection (timeout: ${timeout}s)...`);
    }

    /** @type {Record<string, string>} */
    const headers = authorization ? { Authorization: authorization } : {};

    const ping = await postImpl(url, headers, PING_PAYLOAD, timeout);
    if (ping.status !== "200") {
      lastError = `Ping failed: HTTP ${ping.status}`;
      continue;
    }

    const init = await postImpl(url, headers, INIT_PAYLOAD, timeout);
    if (init.status !== "200") {
      lastError = `Initialize failed: HTTP ${init.status}`;
      continue;
    }
    const sessionId = init.headers?.["mcp-session-id"] || "";
    const sessionHeaders = sessionId ? { ...headers, "Mcp-Session-Id": Array.isArray(sessionId) ? sessionId[0] : sessionId } : headers;
    if (warmLsp) {
      const initialized = await postImpl(url, sessionHeaders, INITIALIZED_PAYLOAD, timeout);
      if (!/^2\d\d$/u.test(initialized.status)) {
        lastError = `LSP initialization handshake failed: HTTP ${initialized.status}`;
        continue;
      }
    }

    const tools = await postImpl(url, sessionHeaders, TOOLS_LIST_PAYLOAD, timeout);
    if (tools.status === "200") {
      /** @type {any} */
      let rpcError = null;
      try {
        rpcError = JSON.parse(tools.body)?.error ?? null;
      } catch {
        // Non-JSON bodies (for example SSE streams) carry no JSON-RPC error object.
        rpcError = null;
      }
      if (rpcError === null || rpcError === false) {
        if (warmLsp) {
          // Use the agent principal; the gateway keys stdio connections by Authorization,
          // not the HTTP MCP session ID. Do not wait for language indexing in this step.
          const launched = await postImpl(url, sessionHeaders, LSP_WARMUP_PAYLOAD, timeout);
          if (launched.status !== "200" || !isLspWarmupResponse(launched.body)) {
            lastError = `LSP backend warm-up was not acknowledged (HTTP ${launched.status})`;
            continue;
          }
        }
        return { success: true, lastError };
      }
      const detail = rpcError !== null && typeof rpcError === "object" && rpcError.message != null ? rpcError.message : rpcError;
      lastError = `JSON-RPC error: ${typeof detail === "string" ? detail : JSON.stringify(detail)}`;
    } else if (tools.status === "000") {
      lastError = describeConnectionError(tools.error);
    } else {
      lastError = `HTTP ${tools.status}`;
    }
  }
  return { success: false, lastError };
}

/**
 * @param {string[]} args - GATEWAY_CONFIG_PATH
 * @param {CheckOptions} [options]
 * @returns {Promise<number>} process exit code
 */
async function checkMcpServers(args, options = {}) {
  const env = options.env || process.env;
  const log = options.log || (line => core.info(line));
  const logError = options.logError || (line => core.error(line));
  const postImpl = options.postImpl || postJSON;
  const sleep = options.sleep || (ms => new Promise(resolve => setTimeout(resolve, ms)));
  const printTiming = (/** @type {number} */ start, /** @type {string} */ label) => log(`⏱️  TIMING: ${label} took ${Date.now() - start}ms`);

  if (args.length !== 1) {
    logError("Usage: check_mcp_servers.cjs GATEWAY_CONFIG_PATH");
    return 1;
  }
  const [configPath] = args;

  const optionalServers = parseServerList(env.GH_AW_MCP_OPTIONAL_SERVERS);
  const deferredServers = parseServerList(env.GH_AW_MCP_DEFERRED_SERVERS);
  // Deferral is a closed compiler-owned lifecycle contract. Do not allow this
  // internal environment variable to suppress checks for arbitrary MCP servers.
  const isDeferred = (/** @type {string} */ name) => name === DEFERRABLE_SERVER && deferredServers.has(name);

  const scriptStart = Date.now();
  log("Checking MCP servers...");
  log("");

  const configStart = Date.now();
  let isFile = false;
  try {
    isFile = fs.statSync(configPath).isFile();
  } catch {
    // A missing or unreadable path is reported as not found below.
    isFile = false;
  }
  if (!isFile) {
    logError(`ERROR: Gateway configuration file not found: ${JSON.stringify(configPath)}`);
    return 1;
  }

  const parsed = readGatewayConfig(configPath);
  if ("error" in parsed) {
    logError(`ERROR: Failed to parse mcpServers from configuration file: ${parsed.error}`);
    return 1;
  }
  const servers = parsed.servers || {};
  const names = Object.keys(servers).sort();
  if (names.length === 0) {
    log("No MCP servers configured");
    return 0;
  }

  printTiming(configStart, "Configuration validation");
  log("");

  let succeeded = 0;
  let failed = 0;
  let skipped = 0;
  let deferred = 0;
  let requiredFailed = 0;

  for (const name of names) {
    const serverStart = Date.now();
    const server = servers[name];
    // Servers are required by default; `required: false` or GH_AW_MCP_OPTIONAL_SERVERS
    // degrades failures to warnings.
    const required = server?.required !== false && !optionalServers.has(name);

    if (server === null) {
      log(`⚠ ${name}: configuration is null`);
      failed++;
      if (required) requiredFailed++;
      continue;
    }

    if (isDeferred(name)) {
      log(`↷ ${name}: deferred until its AWF-owned backend starts`);
      deferred++;
      continue;
    }

    const url = typeof server?.url === "string" ? server.url : "";
    if (!url || url === "null") {
      log(`⚠ ${name}: skipped (not HTTP)`);
      skipped++;
      continue;
    }

    let authorization = typeof server?.headers?.Authorization === "string" ? server.headers.Authorization : "";
    if (name === "github" && env.GH_AW_MCP_GITHUB_CHECK_AGENT_ID) {
      authorization = env.GH_AW_MCP_GITHUB_CHECK_AGENT_ID;
    }

    const warmLsp = name === "lsp" && env.GH_AW_MCP_GATEWAY_WARM_LSP === "1";
    const result = await probeServer(url, warmLsp ? env.MCP_GATEWAY_AGENT_ID || authorization : authorization, postImpl, sleep, log, warmLsp);
    if (result.success) {
      log(`✓ ${name}: connected`);
      succeeded++;
    } else {
      if (required) {
        log(`✗ ${name}: failed to connect (required)`);
        requiredFailed++;
      } else {
        log(`⚠ ${name}: non-critical MCP server unavailable, continuing without it`);
      }
      log(`  URL: ${JSON.stringify(url)}`);
      log(`  Last error: ${JSON.stringify(result.lastError)}`);
      log(`  Retries attempted: ${MAX_RETRIES}`);
      failed++;
    }

    printTiming(serverStart, `Server check for ${name}`);
    log("");
  }

  printTiming(scriptStart, "Overall MCP server checks");
  log("");

  if (requiredFailed > 0) {
    log(`ERROR: ${requiredFailed} required server(s) failed connectivity check`);
    log(`Succeeded: ${succeeded}, Failed: ${failed}, Skipped: ${skipped}, Deferred: ${deferred}`);
    log("");
    log("One or more startup-critical MCP servers failed ping/initialize/tools/list");
    log("after multiple retry attempts with progressive timeouts (10s, 20s, 30s).");
    log("");
    log("Common causes:");
    log("  - Invalid or expired credentials (for example HTTP 401/403 on initialize)");
    log("  - MCP server unavailable or rejecting requests");
    log("  - Network connectivity or DNS issues");
    log("");
    log("Check the MCP server output above and individual server logs for more details.");
    return 1;
  }
  if (succeeded === 0 && failed === 0 && deferred > 0) {
    log(`✓ Deferred ${deferred} late-starting server(s) to their owner readiness checks`);
    return 0;
  }
  if (succeeded === 0 && failed === 0) {
    log("ERROR: No HTTP servers were successfully checked");
    log("This could indicate:");
    log("  - No HTTP-type MCP servers were configured");
    log("  - All configured servers are stdio-type (which are skipped by this check)");
    log("");
    log("If you expected HTTP servers to be configured, check the gateway configuration.");
    return 1;
  }
  if (succeeded === 0) {
    log(`ERROR: All ${failed} optional server(s) failed; no successful connections`);
    log(`Succeeded: 0, Failed: ${failed}, Skipped: ${skipped}, Deferred: ${deferred}`);
    log("");
    log("All configured HTTP MCP servers are optional but none connected successfully.");
    log("At least one server must connect for the gateway to be considered healthy.");
    log("");
    log("Check the MCP server output above and individual server logs for more details.");
    return 1;
  }
  if (failed > 0) {
    log(`WARNING: ${failed} optional server(s) failed connectivity check; continuing startup`);
    log(`✓ Checks completed with warnings (${succeeded} succeeded, ${failed} failed, ${skipped} skipped, ${deferred} deferred)`);
  } else {
    log(`✓ All checks passed (${succeeded} succeeded, ${skipped} skipped, ${deferred} deferred)`);
  }
  return 0;
}

if (require.main === module) {
  checkMcpServers(process.argv.slice(2))
    .then(code => {
      process.exitCode = code;
    })
    .catch(error => {
      core.setFailed(`ERROR: MCP server check failed unexpectedly: ${error instanceof Error ? error.message : String(error)}`);
    });
}

module.exports = { checkMcpServers, readGatewayConfig, describeConnectionError };
