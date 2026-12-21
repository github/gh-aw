// @ts-check
"use strict";

// Trusted queue controls (the controls step): staged submit and dispatch_next
// intents become ledger requests, dispatch_next launches one worker per
// committed Dispatch, and every intent yields a control receipt. Also the
// control receipts, error classification and the read-only dependency
// resolver of external edges, subjects and trackers. Ports control.go,
// control_errors.go, receipts.go, cli_control.go and dependency_resolver.go of
// pkg/workqueue.

const { ENUMS, LIMITS: RUNTIME_LIMITS, PATTERNS } = require("./work_queue_runtime_schema.cjs");
const { LIMITS } = require("./work_queue_schema.cjs");
const { InputError, queueError, plainError, errorCode, canonicalGeneric, decodeStrict, hashBytes, utf8Compare, utf8Length, sortedKeys } = require("./work_queue_codec.cjs");
const { closed, has, memberInt, memberString, parseSafeInteger, plainObject } = require("./work_queue_validate.cjs");
const { openClaim, dispatchOrder } = require("./work_queue_projection.cjs");
const { gateKey } = require("./work_queue_graph.cjs");
const { dispatchTurns } = require("./work_queue_selection.cjs");
const { launchOperations } = require("./work_queue_plan.cjs");
const { OLDER_LEDGER_RECOVERY } = require("./work_queue_replay.cjs");
const { attemptsOf, httpStatus, rest } = require("./work_queue_runtime.cjs");
const { INTENT_VERSION, controlIntentPath, readStagedIntentBatch, validatePreparedPlanIntentBatch, normalizeDispatchParameters, normalizeSubmitParameters, poolEnvOf, workerSubmitAllowed } = require("./work_queue_intents.cjs");
const { buildAwContext, resolveWorkQueueRuntime } = require("./aw_context.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { matchRepositoryRole, resolveRepositoryRole } = require("./check_permissions_utils.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {import("./work_queue_runtime.cjs").Policy} Policy
 * @typedef {ReturnType<typeof import("./work_queue_runtime.cjs").createRuntime>} Runtime
 * @typedef {{dispatch_id: string, state: string, reason?: string}} LaunchReceipt
 * @typedef {{intent_id?: unknown, request_id?: string, commit_id?: string, status: string, reason?: string, dispatches?: number, launches?: LaunchReceipt[]}} ControlReceipt
 * @typedef {{role: string, assignment: {version: number, dispatch_id: string} | null}} QueueRole
 * @typedef {{host: string, repository: string}} DependencyScope
 * @typedef {{scopes: DependencyScope[], getClient(scope: DependencyScope): {client: any, collaborators: boolean} | null}} DependencyResolver
 * @typedef {{resource: WireRecord, binding?: WireRecord, observation?: WireRecord, error?: string}} DependencyResult
 * @typedef {{runtime: Runtime, payload: Record<string, any>, config: Record<string, any>, policy?: Policy | null, role?: string, roleSet?: boolean,
 *   requireAssignment?: boolean, staged?: boolean, resolver?: DependencyResolver | null, dispatchClient?: any}} ControlOptions
 */

const LEGACY_FIELD_RECOVERY =
  "Do not reset the queue for this error alone. Check the ledger version and the rejected record. If you confirm a v5 ledger with the retired fairness_key or per_account_limit protocol fields, follow the work-queue reference (Older ledgers).";

/** Operator explanations of queue control failure codes, shown in step summaries. */
const CONTROL_ERROR_EXPLANATIONS = Object.freeze({
  request_invalid: `The queue request or one of its operations is malformed. Inspect the staged intent and the compiled policy. ${LEGACY_FIELD_RECOVERY}`,
  unauthorized_operation: "This job's queue role cannot publish the requested operation. Check the workflow's tools.work-queue role; dispatchers claim Work, workers settle only their own bound Claims.",
  actor_unauthorized: "The publishing job belongs to another repository than the queue. Queue writes come only from workflows of the queue's own repository.",
  unsupported_protocol: `Check the compiled policy version and the ledger head. Recompile and publish workflows with an outdated policy; do not reset a v6 ledger. ${OLDER_LEDGER_RECOVERY}`,
  ledger_invalid: "The queue ledger failed validation. Inspect the work-queue branch history; do not delete the queue.",
  checkpoint_invalid: `The queue checkpoint failed validation. For a damaged v6 checkpoint, inspect the work-queue branch history and restore the last valid ledger from Git. ${LEGACY_FIELD_RECOVERY}`,
  cas_exhausted: "The queue branch changed on every publication attempt. Concurrent writers are active; the next run re-plans against the new head.",
  ledger_limit: "The ledger reached its byte bound. Run agentics-maintenance to checkpoint the queue.",
  repository_unavailable: "The queue repository could not be read with the selected token. Check the token's contents permission on this repository.",
  policy_missing: "The compiled work queue policy environment is missing. Recompile the workflow so GH_AW_WORK_QUEUE_POLICY is emitted.",
  policy_invalid: "The compiled work queue policy environment is invalid. Fix .github/workflows/aw.json work_queue settings and recompile.",
  pool_invalid: "The requested pool is not configured. Declare it in .github/workflows/aw.json work_queue.pools and recompile.",
  work_queue_profile_not_approved: "The requested worker profile is not configured for the pool. Mark the worker workflow with tools.work-queue.worker: true and recompile.",
  work_queue_pending_limit: "The pool already holds its configured pending_limit of available and claimed Work. Let workers drain the pool or raise work_queue.pending_limit in aw.json.",
  work_queue_graph_limit: "The submission exceeds the bounded number of Work nodes per request. Split the graph into smaller submissions.",
  work_queue_intent_invalid: "A staged queue intent is malformed. Inspect the work_queue_* tool calls of the agent run.",
  work_queue_plan_intent_batch_invalid: "The staged plan is incomplete or mixed with other intents. Stage exactly one submit and one dispatch_next from the plan.",
  work_queue_dispatch_budget_exceeded: "The dispatch request exceeds this run's dispatch budget. Lower max_dispatches or raise safe-outputs.dispatch-workflow.max.",
  work_queue_dispatcher_intents_missing: "The dispatcher staged no queue intents. Inspect the preparation step and tool-denial logs.",
  work_queue_control_claim_not_authorized: "The worker has no open Claim bound to this run, so it cannot submit child Work.",
  work_queue_worker_dispatch_unsupported: "Workers cannot claim Work; only dispatcher workflows publish dispatch_next.",
  work_queue_worker_submit_disabled: "This worker cannot submit child Work because tools.work-queue.allow-submit is false.",
  work_queue_dispatch_ref_missing: "No dispatch ref is configured. Set safe-outputs.dispatch-workflow target-ref or run the dispatcher on a branch.",
  work_queue_worker_not_allowlisted:
    "No worker profile of the pool is in this dispatcher's compiled safe-outputs.dispatch-workflow allowlist. Add the worker to dispatch-workflow workflows and recompile; other profiles are never claimed or launched.",
  work_queue_launch_unverified:
    "This run is not the exact worker run its dispatcher recorded launching (run, workflow, event or revision differ, or no launch is recorded yet). It neither binds the Dispatch nor receives its Claims; maintenance releases an unbound Dispatch.",
  external_admission_unverified: "An external dependency, subject or backing Issue could not be identified. Check the reference and the dependency read credentials.",
  work_missing: "The request references Work that is not in the queue.",
  ownership_conflict: "The Work is no longer available; another dispatch claimed or settled it first.",
  dispatch_state_conflict: "The Dispatch already advanced past this transition.",
  run_binding_conflict: "The Dispatch is bound to another run. Only the bound run may settle its Claims.",
  claim_scope_invalid: "The operation is outside the bound run's Claim scope.",
  resource_limit: "The queue operation exceeded a bounded protocol limit. Reduce the batch or payload size.",
  assignment_limit: "The Work payload plus predecessor effects cannot fit one worker assignment. Reduce the payload or the number of predecessors.",
  dependency_invalid: "A Work dependency is invalid: predecessors must already exist in the same graph and pool.",
  dependency_cycle: "The submitted Work graph contains a cycle.",
  graph_invalid: "The submitted graph is invalid: node keys must be unique and a graph stays in one pool.",
  resource_invalid: "A GitHub resource reference is not fully identified.",
  issue_binding_conflict: "The approval Issue already has a successor.",
  tracker_binding_conflict: "The tracker already belongs to other Work.",
  work_identity_invalid: "The Work identity does not match its graph_id and node_key.",
  work_invalid: "The Work payload or replacement reference is invalid.",
  staged_queue_intents_invalid: "The staged queue intents could not be read. Inspect the work_queue_* tool calls of the agent run.",
  queue_control_github_access_denied: "GitHub denied the queue API request (HTTP 403). Inspect the rate-limit and SSO diagnostics before changing token permissions.",
  queue_control_github_authentication_failed: "GitHub rejected the credential (HTTP 401). Check that the selected token is present and valid; never print the token.",
  queue_control_github_not_found: "GitHub could not find the requested queue resource (HTTP 404). Check the repository and the selected token's access.",
  queue_control_github_rate_limited: "GitHub rate-limited the queue request. The next scheduled run retries against the current ledger.",
  queue_control_github_api_unavailable: "GitHub returned a server error. The next run re-reads the ledger before retrying.",
  queue_control_github_transport_failed: "The GitHub client failed before receiving an HTTP response. The next run re-reads the ledger before retrying.",
  queue_control_github_request_rejected: "GitHub rejected the queue API request (HTTP 422). Verify the worker workflow, ref and input schema.",
  queue_control_dispatch_ref_missing: "GitHub could not find the dispatch ref. Check safe-outputs.dispatch-workflow target-ref.",
  queue_control_dispatch_inputs_mismatch: "The worker workflow does not accept the work_queue_assignment input. Recompile and publish the worker.",
  queue_control_dispatch_trigger_missing: "The worker workflow has no workflow_dispatch trigger. Recompile and publish the queue worker.",
});

const UNCLASSIFIED = "queue_control_authority_or_publication_failed";
// The message of a transport failure raised by work_queue_runtime.cjs rest/graphql.
const TRANSPORT_FAILURE = /^GitHub API \S+ .* failed before a response$/s;
const LOGIN_PATTERN = /^[A-Za-z0-9](?:[A-Za-z0-9]|-(?=[A-Za-z0-9])){0,38}$/;
const RATE_LIMIT_MESSAGES = ["API rate limit exceeded", "You have exceeded a secondary rate limit", "You have triggered an abuse detection mechanism"];
const NOT_ACCESSIBLE_MESSAGES = ["Resource not accessible by integration", "Resource not accessible by personal access token"];

/** The operator explanation of a control error code. @param {string} code @returns {string} */
function controlErrorExplanation(code) {
  return Object.hasOwn(CONTROL_ERROR_EXPLANATIONS, code)
    ? CONTROL_ERROR_EXPLANATIONS[/** @type {keyof typeof CONTROL_ERROR_EXPLANATIONS} */ code]
    : "The queue control failed for an unclassified reason. Inspect the ledger with DEBUG=workqueue:*; raw exception details are withheld to protect credentials and task data.";
}

/** A rate-limit header as a nonnegative safe integer, else null. @param {unknown} value @returns {number | null} */
function controlHeaderInteger(value) {
  const text = value === undefined || value === null ? "" : String(value);
  return PATTERNS.controlHeaderInteger.test(text) ? parseSafeInteger(text) : null;
}

/** Classifies a queue control failure: a known code or message, else the GitHub failure of work_queue_runtime.cjs rest/graphql.
 * @param {any} error @returns {string} */
function controlErrorCode(error) {
  const code = errorCode(error);
  if (code !== "" && Object.hasOwn(CONTROL_ERROR_EXPLANATIONS, code)) {
    return code;
  }
  const message = error instanceof Error ? error.message : String(error);
  if (Object.hasOwn(CONTROL_ERROR_EXPLANATIONS, message)) {
    return message;
  }
  const graphQLErrors = Array.isArray(error?.errors) ? error.errors : [];
  if (graphQLErrors.length <= 50 && graphQLErrors.some(/** @param {any} item */ item => item?.type === "RATE_LIMITED")) {
    return "queue_control_github_rate_limited";
  }
  const status = httpStatus(error);
  if (status === undefined) {
    return TRANSPORT_FAILURE.test(message) ? "queue_control_github_transport_failed" : UNCLASSIFIED;
  }
  const dataMessage = typeof error.data?.message === "string" && utf8Length(error.data.message) <= 8192 ? error.data.message : "";
  const headers = plainObject(error.headers) ? error.headers : {};
  if (status === 401) {
    return "queue_control_github_authentication_failed";
  }
  if (status === 403) {
    const rateLimited = controlHeaderInteger(headers["x-ratelimit-remaining"]) === 0 && !NOT_ACCESSIBLE_MESSAGES.includes(dataMessage);
    const limited = rateLimited || controlHeaderInteger(headers["retry-after"]) !== null || RATE_LIMIT_MESSAGES.some(prefix => dataMessage.startsWith(prefix));
    return limited ? "queue_control_github_rate_limited" : "queue_control_github_access_denied";
  }
  if (status === 404 || status === 429 || (status >= 500 && status <= 599)) {
    return status === 404 ? "queue_control_github_not_found" : status === 429 ? "queue_control_github_rate_limited" : "queue_control_github_api_unavailable";
  }
  if (status !== 422) {
    return UNCLASSIFIED;
  }
  if (dataMessage.startsWith("No ref found for:")) {
    return "queue_control_dispatch_ref_missing";
  }
  if (dataMessage.startsWith("Unexpected inputs provided:")) {
    return "queue_control_dispatch_inputs_mismatch";
  }
  return dataMessage === "Workflow does not have 'workflow_dispatch' trigger" ? "queue_control_dispatch_trigger_missing" : "queue_control_github_request_rejected";
}

/** A control receipt in Go member order (intent_id, request_id, commit_id, status, reason, dispatches, launches); empty members are omitted.
 * @param {unknown} intentId @param {{request_id?: string, commit_id?: string, status?: string, reason?: string, dispatches?: number}} [fields] @returns {ControlReceipt} */
function controlReceipt(intentId, { request_id, commit_id, status = "committed", reason, dispatches } = {}) {
  /** @type {any} */
  const receipt = intentId === undefined || intentId === null ? {} : { intent_id: intentId };
  Object.assign(receipt, request_id ? { request_id } : {}, commit_id ? { commit_id } : {}, { status }, reason ? { reason } : {});
  return dispatches === undefined ? receipt : Object.assign(receipt, { dispatches, launches: [] });
}

/** The receipt of an intent that committed nothing. @param {string} reason @param {unknown} [intentId] @returns {ControlReceipt} */
function blockedReceipt(reason, intentId) {
  return controlReceipt(intentId, { status: "blocked", reason });
}

/** The work_queue_requests output and its step summary. Only blocked intents fail the step; a failed launch returned its Work to the pool.
 * @param {ControlReceipt[]} receipts @param {number} remaining */
function newControlResult(receipts, remaining) {
  const blocked = receipts.filter(receipt => receipt.status === "blocked");
  const launches = receipts.flatMap(receipt => receipt.launches ?? []);
  const started = launches.filter(launch => launch.state === "started").length;
  const lines = [
    "## Work queue controls",
    "",
    `Status: **${blocked.length > 0 ? "Blocked" : "Committed"}**`,
    "",
    `- Committed requests: ${receipts.length - blocked.length}`,
    `- Blocked intents: ${blocked.length}`,
    `- Started launches: ${started}`,
    `- Failed launches returned to the pool: ${launches.length - started}`,
    ...blocked.map(receipt => `- Blocked (\`${receipt.reason}\`): ${controlErrorExplanation(receipt.reason ?? "")}`),
    ...launches.filter(launch => launch.state === "launch_failed").map(launch => `- Launch of \`${launch.dispatch_id}\` failed (\`${launch.reason}\`); its Work is available again.`),
  ];
  const status = blocked.length > 0 ? "blocked" : "committed";
  return { version: INTENT_VERSION, success: blocked.length === 0, status, receipts, remaining_dispatches: remaining, summary: lines.join("\n") };
}

/** The step failure of an unsuccessful control result. @param {ControlReceipt[]} receipts @returns {string} */
function controlFailure(receipts) {
  if (receipts.some(receipt => receipt.reason === "work_queue_dispatcher_intents_missing")) {
    return "Work queue dispatcher produced no control intents; inspect the preparation step and tool-denial logs.";
  }
  const reasons = [...new Set(receipts.filter(receipt => receipt.status === "blocked").map(receipt => receipt.reason))];
  return `Work queue controls blocked: ${reasons.join(", ")}. Inspect the work_queue_requests output and step summary.`;
}

/** Whether token is usable as a credential (validToken of the control adapter). @param {string} token */
function dependencyReadToken(token) {
  return token !== "" && token.length <= 16384 && !/[\x00-\x1f\x7f]/.test(token);
}

/** GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS: at most 64 "owner/repo" → GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_<n>, by lowercased repository.
 * @param {string} raw @returns {Map<string, {repository: string, variable: string}>} */
function dependencyCredentialBindings(raw) {
  const bindings = new Map();
  if (raw === "") {
    return bindings;
  }
  const record = decodeStrict(raw);
  if (!plainObject(record) || Object.keys(record).length > 64) {
    throw plainError("E001: work_queue_dependency_credentials_invalid");
  }
  for (const repository of sortedKeys(record)) {
    const variable = record[repository];
    if (!PATTERNS.dependencyCredentialRepo.test(repository) || typeof variable !== "string" || !PATTERNS.dependencyCredentialEnvVar.test(variable)) {
      throw plainError("work_queue_dependency_credentials_invalid");
    }
    if (bindings.has(repository.toLowerCase())) {
      throw plainError("work_queue_dependency_credentials_conflict");
    }
    bindings.set(repository.toLowerCase(), { repository, variable });
  }
  return bindings;
}

/** The job's dependency resolver: its own repository through jobClient, plus every repository bound to a dependency read token.
 * @param {Pick<Runtime, "env" | "repository" | "newGitHub">} runtime @param {any} jobClient @returns {DependencyResolver} */
function newCompilerDependencyResolver(runtime, jobClient) {
  const { env } = runtime;
  /** @param {string} raw */
  const absolute = raw => {
    try {
      return new URL(raw);
    } catch {
      throw plainError("Invalid URL");
    }
  };
  const server = absolute(env.GITHUB_SERVER_URL || "https://github.com");
  const serverHost = server.hostname.toLowerCase();
  const api = absolute(env.GITHUB_API_URL || (serverHost === "github.com" ? "https://api.github.com" : `https://${serverHost}/api/v3`));
  const apiHost = api.hostname.toLowerCase();
  if ([server, api].some(url => url.protocol !== "https:" || url.username !== "" || url.password !== "") || (apiHost !== serverHost && apiHost !== `api.${serverHost}`)) {
    throw plainError("work_queue_dependency_host_invalid");
  }
  const bindings = dependencyCredentialBindings(env.GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS ?? "");
  const { owner, repo } = runtime.repository();
  const own = `${owner}/${repo}`.toLowerCase();
  const repositories = new Map([[own, `${owner}/${repo}`]]);
  for (const [key, binding] of bindings) {
    repositories.set(key, binding.repository);
  }
  const scopes = [...repositories.values()].map(repository => ({ host: serverHost, repository })).sort((a, b) => utf8Compare(a.repository, b.repository));
  /** @type {Map<string, {client: any, collaborators: boolean}>} */
  const clients = new Map();
  return {
    scopes,
    getClient(scope) {
      const key = scope.repository.toLowerCase();
      if (!scopes.some(candidate => candidate.host === scope.host && candidate.repository.toLowerCase() === key)) {
        throw plainError("external_not_allowlisted");
      }
      const binding = bindings.get(key);
      const token = binding ? (env[binding.variable] ?? "") : "";
      if (clients.has(key) || (token === "" && key !== own)) {
        return clients.get(key) ?? null;
      }
      if (token !== "" && !dependencyReadToken(token)) {
        throw plainError("work_queue_dependency_credentials_invalid");
      }
      clients.set(key, { client: token === "" ? jobClient : runtime.newGitHub(token), collaborators: token === "" });
      return clients.get(key) ?? null;
    },
  };
}

/** The stable key of an external reference, with or without its numeric identities. @param {WireRecord} resource @returns {string} */
function dependencyKey(resource) {
  const { nativeID } = require("./work_queue_dispatcher.cjs");
  /** @type {(record: WireRecord, copied: string[]) => string} */
  const canonical = (record, copied) => {
    // A member copied from an absent resource field is JavaScript undefined, which canonical rejects.
    if (copied.some(field => !has(resource, field))) {
      throw queueError("codec_invalid", "expected JSON data");
    }
    return canonicalGeneric(record);
  };
  if (has(resource, "repository_id") && has(resource, "resource_id")) {
    const repositoryId = nativeID(resource.repository_id, "external repository ID");
    const resourceId = nativeID(resource.resource_id, "external resource ID");
    return canonical({ host: resource.host, repository_id: repositoryId, resource_id: resourceId, kind: resource.kind, condition: resource.condition }, ["host", "kind", "condition"]);
  }
  if (typeof resource.repository !== "string") {
    throw queueError("request_invalid", "resource.repository must be a string");
  }
  const number = nativeID(resource.number, "external resource number");
  return canonical({ kind: resource.kind, host: resource.host, condition: resource.condition, repository: resource.repository.toLowerCase(), number }, ["kind", "host", "condition"]);
}

/** The readable repository scope of a reference. @param {DependencyScope[]} scopes @param {WireRecord} resource @returns {DependencyScope} */
function allowedScope(scopes, resource) {
  const name = memberString(resource, "repository");
  if ((resource.kind !== "issue" && resource.kind !== "pull_request") || typeof resource.host !== "string" || !PATTERNS.dependencyHost.test(resource.host) || !PATTERNS.dependencyRepo.test(name)) {
    throw plainError("external_resource_invalid");
  }
  require("./work_queue_dispatcher.cjs").nativeID(resource.number, "external resource number");
  if (!(resource.kind === "issue" ? ["completed", "closed", "approved"] : ["merged"]).includes(resource.condition)) {
    throw plainError("external_condition_invalid");
  }
  const scope = scopes.find(candidate => candidate.host === resource.host && candidate.repository.toLowerCase() === name.toLowerCase());
  if (!scope) {
    throw plainError("external_not_allowlisted");
  }
  return scope;
}

/** The Observation fields of an Issue or pull request read; ready is the only satisfying state. @param {WireRecord} resource @param {WireRecord} data @returns {WireRecord} */
function dependencyPredicate(resource, data) {
  if (resource.kind === "issue") {
    if (has(data, "pull_request")) {
      throw plainError("external_resource_type_mismatch");
    }
    if (data.state !== "closed") {
      return data.state === "open" ? { state: "waiting", state_reason: "reopened" } : { state: "unknown" };
    }
    const reason = data.state_reason === "completed" || data.state_reason === "not_planned" ? { state_reason: data.state_reason } : {};
    if (resource.condition === "closed" || data.state_reason === "completed") {
      return { state: "ready", ...reason };
    }
    return data.state_reason === "not_planned" ? { state: "failed", ...reason } : { state: "unknown" };
  }
  const merged = data.merged;
  if (typeof merged !== "boolean") {
    return { state: "unknown" };
  }
  if (merged) {
    const sha = data.merge_commit_sha;
    return typeof sha === "string" && PATTERNS.gitRevision.test(sha) ? { state: "ready", merged, merge_commit: sha } : { state: "unknown", merged };
  }
  return { state: data.state === "closed" ? "failed" : data.state === "open" ? "waiting" : "unknown", merged };
}

/** A positive decimal account ID, or "". @param {unknown} value @returns {string} */
function dependencyAccountID(value) {
  if (typeof value === "number") {
    return Number.isSafeInteger(value) && value > 0 ? String(value) : "";
  }
  return typeof value === "string" && PATTERNS.dependencyAccount.test(value) ? value : "";
}

/** The Observation fields of an approval gate: only a User with write, maintain or admin permission closing the Issue as completed
 * approves it; a bot or non-writer close fails, and missing closer evidence or an indeterminate permission read stays unknown.
 * @param {WireRecord} data @param {(login: string) => Promise<any>} permissionOf @returns {Promise<WireRecord>} */
async function dependencyApproval(data, permissionOf) {
  if (has(data, "pull_request")) {
    throw plainError("external_resource_type_mismatch");
  }
  if (data.state !== "closed") {
    return data.state === "open" ? { state: "waiting", state_reason: "reopened" } : { state: "unknown" };
  }
  if (data.state_reason === "not_planned") {
    return { state: "failed", state_reason: "not_planned" };
  }
  const closer = data.closed_by;
  if (data.state_reason !== "completed" || !plainObject(closer) || typeof closer.type !== "string") {
    return { state: "unknown" };
  }
  const failed = { state: "failed", state_reason: "completed" };
  if (closer.type !== "User") {
    return failed;
  }
  const id = dependencyAccountID(closer.id);
  if (id === "" || typeof closer.login !== "string" || !LOGIN_PATTERN.test(closer.login)) {
    return { state: "unknown" };
  }
  let permission;
  try {
    permission = await permissionOf(closer.login);
  } catch (error) {
    if (error instanceof Error && error.message === "external_read_budget_exhausted") {
      throw error;
    }
    return { state: "unknown" };
  }
  const user = plainObject(permission) && plainObject(permission.user) ? permission.user : null;
  if (!user || dependencyAccountID(user.id) !== id || typeof user.login !== "string" || user.login.toLowerCase() !== closer.login.toLowerCase() || typeof permission.permission !== "string") {
    return { state: "unknown" };
  }
  return matchRepositoryRole(resolveRepositoryRole(permission), [...ENUMS.DependencyApproverRole]) ? { state: "ready", state_reason: "completed", approved_by: id } : failed;
}

/** The external_* code of an unreadable reference. @param {unknown} error @returns {string} */
function dependencyFailureCode(error) {
  if (error instanceof InputError && PATTERNS.dependencyExternalCode.test(error.message)) {
    return error.message;
  }
  const status = httpStatus(error);
  if (status === 401 || status === 403) {
    return "external_access_denied";
  }
  return status === 404 ? "external_not_found" : status === 429 ? "external_rate_limited" : "external_unavailable";
}

/** Reads at most maxResources distinct references with maxReads API reads; each result carries its binding and Observation, or the
 * code it failed with (API failures never fail the call).
 * @param {DependencyResolver} resolver @param {WireRecord[]} resources @param {number} maxResources @param {number} maxReads
 * @returns {Promise<{results: Map<string, DependencyResult>, reads: number}>} */
async function resolveDependencies(resolver, resources, maxResources, maxReads) {
  if (maxResources < 1 || maxResources > 256 || maxReads < 1 || maxReads > 512) {
    throw plainError("external_resolver_budget_invalid");
  }
  /** @type {Map<string, WireRecord>} */
  const normalized = new Map();
  for (const resource of resources) {
    normalized.set(dependencyKey(resource), resource);
  }
  if (normalized.size > maxResources) {
    throw plainError("external_resolver_budget_exceeded");
  }
  let reads = 0;
  const spend = () => {
    if (reads >= maxReads) {
      throw plainError("external_read_budget_exhausted");
    }
    reads++;
  };
  /** @type {Map<string, WireRecord>} */
  const repositories = new Map();
  /** @type {Map<string, DependencyResult>} */
  const results = new Map();
  for (const [key, resource] of normalized) {
    try {
      results.set(key, { resource, ...(await resolveOne(resolver, resource, repositories, spend)) });
    } catch (error) {
      results.set(key, { resource, error: dependencyFailureCode(error) });
    }
  }
  return { results, reads };
}

/** Reads and verifies one reference; spend charges one API read. @param {DependencyResolver} resolver @param {WireRecord} resource
 * @param {Map<string, WireRecord>} repositories @param {() => void} spend @returns {Promise<{binding: WireRecord, observation: WireRecord}>} */
async function resolveOne(resolver, resource, repositories, spend) {
  const { nativeID } = require("./work_queue_dispatcher.cjs");
  const scope = allowedScope(resolver.scopes, resource);
  const client = resolver.getClient(scope);
  if (!client) {
    throw plainError("external_read_credentials_missing");
  }
  const [owner, repo] = scope.repository.split("/");
  const base = `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`;
  /** @param {string} route @returns {Promise<any>} */
  const read = async route => {
    spend();
    return (await rest(client.client, "GET", route, { apiVersion: true, timeoutMs: 15000 })) ?? {};
  };
  const repoKey = scope.repository.toLowerCase();
  if (!repositories.has(repoKey)) {
    repositories.set(repoKey, await read(base));
  }
  const repository = repositories.get(repoKey) ?? {};
  const fullName = repository.full_name;
  if (typeof fullName !== "string" || fullName.toLowerCase() !== repoKey) {
    throw plainError("external_redirect_not_allowlisted");
  }
  const repositoryId = nativeID(repository.id, "external repository ID");
  if (has(resource, "repository_id") && nativeID(resource.repository_id, "native ID") !== repositoryId) {
    throw plainError("external_identity_mismatch");
  }
  const number = nativeID(resource.number, "external resource number");
  const data = await read(`${base}${resource.kind === "issue" ? "/issues/" : "/pulls/"}${number}`);
  const resourceId = nativeID(data.id, "external resource ID");
  if (nativeID(data.number, "external resource number") !== number || (has(resource, "resource_id") && nativeID(resource.resource_id, "native ID") !== resourceId)) {
    throw plainError("external_identity_mismatch");
  }
  if (resource.kind === "pull_request") {
    const baseRepo = data.base?.repo;
    const id = plainObject(baseRepo) ? memberInt(baseRepo, "id") : null;
    if (id === null || String(id) !== repositoryId) {
      throw plainError("external_resource_type_mismatch");
    }
  }
  const binding = { kind: resource.kind, host: resource.host, repository: fullName, repository_id: repositoryId, resource_id: resourceId, number };
  const fields =
    resource.condition === "approved"
      ? await dependencyApproval(data, async login => {
          spend();
          if (!client.collaborators) {
            throw queueError("request_invalid", "approved condition requires collaborator permission reads");
          }
          return rest(client.client, "GET", `${base}/collaborators/${encodeURIComponent(login)}/permission`, { apiVersion: true, timeoutMs: 15000 });
        })
      : dependencyPredicate(resource, data);
  const operation = { kind: "Observation", resource: binding, condition: resource.condition, ...fields };
  return { binding, observation: { observation_id: `observation:${hashBytes(canonicalGeneric(operation))}`, ...operation } };
}

/** Fresh Observations of fully identified external edges; unreadable edges produce none (the edge stays unsatisfied).
 * @param {DependencyResolver} resolver @param {WireRecord[]} edges @param {number} maxResources @param {number} maxReads @returns {Promise<WireRecord[]>} */
async function resolveExternalEdges(resolver, edges, maxResources, maxReads) {
  const resources = edges.map(({ resource: { kind, host, repository, repository_id, resource_id, number }, condition }) => ({ kind, host, repository, repository_id, resource_id, number, condition }));
  const { results } = await resolveDependencies(resolver, resources, maxResources, maxReads);
  return [...results.values()].flatMap(result => (result.observation ? [result.observation] : []));
}

/** The options of one control pass (Go controlOptions): runtime, its event payload, an empty dispatch-workflow config, then fields.
 * @param {Runtime} runtime @param {Partial<ControlOptions>} [fields] @returns {ControlOptions} */
function newControlOptions(runtime, fields = {}) {
  return { runtime, payload: runtime.event(), config: {}, ...fields };
}

/** The job's queue role, by default GH_AW_WORK_QUEUE_ROLE (empty is invalid); observers never write the ledger.
 * @param {ControlOptions} options @returns {QueueRole} */
function queueRole(options) {
  const role = options.roleSet ? options.role : options.runtime.env.GH_AW_WORK_QUEUE_ROLE;
  const resolved = resolveWorkQueueRuntime(options.payload, { role, requireAssignment: Boolean(options.requireAssignment) });
  if (resolved.role === "observer") {
    throw queueError("unauthorized_operation", "observers cannot publish queue controls");
  }
  return resolved;
}

/** The policy of the pass: its override, else the compiled policy environment. @param {ControlOptions} options @returns {Policy} */
function requirePolicy(options) {
  const policy = options.policy ?? options.runtime.policy();
  if (!policy) {
    throw queueError("policy_missing", "work queue controls require the compiled policy environment");
  }
  return policy;
}

/** Whether the pass previews: its staged flag or isStagedMode(config). @param {ControlOptions} options */
function isStaged(options) {
  return Boolean(options.staged) || isStagedMode(options.config);
}

/** The Work of a worker run's own bound open Claim; its children inherit its graph and pool.
 * @param {ControlOptions} options @param {Projection} state @param {QueueRole} role @returns {WireRecord} */
function workerParent(options, state, role) {
  const dispatch = role.assignment ? state.dispatches[role.assignment.dispatch_id] : undefined;
  const runID = options.runtime.runID();
  const claim = dispatch && dispatch.state === "bound" && dispatch.run && dispatch.run.run_id === runID ? openClaim(state, dispatch) : null;
  if (!claim) {
    throw queueError("work_queue_control_claim_not_authorized", "a worker submits child Work only while its bound Claim is open");
  }
  return state.works[claim.work_id];
}

/** Places a node with blocked_by and no graph_id beside its first blocker in the ledger: its graph, its pool unless set, and the payload
 * digest as node key unless set. Anything else is returned unchanged for normalization to judge.
 * @param {Projection} state @param {unknown} parameters @returns {unknown} */
function inheritBlockerPlacement(state, parameters) {
  if (!plainObject(parameters) || !Array.isArray(parameters.nodes)) {
    return parameters;
  }
  const nodes = parameters.nodes.map(node => {
    const blockers = plainObject(node) && (node.graph_id === undefined || node.graph_id === null) && Array.isArray(node.blocked_by) ? node.blocked_by : [];
    const blocker = typeof blockers[0] === "string" && Object.hasOwn(state.works, blockers[0]) ? state.works[blockers[0]] : null;
    if (!blocker) {
      return node;
    }
    let nodeKey = node.node_key;
    try {
      nodeKey ??= hashBytes(canonicalGeneric(node.payload));
    } catch {
      return node;
    }
    return { ...node, graph_id: blocker.graph_id, pool: node.pool ?? blocker.pool, node_key: nodeKey };
  });
  return { ...parameters, nodes };
}

/** Defaults a worker's child graph, pool, priority and profile to its parent Work.
 * @param {ControlOptions} options @param {Projection} state @param {QueueRole} role @param {unknown} parameters @returns {unknown} */
function inheritWorkerSubmission(options, state, role, parameters) {
  if (role.role !== "worker") {
    return parameters;
  }
  const parent = workerParent(options, state, role);
  const { nodes } = closed(parameters, ["nodes"], null, "submit intent", "work_queue_intent_invalid");
  if (!Array.isArray(nodes)) {
    throw queueError("work_queue_graph_limit", "submission requires a node array");
  }
  return {
    nodes: nodes.map(value => {
      /** @type {Record<string, any>} */
      const node = plainObject(value) ? { ...value } : {};
      node.graph_id ??= parent.graph_id;
      node.pool ??= parent.pool;
      node.priority ??= parent.priority;
      if (!has(node, "worker_profile") && node.pool === parent.pool) {
        node.worker_profile = parent.worker_profile;
      }
      return node;
    }),
  };
}

/** Whether resource is a reference lacking its numeric identities. @param {unknown} resource */
function incompleteResource(resource) {
  return plainObject(resource) && (!has(resource, "repository_id") || !has(resource, "resource_id"));
}

/** {...resource, condition} (condition omitted when undefined). @param {unknown} resource @param {unknown} condition @returns {WireRecord} */
function referenceResource(resource, condition) {
  const { condition: _, ...reference } = plainObject(resource) ? resource : {};
  return condition === undefined ? reference : { ...reference, condition };
}

/** Fills missing numeric identities of external references through the resolver; replay validates fully identified ones.
 * @param {ControlOptions} options @param {WireRecord[]} works */
async function resolveAdmissionResources(options, works) {
  /** @type {Array<{resource: WireRecord, apply: (binding: WireRecord) => void}>} */
  const references = [];
  for (const work of works) {
    const edges = work.depends_on;
    if (!Array.isArray(edges)) {
      throw queueError("request_invalid", "work.depends_on must be an array");
    }
    edges.forEach((edge, index) => {
      if (!plainObject(edge)) {
        throw queueError("request_invalid", "work.depends_on entries must be objects");
      }
      if (edge.kind !== "work" && incompleteResource(edge.resource)) {
        references.push({ resource: referenceResource(edge.resource, edge.condition), apply: binding => (edges[index] = { ...edge, resource: binding }) });
      }
    });
    if (incompleteResource(work.subject)) {
      references.push({ resource: referenceResource(work.subject, work.subject.kind === "issue" ? "completed" : "merged"), apply: binding => (work.subject = binding) });
    }
    if (incompleteResource(work.tracker)) {
      references.push({ resource: referenceResource(work.tracker, "completed"), apply: binding => (work.tracker = binding) });
    }
  }
  if (references.length === 0) {
    return;
  }
  if (!options.resolver) {
    throw queueError("external_admission_unverified", "external references need the dependency resolver");
  }
  let results;
  try {
    ({ results } = await resolveDependencies(
      options.resolver,
      references.map(reference => reference.resource),
      128,
      256
    ));
  } catch {
    throw queueError("external_admission_unverified", "external references could not be resolved");
  }
  for (const reference of references) {
    const binding = results.get(dependencyKey(reference.resource))?.binding;
    if (!binding) {
      throw queueError("external_admission_unverified", "an external reference could not be identified");
    }
    reference.apply(binding);
  }
}

/** @param {ControlOptions} options @param {QueueRole} role */
function requireSubmitAllowed(options, role) {
  if (role.role === "worker" && !workerSubmitAllowed(options.runtime.env)) {
    throw queueError("work_queue_worker_submit_disabled", "tools.work-queue.allow-submit is false for this worker");
  }
}

/** Commits staged Work as role. Existing Work IDs are no-ops; the pool's available and claimed Work may not exceed pending_limit.
 * @param {ControlOptions} options @param {{role: string, assignment?: QueueRole["assignment"]}} role @param {unknown} intentId @param {unknown} parameters
 * @returns {Promise<ControlReceipt>} */
async function submitIntent(options, role, intentId, parameters) {
  const queueRole = { assignment: null, ...role };
  requireSubmitAllowed(options, queueRole);
  const policy = requirePolicy(options);
  const { runtime } = options;
  const queue = runtime.queue(queueRole.role);
  const latest = await queue.read();
  const works = normalizeSubmitParameters(inheritWorkerSubmission(options, latest.state, queueRole, inheritBlockerPlacement(latest.state, parameters)), policy);
  await resolveAdmissionResources(options, works);
  const workIds = works.map(work => work.work_id);
  const published = await queue.queueStore.publish(runtime.actor(queueRole.role), "submit", { work_ids: workIds }, state => {
    if (queueRole.role === "worker") {
      workerParent(options, state, queueRole);
    }
    /** @type {Map<string, number>} */
    const pending = new Map();
    for (const work of Object.values(state.works)) {
      if (work.state === "available" || work.state === "claimed") {
        pending.set(work.pool, (pending.get(work.pool) ?? 0) + 1);
      }
    }
    return works
      .filter(work => !Object.hasOwn(state.works, work.work_id))
      .map(work => {
        pending.set(work.pool, (pending.get(work.pool) ?? 0) + 1);
        if ((pending.get(work.pool) ?? 0) > policy.pending_limit) {
          throw queueError("work_queue_pending_limit", `pool ${work.pool} would exceed its pending_limit of ${policy.pending_limit}`);
        }
        return decodeStrict(canonicalGeneric(work));
      });
  });
  return controlReceipt(intentId, published);
}

/** Reads unresolved external edges of the pool's available Work whose predecessors completed, in dispatch order, within the refresh
 * budget. Read failures leave the edge unsatisfied; they never block the dispatch.
 * @param {ControlOptions} options @param {Projection} state @param {WireRecord} parameters DispatchParameters @returns {Promise<WireRecord[]>} */
async function refreshObservations(options, state, parameters) {
  const budget = Math.min(128, LIMITS.operationsPerCommit - parameters.max_claims);
  if (!options.resolver || budget === 0) {
    return [];
  }
  const { available, turns } = dispatchTurns(state, parameters.pool);
  const candidates = available
    .filter(work => Object.hasOwn(parameters.profiles, work.worker_profile) && !work.depends_on.some(/** @param {WireRecord} edge */ edge => edge.kind === "work" && state.works[edge.work_id]?.state !== "completed"))
    .sort((a, b) => turns[a.work_id] - turns[b.work_id]);
  const keys = new Set();
  /** @type {WireRecord[]} */
  const edges = [];
  let approvals = 0;
  for (const edge of candidates.flatMap(work => work.depends_on)) {
    const key = edge.kind === "work" || edges.length >= budget ? "" : gateKey(edge.resource, edge.condition);
    if (key !== "" && state.observations[key]?.state !== "ready" && !keys.has(key)) {
      keys.add(key);
      edges.push(edge);
      approvals += edge.condition === "approved" ? 1 : 0;
    }
  }
  if (edges.length === 0) {
    return [];
  }
  try {
    return await resolveExternalEdges(options.resolver, edges, edges.length, Math.min(512, edges.length * 2 + approvals));
  } catch {
    options.runtime.core.warning("Work queue dependency refresh failed; external edges stay unsatisfied.");
    return [];
  }
}

/** The workflow paths of the names listed in config[member] with a workflow_files suffix.
 * @param {Record<string, any>} config @param {string} member @param {(name: string) => boolean} [listed] @returns {string[]} */
function configuredWorkflows(config, member, listed = () => true) {
  const names = Array.isArray(config[member]) ? config[member] : [];
  const files = plainObject(config.workflow_files) ? config.workflow_files : {};
  return names.filter(name => typeof name === "string" && listed(name) && typeof files[name] === "string" && Object.hasOwn(files, name)).map(name => `.github/workflows/${name}${files[name]}`);
}

/** The worker workflow paths this dispatcher's compiled dispatch-workflow config allows it to launch. @param {Record<string, any>} config @returns {Set<string>} */
function allowedWorkerWorkflows(config) {
  const listed = Array.isArray(config.workflows) ? config.workflows : [];
  return new Set(configuredWorkflows(config, "work_queue_workflows", name => listed.includes(name)));
}

/** Posts one worker launch and returns its verified run. @param {ControlOptions} options @param {WireRecord} dispatch @returns {Promise<{runID: string, revision: string}>} */
async function postLaunch(options, dispatch) {
  const { postQueueDispatch, launchedRunEvidence } = require("./work_queue_dispatcher.cjs");
  const { runtime, config } = options;
  const client = options.dispatchClient ?? runtime.github("queue");
  const { owner, repo } = runtime.repository();
  /** @type {Record<string, string>} */
  const inputs = {};
  if (configuredWorkflows(config, "aw_context_workflows").includes(dispatch.workflow)) {
    try {
      const { otel_trace_id, otel_parent_span_id } = buildAwContext(runtime.context);
      inputs.aw_context = JSON.stringify({ otel_trace_id, otel_parent_span_id });
    } catch {
      runtime.core.warning("Work queue worker launched without trace context: context creation failed.");
    }
  }
  inputs.work_queue_assignment = JSON.stringify({ version: INTENT_VERSION, dispatch_id: dispatch.dispatch_id });
  const targetRef = config["target-ref"];
  if (targetRef !== undefined && targetRef !== null && targetRef !== "" && typeof targetRef !== "string") {
    throw plainError("work_queue_dispatch_ref_missing");
  }
  const destination = { owner, repo, workflow: dispatch.workflow, ref: targetRef || (runtime.env.GITHUB_REF ?? "") };
  return launchedRunEvidence(client, destination, await postQueueDispatch(client, destination, inputs));
}

/** Re-checks the Dispatch's workflow against the allowlist, posts the worker launch and reads back the run, then records
 * Dispatch{started} with that run and revision, or a launch_failed Release (TLA+ LaunchOK/LaunchFail).
 * @param {ControlOptions} options @param {Policy} policy @param {WireRecord} dispatch @param {Set<string>} allowed @returns {Promise<LaunchReceipt>} */
async function launchDispatch(options, policy, dispatch, allowed) {
  const { runtime } = options;
  const dispatchId = dispatch.dispatch_id;
  let failure = allowed.has(dispatch.workflow) ? "" : "not_allowlisted";
  /** @type {{run_id: string, revision: string} | null} */
  let launch = null;
  if (failure === "") {
    try {
      const evidence = await postLaunch(options, dispatch);
      launch = { run_id: evidence.runID, revision: evidence.revision };
    } catch (error) {
      failure = require("./work_queue_dispatcher.cjs").launchFailureReason(error);
    }
  }
  try {
    // The pass's policy, not the queue's: a dispatcher tick narrows max_attempts.
    await runtime.queue("dispatcher").queueStore.publish(runtime.actor("dispatcher"), "launch", { dispatch_id: dispatchId }, state => launchOperations(state, dispatchId, launch, attemptsOf(policy)));
  } catch {
    runtime.core.warning(`Work queue could not record the launch of ${dispatchId}; maintenance resolves the dispatch.`);
  }
  return failure === "" ? { dispatch_id: dispatchId, state: "started" } : { dispatch_id: dispatchId, state: "launch_failed", reason: failure };
}

/** Claims the pool's next eligible Work (priority, then FIFO) in one dispatch_next publication, without launching (TLA+ Plan);
 * staged, nothing is published. Pool limits come from the policy on every run.
 * @param {ControlOptions} options @param {Record<string, any>} message {intent_id?, type?, pool, max_claims, max_dispatches} @param {number} remaining
 * @returns {Promise<{receipt: ControlReceipt, policy: Policy, allowed: Set<string>, dispatches: WireRecord[], published: Record<string, any> | null}>} */
async function reserveDispatches(options, message, remaining) {
  const role = queueRole(options);
  const { intent_id: intentId, type, ...requested } = message;
  if (has(message, "type") && type !== "work_queue_dispatch_next") {
    throw queueError("work_queue_intent_invalid", "unsupported queue control message");
  }
  if (role.role !== "dispatcher") {
    throw queueError("work_queue_worker_dispatch_unsupported", "only dispatchers publish dispatch_next");
  }
  const normalized = normalizeDispatchParameters(requested);
  if (normalized.max_dispatches > remaining) {
    throw queueError("work_queue_dispatch_budget_exceeded", "dispatch request exceeds the run's dispatch budget");
  }
  const policy = requirePolicy(options);
  const pool = poolEnvOf(policy, normalized.pool);
  // Claims go only to workers this dispatcher is compiled to launch; replay pins them to the request.
  const allowed = allowedWorkerWorkflows(options.config);
  const workflows = policy.workers.map(worker => [worker, `.github/workflows/${worker}.lock.yml`]).filter(([, workflow]) => allowed.has(workflow));
  const profiles = Object.fromEntries(workflows.map(([worker, workflow]) => [worker, { workflow }]));
  if (Object.keys(profiles).length === 0) {
    throw queueError("work_queue_worker_not_allowlisted", `pool ${normalized.pool} has no worker profile in this dispatcher's dispatch-workflow allowlist`);
  }
  if (isStaged(options)) {
    return { receipt: controlReceipt(intentId, { dispatches: 0 }), policy, allowed, dispatches: [], published: null };
  }
  const parameters = { ...normalized, concurrency: pool.concurrency, profiles };
  const queue = options.runtime.queue("dispatcher");
  const observations = await refreshObservations(options, (await queue.read()).state, parameters);
  const published = await queue.dispatchNext(parameters, observations);
  const dispatches = dispatchOrder(published.state)
    .map(id => published.state.dispatches[id])
    .filter(dispatch => dispatch.request_id === published.request_id);
  return { receipt: controlReceipt(intentId, { ...published, dispatches: dispatches.length }), policy, allowed, dispatches, published };
}

/** reserveDispatches, then one worker launch per reserved Dispatch; the receipt lists the launches.
 * @param {ControlOptions} options @param {Record<string, any>} message @param {number} remaining @returns {Promise<ControlReceipt>} */
async function dispatchQueueIntent(options, message, remaining) {
  const { receipt, policy, allowed, dispatches } = await reserveDispatches(options, message, remaining);
  /** @type {LaunchReceipt[]} */
  const launches = [];
  for (const dispatch of dispatches.filter(dispatch => dispatch.state === "reserved")) {
    launches.push(await launchDispatch(options, policy, dispatch, allowed));
  }
  receipt.launches = launches;
  return receipt;
}

/** The best-effort Issue projection after committed controls. @param {ControlOptions} options */
async function projectAfterControls(options) {
  let policy;
  let client;
  try {
    policy = requirePolicy(options);
    client = options.runtime.github("projector");
  } catch {
    options.runtime.core.warning("Work queue Issue projection failed; maintenance retries it.");
    return;
  }
  await require("./work_queue_issues.cjs").projectQueueIssues(options.runtime, client, policy, null);
}

/** Turns parsed staged intents into receipts and returns the dispatch budget left. @param {ControlOptions} options
 * @param {Record<string, any>[]} intents @param {import("./work_queue_intents.cjs").IntentError[]} errors @param {number} maxDispatches
 * @returns {Promise<{receipts: ControlReceipt[], remaining: number}>} */
async function processIntents(options, intents, errors, maxDispatches) {
  const role = queueRole(options);
  let remaining = maxDispatches;
  if (role.role === "dispatcher" && intents.length === 0 && errors.length === 0) {
    return { receipts: [blockedReceipt("work_queue_dispatcher_intents_missing")], remaining };
  }
  const invalid = validatePreparedPlanIntentBatch(intents, errors);
  if (invalid !== "") {
    return { receipts: [blockedReceipt(invalid)], remaining };
  }
  // An idle marker explicitly ends a dispatcher tick: it must stand alone and
  // produces no receipts, ledger writes or launches.
  const idle = intents.find(intent => intent.kind === "idle");
  if (idle) {
    const valid = role.role === "dispatcher" && intents.length === 1 && errors.length === 0 && !has(idle, "claim_handle") && plainObject(idle.parameters) && Object.keys(idle.parameters).length === 0;
    return { receipts: valid ? [] : [blockedReceipt("work_queue_intent_invalid", idle.intent_id)], remaining };
  }
  const receipts = errors.map(error => blockedReceipt(error.reason, error.intent_id));
  let committed = false;
  for (const intent of intents) {
    try {
      const receipt = await processIntent(options, role, intent, remaining);
      remaining -= receipt.dispatches ?? 0;
      receipts.push(receipt);
      committed = committed || !isStaged(options);
    } catch (error) {
      receipts.push(blockedReceipt(controlErrorCode(error), intent.intent_id));
    }
  }
  if (committed) {
    await projectAfterControls(options);
  }
  return { receipts, remaining };
}

/** @param {ControlOptions} options @param {QueueRole} role @param {Record<string, any>} intent @param {number} remaining @returns {Promise<ControlReceipt>} */
async function processIntent(options, role, intent, remaining) {
  if (intent.kind === "dispatch_next") {
    // {intent_id, ...parameters} as JavaScript spreads it.
    return dispatchQueueIntent(options, { intent_id: intent.intent_id, ...intent.parameters }, remaining);
  }
  if (!isStaged(options)) {
    return submitIntent(options, role, intent.intent_id, intent.parameters);
  }
  requireSubmitAllowed(options, role);
  return controlReceipt(intent.intent_id);
}

/** Processes the job's staged intents within budgetText dispatches and publishes work_queue_requests; fails only when an intent is
 * blocked or a dispatcher staged none. @param {ControlOptions} options @param {string} budgetText */
async function runControls(options, budgetText) {
  const { core, env } = options.runtime;
  let outcome;
  try {
    const batch = readStagedIntentBatch(controlIntentPath(env));
    const budget = parseSafeInteger(budgetText);
    if (budget === null) {
      throw queueError("request_invalid", "GH_AW_WORK_QUEUE_DISPATCH_BUDGET must be a decimal integer");
    }
    if (budget < 0 || budget > RUNTIME_LIMITS.dispatchBudget) {
      throw queueError("ledger_invalid", "invalid run dispatch budget");
    }
    outcome = await processIntents(options, batch.intents, batch.errors, budget);
  } catch {
    outcome = { receipts: [blockedReceipt("staged_queue_intents_invalid")], remaining: 0 };
  }
  const result = newControlResult(outcome.receipts, outcome.remaining);
  core.setOutput("work_queue_requests", JSON.stringify(result));
  core.setOutput("work_queue_controls_status", result.status);
  core.info(`Work queue controls: ${result.status}; ${outcome.receipts.length} receipts`);
  await core.summary.addRaw(result.summary).write();
  if (!result.success) {
    throw plainError(controlFailure(outcome.receipts));
  }
}

/** The controls step: the queue client, the dispatch client (GH_AW_WORK_QUEUE_DISPATCH_TOKEN, else the dispatch-workflow
 * github-token) and the dependency resolver, then the controls of GH_AW_WORK_QUEUE_CONTROL_CONFIG (a non-object config is empty).
 * @param {Runtime} runtime @param {{requireAssignment?: boolean}} [stepOptions] */
async function runControlsStep(runtime, { requireAssignment = false } = {}) {
  const { env } = runtime;
  if (env.GH_AW_WORK_QUEUE_CONTROL_CONFIG === undefined) {
    throw queueError("request_invalid", "GH_AW_WORK_QUEUE_CONTROL_CONFIG is not set");
  }
  let config;
  try {
    config = JSON.parse(env.GH_AW_WORK_QUEUE_CONTROL_CONFIG);
  } catch {
    throw plainError("work queue control configuration is not valid JSON");
  }
  const options = newControlOptions(runtime, { config: plainObject(config) ? config : {}, requireAssignment });
  if (!isStagedMode(options.config)) {
    if (env.GH_AW_WORK_QUEUE_TOKEN !== undefined && !dependencyReadToken(env.GH_AW_WORK_QUEUE_TOKEN)) {
      throw plainError("work_queue_publisher_credential_token_invalid");
    }
    const dispatchToken = env.GH_AW_WORK_QUEUE_DISPATCH_TOKEN ?? "";
    const configToken = options.config["github-token"];
    if (dispatchToken !== "" || has(options.config, "github-token")) {
      if (!dependencyReadToken(dispatchToken || (typeof configToken === "string" ? configToken : ""))) {
        throw plainError("work_queue_dispatch_credential_token_invalid");
      }
      try {
        options.dispatchClient = dispatchToken !== "" ? runtime.github("dispatch") : runtime.newGitHub(configToken);
      } catch (error) {
        throw dispatchToken !== "" ? error : plainError("work_queue_dispatch_credential_client_unavailable");
      }
    }
    options.resolver = newCompilerDependencyResolver(runtime, runtime.github("queue"));
  }
  await runControls(options, env.GH_AW_WORK_QUEUE_DISPATCH_BUDGET || "1");
}

/** dispatch_workflow's work_queue_dispatch_next: {message, config, remaining_dispatches, staged} → receipt (Go rpcDispatchIntent).
 * @param {Runtime} runtime @param {Record<string, any>} request @returns {Promise<ControlReceipt>} */
async function dispatchIntent(runtime, request) {
  if (!plainObject(request.message)) {
    throw queueError("request_invalid", "message must be an object");
  }
  if (typeof request.remaining_dispatches !== "number") {
    throw queueError("request_invalid", "remaining_dispatches must be an integer");
  }
  if (request.staged !== undefined && request.staged !== null && typeof request.staged !== "boolean") {
    throw queueError("request_invalid", "invalid rpc request: staged must be a boolean");
  }
  const options = newControlOptions(runtime, { staged: request.staged === true, dispatchClient: runtime.github("dispatch") });
  if (plainObject(request.config)) {
    options.config = request.config;
  }
  return dispatchQueueIntent(options, request.message, request.remaining_dispatches);
}

module.exports = {
  CONTROL_ERROR_EXPLANATIONS,
  controlErrorExplanation,
  controlErrorCode,
  blockedReceipt,
  newControlResult,
  controlFailure,
  dependencyReadToken,
  dependencyCredentialBindings,
  newCompilerDependencyResolver,
  dependencyKey,
  allowedScope,
  dependencyPredicate,
  resolveDependencies,
  resolveExternalEdges,
  newControlOptions,
  submitIntent,
  allowedWorkerWorkflows,
  reserveDispatches,
  launchDispatch,
  dispatchQueueIntent,
  runControlsStep,
  dispatchIntent,
};
