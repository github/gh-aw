// @ts-check
"use strict";

// Dispatch selection: turn order, pool occupancy and the dispatch_next plan;
// worker assignments. Mirrors pkg/workqueue/protocol/selection.go.

const { queueError, genericValue, sha256Text } = require("./work_queue_codec.cjs");
const { closed, identity, plainObject } = require("./work_queue_validate.cjs");
const { openClaim } = require("./work_queue_projection.cjs");
const { dependencyStatus, resultReferences } = require("./work_queue_graph.cjs");
const { REQUEST_KIND_TABLE, validateDispatchNextParameters } = require("./work_queue_request.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 */

/**
 * Orders Work by causal admission position.
 * @param {{commit: number, operation: number}} a
 * @param {{commit: number, operation: number}} b
 * @returns {number}
 */
function fifoCompare(a, b) {
  if (a.commit !== b.commit) {
    return a.commit - b.commit;
  }
  return a.operation - b.operation;
}

/**
 * Deterministic Claim/Dispatch identities: one Claim per Dispatch.
 * @param {string} requestId
 * @param {string} workId
 * @returns {{claimId: string, dispatchId: string, handle: string}}
 */
function claimIdentity(requestId, workId) {
  const seed = sha256Text(`${requestId}\n${workId}`);
  return { claimId: `c_${seed}_1`, dispatchId: `d_${seed}_1`, handle: "h1" };
}

/**
 * The pool's ready available Work in dispatch order: by turn (the best
 * priority-then-FIFO place among the Work and the available Work waiting on
 * it), then priority ascending, then causal FIFO.
 * @param {Projection} state
 * @param {string} pool
 * @returns {WireRecord[]}
 */
function eligibleWork(state, pool) {
  return eligibleForProfiles(state, pool, null);
}

/**
 * eligibleWork restricted to routed worker profiles; null admits every profile.
 * @param {Projection} state
 * @param {string} pool
 * @param {Record<string, unknown> | null} profiles
 * @returns {WireRecord[]}
 */
function eligibleForProfiles(state, pool, profiles) {
  const { available, turns } = dispatchTurns(state, pool);
  return available.filter(work => (!profiles || Object.hasOwn(profiles, work.worker_profile)) && dependencyStatus(state, work).ready).sort((a, b) => turns[a.work_id] - turns[b.work_id]);
}

/**
 * The pool's available Work by priority then causal FIFO, and each one's turn:
 * the rank in that order of the first Work that is it or waits on it through a
 * chain of available Work.
 * @param {Projection} state
 * @param {string} pool
 * @returns {{available: WireRecord[], turns: Record<string, number>}}
 */
function dispatchTurns(state, pool) {
  const available = Object.values(state.works)
    .filter(work => work.pool === pool && work.state === "available")
    .sort((a, b) => a.priority - b.priority || fifoCompare(a.position, b.position));
  /** @type {Record<string, number>} */
  const turns = Object.create(null);
  /**
   * @param {WireRecord} work
   * @param {number} turn
   */
  const lend = (work, turn) => {
    if (Object.hasOwn(turns, work.work_id)) {
      return;
    }
    turns[work.work_id] = turn;
    for (const edge of work.depends_on || []) {
      if (edge.kind !== "work") {
        continue;
      }
      const blocker = Object.hasOwn(state.works, edge.work_id) ? state.works[edge.work_id] : null;
      if (blocker && blocker.state === "available") {
        lend(blocker, turn);
      }
    }
  };
  available.forEach((work, turn) => lend(work, turn));
  return { available, turns };
}

/**
 * The pool's open Claims: each holds exactly one non-closed Dispatch, so this
 * is also the pool's occupied slots.
 * @param {Projection} state
 * @param {string} pool
 * @returns {number}
 */
function poolOccupancy(state, pool) {
  let occupied = 0;
  for (const claim of Object.values(state.claims)) {
    if (claim.state === "open" && state.works[claim.work_id].pool === pool) {
      occupied++;
    }
  }
  return occupied;
}

/**
 * Whether the pool holds any available Work, eligible or not.
 * @param {Projection} state
 * @param {string} pool
 * @returns {boolean}
 */
function hasAvailableWork(state, pool) {
  return Object.values(state.works).some(work => work.pool === pool && work.state === "available");
}

/**
 * The wire form of typed dispatch_next parameters: absent fields take their zero value.
 * @param {WireRecord} parameters
 * @returns {WireRecord}
 */
function dispatchParametersRecord(parameters) {
  const profiles = parameters.profiles;
  /** @type {Record<string, {workflow: string}> | null} */
  let typedProfiles = null;
  if (plainObject(profiles)) {
    /** @type {Record<string, {workflow: string}>} */
    const built = Object.create(null);
    for (const [name, profile] of Object.entries(profiles)) {
      built[name] = { workflow: (profile && profile.workflow) ?? "" };
    }
    typedProfiles = built;
  }
  return {
    pool: parameters.pool ?? "",
    max_claims: parameters.max_claims ?? 0,
    max_dispatches: parameters.max_dispatches ?? 0,
    concurrency: parameters.concurrency ?? 0,
    profiles: typedProfiles,
  };
}

/**
 * Plans the Claims of one dispatch_next request without mutating state.
 * @param {Projection} state
 * @param {WireRecord} parameters DispatchParameters
 * @param {string} requestId
 * @returns {{operations: WireRecord[], dispatches: string[], reason: string}}
 */
function planDispatch(state, parameters, requestId) {
  const typed = dispatchParametersRecord(parameters);
  const record = closed(genericValue(typed), REQUEST_KIND_TABLE.dispatch_next.parameters, null, "dispatch_next parameters", "request_invalid");
  validateDispatchNextParameters(record, false);
  identity(requestId, "request ID");
  const limit = Math.min(typed.max_claims, typed.max_dispatches);
  let dispatches = poolOccupancy(state, typed.pool);
  const eligible = eligibleForProfiles(state, typed.pool, typed.profiles);
  /** @type {{operations: WireRecord[], dispatches: string[], reason: string}} */
  const decision = { operations: [], dispatches: [], reason: "" };
  if (eligible.length > 0) {
    decision.reason = "prefix_complete";
  } else if (hasAvailableWork(state, typed.pool)) {
    decision.reason = "no_eligible_work";
  } else {
    decision.reason = "no_work";
  }
  for (const work of eligible) {
    if (dispatches >= typed.concurrency) {
      decision.reason = "capacity_blocked";
      break;
    }
    if (decision.operations.length >= limit) {
      decision.reason = "claim_budget_reached";
      break;
    }
    const { claimId, dispatchId, handle } = claimIdentity(requestId, work.work_id);
    decision.operations.push({ kind: "Claim", work_id: work.work_id, claim_id: claimId, dispatch_id: dispatchId, handle });
    decision.dispatches.push(dispatchId);
    dispatches++;
  }
  return decision;
}

/**
 * The worker's view of a Dispatch: its open Claims with payloads and
 * predecessor effects.
 * @param {Projection} state
 * @param {string} dispatchId
 * @returns {WireRecord}
 */
function assignmentForDispatch(state, dispatchId) {
  const dispatch = state.dispatches[dispatchId];
  if (!dispatch) {
    throw queueError("dispatch_missing", "requested Dispatch does not exist");
  }
  return assignmentOnly(state, dispatch);
}

/**
 * @param {Projection} state
 * @param {WireRecord} dispatch
 * @returns {WireRecord}
 */
function assignmentOnly(state, dispatch) {
  /** @type {WireRecord} */
  const assignment = { dispatch_id: dispatch.dispatch_id, claims: [] };
  const claim = openClaim(state, dispatch);
  if (!claim) {
    return assignment;
  }
  const work = state.works[claim.work_id];
  const refs = resultReferences(state, work);
  /** @type {WireRecord} */
  const entry = { handle: claim.handle, claim_id: claim.claim_id, work_id: work.work_id, work: work.payload, result_refs: refs };
  if (work.continuation) {
    entry.continuation = work.continuation;
  }
  if (work.steering && work.steering.length > 0) {
    entry.steering = work.steering;
  }
  assignment.claims.push(entry);
  return assignment;
}

module.exports = {
  fifoCompare,
  claimIdentity,
  eligibleWork,
  eligibleForProfiles,
  dispatchTurns,
  poolOccupancy,
  hasAvailableWork,
  dispatchParametersRecord,
  planDispatch,
  assignmentForDispatch,
  assignmentOnly,
};
