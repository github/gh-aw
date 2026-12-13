// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { join, dirname } = require("node:path");
const { executeConnector, decodePlan } = require(process.argv[1]);
const { formatConnectorArguments } = require(join(dirname(process.argv[1]), "connector_content.cjs"));
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const task = JSON.parse(input.task),
  story = JSON.parse(input.story);
const args = { task: "120000000000001", workspace: "120000000000002", text: "Prepared next step." };
const env = { GH_AW_CONNECTOR_SECRET_ASANA_READ_ACCESS_TOKEN: "synthetic-reader", GH_AW_CONNECTOR_SECRET_ASANA_WRITE_ACCESS_TOKEN: "synthetic-writer" };
let forbiddenSecrets = 0,
  forbiddenCalls = 0;
const secretFree = new Proxy(
  {},
  {
    get() {
      forbiddenSecrets++;
      throw Error("staging read a credential");
    },
  }
);
const response = (body, status = 200) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status, headers: { "content-type": "application/json" } });
async function main() {
  const read = await executeConnector(
    input.reader,
    "mcp",
    "get-task",
    { task: args.task, workspace: args.workspace },
    {
      env,
      fetchImpl: async (url, init) => {
        assert.equal(new URL(url).pathname, "/api/1.0/tasks/" + args.task);
        assert.equal(new URL(url).searchParams.get("opt_fields"), "resource_type,name,notes,completed,modified_at,workspace.resource_type");
        assert.equal(init.headers.Authorization, "Bearer synthetic-reader");
        return response(task);
      },
    }
  );
  assert.equal(read.data.notes, task.data.notes);
  assert.equal(read.data.completed, false);
  assert.ok(!JSON.stringify(read.data).includes("unprojected-fixture"));
  for (const text of ["Observed x < y && y > z.", "😀".repeat(4000), '\\"'.repeat(2000)]) {
    const formatted = formatConnectorArguments(decodePlan(input.writer), "add-comment", { ...args, text }, { config: { footer: false } });
    assert.ok(formatted.text.includes("gh-aw-agentic-workflow:"));
    assert.ok(!formatted.text.includes("<!--"));
    assert.ok(Array.from(formatted.text).length <= 4000);
    if (text.startsWith("Observed")) assert.ok(formatted.text.includes(text));
    const staged = await executeConnector(input.writer, "safe-output", "add-comment", formatted, {
      staged: true,
      env: secretFree,
      fetchImpl: async () => {
        forbiddenCalls++;
        throw Error("staging sent HTTP");
      },
    });
    assert.deepEqual(JSON.parse(JSON.stringify(staged.request.arguments)), formatted);
    let calls = 0;
    const result = await executeConnector(input.writer, "safe-output", "add-comment", formatted, {
      env,
      fetchImpl: async (url, init) => {
        calls++;
        const parsed = new URL(url);
        assert.equal(parsed.origin, "https://app.asana.com");
        assert.equal(init.headers.Authorization, "Bearer synthetic-writer");
        if (init.method === "GET") {
          assert.equal(parsed.pathname, "/api/1.0/tasks/" + args.task);
          assert.equal(parsed.searchParams.get("opt_fields"), "resource_type,workspace.resource_type");
          return response(task);
        }
        assert.equal(init.method, "POST");
        assert.equal(parsed.pathname, "/api/1.0/tasks/" + args.task + "/stories");
        assert.equal(parsed.search, "");
        const body = JSON.parse(init.body);
        assert.deepEqual(body, { data: { text: formatted.text }, options: { fields: ["resource_type", "resource_subtype", "type", "text", "target.resource_type"] } });
        return response(JSON.stringify({ data: { ...story.data, text: formatted.text } }).replaceAll("😀", "\\ud83d\\ude00"), 201);
      },
    });
    assert.equal(calls, 2);
    assert.deepEqual(JSON.parse(JSON.stringify(result.data)), { task: args.task, story: story.data.gid });
  }
  for (const invalid of [
    { ...args, task: "unapproved" },
    { ...args, workspace: "unapproved" },
    { ...args, task: 120000000000001 },
    { ...args, task: "../tasks" },
    { ...args, url: "https://example.test" },
    { ...args, text: "" },
    { ...args, text: " \n\t" },
    { ...args, text: "😀".repeat(4001) },
  ]) {
    for (const staged of [false, true]) {
      await assert.rejects(() =>
        executeConnector(input.writer, "safe-output", "add-comment", invalid, {
          staged,
          env: secretFree,
          fetchImpl: async () => {
            forbiddenCalls++;
            throw Error("invalid arguments sent HTTP");
          },
        })
      );
    }
  }
  assert.equal(forbiddenSecrets, 0);
  assert.equal(forbiddenCalls, 0);
  for (const test of input.cases) {
    let calls = 0;
    const options = {
      env,
      fetchImpl: async (_url, init) => {
        calls++;
        if (test.Phase === "safe-output" && !test.Policy && init.method === "GET") return response(task);
        return response(test.Body, test.Status);
      },
    };
    const reading = test.Phase === "agent";
    await assert.rejects(
      () => executeConnector(input[reading ? "reader" : "writer"], reading ? "mcp" : "safe-output", reading ? "get-task" : "add-comment", reading ? { task: args.task, workspace: args.workspace } : args, options),
      error => !error.message.includes("private-fixture")
    );
    assert.equal(calls, reading || test.Policy ? 1 : 2, test.Name);
  }
}
main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
