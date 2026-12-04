// @ts-check
"use strict";

const { readWorkQueuePolicyEnv } = require("./work_queue_policy.cjs");

/**
 * Trusted Issue event entry point of the generated work queue event workflow: a closed
 * tracking Issue cancels its Work, a maintainer comment steers it. When either committed,
 * the Issue projection runs so the card, board and terminal comment follow at once.
 * @param {{githubClient?: any, context?: any, core?: any, branch?: string}} [options]
 */
async function main(options = {}) {
  const context = options.context || global.context;
  const coreApi = options.core || global.core;
  const action = context.payload?.action;
  const handler = context.eventName === "issues" && action === "closed" ? require("./cancel_work_queue_closed_issue.cjs") : context.eventName === "issue_comment" && action === "created" ? require("./steer_work_queue_issue.cjs") : undefined;
  if (!handler) return { status: "ignored" };
  const result = await handler.main(options);
  if (result.committed !== true) return result;
  let policy;
  try {
    policy = readWorkQueuePolicyEnv();
  } catch (error) {
    coreApi?.warning(`Work queue Issue projection skipped: ${error instanceof Error ? error.message : String(error)}`);
    return result;
  }
  const githubClient = options.githubClient || global.github;
  await require("./work_queue_issues.cjs").projectIssues({ githubClient, context, core: coreApi, policy, ...(options.branch === undefined ? {} : { branch: options.branch }) });
  return result;
}

if (require.main === module) main().catch(error => global.core.setFailed(error instanceof Error ? error.message : "Work queue Issue event failed"));

module.exports = { main };
