// @ts-check
/// <reference types="@actions/github-script" />

/**
 * @typedef {import('./types/handler-factory').HandlerFactoryFunction} HandlerFactoryFunction
 */

const { getErrorMessage } = require("./error_helpers.cjs");
const { logStagedPreviewInfo } = require("./staged_preview.cjs");
const { isStagedMode, resolveTarget } = require("./safe_output_helpers.cjs");
const { createAuthenticatedGitHubClient } = require("./handler_auth.cjs");
const { withRetry, RATE_LIMIT_RETRY_CONFIG } = require("./error_recovery.cjs");
const { sanitizeContent } = require("./sanitize_content.cjs");

/** @type {string} Safe output type handled by this module */
const HANDLER_TYPE = "create_check_run";

/** @type {Set<string>} Valid conclusion values for GitHub Check Runs */
const VALID_CONCLUSIONS = new Set(["success", "failure", "neutral", "cancelled", "skipped", "timed_out", "action_required"]);

/** @type {number} Maximum length for summary and text fields (GitHub API limit) */
const MAX_CONTENT_LENGTH = 65535;

/** @type {number} Maximum length for the title field */
const MAX_TITLE_LENGTH = 256;

/**
 * Main handler factory for create_check_run
 * Returns a message handler function that processes individual create_check_run messages
 * @type {HandlerFactoryFunction}
 */
async function main(config = {}) {
  // Extract configuration
  const configuredName = config.name || "";
  const maxCount = config.max != null ? Number(config.max) : 1;
  const checkRunTarget = typeof config.target === "string" && config.target.trim() ? config.target.trim() : null;
  const githubClient = await createAuthenticatedGitHubClient(config);
  const isStaged = isStagedMode(config);

  // Optional config-level output defaults (sanitized at startup so we pay the cost once)
  const configOutputTitle = config.output_title ? sanitizeContent(String(config.output_title), MAX_TITLE_LENGTH) : "";
  const configOutputSummary = config.output_summary ? sanitizeContent(String(config.output_summary), MAX_CONTENT_LENGTH) : "";

  // Resolve the check run name: config > workflow name env var > fallback.
  // Auto-deduplicate: if the resolved name equals the workflow name, GitHub's UI
  // may collapse the programmatic check run into the workflow's own check suite
  // entry, hiding it in compact/mobile views. Appending "(Result)" ensures a
  // distinct name so the check run remains visible on all GitHub UI surfaces.
  const workflowName = process.env.GITHUB_WORKFLOW || "";
  let defaultName = configuredName || workflowName || "Agent Check";
  if (defaultName === workflowName && workflowName) {
    defaultName = `${defaultName} (Result)`;
  }

  core.info(`Create check run configuration: max=${maxCount}, target_configured=${Boolean(checkRunTarget)}`);
  if (configOutputTitle) core.info(`Config output.title fallback set (${configOutputTitle.length} chars)`);
  if (configOutputSummary) core.info(`Config output.summary fallback set (${configOutputSummary.length} chars)`);

  // Track how many check runs we've created for max limit enforcement
  let processedCount = 0;

  /**
   * Message handler function that processes a single create_check_run message
   * @param {Object} message - The create_check_run message to process
   * @param {Object} _resolvedTemporaryIds - Map of temporary IDs (unused for check runs)
   * @returns {Promise<Object>} Result with success/error status
   */
  return async function handleCreateCheckRun(message, _resolvedTemporaryIds) {
    // Check if we've hit the max limit
    if (processedCount >= maxCount) {
      core.warning(`Skipping create_check_run: max count of ${maxCount} reached`);
      return {
        success: false,
        error: `Max count of ${maxCount} reached`,
      };
    }

    // Validate required fields
    const conclusion = message.conclusion;
    if (!conclusion) {
      const msg = "create_check_run requires a 'conclusion' field";
      core.error(msg);
      return { success: false, error: msg };
    }
    if (!VALID_CONCLUSIONS.has(conclusion)) {
      const msg = `create_check_run: invalid conclusion '${conclusion}'. Must be one of: ${[...VALID_CONCLUSIONS].join(", ")}`;
      core.error(msg);
      return { success: false, error: msg };
    }

    // Resolve title: agent value (sanitized) > config fallback > error
    const rawTitle = (message.title || "").trim();
    const resolvedTitle = rawTitle ? sanitizeContent(rawTitle, MAX_TITLE_LENGTH) : configOutputTitle;
    if (!resolvedTitle) {
      const msg = configOutputTitle ? "create_check_run: title resolved to empty after sanitization" : "create_check_run requires a non-empty 'title' field (or config output.title fallback)";
      core.error(msg);
      return { success: false, error: msg };
    }

    // Resolve summary: agent value (sanitized + truncated) > config fallback > error
    const rawSummary = (message.summary || "").trim();
    const resolvedSummary = rawSummary ? sanitizeContent(rawSummary, MAX_CONTENT_LENGTH) : configOutputSummary;
    if (!resolvedSummary) {
      const msg = configOutputSummary ? "create_check_run: summary resolved to empty after sanitization" : "create_check_run requires a non-empty 'summary' field (or config output.summary fallback)";
      core.error(msg);
      return { success: false, error: msg };
    }

    // Sanitize optional text field
    const rawText = (message.text || "").trim();
    const resolvedText = rawText ? sanitizeContent(rawText, MAX_CONTENT_LENGTH) : "";

    const owner = context.repo.owner;
    const repo = context.repo.repo;
    let headSha = "";
    /** @type {any} */
    let resolvedPrNumber = null;

    if (!isStaged && process.env.GH_AW_PULL_REQUEST_FLOATING_HEAD === "true" && (checkRunTarget || context.payload?.pull_request)) {
      core.debug("create_check_run: revision_unavailable reason=floating_head_checkout");
      const msg = "create_check_run: cannot bind a check run to the analyzed revision with pull-request-floating-head enabled";
      core.error(msg);
      return { success: false, error: msg };
    }

    if (checkRunTarget) {
      const targetResult = resolveTarget({
        targetConfig: checkRunTarget,
        item: message,
        context,
        itemType: HANDLER_TYPE,
        supportsPR: false,
        supportsIssue: false,
      });
      if (!targetResult.success) {
        core.debug(`create_check_run: target_resolution outcome=${targetResult.shouldFail ? "failed" : "skipped"}`);
        if (targetResult.shouldFail) {
          core.error("create_check_run: target resolution failed");
        } else {
          core.info("create_check_run: target resolution skipped");
        }
        return {
          success: false,
          error: targetResult.error,
          skipped: !targetResult.shouldFail,
        };
      }

      resolvedPrNumber = targetResult.number;

      // Fetch the PR to validate it; use event revision evidence for a triggering PR.
      if (!isStaged) {
        try {
          const { data: pullRequest } = await withRetry(
            () =>
              githubClient.rest.pulls.get({
                owner,
                repo,
                pull_number: resolvedPrNumber,
              }),
            RATE_LIMIT_RETRY_CONFIG
          );
          const currentHeadSha = pullRequest?.head?.sha || "";
          if (!currentHeadSha) {
            core.debug("create_check_run: revision_unavailable reason=pr_head_not_available");
            const msg = "create_check_run: pull request has no head SHA";
            core.error(msg);
            return { success: false, error: msg };
          }
          const eventPr = context.payload?.pull_request;
          const workflowRun = context.eventName === "workflow_run" ? context.payload?.workflow_run : null;
          const runPrs = workflowRun?.pull_requests;
          if (context.eventName === "workflow_run" && (!Array.isArray(runPrs) || !runPrs.some(pr => Number.isSafeInteger(pr?.number) && pr.number > 0))) {
            core.debug("create_check_run: revision_unavailable reason=workflow_run_pr_association_missing");
            const msg = "create_check_run: workflow_run has no trusted pull request association";
            core.error(msg);
            return { success: false, error: msg };
          }
          const isEventPr = eventPr?.number != null && Number(eventPr.number) === Number(resolvedPrNumber);
          const isRunPr = Array.isArray(runPrs) && runPrs.some(pr => pr?.number != null && Number(pr.number) === Number(resolvedPrNumber));
          if (isEventPr || isRunPr) {
            if (isRunPr && !isEventPr) {
              headSha = workflowRun?.head_sha || "";
            } else if (context.eventName === "pull_request_review") {
              headSha = context.payload?.review?.commit_id || "";
            } else if (context.eventName === "pull_request_review_comment") {
              headSha = context.payload?.comment?.commit_id || "";
            } else {
              headSha = eventPr?.head?.sha || "";
            }
            if (!headSha) {
              core.debug("create_check_run: revision_unavailable reason=trigger_pr_head_not_captured");
              const msg = "create_check_run: triggering pull request has no captured head SHA";
              core.error(msg);
              return { success: false, error: msg };
            }
            const revisionSource =
              isRunPr && !isEventPr
                ? "captured_workflow_run_head"
                : context.eventName === "pull_request_review"
                  ? "captured_review_commit"
                  : context.eventName === "pull_request_review_comment"
                    ? "captured_review_comment_commit"
                    : "captured_pull_request_head";
            core.debug(`create_check_run: revision_source=${revisionSource}`);
          } else {
            headSha = currentHeadSha;
            core.debug("create_check_run: revision_source=live_pull_request_head");
          }
        } catch (error) {
          const errorMessage = getErrorMessage(error);
          const msg = `Failed to resolve pull request for create_check_run: ${errorMessage}`;
          core.debug("create_check_run: revision_unavailable reason=pr_validation_failed");
          core.error("Failed to resolve pull request for create_check_run");
          return { success: false, error: msg };
        }
      }
    } else {
      // For pull_request events, GITHUB_SHA is the ephemeral merge commit SHA which is
      // not visible in the PR checks UI or the GitHub mobile app. Use the actual PR head
      // SHA from the event payload instead so the check run appears on the PR.
      const prHeadSha = context.payload?.pull_request?.head?.sha;
      headSha = prHeadSha || process.env.GITHUB_SHA || context.sha;
      if (prHeadSha) {
        core.debug("create_check_run: revision_source=captured_pull_request_head");
      } else if (process.env.GITHUB_SHA) {
        core.debug("create_check_run: revision_source=github_sha");
      } else {
        core.debug("create_check_run: revision_source=workflow_context_sha");
      }
    }

    // In staged mode, preview without making live API calls to create the actual check run.
    // Include the resolved PR number in the preview when targeting a specific PR.
    if (isStaged) {
      const prSuffix = resolvedPrNumber != null ? ` targeting PR #${resolvedPrNumber}` : "";
      logStagedPreviewInfo(`Would create check run "${defaultName}"${prSuffix} with conclusion=${conclusion}, title="${resolvedTitle}"`);
      processedCount++;
      return {
        success: true,
        staged: true,
        previewInfo: {
          name: defaultName,
          conclusion,
          title: resolvedTitle,
        },
      };
    }

    if (!headSha) {
      const msg = "create_check_run: cannot determine commit SHA for check run";
      core.error(msg);
      return { success: false, error: msg };
    }

    const checkRunName = defaultName;

    core.info(`Creating check run (conclusion=${conclusion})`);

    try {
      const output = {
        title: resolvedTitle,
        summary: resolvedSummary,
        ...(resolvedText ? { text: resolvedText } : {}),
      };

      const response = await withRetry(
        () =>
          githubClient.rest.checks.create({
            owner,
            repo,
            name: checkRunName,
            head_sha: headSha,
            status: "completed",
            conclusion,
            completed_at: new Date().toISOString(),
            output,
          }),
        RATE_LIMIT_RETRY_CONFIG
      );

      const checkRunId = response.data.id;
      const checkRunUrl = response.data.html_url;

      core.info("Check run created successfully");
      processedCount++;

      return {
        success: true,
        check_run_id: checkRunId,
        check_run_url: checkRunUrl,
        conclusion,
        name: checkRunName,
      };
    } catch (error) {
      const errorMessage = getErrorMessage(error);
      core.debug("create_check_run: publication_failed reason=github_api_error");
      core.error("Failed to create check run");
      return {
        success: false,
        error: errorMessage,
      };
    }
  };
}

module.exports = { main };
