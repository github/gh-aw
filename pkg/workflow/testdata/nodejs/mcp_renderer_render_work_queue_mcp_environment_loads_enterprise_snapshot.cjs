// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const assert = require("node:assert/strict");
const fs = require("node:fs");
const helpers = require("../../actions/setup/js/work_queue_test_helpers.cjs");
const { loadWorkQueueSnapshot, createWorkQueueTools } = require("../../actions/setup/js/work_queue_mcp_server.cjs");
const resource = { kind: "issue", host: "contoso.example", repository: "owner/repo", repository_id: "1", resource_id: "2", number: "3" };
const work = helpers.work("enterprise", { subject: resource, depends_on: [{ kind: "issue", resource, condition: "closed" }] });
const link = [{ kind: "TrackerLink", work_id: work.work_id, tracker: resource }];
const log = helpers.commit(helpers.submit([], [work]), helpers.projector, "tracker_link", { operations: link }, link);
fs.writeFileSync(process.argv[1], JSON.stringify({ version: 6, sha: "activation-head", origin: helpers.dispatcher, role: "observer", worker: null, transactionLog: helpers.ledgerText(log) }));
const snapshot = loadWorkQueueSnapshot(process.argv[1]);
const actual = snapshot.projection.works.get(work.work_id);
assert.deepEqual({ ...actual.subject }, resource);
assert.deepEqual({ ...actual.depends_on[0].resource }, resource);
assert.deepEqual({ ...actual.tracker }, resource);
assert.deepEqual(
  createWorkQueueTools(snapshot).map(tool => tool.name),
  ["work_queue_read"]
);
process.env.GITHUB_SERVER_URL = "https://another.example";
assert.throws(() => loadWorkQueueSnapshot(process.argv[1]), /resource_unauthorized/);
