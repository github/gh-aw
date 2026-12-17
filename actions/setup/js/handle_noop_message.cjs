// @ts-check
/// <reference types="@actions/github-script" />

const { getIssueLabel, getIssueLabelQuery } = require("./issue_label.cjs");
const { createReportIssue } = require("./issue_report.cjs");

const fs = require("fs");
const { getErrorMessage, isCommentLimitError } = require("./error_helpers.cjs");
const { ERR_API, ERR_SYSTEM } = require("./error_codes.cjs");
const { parseReportMarkdown } = require("./report_markdown.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { getPromptPath } = require("./messages_core.cjs");
const { loadAgentOutput, shouldIgnoreTaskCompleteRegistrationReports } = require("./load_agent_output.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { generateHistoryUrl } = require("./generate_history_link.cjs");
const { formatEstimatedAIC } = require("./model_costs.cjs");
const { buildNoopConclusionSummary } = require("./conclusion_summary.cjs");

/**
 * A noop is an agent-reported outcome, not independent completion evidence.
 * @param {string} agentConclusion
 * @param {boolean} [hasIncompleteReport]
 * @param {boolean} [hasNonNoopOutput]
 * @returns {{category: string, description: string}}
 */
function classifyNoopOutcome(agentConclusion, hasIncompleteReport = false, hasNonNoopOutput = false) {
  if (hasIncompleteReport) {
    return {
      category: "incomplete",
      description: "The agent explicitly reported incomplete work. A no-op output does not establish task completion.",
    };
  }
  if (agentConclusion === "failure") {
    return {
      category: "incomplete",
      description: "The agent failed after emitting a no-op output. Task completion is unconfirmed; the no-op does not establish success or a transient failure.",
    };
  }
  if (agentConclusion === "success") {
    if (hasNonNoopOutput) {
      return {
        category: "reported_action",
        description: "The agent completed and reported one or more actions. The no-op output is a completion signal, not a claim that no action was taken.",
      };
    }
    return {
      category: "reported_no_action",
      description: "The agent completed and reported no action. A no-op output alone does not verify that all required work was completed or that publication was possible.",
    };
  }
  return {
    category: "unconfirmed",
    description: "The agent emitted a no-op output, but successful task completion is unconfirmed.",
  };
}

const NOOP_RUNS_ISSUE_TITLE = "[aw] No-Op Runs";

/**
 * Search for or create the parent issue for all agentic workflow no-op runs
 * @returns {Promise<{number: number, node_id: string}>} Parent issue number and node ID
 */
async function ensureAgentRunsIssue() {
  const { owner, repo } = context.repo;
  const parentTitle = NOOP_RUNS_ISSUE_TITLE;

  core.info(`Searching for no-op runs issue: "${parentTitle}"`);

  // Search for existing no-op runs issue
  const searchQuery = `repo:${owner}/${repo} is:issue is:open ${getIssueLabelQuery()} in:title "${parentTitle}"`;

  try {
    const { data } = await github.rest.search.issuesAndPullRequests({
      q: searchQuery,
      sort: "created",
      order: "desc",
      per_page: 1,
    });

    if (data.total_count > 0) {
      const existingIssue = data.items[0];
      core.info(`Found existing no-op runs issue #${existingIssue.number}: ${existingIssue.html_url}`);

      return {
        number: existingIssue.number,
        node_id: existingIssue.node_id,
      };
    }
  } catch (error) {
    throw new Error(`${ERR_API}: Failed to search for existing no-op runs issue: ${getErrorMessage(error)}`, { cause: error });
  }

  core.info(`No no-op runs issue found, creating one`);
  return createAgentRunsIssue();
}

/**
 * Find another open no-op runs issue (for example one created by a concurrent rotation).
 * Uses the issues list API rather than search to avoid search index lag.
 * @param {number} excludeNumber - Issue number of the full tracker to skip
 * @returns {Promise<{number: number, node_id: string} | null>} Newest matching open issue, or null
 */
async function findReplacementAgentRunsIssue(excludeNumber) {
  const { owner, repo } = context.repo;
  const { data } = await github.rest.issues.listForRepo({
    owner,
    repo,
    labels: getIssueLabel(),
    state: "open",
    sort: "created",
    direction: "desc",
    per_page: 100,
  });
  const existing = data.find(issue => !issue.pull_request && issue.number !== excludeNumber && issue.title === NOOP_RUNS_ISSUE_TITLE);
  if (!existing) {
    return null;
  }
  core.info(`Found replacement no-op runs issue #${existing.number}: ${existing.html_url}`);
  return { number: existing.number, node_id: existing.node_id };
}

/**
 * Create a new parent issue for agentic workflow no-op runs
 * @returns {Promise<{number: number, node_id: string}>} Parent issue number and node ID
 */
async function createAgentRunsIssue() {
  const { owner, repo } = context.repo;
  const parentTitle = NOOP_RUNS_ISSUE_TITLE;
  const parentLabel = getIssueLabel();

  // Load template from file
  const templatePath = getPromptPath("noop_runs_issue.md");
  let parentBodyContent;
  try {
    parentBodyContent = fs.readFileSync(templatePath, "utf8");
  } catch (err) {
    throw new Error(`${ERR_SYSTEM}: Failed to read file ${templatePath}: ${getErrorMessage(err)}`, { cause: err });
  }

  const { data: newIssue } = await createReportIssue(
    github,
    {
      owner,
      repo,
      title: parentTitle,
      labels: [parentLabel],
    },
    {
      type: "report",
      title: parentTitle,
      agentTainted: false,
      children: [
        ...parseReportMarkdown(parentBodyContent, { agentTainted: false, allowMetadata: true }),
        {
          type: "expiration",
          expiresAt: new Date(Date.now() + 24 * 30 * 60 * 60 * 1000).toISOString(),
          agentTainted: false,
        },
      ],
    }
  );

  core.info(`✓ Created no-op runs issue #${newIssue.number}: ${newIssue.html_url}`);
  return {
    number: newIssue.number,
    node_id: newIssue.node_id,
  };
}

/**
 * Parse a raw AIC environment variable value and return it as a positive number.
 * Returns undefined when the value is absent, non-numeric, or non-positive.
 * @param {string|undefined} raw
 * @returns {number|undefined}
 */
function parsePositiveAIC(raw) {
  const parsed = raw ? Number.parseFloat(raw) : NaN;
  return Number.isFinite(parsed) && parsed > 0 ? parsed : undefined;
}

/**
 * @param {string} label
 * @param {number|undefined} value
 * @param {string|undefined} [modelAlias]
 * @returns {string}
 */
function buildAICEntry(label, value, modelAlias) {
  const formatted = typeof value === "number" ? formatEstimatedAIC(value) : "";
  const prefix = [formatted ? label : "", modelAlias].filter(Boolean).join(" ");
  if (!formatted) {
    return prefix ? ` · ${prefix}` : "";
  }
  return ` · ${prefix ? `${prefix}${modelAlias ? " · " : " "}` : ""}${formatted} AIC`;
}

function buildAICSuffix() {
  const agentAIC = parsePositiveAIC(process.env.GH_AW_AIC);
  const detectionAIC = parsePositiveAIC(process.env.GH_AW_THREAT_DETECTION_AIC);
  const evalsAIC = parsePositiveAIC(process.env.GH_AW_EVALS_AIC);
  const modelAttribution = require("./model_attribution.cjs");
  const attribution = modelAttribution.resolveEffectiveModel();
  const modelName = modelAttribution.getEffectiveModelLabel(undefined, undefined, undefined, { format: "full" });
  const hasModelEvidence = attribution.hasModelEvidence;
  const agentModelIdentifier = [process.env.GH_AW_ENGINE_ID, modelName].filter(Boolean).join(" · ");
  const agentSuffix = buildAICEntry("", agentAIC, hasModelEvidence || typeof agentAIC === "number" ? agentModelIdentifier : undefined);
  const detectionSuffix = buildAICEntry("⌖", detectionAIC);
  const evalsSuffix = buildAICEntry("◇", evalsAIC);
  return `${agentSuffix}${detectionSuffix}${evalsSuffix}`;
}

/**
 * Build the ambient context suffix string for use in comment footers.
 * Returns a string like " · ⊞ 1.2K" or "" when not available.
 * @returns {string}
 */
function buildAmbientContextSuffix() {
  const raw = process.env.GH_AW_AMBIENT_CONTEXT;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  if (!Number.isFinite(parsed) || parsed <= 0) {
    return "";
  }
  // Format compact integer values: e.g. 1200 → "1.2K"
  const formatted = parsed >= 1000 ? `${(parsed / 1000).toFixed(1)}K` : String(parsed);
  return ` · ⊞ ${formatted}`;
}

/**
 * Build a history link for use in comment footers.
 * @returns {import("./report_ast.cjs").ReportInline[]}
 */
function buildHistoryLink() {
  const workflowId = process.env.GH_AW_WORKFLOW_ID || "";
  if (!workflowId) {
    return [];
  }
  const { owner, repo } = context.repo;
  const historyUrl = generateHistoryUrl({
    owner,
    repo,
    itemType: "comment",
    workflowId,
    serverUrl: context.serverUrl,
  });
  return historyUrl
    ? [
        { type: "text", value: " · ", agentTainted: false },
        { type: "link", url: historyUrl, children: [{ type: "text", value: "history", agentTainted: false }], agentTainted: false },
      ]
    : [];
}

/**
 * Parse the shared no-op report once for the footer-free completion summary
 * and the attributed tracker comment.
 * @param {string} workflowName
 * @param {string} agentConclusion
 * @param {string} runUrl
 * @param {boolean} hasIncompleteReport
 * @param {boolean} hasNonNoopOutput
 * @returns {{commentReport: import("./report_ast.cjs").Report, issueReport: import("./report_ast.cjs").Report}}
 */
function buildNoopCommentReports(workflowName, agentConclusion, runUrl, hasIncompleteReport, hasNonNoopOutput) {
  const outcome = classifyNoopOutcome(agentConclusion, hasIncompleteReport, hasNonNoopOutput);
  const commentTemplatePath = getPromptPath("noop_comment.md");
  const footer = parseReportMarkdown("> Generated from [{workflow_name}]({run_url}){aic_suffix}{ambient_context_suffix}{history_link}", {
    context: {
      workflow_name: workflowName,
      run_url: runUrl,
      aic_suffix: buildAICSuffix(),
      ambient_context_suffix: buildAmbientContextSuffix(),
      history_link: { type: "inline_slot", children: buildHistoryLink() },
    },
    agentTainted: false,
  });
  const children = parseReportMarkdown(fs.readFileSync(commentTemplatePath, "utf8"), {
    context: {
      workflow_name: workflowName,
      category: outcome.category,
      description: outcome.description,
    },
    minimumHeadingLevel: 2,
    agentTainted: false,
  });
  /** @type {import("./report_ast.cjs").Report} */
  const report = { type: "report", title: "No-op run", children, agentTainted: false };
  return {
    commentReport: report,
    issueReport: { ...report, children: [...children, ...footer] },
  };
}

/**
 * Process no-op safe outputs and optionally post to the no-op runs issue.
 * This merged step replaces the separate "Process no-op messages" + "Handle No-Op Message"
 * steps, eliminating the cross-step output dependency on GH_AW_NOOP_MESSAGE.
 *
 * Behaviour:
 * 1. Load noop items directly from the agent output artifact.
 * 2. In staged mode: write a summary preview and exit without posting.
 * 3. Otherwise: write a summary, set the `noop_message` step output, then post to the
 *    "[aw] No-Op Runs" tracking issue when the agent produced only noop outputs.
 */
async function main() {
  try {
    // --- Load and filter noop items from agent output ---
    const result = loadAgentOutput();
    if (!result.success) {
      core.info("Could not load agent output, skipping");
      return;
    }

    const maxCount = Number(process.env.GH_AW_NOOP_MAX || "0");
    if (!Number.isFinite(maxCount) || !Number.isSafeInteger(maxCount) || maxCount < 0) {
      throw new Error(`${ERR_SYSTEM}: GH_AW_NOOP_MAX must be a non-negative integer`);
    }
    const limitedMaxCount = maxCount;
    const allNoopItems = (result.items || []).filter(/** @param {any} item */ item => item.type === "noop");
    const noopItems = limitedMaxCount > 0 ? allNoopItems.slice(0, limitedMaxCount) : allNoopItems;
    const nonNoopItems = result.items.filter(/** @param {any} item */ ({ type }) => type !== "noop" && type !== "request_continuation");

    if (noopItems.length === 0) {
      core.info("No noop items found in agent output");
      return;
    }

    core.info(`Found ${noopItems.length} noop item(s)`);
    const noopMessage = noopItems[0].message;

    // --- Staged mode: preview only, do not post ---
    if (isStagedMode()) {
      const summaryContent = buildNoopConclusionSummary(
        noopItems.map(item => item.message),
        { runUrl: process.env.GH_AW_RUN_URL, staged: true }
      );
      await core.summary.addRaw(summaryContent).write();
      core.info("📝 No-op message preview written to step summary");
      return;
    }

    // --- Write step summary ---
    const summaryContent = buildNoopConclusionSummary(
      noopItems.map(item => item.message),
      { runUrl: process.env.GH_AW_RUN_URL }
    );
    await core.summary.addRaw(summaryContent).write();

    // Export for downstream steps/jobs
    core.setOutput("noop_message", noopMessage);
    core.info(`Successfully processed ${noopItems.length} noop message(s)`);

    // --- Post to no-op runs issue ---
    const workflowName = process.env.GH_AW_WORKFLOW_NAME || "unknown";
    const runUrl = process.env.GH_AW_RUN_URL || "";
    const agentConclusion = process.env.GH_AW_AGENT_CONCLUSION || "";
    const hasIncompleteReport = result.items.some(/** @param {any} item */ item => item.type === "report_incomplete") && !shouldIgnoreTaskCompleteRegistrationReports(result.items);
    const hasNonNoopOutput = nonNoopItems.length > 0;
    const reportAsIssue = process.env.GH_AW_NOOP_REPORT_AS_ISSUE !== "false"; // Default to true

    // Completion comments add their own attribution footer.
    let commentBody = "";
    let issueBody = "";
    try {
      const { commentReport, issueReport } = buildNoopCommentReports(workflowName, agentConclusion, runUrl, hasIncompleteReport, hasNonNoopOutput);
      commentBody = renderSizedReport(commentReport, 65000).body;
      core.setOutput("noop_comment_body", commentBody);
      issueBody = renderSizedReport(issueReport, 65000).body;
    } catch (error) {
      core.warning(`Could not render no-op comment body: ${getErrorMessage(error)}`);
    }

    core.info(`Workflow name: ${workflowName}`);
    core.info(`Run URL: ${runUrl}`);
    core.info(`No-op outcome: ${classifyNoopOutcome(agentConclusion, hasIncompleteReport, hasNonNoopOutput).category}`);
    core.info(`Report as issue: ${reportAsIssue}`);

    if (!reportAsIssue) {
      core.info("report-as-issue is disabled (set to false), skipping no-op message posting to issue");
      return;
    }

    // Only post to "agent runs" issue if:
    // 1. The agent succeeded (agentConclusion === "success"), OR
    // 2. The agent failed but produced only noop outputs; report it as incomplete.
    //    Skipped/cancelled runs
    //    and other non-success/non-failure conclusions are always skipped.
    if (agentConclusion !== "success" && agentConclusion !== "failure") {
      core.info("Agent did not succeed or fail, skipping no-op message posting");
      return;
    }

    // Skip posting when there are non-noop outputs (agent did real work)
    if (nonNoopItems.length > 0) {
      core.info(`Found ${nonNoopItems.length} non-noop output(s), skipping no-op message posting`);
      return;
    }

    if (agentConclusion === "failure") {
      core.info("Agent failed with only noop outputs - reporting incomplete outcome");
    } else {
      core.info("Agent succeeded with only noop outputs - posting to no-op runs issue");
    }

    const { owner, repo } = context.repo;

    // Ensure no-op runs issue exists
    let noopRunsIssue;
    try {
      noopRunsIssue = await ensureAgentRunsIssue();
    } catch (error) {
      core.warning(`Could not create no-op runs issue: ${getErrorMessage(error)}`);
      // Don't fail the workflow if we can't create the issue
      return;
    }

    // Reuse the comment body rendered above; it is empty only when rendering failed.
    if (!commentBody) {
      core.warning("No-op comment body is unavailable, skipping no-op message posting");
      return;
    }
    if (!issueBody) return;

    try {
      try {
        await github.rest.issues.createComment({
          owner,
          repo,
          issue_number: noopRunsIssue.number,
          body: issueBody,
        });
      } catch (error) {
        if (!isCommentLimitError(error)) {
          throw error;
        }
        // The tracking issue is full; GitHub rejects every further comment, so roll over to a fresh issue.
        // Record the comment on the replacement before closing the full issue so a failed rollover is retried next run.
        const fullIssueNumber = noopRunsIssue.number;
        core.info(`No-op runs issue #${fullIssueNumber} reached the comment limit, rotating to a new issue`);
        noopRunsIssue = (await findReplacementAgentRunsIssue(fullIssueNumber)) || (await createAgentRunsIssue());
        await github.rest.issues.createComment({
          owner,
          repo,
          issue_number: noopRunsIssue.number,
          body: issueBody,
        });
        try {
          await github.rest.issues.update({
            owner,
            repo,
            issue_number: fullIssueNumber,
            state: "closed",
            state_reason: "completed",
          });
        } catch (closeError) {
          core.warning(`Failed to close full no-op runs issue #${fullIssueNumber}: ${getErrorMessage(closeError)}`);
        }
      }

      core.info(`✓ Posted no-op message to no-op runs issue #${noopRunsIssue.number}`);
    } catch (error) {
      core.warning(`Failed to post comment to no-op runs issue: ${getErrorMessage(error)}`);
      // Don't fail the workflow
    }
  } catch (error) {
    core.warning(`Error in handle_noop_message: ${getErrorMessage(error)}`);
    // Don't fail the workflow
  }
}

module.exports = { main, ensureAgentRunsIssue, createAgentRunsIssue, classifyNoopOutcome };
