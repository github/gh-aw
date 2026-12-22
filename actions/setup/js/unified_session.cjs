// @ts-check
const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");
const { isIntegrityBelowMinimumDenial } = require("./parse_mcp_gateway_log.cjs");

const fs = require("fs");
const path = require("path");
const { isSessionEvent, isNestedSessionEvent, redactArtifactToolCalls, sessionScopeKey, sessionToolSuccess } = require("./agent_session.cjs");
const { hasCopilotConversation, deduplicateCopilotFallback, normalizeCopilotSession } = require("./copilot_session.cjs");
const { collectAddMaskedValues, serializeSessionArtifact, writeSessionArtifact, removeFailedSessionArtifacts } = require("./session_artifact.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { normalizeUnifiedSessionEvent, normalizeModelInventoryData, normalizeMCPInventory, evalResultRunId, azureBrokerEvent, isAdaptiveRoutingReceiptType } = require("./unified_session_payload.cjs");
const { ERR_SYSTEM, ERR_VALIDATION, ERR_PARSE } = require("./error_codes.cjs");
const { collectAgentExecution, parseAgentExitCode, validateAgentExitCode, isAgentExecutionEvent, hasCopilotModelCatalogRecovery } = require("./agent_execution.cjs");
const { normalizeEngineLogEntries, normalizeEngineSessionEvents, parseEngineLog } = require("./engine_log_parser.cjs");
const { sessionTimestamp, orderSessionSources } = require("./unified_session_order.cjs");
const { normalizeOtelEvents } = require("./unified_session_otel.cjs");
const { getApiProxyEventName } = require("./steering_helpers.cjs");
const { baselineQuote, estimateBaseline, projectModelConfig, resolveDeclaredSubAgentModels } = require("./routing_analytics.cjs");
const {
  PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS,
  PROTECTED_MODEL_ROUTING_LOG_PATHS,
  PROTECTED_RECEIPT_PATHS,
  PROTECTED_TOKEN_USAGE_PATHS,
  isProtectedFirewallPath,
  normalizeAgentRuntimeOutcome,
  warningAffectsFirewallPaths,
} = require("./routing_firewall_paths.cjs");
const { routedRun, routingOutcome, summarizeAgentOutput, detectionVerdict, safeOutputsContractRejected } = require("./routing_observation.cjs");
const { hasConfirmedThreat, routingJudgeAnswers } = require("./routing_evidence.cjs");
const { routingFailureStreak } = require("./routing_judge_observations.cjs");
const { detectOutputTokenExhaustion } = require("./output_token_exhaustion.cjs");
const { normalizeHarnessRetryRecord } = require("./harness_retry_record.cjs");
const { parseHarnessAttempts, correlateHarnessAttempts } = require("./harness_retry_session.cjs");
const { isDurableSessionRecord } = require("./durable_session_record.cjs");
const { buildWorkflowCallId } = require("./aw_context.cjs");
const { FIREWALL_AUTH_PROVIDER_HOSTS } = require("./provider_auth.cjs");
const { ARTIFACT_FILE: STRUCTURAL_DIFF_FILE, COMPONENT: STRUCTURAL_DIFF_COMPONENT, collectStructuralDiffEvents, isStructuralDiffEventType } = require("./structural_diff_session.cjs");
const { isLegacyAgyCheckpointData } = require("./session_checkpoint.cjs");

const SESSION_FILE_FORMAT_VERSION = 1;
/** @typedef {{directory?: string, crossRunFingerprints?: boolean}} StructuralDiffInput */
// The conclusion's sanitized detection result; only it carries a trusted conclusion reason.
const DETECTION_RESULT_PATH = "usage/detection/detection_result.json";
const FIREWALL_LOG_LAYOUTS = ["sandbox/firewall/logs", "sandbox/firewall/audit", "sandbox/firewall-audit-logs", "firewall-logs", "firewall-audit-logs"];
const ROUTING_PAIR_LOGS = new Set(["model-routing.jsonl", "token-usage.jsonl"]);
const ROUTING_PAIR_LOG_PATHS = FIREWALL_LOG_LAYOUTS.flatMap(layout => [...ROUTING_PAIR_LOGS].flatMap(file => [`${layout}/${file}`, `${layout}/api-proxy-logs/${file}`]));
const SAFE_OUTPUT_REPORT_PATH = "safe-output-errors.json";
const SAFE_OUTPUT_EXECUTIONS_PATH = "safe-output-executions.jsonl";
const UPSTREAM_ERROR_REQUEST_ID_PATTERN = /^[A-Za-z0-9_.:-]{1,64}$/;

/** @param {any} data @returns {string | undefined} */
function upstreamErrorOverlapKey(data) {
  if (!data || typeof data !== "object" || Array.isArray(data)) return undefined;
  const requestId = typeof data.request_id === "string" ? data.request_id : typeof data.requestId === "string" ? data.requestId : "";
  const status = Number.isInteger(data.status) ? data.status : Number.isInteger(data.httpStatus) ? data.httpStatus : undefined;
  if (!requestId || status === undefined || status < 100 || status > 599) return undefined;
  return `${requestId}\0${status}`;
}

/** @param {any} data @returns {boolean} */
function isModelEndpointMismatchData(data) {
  return (
    data !== null &&
    typeof data === "object" &&
    !Array.isArray(data) &&
    data.category === "model_endpoint_mismatch" &&
    ["startup", "runtime"].includes(data.phase) &&
    ["configured_model", "resolved_model", "wire_api", "wire_api_source", "detail", "fix"].every(key => typeof data[key] === "string") &&
    Array.isArray(data.supported_endpoints) &&
    data.supported_endpoints.every(endpoint => typeof endpoint === "string") &&
    ["model", "endpoint"].every(key => !Object.hasOwn(data, key) || typeof data[key] === "string")
  );
}

const MODEL_RESOLUTION_STATUSES = ["resolved", "exact", "failed"];
const MODEL_RESOLUTION_CAUSES = ["model_unavailable", "catalog_unavailable", "unsupported_endpoint", "no_eligible_candidate"];
const MODEL_RESOLUTION_EFFORTS = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
const MODEL_RESOLUTION_TIERS = ["standard", "premium", "unclassified", "lightweight", "none"];
const MODEL_RESOLUTION_SOURCES = ["tier_fallback", "router"];
const MODEL_RESOLUTION_OPTIONAL_KEYS = ["effort", "tier", "selection_source"];

/**
 * Validate one entry of agent/model-resolution.json, written by the shared
 * "resolve configured model" step (resolve_model_alias.cjs).
 * @param {any} data
 * @returns {boolean}
 */
function isModelResolutionData(data) {
  if (data === null || typeof data !== "object" || Array.isArray(data)) return false;
  if (!["engine", "role"].every(key => typeof data[key] === "string" && data[key] !== "")) return false;
  if (typeof data.configured_model !== "string") return false;
  if (!["resolved_model", "provider"].every(key => data[key] === null || typeof data[key] === "string")) return false;
  if (!MODEL_RESOLUTION_STATUSES.includes(data.status)) return false;
  if (data.effort !== undefined && data.effort !== null && !MODEL_RESOLUTION_EFFORTS.includes(data.effort)) return false;
  if (data.tier !== undefined && data.tier !== null && !MODEL_RESOLUTION_TIERS.includes(data.tier)) return false;
  if (data.selection_source !== undefined && data.selection_source !== null && !MODEL_RESOLUTION_SOURCES.includes(data.selection_source)) return false;
  if (data.status === "failed") {
    return MODEL_RESOLUTION_CAUSES.includes(data.cause) && data.resolved_model === null && (data.effort === undefined || data.effort === null) && (data.tier === undefined || data.tier === null);
  }
  return data.cause === null && typeof data.resolved_model === "string" && data.resolved_model !== "";
}

/** @typedef {import("./types/agent_session").SessionEvent} SessionEvent */
/** @typedef {{component: string, phase: string, path: string, events: SessionEvent[], attemptId?: string, startupAttemptId?: string, indices?: number[], timestampUnit?: import("./unified_session_order.cjs").TimestampUnit}} SessionSource */

/** @param {SessionSource[]} sources */
function observedSkillLoads(sources) {
  const loaded = new Set();
  const uncertain = new Set();
  let unknownTarget = false;
  const markUncertain = name => {
    if (name === null) unknownTarget = true;
    else uncertain.add(name);
  };
  for (const source of sources) {
    const pending = new Map();
    for (const event of source.events) {
      const { type, data } = event;
      if (type === "skill.invoked" && typeof data.name === "string") loaded.add(data.name);
      if (type !== "tool.execution_start" && type !== "tool.execution_complete") continue;
      const key = JSON.stringify([sessionScopeKey(event), data.toolCallId]);
      if (type === "tool.execution_start") {
        if (pending.has(key)) {
          markUncertain(pending.get(key));
          pending.delete(key);
        }
        if (data.mcpServerName || data.mcpToolName || typeof data.toolName !== "string" || data.toolName.toLowerCase() !== "skill") continue;
        const input = data.input ?? data.arguments;
        const name = input && typeof input === "object" && "skill" in input && typeof input.skill === "string" && input.skill ? input.skill : null;
        if (data.toolCallId) pending.set(key, name);
        else markUncertain(name);
      } else if (pending.has(key)) {
        const success = sessionToolSuccess(data);
        const name = pending.get(key);
        if (success === undefined || data.mcpServerName || data.mcpToolName || (success && name === null)) markUncertain(name);
        else if (success) loaded.add(name);
        pending.delete(key);
      }
    }
    for (const name of pending.values()) markUncertain(name);
  }
  return { loaded, uncertain, unknownTarget };
}

/** @param {SessionEvent[]} events */
function hasCompleteSkillTrace(events) {
  let active = false;
  let closed = false;
  for (const event of events) {
    if (isNestedSessionEvent(event)) continue;
    if (event.type === "session.start") {
      if (active) return false;
      active = true;
    } else if (event.type === "session.shutdown") {
      if (!active) return false;
      active = false;
      closed = true;
    }
  }
  return closed && !active;
}

/** @param {unknown} value @returns {boolean} */
const isNativePath = value => typeof value === "string" && /^sandbox\/agent\/logs\/copilot-session-state\/[A-Za-z0-9_-]+\/events\.jsonl$/.test(value);

/** @param {SessionEvent} event */
function hasPersistedNativeAccounting(event) {
  const p = event.provenance;
  if (!p || typeof p !== "object" || !("component" in p) || p.component !== "agent" || !("phase" in p) || p.phase !== "agent" || !("path" in p) || typeof p.path !== "string") return false;
  return isNativePath(p.path) || isNativePath(`sandbox/agent/logs/${p.path}`);
}

/** @param {SessionEvent} event */
function withoutAccountingSnapshot(event) {
  const { accountingSnapshot, ...data } = event.data;
  return { ...event, data };
}

/**
 * Source-local positions disambiguate repeated native IDs and expanded records.
 * Equal timestamps and untimed observations retain deterministic source order.
 * @param {SessionSource[]} sources
 * @param {string} [engine]
 * @returns {import("./types/unified_session").UnifiedSession}
 */
function mergeSessionSources(sources, engine) {
  return orderSessionSources(
    sources.map(source => ({
      ...source,
      events: redactArtifactToolCalls(source.events).map((event, index) => {
        const timestampMs = sessionTimestamp(event, source.timestampUnit);
        const agentShutdown = event.type === "session.shutdown" && source.component === "agent";
        const nativeFile = agentShutdown && isNativePath(source.path.split(path.sep).join("/"));
        const copilotSource = agentShutdown && (engine === "copilot" || nativeFile);
        const fallbackShutdown = copilotSource && !nativeFile && !(source.path === "agent-session.jsonl" && hasPersistedNativeAccounting(event));
        const legacyAgyCheckpoint = event.type === "session.checkpoint" && source.component === "agent" && engine === "agy" && isLegacyAgyCheckpointData(event);
        /** @type {SessionEvent} */
        const sourceEvent = legacyAgyCheckpoint ? { ...event, type: "agy.checkpoint" } : event;
        const normalized = normalizeUnifiedSessionEvent(fallbackShutdown ? withoutAccountingSnapshot(sourceEvent) : sourceEvent, source.phase, copilotSource);
        if (event.type === "eval.result" && (source.component !== "eval" || source.phase !== "evals")) {
          delete normalized.data.observations;
          delete normalized.data.limitAnswer;
          delete normalized.data.recordedLimit;
        }
        if (event.type === "firewall.token_usage" && isProtectedAgentLog(source, PROTECTED_TOKEN_USAGE_PATHS)) {
          Object.assign(normalized.data, baselineQuote(event.data));
        }
        if (source.component === "mcp") delete normalized.data.integrityBelowMinimum;
        if (source.component === "mcp" && source.phase === "agent" && source.path === "mcp-logs/rpc-messages.jsonl" && isIntegrityBelowMinimumDenial(event.data)) {
          normalized.data.integrityBelowMinimum = true;
          normalized.data.error = { code: -32006 };
          delete normalized.data.httpStatus;
          delete normalized.data.retryHint;
        }
        const native = event.provenance;
        const sourceIndex =
          source.component === "agent" &&
          isNativePath(source.path) &&
          native &&
          typeof native === "object" &&
          "path" in native &&
          native.path === source.path &&
          (!("phase" in native) || native.phase === source.phase) &&
          "index" in native &&
          typeof native.index === "number" &&
          Number.isSafeInteger(native.index) &&
          native.index >= 0
            ? native.index
            : (source.indices?.[index] ?? index);
        if (event.type === "detection.result" && source.path !== DETECTION_RESULT_PATH) {
          delete normalized.data.reason;
        }
        return {
          ...normalized,
          provenance: {
            component: source.component,
            phase: source.phase,
            path: source.path,
            index: sourceIndex,
            ...(source.attemptId ? { attemptId: source.attemptId } : {}),
            ...(source.startupAttemptId ? { startupAttemptId: source.startupAttemptId } : {}),
            ...(timestampMs !== undefined ? { timestampMs } : {}),
            ...(Object.hasOwn(event, "provenance") ? { native: structuredClone(event.provenance) } : {}),
          },
        };
      }),
    }))
  );
}

/** @param {"mcp" | "firewall"} component @param {any} record @param {string} [relativePath] @returns {SessionEvent} */
function normalizeRuntimeEvent(component, record, relativePath = "") {
  /** @type {`${string}.${string}`} */
  let type = `${component}.event`;
  const kind =
    component === "firewall"
      ? getApiProxyEventName(record).toLowerCase()
      : relativePath === "mcp-logs/rpc-messages.jsonl" && isIntegrityBelowMinimumDenial(record)
        ? "RESPONSE"
        : (record.event ?? record.type ?? record.event_name ?? record.eventName);
  if (component === "mcp") {
    /** @type {Record<string, `${string}.${string}`>} */
    const kinds = {
      REQUEST: "mcp.rpc.request",
      rpc_request: "mcp.rpc.request",
      RESPONSE: "mcp.rpc.response",
      rpc_response: "mcp.rpc.response",
      DIFC_FILTERED: "mcp.difc.filtered",
      difc_filtered: "mcp.difc.filtered",
      GUARD_POLICY_BLOCKED: "mcp.guard.blocked",
      tool_call: "mcp.tool_call",
      rpc_call: "mcp.tool_call",
      "mcp.configuration": "mcp.configuration",
    };
    if (Object.hasOwn(kinds, kind)) type = kinds[kind];
  } else if (component === "firewall") {
    const normalizedPath = relativePath.split(path.sep).join("/");
    if (kind === "http_access" || record.decision !== undefined) type = "firewall.http_access";
    else if (kind === "token_usage") type = "firewall.token_usage";
    else if (kind === "model_routing") type = "firewall.model_routing";
    else if (kind === "adaptive_selection" && PROTECTED_RECEIPT_PATHS.includes(normalizedPath)) type = "firewall.adaptive_routing";
    else if (kind === "upstream_error_response") type = "firewall.upstream_error";
    else if (kind === "steering" || kind.endsWith("_steering")) type = "firewall.steering";
  }
  return {
    type,
    data: structuredClone(type === "mcp.configuration" ? record.data : type === "firewall.steering" ? { ...record, event: kind } : record),
    ...(record.timestamp !== undefined ? { timestamp: record.timestamp } : {}),
    ...(record.ts !== undefined ? { ts: record.ts } : {}),
    ...(record.time !== undefined ? { time: record.time } : {}),
    ...(record.created_at !== undefined ? { created_at: record.created_at } : {}),
  };
}

/**
 * @param {string} content
 * @param {string} engine
 * @param {{render?: boolean, exitCode?: number}} [options]
 * @returns {SessionEvent[]}
 */
function parseEngineSession(content, engine, options = {}) {
  const parsed = engine === "langgraph" ? require("./langgraph_session.cjs").parseLangGraphLog(content) : parseEngineLog(content, engine, options);
  const events = parsed.logEntries ?? [];
  const observations = events.filter(isAgentExecutionEvent).map(event => event.data);
  if (observations.length) return events;
  const execution = collectAgentExecution({ content, events, observations, ...(engine === "aider" ? { rawSourceEngine: "aider" } : {}) });
  return [...events.filter(event => event.type !== "agent.execution"), ...(execution ? [execution] : [])];
}

/** @param {SessionSource} source @param {readonly string[]} paths */
function isProtectedAgentLog(source, paths) {
  return source.component === "firewall" && source.phase === "agent" && isProtectedFirewallPath(source.path, paths);
}

/** @param {SessionSource[]} sources @param {readonly string[]} paths @param {string} type */
function protectedProxyRecords(sources, paths, type) {
  return sources.filter(source => isProtectedAgentLog(source, paths)).flatMap(source => source.events.filter(event => event.type === type).map(event => event.data));
}

/** @param {SessionSource[]} sources @param {SessionEvent[]} warnings */
function protectedSubAgentSelections(sources, warnings) {
  if (warnings.some(event => warningAffectsFirewallPaths(event.data?.path, PROTECTED_MODEL_ROUTING_LOG_PATHS))) return [];
  return protectedProxyRecords(sources, PROTECTED_MODEL_ROUTING_LOG_PATHS, "firewall.model_routing").filter(record => record.stage === "subagent_selection");
}

/**
 * The routing verdict for a run AWF routed and whose agent made requests
 * (T-UAS-094). A run that was not routed, or whose agent never made a request,
 * has none.
 * @param {SessionSource[]} sources
 * @param {{subAgentModels: unknown, warnings: SessionEvent[], output: unknown, fallbackRefused: boolean, truncated: boolean, safeOutputEvidence: (name: string) => unknown[], agentHostRuntimeOutcome?: import("./types/unified_session").FirewallAgentRuntimeOutcomeData}} options
 * @returns {import("./types/unified_session").RoutingObservationData | undefined}
 */
function observeRoutedRun(sources, { subAgentModels, warnings, output, fallbackRefused, truncated, safeOutputEvidence, agentHostRuntimeOutcome }) {
  /** @param {string} component @param {string | undefined} phase @param {string} type */
  const eventsOf = (component, phase, type) => sources.filter(source => source.component === component && (phase === undefined || source.phase === phase)).flatMap(source => source.events.filter(event => event.type === type));
  /** @param {string} type */
  const proxyRecords = type => eventsOf("firewall", "agent", type).map(event => event.data);
  const effectiveSubAgentModels = resolveDeclaredSubAgentModels(subAgentModels, protectedSubAgentSelections(sources, warnings));
  const run = routedRun({ tokenUsage: proxyRecords("firewall.token_usage"), routing: proxyRecords("firewall.model_routing"), upstreamErrors: proxyRecords("firewall.upstream_error"), subAgentModels: effectiveSubAgentModels });
  if (!run.routed || !run.started) return undefined;
  /** @type {any} */
  const harness = eventsOf("harness", "agent", "harness.retry")[0]?.data;
  /** @type {any} */
  const execution = eventsOf("execution", "agent", "agent.execution")[0]?.data;
  const attempt = harness?.attemptResults?.at(-1);
  const startup = harness?.startupAttemptResults?.at(-1);
  const hostRuntimeOutcome = warnings.some(event => warningAffectsFirewallPaths(event.data?.path, PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS)) ? undefined : agentHostRuntimeOutcome?.outcome;
  const trustedHostTermination = hostRuntimeOutcome === "timed_out" || hostRuntimeOutcome === "cancelled";
  const jobResults = eventsOf("workflow", "conclusion", "workflow.job_result");
  const agentResult = jobResults.find(event => event.data?.jobId === "agent")?.data?.result;
  const safeOutputsResult = jobResults.find(event => event.data?.jobId === "safe_outputs")?.data?.result;
  const detectionJob = jobResults.find(event => event.data?.jobId === "detection")?.data?.result;
  const pairLogPaths = sources
    .filter(source => source.component === "firewall" && source.phase === "agent")
    .filter(source => ROUTING_PAIR_LOGS.has(path.basename(source.path)) || source.events.some(event => event.type === "firewall.model_routing" || event.type === "firewall.token_usage"))
    .map(source => source.path.replace(/\\/g, "/"));
  const pairEvidenceIncomplete = warnings.some(event => warningAffectsFirewallPaths(event.data?.path, [...ROUTING_PAIR_LOG_PATHS, ...pairLogPaths]));
  return routingOutcome({
    pair: run.pair === "match" && pairEvidenceIncomplete ? "unknown" : run.pair,
    agentResult: typeof agentResult === "string" ? agentResult : undefined,
    safeOutputsResult: typeof safeOutputsResult === "string" ? safeOutputsResult : undefined,
    safeOutputsContractRejected: safeOutputsResult === "failure" && safeOutputsContractRejected(safeOutputEvidence(SAFE_OUTPUT_REPORT_PATH), safeOutputEvidence(SAFE_OUTPUT_EXECUTIONS_PATH)),
    harness: attempt ? { outcome: attempt.outcome, failureClasses: Array.isArray(attempt.failureClasses) ? attempt.failureClasses : [] } : undefined,
    startupFailed: !attempt && startup?.outcome === "failure" && (startup.failureClasses?.includes("startup_error") || !trustedHostTermination),
    hostRuntimeOutcome,
    execution: { categories: Array.isArray(execution?.categories) ? execution.categories : [], errorCodes: Array.isArray(execution?.errorCodes) ? execution.errorCodes : [] },
    proxyStatuses: run.statuses,
    refused: fallbackRefused || eventsOf("agent", "agent", "assistant.refusal").some(event => !isNestedSessionEvent(event)),
    truncated,
    output: summarizeAgentOutput(output),
    // As in the published session, only the conclusion's own detection result carries a reason. The
    // detection job's result counts too, for a detector that failed before any result was written.
    detection: detectionVerdict([
      ...sources
        .filter(source => source.component === "detection")
        .flatMap(source => source.events.filter(event => event.type === "detection.result").map(event => (source.path === DETECTION_RESULT_PATH ? event.data : { ...event.data, reason: undefined }))),
      ...(typeof detectionJob === "string" ? [{ job_result: detectionJob }] : []),
    ]),
  });
}

/**
 * @param {{
 *   sources: SessionSource[],
 *   warnings: SessionEvent[],
 *   routingEstimates: SessionEvent[],
 *   routingObservations: SessionEvent[],
 *   routingObservation: boolean,
 *   masks: Set<string>,
 *   engine?: string,
 *   canonicalCopilot?: boolean
 * }} options
 * @returns {{events: import("./types/unified_session").UnifiedSession, maskedValues: string[]}}
 */
function finalizeUnifiedSession({ sources, warnings, routingEstimates, routingObservations, routingObservation, masks, engine, canonicalCopilot }) {
  const persistedWarnings = sources.flatMap(source => source.events.filter(event => event.type === "session.collection_warning"));
  const coverageWarnings = [...warnings];
  for (const event of persistedWarnings) {
    const data = event.data;
    const matching = warnings.filter(warning => warning.data.path === data.path && warning.data.code === data.code);
    if (!matching.some(warning => data.line === undefined || warning.data.line === data.line)) coverageWarnings.push(event);
  }
  /** @type {SessionEvent} */
  const summary = {
    type: "session.collection",
    data: {
      sources: sources.map(({ events, indices: _indices, ...source }) => ({ ...source, events: events.length })),
      warnings: coverageWarnings.length,
      untimedEvents: sources.reduce((total, source) => total + source.events.filter(event => sessionTimestamp(event, source.timestampUnit) === undefined).length, 0),
      absentComponents: ["agent", "mcp", "firewall", "safe_output", "experiment", "grader", "eval", "workflow"].filter(component => !sources.some(source => source.component === component)),
    },
  };
  /** @type {import("./types/agent_session").SessionFileFormatEvent} */
  const format = { type: "session.format", data: { version: SESSION_FILE_FORMAT_VERSION } };
  const allSources = [...sources, { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", events: [format, ...warnings, ...routingEstimates, ...routingObservations, summary] }];
  const events = correlateHarnessAttempts(mergeSessionSources(allSources, engine ?? (canonicalCopilot ? "copilot" : undefined)));
  const execution = events.find(event => event.type === "execution.result" && event.provenance.component === "execution" && event.provenance.phase === "evals");
  const streak = routingFailureStreak(execution?.data.failureStreak);
  if (execution && streak) {
    if (routingObservation && routingObservations[0]?.data.outcome !== "failure") delete execution.data.failureStreak;
    else if (streak.excused > 0 && hasConfirmedThreat(events) && routingJudgeAnswers(events).get("routing_environment")?.answer === "YES") {
      execution.data.failureStreak = { ...streak, excused: streak.excused - 1 };
    }
  }
  const formatIndex = events.findIndex(event => event.type === "session.format" && event.provenance.component === "collector" && event.provenance.index === 0);
  if (formatIndex === -1) throw new Error(`${ERR_VALIDATION}: Unified session collector format header is missing`);
  // File metadata leads the stream without inventing a timestamp for it.
  const [header] = events.splice(formatIndex, 1);
  return { events: [header, ...events], maskedValues: [...masks] };
}

/**
 * Collect only known runtime directories; never follow artifact symlinks.
 * Replicated firewall files use logs > audit > legacy precedence, including empty files.
 * @param {{rootDir?: string, engine?: string, render?: boolean, protectedSessionCapture?: boolean, warn?: (message: string) => void, dailyAIC?: NodeJS.ProcessEnv, executionIdentity?: {runId?: string, runAttempt: number}, admission?: NodeJS.ProcessEnv, jobResults?: string, safeJobNames?: string, safeJobResults?: string, memorySaveResults?: string, jobDurations?: Record<string, number>, routingObservation?: boolean, structuralDiffs?: StructuralDiffInput, resolvedSystemPromptMode?: string, expectedAgentRuntimeInvocationId?: string}} [options]
 * @returns {{events: import("./types/unified_session").UnifiedSession, maskedValues: string[]}}
 */
function collectUnifiedSession({
  rootDir = "/tmp/gh-aw",
  engine,
  render = true,
  protectedSessionCapture = false,
  warn = message => console.warn(message),
  dailyAIC = process.env,
  executionIdentity,
  admission = process.env,
  jobResults = process.env.GH_AW_JOB_RESULTS,
  safeJobNames = process.env.GH_AW_SAFE_JOB_NAMES,
  safeJobResults = process.env.GH_AW_SAFE_JOB_RESULTS,
  memorySaveResults = process.env.GH_AW_MEMORY_SAVE_RESULTS,
  jobDurations = {},
  routingObservation = false,
  structuralDiffs,
  resolvedSystemPromptMode,
  expectedAgentRuntimeInvocationId,
} = {}) {
  const liveIdentity = executionIdentity?.runId && Number.isSafeInteger(executionIdentity.runAttempt) && executionIdentity.runAttempt > 0 ? executionIdentity : undefined;
  let currentRunId = liveIdentity?.runId ?? dailyAIC.GITHUB_RUN_ID;
  let currentRunAttempt = liveIdentity ? String(liveIdentity.runAttempt) : dailyAIC.GITHUB_RUN_ATTEMPT;
  /** @type {SessionSource[]} */
  const sources = [];
  const brokerSources = new Set();
  const masks = new Set();
  const incompleteSources = new Set();
  /** @type {SessionEvent[]} */
  const warnings = [];
  const report = (file, code, line) => {
    const relative = path.relative(rootDir, file);
    warn(`Unified session: ${code} in ${relative}${line === undefined ? "" : `:${line}`}`);
    warnings.push({ type: "session.collection_warning", data: { path: relative, code, ...(line !== undefined ? { line } : {}) } });
  };
  const isEvidenceError = error => error instanceof Error && "code" in error && (error.code === ERR_VALIDATION || error.code === ERR_PARSE);
  /** @param {string} content @param {string} sourceEngine @param {string} file @param {number} [fallbackExitCode] */
  const parseFallback = (content, sourceEngine, file, fallbackExitCode) => {
    try {
      return parseEngineSession(content, sourceEngine, { render, exitCode: fallbackExitCode });
    } catch (error) {
      if (sourceEngine !== "langgraph" || !isEvidenceError(error)) throw error;
      incompleteSources.add(file);
      report(file, "invalid_langgraph_trajectory", undefined);
      return [];
    }
  };
  const exists = file => {
    if (!fs.existsSync(file)) return false;
    let current = rootDir;
    for (const part of path.relative(rootDir, file).split(path.sep)) {
      current = path.join(current, part);
      if (fs.lstatSync(current).isSymbolicLink()) {
        report(current, "symlink_not_read", undefined);
        return false;
      }
    }
    return fs.lstatSync(file).isFile();
  };
  const read = file => {
    try {
      const content = fs.readFileSync(file, "utf8");
      for (const mask of collectAddMaskedValues(content)) masks.add(mask);
      return content;
    } catch (error) {
      throw new Error(`${ERR_SYSTEM}: Failed to read unified session source ${path.relative(rootDir, file)}: ${getErrorMessage(error)}`, { cause: error });
    }
  };
  const recordCache = new Map();
  const malformedJsonSources = new Set();
  /** @type {Map<string, number[]>} */
  const recordLines = new Map();
  const records = file => {
    if (recordCache.has(file)) return recordCache.get(file);
    const content = read(file);
    if (file.endsWith(".json")) {
      try {
        const value = JSON.parse(content);
        const values = Array.isArray(value) ? value : [value];
        recordCache.set(file, values);
        return values;
      } catch {
        report(file, "malformed_json", undefined);
        malformedJsonSources.add(file);
        recordCache.set(file, []);
        return [];
      }
    }
    const values = [];
    const lines = [];
    for (const event of iterateJsonlEvents(content)) {
      if (event.type === "json") {
        values.push(event.value);
        lines.push(event.lineNumber);
      } else if (event.reason !== "blank") {
        incompleteSources.add(file);
        report(file, "malformed_jsonl", event.lineNumber);
      }
    }
    recordCache.set(file, values);
    recordLines.set(file, lines);
    return values;
  };
  /**
   * @param {string} file
   * @param {string} component
   * @param {string} phase
   * @param {`${string}.${string}` | undefined} type
   * @param {import("./unified_session_order.cjs").TimestampUnit} [timestampUnit]
   * @param {ReadonlySet<string>} [skipTypes]
   */
  const add = (file, component, phase, type, timestampUnit = "milliseconds", skipTypes) => {
    if (!exists(file)) return 0;
    const events = [];
    const indices = [];
    // These result types imply run-scoped files; do not reuse them for unscoped sources.
    const isRunResult = type === "grader.result" || type === "eval.result";
    const input = component === "agent" ? normalizeEngineSessionEvents(records(file), engine ?? "custom") : records(file);
    const normalized = component === "agent" ? normalizeEngineLogEntries(input, engine ?? "custom") : [];
    const hasLegacyContent = normalized.some(event => ["assistant.message", "assistant.reasoning", "assistant.refusal", "user.message", "tool.execution_start", "tool.execution_complete"].includes(event.type));
    for (const [index, record] of input.entries()) {
      if (!record || typeof record !== "object" || Array.isArray(record)) {
        incompleteSources.add(file);
        report(file, "non_object_record", undefined);
        continue;
      }
      let data = record;
      if (type === "execution.result" && phase === "evals" && record.failureStreak) {
        if (!currentRunId || !currentRunAttempt || String(record.run_id) !== currentRunId || String(record.run_attempt) !== currentRunAttempt) data = { ...record, failureStreak: undefined };
      }
      if (isRunResult) {
        const line = recordLines.get(file)?.[index];
        const runId = type === "grader.result" ? record.run?.id : evalResultRunId(record);
        if (!currentRunId || runId === undefined || runId === null || String(runId) === "") {
          report(file, "unattributed_run_result", line);
          continue;
        }
        if (String(runId) !== String(currentRunId)) continue;
        const attempt = type === "grader.result" ? record.run?.attempt : (record.runAttempt ?? record.run_attempt);
        if (currentRunAttempt && attempt !== undefined && String(attempt) !== String(currentRunAttempt)) continue;
        // Legacy eval answers are run-scoped, but new observations require a matching attempt.
        if (type === "eval.result" && (!currentRunAttempt || attempt === undefined)) data = { ...record, observations: undefined, limitAnswer: undefined, recordedLimit: undefined };
        indices.push(line === undefined ? index : line - 1);
      }
      if (component === "otel") {
        events.push(
          ...normalizeOtelEvents(record, code => {
            incompleteSources.add(file);
            report(file, code, undefined);
          })
        );
      } else if (component === "agent") {
        if (isSessionEvent(record)) events.push(record);
        else if (!hasLegacyContent || normalizeEngineLogEntries([record], engine ?? "custom").length === 0) {
          incompleteSources.add(file);
          report(file, "non_canonical_agent_event", undefined);
        }
      } else if (type === "plugin.installation" && (["plugin", "repository", "ref", "path"].some(key => typeof record[key] !== "string") || record.status !== "installed")) {
        const line = recordLines.get(file)?.[index];
        incompleteSources.add(file);
        report(file, "invalid_plugin_installation", line);
      } else if (type) {
        events.push({ type, data, ...Object.fromEntries(["timestamp", "ts", "time", "created_at"].filter(key => record[key] !== undefined).map(key => [key, record[key]])) });
      } else if (component === "mcp" || component === "firewall") {
        const event = normalizeRuntimeEvent(component, record, path.relative(rootDir, file));
        if (!skipTypes?.has(event.type)) events.push(event);
      } else throw new Error(`${ERR_VALIDATION}: Missing event mapping for ${component}`);
    }
    if (component === "agent" && hasLegacyContent) {
      const canonicalKeys = new Set(events.map(event => JSON.stringify([event.type, event.id, event.timestamp, event.data.content, event.data.toolCallId, event.data.input, event.data.output])));
      const canonicalRecords = new Set(input.filter(isSessionEvent).map(record => JSON.stringify(record)));
      events.length = 0;
      for (const event of normalized) {
        const key = JSON.stringify([event.type, event.id, event.timestamp, event.data.content, event.data.toolCallId, event.data.input, event.data.output]);
        if (canonicalRecords.has(JSON.stringify(event)) || !canonicalKeys.has(key)) events.push(event);
      }
    }
    sources.push({ component, phase, path: path.relative(rootDir, file), events, ...(isRunResult ? { indices } : {}), timestampUnit });
    return events.filter(event => event.type !== "agent.execution").length;
  };
  const walk = (directory, depth = 0, includeFile = name => name.endsWith(".jsonl")) => {
    if (!fs.existsSync(directory)) return [];
    let current = rootDir;
    for (const part of path.relative(rootDir, directory).split(path.sep)) {
      current = path.join(current, part);
      if (fs.lstatSync(current).isSymbolicLink()) {
        report(current, "symlink_not_read", undefined);
        return [];
      }
    }
    if (depth > 8) {
      report(directory, "directory_depth_limit", undefined);
      return [];
    }
    const files = [];
    let entries;
    try {
      entries = fs.readdirSync(directory, { withFileTypes: true });
    } catch (error) {
      throw new Error(`${ERR_SYSTEM}: Failed to enumerate unified session sources ${path.relative(rootDir, directory)}: ${getErrorMessage(error)}`, { cause: error });
    }
    for (const entry of entries.sort((a, b) => (a.name === b.name ? 0 : a.name < b.name ? -1 : 1))) {
      const file = path.join(directory, entry.name);
      if (entry.isSymbolicLink()) report(file, "symlink_not_read", undefined);
      else if (entry.isDirectory()) files.push(...walk(file, depth + 1, includeFile));
      else if (entry.isFile() && includeFile(entry.name)) files.push(file);
    }
    return files;
  };
  const choose = candidates => candidates.map(file => path.join(rootDir, file)).find(exists);
  const metadata = choose(["runtime/aw_info.json", "aw_info.json", "activation/aw_info.json", "usage/aw_info.json"]);
  if (metadata) {
    const phase = metadata === path.join(rootDir, "runtime/aw_info.json") ? "agent" : metadata === path.join(rootDir, "usage/aw_info.json") ? "conclusion" : "activation";
    add(metadata, "workflow", phase, "workflow.info");
    const event = sources.at(-1)?.events[0];
    const info = event?.data;
    if (info && resolvedSystemPromptMode !== undefined) {
      delete info.systemPromptMode;
      delete info.system_prompt_mode;
      if (resolvedSystemPromptMode === "eager" || resolvedSystemPromptMode === "lazy") info.system_prompt_mode = resolvedSystemPromptMode;
    }
    const observedEngine = info?.engine_id;
    if (engine === undefined && typeof observedEngine === "string") engine = observedEngine;
    if (liveIdentity && event) {
      // Successful activation artifacts can be reused by a later run attempt.
      // Reconcile only at the explicit live boundary, without editing the snapshot.
      const workflowId = info?.workflowId ?? info?.workflow_id;
      const workflowCallId = buildWorkflowCallId(liveIdentity.runId, liveIdentity.runAttempt, typeof workflowId === "string" ? workflowId : undefined);
      event.data = {
        ...info,
        run_id: liveIdentity.runId,
        run_attempt: liveIdentity.runAttempt,
        runId: liveIdentity.runId,
        runAttempt: liveIdentity.runAttempt,
        workflow_call_id: workflowCallId,
        workflowCallId,
      };
    } else if (info?.run_id !== undefined && info.run_id !== null && String(info.run_id) !== "") {
      currentRunId = String(info.run_id);
      currentRunAttempt = info.run_attempt !== undefined && info.run_attempt !== null ? String(info.run_attempt) : undefined;
    }
  }
  const containerEvidence = choose(["mcp-logs/runtime-container.json"]);
  if (containerEvidence) {
    for (const record of records(containerEvidence)) {
      if (!currentRunId || !currentRunAttempt || record?.runId !== String(currentRunId) || record?.runAttempt !== String(currentRunAttempt)) continue;
      const { data } = normalizeUnifiedSessionEvent({ type: "runtime.container", data: record }, "agent");
      if (data.component === "mcp-gateway" && data.imageId) sources.push({ component: "runtime", phase: "agent", path: path.relative(rootDir, containerEvidence), events: [{ type: "runtime.container", data }] });
    }
  }
  const mcpInventory = choose(["mcp-logs/runtime-inventory.json", "agent/mcp-logs/runtime-inventory.json"]);
  if (mcpInventory) {
    const record = records(mcpInventory)[0];
    const data = record?.type === "mcp.inventory" ? normalizeMCPInventory(record.data) : undefined;
    if (data && currentRunId && currentRunAttempt && data.runId === String(currentRunId) && data.runAttempt === String(currentRunAttempt)) {
      sources.push({ component: "mcp", phase: "agent", path: path.relative(rootDir, mcpInventory), events: [{ type: "mcp.inventory", data: { ...data } }] });
    } else {
      report(mcpInventory, "invalid_mcp_inventory", undefined);
    }
  }
  const durableFile = choose(["agent/durable-session.jsonl", "usage/agent/durable-session.jsonl"]);
  if (durableFile) {
    const events = [];
    for (const record of records(durableFile)) {
      const timestampMs = typeof record?.timestamp === "string" && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,3})?(?:Z|[+-]\d{2}:\d{2})$/.test(record.timestamp) ? sessionTimestamp({ timestamp: record.timestamp }) : undefined;
      if (!isDurableSessionRecord(record) || (record.timestamp !== undefined && timestampMs === undefined)) {
        report(durableFile, "invalid_durable_session", undefined);
        continue;
      }
      if (currentRunId && record.data.runId !== String(currentRunId)) continue;
      if (currentRunAttempt && record.data.runAttempt !== String(currentRunAttempt)) continue;
      const { data } = normalizeUnifiedSessionEvent({ type: record.type, data: record.data }, "agent");
      events.push({ type: record.type, data, ...(timestampMs !== undefined ? { timestamp: new Date(timestampMs).toISOString() } : {}) });
    }
    sources.push({ component: "durable", phase: "agent", path: path.relative(rootDir, durableFile), events });
  }
  for (const phase of ["agent", "safe-output"]) {
    const file = path.join(rootDir, "azure-broker", phase, "azure_token_broker.jsonl");
    if (!exists(file)) continue;
    /** @type {SessionEvent[]} */
    const events = [];
    const indices = [];
    for (const [index, record] of records(file).entries()) {
      const line = recordLines.get(file)?.[index];
      const name = azureBrokerEvent(record?.event);
      const timestamp = record?.timestamp;
      const timestampMs = typeof timestamp === "string" && timestamp.length === 24 && /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/.test(timestamp) ? sessionTimestamp({ timestamp }) : undefined;
      if (
        !record ||
        typeof record !== "object" ||
        Array.isArray(record) ||
        Object.keys(record).length !== 2 ||
        !Object.hasOwn(record, "event") ||
        !Object.hasOwn(record, "timestamp") ||
        !name ||
        timestampMs === undefined ||
        new Date(timestampMs).toISOString() !== timestamp
      ) {
        incompleteSources.add(file);
        report(file, "invalid_azure_token_broker", line);
        continue;
      }
      events.push({ type: "connector.azure_token_broker", timestamp: new Date(timestampMs).toISOString(), data: { event: name } });
      indices.push(line === undefined ? index : line - 1);
    }
    const source = { component: "connector", phase, path: path.relative(rootDir, file), events, indices };
    sources.push(source);
    brokerSources.add(source);
  }
  const selectedPrSha = dailyAIC.GH_AW_PR_HEAD_BASE_SHA;
  const selectedPrNumberText = dailyAIC.GH_AW_PR_HEAD_BASE_PR_NUMBER;
  if (typeof selectedPrSha === "string" && /^[0-9a-f]{40}$/i.test(selectedPrSha) && typeof selectedPrNumberText === "string" && /^[1-9]\d*$/.test(selectedPrNumberText)) {
    const selectedPrNumber = Number(selectedPrNumberText);
    if (Number.isSafeInteger(selectedPrNumber)) {
      sources.push({
        component: "workflow",
        phase: "agent",
        path: "runtime/pr-checkout",
        events: [{ type: "workflow.pr_checkout_revision", data: { prNumber: selectedPrNumber, selectedSha: selectedPrSha.toLowerCase() } }],
      });
    }
  }
  const skillInventory = choose(["skill_inventory.json", "activation/skill_inventory.json"]);
  const ambiguousSkills = new Set();
  /** @type {{skill: string, enabled: boolean, names: string[]}[]} */
  const declarations = [];
  if (skillInventory) {
    const inventory = records(skillInventory)[0];
    if (inventory && Array.isArray(inventory.skills) && Array.isArray(inventory.conflicts)) {
      const skills = inventory.skills
        .filter(skill => skill && typeof skill.name === "string" && typeof skill.source === "string" && typeof skill.scope === "string" && typeof skill.digest === "string")
        .map(skill => ({
          name: skill.name,
          source: skill.source,
          scope: skill.scope,
          digest: skill.digest,
          ...(typeof skill.purpose === "string" ? { purpose: skill.purpose } : {}),
        }));
      const conflicts = inventory.conflicts.filter(
        conflict => conflict && typeof conflict.name === "string" && ["name_collision", "scope_collision"].includes(conflict.kind) && Array.isArray(conflict.sources) && conflict.sources.every(source => typeof source === "string")
      );
      if (Array.isArray(inventory.declarations)) {
        // A name-only invocation cannot identify which copy supplied the skill.
        const identities = new Map();
        const stagedNames = new Set();
        for (const skill of skills) {
          const identity = JSON.stringify([skill.scope, skill.digest]);
          if (identities.has(skill.name) && identities.get(skill.name) !== identity) ambiguousSkills.add(skill.name);
          identities.set(skill.name, identity);
          if (skill.scope === "engine") stagedNames.add(skill.name);
        }
        for (const item of inventory.declarations) {
          if (!item || typeof item.skill !== "string" || typeof item.enabled !== "boolean" || !Array.isArray(item.names) || !item.names.every(name => typeof name === "string")) {
            report(skillInventory, "invalid_skill_declaration", undefined);
            continue;
          }
          const names = item.enabled ? item.names.filter(name => stagedNames.has(name)) : [];
          declarations.push({ skill: item.skill, enabled: item.enabled, names });
        }
      }
      sources.push({
        component: "skill",
        phase: "activation",
        path: path.relative(rootDir, skillInventory),
        events: [{ type: "skill.inventory", data: { skills } }, ...conflicts.map(conflict => ({ type: "skill.conflict", data: { name: conflict.name, kind: conflict.kind, sources: conflict.sources } }))],
      });
    } else report(skillInventory, "invalid_skill_inventory", undefined);
  }
  /** @type {Array<[string, `${string}.${string}`]>} */
  const prompts = [
    ["system.txt", "prompt.system"],
    ["user.txt", "prompt.user"],
  ];
  for (const [fileName, type] of prompts) {
    const file = path.join(rootDir, "aw-prompts", fileName);
    if (exists(file)) sources.push({ component: "prompt", phase: "activation", path: path.relative(rootDir, file), events: [{ type, data: { content: read(file) } }] });
  }
  const stdio = path.join(rootDir, "agent-stdio.log");
  // Masks can be registered in stdio even when native session events are preferred.
  const stdioContent = !protectedSessionCapture && exists(stdio) ? read(stdio) : "";
  const canonical = path.join(rootDir, "agent-session.jsonl");
  const exitFile = path.join(rootDir, "agent_execution_exit_code.txt");
  /** @param {{ignoreFailures?: boolean}} [options] */
  const readAgentExitCode = ({ ignoreFailures = engine === "pi" } = {}) => {
    try {
      return exists(exitFile) ? parseAgentExitCode(read(exitFile)) : undefined;
    } catch (error) {
      if (!ignoreFailures) throw error;
      return undefined;
    }
  };
  const native = protectedSessionCapture ? [] : walk(path.join(rootDir, "sandbox/agent/logs/copilot-session-state")).filter(file => path.basename(file) === "events.jsonl");
  let agentEvents = add(canonical, "agent", "agent", undefined);
  const canonicalSource = sources.find(source => source.component === "agent" && source.path === "agent-session.jsonl");
  if (protectedSessionCapture && (!canonicalSource?.events.length || incompleteSources.has(canonical))) {
    throw new Error(`${ERR_VALIDATION}: Protected session collection requires a complete verified canonical session`);
  }
  const sessionId = event => (["session.start", "session.init"].includes(event?.type) && typeof event.data?.sessionId === "string" && event.data.sessionId ? event.data.sessionId : undefined);
  /** @param {SessionEvent} event @returns {Record<string, unknown>} */
  const nativeProvenance = event => (event.provenance && typeof event.provenance === "object" && !Array.isArray(event.provenance) ? Object.fromEntries(Object.entries(event.provenance)) : {});
  const canonicalCopilot = !protectedSessionCapture && (engine === "copilot" || canonicalSource?.events.some(event => event.data.sourceEngine === "copilot" || isNativePath(nativeProvenance(event).path)));
  const representedIds = new Set(canonicalCopilot ? canonicalSource?.events.map(sessionId).filter(Boolean) : []);
  /** @type {Map<string, {file: string, records: any[], start?: number}>} */
  const snapshots = new Map();
  const nativePaths = new Map();
  if (!agentEvents || (canonicalCopilot && (representedIds.size || canonicalSource?.events.some(event => isNativePath(nativeProvenance(event).path))))) {
    for (const file of native) {
      const input = records(file);
      const start = input.find(event => event?.type === "session.start" && sessionId(event));
      const id = sessionId(start);
      if (!id) continue;
      nativePaths.set(path.relative(rootDir, file), id);
      const previous = snapshots.get(id);
      if (!previous || input.length > previous.records.length) {
        snapshots.set(id, { file, records: input, start: sessionTimestamp({ timestamp: start.data.startTime ?? start.timestamp }) });
      }
    }
  }
  const canonicalPaths = new Map();
  const canonicalStarts = new Map();
  if (canonicalCopilot) {
    let activeId;
    for (const event of canonicalSource?.events ?? []) {
      const id = sessionId(event);
      if (id) {
        activeId = id;
        const start = sessionTimestamp({ timestamp: event.data.startTime ?? event.timestamp });
        if (start !== undefined) canonicalStarts.set(id, start);
      }
      const nativePath = nativeProvenance(event).path;
      if (isNativePath(nativePath)) {
        const observedId = nativePaths.get(nativePath) ?? activeId;
        if (observedId) {
          canonicalPaths.set(observedId, nativePath);
          representedIds.add(observedId);
        }
      }
    }
  }
  /** @type {Map<SessionSource, {id: string, start?: number}>} */
  const copilotSources = new Map();
  if (canonicalSource && canonicalCopilot) {
    const groups = new Map();
    let activeId;
    for (const saved of canonicalSource.events) {
      // An inferred session path groups the conversation, but cannot establish the origin of a shutdown's bill.
      const event = saved.type === "session.shutdown" && !hasPersistedNativeAccounting(saved) ? withoutAccountingSnapshot(saved) : saved;
      const id = sessionId(event);
      if (id) activeId = id;
      const nativePath = nativeProvenance(event).path;
      const observedId = nativePaths.get(nativePath) ?? activeId;
      const snapshot = snapshots.get(observedId);
      const sourcePath = isNativePath(nativePath) ? nativePath : (canonicalPaths.get(observedId) ?? (snapshot ? path.relative(rootDir, snapshot.file) : canonicalSource.path));
      const groupKey = JSON.stringify([sourcePath, observedId]);
      let group = groups.get(groupKey);
      if (!group) {
        group = { ...canonicalSource, path: sourcePath, events: [] };
        groups.set(groupKey, group);
        if (isNativePath(sourcePath) || typeof observedId === "string") copilotSources.set(group, { id: observedId ?? sourcePath, start: canonicalStarts.get(observedId) ?? snapshot?.start });
      }
      group.events.push(isNativePath(sourcePath) ? { ...event, provenance: { ...nativeProvenance(event), path: sourcePath, persistedPath: canonicalSource.path } } : event);
    }
    for (const group of groups.values()) {
      if (copilotSources.has(group)) group.events = require("./copilot_session.cjs").normalizeCopilotSession(group.events);
    }
    sources.splice(sources.indexOf(canonicalSource), 1, ...groups.values());
  }
  // A canonical final attempt must not hide distinct earlier native sessions.
  // Represented IDs remain authoritative, even when raw copies are fuller.
  for (const [id, snapshot] of snapshots) {
    if (representedIds.has(id)) continue;
    const events = normalizeCopilotSession(snapshot.records);
    const source = { component: "agent", phase: "agent", path: path.relative(rootDir, snapshot.file), events };
    sources.push(source);
    if (!hasCopilotConversation(events)) {
      if (!incompleteSources.has(snapshot.file)) report(snapshot.file, "native_session_unusable", undefined);
      continue;
    }
    copilotSources.set(source, { id, start: snapshot.start });
    agentEvents += events.filter(event => event.type !== "agent.execution").length;
  }
  if (copilotSources.size) {
    const ordered = [...copilotSources].sort(([, left], [, right]) => (left.start ?? Infinity) - (right.start ?? Infinity));
    const positions = sources.map((source, index) => (copilotSources.has(source) ? index : -1)).filter(index => index >= 0);
    for (const [index, [source]] of ordered.entries()) sources[positions[index]] = source;
  } else if (!agentEvents) {
    for (const file of native) {
      if ([...snapshots.values()].some(snapshot => snapshot.file === file)) continue;
      add(file, "agent", "agent", undefined);
      const source = sources.at(-1);
      if (source?.path === path.relative(rootDir, file)) {
        source.events = normalizeCopilotSession(source.events);
        if (hasCopilotConversation(source.events)) {
          agentEvents += source.events.length;
        } else {
          if (!incompleteSources.has(file)) report(file, "native_session_unusable", undefined);
        }
      }
    }
  }
  if (!protectedSessionCapture && !agentEvents && engine === "langgraph") {
    const file = choose(["agent/langgraph.traj.json"]);
    if (file) {
      const content = read(file);
      try {
        const events = require("./langgraph_session.cjs").parseLangGraphTrajectory(content);
        sources.push({ component: "agent", phase: "agent", path: path.relative(rootDir, file), events });
        agentEvents += events.length;
      } catch (error) {
        if (!isEvidenceError(error)) throw error;
        incompleteSources.add(file);
        report(file, error instanceof Error && "code" in error && error.code === ERR_PARSE ? "malformed_json" : "invalid_langgraph_trajectory", undefined);
      }
    }
  }
  if (!protectedSessionCapture && !agentEvents) {
    const file = choose(["sandbox/agent/logs/pi-streaming.jsonl", "pi-streaming.jsonl", "agent-stdio.log"]);
    if (file) {
      const content = read(file);
      const sourceEngine = engine ?? (file.endsWith("pi-streaming.jsonl") ? "pi" : "custom");
      const piExitCode = sourceEngine === "pi" && path.basename(file) === "pi-streaming.jsonl" ? readAgentExitCode({ ignoreFailures: true }) : undefined;
      const parsed = parseFallback(content, sourceEngine, file, piExitCode);
      const events =
        engine === "copilot" || native.length
          ? deduplicateCopilotFallback(
              parsed,
              sources.filter(source => source.component === "agent").map(source => source.events)
            )
          : parsed;
      if (!parsed.length && content.trim() && !incompleteSources.has(file)) report(file, "unrecognized_engine_log", undefined);
      sources.push({ component: "agent", phase: "agent", path: path.relative(rootDir, file), events });
    }
  }
  let hasAgentConversationSource = sources.some(source => source.component === "agent" && source.phase === "agent");
  /** @type {import("./types/unified_session").FirewallAgentRuntimeOutcomeData | undefined} */
  let agentHostRuntimeOutcome;
  for (const [prefix, phase] of [
    ["", "agent"],
    ["threat-detection/", "detection"],
  ]) {
    const retryFile = choose(prefix ? ["threat-detection/detection_harness_retry.json", "usage/detection/harness_retry.json"] : ["agent/harness_retry.json", "usage/agent/harness_retry.json"]);
    if (retryFile) {
      const record = records(retryFile)[0];
      const data = normalizeHarnessRetryRecord(record);
      if (data) {
        /** @type {SessionEvent[]} */
        const retryEvents = [{ type: "harness.retry", data }];
        for (const decision of data.decisionResults ?? []) {
          retryEvents.push({ type: "harness.decision", data: { ...decision }, timestamp: decision.timestamp });
        }
        /** @type {Array<["startup" | "harness", import("./types/unified_session").HarnessRetryAttemptData[]]>} */
        const layers = [
          ["startup", data.startupAttemptResults ?? []],
          ["harness", data.attemptResults],
        ];
        for (const [layer, attempts] of layers) {
          for (const attempt of attempts) {
            retryEvents.push({
              type: "harness.attempt",
              data: { ...attempt, attemptId: attempt.attemptId ?? `${layer}:${attempt.attempt}`, layer },
              ...(attempt.startedAt !== undefined ? { timestamp: attempt.startedAt } : {}),
            });
          }
        }
        sources.push({ component: "harness", phase, path: path.relative(rootDir, retryFile), events: retryEvents });
        if (phase === "agent" && engine === "pi" && data.attemptResults.length > 1) {
          const piPaths = new Set(["agent-session.jsonl", "sandbox/agent/logs/pi-streaming.jsonl", "pi-streaming.jsonl"]);
          const piSources = sources.filter(source => source.component === "agent" && source.phase === "agent" && piPaths.has(source.path));
          for (const piSource of piSources) {
            piSource.events = piSource.events.filter(event => event.type !== "context.coverage");
            const piPath = path.join(rootDir, piSource.path);
            incompleteSources.add(piPath);
            report(piPath, "pi_harness_retries_incomplete", undefined);
          }
        }
        if (phase === "agent" && !protectedSessionCapture && engine) {
          const segments = parseHarnessAttempts(stdioContent, engine, data.attemptResults, (content, sourceEngine) => parseFallback(content, sourceEngine, stdio));
          if (segments) {
            hasAgentConversationSource = true;
            for (let index = sources.length - 1; index >= 0; index--) {
              if (sources[index].component === "agent" && sources[index].phase === "agent") sources.splice(index, 1);
            }
            let sourceIndex = 0;
            for (const segment of segments) {
              const indices = segment.events.map(() => sourceIndex++);
              sources.push({
                component: "agent",
                phase,
                path: "agent-stdio.log",
                events: segment.events,
                indices,
                attemptId: segment.attempt.attemptId ?? `harness:${segment.attempt.attempt}`,
                startupAttemptId: segment.attempt.startupAttemptId,
              });
            }
          }
        }
      } else {
        report(retryFile, "invalid_harness_retry", undefined);
      }
    }
    for (const candidates of [[`${prefix}agent/awf-reflect.json`, `${prefix}sandbox/firewall/awf-reflect.json`], [`${prefix}sandbox/firewall/models.json`]]) {
      for (const candidate of candidates) {
        const file = path.join(rootDir, candidate);
        if (!exists(file)) continue;
        const input = records(file);
        if (!input.length && malformedJsonSources.has(file)) continue;
        const inventory = normalizeModelInventoryData(input[0]);
        if (inventory === undefined) {
          report(file, "invalid_model_inventory", undefined);
          continue;
        }
        sources.push({ component: "firewall", phase, path: path.relative(rootDir, file), events: [{ type: "model.inventory", data: { ...inventory } }] });
        break;
      }
    }
    const otel = choose([`${prefix}otel.jsonl`, `usage/${prefix}otel.jsonl`]);
    if (otel) add(otel, "otel", phase, undefined, "nanoseconds");
    for (const file of walk(path.join(rootDir, prefix, "mcp-logs"))) add(file, "mcp", phase, undefined);
    const seen = new Set();
    /** @type {Array<{file: string, relative: string}>} */
    const firewallFiles = [];
    for (const layout of FIREWALL_LOG_LAYOUTS) {
      const directory = path.join(rootDir, prefix, layout);
      for (const file of walk(directory)) {
        const relative = path.relative(directory, file);
        if (seen.has(relative)) continue;
        seen.add(relative);
        firewallFiles.push({ file, relative });
      }
    }
    const hasUpstreamErrors = firewallFiles.some(({ file }) => path.basename(file) === "upstream-errors.jsonl");
    // proxy-events.jsonl carries metadata-only copies of proxy logs; dedicated files own token usage,
    // routing, and (when present in the same phase) upstream errors.
    const proxyEventsSkipTypes = new Set(["firewall.token_usage", "firewall.model_routing", ...(hasUpstreamErrors ? ["firewall.upstream_error"] : [])]);
    for (const { file, relative } of firewallFiles) {
      const unit = relative === "audit.jsonl" ? "seconds" : "milliseconds";
      add(file, "firewall", phase, undefined, unit, path.basename(file) === "proxy-events.jsonl" ? proxyEventsSkipTypes : undefined);
    }
    if (phase === "agent" && !warnings.some(event => warningAffectsFirewallPaths(event.data?.path, PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS))) {
      for (const relativePath of PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS) {
        const file = path.join(rootDir, relativePath);
        const warningCount = warnings.length;
        if (!exists(file)) {
          if (warnings.length > warningCount) break;
          continue;
        }
        const input = records(file);
        if (!input.length && malformedJsonSources.has(file)) break;
        const outcome = input.length === 1 ? normalizeAgentRuntimeOutcome(input[0]) : undefined;
        if (!outcome) {
          incompleteSources.add(file);
          report(file, "invalid_agent_runtime_outcome", undefined);
          break;
        }
        if (expectedAgentRuntimeInvocationId !== undefined && (!expectedAgentRuntimeInvocationId || outcome.invocationId !== expectedAgentRuntimeInvocationId)) {
          break;
        }
        agentHostRuntimeOutcome = outcome;
        sources.push({
          component: "firewall",
          phase,
          path: relativePath,
          events: [{ type: "firewall.agent_runtime_outcome", timestamp: outcome.recordedAt, data: { ...outcome } }],
        });
        break;
      }
    }
    if (prefix === "" && !protectedSessionCapture && !hasUpstreamErrors) {
      const fallbackErrors = path.join(rootDir, "agent/upstream-errors-fallback.jsonl");
      if (exists(fallbackErrors)) {
        /** @type {Set<string>} */
        const existingUpstreamErrors = new Set();
        for (const source of sources) {
          if (source.component !== "firewall" || source.phase !== phase) continue;
          for (const event of source.events) {
            if (event.type !== "firewall.upstream_error") continue;
            const key = upstreamErrorOverlapKey(event.data);
            if (key !== undefined) existingUpstreamErrors.add(key);
          }
        }
        /** @type {SessionEvent[]} */
        const events = [];
        for (const [index, record] of records(fallbackErrors).entries()) {
          if (
            !record ||
            typeof record !== "object" ||
            Array.isArray(record) ||
            getApiProxyEventName(record).toLowerCase() !== "upstream_error_response" ||
            typeof record.request_id !== "string" ||
            !UPSTREAM_ERROR_REQUEST_ID_PATTERN.test(record.request_id) ||
            !Number.isInteger(record.status) ||
            record.status < 100 ||
            record.status > 599
          ) {
            incompleteSources.add(fallbackErrors);
            report(fallbackErrors, "invalid_upstream_error_fallback", recordLines.get(fallbackErrors)?.[index]);
            continue;
          }
          if (existingUpstreamErrors.has(`${record.request_id}\0${record.status}`)) continue;
          events.push({
            type: "firewall.upstream_error",
            data: { event: "UPSTREAM_ERROR_RESPONSE", request_id: record.request_id, status: record.status },
          });
        }
        sources.push({ component: "firewall", phase, path: "agent/upstream-errors-fallback.jsonl", events, timestampUnit: "milliseconds" });
      }
    }
  }
  /** @type {Array<[string[], string, string, `${string}.${string}`]>} */
  const observations = [
    [["agent/awf-routing-outcome.json"], "agent", "agent", "model_routing.outcome"],
    [["safeoutputs.jsonl"], "safe_output", "agent", "safe_output.request"],
    [["safe-output-items.jsonl"], "safe_output", "safe_outputs", "safe_output.result"],
    [[SAFE_OUTPUT_EXECUTIONS_PATH], "safe_output", "safe_outputs", "safe_output.execution"],
    [[SAFE_OUTPUT_REPORT_PATH], "safe_output", "safe_outputs", "safe_output.error"],
    [["experiments/state.jsonl", "usage/experiment/state.jsonl"], "experiment", "activation", "experiment.state"],
    [["experiments/state.json", "usage/experiment/state.json"], "experiment", "activation", "experiment.state"],
    [["experiments/assignments.json", "usage/experiment/assignments.json"], "experiment", "activation", "experiment.assignment"],
    [["agent/graders/grader_manifest.json", "usage/graders/grader_manifest.json"], "grader", "agent", "grader.manifest"],
    [["agent/graders/grader_results.json", "usage/graders/grader_results.json"], "grader", "agent", "grader.result"],
    [["evals/evals.jsonl", "evals.jsonl", "usage/evals.jsonl"], "eval", "evals", "eval.result"],
    [["agent_usage.jsonl", "usage/agent_usage.jsonl"], "usage", "agent", "usage.report"],
    [["github_rate_limits.jsonl", "usage/github_rate_limits.jsonl"], "github_api", "workflow", "github_api.rate_limit"],
    [["plugin-installations.jsonl", "usage/plugin-installations.jsonl"], "plugin", "agent", "plugin.installation"],
    [["threat-detection/detection_usage.jsonl", "detection_usage.jsonl", "usage/detection_usage.jsonl"], "usage", "detection", "usage.report"],
    [["evals/evals_token_usage.jsonl", "evals_token_usage.jsonl", "usage/evals/token_usage.jsonl"], "usage", "evals", "usage.report"],
    [["agent_execution.json", "usage/agent/execution.json"], "execution", "agent", "execution.result"],
    [["threat-detection/execution.json", "usage/detection/execution.json"], "execution", "detection", "execution.result"],
    [["evals/evals/execution.json", "evals/execution.json", "usage/evals/execution.json"], "execution", "evals", "execution.result"],
    [["sandboxed-run-steps.jsonl"], "workflow", "agent", "execution.result"],
    // The sanitized conclusion result includes job outcomes as well as structured or inline verdicts.
    [["usage/detection/detection_result.json", "threat-detection/detection_result.json"], "detection", "detection", "detection.result"],
  ];
  const mismatchFile = path.join(rootDir, "agent/model-endpoint-mismatch.json");
  if (exists(mismatchFile)) {
    try {
      const record = JSON.parse(read(mismatchFile));
      if (!isModelEndpointMismatchData(record)) {
        report(mismatchFile, "invalid_model_endpoint_mismatch", undefined);
      } else {
        const keys = ["category", "phase", "configured_model", "resolved_model", "wire_api", "wire_api_source", "supported_endpoints", "detail", "fix", "model", "endpoint"];
        const data = Object.fromEntries(keys.filter(key => Object.hasOwn(record, key)).map(key => [key, record[key]]));
        sources.push({ component: "model_endpoint", phase: record.phase, path: "agent/model-endpoint-mismatch.json", events: [{ type: "model_endpoint.mismatch", data }] });
      }
    } catch (error) {
      if (!(error instanceof SyntaxError)) throw error;
      report(mismatchFile, "malformed_json", undefined);
    }
  }
  const resolutionFile = path.join(rootDir, "agent/model-resolution.json");
  if (exists(resolutionFile)) {
    try {
      const records = JSON.parse(read(resolutionFile));
      if (!Array.isArray(records) || records.length === 0 || !records.every(isModelResolutionData)) {
        report(resolutionFile, "invalid_model_resolution", undefined);
      } else {
        const keys = ["engine", "role", "configured_model", "resolved_model", "provider", "status", "cause"];
        const events = records.map(record => {
          const data = Object.fromEntries(keys.map(key => [key, record[key]]));
          for (const key of MODEL_RESOLUTION_OPTIONAL_KEYS) {
            if (record[key] !== undefined) data[key] = record[key];
          }
          /** @type {SessionEvent} */
          const event = /** @type {any} */ { type: "model.resolution", data };
          return event;
        });
        sources.push({ component: "model_resolution", phase: "agent", path: "agent/model-resolution.json", events });
      }
    } catch (error) {
      if (!(error instanceof SyntaxError)) throw error;
      report(resolutionFile, "malformed_json", undefined);
    }
  }
  for (const [candidates, component, phase, type] of observations) {
    const file = choose(candidates);
    if (type === "model_routing.outcome" && file) {
      /** @type {SessionEvent[]} */
      const events = records(file).flatMap(record => {
        if (!record || typeof record !== "object" || Array.isArray(record)) {
          incompleteSources.add(file);
          report(file, "non_object_record", undefined);
          return [];
        }

        return [/** @type {SessionEvent} */ { type, data: record, ...(record.timestamp !== undefined ? { timestamp: record.timestamp } : {}) }];
      });
      sources.push({ component, phase, path: path.relative(rootDir, file), events });
      continue;
    }
    if (file) add(file, component, phase, type);
  }
  for (const file of walk(path.join(rootDir, "claims"), 0, name => name === SAFE_OUTPUT_EXECUTIONS_PATH || name === SAFE_OUTPUT_REPORT_PATH)) {
    if (path.basename(file) === SAFE_OUTPUT_EXECUTIONS_PATH) add(file, "safe_output", "safe_outputs", "safe_output.execution");
    if (path.basename(file) === SAFE_OUTPUT_REPORT_PATH) add(file, "safe_output", "safe_outputs", "safe_output.error");
  }
  const executionFile = path.join(rootDir, "agent-errors.jsonl");
  if (!protectedSessionCapture) add(executionFile, "agent", "agent", undefined);
  const agentSources = sources.filter(source => source.component === "agent");
  const finalCopilotSource = agentSources.filter(source => copilotSources.has(source)).at(-1);
  const executionAgentSources = finalCopilotSource ? agentSources.filter(source => !copilotSources.has(source) || source === finalCopilotSource) : agentSources;
  const diagnosticSources = [...executionAgentSources.filter(source => source.path === "agent-errors.jsonl"), ...executionAgentSources.filter(source => source.path !== "agent-errors.jsonl")];
  const executionObservations = diagnosticSources.flatMap(source => source.events.filter(isAgentExecutionEvent).map(event => event.data));
  const executionSource = sources.find(source => source.component === "execution" && source.phase === "agent");
  const executionEvidence = executionSource?.events[0]?.data;
  const observedExit = executionEvidence?.exitCode ?? executionEvidence?.exit_code;
  const nativeExit = diagnosticSources
    .map(source =>
      source.events
        .filter(isAgentExecutionEvent)
        .reverse()
        .find(event => event.data.exitCode != null || event.data.exit_code != null)
    )
    .find(Boolean)?.data;
  const exitCode = observedExit ?? nativeExit?.exitCode ?? nativeExit?.exit_code;
  const agentExecutionEvents = executionAgentSources.flatMap(source => source.events);
  const modelCatalogRecovered = hasCopilotModelCatalogRecovery(stdioContent);
  // Classify only the identifier-only projection of firewall evidence, never bodies or headers.
  const copilotUpstreamErrors = sources
    .filter(source => source.component === "firewall" && source.phase === "agent")
    .flatMap(source => source.events)
    .map((event, index) => ({ event, index, timestamp: sessionTimestamp(event), data: normalizeUnifiedSessionEvent(event).data }))
    .filter(({ event, data }) => {
      return event.type === "firewall.upstream_error" && typeof data.provider === "string" && /^(?:copilot|github[-_ ]copilot)$/i.test(data.provider);
    });
  copilotUpstreamErrors.sort((left, right) => {
    if (left.timestamp !== undefined && right.timestamp !== undefined && left.timestamp !== right.timestamp) return left.timestamp - right.timestamp;
    return left.index - right.index;
  });
  const terminalCopilotError = copilotUpstreamErrors.at(-1);
  const terminalErrorTimestamp = terminalCopilotError?.timestamp;
  const laterCopilotInferenceSuccess =
    terminalErrorTimestamp !== undefined &&
    sources
      .filter(source => source.component === "agent")
      .flatMap(source => source.events)
      .some(event => {
        const status = Number(event.data.status);
        const timestamp = sessionTimestamp(event);
        const endpoint = event.data.pathname ?? event.data.endpoint ?? event.data.upstream_endpoint;
        return (
          event.type === "model_routing.outcome" &&
          event.data.provider === "copilot" &&
          typeof endpoint === "string" &&
          endpoint !== "/models" &&
          status >= 200 &&
          status < 300 &&
          timestamp !== undefined &&
          timestamp > terminalErrorTimestamp
        );
      });
  const copilotAuthErrors =
    terminalCopilotError?.data.httpStatus === 401 && !laterCopilotInferenceSuccess && !(modelCatalogRecovered && terminalCopilotError.event.data.method === "GET" && terminalCopilotError.event.data.endpoint === "/models")
      ? [terminalCopilotError.event]
      : [];
  const suppressCopilotAuthDiagnostics = copilotUpstreamErrors.some(error => error.data.httpStatus === 401 && !(error.event.data.method === "GET" && error.event.data.endpoint === "/models")) && copilotAuthErrors.length === 0;
  const modelCatalogFailed = copilotAuthErrors.some(event => {
    const data = event.data;
    return event.data.method === "GET" && event.data.endpoint === "/models" && typeof data.upstream_host === "string" && FIREWALL_AUTH_PROVIDER_HOSTS[0].pattern.test(data.upstream_host);
  });
  const authCategories = copilotAuthErrors.length ? ["authentication_failed", "copilot_authentication_failed", ...(modelCatalogFailed ? ["copilot_models_authentication_failed"] : [])] : [];
  const hasPiSource = sources.some(source => source.component === "agent" && ["sandbox/agent/logs/pi-streaming.jsonl", "pi-streaming.jsonl"].includes(source.path));
  const actualExitCode = readAgentExitCode({ ignoreFailures: engine === "pi" || hasPiSource });
  const execution = collectAgentExecution({
    content: stdioContent,
    ...(engine === "aider" ? { rawSourceEngine: "aider" } : {}),
    events: agentExecutionEvents,
    observations: [
      ...executionObservations.map(data =>
        suppressCopilotAuthDiagnostics
          ? {
              ...data,
              categories: data.categories.filter(category => !["authentication_failed", "copilot_authentication_failed", "copilot_models_authentication_failed"].includes(category)),
              errorCodes: data.errorCodes.filter(code => code !== 401),
            }
          : data
      ),
      ...(authCategories.length ? [{ categories: authCategories, errorCodes: [401], errorTypes: [] }] : []),
    ],
    categories: authCategories,
    suppressCopilotAuthDiagnostics,
    ...(actualExitCode !== undefined ? { exitCode: actualExitCode } : exitCode !== undefined ? { exitCode: validateAgentExitCode(exitCode) } : {}),
  });
  const incompleteAgentSources = new Set(agentSources.filter(source => incompleteSources.has(path.join(rootDir, source.path)) || source.events.some(event => event.type === "session.collection_warning")));
  const contextSourceIncomplete = incompleteAgentSources.size > 0;
  for (const source of agentSources) {
    source.events = source.events.filter(event => event.type !== "agent.execution" && !(contextSourceIncomplete && event.type === "context.coverage"));
  }
  if (execution) {
    const primary = executionObservations.length
      ? (agentSources.find(source => source.path === "agent-errors.jsonl")?.path ?? finalCopilotSource?.path ?? agentSources[0]?.path)
      : stdioContent
        ? "agent-stdio.log"
        : (finalCopilotSource?.path ?? agentSources[0]?.path);
    sources.push({ component: "execution", phase: "agent", path: primary ?? executionSource?.path ?? path.relative(rootDir, exitFile), events: [execution] });
  }
  const admissionStatus = admission.GH_AW_ADMISSION_RESULT;
  if (admissionStatus) {
    /** @type {Record<string, string | number>} */
    const data = { status: admissionStatus };
    let valid = ["admitted", "ignored", "skipped"].includes(admissionStatus);
    if (admissionStatus === "admitted") {
      for (const [field, name] of [
        ["maxAiCredits", "GH_AW_ADMISSION_MAX_AI_CREDITS"],
        ["threatDetectionMaxAiCredits", "GH_AW_ADMISSION_MAX_AI_CREDITS_THREAT_DETECTION"],
        ["evalsMaxAiCredits", "GH_AW_ADMISSION_MAX_AI_CREDITS_EVALS"],
      ]) {
        const raw = admission[name];
        if ((raw === undefined || raw === "") && field !== "maxAiCredits") continue;
        if (typeof raw !== "string" || !/^[1-9][0-9]{0,9}$/.test(raw) || Number(raw) > 2147483647) {
          valid = false;
        } else {
          data[field] = Number(raw);
        }
      }
    }
    if (valid) {
      sources.push({ component: "guardrail", phase: "admission", path: "usage/aw_session.jsonl", events: [{ type: "guardrail.admission", data }] });
    } else {
      report(path.join(rootDir, "usage/aw_session.jsonl"), "invalid_admission_metadata", undefined);
    }
  }
  /** @type {SessionEvent[]} */
  const routingEstimates = [];
  const infoSource = metadata ? sources.find(source => source.component === "workflow" && source.path === path.relative(rootDir, metadata)) : undefined;
  const runInfo = infoSource?.events[0]?.type === "workflow.info" ? infoSource.events[0].data : undefined;
  if (metadata && infoSource && runInfo && Object.hasOwn(runInfo, "model_config")) {
    // Older sessions without runner-written configuration keep routing analytics unknown.
    const admissionData = sources.find(source => source.component === "guardrail" && source.phase === "admission")?.events[0]?.data;
    const config = projectModelConfig(runInfo.model_config, admissionData);
    if (!config) {
      report(metadata, "invalid_model_config", undefined);
    } else {
      infoSource.events.push({ type: "model.config", data: config });
      const effectiveSubAgentModels = resolveDeclaredSubAgentModels(runInfo.sub_agent_models, protectedSubAgentSelections(sources, warnings));
      const estimate = estimateBaseline({
        config,
        subAgentModels: effectiveSubAgentModels,
        tokenUsage: protectedProxyRecords(sources, PROTECTED_TOKEN_USAGE_PATHS, "firewall.token_usage"),
        routing: protectedProxyRecords(sources, PROTECTED_MODEL_ROUTING_LOG_PATHS, "firewall.model_routing"),
      });
      if (estimate && warnings.some(event => warningAffectsFirewallPaths(event.data?.path, [...PROTECTED_TOKEN_USAGE_PATHS, ...PROTECTED_MODEL_ROUTING_LOG_PATHS]))) estimate.complete = false;
      if (estimate) routingEstimates.push({ type: "model.baseline_estimate", data: estimate });
    }
  }
  const status = dailyAIC.GH_AW_DAILY_AI_CREDITS_GUARDRAIL_STATUS;
  if (
    typeof status === "string" &&
    ["disabled", "skipped", "under_budget", "exceeded", "structural_error", "transient_error", "quota_blocked"].includes(status) &&
    !sources.some(source => source.events.some(event => event.type === "guardrail.daily_aic"))
  ) {
    /** @type {Record<string, string | number | boolean>} */
    const data = { status };
    if (dailyAIC.GH_AW_DAILY_AI_CREDITS_EXCEEDED === "true" || dailyAIC.GH_AW_DAILY_AI_CREDITS_EXCEEDED === "false") {
      data.exceeded = dailyAIC.GH_AW_DAILY_AI_CREDITS_EXCEEDED === "true";
    }
    for (const [field, name] of [
      ["total", "GH_AW_DAILY_AI_CREDITS_TOTAL"],
      ["estimated", "GH_AW_DAILY_AI_CREDITS_ESTIMATED"],
      ["threshold", "GH_AW_DAILY_AI_CREDITS_THRESHOLD"],
    ]) {
      const raw = dailyAIC[name];
      if (raw !== undefined && raw !== "" && Number.isFinite(Number(raw)) && Number(raw) >= 0) data[field] = Number(raw);
    }
    sources.push({ component: "guardrail", phase: "activation", path: "usage/aw_session.jsonl", events: [{ type: "guardrail.daily_aic", data }] });
  }
  if (jobResults) {
    const file = path.join(rootDir, "usage/aw_session.jsonl");
    const safeJobs = new Set();
    let safeResults;
    if (safeJobResults) {
      try {
        safeResults = JSON.parse(safeJobResults);
        if (!safeResults || typeof safeResults !== "object" || Array.isArray(safeResults)) throw new SyntaxError();
      } catch (error) {
        if (!(error instanceof SyntaxError)) throw error;
        safeResults = {};
        report(file, "invalid_safe_job_results", undefined);
      }
    }
    if (safeJobNames) {
      try {
        const names = JSON.parse(safeJobNames);
        if (!Array.isArray(names) || names.some(name => typeof name !== "string" || !/^[A-Za-z_][A-Za-z0-9_-]*$/.test(name))) throw new SyntaxError();
        for (const name of names) safeJobs.add(name);
      } catch (error) {
        if (!(error instanceof SyntaxError)) throw error;
        report(file, "invalid_safe_job_names", undefined);
      }
    }
    let needs;
    try {
      needs = JSON.parse(jobResults);
    } catch (error) {
      if (!(error instanceof SyntaxError)) throw error;
      report(file, "invalid_job_results", undefined);
    }
    if (needs !== undefined) {
      if (!needs || typeof needs !== "object" || Array.isArray(needs)) {
        report(file, "invalid_job_results", undefined);
      } else {
        /** @type {SessionEvent[]} */
        const events = [];
        /** @type {SessionEvent[]} */
        const outcomes = [];
        for (const [jobId, job] of Object.entries(needs).sort(([left], [right]) => (left < right ? -1 : left > right ? 1 : 0))) {
          if (!/^[A-Za-z_][A-Za-z0-9_-]*$/.test(jobId) || !job || typeof job !== "object" || Array.isArray(job) || !["success", "failure", "cancelled", "skipped"].includes(job.result)) {
            report(file, "invalid_job_result", undefined);
            continue;
          }
          const durationMs = jobDurations[jobId];
          events.push({ type: "workflow.job_result", data: { jobId, result: job.result, ...(job.result !== "skipped" && Number.isSafeInteger(durationMs) && durationMs >= 0 ? { durationMs } : {}) } });
          if (safeJobs.has(jobId)) {
            const rawOutputs = safeResults === undefined ? job.outputs : safeResults[jobId]?.outputs;
            const outputs = rawOutputs && typeof rawOutputs === "object" && !Array.isArray(rawOutputs) ? rawOutputs : {};
            let status = job.result;
            let validStatus = true;
            if (job.result === "success" && outputs.status) {
              if (["success", "failure", "cancelled", "skipped"].includes(outputs.status)) status = outputs.status;
              else {
                validStatus = false;
                report(file, "invalid_safe_job_status", undefined);
              }
            }
            /** @type {{type: string, status: string, url?: string}} */
            const data = { type: jobId, status };
            if (validStatus && status === "success" && outputs.url) {
              try {
                if (typeof outputs.url !== "string" || /[\s\x00-\x1f\x7f]/.test(outputs.url)) throw new TypeError();
                const uri = new URL(outputs.url);
                if (uri.username || uri.password) throw new TypeError();
                uri.search = "";
                uri.hash = "";
                data.url = uri.toString();
              } catch {
                report(file, "invalid_safe_job_url", undefined);
              }
            }
            outcomes.push({ type: "safe_output.result", data });
          }
        }
        if (events.length) sources.push({ component: "workflow", phase: "conclusion", path: "usage/aw_session.jsonl", events });
        if (outcomes.length) sources.push({ component: "safe_output", phase: "safe_outputs", path: "usage/aw_session.jsonl", events: outcomes });
      }
    }
  }
  // Do not accept collector-owned evidence from native or agent-supplied event streams.
  for (const source of sources) {
    const isLegacyAgyCheckpoint = event => event.type === "session.checkpoint" && source.component === "agent" && engine === "agy" && isLegacyAgyCheckpointData(event);
    const isSpoofed = event =>
      event.type === "agbom.skills" ||
      (event.type === "session.checkpoint" && !isLegacyAgyCheckpoint(event)) ||
      event.type === "model.baseline_estimate" ||
      (event.type === "model.config" && source !== infoSource) ||
      event.type === "routing.observation" ||
      (event.type === "firewall.agent_runtime_outcome" && !isProtectedAgentLog(source, PROTECTED_AGENT_RUNTIME_OUTCOME_PATHS)) ||
      (isAdaptiveRoutingReceiptType(event.type) && !isProtectedAgentLog(source, PROTECTED_RECEIPT_PATHS)) ||
      isStructuralDiffEventType(event.type) ||
      event.type.startsWith("structural_diff.") ||
      (event.type === "connector.azure_token_broker" && !brokerSources.has(source));
    if (!source.events.some(isSpoofed)) continue;
    source.indices = source.events.flatMap((event, index) => (isSpoofed(event) ? [] : [source.indices?.[index] ?? index]));
    source.events = source.events.filter(event => !isSpoofed(event));
  }
  if (declarations.length && skillInventory) {
    const agentSources = sources.filter(source => source.component === "agent" && source.phase === "agent");
    const { loaded: invoked, uncertain, unknownTarget } = observedSkillLoads(agentSources);
    // Only a complete skill-aware trace can turn absence into negative evidence.
    const traces = agentSources.filter(source => source.path === "agent-session.jsonl" || isNativePath(source.path));
    const complete =
      engine === "copilot" && !contextSourceIncomplete && !incompleteSources.has(canonical) && traces.length > 0 && traces.every(source => !incompleteSources.has(path.join(rootDir, source.path)) && hasCompleteSkillTrace(source.events));
    const skills = declarations.map(({ skill, enabled, names }) => {
      const loaded = names.filter(name => invoked.has(name) && !ambiguousSkills.has(name));
      const knownUnused = complete && !unknownTarget && names.length > 0 && !names.some(name => uncertain.has(name) || ambiguousSkills.has(name));
      const loadStatus = !enabled ? "disabled" : loaded.length ? "loaded" : knownUnused ? "not_loaded" : "unknown";
      return { skill, enabled, names, loaded, loadStatus };
    });
    sources.push({ component: "skill", phase: "conclusion", path: path.relative(rootDir, skillInventory), events: [{ type: "agbom.skills", data: { skills } }] });
  }
  /** @type {SessionEvent[]} */
  const routingObservations = [];
  if (routingObservation) {
    const outputFile = choose(["agent_output.json"]);
    let fallbackRefused = false;
    if (!hasAgentConversationSource) {
      const refusalFile = choose(["agent/routing-refusal.json"]);
      if (refusalFile) {
        const record = records(refusalFile)[0];
        if (record && typeof record === "object" && !Array.isArray(record) && Object.keys(record).length === 1 && record.refused === true) {
          fallbackRefused = true;
        } else if (!malformedJsonSources.has(refusalFile)) {
          report(refusalFile, "invalid_routing_refusal", undefined);
        }
      }
    }
    const verdictSources = sources.filter(source => source.component === "safe_output" && source.phase === "safe_outputs" && [SAFE_OUTPUT_REPORT_PATH, SAFE_OUTPUT_EXECUTIONS_PATH].includes(path.basename(source.path)));
    const evidenceDirectories = new Set(verdictSources.map(source => path.dirname(source.path)));
    const [evidenceDirectory] = evidenceDirectories;
    const claimPath = evidenceDirectory?.split(path.sep);
    const claimHandle = claimPath?.length === 2 && claimPath[0] === "claims" ? claimPath[1] : undefined;
    const safeOutputEvidence = name => {
      if (evidenceDirectories.size !== 1 || (evidenceDirectory !== "." && !claimHandle)) return [];
      const sourcePath = path.join(evidenceDirectory, name);
      if (incompleteSources.has(path.join(rootDir, sourcePath))) return [];
      const records = verdictSources.find(source => source.path === sourcePath)?.events.map(event => event.data) ?? [];
      return name === SAFE_OUTPUT_REPORT_PATH && claimHandle && records.some(record => record?.claim_handle !== claimHandle) ? [] : records;
    };
    const conversations = executionAgentSources.filter(source => source.path !== "agent-errors.jsonl");
    const truncated = !conversations.some(source => incompleteAgentSources.has(source)) && Boolean(detectOutputTokenExhaustion(conversations.flatMap(source => source.events)));
    const observation = observeRoutedRun(sources, { subAgentModels: runInfo?.sub_agent_models, warnings, output: outputFile ? records(outputFile)[0] : undefined, fallbackRefused, truncated, safeOutputEvidence, agentHostRuntimeOutcome });
    if (observation) routingObservations.push({ type: "routing.observation", data: { ...observation } });
  }
  const memorySaves = require("./memory_save_results.cjs").readMemorySaveResults(memorySaveResults);
  if (memorySaves.length) {
    sources.push({ component: "memory", phase: "conclusion", path: "usage/aw_session.jsonl", events: memorySaves.map(data => ({ type: "memory.push", data: { ...data } })) });
  }
  if (structuralDiffs !== undefined) {
    const events = collectStructuralDiffEvents(structuralDiffs.directory, [...masks], reason => report(path.join(rootDir, STRUCTURAL_DIFF_FILE), `structural_diff_${reason}`, undefined), structuralDiffs.crossRunFingerprints === true);
    sources.push({ component: STRUCTURAL_DIFF_COMPONENT, phase: "conclusion", path: STRUCTURAL_DIFF_FILE, events });
  }
  return finalizeUnifiedSession({ sources, warnings, routingEstimates, routingObservations, routingObservation, masks, engine, canonicalCopilot });
}

/**
 * @param {{rootDir?: string, engine?: string, outputPath?: string, warn?: (message: string) => void, executionIdentity?: {runId?: string, runAttempt: number}, admission?: NodeJS.ProcessEnv, jobDurations?: Record<string, number>, graders?: any[], customGraderIds?: string[], routingObservation?: boolean, structuralDiffs?: StructuralDiffInput, resolvedSystemPromptMode?: string, expectedAgentRuntimeInvocationId?: string}} [options]
 * @returns {import("./types/unified_session").UnifiedSession}
 */
function writeUnifiedSession(options = {}) {
  const outputPath = options.outputPath ?? path.join(options.rootDir ?? "/tmp/gh-aw", "usage/aw_session.jsonl");
  try {
    const collected = collectUnifiedSession(options);
    const maskedValues = collected.maskedValues;
    let events = collected.events;
    if (options.graders !== undefined) {
      // Grade the exact redacted representation that is published, without
      // rereading the session or any of its source files.
      const session = [];
      for (const entry of iterateJsonlEvents(serializeSessionArtifact(events, maskedValues))) {
        if (entry.type === "json") session.push(entry.value);
        else if (entry.reason !== "blank") throw new Error(`${ERR_VALIDATION}: Invalid serialized unified session`);
      }
      events = require("./grader_artifacts.cjs").writeGraderArtifacts(session, path.dirname(outputPath), options.graders, options.customGraderIds);
    }
    writeSessionArtifact(outputPath, events, maskedValues, { checkpoint: true });
    return events;
  } catch (error) {
    const graderFiles = options.graders === undefined ? [] : ["grader_manifest.json", "grader_results.json"].map(file => path.join(path.dirname(outputPath), "graders", file));
    removeFailedSessionArtifacts([outputPath, ...graderFiles], error);
    throw error;
  }
}

/** @param {{rootDir?: string, engine?: string, outputPath?: string, executionIdentity?: {runId?: string, runAttempt: number}, jobDurations?: Record<string, number>, graders?: any[], customGraderIds?: string[], structuralDiffs?: StructuralDiffInput, onSessionWritten?: (sessionPath: string) => Promise<void>}} [options] @returns {Promise<void>} */
async function main(options = {}) {
  const jobDurations = options.jobDurations ?? (await require("./workflow_job_durations.cjs").collectJobDurations({ warn: message => global.core.warning(message) }));
  const { readGraderManifestEnvironment, publishGraderSummary } = require("./grader_artifacts.cjs");
  const manifest = options.graders === undefined ? readGraderManifestEnvironment() : { graders: options.graders };
  const executionIdentity = options.executionIdentity ?? { runId: process.env.GITHUB_RUN_ID, runAttempt: Number(process.env.GITHUB_RUN_ATTEMPT) };
  const outputPath = options.outputPath ?? path.join(options.rootDir ?? "/tmp/gh-aw", "usage/aw_session.jsonl");
  // Only the conclusion job has the final job results the routing verdict needs.
  const events = writeUnifiedSession({
    ...options,
    outputPath,
    executionIdentity,
    jobDurations,
    graders: manifest.graders,
    customGraderIds: options.customGraderIds ?? manifest.customGraders,
    routingObservation: true,
    // Leave artifact-based inference to offline collectors that omit this option.
    resolvedSystemPromptMode: process.env.GH_AW_RESOLVED_SYSTEM_PROMPT_MODE ?? "",
    ...(Object.hasOwn(process.env, "GH_AW_AWF_RUNTIME_INVOCATION_ID") ? { expectedAgentRuntimeInvocationId: process.env.GH_AW_AWF_RUNTIME_INVOCATION_ID ?? "" } : {}),
  });
  await options.onSessionWritten?.(outputPath);
  const { publishUnifiedSessionSummary } = require("./unified_session_render.cjs");
  await publishUnifiedSessionSummary(outputPath);
  await publishGraderSummary(events);
}

if (require.main === module) {
  require("./shim.cjs");
  main().catch(error => {
    console.error(`Failed to collect unified session: ${getErrorMessage(error)}`);
    process.exitCode = 1;
  });
}

module.exports = {
  SESSION_FILE_FORMAT_VERSION,
  sessionTimestamp,
  mergeSessionSources,
  normalizeRuntimeEvent,
  parseEngineSession,
  collectUnifiedSession,
  finalizeUnifiedSession,
  isModelEndpointMismatchData,
  isModelResolutionData,
  writeUnifiedSession,
  main,
};
