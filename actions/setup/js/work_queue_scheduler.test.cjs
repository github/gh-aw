import { describe, expect, it } from "vitest";
import { createHash } from "node:crypto";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { canonical } = require("./work_queue_codec.cjs");
const { replayTransactions, serializeProjection } = require("./work_queue_replay.cjs");
const { assignmentForDispatch, claimIdentity, planDispatch, validateDispatchParameters } = require("./work_queue_scheduler.cjs");

describe("priority-FIFO planning", () => {
  it("derives Claim and Dispatch identities from the request and Work only", () => {
    const seed = createHash("sha256").update("request:x\nwork-1").digest("hex");
    expect(claimIdentity("request:x", "work-1")).toEqual({ claim_id: `c_${seed}_1`, dispatch_id: `d_${seed}_1`, handle: "h1" });
    const state = replayTransactions(h.submit([], [h.work("a"), h.work("b")]));
    const before = canonical(serializeProjection(state));
    const first = planDispatch(state, h.dispatchParameters(), "request:x");
    expect(planDispatch(state, h.dispatchParameters(), "request:x")).toEqual(first);
    expect(canonical(serializeProjection(state))).toBe(before);
    expect(first.reason).toBe("prefix_complete");
    expect(first.operations.map(operation => operation.work_id)).toEqual([h.work("a").work_id, h.work("b").work_id]);
    expect(new Set(first.dispatches).size).toBe(2);
  });

  it("counts concurrency per pool", () => {
    const other = h.work("o", { graph_id: "other", pool: "other" });
    const planned = h.dispatchNext(h.submit([], [h.work("a"), h.work("b"), other]), { concurrency: 1 });
    expect(planned.decision.operations.map(operation => operation.work_id)).toEqual([h.work("a").work_id]);
    const state = replayTransactions(planned.log);
    expect(planDispatch(state, h.dispatchParameters({ pool: "other", concurrency: 1 }), "request:other").operations.map(operation => operation.work_id)).toEqual([other.work_id]);
    expect(planDispatch(state, h.dispatchParameters({ concurrency: 1 }), "request:more").reason).toBe("capacity_blocked");
  });

  it("validates closed dispatch parameters", () => {
    expect(() => validateDispatchParameters({ ...h.dispatchParameters(), max_bytes: 1 })).toThrow(expect.objectContaining({ code: "request_invalid" }));
    expect(() => validateDispatchParameters({ ...h.dispatchParameters(), concurrency: 0 })).toThrow();
    expect(() => validateDispatchParameters({ ...h.dispatchParameters(), per_account_limit: 0 })).toThrow(expect.objectContaining({ code: "request_invalid" }));
  });
});

describe("worker assignments", () => {
  it("exposes open Claims with payloads and predecessor effects", () => {
    const a = h.work("a");
    const b = h.work("b", { depends_on: [{ kind: "work", work_id: a.work_id }] });
    let planned = h.dispatchNext(h.submit([], [a, b]));
    const first = planned.decision.dispatches[0];
    const effects = [{ kind: "create_issue", resource: { number: 3 } }];
    let log = h.finish(h.bind(h.launch(planned.log, first, true, h.dispatcher, "7"), first, h.workerActor("7")), first, h.workerActor("7"), {}, effects);
    expect(assignmentForDispatch(replayTransactions(log), first)).toEqual({ dispatch_id: first, claims: [] });
    planned = h.dispatchNext(log, {}, { ...h.dispatcher, run_id: "101" });
    log = planned.log;
    const state = replayTransactions(log);
    const dispatch = planned.decision.dispatches[0];
    expect(assignmentForDispatch(state, dispatch)).toEqual({
      dispatch_id: dispatch,
      claims: [
        { handle: "h1", claim_id: state.dispatches.get(dispatch).claims[0], work_id: b.work_id, work: b.payload, result_refs: [{ work_id: a.work_id, result_commit_id: state.works.get(a.work_id).completion_id, descriptor: effects }] },
      ],
    });
    expect(() => assignmentForDispatch(state, "d_missing")).toThrow(expect.objectContaining({ code: "dispatch_missing" }));
  });
});

describe("garbage collection planning", () => {
  it("selects expired and transitively unreachable available Work of one pool only", () => {
    const { garbageWork } = require("./work_queue_scheduler.cjs");
    const a = h.work("a", { deadline: 1 });
    const b = h.work("b", { depends_on: [{ kind: "work", work_id: a.work_id }] });
    const c = h.work("c", { depends_on: [{ kind: "work", work_id: b.work_id }] });
    const fresh = h.work("fresh", { deadline: 10 });
    const noDeadline = h.work("plain");
    const claimedExpired = h.work("claimed", { deadline: 1, priority: 1 });
    const otherPool = h.work("other", { graph_id: "other", pool: "other", deadline: 1 });
    let log = h.commit([], h.producer, "submit", { work_ids: [a, b, c, fresh, noDeadline, claimedExpired, otherPool].map(w => w.work_id) }, [a, b, c, fresh, noDeadline, claimedExpired, otherPool], 1000);
    // Claim claimedExpired so it is in state "claimed" (must not be collected even past its deadline).
    log = h.dispatchNext(log, { max_claims: 1, max_dispatches: 1, concurrency: 1 }).log;
    const state = replayTransactions(log);
    expect(state.works.get(claimedExpired.work_id).state).toBe("claimed");

    expect(garbageWork(state, "default", 60999)).toEqual({ expired: [], unreachable: [] });
    expect(garbageWork(state, "default", 61000)).toEqual({
      expired: [a.work_id],
      unreachable: [],
    });
    expect(garbageWork(state, "other", 61000)).toEqual({ expired: [otherPool.work_id], unreachable: [] });

    log = h.commit(log, h.reconciler, "cancel_work", { work_ids: [a.work_id], reason: "deadline_exceeded" }, [{ kind: "WorkCancellation", work_id: a.work_id, reason: "deadline_exceeded" }], 61000);
    const cancelled = replayTransactions(log);
    expect(garbageWork(cancelled, "default", 61000).unreachable).toEqual([b.work_id, c.work_id]);
    expect(garbageWork(cancelled, "default", 61000, new Set([c.work_id])).unreachable).toEqual([]);
    expect(garbageWork(cancelled, "default", 61000, new Set([b.work_id, c.work_id])).unreachable).toEqual([b.work_id, c.work_id]);
  });
});
