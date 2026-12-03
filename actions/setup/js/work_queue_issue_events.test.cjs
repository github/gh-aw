// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const closeHandler = require("./cancel_work_queue_closed_issue.cjs");
const steerHandler = require("./steer_work_queue_issue.cjs");
const projector = require("./work_queue_issues.cjs");
const { main } = require("./work_queue_issue_events.cjs");

const POLICY = {
  version: 4,
  pending_limit: 30,
  issues: { label: "work", title_prefix: "[WQ]", orphaned_after_days: 30 },
  effect_scope: "owner/repo",
  workers: ["worker"],
  pools: { default: { concurrency: 1, per_account_limit: 0, max_attempts: 3 } },
};

/** @param {string} eventName @param {string} action */
function context(eventName, action) {
  return { repo: { owner: "owner", repo: "repo" }, eventName, payload: { action } };
}

describe("work_queue_issue_events", () => {
  const core = { info: vi.fn(), warning: vi.fn() };
  beforeEach(() => {
    vi.stubEnv("GH_AW_WORK_QUEUE_POLICY", JSON.stringify(POLICY));
    vi.spyOn(projector, "projectIssues").mockResolvedValue({ created: 0, commented: 0, closed: 0, updated: 0, warnings: [] });
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
  });

  it("routes closures and comments and projects only after a commit", async () => {
    const close = vi.spyOn(closeHandler, "main").mockResolvedValue({ status: "cancelled", committed: true });
    const steer = vi.spyOn(steerHandler, "main").mockResolvedValue({ status: "steered", committed: false });

    expect(await main({ context: context("issues", "closed"), core })).toEqual({ status: "cancelled", committed: true });
    expect(close).toHaveBeenCalledTimes(1);
    expect(projector.projectIssues).toHaveBeenCalledTimes(1);
    expect(vi.mocked(projector.projectIssues).mock.calls[0][0]).toMatchObject({ policy: { issues: POLICY.issues } });

    expect(await main({ context: context("issue_comment", "created"), core })).toEqual({ status: "steered", committed: false });
    expect(steer).toHaveBeenCalledTimes(1);
    expect(projector.projectIssues).toHaveBeenCalledTimes(1);
  });

  it("ignores other events", async () => {
    const close = vi.spyOn(closeHandler, "main");
    const steer = vi.spyOn(steerHandler, "main");
    for (const [eventName, action] of [
      ["issues", "opened"],
      ["issue_comment", "edited"],
      ["pull_request", "closed"],
    ]) {
      expect(await main({ context: context(eventName, action), core })).toEqual({ status: "ignored" });
    }
    expect(close).not.toHaveBeenCalled();
    expect(steer).not.toHaveBeenCalled();
    expect(projector.projectIssues).not.toHaveBeenCalled();
  });

  it("skips the projection with a warning when the policy cannot be read", async () => {
    vi.stubEnv("GH_AW_WORK_QUEUE_POLICY", "{");
    vi.spyOn(closeHandler, "main").mockResolvedValue({ status: "cancelled", committed: true });
    expect(await main({ context: context("issues", "closed"), core })).toEqual({ status: "cancelled", committed: true });
    expect(projector.projectIssues).not.toHaveBeenCalled();
    expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("projection skipped"));
  });
});
