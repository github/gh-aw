// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { mergeConfig, serializeConfig } = require("./actions/setup/js/codex_config.cjs");
const cfg = JSON.parse(require("fs").readFileSync(0, "utf8"));
let merged = mergeConfig(cfg.defaults, cfg.overrides);
if (cfg.disablePlugins) merged = mergeConfig(merged, { features: { plugins: false } });
process.stdout.write(serializeConfig(merged));
