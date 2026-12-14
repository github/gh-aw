// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const test of fixture.cases) {
    let reads = 0,
      writes = 0;
    const fetchImpl = async (target, init) => {
      const url = new URL(target);
      if (init.method === "PATCH") {
        writes++;
        assert.equal(test.allowed, true, test.name);
        assert.equal(JSON.parse(init.body)[0].value.url, "vstfs:///Git/Ref/33333333-3333-4333-8333-333333333333%2F55555555-5555-4555-8555-555555555555%2FGBmain");
      } else {
        reads++;
        if (url.pathname.endsWith("/refs")) {
          assert.equal(url.searchParams.get("filter"), "heads/main");
          assert.equal(url.searchParams.get("$top"), "2");
          return new Response(test.response, { status: 200 });
        }
        if (url.pathname.includes("/git/"))
          return Response.json({
            id: fixture.args["repository-id"],
            project: { id: fixture.args.project },
          });
      }
      return Response.json({ id: 9876, fields: { "System.TeamProject": "Approved Project" } });
    };
    const execute = () =>
      executeConnector(fixture.plan, "safe-output", "link-work-item-to-branch", fixture.args, {
        env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
        fetchImpl,
      });
    if (test.allowed) await execute();
    else await assert.rejects(execute(), undefined, test.name);
    assert.equal(reads, 3, test.name);
    assert.equal(writes, test.allowed ? 1 : 0, test.name);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
