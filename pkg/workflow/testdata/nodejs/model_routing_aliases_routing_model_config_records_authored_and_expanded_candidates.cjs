// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { parseCompiledModelConfig, projectModelConfig } = require("./actions/setup/js/routing_analytics.cjs");
const modelConfig = parseCompiledModelConfig(process.env.GH_AW_INFO_MODEL_CONFIG, "1000");
process.stdout.write(JSON.stringify({ modelConfig, projected: projectModelConfig(modelConfig) }));
