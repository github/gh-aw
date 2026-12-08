// @ts-check
/// <reference types="@actions/github-script" />

const { validateTargetRepo, parseAllowedRepos, getDefaultTargetRepo } = require("./repo_helpers.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { execGitSync } = require("./git_helpers.cjs");

/**
 * Get the base branch name, resolving dynamically based on event context.
 *
 * Resolution order:
 * 1. Custom base branch from env var (explicitly configured in workflow)
 * 2. github.base_ref env var (set for pull_request/pull_request_target events)
 * 3. Pull request payload base ref (pull_request_review, pull_request_review_comment events)
 * 4. API lookup for issue_comment events on PRs (the PR's base ref is not in the payload)
 * 5. Repository default branch from local git remote HEAD (opt-in for side-repo operations)
 * 6. context.payload.repository.default_branch (included in most event payloads, no API call)
 * 6b. API lookup via repos.get() when payload doesn't have it (e.g. cross-repo scenarios)
 * 7. Fallback to DEFAULT_BRANCH env var or "main"
 *
 * @param {{owner: string, repo: string}|null} [targetRepo] - Optional target repository.
 *   If provided, the issue_comment PR lookup (step 4) and repository default-branch
 *   lookup (step 6b) use this instead of context.repo, which is needed for
 *   cross-repo scenarios where the target repo differs from the workflow repository.
 * @param {{preferLocalDefaultBranchMetadata?: boolean, preferCheckedOutBranch?: boolean, cwd?: string}|null} [options] - Optional resolution hints.
 *   When preferLocalDefaultBranchMetadata is true and cwd is set, git is queried for
 *   refs/remotes/origin/HEAD in that repository to derive the repository default branch
 *   before falling back to payload/API-based default branch resolution.
 *   preferCheckedOutBranch is a deprecated alias kept for backward compatibility.
 * @returns {Promise<string>} The base branch name
 */
async function getBaseBranch(targetRepo = null, options = null) {
  return (await resolveBaseBranch(targetRepo, options)).branch;
}

/**
 * @param {{owner: string, repo: string}|null} [targetRepo]
 * @param {{preferLocalDefaultBranchMetadata?: boolean, preferCheckedOutBranch?: boolean, cwd?: string}|null} [options]
 * @returns {Promise<{branch: string, resolved: boolean}>}
 */
async function resolveBaseBranch(targetRepo = null, options = null) {
  const fallback = () => ({ branch: process.env.DEFAULT_BRANCH || "main", resolved: false });
  // 1. Custom base branch from workflow configuration
  if (process.env.GH_AW_CUSTOM_BASE_BRANCH) {
    return { branch: process.env.GH_AW_CUSTOM_BASE_BRANCH, resolved: true };
  }

  // A triggering PR's base is not authoritative for a cross-repo target.
  const triggerRepo = process.env.GITHUB_REPOSITORY || (typeof context !== "undefined" ? context.payload?.repository?.full_name : undefined);
  const sameRepo = !targetRepo || `${targetRepo.owner}/${targetRepo.repo}`.toLowerCase() === triggerRepo?.toLowerCase();
  // 2. github.base_ref - set by GitHub Actions for pull_request/pull_request_target events
  if (process.env.GITHUB_BASE_REF) {
    return { branch: process.env.GITHUB_BASE_REF, resolved: sameRepo };
  }

  // 3. From pull request payload (pull_request_review, pull_request_review_comment events)
  if (typeof context !== "undefined" && context.payload?.pull_request?.base?.ref) {
    return { branch: context.payload.pull_request.base.ref, resolved: sameRepo };
  }

  // 4. For issue_comment events on PRs - must call API since base ref not in payload
  // Use targetRepo if provided (cross-repo scenarios), otherwise fall back to context.repo
  const issue = typeof context !== "undefined" && context.eventName === "issue_comment" ? context.payload?.issue : undefined;
  if (issue?.pull_request) {
    try {
      if (typeof github !== "undefined") {
        const repoOwner = targetRepo?.owner ?? context.repo.owner;
        const repoName = targetRepo?.repo ?? context.repo.repo;

        // Validate target repo against allowlist before any API calls
        const targetRepoSlug = `${repoOwner}/${repoName}`;
        const allowedRepos = parseAllowedRepos(process.env.GH_AW_ALLOWED_REPOS);
        if (allowedRepos.size > 0) {
          const defaultRepo = getDefaultTargetRepo();
          const validation = validateTargetRepo(targetRepoSlug, defaultRepo, allowedRepos);
          if (!validation.valid) {
            if (typeof core !== "undefined") {
              core.warning(`ERR_VALIDATION: ${validation.error}`);
            }
            return fallback();
          }
        }

        const { data: pr } = await github.rest.pulls.get({
          owner: repoOwner,
          repo: repoName,
          pull_number: issue.number,
        });
        return { branch: pr.base.ref, resolved: sameRepo && Boolean(pr.base.ref) };
      }
    } catch (/** @type {any} */ error) {
      // Fall through to default if API call fails
      if (typeof core !== "undefined") {
        core.warning(`Failed to fetch PR base branch: ${getErrorMessage(error)}`);
      }
    }
  }

  // 5. Resolve repository default branch from local git metadata when explicitly
  // requested by the caller (side-repo workflows). This avoids using the current
  // checked-out branch (which may be a newly-created feature branch).
  const preferLocalDefaultBranchMetadata = options?.preferLocalDefaultBranchMetadata ?? options?.preferCheckedOutBranch;
  const gitCwd = options?.cwd;
  if (preferLocalDefaultBranchMetadata && gitCwd) {
    try {
      const symbolicRef = execGitSync(["symbolic-ref", "refs/remotes/origin/HEAD"], {
        cwd: gitCwd,
        stdio: ["pipe", "pipe", "pipe"],
        // Missing origin/HEAD is expected in some side-repo checkouts; avoid noisy annotations.
        suppressLogs: true,
      }).trim();
      if (symbolicRef.startsWith("refs/remotes/origin/")) {
        return { branch: symbolicRef.slice("refs/remotes/origin/".length), resolved: !issue?.pull_request };
      }
    } catch (/** @type {any} */ error) {
      if (typeof core !== "undefined" && typeof core.debug === "function") {
        core.debug(`Failed to resolve repository default branch from refs/remotes/origin/HEAD, falling back to payload/API lookup: ${getErrorMessage(error)}`);
      }
      // Ignore and continue with default branch resolution
    }
  }

  // 6. Repository default branch - from payload first, then API lookup
  // Many events include context.payload.repository.default_branch, so we check that
  // first to avoid an unnecessary API call and reduce rate-limit risk.
  // Only fall back to repos.get() when the payload doesn't have the value
  // (e.g. cross-repo scenarios where targetRepo differs from the workflow repo).
  {
    const repoOwner = targetRepo?.owner ?? (typeof context !== "undefined" ? context.repo?.owner : null);
    const repoName = targetRepo?.repo ?? (typeof context !== "undefined" ? context.repo?.repo : null);

    // If no targetRepo override, check the payload first (free - no API call)
    if (!targetRepo && typeof context !== "undefined" && context.payload?.repository?.default_branch) {
      return { branch: context.payload.repository.default_branch, resolved: !issue?.pull_request };
    }

    // Otherwise fall back to repos.get() API call
    if (repoOwner && repoName && typeof github !== "undefined") {
      try {
        // SECURITY: Validate target repo against allowlist before any API calls
        const targetRepoSlug = `${repoOwner}/${repoName}`;
        const allowedRepos = parseAllowedRepos(process.env.GH_AW_ALLOWED_REPOS);
        if (allowedRepos.size > 0) {
          const defaultRepo = getDefaultTargetRepo();
          const validation = validateTargetRepo(targetRepoSlug, defaultRepo, allowedRepos);
          if (!validation.valid) {
            if (typeof core !== "undefined") {
              core.warning(`ERR_VALIDATION: ${validation.error}`);
            }
            return fallback();
          }
        }

        const { data: repoData } = await github.rest.repos.get({
          owner: repoOwner,
          repo: repoName,
        });
        return { branch: repoData.default_branch, resolved: !issue?.pull_request && Boolean(repoData.default_branch) };
      } catch (/** @type {any} */ error) {
        // Fall through to default if API call fails
        if (typeof core !== "undefined") {
          core.warning(`Failed to fetch repository default branch: ${getErrorMessage(error)}`);
        }
      }
    }
  }

  // 7. Fallback to DEFAULT_BRANCH env var or "main"
  return fallback();
}

module.exports = {
  getBaseBranch,
  resolveBaseBranch,
};
