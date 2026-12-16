// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { executeConnector } = require(process.argv[1]);
let calls = 0,
  secrets = 0,
  envReads = 0;
const env = new Proxy(
  {},
  {
    get(_, key) {
      envReads++;
      assert.equal(input.staged, false);
      if (key === "GH_AW_CONNECTOR_BINDING_RUN") return undefined;
      secrets++;
      assert.equal(key, input.operation === "create-runbook" ? "GH_AW_CONNECTOR_SECRET_CONFLUENCE_PAGE_WRITE_ACCESS_TOKEN" : "GH_AW_CONNECTOR_SECRET_CONFLUENCE_COMMENT_WRITE_ACCESS_TOKEN");
      return "fixture-token";
    },
  }
);
const fetchImpl = async (url, init) => {
  calls++;
  assert.equal(input.staged, false);
  const create = input.operation === "create-runbook";
  assert.equal(url, "https://api.atlassian.com/ex/confluence/" + input.args["cloud-id"] + "/wiki/api/v2/" + (create ? "pages" : "footer-comments"));
  assert.equal(init.method, "POST");
  assert.equal(init.headers.Authorization, "Bearer fixture-token");
  assert.equal(init.redirect, "manual");
  assert.equal(init.credentials, "omit");
  const body = JSON.parse(init.body);
  assert.deepEqual(body.body, { representation: "storage", value: "<p>Review the workflow result before taking action.</p>" });
  assert.deepEqual(body, create ? { body: body.body, spaceId: "123", parentId: "456", status: "current", title: "Agentic workflow runbook" } : { body: body.body, pageId: "456" });
  return new Response(JSON.stringify(input.response), { status: create ? 200 : 201 });
};
executeConnector(input.encoded, "safe-output", input.operation, input.args, { env, fetchImpl, staged: input.staged })
  .then(result => {
    assert.equal(calls, input.staged ? 0 : 1);
    assert.equal(secrets, input.staged ? 0 : 1);
    assert.equal(envReads, input.staged ? 0 : 2);
    process.stdout.write(JSON.stringify(result));
  })
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
