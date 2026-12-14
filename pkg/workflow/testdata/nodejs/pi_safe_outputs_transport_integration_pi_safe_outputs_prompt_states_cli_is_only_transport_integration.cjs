// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const fs = require("node:fs");
const { parseConfig, renderPrompt } = require("./actions/setup/js/create_prompt.cjs");
const env = JSON.parse(fs.readFileSync(0, "utf8"));
process.stdout.write(renderPrompt(parseConfig(env.GH_AW_PROMPT_CONFIG), env, "./actions/setup/md"));
