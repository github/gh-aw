// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { Readable, Writable } = require("node:stream");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
let output = "";
const sink = new Writable({
  write(chunk, encoding, next) {
    output += chunk.toString();
    next();
  },
});
require(process.argv[1])
  .serve(input.plan, Readable.from([JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/list" }) + "\n"]), sink, {
    env: new Proxy(
      {},
      {
        get() {
          throw Error("advertisement read a credential");
        },
      }
    ),
    fetchImpl() {
      throw Error("advertisement made a provider request");
    },
  })
  .then(() => {
    const result = JSON.parse(output.trim()).result;
    assert.deepEqual(result.tools.map(tool => tool.name).sort(), input.names.slice().sort());
  })
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
