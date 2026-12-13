// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("fs");
const path = require("path");
const { writeUnifiedSession } = require(process.argv[1]);
const rootDir = process.argv[2];
const engine = process.argv[3];
const outFile = path.join(rootDir, "usage", "aw_session.jsonl");
const result = writeUnifiedSession({ rootDir, engine, outputPath: outFile });
if (!Array.isArray(result)) throw new Error("writeUnifiedSession failed: " + JSON.stringify(result));
process.stdout.write(fs.readFileSync(outFile, "utf8"));
