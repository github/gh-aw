// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { readTasks } = require("./workqueue.cjs");
const { main } = require("./work_queue_schedule.cjs");

const WORKER_REF = "owner/repo/.github/workflows/worker.lock.yml@refs/heads/main";

/** @param {{runId?: number, runAttempt?: number}} [overrides] */
function scheduleContext(overrides = {}) {
  return { repo: { owner: "owner", repo: "repo" }, runId: 4242, runAttempt: 1, eventName: "schedule", payload: { schedule: "17 9 * * 1-5" }, ref: "refs/heads/main", ...overrides };
}

/**
 * The fake queue client, with each earlier attempt's work_queue_schedule conclusion.
 * @param {any} githubClient
 * @param {Array<string | null>} conclusions conclusion of attempt 1, 2, …
 */
function withEarlierAttempts(githubClient, conclusions) {
  githubClient.rest.actions.listJobsForWorkflowRunAttempt = vi.fn(async ({ attempt_number }) => ({
    data: {
      jobs: [
        { name: "pre_activation", conclusion: "success" },
        { name: "work_queue_schedule", conclusion: conclusions[attempt_number - 1] },
      ],
    },
  }));
  return githubClient;
}

/**
 * The fake queue client, with this scheduled run and the previous one created at the given times.
 * @param {any} githubClient
 * @param {string} current
 * @param {string} previous
 */
function withScheduledRuns(githubClient, current, previous) {
  githubClient.rest.actions.getWorkflowRun = vi.fn(async ({ run_id }) => ({ data: { id: run_id, workflow_id: 7, created_at: current } }));
  githubClient.rest.actions.listWorkflowRuns = vi.fn(async () => ({
    data: {
      workflow_runs: [
        { id: 4242, created_at: current },
        { id: 4241, created_at: previous },
      ],
    },
  }));
  return githubClient;
}

function policy() {
  return {
    version: 5,
    pending_limit: 30,
    issues: false,
    effect_scope: "owner/repo",
    workers: ["worker"],
    pools: { default: { concurrency: 3, max_attempts: 3 }, daily: { concurrency: 6, max_attempts: 2 } },
  };
}

function fakeCore() {
  return { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn() };
}

const ENV_KEYS = ["GITHUB_WORKFLOW_REF", "GITHUB_REF", "GH_AW_WORK_QUEUE_ROLE", "GH_AW_WORK_QUEUE_POLICY", "GH_AW_WORKFLOW_ID", "GH_AW_WORK_QUEUE_SCHEDULE_POOL", "GH_AW_SAFE_OUTPUTS_STAGED", "GH_AW_WORK_QUEUE_BACKOFF"];
/** @type {Record<string, string | undefined>} */
const savedEnv = {};

beforeEach(() => {
  for (const key of ENV_KEYS) {
    savedEnv[key] = process.env[key];
    delete process.env[key];
  }
  process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
  process.env.GH_AW_WORK_QUEUE_SCHEDULE_POOL = "daily";
});

afterEach(() => {
  for (const [key, value] of Object.entries(savedEnv)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
});

describe("work_queue_schedule", () => {
  it("submits one Work for the worker to the compiled schedule pool", async () => {
    const fake = h.fakeQueueGitHub();
    const core = fakeCore();

    const result = await main({ githubClient: fake.githubClient, context: scheduleContext(), core, policy: policy(), worker: "worker" });

    const { tasks } = await readTasks({ githubClient: fake.githubClient, context: scheduleContext() });
    expect(tasks).toHaveLength(1);
    expect(tasks[0]).toMatchObject({
      state: "available",
      pool: "daily",
      worker_profile: "worker",
      graph_id: "schedule:worker:4242",
      node_key: "root",
      payload: { plan: "Run this workflow's scheduled mission as written in its instructions.", trigger: "schedule", schedule: "17 9 * * 1-5", scheduled_run_id: "4242" },
    });
    expect(result).toEqual({ work_id: tasks[0].work_id, submitted: true });
    expect(core.setOutput).toHaveBeenCalledWith("work_id", tasks[0].work_id);
  });

  it("does not resubmit on a rerun after an earlier attempt submitted, even once a checkpoint dropped the Work", async () => {
    const first = h.fakeQueueGitHub();
    await main({ githubClient: first.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" });
    const checkpointed = h.fakeQueueGitHub();

    const result = await main({ githubClient: withEarlierAttempts(checkpointed.githubClient, ["success"]), context: scheduleContext({ runAttempt: 2 }), core: fakeCore(), policy: policy(), worker: "worker" });

    expect(result).toEqual({ work_id: "", submitted: false });
    expect((await readTasks({ githubClient: checkpointed.githubClient, context: scheduleContext() })).tasks).toEqual([]);
  });

  it("submits once on reruns whose earlier attempts did not submit", async () => {
    const fake = h.fakeQueueGitHub();
    const githubClient = withEarlierAttempts(fake.githubClient, ["failure", "failure"]);
    await main({ githubClient, context: scheduleContext({ runAttempt: 2 }), core: fakeCore(), policy: policy(), worker: "worker" });
    await main({ githubClient, context: scheduleContext({ runAttempt: 3 }), core: fakeCore(), policy: policy(), worker: "worker" });

    const { tasks } = await readTasks({ githubClient: fake.githubClient, context: scheduleContext() });
    expect(tasks.map(task => task.graph_id)).toEqual(["schedule:worker:4242"]);
  });

  it("submits separate Work for each scheduled run", async () => {
    const fake = h.fakeQueueGitHub();
    await main({ githubClient: fake.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" });
    await main({ githubClient: fake.githubClient, context: scheduleContext({ runId: 4243 }), core: fakeCore(), policy: policy(), worker: "worker" });

    const { tasks } = await readTasks({ githubClient: fake.githubClient, context: scheduleContext() });
    expect(tasks.map(task => task.graph_id).sort()).toEqual(["schedule:worker:4242", "schedule:worker:4243"]);
  });

  it("rejects a worker the policy does not approve", async () => {
    const fake = h.fakeQueueGitHub();

    await expect(main({ githubClient: fake.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "other" })).rejects.toMatchObject({ code: "work_queue_profile_not_approved" });
    expect((await readTasks({ githubClient: fake.githubClient, context: scheduleContext() })).tasks).toEqual([]);
  });

  it("rejects a schedule pool the policy does not configure", async () => {
    const fake = h.fakeQueueGitHub();

    await expect(main({ githubClient: fake.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker", pool: "weekly" })).rejects.toMatchObject({ code: "pool_invalid" });
    expect((await readTasks({ githubClient: fake.githubClient, context: scheduleContext() })).tasks).toEqual([]);
  });

  it("rejects a run without a worker ID or schedule pool", async () => {
    const fake = h.fakeQueueGitHub();

    await expect(main({ githubClient: fake.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy() })).rejects.toMatchObject({ code: "schedule_invalid" });
    delete process.env.GH_AW_WORK_QUEUE_SCHEDULE_POOL;
    await expect(main({ githubClient: fake.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" })).rejects.toMatchObject({ code: "schedule_invalid" });
  });

  it("submits nothing in staged mode", async () => {
    const fake = h.fakeQueueGitHub();
    process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";

    const result = await main({ githubClient: fake.githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" });

    expect(result).toEqual({ work_id: "", submitted: false });
    expect(fake.contents()).toBeUndefined();
  });

  describe("producer backoff", () => {
    /** Two Work submitted by earlier scheduled runs of this worker. */
    async function backedOffQueue() {
      const fake = h.fakeQueueGitHub();
      await main({ githubClient: fake.githubClient, context: scheduleContext({ runId: 4240 }), core: fakeCore(), policy: policy(), worker: "worker" });
      await main({ githubClient: fake.githubClient, context: scheduleContext({ runId: 4241 }), core: fakeCore(), policy: policy(), worker: "worker" });
      return fake;
    }
    const taskCount = async fake => (await readTasks({ githubClient: fake.githubClient, context: scheduleContext() })).tasks.length;

    it("does not submit while the doubled schedule has not fired since the previous scheduled run", async () => {
      const fake = await backedOffQueue();
      process.env.GH_AW_WORK_QUEUE_BACKOFF = JSON.stringify({ size: 2, schedules: ["23 4 */2 * *"] });
      const githubClient = withScheduledRuns(fake.githubClient, "2026-03-04T12:00:00Z", "2026-03-03T12:00:00Z");

      const result = await main({ githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" });

      expect(result).toEqual({ work_id: "", submitted: false });
      expect(await taskCount(fake)).toBe(2);
    });

    it("submits once the doubled schedule fired since the previous scheduled run", async () => {
      const fake = await backedOffQueue();
      process.env.GH_AW_WORK_QUEUE_BACKOFF = JSON.stringify({ size: 2, schedules: ["23 4 */2 * *"] });
      const githubClient = withScheduledRuns(fake.githubClient, "2026-03-05T12:00:00Z", "2026-03-04T12:00:00Z");

      const result = await main({ githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" });

      expect(result.submitted).toBe(true);
      expect(await taskCount(fake)).toBe(3);
    });

    it("submits without reading run history below backoff-size", async () => {
      const fake = await backedOffQueue();
      process.env.GH_AW_WORK_QUEUE_BACKOFF = JSON.stringify({ size: 3, schedules: ["23 4 */2 * *"] });
      const githubClient = withScheduledRuns(fake.githubClient, "2026-03-04T12:00:00Z", "2026-03-03T12:00:00Z");

      const result = await main({ githubClient, context: scheduleContext(), core: fakeCore(), policy: policy(), worker: "worker" });

      expect(result.submitted).toBe(true);
      expect(githubClient.rest.actions.listWorkflowRuns).not.toHaveBeenCalled();
      expect(await taskCount(fake)).toBe(3);
    });
  });
});
