// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const { Readable, Writable } = require("node:stream");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { serve } = require(process.argv[1]);
const args = { "cloud-id": "11111111-2222-4333-8444-555555555555", "space-id": "123", "page-id": "456" };
const messages = [
  { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-03-26" } },
  { jsonrpc: "2.0", id: 2, method: "tools/list" },
  { jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "get-page", arguments: args } },
  { jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "get-page", arguments: { ...args, "page-id": "999" } } },
  { jsonrpc: "2.0", id: 5, method: "tools/call", params: { name: "create-runbook", arguments: args } },
];
let calls = 0,
  output = "";
const sink = new Writable({
  write(chunk, encoding, done) {
    output += chunk.toString();
    done();
  },
});
const fetchImpl = async (url, init) => {
  calls++;
  assert.equal(url, "https://api.atlassian.com/ex/confluence/" + args["cloud-id"] + "/wiki/api/v2/pages?body-format=storage&id=456&limit=1&space-id=123&status=current");
  assert.equal(init.method, "GET");
  assert.equal(init.headers.Authorization, "Bearer fixture-read-token");
  return new Response(input.response);
};
serve(input.encoded, Readable.from(messages.map(value => JSON.stringify(value) + "\n")), sink, { env: { GH_AW_CONNECTOR_SECRET_CONFLUENCE_READ_ACCESS_TOKEN: "fixture-read-token" }, fetchImpl })
  .then(() => {
    const packets = output
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    assert.equal(calls, 1);
    assert.deepEqual(
      packets[1].result.tools.map(tool => tool.name),
      ["get-page"]
    );
    const schema = packets[1].result.tools[0].inputSchema;
    assert.equal(schema.additionalProperties, false);
    assert.deepEqual(schema.required, ["cloud-id", "page-id", "space-id"]);
    const result = JSON.parse(packets[2].result.content[0].text);
    assert.equal(result.untrusted, true);
    assert.equal(result.data.page, "456");
    assert.deepEqual(Object.keys(result.data).sort(), ["content", "page", "representation", "space", "title", "version"]);
    assert.equal(packets[3].result.isError, true);
    assert.equal(packets[4].result.isError, true);
    process.stdout.write("confluence/get-page");
  })
  .catch(error => {
    console.error(error);
    process.exitCode = 1;
  });
