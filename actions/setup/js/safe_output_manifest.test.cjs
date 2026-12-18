// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import path from "path";
import { buildSafeOutputExecutions } from "./safe_output_execution.cjs";
import { normalizeUnifiedSessionEvent } from "./unified_session_payload.cjs";
import {
  MANIFEST_FILE_PATH,
  TEMPORARY_ID_MAP_FILE_PATH,
  SAFE_OUTPUT_ERRORS_FILE_PATH,
  CREATE_ITEM_TYPES,
  NOT_LOGGED_TYPES,
  createManifestLogger,
  ensureManifestExists,
  extractCreatedItemFromResult,
  writeTemporaryIdMapFile,
  writeSafeOutputErrorReport,
  writeMergePullRequestDecision,
  redactManifestValue,
} from "./safe_output_manifest.cjs";

describe("safe_output_manifest", () => {
  let testManifestFile;

  beforeEach(() => {
    const testId = Math.random().toString(36).substring(7);
    testManifestFile = path.resolve(`.test-safe-output-manifest-${testId}/items.jsonl`);
    fs.mkdirSync(path.dirname(testManifestFile), { recursive: true });
  });

  afterEach(() => {
    try {
      const testDir = path.dirname(testManifestFile);
      if (fs.existsSync(testDir)) {
        fs.rmSync(testDir, { recursive: true, force: true });
      }
    } catch (_err) {
      // Ignore cleanup errors
    }
  });

  it("publishes only verified PR artifact metadata through manifest and execution events", () => {
    const type = "create_pull_request_artifact";
    const artifact = { identifier: 3, name: "Checks", artifact_type: "generic", repository: "org/repo", pull_request_number: 4, commit_oid: "a".repeat(40), size_bytes: 42, sha256: "b".repeat(64), outcome: "versioned" };
    const url = "https://github.com/org/repo/pull/4/artifacts/3";
    const privateFields = { content: "PRIVATE", file: "PRIVATE.md", attachments: [{ data: "PRIVATE" }] };
    const result = { success: true, url: `${url}?token=PRIVATE`, artifact: { ...artifact, ...privateFields }, metadata: privateFields, ...privateFields };
    const item = extractCreatedItemFromResult(type, result);
    expect(item).toMatchObject({ repo: "org/repo", number: 4, id: 3, artifact, url });
    if (!item) throw new Error("missing artifact");
    createManifestLogger(testManifestFile)(item);
    const manifest = JSON.parse(fs.readFileSync(testManifestFile, "utf8"));
    const [execution] = buildSafeOutputExecutions([{ type, messageIndex: 1, success: true, result }]);
    const request = normalizeUnifiedSessionEvent({ type: "safe_output.request", data: { type, ...result } });
    expect(request.data).toEqual({ type });
    for (const [eventType, data] of [
      ["safe_output.result", manifest],
      ["safe_output.execution", execution],
    ]) {
      expect(JSON.stringify(data)).not.toContain("PRIVATE");
      expect(normalizeUnifiedSessionEvent({ type: eventType, data }).data).toMatchObject({ type, artifact, url, status: "success" });
    }
    expect(extractCreatedItemFromResult(type, { ...result, staged: true })).toBeNull();
    expect(extractCreatedItemFromResult(type, { ...result, artifact: { identifier: 0 } })).toBeNull();
  });

  it("persists bounded inline PR artifact outcomes with the created pull request", () => {
    const url = "https://github.com/org/repo/pull/4/artifacts/3";
    const result = {
      success: true,
      repo: "org/repo",
      number: 4,
      url: "https://github.com/org/repo/pull/4",
      artifacts: [{ name: "Report", success: true, number: 3, url: `${url}?token=PRIVATE`, content: "PRIVATE" }, { name: "Bad\nName", success: false, number: -1, error: "not published", private: "PRIVATE" }, { toString: null }],
    };
    const item = extractCreatedItemFromResult("create_pull_request", result);
    if (!item) throw new Error("missing pull request");
    expect(item).toMatchObject({
      repo: "org/repo",
      number: 4,
      artifacts: [{ name: "Report", success: true, number: 3, url }, { success: false, error: "not published" }, { success: false }],
    });
    createManifestLogger(testManifestFile)(item);
    expect(fs.readFileSync(testManifestFile, "utf8")).not.toContain("PRIVATE");

    const [execution] = buildSafeOutputExecutions([{ type: "create_pull_request", messageIndex: 0, success: true, result }]);
    expect(execution).toMatchObject({ status: "success", artifacts: item.artifacts });
    expect(normalizeUnifiedSessionEvent({ type: "safe_output.execution", data: execution }).data).toMatchObject({ type: "create_pull_request", status: "success", artifacts: item.artifacts });
  });

  it("redacts a configured secret that extends beyond a built-in token match", () => {
    const secret = `sk-proj-${"a".repeat(64)}${"b".repeat(16)}`;
    expect(redactManifestValue({ message: secret }, [secret])).toEqual({ message: "***REDACTED***" });
  });

  it("redacts an escaped configured secret in a nested JSON string", () => {
    const secret = `ghs_${"a".repeat(40)}"private\\suffix`;
    const message = JSON.stringify({ credential: secret });
    const redacted = redactManifestValue({ message }, [secret]);
    expect(JSON.parse(redacted.message)).toEqual({ credential: "***REDACTED***" });
  });

  it("preserves literal add-mask text in decoded manifest values", () => {
    const message = "Use ::add-mask:: to hide a value";
    expect(redactManifestValue({ message }, [])).toEqual({ message });
  });

  describe("MANIFEST_FILE_PATH", () => {
    it("should be the expected default path", () => {
      expect(MANIFEST_FILE_PATH).toBe("/tmp/gh-aw/safe-output-items.jsonl");
    });

    describe("writeMergePullRequestDecision", () => {
      const headSHA = "a".repeat(40);
      const baseSHA = "b".repeat(40);
      const identity = {
        repository: "owner/repo",
        pull_request_number: 42,
        head_sha: headSHA,
        base_sha: baseSHA,
        evaluated_at: "2026-01-01T00:00:00.000Z",
        revalidated_at: "2026-01-01T00:01:00.000Z",
      };

      it.each(["merged", "blocked", "staged"])("persists redacted %s decision evidence", mode => {
        const secret = "audit-test-secret-value";
        process.env.GH_AW_SECRET_NAMES = "AUDIT_TEST";
        process.env.SECRET_AUDIT_TEST = secret;
        process.env.GITHUB_RUN_ID = "123";
        try {
          writeMergePullRequestDecision(
            {
              success: mode !== "blocked",
              merged: mode === "merged",
              staged: mode === "staged",
              failure_reasons: mode === "blocked" ? [{ code: "required_approval_missing", message: secret }] : [],
              decision_evidence: {
                ...identity,
                data_trust: "untrusted",
                title: "private title",
                labels: { present: [secret] },
                checks: { passing: [{ check_run_id: 1, app_id: 5 }] },
                approval_policy: { approvals: [{ login: "reviewer", review_id: 2, commit_id: headSHA }] },
                revalidation: { private_context: "confidential" },
              },
            },
            0,
            testManifestFile
          );
          const content = fs.readFileSync(testManifestFile, "utf8");
          const entry = JSON.parse(content.trim());
          expect(content).not.toContain(secret);
          expect(entry).toMatchObject({
            data_trust: "untrusted",
            run_id: "123",
            merged: mode === "merged",
            staged: mode === "staged",
            failure_codes: mode === "blocked" ? ["required_approval_missing"] : [],
            decision_evidence: identity,
          });
          expect(entry.decision_evidence).toEqual(identity);
          for (const privateText of ["private title", "reviewer", "private_context", "confidential", "approval_policy", "checks", "labels"]) {
            expect(content).not.toContain(privateText);
          }
          expect(fs.statSync(testManifestFile).mode & 0o777).toBe(0o600);
        } finally {
          delete process.env.GH_AW_SECRET_NAMES;
          delete process.env.SECRET_AUDIT_TEST;
          delete process.env.GITHUB_RUN_ID;
        }
      });

      it("discards oversized and unserializable private evidence without inspecting it", () => {
        const privateEvidence = { labels: ["x".repeat(70000)], cyclic: null, unsupported: 1n };
        privateEvidence.cyclic = privateEvidence;
        writeMergePullRequestDecision({ success: false, decision_evidence: { ...identity, privateEvidence } }, 0, testManifestFile);
        const content = fs.readFileSync(testManifestFile, "utf8");
        expect(Buffer.byteLength(content)).toBeLessThanOrEqual(65537);
        expect(JSON.parse(content).decision_evidence).toEqual(identity);
        expect(JSON.parse(content)).not.toHaveProperty("evidence_truncated");
      });

      it("persists only versioned authorization fingerprints and fixed gate outcomes", () => {
        const authorization = {
          policy_version: 1,
          policy_sha256: "d".repeat(64),
          required_checks: "passed",
          independent_approval: "not_required",
          protected_files: "failed",
          final_revalidation: "not_evaluated",
        };
        writeMergePullRequestDecision({ decision_evidence: { ...identity, authorization: { ...authorization, reviewers: ["private-login"], policy: "private-config" } } }, 0, testManifestFile);
        const content = fs.readFileSync(testManifestFile, "utf8");
        expect(JSON.parse(content).decision_evidence.authorization).toEqual(authorization);
        expect(content).not.toContain("private");
      });

      it.each([
        null,
        [],
        { policy_version: 2 },
        { policy_version: 1, policy_sha256: "private-config" },
        { policy_version: 1, policy_sha256: "d".repeat(64), required_checks: "private-check" },
        { policy_version: 1, policy_sha256: "d".repeat(64), required_checks: "passed", independent_approval: "passed", protected_files: "passed", final_revalidation: "private-context" },
      ])("rejects malformed authorization evidence without publishing context: %j", authorization => {
        expect(() => writeMergePullRequestDecision({ decision_evidence: { authorization } }, 0, testManifestFile)).toThrow("Failed to persist merge pull request decision");
        expect(fs.existsSync(testManifestFile)).toBe(false);
      });

      it("redacts configured secrets even within valid projected identity", () => {
        process.env.GH_AW_SECRET_NAMES = "AUDIT_TEST";
        process.env.SECRET_AUDIT_TEST = headSHA;
        try {
          writeMergePullRequestDecision({ decision_evidence: identity }, 0, testManifestFile);
          const entry = JSON.parse(fs.readFileSync(testManifestFile, "utf8"));
          expect(entry.decision_evidence.head_sha).not.toContain(headSHA);
          expect(entry.decision_evidence.base_sha).toBe(baseSHA);
        } finally {
          delete process.env.GH_AW_SECRET_NAMES;
          delete process.env.SECRET_AUDIT_TEST;
        }
      });

      it.each([
        ["repository", { title: "confidential" }],
        ["repository", "owner/repo\nprivate context"],
        ["repository", "owner/repo\n"],
        ["repository", `${"a".repeat(40)}/repo`],
        ["repository", `owner/${"a".repeat(101)}`],
        ["pull_request_number", "42 confidential"],
        ["pull_request_number", 0],
        ["pull_request_number", 1.5],
        ["pull_request_number", Number.MAX_SAFE_INTEGER + 1],
        ["head_sha", "abc123 private context"],
        ["head_sha", "a".repeat(41)],
        ["head_sha", `${headSHA}\n`],
        ["base_sha", null],
        ["base_sha", { private: "context" }],
        ["evaluated_at", "2026-01-01T00:00:00.000Z private context"],
        ["evaluated_at", "2026-02-30T00:00:00.000Z"],
        ["revalidated_at", ["2026-01-01T00:00:00.000Z"]],
      ])("rejects malformed %s identity without writing arbitrary context", (field, value) => {
        expect(() => writeMergePullRequestDecision({ decision_evidence: { ...identity, [field]: value } }, 0, testManifestFile)).toThrow("Failed to persist merge pull request decision");
        expect(fs.existsSync(testManifestFile)).toBe(false);
      });

      it.each([null, [], "private context"])("rejects a malformed evidence container: %j", decision_evidence => {
        expect(() => writeMergePullRequestDecision({ decision_evidence }, 0, testManifestFile)).toThrow("Failed to persist merge pull request decision");
        expect(fs.existsSync(testManifestFile)).toBe(false);
      });

      it.each([null, "private context", [null], [{ code: "private_context" }], [{ code: { private: "context" } }], Array.from({ length: 101 }, () => ({ code: "required_approval_missing" }))])(
        "rejects malformed, unknown or excessive failure codes: %j",
        failure_reasons => {
          expect(() => writeMergePullRequestDecision({ failure_reasons }, 0, testManifestFile)).toThrow("Failed to persist merge pull request decision");
          expect(fs.existsSync(testManifestFile)).toBe(false);
        }
      );

      it("preserves bounded fixed failure codes without their messages or details", () => {
        const failure_reasons = Array.from({ length: 100 }, () => ({ code: "merge_operation_error", message: "private error", details: { title: "private title" } }));
        writeMergePullRequestDecision({ failure_reasons }, 0, testManifestFile);
        const entry = JSON.parse(fs.readFileSync(testManifestFile, "utf8"));
        expect(entry.failure_codes).toEqual(Array(100).fill("merge_operation_error"));
        expect(entry.decision_evidence).toEqual({});
      });

      it("projects only fixed phases, producer codes and numeric identities from both check evaluation paths", () => {
        const rejection = { code: "required_check_producer_mismatch", check_run_id: 12, expected_app_id: 5, observed_app_id: 999, name: "private check", message: "private error", phase: "private phase" };
        writeMergePullRequestDecision(
          {
            failure_reasons: [{ code: rejection.code }],
            decision_evidence: { ...identity, checks: { producer_rejections: [rejection] }, revalidation: { checks: { producer_rejections: [rejection] } } },
          },
          0,
          testManifestFile
        );
        const content = fs.readFileSync(testManifestFile, "utf8");
        expect(content).not.toContain("private");
        expect(JSON.parse(content).decision_evidence.check_producer_rejections).toEqual(["initial", "revalidation"].map(phase => ({ phase, code: rejection.code, check_run_id: 12, expected_app_id: 5, observed_app_id: 999 })));
      });

      it.each([
        null,
        "private",
        [null],
        [{ code: "private" }],
        [{ code: "required_check_producer_mismatch", check_run_id: "private" }],
        [{ code: "required_check_producer_mismatch", expected_app_id: 0 }],
        [{ code: "required_check_producer_mismatch", observed_app_id: Number.MAX_SAFE_INTEGER + 1 }],
        Array.from({ length: 101 }, () => ({ code: "required_check_producer_missing" })),
      ])("rejects malformed or excessive producer rejections: %j", producer_rejections => {
        expect(() => writeMergePullRequestDecision({ decision_evidence: { checks: { producer_rejections } } }, 0, testManifestFile)).toThrow("Failed to persist merge pull request decision");
        expect(fs.existsSync(testManifestFile)).toBe(false);
      });

      it("accepts SHA-256 revisions and omits unavailable optional identity", () => {
        writeMergePullRequestDecision({ decision_evidence: { head_sha: "c".repeat(64) } }, 0, testManifestFile);
        expect(JSON.parse(fs.readFileSync(testManifestFile, "utf8")).decision_evidence).toEqual({ head_sha: "c".repeat(64) });
      });

      it.each([
        ["GITHUB_RUN_ID", "123 private context"],
        ["GITHUB_RUN_ATTEMPT", "123 private context"],
        ["GITHUB_RUN_ID", "123\n"],
        ["GITHUB_RUN_ATTEMPT", "1".repeat(21)],
      ])("rejects invalid %s: %j", (variable, value) => {
        const previous = process.env[variable];
        process.env[variable] = value;
        try {
          expect(() => writeMergePullRequestDecision({}, 0, testManifestFile)).toThrow("Failed to persist merge pull request decision");
          expect(fs.existsSync(testManifestFile)).toBe(false);
        } finally {
          if (previous === undefined) delete process.env[variable];
          else process.env[variable] = previous;
        }
      });

      it.each([-1, 0.5, Number.MAX_SAFE_INTEGER + 1])("rejects an invalid message index: %s", messageIndex => {
        expect(() => writeMergePullRequestDecision({}, messageIndex, testManifestFile)).toThrow("Failed to persist merge pull request decision");
        expect(fs.existsSync(testManifestFile)).toBe(false);
      });

      it("surfaces persistence failures instead of reporting audit success", () => {
        expect(() => writeMergePullRequestDecision({ success: true }, 0, path.dirname(testManifestFile))).toThrow("Failed to persist merge pull request decision");
      });
    });
  });

  describe("CREATE_ITEM_TYPES", () => {
    it("should include expected create types", () => {
      expect(CREATE_ITEM_TYPES.has("create_issue")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("add_comment")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("create_discussion")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("create_pull_request")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("create_project")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("create_code_scanning_alert")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("autofix_code_scanning_alert")).toBe(true);
      expect(CREATE_ITEM_TYPES.has("create_security_advisory")).toBe(false);
      expect(CREATE_ITEM_TYPES.has("add_security_advisory_comment")).toBe(false);
    });

    it("should not include update/delete types", () => {
      expect(CREATE_ITEM_TYPES.has("update_issue")).toBe(false);
      expect(CREATE_ITEM_TYPES.has("close_issue")).toBe(false);
      expect(CREATE_ITEM_TYPES.has("add_labels")).toBe(false);
      expect(CREATE_ITEM_TYPES.has("noop")).toBe(false);
    });
  });

  describe("NOT_LOGGED_TYPES", () => {
    it("should contain only noop and internal meta types", () => {
      expect(NOT_LOGGED_TYPES.has("noop")).toBe(true);
      expect(NOT_LOGGED_TYPES.has("report_missing_tool")).toBe(true);
      expect(NOT_LOGGED_TYPES.has("report_missing_data")).toBe(true);
      expect(NOT_LOGGED_TYPES.has("report_incomplete")).toBe(true);
    });

    it("should not contain any handler or modification types (all are logged by default)", () => {
      expect(NOT_LOGGED_TYPES.has("create_issue")).toBe(false);
      expect(NOT_LOGGED_TYPES.has("add_labels")).toBe(false);
      expect(NOT_LOGGED_TYPES.has("close_issue")).toBe(false);
      expect(NOT_LOGGED_TYPES.has("update_issue")).toBe(false);
    });

    it("should not contain CREATE_ITEM_TYPES (they are logged)", () => {
      for (const type of CREATE_ITEM_TYPES) {
        expect(NOT_LOGGED_TYPES.has(type)).toBe(false);
      }
    });

    it("should allow custom safe job types to be logged automatically (not in exclusion list)", () => {
      // Custom safe job types are never added to NOT_LOGGED_TYPES so they are always logged
      expect(NOT_LOGGED_TYPES.has("my_custom_job_type")).toBe(false);
      expect(NOT_LOGGED_TYPES.has("deploy_to_staging")).toBe(false);
    });
  });

  describe("createManifestLogger", () => {
    it("should append a JSONL entry when called with a url", () => {
      const log = createManifestLogger(testManifestFile);
      log({
        type: "create_issue",
        url: "https://github.com/owner/repo/issues/1",
        number: 1,
        repo: "owner/repo",
        temporaryId: "aw_abc123",
        before_state: { title: "Before" },
        after_state: { title: "After" },
      });

      const content = fs.readFileSync(testManifestFile, "utf8");
      const lines = content.trim().split("\n");
      expect(lines).toHaveLength(1);

      const entry = JSON.parse(lines[0]);
      expect(entry.type).toBe("create_issue");
      expect(entry.url).toBe("https://github.com/owner/repo/issues/1");
      expect(entry.number).toBe(1);
      expect(entry.repo).toBe("owner/repo");
      expect(entry.temporaryId).toBe("aw_abc123");
      expect(entry.before_state).toEqual({ title: "Before" });
      expect(entry.after_state).toEqual({ title: "After" });
      expect(entry.timestamp).toBeDefined();
      // timestamp should be a valid ISO 8601 string (Date.parse returns NaN for invalid dates)
      expect(Date.parse(entry.timestamp)).not.toBeNaN();
    });

    it("should append a JSONL entry for an item without a url (modification type)", () => {
      const log = createManifestLogger(testManifestFile);
      log({ type: "add_labels", number: 20875 });

      const content = fs.readFileSync(testManifestFile, "utf8");
      const lines = content.trim().split("\n");
      expect(lines).toHaveLength(1);

      const entry = JSON.parse(lines[0]);
      expect(entry.type).toBe("add_labels");
      expect(entry.url).toBeUndefined();
      expect(entry.number).toBe(20875);
      expect(entry.timestamp).toBeDefined();
    });

    it("should append metadata when provided", () => {
      const log = createManifestLogger(testManifestFile);
      log({
        type: "submit_pull_request_review",
        url: "https://github.com/owner/repo/pull/1#pullrequestreview-10",
        number: 1,
        repo: "owner/repo",
        metadata: { review_id: 10, review_event: "APPROVE" },
      });

      const entry = JSON.parse(fs.readFileSync(testManifestFile, "utf8").trim());
      expect(entry.metadata).toEqual({ review_id: 10, review_event: "APPROVE" });
    });

    it("should persist provider-neutral identity and label target details", () => {
      const log = createManifestLogger(testManifestFile);
      log({
        type: "add_labels",
        provider: "github",
        repo: "owner/repo",
        number: 7,
        target: { provider: "github", repository: "owner/repo", number: 7, kind: "pull_request" },
        labels: [{ name: "bug", database_id: 42, node_id: "LA_kwDO" }],
      });

      const entry = JSON.parse(fs.readFileSync(testManifestFile, "utf8").trim());
      expect(entry.target).toEqual({ provider: "github", repository: "owner/repo", number: 7, kind: "pull_request" });
      expect(entry.labels).toEqual([{ name: "bug", database_id: 42, node_id: "LA_kwDO" }]);
    });

    it("should persist label outcomes even when empty", () => {
      const log = createManifestLogger(testManifestFile);
      log({ type: "add_labels", number: 20875, labelsAdded: [], labelsSuggested: [] });

      const content = fs.readFileSync(testManifestFile, "utf8");
      const entry = JSON.parse(content.trim());
      expect(entry.labelsAdded).toEqual([]);
      expect(entry.labelsSuggested).toEqual([]);
    });

    it("should skip null/undefined items", () => {
      const log = createManifestLogger(testManifestFile);
      log(null);
      log(undefined);

      // File is created by createManifestLogger() immediately, but should be empty
      expect(fs.existsSync(testManifestFile)).toBe(true);
      expect(fs.readFileSync(testManifestFile, "utf8")).toBe("");
    });

    it("should omit optional fields when not provided", () => {
      const log = createManifestLogger(testManifestFile);
      log({ type: "create_discussion", url: "https://github.com/owner/repo/discussions/5" });

      const content = fs.readFileSync(testManifestFile, "utf8");
      const entry = JSON.parse(content.trim());
      expect(entry.type).toBe("create_discussion");
      expect(entry.url).toBe("https://github.com/owner/repo/discussions/5");
      expect(entry.number).toBeUndefined();
      expect(entry.repo).toBeUndefined();
      expect(entry.temporaryId).toBeUndefined();
    });

    it("should append multiple entries in JSONL format (one per line)", () => {
      const log = createManifestLogger(testManifestFile);
      log({ type: "create_issue", url: "https://github.com/owner/repo/issues/1", number: 1, repo: "owner/repo" });
      log({ type: "create_issue", url: "https://github.com/owner/repo/issues/2", number: 2, repo: "owner/repo" });
      log({ type: "add_comment", url: "https://github.com/owner/repo/issues/1#issuecomment-123", repo: "owner/repo" });

      const content = fs.readFileSync(testManifestFile, "utf8");
      const lines = content.trim().split("\n");
      expect(lines).toHaveLength(3);

      const entries = lines.map(l => JSON.parse(l));
      expect(entries[0].type).toBe("create_issue");
      expect(entries[0].number).toBe(1);
      expect(entries[1].number).toBe(2);
      expect(entries[2].type).toBe("add_comment");
    });

    it("should write single-line JSON (no formatting) per entry", () => {
      const log = createManifestLogger(testManifestFile);
      log({ type: "create_issue", url: "https://github.com/owner/repo/issues/1", number: 1, repo: "owner/repo" });

      const content = fs.readFileSync(testManifestFile, "utf8");
      const lines = content.split("\n");
      // Two lines: the JSON entry + trailing newline
      expect(lines).toHaveLength(2);
      expect(lines[1]).toBe("");
      // First line should be parseable as a single JSON object
      expect(() => JSON.parse(lines[0])).not.toThrow();
    });

    it("should redact secret values even when JSON-escaped by quotes or backslashes", () => {
      global.core = { info: () => {}, warning: () => {} };
      process.env.GH_AW_SECRET_NAMES = "CUSTOM_TEST";
      process.env.SECRET_CUSTOM_TEST = 'my"secret\\value';

      const log = createManifestLogger(testManifestFile);
      log({ type: "create_issue", url: "https://github.com/owner/repo/issues/1", metadata: { note: 'contains my"secret\\value here' } });

      const content = fs.readFileSync(testManifestFile, "utf8");
      expect(content).not.toContain('my\\"secret\\\\value');
      expect(content).toContain("***REDACTED***");

      delete global.core;
      delete process.env.GH_AW_SECRET_NAMES;
      delete process.env.SECRET_CUSTOM_TEST;
    });

    it("should warn and fall back to minimal fields when redaction fails, without leaking other fields", () => {
      const warnings = [];
      global.core = { info: () => {}, warning: message => warnings.push(message) };

      const log = createManifestLogger(testManifestFile);
      const commitSha = "a".repeat(40);
      const headSha = "b".repeat(40);
      // A circular metadata object makes the recursive redaction walk blow the call
      // stack, forcing the logger's redaction catch branch to run.
      const circular = { secretLookingField: "should-not-leak" };
      circular.self = circular;
      vi.stubEnv("GH_AW_SECRET_NAMES", "CUSTOM_TEST");
      vi.stubEnv("SECRET_CUSTOM_TEST", commitSha);
      try {
        log({
          type: "create_pull_request",
          number: 7,
          provider: "github",
          repo: "owner/repo",
          url: "https://github.com/owner/repo/pull/7",
          head_repo: "owner/fork",
          commit_sha: commitSha,
          head_sha: headSha,
          revision_status: "confirmed",
          metadata: circular,
        });

        const content = fs.readFileSync(testManifestFile, "utf8");
        const entry = JSON.parse(content.trim());
        expect(entry).toEqual({ type: "create_pull_request", provider: "github", number: 7, timestamp: entry.timestamp });
        expect(content).not.toContain(commitSha);
        expect(content).not.toContain("should-not-leak");
        expect(warnings).toHaveLength(1);
        expect(warnings[0]).toContain("create_pull_request");
      } finally {
        vi.unstubAllEnvs();
        delete global.core;
      }
    });

    it("should throw when the manifest file cannot be written", () => {
      // Create a directory where the file should be to force a write error
      fs.mkdirSync(testManifestFile, { recursive: true });

      const log = createManifestLogger(testManifestFile);
      expect(() => log({ type: "create_issue", url: "https://github.com/owner/repo/issues/1" })).toThrow("Failed to write to manifest file");

      // Clean up
      fs.rmSync(testManifestFile, { recursive: true, force: true });
    });
  });

  describe("ensureManifestExists", () => {
    it("preserves executed milestone and pushed commit identities", () => {
      expect(extractCreatedItemFromResult("assign_milestone", { success: true, issue_number: 1, milestone_number: 2 })?.metadata).toEqual({ milestone_number: 2 });
      const commitSha = "a".repeat(40);
      const headSha = "b".repeat(40);
      const result = extractCreatedItemFromResult("push_to_pull_request_branch", {
        success: true,
        number: 1,
        repo: "product/app",
        head_repo: "automation/app-fork",
        commit_sha: commitSha,
        head_sha: headSha,
        revision_status: "confirmed",
        metadata: { note: "kept" },
      });
      expect(result?.metadata).toEqual({ commit_sha: commitSha, note: "kept" });
      expect(result).toMatchObject({ repo: "product/app", head_repo: "automation/app-fork", commit_sha: commitSha, head_sha: headSha, revision_status: "confirmed" });

      const log = createManifestLogger(testManifestFile);
      log(result);
      expect(JSON.parse(fs.readFileSync(testManifestFile, "utf8"))).toMatchObject({
        repo: "product/app",
        head_repo: "automation/app-fork",
        commit_sha: commitSha,
        head_sha: headSha,
        revision_status: "confirmed",
      });
    });

    it("marks an unconfirmed final branch head unavailable without discarding the code commit", () => {
      const commitSha = "a".repeat(40);
      expect(
        extractCreatedItemFromResult("create_pull_request", {
          success: true,
          commit_sha: commitSha,
          revision_status: "unavailable",
        })
      ).toMatchObject({ commit_sha: commitSha, revision_status: "unavailable" });
      expect(
        extractCreatedItemFromResult("create_pull_request", {
          success: true,
          commit_sha: commitSha,
          head_sha: "not-a-full-sha",
          revision_status: "confirmed",
        })
      ).toMatchObject({ commit_sha: commitSha, revision_status: "unavailable" });
      const legacyResult = extractCreatedItemFromResult("push_to_pull_request_branch", { success: true, commit_sha: commitSha });
      expect(legacyResult).not.toHaveProperty("commit_sha");
      expect(legacyResult?.metadata).toEqual({ commit_sha: commitSha });
    });

    it("does not promote a legacy local commit SHA to published revision evidence", () => {
      const localHead = "a".repeat(40);
      const remoteHead = "b".repeat(40);
      const result = extractCreatedItemFromResult("push_to_pull_request_branch", {
        success: true,
        commit_sha: localHead,
        commit_sha_unconfirmed: true,
        head_sha: remoteHead,
        revision_status: "confirmed",
        metadata: { commit_sha: localHead, note: "kept" },
      });
      expect(result).toMatchObject({ head_sha: remoteHead, revision_status: "confirmed" });
      expect(result).not.toHaveProperty("commit_sha");
      expect(result?.metadata).toEqual({ note: "kept" });
    });

    it("preserves the fallback PR head repository without revision evidence", () => {
      const result = extractCreatedItemFromResult("push_to_pull_request_branch", {
        success: true,
        fallback_used: true,
        fallback_type: "pull_request",
        repo: "product/app",
        head_repo: "automation/app-fork",
        pull_request_number: 7,
      });
      expect(result).toMatchObject({ repo: "product/app", head_repo: "automation/app-fork", number: 7 });
      expect(result).not.toHaveProperty("revision_status");
    });

    it("does not infer an omitted or invalid head repository from the target repository", () => {
      for (const head_repo of [undefined, "product", "product/app/extra", "product/app\n"]) {
        const result = extractCreatedItemFromResult("create_pull_request", { success: true, repo: "product/app", head_repo, revision_status: "unavailable" });
        expect(result).toMatchObject({ repo: "product/app", revision_status: "unavailable" });
        expect(result).not.toHaveProperty("head_repo");
      }
    });

    it("should create an empty file if the manifest does not exist", () => {
      expect(fs.existsSync(testManifestFile)).toBe(false);
      ensureManifestExists(testManifestFile);
      expect(fs.existsSync(testManifestFile)).toBe(true);
      expect(fs.readFileSync(testManifestFile, "utf8")).toBe("");
    });

    it("should not overwrite an existing file", () => {
      const content = '{"type":"create_issue","url":"https://github.com/o/r/issues/1","timestamp":"2024-01-01T00:00:00.000Z"}\n';
      fs.writeFileSync(testManifestFile, content);

      ensureManifestExists(testManifestFile);

      expect(fs.readFileSync(testManifestFile, "utf8")).toBe(content);
    });

    it("should throw when the file cannot be created", () => {
      // Use a path under a non-existent directory without creating it
      const badFile = "/tmp/nonexistent-dir-xyz/items.jsonl";
      expect(() => ensureManifestExists(badFile)).toThrow("Failed to create manifest file");
    });
  });

  describe("extractCreatedItemFromResult", () => {
    it("does not count a reused duplicate issue as a new creation", () => {
      expect(extractCreatedItemFromResult("create_issue", { success: true, dropped_duplicate: true, temporaryId: "aw_duplicate", repo: "owner/repo", number: 42, url: "https://github.com/owner/repo/issues/42" })).toBeNull();
    });

    it("persists an explicit create-pull-request fallback issue discriminator", () => {
      const item = extractCreatedItemFromResult("create_pull_request", {
        success: true,
        fallback_used: true,
        issue_number: 42,
        issue_url: "https://github.com/owner/repo/issues/42",
      });
      const log = createManifestLogger(testManifestFile);
      log(item);
      expect(JSON.parse(fs.readFileSync(testManifestFile, "utf8"))).toMatchObject({
        type: "create_pull_request",
        status: "success",
        url: "https://github.com/owner/repo/issues/42",
        number: 42,
        metadata: { fallback_used: true },
      });
    });

    it.each([undefined, false, "true", 1])("does not infer fallback from an issue URL or metadata when fallback_used is %j", fallback_used => {
      const item = extractCreatedItemFromResult("create_pull_request", {
        success: true,
        fallback_used,
        issue_number: 42,
        issue_url: "https://github.com/owner/repo/issues/42",
        metadata: { fallback_used: true, note: "kept" },
      });
      expect(item?.metadata).toEqual({ note: "kept" });
    });

    it.each([123456, "123456"])("preserves dispatched run %s for outcome evaluation", runId => {
      const item = extractCreatedItemFromResult("dispatch_workflow", {
        success: true,
        workflow_name: "worker",
        run_id: runId,
      });
      expect(item?.metadata).toEqual({ run_id: runId });
    });
    it("should extract item from create_issue result", () => {
      const result = { success: true, repo: "owner/repo", number: 42, url: "https://github.com/owner/repo/issues/42", temporaryId: "aw_def456" };
      const item = extractCreatedItemFromResult("create_issue", result);
      expect(item).toEqual({
        type: "create_issue",
        status: "success",
        url: "https://github.com/owner/repo/issues/42",
        number: 42,
        repo: "owner/repo",
        provider: "github",
        target: { provider: "github", repository: "owner/repo", number: 42 },
        temporaryId: "aw_def456",
      });
    });

    it.each([
      ["add_comment", { commentId: 123, itemNumber: 7, repo: "owner/repo" }, { provider: "github", id: 123 }],
      ["jira_create_issue", { provider: "jira", issue_id: "10001", issue_key: "ENG-7" }, { provider: "jira", id: "10001", identifier: "ENG-7" }],
      ["linear_create_issue", { provider: "linear", id: "linear-id", identifier: "ENG-8" }, { provider: "linear", id: "linear-id", identifier: "ENG-8" }],
    ])("should preserve identity for %s", (type, result, expected) => {
      expect(extractCreatedItemFromResult(type, result)).toMatchObject(expected);
    });

    it("preserves the applied project status update identity returned by its handler", () => {
      expect(extractCreatedItemFromResult("create_project_status_update", { success: true, status_update_id: "PVTSU_123", project_id: "PVT_456", status: "ON_TRACK" })).toEqual({
        type: "create_project_status_update",
        status: "success",
        provider: "github",
        id: "PVTSU_123",
      });
    });

    it("preserves the applied autofix resource returned by its handler", () => {
      expect(extractCreatedItemFromResult("autofix_code_scanning_alert", { success: true, alertNumber: 12, autofixUrl: "https://github.com/owner/repo/security/code-scanning/12" })).toEqual({
        type: "autofix_code_scanning_alert",
        status: "success",
        provider: "github",
        url: "https://github.com/owner/repo/security/code-scanning/12",
        number: 12,
        target: { provider: "github", number: 12 },
      });
    });

    it("preserves the created review reply rather than its parent comment identity", () => {
      expect(extractCreatedItemFromResult("reply_to_pull_request_review_comment", { success: true, comment_id: 123, reply_id: 456, reply_url: "https://github.com/owner/repo/pull/7#discussion_r456" })).toEqual({
        type: "reply_to_pull_request_review_comment",
        status: "success",
        provider: "github",
        url: "https://github.com/owner/repo/pull/7#discussion_r456",
        id: 456,
      });
    });

    it("preserves a grouped create-issue comment rather than inventing a newly created issue", () => {
      expect(
        extractCreatedItemFromResult("create_issue", {
          success: true,
          grouped: true,
          repo: "owner/repo",
          number: 12,
          url: "https://github.com/owner/repo/issues/12",
          existingIssueNumber: 12,
          existingIssueUrl: "https://github.com/owner/repo/issues/12",
          commentUrl: "https://github.com/owner/repo/issues/12#issuecomment-456",
        })
      ).toEqual({
        type: "create_issue",
        status: "success",
        provider: "github",
        number: 12,
        repo: "owner/repo",
        target: { provider: "github", repository: "owner/repo", number: 12 },
        url: "https://github.com/owner/repo/issues/12#issuecomment-456",
      });
    });

    it.each(["linear", "jira", "aw.github.com/linear", "custom-tracker"])("should preserve trusted %s connector identity from the runtime result", connector => {
      const item = extractCreatedItemFromResult("connector_add_comment", {
        connector,
        capability: "safe-output/add-comment",
        untrusted: true,
        statusCode: 200,
        data: { provider: "github", connector: "untrusted-response" },
      });
      expect(item).toEqual({ type: "connector_add_comment", provider: connector });
      const log = createManifestLogger(testManifestFile);
      log(item);
      expect(JSON.parse(fs.readFileSync(testManifestFile, "utf8")).provider).toBe(connector);
    });

    it.each([
      [{ provider: "explicit-provider", metadata: { provider: "metadata-provider" } }, "explicit-provider"],
      [{ metadata: { provider: "metadata-provider" } }, "metadata-provider"],
    ])("should prefer explicit provider fields over connector identity: %j", (fields, provider) => {
      const item = extractCreatedItemFromResult("connector_add_comment", {
        success: true,
        connector: "linear",
        target: "ENG-123",
        ...fields,
      });
      expect(item).toMatchObject({ status: "success", provider, target: { provider, identifier: "ENG-123" } });
    });

    it.each([undefined, null, "", false, 123, {}])("should keep the GitHub fallback without a valid connector identity: %j", connector => {
      const item = extractCreatedItemFromResult("jira_create_issue", { success: true, connector });
      expect(item).toMatchObject({ status: "success", provider: "github" });
    });

    it.each(["linear", "jira", "custom-tracker"])("should not record staged %s connector results as applied writes", connector => {
      expect(extractCreatedItemFromResult("connector_add_comment", { success: true, staged: true, connector, url: "https://example.com/item" })).toBeNull();
    });

    it("should preserve an explicitly reported external provider without inferring it from a tool prefix", () => {
      const item = extractCreatedItemFromResult("azure_devops_comment_on_work_item", {
        success: true,
        number: 123,
        metadata: { provider: "azure-devops", project: "my-project", comment_id: 5 },
      });
      expect(item?.provider).toBe("azure-devops");
      expect(item?.provider).not.toBe("azure_devops");
    });

    it("should convert a scalar target (e.g. Linear issue key) into a provider-neutral object", () => {
      const item = extractCreatedItemFromResult("linear_add_comment", {
        provider: "linear",
        success: true,
        id: "comment-1",
        target: "ENG-123",
      });
      expect(item?.target).toEqual({ provider: "linear", identifier: "ENG-123" });
    });

    it("should associate added labels with their target and IDs", () => {
      const item = extractCreatedItemFromResult("add_labels", {
        repo: "owner/repo",
        number: 12,
        contextType: "pull_request",
        labelsAdded: ["bug"],
        labels: [{ name: "bug", database_id: 42 }],
      });

      expect(item).toMatchObject({
        provider: "github",
        target: { provider: "github", repository: "owner/repo", number: 12, kind: "pull_request" },
        labels: [{ name: "bug", database_id: 42 }],
      });
    });

    it("should persist metadata for review lifecycle items", () => {
      const item = extractCreatedItemFromResult("add_reviewer", {
        success: true,
        repo: "owner/repo",
        number: 42,
        metadata: {
          requested_reviewers: ["reviewer1"],
          requested_team_reviewers: ["platform-team"],
        },
      });
      expect(item).toEqual({
        type: "add_reviewer",
        status: "success",
        number: 42,
        repo: "owner/repo",
        provider: "github",
        target: { provider: "github", repository: "owner/repo", number: 42 },
        metadata: {
          requested_reviewers: ["reviewer1"],
          requested_team_reviewers: ["platform-team"],
        },
      });
    });

    it("should extract item from create_project result using projectUrl", () => {
      const result = { success: true, projectUrl: "https://github.com/orgs/owner/projects/5", temporaryId: "aw_proj01" };
      const item = extractCreatedItemFromResult("create_project", result);
      expect(item).not.toBeNull();
      expect(item.url).toBe("https://github.com/orgs/owner/projects/5");
      expect(item.type).toBe("create_project");
    });

    it("should extract item from add_comment result", () => {
      const result = { success: true, commentId: 999, url: "https://github.com/owner/repo/issues/1#issuecomment-999", repo: "owner/repo", itemNumber: 1 };
      const item = extractCreatedItemFromResult("add_comment", result);
      expect(item).not.toBeNull();
      expect(item.url).toBe("https://github.com/owner/repo/issues/1#issuecomment-999");
      expect(item.type).toBe("add_comment");
    });

    it("should return null for excluded types (noop and internal meta types)", () => {
      const result = { success: true, url: "https://github.com/owner/repo/issues/1" };
      expect(extractCreatedItemFromResult("noop", result)).toBeNull();
      expect(extractCreatedItemFromResult("report_missing_tool", result)).toBeNull();
      expect(extractCreatedItemFromResult("report_missing_data", result)).toBeNull();
      expect(extractCreatedItemFromResult("report_incomplete", result)).toBeNull();
    });

    it("should extract item from custom safe job type (generic: any type not excluded is logged)", () => {
      const result = { success: true, number: 42 };
      const item = extractCreatedItemFromResult("my_custom_job_type", result);
      expect(item).not.toBeNull();
      expect(item.type).toBe("my_custom_job_type");
      expect(item.number).toBe(42);
    });

    it("should not record custom action preparation as an applied result", () => {
      expect(extractCreatedItemFromResult("create_issue", { success: true, action_name: "create_issue", payload: "{}" })).toBeNull();
    });

    it("should extract item from add_labels result (modification type without url)", () => {
      const result = {
        success: true,
        number: 20875,
        repo: "owner/repo",
        labelsAdded: ["bug", "cli"],
        labelsSuggested: ["needs-review"],
        contextType: "issue",
        before_state: { labels: ["triage"] },
        after_state: { labels: ["triage", "bug", "cli"] },
      };
      const item = extractCreatedItemFromResult("add_labels", result);
      expect(item).not.toBeNull();
      expect(item.type).toBe("add_labels");
      expect(item.url).toBeUndefined();
      expect(item.number).toBe(20875);
      expect(item.repo).toBe("owner/repo");
      expect(item.labelsAdded).toEqual(["bug", "cli"]);
      expect(item.labelsSuggested).toEqual(["needs-review"]);
      expect(item.before_state).toEqual({ labels: ["triage"] });
      expect(item.after_state).toEqual({ labels: ["triage", "bug", "cli"] });
    });

    it("should defer submit_pull_request_review manifest logging until final review result is available", () => {
      const bufferedResult = { success: true, event: "COMMENT", body_length: 12 };
      expect(extractCreatedItemFromResult("submit_pull_request_review", bufferedResult)).toBeNull();

      const finalizedResult = {
        success: true,
        review_url: "https://github.com/owner/repo/pull/1#pullrequestreview-2",
        pull_request_number: 1,
        repo: "owner/repo",
        before_state: { reviews: [] },
        after_state: { reviews: [{ id: 2, state: "COMMENTED" }] },
      };
      expect(extractCreatedItemFromResult("submit_pull_request_review", finalizedResult)).toEqual({
        type: "submit_pull_request_review",
        status: "success",
        url: "https://github.com/owner/repo/pull/1#pullrequestreview-2",
        number: 1,
        repo: "owner/repo",
        provider: "github",
        target: { provider: "github", repository: "owner/repo", number: 1 },
        before_state: { reviews: [] },
        after_state: { reviews: [{ id: 2, state: "COMMENTED" }] },
      });
    });

    it("should extract item from close_issue result (modification type with url)", () => {
      const result = { success: true, number: 123, url: "https://github.com/owner/repo/issues/123", title: "Test" };
      const item = extractCreatedItemFromResult("close_issue", result);
      expect(item).not.toBeNull();
      expect(item.type).toBe("close_issue");
      expect(item.url).toBe("https://github.com/owner/repo/issues/123");
      expect(item.number).toBe(123);
    });

    it("should return null for staged results (no item actually modified)", () => {
      // Staged results have staged: true — nothing was really changed
      const stagedResult = { success: true, staged: true, previewInfo: { repo: "owner/repo", title: "Test" } };
      expect(extractCreatedItemFromResult("create_issue", stagedResult)).toBeNull();
      expect(extractCreatedItemFromResult("add_comment", stagedResult)).toBeNull();
      expect(extractCreatedItemFromResult("add_labels", stagedResult)).toBeNull();
    });

    it("should return null for staged results even if url is somehow present", () => {
      // Defensive: staged flag takes precedence over any URL
      const stagedResultWithUrl = { success: true, staged: true, url: "https://github.com/owner/repo/issues/1" };
      expect(extractCreatedItemFromResult("create_issue", stagedResultWithUrl)).toBeNull();
    });

    it("should return null for deferred manifest results", () => {
      expect(extractCreatedItemFromResult("submit_pull_request_review", { success: true, deferred_manifest: true })).toBeNull();
      expect(extractCreatedItemFromResult("add_reviewer", { success: true, skipped: true, repo: "owner/repo", number: 42 })).toBeNull();
    });

    it("should return item without url when result has no URL (for logged types)", () => {
      const result = { success: true, repo: "owner/repo", number: 1 };
      const item = extractCreatedItemFromResult("create_issue", result);
      expect(item).not.toBeNull();
      expect(item.url).toBeUndefined();
      expect(item.number).toBe(1);
    });

    it("should return null for null/undefined result", () => {
      expect(extractCreatedItemFromResult("create_issue", null)).toBeNull();
      expect(extractCreatedItemFromResult("create_issue", undefined)).toBeNull();
    });

    it("should omit optional fields when not present in result", () => {
      const result = { success: true, url: "https://github.com/owner/repo/issues/1" };
      const item = extractCreatedItemFromResult("create_issue", result);
      expect(item).not.toBeNull();
      expect(item.number).toBeUndefined();
      expect(item.repo).toBeUndefined();
      expect(item.temporaryId).toBeUndefined();
    });
  });

  describe("TEMPORARY_ID_MAP_FILE_PATH", () => {
    it("should be the expected default path", () => {
      expect(TEMPORARY_ID_MAP_FILE_PATH).toBe("/tmp/gh-aw/temporary-id-map.json");
    });
  });

  describe("writeTemporaryIdMapFile", () => {
    let testTempIdFile;

    beforeEach(() => {
      const testId = Math.random().toString(36).substring(7);
      testTempIdFile = `/tmp/test-temp-id-map-${testId}/temporary-id-map.json`;
    });

    afterEach(() => {
      try {
        const testDir = path.dirname(testTempIdFile);
        if (fs.existsSync(testDir)) {
          fs.rmSync(testDir, { recursive: true, force: true });
        }
      } catch (_err) {
        // Ignore cleanup errors
      }
    });

    it("should write an empty map as pretty-printed JSON", () => {
      writeTemporaryIdMapFile({}, testTempIdFile);

      const content = fs.readFileSync(testTempIdFile, "utf8");
      expect(content).toBe("{}\n");
    });

    it("should write a map with entries as pretty-printed JSON", () => {
      const tempIdMap = {
        aw_abc123: { repo: "owner/repo", number: 42 },
        aw_def456: { repo: "owner/repo", number: 100 },
      };

      writeTemporaryIdMapFile(tempIdMap, testTempIdFile);

      const content = fs.readFileSync(testTempIdFile, "utf8");
      const parsed = JSON.parse(content);
      expect(parsed).toEqual(tempIdMap);
      // Verify pretty-printing (contains newlines and indentation)
      expect(content).toContain("\n");
      expect(content).toContain("  ");
      // Verify trailing newline
      expect(content.endsWith("\n")).toBe(true);
    });

    it("should create parent directories if they do not exist", () => {
      const deepPath = `/tmp/test-temp-id-deep-${Math.random().toString(36).substring(7)}/a/b/c/map.json`;
      writeTemporaryIdMapFile({ aw_test: { repo: "o/r", number: 1 } }, deepPath);

      expect(fs.existsSync(deepPath)).toBe(true);
      const parsed = JSON.parse(fs.readFileSync(deepPath, "utf8"));
      expect(parsed.aw_test).toEqual({ repo: "o/r", number: 1 });

      // Cleanup
      fs.rmSync(path.dirname(deepPath).split("/a/")[0] + "/a", { recursive: true, force: true });
    });

    it("should overwrite an existing file", () => {
      writeTemporaryIdMapFile({ aw_old: { repo: "o/r", number: 1 } }, testTempIdFile);
      writeTemporaryIdMapFile({ aw_new: { repo: "o/r", number: 2 } }, testTempIdFile);

      const parsed = JSON.parse(fs.readFileSync(testTempIdFile, "utf8"));
      expect(parsed.aw_old).toBeUndefined();
      expect(parsed.aw_new).toEqual({ repo: "o/r", number: 2 });
    });

    it("should throw when the file cannot be written", () => {
      // Use a path under /dev/null which is a file, not a directory — mkdirSync fails immediately
      expect(() => writeTemporaryIdMapFile({}, "/dev/null/fake/map.json")).toThrow("Failed to write temporary ID map file");
    });
  });
  describe("writeSafeOutputErrorReport", () => {
    let testErrorsFile;

    beforeEach(() => {
      const testId = Math.random().toString(36).substring(7);
      testErrorsFile = `/tmp/test-safe-output-errors-${testId}/safe-output-errors.json`;
      global.core = {
        info: () => {},
        warning: () => {},
      };
      delete process.env.GH_AW_SECRET_NAMES;
      delete process.env.SECRET_CUSTOM_TEST;
    });

    afterEach(() => {
      try {
        const testDir = path.dirname(testErrorsFile);
        if (fs.existsSync(testDir)) {
          fs.rmSync(testDir, { recursive: true, force: true });
        }
        fs.rmSync("/tmp/gh-aw/mcp-config", { recursive: true, force: true });
      } catch (_err) {
        // Ignore cleanup errors
      }
    });

    it("should be exported with the expected default path", () => {
      expect(SAFE_OUTPUT_ERRORS_FILE_PATH).toBe("/tmp/gh-aw/safe-output-errors.json");
    });

    it("should write structured failure diagnostics", () => {
      writeSafeOutputErrorReport(
        {
          errorCode: "E099",
          message: "1 safe output(s) failed:\n  - create_issue: boom",
          failures: [{ type: "create_issue", errorCode: "E007", error: "boom" }],
        },
        testErrorsFile
      );

      const parsed = JSON.parse(fs.readFileSync(testErrorsFile, "utf8"));
      expect(parsed.status).toBe("failure");
      expect(parsed.errorCode).toBe("E099");
      expect(parsed.message).toContain("create_issue: boom");
      expect(parsed.failures).toEqual([{ type: "create_issue", errorCode: "E007", error: "boom" }]);
      expect(typeof parsed.timestamp).toBe("string");
    });

    it("preserves only bounded flat delivery diagnostics", () => {
      const valid = { event: "x.y", ok: true, n: 2, types: ["a"] };
      writeSafeOutputErrorReport({ failures: [{ type: "claim_delivery", verifier: "recheck_receipt_rejected", diagnostics: valid }] }, testErrorsFile);
      expect(JSON.parse(fs.readFileSync(testErrorsFile, "utf8")).failures[0]).toMatchObject({ verifier: "recheck_receipt_rejected", diagnostics: valid });

      for (const diagnostics of [{ event: "x".repeat(65) }, { event: "x.y", nested: { ok: true } }]) {
        writeSafeOutputErrorReport({ failures: [{ type: "claim_delivery", diagnostics }] }, testErrorsFile);
        expect(JSON.parse(fs.readFileSync(testErrorsFile, "utf8")).failures[0]).not.toHaveProperty("diagnostics");
      }
    });

    it("should default failures to an empty array and create parent directories", () => {
      writeSafeOutputErrorReport({ errorCode: "ERR_VALIDATION", message: "Handler manager failed" }, testErrorsFile);

      const parsed = JSON.parse(fs.readFileSync(testErrorsFile, "utf8"));
      expect(parsed.failures).toEqual([]);
      expect(parsed.message).toBe("Handler manager failed");
    });

    it("should redact credential patterns from the report", () => {
      writeSafeOutputErrorReport({ message: `token ghp_${"a".repeat(36)} leaked` }, testErrorsFile);

      const content = fs.readFileSync(testErrorsFile, "utf8");
      expect(content).not.toContain("ghp_aaaa");
      expect(content).toContain("***REDACTED***");
    });

    it("should redact workflow-configured custom secrets from the report", () => {
      process.env.GH_AW_SECRET_NAMES = "CUSTOM_TEST";
      process.env.SECRET_CUSTOM_TEST = "my-custom-safe-output-secret";

      writeSafeOutputErrorReport({ message: "leaked my-custom-safe-output-secret value" }, testErrorsFile);

      const content = fs.readFileSync(testErrorsFile, "utf8");
      expect(content).not.toContain("my-custom-safe-output-secret");
      expect(content).toContain("***REDACTED***");
    });

    it("should redact MCP gateway bearer tokens and raw credentials from the report", () => {
      const gatewayCredential = "mcp_gateway_token_for_test_123456";
      const bearerValue = "Bearer " + gatewayCredential;
      const gatewayConfigPath = "/tmp/gh-aw/mcp-config/gateway-output.json";
      fs.mkdirSync(path.dirname(gatewayConfigPath), { recursive: true });
      fs.writeFileSync(
        gatewayConfigPath,
        JSON.stringify({
          mcpServers: {
            gateway: {
              headers: {
                Authorization: bearerValue,
              },
            },
          },
        })
      );

      writeSafeOutputErrorReport({ message: `headers: ${bearerValue} and ${gatewayCredential}` }, testErrorsFile);

      const content = fs.readFileSync(testErrorsFile, "utf8");
      expect(content).not.toContain(bearerValue);
      expect(content).not.toContain(gatewayCredential);
      expect(content).toContain("***REDACTED***");
    });

    it("should throw when the file cannot be written", () => {
      expect(() => writeSafeOutputErrorReport({ message: "x" }, "/dev/null/fake/errors.json")).toThrow("Failed to write safe output error report");
    });
  });
});
