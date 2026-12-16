// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { callMCP } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
let forbiddenSecrets = 0,
  forbiddenHTTP = 0;
const noSecrets = new Proxy(
  {},
  {
    get() {
      forbiddenSecrets++;
      throw Error("invalid call accessed a credential");
    },
  }
);
const noHTTP = async () => {
  forbiddenHTTP++;
  throw Error("invalid call accessed HTTP");
};
const env = { GH_AW_CONNECTOR_SECRET_AZURE_WEB_IQ_READ_ACCESS_TOKEN: "synthetic-entra-token" };
(async () => {
  for (const { tool, args, wantError, wantNodeError } of fixture.invalid)
    await assert.rejects(callMCP(fixture.plan, "search", tool, args, { env: noSecrets, fetchImpl: noHTTP }), new RegExp(wantNodeError || wantError, "i"), JSON.stringify({ tool, args }));
  assert.equal(forbiddenSecrets, 0);
  assert.equal(forbiddenHTTP, 0);
  for (const { tool, args } of fixture.valid) {
    let calls = 0;
    const fetchImpl = async (target, init) => {
      assert.equal(target, "https://api.microsoft.ai/v3/mcp");
      assert.equal(init.redirect, "manual");
      assert.equal(init.headers.Authorization, "Bearer synthetic-entra-token");
      assert.equal(init.headers["x-apikey"], undefined);
      const message = JSON.parse(init.body);
      if (message.method === "initialize") return Response.json({ jsonrpc: "2.0", id: message.id, result: { protocolVersion: "2025-03-26" } });
      if (message.method === "notifications/initialized") return new Response(null, { status: 202 });
      calls++;
      assert.equal(message.method, "tools/call");
      assert.deepEqual(message.params, { name: tool, arguments: args });
      return Response.json({ jsonrpc: "2.0", id: message.id, result: { content: [{ type: "text", text: "untrusted passage" }] } });
    };
    const result = await callMCP(fixture.plan, "search", tool, args, { env, fetchImpl });
    assert.equal(result.content[0].text, "untrusted passage");
    assert.equal(calls, 1);
    await assert.rejects(callMCP(fixture.plan, "search", tool, args, { env: {}, fetchImpl: noHTTP }));
  }
  assert.equal(forbiddenHTTP, 0);
  for (const failure of ["denied", "oversize", "tool-error"]) {
    let calls = 0;
    await assert.rejects(
      callMCP(fixture.plan, "search", "web", fixture.valid[0].args, {
        env,
        fetchImpl: async (target, init) => {
          assert.equal(target, "https://api.microsoft.ai/v3/mcp");
          const message = JSON.parse(init.body);
          if (message.method === "initialize") return Response.json({ jsonrpc: "2.0", id: message.id, result: { protocolVersion: "2025-03-26" } });
          if (message.method === "notifications/initialized") return new Response(null, { status: 202 });
          calls++;
          if (failure === "denied") return Response.json({ error: "private fixture" }, { status: 403 });
          const result = { content: [{ type: "text", text: failure === "oversize" ? "x".repeat(131073) : "private fixture" }] };
          if (failure === "tool-error") result.isError = true;
          return Response.json({ jsonrpc: "2.0", id: message.id, result });
        },
      })
    );
    assert.equal(calls, 1);
  }
})();
