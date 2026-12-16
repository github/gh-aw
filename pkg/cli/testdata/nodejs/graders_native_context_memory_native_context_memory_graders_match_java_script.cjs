// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("node:fs");
const path = require("node:path");
const { runBuiltinGrader } = require(path.join(process.argv[1], "trace_graders.cjs"));
const cases = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(JSON.stringify(cases.map(({ session, grader }) => runBuiltinGrader(grader.id, session, grader))));
