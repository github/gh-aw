// Keeps the azure_monitor_node_script.cjs argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { decodePlan, executeConnector } = require(process.argv[1]);
const { formatConnectorArguments } = require(require("node:path").join(require("node:path").dirname(process.argv[1]), "connector_content.cjs"));
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const writer = decodePlan(fixture.plan).connection.credentials["job-runner"].secret;
const env = { ["GH_AW_CONNECTOR_SECRET_" + writer]: "synthetic-token" };
const valid = { "job-id": fixture.job, reason: fixture.reason };
(async () => {
  let forbiddenSecrets = 0,
    forbiddenHTTP = 0;
  const noSecrets = new Proxy(
    {},
    {
      get() {
        forbiddenSecrets++;
        throw Error("unexpected secret access");
      },
    }
  );
  const noHTTP = async () => {
    forbiddenHTTP++;
    throw Error("unexpected HTTP");
  };
  const forbidden = { env: noSecrets, fetchImpl: noHTTP };
  for (const invalid of [{}, { "job-id": "999", reason: fixture.reason }, { "job-id": "abc", reason: fixture.reason }, { "job-id": fixture.job, reason: "x".repeat(2001) }, { ...valid, notebook_params: "x" }]) {
    await assert.rejects(executeConnector(fixture.plan, "safe-output", "run-job", invalid, forbidden));
    await assert.rejects(executeConnector(fixture.plan, "safe-output", "run-job", invalid, { ...forbidden, staged: true }));
  }
  await assert.rejects(executeConnector(fixture.plan, "mcp", "run-job", valid, forbidden));
  const intent = await executeConnector(fixture.plan, "safe-output", "run-job", valid, { ...forbidden, staged: true });
  assert.equal(intent.staged, true);
  assert.equal(intent.request.operation, "run-job");
  assert.equal(forbiddenSecrets, 0);
  assert.equal(forbiddenHTTP, 0);

  async function execute(body, status = 200, args = valid) {
    let calls = 0;
    try {
      return await executeConnector(fixture.plan, "safe-output", "run-job", args, {
        env,
        fetchImpl: async (target, init) => {
          calls++;
          const url = new URL(target);
          assert.equal(url.origin, fixture.origin);
          assert.equal(url.pathname, "/api/2.1/jobs/run-now");
          assert.equal(init.method, "POST");
          assert.equal(init.redirect, "manual");
          assert.equal(new Headers(init.headers).get("Authorization"), "Bearer synthetic-token");
          const sent = JSON.parse(init.body);
          assert.deepEqual(Object.keys(sent).sort(), ["job_id", "job_parameters"]);
          assert.equal(sent.job_id, fixture.job);
          assert.deepEqual(Object.keys(sent.job_parameters), ["reason"]);
          assert.equal(sent.job_parameters.reason, args.reason);
          return new Response(body, { status });
        },
      });
    } finally {
      assert.equal(calls, 1, "run-now is a non-idempotent POST and is never retried");
    }
  }
  const result = await execute(JSON.stringify({ run_id: 42, number_in_job: 42 }));
  assert.deepEqual({ ...result.data }, { "run-id": 42 });
  const rejectsWithoutAssertionFailure = error => !(error instanceof assert.AssertionError);
  // 9007199254740993 exceeds Number.MAX_SAFE_INTEGER; the shared parser rejects it after the POST.
  for (const body of ['{"run_id":"42"}', "{}", '{"run_id":9007199254740993}']) await assert.rejects(execute(body), rejectsWithoutAssertionFailure, body);
  for (const status of [403, 503]) await assert.rejects(execute('{"error_code":"X"}', status), rejectsWithoutAssertionFailure);

  // body-plain publication: formatted reasons keep literal text and attribution within the 2,000-character bound.
  process.env.GH_AW_WORKFLOW_NAME = "Trusted review";
  process.env.GH_AW_WORKFLOW_ID = "trusted-review";
  process.env.GITHUB_REPOSITORY = "owner/repo";
  process.env.GITHUB_RUN_ID = "123";
  const plan = decodePlan(fixture.plan);
  const literal = "Rows x < y && y > z";
  for (const footer of [true, false]) {
    for (const reason of [fixture.reason, literal, "Rows: **bold**", "x".repeat(2000), "😀".repeat(2000)]) {
      const args = formatConnectorArguments(plan, "run-job", { "job-id": fixture.job, reason }, { config: { footer } });
      assert.equal(args["job-id"], fixture.job);
      assert.ok(Array.from(args.reason).length <= 2000, "formatted reason must fit maxLength");
      assert.ok(args.reason.includes("gh-aw-agentic-workflow: Trusted review"), "provenance must survive trimming");
      assert.ok(!args.reason.includes("&lt;") && !args.reason.includes("&amp;"), "plain text must not be HTML-escaped");
      assert.ok(!args.reason.includes("**"), "body-plain sends plain text, not Markdown");
      if (reason.length < 100 && !reason.includes("**")) assert.ok(args.reason.startsWith(reason), "short literal reasons are kept verbatim");
      const staged = await executeConnector(fixture.plan, "safe-output", "run-job", args, { ...forbidden, staged: true });
      assert.deepEqual(JSON.parse(JSON.stringify(staged.request.arguments)), args);
      assert.deepEqual({ ...(await execute(JSON.stringify({ run_id: 7 }), 200, args)).data }, { "run-id": 7 });
    }
  }
  assert.equal(forbiddenSecrets, 0);
  assert.equal(forbiddenHTTP, 0);
})();
