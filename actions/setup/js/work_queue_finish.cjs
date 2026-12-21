// @ts-check
"use strict";

// The finish step (`main("finish")`): publish one `finish` commit for this
// run's Dispatch and set work_queue_outcome. A routed request_continuation
// (workqueue or issue route) admits at most one successor Work beside its
// parent's Completion, matched to the manager's receipt and, under global
// safe-output authorization, to an admission decision. Ports finish.go
// (without its failure notes), continuation.go and cli_lifecycle.go
// rpcAssertBudget of pkg/workqueue.

const fs = require("node:fs");
const { LIMITS: RUNTIME_LIMITS, ENUMS: RUNTIME_ENUMS, PATTERNS, fields } = require("./work_queue_runtime_schema.cjs");
const { ENUMS, LIMITS } = require("./work_queue_schema.cjs");
const { queueError, plainError, decodeStrict, canonicalGeneric, canonicalValue, sha256Text, nodeId, utf8Length } = require("./work_queue_codec.cjs");
const { SHA256_HEX_PATTERN, closed, plainObject } = require("./work_queue_validate.cjs");
const { openClaim } = require("./work_queue_projection.cjs");
const { validateResourceValue, continuationChild } = require("./work_queue_graph.cjs");
const { finishOperations } = require("./work_queue_plan.cjs");
const { attemptsOf, policyAllowsWorker, jsonEnv } = require("./work_queue_runtime.cjs");
const { routeError, messageDigest, parseContinuationEvidence, readBoundAgentOutput, collectRoutedRequest, availableDepth } = require("./request_continuation_routes.cjs");
const { getPromptPath, renderTemplateFromFile } = require("./messages_core.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {import("./work_queue_runtime.cjs").Policy} Policy
 * @typedef {{route: string, maxDepth: number}} ContinuationConfig
 * @typedef {{message: string, message_sha256: string, index: number, receipt: WireRecord}} ContinuationEntry
 * @typedef {{
 *   config: ContinuationConfig,
 *   entry: ContinuationEntry | null,
 *   missing: boolean,
 *   verify?: ((child: WireRecord, claim: WireRecord) => void) | null,
 * }} FinishContinuations
 * @typedef {{decision: any, evidencePath: string, digest: string, deadline: number}} Admission
 */

const RECEIPT = fields("ContinuationReceipt");
const RECEIPT_MISMATCH = "continuation_receipt_mismatch";

/**
 * The compiled route of a routed worker finish step, or null when unrouted.
 * @param {Record<string, string | undefined>} env
 * @returns {ContinuationConfig | null}
 */
function readContinuationConfig(env) {
  const route = env.GH_AW_CONTINUATION_ROUTE ?? "";
  if (route === "") {
    return null;
  }
  if (!ENUMS.ContinuationRoute.includes(route)) {
    throw queueError("continuation_config_invalid", "GH_AW_CONTINUATION_ROUTE must be workqueue or issue");
  }
  const depth = env.GH_AW_CONTINUATION_MAX_DEPTH ?? "";
  if (depth !== "" && !PATTERNS.continuationDepth.test(depth)) {
    throw queueError("continuation_config_invalid", "GH_AW_CONTINUATION_MAX_DEPTH must be an integer 1..16");
  }
  return { route, maxDepth: depth === "" ? 1 : Number(depth) };
}

/**
 * The manager's accepted-request receipt of work_queue_continuations: a
 * bounded JSON array of at most one receipt; "" or [] is null.
 * @param {string} raw
 * @returns {WireRecord | null}
 */
function parseContinuationReceipt(raw) {
  if (raw === "") {
    return null;
  }
  let list;
  try {
    list = utf8Length(raw) > RUNTIME_LIMITS.continuationReceipts ? undefined : decodeStrict(raw);
  } catch {
    list = undefined;
  }
  if (list === undefined) {
    throw queueError("continuation_receipt_invalid", "work_queue_continuations is not bounded JSON");
  }
  if (!Array.isArray(list) || list.length > 1) {
    throw queueError("continuation_receipt_invalid", "work_queue_continuations must be an array of at most one receipt");
  }
  if (list.length === 0) {
    return null;
  }
  const record = list[0];
  if (!plainObject(record)) {
    throw queueError("continuation_receipt_invalid", "receipt must be an object");
  }
  try {
    closed(record, RECEIPT.required, RECEIPT.optional, "receipt", "continuation_receipt_invalid");
  } catch {
    throw queueError("continuation_receipt_invalid", "receipt fields are closed");
  }
  if (typeof record.claim_handle !== "string" || record.claim_handle === "" || typeof record.claim_id !== "string" || record.claim_id === "") {
    throw queueError("continuation_receipt_invalid", "receipt Claim identity is invalid");
  }
  if (typeof record.message_sha256 !== "string" || !SHA256_HEX_PATTERN.test(record.message_sha256) || !RUNTIME_ENUMS.ContinuationReceiptStatus.includes(record.status)) {
    throw queueError("continuation_receipt_invalid", "receipt digest or status is invalid");
  }
  if (Object.hasOwn(record, "issue")) {
    if (record.status !== "ready") {
      throw queueError("continuation_receipt_invalid", "only a ready receipt carries an approval Issue");
    }
    let kind;
    try {
      kind = validateResourceValue(record.issue).kind;
    } catch {
      kind = "";
    }
    if (kind !== "issue") {
      throw queueError("continuation_receipt_invalid", "receipt approval Issue is invalid");
    }
  }
  return record;
}

/**
 * continuation.assert-budget: {payload, continuation} within the Work payload
 * bound (the child size rule shared with the ledger).
 * @param {unknown} _runtime
 * @param {{payload?: unknown, continuation?: unknown}} request
 * @returns {null}
 */
function assertBudget(_runtime, { payload = null, continuation = null }) {
  if (utf8Length(canonicalGeneric(payload)) + utf8Length(canonicalGeneric(continuation)) > LIMITS.payloadBytes) {
    throw routeError("continuation_payload_too_large");
  }
  return null;
}

/**
 * This Claim's request through the bound evidence: no evidence and no agent
 * output is no request; output bytes without evidence are an error.
 * @param {Record<string, string | undefined>} env
 * @param {WireRecord} claim
 * @returns {{available: boolean, evidence: {run_id: string, run_attempt: number, sha256: string} | null, request: WireRecord | null}}
 */
function readContinuationRequest(env, claim) {
  const raw = env.GH_AW_CONTINUATION_EVIDENCE ?? "";
  const file = env.GH_AW_AGENT_OUTPUT ?? "";
  if (raw === "") {
    let size = 0;
    try {
      size = file === "" ? 0 : fs.statSync(file).size;
    } catch {
      // An unreadable output is no output.
    }
    if (size > 0) {
      throw queueError("continuation_evidence_invalid", "agent output exists without its bound continuation evidence");
    }
    return { available: false, evidence: null, request: null };
  }
  const evidence = parseContinuationEvidence(raw);
  const { output } = readBoundAgentOutput({ path: file, evidence: raw, context: { runId: env.GITHUB_RUN_ID, runAttempt: env.GITHUB_RUN_ATTEMPT } });
  const request = collectRoutedRequest(output.items, { assignment: { claims: [{ handle: claim.handle }] } });
  return { available: true, evidence, request };
}

/**
 * Matches the receipt to this Claim's request: the entry of a completed
 * request, missing for a completed request without a receipt, else neither.
 * @param {ContinuationConfig} config
 * @param {WireRecord | null} request
 * @param {WireRecord | null} receipt
 * @param {string | undefined} intent
 * @param {WireRecord} claim
 * @returns {{entry: ContinuationEntry | null, missing: boolean}}
 */
function matchContinuation(config, request, receipt, intent, claim) {
  if (receipt) {
    if (!request || request.claim_handle !== claim.handle || receipt.claim_handle !== claim.handle || receipt.claim_id !== claim.claim_id) {
      throw queueError(RECEIPT_MISMATCH, "receipt does not match a request of its original Claim");
    }
    if (request.message_sha256 !== receipt.message_sha256 || messageDigest(request.message) !== receipt.message_sha256) {
      throw queueError(RECEIPT_MISMATCH, "receipt message digest does not match the bound request");
    }
    const mismatch = config.route === "issue" ? receipt.status !== "ready" || !receipt.issue : Object.hasOwn(receipt, "issue");
    if (mismatch) {
      throw queueError(RECEIPT_MISMATCH, `receipt does not match the compiled ${config.route} route`);
    }
  }
  if (!request || intent !== "completed") {
    return { entry: null, missing: false };
  }
  if (!receipt) {
    return { entry: null, missing: true };
  }
  return { entry: { message: request.message, message_sha256: request.message_sha256, index: request.index, receipt }, missing: false };
}

/**
 * The successor following one parent's Completion: none at the depth limit,
 * else one Work built from trusted ledger state.
 * @param {Projection} state
 * @param {WireRecord} claim
 * @param {ContinuationEntry} entry
 * @param {ContinuationConfig} config
 * @param {Policy | null} policy
 * @returns {WireRecord | null}
 */
function continuationSuccessor(state, claim, entry, config, policy) {
  if (entry.receipt.claim_id !== claim.claim_id) {
    throw queueError(RECEIPT_MISMATCH, "receipt is bound to another Claim");
  }
  const parent = state.works[claim.work_id];
  let remaining = 0;
  if (config.route === "workqueue") {
    const available = availableDepth(config.maxDepth, parent.continuation ? parent.continuation.remaining : undefined);
    if ((available > 0 ? "ready" : "depth_limit") !== entry.receipt.status) {
      throw queueError(RECEIPT_MISMATCH, "receipt depth status disagrees with the ledger");
    }
    if (available <= 0) {
      return null;
    }
    remaining = available - 1;
  }
  if (!policy) {
    throw queueError("policy_missing", "continuation admission requires the compiled work queue policy");
  }
  if (!policyAllowsWorker(policy, parent.pool, parent.worker_profile)) {
    throw queueError("continuation_destination_invalid", `worker ${parent.worker_profile} or pool ${parent.pool} is no longer approved`);
  }
  const approval = config.route === "issue" ? validateResourceValue(entry.receipt.issue) : null;
  return continuationChild(parent, { route: config.route, message: entry.message, remaining }, approval);
}

/**
 * The operations of one finish commit for the Dispatch's open Claim:
 * Completion for a completed intent, else ClaimCancellation{worker_failed}
 * (with the staged failure note) plus the attempts rule; a routed
 * continuation adds at most one successor Work after the Completion.
 * @param {Projection} state
 * @param {string} dispatchId
 * @param {Record<string, string>} intents outcome by Claim handle
 * @param {Record<string, unknown[]>} effects
 * @param {Policy | null} policy
 * @param {FinishContinuations | null} continuations
 * @param {Record<string, string> | null} notes
 * @returns {any[]}
 */
function finishCommitOperations(state, dispatchId, intents, effects, policy, continuations, notes) {
  const attempts = attemptsOf(policy);
  const dispatch = state.dispatches[dispatchId];
  const claim = dispatch ? openClaim(state, dispatch) : null;
  if (dispatch && !claim) {
    return [];
  }
  /** @type {import("./work_queue_plan.cjs").FinishIntent} */
  const intent = claim ? { completed: intents[claim.handle] === "completed", effects: effects[claim.handle] ?? null, note: notes?.[claim.handle] ?? "" } : { completed: false };
  if (!claim || !intent.completed || !continuations || (!continuations.entry && !continuations.missing)) {
    return finishOperations(state, dispatchId, intent, attempts);
  }
  // Invalid effects are reported before continuation errors.
  canonicalGeneric(intent.effects ?? []);
  if (!continuations.entry) {
    throw queueError("continuation_receipt_missing", `completed Claim ${claim.handle} requested a continuation without an accepted receipt`);
  }
  const successor = continuationSuccessor(state, claim, continuations.entry, continuations.config, policy);
  if (!successor) {
    return finishOperations(state, dispatchId, intent, attempts);
  }
  const operations = finishOperations(state, dispatchId, { ...intent, successor, pendingLimit: policy?.pending_limit }, attempts);
  continuations.verify?.(operations[1], claim);
  return operations;
}

/**
 * The immutable facts one admission decision binds.
 * @param {WireRecord} child
 * @param {WireRecord} claim
 * @param {string} dispatchId
 * @param {string} repository
 * @param {{run_id: string, run_attempt: number, sha256: string}} evidence
 * @param {ContinuationEntry} entry
 * @returns {WireRecord}
 */
function admissionInputs(child, claim, dispatchId, repository, evidence, entry) {
  return {
    child,
    parent: { work_id: claim.work_id, claim_id: claim.claim_id, dispatch_id: dispatchId },
    repository,
    artifact: { run_id: evidence.run_id, run_attempt: evidence.run_attempt, sha256: evidence.sha256, index: entry.index },
    receipt: entry.receipt,
  };
}

/**
 * The global authorization requirement of a routed continuation, or null.
 * @param {WireRecord} handlerConfig
 * @returns {WireRecord | null}
 */
function admissionRequirement(handlerConfig) {
  const routed = handlerConfig.request_continuation;
  if (plainObject(routed) && plainObject(routed.authorization)) {
    return routed.authorization;
  }
  return plainObject(handlerConfig.authorization) ? handlerConfig.authorization : null;
}

/**
 * Authorizes request_continuation:admit for one successor in process; the
 * admission is bound to the canonical digest of its inputs.
 * @param {any} runtime
 * @param {WireRecord} requirement
 * @param {WireRecord} inputs
 * @param {WireRecord} handlerConfig
 * @param {ContinuationConfig} config
 * @returns {Promise<Admission>}
 */
async function authorizeContinuationAdmission(runtime, requirement, inputs, handlerConfig, config) {
  // The authorizer reads the members in Go's JSON order (sorted map keys).
  const sorted = (/** @type {unknown} */ value) => JSON.parse(canonicalGeneric(value));
  let result;
  try {
    result = await require("./continuation_admission_authorizer.cjs").authorizeAdmission({ requirement: sorted(requirement), inputs: sorted(inputs), handlerConfig: sorted(handlerConfig), config, core: runtime.core, env: runtime.env });
  } catch (error) {
    const failure = /** @type {any} */ error;
    throw queueError(failure?.reason_code ?? failure?.code ?? "continuation_authorization_failed", failure instanceof Error ? failure.message : String(failure));
  }
  return { decision: result.decision, evidencePath: result.evidencePath, digest: sha256Text(canonicalValue(inputs)), deadline: runtime.now() + result.remaining_validity_ms };
}

/**
 * Records the operation status of an admission; it never fails.
 * @param {any} runtime
 * @param {Admission | null | undefined} admission
 * @param {string} status
 */
async function recordAdmissionOutcome(runtime, admission, status) {
  if (!admission) {
    return;
  }
  try {
    await require("./continuation_admission_authorizer.cjs").recordAuthorizationOutcome({ evidencePath: admission.evidencePath, decision: admission.decision, operationStatus: status, core: runtime.core });
  } catch {
    // Recording is best effort.
  }
}

/**
 * Reads the routed request evidence and receipt for this Dispatch's Claim and,
 * under global authorization, authorizes its successor's admission now.
 * @param {any} runtime
 * @param {ReturnType<typeof import("./work_queue.cjs").openQueue>} queue
 * @param {string} dispatchId
 * @param {Record<string, string>} intents
 * @param {Record<string, unknown[]>} effects
 * @param {Policy | null} policy
 * @returns {Promise<{continuations: FinishContinuations, admission: Admission | null} | null>}
 */
async function prepareContinuations(runtime, queue, dispatchId, intents, effects, policy) {
  const config = readContinuationConfig(runtime.env);
  if (!config) {
    return null;
  }
  const { state } = await queue.read();
  const dispatch = state.dispatches[dispatchId];
  if (!dispatch) {
    throw queueError("work_queue_assignment_unknown", "the assigned Dispatch is not in the ledger");
  }
  const claim = state.claims[dispatch.claims[0]];
  const read = readContinuationRequest(runtime.env, claim);
  if (!read.available) {
    runtime.core.info("Work queue finish: no bound agent output; no continuation can be admitted");
  }
  const receipt = parseContinuationReceipt(runtime.env.GH_AW_WORK_QUEUE_CONTINUATIONS ?? "");
  const { entry, missing } = matchContinuation(config, read.request, receipt, intents[claim.handle], claim);
  /** @type {FinishContinuations} */
  const continuations = { config, entry, missing };
  const handlerConfig = jsonEnv(runtime.env, "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG") ?? {};
  if (!plainObject(handlerConfig)) {
    throw queueError("continuation_config_invalid", "safe-output handler configuration must be an object");
  }
  const requirement = admissionRequirement(handlerConfig);
  if (!requirement || !entry || !read.evidence) {
    return { continuations, admission: null };
  }
  const { owner, repo } = runtime.repository();
  const evidence = read.evidence;
  const inputsFor = (/** @type {WireRecord} */ child, /** @type {WireRecord} */ parent) => admissionInputs(child, parent, dispatchId, `${owner}/${repo}`, evidence, entry);
  // A finish already committed plans no successor here: recovery is a read.
  const operations = finishCommitOperations(state, dispatchId, intents, effects, policy, continuations, null);
  /** @type {Admission | null} */
  const admission = operations.length > 1 ? await authorizeContinuationAdmission(runtime, requirement, inputsFor(operations[1], claim), handlerConfig, config) : null;
  continuations.verify = (planned, parent) => {
    if (!admission || admission.digest !== sha256Text(canonicalValue(inputsFor(planned, parent)))) {
      throw queueError("continuation_authorization_scope_changed", "the successor no longer matches its authorized admission");
    }
    if (runtime.now() > admission.deadline) {
      try {
        require("./continuation_admission_authorizer.cjs").expireAdmission({ evidencePath: admission.evidencePath, decision: admission.decision });
      } catch {
        // Expiry evidence is best effort.
      }
      throw plainError("ERR_SAFE_OUTPUT_AUTHORIZATION: invalid_validity");
    }
  };
  return { continuations, admission };
}

/**
 * The committed successor of this Dispatch's completed Claim (zero or one).
 * @param {Projection} state
 * @param {FinishContinuations} continuations
 * @returns {Array<{handle: string, workId?: string, approvalIssue?: string}>}
 */
function continuationResults(state, continuations) {
  const receipt = continuations.entry?.receipt;
  const claim = receipt ? state.claims[receipt.claim_id] : null;
  if (!receipt || !claim) {
    return [];
  }
  const child = state.works[nodeId(state.works[claim.work_id].graph_id, `continuation:${claim.work_id}`)];
  if (child) {
    return [{ handle: receipt.claim_handle, workId: child.work_id, approvalIssue: receipt.issue ? String(receipt.issue.number) : "" }];
  }
  return receipt.status === "depth_limit" && claim.state === "completed" ? [{ handle: receipt.claim_handle }] : [];
}

/**
 * The approval Issue the manager created for this run, if any.
 * @param {Record<string, string | undefined>} env
 * @returns {string[]}
 */
function orphanApprovalIssues(env) {
  if (env.GH_AW_CONTINUATION_ROUTE !== "issue") {
    return [];
  }
  try {
    const receipt = parseContinuationReceipt(env.GH_AW_WORK_QUEUE_CONTINUATIONS ?? "");
    return receipt?.issue ? [String(receipt.issue.number)] : [];
  } catch {
    return [];
  }
}

/**
 * This run's finish outcomes by Claim handle; an invalid file fails every Claim.
 * @param {any} runtime
 * @returns {Record<string, string>}
 */
function finishOutcomes(runtime) {
  const { finishIntentPath, readFinishIntents } = require("./work_queue_intents.cjs");
  try {
    return Object.fromEntries(readFinishIntents(finishIntentPath(runtime.env)).map((/** @type {WireRecord} */ intent) => [intent.claim_handle, intent.outcome]));
  } catch (error) {
    runtime.core.warning(`Work queue finish intents are invalid; every Claim fails: ${error instanceof Error ? error.message : String(error)}`);
    return {};
  }
}

/**
 * main("finish"): settles this run's Dispatch in one finish commit.
 * @param {any} runtime
 * @param {{requireAssignment?: boolean}} [options]
 */
async function runFinishStep(runtime, { requireAssignment = false } = {}) {
  // The finish step resolves its assignment without a declared role.
  const assignment = require("./aw_context.cjs").readInboundWorkQueueAssignment(runtime.event());
  if (!assignment) {
    if (requireAssignment) {
      throw plainError("work_queue_assignment_required");
    }
    runtime.core.info("Work queue finish: this run has no work_queue_assignment");
    return;
  }
  if (runtime.staged()) {
    runtime.core.info("Work queue finish: staged preview; no finish commit published");
    return;
  }
  const dispatchId = assignment.dispatch_id;
  const policy = runtime.policy();
  const intents = finishOutcomes(runtime);
  const claimFiles = require("./work_queue_claim.cjs");
  const effects = Object.fromEntries(Object.entries(claimFiles.readClaimEffects(claimFiles.effectsFilePath(runtime.env))).map(([handle, entries]) => [handle, claimFiles.boundedEffects(entries, handle, runtime)]));
  const notes = claimFiles.readFailureNotes(claimFiles.failureNotesPath(runtime.env), runtime);
  /** @type {{continuations: FinishContinuations, admission: Admission | null} | null} */
  let prepared = null;
  let published;
  try {
    const queue = runtime.queue("worker");
    prepared = await prepareContinuations(runtime, queue, dispatchId, intents, effects, policy);
    const continuations = prepared?.continuations ?? null;
    published = await queue.queueStore.publish(runtime.actor("worker"), "finish", { dispatch_id: dispatchId }, state => finishCommitOperations(state, dispatchId, intents, effects, policy, continuations, notes));
  } catch (error) {
    await recordAdmissionOutcome(runtime, prepared?.admission, "skipped");
    const orphans = orphanApprovalIssues(runtime.env);
    if (orphans.length > 0) {
      runtime.core.warning(`Work queue finish was not published; continuation approval Issue(s) #${orphans.join(", #")} pin no successor and cannot release work.`);
    }
    throw error;
  }
  await recordAdmissionOutcome(runtime, prepared?.admission, published.committed && !published.recovered ? "confirmed" : "skipped");
  const { state } = published;
  const claim = state.claims[state.dispatches[dispatchId].claims[0]];
  const outcome = claim?.state === "completed" ? "completed" : "failed";
  const results = published.committed && prepared ? continuationResults(state, prepared.continuations) : [];
  runtime.core.setOutput("work_queue_outcome", outcome);
  if (outcome === "failed") {
    runtime.core.warning("Work queue Claim did not complete; the queue transaction may have succeeded but the worker result is failed. Check safe-output staging and the Claim outcome.");
  }
  const progress = !published.committed ? "nothing to finish" : published.recovered ? "already committed" : "committed";
  runtime.core.info(`Work queue finish: ${dispatchId} ${outcome} (${progress})`);
  for (const result of results) {
    if (result.workId) {
      runtime.core.info(`Work queue continuation of ${result.handle}: queued Work ${result.workId}${result.approvalIssue ? ` awaiting approval Issue #${result.approvalIssue}` : ""}`);
    } else {
      runtime.core.info(`Work queue continuation of ${result.handle}: depth limit reached; no successor queued`);
    }
  }
  const completed = outcome === "completed" ? 1 : 0;
  const text = renderTemplateFromFile(getPromptPath("work_queue_reconciliation_summary.md"), { completed_claims: String(completed), failed_claims: String(1 - completed) });
  await runtime.core.summary.addRaw(`${text.trimEnd()}\n\n\n`).write();
  if (policy) {
    let client;
    try {
      client = runtime.github("projector");
    } catch (error) {
      runtime.core.warning(`Work queue Issue projection failed: ${error instanceof Error ? error.message : String(error)}`);
      return;
    }
    await require("./work_queue_issues.cjs").projectQueueIssues(runtime, client, policy, state);
  }
}

module.exports = {
  readContinuationConfig,
  parseContinuationReceipt,
  assertBudget,
  finishCommitOperations,
  runFinishStep,
};
