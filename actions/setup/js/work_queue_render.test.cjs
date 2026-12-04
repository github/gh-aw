import { describe, expect, it } from "vitest";

const h = require("./work_queue_test_helpers.cjs");
const { replayTransactions } = require("./work_queue_replay.cjs");
const { RENDER_BOARD_ROWS, renderPool } = require("./work_queue_render.cjs");

const GATE = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "70", number: "7" };

describe("work_queue_render renderPool", () => {
  it("renders the kanban board of one pool in issue status columns", () => {
    const a = h.work("a");
    const b = h.work("b", { depends_on: [{ kind: "work", work_id: a.work_id }] });
    const c = h.work('c<"é|', { priority: 1, depends_on: [{ kind: "issue", resource: GATE, condition: "completed" }] });
    const { log } = h.dispatchNext(h.submit([], [a, b, c]));
    const id = work => work.work_id.slice(0, 8);
    expect(renderPool(replayTransactions(log), "default")).toBe(
      ["| Todo (2) | In progress (1) | Done (0) | Not planned (0) |", "| --- | --- | --- | --- |", `| \`${id(c)}\` P1 blocked | \`${id(a)}\` attempt 1 |  |  |`, `| \`${id(b)}\` P3 blocked |  |  |  |`, ""].join("\n")
    );
    expect(renderPool(replayTransactions(log), "other")).toBe("No tasks in pool `other`.\n");
  });

  it("caps each column at 30 rows", () => {
    const works = Array.from({ length: RENDER_BOARD_ROWS + 5 }, (_, index) => h.work(`n${index}`, { graph_id: `g${index}` }));
    const markdown = renderPool(replayTransactions(h.submit([], works)), "default");
    const rows = markdown.split("\n").filter(line => line.startsWith("| ") && !line.startsWith("| Todo") && !line.startsWith("| ---"));
    expect(rows).toHaveLength(RENDER_BOARD_ROWS + 1);
    expect(rows.at(-1)).toBe("| +5 more |  |  |  |");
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
    expect(board).toContain(`\n| #9 \`${a.work_id.slice(0, 8)}\` P3 |  |  |  |\n`);
    expect(board).toContain(`\n| \`${b.work_id.slice(0, 8)}\` P3 |  |  |  |\n`);
  });
});
