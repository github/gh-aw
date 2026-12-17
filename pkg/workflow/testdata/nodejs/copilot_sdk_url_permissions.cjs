"use strict";

const assert = require("node:assert/strict");
const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const { parseCopilotSDKToolConfig } = require("../../../../actions/setup/js/copilot_sdk_tool_config.cjs");
const { buildCopilotSDKPermissionHandler, parsePermissionConfigFromServerArgs } = require("../../../../actions/setup/js/copilot_sdk_permissions.cjs");
const { digestCopilotSDKMCPConfig } = require("../../../../actions/setup/js/copilot_sdk_mcp_config.cjs");

const [, , serverArgsJSON, configJSON, expected, stateDir] = process.argv;
const serverArgs = JSON.parse(serverArgsJSON);
assert.ok(Array.isArray(serverArgs));
assert.ok(serverArgs.includes("--headless"));
const serverPermissions = parsePermissionConfigFromServerArgs(serverArgsJSON);
assert.ok(serverPermissions.allowedTools.includes("shell(curl:*)"));
assert.ok(!serverPermissions.allowAllTools);
const config = parseCopilotSDKToolConfig(configJSON);
assert.equal(config.capabilities.bash, true);
assert.equal(config.capabilities.webFetch, false);
assert.ok(!config.permissions.allowedTools.includes("web_fetch"));

const approveAll = () => ({ kind: "approve-once" });
const handler = buildCopilotSDKPermissionHandler(config.permissions, approveAll);
const url = { kind: "url", url: "https://example.com/" };
assert.equal(Boolean(config.permissions.allowAllUrls), expected === "approve-once");
if (serverArgs.includes("--agent")) {
  assert.equal(serverArgs[serverArgs.indexOf("--agent") + 1], 'x"],"--allow-all-urls","--deny-url');
  assert.ok(!serverArgs.includes("--allow-all-urls"));
}
assert.equal(handler({ kind: "shell", fullCommandText: `curl ${url.url}` }).kind, "approve-once");
assert.equal(handler({ kind: "shell", fullCommandText: `wget ${url.url}` }).kind, "reject");
assert.equal(handler(url).kind, expected);
assert.equal(handler({ kind: "url", url: "https://blocked.example.com/" }).kind, expected);

const mcpOnly = buildCopilotSDKPermissionHandler(config.permissions, approveAll, { mcpOnly: true });
assert.equal(mcpOnly(url).kind, "reject");
assert.equal(buildCopilotSDKPermissionHandler({ allowedTools: ["web_fetch"] }, approveAll)(url).kind, "approve-once");

const promptPath = path.join(stateDir, "prompt.txt");
fs.writeFileSync(promptPath, "test");
const mcpSource = JSON.stringify({ mcpServers: {} });
const mcpDir = path.join(stateDir, "gh-aw", "mcp-config");
fs.mkdirSync(mcpDir, { recursive: true, mode: 0o700 });
fs.writeFileSync(path.join(mcpDir, "copilot-sdk.json"), mcpSource);
const env = {
  PATH: process.env.PATH,
  HOME: stateDir,
  TMPDIR: stateDir,
  RUNNER_TEMP: stateDir,
  GITHUB_WORKSPACE: stateDir,
  GITHUB_RUN_ID: "1",
  GITHUB_RUN_ATTEMPT: "1",
  GITHUB_JOB: "agent",
  GH_AW_SESSION_STATE_BASE_DIR: path.join(stateDir, "session-state"),
  GH_AW_PROMPT: promptPath,
  COPILOT_SDK_URI: "http://127.0.0.1:3002",
  COPILOT_CONNECTION_TOKEN: "test-token",
  GH_AW_COPILOT_SDK_SERVER_ARGS: serverArgsJSON,
  GH_AW_COPILOT_SDK_TOOL_CONFIG: configJSON,
  GH_AW_COPILOT_SDK_MULTI_PROVIDER_JSON: JSON.stringify({
    model: "test-model",
    providers: [{ name: "test-provider", type: "openai", baseUrl: "http://127.0.0.1:3003" }],
    models: [{ id: "test-model", provider: "test-provider" }],
  }),
  TEST_EXPECTED_URL_DECISION: expected,
};
env.GH_AW_COPILOT_SDK_MCP_CONFIG_SHA256 = digestCopilotSDKMCPConfig(mcpSource, env);
const driver = require.resolve("../../../../actions/setup/js/copilot_sdk_driver.cjs");
const preload = path.join(__dirname, "copilot_sdk_url_permissions_sdk.cjs");
const result = spawnSync(process.execPath, ["--require", preload, driver], {
  cwd: stateDir,
  env,
  encoding: "utf8",
  timeout: 10000,
});
assert.equal(result.status, 0, `driver failed: ${result.error || ""}\n${result.stderr}`);
assert.match(result.stdout, /SESSION_PERMISSION_ASSERTIONS_PASSED/);
