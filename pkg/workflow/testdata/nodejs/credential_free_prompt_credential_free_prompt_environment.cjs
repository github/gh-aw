// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));
globalThis.require = require;

process.env.NODE_OPTIONS = "--require=/nonexistent-injected-startup.cjs";
process.env.NODE_PATH = "/nonexistent-injected-modules";
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
new AsyncFunction("core", "context", process.env.GH_AW_TEST_SCRIPT)({ marker: "core" }, { marker: "context" }).catch(error => {
  console.error(error);
  process.exitCode = 1;
});
