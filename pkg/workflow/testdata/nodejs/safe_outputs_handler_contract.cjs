const assert = require("node:assert/strict");
const { loadConfig, loadHandlers } = require("../../../../actions/setup/js/safe_output_handler_manager.cjs");
const { isStagedMode } = require("../../../../actions/setup/js/safe_output_helpers.cjs");

global.core = { info() {}, debug() {}, warning: console.warn, error: console.error };
global.context = { repo: { owner: "octo", repo: "test" }, payload: {} };
global.github = {};
const tokens = new Set();
global.getOctokit = token => {
  tokens.add(token);
  return {};
};

async function checkContract() {
  const config = loadConfig();
  const handlers = await loadHandlers(config, undefined, []);
  // The loader accepts kebab-case too, but the compiler must keep emitting canonical keys.
  const emitted = JSON.parse(process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG);
  for (const key of ["create_issue", "add_comment", "dismiss_pull_request_review"]) {
    assert.ok(Object.hasOwn(emitted, key), `Compiler did not emit ${key}`);
    assert.ok(handlers.has(key), `Handler manager did not load ${key}`);
  }
  assert.equal(config.create_issue.max, 3);
  assert.equal(config.create_issue.title_prefix, "[triage]");
  assert.deepEqual(config.create_issue.labels, ["bug", "triage"]);
  assert.equal(isStagedMode(config.create_issue), false);
  assert.equal(config.dismiss_pull_request_review.max, 2);
  assert.equal(config.dismiss_pull_request_review.staged, true);
  assert.equal(isStagedMode(config.dismiss_pull_request_review), true);
  assert.equal(config.add_comment["github-token"], "${{ steps.add-comment-app-token.outputs.token }}");
  assert.ok(tokens.has(config.add_comment["github-token"]), "Expected the comment client to use the app token expression");
  assert.equal(config.mentions.allowedCollaborators, false);
  assert.deepEqual(config.mentions.allowed, ["octocat"]);
}

checkContract();
