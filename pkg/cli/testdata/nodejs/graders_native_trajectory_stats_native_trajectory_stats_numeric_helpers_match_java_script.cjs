// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
process.stdout.write(
  JSON.stringify({
    fixed: input.values.map(value => value.toFixed(4)),
    log: input.ratios.map(value => [Math.log(value), Math.log2(value)]),
    strings: input.strings.map(value => String(Number(value))),
    arrays: input.arrays.map(value => String(Number(value))),
    numbers: input.values.concat(input.ratios.slice(0, 50)).map(value => String(value)),
  })
);
