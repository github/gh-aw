const assert = require("node:assert/strict");
const { main: createDispatchHandler } = require("../../../../actions/setup/js/dispatch_workflow.cjs");
const { loadConfig } = require("../../../../actions/setup/js/safe_output_handler_manager.cjs");
const { attachHandlers } = require("../../../../actions/setup/js/safe_outputs_tools_loader.cjs");
const { normalizeSafeOutputToolArguments } = require("../../../../actions/setup/js/safe_outputs_mcp_arguments.cjs");

global.core = { info() {}, debug() {}, warning() {}, error() {} };
global.context = { repo: { owner: "octo", repo: "test" }, payload: { repository: { default_branch: "main" } } };
const requests = [];
global.github = {
  rest: { actions: { createWorkflowDispatch: async request => requests.push(request) } },
};

async function checkContract() {
  const config = loadConfig().dispatch_workflow;
  const tools = JSON.parse(process.env.GH_AW_TOOLS_META_JSON).dynamic_tools;
  const tool = tools.find(tool => tool.name === "worker");
  assert.ok(tool, "Expected a tool generated from the compiled worker");
  assert.deepEqual(tool.inputSchema.properties.ref, { type: "string", description: "Release identifier" });
  assert.deepEqual(tool.inputSchema.required, ["dispatch_ref", "ref"]);
  const withOverride = process.argv[2] === "allowlisted override";
  assert.equal(tool._dispatch_ref_parameter, "dispatch-ref-3");
  assert.equal(tool.inputSchema.properties["dispatch-ref-3"].type, "string");

  const [worker, legacy] = attachHandlers([tool, tools.find(tool => tool.name === "legacy")], {
    defaultHandler: type => async message => {
      assert.equal(type, "dispatch_workflow");
      const handler = await createDispatchHandler(config);
      return handler({ type, ...message }, {});
    },
  });
  const workerInputs = { ref: "release-42", dispatch_ref: "worker-value", DISPATCH_REF_2: "second-value" };
  for (const [args, expectedRef] of [
    [workerInputs, "refs/heads/main"],
    [{ ...workerInputs, "dispatch-ref-3": "main" }, "refs/heads/main"],
    ...(withOverride ? [[{ ...workerInputs, DISPATCH_REF_3: "branches/test" }, "refs/heads/branches/test"]] : []),
  ]) {
    const result = await worker.handler(normalizeSafeOutputToolArguments(worker.name, args, undefined, worker.inputSchema));
    assert.equal(result.success, true, result.error);
    const request = requests.shift();
    assert.equal(request.workflow_id, "worker.lock.yml");
    assert.equal(request.ref, expectedRef);
    assert.equal(request.inputs.ref, "release-42");
    assert.equal(request.inputs.dispatch_ref, "worker-value");
    assert.equal(request.inputs.DISPATCH_REF_2, "second-value");
    assert.ok(!Object.hasOwn(request.inputs, "dispatch-ref-3"));
  }
  const result = await worker.handler(normalizeSafeOutputToolArguments(worker.name, { ...workerInputs, "dispatch-ref-3": "unapproved" }, undefined, worker.inputSchema));
  assert.equal(result.success, false);
  assert.match(result.error, /not in allowed-refs/);
  assert.deepEqual(requests, []);

  const legacyArgs = { ref: withOverride ? "branches/test" : "main", message: "legacy value" };
  const legacyResult = await legacy.handler(normalizeSafeOutputToolArguments(legacy.name, legacyArgs, undefined, legacy.inputSchema));
  assert.equal(legacyResult.success, true, legacyResult.error);
  const legacyRequest = requests.shift();
  assert.equal(legacyRequest.ref, withOverride ? "refs/heads/branches/test" : "refs/heads/main");
  assert.equal(legacyRequest.inputs.message, "legacy value");
  assert.ok(!Object.hasOwn(legacyRequest.inputs, "ref"));
  assert.deepEqual(requests, []);
}

checkContract();
