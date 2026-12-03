// @ts-check

const { isTokenCount } = require("./agent_session.cjs");
const { sourceInventoryIssue } = require("./grader_session.cjs");
const { MASK_REPLACEMENT } = require("./mask_value_matcher.cjs");

const PROTECTED_USAGE_PATHS = new Set(["sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", "sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl"]);

/** @param {import("./types/unified_session").UnifiedSessionUsage | null | undefined} usage @param {"inputTokens"|"outputTokens"|"cacheReadInputTokens"|"cacheCreationInputTokens"} key */
function counter(usage, key) {
  const value = usage?.[key];
  const overflow = usage?.overflowedTokens;
  return typeof value === "number" && isTokenCount(value) && (overflow === undefined || (Array.isArray(overflow) && !overflow.includes(key))) ? value : null;
}

/** @param {number|null} left @param {number|null} right */
function add(left, right) {
  if (left === null || right === null) return null;
  const sum = left + right;
  return isTokenCount(sum) ? sum : null;
}

/** @param {import("./types/unified_session").UsageReportData} data */
function requestEvidence(data) {
  const usage = data.usage;
  const input = counter(usage, "inputTokens");
  const output = counter(usage, "outputTokens");
  const read = counter(usage, "cacheReadInputTokens");
  const write = counter(usage, "cacheCreationInputTokens");
  const included = usage?.inputTokensIncludeCache;
  const logicalInput = included === true || (included === undefined && read === 0 && write === 0) ? input : included === false ? add(add(input, read), write) : null;
  const declaredCaller = (data.purpose === "agent" || data.purpose === "subagent") && data.callerSource === "caller_header" ? data.purpose : null;
  const role = data.purpose === "routing_classification" && data.callerSource === "awf" ? "classifier" : declaredCaller;
  return { input, output, logicalInput, role, classifier: role === null ? null : role === "classifier", accountingConflict: false };
}

/** @param {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} lookups */
function analyzeRequestEvidence(lookups) {
  /** @type {Map<string, ReturnType<typeof requestEvidence>>} */
  const requests = new Map();
  let unidentifiedRows = 0;
  let duplicateRows = 0;
  const rows = lookups.eventsOfSource("firewall", "agent", PROTECTED_USAGE_PATHS);
  let sourceIssue = sourceInventoryIssue(lookups, "firewall", "agent", PROTECTED_USAGE_PATHS, rows);
  for (const event of rows) {
    if (event.type !== "firewall.token_usage") {
      sourceIssue ??= "Unexpected record type in a protected token-usage source.";
      continue;
    }
    const id = event.data.requestId;
    if (typeof id !== "string" || !id.trim() || id !== id.trim() || id.includes(MASK_REPLACEMENT)) {
      unidentifiedRows++;
      continue;
    }
    const next = requestEvidence(event.data);
    const previous = requests.get(id);
    if (!previous) {
      requests.set(id, next);
      continue;
    }
    duplicateRows++;
    // Compare only inputs to each metric. For example, conflicting outputs
    // prevent accounting but cannot change a request's logical input.
    if (previous.input !== next.input || previous.output !== next.output) previous.accountingConflict = true;
    if (previous.output !== next.output) previous.output = null;
    if (previous.logicalInput !== next.logicalInput) previous.logicalInput = null;
    if (previous.role !== next.role) previous.role = null;
    if (previous.classifier !== next.classifier) previous.classifier = null;
  }

  const recordedRequests = requests.size;
  const populationError = sourceIssue ?? (unidentifiedRows ? "Protected request rows lack a stable request ID." : !recordedRequests ? "No protected agent-phase request rows were recorded." : null);
  /** @param {number|null} value @param {string} unavailable @param {Record<string, number|null>} [details] */
  function result(value, unavailable, details = {}) {
    const reason = populationError ?? (value === null ? unavailable : null);
    const diagnostics = { recordedRequests, unidentifiedRows, duplicateRows, ...(reason ? { reason } : details) };
    return reason ? { value: null, diagnostics, message: reason } : { value, diagnostics };
  }

  let coveredRequests = 0;
  let conflictingCounts = false;
  let unknownCaller = false;
  /** @type {number|null} */
  let peakInput = 0;
  /** @type {number|null} */
  let agentAndSubagentTokens = 0;
  /** @type {number|null} */
  let subagentTokens = 0;
  /** @type {number|null} */
  let classifierRequests = 0;
  /** @type {number|null} */
  let classifierInput = 0;
  /** @type {number|null} */
  let allInput = 0;
  for (const { input, output, logicalInput, role, classifier, accountingConflict } of requests.values()) {
    if (role === null) unknownCaller = true;
    if (accountingConflict) conflictingCounts = true;
    else if (input !== null && output !== null) coveredRequests++;
    peakInput = peakInput === null || logicalInput === null ? null : Math.max(peakInput, logicalInput);
    allInput = add(allInput, logicalInput);
    classifierRequests = add(classifierRequests, classifier === null ? null : Number(classifier));
    classifierInput = add(classifierInput, classifier === null ? null : classifier ? logicalInput : 0);
    if (role !== "classifier") {
      const volume = role === null ? null : add(logicalInput, output);
      agentAndSubagentTokens = add(agentAndSubagentTokens, volume);
      if (role === "subagent") subagentTokens = add(subagentTokens, volume);
    }
  }

  return {
    "token-accounting-coverage": result(conflictingCounts || !recordedRequests ? null : coveredRequests / recordedRequests, "Conflicting input or output counts for a repeated request ID.", { coveredRequests }),
    "peak-context-tokens": result(peakInput, "Logical input is missing, ambiguous, conflicting, or overflowed."),
    "subagent-token-ratio": result(
      agentAndSubagentTokens && subagentTokens !== null ? subagentTokens / agentAndSubagentTokens : null,
      unknownCaller
        ? "Request caller attribution is missing or conflicting."
        : agentAndSubagentTokens === 0
          ? "Declared agent and subagent token volume is zero."
          : "Declared agent/subagent token volume is missing, conflicting, or overflowed.",
      { subagentTokens, agentAndSubagentTokens }
    ),
    "model-routing-call-count": result(classifierRequests, "AWF classifier attribution is missing or conflicting."),
    "model-routing-input-token-ratio": result(
      allInput && classifierInput !== null ? classifierInput / allInput : null,
      classifierRequests === null ? "AWF classifier attribution is missing or conflicting." : allInput === 0 ? "Recorded logical input is zero." : "Logical input is missing, ambiguous, conflicting, or overflowed.",
      { classifierInput, allInput }
    ),
  };
}

module.exports = { analyzeRequestEvidence };
