// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { decodePlan, executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
assert.deepEqual(Object.keys(decodePlan(fixture.plan).spec.credentials), ["rest-reader"]);
(async () => {
  for (const [operation, field] of [
    ["get-work-item-description", "System.Description"],
    ["get-bug-repro-steps", "Microsoft.VSTS.TCM.ReproSteps"],
  ]) {
    let calls = 0;
    const options = {
      env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_REST_READER: "fixture-read-token" },
      fetchImpl: async (target, init) => {
        calls++;
        const url = new URL(target);
        assert.equal(url.origin, "https://dev.azure.com");
        assert.equal(init.method, "GET");
        assert.equal(url.searchParams.get("fields"), "System.TeamProject,System.Title,System.State," + field);
        return Response.json({
          id: 9876,
          fields: {
            "System.TeamProject": "Approved Project",
            "System.Title": "Untrusted title",
            "System.State": "Active",
            [field]: "Untrusted body",
            "Custom.Secret": "never projected",
          },
          url: "https://evil.invalid/must-not-follow",
        });
      },
    };
    const result = await executeConnector(fixture.plan, "mcp", operation, fixture.args, options);
    assert.equal(result.untrusted, true);
    assert.deepEqual(JSON.parse(JSON.stringify(result.data)), { "work-item": 9876, title: "Untrusted title", state: "Active", body: "Untrusted body" });
    assert.equal(calls, 1);
    await assert.rejects(
      executeConnector(fixture.plan, "mcp", operation, fixture.args, {
        ...options,
        env: { AZURE_DEVOPS_EXT_PAT: "not-a-fallback", SYSTEM_ACCESSTOKEN: "not-a-fallback" },
      }),
      /credential resolution failed/
    );
    assert.equal(calls, 1);
    await assert.rejects(
      executeConnector(
        fixture.plan,
        "mcp",
        operation,
        { ...fixture.args, "work-item": "9877" },
        {
          ...options,
          fetchImpl: async () =>
            Response.json({
              id: 9876,
              fields: { "System.TeamProject": "Approved Project", "System.Title": "x", "System.State": "Active", [field]: "x" },
            }),
        }
      )
    );
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
