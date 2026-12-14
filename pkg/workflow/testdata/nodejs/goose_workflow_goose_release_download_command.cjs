// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));
const fs = require("fs");
const calls = [];
require("child_process").spawnSync = (command, args) => {
  calls.push({ command, args });
  if (command !== "curl") throw new Error("unexpected extraction or binary execution");
  const status = Number(process.env.TEST_CURL_STATUS);
  if (status === 0) fs.writeFileSync(args[args.indexOf("--output") + 1], "corrupt redirected archive");
  return { status };
};
process.on("exit", () => fs.writeFileSync(process.env.TEST_TRACE, JSON.stringify(calls)));
process.argv = ["node", process.argv[1], "goose"];
require(process.argv[1]);
