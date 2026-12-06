// @ts-check

const { createSessionLookups, stableStringify, isRecord } = require("./grader_session.cjs");
const { isCollectorSessionCheckpoint, migrateLegacyAgyCheckpointEvent } = require("./session_checkpoint.cjs");
const { TRAJECTORY_GRADERS } = require("./trajectory_graders.cjs");
const { analyzeRequestEvidence } = require("./request_evidence_graders.cjs");
const { analyzeRetryEvidence } = require("./retry_evidence_graders.cjs");
const { analyzeInvocationEvidence } = require("./invocation_evidence_graders.cjs");
const { analyzeRevisionEvidence } = require("./revision_evidence_graders.cjs");
const { analyzeEnforcementEvidence } = require("./enforcement_evidence_graders.cjs");
const { CONTEXT_EFFICIENCY_IDS, OBSERVED_EFFICIENCY_IDS, analyzeContextEfficiency, collectContextEvidence } = require("./context_evidence_graders.cjs");
const { analyzeContextMemory, analyzeObservedContextMemory, OBSERVED_MEMORY_IDS } = require("./context_memory_evidence_graders.cjs");
const BUILTIN_META = require("./builtin_graders.json");

/** @typedef {import("./types/unified_session").UnifiedSession} UnifiedSession */
/** @typedef {ReturnType<typeof createSessionLookups>} SessionLookups */
/** @typedef {(session: UnifiedSession, config?: Record<string, any>, lookups?: SessionLookups) => any} Grader */

const GRADER_VERSION = 2;
const IMPLEMENTATION_ID = "gh-aw/graders";
const CONTEXT_RESEARCH_IMPLEMENTATION = { id: "gh-aw/context-research-graders", version: 1 };
const OBSERVED_IMPLEMENTATION = { id: "gh-aw/context-research-graders-observed", version: 1 };
const DEFAULT_GRADER_IDS = ["tool-success-rate", "tool-failure-count", "retries", "loops", "trajectory-efficiency", "execution-step-count", "execution-duration", "working-set-rebuild-factor", "context-growth", "artifact-production"];

/** @param {(lookups: SessionLookups) => any} grade @returns {Grader} */
function fromStats(grade) {
  return (session, _config, lookups = createSessionLookups(session)) => grade(lookups);
}

/**
 * Compute a family's indexes only when requested, once for this grading call.
 * The key is the per-call lookup object, not the mutable input event array.
 * @param {string[]} ids
 * @param {(lookups: SessionLookups) => Record<string, any>} analyze
 * @returns {Record<string, Grader>}
 */
function fromAnalysis(ids, analyze) {
  const cache = new WeakMap();
  return Object.fromEntries(
    ids.map(id => [
      id,
      fromStats(lookups => {
        if (!cache.has(lookups)) cache.set(lookups, analyze(lookups));
        const results = cache.get(lookups);
        if (!Object.hasOwn(results, id)) throw new Error(`Missing analysis result for ${id}`);
        return results[id];
      }),
    ])
  );
}

/** @type {WeakMap<SessionLookups, ReturnType<typeof collectContextEvidence>>} */
const contextEvidence = new WeakMap();

/** @param {SessionLookups} lookups */
function getContextEvidence(lookups) {
  const evidence = contextEvidence.get(lookups) ?? collectContextEvidence(lookups);
  contextEvidence.set(lookups, evidence);
  return evidence;
}

const contextWindowMetrics = ["post-compaction-repetition-rate", "post-compaction-recall-rate"];
/** @type {WeakMap<SessionLookups, Map<number, ReturnType<typeof analyzeContextMemory>>>} */
const contextMemory = new WeakMap();

/** @param {SessionLookups} lookups @param {number} window */
function getContextMemory(lookups, window) {
  const results = contextMemory.get(lookups) ?? new Map();
  contextMemory.set(lookups, results);
  const analysis = results.get(window) ?? analyzeContextMemory(lookups, getContextEvidence(lookups), window);
  results.set(window, analysis);
  return analysis;
}

/** Every implementation consumes the same in-memory log; none perform I/O. @type {Record<string, Grader>} */
const BUILTIN_GRADERS = {
  "tool-success-rate": fromStats(({ stats }) => (stats.toolCallCount ? (stats.toolCallCount - stats.failedToolCalls) / stats.toolCallCount : 1)),
  "tool-failure-count": fromStats(({ stats }) => stats.failedToolCalls),
  retries: fromStats(({ stats }) => stats.retryCount),
  loops: fromStats(({ toolCalls }) => {
    let loops = 0;
    let previous;
    for (const call of toolCalls) {
      const key = stableStringify([call.sessionScope, call.name, call.arguments]);
      if (key === previous) loops++;
      previous = key;
    }
    return loops;
  }),
  "trajectory-efficiency": fromStats(({ toolCalls }) => (toolCalls.length ? new Set(toolCalls.map(call => call.name)).size / toolCalls.length : 1)),
  "execution-step-count": fromStats(({ stats }) => stats.totalRequests || null),
  "execution-duration": fromStats(({ stats }) => stats.totalDurationMs),
  "working-set-rebuild-factor": fromStats(({ stats }) => (stats.workingSet.measurement_state === "measured" ? (stats.workingSet.rebuild_factor ?? null) : null)),
  "context-growth": fromStats(({ trace }) => {
    if (!trace.tokenUsageEntries.length) return null;
    if (trace.totalInputTokens === null || trace.totalOutputTokens === null) return null;
    const first = trace.tokenUsageEntries[0];
    const firstTokens = (first.input_tokens ?? 0) + (first.output_tokens ?? 0);
    return firstTokens ? (trace.totalInputTokens + trace.totalOutputTokens) / firstTokens : null;
  }),
  "artifact-production": fromStats(({ stats }) => stats.artifactCount),
  ...fromAnalysis(["peak-context-input-tokens", "token-accounting-coverage", "subagent-token-ratio", "model-routing-call-count", "model-routing-input-token-ratio"], analyzeRequestEvidence),
  ...fromAnalysis(CONTEXT_EFFICIENCY_IDS, lookups => analyzeContextEfficiency(getContextEvidence(lookups))),
  ...fromAnalysis(
    [
      "compaction-count",
      "compaction-failure-rate",
      "compaction-overhead-ratio",
      "compaction-retention-ratio",
      "compaction-tokens-reclaimed",
      "actions-per-compaction",
      "compaction-summary-tokens",
      "compaction-latency",
      "history-retrieval-count",
      "history-retrieval-hit-rate",
      "history-retrieval-failure-rate",
      "history-retrieval-tokens",
      "history-retrieval-overhead",
      "history-retrieval-redundancy-rate",
      "history-retrieval-latency",
      "history-retrieval-truncation-rate",
      "history-retrieval-depth",
    ],
    lookups => getContextMemory(lookups, 5)
  ),
  ...Object.fromEntries(
    contextWindowMetrics.map(id => [
      id,
      /** @type {Grader} */ (session, config = {}, lookups = createSessionLookups(session)) => {
        const window = config["action-window"] === undefined ? 5 : config["action-window"];
        if (!Number.isInteger(window) || window < 1 || window > 1000) throw new Error("config.action-window must be an integer from 1 to 1000");
        return getContextMemory(lookups, window)[id];
      },
    ])
  ),
  ...fromAnalysis(["retry-duration-overhead", "retry-recovery-rate", "repeated-failure-signature-count"], analyzeRetryEvidence),
  ...fromAnalysis(["tool-result-coverage", "subagent-trace-coverage", "subagent-fanout", "recursion-depth"], analyzeInvocationEvidence),
  ...fromAnalysis(["repo-memory-saved-version-coverage", "unconfirmed-publication-head-rate"], analyzeRevisionEvidence),
  ...fromAnalysis(["network-denial-count"], analyzeEnforcementEvidence),
  ...Object.fromEntries(Object.entries(TRAJECTORY_GRADERS).map(([id, grade]) => [id, (session, config, lookups = createSessionLookups(session)) => grade(lookups.trace, config)])),
};

const observedGraders = {
  ...fromAnalysis(OBSERVED_EFFICIENCY_IDS, lookups => analyzeContextEfficiency(getContextEvidence(lookups), true)),
  ...fromAnalysis(OBSERVED_MEMORY_IDS, lookups => {
    const evidence = getContextEvidence(lookups);
    return analyzeObservedContextMemory(lookups, evidence.observedInferences, evidence.sourceIncomplete);
  }),
};

/** @param {number} value @param {string} direction @param {number | undefined} threshold @returns {boolean | null} */
function evaluateThreshold(value, direction, threshold) {
  if (threshold === undefined || threshold === null) return null;
  if (direction === "higher_is_better") return value >= threshold;
  if (direction === "lower_is_better") return value <= threshold;
  return null;
}

/**
 * @typedef {object} GraderResult
 * @property {string} id
 * @property {string} name
 * @property {string} [description]
 * @property {number|null} value
 * @property {string} unit
 * @property {boolean|null} passed
 * @property {string} status
 * @property {string} source
 * @property {string} [error]
 * @property {string} [message]
 * @property {string} [details]
 * @property {string} [severity]
 * @property {object} [diagnostics]
 * @property {import("./types/unified_session").GraderEvidence} [evidence]
 * @property {{id: string, version: number}} implementation
 */

/** @param {string} id @param {any} raw @param {any} meta @param {boolean} [observed] @returns {GraderResult} */
function normalizeResult(id, raw, meta, observed = false) {
  const object = isRecord(raw) ? raw : {};
  const value = isRecord(raw) ? raw.value : raw;
  const passed = observed ? null : typeof object.passed === "boolean" ? object.passed : typeof value === "number" ? evaluateThreshold(value, meta.direction, meta.threshold) : null;
  const finite = typeof value === "number" && Number.isFinite(value);
  const unavailable = value === null || value === undefined;
  return {
    id,
    name: meta.name || id,
    ...(meta.description ? { description: meta.description } : {}),
    value: finite ? value : null,
    unit: meta.unit || "",
    passed: finite ? passed : null,
    status: unavailable ? "unavailable" : !finite ? "error" : observed ? "observed" : passed === false ? "fail" : "pass",
    source: "builtin",
    implementation: observed ? { ...OBSERVED_IMPLEMENTATION } : Object.hasOwn(BUILTIN_META[id] ?? {}, "research") ? { ...CONTEXT_RESEARCH_IMPLEMENTATION } : { id: IMPLEMENTATION_ID, version: GRADER_VERSION },
    ...(observed ? { evidence: object.evidence } : {}),
    ...(!finite && !unavailable ? { error: `grader ${id} returned a non-finite numeric value` } : {}),
    ...(typeof object.message === "string" ? { message: object.message } : {}),
    ...(typeof object.details === "string" ? { details: object.details } : {}),
    ...(typeof object.severity === "string" ? { severity: object.severity } : {}),
    ...(isRecord(object.diagnostics) ? { diagnostics: structuredClone(object.diagnostics) } : {}),
  };
}

/** @param {string} id @param {UnifiedSession} session @param {any} meta @param {SessionLookups} [lookups] @returns {GraderResult} */
function runBuiltinGrader(id, session, meta, lookups = createSessionLookups(session)) {
  if (!Object.hasOwn(BUILTIN_GRADERS, id)) throw new Error(`unsupported grader ${id}: only built-in graders are allowed`);
  try {
    const config = meta.config ?? {};
    const mode = config["evidence-mode"];
    if (Object.hasOwn(config, "evidence-mode")) {
      if (!Object.hasOwn(observedGraders, id) || (mode !== "observed" && mode !== "whole-run")) throw new Error("config.evidence-mode must be observed or whole-run on a supported context grader");
      if (mode === "observed" && meta.threshold != null) throw new Error("config.evidence-mode observed does not support a threshold");
    }
    const grade = mode === "observed" ? observedGraders[id] : BUILTIN_GRADERS[id];
    return normalizeResult(id, grade(session, config, lookups), meta, mode === "observed");
  } catch (error) {
    return { ...normalizeResult(id, null, meta), status: "error", error: `grader ${id} runtime error: ${error instanceof Error ? error.message : String(error)}` };
  }
}

/** @param {any[]} graders @returns {any[]} */
function withDefaultGraders(graders) {
  const declared = new Set();
  const result = graders.map(grader => {
    if (!isRecord(grader) || !Object.hasOwn(BUILTIN_GRADERS, grader.id) || (grader.source !== undefined && grader.source !== "builtin") || Object.hasOwn(grader, "script") || Object.hasOwn(grader, "run")) {
      throw new Error("custom graders are not supported; only built-in graders are allowed");
    }
    if (declared.has(grader.id)) throw new Error(`duplicate grader ${grader.id}`);
    declared.add(grader.id);
    return { ...BUILTIN_META[grader.id], enabled: true, ...grader, source: "builtin" };
  });
  for (const id of DEFAULT_GRADER_IDS) {
    if (!declared.has(id)) result.push({ id, ...BUILTIN_META[id], enabled: true, source: "builtin" });
  }
  return result;
}

/**
 * Pure grading entry point. The caller owns log collection and result persistence.
 * @param {UnifiedSession} session
 * @param {any[]} [graders]
 */
function computeGraders(session, graders = []) {
  const manifest = { version: GRADER_VERSION, graders: withDefaultGraders(graders) };
  const lookups = createSessionLookups(session);
  session = session.filter(event => !isCollectorSessionCheckpoint(event)).map(migrateLegacyAgyCheckpointEvent);
  const results = manifest.graders.filter(grader => grader.enabled).map(grader => runBuiltinGrader(grader.id, session, grader, lookups));
  return { manifest, output: buildGraderOutput(results, lookups) };
}

/** @param {GraderResult[]} results @param {SessionLookups} lookups */
function buildGraderOutput(results, lookups) {
  const info = lookups.eventsOfType("workflow.info")[0]?.data;
  const evals = lookups.eventsOfType("eval.result").map(event => event.data);
  const byQuestion = Object.fromEntries(evals.filter(record => typeof record.id === "string").map(record => [record.id, record.answer]));
  return {
    version: GRADER_VERSION,
    run: {
      id: String(info?.runId ?? ""),
      ...(info?.runAttempt !== undefined ? { attempt: info.runAttempt } : {}),
      graderCount: results.length,
      passed: results.filter(result => result.status === "pass").length,
      failed: results.filter(result => result.status === "fail").length,
      errors: results.filter(result => result.status === "error").length,
    },
    context: {
      experiments: lookups.eventsOfType("experiment.assignment")[0]?.data.assignments,
      evals: evals.length
        ? {
            total: evals.length,
            yes: evals.filter(record => record.answer === "YES").length,
            no: evals.filter(record => record.answer === "NO").length,
            unknown: evals.filter(record => record.answer !== "YES" && record.answer !== "NO").length,
            byQuestion,
          }
        : undefined,
    },
    results,
  };
}

/** @param {any} value @returns {string} */
function sanitizeSummaryText(value) {
  return String(value ?? "")
    .replace(/\r?\n/g, " ")
    .replace(/\\/g, "\\\\")
    .replace(/\|/g, "\\|")
    .replace(/[<>&]/g, ch => (ch === "<" ? "&lt;" : ch === ">" ? "&gt;" : "&amp;"))
    .trim();
}

/** @param {GraderResult[]} results @returns {string} */
function buildGradersSummaryBody(results) {
  const computed = results.filter(hasComputedValue);
  const unavailable = results.filter(result => result.status === "unavailable" && (result.implementation?.id === CONTEXT_RESEARCH_IMPLEMENTATION.id || result.evidence?.mode === "observed"));
  if (!computed.length && !unavailable.length) return "\n\nNo grader values available.\n\n";
  return [
    "",
    "",
    "| Status | Grader | Source | Value | Unit |",
    "| --- | --- | --- | --- | --- |",
    ...computed.map(result => {
      const informational = result.implementation?.id === CONTEXT_RESEARCH_IMPLEMENTATION.id && result.passed === null;
      const evidence = result.evidence;
      const status = evidence ? `Observed (${evidence.interpretation}, n=${evidence.sampleSize})` : informational ? "Measured" : result.status === "fail" ? "Fail" : "Pass";
      return `| ${status} | ${sanitizeSummaryText(result.name)} | builtin | ${Number(result.value.toFixed(4))} | ${sanitizeSummaryText(result.unit)} |`;
    }),
    ...unavailable.map(result => `| ${result.evidence ? `Observed unavailable (n=${result.evidence.sampleSize})` : "Unavailable"} | ${sanitizeSummaryText(result.name)} | builtin | — | ${sanitizeSummaryText(result.unit)} |`),
    "",
    "",
  ].join("\n");
}

/** @param {GraderResult} result @returns {result is GraderResult & {value: number}} */
function hasComputedValue(result) {
  return typeof result.value === "number";
}

module.exports = {
  computeGraders,
  buildGraderOutput,
  createSessionLookups,
  runBuiltinGrader,
  withDefaultGraders,
  normalizeResult,
  evaluateThreshold,
  buildGradersSummaryBody,
  BUILTIN_GRADERS,
  BUILTIN_META,
  DEFAULT_GRADER_IDS,
  GRADER_VERSION,
  IMPLEMENTATION_ID,
};
