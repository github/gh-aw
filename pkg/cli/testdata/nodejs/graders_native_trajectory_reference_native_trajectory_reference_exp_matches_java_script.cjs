// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));
const xs = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const b = new DataView(new ArrayBuffer(8));
process.stdout.write(
  JSON.stringify({
    v8: process.versions.v8,
    bits: xs.map(x => {
      b.setFloat64(0, Math.exp(x));
      return b.getBigUint64(0).toString();
    }),
  })
);
