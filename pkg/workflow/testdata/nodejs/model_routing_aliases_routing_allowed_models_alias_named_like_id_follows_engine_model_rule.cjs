// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { resolveConfiguredModel } = require("./actions/setup/js/resolve_model_alias.cjs");
const aliasMap = JSON.parse(process.env.ALIASES),
  catalog = JSON.parse(process.env.CATALOG);
const status = {};
for (const name of JSON.parse(process.env.NAMES)) {
  try {
    status[name] = resolveConfiguredModel({ configuredModel: name, aliasMap, catalog }).status;
  } catch (err) {
    // An alias that the catalogue cannot resolve is still resolved as an alias.
    if (err.name !== "ModelAliasResolutionError") throw err;
    status[name] = "resolved";
  }
}
process.stdout.write(JSON.stringify(status));
