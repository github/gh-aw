// @ts-check
"use strict";

const { createHash } = require("node:crypto");
const { sanitizeContent } = require("./sanitize_content.cjs");
const { buildFooterBlocks, getAgenticWorkflowMetadata } = require("./messages_footer.cjs");
const { stripExecutionProvenance } = require("./execution_provenance.cjs");
const { renderPool } = require("./work_queue_render.cjs");
const { REASONS } = require("./work_queue_summary_renderer.cjs");
const { normalizeReportTitle } = require("./report_ast.cjs");

const ISSUE_MARKER = /<!-- gh-aw-work-queue-issue:([^\s>]+) -->/;
const BOARD_MARKER = /<!-- gh-aw-work-queue-board:([^\s>]+) -->/;
const RENDER_MARKER = /<!-- gh-aw-work-queue-render:([0-9a-f]{16}) -->/;
// Label of the per-pool board Issue, beside the configured projection label.
const BOARD_LABEL = "wq-board";
// Bump a layout when the rendered card or board changes, so every Issue is rewritten once.
const CARD_LAYOUT = 2;
const BOARD_LAYOUT = 2;
const CONTINUATION_PREFIX = "continuation:";

/** Single-line, sanitized, backtick-free inline text. @param {unknown} value */
function inline(value) {
  return sanitizeContent(
    stripExecutionProvenance(String(value), { stripGroupingMarkers: true })
      .replace(/[`\r\n]+/g, " ")
      .trim()
  );
}

/** Work id recorded in an Issue body, or undefined. @param {unknown} body */
function markedWorkId(body) {
  return typeof body === "string" ? body.match(ISSUE_MARKER)?.[1] : undefined;
}

/** Pool recorded in a board Issue body, or undefined. @param {unknown} body */
function markedBoardPool(body) {
  return typeof body === "string" ? body.match(BOARD_MARKER)?.[1] : undefined;
}

/** Render digest recorded in a card or board body, or undefined. @param {unknown} body */
function renderedDigest(body) {
  return typeof body === "string" ? body.match(RENDER_MARKER)?.[1] : undefined;
}

/** Idempotence marker of a projection comment. @param {string} workId @param {string} state */
function commentMarker(workId, state) {
  return `<!-- gh-aw-work-queue:${workId}:${state} -->`;
}

/** @param {any} subject */
function subjectLabel(subject) {
  if (!subject) return undefined;
  return `${subject.repository}#${subject.number}`;
}

/** @param {string} text @param {number} max @returns {string} `text`, cut to at most `max` code points with an ellipsis */
function clip(text, max) {
  const chars = Array.from(text);
  return chars.length <= max
    ? text
    : `${chars
        .slice(0, max - 1)
        .join("")
        .trimEnd()}…`;
}

/** English ordinal of a positive integer (1st, 2nd, 3rd, 11th, 21st). @param {number} n */
function ordinal(n) {
  const teen = n % 100 >= 11 && n % 100 <= 13;
  return `${n}${teen ? "th" : (["th", "st", "nd", "rd"][n % 10] ?? "th")}`;
}

/** Inline text of a string payload field, else "". @param {any} work @param {string} field */
function payloadText(work, field) {
  const value = work.payload?.[field];
  return typeof value === "string" ? inline(value) : "";
}

/** @param {any} work */
function isContinuation(work) {
  return work.node_key.startsWith(CONTINUATION_PREFIX);
}

/** Work id of a continuation's parent. @param {any} work */
function parentId(work) {
  return work.node_key.slice(CONTINUATION_PREFIX.length);
}

/**
 * Task Issue title: `<prefix> <name>`, the name being the payload title, else the subject, else
 * `<pool>: <node key>`; a continuation adds `(follow-up)`. Only immutable Work fields are used.
 * Normalized as publication normalizes it, so the projector's title comparison is stable.
 * @param {any} work @param {{title_prefix: string}} config
 */
function issueTitle(work, config) {
  const followUp = isContinuation(work);
  const title = payloadText(work, "title");
  const subject = work.subject ? inline(subjectLabel(work.subject)) : "";
  const named = !followUp && work.node_key !== "root" ? `${inline(work.pool)}: ${inline(work.node_key)}` : "";
  const base = clip(title || subject || named, 200);
  const name = base ? (followUp ? `${base} (follow-up)` : base) : `${inline(work.pool)} ${followUp ? "follow-up" : "task"} ${work.work_id.slice(0, 8)}`;
  return normalizeReportTitle(`${config.title_prefix} ${name}`);
}

/** Board Issue title of one pool. @param {string} pool @param {{title_prefix: string}} config */
function boardTitle(pool, config) {
  return `${config.title_prefix} ${inline(pool)} board`;
}

/** @param {any} context @param {string} [runUrl] @returns {import("./report_ast.cjs").ReportBlock[]} */
function workQueueFooter(context, runUrl = "") {
  const workflowName = process.env.GH_AW_WORKFLOW_NAME || context.workflow || process.env.GITHUB_WORKFLOW || "Work queue";
  if (!runUrl) {
    const server = (context.serverUrl || process.env.GITHUB_SERVER_URL || "https://github.com").replace(/\/+$/, "");
    const runId = context.runId || process.env.GITHUB_RUN_ID;
    const attempt = context.runAttempt || process.env.GITHUB_RUN_ATTEMPT;
    runUrl = `${server}/${context.repo.owner}/${context.repo.repo}/actions/runs/${runId}${attempt ? `/attempts/${attempt}` : ""}`;
  }
  const [workflow, ...fields] = getAgenticWorkflowMetadata(workflowName, runUrl);
  return [
    ...buildFooterBlocks([{ type: "quote_line", children: [literal("Generated by "), { type: "link", url: runUrl, children: [literal(workflowName)], agentTainted: false }] }]),
    { type: "xml_marker", name: workflow.key, value: workflow.value, fields, agentTainted: false },
  ];
}

/** @param {string} value @param {"text"|"code"} [type] @returns {import("./report_ast.cjs").ReportInline} */
function literal(value, type = "text") {
  return { type, value, agentTainted: false };
}

/** @param {string} value @param {"text"|"code"} [type] @returns {import("./report_ast.cjs").ReportInline} */
function ledgerValue(value, type = "code") {
  return { type, value: inline(value), agentTainted: true };
}

/** @param {import("./report_ast.cjs").ReportInline[]} children @returns {import("./report_ast.cjs").ReportBlock} */
function paragraph(...children) {
  return { type: "paragraph", children, agentTainted: false };
}

/** @param {string} name @param {string} value @returns {import("./report_ast.cjs").ReportBlock} */
function marker(name, value) {
  return { type: "xml_marker", name, value, compact: true, agentTainted: false };
}

/**
 * One ended attempt of a Work: a cancelled Claim.
 * @typedef {{number: number, reason: string, message?: string, run?: {run_id: string, run_attempt?: number}}} EndedAttempt
 */

/**
 * The projection inputs of one card besides its Work.
 * @typedef {Object} CardView
 * @property {string} repository "owner/repo"
 * @property {string} branch queue ledger branch
 * @property {number} [board] board Issue number (issue-mode pool)
 * @property {string} [poolLabel] "<label>:<pool>" (project-mode pool)
 * @property {number} [position] 1-based dispatch order among eligible Work of the pool
 * @property {number} maxAttempts
 * @property {{reason: string, work_id?: string, issue?: string, resource?: any, condition?: string}} [blocker] first unmet dependency of available Work
 * @property {string} [parentIssue] local Issue number of a continuation's parent
 * @property {{run_id: string, run_attempt: number}} [run] bound worker run
 * @property {any} [creator] submitting actor
 * @property {EndedAttempt[]} [attempts] cancelled Claims of the Work, oldest first
 */

/** @param {string} repository @param {{run_id: string, run_attempt?: number}} run @param {string} text @returns {import("./report_ast.cjs").ReportInline} */
function runLink(repository, run, text) {
  const url = `https://github.com/${repository}/actions/runs/${run.run_id}${run.run_attempt ? `/attempts/${run.run_attempt}` : ""}`;
  return { type: "link", url, children: [literal(text)], agentTainted: false };
}

/** @param {string} repository @param {string} branch @returns {import("./report_ast.cjs").ReportInline} */
function ledgerLink(repository, branch) {
  const path = branch.split("/").map(encodeURIComponent).join("/");
  return { type: "link", url: `https://github.com/${repository}/blob/${path}/work-queue.jsonl`, children: [literal("work-queue.jsonl", "code")], agentTainted: false };
}

/** @param {string} word @returns {import("./report_ast.cjs").ReportInline} */
function strong(word) {
  return { type: "strong", children: [literal(word)], agentTainted: false };
}

/** @param {string | number} number @returns {import("./report_ast.cjs").ReportInline} */
function issueRef(number) {
  return { type: "issue_reference", number: String(number), agentTainted: false };
}

/** A dependency resource: `#N` in this repository, else `owner/repo#N`. @param {any} resource @param {string} repository */
function resourceRef(resource, repository) {
  return resource.repository === repository ? issueRef(resource.number) : ledgerValue(`${resource.repository}#${resource.number}`, "text");
}

/**
 * Another task: its local Issue, else `task <work_id[0:8]>`.
 * @param {string | undefined} issue @param {string | undefined} workId @returns {import("./report_ast.cjs").ReportInline[]}
 */
function taskRef(issue, workId) {
  return issue !== undefined ? [issueRef(issue)] : [literal("task "), ledgerValue((workId ?? "").slice(0, 8))];
}

/** `on the first try` or `on attempt N` of completed Work. @param {any} work */
function finishedOn(work) {
  return work.attempts === 0 ? "on the first try" : `on attempt ${work.attempts + 1}`;
}

/** A ledger reason in task words when known. @param {unknown} reason @returns {import("./report_ast.cjs").ReportInline} */
function reasonPhrase(reason) {
  /** @type {Record<string, string>} */
  const phrases = REASONS;
  return typeof reason === "string" && Object.hasOwn(phrases, reason) ? literal(phrases[reason]) : ledgerValue(typeof reason === "string" ? reason : "unknown");
}

/** One ended attempt: its number, why it ended, its worker run, and the worker's stated reason. @param {EndedAttempt} attempt @param {string} repository @returns {import("./report_ast.cjs").ReportBlock[]} */
function attemptItem(attempt, repository) {
  const line = paragraph(strong(`Attempt ${attempt.number}`), literal(" ended: "), reasonPhrase(attempt.reason), ...(attempt.run ? [literal(" · "), runLink(repository, attempt.run, "worker run")] : []));
  return attempt.message === undefined ? [line] : [line, { type: "quote", children: [paragraph(ledgerValue(attempt.message, "text"))], agentTainted: false }];
}

/** What available Work waits for. @param {NonNullable<CardView["blocker"]>} blocker @param {string} repository @returns {import("./report_ast.cjs").ReportInline[]} */
function waitingOn(blocker, repository) {
  switch (blocker.reason) {
    case "dependency_pending":
      return [literal("for "), ...taskRef(blocker.issue, blocker.work_id), literal(" to finish")];
    case "dependency_failed":
      return [literal("blocked because "), ...taskRef(blocker.issue, blocker.work_id), literal(" was cancelled or removed")];
    case "external_unobserved":
    case "external_waiting":
      return blocker.condition === "approved" ? [literal("for approval on "), resourceRef(blocker.resource, repository)] : [literal("for "), resourceRef(blocker.resource, repository), literal(` to be ${blocker.condition}`)];
    default:
      return [literal("on its dependencies")];
  }
}

/** The status headline of a card. @param {any} work @param {CardView} view */
function headline(work, view) {
  const { repository } = view;
  switch (work.state) {
    case "available": {
      if (view.blocker) return paragraph(strong("Waiting"), literal(" · "), ...waitingOn(view.blocker, repository));
      const position = view.position ?? 0;
      const place = position === 1 ? " · next in line" : position > 1 ? ` · ${ordinal(position)} in line` : "";
      const retry = work.attempts > 0 ? ` · attempt ${work.attempts + 1} of ${view.maxAttempts} next` : "";
      return paragraph(strong("Queued"), literal(`${place} · priority ${work.priority}${retry}`));
    }
    case "claimed":
      return paragraph(strong("Running"), literal(` · attempt ${work.attempts + 1} of ${view.maxAttempts}`), ...(view.run ? [literal(" · "), runLink(repository, view.run, "watch the run")] : []));
    case "completed":
      return paragraph(strong("Done"), literal(` · finished ${finishedOn(work)}`));
    default:
      return paragraph(strong("Not planned"), literal(" · "), reasonPhrase(work.cancellation_reason));
  }
}

/** Link to the pool's board Issue, or to its pool-label search in project mode. @param {any} work @param {CardView} view @returns {import("./report_ast.cjs").ReportBlock[]} */
function boardLink(work, view) {
  const { repository } = view;
  if (view.board !== undefined) {
    return [paragraph({ type: "link", url: `https://github.com/${repository}/issues/${view.board}`, children: [literal("View the "), ledgerValue(work.pool, "text"), literal(" board")], agentTainted: false })];
  }
  if (view.poolLabel) {
    const url = `https://github.com/${repository}/issues?q=${encodeURIComponent(`is:issue label:"${view.poolLabel}"`)}`;
    return [paragraph({ type: "link", url, children: [literal("View all "), ledgerValue(work.pool, "text"), literal(" tasks")], agentTainted: false })];
  }
  return [];
}

/** The 0-or-1 Subject list item of a Work. @param {any} work @returns {import("./report_ast.cjs").ReportBlock[][]} */
function subjectItems(work) {
  if (!work.subject) return [];
  const repository = inline(work.subject.repository);
  const number = String(work.subject.number);
  if (/^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repository) && /^[1-9]\d*$/.test(number)) {
    return [[paragraph(literal("Subject: "), ledgerValue(repository, "text"), { type: "issue_reference", number, agentTainted: true })]];
  }
  return [[paragraph(literal("Subject: "), ledgerValue(subjectLabel(work.subject) ?? ""))]];
}

/** Task card content without its markers. @param {any} work @param {CardView} view @returns {import("./report_ast.cjs").ReportBlock[]} */
function cardBlocks(work, view) {
  const { repository } = view;
  /** @type {import("./report_ast.cjs").ReportBlock[]} */
  const blocks = [headline(work, view)];
  const intent = payloadText(work, "description") || payloadText(work, "task") || payloadText(work, "plan");
  if (intent) blocks.push(paragraph({ type: "text", value: clip(intent, 300), agentTainted: true }));
  blocks.push(...boardLink(work, view));
  if (isContinuation(work)) {
    blocks.push(paragraph(literal("Follows up on "), ...taskRef(view.parentIssue, parentId(work)), literal(".")));
    const message = work.continuation?.message;
    if (typeof message === "string" && message.trim()) {
      blocks.push({
        type: "details",
        summary: "Handoff from the previous run",
        children: [{ type: "code_block", language: "text", value: stripExecutionProvenance(message, { stripGroupingMarkers: true }), agentTainted: true }],
        agentTainted: false,
      });
    }
  }
  if (work.steering?.length) {
    blocks.push(
      { type: "heading", level: 3, children: [literal("Steering")], agentTainted: false },
      { type: "list", ordered: false, items: work.steering.map((/** @type {any} */ entry) => [paragraph(ledgerValue(entry.message, "text"))]), agentTainted: false }
    );
  }
  if (view.attempts?.length) {
    blocks.push({ type: "heading", level: 3, children: [literal("Earlier attempts")], agentTainted: false }, { type: "list", ordered: false, items: view.attempts.map(attempt => attemptItem(attempt, repository)), agentTainted: false });
  }
  if (work.state === "available" || work.state === "claimed") {
    const running = work.state === "claimed";
    blocks.push(
      { type: "heading", level: 3, children: [literal("What you can do")], agentTainted: false },
      {
        type: "list",
        ordered: false,
        items: [
          [
            paragraph(
              strong("Steer it:"),
              literal(` comment on this Issue. Comments from people with write access reach the next attempt; 👀 means it was recorded, 😕 that it was rejected.${running ? " The running attempt keeps its original instructions." : ""}`)
            ),
          ],
          [paragraph(strong("Cancel it:"), literal(` close this Issue.${running ? " The running worker is not stopped, but it can no longer complete the task." : ""}`))],
        ],
        agentTainted: false,
      }
    );
  }
  const items = [
    [paragraph(literal("Work: "), ledgerValue(work.work_id))],
    [paragraph(literal("Graph: "), ledgerValue(work.graph_id), literal(" · node: "), ledgerValue(work.node_key))],
    [paragraph(literal("Pool: "), ledgerValue(work.pool), literal(" · worker: "), ledgerValue(work.worker_profile))],
    ...subjectItems(work),
  ];
  const creator = view.creator;
  if (creator) {
    const submitted = [literal("Submitted by: "), ledgerValue(creator.workflow ?? creator.role)];
    if (creator.run_id) submitted.push(literal(" · "), runLink(repository, creator, `run ${creator.run_id}`));
    items.push([paragraph(...submitted)]);
  }
  items.push([paragraph(literal("Ledger: "), ledgerLink(repository, view.branch))]);
  blocks.push({ type: "details", summary: "Technical details", children: [{ type: "list", ordered: false, items, agentTainted: false }], agentTainted: false });
  return blocks;
}

/** @param {import("./report_ast.cjs").ReportBlock[]} blocks @param {string} title */
function blocksDigest(blocks, title) {
  return createHash("sha256")
    .update(JSON.stringify({ layout: CARD_LAYOUT, title, blocks }))
    .digest("hex")
    .slice(0, 16);
}

/**
 * Digest of everything a card shows; the rendered Markdown also carries the run-specific
 * footer, so the projector compares this model digest rather than the body text.
 * @param {any} work @param {CardView} view @param {string} title
 */
function cardDigest(work, view, title) {
  return blocksDigest(cardBlocks(work, view), title);
}

/** Task card body. @param {any} work @param {CardView} view @param {{title_prefix: string}} config @returns {import("./report_ast.cjs").ReportBlock[]} */
function issueBody(work, view, config) {
  const blocks = cardBlocks(work, view);
  return [...blocks, marker("gh-aw-work-queue-issue", work.work_id), marker("gh-aw-work-queue-render", blocksDigest(blocks, issueTitle(work, config)))];
}

/**
 * The board of one pool: the raw rendered view (kanban table), its
 * digest, and the report tail (guidance, ledger link and markers).
 * @param {any} state @param {string} pool @param {{title_prefix: string}} config @param {string} repository @param {string} branch queue ledger branch
 */
function boardContent(state, pool, config, repository, branch) {
  const title = boardTitle(pool, config);
  const view = renderPool(state, pool);
  const hash = createHash("sha256").update(`${BOARD_LAYOUT}\n${title}\n${view}`).digest("hex").slice(0, 16);
  /** @type {import("./report_ast.cjs").ReportBlock[]} */
  const tail = [
    paragraph(
      literal("Each card links to its task Issue: comment there to steer the task's next attempt, or close it to take the task off the queue. "),
      literal("P1", "code"),
      literal(" is dispatched before "),
      literal("P5", "code"),
      literal("; "),
      literal("blocked", "code"),
      literal(" tasks wait on another task. Done and Not planned tasks stay listed until the next ledger checkpoint.")
    ),
    paragraph(literal("Ledger: "), ledgerLink(repository, branch)),
    marker("gh-aw-work-queue-board", pool),
    marker("gh-aw-work-queue-render", hash),
  ];
  return { title, view, digest: hash, tail };
}

/** @param {any} work @param {any} claim @param {any} dispatch @param {string} repository @param {number} maxAttempts */
function claimComment(work, claim, dispatch, repository, maxAttempts) {
  const run = `https://github.com/${repository}/actions/runs/${dispatch.run.run_id}/attempts/${dispatch.run.run_attempt}`;
  return [
    paragraph(literal("🏃 "), strong(`Attempt ${work.attempts + 1} of ${maxAttempts} started`), literal(" · "), { type: "link", url: run, children: [literal("watch the worker run")], agentTainted: false }),
    marker("gh-aw-work-queue", `${work.work_id}:claim-${claim.claim_id}`),
  ];
}

/** @param {any} work */
function terminalComment(work) {
  const outcome =
    work.state === "completed" ? paragraph(literal("🎉 "), strong("Done!"), literal(` Finished ${finishedOn(work)}.`)) : paragraph(literal("🚫 "), strong("Not planned:"), literal(" "), reasonPhrase(work.cancellation_reason), literal("."));
  return [outcome, marker("gh-aw-work-queue", `${work.work_id}:${work.state}`)];
}

/** @param {string} workId */
function orphanComment(workId) {
  return [paragraph(literal("🧹 This task is no longer in the work queue, so this Issue is closed.")), marker("gh-aw-work-queue", `${workId}:orphaned`)];
}

/** @param {string} workId @param {string | number} card Issue number of the Work's card */
function duplicateComment(workId, card) {
  return [paragraph(literal("🧹 This Issue duplicates "), issueRef(card), literal(", the card of the same task, so it is closed.")), marker("gh-aw-work-queue", `${workId}:duplicate`)];
}

module.exports = {
  BOARD_LABEL,
  boardContent,
  boardTitle,
  cardDigest,
  claimComment,
  commentMarker,
  duplicateComment,
  issueBody,
  issueTitle,
  markedBoardPool,
  markedWorkId,
  orphanComment,
  renderedDigest,
  terminalComment,
  workQueueFooter,
};
