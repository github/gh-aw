// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { canonical } = require("./work_queue_codec.cjs");
const { CONVERSION_DEADLINE_MINUTES, RETAINED_REQUESTS } = require("./work_queue_limits.cjs");
const { applyCommit, buildCommit, checkpointCommit, newRequest, parseTransactionLog, replayTransactionLog, replayTransactions, serializeProjection } = require("./work_queue_replay.cjs");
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
  it("preserves the full v5 projection and inherited request IDs, not the pruned checkpoint projection", () => {
    const a = h.work("a");
    const resource = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "101", number: "101" };
    const b = h.work("b", { depends_on: [{ kind: "issue", resource, condition: "completed" }] });
    const c = h.work("c");
    const initial = h.submit([], [a, b, c]);
    const cp = checkpointCommit(replayTransactionLog(h.ledgerText(initial)), h.reconciler, 100);
    const observation = { kind: "Observation", observation_id: "o-101", resource, condition: "completed", state: "waiting" };
    const first = h.dispatchNext([cp], { max_claims: 1, max_dispatches: 1 }, h.dispatcher, [observation]);
    let tailLog = h.bind(h.launch(first.log, first.decision.dispatches[0], true, h.dispatcher, "7"), first.decision.dispatches[0], h.workerActor("7"));
    tailLog = h.finish(tailLog, first.decision.dispatches[0], h.workerActor("7"), {}, []);
    tailLog = h.commit(tailLog, h.producer, "cancel_work", { work_ids: [b.work_id], reason: "operator" }, [{ kind: "WorkCancellation", work_id: b.work_id, reason: "operator" }]);

    const v5Bytes = toV5Ledger(tailLog);
    const v5State = replayTransactionLog(v5Bytes, { version: 5 });
    const at = 1795099500000;
    const v6Bytes = convertV5Contents(v5Bytes, h.administrator, at);

    const commits = parseTransactionLog(v6Bytes);
    expect(commits).toHaveLength(1);
    expect(commits[0]).toMatchObject({ version: 6, previous: null, request: { kind: "checkpoint" }, operations: [{ kind: "Checkpoint" }] });

    const v6State = replayTransactionLog(v6Bytes);
    // Available Work gets the 3-day conversion deadline; all Work gets admitted_at === at.
    for (const work of v6State.works.values()) {
      expect(work.admitted_at).toBe(at);
      if (work.state === "available") {
        expect(work.deadline).toBe(CONVERSION_DEADLINE_MINUTES);
      } else {
        expect(work.deadline).toBeUndefined();
      }
    }
    expect(v6State.works.get(a.work_id)).toMatchObject({ state: "completed" });
    expect(v6State.works.get(b.work_id)).toMatchObject({ state: "cancelled" });
    expect(v6State.works.get(c.work_id)).toMatchObject({ state: "available", deadline: 4320, admitted_at: at });

    // Even unneeded terminal records, their claims and their orphaned observations survive.
    const v5Serialized = serializeProjection(v5State);
    const snapshot = commits[0].operations[0].state;
    for (const work of Object.values(v5Serialized.works)) {
      work.admitted_at = at;
      if (work.state === "available") work.deadline = CONVERSION_DEADLINE_MINUTES;
    }
    expect(snapshot).toEqual(v5Serialized);
    expect(snapshot.requests).toContain(initial[0].request.id);
    expect(v6State.requests.has(initial[0].request.id)).toBe(true);
    expect(Object.keys(snapshot.observations)).toHaveLength(1);
  });

  it.each(["reserved", "started", "bound"])("blocks conversion of a %s dispatch without writing and permits conversion once settled", async stage => {
    const reserved = h.dispatchNext(h.submit([], [h.work("a")]), { max_claims: 1, max_dispatches: 1 });
    const id = reserved.decision.dispatches[0];
    let log = reserved.log;
    if (stage !== "reserved") log = h.launch(log, id, true, h.dispatcher, "7");
    if (stage === "bound") log = h.bind(log, id, h.workerActor("7"));
    const bytes = toV5Ledger(log);
    const fake = h.fakeQueueGitHub(bytes);
    await expect(convertV5Ledger({ githubClient: fake.githubClient, owner: "owner", repo: "repo", actor: h.administrator })).rejects.toMatchObject({
      code: "unsupported_protocol",
      message: expect.stringContaining("active Claims or Dispatches"),
    });
    expect(fake.state.writes).toBe(0);
    expect(fake.contents()).toBe(bytes);

    const settled = stage === "bound" ? h.finish(log, id, h.workerActor("7")) : h.release(log, id);
    fake.install(toV5Ledger(settled));
    await expect(convertV5Ledger({ githubClient: fake.githubClient, owner: "owner", repo: "repo", actor: h.administrator })).resolves.toMatchObject({ converted: true });
    expect(replayTransactionLog(fake.contents()).dispatches.get(id).state).toBe("closed");
  });

  it("rechecks active ownership after a compare-and-swap conflict", async () => {
    const initial = h.submit([], [h.work("a")]);
    const active = h.dispatchNext(initial, { max_claims: 1, max_dispatches: 1 }).log;
    const activeBytes = toV5Ledger(active);
    const fake = h.fakeQueueGitHub(toV5Ledger(initial));
    fake.state.beforeUpdate = () => fake.install(activeBytes);
    await expect(convertV5Ledger({ githubClient: fake.githubClient, owner: "owner", repo: "repo", actor: h.administrator })).rejects.toMatchObject({ code: "unsupported_protocol" });
    expect(fake.state.writes).toBe(0);
    expect(fake.contents()).toBe(activeBytes);
  });

  it("prioritizes checkpoint and tail requests over inherited IDs at the checkpoint limit", () => {
    const initial = h.submit([], [h.work("a")]);
    const cp = checkpointCommit(replayTransactionLog(h.ledgerText(initial)), h.reconciler, 100);
    const inherited = Array.from({ length: RETAINED_REQUESTS }, (_, index) => `request:old-${String(index).padStart(4, "0")}`);
    cp.operations[0].state.requests = inherited;
    const workId = h.work("a").work_id;
    const log = h.commit([cp], h.producer, "cancel_work", { work_ids: [workId], reason: "operator" }, [{ kind: "WorkCancellation", work_id: workId, reason: "operator" }]);
    const bytes = convertV5Contents(toV5Ledger(log), h.administrator, 100);
    const conversion = parseTransactionLog(bytes)[0];
    const requests = conversion.operations[0].state.requests;
    expect(requests).toHaveLength(RETAINED_REQUESTS);
    expect(requests).toContain(cp.request.id);
    expect(requests).toContain(log[1].request.id);
    expect(requests.filter(id => id.startsWith("request:old-"))).toEqual(inherited.slice(0, RETAINED_REQUESTS - 2));
    const converted = replayTransactionLog(bytes);
    expect(converted.requests.size).toBe(RETAINED_REQUESTS + 1);
    expect(converted.requests.has(conversion.request.id)).toBe(true);
  });

  it("keeps the newest request IDs when the v5 tail exceeds the checkpoint window", () => {
    const log = h.submit([], [h.work("a")]);
    const state = replayTransactions(log);
    const resource = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "101", number: "101" };
    const observation = { kind: "Observation", observation_id: "o-101", resource, condition: "completed", state: "waiting" };
    for (let index = 0; index < RETAINED_REQUESTS + 1; index++) {
      const actor = { ...h.dispatcher, run_id: String(1000 + index) };
      const request = newRequest("dispatch_next", actor, h.dispatchParameters());
      const commit = buildCommit(state, actor, request, [observation], 1);
      applyCommit(state, commit);
      log.push(commit);
    }
    const conversion = parseTransactionLog(convertV5Contents(toV5Ledger(log), h.administrator, 100))[0];
    expect(conversion.operations[0].state.requests).toEqual(
      log
        .slice(-RETAINED_REQUESTS)
        .map(commit => commit.request.id)
        .sort()
    );
    expect(conversion.operations[0].state.requests).not.toContain(log[1].request.id);
  }, 30000);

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
