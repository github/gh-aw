// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

(async () => {
  const execute = await require(process.argv[1]).main();
  process.stdout.write(JSON.stringify(await execute({ memory: { work_id: "w1" } })));
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
