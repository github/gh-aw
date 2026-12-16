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
const { processRuntimeImport } = require(process.env.AW_TEST_RUNTIME);
(async () => {
  const content = fs.readFileSync(process.env.AW_TEST_WORKSPACE + "/" + process.env.AW_TEST_FILE, "utf8");
  const documentationLine = content.slice(0, content.indexOf("<connector-documentation")).split("\n").length;
  for (const range of [[], [documentationLine, documentationLine + 12]]) {
    const prompt = await processRuntimeImport(process.env.AW_TEST_FILE, false, process.env.AW_TEST_WORKSPACE, ...range);
    require("node:assert/strict").equal(prompt.trim(), "", "full and partial connector imports must not contribute instructions");
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
