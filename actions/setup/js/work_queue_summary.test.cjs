// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { checkpointRestoredKeys, renderWorkQueue, writeUpdateSummary, runSummaryStep } = require("./work_queue_summary.cjs");
const { replay } = require("./work_queue_replay.cjs");
const ledger = require("./work_queue_ledger.test_helpers.cjs");
const { checkpointCommit } = require("./work_queue_checkpoint.cjs");

/** A runtime recording appended summaries and warnings; fail makes writes throw. */
function summaryRuntime(fail = false) {
  const written = /** @type {string[]} */ [];
  const warnings = /** @type {string[]} */ [];
  let buffer = "";
  const summary = {
    addRaw(/** @type {string} */ text) {
      buffer += text;
      return summary;
    },
    async write() {
      if (fail) {
        throw new Error("disk full");
      }
      written.push(buffer);
      buffer = "";
    },
  };
  return { runtime: { env: { GITHUB_SERVER_URL: "https://github.com" }, core: { summary, warning: (/** @type {string} */ m) => warnings.push(m) } }, written, warnings };
}

function submitted() {
  const log = ledger.testSubmit([], ledger.testWork("a"), ledger.testWork("b"));
  const state = replay(log);
  return { state, commit: state.transactions[0] };
}

describe("work_queue_summary", () => {
  it("heads the first update, renders eight, then one capping note", async () => {
    const { runtime, written } = summaryRuntime();
    const { state, commit } = submitted();
    for (let index = 0; index < 11; index++) {
      await writeUpdateSummary(runtime, state, commit, "b".repeat(40), "work-queue");
    }
    expect(written).toHaveLength(9);
    expect(written[0].startsWith("### Work queue updates\n\n")).toBe(true);
    expect(written.slice(1, 8).every(text => text.startsWith("<details>\n<summary>2 tasks added</summary>"))).toBe(true);
    expect(written[8]).toBe("Later work queue changes in this step are not shown here; the ledger history has every change.\n\n");
  });

  it("warns, without failing, when the update summary cannot be written", async () => {
    const { runtime, warnings } = summaryRuntime(true);
    const { state, commit } = submitted();
    await writeUpdateSummary(runtime, state, commit, "b".repeat(40), "work-queue");
    expect(warnings).toEqual(["Queue update committed, but its step summary could not be written. Publication and Claim accounting are unchanged."]);
  });

  it("escapes and truncates display text and degrades links without a trusted server", () => {
    const work = ledger.testWork("a", (/** @type {any} */ w) => (w.node_key = "<b>|`x`" + "y".repeat(60)));
    const log = ledger.testSubmit([], work);
    const state = replay(log);
    const trusted = renderWorkQueue(state, null, "b".repeat(40), "work-queue", "https://github.com");
    expect(trusted).toContain("<code>&lt;b&gt;&#124;&#96;x&#96;" + "y".repeat(41) + "...</code>");
    expect(trusted).toContain('<a href="https://github.com/owner/repo/commits/work-queue">history</a>');
    const untrusted = renderWorkQueue(state, null, "b".repeat(40), "work-queue", "http://evil.example");
    expect(untrusted).not.toContain("<a href=");
    expect(untrusted).toContain("<summary>Work queue now: 1 pending, 0 running, 0 completed, 0 cancelled</summary>");
  });

  it("masks the values ::add-mask:: lines of displayed text register", () => {
    const rendered = renderWorkQueue(submitted().state, null, "b".repeat(40), "q hunter2value\n::add-mask::hunter2value", "https://github.com");
    expect(rendered).toContain("on branch <code>q [redacted] </code>");
    expect(rendered).not.toContain("hunter2value");
  });

  it("finds no checkpoint keys in a ledger without a leading Checkpoint", () => {
    expect(checkpointRestoredKeys(submitted().state, "works")).toEqual([]);
  });

  it("heads a checkpoint as a ledger change and lists restored Work before later Work", () => {
    const prior = replay(ledger.testSubmit([], ledger.testWork("a"), ledger.testWork("b")));
    const checkpoint = checkpointCommit(prior, ledger.TEST_ACTORS.reconciler, 1);
    const state = replay(ledger.testSubmit([checkpoint], ledger.testWork("d"), ledger.testWork("c")));
    expect(checkpointRestoredKeys(state, "works")).toEqual(Object.keys(prior.works).sort());
    const rendered = renderWorkQueue(state, checkpoint, "b".repeat(40), "work-queue", "https://github.com");
    expect(rendered).toContain("<summary>Ledger change recorded</summary>");
    expect(rendered).toContain("| n/a | Ledger operation <code>Checkpoint</code> recorded. | n/a | none |");
    expect([...rendered.matchAll(/\.\.\.<\/code> \/ <code>(\w)<\/code>/g)].map(match => match[1])).toEqual(["b", "a", "d", "c"]);
  });

  it("writes the unavailable summary and fails when the snapshot is unreadable", async () => {
    const { runtime, written, warnings } = summaryRuntime();
    await expect(runSummaryStep(runtime, { snapshot: "/nonexistent/work-queue.snapshot.json" })).rejects.toThrow("Failed to summarize work queue activity");
    expect(warnings).toEqual(["Work queue activity is unavailable; the snapshot or the ledger could not be read."]);
    expect(written).toEqual(["### Work queue activity\n\n<details>\n<summary>Show queue activity</summary>\n\nActivity is unavailable; no queue state is inferred from an unreadable ledger.\n\n</details>\n\n\n"]);
  });
});
