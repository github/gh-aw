import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const { createReviewBuffer } = require("./pr_review_buffer.cjs");

describe("review snapshot verification", () => {
  const head = "a".repeat(40);
  const base = "b".repeat(40);
  const pr = { number: 42, state: "open", head: { sha: head }, base: { sha: base } };
  const target = { owner: "owner", repo: "repo" };
  const review = { id: 808, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-808" };
  let pulls;
  let freshRead;
  let reviewHistory;
  let getAuthenticated;

  function publish(trigger = pr) {
    vi.stubGlobal("context", { eventName: "pull_request", repo: target, payload: { pull_request: trigger } });
    const buffer = createReviewBuffer(true);
    buffer.setReviewContext({ repo: "owner/repo", repoParts: target, pullRequestNumber: pr.number, pullRequest: trigger });
    buffer.setReviewMetadata("Reviewed the snapshot", "COMMENT");
    return buffer.submitReview();
  }

  beforeEach(() => {
    vi.stubEnv("GH_AW_CALLER_WORKFLOW_ID", "owner/repo/reviewer");
    vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/review.lock.yml@refs/heads/main");
    vi.stubGlobal("core", { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn() });
    freshRead = vi.fn().mockResolvedValue({ data: pr });
    reviewHistory = vi.fn().mockResolvedValue({ data: [] });
    getAuthenticated = vi.fn().mockResolvedValue({ data: { login: "reviewer" } });
    pulls = {
      get: vi.fn(async params => (params.headers ? freshRead() : { data: pr })),
      listReviews: vi.fn(async params => (params.page ? reviewHistory() : { data: [] })),
      createReview: vi.fn().mockResolvedValue({ data: review }),
    };
    vi.stubGlobal("github", { rest: { pulls, users: { getAuthenticated } } });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  it("re-verifies the snapshot before retrying a transient createReview failure", async () => {
    vi.useFakeTimers();
    pulls.createReview.mockRejectedValueOnce(Object.assign(new Error("Request failed"), { status: 502 }));

    const result = publish();
    await vi.advanceTimersByTimeAsync(3000);

    expect(await result).toMatchObject({ success: true, review_id: review.id });
    expect(pulls.createReview).toHaveBeenCalledTimes(2);
    expect(freshRead).toHaveBeenCalledTimes(2);
    expect(freshRead.mock.invocationCallOrder[1]).toBeGreaterThan(pulls.createReview.mock.invocationCallOrder[0]);
    expect(freshRead.mock.invocationCallOrder[1]).toBeLessThan(pulls.createReview.mock.invocationCallOrder[1]);
  });

  it.each(["review history", "freshness check"])("honors Retry-After for a status-only 429 during the %s", async source => {
    vi.useFakeTimers();
    const read = source === "review history" ? reviewHistory : freshRead;
    read.mockRejectedValueOnce(Object.assign(new Error("Request failed"), { response: { status: 429, headers: { "Retry-After": "7" } } }));

    const result = publish();
    await vi.advanceTimersByTimeAsync(6999);
    expect(read).toHaveBeenCalledTimes(1);
    expect(pulls.createReview).not.toHaveBeenCalled();

    await vi.advanceTimersByTimeAsync(201);
    expect(await result).toMatchObject({ success: true, review_id: review.id });
    expect(read).toHaveBeenCalledTimes(2);
    expect(pulls.createReview).toHaveBeenCalledOnce();
  });

  it("fails closed after exhausting freshness-read retries without retrying the write", async () => {
    vi.useFakeTimers();
    freshRead.mockRejectedValue(Object.assign(new Error("Request failed"), { status: 429 }));

    const result = publish();
    await vi.runAllTimersAsync();

    expect(await result).toMatchObject({ success: false, error: expect.stringContaining("Could not verify review snapshot") });
    expect(freshRead).toHaveBeenCalledTimes(2);
    expect(pulls.createReview).not.toHaveBeenCalled();
  });

  it("fails closed on a matching human review if the publishing login cannot be verified", async () => {
    expect(await publish()).toMatchObject({ success: true, review_id: review.id });
    const { body } = pulls.createReview.mock.lastCall[0];
    reviewHistory.mockResolvedValue({
      data: [{ body, commit_id: head, state: "COMMENTED", submitted_at: "2026-01-01T00:00:00Z", user: { type: "User", login: "reviewer" } }],
    });
    getAuthenticated.mockRejectedValueOnce(Object.assign(new Error("Unauthorized"), { status: 401 }));

    expect(await publish()).toMatchObject({ success: false, error: expect.stringContaining("Could not verify review snapshot") });
    expect(pulls.createReview).toHaveBeenCalledOnce();
  });

  it("does not treat a matching review by another bot as a duplicate", async () => {
    expect(await publish()).toMatchObject({ success: true, review_id: review.id });
    const { body } = pulls.createReview.mock.lastCall[0];
    reviewHistory.mockResolvedValue({
      data: [{ body, commit_id: head, state: "COMMENTED", submitted_at: "2026-01-01T00:00:00Z", user: { type: "Bot", login: "other[bot]" } }],
    });
    getAuthenticated.mockResolvedValue({ data: { login: "publisher[bot]" } });

    expect(await publish()).toMatchObject({ success: true, review_id: review.id });
    expect(pulls.createReview).toHaveBeenCalledTimes(2);
  });

  it.each([
    ["open", base, "stale_review_snapshot"],
    ["closed", base, undefined],
    ["closed", "c".repeat(40), "stale_review_snapshot"],
  ])("checks a closed live PR against a %s trigger and base %s", async (state, liveBase, skipCode) => {
    freshRead.mockResolvedValue({ data: { ...pr, state: "closed", base: { sha: liveBase } } });

    const result = await publish({ ...pr, state });
    if (skipCode) {
      expect(result).toMatchObject({ skipped: true, skipCode });
      expect(pulls.createReview).not.toHaveBeenCalled();
    } else {
      expect(result).toMatchObject({ success: true, review_id: review.id });
    }
  });
});
