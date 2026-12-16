// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));
const h = require("./actions/setup/js/work_queue_test_helpers.cjs");
process.stdout.write(h.ledgerText(h.submit([], [h.work("a")])));
