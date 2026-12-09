// Read-only evidence for the pre-run decision. The writer reconciles only lower run numbers;
// a decision must also respect results that finished before it, regardless of run number.

const { getErrorMessage } = require("./error_helpers.cjs");

/** @typedef {{run_number: number, event: string, head_branch: string | null, status: string, run_attempt?: number, conclusion?: string | null, first_attempt_conclusion?: string | null, actor?: { login?: string | null, type?: string | null } | null, triggering_actor?: { login?: string | null, type?: string | null } | null, repository?: { id?: number | null, full_name?: string | null } | null, head_repository?: { id?: number | null, full_name?: string | null } | null, pull_requests?: Array<{ base?: { ref?: string | null } | null }> | null}} WorkflowRun */

const GIT_SHA = /^[0-9a-f]{40}$/i;

/** @param {any} data */
const isValidFileBlob = data => Boolean(data && data.type === "file" && typeof data.sha === "string" && GIT_SHA.test(data.sha));

/**
 * Whether an account object or login represents a GitHub Bot account (`type === "Bot"`,
 * case-insensitive, or a `[bot]` login suffix fallback when `type` is absent).
 * @param {{ login?: unknown, type?: unknown } | null | undefined} account
 * @param {unknown} [login]
 * @returns {boolean}
 */
function isBotAccount(account, login) {
  if (typeof account?.type === "string" && account.type.trim().toLowerCase() === "bot") {
    return true;
  }
  for (const candidate of [login, account?.login]) {
    if (typeof candidate === "string" && candidate.trim().toLowerCase().endsWith("[bot]")) {
      return true;
    }
  }
  return false;
}

/**
 * Extract the git ref suffix after `@` from a `GITHUB_WORKFLOW_REF` value.
 * @param {string | undefined} workflowRef
 * @returns {string}
 */
function workflowRefTarget(workflowRef) {
  const raw = workflowRef || "";
  return raw.slice(raw.lastIndexOf("@") + 1);
}

/**
 * Extract `.github/workflows/<file>` from `GITHUB_WORKFLOW_REF`, confirming it belongs to `owner/repo`.
 * @param {string | undefined} workflowRef
 * @param {string} owner
 * @param {string} repo
 * @returns {string | null}
 */
function workflowPathFromRef(workflowRef, owner, repo) {
  const raw = workflowRef || "";
  const atIdx = raw.lastIndexOf("@");
  if (atIdx <= 0) return null;
  const spec = raw.slice(0, atIdx);
  const prefix = `${owner}/${repo}/`.toLowerCase();
  if (!spec.toLowerCase().startsWith(prefix)) return null;
  const relPath = spec.slice(prefix.length);
  if (!relPath.startsWith(".github/workflows/")) return null;
  const fileName = relPath.slice(".github/workflows/".length);
  if (!fileName || fileName.includes("/") || fileName.includes("\\") || fileName === "." || fileName === "..") return null;
  return relPath;
}

/**
 * Whether `workflowRef` resolves to the repository's default branch (`refs/heads/<defaultBranch>`).
 * @param {string | undefined} workflowRef
 * @param {string | undefined} defaultBranch
 * @returns {boolean}
 */
function isDefaultBranchWorkflowRef(workflowRef, defaultBranch) {
  return Boolean(defaultBranch) && workflowRefTarget(workflowRef) === `refs/heads/${defaultBranch}`;
}

/**
 * Whether a listed `pull_request` run has confirmed same-repository metadata and is neither
 * triggered by a bot account nor known from run-list metadata to target a non-default branch.
 * @param {Pick<WorkflowRun, "event" | "head_branch"> & Partial<Pick<WorkflowRun, "actor" | "triggering_actor" | "repository" | "head_repository" | "pull_requests">>} run
 * @param {string} defaultBranch
 * @returns {boolean}
 */
function isEligiblePullRequestRun(run, defaultBranch) {
  const headRepo = run.head_repository;
  const baseRepo = run.repository;
  if (!headRepo || typeof headRepo !== "object" || !baseRepo || typeof baseRepo !== "object") {
    return false;
  }
  const hasId = headRepo.id != null || baseRepo.id != null;
  const sameById = Number.isSafeInteger(headRepo.id) && Number.isSafeInteger(baseRepo.id) && headRepo.id === baseRepo.id;
  const sameByName = typeof headRepo.full_name === "string" && headRepo.full_name !== "" && typeof baseRepo.full_name === "string" && baseRepo.full_name !== "" && headRepo.full_name.toLowerCase() === baseRepo.full_name.toLowerCase();
  if (hasId ? !sameById : !sameByName) {
    return false;
  }
  if (isBotAccount(run.actor) || isBotAccount(run.triggering_actor)) {
    return false;
  }
  if (defaultBranch && Array.isArray(run.pull_requests) && run.pull_requests.length > 0 && run.pull_requests.every(pr => typeof pr?.base?.ref === "string" && pr.base.ref !== defaultBranch)) {
    return false;
  }
  return true;
}

/**
 * GitHub lists pull_request_target runs under the PR branch even though their definition
 * comes from the default branch. Same-repository non-bot pull_request runs are also
 * eligible; pull_request_review and pull_request_review_comment remain excluded.
 * @param {Pick<WorkflowRun, "event" | "head_branch"> & Partial<Pick<WorkflowRun, "actor" | "triggering_actor" | "repository" | "head_repository" | "pull_requests">>} run
 * @param {string} defaultBranch
 */
function isEligibleRun(run, defaultBranch) {
  const event = run.event || "";
  if (event === "pull_request") return isEligiblePullRequestRun(run, defaultBranch);
  if (event === "pull_request_target") return true;
  if (/^pull_request/.test(event)) return false;
  return run.head_branch === defaultBranch;
}

/**
 * Verify that a `pull_request` run is a first-attempt, same-repository, non-bot run
 * targeting the repository's live default branch whose executing workflow lockfile blob matches
 * the current `refs/heads/<defaultBranch>` lockfile blob. Resolves the current default branch
 * from the repository API rather than the event payload snapshot, and fails closed on any
 * mismatch or API error.
 *
 * @param {{
 *   githubClient: any,
 *   ctx: any,
 *   env: Record<string, string | undefined>,
 * }} options
 * @returns {Promise<{ trusted: true, defaultBranch: string, workflowPath: string, blobSha: string } | { trusted: false, reason: string, detail: string }>}
 */
async function verifyPullRequestTrust({ githubClient, ctx, env }) {
  const attempt = Number(env.GITHUB_RUN_ATTEMPT || "1");
  if (attempt !== 1) {
    return { trusted: false, reason: "rerun", detail: `attempt ${attempt} is a re-run; only first attempts are trusted` };
  }
  const owner = ctx?.repo?.owner || "";
  const repo = ctx?.repo?.repo || "";
  if (!owner || !repo) {
    return { trusted: false, reason: "untrusted_pull_request", detail: "repository owner/name is missing" };
  }
  const payload = ctx?.payload;
  const pr = payload?.pull_request;
  if (!pr || typeof pr !== "object") {
    return { trusted: false, reason: "untrusted_pull_request", detail: "pull_request payload metadata is missing" };
  }
  const expectedRepoId = env.GITHUB_REPOSITORY_ID ?? payload?.repository?.id;
  const headRepoId = pr.head?.repo?.id;
  if (expectedRepoId == null || headRepoId == null || String(headRepoId) !== String(expectedRepoId)) {
    return { trusted: false, reason: "untrusted_pull_request", detail: "pull request is from a fork or missing head repository metadata" };
  }
  const actor = env.GITHUB_ACTOR || ctx?.actor || "";
  if (isBotAccount(payload.sender, actor) || isBotAccount(pr.user)) {
    return { trusted: false, reason: "untrusted_pull_request", detail: "bot-triggered or bot-authored pull request runs are excluded" };
  }
  const workflowRef = env.GITHUB_WORKFLOW_REF || "";
  const workflowPath = workflowPathFromRef(workflowRef, owner, repo);
  if (!workflowPath) {
    return { trusted: false, reason: "untrusted_pull_request", detail: `workflow ref ${workflowRef || "unknown"} does not name a repository workflow file` };
  }
  const sha = String(env.GITHUB_WORKFLOW_SHA || env.GITHUB_SHA || ctx?.sha || "").trim();
  if (!GIT_SHA.test(sha)) {
    return { trusted: false, reason: "untrusted_pull_request", detail: "executing workflow commit SHA is missing or invalid" };
  }
  let defaultBranch = "";
  try {
    const repoRes = await githubClient.rest.repos.get({ owner, repo });
    defaultBranch = typeof repoRes?.data?.default_branch === "string" ? repoRes.data.default_branch : "";
  } catch (error) {
    return { trusted: false, reason: "lockfile_verification_failed", detail: `could not resolve current default branch: ${getErrorMessage(error)}` };
  }
  if (!defaultBranch) {
    return { trusted: false, reason: "lockfile_verification_failed", detail: "current default branch is unknown" };
  }
  if (pr.base?.ref !== defaultBranch) {
    return { trusted: false, reason: "untrusted_pull_request", detail: `pull request targets ${pr.base?.ref || "unknown"}, not default branch ${defaultBranch}` };
  }
  try {
    const [execRes, defaultRes] = await Promise.all([
      githubClient.rest.repos.getContent({ owner, repo, path: workflowPath, ref: sha }),
      githubClient.rest.repos.getContent({ owner, repo, path: workflowPath, ref: `refs/heads/${defaultBranch}` }),
    ]);
    const execData = execRes?.data;
    const defaultData = defaultRes?.data;
    if (!isValidFileBlob(execData)) {
      return { trusted: false, reason: "lockfile_verification_failed", detail: `executing lockfile ${workflowPath}@${sha} is not a valid file` };
    }
    if (!isValidFileBlob(defaultData)) {
      return { trusted: false, reason: "lockfile_verification_failed", detail: `default-branch lockfile ${workflowPath}@refs/heads/${defaultBranch} is not a valid file` };
    }
    if (execData.sha.toLowerCase() !== defaultData.sha.toLowerCase()) {
      return {
        trusted: false,
        reason: "lockfile_mismatch",
        detail: `executing lockfile ${workflowPath}@${sha.slice(0, 7)} (${execData.sha.slice(0, 7)}) does not match ${defaultBranch} (${defaultData.sha.slice(0, 7)})`,
      };
    }
    return { trusted: true, defaultBranch, workflowPath, blobSha: execData.sha.toLowerCase() };
  } catch (error) {
    return { trusted: false, reason: "lockfile_verification_failed", detail: `could not verify ${workflowPath} against ${defaultBranch}: ${getErrorMessage(error)}` };
  }
}

/** @param {string | null | undefined} conclusion */
function isSavedConclusion(conclusion) {
  return conclusion === "success" || conclusion === "skipped" || conclusion === "neutral";
}

/**
 * Pass null only for a known new history, not a failed state read. Pages are newest first;
 * active runs may supply first-attempt evidence but cannot prove a missing page was read.
 * The collector must verify the page boundaries (including tied timestamps and shifting pages).
 * For a new history it must also cover the start of opt-in; if that is unknown, use the
 * workflow start or leave pagesVerified false. An absent history branch alone is not proof.
 * Reaching a low run number establishes depth, not that the intervening pages were complete.
 * Either flag withholds a test. An incomplete listing also invalidates the turn and in-flight
 * count. Without a verified floor in existing history, a failure cannot be classified as
 * unsaved: only listingIncomplete is set. Otherwise a visible unsaved result takes precedence.
 * @param {{ state: Pick<import("./routing_history.cjs").HistoryState, "last_run" | "reconciled_through" | "reset_after_run" | "unresolved_runs"> | null, runNumber: number, defaultBranch: string, runs: WorkflowRun[], pagesVerified: boolean, reachesStart: boolean, activeRuns?: WorkflowRun[] }} input
 */
function checkRoutingSaveCoverage({ state, runNumber, defaultBranch, runs, pagesVerified, reachesStart, activeRuns = [] }) {
  const holes = state?.unresolved_runs;
  if (
    state !== null &&
    (state.reconciled_through == null || !Number.isSafeInteger(state.reconciled_through) || state.reconciled_through < 0 || (holes !== undefined && (!Array.isArray(holes) || !holes.every(n => Number.isSafeInteger(n) && n > 0))))
  ) {
    return { hasUnsaved: false, listingIncomplete: true };
  }
  const reset = state?.reset_after_run ?? 0;
  const floor = Math.max(state?.reconciled_through ?? 0, reset);
  const lastRun = state?.last_run ?? 0;
  if (floor === 0 && lastRun > 0) return { hasUnsaved: false, listingIncomplete: true };
  const pending = new Set((holes ?? []).filter(n => n > reset && n !== runNumber));
  const listed = new Set(runs.map(run => run.run_number));
  const reachesFloor = reachesStart || (floor === 0 && !state?.last_run) || runs.some(run => run.run_number <= floor);
  const listingIncomplete = pagesVerified !== true || !reachesFloor || [...pending].some(n => !listed.has(n));
  const unknown = new Set();
  const saved = new Set();
  for (const run of [...runs, ...activeRuns]) {
    const n = run.run_number;
    if (n === runNumber || (n <= floor && !pending.has(n)) || !isEligibleRun(run, defaultBranch)) continue;
    const rerun = (run.run_attempt ?? 1) > 1;
    if (!rerun && run.status !== "completed") continue;
    const conclusion = rerun ? run.first_attempt_conclusion : run.conclusion;
    if (conclusion == null) unknown.add(n);
    else if (isSavedConclusion(conclusion)) saved.add(n);
    else return { hasUnsaved: true, listingIncomplete };
  }
  const hasUnsaved = [...unknown].some(n => !saved.has(n));
  // Preserve visible unsaved evidence, but only the writer can close a persisted coverage gap.
  return { hasUnsaved, listingIncomplete: listingIncomplete || (!hasUnsaved && floor < lastRun) };
}

const LIST_PER_PAGE = 100;

/** @param {string} iso */
const epochSeconds = iso => Math.floor(Date.parse(iso) / 1000);

/**
 * A run's creation time in whole seconds, or `null` when missing or unparseable.
 * @param {{ created_at?: unknown } | null | undefined} run
 * @returns {number | null}
 */
function runCreatedSecond(run) {
  if (typeof run?.created_at !== "string") return null;
  const s = epochSeconds(run.created_at);
  return Number.isFinite(s) ? s : null;
}

/**
 * Oldest whole-second creation timestamp across `runs`, `Infinity` for an empty list, or `NaN`
 * when any run lacks a valid `created_at`.
 * @param {any[]} runs
 */
function oldestCreatedSecond(runs) {
  let oldest = Infinity;
  for (const r of runs) {
    const s = runCreatedSecond(r);
    if (s === null) return NaN;
    if (s < oldest) oldest = s;
  }
  return oldest;
}

/**
 * Lowest `run_number` created strictly after the listing's oldest second. Runs sharing the oldest
 * second can spill onto the next page, so only runs strictly above it are settled by the page.
 * @param {any[]} runs
 */
function settledMinRunNumber(runs) {
  const oldest = oldestCreatedSecond(runs);
  if (!Number.isFinite(oldest)) return Infinity;
  let settled = Infinity;
  for (const r of runs) {
    const s = runCreatedSecond(r);
    if (s !== null && s > oldest && Number.isInteger(r.run_number) && r.run_number < settled) settled = r.run_number;
  }
  return settled;
}

/**
 * Fetch 1 or 2 newest unfiltered pages of workflow runs (`per_page = 100`) and verify page
 * completeness and the page 1 -> page 2 boundary against shifting or displaced rows.
 *
 * When `budget` is provided, each `listWorkflowRuns` call decrements `budget.remaining` before
 * issuing the request; if the budget is exhausted before a needed page, no call is made and
 * `pagesVerified` is false.
 *
 * @param {{
 *   githubClient: any,
 *   owner: string,
 *   repo: string,
 *   workflowFile: string,
 *   needsPage2: (page1Runs: any[]) => boolean,
 *   budget?: { remaining: number },
 * }} options
 * @returns {Promise<{
 *   runs: any[],
 *   pages: Array<{ page: number, runs: any[], total: number, reachesStart: boolean, valid: boolean }>,
 *   pagesVerified: boolean,
 *   reachesStart: boolean,
 *   fetchFailed: boolean,
 *   page2Error?: unknown,
 * }>}
 */
async function fetchRecentWorkflowRuns({ githubClient, owner, repo, workflowFile, needsPage2, budget }) {
  /**
   * @param {number} page
   * @returns {Promise<{ page: number, runs: any[], total: number, reachesStart: boolean, valid: boolean } | null>}
   */
  const fetchPage = async page => {
    if (budget) {
      if (budget.remaining <= 0) return null;
      budget.remaining -= 1;
    }
    const res = await githubClient.rest.actions.listWorkflowRuns({ owner, repo, workflow_id: workflowFile, per_page: LIST_PER_PAGE, page });
    const runs = res?.data?.workflow_runs;
    const total = res?.data?.total_count;
    if (!Array.isArray(runs)) return null;
    const validTotal = Number.isSafeInteger(total) && total >= 0;
    const remaining = validTotal ? Math.max(0, total - (page - 1) * LIST_PER_PAGE) : -1;
    const valid = validTotal && runs.length === Math.min(LIST_PER_PAGE, remaining);
    return { page, runs, total: validTotal ? total : -1, reachesStart: valid && runs.length === remaining, valid };
  };

  const page1 = await fetchPage(1);
  if (!page1) {
    return { runs: [], pages: [], pagesVerified: false, reachesStart: false, fetchFailed: false };
  }

  /** @type {Array<{ page: number, runs: any[], total: number, reachesStart: boolean, valid: boolean }>} */
  const pages = [page1];
  let allRuns = [...page1.runs];
  let reachesStart = page1.reachesStart;
  let pagesVerified = page1.valid;
  let fetchFailed = false;
  /** @type {unknown} */
  let page2Error;

  if (!reachesStart && needsPage2(page1.runs)) {
    /** @type {Awaited<ReturnType<typeof fetchPage>>} */
    let page2 = null;
    try {
      page2 = await fetchPage(2);
    } catch (error) {
      // Preserve page 1 runs so visible failures still take priority over listing_failed.
      fetchFailed = true;
      pagesVerified = false;
      page2Error = error;
    }
    if (!page2) {
      pagesVerified = false;
    } else {
      const page1Nums = new Set(page1.runs.map(r => r.run_number));
      const delta = page2.total - page1.total;
      const combinedUnique = new Set([...page1Nums, ...page2.runs.map(r => r.run_number)]);
      const boundaryOk = page1.valid && page2.valid && delta >= 0 && delta < LIST_PER_PAGE && combinedUnique.size === page1.runs.length + page2.runs.length - delta && (delta === 0 || page2.runs.some(r => page1Nums.has(r.run_number)));
      if (!boundaryOk) pagesVerified = false;
      pages.push(page2);
      allRuns = [...allRuns, ...page2.runs];
      reachesStart = page2.reachesStart;
    }
  }

  return { runs: allRuns, pages, pagesVerified, reachesStart, fetchFailed, ...(page2Error !== undefined ? { page2Error } : {}) };
}

module.exports = {
  LIST_PER_PAGE,
  checkRoutingSaveCoverage,
  epochSeconds,
  fetchRecentWorkflowRuns,
  isBotAccount,
  isDefaultBranchWorkflowRef,
  isEligiblePullRequestRun,
  isEligibleRun,
  isSavedConclusion,
  oldestCreatedSecond,
  runCreatedSecond,
  settledMinRunNumber,
  verifyPullRequestTrust,
  workflowPathFromRef,
  workflowRefTarget,
};
