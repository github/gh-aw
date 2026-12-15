// @ts-check
"use strict";

const { buildIssueReport, createReportIssue, renderIssueParameters } = require("./issue_report.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { MAX_COMMENT_LENGTH } = require("./comment_limit_helpers.cjs");
const { expectedGitHubHost } = require("./work_queue_host.cjs");
const { appendReportExecutionProvenance } = require("./execution_provenance.cjs");
const { PLANNING_STATUS_HEADERS, isDraftIssueStatusName, listPlanningStatuses } = require("./planning_status.cjs");

// Comment-marker idempotence only inspects the most recent comments of an Issue.
const RECENT_COMMENTS = 30;
// Open labelled Issues inspected per projection (orphan sweep and lost-link recovery).
const LABELLED_PAGES = 3;
const PAGE_SIZE = 100;

/** @param {any} githubClient @param {{owner: string, repo: string}} repo */
async function repositoryId(githubClient, repo) {
  const { data } = await githubClient.rest.repos.get(repo);
  return String(data.id);
}

/**
 * Numeric account id of the token's principal, which authors every projector write
 * (GraphQL `viewer`: REST `GET /user` rejects installation tokens).
 * @param {any} githubClient
 * @returns {Promise<string>}
 */
async function writerId(githubClient) {
  const id = (await githubClient.graphql("query { viewer { databaseId } }"))?.viewer?.databaseId;
  if (!Number.isSafeInteger(id) || id <= 0) throw new Error("projector identity is unverified");
  return String(id);
}

/**
 * Queue resource for a REST Issue.
 * @param {{id: number|string, number: number|string}} issue
 * @param {string} repository owner/repo
 * @param {string} repoId native repository id
 */
function issueResource(issue, repository, repoId) {
  return { kind: "issue", host: expectedGitHubHost(), repository, repository_id: String(repoId), resource_id: String(issue.id), number: String(issue.number) };
}

/** @param {any} githubClient @param {{owner: string, repo: string}} repo @param {{title: string, body: import("./report_ast.cjs").ReportBlock[], labels: string[], workflowName: string}} issue */
async function createIssue(githubClient, repo, { title, body, labels, workflowName }) {
  const report = appendReportExecutionProvenance(buildIssueReport(title, body, { agentTainted: false }), workflowName, "");
  const { data } = await createReportIssue(githubClient, { ...repo, title, labels }, report);
  return data;
}

/**
 * Rewrite a projector-authored Issue (title and report body, optionally its state).
 * @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number
 * @param {{title: string, body: import("./report_ast.cjs").ReportBlock[], state?: "open" | "closed", stateReason?: "completed" | "not_planned", workflowName: string}} issue
 */
async function updateIssue(githubClient, repo, number, { title, body, state, stateReason, workflowName }) {
  const report = appendReportExecutionProvenance(buildIssueReport(title, body, { agentTainted: false }), workflowName, "");
  const rendered = renderIssueParameters({ ...repo, title }, report);
  const { data } = await githubClient.rest.issues.update({ ...repo, issue_number: number, title: rendered.title, body: rendered.body, ...(state ? { state } : {}), ...(stateReason ? { state_reason: stateReason } : {}) });
  return data;
}

/**
 * Create (number undefined) or rewrite a pool's board Issue. The rendered view (kanban table,
 * exactly as `gh aw work-queue graph` prints it) is imported into the report
 * AST like any Issue Markdown; it round-trips unchanged because it is ASCII labels, hex
 * identities, integers and closed enums by construction.
 * @param {any} githubClient @param {{owner: string, repo: string}} repo
 * @param {{number?: number, title: string, view: string, tail: import("./report_ast.cjs").ReportBlock[], labels: string[], workflowName: string}} board
 */
async function writeBoard(githubClient, repo, { number, title, view, tail, labels, workflowName }) {
  const imported = buildIssueReport(title, view, { agentTainted: false });
  const report = appendReportExecutionProvenance({ ...imported, children: [...imported.children, ...tail] }, workflowName, "");
  if (number === undefined) return (await createReportIssue(githubClient, { ...repo, title, labels }, report)).data;
  const rendered = renderIssueParameters({ ...repo, title }, report);
  const { data } = await githubClient.rest.issues.update({ ...repo, issue_number: number, title: rendered.title, body: rendered.body });
  return data;
}

/** @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number @param {import("./report_ast.cjs").ReportBlock[]} children @param {string} workflowName */
async function addComment(githubClient, repo, number, children, workflowName) {
  const report = appendReportExecutionProvenance({ type: "report", title: "Work queue status", children }, workflowName, "");
  const { body } = renderSizedReport(report, MAX_COMMENT_LENGTH);
  const { data } = await githubClient.rest.issues.createComment({ ...repo, issue_number: number, body });
  return data;
}

/** @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number @param {"completed" | "not_planned"} [reason] */
async function closeIssue(githubClient, repo, number, reason = undefined) {
  await githubClient.rest.issues.update({ ...repo, issue_number: number, state: "closed", ...(reason ? { state_reason: reason } : {}) });
}

/** @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number @param {string[]} labels */
async function addLabels(githubClient, repo, number, labels) {
  await githubClient.rest.issues.addLabels({ ...repo, issue_number: number, labels });
}

/**
 * Status name per category (the first non-Draft status in display order) of a repository with issue statuses.
 * @param {any} githubClient @param {{owner: string, repo: string}} repo
 * @returns {Promise<Map<string, string>>}
 */
async function statusNames(githubClient, repo) {
  const names = new Map();
  for (const status of await listPlanningStatuses(githubClient, repo.owner, repo.repo)) {
    if (typeof status?.name === "string" && !isDraftIssueStatusName(status.name) && typeof status.category === "string" && !names.has(status.category)) names.set(status.category, status.name);
  }
  return names;
}

/** Set the native status of an Issue by name. @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number @param {string} name */
async function setIssueStatus(githubClient, repo, number, name) {
  const { data } = await githubClient.request("PATCH /repos/{owner}/{repo}/issues/{issue_number}", { ...repo, issue_number: number, headers: PLANNING_STATUS_HEADERS, status: name });
  return data;
}

/** @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number */
async function getIssue(githubClient, repo, number) {
  const { data } = await githubClient.rest.issues.get({ ...repo, issue_number: number });
  return data;
}

/**
 * The last RECENT_COMMENTS comments `{id, body, author}` of an Issue with `total` comments;
 * `author` is the commenter's numeric account id ("" when absent).
 * @param {any} githubClient @param {{owner: string, repo: string}} repo @param {number} number @param {number} total
 * @returns {Promise<Array<{id: string, body: string, author: string}>>}
 */
async function recentComments(githubClient, repo, number, total) {
  if (!total) return [];
  const last = Math.ceil(total / RECENT_COMMENTS);
  const pages = total % RECENT_COMMENTS && last > 1 ? [last - 1, last] : [last];
  const comments = [];
  for (const page of pages) {
    const { data } = await githubClient.rest.issues.listComments({ ...repo, issue_number: number, per_page: RECENT_COMMENTS, page });
    for (const comment of data) comments.push({ id: String(comment.id), body: typeof comment.body === "string" ? comment.body : "", author: comment.user?.id == null ? "" : String(comment.user.id) });
  }
  return comments.slice(-RECENT_COMMENTS);
}

/** Open, non-PR Issues carrying `label` (bounded). @param {any} githubClient @param {{owner: string, repo: string}} repo @param {string} label */
async function listLabelledOpenIssues(githubClient, repo, label) {
  const issues = [];
  for (let page = 1; page <= LABELLED_PAGES; page++) {
    const { data } = await githubClient.rest.issues.listForRepo({ ...repo, labels: label, state: "open", per_page: PAGE_SIZE, page });
    issues.push(...data.filter(issue => !issue.pull_request));
    if (data.length < PAGE_SIZE) break;
  }
  return issues;
}

module.exports = { RECENT_COMMENTS, addComment, addLabels, closeIssue, createIssue, getIssue, issueResource, listLabelledOpenIssues, recentComments, repositoryId, setIssueStatus, statusNames, updateIssue, writeBoard, writerId };
