// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { executeConnector } = require(process.argv[1]);
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const env = new Proxy({}, { get: () => "fixture-read-only" });
(async () => {
  for (const test of input.cases) {
    let calls = 0,
      success = false;
    try {
      await executeConnector(input.plan, "mcp", input.name, test.args, {
        allowedOrigins: ["https://api.linear.app", "https://approved.atlassian.net"],
        env,
        fetchImpl: async (url, init) => {
          calls++;
          if (!["GET", "POST"].includes(init.method)) throw new Error("Unexpected mutation");
          return new Response(JSON.stringify(test.response), { status: 200 });
        },
      });
      success = true;
    } catch (error) {
      if (test.success) throw error;
    }
    if (success !== test.success || calls !== test.calls) throw new Error("Reader boundary case failed");
  }
  process.stdout.write("ok");
})().catch(error => {
  process.stderr.write(error.message);
  process.exitCode = 1;
});
