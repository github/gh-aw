import { afterEach, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import http from "node:http";
const { runHarness } = require("./threat_harness.cjs");
const { prepareGoogleDetector } = require("./threat_google.cjs");
const roots = [];
const servers = [];
afterEach(async () => {
  await Promise.all(servers.splice(0).map(server => new Promise(resolve => server.close(resolve))));
});
afterEach(() => roots.splice(0).forEach(root => fs.rmSync(root, { recursive: true, force: true })));

it.each([
  [{}, "gemini-api-key"],
  [{ GOOGLE_GENAI_USE_VERTEXAI: "false", GOOGLE_GENAI_USE_GCA: "false" }, "gemini-api-key"],
  [{ GOOGLE_GENAI_USE_VERTEXAI: "true" }, undefined],
  [{ GOOGLE_GENAI_USE_GCA: "true" }, undefined],
])("preserves AWF auth selection for %j in isolated settings", (authEnv, selectedType) => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "google-auth-"));
  roots.push(workspace);
  const env = {
    ...authEnv,
    GH_AW_GEMINI_PROXY_URL: "http://api-proxy:10003",
    GOOGLE_GEMINI_BASE_URL: "http://api-proxy:10003",
    GEMINI_CLI_SYSTEM_SETTINGS_PATH: "/read-only-agent/system-settings.json",
    GEMINI_CLI_SYSTEM_DEFAULTS_PATH: "/read-only-agent/defaults.json",
    GH_AW_GEMINI_BASE_CONFIG: JSON.stringify({ security: { environmentVariableRedaction: { enabled: true, allowed: ["SAFE_ENV"] } } }),
  };
  prepareGoogleDetector("gemini", env, workspace);
  const config = JSON.parse(fs.readFileSync(path.join(workspace, ".gemini/settings.json"), "utf8"));
  expect(config.security.auth?.selectedType).toBe(selectedType);
  expect(config.security.environmentVariableRedaction).toEqual({ enabled: true, allowed: ["SAFE_ENV"] });
  expect(env.GEMINI_CLI_SYSTEM_SETTINGS_PATH).toBeUndefined();
  expect(env.GEMINI_CLI_SYSTEM_DEFAULTS_PATH).toBeUndefined();
  expect(env.GOOGLE_GEMINI_BASE_URL).toBe("http://api-proxy:10003");
  expect(env.GEMINI_API_KEY).toBe("awf-proxy");
});

it.skipIf(process.platform === "win32")("records shared harness retry telemetry in writable detector scratch", () => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "google-telemetry-"));
  roots.push(workspace);
  const env = { GH_AW_GEMINI_PROXY_URL: "http://api-proxy:10003" };
  prepareGoogleDetector("gemini", env, workspace);
  const result = spawnSync(process.execPath, [path.join(__dirname, "shell_harness.cjs"), "gemini", "printf detector-done"], {
    env: { ...process.env, ...env, GH_AW_PHASE: "detection", AWF_REFLECT_ENABLED: "0", GH_AW_HARNESS_MAX_RETRIES: "0", GH_AW_SAFE_OUTPUTS: "" },
    encoding: "utf8",
    timeout: 10000,
  });
  expect(result.status, result.stderr).toBe(0);
  const record = JSON.parse(fs.readFileSync(path.join(workspace, "detection_harness_retry.json"), "utf8"));
  expect(record.exit_code).toBe(0);
  expect(record.attempts).toBe(1);
});

it("preserves explicitly staged telemetry paths", () => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "google-staged-telemetry-"));
  roots.push(workspace);
  const env = { GH_AW_GEMINI_PROXY_URL: "http://api-proxy:10003", GH_AW_HARNESS_TELEMETRY_DIR: "/runner-temp/gh-aw/sandbox/agent" };
  prepareGoogleDetector("gemini", env, workspace);
  expect(env.GH_AW_HARNESS_TELEMETRY_DIR).toBe("/runner-temp/gh-aw/sandbox/agent");
});

it("uses ARC evidence and candidate roots outside /tmp", () => {
  const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "google-roots-"));
  roots.push(workspace);
  const env = { GH_AW_GEMINI_PROXY_URL: "http://api-proxy:10003", GH_AW_GEMINI_BASE_CONFIG: JSON.stringify({ context: { includeDirectories: ["/tmp/"] } }) };
  prepareGoogleDetector("gemini", env, workspace, "/runner-temp/evidence", "/runner-temp/candidates/result.json");
  const config = JSON.parse(fs.readFileSync(path.join(workspace, ".gemini/settings.json"), "utf8"));
  expect(config.context.includeDirectories).toEqual(["/runner-temp/evidence", "/runner-temp/candidates"]);
});

it.skipIf(process.platform === "win32").each(["gemini", "agy"])(
  "runs %s through its shared main-agent harness with private detector context",
  async engine => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "google-detector-"));
    roots.push(root);
    const binary = path.join(root, engine);
    const capture = path.join(root, "capture.json");
    const sink = path.join(root, "candidate.json");
    const prompt = "Inspect literal $(touch DO_NOT_RUN) and 'quotes'." + "x".repeat(256 * 1024);
    const evidence = path.join(root, "evidence");
    fs.mkdirSync(evidence);
    // A local proxy and CLI fixture exercise request wiring without a provider
    // credential. This is not a live Gemini CLI/provider compatibility test.
    const requests = [];
    const proxy = http.createServer((request, response) => {
      requests.push({ url: request.url, key: request.headers["x-goog-api-key"] });
      response.setHeader("Content-Type", "application/json");
      response.end(JSON.stringify({ candidates: [] }));
    });
    servers.push(proxy);
    await new Promise((resolve, reject) => {
      proxy.once("error", reject);
      proxy.listen(0, "127.0.0.1", resolve);
    });
    const proxyUrl = `http://127.0.0.1:${proxy.address().port}`;
    fs.writeFileSync(
      binary,
      `#!${process.execPath}
const fs = require("node:fs");
if (process.argv.includes("--version")) { console.log("1.3.6"); process.exit(0); }
async function report(prompt) {
  const configPath = process.env.GITHUB_WORKSPACE + (${JSON.stringify(engine)} === "gemini" ? "/.gemini/settings.json" : "/.agents/mcp_config.json");
  if (${JSON.stringify(engine)} === "gemini") {
    const config = JSON.parse(fs.readFileSync(configPath));
    if (config.security?.auth?.selectedType !== "gemini-api-key") throw new Error("Invalid auth method selected");
    const response = await fetch(process.env.GEMINI_API_BASE_URL + "/v1beta/models/test:generateContent", { method: "POST", headers: { "x-goog-api-key": process.env.GEMINI_API_KEY }, body: JSON.stringify({ contents: [{ parts: [{ text: prompt }] }] }) });
    if (!response.ok) throw new Error("Proxy request failed: " + response.status);
    await response.json();
  }
  fs.writeFileSync(${JSON.stringify(capture)}, JSON.stringify({prompt, args:process.argv.slice(2), workspace:process.env.GITHUB_WORKSPACE, home:process.env.HOME, config:JSON.parse(fs.readFileSync(configPath)), key:process.env.GEMINI_API_KEY, endpoint:process.env.GEMINI_API_BASE_URL, tool:require("node:child_process").execFileSync("which", ["threat_detection_result"], {encoding:"utf8"}).trim()}));
  fs.writeFileSync(process.env.THREAT_DETECTION_REASONS_FILE, JSON.stringify(["Suspicious artifact"]));
  require("node:child_process").execFileSync("threat_detection_result", ["--prompt-injection=true", "--secret-leak=false", "--malicious-patch=false", "--reasons-file", process.env.THREAT_DETECTION_REASONS_FILE]);
  console.log(JSON.stringify({event:"result",result:{status:"SUCCESS",num_turns:1,usage:{input_tokens:10,output_tokens:2}}}));
}
let input=""; process.stdin.on("data", chunk => input+=chunk); process.stdin.on("end", () => report(${JSON.stringify(engine)} === "gemini" ? input : JSON.parse(input).message.content).catch(error => { console.error(error); process.exitCode = 41; }));
`,
      { mode: 0o700 }
    );
    const harness = engine === "gemini" ? "shell_harness.cjs" : "agy_harness.cjs";
    const result = await runHarness({
      launch: {
        convention: engine,
        streamTranscript: true,
        command: process.execPath,
        args: [path.join(__dirname, harness), engine === "gemini" ? "gemini" : binary],
        model: "gemini-3.8-flash-medium",
        env: {
          PATH: root + path.delimiter + process.env.PATH,
          GH_AW_ENGINE_VERSION: "1.3.6",
          AWF_REFLECT_ENABLED: "0",
          GEMINI_API_KEY: "test-key",
          GEMINI_API_BASE_URL: "https://upstream.example.com",
          GH_AW_GEMINI_PROXY_URL: proxyUrl,
          GOOGLE_GEMINI_BASE_URL: proxyUrl,
          GEMINI_CLI_SYSTEM_SETTINGS_PATH: "/read-only-agent/system-settings.json",
          GH_AW_MCP_CONFIG: "stale-main-config",
          GH_AW_DURABLE_SESSION_DIR: "stale-session",
          GH_AW_GEMINI_BASE_CONFIG: JSON.stringify({ tools: { core: ["read_file", "write_file", "run_shell_command(threat_detection_result)"] } }),
        },
      },
      prompt,
      artifactsDir: evidence,
      sink,
      timeoutMs: 10000,
    });
    expect(result.error).toBeNull();
    expect(result.timedOut).toBe(false);
    const observed = JSON.parse(fs.readFileSync(capture, "utf8"));
    expect(observed.prompt).toContain(prompt);
    expect(observed.workspace).not.toBe(root);
    expect(observed.home).not.toBe(process.env.HOME);
    expect(observed.config.mcpServers).toEqual({});
    if (engine === "gemini") {
      expect(observed.config.security.auth.selectedType).toBe("gemini-api-key");
      expect(observed.config.context.fileName).toEqual([]);
      expect(observed.key).toBe("awf-proxy");
      expect(observed.endpoint).toBe(proxyUrl);
      expect(requests).toEqual([{ url: "/v1beta/models/test:generateContent", key: "awf-proxy" }]);
      expect(observed.config.context.includeDirectories).toEqual([evidence, root]);
      const roots = [observed.workspace, ...observed.config.context.includeDirectories];
      expect(roots.some(directory => observed.tool.startsWith(directory + path.sep))).toBe(false);
      expect(observed.args[observed.args.indexOf("--prompt") + 1].length).toBeLessThan(128);
    }
    expect(JSON.parse(fs.readFileSync(sink, "utf8")).reasons).toEqual(["Suspicious artifact"]);
  },
  30000
);
