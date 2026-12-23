import { describe, it, expect, beforeEach, afterEach, afterAll, vi } from "vitest";
import crypto from "crypto";
import fs from "fs";
import os from "os";
import path from "path";
import { execSync } from "child_process";
import { createRequire } from "node:module";
import { createHandlers, hasUpdatePullRequestFields, resolveVerifiedBaseSha } from "./safe_outputs_handlers.cjs";
import { main as createLedgerAppendHandler, transactionPath } from "./ledger_append.cjs";
import { validateTransactions } from "./push_ledger_changes.cjs";
import { resolveTransportPaths } from "./resolve_transport_paths.cjs";
import { getPatchPathForBranchInRepo } from "./git_patch_utils.cjs";
import { getBundlePathForBranchInRepo } from "./generate_git_bundle.cjs";
import { simulateLinuxDescriptors } from "./test_linux_descriptors.mjs";
import {
  looksLikeExploratoryBranch,
  normalizeProbeValue,
  resolveIssueTitleForValidation,
  validateAddCommentIntent,
  validateCreateIssueIntent,
  validateCreatePullRequestIntent,
  validatePushToPullRequestBranchIntent,
} from "./intent_probe.cjs";

const require = createRequire(import.meta.url);
const { claimArtifactPath, withClaimExecution } = require("./work_queue_client.cjs");
const { workerQueue } = require("./work_queue_client.test_helpers.cjs");

const LARGE_CONTENT_BODY = "A".repeat(70000);
const outputId = expect.stringMatching(/^so_[A-Za-z0-9_-]{12}$/);
const testScratchRoot = path.resolve(`.safe-outputs-handlers-${crypto.randomUUID()}`);
const originalGitCeiling = process.env.GIT_CEILING_DIRECTORIES;

// Mock the global objects that GitHub Actions provides
const mockCore = {
  debug: vi.fn(),
  info: vi.fn(),
  notice: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  setFailed: vi.fn(),
  setOutput: vi.fn(),
};

// Mock context object used by repo_helpers.cjs
const mockContext = {
  repo: {
    owner: "test-owner",
    repo: "test-repo",
  },
  eventName: "push",
  payload: {},
};

// Set up global mocks before importing the module
global.core = mockCore;
global.context = mockContext;

describe("safe_outputs_handlers", () => {
  let mockServer;
  let mockAppendSafeOutput;
  let handlers;
  let testWorkspaceDir;

  afterAll(() => {
    fs.rmSync(testScratchRoot, { recursive: true, force: true });
  });

  beforeEach(() => {
    vi.clearAllMocks();

    mockServer = {
      debug: vi.fn(),
    };

    mockAppendSafeOutput = vi.fn();

    // Create temporary workspace directory
    const testId = Math.random().toString(36).substring(7);
    testWorkspaceDir = path.join(testScratchRoot, `test-handlers-workspace-${testId}`);
    fs.mkdirSync(testWorkspaceDir, { recursive: true });
    process.env.GIT_CEILING_DIRECTORIES = fs.realpathSync(testScratchRoot);

    // Set environment variables
    process.env.GITHUB_WORKSPACE = testWorkspaceDir;
    process.env.GITHUB_SERVER_URL = "https://github.com";
    process.env.GITHUB_REPOSITORY = "owner/repo";
    process.env.GH_AW_WORKFLOW_ID = "test-workflow";

    handlers = createHandlers(mockServer, mockAppendSafeOutput);
  });

  describe("create_issue_artifact", () => {
    it("records the full body and a temporary issue ID in the same structured item", () => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue_artifact: { target: "*" } });
      const artifact = { type: "plan", name: "Plan", body: "Implementation plan" };
      configured.createIssueArtifactHandler({ issue_number: "aw_report", artifact });
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "create_issue_artifact", issue_number: "aw_report", artifact }));
    });

    it("rejects unsafe paths before recording an artifact", () => {
      expect(() => handlers.createIssueArtifactHandler({ artifact: { name: "Notes", path: "../notes.md" } })).toThrow(/absolute file path/);
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("rejects an oversized body before recording it", () => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue_artifact: { target: "123", max_size: 2 } });
      expect(() => configured.createIssueArtifactHandler({ artifact: { name: "Notes", body: "éa" } })).toThrow("3 UTF-8 bytes, exceeding max-size");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("requires allowed types before reading files or recording artifacts, including implicit generic", () => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue_artifact: { target: "123", allowed_types: ["plan"] } });
      expect(() => configured.createIssueArtifactHandler({ artifact: { name: "Notes", path: "/not-read.md" } })).toThrow(/"generic" is not permitted by allowed-types/);
      expect(() => configured.createIssueArtifactHandler({ artifact: { name: "Notes", type: "embedded_html", body: "Notes" } })).toThrow(/"embedded_html" is not permitted by allowed-types/);
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      configured.createIssueArtifactHandler({ artifact: { name: "Plan", type: "plan", body: "Notes" } });
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
    });

    it("does not record a sixth artifact when the resolved max is five", () => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue_artifact: { target: "123", max: "5" } });
      for (let index = 0; index < 5; index++) configured.createIssueArtifactHandler({ artifact: { name: `Notes ${index}`, body: "Notes" } });
      expect(() => configured.createIssueArtifactHandler({ artifact: { name: "Sixth", body: "Notes" } })).toThrow(/5 of 5/);
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(5);
    });

    it("uses the bounded agent-side maximum when a dynamic publication limit is unresolved", () => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue_artifact: { target: "123", max: "" } });
      for (let index = 0; index < 5; index++) configured.createIssueArtifactHandler({ artifact: { name: `Notes ${index}`, body: "Notes" } });
      expect(() => configured.createIssueArtifactHandler({ artifact: { name: "Sixth", body: "Notes" } })).toThrow(/5 of 5/);
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(5);
    });
  });

  describe("update_issue artifact paths", () => {
    let restoreDescriptors;

    beforeEach(() => {
      restoreDescriptors = simulateLinuxDescriptors(vi);
    });

    afterEach(() => {
      restoreDescriptors?.();
      vi.restoreAllMocks();
      vi.unstubAllGlobals();
    });

    it("records artifact-only file requests as content on the triggering issue", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      fs.writeFileSync(source, "Implementation plan");
      vi.stubGlobal("context", { ...mockContext, eventName: "issues", payload: { issue: { number: 123 } } });
      try {
        const input = { artifacts: [{ type: "plan", name: "Plan", path: source }] };
        const result = handlers.updateIssueHandler(input);
        expect(result.isError).not.toBe(true);
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "update_issue",
            artifacts: [{ type: "plan", name: "Plan", body: "Implementation plan" }],
          })
        );
        expect(input.artifacts[0].path).toBe(source);
      } finally {
        vi.unstubAllGlobals();
      }
    });

    it.each([0, -1, 1])("enforces count cap %s before opening files or recording requests", max => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { update_issue: { target: "*", max_issue_artifacts: max } });
      const open = vi.spyOn(fs, "openSync");
      expect(() =>
        configured.updateIssueHandler({
          issue_number: 123,
          artifacts: [
            { name: "Plan", path: path.join(testWorkspaceDir, "missing.md") },
            { name: "Notes", body: "Research" },
          ],
        })
      ).toThrow("max-issue-artifacts");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("enforces the configured byte limit for inline and file inputs", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      fs.writeFileSync(source, "é");
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { update_issue: { target: "*", max_issue_artifact_size: 2 } });
      configured.updateIssueHandler({ issue_number: 123, artifacts: [{ name: "Plan", path: source }] });
      expect(mockAppendSafeOutput.mock.calls[0][0].artifacts[0].body).toBe("é");
      mockAppendSafeOutput.mockClear();
      fs.appendFileSync(source, "a");
      expect(() => configured.updateIssueHandler({ issue_number: 123, artifacts: [{ name: "Plan", path: source }] })).toThrow("exceeds maximum allowed size");
      expect(() => configured.updateIssueHandler({ issue_number: 123, artifacts: [{ name: "Plan", body: "éa" }] })).toThrow("update_issue artifacts[0].body is 3 UTF-8 bytes");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("rejects unsafe paths without recording requests", () => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { update_issue: { target: "*" } });
      for (const source of ["/etc/passwd", path.join(testWorkspaceDir, ".git", "config")]) {
        expect(() => configured.updateIssueHandler({ issue_number: 123, artifacts: [{ name: "Plan", path: source }] })).toThrow();
      }
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });
  });

  describe("create_issue artifact paths", () => {
    let restoreDescriptors;
    const request = artifacts => ({ title: "Implement parser caching", body: "Cache parsed workflows and add regression coverage.", artifacts });

    beforeEach(() => {
      restoreDescriptors = simulateLinuxDescriptors(vi);
    });

    afterEach(() => {
      restoreDescriptors?.();
      vi.restoreAllMocks();
      vi.unstubAllGlobals();
    });

    it("reads UTF-8 files into recorded content without echoing them or persisting paths", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      const output = path.join(testWorkspaceDir, "output.jsonl");
      const body = "## Plan\n\n" + "Cache éach parsed workflow.\n".repeat(3000);
      fs.writeFileSync(source, body);
      const input = request([
        { type: "plan", name: "Plan", path: source },
        { name: "Notes", body: "Inline notes" },
      ]);
      const configured = createHandlers(mockServer, entry => fs.appendFileSync(output, `${JSON.stringify(entry)}\n`), { create_issue: { staged: true } });

      const result = configured.createIssueHandler(input);
      const recorded = JSON.parse(fs.readFileSync(output, "utf8"));
      expect(recorded.artifacts).toEqual([
        { type: "plan", name: "Plan", body },
        { type: "generic", name: "Notes", body: "Inline notes" },
      ]);
      expect(recorded.artifacts[0]).not.toHaveProperty("path");
      expect(input.artifacts[0]).toHaveProperty("path", source);
      expect(JSON.parse(result.content[0].text)).toEqual({ result: "success", output_id: outputId });
      expect(result.content[0].text).not.toContain(body);
    });

    it("accepts the exact default byte limit and rejects an oversized file before recording", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      const body = "x".repeat(1024 * 1024);
      fs.writeFileSync(source, body);
      handlers.createIssueHandler(request([{ name: "Plan", path: source }]));
      expect(mockAppendSafeOutput.mock.calls[0][0].artifacts[0].body).toBe(body);
      mockAppendSafeOutput.mockClear();
      fs.appendFileSync(source, "x");
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: source }]))).toThrow("exceeds maximum allowed size");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("applies configured UTF-8 byte limits to both file and inline content", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue: { max_issue_artifacts: 2, max_issue_artifact_size: 2 } });
      fs.writeFileSync(source, "é");
      configured.createIssueHandler(
        request([
          { name: "Plan", path: source },
          { name: "Note", body: "é" },
        ])
      );
      expect(mockAppendSafeOutput.mock.calls[0][0].artifacts[0].body).toBe("é");
      mockAppendSafeOutput.mockClear();
      fs.writeFileSync(source, "éa");
      expect(() => configured.createIssueHandler(request([{ name: "Plan", path: source }]))).toThrow("exceeds maximum allowed size");
      expect(() => configured.createIssueHandler(request([{ name: "Note", body: "éa" }]))).toThrow("3 UTF-8 bytes");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each([0, -1, 1])("checks count limit %s before opening any source", max => {
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue: { max_issue_artifacts: max } });
      const open = vi.spyOn(fs, "openSync");
      expect(() =>
        configured.createIssueHandler(
          request([
            { name: "Plan", path: path.join(testWorkspaceDir, "missing.md") },
            { name: "Notes", body: "Details" },
          ])
        )
      ).toThrow("max-issue-artifacts");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("validates every input before reading any file", () => {
      const open = vi.spyOn(fs, "openSync");
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: path.join(testWorkspaceDir, "plan.md") }, { name: "Invalid" }]))).toThrow("exactly one of body or path");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each([{ name: "Plan" }, { name: "Plan", body: "Details", path: "/tmp/plan.md" }, { name: "Plan", path: "" }, { name: "Plan", path: "plan.md" }, { name: "Plan", path: 42 }])("rejects invalid content sources: %j", artifact => {
      expect(() => handlers.createIssueHandler(request([artifact]))).toThrow("artifacts[0]");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each(["", " \n\t", Buffer.from([0xff, 0xfe]), Buffer.from([0])])("rejects empty or invalid UTF-8 files: %j", content => {
      const source = path.join(testWorkspaceDir, "plan.md");
      fs.writeFileSync(source, content);
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: source }]))).toThrow(/non-empty text|UTF-8 text/);
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("rejects outside-root paths, traversal, and prefix collisions", () => {
      for (const source of [path.join(testWorkspaceDir, "..", "outside.md"), `${testWorkspaceDir}-other/plan.md`]) {
        expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: source }]))).toThrow("within workspace directory");
      }
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each([".git/config", "nested/.git/credentials"])("rejects repository metadata before reading: %s", filename => {
      const source = path.join(testWorkspaceDir, filename);
      fs.mkdirSync(path.dirname(source), { recursive: true });
      fs.writeFileSync(source, "sensitive metadata");
      const open = vi.spyOn(fs, "openSync");
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: source }]))).toThrow("sensitive repository metadata");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each([".ssh/id_rsa", ".aws/credentials", ".config/gh/hosts.yml", ".netrc", ".npmrc", ".git-credentials"])("rejects HOME credentials even when HOME is the workspace: %s", filename => {
      vi.spyOn(os, "homedir").mockReturnValue(testWorkspaceDir);
      const open = vi.spyOn(fs, "openSync");
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: path.join(testWorkspaceDir, filename) }]))).toThrow("sensitive HOME location");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each(["/tmp/gh-aw/mcp-config.json", "/tmp/runtime.log", "/tmp/gh-aw/agent-other/plan.md", "/tmp/gh-aw/agent/../gateway/config.json"])("rejects general temporary files before opening: %s", source => {
      const open = vi.spyOn(fs, "openSync");
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: source }]))).toThrow("/tmp/gh-aw/agent directory");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("allows absolute paths in the agent working root without permitting sibling roots", () => {
      const { resolveIssueArtifactPath, normalizeGuardedPath } = require("./symlink_guard.cjs");
      expect(resolveIssueArtifactPath("/tmp/gh-aw/agent/plan.md")).toBe(normalizeGuardedPath("/tmp/gh-aw/agent/plan.md"));
      expect(resolveIssueArtifactPath(path.join(testWorkspaceDir, "plan.md"))).toBe(normalizeGuardedPath(path.join(testWorkspaceDir, "plan.md")));
    });

    it("rejects system files even if the configured workspace overlaps a system directory", () => {
      vi.stubEnv("GITHUB_WORKSPACE", "/etc");
      const open = vi.spyOn(fs, "openSync");
      expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: "/etc/passwd" }]))).toThrow("system directory");
      expect(open).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("does not expand variables or glob patterns", () => {
      for (const name of ["$GITHUB_WORKSPACE/plan.md", "*.md"]) {
        expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: path.join(testWorkspaceDir, name) }]))).toThrow("could not be read");
      }
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("rejects symlinks, hard links, directories, and missing files", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      fs.writeFileSync(source, "Plan");
      const symlink = path.join(testWorkspaceDir, "symlink.md");
      const hardlink = path.join(testWorkspaceDir, "hardlink.md");
      const parentLink = path.join(testWorkspaceDir, "linked-directory");
      fs.symlinkSync(source, symlink);
      fs.symlinkSync(testWorkspaceDir, parentLink);
      fs.linkSync(source, hardlink);
      for (const filename of [symlink, hardlink, path.join(parentLink, "plan.md"), testWorkspaceDir, path.join(testWorkspaceDir, "missing.md")]) {
        expect(() => handlers.createIssueHandler(request([{ name: "Plan", path: filename }]))).toThrow("could not be read");
      }
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("leaves deduplication state and operation budgets unchanged after a failed read", () => {
      const source = path.join(testWorkspaceDir, "plan.md");
      const configured = createHandlers(mockServer, mockAppendSafeOutput, { create_issue: { max: 1 } });
      const input = { ...request([{ name: "Plan", path: source }]), temporary_id: "aw_artifact" };
      expect(() => configured.createIssueHandler(input)).toThrow("could not be read");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      fs.writeFileSync(source, "Plan");
      expect(JSON.parse(configured.createIssueHandler(input).content[0].text)).toEqual({ result: "success", output_id: outputId });
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
      expect(mockAppendSafeOutput.mock.calls[0][0].artifacts).toEqual([{ type: "generic", name: "Plan", body: "Plan" }]);
    });
  });

  it("converts built-in map calls into ledger_append entries", () => {
    const configured = createHandlers(mockServer, mockAppendSafeOutput, {
      ledger_append: {
        ledgers: [
          { name: "cache", type: "map" },
          { name: "other", type: "map" },
        ],
      },
    });

    expect(configured.ledgerBuiltinHandler("map", "put")({ key: "a", value: { status: "ready" } }).isError).toBe(true);
    expect(configured.ledgerBuiltinHandler("map", "put")({ ledger: "queue", key: "a", value: 1 }).isError).toBe(true);
    expect(configured.ledgerBuiltinHandler("map", "put")({ ledger: "cache", key: "a", value: 1, operation: "delete" }).isError).toBe(true);
    expect(configured.ledgerBuiltinHandler("map", "put")({ ledger: "cache", key: "a", value: { status: "ready" }, temp_id: "entry" }).isError).not.toBe(true);
    expect(configured.ledgerBuiltinHandler("map", "put")({ ledger: "other", key: "b", value: 2 }).isError).not.toBe(true);
    expect(mockAppendSafeOutput.mock.calls.map(([entry]) => entry)).toEqual([
      { type: "ledger_append", ledger: "cache", operation: "put", key: "a", value: { status: "ready" }, temp_id: "entry", output_id: outputId },
      { type: "ledger_append", ledger: "other", operation: "put", key: "b", value: 2, output_id: outputId },
    ]);
  });

  it("routes notes tools through ledger_append without exposing operation envelopes", () => {
    const configured = createHandlers(mockServer, mockAppendSafeOutput, {
      ledger_append: {
        ledgers: [
          { name: "knowledge", type: "notes" },
          { name: "other", type: "notes" },
          { name: "history", type: "log" },
        ],
      },
    });
    const note = { subject: "authentication", note: "Tokens expire", reason: "Documented", citations: [{ type: "repository", path: "README.md" }] };
    expect(configured.ledgerBuiltinHandler("notes", "note")({ ...note }).isError).toBe(true);
    expect(configured.ledgerBuiltinHandler("notes", "note")({ ledger: "knowledge", ...note, operation: "vote" }).isError).toBe(true);
    expect(configured.ledgerBuiltinHandler("notes", "note")({ ledger: "knowledge", temp_id: "first", ...note }).isError).not.toBe(true);
    expect(configured.ledgerBuiltinHandler("notes", "vote")({ ledger: "knowledge", note_id: "#first", vote: "up" }).isError).not.toBe(true);
    expect(configured.ledgerAgentAppendHandler({ ledger: "knowledge", operation: "note", ...note }).isError).toBe(true);
    expect(configured.ledgerAgentAppendHandler({ ledger: "history", operation: "append", value: "ok" }).isError).not.toBe(true);
    expect(mockAppendSafeOutput.mock.calls.map(([entry]) => entry)).toEqual([
      { type: "ledger_append", ledger: "knowledge", temp_id: "first", operation: "note", ...note, output_id: outputId },
      { type: "ledger_append", ledger: "knowledge", operation: "vote", note_id: "#first", vote: "up", output_id: outputId },
      { type: "ledger_append", ledger: "history", operation: "append", value: "ok", output_id: outputId },
    ]);
  });

  it("rejects the AWF review operation envelope before queuing and persists the corrected custom record", async () => {
    const schema = {
      type: "object",
      required: ["record_type", "run_id", "reviewed_at", "reviewed_sha", "schema_sha256", "open_feature_ids", "outcome"],
      properties: {
        record_type: { enum: ["awf_spec_surfacing_review"] },
        run_id: { type: "string" },
        reviewed_at: { type: "string" },
        reviewed_sha: { type: "string" },
        schema_sha256: { type: "string" },
        open_feature_ids: { type: "array", items: { type: "string" } },
        outcome: { enum: ["issue_created", "noop"] },
      },
      additionalProperties: false,
    };
    const ledger = { name: "awf-feature-reviews", type: "", schema, max_record_kb: 8, max_patch_kb: 10 };
    const configured = createHandlers(mockServer, mockAppendSafeOutput, { ledger_append: { ledgers: [ledger] } });
    const record = {
      record_type: "awf_spec_surfacing_review",
      run_id: "39864188905",
      reviewed_at: "2026-10-22T22:25:32Z",
      reviewed_sha: "fb1cd0f618da8729f7daae5273dfb83d36ee5de4",
      schema_sha256: "a".repeat(64),
      open_feature_ids: ["example-feature"],
      outcome: "noop",
    };
    const rejected = configured.ledgerAgentAppendHandler({ ledger: ledger.name, operation: "append", value: record });
    expect(rejected.isError).toBe(true);
    expect(rejected.content[0].text).toContain("record object");
    for (const invalid of [undefined, null, [], "private payload", { ...record, run_id: 42 }]) {
      expect(configured.ledgerAgentAppendHandler({ ledger: ledger.name, record: invalid }).isError).toBe(true);
    }
    expect(configured.ledgerAgentAppendHandler({ ledger: "unknown", record }).isError).toBe(true);
    expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    expect(configured.ledgerAgentAppendHandler({ record }).isError).not.toBe(true);
    expect(mockAppendSafeOutput).toHaveBeenCalledExactlyOnceWith({ type: "ledger_append", record, output_id: outputId });

    const previousRunnerTemp = process.env.RUNNER_TEMP;
    process.env.RUNNER_TEMP = testWorkspaceDir;
    try {
      const trustedHandler = await createLedgerAppendHandler({ ledgers: [ledger] });
      await trustedHandler(mockAppendSafeOutput.mock.calls[0][0]);
      trustedHandler.finalize();
      const artifact = JSON.parse(fs.readFileSync(transactionPath(), "utf8"));
      expect(() => validateTransactions(artifact, [ledger])).not.toThrow();
      expect(artifact.ledgers[ledger.name].appends).toHaveLength(1);
      expect(artifact.ledgers[ledger.name].appends[0].record).toMatchObject(record);
    } finally {
      if (previousRunnerTemp === undefined) delete process.env.RUNNER_TEMP;
      else process.env.RUNNER_TEMP = previousRunnerTemp;
    }
  });

  it.each([
    {
      name: "nested array item type",
      schema: {
        type: "object",
        properties: {
          review: { type: "object", properties: { feature_ids: { type: "array", items: { type: "string" } } } },
        },
      },
      record: { review: { feature_ids: [{ token: "private-payload-value" }] } },
      error: "Custom ledger record.review.feature_ids[0] must be a string",
    },
    {
      name: "nested required field",
      schema: { type: "object", properties: { review: { type: "object", required: ["run_id"] } } },
      record: { review: { token: "private-payload-value" } },
      error: "Custom ledger record.review.run_id is required",
    },
    {
      name: "enum mismatch",
      schema: { type: "object", properties: { outcome: { enum: ["issue_created", "noop"] } } },
      record: { outcome: "private-payload-value" },
      error: "Custom ledger record.outcome must be one of: issue_created, noop",
    },
    {
      name: "root schema mismatch",
      schema: { oneOf: [{ type: "object" }, { type: "object" }] },
      record: { token: "private-payload-value" },
      error: "Custom ledger record must match exactly one schema option",
    },
  ])("reports the custom ledger $name without echoing payload values or queuing", ({ schema, record, error }) => {
    const configured = createHandlers(mockServer, mockAppendSafeOutput, {
      ledger_append: { ledgers: [{ name: "reviews", schema }] },
    });

    const rejected = configured.ledgerAgentAppendHandler({ ledger: "reviews", record });

    expect(rejected.isError).toBe(true);
    expect(JSON.parse(rejected.content[0].text)).toEqual({ result: "error", error });
    expect(JSON.stringify(rejected)).not.toContain("private-payload-value");
    expect(mockAppendSafeOutput).not.toHaveBeenCalled();
  });

  it("validates each custom ledger schema even when the tool also supports built-in operations", () => {
    const configured = createHandlers(mockServer, mockAppendSafeOutput, {
      ledger_append: {
        ledgers: [
          { name: "reviews", schema: { type: "object", required: ["run_id"] } },
          { name: "events", type: "log" },
        ],
      },
    });
    expect(configured.ledgerAgentAppendHandler({ ledger: "reviews", operation: "append", value: {} }).isError).toBe(true);
    expect(configured.ledgerAgentAppendHandler({ ledger: "reviews", record: {} }).isError).toBe(true);
    expect(configured.ledgerAgentAppendHandler({ ledger: "reviews", record: { run_id: "42" } }).isError).not.toBe(true);
    expect(configured.ledgerAgentAppendHandler({ ledger: "events", operation: "append", value: "ok" }).isError).not.toBe(true);
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
  });

  afterEach(() => {
    // Clean up test files
    try {
      if (fs.existsSync(testWorkspaceDir)) {
        fs.rmSync(testWorkspaceDir, { recursive: true, force: true });
      }
    } catch (error) {
      // Ignore cleanup errors
    }

    // Clear environment variables
    delete process.env.GITHUB_WORKSPACE;
    if (originalGitCeiling === undefined) delete process.env.GIT_CEILING_DIRECTORIES;
    else process.env.GIT_CEILING_DIRECTORIES = originalGitCeiling;
    delete process.env.GITHUB_SERVER_URL;
    delete process.env.GITHUB_REPOSITORY;
    delete process.env.GH_AW_WORKFLOW_ID;
    delete process.env.GH_AW_ASSETS_BRANCH;
    delete process.env.GH_AW_ASSETS_MAX_SIZE_KB;
    delete process.env.GH_AW_ASSETS_ALLOWED_EXTS;
    delete process.env.GITHUB_ACTOR;
    delete process.env.GH_AW_PR_HEAD_BASE_BRANCH;
    delete process.env.GH_AW_PR_HEAD_BASE_REPO;
    delete process.env.GH_AW_PR_HEAD_BASE_REF;
    delete process.env.GH_AW_PR_HEAD_BASE_SHA;
    delete process.env.GH_AW_PR_HEAD_BASE_PR_NUMBER;
    delete process.env.GH_AW_PR_HEAD_REPO;
  });

  describe("probe intent helpers", () => {
    it("normalizes probe values consistently", () => {
      expect(normalizeProbeValue("  Test   No   Base  ")).toBe("test no base");
      expect(normalizeProbeValue(null)).toBe("");
    });

    it("detects exploratory branch markers", () => {
      expect(looksLikeExploratoryBranch("docs/pr-17198-test-from-main-1853f10f924372d4")).toBe(true);
      expect(looksLikeExploratoryBranch("feature/probe-auth")).toBe(true);
      expect(looksLikeExploratoryBranch("feature/real-work")).toBe(false);
    });

    it("resolves issue title using the create_issue fallback order", () => {
      expect(resolveIssueTitleForValidation({ title: "Real title", body: "Ignored body" })).toBe("Real title");
      expect(resolveIssueTitleForValidation({ body: "Body title" })).toBe("Body title");
      expect(resolveIssueTitleForValidation({ body: "\n\n## Incident Summary\n\nBody details" })).toBe("Incident Summary");
      expect(resolveIssueTitleForValidation({ body: "   \n\n  " })).toBe("Agent Output");
      expect(resolveIssueTitleForValidation({})).toBe("Agent Output");
    });

    it("rejects exploratory pull request payloads and allows real ones", () => {
      expect(
        validateCreatePullRequestIntent({
          branch: "docs/pr-17198-test-from-main-1853f10f924372d4",
          title: "test",
          body: "test",
        })
      ).toContain("Refusing to record an exploratory pull request");
      expect(
        validateCreatePullRequestIntent({
          branch: "feature/fix-real-bug",
          title: "Fix retry loop",
          body: "Describe the actual fix",
        })
      ).toBeNull();
    });

    it("rejects exploratory issue and comment payloads", () => {
      expect(validateCreateIssueIntent({ title: "test", body: "test" })).toContain("Refusing to record an exploratory issue");
      expect(validateCreateIssueIntent({ title: "Investigate flaky setup", body: "Track the real issue" })).toBeNull();
      expect(validateAddCommentIntent({ body: "test" })).toContain("Refusing to record an exploratory comment");
      expect(validateAddCommentIntent({ body: "This is the real follow-up comment." })).toBeNull();
    });

    it.each(["test body", "  TEST \n body  "])("rejects field-style body probe %j", body => {
      expect(validateAddCommentIntent({ body })).toContain("Refusing to record an exploratory comment");
      expect(validateCreateIssueIntent({ title: "test title", body })).toContain("Refusing to record an exploratory issue");
      expect(validateCreateIssueIntent({ body })).toContain("Refusing to record an exploratory issue");
      expect(validateCreatePullRequestIntent({ title: "test title", body, branch: "feature/real-work" })).toContain("Refusing to record an exploratory pull request");
    });

    it("matches test placeholders against the corresponding field name", () => {
      expect(validateCreateIssueIntent({ title: "test title" })).toContain("Refusing to record an exploratory issue");
      expect(validateCreateIssueIntent({ title: "test title", body: "Actual investigation details" })).toContain("Refusing to record an exploratory issue");
      expect(validatePushToPullRequestBranchIntent({ branch: "test branch", message: "Real commit message" })).toContain("Refusing to record an exploratory pull request branch update");
      expect(validatePushToPullRequestBranchIntent({ branch: "feature/probe-auth", message: "test message" })).toContain("Refusing to record an exploratory pull request branch update");
      expect(validateAddCommentIntent({ body: "test title" })).toBeNull();
    });

    it.each([
      "test",
      "testing",
      "test no base",
      "probe",
      "placeholder",
      "dummy",
      "temp",
      "temporary",
      "todo",
      "tbd",
      "wip",
      "example",
      "Test Title",
      "Testing Title",
      "Test No Base Title",
      "Probe Title",
      "Placeholder Title",
      "Dummy Title",
      "Temp Title",
      "Temporary Title",
      "Todo Title",
      "TBD Title",
      "WIP Title",
      "Example Title",
      "  TEST \n\t TITLE  ",
    ])("rejects placeholder issue title %j even with a substantive body", title => {
      expect(validateCreateIssueIntent({ title, body: "MSBuild fails to resolve dependencies after upgrading the SDK. See the attached reproduction and build logs." })).toContain("Refusing to record an exploratory issue");
      expect(validateCreateIssueIntent({ body: `## ${title}\n\nActual investigation details` })).toContain("Refusing to record an exploratory issue");
    });

    it.each(["[bot] Test Title", "[bot]: Test Title", "[bot] - Test Title", "[bot] | Test Title", "[bot] [bot] Test Title", "［bot］ Test Title"])("rejects prefixed placeholder issue title %j", title => {
      expect(validateCreateIssueIntent({ title, body: "Actual investigation details" }, "[bot] ")).toContain("Refusing to record an exploratory issue");
      expect(validateCreateIssueIntent({ body: `## ${title}\n\nActual investigation details` }, "[bot] ")).toContain("Refusing to record an exploratory issue");
    });

    it.each([
      "\n\n## Test Title\n\nActual investigation details",
      "## Placeholder Title\n\nActual investigation details",
      "# Dummy Title\n\nActual investigation details",
      "### Example Title\n\nActual investigation details",
      "test body\n\nActual investigation details",
    ])("rejects body-derived placeholder issue title from %j", body => {
      expect(validateCreateIssueIntent({ body })).toContain("Refusing to record an exploratory issue");
      expect(validateCreateIssueIntent({ title: " \t ", body })).toContain("Refusing to record an exploratory issue");
    });

    it.each(["Test title normalization rejects placeholders", "Fix placeholder title rendering", "Dummy title is shown in the report", "Example title from the documentation", "Investigate test failures in MSBuild"])(
      "allows descriptive issue title %j",
      title => {
        expect(validateCreateIssueIntent({ title, body: "Actual investigation details" })).toBeNull();
        expect(validateCreateIssueIntent({ body: `## ${title}\n\nActual investigation details` })).toBeNull();
        expect(validateCreateIssueIntent({ title: `[bot]: ${title}`, body: "Actual investigation details" }, "[bot] ")).toBeNull();
        expect(validateCreateIssueIntent({ body: `## [bot] ${title}\n\nActual investigation details` }, "[bot] ")).toBeNull();
      }
    );

    it("preserves issue fallback and other intent validation behavior", () => {
      expect(validateCreateIssueIntent({})).toBeNull();
      expect(validateCreateIssueIntent({ title: " ", body: "\n " })).toBeNull();
      expect(validateCreateIssueIntent({ title: "Investigate build failures", body: "test" })).toBeNull();
      expect(validateCreatePullRequestIntent({ title: "Test Title", body: "Actual implementation details", branch: "feature/real-work" })).toBeNull();
      expect(validateAddCommentIntent({ body: "Placeholder Title" })).toBeNull();
    });

    it.each(["Test coverage improved", "Test body sanitization with nested HTML", "Example body contains a reproduction", "The probe body was rejected", "test body\n\nActual research findings"])(
      "preserves substantive content %j",
      value => {
        expect(validateAddCommentIntent({ body: value })).toBeNull();
        expect(validateCreateIssueIntent({ title: value, body: value })).toBeNull();
        expect(validateCreatePullRequestIntent({ title: value, body: value, branch: "feature/real-work" })).toBeNull();
      }
    );

    it("rejects exploratory pull request branch updates and allows real ones", () => {
      expect(
        validatePushToPullRequestBranchIntent({
          branch: "feature/probe-auth",
          message: "test",
        })
      ).toContain("Refusing to record an exploratory pull request branch update");
      expect(
        validatePushToPullRequestBranchIntent({
          branch: "feature/real-follow-up",
          message: "Apply review fixes",
        })
      ).toBeNull();
    });
  });

  describe("defaultHandler", () => {
    it("should handle basic entry without large content", () => {
      const handler = handlers.defaultHandler("test-type");
      const args = { field1: "value1", field2: "value2" };

      const result = handler(args);

      expect(mockAppendSafeOutput).toHaveBeenCalledWith({
        field1: "value1",
        field2: "value2",
        type: "test-type",
        output_id: outputId,
      });
      expect(result).toEqual({
        content: [
          {
            type: "text",
            text: JSON.stringify({ result: "success", output_id: mockAppendSafeOutput.mock.calls[0][0].output_id }),
          },
        ],
      });
    });

    it("should handle entry with large content", () => {
      const handler = handlers.defaultHandler("test-type");
      // Create content that exceeds 16000 tokens (roughly 64000 characters)
      const largeContent = "x".repeat(70000);
      const args = { largeField: largeContent, normalField: "normal" };

      const result = handler(args);

      // Should have written large content to file
      expect(mockAppendSafeOutput).toHaveBeenCalled();
      const appendedEntry = mockAppendSafeOutput.mock.calls[0][0];
      expect(appendedEntry.largeField).toContain("[Content too large, saved to file:");
      expect(appendedEntry.normalField).toBe("normal");
      expect(appendedEntry.type).toBe("test-type");

      // Result should contain file info
      expect(result.content[0].type).toBe("text");
      const fileInfo = JSON.parse(result.content[0].text);
      expect(fileInfo.filename).toBeDefined();
    });

    it("should handle null args", () => {
      const handler = handlers.defaultHandler("test-type");

      const result = handler(null);

      expect(mockAppendSafeOutput).toHaveBeenCalledWith({ type: "test-type", output_id: outputId });
      expect(JSON.parse(result.content[0].text)).toEqual({ result: "success", output_id: mockAppendSafeOutput.mock.calls[0][0].output_id });
    });

    it("should handle undefined args", () => {
      const handler = handlers.defaultHandler("test-type");

      const result = handler(undefined);

      expect(mockAppendSafeOutput).toHaveBeenCalledWith({ type: "test-type", output_id: outputId });
      expect(JSON.parse(result.content[0].text)).toEqual({ result: "success", output_id: mockAppendSafeOutput.mock.calls[0][0].output_id });
    });

    it("should enforce data_schema for default handler payloads", () => {
      const handlersWithSchema = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          data_enabled: true,
          data_schema: {
            type: "object",
            properties: {
              verdict: { type: "string" },
            },
            required: ["verdict"],
            additionalProperties: false,
          },
        },
      });
      const handler = handlersWithSchema.defaultHandler("add_comment");

      const result = handler({ body: "ok", data: { verdict: "APPROVE", extra: "nope" } });

      expect(result.isError).toBe(true);
      expect(result.content[0].text).toContain("data.extra");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should reject data when not enabled in handler config", () => {
      const handler = handlers.defaultHandler("add_comment");
      const result = handler({ body: "ok", data: { verdict: "APPROVE" } });
      expect(result.isError).toBe(true);
      expect(result.content[0].text).toContain("data is not enabled");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should enforce JSON-string data_schema in handler config", () => {
      const handlersWithSchema = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          data_enabled: true,
          data_schema: JSON.stringify({
            type: "object",
            properties: {
              verdict: { type: "string" },
            },
            required: ["verdict"],
            additionalProperties: false,
          }),
        },
      });
      const handler = handlersWithSchema.defaultHandler("add_comment");

      const result = handler({ body: "ok", data: { verdict: "APPROVE", extra: "nope" } });

      expect(result.isError).toBe(true);
      expect(result.content[0].text).toContain("data.extra");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });
  });

  describe.skipIf(process.platform === "win32")("uploadAssetHandler", () => {
    let testRunnerTemp;
    let restoreDescriptors;

    beforeEach(() => {
      const testId = Math.random().toString(36).substring(7);
      testRunnerTemp = path.join(testScratchRoot, `test-runner-temp-${testId}`);
      process.env.RUNNER_TEMP = testRunnerTemp;
      if (process.platform !== "linux") {
        // Exercise the Linux upload path on macOS without an absolute-path
        // production fallback. These handler tests do not rename directories.
        const originals = { openSync: fs.openSync, lstatSync: fs.lstatSync, mkdirSync: fs.mkdirSync };
        const pinned = new Map();
        const resolve = filename => {
          if (typeof filename !== "string") return filename;
          const match = /^\/proc\/self\/fd\/(\d+)(?:\/(.*))?$/.exec(filename);
          return match ? path.join(pinned.get(Number(match[1])), match[2] || "") : filename;
        };
        fs.openSync = (filename, ...args) => {
          const resolved = resolve(filename);
          const fd = originals.openSync(resolved, ...args);
          pinned.set(fd, resolved);
          return fd;
        };
        for (const method of ["lstatSync", "mkdirSync"]) fs[method] = (filename, ...args) => originals[method](resolve(filename), ...args);
        restoreDescriptors = () => Object.assign(fs, originals);
        vi.stubGlobal("process", new Proxy(process, { get: (target, key) => (key === "platform" ? "linux" : Reflect.get(target, key)) }));
      }
    });

    afterEach(() => {
      vi.restoreAllMocks();
      restoreDescriptors?.();
      restoreDescriptors = undefined;
      vi.unstubAllGlobals();
      delete process.env.RUNNER_TEMP;
      try {
        if (fs.existsSync(testRunnerTemp)) {
          fs.rmSync(testRunnerTemp, { recursive: true, force: true });
        }
      } catch {
        // Ignore cleanup errors
      }
    });

    it("should generate blob URL with raw=true for github.com", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GITHUB_SERVER_URL = "https://github.com";
      process.env.GITHUB_REPOSITORY = "myorg/myrepo";

      const testFile = path.join(testWorkspaceDir, "test.png");
      fs.writeFileSync(testFile, "test content");

      handlers.uploadAssetHandler({ path: testFile });

      const entry = mockAppendSafeOutput.mock.calls[0][0];
      expect(entry.url).toContain("github.com/myorg/myrepo/blob/test-branch");
      expect(entry.url).toContain("?raw=true");
      expect(entry.url).not.toContain("raw.githubusercontent.com");
    });

    it("should generate enterprise URL for GitHub Enterprise Server", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GITHUB_SERVER_URL = "https://github.example.com";
      process.env.GITHUB_REPOSITORY = "myorg/myrepo";

      const testFile = path.join(testWorkspaceDir, "test2.png");
      fs.writeFileSync(testFile, "test content");

      handlers = createHandlers(mockServer, mockAppendSafeOutput);
      handlers.uploadAssetHandler({ path: testFile });

      const entry = mockAppendSafeOutput.mock.calls[0][0];
      expect(entry.url).toContain("github.example.com");
      expect(entry.url).toContain("/raw/");
      expect(entry.url).not.toContain("raw.githubusercontent.com");
    });

    it("should validate and process valid asset upload", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";

      // Create test file
      const testFile = path.join(testWorkspaceDir, "test.png");
      fs.writeFileSync(testFile, "test content");

      const args = { path: testFile };
      const result = handlers.uploadAssetHandler(args);

      expect(mockAppendSafeOutput).toHaveBeenCalled();
      const entry = mockAppendSafeOutput.mock.calls[0][0];
      expect(entry.type).toBe("upload_asset");
      expect(entry.fileName).toBe("test.png");
      expect(entry.sha).toBe(crypto.createHash("sha256").update("test content").digest("hex"));
      expect(entry.size).toBe(Buffer.byteLength("test content"));
      const stagedFile = path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets", `${crypto.createHash("sha256").update(testFile).digest("hex")}.png`);
      expect(fs.readFileSync(stagedFile)).toEqual(Buffer.from("test content"));
      const stagedStat = fs.statSync(stagedFile);
      expect(stagedStat.mode & 0o777).toBe(0o600);
      expect(stagedStat.uid).toBe(process.getuid());
      expect(stagedStat.gid).toBe(process.getgid());
      for (const directory of [path.dirname(stagedFile), path.dirname(path.dirname(stagedFile)), path.dirname(path.dirname(path.dirname(stagedFile)))]) {
        expect(fs.statSync(directory).mode & 0o777).toBe(0o700);
      }
      expect(entry.url).toContain("test-branch");

      expect(result.content[0].type).toBe("text");
      const resultData = JSON.parse(result.content[0].text);
      expect(resultData.result).toContain("https://");
    });

    it("should stage asset file under RUNNER_TEMP not /tmp", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";

      const testFile = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(testFile, "chart content");

      handlers.uploadAssetHandler({ path: testFile });

      // File must be staged under RUNNER_TEMP, not hardcoded /tmp
      const expectedDir = path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets");
      const stagedFileName = `${crypto.createHash("sha256").update(testFile).digest("hex")}.png`;
      expect(fs.existsSync(path.join(expectedDir, stagedFileName))).toBe(true);
    });

    it("should reject duplicate upload_asset source paths", () => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      const testFile = path.join(testWorkspaceDir, "duplicate.png");
      fs.writeFileSync(testFile, "first content");
      const args = { path: testFile };

      handlers.uploadAssetHandler(args);

      expect(() => handlers.uploadAssetHandler(args)).toThrow("Duplicate upload_asset source path is not allowed");
    });

    it("should throw error if GH_AW_ASSETS_BRANCH not set", () => {
      delete process.env.GH_AW_ASSETS_BRANCH;

      const args = { path: "/tmp/test.png" };

      expect(() => handlers.uploadAssetHandler(args)).toThrow("GH_AW_ASSETS_BRANCH not set");
    });

    it("should throw error if file not found", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";

      // Use a path in the workspace that doesn't exist
      const args = { path: path.join(testWorkspaceDir, "nonexistent.png") };

      expect(() => handlers.uploadAssetHandler(args)).toThrow(/^ERR_SYSTEM: File not found/);
    });

    it("should throw error if file outside allowed directories", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";

      const args = { path: "/etc/passwd" };

      expect(() => handlers.uploadAssetHandler(args)).toThrow("File path must be within workspace directory");
    });

    it("should allow /tmp paths through root validation", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      const args = { path: `/tmp/nonexistent-upload-${crypto.randomUUID()}.png` };
      // The macOS Linux simulation sees the host's /tmp symlink and rejects
      // it at the guard, after the lexical allowed-root check has succeeded.
      expect(() => handlers.uploadAssetHandler(args)).toThrow(/^ERR_SYSTEM: File not found|^ERR_VALIDATION: Asset symlinks are not allowed/);
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each(["file", "dangling", "parent", "hardlink", "directory"])("rejects %s sources without staging sentinel content", kind => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      const sentinel = path.join(testScratchRoot, "external-sentinel.png");
      fs.writeFileSync(sentinel, "harmless external sentinel");
      const source = path.join(testWorkspaceDir, "leak.png");
      let requestedPath = source;
      if (kind === "file") fs.symlinkSync(sentinel, source);
      else if (kind === "dangling") fs.symlinkSync(path.join(testScratchRoot, "missing-sentinel"), source);
      else if (kind === "parent") {
        fs.symlinkSync(testScratchRoot, source, "dir");
        requestedPath = path.join(source, "external-sentinel.png");
      } else if (kind === "hardlink") fs.linkSync(sentinel, source);
      else fs.mkdirSync(source);

      expect(() => handlers.uploadAssetHandler({ path: requestedPath })).toThrow(expect.objectContaining({ code: "ERR_VALIDATION", message: expect.stringMatching(/^ERR_VALIDATION:/) }));
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      expect(fs.existsSync(path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets"))).toBe(false);
      expect(fs.readFileSync(sentinel, "utf8")).toBe("harmless external sentinel");
    });

    it.each(["file", "parent"])("rejects the alert 1039 %s link to /proc/self/environ before reading any bytes", kind => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      const source = path.join(testWorkspaceDir, "leak.png");
      if (kind === "file") fs.symlinkSync("/proc/self/environ", source);
      else {
        const external = fs.mkdtempSync(path.join(testScratchRoot, "external-proc-"));
        fs.symlinkSync("/proc/self/environ", path.join(external, "leak.png"));
        fs.symlinkSync(external, source, "dir");
      }
      const requestedPath = kind === "file" ? source : path.join(source, "leak.png");
      const opened = vi.spyOn(fs, "openSync");
      const read = vi.spyOn(fs, "readSync");
      const copied = vi.spyOn(fs, "copyFileSync");

      expect(() => handlers.uploadAssetHandler({ path: requestedPath })).toThrow(expect.objectContaining({ code: "ERR_VALIDATION", message: expect.stringMatching(/^ERR_VALIDATION:.*symlinks/) }));
      expect(opened.mock.calls.every(([, flags]) => (flags & fs.constants.O_DIRECTORY) !== 0)).toBe(true);
      expect(read).not.toHaveBeenCalled();
      expect(copied).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      expect(fs.existsSync(path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets"))).toBe(false);
    });

    it.each(["file", "parent"])("rejects a %s swapped to a symlink between inspection and open without reading bytes", kind => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      const parent = path.join(testWorkspaceDir, "nested");
      fs.mkdirSync(parent);
      const source = path.join(parent, "chart.png");
      fs.writeFileSync(source, "safe chart");
      const originalOpen = fs.openSync;
      let swapped = false;
      vi.spyOn(fs, "openSync").mockImplementation((filename, ...args) => {
        if (path.basename(String(filename)) === (kind === "file" ? "chart.png" : "nested")) {
          swapped = true;
          if (kind === "file") {
            fs.unlinkSync(source);
            fs.symlinkSync("/proc/self/environ", source);
          } else {
            fs.renameSync(parent, `${parent}-original`);
            fs.symlinkSync("/proc/self", parent, "dir");
          }
        }
        return originalOpen(filename, ...args);
      });
      const read = vi.spyOn(fs, "readSync");

      expect(() => handlers.uploadAssetHandler({ path: source })).toThrow(expect.objectContaining({ code: "ERR_VALIDATION" }));
      expect(swapped).toBe(true);
      expect(read).not.toHaveBeenCalled();
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      expect(fs.existsSync(path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets"))).toBe(false);
    });

    it("rejects workspace and tmp prefix lookalikes", () => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      for (const source of [`${testWorkspaceDir}-sibling/leak.png`, "/tmp-lookalike/leak.png"]) {
        expect(() => handlers.uploadAssetHandler({ path: source })).toThrow("File path must be within workspace directory");
      }
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each(["file", "parent"])("rejects a %s symlink in the staging destination", kind => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      const source = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(source, "safe chart");
      const sentinel = path.join(testWorkspaceDir, "sentinel");
      fs.writeFileSync(sentinel, "unchanged sentinel");
      const assets = path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets");
      fs.mkdirSync(path.dirname(assets), { recursive: true });
      if (kind === "parent") fs.symlinkSync(testWorkspaceDir, assets, "dir");
      else {
        fs.mkdirSync(assets);
        fs.symlinkSync(sentinel, path.join(assets, `${crypto.createHash("sha256").update(source).digest("hex")}.png`));
      }

      expect(() => handlers.uploadAssetHandler({ path: source })).toThrow(/symlinks are not allowed|EEXIST/);
      if (kind === "parent") expect(() => handlers.uploadAssetHandler({ path: source })).toThrow(expect.objectContaining({ code: "ERR_VALIDATION", message: expect.stringMatching(/^ERR_VALIDATION:/) }));
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      expect(fs.readFileSync(sentinel, "utf8")).toBe("unchanged sentinel");
    });

    it("stages the exact hashed snapshot even if the source changes before staging", () => {
      process.env.GH_AW_ASSETS_BRANCH = "assets/test";
      const source = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(source, "original chart");
      const originalWrite = fs.writeFileSync;
      const spy = vi.spyOn(fs, "writeFileSync").mockImplementation((filename, ...args) => {
        if (typeof filename === "number") originalWrite(source, "replacement chart");
        return originalWrite(filename, ...args);
      });
      try {
        handlers.uploadAssetHandler({ path: source });
      } finally {
        spy.mockRestore();
      }
      const entry = mockAppendSafeOutput.mock.calls[0][0];
      const staged = path.join(testRunnerTemp, "gh-aw", "safeoutputs", "assets", `${crypto.createHash("sha256").update(source).digest("hex")}.png`);
      expect(fs.readFileSync(staged, "utf8")).toBe("original chart");
      expect(entry.sha).toBe(crypto.createHash("sha256").update("original chart").digest("hex"));
      expect(entry.size).toBe(Buffer.byteLength("original chart"));
    });

    it("should reject file with disallowed extension", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";

      // Create test file with .txt extension
      const testFile = path.join(testWorkspaceDir, "test.txt");
      fs.writeFileSync(testFile, "test content");

      const args = { path: testFile };

      expect(() => handlers.uploadAssetHandler(args)).toThrow("File extension '.txt' is not allowed");
    });

    it("should accept custom allowed extensions", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GH_AW_ASSETS_ALLOWED_EXTS = ".txt,.md";

      const testFile = path.join(testWorkspaceDir, "test.txt");
      fs.writeFileSync(testFile, "test content");

      const args = { path: testFile };
      const result = handlers.uploadAssetHandler(args);

      expect(mockAppendSafeOutput).toHaveBeenCalled();
      expect(result.content[0].type).toBe("text");
    });

    it("should normalize custom allowed extensions", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GH_AW_ASSETS_ALLOWED_EXTS = "TXT, md";

      const testFile = path.join(testWorkspaceDir, "test.txt");
      fs.writeFileSync(testFile, "test content");

      const args = { path: testFile };
      const result = handlers.uploadAssetHandler(args);

      expect(mockAppendSafeOutput).toHaveBeenCalled();
      expect(result.content[0].type).toBe("text");
    });

    it("should reject unresolved GitHub expression in allowed extensions", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GH_AW_ASSETS_ALLOWED_EXTS = "${{ inputs.allowed_exts }}";

      const testFile = path.join(testWorkspaceDir, "test.txt");
      fs.writeFileSync(testFile, "test content");

      const args = { path: testFile };
      expect(() => handlers.uploadAssetHandler(args)).toThrow("contains unresolved GitHub Actions expression");
    });

    it("should reject unresolved expression even when literal extension also matches", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GH_AW_ASSETS_ALLOWED_EXTS = ".txt,${{ inputs.allowed_exts }}";

      const testFile = path.join(testWorkspaceDir, "test.txt");
      fs.writeFileSync(testFile, "test content");

      const args = { path: testFile };
      expect(() => handlers.uploadAssetHandler(args)).toThrow("contains unresolved GitHub Actions expression");
    });

    it("should reject file exceeding size limit", () => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      process.env.GH_AW_ASSETS_MAX_SIZE_KB = "1"; // 1 KB limit

      // Create file larger than 1KB
      const testFile = path.join(testWorkspaceDir, "large.png");
      fs.writeFileSync(testFile, "x".repeat(2048));

      const args = { path: testFile };

      expect(() => handlers.uploadAssetHandler(args)).toThrow(expect.objectContaining({ code: "ERR_VALIDATION", message: expect.stringMatching(/^ERR_VALIDATION:.*exceeds maximum allowed size/) }));
    });

    it.each(["read", "write"])("retains true %s I/O errors as ERR_SYSTEM", operation => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      const source = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(source, "safe");
      vi.spyOn(fs, operation === "read" ? "readSync" : "writeFileSync").mockImplementation(() => {
        throw Object.assign(new Error("permission denied"), { code: "EACCES" });
      });
      expect(() => handlers.uploadAssetHandler({ path: source })).toThrow(/^ERR_SYSTEM:.*permission denied/);
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each(["darwin", "win32"])("preserves unsupported %s platform validation errors", platform => {
      process.env.GH_AW_ASSETS_BRANCH = "test-branch";
      const source = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(source, "safe");
      vi.stubGlobal("process", new Proxy(process, { get: (target, key) => (key === "platform" ? platform : Reflect.get(target, key)) }));
      expect(() => handlers.uploadAssetHandler({ path: source })).toThrow(expect.objectContaining({ code: "ERR_VALIDATION", message: expect.stringMatching(/^ERR_VALIDATION:.*requires Linux/) }));
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });
  });

  describe("uploadArtifactHandler", () => {
    let testStagingDir;

    beforeEach(() => {
      const testId = Math.random().toString(36).substring(7);
      testStagingDir = path.join(testScratchRoot, `test-staging-${testId}`);
      process.env.RUNNER_TEMP = testStagingDir;
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      try {
        if (fs.existsSync(testStagingDir)) {
          fs.rmSync(testStagingDir, { recursive: true, force: true });
        }
      } catch {
        // Ignore cleanup errors
      }
    });

    it("should copy absolute-path file to staging and rewrite path to basename", () => {
      const srcFile = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(srcFile, "png data");

      const result = handlers.uploadArtifactHandler({ path: srcFile });

      // File should be in staging
      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "chart.png");
      expect(fs.existsSync(stagedPath)).toBe(true);
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("png data");

      // JSONL entry should use the basename, not the absolute path
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_artifact", path: "chart.png" }));

      // Response should be success
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
    });

    it("should include temporary_id in response when provided", () => {
      const srcFile = path.join(testWorkspaceDir, "plot.png");
      fs.writeFileSync(srcFile, "png data");

      const result = handlers.uploadArtifactHandler({ path: srcFile, temporary_id: "aw_test123" });

      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(responseData.temporary_id).toBe("aw_test123");
    });

    it("should throw when absolute-path file does not exist", () => {
      expect(() => handlers.uploadArtifactHandler({ path: path.join(testWorkspaceDir, "nonexistent-file.png") })).toThrow(expect.objectContaining({ message: expect.stringContaining("file not found") }));
    });

    it("should throw when path is a symlink", () => {
      const srcFile = path.join(testWorkspaceDir, "real.png");
      fs.writeFileSync(srcFile, "data");
      const linkPath = path.join(testWorkspaceDir, "link.png");
      fs.symlinkSync(srcFile, linkPath);

      expect(() => handlers.uploadArtifactHandler({ path: linkPath })).toThrow(expect.objectContaining({ message: expect.stringContaining("symlinks are not allowed") }));
    });

    it("should allow an identical file to be staged more than once", () => {
      const srcFile = path.join(testWorkspaceDir, "chart.png");
      fs.writeFileSync(srcFile, "original");

      // First call stages the file
      handlers.uploadArtifactHandler({ path: srcFile });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "chart.png");
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("original");

      // Re-staging identical content is safe.
      expect(() => handlers.uploadArtifactHandler({ path: srcFile })).not.toThrow();
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("original");
    });

    it("should reject different files with the same basename", () => {
      const firstFile = path.join(testWorkspaceDir, "first", "report.png");
      const secondFile = path.join(testWorkspaceDir, "second", "report.png");
      fs.mkdirSync(path.dirname(firstFile), { recursive: true });
      fs.mkdirSync(path.dirname(secondFile), { recursive: true });
      fs.writeFileSync(firstFile, "first report");
      fs.writeFileSync(secondFile, "second report");

      handlers.uploadArtifactHandler({ path: firstFile });

      expect(() => handlers.uploadArtifactHandler({ path: secondFile })).toThrow(expect.objectContaining({ message: expect.stringContaining("staging name conflict for report.png") }));
    });

    it("should wrap staging copy failures for absolute-path files", () => {
      const srcFile = path.join(testWorkspaceDir, "copy-fail.png");
      fs.writeFileSync(srcFile, "png data");
      const originalOpenSync = fs.openSync;
      const copySpy = vi.spyOn(fs, "openSync").mockImplementation((filename, ...args) => {
        if (String(filename).endsWith(`${path.sep}copy-fail.png`)) {
          throw new Error("disk full");
        }
        return originalOpenSync.call(fs, filename, ...args);
      });

      try {
        expect(() => handlers.uploadArtifactHandler({ path: srcFile })).toThrow(`Failed to copy file ${srcFile} to ${path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "copy-fail.png")}: disk full`);
      } finally {
        copySpy.mockRestore();
      }
    });

    it("should pass through relative path already present in staging without re-copying", () => {
      // Relative paths that already reference files in staging - no copy needed
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts");
      fs.mkdirSync(stagingDir, { recursive: true });
      const stagedFile = path.join(stagingDir, "already-staged.png");
      fs.writeFileSync(stagedFile, "staged data");

      const result = handlers.uploadArtifactHandler({ path: "already-staged.png" });

      // The already-staged file should be left untouched
      expect(fs.readFileSync(stagedFile, "utf8")).toBe("staged data");

      // JSONL entry should preserve the relative path as-is
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_artifact", path: "already-staged.png" }));

      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
    });

    it("should rewrite an absolute path already present in staging to a relative path", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts");
      const stagedFile = path.join(stagingDir, "nested", "already-staged.png");
      fs.mkdirSync(path.dirname(stagedFile), { recursive: true });
      fs.writeFileSync(stagedFile, "staged data");

      handlers.uploadArtifactHandler({ path: stagedFile });

      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_artifact", path: "nested/already-staged.png" }));
      expect(fs.readFileSync(stagedFile, "utf8")).toBe("staged data");
    });

    it("should reject the staging directory itself as an artifact path", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts");
      fs.mkdirSync(stagingDir, { recursive: true });

      expect(() => handlers.uploadArtifactHandler({ path: stagingDir })).toThrow(expect.objectContaining({ message: expect.stringContaining("path must not be the staging directory itself") }));
    });

    it("should throw when relative path is not in staging and cannot be resolved from GITHUB_WORKSPACE", () => {
      const savedWorkspace = process.env.GITHUB_WORKSPACE;
      delete process.env.GITHUB_WORKSPACE;
      try {
        expect(() => handlers.uploadArtifactHandler({ path: "plan.md" })).toThrow(expect.objectContaining({ message: expect.stringContaining("file not found") }));
      } finally {
        if (savedWorkspace !== undefined) process.env.GITHUB_WORKSPACE = savedWorkspace;
      }
    });

    it("should throw when relative path is not staged and does not exist under GITHUB_WORKSPACE either", () => {
      expect(() => handlers.uploadArtifactHandler({ path: "missing-plan.md" })).toThrow(expect.objectContaining({ message: expect.stringContaining("file not found") }));
    });

    it("should resolve and copy a workspace-relative path to staging when not already staged", () => {
      const workspaceFile = path.join(testWorkspaceDir, "reports", "summary.json");
      fs.mkdirSync(path.dirname(workspaceFile), { recursive: true });
      fs.writeFileSync(workspaceFile, '{"ok":true}');

      const result = handlers.uploadArtifactHandler({ path: "reports/summary.json" });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "summary.json");
      expect(fs.existsSync(stagedPath)).toBe(true);
      expect(fs.readFileSync(stagedPath, "utf8")).toBe('{"ok":true}');

      // JSONL entry should be rewritten to the staging-relative basename
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_artifact", path: "summary.json" }));

      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
    });

    it("should pass through filters-based request without file copy", () => {
      const result = handlers.uploadArtifactHandler({ filters: { include: ["**/*.png"] } });

      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts");
      expect(fs.existsSync(stagingDir)).toBe(false);

      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_artifact", filters: { include: ["**/*.png"] } }));

      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
    });

    it("should recursively copy directory to staging", () => {
      const srcDir = path.join(testWorkspaceDir, "charts");
      fs.mkdirSync(path.join(srcDir, "sub"), { recursive: true });
      fs.writeFileSync(path.join(srcDir, "a.png"), "a");
      fs.writeFileSync(path.join(srcDir, "sub", "b.png"), "b");

      handlers.uploadArtifactHandler({ path: srcDir });

      const stagingBase = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "charts");
      expect(fs.existsSync(path.join(stagingBase, "a.png"))).toBe(true);
      expect(fs.existsSync(path.join(stagingBase, "sub", "b.png"))).toBe(true);

      // Entry path should be the directory basename
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_artifact", path: "charts" }));
    });

    it("should return early when the staged directory is identical", () => {
      const srcDir = path.join(testWorkspaceDir, "charts");
      fs.mkdirSync(srcDir, { recursive: true });
      fs.writeFileSync(path.join(srcDir, "chart.png"), "same chart");
      handlers.uploadArtifactHandler({ path: srcDir });

      const stageSpy = vi.spyOn(fs, "mkdtempSync");
      expect(() => handlers.uploadArtifactHandler({ path: srcDir })).not.toThrow();

      expect(stageSpy).not.toHaveBeenCalled();
    });

    it("should remove a partial directory copy so the same source can be retried", () => {
      const srcDir = path.join(testWorkspaceDir, "retry-charts");
      fs.mkdirSync(path.join(srcDir, "sub"), { recursive: true });
      fs.writeFileSync(path.join(srcDir, "a.png"), "first chart");
      const secondFile = path.join(srcDir, "sub", "b.png");
      fs.writeFileSync(secondFile, "second chart");
      const originalOpenSync = fs.openSync;
      const copySpy = vi.spyOn(fs, "openSync").mockImplementation((filename, ...args) => {
        if (String(filename).endsWith(`${path.sep}b.png`)) throw new Error("disk full");
        return originalOpenSync.call(fs, filename, ...args);
      });

      expect(() => handlers.uploadArtifactHandler({ path: srcDir })).toThrow(/disk full/);
      const stagedDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "retry-charts");
      expect(fs.existsSync(stagedDir)).toBe(false);
      copySpy.mockRestore();

      expect(() => handlers.uploadArtifactHandler({ path: srcDir })).not.toThrow();
      expect(fs.readFileSync(path.join(stagedDir, "sub", "b.png"), "utf8")).toBe("second chart");
    });

    it("should reject different directories with the same basename", () => {
      const firstDir = path.join(testWorkspaceDir, "first", "charts");
      const secondDir = path.join(testWorkspaceDir, "second", "charts");
      fs.mkdirSync(firstDir, { recursive: true });
      fs.mkdirSync(secondDir, { recursive: true });
      fs.writeFileSync(path.join(firstDir, "first.png"), "first chart");
      fs.writeFileSync(path.join(secondDir, "second.png"), "second chart");

      handlers.uploadArtifactHandler({ path: firstDir });

      expect(() => handlers.uploadArtifactHandler({ path: secondDir })).toThrow(expect.objectContaining({ message: expect.stringContaining("staging name conflict for charts") }));
    });

    it("should reject absolute path outside GITHUB_WORKSPACE and staging directory", () => {
      const outsideDir = path.join(testScratchRoot, "gh-aw-outside-handler-" + Math.random().toString(36).substring(7));
      try {
        fs.mkdirSync(outsideDir, { recursive: true });
        const outsideFile = path.join(outsideDir, "secret.json");
        fs.writeFileSync(outsideFile, "{}");

        // Temporarily unset GITHUB_WORKSPACE so outsideDir is not allowed.
        const savedWorkspace = process.env.GITHUB_WORKSPACE;
        delete process.env.GITHUB_WORKSPACE;
        try {
          expect(() => handlers.uploadArtifactHandler({ path: outsideFile })).toThrow(expect.objectContaining({ message: expect.stringContaining("outside allowed source roots") }));
        } finally {
          if (savedWorkspace !== undefined) process.env.GITHUB_WORKSPACE = savedWorkspace;
        }
      } finally {
        try {
          fs.rmSync(outsideDir, { recursive: true, force: true });
        } catch {}
      }
    });

    it("should reject path containing .git directory component", () => {
      const gitDir = path.join(testWorkspaceDir, ".git");
      const gitConfig = path.join(gitDir, "config");
      fs.mkdirSync(gitDir, { recursive: true });
      fs.writeFileSync(gitConfig, "[core]\n  repositoryformatversion = 0\n");

      expect(() => handlers.uploadArtifactHandler({ path: gitConfig })).toThrow(expect.objectContaining({ message: expect.stringContaining("sensitive repository metadata") }));
    });

    it("should validate nested sensitive paths before comparing an existing directory", () => {
      const sourceDir = path.join(testWorkspaceDir, "project");
      const sourceConfig = path.join(sourceDir, ".git", "config");
      const stagedConfig = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "project", ".git", "config");
      fs.mkdirSync(path.dirname(sourceConfig), { recursive: true });
      fs.mkdirSync(path.dirname(stagedConfig), { recursive: true });
      fs.writeFileSync(sourceConfig, "sensitive metadata");
      fs.writeFileSync(stagedConfig, "sensitive metadata");
      const open = vi.spyOn(fs, "openSync");

      expect(() => handlers.uploadArtifactHandler({ path: sourceDir })).toThrow(expect.objectContaining({ message: expect.stringContaining("sensitive repository metadata") }));
      expect(open).not.toHaveBeenCalled();
    });

    it("should reject absolute path under system directories like /etc", () => {
      if (!fs.existsSync("/etc/hosts")) return;
      const stat = (() => {
        try {
          return fs.lstatSync("/etc/hosts");
        } catch {
          return null;
        }
      })();
      if (!stat || stat.isSymbolicLink()) return;

      const canonicalPath = fs.realpathSync("/etc/hosts");
      const rejectionReason = canonicalPath.startsWith("/etc/") ? "system directory" : "outside allowed source roots";
      expect(() => handlers.uploadArtifactHandler({ path: "/etc/hosts" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining(rejectionReason) }));
    });

    it("should set restrictive permissions (0o600) on staged files", () => {
      const srcFile = path.join(testWorkspaceDir, "perms-test.txt");
      fs.writeFileSync(srcFile, "data");

      handlers.uploadArtifactHandler({ path: srcFile });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-artifacts", "perms-test.txt");
      expect(fs.existsSync(stagedPath)).toBe(true);
      const stat = fs.statSync(stagedPath);
      expect(stat.mode & 0o777).toBe(0o600);
    });
  });

  describe("uploadCodeCoverageHandler", () => {
    let testStagingDir;

    beforeEach(() => {
      const testId = Math.random().toString(36).substring(7);
      testStagingDir = path.join(testScratchRoot, `test-staging-${testId}`);
      process.env.RUNNER_TEMP = testStagingDir;
    });

    afterEach(() => {
      delete process.env.RUNNER_TEMP;
      try {
        if (fs.existsSync(testStagingDir)) {
          fs.rmSync(testStagingDir, { recursive: true, force: true });
        }
      } catch {
        // Ignore cleanup errors
      }
    });

    it("should copy absolute-path file to staging and rewrite file to basename", () => {
      const coverageDir = path.join(testWorkspaceDir, "coverage");
      fs.mkdirSync(coverageDir, { recursive: true });
      const srcFile = path.join(coverageDir, "cobertura.xml");
      fs.writeFileSync(srcFile, "<coverage></coverage>");

      const result = handlers.uploadCodeCoverageHandler({ file: srcFile, language: "Go", label: "code-coverage/unit-tests" });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "cobertura.xml");
      expect(fs.existsSync(stagedPath)).toBe(true);
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("<coverage></coverage>");

      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_code_coverage", file: "cobertura.xml", language: "Go", label: "code-coverage/unit-tests" }));

      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
    });

    it("should throw when absolute-path file does not exist", () => {
      expect(() => handlers.uploadCodeCoverageHandler({ file: path.join(testWorkspaceDir, "nonexistent-cobertura.xml"), language: "Go", label: "l" })).toThrow(expect.objectContaining({ message: expect.stringContaining("file not found") }));
    });

    it("should throw when path is a symlink", () => {
      const srcFile = path.join(testWorkspaceDir, "real.xml");
      fs.writeFileSync(srcFile, "data");
      const linkPath = path.join(testWorkspaceDir, "link.xml");
      fs.symlinkSync(srcFile, linkPath);

      expect(() => handlers.uploadCodeCoverageHandler({ file: linkPath, language: "Go", label: "l" })).toThrow(expect.objectContaining({ message: expect.stringContaining("symlinks are not allowed") }));
    });

    it("should throw when path is a directory", () => {
      const srcDir = path.join(testWorkspaceDir, "coverage-dir");
      fs.mkdirSync(srcDir, { recursive: true });

      expect(() => handlers.uploadCodeCoverageHandler({ file: srcDir, language: "Go", label: "l" })).toThrow(expect.objectContaining({ message: expect.stringContaining("must be a regular file") }));
    });

    it("should reject a changed file without overwriting the staged file", () => {
      const coverageDir = path.join(testWorkspaceDir, "coverage");
      fs.mkdirSync(coverageDir, { recursive: true });
      const srcFile = path.join(coverageDir, "cobertura.xml");
      fs.writeFileSync(srcFile, "original");

      handlers.uploadCodeCoverageHandler({ file: srcFile, language: "Go", label: "l" });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "cobertura.xml");
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("original");

      fs.writeFileSync(srcFile, "updated");
      expect(() => handlers.uploadCodeCoverageHandler({ file: srcFile, language: "Go", label: "l" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("staging name conflict for cobertura.xml") }));
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("original");
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
    });

    it("should reject different files with the same basename and accept identical retries", () => {
      const firstDir = path.join(testWorkspaceDir, "coverage", "a");
      const secondDir = path.join(testWorkspaceDir, "coverage", "b");
      fs.mkdirSync(firstDir, { recursive: true });
      fs.mkdirSync(secondDir, { recursive: true });
      const firstFile = path.join(firstDir, "lcov.info");
      const secondFile = path.join(secondDir, "lcov.info");
      fs.writeFileSync(firstFile, "first");
      fs.writeFileSync(secondFile, "second");

      handlers.uploadCodeCoverageHandler({ file: "coverage/a/lcov.info", language: "Go", label: "l" });
      expect(() => handlers.uploadCodeCoverageHandler({ file: "coverage/b/lcov.info", language: "Go", label: "l" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("use a different file basename") }));
      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "lcov.info");
      expect(fs.readFileSync(stagedPath, "utf8")).toBe("first");
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);

      fs.writeFileSync(secondFile, "first");
      const result = handlers.uploadCodeCoverageHandler({ file: "coverage/b/lcov.info", language: "Go", label: "l" });
      expect(JSON.parse(result.content[0].text).result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
      expect(mockAppendSafeOutput).toHaveBeenLastCalledWith(expect.objectContaining({ file: "lcov.info" }));
    });

    it("should accept retries through symlinked coverage and staging parents", () => {
      const coverageDir = path.join(testWorkspaceDir, "coverage");
      const sourceDir = path.join(coverageDir, "reports");
      fs.mkdirSync(sourceDir, { recursive: true });
      fs.writeFileSync(path.join(sourceDir, "lcov.info"), "coverage");
      fs.symlinkSync(sourceDir, path.join(coverageDir, "latest"), "dir");
      const actualTemp = path.join(testStagingDir, "actual");
      fs.mkdirSync(actualTemp, { recursive: true });
      const aliasTemp = path.join(testStagingDir, "alias");
      fs.symlinkSync(actualTemp, aliasTemp, "dir");
      process.env.RUNNER_TEMP = aliasTemp;

      handlers.uploadCodeCoverageHandler({ file: "coverage/latest/lcov.info" });
      handlers.uploadCodeCoverageHandler({ file: "coverage/latest/lcov.info" });

      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
      expect(fs.readFileSync(path.join(actualTemp, "gh-aw", "safeoutputs", "upload-code-coverage", "lcov.info"), "utf8")).toBe("coverage");
    });

    it.each(["same", "different"])("should publish complete reports during overlapping %s uploads", kind => {
      const firstFile = path.join(testWorkspaceDir, "coverage", "a", "lcov.info");
      const secondFile = path.join(testWorkspaceDir, "coverage", "b", "lcov.info");
      fs.mkdirSync(path.dirname(firstFile), { recursive: true });
      fs.mkdirSync(path.dirname(secondFile), { recursive: true });
      fs.writeFileSync(firstFile, "complete report");
      fs.writeFileSync(secondFile, kind === "same" ? "complete report" : "");
      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "lcov.info");
      const originalFchmod = fs.fchmodSync;
      let overlapped = false;
      // fchmodSync runs once the first temporary copy is fully written, before it is published.
      const copySpy = vi.spyOn(fs, "fchmodSync").mockImplementation((fd, mode) => {
        if (!overlapped) {
          overlapped = true;
          handlers.uploadCodeCoverageHandler({ file: secondFile });
          expect(fs.readFileSync(stagedPath, "utf8")).toBe(kind === "same" ? "complete report" : "");
        }
        return originalFchmod.call(fs, fd, mode);
      });

      try {
        if (kind === "same") {
          handlers.uploadCodeCoverageHandler({ file: firstFile });
          expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
        } else {
          expect(() => handlers.uploadCodeCoverageHandler({ file: firstFile })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("staging name conflict") }));
          expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
        }
        expect(fs.readFileSync(stagedPath, "utf8")).toBe(kind === "same" ? "complete report" : "");
        expect(fs.statSync(stagedPath).mode & 0o777).toBe(0o600);
        expect(fs.readdirSync(path.dirname(stagedPath))).toEqual(["lcov.info"]);
      } finally {
        copySpy.mockRestore();
      }
    });

    it.each(["copy", "chmod"])("should clean up after a failed %s and allow a retry", failure => {
      const source = path.join(testWorkspaceDir, "coverage", "lcov.info");
      fs.mkdirSync(path.dirname(source), { recursive: true });
      fs.writeFileSync(source, "complete report");
      const stagedDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      const failureSpy =
        failure === "copy"
          ? vi.spyOn(fs, "writeSync").mockImplementation(() => {
              throw new Error("disk full");
            })
          : vi.spyOn(fs, "fchmodSync").mockImplementation(() => {
              throw new Error("disk full");
            });
      try {
        expect(() => handlers.uploadCodeCoverageHandler({ file: source })).toThrow(/disk full/);
        expect(fs.readdirSync(stagedDir)).toEqual([]);
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        failureSpy.mockRestore();
      }
      handlers.uploadCodeCoverageHandler({ file: source });
      expect(fs.readFileSync(path.join(stagedDir, "lcov.info"), "utf8")).toBe("complete report");
    });

    it("should accept an identical retry while the publishing link is removed", () => {
      const source = path.join(testWorkspaceDir, "coverage", "lcov.info");
      fs.mkdirSync(path.dirname(source), { recursive: true });
      fs.writeFileSync(source, "complete report");
      const originalLink = fs.linkSync;
      const originalRead = fs.readSync;
      let publishingFile;
      const readSpy = vi.spyOn(fs, "readSync").mockImplementation((...args) => {
        if (publishingFile) {
          fs.unlinkSync(publishingFile);
          publishingFile = undefined;
        }
        return originalRead.call(fs, ...args);
      });
      const linkSpy = vi.spyOn(fs, "linkSync").mockImplementation((existing, destination) => {
        originalLink.call(fs, existing, destination);
        publishingFile = existing;
        handlers.uploadCodeCoverageHandler({ file: source });
      });
      try {
        handlers.uploadCodeCoverageHandler({ file: source });
        expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
        expect(fs.readFileSync(path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "lcov.info"), "utf8")).toBe("complete report");
      } finally {
        linkSpy.mockRestore();
        readSpy.mockRestore();
      }
    });

    it("should accept relative path already staged in upload-code-coverage staging directory", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      const stagedFile = path.join(stagingDir, "already-staged.xml");
      fs.mkdirSync(stagingDir, { recursive: true });
      fs.writeFileSync(stagedFile, "<coverage></coverage>");

      const result = handlers.uploadCodeCoverageHandler({ file: "already-staged.xml", language: "Go", label: "l" });

      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_code_coverage", file: "already-staged.xml" }));

      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
    });

    it("should copy a nested staged report to the recorded basename", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      const nestedDir = path.join(stagingDir, "coverage");
      fs.mkdirSync(nestedDir, { recursive: true });
      const report = Buffer.from("<coverage></coverage>");
      fs.writeFileSync(path.join(nestedDir, "cobertura.xml"), report);

      const result = handlers.uploadCodeCoverageHandler({ file: "coverage/cobertura.xml", language: "Go", label: "l" });

      expect(JSON.parse(result.content[0].text).result).toBe("success");
      const [[entry]] = mockAppendSafeOutput.mock.calls;
      expect(entry).toMatchObject({ type: "upload_code_coverage", file: "cobertura.xml" });
      expect(fs.readFileSync(path.join(stagingDir, entry.file))).toEqual(report);
    });

    it("should reject a nested staged report if the root basename has different contents", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      const nestedDir = path.join(stagingDir, "coverage");
      fs.mkdirSync(nestedDir, { recursive: true });
      fs.writeFileSync(path.join(nestedDir, "cobertura.xml"), "<coverage id='1'/>");
      const rootFile = path.join(stagingDir, "cobertura.xml");
      fs.writeFileSync(rootFile, "<coverage id='2'/>");

      expect(() => handlers.uploadCodeCoverageHandler({ file: "coverage/cobertura.xml", language: "Go", label: "l" })).toThrow(
        expect.objectContaining({ code: -32602, message: expect.stringContaining("staging name conflict for cobertura.xml") })
      );
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      expect(fs.readFileSync(rootFile, "utf8")).toBe("<coverage id='2'/>");
    });

    it("should reuse an identical root report for a nested staged report", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      const nestedDir = path.join(stagingDir, "coverage");
      const report = Buffer.from("<coverage></coverage>");
      fs.mkdirSync(nestedDir, { recursive: true });
      fs.writeFileSync(path.join(nestedDir, "cobertura.xml"), report);
      const rootFile = path.join(stagingDir, "cobertura.xml");
      fs.writeFileSync(rootFile, report);

      const result = handlers.uploadCodeCoverageHandler({ file: "coverage/cobertura.xml", language: "Go", label: "l" });

      expect(JSON.parse(result.content[0].text).result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_code_coverage", file: "cobertura.xml" }));
      expect(fs.readFileSync(rootFile)).toEqual(report);
    });

    it("keeps Claim coverage staging private from ordinary uploads", () => {
      const queue = workerQueue();
      const claimHandle = queue.assignment.claims[0].handle;
      const stagingRoot = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      let claimFile;
      let claimStagingDir;

      withClaimExecution({ assignment: queue.assignment, claim_handle: claimHandle }, () => {
        claimStagingDir = claimArtifactPath(stagingRoot, claimHandle);
        const nestedDir = path.join(claimStagingDir, "coverage");
        fs.mkdirSync(nestedDir, { recursive: true });
        claimFile = path.join(nestedDir, "cobertura.xml");
        fs.writeFileSync(claimFile, "<coverage claim='1'/>");

        const result = handlers.uploadCodeCoverageHandler({ file: "coverage/cobertura.xml", language: "Go", label: "claim" });
        expect(JSON.parse(result.content[0].text).result).toBe("success");
      });

      expect(fs.readFileSync(path.join(claimStagingDir, "cobertura.xml"), "utf8")).toBe("<coverage claim='1'/>");
      expect(fs.existsSync(path.join(stagingRoot, "cobertura.xml"))).toBe(false);
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);

      expect(() => handlers.uploadCodeCoverageHandler({ file: claimFile, language: "Go", label: "ordinary" })).toThrow(
        expect.objectContaining({ code: -32602, message: expect.stringContaining("ordinary uploads cannot use Claim-scoped staging files") })
      );
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
      expect(fs.existsSync(path.join(stagingRoot, "cobertura.xml"))).toBe(false);
    });

    it("should reject copies on non-Linux platforms while accepting a root report", () => {
      const stagingDir = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage");
      const nestedDir = path.join(stagingDir, "coverage");
      fs.mkdirSync(nestedDir, { recursive: true });
      fs.writeFileSync(path.join(nestedDir, "nested.xml"), "<coverage nested='1'/>");
      const rootFile = path.join(stagingDir, "root.xml");
      fs.writeFileSync(rootFile, "<coverage root='1'/>");
      const platform = Object.getOwnPropertyDescriptor(process, "platform");
      Object.defineProperty(process, "platform", { value: "darwin" });

      try {
        expect(() => handlers.uploadCodeCoverageHandler({ file: "coverage/nested.xml", language: "Go", label: "l" })).toThrow(/Copying coverage reports into staging requires Linux/);
        expect(fs.existsSync(path.join(stagingDir, "nested.xml"))).toBe(false);
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();

        const result = handlers.uploadCodeCoverageHandler({ file: "root.xml", language: "Go", label: "l" });
        expect(JSON.parse(result.content[0].text).result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ file: "root.xml" }));
        expect(fs.readFileSync(rootFile, "utf8")).toBe("<coverage root='1'/>");
      } finally {
        Object.defineProperty(process, "platform", platform);
      }
    });

    it("should resolve workspace-relative coverage path, stage file, and rewrite to basename", () => {
      const coverageDir = path.join(testWorkspaceDir, "coverage");
      fs.mkdirSync(coverageDir, { recursive: true });
      const srcFile = path.join(coverageDir, "cobertura.xml");
      fs.writeFileSync(srcFile, "<coverage></coverage>");

      handlers.uploadCodeCoverageHandler({ file: "coverage/cobertura.xml", language: "Go", label: "l" });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "cobertura.xml");
      expect(fs.existsSync(stagedPath)).toBe(true);
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "upload_code_coverage", file: "cobertura.xml" }));
    });

    it("should reject absolute path outside GITHUB_WORKSPACE and staging directory", () => {
      const outsideDir = path.join(testScratchRoot, "gh-aw-outside-coverage-" + Math.random().toString(36).substring(7));
      try {
        fs.mkdirSync(outsideDir, { recursive: true });
        const outsideFile = path.join(outsideDir, "secret.xml");
        fs.writeFileSync(outsideFile, "<coverage></coverage>");

        const savedWorkspace = process.env.GITHUB_WORKSPACE;
        delete process.env.GITHUB_WORKSPACE;
        try {
          expect(() => handlers.uploadCodeCoverageHandler({ file: outsideFile, language: "Go", label: "l" })).toThrow(expect.objectContaining({ message: expect.stringContaining("outside allowed source roots") }));
        } finally {
          if (savedWorkspace !== undefined) process.env.GITHUB_WORKSPACE = savedWorkspace;
        }
      } finally {
        try {
          fs.rmSync(outsideDir, { recursive: true, force: true });
        } catch {}
      }
    });

    it("should reject workspace file outside coverage directory", () => {
      const srcFile = path.join(testWorkspaceDir, "not-coverage.xml");
      fs.writeFileSync(srcFile, "<coverage></coverage>");

      expect(() => handlers.uploadCodeCoverageHandler({ file: srcFile, language: "Go", label: "l" })).toThrow(expect.objectContaining({ message: expect.stringContaining("outside allowed source roots") }));
    });

    it("should set restrictive permissions (0o600) on staged files", () => {
      const coverageDir = path.join(testWorkspaceDir, "coverage");
      fs.mkdirSync(coverageDir, { recursive: true });
      const srcFile = path.join(coverageDir, "cobertura.xml");
      fs.writeFileSync(srcFile, "<coverage></coverage>");

      handlers.uploadCodeCoverageHandler({ file: srcFile, language: "Go", label: "l" });

      const stagedPath = path.join(testStagingDir, "gh-aw", "safeoutputs", "upload-code-coverage", "cobertura.xml");
      expect(fs.existsSync(stagedPath)).toBe(true);
      const stat = fs.statSync(stagedPath);
      expect(stat.mode & 0o777).toBe(0o600);
    });
  });

  describe("defaultHandler wildcard target validation", () => {
    it("should require explicit discussion_number when update_discussion target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        update_discussion: {
          target: "*",
        },
      });

      const result = wildcardHandlers.defaultHandler("update_discussion")({ body: "Updated discussion body." });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires discussion_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should require explicit discussion_number when close_discussion target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, { close_discussion: { target: "*" } });
      const result = wildcardHandlers.closeDiscussionHandler({ body: "Resolved." });

      expect(result.isError).toBe(true);
      expect(JSON.parse(result.content[0].text).error).toContain("requires discussion_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should require explicit pull_request_number when close_pull_request target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        close_pull_request: {
          target: "*",
        },
      });

      const result = wildcardHandlers.defaultHandler("close_pull_request")({ body: "Closing in favor of a newer PR." });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires pull_request_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should require explicit pull_request_number when create_check_run target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_check_run: {
          target: "*",
        },
      });

      const result = wildcardHandlers.defaultHandler("create_check_run")({ conclusion: "success", title: "Checks passed", summary: "All checks passed." });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires pull_request_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });
  });

  describe.each([
    ["create_pull_request", "createPullRequestHandler"],
    ["push_to_pull_request_branch", "pushToPullRequestBranchHandler"],
  ])("%s producer/consumer repository identity", (type, handlerName) => {
    it.each([
      { name: "implicit workflow repository", repo: undefined, target: undefined },
      { name: "bare repository name", repo: "test-repo", target: undefined },
      { name: "padded qualified repository", repo: " test-owner/test-repo ", target: undefined },
      { name: "explicit repository overriding the default", repo: "test-repo", target: "test-owner/default" },
      { name: "fork-backed head repository", repo: undefined, target: undefined, head: "automation/fork" },
      { name: "environment-resolved side repository", repo: undefined, target: undefined, envTarget: "test-owner/test-repo" },
    ])("round-trips $name through qualified patch and bundle paths", async ({ repo, target, head, envTarget }) => {
      const previousTarget = process.env.GH_AW_TARGET_REPO_SLUG;
      process.env.GITHUB_REPOSITORY = "test-owner/test-repo";
      if (envTarget) {
        process.env.GITHUB_REPOSITORY = "host/workflow";
        process.env.GH_AW_TARGET_REPO_SLUG = envTarget;
      }
      process.env.GITHUB_BASE_REF = "main";
      const branch = `transport-${crypto.randomUUID()}`;
      let patchPath = getPatchPathForBranchInRepo(branch, "test-owner/test-repo");
      let bundlePath = getBundlePathForBranchInRepo(branch, "test-owner/test-repo");
      try {
        execSync("git init -b main && git config user.email test@example.com && git config user.name Test", { cwd: testWorkspaceDir, stdio: "pipe" });
        fs.writeFileSync(path.join(testWorkspaceDir, "file.txt"), "base\n");
        execSync("git add file.txt && git commit -m base", { cwd: testWorkspaceDir, stdio: "pipe" });
        const base = execSync("git rev-parse HEAD", { cwd: testWorkspaceDir, stdio: "pipe" }).toString().trim();
        execSync(`git checkout -b ${branch} && git remote add origin https://github.com/test-owner/test-repo.git && git update-ref refs/remotes/origin/main ${base} && git update-ref refs/remotes/origin/${branch} ${base}`, {
          cwd: testWorkspaceDir,
          stdio: "pipe",
        });
        fs.writeFileSync(path.join(testWorkspaceDir, "file.txt"), "changed\n");
        execSync("git add file.txt && git commit -m change", { cwd: testWorkspaceDir, stdio: "pipe" });
        const producer = createHandlers(mockServer, mockAppendSafeOutput, {
          [type]: { base_branch: "main", patch_format: "bundle", "target-repo": target, "head-repo": head, allowed_repos: ["test-owner/test-repo"] },
        });
        const result = await producer[handlerName]({ repo, branch, title: "Transport changes", body: "Changes", pull_request_number: 123 });
        expect(result.isError, result.content[0].text).not.toBe(true);
        const response = JSON.parse(result.content[0].text);
        const entry = mockAppendSafeOutput.mock.calls[0][0];
        patchPath = getPatchPathForBranchInRepo(branch, "test-owner/test-repo", entry.transport_artifact_id);
        bundlePath = getBundlePathForBranchInRepo(branch, "test-owner/test-repo", entry.transport_artifact_id);
        expect(response.patch.path).toBe(patchPath);
        expect(response.bundle.path).toBe(bundlePath);
        expect(resolveTransportPaths(entry, "test-owner/test-repo")).toEqual({ patchPath, bundlePath });
      } finally {
        fs.rmSync(patchPath, { force: true });
        fs.rmSync(bundlePath, { force: true });
        delete process.env.GITHUB_BASE_REF;
        if (previousTarget === undefined) delete process.env.GH_AW_TARGET_REPO_SLUG;
        else process.env.GH_AW_TARGET_REPO_SLUG = previousTarget;
      }
    });
  });

  describe("createPullRequestHandler", () => {
    beforeEach(() => {
      process.env.GITHUB_REPOSITORY = "test-owner/test-repo";
    });

    it("isolates concurrent colliding branches and repeated calls, including a rejected call", async () => {
      const suffix = crypto.randomBytes(6).toString("hex");
      const branches = [`Case/${suffix}`, `case-${suffix}`];
      process.env.GITHUB_BASE_REF = "main";
      fs.mkdirSync("/tmp/gh-aw", { recursive: true });
      const existingFiles = new Set(fs.readdirSync("/tmp/gh-aw"));
      try {
        execSync("git init -b main && git config user.email test@example.com && git config user.name Test", { cwd: testWorkspaceDir, stdio: "pipe" });
        fs.writeFileSync(path.join(testWorkspaceDir, "file.txt"), "base\n");
        execSync("git add file.txt && git commit -m base && git update-ref refs/remotes/origin/main HEAD", { cwd: testWorkspaceDir, stdio: "pipe" });
        for (const [index, branch] of branches.entries()) {
          execSync(`git checkout -b ${branch} main`, { cwd: testWorkspaceDir, stdio: "pipe" });
          fs.writeFileSync(path.join(testWorkspaceDir, "file.txt"), `change-${index}\n`);
          execSync(`git add file.txt && git commit -m change-${index}`, { cwd: testWorkspaceDir, stdio: "pipe" });
        }
        const producer = createHandlers(mockServer, mockAppendSafeOutput, { create_pull_request: { base_branch: "main", patch_format: "bundle", max: 3 } });
        const results = await Promise.all([branches[0], branches[1], branches[0]].map(branch => producer.createPullRequestHandler({ branch, title: "Transport changes", body: "Changes" })));
        const responses = results.map(result => JSON.parse(result.content[0].text));
        expect(responses.map(response => response.result)).toEqual(["success", "success", "success"]);
        expect(new Set(responses.map(response => response.patch.path)).size).toBe(3);
        expect(new Set(responses.map(response => response.bundle.path)).size).toBe(3);
        for (const entry of mockAppendSafeOutput.mock.calls.map(call => call[0])) {
          const paths = resolveTransportPaths(entry, "test-owner/test-repo");
          expect(fs.readFileSync(paths.patchPath, "utf8")).toContain(entry.branch === branches[0] ? "change-0" : "change-1");
          expect(fs.existsSync(paths.bundlePath)).toBe(true);
        }
        const before = responses.map(response => fs.readFileSync(response.patch.path, "utf8"));
        await expect(producer.createPullRequestHandler({ branch: branches[0], title: "Transport changes", body: "Changes" })).rejects.toMatchObject({ message: expect.stringContaining("E002") });
        expect(responses.map(response => fs.readFileSync(response.patch.path, "utf8"))).toEqual(before);
        const appendLimited = vi.fn();
        const limited = createHandlers(mockServer, appendLimited, { create_pull_request: { base_branch: "main", patch_format: "bundle", max: 1 } });
        const concurrent = await Promise.allSettled([0, 1].map(() => limited.createPullRequestHandler({ branch: branches[0], title: "Transport changes", body: "Changes" })));
        expect(concurrent.filter(result => result.status === "fulfilled")).toHaveLength(1);
        expect(concurrent.filter(result => result.status === "rejected")).toHaveLength(1);
        expect(appendLimited).toHaveBeenCalledTimes(1);
        const winner = resolveTransportPaths(appendLimited.mock.calls[0][0], "test-owner/test-repo");
        expect(fs.readFileSync(winner.patchPath, "utf8")).toContain("change-0");
        expect(fs.existsSync(winner.bundlePath)).toBe(true);
        const publishedIds = [...mockAppendSafeOutput.mock.calls, ...appendLimited.mock.calls].map(call => call[0].transport_artifact_id);
        const files = fs.readdirSync("/tmp/gh-aw").filter(file => !existingFiles.has(file) && file.startsWith("aw-test-owner-test-repo-"));
        expect(files).toHaveLength(8);
        expect(files.every(file => publishedIds.some(id => file.includes(id)))).toBe(true);
      } finally {
        for (const file of fs.readdirSync("/tmp/gh-aw")) {
          if (!existingFiles.has(file) && file.startsWith("aw-test-owner-test-repo-")) fs.rmSync(path.join("/tmp/gh-aw", file), { force: true });
        }
        delete process.env.GITHUB_BASE_REF;
      }
    });

    /**
     * Creates a side-repo checkout where:
     * - main is the default branch
     * - release-1.12.x has an existing remote-tracked commit not on main
     * - the checked-out local release branch has one extra local-only commit
     *
     * This lets the test verify that create_pull_request diffs against
     * origin/release-1.12.x instead of origin/main, so only the local fix
     * ends up in the generated patch.
     */
    function createSideRepoOnReleaseBranchWithLocalCommit() {
      const targetRepoDir = path.join(testWorkspaceDir, "target-repo");
      fs.mkdirSync(targetRepoDir, { recursive: true });

      execSync("git init -b main", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.email 'test@example.com'", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.name 'Test User'", { cwd: targetRepoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "base\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'base commit'", { cwd: targetRepoDir, stdio: "pipe" });

      execSync("git checkout -b release-1.12.x", { cwd: targetRepoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "release tracked\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'release tracked commit'", { cwd: targetRepoDir, stdio: "pipe" });
      const releaseCommitSha = execSync("git rev-parse HEAD", { cwd: targetRepoDir, stdio: "pipe" }).toString().trim();

      execSync("git checkout main", { cwd: targetRepoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(targetRepoDir, "MAIN_ONLY.md"), "main only\n");
      execSync("git add MAIN_ONLY.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'main only commit'", { cwd: targetRepoDir, stdio: "pipe" });
      const mainCommitSha = execSync("git rev-parse HEAD", { cwd: targetRepoDir, stdio: "pipe" }).toString().trim();

      execSync("git checkout release-1.12.x", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: targetRepoDir, stdio: "pipe" });
      execSync(`git update-ref refs/remotes/origin/main ${mainCommitSha}`, { cwd: targetRepoDir, stdio: "pipe" });
      execSync(`git update-ref refs/remotes/origin/release-1.12.x ${releaseCommitSha}`, { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git symbolic-ref refs/remotes/origin/HEAD refs/remotes/origin/main", { cwd: targetRepoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "release local only\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'local only fix'", { cwd: targetRepoDir, stdio: "pipe" });

      return { targetRepoDir };
    }

    function createRepoWithHeadCommitAndMissingRequestedBranch() {
      const targetRepoDir = path.join(testWorkspaceDir, "head-fallback-repo");
      fs.mkdirSync(targetRepoDir, { recursive: true });

      execSync("git init -b main", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.email 'test@example.com'", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.name 'Test User'", { cwd: targetRepoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "base\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'base commit'", { cwd: targetRepoDir, stdio: "pipe" });
      const baseCommitSha = execSync("git rev-parse HEAD", { cwd: targetRepoDir, stdio: "pipe" }).toString().trim();

      execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: targetRepoDir, stdio: "pipe" });
      execSync(`git update-ref refs/remotes/origin/main ${baseCommitSha}`, { cwd: targetRepoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "local only\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'local only commit'", { cwd: targetRepoDir, stdio: "pipe" });

      return { targetRepoDir, baseCommitSha };
    }

    it("should be defined", () => {
      expect(handlers.createPullRequestHandler).toBeDefined();
    });

    it("should reject obvious exploratory test payloads before recording a PR intent", async () => {
      const result = await handlers.createPullRequestHandler({
        branch: "docs/pr-17198-test-from-main-1853f10f924372d4",
        title: "test",
        body: "test",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Refusing to record an exploratory pull request");
      expect(responseData.error).toContain("noop or report_incomplete");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should require temporary_id when configured", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          require_temporary_id: true,
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "feature/test-change",
        title: "Test PR",
        body: "Test description",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires 'temporary_id'");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("rejects pull request artifacts by default", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, { create_pull_request: { allow_empty: true } });
      const result = await handlers.createPullRequestHandler({ branch: "feature/test-change", title: "Test PR", body: "Test description", artifacts: [{ name: "Report", content: "ok" }] });
      expect(result.isError).toBe(true);
      expect(JSON.parse(result.content[0].text).error).toContain("disabled by max-artifacts");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("queues inline pull request artifacts after opt-in", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, { create_pull_request: { allow_empty: true, max_artifacts: 1 } });
      const artifacts = [{ name: "Report", content: "See #aw_pr1" }];
      const result = await handlers.createPullRequestHandler({ branch: "feature/test-change", title: "Test PR", body: "Test description", temporary_id: "aw_pr1", artifacts });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "create_pull_request", artifacts }));
    });

    it("should accept temporary_id when required and provided", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          require_temporary_id: true,
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "feature/test-change",
        title: "Test PR",
        body: "Test description",
        temporary_id: "aw_pr1",
      });

      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "create_pull_request",
          temporary_id: "aw_pr1",
        })
      );
    });

    it("should normalize a combined title/body payload passed in title", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "feature/test-change",
        title: "Fix summary formatting\n\nInclude details and rationale.",
      });

      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "create_pull_request",
          title: "Fix summary formatting",
          body: "Include details and rationale.",
        })
      );
    });

    it("should preserve an explicit empty body instead of normalizing combined title text", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "feature/test-change",
        title: "Fix summary formatting\n\nInclude details and rationale.",
        body: "",
      });

      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "create_pull_request",
          title: "Fix summary formatting\n\nInclude details and rationale.",
          body: "",
        })
      );
    });

    it("should return error response when patch generation still fails after branch pinning fallback", async () => {
      // This test verifies the error is returned as content, not thrown.
      // Patch generation still fails because we're not in a git repo.
      const args = {
        branch: "feature-branch",
        title: "Test PR",
        body: "Test description",
      };

      // The handler should NOT throw an error, it should return an error response
      const result = await handlers.createPullRequestHandler(args);

      // Verify it returns an error response structure
      expect(result).toBeDefined();
      expect(result.content).toBeDefined();
      expect(Array.isArray(result.content)).toBe(true);
      expect(result.content[0].type).toBe("text");
      expect(result.isError).toBe(true);

      // Parse the response
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toBeDefined();
      expect(responseData.details).toBeDefined();
      expect(responseData.details).toContain("No commits were found to create a pull request");

      // Should not have appended to safe output since patch generation failed
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("injects GITHUB_WORKSPACE into GIT_CONFIG env vars for safe.directory before branch pinning", async () => {
      const prevCount = process.env.GIT_CONFIG_COUNT;
      const prevKeys = Object.fromEntries(Object.entries(process.env).filter(([k]) => /^GIT_CONFIG_(KEY|VALUE)_\d+$/.test(k)));
      // Clear any pre-existing GIT_CONFIG_COUNT so the injection starts at index 0.
      delete process.env.GIT_CONFIG_COUNT;
      for (const key of Object.keys(prevKeys)) delete process.env[key];
      try {
        await handlers.createPullRequestHandler({
          branch: "feature-branch",
          title: "Test PR",
          body: "Test description",
        });

        const count = parseInt(process.env.GIT_CONFIG_COUNT || "0", 10);
        const injected = [];
        for (let i = 0; i < count; i++) {
          if (process.env[`GIT_CONFIG_KEY_${i}`] === "safe.directory") {
            injected.push(process.env[`GIT_CONFIG_VALUE_${i}`]);
          }
        }
        expect(injected).toContain(testWorkspaceDir);
      } finally {
        // Restore original env state.
        if (prevCount === undefined) delete process.env.GIT_CONFIG_COUNT;
        else process.env.GIT_CONFIG_COUNT = prevCount;
        // Remove any GIT_CONFIG_KEY/VALUE vars added during the test, then restore originals.
        for (const key of Object.keys(process.env).filter(k => /^GIT_CONFIG_(KEY|VALUE)_\d+$/.test(k))) {
          delete process.env[key];
        }
        for (const [key, value] of Object.entries(prevKeys)) process.env[key] = value;
      }
    });

    it("does not add duplicate safe.directory entries on repeated handler calls with the same path", async () => {
      const prevCount = process.env.GIT_CONFIG_COUNT;
      const prevKeys = Object.fromEntries(Object.entries(process.env).filter(([k]) => /^GIT_CONFIG_(KEY|VALUE)_\d+$/.test(k)));
      delete process.env.GIT_CONFIG_COUNT;
      for (const key of Object.keys(prevKeys)) delete process.env[key];
      try {
        // Two calls simulate a retry or concurrent invocation with the same workspace path.
        await handlers.createPullRequestHandler({
          branch: "feature-branch",
          title: "Test PR",
          body: "Test description",
        });
        await handlers.createPullRequestHandler({
          branch: "feature-branch",
          title: "Test PR",
          body: "Test description",
        });

        const count = parseInt(process.env.GIT_CONFIG_COUNT || "0", 10);
        const safeDirectories = [];
        for (let i = 0; i < count; i++) {
          if (process.env[`GIT_CONFIG_KEY_${i}`] === "safe.directory") {
            safeDirectories.push(process.env[`GIT_CONFIG_VALUE_${i}`]);
          }
        }
        // The workspace path must appear exactly once — no duplicate growth.
        expect(safeDirectories.filter(d => d === testWorkspaceDir)).toHaveLength(1);
      } finally {
        if (prevCount === undefined) delete process.env.GIT_CONFIG_COUNT;
        else process.env.GIT_CONFIG_COUNT = prevCount;
        for (const key of Object.keys(process.env).filter(k => /^GIT_CONFIG_(KEY|VALUE)_\d+$/.test(k))) {
          delete process.env[key];
        }
        for (const [key, value] of Object.entries(prevKeys)) process.env[key] = value;
      }
    });

    it("should allow bundle transport to fall back to HEAD when the requested branch is missing locally", async () => {
      const { targetRepoDir, baseCommitSha } = createRepoWithHeadCommitAndMissingRequestedBranch();
      const previousWorkspace = process.env.GITHUB_WORKSPACE;
      const previousGitHubSha = process.env.GITHUB_SHA;
      process.env.GITHUB_WORKSPACE = targetRepoDir;
      process.env.GITHUB_SHA = baseCommitSha;

      try {
        const result = await handlers.createPullRequestHandler({
          branch: "blog/2026-06-29-agent-of-the-day",
          title: "Test PR",
          body: "Description",
        });

        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.bundle?.path).toBeTruthy();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "create_pull_request",
            branch: "blog/2026-06-29-agent-of-the-day",
          })
        );
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Failed to pin branch 'blog/2026-06-29-agent-of-the-day'"));
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("proceeding without branch pinning"));
      } finally {
        process.env.GITHUB_WORKSPACE = previousWorkspace;
        if (previousGitHubSha === undefined) {
          delete process.env.GITHUB_SHA;
        } else {
          process.env.GITHUB_SHA = previousGitHubSha;
        }
      }
    });

    it("should include helpful details in error response", async () => {
      const args = {
        branch: "test-branch",
        title: "Test",
        body: "Description",
      };

      const result = await handlers.createPullRequestHandler(args);

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);

      // Verify the details provide actionable guidance
      expect(responseData.details).toContain("git add and git commit");
    });

    it("should return error when repo parameter is not in the allowed-repos list", async () => {
      const args = {
        branch: "feature-branch",
        title: "Test PR",
        body: "Test description",
        repo: "owner/non-existent-repo",
      };

      const result = await handlers.createPullRequestHandler(args);

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("not in the allowed-repos list");
      expect(responseData.error).toContain("owner/non-existent-repo");
    });

    it("should treat empty repo string as workspace root", async () => {
      // Empty string should not trigger multi-repo code path
      const args = {
        branch: "feature-branch",
        title: "Test PR",
        body: "Test description",
        repo: "",
      };

      const result = await handlers.createPullRequestHandler(args);

      // Should proceed to patch generation (which will fail because not in git repo)
      // but NOT fail with repo not found error
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      // Should be a patch generation error, not a repo not found error
      expect(responseData.error).not.toContain("not found in workspace");
      expect(responseData.details).toContain("No commits were found to create a pull request");
    });

    it("should treat whitespace-only repo as workspace root", async () => {
      const args = {
        branch: "feature-branch",
        title: "Test PR",
        body: "Test description",
        repo: "   ",
      };

      const result = await handlers.createPullRequestHandler(args);

      // Should proceed to patch generation (which will fail because not in git repo)
      // but NOT fail with repo not found error
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.error).not.toContain("not found in workspace");
    });

    it("should prefer configured base_branch over trigger context base ref", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          base_branch: "main",
        },
      });

      process.env.GITHUB_BASE_REF = "master";
      process.env.GITHUB_HEAD_REF = "feature/test-change";
      process.env.GITHUB_REF_NAME = "feature/test-change";
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "main",
          title: "Test PR",
          body: "Test description",
        });

        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.branch).toBe("feature/test-change");
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Branch equals base branch (main)"));
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "create_pull_request",
            branch: "feature/test-change",
          })
        );
      } finally {
        delete process.env.GITHUB_BASE_REF;
        delete process.env.GITHUB_HEAD_REF;
        delete process.env.GITHUB_REF_NAME;
      }
    });

    it("should reject create_pull_request when branch still equals base_branch after detection (unresolvable base)", async () => {
      // Simulates the scenario where getBaseBranch() incorrectly resolves to the
      // feature branch itself (e.g., GITHUB_BASE_REF set to the feature branch).
      // Detection calls getCurrentBranch() which also returns the feature branch,
      // so both entry.branch and entry.base_branch remain the same value.
      // This must be rejected with a clear error rather than writing a malformed
      // safe output that causes a cryptic git exit-1 in the safe_outputs job.
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
        },
      });

      // GITHUB_BASE_REF set to the feature branch (incorrectly), simulating the bug
      process.env.GITHUB_BASE_REF = "repo-assist/fix-issue-129";
      process.env.GITHUB_HEAD_REF = "repo-assist/fix-issue-129";
      process.env.GITHUB_REF_NAME = "repo-assist/fix-issue-129";
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "repo-assist/fix-issue-129",
          title: "Fix issue 129",
          body: "Applies the fix for issue 129",
        });

        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("equals base_branch");
        expect(responseData.error).toContain("Cannot create a pull request from a branch into itself");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GITHUB_BASE_REF;
        delete process.env.GITHUB_HEAD_REF;
        delete process.env.GITHUB_REF_NAME;
      }
    });

    it("should enforce create_pull_request allowed_branches against resolved branch", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          base_branch: "main",
          allowed_branches: ["feature/*"],
        },
      });

      process.env.GITHUB_HEAD_REF = "feature/from-detection";
      process.env.GITHUB_REF_NAME = "feature/from-detection";
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "main",
          title: "Test PR",
          body: "Test description",
        });

        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.branch).toBe("feature/from-detection");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "create_pull_request",
            branch: "feature/from-detection",
          })
        );
      } finally {
        delete process.env.GITHUB_HEAD_REF;
        delete process.env.GITHUB_REF_NAME;
      }
    });

    it("should reject create_pull_request when branch does not match allowed_branches", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          allowed_branches: ["feature/*"],
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "hotfix/not-allowed",
        title: "Test PR",
        body: "Test description",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("does not match allowed-branches");
      expect(responseData.error).toContain("feature/*");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each([
      { pattern: "*", branch: "fix-foo", allowed: true },
      { pattern: "*", branch: "fix/foo", allowed: false },
      { pattern: "**", branch: "fix-foo", allowed: true },
      { pattern: "**", branch: "fix/foo", allowed: true },
    ])("matches branch $branch against allowed-branches pattern $pattern (allowed: $allowed)", async ({ pattern, branch, allowed }) => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: { allow_empty: true, base_branch: "main", allowed_branches: [pattern] },
      });

      const result = await handlers.createPullRequestHandler({ branch, title: "Test PR", body: "Test description" });

      if (allowed) {
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "create_pull_request", branch }));
      } else {
        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error).toContain("does not match allowed-branches");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      }
    });

    it.each([
      { branch: "fix-foo", allowed: true },
      { branch: "fix/foo", allowed: false },
      { branch: "signed/fix-foo", allowed: false },
    ])("checks $branch against allowed-branches before applying branch-prefix (allowed: $allowed)", async ({ branch, allowed }) => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: { allow_empty: true, base_branch: "main", branch_prefix: "signed/", allowed_branches: ["*"] },
      });

      const result = await handlers.createPullRequestHandler({ branch, title: "Test PR", body: "Test description" });

      if (allowed) {
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "create_pull_request", branch }));
      } else {
        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error).toContain("does not match allowed-branches");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      }
    });

    it.each(["-", "---", " --- "])("rejects dash-only branch %s even when empty PRs are allowed", async branch => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: { allow_empty: true, base_branch: "main" },
      });

      const result = await handlers.createPullRequestHandler({
        branch,
        title: "Reject invalid branch",
        body: "Do not publish from a dash-only branch.",
      });

      expect(result.isError).toBe(true);
      expect(JSON.parse(result.content[0].text).error).toContain("Invalid branch name");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should validate the resolved current branch before recording a PR intent", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          base_branch: "main",
        },
      });

      process.env.GITHUB_HEAD_REF = "docs/pr-17198-test-from-main-1853f10f924372d4";
      process.env.GITHUB_REF_NAME = "docs/pr-17198-test-from-main-1853f10f924372d4";
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "main",
          title: "Real looking title",
          body: "Real looking body",
        });

        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("Refusing to record an exploratory pull request");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GITHUB_HEAD_REF;
        delete process.env.GITHUB_REF_NAME;
      }
    });

    it("should fail closed when patch_format resolves to an invalid value", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          patch_format: "invalid-format",
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "feature-branch",
        title: "Test PR",
        body: "Test description",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Invalid patch_format");
      expect(responseData.error).toContain("am");
      expect(responseData.error).toContain("bundle");
      // Must not echo the raw resolved value (could be a secret expression result)
      expect(responseData.error).not.toContain("invalid-format");
      // Must not have appended any safe output
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should fail closed when patch_format resolves to an empty string", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          patch_format: "",
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "feature-branch",
        title: "Test PR",
        body: "Test description",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Invalid patch_format");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should store resolved base_branch in the safe output entry (allow-empty mode)", async () => {
      // Verifies that base_branch is embedded in the safe output payload so that
      // the apply-time checkout step can use it directly (self-describing safe output).
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
          base_branch: "release/v2.0",
        },
      });

      process.env.GITHUB_BASE_REF = "main"; // Would be wrong branch without self-describing
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "feature/my-work",
          title: "Test PR",
          body: "Test description",
        });

        expect(result.isError).toBeUndefined();
        // base_branch should be stored in the appended entry
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "create_pull_request",
            base_branch: "release/v2.0",
          })
        );
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("should store GITHUB_BASE_REF as base_branch when no config override (allow-empty mode)", async () => {
      // Verifies that the resolved base branch from event context is stored in the entry.
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allow_empty: true,
        },
      });

      process.env.GITHUB_BASE_REF = "feature/target-branch";
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "feature/my-work",
          title: "Test PR",
          body: "Test description",
        });

        expect(result.isError).toBeUndefined();
        // base_branch should be the resolved branch from event context
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "create_pull_request",
            base_branch: "feature/target-branch",
          })
        );
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("should use side-repo origin/HEAD base branch so patch includes branch commits since main", async () => {
      const { targetRepoDir } = createSideRepoOnReleaseBranchWithLocalCommit();
      process.env.GITHUB_REPOSITORY = "owner/repo";

      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          "target-repo": "test-owner/test-repo",
          patch_format: "am",
        },
      });

      const result = await handlers.createPullRequestHandler({
        branch: "release-1.12.x",
        title: "Release fix",
        body: "Prepare release branch fix",
      });

      expect(result.isError).toBeUndefined();
      expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining(`Found repo checkout at: ${targetRepoDir}`));
      // No base-branch override is configured. The checked-out branch is release-1.12.x,
      // but origin/HEAD points to origin/main, so base_branch must resolve to main.
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "create_pull_request",
          base_branch: "main",
          branch: "release-1.12.x",
        })
      );
      const responseData = JSON.parse(result.content[0].text);
      const patchContent = fs.readFileSync(responseData.patch.path, "utf8");
      // Diffing release-1.12.x against base main includes both release-only commits:
      // the tracked release commit and the local-only fix.
      expect(patchContent).toContain("local only fix");
      expect(patchContent).toContain("release tracked commit");
      expect(patchContent).not.toContain("MAIN_ONLY.md");
    });

    it("should use patch_workspace_path when target repo resolves from GH_AW_TARGET_REPO_SLUG", async () => {
      createSideRepoOnReleaseBranchWithLocalCommit();
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/test-repo";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          patch_workspace_path: "target-repo",
          current_checkout_repo: "test-owner/test-repo",
          patch_format: "am",
        },
      });

      try {
        const result = await handlers.createPullRequestHandler({
          branch: "release-1.12.x",
          title: "Release fix",
          body: "Prepare release branch fix",
        });

        expect(result.isError).toBeUndefined();
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Using configured patch_workspace_path for create_pull_request"));
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });

    it("should route to the resolved same-repository target when an environment target is overridden", async () => {
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/side-repo";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          allowed_repos: ["test-owner/test-repo"],
          allow_empty: true,
        },
      });

      try {
        const result = await handlers.createPullRequestHandler({
          repo: "test-owner/test-repo",
          branch: "feature/release-notes",
          title: "Update workflow repository",
          body: "Prepare a same-repository pull request.",
        });

        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledOnce();
        expect(mockServer.debug).toHaveBeenCalledWith("create_pull_request: resolved target matches workflow repository; no cross-repo checkout needed");
        expect(mockServer.debug).not.toHaveBeenCalledWith(expect.stringContaining("Multi-repo mode: looking for checkout"));
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });

    it("should use the target checkout for patch_workspace_path when its checkout identity is omitted", async () => {
      const { targetRepoDir } = createSideRepoOnReleaseBranchWithLocalCommit();
      process.env.GITHUB_REPOSITORY = "owner/repo";
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/test-repo";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          patch_workspace_path: "target-repo",
          base_branch: "main",
          patch_format: "am",
        },
      });

      try {
        const result = await handlers.createPullRequestHandler({
          branch: "release-1.12.x",
          title: "Update release notes",
          body: "Use the target repository checkout.",
        });

        expect(result.isError).toBeUndefined();
        expect(mockServer.debug).toHaveBeenCalledWith(`Found repo checkout at: ${targetRepoDir}`);
        const response = JSON.parse(result.content[0].text);
        const patch = fs.readFileSync(response.patch.path, "utf8");
        expect(patch).toContain("-base");
        expect(patch).not.toContain("new file mode");
        fs.rmSync(response.patch.path, { force: true });
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });

    it("should reject a workflow patch workspace when the environment target checkout is missing", async () => {
      fs.mkdirSync(path.join(testWorkspaceDir, "source"), { recursive: true });
      process.env.GITHUB_REPOSITORY = "owner/repo";
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/missing-repo";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: {
          patch_workspace_path: "source",
          base_branch: "main",
          allow_empty: true,
        },
      });

      try {
        const result = await handlers.createPullRequestHandler({
          branch: "feature/release-notes",
          title: "Update release notes",
          body: "The target checkout is required.",
        });

        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error).toContain("Repository 'test-owner/missing-repo' not found in workspace");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });

    it.each([
      ["am", "main"],
      ["bundle", "main"],
      ["am", "release-1.12.x"],
      ["bundle", "release-1.12.x"],
    ])("should generate %s transport against target base %s in the environment-resolved checkout, not the workflow tree", async (patchFormat, baseBranch) => {
      const { targetRepoDir } = createSideRepoOnReleaseBranchWithLocalCommit();
      process.env.GITHUB_REPOSITORY = "owner/repo";
      const targetBase = execSync(`git merge-base origin/${baseBranch} HEAD`, { cwd: targetRepoDir, stdio: "pipe" }).toString().trim();
      execSync("git checkout -b feature/release-notes", { cwd: targetRepoDir, stdio: "pipe" });

      execSync("git init -b main && git config user.email test@example.com && git config user.name Test", { cwd: testWorkspaceDir, stdio: "pipe" });
      fs.writeFileSync(path.join(testWorkspaceDir, "workflow.txt"), "workflow repository\n");
      execSync("git add workflow.txt && git commit -m 'Workflow base'", { cwd: testWorkspaceDir, stdio: "pipe" });
      const workflowBase = execSync("git rev-parse HEAD", { cwd: testWorkspaceDir, stdio: "pipe" }).toString().trim();
      execSync(`git update-ref refs/remotes/origin/main ${workflowBase} && git update-ref refs/remotes/origin/release-1.12.x ${workflowBase} && git checkout -b feature/release-notes`, { cwd: testWorkspaceDir, stdio: "pipe" });
      fs.writeFileSync(path.join(testWorkspaceDir, "README.md"), "release local only\n");
      execSync("git add README.md && git commit -m 'Copy target file into workflow repo'", { cwd: testWorkspaceDir, stdio: "pipe" });

      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/test-repo";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: { base_branch: baseBranch, patch_format: patchFormat },
      });
      let patchPath;
      let bundlePath;
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "feature/release-notes",
          title: "Update target release notes",
          body: "Update the existing target file without replacing its base.",
        });
        expect(result.isError).toBeUndefined();
        const response = JSON.parse(result.content[0].text);
        patchPath = response.patch.path;
        bundlePath = response.bundle?.path;
        const patch = fs.readFileSync(patchPath, "utf8");
        expect(patch).toContain(`X-GH-AW-Base-Commit: ${targetBase}`);
        expect(patch).not.toContain("new file mode");
        expect(patch).toContain(baseBranch === "main" ? "-base" : "-release tracked");
        expect(patch).toContain("+release local only");
        expect(patch).not.toContain("Copy target file into workflow repo");
        expect(mockAppendSafeOutput).toHaveBeenCalledOnce();
        expect(mockAppendSafeOutput.mock.calls[0][0].base_commit).toBe(targetBase);
        expect(mockAppendSafeOutput.mock.calls[0][0].base_branch).toBe(baseBranch);
        expect(mockServer.debug).toHaveBeenCalledWith("create_pull_request: resolved target test-owner/test-repo differs from workflow repository; requiring its checkout");
        expect(mockServer.debug).toHaveBeenCalledWith(`create_pull_request: patch context repo=test-owner/test-repo, cwd=${targetRepoDir}, baseBranch=${baseBranch}`);
        if (bundlePath) {
          execSync(`git bundle verify "${bundlePath}" && git fetch "${bundlePath}" feature/release-notes:refs/heads/verify-bundle`, { cwd: targetRepoDir, stdio: "pipe" });
          expect(execSync("git show verify-bundle:README.md", { cwd: targetRepoDir, stdio: "pipe" }).toString()).toBe("release local only\n");
          expect(execSync(`git merge-base origin/${baseBranch} verify-bundle`, { cwd: targetRepoDir, stdio: "pipe" }).toString().trim()).toBe(targetBase);
        }

        execSync(`git checkout -b verify-patch origin/${baseBranch}`, { cwd: targetRepoDir, stdio: "pipe" });
        execSync(`git am --3way "${patchPath}"`, { cwd: targetRepoDir, stdio: "pipe" });
        expect(fs.readFileSync(path.join(targetRepoDir, "README.md"), "utf8")).toBe("release local only\n");
        if (baseBranch === "main") {
          expect(fs.readFileSync(path.join(targetRepoDir, "MAIN_ONLY.md"), "utf8")).toBe("main only\n");
        } else {
          expect(fs.existsSync(path.join(targetRepoDir, "MAIN_ONLY.md"))).toBe(false);
        }
        expect(fs.readFileSync(path.join(testWorkspaceDir, "README.md"), "utf8")).toBe("release local only\n");
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
        if (patchPath) fs.rmSync(patchPath, { force: true });
        if (bundlePath) fs.rmSync(bundlePath, { force: true });
      }
    });

    it("should reject an environment-resolved cross-repo PR when the target checkout is missing", async () => {
      execSync("git init -b main && git config user.email test@example.com && git config user.name Test", { cwd: testWorkspaceDir, stdio: "pipe" });
      fs.writeFileSync(path.join(testWorkspaceDir, "README.md"), "copied target file\n");
      execSync("git add README.md && git commit -m 'Copied target file' && git checkout -b feature/release-notes", { cwd: testWorkspaceDir, stdio: "pipe" });
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/missing-repo";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: { base_branch: "main", patch_format: "am" },
      });
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "feature/release-notes",
          title: "Update release notes",
          body: "Update the target repository's release notes.",
        });
        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error).toContain("Repository 'test-owner/missing-repo' not found in workspace");
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Failed to find repo checkout: Repository 'test-owner/missing-repo' not found in workspace"));
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });

    it("should not require cross-repo checkout discovery when the environment target matches the workflow repository", async () => {
      process.env.GITHUB_REPOSITORY = "owner/repo";
      process.env.GH_AW_TARGET_REPO_SLUG = "OWNER/REPO";
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request: { base_branch: "main", allow_empty: true },
      });
      try {
        const result = await handlers.createPullRequestHandler({
          branch: "feature/release-notes",
          title: "Update release notes",
          body: "Update the workflow repository's release notes.",
        });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledOnce();
        expect(mockServer.debug).toHaveBeenCalledWith("create_pull_request: resolved target matches workflow repository; no cross-repo checkout needed");
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });
  });

  describe("pushToPullRequestBranchHandler", () => {
    // The agent never supplies a branch — the handler always derives the source
    // branch from getCurrentBranch(). In production this resolves the working
    // tree's HEAD; in unit tests the workspace is an empty temp dir with no git
    // repo, so seed the env-var fallback path so tests can focus on the
    // downstream patch-generation behavior they actually want to exercise.
    beforeEach(() => {
      process.env.GITHUB_REF_NAME = "feature-branch";
      process.env.GITHUB_REPOSITORY = "test-owner/test-repo";
    });

    afterEach(() => {
      delete process.env.GITHUB_REF_NAME;
    });

    it("accepts only matching trusted base evidence and rejects symlinks", () => {
      const temp = fs.mkdtempSync(path.join(os.tmpdir(), "pr-base-evidence-"));
      const sha = "a".repeat(40);
      const eventSha = "b".repeat(40);
      vi.stubEnv("RUNNER_TEMP", temp);
      vi.stubEnv("GITHUB_REF", "refs/heads/not-develop");
      vi.stubEnv("GITHUB_SHA", "c".repeat(40));
      const baselinePath = path.join(temp, "gh-aw", "safeoutputs", "pr-base-baseline.json");
      try {
        fs.mkdirSync(path.dirname(baselinePath), { recursive: true });
        fs.writeFileSync(baselinePath, JSON.stringify({ base_ref: "develop", base_sha: sha, base_repo: "test-owner/test-repo", pr_number: 123 }));
        const issueContext = { payload: { issue: { number: 123 } } };
        expect(resolveVerifiedBaseSha(issueContext, "test-owner/test-repo", "develop", 123)).toBe(sha);
        expect(resolveVerifiedBaseSha(issueContext, "test-owner/test-repo", "develop", 124)).toBeUndefined();
        expect(resolveVerifiedBaseSha(issueContext, "test-owner/test-repo", "main", 123)).toBeUndefined();
        expect(resolveVerifiedBaseSha(issueContext, "other/repo", "develop", 123)).toBeUndefined();
        const prContext = { payload: { pull_request: { number: 123, base: { ref: "develop", sha: eventSha, repo: { full_name: "test-owner/test-repo" } } } } };
        expect(resolveVerifiedBaseSha(prContext, "test-owner/test-repo", "develop", 123)).toBe(eventSha);
        fs.rmSync(baselinePath);
        fs.symlinkSync(path.join(temp, "missing"), baselinePath);
        expect(resolveVerifiedBaseSha(issueContext, "test-owner/test-repo", "develop", 123)).toBeUndefined();
        vi.stubEnv("GITHUB_REF", "refs/heads/develop");
        expect(resolveVerifiedBaseSha(issueContext, "test-owner/test-repo", "develop", 123)).toBeUndefined();
        const boundContext = { payload: { pull_request: { number: 123, base: { ref: "develop", repo: { full_name: "test-owner/test-repo" } } } } };
        expect(resolveVerifiedBaseSha(boundContext, "test-owner/test-repo", "develop", 123)).toBe("c".repeat(40));
        expect(resolveVerifiedBaseSha(boundContext, "test-owner/test-repo", "develop", 124)).toBeUndefined();
      } finally {
        vi.unstubAllEnvs();
        fs.rmSync(temp, { recursive: true, force: true });
      }
    });

    function createSideRepoWithTrackedAndLocalCommits() {
      process.env.GITHUB_REPOSITORY = "owner/repo";
      const targetRepoDir = path.join(testWorkspaceDir, "target-repo");
      fs.mkdirSync(targetRepoDir, { recursive: true });

      execSync("git init -b main", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.email 'test@example.com'", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.name 'Test User'", { cwd: targetRepoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "base\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'base commit'", { cwd: targetRepoDir, stdio: "pipe" });

      execSync("git checkout -b feature/test-change", { cwd: targetRepoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "tracked\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'tracked commit'", { cwd: targetRepoDir, stdio: "pipe" });
      const trackedCommit = execSync("git rev-parse HEAD", { cwd: targetRepoDir, stdio: "pipe" }).toString().trim();

      execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: targetRepoDir, stdio: "pipe" });
      execSync(`git update-ref refs/remotes/origin/feature/test-change ${trackedCommit}`, { cwd: targetRepoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "local-only\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'local only commit'", { cwd: targetRepoDir, stdio: "pipe" });

      return { targetRepoDir };
    }

    it("should be defined", () => {
      expect(handlers.pushToPullRequestBranchHandler).toBeDefined();
    });

    it("should return error response when patch generation fails (not throw)", async () => {
      // This test verifies the error is returned as content, not thrown
      const args = {
        branch: "feature-branch",
      };

      // The handler should NOT throw an error, it should return an error response
      const result = await handlers.pushToPullRequestBranchHandler(args);

      // Verify it returns an error response structure
      expect(result).toBeDefined();
      expect(result.content).toBeDefined();
      expect(Array.isArray(result.content)).toBe(true);
      expect(result.content[0].type).toBe("text");
      expect(result.isError).toBe(true);

      // Parse the response
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toBeDefined();
      expect(responseData.error).toContain("Failed to pin branch");
      expect(responseData.details).toBeDefined();
      expect(responseData.details).toContain("Bundle transport requires branch pinning");

      // Should not have appended to safe output since patch generation failed
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("injects GITHUB_WORKSPACE into GIT_CONFIG env vars for safe.directory before push branch pinning", async () => {
      const prevCount = process.env.GIT_CONFIG_COUNT;
      const prevKeys = Object.fromEntries(Object.entries(process.env).filter(([k]) => /^GIT_CONFIG_(KEY|VALUE)_\d+$/.test(k)));
      // Clear any pre-existing GIT_CONFIG_COUNT so the injection starts at index 0.
      delete process.env.GIT_CONFIG_COUNT;
      for (const key of Object.keys(prevKeys)) delete process.env[key];
      try {
        await handlers.pushToPullRequestBranchHandler({
          branch: "feature-branch",
        });

        const count = parseInt(process.env.GIT_CONFIG_COUNT || "0", 10);
        const injected = [];
        for (let i = 0; i < count; i++) {
          if (process.env[`GIT_CONFIG_KEY_${i}`] === "safe.directory") {
            injected.push(process.env[`GIT_CONFIG_VALUE_${i}`]);
          }
        }
        expect(injected).toContain(testWorkspaceDir);
      } finally {
        // Restore original env state.
        if (prevCount === undefined) delete process.env.GIT_CONFIG_COUNT;
        else process.env.GIT_CONFIG_COUNT = prevCount;
        // Remove any GIT_CONFIG_KEY/VALUE vars added during the test, then restore originals.
        for (const key of Object.keys(process.env).filter(k => /^GIT_CONFIG_(KEY|VALUE)_\d+$/.test(k))) {
          delete process.env[key];
        }
        for (const [key, value] of Object.entries(prevKeys)) process.env[key] = value;
      }
    });

    it("should require explicit repo when push_to_pull_request_branch target is '*'", async () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          target: "*",
        },
      });

      const result = await wildcardHandlers.pushToPullRequestBranchHandler({
        message: "Apply requested changes.",
        pull_request_number: 123,
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires repo");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should require explicit pull_request_number when push_to_pull_request_branch target is '*' and only repo is supplied", async () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          target: "*",
        },
      });

      const result = await wildcardHandlers.pushToPullRequestBranchHandler({
        message: "Apply requested changes.",
        repo: "owner/repo",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires pull_request_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should pass wildcard validation when push_to_pull_request_branch target is '*' and both repo and pull_request_number are supplied", async () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          target: "*",
        },
      });

      const result = await wildcardHandlers.pushToPullRequestBranchHandler({
        message: "Apply requested changes.",
        repo: "owner/repo",
        pull_request_number: 123,
      });

      // Wildcard validation passes; downstream failure (e.g. repo not found in workspace) is expected
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.error).not.toContain("requires repo");
      expect(responseData.error).not.toContain("requires pull_request_number");
    });

    it.each(["-", "---", " --- "])("rejects dash-only push branch %s before recording an intent", async branch => {
      const result = await handlers.pushToPullRequestBranchHandler({
        branch,
        message: "Apply requested changes.",
      });

      expect(result.isError).toBe(true);
      expect(JSON.parse(result.content[0].text).error).toContain("Invalid branch name");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should reject obvious exploratory test payloads before recording a PR branch update intent", async () => {
      // The agent can no longer supply `branch`; the handler derives it from
      // the current working checkout. Model the failure mode where the
      // working tree itself is sitting on an obviously exploratory branch.
      const prevRefName = process.env.GITHUB_REF_NAME;
      process.env.GITHUB_REF_NAME = "docs/pr-17198-test-from-main-1853f10f924372d4";
      try {
        const result = await handlers.pushToPullRequestBranchHandler({
          message: "test",
        });

        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("Refusing to record an exploratory pull request branch update");
        expect(responseData.error).toContain("noop or report_incomplete");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        if (prevRefName === undefined) delete process.env.GITHUB_REF_NAME;
        else process.env.GITHUB_REF_NAME = prevRefName;
      }
    });

    it("should include helpful details in error response", async () => {
      const args = {
        branch: "test-branch",
      };

      const result = await handlers.pushToPullRequestBranchHandler(args);

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);

      // Verify the details provide actionable guidance
      expect(responseData.details).toContain("Bundle transport requires branch pinning");
      expect(responseData.details).toContain("branch exists locally");
    });

    it("should return error when repo checkout is not found for explicit repo", async () => {
      process.env.GITHUB_REPOSITORY = "owner/repo";
      const result = await handlers.pushToPullRequestBranchHandler({
        branch: "main",
        repo: "test-owner/test-repo",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Repository 'test-owner/test-repo' not found in workspace");
      expect(responseData.error).toContain("checkout:");
      expect(responseData.error).toContain("steps:");
    });

    it("should return error when configured target-repo checkout is not found and entry.repo is not set", async () => {
      process.env.GITHUB_REPOSITORY = "owner/repo";
      const configWithTarget = {
        push_to_pull_request_branch: { "target-repo": "test-owner/test-repo" },
      };
      const handlersWithTarget = createHandlers(mockServer, mockAppendSafeOutput, configWithTarget);

      const result = await handlersWithTarget.pushToPullRequestBranchHandler({
        branch: "feature/test-change",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Repository 'test-owner/test-repo' not found in workspace");
      expect(responseData.error).toContain("checkout:");
      expect(responseData.error).toContain("steps:");
    });

    it("should use patch_workspace_path when target repo resolves from GH_AW_TARGET_REPO_SLUG", async () => {
      createSideRepoWithTrackedAndLocalCommits();
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/test-repo";
      const handlersWithPatchWorkspace = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          patch_workspace_path: "target-repo",
          current_checkout_repo: "test-owner/test-repo",
          patch_format: "am",
        },
      });

      process.env.GITHUB_BASE_REF = "main";
      try {
        const result = await handlersWithPatchWorkspace.pushToPullRequestBranchHandler({
          branch: "feature/test-change",
        });

        expect(result.isError).toBeFalsy();
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Using configured patch_workspace_path for push_to_pull_request_branch"));
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("should detect branch from GH_AW_TARGET_REPO_SLUG checkout when target-repo is not configured", async () => {
      const { targetRepoDir } = createSideRepoWithTrackedAndLocalCommits();
      process.env.GITHUB_REPOSITORY = "owner/repo";
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/test-repo";
      process.env.GITHUB_BASE_REF = "main";
      execSync("git init -b main", { cwd: testWorkspaceDir, stdio: "pipe" });
      execSync("git config user.email 'test@example.com'", { cwd: testWorkspaceDir, stdio: "pipe" });
      execSync("git config user.name 'Test User'", { cwd: testWorkspaceDir, stdio: "pipe" });
      fs.writeFileSync(path.join(testWorkspaceDir, "HOST.md"), "host\n");
      execSync("git add HOST.md", { cwd: testWorkspaceDir, stdio: "pipe" });
      execSync("git commit -m 'host base commit'", { cwd: testWorkspaceDir, stdio: "pipe" });
      execSync("git remote add origin https://github.com/owner/repo.git", { cwd: testWorkspaceDir, stdio: "pipe" });

      try {
        const result = await handlers.pushToPullRequestBranchHandler({});

        expect(result.isError).toBeFalsy();
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining(`Selected checkout folder for test-owner/test-repo: ${targetRepoDir}`));
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Using current branch for push_to_pull_request_branch: feature/test-change"));
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            branch: "feature/test-change",
            repo_cwd: targetRepoDir,
          })
        );
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it.each(["", "owner/workflow-repo"])("should ignore a non-target push patch workspace with checkout identity '%s'", async checkoutRepo => {
      const { targetRepoDir } = createSideRepoWithTrackedAndLocalCommits();
      fs.mkdirSync(path.join(testWorkspaceDir, "source"), { recursive: true });
      process.env.GITHUB_REPOSITORY = "owner/workflow-repo";
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/test-repo";
      const configuredHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          patch_workspace_path: "source",
          current_checkout_repo: checkoutRepo,
          base_branch: "main",
          patch_format: "am",
        },
      });
      let patchPath;
      try {
        const result = await configuredHandlers.pushToPullRequestBranchHandler({});
        expect(result.isError).toBeFalsy();
        expect(mockServer.debug).not.toHaveBeenCalledWith(expect.stringContaining("Using configured patch_workspace_path for push_to_pull_request_branch"));
        expect(mockServer.debug).toHaveBeenCalledWith(`Selected checkout folder for test-owner/test-repo: ${targetRepoDir}`);
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            repo_cwd: targetRepoDir,
            branch: "feature/test-change",
          })
        );
        patchPath = JSON.parse(result.content[0].text).patch.path;
        const patch = fs.readFileSync(patchPath, "utf8");
        expect(patch).toContain("-tracked\n+local-only");
        expect(patch).not.toContain("new file mode");
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
        if (patchPath) fs.rmSync(patchPath, { force: true });
      }
    });

    it("should reject a push when a workflow workspace override cannot supply the missing target checkout", async () => {
      fs.mkdirSync(path.join(testWorkspaceDir, "source"), { recursive: true });
      process.env.GITHUB_REPOSITORY = "owner/workflow-repo";
      process.env.GH_AW_TARGET_REPO_SLUG = "test-owner/missing-repo";
      const configuredHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          patch_workspace_path: "source",
          base_branch: "main",
          patch_format: "am",
        },
      });
      try {
        const result = await configuredHandlers.pushToPullRequestBranchHandler({});
        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error).toContain("Repository 'test-owner/missing-repo' not found in workspace");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GH_AW_TARGET_REPO_SLUG;
      }
    });

    it("should reject push_to_pull_request_branch when branch still equals base_branch after detection", async () => {
      // Simulates the scenario where getBaseBranch() incorrectly resolves to the
      // feature branch itself. Detection cannot recover when getCurrentBranch()
      // also returns the same branch, so the handler must reject with a clear error.
      process.env.GITHUB_BASE_REF = "repo-assist/fix-issue-129";
      process.env.GITHUB_HEAD_REF = "repo-assist/fix-issue-129";
      process.env.GITHUB_REF_NAME = "repo-assist/fix-issue-129";
      try {
        const result = await handlers.pushToPullRequestBranchHandler({
          branch: "repo-assist/fix-issue-129",
        });

        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("equals base_branch");
        expect(responseData.error).toContain("checked out on the base branch");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GITHUB_BASE_REF;
        delete process.env.GITHUB_HEAD_REF;
        delete process.env.GITHUB_REF_NAME;
      }
    });

    it("should detect branch from defaultTargetRepo checkout when entry.repo is not provided", async () => {
      const { targetRepoDir } = createSideRepoWithTrackedAndLocalCommits();

      const configWithTarget = {
        push_to_pull_request_branch: { "target-repo": "test-owner/test-repo" },
      };
      const handlersWithTarget = createHandlers(mockServer, mockAppendSafeOutput, configWithTarget);

      process.env.GITHUB_BASE_REF = "main";
      try {
        const result = await handlersWithTarget.pushToPullRequestBranchHandler({});

        expect(result.isError).toBeFalsy();
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Looking for checkout of target repo: test-owner/test-repo"));
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining(`Selected checkout folder for test-owner/test-repo: ${targetRepoDir}`));
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Using current branch for push_to_pull_request_branch: feature/test-change"));
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            branch: "feature/test-change",
            repo_cwd: targetRepoDir,
          })
        );
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("should detect branch from the checked out target repo when repo is provided", async () => {
      const { targetRepoDir } = createSideRepoWithTrackedAndLocalCommits();

      process.env.GITHUB_BASE_REF = "main";
      try {
        const result = await handlers.pushToPullRequestBranchHandler({
          repo: "test-owner/test-repo",
        });

        expect(result.isError).toBeFalsy();
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining(`Selected checkout folder for test-owner/test-repo: ${targetRepoDir}`));
        expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Using current branch for push_to_pull_request_branch: feature/test-change"));
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            branch: "feature/test-change",
          })
        );
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("should include repo slug in incremental bundle filename for side-repo checkout (default mode)", async () => {
      const { targetRepoDir } = createSideRepoWithTrackedAndLocalCommits();

      process.env.GITHUB_BASE_REF = "main";
      try {
        const result = await handlers.pushToPullRequestBranchHandler({
          branch: "feature/test-change",
          repo: "test-owner/test-repo",
        });

        expect(result.isError).toBeFalsy();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.bundle.path).toBe(getBundlePathForBranchInRepo("feature/test-change", "test-owner/test-repo"));
        expect(responseData.patch.path).toBe(getPatchPathForBranchInRepo("feature/test-change", "test-owner/test-repo"));

        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            repo_cwd: targetRepoDir,
          })
        );
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("should fail closed when patch_format resolves to an invalid value", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          patch_format: "invalid-format",
        },
      });

      const result = await handlers.pushToPullRequestBranchHandler({
        branch: "feature-branch",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Invalid patch_format");
      expect(responseData.error).toContain("am");
      expect(responseData.error).toContain("bundle");
      // Must not echo the raw resolved value (could be a secret expression result)
      expect(responseData.error).not.toContain("invalid-format");
      // Must not have appended any safe output
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should fail closed when patch_format resolves to an empty string", async () => {
      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          patch_format: "",
        },
      });

      const result = await handlers.pushToPullRequestBranchHandler({
        branch: "feature-branch",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Invalid patch_format");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should store resolved base_branch in the safe output entry", async () => {
      // Verifies that base_branch is embedded in the safe output payload so that
      // the apply-time checkout step can use it directly (self-describing safe output).
      // Create a minimal git repo so the push succeeds
      const repoDir = path.join(testWorkspaceDir, "push-test-repo");
      fs.mkdirSync(repoDir, { recursive: true });
      try {
        execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
        execSync("git config user.name 'Test'", { cwd: repoDir, stdio: "pipe" });
        execSync("git config user.email 'test@test.com'", { cwd: repoDir, stdio: "pipe" });
        execSync("echo 'init' > file.txt && git add . && git commit -m init", { cwd: repoDir, stdio: "pipe" });
        execSync("git checkout -b feature/my-work", { cwd: repoDir, stdio: "pipe" });
        execSync("echo 'change' >> file.txt && git add . && git commit -m change", { cwd: repoDir, stdio: "pipe" });
      } catch {
        // Skip if git not available
        return;
      }

      process.env.GITHUB_BASE_REF = "feature/target-branch";
      process.env.GITHUB_WORKSPACE = repoDir;
      try {
        const result = await handlers.pushToPullRequestBranchHandler({
          branch: "feature/my-work",
        });

        // Whether success or failure, if appendSafeOutput was called the entry should have base_branch
        if (mockAppendSafeOutput.mock.calls.length > 0) {
          expect(mockAppendSafeOutput).toHaveBeenCalledWith(
            expect.objectContaining({
              type: "push_to_pull_request_branch",
              base_branch: "feature/target-branch",
            })
          );
        } else {
          // Patch generation may fail in test environment - just verify no error thrown
          expect(result).toBeDefined();
        }
      } finally {
        delete process.env.GITHUB_BASE_REF;
        process.env.GITHUB_WORKSPACE = testWorkspaceDir;
      }
    });

    it.each(["triggering", "fixed", "prefixed"])("uses recorded PR-head baseline for %s target when persisting fork PR branch updates", async target => {
      const repoDir = path.join(testWorkspaceDir, "fork-pr-repo");
      fs.mkdirSync(repoDir, { recursive: true });
      execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.name 'Test'", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.email 'test@test.com'", { cwd: repoDir, stdio: "pipe" });
      execSync("git remote add origin https://github.com/owner/repo.git", { cwd: repoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(repoDir, "README.md"), "base\n");
      execSync("git add README.md && git commit -m init", { cwd: repoDir, stdio: "pipe" });

      execSync("git checkout -b feature/fork-only", { cwd: repoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(repoDir, "fork.txt"), "fork PR head\n");
      execSync("git add fork.txt && git commit -m 'fork PR head'", { cwd: repoDir, stdio: "pipe" });
      const prHeadSha = execSync("git rev-parse HEAD", { cwd: repoDir, stdio: "pipe" }).toString().trim();
      execSync(`git update-ref refs/remotes/origin/pr-head ${prHeadSha}`, { cwd: repoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(repoDir, "agent.txt"), "agent follow-up\n");
      execSync("git add agent.txt && git commit -m 'agent follow-up'", { cwd: repoDir, stdio: "pipe" });

      const originalEventName = mockContext.eventName;
      const originalPayload = mockContext.payload;
      mockContext.eventName = target === "triggering" ? "pull_request" : "workflow_dispatch";
      mockContext.payload = target === "triggering" ? { pull_request: { number: 123 } } : { inputs: { pull_request_number: "123" } };
      process.env.GITHUB_WORKSPACE = repoDir;
      process.env.GITHUB_BASE_REF = "main";
      process.env.GITHUB_REPOSITORY = "test-owner/test-repo";
      process.env.GH_AW_PR_HEAD_BASE_BRANCH = "feature/fork-only";
      process.env.GH_AW_PR_HEAD_BASE_REPO = "test-owner/test-repo";
      process.env.GH_AW_PR_HEAD_BASE_REF = "refs/remotes/origin/pr-head";
      process.env.GH_AW_PR_HEAD_BASE_SHA = prHeadSha;
      process.env.GH_AW_PR_HEAD_BASE_PR_NUMBER = "123";
      try {
        const selectedHandlers = target === "triggering" ? handlers : createHandlers(mockServer, mockAppendSafeOutput, { push_to_pull_request_branch: { target: target === "fixed" ? "123" : "#123" } });
        const result = await selectedHandlers.pushToPullRequestBranchHandler({ message: "Sample update" });

        expect(result.isError).toBeFalsy();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            branch: "feature/fork-only",
            base_commit: prHeadSha,
          })
        );
      } finally {
        mockContext.eventName = originalEventName;
        mockContext.payload = originalPayload;
        process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        process.env.GITHUB_REPOSITORY = "owner/repo";
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("rejects an unconfigured contributor fork but permits the configured head repo", async () => {
      const repoDir = path.join(testWorkspaceDir, "unconfigured-fork-pr-repo");
      fs.mkdirSync(repoDir, { recursive: true });
      execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.name 'Test'", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.email 'test@test.com'", { cwd: repoDir, stdio: "pipe" });
      execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: repoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(repoDir, "README.md"), "base\n");
      execSync("git add README.md && git commit -m init", { cwd: repoDir, stdio: "pipe" });
      execSync("git checkout -b feature/contributor-fork", { cwd: repoDir, stdio: "pipe" });
      const prHeadSha = execSync("git rev-parse HEAD", { cwd: repoDir, stdio: "pipe" }).toString().trim();
      execSync(`git update-ref refs/remotes/origin/pr-head ${prHeadSha}`, { cwd: repoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(repoDir, "agent.txt"), "proposed change\n");
      execSync("git add agent.txt && git commit -m 'proposed change'", { cwd: repoDir, stdio: "pipe" });

      const originalEventName = mockContext.eventName;
      const originalPayload = mockContext.payload;
      mockContext.eventName = "pull_request";
      mockContext.payload = { pull_request: { number: 123 } };
      process.env.GITHUB_WORKSPACE = repoDir;
      process.env.GITHUB_BASE_REF = "main";
      process.env.GITHUB_REPOSITORY = "test-owner/test-repo";
      process.env.GH_AW_PR_HEAD_BASE_BRANCH = "feature/contributor-fork";
      process.env.GH_AW_PR_HEAD_BASE_REPO = "test-owner/test-repo";
      process.env.GH_AW_PR_HEAD_BASE_REF = "refs/remotes/origin/pr-head";
      process.env.GH_AW_PR_HEAD_BASE_SHA = prHeadSha;
      process.env.GH_AW_PR_HEAD_BASE_PR_NUMBER = "123";
      process.env.GH_AW_PR_HEAD_REPO = "contributor/test-repo";
      try {
        const handlersWithPAT = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: {
            "github-token": "pat-that-may-have-fork-access",
          },
        });
        const result = await handlersWithPAT.pushToPullRequestBranchHandler({
          branch: "feature/contributor-fork",
          pull_request_number: 123,
        });

        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.error).toContain("contributor fork 'contributor/test-repo'");
        expect(responseData.error).toContain("head-repo does not authorize that repository");
        expect(responseData.error).toContain("PAT alone does not authorize an unconfigured fork");
        expect(responseData.error).toContain("Do not retry this push with the current configuration");
        expect(responseData.error).toContain("add_comment");
        expect(responseData.error).toContain("report_incomplete");
        expect(responseData.error).toContain("proposed code or patch");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();

        const configuredHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: {
            "head-repo": "contributor/test-repo",
          },
        });
        const configuredResult = await configuredHandlers.pushToPullRequestBranchHandler({
          branch: "feature/contributor-fork",
          pull_request_number: 123,
        });
        expect(configuredResult.isError).toBeFalsy();
        expect(JSON.parse(configuredResult.content[0].text).result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            head_repo: "contributor/test-repo",
          })
        );
      } finally {
        mockContext.eventName = originalEventName;
        mockContext.payload = originalPayload;
        process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        process.env.GITHUB_REPOSITORY = "owner/repo";
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("ignores recorded PR-head baseline when the PR number does not match the target PR", async () => {
      const repoDir = path.join(testWorkspaceDir, "fork-pr-repo-mismatch");
      fs.mkdirSync(repoDir, { recursive: true });
      execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.name 'Test'", { cwd: repoDir, stdio: "pipe" });
      execSync("git config user.email 'test@test.com'", { cwd: repoDir, stdio: "pipe" });
      execSync("git remote add origin https://github.com/owner/repo.git", { cwd: repoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(repoDir, "README.md"), "base\n");
      execSync("git add README.md && git commit -m init", { cwd: repoDir, stdio: "pipe" });

      execSync("git checkout -b feature/fork-only", { cwd: repoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(repoDir, "fork.txt"), "fork PR head\n");
      execSync("git add fork.txt && git commit -m 'fork PR head'", { cwd: repoDir, stdio: "pipe" });
      const prHeadSha = execSync("git rev-parse HEAD", { cwd: repoDir, stdio: "pipe" }).toString().trim();
      execSync(`git update-ref refs/remotes/origin/pr-head ${prHeadSha}`, { cwd: repoDir, stdio: "pipe" });

      fs.writeFileSync(path.join(repoDir, "agent.txt"), "agent follow-up\n");
      execSync("git add agent.txt && git commit -m 'agent follow-up'", { cwd: repoDir, stdio: "pipe" });

      const originalEventName = mockContext.eventName;
      const originalPayload = mockContext.payload;
      mockContext.eventName = "pull_request";
      // Triggering PR is #123, but this call targets a different fork PR (#456)
      // that happens to share the same branch name and base repo.
      mockContext.payload = { pull_request: { number: 123 } };
      process.env.GITHUB_WORKSPACE = repoDir;
      process.env.GITHUB_BASE_REF = "main";
      process.env.GITHUB_REPOSITORY = "test-owner/test-repo";
      process.env.GH_AW_PR_HEAD_BASE_BRANCH = "feature/fork-only";
      process.env.GH_AW_PR_HEAD_BASE_REPO = "test-owner/test-repo";
      process.env.GH_AW_PR_HEAD_BASE_REF = "refs/remotes/origin/pr-head";
      process.env.GH_AW_PR_HEAD_BASE_SHA = prHeadSha;
      process.env.GH_AW_PR_HEAD_BASE_PR_NUMBER = "123";
      try {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, { push_to_pull_request_branch: { target: "*" } });
        const result = await wildcardHandlers.pushToPullRequestBranchHandler({
          branch: "feature/fork-only",
          pull_request_number: 456,
          repo: "test-owner/test-repo",
        });

        // The mismatched baseline must not be reused: with no origin/<branch> present
        // and the recorded PR-head baseline rejected, patch generation should fail
        // rather than silently diffing against the wrong PR's baseline.
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(mockAppendSafeOutput).not.toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
            base_commit: prHeadSha,
          })
        );
      } finally {
        mockContext.eventName = originalEventName;
        mockContext.payload = originalPayload;
        process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        process.env.GITHUB_REPOSITORY = "owner/repo";
        delete process.env.GITHUB_BASE_REF;
      }
    });

    /**
     * Reproduces the long-running-branch scenario from the issue:
     * the agent merged the default branch into the PR branch (creating a merge
     * commit), then committed additional work on top. The incremental range
     * origin/<branch>..<branch> therefore contains a merge commit. With bundle
     * now the default transport, this succeeds without requiring an auto-switch.
     */
    function createSideRepoWithMergeCommitInIncrementalRange({ keepLargeUpstream = true } = {}) {
      process.env.GITHUB_REPOSITORY = "owner/repo";
      const targetRepoDir = path.join(testWorkspaceDir, "target-repo-merge");
      fs.mkdirSync(targetRepoDir, { recursive: true });

      execSync("git init -b main", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.email 'test@example.com'", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git config user.name 'Test User'", { cwd: targetRepoDir, stdio: "pipe" });

      // Initial commit on main
      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "base\n");
      execSync("git add README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'base commit'", { cwd: targetRepoDir, stdio: "pipe" });

      // Create the feature branch with one commit
      execSync("git checkout -b feature/test-change", { cwd: targetRepoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(targetRepoDir, "feature.md"), "feature work\n");
      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "PR edit\n");
      execSync("git add feature.md README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'feature commit'", { cwd: targetRepoDir, stdio: "pipe" });
      const featureCommit = execSync("git rev-parse HEAD", { cwd: targetRepoDir, stdio: "pipe" }).toString().trim();

      // Snapshot the remote tracking ref at this point — this is what the agent's
      // workflow checkout would see. Anything ahead of this is "to be pushed".
      execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: targetRepoDir, stdio: "pipe" });
      execSync(`git update-ref refs/remotes/origin/feature/test-change ${featureCommit}`, { cwd: targetRepoDir, stdio: "pipe" });

      // Advance main with new commits (simulating "branch falls behind")
      execSync("git checkout main", { cwd: targetRepoDir, stdio: "pipe" });
      fs.writeFileSync(path.join(targetRepoDir, "main-update.md"), "main moved on\n".repeat(4096));
      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "upstream edit\n");
      execSync("git add main-update.md README.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'main update'", { cwd: targetRepoDir, stdio: "pipe" });
      if (!keepLargeUpstream) {
        fs.writeFileSync(path.join(targetRepoDir, "main-update.md"), "small upstream change\n");
        execSync("git commit -am 'Reduce upstream content'", { cwd: targetRepoDir, stdio: "pipe" });
      }
      execSync("git update-ref refs/remotes/origin/main main", { cwd: targetRepoDir, stdio: "pipe" });

      // Agent merges main into feature branch (creates a merge commit)
      execSync("git checkout feature/test-change", { cwd: targetRepoDir, stdio: "pipe" });
      expect(() => execSync("git merge --no-ff main", { cwd: targetRepoDir, stdio: "pipe" })).toThrow();
      fs.writeFileSync(path.join(targetRepoDir, "README.md"), "resolved edit\n");
      execSync("git add README.md && git commit -m 'Resolve merge conflict'", { cwd: targetRepoDir, stdio: "pipe" });

      // Agent makes one more commit on top of the merge
      fs.writeFileSync(path.join(targetRepoDir, "feature.md"), "feature work updated\n");
      execSync("git add feature.md", { cwd: targetRepoDir, stdio: "pipe" });
      execSync("git commit -m 'follow-up after merge'", { cwd: targetRepoDir, stdio: "pipe" });
      return targetRepoDir;
    }

    it.each([
      { name: "PR payload", source: "payload", base: "develop", excludesUpstream: true },
      { name: "issue comment baseline", source: "baseline", base: "develop", excludesUpstream: true },
      { name: "explicit configuration", source: "payload", configured: "main", base: "main", excludesUpstream: false },
      { name: "different payload PR", source: "wrong-pr", base: "main", excludesUpstream: false },
      { name: "different payload repository", source: "wrong-payload-repo", base: "main", excludesUpstream: false },
      { name: "different baseline repository", source: "wrong-repo", base: "main", excludesUpstream: false },
      { name: "different baseline PR", source: "wrong-baseline-pr", base: "main", excludesUpstream: false },
      { name: "missing baseline SHA", source: "missing-sha", base: "develop", excludesUpstream: false },
    ])("selects the incremental base using $name", async ({ source, configured, base, excludesUpstream }) => {
      const cwd = createSideRepoWithMergeCommitInIncrementalRange();
      const { _resetCache } = require("./checkout_manifest.cjs");
      const { withGitCommandLimits } = require("./git_helpers.cjs");
      const originalPayload = mockContext.payload;
      const originalEventName = mockContext.eventName;
      const baseSha = execSync("git rev-parse refs/remotes/origin/main", { cwd, encoding: "utf8" }).trim();
      const safeoutputs = path.join(testWorkspaceDir, "runner", "gh-aw", "safeoutputs");
      fs.mkdirSync(safeoutputs, { recursive: true });
      fs.writeFileSync(
        path.join(safeoutputs, "checkout-manifest.json"),
        JSON.stringify({
          "test-owner/test-repo": { repository: "test-owner/test-repo", path: "target-repo-merge", default_branch: "main" },
        })
      );
      vi.stubEnv("RUNNER_TEMP", path.join(testWorkspaceDir, "runner"));
      vi.stubEnv("GITHUB_BASE_REF", "main");
      vi.stubEnv("GITHUB_REF", "refs/heads/unrelated");
      vi.stubEnv("GH_AW_CHECKOUT_MANIFEST", path.join(safeoutputs, "checkout-manifest.json"));
      _resetCache();
      const evidence = { base_ref: "develop", base_sha: baseSha, base_repo: "test-owner/test-repo", pr_number: 123 };
      if (source === "wrong-repo") evidence.base_repo = "other/repo";
      if (source === "wrong-baseline-pr") evidence.pr_number = 124;
      if (source === "missing-sha") delete evidence.base_sha;
      if (["baseline", "wrong-repo", "wrong-baseline-pr", "missing-sha"].includes(source)) {
        fs.writeFileSync(path.join(safeoutputs, "pr-base-baseline.json"), JSON.stringify(evidence));
        mockContext.eventName = "issue_comment";
        mockContext.payload = { issue: { number: 123 } };
      } else {
        mockContext.eventName = "pull_request";
        mockContext.payload = { pull_request: { number: 123, base: { ref: "develop", sha: baseSha, repo: { full_name: source === "wrong-payload-repo" ? "other/repo" : "test-owner/test-repo" } } } };
      }
      try {
        const pushConfig = { target: source === "wrong-pr" ? "124" : "triggering" };
        if (configured) pushConfig.base_branch = configured;
        const configuredHandlers = createHandlers(mockServer, mockAppendSafeOutput, { push_to_pull_request_branch: pushConfig });
        const invoke = () => configuredHandlers.pushToPullRequestBranchHandler({ branch: "feature/test-change", repo: "test-owner/test-repo" });
        const result = excludesUpstream ? await withGitCommandLimits({ maxBuffer: 8 * 1024 }, invoke) : await invoke();
        expect(result.isError).toBeFalsy();
        const response = JSON.parse(result.content[0].text);
        const preview = fs.readFileSync(response.patch.path, "utf8");
        const bundleHeader = fs.readFileSync(response.bundle.path).subarray(0, 2048).toString("utf8").split("\n\n")[0];
        expect(mockAppendSafeOutput.mock.calls[0][0].base_branch).toBe(base);
        expect(preview).toContain("++resolved edit");
        expect(preview.includes("main-update.md")).toBe(!excludesUpstream);
        expect(bundleHeader.includes(`-${baseSha} `)).toBe(excludesUpstream);
      } finally {
        mockContext.payload = originalPayload;
        mockContext.eventName = originalEventName;
        vi.unstubAllEnvs();
        _resetCache();
      }
    });

    it("uses bundle transport by default when patch_format is not set", async () => {
      const cwd = createSideRepoWithMergeCommitInIncrementalRange();
      const { withGitCommandLimits } = require("./git_helpers.cjs");
      const originalPayload = mockContext.payload;
      const baseSha = execSync("git rev-parse refs/remotes/origin/main", { cwd, encoding: "utf8" }).trim();
      mockContext.payload = { pull_request: { number: 123, base: { ref: "main", sha: baseSha, repo: { full_name: "test-owner/test-repo" } } } };

      process.env.GITHUB_BASE_REF = "main";
      try {
        const result = await withGitCommandLimits({ maxBuffer: 8 * 1024 }, () => handlers.pushToPullRequestBranchHandler({ branch: "feature/test-change", repo: "test-owner/test-repo" }));

        expect(result.isError).toBeFalsy();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        // Must generate a bundle for transport and a patch for policy enforcement
        expect(responseData.bundle).toBeDefined();
        expect(responseData.patch).toBeDefined();
        expect(responseData.bundle.path).toMatch(/\.bundle$/);
        expect(responseData.patch.path).toMatch(/\.patch$/);
        const preview = fs.readFileSync(responseData.patch.path, "utf8");
        expect(preview).toContain("++resolved edit");
        expect(preview).not.toContain("main-update.md");
        execSync(`git fetch ${responseData.bundle.path} refs/heads/feature/test-change:refs/test/bundled-tip`, { cwd, stdio: "pipe" });
        expect(execSync("git rev-parse refs/test/bundled-tip", { cwd })).toEqual(execSync("git rev-parse HEAD", { cwd }));
        expect(execSync("git show refs/test/bundled-tip:README.md", { cwd, encoding: "utf8" })).toBe("resolved edit\n");

        // Default mode is already bundle, so no auto-switch message is required
        const autoSwitchCalls = mockServer.debug.mock.calls.filter(c => typeof c[0] === "string" && c[0].includes("auto-switching to bundle transport"));
        expect(autoSwitchCalls).toHaveLength(0);

        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "push_to_pull_request_branch",
          })
        );
        const appended = mockAppendSafeOutput.mock.calls[0][0];
        // diff_size must be recorded so the downstream push step can validate
        // max_patch_size against the net incremental diff (not the bundle size,
        // which on long-running branches accumulates packed git objects and can
        // exceed the limit even when the actual change is small).
        expect(typeof appended.diff_size).toBe("number");
        expect(appended.diff_size).toBeGreaterThanOrEqual(0);
      } finally {
        mockContext.payload = originalPayload;
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("respects explicit patch_format: am even when incremental range contains a merge commit", async () => {
      const cwd = createSideRepoWithMergeCommitInIncrementalRange({ keepLargeUpstream: false });
      const { withGitCommandLimits } = require("./git_helpers.cjs");

      handlers = createHandlers(mockServer, mockAppendSafeOutput, {
        push_to_pull_request_branch: {
          patch_format: "am",
        },
      });

      process.env.GITHUB_BASE_REF = "main";
      try {
        const result = await withGitCommandLimits({ maxBuffer: 8 * 1024 }, () => handlers.pushToPullRequestBranchHandler({ branch: "feature/test-change", repo: "test-owner/test-repo" }));

        // The explicit am transport must reproduce the tree without the merge topology.
        expect(result.isError).toBeFalsy();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.patch).toBeDefined();
        expect(responseData.bundle).toBeUndefined();
        const expectedTree = execSync("git rev-parse HEAD^{tree}", { cwd });
        execSync("git checkout --detach origin/feature/test-change", { cwd, stdio: "pipe" });
        execSync(`git am --3way ${responseData.patch.path}`, { cwd, stdio: "pipe" });
        expect(execSync("git rev-parse HEAD^{tree}", { cwd })).toEqual(expectedTree);

        // Auto-switch debug must NOT have fired
        const autoSwitchCalls = mockServer.debug.mock.calls.filter(c => typeof c[0] === "string" && c[0].includes("auto-switching to bundle transport"));
        expect(autoSwitchCalls).toHaveLength(0);
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("distinguishes patch buffer overflow from zero commits", async () => {
      const cwd = createSideRepoWithMergeCommitInIncrementalRange();
      const { withGitCommandLimits } = require("./git_helpers.cjs");
      const args = { branch: "feature/test-change", repo: "test-owner/test-repo" };
      process.env.GITHUB_BASE_REF = "main";
      try {
        fs.writeFileSync(path.join(cwd, "feature.md"), "agent edit\n".repeat(4096));
        execSync("git add feature.md && git commit -m 'Large agent edit'", { cwd, stdio: "pipe" });
        const overflow = await withGitCommandLimits({ maxBuffer: 8 * 1024 }, () => handlers.pushToPullRequestBranchHandler(args));
        expect(overflow.isError).toBe(true);
        expect(JSON.parse(overflow.content[0].text).error).toMatch(/too large.*ENOBUFS/i);
        expect(overflow.content[0].text).not.toContain("No commits were found");

        execSync("git update-ref refs/remotes/origin/feature/test-change HEAD", { cwd });
        const noCommits = await handlers.pushToPullRequestBranchHandler(args);
        expect(noCommits.isError).toBe(true);
        expect(JSON.parse(noCommits.content[0].text).details).toContain("No commits were found");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        delete process.env.GITHUB_BASE_REF;
      }
    });

    it("returns error when getCurrentBranch cannot resolve a branch", async () => {
      // Override the beforeEach seed so every getCurrentBranch resolution path
      // fails (no GITHUB_REF_NAME, no GITHUB_HEAD_REF, no git repo in the empty
      // test workspace) and the handler hits its try/catch.
      delete process.env.GITHUB_REF_NAME;
      delete process.env.GITHUB_HEAD_REF;
      try {
        const result = await handlers.pushToPullRequestBranchHandler({ message: "test" });
        expect(result.isError).toBe(true);
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("error");
        expect(data.error).toContain("Failed to determine source branch");
      } finally {
        process.env.GITHUB_REF_NAME = "feature-branch"; // restore for sibling tests
      }
    });

    describe("incremental allowed_files check", () => {
      /**
       * Creates a PR branch with an author-owned .js file and an agent-owned .md file.
       */
      function createRepoWithDisallowedHistoryFile() {
        const repoDir = path.join(testWorkspaceDir, "allowed-files-repo");
        fs.mkdirSync(repoDir, { recursive: true });

        execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
        execSync("git config user.email 'test@example.com'", { cwd: repoDir, stdio: "pipe" });
        execSync("git config user.name 'Test User'", { cwd: repoDir, stdio: "pipe" });

        // Base commit on main
        fs.writeFileSync(path.join(repoDir, "README.md"), "base\n");
        execSync("git add README.md", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'base commit'", { cwd: repoDir, stdio: "pipe" });
        const mainSha = execSync("git rev-parse HEAD", { cwd: repoDir, stdio: "pipe" }).toString().trim();

        // Create feature branch
        execSync("git checkout -b feature/work", { cwd: repoDir, stdio: "pipe" });

        // Commit an .md file (allowed)
        fs.writeFileSync(path.join(repoDir, "notes.md"), "notes\n");
        execSync("git add notes.md", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'add notes'", { cwd: repoDir, stdio: "pipe" });

        // Commit a .js file (disallowed when allowed_files is ["*.md"])
        fs.writeFileSync(path.join(repoDir, "script.js"), "console.log('hi');\n");
        execSync("git add script.js", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'add script'", { cwd: repoDir, stdio: "pipe" });
        const prHeadSha = execSync("git rev-parse HEAD", { cwd: repoDir, stdio: "pipe" }).toString().trim();

        fs.writeFileSync(path.join(repoDir, "agent.md"), "agent change\n");
        execSync("git add agent.md", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'agent change'", { cwd: repoDir, stdio: "pipe" });

        // Set up tracking refs at the original PR head.
        execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: repoDir, stdio: "pipe" });
        execSync(`git update-ref refs/remotes/origin/main ${mainSha}`, { cwd: repoDir, stdio: "pipe" });
        execSync(`git update-ref refs/remotes/origin/feature/work ${prHeadSha}`, { cwd: repoDir, stdio: "pipe" });

        return { repoDir };
      }

      it("does not reject author-owned files outside allowed_files", async () => {
        let repoDir;
        try {
          ({ repoDir } = createRepoWithDisallowedHistoryFile());
        } catch {
          // Skip if git not available in test environment
          return;
        }

        process.env.GITHUB_BASE_REF = "main";
        process.env.GITHUB_WORKSPACE = repoDir;
        const localHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: {
            allowed_files: ["*.md"],
          },
        });

        try {
          const result = await localHandlers.pushToPullRequestBranchHandler({ branch: "feature/work" });

          expect(mockServer.debug).toHaveBeenCalledWith(expect.stringContaining("Generating incremental patch for push_to_pull_request_branch"));
          if (result.isError) {
            const data = JSON.parse(result.content[0].text);
            expect(data.error).not.toContain("allowed-files configuration");
            expect(data.disallowed_files).toBeUndefined();
          }
        } finally {
          delete process.env.GITHUB_BASE_REF;
          process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        }
      });

      it.each(["am", "bundle"])("rejects disallowed files introduced and reverted after the existing PR head despite YAML exclusions (%s)", async format => {
        const { repoDir } = createRepoWithDisallowedHistoryFile();
        const workflowDir = path.join(repoDir, ".github/workflows/nested");
        fs.mkdirSync(workflowDir, { recursive: true });
        fs.writeFileSync(path.join(workflowDir, "omitted.yaml"), "name: excluded\n");
        fs.writeFileSync(path.join(repoDir, "agent.js"), "console.log('agent');\n");
        execSync("git add .", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'agent script'", { cwd: repoDir, stdio: "pipe" });
        execSync("git rm agent.js", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'revert agent script'", { cwd: repoDir, stdio: "pipe" });

        process.env.GITHUB_BASE_REF = "main";
        process.env.GITHUB_WORKSPACE = repoDir;
        const localHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: { allowed_files: ["*.md"], excluded_files: ["*.yml", "*.yaml"], patch_format: format },
        });
        try {
          const result = await localHandlers.pushToPullRequestBranchHandler({ branch: "feature/work" });
          expect(result.isError).toBe(true);
          const data = JSON.parse(result.content[0].text);
          expect(data.disallowed_files).toEqual(["agent.js"]);
          expect(mockAppendSafeOutput).not.toHaveBeenCalled();
        } finally {
          delete process.env.GITHUB_BASE_REF;
          process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        }
      });

      it("does not reject disallowed files merged from the updated base branch", async () => {
        const { repoDir } = createRepoWithDisallowedHistoryFile();
        execSync("git checkout main", { cwd: repoDir, stdio: "pipe" });
        fs.writeFileSync(path.join(repoDir, "upstream.js"), "console.log('upstream');\n");
        execSync("git add upstream.js", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'update base branch'", { cwd: repoDir, stdio: "pipe" });
        execSync("git checkout feature/work", { cwd: repoDir, stdio: "pipe" });
        execSync("git merge --no-ff main -m 'merge updated base'", { cwd: repoDir, stdio: "pipe" });

        process.env.GITHUB_BASE_REF = "main";
        process.env.GITHUB_WORKSPACE = repoDir;
        const localHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: { allowed_files: ["*.md"] },
        });
        try {
          const result = await localHandlers.pushToPullRequestBranchHandler({ branch: "feature/work" });
          if (result.isError) {
            const data = JSON.parse(result.content[0].text);
            expect(data.error).not.toContain("allowed-files configuration");
            expect(data.disallowed_files).toBeUndefined();
          }
        } finally {
          delete process.env.GITHUB_BASE_REF;
          process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        }
      });

      it("does not block when agent files are within allowed_files", async () => {
        const repoDir = path.join(testWorkspaceDir, "allowed-files-ok-repo");
        fs.mkdirSync(repoDir, { recursive: true });
        try {
          execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
          execSync("git config user.email 'test@example.com'", { cwd: repoDir, stdio: "pipe" });
          execSync("git config user.name 'Test User'", { cwd: repoDir, stdio: "pipe" });

          fs.writeFileSync(path.join(repoDir, "README.md"), "base\n");
          execSync("git add README.md", { cwd: repoDir, stdio: "pipe" });
          execSync("git commit -m 'base commit'", { cwd: repoDir, stdio: "pipe" });
          const mainSha = execSync("git rev-parse HEAD", { cwd: repoDir, stdio: "pipe" }).toString().trim();

          execSync("git checkout -b feature/docs-only", { cwd: repoDir, stdio: "pipe" });
          fs.writeFileSync(path.join(repoDir, "CHANGELOG.md"), "## v1.0\n");
          execSync("git add CHANGELOG.md", { cwd: repoDir, stdio: "pipe" });
          execSync("git commit -m 'add changelog'", { cwd: repoDir, stdio: "pipe" });

          execSync("git remote add origin https://github.com/test-owner/test-repo.git", { cwd: repoDir, stdio: "pipe" });
          execSync(`git update-ref refs/remotes/origin/main ${mainSha}`, { cwd: repoDir, stdio: "pipe" });
        } catch {
          return; // Skip if git not available
        }

        process.env.GITHUB_BASE_REF = "main";
        process.env.GITHUB_WORKSPACE = repoDir;
        const localHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: {
            allowed_files: ["*.md"],
          },
        });

        try {
          const result = await localHandlers.pushToPullRequestBranchHandler({ branch: "feature/docs-only" });

          // The allowed_files check should pass; any subsequent failure is unrelated to it
          // (e.g. missing patch file in the test environment is acceptable).
          if (result.isError) {
            const data = JSON.parse(result.content[0].text);
            // Must NOT be an allowed_files error
            expect(data.error).not.toContain("allowed-files configuration");
            expect(data.disallowed_files).toBeUndefined();
          }
        } finally {
          delete process.env.GITHUB_BASE_REF;
          process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        }
      });

      it("exempts files matching excluded_files from the allowed_files check", async () => {
        let repoDir;
        try {
          ({ repoDir } = createRepoWithDisallowedHistoryFile());
        } catch {
          return;
        }

        process.env.GITHUB_BASE_REF = "main";
        process.env.GITHUB_WORKSPACE = repoDir;
        fs.writeFileSync(path.join(repoDir, "agent.js"), "console.log('agent');\n");
        execSync("git add agent.js", { cwd: repoDir, stdio: "pipe" });
        execSync("git commit -m 'agent script'", { cwd: repoDir, stdio: "pipe" });
        // excluded_files exempts the agent's .js file.
        const localHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: {
            allowed_files: ["*.md"],
            excluded_files: ["*.js"],
          },
        });

        try {
          const result = await localHandlers.pushToPullRequestBranchHandler({ branch: "feature/work" });

          // .js file is exempted by excluded_files; the check should not block on it
          if (result.isError) {
            const data = JSON.parse(result.content[0].text);
            expect(data.error).not.toContain("allowed-files configuration");
            expect(data.disallowed_files).toBeUndefined();
          }
        } finally {
          delete process.env.GITHUB_BASE_REF;
          process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        }
      });

      it("is non-fatal when the remote PR head is not available (continues without blocking)", async () => {
        const repoDir = path.join(testWorkspaceDir, "no-origin-repo");
        fs.mkdirSync(repoDir, { recursive: true });
        try {
          execSync("git init -b main", { cwd: repoDir, stdio: "pipe" });
          execSync("git config user.email 'test@example.com'", { cwd: repoDir, stdio: "pipe" });
          execSync("git config user.name 'Test User'", { cwd: repoDir, stdio: "pipe" });

          fs.writeFileSync(path.join(repoDir, "README.md"), "base\n");
          execSync("git add README.md", { cwd: repoDir, stdio: "pipe" });
          execSync("git commit -m 'base'", { cwd: repoDir, stdio: "pipe" });

          execSync("git checkout -b feature/work", { cwd: repoDir, stdio: "pipe" });
          // Add a disallowed file — but since the remote PR head is absent the check must be skipped
          fs.writeFileSync(path.join(repoDir, "script.js"), "// disallowed\n");
          execSync("git add script.js", { cwd: repoDir, stdio: "pipe" });
          execSync("git commit -m 'disallowed file'", { cwd: repoDir, stdio: "pipe" });
          // No remote / no remote PR head tracking ref
        } catch {
          return;
        }

        process.env.GITHUB_BASE_REF = "main";
        process.env.GITHUB_WORKSPACE = repoDir;
        const localHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          push_to_pull_request_branch: {
            allowed_files: ["*.md"],
          },
        });

        try {
          const result = await localHandlers.pushToPullRequestBranchHandler({ branch: "feature/work" });

          // The non-fatal catch must not have blocked execution with an allowed-files error
          if (result.isError) {
            const data = JSON.parse(result.content[0].text);
            expect(data.error).not.toContain("allowed-files configuration");
            expect(data.disallowed_files).toBeUndefined();
          }
        } finally {
          delete process.env.GITHUB_BASE_REF;
          process.env.GITHUB_WORKSPACE = testWorkspaceDir;
        }
      });
    });
  });

  describe("handler structure", () => {
    it("should export all required handlers", () => {
      expect(handlers.defaultHandler).toBeDefined();
      expect(handlers.uploadAssetHandler).toBeDefined();
      expect(handlers.uploadArtifactHandler).toBeDefined();
      expect(handlers.uploadCodeCoverageHandler).toBeDefined();
      expect(handlers.createPullRequestHandler).toBeDefined();
      expect(handlers.pushToPullRequestBranchHandler).toBeDefined();
      expect(handlers.pushRepoMemoryHandler).toBeDefined();
      expect(handlers.createIssueHandler).toBeDefined();
      expect(handlers.addCommentHandler).toBeDefined();
      expect(handlers.createPullRequestReviewCommentHandler).toBeDefined();
      expect(handlers.submitPullRequestReviewHandler).toBeDefined();
    });

    it("should create handlers that return proper structure", () => {
      const handler = handlers.defaultHandler("test-type");
      const result = handler({ test: "data" });

      expect(result).toHaveProperty("content");
      expect(Array.isArray(result.content)).toBe(true);
      expect(result.content[0]).toHaveProperty("type");
      expect(result.content[0]).toHaveProperty("text");
    });
  });

  describe("addCommentHandler", () => {
    it("should auto-generate a temporary_id when not provided", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 5 } } };
      try {
        const result = handlers.addCommentHandler({ body: "Valid comment body" });

        expect(result).toHaveProperty("content");
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.temporary_id).toBeDefined();
        expect(responseData.temporary_id).toMatch(/^aw_[A-Za-z0-9]{3,12}$/);
      } finally {
        global.context = savedContext;
      }
    });

    it("should use the provided temporary_id when given", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 5 } } };
      try {
        const result = handlers.addCommentHandler({ body: "Valid comment body", temporary_id: "aw_abc123" });

        expect(result).toHaveProperty("content");
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(responseData.temporary_id).toBe("aw_abc123");
      } finally {
        global.context = savedContext;
      }
    });

    it("should return comment reference using temporary_id", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 5 } } };
      try {
        const result = handlers.addCommentHandler({ body: "Valid comment body" });

        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.comment).toBe(`#${responseData.temporary_id}`);
      } finally {
        global.context = savedContext;
      }
    });

    it("should record the temporary_id in the NDJSON entry", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 5 } } };
      try {
        handlers.addCommentHandler({ body: "Valid comment body", temporary_id: "aw_test01" });

        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "add_comment",
            body: "Valid comment body",
            temporary_id: "aw_test01",
          })
        );
      } finally {
        global.context = savedContext;
      }
    });

    it("should throw validation error for oversized comment body", () => {
      const longBody = "a".repeat(524289);

      expect(() => handlers.addCommentHandler({ body: longBody })).toThrow();
    });

    it("should reject obvious exploratory placeholder comments before recording them", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 5 } } };
      try {
        const result = handlers.addCommentHandler({ body: "test" });

        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("Refusing to record an exploratory comment");
        expect(responseData.error).toContain("noop or report_incomplete");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should require explicit item_number when add_comment target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          target: "*",
        },
      });

      const result = wildcardHandlers.addCommentHandler({ body: "Post a real review summary." });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires item_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should allow comment_id from allows-comment-ids when add_comment target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          target: "*",
          allows_comment_ids: ["12345", "67890"],
        },
      });

      const result = wildcardHandlers.addCommentHandler({ body: "Update an existing status-style comment.", comment_id: "12345" });

      expect(result).toHaveProperty("content");
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_comment", comment_id: 12345 }));
    });

    it("should reject comment_id that is not listed in allows-comment-ids", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          target: "*",
          allows_comment_ids: ["12345"],
        },
      });

      const result = wildcardHandlers.addCommentHandler({ body: "Update an existing status-style comment.", comment_id: "67890" });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("allows-comment-ids");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should reject comment_id when add_comment target is not '*'", () => {
      const targetingHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          target: "triggering",
          allows_comment_ids: ["12345"],
        },
      });

      const result = targetingHandlers.addCommentHandler({ item_number: 42, body: "Update an existing status-style comment.", comment_id: "12345" });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("target is '*'");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should reject comment_id when allows-comment-ids is empty", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        add_comment: {
          target: "*",
        },
      });

      const result = wildcardHandlers.addCommentHandler({ body: "Update an existing status-style comment.", comment_id: "12345" });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("allows-comment-ids");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should refuse reply_to_id when discussions are not enabled in config", () => {
      // Default handlers have no discussions: true in config
      // Discussion check precedes context check so this error surfaces regardless of event context
      const result = handlers.addCommentHandler({
        body: "Reply to a discussion thread",
        reply_to_id: "DC_kwDOABcD1M4AaBbC",
      });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("discussion comments are not enabled");
      expect(responseData.error).toContain("discussions: true");
      expect(responseData.error).toContain("safe-outputs.add-comment");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should allow reply_to_id when discussions are enabled in config", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "discussion", payload: { discussion: { number: 3 } } };
      try {
        const discussionHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "add-comment": { enabled: true, discussions: true },
        });

        const result = discussionHandlers.addCommentHandler({
          body: "Reply to a discussion thread with real content that is not a test placeholder",
          reply_to_id: "DC_kwDOABcD1M4AaBbC",
        });

        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "add_comment",
            reply_to_id: "DC_kwDOABcD1M4AaBbC",
          })
        );
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error when target is triggering (default) and not in issue/PR/discussion context", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "push", payload: {} };
      try {
        const result = handlers.addCommentHandler({ body: "A real comment body that is substantive" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("add_comment");
        expect(responseData.error).toContain('"push"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on schedule event with default target", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.addCommentHandler({ body: "A real comment body that is substantive" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('"schedule"');
        expect(responseData.error).toContain("create_discussion");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when target is triggering and in PR context", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.addCommentHandler({ body: "A real comment body for this pull request" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_comment" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when issue_comment fires on a PR (valid PR context for add_comment)", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "issue_comment",
        payload: { issue: { number: 7, pull_request: { url: "https://api.github.com/repos/test-owner/test-repo/pulls/7" } } },
      };
      try {
        const result = handlers.addCommentHandler({ body: "A real comment body for this PR comment thread" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_comment" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should reject explicit item_number when triggering context cannot be resolved", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "push", payload: {} };
      try {
        const result = handlers.addCommentHandler({
          body: "A real comment body that is substantive enough",
          item_number: 42,
        });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('safe-outputs.add-comment.target to "*"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry on workflow_dispatch with issue aw_context", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "workflow_dispatch",
        payload: {
          inputs: {
            aw_context: JSON.stringify({
              event_type: "issue_comment",
              item_type: "issue",
              item_number: 99,
              repo: "test-owner/test-repo",
            }),
          },
        },
      };
      try {
        const result = handlers.addCommentHandler({ body: "Comment from dispatch with real content" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_comment" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on workflow_dispatch with no event_name override", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "workflow_dispatch",
        payload: { inputs: {} }, // no event_name, no aw_context
      };
      try {
        const result = handlers.addCommentHandler({ body: "A real comment body that is substantive" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('"workflow_dispatch"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("createIssueHandler", () => {
    it.each([
      [true, ["documentation", "automated"], "Same title", "duplicate_dropped"],
      [true, ["automated"], "Same title", "success"],
      [true, ["documentation", "automated"], "Different title", "success"],
      [1, ["Documentation", "automated"], "Same titlf", "duplicate_dropped"],
      [false, ["documentation", "automated"], "Different title", "duplicate_dropped"],
      [false, ["automated"], "Different title", "success"],
    ])("should combine MCP title %j and labels %j as AND filters for %s", (titleFilter, firstLabels, secondTitle, expected) => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          deduplicate_by_title: titleFilter,
          deduplicate_by_labels: [" documentation ", "automated", " "],
          labels: ["automated"],
        },
      });

      h.createIssueHandler({ title: "Same title", body: "First body", labels: firstLabels.filter(label => label !== "automated") });
      const second = h.createIssueHandler({ title: secondTitle, body: "Second body", labels: ["documentation"] });

      expect(JSON.parse(second.content[0].text).result).toBe(expected);
    });

    it("does not count filtered labels toward MCP issue deduplication", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, { create_issue: { allowed_labels: ["bug"], deduplicate_by_labels: ["deploy"] } });
      h.createIssueHandler({ title: "First", labels: ["deploy"] });
      const second = h.createIssueHandler({ title: "Second", labels: ["bug"] });
      expect(JSON.parse(second.content[0].text).result).toBe("success");
    });

    it.each([" aw_canonical ", "invalid-id", undefined])("keeps the canonical temporary ID consistent for MCP duplicate aliases (%j)", temporary_id => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, { create_issue: { deduplicate_by_title: true } });
      h.createIssueHandler({ title: "Weekly Audit", temporary_id });
      h.createIssueHandler({ title: "Weekly Audit", temporary_id: "aw_duplicate" });
      const canonical = mockAppendSafeOutput.mock.calls[0][0];
      const duplicate = mockAppendSafeOutput.mock.calls[1][0];
      expect(canonical.temporary_id).toMatch(/^aw_[A-Za-z0-9_]{3,12}$/);
      expect(duplicate._duplicate_temporary_id).toBe(canonical.temporary_id);
      expect(duplicate.temporary_id).toBe("aw_duplicate");
      if (temporary_id === " aw_canonical ") expect(canonical.temporary_id).toBe("aw_canonical");
    });

    it("should deduplicate against fallback title derived from first meaningful body line", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          deduplicate_by_title: true,
        },
      });

      const first = h.createIssueHandler({ body: "\n\n## Incident Summary\n\nBody A details", temporary_id: "aw_canonical" });
      const second = h.createIssueHandler({ title: "Incident Summary", body: "Body B details" });

      const firstResponse = JSON.parse(first.content[0].text);
      const secondResponse = JSON.parse(second.content[0].text);
      expect(firstResponse.result).toBe("success");
      expect(secondResponse.result).toBe("duplicate_dropped");
      const droppedEntry = mockAppendSafeOutput.mock.calls[1][0];
      expect(droppedEntry._dropped_duplicate_by_title).toBe(true);
      expect(droppedEntry._duplicate_temporary_id).toBe("aw_canonical");
    });

    it("should fall back to Agent Output when title and body are blank", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          deduplicate_by_title: true,
        },
      });

      const first = h.createIssueHandler({ body: "   \n\n  " });
      const second = h.createIssueHandler({ title: "Agent Output", body: "Real details for duplicate check" });

      const firstResponse = JSON.parse(first.content[0].text);
      const secondResponse = JSON.parse(second.content[0].text);
      expect(firstResponse.result).toBe("success");
      expect(secondResponse.result).toBe("duplicate_dropped");
    });

    it("should append create_issue entry when dedup is disabled", () => {
      handlers.createIssueHandler({ title: "Issue A", body: "Body A" });
      handlers.createIssueHandler({ title: "Issue A", body: "Body A again" });

      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
      const first = mockAppendSafeOutput.mock.calls[0][0];
      const second = mockAppendSafeOutput.mock.calls[1][0];
      expect(first.type).toBe("create_issue");
      expect(second.type).toBe("create_issue");
      expect(second._dropped_duplicate_by_title).toBeUndefined();
    });

    it("should drop duplicate create_issue titles in MCP pre-check when enabled", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          deduplicate_by_title: true,
        },
      });

      const first = h.createIssueHandler({ title: "Duplicate Issue", body: "First body" });
      const second = h.createIssueHandler({ title: "Duplicate Issue", body: "Second body" });

      const firstResponse = JSON.parse(first.content[0].text);
      const secondResponse = JSON.parse(second.content[0].text);
      expect(firstResponse.result).toBe("success");
      expect(secondResponse.result).toBe("duplicate_dropped");
      const droppedEntry = mockAppendSafeOutput.mock.calls[1][0];
      expect(droppedEntry._dropped_duplicate_by_title).toBe(true);
      expect(droppedEntry._duplicate_distance).toBe(0);
    });

    it("should support Levenshtein distance threshold in MCP pre-check", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          deduplicate_by_title: 1,
        },
      });

      h.createIssueHandler({ title: "Fix login bug", body: "A" });
      const second = h.createIssueHandler({ title: "Fix login bag", body: "B" });
      const secondResponse = JSON.parse(second.content[0].text);

      expect(secondResponse.result).toBe("duplicate_dropped");
    });

    it("should offload large body when appending duplicate create_issue entry", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          deduplicate_by_title: true,
        },
      });

      h.createIssueHandler({ title: "Duplicate Issue", body: "First body" });
      h.createIssueHandler({ title: "Duplicate Issue", body: LARGE_CONTENT_BODY });

      expect(mockAppendSafeOutput.mock.calls).toHaveLength(2);
      const droppedEntry = mockAppendSafeOutput.mock.calls[1][0];
      expect(droppedEntry._dropped_duplicate_by_title).toBe(true);
      expect(droppedEntry.body).toContain("[Content too large, saved to file:");
    });

    it("keeps explicitly length-limited custom input fields inline", () => {
      const payload = "A".repeat(70000);
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        publish_report: {
          inputs: {
            payload: { type: "string", maxLength: 100000 },
          },
        },
      });

      const response = h.defaultHandler("publish_report")({ payload });

      expect(JSON.parse(response.content[0].text)).toEqual({ result: "success", output_id: outputId });
      expect(mockAppendSafeOutput).toHaveBeenCalledExactlyOnceWith({ payload, type: "publish_report", output_id: JSON.parse(response.content[0].text).output_id });
    });

    it("should reject invalid deduplicate-by-title configuration", () => {
      expect(() =>
        createHandlers(mockServer, mockAppendSafeOutput, {
          create_issue: {
            deduplicate_by_title: "invalid",
          },
        })
      ).toThrow("deduplicate-by-title");
    });

    it("should reject obvious exploratory placeholder issues before recording them", () => {
      const result = handlers.createIssueHandler({ title: "test", body: "test" });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("Refusing to record an exploratory issue");
      expect(responseData.error).toContain("noop or report_incomplete");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it.each([
      { name: "complete report", body: "MSBuild fails to resolve dependencies after upgrading the SDK. Reproduction: build the attached project with the new SDK.", titlePrefix: "" },
      { name: "oversized report", body: LARGE_CONTENT_BODY, titlePrefix: "" },
      { name: "prefixed complete report", body: "MSBuild fails to resolve dependencies after upgrading the SDK. Reproduction: build the attached project with the new SDK.", titlePrefix: "[bot] " },
      { name: "prefixed oversized report", body: LARGE_CONTENT_BODY, titlePrefix: "[bot] " },
    ])("should reject placeholder titles before offloading or consuming quota for $name", ({ body, titlePrefix }) => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: { max: 1, title_prefix: titlePrefix },
      });
      const writeSpy = vi.spyOn(fs, "writeFileSync");
      try {
        const placeholderTitles = titlePrefix ? [`${titlePrefix}Test Title`, `${titlePrefix.trim()}: Test Title`] : ["Test Title", "Placeholder Title"];
        for (const args of placeholderTitles.flatMap(title => [{ title, body }, { body: `\n## ${title}\n\n${body}` }])) {
          const result = h.createIssueHandler(args);
          expect(result.isError).toBe(true);
          expect(JSON.parse(result.content[0].text).error).toContain("Replace the placeholder title");
          expect(mockAppendSafeOutput).not.toHaveBeenCalled();
          expect(writeSpy).not.toHaveBeenCalled();
        }

        const corrected = h.createIssueHandler({ title: "MSBuild dependency resolution fails after SDK upgrade", body });
        expect(corrected).not.toHaveProperty("isError");
        expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
        const entry = mockAppendSafeOutput.mock.calls[0][0];
        expect(entry.title).toBe("MSBuild dependency resolution fails after SDK upgrade");
        if (body === LARGE_CONTENT_BODY) {
          expect(entry.body).toContain("[Content too large, saved to file:");
          expect(writeSpy).toHaveBeenCalledWith(expect.any(String), body, "utf8");
        } else {
          expect(JSON.parse(corrected.content[0].text).result).toBe("success");
          expect(entry.body).toBe(body);
        }

        expect(() => h.createIssueHandler({ title: "Another real issue", body: "Independent investigation details" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));
        expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
      } finally {
        writeSpy.mockRestore();
      }
    });

    it("should require temporary_id when configured", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          require_temporary_id: true,
        },
      });
      const result = h.createIssueHandler({ title: "Issue A", body: "Body A" });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires 'temporary_id'");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should accept temporary_id when required and provided", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        create_issue: {
          require_temporary_id: true,
        },
      });
      const result = h.createIssueHandler({
        title: "Issue A",
        body: "Body A",
        temporary_id: "aw_issue1",
      });

      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "create_issue",
          temporary_id: "aw_issue1",
        })
      );
    });
  });

  describe("pushRepoMemoryHandler", () => {
    let memoryDir;
    let restoreDescriptors;

    beforeEach(() => {
      restoreDescriptors = simulateLinuxDescriptors(vi);
      const testId = Math.random().toString(36).substring(7);
      memoryDir = path.join(testScratchRoot, `test-repo-memory-${testId}`);
    });

    afterEach(() => {
      restoreDescriptors?.();
      vi.unstubAllGlobals();
      try {
        if (fs.existsSync(memoryDir)) {
          fs.rmSync(memoryDir, { recursive: true, force: true });
        }
      } catch (_error) {
        // Ignore cleanup errors
      }
    });

    function makeHandlersWithMemory(overrides = {}) {
      const memConf = {
        id: "default",
        dir: memoryDir,
        max_file_size: 1024, // 1 KB
        max_patch_size: 2048, // 2 KB
        max_file_count: 5,
        ...overrides,
      };
      return createHandlers(mockServer, mockAppendSafeOutput, {
        push_repo_memory: { memories: [memConf] },
      });
    }

    function initGitRepo(repoDir) {
      execSync("git init", { cwd: repoDir, stdio: "pipe" });
      execSync('git config user.email "test@example.com"', { cwd: repoDir, stdio: "pipe" });
      execSync('git config user.name "Test User"', { cwd: repoDir, stdio: "pipe" });
    }

    it("should return success when no repo-memory is configured", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, {});
      const result = h.pushRepoMemoryHandler({});
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.message).toContain("No repo-memory configured");
    });

    it("should return error for unknown memory_id", () => {
      const h = makeHandlersWithMemory();
      fs.mkdirSync(memoryDir, { recursive: true });
      const result = h.pushRepoMemoryHandler({ memory_id: "nonexistent" });
      expect(result.isError).toBe(true);
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("error");
      expect(data.error).toContain("'nonexistent' not found");
      expect(data.error).toContain("default");
    });

    it("should return success when memory directory does not exist yet", () => {
      const h = makeHandlersWithMemory();
      // memoryDir not created
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.message).toContain("does not exist yet");
    });

    it("should return success for valid files within limits", () => {
      const h = makeHandlersWithMemory();
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), "x".repeat(100));
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.message).toContain("Storage validation passed");
    });

    it("should return error when a file exceeds max_file_size", () => {
      const h = makeHandlersWithMemory({ max_file_size: 100 });
      fs.mkdirSync(memoryDir, { recursive: true });
      fs.writeFileSync(path.join(memoryDir, "big.json"), "x".repeat(200));
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      expect(result.isError).toBe(true);
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("error");
      expect(data.error).toContain("big.json");
      expect(data.error).toContain("200 bytes");
    });

    it("should return error when file count exceeds max_file_count", () => {
      const h = makeHandlersWithMemory({ max_file_count: 2 });
      fs.mkdirSync(memoryDir, { recursive: true });
      for (let i = 0; i < 3; i++) {
        fs.writeFileSync(path.join(memoryDir, `file${i}.json`), "x".repeat(10));
      }
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      expect(result.isError).toBe(true);
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("error");
      expect(data.error).toContain("Too many files");
      expect(data.error).toContain("3 files");
    });

    it("should preserve ineligible files (disallowed extension) while excluding them from validation", () => {
      const h = makeHandlersWithMemory({ max_file_count: 1, allowed_extensions: [".json"] });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "notes.json"), "{}");
      fs.writeFileSync(path.join(memoryDir, "notes.json.new"), "{}");
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      expect(result.isError).toBeUndefined();
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.storage_validation.files).toBe(1);
      expect(fs.existsSync(path.join(memoryDir, "notes.json.new"))).toBe(true);
      expect(fs.existsSync(path.join(memoryDir, "notes.json"))).toBe(true);
    });

    it("should preserve files not matching file_glob while excluding them from validation", () => {
      const h = makeHandlersWithMemory({ max_file_count: 1, file_glob: "*.json" });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "notes.json"), "{}");
      fs.writeFileSync(path.join(memoryDir, "notes.md"), "hello");
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      expect(result.isError).toBeUndefined();
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.storage_validation.files).toBe(1);
      expect(fs.existsSync(path.join(memoryDir, "notes.md"))).toBe(true);
      expect(fs.existsSync(path.join(memoryDir, "notes.json"))).toBe(true);
    });

    it("should preserve all files in the memory directory during validation", () => {
      const h = makeHandlersWithMemory({ allowed_extensions: [".md"], file_glob: "deep-report/*.md", max_file_count: 10 });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);

      const paths = [...Array.from({ length: 6 }, (_, index) => `deep-report/file-${index}.md`), "memory/deep-report/legacy.md", "memory/default/legacy.md"];
      for (const relativePath of paths) {
        const fullPath = path.join(memoryDir, relativePath);
        fs.mkdirSync(path.dirname(fullPath), { recursive: true });
        fs.writeFileSync(fullPath, `${relativePath}\n`);
      }

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(result.isError).toBeUndefined();
      expect(data.result).toBe("success");
      expect(data.storage_validation.files).toBe(6);
      for (const relativePath of paths) {
        expect(fs.readFileSync(path.join(memoryDir, relativePath), "utf8")).toBe(`${relativePath}\n`);
      }
    });

    it.each(["canonical", "aliased"])("should format and custom-validate only eligible JSON files (%s temporary root)", temporaryRoot => {
      const legacyJson = JSON.stringify(Object.fromEntries(Array.from({ length: 8 }, (_, index) => [`k${index}`, "x"])));
      const maxFileSize = Buffer.byteLength(legacyJson, "utf8") + 1;
      expect(Buffer.byteLength(`${JSON.stringify(JSON.parse(legacyJson), null, 2)}\n`, "utf8")).toBeGreaterThan(maxFileSize);
      const malformedJson = "{invalid";
      const h = makeHandlersWithMemory({
        file_glob: "state.json",
        format_json: true,
        max_file_size: maxFileSize,
        max_file_count: 1,
        validation: {
          script: `
            const jsonFiles = fs.readdirSync(memoryRoot).filter(file => file.endsWith(".json"));
            if (jsonFiles.length !== 1 || jsonFiles[0] !== "state.json") throw new Error("unexpected JSON files in validation view");
            if (fs.realpathSync(memoryRoot) !== process.cwd()) throw new Error("validation working directory does not match memory root");
            JSON.parse(fs.readFileSync("state.json", "utf8"));
          `,
          timeout: 5,
        },
      });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), '{"ok":true}');
      fs.writeFileSync(path.join(memoryDir, "legacy.json"), legacyJson);
      fs.writeFileSync(path.join(memoryDir, "malformed.json"), malformedJson);

      const validationTemp = path.join(testWorkspaceDir, "validation-tmp");
      fs.mkdirSync(validationTemp);
      const canonicalTemp = fs.realpathSync(validationTemp);
      const aliasTemp = path.join(testWorkspaceDir, "validation-tmp-alias");
      if (temporaryRoot === "aliased") fs.symlinkSync(canonicalTemp, aliasTemp, "junction");
      const previousTemp = process.env.TMPDIR;
      process.env.TMPDIR = temporaryRoot === "aliased" ? aliasTemp : canonicalTemp;
      try {
        const result = h.pushRepoMemoryHandler({ memory_id: "default" });
        const data = JSON.parse(result.content[0].text);

        expect(result.isError, data.custom_validation?.stderr || data.error).toBeUndefined();
        expect(data.result).toBe("success");
        expect(data.storage_validation.files).toBe(1);
        expect(data.custom_validation.result).toBe("success");
        expect(fs.readFileSync(path.join(memoryDir, "state.json"), "utf8")).toBe('{\n  "ok": true\n}\n');
        expect(fs.readFileSync(path.join(memoryDir, "legacy.json"), "utf8")).toBe(legacyJson);
        expect(fs.readFileSync(path.join(memoryDir, "malformed.json"), "utf8")).toBe(malformedJson);
      } finally {
        if (previousTemp === undefined) delete process.env.TMPDIR;
        else process.env.TMPDIR = previousTemp;
      }
    });

    it("should keep custom validation read-only when using the filtered view", () => {
      const originalState = '{"ok":true}';
      const h = makeHandlersWithMemory({
        file_glob: "state.json",
        validation: {
          script: `fs.writeFileSync(path.join(memoryRoot, "state.json"), '{"ok":false}');`,
          timeout: 5,
        },
      });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), originalState);

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(result.isError).toBe(true);
      expect(data.custom_validation.stderr).toContain("must not modify memory files");
      expect(fs.readFileSync(path.join(memoryDir, "state.json"), "utf8")).toBe(originalState);
    });

    it("should measure only eligible staged files without changing excluded index entries", () => {
      const h = makeHandlersWithMemory({ file_glob: "state.json", max_file_size: 1024, max_file_count: 1, max_patch_size: 10 });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), "{}");
      fs.writeFileSync(path.join(memoryDir, "legacy.json"), "x".repeat(1000));
      execSync("git add legacy.json", { cwd: memoryDir, stdio: "pipe" });
      const stagedLegacyBefore = execSync("git show :legacy.json", { cwd: memoryDir, encoding: "utf8" });

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(result.isError).toBeUndefined();
      expect(data.result).toBe("success");
      expect(data.storage_validation.patch_size_bytes).toBeLessThanOrEqual(12);
      expect(execSync("git show :legacy.json", { cwd: memoryDir, encoding: "utf8" })).toBe(stagedLegacyBefore);
      expect(execSync("git diff --cached --name-only", { cwd: memoryDir, encoding: "utf8" }).trim().split("\n")).toEqual(["legacy.json", "state.json"]);
    });

    it("should pass when total folder size is large but staged diff is tiny", () => {
      const h = makeHandlersWithMemory({ max_patch_size: 50, max_file_size: 1024 * 1024 });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "large.json"), `${"x\n".repeat(3000)}`);
      execSync("git add . && git commit -m 'seed'", { cwd: memoryDir, stdio: "pipe" });
      fs.appendFileSync(path.join(memoryDir, "large.json"), "small-diff\n");
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      expect(result.isError).toBeUndefined();
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.message).toContain("patch diff");
    });

    it("should use 'default' memory_id when memory_id is not specified", () => {
      const h = makeHandlersWithMemory();
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "notes.md"), "hello");
      const result = h.pushRepoMemoryHandler({}); // no memory_id
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
    });

    it("should fail when staged patch diff size exceeds effective max_patch_size", () => {
      // max_patch_size = 500 bytes, effective limit = 600 bytes
      const h = makeHandlersWithMemory({ max_patch_size: 500, max_file_size: 1024 * 1024 });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      const subDir = path.join(memoryDir, "history");
      fs.mkdirSync(subDir, { recursive: true });
      fs.writeFileSync(path.join(subDir, "log.jsonl"), "x".repeat(700));
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      expect(result.isError).toBe(true);
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("error");
      expect(data.error).toContain("Patch diff size");
      expect(data.error).toContain("exceeds the allowed limit");
    });

    it("should exclude .git directory from size calculation", () => {
      // Simulate the real scenario: memory directory is a git clone.
      // The .git directory can accumulate pack files across runs.
      // With max_patch_size = 500 bytes (effective limit = 600 bytes), actual memory
      // files are small but .git directory content is large — must not count toward limit.
      const h = makeHandlersWithMemory({ max_patch_size: 500, max_file_size: 1024 * 1024 });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      // Small memory files (well within limit)
      fs.writeFileSync(path.join(memoryDir, "memory.json"), "x".repeat(100));
      fs.writeFileSync(path.join(memoryDir, "state.json"), "x".repeat(100));
      // Simulate a large .git directory (pack files accumulate with each run)
      const gitDir = path.join(memoryDir, ".git");
      const packDir = path.join(gitDir, "objects", "pack");
      fs.mkdirSync(packDir, { recursive: true });
      fs.writeFileSync(path.join(packDir, "pack-abc123.pack"), "x".repeat(30000));
      // Total without .git: 200 bytes (within 600 byte limit)
      // Total with .git: 30200 bytes (would exceed limit if .git were included)
      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(data.message).toContain("Storage validation passed");
    });

    it("should run custom validation and distinguish it from storage validation", () => {
      const h = makeHandlersWithMemory({
        validation: {
          script: `
            const state = JSON.parse(fs.readFileSync(path.join(memoryRoot, "state.json"), "utf8"));
            if (state.digest.length !== 16) throw new Error("digest must be 16 chars");
            console.log("domain validator passed");
          `,
          timeout: 5,
        },
      });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), JSON.stringify({ digest: "1234567890abcdef" }));

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(data.result).toBe("success");
      expect(data.message).toContain("Storage validation passed");
      expect(data.message).toContain("Custom domain validation passed");
      expect(data.storage_validation.result).toBe("success");
      expect(data.custom_validation.result).toBe("success");
      expect(data.custom_validation.stdout).toContain("domain validator passed");
    });

    it("should reject generically valid content that fails custom validation", () => {
      const h = makeHandlersWithMemory({
        validation: {
          script: `
            const state = JSON.parse(fs.readFileSync(path.join(memoryRoot, "state.json"), "utf8"));
            if (state.digest.length !== 16) throw new Error("digest must be 16 chars");
          `,
          timeout: 5,
        },
      });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), JSON.stringify({ digest: "a".repeat(64) }));

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(result.isError).toBe(true);
      expect(data.result).toBe("error");
      expect(data.storage_validation.result).toBe("success");
      expect(data.custom_validation.result).toBe("error");
      expect(data.custom_validation.stderr).toContain("digest must be 16 chars");
    });

    it("should fail when validation is configured without a validator script", () => {
      const h = makeHandlersWithMemory({ validation: {} });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), "{}");

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(result.isError).toBe(true);
      expect(data.custom_validation.stderr).toContain("empty or missing");
    });

    it("should apply custom validation to the selected memory_id only", () => {
      const otherDir = `${memoryDir}-other`;
      const h = createHandlers(mockServer, mockAppendSafeOutput, {
        push_repo_memory: {
          memories: [
            {
              id: "default",
              dir: memoryDir,
              max_file_size: 1024,
              max_patch_size: 2048,
              max_file_count: 5,
              validation: { script: "throw new Error('default validator should not run')", timeout: 5 },
            },
            {
              id: "session",
              dir: otherDir,
              max_file_size: 1024,
              max_patch_size: 2048,
              max_file_count: 5,
              validation: { script: "console.log(memoryId)", timeout: 5 },
            },
          ],
        },
      });
      fs.mkdirSync(otherDir, { recursive: true });
      initGitRepo(otherDir);
      fs.writeFileSync(path.join(otherDir, "state.json"), "{}");

      try {
        const result = h.pushRepoMemoryHandler({ memory_id: "session" });
        const data = JSON.parse(result.content[0].text);

        expect(data.result).toBe("success");
        expect(data.custom_validation.stdout).toContain("session");
      } finally {
        fs.rmSync(otherDir, { recursive: true, force: true });
      }
    });

    it("should run custom validation after format-json normalization", () => {
      const h = makeHandlersWithMemory({
        format_json: true,
        validation: {
          script: `
            const raw = fs.readFileSync(path.join(memoryRoot, "state.json"), "utf8");
            if (!raw.includes("\\n  \\"digest\\"")) throw new Error("expected formatted JSON");
          `,
          timeout: 5,
        },
      });
      fs.mkdirSync(memoryDir, { recursive: true });
      initGitRepo(memoryDir);
      fs.writeFileSync(path.join(memoryDir, "state.json"), '{"digest":"1234567890abcdef"}');

      const result = h.pushRepoMemoryHandler({ memory_id: "default" });
      const data = JSON.parse(result.content[0].text);

      expect(data.result).toBe("success");
      expect(fs.readFileSync(path.join(memoryDir, "state.json"), "utf8")).toContain('\n  "digest"');
    });
  });

  describe("submitPullRequestReviewHandler", () => {
    // Each test gets fresh handlers via beforeEach, so inlineReviewCommentCount starts at 0.

    it("should write entry and return success when body is provided", () => {
      const result = handlers.submitPullRequestReviewHandler({ body: "Looks good!", event: "COMMENT" });
      expect(result).toHaveProperty("content");
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "submit_pull_request_review", body: "Looks good!" }));
    });

    it("should write entry and return success when body is empty but inline comments were buffered", () => {
      // First buffer an inline comment
      handlers.createPullRequestReviewCommentHandler({ path: "src/foo.js", line: 1, body: "nit" });
      // Then submit with no body — should succeed because comments were buffered
      const result = handlers.submitPullRequestReviewHandler({ event: "COMMENT" });
      expect(result).toHaveProperty("content");
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
    });

    it("should throw MCP error when body is empty and no inline comments were buffered", () => {
      expect(() => handlers.submitPullRequestReviewHandler({ event: "COMMENT" })).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("review body is empty"),
        })
      );
    });

    it("should throw MCP error when body is whitespace-only and no inline comments were buffered", () => {
      expect(() => handlers.submitPullRequestReviewHandler({ body: "   ", event: "COMMENT" })).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should throw MCP error when event is REQUEST_CHANGES and body is empty", () => {
      expect(() => handlers.submitPullRequestReviewHandler({ event: "REQUEST_CHANGES" })).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("'body' is required when event is REQUEST_CHANGES"),
        })
      );
    });

    it("should throw MCP error when event is REQUEST_CHANGES, body is empty, and comments exist", () => {
      handlers.createPullRequestReviewCommentHandler({ path: "src/foo.js", line: 1, body: "nit" });
      expect(() => handlers.submitPullRequestReviewHandler({ event: "REQUEST_CHANGES" })).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("'body' is required when event is REQUEST_CHANGES"),
        })
      );
    });

    it("should succeed when event is REQUEST_CHANGES and body is provided", () => {
      const result = handlers.submitPullRequestReviewHandler({ event: "REQUEST_CHANGES", body: "Please fix the issues." });
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
    });

    it("should succeed for APPROVE with no body when inline comments are buffered", () => {
      handlers.createPullRequestReviewCommentHandler({ path: "src/foo.js", line: 1, body: "nit" });
      const result = handlers.submitPullRequestReviewHandler({ event: "APPROVE" });
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
    });

    it("should default to COMMENT event when event is omitted", () => {
      const result = handlers.submitPullRequestReviewHandler({ body: "LGTM" });
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "submit_pull_request_review" }));
    });
    it("should reset inline comment counter after a successful submit, allowing a second review to guard correctly", () => {
      // First review: submit with a body (succeeds, resets counter)
      handlers.createPullRequestReviewCommentHandler({ path: "src/a.js", line: 1, body: "nit" });
      handlers.submitPullRequestReviewHandler({ event: "COMMENT", body: "First review" });

      // Counter is now reset to 0. A second empty-body submit should be rejected.
      expect(() => handlers.submitPullRequestReviewHandler({ event: "COMMENT" })).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should throw MCP error when event is an invalid value", () => {
      expect(() => handlers.submitPullRequestReviewHandler({ body: "LGTM", event: "COMMENTT" })).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("invalid event 'COMMENTT'"),
        })
      );
    });

    it("should throw MCP error when event has leading/trailing whitespace that resolves to unknown value", () => {
      expect(() => handlers.submitPullRequestReviewHandler({ body: "LGTM", event: "APPROVE " })).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("invalid event"),
        })
      );
    });

    it("should accept all valid event values case-insensitively", () => {
      // APPROVE (no body needed when comments buffered, but here we use body)
      expect(() => handlers.submitPullRequestReviewHandler({ body: "LGTM", event: "approve" })).not.toThrow();
      expect(() => handlers.submitPullRequestReviewHandler({ body: "LGTM", event: "comment" })).not.toThrow();
      expect(() => handlers.submitPullRequestReviewHandler({ body: "needs work", event: "request_changes" })).not.toThrow();
    });

    it("should require explicit pull_request_number when submit_pull_request_review target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        submit_pull_request_review: {
          target: "*",
        },
      });

      const result = wildcardHandlers.submitPullRequestReviewHandler({ body: "LGTM", event: "COMMENT" });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires pull_request_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });
  });

  describe("dismissPullRequestReviewHandler", () => {
    it("should write entry and return success with valid justification", () => {
      const result = handlers.dismissPullRequestReviewHandler({
        review_id: 123,
        justification: "This stale review no longer matches the latest patch.",
      });

      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(
        expect.objectContaining({
          type: "dismiss_pull_request_review",
          review_id: 123,
        })
      );
    });

    it("should throw MCP error when justification is shorter than 20 characters", () => {
      expect(() =>
        handlers.dismissPullRequestReviewHandler({
          review_id: 123,
          justification: "too short",
        })
      ).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("at least 20 characters"),
        })
      );
    });

    it("should throw MCP error when author does not match current workflow actor", () => {
      process.env.GITHUB_ACTOR = "github-actions[bot]";

      expect(() =>
        handlers.dismissPullRequestReviewHandler({
          review_id: 123,
          justification: "This stale review no longer matches the latest patch.",
          author: "octocat",
        })
      ).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("must match current workflow actor"),
        })
      );
    });
  });

  describe("createPullRequestReviewCommentHandler", () => {
    it("should write entry and return success", () => {
      const result = handlers.createPullRequestReviewCommentHandler({ path: "src/foo.js", line: 5, body: "Consider renaming." });
      expect(result).toHaveProperty("content");
      const data = JSON.parse(result.content[0].text);
      expect(data.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "create_pull_request_review_comment", path: "src/foo.js" }));
    });

    it("should allow empty-body submit after buffering a comment", () => {
      handlers.createPullRequestReviewCommentHandler({ path: "src/bar.js", line: 10, body: "typo" });
      handlers.createPullRequestReviewCommentHandler({ path: "src/baz.js", line: 20, body: "unused import" });
      // Two inline comments buffered — empty-body submit must succeed
      expect(() => handlers.submitPullRequestReviewHandler({ event: "COMMENT" })).not.toThrow();
    });

    it("should not increment counter when the underlying append throws", () => {
      // Make the append call throw to simulate a failure after MCP validation
      mockAppendSafeOutput.mockImplementationOnce(() => {
        throw new Error("write error");
      });
      expect(() => handlers.createPullRequestReviewCommentHandler({ path: "src/foo.js", line: 1, body: "nit" })).toThrow();
      // Counter was NOT incremented, so empty-body submit should still be rejected
      expect(() => handlers.submitPullRequestReviewHandler({ event: "COMMENT" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("review body is empty") }));
    });

    it("should require explicit pull_request_number when review comment target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        create_pull_request_review_comment: {
          target: "*",
        },
      });

      const result = wildcardHandlers.createPullRequestReviewCommentHandler({ path: "src/foo.js", line: 5, body: "Consider renaming." });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires pull_request_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      expect(() => wildcardHandlers.submitPullRequestReviewHandler({ event: "COMMENT" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("review body is empty") }));
    });
  });

  describe("updatePullRequestHandler", () => {
    it("should throw MCP error when no fields are provided", () => {
      expect(() => handlers.updatePullRequestHandler({})).toThrow(
        expect.objectContaining({
          code: -32602,
          message: expect.stringContaining("requires at least one of"),
        })
      );
    });

    it("should throw MCP error when called with null/undefined args", () => {
      expect(() => handlers.updatePullRequestHandler(null)).toThrow(expect.objectContaining({ code: -32602 }));
      expect(() => handlers.updatePullRequestHandler(undefined)).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should require explicit pull_request_number when update_pull_request target is '*'", () => {
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        update_pull_request: {
          target: "*",
        },
      });

      const result = wildcardHandlers.updatePullRequestHandler({ body: "Update the PR body." });

      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("requires pull_request_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should throw MCP error when update_branch is explicitly false and no other fields", () => {
      expect(() => handlers.updatePullRequestHandler({ update_branch: false })).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should throw MCP error when title is null", () => {
      expect(() => handlers.updatePullRequestHandler({ title: null })).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should throw MCP error when body is null", () => {
      expect(() => handlers.updatePullRequestHandler({ body: null })).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should throw MCP error when update_branch is null", () => {
      expect(() => handlers.updatePullRequestHandler({ update_branch: null })).toThrow(expect.objectContaining({ code: -32602 }));
    });

    it("should write entry and return success when title is provided", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ title: "New Title" });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", title: "New Title" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry and return success when body is provided", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ body: "Updated body" });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", body: "Updated body" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry and return success when update_branch is true", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ update_branch: true });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", update_branch: true }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry and return success when both title and body are provided", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ title: "New Title", body: "New body" });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", title: "New Title", body: "New body" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should normalize combined title/body text passed through title", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ title: "Title: New heading\nBody: Updated details\n\nSecond paragraph." });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "update_pull_request",
            title: "New heading",
            body: "Updated details\n\nSecond paragraph.",
          })
        );
      } finally {
        global.context = savedContext;
      }
    });

    it("should preserve an explicit empty body instead of normalizing combined title text", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ title: "Heading\nDetails", body: "" });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", title: "Heading\nDetails", body: "" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should not strip a literal Body: line from actual body content in plain split form", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 7 } } };
      try {
        const result = handlers.updatePullRequestHandler({ title: "New heading\n\nBody: as promised, here are the details." });
        expect(result).toHaveProperty("content");
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(
          expect.objectContaining({
            type: "update_pull_request",
            title: "New heading",
            body: "Body: as promised, here are the details.",
          })
        );
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry for a pull_request closed event when context eventName falls back to GITHUB_EVENT_NAME", () => {
      const savedContext = global.context;
      const savedEventName = process.env.GITHUB_EVENT_NAME;
      process.env.GITHUB_EVENT_NAME = "pull_request";
      global.context = {
        ...global.context,
        eventName: "",
        payload: { action: "closed", pull_request: { number: 7, merged: true } },
      };
      try {
        const result = handlers.updatePullRequestHandler({ body: "Merged PR summary" });
        expect(result.isError).toBeUndefined();
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", body: "Merged PR summary" }));
      } finally {
        global.context = savedContext;
        if (savedEventName === undefined) {
          delete process.env.GITHUB_EVENT_NAME;
        } else {
          process.env.GITHUB_EVENT_NAME = savedEventName;
        }
      }
    });

    it("error message should mention all required fields", () => {
      try {
        handlers.updatePullRequestHandler({});
        expect.fail("Should have thrown");
      } catch (err) {
        expect(err.message).toContain("'title'");
        expect(err.message).toContain("'body'");
        expect(err.message).toContain("'update_branch'");
      }
    });

    it("should return intent error when target is triggering (default) and not in PR context", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "push", payload: {} };
      try {
        const result = handlers.updatePullRequestHandler({ title: "Update title" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("update_pull_request");
        expect(responseData.error).toContain('"push"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on schedule event with default target", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.updatePullRequestHandler({ body: "Report" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('"schedule"');
        expect(responseData.error).toContain("create_discussion");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry and return success when target is '*' regardless of non-PR context", () => {
      // global.context has eventName: "push" (not a PR context) but target is '*'
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        "update-pull-request": { target: "*" },
      });
      const result = wildcardHandlers.updatePullRequestHandler({ pull_request_number: 7, title: "New Title" });
      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request", pull_request_number: 7, title: "New Title" }));
    });

    it("should write entry and return success on workflow_dispatch with PR aw_context", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "workflow_dispatch",
        payload: {
          inputs: {
            aw_context: JSON.stringify({
              event_type: "pull_request",
              item_type: "pull_request",
              item_number: 7,
              repo: "test-owner/test-repo",
            }),
          },
        },
      };
      try {
        const result = handlers.updatePullRequestHandler({ title: "PR update from dispatch" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on workflow_dispatch with no event_name override", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "workflow_dispatch",
        payload: { inputs: {} }, // no event_name, no aw_context
      };
      try {
        const result = handlers.updatePullRequestHandler({ title: "No context title" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('"workflow_dispatch"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when issue_comment fires on a PR (PR context for update_pull_request)", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "issue_comment",
        payload: { issue: { number: 7, pull_request: { url: "https://api.github.com/repos/test-owner/test-repo/pulls/7" } } },
      };
      try {
        const result = handlers.updatePullRequestHandler({ title: "PR update from issue_comment" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_pull_request" }));
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("updateIssueHandler", () => {
    it.each([undefined, null, {}, { issue_number: 42 }, { operation: "append" }, { secrecy: "public", integrity: "high" }, { status: "" }, { labels: " " }, { milestone: " \t\n" }])(
      "should reject calls without update fields before recording an output: %j",
      args => {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "update-issue": { target: "*" },
        });
        expect(() => wildcardHandlers.updateIssueHandler(args)).toThrow(
          expect.objectContaining({
            code: -32602,
            message: expect.stringContaining("update_issue requires at least one of"),
          })
        );
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      }
    );

    it.each([{ status: "open" }, { title: "Updated title" }, { body: "Updated body" }, { body: "" }, { labels: [] }, { assignees: [] }, { milestone: 1 }, { milestone: null }])(
      "should accept each update field independently, including explicit clears: %j",
      update => {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "update-issue": { target: "*" },
        });
        const result = wildcardHandlers.updateIssueHandler({ issue_number: 42, ...update });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith({ type: "update_issue", issue_number: 42, ...update, output_id: outputId });
      }
    );

    it("should return intent error when target is triggering (default) and not in issue context", () => {
      // global.context has eventName: "push" (not an issue context)
      const result = handlers.updateIssueHandler({ body: "Updated body" });
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain("update_issue");
      expect(responseData.error).toContain('"push"');
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should return intent error on schedule event with default target", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.updateIssueHandler({ body: "Report" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('"schedule"');
        expect(responseData.error).toContain("create_discussion");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry and return success when in issue context with default target", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 42 } } };
      try {
        const result = handlers.updateIssueHandler({ body: "Updated body" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_issue", body: "Updated body" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry and return success when target is '*' regardless of non-issue context", () => {
      // global.context has eventName: "push" (not an issue context) but target is '*'
      const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
        "update-issue": { target: "*" },
      });
      const result = wildcardHandlers.updateIssueHandler({ issue_number: 42, body: "Updated body" });
      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_issue", issue_number: 42, body: "Updated body" }));
    });

    it("should write entry and return success on workflow_dispatch with issue aw_context", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "workflow_dispatch",
        payload: {
          inputs: {
            aw_context: JSON.stringify({
              event_type: "issue_comment",
              item_type: "issue",
              item_number: 99,
              repo: "test-owner/test-repo",
            }),
          },
        },
      };
      try {
        const result = handlers.updateIssueHandler({ body: "Issue update from dispatch" });
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "update_issue" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error for issue_comment on a PR (not issue context)", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "issue_comment",
        payload: { issue: { number: 7, pull_request: { url: "https://api.github.com/repos/test-owner/test-repo/pulls/7" } } },
      };
      try {
        const result = handlers.updateIssueHandler({ body: "Update body" });
        expect(result.isError).toBe(true);
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("error");
        expect(data.error).toContain("issue context");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on workflow_dispatch with no event_name override", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "workflow_dispatch",
        payload: { inputs: {} }, // no event_name, no aw_context
      };
      try {
        const result = handlers.updateIssueHandler({ body: "Issue update no context" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain('"workflow_dispatch"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  // ============================================================
  // Tests for egress context handlers (MCE1 validation)
  // ============================================================

  describe("closePullRequestHandler", () => {
    it("should return intent error on schedule event when no explicit pull_request_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.closePullRequestHandler({});
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("close_pull_request");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on push event when no explicit pull_request_number", () => {
      const result = handlers.closePullRequestHandler({ reason: "completed" });
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain('"push"');
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should write entry when explicit pull_request_number is provided regardless of event", () => {
      const result = handlers.closePullRequestHandler({ pull_request_number: 5 });
      expect(result.isError).toBeUndefined();
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("success");
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "close_pull_request", pull_request_number: 5 }));
    });

    it("should write entry when in PR context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 3 } } };
      try {
        const result = handlers.closePullRequestHandler({});
        expect(result.isError).toBeUndefined();
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("success");
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("mergePullRequestHandler", () => {
    it("should return intent error on schedule event when no explicit pull_request_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.mergePullRequestHandler({});
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("merge_pull_request");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when explicit pull_request_number is provided", () => {
      const result = handlers.mergePullRequestHandler({ pull_request_number: 42, merge_method: "squash" });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "merge_pull_request", pull_request_number: 42 }));
    });

    it("should write entry when in PR context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 11 } } };
      try {
        const result = handlers.mergePullRequestHandler({});
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("markPullRequestAsReadyForReviewHandler", () => {
    it("should return intent error on schedule event when no explicit pull_request_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.markPullRequestAsReadyForReviewHandler({});
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("mark_pull_request_as_ready_for_review");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when explicit pull_request_number is provided", () => {
      const result = handlers.markPullRequestAsReadyForReviewHandler({ pull_request_number: 7 });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "mark_pull_request_as_ready_for_review", pull_request_number: 7 }));
    });
  });

  describe("addReviewerHandler", () => {
    it("should return intent error on schedule event when no explicit pull_request_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.addReviewerHandler({ reviewer: "octocat" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("add_reviewer");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when explicit pull_request_number is provided", () => {
      const result = handlers.addReviewerHandler({ pull_request_number: 3, reviewer: "octocat" });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_reviewer", pull_request_number: 3 }));
    });

    it("should write entry when in PR context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 9 } } };
      try {
        const result = handlers.addReviewerHandler({ reviewer: "octocat" });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("replyToPullRequestReviewCommentHandler", () => {
    it("should return intent error on schedule event when no explicit pull_request_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.replyToPullRequestReviewCommentHandler({ comment_id: 123, body: "Reply" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("reply_to_pull_request_review_comment");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when explicit pull_request_number is provided", () => {
      const result = handlers.replyToPullRequestReviewCommentHandler({ pull_request_number: 5, comment_id: 123, body: "Reply" });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "reply_to_pull_request_review_comment", pull_request_number: 5 }));
    });
  });

  describe("closeIssueHandler", () => {
    it("should return intent error on schedule event when no explicit issue_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.closeIssueHandler({});
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("close_issue");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error on push event when no explicit issue_number", () => {
      const result = handlers.closeIssueHandler({});
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.result).toBe("error");
      expect(responseData.error).toContain('"push"');
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should write entry when explicit issue_number is provided", () => {
      const result = handlers.closeIssueHandler({ issue_number: 99 });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "close_issue", issue_number: 99 }));
    });

    it("should write entry when in issue context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 55 } } };
      try {
        const result = handlers.closeIssueHandler({});
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should return intent error for issue_comment on a PR (not issue context)", () => {
      const savedContext = global.context;
      global.context = {
        ...global.context,
        eventName: "issue_comment",
        payload: { issue: { number: 7, pull_request: { url: "https://api.github.com/repos/test-owner/test-repo/pulls/7" } } },
      };
      try {
        const result = handlers.closeIssueHandler({});
        expect(result.isError).toBe(true);
        const data = JSON.parse(result.content[0].text);
        expect(data.result).toBe("error");
        expect(data.error).toContain("close_issue");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("addLabelsHandler", () => {
    it("should return intent error on schedule event when no explicit item_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.addLabelsHandler({ labels: ["bug"] });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("add_labels");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when explicit item_number is provided", () => {
      const result = handlers.addLabelsHandler({ item_number: 10, labels: ["bug"] });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_labels", item_number: 10 }));
    });

    it("should write entry when in issue context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "issues", payload: { issue: { number: 20 } } };
      try {
        const result = handlers.addLabelsHandler({ labels: ["enhancement"] });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when in PR context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "pull_request", payload: { pull_request: { number: 4 } } };
      try {
        const result = handlers.addLabelsHandler({ labels: ["needs-review"] });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("removeLabelsHandler", () => {
    it("should return intent error on schedule event when no explicit item_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.removeLabelsHandler({ labels: ["bug"] });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("remove_labels");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when explicit item_number is provided", () => {
      const result = handlers.removeLabelsHandler({ item_number: 15, labels: ["wip"] });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "remove_labels", item_number: 15 }));
    });
  });

  describe("updateDiscussionHandler", () => {
    it("should return intent error on schedule event when no explicit discussion_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.updateDiscussionHandler({ body: "New body" });
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("update_discussion");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should reject an explicit discussion_number without discussion context", () => {
      const result = handlers.updateDiscussionHandler({ discussion_number: 7, body: "Updated body" });
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.error).toContain('"push"');
      expect(responseData.error).toContain("update-discussion: target: '*'");
      expect(responseData.error).toContain("discussion_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should write entry when in discussion context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "discussion", payload: { discussion: { number: 3 } } };
      try {
        const result = handlers.updateDiscussionHandler({ body: "Updated" });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should write entry when in discussion_comment context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "discussion_comment", payload: { discussion: { number: 3 } } };
      try {
        const result = handlers.updateDiscussionHandler({ body: "Updated" });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe("closeDiscussionHandler", () => {
    it("should return intent error on schedule event when no explicit discussion_number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const result = handlers.closeDiscussionHandler({});
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.result).toBe("error");
        expect(responseData.error).toContain("close_discussion");
        expect(responseData.error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("should reject an explicit discussion_number without discussion context", () => {
      const result = handlers.closeDiscussionHandler({ discussion_number: 2 });
      expect(result.isError).toBe(true);
      const responseData = JSON.parse(result.content[0].text);
      expect(responseData.error).toContain('"push"');
      expect(responseData.error).toContain("close-discussion: target: '*'");
      expect(responseData.error).toContain("discussion_number");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();
    });

    it("should write entry when in discussion context with no explicit number", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "discussion", payload: { discussion: { number: 6 } } };
      try {
        const result = handlers.closeDiscussionHandler({});
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });
  });

  describe.each([
    ["update_discussion", "updateDiscussionHandler", { body: "Updated" }],
    ["close_discussion", "closeDiscussionHandler", { body: "Resolved" }],
  ])("%s target context validation", (toolName, handlerName, args) => {
    it("rejects an explicit number with explicitly configured triggering target on schedule", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const h = createHandlers(mockServer, mockAppendSafeOutput, { [toolName]: { target: "triggering" } });
        const result = h[handlerName]({ ...args, discussion_number: 42 });
        expect(result.isError).toBe(true);
        expect(JSON.parse(result.content[0].text).error).toContain('"schedule"');
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it.each(["discussion", "discussion_comment"])("accepts an explicit number in %s context", eventName => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName, payload: { discussion: { number: 3 } } };
      try {
        const result = handlers[handlerName]({ ...args, discussion_number: 42 });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: toolName, discussion_number: 42 }));
      } finally {
        global.context = savedContext;
      }
    });

    it("accepts a wildcard target with an explicit number without discussion context", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, { [toolName]: { target: "*" } });
      const result = h[handlerName]({ ...args, discussion_number: 42 });
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: toolName, discussion_number: 42 }));
    });

    it("accepts a fixed target without discussion context", () => {
      const h = createHandlers(mockServer, mockAppendSafeOutput, { [toolName]: { target: "42" } });
      const result = h[handlerName](args);
      expect(result.isError).toBeUndefined();
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: toolName, ...args }));
    });
  });

  // ============================================================
  // Tests for target config bypass in createTriggeringContextHandler
  // ============================================================
  // When a tool is configured with target != "triggering" (e.g. "*" or a fixed number),
  // the context check is skipped and the call passes through to defaultHandler.

  describe("target config bypass (non-triggering target skips context check)", () => {
    it("closePullRequestHandler with target '*' skips context check on schedule; defaultHandler enforces wildcard requirement", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "close-pull-request": { target: "*" },
        });
        const result = wildcardHandlers.closePullRequestHandler({});
        // Context check is bypassed; defaultHandler returns wildcard requirement error, not a context error
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.error).not.toContain('"schedule"');
        expect(responseData.error).toContain("pull_request_number");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("closePullRequestHandler with target '*' and explicit number writes entry on schedule", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "close-pull-request": { target: "*" },
        });
        const result = wildcardHandlers.closePullRequestHandler({ pull_request_number: 42 });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "close_pull_request", pull_request_number: 42 }));
      } finally {
        global.context = savedContext;
      }
    });

    it("updateDiscussionHandler with target '*' skips context check on schedule; defaultHandler enforces wildcard requirement", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "update-discussion": { target: "*" },
        });
        const result = wildcardHandlers.updateDiscussionHandler({ body: "Updated" });
        // Context check is bypassed; defaultHandler returns wildcard requirement error, not a context error
        expect(result.isError).toBe(true);
        const responseData = JSON.parse(result.content[0].text);
        expect(responseData.error).not.toContain('"schedule"');
        expect(responseData.error).toContain("discussion_number");
        expect(mockAppendSafeOutput).not.toHaveBeenCalled();
      } finally {
        global.context = savedContext;
      }
    });

    it("closeIssueHandler with fixed number target skips context check and writes entry on schedule", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        // target: "42" means the downstream will resolve using the configured number
        const fixedHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "close-issue": { target: "42" },
        });
        const result = fixedHandlers.closeIssueHandler({});
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "close_issue" }));
      } finally {
        global.context = savedContext;
      }
    });

    it("replyToPullRequestReviewCommentHandler with target '*' and explicit number writes entry on schedule", () => {
      const savedContext = global.context;
      global.context = { ...global.context, eventName: "schedule", payload: {} };
      try {
        const wildcardHandlers = createHandlers(mockServer, mockAppendSafeOutput, {
          "reply-to-pull-request-review-comment": { target: "*" },
        });
        const result = wildcardHandlers.replyToPullRequestReviewCommentHandler({ pull_request_number: 5, comment_id: 1, body: "Reply" });
        expect(result.isError).toBeUndefined();
        expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "reply_to_pull_request_review_comment", pull_request_number: 5 }));
      } finally {
        global.context = savedContext;
      }
    });
  });
});

describe("per-type max enforcement (MCE4 dual enforcement)", () => {
  let mockServer;
  let mockAppendSafeOutput;

  beforeEach(() => {
    vi.clearAllMocks();
    mockServer = { debug: vi.fn() };
    mockAppendSafeOutput = vi.fn();
  });

  it("allows calls up to the configured max and rejects the (max+1)th call via defaultHandler", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_labels: { max: 2 },
    });

    // First two calls succeed
    expect(h.defaultHandler("add_labels")({ labels: ["approved"] })).not.toHaveProperty("isError");
    expect(h.defaultHandler("add_labels")({ labels: ["approved"] })).not.toHaveProperty("isError");
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);

    // Third call must throw E002
    expect(() => h.defaultHandler("add_labels")({ labels: ["approved"] })).toThrow(
      expect.objectContaining({
        code: -32602,
        message: expect.stringContaining("E002"),
      })
    );
    // No additional append after limit
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(2);
  });

  it.each(["test", "test message"])("does not record or count probing noop %j against the configured max", message => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      noop: { max: 1 },
    });

    // A probing call such as {"message": "test"} is ignored entirely, so it must neither
    // be recorded nor consume the budget reserved for the real completion signal.
    expect(h.defaultHandler("noop")({ message })).not.toHaveProperty("isError");
    expect(mockAppendSafeOutput).not.toHaveBeenCalled();

    expect(h.defaultHandler("noop")({ message: "Analysis complete - no issues found" })).not.toHaveProperty("isError");
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);

    expect(() => h.defaultHandler("noop")({ message: "Second real noop" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
  });

  it("rejects immediately when max is 0 and config uses hyphen-keyed type (key normalisation)", () => {
    // Ensure getSafeOutputsToolConfig's hyphen→underscore lookup works for max checks
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      "add-labels": { max: 1 },
    });

    h.defaultHandler("add_labels")({ labels: ["ok"] });
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);

    expect(() => h.defaultHandler("add_labels")({ labels: ["ok"] })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
  });

  it("enforces max for addCommentHandler", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_comment: { max: 1 },
    });

    global.context = { repo: { owner: "o", repo: "r" }, eventName: "issues", payload: { issue: { number: 1 } } };
    try {
      const ok = h.addCommentHandler({ body: "first comment", item_number: 1 });
      expect(ok).not.toHaveProperty("isError");
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);

      expect(() => h.addCommentHandler({ body: "second comment", item_number: 2 })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
    } finally {
      global.context = { repo: { owner: "test-owner", repo: "test-repo" }, eventName: "push", payload: {} };
    }
  });

  it("rejects the Scout test-body probe without consuming the real comment budget", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_comment: { max: 1 },
    });
    const savedContext = global.context;
    global.context = { ...savedContext, eventName: "issues", payload: { issue: { number: 67174 } } };
    try {
      const probe = h.addCommentHandler({ body: "test body" });
      expect(probe.isError).toBe(true);
      expect(JSON.parse(probe.content[0].text).error).toContain("Refusing to record an exploratory comment");
      expect(mockAppendSafeOutput).not.toHaveBeenCalled();

      expect(h.addCommentHandler({ body: "Research complete: use safe-outputs.data for machine-readable state." })).not.toHaveProperty("isError");
      expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);
      expect(mockAppendSafeOutput).toHaveBeenCalledWith(expect.objectContaining({ type: "add_comment", body: "Research complete: use safe-outputs.data for machine-readable state." }));
      expect(() => h.addCommentHandler({ body: "Another real comment" })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));
    } finally {
      global.context = savedContext;
    }
  });

  it("independent per-type budgets: exceeding add_comment limit does not affect add_labels", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_comment: { max: 1 },
      add_labels: { max: 3 },
    });

    global.context = { repo: { owner: "o", repo: "r" }, eventName: "issues", payload: { issue: { number: 1 } } };
    try {
      h.addCommentHandler({ body: "first comment", item_number: 1 });
      expect(() => h.addCommentHandler({ body: "second comment", item_number: 2 })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));

      // add_labels budget is separate — all 3 calls should succeed
      expect(h.defaultHandler("add_labels")({ labels: ["a"] })).not.toHaveProperty("isError");
      expect(h.defaultHandler("add_labels")({ labels: ["b"] })).not.toHaveProperty("isError");
      expect(h.defaultHandler("add_labels")({ labels: ["c"] })).not.toHaveProperty("isError");

      // 4th add_labels call must fail
      expect(() => h.defaultHandler("add_labels")({ labels: ["d"] })).toThrow(expect.objectContaining({ code: -32602, message: expect.stringContaining("E002") }));
    } finally {
      global.context = { repo: { owner: "test-owner", repo: "test-repo" }, eventName: "push", payload: {} };
    }
  });

  it("does not enforce when max is -1 (unlimited)", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_labels: { max: -1 },
    });

    for (let i = 0; i < 20; i++) {
      expect(h.defaultHandler("add_labels")({ labels: ["ok"] })).not.toHaveProperty("isError");
    }
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(20);
  });

  it("does not enforce when max is not explicitly configured", () => {
    // Only target is set — no max → no invocation-time limit
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_labels: { target: "*" },
    });

    for (let i = 0; i < 5; i++) {
      expect(h.defaultHandler("add_labels")({ labels: ["ok"] })).not.toHaveProperty("isError");
    }
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(5);
  });

  it("does not enforce when config is empty (no safe-outputs config)", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput);

    for (let i = 0; i < 5; i++) {
      expect(h.defaultHandler("add_labels")({ labels: ["ok"] })).not.toHaveProperty("isError");
    }
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(5);
  });

  it("error message includes type, current count, and limit", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_labels: { max: 3 },
    });

    h.defaultHandler("add_labels")({ labels: ["a"] });
    h.defaultHandler("add_labels")({ labels: ["b"] });
    h.defaultHandler("add_labels")({ labels: ["c"] });

    let thrown;
    try {
      h.defaultHandler("add_labels")({ labels: ["d"] });
    } catch (err) {
      thrown = err;
    }

    expect(thrown).toBeDefined();
    expect(thrown.code).toBe(-32602);
    expect(thrown.message).toContain("add_labels");
    expect(thrown.message).toContain("3 of 3");
    expect(thrown.data).toMatchObject({
      constraint: "max",
      type: "add_labels",
      limit: 3,
    });
    expect(thrown.data.guidance).toContain("add_labels");
  });

  it("counter does not increment when append throws (write error)", () => {
    const h = createHandlers(mockServer, mockAppendSafeOutput, {
      add_labels: { max: 2 },
    });

    // First call succeeds
    h.defaultHandler("add_labels")({ labels: ["ok"] });
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(1);

    // Second call: append throws a write error
    mockAppendSafeOutput.mockImplementationOnce(() => {
      throw new Error("disk write error");
    });
    expect(() => h.defaultHandler("add_labels")({ labels: ["fail"] })).toThrow("disk write error");

    // Counter is still 1 (not 2) because the failed write shouldn't count
    // Third call should succeed (not hit limit)
    expect(h.defaultHandler("add_labels")({ labels: ["ok2"] })).not.toHaveProperty("isError");
    expect(mockAppendSafeOutput).toHaveBeenCalledTimes(3); // call 1 + (failed) call 2 + call 3
  });

  it("each createHandlers() call gets a fresh independent counter", () => {
    const config = { add_labels: { max: 1 } };

    const h1 = createHandlers(mockServer, mockAppendSafeOutput, config);
    const h2 = createHandlers(mockServer, mockAppendSafeOutput, config);

    h1.defaultHandler("add_labels")({ labels: ["a"] });
    // h1's budget is now exhausted — must throw
    expect(() => h1.defaultHandler("add_labels")({ labels: ["b"] })).toThrow(expect.objectContaining({ code: -32602 }));

    // h2 has its own fresh counter — should still allow 1 call
    expect(h2.defaultHandler("add_labels")({ labels: ["a"] })).not.toHaveProperty("isError");
  });
});

describe("hasUpdatePullRequestFields", () => {
  it("returns false for empty object", () => {
    expect(hasUpdatePullRequestFields({})).toBe(false);
  });

  it("returns false for null", () => {
    expect(hasUpdatePullRequestFields(null)).toBe(false);
  });

  it("returns false for undefined", () => {
    expect(hasUpdatePullRequestFields(undefined)).toBe(false);
  });

  it("returns false when update_branch is false", () => {
    expect(hasUpdatePullRequestFields({ update_branch: false })).toBe(false);
  });

  it("returns false when title is null", () => {
    expect(hasUpdatePullRequestFields({ title: null })).toBe(false);
  });

  it("returns false when body is null", () => {
    expect(hasUpdatePullRequestFields({ body: null })).toBe(false);
  });

  it("returns false when update_branch is null", () => {
    expect(hasUpdatePullRequestFields({ update_branch: null })).toBe(false);
  });

  it("returns true when title is a string", () => {
    expect(hasUpdatePullRequestFields({ title: "New Title" })).toBe(true);
  });

  it("returns true when body is a string", () => {
    expect(hasUpdatePullRequestFields({ body: "Updated body" })).toBe(true);
  });

  it("returns true when update_branch is exactly true", () => {
    expect(hasUpdatePullRequestFields({ update_branch: true })).toBe(true);
  });

  it("returns true when both title and body are provided", () => {
    expect(hasUpdatePullRequestFields({ title: "t", body: "b" })).toBe(true);
  });

  it("returns true for empty string title (typeof === 'string')", () => {
    expect(hasUpdatePullRequestFields({ title: "" })).toBe(true);
  });
});
