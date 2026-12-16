// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const path = require("node:path");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { decodePlan, executeConnector } = require(path.join(input.assets, "connector_runtime.cjs"));
const { formatConnectorArguments } = require(path.join(input.assets, "connector_content.cjs"));
process.env = {
  GH_AW_WORKFLOW_NAME: "Reviewed parity workflow",
  GITHUB_REPOSITORY: "owner/repository",
  GITHUB_RUN_ID: "123",
};
const requests = [];
const env = new Proxy(
  {},
  {
    get(_, name) {
      if (input.staged) throw new Error("Staging must not resolve writer credentials");
      return String(name).startsWith("GH_AW_CONNECTOR_SECRET_") ? "fixture-writer" : undefined;
    },
  }
);
(async () => {
  const formatted = formatConnectorArguments(decodePlan(input.plan), input.operation, input.args, {
    config: { body_footer: "Trusted policy", footer: true },
  });
  const result = await executeConnector(input.plan, "safe-output", input.operation, formatted, {
    staged: input.staged,
    env,
    fetchImpl: async (url, options) => {
      if (input.staged) throw new Error("Staging must not contact a provider");
      requests.push({ url: String(url), method: options.method, body: JSON.parse(options.body) });
      return new Response(input.response || null, { status: input.response ? 200 : 204 });
    },
  });
  process.stdout.write(JSON.stringify({ formatted, result, requests }));
})().catch(error => {
  console.error(error.stack);
  process.exitCode = 1;
});
