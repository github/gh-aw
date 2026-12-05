// @ts-check

const { isTokenCount } = require("./agent_session.cjs");
const { isRecord, sourceInventoryIssue, stableStringify } = require("./grader_session.cjs");
const { MASK_REPLACEMENT } = require("./mask_value_matcher.cjs");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} Lookups */

const coverageKeys = /** @type {const} */ ["inference", "taskInference", "compaction", "history", "actions"];
const purposes = new Set(["task", "compaction", "auxiliary"]);

/** @param {unknown} value @returns {value is string} */
function contextIdentity(value) {
  return typeof value === "string" && value.length > 0 && value.trim() === value && !value.includes(MASK_REPLACEMENT);
}

/** @param {unknown} usage */
function contextTokens(usage) {
  const fields = isRecord(usage) ? usage : {};
  const overflow = fields.overflowedTokens;
  /** @param {string} key */
  const count = key => (typeof fields[key] === "number" && isTokenCount(fields[key]) && (overflow === undefined || (Array.isArray(overflow) && !overflow.includes(key))) ? fields[key] : null);
  const base = count("inputTokens");
  const read = count("cacheReadInputTokens");
  const write = count("cacheCreationInputTokens");
  const included = fields.inputTokensIncludeCache;
  /** @type {number|null} */
  let input = null;
  if (included === true || (included === undefined && read === 0 && write === 0)) input = base;
  else if (included === false && base !== null && read !== null && write !== null && isTokenCount(base + read + write)) input = base + read + write;
  return { base, input, output: count("outputTokens") };
}

/** @param {Lookups} lookups */
function collectContextEvidence(lookups) {
  const reports = lookups.eventsOfType("context.coverage").filter(({ provenance }) => provenance.component === "agent" && provenance.phase === "agent");
  const canonicalPaths = new Set(["agent-session.jsonl", "sandbox/agent/logs/pi-streaming.jsonl", "pi-streaming.jsonl"]);
  const sources = new Set(reports.map(({ provenance }) => provenance.path));
  const incompleteAgentSource = lookups.eventsOfType("session.collection_warning").some(event => typeof event.data.path === "string" && (sources.has(event.data.path) || canonicalPaths.has(event.data.path)));
  const incompleteInventory = reports.some(({ provenance }) => canonicalPaths.has(provenance.path)) && sourceInventoryIssue(lookups, "agent", "agent", canonicalPaths, lookups.eventsOfSource("agent", "agent", canonicalPaths)) !== null;
  const coverage = {
    inference: false,
    taskInference: false,
    compaction: false,
    history: false,
    actions: false,
  };
  for (const key of coverageKeys) {
    const values = reports.flatMap(({ data }) => (Object.hasOwn(data, key) ? [data[key]] : []));
    coverage[key] = !incompleteAgentSource && !incompleteInventory && values.length > 0 && values.every(value => value === true);
  }
  /** @type {Map<string, { fingerprint: string, row: Record<string, unknown> & { agentId: string, conversationId: string, callId: string, purpose: string, input: number|null, output: number|null, index: number|undefined }, conflicting?: boolean }>} */
  const calls = new Map();
  let invalid = false;
  let invalidTask = false;
  for (const event of lookups.eventsOfType("context.inference")) {
    if (event.provenance.component !== "agent" || event.provenance.phase !== "agent") continue;
    const { data } = event;
    const { agentId, conversationId, callId, purpose, status } = data;
    if (!contextIdentity(agentId) || !contextIdentity(conversationId) || !contextIdentity(callId) || typeof purpose !== "string" || !purposes.has(purpose) || (status !== "completed" && status !== "failed")) {
      invalid = true;
      if (purpose !== "compaction" && purpose !== "auxiliary") invalidTask = true;
      continue;
    }
    const key = stableStringify([agentId, conversationId, callId]);
    const { input, output } = contextTokens(data.usage);
    const row = { ...data, agentId, conversationId, callId, purpose, input, output, index: lookups.eventIndex(event) };
    const fingerprint = stableStringify(data);
    const previous = calls.get(key);
    if (!previous) calls.set(key, { fingerprint, row });
    else if (previous.fingerprint !== fingerprint) {
      previous.conflicting = true;
      invalid = true;
      if (purpose === "task" || previous.row.purpose === "task") invalidTask = true;
    }
  }
  const rows = Array.from(calls.values(), ({ row }) => row);
  const segmentTransitions = lookups
    .eventsOfType("session.compaction_end")
    .filter(event => event.provenance.component === "agent" && event.provenance.phase === "agent" && event.data.status === "success")
    .map(event => ({
      scope: contextIdentity(event.data.agentId) && contextIdentity(event.data.conversationId) ? stableStringify([event.data.agentId, event.data.conversationId]) : null,
      before: event.data.beforeSegmentId,
      after: event.data.afterSegmentId,
      index: lookups.eventIndex(event),
    }));
  return {
    coverage,
    sourceIncomplete: incompleteAgentSource || incompleteInventory,
    observedInferences: [...calls.values()].filter(entry => !entry.conflicting).map(({ row }) => row),
    inferences: coverage.inference && !invalid ? rows : null,
    taskInferences: (coverage.inference || coverage.taskInference) && !invalidTask ? rows.filter(row => row.purpose === "task") : null,
    segmentTransitions,
  };
}

const CONTEXT_EFFICIENCY_IDS = ["peak-context-tokens", "mean-context-tokens", "p95-context-tokens", "total-conversation-tokens", "context-depth-work", "output-weighted-context-depth", "context-window-utilization", "context-growth-rate"];
const OBSERVED_EFFICIENCY_IDS = CONTEXT_EFFICIENCY_IDS.filter(id => id !== "total-conversation-tokens" && id !== "context-growth-rate");

/** @param {number|null} value @param {number} sampleSize @param {"lower-bound"|"sample-statistic"} interpretation */
function observedMeasurement(value, sampleSize, interpretation) {
  return {
    value: sampleSize > 0 ? value : null,
    evidence: { mode: /** @type {const} */ "observed", interpretation, sampleSize },
    ...(sampleSize === 0 ? { message: "No usable observations were recorded." } : value === null ? { message: "The observed statistic is undefined or exceeds numeric precision." } : {}),
  };
}

/** @param {number|null} value @param {string} reason */
function measured(value, reason) {
  return value === null ? { value: null, message: reason } : value;
}

/** @param {ReturnType<typeof collectContextEvidence>} evidence @param {boolean} [observed] */
function analyzeContextEfficiency({ inferences, taskInferences, observedInferences, sourceIncomplete, segmentTransitions = [] }, observed = false) {
  if (observed && sourceIncomplete) {
    inferences = null;
    taskInferences = null;
    observedInferences = [];
  }
  if (observed) inferences = observedInferences;
  const inputs = [];
  let finals = 0;
  let capacities = 0;
  let workCalls = 0;
  let allInputs = !!inferences?.length;
  let allFinals = allInputs;
  let allCapacities = allInputs;
  let exactWork = inferences !== null;
  let sumInputs = 0n;
  let peak = 0;
  let work = 0n;
  let totalOutput = 0n;
  let utilization = 0;
  for (const { contextWindowTokens, input, output } of inferences ?? []) {
    const final = finalTokens(input, output);
    if (input === null) allInputs = false;
    else {
      sumInputs += BigInt(input);
      inputs.push(input);
    }
    if (final === null) allFinals = false;
    else {
      finals++;
      peak = Math.max(peak, final);
    }
    if (input !== null && output !== null) {
      workCalls++;
      const generated = BigInt(output);
      work += BigInt(input) * generated + (generated * (generated - 1n)) / 2n;
      totalOutput += generated;
    } else exactWork = false;
    if (final === null || typeof contextWindowTokens !== "number" || !isTokenCount(contextWindowTokens) || contextWindowTokens === 0) allCapacities = false;
    else {
      capacities++;
      utilization = Math.max(utilization, final / contextWindowTokens);
    }
  }
  if (observed) {
    inputs.sort((a, b) => a - b);
    return {
      "peak-context-tokens": observedMeasurement(peak, finals, "lower-bound"),
      "mean-context-tokens": observedMeasurement(inputs.length ? Number(sumInputs) / inputs.length : null, inputs.length, "sample-statistic"),
      "p95-context-tokens": observedMeasurement(inputs[Math.ceil(0.95 * inputs.length) - 1] ?? null, inputs.length, "sample-statistic"),
      "context-depth-work": observedMeasurement(work <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(work) : null, workCalls, "lower-bound"),
      "output-weighted-context-depth": observedMeasurement(totalOutput > 0n ? Number(work) / Number(totalOutput) : null, workCalls, "sample-statistic"),
      "context-window-utilization": observedMeasurement(utilization, capacities, "lower-bound"),
    };
  }

  const lastBySegment = new Map();
  const segmentByConversation = new Map();
  let allSegments = taskInferences !== null;
  let allGrowthInputs = allSegments;
  let growth = 0n;
  let transitions = 0;
  const currentSegments = new Map();
  /** @type {Array<{kind: "inference" | "compaction", scope: string | null, segment?: unknown, before?: unknown, after?: unknown, index: number | undefined}>} */
  const segmentTimeline = [
    ...(taskInferences ?? []).map(row => /** @type {const} */ ({ kind: "inference", scope: stableStringify([row.agentId, row.conversationId]), segment: row.segmentId, index: row.index })),
    ...segmentTransitions.map(row => /** @type {const} */ ({ kind: "compaction", ...row })),
  ];
  for (const item of segmentTimeline.sort((a, b) => (a.index ?? Infinity) - (b.index ?? Infinity))) {
    if (!Number.isSafeInteger(item.index) || item.scope === null) {
      allSegments = false;
      continue;
    }
    const current = currentSegments.get(item.scope);
    if (item.kind === "inference") {
      if (!contextIdentity(item.segment)) {
        allSegments = false;
        continue;
      }
      if (current === undefined) currentSegments.set(item.scope, item.segment);
      else if (current !== item.segment) allSegments = false;
    } else if (!contextIdentity(item.before) || !contextIdentity(item.after) || item.before === item.after || (current !== undefined && current !== item.before)) {
      allSegments = false;
    } else currentSegments.set(item.scope, item.after);
  }
  for (const { agentId, conversationId, segmentId, input, output } of taskInferences ?? []) {
    if (input === null) allGrowthInputs = false;
    if (!contextIdentity(segmentId)) allSegments = false;
    else {
      const scope = stableStringify([agentId, conversationId]);
      const key = stableStringify([scope, segmentId]);
      const previous = lastBySegment.get(key);
      if (previous && segmentByConversation.get(scope) !== segmentId) allSegments = false;
      segmentByConversation.set(scope, segmentId);
      if (previous && previous.input !== null && input !== null) {
        growth += BigInt(input) - BigInt(previous.input);
        transitions++;
      }
      lastBySegment.set(key, { final: finalTokens(input, output), input });
    }
  }
  let segmentTokens = 0n;
  let segmentFinals = true;
  for (const { final } of lastBySegment.values()) {
    if (final === null) segmentFinals = false;
    else segmentTokens += BigInt(final);
  }
  const coverageReason = !inferences ? "Complete, nonconflicting inference telemetry is unavailable." : !inferences.length ? "No inference calls were recorded." : null;
  const inputsReason = coverageReason ?? "Actual cached-inclusive input tokens are unavailable for one or more calls.";
  const callsReason = coverageReason ?? "Actual input or output tokens are unavailable for one or more calls.";
  const segmentsReason = "Explicit context segment boundaries or final segment token counts are unavailable.";
  if (allInputs) inputs.sort((a, b) => a - b);
  return {
    "peak-context-tokens": measured(allFinals ? peak : null, callsReason),
    "mean-context-tokens": measured(allInputs ? Number(sumInputs) / inputs.length : null, inputsReason),
    "p95-context-tokens": measured(allInputs ? inputs[Math.ceil(0.95 * inputs.length) - 1] : null, inputsReason),
    "total-conversation-tokens": measured(allSegments && segmentFinals && segmentTokens <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(segmentTokens) : null, segmentsReason),
    "context-depth-work": measured(exactWork && work <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(work) : null, exactWork ? "The integer work total exceeds safe JSON numeric precision." : callsReason),
    "output-weighted-context-depth": measured(exactWork && totalOutput > 0n ? Number(work) / Number(totalOutput) : null, exactWork ? "No output tokens were generated." : callsReason),
    "context-window-utilization": measured(allCapacities ? utilization : null, coverageReason ?? "Actual context size or effective model capacity is unavailable for one or more calls."),
    "context-growth-rate": measured(allSegments && allGrowthInputs && transitions > 0 ? Number(growth) / transitions : null, "Comparable consecutive task calls within explicit context segments are unavailable."),
  };
}

/** @param {number|null} input @param {number|null} output */
function finalTokens(input, output) {
  return input !== null && output !== null && isTokenCount(input + output) ? input + output : null;
}

module.exports = { CONTEXT_EFFICIENCY_IDS, OBSERVED_EFFICIENCY_IDS, analyzeContextEfficiency, collectContextEvidence, contextIdentity, contextTokens, observedMeasurement, finalTokens };
