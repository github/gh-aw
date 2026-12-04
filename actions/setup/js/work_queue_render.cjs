// @ts-check
"use strict";

// Port of pkg/workqueue/render.go: one pool's kanban board as a Markdown table whose
// columns are the issue statuses of task Issues. Output is ASCII by construction and
// byte-identical to Go's RenderPool.

const { fifoCompare } = require("./work_queue_scheduler.cjs");
const { dependencyStatus } = require("./work_queue_graph.cjs");

const RENDER_BOARD_ROWS = 30;

// Board columns: the issue status of each Work state, in board order.
const COLUMNS = [
  ["available", "Todo"],
  ["claimed", "In progress"],
  ["completed", "Done"],
  ["cancelled", "Not planned"],
];

/** Keep only ASCII letters, digits and `._:/-_`, then cut to `limit` characters. */
function label(text, limit) {
  return String(text)
    .replace(/[^A-Za-z0-9._:/\-_]/g, "")
    .slice(0, limit);
}

function id8(work) {
  return work.work_id.slice(0, 8);
}

function order(a, b) {
  return fifoCompare(a, b) || (a.work_id < b.work_id ? -1 : a.work_id > b.work_id ? 1 : 0);
}

/** One kanban card: Issue reference, short Work ID and column details. */
function card(state, work) {
  const parts = [];
  const issue = work.tracker?.kind === "issue" ? work.tracker : undefined;
  if (issue) parts.push(`${issue.repository === state.repository ? "" : label(issue.repository, 100)}#${label(issue.number, 20)}`);
  parts.push(`\`${id8(work)}\``);
  if (work.state === "available") {
    parts.push(`P${work.priority}`);
    if (!dependencyStatus(state, work).ready) parts.push("blocked");
  } else if (work.state === "claimed") parts.push(`attempt ${work.attempts + 1}`);
  else if (work.state === "cancelled" && work.cancellation_reason) parts.push(work.cancellation_reason);
  return parts.join(" ");
}

/**
 * Render one pool of a replayed projection as a Markdown kanban board.
 * @param {{repository: string, works: Map<string, any>}} state
 * @param {string} pool
 * @returns {string}
 */
function renderPool(state, pool) {
  const works = [...state.works.values()].filter(work => work.pool === pool).sort(order);
  if (works.length === 0) return `No tasks in pool \`${label(pool, 64)}\`.\n`;
  // Array.prototype.sort is stable: equal priorities keep FIFO order.
  const lanes = COLUMNS.map(([name]) => works.filter(work => work.state === name));
  lanes[0].sort((a, b) => a.priority - b.priority);
  let out = `| ${COLUMNS.map(([, title], column) => `${title} (${lanes[column].length})`).join(" | ")} |\n|${" --- |".repeat(COLUMNS.length)}\n`;
  const rows = lanes.reduce((most, column) => Math.max(most, Math.min(column.length, RENDER_BOARD_ROWS) + (column.length > RENDER_BOARD_ROWS ? 1 : 0)), 0);
  for (let row = 0; row < rows; row++) {
    const cells = lanes.map(column => {
      if (row < Math.min(column.length, RENDER_BOARD_ROWS)) return card(state, column[row]);
      if (row === RENDER_BOARD_ROWS && column.length > RENDER_BOARD_ROWS) return `+${column.length - RENDER_BOARD_ROWS} more`;
      return "";
    });
    out += `| ${cells.join(" | ")} |\n`;
  }
  return out;
}

module.exports = { RENDER_BOARD_ROWS, renderPool };
