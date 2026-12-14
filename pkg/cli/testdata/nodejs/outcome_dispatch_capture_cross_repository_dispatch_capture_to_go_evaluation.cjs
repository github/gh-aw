// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const path = require("node:path");
const [scripts, root] = process.argv.slice(1);
global.core = { info() {}, warning() {}, error() {} };
global.context = {
  repo: { owner: "caller-org", repo: "caller-repo" },
  ref: "refs/heads/caller-main",
  payload: { repository: { default_branch: "caller-main" } },
};
global.github = {
  rest: {
    actions: {
      createWorkflowDispatch: async parameters => {
        assert.deepEqual(parameters, {
          owner: "remote-org",
          repo: "remote-repo",
          workflow_id: "worker.lock.yml",
          ref: "refs/heads/remote-main",
          inputs: {},
          return_run_details: true,
        });
        return { data: { workflow_run_id: 987654 } };
      },
    },
  },
};
const { main } = require(path.join(scripts, "dispatch_workflow.cjs"));
const { extractCreatedItemFromResult, createManifestLogger } = require(path.join(scripts, "safe_output_manifest.cjs"));
(async () => {
  const handler = await main({
    "target-repo": "remote-org/remote-repo",
    "target-ref": "refs/heads/remote-main",
    allowed_repos: ["remote-org/remote-repo"],
    workflows: ["worker"],
    workflow_files: { worker: ".lock.yml" },
  });
  const result = await handler({ type: "dispatch_workflow", workflow_name: "worker", inputs: {} }, {});
  assert.equal(result.success, true, result.error);
  createManifestLogger(path.join(root, "safe-output-items.jsonl"))(extractCreatedItemFromResult("dispatch_workflow", result));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
