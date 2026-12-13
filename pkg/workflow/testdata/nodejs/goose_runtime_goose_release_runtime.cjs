// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));
const fs = require("fs");
const { parseGooseLog } = require("./parse_goose_log.cjs");
process.stdout.write(JSON.stringify(parseGooseLog(fs.readFileSync(0, "utf8")).logEntries));
