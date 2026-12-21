// @ts-check
"use strict";

// High-level operations of the work queue on one queue branch. Each operation
// publishes one request kind with the planner of work_queue_plan.cjs; the
// planners mirror pkg/workqueue/protocol/plan.go.

const { isUtf8 } = require("node:buffer");
const { LIMITS } = require("./work_queue_schema.cjs");
const { queueError, plainError, canonicalGeneric, canonicalValue, decodeStrict, genericValue, marshalJSON } = require("./work_queue_codec.cjs");
const { openClaim, dispatchOrder } = require("./work_queue_projection.cjs");
const { validateWorkValue, continuationChild } = require("./work_queue_graph.cjs");
const { dispatchParametersRecord, assignmentForDispatch } = require("./work_queue_selection.cjs");
const { garbageWork } = require("./work_queue_garbage.cjs");
const {
  placedByBlocker,
  placeBlockedWork,
  buildWork,
  submitOperations,
  cancelOperations,
  planDispatchWithObservations,
  launchOperations,
  bindOperations,
  finishOperations,
  releaseOperations,
  garbageOperations,
} = require("./work_queue_plan.cjs");
const { createQueueStore } = require("./work_queue_store.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {import("./work_queue_plan.cjs").MaxAttempts} MaxAttempts
 * @typedef {import("./work_queue_plan.cjs").NewWorkRequest} NewWorkRequest
 * @typedef {import("./work_queue_store.cjs").LedgerStore} LedgerStore
 * @typedef {import("./work_queue_store.cjs").Publication} Publication
 * @typedef {import("./work_queue_store.cjs").OperationsFor} OperationsFor
 * @typedef {{outcome: string, effects?: unknown[] | null, note?: string, continuation?: WireRecord | null}} FinishRequest
 * @typedef {{actor?: WireRecord}} CallOptions
 */

/** Bounds operator-supplied payloads and graphs. */
const MAX_INPUT_JSON_BYTES = 4 * 1024 * 1024;
/** The code of a run that is not the dispatcher's recorded launch. */
const LAUNCH_UNVERIFIED = "work_queue_launch_unverified";

/**
 * Applies the operator input bounds: size first, then well-formed UTF-8.
 * @param {Buffer} data
 * @param {string} invalidCode
 */
function boundedInput(data, invalidCode) {
  if (data.length > MAX_INPUT_JSON_BYTES) {
    throw queueError("resource_limit", `input exceeds ${MAX_INPUT_JSON_BYTES} bytes`);
  }
  if (!isUtf8(data)) {
    throw queueError(invalidCode, "input must be valid UTF-8");
  }
}

/**
 * The JSON bytes of a payload: bytes or text as given, a value encoded.
 * @param {unknown} payload
 * @returns {Buffer}
 */
function payloadBytes(payload) {
  if (Buffer.isBuffer(payload)) {
    return payload;
  }
  if (payload instanceof Uint8Array) {
    return Buffer.from(payload.buffer, payload.byteOffset, payload.byteLength);
  }
  if (typeof payload === "string") {
    return Buffer.from(payload, "utf8");
  }
  return Buffer.from(marshalJSON(payload === undefined ? null : payload), "utf8");
}

/**
 * The Dispatches a dispatch_next commit reserved: one per Claim, in Decision order.
 * @param {WireRecord | null} commit
 * @returns {string[]}
 */
function mintedDispatches(commit) {
  if (!commit) {
    return [];
  }
  return commit.operations.filter(operation => operation && operation.kind === "Claim").map(operation => operation.dispatch_id);
}

/**
 * The wire form of a typed continuation request.
 * @param {WireRecord} continuation
 * @returns {WireRecord}
 */
function continuationRecord(continuation) {
  return { route: continuation.route ?? "", message: continuation.message ?? "", remaining: continuation.remaining ?? 0 };
}

/**
 * The planner of a finish request: the Dispatch's open Claim completes (with
 * an optional continuation successor) or fails.
 * @param {string} dispatchId
 * @param {FinishRequest} finish
 * @param {MaxAttempts} attempts
 * @param {number} pendingLimit
 * @returns {OperationsFor}
 */
function finishPlanner(dispatchId, finish, attempts, pendingLimit) {
  return state => {
    /** @type {import("./work_queue_plan.cjs").FinishIntent} */
    const intent = { completed: finish.outcome === "completed", effects: finish.effects ?? null, note: finish.note ?? "", pendingLimit };
    if (finish.continuation) {
      const dispatch = state.dispatches[dispatchId];
      const claim = dispatch ? openClaim(state, dispatch) : null;
      if (claim) {
        intent.successor = continuationChild(state.works[claim.work_id], continuationRecord(finish.continuation), null);
      }
    }
    return finishOperations(state, dispatchId, intent, attempts);
  };
}

/**
 * The judged run evidence of a Dispatch.
 * @param {WireRecord} dispatch
 * @returns {string}
 */
function runEvidence(dispatch) {
  return canonicalValue({ state: dispatch.state, run: dispatch.run ?? null, launch: dispatch.launch ?? null });
}

/**
 * Opens the queue of repository's branch as actor. Every operation publishes
 * one request under the bound actor; an `actor` in a call's options overrides
 * its members.
 * @param {{
 *   store: LedgerStore,
 *   repository: string,
 *   branch?: string,
 *   actor: WireRecord,
 *   attempts?: MaxAttempts,
 *   pendingLimit?: number,
 *   now?: () => number,
 *   onPublished?: (publication: Publication) => void | Promise<void>,
 *   observe?: import("./work_queue_store.cjs").Observe,
 *   info?: (line: string) => void,
 *   debug?: (line: string) => void,
 * }} options
 */
function openQueue({ store, repository, branch, actor, attempts = { default: 3, pools: {} }, pendingLimit = LIMITS.maxPendingWork, now = Date.now, onPublished, observe, info, debug = () => {} }) {
  const queueStore = createQueueStore({ store, repository, branch, now, onPublished, observe, info });

  /**
   * @param {CallOptions | undefined} options
   * @returns {WireRecord}
   */
  function actorFor(options) {
    return options && options.actor ? { ...actor, ...options.actor } : actor;
  }

  /**
   * The replayed queue.
   * @returns {Promise<{head: string, state: Projection}>}
   */
  async function read() {
    const { head, state } = await queueStore.read();
    return { head, state };
  }

  /**
   * Publishes complete Work operations; Work already in the ledger is skipped.
   * @param {WireRecord} as
   * @param {unknown[]} works
   * @returns {Promise<Publication>}
   */
  async function submitValues(as, works) {
    if (works.length === 0 || works.length > LIMITS.operationsPerCommit) {
      throw queueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations");
    }
    /** @type {string[]} */
    const workIds = [];
    const operations = [];
    for (const value of works) {
      const node = validateWorkValue(value);
      if (typeof node.work_id !== "string") {
        throw plainError("work_id_invalid");
      }
      workIds.push(node.work_id);
      operations.push(decodeStrict(canonicalGeneric(value)));
    }
    const publication = await queueStore.publish(as, "submit", { work_ids: workIds }, state => submitOperations(state, workIds, operations));
    return { ...publication, work_ids: workIds };
  }

  /**
   * Publishes one independent Work built from a JSON payload.
   * @param {NewWorkRequest} request
   * @param {CallOptions} [options]
   * @returns {Promise<Publication>}
   */
  async function submitWork(request, options) {
    const payload = payloadBytes(request.payload);
    boundedInput(payload, "request_invalid");
    /** @type {NewWorkRequest} */
    let placed = { ...request, payload };
    if (placedByBlocker(placed)) {
      placed = placeBlockedWork((await queueStore.read()).state, placed);
    }
    const work = buildWork(placed);
    return submitValues(actorFor(options), [genericValue(work)]);
  }

  /**
   * Publishes 1..256 complete Work operations.
   * @param {unknown} works
   * @param {CallOptions} [options]
   * @returns {Promise<Publication>}
   */
  async function submit(works, options) {
    const data = Buffer.from(marshalJSON(works === undefined ? null : works), "utf8");
    boundedInput(data, "graph_invalid");
    const nodes = decodeStrict(data);
    if (!Array.isArray(nodes)) {
      throw queueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations");
    }
    return submitValues(actorFor(options), nodes);
  }

  /**
   * Claims the next Work of a pool, committing changed Observations first.
   * @param {WireRecord} parameters DispatchParameters
   * @param {WireRecord[]} [observations]
   * @param {CallOptions} [options]
   * @returns {Promise<Publication & {dispatches: string[]}>}
   */
  async function dispatchNext(parameters, observations = [], options) {
    const publication = await queueStore.publish(actorFor(options), "dispatch_next", dispatchParametersRecord(parameters), (state, request) => planDispatchWithObservations(state, parameters, request.id, observations));
    return { ...publication, dispatches: mintedDispatches(publication.commit) };
  }

  /**
   * Records the launch of a reserved Dispatch: its started run, or for null a
   * failed launch (released).
   * @param {string} dispatchId
   * @param {{run_id: string, revision: string} | null} launch
   * @param {CallOptions} [options]
   * @returns {Promise<Publication>}
   */
  async function launch(dispatchId, launch, options) {
    const record = launch ? { run_id: launch.run_id ?? "", revision: launch.revision ?? "" } : null;
    return queueStore.publish(actorFor(options), "launch", { dispatch_id: dispatchId }, state => launchOperations(state, dispatchId, record, attempts));
  }

  /**
   * Binds a launched Dispatch to this worker run and returns its assignment.
   * @param {string} dispatchId
   * @param {{run_id: string, run_attempt: number}} run
   * @param {CallOptions} [options]
   * @returns {Promise<Publication & {assignment: WireRecord}>}
   */
  async function bind(dispatchId, run, options) {
    const { state } = await queueStore.read();
    const dispatch = state.dispatches[dispatchId];
    if (!dispatch) {
      throw queueError("work_queue_assignment_unknown", `Dispatch ${dispatchId} is not in the work queue ledger`);
    }
    if (dispatch.state === "reserved") {
      throw queueError(LAUNCH_UNVERIFIED, `Dispatch ${dispatchId} has no recorded launch; this run cannot bind it`);
    }
    if (openClaim(state, dispatch) && (!dispatch.launch || dispatch.launch.run_id !== run.run_id)) {
      throw queueError(LAUNCH_UNVERIFIED, "this run is not the run the dispatcher recorded launching");
    }
    const binding = { run_id: run.run_id, run_attempt: run.run_attempt };
    const publication = await queueStore.publish(actorFor(options), "bind", { dispatch_id: dispatchId }, current => bindOperations(current, dispatchId, binding));
    return { ...publication, assignment: assignmentForDispatch(publication.state, dispatchId) };
  }

  /**
   * Settles the Dispatch's open Claim: completed (optionally admitting a
   * continuation successor) or failed.
   * @param {string} dispatchId
   * @param {FinishRequest} finish
   * @param {CallOptions} [options]
   * @returns {Promise<Publication>}
   */
  async function finish(dispatchId, finish, options) {
    if (!finish || (finish.outcome !== "completed" && finish.outcome !== "failed")) {
      throw queueError("request_invalid", "finish outcome must be completed or failed");
    }
    return queueStore.publish(actorFor(options), "finish", { dispatch_id: dispatchId }, finishPlanner(dispatchId, finish, attempts, pendingLimit));
  }

  /**
   * Releases one Dispatch, cancelling Work whose attempts are exhausted.
   * @param {string} dispatchId
   * @param {string} reason
   * @param {CallOptions} [options]
   * @returns {Promise<Publication>}
   */
  async function release(dispatchId, reason, options) {
    return queueStore.publish(actorFor(options), "release", { dispatch_id: dispatchId, reason }, state => {
      if (!state.dispatches[dispatchId]) {
        throw queueError("dispatch_missing", `unknown dispatch ${JSON.stringify(dispatchId)}`);
      }
      return releaseOperations(state, dispatchId, reason, attempts);
    });
  }

  /**
   * Cancels Work as operator; availableOnly skips Work that is absent or not available.
   * @param {string[] | null} workIds
   * @param {string} reason
   * @param {CallOptions & {availableOnly?: boolean}} [options]
   * @returns {Promise<Publication>}
   */
  async function cancelWork(workIds, reason, options = {}) {
    const ids = workIds || [];
    const availableOnly = options.availableOnly ?? false;
    return queueStore.publish(actorFor(options), "cancel_work", { work_ids: ids, reason }, state => cancelOperations(state, ids, reason, availableOnly));
  }

  /**
   * Cancels expired and unreachable available Work of pool at nowMs, in commits
   * of at most operationsPerCommit cancellations.
   * @param {string} pool
   * @param {number} nowMs
   * @param {CallOptions} [options]
   * @returns {Promise<{deadline_exceeded: number, dependency_failed: number}>}
   */
  async function collectGarbage(pool, nowMs, options) {
    const as = actorFor(options);
    let latest = (await queueStore.read()).state;
    const counts = { deadline_exceeded: 0, dependency_failed: 0 };
    /**
     * @param {string[]} workIds
     * @param {"deadline_exceeded" | "dependency_failed"} reason
     */
    const cancelBatch = async (workIds, reason) => {
      for (let offset = 0; offset < workIds.length; offset += LIMITS.operationsPerCommit) {
        const ids = workIds.slice(offset, offset + LIMITS.operationsPerCommit);
        const candidates = new Set(ids);
        const published = await queueStore.publish(as, "cancel_work", { work_ids: ids, reason }, state => garbageOperations(state, pool, nowMs, candidates, reason));
        latest = published.state;
        if (published.commit) {
          counts[reason] += published.commit.operations.length;
        }
      }
    };
    await cancelBatch(garbageWork(latest, pool, nowMs, null).expired, "deadline_exceeded");
    await cancelBatch(garbageWork(latest, pool, nowMs, null).unreachable, "dependency_failed");
    return counts;
  }

  /**
   * Releases a non-closed Dispatch as reconciler while stillApplies holds
   * (re-checked on every retry); replay cancels its open Claim with reason and
   * Work whose attempts are exhausted is cancelled in the same commit.
   * @param {string} dispatchId
   * @param {string} reason
   * @param {((state: Projection) => boolean) | null} [stillApplies]
   * @param {CallOptions} [options]
   * @returns {Promise<Publication>}
   */
  async function releaseAssignment(dispatchId, reason, stillApplies, options) {
    const reconciler = { ...actorFor(options), role: "reconciler" };
    return queueStore.publish(reconciler, "release", { dispatch_id: dispatchId, reason }, state => (stillApplies && !stillApplies(state) ? [] : releaseOperations(state, dispatchId, reason, attempts)));
  }

  /**
   * Maintenance as reconciler: releases every Dispatch with an open Claim whose
   * run runStatus judges gone ("run_terminal" or "run_missing"; "" keeps it),
   * while its run evidence is unchanged; then collects the garbage of each
   * pool and checkpoints a ledger longer than minimumLines (beforeCheckpoint
   * may defer it). A runStatus rejection or a failed release leaves that
   * Dispatch open and is listed in warnings.
   * @param {{
   *   runStatus: (dispatch: WireRecord) => Promise<string>,
   *   pools?: string[],
   *   nowMs?: number,
   *   minimumLines?: number,
   *   beforeCheckpoint?: import("./work_queue_store.cjs").BeforeCheckpoint,
   * }} request
   * @param {CallOptions} [options]
   * @returns {Promise<{released: number, cancelled: number, checkpointed: boolean, checkpoint: import("./work_queue_store.cjs").CheckpointResult, warnings: string[]}>}
   */
  async function maintain({ runStatus, pools = [], nowMs, minimumLines = LIMITS.checkpointAfterLines, beforeCheckpoint }, options) {
    const reconciler = { ...actorFor(options), role: "reconciler" };
    const { state } = await queueStore.read();
    /** @type {string[]} */
    const warnings = [];
    let released = 0;
    for (const dispatchId of dispatchOrder(state)) {
      const dispatch = state.dispatches[dispatchId];
      if (!openClaim(state, dispatch)) {
        continue;
      }
      const observed = runEvidence(dispatch);
      let reason;
      try {
        reason = await runStatus(dispatch);
      } catch (error) {
        debug(`Work queue maintenance: reading the judged run of dispatch ${dispatchId} failed: ${error instanceof Error ? error.message : String(error)}`);
        warnings.push(`Work queue maintenance could not read the judged run of dispatch ${dispatchId}; it stays open.`);
        continue;
      }
      if (!reason) {
        continue;
      }
      try {
        const published = await releaseAssignment(
          dispatchId,
          reason,
          current => {
            const latest = current.dispatches[dispatchId];
            return Boolean(latest && openClaim(current, latest) && runEvidence(latest) === observed);
          },
          { actor: reconciler }
        );
        if (published.committed) {
          released++;
        }
      } catch (error) {
        debug(`Work queue maintenance: releasing dispatch ${dispatchId} failed: ${error instanceof Error ? error.message : String(error)}`);
        warnings.push(`Work queue maintenance could not release dispatch ${dispatchId}.`);
      }
    }
    const cutoff = nowMs ?? now();
    let cancelled = 0;
    for (const pool of pools) {
      const counts = await collectGarbage(pool, cutoff, { actor: reconciler });
      cancelled += counts.deadline_exceeded + counts.dependency_failed;
    }
    const checkpoint = await queueStore.checkpoint(reconciler, minimumLines, beforeCheckpoint);
    return { released, cancelled, checkpointed: checkpoint.checkpointed, checkpoint, warnings };
  }

  return { queueStore, read, submitWork, submit, dispatchNext, launch, bind, finish, release, cancelWork, collectGarbage, releaseAssignment, maintain };
}

module.exports = { MAX_INPUT_JSON_BYTES, LAUNCH_UNVERIFIED, mintedDispatches, finishPlanner, runEvidence, openQueue };
