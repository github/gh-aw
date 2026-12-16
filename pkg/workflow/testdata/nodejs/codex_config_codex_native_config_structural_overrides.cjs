// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { buildConfig, serializeConfig } = require("./actions/setup/js/codex_config.cjs");
process.stdout.write(serializeConfig(buildConfig({ github: { headers: { Authorization: 'Bearer "quoted"\\token' } } }, "http://gateway:80")));
