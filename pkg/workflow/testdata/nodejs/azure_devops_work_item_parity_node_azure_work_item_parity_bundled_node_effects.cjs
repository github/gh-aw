// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { decodePlan, executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const plan = decodePlan(fixture.plan);
assert.deepEqual(Object.keys(plan.spec.credentials), ["writer"]);
(async () => {
  for (const test of fixture.cases) {
    let calls = 0;
    const fetchImpl = async (target, init) => {
      calls++;
      const url = new URL(target);
      assert.equal(url.origin, "https://dev.azure.com");
      assert.equal(url.searchParams.get("api-version"), "7.1");
      assert.equal(init.redirect, "manual");
      assert.equal(init.headers["Content-Type"], "application/json-patch+json");
      let expected,
        id = 9876;
      if (test.input === "work-item-type") {
        id = 9001;
        assert.equal(init.method, "POST");
        assert.equal(decodeURIComponent(url.pathname), "/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workitems/$" + test.args["work-item-type"]);
        expected = [
          { op: "add", path: "/fields/System.Title", value: test.args.title },
          { op: "add", path: "/fields/" + test.field, value: test.args.body },
          { op: "add", path: "/multilineFieldsFormat/" + test.field, value: "Markdown" },
        ];
      } else {
        assert.equal(init.method, "PATCH");
        assert.equal(url.pathname, "/contoso/33333333-3333-4333-8333-333333333333/_apis/wit/workitems/9876");
        expected =
          test.input === "link-type" ? [{ op: "add", path: "/relations/-", value: { rel: test.args["link-type"], url: test.args["target-url"] } }] : [{ op: test.patchOp, path: "/fields/" + test.field, value: test.args[test.input] }];
        if (test.input === "body") expected.push({ op: "add", path: "/multilineFieldsFormat/" + test.field, value: "Markdown" });
      }
      assert.deepEqual(JSON.parse(init.body), expected);
      return Response.json({
        id,
        fields: {
          "System.TeamProject": "Approved Project",
          "System.WorkItemType": test.args["work-item-type"],
        },
        private: "never projected",
      });
    };
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("staging read a credential");
        },
      }
    );
    const staged = await executeConnector(fixture.plan, "safe-output", test.operation, test.args, {
      staged: true,
      env: noSecrets,
      fetchImpl,
    });
    assert.deepEqual(JSON.parse(JSON.stringify(staged)), { staged: true, request: test.request });
    assert.equal(calls, 0);
    const result = await executeConnector(fixture.plan, "safe-output", test.operation, test.args, {
      env: { GH_AW_CONNECTOR_SECRET_APPROVED_AZURE_WRITER: "fixture-write-token" },
      fetchImpl,
    });
    assert.equal(result.untrusted, true);
    assert.deepEqual(JSON.parse(JSON.stringify(result.data)), { "work-item": test.input === "work-item-type" ? 9001 : 9876 });
    assert.equal(calls, 1, "no read-rewrite or automatic retry");
    const bad = { ...test.args, unexpected: "never accepted" };
    await assert.rejects(
      executeConnector(fixture.plan, "safe-output", test.operation, bad, {
        staged: true,
        env: noSecrets,
        fetchImpl,
      })
    );
    assert.equal(calls, 1);
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
