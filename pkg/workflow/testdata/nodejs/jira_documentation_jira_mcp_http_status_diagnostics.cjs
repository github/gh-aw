// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { Readable, Writable } = require("node:stream");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { serve } = require(input.assets + "/connector_runtime.cjs");
const env = { GH_AW_CONNECTOR_SECRET_JIRA_MCP_PERSONAL_BASIC_AUTH: "fixture-secret" };
const json = (body, status = 200) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
(async () => {
  for (const phase of ["initialize", "tools/call"])
    for (const status of [401, 403, 429, 503]) {
      let output = "",
        failures = 0;
      await serve(
        input.plan,
        Readable.from([JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "personal__getJiraIssue", arguments: { cloudId: "00000000-0000-4000-8000-000000000001", issueIdOrKey: "APP-1" } } }) + "\n"]),
        new Writable({
          write(chunk, encoding, next) {
            output += chunk;
            next();
          },
        }),
        {
          env,
          fetchImpl: async (url, init) => {
            const rpc = JSON.parse(init.body);
            if (rpc.method === phase) {
              failures++;
              return json({ diagnostic: "private provider diagnostic", token: "fixture-secret" }, status);
            }
            if (rpc.method === "initialize") return json({ jsonrpc: "2.0", id: rpc.id, result: { protocolVersion: "2025-03-26", capabilities: {}, serverInfo: { name: "fixture", version: "1" } } });
            return new Response(null, { status: 202 });
          },
        }
      );
      const result = JSON.parse(output).result;
      assert.equal(result.isError, true);
      assert.deepEqual(result.structuredContent, { httpStatus: status });
      assert.ok(result.content[0].text.includes("HTTP status " + status));
      assert.ok(!output.includes("private provider diagnostic") && !output.includes("fixture-secret"));
      assert.equal(failures, 1, "HTTP failures must not retry or fall back");
    }
  let output = "";
  await serve(
    input.plan,
    Readable.from([JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "personal__getJiraIssue", arguments: { cloudId: "00000000-0000-4000-8000-000000000001", issueIdOrKey: "APP-1" } } }) + "\n"]),
    new Writable({
      write(chunk, encoding, next) {
        output += chunk;
        next();
      },
    }),
    {
      env,
      fetchImpl: async (url, init) => {
        const rpc = JSON.parse(init.body);
        if (rpc.method === "initialize") return json({ jsonrpc: "2.0", id: rpc.id, result: { protocolVersion: "2025-03-26", capabilities: {}, serverInfo: { name: "fixture", version: "1" } } });
        if (!rpc.id) return new Response(null, { status: 202 });
        return json({ jsonrpc: "2.0", id: rpc.id, result: { isError: true, content: [{ type: "text", text: "private provider diagnostic: scope claim missing" }], structuredContent: { httpStatus: 401 } } });
      },
    }
  );
  const result = JSON.parse(output).result;
  assert.equal(result.isError, true);
  assert.equal(result.structuredContent, undefined, "tool-authored statuses are not HTTP evidence");
  assert.ok(!output.includes("private provider diagnostic") && !output.includes("401"));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
