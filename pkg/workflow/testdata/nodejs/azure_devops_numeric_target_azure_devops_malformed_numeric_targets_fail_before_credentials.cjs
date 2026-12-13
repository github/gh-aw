// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { executeConnector } = require(process.argv[1]);
const fixture = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
(async () => {
  for (const staged of [false, true]) {
    const noSecrets = new Proxy(
      {},
      {
        get() {
          throw Error("invalid target resolved credentials");
        },
      }
    );
    await assert.rejects(
      executeConnector(fixture.plan, "safe-output", "link-work-items", fixture.args, {
        staged,
        env: noSecrets,
        fetchImpl: async () => {
          throw Error("invalid target reached provider");
        },
      }),
      /argument.*(pattern|bound)/i
    );
  }
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
