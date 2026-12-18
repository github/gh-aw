const assert = require("node:assert/strict");
const { readFileSync } = require("node:fs");
const { decodePlan, executeConnector } = require(process.argv[2]);
const { formatConnectorArguments } = require(process.argv[3]);
const { read, write } = JSON.parse(readFileSync(0, "utf8"));
const caseID = "500000000000001AAA";
const args = { "case-id": caseID, comment: "Reviewed." };
const noSecrets = new Proxy(
  {},
  {
    get() {
      throw new Error("unexpected secret access");
    },
  }
);
const forbiddenFetch = () => {
  throw new Error("unexpected network");
};
const env = {
  GH_AW_CONNECTOR_SECRET_SALESFORCE_READ_ACCESS_TOKEN: "read-fixture",
  GH_AW_CONNECTOR_SECRET_SALESFORCE_WRITE_ACCESS_TOKEN: "write-fixture",
};
let calls = [];
function options(body) {
  return {
    env,
    fetchImpl: async (url, init) => {
      calls.push({ url, init });
      return new Response(JSON.stringify(body), { status: 200 });
    },
  };
}
async function main() {
  const plan = decodePlan(write);
  const staged = await executeConnector(write, "safe-output", "add-case-comment", args, {
    staged: true,
    env: noSecrets,
    fetchImpl: forbiddenFetch,
  });
  assert.equal(staged.staged, true);
  assert.deepEqual(staged.request.arguments, args);
  for (const bad of ["500000000000003AAA", "../Case", "", 12]) {
    await assert.rejects(executeConnector(read, "mcp", "get-case", { "case-id": bad }, { env: noSecrets, fetchImpl: forbiddenFetch }));
    await assert.rejects(executeConnector(write, "safe-output", "add-case-comment", { ...args, "case-id": bad }, { staged: true, env: noSecrets, fetchImpl: forbiddenFetch }));
  }
  const result = await executeConnector(read, "mcp", "get-case", { "case-id": caseID }, options({ Id: caseID, CaseNumber: "42", Status: "New" }));
  assert.deepEqual({ ...result.data }, { "case-number": "42", status: "New" });
  assert.equal(calls[0].url, `https://example.my.salesforce.com/services/data/v67.0/sobjects/Case/${caseID}?fields=Id%2CCaseNumber%2CStatus`);
  assert.equal(calls[0].init.headers.Authorization, "Bearer " + env.GH_AW_CONNECTOR_SECRET_SALESFORCE_READ_ACCESS_TOKEN);
  assert.equal(calls[0].init.method, "GET");
  const created = await executeConnector(write, "safe-output", "add-case-comment", args, options({ id: "comment-id", success: true, errors: [] }));
  assert.deepEqual({ ...created.data }, { "comment-id": "comment-id", success: true });
  assert.equal(calls[1].url, "https://example.my.salesforce.com/services/data/v67.0/sobjects/CaseComment");
  assert.equal(calls[1].init.method, "POST");
  assert.equal(calls[1].init.headers.Authorization, "Bearer " + env.GH_AW_CONNECTOR_SECRET_SALESFORCE_WRITE_ACCESS_TOKEN);
  assert.deepEqual(JSON.parse(calls[1].init.body), { ParentId: caseID, CommentBody: "Reviewed.", IsPublished: false });
  for (const bad of [
    { Id: "500000000000002AAA", CaseNumber: "42", Status: "New" },
    { Id: caseID, CaseNumber: 42, Status: "New" },
    { Id: caseID, Status: "New" },
  ])
    await assert.rejects(executeConnector(read, "mcp", "get-case", { "case-id": caseID }, options(bad)));
  for (const bad of [
    { id: "x", success: false, errors: [] },
    { id: "x", success: true, errors: ["failure"] },
    { success: true, errors: [] },
    { id: "x", success: true },
  ])
    await assert.rejects(executeConnector(write, "safe-output", "add-case-comment", args, options(bad)));
  const formatted = formatConnectorArguments(
    plan,
    "add-case-comment",
    { ...args, comment: "😀".repeat(850) },
    {
      config: { body_footer: "Trusted attribution" },
    }
  );
  assert.ok(formatted.comment.includes("Trusted attribution"));
  assert.ok(Array.from(formatted.comment).length <= 850);
  assert.ok(Buffer.byteLength(formatted.comment, "utf8") <= 4000);
  await executeConnector(write, "safe-output", "add-case-comment", formatted, { staged: true, env: noSecrets, fetchImpl: forbiddenFetch });
  await assert.rejects(executeConnector(write, "safe-output", "add-case-comment", { ...args, comment: "x".repeat(851) }, { staged: true, env: noSecrets, fetchImpl: forbiddenFetch }));
}
main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
