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
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "web-iq-"));
  const socketPath = path.join(dir, "token.sock");
  let brokerRequests = 0;
  let httpRequests = 0;
  let toolCalls = 0;
  const broker = net.createServer(socket => {
    brokerRequests++;
    socket.end("broker-issued-web-iq-token");
  });
  try {
    broker.listen(socketPath);
    await once(broker, "listening");
    const env = { [input.socketKey]: socketPath, GH_AW_CONNECTOR_SECRET_AZURE_WEB_IQ_READ_ACCESS_TOKEN: "stored-token-must-not-be-used" };
    const fetchImpl = async (target, options) => {
      httpRequests++;
      assert.equal(target, "https://api.microsoft.ai/v3/mcp");
      assert.equal(options.headers.Authorization, "Bearer " + "broker-issued-web-iq-token");
      assert.equal(options.headers["x-apikey"], undefined);
      const request = JSON.parse(options.body);
      if (request.method === "initialize") return Response.json({ jsonrpc: "2.0", id: request.id, result: { protocolVersion: "2025-03-26" } });
      if (request.method === "notifications/initialized") return new Response(null, { status: 202 });
      assert.equal(request.method, "tools/call");
      toolCalls++;
      assert.deepEqual(request.params, { name: input.tool, arguments: input.args });
      return Response.json({ jsonrpc: "2.0", id: request.id, result: { content: [{ type: "text", text: "untrusted passage" }] } });
    };
    const call = args => callMCP(input.plan, "search-federated", input.tool, args, { env, fetchImpl });
    for (const invalid of input.invalid) {
      await assert.rejects(call({ ...input.args, ...invalid }), /outside approved resources/);
    }
    await assert.rejects(callMCP(input.plan, "search", input.tool, input.args, { env, fetchImpl }));
    assert.equal(brokerRequests, 0, "invalid or unselected calls must be rejected before broker access");
    assert.equal(httpRequests, 0, "invalid or unselected calls must be rejected before HTTP");
    const result = await call(input.args);
    assert.equal(result.content[0].text, "untrusted passage");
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
