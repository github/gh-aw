// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));
const fs = require("node:fs");
const path = require("node:path");
const wrapper = name =>
  name === "node:fs"
    ? {
        ...fs,
        readFileSync: (file, ...args) => fs.readFileSync(["/tmp/gh-aw/agent-stdio.log", "/tmp/gh-aw/agent-session.jsonl"].includes(file) ? path.join(process.env.SMOKE_ROOT, path.basename(file)) : file, ...args),
      }
    : require(name);
const github = { rest: { pulls: { get: async ({ pull_number }) => ({ data: { merged_at: "2026-10-01", title: "PR " + pull_number } }) } } };
const summary = {
  addHeading() {
    return this;
  },
  addRaw() {
    return this;
  },
  async write() {},
};
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
new AsyncFunction("require", "github", "context", "core", fs.readFileSync(process.argv[1], "utf8"))(wrapper, github, { repo: { owner: "test", repo: "test" } }, { summary }).catch(error => {
  console.error(error.message);
  process.exitCode = 1;
});
