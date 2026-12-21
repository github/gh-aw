// @ts-check
"use strict";

// The pool dispatcher (step "dispatch"): one tick of a generated wq-<pool>.yml
// workflow collects garbage, then claims and launches, then projects Issues.
// Scheduled queue workers (step "schedule") submit Work for themselves instead
// of running the agent. Worker launches post workflow_dispatch and verify the
// run GitHub reports creating. Ports dispatcher.go, schedule.go and native.go
// of pkg/workqueue.

const path = require("node:path");
const { queueError, plainError, errorCode } = require("./work_queue_codec.cjs");
const { DECIMAL_PATTERN, closed, plainObject, scalarText, memberString } = require("./work_queue_validate.cjs");
const { fields, PATTERNS, LIMITS } = require("./work_queue_runtime_schema.cjs");
const { LAUNCH_UNVERIFIED } = require("./work_queue.cjs");
const { jsonEnv, rest, httpStatus } = require("./work_queue_runtime.cjs");
const { parseBackoffConfig, producerBackoff } = require("./work_queue_backoff.cjs");

/**
 * @typedef {ReturnType<typeof import("./work_queue_runtime.cjs").createRuntime>} Runtime
 * @typedef {import("./work_queue_runtime.cjs").Policy} Policy
 * @typedef {import("./work_queue_runtime.cjs").GitHubClient} GitHubClient
 * @typedef {{pool: string, parallel: number, retry: number, frequency: string}} DispatcherConfig
 * @typedef {{owner: string, repo: string, workflow: string, ref?: string}} QueueDestination
 * @typedef {{owner: string, repo: string, runID: string, workflow: string, revision?: string}} LaunchExpectation
 */

/** Waits before each re-read of a just-created run the Actions API does not show yet. */
const LAUNCH_READ_RETRY_DELAYS_MS = [1000, 2000];
const { setTimeout: sleep } = require("node:timers/promises");

/**
 * A sibling module required on first use (they require this one).
 * @param {"control" | "intents" | "issues"} name
 */
function sibling(name) {
  return require(`./work_queue_${name}.cjs`);
}

/**
 * Parses GH_AW_WORK_QUEUE_DISPATCHER of env.
 * @param {Record<string, string | undefined>} env
 * @returns {DispatcherConfig}
 */
function parseDispatcherConfig(env) {
  const value = jsonEnv(env, "GH_AW_WORK_QUEUE_DISPATCHER", { code: "dispatcher_invalid" });
  if (value === undefined) {
    throw queueError("dispatcher_invalid", "GH_AW_WORK_QUEUE_DISPATCHER is missing; recompile the workflows");
  }
  const shape = fields("DispatcherConfig");
  const record = closed(value, shape.required, shape.optional, "dispatcher config", "dispatcher_invalid");
  const bounded = (value, max) => typeof value === "number" && Number.isSafeInteger(value) && value >= 1 && value <= max;
  const { pool, parallel, retry, frequency } = record;
  if (typeof pool !== "string" || pool === "" || Buffer.byteLength(pool, "utf8") > 256) {
    throw queueError("dispatcher_invalid", "pool must be a nonempty string of at most 256 bytes");
  }
  if (!bounded(parallel, LIMITS.dispatcherParallel)) {
    throw queueError("dispatcher_invalid", `parallel must be an integer in 1..${LIMITS.dispatcherParallel}`);
  }
  if (!bounded(retry, LIMITS.dispatcherRetry)) {
    throw queueError("dispatcher_invalid", `retry must be an integer in 1..${LIMITS.dispatcherRetry}`);
  }
  if (typeof frequency !== "string" || !PATTERNS.dispatcherFrequency.test(frequency)) {
    throw queueError("dispatcher_invalid", "frequency must be a schedule expression of at most 128 letters, digits, spaces, and : + - * / ,");
  }
  return { pool, parallel, retry, frequency };
}

/**
 * The compiled policy a dispatcher tick or producer submission requires.
 * @param {Runtime} runtime
 * @returns {Policy}
 */
function dispatcherPolicy(runtime) {
  const policy = runtime.policy();
  if (!policy) {
    throw queueError("policy_missing", "work queue tasks require the compiled policy environment");
  }
  return policy;
}

/**
 * Cancels expired and unreachable available Work of pool as reconciler.
 * @param {Runtime} runtime
 * @param {string} pool
 * @returns {Promise<{deadline_exceeded: number, dependency_failed: number}>}
 */
function collectGarbage(runtime, pool) {
  return runtime.queue("reconciler").collectGarbage(pool, runtime.now());
}

/**
 * The launch allowlist of a generated dispatcher: every compiled worker.
 * @param {string[]} workers
 */
function dispatcherWorkflowConfig(workers) {
  return { workflows: workers, work_queue_workflows: workers, aw_context_workflows: workers, workflow_files: Object.fromEntries(workers.map(worker => [worker, ".lock.yml"])) };
}

/**
 * Claims up to `parallel` Work of the pool in turn order and launches a worker
 * per Dispatch; `retry` bounds the attempts of launch_failed releases. Emits
 * one work_queue.dispatch span of counts only (no Work, Dispatch or payload).
 * @param {Runtime} runtime
 * @param {Record<string, any>} payload
 * @param {Policy} policy
 * @param {DispatcherConfig} dispatcher
 * @returns {Promise<Record<string, any>>} the control receipt
 */
async function dispatchTasks(runtime, payload, policy, dispatcher) {
  const startMs = runtime.now();
  const { controlErrorCode, newCompilerDependencyResolver, dispatchQueueIntent } = sibling("control");
  const { poolEnvOf } = sibling("intents");
  /** @type {Record<string, string | number>} */
  const attributes = { "gh-aw.work_queue.operation": "dispatch", "gh-aw.work_queue.pool": dispatcher.pool };
  let isError = true;
  try {
    const pool = poolEnvOf(policy, dispatcher.pool);
    const attempts = Math.min(pool.max_attempts, dispatcher.retry);
    const effective = attempts === pool.max_attempts ? policy : { ...policy, pools: { ...policy.pools, [dispatcher.pool]: { ...pool, max_attempts: attempts } } };
    const budget = Math.min(dispatcher.parallel, LIMITS.tickClaims);
    attributes["gh-aw.work_queue.dispatch.budget"] = budget;
    const resolver = newCompilerDependencyResolver(runtime, runtime.github("queue"));
    const options = { runtime, payload, config: dispatcherWorkflowConfig(policy.workers), policy: effective, role: "dispatcher", roleSet: true, resolver, dispatchClient: runtime.github("dispatch") };
    const receipt = await dispatchQueueIntent(options, { pool: dispatcher.pool, max_claims: budget, max_dispatches: budget }, budget);
    const started = receipt.launches.filter((/** @type {{state: string}} */ launch) => launch.state === "started").length;
    attributes["gh-aw.work_queue.dispatch.count"] = receipt.dispatches ?? 0;
    attributes["gh-aw.work_queue.dispatch.launched"] = started;
    attributes["gh-aw.work_queue.dispatch.launch_failed"] = receipt.launches.length - started;
    isError = false;
    return receipt;
  } catch (error) {
    // An allowlisted code only: error messages can carry URLs or credentials.
    attributes["gh-aw.work_queue.error.type"] = controlErrorCode(error);
    throw error;
  } finally {
    const traceId = runtime.env.GITHUB_AW_OTEL_TRACE_ID ?? "";
    if (PATTERNS.dispatcherTraceID.test(traceId) && traceId !== "0".repeat(32)) {
      await require("./otlp.cjs").logSpan("work_queue.dispatch", attributes, { startMs, endMs: runtime.now(), isError, traceId });
    }
  }
}

/**
 * The entry point of a generated wq-<pool>.yml workflow. A queue error fails
 * the step; a failed launch returned its Work to the pool.
 * @param {Runtime} runtime
 */
async function runDispatcherTick(runtime) {
  const { core } = runtime;
  const payload = runtime.event();
  const dispatcher = parseDispatcherConfig(runtime.env);
  const policy = dispatcherPolicy(runtime);
  const { controlErrorCode, newControlResult } = sibling("control");
  core.info("Work queue dispatcher: state gc");
  let collected = { deadline_exceeded: 0, dependency_failed: 0 };
  try {
    collected = await collectGarbage(runtime, dispatcher.pool);
  } catch (error) {
    core.warning(`Work queue garbage collection failed (${controlErrorCode(error)}); dispatching without it`);
  }
  core.info("Work queue dispatcher: state dispatch");
  const receipt = await dispatchTasks(runtime, payload, policy, dispatcher);
  const dispatches = receipt.dispatches ?? 0;
  // Cards and boards follow the claims this tick made; the projection never fails the job.
  if (policy.issues) {
    let client;
    try {
      client = runtime.github("projector");
    } catch {
      core.warning("Work queue Issue projection failed; maintenance retries it.");
    }
    if (client) {
      await sibling("issues").projectQueueIssues(runtime, client, policy, null);
    }
  }
  const result = newControlResult([receipt], Math.min(dispatcher.parallel, LIMITS.tickClaims) - dispatches);
  // Go MarshalJSON of the struct: member order kept, no HTML escaping.
  core.setOutput("work_queue_requests", JSON.stringify(result));
  core.info(`Work queue dispatcher: pool ${dispatcher.pool} (frequency ${dispatcher.frequency}); collected ${collected.deadline_exceeded} expired, ${collected.dependency_failed} unreachable; ${dispatches} dispatches`);
  const garbage = collected.deadline_exceeded !== 0 || collected.dependency_failed !== 0 ? `Work queue garbage collection: ${collected.deadline_exceeded} expired, ${collected.dependency_failed} unreachable.\n\n` : "";
  await core.summary.addRaw(garbage + result.summary).write();
}

/**
 * Submits Work as a producer; existing Work IDs are no-ops and the pool's
 * pending_limit applies.
 * @param {Runtime} runtime
 * @param {Record<string, any>} payload
 * @param {Policy | null} policy null reads the compiled policy
 * @param {unknown[]} tasks
 * @returns {Promise<{work_ids: string[], request_id: string, commit_id?: string}>}
 */
async function addTasks(runtime, payload, policy, tasks) {
  const effective = policy ?? dispatcherPolicy(runtime);
  const works = sibling("intents").normalizeSubmitParameters({ nodes: tasks }, effective);
  const workIds = works.map((/** @type {Record<string, any>} */ work) => (typeof work.work_id === "string" ? work.work_id : ""));
  const { newCompilerDependencyResolver, submitIntent } = sibling("control");
  const resolver = newCompilerDependencyResolver(runtime, runtime.github("queue"));
  const receipt = await submitIntent({ runtime, payload, config: {}, policy: effective, resolver }, { role: "producer" }, null, { nodes: tasks });
  return { work_ids: workIds, request_id: receipt.request_id ?? "", ...(receipt.commit_id ? { commit_id: receipt.commit_id } : {}) };
}

/**
 * Whether an earlier attempt of this run already submitted its Work: a
 * checkpoint can drop settled Work, so the stable Work ID alone does not stop
 * a rerun from running the mission again.
 * @param {Runtime} runtime
 * @param {GitHubClient} client
 * @returns {Promise<boolean>}
 */
async function submittedByEarlierAttempt(runtime, client) {
  const attempts = runtime.runAttempt();
  const runID = runtime.runID();
  const { owner, repo } = runtime.repository();
  for (let attempt = 1; attempt < attempts; attempt++) {
    const data = await rest(client, "GET", `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/actions/runs/${runID}/attempts/${attempt}/jobs?per_page=100`);
    if (!Array.isArray(data?.jobs)) {
      throw queueError("request_invalid", "GitHub response has no jobs array");
    }
    if (data.jobs.some((/** @type {any} */ job) => job?.name === "work_queue_schedule" && job?.conclusion === "success")) {
      return true;
    }
  }
  return false;
}

/**
 * The entry point of a compiled work_queue_schedule job: the run submits Work
 * for its own worker; graph_id binds the run, so re-running it resubmits the
 * same Work ID. Queue errors (pending limit, unapproved profile, missing
 * policy) fail the step.
 * @param {Runtime} runtime
 */
async function runScheduleStep(runtime) {
  const { core, env } = runtime;
  const worker = env.GH_AW_WORKFLOW_ID ?? "";
  const pool = env.GH_AW_WORK_QUEUE_SCHEDULE_POOL ?? "";
  if (worker === "" || pool === "") {
    throw queueError("schedule_invalid", "GH_AW_WORKFLOW_ID or GH_AW_WORK_QUEUE_SCHEDULE_POOL is missing; recompile the workflow");
  }
  const payload = runtime.event();
  const runID = runtime.runID();
  const task = {
    graph_id: `schedule:${worker}:${runID}`,
    node_key: "root",
    pool,
    worker_profile: worker,
    payload: { plan: "Run this workflow's scheduled mission as written in its instructions.", trigger: "schedule", schedule: plainObject(payload) ? memberString(payload, "schedule") : "", scheduled_run_id: runID },
  };
  if (runtime.staged()) {
    core.info(`Work queue schedule: staged mode; Work for ${worker} not submitted`);
    return;
  }
  if (await submittedByEarlierAttempt(runtime, runtime.github("queue"))) {
    core.info(`Work queue schedule: an earlier attempt of run ${runID} already submitted Work for ${worker}; not submitting again`);
    return;
  }
  const backoff = parseBackoffConfig(env);
  if (backoff && !(await producerBackoff(runtime, backoff)).produce) {
    return;
  }
  const added = await addTasks(runtime, payload, null, [task]);
  const workId = added.work_ids[0];
  core.setOutput("work_id", workId);
  core.info(`Work queue schedule: submitted Work ${workId} for ${worker} to pool ${pool}`);
}

/**
 * A lossless positive canonical integer identity as a string.
 * @param {unknown} value
 * @param {string} name
 * @returns {string}
 */
function nativeID(value, name) {
  if (typeof value === "number" && Number.isSafeInteger(value) && value > 0) {
    return String(value);
  }
  if (typeof value === "string" && value.length <= 256 && DECIMAL_PATTERN.test(value)) {
    return value;
  }
  throw plainError(`${name} must be a lossless positive canonical integer`);
}

/**
 * Posts one worker launch as workflow_dispatch at destination.ref, asking
 * GitHub to return the created run. It never retries.
 * @param {GitHubClient} client
 * @param {QueueDestination} destination
 * @param {Record<string, string>} inputs
 * @returns {Promise<Record<string, any>>}
 */
async function postQueueDispatch(client, destination, inputs) {
  if (!destination.ref) {
    throw plainError("work_queue_dispatch_ref_missing");
  }
  const route = `/repos/${encodeURIComponent(destination.owner)}/${encodeURIComponent(destination.repo)}/actions/workflows/${encodeURIComponent(path.posix.basename(destination.workflow))}/dispatches`;
  const response = await rest(client, "POST", route, { body: { ref: destination.ref, inputs, return_run_details: true }, apiVersion: true, timeoutMs: 30000 });
  return plainObject(response) ? response : {};
}

/**
 * Reads one workflow run of owner/repo.
 * @param {GitHubClient} client
 * @param {string} owner
 * @param {string} repo
 * @param {string} runID
 * @returns {Promise<Record<string, any>>}
 */
async function readWorkflowRun(client, owner, repo, runID) {
  const id = nativeID(runID, "workflow run ID");
  return rest(client, "GET", `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/actions/runs/${id}`, { apiVersion: true, timeoutMs: 15000 });
}

/**
 * The provenance mismatch of a launched run.
 * @param {string} field
 * @returns {Error}
 */
function launchMismatch(field) {
  return queueError(LAUNCH_UNVERIFIED, `the workflow run's ${field} does not match the dispatcher's launch`);
}

/**
 * Checks a run against launch provenance and returns its head revision: the
 * exact run, in this repository, of the workflow, started by
 * workflow_dispatch at a full commit revision (an empty expected revision
 * accepts any).
 * @param {unknown} run
 * @param {LaunchExpectation} expected
 * @returns {string}
 */
function verifyLaunchedRun(run, expected) {
  if (!plainObject(run) || scalarText(run.id) !== expected.runID) {
    throw launchMismatch("identity");
  }
  const fullName = plainObject(run.repository) ? run.repository.full_name : undefined;
  if (typeof fullName !== "string" || fullName.toLowerCase() !== `${expected.owner}/${expected.repo}`.toLowerCase()) {
    throw launchMismatch("repository");
  }
  if (typeof run.path !== "string" || run.path.split("@")[0] !== expected.workflow) {
    throw launchMismatch("workflow");
  }
  if (run.event !== "workflow_dispatch") {
    throw launchMismatch("event");
  }
  const head = run.head_sha;
  if (typeof head !== "string" || !PATTERNS.gitRevision.test(head) || (expected.revision && head !== expected.revision)) {
    throw launchMismatch("revision");
  }
  return head;
}

/**
 * Reads back the run an accepted launch reported creating and verifies it.
 * Only a 404 on that run's own read is retried, after each retry delay.
 * @param {GitHubClient} client
 * @param {QueueDestination} destination
 * @param {Record<string, any>} response
 * @param {(delay: number) => Promise<unknown>} [wait]
 * @returns {Promise<{runID: string, revision: string}>}
 */
async function launchedRunEvidence(client, destination, response, wait = sleep) {
  let runID;
  try {
    runID = nativeID(response.workflow_run_id, "workflow_run_id");
  } catch {
    throw queueError(LAUNCH_UNVERIFIED, "the launch response did not identify the created run");
  }
  let run;
  for (let retry = 0; ; retry++) {
    try {
      run = await readWorkflowRun(client, destination.owner, destination.repo, runID);
      break;
    } catch (error) {
      if (httpStatus(error) !== 404 || retry >= LAUNCH_READ_RETRY_DELAYS_MS.length) {
        throw queueError(LAUNCH_UNVERIFIED, "the launched run could not be read back");
      }
      await wait(LAUNCH_READ_RETRY_DELAYS_MS[retry]);
    }
  }
  const revision = verifyLaunchedRun(run, { owner: destination.owner, repo: destination.repo, runID, workflow: destination.workflow });
  return { runID, revision };
}

/**
 * The receipt reason of a failed launch.
 * @param {unknown} error
 * @returns {"unverified" | "http_4xx" | "http_5xx" | "transport"}
 */
function launchFailureReason(error) {
  if (errorCode(error) === LAUNCH_UNVERIFIED) {
    return "unverified";
  }
  const status = httpStatus(error) ?? 0;
  if (status >= 400 && status < 500) {
    return "http_4xx";
  }
  return status >= 500 && status < 600 ? "http_5xx" : "transport";
}

module.exports = {
  parseDispatcherConfig,
  dispatcherPolicy,
  collectGarbage,
  runDispatcherTick,
  addTasks,
  runScheduleStep,
  nativeID,
  postQueueDispatch,
  readWorkflowRun,
  verifyLaunchedRun,
  launchedRunEvidence,
  launchFailureReason,
};
