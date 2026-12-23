// @ts-check
"use strict";

const { isAgentExecutionEvent, isKnownAgentErrorCategory } = require("./agent_execution.cjs");
const { ROUTING_JUDGE_IDS } = require("./evals_constants.cjs");
const { attributeRequest, hasModelFallback, resolveDeclaredSubAgentModels, routedRequests, usageConflictsWithRequest } = require("./routing_analytics.cjs");
const { PROTECTED_MODEL_ROUTING_LOG_PATHS, PROTECTED_RECEIPT_PATHS, PROTECTED_TOKEN_USAGE_PATHS, isProtectedFirewallPath, warningAffectsFirewallPaths } = require("./routing_firewall_paths.cjs");
const { isRecord } = require("./routing_history_contract.cjs");
const { routingJudgeObservations } = require("./routing_judge_observations.cjs");
const { detectionVerdict } = require("./routing_observation.cjs");
const { isAdaptiveRoutingReceiptType, normalizeUnifiedSessionEvent } = require("./unified_session_payload.cjs");

const [QUALITY_ID, ENVIRONMENT_ID] = ROUTING_JUDGE_IDS;
const CLASSIFIER_PURPOSE = "routing_classification";
const DETECTION_RESULT_PATH = "usage/detection/detection_result.json";
const FALLBACK_DETECTION_RESULT_PATH = "threat-detection/detection_result.json";
const OUTCOMES = new Set(["success", "failure", "skip"]);
const SKIP_REASONS = new Set(["cancelled", "infrastructure", "rate_limited", "pair_mismatch", "unknown_evidence"]);
const PROTECTED_ROUTING_FILES = [...PROTECTED_RECEIPT_PATHS, ...PROTECTED_MODEL_ROUTING_LOG_PATHS, ...PROTECTED_TOKEN_USAGE_PATHS];
// AWF's provider keys, written as contract 1 names them.
/** @type {Record<string, string>} */
const PROVIDER_NAMES = { copilot: "github-copilot" };

/** @param {unknown[]} events @returns {Record<string, unknown> | null} */
function selectionReceipt(events) {
  for (let i = events.length - 1; i >= 0; i--) {
    const event = events[i];
    if (
      isRecord(event) &&
      isAdaptiveRoutingReceiptType(event.type) &&
      isRecord(event.data) &&
      event.provenance?.component === "firewall" &&
      event.provenance?.phase === "agent" &&
      isProtectedFirewallPath(event.provenance?.path, PROTECTED_RECEIPT_PATHS)
    ) {
      const { data } = normalizeUnifiedSessionEvent({ type: event.type, data: event.data });
      return { ...data, explore_allowed: data.exploreAllowed };
    }
  }
  return null;
}

/** @param {string} provider */
const mapProviderName = provider => (Object.hasOwn(PROVIDER_NAMES, provider) ? PROVIDER_NAMES[provider] : provider);

/**
 * Derive served request evidence for run summaries: the first served deviated primary pair (if any)
 * and whether at least one request was served as selected. Requires a matching usage requestId
 * so guard-rejected or unserved requests are never reported as the model that ran.
 * @param {ReturnType<typeof routedRequests>} routes
 * @param {Record<string, any>[]} usage
 * @param {unknown} subAgentModels
 */
function servedPrimaryEvidence(routes, usage, subAgentModels) {
  /** @type {Map<string, Record<string, any> | false>} */
  const served = new Map();
  for (const record of usage) {
    const { requestId, status, purpose } = record;
    if (typeof requestId !== "string" || !requestId || purpose === CLASSIFIER_PURPOSE) continue;
    const route = routes.get(requestId);
    if (!route || route.purpose === CLASSIFIER_PURPOSE) continue;
    const successful = typeof status !== "number" || (status >= 200 && status < 300);
    const previous = served.get(requestId);
    served.set(requestId, previous !== false && successful && !usageConflictsWithRequest(route, record) ? (previous ?? record) : false);
  }
  let servedSelected = false;
  /** @type {string | null} */
  let actualPair = null;
  for (const [id, r] of routes) {
    const usageRecord = served.get(id);
    if (!r || !usageRecord || r.purpose === CLASSIFIER_PURPOSE) continue;
    if (r.error_source === "awf" || r.outcome === "failed" || (typeof r.status === "number" && r.status >= 400)) continue;
    if (r.routed === "as_selected") {
      servedSelected = true;
    } else if (actualPair === null && attributeRequest(r, usageRecord.provider, subAgentModels) === "deviated" && typeof r.requested_model === "string" && r.requested_model) {
      const effort = typeof r.requested_effort === "string" && r.requested_effort ? r.requested_effort : "none";
      actualPair = typeof r.provider === "string" && r.provider ? `${mapProviderName(r.provider)}/${r.requested_model}@${effort}` : `${r.requested_model}@${effort}`;
    }
  }
  return { actualPair, servedSelected };
}

/**
 * Whether trusted detection results in the session confirm a threat finding.
 * Mirrors unified_session.cjs: only the sanitized conclusion file carries a trusted reason.
 * @param {unknown[]} events
 */
function hasConfirmedThreat(events) {
  const results = events.flatMap(event => {
    if (!isRecord(event) || event.type !== "detection.result" || !isRecord(event.data)) return [];
    const { component, phase, path } = event.provenance ?? {};
    if (component !== "detection" || phase !== "detection") return [];
    if (path !== DETECTION_RESULT_PATH && path !== FALLBACK_DETECTION_RESULT_PATH) return [];
    return [path === DETECTION_RESULT_PATH ? event.data : { ...event.data, reason: undefined }];
  });
  return detectionVerdict(results) === "threat";
}

/** @param {unknown[]} events @param {number | null} credits @param {{id: string, attempt: number}} [run] */
function routingJudgeAnswers(events, credits = null, run) {
  // The collector checks attempts before emitting eval.result. Only workflow.info retains
  // the attempt, and a conflict must suppress diagnostics without changing the grade.
  const matchingSession =
    run &&
    events.every(event => {
      if (!isRecord(event) || event.type !== "workflow.info" || event.provenance?.component !== "workflow") return true;
      return String(event.data?.runId) === run.id && String(event.data?.runAttempt) === String(run.attempt);
    });
  /** @type {Map<string, {answer: string, limit?: "credits" | "other", observations?: Record<string, string>}>} */
  const answers = new Map();
  for (const event of events) {
    if (!isRecord(event) || event.type !== "eval.result" || event.provenance?.component !== "eval" || event.provenance?.phase !== "evals") continue;
    const { id, answer, runId, observations } = event.data ?? {};
    if (!ROUTING_JUDGE_IDS.includes(id) || !["YES", "NO", "UNKNOWN"].includes(answer)) continue;
    const matched = matchingSession && String(runId) === run.id;
    let limit;
    if (matched && id === ENVIRONMENT_ID && answer === "NO") {
      const { recordedLimit, limitAnswer } = event.data;
      if (recordedLimit === "credits" || recordedLimit === "other") limit = recordedLimit;
      else if (limitAnswer === "YES") {
        const config = events.find(item => isRecord(item) && item.type === "model.config" && item.provenance?.component === "workflow");
        const cap = isRecord(config) && config.data?.maxAiCredits;
        limit = Number.isSafeInteger(cap) && cap > 0 && credits !== null && credits * 5 >= cap * 4 ? "credits" : "other";
      }
    }
    answers.set(id, { answer, limit, observations: matched ? routingJudgeObservations(id, observations) : undefined });
  }
  return answers;
}

/**
 * Request IDs whose agent-phase routing record identifies them as classifier calls.
 * @param {Map<string, Record<string, any> | null>} routes
 */
const classifierIds = routes => new Set([...routes].flatMap(([id, route]) => (route?.purpose === CLASSIFIER_PURPOSE ? [id] : [])));

/**
 * Positive proof from protected AWF logs that routing failed before selecting a model.
 * Reject unrecognized records and collector warnings that could hide routing evidence.
 * @param {{events: unknown[], routingEvents: Record<string, any>[], usageEvents: Record<string, any>[], routing: unknown[]}} evidence
 */
function isPreSelectionFailure({ events, routingEvents, usageEvents, routing }) {
  let hasFailure = false;
  for (const event of routingEvents) {
    if (!isProtectedFirewallPath(event.provenance?.path, PROTECTED_MODEL_ROUTING_LOG_PATHS)) return false;
    const { stage, phase, purpose } = event.data;
    if (stage === "failure" && phase !== "primary") {
      hasFailure = true;
      continue;
    }
    if ((stage !== "classification" && stage !== "request") || purpose !== CLASSIFIER_PURPOSE) return false;
  }
  if (!hasFailure) return false;
  const hasReceiptOrIncompleteLogs = events.some(event => {
    if (!isRecord(event)) return false;
    const { component, phase, path } = event.provenance ?? {};
    if (component === "firewall" && phase === "agent") {
      // The collector can preserve unrecognized rows as generic firewall events.
      if (isProtectedFirewallPath(path, PROTECTED_RECEIPT_PATHS)) return true;
      if (isProtectedFirewallPath(path, PROTECTED_MODEL_ROUTING_LOG_PATHS)) return event.type !== "firewall.model_routing" || !isRecord(event.data);
      if (isProtectedFirewallPath(path, PROTECTED_TOKEN_USAGE_PATHS)) return event.type !== "firewall.token_usage" || !isRecord(event.data);
    }
    if (event.type !== "session.collection_warning" || component !== "collector" || phase !== "conclusion") return false;
    return warningAffectsFirewallPaths(event.data?.path, PROTECTED_ROUTING_FILES);
  });
  if (hasReceiptOrIncompleteLogs) return false;
  const classifier = classifierIds(routedRequests(routing));
  return usageEvents.every(event => {
    if (!isProtectedFirewallPath(event.provenance?.path, PROTECTED_TOKEN_USAGE_PATHS)) return false;
    const { purpose, requestId } = event.data;
    if (purpose !== undefined && purpose !== null) return purpose === CLASSIFIER_PURPOSE;
    return typeof requestId === "string" && classifier.has(requestId);
  });
}

/** @param {unknown[]} events */
function routingObservation(events) {
  const verdict = events.filter(event => isRecord(event) && event.type === "routing.observation" && isRecord(event.data) && event.provenance?.component === "collector" && event.provenance?.phase === "conclusion").at(-1);
  return isRecord(verdict) ? validObservation(verdict.data) : null;
}

/**
 * What the run's session says about it: the routing verdict (contract 4), the pair AWF selected
 * (contract 1) and the run's cost from AWF's records. Only agent-phase AWF records count; threat
 * detection's are not the agent's.
 * @param {unknown[]} events
 * @param {{subAgentModels?: unknown, warn: (message: string) => void, run?: {id: string, attempt: number}}} options
 */
function sessionEvidence(events, { subAgentModels, warn, run }) {
  /**
   * @param {string} type
   * @returns {Record<string, any>[]}
   */
  const agentFirewallEvents = type => events.flatMap(event => (isRecord(event) && event.type === type && isRecord(event.data) && event.provenance?.component === "firewall" && event.provenance?.phase === "agent" ? [event] : []));
  // routing_analytics attributes AWF's records by their raw field names.
  const routingEvents = agentFirewallEvents("firewall.model_routing");
  const usageEvents = agentFirewallEvents("firewall.token_usage");
  /** @type {Record<string, any>[]} */
  const routing = routingEvents.map(({ data }) => ({ ...data, request_id: data.requestId, requested_model: data.requestedModel, requested_effort: data.requestedEffort, error_source: data.errorSource }));
  const routes = routedRequests(routing, { pairEvidence: true });
  const usage = usageEvents.map(event => event.data);
  const receipt = selectionReceipt(events);
  const selection = routing.filter(record => record.stage === "selection").at(-1);
  const incompleteRouting = events.some(
    event =>
      isRecord(event) &&
      event.type === "session.collection_warning" &&
      event.provenance?.component === "collector" &&
      event.provenance?.phase === "conclusion" &&
      warningAffectsFirewallPaths(event.data?.path, PROTECTED_MODEL_ROUTING_LOG_PATHS)
  );
  const protectedSubAgentSelections = incompleteRouting
    ? []
    : routingEvents.filter(event => isProtectedFirewallPath(event.provenance?.path, PROTECTED_MODEL_ROUTING_LOG_PATHS) && event.data?.stage === "subagent_selection").map(event => event.data);
  const effectiveSubAgentModels = resolveDeclaredSubAgentModels(subAgentModels, protectedSubAgentSelections);
  const preSelectionFailure = isPreSelectionFailure({ events, routingEvents, usageEvents, routing });
  let observation = routingObservation(events);
  const pair = selection ? pairName(selection) : null;
  const { actualPair, servedSelected } = servedPrimaryEvidence(routes, usage, effectiveSubAgentModels);
  const { cost, selectedConflict } = runCost(usage, routes, routing);
  const answers = routingJudgeAnswers(events, cost.credits, run);
  const quality = answers.get(QUALITY_ID);
  const environment = answers.get(ENVIRONMENT_ID);
  const threatDetected = hasConfirmedThreat(events);
  // Keep the failure verdict when the judge has already excused it as environmental,
  // unless threat detection confirmed a threat (never excusable by the environment judge).
  if (observation && observation.outcome !== "skip" && !pair && !(observation.outcome === "failure" && environment?.answer === "YES" && !threatDetected)) {
    observation = { outcome: "skip", reason: "unknown_evidence" };
  }
  const selectionSource = typeof selection?.selectionSource === "string" ? selection.selectionSource : null;
  const fallbackReason = typeof selection?.fallbackReason === "string" ? selection.fallbackReason : null;
  const fallbackTier = typeof selection?.fallbackTier === "string" ? selection.fallbackTier : null;
  const execution = events.filter(event => isRecord(event) && event.type === "agent.execution" && event.provenance?.component === "execution" && event.provenance?.phase === "agent").at(-1);
  let errors;
  try {
    if (isAgentExecutionEvent(execution)) errors = execution.data.categories.filter(isKnownAgentErrorCategory);
  } catch {
    warn("Ignoring invalid agent execution categories in the routing history");
  }
  const observations = observation?.outcome === "success" ? quality?.observations : observation?.outcome === "failure" && environment?.observations;
  return {
    observation,
    pair,
    cost,
    ...(actualPair ? { actualPair } : {}),
    ...(receipt && servedSelected && !selectedConflict ? { servedSelected: true } : {}),
    ...(receipt ? { receipt } : {}),
    ...(preSelectionFailure ? { preSelectionFailure: true } : {}),
    ...(threatDetected ? { threatDetected: true } : {}),
    ...(selectionSource ? { selectionSource } : {}),
    ...(fallbackReason ? { fallbackReason } : {}),
    ...(fallbackTier ? { fallbackTier } : {}),
    ...(quality ? { quality: quality.answer } : {}),
    ...(environment ? { environment: environment.answer } : {}),
    ...(observation?.outcome === "failure" && environment?.limit ? { limit: environment.limit } : {}),
    ...(observations ? { observations } : {}),
    ...(errors?.length ? { errors } : {}),
  };
}

/** @param {unknown} data */
function validObservation(data) {
  if (!isRecord(data) || !OUTCOMES.has(data.outcome)) return { outcome: "skip", reason: "unknown_evidence" };
  if (data.outcome !== "skip") return { outcome: data.outcome };
  return { outcome: "skip", reason: SKIP_REASONS.has(data.reason) ? data.reason : "unknown_evidence" };
}

/**
 * `<provider>/<wire model>@<effort>`, as AWF names the pair it selected.
 * @param {Record<string, any>} selection
 */
function pairName(selection) {
  const provider = typeof selection.selectedProvider === "string" && selection.selectedProvider ? selection.selectedProvider : selection.provider;
  const model = selection.wireModel;
  if (typeof provider !== "string" || !provider || typeof model !== "string" || !model) return null;
  const effort = typeof selection.selectedEffort === "string" && selection.selectedEffort ? selection.selectedEffort : "none";
  return `${mapProviderName(provider)}/${model}@${effort}`;
}

/** @param {unknown} value @returns {number | null} */
const count = value => (typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null);

/**
 * One selected request's counts as contract 4 defines them: input excluding cache, cache read, cache
 * write and output. AWF's records keep each provider's own input count, which includes cache for
 * some responses and not others. The record's flag says which when AWF provides it. Otherwise
 * Anthropic counts exclude cache, OpenAI counts include cache, and for Copilot (or any other
 * provider) an input count smaller than the cache cannot include it while any other count is taken
 * to include it, which undercounts only a request whose new input exceeds its cached input.
 * @param {Record<string, any>} used the record's usage
 * @param {unknown} [provider] the record's provider
 * @returns {number[] | null}
 */
function requestTokens(used, provider) {
  const input = count(used.inputTokens);
  const cacheRead = count(used.cacheReadInputTokens);
  const cacheWrite = count(used.cacheCreationInputTokens);
  const output = count(used.outputTokens);
  if (input === null || cacheRead === null || cacheWrite === null || output === null) return null;
  const cached = cacheRead + cacheWrite;
  const includesCache = typeof used.inputTokensIncludeCache === "boolean" ? used.inputTokensIncludeCache : provider === "anthropic" ? false : provider === "openai" ? true : input >= cached;
  // As AWF's credit meter reads an input count that includes cache.
  return [includesCache ? Math.max(0, input - cached) : input, cacheRead, cacheWrite, output];
}

/**
 * The run's cost from AWF's records (contract 4): `credits` over every agent request except the
 * router's classifier call, and `model_credits` and tokens over all `as_selected` requests,
 * even when the main agent and a sub-agent share the pair. Do not publish partial totals
 * when a completed request lacks usage.
 * @param {Record<string, any>[]} usage firewall.token_usage data
 * @param {ReturnType<typeof routedRequests>} routes
 * @param {Record<string, any>[]} routing original request evidence, before conflicting routes are collapsed
 */
function runCost(usage, routes, routing) {
  const classifier = classifierIds(routes);
  const seen = new Set();
  /** @type {number | null} */
  let credits = 0;
  /** @type {number | null} */
  let modelCredits = 0;
  /** @type {number[] | null} */
  let tokens = [0, 0, 0, 0];
  /** @type {number | null} */
  let reasoning = 0;
  let requests = 0;
  let selected = 0;
  let selectedConflict = false;
  for (const record of usage) {
    const id = typeof record.requestId === "string" && record.requestId ? record.requestId : null;
    if (record.purpose === CLASSIFIER_PURPOSE || (id && classifier.has(id))) continue;
    const route = id ? routes.get(id) : null;
    if (!route || (route.routed === "as_selected" && usageConflictsWithRequest(route, record))) selectedConflict = true;
    // Count each proxy request once, even when it appears in replicated logs.
    if (id && seen.has(id)) continue;
    if (id) seen.add(id);
    requests++;
    const aic = count(record.aic);
    credits = credits === null || aic === null ? null : credits + aic;
    if (route?.routed !== "as_selected") continue;
    selected++;
    modelCredits = modelCredits === null || aic === null ? null : modelCredits + aic;
    const used = isRecord(record.usage) ? record.usage : {};
    const counts = requestTokens(used, record.provider);
    if (tokens === null || counts === null) {
      tokens = null;
      continue;
    }
    const totals = tokens;
    tokens = counts.map((value, index) => totals[index] + value);
    const reasoned = count(used.reasoningOutputTokens);
    reasoning = reasoning === null || reasoned === null ? null : reasoning + reasoned;
  }
  let missingUsage = false;
  let missingSelectedUsage = false;
  for (const route of routing) {
    const id = route.request_id;
    if (route.stage !== "request" || route.purpose === CLASSIFIER_PURPOSE || classifier.has(id)) continue;
    const missing = route.outcome === "completed" && !seen.has(id);
    if (missing) missingUsage = true;
    if (route.routed !== "as_selected") continue;
    if (missing) missingSelectedUsage = true;
    if (!routes.get(id) || hasModelFallback(route)) selectedConflict = true;
  }
  const hasSelectedCost = selected > 0 && !selectedConflict && !missingSelectedUsage;
  const round = (/** @type {number | null} */ value) => (value === null ? null : Number(value.toFixed(6)));
  const totalCredits = requests > 0 && !missingUsage ? round(credits) : null;
  return {
    selectedConflict,
    cost: {
      credits: totalCredits,
      model_credits: totalCredits !== null && hasSelectedCost ? round(modelCredits) : null,
      tokens: hasSelectedCost && tokens !== null ? [...tokens, reasoning] : null,
    },
  };
}

module.exports = { hasConfirmedThreat, routingJudgeAnswers, routingObservation, sessionEvidence };
