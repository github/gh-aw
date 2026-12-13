// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
const steps = JSON.parse(process.argv[1]);
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const core = {
  info() {},
  warning() {},
  setFailed(message) {
    throw new Error(message);
  },
};
(async () => {
  for (const [index, step] of steps.entries()) {
    Object.assign(process.env, step.env);
    await new AsyncFunction("require", "core", "github", "context", "exec", "io", "getOctokit", step.script)(require, core, {}, {}, {}, {}, () => {});
    if (index === 0) fs.writeFileSync(process.env.GITHUB_WORKSPACE + "/b.go", "package a\n\nfunc B() {}\n");
  }
  process.stdout.write(fs.readFileSync(process.env.RUNNER_TEMP + "/gh-aw/structural-diff-input/snapshots.json", "utf8"));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
