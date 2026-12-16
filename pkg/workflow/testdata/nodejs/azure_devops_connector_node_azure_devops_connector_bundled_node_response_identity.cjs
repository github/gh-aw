// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const [operation, args] of Object.entries(fixture.args)) {
    for (const token of ["9877", '"9876"', "9876.0", "9.876e3", "9876.0000000000000001", "09876", "-9876", "-0", "9007199254740992", "9007199254740993", "null", "true", '["9876"]', '{"id":9876}']) {
      let calls = 0;
      const key = operation === "comment-on-work-item" ? "workItemId" : "id";
      const body = '{"' + key + '":' + token + ',"fields":{"System.TeamProject":"Approved Project"}}';
      await assert.rejects(
        executeConnector(fixture.plan, "safe-output", operation, args, {
          env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
          fetchImpl: async () => {
            calls++;
            return new Response(body, { status: 200 });
          },
        }),
        token === "9877" ? /exact resource input/ : /Connector|connector/
      );
      assert.equal(calls, 1);
    }
  }
})();
