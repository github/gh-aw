// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const mismatch of [false, true]) {
    let calls = 0;
    const fetchImpl = async (target, init) => {
      calls++;
      if (init.method === "PATCH") assert.equal(mismatch, false);
      return Response.json({
        id: 9876,
        fields: {
          "System.TeamProject": "Approved Project",
          "System.Title": "Agent: approved",
          "System.Tags": mismatch ? "not-agent-reviewed" : "triaged; agent-reviewed",
          "System.AreaPath": "Approved Project\\Backend\\API",
        },
      });
    };
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("staging resolved credentials");
        },
      }
    );
    await executeConnector(fixture.plan, "safe-output", "clear-work-item-description", fixture.args, { staged: true, env: noSecrets, fetchImpl });
    assert.equal(calls, 0);
    const execute = () =>
      executeConnector(fixture.plan, "safe-output", "clear-work-item-description", fixture.args, {
        env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
        fetchImpl,
      });
    if (mismatch) await assert.rejects(execute());
    else await execute();
    assert.equal(calls, mismatch ? 1 : 2);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
