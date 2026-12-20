// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "module";

const req = createRequire(import.meta.url);
const { createGitHubStore } = req("./work_queue_github_store.cjs");
const { createQueueStore } = req("./work_queue_store.cjs");
const { openQueue } = req("./work_queue.cjs");
const { createGitHubFake } = req("./work_queue_github_store.test_helpers.cjs");

const REPOSITORY = "octo/queue";
const producer = { role: "producer", repository: REPOSITORY };

function setup() {
  const fake = createGitHubFake();
  const store = createGitHubStore({ request: fake.request, owner: "octo", repo: "queue", branch: "work-queue" });
  return { fake, store, queueStore: createQueueStore({ store, repository: REPOSITORY, now: () => 1000 }) };
}

/**
 * @param {ReturnType<typeof createGitHubFake>} fake
 * @param {string} key
 */
function queueOf(fake, key = "a") {
  const store = createGitHubStore({ request: fake.request, owner: "octo", repo: "queue", branch: "work-queue" });
  const queue = openQueue({ store, repository: REPOSITORY, actor: producer, now: () => 1000 });
  return { queue, work: { payload: { key }, graph_id: "g", node_key: key, pool: "default", worker_profile: "w", priority: 3 } };
}

/** @param {string} ledger */
const lines = ledger =>
  ledger
    .split("\n")
    .filter(Boolean)
    .map(line => JSON.parse(line));

describe("work_queue_github_store", () => {
  it("reads an absent branch as an empty queue", async () => {
    const { store, queueStore } = setup();
    expect(await store.head()).toBe("");
    const snapshot = await queueStore.read();
    expect(snapshot.head).toBe("");
    expect(snapshot.state.repository).toBe(REPOSITORY);
    expect(Object.keys(snapshot.state.works)).toEqual([]);
  });

  it("refuses to treat the queue as absent when the repository is unreadable", async () => {
    const { fake, queueStore } = setup();
    fake.faults.repositoryReadable = false;
    await expect(queueStore.read()).rejects.toMatchObject({ code: "repository_unavailable" });
  });

  it("creates the branch ref with the first write", async () => {
    const { fake, queueStore } = setup();
    const { queue, work } = queueOf(fake);
    const publication = await queue.submitWork(work);
    expect(publication).toMatchObject({ committed: true, recovered: false, operations: 1 });
    expect(fake.calls.filter(call => call.method === "POST" && call.path.endsWith("/git/refs"))).toHaveLength(1);
    expect(fake.refs.get("heads/work-queue")).toBe(publication.head);
    const snapshot = await queueStore.read();
    expect(snapshot.head).toBe(publication.head);
    expect(snapshot.state.works[publication.work_ids[0]].state).toBe("available");
    expect(lines(fake.ledger())).toHaveLength(1);
  });

  it("rejects a second writer on the same parent with publication_conflict", async () => {
    const { fake, store } = setup();
    await queueOf(fake).queue.submitWork(queueOf(fake).work);
    const head = await store.head();
    const { tree } = await store.read(head);
    await store.write(head, tree, Buffer.from("first\n"), "first");
    await expect(store.write(head, tree, Buffer.from("second\n"), "second")).rejects.toMatchObject({ code: "publication_conflict" });
  });

  it("re-plans after a lost compare-and-swap and commits once", async () => {
    const { fake, queueStore } = setup();
    const first = queueOf(fake, "a");
    await first.queue.submitWork(first.work);
    const concurrent = queueOf(fake, "b");
    fake.faults.beforeRefUpdate = async () => {
      await concurrent.queue.submitWork(concurrent.work);
    };
    const [id] = Object.keys((await queueStore.read()).state.works);
    /** @type {number[]} */
    const planned = [];
    const publication = await queueStore.publish(producer, "cancel_work", { work_ids: [id], reason: "operator" }, state => {
      planned.push(Object.keys(state.works).length);
      return [{ kind: "WorkCancellation", work_id: id, reason: "operator" }];
    });
    expect(planned).toEqual([1, 2]);
    expect(publication).toMatchObject({ committed: true, recovered: false });
    const commits = lines(fake.ledger());
    expect(commits.map(commit => commit.request.kind)).toEqual(["submit", "submit", "cancel_work"]);
    expect(commits[2].previous).toBe(commits[1].id);
  });

  it("recovers an ambiguous write whose commit landed", async () => {
    const { fake } = setup();
    const first = queueOf(fake, "a");
    await first.queue.submitWork(first.work);
    const second = queueOf(fake, "b");
    fake.faults.lostResponses = 1;
    const publication = await second.queue.submitWork(second.work);
    expect(publication).toMatchObject({ committed: true, recovered: true });
    expect(publication.commit_id).toBe(lines(fake.ledger())[1].id);
    expect(lines(fake.ledger())).toHaveLength(2);
  });

  it("ends eight lost compare-and-swaps with cas_exhausted", async () => {
    const { fake } = setup();
    const first = queueOf(fake, "a");
    await first.queue.submitWork(first.work);
    const second = queueOf(fake, "b");
    fake.faults.conflicts = 8;
    await expect(second.queue.submitWork(second.work)).rejects.toMatchObject({ code: "cas_exhausted" });
    expect(lines(fake.ledger())).toHaveLength(1);
  });
});
