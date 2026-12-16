// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { validateValueAgainstSchema } = require("./js/schema-validation.cjs");
assert.equal(validateValueAgainstSchema(1, { type: "integer" }), null);
assert.notEqual(validateValueAgainstSchema("1", { type: "integer" }), null);
