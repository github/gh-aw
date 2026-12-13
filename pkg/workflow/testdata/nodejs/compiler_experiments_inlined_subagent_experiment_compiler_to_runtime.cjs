// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
global.core = {
  info() {},
  warning() {},
  debug() {},
  setFailed(message) {
    throw new Error(message);
  },
};
const write = fs.writeFileSync;
const agents = [];
fs.writeFileSync = (file, content, ...args) => {
  if (String(file).endsWith(".agent.md")) agents.push(String(content));
  else write(file, content, ...args);
};
require(process.argv[1])
  .main()
  .then(() => {
    if (agents.length !== 1) throw new Error("Expected one agent file write");
    process.stdout.write(agents[0]);
  })
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
