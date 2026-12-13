// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const { plan, cases } = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const f of cases) {
    let calls = 0;
    await executeConnector(plan, "mcp", f.operation, f.args, {
      env: { ["GH_AW_CONNECTOR_SECRET_" + f.secret]: "fixture-read-token" },
      fetchImpl: async target => {
        calls++;
        const url = new URL(target);
        assert.deepEqual(Object.fromEntries(url.searchParams), f.query);
        return Response.json(f.response, {
          headers: {
            "x-ms-continuationtoken": "never-auto-follow",
            Link: "<https://evil.invalid/page>; rel=next",
          },
        });
      },
    });
    assert.equal(calls, 1, "only the caller's explicit page is fetched");
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
