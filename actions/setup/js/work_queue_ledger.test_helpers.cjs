// @ts-check
"use strict";

// Ledger builders shared by the work queue tests (pkg/workqueue/helpers_test.go):
// typed commits appended to a log after replay validates them.

const { nodeId } = require("./work_queue_codec.cjs");
const { newRequest, buildCommit } = require("./work_queue_request.cjs");
const { replay, appendCommit } = require("./work_queue_replay.cjs");
const { planDispatch } = require("./work_queue_selection.cjs");
const { openClaim } = require("./work_queue_projection.cjs");

/** @typedef {Record<string, any>} Commit */

const TEST_REPOSITORY = "owner/repo";
const TEST_WORKER_WORKFLOW = ".github/workflows/worker.lock.yml";
/** The head revision of every launched test worker run. */
const TEST_REVISION = "c".repeat(40);

const TEST_ACTORS = Object.freeze({
  administrator: Object.freeze({ role: "administrator", repository: TEST_REPOSITORY }),
  producer: Object.freeze({ role: "producer", repository: TEST_REPOSITORY, workflow: ".github/workflows/producer.lock.yml", run_id: "10", run_attempt: 1 }),
  dispatcher: Object.freeze({ role: "dispatcher", repository: TEST_REPOSITORY, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "100", run_attempt: 1 }),
  reconciler: Object.freeze({ role: "reconciler", repository: TEST_REPOSITORY, workflow: ".github/workflows/agentics-maintenance.yml", run_id: "300", run_attempt: 1 }),
  projector: Object.freeze({ role: "projector", repository: TEST_REPOSITORY }),
});

/**
 * @param {string} runId
 * @param {number} attempt
 */
function testWorker(runId, attempt) {
  return { role: "worker", repository: TEST_REPOSITORY, workflow: TEST_WORKER_WORKFLOW, run_id: runId, run_attempt: attempt };
}

/**
 * A Work definition of graph "graph" with payload {task: key}; mutate may
 * change it, and the Work ID follows its graph and node key.
 * @param {string} key
 * @param {(work: Record<string, any>) => void} [mutate]
 * @returns {Record<string, any>}
 */
function testWork(key, mutate) {
  /** @type {Record<string, any>} */
  const work = { kind: "Work", work_id: nodeId("graph", key), graph_id: "graph", node_key: key, pool: "default", priority: 3, worker_profile: "worker", payload: { task: key }, depends_on: [] };
  if (mutate) {
    mutate(work);
    work.work_id = nodeId(work.graph_id, work.node_key);
  }
  return work;
}

/**
 * log plus one commit of actor's request (made at `at` milliseconds).
 * @param {Commit[]} log
 * @param {Record<string, any>} actor
 * @param {string} kind
 * @param {unknown} parameters
 * @param {Record<string, any>[]} operations
 * @param {number} [at]
 * @returns {Commit[]}
 */
function appendTestCommit(log, actor, kind, parameters, operations, at = 1) {
  const state = replay(log);
  const commit = buildCommit(state, actor, newRequest(kind, actor, parameters), operations, at);
  appendCommit(state, commit);
  return [...log, commit];
}

/**
 * @param {Commit[]} log
 * @param {...Record<string, any>} works
 */
function testSubmit(log, ...works) {
  return appendTestCommit(
    log,
    TEST_ACTORS.producer,
    "submit",
    { work_ids: works.map(work => work.work_id) },
    works.map(work => ({ ...work }))
  );
}

/**
 * dispatch_next parameters of pool "default" with budgets 16 and profile "worker".
 * @param {(parameters: Record<string, any>) => void} [mutate]
 */
function testDispatchParameters(mutate) {
  /** @type {Record<string, any>} */
  const parameters = { pool: "default", max_claims: 16, max_dispatches: 16, concurrency: 16, profiles: { worker: { workflow: TEST_WORKER_WORKFLOW } } };
  mutate?.(parameters);
  return parameters;
}

/**
 * Plans dispatch_next as the test dispatcher; an empty plan commits nothing.
 * @param {Commit[]} log
 * @param {Record<string, any>} parameters
 * @returns {{log: Commit[], decision: {operations: Record<string, any>[], dispatches: string[], reason: string}}}
 */
function testDispatchNext(log, parameters) {
  const state = replay(log);
  const request = newRequest("dispatch_next", TEST_ACTORS.dispatcher, parameters);
  const decision = planDispatch(state, parameters, request.id);
  if (decision.operations.length === 0) {
    return { log, decision };
  }
  const commit = buildCommit(state, TEST_ACTORS.dispatcher, request, decision.operations, 1);
  appendCommit(state, commit);
  return { log: [...log, commit], decision };
}

/**
 * Records the launch of worker run runId by the dispatcher attempt that reserved the Dispatch.
 * @param {Commit[]} log
 * @param {string} dispatchId
 * @param {string} runId
 */
function testLaunch(log, dispatchId, runId) {
  const dispatch = replay(log).dispatches[dispatchId];
  if (!dispatch) {
    throw new Error(`unknown dispatch ${dispatchId}`);
  }
  const actor = { ...TEST_ACTORS.dispatcher, run_id: dispatch.reserved_by.run_id, run_attempt: dispatch.reserved_by.run_attempt };
  return appendTestCommit(log, actor, "launch", { dispatch_id: dispatchId }, [{ kind: "Dispatch", dispatch_id: dispatchId, state: "started", run_id: runId, revision: TEST_REVISION }]);
}

/**
 * @param {Commit[]} log
 * @param {string} dispatchId
 * @param {Record<string, any>} worker
 */
function testBind(log, dispatchId, worker) {
  return appendTestCommit(log, worker, "bind", { dispatch_id: dispatchId }, [{ kind: "Bound", dispatch_id: dispatchId, run_id: worker.run_id, run_attempt: worker.run_attempt }]);
}

/**
 * The Completion of the Dispatch's open Claim (none once settled).
 * @param {Commit[]} log
 * @param {string} dispatchId
 * @returns {Record<string, any>[]}
 */
function testFinishOperations(log, dispatchId) {
  const state = replay(log);
  const claim = openClaim(state, state.dispatches[dispatchId]);
  return claim ? [{ kind: "Completion", work_id: claim.work_id, claim_id: claim.claim_id, dispatch_id: dispatchId, claim_handle: claim.handle, effects: [] }] : [];
}

module.exports = {
  TEST_REPOSITORY,
  TEST_WORKER_WORKFLOW,
  TEST_REVISION,
  TEST_ACTORS,
  testWorker,
  testWork,
  appendTestCommit,
  testSubmit,
  testDispatchParameters,
  testDispatchNext,
  testLaunch,
  testBind,
  testFinishOperations,
};
