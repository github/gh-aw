// @ts-check
/// <reference types="@actions/github-script" />

const { createReportIssue } = require("./issue_report.cjs");
const fs = require("node:fs");
const { parseReportMarkdown } = require("./report_markdown.cjs");
const { getPromptPath } = require("./messages_core.cjs");
const { buildGeneratedFooterBlocks } = require("./markdown_body_helpers.cjs");
const { sanitizeTitle } = require("./sanitize_title.cjs");
const { buildWorkflowRunUrl } = require("./workflow_metadata_helpers.cjs");
const { buildWipSteeringIssueTitle, MAX_STEERING_WORKFLOW_NAME_LENGTH } = require("./steering_issue_title.cjs");

async function main() {
  const workflowName = process.env.GH_AW_WORKFLOW_NAME || context.workflow || "Agentic workflow";
  const runUrl = buildWorkflowRunUrl(context, context.repo);
  const title = buildWipSteeringIssueTitle(sanitizeTitle(workflowName, "", MAX_STEERING_WORKFLOW_NAME_LENGTH));
  const steeringBody = parseReportMarkdown(fs.readFileSync(getPromptPath("steering_issue_body.md"), "utf8"), {
    context: {
      run_url: runUrl,
      workflow_name: workflowName,
    },
    minimumHeadingLevel: 2,
    agentTainted: false,
  });
  const footer = buildGeneratedFooterBlocks({
    workflowName,
    runUrl,
    workflowSource: process.env.GH_AW_WORKFLOW_SOURCE || "",
    workflowSourceURL: process.env.GH_AW_WORKFLOW_SOURCE_URL || "",
    triggeringIssueNumber: context.payload?.issue?.number,
    triggeringPRNumber: context.payload?.pull_request?.number,
    triggeringDiscussionNumber: context.payload?.discussion?.number,
  });
  const { data: issue } = await createReportIssue(
    github,
    {
      owner: context.repo.owner,
      repo: context.repo.repo,
      title,
    },
    { type: "report", title, children: [...steeringBody, ...footer], agentTainted: false }
  );

  core.setOutput("issue_number", issue.number);
  core.setOutput("issue_url", issue.html_url);
}

module.exports = { main };
