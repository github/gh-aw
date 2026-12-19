process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { callMCP } = require(process.argv[1]);

function harness() {
  let fetches = 0;
  let secretReads = 0;
  const env = {};
  Object.defineProperty(env, "GH_AW_CONNECTOR_SECRET_SPLUNK_MCP_READ_TOKEN", {
    get() {
      secretReads++;
      return "fixture-splunk-token";
    },
  });
  const fetchImpl = async (url, init) => {
    fetches++;
    assert.equal(url, input.endpoint);
    assert.equal(init.method, "POST");
    assert.ok(init.headers.Authorization.endsWith("fixture-splunk-token"));
    const request = JSON.parse(init.body);
    if (request.method === "initialize") {
      return new Response(
        JSON.stringify({
          jsonrpc: "2.0",
          id: request.id,
          result: { protocolVersion: "2025-03-26" },
        }),
        { headers: { "content-type": "application/json" } }
      );
    }
    if (request.method === "notifications/initialized") {
      return new Response(null, { status: 202 });
    }
    assert.equal(request.method, "tools/call");
    assert.deepEqual(request.params, {
      name: "splunk_run_query",
      arguments: { query: input.query },
    });
    return new Response(
      JSON.stringify({
        jsonrpc: "2.0",
        id: request.id,
        result: { content: [{ type: "text", text: '{"count":1}' }] },
      }),
      { headers: { "content-type": "application/json" } }
    );
  };
  return {
    env,
    fetchImpl,
    get fetches() {
      return fetches;
    },
    get secretReads() {
      return secretReads;
    },
  };
}

async function main() {
  for (const [tool, args] of [
    ["splunk_run_query", { query: input.query.replace("index=main", "index=other") }],
    ["splunk_run_query", { query: "x".repeat(4097) }],
    ["splunk_run_query", { query: input.query, extra: "argument" }],
    ["unknown_tool", { query: input.query }],
  ]) {
    const denied = harness();
    await assert.rejects(() => callMCP(input.plan, "platform", tool, args, denied));
    assert.equal(denied.fetches, 0);
    assert.equal(denied.secretReads, 0);
  }

  const approved = harness();
  const result = await callMCP(input.plan, "platform", "splunk_run_query", { query: input.query }, approved);
  assert.equal(approved.fetches, 3);
  assert.equal(result.content[0].text, '{"count":1}');
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
