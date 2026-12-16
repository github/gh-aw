// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const test of fixture.cases) {
    let calls = 0;
    const fetchImpl = async (target, init) => {
      calls++;
      assert.equal(init.method, "POST", "exact numeric-string targets must not fetch area paths");
      const url = new URL(target);
      assert.equal(url.pathname, "/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workItems/" + test.id + "/comments");
      assert.equal(url.searchParams.get("format"), "markdown");
      assert.deepEqual(JSON.parse(init.body), { text: "Numeric-string target handoff" });
      return Response.json({ workItemId: Number(test.id) });
    };
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("staging resolved credentials");
        },
      }
    );
    const staged = await executeConnector(fixture.plan, "safe-output", "comment-on-work-item", test.args, { staged: true, env: noSecrets, fetchImpl });
    assert.deepEqual(JSON.parse(JSON.stringify(staged)), { staged: true, request: test.request });
    assert.equal(calls, 0);
    const result = await executeConnector(fixture.plan, "safe-output", "comment-on-work-item", test.args, {
      env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-token" },
      fetchImpl,
    });
    assert.deepEqual(JSON.parse(JSON.stringify(result.data)), { "work-item": Number(test.id) });
    assert.equal(calls, 1);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
