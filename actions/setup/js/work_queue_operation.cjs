// @ts-check
"use strict";

// The strategy of each ledger operation kind: closed fields, writer roles,
// field rules and replay transition. Mirrors pkg/workqueue/protocol/operation.go.

const { LIMITS, ENUMS, fields } = require("./work_queue_schema.cjs");
const { queueError } = require("./work_queue_codec.cjs");
const { REVISION_PATTERN, decimal, integer, plainObject, boundedBytes, has, oneOf } = require("./work_queue_validate.cjs");
const { WORK_SHAPE, validateWorkValue, validateTrackerValue, validateSteerMessage, validateCancellationMessage } = require("./work_queue_graph.cjs");
const lifecycle = require("./work_queue_lifecycle.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {(state: Projection, operation: WireRecord, commit: WireRecord, ordinal: number, index: number) => void} ApplyFunction
 * @typedef {{
 *   shape: {required: string[], optional: string[]},
 *   roles: string[],
 *   validate: ((operation: WireRecord) => void) | null,
 *   apply: ApplyFunction | null,
 * }} OperationKind
 */

/** @param {WireRecord} operation */
function validateObservation(operation) {
  const { validateObservationValue } = require("./work_queue_replay.cjs");
  validateObservationValue(operation);
}

/**
 * The strategy of every ledger operation kind.
 * @type {Readonly<Record<string, OperationKind>>}
 */
const OPERATION_KIND_TABLE = Object.freeze(
  Object.assign(Object.create(null), {
    Work: { shape: WORK_SHAPE, roles: ["producer", "dispatcher", "administrator", "worker"], validate: validateWorkOperation, apply: lifecycle.applyWork },
    Observation: { shape: fields("ObservationOperation"), roles: ["dispatcher", "administrator"], validate: validateObservation, apply: lifecycle.applyObservation },
    Claim: { shape: fields("ClaimOperation"), roles: ["dispatcher", "administrator"], validate: null, apply: lifecycle.applyClaim },
    Dispatch: { shape: fields("DispatchOperation"), roles: ["dispatcher", "administrator"], validate: validateDispatchOperation, apply: lifecycle.applyDispatch },
    Bound: { shape: fields("BoundOperation"), roles: ["worker"], validate: validateBoundOperation, apply: lifecycle.applyBound },
    Completion: { shape: fields("CompletionOperation"), roles: ["worker"], validate: validateCompletionOperation, apply: lifecycle.applyCompletion },
    ClaimCancellation: { shape: fields("ClaimCancellationOperation"), roles: ["worker"], validate: validateClaimCancellationOperation, apply: lifecycle.applyClaimCancellation },
    WorkCancellation: {
      shape: fields("WorkCancellationOperation"),
      roles: ["producer", "administrator", "reconciler", "worker", "dispatcher"],
      validate: validateWorkCancellationOperation,
      apply: lifecycle.applyWorkCancellation,
    },
    Release: { shape: fields("ReleaseOperation"), roles: ["dispatcher", "reconciler", "administrator"], validate: validateReleaseOperation, apply: lifecycle.applyRelease },
    Checkpoint: { shape: fields("CheckpointOperation"), roles: ["administrator", "reconciler"], validate: validateCheckpointOperation, apply: null },
    TrackerLink: { shape: fields("TrackerLinkOperation"), roles: ["projector"], validate: validateTrackerLinkOperation, apply: lifecycle.applyTrackerLink },
    TrackerUpdate: { shape: fields("TrackerUpdateOperation"), roles: ["projector"], validate: null, apply: lifecycle.applyTrackerUpdate },
    WorkSteer: { shape: fields("WorkSteerOperation"), roles: ["projector"], validate: validateWorkSteerOperation, apply: lifecycle.applyWorkSteer },
  })
);

/** @param {WireRecord} operation */
function validateWorkOperation(operation) {
  validateWorkValue(operation);
}

/** @param {WireRecord} operation */
function validateDispatchOperation(operation) {
  if (operation.state !== "started") {
    throw queueError("request_invalid", "a Dispatch operation records only the started launch");
  }
  decimal(operation.run_id, "launched run ID", "request_invalid");
  if (typeof operation.revision !== "string" || !REVISION_PATTERN.test(operation.revision)) {
    throw queueError("request_invalid", "a started Dispatch records the launched run's full commit revision");
  }
}

/** @param {WireRecord} operation */
function validateBoundOperation(operation) {
  decimal(operation.run_id, "bound run ID", "request_invalid");
  integer(operation.run_attempt, 1, 4096, "bound run attempt");
}

/** @param {WireRecord} operation */
function validateCompletionOperation(operation) {
  const effects = operation.effects;
  if (!Array.isArray(effects) || effects.some(effect => !plainObject(effect))) {
    throw queueError("request_invalid", "Completion effects must be an array of objects");
  }
  boundedBytes(effects, LIMITS.effectsBytes, "Completion effects");
}

/** @param {WireRecord} operation */
function validateClaimCancellationOperation(operation) {
  oneOf(operation.reason, ENUMS.ClaimCancellationReason, "ClaimCancellation");
  if (has(operation, "message")) {
    validateCancellationMessage(operation.message);
  }
}

/** @param {WireRecord} operation */
function validateWorkCancellationOperation(operation) {
  oneOf(operation.reason, ENUMS.WorkCancellationReason, "WorkCancellation");
}

/** @param {WireRecord} operation */
function validateReleaseOperation(operation) {
  oneOf(operation.reason, ENUMS.ReleaseReason, "Release");
}

/** @param {WireRecord} operation */
function validateCheckpointOperation(operation) {
  if (!plainObject(operation.state)) {
    throw queueError("checkpoint_invalid", "checkpoint requires a projection state object");
  }
}

/** @param {WireRecord} operation */
function validateTrackerLinkOperation(operation) {
  validateTrackerValue(operation.tracker);
}

/** @param {WireRecord} operation */
function validateWorkSteerOperation(operation) {
  validateSteerMessage(operation.message);
}

module.exports = {
  OPERATION_KIND_TABLE,
  validateWorkOperation,
  validateDispatchOperation,
  validateBoundOperation,
  validateCompletionOperation,
  validateClaimCancellationOperation,
  validateWorkCancellationOperation,
  validateReleaseOperation,
  validateCheckpointOperation,
  validateTrackerLinkOperation,
  validateWorkSteerOperation,
};
