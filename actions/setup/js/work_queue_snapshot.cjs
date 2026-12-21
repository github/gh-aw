// @ts-check
"use strict";

// The activation snapshot of a job (`main("snapshot")`): a worker proves it is
// the run its dispatcher launched, binds its Dispatch to this run and captures
// its open Claims; other roles capture a read-only snapshot. Ports
// snapshot.go, snapshot_write.go and mcp.go loadActivationSnapshot of
// pkg/workqueue.

const fs = require("node:fs");
const path = require("node:path");
const { ENUMS, LIMITS, fields } = require("./work_queue_runtime_schema.cjs");
const { queueError, plainError, decodeStrict, canonicalValue } = require("./work_queue_codec.cjs");
const { closed, plainObject } = require("./work_queue_validate.cjs");
const { openClaim, newProjection } = require("./work_queue_projection.cjs");
const { replayLedger, serializeTransactions } = require("./work_queue_replay.cjs");
const { assignmentForDispatch } = require("./work_queue_selection.cjs");
const { LAUNCH_UNVERIFIED } = require("./work_queue.cjs");
const { readBounded } = require("./work_queue_runtime.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {{version: 6, sha: string | null, transactionLog: string, origin: WireRecord, role: string, worker: WireRecord | null, visible_work_ids?: string[]}} SnapshotEnvelope
 */

/** The activation snapshot of a job. */
const DEFAULT_SNAPSHOT_PATH = "/tmp/gh-aw/work-queue.snapshot.json";
const SNAPSHOT = fields("SnapshotEnvelope");
const SNAPSHOT_TOO_LARGE = "work queue snapshot exceeds its bounded input limit";

/**
 * GH_AW_WORK_QUEUE_SNAPSHOT or the default activation snapshot.
 * @param {Record<string, string | undefined>} env
 * @returns {string}
 */
function snapshotPath(env) {
  return env.GH_AW_WORK_QUEUE_SNAPSHOT || DEFAULT_SNAPSHOT_PATH;
}

/**
 * Parses and validates a v6 activation snapshot envelope; the result is its
 * wire record, visible_work_ids absent when the snapshot has none.
 * @param {Buffer | string} data
 * @returns {SnapshotEnvelope}
 */
function parseSnapshotEnvelope(data) {
  const bytes = typeof data === "string" ? Buffer.from(data, "utf8") : data;
  if (bytes.length > LIMITS.snapshotParseBytes) {
    throw plainError(SNAPSHOT_TOO_LARGE);
  }
  const snapshot = closed(decodeStrict(bytes), SNAPSHOT.required, SNAPSHOT.optional, "work queue snapshot", "work_queue_snapshot_invalid");
  if (snapshot.version !== 6) {
    throw plainError("work queue snapshot must be protocol v6");
  }
  const { sha, transactionLog: log, origin, role, worker } = snapshot;
  if ((sha !== null && typeof sha !== "string") || typeof log !== "string") {
    throw plainError("work queue snapshot has an invalid ledger");
  }
  if (Buffer.byteLength(log, "utf8") > LIMITS.parseBytes) {
    throw plainError("work queue ledger exceeds its bounded input limit");
  }
  if (!plainObject(origin)) {
    throw plainError("work queue snapshot origin is invalid");
  }
  if (!ENUMS.RuntimeRole.includes(role)) {
    throw plainError("work queue snapshot role is invalid");
  }
  /** @type {SnapshotEnvelope} */
  const envelope = { version: 6, sha, transactionLog: log, origin, role, worker: null };
  if (worker !== null) {
    if (role !== "worker") {
      throw plainError("only a worker snapshot carries an assignment");
    }
    envelope.worker = require("./work_queue_claim.cjs").normalizeAssignment(worker);
  }
  if (Object.hasOwn(snapshot, "visible_work_ids")) {
    const ids = snapshot.visible_work_ids;
    if (!Array.isArray(ids) || !ids.every(id => typeof id === "string")) {
      throw plainError("work queue snapshot visibility is invalid");
    }
    envelope.visible_work_ids = ids;
  }
  return envelope;
}

/**
 * Reads the activation snapshot (file, else GH_AW_WORK_QUEUE_SNAPSHOT or the
 * default) and replays its ledger. A declared GH_AW_WORK_QUEUE_ROLE must be
 * the snapshot's role.
 * @param {Record<string, string | undefined>} env
 * @param {string} [file]
 * @returns {{envelope: SnapshotEnvelope, projection: Projection}}
 */
function loadActivationSnapshot(env, file) {
  const data = readBounded(file || snapshotPath(env), { limit: LIMITS.snapshotParseBytes, code: SNAPSHOT_TOO_LARGE });
  const envelope = parseSnapshotEnvelope(data);
  if (env.GH_AW_WORK_QUEUE_ROLE !== undefined && env.GH_AW_WORK_QUEUE_ROLE !== envelope.role) {
    throw plainError("work_queue_runtime_role_conflict");
  }
  const projection = envelope.transactionLog === "" ? newProjection() : replayLedger(envelope.transactionLog);
  return { envelope, projection };
}

/**
 * The canonical transaction log of a projection ("" for none).
 * @param {Projection} state
 * @returns {string}
 */
function serializeLedger(state) {
  return state.transactions.length === 0 ? "" : serializeTransactions(state.transactions);
}

/**
 * Checks that this run is the workflow_dispatch run the dispatcher recorded
 * launching for the Dispatch, at the recorded revision.
 * @param {any} runtime
 * @param {WireRecord} dispatch
 */
async function verifyRunProvenance(runtime, dispatch) {
  const runID = runtime.runID();
  if (!dispatch.launch || dispatch.launch.run_id !== runID) {
    throw queueError(LAUNCH_UNVERIFIED, "this run is not the run the dispatcher recorded launching");
  }
  const { owner, repo } = runtime.repository();
  const { readWorkflowRun, verifyLaunchedRun } = require("./work_queue_dispatcher.cjs");
  const run = await readWorkflowRun(runtime.github("queue"), owner, repo, runID);
  verifyLaunchedRun(run, { owner, repo, runID, workflow: dispatch.workflow, revision: dispatch.launch.revision });
  if (runtime.env.GITHUB_SHA !== dispatch.launch.revision) {
    throw queueError(LAUNCH_UNVERIFIED, "this job is not running the revision the dispatcher launched");
  }
}

/**
 * An assignment with members in Go struct order (protocol.Assignment).
 * @param {WireRecord} assignment
 * @returns {WireRecord}
 */
function assignmentDocument(assignment) {
  return {
    dispatch_id: assignment.dispatch_id,
    claims: assignment.claims.map((/** @type {WireRecord} */ claim) => ({
      handle: claim.handle,
      claim_id: claim.claim_id,
      work_id: claim.work_id,
      work: claim.work,
      result_refs: claim.result_refs.map((/** @type {WireRecord} */ ref) => ({ work_id: ref.work_id, result_commit_id: ref.result_commit_id, descriptor: ref.descriptor })),
      ...(claim.continuation ? { continuation: { route: claim.continuation.route, message: claim.continuation.message, remaining: claim.continuation.remaining } } : {}),
      ...(claim.steering ? { steering: claim.steering.map((/** @type {WireRecord} */ entry) => ({ comment_id: entry.comment_id, message: entry.message })) } : {}),
    })),
  };
}

/**
 * The --visible-work-ids-file JSON array of Work IDs.
 * @param {string} file
 * @returns {string[]}
 */
function readVisibleWorkIDs(file) {
  let ids;
  try {
    ids = JSON.parse(fs.readFileSync(file, "utf8"));
  } catch (error) {
    if (/** @type {NodeJS.ErrnoException} */ error.code) {
      throw error;
    }
  }
  if (!Array.isArray(ids) || !ids.every(id => typeof id === "string")) {
    throw plainError("work queue snapshot visibility is invalid");
  }
  return ids;
}

/**
 * Writes the snapshot read-only (mode 0444).
 * @param {string} file
 * @param {string} encoded
 */
function writeSnapshotFile(file, encoded) {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  if (fs.existsSync(file)) {
    fs.chmodSync(file, 0o644);
  }
  fs.writeFileSync(file, encoded, { mode: 0o444 });
  fs.chmodSync(file, 0o444);
}

/**
 * main("snapshot"): binds a worker's Dispatch and writes the activation snapshot.
 * @param {any} runtime
 * @param {{requireAssignment?: boolean, visibleWorkIdsFile?: string}} [options]
 */
async function runSnapshotStep(runtime, { requireAssignment = false, visibleWorkIdsFile = "" } = {}) {
  const outputPath = snapshotPath(runtime.env);
  const resolved = runtime.role({ role: runtime.env.GH_AW_WORK_QUEUE_ROLE, requireAssignment });
  const queue = runtime.queue(resolved.role);
  let { head, state } = await queue.read();
  /** @type {WireRecord | null} */
  let worker = null;
  let settled = false;
  if (resolved.role === "worker") {
    const dispatchId = resolved.assignment.dispatch_id;
    const dispatch = state.dispatches[dispatchId];
    if (!dispatch) {
      throw queueError("work_queue_assignment_unknown", `Dispatch ${dispatchId} is not in the work queue ledger`);
    }
    if (dispatch.state === "reserved") {
      throw queueError(LAUNCH_UNVERIFIED, `Dispatch ${dispatchId} has no recorded launch; this run cannot bind it`);
    }
    let assignment;
    if (openClaim(state, dispatch)) {
      await verifyRunProvenance(runtime, dispatch);
      if (!runtime.staged()) {
        const published = await queue.bind(dispatchId, { run_id: runtime.runID(), run_attempt: runtime.runAttempt() });
        ({ head, state, assignment } = published);
      }
    }
    assignment ??= assignmentForDispatch(state, dispatchId);
    settled = assignment.claims.length === 0;
    if (settled) {
      runtime.core.info(`Work queue activation: assignment already settled for ${dispatchId}`);
    } else {
      worker = assignmentDocument(assignment);
      runtime.core.info(`Work queue activation: ${assignment.claims.length} Claim(s) of ${dispatchId} bound to run ${runtime.env.GITHUB_RUN_ID ?? ""}`);
    }
  } else {
    runtime.core.info(`Work queue activation: ${resolved.role} snapshot at ${head || "an empty queue"}`);
  }
  const log = serializeLedger(state);
  const origin = runtime.actor(resolved.role);
  /** @type {Record<string, unknown>} */
  const snapshot = { version: 6, sha: head || null, transactionLog: log, origin, role: resolved.role, worker };
  if (visibleWorkIdsFile) {
    snapshot.visible_work_ids = readVisibleWorkIDs(visibleWorkIdsFile);
  }
  const encoded = `${JSON.stringify(snapshot)}\n`;
  if (Buffer.byteLength(encoded, "utf8") > LIMITS.snapshotParseBytes) {
    throw plainError(SNAPSHOT_TOO_LARGE);
  }
  writeSnapshotFile(outputPath, encoded);
  runtime.core.setOutput("work_queue_origin", canonicalValue(origin));
  runtime.core.setOutput("work_queue_assignment_settled", String(settled));
}

module.exports = { snapshotPath, parseSnapshotEnvelope, loadActivationSnapshot, serializeLedger, runSnapshotStep };
