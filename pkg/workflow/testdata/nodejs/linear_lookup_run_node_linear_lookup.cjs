// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const runtime = require(process.argv[1]);
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const outcome = { error: "", calls: [], secrets: [] };
const env = new Proxy(
  {},
  {
    get(_, key) {
      if (key === "GH_AW_CONNECTOR_BINDING_RUN") return undefined;
      if (!key.startsWith("GH_AW_CONNECTOR_SECRET_")) throw new Error("unexpected environment access");
      outcome.secrets.push(key.slice("GH_AW_CONNECTOR_SECRET_".length));
      return "fixture-key";
    },
  }
);
runtime
  .executeConnector(input.plan, input.capability, input.operation, input.args, {
    env,
    fetchImpl: async (url, init) => {
      if (url !== "https://api.linear.app/graphql" || init.headers.Authorization !== "fixture-key" || init.redirect !== "manual") throw new Error("endpoint or credential changed");
      const index = outcome.calls.length;
      outcome.calls.push(JSON.parse(init.body));
      if (input.status === -1) throw new Error("uncertain transport failure");
      if (index >= input.responses.length) throw new Error("undeclared request or retry");
      const data = input.responses[index];
      return new Response(typeof data === "string" ? data : JSON.stringify(data), { status: input.status, headers: { "content-type": "application/json" } });
    },
  })
  .then(result => {
    outcome.data = result.data;
  })
  .catch(error => {
    outcome.error = error.message;
  })
  .then(() => process.stdout.write(JSON.stringify(outcome)));
