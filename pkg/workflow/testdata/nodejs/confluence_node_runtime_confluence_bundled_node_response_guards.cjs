// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { executeConnector } = require(process.argv[1]);
(async () => {
  for (const test of input.cases) {
    let calls = 0;
    const fetchImpl = async () => {
      calls++;
      return new Response(test.response, { status: test.status || 200 });
    };
    const run = executeConnector(
      input.encoded,
      "mcp",
      "get-page",
      { "cloud-id": "11111111-2222-4333-8444-555555555555", "space-id": "123", "page-id": "456" },
      { env: { GH_AW_CONNECTOR_SECRET_CONFLUENCE_READ_ACCESS_TOKEN: "fixture-read-token" }, fetchImpl }
    );
    if (test.valid) await run;
    else await assert.rejects(run);
    assert.equal(calls, 1);
  }
  process.stdout.write(String(input.cases.length));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
