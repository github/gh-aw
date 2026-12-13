// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const input = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
const { executeConnector } = require(process.argv[1]);
let secrets = 0,
  calls = 0;
const env = new Proxy(
  {},
  {
    get() {
      secrets++;
      throw new Error("must not resolve");
    },
  }
);
const fetchImpl = async () => {
  calls++;
  throw new Error("must not send");
};
(async () => {
  for (const [operation, args] of [
    ["add-review-comment", { "cloud-id": "11111111-2222-4333-8444-555555555555", "page-id": "456" }],
    ["create-runbook", { "cloud-id": "11111111-2222-4333-8444-555555555555", "parent-id": "456", "space-id": "123" }],
  ]) {
    for (const [key, value] of [
      ...Object.keys(args).map(key => [key, key === "cloud-id" ? "22222222-2222-4222-8222-222222222222" : "999"]),
      ...Object.keys(args).map(key => [key, "../unapproved"]),
      ["body", "<script>not supported</script>"],
      ["title", "not supported"],
      ["version", 2],
    ])
      await assert.rejects(executeConnector(input.encoded, "safe-output", operation, { ...args, [key]: value }, { env, fetchImpl }));
  }
  assert.equal(secrets, 0);
  assert.equal(calls, 0);
  process.stdout.write("denied");
})().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
