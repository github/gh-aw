// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { replayTransactionLog } = require("./work_queue_replay.cjs");
const { addTasks, dispatchTasks, main, parseDispatcherConfig, readTasks, removeTasks } = require("./workqueue.cjs");

const MAINTENANCE_REF = "owner/repo/.github/workflows/agentics-maintenance.yml@refs/heads/main";
const context = { repo: { owner: "owner", repo: "repo" }, runId: 100, runAttempt: 1, payload: {}, ref: "refs/heads/main" };

function policy() {
  return { version: 5, pending_limit: 30, issues: false, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 3, per_account_limit: 0, max_attempts: 3 } } };
}

function fakeCore() {
  return { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn(async () => undefined) } };
}

function stateOf(fake) {
  return replayTransactionLog(fake.contents());
}

const savedEnv = {};

beforeEach(() => {
  for (const key of ["GITHUB_WORKFLOW_REF", "GITHUB_REF", "GH_AW_WORK_QUEUE_ROLE", "GH_AW_WORK_QUEUE_POLICY", "GH_AW_WORK_QUEUE_DISPATCHER"]) savedEnv[key] = process.env[key];
  process.env.GITHUB_WORKFLOW_REF = MAINTENANCE_REF;
  delete process.env.GITHUB_REF;
  delete process.env.GH_AW_WORK_QUEUE_ROLE;
  delete process.env.GH_AW_WORK_QUEUE_POLICY;
  delete process.env.GH_AW_WORK_QUEUE_DISPATCHER;
});

afterEach(() => {
  for (const [key, value] of Object.entries(savedEnv)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
});

describe("workqueue dispatcher", () => {
  it("claims and launches up to parallel Work without touching Issues", async () => {
    const works = ["a", "b", "c", "d"].map(key => h.work(key));
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], works)));
    const rest = fake.githubClient.rest;
    const accessed = new Set();
    fake.githubClient.rest = new Proxy(rest, {
      get(target, key) {
        accessed.add(key);
        return target[key];
      },
    });
    const post = vi.spyOn(rest.actions, "createWorkflowDispatch");
    const core = fakeCore();
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 2, retry: 3, frequency: "every 10m" });

    const result = await main({ githubClient: fake.githubClient, context, core, policy: policy() });

    expect(post).toHaveBeenCalledTimes(2);
    const state = stateOf(fake);
    expect(works.map(node => state.works.get(node.work_id).state)).toEqual(["claimed", "claimed", "available", "available"]);
    expect([...state.dispatches.values()].map(dispatch => dispatch.state)).toEqual(["started", "started"]);
    expect(result.success).toBe(true);
    expect(JSON.parse(core.setOutput.mock.calls.find(([name]) => name === "work_queue_requests")[1])).toMatchObject({ version: 5, success: true, status: "committed" });
    expect(accessed.has("issues")).toBe(false);
  });

  it("refreshes Issue projections after the tick when mirroring is enabled", async () => {
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [h.work("a")])));
    const listed = vi.fn(async () => {
      throw new Error("issues unavailable");
    });
    fake.githubClient.rest.issues = { listForRepo: listed };
    const core = fakeCore();
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 1, retry: 3, frequency: "every 10m" });

    const result = await main({ githubClient: fake.githubClient, context, core, policy: { ...policy(), issues: { label: "work", title_prefix: "[WQ]", orphaned_after_days: 30 } } });

    expect(result.success).toBe(true);
    expect(stateOf(fake).works.get(h.work("a").work_id).state).toBe("claimed");
    expect(listed).toHaveBeenCalled();
    expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("issues unavailable"));
  });

  it("uses parallel as the tick budget without replacing pool concurrency", async () => {
    const works = ["existing", "next", "later"].map(key => h.work(key));
    let log = h.submit([], works);
    log = h.dispatchNext(log, { max_claims: 1, max_dispatches: 1, concurrency: 1 }).log;
    const fake = h.fakeQueueGitHub(h.ledgerText(log));

    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, { pool: "default", parallel: 1, retry: 3, frequency: "every 10m" });

    expect(receipt.dispatches).toBe(1);
    expect([...stateOf(fake).works.values()].filter(work => work.state === "claimed")).toHaveLength(2);
  });

  it.each([
    [1, 1, ["claimed", "claimed", "available", "available"]],
    [4, 2, ["claimed", "claimed", "claimed", "available"]],
  ])("respects pool concurrency with parallel %i and an existing live claim", async (parallel, dispatches, expectedStates) => {
    const works = ["a", "b", "c", "d"].map(key => h.work(key));
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], works)));
    await dispatchTasks({ githubClient: fake.githubClient, context: { ...context, runId: 99 }, policy: policy() }, { pool: "default", parallel: 1, retry: 3, frequency: "every 5m" });

    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, { pool: "default", parallel, retry: 3, frequency: "every 5m" });

    expect(receipt.dispatches).toBe(dispatches);
    expect(fake.posts).toHaveLength(1 + dispatches);
    const state = stateOf(fake);
    expect(works.map(node => state.works.get(node.work_id).state)).toEqual(expectedStates);
  });

  it.each([
    [1, 3, { state: "cancelled", cancellation_reason: "attempts_exhausted" }],
    [2, 3, { state: "available", attempts: 1 }],
    [3, 1, { state: "cancelled", cancellation_reason: "attempts_exhausted" }],
  ])("applies retry %i with pool max_attempts %i to launch_failed releases", async (retry, maxAttempts, expected) => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const poolPolicy = policy();
    poolPolicy.pools.default.max_attempts = maxAttempts;
    fake.githubClient.rest.actions.createWorkflowDispatch = vi.fn(async () => {
      throw Object.assign(new Error("Unprocessable"), { status: 422 });
    });

    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: poolPolicy }, { pool: "default", parallel: 1, retry, frequency: "every 5m" });

    expect(receipt.launches).toEqual([{ dispatch_id: expect.stringMatching(/^d_/), state: "launch_failed", reason: "http_4xx" }]);
    expect(stateOf(fake).works.get(node.work_id)).toMatchObject(expected);
  });

  it("commits nothing and creates no branch when the queue is absent", async () => {
    const fake = h.fakeQueueGitHub();
    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, { pool: "default", parallel: 2, retry: 3, frequency: "every 10m" });
    expect(receipt.dispatches).toBe(0);
    expect(fake.contents()).toBeUndefined();
  });

  it("cancels Work whose Pending card was removed before claiming in a project pool", async () => {
    const node = h.work("a");
    const tracker = { kind: "project_item", host: "github.com", repository: "owner/repo", repository_id: "77", resource_id: "PVTI_gone", number: "4" };
    const link = [{ kind: "TrackerLink", work_id: node.work_id, tracker }];
    const fake = h.fakeQueueGitHub(h.ledgerText(h.commit(h.submit([], [node]), h.projector, "tracker_link", { operations: link }, link)));
    const options = ["Pending", "Running", "Done", "Cancelled"].map(name => ({ id: `opt_${name}`, name, color: "GRAY", description: "" }));
    const graphql = vi.fn(async (query, variables) => {
      if (query.includes("projectsV2("))
        return { repository: { projectsV2: { pageInfo: { hasNextPage: false }, nodes: [{ id: "PVT_4", number: 4, title: "Work queue: default", closed: false, viewerCanUpdate: true, field: { id: "PVTSSF_4", options } }] } } };
      if (query.includes("nodes(ids")) throw Object.assign(new Error("Could not resolve"), { errors: [{ type: "NOT_FOUND" }], data: { nodes: variables.ids.map(() => null) } });
      throw new Error(`unexpected query ${query}`);
    });
    const projectPolicy = policy();
    projectPolicy.pools.default.mode = "project";
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 2, retry: 3, frequency: "every 10m" });

    const result = await main({ githubClient: fake.githubClient, context, core: fakeCore(), policy: projectPolicy, projectClient: { graphql } });

    expect(fake.posts).toHaveLength(0);
    expect(JSON.parse(JSON.stringify(result))).toMatchObject({ success: true });
    expect(stateOf(fake).works.get(node.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "tracker_closed" });
  });

  it("never calls the Projects API for an issue-mode pool", async () => {
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [h.work("a")])));
    const graphql = vi.fn();
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 1, retry: 3, frequency: "every 10m" });
    await main({ githubClient: fake.githubClient, context, core: fakeCore(), policy: policy(), projectClient: { graphql } });
    expect(fake.posts).toHaveLength(1);
    expect(graphql).not.toHaveBeenCalled();
  });
});

describe("workqueue task API", () => {
  it("adds tasks and reads them back filtered by state", async () => {
    const fake = h.fakeQueueGitHub();
    const target = { githubClient: fake.githubClient, context, policy: policy() };
    const added = await addTasks(target, [{ payload: { task: "one" } }, { payload: { task: "two" } }]);
    expect(added.work_ids).toHaveLength(2);
    expect(added.request_id).toEqual(expect.any(String));

    const snapshot = await readTasks(target);
    expect(snapshot.sha).toEqual(expect.any(String));
    expect(snapshot.tasks.map(task => [task.work_id, task.state, task.payload])).toEqual([
      [added.work_ids[0], "available", { task: "one" }],
      [added.work_ids[1], "available", { task: "two" }],
    ]);
    expect((await readTasks(target, { state: "claimed" })).tasks).toEqual([]);
  });

  it("reads an absent queue as empty", async () => {
    const fake = h.fakeQueueGitHub();
    expect(await readTasks({ githubClient: fake.githubClient, context })).toEqual({ sha: null, tasks: [] });
  });

  it("cancels available Work and reports unknown Work as skipped", async () => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const result = await removeTasks({ githubClient: fake.githubClient, context }, [node.work_id, "w_missing"]);
    expect(result).toEqual({ removed: [node.work_id], skipped: [{ work_id: "w_missing", state: "unknown" }] });
    expect(stateOf(fake).works.get(node.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "operator" });
  });

  it("never releases claimed Work", async () => {
    const [first, second] = [h.work("a"), h.work("b")];
    const { log } = h.dispatchNext(h.submit([], [first, second]), { max_claims: 1, max_dispatches: 1 });
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    expect(stateOf(fake).works.get(first.work_id).state).toBe("claimed");

    const result = await removeTasks({ githubClient: fake.githubClient, context }, [first.work_id, second.work_id]);

    expect(result).toEqual({ removed: [second.work_id], skipped: [{ work_id: first.work_id, state: "claimed" }] });
    expect(stateOf(fake).works.get(first.work_id).state).toBe("claimed");
  });

  it("reports Work another request already cancelled as skipped", async () => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    await removeTasks({ githubClient: fake.githubClient, context }, [node.work_id]);

    const again = await removeTasks({ githubClient: fake.githubClient, context: { ...context, runId: 101 } }, [node.work_id]);

    expect(again).toEqual({ removed: [], skipped: [{ work_id: node.work_id, state: "cancelled" }] });
  });

  it("resolves an own-repository Issue dependency submitted without IDs", async () => {
    const fake = h.fakeQueueGitHub();
    fake.githubClient.rest.repos.get = async () => ({ status: 200, data: { full_name: "owner/repo", id: 1, default_branch: "main", size: 1 } });
    fake.githubClient.rest.issues = { get: async () => ({ status: 200, data: { id: 55, number: 5, state: "open", state_reason: null } }) };
    const resource = { kind: "issue", host: "github.com", repository: "owner/repo", number: "5" };

    const added = await addTasks({ githubClient: fake.githubClient, context, policy: policy() }, [{ payload: { task: "gated" }, depends_on: [{ kind: "issue", resource, condition: "completed" }] }]);

    const [task] = (await readTasks({ githubClient: fake.githubClient, context })).tasks;
    expect(task.work_id).toBe(added.work_ids[0]);
    expect(task.depends_on).toEqual([expect.objectContaining({ kind: "issue", resource: expect.objectContaining({ repository_id: "1", resource_id: "55", number: "5" }) })]);
  });
});

describe("parseDispatcherConfig", () => {
  const valid = { pool: "reports", parallel: 2, retry: 4, frequency: "daily around 9:00" };

  it("accepts the compiled dispatcher value", () => {
    expect(parseDispatcherConfig(JSON.stringify(valid))).toEqual(valid);
  });

  it.each([
    ["a missing value", undefined],
    ["an extra key", JSON.stringify({ ...valid, extra: true })],
    ["parallel 0", JSON.stringify({ ...valid, parallel: 0 })],
    ["retry 17", JSON.stringify({ ...valid, retry: 17 })],
    ["an expression in frequency", JSON.stringify({ ...valid, frequency: "${{ github.token }}" })],
  ])("rejects %s", (_, raw) => {
    expect(() => parseDispatcherConfig(raw)).toThrow(expect.objectContaining({ code: "dispatcher_invalid" }));
  });
});
