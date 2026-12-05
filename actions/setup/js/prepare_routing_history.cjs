// @ts-check
"use strict";

/**
 * Trusted pre-run prepare step for model-routing learning (AW-3, contract 2).
 *
 * Runs inside the `agent` job immediately before AWF starts. Reads `state.json`
 * from `memory/adaptive-routing/<workflow>`, verifies earlier saves via
 * `routing_save_guard.cjs`, computes quarter-hour test turns and `in_flight`
 * counts on overlapping workflows, writes the bounded JSON evidence summary to a
 * host path outside AWF's agent-visible mounts, and exports trusted outputs
 * (`routing_learning_explore_allowed`, `routing_learning_explore_reason`) for `push_routing_history`.
 */

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { ERR_CONFIG, ERR_VALIDATION } = require("./error_codes.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { BOUNDS, averages, counts, editScope, emptyState, memory, tokenAverages } = require("./routing_history.cjs");
const { LIST_PER_PAGE, checkRoutingSaveCoverage, fetchRecentWorkflowRuns, isEligibleRun, settledMinRunNumber } = require("./routing_save_guard.cjs");

const BRANCH_PREFIX = "memory/adaptive-routing/";
const STATE_FILE = "state.json";
const TURN_WINDOW_SECONDS = 900;
const STALE_SECONDS = 30 * 60;
const MAX_IN_FLIGHT_SECONDS = 24 * 60 * 60;
const RECENT_GAP_SECONDS = 5 * 60;
const UNEXPLAINED_STOP = 2;
const SUMMARY_PAIRS = 32;
const SUMMARY_BYTES = 16 * 1024;
const MAX_RERUN_ATTEMPT_LOOKUPS = 16;
const PRE_START_STATUSES = new Set(["requested", "pending", "queued"]);

const EXPLORE_REASONS = Object.freeze(["observe", "rerun", "earlier_run_unsaved", "stale_run", "listing_incomplete", "listing_failed", "before_reset", "older_definition", "unexplained_runs"]);
const VALID_MODES = new Set(["live", "observe"]);
const VALID_CONCURRENCY_MODES = new Set(["queued", "overlapping"]);
const VALID_LEVELS = new Set(["economy", "balanced", "robust", "auto"]);
const CONCRETE_LEVELS = new Set(["economy", "balanced", "robust"]);
const WORKFLOW_ID = /^[A-Za-z0-9][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)*$/;
const SCOPE_PART = /^[a-z0-9][a-z0-9-]*$/;
const GENERATION_HASH_RE = /^[0-9a-f]{64}:[0-9a-f]{64}$/;

/** @param {unknown} value @returns {value is Record<string, any>} */
const isRecord = value => value !== null && typeof value === "object" && !Array.isArray(value);

/** @param {string} iso */
const epochSeconds = iso => Math.floor(Date.parse(iso) / 1000);

/** @param {unknown} value */
const sizeOf = value => Buffer.byteLength(JSON.stringify(value), "utf8");

/** @param {Set<string>} denials */
const firstDenial = denials => EXPLORE_REASONS.find(r => denials.has(r)) || "clear";

/**
 * Whether a non-completed run can still hold an active live test. In overlapping mode, pre-start
 * runs older than STALE_SECONDS (30 min) are rejected as `stale_run` if they later start. In
 * either mode, any non-completed run older than max(24h, lookback) is treated as a stuck Actions
 * zombie rather than permanently occupying `in_flight` capacity. Untimed runs fail closed (active).
 * @param {any} run
 * @param {number} nowS
 * @param {number} lookbackS
 * @param {string} concurrencyMode
 */
function isActiveInFlightHolder(run, nowS, lookbackS, concurrencyMode) {
  if (run.status === "completed") return false;
  const createdS = typeof run.created_at === "string" ? epochSeconds(run.created_at) : NaN;
  if (!Number.isFinite(createdS)) return true;
  const ageS = nowS - createdS;
  if (concurrencyMode === "overlapping" && PRE_START_STATUSES.has(run.status) && ageS > STALE_SECONDS) return false;
  if (ageS > Math.max(MAX_IN_FLIGHT_SECONDS, lookbackS)) return false;
  return true;
}

/**
 * Pure turn and in-flight computation for AW-3 (contract 2, steps 1, 3, 4, 5 and 7).
 *
 * @param {{
 *   listing: { runs: any[], pages_verified?: boolean, reaches_start?: boolean, fetch_failed?: boolean } | null,
 *   this_run: { run_number: number, run_attempt: number, created_at: string },
 *   concurrency_mode?: string,
 *   max_run_time_minutes?: number,
 *   mode?: string,
 *   last_run?: number | null,
 *   default_branch?: string,
 *   now: string,
 *   reset_after_run?: number,
 *   reconciled_through?: number | null,
 *   unresolved_runs?: unknown,
 *   active_runs?: any[] | null,
 *   older_active_unknown?: boolean,
 * }} input
 * @param {number[]} [activeHoldersOut]
 */
function computeTurns(input, activeHoldersOut) {
  const {
    listing,
    this_run: thisRun,
    concurrency_mode: concurrencyMode = "overlapping",
    mode = "live",
    default_branch: defaultBranch = "main",
    max_run_time_minutes: maxRunTimeMinutes = 0,
    last_run: lastRun = null,
    reset_after_run: resetAfterRun = 0,
    reconciled_through: reconciledThrough = null,
    unresolved_runs: unresolvedRuns = [],
    active_runs: rawActiveRuns = [],
    older_active_unknown: rawOlderActiveUnknown = false,
  } = input;
  if (!VALID_CONCURRENCY_MODES.has(concurrencyMode)) throw new Error(`${ERR_VALIDATION}: Invalid concurrency_mode: ${concurrencyMode}`);
  if (!VALID_MODES.has(mode)) throw new Error(`${ERR_VALIDATION}: Invalid mode: ${mode}`);
  if (mode === "observe" && concurrencyMode === "queued") {
    return { allowed: false, turn: true, in_flight: 0, reason: "observe", used: [] };
  }
  if (!thisRun) throw new Error(`${ERR_VALIDATION}: this_run is required`);

  const nowS = epochSeconds(input.now);
  const createdS = epochSeconds(thisRun.created_at);
  const thisNum = thisRun.run_number;
  const thisAttempt = thisRun.run_attempt;
  const isStale = concurrencyMode === "overlapping" && nowS - createdS > STALE_SECONDS;

  if (listing == null) {
    const denials = new Set(["listing_failed"]);
    if (mode === "observe") denials.add("observe");
    if (thisAttempt !== 1) denials.add("rerun");
    if (isStale) denials.add("stale_run");
    return { allowed: false, turn: false, in_flight: 0, reason: firstDenial(denials), used: [] };
  }

  const activeRuns = rawActiveRuns ?? [];
  const reachesStart = Boolean(listing.reaches_start);
  /** @type {Map<number, any>} */
  const byNum = new Map();
  for (const r of listing.runs) if (!byNum.has(r.run_number)) byNum.set(r.run_number, r);
  const ordered = [...byNum.values()].sort((a, b) => a.run_number - b.run_number);
  const used = ordered.map(r => ({ run_number: r.run_number, created_at: r.created_at }));
  for (const r of activeRuns) if (!byNum.has(r.run_number)) used.push({ run_number: r.run_number, created_at: r.created_at });

  let hasUnsaved = false;
  let historyIncomplete = false;
  if (mode === "live") {
    const isNewHistory = reconciledThrough === null && lastRun === null && resetAfterRun === 0 && Array.isArray(unresolvedRuns) && unresolvedRuns.length === 0;
    /** @type {any} */
    const guardState = isNewHistory ? null : { last_run: lastRun ?? 0, reconciled_through: reconciledThrough, reset_after_run: resetAfterRun, unresolved_runs: unresolvedRuns };
    const coverage = checkRoutingSaveCoverage({
      state: guardState,
      runNumber: thisNum,
      defaultBranch,
      runs: listing.runs,
      pagesVerified: listing.pages_verified === true,
      reachesStart,
      activeRuns,
    });
    hasUnsaved = coverage.hasUnsaved;
    historyIncomplete = coverage.listingIncomplete;
  }

  const lookbackS = STALE_SECONDS + maxRunTimeMinutes * 60;
  const oldestCreatedS = ordered.length > 0 ? epochSeconds(ordered[0].created_at) : null;
  const reachesLookback = concurrencyMode !== "overlapping" || reachesStart || (oldestCreatedS !== null && nowS - oldestCreatedS >= lookbackS);
  const fetchFailed = Boolean(listing.fetch_failed);
  const isIncomplete = fetchFailed || listing.pages_verified !== true || historyIncomplete || !reachesLookback || Boolean(rawOlderActiveUnknown);

  const denials = new Set();
  if (mode === "observe") denials.add("observe");
  if (thisAttempt !== 1) denials.add("rerun");
  if (hasUnsaved) denials.add("earlier_run_unsaved");
  if (isStale) denials.add("stale_run");
  if (fetchFailed) denials.add("listing_failed");
  else if (isIncomplete) denials.add("listing_incomplete");
  const reason = firstDenial(denials);

  if (isIncomplete) {
    return { allowed: false, turn: false, in_flight: 0, reason, used };
  }

  // Merge non-completed sightings so an active re-run supersedes a completed attempt 1.
  /** @type {Map<number, any>} */
  const merged = new Map(byNum);
  for (const r of [...listing.runs.filter(x => x.status !== "completed"), ...activeRuns]) {
    const prev = merged.get(r.run_number);
    if (r.run_number < thisNum && r.status !== "completed" && (!prev || prev.status === "completed" || (r.run_attempt || 1) > (prev.run_attempt || 1))) {
      merged.set(r.run_number, r);
    }
  }
  const earlierEligible = [...merged.values()].filter(r => r.run_number < thisNum && isEligibleRun(r, defaultBranch)).sort((a, b) => a.run_number - b.run_number);

  if (concurrencyMode === "queued") {
    const activeNumbers = earlierEligible.filter(r => isActiveInFlightHolder(r, nowS, lookbackS, concurrencyMode)).map(r => r.run_number);
    if (activeHoldersOut) activeHoldersOut.push(...activeNumbers);
    return { allowed: reason === "clear", turn: true, in_flight: activeNumbers.length, reason, used };
  }

  /** @type {Map<number, any>} */
  const holders = new Map();
  for (const r of earlierEligible) {
    const qh = Math.floor(epochSeconds(r.created_at) / TURN_WINDOW_SECONDS);
    if (!holders.has(qh)) holders.set(qh, r);
  }
  const activeNumbers = [...holders.values()]
    .filter(r => isActiveInFlightHolder(r, nowS, lookbackS, concurrencyMode))
    .map(r => r.run_number)
    .sort((a, b) => a - b);
  if (activeHoldersOut) activeHoldersOut.push(...activeNumbers);

  let turn = false;
  const thisQh = Math.floor(createdS / TURN_WINDOW_SECONDS);
  if (!holders.has(thisQh)) {
    let lowerBound = reachesStart ? 0 : null;
    for (const r of ordered) {
      if (r.run_number < thisNum && Math.floor(epochSeconds(r.created_at) / TURN_WINDOW_SECONDS) < thisQh) {
        lowerBound = lowerBound === null ? r.run_number : Math.max(lowerBound, r.run_number);
      }
    }
    if (lowerBound !== null) {
      let prev = lowerBound;
      let recentGap = false;
      for (const [num, cS] of [
        ...ordered.filter(r => r.run_number > lowerBound && r.run_number < thisNum).map(r => /** @type {[number, number]} */ [r.run_number, epochSeconds(r.created_at)]),
        /** @type {[number, number]} */ [thisNum, createdS],
      ]) {
        if (num > prev + 1 && nowS - cS <= RECENT_GAP_SECONDS) {
          recentGap = true;
          break;
        }
        prev = num;
      }
      turn = !recentGap;
    }
  }

  return { allowed: reason === "clear", turn, in_flight: activeNumbers.length, reason, used };
}

/**
 * Build the Contract 2 evidence summary for AWF from a read `state.json` (or `null` for a
 * known new history) and the prepare step's turn/exploration calculation.
 *
 * @param {{
 *   state: import("./routing_history.cjs").HistoryState | null,
 *   run: { workflow: string, run: { id: string, number: number, attempt: number }, at: string, generation: string, mode: string, scope: string },
 *   level: string,
 *   explore?: { allowed?: boolean, reason?: string, mode?: string, share?: boolean, turn?: boolean, in_flight?: number } | null,
 * }} options
 */
function buildSummary({ state: inputState, run, level, explore = null }) {
  const state = inputState ? structuredClone(inputState) : emptyState(run.workflow);
  const beforeReset = typeof state.reset_after_run === "number" && state.reset_after_run > 0 && run.run.number <= state.reset_after_run;
  const gen = state.generation;
  const olderDef = gen !== null && run.generation !== gen.hash && run.run.number <= gen.since_run;
  const reconciledThrough = typeof state.reconciled_through === "number" && Number.isSafeInteger(state.reconciled_through) ? state.reconciled_through : null;
  const unresolvedSet = new Set(Array.isArray(state.unresolved_runs) ? state.unresolved_runs : []);
  // Deny live exploration on already-reconciled run numbers not explicitly tracked in unresolved_runs
  // (e.g., an out-of-order earlier run reaching prepare after a higher run bootstrapped reconciled_through).
  const alreadyReconciled = run.mode === "live" && !beforeReset && !olderDef && reconciledThrough !== null && run.run.number <= reconciledThrough && !unresolvedSet.has(run.run.number);
  if (!beforeReset && gen !== null && run.generation !== gen.hash && run.run.number > gen.since_run) {
    for (const scope of Object.values(state.scopes)) editScope(scope);
    state.unexplained = 0;
    delete state.unexplained_window;
  }

  const nowS = Date.parse(run.at) / 1000;
  const scope = state.scopes[run.scope] || { incumbent: null, last_role: null, last_success_seq: 0, pairs: {} };
  const pairEntries = Object.entries(scope.pairs).map(([name, pair]) => {
    const mem = memory(pair.history, nowS);
    const { wins, losses } = counts(mem);
    const { credits, modelCredits, bills } = averages(mem);
    return {
      seen: pair.seen || "",
      record: {
        pair: name,
        wins,
        losses,
        runs: mem.length,
        credits,
        model_credits: modelCredits,
        bills,
        tokens: tokenAverages(mem),
        streak: pair.streak,
        tests: pair.tests,
        suspended: pair.suspended === null ? null : { pending: pair.suspended.pending, probe_due: scope.last_success_seq > pair.suspended.since_seq },
      },
    };
  });

  const shareRole = scope.last_live_role ?? scope.last_role;
  const ex = {
    allowed: true,
    reason: "clear",
    mode: typeof explore?.mode === "string" ? explore.mode : "queued",
    share: typeof explore?.share === "boolean" ? explore.share : shareRole !== "test" && shareRole !== "probe",
    turn: typeof explore?.turn === "boolean" ? explore.turn : true,
    in_flight: typeof explore?.in_flight === "number" ? explore.in_flight : 0,
  };
  const denials = new Set();
  if (run.mode === "observe") denials.add("observe");
  if (run.run.attempt !== 1) denials.add("rerun");
  if (beforeReset) denials.add("before_reset");
  if (olderDef) denials.add("older_definition");
  if (alreadyReconciled) denials.add("listing_incomplete");
  if (state.unexplained >= UNEXPLAINED_STOP) denials.add("unexplained_runs");
  if (explore?.reason && explore.reason !== "clear") denials.add(explore.reason);
  if (denials.size > 0) {
    ex.allowed = false;
    ex.reason = firstDenial(denials);
  } else if (typeof explore?.allowed === "boolean") {
    ex.allowed = explore.allowed;
  }

  const assemble = () => ({
    v: 2,
    workflow: run.workflow,
    run: { id: run.run.id, number: run.run.number, attempt: run.run.attempt },
    generation: run.generation,
    mode: run.mode,
    scope: run.scope,
    level,
    explore: ex,
    incumbent: scope.incumbent,
    pairs: pairEntries.map(entry => entry.record),
  });

  const dropLeastRecent = () => {
    let dropIndex = -1;
    for (let i = 0; i < pairEntries.length; i += 1) {
      const c = pairEntries[i];
      if (c.record.pair === scope.incumbent || c.record.suspended !== null) continue;
      if (dropIndex === -1 || c.seen < pairEntries[dropIndex].seen || (c.seen === pairEntries[dropIndex].seen && c.record.pair < pairEntries[dropIndex].record.pair)) {
        dropIndex = i;
      }
    }
    if (dropIndex === -1) return false;
    pairEntries.splice(dropIndex, 1);
    return true;
  };

  while (pairEntries.length > SUMMARY_PAIRS && dropLeastRecent()) {
    // Bounded to at most 32 pairs.
  }
  let summary = assemble();
  while (sizeOf(summary) > SUMMARY_BYTES && dropLeastRecent()) summary = assemble();
  return summary;
}

/**
 * Parse compiled environment configuration for the prepare step.
 * @param {Record<string, string | undefined>} env
 */
function readPrepareConfig(env) {
  const workflow = env.GH_AW_ROUTING_WORKFLOW || "";
  if (!WORKFLOW_ID.test(workflow) || workflow.length > 100 || workflow.endsWith(".lock")) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_WORKFLOW is not a workflow ID: ${JSON.stringify(workflow)}`);
  }
  const generation = env.GH_AW_ROUTING_GENERATION || "";
  if (!GENERATION_HASH_RE.test(generation)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_GENERATION is not a workflow definition hash`);
  }
  const mode = env.GH_AW_ROUTING_MODE || "";
  if (!VALID_MODES.has(mode)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_MODE must be observe or live, not ${JSON.stringify(mode)}`);
  }
  const engine = env.GH_AW_ROUTING_ENGINE || "";
  const goal = env.GH_AW_ROUTING_GOAL || "";
  if (!SCOPE_PART.test(engine) || !SCOPE_PART.test(goal)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_ENGINE and GH_AW_ROUTING_GOAL must name the routing scope`);
  }
  const rawLevel = (env.GH_AW_ROUTING_LEVEL || "auto").trim();
  const level = VALID_LEVELS.has(rawLevel) ? rawLevel : "auto";
  const scopeLevel = env.GH_AW_ROUTING_DYNAMIC_LEVEL === "true" && CONCRETE_LEVELS.has(level) ? level : "shared";
  const concurrencyMode = env.GH_AW_ROUTING_CONCURRENCY_MODE || "overlapping";
  if (!VALID_CONCURRENCY_MODES.has(concurrencyMode)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_CONCURRENCY_MODE must be queued or overlapping, not ${JSON.stringify(concurrencyMode)}`);
  }
  const parsedMaxRunTime = Number(env.GH_AW_ROUTING_MAX_RUN_TIME_MINUTES || "0");
  if (!Number.isFinite(parsedMaxRunTime) || parsedMaxRunTime < 0) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_MAX_RUN_TIME_MINUTES must be a non-negative number`);
  }
  const summaryFile = (env.GH_AW_ROUTING_SUMMARY_FILE || "").trim();
  if (!summaryFile) throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_SUMMARY_FILE is required`);
  return {
    workflow,
    generation,
    mode,
    scope: `${engine}/${goal}/${scopeLevel}`,
    level,
    branch: BRANCH_PREFIX + workflow,
    concurrencyMode,
    maxRunTimeMinutes: Math.ceil(parsedMaxRunTime),
    summaryFile,
  };
}

/**
 * Validate top-level v2 state.json envelope written by push_routing_history.
 * @param {unknown} parsed
 * @param {string} workflow
 */
function isValidPersistedState(parsed, workflow) {
  if (!isRecord(parsed) || parsed.v !== 2 || parsed.workflow !== workflow || !isRecord(parsed.scopes)) return false;
  if (!Number.isSafeInteger(parsed.reset_after_run) || parsed.reset_after_run < 0) return false;
  if (!Number.isSafeInteger(parsed.last_run) || parsed.last_run < 0) return false;
  if (!Number.isSafeInteger(parsed.unexplained) || parsed.unexplained < 0) return false;
  if (parsed.unexplained_window !== undefined) {
    const win = parsed.unexplained_window;
    const reset = parsed.reset_after_run;
    const maxWindow = BOUNDS.unexplained_window;
    const validAscUnique = (/** @type {unknown} */ list, /** @type {number} */ minExclusive) =>
      Array.isArray(list) && list.length <= maxWindow && list.every((n, i) => Number.isSafeInteger(n) && n > 0 && n > minExclusive && (i === 0 || n > list[i - 1]));
    if (!isRecord(win) || !validAscUnique(win.runs, reset) || !validAscUnique(win.charged, reset)) return false;
    const runSet = new Set(win.runs);
    if (!win.charged.every(n => runSet.has(n))) return false;
    const cutoff = win.runs.length >= maxWindow ? win.runs[0] : 0;
    let unverifiedCount = 0;
    if (win.unverified !== undefined) {
      if (!validAscUnique(win.unverified, reset)) return false;
      if (!win.unverified.every(n => !runSet.has(n) && (cutoff === 0 || n >= cutoff))) return false;
      unverifiedCount = win.unverified.length;
    }
    let legacyCount = 0;
    if (win.legacy !== undefined) {
      if (
        !isRecord(win.legacy) ||
        !Number.isSafeInteger(win.legacy.count) ||
        win.legacy.count < 1 ||
        !Number.isSafeInteger(win.legacy.through) ||
        win.legacy.through < 0 ||
        (reset > 0 && win.legacy.through <= reset) ||
        (cutoff > 0 && win.legacy.through < cutoff)
      ) {
        return false;
      }
      const range = win.legacy.possible_duplicate_range;
      if (range !== undefined && (!Array.isArray(range) || range.length !== 2 || !range.every(Number.isSafeInteger) || range[0] <= reset || range[0] > range[1] || range[1] > win.legacy.through)) return false;
      legacyCount = win.legacy.count;
    }
    if (win.charged.length + unverifiedCount + legacyCount > parsed.unexplained) return false;
  }
  if (
    parsed.generation !== null &&
    (!isRecord(parsed.generation) || typeof parsed.generation.hash !== "string" || !GENERATION_HASH_RE.test(parsed.generation.hash) || !Number.isSafeInteger(parsed.generation.since_run) || parsed.generation.since_run < 1)
  ) {
    return false;
  }
  return Object.values(parsed.scopes).every(s => isRecord(s) && isRecord(s.pairs));
}

/**
 * Read `state.json` from `memory/adaptive-routing/<workflow>` in one Contents API call.
 * Pass `ifNoneMatchSha` to revalidate after listing (HTTP 304 returns `{ status: "unchanged" }`).
 * @param {{ githubClient: any, owner: string, repo: string, branch: string, workflow: string, ifNoneMatchSha?: string }} options
 * @returns {Promise<{ status: "ok", state: import("./routing_history.cjs").HistoryState, sha: string, readMs: number } | { status: "unchanged", state: null, sha: string, readMs: number } | { status: "missing" | "unreadable", state: null, sha: string, readMs: number, error?: string }>}
 */
async function readStateFromBranch({ githubClient, owner, repo, branch, workflow, ifNoneMatchSha }) {
  const start = Date.now();
  try {
    const params = { owner, repo, path: STATE_FILE, ref: branch, ...(ifNoneMatchSha ? { headers: { "if-none-match": `"${ifNoneMatchSha}"` } } : {}) };
    const { data } = await githubClient.rest.repos.getContent(params);
    const readMs = Date.now() - start;
    if (!data || typeof data.content !== "string") {
      return { status: "unreadable", state: null, sha: "unreadable", readMs, error: "empty content response" };
    }
    const parsed = JSON.parse(Buffer.from(data.content, data.encoding === "base64" ? "base64" : "utf8").toString("utf8"));
    if (!isValidPersistedState(parsed, workflow)) {
      return { status: "unreadable", state: null, sha: "unreadable", readMs, error: `invalid v2 state.json for ${workflow}` };
    }
    return { status: "ok", state: /** @type {any} */ parsed, sha: typeof data.sha === "string" && data.sha ? data.sha : "present", readMs };
  } catch (error) {
    const readMs = Date.now() - start;
    const status = error && typeof error === "object" && "status" in error ? error.status : undefined;
    if (status === 304 && ifNoneMatchSha) return { status: "unchanged", state: null, sha: ifNoneMatchSha, readMs };
    if (status === 404) return { status: "missing", state: null, sha: "missing", readMs };
    return { status: "unreadable", state: null, sha: "unreadable", readMs, error: getErrorMessage(error) };
  }
}

/** @param {string} target */
function isSymlink(target) {
  try {
    return fs.lstatSync(target).isSymbolicLink();
  } catch {
    return false;
  }
}

/** @param {string} filePath */
function removeRegularFile(filePath) {
  try {
    const stat = fs.lstatSync(filePath);
    if (stat.isFile() && !stat.isSymbolicLink()) fs.unlinkSync(filePath);
  } catch {
    // Non-fatal cleanup.
  }
}

/**
 * Prefer `preferredPath` (`${RUNNER_TEMP}/awf-routing-learning-summary.json`), relocating to
 * `$HOME/.gh-aw-routing-learning/<workflow>-<runId>-<attempt>.json` if `preferredPath` lies inside
 * `/tmp` or `GITHUB_WORKSPACE` (e.g. self-hosted runners) or a symlink. AWF's `bootstrap.ts`
 * (`overlapsAgentVisiblePath`) remains the authoritative mount-isolation guard.
 * @param {string} preferredPath
 * @param {{ workflow: string, runId: string, attempt: number, env: Record<string, string | undefined> }} ctx
 */
function resolveSafeSummaryFile(preferredPath, { workflow, runId, attempt, env }) {
  const avoid = ["/tmp", env.GITHUB_WORKSPACE || process.cwd()].map(r => path.resolve(r));
  /** @param {string} candidate */
  const usable = candidate => {
    if (isSymlink(path.dirname(candidate)) || isSymlink(candidate)) return false;
    const resolved = path.resolve(candidate);
    return !avoid.some(root => {
      const rel = path.relative(root, resolved);
      return rel === "" || (rel !== ".." && !rel.startsWith(`..${path.sep}`) && !path.isAbsolute(rel));
    });
  };
  if (usable(preferredPath)) return preferredPath;
  const home = env.HOME || env.USERPROFILE || os.homedir();
  const fallback = home ? path.join(home, ".gh-aw-routing-learning", `${workflow}-${runId}-${attempt}.json`) : "";
  return fallback && usable(fallback) ? fallback : null;
}

/**
 * Write the summary file exclusively without following symlinks.
 * @param {string} targetFile
 * @param {string} content
 */
function writeSummaryFileExclusive(targetFile, content) {
  const parent = path.dirname(targetFile);
  fs.mkdirSync(parent, { recursive: true, mode: 0o700 });
  if (isSymlink(parent) || isSymlink(targetFile)) {
    throw new Error(`${ERR_VALIDATION}: Refusing to write routing learning summary through a symlink`);
  }
  removeRegularFile(targetFile);
  const fd = fs.openSync(targetFile, fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_EXCL | (fs.constants.O_NOFOLLOW ?? 0), 0o600);
  try {
    fs.writeFileSync(fd, content, "utf8");
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * Enrich eligible re-runs above `savedFloor` (or in `pendingUnresolved`) with attempt 1's conclusion.
 * @param {{ githubClient: any, owner: string, repo: string, defaultBranch: string, runNumber: number, savedFloor: number, pendingUnresolved: Set<number>, allRuns: any[] }} opts
 */
async function enrichRerunAttempts({ githubClient, owner, repo, defaultBranch, runNumber, savedFloor, pendingUnresolved, allRuns }) {
  if (typeof githubClient?.rest?.actions?.getWorkflowRunAttempt !== "function") return allRuns;
  /** @type {Map<number, any>} */
  const rerunIds = new Map();
  for (const r of allRuns) {
    const n = r.run_number;
    if (n === runNumber || (n <= savedFloor && !pendingUnresolved.has(n))) continue;
    if ((r.run_attempt || 1) > 1 && r.first_attempt_conclusion === undefined && isEligibleRun(r, defaultBranch) && !rerunIds.has(n)) {
      rerunIds.set(n, r.id);
    }
  }
  if (rerunIds.size === 0) return allRuns;
  /** @type {Map<number, string | null>} */
  const attempt1ByNum = new Map();
  let lookups = 0;
  for (const [n, id] of rerunIds) {
    if (lookups >= MAX_RERUN_ATTEMPT_LOOKUPS) {
      attempt1ByNum.set(n, null);
      continue;
    }
    lookups += 1;
    try {
      const { data } = await githubClient.rest.actions.getWorkflowRunAttempt({ owner, repo, run_id: Number(id) || id, attempt_number: 1 });
      attempt1ByNum.set(n, typeof data?.conclusion === "string" ? data.conclusion : null);
    } catch {
      attempt1ByNum.set(n, null);
    }
  }
  return allRuns.map((/** @type {any} */ r) => (attempt1ByNum.has(r.run_number) ? { ...r, first_attempt_conclusion: attempt1ByNum.get(r.run_number) } : r));
}

/**
 * Fetch 1 or 2 newest unfiltered pages and attempt-1 conclusions for any visible eligible re-runs.
 *
 * @param {{
 *   githubClient: any,
 *   owner: string,
 *   repo: string,
 *   workflowFile: string,
 *   defaultBranch: string,
 *   runId: string,
 *   runNumber: number,
 *   attempt: number,
 *   mode: string,
 *   concurrencyMode: string,
 *   maxRunTimeMinutes: number,
 *   nowIso: string,
 *   state: import("./routing_history.cjs").HistoryState | null,
 * }} options
 */
async function fetchRunsForPrepare({ githubClient, owner, repo, workflowFile, defaultBranch, runId, runNumber, attempt, mode, concurrencyMode, maxRunTimeMinutes, nowIso, state }) {
  if (mode === "observe" && concurrencyMode === "queued") {
    return { listing: null, thisRun: { run_number: runNumber, run_attempt: attempt, created_at: nowIso } };
  }

  const nowS = epochSeconds(nowIso);
  const lookbackS = STALE_SECONDS + maxRunTimeMinutes * 60;
  const resetAfter = state?.reset_after_run ?? 0;
  const savedFloor = Math.max(typeof state?.reconciled_through === "number" ? state.reconciled_through : 0, resetAfter);
  const pendingUnresolved = new Set(Array.isArray(state?.unresolved_runs) ? state.unresolved_runs.filter(n => Number.isSafeInteger(n) && n > resetAfter && n !== runNumber) : []);

  /** @param {any[]} runs */
  const oldestCreatedSeconds = runs => {
    let oldest = Infinity;
    for (const r of runs) {
      const createdS = typeof r?.created_at === "string" ? epochSeconds(r.created_at) : NaN;
      if (!Number.isFinite(createdS)) return NaN;
      if (createdS < oldest) oldest = createdS;
    }
    return oldest;
  };

  /** @param {any[]} page1Runs */
  const needsPage2 = page1Runs => {
    const byNum = new Map();
    for (const r of page1Runs) if (!byNum.has(r.run_number)) byNum.set(r.run_number, r);
    const oldestS = oldestCreatedSeconds(page1Runs);
    // Require strictly older than lookbackS so runs created in the exact cutoff second cannot spill onto page 2 unseen.
    if (concurrencyMode === "overlapping" && (!Number.isFinite(oldestS) || nowS - oldestS <= lookbackS)) return true;
    if (mode !== "live") return false;
    const reachesFloor = savedFloor > 0 ? settledMinRunNumber(page1Runs) <= savedFloor : state !== null && !state.last_run;
    return !reachesFloor || ![...pendingUnresolved].every(n => byNum.has(n));
  };

  /** @type {any[]} */
  let allRuns = [];
  let reachesStart = false;
  let pagesVerified = true;
  let fetchFailed = false;
  try {
    const fetched = await fetchRecentWorkflowRuns({ githubClient, owner, repo, workflowFile, needsPage2 });
    if (fetched.pages.length === 0) return { listing: null, thisRun: null };
    allRuns = fetched.runs;
    reachesStart = fetched.reachesStart;
    pagesVerified = fetched.pagesVerified;
    fetchFailed = fetched.fetchFailed;
    if (pagesVerified && !reachesStart && mode === "live" && savedFloor > 0 && settledMinRunNumber(allRuns) > savedFloor) {
      pagesVerified = false;
    }
    if (pagesVerified && !reachesStart && concurrencyMode === "overlapping") {
      const oldestS = oldestCreatedSeconds(allRuns);
      if (!Number.isFinite(oldestS) || nowS - oldestS <= lookbackS) pagesVerified = false;
    }
  } catch {
    return { listing: null, thisRun: null };
  }

  // An absent history branch alone is not proof that no earlier opted-in run lost its first save.
  if (mode === "live" && state === null && !reachesStart) pagesVerified = false;

  let ownListed = allRuns.find(r => r.run_number === runNumber);
  if (!ownListed && typeof githubClient?.rest?.actions?.getWorkflowRun === "function") {
    try {
      const { data } = await githubClient.rest.actions.getWorkflowRun({ owner, repo, run_id: Number(runId) || runId });
      if (data && typeof data.created_at === "string") ownListed = data;
    } catch {
      fetchFailed = true;
      pagesVerified = false;
    }
  }
  if (!ownListed || typeof ownListed.created_at !== "string") {
    fetchFailed = true;
    pagesVerified = false;
  }

  if (mode === "live") {
    allRuns = await enrichRerunAttempts({ githubClient, owner, repo, defaultBranch, runNumber, savedFloor, pendingUnresolved, allRuns });
  }

  return {
    listing: { runs: allRuns, pages_verified: pagesVerified, reaches_start: reachesStart, ...(fetchFailed ? { fetch_failed: true } : {}) },
    thisRun: { run_number: runNumber, run_attempt: attempt, created_at: typeof ownListed?.created_at === "string" ? ownListed.created_at : nowIso },
  };
}

/**
 * @param {{ github?: any, context?: any, env?: Record<string, string | undefined>, now?: () => Date }} [options]
 */
async function main(options = {}) {
  const startedAt = Date.now();
  const githubClient = options.github || github;
  const ctx = options.context || context;
  const env = options.env || process.env;
  const nowIso = (options.now ? options.now() : new Date()).toISOString().replace(/\.\d{3}Z$/, "Z");

  const config = readPrepareConfig(env);
  const { owner, repo } = ctx.repo;
  const runId = String(ctx.runId);
  const runNumber = Number(ctx.runNumber);
  const attempt = Number(env.GITHUB_RUN_ATTEMPT || "1");
  const workflowRef = env.GITHUB_WORKFLOW_REF || "";

  /** @param {{ allowed: boolean, reason: string, summaryFile: string, includeTelemetryEnv?: boolean }} out */
  const emitOutputs = ({ allowed, reason, summaryFile, includeTelemetryEnv = false }) => {
    core.setOutput("routing_learning_explore_allowed", allowed ? "true" : "false");
    core.setOutput("routing_learning_explore_reason", reason);
    core.setOutput("routing_learning_summary_file", summaryFile);
    if (includeTelemetryEnv) {
      core.exportVariable("GH_AW_ROUTING_LEARNING_MODE", config.mode);
      core.exportVariable("GH_AW_ROUTING_LEARNING_EXPLORE_REASON", reason);
    }
  };

  if (env.GH_AW_ROUTING_ENABLED === "false") {
    removeRegularFile(config.summaryFile);
    emitOutputs({ allowed: false, reason: "routing_disabled", summaryFile: "" });
    core.info("Routing learning prepare skipped: model routing was bypassed for this run");
    return;
  }

  let defaultBranch = ctx.payload?.repository?.default_branch || "";
  if (!defaultBranch) {
    try {
      defaultBranch = (await githubClient.rest.repos.get({ owner, repo })).data.default_branch || "";
    } catch (error) {
      core.warning(`Could not resolve default branch for routing learning prepare: ${getErrorMessage(error)}`);
    }
  }
  const ref = workflowRef.slice(workflowRef.lastIndexOf("@") + 1);
  const eventName = env.GITHUB_EVENT_NAME || ctx.eventName || "";
  if (!defaultBranch || ref !== `refs/heads/${defaultBranch}` || !isEligibleRun({ event: eventName, head_branch: defaultBranch }, defaultBranch)) {
    removeRegularFile(config.summaryFile);
    emitOutputs({ allowed: false, reason: "ineligible", summaryFile: "" });
    core.info(`Routing learning prepare skipped: event ${eventName || "unknown"} / ref ${ref || "unknown"} is ineligible for default branch ${defaultBranch || "unknown"}`);
    return;
  }

  const pathCtx = { workflow: config.workflow, runId, attempt, env };
  /** @param {string} reason @param {boolean} [allowAbsentPath] */
  const emitOmittedSummary = (reason, allowAbsentPath = true) => {
    removeRegularFile(config.summaryFile);
    let absentPath = "";
    if (allowAbsentPath) {
      const safePath = resolveSafeSummaryFile(config.summaryFile, pathCtx);
      if (safePath) {
        removeRegularFile(safePath);
        if (!fs.existsSync(safePath) && !isSymlink(safePath)) absentPath = safePath;
      }
    }
    emitOutputs({ allowed: false, reason, summaryFile: absentPath, includeTelemetryEnv: true });
  };

  let stateResult = await readStateFromBranch({ githubClient, owner, repo, branch: config.branch, workflow: config.workflow });
  if (stateResult.status === "unreadable" || (stateResult.status === "missing" && config.mode === "observe")) {
    const reason = stateResult.status === "missing" ? "observe" : "state_unreadable";
    emitOmittedSummary(reason);
    core.info(
      `Routing learning prepare: no summary written (mode=${config.mode}, state=${stateResult.sha}, state_read_ms=${stateResult.readMs}, prepare_ms=${Date.now() - startedAt}, reason=${reason}${stateResult.error ? `, detail=${stateResult.error}` : ""})`
    );
    return;
  }

  /** @type {number[]} */
  const countedHolders = [];
  /** @type {ReturnType<typeof computeTurns>} */
  let turnResult;
  if (stateResult.status === "missing") {
    // First live run before the history branch exists: skip listing and revalidation so AWF
    // receives a bound, non-exploring empty summary in a single REST call.
    turnResult = { allowed: false, turn: false, in_flight: 0, reason: "listing_incomplete", used: [] };
  } else {
    const workflowFile = path.posix.basename(workflowRef.slice(0, workflowRef.lastIndexOf("@")));
    const fetched = await fetchRunsForPrepare({
      githubClient,
      owner,
      repo,
      workflowFile,
      defaultBranch,
      runId,
      runNumber,
      attempt,
      mode: config.mode,
      concurrencyMode: config.concurrencyMode,
      maxRunTimeMinutes: config.maxRunTimeMinutes,
      nowIso,
      state: stateResult.state,
    });

    // Revalidate state.json after listing in live mode so a run that settled between the initial
    // state read and the run listing cannot be absent from both state and in_flight.
    if (config.mode === "live") {
      const recheck = await readStateFromBranch({
        githubClient,
        owner,
        repo,
        branch: config.branch,
        workflow: config.workflow,
        ifNoneMatchSha: stateResult.sha,
      });
      if (recheck.status === "unreadable" || recheck.status === "missing") {
        emitOmittedSummary("state_unreadable");
        return;
      }
      if (recheck.status === "ok") stateResult = recheck;
    }

    const activeState = stateResult.state;
    turnResult = computeTurns(
      {
        listing: fetched.listing,
        this_run: fetched.thisRun || { run_number: runNumber, run_attempt: attempt, created_at: nowIso },
        concurrency_mode: config.concurrencyMode,
        max_run_time_minutes: config.maxRunTimeMinutes,
        mode: config.mode,
        last_run: activeState ? activeState.last_run : null,
        default_branch: defaultBranch,
        now: nowIso,
        reset_after_run: activeState ? activeState.reset_after_run : 0,
        reconciled_through: activeState && Object.hasOwn(activeState, "reconciled_through") ? activeState.reconciled_through : null,
        unresolved_runs: activeState && Object.hasOwn(activeState, "unresolved_runs") ? activeState.unresolved_runs : [],
      },
      countedHolders
    );
  }
  const activeState = stateResult.state;

  /** @type {ReturnType<typeof buildSummary>} */
  let summary;
  try {
    summary = buildSummary({
      state: activeState,
      run: { workflow: config.workflow, run: { id: runId, number: runNumber, attempt }, at: nowIso, generation: config.generation, mode: config.mode, scope: config.scope },
      level: config.level,
      explore: { allowed: turnResult.allowed, reason: turnResult.reason, mode: config.concurrencyMode, turn: turnResult.turn, in_flight: turnResult.in_flight },
    });
  } catch (error) {
    core.warning(`Could not build routing learning summary: ${getErrorMessage(error)}`);
    emitOmittedSummary("state_unreadable");
    return;
  }

  if (summary.pairs.length > SUMMARY_PAIRS || sizeOf(summary) > SUMMARY_BYTES) {
    core.warning(`Routing learning summary exceeds AWF hard bounds (${summary.pairs.length} pairs, ${sizeOf(summary)} bytes); omitting summary so ordinary routing can proceed`);
    emitOmittedSummary("summary_too_large");
    return;
  }

  const targetSummaryFile = resolveSafeSummaryFile(config.summaryFile, pathCtx);
  if (!targetSummaryFile) {
    core.warning("Routing learning summary path overlaps an agent-visible mount; omitting summary so ordinary routing can proceed");
    emitOmittedSummary("summary_path_unavailable", false);
    return;
  }

  try {
    writeSummaryFileExclusive(targetSummaryFile, `${JSON.stringify(summary)}\n`);
  } catch (error) {
    removeRegularFile(targetSummaryFile);
    core.warning(`Could not write routing learning summary file: ${getErrorMessage(error)}`);
    emitOmittedSummary("summary_write_failed");
    return;
  }

  emitOutputs({ allowed: summary.explore.allowed, reason: summary.explore.reason, summaryFile: targetSummaryFile, includeTelemetryEnv: true });
  const usedLog = turnResult.used.map(r => `${r.run_number}@${r.created_at}`).join(",");
  core.info(
    `Routing learning prepare: now=${nowIso} mode=${config.mode} concurrency=${config.concurrencyMode} state_sha=${stateResult.sha} state_read_ms=${stateResult.readMs} prepare_ms=${Date.now() - startedAt} explore_allowed=${summary.explore.allowed} explore_reason=${summary.explore.reason} turn=${summary.explore.turn} in_flight=${summary.explore.in_flight} active_holders=[${countedHolders.join(",")}] runs_used=${turnResult.used.length}${usedLog ? ` [${usedLog}]` : ""}`
  );
}

module.exports = {
  buildSummary,
  computeTurns,
  fetchRunsForPrepare,
  isValidPersistedState,
  main,
  readPrepareConfig,
  readStateFromBranch,
  resolveSafeSummaryFile,
  settledMinRunNumber,
};
