// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const bootstrap = require("./js/log_parser_bootstrap.cjs");
assert.equal(typeof bootstrap.runLogParser, "function");
assert.equal(typeof bootstrap.readCopilotSessions, "function");
