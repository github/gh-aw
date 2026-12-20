// @ts-check
"use strict";

// Checkpoints: the canonical projection record, the projection a Checkpoint
// folds, its restore and the Checkpoint commit. Mirrors
// pkg/workqueue/protocol/checkpoint.go.

const { VERSION, LIMITS, ENUMS, fields } = require("./work_queue_schema.cjs");
const { queueError, canonicalGeneric, canonicalValue, decodeStrict, sortedKeys, sortedStrings, genericValue } = require("./work_queue_codec.cjs");
const { REVISION_PATTERN, closed, decimal, has, identity, integer, oneOf, plainObject, decodeInto } = require("./work_queue_validate.cjs");
const { newProjection } = require("./work_queue_projection.cjs");
const { WORK_SHAPE, gateKey, validateWorkValue, validateSteeringValue, validateCancellationMessage } = require("./work_queue_graph.cjs");
const { PROFILE_WORKFLOW_PATTERN, validateActorValue, newRequest, commitId, decodeParameters, actorRecord, op } = require("./work_queue_request.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 */

const checkpointShape = fields("ProjectionRecord");
const workStates = ["available", "claimed", "completed", "cancelled"];
const claimStates = ["open", "completed", "cancelled"];
const dispatchStates = ["reserved", "started", "bound", "closed"];
const WORK_RECORD_SHAPE = fields("WorkState");
const claimRecordShape = fields("ClaimState");
const dispatchShape = fields("DispatchState");
const positionShape = fields("Position");
const runBindingShape = fields("RunBinding");
const launchShape = fields("LaunchRecord");

/**
 * The projection record of state (wire ProjectionRecord), sharing its maps.
 * @param {Projection} state
 * @returns {WireRecord}
 */
function projectionRecord(state) {
  const requests = sortedStrings(state.requests || []);
  if (!state.works) {
    return { repository: state.repository, tip: state.tip, commits: state.commits, works: {}, claims: {}, dispatches: {}, observations: {}, requests, work_creators: {} };
  }
  return {
    repository: state.repository,
    tip: state.tip,
    commits: state.commits,
    works: state.works,
    claims: state.claims,
    dispatches: state.dispatches,
    observations: state.observations,
    requests,
    work_creators: state.work_creators,
  };
}

/**
 * A projection in the canonical checkpoint `state` format.
 * @param {Projection} state
 * @returns {string}
 */
function serializeProjection(state) {
  return canonicalValue(projectionRecord(state));
}

/**
 * @param {WireRecord} work
 * @returns {boolean}
 */
function terminalWork(work) {
  return work.state === "completed" || work.state === "cancelled";
}

/**
 * The part of a projection a Checkpoint carries: what a future valid commit
 * can still read.
 * @param {Projection} state
 * @returns {Projection}
 */
function checkpointProjection(state) {
  const folded = newProjection();
  folded.repository = state.repository;
  folded.tip = state.tip;
  folded.commits = state.commits;
  for (const [id, work] of Object.entries(state.works)) {
    if (!terminalWork(work)) {
      folded.works[id] = work;
      for (const edge of work.depends_on || []) {
        if (edge.kind === "work") {
          folded.works[edge.work_id] = state.works[edge.work_id];
        }
      }
    } else if (work.tracker && !work.tracker_update) {
      folded.works[id] = work;
    }
  }
  for (const [id, work] of Object.entries(folded.works)) {
    folded.work_creators[id] = state.work_creators[id];
    for (const edge of (work && work.depends_on) || []) {
      if (edge.kind === "work") {
        continue;
      }
      const key = gateKey(edge.resource, edge.condition);
      if (Object.hasOwn(state.observations, key)) {
        folded.observations[key] = state.observations[key];
      }
    }
  }
  for (const [id, claim] of Object.entries(state.claims)) {
    if (Object.hasOwn(folded.works, claim.work_id)) {
      folded.claims[id] = claim;
    }
  }
  for (const [id, dispatch] of Object.entries(state.dispatches)) {
    if (Object.hasOwn(folded.claims, dispatch.claims[0])) {
      folded.dispatches[id] = dispatch;
    }
  }
  for (const commit of state.transactions.slice(Math.max(0, state.transactions.length - LIMITS.retainedRequests))) {
    folded.requests.add(commit.request.id);
  }
  return folded;
}

/**
 * @param {string} message
 */
function checkpointInvalid(message) {
  return queueError("checkpoint_invalid", message);
}

/**
 * The only operation of a commit; sole is false unless there is exactly one.
 * @template T
 * @param {T[]} operations
 * @returns {{operation: T | null, sole: boolean}}
 */
function soleOperation(operations) {
  if (operations.length > 0) {
    return { operation: operations[0], sole: operations.length === 1 };
  }
  return { operation: null, sole: false };
}

/**
 * Validates a root Checkpoint commit and restores its projection.
 * @param {unknown} value
 * @returns {Projection}
 */
function restoreCheckpointValue(value) {
  const { validateCommitRecord } = require("./work_queue_replay.cjs");
  const record = validateCommitRecord(value);
  const commit = record.commit;
  const { operation, sole } = soleOperation(record.operations);
  if (commit.previous !== null || commit.request.kind !== "checkpoint" || !sole || !operation) {
    throw checkpointInvalid("a checkpoint must be the sole operation of a root commit");
  }
  const snapshot = readCheckpointSnapshot(commit, operation.value);
  const state = newProjection();
  state.repository = commit.actor.repository;
  restoreWorks(state, snapshot.sections.works, snapshot.commits);
  const dispatches = snapshot.sections.dispatches;
  restoreClaims(state, snapshot.sections.claims, dispatches);
  restoreDispatches(state, dispatches);
  restoreObservations(state, snapshot.sections.observations);
  restoreWorkCreators(state, snapshot.sections.work_creators);
  for (const id of snapshot.requests) {
    state.requests.add(id);
  }
  state.requests.add(commit.request.id);
  state.tip = commit.id;
  state.commits = snapshot.commits + 1;
  state.transactions = [commit];
  return state;
}

/**
 * Validates the top level of a Checkpoint operation's state against its commit.
 * @param {WireRecord} commit
 * @param {WireRecord} operation
 * @returns {{commits: number, requests: string[], sections: Record<string, WireRecord>}}
 */
function readCheckpointSnapshot(commit, operation) {
  const snapshot = closed(operation.state, checkpointShape.required, checkpointShape.optional, "checkpoint state", "checkpoint_invalid");
  const parameters = decodeParameters(commit.request);
  if (snapshot.repository !== commit.actor.repository || snapshot.tip !== operation.prior_tip || parameters.prior_tip !== operation.prior_tip) {
    throw checkpointInvalid("checkpoint does not bind its repository and prior tip");
  }
  const commits = snapshot.commits;
  if (typeof commits !== "number" || commits < 1) {
    throw checkpointInvalid("checkpoint requires its commit ordinal");
  }
  /** @type {Record<string, WireRecord>} */
  const sections = {};
  for (const field of ["works", "claims", "dispatches", "observations", "work_creators"]) {
    const section = snapshot[field];
    if (!plainObject(section)) {
      throw checkpointInvalid(`checkpoint ${field} must be an object`);
    }
    sections[field] = section;
  }
  const requests = checkpointRequests(snapshot.requests);
  return { commits, requests, sections };
}

/**
 * Validates the unique committed request identities of a checkpoint.
 * @param {unknown} value
 * @returns {string[]}
 */
function checkpointRequests(value) {
  if (!Array.isArray(value)) {
    throw checkpointInvalid("checkpoint requests must be unique");
  }
  const seen = new Set();
  for (const id of value) {
    const key = canonicalGeneric(id);
    if (seen.has(key)) {
      throw checkpointInvalid("checkpoint requests must be unique");
    }
    seen.add(key);
  }
  if (value.length > LIMITS.retainedRequests) {
    throw queueError("checkpoint_invalid", `checkpoint requests exceed the ${LIMITS.retainedRequests} retained request window`);
  }
  return value.map(id => identity(id, "checkpoint request"));
}

/**
 * @param {Projection} state
 * @param {WireRecord} observations
 */
function restoreObservations(state, observations) {
  const { validateOperationValue } = require("./work_queue_replay.cjs");
  for (const key of sortedKeys(observations)) {
    const observation = validateOperationValue(observations[key]);
    if (observation.kind !== "Observation" || gateKey(observation.value.resource, observation.value.condition) !== key) {
      throw checkpointInvalid("checkpoint Observation key is inconsistent");
    }
    state.observations[key] = decodeInto(observation.value);
  }
}

/**
 * @param {Projection} state
 * @param {WireRecord} creators
 */
function restoreWorkCreators(state, creators) {
  for (const id of sortedKeys(creators)) {
    if (!Object.hasOwn(state.works, id)) {
      throw checkpointInvalid("checkpoint Work creator names missing Work");
    }
    const { actor } = validateActorValue(creators[id]);
    state.work_creators[id] = decodeInto(actor);
  }
  if (Object.keys(state.work_creators).length !== Object.keys(state.works).length) {
    throw checkpointInvalid("every checkpoint Work requires its creator");
  }
}

/**
 * @param {Projection} state
 * @param {WireRecord} works
 * @param {number} commits
 */
function restoreWorks(state, works, commits) {
  for (const id of sortedKeys(works)) {
    const record = closed(works[id], WORK_RECORD_SHAPE.required, WORK_RECORD_SHAPE.optional, "checkpoint Work", "checkpoint_invalid");
    validateRecordFields(record, ["claim_id", "completion_id", "cancellation_commit_id", "tracker_update"], ENUMS.WorkCancellationReason, "Work");
    if (has(record, "steering")) {
      validateSteeringValue(record.steering);
    }
    /** @type {WireRecord} */
    const definition = Object.create(null);
    for (const field of [...WORK_SHAPE.required, ...WORK_SHAPE.optional]) {
      if (has(record, field)) {
        definition[field] = record[field];
      }
    }
    validateWorkValue(definition);
    const position = closed(record.position, positionShape.required, positionShape.optional, "checkpoint Work position", "checkpoint_invalid");
    const recordState = record.state;
    const attempts = record.attempts;
    if (record.work_id !== id || typeof recordState !== "string" || !workStates.includes(recordState) || typeof attempts !== "number" || attempts < 0) {
      throw checkpointInvalid("checkpoint Work record is inconsistent");
    }
    integer(position.commit, 0, commits - 1, "Work position commit");
    integer(position.operation, 0, LIMITS.operationsPerCommit - 1, "Work position operation");
    integer(record.admitted_at, 0, LIMITS.maxSafeInteger, "Work admission time");
    if ((recordState === "claimed") !== has(record, "claim_id") && recordState !== "completed") {
      throw checkpointInvalid("only claimed or completed Work names a Claim");
    }
    if ((recordState === "completed") !== has(record, "completion_id") || (recordState === "completed") !== has(record, "effects")) {
      throw checkpointInvalid("completed Work carries its completion");
    }
    if ((recordState === "cancelled") !== has(record, "cancellation_reason")) {
      throw checkpointInvalid("cancelled Work carries its reason");
    }
    state.works[id] = decodeInto(record);
  }
  // A retained non-terminal Work still reads its predecessors; a terminal one never will.
  for (const work of Object.values(state.works)) {
    if (terminalWork(work)) {
      continue;
    }
    for (const edge of work.depends_on || []) {
      if (edge.kind === "work" && !Object.hasOwn(state.works, edge.work_id)) {
        throw checkpointInvalid("a checkpoint keeps every predecessor of non-terminal Work");
      }
    }
  }
}

/**
 * @param {Projection} state
 * @param {WireRecord} claims
 * @param {WireRecord} dispatches
 */
function restoreClaims(state, claims, dispatches) {
  for (const id of sortedKeys(claims)) {
    const record = closed(claims[id], claimRecordShape.required, claimRecordShape.optional, "checkpoint Claim", "checkpoint_invalid");
    validateRecordFields(record, ["handle", "commit_id", "request_id", "terminal_commit_id", "tracker_update"], ENUMS.ClaimCancellationReason, "Claim");
    if (has(record, "cancellation_message")) {
      validateCancellationMessage(record.cancellation_message);
    }
    if (has(record, "attempt")) {
      if (typeof record.attempt !== "number" || record.attempt < 1) {
        throw checkpointInvalid("checkpoint Claim record is inconsistent");
      }
    }
    const workId = record.work_id;
    const dispatchId = record.dispatch_id;
    const recordState = record.state;
    const work = typeof workId === "string" ? state.works[workId] : undefined;
    if (
      record.claim_id !== id ||
      typeof workId !== "string" ||
      typeof dispatchId !== "string" ||
      typeof recordState !== "string" ||
      !claimStates.includes(recordState) ||
      !work ||
      !plainObject(Object.hasOwn(dispatches, dispatchId) ? dispatches[dispatchId] : undefined)
    ) {
      throw checkpointInvalid("checkpoint Claim record is inconsistent");
    }
    if ((recordState === "open") !== (work.state === "claimed" && work.claim_id === id)) {
      throw checkpointInvalid("open Claims and claimed Work must agree");
    }
    state.claims[id] = decodeInto(record);
  }
}

/**
 * Restores Dispatches and checks, on the raw records, that every Dispatch
 * carries exactly one Claim linking back to it.
 * @param {Projection} state
 * @param {WireRecord} dispatches
 */
function restoreDispatches(state, dispatches) {
  for (const id of sortedKeys(dispatches)) {
    const record = closed(dispatches[id], dispatchShape.required, dispatchShape.optional, "checkpoint Dispatch", "checkpoint_invalid");
    validateRecordFields(record, ["request_id", "commit_id", "pool", "worker_profile"], null, "Dispatch");
    const recordState = record.state;
    const members = record.claims;
    const workflow = record.workflow;
    if (record.dispatch_id !== id || typeof recordState !== "string" || !dispatchStates.includes(recordState) || !Array.isArray(members) || typeof workflow !== "string" || !PROFILE_WORKFLOW_PATTERN.test(workflow)) {
      throw checkpointInvalid("checkpoint Dispatch record is inconsistent");
    }
    if (members.length !== 1) {
      throw checkpointInvalid("a checkpoint Dispatch carries exactly one Claim");
    }
    const name = members[0];
    const claim = typeof name === "string" ? state.claims[name] : undefined;
    if (!claim || claim.dispatch_id !== id) {
      throw checkpointInvalid("checkpoint Dispatch members are inconsistent");
    }
    const work = state.works[claim.work_id];
    if (record.pool !== work.pool || record.worker_profile !== work.worker_profile) {
      throw checkpointInvalid("a checkpoint Dispatch must match its Work's pool and profile");
    }
    validateDispatchExecution(record, recordState);
    if ((recordState !== "closed") !== (claim.state === "open")) {
      throw checkpointInvalid("a checkpoint Dispatch is closed exactly when its Claim is settled");
    }
    state.dispatches[id] = decodeInto(record);
    state.dispatchOrder.push(id);
  }
  for (const claim of Object.values(state.claims)) {
    const dispatch = state.dispatches[claim.dispatch_id];
    if (!dispatch || dispatch.claims[0] !== claim.claim_id) {
      throw checkpointInvalid("checkpoint Claims must each own their Dispatch");
    }
  }
}

/**
 * Checks a checkpoint Dispatch's reserving dispatcher attempt, bound run and
 * recorded launch.
 * @param {WireRecord} record
 * @param {string} recordState
 */
function validateDispatchExecution(record, recordState) {
  const reservedBy = closed(record.reserved_by, runBindingShape.required, runBindingShape.optional, "checkpoint reserved_by", "checkpoint_invalid");
  decimal(reservedBy.run_id, "checkpoint reserving run ID", "checkpoint_invalid");
  integer(reservedBy.run_attempt, 1, 4096, "checkpoint reserving run attempt");
  /** @type {unknown} */
  let runId = null;
  /** @type {unknown} */
  let launchRunId = null;
  if (record.run !== null) {
    const run = closed(record.run, runBindingShape.required, runBindingShape.optional, "checkpoint run", "checkpoint_invalid");
    decimal(run.run_id, "checkpoint run ID", "checkpoint_invalid");
    integer(run.run_attempt, 1, 4096, "checkpoint run attempt");
    runId = run.run_id;
  }
  if ((recordState === "bound") !== (record.run !== null) && recordState !== "closed") {
    throw checkpointInvalid("only bound Dispatches carry a run");
  }
  if (record.launch !== null) {
    const launch = closed(record.launch, launchShape.required, launchShape.optional, "checkpoint launch", "checkpoint_invalid");
    decimal(launch.run_id, "checkpoint launched run ID", "checkpoint_invalid");
    if (typeof launch.revision !== "string" || !REVISION_PATTERN.test(launch.revision)) {
      throw checkpointInvalid("checkpoint launch revision is malformed");
    }
    launchRunId = launch.run_id;
  }
  if ((recordState === "reserved") !== (record.launch === null) && recordState !== "closed") {
    throw checkpointInvalid("only started or bound Dispatches carry their launch");
  }
  if (runId !== null && launchRunId !== runId) {
    throw checkpointInvalid("a bound run must be the launched run");
  }
}

/**
 * Checks identity fields, the cancellation reason and recorded effects of one
 * checkpoint record.
 * @param {WireRecord} record
 * @param {string[]} identities
 * @param {readonly string[] | null} reasons
 * @param {string} name
 */
function validateRecordFields(record, identities, reasons, name) {
  for (const field of identities) {
    if (has(record, field)) {
      identity(record[field], field);
    }
  }
  if (has(record, "cancellation_reason")) {
    oneOf(record.cancellation_reason, reasons || [], name);
  }
  if (has(record, "effects")) {
    const effects = record.effects;
    if (!Array.isArray(effects) || effects.some(effect => !plainObject(effect))) {
      throw checkpointInvalid("checkpoint effects must be an array of objects");
    }
  }
}

/**
 * Builds the root commit that replaces the whole log with the projection.
 * @param {Projection} state
 * @param {WireRecord} actor
 * @param {number} at
 * @returns {WireRecord}
 */
function checkpointCommit(state, actor, at) {
  if (state.tip === "") {
    throw checkpointInvalid("an empty queue has nothing to checkpoint");
  }
  const request = newRequest("checkpoint", actor, { prior_tip: state.tip });
  const snapshot = serializeProjection(checkpointProjection(state));
  const operation = op({ kind: "Checkpoint", prior_tip: state.tip, state: decodeStrict(snapshot) });
  const commit = { version: VERSION, id: commitId(null, request.id), previous: null, request, actor: actorRecord(actor), at, operations: [operation] };
  restoreCheckpointValue(genericValue(commit));
  return commit;
}

module.exports = {
  WORK_RECORD_SHAPE,
  projectionRecord,
  serializeProjection,
  terminalWork,
  checkpointProjection,
  restoreCheckpointValue,
  readCheckpointSnapshot,
  checkpointRequests,
  validateDispatchExecution,
  validateRecordFields,
  checkpointCommit,
};
