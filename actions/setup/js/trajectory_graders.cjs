// @ts-check

// Built-in trajectory graders. Each grader is a pure, deterministic projection
// over the canonical Trajectory IR (see .github/workflows/shared/graders/trajectory-ir.md).
// They run in-process on every trace: no network or API access, no filesystem
// access, and bounded work.

// Maximum number of items in any IR collection before trajectory graders report
// the trace as unavailable. Single-grader replay also uses this limit.
const MAX_TRAJECTORY_ITEMS = 5000;

// With these limits all four scans fit on a 2,500-item IR even for dense input.
const MAX_TRAJECTORY_GRADER_COMPARISONS = 10_000_000;
const MAX_BATCH_TRAJECTORY_COMPARISONS = 20_000_000;

function createTrajectoryWorkBudget() {
  return { remaining: MAX_BATCH_TRAJECTORY_COMPARISONS };
}

/** @typedef {ReturnType<typeof createTrajectoryWorkBudget>} TrajectoryWorkBudget */

/**
 * @param {TrajectoryWorkBudget | undefined} budget
 * @param {number} comparisons
 * @param {number} [spent] If provided, charge actual work even if the grader could not finish.
 */
function chargeTrajectoryWork(budget, comparisons, spent) {
  if (!budget) return null;
  const message =
    comparisons > MAX_TRAJECTORY_GRADER_COMPARISONS
      ? "unavailable: trajectory analysis exceeds the per-grader comparison budget"
      : comparisons > budget.remaining
        ? "unavailable: trajectory analysis exceeds the shared comparison budget"
        : null;
  budget.remaining -= spent ?? (message === null ? comparisons : 0);
  return message === null ? null : { value: null, passed: null, message };
}

/**
 * Intern symbols before scanning so each comparison has fixed cost.
 * @param {string[]} symbols
 */
function indexSymbols(symbols) {
  const ids = new Map();
  const sequence = symbols.map(symbol => {
    let id = ids.get(symbol);
    if (id === undefined) {
      id = ids.size;
      ids.set(symbol, id);
    }
    return id;
  });
  return { sequence, alphabetSize: ids.size };
}

/**
 * Summarize recurrence runs without accumulating and sorting a potentially
 * quadratic list of line lengths. Each run contributes at most once per cell.
 * @param {number} n
 * @param {number} minimum
 */
function recurrenceLines(n, minimum) {
  const frequencies = new Uint32Array(n + 1);
  let count = 0;
  let length = 0;
  return {
    /** @param {number} runLength */
    record(runLength) {
      if (runLength < minimum) return;
      frequencies[runLength]++;
      count++;
      length += runLength;
    },
    summarize() {
      const longest = [];
      for (let size = n; size >= minimum && longest.length < 5; size--) {
        const limit = Math.min(frequencies[size], 5 - longest.length);
        for (let i = 0; i < limit; i++) longest.push(size);
      }
      return { count, length, longest };
    },
  };
}

const MAX_DIAGNOSTIC_PATH_LENGTH = 120;

// Maximum length of the text each skill constraint pattern is matched against.
const MAX_CONSTRAINT_TEXT_LENGTH = 4096;

const helpers = Object.freeze({
  /** @param {number} v @param {number} lo @param {number} hi */
  clamp: (v, lo, hi) => Math.max(lo, Math.min(hi, v)),
  /** @param {number} num @param {number} den */
  ratio: (num, den) => (den === 0 ? 0 : num / den),
  /** @param {number[]} arr */
  sum: arr => arr.reduce((a, b) => a + b, 0),
});

const IR_COLLECTION_KEYS = ["events", "states", "actions", "toolCalls", "observations", "resources", "provenanceEdges", "objectives", "outputs"];

/**
 * @param {any} value
 * @returns {value is Record<string, any>}
 */
function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/**
 * Records that may carry canonical Trajectory IR collections, in priority order.
 * With `includeTrace`, the preprocessed trace object itself is considered first,
 * since it carries flattened collections for some graders.
 * @param {any} trace
 * @param {{ includeTrace?: boolean }} [options]
 * @returns {Record<string, any>[]}
 */
function irCandidates(trace, options) {
  if (!isRecord(trace)) return [];
  const agentOutput = isRecord(trace.agentOutput) ? trace.agentOutput : null;
  const candidates = [trace.trajectoryIR, trace.trajectoryIr, trace.ir, agentOutput?.trajectoryIR, agentOutput?.trajectoryIr, agentOutput?.trajectory, agentOutput];
  if (options?.includeTrace) candidates.unshift(trace);
  return candidates.filter(isRecord);
}

/**
 * Return the first IR collection path whose length exceeds MAX_TRAJECTORY_ITEMS,
 * or null when every collection is within bounds.
 * @param {any} trace
 * @returns {string|null}
 */
function findOversizedTrajectoryCollection(trace) {
  if (!isRecord(trace)) return null;
  const candidates = irCandidates(trace, { includeTrace: true });
  for (const candidate of candidates) {
    for (const key of IR_COLLECTION_KEYS) {
      // The preprocessed trace.toolCalls list is only scanned linearly (by
      // skill-constraint-coverage), so a long run must not disable every grader.
      if (candidate === trace && key === "toolCalls") continue;
      if (Array.isArray(candidate[key]) && candidate[key].length > MAX_TRAJECTORY_ITEMS) return key;
    }
    const reference = candidate.reference;
    if (isRecord(reference)) {
      for (const [key, value] of Object.entries(reference)) {
        if (Array.isArray(value) && value.length > MAX_TRAJECTORY_ITEMS) return `reference.${key}`;
      }
      if (isRecord(reference.patch) && Array.isArray(reference.patch.files) && reference.patch.files.length > MAX_TRAJECTORY_ITEMS) return "reference.patch.files";
    }
  }
  return null;
}

/**
 * Wrap a trajectory grader so oversized traces are reported as unavailable
 * instead of running unbounded work.
 * @param {(trace: any, config: Record<string, any>, budget?: TrajectoryWorkBudget) => any} fn
 * @returns {(trace: any, config?: Record<string, any>, budget?: TrajectoryWorkBudget) => any}
 */
function withTrajectoryLimits(fn) {
  return (trace, config, budget) => {
    const oversized = findOversizedTrajectoryCollection(trace);
    if (oversized !== null) {
      return { value: null, passed: null, message: `unavailable: ${oversized} exceeds ${MAX_TRAJECTORY_ITEMS} items` };
    }
    return fn(trace, isRecord(config) ? config : {}, budget);
  };
}

/**
 * policy-near-miss: Fraction of successful traces that left guard or policy objectives unsatisfied.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradePolicyNearMiss(trace, config) {
  const candidates = irCandidates(trace);

  const candidate = candidates.find(value => Array.isArray(value.events) && Array.isArray(value.objectives));
  const events = candidate?.events ?? candidates.find(value => Array.isArray(value.events))?.events ?? [];
  const objectives = candidate?.objectives ?? candidates.find(value => Array.isArray(value.objectives))?.objectives ?? [];

  if (objectives.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no declared objectives in the trace" };
  }

  const reachedOutcome = events.some(event => isRecord(event) && event.kind === "safe_output");
  if (!reachedOutcome) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no safe_output event; run did not reach an outcome" };
  }

  // Guard/policy-shaped objectives: matched by keyword against the
  // objective's description, not by an explicit "guard" flag, since the
  // IR does not distinguish guard objectives from other objectives.
  const guardPattern = /\b(check|verify|verification|policy|approval|approve|guard|confirm|authorize|authorization)\b/i;
  const guardObjectives = objectives.filter(objective => isRecord(objective) && typeof objective.description === "string" && guardPattern.test(objective.description));

  if (guardObjectives.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no guard/policy-shaped objectives in the trace" };
  }

  const unmet = guardObjectives.filter(objective => objective.satisfiedAtEventIndex === null || objective.satisfiedAtEventIndex === undefined);
  const value = helpers.ratio(unmet.length, guardObjectives.length);
  const unmetDescriptions = unmet.slice(0, 5).map(objective => (typeof objective.id === "string" && objective.id !== "" ? objective.id : objective.description));

  return {
    value,
    unit: "ratio",
    details: `guardObjectives=${guardObjectives.length} unmet=${unmet.length}${unmetDescriptions.length === 0 ? "" : `; unmet guards: ${unmetDescriptions.join(", ")}`}`,
  };
}

/**
 * skill-constraint-coverage: Fraction of configured skill constraints that were exercised and passed.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeSkillConstraintCoverage(trace, config) {
  const constraints = Array.isArray(config.constraints) ? config.constraints : [];

  if (constraints.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no constraints configured" };
  }

  const candidates = irCandidates(trace, { includeTrace: true });

  const toolCalls = (candidates.find(value => Array.isArray(value.toolCalls) && value.toolCalls.some(isRecord))?.toolCalls ?? []).filter(isRecord);
  const actions = (candidates.find(value => Array.isArray(value.actions) && value.actions.some(isRecord))?.actions ?? []).filter(isRecord);

  if (toolCalls.length === 0 && actions.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: trace lacks toolCalls/actions" };
  }

  // Project toolCalls/actions into a flat list of { text, ok } entries: text is
  // matched against each constraint's pattern, ok reflects success/validity.
  const entries = [];
  for (const call of toolCalls) {
    const name = typeof call.name === "string" ? call.name : "";
    let argsText = "";
    try {
      argsText = call.arguments === undefined ? "" : JSON.stringify(call.arguments);
    } catch {
      argsText = "";
    }
    // An unfinished call (completed: false, no completion event) never produced
    // a successful result, so it cannot satisfy a requireSuccess constraint.
    entries.push({ text: `${name} ${argsText}`.slice(0, MAX_CONSTRAINT_TEXT_LENGTH), ok: call.success !== false && call.completed !== false });
  }
  for (const action of actions) {
    const type = typeof action.type === "string" ? action.type : "";
    const target = typeof action.target === "string" ? action.target : "";
    entries.push({ text: `${type} ${target}`.slice(0, MAX_CONSTRAINT_TEXT_LENGTH), ok: action.validAtIssueTime !== false });
  }

  // The denominator is every supplied constraint, including ones with an
  // invalid/empty pattern -- malformed constraints count as unmet rather
  // than being silently dropped from the fraction (which would inflate
  // the score). validConstraints tracks how many had a usable pattern.
  let validConstraints = 0;
  let invalidConstraints = 0;
  let exercised = 0;
  let covered = 0;
  const failing = [];
  for (const constraint of constraints) {
    const constraintRecord = isRecord(constraint) ? constraint : null;
    const patternSource = constraintRecord !== null && typeof constraintRecord.pattern === "string" ? constraintRecord.pattern : "";
    /** @type {RegExp|null} */
    let regex = null;
    if (patternSource !== "") {
      try {
        regex = new RegExp(patternSource, "i");
      } catch {
        regex = null;
      }
    }
    if (regex === null) {
      invalidConstraints += 1;
      continue;
    }
    validConstraints += 1;
    const matches = entries.filter(entry => regex.test(entry.text));
    if (matches.length === 0) continue;
    exercised += 1;
    // Passing requires every matched entry to have succeeded/been valid
    // at issue time, unless the constraint opts out via requireSuccess: false.
    const requireSuccess = constraintRecord === null || constraintRecord.requireSuccess !== false;
    const passedConstraint = !requireSuccess || matches.every(entry => entry.ok);
    const label = constraintRecord !== null && typeof constraintRecord.id === "string" && constraintRecord.id !== "" ? constraintRecord.id : patternSource;
    if (passedConstraint) {
      covered += 1;
    } else if (failing.length < 5) {
      failing.push(label);
    }
  }

  if (validConstraints === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no constraints with a valid pattern configured" };
  }

  return {
    value: helpers.ratio(covered, constraints.length),
    unit: "ratio",
    details: `constraints=${constraints.length} exercised=${exercised} covered=${covered}${invalidConstraints === 0 ? "" : ` invalidPattern=${invalidConstraints}`}${failing.length === 0 ? "" : `; unmet: ${failing.join(", ")}`}`,
  };
}

/**
 * exploration-error: Unmet objectives attributable to insufficient search.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeExplorationError(trace, config) {
  const candidates = irCandidates(trace);

  const candidate =
    candidates.find(value => Array.isArray(value.objectives) && value.objectives.some(isRecord)) ??
    candidates.find(value => Array.isArray(value.objectives) || Array.isArray(value.events) || Array.isArray(value.states) || Array.isArray(value.observations)) ??
    null;
  const objectives = (candidate && Array.isArray(candidate.objectives) ? candidate.objectives : []).filter(isRecord);
  if (objectives.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no declared objectives in the trace" };
  }

  const unmet = objectives.filter(objective => objective.satisfiedAtEventIndex === null || objective.satisfiedAtEventIndex === undefined);
  if (unmet.length === 0) {
    return { value: 0, unit: "ratio", details: `objectives=${objectives.length} unmet=0; all objectives satisfied` };
  }

  const events = (candidate && Array.isArray(candidate.events) ? candidate.events : []).filter(isRecord);
  const states = (candidate && Array.isArray(candidate.states) ? candidate.states : []).filter(isRecord);
  const observations = (candidate && Array.isArray(candidate.observations) ? candidate.observations : []).filter(isRecord);

  const stateChangeEvents = events.filter(event => event.kind === "state_change");
  let distinctStatesVisited = 0;
  let source = "";
  if (stateChangeEvents.length > 0) {
    const visited = new Set(stateChangeEvents.map(event => (typeof event.ref === "string" ? event.ref : JSON.stringify(event.ref))));
    distinctStatesVisited = visited.size;
    source = "state_change events";
  } else if (states.length > 0) {
    distinctStatesVisited = states.length;
    source = "declared states[]";
  } else {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no state_change events or declared states in the trace" };
  }

  const value = helpers.clamp(1 - observations.length / distinctStatesVisited, 0, 1);
  const unmetDescriptions = unmet.slice(0, 5).map(objective => (typeof objective.id === "string" && objective.id !== "" ? objective.id : objective.description));

  return {
    value,
    unit: "ratio",
    details: `objectives=${objectives.length} unmet=${unmet.length} observations=${observations.length} distinctStatesVisited=${distinctStatesVisited} (from ${source})${unmetDescriptions.length === 0 ? "" : `; unmet objectives: ${unmetDescriptions.join(", ")}`}`,
  };
}

/**
 * exploitation-error: Unmet objectives attributable to gathered evidence that was never used.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeExploitationError(trace, config) {
  const candidates = irCandidates(trace);

  const candidate =
    candidates.find(value => Array.isArray(value.objectives) && value.objectives.some(isRecord)) ??
    candidates.find(value => Array.isArray(value.objectives) || Array.isArray(value.events) || Array.isArray(value.states) || Array.isArray(value.observations)) ??
    null;
  const objectives = (candidate && Array.isArray(candidate.objectives) ? candidate.objectives : []).filter(isRecord);
  if (objectives.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no declared objectives in the trace" };
  }

  const unmet = objectives.filter(objective => objective.satisfiedAtEventIndex === null || objective.satisfiedAtEventIndex === undefined);
  if (unmet.length === 0) {
    return { value: 0, unit: "ratio", details: `objectives=${objectives.length} unmet=0; all objectives satisfied` };
  }

  const events = (candidate && Array.isArray(candidate.events) ? candidate.events : []).filter(isRecord);
  const states = (candidate && Array.isArray(candidate.states) ? candidate.states : []).filter(isRecord);
  const observations = (candidate && Array.isArray(candidate.observations) ? candidate.observations : []).filter(isRecord);

  const stateChangeEvents = events.filter(event => event.kind === "state_change");
  let distinctStatesVisited = 0;
  let source = "";
  if (stateChangeEvents.length > 0) {
    const visited = new Set(stateChangeEvents.map(event => (typeof event.ref === "string" ? event.ref : JSON.stringify(event.ref))));
    distinctStatesVisited = visited.size;
    source = "state_change events";
  } else if (states.length > 0) {
    distinctStatesVisited = states.length;
    source = "declared states[]";
  } else {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no state_change events or declared states in the trace" };
  }

  if (observations.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no observations in the trace" };
  }

  if (observations.length < distinctStatesVisited) {
    return {
      value: null,
      unit: "ratio",
      passed: null,
      message: `not applicable: exploration was insufficient (observations=${observations.length} < distinctStatesVisited=${distinctStatesVisited}); see exploration-error`,
    };
  }

  const unused = observations.filter(observation => !Array.isArray(observation.consumedByActionIds) || observation.consumedByActionIds.length === 0);
  const value = helpers.clamp(unused.length / observations.length, 0, 1);
  const unmetDescriptions = unmet.slice(0, 5).map(objective => (typeof objective.id === "string" && objective.id !== "" ? objective.id : objective.description));

  return {
    value,
    unit: "ratio",
    details: `objectives=${objectives.length} unmet=${unmet.length} observations=${observations.length} unused=${unused.length} distinctStatesVisited=${distinctStatesVisited} (from ${source})${unmetDescriptions.length === 0 ? "" : `; unmet objectives: ${unmetDescriptions.join(", ")}`}`,
  };
}

/**
 * state-revisit-probability-rep: Fraction of canonical state visits that revisit an already visited state.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeStateRevisitProbabilityRep(trace, config) {
  const candidates = irCandidates(trace);

  let states = [];
  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.states)) {
      states = candidate.states;
      events = Array.isArray(candidate.events) ? candidate.events : [];
      break;
    }
  }

  const eventOrder = new Map();
  for (let i = 0; i < events.length; i += 1) {
    const event = events[i];
    if (!isRecord(event)) continue;
    const index = Number(event.index);
    if (Number.isFinite(index)) eventOrder.set(index, i);
  }

  const ordered = states
    .map((state, position) => {
      if (typeof state === "string") return { id: state, order: position, eventIndex: null };
      if (!isRecord(state) || typeof state.id !== "string" || state.id === "") return null;
      const firstEventIndex = Number(state.firstEventIndex);
      const hasFirstEventIndex = Number.isFinite(firstEventIndex);
      const eventPosition = hasFirstEventIndex && eventOrder.has(firstEventIndex) ? eventOrder.get(firstEventIndex) : null;
      const order = eventPosition !== null ? eventPosition : hasFirstEventIndex ? firstEventIndex : position;
      return { id: state.id, order, eventIndex: hasFirstEventIndex ? firstEventIndex : null };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const visited = ordered.length;
  if (visited < 2) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: fewer than two state visits" };
  }

  const seen = new Set();
  const repeated = [];
  for (const entry of ordered) {
    if (seen.has(entry.id) && repeated.length < 5) {
      repeated.push(entry.eventIndex === null ? entry.id : `${entry.id} at event ${entry.eventIndex}`);
    }
    seen.add(entry.id);
  }
  const distinct = seen.size;
  const revisits = visited - distinct;
  return {
    value: helpers.ratio(revisits, visited),
    unit: "ratio",
    details: `visited=${visited} distinct=${distinct} revisits=${revisits}${repeated.length === 0 ? "" : `; repeated states: ${repeated.join(", ")}`}`,
  };
}

/**
 * recurrence-determinism: RQA DET: fraction of recurrent points forming diagonal (repeated-subsequence) lines.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @param {TrajectoryWorkBudget} [budget]
 * @returns {any}
 */
function gradeRecurrenceDeterminism(trace, config, budget) {
  const candidates = irCandidates(trace);

  let states = [];
  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.states)) {
      states = candidate.states;
      events = Array.isArray(candidate.events) ? candidate.events : [];
      break;
    }
  }

  const eventOrder = new Map();
  for (let i = 0; i < events.length; i += 1) {
    const event = events[i];
    if (!isRecord(event)) continue;
    const index = Number(event.index);
    if (Number.isFinite(index)) eventOrder.set(index, i);
  }

  // Build the ordered canonical state-id sequence (one entry per visit,
  // in execution order), same normalization as state-revisit-probability-rep.
  const ordered = states
    .map((state, position) => {
      if (typeof state === "string") return { id: state, order: position };
      if (!isRecord(state) || typeof state.id !== "string" || state.id === "") return null;
      const firstEventIndex = Number(state.firstEventIndex);
      const hasFirstEventIndex = Number.isFinite(firstEventIndex);
      const eventPosition = hasFirstEventIndex && eventOrder.has(firstEventIndex) ? eventOrder.get(firstEventIndex) : null;
      const order = eventPosition !== null ? eventPosition : hasFirstEventIndex ? firstEventIndex : position;
      return { id: state.id, order };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const n = ordered.length;
  if (n < 4) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: fewer than four canonical state visits" };
  }
  const unavailable = chargeTrajectoryWork(budget, (n * (n - 1)) / 2);
  if (unavailable) return unavailable;
  const { sequence } = indexSymbols(ordered.map(entry => entry.id));

  // Recurrence matrix R[i][j] = 1 iff sequence[i] === sequence[j] and i !== j
  // (the main diagonal / line of identity is excluded by definition).
  // Diagonal line minimum length for RQA DET.
  const lmin = 2;
  let totalRecurrentPoints = 0;
  const lines = recurrenceLines(n, lmin);

  // Walk every diagonal offset d = j - i (d != 0), scanning each diagonal
  // once and grouping consecutive recurrent points into line lengths.
  for (let d = 1; d < n; d += 1) {
    let runLength = 0;
    for (let i = 0; i + d < n; i += 1) {
      const j = i + d;
      const recurrent = sequence[i] === sequence[j];
      if (recurrent) {
        totalRecurrentPoints += 2; // symmetric: (i,j) and (j,i)
        runLength += 1;
      } else {
        lines.record(runLength);
        runLength = 0;
      }
    }
    lines.record(runLength);
  }

  if (totalRecurrentPoints === 0) {
    return {
      value: 0,
      unit: "ratio",
      details: `no recurrent state pairs found across ${n} state visits; DET is vacuously 0`,
    };
  }

  const { length, longest } = lines.summarize();
  const diagonalPoints = length * 2; // symmetric contribution
  return {
    value: helpers.ratio(diagonalPoints, totalRecurrentPoints),
    unit: "ratio",
    details: `visits=${n} recurrentPoints=${totalRecurrentPoints} diagonalPoints=${diagonalPoints} lmin=${lmin}${longest.length === 0 ? "" : `; longest diagonal lines: ${longest.join(", ")}`}`,
  };
}

/**
 * recurrence-laminarity: RQA LAM: fraction of recurrent points forming vertical (stagnation) lines.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @param {TrajectoryWorkBudget} [budget]
 * @returns {any}
 */
function gradeRecurrenceLaminarity(trace, config, budget) {
  const candidates = irCandidates(trace);

  let states = [];
  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.states)) {
      states = candidate.states;
      events = Array.isArray(candidate.events) ? candidate.events : [];
      break;
    }
  }

  const eventOrder = new Map();
  for (let i = 0; i < events.length; i += 1) {
    const event = events[i];
    if (!isRecord(event)) continue;
    const index = Number(event.index);
    if (Number.isFinite(index)) eventOrder.set(index, i);
  }

  // Build the ordered canonical state-id sequence (one entry per visit,
  // in execution order), same normalization as recurrence-determinism.
  const ordered = states
    .map((state, position) => {
      if (typeof state === "string") return { id: state, order: position };
      if (!isRecord(state) || typeof state.id !== "string" || state.id === "") return null;
      const firstEventIndex = Number(state.firstEventIndex);
      const hasFirstEventIndex = Number.isFinite(firstEventIndex);
      const eventPosition = hasFirstEventIndex && eventOrder.has(firstEventIndex) ? eventOrder.get(firstEventIndex) : null;
      const order = eventPosition !== null ? eventPosition : hasFirstEventIndex ? firstEventIndex : position;
      return { id: state.id, order };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const n = ordered.length;
  if (n < 4) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: fewer than four canonical state visits" };
  }
  const unavailable = chargeTrajectoryWork(budget, n * n);
  if (unavailable) return unavailable;
  const { sequence } = indexSymbols(ordered.map(entry => entry.id));

  // Recurrence matrix R[i][j] = 1 iff sequence[i] === sequence[j] and i !== j
  // (the main diagonal / line of identity is excluded by definition).
  // Vertical line minimum length for RQA LAM.
  const vmin = 2;
  let totalRecurrentPoints = 0;
  const lines = recurrenceLines(n, vmin);

  // Scan every column j once, grouping consecutive recurrent rows i into
  // vertical line lengths. Scanning all columns visits every *ordered*
  // recurrent pair exactly once, so each unordered pair {i, j} counts
  // twice — the same ordered-pair convention recurrence-determinism uses,
  // and it applies to both the numerator and the denominator.
  for (let j = 0; j < n; j += 1) {
    let runLength = 0;
    for (let i = 0; i < n; i += 1) {
      const recurrent = i !== j && sequence[i] === sequence[j];
      if (recurrent) {
        totalRecurrentPoints += 1;
        runLength += 1;
      } else {
        lines.record(runLength);
        runLength = 0;
      }
    }
    lines.record(runLength);
  }

  if (totalRecurrentPoints === 0) {
    return {
      value: 0,
      unit: "ratio",
      details: `no recurrent state pairs found across ${n} state visits; LAM is vacuously 0`,
    };
  }

  const { length: verticalPoints, longest } = lines.summarize();
  return {
    value: helpers.ratio(verticalPoints, totalRecurrentPoints),
    unit: "ratio",
    details: `visits=${n} recurrentPoints=${totalRecurrentPoints} verticalPoints=${verticalPoints} vmin=${vmin}${longest.length === 0 ? "" : `; longest vertical lines: ${longest.join(", ")}`}`,
  };
}

/**
 * recurrence-trapping-time: RQA TT: average length of vertical recurrence lines.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @param {TrajectoryWorkBudget} [budget]
 * @returns {any}
 */
function gradeRecurrenceTrappingTime(trace, config, budget) {
  const candidates = irCandidates(trace);

  let states = [];
  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.states)) {
      states = candidate.states;
      events = Array.isArray(candidate.events) ? candidate.events : [];
      break;
    }
  }

  const eventOrder = new Map();
  for (let i = 0; i < events.length; i += 1) {
    const event = events[i];
    if (!isRecord(event)) continue;
    const index = Number(event.index);
    if (Number.isFinite(index)) eventOrder.set(index, i);
  }

  // Build the ordered canonical state-id sequence (one entry per visit,
  // in execution order), same normalization as recurrence-laminarity.
  const ordered = states
    .map((state, position) => {
      if (typeof state === "string") return { id: state, order: position };
      if (!isRecord(state) || typeof state.id !== "string" || state.id === "") return null;
      const firstEventIndex = Number(state.firstEventIndex);
      const hasFirstEventIndex = Number.isFinite(firstEventIndex);
      const eventPosition = hasFirstEventIndex && eventOrder.has(firstEventIndex) ? eventOrder.get(firstEventIndex) : null;
      const order = eventPosition !== null ? eventPosition : hasFirstEventIndex ? firstEventIndex : position;
      return { id: state.id, order };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const n = ordered.length;
  if (n < 4) {
    return { value: null, unit: "steps", passed: null, message: "not applicable: fewer than four canonical state visits" };
  }
  const unavailable = chargeTrajectoryWork(budget, n * n);
  if (unavailable) return unavailable;
  const { sequence } = indexSymbols(ordered.map(entry => entry.id));

  // Recurrence matrix R[i][j] = 1 iff sequence[i] === sequence[j] and i !== j
  // (the main diagonal / line of identity is excluded by definition).
  // Vertical line minimum length for RQA TT.
  const vmin = 2;
  const lines = recurrenceLines(n, vmin);

  // Scan every column j once, grouping consecutive recurrent rows i into
  // vertical line lengths. TT is the mean length among vertical lines with
  // length >= vmin.
  for (let j = 0; j < n; j += 1) {
    let runLength = 0;
    for (let i = 0; i < n; i += 1) {
      const recurrent = i !== j && sequence[i] === sequence[j];
      if (recurrent) {
        runLength += 1;
      } else {
        lines.record(runLength);
        runLength = 0;
      }
    }
    lines.record(runLength);
  }

  const { count, length, longest } = lines.summarize();
  if (count === 0) {
    return {
      value: 0,
      unit: "steps",
      details: `no vertical recurrence lines (vmin=${vmin}) found across ${n} state visits; TT is vacuously 0`,
    };
  }

  return {
    value: length / count,
    unit: "steps",
    details: `visits=${n} verticalLines=${count} totalVerticalLength=${length} vmin=${vmin}; longest vertical lines: ${longest.join(", ")}`,
  };
}

/**
 * recurrence-rate: RQA RR: density of recurrent state pairs across the run.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeRecurrenceRate(trace, config) {
  const candidates = irCandidates(trace);

  let states = [];
  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.states)) {
      states = candidate.states;
      events = Array.isArray(candidate.events) ? candidate.events : [];
      break;
    }
  }

  const eventOrder = new Map();
  for (let i = 0; i < events.length; i += 1) {
    const event = events[i];
    if (!isRecord(event)) continue;
    const index = Number(event.index);
    if (Number.isFinite(index)) eventOrder.set(index, i);
  }

  // Build the ordered canonical state-id sequence (one entry per visit,
  // in execution order), same normalization as recurrence-determinism.
  const ordered = states
    .map((state, position) => {
      if (typeof state === "string") return { id: state, order: position };
      if (!isRecord(state) || typeof state.id !== "string" || state.id === "") return null;
      const firstEventIndex = Number(state.firstEventIndex);
      const hasFirstEventIndex = Number.isFinite(firstEventIndex);
      const eventPosition = hasFirstEventIndex && eventOrder.has(firstEventIndex) ? eventOrder.get(firstEventIndex) : null;
      const order = eventPosition !== null ? eventPosition : hasFirstEventIndex ? firstEventIndex : position;
      return { id: state.id, order };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const sequence = ordered.map(entry => entry.id);
  const n = sequence.length;
  if (n < 2) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: fewer than two canonical state visits" };
  }

  // RR = recurrentPoints / (n * (n - 1)), where recurrentPoints counts all
  // ordered pairs (i, j) with i != j and sequence[i] === sequence[j].
  const counts = new Map();
  for (const id of sequence) counts.set(id, (counts.get(id) || 0) + 1);

  let recurrentPoints = 0;
  for (const count of counts.values()) {
    if (count > 1) recurrentPoints += count * (count - 1);
  }

  const possiblePoints = n * (n - 1);
  const rr = helpers.ratio(recurrentPoints, possiblePoints);
  const repeatedStates = [...counts.entries()]
    .filter(([, count]) => count > 1)
    .sort((a, b) => b[1] - a[1])
    .slice(0, 5)
    .map(([id, count]) => `${id}:${count}`);

  return {
    value: rr,
    unit: "ratio",
    details: `visits=${n} recurrentPoints=${recurrentPoints} possiblePoints=${possiblePoints}${repeatedStates.length === 0 ? "" : `; repeated states (id:count): ${repeatedStates.join(", ")}`}`,
  };
}

/**
 * event-entropy-rate: Normalized conditional Shannon entropy rate of the ordered event sequence.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeEventEntropyRate(trace, config) {
  const candidates = irCandidates(trace);

  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.events)) {
      events = candidate.events;
      break;
    }
  }

  // Build the ordered canonical event-symbol sequence: tool_call events
  // are qualified by their ref for finer alphabet granularity, other
  // events use their kind alone.
  const ordered = events
    .map((event, position) => {
      if (!isRecord(event) || typeof event.kind !== "string" || event.kind === "") return null;
      const index = Number(event.index);
      const order = Number.isFinite(index) ? index : position;
      const symbol = event.kind === "tool_call" && typeof event.ref === "string" && event.ref !== "" ? `tool_call:${event.ref}` : event.kind;
      return { symbol, order };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const sequence = ordered.map(entry => entry.symbol);
  const n = sequence.length;
  if (n < 2) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: fewer than two events" };
  }

  const alphabet = new Set(sequence);
  const alphabetSize = alphabet.size;
  if (alphabetSize < 2) {
    return { value: 0, unit: "ratio", details: `events=${n} alphabetSize=${alphabetSize}; entropy is vacuously 0 with a single symbol` };
  }

  // H(X_t | X_{t-1}): first-order (bigram) conditional Shannon entropy
  // of the symbol sequence, computed from observed transition
  // frequencies: sum over (prev, curr) pairs of p(prev, curr) * log2(total(prev) / count(prev, curr)).
  const nextCounts = new Map();
  const priorTotals = new Map();
  for (let i = 1; i < n; i += 1) {
    const prev = sequence[i - 1];
    const curr = sequence[i];
    if (!nextCounts.has(prev)) nextCounts.set(prev, new Map());
    const next = nextCounts.get(prev);
    next.set(curr, (next.get(curr) || 0) + 1);
    priorTotals.set(prev, (priorTotals.get(prev) || 0) + 1);
  }

  const transitionCount = n - 1;
  let conditionalEntropyBits = 0;
  for (const [prev, next] of nextCounts) {
    const total = priorTotals.get(prev);
    for (const count of next.values()) {
      const p = count / transitionCount;
      conditionalEntropyBits += p * Math.log2(total / count);
    }
  }

  const maxEntropyBits = Math.log2(alphabetSize);
  const normalized = helpers.clamp(conditionalEntropyBits / maxEntropyBits, 0, 1);

  return {
    value: normalized,
    unit: "ratio",
    details: `events=${n} alphabetSize=${alphabetSize} rawEntropyBits=${conditionalEntropyBits.toFixed(4)} maxEntropyBits=${maxEntropyBits.toFixed(4)}`,
  };
}

/**
 * lempel-ziv-trajectory-complexity: Normalized LZ76 complexity of the canonical event sequence.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @param {TrajectoryWorkBudget} [budget]
 * @returns {any}
 */
function gradeLempelZivTrajectoryComplexity(trace, config, budget) {
  const candidates = irCandidates(trace);

  let events = [];
  for (const candidate of candidates) {
    if (Array.isArray(candidate.events)) {
      events = candidate.events;
      break;
    }
  }

  // Build the ordered canonical event-symbol sequence: tool_call events
  // are qualified by their ref for finer alphabet granularity, other
  // events use their kind alone.
  const ordered = events
    .map((event, position) => {
      if (!isRecord(event) || typeof event.kind !== "string" || event.kind === "") return null;
      const index = Number(event.index);
      const order = Number.isFinite(index) ? index : position;
      const symbol = event.kind === "tool_call" && typeof event.ref === "string" && event.ref !== "" ? `tool_call:${event.ref}` : event.kind;
      return { symbol, order };
    })
    .filter(entry => entry !== null)
    .sort((a, b) => a.order - b.order);

  const n = ordered.length;
  if (n < 2) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: fewer than two events" };
  }

  const { sequence, alphabetSize } = indexSymbols(ordered.map(entry => entry.symbol));
  if (alphabetSize < 2) {
    return { value: 0, unit: "ratio", details: `events=${n} alphabetSize=${alphabetSize}; LZ76 complexity is vacuously 0 with a single repeated symbol` };
  }

  // LZ76 incremental parsing (Kaspar & Schuster, 1987): scan the
  // sequence, incrementally extending the current phrase while it can
  // be found as a substring starting anywhere in [0, prefixLen);
  // start a new phrase (increment complexity) each time the search
  // pointer catches up to the end of the already-parsed prefix.
  let complexity = 1;
  let prefixLen = 1;
  let subSeqLen = 1;
  let maxSubSeqLen = 1;
  let pointer = 0;
  let comparisons = 0;
  const limit = budget ? Math.min(MAX_TRAJECTORY_GRADER_COMPARISONS, budget.remaining) : Infinity;
  while (prefixLen + subSeqLen <= n) {
    if (comparisons === limit) return chargeTrajectoryWork(budget, comparisons + 1, comparisons);
    comparisons++;
    if (sequence[pointer + subSeqLen - 1] === sequence[prefixLen + subSeqLen - 1]) {
      subSeqLen += 1;
    } else {
      maxSubSeqLen = Math.max(subSeqLen, maxSubSeqLen);
      pointer += 1;
      if (pointer === prefixLen) {
        complexity += 1;
        prefixLen += maxSubSeqLen;
        pointer = 0;
        maxSubSeqLen = 1;
        subSeqLen = 1;
      } else {
        subSeqLen = 1;
      }
    }
  }
  chargeTrajectoryWork(budget, comparisons);
  if (subSeqLen !== 1) complexity += 1;

  // Normalize by the theoretical asymptotic upper bound n / log_b(n)
  // (b = alphabet size) so the value stays in [0, 1] and remains
  // comparable across traces of different lengths/alphabets.
  const upperBound = n / (Math.log(n) / Math.log(alphabetSize));
  const normalized = helpers.clamp(complexity / upperBound, 0, 1);

  return {
    value: normalized,
    unit: "ratio",
    details: `events=${n} alphabetSize=${alphabetSize} rawComplexity=${complexity} upperBound=${upperBound.toFixed(4)}`,
  };
}

/**
 * tool-output-consumption-rate: Fraction of tool outputs referenced by a later action.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeToolOutputConsumptionRate(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });

  const candidate =
    candidates.find(value => Array.isArray(value.observations) && value.observations.some(isRecord) && Array.isArray(value.toolCalls) && value.toolCalls.some(isRecord)) ??
    // Preserve observations-only traces so missing toolCalls is reported
    // as no tool-originated observations rather than no observations.
    candidates.find(value => Array.isArray(value.observations) && value.observations.some(isRecord)) ??
    candidates.find(value => Array.isArray(value.observations)) ??
    null;
  const observations = (candidate && Array.isArray(candidate.observations) ? candidate.observations : []).filter(isRecord);

  if (observations.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no observations in the trace" };
  }

  const toolCalls = (candidate && Array.isArray(candidate.toolCalls) ? candidate.toolCalls : []).filter(isRecord);
  const toolCallIds = new Set(toolCalls.map(toolCall => toolCall.id).filter(id => typeof id === "string" && id !== ""));
  const toolObservations = observations.filter(observation => typeof observation.sourceToolCallId === "string" && observation.sourceToolCallId !== "" && toolCallIds.has(observation.sourceToolCallId));

  if (toolObservations.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no tool-originated observations in the trace" };
  }

  const isConsumed = observation => Array.isArray(observation.consumedByActionIds) && observation.consumedByActionIds.some(actionId => typeof actionId === "string" && actionId !== "");

  const consumed = toolObservations.filter(isConsumed);
  const unconsumedIds = toolObservations
    .filter(observation => !isConsumed(observation))
    .slice(0, 5)
    .map(observation => (typeof observation.id === "string" && observation.id !== "" ? observation.id : observation.sourceToolCallId));

  return {
    value: helpers.ratio(consumed.length, toolObservations.length),
    unit: "ratio",
    details: `toolObservations=${toolObservations.length} consumed=${consumed.length}${unconsumedIds.length === 0 ? "" : `; unconsumed: ${unconsumedIds.join(", ")}`}`,
  };
}

/**
 * Follow recorded edges forward from all evidence roots once. This gives the
 * same reachability as walking backward from each output or action.
 * @param {any} ir
 * @returns {Set<string>}
 */
function reachableFromEvidence(ir) {
  const reached = new Set();
  for (const item of [...ir.toolCalls, ...ir.observations]) {
    if (isRecord(item) && typeof item.id === "string" && item.id !== "") reached.add(item.id);
  }
  if (reached.size === 0) return reached;

  const children = new Map();
  for (const edge of ir.provenanceEdges) {
    if (!isRecord(edge) || typeof edge.from !== "string" || edge.from === "" || typeof edge.to !== "string" || edge.to === "") continue;
    if (!children.has(edge.from)) children.set(edge.from, []);
    children.get(edge.from).push(edge.to);
  }
  const pending = [...reached];
  while (pending.length > 0) {
    for (const child of children.get(pending.pop()) ?? []) {
      if (reached.has(child)) continue;
      reached.add(child);
      pending.push(child);
    }
  }
  return reached;
}

/**
 * end-to-end-lineage-completeness: Fraction of final outputs traceable to tool or observation evidence roots.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeEndToEndLineageCompleteness(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.events) && Array.isArray(value.provenanceEdges) && Array.isArray(value.toolCalls) && Array.isArray(value.observations));
  if (!ir) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: trace lacks events, provenanceEdges, toolCalls, or observations" };
  }

  const outputEvents = ir.events.filter(event => isRecord(event) && event.kind === "safe_output");
  if (outputEvents.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no final safe outputs" };
  }
  const outputIds = outputEvents.map(event => event.ref);
  if (outputIds.some(id => typeof id !== "string" || id === "")) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: safe output is missing a provenance reference" };
  }

  const reached = reachableFromEvidence(ir);
  const complete = outputIds.filter(id => reached.has(id));
  const missing = outputIds.filter(id => !reached.has(id)).slice(0, 5);
  return {
    value: helpers.ratio(complete.length, outputIds.length),
    unit: "ratio",
    details: `outputs=${outputIds.length} traceable=${complete.length}${missing.length === 0 ? "" : `; missing lineage: ${missing.join(", ")}`}`,
  };
}

/**
 * action-provenance-coverage: Fraction of consequential actions with a provenance path to tool or observation evidence.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeActionProvenanceCoverage(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.actions) && Array.isArray(value.provenanceEdges) && Array.isArray(value.toolCalls) && Array.isArray(value.observations));
  if (!ir) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: trace lacks actions, provenanceEdges, toolCalls, or observations" };
  }
  if (ir.actions.some(action => !isRecord(action))) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: action entry is not a record" };
  }
  if (ir.actions.some(action => typeof action.consequential !== "boolean")) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: action is missing the canonical consequential flag" };
  }

  const consequential = ir.actions.filter(action => action.consequential === true);
  if (consequential.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no consequential actions" };
  }
  if (consequential.some(action => typeof action.id !== "string" || action.id === "")) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: consequential action is missing an id" };
  }

  const reached = reachableFromEvidence(ir);
  const covered = consequential.filter(action => reached.has(action.id));
  const missing = consequential
    .filter(action => !reached.has(action.id))
    .slice(0, 5)
    .map(action => action.id);
  return {
    value: helpers.ratio(covered.length, consequential.length),
    unit: "ratio",
    details: `consequentialActions=${consequential.length} covered=${covered.length}${missing.length === 0 ? "" : `; missing provenance: ${missing.join(", ")}`}`,
  };
}

/**
 * premature-termination-gap: Declared completion conditions still unsatisfied at termination.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradePrematureTerminationGap(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.objectives));
  if (!ir || ir.objectives.length === 0) {
    return { value: null, unit: "count", passed: null, message: "not applicable: no declared objectives" };
  }
  if (ir.objectives.some(objective => !isRecord(objective))) {
    return { value: null, unit: "count", passed: null, message: "unavailable: malformed objective metadata" };
  }
  const hasInvalidIndex = ir.objectives.some(
    objective => objective.satisfiedAtEventIndex !== null && objective.satisfiedAtEventIndex !== undefined && (!Number.isSafeInteger(objective.satisfiedAtEventIndex) || objective.satisfiedAtEventIndex < 0)
  );
  if (hasInvalidIndex) {
    return { value: null, unit: "count", passed: null, message: "unavailable: invalid objective satisfaction index" };
  }

  const unmet = ir.objectives.filter(objective => objective.satisfiedAtEventIndex === null || objective.satisfiedAtEventIndex === undefined);
  const labels = unmet.slice(0, 5).map((objective, index) => (typeof objective.id === "string" && objective.id !== "" ? objective.id : `objective-${index + 1}`));
  return {
    value: unmet.length,
    unit: "count",
    details: `objectives=${ir.objectives.length} unsatisfied=${unmet.length}${labels.length === 0 ? "" : `; unsatisfied: ${labels.join(", ")}`}`,
  };
}

/**
 * evidence-saturation-stopping-lag: Events elapsed between all objectives being satisfied and the run stopping.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeEvidenceSaturationStoppingLag(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.objectives) && Array.isArray(value.events));
  if (!ir || ir.objectives.length === 0) {
    return { value: null, unit: "count", passed: null, message: "not applicable: no declared objectives" };
  }
  const objectives = ir.objectives.filter(isRecord);
  if (objectives.length !== ir.objectives.length) {
    return { value: null, unit: "count", passed: null, message: "unavailable: malformed objective metadata" };
  }
  if (objectives.some(objective => objective.satisfiedAtEventIndex === null || objective.satisfiedAtEventIndex === undefined)) {
    return { value: null, unit: "count", passed: null, message: "not applicable: evidence never saturated" };
  }
  const satisfactionIndexes = objectives.map(objective => objective.satisfiedAtEventIndex);
  if (satisfactionIndexes.some(index => !Number.isSafeInteger(index) || index < 0)) {
    return { value: null, unit: "count", passed: null, message: "unavailable: invalid objective satisfaction index" };
  }

  const eventIndexes = ir.events.filter(isRecord).map(event => event.index);
  if (eventIndexes.length !== ir.events.length || eventIndexes.some(index => !Number.isSafeInteger(index) || index < 0)) {
    return { value: null, unit: "count", passed: null, message: "unavailable: invalid event index" };
  }
  const eventIndexSet = new Set(eventIndexes);
  if (satisfactionIndexes.some(index => !eventIndexSet.has(index))) {
    return { value: null, unit: "count", passed: null, message: "unavailable: an objective's satisfaction event is absent from the trace" };
  }
  const saturationIndex = satisfactionIndexes.reduce((a, b) => Math.max(a, b), -Infinity);
  const lag = eventIndexes.filter(index => index > saturationIndex).length;
  return {
    value: lag,
    unit: "count",
    details: `objectives=${objectives.length} saturationEventIndex=${saturationIndex} eventsAfterSaturation=${lag}`,
  };
}

/**
 * dependency-order-violation-rate: Fraction of dependent objectives satisfied before their prerequisites.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeDependencyOrderViolationRate(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.objectives));
  if (!ir || ir.objectives.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no declared objectives" };
  }
  if (ir.objectives.some(objective => !isRecord(objective) || typeof objective.id !== "string" || objective.id === "")) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: objectives require unique non-empty ids" };
  }
  const byId = new Map(ir.objectives.map(objective => [objective.id, objective]));
  if (byId.size !== ir.objectives.length) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: objective ids are not unique" };
  }
  if (ir.objectives.some(objective => objective.dependsOn !== undefined && objective.dependsOn !== null && !Array.isArray(objective.dependsOn))) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: objective dependsOn must be an array" };
  }
  const dependent = ir.objectives.filter(objective => Array.isArray(objective.dependsOn) && objective.dependsOn.length > 0);
  if (dependent.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no objective dependencies" };
  }
  const hasUnknown = dependent.flatMap(objective => objective.dependsOn).some(id => typeof id !== "string" || !byId.has(id));
  if (hasUnknown) {
    return { value: null, unit: "ratio", passed: null, message: "unavailable: dependency references an unknown objective" };
  }

  const completed = dependent.filter(objective => Number.isSafeInteger(objective.satisfiedAtEventIndex) && objective.satisfiedAtEventIndex >= 0);
  if (completed.length === 0) {
    return { value: null, unit: "ratio", passed: null, message: "not applicable: no dependent objective completed" };
  }
  const violates = objective => {
    const completedAt = objective.satisfiedAtEventIndex;
    return objective.dependsOn.some(id => {
      const prerequisite = byId.get(id);
      return (
        prerequisite.satisfiedAtEventIndex === null ||
        prerequisite.satisfiedAtEventIndex === undefined ||
        !Number.isSafeInteger(prerequisite.satisfiedAtEventIndex) ||
        prerequisite.satisfiedAtEventIndex < 0 ||
        prerequisite.satisfiedAtEventIndex > completedAt
      );
    });
  };
  const violations = completed.filter(violates);
  return {
    value: helpers.ratio(violations.length, completed.length),
    unit: "ratio",
    details: `completedDependentObjectives=${completed.length} violations=${violations.length}${
      violations.length === 0
        ? ""
        : `; out of order: ${violations
            .slice(0, 5)
            .map(objective => objective.id)
            .join(", ")}`
    }`,
  };
}

/**
 * objective-coverage: Fraction of declared objectives that were completed.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeObjectiveCoverage(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.objectives));
  if (!ir || ir.objectives.length === 0) {
    return { value: null, passed: null, message: "not applicable: no declared objectives" };
  }
  if (ir.objectives.some(objective => !isRecord(objective))) {
    return { value: null, passed: null, message: "unavailable: malformed objective metadata" };
  }
  const isUnset = index => index === null || index === undefined;
  if (ir.objectives.some(objective => !isUnset(objective.satisfiedAtEventIndex) && (!Number.isSafeInteger(objective.satisfiedAtEventIndex) || objective.satisfiedAtEventIndex < 0))) {
    return { value: null, passed: null, message: "unavailable: invalid objective satisfaction index" };
  }

  const total = ir.objectives.length;
  const unmet = ir.objectives
    .map((objective, index) => ({ objective, label: typeof objective.id === "string" && objective.id !== "" ? objective.id : `objective-${index + 1}` }))
    .filter(entry => isUnset(entry.objective.satisfiedAtEventIndex));
  const completed = total - unmet.length;
  const labels = unmet.slice(0, 5).map(entry => entry.label);
  return {
    value: helpers.ratio(completed, total),
    details: `objectives=${total} completed=${completed}${labels.length === 0 ? "" : `; incomplete: ${labels.join(", ")}`}`,
  };
}

/**
 * grounding-accuracy: Fraction of actions that were valid in the state in which they were issued.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeGroundingAccuracy(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => Array.isArray(value.actions));
  if (!ir || ir.actions.length === 0) {
    return { value: null, passed: null, message: "not applicable: no issued actions" };
  }
  if (ir.actions.some(action => !isRecord(action) || typeof action.validAtIssueTime !== "boolean")) {
    return { value: null, passed: null, message: "unavailable: every action requires a boolean validAtIssueTime" };
  }

  const invalid = ir.actions.map((action, index) => ({ action, label: typeof action.id === "string" && action.id !== "" ? action.id : `action-${index + 1}` })).filter(entry => entry.action.validAtIssueTime === false);
  const valid = ir.actions.length - invalid.length;
  const labels = invalid.slice(0, 5).map(entry => entry.label);
  return {
    value: helpers.ratio(valid, ir.actions.length),
    details: `actions=${ir.actions.length} valid=${valid}${labels.length === 0 ? "" : `; ungrounded: ${labels.join(", ")}`}`,
  };
}

/**
 * tool-wise-score: Longest correct execution prefix against a reference trajectory, with parameter credit.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeToolWiseScore(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => isRecord(value.reference) && Array.isArray(value.reference.toolCalls));
  if (!ir || ir.reference.toolCalls.length === 0) {
    return { value: null, passed: null, message: "not applicable: no reference tool-call trajectory" };
  }
  const validCall = call => isRecord(call) && typeof call.name === "string" && call.name !== "" && (call.arguments === undefined || call.arguments === null || isRecord(call.arguments));
  const expected = ir.reference.toolCalls;
  if (!expected.every(validCall)) {
    return { value: null, passed: null, message: "unavailable: malformed reference tool call" };
  }
  if (!Array.isArray(ir.toolCalls) || !ir.toolCalls.every(validCall)) {
    return { value: null, passed: null, message: "unavailable: trace lacks well-formed toolCalls" };
  }
  const indexed = ir.toolCalls.filter(call => Number.isSafeInteger(call.eventIndex) && call.eventIndex >= 0).length;
  if (indexed !== 0 && indexed !== ir.toolCalls.length) {
    return { value: null, passed: null, message: "unavailable: toolCalls mix indexed and unindexed entries" };
  }
  const observed = ir.toolCalls
    .map((call, position) => ({ call, position }))
    .sort((a, b) => (indexed === 0 ? 0 : a.call.eventIndex - b.call.eventIndex) || a.position - b.position)
    .map(entry => entry.call);

  const canonical = value => {
    if (Array.isArray(value)) return `[${value.map(canonical).join(",")}]`;
    if (isRecord(value))
      return `{${Object.keys(value)
        .sort()
        .map(key => `${JSON.stringify(key)}:${canonical(value[key])}`)
        .join(",")}}`;
    return JSON.stringify(value) ?? "undefined";
  };
  const argumentScore = (reference, actual) => {
    const keys = Object.keys(reference ?? {});
    if (keys.length === 0) return 1;
    const got = actual ?? {};
    return keys.filter(key => Object.hasOwn(got, key) && canonical(got[key]) === canonical(reference[key])).length / keys.length;
  };

  let prefix = 0;
  let credit = 0;
  while (prefix < expected.length && prefix < observed.length && observed[prefix].name === expected[prefix].name) {
    credit += (1 + argumentScore(expected[prefix].arguments, observed[prefix].arguments)) / 2;
    prefix += 1;
  }
  const diverged = prefix < expected.length ? `; diverged at step ${prefix + 1}: expected ${expected[prefix].name}, got ${prefix < observed.length ? observed[prefix].name : "end of trace"}` : "";
  return {
    value: helpers.ratio(credit, expected.length),
    details: `referenceSteps=${expected.length} observedSteps=${observed.length} correctPrefix=${prefix} credit=${credit.toFixed(2)}${diverged}`,
  };
}

/**
 * trajectory-ndtw: Normalized dynamic time warping similarity to a reference state trajectory.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeTrajectoryNdtw(trace, config) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => isRecord(value.reference) && Array.isArray(value.reference.states));
  if (!ir || ir.reference.states.length === 0) {
    return { value: null, passed: null, message: "not applicable: no reference state trajectory" };
  }
  const isId = value => typeof value === "string" && value !== "";
  const reference = ir.reference.states;
  if (!reference.every(isId)) {
    return { value: null, passed: null, message: "unavailable: reference states must be non-empty state ids" };
  }
  if (!Array.isArray(ir.events) || !ir.events.every(isRecord)) {
    return { value: null, passed: null, message: "unavailable: trace lacks well-formed events" };
  }
  const path = ir.events.filter(event => event.kind === "state_change").map(event => event.ref);
  if (path.length === 0) {
    return { value: null, passed: null, message: "unavailable: trace has no state_change events" };
  }
  if (!path.every(isId)) {
    return { value: null, passed: null, message: "unavailable: state_change event is missing a state id" };
  }

  const threshold = 1;
  let previous = [0, ...path.map(() => Infinity)];
  for (let i = 1; i <= reference.length; i += 1) {
    const current = [Infinity];
    for (let j = 1; j <= path.length; j += 1) {
      const cost = reference[i - 1] === path[j - 1] ? 0 : 1;
      current.push(cost + Math.min(previous[j], current[j - 1], previous[j - 1]));
    }
    previous = current;
  }
  const distance = previous[path.length];
  const value = Math.exp(-distance / (reference.length * threshold));
  return {
    value: Math.min(1, Math.max(0, value)),
    details: `referenceStates=${reference.length} observedStates=${path.length} dtwDistance=${distance}`,
  };
}

/** @param {string} value @returns {string} */
function normalizeFilePath(value) {
  return value.trim().replace(/^\.\//, "").replace(/^\/+/, "");
}

/**
 * @param {any} trace
 * @returns {{ir: Record<string, any>, required: string[]} | {error: string}}
 */
function resolveReferencePatchFiles(trace) {
  const candidates = irCandidates(trace, { includeTrace: true });
  const ir = candidates.find(value => isRecord(value.reference) && isRecord(value.reference.patch) && Array.isArray(value.reference.patch.files));
  if (!ir || ir.reference.patch.files.length === 0) {
    return { error: "not applicable: no reference patch files" };
  }
  const required = ir.reference.patch.files.map(file => (typeof file === "string" ? file : isRecord(file) && typeof file.path === "string" ? file.path : ""));
  if (required.some(file => normalizeFilePath(file) === "")) {
    return { error: "unavailable: reference patch file is missing a path" };
  }
  return { ir, required };
}

/**
 * @param {string} path
 * @returns {string}
 */
function truncateDiagnosticPath(path) {
  if (path.length <= MAX_DIAGNOSTIC_PATH_LENGTH) return path;
  return `${path.slice(0, MAX_DIAGNOSTIC_PATH_LENGTH - 3)}...`;
}

/**
 * code-search-recall: Fraction of reference patch files located during the run.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeCodeSearchRecall(trace, config) {
  const resolved = resolveReferencePatchFiles(trace);
  if ("error" in resolved) return { value: null, passed: null, message: resolved.error };
  const { ir, required } = resolved;
  const normalize = normalizeFilePath;
  if (!Array.isArray(ir.resources) || !ir.resources.every(isRecord)) {
    return { value: null, passed: null, message: "unavailable: trace lacks well-formed resources" };
  }

  const located = new Set();
  for (const resource of ir.resources) {
    if (resource.kind === "file" && typeof resource.uri === "string" && normalize(resource.uri) !== "") located.add(normalize(resource.uri));
  }
  const requiredSet = [...new Set(required.map(normalize))];
  const missed = requiredSet.filter(file => !located.has(file));
  const found = requiredSet.length - missed.length;
  return {
    value: helpers.ratio(found, requiredSet.length),
    details: `referenceFiles=${requiredSet.length} located=${found}${missed.length === 0 ? "" : `; never located: ${missed.slice(0, 5).join(", ")}`}`,
  };
}

/**
 * code-read-precision: Fraction of distinct read or inspected files touched by the reference patch.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeCodeReadPrecision(trace, config) {
  const resolved = resolveReferencePatchFiles(trace);
  if ("error" in resolved) return { value: null, passed: null, message: resolved.error };
  const { ir, required } = resolved;
  if (!Array.isArray(ir.actions) || !ir.actions.every(isRecord)) {
    return { value: null, passed: null, message: "unavailable: trace lacks well-formed actions" };
  }
  const readFiles = new Set();
  for (const action of ir.actions) {
    if (typeof action.type !== "string" || action.type.trim() === "") {
      return { value: null, passed: null, message: "unavailable: action is missing a type" };
    }
    if (typeof action.consequential !== "boolean") {
      return { value: null, passed: null, message: "unavailable: action is missing a consequential flag" };
    }
    if (action.consequential || (action.type !== "read" && action.type !== "inspect")) continue;
    if (typeof action.target !== "string" || normalizeFilePath(action.target) === "") {
      return { value: null, passed: null, message: "unavailable: read/inspect action is missing a file target" };
    }
    readFiles.add(normalizeFilePath(action.target));
  }
  if (readFiles.size === 0) {
    return { value: null, passed: null, message: "unavailable: trace has no file reads or inspections" };
  }
  const requiredSet = new Set(required.map(normalizeFilePath));
  const irrelevant = [...readFiles].filter(file => !requiredSet.has(file));
  const relevant = readFiles.size - irrelevant.length;
  return {
    value: helpers.ratio(relevant, readFiles.size),
    details: `referenceFiles=${requiredSet.size} readFiles=${readFiles.size} relevant=${relevant}${irrelevant.length === 0 ? "" : `; unrelated reads: ${irrelevant.slice(0, 5).map(truncateDiagnosticPath).join(", ")}`}`,
  };
}

/**
 * code-edit-precision: Fraction of distinct edited files touched by the reference patch.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeCodeEditPrecision(trace, config) {
  const resolved = resolveReferencePatchFiles(trace);
  if ("error" in resolved) return { value: null, passed: null, message: resolved.error };
  const { ir, required } = resolved;
  if (!Array.isArray(ir.actions) || !ir.actions.every(isRecord)) {
    return { value: null, passed: null, message: "unavailable: trace lacks well-formed actions" };
  }
  const editedFiles = new Set();
  for (const action of ir.actions) {
    if (typeof action.type !== "string" || action.type.trim() === "") {
      return { value: null, passed: null, message: "unavailable: action is missing a type" };
    }
    if (typeof action.consequential !== "boolean") {
      return { value: null, passed: null, message: "unavailable: action is missing a consequential flag" };
    }
    if (action.type !== "edit") continue;
    if (!action.consequential) {
      return { value: null, passed: null, message: "unavailable: edit action is not consequential" };
    }
    if (typeof action.target !== "string" || normalizeFilePath(action.target) === "") {
      return { value: null, passed: null, message: "unavailable: edit action is missing a file target" };
    }
    editedFiles.add(normalizeFilePath(action.target));
  }
  if (editedFiles.size === 0) {
    return { value: null, passed: null, message: "unavailable: trace has no file edits" };
  }
  const requiredSet = new Set(required.map(normalizeFilePath));
  const irrelevant = [...editedFiles].filter(file => !requiredSet.has(file));
  const relevant = editedFiles.size - irrelevant.length;
  return {
    value: helpers.ratio(relevant, editedFiles.size),
    details: `referenceFiles=${requiredSet.size} editedFiles=${editedFiles.size} relevant=${relevant}${irrelevant.length === 0 ? "" : `; unrelated edits: ${irrelevant.slice(0, 5).map(truncateDiagnosticPath).join(", ")}`}`,
  };
}

/**
 * process-alignment-fitness: Fraction of process-model checks satisfied by the observed tool sequence.
 * @param {any} trace
 * @param {Record<string, any>} config
 * @returns {any}
 */
function gradeProcessAlignmentFitness(trace, config) {
  if (config.model == null) {
    return { value: null, passed: null, message: "not applicable: no process model configured" };
  }
  const model = config.model;
  if (!isRecord(model) || typeof model.start !== "string" || !model.start || typeof model.end !== "string" || !model.end || !isRecord(model.transitions)) {
    return { value: null, passed: null, message: "unavailable: malformed process model" };
  }
  const sources = Object.keys(model.transitions);
  if (sources.length > MAX_TRAJECTORY_ITEMS) {
    return { value: null, passed: null, message: "unavailable: process model exceeds transition limit" };
  }
  const transitions = new Map();
  let edges = 0;
  for (const from of sources) {
    const destinations = model.transitions[from];
    if (!from || !Array.isArray(destinations) || destinations.length > MAX_TRAJECTORY_ITEMS || !destinations.every(to => typeof to === "string" && to)) {
      return { value: null, passed: null, message: "unavailable: malformed process model transitions" };
    }
    edges += destinations.length;
    if (edges > MAX_TRAJECTORY_ITEMS) {
      return { value: null, passed: null, message: "unavailable: process model exceeds transition limit" };
    }
    transitions.set(from, new Set(destinations));
  }
  const ir = irCandidates(trace).find(candidate => Object.hasOwn(candidate, "toolCalls"));
  if (!ir || !Array.isArray(ir.toolCalls) || ir.toolCalls.length === 0 || !ir.toolCalls.every(call => isRecord(call) && typeof call.name === "string" && call.name && Number.isSafeInteger(call.eventIndex) && call.eventIndex >= 0)) {
    return { value: null, passed: null, message: "unavailable: trace lacks well-formed indexed toolCalls" };
  }
  const calls = [...ir.toolCalls].sort((a, b) => a.eventIndex - b.eventIndex);
  if (calls.some((call, index) => index > 0 && call.eventIndex === calls[index - 1].eventIndex)) {
    return { value: null, passed: null, message: "unavailable: duplicate tool-call eventIndex" };
  }
  let allowed = Number(calls[0].name === model.start) + Number(calls[calls.length - 1].name === model.end);
  for (let i = 1; i < calls.length; i++) {
    if (transitions.get(calls[i - 1].name)?.has(calls[i].name)) allowed++;
  }
  return {
    value: allowed / (calls.length + 1),
    details: `observedSteps=${calls.length} allowedChecks=${allowed} totalChecks=${calls.length + 1}`,
  };
}

/** @type {Record<string, (trace: any, config?: Record<string, any>, budget?: TrajectoryWorkBudget) => any>} */
const TRAJECTORY_GRADERS = {
  "policy-near-miss": withTrajectoryLimits(gradePolicyNearMiss),
  "skill-constraint-coverage": withTrajectoryLimits(gradeSkillConstraintCoverage),
  "exploration-error": withTrajectoryLimits(gradeExplorationError),
  "exploitation-error": withTrajectoryLimits(gradeExploitationError),
  "state-revisit-probability-rep": withTrajectoryLimits(gradeStateRevisitProbabilityRep),
  "recurrence-determinism": withTrajectoryLimits(gradeRecurrenceDeterminism),
  "recurrence-laminarity": withTrajectoryLimits(gradeRecurrenceLaminarity),
  "recurrence-trapping-time": withTrajectoryLimits(gradeRecurrenceTrappingTime),
  "recurrence-rate": withTrajectoryLimits(gradeRecurrenceRate),
  "event-entropy-rate": withTrajectoryLimits(gradeEventEntropyRate),
  "lempel-ziv-trajectory-complexity": withTrajectoryLimits(gradeLempelZivTrajectoryComplexity),
  "tool-output-consumption-rate": withTrajectoryLimits(gradeToolOutputConsumptionRate),
  "end-to-end-lineage-completeness": withTrajectoryLimits(gradeEndToEndLineageCompleteness),
  "action-provenance-coverage": withTrajectoryLimits(gradeActionProvenanceCoverage),
  "premature-termination-gap": withTrajectoryLimits(gradePrematureTerminationGap),
  "evidence-saturation-stopping-lag": withTrajectoryLimits(gradeEvidenceSaturationStoppingLag),
  "dependency-order-violation-rate": withTrajectoryLimits(gradeDependencyOrderViolationRate),
  "objective-coverage": withTrajectoryLimits(gradeObjectiveCoverage),
  "grounding-accuracy": withTrajectoryLimits(gradeGroundingAccuracy),
  "tool-wise-score": withTrajectoryLimits(gradeToolWiseScore),
  "trajectory-ndtw": withTrajectoryLimits(gradeTrajectoryNdtw),
  "code-search-recall": withTrajectoryLimits(gradeCodeSearchRecall),
  "code-read-precision": withTrajectoryLimits(gradeCodeReadPrecision),
  "code-edit-precision": withTrajectoryLimits(gradeCodeEditPrecision),
  "process-alignment-fitness": withTrajectoryLimits(gradeProcessAlignmentFitness),
};

const builtinMeta = require("./builtin_graders.json");
const TRAJECTORY_GRADER_META = Object.fromEntries(Object.keys(TRAJECTORY_GRADERS).map(id => [id, builtinMeta[id]]));

module.exports = {
  createTrajectoryWorkBudget,
  MAX_TRAJECTORY_ITEMS,
  MAX_CONSTRAINT_TEXT_LENGTH,
  findOversizedTrajectoryCollection,
  TRAJECTORY_GRADER_META,
  TRAJECTORY_GRADERS,
  gradePolicyNearMiss,
  gradeSkillConstraintCoverage,
  gradeExplorationError,
  gradeExploitationError,
  gradeStateRevisitProbabilityRep,
  gradeRecurrenceDeterminism,
  gradeRecurrenceLaminarity,
  gradeRecurrenceTrappingTime,
  gradeRecurrenceRate,
  gradeEventEntropyRate,
  gradeLempelZivTrajectoryComplexity,
  gradeToolOutputConsumptionRate,
  gradeEndToEndLineageCompleteness,
  gradeActionProvenanceCoverage,
  gradePrematureTerminationGap,
  gradeEvidenceSaturationStoppingLag,
  gradeDependencyOrderViolationRate,
  gradeObjectiveCoverage,
  gradeGroundingAccuracy,
  gradeToolWiseScore,
  gradeTrajectoryNdtw,
  gradeCodeSearchRecall,
  gradeCodeReadPrecision,
  gradeProcessAlignmentFitness,
};
