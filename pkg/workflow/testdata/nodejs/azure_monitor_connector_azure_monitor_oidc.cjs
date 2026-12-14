// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { once } = require("node:events");
const fs = require("node:fs");
const net = require("node:net");
const { join } = require("node:path");
const { executeConnector } = require(process.argv[1]);
const { env, key, workspace, response } = JSON.parse(fs.readFileSync(0, "utf8"));
(async () => {
  const dir = fs.mkdtempSync(join(require("node:os").tmpdir(), "monitor-"));
  env[key] = join(dir, "token.sock");
  let requests = 0,
    connections = 0;
  const server = net.createServer(s => {
    connections++;
    s.end("synthetic-access");
  });
  try {
    server.listen(env[key]);
    await once(server, "listening");
    const read = id =>
      executeConnector(
        env.GH_AW_CONNECTOR_PLAN,
        "mcp",
        "get-activity-count-federated",
        { "workspace-id": id },
        {
          env,
          fetchImpl: async (target, init) => {
            requests++;
            assert.equal(new URL(target).origin, "https://api.loganalytics.azure.com");
            assert.equal(new Headers(init.headers).get("authorization"), ["Bearer", "synthetic-access"].join(" "));
            return new Response(response);
          },
        }
      );
    await assert.rejects(read("aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"));
    assert.equal(connections, 0);
    const result = await read(workspace);
    assert.deepEqual({ ...result.data }, { "event-count": 42 });
    assert.equal(requests, 1);
    assert.equal(connections, 1);
  } finally {
    server.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
})();
