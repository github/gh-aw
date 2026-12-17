process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const args = { "site-id": fixture.site, "page-id": fixture.page };
const env = { ["GH_AW_CONNECTOR_SECRET_" + fixture.secret]: "synthetic-token" };

(async () => {
  let credentialReads = 0;
  let requests = 0;
  const guardedEnv = new Proxy(
    {},
    {
      get() {
        credentialReads++;
        throw Error("unexpected credential read");
      },
    }
  );
  const forbiddenFetch = async () => {
    requests++;
    throw Error("unexpected request");
  };
  for (const invalid of fixture.invalidArgs) {
    await assert.rejects(executeConnector(fixture.plan, "mcp", "get-page", invalid, { env: guardedEnv, fetchImpl: forbiddenFetch }));
  }
  assert.equal(credentialReads, 0);
  assert.equal(requests, 0);

  async function execute(body) {
    return executeConnector(fixture.plan, "mcp", "get-page", args, {
      env,
      fetchImpl: async (target, init) => {
        requests++;
        const url = new URL(target);
        assert.equal(url.origin, "https://graph.microsoft.com");
        assert.equal(decodeURIComponent(url.pathname), `/v1.0/sites/${fixture.site}/pages/${fixture.page}/microsoft.graph.sitePage`);
        assert.equal(url.searchParams.get("$expand"), "canvasLayout");
        assert.equal(url.searchParams.size, 1);
        assert.equal(init.method, "GET");
        assert.equal(init.redirect, "manual");
        assert.equal(init.credentials, "omit");
        assert.equal(new Headers(init.headers).get("Authorization"), "Bearer synthetic-token");
        assert.equal(init.body, undefined);
        return new Response(body, { status: 200, headers: { "Content-Type": "application/json" } });
      },
    });
  }

  const result = await execute(fixture.response);
  assert.deepEqual(JSON.parse(JSON.stringify(result.data)), {
    "canvas-layout": { horizontalSections: [{ columns: [{ webparts: [{ innerHtml: "Rollback checks" }] }] }] },
    "last-modified": "2026-10-12T10:00:00Z",
    page: fixture.page,
    title: "Deployment runbook",
    "web-url": "https://contoso.sharepoint.com/sites/ops/SitePages/runbook.aspx",
  });
  assert.equal(result.untrusted, true);
  assert.deepEqual(JSON.parse(JSON.stringify((await execute(fixture.emptyLayout)).data["canvas-layout"])), {});
  await assert.rejects(execute(fixture.wrongIdentity));
  await assert.rejects(execute(fixture.wrongTitleType));
  await assert.rejects(execute(fixture.missingLayout));
  for (const body of fixture.wrongLayouts) await assert.rejects(execute(body));
  await assert.rejects(execute(fixture.oversized));
})();
