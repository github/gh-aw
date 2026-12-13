// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const runtime = require(process.argv[1]);
try {
  runtime.decodePlan(require("node:fs").readFileSync(0, "utf8"));
  process.exitCode = 1;
} catch {
  process.stdout.write("rejected");
}
