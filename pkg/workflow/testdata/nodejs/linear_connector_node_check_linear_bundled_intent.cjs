// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { executeConnector } = require(process.argv[1]);
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const env = new Proxy(
  {},
  {
    get() {
      throw new Error("Staging must not read secrets");
    },
  }
);
executeConnector(input.plan, "safe-output", input.operation, input.arguments, {
  staged: true,
  env,
  fetchImpl: async () => {
    throw new Error("Staging must not contact Linear");
  },
})
  .then(result => process.stdout.write(JSON.stringify(result)))
  .catch(error => {
    process.stderr.write(error.message);
    process.exitCode = 1;
  });
