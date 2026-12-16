// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const transport = require("./js/work_queue_git_transport.cjs");
const objects = require("./js/work_queue_git_objects.cjs");
assert.equal(typeof transport.createGitLedgerClient, "function");
assert.equal(typeof objects.createQueueGitObjectReader, "function");
