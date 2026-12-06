import { afterEach, beforeEach, describe, expect, it } from "vitest";
import fs from "fs";
import http from "http";
import os from "os";
import path from "path";
import { spawnSync } from "child_process";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { checkMcpServers } = require("./check_mcp_servers.cjs");
const { LSP_WARMUP_ID, LSP_STALE_ID } = require("./lsp_mcp_common.cjs");
const SCRIPT_PATH = path.join(__dirname, "check_mcp_servers.cjs");

/**
 * Mock MCP gateway: /github succeeds; /datadog rejects initialize with HTTP 403.
 * @param {string} [expectedGithubAuth]
 * @param {number} [listenPort]
 */
async function startMockServer(expectedGithubAuth = "", listenPort = 0) {
  const requests = [];
  const server = http.createServer((req, res) => {
    let raw = "";
    req.on("data", chunk => (raw += chunk));
    req.on("end", () => {
      let data = {};
      try {
        data = JSON.parse(raw || "{}");
      } catch {
        data = {};
      }
      requests.push({ url: req.url, method: data.method, headers: req.headers });
      if (req.url.endsWith("/redirect")) {
        res.writeHead(302, { Location: "/mcp/github" });
        return res.end();
      }
      const send = (code, payload, sessionId) => {
        res.writeHead(code, { "Content-Type": "application/json", ...(sessionId ? { "Mcp-Session-Id": sessionId } : {}) });
        res.end(JSON.stringify(payload));
      };
      const id = data.id ?? 1;
      if (req.url.endsWith("/github")) {
        if (expectedGithubAuth && req.headers.authorization !== expectedGithubAuth) return send(400, { error: "wrong authorization header" });
        if (data.method === "initialize") return send(200, { jsonrpc: "2.0", id, result: {} }, "s1");
        if (data.method === "tools/list") {
          if (req.headers["mcp-session-id"] !== "s1") return send(400, { error: "missing session" });
          return send(200, { jsonrpc: "2.0", id, result: { tools: [] } });
        }
        return send(200, { jsonrpc: "2.0", id, result: {} });
      }
      if (req.url.endsWith("/rpc-error")) {
        if (data.method === "tools/list") return send(200, { jsonrpc: "2.0", id, error: { code: -32000, message: "backend down" } });
        return send(200, { jsonrpc: "2.0", id, result: {} });
      }
      if (req.url.endsWith("/datadog")) {
        if (data.method === "initialize") return send(403, { errors: ["Forbidden"] });
        return send(200, { jsonrpc: "2.0", id, result: {} });
      }
      send(404, { error: "not found" });
    });
  });
  await new Promise((resolve, reject) => server.once("error", reject).listen(listenPort, "127.0.0.1", resolve));
  const { port } = /** @type {import("net").AddressInfo} */ server.address();
  return { server, port, requests, url: name => `http://127.0.0.1:${port}/mcp/${name}` };
}

describe("check_mcp_servers.cjs", () => {
  let tmpdir;
  let mock;
  let lines;

  beforeEach(() => {
    tmpdir = fs.mkdtempSync(path.join(os.tmpdir(), "check-mcp-"));
    lines = [];
  });

  afterEach(async () => {
    if (mock) await new Promise(resolve => mock.server.close(resolve));
    mock = undefined;
    fs.rmSync(tmpdir, { recursive: true, force: true });
  });

  const writeConfig = content => {
    const file = path.join(tmpdir, "config.json");
    fs.writeFileSync(file, typeof content === "string" ? content : JSON.stringify(content));
    return file;
  };

  const run = (configPath, env = {}, extra = {}) =>
    checkMcpServers([configPath], {
      env,
      log: line => lines.push(line),
      logError: line => lines.push(line),
      sleep: async () => {},
      ...extra,
    });

  const output = () => lines.join("\n");

  it("requires exactly one argument", async () => {
    for (const args of [[], ["config.json", "http://localhost:8080"]]) {
      expect(await checkMcpServers(args, { log: () => {}, logError: () => {} })).toBe(1);
    }
  });

  it("rejects a missing configuration file", async () => {
    expect(await run(path.join(tmpdir, "missing.json"))).toBe(1);
    expect(output()).toContain("Gateway configuration file not found");
  });

  it("rejects invalid JSON with a content-free diagnostic", async () => {
    const file = writeConfig('{ "Authorization": "do-not-log-this-value",');
    expect(await run(file)).toBe(1);
    expect(output()).toContain("invalid JSON");
    expect(output()).toContain("sha256=");
    expect(output()).not.toContain("do-not-log-this-value");
  });

  it("rejects non-object mcpServers", async () => {
    expect(await run(writeConfig({ mcpServers: [] }))).toBe(1);
    expect(output()).toContain("mcpServers must be an object");
  });

  it.each([{ mcpServers: {} }, { mcpServers: null }, {}])("succeeds when no servers are configured (%j)", async config => {
    expect(await run(writeConfig(config))).toBe(0);
    expect(output()).toContain("No MCP servers configured");
  });

  it("fails when no servers can connect", async () => {
    const file = writeConfig({ mcpServers: { github: { type: "http", url: "http://127.0.0.1:1/mcp/github" } } });
    expect(await run(file)).toBe(1);
    expect(output()).toContain("github: failed to connect (required)");
  });

  it("prewarms only the authenticated LSP backend before returning from gateway setup", async () => {
    const config = writeConfig({ mcpServers: { lsp: { url: "http://localhost:8080/mcp/lsp", headers: { Authorization: "discovery" } } } });
    const calls = [];
    const postImpl = async (url, headers, raw) => {
      const rpc = JSON.parse(raw);
      calls.push([url, headers, rpc]);
      if (rpc.method === "initialize") return { status: "200", headers: { "mcp-session-id": "transport" }, body: "{}" };
      if (rpc.method === "notifications/initialized") return { status: "202", body: "" };
      if (rpc.method === "tools/call") return { status: "200", body: `event: message\ndata: ${JSON.stringify({ id: rpc.id, result: { isError: true, content: [{ type: "text", text: LSP_STALE_ID }] } })}\n\n` };
      return { status: "200", body: "{}" };
    };
    expect(await run(config, { GH_AW_MCP_GATEWAY_WARM_LSP: "1", MCP_GATEWAY_AGENT_ID: "primary" }, { postImpl })).toBe(0);
    expect(calls.map(([, , rpc]) => rpc.method)).toEqual(["ping", "initialize", "notifications/initialized", "tools/list", "tools/call"]);
    expect(calls.every(([, headers]) => headers.Authorization === "primary")).toBe(true);
    expect(calls.at(-1)).toEqual([
      "http://localhost:8080/mcp/lsp",
      { Authorization: "primary", "Mcp-Session-Id": "transport" },
      { jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "get_symbol", arguments: { id: LSP_WARMUP_ID } } },
    ]);
    calls.length = 0;
    expect(await run(config, {}, { postImpl })).toBe(0);
    expect(calls.map(([, , rpc]) => rpc.method)).toEqual(["ping", "initialize", "tools/list"]);
  });

  it("uses progressive timeouts and delays for failed probes", async () => {
    const timeouts = [];
    const delays = [];
    const postImpl = async (url, headers, payload, timeout) => {
      timeouts.push(timeout);
      return { status: "000", headers: null, body: "" };
    };
    const file = writeConfig({ mcpServers: { github: { url: "http://127.0.0.1:1/mcp/github" } } });
    expect(await run(file, {}, { postImpl, sleep: async ms => delays.push(ms) })).toBe(1);
    expect(timeouts).toEqual([10, 20, 30]);
    expect(delays).toEqual([2000, 4000]);
  });

  it("fails when only stdio servers are configured", async () => {
    const file = writeConfig({ mcpServers: { safeinputs: { type: "stdio", command: "gh" } } });
    expect(await run(file)).toBe(1);
    expect(output()).toContain("safeinputs: skipped (not HTTP)");
    expect(output()).toContain("No HTTP servers were successfully checked");
  });

  it("runs ping, initialize, and tools/list with the session ID", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { github: { url: mock.url("github"), headers: { Authorization: "test-key" } } } });
    expect(await run(file)).toBe(0);
    expect(mock.requests.map(r => r.method)).toEqual(["ping", "initialize", "tools/list"]);
    expect(mock.requests.every(r => r.headers.authorization === "test-key")).toBe(true);
    expect(output()).toContain("github: connected");
  });

  it("reports failure for a browser-forbidden port rejected by fetch", async () => {
    const file = writeConfig({ mcpServers: { github: { url: "http://127.0.0.1:6000/mcp/github", headers: { Authorization: "test-key" } } } });
    expect(await run(file)).toBe(1);
    expect(output()).toContain('Last error: "Ping failed: HTTP 000"');
  });

  it("does not follow redirects or send credentials to their target", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { github: { url: mock.url("redirect"), headers: { Authorization: "test-key" } } } });
    expect(await run(file)).toBe(1);
    expect(mock.requests.map(r => r.url)).toEqual(["/mcp/redirect", "/mcp/redirect", "/mcp/redirect"]);
    expect(output()).toContain('Last error: "Ping failed: HTTP 302"');
  });

  it("treats a JSON-RPC error from tools/list as a failure", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { "rpc-error": { url: mock.url("rpc-error") } } });
    expect(await run(file)).toBe(1);
    expect(output()).toContain('Last error: "JSON-RPC error: backend down"');
  });

  it("degrades optional server failures to warnings", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { github: { url: mock.url("github") }, datadog: { required: false, url: mock.url("datadog") } } });
    expect(await run(file)).toBe(0);
    expect(output()).toContain('Last error: "Initialize failed: HTTP 403"');
  });

  it("treats servers as required by default", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { github: { url: mock.url("github") }, datadog: { url: mock.url("datadog") } } });
    expect(await run(file)).toBe(1);
    expect(output()).toContain("datadog: failed to connect (required)");
  });

  it("fails when every optional server fails", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { datadog: { required: false, url: mock.url("datadog") } } });
    expect(await run(file)).toBe(1);
    expect(lines).toContain("Succeeded: 0, Failed: 1, Skipped: 0, Deferred: 0");
  });

  it("fails for a required null server even when another server connects", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { broken: null, github: { url: mock.url("github") } } });
    expect(await run(file)).toBe(1);
    expect(lines).toContain("ERROR: 1 required server(s) failed connectivity check");
    expect(lines).toContain("Succeeded: 1, Failed: 1, Skipped: 0, Deferred: 0");
    lines = [];
    expect(await run(file, { GH_AW_MCP_OPTIONAL_SERVERS: "broken" })).toBe(0);
    expect(output()).toContain("1 optional server(s) failed");
  });

  it("honors GH_AW_MCP_OPTIONAL_SERVERS only for listed servers", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { github: { url: mock.url("github") }, datadog: { url: mock.url("datadog") } } });
    expect(await run(file, { GH_AW_MCP_OPTIONAL_SERVERS: "grafana,datadog" })).toBe(0);
    expect(output()).toContain("non-critical MCP server unavailable, continuing without it");
    lines = [];
    expect(await run(file, { GH_AW_MCP_OPTIONAL_SERVERS: "grafana" })).toBe(1);
  });

  it("defers the awf-enclave server without probing it", async () => {
    let calls = 0;
    const postImpl = async () => {
      calls++;
      return { status: "503", headers: null, body: "{}" };
    };
    const file = writeConfig({ mcpServers: { "awf-enclave": { url: "http://127.0.0.1:8080/mcp/awf-enclave" } } });
    expect(await run(file, { GH_AW_MCP_DEFERRED_SERVERS: "awf-enclave" }, { postImpl })).toBe(0);
    expect(calls).toBe(0);
    expect(output()).toContain("awf-enclave: deferred until its AWF-owned backend starts");
  });

  it("keeps healthy required servers passing alongside a deferred enclave", async () => {
    mock = await startMockServer();
    const file = writeConfig({ mcpServers: { "awf-enclave": { url: mock.url("awf-enclave") }, github: { url: mock.url("github") } } });
    expect(await run(file, { GH_AW_MCP_DEFERRED_SERVERS: "awf-enclave" })).toBe(0);
  });

  it.each([
    ["awf-enclave", {}],
    ["github", { GH_AW_MCP_DEFERRED_SERVERS: "github" }],
  ])("probes %s when it is not a compiler-owned deferral", async (name, env) => {
    let calls = 0;
    const postImpl = async () => {
      calls++;
      return { status: "503", headers: null, body: "{}" };
    };
    const file = writeConfig({ mcpServers: { [name]: { url: `http://127.0.0.1:8080/mcp/${name}` } } });
    expect(await run(file, env, { postImpl })).toBe(1);
    expect(calls).toBeGreaterThan(0);
    expect(output()).toContain("failed to connect (required)");
  });

  it("uses the enclave check identity for github when configured", async () => {
    mock = await startMockServer("test-enclave-agent-id");
    const file = writeConfig({ mcpServers: { github: { url: mock.url("github"), headers: { Authorization: "primary-test-key" } } } });
    expect(await run(file, { GH_AW_MCP_GITHUB_CHECK_AGENT_ID: "test-enclave-agent-id" })).toBe(0);
  });

  it("reaches the MCP probe for Node-compatible JSON that jq rejects", async () => {
    mock = await startMockServer();
    // JSON.parse accepts this escaped lone surrogate in unused server metadata; jq does not.
    const file = writeConfig(`{"mcpServers":{"github":{"url":"${mock.url("github")}","description":"\\ud800"}}}`);
    expect(await run(file)).toBe(0);
    expect(output()).toContain("github: connected");
  });

  it("runs as a CLI and sets the exit code", () => {
    const file = writeConfig({ mcpServers: {} });
    const ok = spawnSync(process.execPath, [SCRIPT_PATH, file], { encoding: "utf8" });
    expect(ok.status).toBe(0);
    expect(ok.stderr).toContain("No MCP servers configured");
    const usage = spawnSync(process.execPath, [SCRIPT_PATH], { encoding: "utf8" });
    expect(usage.status).toBe(1);
    expect(usage.stderr).toContain("Usage:");
  });
});
