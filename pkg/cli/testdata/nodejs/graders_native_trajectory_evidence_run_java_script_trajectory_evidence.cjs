// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("node:fs");
const path = require("node:path");
const root = process.argv[1];
const { createSessionLookups } = require(path.join(root, "grader_session.cjs"));
const { TRAJECTORY_GRADERS } = require(path.join(root, "trajectory_graders.cjs"));
const input = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(
  JSON.stringify(
    input.cases.map(c => {
      const lookups = createSessionLookups(c.session);
      return input.ids.map(id => TRAJECTORY_GRADERS[id](lookups.trace, c.config ?? undefined));
    })
  )
);
