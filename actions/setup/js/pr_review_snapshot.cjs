// @ts-check
/// <reference types="@actions/github-script" />

const { createHash } = require("node:crypto");
const { getErrorMessage } = require("./error_helpers.cjs");
const { createAuthenticatedLoginResolver } = require("./handler_auth.cjs");

const MARKER = "gh-aw-review-snapshot";
const SHA = /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/i;
const SUBMITTED_STATES = new Set(["APPROVED", "CHANGES_REQUESTED", "COMMENTED", "DISMISSED"]);
const MAX_REVIEW_PAGES = 10;

class ReviewSnapshotError extends Error {
  /** @param {string} message @param {string} [skipCode] */
  constructor(message, skipCode) {
    super(message);
    this.result = skipCode ? { success: true, skipped: true, reason: message, skipCode } : { success: false, error: message };
  }
}

/** @param {string} body */
function stripReviewSnapshotMarkers(body) {
  return body.replace(/^([ \t]*)\[gh-aw-review-snapshot\]:/gim, "$1[review-snapshot]:");
}

/**
 * Bind the policy to the GitHub event, not the handler's (possibly live) review
 * context, the agent output, or the merge commit configured for checkout.
 *
 * @param {any} client
 * @param {any} runtime
 * @param {{owner: string, repo: string, pull_number: number}} target
 * @param {string} pinnedCommitId
 */
function bindReviewSnapshot(client, runtime, target, pinnedCommitId) {
  const pr = runtime?.payload?.pull_request;
  const slug = `${target.owner}/${target.repo}`.toLowerCase();
  const label = `${slug}#${target.pull_number}`;
  const head = pr?.head?.sha;
  const base = pr?.base?.sha;
  if (
    !["pull_request", "pull_request_target"].includes(runtime?.eventName) ||
    pr?.number !== target.pull_number ||
    slug !== `${runtime?.repo?.owner}/${runtime?.repo?.repo}`.toLowerCase() ||
    typeof head !== "string" ||
    typeof base !== "string" ||
    !SHA.test(head) ||
    !SHA.test(base)
  ) {
    throw new ReviewSnapshotError(`Cannot verify review snapshot for ${label}: require-fresh-snapshot needs head and base SHAs from the triggering pull request`);
  }
  const expectedHead = head.toLowerCase();
  const expectedBase = base.toLowerCase();
  if (pinnedCommitId && pinnedCommitId.toLowerCase() !== expectedHead) {
    throw new ReviewSnapshotError(`Cannot verify review snapshot for ${label}: commit-id does not match the triggering head SHA`);
  }

  const workflow = process.env.GH_AW_CALLER_WORKFLOW_ID;
  if (!workflow) throw new ReviewSnapshotError(`Cannot verify review snapshot for ${label}: missing workflow identity`);
  // Strip the ref so reruns and updates to the same workflow share its identity.
  const workflowPath = process.env.GITHUB_WORKFLOW_REF?.split("@", 1)[0] ?? "";
  const digest = createHash("sha256")
    .update(JSON.stringify([workflowPath, workflow, slug, target.pull_number, expectedHead, expectedBase]))
    .digest("hex");
  // GitHub review bodies preserve Markdown reference definitions, not HTML comments.
  const marker = `[${MARKER}]: #${digest}`;
  const getAuthenticatedLogin = createAuthenticatedLoginResolver(client, core);

  async function assertFresh() {
    try {
      const { data: live } = await client.rest.pulls.get({ ...target, headers: { "cache-control": "no-cache" } });
      if (typeof live?.head?.sha !== "string" || typeof live?.base?.sha !== "string" || !SHA.test(live.head.sha) || !SHA.test(live.base.sha) || !["open", "closed"].includes(live?.state)) {
        throw new Error("GitHub did not return the current pull request state and head/base SHAs");
      }
      if (live.state !== "open" || live.head.sha.toLowerCase() !== expectedHead || live.base.sha.toLowerCase() !== expectedBase) {
        throw new ReviewSnapshotError(`Stale review snapshot for ${label}: pull request closed or head/base changed; review was not published`, "stale_review_snapshot");
      }
    } catch (error) {
      if (error instanceof ReviewSnapshotError) throw error;
      throw new ReviewSnapshotError(`Could not verify review snapshot for ${label}: ${getErrorMessage(error)}`);
    }
  }

  async function assertPublishable() {
    try {
      let duplicate = false;
      for (let page = 1; page <= MAX_REVIEW_PAGES; page++) {
        const { data } = await client.rest.pulls.listReviews({ ...target, per_page: 100, page });
        if (!Array.isArray(data)) throw new Error("GitHub returned an invalid review listing");
        const candidates = data.filter(review => SUBMITTED_STATES.has(review.state) && review.submitted_at && review.commit_id?.toLowerCase() === expectedHead && review.body?.split(/\r?\n/).includes(marker));
        if (candidates.length > 0) {
          const login = await getAuthenticatedLogin();
          duplicate = candidates.some(review => (login ? review.user?.login?.toLowerCase() === login.toLowerCase() : review.user?.type === "Bot"));
          if (duplicate) break;
        }
        if (data.length < 100) break;
        if (page === MAX_REVIEW_PAGES) throw new Error(`Review history exceeds the ${MAX_REVIEW_PAGES * 100}-review snapshot lookup limit`);
      }

      // Last read before the write, including retries and pending-review submission.
      await assertFresh();
      if (duplicate) throw new ReviewSnapshotError(`Review already published for the same workflow and snapshot on ${label}`, "duplicate_review_snapshot");
    } catch (error) {
      if (error instanceof ReviewSnapshotError) throw error;
      throw new ReviewSnapshotError(`Could not verify review snapshot for ${label}: ${getErrorMessage(error)}`);
    }
  }

  return { marker, head: expectedHead, assertFresh, assertPublishable };
}

module.exports = { bindReviewSnapshot, ReviewSnapshotError, stripReviewSnapshotMarkers };
