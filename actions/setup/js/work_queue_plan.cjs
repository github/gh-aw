// @ts-check
"use strict";

// Pure operation planners of the high-level queue operations. Mirrors
// pkg/workqueue/protocol/plan.go. Each planner returns the generic operations
// of one commit; an empty list commits nothing.

const { queueError, canonical, canonicalGeneric, canonicalValue, hashBytes } = require("./work_queue_codec.cjs");
const { cloneProjection, openClaim } = require("./work_queue_projection.cjs");
const { gateKey, newWork, approvalGate, pendingWork } = require("./work_queue_graph.cjs");
const { op } = require("./work_queue_request.cjs");
const { planDispatch } = require("./work_queue_selection.cjs");
const { garbageWork } = require("./work_queue_garbage.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {{default: number, pools?: Record<string, number> | null}} MaxAttempts
 * @typedef {{
 *   payload: Buffer | Uint8Array | string | Record<string, unknown>,
 *   graph_id?: string | null,
 *   node_key?: string,
 *   pool?: string,
 *   worker_profile?: string,
 *   priority?: number,
 *   blocked_by?: string[] | null,
 * }} NewWorkRequest
 * @typedef {{
 *   completed: boolean,
 *   effects?: unknown[] | null,
 *   note?: string,
 *   successor?: WireRecord | null,
 *   pendingLimit?: number,
 * }} FinishIntent
 */

/**
 * The attempt limit of pool: the pool's own limit, else the default (Go MaxAttempts.For).
 * @param {MaxAttempts} attempts
 * @param {string} pool
 * @returns {number}
 */
function maxAttemptsFor(attempts, pool) {
  if (attempts.pools && Object.hasOwn(attempts.pools, pool)) {
    return attempts.pools[pool];
  }
  return attempts.default;
}

/**
 * The JSON text of a payload: bytes or text as given, an object encoded canonically.
 * @param {NewWorkRequest["payload"]} payload
 * @returns {Buffer | Uint8Array | string}
 */
function payloadText(payload) {
  if (typeof payload === "string" || payload instanceof Uint8Array) {
    return payload;
  }
  return canonicalValue(payload);
}

/**
 * Whether request takes its placement from its first blocker: it lists
 * blockers and no graph (Go NewWorkRequest.PlacedByBlocker).
 * @param {NewWorkRequest} request
 * @returns {boolean}
 */
function placedByBlocker(request) {
  return (request.blocked_by ?? []).length > 0 && (request.graph_id ?? null) === null;
}

/**
 * Places a request that is placedByBlocker beside its first blocker in state:
 * that blocker's graph, its pool unless pool is set, and the canonical payload
 * digest as node key unless node_key is set.
 * @param {Projection} state
 * @param {NewWorkRequest} request
 * @returns {NewWorkRequest}
 */
function placeBlockedWork(state, request) {
  const payload = canonical(payloadText(request.payload));
  const id = request.blocked_by?.[0] ?? "";
  const blocker = Object.hasOwn(state.works, id) ? state.works[id] : null;
  if (!blocker) {
    throw queueError("dependency_invalid", `unknown blocker Work ${JSON.stringify(id)}`);
  }
  return {
    ...request,
    payload,
    graph_id: blocker.graph_id,
    pool: request.pool || blocker.pool,
    node_key: request.node_key || hashBytes(Buffer.from(payload, "utf8")),
  };
}

/**
 * Builds the Work operation of one independent Work; a null graph_id derives
 * the graph from the payload digest. Each blocked_by entry becomes a Work edge.
 * @param {NewWorkRequest} request
 * @returns {WireRecord}
 */
function buildWork(request) {
  const payload = canonical(payloadText(request.payload));
  const graphId = request.graph_id ?? hashBytes(Buffer.from(payload, "utf8"));
  const dependsOn = (request.blocked_by ?? []).map(id => ({ kind: "work", work_id: id }));
  return newWork(graphId, request.node_key ?? "", request.pool ?? "", request.worker_profile ?? "", request.priority ?? 0, payload, dependsOn);
}

/**
 * The Work operations whose Work is not in the ledger yet.
 * @param {Projection} state
 * @param {string[]} workIds
 * @param {any[]} operations
 * @returns {any[]}
 */
function submitOperations(state, workIds, operations) {
  return operations.filter((_, index) => !state.works[workIds[index]]);
}

/**
 * Cancels Work as operator. availableOnly skips Work that is absent or not
 * available instead of rejecting the request.
 * @param {Projection} state
 * @param {string[]} workIds
 * @param {string} reason
 * @param {boolean} availableOnly
 * @returns {any[]}
 */
function cancelOperations(state, workIds, reason, availableOnly) {
  const operations = [];
  for (const id of workIds) {
    const work = state.works[id];
    if (availableOnly) {
      if (!work || work.state !== "available") {
        continue;
      }
    } else {
      if (!work) {
        throw queueError("work_missing", `unknown Work ${JSON.stringify(id)}`);
      }
      if (work.state === "cancelled" && (work.cancellation_reason || "") === reason) {
        continue;
      }
      if (work.state === "claimed") {
        const claim = work.claim_id ? state.claims[work.claim_id] : undefined;
        const dispatchId = claim ? claim.dispatch_id : "";
        throw queueError("ownership_conflict", `Work ${id} is claimed; release dispatch ${dispatchId} first`);
      }
      if (work.state !== "available") {
        throw queueError("work_terminal", `Work ${id} is ${work.state}`);
      }
    }
    operations.push(op({ kind: "WorkCancellation", work_id: id, reason }));
  }
  return operations;
}

/**
 * The wire form of a typed Observation: omitempty fields with their zero value are absent.
 * @param {WireRecord} observation
 * @returns {WireRecord}
 */
function observationRecord(observation) {
  const resource = observation.resource ?? {};
  /** @type {WireRecord} */
  const record = {
    kind: observation.kind ?? "",
    observation_id: observation.observation_id ?? "",
    resource: {
      kind: resource.kind ?? "",
      host: resource.host ?? "",
      repository: resource.repository ?? "",
      repository_id: resource.repository_id ?? "",
      resource_id: resource.resource_id ?? "",
      number: resource.number ?? "",
    },
    condition: observation.condition ?? "",
    state: observation.state ?? "",
  };
  for (const field of ["state_reason", "merge_commit", "approved_by"]) {
    if (observation[field]) {
      record[field] = observation[field];
    }
  }
  if (observation.merged !== undefined && observation.merged !== null) {
    record.merged = observation.merged;
  }
  return record;
}

/**
 * Plans a dispatch_next commit: changed Observations, then the Claims planned
 * with them. A new ready approval grants one pinned successor, so it is
 * committed only with that Claim.
 * @param {Projection} state
 * @param {WireRecord} parameters DispatchParameters
 * @param {string} requestId
 * @param {WireRecord[]} observations ObservationOperations
 * @returns {any[]}
 */
function planDispatchWithObservations(state, parameters, requestId, observations) {
  const changed = [];
  for (const observation of (observations || []).map(observationRecord)) {
    const next = canonicalValue(observation);
    const key = gateKey(observation.resource, observation.condition);
    const current = Object.hasOwn(state.observations, key) ? canonicalValue(state.observations[key]) : "null";
    if (current !== next) {
      changed.push(observation);
    }
  }
  /** @param {WireRecord[]} overlay */
  const plan = overlay => {
    const observed = cloneProjection(state);
    for (const observation of overlay) {
      observed.observations[gateKey(observation.resource, observation.condition)] = observation;
    }
    return planDispatch(observed, parameters, requestId);
  };
  let decision = plan(changed);
  const granted = new Set();
  for (const claim of decision.operations) {
    const work = state.works[claim.work_id];
    const gate = work ? approvalGate(work) : null;
    if (gate) {
      granted.add(gateKey(gate.resource, gate.condition));
    }
  }
  const fresh = changed.filter(observation => observation.condition !== "approved" || observation.state !== "ready" || granted.has(gateKey(observation.resource, observation.condition)));
  if (fresh.length !== changed.length) {
    decision = plan(fresh);
  }
  return [...fresh.map(observation => op(observation)), ...decision.operations.map(claim => op(claim))];
}

/**
 * Records the launch of a reserved Dispatch: the started run, or for a failed
 * launch (null) its release. None unless the Dispatch is reserved.
 * @param {Projection} state
 * @param {string} dispatchId
 * @param {{run_id: string, revision: string} | null} launch
 * @param {MaxAttempts} attempts
 * @returns {any[]}
 */
function launchOperations(state, dispatchId, launch, attempts) {
  const current = state.dispatches[dispatchId];
  if (!current || current.state !== "reserved") {
    return [];
  }
  if (!launch) {
    return releaseOperations(state, dispatchId, "launch_failed", attempts);
  }
  return [op({ kind: "Dispatch", dispatch_id: dispatchId, state: "started", run_id: launch.run_id, revision: launch.revision })];
}

/**
 * Binds a Dispatch with an open Claim to this run attempt; none when it has no
 * open Claim or is already bound to this attempt.
 * @param {Projection} state
 * @param {string} dispatchId
 * @param {{run_id: string, run_attempt: number}} run
 * @returns {any[]}
 */
function bindOperations(state, dispatchId, run) {
  const dispatch = state.dispatches[dispatchId];
  if (!dispatch || !openClaim(state, dispatch)) {
    return [];
  }
  if (dispatch.state === "bound" && dispatch.run && dispatch.run.run_id === run.run_id && dispatch.run.run_attempt === run.run_attempt) {
    return [];
  }
  return [op({ kind: "Bound", dispatch_id: dispatchId, run_id: run.run_id, run_attempt: run.run_attempt })];
}

/**
 * Plans one finish commit for the Dispatch's open Claim: Completion for a
 * completed intent, else ClaimCancellation{worker_failed} (with the failure
 * note) plus the attempts rule; a successor adds one Work after the Completion.
 * @param {Projection} state
 * @param {string} dispatchId
 * @param {FinishIntent} intent
 * @param {MaxAttempts} attempts
 * @returns {any[]}
 */
function finishOperations(state, dispatchId, intent, attempts) {
  const dispatch = state.dispatches[dispatchId];
  if (!dispatch) {
    throw queueError("dispatch_missing", "the assigned Dispatch is not in the ledger");
  }
  const claim = openClaim(state, dispatch);
  if (!claim) {
    return [];
  }
  if (!intent.completed) {
    /** @type {WireRecord} */
    const cancellation = { kind: "ClaimCancellation", work_id: claim.work_id, claim_id: claim.claim_id, reason: "worker_failed" };
    if (intent.note) {
      cancellation.message = intent.note;
    }
    return [op(cancellation), ...exhaustedCancellation(state, claim, attempts)];
  }
  const effects = intent.effects || [];
  canonicalGeneric(effects);
  const completion = op({ kind: "Completion", work_id: claim.work_id, claim_id: claim.claim_id, dispatch_id: dispatchId, claim_handle: claim.handle, effects });
  if (!intent.successor) {
    return [completion];
  }
  const pool = state.works[claim.work_id].pool;
  let pending = 0;
  for (const work of Object.values(state.works)) {
    if (work.pool === pool && pendingWork(work.state)) {
      pending++;
    }
  }
  const pendingLimit = intent.pendingLimit ?? 0;
  if (pending > pendingLimit) {
    throw queueError("work_queue_pending_limit", `pool ${pool} would exceed its pending_limit of ${pendingLimit}`);
  }
  return [completion, op(intent.successor)];
}

/**
 * WorkCancellation{attempts_exhausted} for a cancelled Claim whose Work has
 * used its last attempt (the cancellation itself increments attempts), or none.
 * @param {Projection} state
 * @param {WireRecord} claim
 * @param {MaxAttempts} attempts
 * @returns {any[]}
 */
function exhaustedCancellation(state, claim, attempts) {
  const work = state.works[claim.work_id];
  if (work.attempts + 1 < maxAttemptsFor(attempts, work.pool)) {
    return [];
  }
  return [op({ kind: "WorkCancellation", work_id: work.work_id, reason: "attempts_exhausted", claim_id: claim.claim_id })];
}

/**
 * Releases a non-closed Dispatch: Release (replay cancels its open Claim) plus
 * the attempts rule for that Work. None when nothing is open.
 * @param {Projection} state
 * @param {string} dispatchId
 * @param {string} reason
 * @param {MaxAttempts} attempts
 * @returns {any[]}
 */
function releaseOperations(state, dispatchId, reason, attempts) {
  const dispatch = state.dispatches[dispatchId];
  if (!dispatch) {
    return [];
  }
  const claim = openClaim(state, dispatch);
  if (!claim) {
    return [];
  }
  return [op({ kind: "Release", dispatch_id: dispatchId, reason }), ...exhaustedCancellation(state, claim, attempts)];
}

/**
 * Cancels the candidate Work of pool that garbage collection selects for
 * reason: expired Work for deadline_exceeded, else unreachable Work.
 * @param {Projection} state
 * @param {string} pool
 * @param {number} now
 * @param {Set<string> | null | undefined} candidates
 * @param {string} reason
 * @returns {any[]}
 */
function garbageOperations(state, pool, now, candidates, reason) {
  const { expired, unreachable } = garbageWork(state, pool, now, candidates);
  const planned = reason === "deadline_exceeded" ? expired : unreachable;
  return planned.map(id => op({ kind: "WorkCancellation", work_id: id, reason }));
}

module.exports = {
  maxAttemptsFor,
  placedByBlocker,
  placeBlockedWork,
  buildWork,
  submitOperations,
  cancelOperations,
  observationRecord,
  planDispatchWithObservations,
  launchOperations,
  bindOperations,
  finishOperations,
  exhaustedCancellation,
  releaseOperations,
  garbageOperations,
};
