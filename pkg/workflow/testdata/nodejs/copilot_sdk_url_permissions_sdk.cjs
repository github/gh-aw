"use strict";

const assert = require("node:assert/strict");
const Module = require("node:module");

class FakeToolSet {
  items = [];
  addBuiltIn(names) {
    for (const name of Array.isArray(names) ? names : [names]) this.items.push(`builtin:${name}`);
    return this;
  }
  addMcp(name) {
    this.items.push(`mcp:${name}`);
    return this;
  }
}

class FakeCopilotClient {
  async start() {}
  async createSession(sessionConfig) {
    assert.ok(!sessionConfig.tools.availableTools.items.includes("builtin:web_fetch"));
    assert.deepEqual(sessionConfig.tools.definitions, []);
    const onRequest = sessionConfig.permissions.onRequest;
    for (const url of ["https://example.com/", "https://blocked.example.com/"]) {
      assert.equal(onRequest({ kind: "url", url }).kind, process.env.TEST_EXPECTED_URL_DECISION);
    }
    assert.equal(onRequest({ kind: "shell", fullCommandText: "curl https://example.com/" }).kind, "approve-once");
    process.stdout.write("SESSION_PERMISSION_ASSERTIONS_PASSED\n");
    return {
      sessionId: "compiled-url-permissions",
      on() {},
      async sendAndWait() {
        return { data: { content: "done" } };
      },
      async disconnect() {},
    };
  }
  async stop() {}
}

const load = Module._load;
Module._load = function (request, ...args) {
  if (request === "@microsoft/copilot-sdk") {
    return {
      CopilotClient: FakeCopilotClient,
      RuntimeConnection: { forTcp: () => ({}) },
      approveAll: () => ({ kind: "approve-once" }),
      ToolSet: FakeToolSet,
      BuiltInTools: { Isolated: ["task_complete"] },
    };
  }
  return load.call(this, request, ...args);
};
