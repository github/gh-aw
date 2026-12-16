// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const childProcess = require("node:child_process");
const config = JSON.parse(fs.readFileSync(0, "utf8"));
const args = { project: "42", "merge-request": "7", body: "Coordination review requested." };
process.env.GH_AW_SAFE_OUTPUTS_STAGED = String(config.authored);
const guard = path.join(config.root, "no-network-or-secret.cjs");
fs.writeFileSync(
  guard,
  [
    "globalThis.fetch = () => { throw new Error('Unexpected network request'); };",
    "process.env = new Proxy(process.env, { get(target, name) {",
    "  if (String(name).startsWith('GH_AW_CONNECTOR_SECRET_')) throw new Error('Unexpected secret access');",
    "  return target[name];",
    "} });",
  ].join("\n")
);
const env = { RUNNER_TEMP: config.root, [config.planEnv]: config.plan };
Object.defineProperty(env, config.secret, {
  get() {
    throw new Error("Generated host accessed writer secret");
  },
});
let calls = 0,
  formatted;
const adaptedRequire = name => {
  if (name.startsWith("./")) return require(path.join(config.assets, name));
  if (name === "node:child_process")
    return {
      spawnSync(binary, arguments_, options) {
        calls++;
        assert.equal(binary, process.execPath);
        assert.deepEqual(arguments_, [path.join(config.root, "gh-aw", "actions", "connector_runtime.cjs"), "invoke", "safe-output", "add-merge-request-note", "--stage"]);
        assert.deepEqual(Object.keys(options.env), ["GH_AW_CONNECTOR_PLAN"]);
        const { decodePlan } = require(path.join(config.assets, "connector_runtime.cjs"));
        const { formatConnectorArguments } = require(path.join(config.assets, "connector_content.cjs"));
        formatted = formatConnectorArguments(decodePlan(options.env.GH_AW_CONNECTOR_PLAN), "add-merge-request-note", args);
        assert.deepEqual(JSON.parse(options.input), formatted);
        return childProcess.spawnSync(binary, ["--require", guard, ...arguments_], options);
      },
    };
  return require(name);
};
const result = new Function("item", "require", "process", "temporaryIdMap", config.script)({ type: "gitlab_add_merge_request_note", ...args }, adaptedRequire, { env, execPath: process.execPath }, new Map());
assert.equal(calls, 1);
assert.equal(result.staged, true);
assert.deepEqual(result.request.arguments, formatted);
assert.equal(result.request.operation, "add-merge-request-note");
process.stdout.write("Generated GitLab Node host staged without credentials or network");
