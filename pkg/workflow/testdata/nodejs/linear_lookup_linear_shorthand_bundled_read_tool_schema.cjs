// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { Readable, Writable } = require("node:stream");
const runtime = require(process.argv[1]);
const plan = require("node:fs").readFileSync(0, "utf8");
const request = JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/list" }) + "\n";
let response = "";
const output = new Writable({
  write(chunk, _, callback) {
    response += chunk;
    callback();
  },
});
const blocked = () => {
  throw new Error("tool discovery must not resolve secrets or contact provider");
};
runtime
  .serve(plan, Readable.from([request]), output, {
    env: new Proxy({}, { get: blocked }),
    fetchImpl: blocked,
  })
  .then(() => process.stdout.write(response))
  .catch(error => {
    process.stderr.write(error.message);
    process.exitCode = 1;
  });
