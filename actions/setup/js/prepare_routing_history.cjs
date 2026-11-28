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
const { averages, counts, editScope, emptyState, memory, tokenAverages } = require("./routing_history.cjs");
const { checkRoutingSaveCoverage, isEligibleRun } = require("./routing_save_guard.cjs");

const BRANCH_PREFIX = "memory/adaptive-routing/";
const STATE_FILE = "state.json";
const TURN_WINDOW_SECONDS = 900;
const STALE_SECONDS = 30 * 60;
const RECENT_GAP_SECONDS = 5 * 60;
const UNEXPLAINED_STOP = 2;
const SUMMARY_PAIRS = 32;
const SUMMARY_BYTES = 16 * 1024;
const LIST_PER_PAGE = 100;
const MAX_PREPARE_PAGES = 2;
const MAX_RERUN_ATTEMPT_LOOKUPS = 16;
// Query pre-start statuses before in_progress in monotonic lifecycle order so a run advancing
// toward in_progress between queries cannot vanish from both responses.
const ACTIVE_STATUSES = Object.freeze(["requested", "pending", "waiting", "queued", "in_progress"]);
// Mirrors AWF v0.29.21's sandbox-mount-policy.json (system.directories.default + home.toolSubdirs +
// home.narrowPaths, plus Go/Codex/Opencode/Pi tool dirs) so resolved summary paths never overlap
// agent-visible mounts or symlinked narrow tool subdirectories.
const SYSTEM_VISIBLE_DIRS = Object.freeze(["/usr", "/bin", "/sbin", "/lib", "/lib64", "/opt", "/sys", "/dev"]);
const HOME_TOOL_SUBDIRS = Object.freeze([
  ".anthropic",
  ".azure",
  ".cache",
  ".cargo",
  ".claude",
  ".codex",
  ".config",
  ".copilot",
  ".gemini",
  ".local",
  ".local/bin",
  ".local/lib",
  ".local/lib64",
  ".local/pipx",
  ".local/share",
  ".npm",
  ".nvm",
  ".opencode",
  ".pi",
  ".rustup",
  "go",
]);
const RELOCATED_SUMMARY_TTL_MS = 24 * 60 * 60 * 1000;
const RELOCATED_SUMMARY_FILE_RE = /^[A-Za-z0-9][A-Za-z0-9_.-]*-\d+-\d+\.json$/;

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
function epochSeconds(iso) {
  return Math.floor(Date.parse(iso) / 1000);
}

/** @param {unknown} value */
function sizeOf(value) {
  return Buffer.byteLength(JSON.stringify(value), "utf8");
}

/** @param {Set<string>} denials */
function firstDenial(denials) {
  for (const reason of EXPLORE_REASONS) {
    if (denials.has(reason)) return reason;
  }
  return "clear";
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
 *   unknown_turn_rule_before?: number,
 * }} input
 */
function computeTurns(input) {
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
    unknown_turn_rule_before: unknownTurnRuleBefore = 0,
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

  if (listing === null || listing === undefined) {
    const denials = new Set(["listing_failed"]);
    if (mode === "observe") denials.add("observe");
    if (thisAttempt !== 1) denials.add("rerun");
    if (isStale) denials.add("stale_run");
    return { allowed: false, turn: false, in_flight: 0, reason: firstDenial(denials), used: [] };
  }

  const activeRuns = rawActiveRuns ?? [];
  const olderActiveUnknown = Boolean(rawOlderActiveUnknown);

  const reachesStart = Boolean(listing.reaches_start);
  /** @type {Map<number, any>} */
  const byNum = new Map();
  for (const r of listing.runs) {
    if (!byNum.has(r.run_number)) byNum.set(r.run_number, r);
  }
  const ordered = [...byNum.values()].sort((a, b) => a.run_number - b.run_number);
  const used = ordered.map(r => ({ run_number: r.run_number, created_at: r.created_at }));
  for (const r of activeRuns) {
    if (!byNum.has(r.run_number)) used.push({ run_number: r.run_number, created_at: r.created_at });
  }

  let hasUnsaved = false;
  let historyIncomplete = false;
  if (mode === "live") {
    const isNewHistory = reconciledThrough === null && lastRun === null && resetAfterRun === 0 && Array.isArray(unresolvedRuns) && unresolvedRuns.length === 0;
    /** @type {any} */
    const guardState = isNewHistory
      ? null
      : {
          last_run: lastRun ?? 0,
          reconciled_through: reconciledThrough,
          reset_after_run: resetAfterRun,
          unresolved_runs: unresolvedRuns,
        };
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

  const oldestCreatedS = ordered.length > 0 ? epochSeconds(ordered[0].created_at) : null;
  const lookbackS = STALE_SECONDS + maxRunTimeMinutes * 60;
  const reachesLookback = concurrencyMode !== "overlapping" || reachesStart || (oldestCreatedS !== null && nowS - oldestCreatedS >= lookbackS);
  const fetchFailed = Boolean(listing.fetch_failed);
  const isIncomplete = fetchFailed || listing.pages_verified !== true || historyIncomplete || !reachesLookback || olderActiveUnknown;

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

  const activeSightings = [...listing.runs.filter(r => r.status !== "completed"), ...activeRuns];
  const activeHolders = collectActiveHolders(byNum, activeSightings, thisNum, concurrencyMode, defaultBranch, unknownTurnRuleBefore);
  if (concurrencyMode === "queued") {
    return { allowed: reason === "clear", turn: true, in_flight: activeHolders.inFlight, reason, used };
  }

  let turn = false;
  const thisQh = Math.floor(createdS / TURN_WINDOW_SECONDS);
  if (!activeHolders.holders.has(thisQh)) {
    /** @type {number | null} */
    let lowerBound = null;
    for (const r of ordered) {
      if (r.run_number < thisNum && Math.floor(epochSeconds(r.created_at) / TURN_WINDOW_SECONDS) < thisQh) {
        lowerBound = lowerBound === null ? r.run_number : Math.max(lowerBound, r.run_number);
      }
    }
    if (lowerBound === null && reachesStart) lowerBound = 0;

    if (lowerBound !== null) {
      /** @type {Array<[number, number]>} */
      const seq = [];
      for (const r of ordered) {
        if (r.run_number > lowerBound && r.run_number < thisNum) {
          seq.push([r.run_number, epochSeconds(r.created_at)]);
        }
      }
      seq.push([thisNum, createdS]);
      let prev = lowerBound;
      let recentGap = false;
      for (const [num, cS] of seq) {
        if (num > prev + 1 && nowS - cS <= RECENT_GAP_SECONDS) {
          recentGap = true;
          break;
        }
        prev = num;
      }
      turn = !recentGap;
    }
  }

  return { allowed: reason === "clear", turn, in_flight: activeHolders.inFlight, reason, used };
}

/**
 * Shared active-holder merge for both `computeTurns` and diagnostic logging: merges non-completed
 * runs (allowing an active re-run from later pages or active-status queries to supersede a
 * completed attempt 1) and computes the counted earlier turn-holders (overlapping) or earlier
 * active runs (queued). When `unknownTurnRuleBefore > 0`, earlier active runs below that run
 * number may have started under a prior workflow definition (e.g. queued concurrency before
 * switching to overlapping) and are also counted as possible active tests.
 * @param {Map<number, any>} byNum
 * @param {any[]} activeRuns
 * @param {number} thisNum
 * @param {string} concurrencyMode
 * @param {string} defaultBranch
 * @param {number} [unknownTurnRuleBefore]
 */
function collectActiveHolders(byNum, activeRuns, thisNum, concurrencyMode, defaultBranch, unknownTurnRuleBefore = 0) {
  /** @type {Map<number, any>} */
  const withActive = new Map(byNum);
  for (const r of activeRuns) {
    const existing = withActive.get(r.run_number);
    if (r.run_number < thisNum && r.status !== "completed" && (!existing || existing.status === "completed" || (r.run_attempt || 1) > (existing.run_attempt || 1))) {
      withActive.set(r.run_number, r);
    }
  }
  const ordered = [...withActive.values()].sort((a, b) => a.run_number - b.run_number);
  /** @type {Map<number, any>} */
  const holders = new Map();
  if (concurrencyMode === "queued") {
    const active = ordered.filter(r => r.run_number < thisNum && isEligibleRun(r, defaultBranch) && r.status !== "completed");
    return { holders, inFlight: active.length, activeNumbers: active.map(r => r.run_number) };
  }
  /** @type {Map<number, any>} */
  const counted = new Map();
  for (const r of ordered) {
    if (r.run_number >= thisNum) break;
    if (!isEligibleRun(r, defaultBranch)) continue;
    const qh = Math.floor(epochSeconds(r.created_at) / TURN_WINDOW_SECONDS);
    if (!holders.has(qh)) holders.set(qh, r);
    if (r.status !== "completed" && r.run_number < unknownTurnRuleBefore) {
      counted.set(r.run_number, r);
    }
  }
  for (const r of holders.values()) {
    if (r.status !== "completed") counted.set(r.run_number, r);
  }
  const activeNumbers = [...counted.keys()].sort((a, b) => a - b);
  return { holders, inFlight: activeNumbers.length, activeNumbers };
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
  let state = inputState ? structuredClone(inputState) : emptyState(run.workflow);
  const beforeReset = typeof state.reset_after_run === "number" && state.reset_after_run > 0 && run.run.number <= state.reset_after_run;
  const gen = state.generation;
  const olderDef = gen !== null && run.generation !== gen.hash && run.run.number <= gen.since_run;
  if (!beforeReset && gen !== null && run.generation !== gen.hash && run.run.number > gen.since_run) {
    for (const scope of Object.values(state.scopes)) editScope(scope);
    state.unexplained = 0;
  }

  const nowS = Date.parse(run.at) / 1000;
  const scope = state.scopes[run.scope] || { incumbent: null, last_role: null, last_success_seq: 0, pairs: {} };

  /** @type {Array<{ seen: string, record: Record<string, any> }>} */
  let pairEntries = Object.entries(scope.pairs).map(([name, pair]) => {
    const mem = memory(pair.history, nowS);
    const { wins, losses } = counts(mem);
    const { credits, modelCredits, bills } = averages(mem);
    const tokens = tokenAverages(mem);
    const susp = pair.suspended;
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
        tokens,
        streak: pair.streak,
        tests: pair.tests,
        suspended: susp === null ? null : { pending: susp.pending, probe_due: scope.last_success_seq > susp.since_seq },
      },
    };
  });

  const shareRole = scope.last_live_role ?? scope.last_role;
  const ex = {
    allowed: true,
    reason: "clear",
    mode: "queued",
    share: shareRole !== "test" && shareRole !== "probe",
    turn: true,
    in_flight: 0,
  };
  const denials = new Set();
  if (run.mode === "observe") denials.add("observe");
  if (run.run.attempt !== 1) denials.add("rerun");
  if (beforeReset) denials.add("before_reset");
  if (olderDef) denials.add("older_definition");
  if (state.unexplained >= UNEXPLAINED_STOP) denials.add("unexplained_runs");
  if (explore) {
    if (explore.reason && explore.reason !== "clear") denials.add(explore.reason);
    if (typeof explore.mode === "string") ex.mode = explore.mode;
    if (typeof explore.share === "boolean") ex.share = explore.share;
    if (typeof explore.turn === "boolean") ex.turn = explore.turn;
    if (typeof explore.in_flight === "number") ex.in_flight = explore.in_flight;
  }
  if (denials.size > 0) {
    ex.allowed = false;
    ex.reason = firstDenial(denials);
  } else if (explore && typeof explore.allowed === "boolean") {
    ex.allowed = explore.allowed;
  }

  /** @param {typeof pairEntries} entries */
  const assemble = entries => ({
    v: 2,
    workflow: run.workflow,
    run: { id: run.run.id, number: run.run.number, attempt: run.run.attempt },
    generation: run.generation,
    mode: run.mode,
    scope: run.scope,
    level,
    explore: ex,
    incumbent: scope.incumbent,
    pairs: entries.map(entry => entry.record),
  });

  const dropLeastRecent = () => {
    let dropIndex = -1;
    for (let i = 0; i < pairEntries.length; i += 1) {
      const candidate = pairEntries[i];
      if (candidate.record.pair === scope.incumbent || candidate.record.suspended !== null) continue;
      if (dropIndex === -1 || candidate.seen < pairEntries[dropIndex].seen || (candidate.seen === pairEntries[dropIndex].seen && candidate.record.pair < pairEntries[dropIndex].record.pair)) {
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
  let summary = assemble(pairEntries);
  while (sizeOf(summary) > SUMMARY_BYTES && dropLeastRecent()) {
    summary = assemble(pairEntries);
  }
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
  const dynamicLevel = env.GH_AW_ROUTING_DYNAMIC_LEVEL === "true";
  const scopeLevel = dynamicLevel && CONCRETE_LEVELS.has(level) ? level : "shared";
  const concurrencyMode = env.GH_AW_ROUTING_CONCURRENCY_MODE || "overlapping";
  if (!VALID_CONCURRENCY_MODES.has(concurrencyMode)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_CONCURRENCY_MODE must be queued or overlapping, not ${JSON.stringify(concurrencyMode)}`);
  }
  const parsedMaxRunTime = Number(env.GH_AW_ROUTING_MAX_RUN_TIME_MINUTES || "0");
  if (!Number.isFinite(parsedMaxRunTime) || parsedMaxRunTime < 0) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_MAX_RUN_TIME_MINUTES must be a non-negative number`);
  }
  const summaryFile = (env.GH_AW_ROUTING_SUMMARY_FILE || "").trim();
  if (!summaryFile) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_SUMMARY_FILE is required`);
  }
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

const VALID_ROLES = new Set(["observe", "serve", "test", "probe", "ordinary"]);

/** @param {unknown} v */
const isNonNegFinite = v => typeof v === "number" && Number.isFinite(v) && v >= 0;

/** @param {unknown} entry */
function isValidHistoryEntry(entry) {
  if (!Array.isArray(entry) || entry.length < 6) return false;
  if (typeof entry[0] !== "number" || !Number.isSafeInteger(entry[0]) || entry[0] < 1) return false;
  if (typeof entry[1] !== "string" || !Number.isFinite(Date.parse(entry[1]))) return false;
  if (typeof entry[2] !== "boolean") return false;
  if (entry[3] !== null && !isNonNegFinite(entry[3])) return false;
  if (entry[4] !== null && !isNonNegFinite(entry[4])) return false;
  if (entry[5] !== null) {
    if (!Array.isArray(entry[5]) || entry[5].length < 4) return false;
    if (!isNonNegFinite(entry[5][0]) || !isNonNegFinite(entry[5][1]) || !isNonNegFinite(entry[5][2]) || !isNonNegFinite(entry[5][3])) return false;
    if (entry[5].length >= 5 && entry[5][4] !== null && entry[5][4] !== undefined && !isNonNegFinite(entry[5][4])) return false;
  }
  return true;
}

/**
 * Validate persisted v2 state.json deeply enough that buildSummary and computeTurns cannot throw
 * or reinterpret malformed entries as valid scores.
 * @param {unknown} parsed
 * @param {string} workflow
 */
function isValidPersistedState(parsed, workflow) {
  if (!isRecord(parsed) || parsed.v !== 2 || parsed.workflow !== workflow || !isRecord(parsed.scopes)) return false;
  if (typeof parsed.reset_after_run !== "number" || !Number.isSafeInteger(parsed.reset_after_run) || parsed.reset_after_run < 0) return false;
  if (typeof parsed.last_run !== "number" || !Number.isSafeInteger(parsed.last_run) || parsed.last_run < 0) return false;
  if (typeof parsed.unexplained !== "number" || !Number.isSafeInteger(parsed.unexplained) || parsed.unexplained < 0) return false;
  if (
    parsed.generation !== null &&
    (!isRecord(parsed.generation) || typeof parsed.generation.hash !== "string" || !GENERATION_HASH_RE.test(parsed.generation.hash) || !Number.isSafeInteger(parsed.generation.since_run) || parsed.generation.since_run < 1)
  ) {
    return false;
  }
  for (const scope of Object.values(parsed.scopes)) {
    if (!isRecord(scope) || !isRecord(scope.pairs) || typeof scope.last_success_seq !== "number" || !Number.isSafeInteger(scope.last_success_seq)) return false;
    if (scope.incumbent !== null && typeof scope.incumbent !== "string") return false;
    if (scope.last_role !== null && (typeof scope.last_role !== "string" || !VALID_ROLES.has(scope.last_role))) return false;
    if (scope.last_live_role !== undefined && scope.last_live_role !== null && (typeof scope.last_live_role !== "string" || !VALID_ROLES.has(scope.last_live_role))) return false;
    for (const pair of Object.values(scope.pairs)) {
      if (!isRecord(pair) || !Array.isArray(pair.history) || !pair.history.every(isValidHistoryEntry)) return false;
      if (typeof pair.streak !== "number" || !Number.isSafeInteger(pair.streak) || pair.streak < 0) return false;
      if (typeof pair.tests !== "number" || !Number.isSafeInteger(pair.tests) || pair.tests < 0) return false;
      if (pair.suspended !== null && (!isRecord(pair.suspended) || !Number.isSafeInteger(pair.suspended.since_seq) || !Number.isSafeInteger(pair.suspended.pending) || pair.suspended.pending < 0)) return false;
    }
  }
  return true;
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
    const params = {
      owner,
      repo,
      path: STATE_FILE,
      ref: branch,
      ...(ifNoneMatchSha ? { headers: { "if-none-match": `"${ifNoneMatchSha}"` } } : {}),
    };
    const { data } = await githubClient.rest.repos.getContent(params);
    const readMs = Date.now() - start;
    if (!data || typeof data.content !== "string") {
      return { status: "unreadable", state: null, sha: "unreadable", readMs, error: "empty content response" };
    }
    const parsed = JSON.parse(Buffer.from(data.content, data.encoding === "base64" ? "base64" : "utf8").toString("utf8"));
    if (!isValidPersistedState(parsed, workflow)) {
      return { status: "unreadable", state: null, sha: "unreadable", readMs, error: `invalid v2 state.json for ${workflow}` };
    }
    /** @type {any} */
    const state = parsed;
    return { status: "ok", state, sha: typeof data.sha === "string" && data.sha ? data.sha : "present", readMs };
  } catch (error) {
    const readMs = Date.now() - start;
    const status = error && typeof error === "object" && "status" in error ? error.status : undefined;
    if (status === 304 && ifNoneMatchSha) {
      return { status: "unchanged", state: null, sha: ifNoneMatchSha, readMs };
    }
    if (status === 404) {
      return { status: "missing", state: null, sha: "missing", readMs };
    }
    return { status: "unreadable", state: null, sha: "unreadable", readMs, error: getErrorMessage(error) };
  }
}

/**
 * Lowest `run_number` created strictly after the listing's oldest second. Runs sharing the oldest
 * second can spill onto the next page, so only runs strictly above it are settled by the page.
 * @param {any[]} runs
 */
function settledMinRunNumber(runs) {
  let oldest = Infinity;
  for (const r of runs) {
    if (typeof r?.created_at !== "string") return Infinity;
    const s = epochSeconds(r.created_at);
    if (!Number.isFinite(s)) return Infinity;
    if (s < oldest) oldest = s;
  }
  let settled = Infinity;
  for (const r of runs) {
    const s = epochSeconds(r.created_at);
    if (s > oldest && Number.isInteger(r.run_number) && r.run_number < settled) settled = r.run_number;
  }
  return settled;
}

/**
 * Normalize a candidate path by resolving its deepest existing ancestor with realpathSync,
 * matching AWF's `normalizeForOverlap` in `src/routing/bootstrap.ts`.
 * @param {string} candidate
 */
function normalizeForOverlap(candidate) {
  const missing = [];
  let current = path.resolve(candidate);
  while (!fs.existsSync(current)) {
    const parent = path.dirname(current);
    if (parent === current) break;
    missing.unshift(path.basename(current));
    current = parent;
  }
  try {
    current = fs.realpathSync.native(current);
  } catch {
    current = path.resolve(current);
  }
  return path.resolve(current, ...missing);
}

/** @param {string} winPath @param {boolean} lower */
function winToWslPosix(winPath, lower) {
  const posix = path.posix.normalize(`/mnt/${winPath[0].toLowerCase()}/${winPath.slice(3).replace(/\\/g, "/")}`);
  return lower ? posix.toLowerCase() : posix;
}

/**
 * Convert a native Windows path (`D:\a\_temp\foo`) into its WSL mount equivalent (`/mnt/d/a/_temp/foo`)
 * so overlap checks match the POSIX namespace AWF receives under WSL on `windows-latest`.
 * On Windows hosts, POSIX-absolute paths (e.g. `/mnt/d/a/_temp`, `/mnt`, `/`) stay in the POSIX
 * namespace without passing through native `path.resolve` (which would prepend the current drive).
 * @param {string} p
 * @param {string} [platform]
 */
function toComparisonPath(p, platform = process.platform) {
  const isWin = platform === "win32";
  if (/^[A-Za-z]:[\\/]/.test(p)) {
    const resolved = process.platform === "win32" ? normalizeForOverlap(p) : path.win32.resolve(p);
    return winToWslPosix(resolved, isWin);
  }
  if (/^\/(?!\/)/.test(p)) {
    if (!isWin) return normalizeForOverlap(p).replace(/\\/g, "/");
    const posix = path.posix.normalize(p);
    const mntMatch = /^\/mnt\/([A-Za-z])(?:\/(.*))?$/.exec(posix);
    if (!mntMatch) return posix;
    if (process.platform === "win32") {
      const nativePath = `${mntMatch[1].toUpperCase()}:\\${(mntMatch[2] || "").replace(/\//g, "\\")}`;
      return winToWslPosix(normalizeForOverlap(nativePath), true);
    }
    return posix.toLowerCase();
  }
  const normalized = normalizeForOverlap(p);
  return /^[A-Za-z]:[\\/]/.test(normalized) ? winToWslPosix(normalized, isWin) : normalized.replace(/\\/g, "/");
}

/** @param {string} left @param {string} right */
function pathsOverlap(left, right) {
  /** @param {string} rel */
  const inside = rel => rel !== ".." && !rel.startsWith("../") && !path.posix.isAbsolute(rel);
  return inside(path.posix.relative(left, right)) || inside(path.posix.relative(right, left));
}

/** @param {string} target */
function isSymlinkPath(target) {
  try {
    return fs.lstatSync(target).isSymbolicLink();
  } catch {
    return false;
  }
}

/** @param {string} base @param {string} child */
function joinForPath(base, child) {
  return /^[A-Za-z]:[\\/]/.test(base) ? path.win32.join(base, child) : path.posix.join(base, child);
}

/**
 * Resolve a host file path for the summary that does not overlap any AWF agent-visible path
 * (`/tmp`, system mounts, `GITHUB_WORKSPACE`, `${RUNNER_TEMP}/gh-aw`, `$HOME` tool subdirs,
 * `RUNNER_TOOL_CACHE`, or compiled literal custom mounts). Rejects symlinks on the parent
 * directory and leaf while allowing a sibling file in a non-mounted parent such as `RUNNER_TEMP`.
 * Fails closed (`null`) if isolation cannot be verified.
 * @param {string} preferredPath
 * @param {{ workflow: string, runId: string, attempt: number, env: Record<string, string | undefined>, platform?: string }} ctx
 */
function resolveSafeSummaryFile(preferredPath, { workflow, runId, attempt, env, platform = process.platform }) {
  const isWin = platform === "win32";
  const pathOps = isWin ? path.win32 : path.posix;
  const isAbsPath = (/** @type {string} */ p) => path.isAbsolute(p) || p.startsWith("/") || /^[A-Za-z]:[\\/]/.test(p);
  // On Windows hosts, a custom POSIX path outside /mnt/<drive> (and not /, /mnt, or /tmp) may
  // be a WSL-internal symlink that native Windows Node cannot inspect; fail closed.
  const isUnverifiableWSLPath = (/** @type {string} */ p) => {
    if (!isWin || !/^\/(?!\/)/.test(p)) return false;
    const norm = path.posix.normalize(p).replace(/\/+$/, "") || "/";
    return norm !== "/" && norm !== "/mnt" && norm !== "/tmp" && !/^\/mnt\/[A-Za-z](?:\/|$)/.test(norm);
  };
  const home = env.HOME || env.USERPROFILE || os.homedir();
  /** @type {string[]} */
  const visibleSources = [
    "/tmp",
    ...SYSTEM_VISIBLE_DIRS,
    env.GITHUB_WORKSPACE || process.cwd(),
    ...(home ? HOME_TOOL_SUBDIRS.map(sub => joinForPath(home, sub)) : []),
    ...(env.RUNNER_TEMP ? [joinForPath(env.RUNNER_TEMP, "gh-aw")] : []),
    ...(env.RUNNER_TOOL_CACHE ? [env.RUNNER_TOOL_CACHE] : []),
    // Copilot passes --session-state-dir on AWF v0.25.15+, overriding ambient AWF_SESSION_STATE_DIR.
    ...(env.AWF_SESSION_STATE_DIR && env.GH_AW_ROUTING_ENGINE !== "copilot" ? [env.AWF_SESSION_STATE_DIR] : []),
  ];
  if (env.GH_AW_ROUTING_FORBIDDEN_PATHS) {
    for (const entry of env.GH_AW_ROUTING_FORBIDDEN_PATHS.split(/\r?\n/)
      .map(line => line.trim())
      .filter(Boolean)) {
      if (entry.includes("$") || !isAbsPath(entry) || isUnverifiableWSLPath(entry)) return null;
      visibleSources.push(entry);
    }
  }
  const normalizedVisible = visibleSources.map(src => toComparisonPath(src, platform));
  /** @param {string} candidate */
  const isSafeLeaf = candidate => {
    const parent = /^[A-Za-z]:[\\/]/.test(candidate) ? path.win32.dirname(candidate) : path.dirname(candidate);
    if (isSymlinkPath(parent) || isSymlinkPath(candidate)) return false;
    const resolved = toComparisonPath(candidate, platform);
    return !normalizedVisible.some(vis => pathsOverlap(resolved, vis));
  };
  if (isSafeLeaf(preferredPath)) return preferredPath;
  if (home) {
    const dir = pathOps.join(home, ".gh-aw-routing-learning");
    const fallback = pathOps.join(dir, `${workflow}-${runId}-${attempt}.json`);
    if (isSafeLeaf(fallback)) {
      sweepStaleRelocatedSummaries(dir);
      return fallback;
    }
  }
  return null;
}

/**
 * Write the summary file exclusively without following symlinks or truncating an unrelated file.
 * @param {string} targetFile
 * @param {string} content
 */
function writeSummaryFileExclusive(targetFile, content) {
  const parent = path.dirname(targetFile);
  fs.mkdirSync(parent, { recursive: true, mode: 0o700 });
  if (isSymlinkPath(parent) || isSymlinkPath(targetFile)) {
    throw new Error(`${ERR_VALIDATION}: Refusing to write routing learning summary through a symlink`);
  }
  // Remove only a regular pre-existing summary file owned by a prior run before exclusive create.
  try {
    const existing = fs.lstatSync(targetFile);
    if (!existing.isFile() || existing.isSymbolicLink()) {
      throw new Error(`${ERR_VALIDATION}: Refusing to overwrite non-regular routing learning summary path`);
    }
    fs.unlinkSync(targetFile);
  } catch (error) {
    const code = error && typeof error === "object" && "code" in error ? error.code : undefined;
    if (code !== "ENOENT") throw error;
  }
  const flags = fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_EXCL | (fs.constants.O_NOFOLLOW ?? 0);
  const fd = fs.openSync(targetFile, flags, 0o600);
  try {
    fs.writeFileSync(fd, content, "utf8");
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * Remove relocated summaries older than 24 hours inside a verified non-symlink relocation
 * directory so persistent self-hosted runners do not accumulate files across runs.
 * @param {string} dir
 */
function sweepStaleRelocatedSummaries(dir) {
  try {
    if (!fs.existsSync(dir) || isSymlinkPath(dir)) return;
    const cutoff = Date.now() - RELOCATED_SUMMARY_TTL_MS;
    for (const entry of fs.readdirSync(dir)) {
      if (!RELOCATED_SUMMARY_FILE_RE.test(entry)) continue;
      const full = path.join(dir, entry);
      try {
        const stat = fs.lstatSync(full);
        if (stat.isFile() && !stat.isSymbolicLink() && stat.mtimeMs < cutoff) fs.rmSync(full, { force: true });
      } catch {
        // Ignore files removed concurrently by another run.
      }
    }
  } catch {
    // Non-fatal cleanup.
  }
}

/**
 * Active run numbers counted toward `in_flight`, for local diagnostic logging.
 * @param {any[]} listedRuns
 * @param {any[]} activeRuns
 * @param {number} thisNum
 * @param {string} concurrencyMode
 * @param {string} defaultBranch
 */
function activeHolderNumbers(listedRuns, activeRuns, thisNum, concurrencyMode, defaultBranch, unknownTurnRuleBefore = 0) {
  /** @type {Map<number, any>} */
  const byNum = new Map();
  for (const r of listedRuns) if (!byNum.has(r.run_number)) byNum.set(r.run_number, r);
  const activeSightings = [...listedRuns.filter(r => r.status !== "completed"), ...activeRuns];
  return collectActiveHolders(byNum, activeSightings, thisNum, concurrencyMode, defaultBranch, unknownTurnRuleBefore).activeNumbers;
}

/**
 * Verify the page-1 -> page-2 boundary: delta new runs may shift the boundary forward,
 * so the unique count must match `page1 + page2 - delta` and any shifted span must be gap-free.
 * @param {{ runs: any[], total: number, reachesStart: boolean, valid: boolean }} page1
 * @param {{ runs: any[], total: number, reachesStart: boolean, valid: boolean }} page2
 * @param {number} runNumber
 */
function verifyTwoPageBoundary(page1, page2, runNumber) {
  if (!page1.valid || !page2.valid) return false;
  const page1Nums = new Set(page1.runs.map(r => r.run_number));
  const delta = page2.total - page1.total;
  const combinedUnique = new Set([...page1Nums, ...page2.runs.map(r => r.run_number)]);
  if (delta < 0 || delta >= LIST_PER_PAGE || combinedUnique.size !== page1.runs.length + page2.runs.length - delta) {
    return false;
  }
  if (delta === 0) return true;
  if (!page2.runs.some(r => page1Nums.has(r.run_number))) return false;
  let minCombined = Infinity;
  let maxCombined = runNumber;
  for (const n of combinedUnique) {
    if (n < minCombined) minCombined = n;
    if (n > maxCombined) maxCombined = n;
  }
  const spanStart = page2.reachesStart ? 1 : minCombined;
  for (let n = spanStart; n <= maxCombined; n += 1) {
    if (!combinedUnique.has(n)) return false;
  }
  return true;
}

/**
 * Query active workflow-run statuses in monotonic lifecycle order (pre-start before in_progress)
 * so a run advancing toward in_progress between calls cannot vanish from both responses.
 * @param {{ githubClient: any, owner: string, repo: string, workflowFile: string }} opts
 */
async function fetchActiveRuns({ githubClient, owner, repo, workflowFile }) {
  /** @type {any[]} */
  const activeRuns = [];
  const seen = new Set();
  let olderActiveUnknown = false;
  for (const status of ACTIVE_STATUSES) {
    let data;
    try {
      ({ data } = await githubClient.rest.actions.listWorkflowRuns({
        owner,
        repo,
        workflow_id: workflowFile,
        status,
        per_page: LIST_PER_PAGE,
        page: 1,
      }));
    } catch {
      olderActiveUnknown = true;
      continue;
    }
    const runs = data?.workflow_runs;
    const total = data?.total_count;
    if (!Array.isArray(runs) || !Number.isSafeInteger(total) || total > LIST_PER_PAGE || runs.length !== Math.min(LIST_PER_PAGE, total)) {
      olderActiveUnknown = true;
    }
    if (Array.isArray(runs)) {
      for (const r of runs) {
        const key = `${r.id ?? ""}:${r.run_number}:${r.run_attempt || 1}:${r.status ?? ""}`;
        if (seen.has(key)) continue;
        seen.add(key);
        activeRuns.push(r);
      }
    }
  }
  return { activeRuns, olderActiveUnknown };
}

/**
 * Enrich eligible re-runs above `savedFloor` (or in `pendingUnresolved`) with attempt 1's conclusion.
 * @param {{ githubClient: any, owner: string, repo: string, defaultBranch: string, runNumber: number, savedFloor: number, pendingUnresolved: Set<number>, allRuns: any[], activeRuns: any[] }} opts
 */
async function enrichRerunAttempts({ githubClient, owner, repo, defaultBranch, runNumber, savedFloor, pendingUnresolved, allRuns, activeRuns }) {
  if (typeof githubClient?.rest?.actions?.getWorkflowRunAttempt !== "function") return allRuns;
  /** @type {Map<number, any>} */
  const rerunIds = new Map();
  for (const r of [...allRuns, ...activeRuns]) {
    const n = r.run_number;
    if (n === runNumber || (n <= savedFloor && !pendingUnresolved.has(n))) continue;
    if (!isEligibleRun(r, defaultBranch) || (r.run_attempt || 1) <= 1 || r.first_attempt_conclusion !== undefined) continue;
    if (!rerunIds.has(n)) rerunIds.set(n, r.id);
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
  const attach = (/** @type {any} */ r) => (attempt1ByNum.has(r.run_number) ? { ...r, first_attempt_conclusion: attempt1ByNum.get(r.run_number) } : r);
  for (let i = 0; i < activeRuns.length; i += 1) activeRuns[i] = attach(activeRuns[i]);
  return allRuns.map(attach);
}

/**
 * Fetch 1 or 2 newest unfiltered pages plus independent non-completed runs (when needed) and
 * attempt-1 conclusions for any visible eligible re-runs.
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
    return { listing: null, thisRun: { run_number: runNumber, run_attempt: attempt, created_at: nowIso }, activeRuns: [], olderActiveUnknown: false };
  }

  const nowS = epochSeconds(nowIso);
  const lookbackS = STALE_SECONDS + maxRunTimeMinutes * 60;
  const resetAfter = state?.reset_after_run ?? 0;
  const reconciled = typeof state?.reconciled_through === "number" ? state.reconciled_through : null;
  const savedFloor = Math.max(reconciled ?? 0, resetAfter);
  const pendingUnresolved = new Set(Array.isArray(state?.unresolved_runs) ? state.unresolved_runs.filter(n => Number.isSafeInteger(n) && n > resetAfter && n !== runNumber) : []);

  /** @param {number} page */
  const fetchPage = async page => {
    const res = await githubClient.rest.actions.listWorkflowRuns({
      owner,
      repo,
      workflow_id: workflowFile,
      per_page: LIST_PER_PAGE,
      page,
    });
    const runs = res?.data?.workflow_runs;
    const total = res?.data?.total_count;
    if (!Array.isArray(runs)) return null;
    const validTotal = Number.isSafeInteger(total) && total >= 0;
    const remaining = validTotal ? Math.max(0, total - (page - 1) * LIST_PER_PAGE) : -1;
    const validLength = validTotal && runs.length === Math.min(LIST_PER_PAGE, remaining);
    return { runs, total: validTotal ? total : -1, reachesStart: validLength && runs.length === remaining, valid: validLength };
  };

  /** @type {any[]} */
  let allRuns = [];
  let reachesStart = false;
  let pagesVerified = true;
  let fetchFailed = false;
  try {
    const page1 = await fetchPage(1);
    if (!page1) return { listing: null, thisRun: null, activeRuns: [], olderActiveUnknown: false };
    allRuns = [...page1.runs];
    reachesStart = page1.reachesStart;
    if (!page1.valid) pagesVerified = false;

    const needsPage2 = () => {
      if (reachesStart) return false;
      const byNum = new Map();
      for (const r of allRuns) if (!byNum.has(r.run_number)) byNum.set(r.run_number, r);
      const oldest = [...byNum.values()].sort((a, b) => a.run_number - b.run_number)[0];
      const oldestCreatedS = oldest ? epochSeconds(oldest.created_at) : null;
      if (concurrencyMode === "overlapping" && (oldestCreatedS === null || nowS - oldestCreatedS < lookbackS)) return true;
      if (mode !== "live") return false;
      const reachesFloor = savedFloor > 0 ? settledMinRunNumber(allRuns) <= savedFloor : state !== null && !state.last_run;
      return !reachesFloor || ![...pendingUnresolved].every(n => byNum.has(n));
    };

    if (MAX_PREPARE_PAGES >= 2 && needsPage2()) {
      /** @type {Awaited<ReturnType<typeof fetchPage>>} */
      let page2 = null;
      try {
        page2 = await fetchPage(2);
      } catch {
        // Preserve page 1 runs so visible failed saves still take priority over listing_failed.
        fetchFailed = true;
        pagesVerified = false;
      }
      if (!page2) {
        pagesVerified = false;
      } else {
        if (!verifyTwoPageBoundary(page1, page2, runNumber)) pagesVerified = false;
        allRuns = [...allRuns, ...page2.runs];
        reachesStart = page2.reachesStart;
      }
    }
    if (pagesVerified && !reachesStart && mode === "live" && savedFloor > 0 && settledMinRunNumber(allRuns) > savedFloor) {
      pagesVerified = false;
    }
  } catch {
    return { listing: null, thisRun: null, activeRuns: [], olderActiveUnknown: false };
  }

  // An absent history branch alone is not proof that no earlier opted-in run lost its first save.
  if (mode === "live" && state === null && !reachesStart) pagesVerified = false;

  // Also query active statuses when a short listing has a recent gap below runNumber.
  const hasRecentGapBelow = (() => {
    const byNum = new Map();
    for (const r of allRuns) if (!byNum.has(r.run_number)) byNum.set(r.run_number, r);
    const seq = [...byNum.values()].filter(r => r.run_number <= runNumber).sort((a, b) => a.run_number - b.run_number);
    let prev = reachesStart ? 0 : (seq[0]?.run_number ?? 1) - 1;
    for (const r of seq) {
      if (r.run_number > prev + 1 && nowS - epochSeconds(r.created_at) <= RECENT_GAP_SECONDS) return true;
      prev = r.run_number;
    }
    return false;
  })();

  const { activeRuns, olderActiveUnknown } = !reachesStart || hasRecentGapBelow ? await fetchActiveRuns({ githubClient, owner, repo, workflowFile }) : { activeRuns: [], olderActiveUnknown: false };

  // Resolve this run's creation time from the listing, falling back to getWorkflowRun on listing lag.
  let ownListed = allRuns.find(r => r.run_number === runNumber) || activeRuns.find(r => r.run_number === runNumber);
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
    allRuns = await enrichRerunAttempts({ githubClient, owner, repo, defaultBranch, runNumber, savedFloor, pendingUnresolved, allRuns, activeRuns });
  }

  return {
    listing: { runs: allRuns, pages_verified: pagesVerified, reaches_start: reachesStart, ...(fetchFailed ? { fetch_failed: true } : {}) },
    thisRun: { run_number: runNumber, run_attempt: attempt, created_at: typeof ownListed?.created_at === "string" ? ownListed.created_at : nowIso },
    activeRuns,
    olderActiveUnknown,
  };
}

/** @param {string} filePath */
function removeIfExists(filePath) {
  try {
    const stat = fs.lstatSync(filePath);
    if (stat.isFile() && !stat.isSymbolicLink()) {
      fs.unlinkSync(filePath);
    }
  } catch {
    // Non-fatal cleanup.
  }
}

/**
 * Resolve a verified isolated summary path that is confirmed absent on disk so AWF v0.29.21
 * writes a Contract 3 `ordinary` / `summary_missing` receipt for eligible opted-in runs when
 * no summary was written. Returns `""` if isolation or absence cannot be established.
 * @param {string} preferredPath
 * @param {{ workflow: string, runId: string, attempt: number, env: Record<string, string | undefined> }} ctx
 */
function resolveVerifiedAbsentSummaryFile(preferredPath, ctx) {
  const safePath = resolveSafeSummaryFile(preferredPath, ctx);
  if (!safePath) return "";
  removeIfExists(safePath);
  if (fs.existsSync(safePath) || isSymlinkPath(safePath)) return "";
  return safePath;
}

/**
 * @param {{ github?: any, context?: any, env?: Record<string, string | undefined>, now?: () => Date }} [options]
 */
async function main(options = {}) {
  const startedAt = Date.now();
  const githubClient = options.github || github;
  const ctx = options.context || context;
  const env = options.env || process.env;
  const nowDate = options.now ? options.now() : new Date();
  const nowIso = nowDate.toISOString().replace(/\.\d{3}Z$/, "Z");

  const config = readPrepareConfig(env);
  const { owner, repo } = ctx.repo;
  const runId = String(ctx.runId);
  const runNumber = Number(ctx.runNumber);
  const attempt = Number(env.GITHUB_RUN_ATTEMPT || "1");
  const workflowRef = env.GITHUB_WORKFLOW_REF || "";

  /**
   * @param {{ allowed: boolean, reason: string, summaryFile: string, includeTelemetryEnv?: boolean }} out
   */
  const emitOutputs = ({ allowed, reason, summaryFile, includeTelemetryEnv = false }) => {
    core.setOutput("routing_learning_explore_allowed", allowed ? "true" : "false");
    core.setOutput("routing_learning_explore_reason", reason);
    core.setOutput("routing_learning_summary_file", summaryFile);
    core.exportVariable("GH_AW_ROUTING_SUMMARY_FILE", summaryFile);
    if (includeTelemetryEnv) {
      core.exportVariable("GH_AW_ROUTING_LEARNING_MODE", config.mode);
      core.exportVariable("GH_AW_ROUTING_LEARNING_EXPLORE_REASON", reason);
    }
  };

  // Stand aside cleanly when activation disabled model routing for this run (e.g. runtime model override).
  if (env.GH_AW_ROUTING_ENABLED === "false") {
    removeIfExists(config.summaryFile);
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
    removeIfExists(config.summaryFile);
    emitOutputs({ allowed: false, reason: "ineligible", summaryFile: "" });
    core.info(`Routing learning prepare skipped: event ${eventName || "unknown"} / ref ${ref || "unknown"} is ineligible for default branch ${defaultBranch || "unknown"}`);
    return;
  }

  const pathCtx = { workflow: config.workflow, runId, attempt, env };
  /**
   * Emit prepare outputs when an eligible opted-in run cannot write a summary, passing a
   * verified absent host path when available so AWF still emits a `summary_missing` receipt.
   * @param {string} reason
   * @param {boolean} [allowAbsentReceiptPath]
   */
  const emitOmittedSummary = (reason, allowAbsentReceiptPath = true) => {
    removeIfExists(config.summaryFile);
    const absentPath = allowAbsentReceiptPath ? resolveVerifiedAbsentSummaryFile(config.summaryFile, pathCtx) : "";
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

  const workflowSpec = workflowRef.slice(0, workflowRef.lastIndexOf("@"));
  const workflowFile = path.posix.basename(workflowSpec);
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

  // Revalidate state.json after listing so a run that saved and finished between the initial state
  // read and the run listing cannot be absent from both state and in_flight (preventing double probes).
  if (config.mode === "live" || config.concurrencyMode === "overlapping") {
    const recheck = await readStateFromBranch({
      githubClient,
      owner,
      repo,
      branch: config.branch,
      workflow: config.workflow,
      ifNoneMatchSha: stateResult.status === "ok" ? stateResult.sha : undefined,
    });
    if (recheck.status === "unreadable" || (stateResult.status === "ok" && recheck.status === "missing")) {
      emitOmittedSummary("state_unreadable");
      return;
    }
    if (recheck.status === "ok") {
      stateResult = recheck;
    }
  }

  const activeState = stateResult.state;
  const unresolvedForCheck = activeState ? (Object.hasOwn(activeState, "unresolved_runs") ? activeState.unresolved_runs : []) : [];
  // Earlier active runs from a prior workflow definition may have started under a different
  // concurrency mode (e.g. queued before switching to overlapping), so count them as possible tests.
  const unknownTurnRuleBefore = activeState?.generation ? (activeState.generation.hash !== config.generation && runNumber > activeState.generation.since_run ? runNumber : activeState.generation.since_run) : 0;
  const turnResult = computeTurns({
    listing: fetched.listing,
    this_run: fetched.thisRun || { run_number: runNumber, run_attempt: attempt, created_at: nowIso },
    concurrency_mode: config.concurrencyMode,
    max_run_time_minutes: config.maxRunTimeMinutes,
    mode: config.mode,
    last_run: activeState ? activeState.last_run : null,
    default_branch: defaultBranch,
    now: nowIso,
    reset_after_run: activeState ? activeState.reset_after_run : 0,
    reconciled_through: activeState ? (Object.hasOwn(activeState, "reconciled_through") ? activeState.reconciled_through : null) : null,
    unresolved_runs: unresolvedForCheck,
    active_runs: fetched.activeRuns,
    older_active_unknown: fetched.olderActiveUnknown,
    unknown_turn_rule_before: unknownTurnRuleBefore,
  });

  /** @type {ReturnType<typeof buildSummary>} */
  let summary;
  try {
    summary = buildSummary({
      state: activeState,
      run: {
        workflow: config.workflow,
        run: { id: runId, number: runNumber, attempt },
        at: nowIso,
        generation: config.generation,
        mode: config.mode,
        scope: config.scope,
      },
      level: config.level,
      explore: {
        allowed: turnResult.allowed,
        reason: turnResult.reason,
        mode: config.concurrencyMode,
        turn: turnResult.turn,
        in_flight: turnResult.in_flight,
      },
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
    core.warning(`Routing learning summary path overlaps an agent-visible mount; omitting summary so ordinary routing can proceed`);
    emitOmittedSummary("summary_path_unavailable", false);
    return;
  }

  try {
    writeSummaryFileExclusive(targetSummaryFile, `${JSON.stringify(summary)}\n`);
  } catch (error) {
    removeIfExists(targetSummaryFile);
    core.warning(`Could not write routing learning summary file: ${getErrorMessage(error)}`);
    emitOmittedSummary("summary_write_failed");
    return;
  }

  const exploreAllowed = summary.explore.allowed ? "true" : "false";
  const exploreReason = summary.explore.reason;
  emitOutputs({ allowed: summary.explore.allowed, reason: exploreReason, summaryFile: targetSummaryFile, includeTelemetryEnv: true });

  const countedHolders = fetched.listing ? activeHolderNumbers(fetched.listing.runs, fetched.activeRuns, runNumber, config.concurrencyMode, defaultBranch, unknownTurnRuleBefore) : [];
  const usedLog = turnResult.used.map(r => `${r.run_number}@${r.created_at}`).join(",");
  core.info(
    `Routing learning prepare: now=${nowIso} mode=${config.mode} concurrency=${config.concurrencyMode} state_sha=${stateResult.sha} state_read_ms=${stateResult.readMs} prepare_ms=${Date.now() - startedAt} explore_allowed=${exploreAllowed} explore_reason=${exploreReason} turn=${summary.explore.turn} in_flight=${summary.explore.in_flight} active_holders=[${countedHolders.join(",")}] runs_used=${turnResult.used.length}${usedLog ? ` [${usedLog}]` : ""}`
  );
}

module.exports = {
  activeHolderNumbers,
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
