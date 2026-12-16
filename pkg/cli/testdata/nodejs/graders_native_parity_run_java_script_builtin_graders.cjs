// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { runBuiltinGrader } = require(path.join(root, "trace_graders.cjs"));
const input = JSON.parse(fs.readFileSync(0, "utf8"));
const output = input.fixtures.map(fixture => ({
  name: fixture.name,
  results: input.graders.map(grader => runBuiltinGrader(grader.id, fixture.session, grader)),
}));
process.stdout.write(JSON.stringify(output));
