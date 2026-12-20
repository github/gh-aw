// @ts-check
"use strict";

// Requests: actors, request kinds and their parameters, request and commit
// identities. Mirrors pkg/workqueue/protocol/request.go.

const { VERSION, LIMITS, ENUMS, fields } = require("./work_queue_schema.cjs");
const { queueError, canonicalGeneric, genericValue, hashBytes, sha256Text, sortedKeys } = require("./work_queue_codec.cjs");
const { REPOSITORY_PATTERN, closed, decimal, has, identity, integer, oneOf, plainObject } = require("./work_queue_validate.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 */

const ACTOR_WORKFLOW_PATTERN = /^\.github\/workflows\/[^/]+\.ya?ml$/u;
const PROFILE_WORKFLOW_PATTERN = /^\.github\/workflows\/[^/]+\.lock\.yml$/u;

/**
 * The parameter fields of a request kind; request parameters have no optional fields.
 * @param {string} name
 * @returns {string[]}
 */
function parametersOf(name) {
  const { required, optional } = fields(name);
  if (optional.length !== 0) {
    throw new Error("request parameters must not have optional fields");
  }
  return required;
}

/**
 * The operation kinds a request may carry and its closed parameter fields, all required.
 * @type {Readonly<Record<string, {operations: string[], parameters: string[]}>>}
 */
const REQUEST_KIND_TABLE = Object.freeze(
  Object.assign(Object.create(null), {
    submit: { operations: ["Work"], parameters: parametersOf("WorkIDsParameters") },
    dispatch_next: { operations: ["Observation", "Claim"], parameters: parametersOf("DispatchParameters") },
    launch: { operations: ["Dispatch", "Release", "WorkCancellation"], parameters: parametersOf("DispatchIDParameters") },
    bind: { operations: ["Bound"], parameters: parametersOf("DispatchIDParameters") },
    // A finish may admit one continuation Work right after each paired Completion.
    finish: { operations: ["Completion", "ClaimCancellation", "WorkCancellation", "Work"], parameters: parametersOf("DispatchIDParameters") },
    release: { operations: ["Release", "WorkCancellation"], parameters: parametersOf("ReleaseParameters") },
    cancel_work: { operations: ["WorkCancellation"], parameters: parametersOf("CancelWorkParameters") },
    checkpoint: { operations: ["Checkpoint"], parameters: parametersOf("CheckpointParameters") },
    tracker_link: { operations: ["TrackerLink", "TrackerUpdate", "WorkSteer"], parameters: parametersOf("TrackerLinkParameters") },
    migrate: { operations: ["Work"], parameters: parametersOf("WorkIDsParameters") },
  })
);

const actorShape = fields("Actor");
const profileShape = fields("DispatchProfile");
const requestShape = fields("Request");

/**
 * Validates a generic actor and returns it with its role.
 * @param {unknown} value
 * @returns {{actor: WireRecord, role: string}}
 */
function validateActorValue(value) {
  const actor = closed(value, actorShape.required, actorShape.optional, "actor", "request_invalid");
  const role = actor.role;
  if (typeof role !== "string" || !ENUMS.Role.includes(role)) {
    throw queueError("request_invalid", "unsupported actor role");
  }
  validateActorCoordinates(actor);
  if (role === "worker" && (!has(actor, "workflow") || !has(actor, "run_id"))) {
    throw queueError("request_invalid", "worker actor requires its workflow and run");
  }
  return { actor, role };
}

/**
 * Checks the actor repository, workflow path and run.
 * @param {WireRecord} actor
 */
function validateActorCoordinates(actor) {
  const repository = identity(actor.repository, "actor repository");
  if (!REPOSITORY_PATTERN.test(repository)) {
    throw queueError("request_invalid", "actor repository must be owner/name");
  }
  if (has(actor, "workflow")) {
    const workflow = identity(actor.workflow, "actor workflow");
    if (!ACTOR_WORKFLOW_PATTERN.test(workflow)) {
      throw queueError("request_invalid", "actor workflow must be a repository workflow path");
    }
  }
  if (has(actor, "run_id") !== has(actor, "run_attempt")) {
    throw queueError("request_invalid", "actor run requires run_id and run_attempt");
  }
  if (has(actor, "run_id")) {
    decimal(actor.run_id, "actor run ID", "request_invalid");
    integer(actor.run_attempt, 1, 4096, "actor run attempt");
  }
}

/**
 * The wire form of a typed actor: omitempty fields with their zero value are absent.
 * @param {WireRecord} actor
 * @returns {WireRecord}
 */
function actorRecord(actor) {
  /** @type {WireRecord} */
  const record = { role: actor.role ?? "", repository: actor.repository ?? "" };
  if (actor.workflow) {
    record.workflow = actor.workflow;
  }
  if (actor.run_id) {
    record.run_id = actor.run_id;
  }
  if (actor.run_attempt) {
    record.run_attempt = actor.run_attempt;
  }
  return record;
}

/**
 * Checks the wire representation of a typed actor.
 * @param {WireRecord} actor
 */
function validateActor(actor) {
  validateActorValue(genericValue(actorRecord(actor)));
}

/** @param {unknown} value */
function validateWorkIDs(value) {
  if (!Array.isArray(value) || value.length < 1 || value.length > LIMITS.operationsPerCommit) {
    throw queueError("request_invalid", "work_ids requires 1..256 unique Work identities");
  }
  const seen = new Set();
  for (const id of value) {
    if (typeof id === "object" && id !== null) {
      continue;
    }
    const key = canonicalGeneric(id);
    if (seen.has(key)) {
      throw queueError("request_invalid", "work_ids requires 1..256 unique Work identities");
    }
    seen.add(key);
  }
  for (const id of value) {
    identity(id, "Work ID");
  }
}

/**
 * @param {string} kind
 * @param {unknown} value
 * @returns {WireRecord}
 */
function validateParameters(kind, value) {
  const parameters = closed(value, REQUEST_KIND_TABLE[kind].parameters, null, `${kind} parameters`, "request_invalid");
  validateParameterValues(kind, parameters);
  return parameters;
}

/**
 * @param {string} kind
 * @param {WireRecord} parameters
 */
function validateParameterValues(kind, parameters) {
  switch (kind) {
    case "submit":
    case "migrate":
      validateWorkIDs(parameters.work_ids);
      return;
    case "dispatch_next":
      validateDispatchNextParameters(parameters, true);
      return;
    case "launch":
    case "bind":
    case "finish":
      identity(parameters.dispatch_id, "dispatch ID");
      return;
    case "release":
      identity(parameters.dispatch_id, "dispatch ID");
      oneOf(parameters.reason, ENUMS.ReleaseReason, "release");
      return;
    case "cancel_work":
      validateWorkIDs(parameters.work_ids);
      oneOf(parameters.reason, ENUMS.WorkCancellationReason, "cancel_work");
      return;
    case "checkpoint":
      identity(parameters.prior_tip, "prior tip");
      return;
    case "tracker_link": {
      const operations = parameters.operations;
      if (!Array.isArray(operations) || operations.length < 1 || operations.length > LIMITS.operationsPerCommit) {
        throw queueError("request_invalid", "tracker_link requires 1..256 operations");
      }
      return;
    }
  }
}

/**
 * Checks the scalar limits; strict also checks every routed profile (request
 * validation, not the planner).
 * @param {WireRecord} parameters
 * @param {boolean} strict
 */
function validateDispatchNextParameters(parameters, strict) {
  identity(parameters.pool, "pool");
  integer(parameters.max_claims, 1, LIMITS.operationsPerCommit, "max_claims");
  integer(parameters.max_dispatches, 1, LIMITS.operationsPerCommit, "max_dispatches");
  integer(parameters.concurrency, 1, 4096, "concurrency");
  const profiles = parameters.profiles;
  const isMap = plainObject(profiles);
  if (!strict) {
    if (!isMap) {
      throw queueError("request_invalid", "dispatch_next requires worker profiles");
    }
    return;
  }
  const names = isMap ? sortedKeys(profiles) : [];
  if (!isMap || names.length === 0 || names.length > 256) {
    throw queueError("request_invalid", "dispatch_next requires 1..256 worker profiles");
  }
  for (const name of names) {
    identity(name, "worker profile");
    const profile = closed(profiles[name], profileShape.required, profileShape.optional, `profile ${name}`, "request_invalid");
    if (typeof profile.workflow !== "string" || !PROFILE_WORKFLOW_PATTERN.test(profile.workflow)) {
      throw queueError("request_invalid", "profile workflow must be .github/workflows/<name>.lock.yml");
    }
  }
}

/**
 * @param {unknown} actor
 * @param {unknown} kind
 * @param {unknown} parameters
 * @returns {string}
 */
function requestIdValue(actor, kind, parameters) {
  return `request:${hashBytes(Buffer.from(canonicalGeneric({ actor, kind, parameters }), "utf8"))}`;
}

/**
 * Validates a generic request bound to actor.
 * @param {unknown} value
 * @param {WireRecord} actor
 * @returns {{id: string, kind: string, parameters: WireRecord}}
 */
function validateRequestValue(value, actor) {
  const request = closed(value, requestShape.required, requestShape.optional, "request", "request_invalid");
  const kind = request.kind;
  if (typeof kind !== "string" || !Object.hasOwn(REQUEST_KIND_TABLE, kind)) {
    throw queueError("request_invalid", "unsupported request kind");
  }
  const parameters = validateParameters(kind, request.parameters);
  const id = requestIdValue(actor, kind, parameters);
  if (request.id !== id) {
    throw queueError("request_invalid", "request ID does not bind actor, kind and parameters");
  }
  return { id, kind, parameters };
}

/**
 * Canonicalizes parameters and returns a validated request bound to actor.
 * @param {string} kind
 * @param {WireRecord} actor
 * @param {unknown} parameters
 * @returns {{id: string, kind: string, parameters: any}}
 */
function newRequest(kind, actor, parameters) {
  const actorValue = genericValue(actorRecord(actor));
  const { actor: validatedActor } = validateActorValue(actorValue);
  const parameterValue = genericValue(parameters);
  const id = requestIdValue(actorValue, kind, parameterValue);
  const request = { id, kind, parameters: parameterValue };
  validateRequestValue(genericValue(request), validatedActor);
  return request;
}

/**
 * `q_` + sha256(previous ? previous + "\n" + request : request).
 * @param {string | null | undefined} previous
 * @param {string} requestId
 * @returns {string}
 */
function commitId(previous, requestId) {
  if (previous) {
    return `q_${sha256Text(`${previous}\n${requestId}`)}`;
  }
  return `q_${sha256Text(requestId)}`;
}

/**
 * @param {string} tip
 * @returns {string | null}
 */
function tipPointer(tip) {
  return tip === "" ? null : tip;
}

/**
 * Builds the next commit for a request; at is informational only.
 * @param {Projection} state
 * @param {WireRecord} actor
 * @param {{id: string, kind: string, parameters: any}} request
 * @param {any[]} operations
 * @param {number} at
 * @returns {WireRecord}
 */
function buildCommit(state, actor, request, operations, at) {
  const previous = tipPointer(state.tip);
  return { version: VERSION, id: commitId(previous, request.id), previous, request, actor: actorRecord(actor), at, operations };
}

/**
 * Canonicalizes one typed operation into its generic form.
 * @param {unknown} value
 * @returns {any}
 */
function op(value) {
  return genericValue(value);
}

/**
 * The parameters of a committed request.
 * @param {{parameters: any}} request
 * @returns {any}
 */
function decodeParameters(request) {
  return request.parameters;
}

module.exports = {
  ACTOR_WORKFLOW_PATTERN,
  PROFILE_WORKFLOW_PATTERN,
  REQUEST_KIND_TABLE,
  validateActorValue,
  validateActorCoordinates,
  actorRecord,
  validateActor,
  validateWorkIDs,
  validateParameters,
  validateDispatchNextParameters,
  requestIdValue,
  validateRequestValue,
  newRequest,
  commitId,
  tipPointer,
  buildCommit,
  op,
  decodeParameters,
};
