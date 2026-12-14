// @ts-check
// @safe-outputs-exempt SEC-005: the job writes only its own workflow's history branch in the current repository, taken from the GitHub Actions context.
"use strict";

/**
 * The push_routing_history job: records one finished run in its workflow's adaptive-routing history,
 * state.json and runs.jsonl on memory/adaptive-routing/<workflow> (routing_history.cjs).
 *
 * The job runs after the conclusion job has published the run's unified session. It reads the
 * routing verdict, selected pair and cost through routing_evidence.cjs, charges earlier runs
 * whose own save never landed, and saves through repo-memory's save loop. When another run
 * moved the branch first, the loop re-applies this run to the newest files, so concurrent runs all
 * land and none counts twice.
 */

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { ERR_API, ERR_CONFIG, ERR_SYSTEM, ERR_VALIDATION } = require("./error_codes.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { getGitAuthEnv } = require("./git_auth_helpers.cjs");
const { execGitSync } = require("./git_helpers.cjs");
const { readJsonlFile } = require("./jsonl_helpers.cjs");
const { pushRepoMemoryChangesWithRetry } = require("./push_repo_memory.cjs");
const { pushSignedCommits } = require("./push_signed_commits.cjs");
const { sessionEvidence } = require("./routing_evidence.cjs");
const { BOUNDS, applyRun, emptyState, isValidUnexplainedWindow, receiptBound, trimRuns } = require("./routing_history.cjs");
const {
  RUNS_FILE,
  STATE_FILE,
  isRecord,
  routingHistoryBranch,
  routingScope,
  isConcreteLevel,
  readRoutingIdentity,
  hasRoutingStateEnvelope,
  hasValidGenerationFence,
  hasValidScopeRecords,
  hasRetiredUnexplainedUnverified,
  routingStateReadGuidance,
} = require("./routing_history_contract.cjs");
const { fetchRecentWorkflowRuns, isDefaultBranchWorkflowRef, isEligibleRun, isSavedConclusion, runCreatedSecond, settledMinRunNumber, verifyPullRequestTrust, workflowRefTarget } = require("./routing_save_guard.cjs");

/** @typedef {import("./routing_history.cjs").HistoryState} HistoryState */

const DEFAULT_SESSION_FILE = "/tmp/gh-aw/usage/aw_session.jsonl";
const EMPTY_TREE = "4b825dc642cb6eb9a060e54bf8d69288fbee4904";
// The job that runs this script, as the jobs API names it.
const WRITER_JOB = "push_routing_history";
// Hard ceiling on listWorkflowRuns calls across an entire save invocation (including reapply retries).
const MAX_LIST_CALLS = 2;
// Gaps whose higher listed neighbour is within 5 minutes of the scan can still reflect GitHub
// Actions run-list lag; older gaps bracketed by an atomic unfiltered page are treated as deleted.
const RECENT_GAP_MS = 5 * 60 * 1000;
const BOT_IDENTITY = ["-c", "user.name=github-actions[bot]", "-c", "user.email=41898282+github-actions[bot]@users.noreply.github.com"];
const READ_ONLY_INTEGRATION_PATTERN = /resource not accessible by integration/i;

/**
 * Narrow check for GitHub's read-only `GITHUB_TOKEN` write denial on REST 403 or GraphQL
 * `FORBIDDEN` errors (unwrapping `error.cause` from `pushSignedCommits`). Excludes rate-limit
 * 403s, branch protection/ruleset rejections, 5xx errors, and non-fast-forward conflicts.
 * @param {unknown} error
 * @returns {boolean}
 */
function isReadOnlyTokenWriteError(error) {
  let cur = error;
  for (let depth = 0; depth < 4 && cur && typeof cur === "object"; depth++) {
    /** @type {Record<string, any>} */
    const rec = cur;
    const msg = [typeof rec.message === "string" ? rec.message : "", typeof rec.response?.data?.message === "string" ? rec.response.data.message : ""].join("\n");
    const status = typeof rec.status === "number" ? rec.status : typeof rec.response?.status === "number" ? rec.response.status : undefined;
    if (status === 403 && READ_ONLY_INTEGRATION_PATTERN.test(msg)) return true;
    if (
      Array.isArray(rec.errors) &&
      rec.errors.some((/** @type {any} */ entry) => typeof entry?.type === "string" && entry.type.toUpperCase() === "FORBIDDEN" && READ_ONLY_INTEGRATION_PATTERN.test(typeof entry?.message === "string" ? entry.message : msg))
    ) {
      return true;
    }
    cur = rec.cause;
  }
  return false;
}

/** Seconds precision, as the history's examples show. */
const timestamp = () => new Date().toISOString().replace(/\.\d{3}Z$/, "Z");

/**
 * The job's compiled configuration.
 * @param {Record<string, string | undefined>} env
 */
function readConfig(env) {
  const { workflow, generation, engine, goal } = readRoutingIdentity(env);
  // A level chosen at run time arrives resolved; anything else shares records across levels.
  const requestedLevel = env.GH_AW_ROUTING_LEVEL || "";
  const level = isConcreteLevel(requestedLevel) ? requestedLevel : "shared";
  let subAgentModels;
  if (env.GH_AW_INFO_SUB_AGENT_MODELS) {
    try {
      subAgentModels = JSON.parse(env.GH_AW_INFO_SUB_AGENT_MODELS);
    } catch (error) {
      throw new Error(`${ERR_CONFIG}: GH_AW_INFO_SUB_AGENT_MODELS is not JSON: ${getErrorMessage(error)}`, { cause: error });
    }
    if (!Array.isArray(subAgentModels)) throw new Error(`${ERR_CONFIG}: GH_AW_INFO_SUB_AGENT_MODELS must be an array`);
  }
  const exploreAllowedRaw = (env.GH_AW_ROUTING_EXPLORE_ALLOWED || "").trim();
  const prepare = exploreAllowedRaw === "true" ? { explore_allowed: true } : exploreAllowedRaw === "false" ? { explore_allowed: false } : null;
  const exploreReason = (env.GH_AW_ROUTING_EXPLORE_REASON || "").trim() || null;
  return {
    workflow,
    generation,
    scope: routingScope(engine, goal, level),
    branch: routingHistoryBranch(workflow),
    sessionFile: env.GH_AW_ROUTING_SESSION_FILE || DEFAULT_SESSION_FILE,
    subAgentModels,
    prepare,
    exploreReason,
  };
}

/**
 * Why this run must not update the history, or "" when it may: only first attempts of eligible
 * events (excluding non-target pull_request events) whose workflow definition comes from the
 * default branch are recorded.
 * @param {{attempt: number, workflowRef: string, defaultBranch: string, eventName?: string}} run
 */
function ineligibility({ attempt, workflowRef, defaultBranch, eventName = "" }) {
  if (attempt !== 1) return `attempt ${attempt} is a re-run; only first attempts are recorded`;
  if (!isDefaultBranchWorkflowRef(workflowRef, defaultBranch)) {
    return `the workflow definition comes from ${workflowRefTarget(workflowRef) || "an unknown ref"}, not the default branch`;
  }
  if (eventName && !isEligibleRun({ event: eventName, head_branch: defaultBranch }, defaultBranch)) {
    return `event ${eventName} is not eligible for routing history`;
  }
  return "";
}

/**
 * The run's unified session. A missing file means the usage artifact never arrived, which fails the
 * job, so the next save can charge the run as unsaved.
 * @param {string} file
 */
function readSession(file) {
  if (!fs.existsSync(file)) throw new Error(`${ERR_SYSTEM}: The run's unified session is missing (${file}); the usage artifact was not published`);
  return [...readJsonlFile(file, { strict: true })];
}

/**
 * A missing branch is an empty history (contract 5).
 * @param {string} workspaceDir
 * @param {string} workflow
 * @returns {{state: HistoryState, runs: any[]}}
 */
function readHistory(workspaceDir, workflow) {
  const statePath = path.join(workspaceDir, STATE_FILE);
  const runsPath = path.join(workspaceDir, RUNS_FILE);
  if (!fs.existsSync(statePath)) {
    return { state: emptyState(workflow), runs: [] };
  }
  /** @type {any} */
  let raw;
  try {
    raw = JSON.parse(fs.readFileSync(statePath, "utf8"));
  } catch (error) {
    throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} is not readable JSON: ${getErrorMessage(error)}`, { cause: error });
  }
  const parsed = raw;
  if (!hasRoutingStateEnvelope(parsed, workflow)) {
    throw new Error(`${ERR_VALIDATION}: ${routingStateReadGuidance(isRecord(parsed) ? parsed.v : undefined, workflow)}`);
  }
  if (!hasValidGenerationFence(parsed.generation)) {
    throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} has an invalid generation fence`);
  }
  if (!hasValidScopeRecords(parsed.scopes)) {
    throw new Error(`${ERR_VALIDATION}: ${STATE_FILE} has an invalid scope record`);
  }
  if (hasRetiredUnexplainedUnverified(parsed.unexplained_window)) {
    throw new Error(`${ERR_VALIDATION}: retired unexplained_window.unverified; ${routingStateReadGuidance(parsed.v, workflow)}`);
  }
  if (parsed.unexplained_window !== undefined && !isValidUnexplainedWindow(parsed.unexplained_window, parsed.reset_after_run)) {
    throw new Error(`${ERR_VALIDATION}: invalid unexplained_window; ${routingStateReadGuidance(parsed.v, workflow)}`);
  }
  const runs = fs.existsSync(runsPath) ? [...readJsonlFile(runsPath, { strict: true })] : [];
  return { state: raw, runs };
}

/**
 * @param {string} workspaceDir
 * @param {HistoryState} state
 * @param {any[]} runs
 * @param {string} runId
 */
function commitHistory(workspaceDir, state, runs, runId) {
  try {
    fs.writeFileSync(path.join(workspaceDir, STATE_FILE), `${JSON.stringify(state)}\n`);
    fs.writeFileSync(path.join(workspaceDir, RUNS_FILE), runs.map(line => `${JSON.stringify(line)}\n`).join(""));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Could not write the routing history: ${getErrorMessage(error)}`, { cause: error });
  }
  execGitSync(["add", "--", STATE_FILE, RUNS_FILE], { cwd: workspaceDir, stdio: "pipe" });
  execGitSync([...BOT_IDENTITY, "commit", "-m", `Record workflow run ${runId} in the routing history`], { cwd: workspaceDir, stdio: "pipe" });
}

/**
 * Check out the history branch in a fresh repository, creating it on the first write with a root
 * commit made through the API, which GitHub signs. If another run creates it first, use theirs.
 * @param {{githubClient: any, owner: string, repo: string, branch: string, workspaceDir: string, token: string, serverHost: string, remoteUrl?: string, canInitialize?: () => Promise<boolean>}} options
 * @returns {Promise<string | undefined>} the head the save builds on, or undefined if initialization was denied
 */
async function checkoutHistoryBranch({ githubClient, owner, repo, branch, workspaceDir, token, serverHost, remoteUrl, canInitialize }) {
  const env = { ...process.env, ...getGitAuthEnv(token) };
  execGitSync(["init", "--quiet"], { cwd: workspaceDir, stdio: "pipe" });
  execGitSync(["remote", "add", "origin", remoteUrl || `https://${serverHost}/${owner}/${repo}.git`], { cwd: workspaceDir, stdio: "pipe" });
  for (let attempt = 0; attempt < 2; attempt++) {
    try {
      execGitSync(["fetch", "--quiet", "--no-tags", "--depth=1", "origin", `+refs/heads/${branch}:refs/remotes/origin/history`], { cwd: workspaceDir, env, stdio: "pipe", suppressLogs: true });
      execGitSync(["checkout", "--quiet", "-B", branch, "refs/remotes/origin/history"], { cwd: workspaceDir, stdio: "pipe" });
      return execGitSync(["rev-parse", "HEAD"], { cwd: workspaceDir, stdio: "pipe" }).trim();
    } catch (error) {
      if (attempt > 0 || !/couldn't find remote ref|remote branch .* not found/i.test(getErrorMessage(error))) throw error;
    }
    if (canInitialize && !(await canInitialize())) return undefined;
    const { data: root } = await githubClient.rest.git.createCommit({ owner, repo, message: `Initialize ${branch}`, tree: EMPTY_TREE, parents: [] });
    core.info(`Created the history's root commit ${root.sha} (signature verified: ${root.verification?.verified === true})`);
    try {
      await githubClient.rest.git.createRef({ owner, repo, ref: `refs/heads/${branch}`, sha: root.sha });
    } catch (error) {
      if (!/422|Reference already exists/i.test(getErrorMessage(error))) throw error;
      core.info(`Another run created ${branch} first; recording on top of it`);
    }
  }
  throw new Error(`${ERR_API}: Could not check out ${branch}`);
}

/**
 * Index each valid non-empty fetched page with its deduplicated ascending run list and whole-second
 * edge bounds for atomic deleted-gap confirmation.
 * @param {Array<{ page: number, runs: any[], reachesStart: boolean, valid: boolean }>} pages
 */
function buildAtomicPages(pages) {
  return pages
    .filter(p => p.valid && p.runs.length > 0)
    .map(p => {
      let oldest = Infinity;
      let newest = -Infinity;
      let timed = true;
      /** @type {Map<number, any>} */
      const byNumber = new Map();
      for (const run of p.runs) {
        const sec = runCreatedSecond(run);
        if (sec === null) {
          timed = false;
        } else {
          if (sec < oldest) oldest = sec;
          if (sec > newest) newest = sec;
        }
        if (Number.isInteger(run?.run_number) && !byNumber.has(run.run_number)) {
          byNumber.set(run.run_number, run);
        }
      }
      const sorted = [...byNumber.values()].sort((a, b) => a.run_number - b.run_number);
      return { page: p.page, reachedStart: p.reachesStart, sorted, timed, oldest, newest };
    });
}

/**
 * Inspect whether `indexed` brackets both sides of an absent `[startNum, endNum]` range with a
 * higher listed neighbour strictly older than `RECENT_GAP_MS` (5 minutes), returning both
 * neighbours' creation seconds when confirmed or `null` otherwise.
 * @param {ReturnType<typeof buildAtomicPages>[number]} indexed
 * @param {number} startNum
 * @param {number} endNum
 * @param {number} nowMs
 * @returns {{ higherSec: number, lowerSec: number | null } | null}
 */
function oldGapNeighbours(indexed, startNum, endNum, nowMs) {
  if (!indexed || indexed.sorted.length === 0 || !(indexed.sorted[0].run_number < startNum)) return null;
  const higherIdx = indexed.sorted.findIndex(item => item.run_number > endNum);
  if (higherIdx <= 0) return null;
  const lower = indexed.sorted[higherIdx - 1];
  if (lower.run_number >= startNum) return null;
  const higher = indexed.sorted[higherIdx];
  const neighbourCreatedMs = Date.parse(higher.created_at);
  if (!Number.isFinite(neighbourCreatedMs) || nowMs - neighbourCreatedMs <= RECENT_GAP_MS) return null;
  const higherSec = runCreatedSecond(higher);
  if (higherSec === null) return null;
  return { higherSec, lowerSec: runCreatedSecond(lower) };
}

/**
 * An unseen gap `[startNum, endNum]` is confirmed deleted only when a single atomic unfiltered
 * page brackets both sides, its higher listed neighbour is older than `RECENT_GAP_MS`, and neither
 * neighbour sits on an open same-second page edge where tied runs could spill onto an adjacent page.
 * @param {number} startNum
 * @param {number} endNum
 * @param {ReturnType<typeof buildAtomicPages>} atomicPages
 * @param {number} nowMs
 */
function isConfirmedDeletedGap(startNum, endNum, atomicPages, nowMs) {
  for (const page of atomicPages) {
    const gap = oldGapNeighbours(page, startNum, endNum, nowMs);
    if (!gap) continue;
    const bottomSafe = page.reachedStart || (page.timed && gap.higherSec > page.oldest && gap.lowerSec !== null && gap.lowerSec > page.oldest);
    if (!bottomSafe) continue;
    const topSafe = page.page === 1 || (page.timed && gap.higherSec < page.newest && (gap.lowerSec === null || gap.lowerSec < page.newest));
    if (topSafe) return true;
  }
  return false;
}

/**
 * Partition fetched workflow runs strictly between `resetAfterRun` and `runNumber` into eligible
 * runs (first occurrence kept per run number) and ineligible run numbers.
 * @param {any[]} fetchedRuns
 * @param {{ resetAfterRun: number, runNumber: number, defaultBranch: string }} options
 */
function partitionListedRuns(fetchedRuns, { resetAfterRun, runNumber, defaultBranch }) {
  /** @type {Map<number, any>} */
  const eligibleByNumber = new Map();
  /** @type {Set<number>} */
  const ineligibleNumbers = new Set();
  for (const run of fetchedRuns) {
    const num = run.run_number;
    if (!Number.isInteger(num) || num <= resetAfterRun || num >= runNumber) continue;
    if (!isEligibleRun(run, defaultBranch)) {
      ineligibleNumbers.add(num);
      continue;
    }
    if (!eligibleByNumber.has(num)) eligibleByNumber.set(num, run);
  }
  return { eligibleByNumber, ineligibleNumbers };
}

/**
 * Verify interval coverage across `(scanFloor, runNumber)` and collect any unconfirmed missing run
 * numbers while respecting `BOUNDS.unresolved_runs`.
 * @param {{
 *   fetched: { runs: any[], pagesVerified: boolean, reachesStart: boolean },
 *   floor: number,
 *   scanFloor: number,
 *   runNumber: number,
 *   writtenNumbers: Set<number>,
 *   eligibleByNumber: Map<number, any>,
 *   ineligibleNumbers: Set<number>,
 *   atomicPages: ReturnType<typeof buildAtomicPages>,
 *   nowMs: number,
 * }} options
 * @returns {{ verified: boolean, reconciliationCeiling: number, unresolvedGaps: number[] }}
 */
function detectReconciliationGaps({ fetched, floor, scanFloor, runNumber, writtenNumbers, eligibleByNumber, ineligibleNumbers, atomicPages, nowMs }) {
  const needsInterval = runNumber > scanFloor + 1;
  const upperNeeded = runNumber - 1;
  /** @type {Set<number>} */
  const coveredInInterval = new Set();
  if (needsInterval) {
    for (const num of writtenNumbers) if (num > scanFloor && num <= upperNeeded) coveredInInterval.add(num);
    for (const num of eligibleByNumber.keys()) if (num > scanFloor && num <= upperNeeded) coveredInInterval.add(num);
    for (const num of ineligibleNumbers) if (num > scanFloor && num <= upperNeeded) coveredInInterval.add(num);
  }
  const intervalComplete = needsInterval && coveredInInterval.size === upperNeeded - scanFloor;

  let verified = fetched.pagesVerified;
  if (verified && needsInterval && !fetched.reachesStart && !intervalComplete && settledMinRunNumber(fetched.runs) > scanFloor) {
    verified = false;
  }

  let reconciliationCeiling = verified ? runNumber : floor;
  /** @type {number[]} */
  const unresolvedGaps = [];
  if (verified && needsInterval && !intervalComplete) {
    let prev = scanFloor;
    for (const next of [...[...coveredInInterval].sort((a, b) => a - b), upperNeeded + 1]) {
      const gapStart = prev + 1;
      const gapEnd = next - 1;
      prev = next;
      if (gapStart > gapEnd) continue;
      if (isConfirmedDeletedGap(gapStart, gapEnd, atomicPages, nowMs)) continue;
      if (unresolvedGaps.length + (gapEnd - gapStart + 1) > BOUNDS.unresolved_runs) {
        if (gapStart - 1 > floor) {
          reconciliationCeiling = gapStart - 1;
        } else {
          verified = false;
          reconciliationCeiling = floor;
          unresolvedGaps.length = 0;
        }
        break;
      }
      for (let num = gapStart; num <= gapEnd; num++) unresolvedGaps.push(num);
    }
  }

  return { verified, reconciliationCeiling, unresolvedGaps };
}

/**
 * Inspect one earlier eligible run's first attempt (and jobs when non-saved) to decide whether it
 * is still incomplete, owed as a listed reconciliation entry, or cleanly settled.
 * @param {{ githubClient: any, owner: string, repo: string, defaultBranch: string, run: any }} options
 * @returns {Promise<{ completed: boolean, listed: import("./routing_history.cjs").ListedRun | null }>}
 */
async function inspectEarlierRun({ githubClient, owner, repo, defaultBranch, run }) {
  let { status, conclusion } = run;
  // The listing describes the latest attempt. Only the first attempt can owe a save.
  if ((run.run_attempt || 1) > 1) {
    const { data: firstAttempt } = await githubClient.rest.actions.getWorkflowRunAttempt({ owner, repo, run_id: run.id, attempt_number: 1 });
    conclusion = firstAttempt.conclusion;
    status = firstAttempt.status ?? (conclusion ? "completed" : null);
  }
  if (status !== "completed") {
    return { completed: false, listed: null };
  }
  /** @type {import("./routing_history.cjs").ListedRun} */
  const listed = { id: String(run.id), number: run.run_number, conclusion: conclusion || "unknown" };
  let include = true;
  if (!isSavedConclusion(listed.conclusion)) {
    const jobs = await githubClient.paginate(githubClient.rest.actions.listJobsForWorkflowRunAttempt, { owner, repo, run_id: run.id, attempt_number: 1, per_page: 100 });
    listed.agent_ran = jobs.some((/** @type {any} */ job) => job?.name === "agent" && job.conclusion !== "skipped" && Boolean(job.started_at));
    const writer = jobs.find((/** @type {any} */ job) => job?.name === WRITER_JOB);
    // Nothing is owed by a run compiled while adaptive routing was off or for a dry run
    // (both omit the history job), by a run whose history job succeeded, or by a pull_request
    // run whose history job was skipped by workflow eligibility conditions. A zero-job startup
    // failure is recorded as no_agent.
    const writerSettled = writer && (writer.conclusion === "success" || (run.event === "pull_request" && writer.conclusion === "skipped"));
    if (jobs.length > 0 && (!writer || writerSettled)) include = false;
  }
  if (include && !listed.agent_ran && (run.event === "pull_request_target" || run.event === "pull_request")) {
    // head_branch is the PR source, and GitHub may omit PR metadata altogether.
    // Uncharged entries need a confirmed default base to age out a charge.
    const prs = run.pull_requests;
    include = Array.isArray(prs) && prs.length > 0 && prs.every(pr => pr?.base?.ref === defaultBranch);
  }
  return { completed: true, listed: include ? listed : null };
}

/**
 * Reconcile earlier eligible first attempts whose own save never landed (contract 5) using at most
 * 2 unfiltered `listWorkflowRuns` pages per invocation.
 *
 * - Empty history (`state.generation === null`): returns immediately with 0 REST calls so the first
 *   writer establishes `reconciled_through = runNumber`.
 * - Sequential runs (`runNumber <= floor + 1` and no pending `unresolved_runs`): returns immediately
 *   with 0 REST calls.
 * - Gaps or pending obligations: fetches 1 to 2 unfiltered pages (covering default-branch,
 *   `pull_request_target`, and ineligible runs together), inspects jobs only for eligible non-success
 *   runs, and fails closed (`verified: false`) when the gap exceeds 200 runs or the 2-call budget is
 *   exhausted.
 * @param {{githubClient: any, owner: string, repo: string, workflowFile: string, defaultBranch: string, runId: string, runNumber: number, state: HistoryState, runs: any[], generation: string, listBudget?: {remaining: number}}} options
 * @returns {Promise<{listing: any[], reconciliation: import("./routing_history.cjs").ReconciliationCoverage}>}
 */
async function listRuns({ githubClient, owner, repo, workflowFile, defaultBranch, runId, runNumber, state, runs, generation, listBudget = { remaining: MAX_LIST_CALLS } }) {
  // An explicit reset establishes coverage even before the first run sets a generation.
  const hasCoverage = state.reset_after_run > 0 || typeof state.reconciled_through === "number";
  const currentGeneration = state.generation;
  if ((!currentGeneration && !hasCoverage) || runNumber <= state.reset_after_run + 1 || (currentGeneration && currentGeneration.hash !== generation && runNumber <= currentGeneration.since_run)) {
    return { listing: [], reconciliation: { verified: true, unresolved: [], resolved: [] } };
  }

  const nowMs = Date.now();
  const baseReconciled = typeof state.reconciled_through === "number" ? state.reconciled_through : 0;
  const floor = Math.max(baseReconciled, state.reset_after_run || 0);
  // Leave tracked unresolved runs at or above this writer's number for a later writer to handle.
  const prevUnresolved = new Set((Array.isArray(state.unresolved_runs) ? state.unresolved_runs : []).filter(n => Number.isInteger(n) && n > state.reset_after_run && n < runNumber));
  const written = new Set(runs.map(line => line.run));
  const writtenNumbers = new Set(runs.map(line => line.number));
  writtenNumbers.add(runNumber);

  // Advance past contiguous runs already recorded in runs.jsonl (e.g. upgrading a legacy state).
  let scanFloor = floor;
  while (scanFloor + 1 < runNumber && writtenNumbers.has(scanFloor + 1)) scanFloor += 1;

  if (runNumber <= scanFloor + 1 && prevUnresolved.size === 0) {
    return { listing: [], reconciliation: { verified: true, unresolved: [], resolved: [] } };
  }

  const needsInterval = runNumber > scanFloor + 1;
  /** @param {any[]} page1Runs */
  const needsPage2 = page1Runs => {
    const settled = settledMinRunNumber(page1Runs);
    if (needsInterval && settled > scanFloor) return true;
    if (prevUnresolved.size === 0) return false;
    const page1Nums = new Set(page1Runs.map(r => r.run_number));
    return [...prevUnresolved].some(n => !page1Nums.has(n) && !(settled < n));
  };

  const fetched = await fetchRecentWorkflowRuns({
    githubClient,
    owner,
    repo,
    workflowFile,
    needsPage2,
    budget: listBudget,
  });
  if (fetched.page2Error !== undefined) {
    core.warning(`Could not list page 2 of earlier runs: ${getErrorMessage(fetched.page2Error)}`);
  }
  if (fetched.pages.length === 0) {
    return { listing: [], reconciliation: { verified: false } };
  }

  const { eligibleByNumber, ineligibleNumbers } = partitionListedRuns(fetched.runs, {
    resetAfterRun: state.reset_after_run,
    runNumber,
    defaultBranch,
  });
  const atomicPages = buildAtomicPages(fetched.pages);
  const { verified, reconciliationCeiling, unresolvedGaps } = detectReconciliationGaps({
    fetched,
    floor,
    scanFloor,
    runNumber,
    writtenNumbers,
    eligibleByNumber,
    ineligibleNumbers,
    atomicPages,
    nowMs,
  });

  const listing = [];
  /** @type {Set<number>} */
  const unresolved = new Set(verified ? unresolvedGaps : []);
  /** @type {Set<number>} */
  const resolved = new Set();

  for (const num of [...eligibleByNumber.keys()].sort((a, b) => a - b)) {
    const isTrackedUnresolved = prevUnresolved.has(num);
    // Defer runs above reconciliationCeiling so no charge lands outside persisted verified coverage.
    if (!isTrackedUnresolved && (!verified || num <= floor || num > reconciliationCeiling)) continue;
    const run = eligibleByNumber.get(num);
    const id = String(run.id);
    if (id === runId || written.has(id) || writtenNumbers.has(num)) {
      if (isTrackedUnresolved) resolved.add(num);
      continue;
    }
    try {
      const inspected = await inspectEarlierRun({ githubClient, owner, repo, defaultBranch, run });
      if (!inspected.completed) {
        unresolved.add(num);
        continue;
      }
      if (inspected.listed) listing.push(inspected.listed);
      if (isTrackedUnresolved) resolved.add(num);
    } catch (error) {
      // Keep this run unresolved so a per-run API failure does not discard other resolved runs or verified coverage.
      core.warning(`Could not inspect earlier run ${num} (${id}): ${getErrorMessage(error)}`);
      unresolved.add(num);
    }
  }

  for (const num of prevUnresolved) {
    if (eligibleByNumber.has(num) || resolved.has(num)) continue;
    if (writtenNumbers.has(num) || ineligibleNumbers.has(num) || isConfirmedDeletedGap(num, num, atomicPages, nowMs)) {
      // Gap-only entries expire only when an atomic unfiltered page confirms their absence.
      resolved.add(num);
    } else {
      unresolved.add(num);
    }
  }

  return {
    listing,
    reconciliation: {
      verified,
      ...(verified && reconciliationCeiling < runNumber ? { ceiling: reconciliationCeiling } : {}),
      unresolved: [...unresolved].sort((a, b) => a - b),
      resolved: [...resolved].sort((a, b) => a - b),
    },
  };
}

/**
 * Annotate the current run's line returned by `applyRun` with bound receipt metadata, judge
 * answers, and error categories without mutating the reducer output.
 * @param {{
 *   lines: import("./routing_history.cjs").RunLine[],
 *   runEvidence: import("./routing_history.cjs").RunEvidence,
 *   errors?: string[],
 * }} options
 * @returns {import("./routing_history.cjs").RunLine[]}
 */
function annotateRecordedLines({ lines, runEvidence, errors }) {
  const runId = runEvidence.run.id;
  const receipt = runEvidence.receipt ?? null;
  let annotatedOwn = false;
  return lines.map(entry => {
    if (annotatedOwn || entry.run !== runId) return entry;
    annotatedOwn = true;
    if (entry.note === "before_reset" || entry.note === "older_definition") return entry;
    /** @type {Partial<import("./routing_history.cjs").RunLine>} */
    const extra = {};
    if (receiptBound(receipt, runEvidence) && isRecord(receipt) && typeof receipt.reason === "string" && receipt.reason) {
      extra.reason = receipt.reason;
      const cap = receipt.concurrency?.capacity;
      if (typeof cap === "number" && Number.isInteger(cap) && cap >= 0) extra.capacity = cap;
    }
    if (entry.outcome === "success" && runEvidence.quality) extra.quality = runEvidence.quality;
    if (entry.outcome === "failure") {
      if (runEvidence.environment) extra.environment = runEvidence.environment;
      if (errors) extra.errors = errors;
    }
    return Object.keys(extra).length > 0 ? { ...entry, ...extra } : entry;
  });
}

/**
 * Collect notable reconciliation and state transition anomalies between the previous and next
 * history states for log lines and the step summary.
 * @param {{
 *   prevState: HistoryState,
 *   nextState: HistoryState,
 *   lines: import("./routing_history.cjs").RunLine[],
 *   reconciliation: import("./routing_history.cjs").ReconciliationCoverage,
 *   scope: string,
 * }} options
 * @returns {string[]}
 */
function collectTransitionAnomalies({ prevState, nextState, lines, reconciliation, scope }) {
  /** @type {string[]} */
  const anomalies = [];
  if (reconciliation.verified === false) anomalies.push("reconciliation_unverified");
  const unsavedCount = lines.filter(entry => entry.note === "unsaved" && entry.unexplained === true).length;
  if (unsavedCount > 0) anomalies.push(`charged ${unsavedCount} unsaved run(s)`);
  if (prevState.unexplained < 2 && nextState.unexplained >= 2) anomalies.push(`unexplained reached ${nextState.unexplained} (exploration paused)`);
  else if (prevState.unexplained >= 2 && nextState.unexplained < 2) {
    anomalies.push(`unexplained dropped to ${nextState.unexplained} (unexplained-run pause cleared; exploration still requires verified save coverage)`);
  }
  const prevIncumbent = prevState.scopes[scope]?.incumbent ?? null;
  const nextIncumbent = nextState.scopes[scope]?.incumbent ?? null;
  if (prevIncumbent && nextIncumbent && prevIncumbent !== nextIncumbent) anomalies.push(`incumbent switched ${prevIncumbent} -> ${nextIncumbent}`);
  return anomalies;
}

/** @param {string} serverUrl */
function hostOf(serverUrl) {
  try {
    return new URL(serverUrl).host;
  } catch (error) {
    throw new Error(`${ERR_CONFIG}: GITHUB_SERVER_URL is not a URL: ${getErrorMessage(error)}`, { cause: error });
  }
}

/** @param {string} parent */
function makeWorkspace(parent) {
  try {
    return fs.mkdtempSync(path.join(parent, "gh-aw-routing-history-"));
  } catch (error) {
    throw new Error(`${ERR_SYSTEM}: Could not create a directory for the history branch: ${getErrorMessage(error)}`, { cause: error });
  }
}

/**
 * Log a pull_request trust skip at warning level on verification errors, info otherwise.
 * @param {string} prefix
 * @param {{ reason: string, detail: string }} result
 */
function logPullRequestTrustSkip(prefix, result) {
  const log = result.reason === "lockfile_verification_failed" ? core.warning : core.info;
  log(`${prefix}: ${result.detail}`);
}

/** @param {unknown} error */
function warnReadOnlyPullRequestToken(error) {
  core.warning(`Skipping pull_request routing history write: GITHUB_TOKEN lacks write permission (${getErrorMessage(error)})`);
}

/**
 * Wrap `pushSignedCommitsFn` for `pull_request` runs so every attempt rechecks live lockfile trust
 * before pushing and unexpected read-only token errors exit cleanly without retrying.
 * @param {{ githubClient: any, ctx: any, env: Record<string, string | undefined>, runId: string, basePushSignedCommits: any, onAbortedPush: () => void }} options
 */
function wrapPullRequestPush({ githubClient, ctx, env, runId, basePushSignedCommits, onAbortedPush }) {
  return async (/** @type {any} */ pushOpts) => {
    const recheck = await checkPullRequestSaveTrust({ githubClient, ctx, env });
    if (!recheck.trusted) {
      onAbortedPush();
      logPullRequestTrustSkip(`Not recording run ${runId} in the routing history before push`, recheck);
      return undefined;
    }
    try {
      return await basePushSignedCommits(pushOpts);
    } catch (error) {
      if (isReadOnlyTokenWriteError(error)) {
        onAbortedPush();
        warnReadOnlyPullRequestToken(error);
        return undefined;
      }
      throw error;
    }
  };
}

/**
 * Shared pull_request trust check used before artifact download (`verifyTrustMain`), on entry to
 * `main()`, and before every push attempt. Never reverses a prepare-time denial or missing trust
 * signal, resolves the live default branch from the repository API, and fails closed on any
 * lockfile mismatch or API error.
 * @param {{ githubClient: any, ctx: any, env: Record<string, string | undefined> }} options
 * @returns {Promise<{ trusted: true, defaultBranch: string, workflowPath: string, blobSha: string } | { trusted: false, reason: string, detail: string }>}
 */
async function checkPullRequestSaveTrust({ githubClient, ctx, env }) {
  if ((env.GH_AW_ROUTING_PR_TRUSTED || "").trim() !== "true") {
    return { trusted: false, reason: "prepare_not_trusted", detail: "pre-run preparation did not grant trust" };
  }
  return verifyPullRequestTrust({ githubClient, ctx, env });
}

/**
 * Pre-download trust verification step for `pull_request` runs in `push_routing_history`.
 * Exits cleanly with output `verified=false` on any trust denial, lockfile mismatch, or
 * verification error so untrusted artifacts are never downloaded and history is untouched.
 * @param {{ github?: any, context?: any, env?: Record<string, string | undefined> }} [options]
 */
async function verifyTrustMain(options = {}) {
  const githubClient = options.github || github;
  const ctx = options.context || context;
  const env = options.env || process.env;
  const eventName = env.GITHUB_EVENT_NAME || ctx.eventName || "";
  if (eventName !== "pull_request") {
    core.setOutput("verified", "true");
    return;
  }
  if (env.GH_AW_ROUTING_ENABLED === "false") {
    core.setOutput("verified", "false");
    core.info("Skipping pull_request routing history: model routing was bypassed for this run");
    return;
  }
  const result = await checkPullRequestSaveTrust({ githubClient, ctx, env });
  if (!result.trusted) {
    core.setOutput("verified", "false");
    logPullRequestTrustSkip("Skipping pull_request routing history before artifact download", result);
    return;
  }
  core.setOutput("verified", "true");
  core.info(`Verified pull_request routing lockfile ${result.workflowPath} (${result.blobSha.slice(0, 7)}) matches ${result.defaultBranch}`);
}

/**
 * @param {{github?: any, context?: any, env?: Record<string, string | undefined>, workspaceDir?: string, remoteUrl?: string, pushSignedCommitsFn?: any, execGetExecOutput?: any, sleepFn?: (delay: number) => Promise<void>}} [options]
 *   Tests replace the API client, the remote and the signed push.
 */
async function main(options = {}) {
  const githubClient = options.github || github;
  const ctx = options.context || context;
  const env = options.env || process.env;
  const config = readConfig(env);
  const { owner, repo } = ctx.repo;
  const runId = String(ctx.runId);
  if (env.GH_AW_ROUTING_ENABLED === "false") {
    core.info(`Not recording run ${runId} in the routing history: model routing was bypassed for this run`);
    return;
  }
  const attempt = Number(env.GITHUB_RUN_ATTEMPT || "1");
  const workflowRef = env.GITHUB_WORKFLOW_REF || "";
  const eventName = env.GITHUB_EVENT_NAME || ctx.eventName || "";
  let defaultBranch = "";
  if (eventName === "pull_request") {
    const trust = await checkPullRequestSaveTrust({ githubClient, ctx, env });
    if (!trust.trusted) {
      logPullRequestTrustSkip(`Not recording run ${runId} in the routing history`, trust);
      return;
    }
    defaultBranch = trust.defaultBranch;
  } else {
    defaultBranch = ctx.payload?.repository?.default_branch || (await githubClient.rest.repos.get({ owner, repo })).data.default_branch;
    const skipped = ineligibility({ attempt, workflowRef, defaultBranch, eventName });
    if (skipped) {
      core.info(`Not recording run ${runId} in the routing history: ${skipped}`);
      return;
    }
  }

  const evidence = sessionEvidence(readSession(config.sessionFile), config.subAgentModels, message => core.warning(message));
  const token = env.GH_TOKEN || "";
  const serverHost = hostOf(env.GITHUB_SERVER_URL || "https://github.com");
  const workspaceDir = options.workspaceDir || makeWorkspace(env.RUNNER_TEMP || os.tmpdir());
  /** @type {string | undefined} */
  let baseRef;
  try {
    baseRef = await checkoutHistoryBranch({
      githubClient,
      owner,
      repo,
      branch: config.branch,
      workspaceDir,
      token,
      serverHost,
      remoteUrl: options.remoteUrl,
      canInitialize:
        eventName === "pull_request"
          ? async () => {
              const trust = await checkPullRequestSaveTrust({ githubClient, ctx, env });
              if (!trust.trusted) logPullRequestTrustSkip(`Not recording run ${runId} before initializing the routing history`, trust);
              return trust.trusted;
            }
          : undefined,
    });
  } catch (error) {
    if (eventName === "pull_request" && isReadOnlyTokenWriteError(error)) {
      warnReadOnlyPullRequestToken(error);
      return;
    }
    throw error;
  }
  if (baseRef === undefined) return;
  const initial = readHistory(workspaceDir, config.workflow);
  const workflowSpec = workflowRef.slice(0, workflowRef.lastIndexOf("@"));
  const workflowFile = path.posix.basename(workflowSpec);
  const run = { id: runId, number: Number(ctx.runNumber), attempt };
  const listBudget = { remaining: MAX_LIST_CALLS };
  /** @type {any[]} */
  let recorded = [];
  /** @type {string[]} */
  let committedAnomalies = [];
  /** @param {{state: HistoryState, runs: any[]}} history */
  const record = async history => {
    if (history.runs.some(entry => entry.run === runId)) {
      recorded = [];
      committedAnomalies = [];
      return false;
    }
    /** @type {any[]} */
    let listing = [];
    /** @type {import("./routing_history.cjs").ReconciliationCoverage} */
    let reconciliation = { verified: false };
    try {
      ({ listing, reconciliation } = await listRuns({
        githubClient,
        owner,
        repo,
        workflowFile,
        defaultBranch,
        runId,
        runNumber: run.number,
        state: history.state,
        runs: history.runs,
        generation: config.generation,
        listBudget,
      }));
    } catch (error) {
      // Runs this save cannot charge stay unreconciled for the next save.
      core.warning(`Could not list earlier runs to charge unsaved ones: ${getErrorMessage(error)}`);
    }
    const runEvidence = {
      workflow: config.workflow,
      run,
      at: timestamp(),
      generation: config.generation,
      scope: config.scope,
      observation: evidence.observation,
      pair: evidence.pair,
      cost: evidence.cost,
      receipt: evidence.receipt ?? null,
      prepare: config.prepare,
      quality: evidence.quality ?? null,
      environment: evidence.environment ?? null,
      threat_detected: Boolean(evidence.threatDetected),
      pre_selection_failure: Boolean(evidence.preSelectionFailure),
      listing,
      reconciliation,
    };
    const result = applyRun(history.state, history.runs, runEvidence);
    const annotatedLines = annotateRecordedLines({ lines: result.lines, runEvidence, errors: evidence.errors });
    const anomalies = collectTransitionAnomalies({ prevState: history.state, nextState: result.state, lines: annotatedLines, reconciliation, scope: config.scope });
    recorded = annotatedLines;
    if (annotatedLines.length > 0) {
      committedAnomalies = anomalies;
      commitHistory(workspaceDir, result.state, trimRuns([...history.runs, ...annotatedLines]), runId);
      return true;
    }
    committedAnomalies = [];
    return false;
  };
  if (!(await record(initial))) {
    core.info(`Run ${runId} is already in the routing history`);
    return;
  }
  let pushAborted = false;
  const pushSignedCommitsFn =
    eventName === "pull_request"
      ? wrapPullRequestPush({
          githubClient,
          ctx,
          env,
          runId,
          basePushSignedCommits: options.pushSignedCommitsFn || pushSignedCommits,
          onAbortedPush: () => {
            pushAborted = true;
          },
        })
      : options.pushSignedCommitsFn;
  const pushed = await pushRepoMemoryChangesWithRetry({
    githubClient,
    targetOwner: owner,
    targetRepoName: repo,
    targetRepo: `${owner}/${repo}`,
    branchName: config.branch,
    baseRef,
    workspaceDir,
    ghToken: token,
    serverHost,
    reapply: () => record(readHistory(workspaceDir, config.workflow)),
    ...(options.remoteUrl ? { originUrlForPush: options.remoteUrl, repoUrlForRetry: options.remoteUrl } : {}),
    ...(pushSignedCommitsFn ? { pushSignedCommitsFn } : {}),
    ...(options.execGetExecOutput ? { execGetExecOutput: options.execGetExecOutput } : {}),
    ...(options.sleepFn ? { sleepFn: options.sleepFn } : {}),
  });
  if (pushed === false) return;
  if (pushed === undefined) {
    if (!pushAborted) core.info(`Run ${runId} was already in the routing history when this save re-read it`);
    return;
  }
  const own = recorded.find(line => line.run === runId);
  const counted = own?.counted ? "counted" : `not counted${own?.note ? ` (${own.note})` : ""}`;
  const anomalySuffix = committedAnomalies.length > 0 ? `; transitions/anomalies: ${committedAnomalies.join(", ")}` : "";
  core.info(`Recorded run ${runId} in ${config.branch}: ${own?.pair ?? "no pair"}, ${own?.outcome ?? "no outcome"}, ${counted}${anomalySuffix}`);
  await core.summary.addRaw(formatRunSummary({ runId, branch: config.branch, own, evidence, config, anomalies: committedAnomalies })).write();
}

/**
 * Render the Markdown run summary for `push_routing_history`.
 * @param {{ runId: string, branch: string, own: any, evidence: ReturnType<typeof sessionEvidence>, config: ReturnType<typeof readConfig>, anomalies: string[] }} info
 */
function formatRunSummary({ runId, branch, own, evidence, config, anomalies }) {
  const counted = own?.counted ? "counted" : `not counted${own?.note ? ` (${own.note})` : ""}`;
  const lines = [`### Adaptive routing history`, ``, `Recorded run ${runId} in \`${branch}\`: ${own?.pair ? `\`${own.pair}\`` : "no pair"}, ${own?.outcome ?? "no outcome"}, ${counted}.`];
  if (own?.quality) {
    const qualityNote = own.counted && own.outcome === "success" && own.quality === "NO" ? " (counted as a failure)" : "";
    lines.push("", `Routing judge: quality ${own.quality}${qualityNote}.`);
  }
  if (own?.environment) lines.push("", `Routing judge: environment ${own.environment}${own.errors?.length ? ` (${own.errors.join(", ")})` : ""}.`);
  const receipt = evidence.receipt;
  const actualCredits = typeof evidence.cost?.credits === "number" ? `${evidence.cost.credits} actually spent` : null;
  if (isRecord(receipt)) {
    const details = [];
    if (typeof receipt.ordinary === "string") details.push(`ordinary: \`${receipt.ordinary}\``);
    if (typeof receipt.selected === "string") details.push(`selected: \`${receipt.selected}\``);
    const observedPair = evidence.actualPair || (evidence.servedSelected ? evidence.pair : null);
    details.push(`actual: ${observedPair ? `\`${observedPair}\`` : "unknown"}`);
    if (typeof receipt.would === "string" && receipt.would) details.push(`would: \`${receipt.would}\``);
    if (typeof receipt.role === "string") details.push(`role: \`${receipt.role}\``);
    if (typeof receipt.reason === "string") details.push(`reason: \`${receipt.reason}\``);
    if (config.exploreReason) details.push(`explore: \`${config.exploreReason}\``);
    if (details.length > 0) lines.push(``, details.join(", ") + ".");
    if (receipt.reason === "selection_rejected") {
      lines.push(``, `Adaptive routing selection was rejected by a per-model guard (\`selection_rejected\`); AWF served ordinary routing.`);
    } else if (receipt.reason === "router_fallback") {
      lines.push(``, `The router could not select a model (\`router_fallback\`); AWF served an eligible fallback pair${evidence.fallbackReason ? ` (${evidence.fallbackReason})` : ""}.`);
    }
    const costParts = isRecord(receipt.costs)
      ? Object.entries(receipt.costs)
          .filter(([, entry]) => isRecord(entry) && typeof entry.credits === "number" && (entry.basis === "measured" || entry.basis === "estimated"))
          .map(([pair, entry]) => `\`${pair}\`: ${entry.basis} ${entry.credits} credits at selection`)
      : [];
    if (costParts.length > 0) {
      lines.push(``, `Selection costs: ${costParts.join("; ")}${actualCredits ? `; ${actualCredits}` : ""}.`);
    } else if (actualCredits) {
      lines.push(``, `Actual bill: ${actualCredits}.`);
    }
  } else {
    if (config.exploreReason) lines.push(``, `Prepare exploration: \`${config.exploreReason}\`.`);
    if (evidence.actualPair) lines.push(``, `Actual observed pair: \`${evidence.actualPair}\`.`);
    if (evidence.selectionSource === "fallback") {
      lines.push(``, `Served by router fallback${evidence.fallbackReason ? ` (\`${evidence.fallbackReason}\`)` : ""}${evidence.fallbackTier ? ` in tier \`${evidence.fallbackTier}\`` : ""}.`);
    }
    if (actualCredits) lines.push(``, `Actual bill: ${actualCredits}.`);
  }
  if (anomalies.length > 0) {
    lines.push(``, `Transitions and anomalies: ${anomalies.join("; ")}.`);
  }
  return lines.join("\n") + "\n";
}

module.exports = {
  annotateRecordedLines,
  checkPullRequestSaveTrust,
  checkoutHistoryBranch,
  collectTransitionAnomalies,
  formatRunSummary,
  ineligibility,
  isReadOnlyTokenWriteError,
  listRuns,
  main,
  readConfig,
  readHistory,
  verifyTrustMain,
};
