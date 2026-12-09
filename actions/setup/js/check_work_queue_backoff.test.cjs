// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { main: submitScheduled } = require("./work_queue_schedule.cjs");
const { main } = require("./check_work_queue_backoff.cjs");

const WORKER_REF = "owner/repo/.github/workflows/dispatcher.lock.yml@refs/heads/main";
const ENV_KEYS = ["GITHUB_WORKFLOW_REF", "GH_AW_WORK_QUEUE_BACKOFF", "RUNNER_TEMP"];
/** @type {Record<string, string | undefined>} */
const savedEnv = {};
const savedGlobals = { core: global.core, github: global.github, context: global.context };

function scheduleContext(runId = 4242) {
  return { repo: { owner: "owner", repo: "repo" }, runId, runAttempt: 1, eventName: "schedule", payload: { schedule: "17 9 * * *" }, ref: "refs/heads/main" };
}

function fakeCore() {
  const summary = { addRaw: vi.fn(() => summary), write: vi.fn(async () => undefined) };
  return { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn(), summary };
}

/** Two pending Work submitted by this workflow, and the scheduled run window. @param {string} current @param {string} previous */
async function setup(current, previous) {
  const fake = h.fakeQueueGitHub();
  const policy = { version: 5, pending_limit: 30, issues: false, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 3, max_attempts: 3 } } };
  for (const runId of [4000, 4001]) {
    await submitScheduled({ githubClient: fake.githubClient, context: scheduleContext(runId), core: fakeCore(), policy, worker: "worker", pool: "default" });
  }
  fake.githubClient.rest.actions.getWorkflowRun = vi.fn(async ({ run_id }) => ({ data: { id: run_id, workflow_id: 7, created_at: current } }));
  fake.githubClient.rest.actions.listWorkflowRuns = vi.fn(async () => ({ data: { workflow_runs: [{ id: 4241, created_at: previous }] } }));
  const core = fakeCore();
  Object.assign(global, { core, github: fake.githubClient, context: scheduleContext() });
  return core;
}

beforeEach(() => {
  for (const key of ENV_KEYS) {
    savedEnv[key] = process.env[key];
    delete process.env[key];
  }
  process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
  process.env.GH_AW_WORK_QUEUE_BACKOFF = JSON.stringify({ size: 2, schedules: ["23 4 */2 * *"] });
});

afterEach(() => {
  for (const [key, value] of Object.entries(savedEnv)) {
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  Object.assign(global, savedGlobals);
});

describe("check_work_queue_backoff", () => {
  it("skips activation while the doubled schedule has not fired", async () => {
    const core = await setup("2026-03-04T12:00:00Z", "2026-03-03T12:00:00Z");

    await main();

    expect(core.setOutput).toHaveBeenCalledWith("work_queue_backoff_ok", "false");
    expect(core.summary.addRaw).toHaveBeenCalledWith(expect.stringContaining("Work queue backoff: 2 pending Work submitted by this workflow (backoff-size 2)."));
  });

  it("activates once the doubled schedule fired", async () => {
    const core = await setup("2026-03-05T12:00:00Z", "2026-03-04T12:00:00Z");

    await main();

    expect(core.setOutput).toHaveBeenCalledWith("work_queue_backoff_ok", "true");
    expect(core.summary.addRaw).not.toHaveBeenCalled();
  });

  it("fails without the compiled backoff", async () => {
    await setup("2026-03-05T12:00:00Z", "2026-03-04T12:00:00Z");
    delete process.env.GH_AW_WORK_QUEUE_BACKOFF;

    await expect(main()).rejects.toMatchObject({ code: "backoff_invalid" });
  });
});
