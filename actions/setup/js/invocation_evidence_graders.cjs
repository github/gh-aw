// @ts-check
"use strict";

const { isDeepStrictEqual } = require("node:util");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} SessionLookups */
/** @typedef {import("./types/unified_session").UnifiedSession[number]} Event */
/** @typedef {Record<string, unknown>} Fields */

const TOOL_IDENTITY = ["toolName", "mcpServerName"];
const CHILD_IDENTITY = ["invocationId", "target", "agentName", "toolCallId"];
const RESULT_FIELDS = ["output", "result", "structuredContent", "fileEdits", "error"];
const TOOL_START = [...TOOL_IDENTITY, "input", "command"];
const TOOL_TERMINAL = [...RESULT_FIELDS, "exitCode", "success", "isError", "status"];

/** @param {unknown} id @returns {id is string} */
function nativeId(id) {
  return typeof id === "string" && id.trim().length > 0 && !id.includes("***") && !id.startsWith("legacy:");
}

/**
 * The lifecycle envelope identifies the *target*. data.agentId identifies the
 * caller; parentId on the envelope is an event-chain edge, not an agent edge.
 * @param {Event} event @param {boolean} child
 */
function identity(event, child) {
  const { data, provenance, agentId: envelope } = event;
  const kind = !child || data.invocationId != null ? "invocation" : envelope != null ? "target" : "dispatch";
  const id = child ? (data.invocationId ?? envelope ?? data.toolCallId) : data.toolCallId;
  const actor = child ? data.agentId : (data.agentId ?? envelope);
  const source = [provenance.path, provenance.startupAttemptId, provenance.attemptId, data.sessionId];
  const scope = [...source, actor, data.parentToolUseId, data.parentToolCallId];
  if (!nativeId(provenance.path) || !scope.every(part => part == null || nativeId(part))) return null;
  if (!child && envelope != null && envelope !== actor) return null;
  // Keep the producer's explicit null (root) distinct from an absent scope.
  const encode = parts => JSON.stringify(parts.map(part => (part === undefined ? false : part)));
  const key = nativeId(id) && (envelope == null || nativeId(envelope)) ? encode([...scope, kind, id]) : null;
  return { key, source: encode(source), target: child && nativeId(envelope) ? encode([...scope, "target", envelope]) : undefined, dispatch: child && nativeId(data.toolCallId) ? encode([...scope, "dispatch", data.toolCallId]) : undefined };
}

/** Repeated observations may fill omitted fields, never overwrite contradictions.
 * @param {Fields} seen @param {Fields} data @param {readonly string[]} fields
 */
function compatible(seen, data, fields) {
  let matches = true;
  for (const field of fields) {
    if (data[field] === undefined) continue;
    if (Object.hasOwn(seen, field)) matches &&= isDeepStrictEqual(seen[field], data[field]);
    else seen[field] = data[field];
  }
  return matches;
}

/** @param {Event} event */
function childOutcome(event) {
  const { cancelled, outcome } = event.data;
  if (cancelled !== undefined && typeof cancelled !== "boolean") return null;
  const expected = event.type === "subagent.failed" ? "failed" : cancelled === true || outcome === "cancelled" ? "cancelled" : "completed";
  if ((expected === "failed" && cancelled === true) || (expected === "cancelled" && cancelled === false) || (outcome !== undefined && outcome !== expected)) return null;
  return expected;
}

/**
 * Coverage is of distinct, identifiable native *starts only*. Neither an MCP
 * response nor an orphan completion creates a start. In particular do not use
 * lookups.toolCalls: its name/FIFO compatibility pairing is not ID evidence.
 * @param {SessionLookups} lookups @param {boolean} child
 */
function indexInvocations(lookups, child) {
  const diagnostics = {
    denominator: 0,
    numerator: 0,
    unidentifiedStarts: 0,
    unidentifiedTerminals: 0,
    orphanTerminals: 0,
    duplicateStarts: 0,
    duplicateTerminals: 0,
    conflictingStarts: 0,
    conflictingTerminals: 0,
    missingTerminals: 0,
    missingResults: 0,
    captureWarnings: 0,
  };
  /** @type {Map<string, {source: string, firstIndex: number, start: Fields, topology: Fields, terminal: Fields, startConflict: boolean, topologyConflict: boolean, terminalConflict: boolean, ended: boolean, covered: boolean}>} */
  const starts = new Map();
  // Some producers emit only the target instance on the terminal. It is an
  // alias only when exactly one observed invocation owns it in this scope.
  /** @type {Map<string, string|null>} */
  const targets = new Map();
  /** @type {Map<string, string|null>} */
  const dispatches = new Map();
  const paths = new Set();
  /** @param {Map<string,string|null>} aliases @param {string|undefined} alias @param {string|null} key */
  const claim = (aliases, alias, key) => {
    if (alias) aliases.set(alias, aliases.has(alias) && aliases.get(alias) !== key ? null : key);
  };
  const fields = child ? CHILD_IDENTITY : TOOL_IDENTITY;
  const native = type => lookups.eventsOfType(type).filter(event => event.provenance.phase === "agent" && event.provenance.component === "agent");
  for (const event of native(child ? "subagent.started" : "tool.execution_start")) {
    paths.add(event.provenance.path);
    const ids = identity(event, child);
    if (ids) claim(dispatches, ids.dispatch, ids.key);
    if (!ids?.key) {
      diagnostics.unidentifiedStarts++;
      continue;
    }
    let entry = starts.get(ids.key);
    if (!entry) {
      entry = { source: ids.source, firstIndex: event.provenance.index, start: {}, topology: {}, terminal: {}, startConflict: false, topologyConflict: false, terminalConflict: false, ended: false, covered: false };
      starts.set(ids.key, entry);
    } else {
      diagnostics.duplicateStarts++;
      if (ids.key === ids.dispatch && (!nativeId(event.id) || event.id !== entry.start.recordId)) entry.startConflict = true;
      entry.firstIndex = Math.min(entry.firstIndex, event.provenance.index);
    }
    const observed = { ...event.data, target: event.agentId };
    // A dispatch can fan out. Without a target or invocation ID a second
    // start can only be deduplicated by the same native start record ID.
    if (ids.key === ids.dispatch) entry.start.recordId = event.id;
    if (!compatible(entry.start, observed, child ? CHILD_IDENTITY : TOOL_START)) entry.startConflict = true;
    if (child && !compatible(entry.topology, observed, ["target", "spawnDepth", "parentId", "agentId", "parentToolUseId"])) entry.topologyConflict = true;
    claim(targets, ids.target, ids.key);
  }
  // If both an unqualified target start and separately identified invocations
  // claim that target, we cannot deduplicate the population objectively.
  for (const aliases of [targets, dispatches]) {
    for (const [alias, unique] of aliases) {
      const entry = starts.get(alias);
      if (entry && unique === null) entry.startConflict = true;
    }
  }
  for (const type of child ? ["subagent.completed", "subagent.failed"] : ["tool.execution_complete"]) {
    for (const event of native(type)) {
      paths.add(event.provenance.path);
      const ids = identity(event, child);
      if (!ids?.key) {
        diagnostics.unidentifiedTerminals++;
        continue;
      }
      let entry = starts.get(ids.key);
      if (!entry && ids.target) {
        const key = targets.get(ids.target);
        if (key === null && event.data.invocationId == null) {
          diagnostics.conflictingTerminals++;
          continue;
        }
        // Never replace an explicitly different invocation ID with an actor match.
        if (key && (event.data.invocationId == null || key === ids.target)) entry = starts.get(key);
      }
      if (!entry && ids.dispatch) {
        const key = dispatches.get(ids.dispatch);
        if (key === null && ids.key === ids.dispatch) {
          diagnostics.conflictingTerminals++;
          continue;
        }
        if (key && (ids.key === ids.dispatch || key === ids.dispatch)) entry = starts.get(key);
      }
      if (!entry || event.provenance.index < entry.firstIndex) {
        diagnostics.orphanTerminals++;
        continue;
      }
      if (entry.ended) diagnostics.duplicateTerminals++;
      entry.ended = true;
      /** @type {Fields} */
      const observed = { ...event.data, target: event.agentId };
      if (!compatible(entry.start, observed, fields)) entry.terminalConflict = true;
      if (child) {
        const outcome = childOutcome(event);
        // A later cancellation/cleanup can follow a recorded completion. Both
        // prove a terminal was observed; this metric does not classify success.
        if (!outcome) entry.terminalConflict = true;
        else entry.covered = true;
      } else {
        if (!compatible(entry.terminal, observed, TOOL_TERMINAL)) entry.terminalConflict = true;
        if (RESULT_FIELDS.some(field => observed[field] != null) || Number.isSafeInteger(observed.exitCode)) entry.covered = true;
      }
    }
  }
  diagnostics.denominator = starts.size;
  for (const entry of starts.values()) {
    if (entry.startConflict) diagnostics.conflictingStarts++;
    if (entry.terminalConflict) diagnostics.conflictingTerminals++;
    if (!entry.ended) diagnostics.missingTerminals++;
    else if (!entry.covered) diagnostics.missingResults++;
    if (entry.covered && !entry.startConflict && !entry.terminalConflict) diagnostics.numerator++;
  }
  return { starts, diagnostics, paths };
}

/** @param {ReturnType<typeof indexInvocations>["diagnostics"]} diagnostics @param {string|undefined} emptyReason */
function coverage(diagnostics, emptyReason) {
  const { denominator, numerator, conflictingStarts, conflictingTerminals, unidentifiedStarts, unidentifiedTerminals, orphanTerminals } = diagnostics;
  if (conflictingStarts || conflictingTerminals) return { value: null, diagnostics, message: "unavailable: conflicting invocation evidence" };
  if (!denominator) {
    const message = unidentifiedStarts || unidentifiedTerminals || orphanTerminals ? "unavailable: no identifiable native starts for the observed evidence" : (emptyReason ?? "not applicable: no native starts observed");
    return { value: null, diagnostics, message };
  }
  return { value: numerator / denominator, diagnostics, ...(diagnostics.captureWarnings ? { message: "partial capture: coverage of recorded identifiable native starts only" } : {}) };
}

/**
 * Depth is the producer's one-based spawnDepth, never a reconstructed tree.
 * Count direct launches, not names or maximum per-parent branching. An absent
 * parent is unknown; an explicit null parent relation signifies the root.
 * @param {ReturnType<typeof indexInvocations>} index @param {string|undefined} emptyMessage
 */
function topology({ starts, diagnostics }, emptyMessage) {
  let maxDepth = 0;
  let withDepth = 0;
  let direct = 0;
  let classified = 0;
  const parentsById = new Map();
  for (const entry of starts.values()) {
    for (const [kind, id] of [
      ["actor", entry.topology.target],
      ["launcher", entry.start.toolCallId],
    ]) {
      if (!nativeId(id)) continue;
      const key = JSON.stringify([entry.source, kind, id]);
      parentsById.set(key, parentsById.has(key) ? null : entry);
    }
  }
  for (const entry of starts.values()) {
    const { spawnDepth, parentId, agentId, parentToolUseId } = entry.topology;
    const hasDepth = typeof spawnDepth === "number" && Number.isSafeInteger(spawnDepth) && spawnDepth >= 1;
    const parents = [parentId, agentId].filter(id => id != null);
    const linked = [...parents.map(id => ["actor", id]), ["launcher", parentToolUseId]]
      .filter(([, id]) => nativeId(id))
      .map(([kind, id]) => parentsById.get(JSON.stringify([entry.source, kind, id])))
      .filter(parent => parent !== undefined);
    // A real parent is already running and is exactly one level shallower.
    // Strict source-local launch order on every observed edge rules out cycles.
    if (
      new Set(parents).size > 1 ||
      new Set(linked).size > 1 ||
      linked.some(parent => !parent || parent.firstIndex >= entry.firstIndex || (hasDepth && typeof parent.topology.spawnDepth === "number" && parent.topology.spawnDepth + 1 !== spawnDepth))
    )
      continue;
    const nested = nativeId(parentToolUseId) || linked.length > 0;
    const root = parentId === null || parentToolUseId === null;
    if (entry.topologyConflict || !parents.every(nativeId) || parents.some(id => id === entry.topology.target) || (nested && root) || (spawnDepth !== undefined && !hasDepth) || (hasDepth && (spawnDepth === 1 ? nested : root))) continue;
    if (hasDepth) {
      withDepth++;
      maxDepth = Math.max(maxDepth, spawnDepth);
    }
    if (hasDepth || nested || root) {
      classified++;
      if (hasDepth ? spawnDepth === 1 : root) direct++;
    }
  }
  const { denominator, unidentifiedStarts, conflictingStarts, captureWarnings } = diagnostics;
  const population = denominator > 0 && unidentifiedStarts === 0 && conflictingStarts === 0 && captureWarnings === 0;
  const measure = (value, classifiedStarts, message) => {
    const counts = { identifiedStarts: denominator, unidentifiedStarts, conflictingStarts, classifiedStarts, captureWarnings };
    if (population && classifiedStarts === denominator) return { value, diagnostics: counts };
    return { value: null, diagnostics: counts, message: captureWarnings ? "unavailable: incomplete native agent evidence" : denominator || unidentifiedStarts ? message : emptyMessage };
  };
  return {
    "recursion-depth": measure(maxDepth, withDepth, "unavailable: expected an explicit consistent spawnDepth for every distinct native launch"),
    "subagent-fanout": measure(direct, classified, "unavailable: expected an explicit consistent depth or parent relation for every distinct native launch"),
  };
}

/**
 * Compare the retained native source records to collector counts without assuming
 * source indexes are dense or globally unique across attempt scopes.
 * @param {SessionLookups} lookups
 * @param {Event[]} collections
 * @param {Set<string>} paths
 */
function inventoryMismatches(lookups, collections, paths) {
  let mismatches = 0;
  for (const { data } of collections) {
    if (!Array.isArray(data.sources)) {
      mismatches++;
      continue;
    }
    const expected = new Map();
    for (const source of data.sources) {
      if (source?.component !== "agent" || source.phase !== "agent") continue;
      const { path, events } = source;
      if (typeof path !== "string" || !path || !Number.isSafeInteger(events) || events < 0 || expected.has(path)) {
        mismatches++;
        continue;
      }
      expected.set(path, events);
      paths.add(path);
    }
    const actual = new Map([...expected.keys()].map(path => [path, new Set()]));
    for (const event of lookups.eventsOfSource("agent", "agent", paths)) {
      const { path, index, attemptId, startupAttemptId } = event.provenance;
      if (!expected.has(path)) {
        mismatches++;
        continue;
      }
      if (!Number.isSafeInteger(index) || index < 0) {
        mismatches++;
        continue;
      }
      const indexes = actual.get(path);
      if (!indexes) {
        mismatches++;
        continue;
      }
      indexes.add(JSON.stringify([attemptId ?? "", startupAttemptId ?? "", index]));
    }
    for (const [path, events] of expected) {
      if ((actual.get(path)?.size ?? 0) !== events) mismatches++;
    }
  }
  return mismatches;
}

/** @param {SessionLookups} lookups */
function analyzeInvocationEvidence(lookups) {
  const tools = indexInvocations(lookups, false);
  const children = indexInvocations(lookups, true);
  const nativePaths = new Set([...tools.paths, ...children.paths]);
  const collections = lookups.eventsOfType("session.collection").filter(e => e.provenance.component === "collector" && e.provenance.phase === "conclusion");
  for (const { data } of collections) {
    for (const source of Array.isArray(data.sources) ? data.sources : []) {
      if (source?.component === "agent" && source.phase === "agent" && typeof source.path === "string") nativePaths.add(source.path);
    }
  }
  const warnings =
    lookups
      .eventsOfType("session.collection_warning")
      .filter(e => (e.provenance.component === "agent" && e.provenance.phase === "agent") || (e.provenance.component === "collector" && e.provenance.phase === "conclusion" && nativePaths.has(e.data.path))).length +
    inventoryMismatches(lookups, collections, nativePaths);
  tools.diagnostics.captureWarnings = children.diagnostics.captureWarnings = warnings;
  let emptyReason;
  if (collections.some(e => Array.isArray(e.data.absentComponents) && e.data.absentComponents.includes("agent"))) {
    emptyReason = "unavailable: native agent source not collected";
  } else if (warnings) {
    emptyReason = "unavailable: incomplete native agent evidence";
  }
  const childCoverage = coverage(children.diagnostics, emptyReason);
  return { "tool-result-coverage": coverage(tools.diagnostics, emptyReason), "subagent-trace-coverage": childCoverage, ...topology(children, childCoverage.message) };
}

module.exports = { analyzeInvocationEvidence };
