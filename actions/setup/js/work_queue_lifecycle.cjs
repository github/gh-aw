// @ts-check
"use strict";

// Replay transitions of the projection, one per operation kind. Mirrors
// pkg/workqueue/protocol/lifecycle.go.

const { LIMITS } = require("./work_queue_schema.cjs");
const { queueError } = require("./work_queue_codec.cjs");
const { emptyMap } = require("./work_queue_projection.cjs");
const { gateKey, issueKey, approvalGate, admissionIndex, admissionAdd, setWorkState, hasFailedDependency } = require("./work_queue_graph.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 */

/**
 * Applies one validated operation; a Checkpoint has no apply step because it
 * can only be the sole first line of the log.
 * @param {Projection} state
 * @param {string} kind
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 * @param {number} ordinal
 * @param {number} index
 */
function applyOperation(state, kind, operation, commit, ordinal, index) {
  const { OPERATION_KIND_TABLE } = require("./work_queue_operation.cjs");
  const apply = OPERATION_KIND_TABLE[kind].apply;
  if (!apply) {
    throw queueError("checkpoint_invalid", "a Checkpoint must be the sole first line of the log");
  }
  apply(state, operation, commit, ordinal, index);
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 * @param {number} ordinal
 * @param {number} index
 */
function applyWork(state, operation, commit, ordinal, index) {
  if (state.works[operation.work_id]) {
    return;
  }
  const record = { ...operation, state: "available", position: { commit: ordinal, operation: index }, attempts: 0, admitted_at: commit.at };
  state.works[operation.work_id] = record;
  state.work_creators[operation.work_id] = commit.actor;
  if (state.admission) {
    admissionAdd(state.admission, record);
  }
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 */
function applyObservation(state, operation) {
  state.observations[gateKey(operation.resource, operation.condition)] = operation;
}

/**
 * @param {Projection} state
 * @param {string} id
 * @returns {WireRecord}
 */
function requireWork(state, id) {
  const work = state.works[id];
  if (!work) {
    throw queueError("work_missing", "operation references missing Work");
  }
  return work;
}

/**
 * @param {Projection} state
 * @param {string} id
 * @returns {WireRecord}
 */
function requireClaim(state, id) {
  const claim = state.claims[id];
  if (!claim) {
    throw queueError("claim_missing", "operation references a missing Claim");
  }
  return claim;
}

/**
 * @param {Projection} state
 * @param {string} id
 * @returns {WireRecord}
 */
function requireDispatch(state, id) {
  const dispatch = state.dispatches[id];
  if (!dispatch) {
    throw queueError("dispatch_missing", "operation references a missing Dispatch");
  }
  return dispatch;
}

/**
 * Whether a worker actor is the run attempt bound to dispatch.
 * @param {WireRecord} dispatch
 * @param {WireRecord} actor
 * @returns {boolean}
 */
function boundToActor(dispatch, actor) {
  return dispatch.state === "bound" && (actor.workflow || "") === dispatch.workflow && (actor.run_id || "") === dispatch.run.run_id && (actor.run_attempt || 0) === dispatch.run.run_attempt;
}

/**
 * @param {Projection} state
 * @param {WireRecord} claim
 * @param {string} reason
 * @param {WireRecord} commit
 */
function cancelClaim(state, claim, reason, commit) {
  const work = state.works[claim.work_id];
  claim.state = "cancelled";
  claim.terminal_commit_id = commit.id;
  setOptional(claim, "cancellation_reason", reason);
  work.attempts++;
  delete work.claim_id;
  setWorkState(state, work, "available");
}

/**
 * Sets an omitempty string field: "" removes it.
 * @param {WireRecord} record
 * @param {string} key
 * @param {string | undefined} value
 */
function setOptional(record, key, value) {
  if (value) {
    record[key] = value;
  } else {
    delete record[key];
  }
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyClaim(state, operation, commit) {
  const work = requireWork(state, operation.work_id);
  if (work.state !== "available" || work.claim_id) {
    throw queueError("ownership_conflict", "only available Work can be claimed");
  }
  if (state.claims[operation.claim_id]) {
    throw queueError("claim_conflict", "Claim identity already exists");
  }
  const { decodeParameters } = require("./work_queue_request.cjs");
  const profiles = decodeParameters(commit.request).profiles || emptyMap();
  if (!Object.hasOwn(profiles, work.worker_profile)) {
    throw queueError("request_invalid", "dispatch_next parameters omit the Work's worker profile");
  }
  const profile = profiles[work.worker_profile];
  const approval = approvalGate(work);
  if (approval) {
    const observation = state.observations[gateKey(approval.resource, approval.condition)];
    if (!observation || observation.state !== "ready") {
      throw queueError("approval_required", "an issue-routed continuation needs its ready approval");
    }
  }
  if (state.dispatches[operation.dispatch_id]) {
    throw queueError("dispatch_state_conflict", "a Dispatch carries exactly one Claim");
  }
  // Maintenance judges a reserved Dispatch only by the state of the dispatcher attempt that reserved it.
  if (!commit.actor.run_id) {
    throw queueError("actor_unauthorized", "only a workflow run attempt can reserve a Dispatch");
  }
  const dispatch = {
    dispatch_id: operation.dispatch_id,
    request_id: commit.request.id,
    commit_id: commit.id,
    pool: work.pool,
    worker_profile: work.worker_profile,
    workflow: (profile && profile.workflow) || "",
    reserved_by: { run_id: commit.actor.run_id, run_attempt: commit.actor.run_attempt || 0 },
    state: "reserved",
    run: null,
    launch: null,
    claims: [operation.claim_id],
  };
  state.dispatches[dispatch.dispatch_id] = dispatch;
  state.dispatchOrder.push(dispatch.dispatch_id);
  state.claims[operation.claim_id] = {
    claim_id: operation.claim_id,
    work_id: work.work_id,
    dispatch_id: dispatch.dispatch_id,
    handle: operation.handle,
    state: "open",
    commit_id: commit.id,
    request_id: commit.request.id,
    attempt: work.attempts + 1,
  };
  work.claim_id = operation.claim_id;
  setWorkState(state, work, "claimed");
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyDispatch(state, operation, commit) {
  const dispatch = requireDispatch(state, operation.dispatch_id);
  if (dispatch.state !== "reserved") {
    throw queueError("dispatch_state_conflict", "only a reserved Dispatch can start");
  }
  if ((commit.actor.run_id || "") !== dispatch.reserved_by.run_id || (commit.actor.run_attempt || 0) !== dispatch.reserved_by.run_attempt) {
    throw queueError("actor_unauthorized", "only the dispatcher attempt that reserved a Dispatch records its launch");
  }
  dispatch.state = "started";
  dispatch.launch = { run_id: operation.run_id, revision: operation.revision };
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyBound(state, operation, commit) {
  const dispatch = requireDispatch(state, operation.dispatch_id);
  // A started or bound Dispatch still holds its open Claim: settling the Claim closes it.
  if (dispatch.state !== "started" && dispatch.state !== "bound") {
    throw queueError("dispatch_state_conflict", "only a started Dispatch with an open Claim can bind a run");
  }
  const actor = commit.actor;
  if ((actor.workflow || "") !== dispatch.workflow || (actor.run_id || "") !== operation.run_id || (actor.run_attempt || 0) !== operation.run_attempt) {
    throw queueError("run_binding_conflict", "a worker may bind only its own run of the dispatched workflow");
  }
  // Only the run the dispatcher recorded launching may receive the Dispatch's Claims.
  if (operation.run_id !== dispatch.launch.run_id) {
    throw queueError("run_binding_conflict", "a worker may bind only the run its dispatcher launched");
  }
  if (dispatch.state === "bound") {
    if (dispatch.run.run_id !== operation.run_id || operation.run_attempt < dispatch.run.run_attempt) {
      throw queueError("run_binding_conflict", "the Dispatch is bound to another run");
    }
    if (operation.run_attempt === dispatch.run.run_attempt) {
      return;
    }
  }
  dispatch.state = "bound";
  dispatch.run = { run_id: operation.run_id, run_attempt: operation.run_attempt };
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyCompletion(state, operation, commit) {
  const claim = requireClaim(state, operation.claim_id);
  if (claim.state !== "open") {
    throw queueError("claim_ineffective", "only an open Claim can complete");
  }
  const dispatch = state.dispatches[claim.dispatch_id];
  if (operation.work_id !== claim.work_id || operation.dispatch_id !== claim.dispatch_id || operation.claim_handle !== claim.handle || !boundToActor(dispatch, commit.actor)) {
    throw queueError("claim_scope_invalid", "Completion is outside the bound run's Claim scope");
  }
  const work = state.works[claim.work_id];
  claim.state = "completed";
  claim.terminal_commit_id = commit.id;
  claim.effects = operation.effects;
  work.effects = operation.effects;
  work.completion_id = commit.id;
  setWorkState(state, work, "completed");
  dispatch.state = "closed";
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyClaimCancellation(state, operation, commit) {
  const claim = requireClaim(state, operation.claim_id);
  if (claim.work_id !== operation.work_id) {
    throw queueError("claim_scope_invalid", "ClaimCancellation names another Work");
  }
  if (claim.state === "cancelled") {
    return;
  }
  if (claim.state !== "open") {
    throw queueError("claim_ineffective", "only an open Claim can be cancelled");
  }
  if ((state.works[claim.work_id].claim_id || "") !== claim.claim_id) {
    throw queueError("ownership_conflict", "Claim is not its Work's current owner");
  }
  const dispatch = state.dispatches[claim.dispatch_id];
  if (commit.actor.role === "worker" && !boundToActor(dispatch, commit.actor)) {
    throw queueError("claim_scope_invalid", "ClaimCancellation is outside the bound run's Claim scope");
  }
  cancelClaim(state, claim, operation.reason, commit);
  setOptional(claim, "cancellation_message", operation.message);
  dispatch.state = "closed";
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyWorkCancellation(state, operation, commit) {
  const work = requireWork(state, operation.work_id);
  switch (work.state) {
    case "completed":
      throw queueError("work_terminal", "completed Work cannot be cancelled");
    case "cancelled":
      if ((work.cancellation_reason || "") === operation.reason) {
        return;
      }
      throw queueError("work_terminal", "cancelled Work keeps its original reason");
    case "claimed":
      throw queueError("ownership_conflict", "release the Dispatch before cancelling claimed Work");
  }
  if (operation.claim_id) {
    const claim = state.claims[operation.claim_id];
    if (!claim || claim.work_id !== work.work_id || claim.state !== "cancelled") {
      throw queueError("claim_scope_invalid", "WorkCancellation must name this Work's cancelled Claim");
    }
  }
  switch (operation.reason) {
    case "deadline_exceeded": {
      const deadline = work.deadline || 0;
      if (deadline <= 0 || BigInt(commit.at) < BigInt(work.admitted_at) + BigInt(deadline) * 60000n) {
        throw queueError("request_invalid", "Work is not past its deadline");
      }
      break;
    }
    case "dependency_failed": {
      if (!hasFailedDependency(state, work)) {
        throw queueError("request_invalid", "Work has no cancelled predecessor");
      }
      break;
    }
  }
  setOptional(work, "cancellation_reason", operation.reason);
  work.cancellation_commit_id = commit.id;
  setWorkState(state, work, "cancelled");
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 * @param {WireRecord} commit
 */
function applyRelease(state, operation, commit) {
  const dispatch = requireDispatch(state, operation.dispatch_id);
  if (dispatch.state === "closed") {
    throw queueError("dispatch_state_conflict", "Dispatch is already closed");
  }
  cancelClaim(state, state.claims[dispatch.claims[0]], operation.reason, commit);
  dispatch.state = "closed";
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 */
function applyTrackerLink(state, operation) {
  const work = requireWork(state, operation.work_id);
  if (operation.claim_id) {
    const claim = state.claims[operation.claim_id];
    if (!claim || claim.work_id !== work.work_id) {
      throw queueError("claim_scope_invalid", "TrackerLink Claim belongs to another Work");
    }
  }
  const key = issueKey(operation.tracker);
  if (work.tracker) {
    if (issueKey(work.tracker) === key) {
      return;
    }
    throw queueError("tracker_binding_conflict", "Work already has a tracker");
  }
  const index = admissionIndex(state);
  const owner = index.trackers.get(key);
  if (owner !== undefined && owner !== work.work_id) {
    throw queueError("tracker_binding_conflict", "one Work per tracker");
  }
  work.tracker = { ...operation.tracker };
  index.trackers.set(key, work.work_id);
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 */
function applyTrackerUpdate(state, operation) {
  const work = requireWork(state, operation.work_id);
  let target = work;
  if (operation.claim_id) {
    const claim = requireClaim(state, operation.claim_id);
    if (claim.work_id !== work.work_id) {
      throw queueError("claim_scope_invalid", "TrackerUpdate Claim belongs to another Work");
    }
    target = claim;
  }
  if (target.tracker_update) {
    if (target.tracker_update === operation.update_id) {
      return;
    }
    throw queueError("tracker_binding_conflict", "tracker update binding is immutable");
  }
  setOptional(target, "tracker_update", operation.update_id);
}

/**
 * @param {Projection} state
 * @param {WireRecord} operation
 */
function applyWorkSteer(state, operation) {
  const work = requireWork(state, operation.work_id);
  const { terminalWork } = require("./work_queue_checkpoint.cjs");
  if (terminalWork(work)) {
    throw queueError("work_terminal", "terminal Work cannot be steered");
  }
  const steering = work.steering || [];
  if (steering.some(entry => entry.comment_id === operation.comment_id)) {
    return;
  }
  if (steering.length >= LIMITS.steerMessages) {
    throw queueError("resource_limit", `Work carries at most ${LIMITS.steerMessages} steering messages`);
  }
  // A new array: cloned projections share the previous one.
  work.steering = [...steering, { comment_id: operation.comment_id, message: operation.message }];
}

module.exports = {
  applyOperation,
  applyWork,
  applyObservation,
  requireWork,
  requireClaim,
  requireDispatch,
  boundToActor,
  cancelClaim,
  applyClaim,
  applyDispatch,
  applyBound,
  applyCompletion,
  applyClaimCancellation,
  applyWorkCancellation,
  applyRelease,
  applyTrackerLink,
  applyTrackerUpdate,
  applyWorkSteer,
};
