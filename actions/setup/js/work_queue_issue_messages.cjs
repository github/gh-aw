// @ts-check
"use strict";

// Issue card, board and comment documents of the work queue projection, and
// the pool kanban board (ports issue_messages.go and render.go). Documents are
// report ASTs rendered by report_ast.cjs with the run attribution footer and
// execution provenance; ledger-origin text is tainted, projector text is not.

const { createHash } = require("node:crypto");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { stripExecutionProvenance, appendReportExecutionProvenance } = require("./execution_provenance.cjs");
const { buildFooterBlocks } = require("./messages_footer.cjs");
const { normalizeReportTitle, renderReport } = require("./report_ast.cjs");
const { renderSizedReport } = require("./report_size.cjs");
const { fifoCompare } = require("./work_queue_selection.cjs");
const { dependencyStatus, pendingWork } = require("./work_queue_graph.cjs");
const { DECIMAL_PATTERN, REPOSITORY_PATTERN } = require("./work_queue_validate.cjs");
const { reasonPhrases } = require("./work_queue_summary.cjs");
const { LIMITS, PATTERNS } = require("./work_queue_runtime_schema.cjs");

/**
 * @typedef {import("./report_ast.cjs").ReportBlock} Block
 * @typedef {import("./report_ast.cjs").ReportInline} Inline
 * @typedef {Record<string, any>} Wire
 * @typedef {{run_id: string, run_attempt?: number}} IssueRun
 * @typedef {{number: number, reason: string, message?: string, run?: IssueRun}} EndedAttempt
 * @typedef {{reason: string, work_id?: string, issue?: string, resource?: Wire, condition?: string}} Blocker
 * @typedef {{work_id: string, issue?: string, state?: string}} CardBlocker
 * @typedef {{repository: string, branch: string, board?: number, poolLabel?: string, position?: number, maxAttempts: number, blocker?: Blocker, blockedBy?: CardBlocker[], parentIssue?: string, run?: IssueRun, creator?: Wire, attempts?: EndedAttempt[]}} CardView
 * @typedef {{label: string, title_prefix: string}} IssuesConfig
 */

const ISSUE_MARKER = new RegExp(PATTERNS.issueMarker.source, "g");
const BOARD_MARKER = new RegExp(PATTERNS.boardMarker.source, "g");
const RENDER_MARKER = new RegExp(PATTERNS.renderMarker.source, "g");
const INLINE_BREAKS = new RegExp(PATTERNS.issueInlineBreaks.source, "g");
const BOARD_CELL_TOKEN = new RegExp(PATTERNS.boardCellToken.source, "g");
/** Labels the per-pool board Issue beside the projection label. */
const BOARD_LABEL = "wq-board";
const CONTINUATION_PREFIX = "continuation:";
const COMMENTS_TITLE = "Work queue status";
const BOARD_COLUMNS = [
  ["available", "Todo"],
  ["claimed", "In progress"],
  ["completed", "Done"],
  ["cancelled", "Not planned"],
];

/** Single-line, sanitized, backtick-free text. @param {string} value */
function inline(value) {
  return sanitizeContent(stripExecutionProvenance(value, { stripGroupingMarkers: true }).replace(INLINE_BREAKS, " ").trim());
}

/** The value of the last marker of body (the projector writes its markers last). @param {RegExp} marker @param {unknown} body */
function lastMarker(marker, body) {
  return typeof body === "string" ? ([...body.matchAll(marker)].at(-1)?.[1] ?? "") : "";
}

/** @param {unknown} body */
function markedWorkId(body) {
  return lastMarker(ISSUE_MARKER, body);
}

/** @param {unknown} body */
function markedBoardPool(body) {
  return lastMarker(BOARD_MARKER, body);
}

/** @param {unknown} body */
function renderedDigest(body) {
  return lastMarker(RENDER_MARKER, body);
}

/** The idempotence marker of a projection comment. @param {string} workId @param {string} state */
function commentMarker(workId, state) {
  return `<!-- gh-aw-work-queue:${workId}:${state} -->`;
}

/** text cut to at most limit code points with an ellipsis. @param {string} text @param {number} limit */
function clip(text, limit) {
  const chars = Array.from(text);
  return chars.length <= limit
    ? text
    : `${chars
        .slice(0, limit - 1)
        .join("")
        .trimEnd()}…`;
}

/** @param {number} n */
function ordinal(n) {
  const teen = n % 100 >= 11 && n % 100 <= 13;
  return `${n}${teen ? "th" : (["th", "st", "nd", "rd"][n % 10] ?? "th")}`;
}

/** @param {string} value @param {number} bytes */
function digest(value, bytes = 8) {
  return createHash("sha256")
    .update(value)
    .digest("hex")
    .slice(0, bytes * 2);
}

/** @param {Wire} work @param {string} field */
function payloadField(work, field) {
  const value = work.payload?.[field];
  return typeof value === "string" ? inline(value) : "";
}

/** @param {Wire} work */
function isContinuation(work) {
  return work.node_key.startsWith(CONTINUATION_PREFIX);
}

/** @param {Wire} work */
function shortId(work) {
  return work.work_id.slice(0, 8);
}

/** The task Issue title: the payload title, else the subject, else `<pool>: <node key>`; a continuation adds "(follow-up)". @param {Wire} work @param {IssuesConfig} config */
function issueTitle(work, config) {
  const followUp = isContinuation(work);
  let base = payloadField(work, "title");
  if (!base && work.subject) base = inline(`${work.subject.repository}#${work.subject.number}`);
  if (!base && !followUp && work.node_key !== "root") base = `${inline(work.pool)}: ${inline(work.node_key)}`;
  base = clip(base, 200);
  const name = !base ? `${inline(work.pool)} ${followUp ? "follow-up" : "task"} ${shortId(work)}` : followUp ? `${base} (follow-up)` : base;
  return normalizeReportTitle(`${config.title_prefix} ${name}`);
}

/** @param {string} pool @param {IssuesConfig} config */
function boardTitle(pool, config) {
  return `${config.title_prefix} ${inline(pool)} board`;
}

// Report AST builders: projector text is trusted, ledger text tainted.

/** @param {string} value @returns {Inline} */
function text(value) {
  return { type: "text", value, agentTainted: false };
}

/** @param {string} value @returns {Inline} */
function code(value) {
  return { type: "code", value, agentTainted: false };
}

/** Ledger text, sanitized to one line. @param {string} value @returns {Inline} */
function ledgerText(value) {
  return { type: "text", value: inline(value), agentTainted: true };
}

/** Ledger text, sanitized to one line, as a code span. @param {string} value @returns {Inline} */
function ledgerCode(value) {
  return { type: "code", value: inline(value), agentTainted: true };
}

/** @param {string} value @returns {Inline} */
function strong(value) {
  return { type: "strong", children: [text(value)], agentTainted: false };
}

/** @param {string} number @returns {Inline} */
function ref(number) {
  if (!DECIMAL_PATTERN.test(number)) throw new Error("Invalid report issue reference");
  return { type: "issue_reference", number, agentTainted: false };
}

/** @param {string} url @param {Inline[]} children @returns {Inline} */
function link(url, ...children) {
  return { type: "link", url, children, agentTainted: false };
}

/** @param {Inline[]} children @returns {Block} */
function paragraph(...children) {
  return { type: "paragraph", children, agentTainted: false };
}

/** @param {string} value @returns {Block} */
function heading(value) {
  return { type: "heading", level: 3, children: [text(value)], agentTainted: false };
}

/** @param {Block[][]} items @param {boolean} [tainted] @returns {Block} */
function list(items, tainted = false) {
  return { type: "list", ordered: false, items, agentTainted: tainted };
}

/** @param {string} name @param {string} value @returns {Block} */
function marker(name, value) {
  return { type: "xml_marker", name, value, compact: true, agentTainted: false };
}

/** @param {string} repository @param {Wire} run a run or Actor @param {string} label */
function runLink(repository, run, label) {
  return link(`https://github.com/${repository}/actions/runs/${run.run_id}${run.run_attempt ? `/attempts/${run.run_attempt}` : ""}`, text(label));
}

/** @param {string} repository @param {string} branch */
function ledgerLink(repository, branch) {
  return [text("Ledger: "), link(`https://github.com/${repository}/blob/${branch.split("/").map(encodeURIComponent).join("/")}/work-queue.jsonl`, code("work-queue.jsonl"))];
}

/** A dependency resource: #N here, else owner/repo#N. @param {any} resource @param {string} repository */
function resourceRef(resource, repository) {
  return resource.repository === repository ? ref(resource.number) : ledgerText(`${resource.repository}#${resource.number}`);
}

/** Another task: its local Issue, else `task <id8>`. @param {string | undefined} issue @param {string} workId */
function taskRef(issue, workId) {
  return issue !== undefined ? [ref(issue)] : [text("task "), ledgerCode(workId.slice(0, 8))];
}

/** @param {Wire} work */
function finishedOn(work) {
  return work.attempts === 0 ? "on the first try" : `on attempt ${work.attempts + 1}`;
}

/** @param {string | undefined} reason */
function reasonPhrase(reason) {
  return reason && Object.hasOwn(reasonPhrases, reason) ? text(/** @type {Record<string, string>} */ reasonPhrases[reason]) : ledgerCode(reason || "unknown");
}

/** @param {Blocker} blocker @param {string} repository @returns {Inline[]} */
function waitingOn(blocker, repository) {
  const workId = blocker.work_id ?? "";
  switch (blocker.reason) {
    case "dependency_pending":
      return [text("for "), ...taskRef(blocker.issue, workId), text(" to finish")];
    case "dependency_failed":
      return [text("blocked because "), ...taskRef(blocker.issue, workId), text(" was cancelled or removed")];
    case "external_unobserved":
    case "external_waiting":
      return blocker.condition === "approved" ? [text("for approval on "), resourceRef(blocker.resource, repository)] : [text("for "), resourceRef(blocker.resource, repository), text(` to be ${blocker.condition}`)];
    default:
      return [text("on its dependencies")];
  }
}

/** @param {Wire} work @param {CardView} view @returns {Block} */
function headline(work, view) {
  switch (work.state) {
    case "available": {
      if (view.blocker) return paragraph(strong("Waiting"), text(" · "), ...waitingOn(view.blocker, view.repository));
      const position = view.position ?? 0;
      const place = position === 1 ? " · next in line" : position > 1 ? ` · ${ordinal(position)} in line` : "";
      const retry = work.attempts > 0 ? ` · attempt ${work.attempts + 1} of ${view.maxAttempts} next` : "";
      return paragraph(strong("Queued"), text(`${place} · priority ${work.priority}${retry}`));
    }
    case "claimed":
      return paragraph(strong("Running"), text(` · attempt ${work.attempts + 1} of ${view.maxAttempts}`), ...(view.run ? [text(" · "), runLink(view.repository, view.run, "watch the run")] : []));
    case "completed":
      return paragraph(strong("Done"), text(` · finished ${finishedOn(work)}`));
    default:
      return paragraph(strong("Not planned"), text(" · "), reasonPhrase(work.cancellation_reason));
  }
}

/** The pool's board Issue, else its pool-label search (project mode). @param {Wire} work @param {CardView} view @returns {Block[]} */
function boardLink(work, view) {
  if (view.board !== undefined) return [paragraph(link(`https://github.com/${view.repository}/issues/${view.board}`, text("View the "), ledgerText(work.pool), text(" board")))];
  if (view.poolLabel) {
    return [paragraph(link(`https://github.com/${view.repository}/issues?q=${encodeURIComponent(`is:issue label:"${view.poolLabel}"`)}`, text("View all "), ledgerText(work.pool), text(" tasks")))];
  }
  return [];
}

/** @param {CardBlocker[] | undefined} blockers @returns {Block[]} */
function blockedByList(blockers) {
  if (!blockers?.length) return [];
  const standing = (/** @type {string | undefined} */ state) => (state && pendingWork(state) ? "pending" : state === "completed" ? "done" : "cancelled or removed");
  return [heading("Blocked by"), list(blockers.map(blocker => [paragraph(...taskRef(blocker.issue, blocker.work_id), text(` · ${standing(blocker.state)}`))]))];
}

/** @param {EndedAttempt} attempt @param {string} repository @returns {Block[]} */
function attemptItem(attempt, repository) {
  const line = paragraph(strong(`Attempt ${attempt.number}`), text(" ended: "), reasonPhrase(attempt.reason), ...(attempt.run ? [text(" · "), runLink(repository, attempt.run, "worker run")] : []));
  return attempt.message === undefined ? [line] : [line, { type: "quote", children: [paragraph(ledgerText(attempt.message))], agentTainted: true }];
}

/** @param {Wire} work @returns {Inline[]} */
function subjectLine(work) {
  const repository = inline(work.subject.repository);
  const number = String(work.subject.number);
  if (REPOSITORY_PATTERN.test(repository) && DECIMAL_PATTERN.test(number)) return [text("Subject: "), ledgerText(repository), ref(number)];
  return [text("Subject: "), ledgerCode(`${work.subject.repository}#${number}`)];
}

/** @param {Wire} work @param {CardView} view @returns {Block} */
function technicalDetails(work, view) {
  const { repository, creator } = view;
  /** @type {Inline[][]} */
  const lines = [
    [text("Work: "), ledgerCode(work.work_id)],
    [text("Graph: "), ledgerCode(work.graph_id), text(" · node: "), ledgerCode(work.node_key)],
    [text("Pool: "), ledgerCode(work.pool), text(" · worker: "), ledgerCode(work.worker_profile)],
  ];
  if (work.subject) lines.push(subjectLine(work));
  if (creator) lines.push([text("Submitted by: "), ledgerCode(creator.workflow || creator.role), ...(creator.run_id ? [text(" · "), runLink(repository, creator, `run ${creator.run_id}`)] : [])]);
  lines.push(ledgerLink(repository, view.branch));
  return { type: "details", summary: "Technical details", children: [list(lines.map(line => [paragraph(...line)]))], agentTainted: false };
}

/** The task card content without its markers. Ledger-origin sections are tainted so the size guard may replace them. @param {Wire} work @param {CardView} view @returns {Block[]} */
function cardBlocks(work, view) {
  /** @type {Block[]} */
  const blocks = [headline(work, view)];
  const intent = payloadField(work, "description") || payloadField(work, "task") || payloadField(work, "plan");
  blocks.push({ type: "paragraph", children: [{ type: "text", value: clip(intent, 300), agentTainted: true }], agentTainted: true });
  blocks.push(...boardLink(work, view), ...blockedByList(view.blockedBy));
  if (isContinuation(work)) {
    blocks.push(paragraph(text("Follows up on "), ...taskRef(view.parentIssue, work.node_key.slice(CONTINUATION_PREFIX.length)), text(".")));
    if (work.continuation) {
      /** @type {Block} */
      const handoff = { type: "code_block", language: "text", value: stripExecutionProvenance(work.continuation.message, { stripGroupingMarkers: true }), agentTainted: true };
      blocks.push({ type: "details", summary: "Handoff from the previous run", children: [handoff], agentTainted: true });
    }
  }
  if (work.steering?.length) {
    blocks.push(
      heading("Steering"),
      list(
        work.steering.map((/** @type {Wire} */ entry) => [paragraph(ledgerText(entry.message))]),
        true
      )
    );
  }
  if (view.attempts?.length) {
    blocks.push(
      heading("Earlier attempts"),
      list(
        view.attempts.map(attempt => attemptItem(attempt, view.repository)),
        true
      )
    );
  }
  if (work.state === "available" || work.state === "claimed") {
    const running = work.state === "claimed";
    const steer = ` comment on this Issue. Comments from people with write access reach the next attempt; 👀 means it was recorded, 😕 that it was rejected.${running ? " The running attempt keeps its original instructions." : ""}`;
    const cancel = ` close this Issue.${running ? " The running worker is not stopped, but it can no longer complete the task." : ""}`;
    blocks.push(heading("What you can do"), list([[paragraph(strong("Steer it:"), text(steer))], [paragraph(strong("Cancel it:"), text(cancel))]]));
  }
  blocks.push(technicalDetails(work, view));
  return blocks;
}

/** The Markdown of blocks alone (no footer). @param {string} title @param {Block[]} blocks */
function blocksMarkdown(title, blocks) {
  return renderReport({ type: "report", title, children: blocks }, { warnOnNestedAlerts: false }).body.trimEnd();
}

/** The render digest of a card: its layout, title and content. @param {Wire} work @param {CardView} view @param {string} title */
function cardDigest(work, view, title) {
  return digest(`${LIMITS.issueCardLayout}\n${title}\n${blocksMarkdown(title, cardBlocks(work, view))}`);
}

// Pool kanban board (render.go).

/** ASCII letters, digits and `._:/-_` of text, cut to limit bytes. @param {string} value @param {number} limit */
function renderLabel(value, limit) {
  return value.replace(/[^\w.:/-]/g, "").slice(0, limit);
}

/** @param {any} state Projection @param {Wire} work */
function kanbanCard(state, work) {
  const parts = [];
  const tracker = work.tracker;
  if (tracker?.kind === "issue") parts.push(`${tracker.repository === state.repository ? "" : renderLabel(tracker.repository, 100)}#${renderLabel(tracker.number, 20)}`);
  parts.push(`\`${shortId(work)}\``);
  if (work.state === "available") {
    parts.push(`P${work.priority}`);
    if (!dependencyStatus(state, work).ready) parts.push("blocked");
  } else if (work.state === "claimed") parts.push(`attempt ${work.attempts + 1}`);
  else if (work.state === "cancelled" && work.cancellation_reason) parts.push(work.cancellation_reason);
  return parts.join(" ");
}

/** One pool's kanban board as a Markdown table whose columns are the Issue statuses of the Work states. Pure. @param {any} state Projection @param {string} pool @returns {string} */
function renderPool(state, pool) {
  const works = Object.values(state.works)
    .filter(work => work.pool === pool)
    .sort((a, b) => fifoCompare(a.position, b.position) || (a.work_id < b.work_id ? -1 : a.work_id > b.work_id ? 1 : 0));
  if (works.length === 0) return `No tasks in pool \`${renderLabel(pool, 64)}\`.\n`;
  const lanes = BOARD_COLUMNS.map(([column]) => works.filter(work => work.state === column));
  lanes[0].sort((a, b) => a.priority - b.priority);
  const rows = Math.max(...lanes.map(lane => Math.min(lane.length, LIMITS.renderBoardRows) + (lane.length > LIMITS.renderBoardRows ? 1 : 0)));
  const lines = [`| ${BOARD_COLUMNS.map(([, title], index) => `${title} (${lanes[index].length})`).join(" | ")} |`, `|${" --- |".repeat(BOARD_COLUMNS.length)}`];
  for (let row = 0; row < rows; row++) {
    const cells = lanes.map(lane =>
      row < Math.min(lane.length, LIMITS.renderBoardRows) ? kanbanCard(state, lane[row]) : row === LIMITS.renderBoardRows && lane.length > LIMITS.renderBoardRows ? `+${lane.length - LIMITS.renderBoardRows} more` : ""
    );
    lines.push(`| ${cells.join(" | ")} |`);
  }
  return `${lines.join("\n")}\n`;
}

/** renderPool text (ASCII labels) as code spans, Issue references and text. @param {string} value @returns {Inline[]} */
function boardCell(value) {
  /** @type {Inline[]} */
  const inlines = [];
  let last = 0;
  for (const match of value.matchAll(BOARD_CELL_TOKEN)) {
    inlines.push(text(value.slice(last, match.index)));
    const token = match[0];
    inlines.push(token.startsWith("#") ? ref(token.slice(1)) : code(token.slice(1, -1)));
    last = match.index + token.length;
  }
  inlines.push(text(value.slice(last)));
  return inlines;
}

/** @param {string} row */
function boardCells(row) {
  return row
    .replace(/^\| /, "")
    .replace(/ \|$/, "")
    .split(" | ")
    .map(cell => boardCell(cell.trim()));
}

/** One pool's board: its title, kanban view, digest and blocks. @param {any} state Projection @param {string} pool @param {IssuesConfig} config @param {string} repository @param {string} branch */
function boardContent(state, pool, config, repository, branch) {
  const title = boardTitle(pool, config);
  const view = renderPool(state, pool);
  const hash = digest(`${LIMITS.issueBoardLayout}\n${title}\n${view}`);
  const lines = view.replace(/\n$/, "").split("\n");
  /** @type {Block[]} */
  const blocks = lines[0].startsWith("| ") ? [{ type: "table", headers: boardCells(lines[0]), rows: lines.slice(2).map(boardCells), agentTainted: false }] : lines.map(line => paragraph(...boardCell(line)));
  blocks.push(
    paragraph(
      text("Each card links to its task Issue: comment there to steer the task's next attempt, or close it to take the task off the queue. "),
      code("P1"),
      text(" is dispatched before "),
      code("P5"),
      text("; "),
      code("blocked"),
      text(" tasks wait on another task. Done and Not planned tasks stay listed until the next ledger checkpoint.")
    ),
    paragraph(...ledgerLink(repository, branch)),
    marker("gh-aw-work-queue-board", pool),
    marker("gh-aw-work-queue-render", hash)
  );
  return { title, view, digest: hash, blocks };
}

// Comments.

/** @param {Wire} work @param {Wire} claim @param {Wire} dispatch @param {string} repository @param {number} maxAttempts @returns {Block[]} */
function claimComment(work, claim, dispatch, repository, maxAttempts) {
  const run = `https://github.com/${repository}/actions/runs/${dispatch.run.run_id}/attempts/${dispatch.run.run_attempt}`;
  return [paragraph(text("🏃 "), strong(`Attempt ${work.attempts + 1} of ${maxAttempts} started`), text(" · "), link(run, text("watch the worker run"))), marker("gh-aw-work-queue", `${work.work_id}:claim-${claim.claim_id}`)];
}

/** @param {Wire} work @returns {Block[]} */
function terminalComment(work) {
  const outcome = work.state === "completed" ? paragraph(text("🎉 "), strong("Done!"), text(` Finished ${finishedOn(work)}.`)) : paragraph(text("🚫 "), strong("Not planned:"), text(" "), reasonPhrase(work.cancellation_reason), text("."));
  return [outcome, marker("gh-aw-work-queue", `${work.work_id}:${work.state}`)];
}

/** @param {string} workId @returns {Block[]} */
function orphanComment(workId) {
  return [paragraph(text("🧹 This task is no longer in the work queue, so this Issue is closed.")), marker("gh-aw-work-queue", `${workId}:orphaned`)];
}

/** @param {string} workId @param {string} card the Issue number of the Work's card @returns {Block[]} */
function duplicateComment(workId, card) {
  return [paragraph(text("🧹 This Issue duplicates "), ref(card), text(", the card of the same task, so it is closed.")), marker("gh-aw-work-queue", `${workId}:duplicate`)];
}

// Publication: footer, provenance and the size guard.

/** The attribution name of this run. */
function workflowName() {
  return process.env.GH_AW_WORKFLOW_NAME || process.env.GITHUB_WORKFLOW || "Work queue";
}

/** `> Generated by [<workflow>](<run>)` of the job environment. @returns {Block[]} */
function footer() {
  const env = process.env;
  const [owner = "", repo = ""] = (env.GITHUB_REPOSITORY ?? "").split("/");
  const decimal = (/** @type {string} */ name) => (DECIMAL_PATTERN.test(env[name] ?? "") ? env[name] : "");
  const runId = decimal("GITHUB_RUN_ID");
  const attempt = decimal("GITHUB_RUN_ATTEMPT");
  const server = (env.GITHUB_SERVER_URL || "https://github.com").replace(/\/+$/, "");
  const runUrl = `${server}/${owner}/${repo}/actions${runId ? `/runs/${runId}${attempt ? `/attempts/${attempt}` : ""}` : ""}`;
  return buildFooterBlocks([{ type: "quote_line", children: [text("Generated by "), link(runUrl, { type: "text", value: workflowName(), agentTainted: true })] }]);
}

/** Renders a document: blocks, the run footer and execution provenance, fitted to GitHub's body limit. @param {string} title @param {Block[]} blocks @returns {{title: string, body: string}} */
function renderDocument(title, blocks) {
  const name = workflowName();
  return renderSizedReport(appendReportExecutionProvenance({ type: "report", title, children: [...blocks, ...footer()] }, name, ""));
}

/** A projector comment body. @param {Block[]} blocks */
function renderComment(blocks) {
  return renderDocument(COMMENTS_TITLE, blocks).body;
}

/** A task card: its title and body with the Work and digest markers. @param {Wire} work @param {CardView} view @param {IssuesConfig} config */
function renderCard(work, view, config) {
  const title = issueTitle(work, config);
  const blocks = cardBlocks(work, view);
  const hash = digest(`${LIMITS.issueCardLayout}\n${title}\n${blocksMarkdown(title, blocks)}`);
  return renderDocument(title, [...blocks, marker("gh-aw-work-queue-issue", work.work_id), marker("gh-aw-work-queue-render", hash)]);
}

/** A board Issue. @param {ReturnType<typeof boardContent>} content */
function renderBoard(content) {
  return renderDocument(content.title, content.blocks);
}

module.exports = {
  BOARD_LABEL,
  CONTINUATION_PREFIX,
  markedWorkId,
  markedBoardPool,
  renderedDigest,
  commentMarker,
  issueTitle,
  cardDigest,
  renderPool,
  boardContent,
  claimComment,
  terminalComment,
  orphanComment,
  duplicateComment,
  renderComment,
  renderCard,
  renderBoard,
};
