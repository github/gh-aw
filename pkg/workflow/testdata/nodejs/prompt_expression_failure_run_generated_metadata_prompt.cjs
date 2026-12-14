// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs"),
  path = require("path");
const dir = process.argv[2];
fs.mkdirSync(path.join(dir, "gh-aw", "prompts"), { recursive: true });
fs.cpSync(path.join(process.argv[3], "..", "md"), path.join(dir, "gh-aw", "prompts"), { recursive: true });
const core = {
  info() {},
  debug() {},
  warning() {},
  setFailed(message) {
    throw new Error(message);
  },
};
const context = { payload: {}, repo: { owner: "github", repo: "gh-aw" } };
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
(async () => {
  for (const step of JSON.parse(process.argv[1])) {
    if (!step.With.Script) continue;
    process.env = { ...process.env, RUNNER_TEMP: dir, GITHUB_WORKSPACE: dir, ...step.Env };
    await new AsyncFunction("require", "core", "context", step.With.Script)(require, core, context);
  }
  const result = {};
  for (const file of ["prompt.txt", "user.txt"]) result[file] = fs.readFileSync(path.join(dir, "gh-aw", "aw-prompts", file), "utf8");
  process.stdout.write(JSON.stringify(result));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
