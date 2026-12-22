// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

// Shared offline check for azure-oidc federated connector servers: invalid or
// unselected calls fail before broker or HTTP access, and a valid call uses the
// broker-issued bearer token, never a stored credential.
const assert = require("node:assert/strict");
const { once } = require("node:events");
const fs = require("node:fs");
const net = require("node:net");
const os = require("node:os");
const path = require("node:path");
const { callMCP } = require(process.argv[1]);
const input = JSON.parse(fs.readFileSync(0, "utf8"));

(async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "azure-oidc-"));
  const socketPath = path.join(dir, "token.sock");
  let brokerRequests = 0;
  let httpRequests = 0;
  let toolCalls = 0;
  const broker = net.createServer(socket => {
    brokerRequests++;
    socket.end("broker-issued-token");
  });
  try {
    broker.listen(socketPath);
    await once(broker, "listening");
    const env = { ...input.env, [input.socketKey]: socketPath };
    const fetchImpl = async (target, options) => {
      httpRequests++;
      assert.equal(target, input.endpoint);
      assert.equal(options.headers.Authorization, "Bearer broker-issued-token");
      for (const stored of Object.values(input.env ?? {})) {
        assert.ok(!Object.values(options.headers).some(value => String(value).includes(stored)), "stored credentials must not be sent");
      }
      const request = JSON.parse(options.body);
      if (request.method === "initialize") return Response.json({ jsonrpc: "2.0", id: request.id, result: { protocolVersion: "2025-03-26" } });
      if (request.method === "notifications/initialized") return new Response(null, { status: 202 });
      assert.equal(request.method, "tools/call");
      toolCalls++;
      assert.deepEqual(request.params, { name: input.tool, arguments: input.args });
      return Response.json({ jsonrpc: "2.0", id: request.id, result: { content: [{ type: "text", text: "untrusted result" }] } });
    };
    const call = (server, args) => callMCP(input.plan, server, input.tool, args, { env, fetchImpl });
    for (const invalid of input.invalid) {
      await assert.rejects(call(input.server, { ...input.args, ...invalid }), /outside approved resources/);
    }
    if (input.unselected) await assert.rejects(call(input.unselected, input.args));
    assert.equal(brokerRequests, 0, "invalid or unselected calls must be rejected before broker access");
    assert.equal(httpRequests, 0, "invalid or unselected calls must be rejected before HTTP");
    const result = await call(input.server, input.args);
    assert.equal(result.content[0].text, "untrusted result");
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
