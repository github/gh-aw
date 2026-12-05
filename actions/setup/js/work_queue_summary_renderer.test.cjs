import { afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { MAX_SUMMARY_BYTES, MAX_SUMMARY_ROWS, MAX_UPDATE_SUMMARIES, renderWorkQueue, writeWorkQueueUpdateSummary } = require("./work_queue_summary_renderer.cjs");
const { newState, replayTransactions, serializeProjection } = require("./work_queue_replay.cjs");
const h = require("./work_queue_test_helpers.cjs");

function summaryCore() {
  const summary = { addRaw: vi.fn(), write: vi.fn().mockResolvedValue(undefined) };
  summary.addRaw.mockReturnValue(summary);
  return { info: vi.fn(), warning: vi.fn(), summary };
}

function queue(count = 2) {
  const log = h.submit(
    [],
    Array.from({ length: count }, (_, index) => h.work(`w${index}`))
  );
  return { log, state: replayTransactions(log) };
}

describe("bounded work queue metadata renderer", () => {
  it("shows Work, attempts, Dispatch state and run without payloads", () => {
    const planned = h.dispatchNext(queue().log, { concurrency: 1 });
    const dispatch = planned.decision.dispatches[0];
    const log = h.bind(h.launch(planned.log, dispatch, true, h.dispatcher, "4242"), dispatch, h.workerActor("4242", 2));
    const state = replayTransactions(log);
    const summary = renderWorkQueue(state, log.at(-1));
    expect(summary).toContain("2 Work nodes; 1 open Claims; 1 active Dispatches (0 not yet bound to a run).");
    expect(summary).toContain('<code>bound</code> | <a href="https://github.com/owner/repo/actions/runs/4242/attempts/2"><code>4242</code> attempt 2</a> |');
    expect(summary).toContain("| Work / node | Profile | Priority | Accounting key | Work state | Attempts | Predecessors |");
    expect(summary).not.toContain("w0 task");
    expect(summary).not.toMatch(/barrier|Policy|delivery/i);
  });

  it("escapes Markdown and HTML labels and removes control characters and credential-shaped values", () => {
    const state = structuredClone(queue(1).state);
    const work = [...state.works.values()][0];
    work.node_key = '</details><script>alert("x")</script>|`[link](x)\n\u202e';
    work.worker_profile = "ghp_" + "A".repeat(40);
    work.fairness_key = "key|<img>";
    work.payload.plan = "private task details must never appear";
    const summary = renderWorkQueue(state);
    expect(summary).toContain("&lt;/details&gt;&lt;script&gt;");
    expect(summary).toContain("&#124;");
    expect(summary).toContain("[redacted]");
    for (const hidden of ["<script>", "<img>", "ghp_", "\u202e", "private task details"]) expect(summary).not.toContain(hidden);
    expect(summary.match(/<\/details>/g)).toHaveLength(2);
  });

  it("bounds rows and UTF-8 bytes, preserving complete tables and closing details", () => {
    const state = structuredClone(queue(MAX_SUMMARY_ROWS + 8).state);
    for (const work of state.works.values()) {
      work.node_key = "<>&|`".repeat(48);
      work.worker_profile = "\ud83d\ude00".repeat(256);
      work.fairness_key = '"'.repeat(256);
      work.depends_on = Array.from({ length: 64 }, () => ({ kind: "work", work_id: "x".repeat(256) }));
    }
    const summary = renderWorkQueue(state);
    expect(Buffer.byteLength(summary, "utf8")).toBeLessThanOrEqual(MAX_SUMMARY_BYTES);
    const shown = Number(summary.match(/Showing (\d+) of 40 Work/)[1]);
    expect(shown).toBeGreaterThan(0);
    expect(shown).toBeLessThanOrEqual(MAX_SUMMARY_ROWS);
    expect(summary).toContain("(+60 more)");
    expect(summary).toMatch(/<\/details>\n\n\n$/);
  });

  it("renders the updated node ahead of older rows", () => {
    const { state } = queue(MAX_SUMMARY_ROWS + 2);
    const last = [...state.works.values()].at(-1);
    const summary = renderWorkQueue(state, { id: "focus", request: { kind: "cancel_work" }, operations: [{ kind: "WorkCancellation", work_id: last.work_id }] });
    expect(summary.indexOf(last.work_id.slice(0, 16))).toBeLessThan(summary.indexOf([...state.works.keys()][0].slice(0, 16)));
  });

  it("renders an empty queue", () => {
    const summary = renderWorkQueue(newState());
    expect(summary).toContain("0 Work nodes; 0 open Claims; 0 active Dispatches");
    expect(summary).toMatch(/^<details>\n<summary>Work queue now: no tasks<\/summary>\n\n/);
    expect(summary).toMatch(/<\/details>\n\n\n$/);
  });

  describe("issue-closed event", () => {
    const TRACKER = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "8", number: "8" };
    const planned = h.dispatchNext(h.submit([], [h.work("a", { tracker: TRACKER })]), { max_claims: 1, max_dispatches: 1 });
    const id = planned.decision.dispatches[0];
    const bound = h.bind(h.launch(planned.log, id), id);
    const work = [...replayTransactions(bound).works.values()][0];
    const cancelled = h.release(bound, id, "operator", h.reconciler, [{ kind: "WorkCancellation", work_id: work.work_id, reason: "tracker_closed", claim_id: work.claim_id }]);
    const update = { kind: "TrackerUpdate", work_id: work.work_id, update_id: "9001" };
    const commented = h.commit(cancelled, h.projector, "tracker_link", { operations: [update] }, [update]);
    const ledger = { sha: "a".repeat(40), branch: "work-queue" };
    const s = work.work_id.slice(0, 8);

    afterEach(() => vi.unstubAllEnvs());

    it("gives each ledger change a distinct title and provenance links", () => {
      const first = renderWorkQueue(replayTransactions(cancelled), cancelled.at(-1), ledger);
      const second = renderWorkQueue(replayTransactions(commented), commented.at(-1), { sha: "b".repeat(40), branch: "work-queue" });
      expect(first).toContain(`<summary>Task #8 (${s}) taken back from its worker; task #8 (${s}) cancelled: its tracking issue was closed</summary>`);
      expect(second).toContain(`<summary>Tracking comment recorded for task #8 (${s})</summary>`);
      for (const expected of [
        '<a href="https://github.com/owner/repo/issues/8">#8</a>',
        `<a href="https://github.com/owner/repo/commit/${"a".repeat(40)}"><code>aaaaaaa</code></a>`,
        '<a href="https://github.com/owner/repo/commits/work-queue">history</a>',
        '<a href="https://github.com/owner/repo/actions/runs/300/attempts/1">run 300, attempt 1</a>',
        '<a href="https://github.com/owner/repo/actions/runs/200/attempts/1">worker run 200</a>',
        '<a href="https://github.com/owner/repo/actions/runs/10/attempts/1">added by run 10</a>',
        "**Queue after this change:** 1 task: 0 pending, 0 running, 0 completed, 1 cancelled.",
      ])
        expect(first).toContain(expected);
      expect(second).toContain('<a href="https://github.com/owner/repo/issues/8#issuecomment-9001">comment</a>');
    });

    it("never links unsafe or unverifiable values", () => {
      const state = structuredClone(replayTransactions(cancelled));
      [...state.works.values()][0].tracker.repository = 'x/"><script>';
      const unsafe = renderWorkQueue(state, cancelled.at(-1), ledger);
      expect(unsafe).not.toContain('issues/8"');
      expect(unsafe).not.toContain("<script>");
      const replayed = replayTransactions(cancelled);
      const replayedComment = replayTransactions(commented);
      vi.stubEnv("GITHUB_SERVER_URL", "http://insecure.example");
      const insecure = renderWorkQueue(replayed, cancelled.at(-1), ledger);
      expect(insecure).not.toContain("<a href");
      expect(insecure).toContain("<code>aaaaaaa</code>");
      expect(insecure).toContain("added by run 10");
      expect(insecure).toContain("worker run 200");
      expect(renderWorkQueue(replayedComment, commented.at(-1), ledger)).toContain(" · comment |");
    });

    it.each(['https://example.org"onmouseover="alert(1)', "https://example.org&#34;onmouseover=&#34;alert(1)"])("rejects unsafe hostname %s", server => {
      const state = replayTransactions(cancelled);
      vi.stubEnv("GITHUB_SERVER_URL", server);
      const summary = renderWorkQueue(state, cancelled.at(-1), ledger);
      expect(summary).not.toContain("<a href");
      expect(summary).toContain("added by run 10");
      expect(summary).toContain("worker run 200");
    });

    it.each(["https://github.enterprise.example", "https://127.0.0.1", "https://[::1]"])("links valid server %s", server => {
      const state = replayTransactions(cancelled);
      vi.stubEnv("GITHUB_SERVER_URL", server);
      expect(renderWorkQueue(state, cancelled.at(-1), ledger)).toContain(`<a href="${server}/owner/repo/actions/runs/10/attempts/1">added by run 10</a>`);
    });

    it("escapes invalid provenance labels and omits missing run IDs", () => {
      const state = structuredClone(replayTransactions(cancelled));
      const creator = state.workCreators.get(work.work_id);
      creator.run_id = '<img src=x onerror="bad">';
      state.works.get(work.work_id).subject = { kind: "issue", repository: "owner/<img>", number: "5" };
      const dispatch = [...state.dispatches.values()][0];
      dispatch.run.run_id = '<script>alert("bad")</script>';
      const summary = renderWorkQueue(state, cancelled.at(-1), ledger);
      expect(summary).toContain("added by run &lt;img src=x onerror=&quot;bad&quot;&gt;");
      expect(summary).toContain("worker run &lt;script&gt;alert(&quot;bad&quot;)&lt;/script&gt;");
      expect(summary).toContain("about owner/&lt;img&gt;#5");
      expect(summary).not.toContain("<script>");

      delete creator.run_id;
      delete dispatch.run.run_id;
      const missing = renderWorkQueue(state, cancelled.at(-1), ledger);
      expect(missing).not.toContain("added by run undefined");
      expect(missing).not.toContain("worker run undefined");
    });
  });
});

describe("publication summary writer", () => {
  it("is a no-op outside an Actions summary context", async () => {
    await writeWorkQueueUpdateSummary(undefined, undefined, undefined);
    await writeWorkQueueUpdateSummary({ warning: vi.fn() }, undefined, undefined);
  });

  it("appends to the core summary buffer", async () => {
    const { log, state } = queue();
    const core = summaryCore();
    await writeWorkQueueUpdateSummary(core, state, log.at(-1));
    expect(core.summary.addRaw).toHaveBeenCalledWith(expect.stringContaining("<summary>2 tasks added</summary>"));
    expect(core.summary.addRaw.mock.calls[0][0].startsWith("### Work queue updates\n\n")).toBe(true);
    expect(core.summary.write).toHaveBeenCalledExactlyOnceWith();
    expect(core.warning).not.toHaveBeenCalled();
  });

  it("warns on summary I/O failures without leaking errors or changing state", async () => {
    const { log, state } = queue();
    const core = summaryCore();
    core.summary.write.mockRejectedValue(new Error("private credential and local path"));
    const before = serializeProjection(state);
    await writeWorkQueueUpdateSummary(core, state, log.at(-1));
    expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("Queue update committed"));
    expect(core.warning.mock.calls[0][0]).not.toContain("private credential");
    expect(serializeProjection(state)).toEqual(before);
  });

  it("warns on render failures instead of failing the committed publication", async () => {
    const { log } = queue();
    const core = summaryCore();
    await expect(writeWorkQueueUpdateSummary(core, { dispatches: new Map(), claims: new Map() }, log.at(-1))).resolves.toBeUndefined();
    expect(core.summary.addRaw).not.toHaveBeenCalled();
    expect(core.warning).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("Queue update committed"));
  });

  it("caps repeated intermediate views", async () => {
    const { log, state } = queue();
    const core = summaryCore();
    for (let index = 0; index < MAX_UPDATE_SUMMARIES + 5; index++) await writeWorkQueueUpdateSummary(core, state, log.at(-1));
    expect(core.summary.addRaw).toHaveBeenCalledTimes(MAX_UPDATE_SUMMARIES + 1);
    expect(core.summary.addRaw.mock.calls.at(-1)[0]).toContain("Later work queue changes in this step are not shown here");
    expect(core.summary.addRaw.mock.calls.filter(([markdown]) => markdown.startsWith("### Work queue updates"))).toHaveLength(1);
  });
});
