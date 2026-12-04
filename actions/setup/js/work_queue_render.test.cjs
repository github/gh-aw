import { describe, expect, it } from "vitest";

const h = require("./work_queue_test_helpers.cjs");
const { replayTransactions } = require("./work_queue_replay.cjs");
const { RENDER_BOARD_ROWS, RENDER_GRAPH_WORKS, renderPool } = require("./work_queue_render.cjs");

const GATE = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "70", number: "7" };

describe("work_queue_render renderPool", () => {
  it("renders the graph, gates and kanban board of one pool", () => {
    const a = h.work("a");
    const b = h.work("b", { depends_on: [{ kind: "work", work_id: a.work_id }] });
    const c = h.work('c<"é|', { priority: 1, depends_on: [{ kind: "issue", resource: GATE, condition: "completed" }] });
    const { log } = h.dispatchNext(h.submit([], [a, b, c]));
    const id = work => work.work_id.slice(0, 8);
    expect(renderPool(replayTransactions(log), "default")).toBe(
      [
        "```mermaid",
        "flowchart LR",
        "  classDef pending fill:#fff8c5,stroke:#9a6700,color:#1f2328",
        "  classDef running fill:#ddf4ff,stroke:#0969da,color:#1f2328",
        "  classDef completed fill:#dafbe1,stroke:#1a7f37,color:#1f2328",
        "  classDef cancelled fill:#ffebe9,stroke:#cf222e,color:#1f2328",
        "  classDef gate fill:#f6f8fa,stroke:#59636e,color:#1f2328",
        '  subgraph g0["graph"]',
        `    w0["${id(a)} a"]:::running`,
        `    w1["${id(b)} b"]:::pending`,
        `    w2["${id(c)} c"]:::pending`,
        "  end",
        '  x0(["owner/repo#7 completed"]):::gate',
        "  w0 --> w1",
        "  x0 -.-> w2",
        "```",
        "",
        "| Pending (2) | Running (1) | Completed (0) |",
        "| --- | --- | --- |",
        `| \`${id(c)}\` P1 blocked | \`${id(a)}\` attempt 1 |  |`,
        `| \`${id(b)}\` P3 blocked |  |  |`,
        "",
      ].join("\n")
    );
    expect(renderPool(replayTransactions(log), "other")).toBe("No tasks in pool `other`.\n");
  });

  it("caps the graph at 60 Work and each column at 30 rows", () => {
    const works = Array.from({ length: RENDER_GRAPH_WORKS + 1 }, (_, index) => h.work(`n${index}`, { graph_id: `g${index}` }));
    const markdown = renderPool(replayTransactions(h.submit([], works)), "default");
    expect(markdown).toContain(`  w${RENDER_GRAPH_WORKS - 1}["`);
    expect(markdown).not.toContain(`  w${RENDER_GRAPH_WORKS}["`);
    expect(markdown).toContain(`\nGraph shows ${RENDER_GRAPH_WORKS} of ${RENDER_GRAPH_WORKS + 1} tasks (unfinished first).\n`);
    const rows = markdown.split("\n").filter(line => line.startsWith("| ") && !line.startsWith("| Pending") && !line.startsWith("| ---"));
    expect(rows).toHaveLength(RENDER_BOARD_ROWS + 1);
    expect(rows.at(-1)).toBe(`| +${RENDER_GRAPH_WORKS + 1 - RENDER_BOARD_ROWS} more |  |  |`);
  });

  it("references only Issue trackers", () => {
    const a = h.work("a");
    const b = h.work("b");
    const issue = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "90", number: "9" };
    const card = { kind: "project_item", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "PVTI_x", number: "7" };
    const operations = [
      { kind: "TrackerLink", work_id: a.work_id, tracker: issue },
      { kind: "TrackerLink", work_id: b.work_id, tracker: card },
    ];
    const board = renderPool(replayTransactions(h.commit(h.submit([], [a, b]), h.projector, "tracker_link", { operations }, operations)), "default");
    expect(board).toContain(`\n| #9 \`${a.work_id.slice(0, 8)}\` P3 |  |  |\n`);
    expect(board).toContain(`\n| \`${b.work_id.slice(0, 8)}\` P3 |  |  |\n`);
  });
});
