// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "module";
import { readFileSync } from "fs";

const req = createRequire(import.meta.url);
const { openQueue } = req("./work_queue.cjs");
const { MemoryLedgerStore } = req("./work_queue_memory_store.test_helpers.cjs");
const { hashBytes } = req("./work_queue_codec.cjs");
const { newWork } = req("./work_queue_graph.cjs");
const { claimIdentity, planDispatch } = req("./work_queue_selection.cjs");
const { VERSION } = req("./work_queue_schema.cjs");

// The shared selection fixtures pkg/workqueue/shared_native_fixtures_test.go also runs.
const fixture = JSON.parse(readFileSync(new URL("../../../specs/work-queue/fixtures/selection.json", import.meta.url), "utf8"));

const REPOSITORY = "octo/queue";
const producer = { role: "producer", repository: REPOSITORY };
const dispatcher = { role: "dispatcher", repository: REPOSITORY, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "100", run_attempt: 1 };

/** @param {string[]} names */
const profilesFor = names => Object.fromEntries(names.map(name => [name, { workflow: `.github/workflows/${name}.lock.yml` }]));

describe("shared selection fixtures", () => {
  it("are protocol v6 fixtures", () => {
    expect(fixture.version).toBe(VERSION);
  });

  it.each(fixture.cases.map(/** @param {any} selection */ selection => [selection.name, selection]))("%s", async (_, selection) => {
    const queue = openQueue({ store: new MemoryLedgerStore(), repository: REPOSITORY, actor: producer, now: () => 1000 });
    /** @type {Record<string, string>} */
    const ids = {};
    const works = [];
    for (const node of selection.nodes) {
      const dependsOn = node.after.map(/** @param {string} key */ key => ({ kind: "work", work_id: ids[key] }));
      const work = newWork("graph", node.key, "default", node.profile, node.priority, JSON.stringify({ task: node.key }), dependsOn);
      ids[node.key] = work.work_id;
      works.push(work);
    }
    await queue.submit(works);
    if (selection.open.length > 0) {
      const profiles = profilesFor([...new Set(selection.nodes.map(/** @param {any} node */ node => node.profile))].sort());
      const parameters = { pool: "default", max_claims: 256, max_dispatches: 256, concurrency: 4096, profiles };
      await queue.queueStore.publish(dispatcher, "dispatch_next", parameters, (/** @type {any} */ _state, /** @type {any} */ request) =>
        selection.open.map(
          /** @param {string} key */ key => {
            const { claimId, dispatchId, handle } = claimIdentity(request.id, ids[key]);
            return { kind: "Claim", work_id: ids[key], claim_id: claimId, dispatch_id: dispatchId, handle };
          }
        )
      );
    }
    const { state } = await queue.read();
    const keys = Object.fromEntries(Object.entries(ids).map(([key, id]) => [id, key]));
    const decision = planDispatch(state, { pool: "default", ...selection.parameters, profiles: profilesFor(selection.parameters.profiles) }, "request:selection-fixture");
    expect(decision.operations.map(operation => keys[operation.work_id])).toEqual(selection.expected);
    expect(decision.reason).toBe(selection.reason);
  });
});

describe("blocked_by submission", () => {
  it("places Work blocked by a queued Work in the blocker's graph and pool", async () => {
    const queue = openQueue({ store: new MemoryLedgerStore(), repository: REPOSITORY, actor: producer, now: () => 1000 });
    const blocker = await queue.submitWork({ payload: { task: "a" }, graph_id: "g", node_key: "a", pool: "lane", worker_profile: "w", priority: 5 });
    const [blockerId] = blocker.work_ids;
    const blocked = await queue.submitWork({ payload: { task: "b" }, worker_profile: "w", priority: 1, blocked_by: [blockerId] });
    const [workId] = blocked.work_ids;
    const { state } = await queue.read();
    expect(state.works[workId]).toMatchObject({ graph_id: "g", pool: "lane", node_key: hashBytes(Buffer.from('{"task":"b"}')), depends_on: [{ kind: "work", work_id: blockerId }] });
  });

  it("rejects an unknown blocker", async () => {
    const queue = openQueue({ store: new MemoryLedgerStore(), repository: REPOSITORY, actor: producer, now: () => 1000 });
    await expect(queue.submitWork({ payload: { task: "c" }, worker_profile: "w", priority: 1, blocked_by: ["w_missing"] })).rejects.toMatchObject({ code: "dependency_invalid" });
  });
});
