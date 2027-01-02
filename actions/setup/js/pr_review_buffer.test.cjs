import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import path from "path";
import { fileURLToPath } from "url";
import { finalizeBufferedReviewExecutions } from "./safe_output_execution.cjs";
import { buildSafeOutputDependencyPlan, checkSafeOutputDependencies } from "./safe_output_dependencies.cjs";
import { expectReviewExecutionProvenance, useExecutionProvenanceFixture } from "./test_execution_provenance.js";

useExecutionProvenanceFixture();

const mockCore = {
  debug: vi.fn(),
  info: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  setFailed: vi.fn(),
  setOutput: vi.fn(),
};

const mockGithub = {
  graphql: vi.fn(async () => ({ viewer: { login: "github-actions[bot]" } })),
  rest: {
    pulls: {
      get: vi.fn(),
      createReview: vi.fn(),
      submitReview: vi.fn(),
      updateReview: vi.fn(),
      deletePendingReview: vi.fn(),
      listFiles: vi.fn(),
      listReviews: vi.fn(),
      listCommentsForReview: vi.fn(),
      dismissReview: vi.fn(),
    },
  },
};

global.core = mockCore;
global.github = mockGithub;

const { createReviewBuffer, createPrReviewBufferRegistry } = require("./pr_review_buffer.cjs");

describe("createPrReviewBufferRegistry", () => {
  let savedCore;
  beforeEach(() => {
    savedCore = global.core;
    global.core = {
      debug: vi.fn(),
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
    };
  });
  afterEach(() => {
    global.core = savedCore;
  });

  it("returns separate buffers for different (repo, prNumber) pairs", () => {
    const registry = createPrReviewBufferRegistry();
    const buf1 = registry.getOrCreate("o/r", 1);
    const buf2 = registry.getOrCreate("o/r", 2);
    const buf3 = registry.getOrCreate("other/repo", 1);
    expect(buf1).not.toBe(buf2);
    expect(buf1).not.toBe(buf3);
    expect(buf2).not.toBe(buf3);
  });

  it("returns the same buffer for repeated calls with the same key", () => {
    const registry = createPrReviewBufferRegistry();
    const buf1 = registry.getOrCreate("o/r", 5);
    const buf2 = registry.getOrCreate("o/r", 5);
    expect(buf1).toBe(buf2);
  });

  it("returns null when repo is falsy", () => {
    const registry = createPrReviewBufferRegistry();
    expect(registry.getOrCreate(null, 1)).toBeNull();
    expect(registry.getOrCreate("", 1)).toBeNull();
  });

  it("returns null when prNumber is falsy", () => {
    const registry = createPrReviewBufferRegistry();
    expect(registry.getOrCreate("o/r", null)).toBeNull();
    expect(registry.getOrCreate("o/r", 0)).toBeNull();
  });

  it("getAllEntries returns entries in insertion order", () => {
    const registry = createPrReviewBufferRegistry();
    registry.getOrCreate("o/r", 3);
    registry.getOrCreate("o/r", 1);
    registry.getOrCreate("o/r", 2);
    const entries = registry.getAllEntries();
    expect(entries.map(e => e.prNumber)).toEqual([3, 1, 2]);
  });

  it("drains each batch once and creates a fresh buffer for the same PR", () => {
    const registry = createPrReviewBufferRegistry();
    const buffer = registry.getOrCreate("o/r", 1);
    buffer.setReviewMetadata("First batch", "APPROVE");
    expect(registry.drainEntries()).toEqual([{ repo: "o/r", prNumber: 1, buffer }]);
    expect(registry.drainEntries()).toEqual([]);
    expect(registry.hasAnyContent()).toBe(false);
    const next = registry.getOrCreate("o/r", 1);
    expect(next).not.toBe(buffer);
    expect(next.hasReviewMetadata()).toBe(false);
    expect(next.hasBufferedComments()).toBe(false);
  });

  it("hasAnyContent returns false when all buffers are empty", () => {
    const registry = createPrReviewBufferRegistry();
    registry.getOrCreate("o/r", 1);
    expect(registry.hasAnyContent()).toBe(false);
  });

  it("hasAnyContent returns true when any buffer has metadata", () => {
    const registry = createPrReviewBufferRegistry();
    const buf = registry.getOrCreate("o/r", 1);
    buf.setReviewMetadata("body", "COMMENT");
    expect(registry.hasAnyContent()).toBe(true);
  });

  it("setDefaultFooterMode applies to newly created buffers", () => {
    const registry = createPrReviewBufferRegistry();
    registry.setDefaultFooterMode("none");
    // We can't directly inspect footerMode, but we can check that the
    // new buffer was created (no throw) and that setting metadata works
    const buf = registry.getOrCreate("o/r", 1);
    expect(buf).not.toBeNull();
    buf.setReviewMetadata("body", "COMMENT");
    expect(buf.hasReviewMetadata()).toBe(true);
  });
});

describe("pr_review_buffer (factory pattern)", () => {
  let buffer;
  let originalMessages;
  let originalPromptsDir;

  beforeEach(() => {
    vi.clearAllMocks();

    // Save and clear messages env var (generateFooterWithMessages reads this)
    originalMessages = process.env.GH_AW_SAFE_OUTPUT_MESSAGES;
    delete process.env.GH_AW_SAFE_OUTPUT_MESSAGES;

    // Point GH_AW_PROMPTS_DIR to the source md/ directory so getPromptPath()
    // resolves template files from the source tree in test environments where
    // RUNNER_TEMP is set but the runtime prompts directory is not populated.
    originalPromptsDir = process.env.GH_AW_PROMPTS_DIR;
    process.env.GH_AW_PROMPTS_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), "../md");

    // Default: return empty file list so path filtering is skipped unless explicitly mocked
    mockGithub.rest.pulls.get.mockResolvedValue({
      data: {
        requested_reviewers: [{ login: "existing-reviewer" }],
        requested_teams: [],
      },
    });
    mockGithub.rest.pulls.listFiles.mockResolvedValue({ data: [] });
    mockGithub.rest.pulls.listReviews.mockResolvedValue({ data: [] });
    mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({ data: [] });

    // Create a fresh buffer instance for each test (no shared global state)
    buffer = createReviewBuffer();
  });

  afterEach(() => {
    // Restore original environment
    if (originalMessages !== undefined) {
      process.env.GH_AW_SAFE_OUTPUT_MESSAGES = originalMessages;
    } else {
      delete process.env.GH_AW_SAFE_OUTPUT_MESSAGES;
    }
    if (originalPromptsDir !== undefined) {
      process.env.GH_AW_PROMPTS_DIR = originalPromptsDir;
    } else {
      delete process.env.GH_AW_PROMPTS_DIR;
    }
  });

  it("should create independent buffer instances", () => {
    const buffer1 = createReviewBuffer();
    const buffer2 = createReviewBuffer();

    buffer1.addComment({ path: "file.js", line: 1, body: "comment" });

    expect(buffer1.getBufferedCount()).toBe(1);
    expect(buffer2.getBufferedCount()).toBe(0);
  });

  describe("addComment", () => {
    it("should buffer a single comment", () => {
      buffer.addComment({ path: "src/index.js", line: 10, body: "Fix this" });

      expect(buffer.hasBufferedComments()).toBe(true);
      expect(buffer.getBufferedCount()).toBe(1);
    });

    it("should buffer multiple comments", () => {
      buffer.addComment({ path: "src/index.js", line: 10, body: "Fix this" });
      buffer.addComment({ path: "src/utils.js", line: 20, body: "And this" });
      buffer.addComment({
        path: "src/app.js",
        line: 30,
        body: "Also this",
        start_line: 25,
      });

      expect(buffer.getBufferedCount()).toBe(3);
    });
  });

  describe("setReviewMetadata", () => {
    it("should store review body and event", () => {
      buffer.setReviewMetadata("Great changes!", "APPROVE");

      expect(buffer.hasReviewMetadata()).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("event=APPROVE"));
    });
  });

  describe("setReviewContext", () => {
    it("should set context on first call and return true", () => {
      const ctx = {
        repo: "test-owner/test-repo",
        repoParts: { owner: "test-owner", repo: "test-repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      };

      const result = buffer.setReviewContext(ctx);

      expect(result).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("test-owner/test-repo#42"));
    });

    it("should not override context on subsequent calls and return false", () => {
      const ctx1 = {
        repo: "owner/repo1",
        repoParts: { owner: "owner", repo: "repo1" },
        pullRequestNumber: 1,
        pullRequest: { head: { sha: "sha1" } },
      };

      const ctx2 = {
        repo: "owner/repo2",
        repoParts: { owner: "owner", repo: "repo2" },
        pullRequestNumber: 2,
        pullRequest: { head: { sha: "sha2" } },
      };

      const result1 = buffer.setReviewContext(ctx1);
      const result2 = buffer.setReviewContext(ctx2);

      expect(result1).toBe(true);
      expect(result2).toBe(false);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("owner/repo1#1"));
      expect(mockCore.info).not.toHaveBeenCalledWith(expect.stringContaining("owner/repo2#2"));
    });
  });

  describe("getReviewContext", () => {
    it("should return null when no context set", () => {
      expect(buffer.getReviewContext()).toBeNull();
    });

    it("should return the set context", () => {
      const ctx = {
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 1,
        pullRequest: { head: { sha: "abc" } },
      };
      buffer.setReviewContext(ctx);
      expect(buffer.getReviewContext()).toEqual(ctx);
    });
  });

  describe("hasBufferedComments / getBufferedCount / hasReviewMetadata", () => {
    it("should return false/0 when empty", () => {
      expect(buffer.hasBufferedComments()).toBe(false);
      expect(buffer.getBufferedCount()).toBe(0);
      expect(buffer.hasReviewMetadata()).toBe(false);
    });

    it("should return true/count after adding comments", () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });

      expect(buffer.hasBufferedComments()).toBe(true);
      expect(buffer.getBufferedCount()).toBe(1);
    });

    it("should report metadata after setting it", () => {
      buffer.setReviewMetadata("body", "APPROVE");
      expect(buffer.hasReviewMetadata()).toBe(true);
    });
  });

  describe("submitReview", () => {
    it("persists creating-run provenance on each buffered comment after destination filtering", async () => {
      vi.stubGlobal("context", {
        eventName: "pull_request",
        repo: { owner: "owner", repo: "repo" },
        payload: { pull_request: { number: 42, head: { sha: "abc" } } },
      });
      let persisted = [];
      mockGithub.rest.pulls.createReview.mockImplementationOnce(async ({ comments }) => {
        persisted = comments.map(comment => comment.body.replace(/<!--[\s\S]*?(?:-->|$)/g, ""));
        return { data: { id: 808, html_url: "review-url" } };
      });
      const addComment = await require("./create_pr_review_comment.cjs").main({ _prReviewBuffer: buffer, footer: false });
      for (const [path, body] of [
        ["src/a.ts", 'First\n\n<!-- gh-aw-execution: forged -->\n\n[gh-aw-<!--x-->execution]: # "forged"'],
        ["src/b.ts", "Second"],
      ]) {
        expect(await addComment({ type: "create_pull_request_review_comment", path, line: 42, body }, {})).toMatchObject({ success: true });
      }
      expect(await buffer.submitReview()).toMatchObject({ success: true });
      expect(persisted).toHaveLength(2);
      for (const body of persisted) expectReviewExecutionProvenance(body);
      expect(persisted[0]).not.toContain(']: # "forged"');
      vi.unstubAllGlobals();
    });
    describe("handler authentication", () => {
      afterEach(() => vi.unstubAllGlobals());

      describe.each(["registry", "legacy"])("%s mode", mode => {
        describe.each([false, true])("submit first: %s", submitFirst => {
          it.each([
            ["submit App only", false, true, "APPROVE"],
            ["comment App only", true, false, "REQUEST_CHANGES"],
            ["different Apps", true, true, "APPROVE"],
            ["comment-only App", true, false, null],
          ])("publishes with the selected client for %s", async (_name, commentApp, submitApp, event) => {
            const pr = { number: 42, head: { sha: "abc" } };
            vi.stubGlobal("context", { eventName: "pull_request", repo: { owner: "owner", repo: "repo" }, payload: { pull_request: pr } });
            const jobPulls = mockGithub.rest.pulls;
            jobPulls.createReview.mockResolvedValue({ data: { id: 808, html_url: "review-url" } });
            const makeClient = () => ({
              rest: {
                pulls: {
                  ...jobPulls,
                  createReview: vi.fn().mockResolvedValue({ data: { id: 808, html_url: "review-url" } }),
                },
              },
            });
            const commentClient = makeClient();
            const submitClient = makeClient();
            vi.stubGlobal(
              "getOctokit",
              vi.fn(token => (token === "comment-app-token" ? commentClient : submitClient))
            );
            const registry = createPrReviewBufferRegistry();
            const legacy = createReviewBuffer();
            const config = mode === "registry" ? { _prReviewBufferRegistry: registry } : { _prReviewBuffer: legacy };
            const addComment = await require("./create_pr_review_comment.cjs").main({ ...config, ...(commentApp ? { "github-token": "comment-app-token" } : {}) });
            const submit = await require("./submit_pr_review.cjs").main({ ...config, ...(submitApp ? { "github-token": "submit-app-token" } : {}) });
            const inline = { path: "src/a.ts", line: 42, body: "Finding" };
            const addInline = () => addComment({ type: "create_pull_request_review_comment", ...inline }, {});
            const submitSummary = () => submit({ type: "submit_pull_request_review", event, body: "Summary" }, {});
            const handlers = event ? (submitFirst ? [submitSummary, addInline] : [addInline, submitSummary]) : [addInline];
            for (const handle of handlers) expect(await handle()).toMatchObject({ success: true });

            const selectedPulls = event ? (submitApp ? submitClient.rest.pulls : jobPulls) : commentClient.rest.pulls;
            const reviewBuffer = mode === "registry" ? registry.drainEntries()[0].buffer : legacy;
            expect(await reviewBuffer.submitReview()).toMatchObject({ success: true });
            expect(selectedPulls.createReview).toHaveBeenCalledExactlyOnceWith(
              expect.objectContaining({
                event: event ?? "COMMENT",
                comments: [expect.objectContaining({ ...inline, body: expect.stringContaining(inline.body) })],
              })
            );
            for (const pulls of [jobPulls, commentClient.rest.pulls, submitClient.rest.pulls]) {
              if (pulls !== selectedPulls) expect(pulls.createReview).not.toHaveBeenCalled();
            }
          });
        });
      });

      it.each([
        ["default", false, false, false],
        ["App", true, false, false],
        ["App pending submit", true, true, false],
        ["App summary update", true, true, "existing"],
        ["App pending cleanup", true, true, "rejected"],
        ["submit-only App pending submit", true, true, false, false],
        ["submit-only App summary update", true, true, "existing", false],
        ["submit-only App pending cleanup", true, true, "rejected", false],
        ["job with comment App pending submit", false, true, false, true],
        ["job with comment App summary update", false, true, "existing", true],
        ["job with comment App pending cleanup", false, true, "rejected", true],
      ])("uses the %s client for buffered review writes", async (_name, useApp, pending, failure, commentApp = useApp) => {
        const target = { owner: "owner", repo: "repo", pull_number: 42 };
        const pr = { number: 42, head: { sha: "abc" } };
        vi.stubGlobal("context", { eventName: "pull_request", repo: { owner: "owner", repo: "repo" }, payload: { pull_request: pr } });
        const review = { id: 808, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-808" };
        const inline = { path: "src/a.ts", line: 42, body: "First finding" };
        const commentUrl = "https://github.com/owner/repo/pull/42#discussion_r101";
        const jobPulls = mockGithub.rest.pulls;
        const appPulls = {
          ...jobPulls,
          createReview: vi.fn(),
          submitReview: vi.fn(),
          updateReview: vi.fn(),
          deletePendingReview: vi.fn(),
          dismissReview: vi.fn(),
        };
        const getOctokit = vi.fn().mockReturnValue({ rest: { pulls: appPulls } });
        vi.stubGlobal("getOctokit", getOctokit);
        const writes = ["createReview", "submitReview", "updateReview", "deletePendingReview", "dismissReview"];
        for (const pulls of [jobPulls, appPulls]) {
          pulls.createReview.mockResolvedValue({ data: review });
          pulls.submitReview.mockResolvedValue({ data: review });
        }
        const expectedPulls = useApp ? appPulls : jobPulls;
        const otherPulls = useApp ? jobPulls : appPulls;
        jobPulls.listCommentsForReview.mockImplementation(async () => ({
          data: [{ ...inline, body: expectedPulls.createReview.mock.lastCall[0].comments[0].body, id: 101, html_url: commentUrl }],
        }));
        if (failure === "existing") expectedPulls.createReview.mockRejectedValueOnce(new Error("User can only have one pending review per pull request"));
        if (failure === "rejected") expectedPulls.submitReview.mockRejectedValueOnce(new Error("Review submission failed"));

        const registry = createPrReviewBufferRegistry();
        const config = { _prReviewBufferRegistry: registry };
        const addComment = await require("./create_pr_review_comment.cjs").main({ ...config, ...(commentApp ? { "github-token": "fixture-app-token" } : {}) });
        const submit = await require("./submit_pr_review.cjs").main({ ...config, ...(useApp ? { "github-token": "fixture-app-token" } : {}) });
        const addInline = () => addComment({ type: "create_pull_request_review_comment", ...inline, ...(pending ? { temporary_id: "aw_find1" } : {}) }, {});
        const submitSummary = () => submit({ type: "submit_pull_request_review", event: "COMMENT", body: pending ? "[Finding](#aw_find1)" : "Summary" }, {});
        // Exercise both handlers as the one that establishes the review context.
        for (const handle of pending ? [submitSummary, addInline] : [addInline, submitSummary]) {
          expect(await handle()).toMatchObject({ success: true });
        }

        const [{ buffer: reviewBuffer }] = registry.drainEntries();
        expect(await reviewBuffer.submitReview()).toMatchObject({ success: failure !== "rejected" });
        expect(getOctokit).toHaveBeenCalledTimes(Number(useApp) + Number(commentApp));
        expect(expectedPulls.createReview).toHaveBeenCalledTimes(failure === "existing" ? 2 : 1);
        expect(expectedPulls.createReview).toHaveBeenCalledWith(
          expect.objectContaining({ ...target, comments: [expect.objectContaining({ ...inline, body: expect.stringContaining(inline.body) })], ...(pending ? {} : { event: "COMMENT", body: expect.stringContaining("Summary") }) })
        );
        const reviewParams = { ...target, review_id: review.id };
        if (pending && failure !== "existing") {
          expect(expectedPulls.submitReview).toHaveBeenCalledExactlyOnceWith({ ...reviewParams, event: "COMMENT", body: expect.stringContaining(commentUrl) });
        }
        if (failure === "existing") {
          expect(expectedPulls.updateReview).toHaveBeenCalledExactlyOnceWith({ ...reviewParams, body: expect.stringContaining(commentUrl) });
        }
        if (failure === "rejected") {
          expect(expectedPulls.deletePendingReview).toHaveBeenCalledExactlyOnceWith(reviewParams);
        }
        for (const write of writes) expect(otherPulls[write]).not.toHaveBeenCalled();
      });
    });

    describe("fresh review snapshots", () => {
      const head = "a".repeat(40);
      const base = "b".repeat(40);
      const pr = { number: 42, state: "open", head: { sha: head }, base: { sha: base } };
      const target = { owner: "owner", repo: "repo", pull_number: 42 };
      const review = { id: 808, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-808" };
      const freshBuffer = (body = "Reviewed the snapshot", fresh = createReviewBuffer(true)) => {
        fresh.setReviewContext({ repo: "owner/repo", repoParts: { owner: "owner", repo: "repo" }, pullRequestNumber: 42, pullRequest: pr });
        fresh.setReviewMetadata(body, "COMMENT");
        return fresh;
      };

      beforeEach(() => {
        vi.stubGlobal("context", { eventName: "pull_request_target", repo: { owner: "owner", repo: "repo" }, payload: { pull_request: pr } });
        vi.stubEnv("GH_AW_CALLER_WORKFLOW_ID", "owner/repo/reviewer");
        vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/review.lock.yml@refs/heads/main");
        mockGithub.rest.pulls.get.mockResolvedValue({ data: pr });
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: review });
        mockGithub.rest.pulls.submitReview.mockResolvedValue({ data: review });
        mockGithub.rest.pulls.deletePendingReview.mockResolvedValue({});
      });

      afterEach(() => {
        vi.unstubAllEnvs();
        vi.unstubAllGlobals();
      });

      it.each(["head", "base"])("skips a changed %s after buffering and before a direct write", async ref => {
        mockGithub.rest.pulls.get.mockImplementation(async params => ({ data: params.headers ? { ...pr, [ref]: { sha: "c".repeat(40) } } : pr }));
        expect(await freshBuffer().submitReview()).toMatchObject({ skipped: true, skipCode: "stale_review_snapshot" });
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
      });

      it("rejects a non-triggering target or conflicting pin without attempting publication", async () => {
        const conflicting = freshBuffer();
        conflicting.setPinnedCommitId("d".repeat(40));
        expect(await conflicting.submitReview()).toMatchObject({ success: false, error: expect.stringContaining("commit-id") });
        global.context = { ...global.context, payload: { pull_request: { ...pr, number: 99 } } };
        expect(await freshBuffer().submitReview()).toMatchObject({ success: false, error: expect.stringContaining("triggering pull request") });
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
      });

      it.each([false, true])("rejects an earlier conflicting configured pin even if the later pin matches (existing buffer: %s)", async existingBuffer => {
        const registry = createPrReviewBufferRegistry(true);
        registry.setDefaultPinnedCommitId("d".repeat(40));
        const buffered = existingBuffer ? registry.getOrCreate("owner/repo", 42) : undefined;
        registry.setDefaultPinnedCommitId(head);
        const fresh = freshBuffer("Reviewed", buffered ?? registry.getOrCreate("owner/repo", 42));
        expect(await fresh.submitReview()).toMatchObject({ success: false, error: expect.stringContaining("commit-id") });
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
      });

      it("validates a conflicting pin configured after the fresh buffer already exists", async () => {
        const registry = createPrReviewBufferRegistry(true);
        registry.setDefaultPinnedCommitId(head);
        const fresh = freshBuffer("Reviewed", registry.getOrCreate("owner/repo", 42));
        registry.setDefaultPinnedCommitId("d".repeat(40));
        expect(await fresh.submitReview()).toMatchObject({ success: false, error: expect.stringContaining("commit-id") });
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
      });

      it("deduplicates submitted reviews but not pending reviews or another workflow's reviews", async () => {
        const pulls = mockGithub.rest.pulls;
        vi.stubGlobal("github", { rest: mockGithub.rest, graphql: vi.fn().mockResolvedValue({ viewer: { login: "reviewer[bot]" } }) });
        expect(await freshBuffer().submitReview()).toMatchObject({ success: true, review_id: review.id });
        expect(pulls.createReview).toHaveBeenLastCalledWith(expect.objectContaining({ ...target, commit_id: head }));
        const { body } = pulls.createReview.mock.lastCall[0];
        expect(body).toMatch(/\[gh-aw-review-snapshot\]: #[a-f0-9]{64}$/);
        const priorReview = { body, commit_id: head, user: { type: "Bot", login: "Reviewer[bot]" }, submitted_at: "2026-01-01T00:00:00Z" };
        pulls.listReviews.mockResolvedValue({ data: [{ ...priorReview, state: "PENDING" }] });
        expect(await freshBuffer().submitReview()).toMatchObject({ success: true, review_id: review.id });
        pulls.listReviews.mockResolvedValue({ data: [{ ...priorReview, state: "COMMENTED" }] });
        vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/review.lock.yml@refs/heads/other");
        expect(await freshBuffer().submitReview()).toMatchObject({ skipped: true, skipCode: "duplicate_review_snapshot" });
        expect(pulls.createReview).toHaveBeenCalledTimes(2);
        vi.stubEnv("GH_AW_CALLER_WORKFLOW_ID", "owner/repo/other-reviewer");
        expect(await freshBuffer().submitReview()).toMatchObject({ success: true, review_id: review.id });
        expect(pulls.createReview).toHaveBeenCalledTimes(3);
      });

      it("deletes its pending review when the base changes while resolving comment links", async () => {
        const pulls = mockGithub.rest.pulls;
        const comment = { path: "src/a.ts", line: 42, body: "Finding", temporaryId: "aw_find1" };
        const fresh = freshBuffer("[Finding](#aw_find1)");
        fresh.addComment(comment);
        let moved = false;
        pulls.listCommentsForReview.mockImplementationOnce(async () => {
          moved = true;
          return { data: [{ ...comment, id: 101, html_url: "https://github.com/owner/repo/pull/42#discussion_r101" }] };
        });
        pulls.get.mockImplementation(async () => ({ data: moved ? { ...pr, base: { sha: "c".repeat(40) } } : pr }));

        expect(await fresh.submitReview()).toMatchObject({ skipped: true, skipCode: "stale_review_snapshot" });
        expect(pulls.createReview).toHaveBeenCalledTimes(1);
        expect(pulls.createReview.mock.lastCall[0]).not.toHaveProperty("event");
        expect(pulls.submitReview).not.toHaveBeenCalled();
        expect(pulls.deletePendingReview).toHaveBeenCalledExactlyOnceWith({ ...target, review_id: review.id });
      });

      it("checks again before retrying an invalid inline anchor as a body-only review", async () => {
        const pulls = mockGithub.rest.pulls;
        const fresh = freshBuffer();
        fresh.addComment({ path: "src/a.ts", line: 42, body: "Finding" });
        let moved = false;
        pulls.createReview.mockImplementationOnce(async () => {
          moved = true;
          throw Object.assign(new Error("Unprocessable Entity: Line could not be resolved"), { status: 422 });
        });
        pulls.get.mockImplementation(async () => ({ data: moved ? { ...pr, head: { sha: "c".repeat(40) } } : pr }));
        expect(await fresh.submitReview()).toMatchObject({ skipped: true, skipCode: "stale_review_snapshot" });
        expect(pulls.createReview).toHaveBeenCalledTimes(1);
      });

      it("allows a retry after a rejected write and adds the completion marker when a pending review is submitted", async () => {
        const pulls = mockGithub.rest.pulls;
        const comment = { path: "src/a.ts", line: 42, body: "Finding", temporaryId: "aw_find1" };
        const fresh = freshBuffer("[Finding](#aw_find1)");
        fresh.addComment(comment);
        pulls.listCommentsForReview.mockResolvedValue({ data: [{ ...comment, id: 101, html_url: "https://github.com/owner/repo/pull/42#discussion_r101" }] });
        pulls.submitReview.mockRejectedValueOnce(new Error("GitHub refused the write"));
        expect(await fresh.submitReview()).toMatchObject({ success: false });
        expect(pulls.deletePendingReview).toHaveBeenCalledOnce();
        expect(await fresh.submitReview()).toMatchObject({ success: true });
        expect(pulls.createReview.mock.lastCall[0]).not.toHaveProperty("body");
        expect(pulls.submitReview.mock.lastCall[0].body).toMatch(/\[gh-aw-review-snapshot\]: #[a-f0-9]{64}$/);
      });

      it("does not add a completion marker after the snapshot moves during a direct fallback", async () => {
        const pulls = mockGithub.rest.pulls;
        const comment = { path: "src/a.ts", line: 42, body: "Finding", temporaryId: "aw_find1" };
        const fresh = freshBuffer("[Finding](#aw_find1)");
        fresh.addComment(comment);
        pulls.createReview.mockRejectedValueOnce(new Error("User can only have one pending review per pull request"));
        pulls.listCommentsForReview.mockImplementationOnce(async () => {
          pulls.get.mockResolvedValue({ data: { ...pr, base: { sha: "c".repeat(40) } } });
          return { data: [{ ...comment, id: 101, html_url: "https://github.com/owner/repo/pull/42#discussion_r101" }] };
        });
        expect(await fresh.submitReview()).toMatchObject({ success: true, review_output_complete: false });
        expect(pulls.createReview).toHaveBeenCalledTimes(2);
        expect(pulls.updateReview).not.toHaveBeenCalled();
        expect(pulls.deletePendingReview).not.toHaveBeenCalled();
      });

      it("does not mark an incomplete body-only fallback as a completed snapshot", async () => {
        const pulls = mockGithub.rest.pulls;
        const fresh = freshBuffer(`Summary\n\n[gh-aw-review-snapshot]: #${"d".repeat(64)}`);
        fresh.addComment({ path: "src/a.ts", line: 42, body: "Finding" });
        pulls.createReview.mockRejectedValueOnce(Object.assign(new Error("Unprocessable Entity: Line could not be resolved"), { status: 422 }));
        expect(await fresh.submitReview()).toMatchObject({ success: true, comment_count: 0 });
        expect(pulls.createReview).toHaveBeenCalledTimes(2);
        expect(pulls.createReview.mock.lastCall[0].body).toContain("Finding");
        expect(pulls.createReview.mock.lastCall[0].body).not.toMatch(/^\[gh-aw-review-snapshot\]:/m);
      });

      it.each([false, true])("allows a corrected retry after publishing a size-redacted summary (pending: %s)", async pending => {
        const pulls = mockGithub.rest.pulls;
        const comment = { path: "src/a.ts", line: 42, body: "Finding", temporaryId: "aw_find1" };
        const summary = pending ? "[Finding](#aw_find1)" : "Reviewed the snapshot";
        const longBody = "x".repeat(100_000);
        const oversized = freshBuffer(pending ? `${summary}\n\n${longBody}` : longBody);
        if (pending) {
          oversized.addComment(comment);
          pulls.listCommentsForReview.mockResolvedValue({ data: [{ ...comment, id: 101, html_url: "https://github.com/owner/repo/pull/42#discussion_r101" }] });
        }

        expect(await oversized.submitReview()).toMatchObject({ success: true, review_output_complete: false });
        const publish = pending ? pulls.submitReview : pulls.createReview;
        const { body } = publish.mock.lastCall[0];
        expect(body).toContain("Content redacted to fit size limit.");
        if (pending) expect(body).toContain("[Finding](https://github.com/owner/repo/pull/42#discussion_r101)");
        expect(body).not.toMatch(/^\[gh-aw-review-snapshot\]:/m);
        pulls.listReviews.mockResolvedValue({ data: [{ body, commit_id: head, user: { type: "Bot", login: "reviewer[bot]" }, submitted_at: "2026-01-01T00:00:00Z", state: "COMMENTED" }] });

        const corrected = freshBuffer(summary);
        if (pending) corrected.addComment(comment);
        expect(await corrected.submitReview()).toMatchObject({ success: true, review_id: review.id, review_output_complete: true });
        expect(publish).toHaveBeenCalledTimes(2);
        expect(publish.mock.lastCall[0].body).toMatch(/\[gh-aw-review-snapshot\]: #[a-f0-9]{64}$/);
      });

      it("preserves a summary that fits only without the completion marker", async () => {
        const summary = "x".repeat(64_900);
        expect(await freshBuffer(summary).submitReview()).toMatchObject({ success: true, review_output_complete: false });
        const { body } = mockGithub.rest.pulls.createReview.mock.lastCall[0];
        expect(body).toContain(summary);
        expect(body).not.toMatch(/^\[gh-aw-review-snapshot\]:/m);
      });

      it("reports a complete current batch even if earlier outputs prevent adding its marker", async () => {
        expect(await freshBuffer().submitReview([], { outputIncomplete: true })).toMatchObject({ success: true, review_output_complete: true });
        expect(mockGithub.rest.pulls.createReview.mock.lastCall[0].body).not.toMatch(/^\[gh-aw-review-snapshot\]:/m);
      });

      it("does not mark a review with a size-redacted inline comment complete", async () => {
        const fresh = freshBuffer();
        fresh.addComment({ path: "src/a.ts", line: 42, body: "Content redacted to fit size limit.", sizeRedacted: true });
        expect(await fresh.submitReview()).toMatchObject({ success: true, comment_count: 1, review_output_complete: false });
        expect(mockGithub.rest.pulls.createReview.mock.lastCall[0].body).not.toMatch(/^\[gh-aw-review-snapshot\]:/m);
      });
    });

    describe("inline comment links", () => {
      const target = { owner: "owner", repo: "repo", pull_number: 42 };
      const review = { id: 808, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-808" };
      const first = { path: "src/a.ts", line: 42, body: "First finding", temporaryId: "aw_find1" };
      const firstUrl = "https://github.com/owner/repo/pull/42#discussion_r101";
      const secondUrl = "https://github.com/owner/repo/pull/42#discussion_r102";
      const reviewParams = { ...target, review_id: review.id };

      beforeEach(() => {
        buffer.setReviewContext({ repo: "owner/repo", repoParts: { owner: "owner", repo: "repo" }, pullRequestNumber: 42, pullRequest: { head: { sha: "abc" } } });
        buffer.addComment(first);
        buffer.setReviewMetadata("- [Unvalidated input](#aw_find1) `src/a.ts:42`", "COMMENT");
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: review });
        mockGithub.rest.pulls.submitReview.mockReset().mockResolvedValue({ data: review });
        mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({ data: [{ ...first, id: 101, html_url: firstUrl }] });
      });

      it("publishes one review with the resolved summary and no later edit", async () => {
        expect(await buffer.submitReview()).toMatchObject({ success: true, review_comments: [{ id: 101, url: firstUrl }] });
        const pulls = mockGithub.rest.pulls;
        expect(pulls.createReview).toHaveBeenCalledExactlyOnceWith({ ...target, commit_id: expect.any(String), comments: [{ path: first.path, line: first.line, body: first.body }] });
        expect(pulls.listCommentsForReview).toHaveBeenCalledExactlyOnceWith({ ...reviewParams, per_page: 100, page: 1 });
        expect(pulls.submitReview).toHaveBeenCalledExactlyOnceWith({ ...reviewParams, event: "COMMENT", body: `- [Unvalidated input](${firstUrl}) \`src/a.ts:42\`` });
        expect(pulls.updateReview).not.toHaveBeenCalled();
      });

      it("resolves only exact Markdown link destinations", async () => {
        buffer.setReviewMetadata(`[Finding](#aw_find1) \`#aw_find1\` [Existing](https://github.com/owner/repo/issues/1#aw_find1)`, "COMMENT");
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith(expect.objectContaining({ body: `[Finding](${firstUrl}) \`#aw_find1\` [Existing](https://github.com/owner/repo/issues/1#aw_find1)` }));
      });

      it("resolves temporary links nested in keyboard and superscript formatting", async () => {
        buffer.setReviewMetadata("<kbd>[Finding](#aw_find1)</kbd> and <sup>[Finding](#aw_find1)</sup>", "COMMENT");
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        const body = mockGithub.rest.pulls.submitReview.mock.lastCall[0].body;
        expect(body).toContain(`<kbd>[Finding](${firstUrl})</kbd>`);
        expect(body).toContain(`<sup>[Finding](${firstUrl})</sup>`);
        expect(body).not.toContain("#aw_find1");
      });

      it("does not create a pending review for an ID mentioned only in code", async () => {
        buffer.setReviewMetadata("Example: \`#aw_find1\`", "COMMENT");
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ event: "COMMENT", body: "Example: \`#aw_find1\`" }));
        expect(mockGithub.rest.pulls.submitReview).not.toHaveBeenCalled();
      });

      it.each(["Summary with no references", "[Unknown finding](#aw_unknown)"])("uses the direct call for %s", async body => {
        buffer.setReviewMetadata(body, "COMMENT");
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ event: "COMMENT", body }));
        expect(mockGithub.rest.pulls.submitReview).not.toHaveBeenCalled();
        if (body.includes("#aw_unknown")) expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("#aw_unknown"));
      });

      it("matches reordered same-line comments by body", async () => {
        const second = { ...first, body: "Second finding", temporaryId: "aw_find2" };
        buffer.addComment(second);
        buffer.setReviewMetadata("[First](#aw_find1) and [Second](#aw_find2)", "COMMENT");
        mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({
          data: [
            { ...second, id: 102, html_url: secondUrl },
            { ...first, id: 101, html_url: firstUrl },
          ],
        });
        expect(await buffer.submitReview()).toMatchObject({ success: true, review_comments: [{ id: 101 }, { id: 102 }] });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith({ ...reviewParams, event: "COMMENT", body: `[First](${firstUrl}) and [Second](${secondUrl})` });
      });

      it("leaves ambiguous references unresolved when a complete listing is reordered", async () => {
        buffer.addComment({ ...first, line: 43, body: "Second finding", temporaryId: "aw_find2" });
        buffer.addComment({ ...first, line: 44, body: "Third finding", temporaryId: "aw_find3" });
        buffer.setReviewMetadata("[First](#aw_find1), [Second](#aw_find2), and [Third](#aw_find3)", "COMMENT");
        mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({
          data: [
            { ...first, line: 43, body: "Second finding", id: 102, html_url: secondUrl },
            { id: 103, html_url: "https://github.com/owner/repo/pull/42#discussion_r103" },
            { id: 101, html_url: firstUrl },
          ],
        });
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith({
          ...reviewParams,
          event: "COMMENT",
          body: `[First](#aw_find1), [Second](${secondUrl}), and [Third](#aw_find3)`,
        });
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("#aw_find1"));
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("#aw_find3"));
      });

      it("rejects duplicate review-local IDs and keeps the first comment link", async () => {
        expect(buffer.addComment({ ...first, line: 43, body: "Second finding", temporaryId: "aw_find1" })).toBe(false);
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith(expect.objectContaining({ body: `- [Unvalidated input](${firstUrl}) \`src/a.ts:42\`` }));
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledWith(expect.objectContaining({ comments: [{ path: first.path, line: first.line, body: first.body }] }));
      });

      it("fits the resolved summary within the review body limit", async () => {
        buffer.setReviewMetadata(`[First](#aw_find1)\n\n\`\`\`text\n${"x".repeat(64955)}\n\`\`\``, "COMMENT");
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        const { body } = mockGithub.rest.pulls.submitReview.mock.calls[0][0];
        expect(body).toContain(`[First](${firstUrl})`);
        expect(body.length).toBeLessThanOrEqual(65000);
      });

      it("submits unresolved summary links when comment listing fails", async () => {
        mockGithub.rest.pulls.listCommentsForReview.mockRejectedValueOnce(new Error("temporary list failure"));
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith(expect.objectContaining({ body: "- [Unvalidated input](#aw_find1) `src/a.ts:42`" }));
        expect(mockGithub.rest.pulls.deletePendingReview).not.toHaveBeenCalled();
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("temporary list failure"));
      });

      it("retries the comment listing before submitting", async () => {
        const rateLimitError = Object.assign(new Error("Request failed"), { status: 429 });
        mockGithub.rest.pulls.listCommentsForReview.mockRejectedValueOnce(rateLimitError).mockResolvedValueOnce({ data: [{ ...first, id: 101, html_url: firstUrl }] });
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.listCommentsForReview).toHaveBeenCalledTimes(2);
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith(expect.objectContaining({ body: `- [Unvalidated input](${firstUrl}) \`src/a.ts:42\`` }));
      });

      it("deletes only this pending review when submitReview fails", async () => {
        mockGithub.rest.pulls.submitReview.mockRejectedValueOnce(new Error("Review submission failed"));
        expect(await buffer.submitReview()).toMatchObject({ success: false, error: expect.stringContaining("Review submission failed") });
        expect(mockGithub.rest.pulls.deletePendingReview).toHaveBeenCalledExactlyOnceWith(reviewParams);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
      });

      it("uses the body-only fallback when pending-review submission cannot anchor a comment", async () => {
        const error = new Error("Validation Failed");
        error.response = { data: { errors: [{ field: "comments[0].line", message: "Line could not be resolved" }] } };
        mockGithub.rest.pulls.submitReview.mockRejectedValueOnce(error);
        expect(await buffer.submitReview()).toMatchObject({ success: true, comment_count: 0 });
        expect(mockGithub.rest.pulls.deletePendingReview).toHaveBeenCalledExactlyOnceWith(reviewParams);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
        expect(mockGithub.rest.pulls.createReview.mock.calls[1][0].body).toContain("Comments that could not be inline-anchored");
      });

      it("retries a confirmed rate-limit refusal on the same pending review", async () => {
        const rateLimitError = Object.assign(new Error("Request failed"), { status: 429 });
        mockGithub.rest.pulls.submitReview.mockRejectedValueOnce(rateLimitError).mockResolvedValueOnce({ data: review });
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledTimes(2);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
        expect(mockGithub.rest.pulls.deletePendingReview).not.toHaveBeenCalled();
      });

      it("does not retry an ambiguous submission failure", async () => {
        mockGithub.rest.pulls.submitReview.mockRejectedValueOnce(Object.assign(new Error("socket hang up"), { code: "ECONNRESET" }));
        expect(await buffer.submitReview()).toMatchObject({ success: false, error: expect.stringContaining("socket hang up") });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledTimes(1);
      });

      it("retries submission with COMMENT on a self-authored PR", async () => {
        buffer.setReviewMetadata("[First](#aw_find1)", "APPROVE");
        mockGithub.rest.pulls.submitReview.mockRejectedValueOnce(new Error("Can not approve your own pull request"));
        expect(await buffer.submitReview()).toMatchObject({ success: true, event: "COMMENT" });
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenNthCalledWith(1, { ...reviewParams, event: "APPROVE", body: `[First](${firstUrl})` });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenNthCalledWith(2, { ...reviewParams, event: "COMMENT", body: `[First](${firstUrl})` });
        expect(mockGithub.rest.pulls.deletePendingReview).not.toHaveBeenCalled();
      });

      it("retries a rate-limited COMMENT retry on the same pending review", async () => {
        buffer.setReviewMetadata("[First](#aw_find1)", "APPROVE");
        const rateLimitError = Object.assign(new Error("Request failed"), { status: 429 });
        mockGithub.rest.pulls.submitReview.mockRejectedValueOnce(new Error("Can not approve your own pull request")).mockRejectedValueOnce(rateLimitError).mockResolvedValueOnce({ data: review });
        expect(await buffer.submitReview()).toMatchObject({ success: true, event: "COMMENT" });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledTimes(3);
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenNthCalledWith(3, { ...reviewParams, event: "COMMENT", body: `[First](${firstUrl})` });
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
        expect(mockGithub.rest.pulls.deletePendingReview).not.toHaveBeenCalled();
      });

      it("publishes directly then updates links when a pending review already exists", async () => {
        mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("User can only have one pending review per pull request"));
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenNthCalledWith(2, expect.objectContaining({ event: "COMMENT", body: expect.stringContaining("[Unvalidated input](#aw_find1)") }));
        expect(mockGithub.rest.pulls.updateReview).toHaveBeenCalledExactlyOnceWith({ ...reviewParams, body: expect.stringContaining(firstUrl) });
        expect(mockGithub.rest.pulls.submitReview).not.toHaveBeenCalled();
        expect(mockGithub.rest.pulls.deletePendingReview).not.toHaveBeenCalled();
      });

      it("keeps the existing pending review untouched when the summary update fails", async () => {
        mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("User can only have one pending review per pull request"));
        mockGithub.rest.pulls.updateReview.mockRejectedValueOnce(new Error("update unavailable"));
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
        expect(mockGithub.rest.pulls.updateReview).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ review_id: review.id }));
        expect(mockGithub.rest.pulls.deletePendingReview).not.toHaveBeenCalled();
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("update unavailable"));
      });

      it("keeps an unmatched reference when the review comment listing is incomplete", async () => {
        mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({ data: [] });
        expect(await buffer.submitReview()).toMatchObject({ success: true });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith(expect.objectContaining({ body: expect.stringContaining("[Unvalidated input](#aw_find1)") }));
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("#aw_find1"));
      });

      it("preserves unresolved links in a partial-anchor fallback", async () => {
        buffer.addComment({ ...first, line: 43, body: "Could not anchor", temporaryId: "aw_find2" });
        buffer.setReviewMetadata("[First](#aw_find1) and [Second](#aw_find2)", "COMMENT");
        const error = new Error("Line could not be resolved");
        error.response = { data: { errors: [{ field: "comments[1].line", message: "Line could not be resolved" }] } };
        mockGithub.rest.pulls.createReview.mockRejectedValueOnce(error);
        expect(await buffer.submitReview()).toMatchObject({ success: true, comment_count: 1 });
        expect(mockGithub.rest.pulls.submitReview).toHaveBeenCalledWith(expect.objectContaining({ body: expect.stringContaining(`[First](${firstUrl}) and [Second](#aw_find2)`) }));
        expect(mockGithub.rest.pulls.submitReview.mock.calls[0][0].body).toContain("Comments that could not be inline-anchored");
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("#aw_find2"));
      });
    });

    it("should skip when no comments and no metadata are present", async () => {
      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.skipped).toBe(true);
      expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
    });

    it("should skip when no review context is set", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.skipped).toBe(true);
      expect(result.reason).toContain("No review context available");
    });

    it("should fail when PR head SHA is missing", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 1,
        pullRequest: {},
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(result.error).toContain("head SHA not available");
      expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
      expect(mockGithub.rest.pulls.listReviews).not.toHaveBeenCalled();
    });

    it("should submit review with default COMMENT event when no metadata set", async () => {
      buffer.addComment({ path: "src/index.js", line: 10, body: "Fix this" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 100,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-100",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("COMMENT");
      expect(result.comment_count).toBe(1);
      expect(result.review_comments).toEqual([
        {
          repo: "owner/repo",
          pull_request_number: 42,
          metadata: { path: "src/index.js", line: 10, side: undefined, review_id: 100 },
        },
      ]);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledWith({
        owner: "owner",
        repo: "repo",
        pull_number: 42,
        commit_id: "abc123",
        event: "COMMENT",
        comments: [{ path: "src/index.js", line: 10, body: "Fix this" }],
      });
    });

    it.each([
      { submittedSide: "RIGHT", apiSide: "RIGHT", enriched: true },
      { submittedSide: undefined, apiSide: "RIGHT", enriched: true },
      { submittedSide: "RIGHT", apiSide: undefined, enriched: true },
      { submittedSide: undefined, apiSide: undefined, enriched: true },
      { submittedSide: undefined, apiSide: null, enriched: false },
      { submittedSide: "RIGHT", apiSide: null, enriched: false },
      { submittedSide: "LEFT", apiSide: "RIGHT", enriched: false },
      { submittedSide: "LEFT", apiSide: "LEFT", enriched: true },
    ])("resolves identities conservatively with submitted side $submittedSide and API side $apiSide", async ({ submittedSide, apiSide, enriched }) => {
      buffer.addComment({ path: "src/index.js", line: 10, body: "Fix this", ...(submittedSide !== undefined ? { side: submittedSide } : {}) });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: { id: 100, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-100" },
      });
      mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({
        data: [{ id: 200, node_id: "PRRC_200", html_url: "https://github.com/owner/repo/pull/42#discussion_r200", path: "src/index.js", line: 10, ...(apiSide !== undefined ? { side: apiSide } : {}) }],
      });

      const result = await buffer.submitReview();

      expect(mockGithub.rest.pulls.listCommentsForReview).toHaveBeenCalledWith({
        owner: "owner",
        repo: "repo",
        pull_number: 42,
        review_id: 100,
        per_page: 100,
      });
      expect(result.review_comments).toEqual([
        {
          ...(enriched ? { id: 200, url: "https://github.com/owner/repo/pull/42#discussion_r200" } : {}),
          repo: "owner/repo",
          pull_request_number: 42,
          metadata: { review_id: 100, ...(enriched ? { node_id: "PRRC_200" } : {}), path: "src/index.js", line: 10, side: submittedSide },
        },
      ]);
    });

    it.each([undefined, "RIGHT"])("does not enrich duplicate submitted anchors with first side %s and second side RIGHT", async firstSide => {
      buffer.addComment({ path: "src/index.js", line: 10, body: "First finding", ...(firstSide !== undefined ? { side: firstSide } : {}) });
      buffer.addComment({ path: "src/index.js", line: 10, body: "Second finding", side: "RIGHT" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: { id: 100, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-100" },
      });
      mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({
        data: [{ id: 200, node_id: "PRRC_200", html_url: "https://github.com/owner/repo/pull/42#discussion_r200", path: "src/index.js", line: 10, side: "RIGHT" }],
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.comment_count).toBe(2);
      expect(mockGithub.rest.pulls.createReview.mock.calls[0][0].comments).toHaveLength(2);
      expect(result.review_comments).toEqual([
        { repo: "owner/repo", pull_request_number: 42, metadata: { review_id: 100, path: "src/index.js", line: 10, side: firstSide } },
        { repo: "owner/repo", pull_request_number: 42, metadata: { review_id: 100, path: "src/index.js", line: 10, side: "RIGHT" } },
      ]);
      for (const comment of result.review_comments) {
        expect(comment.id).toBeUndefined();
        expect(comment.url).toBeUndefined();
      }
    });

    it.each([
      {
        scenario: "null anchors",
        expectedIds: [undefined, undefined],
        lookup: (first, second) => [
          { ...first, line: null, side: null },
          { ...second, line: null, start_line: null, side: null },
        ],
      },
      { scenario: "partial lookup", expectedIds: [200, undefined], lookup: first => [first] },
      { scenario: "reordered lookup", expectedIds: [200, 201], lookup: (first, second) => [second, first] },
      { scenario: "ambiguous identities", expectedIds: [undefined, 201], lookup: (first, second) => [first, { ...first, id: 202 }, second] },
    ])("preserves published anchors and dependent eligibility with $scenario", async ({ expectedIds, lookup }) => {
      const first = { path: "src/index.js", line: 10, body: "First finding", side: "RIGHT" };
      const second = { path: "src/index.js", line: 20, start_line: 18, body: "Second finding", side: "RIGHT" };
      buffer.addComment(first);
      buffer.addComment(second);
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: { id: 100, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-100" },
      });
      const firstIdentity = { ...first, id: 200, html_url: "https://github.com/owner/repo/pull/42#discussion_r200" };
      const secondIdentity = { ...second, id: 201, html_url: "https://github.com/owner/repo/pull/42#discussion_r201" };
      const data = lookup(firstIdentity, secondIdentity);
      mockGithub.rest.pulls.listCommentsForReview.mockResolvedValue({ data });
      const messages = [
        { type: "create_pull_request_review_comment", output_id: "so_000000000001" },
        { type: "create_pull_request_review_comment", output_id: "so_000000000002" },
        { type: "submit_pull_request_review", "depends-on": ["so_000000000001", "so_000000000002"] },
      ];
      const plan = buildSafeOutputDependencyPlan(messages);
      const records = [first, second].map((comment, messageIndex) => ({
        type: "create_pull_request_review_comment",
        messageIndex,
        success: true,
        result: { repo: "owner/repo", pull_request_number: 42, buffered: true, deferred_manifest: true, metadata: { path: comment.path, line: comment.line, start_line: comment.start_line, side: comment.side } },
      }));
      expect(checkSafeOutputDependencies(plan, 2, records, true)).toEqual({ state: "waiting" });

      const review = await buffer.submitReview();
      finalizeBufferedReviewExecutions(records, "owner/repo", 42, review);

      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledOnce();
      expect(review.review_comments).toHaveLength(2);
      expect(review.review_comments.map(comment => comment.metadata)).toEqual([
        expect.objectContaining({ path: first.path, line: 10, side: "RIGHT" }),
        expect.objectContaining({ path: second.path, line: 20, start_line: 18, side: "RIGHT" }),
      ]);
      expect(records.every(record => !record.skipped && !record.result.buffered && !record.result.deferred_manifest)).toBe(true);
      expect(checkSafeOutputDependencies(plan, 2, records, false)).toEqual({ state: "ready" });
      expect(review.review_comments.map(comment => comment.id)).toEqual(expectedIds);
    });

    it("should continue when before-state capture is rate-limited", async () => {
      buffer.setReviewMetadata("Looks good", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      const rateLimitError = new Error("API rate limit exceeded for installation");
      rateLimitError.response = {
        status: 403,
        headers: {
          "x-ratelimit-remaining": "0",
          "x-ratelimit-reset": String(Math.floor(Date.now() / 1000) + 60),
        },
      };
      mockGithub.rest.pulls.get.mockRejectedValueOnce(rateLimitError);
      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 101,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-101",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.before_state).toBeUndefined();
      expect(result.after_state).toBeUndefined();
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
      expect(mockGithub.rest.pulls.listReviews).not.toHaveBeenCalled();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Failed to capture before PR review state"));
    });

    it("should retry createReview once on rate-limit errors", async () => {
      const setTimeoutSpy = vi.spyOn(global, "setTimeout").mockImplementation(handler => {
        if (typeof handler === "function") {
          handler();
        }
        return 0;
      });
      try {
        buffer.setReviewMetadata("Looks good", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const rateLimitError = new Error("API rate limit exceeded for installation");
        rateLimitError.response = {
          status: 403,
          headers: {
            "x-ratelimit-remaining": "0",
            "retry-after": "1",
          },
        };
        mockGithub.rest.pulls.createReview.mockRejectedValueOnce(rateLimitError).mockResolvedValueOnce({
          data: {
            id: 102,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-102",
          },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
        expect(setTimeoutSpy).toHaveBeenCalledTimes(1);
        expect(setTimeoutSpy.mock.calls[0][1]).toBeGreaterThanOrEqual(1000);
        expect(setTimeoutSpy.mock.calls[0][1]).toBeLessThan(2000);
      } finally {
        setTimeoutSpy.mockRestore();
      }
    });

    it("should return success:false when createReview rate-limit retry is exhausted", async () => {
      const setTimeoutSpy = vi.spyOn(global, "setTimeout").mockImplementation(handler => {
        if (typeof handler === "function") {
          handler();
        }
        return 0;
      });
      try {
        buffer.setReviewMetadata("Looks good", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const rateLimitError = new Error("API rate limit exceeded for installation");
        rateLimitError.response = {
          status: 403,
          headers: {
            "x-ratelimit-remaining": "0",
            "retry-after": "1",
          },
        };
        mockGithub.rest.pulls.createReview.mockRejectedValue(rateLimitError);

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toBeDefined();
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
        expect(setTimeoutSpy).toHaveBeenCalledTimes(1);
      } finally {
        setTimeoutSpy.mockRestore();
      }
    });

    it("should capture before and after review state metadata", async () => {
      buffer.setReviewMetadata("Looks good", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.listReviews.mockResolvedValueOnce({ data: [{ id: 1, user: { login: "existing-reviewer" }, state: "COMMENTED" }] });
      mockGithub.rest.pulls.listReviews.mockResolvedValueOnce({
        data: [
          { id: 1, user: { login: "existing-reviewer" }, state: "COMMENTED" },
          { id: 2, user: { login: "github-actions[bot]" }, state: "COMMENTED" },
        ],
      });
      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 2,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-2",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.before_state).toEqual({
        requested_reviewers: ["existing-reviewer"],
        requested_team_reviewers: [],
        reviews: [{ id: 1, user: "existing-reviewer", state: "COMMENTED" }],
      });
      expect(result.after_state).toEqual({
        requested_reviewers: ["existing-reviewer"],
        requested_team_reviewers: [],
        reviews: [
          { id: 1, user: "existing-reviewer", state: "COMMENTED" },
          { id: 2, user: "github-actions[bot]", state: "COMMENTED" },
        ],
      });
    });

    it("should submit review with metadata when set", async () => {
      buffer.addComment({ path: "src/index.js", line: 10, body: "Fix this" });
      buffer.setReviewMetadata("Please address these issues.", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 200,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-200",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("REQUEST_CHANGES");
      expect(result.review_id).toBe(200);
      expect(result.url).toBe("https://github.com/owner/repo/pull/42#pullrequestreview-200");
      expect(result.number).toBe(42);
      expect(result.metadata).toEqual({
        review_id: 200,
        review_event: "REQUEST_CHANGES",
      });

      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.event).toBe("REQUEST_CHANGES");
      expect(callArgs.body).toContain("Please address these issues.");
    });

    it("should submit body-only review when metadata set but no comments", async () => {
      buffer.setReviewMetadata("LGTM! Approving this change.", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 600,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-600",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("APPROVE");
      expect(result.comment_count).toBe(0);

      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.event).toBe("APPROVE");
      expect(callArgs.body).toContain("LGTM\\! Approving this change.");
      // No comments array when empty
      expect(callArgs.comments).toBeUndefined();
    });

    it("should preserve hidden reference definitions in the submitted review body", async () => {
      buffer.setReviewMetadata("Body text.\n\n[my-marker]: #score=85,run_id=1,run_attempt=1\n[my-data]: #v=1,data=H4sIAAAA-abc_def_ghi", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 601, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-601" } });

      const result = await buffer.submitReview();
      const body = mockGithub.rest.pulls.createReview.mock.calls[0][0].body;

      expect(result.success).toBe(true);
      expect(body).toBe("Body text.\n\n[my-marker]: #score=85,run_id=1,run_attempt=1\n\n[my-data]: #v=1,data=H4sIAAAA-abc_def_ghi");
      expect(body).toContain("[my-marker]: #score=85,run_id=1,run_attempt=1");
      expect(body).toContain("[my-data]: #v=1,data=H4sIAAAA-abc_def_ghi");
      expect(body).not.toContain("\\[my-marker\\]");
      expect(body).not.toContain("abc\\_def\\_ghi");
    });

    it("should use GH_AW_HEAD_SHA from env instead of live PR head SHA", async () => {
      const previousHeadSHA = process.env.GH_AW_HEAD_SHA;
      process.env.GH_AW_HEAD_SHA = "original-reviewed-sha";
      try {
        buffer.setReviewMetadata("Review with pinned commit", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "live-head-sha-pushed-later" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: {
            id: 700,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-700",
          },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        // The env var sha must be passed as commit_id, not the live head sha
        const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
        expect(callArgs.commit_id).toBe("original-reviewed-sha");
      } finally {
        if (previousHeadSHA !== undefined) {
          process.env.GH_AW_HEAD_SHA = previousHeadSHA;
        } else {
          delete process.env.GH_AW_HEAD_SHA;
        }
      }
    });

    it("should fall back to pullRequest.head.sha when GH_AW_HEAD_SHA is not set", async () => {
      const previousHeadSHA = process.env.GH_AW_HEAD_SHA;
      delete process.env.GH_AW_HEAD_SHA;
      try {
        buffer.setReviewMetadata("Regular review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "current-head-sha" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: {
            id: 800,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-800",
          },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
        expect(callArgs.commit_id).toBe("current-head-sha");
      } finally {
        if (previousHeadSHA !== undefined) {
          process.env.GH_AW_HEAD_SHA = previousHeadSHA;
        }
      }
    });

    it("should include multi-line comment fields with side fallback for start_side", async () => {
      buffer.addComment({
        path: "src/index.js",
        line: 15,
        body: "Multi-line issue",
        start_line: 10,
        side: "RIGHT",
      });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 300,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-300",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);

      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // When start_side is not explicitly set, falls back to side
      expect(callArgs.comments[0]).toEqual({
        path: "src/index.js",
        line: 15,
        body: "Multi-line issue",
        start_line: 10,
        side: "RIGHT",
        start_side: "RIGHT",
      });
    });

    it("should use explicit start_side when provided", async () => {
      buffer.addComment({
        path: "src/index.js",
        line: 15,
        body: "Cross-side comment",
        start_line: 10,
        side: "RIGHT",
        start_side: "LEFT",
      });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 300,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-300",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);

      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.comments[0]).toEqual({
        path: "src/index.js",
        line: 15,
        body: "Cross-side comment",
        start_line: 10,
        side: "RIGHT",
        start_side: "LEFT",
      });
    });

    it("should append footer when footer context is set", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 400,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-400",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);

      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.body).toContain("Review body");
      // Footer generated by messages_footer.cjs
      expect(callArgs.body).toContain("test-workflow");
    });

    it("should append body footer independently after the generated footer", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        bodyFooter: "Policy for {workflow_name}",
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: { id: 406, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-406" },
      });
      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const body = mockGithub.rest.pulls.createReview.mock.calls[0][0].body;
      expect(body).toContain("Policy for test-workflow");
      expect(body.indexOf("Generated by")).toBeLessThan(body.indexOf("Policy for"));
    });

    it("fits large review summaries without shortening generated or configured footers", async () => {
      const policy = "POLICY-START " + "f".repeat(1000) + " POLICY-END";
      buffer.setReviewMetadata("x".repeat(100000), "COMMENT");
      buffer.setReviewContext({ repo: "owner/repo", repoParts: { owner: "owner", repo: "repo" }, pullRequestNumber: 42, pullRequest: { head: { sha: "abc123" } } });
      buffer.setFooterContext({ workflowName: "test-workflow", runUrl: "https://github.com/owner/repo/actions/runs/123", bodyFooter: policy });
      mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 407, html_url: "review-url" } });
      expect((await buffer.submitReview()).success).toBe(true);
      const body = mockGithub.rest.pulls.createReview.mock.calls[0][0].body;
      expect(body.length).toBeLessThanOrEqual(65000);
      expect(body).toContain("Content redacted to fit size limit.");
      expect(body).toContain("> Generated by [test-workflow]");
      expect(body).toContain("<!-- gh-aw-agentic-workflow:");
      expect(body).toContain(policy);
    });

    it("preserves complete review and inline footers plus caller marker in size-limited fallbacks", async () => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        const policy = "REVIEW-POLICY-START " + "f".repeat(1000) + " REVIEW-POLICY-END";
        const commentFooter = "\n\nINLINE-POLICY-START " + "f".repeat(1000) + " INLINE-POLICY-END";
        buffer.addComment({ path: "file.js", line: 5, body: "agent-comment-" + "x".repeat(1000) + commentFooter, bodyFooter: commentFooter });
        buffer.setReviewMetadata("x".repeat(64980), "COMMENT");
        buffer.setReviewContext({ repo: "owner/repo", repoParts: { owner: "owner", repo: "repo" }, pullRequestNumber: 42, pullRequest: { head: { sha: "abc123" } } });
        buffer.setFooterContext({ workflowName: "test-workflow", runUrl: "https://github.com/owner/repo/actions/runs/123", bodyFooter: policy });
        mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Line could not be resolved")).mockResolvedValueOnce({ data: { id: 408, html_url: "review-url" } });
        expect((await buffer.submitReview()).success).toBe(true);
        const body = mockGithub.rest.pulls.createReview.mock.calls[1][0].body;
        expect(body.length).toBeLessThanOrEqual(65000);
        expect(body).toContain("Content redacted to fit size limit.");
        expect(body).toContain("agent-comment-" + "x".repeat(486) + "...");
        expect(body).not.toContain("x".repeat(1000));
        expect(body).toContain(policy);
        expect(body).toContain(commentFooter);
        expect(body).toContain('[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"');
        expect(mockGithub.rest.pulls.createReview.mock.calls[0][0].comments[0]).not.toHaveProperty("bodyFooter");
      } finally {
        if (previousCallerWorkflowId === undefined) delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        else process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
      }
    });

    it("rejects protected review overflow before submitting anything", async () => {
      buffer.setReviewMetadata("Normal summary", "COMMENT");
      buffer.setReviewContext({ repo: "owner/repo", repoParts: { owner: "owner", repo: "repo" }, pullRequestNumber: 42, pullRequest: { head: { sha: "abc123" } } });
      buffer.setFooterContext({ workflowName: "test-workflow", runUrl: "https://github.com/owner/repo/actions/runs/123", bodyFooter: "f".repeat(65000) });
      await expect(buffer.submitReview()).rejects.toThrow("protected markers, footers, and framework content");
      expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
    });

    it("should append durable workflow-call-id marker to review body when available", async () => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        buffer.addComment({ path: "test.js", line: 1, body: "comment" });
        buffer.setReviewMetadata("Review body", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        buffer.setFooterContext({
          workflowName: "test-workflow",
          runUrl: "https://github.com/owner/repo/actions/runs/123",
          workflowSource: "owner/repo/workflows/test.md@v1",
          workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: {
            id: 405,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-405",
          },
        });

        const result = await buffer.submitReview();
        expect(result.success).toBe(true);

        const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
        expect(callArgs.body).toContain('[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"');
      } finally {
        if (previousCallerWorkflowId === undefined) {
          delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        } else {
          process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
        }
      }
    });

    it("should retain caller provenance when the visible footer is disabled", async () => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        buffer.setReviewMetadata("Clean review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        buffer.setFooterMode("none");
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 406, html_url: "review-url" } });

        expect((await buffer.submitReview()).success).toBe(true);
        expect(mockGithub.rest.pulls.createReview.mock.calls[0][0].body).toBe('Clean review\n\n[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"');
      } finally {
        if (previousCallerWorkflowId === undefined) delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        else process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
      }
    });

    it("should skip footer when setIncludeFooter('none') is called", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setIncludeFooter("none");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 401,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-401",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.body).toBe("Review body");
      expect(callArgs.body).not.toContain("test-workflow");
    });

    it("should add footer even when review body is empty", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 402,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-402",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should still be added to track which workflow submitted the review
      expect(callArgs.body).toContain("test-workflow");
    });

    it("should separate body from footer with a blank line for proper markdown rendering", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body content", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 403,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-403",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // The footer blockquote must be preceded by at least one blank line
      // so Markdown parses the "> Generated by" quote section correctly.
      expect(callArgs.body).toMatch(/\n\n> /);
      expect(callArgs.body).not.toMatch(/[^\n]\n> /);
    });

    it("should retry with COMMENT when APPROVE is rejected on own PR", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("LGTM", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" }, user: { login: "bot-user" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Can not approve your own pull request")).mockResolvedValueOnce({
        data: {
          id: 700,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-700",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("COMMENT");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.event).toBe("COMMENT");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Cannot submit APPROVE review on own PR"));
    });

    it("should retry rate-limited own-PR fallback submission", async () => {
      const setTimeoutSpy = vi.spyOn(global, "setTimeout").mockImplementation(handler => {
        if (typeof handler === "function") {
          handler();
        }
        return 0;
      });
      try {
        buffer.addComment({ path: "test.js", line: 1, body: "comment" });
        buffer.setReviewMetadata("LGTM", "APPROVE");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" }, user: { login: "bot-user" } },
        });

        const ownPrError = new Error("Can not approve your own pull request");
        const rateLimitError = new Error("API rate limit exceeded for installation");
        rateLimitError.response = {
          status: 403,
          headers: {
            "x-ratelimit-remaining": "0",
            "retry-after": "1",
          },
        };

        mockGithub.rest.pulls.createReview
          .mockRejectedValueOnce(ownPrError)
          .mockRejectedValueOnce(rateLimitError)
          .mockResolvedValueOnce({
            data: {
              id: 1700,
              html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-1700",
            },
          });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.event).toBe("COMMENT");
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(3);
        expect(setTimeoutSpy).toHaveBeenCalledTimes(1);
      } finally {
        setTimeoutSpy.mockRestore();
      }
    });

    it("should retry with COMMENT when REQUEST_CHANGES is rejected on own PR", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Fix this", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" }, user: { login: "bot-user" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Can not request changes on your own pull request")).mockResolvedValueOnce({
        data: {
          id: 701,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-701",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("COMMENT");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.event).toBe("COMMENT");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Cannot submit REQUEST_CHANGES review on own PR"));
    });

    it("should not retry when APPROVE succeeds (reviewer is different from PR author)", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("LGTM", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" }, user: { login: "pr-author" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 702,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-702",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("APPROVE");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.event).toBe("APPROVE");
    });

    it("should not retry with COMMENT when event is already COMMENT and API error occurs", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Some feedback", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" }, user: { login: "bot-user" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValue(new Error("Validation Failed"));

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
    });

    it("should return failure when retry also fails", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("LGTM", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" }, user: { login: "bot-user" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Can not approve your own pull request")).mockRejectedValueOnce(new Error("Some other error"));

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(result.error).toContain("Some other error");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
    });

    it("should fall back to body-only COMMENT when own-PR COMMENT retry also fails with line-resolution error", async () => {
      buffer.addComment({ path: "file.go", line: 10, body: "Inline comment" });
      buffer.setReviewMetadata("Fix this", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" }, user: { login: "bot-user" } },
      });

      mockGithub.rest.pulls.createReview
        // Initial attempt — own-PR 422
        .mockRejectedValueOnce(new Error("Can not request changes on your own pull request"))
        // COMMENT retry with inline comments — line unresolvable
        .mockRejectedValueOnce(new Error('Unprocessable Entity: "Line could not be resolved"'))
        // Body-only COMMENT fallback — success
        .mockResolvedValueOnce({
          data: {
            id: 800,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-800",
          },
        });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("COMMENT");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(3);
      const bodyOnlyArgs = mockGithub.rest.pulls.createReview.mock.calls[2][0];
      expect(bodyOnlyArgs.event).toBe("COMMENT");
      expect(bodyOnlyArgs.comments).toBeUndefined();
      expect(bodyOnlyArgs.body).toContain("Inline comment");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("COMMENT retry on own PR failed with unresolvable line(s)"));
    });

    it("should skip (success:true, skipped:true) when PR is permanently locked after all retries", async () => {
      const setTimeoutSpy = vi.spyOn(global, "setTimeout").mockImplementation(handler => {
        if (typeof handler === "function") {
          handler();
        }
        return 0;
      });
      try {
        buffer.setReviewMetadata("Looks good", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const lockedError = Object.assign(new Error("lock prevents review"), { status: 422 });
        mockGithub.rest.pulls.createReview.mockRejectedValue(lockedError);

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.skipped).toBe(true);
        expect(result.pr_locked).toBe(true);
        expect(result.reason).toContain("locked");
        // 1 initial + 3 retries
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(4);
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("lock prevents review"));
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Review skipped"));
      } finally {
        setTimeoutSpy.mockRestore();
      }
    });

    it("should succeed when locked-PR retry eventually unlocks", async () => {
      const setTimeoutSpy = vi.spyOn(global, "setTimeout").mockImplementation(handler => {
        if (typeof handler === "function") {
          handler();
        }
        return 0;
      });
      try {
        buffer.setReviewMetadata("Looks good", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const lockedError = Object.assign(new Error("lock prevents review"), { status: 422 });
        mockGithub.rest.pulls.createReview
          .mockRejectedValueOnce(lockedError)
          .mockRejectedValueOnce(lockedError)
          .mockResolvedValueOnce({
            data: {
              id: 999,
              html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-999",
            },
          });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.skipped).toBeUndefined();
        expect(result.review_id).toBe(999);
        // 1 initial + 2 locked retries (third attempt succeeds)
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(3);
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Retrying 3 time(s)"));
      } finally {
        setTimeoutSpy.mockRestore();
      }
    });

    it("should return failure when lock retry encounters a different error", async () => {
      const setTimeoutSpy = vi.spyOn(global, "setTimeout").mockImplementation(handler => {
        if (typeof handler === "function") {
          handler();
        }
        return 0;
      });
      try {
        buffer.setReviewMetadata("Looks good", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const lockedError = Object.assign(new Error("lock prevents review"), { status: 422 });
        const otherError = Object.assign(new Error("bad request"), { status: 400 });
        mockGithub.rest.pulls.createReview.mockRejectedValueOnce(lockedError).mockRejectedValueOnce(otherError);

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toContain("bad request");
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      } finally {
        setTimeoutSpy.mockRestore();
      }
    });

    it("should dismiss only older same-workflow blocking reviews after a clean replacement", async () => {
      const previousWorkflowId = process.env.GH_AW_WORKFLOW_ID;
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata("Updated review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: {
            id: 900,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-900",
          },
        });
        mockGithub.rest.pulls.listReviews.mockResolvedValue({
          data: [
            { id: 100, state: "CHANGES_REQUESTED", user: { login: "github-actions[bot]", type: "Bot" }, body: '[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"\nOld blocking review' },
            { id: 101, state: "CHANGES_REQUESTED", user: { login: "human-user", type: "User" }, body: "<!-- gh-aw-workflow-call-id: owner/repo/CallerA -->" },
            { id: 102, state: "APPROVED", user: { login: "github-actions[bot]", type: "Bot" }, body: "<!-- gh-aw-workflow-call-id: owner/repo/CallerA -->" },
            { id: 103, state: "CHANGES_REQUESTED", user: { login: "github-actions[bot]", type: "Bot" }, body: '[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerB"' },
            { id: 104, state: "CHANGES_REQUESTED", user: { login: "github-actions[bot]", type: "Bot" }, body: "<!-- gh-aw-workflow-id: test-workflow -->" },
            { id: 901, state: "CHANGES_REQUESTED", user: { login: "github-actions[bot]", type: "Bot" }, body: '[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"' },
          ],
        });
        mockGithub.rest.pulls.dismissReview.mockResolvedValue({ data: {} });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        // submitReview() reads reviews before superseding, during supersede
        // candidate selection, and again after review creation for after-state.
        expect(mockGithub.rest.pulls.listReviews).toHaveBeenCalledTimes(3);
        expect(mockGithub.rest.pulls.dismissReview).toHaveBeenCalledTimes(1);
        expect(mockGithub.rest.pulls.dismissReview).toHaveBeenCalledWith({
          owner: "owner",
          repo: "repo",
          pull_number: 42,
          review_id: 100,
          message: "Superseded by updated review from same workflow.",
        });
      } finally {
        if (previousWorkflowId === undefined) {
          delete process.env.GH_AW_WORKFLOW_ID;
        } else {
          process.env.GH_AW_WORKFLOW_ID = previousWorkflowId;
        }
        if (previousCallerWorkflowId === undefined) {
          delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        } else {
          process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
        }
      }
    });

    it("does not supersede older blocking reviews when review output is incomplete", async () => {
      const previousWorkflowId = process.env.GH_AW_WORKFLOW_ID;
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata("Updated review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 901, html_url: "review-url" } });
        mockGithub.rest.pulls.listReviews.mockResolvedValue({
          data: [{ id: 100, state: "CHANGES_REQUESTED", user: { login: "github-actions[bot]", type: "Bot" }, body: "<!-- gh-aw-workflow-id: test-workflow -->" }],
        });

        expect((await buffer.submitReview([], { outputIncomplete: true })).success).toBe(true);
        expect(mockGithub.rest.pulls.dismissReview).not.toHaveBeenCalled();
      } finally {
        if (previousWorkflowId === undefined) delete process.env.GH_AW_WORKFLOW_ID;
        else process.env.GH_AW_WORKFLOW_ID = previousWorkflowId;
      }
    });

    it("supersedes a matching review published by the authenticated user-owned token", async () => {
      const previousWorkflowId = process.env.GH_AW_WORKFLOW_ID;
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      mockGithub.graphql.mockResolvedValueOnce({ viewer: { login: "reviewer-user" } });
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata("Updated review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 901, html_url: "review-url" } });
        mockGithub.rest.pulls.listReviews.mockResolvedValue({
          data: [
            { id: 100, state: "CHANGES_REQUESTED", user: { login: "reviewer-user", type: "User" }, body: "<!-- gh-aw-workflow-id: test-workflow -->" },
            { id: 101, state: "CHANGES_REQUESTED", user: { login: "another-user", type: "User" }, body: "<!-- gh-aw-workflow-id: test-workflow -->" },
          ],
        });

        expect((await buffer.submitReview()).success).toBe(true);
        expect(mockGithub.graphql).toHaveBeenCalledWith("query { viewer { login } }");
        expect(mockGithub.rest.pulls.dismissReview).toHaveBeenCalledOnce();
        expect(mockGithub.rest.pulls.dismissReview).toHaveBeenCalledWith({
          owner: "owner",
          repo: "repo",
          pull_number: 42,
          review_id: 100,
          message: "Superseded by updated review from same workflow.",
        });
      } finally {
        if (previousWorkflowId === undefined) delete process.env.GH_AW_WORKFLOW_ID;
        else process.env.GH_AW_WORKFLOW_ID = previousWorkflowId;
      }
    });

    it("should supersede a persisted blocking review with the selected client without dismissing another workflow's review", async () => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      const previousWorkflowId = process.env.GH_AW_WORKFLOW_ID;
      process.env.GH_AW_WORKFLOW_ID = "shared-workflow";
      const reviews = [];
      const persistReview = async params => {
        const review = {
          id: reviews.length + 1,
          html_url: `review-${reviews.length + 1}`,
          state: params.event === "REQUEST_CHANGES" ? "CHANGES_REQUESTED" : "COMMENTED",
          user: { type: "Bot" },
          // GitHub does not retain HTML comments in review bodies.
          body: (params.body || "").replace(/<!--[\s\S]*?-->/g, "").trim(),
        };
        reviews.push(review);
        return { data: review };
      };
      mockGithub.rest.pulls.createReview.mockImplementation(persistReview);
      mockGithub.rest.pulls.listReviews.mockImplementation(async () => ({ data: reviews }));
      mockGithub.rest.pulls.dismissReview.mockImplementation(async ({ review_id }) => {
        reviews.find(review => review.id === review_id).state = "DISMISSED";
        return { data: {} };
      });
      const appClient = {
        rest: {
          pulls: {
            ...mockGithub.rest.pulls,
            createReview: vi.fn(persistReview),
            dismissReview: vi.fn(async ({ review_id }) => {
              reviews.find(review => review.id === review_id).state = "DISMISSED";
              return { data: {} };
            }),
          },
        },
      };
      try {
        for (const caller of ["owner/repo/CallerA", "owner/repo/CallerB"]) {
          process.env.GH_AW_CALLER_WORKFLOW_ID = caller;
          const blocking = createReviewBuffer();
          blocking.setReviewMetadata("Blocking finding", "REQUEST_CHANGES");
          blocking.setReviewContext({
            repo: "owner/repo",
            repoParts: { owner: "owner", repo: "repo" },
            pullRequestNumber: 42,
            pullRequest: { head: { sha: "abc123" } },
          });
          blocking.setFooterMode("none");
          expect((await blocking.submitReview()).success).toBe(true);
        }

        process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
        const replacement = createReviewBuffer();
        replacement.setReviewMetadata("No findings", "COMMENT", appClient);
        replacement.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        replacement.setFooterMode("none");
        replacement.setSupersedeOlderReviews(true);
        expect((await replacement.submitReview()).success).toBe(true);
        expect(reviews.map(review => review.state)).toEqual(["DISMISSED", "CHANGES_REQUESTED", "COMMENTED"]);
        expect(appClient.rest.pulls.createReview).toHaveBeenCalledOnce();
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
        expect(appClient.rest.pulls.dismissReview).toHaveBeenCalledExactlyOnceWith({
          owner: "owner",
          repo: "repo",
          pull_number: 42,
          review_id: reviews[0].id,
          message: "Superseded by updated review from same workflow.",
        });
        expect(mockGithub.rest.pulls.dismissReview).not.toHaveBeenCalled();
        expect(reviews[0].body).toContain('[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"');
      } finally {
        if (previousCallerWorkflowId === undefined) delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        else process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
        if (previousWorkflowId === undefined) delete process.env.GH_AW_WORKFLOW_ID;
        else process.env.GH_AW_WORKFLOW_ID = previousWorkflowId;
      }
    });

    it.each([
      ["REQUEST_CHANGES", false],
      ["COMMENT", true],
    ])("should not supersede a blocking review after %s with inline findings=%s", async (event, withComment) => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata("Finding remains", event);
        if (withComment) buffer.addComment({ path: "test.js", line: 1, body: "Finding" });
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 901, html_url: "review-url" } });
        mockGithub.rest.pulls.listReviews.mockResolvedValue({
          data: [{ id: 100, state: "CHANGES_REQUESTED", user: { type: "Bot" }, body: '[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"' }],
        });

        expect((await buffer.submitReview()).success).toBe(true);
        expect(mockGithub.rest.pulls.dismissReview).not.toHaveBeenCalled();
      } finally {
        if (previousCallerWorkflowId === undefined) delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        else process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
      }
    });

    it.each([
      ["", false],
      ["Updated review", true],
    ])("does not treat dropped inline findings as a clean review with body %j", async (reviewBody, shouldSubmit) => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setFooterMode("none");
        buffer.setReviewMetadata(reviewBody, "COMMENT");
        buffer.addComment({ path: "missing.js", line: 1, body: "Finding" });
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        mockGithub.rest.pulls.listFiles.mockResolvedValue({ data: [{ filename: "changed.js" }] });
        mockGithub.rest.pulls.createReview.mockResolvedValue({ data: { id: 901, html_url: "review-url" } });
        mockGithub.rest.pulls.listReviews.mockResolvedValue({
          data: [{ id: 100, state: "CHANGES_REQUESTED", user: { type: "Bot" }, body: '[gh-aw-workflow-call-id]: # "owner%2Frepo%2FCallerA"' }],
        });

        expect((await buffer.submitReview()).success).toBe(shouldSubmit);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(shouldSubmit ? 1 : 0);
        expect(mockGithub.rest.pulls.dismissReview).not.toHaveBeenCalled();
      } finally {
        if (previousCallerWorkflowId === undefined) delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        else process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
      }
    });

    it.each(["   ", " \n\t "])("does not submit or supersede for whitespace-only review body %j", async body => {
      const previousCallerWorkflowId = process.env.GH_AW_CALLER_WORKFLOW_ID;
      process.env.GH_AW_CALLER_WORKFLOW_ID = "owner/repo/CallerA";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata(body, "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toContain("Empty review");
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
        expect(mockGithub.rest.pulls.dismissReview).not.toHaveBeenCalled();
      } finally {
        if (previousCallerWorkflowId === undefined) delete process.env.GH_AW_CALLER_WORKFLOW_ID;
        else process.env.GH_AW_CALLER_WORKFLOW_ID = previousCallerWorkflowId;
      }
    });

    it("should warn and continue when stale review dismissal fails", async () => {
      const previousWorkflowId = process.env.GH_AW_WORKFLOW_ID;
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata("Updated review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: {
            id: 901,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-901",
          },
        });
        mockGithub.rest.pulls.listReviews.mockResolvedValue({
          data: [{ id: 200, state: "CHANGES_REQUESTED", user: { login: "github-actions[bot]", type: "Bot" }, body: "<!-- gh-aw-workflow-id: test-workflow -->" }],
        });
        mockGithub.rest.pulls.dismissReview.mockRejectedValue(new Error("permission denied"));

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Failed to dismiss stale review #200"));
      } finally {
        if (previousWorkflowId === undefined) {
          delete process.env.GH_AW_WORKFLOW_ID;
        } else {
          process.env.GH_AW_WORKFLOW_ID = previousWorkflowId;
        }
      }
    });

    it("should warn and continue when stale review listing fails", async () => {
      const previousWorkflowId = process.env.GH_AW_WORKFLOW_ID;
      process.env.GH_AW_WORKFLOW_ID = "test-workflow";
      try {
        buffer.setSupersedeOlderReviews(true);
        buffer.setReviewMetadata("Updated review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: {
            id: 902,
            html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-902",
          },
        });
        mockGithub.rest.pulls.listReviews.mockResolvedValueOnce({ data: [] }).mockRejectedValueOnce(new Error("rate limited")).mockResolvedValueOnce({ data: [] });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Failed to supersede older reviews"));
        expect(mockGithub.rest.pulls.dismissReview).not.toHaveBeenCalled();
      } finally {
        if (previousWorkflowId === undefined) {
          delete process.env.GH_AW_WORKFLOW_ID;
        } else {
          process.env.GH_AW_WORKFLOW_ID = previousWorkflowId;
        }
      }
    });

    it("should handle API errors gracefully", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValue(new Error("Validation Failed"));

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(result.error).toContain("Validation Failed");
    });

    it("should retry as body-only review when Line could not be resolved error occurs", async () => {
      buffer.addComment({ path: ".changeset/some-file.md", line: 1, body: "Review comment on line 1" });
      buffer.addComment({ path: ".github/workflows/ace-editor.lock.yml", line: 1, body: "Another review comment" });
      buffer.addComment({ path: "src/new_file.js", line: 42, body: "A third inline comment that should be preserved in the fallback body" });
      buffer.setReviewMetadata("Reviewed with comments.", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 21946,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error('Unprocessable Entity: "Line could not be resolved"')).mockResolvedValueOnce({
        data: {
          id: 800,
          html_url: "https://github.com/owner/repo/pull/21946#pullrequestreview-800",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.review_id).toBe(800);
      expect(result.comment_count).toBe(0);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      // Second call should have no comments array
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.comments).toBeUndefined();
      expect(retryArgs.body).toContain("### Comments that could not be inline-anchored");
      expect(retryArgs.body).toContain("<details>\n<summary>.changeset/some-file.md:1</summary>");
      expect(retryArgs.body).toContain("Review comment on line 1");
      expect(retryArgs.body).toContain("<details>\n<summary>.github/workflows/ace-editor.lock.yml:1</summary>");
      expect(retryArgs.body).toContain("Another review comment");
      expect(retryArgs.body).toContain("<details>\n<summary>src/new_file.js:42</summary>");
      expect(retryArgs.body).toContain("A third inline comment that should be preserved in the fallback body");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Line could not be resolved"));
    });

    it("should retry with resolvable inline comments when API identifies specific unresolvable comment indexes", async () => {
      buffer.addComment({ path: "src/valid-one.js", line: 11, body: "First resolvable inline comment" });
      buffer.addComment({ path: "src/unresolved.js", line: 99, body: "This one cannot be anchored" });
      buffer.addComment({ path: "src/valid-two.js", line: 22, body: "Second resolvable inline comment" });
      buffer.setReviewMetadata("Reviewed with comments.", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 21946,
        pullRequest: { head: { sha: "abc123" } },
      });

      const unresolvedError = new Error('Unprocessable Entity: "Line could not be resolved"');
      // @ts-ignore - Simulate Octokit error response payload with indexed comment field.
      unresolvedError.response = { data: { errors: [{ field: "comments[1].line", message: "Line could not be resolved" }] } };

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(unresolvedError).mockResolvedValueOnce({
        data: {
          id: 803,
          html_url: "https://github.com/owner/repo/pull/21946#pullrequestreview-803",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.review_id).toBe(803);
      expect(result.comment_count).toBe(2);
      // The manifest must reflect the actually-submitted (resolvable) comments, not an
      // arbitrary first-N slice of the original buffered comments — the removed index
      // was in the middle (index 1), so a first-N slice would wrongly report the
      // unresolved comment as submitted and drop the second resolvable one.
      expect(result.review_comments.map(c => c.metadata.path)).toEqual(["src/valid-one.js", "src/valid-two.js"]);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.comments).toHaveLength(2);
      expect(retryArgs.comments.map(comment => comment.path)).toEqual(["src/valid-one.js", "src/valid-two.js"]);
      expect(retryArgs.body).toContain("### Comments that could not be inline-anchored");
      expect(retryArgs.body).toContain("<details>\n<summary>src/unresolved.js:99</summary>");
      expect(retryArgs.body).toContain("This one cannot be anchored");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Retrying with 2 resolvable inline comment(s)"));
    });

    it.each([0, 1])("retains required inline comment when fallback drops index %i", async invalidIndex => {
      buffer.addComment({ path: "required.js", line: 1, body: "Required", side: "RIGHT" });
      buffer.addComment({ path: "optional.js", line: 2, body: "Optional", side: "RIGHT" });
      buffer.setReviewMetadata("Summary", "COMMENT");
      buffer.setReviewContext({ repo: "owner/repo", repoParts: { owner: "owner", repo: "repo" }, pullRequestNumber: 42, pullRequest: { head: { sha: "abc123" } } });
      const error = new Error("Line could not be resolved");
      // @ts-ignore - Simulate an Octokit validation error.
      error.response = { data: { errors: [{ field: `comments[${invalidIndex}].line`, message: "Line could not be resolved" }] } };
      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(error);
      if (invalidIndex === 1) mockGithub.rest.pulls.createReview.mockResolvedValueOnce({ data: { id: 800, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-800" } });
      const result = await buffer.submitReview([{ path: "required.js", line: 1, side: "RIGHT" }]);
      expect(result.success).toBe(invalidIndex === 1);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(invalidIndex === 1 ? 2 : 1);
      if (invalidIndex === 1) expect(mockGithub.rest.pulls.createReview.mock.calls[1][0].comments.map(comment => comment.path)).toEqual(["required.js"]);
    });

    it("should retry with resolvable inline comments when API identifies a specific unresolvable path index", async () => {
      buffer.addComment({ path: "src/valid-one.js", line: 11, body: "First resolvable inline comment" });
      buffer.addComment({ path: "src/missing.js", line: 99, body: "This path is not in the diff" });
      buffer.addComment({ path: "src/valid-two.js", line: 22, body: "Second resolvable inline comment" });
      buffer.setReviewMetadata("Reviewed with comments.", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 21946,
        pullRequest: { head: { sha: "abc123" } },
      });

      const unresolvedError = new Error('Unprocessable Entity: "Path could not be resolved"');
      // @ts-ignore - Simulate Octokit error response payload with indexed comment field.
      unresolvedError.response = { data: { errors: [{ field: "comments[1].path", message: "Path could not be resolved" }] } };

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(unresolvedError).mockResolvedValueOnce({
        data: {
          id: 804,
          html_url: "https://github.com/owner/repo/pull/21946#pullrequestreview-804",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.review_id).toBe(804);
      expect(result.comment_count).toBe(2);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.comments).toHaveLength(2);
      expect(retryArgs.comments.map(comment => comment.path)).toEqual(["src/valid-one.js", "src/valid-two.js"]);
      expect(retryArgs.body).toContain("### Comments that could not be inline-anchored");
      expect(retryArgs.body).toContain("<details>\n<summary>src/missing.js:99</summary>");
      expect(retryArgs.body).toContain("This path is not in the diff");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Retrying with 2 resolvable inline comment(s)"));
    });

    it("should fall back to body-only with all comments when partial-anchor retry also fails", async () => {
      buffer.addComment({ path: "src/valid-one.js", line: 11, body: "First resolvable inline comment" });
      buffer.addComment({ path: "src/unresolved.js", line: 99, body: "This one cannot be anchored" });
      buffer.addComment({ path: "src/valid-two.js", line: 22, body: "Second resolvable inline comment" });
      buffer.setReviewMetadata("Reviewed with partial failures.", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 21946,
        pullRequest: { head: { sha: "abc123" } },
      });

      const unresolvedError = new Error('Unprocessable Entity: "Line could not be resolved"');
      // @ts-ignore - Simulate Octokit error response payload with indexed comment field.
      unresolvedError.response = { data: { errors: [{ field: "comments[1].line", message: "Line could not be resolved" }] } };

      mockGithub.rest.pulls.createReview
        .mockRejectedValueOnce(unresolvedError)
        .mockRejectedValueOnce(new Error("Partial retry also failed"))
        .mockResolvedValueOnce({
          data: {
            id: 805,
            html_url: "https://github.com/owner/repo/pull/21946#pullrequestreview-805",
          },
        });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.review_id).toBe(805);
      expect(result.comment_count).toBe(0);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(3);
      // Third call (body-only fallback) must have no comments
      const bodyOnlyArgs = mockGithub.rest.pulls.createReview.mock.calls[2][0];
      expect(bodyOnlyArgs.comments).toBeUndefined();
      // All three original comments must appear in the fallback body
      expect(bodyOnlyArgs.body).toContain("### Comments that could not be inline-anchored");
      expect(bodyOnlyArgs.body).toContain("src/valid-one.js");
      expect(bodyOnlyArgs.body).toContain("First resolvable inline comment");
      expect(bodyOnlyArgs.body).toContain("src/unresolved.js");
      expect(bodyOnlyArgs.body).toContain("This one cannot be anchored");
      expect(bodyOnlyArgs.body).toContain("src/valid-two.js");
      expect(bodyOnlyArgs.body).toContain("Second resolvable inline comment");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Failed to submit partially anchored PR review"));
    });

    it("should retry as body-only review when Path could not be resolved error occurs", async () => {
      buffer.addComment({ path: ".changeset/some-file.md", line: 1, body: "Review comment on line 1" });
      buffer.addComment({ path: "src/new_file.js", line: 42, body: "A second inline comment" });
      buffer.setReviewMetadata("Reviewed with comments.", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 21946,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error('Unprocessable Entity: "Path could not be resolved"')).mockResolvedValueOnce({
        data: {
          id: 801,
          html_url: "https://github.com/owner/repo/pull/21946#pullrequestreview-801",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.review_id).toBe(801);
      expect(result.comment_count).toBe(0);
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
      // Second call should have no comments array
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.comments).toBeUndefined();
      expect(retryArgs.body).toContain("### Comments that could not be inline-anchored");
      expect(retryArgs.body).toContain("<details>\n<summary>.changeset/some-file.md:1</summary>");
      expect(retryArgs.body).toContain("Review comment on line 1");
      expect(retryArgs.body).toContain("<details>\n<summary>src/new_file.js:42</summary>");
      expect(retryArgs.body).toContain("A second inline comment");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Path could not be resolved"));
    });

    it("should return failure when body-only retry also fails after Path could not be resolved", async () => {
      buffer.addComment({ path: "some-file.md", line: 1, body: "Review comment" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Path could not be resolved")).mockRejectedValueOnce(new Error("Some other error on retry"));

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(result.error).toContain("Some other error on retry");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
    });

    it("should return failure when body-only retry also fails after Line could not be resolved", async () => {
      buffer.addComment({ path: "some-file.md", line: 1, body: "Review comment" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Line could not be resolved")).mockRejectedValueOnce(new Error("Some other error on retry"));

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(result.error).toContain("Some other error on retry");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(2);
    });

    it("should retry body-only as COMMENT when body-only REQUEST_CHANGES is rejected on own PR after line-resolution failure", async () => {
      buffer.addComment({ path: "file.go", line: 5, body: "Nil dereference on this line" });
      buffer.setReviewMetadata("Fix the blocking issues.", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 47375,
        pullRequest: { head: { sha: "abc123" }, user: { login: "linter-miner[bot]" } },
      });

      mockGithub.rest.pulls.createReview
        // Initial attempt — line resolution fails (this triggers the body-only path)
        .mockRejectedValueOnce(new Error('Unprocessable Entity: "Line could not be resolved"'))
        // Body-only REQUEST_CHANGES — own-PR 422
        .mockRejectedValueOnce(new Error("Can not request changes on your own pull request"))
        // Body-only COMMENT retry — success
        .mockResolvedValueOnce({
          data: {
            id: 900,
            html_url: "https://github.com/owner/repo/pull/47375#pullrequestreview-900",
          },
        });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.event).toBe("COMMENT");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(3);
      const bodyOnlyCommentArgs = mockGithub.rest.pulls.createReview.mock.calls[2][0];
      expect(bodyOnlyCommentArgs.event).toBe("COMMENT");
      expect(bodyOnlyCommentArgs.comments).toBeUndefined();
      expect(bodyOnlyCommentArgs.body).toContain("Nil dereference on this line");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Body-only REQUEST_CHANGES review rejected on own PR"));
    });

    it("should return failure when body-only COMMENT retry also fails on own PR", async () => {
      buffer.addComment({ path: "file.go", line: 5, body: "Review comment" });
      buffer.setReviewMetadata("Feedback.", "REQUEST_CHANGES");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview
        .mockRejectedValueOnce(new Error("Line could not be resolved"))
        .mockRejectedValueOnce(new Error("Can not request changes on your own pull request"))
        .mockRejectedValueOnce(new Error("Unexpected server error"));

      const result = await buffer.submitReview();

      expect(result.success).toBe(false);
      expect(result.error).toContain("Unexpected server error");
      expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(3);
    });

    it("should escape HTML-sensitive characters in fallback summary and body", async () => {
      buffer.addComment({
        path: "src/<unsafe>&\"'.js",
        line: 9,
        body: "unsafe </summary><b>tag</b> & \"quote\" 'single'",
      });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Line could not be resolved")).mockResolvedValueOnce({
        data: {
          id: 801,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-801",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.body).toContain("src/&lt;unsafe&gt;&amp;\"'.js:9");
      expect(retryArgs.body).toContain("&lt;b&gt;tag&lt;/b&gt;");
      expect(retryArgs.body).toContain("&amp; \"quote\" 'single'");
      expect(retryArgs.body).not.toContain("</summary><b>tag</b>");
    });

    it("bounds inline excerpts and fits the complete fallback when the review consumes the budget", async () => {
      for (let i = 0; i < 8; i++) {
        buffer.addComment({ path: `src/file-${i}.js`, line: i + 1, body: `comment-${i}-` + "z".repeat(600) });
      }
      buffer.setReviewMetadata("x".repeat(64980), "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockRejectedValueOnce(new Error("Line could not be resolved")).mockResolvedValueOnce({
        data: {
          id: 802,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-802",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const retryArgs = mockGithub.rest.pulls.createReview.mock.calls[1][0];
      expect(retryArgs.body.length).toBeLessThanOrEqual(65000);
      expect(retryArgs.body).toContain("comment-0-");
      expect(retryArgs.body).not.toContain("z".repeat(501));
      expect(retryArgs.body).toContain("Content redacted to fit size limit.");
    });

    it("should submit multiple comments in a single review", async () => {
      buffer.addComment({ path: "file1.js", line: 5, body: "Comment 1" });
      buffer.addComment({ path: "file2.js", line: 10, body: "Comment 2" });
      buffer.addComment({ path: "file3.js", line: 15, body: "Comment 3" });
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 500,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-500",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      expect(result.comment_count).toBe(3);

      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      expect(callArgs.comments).toHaveLength(3);
    });

    describe("Sub-pattern A: empty review guard", () => {
      it("should return failure when review metadata has empty body and no comments", async () => {
        buffer.setReviewMetadata("", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toContain("Empty review");
        expect(result.error).toContain("Skipping POST to avoid 422");
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Empty review"));
      });

      it("should block review when body is whitespace-only", async () => {
        buffer.setReviewMetadata("   \n  ", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 999, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-999" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toContain("Empty review");
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
      });

      it("should return failure when metadata has no body and footerContext is null (body stays empty)", async () => {
        // Simulate Sub-pattern A from the issue: event=COMMENT, comments=0, bodyLength=0
        buffer.setReviewMetadata("", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });
        // footerContext is NOT set → no footer added → body remains ""

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toContain("Empty review");
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
      });

      it("should NOT guard when body is empty but comments are present", async () => {
        buffer.addComment({ path: "src/main.js", line: 5, body: "Missing null check" });
        buffer.setReviewMetadata("", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 701, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-701" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
      });

      it("should NOT guard when body is non-empty but no comments are present", async () => {
        buffer.setReviewMetadata("LGTM! Ship it.", "APPROVE");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 702, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-702" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(mockGithub.rest.pulls.createReview).toHaveBeenCalledTimes(1);
      });
    });

    describe("Sub-pattern B: path validation against PR diff", () => {
      it("should filter out comments at paths not in the PR diff", async () => {
        buffer.addComment({ path: "src/valid.js", line: 10, body: "Valid comment" });
        buffer.addComment({ path: "src/not-in-diff.js", line: 5, body: "Invalid path" });
        buffer.setReviewMetadata("Code review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.listFiles.mockResolvedValue({
          data: [{ filename: "src/valid.js" }, { filename: "README.md" }],
        });
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 800, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-800" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.comment_count).toBe(1);
        const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
        expect(callArgs.comments).toHaveLength(1);
        expect(callArgs.comments[0].path).toBe("src/valid.js");
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("src/not-in-diff.js"));
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("path not found in PR"));
      });

      it("should return failure when all comment paths are outside the PR diff and body is empty", async () => {
        buffer.addComment({ path: "unrelated/file.js", line: 1, body: "This won't post" });
        buffer.setReviewMetadata("", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.listFiles.mockResolvedValue({
          data: [{ filename: "src/main.js" }],
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(false);
        expect(result.error).toContain("Empty review");
        expect(result.error).toContain("all comment paths were outside the PR diff");
        expect(mockGithub.rest.pulls.createReview).not.toHaveBeenCalled();
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("unrelated/file.js"));
      });

      it("should proceed without filtering when listFiles returns an empty array", async () => {
        buffer.addComment({ path: "any/path.js", line: 1, body: "Comment" });
        buffer.setReviewMetadata("Review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        // Default mock: listFiles returns { data: [] } → changedPaths.size === 0 → no filtering
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 801, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-801" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.comment_count).toBe(1);
        // No warnings about path filtering
        expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("path not found in PR"));
      });

      it("should proceed without filtering when listFiles API call fails", async () => {
        buffer.addComment({ path: "any/path.js", line: 1, body: "Comment" });
        buffer.setReviewMetadata("Review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        mockGithub.rest.pulls.listFiles.mockRejectedValue(new Error("API rate limit exceeded"));
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 802, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-802" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.comment_count).toBe(1);
        expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Failed to validate comment paths against PR diff"));
      });

      it("should handle paginated listFiles correctly", async () => {
        buffer.addComment({ path: "page2/file.js", line: 1, body: "Comment on page 2 file" });
        buffer.setReviewMetadata("Review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        // First page returns 100 files (full page → trigger next page fetch)
        const page1Files = Array.from({ length: 100 }, (_, i) => ({ filename: `page1/file${i}.js` }));
        // Second page returns the file we want
        const page2Files = [{ filename: "page2/file.js" }];
        mockGithub.rest.pulls.listFiles.mockResolvedValueOnce({ data: page1Files }).mockResolvedValueOnce({ data: page2Files });
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 803, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-803" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.comment_count).toBe(1);
        expect(mockGithub.rest.pulls.listFiles).toHaveBeenCalledTimes(2);
        // No warning about invalid paths
        expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("path not found in PR"));
      });

      it("should accept comments targeting a renamed file's previous path", async () => {
        buffer.addComment({ path: "old/path.js", line: 1, body: "Comment on old path" });
        buffer.setReviewMetadata("Review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        // File was renamed; both filename and previous_filename appear in the API response
        mockGithub.rest.pulls.listFiles.mockResolvedValue({
          data: [{ filename: "new/path.js", previous_filename: "old/path.js" }],
        });
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 804, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-804" },
        });

        const result = await buffer.submitReview();

        expect(result.success).toBe(true);
        expect(result.comment_count).toBe(1);
        // The old path must NOT be flagged as invalid
        expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("path not found in PR"));
      });

      it("should skip path filtering and keep all comments when the pagination cap is reached with a full last page", async () => {
        buffer.addComment({ path: "file-beyond-cap.js", line: 1, body: "Comment on file past cap" });
        buffer.setReviewMetadata("Review", "COMMENT");
        buffer.setReviewContext({
          repo: "owner/repo",
          repoParts: { owner: "owner", repo: "repo" },
          pullRequestNumber: 42,
          pullRequest: { head: { sha: "abc123" } },
        });

        // Simulate 10 full pages of 100 files each — the loop exits because of the cap,
        // not because the last page was partial.
        const fullPage = Array.from({ length: 100 }, (_, i) => ({ filename: `page/file${i}.js` }));
        // All 10 pages return full results
        for (let i = 0; i < 10; i++) {
          mockGithub.rest.pulls.listFiles.mockResolvedValueOnce({ data: fullPage });
        }
        mockGithub.rest.pulls.createReview.mockResolvedValue({
          data: { id: 805, html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-805" },
        });

        const result = await buffer.submitReview();

        // Cap reached with full page → fail-open → no filtering → comment is kept
        expect(result.success).toBe(true);
        expect(result.comment_count).toBe(1);
        expect(mockGithub.rest.pulls.listFiles).toHaveBeenCalledTimes(10);
        // No "path not found" warning because filtering was skipped
        expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("path not found in PR"));
      });
    });
  }); // closes submitReview describe

  describe("reset", () => {
    it("should clear all state including footer mode", () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("body", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 1,
        pullRequest: { head: { sha: "abc" } },
      });
      buffer.setFooterMode("none");

      buffer.reset();

      expect(buffer.hasBufferedComments()).toBe(false);
      expect(buffer.getBufferedCount()).toBe(0);
      expect(buffer.hasReviewMetadata()).toBe(false);
      expect(buffer.getReviewContext()).toBeNull();

      // After reset, footer should be "always" (default)
      // Verify by submitting a review with footer context and checking body
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review after reset", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 1,
        pullRequest: { head: { sha: "abc" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: { id: 600, html_url: "https://github.com/test" },
      });

      return buffer.submitReview().then(result => {
        expect(result.success).toBe(true);
        const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
        // Footer should be included since footer mode was reset to "always"
        expect(callArgs.body).toContain("test-workflow");
      });
    });
  });

  describe("footer mode", () => {
    it("should support 'always' mode (default)", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("", "APPROVE"); // Empty body
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode("always");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 500,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-500",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should be included even with empty body
      expect(callArgs.body).toContain("test-workflow");
    });

    it("should support 'none' mode", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode("none");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 501,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-501",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should not be included
      expect(callArgs.body).toBe("Review body");
      expect(callArgs.body).not.toContain("test-workflow");
    });

    it("should support 'if-body' mode with non-empty body", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode("if-body");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 502,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-502",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should be included because body is non-empty
      expect(callArgs.body).toContain("Review body");
      expect(callArgs.body).toContain("test-workflow");
    });

    it("should support 'if-body' mode with empty body", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("", "APPROVE"); // Empty body
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode("if-body");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 503,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-503",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should NOT be included because body is empty
      // Body should be undefined (not included in API call) when empty
      expect(callArgs.body).toBeUndefined();
      expect(callArgs.body || "").not.toContain("test-workflow");
    });

    it("should support 'if-body' mode with whitespace-only body", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("   \n  ", "APPROVE"); // Whitespace-only body
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode("if-body");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 504,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-504",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should NOT be included because body is whitespace-only (trimmed length is 0)
      expect(callArgs.body).toBeUndefined();
    });

    it("should normalize boolean false to 'none' mode", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode(false);

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 505,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-505",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should NOT be included because false maps to "none"
      expect(callArgs.body).toBe("Review body");
      expect(callArgs.body).not.toContain("test-workflow");
      // Verify normalization was logged
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining('Normalized boolean footer config (false) to mode: "none"'));
    });

    it("should normalize boolean true to 'always' mode", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("", "APPROVE"); // Empty body
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode(true);

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 506,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-506",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should be included because true maps to "always"
      expect(callArgs.body).toContain("test-workflow");
      // Verify normalization was logged
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining('Normalized boolean footer config (true) to mode: "always"'));
    });

    it("should handle setIncludeFooter(false) backward compatibility", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("Review body", "COMMENT");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      // Use the backward-compatible alias with boolean (the original API contract)
      buffer.setIncludeFooter(false);

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 508,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-508",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Footer should NOT be included because false maps to "none"
      expect(callArgs.body).toBe("Review body");
      expect(callArgs.body).not.toContain("test-workflow");
    });

    it("should default to 'always' for invalid string mode", async () => {
      buffer.addComment({ path: "test.js", line: 1, body: "comment" });
      buffer.setReviewMetadata("", "APPROVE");
      buffer.setReviewContext({
        repo: "owner/repo",
        repoParts: { owner: "owner", repo: "repo" },
        pullRequestNumber: 42,
        pullRequest: { head: { sha: "abc123" } },
      });
      buffer.setFooterContext({
        workflowName: "test-workflow",
        runUrl: "https://github.com/owner/repo/actions/runs/123",
        workflowSource: "owner/repo/workflows/test.md@v1",
        workflowSourceURL: "https://github.com/owner/repo/blob/main/test.md",
      });
      buffer.setFooterMode("invalid-mode");

      mockGithub.rest.pulls.createReview.mockResolvedValue({
        data: {
          id: 507,
          html_url: "https://github.com/owner/repo/pull/42#pullrequestreview-507",
        },
      });

      const result = await buffer.submitReview();

      expect(result.success).toBe(true);
      const callArgs = mockGithub.rest.pulls.createReview.mock.calls[0][0];
      // Should default to "always" and include footer
      expect(callArgs.body).toContain("test-workflow");
    });
  });
});
