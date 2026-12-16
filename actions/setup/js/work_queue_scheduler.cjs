// @ts-check
"use strict";
const log = require("./work_queue_control_errors.cjs").createWorkQueueLogger("scheduler");

const { createHash } = require("node:crypto");
const { closed, fields, identity, integer, queueError } = require("./strict_json.cjs");
const { OPERATIONS_PER_COMMIT } = require("./work_queue_limits.cjs");
const { dependencyStatus, hasFailedDependency, resultReferences } = require("./work_queue_graph.cjs");
const { openClaim } = require("./work_queue_replay.cjs");

const DISPATCH_PARAMETERS = fields("dispatch_next.parameters");

function fifoCompare(a, b) {
  return a.position.commit - b.position.commit || a.position.operation - b.position.operation;
}

function validateDispatchParameters(parameters) {
  closed(parameters, ...DISPATCH_PARAMETERS, "dispatch_next parameters", "request_invalid");
  identity(parameters.pool, "pool");
  integer(parameters.max_claims, 1, OPERATIONS_PER_COMMIT, "max_claims");
  integer(parameters.max_dispatches, 1, OPERATIONS_PER_COMMIT, "max_dispatches");
  integer(parameters.concurrency, 1, 4096, "concurrency");
  if (!parameters.profiles || typeof parameters.profiles !== "object" || Array.isArray(parameters.profiles)) throw queueError("request_invalid", "dispatch_next requires worker profiles");
}

/** Deterministic Claim/Dispatch identities: one Claim per Dispatch. */
function claimIdentity(requestId, workId) {
  const seed = createHash("sha256").update(`${requestId}\n${workId}`, "utf8").digest("hex");
  return { claim_id: `c_${seed}_1`, dispatch_id: `d_${seed}_1`, handle: "h1" };
}

/**
 * Eligible Work of a pool in dispatch order: priority ascending, then causal FIFO.
 * @param {any} state
 * @param {string} pool
 * @param {Record<string, unknown>} [profiles] only Work routed to one of these profiles
 */
function eligibleWork(state, pool, profiles = undefined) {
  const eligible = [];
  for (const work of state.works.values()) {
    if (work.pool !== pool || work.state !== "available") continue;
    if (profiles && !Object.hasOwn(profiles, work.worker_profile)) continue;
    if (!dependencyStatus(state, work).ready) continue;
    eligible.push(work);
  }
  return eligible.sort((a, b) => a.priority - b.priority || fifoCompare(a, b));
}

/** Open Claims of one pool. Each open Claim holds exactly one non-closed Dispatch. */
function poolOccupancy(state, pool) {
  let occupied = 0;
  for (const claim of state.claims.values()) if (claim.state === "open" && state.works.get(claim.work_id).pool === pool) occupied++;
  return occupied;
}

/** Whether the pool holds any available Work, eligible or not; stops at the first. */
function hasAvailableWork(state, pool) {
  for (const work of state.works.values()) if (work.pool === pool && work.state === "available") return true;
  return false;
}

/**
 * Garbage of one pool at `now` (ms): available Work past its deadline, then available Work with a
 * cancelled Work predecessor, counting earlier dependency cancellations in this plan.
 * Expired Work is not a failed predecessor until its cancellation is committed.
 * @param {any} state
 * @param {string} pool
 * @param {number} now
 * @param {Set<string>} [candidates] only these Work IDs may be included in the plan
 * @returns {{expired: string[], unreachable: string[]}} Work IDs
 */
function garbageWork(state, pool, now, candidates = undefined) {
  const available = [...state.works.values()].filter(work => work.pool === pool && work.state === "available" && (!candidates || candidates.has(work.work_id))).sort(fifoCompare);
  /** @type {string[]} */
  const expired = [];
  for (const work of available) {
    if (work.deadline !== undefined && now >= work.admitted_at + work.deadline * 60000) expired.push(work.work_id);
  }
  const expiredIds = new Set(expired);
  const dead = new Set();
  /** @type {string[]} */
  const unreachable = [];
  let added = true;
  while (added) {
    added = false;
    for (const work of available) {
      if (expiredIds.has(work.work_id) || dead.has(work.work_id)) continue;
      const failed = hasFailedDependency(state, work) || work.depends_on.some(edge => edge.kind === "work" && dead.has(edge.work_id));
      if (!failed) continue;
      unreachable.push(work.work_id);
      dead.add(work.work_id);
      added = true;
    }
  }
  return { expired, unreachable };
}

/**
 * Plan the Claims of one dispatch_next request. Pure: the projection is never mutated.
 * @param {any} state
 * @param {{pool: string, max_claims: number, max_dispatches: number, concurrency: number, profiles: Record<string, {workflow: string}>}} parameters
 * @param {string} requestId
 * @returns {{operations: Array<{kind: "Claim", work_id: string, claim_id: string, dispatch_id: string, handle: string}>, dispatches: string[], reason: string}}
 */
function planDispatch(state, parameters, requestId) {
  validateDispatchParameters(parameters);
  identity(requestId, "request ID");
  const { pool, concurrency } = parameters;
  const limit = Math.min(parameters.max_claims, parameters.max_dispatches);
  let occupied = poolOccupancy(state, pool);
  const eligible = eligibleWork(state, pool, parameters.profiles);
  /** @type {Array<{kind: "Claim", work_id: string, claim_id: string, dispatch_id: string, handle: string}>} */
  const operations = [];
  let reason = eligible.length ? "prefix_complete" : hasAvailableWork(state, pool) ? "no_eligible_work" : "no_work";
  for (const work of eligible) {
    if (occupied >= concurrency) {
      reason = "capacity_blocked";
      break;
    }
    if (operations.length >= limit) {
      reason = "claim_budget_reached";
      break;
    }
    operations.push({ kind: "Claim", work_id: work.work_id, ...claimIdentity(requestId, work.work_id) });
    occupied++;
  }
  log.debug("dispatch.plan.complete", { claims: operations.length, eligible: eligible.length, reason });
  return { operations, dispatches: operations.map(operation => operation.dispatch_id), reason };
}

/**
 * The worker's view of a Dispatch: its open Claim, if any, with payload and predecessor effects.
 * @returns {{dispatch_id: string, claims: Array<{handle: string, claim_id: string, work_id: string, work: object, result_refs: Array<{work_id: string, result_commit_id: string, descriptor: unknown}>, continuation?: {route: string, message: string, remaining: number}, steering?: Array<{comment_id: string, message: string}>}>}}
 */
function assignmentForDispatch(state, dispatchId) {
  const dispatch = state.dispatches.get(dispatchId);
  if (!dispatch) throw queueError("dispatch_missing", "requested Dispatch does not exist");
  const claim = openClaim(state, dispatch);
  if (!claim) return { dispatch_id: dispatch.dispatch_id, claims: [] };
  const work = state.works.get(claim.work_id);
  // Maintainer steering recorded on the Work's Issue reaches the next attempt beside its payload.
  const member = {
    handle: claim.handle,
    claim_id: claim.claim_id,
    work_id: work.work_id,
    work: structuredClone(work.payload),
    result_refs: structuredClone(resultReferences(state, work)),
    ...(work.steering ? { steering: structuredClone(work.steering) } : {}),
  };
  // A continuation's remaining-work context travels beside, never inside, its payload.
  return { dispatch_id: dispatch.dispatch_id, claims: [work.continuation ? { ...member, continuation: structuredClone(work.continuation) } : member] };
}

module.exports = { assignmentForDispatch, claimIdentity, eligibleWork, fifoCompare, garbageWork, planDispatch, validateDispatchParameters };
