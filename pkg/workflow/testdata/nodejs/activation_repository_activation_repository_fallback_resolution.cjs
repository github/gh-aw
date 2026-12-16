// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const context = {
  github: {
    repository: "caller-org/caller-repo",
    event: { repository: { name: "caller-repo" } },
  },
  needs: { activation: { outputs: {} } },
};
// These compiler-owned expressions run in Actions, not the restricted import evaluator.
function evaluateActionsFallback(expression) {
  for (const operand of expression.split("||")) {
    assert.match(operand.trim(), /^(?:needs\.activation\.outputs\.[a-z_]+|github\.repository|github\.event\.repository\.name)$/);
    const value = operand
      .trim()
      .split(".")
      .reduce((value, key) => value?.[key], context);
    if (value) return value;
  }
  return "";
}
const [repository, name] = process.argv.slice(1).map(expression => expression.slice(3, -2).trim());
const { evaluateExpression } = require("./runtime_import.cjs");
assert.throws(() => evaluateExpression(name), /Unauthorized runtime import expression/);
assert.throws(() => evaluateExpression("github.event.repository.name"), /Unauthorized runtime import expression/);
assert.equal(evaluateActionsFallback(repository), "caller-org/caller-repo");
assert.equal(evaluateActionsFallback(name), "caller-repo");
context.needs.activation.outputs.target_repo = "";
context.needs.activation.outputs.target_repo_name = "";
assert.equal(evaluateActionsFallback(repository), "caller-org/caller-repo");
assert.equal(evaluateActionsFallback(name), "caller-repo");
context.needs.activation.outputs.target_repo = "host-org/host-repo";
context.needs.activation.outputs.target_repo_name = "host-repo";
assert.equal(evaluateActionsFallback(repository), "host-org/host-repo");
assert.equal(evaluateActionsFallback(name), "host-repo");
