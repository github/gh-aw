// @ts-check
"use strict";

// Port of pkg/workqueue/render.go: one pool's dependency graph (Mermaid) and kanban
// board as Markdown. Output is ASCII by construction and byte-identical to Go's RenderPool.

const { fifoCompare } = require("./work_queue_scheduler.cjs");
const { dependencyStatus, gateKey } = require("./work_queue_graph.cjs");

const RENDER_GRAPH_WORKS = 60;
const RENDER_GRAPH_EDGES = 200;
const RENDER_BOARD_ROWS = 30;

const CLASSES = { available: "pending", claimed: "running", completed: "completed", cancelled: "cancelled" };
const CLASS_DEFS =
  "  classDef pending fill:#fff8c5,stroke:#9a6700,color:#1f2328\n" +
  "  classDef running fill:#ddf4ff,stroke:#0969da,color:#1f2328\n" +
  "  classDef completed fill:#dafbe1,stroke:#1a7f37,color:#1f2328\n" +
  "  classDef cancelled fill:#ffebe9,stroke:#cf222e,color:#1f2328\n" +
  "  classDef gate fill:#f6f8fa,stroke:#59636e,color:#1f2328\n";

/** Keep only ASCII letters, digits and `._:/-_`, then cut to `limit` characters. */
function label(text, limit) {
  return String(text)
    .replace(/[^A-Za-z0-9._:/\-_]/g, "")
    .slice(0, limit);
}

function id8(work) {
  return work.work_id.slice(0, 8);
}

function terminal(work) {
  return work.state === "completed" || work.state === "cancelled";
}

function order(a, b) {
  return fifoCompare(a, b) || (a.work_id < b.work_id ? -1 : a.work_id > b.work_id ? 1 : 0);
}

/** The fenced Mermaid block and its truncation notes. */
function renderGraph(works) {
  const selected = [...works.filter(work => !terminal(work)), ...works.filter(terminal)].slice(0, RENDER_GRAPH_WORKS).sort(order);
  const nodes = new Map();
  /** @type {Map<string, any[]>} */
  const members = new Map();
  selected.forEach((work, index) => {
    nodes.set(work.work_id, `w${index}`);
    if (!members.has(work.graph_id)) members.set(work.graph_id, []);
    members.get(work.graph_id)?.push(work);
  });
  const edges = [];
  const gates = new Map();
  const gateLines = [];
  let total = 0;
  for (const work of selected) {
    for (const dependency of work.depends_on) {
      let from;
      if (dependency.kind === "work") {
        from = nodes.get(dependency.work_id);
        if (from === undefined) continue;
      }
      total++;
      if (edges.length >= RENDER_GRAPH_EDGES) continue;
      if (dependency.kind !== "work") {
        const key = gateKey(dependency.resource, dependency.condition);
        from = gates.get(key);
        if (from === undefined) {
          from = `x${gateLines.length}`;
          gates.set(key, from);
          gateLines.push(`  ${from}(["${label(dependency.resource.repository, 60)}#${label(dependency.resource.number, 20)} ${dependency.condition}"]):::gate\n`);
        }
      }
      edges.push([from, nodes.get(work.work_id)]);
    }
  }
  let out = "```mermaid\nflowchart LR\n" + CLASS_DEFS;
  const node = (work, indent) => {
    const key = label(work.node_key, 28);
    out += `${indent}${nodes.get(work.work_id)}["${id8(work)}${key ? ` ${key}` : ""}"]:::${CLASSES[work.state]}\n`;
  };
  let subgraphs = 0;
  for (const [graph, group] of members) {
    if (group.length === 1) {
      node(group[0], "  ");
      continue;
    }
    out += `  subgraph g${subgraphs++}["${label(graph, 48) || id8(group[0])}"]\n`;
    for (const work of group) node(work, "    ");
    out += "  end\n";
  }
  out += gateLines.join("");
  for (const [from, to] of edges) out += `  ${from}${from.startsWith("x") ? " -.-> " : " --> "}${to}\n`;
  out += "```\n";
  const notes = [];
  if (works.length > RENDER_GRAPH_WORKS) notes.push(`Graph shows ${RENDER_GRAPH_WORKS} of ${works.length} tasks (unfinished first).`);
  if (total > RENDER_GRAPH_EDGES) notes.push(`Graph shows ${RENDER_GRAPH_EDGES} of ${total} dependency edges.`);
  return { out, notes };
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

function renderBoard(state, works) {
  const lane = name => works.filter(work => work.state === name);
  // Array.prototype.sort is stable: equal priorities keep FIFO order.
  const lanes = [lane("available").sort((a, b) => a.priority - b.priority), lane("claimed"), lane("completed")];
  let out = `| Pending (${lanes[0].length}) | Running (${lanes[1].length}) | Completed (${lanes[2].length}) |\n| --- | --- | --- |\n`;
  const rows = lanes.reduce((most, column) => Math.max(most, Math.min(column.length, RENDER_BOARD_ROWS) + (column.length > RENDER_BOARD_ROWS ? 1 : 0)), 0);
  for (let row = 0; row < rows; row++) {
    const cells = lanes.map(column => {
      if (row < Math.min(column.length, RENDER_BOARD_ROWS)) return card(state, column[row]);
      if (row === RENDER_BOARD_ROWS && column.length > RENDER_BOARD_ROWS) return `+${column.length - RENDER_BOARD_ROWS} more`;
      return "";
    });
    out += `| ${cells.join(" | ")} |\n`;
  }
  const cancelled = lane("cancelled");
  if (cancelled.length > 0) {
    const shown = cancelled.slice(0, RENDER_BOARD_ROWS).map(work => card(state, work));
    const more = cancelled.length > RENDER_BOARD_ROWS ? `, +${cancelled.length - RENDER_BOARD_ROWS} more` : "";
    out += `\nCancelled (${cancelled.length}): ${shown.join(", ")}${more}\n`;
  }
  return out;
}

/**
 * Render one pool of a replayed projection as Markdown: graph, notes, kanban board.
 * @param {{repository: string, works: Map<string, any>}} state
 * @param {string} pool
 * @returns {string}
 */
function renderPool(state, pool) {
  const works = [...state.works.values()].filter(work => work.pool === pool).sort(order);
  if (works.length === 0) return `No tasks in pool \`${label(pool, 64)}\`.\n`;
  const { out, notes } = renderGraph(works);
  return out + notes.map(note => `\n${note}\n`).join("") + "\n" + renderBoard(state, works);
}

module.exports = { RENDER_BOARD_ROWS, RENDER_GRAPH_EDGES, RENDER_GRAPH_WORKS, renderPool };
