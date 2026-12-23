// @ts-check
"use strict";
// @safe-outputs-exempt SEC-005 — target_repo/target-repo in Claim messages must equal the trusted profile effect_scope (assertEffectScope, E004 work_queue_effect_scope_denied); the per-Claim proof is checked by assertAuthorized.

// The Claim plane of the work queue runtime: assignment and safe-output
// normalization against the trusted Claim scope, the per-Claim execution with
// its authorization proof and effect inventory, Claim artifact namespaces, the
// effects file and failure notes.

const fs = require("node:fs");
const path = require("node:path");
const { LIMITS, fields } = require("./work_queue_schema.cjs");
const { ENUMS, LIMITS: RUNTIME_LIMITS, fields: runtimeFields } = require("./work_queue_runtime_schema.cjs");
const { WorkQueueError, queueError, plainError, decodeStrict, canonicalGeneric, canonicalValue, hashBytes, utf8Length } = require("./work_queue_codec.cjs");
const { has, identity, isBlank, isSpace, memberInt, memberString, plainObject, scalarText, closed } = require("./work_queue_validate.cjs");
const { validateCancellationMessage, validateContinuationValue, validateSteeringValue } = require("./work_queue_graph.cjs");
const { replayLedger } = require("./work_queue_replay.cjs");
const { readBounded, appendJSONL, policyAllowsWorker } = require("./work_queue_runtime.cjs");
const { readInboundWorkQueueAssignment, resolveWorkQueueRuntime } = require("./aw_context.cjs");
const { normalizeSafeOutputName } = require("./safe_output_names.cjs");
const { ERR_WORK_QUEUE_CLAIM_SCOPE } = require("./error_codes.cjs");

/** The effects file the finish step folds into Completions. */
const DEFAULT_EFFECTS_PATH = "/tmp/gh-aw/work-queue.effects.jsonl";
/** The failure notes Process Safe Outputs staged. */
const DEFAULT_FAILURE_NOTES_PATH = "/tmp/gh-aw/work-queue.failure-notes.jsonl";
const ASSIGNMENT = fields("Assignment");
const ASSIGNMENT_CLAIM = fields("AssignmentClaim");
const RESULT_REFERENCE = fields("ResultReference").required;
const FAILURE_NOTE = runtimeFields("FailureNote");
/** Claim-scoped output types stating why a worker did not complete, with the field holding the text. */
const FAILURE_NOTE_FIELDS = Object.fromEntries(ENUMS.FailureNoteType.map(type => [type, type === "noop" ? "message" : "reason"]));
/** Denials of a same-Claim proof by Claim state: [reason, code]. */
const DENIALS = new Map([
  ["cancelled", ["Claim was cancelled; scoped outputs are suppressed", "claim_cancelled"]],
  ["completed", ["Claim already completed; scoped effects cannot be replayed", "claim_already_settled"]],
  ["failed", ["Claim finish intent is not completed; scoped effects are suppressed", "claim_failed"]],
]);
const NOT_BOUND = ["same-Claim run binding is not authorized: the Claim is not open and bound to this run attempt", "claim_not_authorized"];

/**
 * @typedef {Record<string, any>} Record_
 * @typedef {Record<string, string | undefined>} Env
 * @typedef {{dispatch_id: string, claim_id: string, work_id: string, claim_handle: string}} ClaimIdentity
 * @typedef {{sha?: string | null, empty_log?: boolean, worker_null?: boolean, visible_work_ids?: string[]}} SnapshotSummary
 * @typedef {{role?: string, assignment: Record_ | null, snapshot: SnapshotSummary, transactionLog?: string}} ClaimScope
 * @typedef {{effect?: boolean, resource?: unknown, hasResource?: boolean, requireCompletion?: boolean}} AuthorizeOptions
 */

/** The catalog prefix of claim_scope_invalid messages; those errors carry no code prefix (Go codedError). */
const SCOPE_PREFIX = `${ERR_WORK_QUEUE_CLAIM_SCOPE}: work_queue_claim_scope: `;
const BARE = { bare: true };

/** A refused Claim proof; suppressed denials skip the output instead of failing it. */
class ClaimDeniedError extends WorkQueueError {
  /** @param {string} code @param {string} reason @param {string} state @param {boolean} suppressed */
  constructor(code, reason, state, suppressed) {
    super(code, reason);
    this.name = "ClaimDeniedError";
    this.message = SCOPE_PREFIX + reason;
    this.state = state;
    this.suppressed = suppressed;
  }
}

/** Whether validate accepts value. @param {(value: unknown) => unknown} validate @param {unknown} value */
function accepts(validate, value) {
  try {
    validate(value);
    return true;
  } catch {
    return false;
  }
}

/** Member key of an rpc request; an absent one fails as empty JSON input. @param {Record_} request @param {string} key */
function required(request, key) {
  return has(request, key) ? request[key] : decodeStrict("");
}

/** @param {Env} env */
function queueEnabled(env) {
  return env.GH_AW_WORK_QUEUE_ENABLED === "true";
}

/** @param {Env} env */
function effectsFilePath(env) {
  return env.GH_AW_WORK_QUEUE_EFFECTS || DEFAULT_EFFECTS_PATH;
}

/** @param {Env} env */
function failureNotesPath(env) {
  return env.GH_AW_WORK_QUEUE_FAILURE_NOTES || DEFAULT_FAILURE_NOTES_PATH;
}

/** Validates a snapshot assignment {dispatch_id, claims:[one Claim]}; returns a deep copy. @param {unknown} value @returns {Record_} */
function normalizeAssignment(value) {
  const claims = plainObject(value) ? value.claims : undefined;
  if (!plainObject(value) || !Array.isArray(claims) || claims.length !== 1) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "work queue assignment requires exactly one open Claim", BARE);
  const data = canonicalGeneric(value);
  if (utf8Length(data) > RUNTIME_LIMITS.assignmentBytes) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "assignment exceeds its bounded host-input ceiling", BARE);
  if (Object.keys(value).some(key => !ASSIGNMENT.required.includes(key)) || !has(value, "dispatch_id")) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "assignment fields must be exactly dispatch_id and claims", BARE);
  identity(value.dispatch_id, "dispatch_id");
  const member = claims[0];
  const references = plainObject(member) ? member.result_refs : undefined;
  if (!plainObject(member) || !plainObject(member.work) || !Array.isArray(references) || references.length > LIMITS.predecessors) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "the Claim must include its Work payload and bounded predecessor results", BARE);
  }
  if (Object.keys(member).some(key => !ASSIGNMENT_CLAIM.required.includes(key) && !ASSIGNMENT_CLAIM.optional.includes(key))) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "unknown assignment Claim field", BARE);
  if (has(member, "continuation") && !accepts(validateContinuationValue, member.continuation)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "invalid assignment continuation", BARE);
  if (has(member, "steering") && !accepts(validateSteeringValue, member.steering)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "invalid assignment steering", BARE);
  for (const field of ["handle", "claim_id", "work_id"]) identity(member[field], field);
  const dependencies = new Set();
  for (const reference of references) {
    if (!plainObject(reference) || Object.keys(reference).length !== RESULT_REFERENCE.length || !Array.isArray(reference.descriptor) || !RESULT_REFERENCE.every(key => has(reference, key))) {
      throw queueError("claim_scope_invalid", SCOPE_PREFIX + "invalid predecessor result reference", BARE);
    }
    const workID = identity(reference.work_id, "result work_id");
    identity(reference.result_commit_id, "result_commit_id");
    if (dependencies.has(workID)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "duplicate predecessor result reference", BARE);
    dependencies.add(workID);
  }
  return decodeStrict(data);
}

/** The sole Claim of a normalized assignment ({} when there is none). @param {Record_ | null | undefined} assignment @returns {Record_} */
function assignmentMember(assignment) {
  const member = Array.isArray(assignment?.claims) ? assignment.claims[0] : undefined;
  return plainObject(member) ? member : {};
}

/** The immutable identity of handle's Claim in a normalized assignment. @param {unknown} handle @param {Record_ | null | undefined} assignment @returns {ClaimIdentity} */
function claimIdentityOf(handle, assignment) {
  const claimHandle = identity(handle, "claim_handle");
  if (!assignment) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "Claim identity requires its original assignment", BARE);
  const member = assignmentMember(assignment);
  if (member.handle !== claimHandle) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "Claim identity is foreign to its original assignment", BARE);
  return { dispatch_id: memberString(assignment, "dispatch_id"), claim_id: memberString(member, "claim_id"), work_id: memberString(member, "work_id"), claim_handle: claimHandle };
}

/** The SHA-256 of a Claim identity's canonical JSON: its artifact directory and Claim branch name. @param {ClaimIdentity} claim */
function claimNamespace(claim) {
  return hashBytes(canonicalValue(claim));
}

/**
 * Binds a safe-output message to the Claim of assignment: claim_handle,
 * claim_id and work_id must be the Claim's own and trusted authority fields are refused.
 * @param {unknown} message @param {unknown} assignment @returns {Record_}
 */
function normalizeClaimScope(message, assignment) {
  if (!plainObject(message)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "safe-output message must be an object", BARE);
  const member = assignmentMember(normalizeAssignment(assignment));
  if (has(message, "claim_handle") && identity(message.claim_handle, "claim_handle") !== member.handle) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "claim_handle is foreign to this assignment", BARE);
  for (const field of ["claim_id", "work_id"]) {
    if (has(message, field) && (typeof message[field] !== "string" || message[field] !== member[field])) throw queueError("claim_scope_invalid", SCOPE_PREFIX + `explicit ${field} conflicts with claim_handle`, BARE);
  }
  for (const field of ENUMS.ClaimAuthorityField) {
    // This handler's run_id identifies its target, not the worker's run binding.
    if (has(message, field) && !(field === "run_id" && message.type === "approve_workflow_run")) throw queueError("claim_scope_invalid", SCOPE_PREFIX + `agent-supplied ${field} cannot replace trusted authority`, BARE);
  }
  return { ...message, claim_handle: member.handle };
}

/**
 * Normalizes one safe-output message against the trusted Claim scope (null
 * when the queue is disabled or the process is an observer). executionHandle
 * is the enclosing per-Claim execution's handle, "" for none; enabled and
 * configuredRole are GH_AW_WORK_QUEUE_ENABLED and GH_AW_WORK_QUEUE_ROLE.
 * @param {unknown} message @param {ClaimScope | null} scope @param {string} executionHandle @param {boolean} enabled @param {string} configuredRole @returns {unknown}
 */
function normalizeRuntimeMessage(message, scope, executionHandle, enabled, configuredRole) {
  if (plainObject(message) && typeof message.type === "string" && normalizeSafeOutputName(message.type) !== message.type) {
    message = { ...message, type: normalizeSafeOutputName(message.type) };
  }
  const kind = plainObject(message) && typeof message.type === "string" ? message.type : "";
  if (!scope) {
    if (enabled && configuredRole === "observer" && ENUMS.ObserverControlType.includes(kind)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "protected observers cannot emit queue-control operations", BARE);
    return message;
  }
  if (!scope.assignment) {
    const { sha, empty_log, worker_null } = scope.snapshot;
    if (sha == null && empty_log === true && worker_null === true && kind === "noop") return message;
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "unassigned dispatcher cannot emit worker safe outputs", BARE);
  }
  const normalized = normalizeClaimScope(message, scope.assignment);
  if (executionHandle !== "" && normalized.claim_handle !== executionHandle) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "message cannot escape its trusted per-Claim execution context", BARE);
  return normalized;
}

/** The original message with the type and claim_handle its normalization assigned. @param {unknown} original @param {unknown} normalized */
function scopedMessage(original, normalized) {
  if (!plainObject(original) || !plainObject(normalized)) return normalized;
  const scoped = { ...original };
  for (const key of ["type", "claim_handle"]) if (has(normalized, key)) scoped[key] = normalized[key];
  return scoped;
}

/** Whether a Work payload's effect_contract forbids resource writes. @param {unknown} work */
function writesProhibited(work) {
  const contract = plainObject(work) ? work.effect_contract : undefined;
  return plainObject(contract) && (contract.kind === "none" || contract.no_writes === true);
}

/** The fields of a Work payload's effect_contract. */
const CONTRACT_FIELDS = ["version", "kind", "no_writes", "outputs", "targets"];

/**
 * Requires a present effect_contract to be a closed object and an effect target to match a selector of its targets, when it declares them:
 * the target must carry every field of the selector with the same value.
 * @param {Record<string, string | undefined>} env @param {unknown} work @param {unknown} resource
 */
function assertContractTarget(env, work, resource) {
  if (!plainObject(work) || !has(work, "effect_contract")) return;
  const contract = work.effect_contract;
  if (!plainObject(contract) || Object.keys(contract).some(field => !CONTRACT_FIELDS.includes(field))) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "Work effect_contract must be an object of version, kind, no_writes, outputs and targets", BARE);
  }
  if (!has(contract, "targets")) return;
  const { targets } = contract;
  if (!Array.isArray(targets) || targets.length < 1 || targets.length > 128) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "Work effect_contract targets must list 1 to 128 effect resource selectors", BARE);
  }
  const { validateEffectResource } = require("./work_queue_effects.cjs");
  const selectors = targets.map(target => validateEffectResource(env, target));
  if (!plainObject(resource) || !selectors.some(selector => Object.keys(selector).every(field => resource[field] === selector[field]))) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "effect target lies outside the Work effect_contract targets", BARE);
  }
}

/** The decision of assertClaimAuthorized on a proof for handle. @param {Record_} proof @param {string} handle */
function checkClaimProof(proof, handle) {
  const suppressed = proof.suppressed === true;
  if (suppressed && !ENUMS.SuppressedClaimState.includes(proof.state)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "trusted per-Claim proof cannot suppress an open Claim", BARE);
  if (proof.authorized && suppressed) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "trusted per-Claim proof cannot authorize a suppressed Claim", BARE);
  if (proof.claim_handle === handle && !proof.authorized) {
    const [reason, code] = DENIALS.get(proof.state) ?? NOT_BOUND;
    throw new ClaimDeniedError(code, reason, proof.state, suppressed);
  }
  if (!proof.authorized || proof.claim_handle !== handle) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "same-Claim ownership, run binding, or repository scope is not authorized", BARE);
}

/** Requires every repository the message or resource names to equal the effect scope. @param {Record_} normalized @param {unknown} resource @param {boolean} hasResource @param {string} effectScope */
function assertEffectScope(normalized, resource, hasResource, effectScope) {
  /** @param {Record_} record @param {string[]} keys */
  const matches = (record, keys) => keys.filter(key => has(record, key)).map(key => record[key] === effectScope);
  if (matches(normalized, ["repository", "repo", "target_repo", "target-repo"]).includes(false)) throw queueError("E004", "work_queue_effect_scope_denied", BARE);
  if (!hasResource) return;
  const targets = plainObject(resource) ? matches(resource, ["repository", "repo"]) : [];
  if (targets.length === 0 || targets.includes(false)) throw queueError("E004", "work_queue_effect_scope_denied", BARE);
}

/** The Claim's private artifact directory under base. @param {string} base @param {string} handle @param {Record_} assignment */
function claimArtifactPath(base, handle, assignment) {
  return path.join(base, "claims", claimNamespace(claimIdentityOf(handle, assignment)));
}

/** filename moved into the Claim's artifact directory of its own directory; unchanged without a Claim. @param {string} filename @param {string} handle @param {Record_} assignment */
function scopedArtifactFilename(filename, handle, assignment) {
  return handle === "" ? filename : path.join(claimArtifactPath(path.dirname(filename), handle, assignment), path.basename(filename));
}

/** Checks that directory is the Claim's own artifact namespace and no link redirects it; returns its absolute path. @param {string} directory @param {string} handle @param {Record_} assignment */
function assertClaimArtifactDirectory(directory, handle, assignment) {
  const root = path.resolve(directory);
  if (path.basename(path.dirname(root)) !== "claims" || path.basename(root) !== path.basename(claimArtifactPath("", handle, assignment))) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "artifact directory is outside its original Claim namespace", BARE);
  }
  const base = fs.realpathSync.native(path.dirname(path.dirname(root)));
  if (fs.realpathSync.native(root) !== path.join(base, "claims", path.basename(root)) || !fs.lstatSync(root).isDirectory()) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "artifact directory redirects its original Claim namespace", BARE);
  }
  return root;
}

/** Checks that filename lies inside the Claim's artifact directory without a redirecting link. @param {string} filename @param {string} directory @param {string} handle @param {Record_} assignment */
function assertClaimArtifactFile(filename, directory, handle, assignment) {
  const root = assertClaimArtifactDirectory(directory, handle, assignment);
  const relative = path.relative(root, path.resolve(filename));
  if (relative === "" || relative.startsWith("..") || path.isAbsolute(relative) || fs.realpathSync.native(filename) !== path.join(fs.realpathSync.native(root), relative)) {
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "artifact file redirects or escapes its original Claim namespace", BARE);
  }
}

/** The run's own event payload when the Actions event file exists. @param {any} runtime @returns {{payload: Record_ | null, present: boolean}} */
function runEventPayload(runtime) {
  const file = runtime.env.GITHUB_EVENT_PATH;
  return file && fs.existsSync(file) ? { payload: runtime.event(), present: true } : { payload: null, present: false };
}

/** @param {unknown} error */
function absent(error) {
  return error instanceof Error && "code" in error && error.code === "ENOENT";
}

/**
 * The trusted Claim context of this job from its activation snapshot; null
 * when the queue is disabled or the job is an observer. payload is the run's
 * event payload (present false when unavailable).
 * @param {{env: Env}} runtime @param {unknown} payload @param {boolean} present @returns {ClaimScope | null}
 */
function readClaimScopeContext({ env }, payload, present) {
  if (!queueEnabled(env)) return null;
  const configured = env.GH_AW_WORK_QUEUE_ROLE;
  if (configured !== undefined && !ENUMS.RuntimeRole.includes(configured)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "invalid protected compiler role", BARE);
  if (configured === "observer") resolveWorkQueueRuntime(payload, { role: configured });
  const { snapshotPath, parseSnapshotEnvelope } = require("./work_queue_snapshot.cjs");
  let data;
  try {
    data = readBounded(snapshotPath(env), {
      limit: RUNTIME_LIMITS.claimSnapshotFileBytes,
      isolated: true,
      utf8: true,
      code: reason =>
        reason === "utf8" ? queueError("request_invalid", "activation snapshot must be valid UTF-8") : queueError("claim_scope_invalid", SCOPE_PREFIX + "trusted activation snapshot exceeds its bounded regular-file transport", BARE),
    });
  } catch (error) {
    if (!absent(error)) throw error;
    if (configured === "observer") return null;
    throw queueError("claim_scope_invalid", SCOPE_PREFIX + "trusted activation snapshot is missing", BARE);
  }
  const envelope = parseSnapshotEnvelope(data);
  const visible = envelope.visible_work_ids ?? [];
  for (const id of visible) identity(id, "visible Work ID");
  const role = envelope.role;
  if (configured !== undefined && configured !== role) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "snapshot role conflicts with protected compiler configuration", BARE);
  if (role === "observer" && configured !== "observer") throw queueError("claim_scope_invalid", SCOPE_PREFIX + "ordinary observer outputs require an explicit protected compiler role", BARE);
  if (role === "observer") return null;
  /** @type {ClaimScope} */
  const scope = { role, assignment: envelope.worker, transactionLog: envelope.transactionLog, snapshot: { sha: envelope.sha, empty_log: envelope.transactionLog === "", worker_null: envelope.worker === null } };
  if (visible.length > 0) scope.snapshot.visible_work_ids = visible;
  if (envelope.worker !== null && present) {
    const inbound = readInboundWorkQueueAssignment(payload);
    if (!inbound || inbound.dispatch_id !== envelope.worker.dispatch_id) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "snapshot assignment does not match this run's work_queue_assignment dispatch", BARE);
  }
  return scope;
}

/** The claim.context answer for a scope. @param {ClaimScope | null} scope */
function claimContextResult(scope) {
  if (!scope) return { scope: null };
  /** @type {Record_} */
  const result = { role: scope.role, assignment: null, snapshot: scope.snapshot };
  if (!scope.assignment) return result;
  const claim = claimIdentityOf(assignmentMember(scope.assignment).handle, scope.assignment);
  Object.assign(result, { assignment: scope.assignment, identity: claim, namespace: claimNamespace(claim) });
  let work;
  try {
    work = scope.transactionLog ? replayLedger(scope.transactionLog).works[claim.work_id] : undefined;
  } catch {
    // An unreplayable ledger names no Work.
  }
  if (work) result.work = { node_key: work.node_key, graph_id: work.graph_id, pool: work.pool };
  return result;
}

/** The trusted per-Claim context of a handler pass: the Claim identity, its authorization proofs and its effect inventory. */
class ClaimExecution {
  /** @param {any} runtime @param {Record_} assignment a normalized assignment @param {any} client performs reads and gated writes */
  constructor(runtime, assignment, client) {
    this.runtime = runtime;
    this.assignment = assignment;
    this.identity = claimIdentityOf(assignmentMember(assignment).handle, assignment);
    this.client = client;
    /** A read-only preview: resource effects are refused. */
    this.staged = false;
    /** The safe-output type recorded effects carry. */
    this.outputType = "";
    /** The repository of every effect (adapters); "" for none. */
    this.targetRepository = "";
    /** @type {Record_[]} */
    this.effects = [];
    /** @type {Record_[] | null} */
    this.batch = null;
    /** @type {{targets: Record_[], operations: string[]} | null} */
    this.resources = null;
    /** The 1-based number of this native effect within its handler factory. */
    this.ordinal = 0;
    /**
     * The last replay, reused while the queue head is unchanged: the Claim pass's (runtime.ledger), else the running native effect's; null otherwise.
     * @type {{previous: any} | null}
     */
    this.ledger = runtime.ledger ?? null;
  }

  /** A message normalized inside this execution. @param {unknown} message @returns {Record_} */
  normalize(message) {
    const { env } = this.runtime;
    const record = normalizeRuntimeMessage(message, { assignment: this.assignment, snapshot: {} }, this.identity.claim_handle, queueEnabled(env), env.GH_AW_WORK_QUEUE_ROLE ?? "");
    if (!plainObject(record)) throw plainError("Claim message is malformed");
    return record;
  }

  /**
   * assertClaimAuthorized: the normalized message and its proof. A refused
   * proof throws with the proof attached as `proof`.
   * @param {unknown} message @param {AuthorizeOptions} [options] @returns {Promise<{normalized: Record_, proof: Record_}>}
   */
  async authorize(message, { effect = false, resource, hasResource = false, requireCompletion = true } = {}) {
    const normalized = this.normalize(message);
    if (effect) {
      if (this.runtime.env.GH_AW_SAFE_OUTPUTS_STAGED === "true" || this.staged) {
        this.runtime.core.info("🎭 Staged Mode Preview — blocking resource effects for read-only Claim preview");
        throw queueError("claim_scope_invalid", SCOPE_PREFIX + "read-only Claim preview cannot perform resource effects", BARE);
      }
      if (writesProhibited(assignmentMember(this.assignment).work)) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "Work effect_contract prohibits resource writes", BARE);
      if (!hasResource) throw queueError("claim_scope_invalid", SCOPE_PREFIX + "resource effects require an independently resolved target", BARE);
      assertContractTarget(this.runtime.env, assignmentMember(this.assignment).work, resource);
    }
    const proof = await this.prove(normalized, resource, hasResource, requireCompletion);
    try {
      checkClaimProof(proof, normalized.claim_handle);
    } catch (error) {
      throw Object.assign(error instanceof Error ? error : new Error(String(error)), { proof });
    }
    return { normalized, proof };
  }

  /**
   * Proves one Claim-scoped output: the Claim is
   * open, its Dispatch is bound to this run attempt, the policy still routes
   * its pool to its worker, every target repository equals the effect scope
   * and, when completion is required, its finish intent is completed.
   * @param {Record_} normalized @param {unknown} resource @param {boolean} hasResource @param {boolean} requireCompletion @returns {Promise<Record_>}
   */
  async prove(normalized, resource, hasResource, requireCompletion) {
    const { runtime, assignment } = this;
    const member = assignmentMember(assignment);
    const queue = runtime.queue("worker");
    const { ledger } = this;
    const snapshot = ledger ? await queue.queueStore.read(ledger.previous) : await queue.read();
    if (ledger) ledger.previous = snapshot;
    const { state } = snapshot;
    const claim = Object.hasOwn(state.claims, member.claim_id) ? state.claims[member.claim_id] : undefined;
    const dispatch = Object.hasOwn(state.dispatches, assignment.dispatch_id) ? state.dispatches[assignment.dispatch_id] : undefined;
    if (!claim || !dispatch || claim.dispatch_id !== dispatch.dispatch_id || claim.work_id !== member.work_id || claim.handle !== member.handle) {
      throw plainError("work_queue_claim_ownership_invalid");
    }
    const runID = runtime.runID();
    const runAttempt = runtime.runAttempt();
    const proof = { claim_handle: member.handle, claim_id: member.claim_id, work_id: member.work_id, run_id: runID, run_attempt: runAttempt, authorized: false, state: "" };
    if (claim.state !== "open") return { ...proof, suppressed: true, state: claim.state };
    if (dispatch.state !== "bound" || !dispatch.run || dispatch.run.run_id !== runID || dispatch.run.run_attempt !== runAttempt) return { ...proof, state: "unbound" };
    const policy = runtime.policy();
    if (!policy || !policyAllowsWorker(policy, dispatch.pool, dispatch.worker_profile)) throw queueError("E004", "work_queue_effect_scope_denied", BARE);
    assertEffectScope(normalized, resource, hasResource, policy.effect_scope);
    if (requireCompletion) {
      const { readFinishIntents, finishIntentPath } = require("./work_queue_intents.cjs");
      /** @type {{claim_handle: string, outcome: string}[]} */
      let intents = [];
      try {
        intents = readFinishIntents(finishIntentPath(runtime.env));
      } catch (error) {
        runtime.core.warning(`Work queue finish intents are invalid; every Claim fails: ${error instanceof Error ? error.message : String(error)}`);
      }
      if (!intents.some(intent => intent.claim_handle === proof.claim_handle && intent.outcome === "completed")) {
        return { ...proof, effect_scope: policy.effect_scope, suppressed: true, state: "failed" };
      }
    }
    return { ...proof, effect_scope: policy.effect_scope, authorized: true, state: "open" };
  }

  /** Authorizes a message, requiring completion unless requireCompletion is false. @param {unknown} message @param {boolean} requireCompletion */
  async assertAuthorized(message, requireCompletion) {
    return (await this.authorize(message, { requireCompletion })).normalized;
  }

  /** recordClaimEffect: appends one attempted effect to the inventory; returns its record. @param {Record_} effect */
  record(effect) {
    const { dispatch_id, claim_id, work_id, claim_handle } = this.identity;
    const record = { ...effect, ...(this.outputType ? { output_type: this.outputType } : {}), dispatch_id, claim_id, work_id, claim_handle };
    this.effects.push(record);
    this.batch?.push(record);
    return record;
  }

  /** markClaimEffects: annotates the matching succeeded effects of kind; returns their number. @param {string} kind @param {Record_} annotation @param {(effect: Record_) => boolean} [match] */
  mark(kind, annotation, match) {
    const marked = this.effects.filter(effect => effect.kind === kind && effect.outcome === "succeeded" && (!match || match(effect)));
    for (const effect of marked) Object.assign(effect, annotation);
    return marked.length;
  }

  /** Runs fn collecting its recorded effects; on failure they are discarded. @template T @param {() => Promise<T> | T} fn @returns {Promise<T>} */
  async withBatch(fn) {
    /** @type {Record_[]} */
    const batch = [];
    const previous = this.batch;
    this.batch = batch;
    try {
      return await fn();
    } catch (error) {
      this.effects = this.effects.filter(effect => !batch.includes(effect));
      throw error;
    } finally {
      this.batch = previous;
    }
  }

  /** The effect inventory. */
  effectRecords() {
    return this.effects;
  }

  /**
   * withClaimResourceEffects: authorizes every compiled target, then runs fn
   * with the targets bound to their native operations.
   * @template T @param {unknown[]} resources @param {string[]} operations @param {() => Promise<T> | T} fn @returns {Promise<T>}
   */
  async withResourceEffects(resources, operations, fn) {
    if (resources.length < 1 || resources.length > 4096 || operations.length < 1 || operations.length > 16 || operations.some(operation => operation === "" || operation.length > 256)) {
      throw queueError("claim_scope_invalid", SCOPE_PREFIX + "adapter effects require bounded concrete targets and native operations", BARE);
    }
    const { canonicalResourceTarget } = require("./work_queue_effects.cjs");
    /** @type {Record_[]} */
    const targets = resources.map(resource => canonicalResourceTarget(this.runtime.env, resource));
    const previous = this.resources;
    this.resources = { targets, operations: [...operations] };
    try {
      for (const target of targets) {
        const message = { type: "work_queue_resource_effect", claim_handle: this.identity.claim_handle, repo: target.repository };
        await this.authorize(message, { effect: true, resource: target, hasResource: true, requireCompletion: true });
      }
      return await fn();
    } finally {
      this.resources = previous;
    }
  }

  /** currentClaimResourceEffects: the compiled targets of operation, or null. @param {string} operation */
  resourceEffects(operation) {
    return this.resources?.operations.includes(operation) ? this.resources.targets : null;
  }

  /** The per-Claim number of the current native effect. */
  effectOrdinal() {
    return Math.max(this.ordinal, 1);
  }
}

/** Opens the execution of assignment's Claim. @param {any} runtime @param {unknown} assignment @param {any} client */
function newClaimExecution(runtime, assignment, client) {
  return new ClaimExecution(runtime, normalizeAssignment(assignment), client);
}

/** Opens the execution of an rpc request {assignment, staged?, output_type?} with the queue client. @param {any} runtime @param {Record_} request */
function openExecution(runtime, request) {
  const execution = newClaimExecution(runtime, required(request, "assignment"), runtime.github("queue"));
  execution.staged = request.staged === true;
  execution.outputType = typeof request.output_type === "string" ? request.output_type : "";
  return execution;
}

/**
 * The effects-file record of one succeeded visible effect:
 * {claim_handle, kind: <safe-output type>, resource: {repository, number?, id?, claim_ref?, claim_ref_prefix?, commit?, status?}}.
 * @param {Record_} effect
 */
function effectLine(effect) {
  /** @type {Record_} */
  const resource = { repository: effect.repository ?? null };
  if (memberInt(effect, "number")) resource.number = effect.number;
  const id = scalarText(effect.id);
  if (id !== "" && id !== "0") resource.id = id;
  for (const field of effect.kind === "git_ref" ? ["claim_ref", "claim_ref_prefix", "commit", "status"] : ["commit", "status"]) {
    if (memberString(effect, field) !== "") resource[field] = effect[field];
  }
  const outputType = effect.output_type ?? null;
  // An absent member is not JSON data.
  if (!has(effect, "claim_handle") || (!has(effect, "kind") && outputType === null)) throw queueError("codec_invalid", "expected JSON data");
  return { claim_handle: effect.claim_handle, kind: outputType ?? effect.kind, resource };
}

/** Appends a Claim's succeeded visible effects to the effects file; returns the lines written. @param {Record_[]} effects @param {string} filename */
function appendClaimEffects(effects, filename) {
  const visible = effects.filter(effect => effect.outcome === "succeeded" && !ENUMS.InternalEffectKind.includes(effect.kind));
  return appendJSONL(
    filename,
    visible.map(effect => canonicalGeneric(effectLine(effect)))
  );
}

/**
 * The nonblank lines of a regular file that is not a symlink (Go lstat), or
 * null when lstat fails and missing accepts its error; any other failure is invalid's.
 * @param {string} filename @param {number} limit @param {() => Error} invalid @param {(error: unknown) => boolean} missing @returns {string[] | null}
 */
function regularLines(filename, limit, invalid, missing) {
  let info;
  try {
    info = fs.lstatSync(filename);
  } catch (error) {
    if (missing(error)) return null;
    throw invalid();
  }
  if (!info.isFile()) throw invalid();
  return readBounded(filename, { limit, code: invalid })
    .toString("utf8")
    .split("\n")
    .filter(line => !isBlank(line));
}

/** The effects-file lines grouped by Claim handle, without claim_handle. @param {string} filename @returns {Record<string, {kind: string, resource: unknown}[]>} */
function readClaimEffects(filename) {
  /** @type {Record<string, {kind: string, resource: unknown}[]>} */
  const effects = Object.create(null);
  const invalid = () => plainError("work_queue_effects_invalid");
  for (const line of regularLines(filename, RUNTIME_LIMITS.effectsFileBytes, invalid, absent) ?? []) {
    const entry = decodeStrict(line);
    if (!plainObject(entry) || typeof entry.claim_handle !== "string" || typeof entry.kind !== "string") throw invalid();
    (effects[entry.claim_handle] ??= []).push({ kind: entry.kind, resource: entry.resource ?? null });
  }
  return effects;
}

/** The UTF-8 length of a value's canonical JSON (0 when it has none). @param {unknown} value */
function canonicalLength(value) {
  try {
    return utf8Length(canonicalGeneric(value));
  } catch {
    return 0;
  }
}

/** Effects within the Completion bound: Claim branch cleanup metadata is dropped first, then every effect. @param {unknown[]} entries @param {string} handle @param {any} runtime @returns {unknown[]} */
function boundedEffects(entries, handle, runtime) {
  if (canonicalLength(entries) <= LIMITS.effectsBytes) return entries;
  const stripped = entries.map(entry => {
    if (!plainObject(entry) || !plainObject(entry.resource)) return entry;
    const { claim_ref, claim_ref_prefix, ...kept } = entry.resource;
    return { ...entry, resource: kept };
  });
  if (canonicalLength(stripped) <= LIMITS.effectsBytes) {
    runtime.core.warning(`Claim ${handle}: optional Claim branch cleanup metadata exceeded ${LIMITS.effectsBytes} bytes and was omitted`);
    return stripped;
  }
  runtime.core.warning(`Claim ${handle}: ${entries.length} recorded effects exceed ${LIMITS.effectsBytes} bytes; the Completion records no effects`);
  return [];
}

/** text as a valid cancellation message: white space runs collapsed, shortened with … to fit; null when nothing valid remains. @param {string} text @returns {string | null} */
function cancellationMessage(text) {
  let message = "";
  let space = false;
  for (const char of text) {
    if (isSpace(char)) {
      space = true;
      continue;
    }
    message += space && message !== "" ? ` ${char}` : char;
    space = false;
  }
  const chars = Array.from(message);
  for (let end = Math.min(chars.length, LIMITS.cancellationMessageBytes); canonicalLength(message) > LIMITS.cancellationMessageBytes; end--) {
    message = `${chars.slice(0, end).join("").replace(/\s+$/u, "")}…`;
  }
  return accepts(validateCancellationMessage, message) ? message : null;
}

/** The worker's stated reason among one Claim's scoped outputs: the text of the last noop/report_* item, or null. @param {unknown[]} messages @returns {string | null} */
function failureNoteText(messages) {
  for (const item of [...messages].reverse()) {
    const kind = plainObject(item) && typeof item.type === "string" ? item.type : "";
    if (!Object.hasOwn(FAILURE_NOTE_FIELDS, kind)) continue;
    /** @type {unknown} */
    const value = plainObject(item) ? item[FAILURE_NOTE_FIELDS[kind]] : undefined;
    return typeof value === "string" ? cancellationMessage(value) : null;
  }
  return null;
}

/** Stages a failed Claim's stated reason for the finish step; whether one was staged. @param {string} handle @param {unknown[]} messages @param {string} filename */
function stageFailureNote(handle, messages, filename) {
  const message = failureNoteText(messages);
  return message !== null && appendJSONL(filename, [canonicalValue({ claim_handle: handle, message })]) === 1;
}

/** Staged failure notes by Claim handle, the later line winning; an invalid file records no reason. @param {string} filename @param {any} runtime @returns {Record<string, string>} */
function readFailureNotes(filename, runtime) {
  /** @type {Record<string, string>} */
  const notes = Object.create(null);
  const limit = RUNTIME_LIMITS.failureNotesFileBytes;
  try {
    for (const line of regularLines(
      filename,
      limit,
      () => plainError(`the file is not a regular file of at most ${limit} bytes`),
      () => true
    ) ?? []) {
      const entry = closed(decodeStrict(line), FAILURE_NOTE.required, FAILURE_NOTE.optional, "failure note", "request_invalid");
      const handle = identity(entry.claim_handle, "claim_handle");
      validateCancellationMessage(entry.message);
      notes[handle] = entry.message;
    }
  } catch (error) {
    runtime.core.warning(`Work queue failure notes are invalid; no reason is recorded: ${error instanceof Error ? error.message : String(error)}`);
    return Object.create(null);
  }
  return notes;
}

/** claim.context: the trusted Claim context of this process, {scope: null} for none; request.payload replaces the run's event payload. @param {any} runtime @param {{payload?: unknown}} request */
function claimContext(runtime, request) {
  const { payload, present } = has(request, "payload") ? { payload: plainObject(request.payload) ? request.payload : null, present: true } : runEventPayload(runtime);
  return claimContextResult(readClaimScopeContext(runtime, payload, present));
}

/**
 * claim.normalize: messages normalized against an explicit scope
 * {assignment?, snapshot?, role?, current_handle?}; each item is
 * {ok: true, message} or {ok: false, message, code?}.
 * @param {any} runtime @param {Record_} request
 */
function claimNormalize(runtime, request) {
  const scope = request.snapshot == null ? null : { snapshot: request.snapshot, assignment: request.assignment == null ? null : normalizeAssignment(request.assignment) };
  const role = request.role ?? runtime.env.GH_AW_WORK_QUEUE_ROLE ?? "";
  /** @type {unknown[]} */
  const messages = request.messages ?? [];
  const items = messages.map(original => {
    let normalized;
    try {
      normalized = normalizeRuntimeMessage(original, scope, request.current_handle ?? "", queueEnabled(runtime.env), role);
    } catch (error) {
      return { ok: false, message: error instanceof Error ? error.message : String(error), ...(error instanceof WorkQueueError ? { code: error.code } : {}) };
    }
    return { ok: true, message: decodeStrict(canonicalGeneric(scopedMessage(original, normalized))) };
  });
  return { items };
}

/** claim.authorize: the proof of a Claim-scoped output or effect {assignment, message, resource?, effect?, require_completion?, staged?, output_type?}. @param {any} runtime @param {Record_} request */
async function claimAuthorize(runtime, request) {
  const options = { effect: request.effect === true, resource: request.resource, hasResource: has(request, "resource"), requireCompletion: request.require_completion ?? true };
  return (await openExecution(runtime, request).authorize(request.message, options)).proof;
}

/** claim.artifact: the Claim namespace and the artifact path of filename or base, after checking check_dir and check_file. @param {any} _runtime @param {Record_} request */
function claimArtifact(_runtime, request) {
  const assignment = normalizeAssignment(required(request, "assignment"));
  const handle = assignmentMember(assignment).handle;
  /** @type {{namespace: string, path: string | null}} */
  const result = { namespace: claimNamespace(claimIdentityOf(handle, assignment)), path: null };
  if (request.filename) result.path = scopedArtifactFilename(request.filename, handle, assignment);
  else if (typeof request.base === "string") result.path = claimArtifactPath(request.base, handle, assignment);
  if (request.check_file) assertClaimArtifactFile(request.check_file, request.check_dir ?? "", handle, assignment);
  else if (request.check_dir) assertClaimArtifactDirectory(request.check_dir, handle, assignment);
  return result;
}

/** effect.append: appends succeeded effects to the effects file {effects, file?, graph_identity?: {query, variables, response}} → {id?, lines}. @param {any} runtime @param {Record_} request */
function effectAppend(runtime, request) {
  /** @type {{id?: string, lines?: number}} */
  const result = {};
  const graph = request.graph_identity;
  if (graph != null) result.id = require("./work_queue_effects.cjs").graphEffectIdentity(graph.query ?? "", graph.variables ?? null, graph.response ?? null);
  /** @type {unknown[]} */
  const effects = request.effects ?? [];
  result.lines = appendClaimEffects(
    effects.map(effect => (plainObject(effect) ? effect : {})),
    request.file || effectsFilePath(runtime.env)
  );
  return result;
}

/** finish.failure-note: stages {claim_handle, messages, file?} as a failure note → {staged}. @param {any} runtime @param {Record_} request */
function failureNote(runtime, request) {
  if (typeof request.claim_handle !== "string" || !Array.isArray(request.messages)) throw queueError("request_invalid", "finish.failure-note requires claim_handle and messages");
  return { staged: stageFailureNote(request.claim_handle, request.messages, request.file || failureNotesPath(runtime.env)) };
}

module.exports = {
  assertContractTarget,
  ClaimDeniedError,
  ClaimExecution,
  queueEnabled,
  effectsFilePath,
  failureNotesPath,
  normalizeAssignment,
  assignmentMember,
  claimIdentityOf,
  claimNamespace,
  normalizeClaimScope,
  normalizeRuntimeMessage,
  scopedMessage,
  writesProhibited,
  checkClaimProof,
  claimArtifactPath,
  scopedArtifactFilename,
  assertClaimArtifactDirectory,
  assertClaimArtifactFile,
  runEventPayload,
  readClaimScopeContext,
  claimContextResult,
  newClaimExecution,
  openExecution,
  effectLine,
  appendClaimEffects,
  readClaimEffects,
  boundedEffects,
  failureNoteText,
  stageFailureNote,
  readFailureNotes,
  claimContext,
  claimNormalize,
  claimAuthorize,
  claimArtifact,
  effectAppend,
  failureNote,
};
