// @ts-check

const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");
const { detectErrors, buildOutputLines, isCAPIServerError, isSDKSessionIdleTimeout } = require("./agent_error_patterns.cjs");
const { API_PROXY_GUARD_REJECTION_PATTERNS, detectNonRetryableHarnessGuard, isAuthenticationFailedError, selectNativeErrorDiagnostic, shouldSuppressGuardCategory } = require("./harness_error_patterns.cjs");
const { crashSignalNameForExitCode } = require("./harness_crash_signals.cjs");
const { ERR_VALIDATION } = require("./error_codes.cjs");
const { sessionContext } = require("./agent_session.cjs");
const { stripVTControlCharacters } = require("node:util");
const { applyAddMaskRedaction, collectAddMaskedValues } = require("./add_mask_redaction.cjs");
const { isCopilotModelsAuthDiagnostic, isCopilotModelsCatalogRecoveryDiagnostic } = require("./provider_auth.cjs");

/** @typedef {import("./types/agent_session").AgentExecutionData} AgentExecutionData */
/** @typedef {import("./types/agent_session").SessionEvent} SessionEvent */

/** @param {unknown} value @returns {number} */
function validateAgentExitCode(value) {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0 || value > 255) throw new Error(`${ERR_VALIDATION}: Invalid agent.execution exitCode`);
  return value;
}

/** @param {any} data */
function validateAgentExecution(data) {
  if (!data || typeof data !== "object" || Array.isArray(data)) throw new Error(`${ERR_VALIDATION}: Invalid agent.execution data`);
  for (const key of ["categories", "errorTypes", "errorCodes"]) {
    if (!Array.isArray(data[key]) || data[key].some(value => !(typeof value === "string" && value.length > 0) && !(key === "errorCodes" && Number.isSafeInteger(value)))) {
      throw new Error(`${ERR_VALIDATION}: Invalid agent.execution ${key}`);
    }
    if (new Set(data[key]).size !== data[key].length) throw new Error(`${ERR_VALIDATION}: Duplicate agent.execution ${key}`);
  }
  if (Object.hasOwn(data, "exitCode")) validateAgentExitCode(data.exitCode);
}

/** @param {string} value @returns {number} */
function parseAgentExitCode(value) {
  const trimmed = value.trim();
  if (!/^\d{1,3}$/.test(trimmed) || Number(trimmed) > 255) throw new Error(`${ERR_VALIDATION}: Invalid agent execution exit code`);
  return Number(trimmed);
}

/** @param {unknown} event @returns {event is import("./types/agent_session").AgentExecutionEvent} */
function isAgentExecutionEvent(event) {
  if (!event || typeof event !== "object" || !("type" in event) || event.type !== "agent.execution") return false;
  validateAgentExecution("data" in event ? event.data : undefined);
  return true;
}

/** @param {string} content @returns {boolean} */
function hasCopilotModelCatalogRecovery(content) {
  let rejected = false;
  let recovered = false;
  for (const line of content.split(/\r?\n/)) {
    if (isCopilotModelsAuthDiagnostic(line)) {
      rejected = true;
      recovered = false;
    } else if (rejected && isCopilotModelsCatalogRecoveryDiagnostic(line)) {
      recovered = true;
    }
  }
  return recovered;
}

/**
 * Observe only engine errors, never tool failures or quoted conversation text.
 * @param {any} record
 * @returns {any[]}
 */
function recordErrors(record) {
  if (!record || typeof record !== "object" || Array.isArray(record)) return [];
  const { agentId, parentToolUseId } = sessionContext(record);
  const parentToolCallId = record.data?.parentToolCallId !== undefined ? record.data.parentToolCallId : record.parentToolCallId;
  if (agentId || parentToolUseId || (typeof parentToolCallId === "string" && parentToolCallId.length > 0)) return [];
  const data = record.data ?? record;
  if (["error", "session.error"].includes(record.type) && ["warning", "info"].includes(data.severity)) return [];
  if (["session.error", "claude.assistant_error", "claude.api_retry", "error", "turn.failed"].includes(record.type)) return [data];
  if (record.type === "session.result") return [...(Array.isArray(data.errors) ? data.errors : []), ...(data.is_error === true || data.status === "failed" ? [data] : [])];
  if (record.type === "assistant" && record.is_api_error_message === true) return [record];
  if (record.type === "system" && record.subtype === "api_retry") return [record];
  if (record.type === "stream_event" && record.event?.type === "error") return [record.event];
  if (record.type === "result" && record.is_error === true) return [record];
  if (["turn_end", "message_end"].includes(record.type) && record.message?.errorMessage) return [record.message];
  if (record.type === "result" && data.error) return [data.error];
  return [];
}

const AWF_AGENT_TIMEOUT_PATTERN = /^(?:\[WARN\] Agent command timed out after \d+ minutes, stopping container\.\.\.|\[ERROR\] Sandbox command timed out after \d+ minutes)$/;

/** @param {string} line @returns {boolean} */
function isAgentDiagnosticLine(line) {
  if (AWF_AGENT_TIMEOUT_PATTERN.test(stripVTControlCharacters(line))) return true;
  if (isCopilotModelsAuthDiagnostic(line)) return true;
  if (/^(?:(?:Syntax|Type|Reference|Range|URI|Eval)Error:|Error \[(?:ERR_MODULE_NOT_FOUND|MODULE_NOT_FOUND|ERR_INVALID_TYPESCRIPT_SYNTAX)\]:|Error: Cannot find (?:module|package)\b|FATAL ERROR:.*(?:heap|Allocation failed))/.test(line))
    return true;
  if (/^(?:[^\s:]+:\s+.*(?:command not found|Permission denied)|Error: spawn \S+ (?:ENOENT|EACCES)\b)/i.test(line)) return true;
  if (/^\[(?:copilot|claude|codex)-harness\]/.test(line)) return !/\b(?:outputTail=|spawning:|resolved --prompt-file:|driver stderr summary:)/.test(line);
  if (/^\[(?:copilot-sdk-driver|sdk-driver)\]\s+(?:\[sdk-driver\]\s+)?(?:error|unhandled error):/i.test(line)) return true;
  if (/^\[gh-aw\/pi-provider\]\s+\S+\s+provider_error\b/.test(line)) return true;
  if (/^(?:\[ERROR\]\s*|\d{4}-\d{2}-\d{2}T\S+\s+ERROR\s+)/.test(line)) return true;
  const message = line.replace(/^(?:Error|API Error|error):\s*/i, "");
  return /^(?:Access denied by policy settings\b|invalid access to inference\b|(?:!\s*\d+\s+)?MCP servers were blocked by policy:|Timeout after \d+ms waiting for session\.idle\b|The requested model is not supported\b|(?:invalid|unknown) model\b|model\s+(?:name\s+|(?!catalog(?:ue)?:?\s))['"`]?[a-z0-9._:/@-]+['"`]?\s+(?:is\s+)?(?:not found|does not exist|not supported|not available|unavailable)\b|No model available\b|Response status code does not indicate success:|[45]\d{2}\s|CAPIError:|Failed to get response from the AI model;|Maximum (?:LLM invocations|consecutive cache misses|effective tokens|AI credits) exceeded\b|Model\s+"[^"]+"\s+has no AI credits pricing\b|Authentication failed\b|not logged in\b|(?:max_runs_exceeded|max_ai_credits_exceeded|ai_credits_rate_limit_error|max_cache_misses_exceeded|effective_tokens_limit_exceeded|permission_denied_limit_exceeded|model_policy_violation)(?:=true)?$|AWF API proxy blocking requests\b|This thread already has a goal\b|cannot create a new goal because this thread has an unfinished goal\b|could enable arbitrary code execution\b|Command rejected:)/i.test(
    message
  );
}

/**
 * Plain transcript blocks are not diagnostics, even if their text starts with
 * an error signature. A source-prefixed runtime line restores attribution.
 * @param {string} content
 * @param {SessionEvent[]} [events]
 * @param {string} [rawSourceEngine] Required attribution for raw structured errors.
 * @returns {{diagnostics: string[], errors: any[]}}
 */
function collectAgentErrorEvidence(content, events = [], rawSourceEngine) {
  const diagnostics = [];
  const errors = [];
  let conversationEvents = events;
  if (!events.length && content.includes("[deepseek-harness]")) {
    // Load lazily: the native parser also uses execution collection for failures.
    const { isDeepSeekLog, parseDeepSeekLog } = require("./parse_deepseek_log.cjs");
    if (isDeepSeekLog(content)) conversationEvents = parseDeepSeekLog(content).logEntries;
  }
  const maskedValues = collectAddMaskedValues(content);
  /** @param {string} value */
  const conversationKey = value => applyAddMaskRedaction(stripVTControlCharacters(value), maskedValues).trim();
  /** @param {unknown} value */
  const conversationDocumentKey = value =>
    JSON.stringify(value, (_, item) => {
      if (typeof item === "string") return applyAddMaskRedaction(stripVTControlCharacters(item), maskedValues);
      if (item && typeof item === "object" && !Array.isArray(item))
        return Object.fromEntries(
          Object.keys(item)
            .sort()
            .map(key => [key, item[key]])
        );
      return item;
    });
  const conversationLines = new Set();
  const conversationTexts = new Set();
  const conversationDocuments = new Set();
  /** @param {unknown} value @returns {void} */
  const attributeConversationValue = value => {
    if (typeof value === "string") {
      conversationTexts.add(conversationKey(value));
      for (const line of value.split(/\r?\n/)) conversationLines.add(conversationKey(line));
    } else if (value && typeof value === "object") {
      conversationDocuments.add(conversationDocumentKey(value));
      for (const item of Object.values(value)) attributeConversationValue(item);
    }
  };
  for (const event of conversationEvents) {
    if (["assistant.message", "assistant.reasoning", "assistant.refusal", "user.message"].includes(event?.type)) attributeConversationValue(event.data?.content);
    else if (["tool.execution_complete", "tool.execution_update"].includes(event?.type)) {
      for (const field of ["output", "result", "error"]) attributeConversationValue(event.data?.[field]);
    }
  }
  if (conversationTexts.has(conversationKey(content))) return { diagnostics, errors };
  /** @param {unknown} record */
  const recordEvidence = record => {
    if (rawSourceEngine !== undefined) {
      if (!record || typeof record !== "object" || !("data" in record)) return [];
      const data = record.data;
      if (!data || typeof data !== "object" || !("sourceEngine" in data) || data.sourceEngine !== rawSourceEngine) return [];
    }
    const evidence = recordErrors(record);
    return evidence.length && conversationDocuments.size && conversationDocuments.has(conversationDocumentKey(record)) ? [] : evidence;
  };
  try {
    const document = JSON.parse(content);
    const evidence = (Array.isArray(document) ? document : [document]).flatMap(recordEvidence);
    if (evidence.length && Array.isArray(document) && conversationDocuments.has(conversationDocumentKey(document))) return { diagnostics, errors };
    errors.push(...evidence);
    return { diagnostics, errors };
  } catch {
    // Mixed stdio is parsed as individual records and attributed diagnostic lines.
  }
  let transcriptBlock = false;
  let fencedBlock = false;
  for (const entry of iterateJsonlEvents(content)) {
    const line = entry.rawLine.trim();
    if (!line) continue;
    if (/^```/.test(line)) {
      fencedBlock = !fencedBlock;
      continue;
    }
    if (fencedBlock) continue;
    if (/^(?:assistant|user|thinking|tool(?: output)?|exec)(?::|\s*$)/i.test(line)) {
      transcriptBlock = true;
      continue;
    }
    if (conversationLines.has(conversationKey(line))) continue;
    if (entry.type === "invalid") {
      const runtimeLine =
        AWF_AGENT_TIMEOUT_PATTERN.test(stripVTControlCharacters(line)) ||
        /^\[(?:(?:copilot|claude|codex)-harness|copilot-sdk-driver|sdk-driver|gh-aw\/pi-provider|ERROR)\]/.test(line) ||
        isCopilotModelsAuthDiagnostic(line) ||
        /^\d{4}-\d{2}-\d{2}T\S+\s+ERROR\s+/.test(line);
      if (runtimeLine) transcriptBlock = false;
      if (!transcriptBlock && isAgentDiagnosticLine(line)) {
        diagnostics.push(line);
        const providerError = line.match(/^\[gh-aw\/pi-provider\].*\bprovider_error\b.*\berror=("(?:[^"\\\u0000-\u001f]|\\["\\/bfnrt]|\\u[0-9a-fA-F]{4})*")$/);
        if (providerError) errors.push({ errorMessage: JSON.parse(providerError[1]) });
      }
      continue;
    }
    const record = entry.value;
    if (!transcriptBlock) {
      const evidence = (Array.isArray(record) ? record : [record]).flatMap(recordEvidence);
      if (evidence.length && Array.isArray(record) && conversationDocuments.has(conversationDocumentKey(record))) continue;
      errors.push(...evidence);
    }
  }
  return { diagnostics, errors };
}

/**
 * @param {string} content
 * @param {SessionEvent[] | string} [eventsOrSourceEngine]
 * @param {string} [rawSourceEngine]
 * @returns {string}
 */
function agentErrorDiagnosticText(content, eventsOrSourceEngine = [], rawSourceEngine) {
  const events = Array.isArray(eventsOrSourceEngine) ? eventsOrSourceEngine : [];
  const sourceEngine = typeof eventsOrSourceEngine === "string" ? eventsOrSourceEngine : rawSourceEngine;
  const { diagnostics, errors } = collectAgentErrorEvidence(content, events, sourceEngine);
  return [...diagnostics, ...collectNativeErrorEvidence([...events.flatMap(recordErrors), ...errors]).diagnostics].join("\n");
}

const ENGINE_ERROR_SUMMARIES = Object.freeze({
  authentication_failed: "Authentication failed",
  copilot_authentication_failed: "Copilot authentication failed (HTTP 401)",
  copilot_models_authentication_failed: "Copilot inference credential rejected during model catalogue discovery (HTTP 401)",
  inference_access_error: "Inference access denied by policy settings",
  mcp_policy_error: "MCP servers were blocked by policy",
  agentic_engine_timeout: "Engine timed out",
  model_not_supported_error: "Requested model is not supported",
  http_400_response_error: "Provider returned HTTP 400 Bad Request",
  capi_quota_exceeded_error: "Provider quota or rate limit exceeded",
  capi_server_error: "Provider server error (HTTP 5xx)",
  invocation_cap_exceeded: "Maximum LLM invocations exceeded",
  max_cache_misses_exceeded: "Maximum consecutive cache misses exceeded",
  missing_model_pricing_error: "Model has no AI credits pricing",
  shell_expansion_guard_rejected: "Shell expansion guard rejected a command",
  max_ai_credits_exceeded: "Maximum AI credits exceeded",
  effective_tokens_limit_exceeded: "Effective token limit exceeded",
  permission_denied_limit_exceeded: "Permission denial limit exceeded",
  model_policy_violation: "Model policy violation",
  awf_api_proxy_blocking_requests: "AWF API proxy blocked requests",
  goal_already_active: "Session already has an active goal",
  sandbox_runtime_crash: "Sandbox runtime crashed",
});

const KNOWN_AGENT_ERROR_CATEGORIES = new Set([
  ...Object.keys(ENGINE_ERROR_SUMMARIES),
  "agent_time_limit_exceeded",
  "model_endpoint_mismatch_error",
  "unknown_model_ai_credits",
  "cancelled_or_timed_out",
  "harness_retry_path_invalid",
  "transport_wedge",
]);

const HARNESS_SOFT_TIMEOUT_PATTERN =
  /^\[(?:copilot|claude|codex)-harness\] (?:\d{4}-\d{2}-\d{2}T\S+Z )?(?:soft-timeout guard reached (?:before attempt \d+|after backoff sleep|after decision evaluation|during execution): timeoutMinutes=\d+(?:\.\d+)? bufferMs=\d+|attempt \d+: Codex reached the soft execution deadline; stopping to preserve structured output before the step timeout\. — not retrying \(circuit breaker\))$/;

/** @param {unknown} category @returns {category is string} */
function isKnownAgentErrorCategory(category) {
  return typeof category === "string" && KNOWN_AGENT_ERROR_CATEGORIES.has(category);
}

const DRIVER_STDERR_RECORD_PATTERN = /^\[[a-z][a-z0-9-]*-harness\] (?:\d{4}-\d{2}-\d{2}T\S+Z )?attempt \d+: driver stderr summary: exitCode=(\d{1,3}) category=([a-z0-9_]+) source=(stderr|stdout)$/;
const DRIVER_STDERR_SUMMARIES = Object.freeze({
  ...Object.fromEntries(Object.entries(ENGINE_ERROR_SUMMARIES).map(([category, summary]) => [category, `Engine request/execution: ${summary} (${category})`])),
  no_output: "no output captured",
  dependency_loading: "Driver dependency loading failed (module not found)",
  syntax_error: "Driver reported a SyntaxError (stage not determined)",
  runtime_exception: "Driver execution failed (unhandled JavaScript exception)",
  out_of_memory: "Driver runtime exhausted memory",
  process_startup: "Driver process startup failed (command missing or not executable)",
  sdk_driver_error: "SDK driver execution failed (unclassified error)",
  unclassified: "Output captured during driver execution, but no classified stderr diagnostic",
});

/**
 * Persist only a fixed classification of the final stderr lines, never payloads.
 * @param {string} stderr
 * @returns {string}
 */
function classifyDriverStderr(stderr) {
  if (!stderr.trim()) return "no_output";
  for (const line of stripVTControlCharacters(stderr.slice(-8000)).split(/\r?\n/).slice(-20).reverse()) {
    if (/\b(?:ERR_MODULE_NOT_FOUND|MODULE_NOT_FOUND)\b|Cannot find (?:module|package)\b/.test(line)) return "dependency_loading";
    if (/^(?:SyntaxError|Error \[ERR_INVALID_TYPESCRIPT_SYNTAX\]):/.test(line.trim())) return "syntax_error";
    if (/\b(?:heap out of memory|Allocation failed|Reached heap limit)\b/i.test(line)) return "out_of_memory";
    if (/^(?:TypeError|ReferenceError|RangeError|URIError|EvalError):/.test(line.trim())) return "runtime_exception";
    if (/\b(?:command not found|Permission denied|spawn \S+ (?:ENOENT|EACCES))\b/.test(line)) return "process_startup";
    const category = collectAgentExecution({ content: line })?.data.categories.find(value => Object.hasOwn(ENGINE_ERROR_SUMMARIES, value));
    if (category) return category;
    if (/^\[(?:copilot-sdk-driver|sdk-driver)\]\s+(?:\[sdk-driver\]\s+)?(?:error|unhandled error):/i.test(line)) return "sdk_driver_error";
  }
  return "unclassified";
}

/**
 * Preserve actionable error classes without publishing raw log lines or payloads.
 * @param {string} content
 * @param {SessionEvent[] | string} [eventsOrSourceEngine]
 * @param {string} [rawSourceEngine]
 * @returns {string}
 */
function agentErrorSummaryText(content, eventsOrSourceEngine = [], rawSourceEngine) {
  const events = Array.isArray(eventsOrSourceEngine) ? eventsOrSourceEngine : [];
  const sourceEngine = typeof eventsOrSourceEngine === "string" ? eventsOrSourceEngine : rawSourceEngine;
  const execution = collectAgentExecution({ content, events, rawSourceEngine: sourceEngine });
  const categories = new Set(execution?.data.categories || []);
  return [...categories]
    .filter(category => Object.hasOwn(ENGINE_ERROR_SUMMARIES, category))
    .map(category => `Engine error: ${ENGINE_ERROR_SUMMARIES[category]} (${category})`)
    .join("\n");
}

/** @param {string} text */
function isAttributedCAPIServerError(text) {
  return isCAPIServerError(text) || /\bCAPIError:\s*5\d{2}\b/i.test(text);
}

/**
 * @param {any[]} errors
 */
function collectNativeErrorEvidence(errors) {
  const diagnostics = [];
  const guardDiagnostics = [];
  const codes = new Set();
  const types = new Set();
  for (const error of errors) {
    const diagnostic = selectNativeErrorDiagnostic(error);
    const diagnosticText = JSON.stringify(diagnostic) ?? "";
    diagnostics.push(diagnosticText);
    guardDiagnostics.push(diagnosticText);
    const queue = [diagnostic];
    for (let visited = 0; visited < 16 && queue.length; visited++) {
      const value = queue.shift();
      if (typeof value === "string") {
        diagnostics.push(value);
        try {
          queue.push(JSON.parse(value));
        } catch {
          // Free-form messages are not error type identifiers.
        }
        continue;
      }
      if (!value || typeof value !== "object" || Array.isArray(value)) continue;
      for (const key of ["code", "error_code", "errorCode", "statusCode", "status_code", "status", "error_status", "api_error_status"]) {
        const code = value[key];
        if (key === "status" && typeof code === "string" && !/^\d{3}$/.test(code)) continue;
        if ((typeof code === "string" && code.length > 0) || Number.isSafeInteger(code)) codes.add(code);
      }
      for (const key of ["error_type", "errorType", "terminal_reason"]) {
        if (typeof value[key] === "string" && value[key]) types.add(value[key]);
      }
      if (value.type === "result" && value.is_error === true && typeof value.subtype === "string" && value.subtype !== "success") types.add(value.subtype);
      if (typeof value.type === "string" && !["assistant", "system", "result", "message", "error", "turn.failed", "session.error"].includes(value.type)) types.add(value.type);
      if (typeof value.error === "string" && /^[a-z][a-z0-9_]*$/i.test(value.error)) types.add(value.error);
      for (const key of ["error", "message", "errorMessage"]) {
        if (value[key] !== undefined) queue.push(value[key]);
      }
    }
  }
  return { diagnostics, guardDiagnostics, codes, types };
}

/**
 * One observation summarizes all attempts; it is not a claim of final failure.
 * Persisted detector categories are authoritative, including timeout-only evidence.
 * @param {{content?: string, events?: SessionEvent[], categories?: string[], exitCode?: number, executionOutcome?: string, observations?: AgentExecutionData[], rawSourceEngine?: string, suppressCopilotAuthDiagnostics?: boolean}} [options]
 * @returns {import("./types/agent_session").AgentExecutionEvent | undefined}
 */
function collectAgentExecution({ content = "", events = [], categories = [], exitCode, executionOutcome, observations = [], rawSourceEngine, suppressCopilotAuthDiagnostics = false } = {}) {
  const diagnosticContent = suppressCopilotAuthDiagnostics
    ? content
        .split(/\r?\n/)
        .filter(line => !/\b401\b|unauthorized|authentication failed/i.test(line))
        .join("\n")
    : content;
  const categorySet = new Set(categories);
  const { diagnostics: rawDiagnostics, errors: rawErrors } = collectAgentErrorEvidence(diagnosticContent, events, rawSourceEngine);
  const catalogRecovered = hasCopilotModelCatalogRecovery(diagnosticContent);
  const diagnostics = rawDiagnostics.filter(line => !catalogRecovered || !isCopilotModelsAuthDiagnostic(line));
  const errors = [...events.flatMap(recordErrors), ...rawErrors];
  const { diagnostics: nativeDiagnostics, guardDiagnostics, codes, types } = collectNativeErrorEvidence(errors);
  let observedExit = exitCode;
  for (const data of observations) {
    validateAgentExecution(data);
    // Intermediate parsers can already have summarized stdio. Discard only
    // catalogue-derived auth; native errors below remain independent evidence.
    const recoveredCatalogAuth = catalogRecovered && data.categories.includes("copilot_models_authentication_failed");
    const nativeAuth = data.errorTypes.includes("authentication_failed");
    for (const category of data.categories) {
      if (recoveredCatalogAuth && category === "copilot_models_authentication_failed") continue;
      if (recoveredCatalogAuth && !nativeAuth && ["copilot_authentication_failed", "authentication_failed"].includes(category)) continue;
      categorySet.add(category);
    }
    for (const code of data.errorCodes) {
      if (recoveredCatalogAuth && !nativeAuth && code === 401) continue;
      codes.add(code);
    }
    for (const type of data.errorTypes) types.add(type);
    if (observedExit === undefined) observedExit = data.exitCode;
  }
  for (const line of diagnostics) {
    if (isCopilotModelsAuthDiagnostic(line)) {
      categorySet.add("authentication_failed");
      categorySet.add("copilot_authentication_failed");
      categorySet.add("copilot_models_authentication_failed");
      codes.add(401);
    }
    const harness = line.match(/^\[(?:copilot|claude|codex)-harness\].*?\bfailure_reason=([a-z][a-z0-9_]*)/);
    if (harness) categorySet.add(harness[1]);
    if (HARNESS_SOFT_TIMEOUT_PATTERN.test(line)) categorySet.add("agent_time_limit_exceeded");
    // Promote exit 124 on a failed execution only when corroborated by AWF's supervisor timeout diagnostic.
    if (executionOutcome === "failure" && exitCode === 124 && AWF_AGENT_TIMEOUT_PATTERN.test(stripVTControlCharacters(line))) {
      categorySet.add("agent_time_limit_exceeded");
    }
    const terminal = line.match(/^\[(?:copilot|claude|codex)-harness\].*?\bdone: exitCode=(\d+)\b/);
    if (terminal && exitCode === undefined && !observations.some(data => data.exitCode !== undefined)) observedExit = Number(terminal[1]);
  }
  guardDiagnostics.push(...diagnostics);
  diagnostics.push(...nativeDiagnostics);
  const text = diagnostics.join("\n");
  for (const diagnostic of diagnostics) {
    for (const match of diagnostic.matchAll(/(?:Response status code does not indicate success:\s*|CAPIError:\s*|Last error:\s*|\bAPI Error:\s*)([45]\d{2})\b/g)) codes.add(Number(match[1]));
    const status = diagnostic.match(/^[ \t]*([45]\d{2}) (?:Bad Request|Too Many Requests|Forbidden|Unauthorized|Internal Server Error|Service Unavailable)\b/);
    if (status) codes.add(Number(status[1]));
  }
  for (const line of buildOutputLines(detectErrors(text))) {
    if (line.endsWith("=true")) categorySet.add(line.slice(0, -5));
  }
  // An SDK session.idle timeout is a platform hang, never a confirmed model time-budget failure.
  if (isSDKSessionIdleTimeout(text)) categorySet.delete("agent_time_limit_exceeded");
  if (isAttributedCAPIServerError(text)) categorySet.add("capi_server_error");
  if (isAuthenticationFailedError(text)) categorySet.add("authentication_failed");
  const guards = detectNonRetryableHarnessGuard(text);
  if (guards.aiCreditsExceeded) categorySet.add("max_ai_credits_exceeded");
  if (guards.awfAPIProxyBlockingRequests) categorySet.add("awf_api_proxy_blocking_requests");
  if (guards.goalAlreadyActive) categorySet.add("goal_already_active");
  if (guards.apiProxyGuardRejection) categorySet.add(guards.apiProxyGuardRejection.guard);
  // Observation accepts attributed diagnostic text; retry decisions require transport envelopes.
  for (const diagnostic of guardDiagnostics) {
    for (const { guard, pattern } of API_PROXY_GUARD_REJECTION_PATTERNS) {
      if (pattern.test(diagnostic) && !shouldSuppressGuardCategory(guard, diagnostic)) categorySet.add(guard);
    }
  }
  const crashSignal = observedExit === undefined ? null : crashSignalNameForExitCode(observedExit);
  if (crashSignal) {
    categorySet.add("sandbox_runtime_crash");
    types.add(crashSignal);
  }
  if (categorySet.has("invocation_cap_exceeded")) categorySet.delete("capi_quota_exceeded_error");
  // Catalogue discovery can recover. Do not promote historical rejection to a
  // terminal Copilot diagnosis after the agent has actually started doing work.
  const fatalDriverDiagnostic = diagnostics.some(
    line =>
      /^(?:(?:Syntax|Type|Reference|Range|URI|Eval)Error:|Error \[(?:ERR_MODULE_NOT_FOUND|MODULE_NOT_FOUND|ERR_INVALID_TYPESCRIPT_SYNTAX)\]:|Error: Cannot find (?:module|package)\b|FATAL ERROR:.*(?:heap|Allocation failed))/.test(line) ||
      /^\[copilot-sdk-driver\]\s+unhandled error:/i.test(line) ||
      /^(?:[^\s:]+:\s+.*(?:command not found|Permission denied)|Error: spawn \S+ (?:ENOENT|EACCES)\b)/i.test(line)
  );
  if (categorySet.has("sandbox_runtime_crash") || fatalDriverDiagnostic) {
    categorySet.delete("copilot_authentication_failed");
    categorySet.delete("copilot_models_authentication_failed");
  }
  if (!categorySet.size && !codes.size && !types.size && observedExit === undefined && !errors.length) return undefined;
  const data = {
    categories: [...categorySet].sort(),
    errorCodes: [...codes].sort((a, b) => {
      const left = String(a);
      const right = String(b);
      if (left !== right) return left < right ? -1 : 1;
      return typeof a === typeof b ? 0 : typeof a === "number" ? -1 : 1;
    }),
    errorTypes: [...types].sort(),
    ...(observedExit !== undefined ? { exitCode: observedExit } : {}),
  };
  validateAgentExecution(data);
  return { type: "agent.execution", data };
}

module.exports = {
  AWF_AGENT_TIMEOUT_PATTERN,
  collectAgentExecution,
  collectAgentErrorEvidence,
  agentErrorDiagnosticText,
  agentErrorSummaryText,
  classifyDriverStderr,
  DRIVER_STDERR_RECORD_PATTERN,
  DRIVER_STDERR_SUMMARIES,
  validateAgentExecution,
  validateAgentExitCode,
  parseAgentExitCode,
  isAgentExecutionEvent,
  isKnownAgentErrorCategory,
  hasCopilotModelCatalogRecovery,
};
