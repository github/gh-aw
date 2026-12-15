// @ts-check
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

const { createWorkQueueLogger, queueControlErrorCode } = require("./work_queue_logging.cjs");
const log = createWorkQueueLogger("dispatch");
const { closed, parseStrictJSON, queueError } = require("./work_queue_codec.cjs");
const { fields: wireFields } = require("./wire_shapes.cjs");
const { poolEnv, readWorkQueuePolicyEnv } = require("./work_queue_policy.cjs");
const { loadQueue, publishRequest } = require("./work_queue_binding.cjs");
const { normalizeSubmitParameters } = require("./work_queue_intents.cjs");
const { dispatchQueueIntent, submitIntent } = require("./work_queue_dispatch.cjs");
const { createCompilerDependencyResolver } = require("./work_queue_control_adapter.cjs");
const { controlResult } = require("./work_queue_control_receipts.cjs");
const { OPERATIONS_PER_COMMIT } = require("./work_queue_limits.cjs");
const { garbageWork } = require("./work_queue_scheduler.cjs");

/**
 * @typedef {import("./work_queue_policy.cjs").PolicyEnv} PolicyEnv
 * @typedef {import("./work_queue_control_receipts.cjs").ControlReceipt} ControlReceipt
 * @typedef {import("./work_queue_control_receipts.cjs").ControlResult} ControlResult
 * @typedef {{githubClient: any, context: {repo: {owner: string, repo: string}, runId?: unknown, runAttempt?: unknown, payload?: any, ref?: string}, core?: any, branch?: string, policy?: PolicyEnv | null}} QueueTarget
 * @typedef {"available" | "claimed" | "completed" | "cancelled"} TaskState
 * @typedef {{work_id: string, graph_id: string, node_key: string, pool: string, priority: number, worker_profile: string, payload: Record<string, unknown>, depends_on: Array<Record<string, unknown>>, state: TaskState, attempts: number, cancellation_reason?: string}} Task
 * @typedef {{payload: Record<string, unknown>, pool?: string, worker_profile?: string, priority?: number, graph_id?: string, node_key?: string, depends_on?: Array<Record<string, unknown>>}} NewTask
 * @typedef {{sha: string | null, tasks: Task[]}} QueueSnapshot
 * @typedef {{pool: string, parallel: number, retry: number, frequency: string}} DispatcherConfig
 */

/** Claims per tick; leaves observationRefreshBudget its full 128 inside the 256-operation commit bound. */
const MAX_TICK_CLAIMS = 128;
const DISPATCHER_FIELDS = wireFields("workflow.WorkQueueDispatcher");
/** Ordered states of one pool dispatcher tick. */
const TICK_STATES = Object.freeze(["gc", "dispatch"]);

/** @param {QueueTarget} target @returns {PolicyEnv} */
function requirePolicy(target) {
  const policy = target.policy ?? readWorkQueuePolicyEnv();
  if (!policy) throw queueError("policy_missing", "work queue tasks require the compiled policy environment");
  return policy;
}

/** @param {QueueTarget} target */
function branchOption(target) {
  return target.branch === undefined ? {} : { branch: target.branch };
}

/** Compiler-scoped resolver for Issue and pull-request dependencies; scopes copied to the mutable shape ControlOptions declares. @param {QueueTarget} target */
function dependencyResolver(target) {
  const resolver = createCompilerDependencyResolver({ githubClient: target.githubClient, context: target.context });
  return { ...resolver, scopes: [...resolver.scopes] };
}

/**
 * Parse the compiled GH_AW_WORK_QUEUE_DISPATCHER value of a generated wq-<pool>.yml dispatcher workflow.
 * @param {string | undefined} raw
 * @returns {DispatcherConfig}
 */
function parseDispatcherConfig(raw) {
  const invalid = /** @param {string} message */ message => queueError("dispatcher_invalid", message);
  if (typeof raw !== "string" || !raw) throw invalid("GH_AW_WORK_QUEUE_DISPATCHER is missing; recompile the workflows");
  /** @type {unknown} */
  let value;
  try {
    value = parseStrictJSON(raw);
  } catch {
    throw invalid("GH_AW_WORK_QUEUE_DISPATCHER must be a JSON object");
  }
  closed(value, ...DISPATCHER_FIELDS, "dispatcher config", "dispatcher_invalid");
  /** @type {Record<string, unknown>} */
  const fields = Object(value);
  const { pool, parallel, retry, frequency } = fields;
  if (typeof pool !== "string" || !pool || Buffer.byteLength(pool, "utf8") > 256) throw invalid("pool must be a nonempty string of at most 256 bytes");
  if (typeof parallel !== "number" || !Number.isSafeInteger(parallel) || parallel < 1 || parallel > 4096) throw invalid("parallel must be an integer in 1..4096");
  if (typeof retry !== "number" || !Number.isSafeInteger(retry) || retry < 1 || retry > 16) throw invalid("retry must be an integer in 1..16");
  if (typeof frequency !== "string" || !/^[A-Za-z0-9:+*/, -]{1,128}$/.test(frequency)) throw invalid("frequency must be a schedule expression of at most 128 letters, digits, spaces, and : + - * / ,");
  return { pool, parallel, retry, frequency };
}

/**
 * Read the queue's Work, optionally filtered by pool and state. Read-only.
 * @param {QueueTarget} target
 * @param {{pool?: string, state?: TaskState}} [filter]
 * @returns {Promise<QueueSnapshot>}
 */
async function readTasks(target, filter = {}) {
  const { sha, state } = await loadQueue({ githubClient: target.githubClient, context: target.context, role: "observer", core: target.core, ...branchOption(target) });
  /** @type {Task[]} */
  const tasks = [];
  for (const work of state.works.values()) {
    if (filter.pool !== undefined && work.pool !== filter.pool) continue;
    if (filter.state !== undefined && work.state !== filter.state) continue;
    tasks.push({
      work_id: work.work_id,
      graph_id: work.graph_id,
      node_key: work.node_key,
      pool: work.pool,
      priority: work.priority,
      worker_profile: work.worker_profile,
      payload: work.payload,
      depends_on: work.depends_on,
      state: work.state,
      attempts: work.attempts,
      ...(work.cancellation_reason === undefined ? {} : { cancellation_reason: work.cancellation_reason }),
    });
  }
  return { sha, tasks };
}

/**
 * Submit Work as a producer. Existing Work IDs are no-ops; the pool's pending_limit applies.
 * @param {QueueTarget} target
 * @param {NewTask[]} tasks
 * @returns {Promise<{work_ids: string[], request_id: string, commit_id?: string}>}
 */
async function addTasks(target, tasks) {
  const policy = requirePolicy(target);
  const workIds = normalizeSubmitParameters({ nodes: tasks }, policy).map(work => work.work_id);
  const receipt = await submitIntent({ ...target, policy, dependencyResolver: dependencyResolver(target) }, { role: "producer", assignment: null }, { parameters: { nodes: tasks } });
  return { work_ids: workIds, request_id: receipt.request_id, ...(receipt.commit_id ? { commit_id: receipt.commit_id } : {}) };
}

/**
 * Cancel available Work as an operator. Claimed Work is never released here.
 * `removed` lists only Work this request cancelled; a request recovered after a
 * checkpoint dropped its commit reports that Work as skipped.
 * @param {QueueTarget} target
 * @param {string[]} workIds
 * @returns {Promise<{removed: string[], skipped: Array<{work_id: string, state: TaskState | "unknown"}>}>}
 */
async function removeTasks(target, workIds) {
  const queue = { githubClient: target.githubClient, context: target.context, role: "producer", core: target.core, ...branchOption(target) };
  await loadQueue({ ...queue, ...(target.policy === undefined ? {} : { policy: target.policy }) });
  /** @type {Array<{kind: string, work_id: string, reason: string}>} */
  let planned = [];
  const published = await publishRequest({
    ...queue,
    kind: "cancel_work",
    parameters: { work_ids: workIds, reason: "operator" },
    operationsFor: state => (planned = workIds.filter(id => state.works.get(id)?.state === "available").map(work_id => ({ kind: "WorkCancellation", work_id, reason: "operator" }))),
  });
  /** @type {Array<{kind: string, work_id?: string}>} */
  const operations = published.commit?.operations ?? planned;
  const cancelled = new Set(operations.filter(operation => operation.kind === "WorkCancellation").map(operation => operation.work_id));
  /** @type {string[]} */
  const removed = [];
  /** @type {Array<{work_id: string, state: TaskState | "unknown"}>} */
  const skipped = [];
  for (const workId of workIds) {
    if (cancelled.has(workId)) removed.push(workId);
    else skipped.push({ work_id: workId, state: published.state.works.get(workId)?.state ?? "unknown" });
  }
  return { removed, skipped };
}

/**
 * Cancel expired and unreachable available Work of one pool as `reconciler`.
 * @param {QueueTarget} target
 * @param {DispatcherConfig} dispatcher
 * @param {() => number} [now]
 * @returns {Promise<{deadline_exceeded: number, dependency_failed: number}>} Work cancelled per reason
 */
async function collectGarbage(target, dispatcher, now = Date.now) {
  const cutoff = now();
  const queue = { githubClient: target.githubClient, context: target.context, core: target.core, ...branchOption(target), role: "reconciler" };
  let latest = (await loadQueue({ ...queue, policy: requirePolicy(target) })).state;
  const counts = { deadline_exceeded: 0, dependency_failed: 0 };
  /** @param {string[]} workIds @param {"deadline_exceeded" | "dependency_failed"} reason */
  const cancelBatch = async (workIds, reason) => {
    for (let offset = 0; offset < workIds.length; offset += OPERATIONS_PER_COMMIT) {
      const ids = workIds.slice(offset, offset + OPERATIONS_PER_COMMIT);
      const candidates = new Set(ids);
      const published = await publishRequest({
        ...queue,
        kind: "cancel_work",
        parameters: { work_ids: ids, reason },
        operationsFor: state => {
          const plan = garbageWork(state, dispatcher.pool, cutoff, candidates);
          return (reason === "deadline_exceeded" ? plan.expired : plan.unreachable).map(work_id => ({ kind: "WorkCancellation", work_id, reason }));
        },
      });
      latest = published.state;
      counts[reason] += published.commit?.operations.length ?? 0;
    }
  };
  await cancelBatch(garbageWork(latest, dispatcher.pool, cutoff).expired, "deadline_exceeded");
  await cancelBatch(garbageWork(latest, dispatcher.pool, cutoff).unreachable, "dependency_failed");
  return counts;
}

/**
 * One dispatcher tick: claim up to `parallel` Work of the pool (priority, then FIFO)
 * and launch a worker per Dispatch. `retry` bounds attempts of launch_failed releases.
 * Emits one `work_queue.dispatch.run` span of counts only: no Work, Dispatch, or payload.
 * @param {QueueTarget} target
 * @param {DispatcherConfig} dispatcher
 * @returns {Promise<ControlReceipt>}
 */
async function dispatchTasks(target, dispatcher) {
  const startMs = Date.now();
  /** @type {Record<string, string | number>} */
  const attributes = { "gh-aw.work_queue.operation": "dispatch", "gh-aw.work_queue.pool": dispatcher.pool };
  let isError = false;
  try {
    const policy = requirePolicy(target);
    const pool = poolEnv(policy, dispatcher.pool);
    const maxAttempts = Math.min(pool.max_attempts, dispatcher.retry);
    const effectivePolicy = maxAttempts === pool.max_attempts ? policy : { ...policy, pools: { ...policy.pools, [dispatcher.pool]: { ...pool, max_attempts: maxAttempts } } };
    const budget = Math.min(dispatcher.parallel, MAX_TICK_CLAIMS);
    attributes["gh-aw.work_queue.dispatch.budget"] = budget;
    // Every compiled worker is launchable from the generated dispatcher workflow.
    const config = { workflows: policy.workers, work_queue_workflows: policy.workers, aw_context_workflows: policy.workers, workflow_files: Object.fromEntries(policy.workers.map(worker => [worker, ".lock.yml"])) };
    const receipt = await dispatchQueueIntent({
      githubClient: target.githubClient,
      context: target.context,
      core: target.core,
      ...branchOption(target),
      policy: effectivePolicy,
      role: "dispatcher",
      config,
      remainingDispatches: budget,
      dependencyResolver: dependencyResolver(target),
      message: { pool: dispatcher.pool, max_claims: budget, max_dispatches: budget },
    });
    const dispatches = receipt.dispatches ?? 0;
    const launches = receipt.launches ?? [];
    const started = launches.filter(launch => launch.state === "started").length;
    attributes["gh-aw.work_queue.dispatch.count"] = dispatches;
    attributes["gh-aw.work_queue.dispatch.launched"] = started;
    attributes["gh-aw.work_queue.dispatch.launch_failed"] = launches.length - started;
    log.debug("dispatcher.tick.complete", { dispatches, budget });
    return receipt;
  } catch (error) {
    isError = true;
    // An allowlisted code only: error messages can carry URLs or credentials.
    attributes["gh-aw.work_queue.error.type"] = queueControlErrorCode(error);
    throw error;
  } finally {
    try {
      // Required here so callers of the task API do not load the OTLP sender.
      await require("./otlp.cjs").logSpan("work_queue.dispatch", attributes, { startMs, endMs: Date.now(), isError, timeoutMs: 2000, maxRetries: 0, onError: () => log.debug("dispatcher.tick.telemetry_failed") });
    } catch {
      // Telemetry never fails a tick; exporter errors are not logged, they can carry credentials.
      log.debug("dispatcher.tick.telemetry_failed");
    }
  }
}

/**
 * Entry point of a generated wq-<pool>.yml dispatcher workflow.
 * A thrown queue error fails the step; a failed launch returned its Work to the pool.
 * @param {{core?: any, githubClient?: any, context?: any, branch?: string, policy?: PolicyEnv | null, dispatcher?: DispatcherConfig}} [options]
 * @returns {Promise<ControlResult>}
 */
async function main(options = {}) {
  const coreApi = options.core || global.core;
  /** @type {QueueTarget} */
  const target = {
    githubClient: options.githubClient || global.github,
    context: options.context || global.context,
    core: coreApi,
    ...(options.branch === undefined ? {} : { branch: options.branch }),
    ...(options.policy === undefined ? {} : { policy: options.policy }),
  };
  const dispatcher = options.dispatcher ?? parseDispatcherConfig(process.env.GH_AW_WORK_QUEUE_DISPATCHER);
  const policy = requirePolicy(target);
  let collected = { deadline_exceeded: 0, dependency_failed: 0 };
  /** @type {ControlReceipt} */
  let receipt = { status: "committed", dispatches: 0, launches: [] };
  for (const state of TICK_STATES) {
    coreApi.info(`Work queue dispatcher: state ${state}`);
    if (state === "gc") {
      try {
        collected = await collectGarbage({ ...target, policy }, dispatcher);
      } catch (error) {
        coreApi.warning(`Work queue garbage collection failed (${queueControlErrorCode(error)}); dispatching without it`);
      }
    } else if (state === "dispatch") {
      receipt = await dispatchTasks({ ...target, policy }, dispatcher);
    }
  }
  const dispatches = receipt.dispatches ?? 0;
  // Cards and boards follow the claims this tick made; the projection never fails the job.
  if (policy.issues) await require("./work_queue_issues.cjs").projectIssues({ githubClient: target.githubClient, context: target.context, core: coreApi, policy, ...branchOption(target) });
  const result = controlResult([receipt], Math.min(dispatcher.parallel, MAX_TICK_CLAIMS) - dispatches);
  coreApi.setOutput("work_queue_requests", JSON.stringify(result));
  coreApi.info(`Work queue dispatcher: pool ${dispatcher.pool} (frequency ${dispatcher.frequency}); collected ${collected.deadline_exceeded} expired, ${collected.dependency_failed} unreachable; ${dispatches} dispatches`);
  const gcSummary = collected.deadline_exceeded || collected.dependency_failed ? `Work queue garbage collection: ${collected.deadline_exceeded} expired, ${collected.dependency_failed} unreachable.\n\n` : "";
  if (coreApi.summary?.addRaw && coreApi.summary?.write) await coreApi.summary.addRaw(gcSummary + result.summary).write();
  return result;
}

module.exports = { MAX_TICK_CLAIMS, TICK_STATES, addTasks, collectGarbage, dispatchTasks, main, parseDispatcherConfig, readTasks, removeTasks };
