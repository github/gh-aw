// @ts-check

const { withRetry, RATE_LIMIT_RETRY_CONFIG } = require("./error_recovery.cjs");
const { getErrorMessage, getErrorStatus } = require("./error_helpers.cjs");

async function createOrUpdatePullRequest(options) {
  const { githubClient, repoParts, title, body, branchName, headRepo, baseBranch, draft, reuseExisting, assertTransportUnchanged } = options;
  return withRetry(
    async () => {
      assertTransportUnchanged?.();
      try {
        const response = await githubClient.rest.pulls.create({
          owner: repoParts.owner,
          repo: repoParts.repo,
          title,
          body,
          head: branchName,
          ...(headRepo ? { head_repo: headRepo } : {}),
          base: baseBranch,
          draft,
        });
        assertTransportUnchanged?.();
        return response;
      } catch (error) {
        if (!reuseExisting || getErrorStatus(error) !== 422 || !/pull request already exists/i.test(getErrorMessage(error))) throw error;
        const head = headRepo ? branchName : `${repoParts.owner}:${branchName}`;
        const headRef = head.slice(head.indexOf(":") + 1);
        const expectedRepo = (headRepo || `${repoParts.owner}/${repoParts.repo}`).toLowerCase();
        assertTransportUnchanged?.();
        const { data } = await githubClient.rest.pulls.list({ ...repoParts, state: "open", head, base: baseBranch });
        assertTransportUnchanged?.();
        const existing = data.find(pr => pr.base.ref === baseBranch && pr.head.ref === headRef && pr.head.repo?.full_name?.toLowerCase() === expectedRepo);
        if (!existing) throw error;
        return { data: existing, reused: true };
      }
    },
    RATE_LIMIT_RETRY_CONFIG,
    `create pull request in ${repoParts.owner}/${repoParts.repo}`
  );
}

module.exports = { createOrUpdatePullRequest };
