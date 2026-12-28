// @ts-check
/// <reference types="@actions/github-script" />

/**
 * @typedef {import('./types/handler-factory').HandlerFactoryFunction} HandlerFactoryFunction
 */

const { getErrorMessage } = require("./error_helpers.cjs");
const { resolveTargetRepoConfig, resolveAndValidateRepo } = require("./repo_helpers.cjs");
const { getBodyFooterBlocks, getDetectionCautionBlocks } = require("./messages_footer.cjs");
const { buildGeneratedFooterBlocks } = require("./markdown_body_helpers.cjs");
const { parseReportMarkdown } = require("./report_markdown.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { getPRNumber } = require("./update_context_helpers.cjs");
const { logStagedPreviewInfo } = require("./staged_preview.cjs");
const { isStagedMode, checkRequiredFilter } = require("./safe_output_helpers.cjs");
const { parseBoolTemplatable, parseIntTemplatable } = require("./templatable.cjs");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { buildWorkflowRunUrl } = require("./workflow_metadata_helpers.cjs");
const { resolveDefaultMentions, resolveMentionsForItem } = require("./resolve_mentions_from_payload.cjs");
const { MAX_BODY_LENGTH, renderSizedReport } = require("./report_size.cjs");
const { reviewExecutionProvenance, stripReviewExecutionProvenance, neutralizeReviewExecutionProvenance, validateReviewExecutionProvenance } = require("./execution_provenance.cjs");

/**
 * Type constant for handler identification
 */
const HANDLER_TYPE = "reply_to_pull_request_review_comment";

/**
 * Main handler factory for reply_to_pull_request_review_comment
 * Returns a message handler function that processes individual reply messages.
 *
 * Replies are scoped to the triggering PR by default — the handler validates that each
 * reply targets the triggering pull request before creating it. This prevents
 * agents from replying to comments on unrelated PRs.
 * @type {HandlerFactoryFunction}
 */
async function main(config = {}) {
  // Extract configuration
  const maxCount = config.max || 10;
  const replyTarget = config.target || "triggering";
  const includeFooter = parseBoolTemplatable(config.footer, true);
  const isStaged = isStagedMode(config);
  const { defaultTargetRepo, allowedRepos } = resolveTargetRepoConfig(config);
  const githubClient = await createAuthenticatedGitHubClient(config);

  const requiredLabels = Array.isArray(config.required_labels) ? config.required_labels : [];
  const requiredTitlePrefix = config.required_title_prefix || "";
  if (requiredLabels.length > 0) core.info(`Required labels (all): ${requiredLabels.join(", ")}`);
  if (requiredTitlePrefix) core.info(`Required title prefix: ${requiredTitlePrefix}`);
  const maxMentions = parseIntTemplatable(config.mentions?.max, 50);
  let defaultMentionAliases = [];
  if (Array.isArray(config.allowedMentionAliases)) {
    defaultMentionAliases = config.allowedMentionAliases;
  } else if (config.mentions != null) {
    defaultMentionAliases = await resolveDefaultMentions(context, githubClient, core, config.mentions, defaultTargetRepo);
  }

  // Determine the triggering PR number from context
  const triggeringPRNumber = getPRNumber(context.payload);

  // Extract workflow context for footer generation
  const workflowName = process.env.GH_AW_WORKFLOW_NAME || "Workflow";
  const workflowSource = process.env.GH_AW_WORKFLOW_SOURCE || "";
  const workflowSourceURL = process.env.GH_AW_WORKFLOW_SOURCE_URL || "";
  const runUrl = buildWorkflowRunUrl(context, context.repo);

  core.info(`Reply to PR review comment configuration: max=${maxCount}, target=${replyTarget}, footer=${includeFooter}, triggeringPR=${triggeringPRNumber || "none"}`);
  core.info(`Default target repo: ${defaultTargetRepo}`);

  // Track how many items we've processed for max limit
  let processedCount = 0;

  /**
   * Message handler function that processes a single reply_to_pull_request_review_comment message
   * @param {Object} message - The reply message to process
   * @param {Object} resolvedTemporaryIds - Map of temporary IDs to {repo, number}
   * @returns {Promise<Object>} Result with success/error status
   */
  return async function handleReplyToPRReviewComment(message, resolvedTemporaryIds) {
    // Check if we've hit the max limit
    if (processedCount >= maxCount) {
      core.warning(`Skipping reply_to_pull_request_review_comment: max count of ${maxCount} reached`);
      return {
        success: false,
        error: `Max count of ${maxCount} reached`,
      };
    }

    const item = message;

    try {
      // Validate required fields before incrementing processedCount
      const commentId = item.comment_id;
      if (!commentId || (typeof commentId !== "number" && typeof commentId !== "string")) {
        core.warning('Missing or invalid required field "comment_id" in reply message');
        return {
          success: false,
          error: 'Missing or invalid required field "comment_id" - must be a positive number or numeric string',
        };
      }

      const numericCommentId = typeof commentId === "string" ? parseInt(commentId, 10) : commentId;
      if (Number.isNaN(numericCommentId) || numericCommentId < 1) {
        core.warning(`Invalid comment_id: ${commentId} - must be a positive integer`);
        return {
          success: false,
          error: `Invalid comment_id: ${commentId} - must be a positive integer`,
        };
      }

      const body = item.body;
      if (!body || typeof body !== "string" || body.trim().length === 0) {
        core.warning('Missing or invalid required field "body" in reply message');
        return {
          success: false,
          error: 'Missing or invalid required field "body" - must be a non-empty string',
        };
      }

      // Resolve and validate target repository
      const repoResult = resolveAndValidateRepo(item, defaultTargetRepo, allowedRepos, "PR review comment reply");
      if (!repoResult.success) {
        core.warning(`Skipping reply to PR review comment: ${repoResult.error}`);
        return {
          success: false,
          error: repoResult.error,
        };
      }

      const { owner, repo } = repoResult.repoParts;
      const allowedMentionAliases = await resolveMentionsForItem(context, githubClient, core, config.mentions, defaultMentionAliases, defaultTargetRepo, repoResult);

      // Determine the target PR number
      let targetPRNumber;
      if (replyTarget === "triggering") {
        if (!triggeringPRNumber) {
          core.warning("Cannot reply to review comment: not running in a pull request context");
          return {
            success: false,
            error: "Cannot reply to review comments outside of a pull request context",
            skipped: true,
          };
        }
        targetPRNumber = triggeringPRNumber;
      } else if (replyTarget === "*") {
        // For wildcard target, PR number must be provided in the message
        targetPRNumber = item.pull_request_number;
        if (!targetPRNumber) {
          core.warning("pull_request_number is required when target is '*'");
          return {
            success: false,
            error: "pull_request_number is required when target is '*'",
          };
        }
      } else {
        // Explicit PR number in target
        targetPRNumber = parseInt(replyTarget, 10);
        if (Number.isNaN(targetPRNumber) || !Number.isFinite(targetPRNumber) || targetPRNumber <= 0) {
          core.warning(`Invalid target PR number: '${replyTarget}' - must be a positive integer`);
          return {
            success: false,
            error: `Invalid target PR number: '${replyTarget}' - must be a positive integer`,
          };
        }
      }

      // Apply required-labels/required-title-prefix filter before counting
      const repoParts = { owner, repo };
      const filterResult = await checkRequiredFilter(githubClient, repoParts, targetPRNumber, requiredLabels, requiredTitlePrefix, "reply_to_pr_review_comment");
      if (filterResult) return filterResult;

      // Validation passed — count this message against the max quota
      processedCount++;

      // In staged mode, skip the API call and return a preview result
      if (isStaged) {
        logStagedPreviewInfo(`Would reply to review comment ${numericCommentId} on PR #${targetPRNumber} (${owner}/${repo})`);
        return { skipped: true, reason: "staged_mode" };
      }

      // Inject CAUTION at top of body unconditionally if threat detection warning was raised
      const sanitizedBody = neutralizeReviewExecutionProvenance(sanitizeContent(stripReviewExecutionProvenance(body, true), { allowedAliases: allowedMentionAliases, maxMentions }));
      const children = [...getDetectionCautionBlocks(workflowName, runUrl), ...parseReportMarkdown(sanitizedBody, { minimumHeadingLevel: 2, allowMetadata: true, agentTainted: true, allowedMentions: allowedMentionAliases })];

      // Append footer with workflow information when enabled
      if (includeFooter) {
        children.push(...buildGeneratedFooterBlocks({ workflowName, runUrl, workflowSource, workflowSourceURL, triggeringPRNumber }));
      }
      children.push(...getBodyFooterBlocks(typeof config.body_footer === "string" ? stripReviewExecutionProvenance(config.body_footer) : config.body_footer, { workflowName, runUrl }));
      const marker = reviewExecutionProvenance();
      const rendered = renderSizedReport({ type: "report", title: "Review reply", children }, MAX_BODY_LENGTH - marker.length - 2).body;
      const finalBody = `${neutralizeReviewExecutionProvenance(rendered)}\n\n${marker}`;
      if (finalBody.length > MAX_BODY_LENGTH) throw new Error("Review reply exceeds maximum body length after provenance sanitization");
      validateReviewExecutionProvenance(finalBody, marker);

      core.info(`Replying to review comment ${numericCommentId} on PR #${targetPRNumber} (${owner}/${repo})`);

      const result = await githubClient.rest.pulls.createReplyForReviewComment({
        owner,
        repo,
        pull_number: targetPRNumber,
        comment_id: numericCommentId,
        body: finalBody,
      });

      core.info(`Successfully replied to review comment ${numericCommentId}: ${result.data?.html_url}`);

      return {
        success: true,
        comment_id: numericCommentId,
        reply_id: result.data?.id,
        reply_url: result.data?.html_url,
      };
    } catch (error) {
      const errorMessage = getErrorMessage(error);
      core.error(`Failed to reply to review comment: ${errorMessage}`);
      return {
        success: false,
        error: errorMessage,
      };
    }
  };
}

module.exports = { main, HANDLER_TYPE };
