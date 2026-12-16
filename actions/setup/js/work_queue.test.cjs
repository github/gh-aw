import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { WorkQueue } = require("./work_queue.cjs");
const { canonical } = require("./work_queue_codec.cjs");
const { administrator, bind, dispatcher, dispatchNext, fakeQueueGitHub, finish, launch, ledgerText, repository, submit, work } = require("./work_queue_test_helpers.cjs");

describe("WorkQueue", () => {
  it("validates repository in constructor and token in withToken", () => {
    expect(() => new WorkQueue({ githubClient: {}, repository: "invalid" })).toThrow(/repository_scope_invalid/);
    expect(() => WorkQueue.withToken({ repository, token: "" })).toThrow(/repository_unavailable/);
  });

  describe("submit", () => {
    it("skips already-admitted work ids and rejects more than 256 nodes", async () => {
      const a = work("a");
      const b = work("b");
      const { githubClient } = fakeQueueGitHub(ledgerText(submit([], [a])));
      const queue = new WorkQueue({ githubClient, repository });

      const pub = await queue.submit(administrator, [a, b]);
      expect(pub.committed).toBe(true);
      expect(pub.operations).toBe(1);
      expect(pub.work_ids).toEqual([a.work_id, b.work_id]);

      const dup = await queue.submit(administrator, [a]);
      expect(dup.committed).toBe(false);
      expect(dup.operations).toBe(0);

      const tooMany = Array.from({ length: 257 }, (_, i) => work(`n${i}`));
      await expect(queue.submit(administrator, tooMany)).rejects.toMatchObject({ code: "graph_invalid" });
    });
  });

  describe("cancelWork", () => {
    it("enforces strict mode: missing, claimed names dispatch, completed, idempotent same-reason, available emits one op", async () => {
      const wAvail = work("avail");
      const wClaimed = work("claimed");
      const wDone = work("done");
      let log = submit([], [wAvail, wClaimed, wDone]);
      let d1;
      ({ log, decision: d1 } = dispatchNext(log, { max_claims: 1, max_dispatches: 1 }));
      // wAvail was dispatched first; let's finish it so it's completed
      log = launch(log, d1.dispatches[0]);
      log = bind(log, d1.dispatches[0]);
      log = finish(log, d1.dispatches[0]);
      // Dispatch second work (wClaimed) and leave it claimed
      let d2;
      ({ log, decision: d2 } = dispatchNext(log, { max_claims: 1, max_dispatches: 1 }, { ...dispatcher, run_id: "101" }));
      const claimedDispatchId = d2.dispatches[0];

      const { githubClient } = fakeQueueGitHub(ledgerText(log));
      const queue = new WorkQueue({ githubClient, repository });

      // Missing
      await expect(queue.cancelWork(administrator, ["missing_id"], "operator")).rejects.toMatchObject({
        code: "work_missing",
      });

      // Claimed names its dispatch
      await expect(queue.cancelWork(administrator, [wClaimed.work_id], "operator")).rejects.toThrow(new RegExp(`ownership_conflict:.*${claimedDispatchId}`));

      // Completed -> work_terminal
      await expect(queue.cancelWork(administrator, [wAvail.work_id], "operator")).rejects.toMatchObject({
        code: "work_terminal",
      });

      // Available -> emits one op
      const cancelled = await queue.cancelWork(administrator, [wDone.work_id], "operator");
      expect(cancelled.committed).toBe(true);
      expect(cancelled.operations).toBe(1);

      // Already cancelled with same reason -> commits nothing (new actor avoids request_id recovery)
      const repeat = await queue.cancelWork({ role: "administrator", repository, workflow: ".github/workflows/admin.yml", run_id: "999", run_attempt: 1 }, [wDone.work_id], "operator");
      expect(repeat.committed).toBe(false);
      expect(repeat.operations).toBe(0);
    });

    it("availableOnly skips non-available work", async () => {
      const w1 = work("w1");
      const w2 = work("w2");
      let log = submit([], [w1, w2]);
      ({ log } = dispatchNext(log, { max_claims: 1, max_dispatches: 1 })); // claims w1

      const { githubClient } = fakeQueueGitHub(ledgerText(log));
      const queue = new WorkQueue({ githubClient, repository });

      const pub = await queue.cancelWork(administrator, [w1.work_id, w2.work_id, "missing"], "operator", { availableOnly: true });
      expect(pub.committed).toBe(true);
      expect(pub.operations).toBe(1);

      const { state } = await queue.read();
      expect(state.works.get(w1.work_id).state).toBe("claimed");
      expect(state.works.get(w2.work_id).state).toBe("cancelled");
    });
  });

  describe("release", () => {
    it("rejects missing dispatch, no-ops closed dispatch, and applies attempt limits with pool overrides", async () => {
      const wDefault = work("d1", { pool: "default", graph_id: "g-default" });
      const wSpecial = work("s1", { pool: "special", graph_id: "g-special" });
      let log = submit([], [wDefault, wSpecial]);
      let dDef, dSpec;
      ({ log, decision: dDef } = dispatchNext(log, { pool: "default", max_claims: 1, max_dispatches: 1 }));
      ({ log, decision: dSpec } = dispatchNext(log, { pool: "special", max_claims: 1, max_dispatches: 1 }));

      const { githubClient } = fakeQueueGitHub(ledgerText(log));
      const queue = new WorkQueue({ githubClient, repository });

      // Missing dispatch
      await expect(queue.release(administrator, "missing", "operator", { default: 3, pools: {} })).rejects.toMatchObject({
        code: "dispatch_missing",
      });

      // Pool override = 1 exhausts attempts on first release
      const relSpec = await queue.release(administrator, dSpec.dispatches[0], "operator", { default: 3, pools: { special: 1 } });
      expect(relSpec.committed).toBe(true);
      expect(relSpec.operations).toBe(2); // Release + WorkCancellation{attempts_exhausted}

      // Already closed dispatch commits nothing (new actor avoids request_id recovery)
      const relClosed = await queue.release({ role: "administrator", repository, workflow: ".github/workflows/admin.yml", run_id: "998", run_attempt: 1 }, dSpec.dispatches[0], "operator", { default: 3, pools: { special: 1 } });
      expect(relClosed.committed).toBe(false);
      expect(relClosed.operations).toBe(0);

      // Unknown pool (not in pools override) uses default (3), so 1st release does not exhaust
      const relDef = await queue.release(administrator, dDef.dispatches[0], "operator", { default: 3, pools: { special: 1 } });
      expect(relDef.committed).toBe(true);
      expect(relDef.operations).toBe(1); // Release only

      const { state } = await queue.read();
      expect(state.works.get(wSpecial.work_id).state).toBe("cancelled");
      expect(state.works.get(wSpecial.work_id).cancellation_reason).toBe("attempts_exhausted");
      expect(state.works.get(wDefault.work_id).state).toBe("available");
    });
  });

  describe("checkpoint", () => {
    it("returns lines and tip when checkpointed and when skipped", async () => {
      const w1 = work("c1");
      const w2 = work("c2");
      let log = submit([], [w1]);
      log = submit(log, [w2]);
      const { githubClient } = fakeQueueGitHub(ledgerText(log));
      const queue = new WorkQueue({ githubClient, repository });

      const skipped = await queue.checkpoint(administrator, 5);
      expect(skipped.checkpointed).toBe(false);
      expect(skipped.lines).toBe(2);
      expect(skipped.tip).toBe(log[1].id);

      const done = await queue.checkpoint(administrator, 1);
      expect(done.checkpointed).toBe(true);
      expect(done.lines).toBe(2);
      expect(done.tip).toMatch(/^q_/);
      expect(done.tip).not.toBe(log[1].id);
    });
  });

  describe("describe", () => {
    it("produces dispatch_order, dependencies only for available work, priority-then-FIFO eligible order, and gates", () => {
      const wLowPri = work("low", { priority: 5 });
      const wHighPri2 = work("high2", { priority: 1 });
      const wHighPri1 = work("high1", { priority: 1 });
      const gateResource = { kind: "issue", host: "github.com", repository, repository_id: "1", resource_id: "42", number: "42" };
      const wGated = work("gated", {
        priority: 1,
        depends_on: [
          { kind: "work", work_id: wLowPri.work_id },
          { kind: "issue", resource: gateResource, condition: "closed" },
        ],
      });
      let log = submit([], [wLowPri, wHighPri2, wHighPri1, wGated]);
      let d1;
      ({ log, decision: d1 } = dispatchNext(log, { max_claims: 1, max_dispatches: 1 }));
      // wHighPri2 was submitted before wHighPri1 at priority 1, so it is claimed first
      const state = WorkQueue.replayLog(ledgerText(log));
      const desc = WorkQueue.describe(state);

      expect(desc.view.dispatch_order).toEqual([d1.dispatches[0]]);
      // Claimed work is omitted from dependencies
      expect(Object.hasOwn(desc.view.dependencies, wHighPri2.work_id)).toBe(false);
      expect(desc.view.dependencies[wHighPri1.work_id]).toEqual({ ready: true, reason: "ready" });
      expect(desc.view.dependencies[wGated.work_id].ready).toBe(false);
      // Eligible order: priority ascending then FIFO
      expect(desc.view.eligible.default).toEqual([wHighPri1.work_id, wLowPri.work_id]);
      // Gates: aligned with depends_on, "" for work edge, "unobserved" for external edge
      expect(desc.view.gates[wGated.work_id]).toEqual(["", "unobserved"]);
      expect(Object.hasOwn(desc.view.gates, wLowPri.work_id)).toBe(false);
    });
  });

  describe("replaySnapshot", () => {
    it("rejects origin role mismatch with snapshot_invalid and sets repository on empty log", () => {
      const mismatch = canonical({
        version: 6,
        sha: null,
        transactionLog: "",
        origin: { role: "dispatcher", repository, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "1", run_attempt: 1 },
        role: "observer",
        worker: null,
      });
      expect(() => WorkQueue.replaySnapshot(mismatch)).toThrow(/snapshot_invalid/);

      const emptyValid = canonical({
        version: 6,
        sha: null,
        transactionLog: "",
        origin: { role: "observer", repository, workflow: ".github/workflows/observer.lock.yml", run_id: "1", run_attempt: 1 },
        role: "observer",
        worker: null,
      });
      const { envelope, state } = WorkQueue.replaySnapshot(emptyValid);
      expect(state.repository).toBe(repository);
      expect(Object.hasOwn(envelope, "transactionLog")).toBe(false);
      expect(envelope.role).toBe("observer");
    });
  });
});
