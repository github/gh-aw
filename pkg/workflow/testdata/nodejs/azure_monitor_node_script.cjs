// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const args = { "workspace-id": fixture.workspace };
const env = { GH_AW_CONNECTOR_SECRET_AZURE_MONITOR_READ_ACCESS_TOKEN: "synthetic-token" };
(async () => {
  let forbiddenSecrets = 0,
    forbiddenHTTP = 0;
  const noSecrets = new Proxy(
    {},
    {
      get() {
        forbiddenSecrets++;
        throw Error("unexpected secret access");
      },
    }
  );
  const noHTTP = async () => {
    forbiddenHTTP++;
    throw Error("unexpected HTTP");
  };
  for (const invalid of fixture.invalidArgs) await assert.rejects(executeConnector(fixture.plan, "mcp", "get-activity-count", invalid, { env: noSecrets, fetchImpl: noHTTP }));
  await assert.rejects(executeConnector(fixture.plan, "mcp", "query", args, { env: noSecrets, fetchImpl: noHTTP }));
  await assert.rejects(executeConnector(fixture.plan, "safe-output", "get-activity-count", args, { env: noSecrets, fetchImpl: noHTTP }));
  assert.equal(forbiddenSecrets, 0);
  assert.equal(forbiddenHTTP, 0);
  async function execute(body, status = 200) {
    let calls = 0;
    try {
      return await executeConnector(fixture.plan, "mcp", "get-activity-count", args, {
        env,
        fetchImpl: async (target, init) => {
          calls++;
          const url = new URL(target);
          assert.equal(url.origin, "https://api.loganalytics.azure.com");
          assert.equal(url.pathname, "/v1/workspaces/" + fixture.workspace + "/query");
          assert.equal(url.searchParams.get("query"), "AzureActivity | summarize EventCount=count()");
          assert.equal(url.searchParams.get("timespan"), "PT1H");
          assert.equal(url.searchParams.size, 2);
          assert.equal(init.method, "GET");
          assert.equal(init.redirect, "manual");
          assert.equal(init.credentials, "omit");
          assert.equal(new Headers(init.headers).get("Authorization"), "Bearer synthetic-token");
          assert.equal(init.body, undefined);
          return new Response(body, { status, headers: { Location: "https://untrusted.invalid", "Retry-After": "1" } });
        },
      });
    } finally {
      assert.equal(calls, 1);
    }
  }
  for (const count of [0, 42]) {
    const body = JSON.parse(fixture.valid);
    body.tables[0].rows[0][0] = count;
    body.private = "sensitive fixture";
    const result = await execute(JSON.stringify(body));
    assert.deepEqual({ ...result.data }, { "event-count": count });
    assert.equal(result.untrusted, true);
  }
  const rejectsWithoutAssertionFailure = error => !(error instanceof assert.AssertionError);
  for (const [name, body] of Object.entries(fixture.invalidResponses)) await assert.rejects(execute(body), rejectsWithoutAssertionFailure, name);
  for (const status of [302, 401, 403, 429, 500]) await assert.rejects(execute(fixture.valid, status), rejectsWithoutAssertionFailure);
})();
