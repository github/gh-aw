// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { createRequire } from "module";
import fs from "fs";

const req = createRequire(import.meta.url);

/** Environment variables managed by tests */
const TEST_ENV_VARS = ["GH_AW_RUN_URL", "GH_TOKEN", "GH_AW_REPLAY_SOURCE_TOKEN", "GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG", "GH_AW_AGENT_OUTPUT"];

const trustedRun = {
  id: 23560193313,
  repository: { id: 7 },
  head_repository: { id: 7 },
  head_branch: "main",
  head_sha: "a".repeat(40),
  event: "schedule",
  run_attempt: 1,
  status: "completed",
};

describe("apply_safe_outputs_replay", () => {
  let originalEnv;
  let originalGlobals;

  beforeEach(() => {
    originalEnv = { ...process.env };

    originalGlobals = {
      core: global.core,
      github: global.github,
      context: global.context,
      exec: global.exec,
    };

    global.core = {
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      setFailed: vi.fn(),
      setOutput: vi.fn(),
    };

    global.github = {
      rest: {
        repos: {
          get: vi.fn().mockResolvedValue({ data: { id: 7, default_branch: "main" } }),
          getBranch: vi.fn().mockResolvedValue({ data: { commit: { sha: "b".repeat(40) } } }),
          compareCommits: vi.fn().mockResolvedValue({ data: { status: "ahead" } }),
        },
        actions: { getWorkflowRun: vi.fn().mockResolvedValue({ data: trustedRun }) },
      },
    };

    global.context = {
      repo: {
        owner: "testowner",
        repo: "testrepo",
      },
    };

    global.exec = {
      exec: vi.fn().mockResolvedValue(0),
      getExecOutput: vi.fn(),
    };

    // Clear managed env vars
    for (const key of TEST_ENV_VARS) {
      delete process.env[key];
    }
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    for (const key of TEST_ENV_VARS) {
      if (originalEnv[key] !== undefined) {
        process.env[key] = originalEnv[key];
      } else {
        delete process.env[key];
      }
    }

    global.core = originalGlobals.core;
    global.github = originalGlobals.github;
    global.context = originalGlobals.context;
    global.exec = originalGlobals.exec;

    vi.clearAllMocks();
  });

  describe("parseRunUrl", () => {
    it("parses a plain run ID", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      const result = parseRunUrl("23560193313");
      expect(result.runId, "should parse run ID").toBe("23560193313");
      expect(result.owner, "owner should be null for plain ID").toBeNull();
      expect(result.repo, "repo should be null for plain ID").toBeNull();
    });

    it("parses a full GitHub Actions run URL", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      const result = parseRunUrl("https://github.com/github/gh-aw/actions/runs/23560193313");
      expect(result.runId, "should parse run ID from URL").toBe("23560193313");
      expect(result.owner, "should parse owner").toBe("github");
      expect(result.repo, "should parse repo").toBe("gh-aw");
    });

    it("parses a run URL that includes a job ID", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      const result = parseRunUrl("https://github.com/github/gh-aw/actions/runs/23560193313/job/68600993738");
      expect(result.runId, "should parse run ID ignoring job ID").toBe("23560193313");
      expect(result.owner, "should parse owner").toBe("github");
      expect(result.repo, "should parse repo").toBe("gh-aw");
    });

    it("trims whitespace from the input", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      const result = parseRunUrl("  23560193313  ");
      expect(result.runId, "should trim and parse run ID").toBe("23560193313");
    });

    it("throws for an empty string", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      expect(() => parseRunUrl(""), "should throw for empty string").toThrow(/run_url is required/);
    });

    it("throws for an invalid URL format", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      expect(() => parseRunUrl("not-a-valid-url"), "should throw for invalid format").toThrow(/Cannot parse run ID/);
    });

    it("throws for a URL without a run ID", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      expect(() => parseRunUrl("https://github.com/owner/repo/actions"), "should throw for URL without run ID").toThrow(/Cannot parse run ID/);
    });

    it.each(["/attempts/2", "/attempts/2/job/9?check_suite_focus=true#step:1:2"])("accepts managed-user attempt links: %s", async suffix => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      expect(parseRunUrl(`https://github.com/user_org/repo/actions/runs/123${suffix}`)).toEqual({ owner: "user_org", repo: "repo", runId: "123" });
    });

    it.each([
      "http://github.com/owner/repo/actions/runs/23560193313",
      "https://evil.example/github.com/owner/repo/actions/runs/23560193313",
      "https://github.com.evil.example/owner/repo/actions/runs/23560193313",
      "https://user@github.com/owner/repo/actions/runs/23560193313",
      "prefix https://github.com/owner/repo/actions/runs/23560193313",
      "https://github.com/owner/repo/actions/runs/23560193313/unexpected",
    ])("rejects a noncanonical or embedded run URL: %s", async runUrl => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      expect(() => parseRunUrl(runUrl)).toThrow(/Cannot parse run ID/);
    });
  });

  describe("buildHandlerConfigFromOutput", () => {
    it("builds config from agent output items", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      const agentOutput = {
        items: [
          { type: "create_issue", title: "Test issue" },
          { type: "add_comment", body: "Hello" },
          { type: "create_issue", title: "Duplicate type" },
        ],
      };
      fs.writeFileSync(tmpFile, JSON.stringify(agentOutput));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config), "should include create_issue").toContain("create_issue");
        expect(Object.keys(config), "should include add_comment").toContain("add_comment");
        expect(Object.keys(config).length, "should deduplicate types").toBe(2);
        expect(config.create_issue, "config value should be empty object").toEqual({});
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });

    it("normalizes dashes to underscores in type names", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      const agentOutput = {
        items: [{ type: "push-to-pull-request-branch", branch: "main" }],
      };
      fs.writeFileSync(tmpFile, JSON.stringify(agentOutput));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config), "should normalize dashes to underscores").toContain("push_to_pull_request_branch");
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });

    it("returns empty config for output with no items", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      fs.writeFileSync(tmpFile, JSON.stringify({ items: [] }));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config).length, "config should be empty").toBe(0);
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });

    it("returns empty config when items array is missing", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      fs.writeFileSync(tmpFile, JSON.stringify({}));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config).length, "config should be empty for missing items").toBe(0);
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });

    it("skips items with no type field", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      const agentOutput = {
        items: [{ title: "No type field" }, { type: "create_issue", title: "Has type" }],
      };
      fs.writeFileSync(tmpFile, JSON.stringify(agentOutput));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config), "should include create_issue").toContain("create_issue");
        expect(Object.keys(config).length, "should have exactly one entry").toBe(1);
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });

    it("skips items with non-string type field", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      const agentOutput = {
        items: [{ type: 42 }, { type: null }, { type: "add_comment" }],
      };
      fs.writeFileSync(tmpFile, JSON.stringify(agentOutput));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config), "should only include string type").toContain("add_comment");
        expect(Object.keys(config).length, "should skip non-string types").toBe(1);
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });

    it("deduplicates repeated types preserving single entry", async () => {
      const fs = require("fs");
      const os = require("os");
      const path = require("path");
      const { buildHandlerConfigFromOutput } = await import("./apply_safe_outputs_replay.cjs");

      const tmpFile = path.join(os.tmpdir(), `test-agent-output-${Date.now()}.json`);
      const agentOutput = {
        items: [{ type: "add_comment" }, { type: "add_comment" }, { type: "add_comment" }, { type: "create_issue" }],
      };
      fs.writeFileSync(tmpFile, JSON.stringify(agentOutput));

      try {
        const config = buildHandlerConfigFromOutput(tmpFile);
        expect(Object.keys(config).length, "should have 2 unique types").toBe(2);
        expect(config.add_comment, "deduplicated config value should be empty object").toEqual({});
      } finally {
        fs.unlinkSync(tmpFile);
      }
    });
  });

  describe("main", () => {
    it("calls setFailed when GH_AW_RUN_URL is not set", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      delete process.env.GH_AW_RUN_URL;
      await main();
      expect(global.core.setFailed, "should call setFailed when no run URL").toHaveBeenCalledOnce();
      expect(global.core.setFailed.mock.calls[0][0], "should mention GH_AW_RUN_URL").toMatch(/GH_AW_RUN_URL/);
    });

    it("calls setFailed for an invalid GH_AW_RUN_URL", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = "not-a-valid-run-url";
      await expect(main()).rejects.toThrow(/Cannot parse run ID/);
      expect(global.core.setFailed, "should call setFailed for unparseable URL").toHaveBeenCalledOnce();
      expect(global.core.setFailed.mock.calls[0][0], "should describe the parse error").toMatch(/Cannot parse run ID/);
    });

    it("calls setFailed when exec fails to download the artifact", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = "23560193313";
      global.exec.exec = vi.fn().mockResolvedValue(1); // non-zero exit code
      await expect(main()).rejects.toThrow(/Failed to download agent artifact/);
      expect(global.core.setFailed, "should call setFailed on download failure").toHaveBeenCalledOnce();
      expect(global.core.setFailed.mock.calls[0][0], "error should mention ERR_SYSTEM").toMatch(/Failed to download agent artifact/);
      expect(global.exec.exec).toHaveBeenCalledWith("gh", expect.arrayContaining(["--repo", "testowner/testrepo"]));
      expect(global.github.rest.actions.getWorkflowRun).toHaveBeenCalledWith({ owner: "testowner", repo: "testrepo", run_id: trustedRun.id });
    });

    it("rejects a run URL from another repository before any metadata read or download", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = "https://github.com/otherowner/otherrepo/actions/runs/23560193313";

      await expect(main()).rejects.toThrow(/must belong to the workflow repository/);
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("must belong to the workflow repository"));
      expect(global.github.rest.repos.get).not.toHaveBeenCalled();
      expect(global.github.rest.actions.getWorkflowRun).not.toHaveBeenCalled();
      expect(global.exec.exec).not.toHaveBeenCalled();
    });

    it.each([
      { repository: { id: 8 } },
      { head_repository: { id: 8 } },
      { head_repository: null },
      { head_branch: "untrusted-branch" },
      { event: "pull_request" },
      { event: "pull_request_target" },
      { event: "pull_request_review" },
      { event: "pull_request_review_comment" },
      { event: "issue_comment" },
      { event: "workflow_dispatch" },
      { event: "workflow_run" },
      { event: "push" },
      { run_attempt: undefined },
      { head_sha: undefined },
      { event: undefined },
      { status: "in_progress" },
      { id: 12345 },
    ])("rejects untrusted or incomplete source-run metadata: %j", async overrides => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = String(trustedRun.id);
      global.github.rest.actions.getWorkflowRun.mockResolvedValue({ data: { ...trustedRun, ...overrides } });

      await expect(main()).rejects.toThrow(/Replay requires a completed, non-pull-request run/);
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Replay requires a completed, non-pull-request run"));
      expect(global.exec.exec).not.toHaveBeenCalled();
      expect(process.env.GH_AW_AGENT_OUTPUT).toBeUndefined();
      expect(process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG).toBeUndefined();
    });

    it("rejects a commit outside the default branch history", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = String(trustedRun.id);
      global.github.rest.repos.compareCommits.mockResolvedValue({ data: { status: "diverged" } });
      await expect(main()).rejects.toThrow(/default branch history/);
      expect(global.github.rest.repos.compareCommits).toHaveBeenCalledWith(expect.objectContaining({ base: trustedRun.head_sha, head: "b".repeat(40) }));
      expect(global.exec.exec).not.toHaveBeenCalled();
    });

    it.each([{ status: "in_progress" }, { run_attempt: 2 }])("stops before configuring handlers if the run changes during download: %j", async change => {
      const { main } = req("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = String(trustedRun.id);
      global.github.rest.actions.getWorkflowRun.mockResolvedValueOnce({ data: trustedRun }).mockResolvedValueOnce({ data: { ...trustedRun, ...change } });
      vi.spyOn(fs, "existsSync").mockReturnValue(true);
      await expect(main()).rejects.toThrow(/run changed during download/);
      expect(process.env.GH_AW_AGENT_OUTPUT).toBeUndefined();
      expect(process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG).toBeUndefined();
    });

    it.each([false, true])("applies a completed default-branch run (side repository: %s)", async sideRepo => {
      const { main } = req("./apply_safe_outputs_replay.cjs");
      const manager = vi.spyOn(req("./safe_output_handler_manager.cjs"), "main").mockResolvedValue(undefined);
      process.env.GH_AW_RUN_URL = String(trustedRun.id);
      process.env.GH_TOKEN = "target";
      const source = global.github;
      if (sideRepo) {
        process.env.GH_AW_REPLAY_SOURCE_TOKEN = "source";
        vi.stubGlobal("getOctokit", vi.fn().mockReturnValue(source));
        global.github = {};
      }
      const target = global.github;
      vi.spyOn(fs, "existsSync").mockReturnValue(true);
      vi.spyOn(fs, "readFileSync").mockReturnValue('{"items":[{"type":"add-comment"}]}');
      await main();
      expect(source.rest.repos.getBranch).toHaveBeenCalledWith({ ...global.context.repo, branch: "main" });
      if (sideRepo) {
        expect(global.getOctokit).toHaveBeenCalledWith("source");
        expect(global.exec.exec).toHaveBeenCalledWith("gh", expect.any(Array), expect.objectContaining({ env: expect.objectContaining({ GH_TOKEN: "source" }) }));
      }
      expect(global.github).toBe(target);
      expect(process.env.GH_TOKEN).toBe("target");
      expect(JSON.parse(process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG)).toEqual({ add_comment: {} });
      expect(manager).toHaveBeenCalledOnce();
      expect(global.core.setFailed).not.toHaveBeenCalled();
    });

    it("rejects a run when the default branch cannot be verified", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = String(trustedRun.id);
      global.github.rest.repos.get.mockResolvedValue({ data: { id: 7 } });

      await expect(main()).rejects.toThrow(/Replay requires a completed, non-pull-request run/);
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Failed to validate replay run"));
      expect(global.exec.exec).not.toHaveBeenCalled();
    });

    it("fails closed when source-run metadata cannot be read", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = String(trustedRun.id);
      global.github.rest.actions.getWorkflowRun.mockRejectedValue(new Error("Run metadata unavailable"));

      await expect(main()).rejects.toThrow(/Run metadata unavailable/);
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Run metadata unavailable"));
      expect(global.exec.exec).not.toHaveBeenCalled();
    });

    it("accepts a case-insensitive repository URL and downloads only from the workflow repository", async () => {
      const { main } = await import("./apply_safe_outputs_replay.cjs");
      process.env.GH_AW_RUN_URL = "https://github.com/TESTOWNER/TESTREPO/actions/runs/23560193313";
      global.exec.exec.mockResolvedValue(1);

      await expect(main()).rejects.toThrow(/Failed to download agent artifact/);

      expect(global.exec.exec).toHaveBeenCalledWith("gh", expect.arrayContaining(["--repo", "testowner/testrepo"]));
      expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Failed to download agent artifact"));
    });
  });

  describe("parseRunUrl (additional edge cases)", () => {
    it("throws for null input", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      // @ts-expect-error testing invalid input
      expect(() => parseRunUrl(null), "should throw for null").toThrow(/run_url is required/);
    });

    it("throws for whitespace-only input", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      expect(() => parseRunUrl("   "), "should throw for whitespace-only input").toThrow(/Cannot parse run ID/);
    });

    it("parses run URL with query string", async () => {
      const { parseRunUrl } = await import("./apply_safe_outputs_replay.cjs");
      const result = parseRunUrl("https://github.com/github/gh-aw/actions/runs/99887766?check_suite_focus=true");
      expect(result.runId, "should parse run ID ignoring query string").toBe("99887766");
      expect(result.owner, "should parse owner").toBe("github");
      expect(result.repo, "should parse repo").toBe("gh-aw");
    });
  });
});
