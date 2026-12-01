// @ts-check
/// <reference types="@actions/github-script" />

const { getErrorMessage } = require("./error_helpers.cjs");
const { ERR_API, ERR_VALIDATION } = require("./error_codes.cjs");
const { withRetry, RATE_LIMIT_RETRY_CONFIG } = require("./error_recovery.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { getClosedSteeringIssueTitle } = require("./steering_issue_title.cjs");
const fs = require("node:fs");
const path = require("node:path");
const { readJsonlFile } = require("./jsonl_helpers.cjs");
const { CREATE_ITEM_TYPES } = require("./safe_output_manifest.cjs");
const { canonicalSafeOutputUrl, projectSafeOutputData } = require("./safe_output_execution.cjs");
const { TMP_GH_AW_PATH } = require("./constants.cjs");

const COMMENT_AND_REVIEW_TYPES = new Set(["add_comment", "create_pull_request_review_comment", "submit_pull_request_review", "reply_to_pull_request_review_comment"]);

/**
 * Read only the executor's applied-item manifests, never the agent's requests.
 * @param {string} root
 * @param {Record<string, any>} [pullRequestFallback]
 * @returns {import("./report_ast.cjs").ReportBlock[][]}
 */
function createdItemList(root, pullRequestFallback) {
  const manifests = [path.join(root, "safe-output-items.jsonl")];
  try {
    for (const entry of fs.readdirSync(path.join(root, "claims"), { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      if (entry.isDirectory()) manifests.push(path.join(root, "claims", entry.name, "safe-output-items.jsonl"));
    }
  } catch (error) {
    if (!(error && typeof error === "object" && "code" in error && error.code === "ENOENT")) core.warning(`Unable to read safe-output claim manifests: ${getErrorMessage(error)}`);
  }
  const seen = new Set();
  /** @type {import("./report_ast.cjs").ReportBlock[][]} */
  const items = [];
  const appendItem = item => {
    if (!item || item.status !== "success" || item.staged === true || !CREATE_ITEM_TYPES.has(item.type)) return;
    const url = canonicalSafeOutputUrl(item.url);
    if (item.url != null && item.url !== "" && !url) return;
    const identity = projectSafeOutputData(item);
    const number = identity.number > 0 ? `#${identity.number}` : "";
    const itemId = typeof item.id === "string" && /^[A-Za-z0-9_:-]{1,200}$/.test(item.id) ? item.id : Number.isSafeInteger(item.id) && item.id > 0 ? String(item.id) : "";
    const isCommentOrReview = COMMENT_AND_REVIEW_TYPES.has(item.type);
    const identifier = isCommentOrReview ? itemId || identity.identifier || number : identity.identifier || number || itemId;
    if (!url && !identifier) return;
    const stableIdentity = isCommentOrReview ? itemId || identity.identifier : identity.identifier || number || itemId;
    const identityKey = stableIdentity ? `identity:${item.type}:${identity.provider || ""}:${identity.repo || ""}:${stableIdentity}` : undefined;
    const dedupeKeys = isCommentOrReview && identityKey ? [identityKey] : url ? [`url:${url}`, ...(item.type === "create_pull_request" && identityKey ? [identityKey] : [])] : [identityKey].filter(Boolean);
    if (dedupeKeys.some(key => seen.has(key))) return;
    for (const key of dedupeKeys) seen.add(key);
    const kind = item.type.replace(/^(?:create_|add_|submit_|reply_to_|autofix_)/, "").replaceAll("_", " ");
    /** @type {import("./report_ast.cjs").ReportInline[]} */
    const children = [{ type: "text", value: `${kind}: `, agentTainted: false }];
    if (url) children.push({ type: "link", url, agentTainted: false, children: [{ type: "text", value: url, agentTainted: false }] });
    else children.push({ type: "text", value: `${identity.repo ? `${identity.repo} ` : ""}${identifier} (URL unavailable)`, agentTainted: false });
    items.push([
      {
        type: "paragraph",
        agentTainted: false,
        children,
      },
    ]);
  };
  for (const manifest of manifests) {
    try {
      for (const item of readJsonlFile(manifest, { onError: (_error, line) => core.warning(`Ignoring malformed safe-output manifest entry at line ${line}`) })) {
        appendItem(item);
      }
    } catch (error) {
      if (!(error && typeof error === "object" && "code" in error && error.code === "ENOENT")) core.warning(`Unable to read safe-output items manifest: ${getErrorMessage(error)}`);
    }
  }
  if (pullRequestFallback) appendItem(pullRequestFallback);
  return items;
}

/**
 * @param {string} root
 * @param {Record<string, any>} [pullRequestFallback]
 * @returns {import("./report_ast.cjs").Report}
 */
function buildCompletionReport(root, pullRequestFallback) {
  const items = createdItemList(root, pullRequestFallback);
  /** @type {import("./report_ast.cjs").Report} */
  const report = {
    type: "report",
    title: "Workflow completed",
    agentTainted: false,
    children: [{ type: "paragraph", agentTainted: false, children: [{ type: "text", value: "The workflow completed successfully.", agentTainted: false }] }],
  };
  if (items.length) {
    report.children.push({ type: "heading", level: 2, agentTainted: false, children: [{ type: "text", value: "Safe-output items", agentTainted: false }] }, { type: "list", ordered: false, agentTainted: false, items });
  }
  return report;
}

/**
 * Split the tree, not rendered Markdown, so every recorded item survives the
 * comment size limit and every published comment has one complete render.
 * @param {import("./report_ast.cjs").Report} report
 * @returns {string[]}
 */
function renderCompletionComments(report) {
  try {
    return [renderSizedReport(report).body];
  } catch (error) {
    const list = report.children.find(block => block.type === "list");
    if (!getErrorMessage(error).includes("Report body exceeds maximum length") || list?.type !== "list" || list.items.length < 2) throw error;
    const middle = Math.ceil(list.items.length / 2);
    return [list.items.slice(0, middle), list.items.slice(middle)].flatMap(items => renderCompletionComments({ ...report, children: report.children.map(block => (block === list ? { ...list, items } : block)) }));
  }
}

async function main() {
  const issueNumber = Number.parseInt(process.env.GH_AW_STEERING_ISSUE_NUMBER || "", 10);
  if (!Number.isFinite(issueNumber) || !Number.isSafeInteger(issueNumber) || issueNumber <= 0) {
    core.info("No steering issue to complete");
    return;
  }

  const failureIssueNumber = Number.parseInt(process.env.GH_AW_FAILURE_ISSUE_NUMBER || "", 10);
  if (Number.isFinite(failureIssueNumber) && failureIssueNumber === issueNumber) {
    core.info(`Keeping steering issue #${issueNumber} open as the agent failure issue`);
    return;
  }

  let needs;
  try {
    needs = JSON.parse(process.env.GH_AW_NEEDS || "{}");
    if (!needs || typeof needs !== "object" || Array.isArray(needs)) needs = {};
  } catch (error) {
    core.warning(`Unable to parse downstream job results: ${getErrorMessage(error)}`);
    needs = {};
  }
  const results = Object.values(needs)
    .map(value => value?.result)
    .filter(Boolean);
  if (results.includes("failure") || results.includes("cancelled")) {
    core.info(`Keeping steering issue #${issueNumber} open because the workflow did not complete successfully`);
    return;
  }

  try {
    const issueParams = { ...context.repo, issue_number: issueNumber };
    let commented = false;
    let commentFailed = false;
    await withRetry(
      async () => {
        let { data: issue } = await github.rest.issues.get(issueParams);
        if (issue.state !== "open" || issue.pull_request) {
          throw new Error(`${ERR_VALIDATION}: Target is not an open issue`);
        }
        if (!commented) {
          commented = true;
          try {
            const pullRequestNumber = Number(process.env.GH_AW_CREATED_PR_NUMBER || "");
            const pullRequestUrl = canonicalSafeOutputUrl(process.env.GH_AW_CREATED_PR_URL);
            const hasPullRequestNumber = Number.isFinite(pullRequestNumber) && Number.isSafeInteger(pullRequestNumber) && pullRequestNumber > 0;
            const pullRequestFallback = {
              type: "create_pull_request",
              status: "success",
              ...(hasPullRequestNumber ? { number: pullRequestNumber } : {}),
              ...(pullRequestUrl ? { url: pullRequestUrl } : {}),
              repo: `${context.repo.owner}/${context.repo.repo}`,
            };
            const comments = renderCompletionComments(buildCompletionReport(process.env.GH_AW_SAFE_OUTPUTS_DIR || TMP_GH_AW_PATH, pullRequestFallback));
            for (const [index, body] of comments.entries()) {
              await withRetry(() => github.rest.issues.createComment({ ...issueParams, body }), { ...RATE_LIMIT_RETRY_CONFIG, maxRetries: 3 }, `post steering issue completion comment ${index + 1}/${comments.length}`);
            }
          } catch (error) {
            commentFailed = true;
            const message = `${ERR_API}: Failed to publish completion comments on steering issue #${issueNumber}; leaving it open: ${getErrorMessage(error)}`;
            core.warning(message);
            core.setFailed(message);
            return;
          }
          ({ data: issue } = await github.rest.issues.get(issueParams));
          if (issue.state !== "open" || issue.pull_request) {
            throw new Error(`${ERR_VALIDATION}: Target is not an open issue`);
          }
        }
        const title = getClosedSteeringIssueTitle(issue.title, "completed");
        return github.rest.issues.update({
          ...issueParams,
          ...(title === undefined ? {} : { title }),
          state: "closed",
          state_reason: "completed",
        });
      },
      { ...RATE_LIMIT_RETRY_CONFIG, maxRetries: 3 },
      `close steering issue #${issueNumber}`
    );
    if (commentFailed) return;
    core.info(`Closed steering issue #${issueNumber}`);
  } catch (error) {
    core.setFailed(`${ERR_API}: Failed to close steering issue #${issueNumber}: ${getErrorMessage(error)}`);
  }
}

module.exports = { main, buildCompletionReport };
