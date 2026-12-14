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
      const url = new URL(target);
      if (url.pathname.endsWith("/refs")) {
        assert.equal(url.searchParams.get("filter"), "heads/feature/approved");
        assert.equal(url.searchParams.get("$top"), "2");
        return Response.json({ count: 1, value: [{ name: mismatch ? "refs/heads/feature/unapproved" : "refs/heads/feature/approved" }] });
      }
      if (url.pathname.includes("/git/"))
        return Response.json({
          id: fixture.args["repository-id"],
          project: { id: fixture.args.project },
        });
      if (init.method === "PATCH") {
        assert.equal(mismatch, false);
        assert.deepEqual(JSON.parse(init.body), [
          {
            op: "add",
            path: "/relations/-",
            value: {
              rel: "ArtifactLink",
              url: "vstfs:///Git/Ref/33333333-3333-4333-8333-333333333333%2F55555555-5555-4555-8555-555555555555%2FGBfeature/approved",
              attributes: { name: "Branch" },
            },
          },
        ]);
      }
      return Response.json({ id: 9876, fields: { "System.TeamProject": "Approved Project" } });
    };
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("staging resolved credentials");
        },
      }
    );
    await executeConnector(fixture.plan, "safe-output", "link-work-item-to-branch", fixture.args, { staged: true, env: noSecrets, fetchImpl });
    assert.equal(calls, 0);
    const execute = () =>
      executeConnector(fixture.plan, "safe-output", "link-work-item-to-branch", fixture.args, {
        env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
        fetchImpl,
      });
    if (mismatch) await assert.rejects(execute());
    else await execute();
    assert.equal(calls, mismatch ? 3 : 4);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
