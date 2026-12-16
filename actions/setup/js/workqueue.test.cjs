// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { parseTransactionLog, replayTransactionLog } = require("./work_queue_replay.cjs");
const { addTasks, collectGarbage, dispatchTasks, main, parseDispatcherConfig, readTasks, removeTasks } = require("./workqueue.cjs");
const sender = require("./send_otlp_span.cjs");
const otlp = require("./otlp.cjs");

const MAINTENANCE_REF = "owner/repo/.github/workflows/agentics-maintenance.yml@refs/heads/main";
const context = { repo: { owner: "owner", repo: "repo" }, runId: 100, runAttempt: 1, payload: {}, ref: "refs/heads/main" };

function policy() {
  return { version: 6, pending_limit: 30, issues: false, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 3, max_attempts: 3 } } };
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
    expect(JSON.parse(core.setOutput.mock.calls.find(([name]) => name === "work_queue_requests")[1])).toMatchObject({ version: 6, success: true, status: "committed" });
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

  it("collects expired and unreachable Work as reconciler before dispatching live Work", async () => {
    const x = h.work("x", { deadline: 1 });
    const y = h.work("y", { depends_on: [{ kind: "work", work_id: x.work_id }] });
    const z = h.work("z");
    const log = h.commit([], h.producer, "submit", { work_ids: [x.work_id, y.work_id, z.work_id] }, [x, y, z], 1);
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    const core = fakeCore();
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 2, retry: 3, frequency: "every 10m" });

    const result = await main({ githubClient: fake.githubClient, context, core, policy: policy() });
    expect(result.success).toBe(true);
    const state = stateOf(fake);
    expect(state.works.get(x.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "deadline_exceeded" });
    expect(state.works.get(y.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "dependency_failed" });
    expect(state.works.get(z.work_id).state).toBe("claimed");
    const cancels = state.transactions.filter(commit => commit.request.kind === "cancel_work");
    expect(cancels).toHaveLength(2);
    expect(cancels.every(commit => commit.actor.role === "reconciler")).toBe(true);
    expect(core.info).toHaveBeenCalledWith("Work queue dispatcher: state gc");
    expect(core.info).toHaveBeenCalledWith("Work queue dispatcher: state dispatch");
    expect(core.info).toHaveBeenCalledWith("Work queue dispatcher: pool default (frequency every 10m); collected 1 expired, 1 unreachable; 1 dispatches");
    expect(core.summary.addRaw).toHaveBeenCalledWith(expect.stringContaining("Work queue garbage collection: 1 expired, 1 unreachable."));
  });

  it("uses one cutoff for deadline selection and dependency planning", async () => {
    const expired = h.work("expired", { deadline: 1 });
    const later = h.work("later", { deadline: 2 });
    const child = h.work("child", { depends_on: [{ kind: "work", work_id: later.work_id }] });
    const log = h.commit([], h.producer, "submit", { work_ids: [expired, later, child].map(work => work.work_id) }, [expired, later, child], 1000);
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    const now = vi.fn().mockReturnValueOnce(61000).mockReturnValue(121000);

    const counts = await collectGarbage({ githubClient: fake.githubClient, context, policy: policy() }, { pool: "default", parallel: 1, retry: 3, frequency: "every 10m" }, now);

    expect(now).toHaveBeenCalledTimes(1);
    expect(counts).toEqual({ deadline_exceeded: 1, dependency_failed: 0 });
    expect(stateOf(fake).works.get(later.work_id).state).toBe("available");
    expect(stateOf(fake).works.get(child.work_id).state).toBe("available");
  });

  it("does not treat a concurrently released expired predecessor as cancelled", async () => {
    const claimed = h.work("claimed", { deadline: 1, priority: 1 });
    const child = h.work("child", { depends_on: [{ kind: "work", work_id: claimed.work_id }] });
    const expired = h.work("expired", { deadline: 1 });
    let log = h.commit([], h.producer, "submit", { work_ids: [claimed, child, expired].map(work => work.work_id) }, [claimed, child, expired], 1000);
    const dispatch = h.dispatchNext(log, { max_claims: 1, max_dispatches: 1, concurrency: 1 });
    log = dispatch.log;
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    fake.state.beforeUpdate = () => fake.install(h.ledgerText(h.release(log, dispatch.decision.dispatches[0])));

    const counts = await collectGarbage({ githubClient: fake.githubClient, context, policy: policy() }, { pool: "default", parallel: 1, retry: 3, frequency: "every 10m" }, () => 61000);

    expect(counts).toEqual({ deadline_exceeded: 1, dependency_failed: 0 });
    const state = stateOf(fake);
    expect(state.works.get(expired.work_id).state).toBe("cancelled");
    expect(state.works.get(claimed.work_id).state).toBe("available");
    expect(state.works.get(child.work_id).state).toBe("available");
  });

  it("replans dependent cancellations safely after a concurrent release on CAS retry", async () => {
    const claimed = h.work("claimed", { deadline: 1, priority: 1 });
    const child = h.work("child", { depends_on: [{ kind: "work", work_id: claimed.work_id }] });
    const failed = h.work("failed");
    const dependent = h.work("dependent", { depends_on: [{ kind: "work", work_id: failed.work_id }] });
    const descendant = h.work("descendant", { depends_on: [{ kind: "work", work_id: dependent.work_id }] });
    let log = h.commit([], h.producer, "submit", { work_ids: [claimed, child, failed, dependent, descendant].map(work => work.work_id) }, [claimed, child, failed, dependent, descendant], 1000);
    const dispatch = h.dispatchNext(log, { max_claims: 1, max_dispatches: 1, concurrency: 1 });
    log = h.commit(dispatch.log, h.producer, "cancel_work", { work_ids: [failed.work_id], reason: "operator" }, [{ kind: "WorkCancellation", work_id: failed.work_id, reason: "operator" }], 1000);
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    fake.state.beforeUpdate = () => fake.install(h.ledgerText(h.release(parseTransactionLog(fake.contents()), dispatch.decision.dispatches[0])));

    const counts = await collectGarbage({ githubClient: fake.githubClient, context, policy: policy() }, { pool: "default", parallel: 1, retry: 3, frequency: "every 10m" }, () => 61000);

    expect(fake.state.updates).toBeGreaterThan(1);
    expect(counts).toEqual({ deadline_exceeded: 0, dependency_failed: 2 });
    const state = stateOf(fake);
    expect(state.works.get(claimed.work_id).state).toBe("available");
    expect(state.works.get(child.work_id).state).toBe("available");
    expect(state.works.get(dependent.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "dependency_failed" });
    expect(state.works.get(descendant.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "dependency_failed" });
  });

  it("dispatches fresh Work with a future deadline instead of cancelling it", async () => {
    const fresh = h.work("fresh", { deadline: 4320 });
    const log = h.commit([], h.producer, "submit", { work_ids: [fresh.work_id] }, [fresh], Date.now());
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    const core = fakeCore();
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 1, retry: 3, frequency: "every 10m" });

    const result = await main({ githubClient: fake.githubClient, context, core, policy: policy() });
    expect(result.success).toBe(true);
    expect(stateOf(fake).works.get(fresh.work_id).state).toBe("claimed");
  });

  it("warns and still dispatches when garbage collection fails", async () => {
    const x = h.work("x", { deadline: 1 });
    const z = h.work("z");
    const log = h.commit([], h.producer, "submit", { work_ids: [x.work_id, z.work_id] }, [x, z], 1);
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    const origUpdateRef = fake.githubClient.rest.git.updateRef;
    let failedOnce = false;
    fake.githubClient.rest.git.updateRef = async input => {
      if (!failedOnce) {
        failedOnce = true;
        const error = new Error("forbidden");
        error.status = 403;
        throw error;
      }
      return origUpdateRef(input);
    };
    const core = fakeCore();
    process.env.GH_AW_WORK_QUEUE_DISPATCHER = JSON.stringify({ pool: "default", parallel: 2, retry: 3, frequency: "every 10m" });

    const result = await main({ githubClient: fake.githubClient, context, core, policy: policy() });
    expect(result.success).toBe(true);
    expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("Work queue garbage collection failed"));
    expect(stateOf(fake).works.get(z.work_id).state).toBe("claimed");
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
});

describe("workqueue dispatcher telemetry", () => {
  const TRACE_ID = "a".repeat(32);
  const PARENT_SPAN_ID = "b".repeat(16);
  const PREFIX = "gh-aw.work_queue.";
  const dispatcher = { pool: "default", parallel: 2, retry: 3, frequency: "every 10m" };
  let mirrors;

  const tickSpans = () => mirrors.map(payload => payload.resourceSpans[0].scopeSpans[0].spans[0]).filter(span => span.name === "work_queue.dispatch.run");
  const attributesOf = span => Object.fromEntries(span.attributes.map(({ key, value }) => [key, Object.values(value)[0]]));
  const queueOf = keys =>
    h.fakeQueueGitHub(
      h.ledgerText(
        h.submit(
          [],
          keys.map(key => h.work(key))
        )
      )
    );

  beforeEach(() => {
    mirrors = [];
    vi.stubEnv("GITHUB_AW_OTEL_TRACE_ID", TRACE_ID);
    vi.stubEnv("GITHUB_AW_OTEL_PARENT_SPAN_ID", PARENT_SPAN_ID);
    vi.spyOn(sender, "appendToOTLPJSONL").mockImplementation(payload => mirrors.push(payload));
    vi.spyOn(sender, "sendOTLPToAllEndpoints").mockResolvedValue(undefined);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
  });

  it("emits one tick span of counts without Work, Dispatch, or payload content", async () => {
    const fake = queueOf(["private task a", "private task b", "private task c"]);

    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, dispatcher);

    const spans = tickSpans();
    expect(spans).toHaveLength(1);
    expect(spans[0]).toMatchObject({ traceId: TRACE_ID, parentSpanId: PARENT_SPAN_ID, status: { code: 0 } });
    expect(attributesOf(spans[0])).toEqual({
      [`${PREFIX}operation`]: "dispatch",
      [`${PREFIX}pool`]: "default",
      [`${PREFIX}dispatch.budget`]: 2,
      [`${PREFIX}dispatch.count`]: 2,
      [`${PREFIX}dispatch.launched`]: 2,
      [`${PREFIX}dispatch.launch_failed`]: 0,
    });
    const encoded = JSON.stringify(spans);
    for (const work of stateOf(fake).works.values()) {
      expect(encoded).not.toContain(work.work_id);
      expect(encoded).not.toContain(work.payload.task);
    }
    expect(receipt.launches).toHaveLength(2);
    for (const launch of receipt.launches) expect(encoded).not.toContain(launch.dispatch_id);
  });

  it("forwards the tick's trace and setup span to every launched worker", async () => {
    const fake = queueOf(["a", "b", "c"]);

    await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, dispatcher);

    expect(fake.posts).toHaveLength(2);
    for (const post of fake.posts) {
      expect(Object.keys(post.inputs)).toEqual(["work_queue_assignment", "aw_context"]);
      expect(JSON.parse(post.inputs.aw_context)).toEqual({ otel_trace_id: TRACE_ID, otel_parent_span_id: PARENT_SPAN_ID });
    }
  });

  it("counts a failed launch without failing the tick span", async () => {
    const fake = queueOf(["a"]);
    fake.githubClient.rest.actions.createWorkflowDispatch = vi.fn(async () => {
      throw Object.assign(new Error("Unprocessable"), { status: 422 });
    });

    await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, dispatcher);

    const [span] = tickSpans();
    expect(span.status.code).toBe(0);
    expect(attributesOf(span)).toMatchObject({ [`${PREFIX}dispatch.count`]: 1, [`${PREFIX}dispatch.launched`]: 0, [`${PREFIX}dispatch.launch_failed`]: 1 });
  });

  it("marks the span failed with the error code and rethrows the queue error", async () => {
    const fake = queueOf(["a"]);

    await expect(dispatchTasks({ githubClient: fake.githubClient, context }, dispatcher)).rejects.toMatchObject({ code: "policy_missing" });

    const spans = tickSpans();
    expect(spans).toHaveLength(1);
    expect(spans[0].status.code).toBe(2);
    expect(attributesOf(spans[0])).toEqual({ [`${PREFIX}operation`]: "dispatch", [`${PREFIX}pool`]: "default", [`${PREFIX}error.type`]: "policy_missing" });
    expect(JSON.stringify(spans)).not.toContain("compiled policy environment");
  });

  it.each(["", "invalid", "0".repeat(32)])("dispatches without a span when the trace ID is %j", async traceId => {
    vi.stubEnv("GITHUB_AW_OTEL_TRACE_ID", traceId);
    const fake = queueOf(["a", "b", "c"]);

    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, dispatcher);

    expect(receipt.dispatches).toBe(2);
    expect(receipt.launches.map(launch => launch.state)).toEqual(["started", "started"]);
    expect(mirrors).toHaveLength(0);
  });

  it("completes the tick when span emission fails", async () => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "https://collector.example.com" }]));
    sender.sendOTLPToAllEndpoints.mockImplementation(async (_endpoints, payload) => {
      if (payload.resourceSpans[0].scopeSpans[0].spans[0].name === "work_queue.dispatch.run") throw new Error("https://secret.example.com?token=x");
      return [];
    });
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const stderr = vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    const fake = queueOf(["a", "b", "c"]);

    const receipt = await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, dispatcher);

    expect(receipt.dispatches).toBe(2);
    expect([...stateOf(fake).dispatches.values()].map(dispatch => dispatch.state)).toEqual(["started", "started"]);
    expect(warn.mock.calls.flat().join(" ")).not.toContain("secret");
    expect(stderr.mock.calls.flat().join(" ")).not.toContain("secret");
  });

  it("uses a short export deadline without retries for the tick", async () => {
    vi.stubEnv("GH_AW_OTLP_ENDPOINTS", JSON.stringify([{ url: "https://collector.example.com" }]));
    const fake = queueOf(["a"]);
    await dispatchTasks({ githubClient: fake.githubClient, context, policy: policy() }, dispatcher);
    expect(sender.sendOTLPToAllEndpoints).toHaveBeenCalledWith(expect.any(Array), expect.objectContaining({ resourceSpans: expect.any(Array) }), expect.objectContaining({ timeoutMs: 2000, maxRetries: 0, onError: expect.any(Function) }));
  });

  it("bounds and sanitizes a real exporter failure", async () => {
    sender.sendOTLPToAllEndpoints.mockRestore();
    for (const key of ["HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"]) vi.stubEnv(key, "");
    const warn = vi.spyOn(console, "warn").mockImplementation(() => {});
    const stderr = vi.spyOn(process.stderr, "write").mockImplementation(() => true);
    const fetch = vi.fn(
      (_url, options) =>
        new Promise((_resolve, reject) => {
          options.signal.addEventListener("abort", () => reject(new Error("https://secret.example.com?token=x")));
        })
    );
    vi.stubGlobal("fetch", fetch);
    try {
      await otlp.logSpan("work_queue.dispatch", {}, { endpoint: "https://collector.example.com", timeoutMs: 20, maxRetries: 0, onError: () => {} });
      expect(fetch).toHaveBeenCalledTimes(1);
      expect(warn.mock.calls.flat().join(" ")).not.toContain("secret");
      expect(stderr.mock.calls.flat().join(" ")).not.toContain("secret");
    } finally {
      vi.unstubAllGlobals();
    }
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
