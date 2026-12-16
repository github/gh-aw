// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

global.core = { info() {}, warning() {}, debug() {} };
global.fetch = () => {
  throw new Error("Network access is forbidden");
};
const fs = require("fs");
fs.writeFileSync = fs.mkdirSync = () => {
  throw new Error("Runtime writes are forbidden");
};
const { processRuntimeImports } = require(process.env.AW_TEST_RUNTIME);
const { renderMarkdownTemplate } = require(process.env.AW_TEST_RENDER);
processRuntimeImports(process.env.AW_TEST_PROMPT, process.env.AW_TEST_WORKSPACE)
  .then(content => process.stdout.write(renderMarkdownTemplate(content)))
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
