// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector, callMCP } = require(process.argv[1]);
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
let forbiddenCredentials = 0,
  forbiddenRequests = 0;
const noSecrets = new Proxy(
  {},
  {
    get() {
      forbiddenCredentials++;
      throw new Error("credential access forbidden");
    },
  }
);
const noNetwork = async () => {
  forbiddenRequests++;
  throw new Error("network access forbidden");
};
const credential = name =>
  new Proxy(
    { ["GH_AW_CONNECTOR_SECRET_" + name]: "fixture-token" },
    {
      get(target, key) {
        if (typeof key === "string" && key.startsWith("GH_AW_CONNECTOR_SECRET_")) assert.equal(key, "GH_AW_CONNECTOR_SECRET_" + name);
        return target[key];
      },
    }
  );
(async () => {
  const staged = await executeConnector(input.writer, "safe-output", "resolve-issue", input.args, { staged: true, env: noSecrets, fetchImpl: noNetwork });
  assert.deepEqual(staged, input.staged);
  for (const phase of ["agent", "safe-output"]) {
    const writing = phase === "safe-output";
    let calls = 0;
    const env = credential(writing ? "APPROVED_SENTRY_WRITER" : "APPROVED_SENTRY_READER");
    const response = writing ? input.response.replace('"status": "unresolved"', '"status": "resolved"') : input.response;
    const fetchImpl = async (url, init) => {
      calls++;
      assert.equal(url, "https://sentry.io/api/0/organizations/example-org/issues/1234567890/");
      assert.equal(new Headers(init.headers).get("Authorization"), "Bearer fixture-token");
      assert.equal(init.redirect, "manual");
      assert.equal(init.method, writing ? "PUT" : "GET");
      if (writing) assert.deepEqual(JSON.parse(init.body), { status: "resolved" });
      return new Response(response, { status: 200 });
    };
    const result = await executeConnector(writing ? input.writer : input.reader, writing ? "safe-output" : "mcp", writing ? "resolve-issue" : "get-issue", input.args, { env, fetchImpl });
    assert.equal(result.untrusted, true);
    assert.deepEqual(JSON.parse(JSON.stringify(result.data)), { issue: "1234567890", project: "4500000000000001", status: writing ? "resolved" : "unresolved" });
    assert.equal(calls, 1);
  }
  const base = JSON.stringify({ ...JSON.parse(input.response), padding: "" });
  const boundary = base.slice(0, -2) + "x".repeat(65536 - Buffer.byteLength(base)) + '"}';
  assert.equal(Buffer.byteLength(boundary), 65536);
  const bounded = await executeConnector(input.reader, "mcp", "get-issue", input.args, { env: credential("APPROVED_SENTRY_READER"), fetchImpl: async () => new Response(boundary, { status: 200 }) });
  assert.deepEqual(JSON.parse(JSON.stringify(bounded.data)), { issue: "1234567890", project: "4500000000000001", status: "unresolved" });
  for (const [body, status] of [
    [input.response.replace("4500000000000001", "4500000000000002"), 200],
    [input.response.replace("unresolved", "resolved"), 200],
    [input.response, 429],
    ["x".repeat(65537), 200],
  ]) {
    let calls = 0;
    await assert.rejects(
      executeConnector(input.reader, "mcp", "get-issue", input.args, {
        env: credential("APPROVED_SENTRY_READER"),
        fetchImpl: async () => {
          calls++;
          return new Response(body, { status });
        },
      })
    );
    assert.equal(calls, 1);
  }
  await assert.rejects(executeConnector(input.reader, "mcp", "get-issue", { ...input.args, issue: "9999999999" }, { env: noSecrets, fetchImpl: noNetwork }));
  const hostedArgs = { organizationSlug: "example-org", issueId: "1234567890" };
  const remoteResult = { content: [{ type: "text", text: "synthetic hosted detail, not a local scalar projection" }] };
  let hostedCalls = 0;
  const fetchHosted = async (url, init) => {
    hostedCalls++;
    assert.equal(url, "https://mcp.sentry.dev/mcp/example-org/example-project");
    assert.equal(new Headers(init.headers).get("Authorization"), "Bearer fixture-token");
    const message = JSON.parse(init.body);
    if (message.method === "notifications/initialized") return new Response(null, { status: 202 });
    const result = message.method === "initialize" ? { protocolVersion: "2025-03-26", capabilities: {}, serverInfo: { name: "fixture", version: "1" } } : remoteResult;
    if (message.method === "tools/call") {
      assert.equal(message.params.name, "get_issue_details");
      assert.deepEqual(message.params.arguments, hostedArgs);
    }
    return new Response(JSON.stringify({ jsonrpc: "2.0", id: message.id, result }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  assert.deepEqual(JSON.parse(JSON.stringify(await callMCP(input.reader, "sentry", "get_issue_details", hostedArgs, { env: credential("APPROVED_SENTRY_MCP"), fetchImpl: fetchHosted }))), remoteResult);
  assert.equal(hostedCalls, 3);
  await assert.rejects(callMCP(input.reader, "sentry", "update_issue", hostedArgs, { env: noSecrets, fetchImpl: noNetwork }));
  assert.equal(forbiddenCredentials, 0);
  assert.equal(forbiddenRequests, 0);
  process.stdout.write("sentry bundled runtime parity passed");
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
