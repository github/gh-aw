// @ts-check

const { stableStringify, isRecord } = require("./grader_session.cjs");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups> & {eventIndex?: (event: Event) => number | undefined}} Lookups */
/** @typedef {import("./types/unified_session").UnifiedSessionEvent} Event */
/** @typedef {{agentId: string, conversationId: string, callId: string, purpose: string, input: number | null, output: number | null}} Inference */
/** @typedef {{coverage: {inference?: boolean, compaction?: boolean, history?: boolean, actions?: boolean}, inferences: readonly Inference[] | null}} Evidence */

const LOSS_MARKER = /\*{3}|\[(?:redacted|truncated\b[^\]]*)\]|<redacted>|\(truncated\)/i;

/** @param {unknown} value @returns {value is string} */
function hasIdentity(value) {
  return typeof value === "string" && value.trim().length > 0 && !LOSS_MARKER.test(value);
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

/** @param {number | null} numerator @param {number | null} denominator */
function ratio(numerator, denominator) {
  return numerator !== null && denominator !== null && denominator > 0 ? numerator / denominator : null;
}

/** @param {readonly Event[]} events @param {string} idField */
function uniqueRecords(events, idField) {
  /** @type {Map<string, {event: Event, scope: string, data: Event["data"]}>} */
  const records = new Map();
  for (const event of events) {
    const scope = scopeOf(event.data);
    const id = event.data[idField];
    if (scope === null || !hasIdentity(id)) return null;
    const key = stableStringify([scope, id]);
    const previous = records.get(key);
    if (previous && stableStringify(previous.data) !== stableStringify(event.data)) return null;
    if (!previous) records.set(key, { event, scope, data: event.data });
  }
  return [...records.values()];
}

/** @typedef {NonNullable<ReturnType<typeof uniqueRecords>>} Records */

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
  if (!index) return unavailable;
  if (boundaries.some(row => !isCount(index(row.event))) || actions.some(row => !isCount(index(row.event)))) return unavailable;
  let canCompare = true;
  const canRecall = !!history && !history.some(row => !isCount(index(row.event)));
  let comparable = 0;
  let repeated = 0;
  let recalled = 0;
  const scopedActions = byScope(actions);
  const scopedRetrievals = byScope(canRecall ? (history ?? []) : []);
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
      for (let cursor = firstAfter; cursor < task.length && task[cursor].pos < next && afterCount < window; cursor++) {
        const action = task[cursor];
        if (action.startPos !== null && action.startPos <= boundary) continue;
        afterCount++;
        comparable++;
        if (!previous.size) continue;
        if (action.fingerprint !== null && previous.has(action.fingerprint)) repeated++;
        else if (action.fingerprint === null || previous.has(null)) canCompare = false;
      }
      previousBoundary = boundary;
      previousCursor = firstAfter;

      if (!canRecall) continue;
      const limit = Math.min(next, task[firstAfter + window - 1]?.pos ?? Infinity);
      while (retrievalCursor < retrievals.length && (index(retrievals[retrievalCursor].event) ?? -1) <= boundary) retrievalCursor++;
      if (retrievalCursor < retrievals.length && (index(retrievals[retrievalCursor].event) ?? -1) < limit) recalled++;
    }
  }
  return { repetition: canCompare ? ratio(repeated, comparable) : null, recall: canRecall ? ratio(recalled, boundaries.length) : null };
}

/** @param {Records | null} history @param {readonly Inference[] | null} inference @param {number | null} input */
function historyOverhead(history, inference, input) {
  if (!history || !inference || input === null) return null;
  const calls = new Map(inference.map(call => [stableStringify([scopeOf(call), call.callId]), call.input]));
  const claimed = new Map();
  const attributed = sum(history, ({ scope, data }) => {
    if (!Array.isArray(data.attributions)) return null;
    const seen = new Set();
    return sum(data.attributions, attribution => {
      if (!isRecord(attribution) || !hasIdentity(attribution.callId) || !isCount(attribution.tokens)) return null;
      const key = stableStringify([scope, attribution.callId]);
      const available = calls.get(key);
      const tokens = (claimed.get(key) ?? 0) + attribution.tokens;
      if (available == null || seen.has(key) || tokens > available) return null;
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
  for (const { data } of history) {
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
      const key = stableStringify([item.sourceId, item.id]);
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
  const compactions = coverage.compaction === true ? uniqueRecords(lookups.eventsOfType("session.compaction_end"), "compactionId") : null;
  const attempts = compactions?.every(({ data }) => data.status === "success" || data.status === "failed") ? compactions : null;
  const applied = attempts?.filter(({ data }) => data.status === "success") ?? null;
  const retrievals = coverage.history === true ? uniqueRecords(lookups.eventsOfType("history.retrieval"), "retrievalId") : null;
  const history = retrievals?.every(({ data }) => (data.status === "success" || data.status === "failed") && hasIdentity(data.mechanism)) ? retrievals : null;
  const inference = coverage.inference === true ? inferences : null;
  const inferenceInput = sum(inference, call => count(call.input));
  const inferenceTokens = call => (isCount(call.input) && isCount(call.output) ? call.input + call.output : null);
  const actions = applied?.length && coverage.actions === true ? taskActions(lookups, history) : null;
  const windows = actionWindows(lookups, applied, actions, history, window);
  const historical = historicalEvidence(history);
  return {
    "compaction-count": applied?.length ?? null,
    "compaction-failure-rate": ratio(
      sum(attempts, ({ data }) => Number(data.status === "failed")),
      attempts?.length ?? null
    ),
    "compaction-overhead-ratio": ratio(sum(inference?.filter(call => call.purpose === "compaction") ?? null, inferenceTokens), sum(inference, inferenceTokens)),
    "compaction-retention-ratio": ratio(
      sum(applied, ({ data }) => count(data.postContextTokens)),
      sum(applied, ({ data }) => count(data.preContextTokens))
    ),
    "compaction-tokens-reclaimed": sum(applied, ({ data }) => (isCount(data.preContextTokens) && isCount(data.postContextTokens) ? Math.max(data.preContextTokens - data.postContextTokens, 0) : null)),
    "actions-per-compaction": ratio(actions?.length ?? null, applied?.length ?? null),
    "compaction-summary-tokens": sum(attempts, ({ data }) => count(data.summaryTokens)),
    "post-compaction-repetition-rate": windows.repetition,
    "compaction-latency": sum(attempts, ({ data }) => duration(data.durationMs)),
    "history-retrieval-count": history?.length ?? null,
    "history-retrieval-hit-rate": ratio(
      sum(history, ({ data }) => (data.status === "failed" ? 0 : isCount(data.matchCount) ? Number(data.matchCount > 0) : null)),
      history?.length ?? null
    ),
    "history-retrieval-failure-rate": ratio(
      sum(history, ({ data }) => Number(data.status === "failed")),
      history?.length ?? null
    ),
    "history-retrieval-tokens": sum(history, ({ data }) => count(data.returnedTokens)),
    "history-retrieval-overhead": historyOverhead(history, inference, inferenceInput),
    "history-retrieval-redundancy-rate": historical.redundancy,
    "history-retrieval-latency": sum(history, ({ data }) => duration(data.durationMs)),
    "history-retrieval-truncation-rate": ratio(
      sum(history, ({ data }) => (typeof data.truncated === "boolean" ? Number(data.truncated) : null)),
      history?.length ?? null
    ),
    "post-compaction-recall-rate": windows.recall,
    "history-retrieval-depth": historical.depth,
  };
}

module.exports = { analyzeContextMemory };
