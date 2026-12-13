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
    GH_AW_CONNECTOR_BINDING_RECEIPTS: JSON.stringify(fixture.receipts),
    GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token",
  };
  const fetchImpl = async (target, init) => {
    calls++;
    const url = new URL(target);
    const id = Number(url.pathname.split("/").pop());
    if (init.method === "PATCH") {
      assert.equal(id, 9001);
      assert.equal(JSON.parse(init.body)[0].value.url, "https://dev.azure.com/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workItems/9002");
    } else assert.equal(init.method, "GET");
    return Response.json({ id, fields: { "System.TeamProject": "Approved Project" } });
  };
  const noSecrets = new Proxy(
    {},
    {
      get() {
        throw Error("staging resolved credentials");
      },
    }
  );
  await executeConnector(fixture.plan, "safe-output", "link-work-item-by-id", fixture.args, { staged: true, env: noSecrets, fetchImpl });
  assert.equal(calls, 0);
  await executeConnector(fixture.plan, "safe-output", "link-work-item-by-id", fixture.args, { env, fetchImpl });
  assert.equal(calls, 3);
  await assert.rejects(
    executeConnector(fixture.plan, "safe-output", "link-work-item-by-id", fixture.args, {
      env: { ...env, GH_AW_CONNECTOR_BINDING_RECEIPTS: JSON.stringify(fixture.receipts.slice(0, 1)) },
      fetchImpl,
    })
  );
  assert.equal(calls, 3);
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
