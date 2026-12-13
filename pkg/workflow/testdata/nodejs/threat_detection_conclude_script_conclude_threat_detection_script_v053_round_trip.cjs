// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

console.log(require(process.argv[1]).getEffectiveDetectionConclusion(process.argv[2], process.argv[3]));
