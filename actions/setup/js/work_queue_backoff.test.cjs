// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const { main: submitScheduled } = require("./work_queue_schedule.cjs");
const { backoffLevel, cronFiresWithin, parseBackoffConfig, producerBackoff } = require("./work_queue_backoff.cjs");

const WORKER_REF = "owner/repo/.github/workflows/worker.lock.yml@refs/heads/main";
const OTHER_REF = "owner/repo/.github/workflows/other.lock.yml@refs/heads/main";
const at = /** @param {string} iso */ iso => Date.parse(iso);

/** @param {Record<string, unknown>} [overrides] */
function scheduleContext(overrides = {}) {
  return { repo: { owner: "owner", repo: "repo" }, runId: 4242, runAttempt: 1, eventName: "schedule", payload: { schedule: "17 9 * * 1-5" }, ref: "refs/heads/main", ...overrides };
}

function policy() {
  return { version: 5, pending_limit: 30, issues: false, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 3, max_attempts: 3 } } };
}

function fakeCore() {
  return { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn() };
}

/** @param {any} githubClient @param {number} count */
async function seed(githubClient, count) {
  for (let i = 0; i < count; i++) {
    await submitScheduled({ githubClient, context: scheduleContext({ runId: 4000 + i }), core: fakeCore(), policy: policy(), worker: "worker", pool: "default" });
  }
}

/** @param {any} githubClient @param {string} current @param {string} previous */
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

const config = { size: 2, schedules: ["23 4 */2 * *"] };

/** @type {string | undefined} */
let savedRef;
beforeEach(() => {
  savedRef = process.env.GITHUB_WORKFLOW_REF;
  process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
});
afterEach(() => {
  if (savedRef === undefined) delete process.env.GITHUB_WORKFLOW_REF;
  else process.env.GITHUB_WORKFLOW_REF = savedRef;
});

describe("cronFiresWithin", () => {
  it("fires only when a tick falls in (after, until]", () => {
    expect(cronFiresWithin("23 4 */2 * *", at("2026-03-02T12:00:00Z"), at("2026-03-03T12:00:00Z"))).toBe(true);
    expect(cronFiresWithin("23 4 */2 * *", at("2026-03-03T12:00:00Z"), at("2026-03-04T12:00:00Z"))).toBe(false);
  });

  it("treats a/step as a..max", () => {
    const fires = [];
    for (let minute = 0; minute < 60; minute++) {
      const tick = at("2026-03-03T10:00:00Z") + minute * 60000;
      if (cronFiresWithin("7/30 * * * *", tick - 60000, tick)) fires.push(minute);
    }
    expect(fires).toEqual([7, 37]);
  });

  it("includes the window end and excludes its start", () => {
    expect(cronFiresWithin("0 12 * * *", at("2026-03-03T11:00:00Z"), at("2026-03-03T12:00:00Z"))).toBe(true);
    expect(cronFiresWithin("0 12 * * *", at("2026-03-03T12:00:00Z"), at("2026-03-03T13:00:00Z"))).toBe(false);
  });

  it("matches either restricted day field and maps weekday 7 to Sunday", () => {
    // 2026-03-08 is a Sunday; day of month 1 is outside the window.
    expect(cronFiresWithin("0 0 1 * 7", at("2026-03-07T12:00:00Z"), at("2026-03-08T12:00:00Z"))).toBe(true);
  });

  it("requires both day fields when either starts with *", () => {
    // Sunday 2026-03-08 is an even day and odd 2026-03-09 is a Monday; Sunday 2026-03-01 is odd.
    expect(cronFiresWithin("0 0 */2 * 0", at("2026-03-07T12:00:00Z"), at("2026-03-09T12:00:00Z"))).toBe(false);
    expect(cronFiresWithin("0 0 */2 * 0", at("2026-02-28T12:00:00Z"), at("2026-03-01T12:00:00Z"))).toBe(true);
  });

  it("rejects an unparsable field", () => {
    expect(() => cronFiresWithin("61 * * * *", 0, 60000)).toThrow(expect.objectContaining({ code: "backoff_invalid" }));
  });
});

describe("backoffLevel", () => {
  it("doubles per step beyond size, capped at the ladder length", () => {
    const stepped = { size: 3, step: 2, schedules: ["a", "b", "c", "d"] };
    expect([2, 3, 4, 5, 7, 99].map(pending => backoffLevel(pending, stepped))).toEqual([0, 1, 1, 2, 3, 4]);
    expect(backoffLevel(99, { size: 3, schedules: ["a", "b"] })).toBe(1);
  });
});

describe("parseBackoffConfig", () => {
  it("parses the compiled value and rejects invalid ones", () => {
    expect(parseBackoffConfig(undefined)).toBeNull();
    expect(parseBackoffConfig("")).toBeNull();
    expect(parseBackoffConfig('{"size":2,"step":1,"schedules":["0 0 */2 * *"]}')).toEqual({ size: 2, step: 1, schedules: ["0 0 */2 * *"] });
    for (const raw of ["[]", '{"size":0,"schedules":["0 0 * * *"]}', '{"size":1,"schedules":[]}', '{"size":1,"schedules":["daily"]}', '{"size":1,"step":0,"schedules":["0 0 * * *"]}', '{"size":1,"schedules":["0 0 * * *"],"x":1}']) {
      expect(() => parseBackoffConfig(raw), raw).toThrow(expect.objectContaining({ code: "backoff_invalid" }));
    }
  });
});

describe("producerBackoff", () => {
  it("does not count Work another workflow submitted", async () => {
    const fake = h.fakeQueueGitHub();
    process.env.GITHUB_WORKFLOW_REF = OTHER_REF;
    await seed(fake.githubClient, 2);
    process.env.GITHUB_WORKFLOW_REF = WORKER_REF;
    const githubClient = withScheduledRuns(fake.githubClient, "2026-03-04T12:00:00Z", "2026-03-03T12:00:00Z");

    const decision = await producerBackoff({ githubClient, context: scheduleContext(), core: fakeCore(), config });

    expect(decision).toEqual({ produce: true, pending: 0, level: 0 });
    expect(githubClient.rest.actions.listWorkflowRuns).not.toHaveBeenCalled();
  });

  it("fails open when run history cannot be read", async () => {
    const fake = h.fakeQueueGitHub();
    await seed(fake.githubClient, 2);
    const githubClient = withScheduledRuns(fake.githubClient, "2026-03-04T12:00:00Z", "2026-03-03T12:00:00Z");
    githubClient.rest.actions.listWorkflowRuns = vi.fn(async () => {
      throw new Error("boom");
    });
    const core = fakeCore();

    const decision = await producerBackoff({ githubClient, context: scheduleContext(), core, config });

    expect(decision).toEqual({ produce: true, pending: 0, level: 0 });
    expect(core.warning).toHaveBeenCalledWith("Work queue backoff check failed: boom; producing");
  });

  it("never gates a run that is not scheduled", async () => {
    const fake = h.fakeQueueGitHub();
    fake.githubClient.rest.git.getRef = vi.fn();

    const decision = await producerBackoff({ githubClient: fake.githubClient, context: scheduleContext({ eventName: "workflow_dispatch" }), core: fakeCore(), config });

    expect(decision).toEqual({ produce: true, pending: 0, level: 0 });
    expect(fake.githubClient.rest.git.getRef).not.toHaveBeenCalled();
  });

  it("produces when there is no earlier scheduled run", async () => {
    const fake = h.fakeQueueGitHub();
    await seed(fake.githubClient, 2);
    const githubClient = withScheduledRuns(fake.githubClient, "2026-03-04T12:00:00Z", "2026-03-03T12:00:00Z");
    githubClient.rest.actions.listWorkflowRuns = vi.fn(async () => ({ data: { workflow_runs: [{ id: 4242, created_at: "2026-03-04T12:00:00Z" }] } }));

    expect(await producerBackoff({ githubClient, context: scheduleContext(), core: fakeCore(), config })).toEqual({ produce: true, pending: 2, level: 1 });
  });
});
