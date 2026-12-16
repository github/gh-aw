// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
const { spawnSync } = require("child_process");
const core = {
  info() {},
  debug() {},
  warning() {},
  setFailed(message) {
    throw new Error(message);
  },
};
const context = { payload: {}, repo: { owner: "owner", repo: "repo" } };
const scripts = JSON.parse(process.argv[1]);
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const payload = "__GH_AW_EXPERIMENTS_STYLE__ __GH_AW_DEFERRED_RELEASE__";
process.env.GH_AW_PROMPT = process.argv[2];
process.env.GITHUB_WORKSPACE = process.argv[3];
process.env.GH_AW_EXPR_CONTEXT = payload;
process.env.GH_AW_EXPERIMENTS_STYLE = "concise";
process.env.GH_AW_NEEDS_RELEASE_OUTPUTS_ID = "__GH_AW_DEFERRED_RELEASE__";
async function run(script) {
  await new AsyncFunction("require", "core", "github", "context", "exec", "io", "getOctokit", script)(require, core, { rest: {}, hook: { before() {} } }, context, {}, {}, () => {});
}
function validate(deferred) {
  const result = spawnSync("bash", [process.argv[4]], {
    env: { ...process.env, GH_AW_DEFERRED_PLACEHOLDERS: deferred },
    encoding: "utf8",
  });
  if (result.status !== 0) throw new Error(result.stdout + result.stderr);
}
(async () => {
  await run(scripts[0]);
  await run(scripts[1]);
  validate("__GH_AW_DEFERRED_RELEASE__");
  process.env.GH_AW_DEFERRED_RELEASE = "123 __GH_AW_EXPERIMENTS_STYLE__";
  await run(scripts[2]);
  validate("");
  process.stdout.write(fs.readFileSync(process.env.GH_AW_PROMPT, "utf8"));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
