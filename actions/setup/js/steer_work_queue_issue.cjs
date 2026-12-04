// @ts-check
"use strict";

const { loadQueue, publishRequest } = require("./work_queue_binding.cjs");
const { STEER_MESSAGES, validateSteerMessage } = require("./work_queue_graph.cjs");
const { matchRepositoryRole, resolveRepositoryRole } = require("./check_permissions_utils.cjs");
const { backedWork } = require("./cancel_work_queue_closed_issue.cjs");

// Repository roles whose comments on a tracking Issue steer its Work.
const STEERING_ROLES = ["admin", "maintain", "write"];

/** @param {any} work */
function terminal(work) {
  return work.state === "completed" || work.state === "cancelled";
}

/**
 * Whether the commenter may steer: write, maintain or admin on this repository. Any API
 * failure denies. @param {any} githubClient @param {any} context @param {string} username
 */
async function authorized(githubClient, context, username) {
  try {
    const { data } = await githubClient.rest.repos.getCollaboratorPermissionLevel({ owner: context.repo.owner, repo: context.repo.repo, username });
    return matchRepositoryRole(resolveRepositoryRole(data), STEERING_ROLES) !== null;
  } catch {
    return false;
  }
}

/**
 * Issue-comment trigger: record a maintainer's comment on a tracking Issue as a `WorkSteer`
 * of its Work. The worker receives the steering with its next Claim. Reactions acknowledge
 * the outcome: `eyes` when recorded, `confused` when rejected; unauthorized comments get none.
 * @param {{githubClient?: any, context?: any, core?: any, branch?: string}} [options]
 */
async function main(options = {}) {
  const context = options.context || global.context;
  const githubClient = options.githubClient || global.github;
  const coreApi = options.core || global.core;
  const { issue, comment } = context.payload ?? {};
  if (context.eventName !== "issue_comment" || context.payload?.action !== "created" || !issue || issue.pull_request || !comment || comment.user?.type === "Bot") return { status: "ignored" };
  const message = String(comment.body ?? "")
    .replace(/\r\n?/g, "\n")
    .trim();
  if (!message) return { status: "ignored" };
  const queue = { githubClient, context, role: "projector", core: coreApi, ...(options.branch === undefined ? {} : { branch: options.branch }) };
  const { state } = await loadQueue(queue);
  const work = backedWork(state, `${context.repo.owner}/${context.repo.repo}`, String(issue.id));
  if (!work) return { status: "unbound" };
  if (!(await authorized(githubClient, context, comment.user?.login))) {
    coreApi?.info(`Comment ${comment.id} on Issue #${issue.number} is not from a writer; Work ${work.work_id} is not steered`);
    return { status: "unauthorized" };
  }
  /** @param {"eyes" | "confused"} content */
  const react = async content => {
    try {
      await githubClient.rest.reactions.createForIssueComment({ owner: context.repo.owner, repo: context.repo.repo, comment_id: comment.id, content });
    } catch (error) {
      coreApi?.warning(`Work queue steering reaction failed: ${error instanceof Error ? error.message : String(error)}`);
    }
  };
  const rejected = async (/** @type {string} */ reason) => {
    coreApi?.info(`Comment ${comment.id} does not steer Work ${work.work_id}: ${reason}`);
    await react("confused");
    return { status: "rejected" };
  };
  try {
    validateSteerMessage(message);
  } catch (error) {
    return rejected(error instanceof Error ? error.message : String(error));
  }
  if (terminal(work)) return rejected(`Work is ${work.state}`);
  const commentId = String(comment.id);
  const operation = { kind: "WorkSteer", work_id: work.work_id, comment_id: commentId, message };
  const published = await publishRequest({
    ...queue,
    kind: "tracker_link",
    parameters: { operations: [operation] },
    operationsFor: latest => {
      const current = latest.works.get(work.work_id);
      if (!current || terminal(current)) return [];
      const steering = current.steering ?? [];
      if (steering.some((/** @type {any} */ entry) => entry.comment_id === commentId) || steering.length >= STEER_MESSAGES) return [];
      return [operation];
    },
  });
  const recorded = published.state.works.get(work.work_id)?.steering?.some((/** @type {any} */ entry) => entry.comment_id === commentId) === true;
  if (!recorded) return rejected(`Work is ${published.state.works.get(work.work_id)?.state ?? "gone"} or holds ${STEER_MESSAGES} steering messages`);
  await react("eyes");
  coreApi?.info(`Work queue steering: comment ${commentId} recorded on Work ${work.work_id}`);
  return { status: "steered", committed: published.committed === true };
}

if (require.main === module) main().catch(error => global.core.setFailed(error instanceof Error ? error.message : "Issue steering failed"));

module.exports = { main };
