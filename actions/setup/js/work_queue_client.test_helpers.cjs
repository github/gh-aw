// @ts-check
"use strict";

// Test builders for residue tests of the work queue client: ledgers, worker
// assignments and activation snapshots built by the Go engine (rpc
// testing.build-ledger), so tests never depend on the JavaScript queue modules.

const fs = require("fs");
const os = require("os");
const path = require("path");
const { spawnSync } = require("child_process");
const { digest } = require("./strict_json.cjs");

const repository = "owner/repo";
const WORKER_WORKFLOW = ".github/workflows/worker.lock.yml";
/** The head_sha of every launched test worker run. */
const WORKER_REVISION = "c".repeat(40);
const PROFILES = { worker: { workflow: WORKER_WORKFLOW } };
// Tests clear GH_AW_* variables; the binary is the one the global setup exposed at load.
const BINARY = process.env.GH_AW_WORK_QUEUE_CLI;
const producer = { role: "producer", repository, workflow: ".github/workflows/producer.lock.yml", run_id: "10", run_attempt: 1 };
const dispatcher = { role: "dispatcher", repository, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "100", run_attempt: 1 };

/** A temporary directory under the real temporary root (trusted path guards resolve symlinks). @param {string} prefix */
function temporaryDirectory(prefix) {
  return fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), `gh-aw-${prefix}-`));
}

/** A worker actor for one run attempt. */
function workerActor(runId = "200", runAttempt = 1, workflow = WORKER_WORKFLOW) {
  return { role: "worker", repository, workflow, run_id: runId, run_attempt: runAttempt };
}

/** A Work operation in graph "graph", pool "default", profile "worker". @param {string} key @param {Record<string, unknown>} [overrides] */
function work(key, overrides = {}) {
  const graphId = typeof overrides.graph_id === "string" ? overrides.graph_id : "graph";
  return { kind: "Work", work_id: digest({ graph_id: graphId, node_key: key }), graph_id: graphId, node_key: key, pool: "default", priority: 3, worker_profile: "worker", payload: { task: key }, depends_on: [], ...overrides };
}

/**
 * Build a ledger with the Go engine: each step is `{actor, kind, parameters, operations?, plan?}`.
 * @param {{ledger?: string, steps: Array<Record<string, unknown>>, snapshot?: {dispatch_id: string}}} request
 * @returns {{ledger: string, ids: Array<{commit_id: string, request_id: string, dispatches: string[]}>, snapshot?: Record<string, any>}}
 */
function buildLedger(request) {
  const binary = BINARY || process.env.GH_AW_WORK_QUEUE_CLI;
  if (!binary) throw new Error("work queue client tests require GH_AW_WORK_QUEUE_CLI (set by the Vitest global setup)");
  const child = spawnSync(binary, ["work-queue", "rpc", "testing.build-ledger"], { input: JSON.stringify(request), encoding: "utf8", maxBuffer: 64 * 1024 * 1024 });
  if (child.status !== 0) throw new Error(`testing.build-ledger failed: ${child.stderr}`);
  const response = JSON.parse(child.stdout);
  if (!response.ok) throw Object.assign(new Error(response.error.message), { code: response.error.code });
  return response.result;
}

/** The worker job's Actions context for one run attempt of a Dispatch. */
function workerContext(dispatchId, runId = "200", runAttempt = 1) {
  return { repo: { owner: "owner", repo: "repo" }, runId: Number(runId), runAttempt, sha: WORKER_REVISION, payload: { inputs: { work_queue_assignment: JSON.stringify({ version: 6, dispatch_id: dispatchId }) } } };
}

/**
 * A ledger with one Dispatch holding one Claim of `works[0]`, launched as run `runId`
 * and (by default) bound to `runId`/`runAttempt`, with the worker's activation snapshot.
 * @param {{bound?: boolean, runId?: string, runAttempt?: number, works?: any[]}} [options]
 */
function workerQueue({ bound = true, runId = "200", runAttempt = 1, works = [work("n1")] } = {}) {
  const planned = buildLedger({
    steps: [
      { actor: producer, kind: "submit", parameters: { work_ids: works.map(node => node.work_id) }, operations: works },
      { actor: dispatcher, kind: "dispatch_next", plan: true, parameters: { pool: "default", max_claims: 1, max_dispatches: 1, concurrency: 16, profiles: PROFILES } },
    ],
  });
  const [dispatchId] = planned.ids[1].dispatches;
  const actor = workerActor(runId, runAttempt);
  const built = buildLedger({
    ledger: planned.ledger,
    snapshot: { dispatch_id: dispatchId },
    steps: [
      { actor: dispatcher, kind: "launch", parameters: { dispatch_id: dispatchId }, operations: [{ kind: "Dispatch", dispatch_id: dispatchId, state: "started", run_id: runId, revision: WORKER_REVISION }] },
      ...(bound ? [{ actor, kind: "bind", parameters: { dispatch_id: dispatchId }, operations: [{ kind: "Bound", dispatch_id: dispatchId, run_id: runId, run_attempt: runAttempt }] }] : []),
    ],
  });
  const { snapshot } = built;
  if (!snapshot) throw new Error("testing.build-ledger returned no worker snapshot");
  return { ledger: built.ledger, dispatchId, snapshot, assignment: snapshot.worker, context: workerContext(dispatchId, runId, runAttempt) };
}

module.exports = { WORKER_REVISION, WORKER_WORKFLOW, buildLedger, repository, temporaryDirectory, work, workerActor, workerContext, workerQueue };
