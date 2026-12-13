// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { main } = require("../../actions/setup/js/parse_threat_detection_results.cjs");
const assert = require("node:assert/strict");
require("node:fs").readFileSync = () => {
  throw new Error("unexpected payload read");
};
const outputs = {};
global.core = {
  info() {},
  exportVariable() {},
  error(message) {
    throw new Error(message);
  },
  setFailed(message) {
    throw new Error(message);
  },
  setOutput(name, value) {
    outputs[name] = value;
  },
};
main()
  .then(() => {
    assert.equal(outputs.conclusion, "skipped");
    assert.equal(outputs.success, "true");
    assert.equal(outputs.reason, "");
  })
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
