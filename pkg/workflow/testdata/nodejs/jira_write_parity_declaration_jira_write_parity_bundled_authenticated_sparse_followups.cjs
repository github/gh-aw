// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const path = require("node:path");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { decodePlan, executeConnector } = require(path.join(input.assets, "connector_runtime.cjs"));
const { formatConnectorArguments } = require(path.join(input.assets, "connector_content.cjs"));
const plan = decodePlan(input.plan);
for (const name of ["update-issue-summary", "update-issue-description"]) {
  assert.equal(plan.spec.safeOutputs[name].createdResources.issue, "create-issue");
}
process.env = {
  GH_AW_WORKFLOW_NAME: "Reviewed parity workflow",
  GITHUB_REPOSITORY: "owner/repository",
  GITHUB_RUN_ID: "123",
};
let calls = 0,
  secrets = 0;
const env = {
  GH_AW_CONNECTOR_BINDING_RUN: input.run,
  GH_AW_CONNECTOR_BINDING_KEY: input.key,
  GH_AW_CONNECTOR_BINDING_RECEIPTS: JSON.stringify([input.receipt]),
};
Object.defineProperty(env, "GH_AW_CONNECTOR_SECRET_JIRA_REST_BASIC_AUTH", {
  get() {
    secrets++;
    return "fixture-writer";
  },
  enumerable: true,
});
const fetchImpl = async (url, options) => {
  calls++;
  assert.equal(options.headers.Authorization, "Basic fixture-writer");
  const body = JSON.parse(options.body);
  if (options.method === "POST") {
    assert.equal(String(url), "https://example.atlassian.net/rest/api/3/issue");
    assert.equal(body.fields.issuetype.name, "Bug");
    return new Response(JSON.stringify({ id: "10003", key: "APP-3", self: "https://example.atlassian.net/rest/api/3/issue/10003" }), { status: 201 });
  }
  assert.equal(options.method, "PUT");
  assert.match(String(url), /^https:\/\/example\.atlassian\.net\/rest\/api\/3\/issue\/APP-[23]$/);
  assert.equal(Object.keys(body.fields).length, 1, "authenticated resolution must preserve sparse publication");
  if (Object.hasOwn(body.fields, "summary")) {
    assert.equal(body.fields.summary, input.title);
  } else {
    assert.equal(body.fields.description.type, "doc");
    assert.equal(body.fields.description.version, 1);
    assert.ok(JSON.stringify(body.fields.description).includes("gh-aw-agentic-workflow"));
    assert.ok(JSON.stringify(body.fields.description).includes("Trusted policy"));
  }
  return new Response(null, { status: 204 });
};
const invoke = (name, args, environment = env, staged = false) =>
  executeConnector(input.plan, "safe-output", name, formatConnectorArguments(plan, name, args, { config: { footer: true, body_footer: "Trusted policy" } }), { env: environment, fetchImpl, staged });
(async () => {
  const nodeCreated = await invoke("create-issue", {
    project: "APP",
    "issue-type": "Bug",
    summary: input.title,
    temporary_id: "aw_node",
  });
  assert.ok(nodeCreated.createdResource);
  env.GH_AW_CONNECTOR_BINDING_RECEIPTS = JSON.stringify([input.receipt, nodeCreated.createdResource]);
  const missing = { ...env, GH_AW_CONNECTOR_BINDING_RECEIPTS: "[]" };
  const wrongRun = { ...env, GH_AW_CONNECTOR_BINDING_RUN: "different-run" };
  const wrongKey = { ...env, GH_AW_CONNECTOR_BINDING_KEY: Buffer.alloc(32, 8).toString("base64") };
  for (const reference of ["#aw_golang", "aw_node"]) {
    for (const [operation, field, content] of [
      ["update-issue-summary", "summary", input.title],
      ["update-issue-description", "description", "Reviewed description"],
    ]) {
      const args = { issue: reference, [field]: content };
      const result = await invoke(operation, args);
      assert.equal(result.statusCode, 204);
      const before = calls;
      for (const invalid of [missing, wrongRun, wrongKey]) {
        await assert.rejects(invoke(operation, args, invalid));
      }
      assert.equal(calls, before, "invalid receipts must fail before provider access");
    }
  }
  const before = calls;
  const beforeSecrets = secrets;
  const denied = new Proxy(
    {},
    {
      get() {
        throw new Error("Staging must not read credentials or receipts");
      },
    }
  );
  const stagedCreate = await invoke(
    "create-issue",
    {
      project: "APP",
      "issue-type": "Bug",
      summary: input.title,
      temporary_id: "aw_staged",
    },
    denied,
    true
  );
  assert.equal(stagedCreate.staged, true);
  assert.equal(stagedCreate.createdResource, undefined);
  await assert.rejects(invoke("update-issue-summary", { issue: "#aw_staged", summary: input.title }));
  assert.equal(calls, before);
  assert.equal(secrets, beforeSecrets);
  assert.equal(calls, 5);
  process.stdout.write(JSON.stringify({ receipt: nodeCreated.createdResource }));
})().catch(error => {
  console.error(error.stack);
  process.exitCode = 1;
});
