"use strict";

const assert = require("node:assert/strict");
const { parseCopilotSDKToolConfig } = require("../../../../actions/setup/js/copilot_sdk_tool_config.cjs");
const { buildCopilotSDKPermissionHandler } = require("../../../../actions/setup/js/copilot_sdk_permissions.cjs");

const [, , configJSON, expected] = process.argv;
const config = parseCopilotSDKToolConfig(configJSON);
assert.equal(config.capabilities.bash, true);
assert.equal(config.capabilities.webFetch, false);
assert.ok(!config.permissions.allowedTools.includes("web_fetch"));

const approveAll = () => ({ kind: "approve-once" });
const handler = buildCopilotSDKPermissionHandler(config.permissions, approveAll);
const url = { kind: "url", url: "https://example.com/" };
assert.equal(handler({ kind: "shell", fullCommandText: `curl ${url.url}` }).kind, "approve-once");
assert.equal(handler({ kind: "shell", fullCommandText: `wget ${url.url}` }).kind, "reject");
assert.equal(handler(url).kind, expected);

const mcpOnly = buildCopilotSDKPermissionHandler(config.permissions, approveAll, { mcpOnly: true });
assert.equal(mcpOnly(url).kind, "reject");
