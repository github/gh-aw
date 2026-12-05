// @ts-check

const { stableStringify, isRecord } = require("./grader_session.cjs");
const { observedMeasurement, finalTokens } = require("./context_evidence_graders.cjs");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} Lookups */
/** @typedef {import("./types/unified_session").UnifiedSessionEvent} Event */
/** @typedef {{agentId: string, conversationId: string, callId: string, purpose: string, input: number | null, output: number | null, index: number|undefined}} Inference */
/** @typedef {{coverage: {inference?: boolean, compaction?: boolean, history?: boolean, actions?: boolean}, inferences: readonly Inference[] | null}} Evidence */

const LOSS_MARKER = /\*{3}|\[(?:redacted|truncated\b[^\]]*)\]|<redacted>|\(truncated\)/i;

/** @param {unknown} value @returns {value is string} */
function hasIdentity(value) {
  return typeof value === "string" && value.length > 0 && value.trim() === value && !LOSS_MARKER.test(value);
}

/** @param {Record<string, unknown>} data */
function scopeOf(data) {
  return hasIdentity(data.agentId) && hasIdentity(data.conversationId) ? stableStringify([data.agentId, data.conversationId]) : null;
}

/** @param {unknown} value @returns {value is number} */
function isCount(value) {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

/** @param {unknown} value @returns {number | null} */
function count(value) {
  return isCount(value) ? value : null;
}

/** @param {unknown} value @returns {number | null} */
function duration(value) {
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : null;
}

/** @template T @param {readonly T[] | null} rows @param {(row: T) => number | null} measure */
function sum(rows, measure) {
  if (!rows) return null;
  let total = 0;
  for (const row of rows) {
    const value = measure(row);
    if (value === null) return null;
    total += value;
    if (total > Number.MAX_SAFE_INTEGER) return null;
  }
  return total;
}

/** @param {number | null} value @param {string} reason */
function withEvidence(value, reason) {
  return value === null ? { value, message: reason } : value;
}

/** @param {number | null} numerator @param {number | null} denominator */
function ratio(numerator, denominator) {
  return numerator !== null && denominator !== null && denominator > 0 ? numerator / denominator : null;
}

/** @param {readonly Event[]} events @param {string} idField @param {Set<string>} [conflicts] */
function uniqueRecords(events, idField, conflicts) {
  /** @type {Map<string, {event: Event, scope: string, data: Event["data"]}>} */
  const records = new Map();
  for (const event of events) {
    if (event.provenance.component !== "agent" || event.provenance.phase !== "agent") continue;
    const scope = scopeOf(event.data);
    const id = event.data[idField];
    if (scope === null || !hasIdentity(id)) {
      if (conflicts) continue;
      return null;
    }
    const key = stableStringify([scope, id]);
    const previous = records.get(key);
    if (previous && stableStringify(previous.data) !== stableStringify(event.data)) {
      if (!conflicts) return null;
      conflicts.add(key);
    }
    if (!previous) records.set(key, { event, scope, data: event.data });
  }
  return conflicts?.size
    ? Array.from(records)
        .filter(([key]) => !conflicts.has(key))
        .map(([, record]) => record)
    : Array.from(records.values());
}

const OBSERVED_MEMORY_IDS = [
  "compaction-count",
  "compaction-failure-rate",
  "compaction-overhead-ratio",
  "compaction-retention-ratio",
  "compaction-tokens-reclaimed",
  "compaction-summary-tokens",
  "compaction-latency",
  "history-retrieval-count",
  "history-retrieval-hit-rate",
  "history-retrieval-failure-rate",
  "history-retrieval-tokens",
  "history-retrieval-latency",
  "history-retrieval-truncation-rate",
];

/**
 * @param {Lookups} lookups
 * @param {readonly Inference[]} inference
 * @param {boolean} [sourceIncomplete]
 */
function analyzeObservedContextMemory(lookups, inference, sourceIncomplete = false) {
  if (sourceIncomplete) {
    const sampleStatistic = new Set(["compaction-failure-rate", "compaction-overhead-ratio", "compaction-retention-ratio", "history-retrieval-hit-rate", "history-retrieval-failure-rate", "history-retrieval-truncation-rate"]);
    return Object.fromEntries(OBSERVED_MEMORY_IDS.map(id => [id, observedMeasurement(null, 0, sampleStatistic.has(id) ? "sample-statistic" : "lower-bound")]));
  }
  const records = (/** @type {string} */ type, /** @type {string} */ id, conflicts = new Set()) => uniqueRecords(lookups.eventsOfType(type), id, conflicts) ?? [];
  const { eventIndex } = lookups;
  const key = (/** @type {Records[number]} */ row) => stableStringify([row.scope, row.data.compactionId]);
  const conflictingStarts = new Set();
  const starts = new Map(records("session.compaction_start", "compactionId", conflictingStarts).map(row => [key(row), row]));
  const attempts = records("session.compaction_end", "compactionId").filter(({ data }) => data.status === "success" || data.status === "failed");
  const applied = attempts.filter(({ data }) => data.status === "success");
  const paired = applied.flatMap(row => {
    const id = key(row);
    if (conflictingStarts.has(id)) return [];
    const start = starts.get(id);
    const pre = row.data.preContextTokens;
    const startPre = start?.data.preContextTokens;
    if (start && ((eventIndex(start.event) ?? Infinity) >= (eventIndex(row.event) ?? -1) || (startPre !== undefined && pre !== undefined && pre !== startPre))) return [];
    const before = count(pre ?? startPre);
    const after = count(row.data.postContextTokens);
    return before !== null && after !== null ? [{ before, after }] : [];
  });
  const history = records("history.retrieval", "retrievalId").filter(({ data }) => (data.status === "success" || data.status === "failed") && hasIdentity(data.mechanism));
  const tokenCalls = inference.flatMap(call => {
    const tokens = finalTokens(call.input, call.output);
    return tokens === null ? [] : [{ tokens, purpose: call.purpose }];
  });
  /** @param {Records} rows @param {(data: Event["data"]) => number|null} measure @param {boolean} [rate] */
  const fromRecords = (rows, measure, rate = false) => {
    const values = rows.map(({ data }) => measure(data)).filter(value => value !== null);
    const total = sum(values, value => value);
    return observedMeasurement(rate ? ratio(total, values.length) : total, values.length, rate ? "sample-statistic" : "lower-bound");
  };
  return {
    "compaction-count": observedMeasurement(applied.length, attempts.length, "lower-bound"),
    "compaction-failure-rate": fromRecords(attempts, data => Number(data.status === "failed"), true),
    "compaction-overhead-ratio": observedMeasurement(
      ratio(
        sum(tokenCalls, call => (call.purpose === "compaction" ? call.tokens : 0)),
        sum(tokenCalls, call => call.tokens)
      ),
      tokenCalls.length,
      "sample-statistic"
    ),
    "compaction-retention-ratio": observedMeasurement(
      ratio(
        sum(paired, row => row.after),
        sum(paired, row => row.before)
      ),
      paired.length,
      "sample-statistic"
    ),
    "compaction-tokens-reclaimed": observedMeasurement(
      sum(paired, row => Math.max(row.before - row.after, 0)),
      paired.length,
      "lower-bound"
    ),
    "compaction-summary-tokens": fromRecords(attempts, data => count(data.summaryTokens)),
    "compaction-latency": fromRecords(attempts, data => duration(data.durationMs)),
    "history-retrieval-count": observedMeasurement(history.length, history.length, "lower-bound"),
    "history-retrieval-hit-rate": fromRecords(history, data => (data.status === "failed" ? 0 : isCount(data.matchCount) ? Number(data.matchCount > 0) : null), true),
    "history-retrieval-failure-rate": fromRecords(history, data => Number(data.status === "failed"), true),
    "history-retrieval-tokens": fromRecords(history, data => count(data.returnedTokens)),
    "history-retrieval-latency": fromRecords(history, data => duration(data.durationMs)),
    "history-retrieval-truncation-rate": fromRecords(history, data => (typeof data.truncated === "boolean" ? Number(data.truncated) : null), true),
  };
}

/** @typedef {NonNullable<ReturnType<typeof uniqueRecords>>} Records */

/** @param {Lookups} lookups */
function completeCompactions(lookups) {
  const starts = uniqueRecords(lookups.eventsOfType("session.compaction_start"), "compactionId");
  const ends = uniqueRecords(lookups.eventsOfType("session.compaction_end"), "compactionId");
  if (!starts || !ends || ends.some(({ data }) => data.status !== "success" && data.status !== "failed")) return null;
  const ended = new Set(ends.map(({ scope, data }) => stableStringify([scope, data.compactionId])));
  if (!starts.every(({ scope, data }) => ended.has(stableStringify([scope, data.compactionId])))) return null;
  const startsById = new Map(starts.map(row => [stableStringify([row.scope, row.data.compactionId]), row]));
  return ends.map(row => {
    const start = startsById.get(stableStringify([row.scope, row.data.compactionId]));
    const startPre = start?.data.preContextTokens;
    const endPre = row.data.preContextTokens;
    const startIndex = start ? lookups.eventIndex(start.event) : undefined;
    const endIndex = lookups.eventIndex(row.event);
    if (!start || !isCount(startIndex) || !isCount(endIndex) || startIndex >= endIndex) return row;
    const data = { ...row.data };
    if (startPre !== undefined && endPre !== undefined && startPre !== endPre) delete data.preContextTokens;
    else if (endPre === undefined && startPre !== undefined) data.preContextTokens = startPre;
    return { ...row, data };
  });
}

/** @param {Lookups} lookups @param {Records | null} history */
function taskActions(lookups, history) {
  const starts = uniqueRecords(
    lookups.eventsOfType("tool.execution_start").filter(event => event.provenance.phase === "agent"),
    "toolCallId"
  );
  const completions = uniqueRecords(
    lookups.eventsOfType("tool.execution_complete").filter(event => event.provenance.phase === "agent"),
    "toolCallId"
  );
  if (!starts || !completions) return null;
  const keyFor = row => stableStringify([row.scope, row.data.toolCallId]);
  const started = new Map(starts.map(row => [keyFor(row), row]));
  const retrievalCalls = new Set(history?.filter(row => hasIdentity(row.data.toolCallId)).map(keyFor));
  const actions = [];
  for (const row of completions) {
    const start = started.get(keyFor(row));
    const startKind = start?.data.contextActionKind;
    const endKind = row.data.contextActionKind;
    if (startKind !== undefined && endKind !== undefined && startKind !== endKind) return null;
    const kind = startKind ?? endKind ?? (retrievalCalls.has(keyFor(row)) ? "history" : undefined);
    if (kind === "task" && retrievalCalls.has(keyFor(row))) return null;
    if (kind === "polling" || kind === "retry" || kind === "history") continue;
    if (kind !== "task") return null;
    const tool = start?.data.toolName ?? row.data.toolName;
    const server = start?.data.mcpServerName ?? row.data.mcpServerName;
    const identityAgrees =
      (start?.data.toolName === undefined || row.data.toolName === undefined || start.data.toolName === row.data.toolName) &&
      (start?.data.mcpServerName === undefined || row.data.mcpServerName === undefined || start.data.mcpServerName === row.data.mcpServerName);
    const args = start?.data.input !== undefined ? start.data.input : hasIdentity(start?.data.command) ? { command: start.data.command } : undefined;
    const fingerprint =
      identityAgrees && hasIdentity(tool) && (server === undefined || hasIdentity(server)) && (start?.data.inputTruncated === undefined || start.data.inputTruncated === false) && args !== undefined
        ? stableStringify([server ?? null, tool, args])
        : null;
    actions.push({ ...row, start: start?.event, fingerprint: fingerprint !== null && !LOSS_MARKER.test(fingerprint) ? fingerprint : null });
  }
  return actions;
}

/** @template T @param {readonly (T & {scope: string})[]} rows */
function byScope(rows) {
  /** @type {Map<string, (T & {scope: string})[]>} */
  const grouped = new Map();
  for (const row of rows) {
    const group = grouped.get(row.scope) ?? [];
    group.push(row);
    grouped.set(row.scope, group);
  }
  return grouped;
}

/** @param {Lookups} lookups @param {Records | null} boundaries @param {ReturnType<typeof taskActions>} actions @param {Records | null} history @param {number} window */
function actionWindows(lookups, boundaries, actions, history, window) {
  const unavailable = { repetition: null, recall: null };
  if (!boundaries?.length || !actions || !Number.isInteger(window) || window < 1 || window > 1000) return unavailable;
  const index = lookups.eventIndex;
  if (boundaries.some(row => !isCount(index(row.event))) || actions.some(row => !isCount(index(row.event)))) return unavailable;
  if (
    actions.some(row => {
      const startIndex = row.start ? index(row.start) : undefined;
      const endIndex = index(row.event);
      return !isCount(startIndex) || !isCount(endIndex) || startIndex >= endIndex;
    })
  )
    return unavailable;
  let canCompare = true;
  let canRecall = !!history && !history.some(row => !isCount(index(row.event)));
  const retrievalStarts = uniqueRecords(
    lookups.eventsOfType("tool.execution_start").filter(event => event.provenance.phase === "agent"),
    "toolCallId"
  );
  const retrievalStartByKey = new Map((retrievalStarts ?? []).map(row => [stableStringify([row.scope, row.data.toolCallId]), row.event]));
  const retrievalPositions = new Map();
  if (canRecall) {
    for (const row of history ?? []) {
      if (!hasIdentity(row.data.toolCallId)) {
        canRecall = false;
        break;
      }
      const start = retrievalStartByKey.get(stableStringify([row.scope, row.data.toolCallId]));
      const startPos = start ? index(start) : undefined;
      const resultPos = index(row.event);
      if (startPos === undefined || !isCount(startPos) || !isCount(resultPos) || startPos >= resultPos) {
        canRecall = false;
        break;
      }
      retrievalPositions.set(row, startPos);
    }
  }
  let comparable = 0;
  let repeated = 0;
  let recalled = 0;
  const scopedActions = byScope(actions);
  const scopedRetrievals = byScope(canRecall ? [...(history ?? [])].sort((a, b) => retrievalPositions.get(a) - retrievalPositions.get(b)) : []);
  for (const [scope, comps] of byScope(boundaries)) {
    const task = (scopedActions.get(scope) ?? []).map(row => {
      const pos = index(row.event) ?? -1;
      const startPos = row.start ? index(row.start) : undefined;
      return { pos, startPos: startPos !== undefined && startPos < pos ? startPos : null, fingerprint: startPos !== undefined && startPos < pos ? row.fingerprint : null };
    });
    const retrievals = scopedRetrievals.get(scope) ?? [];
    let actionCursor = 0;
    let retrievalCursor = 0;
    let previousBoundary = -1;
    let previousCursor = 0;
    for (const [i, row] of comps.entries()) {
      const boundary = index(row.event) ?? -1;
      const next = i + 1 < comps.length ? (index(comps[i + 1].event) ?? -1) : Infinity;
      while (actionCursor < task.length && task[actionCursor].pos < boundary) actionCursor++;
      const firstAfter = actionCursor;
      const previous = new Set();
      let beforeCount = 0;
      // A call spanning a boundary is not evidence of work repeated across it.
      for (let cursor = firstAfter - 1; cursor >= previousCursor && beforeCount < window; cursor--) {
        const action = task[cursor];
        if (action.startPos !== null && action.startPos <= previousBoundary) continue;
        previous.add(action.fingerprint);
        beforeCount++;
      }
      let afterCount = 0;
      let windowEnd = boundary;
      for (let cursor = firstAfter; cursor < task.length && task[cursor].pos < next && afterCount < window; cursor++) {
        const action = task[cursor];
        if (action.startPos !== null && action.startPos <= boundary) continue;
        afterCount++;
        windowEnd = action.pos;
        comparable++;
        if (!previous.size) continue;
        if (action.fingerprint !== null && previous.has(action.fingerprint)) repeated++;
        else if (action.fingerprint === null || previous.has(null)) canCompare = false;
      }
      previousBoundary = boundary;
      previousCursor = firstAfter;

      if (!canRecall) continue;
      while (retrievalCursor < retrievals.length && (retrievalPositions.get(retrievals[retrievalCursor]) ?? -1) <= boundary) retrievalCursor++;
      if (retrievalCursor < retrievals.length && (retrievalPositions.get(retrievals[retrievalCursor]) ?? -1) < windowEnd) recalled++;
    }
  }
  return { repetition: canCompare ? ratio(repeated, comparable) : null, recall: canRecall ? ratio(recalled, boundaries.length) : null };
}

/** @param {Lookups} lookups @param {Records | null} history @param {readonly Inference[] | null} inference @param {number | null} input */
function historyOverhead(lookups, history, inference, input) {
  if (!history || !inference || input === null) return null;
  const calls = new Map(inference.map(call => [stableStringify([scopeOf(call), call.callId]), call]));
  const claimed = new Map();
  const attributed = sum(history, ({ scope, data, event }) => {
    if (!Array.isArray(data.attributions)) return null;
    const index = lookups.eventIndex(event);
    const seen = new Set();
    return sum(data.attributions, attribution => {
      if (!isRecord(attribution) || !hasIdentity(attribution.callId) || !isCount(attribution.tokens)) return null;
      const key = stableStringify([scope, attribution.callId]);
      const call = calls.get(key);
      const tokens = (claimed.get(key) ?? 0) + attribution.tokens;
      if (call?.input == null || call.index === undefined || index === undefined || call.index <= index || seen.has(key) || tokens > call.input) return null;
      seen.add(key);
      claimed.set(key, tokens);
      return attribution.tokens;
    });
  });
  return ratio(attributed, input);
}

/** @param {Records | null} history */
function historicalEvidence(history) {
  if (!history) return { redundancy: null, depth: null };
  const previouslyRetrieved = new Map();
  let identitiesComplete = true;
  let distancesComplete = true;
  let observations = 0;
  let duplicates = 0;
  let distances = 0;
  for (const { data, scope } of history) {
    if (!Array.isArray(data.evidence)) {
      identitiesComplete = distancesComplete = false;
      continue;
    }
    const retrieved = new Map();
    for (const item of data.evidence) {
      if (!isRecord(item) || !hasIdentity(item.id) || !hasIdentity(item.sourceId)) {
        identitiesComplete = distancesComplete = false;
        continue;
      }
      const key = stableStringify([scope, item.sourceId, item.id]);
      if (retrieved.has(key)) {
        if (retrieved.get(key) !== item.sequence) distancesComplete = false;
        continue;
      }
      retrieved.set(key, item.sequence);
      observations++;
      if (previouslyRetrieved.has(key)) {
        duplicates++;
        if (previouslyRetrieved.get(key) !== item.sequence) distancesComplete = false;
      } else previouslyRetrieved.set(key, item.sequence);
      if (data.sourceId !== item.sourceId || !isCount(data.sourceSequence) || !isCount(item.sequence) || item.sequence > data.sourceSequence) distancesComplete = false;
      else distances += data.sourceSequence - item.sequence;
    }
  }
  return { redundancy: identitiesComplete ? ratio(duplicates, observations) : null, depth: distancesComplete && distances <= Number.MAX_SAFE_INTEGER ? ratio(distances, observations) : null };
}

/**
 * Compute whole-run compaction and historical retrieval metrics from explicit UAS evidence.
 * @param {Lookups} lookups
 * @param {Evidence} evidence
 * @param {number} [window]
 */
function analyzeContextMemory(lookups, evidence, window = 5) {
  const { coverage, inferences } = evidence;
  const attempts = coverage.compaction === true ? completeCompactions(lookups) : null;
  const applied = attempts?.filter(({ data }) => data.status === "success") ?? null;
  const retrievals = coverage.history === true ? uniqueRecords(lookups.eventsOfType("history.retrieval"), "retrievalId") : null;
  const history = retrievals?.every(({ data }) => (data.status === "success" || data.status === "failed") && hasIdentity(data.mechanism)) ? retrievals : null;
  const inference = coverage.inference === true ? inferences : null;
  const inferenceInput = sum(inference, call => count(call.input));
  const inferenceTokens = call => (isCount(call.input) && isCount(call.output) ? call.input + call.output : null);
  const actions = applied?.length && coverage.actions === true ? taskActions(lookups, history) : null;
  const windows = actionWindows(lookups, applied, actions, history, window);
  const historical = historicalEvidence(history);
  const compactionReason = attempts === null ? "Complete, nonconflicting compaction attempts are unavailable." : null;
  const historyReason = history === null ? "Complete, explicitly instrumented historical retrieval attempts are unavailable." : null;
  const inferenceReason = inference === null ? "Complete inference accounting for all purposes is unavailable." : null;
  return {
    "compaction-count": withEvidence(applied?.length ?? null, compactionReason ?? "An applied compaction count is unavailable."),
    "compaction-failure-rate": withEvidence(
      ratio(
        sum(attempts, ({ data }) => Number(data.status === "failed")),
        attempts?.length ?? null
      ),
      compactionReason ?? "No compaction attempts were recorded."
    ),
    "compaction-overhead-ratio": withEvidence(ratio(sum(inference?.filter(call => call.purpose === "compaction") ?? null, inferenceTokens), sum(inference, inferenceTokens)), inferenceReason ?? "Inference token volume is missing or zero."),
    "compaction-retention-ratio": withEvidence(
      ratio(
        sum(applied, ({ data }) => count(data.postContextTokens)),
        sum(applied, ({ data }) => count(data.preContextTokens))
      ),
      compactionReason ?? "Measured pre- and post-compaction sizes are missing or the pre-compaction total is zero."
    ),
    "compaction-tokens-reclaimed": withEvidence(
      sum(applied, ({ data }) => (isCount(data.preContextTokens) && isCount(data.postContextTokens) ? Math.max(data.preContextTokens - data.postContextTokens, 0) : null)),
      compactionReason ?? "Measured pre- and post-compaction sizes are unavailable."
    ),
    "actions-per-compaction": withEvidence(ratio(actions?.length ?? null, applied?.length ?? null), compactionReason ?? "Complete task-action evidence or a successful compaction is unavailable."),
    "compaction-summary-tokens": withEvidence(
      sum(attempts, ({ data }) => count(data.summaryTokens)),
      compactionReason ?? "Actual summary token counts are unavailable."
    ),
    "post-compaction-repetition-rate": withEvidence(windows.repetition, compactionReason ?? "Complete, comparable task-action windows are unavailable."),
    "compaction-latency": withEvidence(
      sum(attempts, ({ data }) => duration(data.durationMs)),
      compactionReason ?? "Measured compaction durations are unavailable."
    ),
    "history-retrieval-count": withEvidence(history?.length ?? null, historyReason ?? "An attempt count is unavailable."),
    "history-retrieval-hit-rate": withEvidence(
      ratio(
        sum(history, ({ data }) => (data.status === "failed" ? 0 : isCount(data.matchCount) ? Number(data.matchCount > 0) : null)),
        history?.length ?? null
      ),
      historyReason ?? "Historical retrieval attempts or successful match counts are unavailable."
    ),
    "history-retrieval-failure-rate": withEvidence(
      ratio(
        sum(history, ({ data }) => Number(data.status === "failed")),
        history?.length ?? null
      ),
      historyReason ?? "No historical retrieval attempts were recorded."
    ),
    "history-retrieval-tokens": withEvidence(
      sum(history, ({ data }) => count(data.returnedTokens)),
      historyReason ?? "Actual returned evidence token counts are unavailable."
    ),
    "history-retrieval-overhead": withEvidence(historyOverhead(lookups, history, inference, inferenceInput), historyReason ?? inferenceReason ?? "Complete attribution or positive inference input is unavailable."),
    "history-retrieval-redundancy-rate": withEvidence(historical.redundancy, historyReason ?? "Comparable returned evidence identifiers are unavailable."),
    "history-retrieval-latency": withEvidence(
      sum(history, ({ data }) => duration(data.durationMs)),
      historyReason ?? "Measured retrieval durations are unavailable."
    ),
    "history-retrieval-truncation-rate": withEvidence(
      ratio(
        sum(history, ({ data }) => (typeof data.truncated === "boolean" ? Number(data.truncated) : null)),
        history?.length ?? null
      ),
      historyReason ?? "Historical retrieval attempts or truncation observations are unavailable."
    ),
    "post-compaction-recall-rate": withEvidence(windows.recall, compactionReason ?? historyReason ?? "Complete task-action windows or a successful compaction are unavailable."),
    "history-retrieval-depth": withEvidence(historical.depth, historyReason ?? "Comparable source-local evidence positions are unavailable."),
  };
}

module.exports = { analyzeContextMemory, analyzeObservedContextMemory, OBSERVED_MEMORY_IDS };
