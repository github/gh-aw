// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { resolveMCPConfigExpressions } = require("../../actions/setup/js/start_mcp_gateway.cjs");
const { decodePlan } = require("../../actions/setup/js/connector_runtime.cjs");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const config = resolveMCPConfigExpressions(input.config, new Proxy({}, { get: () => "must-not-replace-frozen-plan" }));
const snapshot = config.mcpServers.linear.env.GH_AW_CONNECTOR_PLAN;
assert.equal(snapshot, input.snapshot);
const plan = decodePlan(snapshot);
assert.equal(plan.digest, input.digest);
assert.match(plan.spec.mcp["list-issues"].request.graphql, /\$team: String!/);
assert.match(plan.spec.mcp["list-issues"].request.graphql, /team\(id: \$team\)/);
