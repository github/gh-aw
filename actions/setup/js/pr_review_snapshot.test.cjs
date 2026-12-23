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
  let graphql;
  let publisher;
  let defaultCreateReview;

  function publish(trigger = pr) {
    vi.stubGlobal("context", { eventName: "pull_request", repo: target, payload: { pull_request: trigger } });
    const buffer = createReviewBuffer(true);
    buffer.setReviewContext({ repo: "owner/repo", repoParts: target, pullRequestNumber: pr.number, pullRequest: trigger });
    buffer.setReviewMetadata("Reviewed the snapshot", "COMMENT", publisher);
    return buffer.submitReview();
  }

  function publishDispatched(awContext = {}, actor = "github-actions[bot]") {
    const aw = { command_name: "review", event_type: "pull_request", item_type: "pull_request", item_number: "42", pr_head_sha: head, pr_snapshot: { head_sha: head, base_sha: base, state: "open" }, ...awContext };
    vi.stubGlobal("context", { eventName: "workflow_dispatch", actor, repo: target, payload: { sender: { type: "Bot" }, inputs: { aw_context: JSON.stringify(aw) } } });
    const buffer = createReviewBuffer(true);
    buffer.setReviewContext({ repo: "owner/repo", repoParts: target, pullRequestNumber: pr.number, pullRequest: pr });
    buffer.setReviewMetadata("Reviewed the snapshot", "COMMENT", publisher);
    return buffer.submitReview();
  }

  beforeEach(() => {
    vi.stubEnv("GH_AW_CALLER_WORKFLOW_ID", "owner/repo/reviewer");
    vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/review.lock.yml@refs/heads/main");
    vi.stubGlobal("core", { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn() });
    freshRead = vi.fn().mockResolvedValue({ data: pr });
    reviewHistory = vi.fn().mockResolvedValue({ data: [] });
    graphql = vi.fn().mockResolvedValue({ viewer: { login: "publisher[bot]" } });
    pulls = {
      get: vi.fn(async params => (params.headers ? freshRead() : { data: pr })),
      listReviews: vi.fn(async params => (params.page ? reviewHistory() : { data: [] })),
      createReview: vi.fn().mockResolvedValue({ data: review }),
    };
    publisher = {
      rest: {
        pulls,
        users: { getAuthenticated: vi.fn().mockRejectedValue(new Error("Installation tokens cannot call /user")) },
      },
      graphql,
    };
    defaultCreateReview = vi.fn();
    vi.stubGlobal("github", { rest: { pulls: { ...pulls, createReview: defaultCreateReview } } });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    vi.unstubAllEnvs();
  });

  it("binds a router-dispatched review to the head and base the router recorded", async () => {
    expect(await publishDispatched()).toMatchObject({ success: true, review_id: review.id });
    expect(pulls.createReview.mock.lastCall[0]).toMatchObject({ pull_number: 42, commit_id: head });
  });

  it.each([
    ["another pull request", { item_number: "43" }, "github-actions[bot]"],
    ["a state other than open or closed", { pr_snapshot: { head_sha: head, base_sha: base, state: "" } }, "github-actions[bot]"],
    ["a missing event-recorded PR head", { pr_head_sha: "" }, "github-actions[bot]"],
    ["an event head that differs from the router snapshot", { pr_head_sha: "c".repeat(40) }, "github-actions[bot]"],
  ])("fails closed on %s", async (_label, awContext, actor) => {
    expect(await publishDispatched(awContext, actor)).toMatchObject({ success: false, error: expect.stringContaining("needs head and base SHAs") });
    expect(pulls.createReview).not.toHaveBeenCalled();
  });

  it("uses the live PR snapshot for issue-comment router dispatches", async () => {
    const live = { ...pr, head: { sha: "c".repeat(40) }, base: { sha: "d".repeat(40) } };
    freshRead.mockResolvedValue({ data: live });

    expect(
      await publishDispatched({
        event_type: "issue_comment",
        pr_head_sha: "",
        pr_snapshot: { head_sha: head, base_sha: base, state: "open" },
      })
    ).toMatchObject({ success: true, review_id: review.id });
    expect(pulls.get).toHaveBeenCalledWith(expect.objectContaining({ headers: { "cache-control": "no-cache" } }));
    expect(pulls.createReview.mock.lastCall[0]).toMatchObject({ pull_number: 42, commit_id: live.head.sha });
  });

  it("refuses an issue-comment review if the live PR head changes before publication", async () => {
    const selected = { ...pr, head: { sha: "c".repeat(40) }, base: { sha: "d".repeat(40) } };
    const moved = { ...selected, head: { sha: "e".repeat(40) } };
    freshRead.mockResolvedValueOnce({ data: selected }).mockResolvedValue({ data: moved });

    expect(
      await publishDispatched({
        event_type: "issue_comment",
        pr_head_sha: "",
        pr_snapshot: { head_sha: head, base_sha: base, state: "open" },
      })
    ).toMatchObject({ success: true, skipped: true, skipCode: "stale_review_snapshot" });
    expect(pulls.createReview).not.toHaveBeenCalled();
  });

  it("does not publish an issue-comment review after the PR closes", async () => {
    freshRead.mockResolvedValue({ data: { ...pr, state: "closed" } });

    expect(
      await publishDispatched({
        event_type: "issue_comment",
        pr_head_sha: "",
      })
    ).toMatchObject({ success: true, skipped: true, skipCode: "stale_review_snapshot" });
    expect(pulls.createReview).not.toHaveBeenCalled();
  });

  it("uses the live PR snapshot for an unmarked manual dispatch", async () => {
    const live = { ...pr, head: { sha: "c".repeat(40) }, base: { sha: "d".repeat(40) } };
    freshRead.mockResolvedValue({ data: live });

    expect(
      await publishDispatched(
        {
          command_name: "",
          pr_head_sha: head,
          pr_snapshot: { head_sha: head, base_sha: base, state: "open" },
        },
        "octocat"
      )
    ).toMatchObject({ success: true, review_id: review.id });
    expect(pulls.createReview.mock.lastCall[0]).toMatchObject({ pull_number: 42, commit_id: live.head.sha });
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

  it.each(["unavailable", "missing", "blank"])("fails closed when the App publishing identity is %s", async identity => {
    expect(await publish()).toMatchObject({ success: true, review_id: review.id });
    const { body } = pulls.createReview.mock.lastCall[0];
    reviewHistory.mockResolvedValue({
      data: [{ body, commit_id: head, state: "COMMENTED", submitted_at: "2026-01-01T00:00:00Z", user: { type: "User", login: "reviewer" } }],
    });
    if (identity === "unavailable") graphql.mockRejectedValueOnce(Object.assign(new Error("Unauthorized"), { status: 401 }));
    else graphql.mockResolvedValueOnce({ viewer: { login: identity === "blank" ? " " : undefined } });

    expect(await publish()).toMatchObject({ success: false, error: expect.stringContaining("Could not verify review snapshot") });
    expect(pulls.createReview).toHaveBeenCalledOnce();
    expect(defaultCreateReview).not.toHaveBeenCalled();
  });

  it.each([
    ["Publisher[bot]", true],
    ["other[bot]", false],
  ])("checks a matching marker by %s against the publishing App (duplicate: %s)", async (login, duplicate) => {
    expect(await publish()).toMatchObject({ success: true, review_id: review.id });
    const { body } = pulls.createReview.mock.lastCall[0];
    reviewHistory.mockResolvedValue({
      data: [{ body, commit_id: head, state: "COMMENTED", submitted_at: "2026-01-01T00:00:00Z", user: { type: "Bot", login } }],
    });

    expect(await publish()).toMatchObject(duplicate ? { success: true, skipped: true, skipCode: "duplicate_review_snapshot" } : { success: true, review_id: review.id });
    expect(pulls.createReview).toHaveBeenCalledTimes(duplicate ? 1 : 2);
    expect(graphql).toHaveBeenCalledExactlyOnceWith("query { viewer { login } }");
    expect(publisher.rest.users.getAuthenticated).not.toHaveBeenCalled();
    expect(defaultCreateReview).not.toHaveBeenCalled();
  });

  it("retries a transient App identity lookup before detecting a duplicate", async () => {
    vi.useFakeTimers();
    expect(await publish()).toMatchObject({ success: true });
    const { body } = pulls.createReview.mock.lastCall[0];
    reviewHistory.mockResolvedValue({
      data: [{ body, commit_id: head, state: "COMMENTED", submitted_at: "2026-01-01T00:00:00Z", user: { login: "publisher[bot]" } }],
    });
    graphql.mockRejectedValueOnce(Object.assign(new Error("Request failed"), { status: 502 }));

    const result = publish();
    await vi.runAllTimersAsync();

    expect(await result).toMatchObject({ skipped: true, skipCode: "duplicate_review_snapshot" });
    expect(graphql).toHaveBeenCalledTimes(2);
    expect(freshRead).toHaveBeenCalledTimes(2);
    expect(pulls.createReview).toHaveBeenCalledOnce();
    expect(defaultCreateReview).not.toHaveBeenCalled();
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
