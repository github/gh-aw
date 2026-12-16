// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { replayTransactionLog } = require("./work_queue_replay.cjs");
const { main, dispatchQueueIntent, launchDispatch, refreshObservations, submitIntent } = require("./work_queue_dispatch.cjs");
const { normalizeSubmitParameters } = require("./work_queue_intents.cjs");
const { continuationChild } = require("./work_queue_graph.cjs");
const { main: activateWorker } = require("./write_work_queue_snapshot.cjs");
const { workerContext, workerQueue } = require("./work_queue_worker.test_helpers.cjs");
const { readInboundWorkQueueAssignment } = require("./aw_context.cjs");
const sender = require("./send_otlp_span.cjs");

const DISPATCHER_REF = "owner/repo/.github/workflows/dispatcher.lock.yml@refs/heads/main";
const WORKER_REF = "owner/repo/.github/workflows/worker.lock.yml@refs/heads/main";

function policy(overrides = {}) {
  return { version: 6, pending_limit: 30, issues: false, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 3, max_attempts: 3 } }, ...overrides };
}

function fakeCore() {
  return { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn(async () => undefined) } };
}

/** The dispatcher's compiled dispatch-workflow config: it may launch only `worker`. */
const CONFIG = { workflows: ["worker"], work_queue_workflows: ["worker"], aw_context_workflows: ["worker"], workflow_files: { worker: ".lock.yml" } };

/** A dispatch-token client over the in-memory Actions API; `createWorkflowDispatch` may be replaced. */
function dispatchClient(createWorkflowDispatch = undefined, actions = h.fakeActions()) {
  return { rest: { actions: { ...actions.actions, ...(createWorkflowDispatch ? { createWorkflowDispatch } : {}) } } };
}

const dispatcherContext = { repo: { owner: "owner", repo: "repo" }, runId: 100, runAttempt: 1, payload: {}, ref: "refs/heads/main" };

/**
 * A dispatch client over the queue fake's own Actions API whose reads of `hiddenRunId` return
 * 404 the first `hiddenReads` times, as for a run GitHub created but does not show yet.
 */
function lateRunClient(fake, hiddenRunId, hiddenReads) {
  const fixture = fake.githubClient.rest.actions;
  let hidden = hiddenReads;
  const createWorkflowDispatch = vi.fn(input => fixture.createWorkflowDispatch(input));
  const getWorkflowRun = vi.fn(async input => {
    if (String(input.run_id) === hiddenRunId && hidden > 0) {
      hidden--;
      throw Object.assign(new Error("Not Found"), { status: 404 });
    }
    return fixture.getWorkflowRun(input);
  });
  return { rest: { actions: { createWorkflowDispatch, getWorkflowRun } } };
}

let directory;
let intentPath;
const savedEnv = {};

beforeEach(() => {
  directory = fs.mkdtempSync(path.join(os.tmpdir(), "wq-dispatch-"));
  intentPath = path.join(directory, "intents.jsonl");
  for (const key of ["GITHUB_WORKFLOW_REF", "GITHUB_REF", "GH_AW_WORK_QUEUE_ROLE", "GH_AW_SAFE_OUTPUTS_STAGED", "GH_AW_WORK_QUEUE_POLICY", "GITHUB_AW_OTEL_TRACE_ID", "GITHUB_AW_OTEL_PARENT_SPAN_ID"]) savedEnv[key] = process.env[key];
  process.env.GITHUB_WORKFLOW_REF = DISPATCHER_REF;
  delete process.env.GITHUB_REF;
  delete process.env.GH_AW_WORK_QUEUE_ROLE;
  delete process.env.GH_AW_SAFE_OUTPUTS_STAGED;
  delete process.env.GH_AW_WORK_QUEUE_POLICY;
  delete process.env.GITHUB_AW_OTEL_TRACE_ID;
  delete process.env.GITHUB_AW_OTEL_PARENT_SPAN_ID;
});

afterEach(() => {
  vi.unstubAllEnvs();
  fs.rmSync(directory, { recursive: true, force: true });
  vi.restoreAllMocks();
  for (const [key, value] of Object.entries(savedEnv)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
});

function stage(...intents) {
  fs.writeFileSync(intentPath, intents.map(intent => JSON.stringify({ version: 6, ...intent }) + "\n").join(""));
}

function stateOf(fake) {
  return replayTransactionLog(fake.contents());
}

describe("dispatcher controls", () => {
  it("claims and launches one worker per Dispatch up to the pool concurrency, recording a run the Actions API shows only after a 404", async () => {
    const works = ["a", "b", "c", "d"].map(key => h.work(key));
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], works)));
    // Same Actions API as the ledger fake; the first read of the third run is a 404.
    const client = lateRunClient(fake, "202", 1);
    const post = client.rest.actions.createWorkflowDispatch;
    const core = fakeCore();
    stage({ intent_id: "dispatch", kind: "dispatch_next", parameters: { pool: "default", max_claims: 4, max_dispatches: 4 } });
    const result = await main({ githubClient: fake.githubClient, dispatchClient: client, context: dispatcherContext, core, policy: policy(), config: CONFIG, intentPath, maxDispatches: 4 });

    expect(result.success).toBe(true);
    expect(result.receipts).toHaveLength(1);
    expect(result.receipts[0].dispatches).toBe(3);
    const { launches } = result.receipts[0];
    expect(launches.map(launch => launch.state)).toEqual(["started", "started", "started"]);
    expect(new Set(launches.map(launch => launch.dispatch_id)).size).toBe(3);
    expect(result.remaining_dispatches).toBe(1);
    expect(core.setFailed).not.toHaveBeenCalled();
    expect(JSON.parse(core.setOutput.mock.calls.find(([name]) => name === "work_queue_requests")[1])).toMatchObject({ version: 6, success: true, status: "committed" });
    expect(post).toHaveBeenCalledTimes(3);
    for (const [parameters] of post.mock.calls) {
      expect(parameters).toMatchObject({ owner: "owner", repo: "repo", workflow_id: "worker.lock.yml", ref: "refs/heads/main" });
      expect(Object.keys(JSON.parse(parameters.inputs.work_queue_assignment))).toEqual(["version", "dispatch_id"]);
    }
    expect(client.rest.actions.getWorkflowRun.mock.calls.map(([parameters]) => parameters.run_id)).toEqual([200, 201, 202, 202]);
    let state = stateOf(fake);
    // Each Dispatch records the exact run its POST created and that run's revision.
    expect([...state.dispatches.values()].map(dispatch => [dispatch.state, dispatch.launch])).toEqual(["200", "201", "202"].map(run_id => ["started", { run_id, revision: h.WORKER_REVISION }]));
    expect(works.map(node => state.works.get(node.work_id).state)).toEqual(["claimed", "claimed", "claimed", "available"]);
    // The Claim behind run 202 stays open with no attempt consumed.
    const third = [...state.dispatches.values()].find(dispatch => dispatch.launch.run_id === "202");
    const thirdWork = state.claims.get(third.claims[0]).work_id;
    expect(state.works.get(thirdWork)).toMatchObject({ state: "claimed", attempts: 0 });

    // Run 202 activates against the same ledger and binds that Claim.
    process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
    const workerCore = fakeCore();
    const snapshot = await activateWorker({ githubClient: fake.githubClient, context: workerContext(third.dispatch_id, "202", 1), core: workerCore, role: "worker", snapshotPath: path.join(directory, "snapshot.json") });
    expect(snapshot.worker).toMatchObject({ dispatch_id: third.dispatch_id, claims: [expect.objectContaining({ work_id: thirdWork })] });
    expect(workerCore.setOutput).toHaveBeenCalledWith("work_queue_assignment_settled", "false");
    state = stateOf(fake);
    expect(state.dispatches.get(third.dispatch_id)).toMatchObject({ state: "bound", run: { run_id: "202", run_attempt: 1 } });
  }, 15000);

  it.each([
    ["complete", text => ({ GH_AW_WORK_QUEUE_POLICY: text })],
    ["chunked", text => ({ GH_AW_WORK_QUEUE_POLICY_PARTS: "2", GH_AW_WORK_QUEUE_POLICY_0: text.slice(0, 40), GH_AW_WORK_QUEUE_POLICY_1: text.slice(40) })],
  ])("grants Claims only for workers in the compiled dispatch-workflow allowlist (%s policy env)", async (_, transport) => {
    const compiled = policy({ workers: ["alpha", "beta"], pools: { default: { concurrency: 3, max_attempts: 3 }, reports: { concurrency: 1, max_attempts: 2 } } });
    // Submission defaults to the first approved worker, alpha; only beta is on this dispatcher's allowlist.
    const [foreign, own] = normalizeSubmitParameters(
      {
        nodes: [
          { node_key: "foreign", pool: "reports", priority: 1, payload: {} },
          { node_key: "own", pool: "reports", worker_profile: "beta", payload: {} },
        ],
      },
      compiled
    );
    expect(foreign.worker_profile).toBe("alpha");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [foreign, own])));
    const actions = h.fakeActions();
    const post = vi.spyOn(actions.actions, "createWorkflowDispatch");
    const environment = transport(JSON.stringify(compiled));
    Object.assign(process.env, environment);
    try {
      const receipt = await dispatchQueueIntent({
        githubClient: fake.githubClient,
        dispatchClient: dispatchClient(undefined, actions),
        context: dispatcherContext,
        core: fakeCore(),
        config: { workflows: ["alpha", "beta"], work_queue_workflows: ["beta"], workflow_files: { alpha: ".lock.yml", beta: ".lock.yml" } },
        remainingDispatches: 2,
        message: { intent_id: "dispatch", pool: "reports", max_claims: 2, max_dispatches: 2 },
      });
      expect(receipt).toMatchObject({ status: "committed", dispatches: 1, launches: [{ state: "started" }] });
    } finally {
      for (const key of Object.keys(environment)) delete process.env[key];
    }
    expect(post.mock.calls.map(([parameters]) => parameters.workflow_id)).toEqual(["beta.lock.yml"]);
    const state = stateOf(fake);
    // The higher-priority Work of the non-allowlisted worker is never claimed.
    expect(state.works.get(foreign.work_id)).toMatchObject({ state: "available", attempts: 0 });
    expect(state.works.get(own.work_id).state).toBe("claimed");
    // The request pins only beta's workflow and the reports pool's own limits.
    const request = state.transactions.find(commit => commit.request.kind === "dispatch_next").request;
    expect(request.parameters).toEqual({ pool: "reports", max_claims: 2, max_dispatches: 2, concurrency: 1, profiles: { beta: { workflow: ".github/workflows/beta.lock.yml" } } });
  });

  it("blocks a dispatch whose pool has no allowlisted profile without claiming or launching", async () => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const post = vi.fn();
    const core = fakeCore();
    stage({ intent_id: "dispatch", kind: "dispatch_next", parameters: { pool: "default", max_claims: 1, max_dispatches: 1 } });
    const before = fake.contents();
    const config = { workflows: ["other"], work_queue_workflows: ["other"], workflow_files: { other: ".lock.yml" } };
    const result = await main({ githubClient: fake.githubClient, dispatchClient: dispatchClient(post), context: dispatcherContext, core, policy: policy(), config, intentPath });

    expect(result.receipts).toEqual([{ intent_id: "dispatch", status: "blocked", reason: "work_queue_worker_not_allowlisted" }]);
    expect(post).not.toHaveBeenCalled();
    expect(fake.contents()).toBe(before);
  });

  it("re-checks the resolved workflow before launch and releases a Dispatch outside the allowlist", async () => {
    const node = h.work("a");
    const planned = h.dispatchNext(h.submit([], [node]), { max_claims: 1, max_dispatches: 1 });
    const fake = h.fakeQueueGitHub(h.ledgerText(planned.log));
    const dispatch = stateOf(fake).dispatches.get(planned.decision.dispatches[0]);
    const post = vi.fn();
    const options = { githubClient: fake.githubClient, dispatchClient: dispatchClient(post), context: dispatcherContext, core: fakeCore(), config: CONFIG };
    const receipt = await launchDispatch(options, policy(), dispatch, new Set([".github/workflows/other.lock.yml"]));

    expect(receipt).toEqual({ dispatch_id: dispatch.dispatch_id, state: "launch_failed", reason: "not_allowlisted" });
    expect(post).not.toHaveBeenCalled();
    expect(stateOf(fake).dispatches.get(dispatch.dispatch_id)).toMatchObject({ state: "closed", launch: null });
    expect(stateOf(fake).works.get(node.work_id).state).toBe("available");
  });

  it("launches the worker with the dispatcher's trace context beside an assignment the worker still accepts", async () => {
    process.env.GITHUB_AW_OTEL_TRACE_ID = "a".repeat(32);
    process.env.GITHUB_AW_OTEL_PARENT_SPAN_ID = "b".repeat(16);
    vi.spyOn(sender, "appendToOTLPJSONL").mockImplementation(() => {});
    vi.spyOn(sender, "sendOTLPToAllEndpoints").mockResolvedValue(undefined);
    const planned = h.dispatchNext(h.submit([], [h.work("a")]), { max_claims: 1, max_dispatches: 1 });
    const fake = h.fakeQueueGitHub(h.ledgerText(planned.log));
    const dispatch = stateOf(fake).dispatches.get(planned.decision.dispatches[0]);
    const client = lateRunClient(fake, "", 0);
    const options = { githubClient: fake.githubClient, dispatchClient: client, context: dispatcherContext, core: fakeCore(), config: CONFIG };

    const receipt = await launchDispatch(options, policy(), dispatch, new Set([dispatch.workflow]));

    expect(receipt).toEqual({ dispatch_id: dispatch.dispatch_id, state: "started" });
    const [{ inputs }] = client.rest.actions.createWorkflowDispatch.mock.calls[0];
    expect(Object.keys(inputs)).toEqual(["work_queue_assignment", "aw_context"]);
    expect(JSON.parse(inputs.aw_context)).toEqual({ otel_trace_id: "a".repeat(32), otel_parent_span_id: "b".repeat(16) });
    // The worker reads its assignment from the same inputs; the context adds no second source.
    expect(readInboundWorkQueueAssignment({ inputs })).toEqual({ version: 6, dispatch_id: dispatch.dispatch_id });
  });

  it("omits context when the target does not declare the input", async () => {
    const planned = h.dispatchNext(h.submit([], [h.work("a")]), { max_claims: 1, max_dispatches: 1 });
    const fake = h.fakeQueueGitHub(h.ledgerText(planned.log));
    const dispatch = stateOf(fake).dispatches.get(planned.decision.dispatches[0]);
    const client = lateRunClient(fake, "", 0);
    const core = fakeCore();
    const receipt = await launchDispatch({ githubClient: fake.githubClient, dispatchClient: client, context: dispatcherContext, core, config: { ...CONFIG, aw_context_workflows: [] } }, policy(), dispatch, new Set([dispatch.workflow]));
    expect(receipt.state).toBe("started");
    expect(Object.keys(client.rest.actions.createWorkflowDispatch.mock.calls[0][0].inputs)).toEqual(["work_queue_assignment"]);
    expect(core.warning).not.toHaveBeenCalled();
  });

  it("warns without exposing errors when context creation fails", async () => {
    const stderr = vi.spyOn(process.stderr, "write").mockReturnValue(true);
    const planned = h.dispatchNext(h.submit([], [h.work("a")]), { max_claims: 1, max_dispatches: 1 });
    const fake = h.fakeQueueGitHub(h.ledgerText(planned.log));
    const dispatch = stateOf(fake).dispatches.get(planned.decision.dispatches[0]);
    const client = lateRunClient(fake, "", 0);
    const core = fakeCore();
    const context = {
      ...dispatcherContext,
      get payload() {
        throw new Error("credential-bearing detail");
      },
    };
    const receipt = await launchDispatch({ githubClient: fake.githubClient, dispatchClient: client, context, core, config: CONFIG }, policy(), dispatch, new Set([dispatch.workflow]));
    expect(receipt.state).toBe("started");
    expect(Object.keys(client.rest.actions.createWorkflowDispatch.mock.calls[0][0].inputs)).toEqual(["work_queue_assignment"]);
    expect(core.warning).toHaveBeenCalledWith("Work queue worker launched without trace context: context creation failed.");
    expect(stderr.mock.calls.map(call => String(call[0])).join("")).toContain("launch.aw_context.failed");
    expect(stderr.mock.calls.map(call => String(call[0])).join("")).not.toContain("credential-bearing detail");
  });

  it.each([
    ["no run details", async () => ({ status: 204 }), undefined],
    ["a run of another workflow", undefined, { path: ".github/workflows/other.lock.yml" }],
    ["a run that was not workflow_dispatch", undefined, { event: "push" }],
  ])("records no launch a worker could bind when the POST returns %s", async (_case, post, runOverrides) => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const actions = h.fakeActions();
    if (runOverrides) {
      const create = actions.actions.createWorkflowDispatch;
      actions.actions.createWorkflowDispatch = async input => {
        const response = await create(input);
        const id = String(response.data.workflow_run_id);
        actions.runs.set(id, h.workflowRun(id, runOverrides));
        return response;
      };
    }
    const receipt = await dispatchQueueIntent({
      githubClient: fake.githubClient,
      dispatchClient: dispatchClient(post, actions),
      context: dispatcherContext,
      core: fakeCore(),
      policy: policy(),
      config: CONFIG,
      remainingDispatches: 1,
      message: { intent_id: "dispatch", pool: "default", max_claims: 1, max_dispatches: 1 },
    });

    expect(receipt.launches).toEqual([{ dispatch_id: expect.stringMatching(/^d_/), state: "launch_failed", reason: "unverified" }]);
    const state = stateOf(fake);
    expect(state.dispatches.get(receipt.launches[0].dispatch_id)).toMatchObject({ state: "closed", launch: null });
    expect(state.works.get(node.work_id)).toMatchObject({ state: "available", attempts: 1 });
  });

  it("releases a Dispatch whose launch POST fails and returns its Work to the pool", async () => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const post = vi.fn(async () => {
      throw Object.assign(new Error("Unexpected inputs provided"), { status: 422 });
    });
    const receipt = await dispatchQueueIntent({
      githubClient: fake.githubClient,
      dispatchClient: dispatchClient(post),
      context: dispatcherContext,
      core: fakeCore(),
      policy: policy(),
      config: { ...CONFIG, "target-ref": "refs/heads/release" },
      remainingDispatches: 1,
      message: { intent_id: "dispatch", pool: "default", max_claims: 1, max_dispatches: 1 },
    });

    expect(post.mock.calls[0][0].ref).toBe("refs/heads/release");
    expect(receipt.status).toBe("committed");
    expect(receipt.launches).toEqual([{ dispatch_id: expect.stringMatching(/^d_/), state: "launch_failed", reason: "http_4xx" }]);
    const state = stateOf(fake);
    expect(state.works.get(node.work_id)).toMatchObject({ state: "available", attempts: 1 });
    expect(state.dispatches.get(receipt.launches[0].dispatch_id).state).toBe("closed");
    expect(state.claims.get(state.dispatches.get(receipt.launches[0].dispatch_id).claims[0]).cancellation_reason).toBe("launch_failed");
  });

  it("releases a Dispatch whose created run stays unreadable and returns its Work to the pool", async () => {
    const node = h.work("a");
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const client = lateRunClient(fake, "200", Infinity);
    const receipt = await dispatchQueueIntent({
      githubClient: fake.githubClient,
      dispatchClient: client,
      context: dispatcherContext,
      core: fakeCore(),
      policy: policy(),
      config: CONFIG,
      remainingDispatches: 1,
      message: { intent_id: "dispatch", pool: "default", max_claims: 1, max_dispatches: 1 },
    });

    expect(client.rest.actions.createWorkflowDispatch).toHaveBeenCalledTimes(1);
    expect(client.rest.actions.getWorkflowRun.mock.calls.map(([parameters]) => parameters.run_id)).toEqual([200, 200, 200]);
    expect(receipt.launches).toEqual([{ dispatch_id: expect.stringMatching(/^d_/), state: "launch_failed", reason: "unverified" }]);
    const state = stateOf(fake);
    const dispatch = state.dispatches.get(receipt.launches[0].dispatch_id);
    expect(dispatch).toMatchObject({ state: "closed", launch: null, run: null });
    expect(state.claims.get(dispatch.claims[0]).cancellation_reason).toBe("launch_failed");
    expect(state.works.get(node.work_id)).toMatchObject({ state: "available", attempts: 1 });
  }, 15000);

  it("records a ready Observation for an external edge and claims the unblocked Work", async () => {
    const resource = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "55", number: "5" };
    const node = h.work("gated", { depends_on: [{ kind: "issue", resource, condition: "completed" }] });
    const fake = h.fakeQueueGitHub(h.ledgerText(h.submit([], [node])));
    const reader = {
      rest: {
        repos: { get: async () => ({ status: 200, data: { full_name: "owner/repo", id: 1 } }) },
        issues: { get: async () => ({ status: 200, data: { id: 55, number: 5, state: "closed", state_reason: "completed" } }) },
      },
    };
    const receipt = await dispatchQueueIntent({
      githubClient: fake.githubClient,
      dispatchClient: dispatchClient(),
      context: dispatcherContext,
      core: fakeCore(),
      policy: policy(),
      config: CONFIG,
      dependencyResolver: { scopes: [{ host: "github.com", repository: "owner/repo" }], getClient: async () => reader },
      remainingDispatches: 1,
      message: { intent_id: "dispatch", pool: "default", max_claims: 1, max_dispatches: 1 },
    });

    expect(receipt.dispatches).toBe(1);
    const state = stateOf(fake);
    expect([...state.observations.values()]).toEqual([expect.objectContaining({ kind: "Observation", state: "ready", state_reason: "completed" })]);
    expect(state.works.get(node.work_id).state).toBe("claimed");
  });

  it("commits submitted Work and blocks a submission over the pool's pending_limit", async () => {
    const fake = h.fakeQueueGitHub();
    const core = fakeCore();
    stage({ intent_id: "submit", kind: "submit", parameters: { nodes: [{ node_key: "one", graph_id: "g", payload: { n: 1 } }] } });
    const committed = await main({ githubClient: fake.githubClient, context: { ...dispatcherContext, payload: {} }, core, policy: policy(), intentPath, role: "dispatcher" });
    expect(committed.receipts).toEqual([expect.objectContaining({ intent_id: "submit", status: "committed", commit_id: expect.stringMatching(/^q_/) })]);
    const [created] = stateOf(fake).works.values();
    expect(created).toMatchObject({ graph_id: "g", node_key: "one", pool: "default", priority: 3, worker_profile: "worker", state: "available" });

    stage({ intent_id: "more", kind: "submit", parameters: { nodes: [{ node_key: "two", graph_id: "g", payload: { n: 2 } }] } });
    const blocked = await main({ githubClient: fake.githubClient, context: dispatcherContext, core, policy: policy({ pending_limit: 1 }), intentPath, role: "dispatcher" });
    expect(blocked).toMatchObject({ success: false, status: "blocked", receipts: [{ intent_id: "more", status: "blocked", reason: "work_queue_pending_limit" }] });
    expect(core.setFailed).toHaveBeenCalledWith(expect.stringContaining("work_queue_pending_limit"));
    expect(stateOf(fake).works.size).toBe(1);
  });

  it("rejects direct leaf worker submissions before accessing the queue", async () => {
    vi.stubEnv("GH_AW_WORK_QUEUE_ALLOW_SUBMIT", "false");
    const intent = { intent_id: "child", kind: "submit", parameters: { nodes: [{ payload: {} }] } };
    await expect(submitIntent({ context: workerContext("dispatch") }, { role: "worker" }, intent)).rejects.toMatchObject({ code: "work_queue_worker_submit_disabled" });
  });

  it.each([false, true])("blocks forged leaf worker submissions without publishing (staged: %s)", async staged => {
    vi.stubEnv("GH_AW_WORK_QUEUE_ALLOW_SUBMIT", "false");
    process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
    const { githubClient, context, fake } = workerQueue();
    const before = fake.contents();
    stage({ intent_id: "child", kind: "submit", parameters: { nodes: [{ node_key: "child", payload: {} }] } });
    const core = fakeCore();
    const result = await main({ githubClient, context, core, policy: policy(), intentPath, role: "worker", staged });
    expect(result.receipts).toEqual([{ intent_id: "child", status: "blocked", reason: "work_queue_worker_submit_disabled" }]);
    expect(core.setFailed).toHaveBeenCalled();
    expect(fake.contents()).toBe(before);
  });

  it("defaults a worker's child Work to its bound Claim's graph, pool and profile", async () => {
    const parent = h.work("parent", { priority: 2 });
    const planned = h.dispatchNext(h.submit([], [parent]));
    const dispatchId = planned.decision.dispatches[0];
    const log = h.bind(h.launch(planned.log, dispatchId), dispatchId, h.workerActor("200", 1));
    const fake = h.fakeQueueGitHub(h.ledgerText(log));
    process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
    stage({ intent_id: "child", kind: "submit", parameters: { nodes: [{ node_key: "child", payload: { step: 2 } }] } });
    const context = { repo: { owner: "owner", repo: "repo" }, runId: 200, runAttempt: 1, payload: { inputs: { work_queue_assignment: JSON.stringify({ version: 6, dispatch_id: dispatchId }) } } };
    const result = await main({ githubClient: fake.githubClient, context, core: fakeCore(), policy: policy(), intentPath, role: "worker" });

    expect(result.success).toBe(true);
    const state = stateOf(fake);
    const child = [...state.works.values()].find(work => work.node_key === "child");
    expect(child).toMatchObject({ graph_id: parent.graph_id, pool: "default", priority: 2, worker_profile: "worker", state: "available" });
    expect(state.workCreators.get(child.work_id).role).toBe("worker");
  });

  it("accepts an explicit idle tick without publishing or spending dispatch budget", async () => {
    const { createWorkQueueTools } = require("./work_queue_mcp_server.cjs");
    const idle = createWorkQueueTools({ role: "dispatcher" }, { intentPath }).find(tool => tool.name === "work_queue_idle");
    expect(() => idle.handler({ pool: "default" })).toThrow();
    idle.handler({});
    const core = fakeCore();
    const result = await main({ context: dispatcherContext, core, intentPath, maxDispatches: 2 });
    expect(result).toMatchObject({ success: true, receipts: [], remaining_dispatches: 2 });
    expect(core.setFailed).not.toHaveBeenCalled();
  });

  it("rejects an idle marker from a worker", async () => {
    stage({ intent_id: "end", kind: "idle", parameters: {} });
    const context = { ...dispatcherContext, payload: { inputs: { work_queue_assignment: JSON.stringify({ version: 6, dispatch_id: "d1" }) } } };
    const result = await main({ context, role: "worker", core: fakeCore(), intentPath });
    expect(result.receipts).toEqual([{ status: "blocked", intent_id: "end", reason: "work_queue_intent_invalid" }]);
  });

  it("rejects malformed or mixed idle batches", async () => {
    const idle = { intent_id: "end", kind: "idle", parameters: {} };
    for (const batch of [[{ ...idle, parameters: { work_id: "x" } }], [idle, { intent_id: "submit", kind: "submit", parameters: { nodes: [{ payload: {} }] } }], [idle, {}]]) {
      stage(...batch);
      const result = await main({ context: dispatcherContext, core: fakeCore(), intentPath });
      expect(result.success).toBe(false);
    }
  });

  it("fails a dispatcher that staged no control intents", async () => {
    const core = fakeCore();
    const result = await main({ githubClient: h.fakeQueueGitHub().githubClient, context: dispatcherContext, core, policy: policy(), intentPath });
    expect(result.receipts).toEqual([{ status: "blocked", reason: "work_queue_dispatcher_intents_missing" }]);
    expect(core.setFailed).toHaveBeenCalledWith("Work queue dispatcher produced no control intents; inspect the preparation step and tool-denial logs.");
  });

  it("budgets the closer's permission read when refreshing a continuation approval gate", async () => {
    const approval = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "55", number: "5" };
    const parent = h.work("parent");
    const planned = h.dispatchNext(h.submit([], [parent]));
    const dispatchId = planned.decision.dispatches[0];
    let log = h.bind(h.launch(planned.log, dispatchId), dispatchId, h.workerActor("200", 1));
    const claim = [...replayTransactionLog(h.ledgerText(log)).claims.values()][0];
    const child = continuationChild(replayTransactionLog(h.ledgerText(log)).works.get(parent.work_id), { route: "issue", message: "next", remaining: 0 }, approval);
    log = h.commit(log, h.workerActor("200", 1), "finish", { dispatch_id: dispatchId }, [{ kind: "Completion", work_id: parent.work_id, claim_id: claim.claim_id, dispatch_id: dispatchId, claim_handle: claim.handle, effects: [] }, child]);
    const reader = {
      rest: {
        repos: {
          get: vi.fn(async () => ({ status: 200, data: { full_name: "owner/repo", id: 1 } })),
          getCollaboratorPermissionLevel: vi.fn(async () => ({ status: 200, data: { permission: "admin", role_name: "admin", user: { login: "octo", id: 7 } } })),
        },
        issues: { get: vi.fn(async () => ({ status: 200, data: { id: 55, number: 5, state: "closed", state_reason: "completed", closed_by: { login: "octo", id: 7, type: "User" } } })) },
      },
    };
    const parameters = { pool: "default", max_claims: 1, max_dispatches: 1, concurrency: 3, profiles: { worker: { workflow: h.WORKER_WORKFLOW } } };
    const observations = await refreshObservations(
      { dependencyResolver: { scopes: [{ host: "github.com", repository: "owner/repo" }], getClient: async () => reader }, core: fakeCore() },
      replayTransactionLog(h.ledgerText(log)),
      parameters
    );
    expect(observations).toEqual([expect.objectContaining({ resource: approval, condition: "approved", state: "ready", approved_by: "7" })]);
    expect(reader.rest.repos.getCollaboratorPermissionLevel).toHaveBeenCalledTimes(1);
  });
});
