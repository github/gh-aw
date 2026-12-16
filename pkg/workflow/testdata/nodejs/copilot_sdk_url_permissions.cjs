"use strict";

const assert = require("node:assert/strict");
const { parseCopilotSDKToolConfig } = require("../../../../actions/setup/js/copilot_sdk_tool_config.cjs");
const { buildCopilotSDKPermissionHandler, parsePermissionConfigFromServerArgs } = require("../../../../actions/setup/js/copilot_sdk_permissions.cjs");

const [, , serverArgsJSON, configJSON, expected] = process.argv;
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
assert.equal(handler({ kind: "url", url: "https://blocked.example/" }).kind, expected);

const mcpOnly = buildCopilotSDKPermissionHandler(config.permissions, approveAll, { mcpOnly: true });
assert.equal(mcpOnly(url).kind, "reject");
assert.equal(buildCopilotSDKPermissionHandler({ allowedTools: ["web_fetch"] }, approveAll)(url).kind, "approve-once");
