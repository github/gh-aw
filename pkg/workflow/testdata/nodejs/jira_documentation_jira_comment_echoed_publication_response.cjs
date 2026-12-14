// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { decodePlan, executeConnector } = require(input.assets + "/connector_runtime.cjs");
const { formatConnectorArguments } = require(input.assets + "/connector_content.cjs");
process.env = { GH_AW_WORKFLOW_NAME: "Offline Jira review" };
const env = { GH_AW_CONNECTOR_SECRET_JIRA_REST_BASIC_AUTH: "fixture-writer" };
const plan = decodePlan(input.plan);
const prepared = [];
(async () => {
  for (const text of ["x".repeat(20000), "\u{1f4ac}".repeat(32767), '"\\'.repeat(16000)]) {
    const args = formatConnectorArguments(plan, "add-comment", { issue: "APP-1", text });
    assert.ok(Array.from(args.text).length <= 32767);
    const staged = await executeConnector(input.plan, "safe-output", "add-comment", args, {
      staged: true,
      env: new Proxy(
        {},
        {
          get() {
            throw Error("Staging accessed credentials");
          },
        }
      ),
      fetchImpl: async () => {
        throw Error("Staging made a request");
      },
    });
    assert.equal(staged.staged, true);
    let writes = 0;
    const result = await executeConnector(input.plan, "safe-output", "add-comment", args, {
      env,
      fetchImpl: async (url, init) => {
        writes++;
        assert.equal(init.method, "POST");
        const request = JSON.parse(init.body);
        const response = JSON.stringify({ id: "20001", body: request.body, author: { accountId: "fixture-author" }, self: String(url) + "/20001" }).replace(
          /[\u007f-\uffff]/g,
          char => "\\u" + char.charCodeAt(0).toString(16).padStart(4, "0")
        );
        assert.ok(Buffer.byteLength(response) > 16384);
        return new Response(response, { status: 201 });
      },
    });
    assert.equal(writes, 1, "successful appends must not retry");
    assert.deepEqual({ ...result.data }, { "comment-id": "20001" });
    prepared.push(args);
  }
  let writes = 0;
  await assert.rejects(
    () =>
      executeConnector(input.plan, "safe-output", "add-comment", prepared[0], {
        env,
        fetchImpl: async () => {
          writes++;
          return new Response(JSON.stringify({ id: "20001", padding: "x".repeat(1048576) }), { status: 201 });
        },
      }),
    /byte bound/
  );
  assert.equal(writes, 1, "over-budget responses must not retry a possibly accepted append");
  process.stdout.write(JSON.stringify(prepared));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
