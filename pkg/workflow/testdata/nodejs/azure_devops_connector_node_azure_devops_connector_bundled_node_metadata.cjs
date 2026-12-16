// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { decodePlan, callMCP, executeConnector } = require(process.argv[1]);
const { plan: encoded } = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const plan = decodePlan(encoded);
assert.deepEqual(Object.keys(plan.spec.credentials), ["agent-reader"]);
let calls = 0;
const options = {
  env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_READER: "fixture-read-token" },
  fetchImpl: async (target, init) => {
    calls++;
    assert.equal(target, "https://mcp.dev.azure.com/contoso");
    assert.equal(init.headers.Authorization, "Bearer fixture-read-token");
    assert.equal(init.headers["X-MCP-Readonly"], "true");
    assert.equal(init.headers["X-MCP-Tools"], "core_list_projects");
    assert.equal(init.headers["X-MCP-Toolsets"], undefined);
    const message = JSON.parse(init.body);
    if (message.method === "initialize") return Response.json({ jsonrpc: "2.0", id: message.id, result: { protocolVersion: "2025-03-26" } });
    if (message.method === "notifications/initialized") return new Response(null, { status: 202 });
    assert.equal(message.method, "tools/call");
    assert.deepEqual(message.params, { name: "core_list_projects", arguments: {} });
    return Response.json({ jsonrpc: "2.0", id: message.id, result: { content: [{ type: "text", text: "project metadata only" }] } });
  },
};
(async () => {
  const result = await callMCP(encoded, "azure-devops", "core_list_projects", {}, options);
  assert.equal(result.content[0].text, "project metadata only");
  assert.equal(calls, 3);
  for (const tool of ["*", "wit_work_item", "wit_work_item_write"]) await assert.rejects(callMCP(encoded, "azure-devops", tool, {}, options));
  await assert.rejects(callMCP(encoded, "azure-devops", "core_list_projects", { project: "unapproved" }, options));
  await assert.rejects(executeConnector(encoded, "safe-output", "comment-on-work-item", {}, options));
  assert.equal(calls, 3);
  const legacyOnly = { env: { AZURE_DEVOPS_EXT_PAT: "must-not-use", SYSTEM_ACCESSTOKEN: "must-not-use" }, fetchImpl: options.fetchImpl };
  await assert.rejects(callMCP(encoded, "azure-devops", "core_list_projects", {}, legacyOnly), /credential resolution failed/);
  assert.equal(calls, 3);
})();
