// @ts-check
"use strict";

/**
 * The routing history's reducer: applies one finished run to a workflow's `state.json` and
 * `runs.jsonl` on its `memory/adaptive-routing/<workflow>` branch.
 *
 * This is the reference bandit's record() with the v2 product rules (gh-aw adaptive routing):
 * a run counts only once, behind the reset and generation fences; a live run counts only with a
 * selection receipt bound to it; a suspended pair settles on any result; and the state keeps
 * each pair's newest 50 outcomes within 60 days. The oracle vectors in
 * fixtures/routing-history/aw2-reducer.json pin every result. The function is pure, so the save
 * loop can re-apply it to the newest files when another writer moved the branch.
 */

const { isSavedConclusion } = require("./routing_save_guard.cjs");

const DAY_SECONDS = 86400;
const MEMORY_RUNS = 50;
const MEMORY_SECONDS = 60 * DAY_SECONDS;
const UNEXPLAINED_WINDOW = 50;
const PRIOR_WINS = 4.5;
const PRIOR_LOSSES = 0.5;
const CAP = 0.999;
const DECAY = 0.98;
const STREAK_NEW = 3;
const STREAK_PROVEN = 5;
const PROVEN_RUNS = 20;

/** Contract 5's bounds. Sizes are UTF-8 bytes of JSON.stringify output. */
const BOUNDS = Object.freeze({ history: MEMORY_RUNS, pairs: 32, scopes: 4, state_bytes: 512 * 1024, runs_lines: 500, runs_bytes: 512 * 1024, unresolved_runs: 200, unexplained_window: UNEXPLAINED_WINDOW });

/** Notes on runs.jsonl lines that did not count, besides the observation's skip reasons. */
const NOTES = Object.freeze(["before_reset", "older_definition", "unsaved", "no_agent", "receipt_missing", "receipt_mismatch", "awaiting_success", "environment_failure"]);
const LIVE_ROLES = new Set(["serve", "test", "probe", "ordinary"]);

/**
 * @typedef {[number, string, boolean, number | null, number | null, (number | null)[] | null]} HistoryEntry
 * @typedef {{ since_seq: number, pending: number }} Suspension
 * @typedef {{ history: HistoryEntry[], credits: number | null, model_credits: number | null, bills: number, streak: number, tests: number, suspended: Suspension | null, seen: string, summary: { runs: number, rate: number, hopeful: number } | null }} PairRecord
 * @typedef {{ incumbent: string | null, last_role: string | null, last_live_role?: string | null, last_reason?: string, last_success_seq: number, pairs: Record<string, PairRecord> }} ScopeRecord
 * @typedef {{ count: number, through: number, possible_duplicate_range?: [number, number] }} UnexplainedLegacy
 * @typedef {{ runs: number[], charged: number[], unverified?: number[], legacy?: UnexplainedLegacy }} UnexplainedWindow
 * @typedef {{ v: number, workflow: string, seq: number, generation: { hash: string, since_run: number } | null, reset_after_run: number, last_run: number, reconciled_through?: number, unresolved_runs?: number[], unexplained: number, unexplained_window?: UnexplainedWindow, scopes: Record<string, ScopeRecord>, updated: { run: string | null, at: string } | null }} HistoryState
 * @typedef {{ run: string, number: number, attempt: number | null, at: string, generation: string | null, scope: string | null, mode: string | null, role: string | null, pair: string | null, outcome: string | null, credits: number | null, counted: boolean, unexplained?: boolean, note: string | null, reason?: string, capacity?: number, quality?: string, environment?: string, errors?: string[] }} RunLine
 * @typedef {{ credits?: number | null, model_credits?: number | null, tokens?: (number | null)[] | null }} RunCost
 * @typedef {{ id: string, number: number, conclusion: string, agent_ran?: boolean | null, generation?: string | null }} ListedRun
 * @typedef {{ verified: boolean, ceiling?: number, unresolved?: number[], resolved?: number[] }} ReconciliationCoverage
 * @typedef {{ workflow: string, run: { id: string, number: number, attempt: number }, at: string, generation: string, mode: string, scope: string, observation: { outcome: string, reason?: string } | null, pair: string | null, cost?: RunCost | null, receipt?: Record<string, any> | null, prepare?: { explore_allowed?: boolean } | null, quality?: string | null, environment?: string | null, pre_selection_failure?: boolean, listing?: ListedRun[], reconciliation?: ReconciliationCoverage | null }} RunEvidence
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

/**
 * Discounted wins and losses: the newest entry weighs 1 and each earlier one 0.98 times the next.
 * @param {HistoryEntry[]} entries
 */
function counts(entries) {
  let wins = 0;
  let losses = 0;
  for (let k = 0; k < entries.length; k += 1) {
    const weight = Math.pow(DECAY, k);
    const ok = entries[entries.length - 1 - k][2];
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
  return { v: 2, workflow, seq: 0, generation: null, reset_after_run: 0, last_run: 0, unexplained: 0, scopes: {}, updated: null };
}

/** @param {string} at @returns {PairRecord} */
function newPair(at) {
  return { history: [], credits: null, model_credits: null, bills: 0, streak: 0, tests: 0, suspended: null, seen: at, summary: null };
}

/** @returns {ScopeRecord} */
function newScope() {
  return { incumbent: null, last_role: null, last_success_seq: 0, pairs: {} };
}

/**
 * The bandit's edit rule, for a new definition: keep successes, drop failures, and clear
 * streaks, tests and suspensions.
 * @param {ScopeRecord} scope
 */
function editScope(scope) {
  delete scope.last_reason;
  for (const pair of Object.values(scope.pairs)) {
    pair.history = pair.history.filter(entry => entry[2]);
    pair.streak = 0;
    pair.tests = 0;
    pair.suspended = null;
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
  const validRole = run.mode === "live" ? LIVE_ROLES.has(receipt?.role) : receipt?.role === "observe";
  const inc = receipt?.incumbent;
  const validIncumbent = run.mode !== "live" || (!!inc && typeof inc === "object" && !Array.isArray(inc) && isPairOrNull(inc.before) && isPairOrNull(inc.after));
  return (
    !!receipt &&
    receipt.workflow === run.workflow &&
    receipt.run?.id === run.run.id &&
    receipt.run?.attempt === run.run.attempt &&
    receipt.generation === run.generation &&
    receipt.mode === run.mode &&
    receipt.scope === run.scope &&
    validRole &&
    validIncumbent &&
    typeof receipt.selected === "string" &&
    receipt.selected.length > 0 &&
    receipt.selected === run.pair
  );
}

/**
 * The base model of a pair: everything before `@` (or the whole string if no `@` is present).
 * A suspension covers every effort of its base.
 * @param {string} pairName
 */
function baseOf(pairName) {
  const at = pairName.lastIndexOf("@");
  return at >= 0 ? pairName.slice(0, at) : pairName;
}

/**
 * Fold one outcome into a pair, as the bandit's record() does. Returns whether it counted.
 * @param {HistoryState} state
 * @param {ScopeRecord} scope
 * @param {string} pairName
 * @param {boolean} ok
 * @param {string} at
 * @param {RunCost} cost
 * @param {Array<[string, string]>} events
 * @param {boolean} [recordedOk]
 */
function recordOutcome(state, scope, pairName, ok, at, cost, events, recordedOk = ok) {
  const pair = scope.pairs[pairName] || (scope.pairs[pairName] = newPair(at));
  pair.seen = at;
  /** @returns {HistoryEntry} */
  const entry = () => {
    state.seq += 1;
    return [state.seq, at, recordedOk, cost.credits ?? null, cost.model_credits ?? null, cost.tokens ?? null];
  };
  const suspended = pair.suspended;
  if (suspended !== null) {
    // The pending failures are the newest entries, unless pruning has already removed some.
    const pending = Math.min(suspended.pending, pair.history.length);
    if (ok) {
      pair.history = [...pair.history.slice(0, pair.history.length - pending), entry()];
      pair.suspended = null;
      pair.streak = 0;
      scope.last_success_seq = state.seq;
      events.push([pairName, "back"]);
      return true;
    }
    if (scope.last_success_seq > suspended.since_seq) {
      pair.history = [...pair.history.slice(pair.history.length - pending), entry()];
      pair.suspended = null;
      pair.streak = 0;
      events.push([pairName, "broken"]);
      return true;
    }
    return false;
  }
  // A suspension covers every effort of its base model, so another effort of a suspended base
  // settles the suspended sibling(s) when it runs (e.g. after the original effort left the rank).
  const targetBase = baseOf(pairName);
  /** @type {Array<{ record: PairRecord, suspended: Suspension }>} */
  const siblings = [];
  for (const [name, candidate] of Object.entries(scope.pairs)) {
    if (name !== pairName && candidate.suspended !== null && baseOf(name) === targetBase) {
      siblings.push({ record: candidate, suspended: candidate.suspended });
    }
  }
  if (siblings.length > 0) {
    if (ok) {
      for (const { record, suspended: siblingSuspended } of siblings) {
        const pending = Math.min(siblingSuspended.pending, record.history.length);
        record.history = record.history.slice(0, record.history.length - pending);
        record.suspended = null;
        record.streak = 0;
      }
      pair.history.push(entry());
      pair.streak = 0;
      scope.last_success_seq = state.seq;
      events.push([pairName, "back"]);
      return true;
    }
    const dueSiblings = siblings.filter(({ suspended: siblingSuspended }) => scope.last_success_seq > siblingSuspended.since_seq);
    if (dueSiblings.length > 0) {
      for (const { record, suspended: siblingSuspended } of dueSiblings) {
        const pending = Math.min(siblingSuspended.pending, record.history.length);
        record.history = record.history.slice(record.history.length - pending);
        record.suspended = null;
        record.streak = 0;
      }
      pair.history.push(entry());
      pair.streak = 0;
      events.push([pairName, "broken"]);
      return true;
    }
    return false;
  }
  pair.history.push(entry());
  if (ok) {
    pair.streak = 0;
    scope.last_success_seq = state.seq;
    return true;
  }
  pair.streak += 1;
  const runs = memory(pair.history, seconds(at)).length;
  if (pair.streak >= (runs <= PROVEN_RUNS ? STREAK_NEW : STREAK_PROVEN)) {
    pair.suspended = { since_seq: state.seq, pending: pair.streak };
    if (scope.incumbent === pairName) scope.incumbent = null;
    events.push([pairName, "suspended"]);
  }
  return true;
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
    for (const pair of Object.values(scope.pairs)) {
      pair.history = memory(pair.history, now).slice(-bounds.history);
      const { credits, modelCredits, bills } = averages(pair.history);
      pair.credits = credits;
      pair.model_credits = modelCredits;
      pair.bills = bills;
      const { wins, losses } = counts(pair.history);
      pair.summary = { runs: pair.history.length, rate: rate(wins, losses, false), hopeful: rate(wins, losses, true) };
    }
  }
  /** @param {ScopeRecord} scope @returns {Array<[string, string]>} */
  const droppable = scope =>
    Object.entries(scope.pairs)
      .filter(([name, pair]) => name !== scope.incumbent && pair.suspended === null)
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
 * Unique positive run numbers strictly above `minExclusive`, sorted ascending.
 * @param {unknown} values
 * @param {number} minExclusive
 * @returns {number[]}
 */
function sortedRunNumbers(values, minExclusive) {
  if (!Array.isArray(values)) return [];
  /** @type {Set<number>} */
  const unique = new Set();
  for (const value of values) {
    if (Number.isSafeInteger(value) && value > 0 && value > minExclusive) unique.add(value);
  }
  return [...unique].sort((a, b) => a - b);
}

/**
 * Initialize mutable sliding-window state from persisted `state.unexplained_window`, or carry
 * forward any non-zero pre-window `state.unexplained` count anchored at the highest pre-cutover
 * run number so it stays active until 50 verified post-cutover runs displace it.
 * @param {HistoryState} state
 * @param {number} cutoverRun
 * @returns {{ runs: Set<number>, charged: Set<number>, unverified: Set<number>, legacy: UnexplainedLegacy | null }}
 */
function initUnexplainedWindow(state, cutoverRun) {
  const reset = state.reset_after_run;
  const raw = state.unexplained_window;
  const runs = new Set(sortedRunNumbers(raw?.runs, reset));
  const charged = new Set(sortedRunNumbers(raw?.charged, reset).filter(n => runs.has(n)));
  const unverified = new Set(sortedRunNumbers(raw?.unverified, reset).filter(n => !runs.has(n)));
  const rawLegacy = raw?.legacy;
  /** @type {UnexplainedLegacy | null} */
  let legacy = null;
  if (rawLegacy && Number.isSafeInteger(rawLegacy.count) && rawLegacy.count > 0 && Number.isSafeInteger(rawLegacy.through) && rawLegacy.through >= 0 && !(reset > 0 && rawLegacy.through <= reset)) {
    legacy = { ...rawLegacy };
  }
  const extra = state.unexplained - charged.size - unverified.size - (legacy?.count ?? 0);
  if (Number.isSafeInteger(state.unexplained) && extra > 0) {
    // Older writers can update only the scalar. Fence the extra charges, as at
    // initial migration, so runs from before this save cannot age them.
    const through = sortedRunNumbers([cutoverRun - 1, state.last_run, state.reconciled_through, legacy?.through], 0).at(-1) ?? 0;
    if (reset === 0 || through > reset) {
      const previousRange = legacy?.possible_duplicate_range;
      legacy = { ...legacy, count: (legacy?.count ?? 0) + extra, through };
      // Below the old reconciliation floor, any remaining obligation was already
      // tracked as unresolved. Above the last saved run, no charge could have landed.
      const firstUnproven = Math.max(reset, state.reconciled_through ?? 0) + 1;
      if (firstUnproven <= state.last_run) {
        legacy.possible_duplicate_range = [Math.min(firstUnproven, previousRange?.[0] ?? firstUnproven), Math.max(state.last_run, previousRange?.[1] ?? state.last_run)];
      }
    }
  }
  return { runs, charged, unverified, legacy };
}

/**
 * Bound the sliding window to the newest `maxWindow` distinct verified current-definition runs
 * and expire any unverified-definition or carried-forward legacy entries displaced by `maxWindow`
 * strictly newer verified runs.
 * @param {{ runs: Set<number>, charged: Set<number>, unverified: Set<number>, legacy: UnexplainedLegacy | null }} win
 * @param {number} resetAfterRun
 * @param {number} maxWindow
 * @returns {{ window: UnexplainedWindow, count: number }}
 */
function finalizeUnexplainedWindow(win, resetAfterRun, maxWindow) {
  const runs = [...win.runs]
    .filter(n => Number.isSafeInteger(n) && n > 0 && n > resetAfterRun)
    .sort((a, b) => a - b)
    .slice(-maxWindow);
  const runSet = new Set(runs);
  const charged = [...win.charged].filter(n => runSet.has(n)).sort((a, b) => a - b);
  // Once `runs` holds `maxWindow` verified runs, any run number strictly below `runs[0]` has at
  // least `maxWindow` strictly newer verified runs and is displaced.
  const cutoff = runs.length >= maxWindow ? runs[0] : 0;
  const unverified = [...win.unverified]
    .filter(n => Number.isSafeInteger(n) && n > 0 && n > resetAfterRun && !runSet.has(n) && n >= cutoff)
    .sort((a, b) => a - b)
    .slice(-maxWindow);
  const legacy = win.legacy && win.legacy.count > 0 && !(resetAfterRun > 0 && win.legacy.through <= resetAfterRun) && (cutoff === 0 || win.legacy.through >= cutoff) ? win.legacy : null;
  /** @type {UnexplainedWindow} */
  const serialized = { runs, charged };
  if (unverified.length > 0) serialized.unverified = unverified;
  if (legacy) serialized.legacy = legacy;
  const count = charged.length + unverified.length + (legacy ? legacy.count : 0);
  return { window: serialized, count };
}

/**
 * Apply one finished run. Returns the new state and the lines to append to runs.jsonl; the
 * inputs are not modified.
 * @param {HistoryState} input
 * @param {RunLine[]} runs
 * @param {RunEvidence} run
 * @param {{ bounds?: Partial<typeof BOUNDS>, events?: Array<[string, string]> }} [options]
 * @returns {{ state: HistoryState, lines: RunLine[] }}
 */
function applyRun(input, runs, run, options = {}) {
  const bounds = { ...BOUNDS, ...(options.bounds || {}) };
  const events = options.events || [];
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
  const own = (note, fields = {}) => line(note, { attempt: run.run.attempt, generation: run.generation, scope: run.scope, mode: run.mode, ...fields });
  const finish = () => {
    /** @type {Record<string, unknown>} */
    const rawState = state;
    delete rawState.first_write_run;
    delete rawState.unresolved_run_ids;
    delete rawState.unresolved_lookup_cursor;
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
  if (state.generation === null) {
    state.generation = { hash: run.generation, since_run: number };
  } else if (run.generation !== state.generation.hash) {
    if (number <= state.generation.since_run) {
      lines.push(own("older_definition", { unexplained: false }));
      preserveReconciliation();
      return finish();
    }
    for (const scope of Object.values(state.scopes)) editScope(scope);
    state.unexplained = 0;
    delete state.unexplained_window;
    state.generation = { hash: run.generation, since_run: number };
  }

  const win = initUnexplainedWindow(state, number);
  /** @param {number} runNumber @param {boolean} charged */
  const recordVerifiedWindowRun = (runNumber, charged) => {
    if (!Number.isSafeInteger(runNumber) || runNumber <= 0 || runNumber <= state.reset_after_run) return;
    win.runs.add(runNumber);
    win.unverified.delete(runNumber);
    if (charged) win.charged.add(runNumber);
  };
  /** @param {number} runNumber */
  const recordUnverifiedWindowCharge = runNumber => {
    if (!Number.isSafeInteger(runNumber) || runNumber <= 0 || runNumber <= state.reset_after_run || win.runs.has(runNumber)) return;
    win.unverified.add(runNumber);
  };
  /**
   * Record this run's own line in runs.jsonl and update the sliding window before finalizing.
   * Reconciles each newly emitted candidate charge's `unexplained` flag against the finalized
   * window so late-reconciled or out-of-order runs outside the newest 50 never falsely report a charge.
   * @param {string | null} note
   * @param {Partial<RunLine>} [fields]
   * @param {boolean} [charged]
   */
  const finishOwn = (note, fields = {}, charged = false) => {
    lines.push(own(note, { ...fields, unexplained: charged }));
    recordVerifiedWindowRun(number, charged);
    const finalized = finalizeUnexplainedWindow(win, state.reset_after_run, bounds.unexplained_window);
    const activeCharges = new Set([...finalized.window.charged, ...(finalized.window.unverified || [])]);
    for (const entry of lines) {
      if (entry.unexplained) entry.unexplained = activeCharges.has(entry.number);
    }
    state.unexplained = finalized.count;
    state.unexplained_window = finalized.window;
    return finish();
  };

  // Compute the clamped reconciliation ceiling before charging newly covered runs so no charge
  // lands above the persisted ceiling where runs.jsonl eviction could later duplicate it.
  const verifiedScan = run.reconciliation?.verified === true;
  // Keep a missing save that might already be in the unidentified legacy count
  // unresolved until the legacy count ages out, rather than charging it twice.
  const possibleDuplicates = win.legacy?.possible_duplicate_range;
  const ambiguousLegacySave = (/** @type {ListedRun} */ other) => {
    return (
      possibleDuplicates !== undefined &&
      other.number >= possibleDuplicates[0] &&
      other.number <= possibleDuplicates[1] &&
      other.agent_ran === true &&
      !isSavedConclusion(other.conclusion) &&
      (!other.generation || other.generation === run.generation)
    );
  };
  let finalCeiling = prevReconciled;
  /** @type {number[]} */
  let finalUnresolved = [];
  if (hasReconciliation) {
    const rec = run.reconciliation;
    const requestedCeiling = verifiedScan ? Math.max(prevReconciled, typeof rec?.ceiling === "number" && Number.isInteger(rec.ceiling) ? Math.min(number, rec.ceiling) : number) : prevReconciled;
    const writtenNumbers = new Set(runs.map(entry => entry.number));
    writtenNumbers.add(number);
    const resolved = new Set(Array.isArray(rec?.resolved) ? rec.resolved.filter(n => Number.isInteger(n) && n < number) : []);
    const ambiguous = [];
    for (const other of run.listing || []) {
      if (other.number > state.reset_after_run && other.number < number && (prevUnresolved.has(other.number) || (verifiedScan && other.number > prevReconciled && other.number <= requestedCeiling))) {
        if (ambiguousLegacySave(other)) {
          resolved.delete(other.number);
          ambiguous.push(other.number);
        } else {
          resolved.add(other.number);
        }
      }
    }
    const nextUnresolved = new Set([...prevUnresolved].filter(n => !resolved.has(n) && !writtenNumbers.has(n)));
    let ceiling = requestedCeiling;
    if (verifiedScan) {
      for (const n of [...(Array.isArray(rec?.unresolved) ? rec.unresolved : []), ...ambiguous]) {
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

  // Completed runs that wrote no line are charged after the fences, in the right generation.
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
      if (ambiguousLegacySave(other)) continue;
    } else if (other.number <= sinceRun) {
      continue;
    }
    const otherGeneration = typeof other.generation === "string" && other.generation ? other.generation : null;
    if (isSavedConclusion(other.conclusion)) {
      if (otherGeneration === state.generation.hash) {
        recordVerifiedWindowRun(other.number, false);
      }
      continue;
    }
    if (hasReconciliation && otherGeneration && otherGeneration !== state.generation.hash) {
      lines.push(line("older_definition", { run: other.id, number: other.number, attempt: 1, generation: otherGeneration, unexplained: false }));
      written.add(other.id);
      continue;
    }
    if (other.agent_ran) {
      lines.push(line("unsaved", { run: other.id, number: other.number, attempt: 1, generation: otherGeneration, unexplained: true }));
      if (otherGeneration === state.generation.hash) {
        recordVerifiedWindowRun(other.number, true);
      } else {
        recordUnverifiedWindowCharge(other.number);
      }
    } else {
      lines.push(line("no_agent", { run: other.id, number: other.number, attempt: 1, generation: otherGeneration, unexplained: false }));
      if (otherGeneration === state.generation.hash) {
        recordVerifiedWindowRun(other.number, false);
      }
    }
    written.add(other.id);
  }

  if (hasReconciliation) {
    state.reconciled_through = finalCeiling;
    state.unresolved_runs = finalUnresolved;
  }

  const live = run.mode === "live";
  if (!run.observation && (!live || (run.pre_selection_failure === true && !run.receipt && !run.pair))) {
    return finishOwn("no_agent");
  }
  let scope = state.scopes[run.scope];
  if (!scope) {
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
    scope = state.scopes[run.scope] = newScope();
  }

  const { receipt } = run;
  const pairName = run.pair ?? null;
  const bound = receiptBound(receipt, run);
  /** @type {string | null} */
  let role = null;
  let ownUnexplained = false;
  if (!live) {
    role = "observe";
  } else if (bound && receipt) {
    role = receipt.role;
  } else if (!run.prepare || run.prepare.explore_allowed !== false) {
    // A live run that may have explored but left no bound receipt could be a lost test.
    ownUnexplained = true;
  }
  // An unknown live role counts as a test for the share rule.
  scope.last_role = role ?? "test";
  if (role === "test" && pairName !== null) {
    const pair = scope.pairs[pairName] || (scope.pairs[pairName] = newPair(at));
    pair.tests += 1;
    pair.seen = at;
  }
  if (!run.observation) {
    return finishOwn("no_agent", { role, pair: pairName }, ownUnexplained);
  }
  if (live && bound && receipt) {
    const { before, after } = receipt.incumbent;
    // Only a decision made on the current incumbent may switch it.
    if (before === scope.incumbent && after !== before) {
      scope.incumbent = after;
      if (scope.pairs[after]) scope.pairs[after].tests = 0;
    }
  }

  const { observation } = run;
  const cost = run.cost || {};
  // A verdict on a pair the records do not name cannot count for any pair.
  if (observation.outcome === "skip" || pairName === null) {
    const note = observation.outcome === "skip" ? (observation.reason ?? null) : "unknown_evidence";
    return finishOwn(note, { role, pair: pairName, outcome: "skip", credits: cost.credits ?? null }, ownUnexplained);
  }
  if (live && !bound) {
    return finishOwn(receipt ? "receipt_mismatch" : "receipt_missing", { pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null }, ownUnexplained);
  }
  if (observation.outcome === "failure" && run.environment === "YES") {
    return finishOwn("environment_failure", { role, pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null }, false);
  }
  const passed = observation.outcome === "success";
  const recordedOk = passed && run.quality !== "NO";
  const counted = recordOutcome(state, scope, pairName, passed, at, cost, events, recordedOk);
  return finishOwn(counted ? null : "awaiting_success", { role, pair: pairName, outcome: observation.outcome, credits: cost.credits ?? null, counted }, false);
}

module.exports = {
  BOUNDS,
  NOTES,
  applyRun,
  averages,
  counts,
  editScope,
  emptyState,
  memory,
  rate,
  receiptBound,
  tokenAverages,
  trimRuns,
};
