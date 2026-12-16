// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { decodePlan, executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const plan = decodePlan(fixture.plan);
assert.deepEqual(Object.keys(plan.spec.credentials), ["writer"]);
(async () => {
  for (const { operation, args, request } of fixture.cases) {
    let calls = 0;
    const fetchImpl = async (target, init) => {
      calls++;
      const url = new URL(target);
      assert.equal(url.origin, "https://dev.azure.com");
      assert.equal(init.redirect, "manual");
      assert.equal(init.headers.Authorization, "Bearer fixture-write-token");
      const base = "/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/";
      let response = { id: 9876, fields: { "System.TeamProject": "Approved Project" } };
      const body = JSON.parse(init.body);
      if (operation === "comment-on-work-item") {
        assert.equal(init.method, "POST");
        assert.equal(url.pathname, base + "workItems/9876/comments");
        assert.equal(url.searchParams.get("api-version"), "7.1-preview.4");
        assert.equal(url.searchParams.get("format"), "markdown");
        assert.equal(init.headers["Content-Type"], "application/json");
        assert.deepEqual(body, { text: args.text });
        response = { workItemId: 9876 };
      } else {
        assert.equal(init.headers["Content-Type"], "application/json-patch+json");
        assert.equal(url.searchParams.get("api-version"), "7.1");
        assert.equal(init.method, operation === "create-work-item" ? "POST" : "PATCH");
        assert.equal(url.pathname, base + "workitems/" + (operation === "create-work-item" ? "$Task" : "9876"));
        let patch = { op: "add", path: "/fields/System.Title", value: args.title };
        if (operation === "assign-work-item") patch = { op: "add", path: "/fields/System.AssignedTo", value: args.assignee };
        if (operation === "link-work-items")
          patch = {
            op: "add",
            path: "/relations/-",
            value: {
              rel: "System.LinkTypes.Related",
              url: "https://dev.azure.com/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workItems/9877",
            },
          };
        assert.deepEqual(body, [patch]);
      }
      return new Response(JSON.stringify(response), { status: 200 });
    };
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("staging accessed a credential");
        },
      }
    );
    const staged = await executeConnector(fixture.plan, "safe-output", operation, args, { staged: true, env: noSecrets, fetchImpl });
    assert.deepEqual(JSON.parse(JSON.stringify(staged)), { staged: true, request });
    assert.equal(calls, 0);
    const field = operation === "comment-on-work-item" ? "text" : "title";
    if (args[field] !== undefined) {
      const limit = field === "text" ? 4000 : 256;
      const tooLong = { ...args, [field]: String.fromCodePoint(0x1f600).repeat(limit + 1) };
      await assert.rejects(executeConnector(fixture.plan, "safe-output", operation, tooLong, { staged: true, env: noSecrets, fetchImpl }));
      assert.equal(calls, 0);
    }
    const result = await executeConnector(fixture.plan, "safe-output", operation, args, {
      env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
      fetchImpl,
    });
    assert.equal(result.untrusted, true);
    assert.equal(calls, 1);
    const expected = operation === "comment-on-work-item" ? { "/workItemId": "work-item" } : { "/id": "work-item" };
    if (operation === "create-work-item") assert.equal(plan.spec.safeOutputs[operation].responseResourceInputs, undefined);
    else assert.deepEqual(JSON.parse(JSON.stringify(plan.spec.safeOutputs[operation].responseResourceInputs)), expected);
  }
})();
