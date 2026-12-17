// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { once } = require("node:events");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const { callMCP } = require(process.argv[1]);
const input = JSON.parse(fs.readFileSync(0, "utf8"));

(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "foundry-iq-"));
  const socketPath = path.join(dir, "token.sock");
  let brokerRequests = 0;
  let httpRequests = 0;
  let toolCalls = 0;
  const broker = net.createServer(socket => {
    brokerRequests++;
    socket.end("broker-issued-search-token");
  });
  try {
    broker.listen(socketPath);
    await once(broker, "listening");
    const env = { [input.socketKey]: socketPath };
    const fetchImpl = async (target, options) => {
      httpRequests++;
      assert.equal(target, input.endpoint);
      assert.equal(options.headers.Authorization, "Bearer " + "broker-issued-search-token");
      const request = JSON.parse(options.body);
      if (request.method === "initialize") {
        return new Response(
          JSON.stringify({
            jsonrpc: "2.0",
            id: request.id,
            result: { protocolVersion: "2025-03-26", capabilities: { tools: {} }, serverInfo: { name: "offline", version: "1" } },
          }),
          { headers: { "content-type": "application/json" } }
        );
      }
      if (request.method === "notifications/initialized") return new Response(null, { status: 202 });
      assert.equal(request.method, "tools/call");
      toolCalls++;
      assert.deepEqual(request.params, { name: "knowledge_base_retrieve", arguments: { query_variants: [input.question] } });
      return new Response(JSON.stringify({ jsonrpc: "2.0", id: request.id, result: { content: [{ type: "text", text: "approved search result" }] } }), { headers: { "content-type": "application/json" } });
    };
    const call = query => callMCP(input.plan, "knowledge-base-federated", "knowledge_base_retrieve", query, { env, fetchImpl });
    await assert.rejects(call({ query_variants: ["An unapproved question"] }), /outside approved resources/);
    assert.equal(brokerRequests, 0, "an unapproved query must be rejected before broker access");
    assert.equal(httpRequests, 0, "an unapproved query must be rejected before HTTP");
    const result = await call({ query_variants: [input.question] });
    assert.equal(result.content[0].text, "approved search result");
    assert.equal(brokerRequests, 3);
    assert.equal(httpRequests, 3);
    assert.equal(toolCalls, 1);
  } finally {
    await new Promise(resolve => broker.close(resolve));
    fs.rmSync(dir, { recursive: true, force: true });
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
