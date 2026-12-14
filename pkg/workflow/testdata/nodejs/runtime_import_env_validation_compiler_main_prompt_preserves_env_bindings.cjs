// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { renderPrompt } = require(process.argv[1] + "/create_prompt.cjs");
const config = JSON.parse(process.argv[2]);
const env = { GITHUB_WORKSPACE: process.argv[3] };
for (const binding of Object.values(config.author_expressions)) env[binding] = "author-value";
config.items = config.items.filter(item => item.author_file);
process.stdout.write(renderPrompt(config, env, process.argv[3]));
