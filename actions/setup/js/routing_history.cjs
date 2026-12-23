// @ts-check
"use strict";

/**
 * The routing history's reducer: applies one finished run to a workflow's `state.json` and
 * `runs.jsonl` on its `memory/adaptive-routing/<workflow>` branch.
 *
 * Persisted state uses format `v: 3`: a run counts only once, behind the reset and generation
 * fences; a live run counts only with a selection receipt bound to it; each scope decays
 * outcomes by `0.98` per counted outcome recorded in that scope; the writer rechecks `last_ok`
 * against current scope history (including the current run's own counted outcome) before
 * promoting an incumbent or resetting its test budget; and each pair keeps its newest 50
 * outcomes within 60 days. The oracle vectors in fixtures/routing-history/aw2-reducer.json pin
 * every result. The function is pure, so the save loop can re-apply it to the newest files when
 * another writer moved the branch.
 */

const { ERR_VALIDATION } = require("./error_codes.cjs");
const { STATE_FILE, STATE_VERSION, UNEXPLAINED_WINDOW, hasRetiredUnexplainedUnverified, isValidUnexplainedWindow } = require("./routing_history_contract.cjs");
const { isSavedConclusion } = require("./routing_save_guard.cjs");

const DAY_SECONDS = 86400;
const MEMORY_RUNS = 50;
const MEMORY_SECONDS = 60 * DAY_SECONDS;
const PRIOR_WINS = 4.5;
const PRIOR_LOSSES = 0.5;
const CAP = 0.999;
const DECAY = 0.98;

/** Contract 5's bounds. Sizes are UTF-8 bytes of JSON.stringify output. */
const BOUNDS = Object.freeze({ history: MEMORY_RUNS, pairs: 32, scopes: 4, state_bytes: 512 * 1024, runs_lines: 500, runs_bytes: 512 * 1024, unresolved_runs: 200, unexplained_window: UNEXPLAINED_WINDOW });

/** Notes on runs.jsonl lines that did not count, besides the observation's skip reasons. */
const NOTES = Object.freeze(["before_reset", "older_definition", "unsaved", "no_agent", "receipt_missing", "receipt_mismatch", "environment_failure", "no_verdict", "untried_promotion"]);
const LIVE_ROLES = new Set(["serve", "test", "ordinary"]);
const ATTRIBUTION_LOSS_SKIPS = new Set(["unknown_evidence", "pair_mismatch"]);

/**
 * @typedef {[number, string, boolean, number | null, number | null, (number | null)[] | null]} HistoryEntry
 * @typedef {{ history: HistoryEntry[], credits: number | null, model_credits: number | null, bills: number, tests: number, seen: string, summary: { runs: number, rate: number, hopeful: number, last_ok: boolean | null } | null }} PairRecord
 * @typedef {{pair: string, limit: "credits" | "other" | null, repeated: boolean}} LastFailure
 * @typedef {{ incumbent: string | null, seq: number, pairs: Record<string, PairRecord>, last_failure?: LastFailure & {at: string} }} ScopeRecord
 * @typedef {{ runs: number[], charged: number[] }} UnexplainedWindow
 * @typedef {{ v: number, workflow: string, generation: { hash: string, since_run: number } | null, reset_after_run: number, last_run: number, reconciled_through?: number, unresolved_runs?: number[], unexplained: number, unexplained_window?: UnexplainedWindow, scopes: Record<string, ScopeRecord>, updated: { run: string | null, at: string } | null }} HistoryState
 * @typedef {{ run: string, number: number, attempt: number | null, at: string, generation: string | null, scope: string | null, mode: string | null, role: string | null, pair: string | null, outcome: string | null, credits: number | null, counted: boolean, limit?: LastFailure["limit"], unexplained?: boolean, note: string | null, reason?: string, capacity?: number, quality?: string, environment?: string, observations?: Record<string, string>, errors?: string[] }} RunLine
 * @typedef {{ credits?: number | null, model_credits?: number | null, tokens?: (number | null)[] | null }} RunCost
 * @typedef {{ id: string, number: number, conclusion: string, agent_ran?: boolean | null }} ListedRun
 * @typedef {{ verified: boolean, ceiling?: number, unresolved?: number[], resolved?: number[] }} ReconciliationCoverage
 * @typedef {{ workflow: string, run: { id: string, number: number, attempt: number }, at: string, generation: string, scope: string, observation: { outcome: string, reason?: string } | null, pair: string | null, limit?: LastFailure["limit"], cost?: RunCost | null, receipt?: Record<string, any> | null, prepare?: { explore_allowed?: boolean } | null, quality?: string | null, environment?: string | null, threat_detected?: boolean, pre_selection_failure?: boolean, listing?: ListedRun[], reconciliation?: ReconciliationCoverage | null }} RunEvidence
 */

/** @param {string} at */
function seconds(at) {
  return Date.parse(at) / 1000;
}

/** @param {unknown} value */
function sizeOf(value) {
  return Buffer.byteLength(JSON.stringify(value), "utf8");
}

/**
 * The entries a rate counts: the newest 50 within 60 days of `now` (seconds).
 * @param {HistoryEntry[]} history
 * @param {number} now
 */
function memory(history, now) {
  return history.filter(entry => now - seconds(entry[1]) < MEMORY_SECONDS).slice(-MEMORY_RUNS);
}

/** @param {ScopeRecord} scope @param {number} now @returns {LastFailure | null} */
function lastFailure(scope, now) {
  const failure = scope.last_failure;
  if (!failure || !(now - seconds(failure.at) < MEMORY_SECONDS)) return null;
  const { pair, limit, repeated } = failure;
  // Uncounted tests can evict the pair's scores without replacing the last grade.
  if (typeof pair !== "string" || !pair || ![null, "credits", "other"].includes(limit) || typeof repeated !== "boolean") return null;
  return { pair, limit, repeated };
}

/**
 * The newest retained counted outcome for a pair, or `null` when no retained outcomes exist.
 * @param {HistoryEntry[]} entries
 * @returns {boolean | null}
 */
function lastOkOf(entries) {
  return entries.length > 0 ? Boolean(entries[entries.length - 1][2]) : null;
}

/**
 * Discounted wins and losses under per-scope counted-outcome decay: each entry weighs
 * `0.98^(scopeSeq - entry[0])`, unaffected by uncounted runs or other scopes.
 * @param {HistoryEntry[]} entries
 * @param {number} scopeSeq
 */
function counts(entries, scopeSeq) {
  let wins = 0;
  let losses = 0;
  for (const entry of entries) {
    const age = Math.max(0, scopeSeq - entry[0]);
    const weight = Math.pow(DECAY, age);
    const ok = entry[2];
    wins += weight * (ok ? 1 : 0);
    losses += weight * (ok ? 0 : 1);
  }
  return { wins, losses };
}

/**
 * @param {number} wins
 * @param {number} losses
 * @param {boolean} hopeful
 */
function rate(wins, losses, hopeful) {
  const a = wins + PRIOR_WINS;
  const b = losses + PRIOR_LOSSES;
  const p = a / (a + b);
  return hopeful ? Math.min(CAP, p + Math.sqrt((p * (1 - p)) / (a + b + 1))) : p;
}

/**
 * A pair's average cost over its entries, oldest first: the first known cost sets it and each
 * later one moves it by 0.9 x old + 0.1 x new. `model_credits` is averaged over the exact same
 * entries that have a known total cost, falling back to total cost when the model share is null,
 * so `0 <= model_credits <= credits` holds even for legacy partial-bill entries.
 * @param {HistoryEntry[]} entries
 */
function averages(entries) {
  /** @type {number | null} */
  let credits = null;
  /** @type {number | null} */
  let modelCredits = null;
  let bills = 0;
  for (const entry of entries) {
    const cost = entry[3];
    if (cost !== null) {
      credits = credits === null ? cost : 0.9 * credits + 0.1 * cost;
      bills += 1;
      const model = entry[4] ?? cost;
      modelCredits = modelCredits === null ? model : 0.9 * modelCredits + 0.1 * model;
    }
  }
  return { credits, modelCredits, bills };
}

/**
 * Average main-conversation token counts over `entries`, oldest first, using the same 0.9 / 0.1
 * moving average as `averages`. Returns `null` when no entry has token counts.
 * @param {HistoryEntry[]} entries
 * @returns {{ input: number, cache_read: number, cache_write: number, output: number, reasoning: number | null } | null}
 */
function tokenAverages(entries) {
  /** @type {number[] | null} */
  let tokens = null;
  /** @type {number | null} */
  let reasoning = null;
  for (const entry of entries) {
    const t = entry[5];
    if (!Array.isArray(t) || t.length < 4) continue;
    const t0 = t[0];
    const t1 = t[1];
    const t2 = t[2];
    const t3 = t[3];
    if (typeof t0 !== "number" || !Number.isFinite(t0) || typeof t1 !== "number" || !Number.isFinite(t1) || typeof t2 !== "number" || !Number.isFinite(t2) || typeof t3 !== "number" || !Number.isFinite(t3)) {
      continue;
    }
    const baseNums = [t0, t1, t2, t3];
    tokens = tokens === null ? baseNums : tokens.map((old, index) => 0.9 * old + 0.1 * baseNums[index]);
    const reasoned = t[4];
    if (typeof reasoned === "number" && Number.isFinite(reasoned)) {
      reasoning = reasoning === null ? reasoned : 0.9 * reasoning + 0.1 * reasoned;
    }
  }
  if (tokens === null) return null;
  return { input: tokens[0], cache_read: tokens[1], cache_write: tokens[2], output: tokens[3], reasoning };
}

/** @param {string} workflow @returns {HistoryState} */
function emptyState(workflow) {
  return { v: STATE_VERSION, workflow, generation: null, reset_after_run: 0, last_run: 0, unexplained: 0, scopes: {}, updated: null };
}

/** @param {string} at @returns {PairRecord} */
function newPair(at) {
  return { history: [], credits: null, model_credits: null, bills: 0, tests: 0, seen: at, summary: null };
}

/** @returns {ScopeRecord} */
function newScope() {
  return { incumbent: null, seq: 0, pairs: {} };
}

/**
 * The edit rule for a new workflow definition: keep successes and cost estimates for the
 * incumbent and for challengers whose newest retained counted outcome succeeded, drop
 * failures, clear win/loss history for any non-incumbent whose newest retained counted
 * outcome failed so it enters untried, and reset test budgets.
 * @param {ScopeRecord} scope
 * @param {number} [now]
 */
function editScope(scope, now) {
  delete scope.last_failure;
  for (const [name, pair] of Object.entries(scope.pairs)) {
    const retained = typeof now === "number" && Number.isFinite(now) ? memory(pair.history, now) : pair.history;
    pair.history = name !== scope.incumbent && lastOkOf(retained) === false ? [] : retained.filter(entry => entry[2]);
    pair.tests = 0;
  }
}

/** @param {unknown} value */
function isPairOrNull(value) {
  return value === null || (typeof value === "string" && value.length > 0);
}

/**
 * Whether a selection receipt belongs to this run: the same workflow, run, attempt, generation,
 * mode and scope, a valid role and incumbent object, and the pair AWF's own selection record names.
 * @param {Record<string, any> | null | undefined} receipt
 * @param {RunEvidence} run
 */
function receiptBound(receipt, run) {
  const inc = receipt?.incumbent;
  const validIncumbent = !!inc && typeof inc === "object" && !Array.isArray(inc) && isPairOrNull(inc.before) && isPairOrNull(inc.after);
  return (
    !!receipt &&
    receipt.workflow === run.workflow &&
    receipt.run?.id === run.run.id &&
    receipt.run?.attempt === run.run.attempt &&
    receipt.generation === run.generation &&
    receipt.mode === "live" &&
    receipt.scope === run.scope &&
    LIVE_ROLES.has(receipt.role) &&
    validIncumbent &&
    typeof receipt.selected === "string" &&
    receipt.selected.length > 0 &&
    receipt.selected === run.pair
  );
}

/**
 * Record one counted outcome in `scope`, advancing `scope.seq`.
 * @param {ScopeRecord} scope
 * @param {string} pairName
 * @param {string} at
 * @param {RunCost} cost
 * @param {boolean} recordedOk
 */
function recordOutcome(scope, pairName, at, cost, recordedOk) {
  const pair = scope.pairs[pairName] || (scope.pairs[pairName] = newPair(at));
  pair.seen = at;
  scope.seq += 1;
  pair.history.push([scope.seq, at, recordedOk, cost.credits ?? null, cost.model_credits ?? null, cost.tokens ?? null]);
}

/**
 * Apply an incumbent promotion from a bound live selection receipt only when the decision still
 * matches the current incumbent and the proposed incumbent's newest retained counted outcome
 * is not a failure (including the current run's own counted outcome).
 * @param {ScopeRecord} scope
 * @param {Record<string, any>} receipt
 * @param {string} at
 */
function maybePromoteIncumbent(scope, receipt, at) {
  const { before, after } = receipt.incumbent;
  if (before !== scope.incumbent || after === before) return;
  if (after !== null) {
    const afterPair = scope.pairs[after];
    if (afterPair && lastOkOf(memory(afterPair.history, seconds(at))) === false) return;
  }
  scope.incumbent = after;
  if (after !== null && scope.pairs[after]) scope.pairs[after].tests = 0;
}

/**
 * Prune to the bounds and recompute each pair's derived fields as of `at`.
 * @param {HistoryState} state
 * @param {string} at
 * @param {typeof BOUNDS} bounds
 */
function refresh(state, at, bounds) {
  const now = seconds(at);
  for (const scope of Object.values(state.scopes)) {
    if (!lastFailure(scope, now)) delete scope.last_failure;
    for (const pair of Object.values(scope.pairs)) {
      pair.history = memory(pair.history, now).slice(-bounds.history);
      const { credits, modelCredits, bills } = averages(pair.history);
      pair.credits = credits;
      pair.model_credits = modelCredits;
      pair.bills = bills;
      const { wins, losses } = counts(pair.history, scope.seq);
      pair.summary = { runs: pair.history.length, rate: rate(wins, losses, false), hopeful: rate(wins, losses, true), last_ok: lastOkOf(pair.history) };
    }
  }
  /** @param {ScopeRecord} scope @returns {Array<[string, string]>} */
  const droppable = scope =>
    Object.entries(scope.pairs)
      .filter(([name]) => name !== scope.incumbent)
      .map(([name, pair]) => [pair.seen, name]);
  /** @param {string[][]} items */
  const least = items => items.reduce((best, item) => (compareTuples(item, best) < 0 ? item : best));
  for (const scope of Object.values(state.scopes)) {
    while (Object.keys(scope.pairs).length > bounds.pairs) {
      const candidates = droppable(scope);
      if (candidates.length === 0) break;
      delete scope.pairs[least(candidates)[1]];
    }
  }
  while (sizeOf(state) > bounds.state_bytes) {
    const candidates = Object.entries(state.scopes).flatMap(([key, scope]) => droppable(scope).map(([seen, name]) => [seen, name, key]));
    if (candidates.length === 0) break;
    const [, name, key] = least(candidates);
    delete state.scopes[key].pairs[name];
  }
}

/**
 * @param {string[]} left
 * @param {string[]} right
 */
function compareTuples(left, right) {
  for (let i = 0; i < left.length; i += 1) {
    if (left[i] < right[i]) return -1;
    if (left[i] > right[i]) return 1;
  }
  return 0;
}

/**
 * runs.jsonl after a write: the newest lines within the line bound, then the byte bound (each
 * line's bytes plus a newline).
 * @param {RunLine[]} runs
 * @param {Partial<typeof BOUNDS>} [overrides]
 */
function trimRuns(runs, overrides = {}) {
  const bounds = { ...BOUNDS, ...overrides };
  let kept = runs.slice(-bounds.runs_lines);
  while (kept.length > 0 && kept.reduce((total, line) => total + sizeOf(line) + 1, 0) > bounds.runs_bytes) kept = kept.slice(1);
  return kept;
}

/**
 * Positive safe integer run numbers strictly above `minExclusive`.
 * @param {unknown} values
 * @param {number} minExclusive
 * @returns {Set<number>}
 */
function validRunNumbers(values, minExclusive) {
  /** @type {Set<number>} */
  const unique = new Set();
  if (!Array.isArray(values)) return unique;
  for (const value of values) {
    if (Number.isSafeInteger(value) && value > 0 && value > minExclusive) unique.add(value);
  }
  return unique;
}

/**
 * Initialize mutable window sets from persisted state, failing closed if a persisted
 * `unexplained_window` still carries the retired `unverified` key.
 * @param {Pick<HistoryState, "reset_after_run" | "unexplained_window">} state
 */
function initUnexplainedWindow(state) {
  const reset = state.reset_after_run;
  const raw = state.unexplained_window;
  if (hasRetiredUnexplainedUnverified(raw)) {
    throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} contains retired unexplained_window.unverified`);
  }
  const runs = validRunNumbers(raw?.runs, reset);
  /** @type {Set<number>} */
  const charged = new Set();
  for (const n of validRunNumbers(raw?.charged, reset)) {
    if (runs.has(n)) charged.add(n);
  }
  return { runs, charged };
}

/**
 * Bound the sliding window to the newest `maxWindow` distinct eligible runs above `resetAfterRun`.
 * @param {{ runs: Set<number>, charged: Set<number> }} win
 * @param {number} resetAfterRun
 * @param {number} maxWindow
 * @returns {{ runs: number[], charged: number[] }}
 */
function finalizeUnexplainedWindow(win, resetAfterRun, maxWindow) {
  const runs = [...win.runs]
    .filter(n => Number.isSafeInteger(n) && n > 0 && n > resetAfterRun)
    .sort((a, b) => a - b)
    .slice(-maxWindow);
  const runSet = new Set(runs);
  const charged = [...win.charged].filter(n => runSet.has(n)).sort((a, b) => a - b);
  return { runs, charged };
}

/**
 * The active window (newest UNEXPLAINED_WINDOW runs and their charges) of a persisted state.
 * @param {Pick<HistoryState, "reset_after_run" | "unexplained_window">} state
 */
function activeUnexplainedWindow(state) {
  return finalizeUnexplainedWindow(initUnexplainedWindow(state), state.reset_after_run, UNEXPLAINED_WINDOW);
}

/**
 * Apply one finished run. Returns the new state and the lines to append to runs.jsonl; the
 * inputs are not modified.
 * @param {HistoryState} input
 * @param {RunLine[]} runs
 * @param {RunEvidence} run
 * @param {{ bounds?: Partial<typeof BOUNDS> }} [options]
 * @returns {{ state: HistoryState, lines: RunLine[] }}
 */
function applyRun(input, runs, run, options = {}) {
  const bounds = { ...BOUNDS, ...(options.bounds || {}) };
  /** @type {HistoryState} */
  const state = structuredClone(input);
  const { at } = run;
  const { id, number } = run.run;
  /** @type {RunLine[]} */
  const lines = [];

  /**
   * @param {string | null} note
   * @param {Partial<RunLine>} [fields]
   * @returns {RunLine}
   */
  const line = (note, fields = {}) => ({
    run: id,
    number,
    attempt: null,
    at,
    generation: null,
    scope: null,
    mode: null,
    role: null,
    pair: null,
    outcome: null,
    credits: null,
    counted: false,
    unexplained: false,
    note,
    ...fields,
  });
  /** @param {string | null} note @param {Partial<RunLine>} [fields] */
  const own = (note, fields = {}) => line(note, { attempt: run.run.attempt, generation: run.generation, scope: run.scope, mode: "live", ...fields });
  const finish = (win = initUnexplainedWindow(state)) => {
    const window = finalizeUnexplainedWindow(win, state.reset_after_run, bounds.unexplained_window);
    const activeCharges = new Set(window.charged);
    // Late-reconciled and out-of-order runs can fall outside the finalized window.
    for (const entry of lines) {
      if (entry.unexplained) entry.unexplained = activeCharges.has(entry.number);
    }
    state.unexplained = window.charged.length;
    state.unexplained_window = window;
    state.last_run = lines.reduce((latest, entry) => Math.max(latest, entry.number), state.last_run);
    state.updated = { run: id, at };
    refresh(state, at, bounds);
    return { state, lines };
  };

  const hasReconciliation = (run.reconciliation !== undefined && run.reconciliation !== null) || typeof input.reconciled_through === "number" || Array.isArray(input.unresolved_runs);
  const baseReconciled = typeof state.reconciled_through === "number" ? state.reconciled_through : 0;
  const prevReconciled = Math.max(baseReconciled, state.reset_after_run);
  const prevUnresolved = new Set((Array.isArray(state.unresolved_runs) ? state.unresolved_runs : []).filter(n => Number.isInteger(n) && n > state.reset_after_run));

  /**
   * Persist bounded reconciliation coverage without advancing `reconciled_through` on fenced-off runs,
   * while clearing this run's own number if it was previously tracked as unresolved.
   */
  const preserveReconciliation = () => {
    if (!hasReconciliation) return;
    let ceiling = prevReconciled;
    let kept = [...prevUnresolved].filter(n => n !== number && n <= ceiling).sort((a, b) => a - b);
    if (kept.length > bounds.unresolved_runs) {
      const cutoff = kept[bounds.unresolved_runs];
      ceiling = Math.max(state.reset_after_run, Math.min(ceiling, cutoff - 1));
      kept = kept.slice(0, bounds.unresolved_runs).filter(n => n <= ceiling);
    }
    state.reconciled_through = ceiling;
    state.unresolved_runs = kept;
  };

  // Written before, perhaps on an attempt whose acknowledgment was lost.
  if (runs.some(entry => entry.run === id)) return { state, lines: [] };
  if (number <= state.reset_after_run) {
    lines.push(own("before_reset", { unexplained: false }));
    preserveReconciliation();
    return finish();
  }

  const win = initUnexplainedWindow(state);
  /** @param {number} runNumber @param {boolean} charged */
  const recordWindowRun = (runNumber, charged) => {
    if (!Number.isSafeInteger(runNumber) || runNumber <= 0 || runNumber <= state.reset_after_run) return;
    win.runs.add(runNumber);
    if (charged) win.charged.add(runNumber);
  };
  const { receipt } = run;
  const pairName = run.pair ?? null;
  const bound = receiptBound(receipt, run);
  const preSelectionNoAgent = !run.observation && run.pre_selection_failure === true && !receipt && !pairName;
  const environmentFailure = run.observation?.outcome === "failure" && run.environment === "YES" && run.threat_detected !== true;
  const unpairedEnvironmentFailure = pairName === null && environmentFailure;
  const attributionLossSkip = !!run.observation && (run.observation.outcome === "skip" ? ATTRIBUTION_LOSS_SKIPS.has(run.observation.reason ?? "") : pairName === null);
  // A live run that may have explored without a bound receipt, or that lost routing attribution,
  // charges the unexplained-run window so broken telemetry pauses exploration rather than burning
  // test budgets or aging out its own pause.
  const ownUnexplained = !unpairedEnvironmentFailure && (attributionLossSkip || (!preSelectionNoAgent && !bound && run.prepare?.explore_allowed !== false));

  if (state.generation === null) {
    state.generation = { hash: run.generation, since_run: number };
  } else if (run.generation !== state.generation.hash) {
    if (number <= state.generation.since_run) {
      lines.push(own("older_definition", { unexplained: ownUnexplained }));
      recordWindowRun(number, ownUnexplained);
      preserveReconciliation();
      return finish(win);
    }
    for (const scope of Object.values(state.scopes)) editScope(scope, seconds(at));
    state.generation = { hash: run.generation, since_run: number };
  }

  /**
   * @param {string | null} note
   * @param {Partial<RunLine>} [fields]
   * @param {boolean} [charged]
   */
  const finishOwn = (note, fields = {}, charged = false) => {
    lines.push(own(note, { ...fields, unexplained: charged }));
    recordWindowRun(number, charged);
    return finish(win);
  };

  // Compute the clamped reconciliation ceiling before charging newly covered runs so no charge
  // lands above the persisted ceiling where runs.jsonl eviction could later duplicate it.
  const verifiedScan = run.reconciliation?.verified === true;
  let finalCeiling = prevReconciled;
  /** @type {number[]} */
  let finalUnresolved = [];
  if (hasReconciliation) {
    const rec = run.reconciliation;
    const requestedCeiling = verifiedScan ? Math.max(prevReconciled, typeof rec?.ceiling === "number" && Number.isInteger(rec.ceiling) ? Math.min(number, rec.ceiling) : number) : prevReconciled;
    const writtenNumbers = new Set(runs.map(entry => entry.number));
    writtenNumbers.add(number);
    const resolved = new Set(Array.isArray(rec?.resolved) ? rec.resolved.filter(n => Number.isInteger(n) && n < number) : []);
    for (const other of run.listing || []) {
      if (other.number > state.reset_after_run && other.number < number && (prevUnresolved.has(other.number) || (verifiedScan && other.number > prevReconciled && other.number <= requestedCeiling))) {
        resolved.add(other.number);
      }
    }
    const nextUnresolved = new Set([...prevUnresolved].filter(n => !resolved.has(n) && !writtenNumbers.has(n)));
    let ceiling = requestedCeiling;
    if (verifiedScan) {
      for (const n of Array.isArray(rec?.unresolved) ? rec.unresolved : []) {
        if (Number.isInteger(n) && n > state.reset_after_run && n < number && n <= ceiling && !writtenNumbers.has(n) && !resolved.has(n)) {
          nextUnresolved.add(n);
        }
      }
    }
    let kept = [...nextUnresolved].filter(n => n <= ceiling).sort((a, b) => a - b);
    // Bound unresolved_runs without falsely marking dropped runs as reconciled.
    if (kept.length > bounds.unresolved_runs) {
      const cutoff = kept[bounds.unresolved_runs];
      ceiling = Math.max(state.reset_after_run, Math.min(ceiling, cutoff - 1));
      kept = kept.slice(0, bounds.unresolved_runs).filter(n => n <= ceiling);
    }
    finalCeiling = ceiling;
    finalUnresolved = kept;
  }

  // Completed runs that wrote no line are charged uniformly above the reset boundary.
  const written = new Set(runs.map(entry => entry.run));
  const sinceRun = state.generation.since_run;
  for (const other of [...(run.listing || [])].sort((left, right) => left.number - right.number)) {
    if (written.has(other.id) || other.id === id || other.number <= state.reset_after_run) continue;
    if (hasReconciliation) {
      // Never let an older writer consume a newer run (which may belong to a later generation),
      // and never charge a newly covered run above the final clamped ceiling.
      if (other.number >= number) continue;
      const tracked = prevUnresolved.has(other.number);
      if (!tracked && (!verifiedScan || other.number <= prevReconciled || other.number > finalCeiling)) continue;
    } else if (other.number <= sinceRun) {
      continue;
    }
    if (isSavedConclusion(other.conclusion)) {
      recordWindowRun(other.number, false);
      continue;
    }
    if (other.agent_ran) {
      lines.push(line("unsaved", { run: other.id, number: other.number, attempt: 1, unexplained: true }));
      recordWindowRun(other.number, true);
    } else {
      lines.push(line("no_agent", { run: other.id, number: other.number, attempt: 1, unexplained: false }));
      recordWindowRun(other.number, false);
    }
    written.add(other.id);
  }

  if (hasReconciliation) {
    state.reconciled_through = finalCeiling;
    state.unresolved_runs = finalUnresolved;
  }

  if (preSelectionNoAgent) {
    return finishOwn("no_agent");
  }
  const ensureScope = () => {
    let existing = state.scopes[run.scope];
    if (!existing) {
      if (Object.keys(state.scopes).length >= bounds.scopes) {
        /** @type {string | undefined} */
        let oldest;
        let oldestSeen = "";
        for (const [key, candidate] of Object.entries(state.scopes)) {
          const seen = Object.values(candidate.pairs).reduce((latest, pair) => (pair.seen > latest ? pair.seen : latest), "");
          if (oldest === undefined || seen < oldestSeen) {
            oldest = key;
            oldestSeen = seen;
          }
        }
        if (oldest !== undefined) delete state.scopes[oldest];
      }
      existing = state.scopes[run.scope] = newScope();
    }
    return existing;
  };

  const promotion = bound ? receipt?.incumbent : null;
  const target = promotion?.after != null && promotion.after !== promotion.before ? state.scopes[run.scope]?.pairs[promotion.after] : undefined;
  const untriedTarget = promotion?.after != null && promotion.after !== promotion.before && (target?.history.length === 0 || (!target && promotion.before !== null));
  /** @type {string | null} */
  const role = bound && receipt ? receipt.role : null;
  if (role === "test" && pairName !== null) {
    const scope = ensureScope();
    const pair = scope.pairs[pairName] || (scope.pairs[pairName] = newPair(at));
    pair.tests += 1;
    pair.seen = at;
  }
  if (!run.observation) {
    return finishOwn("no_agent", { role, pair: pairName }, ownUnexplained);
  }

  const applyReceiptPromotion = (ordinaryRecovery = false) => {
    if (!bound || !receipt) return;
    const { before, after } = receipt.incumbent;
    if (before === after) return;
    if (untriedTarget && !ordinaryRecovery) return;
    const scope = state.scopes[run.scope] || (after !== null ? ensureScope() : null);
    if (scope) maybePromoteIncumbent(scope, receipt, at);
  };

  const { observation } = run;
  const cost = run.cost || {};
  const noVerdict = observation.outcome === "failure" && !run.threat_detected && run.environment !== "NO" && !environmentFailure;
  if (unpairedEnvironmentFailure || (bound && (environmentFailure || noVerdict))) {
    applyReceiptPromotion();
    return finishOwn(noVerdict ? "no_verdict" : "environment_failure", { role, pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null });
  }
  // A verdict on a pair the records do not name cannot count for any pair.
  if (observation.outcome === "skip" || pairName === null) {
    applyReceiptPromotion();
    const note = observation.outcome === "skip" ? (observation.reason ?? null) : "unknown_evidence";
    return finishOwn(note, { role, pair: pairName, outcome: "skip", credits: cost.credits ?? null }, ownUnexplained);
  }
  if (!bound) {
    return finishOwn(receipt ? "receipt_mismatch" : "receipt_missing", { pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null }, ownUnexplained);
  }
  const recordedOk = observation.outcome === "success" && run.quality !== "NO";
  const servesTarget = role === "serve" && promotion?.after === pairName;
  const ordinaryRecovery = recordedOk && servesTarget && receipt?.ordinary === pairName && (promotion?.before === null || !target);
  // A stale serve is not a gated test and cannot make an untried challenger eligible for promotion.
  if (untriedTarget && servesTarget && recordedOk && !ordinaryRecovery) {
    return finishOwn("untried_promotion", { role, pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null }, false);
  }
  const scope = ensureScope();
  const previous = lastFailure(scope, seconds(at));
  const limit = observation.outcome === "failure" ? (run.limit ?? null) : null;
  if (recordedOk) delete scope.last_failure;
  else scope.last_failure = { pair: pairName, at, limit, repeated: previous !== null && previous.limit !== "credits" };
  recordOutcome(scope, pairName, at, cost, recordedOk);
  applyReceiptPromotion(ordinaryRecovery);
  return finishOwn(null, { role, pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null, counted: true, ...(recordedOk ? {} : { limit }) }, false);
}

module.exports = {
  BOUNDS,
  NOTES,
  activeUnexplainedWindow,
  applyRun,
  averages,
  counts,
  editScope,
  emptyState,
  isValidUnexplainedWindow,
  lastFailure,
  lastOkOf,
  memory,
  rate,
  receiptBound,
  tokenAverages,
  trimRuns,
};
