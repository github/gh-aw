// @ts-check
"use strict";

// Ledger replay: operation and commit validation, authorization, lineage and
// the log codec. Mirrors pkg/workqueue/protocol/replay.go.

const { isUtf8 } = require("node:buffer");
const { VERSION, LIMITS, ENUMS, fields } = require("./work_queue_schema.cjs");
const { queueError, errorCode, canonicalGeneric, canonicalValue, decodeStrict, genericValue } = require("./work_queue_codec.cjs");
const { closed, decimal, has, identity, integer, decodeInto } = require("./work_queue_validate.cjs");
const { newProjection, cloneProjection, projectStats } = require("./work_queue_projection.cjs");
const { conditionsFor, continuationChild, validateGraphAdmission, validateResourceValue } = require("./work_queue_graph.cjs");
const { applyOperation } = require("./work_queue_lifecycle.cjs");
const { OPERATION_KIND_TABLE } = require("./work_queue_operation.cjs");
const { REQUEST_KIND_TABLE, validateActorValue, validateRequestValue, commitId, decodeParameters } = require("./work_queue_request.cjs");
const { restoreCheckpointValue } = require("./work_queue_checkpoint.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {{value: WireRecord, kind: string, workId: string, data: string}} OperationRecord
 * @typedef {{commit: WireRecord, operations: OperationRecord[]}} CommitRecord
 */

const commitShape = fields("QueueCommit");

const operationIdentityFields = ["work_id", "claim_id", "dispatch_id", "handle", "claim_handle", "observation_id", "comment_id", "update_id", "prior_tip"];

/** @param {WireRecord} operation */
function validateObservationValue(operation) {
  const resource = validateResourceValue(operation.resource);
  const kind = resource.kind;
  const condition = operation.condition;
  const state = operation.state;
  if (typeof condition !== "string" || typeof state !== "string" || !conditionsFor(kind).includes(condition) || !ENUMS.ObservationState.includes(state)) {
    throw queueError("observation_invalid", "typed condition/state is invalid");
  }
  if (has(operation, "state_reason")) {
    const reason = operation.state_reason;
    if (typeof reason !== "string" || !["completed", "not_planned", "reopened"].includes(reason)) {
      throw queueError("observation_invalid", "invalid Issue state_reason");
    }
  }
  if (has(operation, "merged") && typeof operation.merged !== "boolean") {
    throw queueError("observation_invalid", "merged must be boolean");
  }
  if (has(operation, "merge_commit")) {
    identity(operation.merge_commit, "merge commit");
  }
  if (kind === "issue" && (has(operation, "merged") || has(operation, "merge_commit"))) {
    throw queueError("observation_invalid", "an Issue cannot carry pull request merge evidence");
  }
  // A ready approval names the writer who closed the Issue as completed; nothing else carries a closer.
  const approval = condition === "approved" && state === "ready";
  if (approval !== has(operation, "approved_by")) {
    throw queueError("observation_invalid", "approved_by belongs exactly to a ready approved Issue gate");
  }
  if (approval) {
    decimal(operation.approved_by, "approved_by", "observation_invalid");
  }
  if (state === "ready") {
    if (kind === "pull_request" && (operation.merged !== true || operation.merge_commit === undefined || operation.merge_commit === null || operation.merge_commit === "")) {
      throw queueError("observation_invalid", "a ready pull request gate requires its merge commit");
    }
    if ((condition === "completed" || approval) && operation.state_reason !== "completed") {
      throw queueError("observation_invalid", "a ready completed Issue gate requires state_reason completed");
    }
  }
}

/**
 * Checks an operation's fields against its kind.
 * @param {any} value
 * @returns {OperationRecord}
 */
function validateOperationValue(value) {
  const isObject = typeof value === "object" && value !== null && !Array.isArray(value);
  /** @type {WireRecord | null} */
  const operation = isObject ? value : null;
  const kind = operation ? operation.kind : undefined;
  if (!operation || typeof kind !== "string" || !Object.hasOwn(OPERATION_KIND_TABLE, kind)) {
    throw queueError("request_invalid", "unknown queue operation");
  }
  const strategy = OPERATION_KIND_TABLE[kind];
  closed(operation, strategy.shape.required, strategy.shape.optional, kind, "request_invalid");
  /** @type {OperationRecord} */
  const record = { value: operation, kind, workId: "", data: "" };
  for (const field of operationIdentityFields) {
    if (!has(operation, field)) {
      continue;
    }
    const text = identity(operation[field], field);
    if (field === "work_id") {
      record.workId = text;
    }
  }
  if (strategy.validate) {
    strategy.validate(operation);
  }
  return record;
}

/**
 * @param {string} role
 * @param {string} requestKind
 * @param {OperationRecord} operation
 */
function authorizeOperation(role, requestKind, operation) {
  const kind = operation.kind;
  if (!REQUEST_KIND_TABLE[requestKind].operations.includes(kind)) {
    throw queueError("request_invalid", `${requestKind} cannot carry ${kind}`);
  }
  const unauthorized = () => queueError("unauthorized_operation", `${role} cannot publish ${kind} through ${requestKind}`);
  if (!OPERATION_KIND_TABLE[kind].roles.includes(role)) {
    throw unauthorized();
  }
  if (kind === "WorkCancellation" && ((role === "worker" && requestKind !== "finish") || (role === "dispatcher" && requestKind !== "launch"))) {
    throw unauthorized();
  }
  if (kind === "Release" && role === "dispatcher" && operation.value.reason !== "launch_failed") {
    throw unauthorized();
  }
  if (requestKind === "migrate" && role !== "administrator") {
    throw unauthorized();
  }
  // Only a finish hands off: submit and migrate cannot mint a continuation (or, structurally, its approval gate).
  if (kind === "Work" && requestKind !== "finish" && has(operation.value, "continuation")) {
    throw queueError("request_invalid", `${requestKind} cannot carry a continuation`);
  }
}

/**
 * Validates one generic commit record and returns its typed form.
 * @param {unknown} value
 * @returns {CommitRecord}
 */
function validateCommitRecord(value) {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw queueError("ledger_invalid", "QueueCommit must be an object");
  }
  /** @type {WireRecord} */
  const record = value;
  const { id, previous } = validateCommitHeader(record);
  const { actor, role } = validateActorValue(record.actor);
  const request = validateRequestValue(record.request, actor);
  const operations = validateCommitOperations(record.operations, role, request.kind);
  if (request.kind === "tracker_link") {
    requireSameOperations(request.parameters.operations, record.operations);
  }
  if (id !== commitId(previous, request.id)) {
    throw queueError("ledger_invalid", "commit ID does not bind its predecessor and request");
  }
  const commit = {
    version: record.version,
    id,
    previous,
    request: { id: record.request.id, kind: record.request.kind, parameters: record.request.parameters },
    actor: record.actor,
    at: record.at,
    operations: operations.map(operation => operation.value),
  };
  return { commit, operations };
}

const OLDER_LEDGER_RECOVERY =
  "If the ledger is older, no conversion is available. Pause all queue writers and wait for in-flight runs to finish. Follow the work-queue reference (Older ledgers) to record pending Work, archive and delete the queue branch, then restage the Work you need.";

/**
 * Rejects a ledger of another protocol version.
 * @returns {Error}
 */
function unsupportedProtocol() {
  return queueError("unsupported_protocol", `work queue protocol v6 required. ${OLDER_LEDGER_RECOVERY}`);
}

/**
 * Checks the protocol version, the closed commit fields, the commit identity,
 * its predecessor and its informational time.
 * @param {WireRecord} record
 * @returns {{id: string, previous: string | null}}
 */
function validateCommitHeader(record) {
  if (record.version !== VERSION) {
    throw unsupportedProtocol();
  }
  closed(record, commitShape.required, commitShape.optional, "QueueCommit", "ledger_invalid");
  const id = identity(record.id, "commit ID");
  /** @type {string | null} */
  let previous = null;
  if (record.previous !== null && record.previous !== undefined) {
    previous = identity(record.previous, "predecessor");
  }
  integer(record.at, 0, LIMITS.maxSafeInteger, "commit time");
  return { id, previous };
}

/**
 * Validates, authorizes and canonicalizes every operation of a commit.
 * @param {unknown} value
 * @param {string} role
 * @param {string} requestKind
 * @returns {OperationRecord[]}
 */
function validateCommitOperations(value, role, requestKind) {
  if (!Array.isArray(value) || value.length < 1 || value.length > LIMITS.operationsPerCommit) {
    throw queueError("request_invalid", `QueueCommit requires 1..${LIMITS.operationsPerCommit} operations`);
  }
  return value.map(operation => {
    const record = validateOperationValue(operation);
    authorizeOperation(role, requestKind, record);
    record.data = canonicalGeneric(record.value);
    return record;
  });
}

/**
 * Requires a tracker_link commit to carry exactly the Operations its request names.
 * @param {unknown} requested
 * @param {unknown} committed
 */
function requireSameOperations(requested, committed) {
  if (canonicalGeneric(requested) !== canonicalGeneric(committed)) {
    throw queueError("request_invalid", "tracker_link operations differ from its request");
  }
}

/**
 * Validates and applies one generic commit to state in place.
 * @param {Projection} state
 * @param {unknown} value
 */
function applyCommitValue(state, value) {
  const record = validateCommitRecord(value);
  const commit = record.commit;
  if (record.operations.some(operation => operation.kind === "Checkpoint")) {
    throw queueError("checkpoint_invalid", "a Checkpoint must be the sole first line of the log");
  }
  checkCommitLineage(state, commit);
  // submit/migrate admit their batch up front (forward references); a finish
  // admits each continuation right after its paired Completion.
  if (commit.request.kind !== "finish") {
    admitFreshWork(state, record.operations);
  }
  const ordinal = state.commits;
  /** @type {OperationRecord | null} */
  let previous = null;
  record.operations.forEach((operation, index) => {
    if (operation.kind === "Work" && commit.request.kind === "finish") {
      admitContinuation(state, commit, operation, previous);
    }
    applyOperation(state, operation.kind, operation.value, commit, ordinal, index);
    previous = operation;
  });
  state.requests.add(commit.request.id);
  state.tip = commit.id;
  state.commits++;
  state.transactions.push(commit);
}

/**
 * Admits a finish-carried Work: fresh, immediately after its parent's
 * Completion of the request's Dispatch, exactly continuationChild of that parent.
 * @param {Projection} state
 * @param {WireRecord} commit
 * @param {OperationRecord} operation
 * @param {OperationRecord | null} previous
 */
function admitContinuation(state, commit, operation, previous) {
  const parameters = decodeParameters(commit.request);
  if (!previous || previous.kind !== "Completion" || previous.value.dispatch_id !== parameters.dispatch_id) {
    throw queueError("request_invalid", "a finish-carried Work must immediately follow its parent's Completion of the request's Dispatch");
  }
  if (state.works[operation.workId]) {
    throw queueError("request_invalid", "a continuation must be fresh Work");
  }
  const parentId = previous.value.work_id;
  if (typeof parentId !== "string") {
    throw queueError("request_invalid", "a finish-carried Work must be the continuation of a Completion in this commit");
  }
  const parent = state.works[parentId];
  const work = decodeInto(operation.value);
  if (!work.continuation || !parent || parent.completion_id !== commit.id) {
    throw queueError("request_invalid", "a finish-carried Work must be the continuation of a Completion in this commit");
  }
  let approval = null;
  for (const edge of work.depends_on) {
    if (edge.kind === "issue" && edge.condition === "approved") {
      approval = edge.resource || null;
      break;
    }
  }
  const child = continuationChild(parent, work.continuation, approval);
  if (canonicalValue(child) !== operation.data) {
    throw queueError("request_invalid", "a continuation must inherit exactly from its parent");
  }
  // An automatic hop spends one unit of its parent's budget; a zero balance cannot hand off.
  if (work.continuation.route === "workqueue" && parent.continuation && work.continuation.remaining >= parent.continuation.remaining) {
    throw queueError("request_invalid", "an automatic continuation must decrease its remaining budget");
  }
  validateGraphAdmission(state, [operation.value]);
}

/**
 * Requires a commit to extend the causal tip from the queue repository with a
 * fresh request, and migrate commits to form the genesis.
 * @param {Projection} state
 * @param {WireRecord} commit
 */
function checkCommitLineage(state, commit) {
  if ((commit.previous === null) !== (state.tip === "") || (commit.previous !== null && commit.previous !== state.tip)) {
    throw queueError("ledger_invalid", "commit does not extend the causal tip");
  }
  if (state.tip === "") {
    if (commit.actor.role === "worker") {
      throw queueError("actor_unauthorized", "a worker cannot create the queue genesis");
    }
    state.repository = commit.actor.repository;
  } else if (commit.actor.repository !== state.repository) {
    throw queueError("actor_unauthorized", "foreign queue repository");
  }
  if (state.requests.has(commit.request.id)) {
    throw queueError("request_reused", "request is already committed");
  }
  if (commit.request.kind === "migrate" && state.transactions.some(prior => prior.request.kind !== "migrate")) {
    throw queueError("request_invalid", "migrate commits must form the log genesis");
  }
}

/**
 * Validates graph admission of the Work a commit introduces.
 * @param {Projection} state
 * @param {OperationRecord[]} operations
 */
function admitFreshWork(state, operations) {
  /** @type {Map<string, WireRecord[]>} */
  const fresh = new Map();
  for (const operation of operations) {
    if (operation.kind !== "Work" || state.works[operation.workId]) {
      continue;
    }
    const nodes = fresh.get(operation.workId);
    if (nodes) {
      nodes.push(operation.value);
    } else {
      fresh.set(operation.workId, [operation.value]);
    }
  }
  if (fresh.size === 0) {
    return;
  }
  validateGraphAdmission(state, [...fresh.values()].flat());
}

/**
 * @param {any} value
 * @returns {boolean}
 */
function isCheckpointRecord(value) {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return false;
  }
  const operations = value.operations;
  if (Array.isArray(operations) && operations.length > 0) {
    const first = operations[0];
    return typeof first === "object" && first !== null && !Array.isArray(first) && first.kind === "Checkpoint";
  }
  return false;
}

/**
 * Replays generic commit records in file order. A Checkpoint may only be line 1.
 * @param {unknown[]} records
 * @returns {Projection}
 */
function replayValues(records) {
  let state = newProjection();
  records.forEach((record, index) => {
    if (index === 0 && isCheckpointRecord(record)) {
      state = restoreCheckpointValue(record);
      return;
    }
    applyCommitValue(state, record);
  });
  projectStats(state);
  return state;
}

/**
 * Replays typed commits in order.
 * @param {WireRecord[]} commits
 * @returns {Projection}
 */
function replay(commits) {
  return replayValues(commits.map(commit => genericValue(commit)));
}

/**
 * Whether bytes hold only Go white space (strings.TrimSpace leaves nothing).
 * @param {Buffer} line
 * @returns {boolean}
 */
function blankLine(line) {
  // Invalid UTF-8 decodes to U+FFFD for Go, which is not white space.
  return isUtf8(line) && /^[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]*$/.test(line.toString("utf8"));
}

/**
 * Splits work-queue.jsonl into its strictly decoded records.
 * @param {Buffer} data
 * @returns {unknown[]}
 */
function parseRecords(data) {
  if (data.length > LIMITS.ledgerBytes) {
    throw queueError("resource_limit", "ledger exceeds its byte bound");
  }
  if (data.length === 0 || data[data.length - 1] !== 0x0a) {
    throw queueError("ledger_invalid", "queue log must be nonempty and newline terminated");
  }
  const records = [];
  let number = 0;
  // Strict byte framing: every line is exactly one record; a blank line is a truncated record.
  for (let start = 0; start < data.length;) {
    const end = data.indexOf(0x0a, start);
    const line = data.subarray(start, end);
    number++;
    if (blankLine(line)) {
      throw queueError("ledger_invalid", `empty or truncated log record at line ${number}`);
    }
    try {
      records.push(decodeStrict(line));
    } catch (error) {
      if (errorCode(error) === "") {
        throw queueError("codec_invalid", `line ${number}: ${error instanceof Error ? error.message : String(error)}`);
      }
      throw error;
    }
    start = end + 1;
  }
  return records;
}

/**
 * Parses and replays the bytes of work-queue.jsonl.
 * @param {Buffer | Uint8Array | string} data
 * @returns {Projection}
 */
function replayLedger(data) {
  const bytes = typeof data === "string" ? Buffer.from(data, "utf8") : Buffer.isBuffer(data) ? data : Buffer.from(data.buffer, data.byteOffset, data.byteLength);
  return replayValues(parseRecords(bytes));
}

/**
 * Replays commits and returns their canonical newline-terminated log.
 * @param {WireRecord[]} commits
 * @returns {string}
 */
function serialize(commits) {
  return serializeTransactions(replay(commits).transactions);
}

/**
 * The canonical newline-terminated log of commits.
 * @param {WireRecord[]} commits
 * @returns {string}
 */
function serializeTransactions(commits) {
  let out = "";
  for (const commit of commits) {
    out += `${canonicalValue(commit)}\n`;
  }
  return out;
}

/**
 * Validates commit against a copy of state and returns the new projection.
 * @param {Projection} state
 * @param {WireRecord} commit
 * @returns {Projection}
 */
function appendCommit(state, commit) {
  const next = cloneProjection(state);
  applyCommitValue(next, genericValue(commit));
  projectStats(next);
  return next;
}

module.exports = {
  OLDER_LEDGER_RECOVERY,
  validateObservationValue,
  validateOperationValue,
  authorizeOperation,
  validateCommitRecord,
  unsupportedProtocol,
  validateCommitHeader,
  validateCommitOperations,
  applyCommitValue,
  admitContinuation,
  checkCommitLineage,
  admitFreshWork,
  isCheckpointRecord,
  replayValues,
  replay,
  parseRecords,
  replayLedger,
  serialize,
  serializeTransactions,
  appendCommit,
};
