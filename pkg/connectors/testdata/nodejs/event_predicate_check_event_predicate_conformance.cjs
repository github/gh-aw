// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const runtime = require(process.argv[1]);
const cases = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
for (const test of cases) {
  assert.equal(runtime.validEventPredicate(test.rule), true, test.name);
  assert.deepEqual(runtime.evaluateEventPredicate(test.rule, test.payload), { matched: test.matched, known: test.known }, test.name);
}
