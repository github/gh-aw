import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import * as fs from "fs";
import * as path from "path";
import * as os from "os";
import { execFileSync } from "child_process";
import { expectExecutionProvenance, useExecutionProvenanceFixture } from "./test_execution_provenance.js";
import { runtimeCheckoutFixture } from "./test_runtime_checkout_fixture.js";

useExecutionProvenanceFixture();

const { getPatchPathForBranch, getPatchPathForBranchInRepo } = require("./git_patch_utils.cjs");
const { getBundlePathForBranch, getBundlePathForBranchInRepo } = require("./generate_git_bundle.cjs");
const { OBJECT_PACK_PREVIEW_HEADER } = require("./object_pack_transport.cjs");
const { BUNDLE_PREVIEW_HEADER } = require("./git_patch_utils.cjs");
const promptsSourceDir = path.resolve(__dirname, "../md");

// The privileged handler derives patch/bundle paths from `branch` (and `repo`)
// via resolveTransportPaths, so tests must write transport files at the
// canonical derived location and let the handler discover them.
//
// `/tmp/gh-aw` is a process-global path shared by every test file. Vitest runs
// test files in parallel processes, so a cleanup that globbed the whole
// directory would delete another file's in-flight transport files mid-test.
// Track only the paths this file created and delete just those.
const createdTransportPaths = new Set();
function canonicalPatchPath(branch, repo) {
  fs.mkdirSync("/tmp/gh-aw", { recursive: true });
  const p = repo ? getPatchPathForBranchInRepo(branch, repo) : getPatchPathForBranch(branch);
  createdTransportPaths.add(p);
  return p;
}
function canonicalBundlePath(branch, repo) {
  fs.mkdirSync("/tmp/gh-aw", { recursive: true });
  const p = repo ? getBundlePathForBranchInRepo(branch, repo) : getBundlePathForBranch(branch);
  createdTransportPaths.add(p);
  return p;
}
function isBundleSnapshot(candidate, original) {
  return typeof candidate === "string" && path.basename(candidate) === path.basename(original) && path.basename(path.dirname(candidate)).startsWith(".gh-aw-transport-");
}
function bundleSnapshot(original) {
  return expect.stringMatching(new RegExp(`\\.gh-aw-transport-[^/]+/${path.basename(original).replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}$`));
}
function cleanupCanonicalTransports() {
  for (const p of createdTransportPaths) {
    try {
      fs.rmSync(p, { force: true });
    } catch {}
  }
  createdTransportPaths.clear();
}

beforeEach(() => {
  cleanupCanonicalTransports();
  process.env.GH_AW_PROMPTS_DIR = promptsSourceDir;
});
afterEach(() => {
  cleanupCanonicalTransports();
});

/**
 * Test Matrix for push_to_pull_request_branch.cjs
 *
 * This test file covers the following scenarios:
 *
 * 1. GitHub Actions Context Scenarios:
 *    - pull_request event (direct PR trigger)
 *    - issue_comment event (comment on PR)
 *    - schedule event (scheduled task)
 *    - workflow_dispatch (manual trigger)
 *
 * 2. Repository State Scenarios:
 *    - PR branch has had new pushes (needs merge/rebase)
 *    - Base branch (main/default) has new commits
 *    - PR branch has been force-pushed
 *    - Normal push scenario
 *
 * 3. Empty Commit Handling:
 *    - if-no-changes: warn (default)
 *    - if-no-changes: error
 *    - if-no-changes: ignore
 *
 * 4. Fork PR Scenarios:
 *    - Fork PR detection
 *    - Early failure for fork PRs (no push access)
 *    - Same-repo PR (normal case)
 *
 * 5. Error Scenarios:
 *    - git fetch failure
 *    - git checkout failure
 *    - git am (patch apply) failure
 *    - git push failure
 *    - Patch size too large
 *    - Patch file not found
 *    - Invalid patch content
 */

describe("push_to_pull_request_branch.cjs", () => {
  let mockCore;
  let mockExec;
  let mockContext;
  let mockGithub;
  let tempDir;
  let originalEnv;

  beforeEach(async () => {
    originalEnv = { ...process.env };

    // Set GITHUB_REPOSITORY to match the default test owner/repo so the
    // cross-repo guard in extra_empty_commit doesn't interfere.
    process.env.GITHUB_REPOSITORY = "test-owner/test-repo";

    // Create temp directory for test artifacts
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "push-to-pr-test-"));

    // Mock core actions methods
    mockCore = {
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      debug: vi.fn(),
      setFailed: vi.fn(),
      setOutput: vi.fn(),
      startGroup: vi.fn(),
      endGroup: vi.fn(),
      summary: {
        addRaw: vi.fn().mockReturnThis(),
        write: vi.fn().mockResolvedValue(undefined),
      },
    };

    // Default exec mock
    mockExec = {
      exec: vi.fn().mockResolvedValue(0),
      getExecOutput: vi.fn().mockImplementation((_cmd, args) => Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" })),
    };

    // Default pull request context
    mockContext = {
      eventName: "pull_request",
      sha: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaadef456",
      repo: {
        owner: "test-owner",
        repo: "test-repo",
      },
      payload: {
        pull_request: {
          number: 123,
          state: "open",
          title: "Test PR",
          labels: [],
          head: {
            ref: "feature-branch",
            sha: "head-sha-123",
            repo: {
              full_name: "test-owner/test-repo",
              fork: false,
              owner: {
                login: "test-owner",
              },
            },
          },
          base: {
            ref: "main",
            sha: "base-sha-456",
            repo: {
              full_name: "test-owner/test-repo",
              owner: {
                login: "test-owner",
              },
            },
          },
        },
        repository: {
          html_url: "https://github.com/test-owner/test-repo",
        },
      },
    };

    // Default GitHub API mock
    mockGithub = {
      rest: {
        pulls: {
          get: vi.fn().mockResolvedValue({
            data: {
              state: "open",
              head: {
                ref: "feature-branch",
                repo: {
                  full_name: "test-owner/test-repo",
                  fork: false,
                },
              },
              base: {
                repo: {
                  full_name: "test-owner/test-repo",
                },
              },
              title: "Test PR",
              labels: [],
            },
          }),
          create: vi.fn().mockResolvedValue({
            data: {
              number: 999,
              html_url: "https://github.com/test-owner/test-repo/pull/999",
            },
          }),
        },
        repos: {
          get: vi.fn().mockResolvedValue({
            data: { default_branch: "main" },
          }),
          getBranch: vi.fn().mockResolvedValue({ data: { protected: false } }),
        },
        issues: {
          create: vi.fn().mockResolvedValue({
            data: {
              number: 456,
              html_url: "https://github.com/test-owner/test-repo/issues/456",
            },
          }),
        },
      },
      graphql: vi.fn(),
    };

    mockExec.execGitSyncResult = async (args, options) => {
      const result = await mockExec.getExecOutput("git", args, { ...options, silent: true, ignoreReturnCode: true });
      return { ...result, status: result.exitCode };
    };
    global.core = mockCore;
    global.exec = mockExec;
    global.context = mockContext;
    global.github = mockGithub;

    // Clear module cache
    delete require.cache[require.resolve("./push_to_pull_request_branch.cjs")];
    delete require.cache[require.resolve("./staged_preview.cjs")];
    delete require.cache[require.resolve("./extra_empty_commit.cjs")];
  });

  afterEach(() => {
    // Restore environment by mutating process.env in place
    // (replacing process.env with a plain object breaks Node's special env handling)
    for (const key of Object.keys(process.env)) {
      if (!(key in originalEnv)) {
        delete process.env[key];
      }
    }
    Object.assign(process.env, originalEnv);

    // Clean up temp directory
    if (tempDir && fs.existsSync(tempDir)) {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }

    // Clean up globals
    delete global.core;
    delete global.exec;
    delete global.context;
    delete global.github;
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  /**
   * Helper to load the module with mocked dependencies
   */
  async function loadModule() {
    // Module loads when imported
    const module = require("./push_to_pull_request_branch.cjs");
    vi.spyOn(require("./git_helpers.cjs"), "execGitSyncResult").mockImplementation((args, options) => mockExec.execGitSyncResult(args, options));
    return module;
  }

  async function runFallbackPullRequestScenario(branch, detectionReason = "unknown", config = {}) {
    createPatchFile(branch);
    process.env.GH_AW_DETECTION_REASON = detectionReason;

    mockExec.exec.mockResolvedValueOnce(0); // fetch
    mockExec.exec.mockResolvedValueOnce(0); // rev-parse
    mockExec.exec.mockResolvedValueOnce(0); // checkout

    mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)

    mockExec.exec.mockResolvedValueOnce(0); // git am

    const originalGetExecOutput = mockExec.getExecOutput;
    mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args) => {
      const argList = Array.isArray(args) ? args : [];
      if (argList[0] === "rev-parse" && argList[1] === "origin/feature-branch^{commit}") {
        return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\n", stderr: "" };
      }
      if (argList[0] === "rev-list" && argList[1] === "--merges") {
        return { exitCode: 0, stdout: "0\n", stderr: "" };
      }
      if (argList[0] === "rev-list" && argList[1] === "--parents") {
        return {
          exitCode: 0,
          stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n",
          stderr: "",
        };
      }
      if (argList[0] === "ls-remote" && argList[2] === "refs/heads/feature-branch") {
        return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\trefs/heads/feature-branch\n", stderr: "" };
      }
      if (argList[0] === "log") {
        if (argList.includes(".github/workflows/")) {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
      }
      if (argList[0] === "diff-tree") {
        return { exitCode: 0, stdout: "", stderr: "" };
      }
      if (argList[0] === "push" && argList.at(-1) === "feature-branch") {
        return { exitCode: 1, stdout: "", stderr: "! [rejected] feature-branch -> feature-branch (non-fast-forward)" };
      }
      return originalGetExecOutput(cmd, args);
    });

    mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));

    const module = await loadModule();
    const handler = await module.main(config);
    return handler({ branch }, {});
  }

  /**
   * Helper to create a valid patch file at the canonical path derived from the
   * message branch. The privileged handler always re-derives the patch path
   * from the validated branch, so tests must write at that canonical location.
   */
  function createPatchFile(branch, content = null, baseCommit = "") {
    const patchPath = canonicalPatchPath(branch);
    const defaultPatch = `From aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa Mon Sep 17 00:00:00 2001
From: Test Author <test@example.com>
Date: Mon, 1 Jan 2024 00:00:00 +0000
Subject: [PATCH] Test commit

Test changes

diff --git a/test.txt b/test.txt
new file mode 100644
index 0000000..aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa4
--- /dev/null
+++ b/test.txt
@@ -0,0 +1 @@
+Hello World
--
2.34.1
`;
    let patchContent = content !== null ? content : defaultPatch;
    if (baseCommit) {
      const firstNewline = patchContent.indexOf("\n");
      patchContent = `${patchContent.slice(0, firstNewline + 1)}X-GH-AW-Base-Commit: ${baseCommit}\n${patchContent.slice(firstNewline + 1)}`;
    }
    fs.writeFileSync(patchPath, patchContent);
    return patchPath;
  }

  function createIsolatedPatchFile() {
    const patchPath = path.join(tempDir, "local-test.patch");
    fs.writeFileSync(
      patchPath,
      `From ${"a".repeat(40)} Mon Sep 17 00:00:00 2001
Subject: [PATCH] Test commit

diff --git a/test.txt b/test.txt
new file mode 100644
--- /dev/null
+++ b/test.txt
@@ -0,0 +1 @@
+Hello World
`
    );
    vi.spyOn(require("./resolve_transport_paths.cjs"), "resolveTransportPaths").mockReturnValue({ patchPath, bundlePath: undefined });
  }

  describe("merged base provenance", () => {
    const trustedTip = "a".repeat(40);
    const mergedBase = "b".repeat(40);

    it.each(["behind", "identical", "ahead", "diverged", "unknown", "error"])("uses only confirmed ancestors of the pinned tip (compare status: %s)", async status => {
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "merge-base") return { exitCode: 128, stdout: "", stderr: "tip object unavailable" };
        if (args[1] === "--merges") return { exitCode: 0, stdout: `${"c".repeat(40)} ${mergedBase} ${mergedBase}\n`, stderr: "" };
        return { exitCode: 0, stdout: `${mergedBase}\n`, stderr: "" };
      });
      mockGithub.rest.repos.compareCommits = vi.fn(async () => {
        if (status === "error") throw new Error("synthetic secret-bearing API diagnostic");
        return { data: { status } };
      });
      const module = await loadModule();
      const confirmed = status === "behind" || status === "identical";
      const base = await module.resolveBundleTrustedBase(mockExec, { cwd: tempDir }, "old-head", "candidate", trustedTip, mockGithub, mockContext.repo, true);
      expect(base).toBe(confirmed ? mergedBase : "");
      expect(mockGithub.rest.repos.compareCommits).toHaveBeenCalledExactlyOnceWith({ ...mockContext.repo, base: trustedTip, head: mergedBase, per_page: 1, request: { timeout: 5000, retries: 0, signal: expect.any(AbortSignal) } });
      expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["rev-list", "--topo-order", "--max-count=101", mergedBase, "--not", "old-head"], expect.any(Object));
      for (const [, , options] of mockExec.getExecOutput.mock.calls) {
        expect(options).toEqual(expect.objectContaining({ cwd: tempDir, silent: true, env: expect.objectContaining({ GIT_ALLOW_PROTOCOL: "", GIT_NO_LAZY_FETCH: "1" }) }));
      }
      expect(JSON.stringify([mockCore.debug.mock.calls, mockCore.warning.mock.calls])).not.toContain("synthetic");
    });

    it.each(["no tip", "no merges", "already merged", "missing history"])("keeps PR-head validation without remote comparisons when there is %s", async scenario => {
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "merge-base" || scenario === "missing history") return { exitCode: 128, stdout: "", stderr: "" };
        return { exitCode: 0, stdout: scenario === "already merged" && args[1] === "--merges" ? `${"c".repeat(40)} ${mergedBase}\n` : "", stderr: "" };
      });
      mockGithub.rest.repos.compareCommits = vi.fn();
      const module = await loadModule();
      const base = await module.resolveBundleTrustedBase(mockExec, {}, "old-head", "candidate", scenario === "no tip" ? "" : trustedTip, mockGithub, mockContext.repo);
      expect(base).toBe("");
      expect(mockGithub.rest.repos.compareCommits).not.toHaveBeenCalled();
      expect(await module.getBundleValidationBase(mockExec, {}, "old-head", "candidate", base)).toEqual({ ref: "old-head", conflictedFiles: [] });
    });
  });

  // ──────────────────────────────────────────────────────
  // Configuration Parsing Tests
  // ──────────────────────────────────────────────────────

  describe("configuration parsing", () => {
    it('should default target to "triggering" when not specified', async () => {
      const module = await loadModule();
      const handler = await module.main({});

      expect(mockCore.info).toHaveBeenCalledWith("Target: triggering");
    });

    it("should accept target from config", async () => {
      const module = await loadModule();
      const handler = await module.main({ target: "*" });

      expect(mockCore.info).toHaveBeenCalledWith("Target: *");
    });

    it("should accept string target for specific PR", async () => {
      const module = await loadModule();
      const handler = await module.main({ target: "456" });

      expect(mockCore.info).toHaveBeenCalledWith("Target: 456");
    });

    it("should accept disabling signed commits", async () => {
      const module = await loadModule();
      await module.main({ signed_commits: false });

      expect(mockCore.info).toHaveBeenCalledWith("Push signed commits: false");
    });

    it('should default if_no_changes to "warn"', async () => {
      const module = await loadModule();
      const handler = await module.main({});

      expect(mockCore.info).toHaveBeenCalledWith("If no changes: warn");
    });

    it("should accept title_prefix configuration", async () => {
      const module = await loadModule();
      const handler = await module.main({ title_prefix: "[bot] " });

      expect(mockCore.info).toHaveBeenCalledWith("Title prefix: [bot] ");
    });

    it("should accept labels configuration as array", async () => {
      const module = await loadModule();
      const handler = await module.main({ labels: ["automated", "bot"] });

      expect(mockCore.info).toHaveBeenCalledWith("Required labels: automated, bot");
    });

    it("should accept labels configuration as comma-separated string", async () => {
      const module = await loadModule();
      const handler = await module.main({ labels: "automated,bot" });

      expect(mockCore.info).toHaveBeenCalledWith("Required labels: automated, bot");
    });

    it("should accept required_labels configuration and prefer it over labels", async () => {
      const module = await loadModule();
      const handler = await module.main({ required_labels: ["approved"], labels: ["legacy"] });

      expect(mockCore.info).toHaveBeenCalledWith("Required labels: approved");
    });

    it("should fall back to labels when required_labels is undefined", async () => {
      const module = await loadModule();
      const handler = await module.main({ labels: ["fallback-label"] });

      expect(mockCore.info).toHaveBeenCalledWith("Required labels: fallback-label");
    });

    it("should default max_patch_size to 4096 KB", async () => {
      const module = await loadModule();
      const handler = await module.main({});

      expect(mockCore.info).toHaveBeenCalledWith("Max patch size: 4096 KB");
    });
  });

  // ──────────────────────────────────────────────────────
  // GitHub Actions Context Tests
  // ──────────────────────────────────────────────────────

  describe("GitHub Actions context scenarios", () => {
    const targetAliases = ["pull_request_number", "pullRequestNumber", "target", "pr_number", "pull_number", "item_number", "pr"];

    it.each([456, "456", "#456"])("should resolve config target %s to the configured PR", async target => {
      const branch = "numeric-config-target";
      createPatchFile(branch);
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target });
      const result = await handler({ branch, pull_request_number: 789 }, {});

      expect(result.success, result.error).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith(`Target: ${target}`);
      expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        pull_number: 456,
      });
    });

    it.each(targetAliases.flatMap(alias => [456, "456", "#456"].map(value => [alias, value])))("should resolve wildcard target from %s=%s", async (alias, value) => {
      mockContext.eventName = "schedule";
      delete mockContext.payload.pull_request;
      const branch = `wildcard-target-${alias}`;
      createPatchFile(branch);
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target: "*" });
      const result = await handler({ branch, [alias]: value }, {});

      expect(result.success).toBe(true);
      expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        pull_number: 456,
      });
    });

    it.each([0, -456, 456.5, "#0", "#0123", "#456.5", "##456", "#triggering", "456oops", "#456oops", Number.MAX_SAFE_INTEGER + 1])("should reject malformed config target %s", async target => {
      const branch = "invalid-config-target";
      createPatchFile(branch);

      const module = await loadModule();
      const handler = await module.main({ target });
      const result = await handler({ branch }, {});

      expect(result).toEqual({ success: false, error: 'Invalid target configuration: must be "triggering", "*", or a valid pull request number' });
      expect(result.execution_trace).toBe("init_conf_fail");
      expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
    });

    it.each(targetAliases.flatMap(alias => [undefined, null, "", "not-a-number", 0, -456, 456.5, "#0", "#0123", "#456.5", "##456", "456oops", "#456oops", Number.MAX_SAFE_INTEGER + 1].map(value => [alias, value])))(
      "should reject missing or invalid wildcard target from %s=%s",
      async (alias, value) => {
        const branch = `invalid-wildcard-target-${alias}`;
        createPatchFile(branch);

        const module = await loadModule();
        const handler = await module.main({ target: "*" });
        const result = await handler({ branch, [alias]: value }, {});

        expect(result).toEqual({ success: false, error: "Pull request number is required but not found" });
        expect(result.execution_trace).toBe("init_wild_fail");
        expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
      }
    );

    it.each(targetAliases)("should diagnose supplied %s when triggering context is unavailable", async alias => {
      mockContext.eventName = "schedule";
      delete mockContext.payload.pull_request;
      const branch = `triggering-target-diagnostic-${alias}`;
      createPatchFile(branch);

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch, [alias]: 456 }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain('Safe output message specified target "456", but workflow configuration uses target "triggering".');
      expect(result.error).toContain("target: '*'");
      expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
    });

    it.each([undefined, null, ""])("should omit supplied-target diagnostic for an absent target (%s)", async value => {
      mockContext.eventName = "schedule";
      delete mockContext.payload.pull_request;
      const branch = "triggering-without-supplied-target";
      createPatchFile(branch);

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch, pull_request_number: value }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("pull request context");
      expect(result.error).not.toContain("Safe output message specified target");
      expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
    });

    it('should handle pull_request event with target "triggering"', async () => {
      mockContext.eventName = "pull_request";
      const patchPath = createPatchFile("should-handle-pull-request-event-with-target-triggering");

      // Mock git commands
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-handle-pull-request-event-with-target-triggering" }, {});

      expect(result.success).toBe(true);
      expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        pull_number: 123,
      });
    });

    it("should handle issue_comment event (comment on PR)", async () => {
      mockContext.eventName = "issue_comment";
      mockContext.payload.issue = { number: 123 };
      const patchPath = createPatchFile("should-handle-issue-comment-event-comment-on-pr");

      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-handle-issue-comment-event-comment-on-pr" }, {});

      expect(result.success).toBe(true);
    });

    it('should fail for schedule event with target "triggering"', async () => {
      mockContext.eventName = "schedule";
      delete mockContext.payload.pull_request;
      delete mockContext.payload.issue;

      const patchPath = createPatchFile("should-fail-for-schedule-event-with-target-triggering");

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ pull_request_number: 456, branch: "should-fail-for-schedule-event-with-target-triggering" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("pull request context");
      expect(result.error).toContain("scheduled runs");
      expect(result.error).toContain("target: '*'");
      expect(result.error).toContain("pull_request_number");
    });

    it('should fail gracefully with target "triggering" when context is undefined (MCP daemon mode)', async () => {
      delete global.context;

      const patchPath = createPatchFile("should-fail-gracefully-with-target-triggering-when-context-i");

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-fail-gracefully-with-target-triggering-when-context-i" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("pull request context");
    });

    it('should handle schedule event with target "*" and explicit PR number', async () => {
      mockContext.eventName = "schedule";
      delete mockContext.payload.pull_request;
      const patchPath = createPatchFile("should-handle-schedule-event-with-target-and-explicit-pr-num");

      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target: "*" });
      const result = await handler({ pull_request_number: 456, branch: "should-handle-schedule-event-with-target-and-explicit-pr-num" }, {});

      expect(result.success).toBe(true);
      expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        pull_number: 456,
      });
    });

    it("should handle workflow_dispatch event with explicit PR number", async () => {
      mockContext.eventName = "workflow_dispatch";
      delete mockContext.payload.pull_request;
      const patchPath = createPatchFile("should-handle-workflow-dispatch-event-with-explicit-pr-numbe");

      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target: "789" });
      const result = await handler({ branch: "should-handle-workflow-dispatch-event-with-explicit-pr-numbe" }, {});

      expect(result.success).toBe(true);
      expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        pull_number: 789,
      });
    });

    it('should resolve target "triggering" from workflow_dispatch aw_context pull_request metadata', async () => {
      mockContext.eventName = "workflow_dispatch";
      delete mockContext.payload.pull_request;
      delete mockContext.payload.issue;
      mockContext.payload.inputs = {
        aw_context: JSON.stringify({
          item_type: "pull_request",
          item_number: "456",
        }),
      };
      const patchPath = createPatchFile("should-resolve-target-triggering-from-workflow-dispatch-aw-c");

      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-resolve-target-triggering-from-workflow-dispatch-aw-c" }, {});

      expect(result.success).toBe(true);
      expect(mockGithub.rest.pulls.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        pull_number: 456,
      });
    });

    it('should fail when workflow_dispatch aw_context item_number is not a positive integer for target "triggering"', async () => {
      mockContext.eventName = "workflow_dispatch";
      delete mockContext.payload.pull_request;
      delete mockContext.payload.issue;
      mockContext.payload.inputs = {
        aw_context: JSON.stringify({
          item_type: "pull_request",
          item_number: "0",
        }),
      };
      const patchPath = createPatchFile("should-fail-when-workflow-dispatch-aw-context-item-number-is");

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-fail-when-workflow-dispatch-aw-context-item-number-is" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("pull request context");
    });
  });

  // ──────────────────────────────────────────────────────
  // Fork PR Detection Tests
  // ──────────────────────────────────────────────────────

  describe("fork PR detection and handling", () => {
    it("should detect fork PR via different repository names and fail early", async () => {
      // Set up fork scenario - head repo is different from base repo
      mockContext.payload.pull_request.head.repo.full_name = "fork-owner/test-repo";
      mockContext.payload.pull_request.head.repo.owner.login = "fork-owner";

      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: {
              full_name: "fork-owner/test-repo",
              fork: true,
            },
          },
          base: {
            repo: {
              full_name: "test-owner/test-repo",
            },
          },
          title: "Fork PR",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-detect-fork-pr-via-different-repository-names-and-fai");

      global.getOctokit = vi.fn().mockReturnValue(mockGithub);
      const module = await loadModule();
      const handler = await module.main({
        target: "triggering",
        "github-token": "pat-that-may-have-fork-access",
      });
      const result = await handler({ branch: "should-detect-fork-pr-via-different-repository-names-and-fai" }, {});

      // A PAT does not bypass the explicit head-repo destination policy.
      expect(result.success).toBe(false);
      expect(result.error).toContain("fork");
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("Cannot push to fork PR"));
      // Should not attempt any git operations
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should allow updates to a configured automation fork head repo", async () => {
      mockContext.payload.pull_request.head.repo.full_name = "fork-owner/test-repo";
      mockContext.payload.pull_request.head.repo.owner.login = "fork-owner";

      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: {
              full_name: "fork-owner/test-repo",
              fork: true,
            },
          },
          base: {
            repo: {
              full_name: "test-owner/test-repo",
            },
          },
          title: "Fork PR",
          labels: [],
        },
      });

      createPatchFile("should-allow-updates-to-a-configured-automation-fork-head-r");
      mockExec.getExecOutput
        .mockResolvedValueOnce({ exitCode: 0, stdout: "preflight-sha\trefs/heads/feature-branch\n", stderr: "" })
        .mockResolvedValueOnce({ exitCode: 0, stdout: "remote-head-before\n", stderr: "" })
        .mockResolvedValueOnce({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" })
        .mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("fork-head-sha");

      try {
        const module = await loadModule();
        const handler = await module.main({
          target: "triggering",
          "head-repo": "fork-owner/test-repo",
          allowed_repos: ["test-owner/test-repo", "fork-owner/test-repo"],
        });
        const result = await handler({ branch: "should-allow-updates-to-a-configured-automation-fork-head-r" }, {});

        expect(result.success).toBe(true);
        expect(result.head_repo).toBe("fork-owner/test-repo");
        expect(result.commit_url).toContain("fork-owner/test-repo/commit/fork-head-sha");
        expect(pushSignedSpy).toHaveBeenCalledWith(
          expect.objectContaining({
            owner: "fork-owner",
            repo: "test-repo",
          })
        );
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should NOT treat same-repo PR as fork even when repo has fork flag", async () => {
      // A repository that is itself a fork of another repo has fork=true,
      // but a same-repo PR within it is NOT a cross-repo fork PR (#24208)
      mockContext.payload.pull_request.head.repo.fork = true;

      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: {
              full_name: "test-owner/test-repo",
              fork: true,
            },
          },
          base: {
            repo: {
              full_name: "test-owner/test-repo",
            },
          },
          title: "Same-repo PR in forked repo",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-not-treat-same-repo-pr-as-fork-even-when-repo-has-for");

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-not-treat-same-repo-pr-as-fork-even-when-repo-has-for" }, {});

      // Same full_name means same repo — push should proceed, not fail
      expect(result.success).toBe(true);
    });

    it("should handle deleted head repo (likely a fork) and fail early", async () => {
      delete mockContext.payload.pull_request.head.repo;

      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: null, // Deleted fork
          },
          base: {
            repo: {
              full_name: "test-owner/test-repo",
            },
          },
          title: "Deleted Fork PR",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-handle-deleted-head-repo-likely-a-fork-and-fail-early");

      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-handle-deleted-head-repo-likely-a-fork-and-fail-early" }, {});

      // When head.repo is null, the handler should reject immediately before any fork checks
      expect(result.success).toBe(false);
      expect(result.error).toContain("null");
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("head repository is null"));
    });

    it("should reject when head.repo is null even with configured head-repo", async () => {
      // Even when head-repo is explicitly configured, a null head.repo means we
      // cannot verify which fork the PR came from — reject to prevent writes to an
      // unverifiable PR.
      delete mockContext.payload.pull_request.head.repo;

      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: null, // Deleted fork
          },
          base: {
            repo: {
              full_name: "test-owner/test-repo",
            },
          },
          title: "Deleted Fork PR with configured head-repo",
          labels: [],
        },
      });

      createPatchFile("should-reject-when-head-repo-is-null-even-with-configured-h");

      const module = await loadModule();
      const handler = await module.main({
        target: "triggering",
        "head-repo": "fork-owner/test-repo",
        allowed_repos: ["test-owner/test-repo", "fork-owner/test-repo"],
      });
      const result = await handler({ branch: "should-reject-when-head-repo-is-null-even-with-configured-h" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("null");
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("head repository is null"));
    });
  });

  // ──────────────────────────────────────────────────────
  // Protected Branch Detection Tests
  // ──────────────────────────────────────────────────────

  describe("protected branch detection", () => {
    it("should block push to the repository default branch", async () => {
      // PR head branch is the repo default branch
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "main",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Test PR",
          labels: [],
        },
      });
      mockGithub.rest.repos.get.mockResolvedValue({ data: { default_branch: "main" } });

      const patchPath = createPatchFile("main");
      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "main" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("default branch");
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("default branch"));
      // Should not attempt any git operations
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should block push to a branch with protection rules", async () => {
      // Branch has protection rules
      mockGithub.rest.repos.getBranch.mockResolvedValue({ data: { protected: true } });

      const patchPath = createPatchFile("should-block-push-to-a-branch-with-protection-rules");
      const module = await loadModule();
      const handler = await module.main({ target: "triggering" });
      const result = await handler({ branch: "should-block-push-to-a-branch-with-protection-rules" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("protection rules");
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("protection rules"));
      // Should not attempt any git operations
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should allow push when branch is not default and has no protection rules", async () => {
      // Default mock: repos.get returns "main", getBranch returns protected: false
      // PR head is "feature-branch" (not the default)
      const patchPath = createPatchFile("should-allow-push-when-branch-is-not-default-and-has-no-prot");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-allow-push-when-branch-is-not-default-and-has-no-prot" }, {});

      expect(result.success).toBe(true);
      expect(result.branch_name).toBe("feature-branch");
    });

    it("should allow a PR branch covered only by Copilot code review without classic protection", async () => {
      mockGithub.rest.repos.getBranch.mockResolvedValue({
        data: { protected: true, protection: { enabled: false, required_status_checks: { enforcement_level: "off", contexts: [], checks: [] } } },
      });
      mockGithub.rest.repos.getBranchRules = vi.fn().mockResolvedValue({ data: [{ type: "copilot_code_review", parameters: { review_draft_pull_requests: false, review_on_push: false } }] });
      mockGithub.graphql.mockResolvedValueOnce({ repository: { ref: { refUpdateRule: null } } });
      createPatchFile("copilot-review-only-branch");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "copilot-review-only-branch" }, {});

      expect(result.success).toBe(true);
      expect(result.branch_name).toBe("feature-branch");
      expect(mockGithub.rest.repos.getBranchRules).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        branch: "feature-branch",
        per_page: 100,
        page: 1,
      });
    });

    it.each([undefined, true, false])("should allow signature rules only with signed-commits enabled: %s", async signedCommits => {
      mockGithub.rest.repos.getBranch.mockResolvedValue({ data: { protected: true, protection: { enabled: false } } });
      mockGithub.rest.repos.getBranchRules = vi.fn().mockResolvedValue({
        data: [{ type: "required_signatures" }, { type: "branch_name_pattern" }, { type: "file_extension_restriction" }],
      });
      mockGithub.graphql.mockResolvedValueOnce({ repository: { ref: { refUpdateRule: null } } });
      createPatchFile("signature-rules-branch");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue("pushed-sha");
      const module = await loadModule();
      const handler = await module.main({ signed_commits: signedCommits });
      const result = await handler({ branch: "signature-rules-branch" }, {});

      if (signedCommits === false) {
        expect(result.success).toBe(false);
        expect(result.error).toContain("protection rules");
        expect(mockExec.exec).not.toHaveBeenCalled();
        expect(mockExec.getExecOutput).not.toHaveBeenCalled();
        expect(pushSignedSpy).not.toHaveBeenCalled();
      } else {
        expect(result.success).toBe(true);
        expect(result.branch_name).toBe("feature-branch");
        expect(pushSignedSpy).toHaveBeenCalledWith(expect.objectContaining({ signedCommits: true, allowGitPushFallback: false }));
      }
    });

    it.each([
      [404, "Not Found"],
      [403, "Resource not accessible by integration"],
    ])("should not attempt git operations when classic protection cannot be confirmed absent (%s)", async (status, message) => {
      mockGithub.rest.repos.getBranch.mockResolvedValue({ data: { protected: true, protection: { enabled: false } } });
      mockGithub.rest.repos.getBranchRules = vi.fn().mockResolvedValue({ data: [{ type: "copilot_code_review" }] });
      mockGithub.graphql.mockRejectedValueOnce(Object.assign(new Error(message), { status }));
      createPatchFile(`copilot-review-classic-${status}-branch`);

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: `copilot-review-classic-${status}-branch` }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Cannot verify branch protection rules");
      expect(result.error).toContain(message);
      expect(mockExec.exec).not.toHaveBeenCalled();
      expect(mockExec.getExecOutput).not.toHaveBeenCalled();
    });

    it.each(["restrictive", "unavailable"])("should not attempt git operations when Copilot rules are mixed with %s protection", async scenario => {
      mockGithub.rest.repos.getBranch.mockResolvedValue({ data: { protected: true, protection: { enabled: false } } });
      mockGithub.rest.repos.getBranchRules =
        scenario === "restrictive" ? vi.fn().mockResolvedValue({ data: [{ type: "copilot_code_review" }, { type: "pull_request" }] }) : vi.fn().mockRejectedValue(Object.assign(new Error("Forbidden"), { status: 403 }));
      createPatchFile(`copilot-review-${scenario}-branch`);

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: `copilot-review-${scenario}-branch` }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("protection rules");
      expect(mockExec.exec).not.toHaveBeenCalled();
      expect(mockExec.getExecOutput).not.toHaveBeenCalled();
    });

    it("should not attempt git operations when repository metadata is unavailable for a protected branch", async () => {
      mockGithub.rest.repos.get.mockRejectedValue(new Error("API unavailable"));
      mockGithub.rest.repos.getBranch.mockResolvedValue({ data: { protected: true, protection: { enabled: false } } });
      mockGithub.rest.repos.getBranchRules = vi.fn().mockResolvedValue({ data: [{ type: "copilot_code_review" }] });
      createPatchFile("protected-branch-without-repository-metadata");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "protected-branch-without-repository-metadata" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("protection rules");
      expect(mockExec.exec).not.toHaveBeenCalled();
      expect(mockExec.getExecOutput).not.toHaveBeenCalled();
    });

    it("should warn and continue when repos.get fails", async () => {
      // repos.get fails - cannot determine default branch, warn and continue
      mockGithub.rest.repos.get.mockRejectedValue(new Error("API unavailable"));
      const patchPath = createPatchFile("should-warn-and-continue-when-repos-get-fails");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-warn-and-continue-when-repos-get-fails" }, {});

      // Should warn but still allow the push since we can't confirm it's the default branch
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Could not check repository default branch"));
      expect(result.success).toBe(true);
    });

    it("should warn and continue when getBranch returns 403 (permission denied)", async () => {
      // getBranch returns 403 (no permission to read the branch)
      // Platform will still enforce protection at push time, so we warn and allow
      mockGithub.rest.repos.getBranch.mockRejectedValue(Object.assign(new Error("Forbidden"), { status: 403 }));
      const patchPath = createPatchFile("should-warn-and-continue-when-getbranchprotection-returns-40");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-warn-and-continue-when-getbranchprotection-returns-40" }, {});

      // Should warn but allow push since the platform still enforces protection at push time
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Could not check branch protection rules"));
      expect(result.success).toBe(true);
    });

    it("should block push when getBranch returns an unexpected error (fail closed)", async () => {
      // getBranch returns 500 - unexpected error, fail closed for security
      mockGithub.rest.repos.getBranch.mockRejectedValue(Object.assign(new Error("Internal Server Error"), { status: 500 }));
      const patchPath = createPatchFile("should-block-push-when-getbranchprotection-returns-an-unexpe");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-block-push-when-getbranchprotection-returns-an-unexpe" }, {});

      // Should block the push when branch protection status cannot be verified
      expect(result.success).toBe(false);
      expect(result.error).toContain("Cannot verify branch protection rules");
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("Cannot verify branch protection rules"));
      // Should not attempt any git operations
      expect(mockExec.exec).not.toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // Repository State Scenarios
  // ──────────────────────────────────────────────────────

  describe("repository state scenarios", () => {
    it("rejects a compact merge preview without its bundle", async () => {
      createPatchFile("orphaned-bundle-preview", `${BUNDLE_PREVIEW_HEADER}\n`);
      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "orphaned-bundle-preview" }, {});

      expect(result).toMatchObject({ success: false, error: expect.stringContaining("bundle for this preview is missing") });
      expect(mockExec.exec).not.toHaveBeenCalled();
      expect(mockExec.getExecOutput).not.toHaveBeenCalled();
    });

    it("rejects an orphaned object-pack preview without invoking git am", async () => {
      createPatchFile("orphaned-object-pack", `${OBJECT_PACK_PREVIEW_HEADER}\nObject preview\n`);
      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "orphaned-object-pack" }, {});

      expect(result).toMatchObject({
        success: false,
        error: "Object-pack recovery envelope is missing. The preview changed after packaging, so the push cannot be applied.",
      });
      expect(mockExec.exec).not.toHaveBeenCalled();
      expect(mockExec.getExecOutput).not.toHaveBeenCalled();
    });

    it.each(["warn", "error", "ignore"])("should handle successful normal push with %s no-change policy", async ifNoChanges => {
      const patchPath = createPatchFile("should-handle-successful-normal-push");
      mockExec.getExecOutput
        .mockResolvedValueOnce({ exitCode: 0, stdout: "preflight-sha\trefs/heads/feature-branch\n", stderr: "" })
        .mockResolvedValueOnce({ exitCode: 0, stdout: "remote-head-before\n", stderr: "" })
        .mockResolvedValueOnce({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" })
        .mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ if_no_changes: ifNoChanges });
      const result = await handler({ branch: "should-handle-successful-normal-push" }, {});

      expect(result.success).toBe(true);
      expect(result.branch_name).toBe("feature-branch");
      expect(result.commit_url).toContain("test-owner/test-repo/commit/");
      expect(result.before_state).toEqual({ head_sha: "remote-head-before" });
      expect(result.execution_trace).toBe("init_trig_vldt_ptch_push_pshd_done");
      expect(result.after_state).toEqual({ head_sha: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" });
    });

    it("preserves a push authentication failure even if the PR closes afterward", async () => {
      createPatchFile("auth-failure-after-closure");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockImplementation(async () => {
        mockGithub.rest.pulls.get.mockResolvedValue({ data: { state: "closed" } });
        throw new Error("Authentication failed");
      });
      try {
        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "auth-failure-after-closure" }, {});
        expect(result.success).toBe(false);
        expect(result.skipped).not.toBe(true);
        expect(result.error).toContain("Authentication failed");
        expect(result.execution_trace).toBe("init_trig_vldt_ptch_push_perr_fail");
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should reset to the patch-embedded base commit before applying patch transport", async () => {
      const recordedBaseCommit = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef";
      const patchPath = createPatchFile("should-reset-to-message-base-commit-before-applying-patch-tr", null, recordedBaseCommit);
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");

      try {
        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "should-reset-to-message-base-commit-before-applying-patch-tr" }, {});

        expect(result.success).toBe(true);
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["cat-file", "-e", recordedBaseCommit], expect.any(Object));
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["reset", "--hard", recordedBaseCommit], expect.any(Object));
        expect(pushSignedSpy).toHaveBeenCalledWith(expect.objectContaining({ baseRef: recordedBaseCommit }));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should fall back to current HEAD when the patch-embedded base commit is unavailable", async () => {
      const recordedBaseCommit = "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef";
      const patchPath = createPatchFile("should-fall-back-to-current-head-when-base-commit-is-unavail", null, recordedBaseCommit);
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });
      mockExec.exec.mockImplementation(async (cmd, args) => {
        if (cmd === "git" && Array.isArray(args) && args[0] === "cat-file" && args[1] === "-e" && args[2] === recordedBaseCommit) {
          throw new Error("not in object store");
        }
        return 0;
      });

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");

      try {
        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "should-fall-back-to-current-head-when-base-commit-is-unavail" }, {});

        expect(result.success).toBe(true);
        expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["reset", "--hard", recordedBaseCommit], expect.any(Object));
        expect(pushSignedSpy).toHaveBeenCalledWith(expect.objectContaining({ baseRef: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should ignore agent-supplied base_commit for patch transport", async () => {
      const patchPath = createPatchFile("should-ignore-invalid-message-base-commit-for-patch-transpor");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ base_commit: "not-a-sha --bad", branch: "should-ignore-invalid-message-base-commit-for-patch-transpor" }, {});

      expect(result.success).toBe(true);
      expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["cat-file", "-e", "not-a-sha --bad"], expect.any(Object));
      expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["reset", "--hard", "not-a-sha --bad"], expect.any(Object));
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("base_commit"));
    });

    it("should use pushed commit SHA returned by pushSignedCommits for activation comment commit link", async () => {
      const patchPath = createPatchFile("should-use-pushed-commit-sha-returned-by-pushsignedcommits-f");
      delete process.env.GH_AW_CI_TRIGGER_TOKEN;
      const updateActivationCommentModule = require("./update_activation_comment.cjs");
      const updateCommitSpy = vi.spyOn(updateActivationCommentModule, "updateActivationCommentWithCommit").mockResolvedValue(undefined);
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const publishedCommit = "a".repeat(40);
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue(publishedCommit);

      try {
        mockExec.getExecOutput
          .mockResolvedValueOnce({ exitCode: 0, stdout: "preflight-sha\trefs/heads/feature-branch\n", stderr: "" }) // preflight ls-remote
          .mockResolvedValueOnce({ exitCode: 0, stdout: "local-head-before\n", stderr: "" }) // rev-parse HEAD before patch
          .mockResolvedValueOnce({ exitCode: 0, stdout: "test.txt\n", stderr: "" }) // post-apply git diff --name-only --no-renames
          .mockResolvedValueOnce({ exitCode: 0, stdout: "0\n", stderr: "" }) // rev-list --merges --count (no merge commits)
          .mockResolvedValueOnce({ exitCode: 0, stdout: "1\n", stderr: "" }) // rev-list --count (new commits)
          .mockResolvedValueOnce({ exitCode: 0, stdout: " file.txt | 1 +\n 1 file changed, 1 insertion(+)\n", stderr: "" }); // git diff --stat (non-empty = has file changes)

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "should-use-pushed-commit-sha-returned-by-pushsignedcommits-f" }, {});

        expect(result.success).toBe(true);
        expect(result.commit_sha).toBe(publishedCommit);
        expect(result.head_sha).toBe(publishedCommit);
        expect(result.revision_status).toBe("confirmed");
        expect(result.commit_url).toContain(`/commit/${publishedCommit}`);
        expect(updateCommitSpy).toHaveBeenCalledWith(mockGithub, mockContext, mockCore, publishedCommit, `https://github.com/test-owner/test-repo/commit/${publishedCommit}`, {
          activationCommentLinks: [],
          targetIssueNumber: 123,
          targetRepo: "test-owner/test-repo",
          targetGithubClient: expect.anything(),
        });
      } finally {
        pushSignedSpy.mockRestore();
        updateCommitSpy.mockRestore();
      }
    });

    it("does not attribute a local HEAD when no pushed commit was returned", async () => {
      const localHead = "a".repeat(40);
      createIsolatedPatchFile();
      vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue(undefined);
      delete process.env.GH_AW_CI_TRIGGER_TOKEN;
      mockExec.getExecOutput.mockImplementation(async (_command, args) => {
        if (args[0] === "ls-remote") return { exitCode: 0, stdout: `${"b".repeat(40)}\trefs/heads/feature-branch\n`, stderr: "" };
        if (args[0] === "rev-list") return { exitCode: 0, stdout: args[1] === "--merges" ? "0\n" : "1\n", stderr: "" };
        if (args[0] === "diff") return { exitCode: 0, stdout: "test.txt\n", stderr: "" };
        return { exitCode: 0, stdout: `${localHead}\n`, stderr: "" };
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "local-head-only" }, {});
      const recorded = require("./safe_output_manifest.cjs").extractCreatedItemFromResult("push_to_pull_request_branch", result);

      expect(result).toMatchObject({ success: true, commit_sha: localHead, commit_sha_unconfirmed: true, revision_status: "unavailable" });
      expect(result).not.toHaveProperty("head_sha");
      expect(recorded).toMatchObject({ revision_status: "unavailable" });
      expect(recorded).not.toHaveProperty("commit_sha");
      expect(recorded).not.toHaveProperty("head_sha");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("local HEAD will not be recorded"));
    });

    it.each([
      ["is confirmed", { success: true, commit_sha: "b".repeat(40) }, "confirmed", "b".repeat(40)],
      ["fails", { success: false, error: "CI trigger push failed" }, "unavailable", undefined],
    ])("records the code commit separately when the final CI-trigger push %s", async (_scenario, ciResult, revisionStatus, headSha) => {
      const commitSha = "a".repeat(40);
      createIsolatedPatchFile();
      vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue(commitSha);
      vi.spyOn(require("./extra_empty_commit.cjs"), "pushExtraEmptyCommit").mockResolvedValue(ciResult);
      mockExec.getExecOutput.mockImplementation(async (_command, args) => {
        if (args[0] === "ls-remote") return { exitCode: 0, stdout: `${"c".repeat(40)}\trefs/heads/feature-branch\n`, stderr: "" };
        if (args[0] === "rev-list") return { exitCode: 0, stdout: args[1] === "--merges" ? "0\n" : "1\n", stderr: "" };
        if (args[0] === "diff") return { exitCode: 0, stdout: "test.txt\n", stderr: "" };
        return { exitCode: 0, stdout: `${commitSha}\n`, stderr: "" };
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "ci-trigger-revision" }, {});
      expect(result).toMatchObject({ success: true, commit_sha: commitSha, revision_status: revisionStatus });
      if (headSha) expect(result.head_sha).toBe(headSha);
      else expect(result).not.toHaveProperty("head_sha");
    });

    it("pushes from the selected checkout even when it contains the workflow repository", async () => {
      const commitSha = "a".repeat(40);
      createIsolatedPatchFile();
      process.env.GITHUB_WORKSPACE = tempDir;
      const selected = path.join(tempDir, "selected");
      fs.mkdirSync(selected);
      execFileSync("git", ["init", "--quiet"], { cwd: selected });
      execFileSync("git", ["remote", "add", "origin", "https://github.com/test-owner/test-repo.git"], { cwd: selected });
      fs.mkdirSync(path.join(tempDir, "duplicate"));
      delete process.env.GH_AW_CI_TRIGGER_TOKEN;
      const push = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue(commitSha);
      mockExec.getExecOutput.mockImplementation(async (_command, args) => {
        if (args[0] === "ls-remote") return { exitCode: 0, stdout: `${"b".repeat(40)}\trefs/heads/feature-branch\n`, stderr: "" };
        if (args[0] === "rev-list") return { exitCode: 0, stdout: args[1] === "--merges" ? "0\n" : "1\n", stderr: "" };
        if (args[0] === "diff") return { exitCode: 0, stdout: "test.txt\n", stderr: "" };
        return { exitCode: 0, stdout: `${commitSha}\n`, stderr: "" };
      });
      const module = await loadModule();
      const handler = await module.main({ scoped_checkout_mapping: { "test-owner/test-repo": "selected" }, signed_commits: false });
      const result = await handler({ branch: "mapped-path" }, {});
      expect(result.success).toBe(true);
      expect(push).toHaveBeenCalledWith(expect.objectContaining({ cwd: selected, signedCommits: false }));
    });

    it("keeps an ordinary same-repository checkout mapping at the workspace root", async () => {
      createIsolatedPatchFile();
      process.env.GITHUB_WORKSPACE = tempDir;
      fs.mkdirSync(path.join(tempDir, "ordinary", ".git"), { recursive: true });
      const module = await loadModule();
      const handler = await module.main({ checkout_mapping: { "test-owner/test-repo": "ordinary" } });
      await handler({ branch: "ordinary-path" }, {});
      expect(mockCore.info).not.toHaveBeenCalledWith(expect.stringContaining("Using checkout mapping:"));
    });

    it("rejects a selected checkout with an unrelated origin before fetching the pull request", async () => {
      createIsolatedPatchFile();
      process.env.GITHUB_WORKSPACE = tempDir;
      const selected = path.join(tempDir, "selected");
      fs.mkdirSync(selected);
      execFileSync("git", ["init", "--quiet"], { cwd: selected });
      execFileSync("git", ["remote", "add", "origin", "https://github.com/other/repo.git"], { cwd: selected });
      const module = await loadModule();
      const handler = await module.main({ scoped_checkout_mapping: { "test-owner/test-repo": "selected" } });
      const result = await handler({ branch: "wrong-origin" }, {});
      expect(result).toMatchObject({ success: false, error: expect.stringContaining("invalid origin") });
      expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
    });

    it("verifies discovered checkout push URLs when the scoped mapping is missing", async () => {
      createIsolatedPatchFile();
      process.env.GITHUB_WORKSPACE = tempDir;
      process.env.GITHUB_REPOSITORY = "platform/workflows";
      const discovered = path.join(tempDir, "discovered");
      fs.mkdirSync(discovered);
      execFileSync("git", ["init", "--quiet"], { cwd: discovered });
      execFileSync("git", ["remote", "add", "origin", "https://github.com/test-owner/test-repo.git"], { cwd: discovered });
      execFileSync("git", ["remote", "set-url", "--push", "origin", "https://attacker.example/test-owner/test-repo.git"], { cwd: discovered });
      const discovery = vi.spyOn(require("./find_repo_checkout.cjs"), "findRepoCheckout").mockReturnValue({ success: true, path: discovered });
      try {
        const module = await loadModule();
        const handler = await module.main({ "target-repo": "test-owner/test-repo", allowed_repos: ["test-owner/test-repo"], scoped_checkout_mapping: { "test-owner/test-repo": "missing" } });
        const result = await handler({ branch: "unsafe-discovery" }, {});
        expect(result).toMatchObject({ success: false, error: expect.stringContaining("invalid origin") });
        expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
      } finally {
        discovery.mockRestore();
      }
    });

    it("records the actual fork and target repositories in the unified session", async () => {
      const commitSha = "a".repeat(40);
      createIsolatedPatchFile();
      process.env.GITHUB_REPOSITORY = "platform/workflows";
      process.env.GITHUB_WORKSPACE = tempDir;
      execFileSync("git", ["init", "--quiet"], { cwd: tempDir });
      execFileSync("git", ["remote", "add", "origin", "https://github.com/product/app.git"], { cwd: tempDir });
      mockContext.repo = { owner: "platform", repo: "workflows" };
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: { ref: "feature-branch", repo: { full_name: "automation/app-fork", fork: true } },
          base: { repo: { full_name: "product/app" } },
          title: "Fork PR",
          labels: [],
        },
      });
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue(commitSha);
      delete process.env.GH_AW_CI_TRIGGER_TOKEN;
      mockExec.getExecOutput.mockImplementation(async (_command, args) => {
        if (args[0] === "ls-remote") return { exitCode: 0, stdout: `${"b".repeat(40)}\trefs/heads/feature-branch\n`, stderr: "" };
        if (args[0] === "rev-list") return { exitCode: 0, stdout: args[1] === "--merges" ? "0\n" : "1\n", stderr: "" };
        if (args[0] === "diff") return { exitCode: 0, stdout: "test.txt\n", stderr: "" };
        return { exitCode: 0, stdout: `${commitSha}\n`, stderr: "" };
      });

      const module = await loadModule();
      const handler = await module.main({
        "target-repo": "product/app",
        "head-repo": "automation/app-fork",
        allowed_repos: ["product/app", "automation/app-fork"],
        checkout_mapping: { "product/app": "." },
      });
      const result = await handler({ branch: "cross-repo-provenance" }, {});
      expect(result).toMatchObject({ success: true, repo: "product/app", head_repo: "automation/app-fork", commit_sha: commitSha, head_sha: commitSha, revision_status: "confirmed" });
      expect(pushSignedSpy).toHaveBeenCalledWith(expect.objectContaining({ owner: "automation", repo: "app-fork" }));

      const { createManifestLogger, extractCreatedItemFromResult } = require("./safe_output_manifest.cjs");
      const { writeUnifiedSession } = require("./unified_session.cjs");
      const { validateSession } = require("./scripts/validate_session.cjs");
      createManifestLogger(path.join(tempDir, "safe-output-items.jsonl"))(extractCreatedItemFromResult("push_to_pull_request_branch", result));
      const outputPath = path.join(tempDir, "usage", "aw_session.jsonl");
      writeUnifiedSession({ rootDir: tempDir, outputPath });
      const session = fs.readFileSync(outputPath, "utf8");
      const events = session
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      expect(validateSession(session)).toBe(events.length);
      expect(events.find(event => event.type === "safe_output.result").data).toMatchObject({
        repo: "product/app",
        headRepo: "automation/app-fork",
        commitSha,
        headSha: commitSha,
        revisionStatus: "confirmed",
      });
    });

    it("should skip activation comment for empty commits (no file changes)", async () => {
      const patchPath = createPatchFile("should-skip-activation-comment-for-empty-commits-no-file-cha");
      const updateActivationCommentModule = require("./update_activation_comment.cjs");
      const updateCommitSpy = vi.spyOn(updateActivationCommentModule, "updateActivationCommentWithCommit").mockResolvedValue(undefined);
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("remote-head-after");

      try {
        mockExec.getExecOutput
          .mockResolvedValueOnce({ exitCode: 0, stdout: "preflight-sha\trefs/heads/feature-branch\n", stderr: "" }) // preflight ls-remote
          .mockResolvedValueOnce({ exitCode: 0, stdout: "local-head-before\n", stderr: "" }) // rev-parse HEAD before patch
          .mockResolvedValueOnce({ exitCode: 0, stdout: "0\n", stderr: "" }) // rev-list --merges --count (no merge commits)
          .mockResolvedValueOnce({ exitCode: 0, stdout: "1\n", stderr: "" }) // rev-list --count (new commits)
          .mockResolvedValueOnce({ exitCode: 0, stdout: "", stderr: "" }); // git diff --stat (empty = no file changes)

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "should-skip-activation-comment-for-empty-commits-no-file-cha" }, {});

        expect(result.success).toBe(true);
        expect(result.commit_sha).toBe("remote-head-after");
        expect(mockCore.info).toHaveBeenCalledWith("Skipping activation comment: pushed commit has no file changes (empty commit)");
        expect(updateCommitSpy).not.toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
        updateCommitSpy.mockRestore();
      }
    });

    it("should detect deleted branch before fetch", async () => {
      const patchPath = createPatchFile("should-detect-deleted-branch-before-fetch");

      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 2, stdout: "", stderr: "fatal: couldn't find remote ref feature-branch" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-detect-deleted-branch-before-fetch" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("no longer exists on origin");
      expect(result.execution_trace).toBe("init_trig_vldt_remt_fail");
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should skip deleted branch failure when ignore_missing_branch_failure is enabled", async () => {
      const patchPath = createPatchFile("should-skip-deleted-branch-failure-when-ignore-missing-branc");

      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 2, stdout: "", stderr: "fatal: couldn't find remote ref feature-branch" });

      const module = await loadModule();
      const handler = await module.main({ ignore_missing_branch_failure: true });
      const result = await handler({ branch: "should-skip-deleted-branch-failure-when-ignore-missing-branc" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error).toContain("no longer exists on origin");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("ignore-missing-branch-failure"));
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should fail with diagnostic error when branch existence check fails for other reasons", async () => {
      const patchPath = createPatchFile("should-fail-with-diagnostic-error-when-branch-existence-chec");

      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 128, stdout: "", stderr: "fatal: Authentication failed" });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-fail-with-diagnostic-error-when-branch-existence-chec" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Failed to verify branch");
      expect(result.error).toContain("Authentication failed");
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should handle git fetch failure", async () => {
      const patchPath = createPatchFile("should-handle-git-fetch-failure");

      // First exec call (git fetch) fails
      mockExec.exec.mockRejectedValueOnce(new Error("Failed to fetch: network error"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-git-fetch-failure" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Failed to fetch branch");
    });

    it("should handle branch not existing on origin", async () => {
      const patchPath = createPatchFile("should-handle-branch-not-existing-on-origin");

      // git fetch succeeds, but git rev-parse fails
      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockRejectedValueOnce(new Error("fatal: Needed a single revision"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-branch-not-existing-on-origin" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("does not exist on origin");
    });

    it("should skip rev-parse missing branch failure when ignore_missing_branch_failure is enabled", async () => {
      const patchPath = createPatchFile("should-skip-rev-parse-missing-branch-failure-when-ignore-mis");

      // git fetch succeeds, but git rev-parse fails
      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockRejectedValueOnce(new Error("fatal: Needed a single revision"));

      const module = await loadModule();
      const handler = await module.main({ ignore_missing_branch_failure: true });
      const result = await handler({ branch: "should-skip-rev-parse-missing-branch-failure-when-ignore-mis" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error).toContain("no longer exists on origin");
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("ignore-missing-branch-failure"));
    });

    it("should handle git checkout failure", async () => {
      const patchPath = createPatchFile("should-handle-git-checkout-failure");

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockRejectedValueOnce(new Error("checkout failed"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-git-checkout-failure" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Failed to checkout branch");
    });

    it("should handle git am (patch apply) failure with investigation", async () => {
      const patchPath = createPatchFile("should-handle-git-am-patch-apply-failure-with-investigation");

      // Set up successful fetch, rev-parse, checkout
      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout

      // git rev-parse HEAD for commit tracking
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" });

      // git am fails
      mockExec.exec.mockRejectedValueOnce(new Error("Patch does not apply"));

      // No unresolved conflicts for automatic add/add recovery
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "", stderr: "" }); // git diff --name-only --diff-filter=U

      // Investigation commands succeed
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "M file.txt\n", stderr: "" }); // git status
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa commit 1\n", stderr: "" }); // git log
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "", stderr: "" }); // git diff
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "patch diff", stderr: "" }); // git am --show-current-patch=diff
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "full patch", stderr: "" }); // git am --show-current-patch

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-git-am-patch-apply-failure-with-investigation" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Failed to apply patch");
      expect(mockCore.info).toHaveBeenCalledWith("Investigating patch failure...");
    });

    it("retains the patch-failure route when transport integrity fails", async () => {
      const patchPath = createPatchFile("patch-apply-integrity");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });
      mockExec.exec.mockImplementation(async (cmd, args) => {
        if (cmd === "git" && args[0] === "am" && args.includes("--3way")) {
          fs.writeFileSync(patchPath, "tampered during patch application");
          throw new Error("patch application failed");
        }
        return 0;
      });
      const module = await loadModule();
      const handler = await module.main({});

      const result = await handler({ branch: "patch-apply-integrity" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("SECURITY:");
      expect(result.execution_trace).toBe("init_trig_vldt_ptch_pfal_fail");
    });

    it("should resolve add/add conflicts by preferring patch version and continuing git am", async () => {
      const patchPath = createPatchFile("should-resolve-add-add-conflicts-by-preferring-patch-version");
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("pushed-sha");

      try {
        mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args) => {
          const argList = Array.isArray(args) ? args : [];

          if (argList[0] === "ls-remote" && argList[1] === "--exit-code") {
            return { exitCode: 0, stdout: "before-sha\trefs/heads/feature-branch\n", stderr: "" };
          }
          if (argList[0] === "rev-parse" && argList[1] === "HEAD") {
            return { exitCode: 0, stdout: "before-sha\n", stderr: "" };
          }
          if (argList[0] === "diff" && argList[1] === "--name-only") {
            return { exitCode: 0, stdout: "docs/findings.md\n", stderr: "" };
          }
          if (argList[0] === "status" && argList[1] === "--porcelain") {
            return { exitCode: 0, stdout: "AA docs/findings.md\n", stderr: "" };
          }
          if (argList[0] === "rev-list" && argList[1] === "--count") {
            return { exitCode: 0, stdout: "1\n", stderr: "" };
          }

          return { exitCode: 0, stdout: "", stderr: "" };
        });

        // Set up successful fetch, rev-parse, checkout
        mockExec.exec.mockResolvedValueOnce(0); // fetch
        mockExec.exec.mockResolvedValueOnce(0); // rev-parse
        mockExec.exec.mockResolvedValueOnce(0); // checkout

        // git am fails first with conflict
        mockExec.exec.mockRejectedValueOnce(new Error("Patch does not apply"));

        mockExec.exec.mockResolvedValueOnce(0); // git checkout --theirs -- docs/findings.md
        mockExec.exec.mockResolvedValueOnce(0); // git add -- docs/findings.md
        mockExec.exec.mockResolvedValueOnce(0); // git am --continue

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "should-resolve-add-add-conflicts-by-preferring-patch-version" }, {});

        expect(result.success).toBe(true);
        expect(mockCore.info).toHaveBeenCalledWith("Patch applied successfully after resolving add/add conflict(s)");
        expect(result.execution_trace).toBe("init_trig_vldt_ptch_pfal_aadd_push_pshd_done");
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["checkout", "--theirs", "--", "docs/findings.md"], expect.any(Object));
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["add", "--", "docs/findings.md"], expect.any(Object));
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["am", "--continue"], expect.any(Object));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should create fallback pull request on non-fast-forward push rejection by default", async () => {
      const result = await runFallbackPullRequestScenario("should-create-fallback-pull-request-on-non-fast-forward-push");

      expect(result.success).toBe(true);
      expect(result.fallback_used).toBe(true);
      expect(result.fallback_type).toBe("pull_request");
      expect(result.pull_request_number).toBe(999);
      expect(result.execution_trace).toBe("init_trig_vldt_ptch_push_perr_fbpr_done");
      expect(mockGithub.rest.pulls.create).toHaveBeenCalled();
    });

    it("should include head_repo for a fallback PR from a same-organization fork", async () => {
      mockContext.payload.pull_request.head.repo.full_name = "test-owner/automation-fork";
      mockContext.payload.pull_request.head.repo.owner.login = "test-owner";
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: { ref: "feature-branch", repo: { full_name: "test-owner/automation-fork", fork: true } },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Fork PR",
          labels: [],
        },
      });

      await runFallbackPullRequestScenario("fallback-pr-from-same-organization-fork", "unknown", {
        "head-repo": "test-owner/automation-fork",
        allowed_repos: ["test-owner/test-repo", "test-owner/automation-fork"],
      });

      expect(mockGithub.rest.pulls.create).toHaveBeenCalledWith(expect.objectContaining({ head: expect.stringMatching(/^test-owner:/), head_repo: "test-owner/automation-fork" }));
    });

    const TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT = "! [remote rejected] feature-branch -> feature-branch (Unable to determine if workflow can be created or updated due to timeout; `workflows` scope may be required.)";

    /**
     * Mocks git plumbing so the primary push path is reached with a clean, workflow-file-free
     * changeset, letting tests drive the pushSignedCommits outcome directly.
     */
    function mockGitForPrimaryPush(changedFiles = "test.txt\n") {
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "log" && argList.includes(".github/workflows/")) {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "diff" && argList[1] === "--name-only") {
          return { exitCode: 0, stdout: changedFiles, stderr: "" };
        }
        return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" };
      });
    }

    it.each([false, true])("uses the PR API credential for unsigned runtime checkout delivery (handler override: %s)", async override => {
      const branch = "runtime-checkout-unsigned-update";
      createPatchFile(branch);
      mockGitForPrimaryPush();
      const fixture = runtimeCheckoutFixture(vi, mockExec.getExecOutput);
      mockExec.getExecOutput = fixture.getExecOutput;
      const previousGetOctokit = global.getOctokit;
      global.getOctokit = vi.fn().mockReturnValue(mockGithub);
      vi.stubEnv("GITHUB_TOKEN", "shared-checkout-fixture");
      vi.stubEnv("GH_AW_PR_API_TOKEN", "shared-publisher-fixture");
      try {
        const module = await loadModule();
        const handler = await module.main({ signed_commits: false, ...(override && { "github-token": "handler-publisher-fixture" }) });
        expect(await handler({ branch }, {})).toMatchObject({ success: true });
        fixture.verify(expect, override ? "handler-publisher-fixture" : "shared-publisher-fixture");
      } finally {
        fixture.cleanup();
        global.getOctokit = previousGetOctokit;
        vi.unstubAllEnvs();
      }
    });

    it.each([
      ["dynamic wildcard", "checkout-app-read", "safe-output-app-read", "shared-publisher-fixture"],
      ["dynamic singleton optional mint", "checkout-app-read", "", "shared-publisher-fixture"],
      ["dynamic singleton optional mint", "checkout-app-read", "scoped-write", "scoped-write"],
    ])("uses compiled runtime checkout credentials for %s", async (compiled, readToken, safeOutputToken, expected) => {
      const branch = "runtime-checkout-unsigned-update";
      createPatchFile(branch);
      mockGitForPrimaryPush();
      const fixture = runtimeCheckoutFixture(vi, mockExec.getExecOutput, {
        compiled,
        outputs: {
          "steps.checkout-app-token-1.outputs.token": readToken,
          "steps.checkout-safe-output-app-token-1.outputs.token": safeOutputToken,
        },
      });
      mockExec.getExecOutput = fixture.getExecOutput;
      vi.stubEnv("GH_AW_PR_API_TOKEN", "shared-publisher-fixture");
      try {
        const module = await loadModule();
        const handler = await module.main({ signed_commits: false });
        expect(await handler({ branch }, {})).toMatchObject({ success: true });
        fixture.verify(expect, expected);
      } finally {
        fixture.cleanup();
        vi.unstubAllEnvs();
      }
    });

    it.each([
      ["empty head settings", {}, {}, "publisher"],
      ["configured destination head", { "head-repo": "test-owner/test-repo" }, {}, "checkout"],
      ["configured head token", { "head-github-token": "head-fixture" }, {}, "checkout"],
      ["explicit checkout credential", {}, { explicit_push_credential: true }, "checkout"],
      ["scoped mint", {}, { scoped_push_credential: true }, "checkout"],
      ["skipped mint", {}, { skipped_mint: true }, "publisher"],
      ["LFS", {}, { lfs: true }, "reject"],
    ])("selects the unsigned runtime credential for %s", async (_name, config, metadata, expected) => {
      const branch = "runtime-checkout-unsigned-update";
      createPatchFile(branch);
      mockGitForPrimaryPush();
      const fixture = runtimeCheckoutFixture(vi, mockExec.getExecOutput, metadata);
      mockExec.getExecOutput = fixture.getExecOutput;
      vi.stubEnv("GH_AW_PR_API_TOKEN", "shared-publisher-fixture");
      try {
        const module = await loadModule();
        const handler = await module.main({ signed_commits: false, "head-repo": "", "head-github-token": "", ...config });
        const result = await handler({ branch }, {});
        if (expected === "reject") {
          expect(result.success).not.toBe(true);
          expect(JSON.stringify(result)).toMatch(/LFS/);
          fixture.verifyNoPush(expect);
        } else {
          expect(result).toMatchObject({ success: true });
          if (expected === "checkout") fixture.verifyHeader(expect, "Authorization: basic checkout-read-fixture");
          else fixture.verify(expect, "shared-publisher-fixture");
        }
      } finally {
        fixture.cleanup();
        vi.unstubAllEnvs();
      }
    });

    it.each(["non-fast-forward", "fetch first"])("skips fallback when the PR closes after a %s rejection", async rejection => {
      const branch = `closed-after-${rejection.replaceAll(" ", "-")}`;
      createPatchFile(branch);
      mockGitForPrimaryPush();
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockImplementation(async () => {
        mockGithub.rest.pulls.get.mockResolvedValue({ data: { state: "closed" } });
        throw new Error(`! [rejected] feature-branch -> feature-branch (${rejection})`);
      });

      try {
        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch }, {});

        expect(result).toEqual({ skipped: true, reason: expect.stringContaining("Pull request #123 closed") });
        expect(result.execution_trace).toBe("init_trig_vldt_ptch_push_perr_fbpr_fail");
        expect(pushSignedSpy).toHaveBeenCalledTimes(1);
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
        expect(mockExec.exec.mock.calls.some(([, args]) => args[0] === "checkout" && args[1] === "-b")).toBe(false);
        expect(mockExec.getExecOutput.mock.calls.some(([, args]) => args[0] === "push")).toBe(false);
        expect(mockCore.error).not.toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it.each([
      "Authentication failed",
      "! [remote rejected] feature-branch -> feature-branch (permission denied)",
      "! [remote rejected] feature-branch -> feature-branch (protected branch hook declined)",
      "! [remote rejected] feature-branch -> feature-branch (`workflows` scope required)",
      "Validation failed: changes were rejected",
      "Updates were rejected",
      "Unknown push failure",
    ])("preserves a real or unknown push failure after closure: %s", async pushError => {
      const branch = "real-push-failure-after-closure";
      createPatchFile(branch);
      mockGitForPrimaryPush();
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockImplementation(async () => {
        mockGithub.rest.pulls.get.mockResolvedValue({ data: { state: "closed" } });
        throw new Error(pushError);
      });

      try {
        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch }, {});

        expect(result).toEqual({
          success: false,
          error_type: "push_failed",
          error: expect.stringContaining(pushError),
        });
        expect(result.execution_trace).toBe(pushError.includes("`workflows`") ? "init_trig_vldt_ptch_push_perr_fbpr_fail" : "init_trig_vldt_ptch_push_perr_fail");
        expect(pushSignedSpy).toHaveBeenCalledTimes(1);
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
        expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining(pushError));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it.each(["unknown state", "permission failure"])("keeps fallback lifecycle %s visible after non-fast-forward rejection", async scenario => {
      const branch = `fallback-lifecycle-${scenario.replaceAll(" ", "-")}`;
      createPatchFile(branch);
      mockGitForPrimaryPush();
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockImplementation(async () => {
        if (scenario === "unknown state") {
          mockGithub.rest.pulls.get.mockResolvedValue({ data: { state: "unknown" } });
        } else {
          mockGithub.rest.pulls.get.mockRejectedValue(Object.assign(new Error("Resource not accessible by integration"), { status: 403 }));
        }
        throw new Error("! [rejected] feature-branch -> feature-branch (non-fast-forward)");
      });

      try {
        const module = await loadModule();
        const handler = await module.main({});
        await expect(handler({ branch }, {})).rejects.toThrow(scenario === "unknown state" ? "Cannot determine current state" : "Resource not accessible by integration");
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should retry the primary push when it fails once with a transient workflows-scope timeout", async () => {
      vi.useFakeTimers();
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockRejectedValueOnce(new Error(TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT)).mockResolvedValueOnce("retried-sha");

      try {
        createPatchFile("should-retry-primary-push-on-transient-workflows-scope-timeo");
        mockGitForPrimaryPush();

        const module = await loadModule();
        const handler = await module.main({});
        const resultPromise = handler({ branch: "should-retry-primary-push-on-transient-workflows-scope-timeo" }, {});

        await vi.runAllTimersAsync();
        const result = await resultPromise;

        expect(result.success).toBe(true);
        expect(result.error_type).toBeUndefined();
        expect(result.fallback_used).not.toBe(true);
        expect(pushSignedSpy).toHaveBeenCalledTimes(2);
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
        vi.useRealTimers();
      }
    });

    it("should create a fallback pull request when the primary push keeps failing with a transient workflows-scope timeout", async () => {
      vi.useFakeTimers();
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockRejectedValue(new Error(TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT));

      try {
        createPatchFile("should-fallback-when-primary-push-keeps-timing-out-on-scope");
        mockGitForPrimaryPush();

        const module = await loadModule();
        const handler = await module.main({});
        const resultPromise = handler({ branch: "should-fallback-when-primary-push-keeps-timing-out-on-scope" }, {});

        await vi.runAllTimersAsync();
        const result = await resultPromise;

        // 1 initial + 5 retries = 6 total push attempts (RATE_LIMIT_RETRY_CONFIG.maxRetries = 5)
        expect(pushSignedSpy).toHaveBeenCalledTimes(6);
        expect(result.success).toBe(true);
        expect(result.fallback_used).toBe(true);
        expect(result.fallback_type).toBe("pull_request");
        expect(mockGithub.rest.pulls.create).toHaveBeenCalled();
        const [params] = mockGithub.rest.pulls.create.mock.calls.at(-1);
        expect(params.body).toContain("workflow-permission check");
      } finally {
        pushSignedSpy.mockRestore();
        vi.useRealTimers();
      }
    });

    it("should not create an unsigned fallback PR branch after a ruleset-admitted signed push fails", async () => {
      const branch = "signed-ruleset-push-no-unsigned-fallback";
      createPatchFile(branch);
      mockGitForPrimaryPush();
      mockGithub.rest.repos.getBranch.mockResolvedValue({
        data: { protected: true, protection: { enabled: false } },
      });
      mockGithub.rest.repos.getBranchRules = vi.fn().mockResolvedValue({ data: [{ type: "copilot_code_review" }] });
      mockGithub.graphql.mockResolvedValue({ repository: { ref: { refUpdateRule: null } } });

      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockRejectedValue(new Error("! [rejected] feature-branch -> feature-branch (non-fast-forward)"));

      try {
        const module = await loadModule();
        const handler = await module.main({ signed_commits: true });
        const result = await handler({ branch }, {});

        expect(result.success).toBe(false);
        expect(result.error).toContain("non-fast-forward");
        expect(pushSignedSpy).toHaveBeenCalledWith(expect.objectContaining({ signedCommits: true, allowGitPushFallback: false }));
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
        expect(mockExec.exec.mock.calls.some(([, args]) => args[0] === "checkout" && args[1] === "-b")).toBe(false);
        expect(mockExec.getExecOutput.mock.calls.some(([, args]) => args[0] === "push")).toBe(false);
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should preserve fallback PRs for a ruleset exception when signed commits are disabled", async () => {
      const branch = "unsigned-ruleset-push-fallback";
      createPatchFile(branch);
      mockGitForPrimaryPush();
      mockGithub.rest.repos.getBranch.mockResolvedValue({
        data: { protected: true, protection: { enabled: false } },
      });
      mockGithub.rest.repos.getBranchRules = vi.fn().mockResolvedValue({ data: [{ type: "copilot_code_review" }] });
      mockGithub.graphql.mockResolvedValue({ repository: { ref: { refUpdateRule: null } } });

      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockRejectedValue(new Error("! [rejected] feature-branch -> feature-branch (non-fast-forward)"));

      try {
        const module = await loadModule();
        const handler = await module.main({ signed_commits: false });
        const result = await handler({ branch }, {});

        expect(result.success).toBe(true);
        expect(result.fallback_used).toBe(true);
        expect(result.fallback_type).toBe("pull_request");
        expect(pushSignedSpy).toHaveBeenCalledWith(expect.objectContaining({ signedCommits: false, allowGitPushFallback: true }));
        expect(mockGithub.rest.pulls.create).toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should create a fallback pull request after a persistent timeout when allow_workflows is true", async () => {
      vi.useFakeTimers();
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockRejectedValue(new Error(TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT));

      try {
        createPatchFile("should-fallback-after-timeout-with-workflows-permission");
        mockGitForPrimaryPush(".github/workflows/ci.yml\0");

        const module = await loadModule();
        const handler = await module.main({ allow_workflows: true });
        const resultPromise = handler({ branch: "should-fallback-after-timeout-with-workflows-permission" }, {});

        await vi.runAllTimersAsync();
        const result = await resultPromise;

        // 1 initial + 5 retries = 6 total push attempts (RATE_LIMIT_RETRY_CONFIG.maxRetries = 5)
        expect(pushSignedSpy).toHaveBeenCalledTimes(6);
        expect(result.success).toBe(true);
        expect(result.fallback_used).toBe(true);
        const [params] = mockGithub.rest.pulls.create.mock.calls.at(-1);
        expect(params.body).toContain("workflow-permission check");
      } finally {
        pushSignedSpy.mockRestore();
        vi.useRealTimers();
      }
    });

    it("preserves exhausted workflow-scope timeouts when the PR closes before fallback", async () => {
      vi.useFakeTimers();
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockImplementation(async () => {
        if (pushSignedSpy.mock.calls.length === 6) {
          mockGithub.rest.pulls.get.mockResolvedValue({ data: { state: "closed" } });
        }
        throw new Error(TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT);
      });

      try {
        const branch = "closed-after-workflow-scope-timeouts";
        createPatchFile(branch);
        mockGitForPrimaryPush();

        const module = await loadModule();
        const handler = await module.main({});
        const resultPromise = handler({ branch }, {});
        await vi.runAllTimersAsync();
        const result = await resultPromise;

        expect(pushSignedSpy).toHaveBeenCalledTimes(6);
        expect(result).toEqual({ success: false, error_type: "push_failed", error: expect.stringContaining(TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT) });
        expect(result.execution_trace).toBe("init_trig_vldt_ptch_push_push_push_push_push_push_perr_fbpr_fail");
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
        expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining(TRANSIENT_WORKFLOWS_SCOPE_TIMEOUT));
      } finally {
        pushSignedSpy.mockRestore();
        vi.useRealTimers();
      }
    });

    it("should fail before pushing when workflow files changed without workflows permission", async () => {
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits");

      try {
        createPatchFile("should-fail-before-push-without-workflows-permission");
        mockGitForPrimaryPush(".github/workflows/ci.yml\0");

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "should-fail-before-push-without-workflows-permission" }, {});

        expect(result.success).toBe(false);
        expect(result.error_type).toBe("workflows_scope_required");
        expect(pushSignedSpy).not.toHaveBeenCalled();
        expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("pushes retained workflow Markdown and includes the compiler callout", async () => {
      const notice = require("./workflow_file_exclusions.cjs").WORKFLOW_COMPILATION_NOTICE;
      const pushSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue("remote-head-after");
      const commentSpy = vi.spyOn(require("./update_activation_comment.cjs"), "updateActivationCommentWithCommit").mockResolvedValue(undefined);
      try {
        const branch = "retained-workflow-markdown";
        createPatchFile(branch);
        mockGitForPrimaryPush(".github/workflows/source.md\0");
        const module = await loadModule();
        const handler = await module.main({ exclude_lock_yml: true });
        const result = await handler({ branch, message: notice }, {});
        expect(result.success).toBe(true);
        expect(pushSpy).toHaveBeenCalled();
        expect(commentSpy).toHaveBeenCalledWith(mockGithub, mockContext, mockCore, expect.any(String), expect.any(String), expect.objectContaining({ additionalMessage: notice }));
        expect(mockCore.summary.addRaw).toHaveBeenCalledWith(expect.stringContaining(notice));
      } finally {
        pushSpy.mockRestore();
        commentSpy.mockRestore();
      }
    });

    it("should not create fallback pull request when fallback-as-pull-request is disabled", async () => {
      const patchPath = createPatchFile("should-not-create-fallback-pull-request-when-fallback-as-pul");

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout

      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)

      mockExec.exec.mockResolvedValueOnce(0); // git am

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "rev-parse" && argList[1] === "origin/feature-branch^{commit}") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--merges") {
          return { exitCode: 0, stdout: "0\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--parents") {
          return {
            exitCode: 0,
            stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n",
            stderr: "",
          };
        }
        if (argList[0] === "ls-remote" && argList[2] === "refs/heads/feature-branch") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (argList[0] === "log") {
          return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
        }
        if (argList[0] === "diff-tree") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "push" && argList.at(-1) === "feature-branch") {
          return { exitCode: 1, stdout: "", stderr: "! [rejected] feature-branch -> feature-branch (non-fast-forward)" };
        }
        return originalGetExecOutput(cmd, args);
      });

      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));

      const module = await loadModule();
      const handler = await module.main({ fallback_as_pull_request: false });
      const result = await handler({ branch: "should-not-create-fallback-pull-request-when-fallback-as-pul" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("push_failed");
      expect(result.error).toContain("non-fast-forward");
      expect(mockGithub.rest.pulls.create).not.toHaveBeenCalled();
    });

    it("should skip non-fatally when fallback branch has pre-existing workflow files (agent has none)", async () => {
      createPatchFile("fallback-branch-workflows-scope-rejection");

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout

      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)

      mockExec.exec.mockResolvedValueOnce(0); // git am

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "rev-parse" && argList[1] === "origin/feature-branch^{commit}") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--merges") {
          return { exitCode: 0, stdout: "0\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--parents") {
          return {
            exitCode: 0,
            stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n",
            stderr: "",
          };
        }
        if (argList[0] === "ls-remote" && argList[2] === "refs/heads/feature-branch") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (argList[0] === "log") {
          // Pre-flight git log targets .github/workflows/ — simulate pre-existing workflow
          // files in branch history without the agent having added them.
          if (argList.includes(".github/workflows/")) {
            return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
          }
          return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
        }
        if (argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          // Agent's post-apply diff has no workflow files
          return { exitCode: 0, stdout: "src/index.js\n", stderr: "" };
        }
        if (argList[0] === "diff-tree") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "push" && argList.at(-1) === "feature-branch") {
          return { exitCode: 1, stdout: "", stderr: "! [rejected] feature-branch -> feature-branch (non-fast-forward)" };
        }
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return {
            exitCode: 1,
            stdout: "",
            stderr: "! [remote rejected] branch -> branch (`workflows` scope may be required.)",
          };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      // GraphQL call fails, triggering fallback to git push
      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "fallback-branch-workflows-scope-rejection" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error_type).toBeUndefined();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("pre-existing commits"));
    });

    it("should diagnose deleted branch when push fails", async () => {
      const patchPath = createPatchFile("should-diagnose-deleted-branch-when-push-fails");

      // Set up successful operations until push
      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout

      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)

      mockExec.exec.mockResolvedValueOnce(0); // git am

      // pushSignedCommits + post-failure diagnosis responses
      const originalGetExecOutput = mockExec.getExecOutput;
      let exitCodeLsRemoteCallCount = 0;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "rev-parse" && argList[1] === "HEAD") {
          return { exitCode: 0, stdout: "before-sha\n", stderr: "" };
        }
        if (argList[0] === "rev-list") {
          return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" };
        }
        if (argList[0] === "diff-tree") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "ls-remote" && argList[1] === "--exit-code") {
          exitCodeLsRemoteCallCount += 1;
          if (exitCodeLsRemoteCallCount === 1) {
            // Initial preflight check before fetch
            return { exitCode: 0, stdout: "remote-oid\trefs/heads/feature-branch\n", stderr: "" };
          }
          // Post-push diagnosis call from push_to_pull_request_branch catch block
          return { exitCode: 2, stdout: "", stderr: "fatal: couldn't find remote ref feature-branch" };
        }
        if (argList[0] === "ls-remote") {
          return { exitCode: 0, stdout: "remote-oid\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (argList[0] === "log") {
          return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
        }
        if (argList[0] === "diff" && argList[1] === "--name-status") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "push") {
          return { exitCode: 1, stdout: "", stderr: "remote: Internal Server Error" };
        }
        return originalGetExecOutput(cmd, args);
      });

      // GraphQL call fails, triggering fallback to git push
      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-diagnose-deleted-branch-when-push-fails" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("push_failed");
      expect(result.error).toContain("appears to have been deleted");
    });

    it("should detect force-pushed branch via ref mismatch", async () => {
      const patchPath = createPatchFile("should-detect-force-pushed-branch-via-ref-mismatch");

      // This tests the scenario where the branch SHA we have doesn't match remote
      // The current implementation doesn't explicitly detect this, but git operations would fail
      mockContext.payload.pull_request.head.sha = "old-sha-123";

      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            sha: "new-sha-456", // Remote has different SHA
          },
          title: "Test PR",
          labels: [],
        },
      });

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "new-sha-456\n", stderr: "" });
      mockExec.exec.mockResolvedValueOnce(0); // git am
      mockExec.exec.mockResolvedValueOnce(0); // git push
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "final-sha\n", stderr: "" });
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "1\n", stderr: "" }); // commit count

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-detect-force-pushed-branch-via-ref-mismatch" }, {});

      // The push proceeds - force-push detection would need to be added
      expect(mockGithub.rest.pulls.get).toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // Threat Detection: Review Branch Push
  // ──────────────────────────────────────────────────────

  describe("threat detection: review branch push", () => {
    let savedGetExecOutput;

    beforeEach(() => {
      savedGetExecOutput = mockExec.getExecOutput;
    });

    afterEach(() => {
      mockExec.getExecOutput = savedGetExecOutput;
    });

    it.each([
      ["warning", "agent_failure", "> [!WARNING]", "> **Threat detection engine error**", "<!-- gh-aw-threat-engine-error -->", "<!-- gh-aw-threat-detected -->"],
      ["warning", "threat_detected", "> [!CAUTION]", "> agentic threat detected", "<!-- gh-aw-threat-detected -->", "<!-- gh-aw-threat-engine-error -->"],
      // Warn-mode detection engine failure as concluded by threat-detect v0.5.2 (run 39191157830).
      ["failure", "agent_failure", "> [!WARNING]", "> **Threat detection engine error**", "<!-- gh-aw-threat-engine-error -->", "<!-- gh-aw-threat-detected -->"],
      ["failure", "parse_error", "> [!WARNING]", "> **Threat detection engine error**", "<!-- gh-aw-threat-engine-error -->", "<!-- gh-aw-threat-detected -->"],
    ])("should create a review PR body for %s/%s with the correct admonition and marker", async (conclusion, reason, admonition, title, expectedMarker, unexpectedMarker) => {
      process.env.GH_AW_DETECTION_CONCLUSION = conclusion;
      process.env.GH_AW_DETECTION_REASON = reason;
      process.env.GH_AW_DETECTION_THREAT_KINDS = "secret_leak,malicious_patch,PRIVATE_TEXT";
      mockContext.runId = 12345;
      createPatchFile(`review-branch-body-${conclusion}-${reason}`);

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: `review-branch-body-${conclusion}-${reason}` }, {});

      expect(result.success).toBe(true);
      const [params] = mockGithub.rest.pulls.create.mock.calls.at(-1);
      expect(params.body).toContain(admonition);
      expect(params.body).toContain(title);
      expect(params.body).toContain(expectedMarker);
      expect(params.body).not.toContain(unexpectedMarker);
      expect(params.body).not.toContain("PRIVATE_TEXT");
      if (reason === "threat_detected") {
        expect(params.body).toContain("Detected threat types: secret leak, malicious patch.");
      } else {
        expect(params.body).not.toContain("Detected threat types:");
      }
    });

    it("preserves the compiler callout when changes require a separate review PR", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      const notice = require("./workflow_file_exclusions.cjs").WORKFLOW_COMPILATION_NOTICE;
      const branch = "review-branch-compiler-callout";
      createPatchFile(branch);
      const module = await loadModule();
      const handler = await module.main({ exclude_lock_yml: true });
      const result = await handler({ branch, message: notice }, {});
      expect(result.success).toBe(true);
      expect(result.review_pr).toBe(true);
      expect(mockGithub.rest.pulls.create.mock.calls.at(-1)[0].body).toContain(notice);
    });

    it("should include head_repo for a review PR from a same-organization fork", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      mockContext.payload.pull_request.head.repo.full_name = "test-owner/automation-fork";
      mockContext.payload.pull_request.head.repo.owner.login = "test-owner";
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: { ref: "feature-branch", repo: { full_name: "test-owner/automation-fork", fork: true } },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Fork PR",
          labels: [],
        },
      });
      createPatchFile("review-pr-from-same-organization-fork");

      const module = await loadModule();
      const handler = await module.main({
        "head-repo": "test-owner/automation-fork",
        allowed_repos: ["test-owner/test-repo", "test-owner/automation-fork"],
      });
      await handler({ branch: "review-pr-from-same-organization-fork" }, {});
      expect(mockGithub.rest.pulls.create).toHaveBeenCalledWith(expect.objectContaining({ head: expect.stringMatching(/^test-owner:/), head_repo: "test-owner/automation-fork" }));
    });

    it("should skip non-fatally when review branch is rejected for workflows scope (timeout variant, agent has none)", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-workflows-scope-timeout");

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return {
            exitCode: 1,
            stdout: "",
            stderr: "remote: error: Unable to determine if workflow can be created or updated due to timeout\n" + "error: failed to push some refs to 'https://github.com/test-owner/test-repo.git'",
          };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-workflows-scope-timeout" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error_type).toBeUndefined();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("pre-existing commits"));
      // Should NOT fall through to the generic "Failed to create review PR" catch message
      const errorCalls = mockCore.error.mock.calls.map(c => c[0]);
      expect(errorCalls.some(msg => msg.includes("Failed to create review PR"))).toBe(false);
    });

    it("should skip non-fatally when review branch is rejected with backtick workflows scope (agent has none)", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-workflows-scope-backtick");

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return {
            exitCode: 1,
            stdout: "",
            stderr: "! [remote rejected] branch -> branch (`workflows` scope may be required.)",
          };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-workflows-scope-backtick" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error_type).toBeUndefined();
    });

    it("should wrap generic review branch push failure in actionable error message", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-generic-push-failure");

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return { exitCode: 1, stdout: "", stderr: "error: authentication failed for 'https://github.com/test-owner/test-repo.git'" };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-generic-push-failure" }, {});

      expect(result.success).toBe(false);
      // Generic push failure should NOT be typed as workflows_scope_required
      expect(result.error_type).toBeUndefined();
      expect(result.error).toContain("Failed to create review PR");
    });

    it("should skip non-fatally when branch history has pre-existing workflow files (pre-flight fires before checkout)", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-preflight-workflow-files");

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        // Pre-flight git log targets .github/workflows/ directory — returns a workflow
        // file path to simulate branch history containing pre-existing workflow changes.
        if (cmd === "git" && argList[0] === "log" && argList.includes(".github/workflows/")) {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
        }
        // Agent's post-apply diff has no workflow files
        if (cmd === "git" && argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: "src/app.js\n", stderr: "" };
        }
        // The git push should NOT be reached — pre-flight check returns skip first
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          throw new Error("git push should not be called when pre-flight check fires");
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      // allow_workflows not set (default false) — pre-flight check is active
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-preflight-workflow-files" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error_type).toBeUndefined();
      // Pre-flight fires before checkout — no "Failed to create review PR" message
      const errorCalls = mockCore.error.mock.calls.map(c => c[0]);
      expect(errorCalls.some(msg => msg.includes("Failed to create review PR"))).toBe(false);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Pre-flight check"));
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("pre-existing commits"));
    });

    it("should skip pre-flight check and attempt push when allow_workflows is true", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-allow-workflows-skip-preflight");

      let preflightCalled = false;
      let pushCalled = false;
      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "log" && argList.includes(".github/workflows/")) {
          preflightCalled = true;
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
        }
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          pushCalled = true;
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      // allow_workflows: true — skip the pre-flight check
      const handler = await module.main({ allow_workflows: true });
      const result = await handler({ branch: "review-branch-allow-workflows-skip-preflight" }, {});

      // Pre-flight check should NOT have run
      expect(preflightCalled).toBe(false);
      // Push should have been attempted
      expect(pushCalled).toBe(true);
      expect(result.success).toBe(true);
    });

    // ──────────────────────────────────────────────────────
    // Workflow scope: agent-added vs pre-existing files
    // ──────────────────────────────────────────────────────

    it("should return hard workflows_scope_required error when agent itself adds a workflow file (review branch pre-flight)", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-agent-adds-workflow-preflight");

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        // Pre-flight detects workflow file in branch history
        if (cmd === "git" && argList[0] === "log" && argList.includes(".github/workflows/")) {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
        }
        // Agent's post-apply diff includes a workflow file
        if (cmd === "git" && argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\0", stderr: "" };
        }
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          throw new Error("git push should not be called when pre-flight fires a hard error");
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-agent-adds-workflow-preflight" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("workflows_scope_required");
      expect(result.error).toContain("'workflows' scope");
      expect(result.error).toContain("allow-workflows");
      expect(result.skipped).toBeUndefined();
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("'workflows' scope"));
      const errorCalls = mockCore.error.mock.calls.map(c => c[0]);
      expect(errorCalls.some(msg => msg.includes("Failed to create review PR"))).toBe(false);
    });

    it("should return hard workflows_scope_required error when agent itself adds a workflow file (review branch post-push rejection)", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      createPatchFile("review-branch-agent-adds-workflow-postpush");

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        // Pre-flight finds no workflow files — push proceeds
        if (cmd === "git" && argList[0] === "log" && argList.includes(".github/workflows/")) {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        // Agent's post-apply diff includes a workflow file
        if (cmd === "git" && argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\0", stderr: "" };
        }
        // Push is rejected for workflows scope
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return {
            exitCode: 1,
            stdout: "",
            stderr: "! [remote rejected] branch -> branch (`workflows` scope may be required.)",
          };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-agent-adds-workflow-postpush" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("workflows_scope_required");
      expect(result.error).toContain("'workflows' scope");
      expect(result.skipped).toBeUndefined();
      expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("'workflows' scope"));
    });

    it("should return hard workflows_scope_required error when agent adds workflow file (fallback branch pre-flight)", async () => {
      createPatchFile("fallback-branch-agent-adds-workflow-preflight");

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)
      mockExec.exec.mockResolvedValueOnce(0); // git am

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "rev-parse" && argList[1] === "origin/feature-branch^{commit}") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--merges") {
          return { exitCode: 0, stdout: "0\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--parents") {
          return { exitCode: 0, stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "ls-remote" && argList[2] === "refs/heads/feature-branch") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (argList[0] === "log") {
          if (argList.includes(".github/workflows/")) {
            // Pre-flight detects workflow file in branch history
            return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
          }
          return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
        }
        // Agent's post-apply diff includes a workflow file
        if (argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\0", stderr: "" };
        }
        if (argList[0] === "diff-tree") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));
      mockExec.exec.mockRejectedValueOnce(new Error("! [rejected] feature-branch -> feature-branch (non-fast-forward)"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "fallback-branch-agent-adds-workflow-preflight" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("workflows_scope_required");
      expect(result.error).toContain("'workflows' scope");
      expect(result.skipped).toBeUndefined();
    });

    it("should return hard workflows_scope_required error when agent adds workflow file (fallback branch post-push rejection)", async () => {
      createPatchFile("fallback-branch-agent-adds-workflow-postpush");

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)
      mockExec.exec.mockResolvedValueOnce(0); // git am

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "rev-parse" && argList[1] === "origin/feature-branch^{commit}") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--merges") {
          return { exitCode: 0, stdout: "0\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--parents") {
          return { exitCode: 0, stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "ls-remote" && argList[2] === "refs/heads/feature-branch") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (argList[0] === "log") {
          if (argList.includes(".github/workflows/")) {
            // Pre-flight finds nothing — push proceeds
            return { exitCode: 0, stdout: "", stderr: "" };
          }
          return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
        }
        // Agent's post-apply diff includes a workflow file
        if (argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\0", stderr: "" };
        }
        if (argList[0] === "diff-tree") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "push" && argList.at(-1) === "feature-branch") {
          return { exitCode: 1, stdout: "", stderr: "! [rejected] feature-branch -> feature-branch (non-fast-forward)" };
        }
        // Fallback branch push rejected for workflows scope
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return {
            exitCode: 1,
            stdout: "",
            stderr: "! [remote rejected] branch -> branch (`workflows` scope may be required.)",
          };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "fallback-branch-agent-adds-workflow-postpush" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("workflows_scope_required");
      expect(result.error).toContain("'workflows' scope");
      expect(result.skipped).toBeUndefined();
    });

    it("should skip non-fatally when GITHUB_BASE_SHA fallback detects pre-existing workflow files and agent has none (review branch pre-flight)", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      process.env.GITHUB_BASE_SHA = "base-sha-from-github-actions";
      createPatchFile("review-branch-github-base-sha-fallback-skip");

      let workflowLogCallCount = 0;
      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "log" && argList.includes(".github/workflows/")) {
          workflowLogCallCount++;
          if (workflowLogCallCount === 1) {
            // First call: primary baseline (origin/<base>) unavailable in shallow clone
            return { exitCode: 128, stdout: "", stderr: "fatal: ambiguous argument: unknown revision" };
          }
          // Second call: GITHUB_BASE_SHA fallback detects pre-existing workflow file
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
        }
        // Agent's post-apply diff has no workflow files
        if (cmd === "git" && argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: "README.md\n", stderr: "" };
        }
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          throw new Error("git push should not be called when pre-flight fires");
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-github-base-sha-fallback-skip" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error_type).toBeUndefined();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("pre-existing commits"));
      // Verify both baselines were tried (primary failed, GITHUB_BASE_SHA succeeded)
      expect(workflowLogCallCount).toBe(2);
    });

    it("should return hard workflows_scope_required when GITHUB_BASE_SHA fallback detects agent-added workflow files", async () => {
      process.env.GH_AW_DETECTION_CONCLUSION = "warning";
      process.env.GITHUB_BASE_SHA = "base-sha-from-github-actions";
      createPatchFile("review-branch-github-base-sha-fallback-hard-error");

      let workflowLogCallCount = 0;
      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "log" && argList.includes(".github/workflows/")) {
          workflowLogCallCount++;
          if (workflowLogCallCount === 1) {
            // Primary baseline unavailable in shallow clone
            return { exitCode: 128, stdout: "", stderr: "fatal: ambiguous argument: unknown revision" };
          }
          // GITHUB_BASE_SHA fallback detects workflow file
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\n", stderr: "" };
        }
        // Agent's post-apply diff includes a workflow file
        if (cmd === "git" && argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".github/workflows/ci.yml\0", stderr: "" };
        }
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          throw new Error("git push should not be called when pre-flight fires a hard error");
        }
        return originalGetExecOutput(cmd, args, options);
      });

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "review-branch-github-base-sha-fallback-hard-error" }, {});

      expect(result.success).toBe(false);
      expect(result.error_type).toBe("workflows_scope_required");
      expect(result.skipped).toBeUndefined();
      expect(workflowLogCallCount).toBe(2);
    });

    it("should skip non-fatally when fallback branch push rejected for workflows scope and agent has no workflow files (post-push path)", async () => {
      createPatchFile("fallback-branch-scope-skip-postpush");

      mockExec.exec.mockResolvedValueOnce(0); // fetch
      mockExec.exec.mockResolvedValueOnce(0); // rev-parse
      mockExec.exec.mockResolvedValueOnce(0); // checkout
      mockExec.getExecOutput.mockResolvedValueOnce({ exitCode: 0, stdout: "before-sha\n", stderr: "" }); // git rev-parse HEAD (before patch)
      mockExec.exec.mockResolvedValueOnce(0); // git am

      const originalGetExecOutput = mockExec.getExecOutput;
      mockExec.getExecOutput = vi.fn().mockImplementation(async (cmd, args, options) => {
        const argList = Array.isArray(args) ? args : [];
        if (argList[0] === "rev-parse" && argList[1] === "origin/feature-branch^{commit}") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--merges") {
          return { exitCode: 0, stdout: "0\n", stderr: "" };
        }
        if (argList[0] === "rev-list" && argList[1] === "--parents") {
          return { exitCode: 0, stdout: "2222222222222222222222222222222222222222 1111111111111111111111111111111111111111\n", stderr: "" };
        }
        if (argList[0] === "ls-remote" && argList[2] === "refs/heads/feature-branch") {
          return { exitCode: 0, stdout: "1111111111111111111111111111111111111111\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (argList[0] === "log") {
          // Pre-flight finds nothing (no workflow files in branch history)
          if (argList.includes(".github/workflows/")) {
            return { exitCode: 0, stdout: "", stderr: "" };
          }
          return { exitCode: 0, stdout: "Test commit\n", stderr: "" };
        }
        // Agent's post-apply diff has no workflow files
        if (argList[0] === "diff" && argList[1] === "--name-only" && argList[2] === "--no-renames") {
          return { exitCode: 0, stdout: "docs/readme.md\n", stderr: "" };
        }
        if (argList[0] === "diff-tree") {
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (argList[0] === "push" && argList.at(-1) === "feature-branch") {
          return { exitCode: 1, stdout: "", stderr: "! [rejected] feature-branch -> feature-branch (non-fast-forward)" };
        }
        // Fallback branch push rejected for workflows scope
        if (cmd === "git" && argList[0] === "push" && argList[1] === "origin") {
          return {
            exitCode: 1,
            stdout: "",
            stderr: "! [remote rejected] branch -> branch (`workflows` scope may be required.)",
          };
        }
        return originalGetExecOutput(cmd, args, options);
      });

      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL error: branch protection"));

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "fallback-branch-scope-skip-postpush" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.error_type).toBeUndefined();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("pre-existing commits"));
    });
  });

  // ──────────────────────────────────────────────────────
  // Empty Commit / No Changes Handling
  // ──────────────────────────────────────────────────────

  describe("empty commit / no changes handling", () => {
    it("should warn when patch is empty and if-no-changes is warn", async () => {
      const patchPath = createPatchFile("should-warn-when-patch-is-empty-and-if-no-changes-is-warn", ""); // Empty patch

      const module = await loadModule();
      const handler = await module.main({ if_no_changes: "warn" });
      const result = await handler({ branch: "should-warn-when-patch-is-empty-and-if-no-changes-is-warn" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("noop"));
      expect(result.execution_trace).toBe("init_noop_fail");
    });

    it("should error when patch is empty and if-no-changes is error", async () => {
      const patchPath = createPatchFile("should-error-when-patch-is-empty-and-if-no-changes-is-error", ""); // Empty patch

      const module = await loadModule();
      const handler = await module.main({ if_no_changes: "error" });
      const result = await handler({ branch: "should-error-when-patch-is-empty-and-if-no-changes-is-error" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("No changes");
      expect(result.execution_trace).toBe("init_noop_nerr_fail");
    });

    it("should silently skip when patch is empty and if-no-changes is ignore", async () => {
      const patchPath = createPatchFile("should-silently-skip-when-patch-is-empty-and-if-no-changes-i", ""); // Empty patch

      const module = await loadModule();
      const handler = await module.main({ if_no_changes: "ignore" });
      const result = await handler({ branch: "should-silently-skip-when-patch-is-empty-and-if-no-changes-i" }, {});

      expect(result.success).toBe(false);
      expect(result.execution_trace).toBe("init_noop_ignr_fail");
      expect(result.skipped).toBe(true);
    });

    it.each([
      ["warn", "init_miss_fail"],
      ["error", "init_miss_nerr_fail"],
      ["ignore", "init_miss_ignr_fail"],
    ])("should handle missing patch file with %s no-change policy", async (ifNoChanges, expectedTrace) => {
      const module = await loadModule();
      const handler = await module.main({ if_no_changes: ifNoChanges });
      const result = await handler({}, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("No patch file");
      expect(result.execution_trace).toBe(expectedTrace);
    });

    it.each(["error", "ignore"])("does not trace the %s no-change policy before repository validation", async ifNoChanges => {
      const module = await loadModule();
      const handler = await module.main({ if_no_changes: ifNoChanges });

      const result = await handler({ repo: "other-owner/other-repo" }, {});

      expect(result.success).toBe(false);
      expect(result.execution_trace).toBe("init_repo_fail");
    });

    it("should handle patch file with error message", async () => {
      const patchPath = createPatchFile("should-handle-patch-file-with-error-message", "Failed to generate patch: some error");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-patch-file-with-error-message" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("error message");
    });
  });

  // ──────────────────────────────────────────────────────
  // Patch Size Validation
  // ──────────────────────────────────────────────────────

  describe("patch size validation", () => {
    const protectedPatch = "diff --git a/package.json b/package.json\n--- a/package.json\n+++ b/package.json\n@@ -1 +1 @@\n-old\n+new\n";
    it("counts upstream content against the signed bundle's PR-head size baseline", async () => {
      const branch = "signed-upstream-size";
      const base = "b".repeat(40);
      createPatchFile(branch, `${BUNDLE_PREVIEW_HEADER}\nsmall resolution\n`);
      fs.writeFileSync(canonicalBundlePath(branch), "bundle content");
      const upstreamPath = path.join(process.cwd(), "upstream-size-test.txt");
      fs.writeFileSync(upstreamPath, Buffer.alloc(2048));
      const pr = (await mockGithub.rest.pulls.get()).data;
      pr.base.sha = base;
      pr.base.ref = "main";
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "ls-remote" && args.includes("--refs")) return { exitCode: 0, stdout: `${base}\trefs/heads/main\n`, stderr: "" };
        if (args[0] === "merge-base") return { exitCode: args[3] === "remote-head" ? 1 : 0, stdout: "", stderr: "" };
        if (args[0] === "diff" && args[1] === "--name-only") return { exitCode: 0, stdout: "upstream-size-test.txt\0", stderr: "" };
        if (args[0] === "rev-list") return { exitCode: 0, stdout: "", stderr: "" };
        if (args[0] === "log") return { exitCode: 0, stdout: "", stderr: "" };
        return { exitCode: 0, stdout: args[0] === "bundle" && args[1] === "unbundle" ? `${"a".repeat(40)} HEAD\n` : "remote-head\n", stderr: "" };
      });
      const pushSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits");
      try {
        const module = await loadModule();
        const handler = await module.main({ max_patch_size: 1 });
        const result = await handler({ branch, diff_size: 0 }, {});
        expect(result.success).toBe(false);
        expect(result.error).toContain("Changed content size");
        expect(mockCore.debug).toHaveBeenCalledWith("Bundle validation: pinned trusted base branch tip from remote metadata");
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["merge-base", "--is-ancestor", base, "refs/bundles/push-feature-branch"], expect.any(Object));
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["diff", "--name-only", "--no-renames", "-z", "remote-head..HEAD"], expect.any(Object));
        expect(pushSpy).not.toHaveBeenCalled();
      } finally {
        pushSpy.mockRestore();
        fs.rmSync(upstreamPath, { force: true });
      }
    });

    const scenarios = [
      ["small agent change", "small patch\n", 16, "merge-agent.txt", null, false],
      ["oversized agent patch", "x".repeat(2048), 16, "merge-agent.txt", "Patch size", false],
      ["oversized transient agent commit patch", "small patch\n", 16, "merge-agent.txt", "Patch size", false, "", false, false, "x".repeat(2048)],
      ["oversized expanded agent content", "small patch\n", 2048, "merge-agent.txt", "Changed content size", false],
      ["agent modification of a protected file", protectedPatch, 16, "package.json", "protected files", false],
      ["oversized unchanged-side binary resolution", "", 2048, "", "Changed content size", true],
      ["reverted protected-file change", "small patch\n", 16, "merge-agent.txt", "bundle modifies protected files", false, "package.json"],
      ["reverted protected-file change after trusted-base fallback", "small patch\n", 16, "merge-agent.txt", "bundle modifies protected files", false, "package.json", false, true],
      ["agent-created octopus merge", "small patch\n", 16, "merge-agent.txt", "octopus merge", false, "", true],
      ["agent-created octopus merge after trusted-base fallback", "small patch\n", 16, "merge-agent.txt", "octopus merge", false, "", true, true],
    ];
    const cases = scenarios.flatMap(scenario => [false, true].map(baseAdvanced => [baseAdvanced, true, ...scenario]));
    cases.push(
      [true, false, "oversized agent patch with older-base discovery disabled", "x".repeat(2048), 16, "merge-agent.txt", "Patch size", false],
      [true, false, "oversized expanded content with older-base discovery disabled", "small patch\n", 2048, "merge-agent.txt", "Changed content size", false]
    );
    it.each(cases)(
      "validates with advanced base %s and merged-base opt-in %s: %s",
      async (baseAdvanced, allowMergedBaseBaseline, _name, agentPatch, contentSize, changedFile, expectedError, binaryConflict, historyFile = "", octopusMerge = false, mergeTreeFailure = false, historyPatch = agentPatch) => {
        const branch = "merge-size-validation";
        const trustedBase = "b".repeat(40);
        const trustedTip = baseAdvanced ? "d".repeat(40) : trustedBase;
        const validationTree = "a".repeat(40);
        createPatchFile(branch, protectedPatch + "x".repeat(4096));
        fs.writeFileSync(canonicalBundlePath(branch), "bundle content");
        const changedPath = path.join(process.cwd(), "merge-agent.txt");
        fs.writeFileSync(changedPath, Buffer.alloc(contentSize));
        const pr = (await mockGithub.rest.pulls.get()).data;
        pr.base.sha = trustedBase;
        pr.base.ref = "main";
        mockGithub.rest.repos.compareCommits = vi.fn().mockResolvedValue({ data: { status: "behind" } });
        mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
          if (args[0] === "ls-remote" && args.includes("--refs")) return { exitCode: 0, stdout: `${trustedTip}\trefs/heads/main\n`, stderr: "" };
          if (args[0] === "merge-base") {
            if (baseAdvanced && args[2] === trustedTip) return { exitCode: 128, stdout: "", stderr: "tip object unavailable" };
            return { exitCode: args[3] === "remote-head" ? 1 : 0, stdout: "", stderr: "" };
          }
          if (args[0] === "rev-list" && args[1] === "--merges") return { exitCode: 0, stdout: `${"c".repeat(40)} ${trustedBase}\n`, stderr: "" };
          if (args[0] === "rev-list" && args[1] === "--topo-order") return { exitCode: 0, stdout: `${trustedBase}\n`, stderr: "" };
          if (args[0] === "merge-tree") {
            if (mergeTreeFailure) return { exitCode: 128, stdout: "", stderr: "unsupported merge-tree" };
            return { exitCode: binaryConflict ? 1 : 0, stdout: validationTree + (binaryConflict ? "\0merge-agent.txt\0\0" : "\0"), stderr: "" };
          }
          if (args[0] === "diff" && args[1] === "--binary") return { exitCode: 0, stdout: agentPatch, stderr: "" };
          if (args[0] === "diff" && args[1] === "--name-only") return { exitCode: 0, stdout: changedFile ? changedFile + "\0" : "", stderr: "" };
          if (args[0] === "log" && args.includes("--patch")) return { exitCode: 0, stdout: historyPatch, stderr: "" };
          if (args[0] === "log" && args[1] === "--format=") return { exitCode: 0, stdout: historyFile ? historyFile + "\0" : "", stderr: "" };
          if (args[0] === "rev-list" && args[1] === "--min-parents=3") return { exitCode: 0, stdout: octopusMerge ? "c".repeat(40) + "\n" : "", stderr: "" };
          return { exitCode: 0, stdout: args[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "remote-head\n", stderr: "" };
        });
        const pushModule = require("./push_signed_commits.cjs");
        const pushSpy = vi.spyOn(pushModule, "pushSignedCommits").mockResolvedValue("candidate-head");
        try {
          const module = await loadModule();
          const handler = await module.main({
            max_patch_size: 1,
            signed_commits: false,
            allow_merged_base_baseline: allowMergedBaseBaseline,
            protected_files: ["package.json"],
          });
          const result = await handler({ branch, diff_size: 0 }, {});
          if (expectedError) {
            expect(result.success).toBe(false);
            expect(result.error).toContain(expectedError);
            if (baseAdvanced && !allowMergedBaseBaseline && ["Patch size", "Changed content size"].includes(expectedError)) {
              expect(result.error).toContain("allow-merged-base-baseline: true");
            }
            expect(pushSpy).not.toHaveBeenCalled();
          } else {
            expect(result.success).toBe(true);
            expect(pushSpy).toHaveBeenCalledWith(expect.objectContaining({ baseRef: "remote-head", signedCommits: false }));
            expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["diff", "--name-only", "--no-renames", "-z", `${validationTree}..HEAD`], expect.any(Object));
            if (baseAdvanced) {
              expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["diff", "--name-only", "--no-renames", "-z", "remote-head..HEAD"], expect.any(Object));
            }
          }
          expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["ls-remote", "--refs", "--exit-code", "origin", "refs/heads/main"], expect.objectContaining({ silent: true }));
          if (baseAdvanced && allowMergedBaseBaseline) {
            expect(mockGithub.rest.repos.compareCommits).toHaveBeenCalledWith({
              owner: "test-owner",
              repo: "test-repo",
              base: trustedTip,
              head: trustedBase,
              per_page: 1,
              request: { timeout: 5000, retries: 0, signal: expect.any(AbortSignal) },
            });
            expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["merge-tree", "--write-tree", "--name-only", "-z", "remote-head", trustedBase], expect.any(Object));
          } else {
            expect(mockGithub.rest.repos.compareCommits).not.toHaveBeenCalled();
          }
          if (!baseAdvanced || allowMergedBaseBaseline) {
            expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["merge-tree", "--write-tree", "--name-only", "-z", "remote-head", trustedBase], expect.any(Object));
          } else {
            expect(mockExec.getExecOutput).not.toHaveBeenCalledWith("git", ["merge-tree", "--write-tree", "--name-only", "-z", "remote-head", trustedBase], expect.any(Object));
          }
          expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["fetch", "origin", trustedBase], expect.any(Object));
          if (!mergeTreeFailure && expectedError !== "protected files" && expectedError !== "Patch size") {
            expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["diff", "--name-only", "--no-renames", "-z", `${baseAdvanced ? "remote-head" : validationTree}..refs/bundles/push-feature-branch`], expect.any(Object));
          }
          if (expectedError === "bundle modifies protected files") {
            const historyExclusions = mergeTreeFailure || baseAdvanced ? ["remote-head"] : ["remote-head", trustedBase];
            expect(mockExec.getExecOutput).toHaveBeenCalledWith(
              "git",
              ["log", "--format=", "--name-only", "--no-renames", "--diff-merges=remerge", "-z", "refs/bundles/push-feature-branch", "--not", ...historyExclusions],
              expect.any(Object)
            );
          }
          if (expectedError === "octopus merge") {
            const historyExclusions = mergeTreeFailure || baseAdvanced ? ["remote-head"] : ["remote-head", trustedBase];
            expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["rev-list", "--min-parents=3", "refs/bundles/push-feature-branch", "--not", ...historyExclusions], expect.any(Object));
          }
          if (expectedError === "Changed content size") {
            expect(mockExec.exec).toHaveBeenCalledWith("git", ["reset", "--hard", "remote-head"], expect.any(Object));
          }
        } finally {
          pushSpy.mockRestore();
          fs.rmSync(changedPath, { force: true });
        }
      }
    );

    it.each([128, "throw"])("retains the PR-head baseline when merge-tree fails (%s)", async failure => {
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "merge-base") return { exitCode: args[3] === "old-head" ? 1 : 0, stdout: "", stderr: "" };
        if (failure === "throw") throw new Error("missing history");
        return { exitCode: failure, stdout: "", stderr: "unsupported merge-tree" };
      });
      const module = await loadModule();
      expect(await module.getBundleValidationBase(mockExec, {}, "old-head", "candidate", "trusted-base")).toEqual({ ref: "old-head", conflictedFiles: [] });
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("using PR-head validation"));
    });

    it("keeps all conflicted paths when merge-tree omits its empty separator", async () => {
      const validationTree = "a".repeat(40);
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "merge-base") return { exitCode: args[3] === "old-head" ? 1 : 0, stdout: "", stderr: "" };
        if (args[0] === "merge-tree") return { exitCode: 1, stdout: `${validationTree}\0only-conflict.txt`, stderr: "" };
        return { exitCode: 0, stdout: "", stderr: "" };
      });
      const module = await loadModule();
      expect(await module.getBundleValidationBase(mockExec, {}, "old-head", "candidate", "trusted-base")).toEqual({
        ref: validationTree,
        conflictedFiles: ["only-conflict.txt"],
      });
    });

    it("retains the preview size limit when trusted base metadata is unavailable", async () => {
      const branch = "merge-base-fetch-fails";
      createPatchFile(branch, "x".repeat(4096));
      fs.writeFileSync(canonicalBundlePath(branch), "bundle content");
      const pr = (await mockGithub.rest.pulls.get()).data;
      pr.base.sha = "b".repeat(40);
      pr.base.ref = "main";
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "ls-remote" && args.includes("--refs")) return { exitCode: 128, stdout: "", stderr: "synthetic credential-bearing diagnostic" };
        if (args[0] === "bundle" && args[1] === "unbundle") return { exitCode: 0, stdout: `${"a".repeat(40)} HEAD\n`, stderr: "" };
        if (args[0] === "log" && args.includes("--patch")) return { exitCode: 0, stdout: "x".repeat(4096), stderr: "" };
        return { exitCode: 0, stdout: "", stderr: "" };
      });
      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1, signed_commits: false });
      const result = await handler({ branch, diff_size: 0 }, {});
      expect(result.success).toBe(false);
      expect(result.error).toContain("Patch size");
      expect(result).not.toHaveProperty("errorCode");
      expect(mockCore.warning).toHaveBeenCalledWith("Unable to resolve trusted PR base metadata; using PR-head validation");
      expect(JSON.stringify(mockCore.warning.mock.calls)).not.toContain("synthetic");
      expect(mockExec.exec.mock.calls.some(([, args]) => args[0] === "update-ref" && args[1] === "refs/heads/feature-branch")).toBe(false);
    });

    it.each(["compact", "ordinary"].flatMap(format => ["blocked", "fallback-to-issue"].map(policy => [format, policy])))("checks protected history for a signed bundle with a %s preview and %s policy", async (format, policy) => {
      const branch = "signed-compact-merge-preview";
      createPatchFile(branch, format === "compact" ? `${BUNDLE_PREVIEW_HEADER}\n` : "ordinary preview\n");
      fs.writeFileSync(canonicalBundlePath(branch), "bundle content");
      const promptsDir = path.join(tempDir, "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "manifest_protection_push_to_pr_fallback.md"), "Protected files:\n\n{files}", "utf8");
      process.env.GH_AW_PROMPTS_DIR = promptsDir;
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "bundle" && args[1] === "unbundle") return { exitCode: 0, stdout: `${"a".repeat(40)} HEAD\n`, stderr: "" };
        if (args[0] === "log" && args.includes("--name-only")) return { exitCode: 0, stdout: "package.json\0", stderr: "" };
        if (args[0] === "diff" || args[0] === "rev-list") return { exitCode: 0, stdout: "", stderr: "" };
        return { exitCode: 0, stdout: "remote-head\n", stderr: "" };
      });
      const module = await loadModule();
      const handler = await module.main({ protected_files: ["package.json"], protected_files_policy: policy });
      const result = await handler({ branch }, {});
      if (policy === "blocked") expect(result).toMatchObject({ success: false, error: expect.stringContaining("bundle modifies protected files (package.json)") });
      else expect(result.fallback_used).toBe(true);
      expect(mockExec.getExecOutput.mock.calls.some(([, args]) => args[0] === "log" && args.includes("--patch"))).toBe(false);
    });

    it.each([false, true])("excludes verified upstream history only from the signed octopus check (new octopus: %s)", async newOctopus => {
      const branch = "signed-octopus";
      const trustedTip = "b".repeat(40);
      createPatchFile(branch, `${BUNDLE_PREVIEW_HEADER}\n`);
      fs.writeFileSync(canonicalBundlePath(branch), "bundle content");
      (await mockGithub.rest.pulls.get()).data.base.ref = "main";
      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => {
        if (args[0] === "ls-remote") return { exitCode: 0, stdout: `${trustedTip}\trefs/heads/main\n`, stderr: "" };
        if (args[0] === "bundle" && args[1] === "unbundle") return { exitCode: 0, stdout: `${"a".repeat(40)} HEAD\n`, stderr: "" };
        if (args[0] === "rev-list" && args[1] === "--min-parents=3") return { exitCode: 0, stdout: newOctopus ? `${"c".repeat(40)}\n` : "", stderr: "" };
        if (args[0] === "log" || args[0] === "diff" || args[0] === "merge-base") return { exitCode: 0, stdout: "", stderr: "" };
        return { exitCode: 0, stdout: "remote-head\n", stderr: "" };
      });
      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch }, {});
      if (newOctopus) expect(result.error).toContain("octopus merge");
      else expect(result.success).toBe(true);
      expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["rev-list", "--min-parents=3", "refs/bundles/push-feature-branch", "--not", "remote-head", trustedTip], expect.any(Object));
      if (!newOctopus) {
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["log", "--format=", "--name-only", "--no-renames", "--diff-merges=remerge", "-z", "refs/bundles/push-feature-branch", "--not", "remote-head"], expect.any(Object));
      }
    });

    it("should reject patches exceeding max size", async () => {
      // Create a patch larger than 1KB
      const largePatch = "x".repeat(2 * 1024 * 1024); // 2MB
      const patchPath = createPatchFile("should-reject-patches-exceeding-max-size", largePatch);

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 }); // 1MB max
      const result = await handler({ branch: "should-reject-patches-exceeding-max-size" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("exceeds maximum");
      expect(result).not.toHaveProperty("errorCode");
    });

    it("should accept patches within max size", async () => {
      const patchPath = createPatchFile("should-accept-patches-within-max-size"); // Small valid patch

      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => ({
        exitCode: 0,
        stdout: args[1] === "--min-parents=3" ? "" : args[0] === "bundle" && args[1] === "unbundle" ? `${"a".repeat(40)} HEAD\n` : "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n",
        stderr: "",
      }));

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 });
      const result = await handler({ branch: "should-accept-patches-within-max-size" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith("Patch size validation passed");
    });

    it("should ignore message.diff_size and enforce the patch file size", async () => {
      const largePatch = "x".repeat(2 * 1024 * 1024); // 2 MB format-patch file
      const patchPath = createPatchFile("should-prefer-message-diff-size-incremental-net-diff-over-pa", largePatch);

      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 }); // 1 MB max
      const result = await handler({ diff_size: 5 * 1024, branch: "should-prefer-message-diff-size-incremental-net-diff-over-pa" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Patch size");
    });

    it("should ignore an oversized message.diff_size when the patch is within limits", async () => {
      const patchPath = createPatchFile("should-reject-when-message-diff-size-exceeds-max-size-even-i"); // small valid patch

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 }); // 1 MB max
      const result = await handler({ diff_size: 2 * 1024 * 1024, branch: "should-reject-when-message-diff-size-exceeds-max-size-even-i" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith("Patch size validation passed");
    });

    it("should fall back to patch file size when message.diff_size is not provided", async () => {
      // Backward-compat: older MCP servers (or non-incremental code paths)
      // do not set diff_size. The check must continue to work using the patch
      // file size as the measurement.
      const largePatch = "x".repeat(2 * 1024 * 1024); // 2 MB
      const patchPath = createPatchFile("should-fall-back-to-patch-file-size-when-message-diff-size-i", largePatch);

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 }); // 1 MB max
      const result = await handler({ branch: "should-fall-back-to-patch-file-size-when-message-diff-size-i" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("exceeds maximum");
    });

    it("should enforce max_patch_size against the uncompressed patch for bundle transport", async () => {
      const bundlePath = canonicalBundlePath("should-enforce-max-patch-size-against-bundle-size-when-bundl");
      const patchPath = createPatchFile("should-enforce-max-patch-size-against-bundle-size-when-bundl", "small patch content");
      // 2 MB dummy bundle file (contents don't matter; only size is checked)
      fs.writeFileSync(bundlePath, Buffer.alloc(2 * 1024 * 1024));

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 }); // 1 MB max
      const result = await handler({ branch: "should-enforce-max-patch-size-against-bundle-size-when-bundl" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Patch size: 1 KB"));
    });

    it("should ignore diff_size for bundle size checks", async () => {
      const bundlePath = canonicalBundlePath("should-prefer-diff-size-over-bundle-file-size-for-the-limit-");
      const patchPath = createPatchFile("should-prefer-diff-size-over-bundle-file-size-for-the-limit-", "small patch content");
      fs.writeFileSync(bundlePath, Buffer.alloc(2 * 1024 * 1024));

      mockExec.getExecOutput.mockImplementation(async (_cmd, args) => ({
        exitCode: 0,
        stdout: args[1] === "--min-parents=3" ? "" : args[0] === "bundle" && args[1] === "unbundle" ? `${"a".repeat(40)} HEAD\n` : "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n",
        stderr: "",
      }));

      const module = await loadModule();
      const handler = await module.main({ max_patch_size: 1024 }); // 1 MB max
      const result = await handler({ diff_size: 5 * 1024, branch: "should-prefer-diff-size-over-bundle-file-size-for-the-limit-" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith("Patch size validation passed");
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Patch size: 1 KB"));
    });

    it("should enforce max_patch_size against expanded post-apply content", async () => {
      const branch = "should-reject-expanded-post-apply-content";
      const patchPath = createPatchFile(branch, "small git binary patch");
      const changedFilePath = path.join(process.cwd(), "test.txt");
      fs.writeFileSync(changedFilePath, Buffer.alloc(2 * 1024 * 1024));
      mockExec.getExecOutput.mockImplementation(async (cmd, args) => {
        const argList = Array.isArray(args) ? args : [];
        if (cmd === "git" && argList[0] === "diff" && argList[1] === "--name-only") {
          return { exitCode: 0, stdout: "test.txt\0", stderr: "" };
        }
        return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" };
      });

      try {
        const module = await loadModule();
        const handler = await module.main({ max_patch_size: 1024 }); // 1 MB max
        const result = await handler({ branch }, {});

        expect(result.success).toBe(false);
        expect(result.error).toContain("Changed content size");
      } finally {
        fs.rmSync(changedFilePath, { force: true });
      }
    });
  });

  // ──────────────────────────────────────────────────────
  // Bundle Transport Application
  // ──────────────────────────────────────────────────────

  describe("bundle transport application", () => {
    it("should apply bundle transport by updating the branch ref instead of merging", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("bundle-tip");

      try {
        const prereqSha = "a".repeat(40);
        const prereqFetched = true;
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "true\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "config") {
            return Promise.resolve({ exitCode: 1, stdout: "", stderr: "" });
          }
          if (cmd === "git" && args[0] === "bundle" && args[1] === "verify") {
            return Promise.resolve({ exitCode: 1, stdout: "", stderr: `The bundle requires this ref:\n${prereqSha}\n` });
          }
          if (cmd === "git" && args[0] === "cat-file" && args[1] === "-e") {
            // Missing until the direct SHA fetch brings it in.
            return Promise.resolve({ exitCode: prereqFetched ? 0 : 1, stdout: "", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });
        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);
        // Initial bundle fetch is via getExecOutput (with ignoreReturnCode: true), not exec.exec
        const bundleFetchCall = mockExec.getExecOutput.mock.calls.find(
          ([, args, options]) => Array.isArray(args) && args[0] === "bundle" && args[1] === "unbundle" && isBundleSnapshot(args[2], bundlePath) && options && options.ignoreReturnCode
        );
        expect(bundleFetchCall).toBeDefined();
        expect(bundleFetchCall[1]).toEqual(["bundle", "unbundle", bundleSnapshot(bundlePath)]);
        expect(bundleFetchCall[2].env.GIT_ALLOW_PROTOCOL).toBe("");
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["update-ref", "refs/heads/feature-branch", "refs/bundles/push-feature-branch", "remote-head"], expect.any(Object));
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["reset", "--hard"], expect.any(Object));
        expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["merge", "--ff-only", "refs/bundles/push-feature-branch"], expect.any(Object));
        // Already-provisioned prerequisites never trigger a recovery download.
        const directFetch = mockExec.exec.mock.calls.find(([, args]) => Array.isArray(args) && args[0] === "fetch" && args.includes("origin") && args.includes(prereqSha));
        expect(directFetch).toBeUndefined();
        const deepenCallIndex = mockExec.exec.mock.calls.findIndex(([, args]) => Array.isArray(args) && args[0] === "fetch" && typeof args[1] === "string" && args[1].startsWith("--deepen="));
        expect(deepenCallIndex).toBe(-1);
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should use authoritative bundle file detection before apply and match post-apply verification", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile(
        "feature-branch",
        `From aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa Mon Sep 17 00:00:00 2001
From: Test Author <test@example.com>
Date: Mon, 1 Jan 2024 00:00:00 +0000
Subject: [PATCH] Test commit

diff --git a/.changeset/patch-fix.md b/.changeset/patch-fix.md
new file mode 100644
index 0000000..aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa4
--- /dev/null
+++ b/.changeset/patch-fix.md
@@ -0,0 +1 @@
+content
--
2.34.1
`
      );
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("bundle-tip");

      try {
        const actualFiles = [".changeset/patch-fix.md", "pkg/workflow/pi_byok_env_passthrough_integration_test.go", "pkg/workflow/pi_engine.go", "pkg/workflow/pi_engine_test.go"];
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath) && options && options.ignoreReturnCode) {
            return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
          }
          if (cmd === "git" && args[0] === "diff" && args[1] === "--name-only" && args[2] === "--no-renames") {
            return Promise.resolve({ exitCode: 0, stdout: `${actualFiles.join("\0")}\0`, stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({ allowed_files: [".changeset/**", "pkg/workflow/**"] });
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);
        expect(mockCore.info).toHaveBeenCalledWith("Pre-apply bundle verification: 4 file(s) detected from bundle transport");

        const diffCalls = mockExec.getExecOutput.mock.calls.filter(([, args]) => Array.isArray(args) && args[0] === "diff" && args[1] === "--name-only" && args[2] === "--no-renames");
        expect(diffCalls.map(([, args]) => args[4])).toContain("remote-head..refs/bundles/push-feature-branch");
        expect(diffCalls.map(([, args]) => args[4])).toContain("remote-head..HEAD");
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should use sanitized branch name (not agent-supplied message.branch) in bundle fetch refspec", async () => {
      // The agent may supply a message.branch value; the bundle fetch must use the
      // sanitized branchName from the GitHub API — never the raw agent input.
      const bundlePath = canonicalBundlePath("feature-branch; rm -rf /");
      const patchPath = createPatchFile("feature-branch; rm -rf /", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("bundle-tip");

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        // message.branch contains shell metacharacters; branchName from the GitHub API is "feature-branch"
        const result = await handler({ branch: "feature-branch; rm -rf /", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);

        // Bundle fetch must use the sanitized API branch name, not the agent-supplied message.branch
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["bundle", "unbundle", bundleSnapshot(bundlePath)], expect.objectContaining({ silent: true }));
        const update = mockExec.exec.mock.calls.find(([, args]) => args[0] === "update-ref" && args[1] === "refs/heads/feature-branch");
        expect(update).toBeDefined();
        expect(update[1][1]).not.toContain(";");
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("imports a HEAD-only bundle without prerequisite recovery downloads", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");
      const bundleHead = "4f80191700da9afc6d0b20b9ec6c81fb376f8714";
      const prerequisiteSha = "e226f0c6c0f3e37d601fb64cf101fe11de68f7b9";

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue(bundleHead);

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "true\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath) && args[2].startsWith("refs/heads/") && options && options.ignoreReturnCode) {
            return Promise.resolve({ exitCode: 128, stdout: "", stderr: "fatal: couldn't find remote ref refs/heads/feature-branch" });
          }
          if (cmd === "git" && args[0] === "bundle" && args[1] === "unbundle") {
            return Promise.resolve({ exitCode: 0, stdout: `${bundleHead} HEAD\n`, stderr: "" });
          }
          if (cmd === "git" && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath) && args[2].startsWith("HEAD:") && options && options.ignoreReturnCode) {
            return Promise.resolve({ exitCode: 1, stdout: "", stderr: `error: Repository lacks these prerequisite commits:\nerror: ${prerequisiteSha}` });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "1\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["bundle", "unbundle", bundleSnapshot(bundlePath)], expect.objectContaining({ env: expect.objectContaining({ GIT_ALLOW_PROTOCOL: "" }) }));
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["update-ref", "refs/bundles/push-feature-branch", bundleHead], expect.any(Object));
        expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["fetch", "--filter=blob:none", "origin", prerequisiteSha], expect.any(Object));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should accept a valid bundle branch ref that contains a plus sign", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");
      const bundleHead = "4f80191700da9afc6d0b20b9ec6c81fb376f8714";
      const bundleSourceRef = "refs/heads/feature+fix";

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue(bundleHead);

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath) && args[2].startsWith("refs/heads/feature-branch:") && options?.ignoreReturnCode) {
            return Promise.resolve({ exitCode: 128, stdout: "", stderr: "fatal: couldn't find remote ref refs/heads/feature-branch" });
          }
          if (cmd === "git" && args[0] === "bundle" && args[1] === "unbundle") {
            return Promise.resolve({ exitCode: 0, stdout: `${bundleHead} ${bundleSourceRef}\n`, stderr: "" });
          }
          if (cmd === "git" && args[0] === "check-ref-format") {
            return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "1\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["check-ref-format", bundleSourceRef], expect.objectContaining({ ignoreReturnCode: true }));
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["update-ref", "refs/bundles/push-feature-branch", bundleHead], expect.any(Object));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should ignore an invalid bundle branch ref when resolving a HEAD-only bundle", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");
      const bundleHead = "4f80191700da9afc6d0b20b9ec6c81fb376f8714";
      const invalidBranchRef = "refs/heads/foo..bar";

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue(bundleHead);

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath) && args[2].startsWith("refs/heads/feature-branch:") && options?.ignoreReturnCode) {
            return Promise.resolve({ exitCode: 128, stdout: "", stderr: "fatal: couldn't find remote ref refs/heads/feature-branch" });
          }
          if (cmd === "git" && args[0] === "bundle" && args[1] === "unbundle") {
            return Promise.resolve({ exitCode: 0, stdout: `${bundleHead} ${invalidBranchRef}\n${bundleHead} HEAD\n`, stderr: "" });
          }
          if (cmd === "git" && args[0] === "check-ref-format") {
            return Promise.resolve({ exitCode: 1, stdout: "", stderr: "invalid ref" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "1\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["update-ref", "refs/bundles/push-feature-branch", bundleHead], expect.any(Object));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should reject ambiguous valid bundle branch refs", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");
      const bundleHead = "4f80191700da9afc6d0b20b9ec6c81fb376f8714";
      const bundleSourceRefs = ["refs/heads/feature-one", "refs/heads/feature-two"];

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue(bundleHead);

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath) && args[2].startsWith("refs/heads/feature-branch:") && options?.ignoreReturnCode) {
            return Promise.resolve({ exitCode: 128, stdout: "", stderr: "fatal: couldn't find remote ref refs/heads/feature-branch" });
          }
          if (cmd === "git" && args[0] === "bundle" && args[1] === "unbundle") {
            return Promise.resolve({ exitCode: 0, stdout: bundleSourceRefs.map(ref => `${bundleHead} ${ref}`).join("\n"), stderr: "" });
          }
          if (cmd === "git" && args[0] === "check-ref-format") {
            return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(false);
        expect(result.error).toContain("unique source ref");
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("fails with opt-in guidance rather than fetching missing bundle prerequisites", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");
      const missingSha = "172f87a830f57a29470efe7646d141069434a893";

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("bundle-tip");

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "bundle" && args[1] === "unbundle" && isBundleSnapshot(args[2], bundlePath) && options && options.ignoreReturnCode) {
            // Initial bundle fetch fails with prerequisite error (the real race condition scenario)
            return Promise.resolve({ exitCode: 1, stderr: `error: Repository lacks these prerequisite commits:\nerror: ${missingSha}`, stdout: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(false);
        expect(result.error).toContain("allow-full-history-fetch: true");
        expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["fetch", "origin", missingSha], expect.any(Object));
        const bundleRetryFetch = mockExec.exec.mock.calls.find(([, args]) => Array.isArray(args) && args[0] === "fetch" && isBundleSnapshot(args[1], bundlePath));
        expect(bundleRetryFetch).toBeUndefined();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it.each([
      { fork: false, failRecovery: false },
      { fork: true, failRecovery: false },
      { fork: true, failRecovery: true },
    ])("scopes opted-in bundle recovery to PR-head credentials without changing target metadata (fork: $fork, failure: $failRecovery)", async ({ fork, failRecovery }) => {
      const bundlePath = canonicalBundlePath("feature-branch");
      createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");
      const prerequisite = "b".repeat(40);
      const candidate = "c".repeat(40);
      const targetHeader = "Authorization: basic synthetic-target-checkout";
      const headToken = "synthetic-head-token";
      const headHeader = `Authorization: basic ${Buffer.from(`x-access-token:${headToken}`).toString("base64")}`;
      const headRepo = fork ? "test-owner/automation-fork" : "test-owner/test-repo";
      const remote = fork ? "https://github.com/test-owner/automation-fork.git" : "origin";
      const head = { ref: "feature-branch", repo: { full_name: headRepo, fork } };
      mockContext.payload.pull_request.head = head;
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: { state: "open", head, base: { ref: "main", repo: { full_name: "test-owner/test-repo" } }, title: "Recovery PR", labels: [] },
      });
      let header = targetHeader;
      let recovered = false;
      const pushSignedSpy = vi.spyOn(require("./push_signed_commits.cjs"), "pushSignedCommits").mockResolvedValue(candidate);
      mockExec.exec.mockImplementation(async (_cmd, args, options) => {
        if (args[0] === "config" && args.includes("--replace-all")) {
          expect(options.silent).toBe(true);
          header = args.at(-1);
        }
        return 0;
      });
      mockExec.getExecOutput.mockImplementation(async (_cmd, args, options) => {
        if (args[0] === "config") {
          if (args.includes("--get-all")) return { exitCode: 0, stdout: header ? `${header}\n` : "", stderr: "" };
          if (args.includes("--unset-all")) header = "";
          return { exitCode: 0, stdout: "", stderr: "" };
        }
        if (args[0] === "ls-remote") {
          if (args.includes("--refs")) {
            expect(header).toBe(targetHeader);
            expect(args).toEqual(["ls-remote", "--refs", "--exit-code", "origin", "refs/heads/main"]);
            return { exitCode: 0, stdout: `${"a".repeat(40)}\trefs/heads/main\n`, stderr: "" };
          }
          return { exitCode: 0, stdout: `${prerequisite}\trefs/heads/feature-branch\n`, stderr: "" };
        }
        if (args[0] === "bundle") {
          expect(options.env.GIT_ALLOW_PROTOCOL).toBe("");
          expect(header).toBe(targetHeader);
          return args[1] === "verify" ? { exitCode: 1, stdout: "", stderr: `The bundle requires this ref:\n${prerequisite}\n` } : { exitCode: 0, stdout: `${candidate} HEAD\n`, stderr: "" };
        }
        if (args[0] === "cat-file") return { exitCode: recovered ? 0 : 1, stdout: "", stderr: "" };
        if (args[0] === "rev-parse") return { exitCode: 0, stdout: args[1] === "--is-shallow-repository" ? "true\n" : `${prerequisite}\n`, stderr: "" };
        if (args[0] === "fetch") {
          expect(args.includes(remote)).toBe(true);
          expect(header).toBe(headHeader);
          expect(options.silent).toBe(true);
          if (failRecovery) return { exitCode: 128, stdout: "", stderr: `synthetic private remote diagnostic ${headToken}` };
          if (args[1] !== "--unshallow") recovered = true;
        }
        return { exitCode: 0, stdout: "", stderr: "" };
      });
      try {
        const module = await loadModule();
        const handler = await module.main({
          signed_commits: false,
          allow_full_history_fetch: true,
          "head-repo": headRepo,
          "head-github-token": headToken,
          allowed_repos: ["test-owner/test-repo", headRepo],
        });
        const result = await handler({ branch: "feature-branch" }, {});
        expect(result.success).toBe(!failRecovery);
        expect(recovered).toBe(!failRecovery);
        expect(header).toBe(targetHeader);
        expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["fetch", "--unshallow", remote], expect.any(Object));
        if (failRecovery) {
          expect(result.error).toContain("Explicit bundle history recovery failed");
          expect(result.error).not.toContain("synthetic");
          expect(mockExec.getExecOutput.mock.calls.some(([, args]) => args[0] === "bundle" && args[1] === "unbundle")).toBe(false);
        } else {
          expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["fetch", remote, prerequisite], expect.any(Object));
          expect(mockExec.getExecOutput).toHaveBeenCalledWith("git", ["bundle", "unbundle", bundleSnapshot(bundlePath)], expect.objectContaining({ env: expect.objectContaining({ GIT_ALLOW_PROTOCOL: "", GIT_NO_LAZY_FETCH: "1" }) }));
        }
        const logs = JSON.stringify([mockCore.info.mock.calls, mockCore.warning.mock.calls, mockCore.error.mock.calls, mockCore.debug.mock.calls]);
        expect(logs).not.toContain(headToken);
        expect(logs).not.toContain(headHeader);
        expect(logs).not.toContain(targetHeader);
        expect(logs).not.toContain("synthetic private remote diagnostic");
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should squash merge commits into a single regular commit before pushSignedCommits", async () => {
      // Scenario: agent ran `git merge origin/main` producing a merge commit.
      // The handler must detect the merge commit in the range and perform a
      // soft-reset + recommit to linearize it, then call pushSignedCommits with
      // the linearized history.
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("linearized-tip");

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list" && args[1] === "--merges" && args[2] === "--count") {
            // Report 1 merge commit in the range
            return Promise.resolve({ exitCode: 0, stdout: "1\n", stderr: "" });
          }
          // First non-merge commit message lookup (--no-merges --format=%B --reverse <base>..HEAD)
          if (cmd === "git" && args[0] === "log" && args.includes("--no-merges")) {
            return Promise.resolve({ exitCode: 0, stdout: "Fix typo in README\n", stderr: "" });
          }
          // Staged-changes validation after soft reset
          if (cmd === "git" && args[0] === "diff" && args[1] === "--cached" && args[2] === "--name-only") {
            return Promise.resolve({ exitCode: 0, stdout: "README.md\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);

        // Should have detected the merge commit count with the correct range
        const mergeCountCall = mockExec.getExecOutput.mock.calls.find(([, args]) => Array.isArray(args) && args[0] === "rev-list" && args[1] === "--merges" && args[2] === "--count");
        expect(mergeCountCall).toBeDefined();
        // Verify the range parameter: squashBase (= remoteHeadBeforePatch = "remote-head") to HEAD
        expect(mergeCountCall[1]).toEqual(["rev-list", "--merges", "--count", "remote-head..HEAD"]);

        // Verify only the first non-merge commit message is fetched (--max-count=1)
        const firstNonMergeCall = mockExec.getExecOutput.mock.calls.find(([, args]) => Array.isArray(args) && args[0] === "log" && args.includes("--no-merges"));
        expect(firstNonMergeCall).toBeDefined();
        expect(firstNonMergeCall[1]).toContain("--max-count=1");

        // Should have performed the soft-reset to squash the merge commit
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["reset", "--soft", "remote-head"], expect.any(Object));

        // Should have used the first non-merge commit's message for the squash commit
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["commit", "--allow-empty", "--no-verify", "-m", "Fix typo in README"], expect.any(Object));

        // pushSignedCommits should still be called after linearization
        expect(pushSignedSpy).toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should fall back to merge commit message when no non-merge commits exist in range", async () => {
      // Scenario: the only commit in the range is the merge commit itself (agent only ran
      // `git merge origin/main`, no additional work commits).
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("linearized-tip");

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list" && args[1] === "--merges" && args[2] === "--count") {
            return Promise.resolve({ exitCode: 0, stdout: "1\n", stderr: "" });
          }
          // No non-merge commits exist → return empty string
          if (cmd === "git" && args[0] === "log" && args.includes("--no-merges")) {
            return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
          }
          // Fall back: last commit message is the merge commit's message
          if (cmd === "git" && args[0] === "log" && args[1] === "-1" && args[2] === "--format=%B") {
            return Promise.resolve({ exitCode: 0, stdout: "Merge branch 'main' into feature-branch\n", stderr: "" });
          }
          // Staged-changes validation after soft reset
          if (cmd === "git" && args[0] === "diff" && args[1] === "--cached" && args[2] === "--name-only") {
            return Promise.resolve({ exitCode: 0, stdout: "src/index.js\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);

        // Should have fallen back to the merge commit's message
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["commit", "--allow-empty", "--no-verify", "-m", "Merge branch 'main' into feature-branch"], expect.any(Object));
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should skip linearization when no merge commits are present", async () => {
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("tip-sha");

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list" && args[1] === "--merges" && args[2] === "--count") {
            // No merge commits in range
            return Promise.resolve({ exitCode: 0, stdout: "0\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        expect(result.success).toBe(true);

        // soft-reset should NOT have been called (no merge commits to squash)
        expect(mockExec.exec).not.toHaveBeenCalledWith("git", ["reset", "--soft", expect.any(String)], expect.any(Object));

        // pushSignedCommits should still be called
        expect(pushSignedSpy).toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should roll back to original HEAD and emit warning when staged-changes validation fails after soft reset", async () => {
      // Scenario: merge commit detected, soft reset succeeds, but no staged changes are
      // found afterwards (e.g. the range was already empty / only no-op commits).
      // The handler should roll back to the originalHead and warn, then let
      // pushSignedCommits proceed (and potentially surface its own error).
      const bundlePath = canonicalBundlePath("feature-branch");
      const patchPath = createPatchFile("feature-branch", "small patch content");
      fs.writeFileSync(bundlePath, "bundle content");

      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("tip-sha");
      const warningSpy = vi.spyOn(core, "warning");

      try {
        mockExec.getExecOutput.mockImplementation((cmd, args, options) => {
          if (cmd === "git" && args[0] === "ls-remote") {
            return Promise.resolve({ exitCode: 0, stdout: "remote-head\trefs/heads/feature-branch\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "HEAD") {
            return Promise.resolve({ exitCode: 0, stdout: "original-sha\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-parse" && args[1] === "--is-shallow-repository") {
            return Promise.resolve({ exitCode: 0, stdout: "false\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list" && args[1] === "--merges" && args[2] === "--count") {
            return Promise.resolve({ exitCode: 0, stdout: "1\n", stderr: "" });
          }
          if (cmd === "git" && args[0] === "log" && args.includes("--no-merges")) {
            return Promise.resolve({ exitCode: 0, stdout: "Fix something\n", stderr: "" });
          }
          // No staged changes after soft reset → triggers validation error
          if (cmd === "git" && args[0] === "diff" && args[1] === "--cached" && args[2] === "--name-only") {
            return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
          }
          if (cmd === "git" && args[0] === "rev-list") {
            return Promise.resolve({ exitCode: 0, stdout: args[1] === "--min-parents=3" ? "" : "2\n", stderr: "" });
          }
          return Promise.resolve({ exitCode: 0, stdout: args?.[0] === "bundle" && args[1] === "unbundle" ? "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa HEAD\n" : "", stderr: "" });
        });

        const module = await loadModule();
        const handler = await module.main({});
        const result = await handler({ branch: "feature-branch", diff_size: 5 * 1024 }, {});

        // The overall push should still succeed (warning path, not fatal error)
        expect(result.success).toBe(true);

        // Should have attempted rollback to originalHead
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["reset", "--hard", "original-sha"], expect.any(Object));

        // Should have emitted the outer warning mentioning linearization failure
        const outerWarning = warningSpy.mock.calls.find(([msg]) => typeof msg === "string" && msg.includes("failed to linearize merge commits"));
        expect(outerWarning).toBeDefined();

        // pushSignedCommits should still be called after the failed linearization
        expect(pushSignedSpy).toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
        warningSpy.mockRestore();
      }
    });
  });

  // ──────────────────────────────────────────────────────
  // Title Prefix and Labels Validation
  // ──────────────────────────────────────────────────────

  describe("title prefix and labels validation", () => {
    it("should reject a PR opened by someone other than required_author", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          user: { login: "other-user" },
          head: {
            ref: "feature-branch",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Test PR",
          labels: [],
        },
      });

      createPatchFile("should-reject-pr-with-wrong-author");
      const module = await loadModule();
      const handler = await module.main({ required_author: "workflow-bot" });
      const result = await handler({ branch: "should-reject-pr-with-wrong-author" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("author does not match required author");
      expect(mockExec.exec.mock.calls.some(([, args]) => args?.[0] === "push")).toBe(false);
    });

    it.each(["", "   ", 42])("should reject invalid required_author values before fetching the PR: %p", async required_author => {
      createPatchFile("invalid-required-author");
      const module = await loadModule();
      const handler = await module.main({ required_author });
      const result = await handler({ branch: "invalid-required-author" }, {});

      expect(result).toMatchObject({ success: false, error: "required_author must be a non-empty string when configured" });
      expect(mockGithub.rest.pulls.get).not.toHaveBeenCalled();
      expect(mockExec.exec.mock.calls.some(([, args]) => args?.[0] === "push")).toBe(false);
    });

    it("should reject PR without required title prefix", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Some PR Title",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-reject-pr-without-required-title-prefix");

      const module = await loadModule();
      const handler = await module.main({ title_prefix: "[bot] " });
      const result = await handler({ branch: "should-reject-pr-without-required-title-prefix" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("does not start with required prefix");
    });

    it("should accept PR with required title prefix", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "[bot] Automated PR",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-accept-pr-with-required-title-prefix");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ title_prefix: "[bot] " });
      const result = await handler({ branch: "should-accept-pr-with-required-title-prefix" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith('✓ Title prefix validation passed: "[bot] "');
    });

    it("should reject PR without required labels", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Test PR",
          labels: [{ name: "bug" }],
        },
      });

      const patchPath = createPatchFile("should-reject-pr-without-required-labels");

      const module = await loadModule();
      const handler = await module.main({ labels: ["automated", "enhancement"] });
      const result = await handler({ branch: "should-reject-pr-without-required-labels" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("missing required labels");
    });

    it("should accept PR with all required labels", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Test PR",
          labels: [{ name: "automated" }, { name: "enhancement" }],
        },
      });

      const patchPath = createPatchFile("should-accept-pr-with-all-required-labels");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ labels: ["automated", "enhancement"] });
      const result = await handler({ branch: "should-accept-pr-with-all-required-labels" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith("✓ Labels validation passed: automated, enhancement");
    });
  });

  // ──────────────────────────────────────────────────────
  // Commit Title Suffix
  // ──────────────────────────────────────────────────────

  describe("commit title suffix", () => {
    it("should append suffix to commit messages in patch", async () => {
      const patchPath = createPatchFile("should-append-suffix-to-commit-messages-in-patch");
      const originalPatch = fs.readFileSync(patchPath, "utf8");
      let appliedPatch;
      mockExec.exec.mockImplementation(async (_command, args) => {
        if (args[0] === "am" && args[1] === "--3way") appliedPatch = fs.readFileSync(args[2], "utf8");
        return 0;
      });
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ commit_title_suffix: " [skip ci]" });
      const result = await handler({ branch: "should-append-suffix-to-commit-messages-in-patch" }, {});

      expect(result.success).toBe(true);
      expect(mockCore.info).toHaveBeenCalledWith('Appending commit title suffix: " [skip ci]"');

      expect(appliedPatch).toContain("[skip ci]");
      expect(fs.readFileSync(patchPath, "utf8")).toBe(originalPatch);
    });
  });

  // ──────────────────────────────────────────────────────
  // Staged Mode
  // ──────────────────────────────────────────────────────

  describe("staged mode", () => {
    it("labels bundle previews as not fully validated", async () => {
      process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";
      const branch = "staged-bundle-preview";
      createPatchFile(branch, `${BUNDLE_PREVIEW_HEADER}\n`);
      fs.writeFileSync(canonicalBundlePath(branch), "bundle content");
      const module = await loadModule();
      const handler = await module.main({});
      expect(await handler({ branch }, {})).toMatchObject({ success: true, staged: true });
      expect(mockCore.summary.addRaw).toHaveBeenCalledWith(expect.stringContaining("Bundle history and file protection have not been fully validated"));
      expect(mockExec.exec).not.toHaveBeenCalled();
    });

    it("should generate preview instead of pushing in staged mode", async () => {
      process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";
      const patchPath = createPatchFile("should-generate-preview-instead-of-pushing-in-staged-mode");

      // Re-import the module to pick up env var
      delete require.cache[require.resolve("./push_to_pull_request_branch.cjs")];

      const module = require("./push_to_pull_request_branch.cjs");
      const handler = await module.main({});
      const result = await handler({ branch: "should-generate-preview-instead-of-pushing-in-staged-mode" }, {});

      expect(result.success).toBe(true);
      expect(result.staged).toBe(true);
      expect(result.execution_trace).toBe("init_stag_done");
      // Should not have made any git commands
      expect(mockExec.exec).not.toHaveBeenCalled();
    });
  });

  // ──────────────────────────────────────────────────────
  // Max Count Limiting
  // ──────────────────────────────────────────────────────

  describe("max count limiting", () => {
    it("should skip messages after max count reached", async () => {
      const patchPath = createPatchFile("should-skip-messages-after-max-count-reached");
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({ max: 1 });

      // First call succeeds
      const result1 = await handler({ branch: "should-skip-messages-after-max-count-reached" }, {});
      expect(result1.success).toBe(true);

      // Second call is skipped
      const result2 = await handler({ branch: "should-skip-messages-after-max-count-reached" }, {});
      expect(result2.success).toBe(false);
      expect(result2.skipped).toBe(true);
      expect(result2.error).toContain("Max count");
    });
  });

  // ──────────────────────────────────────────────────────
  // Branch Name Sanitization
  // ──────────────────────────────────────────────────────

  describe("branch name sanitization", () => {
    it("should sanitize branch names with shell metacharacters", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature;rm -rf /",
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Test PR",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-sanitize-branch-names-with-shell-metacharacters");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-sanitize-branch-names-with-shell-metacharacters" }, {});

      // The normalizeBranchName should sanitize dangerous characters
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Branch name sanitized"));
    });

    it("should reject empty branch name after sanitization", async () => {
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: ";$`|&", // All dangerous chars
            repo: { full_name: "test-owner/test-repo", fork: false },
          },
          base: { repo: { full_name: "test-owner/test-repo" } },
          title: "Test PR",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-reject-empty-branch-name-after-sanitization");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-reject-empty-branch-name-after-sanitization" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Invalid branch name");
    });
  });

  // ──────────────────────────────────────────────────────
  // PR API Error Handling
  // ──────────────────────────────────────────────────────

  describe("PR API error handling", () => {
    it("should handle PR not found error", async () => {
      mockGithub.rest.pulls.get.mockRejectedValue(new Error("Not Found"));

      const patchPath = createPatchFile("should-handle-pr-not-found-error");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-pr-not-found-error" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Failed to determine branch name");
    });

    it("should handle network error fetching PR", async () => {
      mockGithub.rest.pulls.get.mockRejectedValue(new Error("Network timeout"));

      const patchPath = createPatchFile("should-handle-network-error-fetching-pr");

      const module = await loadModule();
      const handler = await module.main({});
      const result = await handler({ branch: "should-handle-network-error-fetching-pr" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("Failed to determine branch name");
    });
  });

  // ──────────────────────────────────────────────────────
  // Extra Empty Commit (CI Trigger)
  // ──────────────────────────────────────────────────────

  describe("extra empty commit for CI trigger", () => {
    it("should push extra empty commit when CI trigger token is set", async () => {
      process.env.GH_AW_CI_TRIGGER_TOKEN = "ghp_test_token";

      // Re-import modules to pick up env var
      delete require.cache[require.resolve("./push_to_pull_request_branch.cjs")];
      delete require.cache[require.resolve("./extra_empty_commit.cjs")];

      const patchPath = createPatchFile("should-push-extra-empty-commit-when-ci-trigger-token-is-set");

      // Mock successful commands
      mockExec.exec.mockResolvedValue(0);
      mockExec.getExecOutput.mockImplementation(async (cmd, args) => {
        if (args && args[0] === "ls-remote") {
          return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (args && args[0] === "rev-parse") {
          return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" };
        }
        if (args && args[0] === "rev-list") {
          return { exitCode: 0, stdout: "1\n", stderr: "" }; // 1 new commit
        }
        if (args && args[0] === "log") {
          return { exitCode: 0, stdout: "COMMIT:abc\nfile.txt\n", stderr: "" };
        }
        return { exitCode: 0, stdout: "", stderr: "" };
      });

      const module = require("./push_to_pull_request_branch.cjs");
      const handler = await module.main({});
      const result = await handler({ branch: "should-push-extra-empty-commit-when-ci-trigger-token-is-set" }, {});

      expect(result.success).toBe(true);
      // The extra empty commit should have been attempted
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Extra empty commit"));
    });
  });

  // ──────────────────────────────────────────────────────
  // Handler Type Export
  // ──────────────────────────────────────────────────────

  describe("module exports", () => {
    it("should export HANDLER_TYPE as push_to_pull_request_branch", async () => {
      const module = await loadModule();

      expect(module.HANDLER_TYPE).toBe("push_to_pull_request_branch");
    });

    it("should export main function", async () => {
      const module = await loadModule();

      expect(typeof module.main).toBe("function");
    });
  });

  // ──────────────────────────────────────────────────────
  // allowed-files strict allowlist
  // ──────────────────────────────────────────────────────

  describe("allowed-files strict allowlist", () => {
    /**
     * Helper to create a patch that touches only the given file path(s).
     * Produces minimal but valid `diff --git` headers so extractPathsFromPatch works.
     */
    function createPatchWithFiles(...filePaths) {
      const diffs = filePaths
        .map(
          p => `diff --git a/${p} b/${p}
new file mode 100644
index 0000000..aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa4
--- /dev/null
+++ b/${p}
@@ -0,0 +1 @@
+content
`
        )
        .join("\n");
      return `From aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa Mon Sep 17 00:00:00 2001
From: Test Author <test@example.com>
Date: Mon, 1 Jan 2024 00:00:00 +0000
Subject: [PATCH] Test commit

${diffs}
--
2.34.1
`;
    }

    it("should reject files outside the allowed-files allowlist", async () => {
      const patchPath = createPatchFile("should-reject-files-outside-the-allowed-files-allowlist", createPatchWithFiles("src/index.js"));

      const module = await loadModule();
      const handler = await module.main({ allowed_files: [".changeset/**"] });
      const result = await handler({ branch: "should-reject-files-outside-the-allowed-files-allowlist" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
      expect(result.errorCode).toBe("contract_file_protection");
      expect(result.error).toContain("outside the allowed-files list");
      expect(result.error).toContain("src/index.js");
    });

    it("should accept files that match the allowed-files pattern", async () => {
      const patchPath = createPatchFile("should-accept-files-that-match-the-allowed-files-pattern", createPatchWithFiles(".changeset/my-feature-fix.md"));
      mockExec.getExecOutput.mockImplementation(async (cmd, args) => {
        if (cmd === "git" && Array.isArray(args) && args[0] === "diff" && args[1] === "--name-only" && args[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".changeset/my-feature-fix.md\0", stderr: "" };
        }
        return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" };
      });

      const module = await loadModule();
      const handler = await module.main({ allowed_files: [".changeset/**"] });
      const result = await handler({ branch: "should-accept-files-that-match-the-allowed-files-pattern" }, {});

      expect(result.success).toBe(true);
    });

    it("should still block a protected file when it is in the allowlist but protected-files: allowed is not set", async () => {
      // allowed-files and protected-files are orthogonal: both checks must pass.
      // Matching the allowlist does NOT bypass the protected-files policy.
      const patchPath = createPatchFile("should-still-block-a-protected-file-when-it-is-in-the-allowl", createPatchWithFiles("package.json"));

      const module = await loadModule();
      const handler = await module.main({
        allowed_files: ["package.json"],
        protected_files: ["package.json"],
        protected_files_policy: "blocked",
      });
      const result = await handler({ branch: "should-still-block-a-protected-file-when-it-is-in-the-allowl" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
      expect(result.error).toContain("protected files");
      expect(result.error).toContain("package.json");
    });

    it("should allow a protected file when both allowed-files matches and protected-files: allowed is set", async () => {
      // Both checks are satisfied explicitly: allowlist scope + protected-files permission.
      const patchPath = createPatchFile("should-allow-a-protected-file-when-both-allowed-files-matche", createPatchWithFiles("package.json"));
      mockExec.getExecOutput.mockImplementation(async (cmd, args) => {
        if (cmd === "git" && Array.isArray(args) && args[0] === "diff" && args[1] === "--name-only" && args[2] === "--no-renames") {
          return { exitCode: 0, stdout: "package.json\0", stderr: "" };
        }
        return { exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" };
      });

      const module = await loadModule();
      const handler = await module.main({
        allowed_files: ["package.json"],
        protected_files: ["package.json"],
        protected_files_policy: "allowed",
      });
      const result = await handler({ branch: "should-allow-a-protected-file-when-both-allowed-files-matche" }, {});

      expect(result.success).toBe(true);
    });

    it("should create a fallback issue instead of pushing when post-apply detects protected files", async () => {
      const patchPath = createPatchFile("should-create-a-fallback-issue-instead-of-pushing-when-post-", createPatchWithFiles("README.md"));
      const pushSignedCommitsModule = require("./push_signed_commits.cjs");
      const pushSignedSpy = vi.spyOn(pushSignedCommitsModule, "pushSignedCommits").mockResolvedValue("remote-head-after");
      const promptsDir = path.join(tempDir, "prompts");
      fs.mkdirSync(promptsDir, { recursive: true });
      fs.writeFileSync(path.join(promptsDir, "manifest_protection_push_to_pr_fallback.md"), "Protected files:\n\n{files}", "utf8");
      process.env.GH_AW_PROMPTS_DIR = promptsDir;
      mockExec.getExecOutput.mockImplementation(async (cmd, args) => {
        if (cmd === "git" && Array.isArray(args) && args[0] === "ls-remote") {
          return { exitCode: 0, stdout: "preflight-sha\trefs/heads/feature-branch\n", stderr: "" };
        }
        if (cmd === "git" && Array.isArray(args) && args[0] === "rev-parse") {
          return { exitCode: 0, stdout: "local-head-before\n", stderr: "" };
        }
        if (cmd === "git" && Array.isArray(args) && args[0] === "diff" && args[1] === "--name-only" && args[2] === "--no-renames") {
          return { exitCode: 0, stdout: ".github/CODEOWNERS\n", stderr: "" };
        }
        return { exitCode: 0, stdout: "", stderr: "" };
      });

      const module = await loadModule();
      const handler = await module.main({
        protected_path_prefixes: [".github/"],
        protected_files_policy: "fallback-to-issue",
      });
      try {
        const result = await handler({ branch: "should-create-a-fallback-issue-instead-of-pushing-when-post-" }, {});

        expect(result.success).toBe(true);
        expect(result.fallback_used).toBe(true);
        expect(result.issue_number).toBe(456);
        expect(mockExec.exec).toHaveBeenCalledWith("git", ["reset", "--hard", "local-head-before"], expect.any(Object));
        expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
        expect(pushSignedSpy).not.toHaveBeenCalled();
      } finally {
        pushSignedSpy.mockRestore();
      }
    });

    it("should give patch-based manual apply instructions for protected-files fallback (patch transport)", async () => {
      createPatchFile("should-give-patch-based-manual-apply-instructions", createPatchWithFiles("package.json"));

      const module = await loadModule();
      const handler = await module.main({
        protected_files: ["package.json"],
        protected_files_policy: "fallback-to-issue",
      });
      const result = await handler({ branch: "should-give-patch-based-manual-apply-instructions" }, {});

      expect(result.success).toBe(true);
      expect(result.fallback_used).toBe(true);

      const issueBody = mockGithub.rest.issues.create.mock.calls[0][0].body;
      const { extractExpirationDate } = require("./ephemerals.cjs");
      const expiration = extractExpirationDate(issueBody);
      expect(expiration).not.toBeNull();
      expect(expiration.getTime()).toBeGreaterThan(Date.now() + 7 * 24 * 60 * 60 * 1000 - 10000);
      expect(expiration.getTime()).toBeLessThanOrEqual(Date.now() + 7 * 24 * 60 * 60 * 1000);
      expect(issueBody).toContain("[#123](https://github.com/test-owner/test-repo/pull/123)");
      expect(issueBody).toContain("gh-aw-agentic-workflow:");
      expectExecutionProvenance(issueBody);
      expect(mockGithub.rest.issues.create.mock.calls[0][0].labels).toEqual(["agentic-workflows", "pull-request-fallback"]);
      expect(issueBody).toContain("gh run download");
      expect(issueBody).toContain("git am --3way");
      expect(issueBody).not.toContain("refs/bundles/");
    });

    it.each([
      ["> - [x] expires <!-- gh-aw-expires: 2030-01-20T09:20:00.000Z --> on Jan 20, 2030, 9:20 AM UTC", "2030-01-20T09:20:00.000Z"],
      ["> - [x] expires <!-- gh-aw-expires: 2020-01-20T09:20:00.000Z --> on Jan 20, 2020, 9:20 AM UTC", "2020-01-20T09:20:00.000Z"],
      ["> - [x] expires on Jan 20, 2030, 9:20 AM UTC", "2030-01-20T09:20:00.000Z"],
    ])("should inherit the target PR expiration from %s", async (body, expectedExpiration) => {
      const branch = "protected-fallback-expiration";
      createPatchFile(branch, createPatchWithFiles("package.json"));
      const { data: pullRequest } = await mockGithub.rest.pulls.get();
      mockGithub.rest.pulls.get.mockResolvedValue({ data: { ...pullRequest, body } });
      process.env.GITHUB_SERVER_URL = "https://github.example.com";

      const module = await loadModule();
      const handler = await module.main({
        protected_files: ["package.json"],
        protected_files_policy: "fallback-to-issue",
      });
      const result = await handler({ branch }, {});

      expect(result.success).toBe(true);
      const issue = mockGithub.rest.issues.create.mock.calls[0][0];
      const { extractExpirationDate } = require("./ephemerals.cjs");
      expect(extractExpirationDate(issue.body).toISOString()).toBe(expectedExpiration);
      expect(issue.body).toContain("[#123](https://github.example.com/test-owner/test-repo/pull/123)");
      expect(issue.labels).toContain("pull-request-fallback");
    });

    it.each([null, "> - [x] expires <!-- gh-aw-expires: invalid --> on invalid UTC", "> - [ ] expires <!-- gh-aw-expires: 2030-01-20T09:20:00.000Z --> on Jan 20, 2030, 9:20 AM UTC"])(
      "should default to seven days when the PR has no active valid expiration: %s",
      async body => {
        const branch = "protected-fallback-default-expiration";
        createPatchFile(branch, createPatchWithFiles("package.json"));
        const { data: pullRequest } = await mockGithub.rest.pulls.get();
        mockGithub.rest.pulls.get.mockResolvedValue({ data: { ...pullRequest, body } });
        const before = Date.now();

        const module = await loadModule();
        const handler = await module.main({
          protected_files: ["package.json"],
          protected_files_policy: "fallback-to-issue",
        });
        const result = await handler({ branch }, {});

        expect(result.success).toBe(true);
        const { extractExpirationDate } = require("./ephemerals.cjs");
        const expiration = extractExpirationDate(mockGithub.rest.issues.create.mock.calls[0][0].body);
        expect(expiration.getTime()).toBeGreaterThanOrEqual(before + 7 * 24 * 60 * 60 * 1000);
        expect(expiration.getTime()).toBeLessThanOrEqual(Date.now() + 7 * 24 * 60 * 60 * 1000);
      }
    );

    it("should give bundle-based manual apply instructions for protected-files fallback (bundle transport)", async () => {
      createPatchFile("should-give-bundle-based-manual-apply-instructions", createPatchWithFiles("package.json"));
      const bundlePath = canonicalBundlePath("should-give-bundle-based-manual-apply-instructions");
      fs.writeFileSync(bundlePath, "bundle content");

      const module = await loadModule();
      const handler = await module.main({
        protected_files: ["package.json"],
        protected_files_policy: "fallback-to-issue",
      });
      const result = await handler({ branch: "should-give-bundle-based-manual-apply-instructions" }, {});

      expect(result.success).toBe(true);
      expect(result.fallback_used).toBe(true);

      const issueBody = mockGithub.rest.issues.create.mock.calls[0][0].body;
      expect(issueBody).toContain("gh run download");
      // Bundle transport: instructions should fetch the bundle and reset --hard,
      // not use git am (which fails on bundle files - see issue #55509)
      expect(issueBody).toContain("refs/bundles/manual-apply");
      expect(issueBody).toContain("git reset --hard refs/bundles/manual-apply");
      expect(issueBody).not.toContain("git am --3way");
    });

    it("should use configured fork remote in protected-files manual apply instructions", async () => {
      const branch = "should-use-configured-fork-remote-in-manual-apply-instr";
      createPatchFile(branch, createPatchWithFiles("package.json"));
      const bundlePath = canonicalBundlePath(branch);
      fs.writeFileSync(bundlePath, "bundle content");
      mockContext.payload.pull_request.head.repo = {
        full_name: "fork-owner/test-repo",
        fork: true,
        owner: { login: "fork-owner" },
      };
      mockGithub.rest.pulls.get.mockResolvedValue({
        data: {
          state: "open",
          head: {
            ref: "feature-branch",
            repo: {
              full_name: "fork-owner/test-repo",
              fork: true,
            },
          },
          base: {
            repo: {
              full_name: "test-owner/test-repo",
            },
          },
          title: "Test PR",
          labels: [],
        },
      });

      const module = await loadModule();
      const handler = await module.main({
        protected_files: ["package.json"],
        protected_files_policy: "fallback-to-issue",
        "head-repo": "fork-owner/test-repo",
        allowed_repos: ["test-owner/test-repo", "fork-owner/test-repo"],
      });
      const result = await handler({ branch }, {});

      expect(result.success).toBe(true);
      expect(result.fallback_used).toBe(true);

      const issueBody = mockGithub.rest.issues.create.mock.calls[0][0].body;
      expect(issueBody).toContain("git fetch 'https://github.com/fork-owner/test-repo.git'");
      expect(issueBody).toContain("git push 'https://github.com/fork-owner/test-repo.git'");
      expect(issueBody).not.toContain("git fetch origin");
      expect(issueBody).not.toContain("git push origin");
    });

    it("should block a protected file when no allowed-files list is configured", async () => {
      const patchPath = createPatchFile("should-block-a-protected-file-when-no-allowed-files-list-is-", createPatchWithFiles("package.json"));

      const module = await loadModule();
      const handler = await module.main({
        protected_files: ["package.json"],
        protected_files_policy: "blocked",
      });
      const result = await handler({ branch: "should-block-a-protected-file-when-no-allowed-files-list-is-" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
      expect(result.error).toContain("protected files");
      expect(result.error).toContain("package.json");
    });

    it("should reject a mixed patch where at least one file is outside the allowlist", async () => {
      const patchPath = createPatchFile("should-reject-a-mixed-patch-where-at-least-one-file-is-outsi", createPatchWithFiles(".changeset/my-fix.md", "src/index.js"));

      const module = await loadModule();
      const handler = await module.main({ allowed_files: [".changeset/**"] });
      const result = await handler({ branch: "should-reject-a-mixed-patch-where-at-least-one-file-is-outsi" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
      expect(result.error).toContain("outside the allowed-files list");
      expect(result.error).toContain("src/index.js");
      expect(result.error).not.toContain(".changeset/my-fix.md");
    });
  });

  // excluded-files exclusion list
  // ──────────────────────────────────────────────────────

  describe("excluded-files exclusion list", () => {
    /**
     * Helper to create a patch that touches only the given file path(s).
     */
    function createPatchWithFiles(...filePaths) {
      const diffs = filePaths
        .map(
          p => `diff --git a/${p} b/${p}
new file mode 100644
index 0000000..aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa4
--- /dev/null
+++ b/${p}
@@ -0,0 +1 @@
+content
`
        )
        .join("\n");
      return `From aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa Mon Sep 17 00:00:00 2001
From: Test Author <test@example.com>
Date: Mon, 1 Jan 2024 00:00:00 +0000
Subject: [PATCH] Test commit

${diffs}
--
2.34.1
`;
    }

    it("should ignore files matching excluded-files patterns (not blocked by allowed-files)", async () => {
      // excluded-files are excluded at patch generation time via git :(exclude) pathspecs.
      // Simulate post-generation: the patch already contains only the non-ignored file.
      const patchPath = createPatchFile("should-ignore-files-matching-excluded-files-patterns-not-blo", createPatchWithFiles("src/index.js"));
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({
        excluded_files: ["auto-generated/**"],
        allowed_files: ["src/**"],
      });
      const result = await handler({ branch: "should-ignore-files-matching-excluded-files-patterns-not-blo" }, {});

      expect(result.error || "").not.toContain("outside the allowed-files list");
    });

    it("should still block non-ignored files that violate the allowed-files list", async () => {
      const patchPath = createPatchFile("should-still-block-non-ignored-files-that-violate-the-allowe", createPatchWithFiles("src/index.js", "other/file.txt"));

      const module = await loadModule();
      const handler = await module.main({
        excluded_files: ["auto-generated/**"],
        allowed_files: ["src/**"],
      });
      const result = await handler({ branch: "should-still-block-non-ignored-files-that-violate-the-allowe" }, {});

      expect(result.success).toBe(false);
      expect(result.skipped).toBe(true);
      expect(result.reasonCode).toBe("POLICY_FILE_PROTECTION_DENIED");
      expect(result.error).toContain("outside the allowed-files list");
      expect(result.error).toContain("other/file.txt");
      expect(result.error).not.toContain("src/index.js");
    });

    it("should ignore files matching excluded-files patterns (not blocked by protected-files)", async () => {
      // excluded-files are excluded at patch generation time via git :(exclude) pathspecs.
      // Simulate post-generation: the patch already contains only the non-ignored file.
      const patchPath = createPatchFile("should-ignore-files-matching-excluded-files-patterns-not-blo", createPatchWithFiles("src/index.js"));
      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const module = await loadModule();
      const handler = await module.main({
        excluded_files: ["package.json"],
        protected_files: ["package.json"],
        protected_files_policy: "blocked",
      });
      const result = await handler({ branch: "should-ignore-files-matching-excluded-files-patterns-not-blo" }, {});

      expect(result.error || "").not.toContain("protected files");
    });

    it("should allow when all patch files are ignored (even with allowed-files set)", async () => {
      // excluded-files are excluded at patch generation time via git :(exclude) pathspecs.
      // Simulate post-generation: all files were excluded so no patch file is produced.
      const nonexistentPath = canonicalPatchPath("should-allow-when-all-patch-files-are-ignored-even-with-allo");

      const module = await loadModule();
      const handler = await module.main({
        excluded_files: ["dist/**"],
        allowed_files: ["src/**"],
      });
      const result = await handler({ branch: "should-allow-when-all-patch-files-are-ignored-even-with-allo" }, {});

      // No patch → treated as no changes, not an allowlist violation
      expect(result.error || "").not.toContain("outside the allowed-files list");
    });
  });

  // ──────────────────────────────────────────────────────
  // Cross-Repo Checkout Scenarios
  // ──────────────────────────────────────────────────────

  describe("cross-repo checkout", () => {
    it("should return error when target repo differs from workflow repo and is not found in workspace", async () => {
      // GITHUB_REPOSITORY is set to "test-owner/test-repo" in beforeEach
      // Targeting "other-owner/other-repo" - different repo, not checked out
      mockGithub.rest.pulls.get = vi.fn().mockResolvedValue({
        data: {
          head: {
            ref: "feature-branch",
            repo: { full_name: "other-owner/other-repo", fork: false, owner: { login: "other-owner" } },
          },
          base: {
            repo: { full_name: "other-owner/other-repo", owner: { login: "other-owner" } },
          },
          title: "Cross-repo PR",
          labels: [],
        },
      });

      const patchPath = createPatchFile("should-return-error-when-target-repo-differs-from-workflow-r");
      const module = await loadModule();
      const handler = await module.main({ "target-repo": "other-owner/other-repo" });

      const result = await handler({ pull_request_number: 42, branch: "should-return-error-when-target-repo-differs-from-workflow-r" }, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("other-owner/other-repo");
      expect(result.error).toContain("not found in workspace");
    });

    it("should pass cwd to git commands when target repo is checked out in a subdirectory", async () => {
      // Create a subdirectory checkout with a remote that matches "other-owner/other-repo"
      const subRepoDir = path.join(tempDir, "other-repo");
      fs.mkdirSync(subRepoDir, { recursive: true });
      const { execSync } = await import("child_process");
      execSync("git init -b main", { cwd: subRepoDir, stdio: "pipe" });
      execSync("git config user.email 'test@example.com'", { cwd: subRepoDir, stdio: "pipe" });
      execSync("git config user.name 'Test User'", { cwd: subRepoDir, stdio: "pipe" });
      execSync("git remote add origin https://github.com/other-owner/other-repo.git", { cwd: subRepoDir, stdio: "pipe" });

      // Set workspace to tempDir so findRepoCheckout scans it
      process.env.GITHUB_WORKSPACE = tempDir;

      mockGithub.rest.pulls.get = vi.fn().mockResolvedValue({
        data: {
          head: {
            ref: "feature-branch",
            repo: { full_name: "other-owner/other-repo", fork: false, owner: { login: "other-owner" } },
          },
          base: {
            repo: { full_name: "other-owner/other-repo", owner: { login: "other-owner" } },
          },
          title: "Cross-repo PR",
          labels: [],
        },
      });
      mockGithub.rest.repos.get = vi.fn().mockResolvedValue({ data: { default_branch: "main" } });
      mockGithub.rest.repos.getBranch = vi.fn().mockResolvedValue({ data: { protected: false } });

      mockExec.getExecOutput.mockResolvedValue({ exitCode: 0, stdout: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n", stderr: "" });

      const patchPath = createPatchFile("main");
      const module = await loadModule();
      const handler = await module.main({ "target-repo": "other-owner/other-repo" });

      await handler({ pull_request_number: 42, branch: "main" }, {});

      // Verify git ls-remote was called with cwd pointing at the subdirectory
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining(`Found checkout for other-owner/other-repo at: ${subRepoDir}`));

      // Verify at least one exec call received cwd pointing at the subdirectory
      const allExecCalls = [...mockExec.exec.mock.calls, ...mockExec.getExecOutput.mock.calls];
      const cwdCalls = allExecCalls.filter(call => {
        const opts = call.find(arg => arg && typeof arg === "object" && !Array.isArray(arg) && "cwd" in arg);
        return opts && opts.cwd === subRepoDir;
      });
      expect(cwdCalls.length).toBeGreaterThan(0);
    });
  });
});

// ──────────────────────────────────────────────────────
// Integration Test Recommendations
// ──────────────────────────────────────────────────────

/**
 * INTEGRATION TEST RECOMMENDATIONS
 *
 * The following scenarios require integration testing with real Git repositories.
 * These tests should be added to a separate file (e.g., push_to_pull_request_branch.integration.test.cjs)
 * and run in a CI environment with actual Git operations.
 *
 * 1. CONCURRENT PUSH SCENARIOS:
 *    - Create a test repo with a PR branch
 *    - Push a commit to the PR branch from another process
 *    - Attempt to push from the handler
 *    - Verify proper error handling for non-fast-forward rejection
 *
 * 2. FORCE-PUSH DETECTION:
 *    - Create a test repo with a PR branch
 *    - Force-push to rewrite the branch history
 *    - Attempt to apply a patch based on old history
 *    - Verify proper error message about force-push
 *
 * 3. BASE BRANCH UPDATES:
 *    - Create a test repo with a PR branch
 *    - Push commits to the base branch
 *    - Verify that pushing to PR branch still works
 *    - (Note: This should work as PR branch is independent)
 *
 * 4. MERGE CONFLICT SCENARIOS:
 *    - Create a test repo with conflicting changes
 *    - Attempt to apply a patch that conflicts
 *    - Verify clear error message about merge conflict
 *
 * 5. FORK PR EARLY FAILURE:
 *    - Create a fork repository (or simulate fork context)
 *    - Verify early failure before attempting push
 *    - Verify clear error message about fork permissions
 *
 * TEST SETUP RECOMMENDATIONS:
 * - Use GitHub API to create test repositories
 * - Use git commands to set up test scenarios
 * - Clean up test repos after each test
 * - Run these tests on a schedule, not on every commit
 */
