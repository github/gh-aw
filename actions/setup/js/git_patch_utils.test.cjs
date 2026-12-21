/**
 * Tests for git_patch_utils.cjs
 *
 * Pure helpers (sanitize, path, pathspec) are tested as simple unit tests.
 * `computeIncrementalDiffSize` is tested against a REAL local git repository
 * created in a temp directory, so it exercises `git diff --output=<file>`,
 * the O(1) stat-based size measurement, and temp-file cleanup end-to-end.
 *
 * These tests require `git` to be installed on the runner.
 */

import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import os from "os";
import path from "path";
import { randomBytes } from "crypto";
import { spawnSync } from "child_process";
import { execLocalGitSync } from "./git_helpers.cjs";

import {
  sanitizeForFilename,
  sanitizeBranchNameForPatch,
  sanitizeRepoSlugForPatch,
  getPatchPathForBranch,
  getPatchPathForBranchInRepo,
  transportWritePath,
  buildExcludePathspecs,
  computeIncrementalDiffSize,
  getPatchDiffSizeBytes,
  getStagedPatchDiffSizeBytes,
  isAncestorCommit,
  isPartialClone,
  describeGitFailure,
} from "./git_patch_utils.cjs";

// computeIncrementalDiffSize delegates to execGitSync from git_helpers.cjs,
// which calls the GitHub Actions `core.debug` / `core.error` globals. Stub
// them so this test suite can run outside of a workflow runner.
global.core = {
  debug: vi.fn(),
  error: vi.fn(),
  info: vi.fn(),
  warning: vi.fn(),
};

describe("transportWritePath", () => {
  afterEach(() => vi.unstubAllEnvs());

  it("keeps claim-scoped producer and cleanup paths in the exchange", () => {
    vi.stubEnv("GH_AW_PR_TRANSPORT_EXCHANGE", "1");
    const relative = `claims/${"a".repeat(64)}/aw-test.patch`;
    expect(transportWritePath(`/tmp/gh-aw/${relative}`)).toBe(`/tmp/gh-aw-safeoutputs-exchange/${relative}`);
    expect(transportWritePath("/tmp/gh-aw-other/aw-test.patch")).toBe("/tmp/gh-aw-other/aw-test.patch");
  });
});

function execGit(args, options = {}) {
  const result = spawnSync("git", args, { encoding: "utf8", ...options });
  if (result.error) throw result.error;
  if (result.status !== 0 && !options.allowFailure) {
    throw new Error(`git ${args.join(" ")} failed: ${result.stderr}`);
  }
  return result;
}

function createTestRepo() {
  const repoDir = fs.mkdtempSync(path.join(os.tmpdir(), "git-patch-utils-"));
  execGit(["init", "-q"], { cwd: repoDir });
  execGit(["config", "user.name", "Test"], { cwd: repoDir });
  execGit(["config", "user.email", "test@example.com"], { cwd: repoDir });
  execGit(["config", "commit.gpgsign", "false"], { cwd: repoDir });
  fs.writeFileSync(path.join(repoDir, "README.md"), "# Test\n");
  execGit(["add", "."], { cwd: repoDir });
  execGit(["commit", "-q", "-m", "Initial commit"], { cwd: repoDir });
  execGit(["branch", "-M", "main"], { cwd: repoDir });
  return repoDir;
}

function cleanupRepo(repoDir) {
  if (repoDir && fs.existsSync(repoDir)) {
    fs.rmSync(repoDir, { recursive: true, force: true });
  }
}

describe("git_patch_utils - pure helpers", () => {
  describe("sanitizeForFilename", () => {
    it("returns fallback when value is empty or nullish", () => {
      expect(sanitizeForFilename("", "fallback")).toBe("fallback");
      expect(sanitizeForFilename(null, "fallback")).toBe("fallback");
      expect(sanitizeForFilename(undefined, "fallback")).toBe("fallback");
    });

    it("replaces path separators and special characters with dashes", () => {
      expect(sanitizeForFilename("feat/foo", "x")).toBe("feat-foo");
      expect(sanitizeForFilename('a\\b:c*d?e"f<g>h|i', "x")).toBe("a-b-c-d-e-f-g-h-i");
    });

    it("collapses runs of dashes and trims leading/trailing dashes", () => {
      expect(sanitizeForFilename("--foo//bar--", "x")).toBe("foo-bar");
    });

    it("lowercases the result", () => {
      expect(sanitizeForFilename("Feature/Mixed-Case", "x")).toBe("feature-mixed-case");
    });
  });

  describe("sanitizeBranchNameForPatch / sanitizeRepoSlugForPatch", () => {
    it("uses 'unknown' fallback for empty branch names", () => {
      expect(sanitizeBranchNameForPatch("")).toBe("unknown");
    });
    it("uses empty fallback for empty repo slugs", () => {
      expect(sanitizeRepoSlugForPatch("")).toBe("");
    });
    it.each(["-", "---", " --- ", "///"])("rejects branch %s instead of deriving an empty transport filename", branch => {
      expect(() => sanitizeBranchNameForPatch(branch)).toThrow("Invalid branch name");
    });
    it("sanitizes owner/repo slugs", () => {
      expect(sanitizeRepoSlugForPatch("github/Gh-AW")).toBe("github-gh-aw");
    });
  });

  describe("getPatchPathForBranch / getPatchPathForBranchInRepo", () => {
    it("returns the /tmp/gh-aw path with the sanitized branch name", () => {
      expect(getPatchPathForBranch("feat/foo")).toBe("/tmp/gh-aw/aw-feat-foo.patch");
    });
    it("includes a sanitized repo slug for multi-repo scenarios", () => {
      expect(getPatchPathForBranchInRepo("feat/foo", "github/gh-aw")).toBe("/tmp/gh-aw/aw-github-gh-aw-feat-foo.patch");
    });

    it("uses an identifier-only, length-bounded name for invocation artifacts", () => {
      const id = "a".repeat(32);
      expect(getPatchPathForBranch("Fix/Foo", id)).toBe(`/tmp/gh-aw/aw-${id}.patch`);
      expect(getPatchPathForBranch("fix-foo", id)).toBe(getPatchPathForBranch("Fix/Foo", id));
      expect(getPatchPathForBranchInRepo("branch", "github/gh-aw", id)).toBe(`/tmp/gh-aw/aw-github-gh-aw-${id}.patch`);
      const longPath = getPatchPathForBranchInRepo("b".repeat(250), `${"o".repeat(100)}/${"r".repeat(100)}`, id);
      expect(longPath.split("/").pop().length).toBeLessThan(120);
      expect(() => getPatchPathForBranch("branch", "../x")).toThrow("Invalid transport artifact identifier");
    });
  });

  describe("buildExcludePathspecs", () => {
    it("returns [] for undefined/null/empty inputs", () => {
      expect(buildExcludePathspecs(undefined)).toEqual([]);
      expect(buildExcludePathspecs(null)).toEqual([]);
      expect(buildExcludePathspecs([])).toEqual([]);
    });

    it("produces [--, :(exclude)<pat>, ...] for non-empty inputs", () => {
      expect(buildExcludePathspecs(["*.lock", "dist/**"])).toEqual(["--", ":(exclude)*.lock", ":(exclude)dist/**"]);
    });

    it("excludes direct children of a whole **/ segment, as allowed-files and excluded-files matching does", () => {
      const repo = fs.mkdtempSync(path.join(os.tmpdir(), "exclude-pathspecs-"));
      try {
        const git = (/** @type {string[]} */ ...args) => {
          const result = spawnSync("git", args, { cwd: repo, encoding: "utf8" });
          if (result.status !== 0) throw new Error(result.stderr);
          return result.stdout;
        };
        git("init", "-q");
        const files = ["output.lock", "pkg/output.lock", "pkg/deep/output.lock", "src/output.lock", "src/a/output.lock", "src/a/b/output.lock", "src/keep.txt", "keep.txt"];
        for (const file of files) {
          fs.mkdirSync(path.dirname(path.join(repo, file)), { recursive: true });
          fs.writeFileSync(path.join(repo, file), file);
        }
        git("add", "-A");
        const included = git("ls-files", ...buildExcludePathspecs(["**/*.lock"]))
          .split("\n")
          .filter(Boolean)
          .sort();
        expect(included).toEqual(["keep.txt", "src/keep.txt"]);
        const scoped = git("ls-files", ...buildExcludePathspecs(["src/**/*.lock"]))
          .split("\n")
          .filter(Boolean)
          .sort();
        expect(scoped).toEqual(["keep.txt", "output.lock", "pkg/deep/output.lock", "pkg/output.lock", "src/keep.txt"]);
      } finally {
        fs.rmSync(repo, { recursive: true, force: true });
      }
    });

    it("ignores non-array inputs (returns [])", () => {
      // @ts-expect-error - exercising runtime guard
      expect(buildExcludePathspecs("not-an-array")).toEqual([]);
    });
  });
});

describe("git_patch_utils.computeIncrementalDiffSize - real git repo", () => {
  let repoDir;

  beforeEach(() => {
    repoDir = createTestRepo();
  });

  afterEach(() => {
    cleanupRepo(repoDir);
  });

  it("returns a positive size that matches the actual diff bytes for a single-file change", () => {
    const baseSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    const body = "line\n".repeat(200); // deterministic content
    fs.writeFileSync(path.join(repoDir, "file.txt"), body);
    execGit(["add", "."], { cwd: repoDir });
    execGit(["commit", "-q", "-m", "add file"], { cwd: repoDir });
    const headSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();

    const tmpPath = path.join(repoDir, ".diffsize.tmp");
    const size = computeIncrementalDiffSize({
      baseRef: baseSha,
      headRef: headSha,
      cwd: repoDir,
      tmpPath,
    });

    // Cross-check against `git diff` run independently.
    const expected = Buffer.byteLength(execGit(["diff", "--binary", `${baseSha}..${headSha}`], { cwd: repoDir }).stdout, "utf8");

    expect(size).toBe(expected);
    expect(size).toBeGreaterThan(body.length - 50); // at minimum ~the file contents
  });

  it("always cleans up the temp file, even on success", () => {
    const baseSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    fs.writeFileSync(path.join(repoDir, "b.txt"), "hello\n");
    execGit(["add", "."], { cwd: repoDir });
    execGit(["commit", "-q", "-m", "add b"], { cwd: repoDir });
    const headSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();

    const tmpPath = path.join(repoDir, ".diffsize.tmp");
    computeIncrementalDiffSize({ baseRef: baseSha, headRef: headSha, cwd: repoDir, tmpPath });

    expect(fs.existsSync(tmpPath)).toBe(false);
  });

  it("returns 0 when the two refs are identical (empty net diff)", () => {
    const sha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    const tmpPath = path.join(repoDir, ".diffsize.tmp");
    const size = computeIncrementalDiffSize({ baseRef: sha, headRef: sha, cwd: repoDir, tmpPath });
    expect(size).toBe(0);
    expect(fs.existsSync(tmpPath)).toBe(false);
  });

  it("honors excludedFiles pathspecs (excluded content does not contribute to diff size)", () => {
    const baseSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    // Two files: one kept, one excluded. The excluded file is much larger.
    fs.writeFileSync(path.join(repoDir, "keep.txt"), "keep\n");
    fs.writeFileSync(path.join(repoDir, "big.lock"), "x".repeat(20 * 1024));
    execGit(["add", "."], { cwd: repoDir });
    execGit(["commit", "-q", "-m", "add both"], { cwd: repoDir });
    const headSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();

    const tmpPath = path.join(repoDir, ".diffsize.tmp");
    const sizeWithExclude = computeIncrementalDiffSize({
      baseRef: baseSha,
      headRef: headSha,
      cwd: repoDir,
      tmpPath,
      excludedFiles: ["*.lock"],
    });
    const sizeNoExclude = computeIncrementalDiffSize({
      baseRef: baseSha,
      headRef: headSha,
      cwd: repoDir,
      tmpPath,
    });

    expect(sizeWithExclude).toBeGreaterThan(0);
    expect(sizeNoExclude).toBeGreaterThan(sizeWithExclude);
    // The excluded 20 KB lock file should account for the majority of the delta.
    expect(sizeNoExclude - sizeWithExclude).toBeGreaterThan(10 * 1024);
  });

  it("returns null for an invalid baseRef (and still cleans up)", () => {
    const tmpPath = path.join(repoDir, ".diffsize.tmp");
    const size = computeIncrementalDiffSize({
      baseRef: "does-not-exist-ref",
      headRef: "HEAD",
      cwd: repoDir,
      tmpPath,
    });
    expect(size).toBeNull();
    expect(fs.existsSync(tmpPath)).toBe(false);
  });

  it("returns null when required arguments are missing", () => {
    expect(computeIncrementalDiffSize({ baseRef: "", headRef: "HEAD", cwd: "/tmp", tmpPath: "/tmp/x" })).toBeNull();
    expect(computeIncrementalDiffSize({ baseRef: "HEAD", headRef: "", cwd: "/tmp", tmpPath: "/tmp/x" })).toBeNull();
    expect(computeIncrementalDiffSize({ baseRef: "HEAD", headRef: "HEAD", cwd: "", tmpPath: "/tmp/x" })).toBeNull();
    expect(computeIncrementalDiffSize({ baseRef: "HEAD", headRef: "HEAD", cwd: "/tmp", tmpPath: "" })).toBeNull();
  });
});

describe("getPatchDiffSizeBytes", () => {
  it("returns 0 for an empty diff", () => {
    expect(getPatchDiffSizeBytes("")).toBe(0);
  });

  it("counts only addition bytes for a new file (first push)", () => {
    const diff = ["diff --git a/history.jsonl b/history.jsonl", "new file mode 100644", "index 0000000..abc1234", "--- /dev/null", "+++ b/history.jsonl", "@@ -0,0 +1,2 @@", '+{"event":"a"}', '+{"event":"b"}'].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    // Both lines are additions with no deletions → net = additions
    const expected = Buffer.byteLength('+{"event":"a"}\n', "utf8") + Buffer.byteLength('+{"event":"b"}\n', "utf8");
    expect(result).toBe(expected);
  });

  it("returns a small net value when a file is appended (not rewritten)", () => {
    // Simulates appending one new line to an existing JSONL file
    const diff = ["diff --git a/history.jsonl b/history.jsonl", "index abc1234..def5678 100644", "--- a/history.jsonl", "+++ b/history.jsonl", "@@ -1,2 +1,3 @@", ' {"event":"a"}', ' {"event":"b"}', '+{"event":"c"}'].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    // Only the added line contributes; no deletions
    const expected = Buffer.byteLength('+{"event":"c"}\n', "utf8");
    expect(result).toBe(expected);
  });

  it("returns near-zero for a complete rewrite with the same size (the key bug fix)", () => {
    // Simulates a JSON object completely regenerated with equivalent size.
    // Previously getAddedPatchSizeBytesFromDiff would return the full new-file
    // size ("entire source code size").  getPatchDiffSizeBytes returns the net
    // change (additions − deletions), which is ≈ 0 for same-size rewrites.
    const oldLine = '{"key":"old_value_aaaa"}';
    const newLine = '{"key":"new_value_bbbb"}';
    const diff = ["diff --git a/state.json b/state.json", "index abc1234..def5678 100644", "--- a/state.json", "+++ b/state.json", "@@ -1 +1 @@", `-${oldLine}`, `+${newLine}`].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    const additionBytes = Buffer.byteLength(`+${newLine}\n`, "utf8");
    const deletionBytes = Buffer.byteLength(`-${oldLine}\n`, "utf8");
    // Both lines have the same length, so net ≈ 0
    expect(result).toBe(Math.max(0, additionBytes - deletionBytes));
    // Explicitly: this should NOT equal the full new-file size
    expect(result).toBeLessThan(additionBytes);
  });

  it("returns 0 when deletions exceed additions (content shrinks)", () => {
    const diff = [
      "diff --git a/state.json b/state.json",
      "index abc1234..def5678 100644",
      "--- a/state.json",
      "+++ b/state.json",
      "@@ -1,3 +1,1 @@",
      '-{"key":"value_one"}',
      '-{"key":"value_two"}',
      '-{"key":"value_three"}',
      '+{"key":"v"}',
    ].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    // Deletions > additions → clamped to 0
    expect(result).toBe(0);
  });

  it("handles multiple files in one diff", () => {
    const diff = [
      "diff --git a/a.json b/a.json",
      "index 0000000..abc1234 100644",
      "--- /dev/null",
      "+++ b/a.json",
      "@@ -0,0 +1 @@",
      '+{"a":1}',
      "diff --git a/b.json b/b.json",
      "index 0000000..def5678 100644",
      "--- /dev/null",
      "+++ b/b.json",
      "@@ -0,0 +1 @@",
      '+{"b":2}',
    ].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    const expected = Buffer.byteLength('+{"a":1}\n', "utf8") + Buffer.byteLength('+{"b":2}\n', "utf8");
    expect(result).toBe(expected);
  });

  it("does not let deletions in one file mask additions in another file (per-file clamping)", () => {
    // File A: pure addition of new content
    // File B: pure deletion of similar-sized content
    // Global net ≈ 0 would be wrong — the added content must still count toward the limit
    const addLine = '+{"new_key":"aaaaaaaaaaaaaaaaaaa"}';
    const delLine = '-{"old_key":"bbbbbbbbbbbbbbbbbbb"}';
    const diff = [
      "diff --git a/new_file.json b/new_file.json",
      "index 0000000..abc1234 100644",
      "--- /dev/null",
      "+++ b/new_file.json",
      "@@ -0,0 +1 @@",
      addLine,
      "diff --git a/old_file.json b/old_file.json",
      "index def5678..0000000 100644",
      "--- a/old_file.json",
      "+++ /dev/null",
      "@@ -1 +0,0 @@",
      delLine,
    ].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    const addBytes = Buffer.byteLength(addLine + "\n", "utf8");
    // File A contributes its addBytes; File B contributes max(0, 0 - delBytes) = 0
    // Total must equal addBytes, not near-zero
    expect(result).toBe(addBytes);
  });

  it("does not count +++ file header lines (they appear before any @@ hunk)", () => {
    const diff = [
      "diff --git a/file.json b/file.json",
      "index 0000000..abc1234 100644",
      "--- /dev/null",
      "+++ b/file.json",
      // No @@ yet — the +++ line above must NOT be counted
      "@@ -0,0 +1 @@",
      '+{"x":1}',
    ].join("\n");
    const result = getPatchDiffSizeBytes(diff);
    const expected = Buffer.byteLength('+{"x":1}\n', "utf8");
    expect(result).toBe(expected);
  });
});

describe("getStagedPatchDiffSizeBytes", () => {
  it("calls git diff --cached and returns net patch diff size", () => {
    const repoDir = createTestRepo();
    try {
      fs.writeFileSync(path.join(repoDir, "data.json"), '{"old":1}\n');
      execGit(["add", "data.json"], { cwd: repoDir });
      execGit(["commit", "-qm", "base"], { cwd: repoDir });
      fs.writeFileSync(path.join(repoDir, "data.json"), '{"new":1}\n{"extra":2}\n');
      execGit(["add", "data.json"], { cwd: repoDir });
      const calls = [];
      const execGitSyncFn = (args, opts) => {
        calls.push(args);
        return execGit(args, { cwd: opts.cwd }).stdout;
      };

      const additions = Buffer.byteLength('+{"new":1}\n') + Buffer.byteLength('+{"extra":2}\n');
      const deletions = Buffer.byteLength('-{"old":1}\n');
      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir })).toBe(Math.max(0, additions - deletions));
      expect(calls.some(args => args[0] === "diff" && args.includes("--cached"))).toBe(true);
    } finally {
      cleanupRepo(repoDir);
    }
  });

  it("passes the cwd option to execGitSyncFn", () => {
    const calls = /** @type {Array<{args: string[], opts: any}>} */ [];
    const execGitSyncFn = (/** @type {string[]} */ args, /** @type {any} */ opts) => {
      calls.push({ args, opts });
      return "";
    };

    getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: "/memory/dir" });
    expect(calls).toHaveLength(1);
    expect(calls[0].args).toEqual(["diff", "--cached", "--no-renames", "--no-abbrev", "--raw", "-z"]);
    expect(calls[0].opts.cwd).toBe("/memory/dir");
  });

  it("limits patch size to the supplied pathspecs", () => {
    const calls = /** @type {string[][]} */ [];
    const execGitSyncFn = (/** @type {string[]} */ args, /** @type {any} */ _opts) => {
      calls.push(args);
      return "";
    };

    getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: "/memory/dir", pathspecs: [":(literal)state.json"] });

    expect(calls).toEqual([["diff", "--cached", "--no-renames", "--no-abbrev", "--raw", "-z", "--", ":(literal)state.json"]]);
  });

  it("returns zero without running git when the pathspec list is empty", () => {
    const execGitSyncFn = vi.fn();

    expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: "/memory/dir", pathspecs: [] })).toBe(0);
    expect(execGitSyncFn).not.toHaveBeenCalled();
  });

  it("counts staged binary files containing NUL bytes against the size budget", () => {
    const repoDir = createTestRepo();
    try {
      const payload = Buffer.alloc(64 * 1024);
      for (let i = 0; i < payload.length; i++) payload[i] = (i * 2654435761) >>> 24;
      payload[0] = 0;
      fs.writeFileSync(path.join(repoDir, "blob.bin"), payload);
      execGit(["add", "blob.bin"], { cwd: repoDir });
      const execGitSyncFn = (/** @type {string[]} */ args, /** @type {any} */ opts) => execGit(args, { cwd: opts.cwd, maxBuffer: 16 * 1024 * 1024 }).stdout;

      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir })).toBeGreaterThanOrEqual(payload.length);
    } finally {
      cleanupRepo(repoDir);
    }
  });

  it("counts the resulting size of a large modified binary encoded as a small delta", () => {
    const repoDir = createTestRepo();
    try {
      const payload = Buffer.alloc(256 * 1024);
      for (let i = 0; i < payload.length; i++) payload[i] = (i * 2654435761) >>> 24;
      payload[0] = 0;
      fs.writeFileSync(path.join(repoDir, "blob.bin"), payload);
      execGit(["add", "blob.bin"], { cwd: repoDir });
      execGit(["commit", "-m", "add blob"], { cwd: repoDir });
      payload[1000] ^= 0xff;
      fs.writeFileSync(path.join(repoDir, "blob.bin"), payload);
      execGit(["add", "blob.bin"], { cwd: repoDir });
      const execGitSyncFn = (/** @type {string[]} */ args, /** @type {any} */ opts) => execGit(args, { cwd: opts.cwd, maxBuffer: 16 * 1024 * 1024 }).stdout;

      const diff = execGitSyncFn(["diff", "--cached", "--no-renames", "--binary"], { cwd: repoDir });
      const deltaMatch = diff.match(/^delta (\d+)$/m);
      expect(deltaMatch).not.toBeNull();
      expect(Number(deltaMatch?.[1])).toBeLessThan(1024);
      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir })).toBe(payload.length);
    } finally {
      cleanupRepo(repoDir);
    }
  });

  it("ignores forced text and binary diff attributes while preserving text accounting", () => {
    const repoDir = createTestRepo();
    try {
      fs.writeFileSync(path.join(repoDir, ".gitattributes"), "*.bin diff\n*.txt -diff\n");
      const binary = Buffer.alloc(20_000, 65);
      binary[0] = 0;
      binary[15_000] = 0;
      fs.writeFileSync(path.join(repoDir, "data.bin"), binary);
      fs.writeFileSync(path.join(repoDir, "data.txt"), "old\n");
      execGit(["add", "."], { cwd: repoDir });
      execGit(["commit", "-qm", "base"], { cwd: repoDir });
      binary[15_001] = 66;
      fs.writeFileSync(path.join(repoDir, "data.bin"), binary);
      fs.writeFileSync(path.join(repoDir, "data.txt"), "new\nextra\n");
      execGit(["add", "."], { cwd: repoDir });
      const execGitSyncFn = execLocalGitSync;

      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir })).toBe(binary.length + Buffer.byteLength("+extra\n"));
      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir, pathspecs: [":(literal)data.txt"] })).toBe(Buffer.byteLength("+extra\n"));
    } finally {
      cleanupRepo(repoDir);
    }
  });

  it("detects binary content beyond Git's initial probe and uses staged, not worktree, content", () => {
    const repoDir = createTestRepo();
    try {
      const binary = Buffer.alloc(20_000, 65);
      binary[15_000] = 0;
      fs.writeFileSync(path.join(repoDir, "data.bin"), binary);
      execGit(["add", "data.bin"], { cwd: repoDir });
      fs.writeFileSync(path.join(repoDir, "data.bin"), "not staged\n");
      const execGitSyncFn = (args, opts) => execGit(args, { cwd: opts.cwd }).stdout;

      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir })).toBe(binary.length);
    } finally {
      cleanupRepo(repoDir);
    }
  });

  it("does not buffer reverse patches or read deleted blobs", () => {
    const repoDir = createTestRepo();
    try {
      const binary = randomBytes(2 * 1024 * 1024);
      binary[0] = 0;
      fs.writeFileSync(path.join(repoDir, "large.bin"), binary);
      execGit(["add", "large.bin"], { cwd: repoDir });
      execGit(["commit", "-qm", "base"], { cwd: repoDir });
      execGit(["rm", "-q", "large.bin"], { cwd: repoDir });
      fs.writeFileSync(path.join(repoDir, "added.txt"), "added\n");
      execGit(["add", "added.txt"], { cwd: repoDir });
      const calls = [];
      const execGitSyncFn = (args, opts) => {
        calls.push(args);
        return execGit(args, { cwd: opts.cwd, maxBuffer: 128 * 1024 }).stdout;
      };

      expect(getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd: repoDir })).toBe(Buffer.byteLength("+added\n"));
      expect(calls.every(args => !args.includes("--binary"))).toBe(true);
    } finally {
      cleanupRepo(repoDir);
    }
  });

  it("propagates Git failures and rejects missing staged objects", () => {
    expect(() =>
      getStagedPatchDiffSizeBytes({
        execGitSyncFn: () => {
          throw new Error("git failed");
        },
      })
    ).toThrow("git failed");
    const repoDir = createTestRepo();
    try {
      const missing = "a".repeat(40);
      const raw = `:000000 100644 ${"0".repeat(40)} ${missing} A\0missing.bin\0`;
      expect(() => getStagedPatchDiffSizeBytes({ execGitSyncFn: () => raw, cwd: repoDir })).toThrow("Unable to inspect staged Git blobs");
      fs.writeFileSync(path.join(repoDir, "new.txt"), "new\n");
      execGit(["add", "new.txt"], { cwd: repoDir });
      const failTextDiff = (args, opts) => {
        if (args.includes("--text")) throw new Error("text diff failed");
        return execGit(args, { cwd: opts.cwd }).stdout;
      };
      expect(() => getStagedPatchDiffSizeBytes({ execGitSyncFn: failTextDiff, cwd: repoDir })).toThrow("text diff failed");
    } finally {
      cleanupRepo(repoDir);
    }
  });
});

describe("getPatchDiffSizeBytes binary handling", () => {
  it("fails closed when a binary file has no size information", () => {
    const diff = ["diff --git a/blob.bin b/blob.bin", "new file mode 100644", "index 0000000..abc1234", "Binary files /dev/null and b/blob.bin differ"].join("\n");
    expect(getPatchDiffSizeBytes(diff)).toBe(Infinity);
  });

  it("counts only the forward block of a GIT binary patch", () => {
    const diff = ["diff --git a/blob.bin b/blob.bin", "index abc..def 100644", "GIT binary patch", "literal 5000", "zcmeAS", "", "literal 10", "zcmeAS", ""].join("\n");
    expect(getPatchDiffSizeBytes(diff)).toBe(5000);
  });

  it("fails closed when a delta block cannot be decoded", () => {
    const diff = ["diff --git a/blob.bin b/blob.bin", "index abc..def 100644", "GIT binary patch", "delta 20", "zcmeAS", "", "delta 20", "zcmeAS", ""].join("\n");
    expect(getPatchDiffSizeBytes(diff)).toBe(Infinity);
  });
});

describe("isAncestorCommit", () => {
  /** @type {string} */
  let repoDir;

  beforeEach(() => {
    repoDir = createTestRepo();
  });

  afterEach(() => {
    cleanupRepo(repoDir);
  });

  it("returns true when ancestor commit is an ancestor of descendant", () => {
    const rootSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    fs.writeFileSync(path.join(repoDir, "file.txt"), "content\n");
    execGit(["add", "."], { cwd: repoDir });
    execGit(["commit", "-q", "-m", "Second commit"], { cwd: repoDir });
    const tipSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();

    expect(isAncestorCommit(rootSha, tipSha, repoDir)).toBe(true);
  });

  it("returns true when ancestor and descendant are identical", () => {
    const sha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    expect(isAncestorCommit(sha, sha, repoDir)).toBe(true);
  });

  it("returns false when ancestor commit is not an ancestor of descendant", () => {
    const rootSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    fs.writeFileSync(path.join(repoDir, "file.txt"), "content\n");
    execGit(["add", "."], { cwd: repoDir });
    execGit(["commit", "-q", "-m", "Second commit"], { cwd: repoDir });
    const tipSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();

    expect(isAncestorCommit(tipSha, rootSha, repoDir)).toBe(false);
  });

  it("returns false for an unknown revision instead of throwing", () => {
    const rootSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    expect(isAncestorCommit("deadbeefdeadbeefdeadbeefdeadbeefdeadbeef", rootSha, repoDir)).toBe(false);
  });
});

describe("isPartialClone", () => {
  /** @type {string} */
  let repoDir;

  beforeEach(() => {
    repoDir = createTestRepo();
  });

  afterEach(() => {
    cleanupRepo(repoDir);
  });

  it("returns false when remote.origin.promisor is not set", () => {
    expect(isPartialClone(repoDir)).toBe(false);
  });

  it("returns true when remote.origin.promisor is set to true", () => {
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    expect(isPartialClone(repoDir)).toBe(true);
  });

  it("returns false when remote.origin.promisor is set to false", () => {
    execGit(["config", "remote.origin.promisor", "false"], { cwd: repoDir });
    expect(isPartialClone(repoDir)).toBe(false);
  });
});

describe("describeGitFailure", () => {
  /** @type {string} */
  let repoDir;

  beforeEach(() => {
    repoDir = createTestRepo();
  });

  afterEach(() => {
    cleanupRepo(repoDir);
  });

  it("does not expose Git error details or credentials for a non-partial clone", () => {
    const message = "fatal: authentication failed with credential example-secret";
    const result = describeGitFailure(message, repoDir);
    expect(result).toContain("Git operation failed");
    expect(result).not.toContain("example-secret");
    expect(result).not.toContain("github.com");
  });

  it("does not expose unrelated Git error details on a partial clone", () => {
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    const message = "fatal: invalid option";
    const result = describeGitFailure(message, repoDir);
    expect(result).toContain("Git operation failed");
    expect(result).not.toContain(message);
  });

  it("appends safe partial-clone guidance without exposing the Git error", () => {
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    const message = "fatal: Invalid username or token: example-secret";
    const result = describeGitFailure(message, repoDir);
    expect(result).toContain("Git operation failed");
    expect(result).toContain("partial clone");
    expect(result).toContain("disables all Git transports");
    expect(result).not.toContain("example-secret");
    expect(result).not.toContain("github.com");
  });

  it("matches on 'promisor' in the message even without the exact auth wording", () => {
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    const message = "error: promisor remote fetch failed";
    const result = describeGitFailure(message, repoDir);
    expect(result).toContain("partial clone");
  });

  it("does not append partial-clone guidance for unrelated network errors", () => {
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    const message = "fatal: unable to access 'https://example.com/': Could not resolve host";
    const result = describeGitFailure(message, repoDir);
    expect(result).toContain("Git operation failed");
    expect(result).not.toContain("partial clone");
    expect(result).not.toContain("example.com");
  });

  it.each([
    "",
    "fatal: missing file 'README.md'",
    "fatal: unable to read config file '.git/config': Permission denied",
    "fatal: operation not allowed: Permission denied",
    "fatal: transport 'ext' not allowed",
    "fatal: pathspec 'missing' did not match any files",
    "fatal: invalid argument 'bad object'",
    "commit message: fatal: bad object deadbeef",
  ])("does not expose unrelated error details %j on a partial clone", message => {
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    const result = describeGitFailure(message, repoDir);
    expect(result).toContain("Git operation failed");
    if (message) expect(result).not.toContain(message);
  });

  it.each(["ERR_SYSTEM: fatal: unable to read " + "a".repeat(40), "fatal: could not read " + "b".repeat(64), "fatal: bad object HEAD", "fatal: missing blob object '" + "c".repeat(40) + "'"])(
    "preserves the diagnostic for object-resolution error %j",
    message => {
      execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
      expect(describeGitFailure(message, repoDir)).toContain("partial clone");
    }
  );

  it.each(["diff", "format-patch", "bundle"])("diagnoses a real offline %s failure without invoking the promisor remote", command => {
    const baseSha = execGit(["rev-parse", "HEAD"], { cwd: repoDir }).stdout.trim();
    fs.writeFileSync(path.join(repoDir, "file.txt"), "new content\n");
    execGit(["add", "file.txt"], { cwd: repoDir });
    execGit(["commit", "-q", "-m", "Add file"], { cwd: repoDir });
    const blobSha = execGit(["rev-parse", "HEAD:file.txt"], { cwd: repoDir }).stdout.trim();
    fs.unlinkSync(path.join(repoDir, ".git", "objects", blobSha.slice(0, 2), blobSha.slice(2)));

    const marker = path.join(repoDir, "remote-invoked");
    const helper = path.join(repoDir, "promisor-helper");
    fs.writeFileSync(helper, `#!/bin/sh\nprintf attempted > "${marker}"\nexit 1\n`, { mode: 0o755 });
    execGit(["remote", "add", "origin", `ext::${helper}`], { cwd: repoDir });
    execGit(["config", "remote.origin.promisor", "true"], { cwd: repoDir });
    execGit(["config", "protocol.ext.allow", "always"], { cwd: repoDir });

    const range = `${baseSha}..HEAD`;
    const args = command === "bundle" ? ["bundle", "create", path.join(repoDir, "output.bundle"), range] : [command, "--binary", range];
    let message;
    try {
      execLocalGitSync(args, { cwd: repoDir, suppressLogs: true, env: { GIT_ALLOW_PROTOCOL: "ext", GIT_NO_LAZY_FETCH: "0" } });
    } catch (error) {
      message = error.message;
    }
    expect(message).toBeDefined();
    expect(fs.existsSync(marker)).toBe(false);
    expect(describeGitFailure(message, repoDir)).toContain("partial clone");
    expect(describeGitFailure(message, repoDir)).toContain("disables all Git transports");
  });
});
