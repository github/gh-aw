// Ported from an inline `node -e` script: keeps its argv layout and working-directory module resolution.
process.argv.splice(1, 1);
require = require("node:module").createRequire(require("node:path").join(process.cwd(), "inline.cjs"));

const { appendCommit, buildCommit, checkpointCommit, newRequest, newState, replayTransactionLog } = require("./actions/setup/js/work_queue_replay.cjs");
const { assignmentForDispatch, planDispatch } = require("./actions/setup/js/work_queue_scheduler.cjs");
const { nodeId } = require("./actions/setup/js/work_queue_graph.cjs");
const { canonical, parseStrictJSON } = require("./actions/setup/js/work_queue_codec.cjs");
const input = parseStrictJSON(require("node:fs").readFileSync(0, "utf8"));
const state = input.log ? replayTransactionLog(input.log) : newState();
let output;
if (input.op === "node_id") output = { work_id: nodeId(input.graph_id, input.node_key) };
else if (input.op === "assignment") output = assignmentForDispatch(state, input.dispatch_id);
else if (input.op === "checkpoint") {
  const commit = checkpointCommit(state, input.actor, input.at);
  output = { log: canonical(commit) + "\n", commit };
} else {
  const request = newRequest(input.kind, input.actor, input.parameters);
  const decision = input.plan ? planDispatch(state, input.parameters, request.id) : null;
  const commit = buildCommit(state, input.actor, request, decision ? decision.operations : input.operations, input.at);
  appendCommit(state, commit);
  output = { log: (input.log || "") + canonical(commit) + "\n", commit, dispatches: decision ? decision.dispatches : [] };
}
process.stdout.write(canonical(output));
