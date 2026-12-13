// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
process.stdout.write(
  JSON.stringify(
    input.patterns.map(p => {
      let re;
      try {
        re = new RegExp(p, "i");
      } catch {
        return null;
      }
      return input.texts.map(t => re.test(t));
    })
  )
);
