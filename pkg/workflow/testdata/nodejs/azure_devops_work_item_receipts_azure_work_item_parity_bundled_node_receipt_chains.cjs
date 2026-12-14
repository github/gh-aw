// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  let calls = 0;
  const env = {
    GH_AW_CONNECTOR_BINDING_RUN: fixture.run,
    GH_AW_CONNECTOR_BINDING_KEY: fixture.key,
    GH_AW_CONNECTOR_BINDING_RECEIPTS: JSON.stringify([fixture.receipt]),
    GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token",
  };
  const fetchImpl = async (target, init) => {
    calls++;
    const url = new URL(target);
    if (init.method === "PATCH") {
      assert.equal(url.pathname, "/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workitems/9001");
      assert.deepEqual(JSON.parse(init.body), [{ op: "add", path: "/fields/System.State", value: "Closed" }]);
    }
    return Response.json({ id: 9001, fields: { "System.TeamProject": "Approved Project", "System.WorkItemType": fixture.kind } });
  };
  const result = await executeConnector(fixture.plan, "safe-output", "set-work-item-state", fixture.args, { env, fetchImpl });
  assert.equal(result.data["work-item"], 9001);
  assert.equal(calls, 1, "Node accepts Go's authenticated normalized numeric receipt");
  await assert.rejects(
    executeConnector(fixture.plan, "safe-output", "set-work-item-state", fixture.args, {
      env: { ...env, GH_AW_CONNECTOR_BINDING_RECEIPTS: "[]" },
      fetchImpl,
    })
  );
  assert.equal(calls, 1);
  const created = await executeConnector(fixture.plan, "safe-output", fixture.creator, fixture.createArgs, {
    env: { ...env, GH_AW_CONNECTOR_BINDING_RECEIPTS: "[]" },
    fetchImpl,
  });
  assert.ok(created.createdResource);
  const payload = JSON.parse(Buffer.from(created.createdResource.split(".")[0], "base64url").toString("utf8"));
  assert.equal(payload.Value, "9001", "integer receipt IDs normalize to canonical string authority");
  assert.equal(payload.Producer, fixture.creator);
  await executeConnector(fixture.plan, "safe-output", "set-work-item-state", fixture.args, {
    env: { ...env, GH_AW_CONNECTOR_BINDING_RECEIPTS: JSON.stringify([created.createdResource]) },
    fetchImpl,
  });
  assert.equal(calls, 3);
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
