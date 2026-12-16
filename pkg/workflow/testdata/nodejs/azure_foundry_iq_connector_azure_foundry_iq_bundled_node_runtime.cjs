// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { callMCP, decodePlan, serve } = require(process.argv[1]);
const { Readable, Writable } = require("node:stream");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
let secretReads = 0;
const noSecrets = new Proxy(
  {},
  {
    get() {
      secretReads++;
      throw new Error("credential access forbidden");
    },
  }
);
let network = 0;
const noNetwork = async () => {
  network++;
  throw new Error("network access forbidden");
};
(async () => {
  for (const [args, message] of [
    [{}, "Required connector argument is missing"],
    [{ queries: [input.question] }, "Unknown connector argument"],
    [{ query_variants: null }, "Connector argument must be a bounded string array"],
    [{ query_variants: input.question }, "Connector argument must be a bounded string array"],
    [{ query_variants: [] }, "Connector argument must be a bounded string array"],
    [{ query_variants: [input.question, input.question] }, "Connector argument must be a bounded string array"],
    [{ query_variants: [1] }, "Connector argument must be a bounded Unicode string"],
    [{ query_variants: [[input.question]] }, "Connector argument must be a bounded Unicode string"],
    [{ query_variants: ["Unapproved"] }, "Connector argument is outside approved resources"],
    [{ query_variants: ["x".repeat(151)] }, "Connector argument must be a bounded Unicode string"],
    [{ query_variants: [input.question], knowledgeBase: "other-kb" }, "Unknown connector argument"],
  ])
    await assert.rejects(callMCP(input.plan, "knowledge-base", "knowledge_base_retrieve", args, { env: noSecrets, fetchImpl: noNetwork }), { message });
  assert.equal(secretReads, 0, "invalid arguments must not resolve credentials");
  assert.equal(network, 0);
  const messages = [];
  const wire = JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/list", params: {} }) + "\n";
  await serve(
    input.plan,
    Readable.from([wire]),
    new Writable({
      write(chunk, _, done) {
        messages.push(String(chunk));
        done();
      },
    })
  );
  const tools = JSON.parse(messages.join("").trim()).result.tools;
  assert.equal(tools.length, 1);
  assert.equal(tools[0].name, "knowledge-base__knowledge_base_retrieve");
  assert.deepEqual(tools[0].inputSchema.properties.query_variants, {
    type: "array",
    minItems: 1,
    maxItems: 1,
    items: { type: "string", minLength: 1, maxLength: 150 },
  });
  for (const mode of ["success", "oversize", "tool-error", "private-tool-error", "interactive", "denied"]) {
    let calls = 0,
      requests = 0;
    const fetchImpl = async (url, options) => {
      requests++;
      assert.equal(url, input.endpoint);
      assert.equal(options.headers.Authorization, "Bearer fixture-search-token");
      assert.equal(options.redirect, "manual");
      if (mode === "denied") return new Response("denied", { status: 403 });
      const request = JSON.parse(options.body);
      let result;
      if (request.method === "initialize")
        result = {
          protocolVersion: "2025-03-26",
          capabilities: { tools: {} },
          serverInfo: { name: "offline", version: "1" },
        };
      else if (request.method === "notifications/initialized") return new Response(null, { status: 202 });
      else {
        calls++;
        assert.equal(request.method, "tools/call");
        assert.deepEqual(request.params, { name: "knowledge_base_retrieve", arguments: { query_variants: [input.question] } });
        const text =
          mode === "tool-error"
            ? "private fixture diagnostic: The 'arguments.query_variants' field for the tool call is required and must be a JSON array."
            : mode === "private-tool-error"
              ? "private fixture diagnostic"
              : "x".repeat(mode === "oversize" ? 262145 : 100);
        result = mode === "interactive" ? { resultType: "input_required", requestState: "fixture-input-required" } : { content: [{ type: "text", text }], isError: mode === "tool-error" || mode === "private-tool-error" };
      }
      return new Response(JSON.stringify({ jsonrpc: "2.0", id: request.id, result }), { headers: { "content-type": "application/json" } });
    };
    const options = { env: { GH_AW_CONNECTOR_SECRET_FOUNDRY_IQ_SEARCH_ACCESS_TOKEN: "fixture-search-token" }, fetchImpl };
    const call = callMCP(input.plan, "knowledge-base", "knowledge_base_retrieve", { query_variants: [input.question] }, options);
    if (mode === "success") assert.equal((await call).content[0].text.length, 100);
    else if (mode === "tool-error")
      await assert.rejects(call, error => {
        assert.match(error.message, /argument "query_variants" is required and must be a JSON array/);
        assert.doesNotMatch(error.message, /private fixture diagnostic/);
        return true;
      });
    else if (mode === "private-tool-error") await assert.rejects(call, /upstream tool error; provider details withheld/);
    else if (mode === "interactive") await assert.rejects(call, /requires unsupported interactive input/);
    else await assert.rejects(call);
    assert.equal(calls, mode === "denied" ? 0 : 1);
    if (mode === "denied") assert.equal(requests, 1);
  }
  assert.equal(decodePlan(input.plan).spec.safeOutputs, undefined);
})().catch(error => {
  console.error(error);
  process.exit(1);
});
