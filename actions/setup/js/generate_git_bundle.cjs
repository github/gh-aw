// @ts-check
/// <reference types="@actions/github-script" />

// SEC-005: This module generates git bundles via git CLI commands and does not make
// GitHub API calls using a user-supplied target repository. The "target repo" references
// in documentation describe cross-repo checkout scenarios only; no validateTargetRepo
// allowlist check is required in this handler.

const fs = require("fs");
const path = require("path");

const { getErrorMessage } = require("./error_helpers.cjs");
const { generateGitPatch, getGitPatchFailureMessage } = require("./generate_git_patch.cjs");
const { hasLocalOriginRemoteTrackingRef, execLocalGitSync: execGitSync } = require("./git_helpers.cjs");
const { isAncestorCommit, describeGitFailure, sanitizeBranchNameForPatch, getPatchPathForBranch, getPatchPathForBranchInRepo } = require("./git_patch_utils.cjs");
const { normalizeCommitSHA } = require("./commit_sha_helpers.cjs");
const { ERR_SYSTEM } = require("./error_codes.cjs");

/**
 * Debug logging helper - logs to stderr when DEBUG env var matches
 * @param {string} message - Debug message to log
 */
function debugLog(message) {
  const debug = process.env.DEBUG || "";
  if (debug === "*" || debug.includes("generate_git_bundle") || debug.includes("bundle")) {
    console.error(`[generate_git_bundle] ${message}`);
  }
}

/**
 * Sanitize a string for use as a bundle filename component.
 * Replaces path separators and special characters with dashes.
 * @param {string} value - The value to sanitize
 * @param {string} fallback - Fallback value when input is empty or nullish
 * @returns {string} The sanitized string safe for use in a filename
 */
function sanitizeForFilename(value, fallback) {
  if (!value) return fallback;
  return value
    .replace(/[/\\:*?"<>|]/g, "-")
    .replace(/-{2,}/g, "-")
    .replace(/^-|-$/g, "")
    .toLowerCase();
}

/**
 * Sanitize a branch name for use as a bundle filename
 * @param {string} branchName - The branch name to sanitize
 * @returns {string} The sanitized branch name safe for use in a filename
 */
function sanitizeBranchNameForBundle(branchName) {
  return sanitizeBranchNameForPatch(branchName);
}

/**
 * Get the bundle file path for a given branch name
 * @param {string} branchName - The branch name
 * @param {string} [artifactId] - Per-invocation transport identifier
 * @returns {string} The full bundle file path
 */
function getBundlePathForBranch(branchName, artifactId) {
  return getPatchPathForBranch(branchName, artifactId).replace(/\.patch$/, ".bundle");
}

/**
 * Sanitize a repo slug for use in a filename
 * @param {string} repoSlug - The repo slug (owner/repo)
 * @returns {string} The sanitized slug safe for use in a filename
 */
function sanitizeRepoSlugForBundle(repoSlug) {
  return sanitizeForFilename(repoSlug, "");
}

/**
 * Get the bundle file path for a given branch name and repo slug
 * Used for multi-repo scenarios to prevent bundle file collisions
 * @param {string} branchName - The branch name
 * @param {string} repoSlug - The repository slug (owner/repo)
 * @param {string} [artifactId] - Per-invocation transport identifier
 * @returns {string} The full bundle file path including repo disambiguation
 */
function getBundlePathForBranchInRepo(branchName, repoSlug, artifactId) {
  return getPatchPathForBranchInRepo(branchName, repoSlug, artifactId).replace(/\.patch$/, ".bundle");
}

/**
 * Generates a git bundle file for the current changes.
 * Unfiltered bundles preserve merge topology and per-commit metadata. Filtered
 * bundles use a single resolved-tree patch so merge resolution content survives.
 *
 * @param {string} branchName - The branch name to generate bundle for
 * @param {string} baseBranch - The base branch to diff against (e.g., "main", "master")
 * @param {Object} [options] - Optional parameters
 * @param {string} [options.token] - Deprecated compatibility no-op. Emits a warning when supplied;
 *   artifact generation is local-only and never configures authentication or fetches.
 * @param {string} [options.mode="full"] - Bundle generation mode:
 *   - "full": Include all commits since merge-base with default branch (for create_pull_request)
 *   - "incremental": Only include commits since origin/branchName (for push_to_pull_request_branch)
 *     In incremental mode, the baseline must exist locally and merge-base fallback is disabled.
 * @param {string} [options.cwd] - Working directory for git commands. Defaults to GITHUB_WORKSPACE or process.cwd().
 *   Use this for multi-repo scenarios where repos are checked out to subdirectories.
 * @param {string} [options.repoSlug] - Repository slug (owner/repo) to include in bundle filename for disambiguation.
 * @param {string} [options.artifactId] - Per-invocation transport identifier.
 *   Required for multi-repo scenarios to prevent bundle file collisions.
 * @param {string[]} [options.excludedFiles] - Glob patterns for files to exclude from the pushed commit set.
 *   When set, the bundle is synthesized from the same filtered patch used for validation so the pushed files
 *   match the validated patch file set.
 * @param {string} [options.incrementalBaseRef] - Explicit local ref to use as the pre-agent
 *   PR head in incremental mode (for example refs/remotes/origin/pr-head for fork PR checkouts).
 * @param {string} [options.incrementalBaseSha] - Explicit commit SHA to use as the pre-agent
 *   PR head in incremental mode. Takes precedence over incrementalBaseRef when present.
 * @returns {Promise<Object>} Object with bundle info or error
 */
async function generateGitBundle(branchName, baseBranch, options = {}) {
  if (options.token !== undefined) {
    core.warning(
      "generateGitBundle: options.token is deprecated and ignored. Artifact generation is local-only and never configures authentication or fetches; prepare refs and history with checkout.fetch and checkout.fetch-depth before agent execution."
    );
  }
  const mode = options.mode || "full";
  // Support custom cwd for multi-repo scenarios
  const cwd = options.cwd || process.env.GITHUB_WORKSPACE || process.cwd();

  const canonicalPath = options.repoSlug ? getBundlePathForBranchInRepo(branchName, options.repoSlug, options.artifactId) : getBundlePathForBranch(branchName, options.artifactId);
  const bundlePath = process.env.GH_AW_PR_TRANSPORT_EXCHANGE === "1" ? canonicalPath.replace(/^\/tmp\/gh-aw\//, "/tmp/gh-aw-safeoutputs-exchange/") : canonicalPath;

  // Filtered patches contain the resolved base-to-tip tree, including merge
  // resolutions, rather than a replay of the branch's non-merge commits.
  if (Array.isArray(options.excludedFiles) && options.excludedFiles.length > 0) {
    const patchResult = await generateGitPatch(branchName, baseBranch, { ...options, token: undefined });
    if (!patchResult.success) {
      return {
        success: false,
        error: `Failed to generate filtered patch for bundle synthesis: ${getGitPatchFailureMessage(patchResult, cwd)}`,
        bundlePath,
      };
    }
    // Reuse the index-only synthesized commit; checkout/am would execute
    // attribute conversion filters even with hooks disabled.
    const tempGitDir = fs.mkdtempSync(path.join(path.dirname(bundlePath), "filtered-bundle-"));
    try {
      if (!patchResult.filteredCommit) throw new Error("Filtered patch did not produce a synthesized commit");
      const objects = execGitSync(["rev-parse", "--git-path", "objects"], { cwd }).trim();
      const objectFormat = execGitSync(["rev-parse", "--show-object-format"], { cwd }).trim();
      const env = {
        ...process.env,
        GIT_DIR: tempGitDir,
        GIT_COMMON_DIR: tempGitDir,
        GIT_OBJECT_DIRECTORY: path.resolve(cwd, objects),
        GIT_WORK_TREE: undefined,
        GIT_INDEX_FILE: undefined,
      };
      execGitSync(["init", "--bare", "--template=", `--object-format=${objectFormat}`, tempGitDir], { cwd, env });
      // Reused objects may stop at shallow boundaries in the source checkout,
      // including a linked worktree whose metadata lives outside its .git file.
      const shallowPath = execGitSync(["rev-parse", "--git-path", "shallow"], { cwd }).trim();
      if (fs.existsSync(path.resolve(cwd, shallowPath))) {
        fs.copyFileSync(path.resolve(cwd, shallowPath), path.join(tempGitDir, "shallow"));
      }
      execGitSync(["update-ref", "HEAD", patchResult.filteredCommit], { cwd, env });
      execGitSync(["bundle", "create", bundlePath, `${patchResult.baseCommit}..HEAD`], { cwd, env });
      return { success: true, bundlePath, bundleSize: fs.statSync(bundlePath).size, baseCommit: patchResult.baseCommit };
    } catch (error) {
      return { success: false, error: `Failed to generate filtered bundle: ${describeGitFailure(getErrorMessage(error), cwd)}`, bundlePath };
    } finally {
      fs.rmSync(tempGitDir, { recursive: true, force: true });
    }
  }

  // Validate baseBranch early to avoid confusing git errors (e.g., origin/undefined)
  if (typeof baseBranch !== "string" || baseBranch.trim() === "") {
    const errorMessage = "baseBranch is required and must be a non-empty string";
    debugLog(`Invalid baseBranch: ${errorMessage}`);
    return {
      success: false,
      error: errorMessage,
      bundlePath,
    };
  }

  const defaultBranch = baseBranch;
  const githubSha = process.env.GITHUB_SHA;

  debugLog(`Starting bundle generation: mode=${mode}, branch=${branchName}, defaultBranch=${defaultBranch}`);
  debugLog(`Environment: cwd=${cwd}, GITHUB_SHA=${githubSha || "(not set)"}`);

  // Ensure /tmp/gh-aw directory exists
  const bundleDir = path.dirname(bundlePath);
  if (!fs.existsSync(bundleDir)) {
    try {
      fs.mkdirSync(bundleDir, { recursive: true });
    } catch (err) {
      throw new Error(`${ERR_SYSTEM}: Failed to create bundle output directory. Ensure it is accessible.`);
    }
  }

  let bundleGenerated = false;
  /** @type {any} */
  let errorMessage = null;
  /** @type {any} */
  let baseCommitSha = null;

  try {
    // Strategy 1: If we have a branch name, check if that branch exists and create bundle
    if (branchName) {
      debugLog(`Strategy 1: Checking if branch '${branchName}' exists locally`);
      try {
        const branchRef = `refs/heads/${branchName}`;
        execGitSync(["show-ref", "--verify", "--quiet", branchRef], { cwd });
        debugLog(`Strategy 1: Branch '${branchName}' exists locally`);

        // Determine base ref for bundle generation
        let baseRef;

        if (mode === "incremental") {
          // INCREMENTAL MODE (for push_to_pull_request_branch):
          // Only include commits that are new since the pre-agent PR head. Prefer an
          // explicit baseline captured by checkout_pr_branch.cjs (refs/pull/N/head
          // fetched to origin/pr-head), because fork PR heads are not branches in the
          // base repository's origin namespace and origin/<branchName> may refer to a
          // same-named base-repo branch.
          const explicitIncrementalBaseSha = normalizeCommitSHA(options.incrementalBaseSha);
          const explicitIncrementalBaseRef = typeof options.incrementalBaseRef === "string" ? options.incrementalBaseRef.trim() : "";
          if (explicitIncrementalBaseSha || explicitIncrementalBaseRef) {
            const candidateBaseRef = explicitIncrementalBaseSha || explicitIncrementalBaseRef;
            debugLog(`Strategy 1 (incremental): Using explicit PR-head baseline ${candidateBaseRef}`);
            try {
              baseRef = execGitSync(["rev-parse", "--verify", `${candidateBaseRef}^{commit}`], { cwd }).trim();
            } catch (baselineError) {
              errorMessage =
                "Cannot generate incremental bundle: the explicit PR-head baseline is not present locally. " + `Ensure the PR checkout step completed and fetched refs/pull/<number>/head before calling push_to_pull_request_branch.`;
              debugLog(`Strategy 1 (incremental): explicit PR-head baseline failed: ${describeGitFailure(getErrorMessage(baselineError), cwd)}`);
              return {
                success: false,
                error: errorMessage,
                bundlePath,
              };
            }
          } else {
            // Same-repository fallback: use only the pre-fetched local tracking ref.
            debugLog(`Strategy 1 (incremental): Resolving origin/${branchName}`);
            if (hasLocalOriginRemoteTrackingRef(branchName, { cwd, suppressLogs: true })) {
              baseRef = `refs/remotes/origin/${branchName}`;
              debugLog(`Strategy 1 (incremental): Using existing remote tracking ref, baseRef=${baseRef}`);
            } else {
              debugLog(`Strategy 1 (incremental): origin/${branchName} not present locally, failing without fetching`);
              errorMessage =
                "Cannot generate incremental bundle: no pre-agent PR-head baseline was available for the branch. " +
                "The remote tracking ref is not present locally. Artifact generation never fetches from the agent-writable checkout. " +
                `Prepare the required refs and history with checkout.fetch and checkout.fetch-depth before agent execution. ` +
                `For fork PRs, ensure the workflow PR checkout step ran first so refs/pull/<number>/head is recorded as the bundle baseline; checkout.fetch cannot fetch fork branches from the base repository.`;
              return {
                success: false,
                error: errorMessage,
                bundlePath,
              };
            }
          }
        } else {
          // FULL MODE (for create_pull_request):
          // Include all commits since merge-base with default branch.
          debugLog(`Strategy 1 (full): Checking if origin/${branchName} exists`);
          try {
            execGitSync(["show-ref", "--verify", "--quiet", `refs/remotes/origin/${branchName}`], { cwd });
            baseRef = `origin/${branchName}`;
            debugLog(`Strategy 1 (full): Using existing origin/${branchName} as baseRef`);
          } catch {
            debugLog(`Strategy 1 (full): origin/${branchName} not found, trying merge-base with ${defaultBranch}`);
            const hasLocalDefaultBranch = hasLocalOriginRemoteTrackingRef(defaultBranch, { cwd, suppressLogs: true });
            let defaultBranchRef = hasLocalDefaultBranch ? `origin/${defaultBranch}` : null;
            if (!defaultBranchRef) {
              try {
                execGitSync(["show-ref", "--verify", "--quiet", `refs/heads/${defaultBranch}`], { cwd });
                defaultBranchRef = `refs/heads/${defaultBranch}`;
              } catch {
                // Neither a remote-tracking nor a local default branch is available.
              }
            }
            if (hasLocalDefaultBranch) {
              debugLog(`Strategy 1 (full): origin/${defaultBranch} exists locally`);
            } else {
              debugLog(`Strategy 1 (full): origin/${defaultBranch} not present locally. Artifact generation never fetches. Add ${JSON.stringify(defaultBranch)} to checkout.fetch to enable this strategy. Falling through to Strategy 2.`);
            }

            // When the workflow runs from a ref that is not contained in the default
            // branch (e.g. a workflow_dispatch on a feature branch), the merge-base with
            // the default branch is far behind the checked-out commit: the bundle would
            // then carry the dispatched branch's own commits instead of only the agent's,
            // and on a partial clone it needs base-side objects that were never fetched.
            // GITHUB_SHA is the commit the agent started from and is fully local.
            const dispatchedSha = normalizeCommitSHA(githubSha);
            const branchTipSha = execGitSync(["rev-parse", branchRef], { cwd }).trim();
            if (defaultBranchRef && dispatchedSha && dispatchedSha !== branchTipSha && isAncestorCommit(dispatchedSha, branchRef, cwd) && !isAncestorCommit(dispatchedSha, defaultBranchRef, cwd)) {
              baseRef = dispatchedSha;
              debugLog(`Strategy 1 (full): GITHUB_SHA ${dispatchedSha} is not contained in origin/${defaultBranch} (non-default-branch run); using it as the bundle base instead of the merge-base`);
            } else if (defaultBranchRef) {
              baseRef = execGitSync(["merge-base", "--", defaultBranchRef, branchRef], { cwd }).trim();
              debugLog(`Strategy 1 (full): Computed merge-base: ${baseRef}`);
            } else {
              debugLog(`Strategy 1 (full): No remote refs available, falling through to Strategy 2`);
              errorMessage = "No local base ref is available for bundle generation. Artifact generation never fetches. Prepare the base branch with checkout.fetch and sufficient checkout.fetch-depth before agent execution.";
              throw new Error(`${ERR_SYSTEM}: No remote refs available for merge-base calculation`);
            }
          }
        }

        // Resolve baseRef to a SHA
        baseCommitSha = execGitSync(["rev-parse", baseRef], { cwd }).trim();
        debugLog(`Strategy 1: Resolved baseRef ${baseRef} to SHA ${baseCommitSha}`);

        // Count commits to be included
        const commitCount = parseInt(execGitSync(["rev-list", "--count", `${baseRef}..${branchRef}`], { cwd }).trim(), 10);
        debugLog(`Strategy 1: Found ${commitCount} commits between ${baseRef} and ${branchName}`);

        if (commitCount > 0) {
          // Generate bundle from the determined base to the branch
          // git bundle create <file> <range> creates a bundle with the commit range.
          // In incremental mode, also exclude origin/<defaultBranch> when present so
          // a "merge base branch into PR branch" workflow does not re-embed upstream
          // commits that the remote already has.
          const bundleCreateArgs = ["bundle", "create", bundlePath, `${baseRef}..${branchRef}`];
          if (mode === "incremental") {
            const hasLocalDefaultBranch = hasLocalOriginRemoteTrackingRef(defaultBranch, {
              cwd,
              suppressLogs: true,
            });
            if (hasLocalDefaultBranch) {
              bundleCreateArgs.push(`^origin/${defaultBranch}`);
              debugLog(`Strategy 1 (incremental): excluding origin/${defaultBranch} from bundle prerequisites`);
            } else {
              const warningMessage = `Strategy 1 (incremental): origin/${defaultBranch} not present locally; bundle will include base-branch history without fetching. Add ${JSON.stringify(defaultBranch)} to checkout.fetch to enable this optimisation.`;
              debugLog(warningMessage);
              core.warning(warningMessage);
            }
          }
          execGitSync(bundleCreateArgs, { cwd });

          if (fs.existsSync(bundlePath)) {
            const stat = fs.statSync(bundlePath);
            if (stat.size > 0) {
              bundleGenerated = true;
              debugLog(`Strategy 1: SUCCESS - Generated bundle of ${stat.size} bytes`);
            }
          }
        } else if (mode === "incremental") {
          // In incremental mode, zero commits means nothing new to push
          return {
            success: false,
            error: "No new commits to push - your changes may already be on the remote branch",
            bundlePath,
            bundleSize: 0,
          };
        }
      } catch (branchError) {
        // Strategy 1 failed. Determine branch existence from local refs only so a
        // network/auth failure (e.g. a lazy blob fetch on a partial clone) is never
        // reported as a missing local branch.
        let branchExistsLocally = false;
        try {
          execGitSync(["rev-parse", "--verify", "--quiet", `refs/heads/${branchName}`], { cwd, suppressLogs: true });
          branchExistsLocally = true;
        } catch {
          // Branch really is absent from the local refs — probe failure is ignored.
        }
        const branchErrorMessage = describeGitFailure(getErrorMessage(branchError), cwd);
        if (baseCommitSha) {
          return { success: false, error: `Failed to generate bundle: ${branchErrorMessage}`, bundlePath };
        }
        if (branchExistsLocally) {
          debugLog(`Strategy 1: Failed to generate bundle for branch '${branchName}' (branch exists locally) - ${branchErrorMessage}`);
        } else {
          debugLog(`Strategy 1: Branch '${branchName}' does not exist locally - ${branchErrorMessage}`);
        }
        if (mode === "incremental") {
          if (branchExistsLocally) {
            return {
              success: false,
              error: `Cannot generate incremental bundle: ${branchErrorMessage}`,
              bundlePath,
            };
          }
          return {
            success: false,
            error: "Branch does not exist locally. Cannot generate incremental bundle. Ensure the pull request branch was checked out and GITHUB_WORKSPACE points to the correct repository.",
            bundlePath,
          };
        }
      }
    }

    // Strategy 2: Check if commits were made to current HEAD since checkout
    if (!bundleGenerated) {
      debugLog(`Strategy 2: Checking commits since GITHUB_SHA`);
      const currentHead = execGitSync(["rev-parse", "HEAD"], { cwd }).trim();
      debugLog(`Strategy 2: currentHead=${currentHead}, GITHUB_SHA=${githubSha || "(not set)"}`);

      if (!githubSha) {
        debugLog(`Strategy 2: GITHUB_SHA not set, cannot use this strategy`);
        errorMessage ||= "GITHUB_SHA environment variable is not set";
      } else if (currentHead === githubSha) {
        debugLog(`Strategy 2: HEAD equals GITHUB_SHA - no new commits`);
      } else {
        let shaExistsInRepo = false;
        try {
          execGitSync(["cat-file", "-e", githubSha], { cwd });
          shaExistsInRepo = true;
          debugLog(`Strategy 2: GITHUB_SHA exists in this repo`);
        } catch {
          debugLog(`Strategy 2: GITHUB_SHA not found in repo (cross-repo checkout?)`);
        }

        if (shaExistsInRepo) {
          try {
            execGitSync(["merge-base", "--is-ancestor", githubSha, "HEAD"], { cwd });
            debugLog(`Strategy 2: GITHUB_SHA is an ancestor of HEAD`);

            baseCommitSha = githubSha;

            const commitCount = parseInt(execGitSync(["rev-list", "--count", `${githubSha}..HEAD`], { cwd }).trim(), 10);
            debugLog(`Strategy 2: Found ${commitCount} commits between GITHUB_SHA and HEAD`);

            if (commitCount > 0) {
              // If branchName is provided and doesn't exist locally (Strategy 1 already failed),
              // create a local branch pointing to HEAD so the bundle contains
              // refs/heads/<branchName> — required by create_pull_request.cjs when applying the bundle.
              let rangeEnd = "HEAD";
              if (branchName) {
                // Check whether the current branch already IS branchName.
                // `git branch -f` refuses to update the currently checked-out branch
                // ("cannot force update the branch used by worktree"), which would cause
                // rangeEnd to fall back to "HEAD" and produce a bundle with only a HEAD
                // ref instead of refs/heads/<branchName>.  This is the common case when
                // a worker agent checks out the new branch, commits on it, and then calls
                // create_pull_request — HEAD is already pointing to branchName.
                let currentBranch = "";
                try {
                  currentBranch = execGitSync(["rev-parse", "--abbrev-ref", "HEAD"], { cwd }).trim();
                } catch {
                  // Unable to determine current branch; fall through to git branch -f attempt.
                }

                if (currentBranch === branchName) {
                  rangeEnd = branchName;
                  debugLog(`Strategy 2: HEAD is already on '${branchName}', using as range end directly`);
                } else {
                  try {
                    // Use -f (force) to overwrite any stale local branch from previous runs,
                    // since Strategy 1 verified the named branch does not exist as a proper local ref.
                    // Use -- so a branch name beginning with "-" is not parsed as another option.
                    execGitSync(["branch", "-f", "--", branchName, "HEAD"], { cwd });
                    rangeEnd = branchName;
                    debugLog(`Strategy 2: Created local branch '${branchName}' pointing to HEAD for bundle ref`);
                  } catch (branchErr) {
                    debugLog(`Strategy 2: Could not create branch '${branchName}': ${describeGitFailure(getErrorMessage(branchErr), cwd)}, using HEAD`);
                  }
                }
              }
              execGitSync(["bundle", "create", bundlePath, `${githubSha}..${rangeEnd}`], { cwd });

              if (fs.existsSync(bundlePath)) {
                const stat = fs.statSync(bundlePath);
                if (stat.size > 0) {
                  bundleGenerated = true;
                  debugLog(`Strategy 2: SUCCESS - Generated bundle of ${stat.size} bytes`);
                }
              }
            }
          } catch (ancestorErr) {
            if (baseCommitSha) {
              return { success: false, error: `Failed to generate bundle: ${describeGitFailure(getErrorMessage(ancestorErr), cwd)}`, bundlePath };
            }
            debugLog(`Strategy 2: GITHUB_SHA is not an ancestor of HEAD - ${describeGitFailure(getErrorMessage(ancestorErr), cwd)}`);
          }
        }
      }
    }

    // Strategy 3: Cross-repo fallback - find commits not reachable from any remote ref
    if (!bundleGenerated && branchName) {
      debugLog(`Strategy 3: Cross-repo fallback - finding commits not reachable from remote refs`);
      try {
        const remoteRefsOutput = execGitSync(["for-each-ref", "--format=%(refname)", "refs/remotes/"], { cwd }).trim();

        if (remoteRefsOutput) {
          const remoteRefs = remoteRefsOutput.split("\n").filter(r => r);
          debugLog(`Strategy 3: Found ${remoteRefs.length} remote refs`);

          if (remoteRefs.length > 0) {
            const remoteExcludeArgs = remoteRefs.flatMap(ref => ["--not", ref]);
            const revListArgs = ["rev-list", "--count", branchName, ...remoteExcludeArgs];

            const commitCount = parseInt(execGitSync(revListArgs, { cwd }).trim(), 10);
            debugLog(`Strategy 3: Found ${commitCount} commits not reachable from any remote ref`);

            if (commitCount > 0) {
              let baseCommit;
              for (const ref of remoteRefs) {
                try {
                  baseCommit = execGitSync(["merge-base", ref, branchName], { cwd }).trim();
                  if (baseCommit) {
                    debugLog(`Strategy 3: Found merge-base ${baseCommit} with ref ${ref}`);
                    break;
                  }
                } catch {
                  // Merge-base failed for this ref — ignored, try next ref.
                }
              }

              if (baseCommit) {
                baseCommitSha = baseCommit;
                execGitSync(["bundle", "create", bundlePath, `${baseCommit}..${branchName}`], { cwd });

                if (fs.existsSync(bundlePath)) {
                  const stat = fs.statSync(bundlePath);
                  if (stat.size > 0) {
                    bundleGenerated = true;
                    debugLog(`Strategy 3: SUCCESS - Generated bundle of ${stat.size} bytes`);
                  }
                }
              } else {
                debugLog(`Strategy 3: Could not find merge-base with any remote ref`);
              }
            }
          }
        } else {
          debugLog(`Strategy 3: No remote refs found`);
        }
      } catch (strategy3Err) {
        if (baseCommitSha) {
          return { success: false, error: `Failed to generate bundle: ${describeGitFailure(getErrorMessage(strategy3Err), cwd)}`, bundlePath };
        }
        debugLog(`Strategy 3: Failed - ${describeGitFailure(getErrorMessage(strategy3Err), cwd)}`);
      }
    }
  } catch (error) {
    errorMessage = `Failed to generate bundle: ${describeGitFailure(getErrorMessage(error), cwd)}`;
  }

  // Check if bundle was generated and has content
  if (bundleGenerated && fs.existsSync(bundlePath)) {
    let stat;
    try {
      stat = fs.statSync(bundlePath);
    } catch (err) {
      return {
        success: false,
        error: `Failed to inspect generated bundle. Ensure the output directory is accessible.`,
        bundlePath,
      };
    }
    const bundleSize = stat.size;

    if (bundleSize === 0) {
      debugLog(`Final: Bundle file exists but is empty`);
      return {
        success: false,
        error: "No changes to commit - bundle is empty",
        bundlePath,
        bundleSize: 0,
      };
    }

    debugLog(`Final: SUCCESS - bundleSize=${bundleSize} bytes, baseCommit=${baseCommitSha || "(unknown)"}`);
    return {
      success: true,
      bundlePath,
      bundleSize,
      baseCommit: baseCommitSha,
    };
  }

  // No bundle generated
  debugLog(`Final: FAILED - ${errorMessage || "No changes to commit - no commits found"}`);
  return {
    success: false,
    error: errorMessage || "No changes to commit - no commits found",
    bundlePath,
  };
}

module.exports = {
  generateGitBundle,
  getBundlePathForBranch,
  getBundlePathForBranchInRepo,
  sanitizeBranchNameForBundle,
  sanitizeRepoSlugForBundle,
};
