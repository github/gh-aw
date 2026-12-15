// @ts-check

const { withRetry, RATE_LIMIT_RETRY_CONFIG } = require("./error_recovery.cjs");
async function findReusablePullRequest({ githubClient, repoParts, branchName, headRepo, baseBranch, expectedRemoteHead, draft, requiresReview, assertTransportUnchanged }) {
  const head = headRepo ? branchName : `${repoParts.owner}:${branchName}`;
  const headRef = head.slice(head.indexOf(":") + 1);
  const expectedRepo = (headRepo || `${repoParts.owner}/${repoParts.repo}`).toLowerCase();
  const matches = [];
  for (let page = 1; ; page++) {
    assertTransportUnchanged?.();
    const { data } = await githubClient.rest.pulls.list({ ...repoParts, state: "open", head, per_page: 100, page });
    assertTransportUnchanged?.();
    if (!Array.isArray(data)) throw new Error("Cannot verify open pull requests for branch replacement");
    for (const pr of data) {
      if (!pr.head?.repo?.full_name || !pr.head?.ref || !pr.base?.ref) throw new Error("Incomplete pull request identity during branch replacement");
      if (pr.head.ref === headRef && pr.head.repo.full_name.toLowerCase() === expectedRepo) matches.push(pr);
    }
    if (data.length < 100) break;
  }
  if (matches.length > 1 || (matches.length === 1 && matches[0].base.ref !== baseBranch)) throw new Error("Branch is used by another open pull request");
  if (!matches.length) return undefined;
  const { data: pr } = await githubClient.rest.pulls.get({ ...repoParts, pull_number: matches[0].number });
  assertTransportUnchanged?.();
  if (pr.state !== "open" || pr.head?.ref !== headRef || pr.head?.repo?.full_name?.toLowerCase() !== expectedRepo || pr.head?.sha !== expectedRemoteHead || pr.base?.ref !== baseBranch) {
    throw new Error("Pull request identity or head changed before branch replacement");
  }
  if (typeof pr.draft !== "boolean" || pr.draft !== draft) throw new Error("Existing pull request does not match the configured draft policy");
  if (!Object.hasOwn(pr, "auto_merge")) throw new Error("Cannot verify pull request auto-merge state");
  if (requiresReview && pr.auto_merge !== null) throw new Error("Existing pull request has auto-merge enabled");
  if (requiresReview) {
    for (let page = 1; ; page++) {
      const { data } = await githubClient.rest.pulls.listReviews({ ...repoParts, pull_number: pr.number, per_page: 100, page });
      assertTransportUnchanged?.();
      if (!Array.isArray(data) || data.some(review => typeof review.state !== "string")) throw new Error("Cannot verify pull request reviews");
      if (data.some(review => review.state.toUpperCase() === "APPROVED")) throw new Error("Existing pull request has retained approvals");
      if (data.length < 100) break;
    }
  }
  return pr;
}

async function createOrUpdatePullRequest(options) {
  const { githubClient, repoParts, title, body, branchName, headRepo, baseBranch, draft, existingPullRequest, assertTransportUnchanged } = options;
  return withRetry(
    async () => {
      assertTransportUnchanged?.();
      if (existingPullRequest) {
        const response = await githubClient.rest.pulls.update({ ...repoParts, pull_number: existingPullRequest.number, title, body });
        assertTransportUnchanged?.();
        if (response.data?.title !== title || response.data?.body !== body) throw new Error("Pull request metadata update was not confirmed");
        return { ...response, reused: true };
      }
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
    },
    RATE_LIMIT_RETRY_CONFIG,
    `create pull request in ${repoParts.owner}/${repoParts.repo}`
  );
}

module.exports = { createOrUpdatePullRequest, findReusablePullRequest };
