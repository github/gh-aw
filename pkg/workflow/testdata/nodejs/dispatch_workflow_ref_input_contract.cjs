const assert = require("node:assert/strict");
const { main: createDispatchHandler } = require("../../../../actions/setup/js/dispatch_workflow.cjs");
const { loadConfig } = require("../../../../actions/setup/js/safe_output_handler_manager.cjs");
const { attachHandlers } = require("../../../../actions/setup/js/safe_outputs_tools_loader.cjs");

global.core = { info() {}, debug() {}, warning() {}, error() {} };
global.context = { repo: { owner: "octo", repo: "test" }, payload: { repository: { default_branch: "main" } } };
const requests = [];
global.github = {
  rest: { actions: { createWorkflowDispatch: async request => requests.push(request) } },
};

async function checkContract() {
  const config = loadConfig().dispatch_workflow;
  const tool = JSON.parse(process.env.GH_AW_TOOLS_META_JSON).dynamic_tools.find(tool => tool.name === "worker");
  assert.ok(tool, "Expected a tool generated from the compiled worker");
  assert.deepEqual(tool.inputSchema.properties.ref, { type: "string", description: "Release identifier" });
  assert.deepEqual(tool.inputSchema.required, ["ref"]);
  const withOverride = process.argv[2] === "allowlisted override";
  assert.equal(tool.inputSchema.properties["dispatch-ref"].type, "string");

  const [worker] = attachHandlers([tool], {
    defaultHandler: type => async message => {
      assert.equal(type, "dispatch_workflow");
      const handler = await createDispatchHandler(config);
      return handler({ type, ...message }, {});
    },
  });
  for (const [args, expectedRef] of [[{ ref: "release-42" }, "refs/heads/main"], ...(withOverride ? [[{ ref: "release-42", "dispatch-ref": "branches/test" }, "refs/heads/branches/test"]] : [])]) {
    const result = await worker.handler(args);
    assert.equal(result.success, true, result.error);
    const request = requests.shift();
    assert.equal(request.workflow_id, "worker.lock.yml");
    assert.equal(request.ref, expectedRef);
    assert.equal(request.inputs.ref, "release-42");
    assert.ok(!Object.hasOwn(request.inputs, "dispatch-ref"));
  }
  const result = await worker.handler({ ref: "release-42", "dispatch-ref": "unapproved" });
  assert.equal(result.success, false);
  assert.match(result.error, /not in allowed-refs/);
  assert.deepEqual(requests, []);
}

checkContract();
