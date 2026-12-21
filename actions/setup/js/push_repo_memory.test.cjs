import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import { execFileSync, execSync, spawnSync } from "child_process";
import fs from "fs";
import os from "os";
import path from "path";
import { createRequire } from "node:module";
import vm from "node:vm";
import { globPatternToRegex } from "./glob_pattern_helpers.cjs";
import {
  applyTemporaryIdSubstitutions,
  configureRepoMemoryMergePolicy,
  getCustomValidationFailureDetail,
  isDeterministicPushValidationError,
  isUntrustedLedgerArtifact,
  main,
  pushRepoMemoryChangesWithRetry,
  redactFailureSummary,
  setPushRepoMemoryFailure,
} from "./push_repo_memory.cjs";

const mockCore = { info: vi.fn(), setFailed: vi.fn() };
global.core = mockCore;

describe("push_repo_memory.cjs - nested memory persistence", () => {
  it.each([
    ["saved", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", true],
    ["unchanged", undefined, false],
    ["unchanged", undefined, true],
    ["skipped", new Error("ERR_VALIDATION: rejected"), true],
  ])("reports %s for nested files (push commit: %s, changed: %s)", async (status, pushedCommit, changed) => {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-nested-"));
    const artifactDir = path.join(tempDir, "artifact");
    const workspaceDir = path.join(tempDir, "workspace");
    const core = { info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn() };
    const pushSignedCommits = pushedCommit instanceof Error ? vi.fn().mockRejectedValue(pushedCommit) : vi.fn().mockResolvedValue(pushedCommit);
    const execGitSync = vi.fn(args => {
      if (args[0] === "status") return changed ? "?? archive/deep/history.jsonl\n?? state.json\n" : "";
      if (args[0] === "rev-parse") return "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n";
      return "";
    });
    const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
    const require = createRequire(import.meta.url);
    const module = { exports: {} };
    const mocks = {
      "./git_helpers.cjs": { execGitSync },
      "./git_patch_utils.cjs": { getStagedPatchDiffSizeBytes: () => 100 },
      "./git_auth_helpers.cjs": { getGitAuthEnv: () => ({}) },
      "./push_signed_commits.cjs": { pushSignedCommits },
    };

    try {
      fs.mkdirSync(path.join(artifactDir, "archive", "deep"), { recursive: true });
      fs.mkdirSync(workspaceDir);
      fs.writeFileSync(path.join(artifactDir, "archive", "deep", "history.jsonl"), '{"id":1}\n');
      fs.writeFileSync(path.join(artifactDir, "state.json"), "{}");
      fs.writeFileSync(path.join(artifactDir, "archive", "ignored.md"), "ignored");
      fs.writeFileSync(path.join(artifactDir, "archive", "ignored.bin"), "ignored");

      vm.runInNewContext(fs.readFileSync(scriptPath, "utf8"), {
        require: id => mocks[id] || require(id),
        module,
        core,
        context: { repo: { owner: "owner", repo: "repo" } },
        github: {},
        exec: {},
        process: {
          env: {
            ARTIFACT_DIR: artifactDir,
            GITHUB_WORKSPACE: workspaceDir,
            MEMORY_ID: "test",
            TARGET_REPO: "owner/repo",
            BRANCH_NAME: "memory/test",
            GH_TOKEN: "test-token",
            FILE_GLOB_FILTER: "*.json **/*.jsonl",
            ALLOWED_EXTENSIONS: '[".json", ".jsonl", ".md"]',
          },
        },
      });

      await module.exports.main();

      if (pushedCommit instanceof Error) expect(core.setFailed).toHaveBeenCalledOnce();
      else expect(core.setFailed).not.toHaveBeenCalled();
      expect(fs.readFileSync(path.join(workspaceDir, "archive", "deep", "history.jsonl"), "utf8")).toBe('{"id":1}\n');
      expect(fs.existsSync(path.join(workspaceDir, "state.json"))).toBe(true);
      expect(fs.existsSync(path.join(workspaceDir, "archive", "ignored.md"))).toBe(false);
      if (changed) {
        expect(execGitSync).toHaveBeenCalledWith(["add", "--sparse", "--", ":(literal)archive/deep/history.jsonl", ":(literal)state.json"], { stdio: "inherit", cwd: workspaceDir });
        expect(pushSignedCommits).toHaveBeenCalledOnce();
      } else {
        expect(pushSignedCommits).not.toHaveBeenCalled();
      }
      expect(core.setOutput).toHaveBeenLastCalledWith("save_status", status);
      if (status === "saved") {
        expect(core.setOutput).toHaveBeenCalledWith("save_branch", "memory/test");
        expect(core.setOutput).toHaveBeenCalledWith("save_commit", pushedCommit);
        expect(pushedCommit).not.toBe("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa");
      } else {
        expect(core.setOutput).not.toHaveBeenCalledWith("save_branch", expect.anything());
        expect(core.setOutput).not.toHaveBeenCalledWith("save_commit", expect.anything());
      }
      if (pushedCommit === undefined) expect(core.setOutput).not.toHaveBeenCalledWith("save_status", "saved");
      // The mocked fetch reports an existing branch, and this run has no recorded starting commit.
      expect(core.warning).toHaveBeenCalledTimes(2);
      expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("did not record the commit it started from"));
      expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("archive/ignored.md (no pattern matched)"));
      expect(core.warning).toHaveBeenCalledWith(expect.stringContaining('archive/ignored.bin (disallowed extension ".bin")'));
    } finally {
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
  });

  it("handles validation errors when core.setOutput is unavailable", async () => {
    const previousCore = global.core;
    const previousMaxFileSize = process.env.MAX_FILE_SIZE;
    const coreWithoutSetOutput = { info: vi.fn(), setFailed: vi.fn() };
    global.core = coreWithoutSetOutput;
    process.env.MAX_FILE_SIZE = "0";

    try {
      await main();
      expect(coreWithoutSetOutput.setFailed).toHaveBeenCalledWith("Memory size, count, patch size, and validation timeout limits must be positive integers");
    } finally {
      if (previousMaxFileSize === undefined) delete process.env.MAX_FILE_SIZE;
      else process.env.MAX_FILE_SIZE = previousMaxFileSize;
      global.core = previousCore;
    }
  });
});

describe("push_repo_memory.cjs - trusted daily AIC ledger persistence", () => {
  it.each(
    [
      {
        name: "root-only glob",
        fileGlobFilter: "*.jsonl",
        allowedExtensions: '[".json", ".jsonl"]',
        expectedAgentFiles: ["agent.jsonl"],
        coveragePassesFilters: false,
        usagePassesFilters: false,
      },
      {
        name: "JSONL-only extension",
        fileGlobFilter: "",
        allowedExtensions: '[".jsonl"]',
        expectedAgentFiles: ["agent.jsonl", "nested/agent.jsonl"],
        coveragePassesFilters: false,
        usagePassesFilters: true,
      },
      {
        name: "JSON-only extension",
        fileGlobFilter: "",
        allowedExtensions: '[".json"]',
        expectedAgentFiles: ["agent.json"],
        coveragePassesFilters: true,
        usagePassesFilters: false,
      },
      {
        name: "JSON-only recursive glob",
        fileGlobFilter: "**/*.json",
        allowedExtensions: '[".json", ".jsonl"]',
        expectedAgentFiles: ["agent.json"],
        coveragePassesFilters: true,
        usagePassesFilters: false,
      },
    ].flatMap(testCase => [undefined, "false", "true"].map(trustedWriter => ({ ...testCase, trustedWriter })))
  )("applies $name with trusted writer=$trustedWriter", async ({ fileGlobFilter, allowedExtensions, expectedAgentFiles, coveragePassesFilters, usagePassesFilters, trustedWriter }) => {
    const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-daily-aic-"));
    const artifactDir = path.join(tempDir, "artifact");
    const usageDir = path.join(tempDir, "usage");
    const workspaceDir = path.join(tempDir, "workspace");
    const now = Date.parse("2026-09-23T13:02:21.000Z");
    const repository = "owner/repo";
    const workflowId = "daily-metrics";
    const runId = "42";
    const core = { info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn() };
    const pushSignedCommits = vi.fn().mockResolvedValue(undefined);
    const require = createRequire(import.meta.url);
    const { appendCurrentRunLedgerEntry, readLedgerCoverageStart, readLedgerEntries } = require("./daily_aic_repo_memory_ledger.cjs");
    const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
    const module = { exports: {} };
    const acceptedAgentFiles = expectedAgentFiles.map(file => `?? ${file}`).join("\n");
    const mocks = {
      "./git_helpers.cjs": {
        execGitSync: vi.fn(args => {
          if (args[0] === "status")
            return `?? daily-aic-ledger/2026-09-23.jsonl\n?? daily-aic-ledger/coverage-${require("crypto")
              .createHash("sha256")
              .update(JSON.stringify([repository, workflowId]))
              .digest("hex")}.json\n${acceptedAgentFiles}\n`;
          if (args[0] === "rev-parse") return "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\n";
          return "";
        }),
      },
      "./git_patch_utils.cjs": { getStagedPatchDiffSizeBytes: () => 100 },
      "./git_auth_helpers.cjs": { getGitAuthEnv: () => ({}) },
      "./push_signed_commits.cjs": { pushSignedCommits },
    };

    try {
      fs.mkdirSync(path.join(artifactDir, "nested"), { recursive: true });
      fs.mkdirSync(usageDir, { recursive: true });
      fs.mkdirSync(workspaceDir);
      fs.writeFileSync(path.join(artifactDir, "agent.json"), "{}");
      fs.writeFileSync(path.join(artifactDir, "agent.jsonl"), "{}\n");
      fs.writeFileSync(path.join(artifactDir, "nested", "agent.jsonl"), "{}\n");
      fs.writeFileSync(path.join(usageDir, "agent_usage.jsonl"), `${JSON.stringify({ aic: 7 })}\n`);

      vi.stubEnv("GITHUB_RUN_ID", runId);
      vi.stubEnv("GITHUB_REPOSITORY", repository);
      vi.stubEnv("GH_AW_WORKFLOW_ID", workflowId);
      appendCurrentRunLedgerEntry({ repoMemoryDir: artifactDir, usageRoot: usageDir, now });

      vm.runInNewContext(fs.readFileSync(scriptPath, "utf8"), {
        require: id => mocks[id] || require(id),
        module,
        core,
        context: { repo: { owner: "owner", repo: "repo" } },
        github: {},
        exec: {},
        process: {
          env: {
            ARTIFACT_DIR: artifactDir,
            GITHUB_WORKSPACE: workspaceDir,
            MEMORY_ID: "test",
            TARGET_REPO: "owner/repo",
            BRANCH_NAME: "memory/test",
            GH_TOKEN: "test-token",
            GITHUB_RUN_ID: runId,
            FILE_GLOB_FILTER: fileGlobFilter,
            ALLOWED_EXTENSIONS: allowedExtensions,
            GH_AW_DAILY_AIC_REPO_MEMORY_WRITER: trustedWriter,
          },
        },
      });

      await module.exports.main();

      const repoMemoryDir = workspaceDir;
      expect(core.setFailed).not.toHaveBeenCalled();
      expect(readLedgerEntries({ repoMemoryDir, repository, workflowId, now })).toMatchObject(trustedWriter === "true" || usagePassesFilters ? [{ run_id: 42, aic: 7 }] : []);
      expect(readLedgerCoverageStart({ repoMemoryDir, repository, workflowId, now })).toBe(trustedWriter === "true" || coveragePassesFilters ? now : null);
      expect(fs.existsSync(path.join(workspaceDir, "agent.json"))).toBe(expectedAgentFiles.includes("agent.json"));
      expect(fs.existsSync(path.join(workspaceDir, "agent.jsonl"))).toBe(expectedAgentFiles.includes("agent.jsonl"));
      expect(fs.existsSync(path.join(workspaceDir, "nested", "agent.jsonl"))).toBe(expectedAgentFiles.includes("nested/agent.jsonl"));
      expect(pushSignedCommits).toHaveBeenCalledOnce();
    } finally {
      vi.unstubAllEnvs();
      fs.rmSync(tempDir, { recursive: true, force: true });
    }
  });
});

describe("push_repo_memory.cjs - untrusted ledger artifacts", () => {
  it("ignores coverage files and artifacts that overwrite trusted shards", () => {
    const trusted = new Set(["00000000-0000-4000-8000-000000000000"]);
    expect(isUntrustedLedgerArtifact("ledger/coverage/claim.jsonl", trusted)).toBe(true);
    expect(isUntrustedLedgerArtifact("ledger/shards/00000000-0000-4000-8000-000000000000.jsonl", trusted)).toBe(true);
    expect(isUntrustedLedgerArtifact("ledger/shards/00000000-0000-4000-8000-000000000001.jsonl", trusted)).toBe(false);
    expect(isUntrustedLedgerArtifact("summary.json", trusted)).toBe(false);
  });
});

describe("push_repo_memory.cjs - validation failure details", () => {
  it("includes stdout and stderr diagnostics", () => {
    expect(getCustomValidationFailureDetail({ stdout: "generic-looking stdout", stderr: "domain schema failed" })).toBe("generic-looking stdout\ndomain schema failed");
  });

  it.each([
    ["GH_TOKEN", "gh-token-secret"],
    ["GITHUB_TOKEN", "github-token-secret"],
    ["GITHUB_APP_TOKEN", "github-app-token-secret"],
  ])("redacts %s from failure details", (environmentVariable, secret) => {
    const previousSecret = process.env[environmentVariable];
    process.env[environmentVariable] = secret;
    try {
      expect(redactFailureSummary(`Failure includes ${secret}`)).toBe("Failure includes [REDACTED]");
    } finally {
      if (previousSecret === undefined) {
        delete process.env[environmentVariable];
      } else {
        process.env[environmentVariable] = previousSecret;
      }
    }
  });

  it("redacts a full installation token when a configured token overlaps one segment", () => {
    const segment = "overlapping-segment";
    const token = `ghs_123456_header.${segment}.${"suffix_".repeat(50)}`;
    const previousToken = process.env.GH_TOKEN;
    process.env.GH_TOKEN = segment;
    try {
      expect(redactFailureSummary(`Failure includes ${token}`)).toBe("Failure includes [REDACTED]");
    } finally {
      if (previousToken === undefined) delete process.env.GH_TOKEN;
      else process.env.GH_TOKEN = previousToken;
    }
  });

  it("logs and reports failures without configured credentials", async () => {
    const environmentVariable = "GITHUB_APP_TOKEN";
    const secret = "github-app-token-secret";
    const previousSecret = process.env[environmentVariable];
    process.env[environmentVariable] = secret;
    try {
      await setPushRepoMemoryFailure(`Push failed with ${secret}`);

      expect(mockCore.info).toHaveBeenCalledWith("Repo-memory push failed: Push failed with [REDACTED]");
      expect(mockCore.setFailed).toHaveBeenCalledWith("Push failed with [REDACTED]");
    } finally {
      if (previousSecret === undefined) {
        delete process.env[environmentVariable];
      } else {
        process.env[environmentVariable] = previousSecret;
      }
    }
  });
});

describe("push_repo_memory.cjs - temporary ID substitutions", () => {
  it("applies final mappings only to memory files selected for persistence", () => {
    const memoryDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-temp-ids-"));
    try {
      fs.writeFileSync(path.join(memoryDir, "changed.md"), "Tracks #aw_parent and #aw_external.\n");
      fs.writeFileSync(path.join(memoryDir, "untouched.md"), "Tracks #aw_parent.\n");
      const temporaryIdMap = new Map([
        ["aw_parent", { repo: "owner/memory", number: 42 }],
        ["aw_external", { repo: "other/issues", number: 99 }],
      ]);

      const updated = applyTemporaryIdSubstitutions([{ relativePath: "changed.md" }], memoryDir, temporaryIdMap, "owner/memory", 1024);

      expect(updated).toEqual(["changed.md"]);
      expect(fs.readFileSync(path.join(memoryDir, "changed.md"), "utf8")).toBe("Tracks #42 and other/issues#99.\n");
      expect(fs.readFileSync(path.join(memoryDir, "untouched.md"), "utf8")).toBe("Tracks #aw_parent.\n");
      expect(mockCore.info).toHaveBeenCalledWith("Rewrote repo-memory file after temporary ID substitution: changed.md");
    } finally {
      fs.rmSync(memoryDir, { recursive: true, force: true });
    }
  });

  it("skips binary files", () => {
    const memoryDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-temp-ids-"));
    const binaryPath = path.join(memoryDir, "attachment.bin");
    const binaryContent = Buffer.from([0x23, 0x61, 0x77, 0x5f, 0x70, 0x61, 0x72, 0x65, 0x6e, 0x74, 0x00]);
    try {
      fs.writeFileSync(binaryPath, binaryContent);

      const updated = applyTemporaryIdSubstitutions([{ relativePath: "attachment.bin" }], memoryDir, new Map([["aw_parent", { repo: "owner/memory", number: 42 }]]), "owner/memory", 1024);

      expect(updated).toEqual([]);
      expect(fs.readFileSync(binaryPath)).toEqual(binaryContent);
      expect(mockCore.info).not.toHaveBeenCalledWith(expect.stringContaining("attachment.bin"));
    } finally {
      fs.rmSync(memoryDir, { recursive: true, force: true });
    }
  });

  it("leaves files unchanged when no temporary IDs resolve", () => {
    const memoryDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-temp-ids-"));
    try {
      fs.writeFileSync(path.join(memoryDir, "notes.md"), "Tracks #aw_unknown.\n");

      const updated = applyTemporaryIdSubstitutions([{ relativePath: "notes.md" }], memoryDir, new Map(), "owner/memory", 1024);

      expect(updated).toEqual([]);
      expect(fs.readFileSync(path.join(memoryDir, "notes.md"), "utf8")).toBe("Tracks #aw_unknown.\n");
    } finally {
      fs.rmSync(memoryDir, { recursive: true, force: true });
    }
  });

  it("resolves temporary IDs in issue URLs", () => {
    const memoryDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-temp-ids-"));
    try {
      const filePath = path.join(memoryDir, "notes.md");
      fs.writeFileSync(filePath, "See https://github.com/owner/memory/issues/#aw_parent.\n");

      applyTemporaryIdSubstitutions([{ relativePath: "notes.md" }], memoryDir, new Map([["aw_parent", { repo: "owner/memory", number: 42 }]]), "owner/memory", 1024);

      expect(fs.readFileSync(filePath, "utf8")).toBe("See https://github.com/owner/memory/issues/42.\n");
    } finally {
      fs.rmSync(memoryDir, { recursive: true, force: true });
    }
  });

  it("rejects substitutions that exceed the file size limit", () => {
    const memoryDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-temp-ids-"));
    try {
      const filePath = path.join(memoryDir, "notes.md");
      const content = "See #aw_parent.\n";
      fs.writeFileSync(filePath, content);

      expect(() => applyTemporaryIdSubstitutions([{ relativePath: "notes.md" }], memoryDir, new Map([["aw_parent", { repo: "long-owner/long-repository", number: 42 }]]), "owner/memory", Buffer.byteLength(content, "utf8"))).toThrow(
        "Rewritten memory file notes.md exceeds size limit"
      );
      expect(fs.readFileSync(filePath, "utf8")).toBe(content);
    } finally {
      fs.rmSync(memoryDir, { recursive: true, force: true });
    }
  });
});

describe("push_repo_memory.cjs - globPatternToRegex helper", () => {
  describe("basic pattern matching", () => {
    it("should match exact filenames without wildcards", () => {
      const regex = globPatternToRegex("specific-file.txt");

      expect(regex.test("specific-file.txt")).toBe(true);
      expect(regex.test("specific-file.md")).toBe(false);
      expect(regex.test("other-file.txt")).toBe(false);
    });

    it("should match files with * wildcard (single segment)", () => {
      const regex = globPatternToRegex("*.json");

      expect(regex.test("data.json")).toBe(true);
      expect(regex.test("config.json")).toBe(true);
      expect(regex.test("file.jsonl")).toBe(false);
      expect(regex.test("dir/data.json")).toBe(false); // * doesn't cross directories
    });

    it("should match files with ** wildcard (multi-segment)", () => {
      const regex = globPatternToRegex("metrics/**");

      expect(regex.test("metrics/file.json")).toBe(true);
      expect(regex.test("metrics/daily/file.json")).toBe(true);
      expect(regex.test("metrics/daily/archive/file.json")).toBe(true);
      expect(regex.test("data/file.json")).toBe(false);
    });

    it("should distinguish between * and **", () => {
      const singleStar = globPatternToRegex("logs/*");
      const doubleStar = globPatternToRegex("logs/**");

      // Single * should match direct children only
      expect(singleStar.test("logs/error.log")).toBe(true);
      expect(singleStar.test("logs/2024/error.log")).toBe(false);

      // Double ** should match nested paths
      expect(doubleStar.test("logs/error.log")).toBe(true);
      expect(doubleStar.test("logs/2024/error.log")).toBe(true);
      expect(doubleStar.test("logs/2024/12/error.log")).toBe(true);
    });
  });

  describe("special character escaping", () => {
    it("should escape dots correctly", () => {
      const regex = globPatternToRegex("file.txt");

      expect(regex.test("file.txt")).toBe(true);
      expect(regex.test("filextxt")).toBe(false); // dot shouldn't act as wildcard
      expect(regex.test("file_txt")).toBe(false);
    });

    it("should escape backslashes correctly", () => {
      // Test pattern with backslash (though rare in file patterns)
      const regex = globPatternToRegex("test\\.txt");

      // The backslash should be escaped, making this match literally
      expect(regex.source).toContain("\\\\");
    });

    it("should handle patterns with multiple dots", () => {
      const regex = globPatternToRegex("file.min.js");

      expect(regex.test("file.min.js")).toBe(true);
      expect(regex.test("filexminxjs")).toBe(false);
    });
  });

  describe("real-world patterns", () => {
    it("should match .jsonl files (daily-code-metrics use case)", () => {
      const regex = globPatternToRegex("*.jsonl");

      expect(regex.test("history.jsonl")).toBe(true);
      expect(regex.test("data.jsonl")).toBe(true);
      expect(regex.test("metrics.jsonl")).toBe(true);
      expect(regex.test("file.json")).toBe(false);
    });

    it("should match nested metrics files", () => {
      const regex = globPatternToRegex("metrics/**/*.json");

      // metrics/**/*.json = metrics/ + .* + / + [^/]*.json
      // The ** matches any path (including empty), but literal / after ** must exist
      expect(regex.test("metrics/daily/2024-12-26.json")).toBe(true);
      expect(regex.test("metrics/subdir/another/file.json")).toBe(true);

      // This won't match because we need the / after ** even if ** matches empty
      expect(regex.test("metrics/2024-12-26.json")).toBe(false);
      expect(regex.test("data/metrics.json")).toBe(false);

      // To match both nested and direct children, use: metrics/**
      const flexibleRegex = globPatternToRegex("metrics/**");
      expect(flexibleRegex.test("metrics/2024-12-26.json")).toBe(true);
      expect(flexibleRegex.test("metrics/daily/file.json")).toBe(true);
    });

    it("should match subdirectory-specific patterns", () => {
      const cursorRegex = globPatternToRegex("project-1/cursor.json");
      const metricsRegex = globPatternToRegex("project-1/metrics/**");

      expect(cursorRegex.test("project-1/cursor.json")).toBe(true);
      expect(cursorRegex.test("project-1/metrics/file.json")).toBe(false);

      expect(metricsRegex.test("project-1/metrics/2024-12-29.json")).toBe(true);
      expect(metricsRegex.test("project-1/metrics/daily/snapshot.json")).toBe(true);
      expect(metricsRegex.test("project-1/cursor.json")).toBe(false);
    });

    it("should match flexible prefix pattern for both dated and non-dated structures", () => {
      // Pattern: go-file-size-reduction-project64*/**
      // This should match BOTH:
      // - go-file-size-reduction-project64-2025-12-31/ (with date suffix)
      // - go-file-size-reduction-project64/ (without suffix)
      const flexibleRegex = globPatternToRegex("go-file-size-reduction-project64*/**");

      // Test dated structure (with suffix)
      expect(flexibleRegex.test("go-file-size-reduction-project64-2025-12-31/cursor.json")).toBe(true);
      expect(flexibleRegex.test("go-file-size-reduction-project64-2025-12-31/metrics/2025-12-31.json")).toBe(true);

      // Test non-dated structure (without suffix)
      expect(flexibleRegex.test("go-file-size-reduction-project64/cursor.json")).toBe(true);
      expect(flexibleRegex.test("go-file-size-reduction-project64/metrics/2025-12-31.json")).toBe(true);

      // Should not match other prefixes
      expect(flexibleRegex.test("other-prefix/file.json")).toBe(false);
      expect(flexibleRegex.test("project-1/cursor.json")).toBe(false);
    });

    it("should match multiple file extensions", () => {
      const patterns = ["*.json", "*.jsonl", "*.csv", "*.md"].map(p => globPatternToRegex(p));

      const testCases = [
        { file: "data.json", shouldMatch: true },
        { file: "history.jsonl", shouldMatch: true },
        { file: "metrics.csv", shouldMatch: true },
        { file: "README.md", shouldMatch: true },
        { file: "script.js", shouldMatch: false },
        { file: "image.png", shouldMatch: false },
      ];

      for (const { file, shouldMatch } of testCases) {
        const matches = patterns.some(p => p.test(file));
        expect(matches).toBe(shouldMatch);
      }
    });
  });

  describe("edge cases", () => {
    it("should handle empty pattern", () => {
      const regex = globPatternToRegex("");

      expect(regex.test("")).toBe(true);
      expect(regex.test("anything")).toBe(false);
    });

    it("should handle pattern with only wildcards", () => {
      const singleWildcard = globPatternToRegex("*");
      const doubleWildcard = globPatternToRegex("**");

      expect(singleWildcard.test("file.txt")).toBe(true);
      expect(singleWildcard.test("dir/file.txt")).toBe(false);

      expect(doubleWildcard.test("file.txt")).toBe(true);
      expect(doubleWildcard.test("dir/file.txt")).toBe(true);
    });

    it("should handle complex nested patterns", () => {
      const regex = globPatternToRegex("data/**/archive/*.csv");

      // data/**/archive/*.csv = data/ + .* + /archive/ + [^/]*.csv
      // The ** matches any path, but literal /archive/ must follow
      expect(regex.test("data/2024/archive/metrics.csv")).toBe(true);
      expect(regex.test("data/2024/12/archive/metrics.csv")).toBe(true);

      // This won't match - ** matches empty but /archive/ must still be literal
      expect(regex.test("data/archive/metrics.csv")).toBe(false);

      expect(regex.test("data/metrics.csv")).toBe(false);
      expect(regex.test("data/archive/metrics.json")).toBe(false);

      // To match data/archive/*.csv directly, use this pattern
      const directRegex = globPatternToRegex("data/archive/*.csv");
      expect(directRegex.test("data/archive/metrics.csv")).toBe(true);
    });

    it("should handle patterns with hyphens and underscores", () => {
      const regex = globPatternToRegex("test-file_name.json");

      expect(regex.test("test-file_name.json")).toBe(true);
      expect(regex.test("test_file-name.json")).toBe(false);
    });

    it("should be case-sensitive", () => {
      const regex = globPatternToRegex("*.JSON");

      expect(regex.test("file.JSON")).toBe(true);
      expect(regex.test("file.json")).toBe(false);
    });
  });

  describe("regex output format", () => {
    it("should return RegExp objects", () => {
      const regex = globPatternToRegex("*.json");

      expect(regex).toBeInstanceOf(RegExp);
    });

    it("should anchor patterns with ^ and $", () => {
      const regex = globPatternToRegex("*.json");

      expect(regex.source).toMatch(/^\^.*\$$/);
    });

    it("should convert * to [^/]* in regex source", () => {
      const regex = globPatternToRegex("*.json");

      expect(regex.source).toContain("[^/]*");
    });

    it("should convert ** to .* in regex source", () => {
      const regex = globPatternToRegex("data/**");

      expect(regex.source).toContain(".*");
    });
  });
});

describe("push_repo_memory.cjs - glob pattern security tests", () => {
  describe("glob-to-regex conversion", () => {
    it("should correctly escape backslashes before other characters", () => {
      // This test verifies the security fix for Alert #84
      // The fix ensures backslashes are escaped FIRST, before escaping other characters

      // Test pattern: "test.txt" (a normal pattern)
      const pattern = "test.txt";

      // Simulate the conversion logic from push_repo_memory.cjs line 107
      // CORRECT: Escape backslashes first, then dots, then asterisks
      const regexPattern = pattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${regexPattern}$`);

      // After proper escaping:
      // "test.txt" -> "test.txt" (no backslashes) -> "test\.txt" (dot escaped)
      // The resulting regex should match only "test.txt" exactly

      // Should match exact filename
      expect(regex.test("test.txt")).toBe(true);

      // Should NOT match files where dot acts as wildcard
      expect(regex.test("test_txt")).toBe(false);
      expect(regex.test("testXtxt")).toBe(false);
    });

    it("should demonstrate INCORRECT escaping (vulnerable pattern)", () => {
      // This demonstrates the VULNERABLE version that was fixed
      // WITHOUT escaping backslashes first

      const pattern = "\\\\.txt";

      // INCORRECT: NOT escaping backslashes first
      const regexPattern = pattern.replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${regexPattern}$`);

      // This would create an incorrect regex pattern
      // The backslash isn't properly escaped, leading to potential bypass
    });

    it("should correctly escape dots to prevent matching any character", () => {
      // Test that dots are escaped, so "file.txt" doesn't match "filextxt"
      const pattern = "file.txt";

      const regexPattern = pattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should match exact filename
      expect(regex.test("file.txt")).toBe(true);

      // Should NOT match with dot as wildcard
      expect(regex.test("filextxt")).toBe(false);
      expect(regex.test("fileXtxt")).toBe(false);
      expect(regex.test("file_txt")).toBe(false);
    });

    it("should correctly convert asterisks to wildcard regex", () => {
      // Test that asterisks are converted to [^/]* (matches anything except slashes)
      const pattern = "*.txt";

      const regexPattern = pattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should match any filename ending in .txt
      expect(regex.test("file.txt")).toBe(true);
      expect(regex.test("document.txt")).toBe(true);
      expect(regex.test("test-file.txt")).toBe(true);

      // Should NOT match files without .txt extension
      expect(regex.test("file.md")).toBe(false);
      expect(regex.test("txt")).toBe(false);

      // Should NOT match paths with slashes (glob wildcards don't cross directories)
      expect(regex.test("dir/file.txt")).toBe(false);
    });

    it("should handle complex patterns with backslash and asterisk", () => {
      // Test pattern with asterisk wildcard
      const pattern = "test-*.txt";

      const regexPattern = pattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${regexPattern}$`);

      // After proper escaping:
      // "test-*.txt" -> "test-*.txt" (no backslashes) -> "test-*.txt" (no dots to escape except at end)
      //  -> "test-[^/]*\.txt" (asterisk converted to wildcard)

      // Should match files with the pattern
      expect(regex.test("test-file.txt")).toBe(true);
      expect(regex.test("test-123.txt")).toBe(true);
      expect(regex.test("test-.txt")).toBe(true);

      // Should NOT match files without the pattern
      expect(regex.test("test.txt")).toBe(false);
      expect(regex.test("other-file.txt")).toBe(false);
      expect(regex.test("test-file.md")).toBe(false);
    });

    it("should correctly match .jsonl files with *.jsonl pattern", () => {
      // Test case for validating .jsonl file pattern matching
      // This validates the fix for: https://github.com/github/gh-aw/actions/runs/20601784686/job/59169295542#step:7:1
      // And: https://github.com/github/gh-aw/actions/runs/20608399402/job/59188647531#step:7:1
      // The daily-code-metrics workflow uses file-glob: ["*.json", "*.jsonl", "*.csv", "*.md"]
      // and writes history.jsonl file to repo memory at memory/default/history.jsonl

      const fileGlobFilter = "*.json *.jsonl *.csv *.md";
      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      // Should match .jsonl files (the actual file from workflow run: history.jsonl)
      // Note: Pattern matching is done on relative filename only, not full path
      expect(patterns.some(p => p.test("history.jsonl"))).toBe(true);
      expect(patterns.some(p => p.test("data.jsonl"))).toBe(true);
      expect(patterns.some(p => p.test("metrics.jsonl"))).toBe(true);

      // Should also match other allowed extensions
      expect(patterns.some(p => p.test("config.json"))).toBe(true);
      expect(patterns.some(p => p.test("data.csv"))).toBe(true);
      expect(patterns.some(p => p.test("README.md"))).toBe(true);

      // Should NOT match disallowed extensions
      expect(patterns.some(p => p.test("script.js"))).toBe(false);
      expect(patterns.some(p => p.test("image.png"))).toBe(false);
      expect(patterns.some(p => p.test("document.txt"))).toBe(false);

      // Edge case: Should NOT match .json when pattern is *.jsonl
      expect(patterns.some(p => p.test("file.json"))).toBe(true); // matches *.json pattern
      const jsonlOnlyPattern = "*.jsonl";
      const jsonlRegex = new RegExp(`^${jsonlOnlyPattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*")}$`);
      expect(jsonlRegex.test("file.json")).toBe(false); // should NOT match .json with *.jsonl pattern
      expect(jsonlRegex.test("file.jsonl")).toBe(true); // should match .jsonl with *.jsonl pattern
    });

    it("should handle multiple patterns correctly", () => {
      // Test multiple space-separated patterns
      const patterns = "*.txt *.md".split(/\s+/).map(pattern => {
        const regexPattern = pattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
        return new RegExp(`^${regexPattern}$`);
      });

      // Should match .txt files
      expect(patterns.some(p => p.test("file.txt"))).toBe(true);
      expect(patterns.some(p => p.test("README.md"))).toBe(true);

      // Should NOT match other extensions
      expect(patterns.some(p => p.test("script.js"))).toBe(false);
      expect(patterns.some(p => p.test("image.png"))).toBe(false);
    });

    it("should handle patterns with leading/trailing whitespace", () => {
      // Test that trim() and filter(Boolean) properly handle edge cases
      // This validates that empty patterns from whitespace don't cause issues
      const fileGlobFilter = " *.json  *.jsonl  *.csv  *.md "; // Extra spaces

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      // Should still have exactly 4 patterns (empty strings filtered out)
      expect(patterns.length).toBe(4);

      // Should still match valid files
      expect(patterns.some(p => p.test("history.jsonl"))).toBe(true);
      expect(patterns.some(p => p.test("data.json"))).toBe(true);
      expect(patterns.some(p => p.test("metrics.csv"))).toBe(true);
      expect(patterns.some(p => p.test("README.md"))).toBe(true);

      // Should NOT match disallowed extensions
      expect(patterns.some(p => p.test("script.js"))).toBe(false);
    });

    it("should handle exact filename patterns", () => {
      // Test exact filename match (no wildcards)
      const pattern = "specific-file.txt";

      const regexPattern = pattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should only match the exact filename
      expect(regex.test("specific-file.txt")).toBe(true);

      // Should NOT match similar filenames
      expect(regex.test("specific-file.md")).toBe(false);
      expect(regex.test("specific-file.txt.bak")).toBe(false);
      expect(regex.test("prefix-specific-file.txt")).toBe(false);
    });

    it("should preserve security - escape order matters", () => {
      // This test demonstrates WHY the escape order matters
      // It's the core security issue that was fixed

      const testPattern = "test\\.txt"; // Pattern with backslash-dot sequence

      // CORRECT order: backslash first
      const correctRegex = testPattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.");
      const correct = new RegExp(`^${correctRegex}$`);

      // INCORRECT order: dot first (vulnerable)
      const incorrectRegex = testPattern.replace(/\./g, "\\.").replace(/\\/g, "\\\\");
      const incorrect = new RegExp(`^${incorrectRegex}$`);

      // The patterns should behave differently
      // This demonstrates the security implications of incorrect escape order
      expect(correctRegex).not.toBe(incorrectRegex);
    });
  });

  describe("subdirectory glob pattern support", () => {
    // Tests for the new ** wildcard support added for subdirectory handling

    it("should handle ** wildcard to match any path including slashes", () => {
      // Test the new ** pattern that matches across directories
      const pattern = "metrics/**";

      // New conversion logic: ** -> .* (matches everything including /)
      const regexPattern = pattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should match nested files in metrics directory (including any extension)
      expect(regex.test("metrics/latest.json")).toBe(true);
      expect(regex.test("metrics/daily/2024-12-26.json")).toBe(true);
      expect(regex.test("metrics/daily/archive/2024-01-01.json")).toBe(true);
      expect(regex.test("metrics/readme.md")).toBe(true);

      // Should NOT match files outside metrics directory
      expect(regex.test("data/file.json")).toBe(false);
      expect(regex.test("file.json")).toBe(false);
    });

    it("should differentiate between * and ** wildcards", () => {
      // Test that * doesn't cross directories but ** does

      // Single * pattern - should NOT match subdirectories
      const singleStarPattern = "metrics/*";
      const singleStarRegex = singleStarPattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const singleStar = new RegExp(`^${singleStarRegex}$`);

      // Should match direct children only
      expect(singleStar.test("metrics/file.json")).toBe(true);
      expect(singleStar.test("metrics/latest.json")).toBe(true);

      // Should NOT match nested files
      expect(singleStar.test("metrics/daily/file.json")).toBe(false);

      // Double ** pattern - should match subdirectories
      const doubleStarPattern = "metrics/**";
      const doubleStarRegex = doubleStarPattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const doubleStar = new RegExp(`^${doubleStarRegex}$`);

      // Should match both direct and nested files
      expect(doubleStar.test("metrics/file.json")).toBe(true);
      expect(doubleStar.test("metrics/daily/file.json")).toBe(true);
      expect(doubleStar.test("metrics/daily/archive/file.json")).toBe(true);
    });

    it("should handle **/* pattern correctly", () => {
      // Test **/* which requires at least one directory level
      // Note: ** matches one or more path segments in this implementation
      const pattern = "**/*";

      const regexPattern = pattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const regex = new RegExp(`^${regexPattern}$`);

      // With current implementation, **/* requires at least one slash
      expect(regex.test("dir/file.txt")).toBe(true);
      expect(regex.test("dir/subdir/file.txt")).toBe(true);
      expect(regex.test("very/deep/nested/path/file.json")).toBe(true);

      // Does not match files in root (no slash)
      expect(regex.test("file.txt")).toBe(false);
    });

    it("should handle mixed * and ** in same pattern", () => {
      // Test patterns with both single and double wildcards
      const pattern = "logs/**";

      const regexPattern = pattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should match any logs at any depth in logs directory
      expect(regex.test("logs/error-123.log")).toBe(true);
      expect(regex.test("logs/2024/error-456.log")).toBe(true);
      expect(regex.test("logs/2024/12/error-789.log")).toBe(true);
      expect(regex.test("logs/info-123.log")).toBe(true);
      expect(regex.test("logs/2024/warning-456.log")).toBe(true);

      // Should NOT match logs outside logs directory
      expect(regex.test("error-123.log")).toBe(false);
    });

    it("should handle subdirectory patterns for metrics use case", () => {
      // Real-world test for the metrics collector use case
      // Note: metrics/**/* requires at least one directory level under metrics
      const pattern = "metrics/**/*";

      const regexPattern = pattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should match files in subdirectories
      expect(regex.test("metrics/daily/2024-12-26.json")).toBe(true);
      expect(regex.test("metrics/daily/2024-12-25.json")).toBe(true);
      expect(regex.test("metrics/subdir/config.yaml")).toBe(true);

      // Does NOT match direct children (needs at least one subdir)
      // This is current behavior - could be improved in future
      expect(regex.test("metrics/latest.json")).toBe(false);

      // Should NOT match files outside metrics directory
      expect(regex.test("data/metrics.json")).toBe(false);
      expect(regex.test("latest.json")).toBe(false);
    });
  });

  describe("security implications", () => {
    it("should prevent bypass attacks with crafted patterns", () => {
      // An attacker might try to craft patterns to bypass validation
      // The fix ensures proper escaping prevents such bypasses

      // Example: A complex pattern with special characters
      const attackPattern = "test.*";

      // With correct escaping (backslashes first)
      const safeRegexPattern = attackPattern.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const safeRegex = new RegExp(`^${safeRegexPattern}$`);

      // The pattern "test.*" should become "test\.[^/]*" in regex
      // Meaning: "test" + literal dot + any characters (not crossing directories)

      expect(safeRegex.test("test.txt")).toBe(true);
      expect(safeRegex.test("test.md")).toBe(true);
      expect(safeRegex.test("test.anything")).toBe(true);

      // Should NOT match without the dot
      expect(safeRegex.test("testtxt")).toBe(false);
      expect(safeRegex.test("testmd")).toBe(false);
    });

    it("should demonstrate CWE-20/80/116 prevention", () => {
      // This test relates to the CWEs mentioned in the security fix:
      // - CWE-20: Improper Input Validation
      // - CWE-80: Improper Neutralization of Script-Related HTML Tags
      // - CWE-116: Improper Encoding or Escaping of Output

      const userInput = "*.txt"; // Simulated user input from FILE_GLOB_FILTER

      // The fix ensures proper encoding/escaping of the pattern
      const escapedPattern = userInput.replace(/\\/g, "\\\\").replace(/\./g, "\\.").replace(/\*/g, "[^/]*");
      const regex = new RegExp(`^${escapedPattern}$`);

      // Input is properly validated and sanitized
      // Pattern "*.txt" becomes "[^/]*\.txt" in regex
      expect(regex.test("normal.txt")).toBe(true);
      expect(regex.test("file.txt")).toBe(true);

      // Should not match non-.txt files
      expect(regex.test("normal.md")).toBe(false);
      expect(regex.test("file.js")).toBe(false);
    });

    it("should prevent directory traversal with ** wildcard", () => {
      // Ensure ** wildcard doesn't enable directory traversal attacks
      const pattern = "data/**";

      const regexPattern = pattern
        .replace(/\\/g, "\\\\")
        .replace(/\./g, "\\.")
        .replace(/\*\*/g, "<!DOUBLESTAR>")
        .replace(/\*/g, "[^/]*")
        .replace(/<!DOUBLESTAR>/g, ".*");
      const regex = new RegExp(`^${regexPattern}$`);

      // Should match legitimate nested files
      expect(regex.test("data/file.json")).toBe(true);
      expect(regex.test("data/subdir/file.json")).toBe(true);

      // Should NOT match files outside data directory
      // Note: The pattern is anchored with ^ and $, so it must match the full path
      expect(regex.test("../sensitive/file.json")).toBe(false);
      expect(regex.test("/etc/passwd")).toBe(false);
      expect(regex.test("other/data/file.json")).toBe(false);
    });
  });

  describe("multi-pattern filter support", () => {
    it("should support multiple space-separated patterns", () => {
      // Test multiple patterns like "project-1/cursor.json project-1/metrics/**"
      const patterns = "project-1/cursor.json project-1/metrics/**".split(/\s+/).filter(Boolean);

      // Each pattern should be validated independently
      expect(patterns).toHaveLength(2);
      expect(patterns[0]).toBe("project-1/cursor.json");
      expect(patterns[1]).toBe("project-1/metrics/**");
    });

    it("should validate each pattern in multi-pattern filter", () => {
      // Test that each pattern can be converted to regex independently
      const patterns = "data/**.json logs/**.log".split(/\s+/).filter(Boolean);

      const regexPatterns = patterns.map(pattern => {
        const regexPattern = pattern
          .replace(/\\/g, "\\\\")
          .replace(/\./g, "\\.")
          .replace(/\*\*/g, "<!DOUBLESTAR>")
          .replace(/\*/g, "[^/]*")
          .replace(/<!DOUBLESTAR>/g, ".*");
        return new RegExp(`^${regexPattern}$`);
      });

      // First pattern should match .json files in data/
      expect(regexPatterns[0].test("data/file.json")).toBe(true);
      expect(regexPatterns[0].test("data/subdir/file.json")).toBe(true);
      expect(regexPatterns[0].test("logs/file.log")).toBe(false);

      // Second pattern should match .log files in logs/
      expect(regexPatterns[1].test("logs/file.log")).toBe(true);
      expect(regexPatterns[1].test("logs/subdir/file.log")).toBe(true);
      expect(regexPatterns[1].test("data/file.json")).toBe(false);
    });

    it("should handle multi-pattern filters with nested directories", () => {
      const patterns = "project-1/cursor.json project-1/metrics/**".split(/\s+/).filter(Boolean);

      const regexPatterns = patterns.map(pattern => {
        const regexPattern = pattern
          .replace(/\\/g, "\\\\")
          .replace(/\./g, "\\.")
          .replace(/\*\*/g, "<!DOUBLESTAR>")
          .replace(/\*/g, "[^/]*")
          .replace(/<!DOUBLESTAR>/g, ".*");
        return new RegExp(`^${regexPattern}$`);
      });

      // First pattern: exact cursor file
      expect(regexPatterns[0].test("project-1/cursor.json")).toBe(true);
      expect(regexPatterns[0].test("project-1/cursor.txt")).toBe(false);
      expect(regexPatterns[0].test("project-1/metrics/2024-12-29.json")).toBe(false);

      // Second pattern: any metrics files
      expect(regexPatterns[1].test("project-1/metrics/2024-12-29.json")).toBe(true);
      expect(regexPatterns[1].test("project-1/metrics/daily/snapshot.json")).toBe(true);
      expect(regexPatterns[1].test("project-1/cursor.json")).toBe(false);
    });
  });

  describe("debug logging for pattern matching", () => {
    it("should log pattern matching details for debugging", () => {
      // Test that debug logging provides helpful information
      const fileGlobFilter = "*.json *.jsonl *.csv *.md";
      const testFile = "history.jsonl";

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      // Log what we're testing
      const matchResults = patterns.map((pattern, idx) => {
        const matches = pattern.test(testFile);
        const patternStr = fileGlobFilter.trim().split(/\s+/).filter(Boolean)[idx];
        return { patternStr, regex: pattern.source, matches };
      });

      // Verify that history.jsonl matches the *.jsonl pattern
      const jsonlMatch = matchResults.find(r => r.patternStr === "*.jsonl");
      expect(jsonlMatch).toBeDefined();
      expect(jsonlMatch.matches).toBe(true);
      expect(jsonlMatch.regex).toBe("^[^/]*\\.jsonl$");

      // Verify overall that at least one pattern matches
      expect(matchResults.some(r => r.matches)).toBe(true);
    });

    it("should show which patterns match and which don't for a given file", () => {
      // Test with a file that should only match one pattern
      const fileGlobFilter = "*.json *.jsonl *.csv *.md";
      const testFile = "data.csv";

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      const patternStrs = fileGlobFilter.trim().split(/\s+/).filter(Boolean);
      const matchResults = patterns.map((pattern, idx) => ({
        pattern: patternStrs[idx],
        regex: pattern.source,
        matches: pattern.test(testFile),
      }));

      // Should match *.csv but not others
      expect(matchResults[0].matches).toBe(false); // *.json
      expect(matchResults[1].matches).toBe(false); // *.jsonl
      expect(matchResults[2].matches).toBe(true); // *.csv
      expect(matchResults[3].matches).toBe(false); // *.md
    });

    it("should provide helpful error details when no patterns match", () => {
      // Test with a file that doesn't match any pattern
      const fileGlobFilter = "*.json *.jsonl *.csv *.md";
      const testFile = "script.js";

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      const patternStrs = fileGlobFilter.trim().split(/\s+/).filter(Boolean);
      const matchResults = patterns.map((pattern, idx) => ({
        pattern: patternStrs[idx],
        regex: pattern.source,
        matches: pattern.test(testFile),
      }));

      // None should match
      expect(matchResults.every(r => !r.matches)).toBe(true);

      // Error message should include pattern details
      const errorDetails = matchResults.map(r => `${r.pattern} -> regex: ${r.regex} -> ${r.matches ? "MATCH" : "NO MATCH"}`);

      expect(errorDetails[0]).toContain("*.json -> regex: ^[^/]*\\.json$ -> NO MATCH");
      expect(errorDetails[1]).toContain("*.jsonl -> regex: ^[^/]*\\.jsonl$ -> NO MATCH");
      expect(errorDetails[2]).toContain("*.csv -> regex: ^[^/]*\\.csv$ -> NO MATCH");
      expect(errorDetails[3]).toContain("*.md -> regex: ^[^/]*\\.md$ -> NO MATCH");
    });

    it("should correctly match files in the root directory (no subdirectories)", () => {
      // The daily-code-metrics workflow writes history.jsonl to the root of repo memory
      // Test that pattern matching works for root-level files
      const fileGlobFilter = "*.json *.jsonl *.csv *.md";
      const rootFiles = ["history.jsonl", "data.json", "metrics.csv", "README.md"];

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      // All root files should match at least one pattern
      for (const file of rootFiles) {
        const matches = patterns.some(p => p.test(file));
        expect(matches).toBe(true);
      }
    });

    it("should match patterns against relative paths, not branch-prefixed paths", () => {
      // This test validates the fix for: https://github.com/github/gh-aw/actions/runs/20613564835
      // Workflows specify patterns relative to the memory directory,
      // not including the branch name prefix.
      //
      // Example scenario:
      // - Branch name: memory/tracking
      // - File in artifact: go-file-size-reduction-project64/cursor.json
      // - Pattern: go-file-size-reduction-project64/**
      //
      // The pattern should match the file's relative path within the memory directory,
      // NOT the full branch path (memory/tracking/go-file-size-reduction-project64/cursor.json).

      const fileGlobFilter = "go-file-size-reduction-project64/**";
      const relativeFilePath = "go-file-size-reduction-project64/cursor.json";

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      // Test against relative path (CORRECT)
      const normalizedRelPath = relativeFilePath.replace(/\\/g, "/");
      const matchesRelativePath = patterns.some(p => p.test(normalizedRelPath));
      expect(matchesRelativePath).toBe(true);

      // Verify it would NOT match if we incorrectly prepended branch name
      const branchName = "memory/tracking";
      const branchRelativePath = `${branchName}/${relativeFilePath}`;
      const matchesBranchPath = patterns.some(p => p.test(branchRelativePath));
      expect(matchesBranchPath).toBe(false); // This is the bug we're fixing!

      // Additional test cases for the pattern
      const testFiles = [
        { path: "go-file-size-reduction-project64/cursor.json", shouldMatch: true },
        { path: "go-file-size-reduction-project64/metrics/2024-12-31.json", shouldMatch: true },
        { path: "go-file-size-reduction-project64/data/config.yaml", shouldMatch: true },
        { path: "other-prefix/cursor.json", shouldMatch: false },
        { path: "cursor.json", shouldMatch: false },
      ];

      for (const { path, shouldMatch } of testFiles) {
        const matches = patterns.some(p => p.test(path));
        expect(matches).toBe(shouldMatch);
      }
    });

    it("should allow filtering out legacy files from previous runs", () => {
      // Real-world scenario: A repo-memory branch had old files with incorrect
      // nesting (memory/default/...) from before a bug fix. When cloning this branch,
      // these old files are present alongside new correctly-structured files.
      // The glob filter should match only the new files, allowing old files to be skipped.
      const currentPattern = globPatternToRegex("go-file-size-reduction-project64/**");

      // New files (should match)
      expect(currentPattern.test("go-file-size-reduction-project64/cursor.json")).toBe(true);
      expect(currentPattern.test("go-file-size-reduction-project64/metrics/2025-12-31.json")).toBe(true);

      // Legacy files with incorrect nesting (should not match)
      expect(currentPattern.test("memory/default/go-file-size-reduction-20610415309/metrics/2025-12-31.json")).toBe(false);
      expect(currentPattern.test("memory/tracking/go-file-size-reduction-project64/cursor.json")).toBe(false);

      // This behavior allows push_repo_memory.cjs to skip legacy files instead of failing,
      // enabling gradual migration from old to new structure without manual branch cleanup.
    });

    it("should match root-level files without branch name prefix (daily-code-metrics scenario)", () => {
      // This test validates the fix for: https://github.com/github/gh-aw/actions/runs/20623556740/job/59230494223#step:7:1
      // The daily-code-metrics workflow writes files to the artifact root (e.g., history.jsonl).
      // Previously, the workflow incorrectly specified patterns like "memory/code-metrics/*.jsonl",
      // which included the branch name prefix and failed to match root-level files.
      //
      // Correct pattern format:
      // - Branch name: memory/code-metrics (stored in branch-name field)
      // - Artifact structure: history.jsonl (at root of artifact)
      // - Pattern: *.jsonl (relative to artifact root, NOT including branch name)
      //
      // INCORRECT (old config):
      // file-glob: ["memory/code-metrics/*.json", "memory/code-metrics/*.jsonl", ...]
      //
      // CORRECT (new config):
      // file-glob: ["*.json", "*.jsonl", "*.csv", "*.md"]

      const fileGlobFilter = "*.json *.jsonl *.csv *.md";
      const testFiles = [
        { file: "history.jsonl", shouldMatch: true },
        { file: "data.json", shouldMatch: true },
        { file: "metrics.csv", shouldMatch: true },
        { file: "README.md", shouldMatch: true },
        { file: "script.js", shouldMatch: false },
        { file: "image.png", shouldMatch: false },
      ];

      const patterns = fileGlobFilter
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .map(pattern => {
          const regexPattern = pattern
            .replace(/\\/g, "\\\\")
            .replace(/\./g, "\\.")
            .replace(/\*\*/g, "<!DOUBLESTAR>")
            .replace(/\*/g, "[^/]*")
            .replace(/<!DOUBLESTAR>/g, ".*");
          return new RegExp(`^${regexPattern}$`);
        });

      // Verify each file is matched correctly
      for (const { file, shouldMatch } of testFiles) {
        const matches = patterns.some(p => p.test(file));
        expect(matches).toBe(shouldMatch);
      }

      // Verify that patterns with branch name prefix would FAIL to match
      const incorrectPattern = "memory/code-metrics/*.jsonl";
      const incorrectRegex = globPatternToRegex(incorrectPattern);

      // This should NOT match because pattern expects "memory/code-metrics/" prefix
      expect(incorrectRegex.test("history.jsonl")).toBe(false);

      // But it WOULD match if file had that structure (which it doesn't in the artifact)
      expect(incorrectRegex.test("memory/code-metrics/history.jsonl")).toBe(true);

      // Key insight: The branch name is stored in BRANCH_NAME env var, not in file paths.
      // Patterns should match against the relative path within the artifact, not the branch path.
    });
  });
});

describe("push_repo_memory.cjs - shell injection security tests", () => {
  describe("safe git command execution", () => {
    it("should use execGitSync helper from git_helpers.cjs", () => {
      // This test verifies the security fix for shell injection vulnerability
      // The file should use execGitSync helper which uses spawnSync with command-args array

      const fs = require("fs");
      const path = require("path");

      const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = fs.readFileSync(scriptPath, "utf8");

      // Should import execGitSync from git_helpers, not use execSync or spawnSync directly
      expect(scriptContent).toContain('require("./git_helpers.cjs")');
      expect(scriptContent).toContain('require("./git_auth_helpers.cjs")');
      expect(scriptContent).not.toContain('const { execSync } = require("child_process")');
      expect(scriptContent).not.toContain('const { spawnSync } = require("child_process")');

      // Should NOT have local execGitSync function (moved to git_helpers.cjs)
      expect(scriptContent).not.toContain("function execGitSync(args, options = {})");

      // Should use execGitSync function calls
      expect(scriptContent).toContain("execGitSync([");
    });

    it("should not use git rm -rf to clear orphan branch (ENOBUFS fix for large repos)", () => {
      // Regression test for: push_repo_memory fails with ENOBUFS on large repos
      // after disabling sparse checkout.
      //
      // Root cause: "git rm -r -f --ignore-unmatch ." with stdio:pipe pipes a
      // "rm 'path'" line for every file in the index. On repos with 10K+ files
      // this exhausts spawnSync's pipe buffer and throws ENOBUFS.
      //
      // Fix: use "git read-tree --empty" (zero output, O(1)) to clear the index,
      // then remove the working-tree files with Node.js fs.rmSync instead of git.
      // Sparse-checkout must NOT be disabled before the branch switch, because
      // "git sparse-checkout disable" forces git to materialise the entire working
      // tree from the source branch, which also risks ENOBUFS on large repos.

      const fs = require("fs");
      const path = require("path");

      const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = fs.readFileSync(scriptPath, "utf8");

      // Must NOT call "git sparse-checkout disable" – this triggers a full
      // working-tree expansion and is not needed for the orphan/memory branch.
      expect(scriptContent).not.toContain('"sparse-checkout", "disable"');

      // Must NOT use "git rm -r -f" to clear the orphan branch index – this
      // outputs one line per file and causes ENOBUFS on large repos with
      // stdio: "pipe".
      expect(scriptContent).not.toContain('"rm", "-r", "-f"');
      expect(scriptContent).not.toContain('execGitSync(["rm"');

      // Must use "git read-tree --empty" to reset the index (zero output).
      expect(scriptContent).toContain('"read-tree", "--empty"');

      // Must use Node.js fs.rmSync for working-directory cleanup (no pipes).
      expect(scriptContent).toContain("fs.rmSync(");
    });

    it("should use git add --sparse to handle sparse-checkout on orphan branch creation", () => {
      // Regression test for: push_repo_memory fails with sparse-checkout error on first run.
      //
      // Root cause: "git checkout --orphan" can re-activate sparse-checkout behaviour.
      // A plain "git add ." then fails because the files fall outside the sparse-checkout
      // definition.
      //
      // Fix: use "git add --sparse ." so files are staged regardless of whether
      // sparse-checkout is active.

      const fs = require("fs");
      const path = require("path");

      const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = fs.readFileSync(scriptPath, "utf8");

      // Must use git add --sparse with literal pathspec staging so only managed memory paths are included.
      expect(scriptContent).toContain('"add", "--sparse"');
      expect(scriptContent).toContain('addArgs.push("--", ...literalPathspecs)');

      // Must NOT use plain "git add ." which breaks under sparse-checkout.
      expect(scriptContent).not.toContain('"add", "."');
    });

    it("should encode pathspecs as :(literal) to prevent Git glob/magic interpretation (source check)", () => {
      // Regression test for: filenames with glob metacharacters or pathspec-magic prefixes
      // (e.g. ":(top)foo", "metrics/*.json") being interpreted as Git pathspecs rather
      // than literal paths, which could cause git status/add to match files outside the
      // managed memory scope.
      //
      // Fix: all artifact-derived paths are wrapped with the :(literal) magic prefix so
      // Git treats them as plain strings regardless of their content.

      const fs = require("fs");
      const path = require("path");

      const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = fs.readFileSync(scriptPath, "utf8");

      // Must build literalPathspecs using the :(literal) magic prefix.
      expect(scriptContent).toContain("`:(literal)${");
      // Must pass literalPathspecs (not raw paths) to git status and git add.
      expect(scriptContent).toContain("literalPathspecs");
      expect(scriptContent).not.toContain("changedPathspecs");
    });

    it("should safely handle malicious branch names", () => {
      // Test that malicious branch names would be rejected by git, not executed as shell commands
      const maliciousBranchNames = [
        "feature; rm -rf /", // Command chaining
        "feature && echo hacked", // Conditional execution
        "feature | cat /etc/passwd", // Pipe redirection
        "feature$(whoami)", // Command substitution
        "feature`whoami`", // Backtick substitution
        "feature\nrm -rf /", // Newline injection
        'feature"; curl evil.com', // Quote breaking
      ];

      // With spawnSync and args array, these would be treated as literal branch names
      // Git would reject them as invalid branch names rather than executing them
      for (const branchName of maliciousBranchNames) {
        // Simulate the safe approach using spawnSync
        const { spawnSync } = require("child_process");
        const result = spawnSync("git", ["checkout", branchName], {
          encoding: "utf8",
          stdio: "pipe",
        });

        // Command should fail (non-zero exit code) because branch doesn't exist
        // Important: It should NOT execute the injected command
        expect(result.status).not.toBe(0);
        expect(result.error || result.stderr).toBeTruthy();
      }
    });

    it("should safely handle malicious repo URLs", () => {
      // Test that malicious repo URLs would be treated as literals
      const maliciousUrls = ["https://github.com/user/repo.git; rm -rf /", "https://github.com/user/repo.git && echo hacked", "https://github.com/user/repo.git | curl evil.com"];

      // With spawnSync and args array, special characters are treated as part of the URL
      // Git would fail to fetch from the malformed URL
      for (const repoUrl of maliciousUrls) {
        const { spawnSync } = require("child_process");
        const result = spawnSync("git", ["fetch", repoUrl, "main:main"], {
          encoding: "utf8",
          stdio: "pipe",
          timeout: 1000, // Quick timeout since we expect failure
        });

        // Command should fail because URL is invalid
        // Important: The injected command should NOT execute
        expect(result.status).not.toBe(0);
      }
    });

    it("should safely handle malicious commit messages", () => {
      const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-commit-message-"));
      const maliciousMessages = ["Update; touch pwned", "Update && touch pwned", "Update\n touch pwned", 'Update"; touch pwned'];

      try {
        execFileSync("git", ["init"], { cwd: tempDir, stdio: "ignore" });
        execFileSync("git", ["config", "user.name", "Test"], { cwd: tempDir });
        execFileSync("git", ["config", "user.email", "test@example.com"], { cwd: tempDir });

        for (const [index, message] of maliciousMessages.entries()) {
          const filePath = `file-${index}`;
          fs.writeFileSync(path.join(tempDir, filePath), "test");
          execFileSync("git", ["add", filePath], { cwd: tempDir });

          const { spawnSync } = require("child_process");
          const result = spawnSync("git", ["commit", "-m", message], {
            cwd: tempDir,
            encoding: "utf8",
            stdio: "pipe",
          });

          expect(result.status).toBe(0);
          expect(execFileSync("git", ["log", "-1", "--format=%B"], { cwd: tempDir, encoding: "utf8" }).trimEnd()).toBe(message);
          expect(fs.existsSync(path.join(tempDir, "pwned"))).toBe(false);
        }
      } finally {
        fs.rmSync(tempDir, { recursive: true, force: true });
      }
    });

    it("should verify no vulnerable execSync patterns remain", () => {
      // Ensure no vulnerable patterns like execSync(`git ${variable}`) exist
      const fs = require("fs");
      const path = require("path");

      const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = fs.readFileSync(scriptPath, "utf8");

      // Should not have vulnerable patterns with template literals
      // These patterns would indicate shell injection vulnerabilities:
      const vulnerablePatterns = [
        /execSync\s*\(\s*`git.*\${/, // execSync(`git ... ${variable}`)
        /execSync\s*\(\s*"git.*\${/, // execSync("git ... ${variable}")
        /execSync\s*\(\s*'git.*\${/, // execSync('git ... ${variable}')
      ];

      for (const pattern of vulnerablePatterns) {
        expect(scriptContent).not.toMatch(pattern);
      }

      // Should use safe execGitSync with args array
      expect(scriptContent).toContain("execGitSync([");
    });
  });

  describe("Cross-repository allowlist validation", () => {
    let mockCore, mockContext, mockExecGitSync, mockFs;

    beforeEach(() => {
      // Reset mocks
      mockCore = {
        info: vi.fn(),
        warning: vi.fn(),
        error: vi.fn(),
        debug: vi.fn(),
        setFailed: vi.fn(),
        setOutput: vi.fn(),
      };

      mockContext = {
        repo: {
          owner: "test-owner",
          repo: "test-repo",
        },
      };

      mockExecGitSync = vi.fn();
      mockFs = {
        existsSync: vi.fn(),
        readFileSync: vi.fn(),
        writeFileSync: vi.fn(),
        mkdirSync: vi.fn(),
        readdirSync: vi.fn(),
        statSync: vi.fn(),
        copyFileSync: vi.fn(),
      };

      // Set up global mocks
      global.core = mockCore;
      global.context = mockContext;

      // Set required env vars for main() to run
      process.env.ARTIFACT_DIR = "/tmp/test-artifact";
      process.env.MEMORY_ID = "test-memory";
      process.env.BRANCH_NAME = "memory/test";
      process.env.GH_TOKEN = "test-token";
      process.env.GITHUB_RUN_ID = "123456";
      process.env.GITHUB_WORKSPACE = "/tmp/workspace";
    });

    afterEach(() => {
      delete global.core;
      delete global.context;
      delete process.env.TARGET_REPO;
      delete process.env.REPO_MEMORY_ALLOWED_REPOS;
      delete process.env.ARTIFACT_DIR;
      delete process.env.MEMORY_ID;
      delete process.env.BRANCH_NAME;
      delete process.env.GH_TOKEN;
      delete process.env.GITHUB_RUN_ID;
      delete process.env.GITHUB_WORKSPACE;
      vi.resetModules();
    });

    it("should reject target repository not in allowlist", async () => {
      process.env.TARGET_REPO = "other-owner/other-repo";
      process.env.REPO_MEMORY_ALLOWED_REPOS = "allowed-owner/allowed-repo";

      // Mock fs to make artifact dir exist
      mockFs.existsSync.mockReturnValue(true);

      // Import and run with mocked dependencies
      const mockRequire = moduleName => {
        if (moduleName === "fs") return mockFs;
        if (moduleName === "./git_helpers.cjs") return { execGitSync: mockExecGitSync };
        return vi.requireActual(moduleName);
      };

      // Load module with mocks
      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("E004:"));
      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("not in the allowed-repos list"));
    });

    it("should allow target repository in allowlist", async () => {
      process.env.TARGET_REPO = "allowed-owner/allowed-repo";
      process.env.REPO_MEMORY_ALLOWED_REPOS = "allowed-owner/allowed-repo,other-owner/other-repo";

      // Mock fs to make artifact dir exist with no files (to avoid git operations)
      mockFs.existsSync.mockReturnValue(true);
      mockFs.readdirSync.mockReturnValue([]);

      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).not.toHaveBeenCalled();
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Memory directory not found"));
      expect(mockCore.setOutput).toHaveBeenCalledWith("save_status", "skipped");
    });

    it("should allow default repository without allowlist", async () => {
      // Default repo is test-owner/test-repo (from mockContext)
      process.env.TARGET_REPO = "test-owner/test-repo";
      // No REPO_MEMORY_ALLOWED_REPOS set

      // Mock fs to make artifact dir not exist (quick exit without error)
      mockFs.existsSync.mockReturnValue(false);

      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).not.toHaveBeenCalled();
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Memory directory not found"));
    });

    it("should reject branch name that does not start with memory/", async () => {
      // "invalid-branch" has no "/" separator and is not a known wiki branch name
      process.env.BRANCH_NAME = "invalid-branch";
      process.env.TARGET_REPO = "test-owner/test-repo";

      mockFs.existsSync.mockReturnValue(false);

      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("ERR_VALIDATION"));
      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("must be namespaced"));
      // No git operations should have been attempted
      expect(mockExecGitSync).not.toHaveBeenCalled();
    });

    it("should reject branch name memory/ with no suffix", async () => {
      // "memory/" has a slash but nothing after it – not a valid namespaced branch
      process.env.BRANCH_NAME = "memory/";
      process.env.TARGET_REPO = "test-owner/test-repo";

      mockFs.existsSync.mockReturnValue(false);

      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("ERR_VALIDATION"));
      expect(mockExecGitSync).not.toHaveBeenCalled();
    });

    it("should refuse an adaptive routing history branch, as an expression could resolve to one", async () => {
      process.env.BRANCH_NAME = "memory/adaptive-routing/triage";
      process.env.TARGET_REPO = "test-owner/test-repo";

      mockFs.existsSync.mockReturnValue(false);

      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("reserved for adaptive routing histories"));
      expect(mockExecGitSync).not.toHaveBeenCalled();
    });

    it("should accept custom branch-prefix branches like campaigns/metrics", () => {
      // The Go compiler supports custom branch-prefix values (e.g. "campaigns") so
      // generated branch names like "campaigns/metrics" must pass validation.
      const nodeFs = require("fs");
      const nodePath = require("path");

      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Must use a general namespacing check, not a hard-coded "memory/" prefix
      expect(scriptContent).toContain("isNamespaced");
      expect(scriptContent).toContain("isKnownWikiBranch");
      // Must NOT hard-code "memory/" as the only valid prefix
      expect(scriptContent).not.toContain('must start with "memory/"');
    });

    it("should accept wiki branch names (master, main, gh-pages) only for wiki repos", () => {
      // Wiki memory uses bare branch names ("master" by default). The compiler always
      // appends ".wiki" to TARGET_REPO for wiki memory, so the cross-validation check
      // must confirm that known wiki branch names are rejected for non-wiki repos.
      const nodeFs = require("fs");
      const nodePath = require("path");

      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      expect(scriptContent).toContain('"master"');
      expect(scriptContent).toContain('"main"');
      expect(scriptContent).toContain('"gh-pages"');
      // Must perform the wiki-repo cross-check
      expect(scriptContent).toContain("isWikiRepo");
      expect(scriptContent).toContain('.endsWith(".wiki")');
      expect(scriptContent).toContain("isKnownWikiBranch && !isWikiRepo");
    });

    it("should reject known wiki branch name for a non-wiki target repo", async () => {
      // The compiler only generates wiki branch names when wiki: true, in which case
      // TARGET_REPO is appended with ".wiki".  If someone passes TARGET_REPO without
      // ".wiki" but uses "master" as the branch, that would push to the default branch
      // of the main repository – this must be blocked.
      process.env.BRANCH_NAME = "master";
      process.env.TARGET_REPO = "test-owner/test-repo"; // no ".wiki" suffix

      mockFs.existsSync.mockReturnValue(false);

      vi.doMock("fs", () => mockFs);
      vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

      const { main } = await import("./push_repo_memory.cjs");
      await main();

      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("ERR_VALIDATION"));
      expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining('must end with ".wiki"'));
      // No git operations should have been attempted
      expect(mockExecGitSync).not.toHaveBeenCalled();
    });

    it("should propagate git fetch authentication failure instead of silently creating orphan branch", async () => {
      // Regression: a transient network / auth error during fetch must NOT fall
      // through to orphan-branch creation – it must surface as a workflow failure.
      //
      // Since vi.doMock cannot intercept CJS require() calls for git_helpers.cjs
      // in this test environment, we rely on real git (which will fail with an
      // auth/network error for a non-existent repo/token) to exercise the path.
      const nodeFs = require("fs");
      const nodePath = require("path");
      const os = require("os");

      // Create a real artifact directory so fs.existsSync passes
      const tmpArtifactDir = nodeFs.mkdtempSync(nodePath.join(os.tmpdir(), "gh-aw-art-"));
      process.env.ARTIFACT_DIR = tmpArtifactDir;
      process.env.TARGET_REPO = "test-owner/test-repo";

      try {
        vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

        const { main } = await import("./push_repo_memory.cjs");
        await main();

        // Real git fetch with an invalid token returns an auth / network error,
        // not "couldn't find remote ref". The discrimination logic must rethrow
        // that error so the outer catch calls core.setFailed.
        expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("Failed to checkout branch"));
        // Must NOT have proceeded to orphan-branch creation
        const orphanCallMade = mockExecGitSync.mock.calls.some(([args]) => Array.isArray(args) && args.includes("--orphan"));
        expect(orphanCallMade).toBe(false);
      } finally {
        nodeFs.rmSync(tmpArtifactDir, { recursive: true, force: true });
      }
    }, 60_000);

    it("should discriminate between missing-branch and auth/network fetch failures (source check)", () => {
      // Verifies that the fetch-error handler inspects the error message and
      // only falls through to orphan-branch creation when git reports a
      // "missing ref" – not on auth or network failures.
      const nodeFs = require("fs");
      const nodePath = require("path");

      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Must define an isMissingBranch guard in the fetch-error handler
      expect(scriptContent).toContain("isMissingBranch");
      // Must detect git's canonical "missing branch" message
      expect(scriptContent).toContain("couldn't find remote ref");
      expect(scriptContent).toContain("remote branch .* not found");
      // Must rethrow non-missing-branch errors rather than silently creating an
      // orphan branch
      expect(scriptContent).toContain("if (!isMissingBranch)");
      expect(scriptContent).toContain("throw fetchError");
    });
  });
});

describe("push_repo_memory.cjs - FILE_GLOB_FILTER validation", () => {
  let mockCore, mockContext, mockFs, mockExecGitSync;

  beforeEach(() => {
    mockCore = {
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      debug: vi.fn(),
      setFailed: vi.fn(),
      setOutput: vi.fn(),
    };
    mockContext = { repo: { owner: "test-owner", repo: "test-repo" } };
    mockExecGitSync = vi.fn();
    mockFs = {
      existsSync: vi.fn().mockReturnValue(false),
      readFileSync: vi.fn(),
      writeFileSync: vi.fn(),
      mkdirSync: vi.fn(),
      readdirSync: vi.fn(),
      statSync: vi.fn(),
      copyFileSync: vi.fn(),
    };

    global.core = mockCore;
    global.context = mockContext;

    process.env.ARTIFACT_DIR = "/tmp/test-artifact";
    process.env.MEMORY_ID = "test-memory";
    process.env.BRANCH_NAME = "memory/test";
    process.env.GH_TOKEN = "test-token";
    process.env.GITHUB_RUN_ID = "123456";
    process.env.GITHUB_WORKSPACE = "/tmp/workspace";
    process.env.TARGET_REPO = "test-owner/test-repo";
  });

  afterEach(() => {
    delete global.core;
    delete global.context;
    delete process.env.ARTIFACT_DIR;
    delete process.env.MEMORY_ID;
    delete process.env.BRANCH_NAME;
    delete process.env.GH_TOKEN;
    delete process.env.GITHUB_RUN_ID;
    delete process.env.GITHUB_WORKSPACE;
    delete process.env.TARGET_REPO;
    delete process.env.FILE_GLOB_FILTER;
    vi.resetModules();
  });

  it("should reject FILE_GLOB_FILTER patterns starting with /", async () => {
    process.env.FILE_GLOB_FILTER = "/etc/passwd";

    vi.doMock("fs", () => mockFs);
    vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

    const { main } = await import("./push_repo_memory.cjs");
    await main();

    expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining('"/etc/passwd"'));
    expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("must not start with"));
    expect(mockExecGitSync).not.toHaveBeenCalled();
  });

  it("should reject when any pattern in a multi-pattern filter starts with /", async () => {
    process.env.FILE_GLOB_FILTER = "*.json /absolute/path.md";

    vi.doMock("fs", () => mockFs);
    vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

    const { main } = await import("./push_repo_memory.cjs");
    await main();

    expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining('"/absolute/path.md"'));
    expect(mockCore.setFailed).toHaveBeenCalledWith(expect.stringContaining("must not start with"));
  });

  it("should accept valid slashless patterns without error", async () => {
    process.env.FILE_GLOB_FILTER = "*.json *.md";

    // Artifact dir doesn't exist → quick exit, no setFailed
    mockFs.existsSync.mockReturnValue(false);

    vi.doMock("fs", () => mockFs);
    vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

    const { main } = await import("./push_repo_memory.cjs");
    await main();

    expect(mockCore.setFailed).not.toHaveBeenCalled();
    expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Memory directory not found"));
  });

  it("should accept valid subfolder-scoped patterns without error", async () => {
    process.env.FILE_GLOB_FILTER = "metrics/** data/**";

    mockFs.existsSync.mockReturnValue(false);

    vi.doMock("fs", () => mockFs);
    vi.doMock("./git_helpers.cjs", () => ({ execGitSync: mockExecGitSync }));

    const { main } = await import("./push_repo_memory.cjs");
    await main();

    expect(mockCore.setFailed).not.toHaveBeenCalled();
  });
});

describe("push_repo_memory.cjs - changed-file limit checks", () => {
  it("should enforce MAX_FILE_COUNT against changed files, not scanned wiki file count (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    expect(scriptContent).toContain("changedFileCount");
    expect(scriptContent).toContain('["status", "--porcelain"]');
    expect(scriptContent).toContain('statusArgs.push("--", ...literalPathspecs)');
    expect(scriptContent).toContain("Too many changed files");
    expect(scriptContent).not.toContain("if (filesToCopy.length > maxFileCount)");
    expect(scriptContent).toContain("if (changedFileCount > maxFileCount)");
  });

  it("should fail when formatting expands a JSON file beyond MAX_FILE_SIZE (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const helperPath = nodePath.join(import.meta.dirname, "memory_custom_validation.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");
    const helperContent = nodeFs.readFileSync(helperPath, "utf8");

    expect(scriptContent).toContain("formatJSONFiles(destMemoryPath, maxFileSize, isEligibleFile)");
    expect(helperContent).toContain('Buffer.byteLength(formatted, "utf8")');
    expect(helperContent).toContain("Formatted JSON exceeds max file size");
  });
});

describe("push_repo_memory.cjs - ledger compaction ownership", () => {
  it("does not compact ledgers in the agent persistence path (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // Ledger compaction is owned by Agentic Maintenance (plan/apply jobs), never by agent runs.
    expect(scriptContent).not.toContain("LEDGER_COMPACTION_OPTIONS_B64");
    expect(scriptContent).not.toContain(".compact(");
    expect(scriptContent).not.toContain("ledger_compaction");
  });

  it("treats agent-supplied compaction state as untrusted", () => {
    expect(isUntrustedLedgerArtifact("ledger/compaction/state.json", new Set())).toBe(true);
  });
});

describe("push_repo_memory.cjs - allowed-extensions persistence filter (regression: notes.json.new)", () => {
  it("filters ineligible files before validation/upload instead of hard-failing on them (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // Allowed-extensions and file-glob must both be applied as persistence filters
    // via the shared eligibility helper, before size/count/patch/custom validation.
    expect(scriptContent).toContain("isMemoryFileEligible(relativeFilePath, allowedExtensions, compiledPatterns)");
    expect(scriptContent).toContain('require("./memory_file_eligibility.cjs")');

    // The old behavior — validating the whole source directory after scanning and
    // hard-failing the job (e.g. for a leftover "notes.json.new" file) — must be gone.
    // Disallowed files are filtered out during the scan (never copied/pushed) instead.
    expect(scriptContent).not.toContain('validateMemoryFiles(sourceMemoryPath, "repo", allowedExtensions)');
  });

  it("does not fail with no eligible files, and reports a no-op instead (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    expect(scriptContent).toContain("if (filesToCopy.length === 0 && !formatJSON)");
    expect(scriptContent).toContain("No eligible files to copy from artifact");
  });

  it.each([false, true])("preserves sibling files through validation and concurrent-head retries (format-json: %s)", async formatJSON => {
    const rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-shared-"));
    const remoteDir = path.join(rootDir, "remote.git");
    const workspaceDir = path.join(rootDir, "workspace");
    const otherDir = path.join(rootDir, "other");
    const artifactDir = path.join(rootDir, "artifact");
    const branchName = "memory/shared";
    const core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn() };
    const git = (args, cwd = workspaceDir) => execFileSync("git", args, { cwd, encoding: "utf8", stdio: "pipe" });
    const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
    const require = createRequire(import.meta.url);
    const module = { exports: {} };
    const siblingContent = '{"id":"sibling"}\n';
    const siblingJSON = '{"sibling":true}';
    let remoteHead;

    try {
      fs.mkdirSync(workspaceDir);
      fs.mkdirSync(artifactDir);
      git(["init", "--bare", remoteDir]);
      git(["init", "-b", branchName]);
      git(["config", "user.name", "test"]);
      git(["config", "user.email", "test@example.com"]);
      fs.writeFileSync(path.join(workspaceDir, "grounding-old.jsonl"), siblingContent);
      fs.writeFileSync(path.join(workspaceDir, "sibling.json"), siblingJSON);
      fs.writeFileSync(path.join(workspaceDir, "jailbreak-old.jsonl"), '{"id":"old"}\n');
      fs.writeFileSync(path.join(workspaceDir, "jailbreak-state.json"), '{"old":true}');
      git(["add", "."]);
      git(["commit", "-m", "base"]);
      git(["remote", "add", "origin", remoteDir]);
      git(["push", "origin", branchName]);
      git(["checkout", "-b", "main"]);
      fs.writeFileSync(path.join(artifactDir, "jailbreak-new.jsonl"), '{"id":"new"}\n');
      fs.writeFileSync(path.join(artifactDir, "ignored.bin"), "ignored");

      const pushSignedCommits = vi.fn(async ({ cwd, baseRef, gitAuthEnv }) => {
        if (pushSignedCommits.mock.calls.length === 1) {
          git(["clone", "--branch", branchName, remoteDir, otherDir]);
          git(["config", "user.name", "test"], otherDir);
          git(["config", "user.email", "test@example.com"], otherDir);
          fs.writeFileSync(path.join(otherDir, "grounding-concurrent.jsonl"), '{"id":"concurrent"}\n');
          git(["add", "."], otherDir);
          git(["commit", "-m", "concurrent"], otherDir);
          git(["push", "origin", "HEAD"], otherDir);
          remoteHead = git(["rev-parse", "HEAD"], otherDir).trim();
          const changedPaths = git(["diff", "--name-only", `${baseRef}..HEAD`], cwd)
            .trim()
            .split("\n");
          expect(changedPaths).toEqual(formatJSON ? ["jailbreak-new.jsonl", "jailbreak-state.json"] : ["jailbreak-new.jsonl"]);
          throw new Error("ERR_API: stale head");
        }
        expect(git(["status", "--porcelain"], cwd)).toBe("");
        expect(fs.readFileSync(path.join(cwd, "grounding-old.jsonl"), "utf8")).toBe(siblingContent);
        expect(fs.readFileSync(path.join(cwd, "sibling.json"), "utf8")).toBe(siblingJSON);
        expect(baseRef).toBe(remoteHead);
        expect(git(["rev-list", "--count", `${remoteHead}..HEAD`], cwd).trim()).toBe("1");
        expect(fs.existsSync(path.join(cwd, "grounding-concurrent.jsonl"))).toBe(true);
        expect(gitAuthEnv).toEqual({ REPO_MEMORY_TEST_AUTH: "present" });
        return "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
      });
      const execGitSync = (args, options = {}) => {
        const localArgs = [...args];
        if (args[0] === "fetch") localArgs[1] = remoteDir;
        if (args[0] === "remote" && args[1] === "set-url") localArgs[3] = remoteDir;
        const result = git(localArgs, options.cwd || workspaceDir);
        if (args[0] === "rebase") {
          expect(options.env?.REPO_MEMORY_TEST_ENV).toBe("preserved");
          expect(options.env?.REPO_MEMORY_TEST_AUTH).toBe("present");
        }
        return result;
      };
      const mocks = {
        "./git_helpers.cjs": { execGitSync },
        "./git_auth_helpers.cjs": { getGitAuthEnv: () => ({ REPO_MEMORY_TEST_AUTH: "present" }) },
        "./push_signed_commits.cjs": { pushSignedCommits },
      };
      vm.runInNewContext(fs.readFileSync(scriptPath, "utf8"), {
        require: id => mocks[id] || require(id),
        module,
        core,
        context: { repo: { owner: "owner", repo: "repo" } },
        github: {},
        exec: {
          getExecOutput: async () => ({ stdout: `${remoteHead}\trefs/heads/${branchName}\n` }),
        },
        setTimeout: callback => callback(),
        process: {
          env: {
            ARTIFACT_DIR: artifactDir,
            GITHUB_WORKSPACE: workspaceDir,
            MEMORY_ID: "test",
            TARGET_REPO: "owner/repo",
            BRANCH_NAME: branchName,
            GH_TOKEN: "test-token",
            FILE_GLOB_FILTER: "jailbreak-*.jsonl jailbreak-*.json",
            ALLOWED_EXTENSIONS: '[".jsonl", ".json"]',
            FORMAT_JSON: String(formatJSON),
            REPO_MEMORY_TEST_ENV: "preserved",
            VALIDATION_SCRIPT_B64: Buffer.from(
              `
              const names = fs.readdirSync(memoryRoot).sort();
              if (names.join() !== "jailbreak-new.jsonl,jailbreak-old.jsonl,jailbreak-state.json") throw new Error("incorrect validation scope");
              if (${formatJSON} && !fs.readFileSync(path.join(memoryRoot, "jailbreak-state.json"), "utf8").includes("\\n")) throw new Error("not normalized");
            `
            ).toString("base64"),
          },
        },
      });

      await module.exports.main();

      expect(core.setFailed).not.toHaveBeenCalled();
      expect(pushSignedCommits).toHaveBeenCalledTimes(2);
      expect(core.setOutput).toHaveBeenLastCalledWith("save_status", "saved");
      expect(git(["status", "--porcelain"])).toBe("");
      expect(fs.existsSync(path.join(workspaceDir, "ignored.bin"))).toBe(false);
    } finally {
      fs.rmSync(rootDir, { recursive: true, force: true });
    }
  });

  describe("behavioral: scanDirectory's inline eligibility check against real fixtures", () => {
    // push_repo_memory.cjs cannot be driven end-to-end through main() in this test
    // environment: it needs a successful `git fetch`/checkout before scanDirectory
    // runs, and vi.doMock cannot intercept CJS require() calls for git_helpers.cjs
    // here (see "should propagate git fetch authentication failure..." above, which
    // documents the same limitation). So this test drives the *actual* eligibility
    // helpers push_repo_memory.cjs's scanDirectory calls inline (isMemoryFileEligible,
    // compileFileGlobPatterns, both imported for real, not mocked) against a real
    // artifact directory on disk, mirroring the exact scan loop in the script.
    const nodeFs = require("fs");
    const nodePath = require("path");
    const os = require("os");

    let artifactDir;

    beforeEach(() => {
      artifactDir = nodeFs.mkdtempSync(nodePath.join(os.tmpdir(), "push-repo-memory-scan-"));
    });

    afterEach(() => {
      nodeFs.rmSync(artifactDir, { recursive: true, force: true });
    });

    /** Mirrors the scanDirectory() walk in push_repo_memory.cjs, real fs + real eligibility helpers. */
    async function scanEligibleFiles(dirPath, allowedExtensions, fileGlobFilter) {
      const { compileFileGlobPatterns, isMemoryFileEligible } = await import("./memory_file_eligibility.cjs");
      const { compiledPatterns } = compileFileGlobPatterns(fileGlobFilter);
      const kept = [];
      const filteredOut = [];
      (function walk(dir, relativePath = "") {
        for (const entry of nodeFs.readdirSync(dir, { withFileTypes: true })) {
          const fullPath = nodePath.join(dir, entry.name);
          const relativeFilePath = relativePath ? nodePath.join(relativePath, entry.name) : entry.name;
          if (entry.isDirectory()) {
            walk(fullPath, relativeFilePath);
          } else if (entry.isFile()) {
            const eligibility = isMemoryFileEligible(relativeFilePath, allowedExtensions, compiledPatterns);
            if (eligibility.eligible) {
              kept.push(relativeFilePath.replace(/\\/g, "/"));
            } else {
              filteredOut.push(relativeFilePath.replace(/\\/g, "/"));
            }
          }
        }
      })(dirPath);
      return { kept, filteredOut };
    }

    it("filters out a disallowed-extension file and keeps the eligible one (notes.json.new regression)", async () => {
      nodeFs.writeFileSync(nodePath.join(artifactDir, "notes.json"), "{}");
      nodeFs.writeFileSync(nodePath.join(artifactDir, "notes.json.new"), "{}");

      const { kept, filteredOut } = await scanEligibleFiles(artifactDir, [".json"], "");

      expect(kept).toEqual(["notes.json"]);
      expect(filteredOut).toEqual(["notes.json.new"]);
    });

    it("filters out every file when none are eligible, leaving nothing to copy", async () => {
      nodeFs.writeFileSync(nodePath.join(artifactDir, "notes.json.new"), "{}");

      const { kept, filteredOut } = await scanEligibleFiles(artifactDir, [".json"], "");

      expect(kept).toEqual([]);
      expect(filteredOut).toEqual(["notes.json.new"]);
    });
  });
});

// ──────────────────────────────────────────────────────────────────────────────
// Signed-commit push tests
// Verifies that push_repo_memory delegates to pushSignedCommits (GraphQL-based
// signed commits) instead of plain git push.
// ──────────────────────────────────────────────────────────────────────────────

describe("push_repo_memory.cjs - signed commit push (pushSignedCommits delegation)", () => {
  it("should import and call pushSignedCommits instead of plain git push (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");

    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // Must require the shared signed-commit helper
    expect(scriptContent).toContain('require("./push_signed_commits.cjs")');
    expect(scriptContent).toContain("pushSignedCommits");

    // Must capture remote HEAD SHA before making the local commit
    expect(scriptContent).toContain("baseRef");
    expect(scriptContent).toContain('rev-parse", "HEAD"');

    // Must configure origin remote so pushSignedCommits can resolve the remote branch
    expect(scriptContent).toContain('"remote", "set-url"');
    expect(scriptContent).toContain("getGitAuthEnv");

    // Must use GitHub client (global `github`) from @actions/github-script
    expect(scriptContent).toContain("githubClient: github");

    // Must NOT use a plain git push as the primary push mechanism
    // (only the retry-pull helper uses repoUrlWithToken)
    expect(scriptContent).not.toContain('"push", repoUrlWithToken');

    // Must include a GH013 detection message
    expect(scriptContent).toContain("GH013");
    expect(scriptContent).toContain("verified (signed) commits");
  });

  describe("pushSignedCommits integration - source checks", () => {
    it("should capture baseRef from rev-parse HEAD after checkout and pass it to pushSignedCommits", () => {
      const nodeFs = require("fs");
      const nodePath = require("path");
      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Must capture remote HEAD SHA after checkout for the rev-list base
      expect(scriptContent).toContain('"rev-parse", "HEAD"');
      // baseRef variable must be assigned the result and trimmed
      expect(scriptContent).toContain("baseRef =");
      expect(scriptContent).toContain(".trim()");
      // Must be threaded through to pushSignedCommits
      expect(scriptContent).toContain("baseRef: currentBaseRef");
    });

    it("should configure origin remote URL to target repo (without embedded token) before calling pushSignedCommits", () => {
      const nodeFs = require("fs");
      const nodePath = require("path");
      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Must update origin via execGitSync args array (not shell string)
      expect(scriptContent).toContain('"remote", "set-url"');
      // Must pass owner and repo separately to pushSignedCommits
      expect(scriptContent).toContain("owner: targetOwner");
      expect(scriptContent).toContain("repo: targetRepoName");
      // Must pass the global github client
      expect(scriptContent).toContain("githubClient: github");
      // Must pass gitAuthEnv for the git-push fallback
      expect(scriptContent).toContain("gitAuthEnv: getGitAuthEnv(ghToken)");
    });

    it("should refresh baseRef via ls-remote on retry when pushSignedCommits fails", () => {
      const nodeFs = require("fs");
      const nodePath = require("path");
      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Must query ls-remote on retry to get the latest remote HEAD
      expect(scriptContent).toContain('"ls-remote"');
      expect(scriptContent).toContain("currentBaseRef");
      // Must assign the fresh remote HEAD to currentBaseRef before retrying
      expect(scriptContent).toContain("currentBaseRef = remoteHead");
      // Must keep the retry loop with exponential backoff
      expect(scriptContent).toContain("BASE_DELAY_MS * Math.pow(2, attempt)");
    });

    it("refreshes retry base with Git environment credentials and no tokenized URL", async () => {
      const repoDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-auth-ls-remote-"));
      const baseRef = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
      const retryRepoUrl = "authenticated-retry-url";
      const pushSignedCommitsFn = vi.fn().mockRejectedValueOnce(new Error("ERR_API: stale head")).mockResolvedValueOnce(undefined);
      const execGetExecOutput = vi.fn().mockResolvedValue({ stdout: `${baseRef}\trefs/heads/memory/test\n` });
      global.core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), setFailed: vi.fn() };

      try {
        execSync("git init && git remote add origin https://github.com/owner/repo.git", { cwd: repoDir, stdio: "pipe" });
        await pushRepoMemoryChangesWithRetry({
          githubClient: {},
          targetOwner: "owner",
          targetRepoName: "repo",
          targetRepo: "owner/repo",
          branchName: "memory/test",
          baseRef,
          workspaceDir: repoDir,
          ghToken: "token",
          serverHost: "github.com",
          pushSignedCommitsFn,
          repoUrlForRetry: retryRepoUrl,
          execGetExecOutput,
          sleepFn: vi.fn(),
        });

        expect(execGetExecOutput).toHaveBeenCalledWith("git", ["ls-remote", retryRepoUrl, "refs/heads/memory/test"], {
          cwd: repoDir,
          env: {
            GIT_CONFIG_COUNT: "1",
            GIT_CONFIG_KEY_0: `http.${(process.env.GITHUB_SERVER_URL || "https://github.com").replace(/\/$/, "")}/.extraheader`,
            GIT_CONFIG_VALUE_0: `Authorization: basic ${Buffer.from("x-access-token:token").toString("base64")}`,
          },
          silent: true,
        });
        expect(pushSignedCommitsFn).toHaveBeenCalledTimes(2);
        expect(global.core.setFailed).not.toHaveBeenCalled();
      } finally {
        delete global.core;
        fs.rmSync(repoDir, { recursive: true, force: true });
      }
    });

    it("should fail deterministic validation errors without retrying", async () => {
      const repoDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-validation-"));
      const setFailed = vi.fn();
      const summary = {
        addRaw: vi.fn(),
        write: vi.fn(),
      };
      const previousGitHubToken = process.env.GH_TOKEN;
      process.env.GH_TOKEN = "not-a-real-token";
      const pushSignedCommitsFn = vi.fn().mockRejectedValue(new Error("ERR_VALIDATION: merge commit detected with not-a-real-token"));
      global.core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), setFailed, summary };
      try {
        execSync("git init && git remote add origin https://github.com/owner/repo.git", { cwd: repoDir, stdio: "pipe" });
        const pushed = await pushRepoMemoryChangesWithRetry({
          githubClient: {},
          targetOwner: "owner",
          targetRepoName: "repo",
          targetRepo: "owner/repo",
          branchName: "memory/test",
          baseRef: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
          workspaceDir: repoDir,
          ghToken: "token",
          serverHost: "github.com",
          pushSignedCommitsFn,
          execGetExecOutput: vi.fn(),
          sleepFn: vi.fn(),
        });

        expect(pushSignedCommitsFn).toHaveBeenCalledTimes(1);
        expect(pushed).toBe(false);
        expect(setFailed).toHaveBeenCalledWith("Failed to push changes: ERR_VALIDATION: merge commit detected with [REDACTED]");
        expect(global.core.info).toHaveBeenCalledWith("Repo-memory push failed: Failed to push changes: ERR_VALIDATION: merge commit detected with [REDACTED]");
        expect(summary.addRaw).not.toHaveBeenCalled();
        expect(isDeterministicPushValidationError("ERR_VALIDATION: policy violation")).toBe(true);
      } finally {
        if (previousGitHubToken === undefined) {
          delete process.env.GH_TOKEN;
        } else {
          process.env.GH_TOKEN = previousGitHubToken;
        }
        delete global.core;
        fs.rmSync(repoDir, { recursive: true, force: true });
      }
    });

    it("should stop if refreshed-head reconciliation fails", async () => {
      const repoDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-reconcile-fail-"));
      const setFailed = vi.fn();
      const pushSignedCommitsFn = vi.fn().mockRejectedValue(new Error("ERR_API: stale head"));
      global.core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), setFailed };
      try {
        execSync("git init && git remote add origin https://github.com/owner/repo.git", { cwd: repoDir, stdio: "pipe" });
        await pushRepoMemoryChangesWithRetry({
          githubClient: {},
          targetOwner: "owner",
          targetRepoName: "repo",
          targetRepo: "owner/repo",
          branchName: "memory/test",
          baseRef: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
          workspaceDir: repoDir,
          ghToken: "token",
          serverHost: "github.com",
          pushSignedCommitsFn,
          repoUrlForRetry: path.join(repoDir, "missing-remote.git"),
          execGetExecOutput: vi.fn().mockResolvedValue({ stdout: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb\trefs/heads/memory/test\n" }),
          sleepFn: vi.fn(),
        });

        expect(pushSignedCommitsFn).toHaveBeenCalledTimes(1);
        expect(setFailed).toHaveBeenCalledWith(expect.stringContaining("Failed to reconcile repo-memory changes onto refreshed head before retry"));
      } finally {
        delete global.core;
        fs.rmSync(repoDir, { recursive: true, force: true });
      }
    });

    it("retries a non-fast-forward push by rebasing onto the refreshed head and preserving both JSONL rows", async () => {
      const rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-race-"));
      const remoteDir = path.join(rootDir, "remote.git");
      const seedDir = path.join(rootDir, "seed");
      const workspaceDir = path.join(rootDir, "workspace");
      const otherDir = path.join(rootDir, "other");
      const branchName = "memory/test";
      const delays = [];
      const pushBases = [];
      global.core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), setFailed: vi.fn() };
      const randomSpy = vi.spyOn(Math, "random").mockReturnValue(0.5);

      try {
        execSync(`git init --bare "${remoteDir}"`, { stdio: "pipe" });
        execSync(`git init -b "${branchName}" "${seedDir}"`, { stdio: "pipe" });
        execSync("git config user.name test && git config user.email test@example.com", { cwd: seedDir, stdio: "pipe" });
        fs.writeFileSync(path.join(seedDir, "history.jsonl"), '{"id":"base"}\n');
        execSync("git add history.jsonl && git commit -m base", { cwd: seedDir, stdio: "pipe" });
        execSync(`git remote add origin "${remoteDir}" && git push origin "${branchName}"`, { cwd: seedDir, stdio: "pipe" });

        execSync(`git clone --branch "${branchName}" "${remoteDir}" "${workspaceDir}"`, { stdio: "pipe" });
        execSync("git config user.name test && git config user.email test@example.com", { cwd: workspaceDir, stdio: "pipe" });
        const baseRef = execSync("git rev-parse HEAD", { cwd: workspaceDir, encoding: "utf8" }).trim();
        fs.appendFileSync(path.join(workspaceDir, "history.jsonl"), '{"id":"local"}\n');
        execSync("git commit -am local", { cwd: workspaceDir, stdio: "pipe" });

        execSync(`git clone --branch "${branchName}" "${remoteDir}" "${otherDir}"`, { stdio: "pipe" });
        execSync("git config user.name test && git config user.email test@example.com", { cwd: otherDir, stdio: "pipe" });
        fs.appendFileSync(path.join(otherDir, "history.jsonl"), '{"id":"remote"}\n');
        execSync("git commit -am remote && git push origin HEAD", { cwd: otherDir, stdio: "pipe" });
        const remoteHead = execSync("git rev-parse HEAD", { cwd: otherDir, encoding: "utf8" }).trim();

        const pushSignedCommitsFn = vi.fn(async ({ baseRef: receivedBaseRef, cwd }) => {
          pushBases.push(receivedBaseRef);
          if (pushBases.length === 1) {
            execFileSync("git", ["push", "origin", branchName], { cwd, stdio: "pipe" });
          }

          const revList = execSync(`git rev-list --parents ${remoteHead}..HEAD`, { cwd, encoding: "utf8" }).trim();
          const rows = fs.readFileSync(path.join(cwd, "history.jsonl"), "utf8").trim().split("\n");
          expect(revList.split(/\s+/)).toHaveLength(2);
          expect(rows).toEqual(['{"id":"base"}', '{"id":"remote"}', '{"id":"local"}']);
          execFileSync("git", ["push", "origin", branchName], { cwd, stdio: "pipe" });
        });

        await pushRepoMemoryChangesWithRetry({
          githubClient: {},
          targetOwner: "owner",
          targetRepoName: "repo",
          targetRepo: "owner/repo",
          branchName,
          baseRef,
          workspaceDir,
          ghToken: "token",
          serverHost: "github.com",
          pushSignedCommitsFn,
          repoUrlForRetry: remoteDir,
          originUrlForPush: remoteDir,
          execGetExecOutput: async (command, args, options) => ({
            stdout: execFileSync(command, args, { cwd: options.cwd, encoding: "utf8" }),
            stderr: "",
            exitCode: 0,
          }),
          sleepFn: async delay => delays.push(delay),
        });

        expect(pushSignedCommitsFn).toHaveBeenCalledTimes(2);
        expect(pushBases).toEqual([baseRef, remoteHead]);
        expect(delays).toEqual([501]);
        expect(global.core.setFailed).not.toHaveBeenCalled();
        expect(global.core.warning).toHaveBeenCalledWith(expect.stringContaining("fetch first"));
        expect(execFileSync("git", ["--git-dir", remoteDir, "show", `${branchName}:history.jsonl`], { encoding: "utf8" })).toBe('{"id":"base"}\n{"id":"remote"}\n{"id":"local"}\n');
      } finally {
        randomSpy.mockRestore();
        delete global.core;
        fs.rmSync(rootDir, { recursive: true, force: true });
      }
    }, 30_000);

    it("should retry at least 10 times with capped full-jitter backoff (regression guard)", () => {
      const nodeFs = require("fs");
      const nodePath = require("path");
      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Concurrent writers converge through this retry loop (no concurrency group),
      // so the attempt budget must stay high enough for realistic fan-out.
      const maxRetriesMatch = scriptContent.match(/const MAX_RETRIES = (\d+);/);
      expect(maxRetriesMatch).not.toBeNull();
      expect(Number(maxRetriesMatch[1])).toBeGreaterThanOrEqual(10);

      // Backoff must be capped and jittered so retries of many runs spread out.
      expect(scriptContent).toContain("const MAX_DELAY_MS");
      expect(scriptContent).toContain("Math.min(MAX_DELAY_MS, BASE_DELAY_MS * Math.pow(2, attempt))");
      expect(scriptContent).toContain("Math.random() * ceiling");
    });

    it("should surface a clear GH013 error message when signed-commit push is rejected (regression guard)", () => {
      const nodeFs = require("fs");
      const nodePath = require("path");
      const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
      const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

      // Must detect GH013 / "Commits must have verified signatures" rejection
      expect(scriptContent).toContain("GH013");
      expect(scriptContent).toContain("must have verified signatures");
      // Must emit an actionable error message that mentions the cause and fix
      expect(scriptContent).toContain("verified (signed) commits");
      expect(scriptContent).toContain("repo-memory:");
      // Must include guidance about unsupported file types in the fallback message
      expect(scriptContent).toContain("symlinks");
    });
  });
});

describe("push_repo_memory.cjs - concurrent merge policy", () => {
  it("keeps rows from both sides of a conflicting JSONL merge", () => {
    const repoDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-jsonl-merge-"));
    global.core = { debug: vi.fn(), error: vi.fn() };

    try {
      execSync("git init -b memory/test", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.name test", { cwd: repoDir });
      execSync("git config user.email test@example.com", { cwd: repoDir });

      fs.writeFileSync(path.join(repoDir, "history.jsonl"), '{"id":"base"}\n');
      execSync("git add history.jsonl && git commit -m base", { cwd: repoDir, stdio: "pipe" });

      execSync("git switch -c remote-change", { cwd: repoDir, stdio: "pipe" });
      fs.appendFileSync(path.join(repoDir, "history.jsonl"), '{"id":"remote"}\n');
      execSync("git commit -am remote", { cwd: repoDir, stdio: "pipe" });

      execSync("git switch memory/test", { cwd: repoDir, stdio: "pipe" });
      fs.appendFileSync(path.join(repoDir, "history.jsonl"), '{"id":"local"}\n');
      execSync("git commit -am local", { cwd: repoDir, stdio: "pipe" });

      configureRepoMemoryMergePolicy(repoDir);
      execSync("git merge --no-edit -X ours remote-change", { cwd: repoDir, stdio: "pipe" });

      const rows = fs.readFileSync(path.join(repoDir, "history.jsonl"), "utf8").trim().split("\n");
      expect(rows).toHaveLength(3);
      expect(rows).toContain('{"id":"base"}');
      expect(rows).toContain('{"id":"local"}');
      expect(rows).toContain('{"id":"remote"}');
    } finally {
      delete global.core;
      fs.rmSync(repoDir, { recursive: true, force: true });
    }
  });

  it("configures the merge policy before the retry rebase, in its own try/catch (source check)", () => {
    const scriptPath = path.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = fs.readFileSync(scriptPath, "utf8");

    const policyIndex = scriptContent.indexOf("configureRepoMemoryMergePolicy(workspaceDir)");
    const rebaseIndex = scriptContent.indexOf("execGitSync(rebaseArgs");

    // The merge policy must be wired into the retry path and run before the rebase
    expect(policyIndex).toBeGreaterThan(-1);
    expect(rebaseIndex).toBeGreaterThan(-1);
    expect(policyIndex).toBeLessThan(rebaseIndex);

    // A merge-policy failure must be reported distinctly instead of being
    // swallowed by the generic rebase-reconciliation message
    const between = scriptContent.slice(policyIndex, rebaseIndex);
    expect(between).toContain("catch (mergePolicyError)");
    expect(between).toContain("core.warning");
    expect(between).not.toContain("Failed to reconcile repo-memory changes");
  });
});

describe("push_repo_memory.cjs - overlapping runs keep each other's rows", () => {
  const branchName = "memory/test";
  const tokenUrl = "https://x-access-token:test-token@example.test/owner/repo.git";
  const originUrl = "https://example.test/owner/repo.git";

  /**
   * A local bare repository stands in for GitHub. Git's url.insteadOf sends the
   * URLs push_repo_memory builds for example.test to it.
   *
   * @param {Record<string, string>} files
   */
  function createMemoryBranch(files) {
    const rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "repo-memory-overlap-"));
    const remoteDir = path.join(rootDir, "remote.git");
    const otherRunDir = path.join(rootDir, "other-run");
    const env = {
      ...process.env,
      HOME: rootDir,
      GIT_CONFIG_NOSYSTEM: "1",
      GIT_CONFIG_COUNT: "5",
      GIT_CONFIG_KEY_0: `url.${remoteDir}.insteadOf`,
      GIT_CONFIG_VALUE_0: tokenUrl,
      GIT_CONFIG_KEY_1: `url.${remoteDir}.insteadOf`,
      GIT_CONFIG_VALUE_1: originUrl,
      GIT_CONFIG_KEY_2: "user.name",
      GIT_CONFIG_VALUE_2: "test",
      GIT_CONFIG_KEY_3: "user.email",
      GIT_CONFIG_VALUE_3: "test@example.com",
      GIT_CONFIG_KEY_4: "core.autocrlf",
      GIT_CONFIG_VALUE_4: "false",
    };
    /** @param {string[]} args @param {string} [cwd] */
    const git = (args, cwd = rootDir) => execFileSync("git", args, { cwd, env, encoding: "utf8" });
    /** @param {string} dir @param {Record<string, string>} contents */
    const commitFiles = (dir, contents, message) => {
      for (const [name, content] of Object.entries(contents)) fs.writeFileSync(path.join(dir, name), content);
      git(["add", "--", ...Object.keys(contents)], dir);
      git(["commit", "--quiet", "-m", message], dir);
      git(["push", "--quiet", remoteDir, `HEAD:refs/heads/${branchName}`], dir);
      return git(["rev-parse", "HEAD"], dir).trim();
    };

    git(["init", "--quiet", "--bare", remoteDir]);
    git(["init", "--quiet", "-b", branchName, otherRunDir]);
    const startCommit = commitFiles(otherRunDir, files, "seed");
    return {
      rootDir,
      remoteDir,
      env,
      git,
      startCommit,
      /** Another run saves these files while this run's agent is still working. */
      saveFromOtherRun: contents => commitFiles(otherRunDir, contents, "other run"),
      /** @param {string} name */
      readBranchFile: name => git(["--git-dir", remoteDir, "show", `${branchName}:${name}`]),
    };
  }

  /**
   * Run push_repo_memory's main() with real git in a fresh workspace.
   *
   * @param {ReturnType<typeof createMemoryBranch>} branch
   * @param {Record<string, string>} artifactFiles - This run's copy of the memory files.
   * @param {string} baseCommit - REPO_MEMORY_BASE_COMMIT from the agent job.
   * @param {Record<string, string>} [extraEnv]
   */
  async function runPush(branch, artifactFiles, baseCommit, extraEnv = {}) {
    const artifactDir = path.join(branch.rootDir, "artifact");
    const workspaceDir = path.join(branch.rootDir, "workspace");
    fs.mkdirSync(artifactDir);
    for (const [name, content] of Object.entries(artifactFiles)) fs.writeFileSync(path.join(artifactDir, name), content);
    branch.git(["init", "--quiet", workspaceDir]);
    branch.git(["remote", "add", "origin", originUrl], workspaceDir);

    const gitHelpers = require("./git_helpers.cjs");
    /** @param {Record<string, any>} [options] */
    const inWorkspace = (options = {}) => ({ cwd: workspaceDir, ...options, env: { ...branch.env, ...(options.env || {}) } });
    const pushSignedCommits = vi.fn(async ({ baseRef, cwd, requireBaseRefMatch }) => {
      const remoteHead = branch.git(["ls-remote", branch.remoteDir, `refs/heads/${branchName}`]).split(/\s+/)[0];
      if (requireBaseRefMatch && remoteHead !== baseRef) throw new Error("ERR_API: branch moved");
      branch.git(["push", "--quiet", branch.remoteDir, `HEAD:refs/heads/${branchName}`], cwd);
      return branch.git(["rev-parse", "HEAD"], cwd).trim();
    });
    const core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn() };
    const mocks = {
      "./git_helpers.cjs": {
        ...gitHelpers,
        execGitSync: (args, options) => gitHelpers.execGitSync(args, inWorkspace(options)),
        execGitSyncResult: (args, options) => gitHelpers.execGitSyncResult(args, inWorkspace(options)),
      },
      "./push_signed_commits.cjs": { pushSignedCommits },
    };
    const requireForTest = createRequire(import.meta.url);
    const module = { exports: {} };
    const previousCore = global.core;
    global.core = core;
    try {
      vm.runInNewContext(fs.readFileSync(path.join(import.meta.dirname, "push_repo_memory.cjs"), "utf8"), {
        require: id => mocks[id] || requireForTest(id),
        module,
        core,
        context: { repo: { owner: "owner", repo: "repo" } },
        github: {},
        exec: {},
        Buffer,
        process: {
          env: {
            ARTIFACT_DIR: artifactDir,
            GITHUB_WORKSPACE: workspaceDir,
            GITHUB_SERVER_URL: "https://example.test",
            MEMORY_ID: "test",
            TARGET_REPO: "owner/repo",
            BRANCH_NAME: branchName,
            GH_TOKEN: "test-token",
            GITHUB_RUN_ID: "2",
            REPO_MEMORY_BASE_COMMIT: baseCommit,
            ...extraEnv,
          },
        },
      });
      await module.exports.main();
    } finally {
      global.core = previousCore;
    }
    return { core, pushSignedCommits };
  }

  it("keeps rows another run saved while this run's agent was working", async () => {
    const branch = createMemoryBranch({ "log.jsonl": "r1\n", "events.JSONL": "e1\n", "state.json": '{"count":1}\n', "notes.md": "line1\nline2\n" });
    try {
      branch.saveFromOtherRun({ "log.jsonl": "r1\na\n", "events.JSONL": "e1\nea\n", "state.json": '{"count":2}\n', "notes.md": "A1\nline2\n" });

      const { core, pushSignedCommits } = await runPush(branch, { "log.jsonl": "r1\nb\n", "events.JSONL": "e1\neb\n", "state.json": '{"count":1}\n', "notes.md": "B1\nline2\n" }, branch.startCommit);

      expect(core.setFailed).not.toHaveBeenCalled();
      expect(branch.readBranchFile("log.jsonl")).toBe("r1\na\nb\n");
      expect(branch.readBranchFile("events.JSONL")).toBe("e1\nea\neb\n");
      // This run did not change state.json, so the other run's version stays.
      expect(branch.readBranchFile("state.json")).toBe('{"count":2}\n');
      // Both runs changed the same line of notes.md, so this run's line wins.
      expect(branch.readBranchFile("notes.md")).toBe("B1\nline2\n");
      expect(core.warning).not.toHaveBeenCalled();
      expect(pushSignedCommits).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ requireBaseRefMatch: true }));
    } finally {
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  it.each([
    ["is missing", "", "did not record the commit it started from"],
    ["is not in the branch history", "0".repeat(40), "no longer in the branch history"],
  ])(
    "copies this run's files with a warning when the starting commit %s",
    async (_label, baseCommit, reason) => {
      const branch = createMemoryBranch({ "log.jsonl": "r1\n" });
      try {
        branch.saveFromOtherRun({ "log.jsonl": "r1\na\n" });

        const { core } = await runPush(branch, { "log.jsonl": "r1\nb\n" }, baseCommit);

        expect(core.setFailed).not.toHaveBeenCalled();
        expect(core.warning).toHaveBeenCalledExactlyOnceWith(expect.stringContaining(reason));
        expect(branch.readBranchFile("log.jsonl")).toBe("r1\nb\n");
      } finally {
        fs.rmSync(branch.rootDir, { recursive: true, force: true });
      }
    },
    30_000
  );

  it("keeps another run's rows when both runs started before the branch existed", async () => {
    // The other run created the branch while this run's agent was working.
    const branch = createMemoryBranch({ "log.jsonl": "a\n" });
    try {
      const { core } = await runPush(branch, { "log.jsonl": "b\n" }, "empty");

      expect(core.setFailed).not.toHaveBeenCalled();
      expect(core.warning).not.toHaveBeenCalled();
      expect(branch.readBranchFile("log.jsonl")).toBe("a\nb\n");
    } finally {
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  it("does not mistake checkout line endings for this run's edits", async () => {
    const branch = createMemoryBranch({ ".gitattributes": "*.md text eol=crlf\n", "notes.md": "line1\nline2\n" });
    try {
      branch.saveFromOtherRun({ "notes.md": "A1\nline2\n" });

      // The agent's checkout wrote the unchanged file with CRLF line endings.
      const { core } = await runPush(branch, { "notes.md": "line1\r\nline2\r\n" }, branch.startCommit);

      expect(core.setFailed).not.toHaveBeenCalled();
      expect(branch.readBranchFile("notes.md")).toBe("A1\nline2\n");
    } finally {
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  it("saves this run's edit once under a working-tree-encoding attribute", async () => {
    const branch = createMemoryBranch({ ".gitattributes": "*.txt working-tree-encoding=ISO-8859-1\n", "notes.txt": Buffer.from("café\n", "latin1") });
    try {
      // The agent's checkout holds the file in its working-tree encoding.
      const { core } = await runPush(branch, { "notes.txt": Buffer.from("café 2\n", "latin1") }, branch.startCommit);

      expect(core.setFailed).not.toHaveBeenCalled();
      expect(branch.readBranchFile("notes.txt")).toBe("café 2\n");
    } finally {
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  it("does not recreate a branch deleted after this run's agent cloned it", async () => {
    const branch = createMemoryBranch({ "log.jsonl": "r1\n" });
    try {
      branch.git(["--git-dir", branch.remoteDir, "update-ref", "-d", `refs/heads/${branchName}`]);

      const { core, pushSignedCommits } = await runPush(branch, { "log.jsonl": "r1\nb\n" }, branch.startCommit);

      expect(core.setFailed).toHaveBeenCalledExactlyOnceWith(expect.stringContaining(`Branch ${branchName} was deleted after this run started from it`));
      expect(pushSignedCommits).not.toHaveBeenCalled();
      expect(branch.git(["--git-dir", branch.remoteDir, "branch", "--list", branchName]).trim()).toBe("");
    } finally {
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  it("fails the save when merging with another run's rows exceeds the file size limit", async () => {
    const branch = createMemoryBranch({ "log.jsonl": "r1\n" });
    try {
      branch.saveFromOtherRun({ "log.jsonl": "r1\naaaaaa\n" });

      const { core, pushSignedCommits } = await runPush(branch, { "log.jsonl": "r1\nbbbbbb\n" }, branch.startCommit, { MAX_FILE_SIZE: "12" });

      expect(core.setFailed).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("exceeds size limit after merging with other runs' changes: log.jsonl (17 bytes > 12 bytes)"));
      expect(pushSignedCommits).not.toHaveBeenCalled();
      expect(branch.readBranchFile("log.jsonl")).toBe("r1\naaaaaa\n");
    } finally {
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  it("retries instead of committing over a save that lands just before the commit", async () => {
    const branch = createMemoryBranch({ "log.jsonl": "r1\n" });
    const workspaceDir = path.join(branch.rootDir, "workspace");
    const previousCore = global.core;
    const previousExec = global.exec;
    try {
      branch.git(["clone", "--quiet", "--branch", branchName, branch.remoteDir, workspaceDir]);
      // The retry path runs git with its own environment, so the workspace needs local settings.
      for (const [key, value] of [
        ["user.name", "test"],
        ["user.email", "test@example.com"],
        ["core.autocrlf", "false"],
      ])
        branch.git(["config", key, value], workspaceDir);
      fs.appendFileSync(path.join(workspaceDir, "log.jsonl"), "b\n");
      branch.git(["commit", "--quiet", "-am", "this run"], workspaceDir);

      /** @param {string} program @param {string[]} args @param {Record<string, any>} [options] */
      const run = (program, args, options = {}) => {
        const result = spawnSync(program, args, { cwd: options.cwd ?? workspaceDir, env: { ...branch.env, ...(options.env || {}) }, encoding: options.listeners?.stdout ? "buffer" : "utf8" });
        if (options.listeners?.stdout && result.stdout) options.listeners.stdout(Buffer.from(result.stdout));
        return { exitCode: result.status ?? 1, stdout: String(result.stdout ?? ""), stderr: String(result.stderr ?? "") };
      };
      let headLookups = 0;
      global.exec = {
        // pushSignedCommits reads the remote head before replaying and again just
        // before committing; the other run's save lands between the two reads.
        getExecOutput: async (program, args, options) => {
          if (args[0] === "ls-remote" && ++headLookups === 2) branch.saveFromOtherRun({ "log.jsonl": "r1\na\n" });
          return run(program, args, options);
        },
        exec: async (program, args, options) => {
          const result = run(program, args, options);
          if (result.exitCode !== 0) throw new Error(`${program} ${args.join(" ")} failed: ${result.stderr}`);
          return result.exitCode;
        },
      };
      global.core = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn() };

      await pushRepoMemoryChangesWithRetry({
        githubClient: createSignedCommitApi(branch),
        targetOwner: "owner",
        targetRepoName: "repo",
        targetRepo: "owner/repo",
        branchName,
        baseRef: branch.startCommit,
        workspaceDir,
        ghToken: "token",
        serverHost: "example.test",
        originUrlForPush: branch.remoteDir,
        repoUrlForRetry: branch.remoteDir,
        execGetExecOutput: async (program, args, options) => run(program, args, options),
        sleepFn: async () => {},
      });

      expect(global.core.setFailed).not.toHaveBeenCalled();
      expect(global.core.warning).not.toHaveBeenCalledWith(expect.stringContaining("falling back to git push"));
      expect(branch.readBranchFile("log.jsonl")).toBe("r1\na\nb\n");
    } finally {
      global.core = previousCore;
      global.exec = previousExec;
      fs.rmSync(branch.rootDir, { recursive: true, force: true });
    }
  }, 30_000);

  /**
   * A stand-in for GitHub's createCommitOnBranch: it rejects a stale
   * expectedHeadOid and writes the given whole-file contents onto the head.
   *
   * @param {ReturnType<typeof createMemoryBranch>} branch
   */
  function createSignedCommitApi(branch) {
    /** @param {string[]} args @param {Record<string, any>} [options] */
    const remoteGit = (args, options = {}) => execFileSync("git", ["--git-dir", branch.remoteDir, ...args], { env: branch.env, encoding: "utf8", ...options }).trim();
    return {
      graphql: vi.fn(async (_query, { input }) => {
        const ref = `refs/heads/${input.branch.branchName}`;
        const head = remoteGit(["rev-parse", ref]);
        if (head !== input.expectedHeadOid) throw new Error(`Expected branch to point to "${input.expectedHeadOid}" but it pointed to "${head}"`);
        const env = { ...branch.env, GIT_INDEX_FILE: path.join(branch.rootDir, "signed-commit-index") };
        remoteGit(["read-tree", head], { env });
        for (const { path: filePath, contents } of input.fileChanges.additions) {
          const blob = remoteGit(["hash-object", "-w", "--stdin"], { input: Buffer.from(contents, "base64") });
          remoteGit(["update-index", "--add", "--cacheinfo", `100644,${blob},${filePath}`], { env });
        }
        for (const { path: filePath } of input.fileChanges.deletions) remoteGit(["update-index", "--force-remove", "--", filePath], { env });
        const commit = remoteGit(["commit-tree", remoteGit(["write-tree"], { env }), "-p", head, "-m", input.message.headline], { env });
        remoteGit(["update-ref", ref, commit, head]);
        return { createCommitOnBranch: { commit: { oid: commit } } };
      }),
    };
  }
});

// ──────────────────────────────────────────────────────────────────────────────
// API branch seeding tests
// Verifies that push_repo_memory seeds new memory branches via the GitHub REST
// API (server-signed commits) before falling back to the orphan-branch path.
// ──────────────────────────────────────────────────────────────────────────────

describe("push_repo_memory.cjs - API branch seeding for signed commits", () => {
  it("should use EMPTY_TREE_SHA and parents:[] to create a root seed commit (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // Must define the well-known empty-tree SHA as the seed tree
    expect(scriptContent).toContain("4b825dc642cb6eb9a060e54bf8d69288fbee4904");
    // Must call createCommit with an empty parents array (root/orphan commit)
    expect(scriptContent).toContain("github.rest.git.createCommit");
    expect(scriptContent).toContain("parents: []");
    // Must create the branch ref pointing at the seed commit
    expect(scriptContent).toContain("github.rest.git.createRef");
    // Must set baseRef to the seed commit SHA so pushSignedCommits can use the
    // GraphQL signed-commit path instead of the unsigned git push fallback
    expect(scriptContent).toContain("seedCommit.sha");
  });

  it("should fall back to orphan branch with core.warning when API seeding fails (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // Must emit a warning identifying the API seeding failure and fallback
    expect(scriptContent).toContain("falling back to orphan branch");
    // The fallback must still create an orphan branch (original path preserved)
    expect(scriptContent).toContain('"--orphan"');
    expect(scriptContent).toContain('"read-tree", "--empty"');
  });

  it("should treat 422 Reference-already-exists as success during concurrent branch creation (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // Must detect the 422 status code or the GitHub "Reference already exists" message
    expect(scriptContent).toContain("422|Reference already exists");
    // Must not rethrow a 422 error – branch is used as-is after concurrent creation
    expect(scriptContent).toContain("Reference already exists");
  });

  it("should split targetOwner/targetRepoName before the checkout block (source check)", () => {
    const nodeFs = require("fs");
    const nodePath = require("path");
    const scriptPath = nodePath.join(import.meta.dirname, "push_repo_memory.cjs");
    const scriptContent = nodeFs.readFileSync(scriptPath, "utf8");

    // targetOwner/targetRepoName must be declared before the checkout section
    // so they are available for the GitHub REST API seeding calls
    const splitIdx = scriptContent.indexOf('targetRepo.split("/")');
    const checkoutIdx = scriptContent.indexOf("Checking out branch:");
    expect(splitIdx).toBeGreaterThan(-1);
    expect(checkoutIdx).toBeGreaterThan(-1);
    expect(splitIdx).toBeLessThan(checkoutIdx);
  });
});
