// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const encoded = require("node:fs").readFileSync(0, "utf8");
const expected = JSON.parse(Buffer.from(encoded, "base64").toString("utf8"));
const actual = require(process.argv[1]).decodePlan(encoded);
assert.deepEqual(JSON.parse(JSON.stringify(actual)), expected);
