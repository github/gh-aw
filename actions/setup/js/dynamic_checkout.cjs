// @ts-check
/// <reference types="@actions/github-script" />

const { validateTargetRepo, parseAllowedRepos, getDefaultTargetRepo } = require("./repo_helpers.cjs");
const { ERR_VALIDATION, ERR_NOT_FOUND } = require("./error_codes.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { checkoutHasPersistedExtraheader, gitExecSilent } = require("./git_auth_helpers.cjs");
const { maskSecret } = require("./actions_secret_masking.cjs");

/**
 * Build per-command authentication that replaces any persisted header for the
 * target URL without changing the checkout's credentials.
 *
 * @param {string} remoteUrl
 * @param {string} token
 * @returns {NodeJS.ProcessEnv}
 */
function getIndependentGitAuthEnv(remoteUrl, token) {
  if (!token) throw new Error(`${ERR_VALIDATION}: Independent checkout authentication requires a token`);
  const countValue = process.env.GIT_CONFIG_COUNT || "0";
  const count = Number(countValue);
  if (!/^\d+$/.test(countValue) || !Number.isSafeInteger(count) || !Number.isSafeInteger(count + 3)) {
    throw new Error(`${ERR_VALIDATION}: Invalid GIT_CONFIG_COUNT`);
  }
  maskSecret(token);
  const tokenBase64 = Buffer.from(`x-access-token:${token}`).toString("base64");
  maskSecret(tokenBase64);
  // Reset the URL-specific list to suppress both root and destination credentials.
  return {
    ...process.env,
    GIT_CONFIG_COUNT: String(count + 3),
    [`GIT_CONFIG_KEY_${count}`]: `http.${remoteUrl}.extraheader`,
    [`GIT_CONFIG_VALUE_${count}`]: "",
    [`GIT_CONFIG_KEY_${count + 1}`]: `http.${remoteUrl}.extraheader`,
    [`GIT_CONFIG_VALUE_${count + 1}`]: `Authorization: basic ${tokenBase64}`,
    [`GIT_CONFIG_KEY_${count + 2}`]: `http.${remoteUrl}.followRedirects`,
    [`GIT_CONFIG_VALUE_${count + 2}`]: "false",
    GIT_TRACE: "0",
    GIT_TRACE_CURL: "0",
    GIT_CURL_VERBOSE: "0",
  };
}

/**
 * Dynamic repository checkout utilities for multi-repo scenarios
 * Enables switching between different repositories during handler execution
 */

/**
 * Get the currently checked out repository slug from git remote
 * @returns {Promise<string|null>} The repo slug (owner/repo) or null if not determinable
 */
async function getCurrentCheckoutRepo() {
  try {
    const result = await exec.getExecOutput("git", ["config", "--get", "remote.origin.url"], { silent: true });
    const url = result.stdout.trim();

    // Extract repo slug from URL
    // Handle HTTPS and SSH formats
    /** @type {any} */
    let slug = null;

    // Remove .git suffix if present
    let cleanUrl = url;
    if (cleanUrl.endsWith(".git")) {
      cleanUrl = cleanUrl.slice(0, -4);
    }

    // HTTPS: https://github.com/owner/repo
    const httpsMatch = cleanUrl.match(/https?:\/\/[^/]+\/([^/]+\/[^/]+)$/);
    if (httpsMatch) {
      slug = httpsMatch[1].toLowerCase();
    }

    // SSH: git@github.com:owner/repo
    const sshMatch = cleanUrl.match(/git@[^:]+:([^/]+\/[^/]+)$/);
    if (sshMatch) {
      slug = sshMatch[1].toLowerCase();
    }

    return slug;
  } catch {
    return null;
  }
}

/**
 * Checkout a different repository for patch application
 * This is used when processing entries with a `repo` parameter that differs from the current checkout
 *
 * @param {string} repoSlug - Repository slug (owner/repo) to checkout
 * @param {string} token - GitHub token for authentication
 * @param {Object} options - Additional options
 * @param {string} [options.baseBranch] - Base branch to checkout (defaults to 'main')
 * @param {string[]|string} [options.allowedRepos] - Allowed repository patterns for allowlist validation
 * @param {boolean} [options.independentAuth] - Use the supplied token only for the fetch, regardless of persisted credentials
 * @returns {Promise<Object>} Result with success status
 */
async function checkoutRepo(repoSlug, token, options = {}) {
  const baseBranch = options.baseBranch || "main";
  const parts = (repoSlug || "").trim().split("/");

  if (parts.length !== 2 || !parts[0] || !parts[1]) {
    return {
      success: false,
      error: `${ERR_VALIDATION}: Invalid repository slug: ${repoSlug}. Expected format: owner/repo`,
    };
  }

  // Validate target repo against configured allowlist before any git operations
  const allowedRepos = parseAllowedRepos(options.allowedRepos);
  if (allowedRepos.size > 0) {
    const defaultRepo = getDefaultTargetRepo();
    const validation = validateTargetRepo(repoSlug, defaultRepo, allowedRepos);
    if (!validation.valid) {
      return { success: false, error: `${ERR_VALIDATION}: ${validation.error}` };
    }
  }

  core.info(`Switching checkout to repository: ${repoSlug}`);

  try {
    // Get GitHub server URL (for GHES support)
    const serverUrl = process.env.GITHUB_SERVER_URL || "https://github.com";
    const remoteUrl = `${options.independentAuth ? serverUrl.replace(/\/+$/, "") : serverUrl}/${repoSlug}.git`;

    let env;
    if (options.independentAuth) {
      env = getIndependentGitAuthEnv(remoteUrl, token);
    }

    core.info(`Configuring remote origin to: ${repoSlug}`);
    await exec.exec("git", ["remote", "set-url", "origin", remoteUrl]);

    if (env) {
      let actualUrl;
      try {
        const result = await exec.getExecOutput("git", ["remote", "get-url", "origin"], { silent: true });
        actualUrl = result.stdout.trim();
      } catch {
        throw new Error(`${ERR_VALIDATION}: Unable to verify checkout remote URL`);
      }
      if (actualUrl !== remoteUrl) throw new Error(`${ERR_VALIDATION}: Checkout remote URL does not match the requested repository`);
    }

    if (!options.independentAuth) {
      const hasPersistedAuth = await checkoutHasPersistedExtraheader(serverUrl);
      if (!hasPersistedAuth) {
        maskSecret(token);
        const tokenBase64 = Buffer.from(`x-access-token:${token}`).toString("base64");
        maskSecret(tokenBase64);
        await gitExecSilent(["config", `http.${serverUrl}/.extraheader`, `Authorization: basic ${tokenBase64}`]);
      } else {
        core.info("Reusing persisted git credential for authentication (skipping extraheader injection)");
      }
    }

    // Fetch the new repo
    core.info(`Fetching repository: ${repoSlug}`);
    if (env) {
      await exec.exec("git", ["fetch", "origin", "--prune"], { env });
    } else {
      await exec.exec("git", ["fetch", "origin", "--prune"]);
    }

    // Reset to the base branch of the new repo
    core.info(`Checking out base branch: ${baseBranch}`);
    try {
      await exec.exec("git", ["checkout", "-B", baseBranch, `origin/${baseBranch}`]);
    } catch {
      throw new Error(`${ERR_NOT_FOUND}: Base branch ${baseBranch} not found in ${repoSlug}`);
    }

    // Clean up any local changes
    await exec.exec("git", ["clean", "-fd"]);
    await exec.exec("git", ["reset", "--hard", "HEAD"]);

    core.info(`Successfully switched to repository: ${repoSlug}`);

    return {
      success: true,
      repoSlug: repoSlug,
    };
  } catch (error) {
    const errorMsg = getErrorMessage(error);
    core.error(`Failed to checkout repository ${repoSlug}: ${errorMsg}`);
    return {
      success: false,
      error: `Failed to checkout repository ${repoSlug}: ${errorMsg}`,
    };
  }
}

/**
 * Track and manage the currently active checkout
 * Returns a manager object that handles repo switching
 *
 * @param {string} token - GitHub token for authentication
 * @param {Object} options - Options
 * @param {string} [options.defaultBaseBranch] - Default base branch
 * @param {boolean} [options.independentAuth] - Use the supplied token independently for dynamic fetches
 * @returns {Object} Checkout manager with switchTo method
 */
function createCheckoutManager(token, options = {}) {
  /** @type {any} */
  let currentRepo = null;
  const defaultBaseBranch = options.defaultBaseBranch || "main";

  return {
    /**
     * Get the currently checked out repo
     * @returns {Promise<string|null>}
     */
    async getCurrent() {
      if (!currentRepo) {
        currentRepo = await getCurrentCheckoutRepo();
      }
      return currentRepo;
    },

    /**
     * Switch to a different repository if needed
     * @param {string} targetRepo - Target repo slug
     * @param {Object} [opts] - Options
     * @param {string} [opts.baseBranch] - Base branch to use
     * @returns {Promise<Object>} Result with success status
     */
    async switchTo(targetRepo, opts = {}) {
      const baseBranch = opts.baseBranch || defaultBaseBranch;
      const targetLower = targetRepo.toLowerCase();

      // Get current checkout if not known
      if (!currentRepo) {
        currentRepo = await getCurrentCheckoutRepo();
      }

      // Check if we're already on the right repo
      if (currentRepo === targetLower) {
        core.info(`Already on repository: ${targetRepo}`);
        return { success: true, switched: false };
      }

      // Need to switch
      core.info(`Switching from ${currentRepo || "unknown"} to ${targetRepo}`);
      const result = await checkoutRepo(targetRepo, token, { baseBranch, independentAuth: options.independentAuth });

      if (result.success) {
        currentRepo = targetLower;
        return { success: true, switched: true };
      }

      return result;
    },
  };
}

module.exports = {
  getIndependentGitAuthEnv,
  getCurrentCheckoutRepo,
  checkoutRepo,
  createCheckoutManager,
};
