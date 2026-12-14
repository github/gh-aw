// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { canonical } = require("./work_queue_codec.cjs");
const { CONVERSION_DEADLINE_MINUTES } = require("./work_queue_limits.cjs");
const { checkpointCommit, parseTransactionLog, replayTransactionLog, serializeProjection } = require("./work_queue_replay.cjs");
const { loadQueue } = require("./work_queue_binding.cjs");
const { convertV5Contents, convertV5Ledger } = require("./work_queue_convert_v5.cjs");

/** Convert a v6 commit list into v5 JSONL bytes (version: 5, and checkpoints omit admitted_at). */
function toV5Ledger(commits) {
  return (
    commits
      .map(commit => {
        const clone = structuredClone(commit);
        clone.version = 5;
        if (clone.operations?.[0]?.kind === "Checkpoint") {
          for (const work of Object.values(clone.operations[0].state.works)) {
            delete work.admitted_at;
          }
        }
        return canonical(clone);
      })
      .join("\n") + "\n"
  );
}

describe("v5 to v6 conversion", () => {
  it("converts a v5 checkpoint plus tail into one v6 Checkpoint, preserving records and stamping 3-day deadlines", () => {
    const a = h.work("a");
    const b = h.work("b");
    const c = h.work("c");
    const tracker = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "101", number: "101" };
    let log = h.submit([], [a, b, c]);
    log = h.commit(log, h.projector, "tracker_link", { operations: [{ kind: "TrackerLink", work_id: a.work_id, tracker }] }, [{ kind: "TrackerLink", work_id: a.work_id, tracker }]);
    const first = h.dispatchNext(log, { max_claims: 1, max_dispatches: 1 });
    log = h.bind(h.launch(first.log, first.decision.dispatches[0], true, h.dispatcher, "7"), first.decision.dispatches[0], h.workerActor("7"));
    const completedLog = h.finish(log, first.decision.dispatches[0], h.workerActor("7"), {}, []);
    const cp = checkpointCommit(replayTransactionLog(h.ledgerText(completedLog)), h.reconciler, 100);
    // Tail after checkpoint: claim b (stays claimed), leave c available.
    const second = h.dispatchNext([cp], { max_claims: 1, max_dispatches: 1 }, { ...h.dispatcher, run_id: "101" });
    const tailLog = h.bind(h.launch(second.log, second.decision.dispatches[0], true, { ...h.dispatcher, run_id: "101" }, "8"), second.decision.dispatches[0], h.workerActor("8"));

    const v5Bytes = toV5Ledger(tailLog);
    const v5State = replayTransactionLog(v5Bytes, { version: 5 });
    const at = 1795099500000;
    const v6Bytes = convertV5Contents(v5Bytes, h.administrator, at);

    const commits = parseTransactionLog(v6Bytes);
    expect(commits).toHaveLength(1);
    expect(commits[0]).toMatchObject({ version: 6, previous: null, request: { kind: "checkpoint" }, operations: [{ kind: "Checkpoint" }] });

    const v6State = replayTransactionLog(v6Bytes);
    // Available and claimed Work get the 3-day conversion deadline; all Work gets admitted_at === at.
    for (const work of v6State.works.values()) {
      expect(work.admitted_at).toBe(at);
      if (work.state === "available" || work.state === "claimed") {
        expect(work.deadline).toBe(CONVERSION_DEADLINE_MINUTES);
      } else {
        expect(work.deadline).toBeUndefined();
      }
    }
    expect(v6State.works.get(a.work_id)).toMatchObject({ state: "completed", tracker });
    expect(v6State.works.get(b.work_id)).toMatchObject({ state: "claimed", deadline: 4320, admitted_at: at });
    expect(v6State.works.get(c.work_id)).toMatchObject({ state: "available", deadline: 4320, admitted_at: at });

    // Claims, Dispatches, trackers, attempts and retained request IDs carry over unchanged.
    const v5Serialized = serializeProjection(v5State);
    const v6Serialized = serializeProjection(v6State);
    expect(v6Serialized.claims).toEqual(v5Serialized.claims);
    expect(v6Serialized.dispatches).toEqual(v5Serialized.dispatches);
    for (const id of Object.keys(v5Serialized.works)) {
      expect(v6Serialized.works[id].attempts).toBe(v5Serialized.works[id].attempts);
      expect(v6Serialized.works[id].tracker).toEqual(v5Serialized.works[id].tracker);
    }
    for (const commit of v5State.transactions) {
      expect(v6State.requests.has(commit.request.id)).toBe(true);
    }
  });

  it("converts on loadQueue for dispatcher, rejects worker, and is a no-op on a second convertV5Ledger call", async () => {
    const log = h.submit([], [h.work("a")]);
    const v5Bytes = toV5Ledger(log);
    const context = { repo: { owner: "owner", repo: "repo" }, runId: 50, runAttempt: 1 };

    // Worker gets unsupported_protocol without modifying the ledger.
    const workerFake = h.fakeQueueGitHub(v5Bytes);
    await expect(loadQueue({ githubClient: workerFake.githubClient, context, role: "worker" })).rejects.toMatchObject({
      code: "unsupported_protocol",
      message: expect.stringContaining("protocol v6 required"),
    });
    expect(workerFake.contents()).toBe(v5Bytes);

    // Dispatcher converts and returns a v6 state.
    const dispatcherFake = h.fakeQueueGitHub(v5Bytes);
    const infos = [];
    const loaded = await loadQueue({ githubClient: dispatcherFake.githubClient, context, role: "dispatcher", core: { info: message => infos.push(message) } });
    expect(loaded.protocol).toBe(6);
    expect(loaded.state.works.get(h.work("a").work_id)).toMatchObject({ state: "available", deadline: 4320 });
    expect(infos).toContain("Work queue: converted the v5 ledger to v6");

    // Second conversion call is a no-op.
    const second = await convertV5Ledger({ githubClient: dispatcherFake.githubClient, owner: "owner", repo: "repo", actor: h.administrator });
    expect(second).toEqual({ converted: false });
  });
});
