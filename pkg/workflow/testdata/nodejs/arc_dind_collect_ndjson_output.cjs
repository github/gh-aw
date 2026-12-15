const path = require("node:path");

const [collector, runnerPrivate] = process.argv.slice(2);
const constants = require(path.join(path.dirname(collector), "constants.cjs"));
constants.TMP_GH_AW_PATH = runnerPrivate;

global.core = {
  info() {},
  debug() {},
  warning() {},
  error() {},
  exportVariable() {},
  setFailed(message) {
    throw new Error(message);
  },
  setOutput(name, value) {
    if (name === "has_patch") process.stdout.write(value);
  },
};

require(collector)
  .main()
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
