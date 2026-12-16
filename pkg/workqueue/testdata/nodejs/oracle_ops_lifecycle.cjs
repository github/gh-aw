// Differential oracle ops of the worker lifecycle: activation snapshot, finish,
// routed continuations, runtime resolution and the MCP tools.
"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

module.exports = ({ load }) => {
  const { newState, replayTransactionLog } = load("work_queue_replay.cjs");
  const replay = ledger => (ledger ? replayTransactionLog(ledger) : newState());
  const policyOf = text => (text === undefined ? null : load("work_queue_policy.cjs").readWorkQueuePolicyEnv({ GH_AW_WORK_QUEUE_POLICY: text }));
  const errorKey = error => (typeof error?.code === "string" ? error.code : `${error?.name ?? "Error"}: ${error?.message ?? String(error)}`);
  const scratch = () => fs.mkdtempSync(path.join(os.tmpdir(), "wq-lifecycle-"));
  const readOrNull = file => (fs.existsSync(file) ? fs.readFileSync(file, "utf8") : null);
  const ENV_KEYS = ["GH_AW_WORK_QUEUE_ROLE", "GH_AW_WORK_QUEUE_ALLOW_SUBMIT", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT"];
  /** Run fn with exactly env for the keys this op file reads. */
  function withEnv(env, fn) {
    const saved = Object.fromEntries(ENV_KEYS.map(key => [key, process.env[key]]));
    for (const key of ENV_KEYS) delete process.env[key];
    Object.assign(process.env, env ?? {});
    try {
      return fn();
    } finally {
      for (const key of ENV_KEYS) {
        if (saved[key] === undefined) delete process.env[key];
        else process.env[key] = saved[key];
      }
    }
  }
  const routes = () => load("request_continuation_routes.cjs");
  const continuation = () => load("work_queue_continuation.cjs");
  const finish = () => load("finish_work_queue_claim.cjs");

  return {
    parseSnapshotEnvelope: input => load("work_queue_mcp_server.cjs").parseSnapshotEnvelope(input.text),
    assignmentForDispatch: input => load("work_queue_scheduler.cjs").assignmentForDispatch(replay(input.ledger), input.dispatch_id),
    releaseOperations: input => load("work_queue_binding.cjs").releaseOperations(replay(input.ledger), input.dispatch_id, input.reason, policyOf(input.policy)),
    finishOperations(input) {
      const continuations = input.continuation === undefined ? undefined : { config: input.continuation.config, entry: input.continuation.entry };
      return finish().finishOperations(
        replay(input.ledger),
        input.dispatch_id,
        new Map(Object.entries(input.intents ?? {})),
        new Map(Object.entries(input.effects ?? {})),
        policyOf(input.policy),
        continuations,
        new Map(Object.entries(input.notes ?? {}))
      );
    },
    failureNote: input => finish().failureNote(input.messages) ?? null,
    resolveWorkQueueRuntime: input => withEnv(input.env, () => load("aw_context.cjs").resolveWorkQueueRuntime(input.payload, { role: input.role, requireAssignment: input.require_assignment })),
    "continuation.availableDepth": input => routes().availableDepth(input.compiled_max_depth, input.inbound_remaining),
    "continuation.collectRoutedRequest": input => routes().collectRoutedRequest(input.items, input.assignment === undefined ? undefined : { assignment: input.assignment }),
    "continuation.messageDigest": input => routes().messageDigest(input.message),
    "continuation.parseEvidence": input => routes().parseContinuationEvidence(input.value),
    "continuation.readBoundAgentOutput"(input) {
      const file = path.join(scratch(), "agent_output.json");
      if (input.content !== undefined) fs.writeFileSync(file, input.content);
      return routes().readBoundAgentOutput({ path: file, evidence: input.evidence, context: { runId: Number(input.run_id), runAttempt: input.run_attempt } });
    },
    "continuation.sanitizeMessage": input => routes().sanitizeContinuationMessage(input.message),
    "continuation.assertBudget": input => continuation().assertContinuationBudget(input.payload, input.continuation) ?? null,
    "continuation.parseReceipt": input => continuation().parseContinuationReceipt(input.raw) ?? null,
    "continuation.readConfig": input => continuation().readContinuationConfig(input.env),
    mcpCall(input) {
      const directory = scratch();
      const snapshotPath = path.join(directory, "snapshot.json");
      const intentPath = path.join(directory, "intents.jsonl");
      const finishPath = path.join(directory, "finish.jsonl");
      fs.writeFileSync(snapshotPath, input.snapshot);
      if (input.finish !== undefined) fs.writeFileSync(finishPath, input.finish);
      return withEnv(input.env, () => {
        const server = load("work_queue_mcp_server.cjs");
        let snapshot;
        try {
          snapshot = server.loadWorkQueueSnapshot(snapshotPath);
        } catch (error) {
          return { load_error: errorKey(error) };
        }
        let next = 0;
        const tools = server.createWorkQueueTools(snapshot, { intentPath, finishIntentPath: finishPath, createIntentId: () => input.ids[next++] });
        const output = { tools: tools.map(tool => tool.name) };
        const tool = tools.find(candidate => candidate.name === input.tool);
        if (tool) {
          try {
            output.result = JSON.parse(tool.handler(input.args).content[0].text);
          } catch (error) {
            output.error = errorKey(error);
          }
        }
        output.intents = readOrNull(intentPath);
        output.finish = readOrNull(finishPath);
        return output;
      });
    },
  };
};
