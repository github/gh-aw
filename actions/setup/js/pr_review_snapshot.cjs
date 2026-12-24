// @ts-check
/// <reference types="@actions/github-script" />

const { createHash } = require("node:crypto");
const { getErrorMessage } = require("./error_helpers.cjs");
const { withRetry } = require("./error_recovery.cjs");
const { parseInboundAwContext } = require("./aw_context.cjs");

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
 * The pull request head, base and state the centralized command router recorded in aw_context
 * when it dispatched this run, shaped like an event's `pull_request`. A dispatch is the router's
 * only under the rule checkout_pr_branch.cjs applies: GITHUB_TOKEN actor, Bot sender, and a
 * command or label marker. A user's direct dispatch never binds: its inputs could name a commit
 * pushed after the agent read the pull request.
 * @param {any} runtime
 */
function routerSnapshot(runtime) {
  if (runtime?.eventName !== "workflow_dispatch" || runtime.actor !== "github-actions[bot]" || runtime.payload?.sender?.type !== "Bot") return null;
  /** @type {any} */
  const aw = parseInboundAwContext(runtime.payload?.inputs?.aw_context);
  const marked = [aw?.command_name, aw?.trigger_label].some(marker => typeof marker === "string" && marker.trim());
  const snapshot = aw?.pr_snapshot;
  const eventHeadSha = aw?.pr_head_sha;
  if (
    !marked ||
    aw.item_type !== "pull_request" ||
    aw.event_type === "issue_comment" ||
    !["open", "closed"].includes(snapshot?.state) ||
    !SHA.test(eventHeadSha) ||
    !SHA.test(snapshot?.head_sha) ||
    eventHeadSha.toLowerCase() !== snapshot.head_sha.toLowerCase() ||
    !SHA.test(snapshot?.base_sha)
  )
    return null;
  return { number: Number(aw.item_number), state: snapshot.state, head: { sha: eventHeadSha }, base: { sha: snapshot.base_sha } };
}

/**
 * Bind the policy to the GitHub event, not the handler's (possibly live) review
 * context, the agent output, or the merge commit configured for checkout.
 *
 * @param {any} client
 * @param {any} runtime
 * @param {{owner: string, repo: string, pull_number: number}} target
 * @param {Iterable<string>} configuredPins
 * @param {Partial<import("./error_recovery.cjs").RetryConfig>} readRetryConfig
 */
async function bindReviewSnapshot(client, runtime, target, configuredPins, readRetryConfig) {
  const dispatched = routerSnapshot(runtime);
  const aw = parseInboundAwContext(runtime?.payload?.inputs?.aw_context);
  const markedRouterDispatch =
    runtime?.eventName === "workflow_dispatch" && runtime.actor === "github-actions[bot]" && runtime.payload?.sender?.type === "Bot" && [aw?.command_name, aw?.trigger_label].some(marker => typeof marker === "string" && marker.trim());
  const revisionBoundDispatch = markedRouterDispatch && aw?.event_type !== "issue_comment";
  const slug = `${target.owner}/${target.repo}`.toLowerCase();
  const label = `${slug}#${target.pull_number}`;
  const read = (request, operation) => withRetry(request, readRetryConfig, `${operation} ${label}`);
  let pr = dispatched ?? runtime?.payload?.pull_request;
  if (!dispatched && runtime?.eventName === "workflow_dispatch") {
    if (revisionBoundDispatch) {
      throw new ReviewSnapshotError(`Cannot verify review snapshot for ${label}: require-fresh-snapshot needs head and base SHAs from the triggering pull request`);
    }
    try {
      const { data: live } = await read(() => client.rest.pulls.get({ ...target, headers: { "cache-control": "no-cache" } }), "pulls.get");
      if (aw?.event_type === "issue_comment" && live?.state !== "open") {
        throw new ReviewSnapshotError(`Stale review snapshot for ${label}: pull request is closed; review was not published`, "stale_review_snapshot");
      }
      pr = live;
    } catch (error) {
      if (error instanceof ReviewSnapshotError) throw error;
      throw new ReviewSnapshotError(`Could not verify review snapshot for ${label}: ${getErrorMessage(error)}`);
    }
  }
  const head = pr?.head?.sha;
  const base = pr?.base?.sha;
  if (
    (!dispatched && !["pull_request", "pull_request_target", "workflow_dispatch"].includes(runtime?.eventName)) ||
    pr?.number !== target.pull_number ||
    slug !== `${runtime?.repo?.owner}/${runtime?.repo?.repo}`.toLowerCase() ||
    !["open", "closed"].includes(pr?.state) ||
    typeof head !== "string" ||
    typeof base !== "string" ||
    !SHA.test(head) ||
    !SHA.test(base)
  ) {
    throw new ReviewSnapshotError(`Cannot verify review snapshot for ${label}: require-fresh-snapshot needs head and base SHAs from the triggering pull request`);
  }
  const expectedHead = head.toLowerCase();
  const expectedBase = base.toLowerCase();
  const wasOpen = pr.state === "open";
  for (const commitId of configuredPins) {
    if (commitId.toLowerCase() !== expectedHead) {
      throw new ReviewSnapshotError(`Cannot verify review snapshot for ${label}: commit-id does not match the triggering head SHA`);
    }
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
  let authenticatedLogin = "";

  async function assertFresh() {
    try {
      const { data: live } = await read(() => client.rest.pulls.get({ ...target, headers: { "cache-control": "no-cache" } }), "pulls.get");
      if (typeof live?.head?.sha !== "string" || typeof live?.base?.sha !== "string" || !SHA.test(live.head.sha) || !SHA.test(live.base.sha) || !["open", "closed"].includes(live?.state)) {
        throw new Error("GitHub did not return the current pull request state and head/base SHAs");
      }
      const closedSinceTrigger = wasOpen && live.state === "closed";
      if (closedSinceTrigger || live.head.sha.toLowerCase() !== expectedHead || live.base.sha.toLowerCase() !== expectedBase) {
        throw new ReviewSnapshotError(`Stale review snapshot for ${label}: pull request closed after triggering or head/base changed; review was not published`, "stale_review_snapshot");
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
        const { data } = await read(() => client.rest.pulls.listReviews({ ...target, per_page: 100, page }), "pulls.listReviews");
        if (!Array.isArray(data)) throw new Error("GitHub returned an invalid review listing");
        const candidates = data.filter(review => SUBMITTED_STATES.has(review.state) && review.submitted_at && review.commit_id?.toLowerCase() === expectedHead && review.body?.split(/\r?\n/).includes(marker));
        if (candidates.length > 0) {
          if (!authenticatedLogin) {
            const identity = await read(() => client.graphql("query { viewer { login } }"), "viewer.login");
            if (typeof identity?.viewer?.login !== "string" || !identity.viewer.login.trim()) throw new Error("GitHub did not return the authenticated reviewer login");
            authenticatedLogin = identity.viewer.login.toLowerCase();
          }
          duplicate = candidates.some(review => review.user?.login?.toLowerCase() === authenticatedLogin);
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

module.exports = { bindReviewSnapshot, routerSnapshot, ReviewSnapshotError, stripReviewSnapshotMarkers };
