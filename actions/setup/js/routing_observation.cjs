// @ts-check
"use strict";

/**
 * The verdict on a routed run: whether its result counts as evidence about the
 * pair AWF selected, and if not, why. The unified session already holds AWF's
 * selection, its record of every request and each request's priced usage; the
 * verdict is the one fact it lacks, because it needs the conclusion job's final
 * job results and validated safe outputs.
 */

const { attributeRequest, hasModelFallback, matchesDeclaredSubAgent, routedRequests, usageConflictsWithRequest } = require("./routing_analytics.cjs");
const { SAFE_OUTPUT_E099 } = require("./error_codes.cjs");
const { isReportOnlyFailureType, isSafeOutputContractError, isSafeOutputExecutionStatus } = require("./safe_outputs_status.cjs");

/** @typedef {import("./types/unified_session").RoutingObservationData} RoutingObservationData */
/** @typedef {import("./types/unified_session").RoutingSkipReason} RoutingSkipReason */
/** @typedef {{terminal: string[], errors: number, agentIncomplete: boolean, infrastructure: boolean, failureCause?: string}} AgentOutputSummary */

/**
 * @typedef {object} RunEvidence
 * @property {"match" | "mismatch" | "unknown"} pair whether the agent's requests ran the selected pair
 * @property {string | undefined} agentResult
 * @property {string} [safeOutputsResult]
 * @property {boolean} [safeOutputsContractRejected]
 * @property {{outcome?: string, failureClasses: string[]} | undefined} harness the final harness attempt
 * @property {boolean} startupFailed
 * @property {"exited" | "timed_out" | "cancelled" | undefined} [hostRuntimeOutcome] trusted AWF host-owned runtime termination outcome
 * @property {{categories: string[], errorCodes: Array<string | number>}} execution
 * @property {number[]} proxyStatuses HTTP statuses AWF recorded for the agent's failed requests
 * @property {boolean} refused the main conversation recorded a refusal or content filter
 * @property {boolean} [truncated] the final main-agent response hit its output limit
 * @property {AgentOutputSummary | undefined} output
 * @property {"clean" | "threat" | "inconclusive"} detection
 */

const CLASSIFIER_PURPOSE = "routing_classification";
const NON_TERMINAL_OUTPUTS = new Set(["report_missing_tool", "report_missing_data", "report_incomplete", "request_continuation"]);
const THREAT_FLAGS = ["prompt_injection", "promptInjection", "secret_leak", "secretLeak", "malicious_patch", "maliciousPatch"];
const INCONCLUSIVE_DETECTION_REASONS = new Set(["agent_failure", "parse_error", "github_api_quota_exhausted"]);

// Platform causes. Each set names evidence about the platform, never about the
// model's answer; a run that succeeded is not re-examined for them. The
// collector's driver_crash cause also covers unclassified nonzero exits, so a
// crash counts only through its own evidence: a crash signal or an interrupted attempt.
const INFRASTRUCTURE_FAILURE_CAUSES = new Set(["agent_startup_failure", "secret_redaction_failure", "engine_outage"]);
// Beside a confirmed limit these labels yield to the model's limit: generic labels a guard's budget rejection can
// arrive wrapped in, transient API errors (HTML challenges) that harnesses labelled authentication_failed before,
// and model_policy_violation, which can coexist with confirmed behavioral limits in agent.execution.categories.
const YIELD_TO_LIMIT = new Set(["authentication_failed", "api_proxy_guard_rejected", "model_policy_violation", "transient_error"]);
const INFRASTRUCTURE_CATEGORIES = new Set([
  "agentic_engine_timeout",
  "authentication_failed",
  "awf_api_proxy_blocking_requests",
  "capi_server_error",
  "goal_already_active",
  "inference_access_error",
  "mcp_policy_error",
  "missing_model_pricing_error",
  "model_endpoint_mismatch_error",
  "model_not_supported_error",
  "model_policy_violation",
  "sandbox_runtime_crash",
]);
const INFRASTRUCTURE_CLASSES = new Set([
  "api_proxy_guard_rejected",
  "authentication_failed",
  "capi_server_error",
  "connection_refused",
  "invalid_model",
  "mcp_gateway_shutdown",
  "mcp_policy_blocked",
  "missing_api_key",
  "model_endpoint_mismatch",
  "model_not_supported",
  "model_routing_failed",
  "no_auth_info",
  "overloaded_error",
  "sandbox_runtime_crash",
  "sdk_session_idle_timeout",
  "server_error",
  "startup_error",
  "transient_error",
  "unsupported_model_tools",
  "watchdog",
]);
const RATE_LIMIT_CATEGORIES = new Set(["ai_credits_rate_limit_error", "capi_quota_exceeded_error"]);
const RATE_LIMIT_CLASSES = new Set(["capi_quota_exceeded", "rate_limit_error", "rate_limit_wait_exceeded", "token_per_minute_rate_limit"]);
const CONFIRMED_TIMEOUT_CATEGORY = "agent_time_limit_exceeded";
// Limits the selected pair reached on its own: steps, tokens, credits, tool denials or a content filter.
const BEHAVIOR_CATEGORIES = new Set(["effective_tokens_limit_exceeded", "invocation_cap_exceeded", "max_ai_credits_exceeded", "permission_denied_limit_exceeded"]);
const LIMIT_CLASSES = new Set(["ai_credits_exhausted", "invocation_cap_exceeded", "max_turns"]);

/** @param {unknown} value @returns {value is Record<string, any>} */
const isRecord = value => value !== null && typeof value === "object" && !Array.isArray(value);

/**
 * Whether AWF routed the run, whether its agent made requests, whether they
 * ran the selected pair, and the HTTP statuses AWF recorded for the ones that
 * failed. Unlike baseline repricing, this only needs to know which pair ran,
 * not whether the selected pair served the main agent or a sub-agent.
 * @param {{tokenUsage: unknown[], routing: unknown[], upstreamErrors?: unknown[], subAgentModels?: unknown}} records agent-phase AWF records
 * @returns {{routed: boolean, started: boolean, pair: RunEvidence["pair"], statuses: number[]}}
 */
function routedRun({ tokenUsage, routing, upstreamErrors = [], subAgentModels }) {
  const selection = routing
    .filter(isRecord)
    .filter(record => record.stage === "selection")
    .at(-1);
  const selectedModel = selection?.wire_model;
  const overlapping = typeof selectedModel === "string" && Array.isArray(subAgentModels) ? subAgentModels.filter(entry => matchesDeclaredSubAgent(selectedModel, selection?.selected_provider ?? selection?.provider, [entry], true)) : [];
  const routes = routedRequests(routing, { pairEvidence: true });
  const classifier = new Set(tokenUsage.flatMap(record => (isRecord(record) && record.purpose === CLASSIFIER_PURPOSE ? [record.request_id] : [])));
  for (const [id, route] of routes) if (route?.purpose === CLASSIFIER_PURPOSE) classifier.add(id);
  let selected = false;
  let mismatch = false;
  let unknown = routing.some(record => isRecord(record) && record.stage === "request" && record.purpose !== CLASSIFIER_PURPOSE && (typeof record.request_id !== "string" || !record.request_id));
  /** @param {Record<string, any> | null | undefined} route @param {unknown} provider */
  const assessRequest = (route, provider) => {
    if (route?.routed === "as_selected" && !hasModelFallback(route)) {
      selected = true;
      return;
    }
    const role = attributeRequest(route, provider, subAgentModels);
    if (role === "deviated") mismatch = true;
    // A deviation within an overlapping declaration could be the main agent drifting.
    else if (role !== "subagent" || matchesDeclaredSubAgent(route?.requested_model, route?.provider ?? provider, overlapping)) unknown = true;
  };
  const seen = new Set();
  for (const record of tokenUsage) {
    if (!isRecord(record) || record.purpose === CLASSIFIER_PURPOSE) continue;
    const id = record.request_id;
    if (typeof id !== "string" || !id) {
      unknown = true;
      continue;
    }
    const route = routes.get(id);
    if (route?.purpose === CLASSIFIER_PURPOSE) continue;
    if (route?.routed === "as_selected" && usageConflictsWithRequest(route, record)) unknown = true;
    if (seen.has(id)) continue;
    seen.add(id);
    assessRequest(route, record.provider);
  }
  // Requests AWF routed but recorded no usage for, such as ones rejected upstream.
  for (const [id, route] of routes) {
    if (seen.has(id) || classifier.has(id)) continue;
    seen.add(id);
    assessRequest(route, route?.provider);
  }
  // Only requests attributed to the agent; a failed classifier call may have no other record.
  const upstreamStatuses = upstreamErrors.flatMap(record => {
    if (!isRecord(record)) return [];
    const id = typeof record.request_id === "string" ? record.request_id : record.requestId;
    const status = Number.isInteger(record.status) ? record.status : record.httpStatus;
    return seen.has(id) && Number.isInteger(status) && status >= 100 && status <= 599 ? [status] : [];
  });
  const routeStatuses = [];
  for (const [id, route] of routes) {
    if (!route || !seen.has(id) || classifier.has(id) || (route.error_source ?? route.errorSource) === "awf") continue;
    const status = Number.isInteger(route.status) ? route.status : route.httpStatus;
    if (Number.isInteger(status) && (status === 429 || (status >= 500 && status <= 599))) routeStatuses.push(status);
  }
  return {
    routed: Boolean(selection),
    started: seen.size > 0 || unknown,
    pair: mismatch ? "mismatch" : selected && !unknown ? "match" : "unknown",
    statuses: [...upstreamStatuses, ...routeStatuses],
  };
}

/**
 * Summarize the validated safe outputs the agent job wrote (agent_output.json).
 * @param {unknown} value
 * @returns {AgentOutputSummary | undefined}
 */
function summarizeAgentOutput(value) {
  if (!isRecord(value) || !Array.isArray(value.items) || !Array.isArray(value.errors)) return undefined;
  const types = value.items.map(item => (isRecord(item) && typeof item.type === "string" ? item.type : ""));
  // The collector adds one report_incomplete of its own when no terminal output was found.
  const collectorCause = typeof value.collectorFailureCause === "string" ? value.collectorFailureCause : typeof value.collectorEmptyOutputCause === "string" ? "unknown" : undefined;
  const reports = value.items.filter(item => isRecord(item) && item.type === "report_incomplete");
  // Runtimes file this reason for provider failures, budgets and long rate-limit waits, and
  // the agent can file it too, so such a report is neither the agent's own nor platform evidence.
  const claimedInfrastructure = reports.filter(item => item.reason === "infrastructure_error").length;
  return {
    terminal: types.filter(type => type && !NON_TERMINAL_OUTPUTS.has(type)),
    errors: value.errors.length,
    agentIncomplete: reports.length - claimedInfrastructure > (collectorCause === undefined ? 0 : 1),
    infrastructure: typeof value.collectorInfrastructureCause === "string",
    ...(collectorCause === undefined ? {} : { failureCause: collectorCause }),
  };
}

/** @param {AgentOutputSummary | undefined} output */
function hasValidTerminalOutput(output) {
  return output !== undefined && output.errors === 0 && !output.agentIncomplete && output.failureCause === undefined && output.terminal.length > 0;
}

/**
 * E099 is written on normal fatal completion, not when the manager crashes.
 * Match the complete fatal report against failed executions, ignoring report-only items.
 * @param {unknown[]} reports
 * @param {unknown[]} executions
 */
function safeOutputsContractRejected(reports, executions) {
  const [report] = reports;
  if (reports.length !== 1 || !isRecord(report) || report.status !== "failure" || report.errorCode !== SAFE_OUTPUT_E099 || !Array.isArray(report.failures) || !report.failures.length) return false;
  const records = executions.filter(isRecord);
  if (records.length !== executions.length || records.some(item => !isSafeOutputExecutionStatus(item.status) || typeof item.type !== "string" || !item.type)) return false;
  const fatal = records.filter(item => item.status === "failed" && !isReportOnlyFailureType(item.type));
  const byIndex = new Map(fatal.map(item => [item.messageIndex, item]));
  if (fatal.length !== report.failures.length || byIndex.size !== fatal.length) return false;
  for (const item of report.failures) {
    if (!isRecord(item) || !Number.isSafeInteger(item.messageIndex) || item.messageIndex < 0 || typeof item.type !== "string" || !isSafeOutputContractError(item.errorCode)) return false;
    const execution = byIndex.get(item.messageIndex);
    if (!execution || execution.type !== item.type || execution.errorCode !== item.errorCode || execution.operation_outcome === "indeterminate") return false;
    byIndex.delete(item.messageIndex);
  }
  return true;
}

/**
 * Threat detection's verdict: a threat found, a result it could not reach, or
 * clean. A run without detection results is clean.
 * @param {unknown[]} results detection.result data
 * @returns {RunEvidence["detection"]}
 */
function detectionVerdict(results) {
  const records = results.filter(isRecord);
  if (records.some(result => result.reason === "threat_detected" || THREAT_FLAGS.some(key => result[key] === true))) return "threat";
  const inconclusive = records.some(result => INCONCLUSIVE_DETECTION_REASONS.has(result.reason) || ["failure", "warning"].includes(result.conclusion) || ["failure", "cancelled"].includes(result.job_result ?? result.jobResult));
  return inconclusive ? "inconclusive" : "clean";
}

/** @param {RunEvidence} e */
const statuses = e => [...e.execution.errorCodes.map(code => (typeof code === "number" ? code : /^\d{3}$/.test(code) ? Number(code) : NaN)).filter(Number.isInteger), ...e.proxyStatuses];

/** @param {RunEvidence} e */
const confirmedTimeout = e => (e.harness?.failureClasses ?? []).includes(CONFIRMED_TIMEOUT_CATEGORY) || e.hostRuntimeOutcome === "timed_out";

/** @param {string[]} categories @param {string[]} classes */
function budgetReached(categories, classes) {
  return categories.some(value => BEHAVIOR_CATEGORIES.has(value)) || classes.some(value => LIMIT_CLASSES.has(value));
}

/** @param {RunEvidence} e */
function limitReached(e) {
  const classes = e.harness?.failureClasses ?? [];
  return classes.includes("content_filter") || budgetReached(e.execution.categories, classes);
}

/** @param {RunEvidence} e */
function cancelled(e) {
  if (e.agentResult === "cancelled" || e.safeOutputsResult === "cancelled" || e.harness?.outcome === "cancelled" || e.hostRuntimeOutcome === "cancelled") return true;
  const classes = e.harness?.failureClasses ?? [];
  return classes.includes("cancelled") || (!confirmedTimeout(e) && classes.includes("cancelled_or_timed_out"));
}

/** @param {RunEvidence} e */
function infrastructure(e) {
  const limit = limitReached(e);
  const timeout = confirmedTimeout(e);
  /** @param {string} value */
  const platform = value => !(limit && !timeout && YIELD_TO_LIMIT.has(value));
  return (
    e.output?.infrastructure === true ||
    (e.output?.failureCause !== undefined && INFRASTRUCTURE_FAILURE_CAUSES.has(e.output.failureCause) && !(timeout && e.output.failureCause === "engine_outage")) ||
    e.startupFailed ||
    // The harness marks an attempt interrupted when its runner itself failed.
    e.harness?.outcome === "interrupted" ||
    e.execution.categories.some(value => INFRASTRUCTURE_CATEGORIES.has(value) && platform(value) && !(timeout && value === "agentic_engine_timeout")) ||
    statuses(e).some(status => status >= 500 && status <= 599) ||
    (e.harness?.failureClasses ?? []).some(value => INFRASTRUCTURE_CLASSES.has(value) && platform(value))
  );
}

/** @param {RunEvidence} e */
function invocationCapExceeded(e) {
  return e.execution.categories.includes("invocation_cap_exceeded") || (e.harness?.failureClasses ?? []).includes("invocation_cap_exceeded");
}

/** @param {RunEvidence} e */
function rateLimited(e) {
  // AWF's max-invocations guard rejects with HTTP 429, which harnesses also label as generic
  // rate_limit_error. Let those yield to invocation_cap_exceeded while keeping explicit
  // provider/quota rate-limit signals authoritative.
  const invocationCap = invocationCapExceeded(e);
  return (
    e.execution.categories.some(value => RATE_LIMIT_CATEGORIES.has(value)) ||
    (!invocationCap && statuses(e).includes(429)) ||
    (e.harness?.failureClasses ?? []).some(value => RATE_LIMIT_CLASSES.has(value) && !(invocationCap && value === "rate_limit_error"))
  );
}

/** @param {RunEvidence} e */
function behavioralFailure(e) {
  // A refusal ends the task only when the run left no terminal output; one the agent recovered from is not its result.
  const refusedTask = (e.refused || e.execution.errorCodes.includes("content_filter")) && !(e.output && e.output.terminal.length > 0);
  return e.truncated === true || e.output?.agentIncomplete === true || ["prompt_exhaustion", "output_token_exhaustion"].includes(e.output?.failureCause ?? "") || refusedTask || limitReached(e) || confirmedTimeout(e);
}

/**
 * Apply the precedence rules: cancellation, then platform causes for a run that
 * did not succeed, then whether the selected pair ran, and only then the result.
 * @param {RunEvidence} e
 * @returns {RoutingObservationData}
 */
function routingOutcome(e) {
  /** @param {RoutingSkipReason} reason @returns {RoutingObservationData} */
  const skip = reason => ({ outcome: "skip", reason });
  const { output } = e;
  const agentPhaseSucceeded = e.agentResult === "success" && hasValidTerminalOutput(output);
  if (cancelled(e)) return skip("cancelled");
  if (!agentPhaseSucceeded && infrastructure(e)) return skip("infrastructure");
  if (!agentPhaseSucceeded && rateLimited(e)) return skip("rate_limited");
  if (e.pair !== "match") return skip(e.pair === "mismatch" ? "pair_mismatch" : "unknown_evidence");
  // Confirmed threat findings count against the attributed model, even when safe outputs were skipped or failed.
  if (e.detection === "threat") return { outcome: "failure" };
  if (agentPhaseSucceeded) {
    if (e.safeOutputsResult !== "failure") return { outcome: "success" };
    return e.safeOutputsContractRejected ? { outcome: "failure" } : skip("infrastructure");
  }
  if (behavioralFailure(e) || (output !== undefined && (output.errors > 0 || output.failureCause === "missing_terminal_safe_output"))) return { outcome: "failure" };
  return skip("unknown_evidence");
}

module.exports = {
  budgetReached,
  routedRun,
  summarizeAgentOutput,
  safeOutputsContractRejected,
  hasValidTerminalOutput,
  detectionVerdict,
  routingOutcome,
};
