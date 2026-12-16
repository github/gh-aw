// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { collectJobDurations } = require("../../actions/setup/js/workflow_job_durations.cjs");
const fixture = JSON.parse(require("fs").readFileSync(0, "utf8"));
collectJobDurations({
  ...fixture,
  runContext: { repo: {} },
  githubClient: {},
  warn: message => {
    throw new Error(message);
  },
}).then(result => process.stdout.write(JSON.stringify(result)));
