// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const [operation, field, op] of [
    ["clear-work-item-description", "System.Description", "add"],
    ["clear-work-item-repro-steps", "Microsoft.VSTS.TCM.ReproSteps", "add"],
    ["clear-work-item-tags", "System.Tags", "replace"],
    ["create-work-item", null, null],
  ]) {
    let calls = 0;
    const args = field ? fixture.args : fixture.create;
    const fetchImpl = async (target, init) => {
      calls++;
      const patch = JSON.parse(init.body);
      if (field) assert.deepEqual(patch, [{ op, path: "/fields/" + field, value: "" }]);
      else {
        assert.equal(init.method, "POST");
        assert.equal(patch.length, 7);
        const fields = Object.fromEntries(patch.map(item => [item.path, item.value]));
        assert.equal(fields["/fields/Custom.CostCenter"], "CC-42");
        assert.equal(fields["/fields/System.AssignedTo"], "approved@example.invalid");
        assert.equal(fields["/fields/System.Tags"], "triaged; backend");
        assert.equal(fields["/relations/-"].rel, "ArtifactLink");
      }
      return Response.json({ id: field ? 9876 : 9001, fields: { "System.TeamProject": "Approved Project" } });
    };
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("staging resolved credentials");
        },
      }
    );
    await executeConnector(fixture.plan, "safe-output", operation, args, { staged: true, env: noSecrets, fetchImpl });
    assert.equal(calls, 0);
    await executeConnector(fixture.plan, "safe-output", operation, args, {
      env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
      fetchImpl,
    });
    assert.equal(calls, 1);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
