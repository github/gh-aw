// @ts-check
import { beforeEach, describe, expect, it, vi } from "vitest";

const mockGetWorkflowRun = vi.fn();
const mockGetWorkflow = vi.fn();
const mockApproveWorkflowRun = vi.fn();
const mockListFiles = vi.fn();
const mockGetPullRequest = vi.fn();
const mockGetCommit = vi.fn();
const mockGetTree = vi.fn();
const mockCreateComment = vi.fn();

global.core = {
  info: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
};

global.context = {
  repo: { owner: "test-owner", repo: "test-repo" },
  payload: { pull_request: { number: 42 } },
};

global.github = {
  rest: {
    actions: {
      getWorkflowRun: mockGetWorkflowRun,
      getWorkflow: mockGetWorkflow,
      approveWorkflowRun: mockApproveWorkflowRun,
    },
    pulls: {
      get: mockGetPullRequest,
      listFiles: mockListFiles,
    },
    repos: {
      getCommit: mockGetCommit,
    },
    git: {
      getTree: mockGetTree,
    },
    issues: {
      createComment: mockCreateComment,
    },
  },
  paginate: vi.fn(async (method, params) => (await method(params)).data),
};
global.getOctokit = vi.fn(() => global.github);

const workflowRunPullRequest = (number, baseSha = "run-base-sha", headSha = "run-head-sha") => ({
  number,
  head: { sha: headSha },
  base: { sha: baseSha },
});
const pendingPullRequestRun = {
  event: "pull_request",
  status: "action_required",
  conclusion: null,
  html_url: "https://github.com/test-owner/test-repo/actions/runs/123",
  workflow_id: 456,
  head_sha: "run-head-sha",
  pull_requests: [workflowRunPullRequest(42)],
};
const pullRequestData = (head = {}, extra = {}) => ({ data: { head: { sha: "run-head-sha", repo: { full_name: "test-owner/test-repo" }, ...head }, changed_files: 0, ...extra } });
const externalTokenConfig = { "github-token": "external-token", allowed_workflows: ["test.yml"] };

describe("approve_workflow_run", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    global.context.eventName = undefined;
    global.context.payload = { pull_request: { number: 42 } };
    mockGetWorkflowRun.mockResolvedValue({ data: pendingPullRequestRun });
    mockGetWorkflow.mockResolvedValue({ data: { path: ".github/workflows/test.yaml" } });
    mockApproveWorkflowRun.mockResolvedValue({ status: 201 });
    mockGetPullRequest.mockResolvedValue(pullRequestData());
    mockGetCommit.mockImplementation(async ({ ref }) => ({ data: { sha: ref, commit: { tree: { sha: `tree-${ref}` } } } }));
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({ data: { sha: tree_sha, truncated: false, tree: [] } }));
    mockCreateComment.mockResolvedValue({ data: { id: 999, html_url: "https://github.com/test-owner/test-repo/issues/42#issuecomment-999" } });
  });

  it("approves an eligible pull request workflow run", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result).toEqual({
      success: true,
      run_id: 123,
      url: pendingPullRequestRun.html_url,
    });
    expect(mockApproveWorkflowRun).toHaveBeenCalledWith({
      owner: "test-owner",
      repo: "test-repo",
      run_id: 123,
    });
  });

  it("posts a comment on the pull request after approving by default", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    await handler({ run_id: 123 }, {});

    expect(mockCreateComment).toHaveBeenCalledTimes(1);
    const call = mockCreateComment.mock.calls[0][0];
    expect(call.owner).toBe("test-owner");
    expect(call.repo).toBe("test-repo");
    expect(call.issue_number).toBe(42);
    expect(call.body).toContain(pendingPullRequestRun.html_url);
    expect(call.body).toContain("gh-aw-agentic-workflow");
  });

  it("does not post a comment when comment is disabled", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, comment: false });

    await handler({ run_id: 123 }, {});

    expect(mockCreateComment).not.toHaveBeenCalled();
  });

  it("does not fail approval when posting the comment errors", async () => {
    mockCreateComment.mockRejectedValueOnce(new Error("comment failed"));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("Failed to post approval comment"));
  });

  it("accepts a decimal run ID string", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: "123" }, {});

    expect(result.success).toBe(true);
    expect(mockGetWorkflowRun).toHaveBeenCalledWith(expect.objectContaining({ run_id: 123 }));
  });

  it.each([undefined, "", 0, -1, 1.5, "abc", "12abc"])("rejects invalid run ID %j", async runId => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: runId }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("positive integer");
    expect(mockGetWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects runs that are not associated with a pull request", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, event: "push", pull_requests: [] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("not associated with a pull request");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("skips runs that are not awaiting approval instead of failing", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, status: "completed" },
    });

    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.reasonCode).toBe("NOT_AWAITING_APPROVAL");
    expect(result.reason).toContain("not awaiting approval");
    expect(result.error).toContain("not awaiting approval");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("approves runs held in the waiting state", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, status: "waiting" },
    });

    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("approves completed runs whose conclusion is action_required", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, status: "completed", conclusion: "action_required" },
    });

    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("classifies pending-approval states", () => {
    const { isAwaitingApproval } = require("./approve_workflow_run.cjs");

    expect(isAwaitingApproval({ status: "action_required", conclusion: null })).toBe(true);
    expect(isAwaitingApproval({ status: "waiting", conclusion: null })).toBe(true);
    expect(isAwaitingApproval({ status: "completed", conclusion: "action_required" })).toBe(true);
    expect(isAwaitingApproval({ status: "completed", conclusion: "success" })).toBe(false);
    expect(isAwaitingApproval({ status: "in_progress", conclusion: null })).toBe(false);
    expect(isAwaitingApproval({})).toBe(false);
  });

  it("matches allowed workflow filenames after normalizing the extension", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_workflows: ["test.yaml"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockGetWorkflow).toHaveBeenCalledWith({
      owner: "test-owner",
      repo: "test-repo",
      workflow_id: 456,
    });
  });

  it("matches allowed workflow filename wildcards", async () => {
    mockGetWorkflow.mockResolvedValue({ data: { path: ".github/workflows/pull-request-ci.yml" } });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_workflows: ["pull-request-*.yaml"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
  });

  it("rejects runs from workflows outside the allowed list", async () => {
    mockGetWorkflow.mockResolvedValue({ data: { path: ".github/workflows/release.yml" } });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("does not match an allowed workflow");
    expect(mockGetPullRequest).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("matches allowed workflow filenames case-insensitively", async () => {
    mockGetWorkflow.mockResolvedValue({ data: { path: ".github/workflows/Test.YML" } });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
  });

  it.each([undefined, "", "[]", []])("loads the handler when allowed_pull_requests is %j", async allowedPullRequests => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_pull_requests: allowedPullRequests });

    expect(typeof handler).toBe("function");

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
  });

  it("rejects path-containing allowed workflow patterns", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_workflows: [".github/workflows/test.yml"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("does not match an allowed workflow");
    expect(mockGetPullRequest).not.toHaveBeenCalled();
  });

  it("approves pull requests opened from a branch in the current repository", async () => {
    mockGetPullRequest.mockResolvedValue(pullRequestData({ ref: "copilot/fix-bug" }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("rejects fork pull requests by default", async () => {
    mockGetPullRequest.mockResolvedValue(pullRequestData({ repo: { full_name: "contributor/test-repo" } }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("contributor/test-repo");
    expect(result.error).toContain("configure allowed-repos");
    expect(mockListFiles).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("allows fork pull requests listed in allowed-repos", async () => {
    mockGetPullRequest.mockResolvedValue(pullRequestData({ repo: { full_name: "contributor/test-repo" } }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_repos: ["contributor/test-repo"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("allows fork pull requests matching an allowed-repos wildcard pattern", async () => {
    mockGetPullRequest.mockResolvedValue(pullRequestData({ repo: { full_name: "contributor/test-repo" } }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_repos: ["contributor/*"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("rejects a run when any associated pull request comes from a disallowed repository", async () => {
    mockGetPullRequest.mockImplementation(async ({ pull_number: pullRequestNumber }) => ({
      data: { head: { sha: "run-head-sha", repo: { full_name: pullRequestNumber === 43 ? "contributor/test-repo" : "test-owner/test-repo" } }, changed_files: 0 },
    }));
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [workflowRunPullRequest(42), workflowRunPullRequest(43)] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_pull_requests: ["43"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("not in the allowed-repos list");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects pull requests with an unavailable head repository", async () => {
    mockGetPullRequest.mockResolvedValue({ data: { head: { repo: null } } });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("E007: Cannot approve pull request");
    expect(result.error).toContain("head repository is unavailable");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects pull requests with an unverifiable head repository", async () => {
    mockGetPullRequest.mockResolvedValue({ data: { head: { repo: {} } } });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("E007: Unable to verify the head repository");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects pull_request_target events before accessing GitHub", async () => {
    global.context.eventName = "pull_request_target";
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("pull_request_target");
    expect(mockGetWorkflowRun).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects a run for a pull request other than the current pull request", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [workflowRunPullRequest(43)] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("not associated");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects a run when its pull request modifies protected files", async () => {
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({
      data: {
        sha: tree_sha,
        truncated: false,
        tree: tree_sha === "tree-run-head-sha" ? [{ path: ".github/workflows/ci.yml", sha: "protected-blob", type: "blob", mode: "100644" }] : [],
      },
    }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, protected_path_prefixes: [".github/"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
    expect(result.error).toContain("modifies protected files");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("detects protected paths from the run-pinned head tree despite a clean mutable file listing", async () => {
    mockGetPullRequest.mockResolvedValueOnce(pullRequestData({}, { changed_files: 0 })).mockResolvedValueOnce(pullRequestData({}, { changed_files: 0 }));
    mockListFiles.mockResolvedValue({ data: [] });
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({
      data: {
        sha: tree_sha,
        truncated: false,
        tree: tree_sha === "tree-run-head-sha" ? [{ path: ".github/workflows/ci.yml", sha: "protected-blob", type: "blob", mode: "100644" }] : [],
      },
    }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, protected_path_prefixes: [".github/"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
    expect(mockListFiles).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("uses the base commit captured by the pending run after the pull request base changes", async () => {
    mockGetPullRequest.mockResolvedValue(pullRequestData({}, { changed_files: 0, base: { sha: "new-live-base-sha" } }));
    mockListFiles.mockResolvedValue({ data: [] });
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({
      data: {
        sha: tree_sha,
        truncated: false,
        tree: tree_sha === "tree-run-head-sha" ? [{ path: ".github/workflows/ci.yml", sha: "protected-blob", type: "blob", mode: "100644" }] : [],
      },
    }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, protected_path_prefixes: [".github/"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
    expect(mockGetCommit).toHaveBeenCalledWith(expect.objectContaining({ ref: "run-base-sha" }));
    expect(mockGetCommit).not.toHaveBeenCalledWith(expect.objectContaining({ ref: "new-live-base-sha" }));
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("fails closed when the pending run does not include its original base commit", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [{ number: 42, head: { sha: "run-head-sha" } }] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("Unable to verify the original base and head commits");
    expect(mockGetCommit).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("fails closed when the pinned commit tree is truncated", async () => {
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({
      data: { sha: tree_sha, truncated: tree_sha === "tree-run-head-sha", tree: [] },
    }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, protected_path_prefixes: [".github/"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("Unable to verify a complete commit tree");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it.each([
    [
      "missing",
      () => {
        const pullRequest = pullRequestData();
        delete pullRequest.data.head.sha;
        return pullRequest;
      },
    ],
    ["empty", () => pullRequestData({ sha: "" })],
  ])("fails closed when the pull request head SHA is %s", async (_description, makePullRequest) => {
    mockGetPullRequest.mockResolvedValue(makePullRequest());
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("E007: Unable to verify the head commit");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it.each([
    [
      "missing",
      () => {
        const pullRequest = pullRequestData();
        delete pullRequest.data.changed_files;
        return pullRequest;
      },
    ],
    ["negative", () => pullRequestData({}, { changed_files: -1 })],
    ["fractional", () => pullRequestData({}, { changed_files: 1.5 })],
  ])("fails closed when the pull request changed-file count is %s", async (_description, makePullRequest) => {
    mockGetPullRequest.mockResolvedValue(makePullRequest());
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("E007: Unable to verify the changed-file count");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects a run when a pull request renames a protected file to an unprotected path", async () => {
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({
      data: {
        sha: tree_sha,
        truncated: false,
        tree: tree_sha === "tree-run-base-sha" ? [{ path: ".github/workflows/ci.yml", sha: "old-protected-blob", type: "blob", mode: "100644" }] : [{ path: "docs/ci.yml", sha: "new-blob", type: "blob", mode: "100644" }],
      },
    }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, protected_path_prefixes: [".github/"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
    expect(result.error).toContain(".github/workflows/ci.yml");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("skips a stale run whose head commit differs from the pull request head", async () => {
    mockGetPullRequest.mockResolvedValue(pullRequestData({ sha: "newer-clean-sha" }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.reasonCode).toBe("STALE_WORKFLOW_RUN_HEAD");
    expect(result.reason).toContain("targets commit run-head-sha");
    expect(result.error).toContain("targets commit run-head-sha");
    expect(mockGetCommit).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("skips a stale run when the pull request head changes while files are verified", async () => {
    mockGetPullRequest.mockResolvedValueOnce(pullRequestData()).mockResolvedValueOnce(pullRequestData({ sha: "newer-sha" }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.reasonCode).toBe("STALE_WORKFLOW_RUN_HEAD");
    expect(result.reason).toContain("changed while its files were being verified");
    expect(result.error).toContain("changed while its files were being verified");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects a run without head commit data", async () => {
    mockGetWorkflowRun.mockResolvedValue({ data: { ...pendingPullRequestRun, head_sha: undefined } });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("invalid head commit data");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("allows files absent from the handler's protected-file configuration", async () => {
    mockGetTree.mockImplementation(async ({ tree_sha }) => ({
      data: {
        sha: tree_sha,
        truncated: false,
        tree: tree_sha === "tree-run-head-sha" ? [{ path: "package.json", sha: "package-blob", type: "blob", mode: "100644" }] : [],
      },
    }));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, protected_files: [] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("rejects malformed workflow run pull request data without a triggering pull request", async () => {
    global.context.payload = {};
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [{}] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("not associated");
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("approves a run for an explicitly allowed pull request", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [workflowRunPullRequest(43)] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_pull_requests: ["43"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("approves a run for a pull request allowed by a JSON-string list", async () => {
    global.context.payload = {};
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [workflowRunPullRequest(43)] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_pull_requests: '["43"]' });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("approves a run when every associated pull request is triggering or explicitly allowed", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [workflowRunPullRequest(42), workflowRunPullRequest(43)] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, allowed_pull_requests: ["43"] });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("rejects a run when any associated pull request is not authorized", async () => {
    mockGetWorkflowRun.mockResolvedValue({
      data: { ...pendingPullRequestRun, pull_requests: [{ number: 42 }, { number: 43 }] },
    });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("not associated exclusively");
    expect(mockGetPullRequest).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("previews without approving in staged mode", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ staged: true });

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(true);
    expect(result.staged).toBe(true);
    expect(mockGetWorkflowRun).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("does not apply the maximum to staged previews", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ staged: true, max: 1 });

    expect((await handler({ run_id: 123 }, {})).success).toBe(true);
    expect((await handler({ run_id: 124 }, {})).success).toBe(true);
    expect(mockGetWorkflowRun).not.toHaveBeenCalled();
  });

  it("rejects live approvals without an external token", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main();

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("external github-token or GitHub App token");
    expect(mockGetWorkflowRun).not.toHaveBeenCalled();
    expect(mockApproveWorkflowRun).not.toHaveBeenCalled();
  });

  it("enforces the configured maximum", async () => {
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, max: 1 });

    expect((await handler({ run_id: 123 }, {})).success).toBe(true);
    const result = await handler({ run_id: 124 }, {});

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.reasonCode).toBe("MAX_COUNT_REACHED");
    expect(result.error).toContain("Max count of 1 reached");
  });

  it("does not consume the maximum for an ineligible run", async () => {
    mockGetWorkflowRun
      .mockResolvedValueOnce({
        data: { ...pendingPullRequestRun, status: "completed" },
      })
      .mockResolvedValueOnce({ data: pendingPullRequestRun });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, max: 1 });

    expect((await handler({ run_id: 122 }, {})).success).toBe(false);
    expect((await handler({ run_id: 123 }, {})).success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });

  it("does not consume the maximum when approval fails", async () => {
    mockApproveWorkflowRun.mockRejectedValueOnce(new Error("temporary API failure")).mockResolvedValueOnce({ status: 201 });
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main({ ...externalTokenConfig, max: 1 });

    expect((await handler({ run_id: 122 }, {})).success).toBe(false);
    expect((await handler({ run_id: 123 }, {})).success).toBe(true);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(2);
  });

  it.each([
    new Error("Resource not accessible by personal access token"),
    new Error("Resource Not Accessible by Personal Access Token"),
    new Error("Resource not accessible by integration"),
    { status: 403, message: "Resource not accessible" },
    { status: 403, message: "Resource Not Accessible" },
  ])("detects permission-denied approval error %#", error => {
    const { isPermissionDeniedError } = require("./approve_workflow_run.cjs");

    expect(isPermissionDeniedError(error)).toBe(true);
  });

  const nonPermissionDeniedErrors = [
    new Error("Resource not accessible to this webhook"),
    { status: 404, message: "Resource not accessible" },
    { status: 401, message: "Resource not accessible with unauthorized status" },
    new Error("temporary API failure"),
  ];

  it.each(nonPermissionDeniedErrors)("does not over-match unrelated approval error %#", error => {
    const { isPermissionDeniedError } = require("./approve_workflow_run.cjs");

    expect(isPermissionDeniedError(error)).toBe(false);
  });

  it("skips permission-denied approval failures instead of failing", async () => {
    mockApproveWorkflowRun.mockRejectedValueOnce(new Error("Resource not accessible by personal access token"));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const result = await handler({ run_id: 123 }, {});

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.reasonCode).toBe("APPROVE_WORKFLOW_RUN_PERMISSION_DENIED");
    expect(result.reason).toContain("cannot approve workflow runs");
  });

  it("fails fast after a permission-denied approval error", async () => {
    mockApproveWorkflowRun.mockRejectedValueOnce(new Error("Resource not accessible by personal access token"));
    const { main } = require("./approve_workflow_run.cjs");
    const handler = await main(externalTokenConfig);

    const first = await handler({ run_id: 123 }, {});
    const second = await handler({ run_id: 124 }, {});

    expect(first.success).toBe(false);
    expect(first.skipped).toBe(true);
    expect(second.success).toBe(false);
    expect(second.skipped).toBe(true);
    expect(second.reasonCode).toBe("APPROVE_WORKFLOW_RUN_PERMISSION_DENIED");
    expect(mockGetWorkflowRun).toHaveBeenCalledTimes(1);
    expect(mockApproveWorkflowRun).toHaveBeenCalledTimes(1);
  });
});
