// Differential oracle ops of the control plane: staged intents, receipts,
// producer backoff, dependency predicates, garbage collection and launch
// provenance.
"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

module.exports = ({ load }) => {
  const intents = load("work_queue_intents.cjs");
  const { controlResult } = load("work_queue_control_receipts.cjs");
  const { backoffLevel, cronFiresWithin, parseBackoffConfig } = load("work_queue_backoff.cjs");
  const { allowedScope, dependencyKey, predicate } = load("work_queue_dependency_resolver.cjs");
  const { credentialBindings } = load("work_queue_control_adapter.cjs");
  const { allowedWorkerWorkflows } = load("work_queue_dispatch.cjs");
  const { parseDispatcherConfig } = load("workqueue.cjs");
  const { garbageWork } = load("work_queue_scheduler.cjs");
  const { replayTransactions } = load("work_queue_replay.cjs");
  const { verifyLaunchedRun } = load("work_queue_native.cjs");
  const { validatePolicyEnv } = load("work_queue_policy.cjs");

  /** Run fn on a temporary staged file holding content (absent when content is null). */
  const withFile = (content, fn) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-control-oracle-"));
    try {
      const file = path.join(dir, "work-queue.jsonl");
      if (typeof content === "string") fs.writeFileSync(file, content);
      return fn(file);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  };

  return {
    normalizeSubmitParameters: input => intents.normalizeSubmitParameters(input.parameters, validatePolicyEnv(input.policy)),
    normalizeDispatchParameters: input => intents.normalizeDispatchParameters(input.parameters),
    readIntents: input => withFile(input.content, file => intents.readStagedIntentBatch(file)),
    readFinishIntents: input => withFile(input.content, file => [...intents.readFinishIntents(file)]),
    stagePlanIntents: input =>
      withFile(input.existing, file => {
        const staged = intents.stagePlanIntents(file, input.plan);
        return { intents: staged, file: fs.readFileSync(file, "utf8") };
      }),
    controlResult: input => controlResult(input.receipts, input.remaining),
    backoffLevel: input => backoffLevel(input.pending, input.config),
    parseBackoffConfig: input => parseBackoffConfig(input.raw),
    cronFiresWithin: input => cronFiresWithin(input.cron, input.after, input.until),
    dependencyPredicate: input => predicate(input.resource, input.data),
    dependencyKey: input => dependencyKey(input.resource),
    dependencyScope: input => allowedScope(input.resource, input.scopes),
    credentialBindings: input => [...credentialBindings(input.raw).values()].sort((a, b) => (a.repository < b.repository ? -1 : a.repository > b.repository ? 1 : 0)),
    allowedWorkerWorkflows: input => [...allowedWorkerWorkflows(input.config)].sort(),
    parseDispatcherConfig: input => parseDispatcherConfig(input.raw),
    garbageWork: input => garbageWork(replayTransactions(input.transactions), input.pool, input.now, input.candidates ? new Set(input.candidates) : undefined),
    verifyLaunchedRun: input => verifyLaunchedRun(input.run, input.expected),
  };
};
