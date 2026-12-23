"use strict";

const { iterateJsonl, readJsonlFile, readJsonlFileEvents } = require("./jsonl_helpers.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { ERR_SYSTEM } = require("./error_codes.cjs");
const { PROTECTED_MODEL_ROUTING_LOG_PATHS, PROTECTED_RECEIPT_PATHS, TOKEN_USAGE_ARTIFACT_PATHS } = require("./routing_firewall_paths.cjs");

const ROUTING_STATUSES = new Set(["selected", "pending", "failed", "rejected", "unavailable"]);
const ROUTING_EFFORTS = new Set(["none", "minimal", "low", "medium", "high", "xhigh", "max", "off"]);
const ROUTING_SELECTION_SOURCES = new Set(["router", "fallback"]);
const ROUTING_FALLBACK_TIERS = new Set(["standard", "premium", "unclassified", "lightweight", "none"]);
const ROUTING_ERROR_IDENTIFIER = /^[A-Za-z0-9_.:-]{1,64}$/;
const ROUTING_TASK_TYPES = new Set(["explain", "plan", "fix", "refactor", "chore", "implement", "unknown"]);
const ROUTING_SCOPES = new Set(["local", "multi_file", "subsystem", "cross_system", "unknown"]);
const ROUTING_COMPLEXITIES = new Set(["trivial", "easy", "medium", "hard", "expert", "unknown"]);
const ROUTING_OBSERVATION_SKIP_REASONS = new Set(["cancelled", "infrastructure", "rate_limited", "pair_mismatch", "unknown_evidence"]);
const ADAPTIVE_ROUTING_ROLES = new Set(["serve", "test", "probe", "ordinary"]);
const ADAPTIVE_ROUTING_REASONS = new Set([
  "summary_missing",
  "invalid_evidence",
  "selection_rejected",
  "router_fallback",
  "incumbent_chosen",
  "incumbent_switched",
  "no_challenger",
  "all_suspended",
  "explore_denied",
  "attempt_not_first",
  "share_taken",
  "no_turn",
  "probe_due",
  "challenger_hopeful_clears_need",
  "lower_effort",
  "go_down",
  "go_up",
  "next_model",
]);
const ADAPTIVE_ROUTING_EXPLORE_REASONS = new Set([
  "clear",
  "rerun",
  "earlier_run_unsaved",
  "stale_run",
  "listing_incomplete",
  "listing_failed",
  "before_reset",
  "older_definition",
  "unexplained_runs",
  "ineligible",
  "routing_disabled",
  "state_unreadable",
  "summary_path_unavailable",
  "summary_too_large",
  "summary_write_failed",
]);
/** @typedef {{ status: string, mode: string, router_version: string, failure_code?: string, objective: string, task_type: string, scope: string, complexity: string, degraded?: boolean, classifier_aic?: number, classifier_model?: string, classifier_attempts?: number, deviated_requests?: number, selection_source?: string, fallback_reason?: string }} ModelRoutingSummary */

/** @param {unknown} value @returns {string} */
function validateModelIdentifier(value) {
  if (typeof value !== "string") return "";
  // Reject rather than repair telemetry that could forge footer marker fields.
  if (!value || value.length > 128 || /[^A-Za-z0-9._/:@-]/.test(value)) return "";
  return value;
}

function requestedModelIdentifier(value) {
  return validateModelIdentifier(typeof value === "string" ? value.split("?")[0] : value);
}

function observedSelectionModel(info, fallbackModel) {
  const selection = info.model_selection;
  switch (selection?.status) {
    case "unavailable":
      return "";
    case "substituted":
      return validateModelIdentifier(selection.effective_model);
    case "observed":
      return fallbackModel || validateModelIdentifier(selection.effective_model);
    default:
      return null;
  }
}

function readFallbackMetadata(filePath) {
  try {
    return JSON.parse(require("fs").readFileSync(filePath, "utf8"));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Cannot read model fallback metadata '${filePath}': ${getErrorMessage(error)}`, { cause: error });
  }
}

function resolveAwInfoPath(infoPath) {
  return infoPath;
}

function recordFallbackModel(model, env, infoPath) {
  const fs = require("fs");
  const info = fs.existsSync(infoPath) ? readFallbackMetadata(infoPath) : {};
  const phase = env.GH_AW_PHASE || "agent";
  if (phase === "agent") {
    info.model = observedSelectionModel(info, model) ?? model;
    info.fallback_model = model;
  } else {
    info[`${phase}_fallback_model`] = model;
  }
  try {
    fs.mkdirSync(require("path").dirname(infoPath), { recursive: true });
    fs.writeFileSync(infoPath, JSON.stringify(info, null, 2));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Cannot record model fallback metadata '${infoPath}': ${getErrorMessage(error)}`, { cause: error });
  }
}

function getFallbackModel(infoPath = `${process.env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`, phase = "agent") {
  const fs = require("fs");
  const resolvedPath = resolveAwInfoPath(infoPath);
  if (!fs.existsSync(resolvedPath)) return "";
  const info = readFallbackMetadata(resolvedPath);
  const model = phase === "agent" ? info.fallback_model : info[`${phase}_fallback_model`];
  return validateModelIdentifier(model);
}

function validateRoutingEffort(value) {
  return typeof value === "string" && ROUTING_EFFORTS.has(value) ? value : "";
}

function recordModelRouting(routing, env = process.env, infoPath = `${env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`) {
  if (!routing || !ROUTING_STATUSES.has(routing.status)) return null;
  const wireModel = validateModelIdentifier(routing.wire_model || routing.model);
  if (routing.status === "selected" && !wireModel) return null;
  const effort = routing.effort == null ? "" : validateRoutingEffort(routing.effort);
  if (routing.effort != null && !effort) return null;
  const appliedEffort = routing.applied_effort == null ? "" : validateRoutingEffort(routing.applied_effort);
  if (routing.applied_effort != null && !appliedEffort) return null;

  const fs = require("fs");
  const info = fs.existsSync(infoPath) ? readFallbackMetadata(infoPath) : {};
  const requestedModel = requestedModelIdentifier(info.requested_model || info.model || env.GH_AW_INFO_MODEL || env.GH_AW_ENGINE_MODEL);
  const selectionSource = typeof routing.selection_source === "string" && ROUTING_SELECTION_SOURCES.has(routing.selection_source) ? routing.selection_source : "";
  const fallbackReason = routing.fallback_reason === null ? null : typeof routing.fallback_reason === "string" && ROUTING_ERROR_IDENTIFIER.test(routing.fallback_reason) ? routing.fallback_reason : undefined;
  const fallbackTier = routing.fallback_tier === null ? null : typeof routing.fallback_tier === "string" && ROUTING_FALLBACK_TIERS.has(routing.fallback_tier) ? routing.fallback_tier : undefined;
  const modelRouting = {
    status: routing.status,
    source: "awf-routing",
    ...(routing.provider ? { provider: validateModelIdentifier(routing.provider) } : {}),
    ...(wireModel ? { wire_model: wireModel, model: validateModelIdentifier(routing.model) || wireModel } : {}),
    ...(effort ? { effort } : {}),
    ...(appliedEffort ? { applied_effort: appliedEffort } : {}),
    ...(routing.endpoint ? { endpoint: validateModelIdentifier(routing.endpoint) } : {}),
    ...(routing.selected_endpoint ? { selected_endpoint: validateModelIdentifier(routing.selected_endpoint) } : {}),
    ...(routing.mode ? { mode: validateModelIdentifier(routing.mode) } : {}),
    ...(routing.selected_id ? { selected_id: validateModelIdentifier(routing.selected_id) } : {}),
    ...(routing.router_version ? { router_version: validateModelIdentifier(routing.router_version) } : {}),
    ...(selectionSource ? { selection_source: selectionSource } : {}),
    ...(fallbackReason !== undefined ? { fallback_reason: fallbackReason } : {}),
    ...(fallbackTier !== undefined ? { fallback_tier: fallbackTier } : {}),
    ...(routing.failure_code ? { failure_code: validateModelIdentifier(routing.failure_code) } : {}),
    ...(routing.detail ? { detail: String(routing.detail).slice(0, 512) } : {}),
  };
  if (requestedModel) {
    info.requested_model = requestedModel;
    if (info.model !== wireModel) info.requested_model = validateModelIdentifier(info.requested_model);
  }
  info.model_routing = modelRouting;
  if (routing.status === "selected") {
    info.model = observedSelectionModel(info, validateModelIdentifier(info.fallback_model)) ?? wireModel;
    info.routed_model = wireModel;
  }
  try {
    fs.mkdirSync(require("path").dirname(infoPath), { recursive: true });
    fs.writeFileSync(infoPath, JSON.stringify(info, null, 2));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Cannot record model routing metadata '${infoPath}': ${getErrorMessage(error)}`, { cause: error });
  }
  return modelRouting;
}

function getModelRouting(infoPath = `${process.env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`, phase = "agent") {
  if (phase !== "agent") return null;
  const fs = require("fs");
  const resolvedPath = resolveAwInfoPath(infoPath);
  if (!fs.existsSync(resolvedPath)) return null;
  const info = readFallbackMetadata(resolvedPath);
  const routing = info.model_routing;
  if (!routing || !ROUTING_STATUSES.has(routing.status)) return null;
  return {
    ...routing,
    wire_model: validateModelIdentifier(routing.wire_model),
    effort: validateRoutingEffort(routing.effort) || "",
    applied_effort: validateRoutingEffort(routing.applied_effort) || "",
    requested_model: requestedModelIdentifier(info.requested_model),
  };
}

function readModelRoutingSession(sessionPath) {
  const events = [];
  try {
    for (const event of readJsonlFile(sessionPath)) {
      const provenance = event?.provenance;
      const agentEvent =
        (event?.type === "workflow.info" && provenance?.component === "workflow" && provenance?.phase === "agent") ||
        ((event?.type === "firewall.model_routing" || event?.type === "firewall.token_usage") && provenance?.component === "firewall" && provenance?.phase === "agent");
      if (agentEvent) events.push(event);
    }
  } catch {
    return [];
  }
  return events;
}

/**
 * Candidate gh-aw roots holding firewall logs: primary GH_AW_TMP_DIR plus ARC/DinD RUNNER_TEMP/gh-aw.
 * @param {string} ghAwDir
 * @param {Record<string, string | undefined>} [env]
 */
function firewallLogRoots(ghAwDir, env = process.env) {
  const path = require("path");
  const roots = [ghAwDir];
  const runnerTemp = typeof env.RUNNER_TEMP === "string" ? env.RUNNER_TEMP.trim() : "";
  if (runnerTemp) {
    const arcRoot = path.join(runnerTemp, "gh-aw");
    if (path.resolve(arcRoot) !== path.resolve(ghAwDir)) roots.push(arcRoot);
  }
  return roots;
}

/**
 * Reads models from successful agent requests in the AWF token-usage log.
 * Returns null when no log exists so callers can fall back to the unified session.
 * @param {string} ghAwDir
 * @returns {string[] | null}
 */
function readAgentTokenUsageModels(ghAwDir) {
  const fs = require("fs");
  const path = require("path");
  const logPath = TOKEN_USAGE_ARTIFACT_PATHS.map(relativePath => path.join(ghAwDir, relativePath)).find(candidate => fs.existsSync(candidate));
  if (!logPath) return null;
  const models = [];
  try {
    for (const record of readJsonlFile(logPath)) {
      if (typeof record?._schema !== "string" || !record._schema.startsWith("token-usage/")) continue;
      if (record.purpose && record.purpose !== "agent") continue;
      const status = Number(record.status);
      if (!(status >= 200 && status < 300)) continue;
      models.push(record.model);
    }
  } catch {
    return null;
  }
  return models;
}

function readSuccessfulAgentUsageModels(infoPath, phase) {
  if (phase !== "agent") return [];
  const path = require("path");
  const ghAwDir = path.dirname(infoPath);
  let requestModels = readAgentTokenUsageModels(ghAwDir);
  if (requestModels === null) {
    requestModels = [];
    for (const event of readModelRoutingSession(path.join(ghAwDir, "usage/aw_session.jsonl"))) {
      if (event.type !== "firewall.token_usage" || (event.data?.purpose && event.data.purpose !== "agent") || Number(event.data?.status) >= 400) continue;
      requestModels.push(event.data?.model);
    }
  }
  return requestModels.map(validateModelIdentifier).filter(model => model && model.toLowerCase() !== "auto");
}

function readFirewallProxyRecords(ghAwDir, relativePaths, predicate, env = process.env) {
  const path = require("path");
  const roots = firewallLogRoots(ghAwDir, env);
  for (const relativePath of relativePaths) {
    for (const root of roots) {
      const records = [];
      try {
        for (const record of readJsonlFile(path.join(root, relativePath))) {
          if (predicate(record)) records.push(record);
        }
      } catch {
        continue;
      }
      if (records.length > 0) return records;
    }
  }
  return [];
}

const isModelRoutingRecord = record => typeof record?._schema === "string" && record._schema.startsWith("model-routing/");

function readModelRoutingProxyRecords(ghAwDir, env = process.env) {
  const protectedRecords = readFirewallProxyRecords(ghAwDir, PROTECTED_MODEL_ROUTING_LOG_PATHS, isModelRoutingRecord, env);
  if (protectedRecords.length > 0) return protectedRecords;
  const path = require("path");
  const fs = require("fs");
  const roots = firewallLogRoots(ghAwDir, env);
  if (PROTECTED_MODEL_ROUTING_LOG_PATHS.some(rel => roots.some(root => fs.existsSync(path.join(root, rel))))) {
    return [];
  }
  return readFirewallProxyRecords(ghAwDir, ["sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl"], isModelRoutingRecord, env);
}

function isLegacyEndpointOnlyDeviation(schema) {
  const match = /^model-routing\/v?(\d+)\.(\d+)\.(\d+)/.exec(schema || "");
  if (!match) return false;
  const [, major, minor, patch] = match.map(Number);
  return major === 0 && (minor < 28 || (minor === 28 && patch < 39));
}

function countDeviatedModelRoutingRequests(records, schema) {
  const legacyEndpointOnly = isLegacyEndpointOnlyDeviation(schema);
  return records.filter(record => {
    if (record?.routed !== "deviated") return false;
    const deviations = record.deviations;
    return !(legacyEndpointOnly && Array.isArray(deviations) && deviations.length === 1 && deviations[0] === "endpoint");
  }).length;
}

function classifierAIC(sessionEvents) {
  const classifierUsage = sessionEvents.filter(event => event.type === "firewall.token_usage" && event.data?.purpose === "routing_classification");
  if (classifierUsage.length === 0) return undefined;

  let total = 0;
  for (const event of classifierUsage) {
    const reportedAIC = event.data.aic;
    if (typeof reportedAIC !== "number" || !Number.isFinite(reportedAIC) || reportedAIC < 0) return undefined;
    total += reportedAIC;
  }
  return total;
}

function firstValidated(...values) {
  for (const value of values) {
    const validated = validateModelIdentifier(value);
    if (validated) return validated;
  }
  return "";
}

function firstAllowed(allowedValues, ...values) {
  return values.find(value => typeof value === "string" && allowedValues.has(value)) || "";
}

function firstErrorIdentifier(...values) {
  return values.find(value => typeof value === "string" && ROUTING_ERROR_IDENTIFIER.test(value)) || "";
}

function resolveModelRoutingSummary({
  infoPath = `${process.env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`,
  sessionPath = `${process.env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/usage/aw_session.jsonl`,
  ghAwDir = process.env.GH_AW_TMP_DIR || "/tmp/gh-aw",
  env = process.env,
} = {}) {
  const sessionEvents = readModelRoutingSession(sessionPath);
  const workflowInfo = sessionEvents.find(event => event.type === "workflow.info")?.data;
  const sessionRouting = workflowInfo?.modelRouting ?? workflowInfo?.model_routing ?? {};
  const sessionRecords = sessionEvents.filter(event => event.type === "firewall.model_routing").map(event => event.data);
  const sessionSelection = sessionRecords.find(record => record?.stage === "selection");
  const runnerRouting = resolveEffectiveModel(infoPath, "agent", env).routing ?? {};

  // The agent post-step runs before the usage-artifact step writes aw_session.jsonl.
  // Use runner-written routing metadata for routing state, and proxy records for classifier details.
  const proxyRecords = readModelRoutingProxyRecords(ghAwDir, env);
  const proxySelection = proxyRecords.filter(record => record.stage === "selection").at(-1);
  const proxyRequests = proxyRecords.filter(record => record.stage === "request");
  const proxySchema = proxyRecords.find(record => record?._schema)?.["_schema"] || "";
  const sessionRequests = sessionRecords.filter(record => record?.stage === "request");
  const requestRecords = sessionRequests.length ? sessionRequests : proxyRequests;
  const requestSchema = sessionRecords.find(record => typeof (record?._schema || record?.schema) === "string")?._schema || sessionRecords.find(record => typeof record?.schema === "string")?.schema || proxySchema;

  const status = [runnerRouting.status, sessionRouting.status].find(value => typeof value === "string" && ROUTING_STATUSES.has(value));
  if (!status) return null;

  const selection = sessionSelection || proxySelection || {};
  const objective = selection.objective?.goal ?? selection.objective?.Goal;
  const labels = selection.labels ?? {};
  const classifierAic = classifierAIC(sessionEvents);
  // The real session file does not exist yet when this span is sent, and the agent could write one, so trust only AWF's log here.
  const classifierModel = validateModelIdentifier(proxySelection?.classifier_model);
  const classifierAttempts = proxySelection?.classifier_attempts;
  const selectionSource = firstAllowed(ROUTING_SELECTION_SOURCES, runnerRouting.selection_source, sessionRouting.selectionSource, sessionRouting.selection_source, selection.selectionSource, selection.selection_source);
  const fallbackReason = selectionSource === "fallback" ? firstErrorIdentifier(runnerRouting.fallback_reason, sessionRouting.fallbackReason, sessionRouting.fallback_reason, selection.fallbackReason, selection.fallback_reason) : "";
  /** @type {ModelRoutingSummary} */
  const result = {
    status,
    mode: firstValidated(runnerRouting.mode, sessionRouting.mode, sessionRouting.Mode),
    router_version: firstValidated(runnerRouting.router_version, runnerRouting.routerVersion, runnerRouting.router?.version, sessionRouting.routerVersion, sessionRouting.router_version, sessionRouting.router?.version),
    ...(status !== "selected"
      ? {
          failure_code: firstValidated(runnerRouting.failure_code, runnerRouting.failureCode, sessionRouting.failureCode, sessionRouting.failure_code),
        }
      : {}),
    objective: firstValidated(objective),
    task_type: firstAllowed(ROUTING_TASK_TYPES, labels.task_type, labels.taskType),
    scope: firstAllowed(ROUTING_SCOPES, labels.scope),
    complexity: firstAllowed(ROUTING_COMPLEXITIES, labels.task_complexity, labels.taskComplexity),
    ...(typeof classifierAic === "number" ? { classifier_aic: classifierAic } : {}),
    ...(classifierModel ? { classifier_model: classifierModel } : {}),
    ...(Number.isSafeInteger(classifierAttempts) && classifierAttempts >= 0 ? { classifier_attempts: classifierAttempts } : {}),
    ...(selectionSource ? { selection_source: selectionSource } : {}),
    ...(fallbackReason ? { fallback_reason: fallbackReason } : {}),
  };
  if (typeof selection.degraded_classification === "boolean") {
    result.degraded = selection.degraded_classification;
  } else if (typeof selection.degradedClassification === "boolean") {
    result.degraded = selection.degradedClassification;
  }
  if (requestRecords.length > 0) {
    result.deviated_requests = countDeviatedModelRoutingRequests(requestRecords, requestSchema);
  }
  return result;
}

/**
 * Derive `<provider>/<wireModel>@<effort>` from a model-routing selection record for receipt pair matching.
 * @param {Record<string, any> | null | undefined} selection
 */
function selectionPairFromRecord(selection) {
  if (!selection || typeof selection !== "object") return "";
  const provider = selection.selectedProvider || selection.selected_provider || selection.provider || "";
  const wireModel = selection.wireModel || selection.wire_model || "";
  if (typeof provider !== "string" || !provider || typeof wireModel !== "string" || !wireModel) return "";
  const effort = selection.selectedEffort || selection.selected_effort || selection.applied_effort || selection.effort || "none";
  return `${provider === "copilot" ? "github-copilot" : provider}/${wireModel}@${typeof effort === "string" && effort ? effort : "none"}`;
}

/**
 * Resolve selection_source and fallback_reason strictly from protected AWF selection records
 * (never aw_info.json or agent-writable firewall-audit-logs), matching §10.3.2.
 *
 * @param {{ ghAwDir?: string, env?: Record<string, string | undefined> }} [options]
 * @returns {{ selection_source: string, fallback_reason?: string } | null}
 */
function resolveRoutingSelectionProvenance({ ghAwDir = process.env.GH_AW_TMP_DIR || "/tmp/gh-aw", env = process.env } = {}) {
  const proxySelection = readFirewallProxyRecords(ghAwDir, PROTECTED_MODEL_ROUTING_LOG_PATHS, isModelRoutingRecord, env)
    .filter(record => record.stage === "selection")
    .at(-1);
  const selectionSource = firstAllowed(ROUTING_SELECTION_SOURCES, proxySelection?.selection_source, proxySelection?.selectionSource);
  if (!selectionSource) return null;
  const fallbackReason = selectionSource === "fallback" ? firstErrorIdentifier(proxySelection?.fallback_reason, proxySelection?.fallbackReason) : "";
  return { selection_source: selectionSource, ...(fallbackReason ? { fallback_reason: fallbackReason } : {}) };
}

/**
 * Resolve how AWF's model list loaded, strictly from protected AWF logs, matching §10.3.2.
 * A run that stopped before selecting a model has this on its failure record instead.
 *
 * @param {{ ghAwDir?: string, env?: Record<string, string | undefined> }} [options]
 * @returns {{ attempts?: number, result?: string }}
 */
function resolveModelListTelemetry({ ghAwDir = process.env.GH_AW_TMP_DIR || "/tmp/gh-aw", env = process.env } = {}) {
  const records = readFirewallProxyRecords(ghAwDir, PROTECTED_MODEL_ROUTING_LOG_PATHS, isModelRoutingRecord, env);
  const record = records.filter(({ stage }) => stage === "selection").at(-1) ?? records.filter(({ stage }) => stage === "failure").at(-1);
  const attempts = record?.model_list_attempts;
  const result = firstErrorIdentifier(record?.model_list_result);
  return { ...(Number.isSafeInteger(attempts) && attempts > 0 ? { attempts } : {}), ...(result ? { result } : {}) };
}

/**
 * Resolve bounded adaptive routing telemetry for the agent job's conclusion OTLP span.
 * Reads ONLY AWF-protected proxy logs (never agent-writable aw_session.jsonl or
 * sandbox/firewall-audit-logs) across GH_AW_TMP_DIR and ARC/DinD RUNNER_TEMP/gh-aw.
 *
 * @param {{ ghAwDir?: string, env?: Record<string, string | undefined> }} [options]
 * @returns {{ role?: string, reason?: string, selection_differs?: boolean, explore_reason: string } | null}
 */
function resolveAdaptiveRoutingTelemetry({ ghAwDir = process.env.GH_AW_TMP_DIR || "/tmp/gh-aw", env = process.env } = {}) {
  const exploreReason = firstAllowed(ADAPTIVE_ROUTING_EXPLORE_REASONS, env.GH_AW_ADAPTIVE_ROUTING_EXPLORE_REASON);
  if (!exploreReason) return null;

  const out = { explore_reason: exploreReason };
  const receipt = readFirewallProxyRecords(ghAwDir, PROTECTED_RECEIPT_PATHS, r => r && typeof r === "object" && !Array.isArray(r) && r.event === "adaptive_selection", env).at(-1);
  const rawRunId = String(env.GITHUB_RUN_ID || "").trim();
  const expectedAttempt = Number(env.GITHUB_RUN_ATTEMPT || 1);
  const role = firstAllowed(ADAPTIVE_ROUTING_ROLES, receipt?.role);
  if (!receipt || !role || !/^[1-9]\d*$/.test(rawRunId) || String(receipt.run?.id || "") !== rawRunId || !Number.isInteger(expectedAttempt) || expectedAttempt < 1 || Number(receipt.run?.attempt) !== expectedAttempt) {
    return out;
  }

  const reason = firstAllowed(ADAPTIVE_ROUTING_REASONS, receipt.reason);
  // AWF's v2 receipt retains the wire mode, even though the span no longer reports it.
  if (receipt.mode === "live") {
    const proxySelection = readFirewallProxyRecords(ghAwDir, PROTECTED_MODEL_ROUTING_LOG_PATHS, isModelRoutingRecord, env)
      .filter(record => record.stage === "selection")
      .at(-1);
    const selectedPair = selectionPairFromRecord(proxySelection);
    if (selectedPair && receipt.selected === selectedPair) {
      return {
        ...out,
        role,
        ...(reason ? { reason } : {}),
        ...(typeof receipt.ordinary === "string" ? { selection_differs: selectedPair !== receipt.ordinary } : {}),
      };
    }
  }
  if ((receipt.mode === "live" || receipt.mode == null) && role === "ordinary" && (reason === "summary_missing" || reason === "invalid_evidence")) {
    return { ...out, role, reason };
  }
  return out;
}

/**
 * Read the collector-emitted `routing.observation` verdict from `usage/aw_session.jsonl` (T-UAS-094).
 * Only events with `provenance.component === "collector"` and `provenance.phase === "conclusion"` are trusted.
 * Returns null when absent, unreadable, or malformed; never synthesizes `"skip"`.
 *
 * @param {string} sessionPath
 * @returns {{ outcome: "success" | "failure" } | { outcome: "skip", skip_reason: string } | null}
 */
function resolveRoutingObservation(sessionPath) {
  if (typeof sessionPath !== "string" || !sessionPath) return null;
  /** @param {unknown} value @returns {value is Record<string, any>} */
  const isObject = value => value !== null && typeof value === "object" && !Array.isArray(value);
  /** @type {any} */
  let lastTrusted = null;
  try {
    for (const record of readJsonlFileEvents(sessionPath, { fatalUTF8: true, jsonWhitespaceOnly: true })) {
      if (record.type === "invalid") {
        if (record.reason === "blank" && /^[ \t\r\n]*$/.test(record.rawLine)) continue;
        return null;
      }
      const event = record.value;
      if (!isObject(event) || typeof event.type !== "string" || !event.type || !isObject(event.data)) {
        return null;
      }
      if (event.type === "routing.observation" && isObject(event.provenance) && event.provenance.component === "collector" && event.provenance.phase === "conclusion") {
        lastTrusted = event;
      }
    }
  } catch {
    return null;
  }
  const data = lastTrusted?.data;
  if (!isObject(data)) return null;
  if (data.outcome === "success" || data.outcome === "failure") {
    if (data.reason !== undefined) return null;
    return { outcome: data.outcome };
  }
  if (data.outcome === "skip") {
    if (typeof data.reason !== "string" || !ROUTING_OBSERVATION_SKIP_REASONS.has(data.reason)) return null;
    return { outcome: "skip", skip_reason: data.reason };
  }
  return null;
}

function resolveEffectiveModel(infoPath = `${process.env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`, phase = process.env.GH_AW_PHASE || "agent", env = process.env) {
  let routing = getModelRouting(infoPath, phase);
  if (!routing && typeof env.GH_AW_MODEL_ROUTING_STATUS === "string" && ROUTING_STATUSES.has(env.GH_AW_MODEL_ROUTING_STATUS)) {
    routing = {
      status: env.GH_AW_MODEL_ROUTING_STATUS,
      wire_model: env.GH_AW_MODEL_ROUTING_STATUS === "selected" ? validateModelIdentifier(env.GH_AW_ENGINE_MODEL) : "",
      effort: validateRoutingEffort(env.GH_AW_ENGINE_MODEL_EFFORT),
      applied_effort: validateRoutingEffort(env.GH_AW_ENGINE_MODEL_EFFORT),
      requested_model: validateModelIdentifier(env.GH_AW_INFO_MODEL || env.GH_AW_ENGINE_MODEL),
    };
  }
  const fallbackModel = getFallbackModel(infoPath, phase);
  const routedModel = routing?.status === "selected" ? validateModelIdentifier(routing.wire_model) : "";
  const primaryModel = validateModelIdentifier(env.GH_AW_PRIMARY_MODEL);
  const configuredModel = validateModelIdentifier(env.GH_AW_ENGINE_MODEL);
  const fs = require("fs");
  const info = fs.existsSync(infoPath) ? readFallbackMetadata(infoPath) : {};
  const selection = phase === "agent" ? info.model_selection : null;
  const observedModel = phase === "agent" ? observedSelectionModel(info, fallbackModel) : null;
  const usageModels = readSuccessfulAgentUsageModels(infoPath, phase);
  const observed = observedModel !== null;
  const model = observedModel ?? (fallbackModel || (routing ? (routing.status === "selected" ? routedModel || primaryModel || configuredModel : "") : configuredModel));
  return {
    model,
    observedModel: observedModel || "",
    hasModelEvidence: Boolean(model && model.toLowerCase() !== "auto") || Boolean(fallbackModel || observedModel || routing?.status === "selected" || usageModels.length),
    usageModels,
    fallbackModel,
    routing,
    selection,
    requestedModel: requestedModelIdentifier(observed ? info.requested_model || selection.configured_model : routing?.requested_model || (routing ? env.GH_AW_INFO_MODEL || env.GH_AW_ENGINE_MODEL : "")),
    effort: routing?.status === "selected" ? routing.applied_effort || routing.effort : "",
  };
}

/**
 * @param {string} [infoPath]
 * @param {string} [phase]
 * @param {Record<string, string|undefined>} [env]
 * @param {{ format?: "short"|"full" }} [options]
 */
function getEffectiveModelLabel(infoPath = `${process.env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`, phase = process.env.GH_AW_PHASE || "agent", env = process.env, { format = "short" } = {}) {
  const attribution = resolveEffectiveModel(infoPath, phase, env);
  const { reduceModelNameToIdentifier } = require("./model_aliases.cjs");
  const isFull = format === "full";
  const modelLabel = isFull ? modelIdentifierForDisplay(attribution.model) : reduceModelNameToIdentifier(attribution.model);
  if (!attribution.routing) {
    const requested = attribution.requestedModel || requestedModelIdentifier(env.GH_AW_INFO_MODEL || env.GH_AW_ENGINE_MODEL);
    if (requested.toLowerCase() !== "auto") {
      if (isFull && attribution.fallbackModel) {
        return formatFullFallbackAttribution(attribution, requested);
      }
      if (isFull && requested && attribution.observedModel && !sameModelIdentifier(requested, attribution.observedModel)) {
        return `requested: ${modelIdentifierForDisplay(requested)} · observed: ${modelIdentifierForDisplay(attribution.observedModel)}`;
      }
      return modelLabel;
    }
    const models = new Set();
    if (phase === "agent") {
      for (const model of attribution.usageModels) models.add(model);
      const observedModels = attribution.selection?.status === "observed" ? attribution.selection.observed_models : null;
      // Native observations name the model Copilot requested, not a proxy fallback replacement.
      if (!models.size && !attribution.fallbackModel && Array.isArray(observedModels)) {
        for (const value of observedModels) {
          const model = validateModelIdentifier(value);
          if (model && model.toLowerCase() !== "auto") models.add(model);
        }
      }
    }
    if (!models.size && !attribution.fallbackModel && attribution.model && attribution.model.toLowerCase() !== "auto") models.add(attribution.model);
    const names = isFull ? uniqueFullModelIdentifiers(models) : [...new Set([...models].map(formatAttributionModelName).filter(Boolean))];
    if (names.length) return `auto (${names.join(", ")})`;
    if (attribution.fallbackModel) {
      return isFull ? formatFullFallbackAttribution(attribution, "auto") : modelLabel;
    }
    return "auto";
  }
  if (attribution.routing.status === "selected") {
    const routedModel = isFull ? modelIdentifierForDisplay(attribution.routing.wire_model) : reduceModelNameToIdentifier(attribution.routing.wire_model);
    const routed = `routed: ${routedModel}${attribution.effort ? ` ${attribution.effort}` : ""}`;
    if (isFull) {
      const requestedModel = modelIdentifierForDisplay(attribution.requestedModel);
      const observedModel = modelIdentifierForDisplay(attribution.observedModel);
      const parts = [];
      if (requestedModel) parts.push(`requested: ${requestedModel}`);
      if (routedModel) parts.push(routed);
      if (attribution.fallbackModel) {
        appendFullFallbackModelParts(parts, attribution);
      } else if (observedModel && !sameModelIdentifier(observedModel, routedModel)) {
        parts.push(`observed: ${observedModel}`);
      }
      return parts.join(" · ");
    }
    if (!attribution.fallbackModel && !sameModelIdentifier(attribution.model, attribution.routing.wire_model)) return `observed: ${modelLabel} (${routed})`;
    return attribution.fallbackModel ? `fallback: ${modelLabel} (${routed})` : routed;
  }
  const failureCode = validateModelIdentifier(attribution.routing.failure_code);
  return `routing ${attribution.routing.status}${failureCode ? ` (${failureCode})` : ""}`;
}

function formatFullFallbackAttribution(attribution, requestedModel) {
  const parts = [];
  const requested = modelIdentifierForDisplay(requestedModel);
  if (requested) parts.push(`requested: ${requested}`);
  appendFullFallbackModelParts(parts, attribution);
  return parts.join(" · ");
}

function appendFullFallbackModelParts(parts, attribution) {
  const fallbackModel = modelIdentifierForDisplay(attribution.fallbackModel);
  if (fallbackModel) parts.push(`fallback: ${fallbackModel}`);
  const observedModel = modelIdentifierForDisplay(attribution.observedModel);
  if (observedModel && !sameModelIdentifier(observedModel, fallbackModel)) parts.push(`observed: ${observedModel}`);
}

function modelIdentifierForDisplay(model) {
  const identifier = validateModelIdentifier(model);
  return identifier.slice(identifier.lastIndexOf("/") + 1);
}

function uniqueFullModelIdentifiers(models) {
  const identifiers = new Map();
  for (const model of models) {
    const identifier = modelIdentifierForDisplay(model);
    if (identifier && !identifiers.has(identifier.toLowerCase())) identifiers.set(identifier.toLowerCase(), identifier);
  }
  return [...identifiers.values()];
}

function sameModelIdentifier(left, right) {
  const leftIdentifier = modelIdentifierForDisplay(left);
  const rightIdentifier = modelIdentifierForDisplay(right);
  return leftIdentifier !== "" && leftIdentifier.toLowerCase() === rightIdentifier.toLowerCase();
}

// Keep the full model version and tier readable rather than compressing them into an alias.
function formatAttributionModelName(model) {
  return model
    .replace(/^.*\//, "")
    .split(/[-_]/)
    .map(part => (/^(gpt|o\d+)$/i.test(part) ? part.toUpperCase() : /^\d/.test(part) ? part : part.charAt(0).toUpperCase() + part.slice(1)))
    .join(" ");
}

function recordFallbackModelFromUsage(content, env = process.env, infoPath = `${env.GH_AW_TMP_DIR || "/tmp/gh-aw"}/aw_info.json`, logger = console.warn) {
  let model = "";
  for (const entry of iterateJsonl(content, {
    lineFilter: line => line.includes('"model_fallback"'),
    onError: error => logger(`Skipping malformed AWF fallback usage record: ${getErrorMessage(error)}`),
  })) {
    if (typeof entry?._schema !== "string" || !entry._schema.startsWith("token-usage/") || !entry.model_fallback || Number(entry.status) >= 400) continue;
    const validated = validateModelIdentifier(entry.model || entry.model_fallback.model);
    if (validated) model = validated;
  }
  if (model) recordFallbackModel(model, env, infoPath);
  return model;
}

module.exports = {
  validateModelIdentifier,
  isModelRoutingRecord,
  getFallbackModel,
  recordFallbackModelFromUsage,
  recordModelRouting,
  getModelRouting,
  resolveAdaptiveRoutingTelemetry,
  resolveModelListTelemetry,
  resolveRoutingSelectionProvenance,
  resolveModelRoutingSummary,
  resolveRoutingObservation,
  resolveEffectiveModel,
  getEffectiveModelLabel,
  validateRoutingEffort,
};
