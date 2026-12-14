// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const path = require("node:path");
for (const name of ["trace_graders.cjs", "custom_graders_runtime.cjs", "custom_grader_worker.cjs"]) {
  require(path.join(process.argv[1], name));
}
