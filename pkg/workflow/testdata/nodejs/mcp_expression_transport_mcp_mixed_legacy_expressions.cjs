// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
const { resolveMCPConfigExpressions } = require("../../actions/setup/js/start_mcp_gateway.cjs");
process.stdout.write(JSON.stringify(resolveMCPConfigExpressions(JSON.parse(fs.readFileSync(0, "utf8")))));
