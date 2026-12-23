// @ts-check
import { describe, it, expect, vi } from "vitest";
import { createRequire } from "module";

const req = createRequire(import.meta.url);
const { pathExtension, normalizeGitFiles, gitTreeLeaves } = req("./work_queue_adapter_files.cjs");

describe("adapter files", () => {
  it.each([
    ["chart.png", ".png"],
    ["/tmp/dir/chart.PNG", ".PNG"],
    ["archive.tar.gz", ".gz"],
    ["dir.d/file", ""],
    ["noext", ""],
    [".png", ""],
    ["/tmp/.hidden", ""],
    ["..", ""],
    [".", ""],
    ["name.", "."],
    ["...", "."],
    ["", ""],
  ])("pathExtension(%j) = %j", (file, want) => expect(pathExtension(file)).toBe(want));

  it.each([
    ["a.txt", true],
    ["dir/.gİt/a.txt", true],
    [".github/workflows/ci.yml", true],
    ["a/.gitignore", true],
    [".git", false],
    [".GIT/config", false],
    ["dir/.Git/config", false],
    ["dir/.git", false],
    [".git./hooks/post-checkout", false],
    ["a/.git /x", false],
    [".GIT. ./config", false],
    [".git::$INDEX_ALLOCATION/config", false],
    ["GIT~1/config", false],
    ["a/.git.x", true],
    ["a/git~2/x", true],
    [".g\u200cit/config", false],
    ["a/.gi\ufeffT/x", false],
    [".g\u202eit", false],
    [".g\u200dit./hooks/x", false],
    ["a\u200cb.txt", true],
    ["", false],
    ["/a.txt", false],
    ["a//b.txt", false],
    ["a/", false],
    ["./a.txt", false],
    ["a/../b.txt", false],
    ["..", false],
    ["a\\b.txt", false],
    ["a\x00b", false],
    ["a\x7fb", false],
    ["a".repeat(1025), false],
    // The bound is in UTF-8 bytes: 512 two-byte characters fit, 513 do not.
    ["é".repeat(512), true],
    ["é".repeat(513), false],
  ])("prepared path %j valid=%s", (file, valid) => {
    const run = () => normalizeGitFiles([{ path: file, content: "x" }], new Map());
    valid ? expect(run()[0].path).toBe(file) : expect(run).toThrow("Prepared code has an invalid or duplicate file path");
  });

  it("checks prepared files against the base tree", () => {
    const sha = "b".repeat(40);
    const leaves = gitTreeLeaves(
      {
        sha,
        truncated: false,
        tree: [
          { path: "d", mode: "040000", type: "tree", sha },
          { path: "d/a", mode: "100644", type: "blob", sha },
        ],
      },
      sha
    );
    expect([...leaves.keys()]).toEqual(["d/a"]);
    expect(() => gitTreeLeaves({ sha, truncated: false, tree: [{ path: "d/a", mode: "100644", type: "blob", sha }] }, sha)).toThrow("incomplete or undeclared directories");
    expect(normalizeGitFiles([{ path: "d/a", delete: true }], leaves)[0]).toMatchObject({ deleted: true, mode: "100644" });
    expect(() => normalizeGitFiles([{ path: "d", content: "x" }], leaves)).toThrow("conflicts with an existing file or directory");
    expect(() => normalizeGitFiles([{ path: "x", content: "YQ", encoding: "base64" }], leaves)).toThrow("exact canonical base64");
    expect(() => normalizeGitFiles([{ path: "x", delete: true }], leaves)).toThrow("one existing exact base file");
  });
});

const fs = req("node:fs");
const path = req("node:path");
const zlib = req("node:zlib");
const { createHash } = req("node:crypto");
const { executeClaimEffect } = req("./work_queue_effects.cjs");
const { claimNamespace } = req("./work_queue_claim.cjs");
const { decodeStrict, sha256Text } = req("./work_queue_codec.cjs");
const { httpStatus } = req("./work_queue_runtime.cjs");
const { SCENARIO_REPOSITORY, inClaimExecution } = req("./work_queue_scenario.test_helpers.cjs");

/** The hex SHA-256 of text. @param {string} text */
const digest = text => createHash("sha256").update(text).digest("hex");
/** An error's code: a protocol code, a system code or "". @param {unknown} error */
const codeOf = error => (error instanceof Error && "code" in error && typeof error.code === "string" ? error.code : "");

/**
 * @typedef {{dir: string, namespace: string, handle: string, x: any, fake: any, requests: any[]}} Rig
 * @typedef {{
 *   kind: string, adapter?: unknown, config?: string, message?: string | Record<string, unknown>,
 *   env?: Record<string, string>, data?: Record<string, any>, intercept?: (rig: Rig, request: any) => any,
 *   staged?: boolean, ordinal?: number, outputType?: string, prepare?: (rig: Rig) => void,
 *   then?: (rig: Rig, first: any) => Promise<unknown>,
 * }} EffectCase
 */

/**
 * Executes one Claim effect as the worker of the open Claim; %DIR% in config
 * is the step directory. Returns the result or error, the effect records, the
 * API writes and every request the client sent.
 * @param {EffectCase} options
 * @returns {Promise<any>}
 */
async function runEffect({ kind, adapter = null, config = "{}", message = "{}", env, data, intercept, staged = false, ordinal = 0, outputType = "", prepare, then }) {
  /** @type {any[]} */
  const requests = [];
  /** @type {any} */
  let rig;
  /** @type {{records: any[], error: unknown}} */
  const state = { records: [], error: undefined };
  const { value, report } = await inClaimExecution(
    async (x, fake) => {
      rig = { dir: path.dirname(x.runtime.env.RUNNER_TEMP), namespace: claimNamespace(x.identity), handle: x.identity.claim_handle, x, fake, requests };
      prepare?.(rig);
      x.ordinal = ordinal;
      x.outputType = outputType;
      const effect = { kind, adapter, config: decodeStrict(config.replaceAll("%DIR%", rig.dir)), message: typeof message === "string" ? decodeStrict(message) : message, staged };
      try {
        const first = await executeClaimEffect(x, effect);
        return then ? await then(rig, first) : first;
      } catch (error) {
        state.error = error;
        return undefined;
      } finally {
        state.records = x.effectRecords();
      }
    },
    { env, data, intercept: (/** @type {any} */ request) => (requests.push(request), rig && intercept ? intercept(rig, request) : undefined) }
  );
  return { value, error: state.error, records: state.records, writes: report.api_writes, requests, rig };
}

/** @param {any} outcome @param {{code?: string, error?: string, status?: number}} want */
function expectRejected(outcome, { code = "", error, status }) {
  expect(outcome.error).toBeInstanceOf(Error);
  if (status !== undefined) {
    expect(httpStatus(outcome.error)).toBe(status);
    return;
  }
  expect(codeOf(outcome.error)).toBe(code);
  if (error !== undefined) expect(outcome.error.message).toBe(error);
}

/** Writes content at the slash path under the rig directory. @param {Rig} rig @param {string} name @param {string | Buffer} content */
function writeRigFile(rig, name, content) {
  const file = path.join(rig.dir, ...name.split("/"));
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
  return file;
}

/** A gunzipped JSON upload field. @param {any} params @param {string} field */
const gunzipped = (params, field) => params[field].gunzipped;

describe("sarif adapter", () => {
  const CONFIG = `{"target-ref":"refs/heads/main","workflow_filename":"scan"}`;
  const MESSAGE = `{"type":"create_code_scanning_alert","file":"src/a.go","line":3,"column":5,"severity":"info","message":"finding <x> & y"}`;
  const REVISION = "c".repeat(40);

  it.each([
    ["absent falls back", {}, 7],
    ["null falls back", { max: null }, 7],
    ["empty string falls back", { max: "" }, 7],
    ["zero number falls back", { max: 0 }, 7],
    ["decimal string", { max: "12" }, 12],
    ["zero string is zero", { max: "0" }, 0],
    ["negative string", { max: "-3" }, -3],
    ["json number", { max: 5 }, 5],
    ["largest safe integer string", { max: "9007199254740991" }, 9007199254740991],
    ["non-decimal string", { max: "abc" }, null],
    ["fractional string", { max: "1.5" }, null],
    ["padded string", { max: " 4" }, null],
    ["string beyond safe range", { max: "9007199254740992" }, null],
    ["number beyond safe range", { max: 9007199254740992 }, null],
    ["fractional number", { max: 2.5 }, null],
    ["boolean", { max: true }, null],
    ["array", { max: [1] }, null],
  ])("configNumber: %s", (_, config, want) => {
    expect(req("./work_queue_adapters.cjs").configNumber(config, "max", 7)).toBe(want);
  });

  it("uploads one finding", async () => {
    const outcome = await runEffect({ kind: "sarif", config: CONFIG, message: MESSAGE });
    expect(outcome.error).toBeUndefined();
    expect(outcome.value).toEqual({ success: true, sarif_id: "sarif-1", repo: SCENARIO_REPOSITORY, ref: "refs/heads/main", commit_sha: REVISION });
    expect(outcome.writes).toHaveLength(1);
    const [write] = outcome.writes;
    expect([write.method, write.route]).toEqual(["POST", "/repos/owner/repo/code-scanning/sarifs"]);
    expect(write.params).toMatchObject({ commit_sha: REVISION, ref: "refs/heads/main", tool_name: "GitHub Agentic Workflows Security Scanner", validate: true });
    const text = gunzipped(write.params, "sarif");
    const report = JSON.parse(text);
    expect(report.version).toBe("2.1.0");
    expect(report.runs).toHaveLength(1);
    const [run] = report.runs;
    expect(run.tool.driver.name).toBe("GitHub Agentic Workflows Security Scanner");
    expect(run.automationDetails.id).toBe(`gh-aw/claims/${outcome.rig.namespace}/1`);
    expect(run.results).toHaveLength(1);
    const [finding] = run.results;
    expect([finding.ruleId, finding.level, finding.message.text]).toEqual(["scan-security-finding", "note", "finding <x> & y"]);
    expect(finding.locations).toHaveLength(1);
    const location = finding.locations[0].physicalLocation;
    expect([location.artifactLocation.uri, location.region.startLine, location.region.startColumn]).toEqual(["src/a.go", 3, 5]);
    expect(text).toContain(`"finding <x> & y"`);
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0]).toMatchObject({ kind: "sarif", outcome: "succeeded" });
    expect(outcome.records[0]).not.toHaveProperty("status");
  });

  it("applies a custom driver, rule suffix and defaults", async () => {
    const outcome = await runEffect({
      kind: "sarif",
      config: `{"target-ref":"refs/tags/v1","driver":"Custom Scanner","max":"4"}`,
      message: `{"type":"create_code_scanning_alert","file":"a.go","line":1,"severity":"warning","message":"m","ruleIdSuffix":"xss"}`,
      ordinal: 4,
    });
    expect(outcome.error).toBeUndefined();
    expect(outcome.value.ref).toBe("refs/tags/v1");
    const params = outcome.writes[0].params;
    expect(params.tool_name).toBe("Custom Scanner");
    const [run] = JSON.parse(gunzipped(params, "sarif")).runs;
    expect(run.automationDetails.id).toBe(`gh-aw/claims/${outcome.rig.namespace}/4`);
    expect([run.results[0].ruleId, run.results[0].level, run.results[0].locations[0].physicalLocation.region.startColumn]).toEqual(["workflow-xss", "warning", 1]);
  });

  it("records a pending upload as unverified", async () => {
    const outcome = await runEffect({ kind: "sarif", config: CONFIG, message: MESSAGE, data: { sarif: { status: "pending" } } });
    expect(outcome.value.sarif_id).toBe("sarif-1");
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0].status).toBe("unverified");
  });

  it("returns a staged preview before the limit and finding checks", async () => {
    const outcome = await runEffect({ kind: "sarif", config: `{"target-ref":"refs/heads/main","max":"abc"}`, message: `{"type":"create_code_scanning_alert","file":"../a.go"}`, staged: true });
    expect(outcome.value).toEqual({ success: true, staged: true, claim_handle: outcome.rig.handle });
    expect(outcome.writes).toEqual([]);
    expect(outcome.records).toEqual([]);
  });

  const DESTINATION = "Queue code scanning requires its trusted repository destination";
  const TRUSTED = "Queue code scanning requires a trusted ref and immutable native revision";
  const LIMIT = "Queue code scanning exceeds the trusted per-Claim limit";
  const MALFORMED = "Queue code scanning finding is malformed";
  /** @param {string} fields */
  const finding = fields => `{"type":"create_code_scanning_alert","file":"src/a.go","line":3,"severity":"error","message":"m"${fields}}`;
  /** @param {string} file @param {string} line @param {string} severity @param {string} text */
  const alert = (file, line, severity, text) => `{"type":"create_code_scanning_alert","file":${JSON.stringify(file)},"line":${line},"severity":"${severity}","message":"${text}"}`;
  it.each([
    ["invalid target repository", { config: `{"target-repo":"not a repo","target-ref":"refs/heads/main"}` }, DESTINATION, 0],
    ["invalid job repository", { env: { GITHUB_REPOSITORY: "owner" }, config: `{"target-ref":"refs/heads/main"}` }, DESTINATION, 0],
    ["missing target ref", { config: `{}` }, TRUSTED, 0],
    ["untrusted ref", { config: `{"target-ref":"refs/pull/1/merge"}` }, TRUSTED, 0],
    ["non-string ref", { config: `{"target-ref":1}` }, TRUSTED, 0],
    ["mutable revision", { env: { GITHUB_SHA: "main" }, config: CONFIG }, TRUSTED, 0],
    ["explicit repository conflict", { config: CONFIG, message: finding(`,"repo":"other/repo"`) }, "Queue code scanning explicit repository conflicts with its trusted adapter", 0],
    ["non-decimal max", { config: `{"target-ref":"refs/heads/main","max":"abc"}` }, LIMIT, 0],
    ["max beyond safe range", { config: `{"target-ref":"refs/heads/main","max":"9007199254740992"}` }, LIMIT, 0],
    ["negative max", { config: `{"target-ref":"refs/heads/main","max":-1}` }, LIMIT, 0],
    ["ordinal beyond max", { config: `{"target-ref":"refs/heads/main","max":2}`, ordinal: 3 }, LIMIT, 0],
    ["ordinal beyond default max", { config: CONFIG, ordinal: 129 }, LIMIT, 0],
    ["traversing file", { config: CONFIG, message: alert("../a.go", "3", "error", "m") }, MALFORMED, 0],
    ["absolute file", { config: CONFIG, message: alert("/a.go", "3", "error", "m") }, MALFORMED, 0],
    ["backslash file", { config: CONFIG, message: alert("a\\b.go", "3", "error", "m") }, MALFORMED, 0],
    ["zero line", { config: CONFIG, message: alert("a.go", "0", "error", "m") }, MALFORMED, 0],
    ["unknown severity", { config: CONFIG, message: alert("a.go", "1", "critical", "m") }, MALFORMED, 0],
    ["empty text", { config: CONFIG, message: alert("a.go", "1", "error", "") }, MALFORMED, 0],
    ["text too long", { config: CONFIG, message: alert("a.go", "1", "error", "x".repeat(2049)) }, MALFORMED, 0],
    ["zero column", { config: CONFIG, message: finding(`,"column":0`) }, MALFORMED, 0],
    ["ref moved", { env: { GITHUB_SHA: "d".repeat(40) }, config: CONFIG }, "Trusted code scanning ref differs from the immutable worker revision", 0],
    [
      "upload without receipt",
      { config: CONFIG, intercept: (/** @type {Rig} */ _, /** @type {any} */ r) => (r.method === "POST" && r.path === "/repos/owner/repo/code-scanning/sarifs" ? [202, {}] : undefined) },
      "Queue code scanning has no exact service receipt",
      1,
    ],
    ["processing failed", { config: CONFIG, data: { sarif: { status: "failed" } } }, "Queue code scanning SARIF sarif-1 failed processing", 1],
    [
      "processing errors",
      {
        config: CONFIG,
        intercept: (/** @type {Rig} */ _, /** @type {any} */ r) => (r.method === "GET" && r.path === "/repos/owner/repo/code-scanning/sarifs/sarif-1" ? [200, { processing_status: "complete", errors: ["bad location"] }] : undefined),
      },
      "Queue code scanning SARIF sarif-1 failed processing",
      1,
    ],
  ])("rejects %s", async (_, /** @type {Partial<EffectCase>} */ options, error, writes) => {
    const outcome = await runEffect({ kind: "sarif", message: finding(""), ...options });
    expectRejected(outcome, { error });
    expect(outcome.writes).toHaveLength(writes);
  });

  it("keeps a failed upload as an attempted effect", async () => {
    const outcome = await runEffect({
      kind: "sarif",
      config: CONFIG,
      message: MESSAGE,
      intercept: (_, r) => (r.method === "POST" && r.path === "/repos/owner/repo/code-scanning/sarifs" ? [403, { message: "Advanced Security must be enabled" }] : undefined),
    });
    expectRejected(outcome, { status: 403 });
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0].outcome).toBe("unknown");
  });
});

describe("code coverage adapter", () => {
  const CONFIG = `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage"}`;
  const MESSAGE = `{"type":"upload_code_coverage","file":"lcov.info","language":"go","label":"unit"}`;
  const REPORT = "TN:\nSF:a.go\nend_of_record\n";
  /** @param {Rig} rig @param {string} file */
  const reportPath = (rig, file) => `coverage/claims/${rig.namespace}/${file}`;
  /** @param {Rig} rig */
  const stageReport = rig => writeRigFile(rig, reportPath(rig, "lcov.info"), REPORT);
  /** @param {string} status @param {unknown} [errors] */
  const reportStatus = (status, errors) => (/** @type {Rig} */ _, /** @type {any} */ r) =>
    r.method === "GET" && r.path === "/repos/owner/repo/code-coverage/reports/report-1" ? [200, { processing_status: status, ...(errors ? { errors } : {}) }] : undefined;

  it("uploads a report", async () => {
    const outcome = await runEffect({ kind: "code_coverage", config: CONFIG, message: MESSAGE, prepare: stageReport, intercept: reportStatus("succeeded") });
    expect(outcome.error).toBeUndefined();
    const revision = "c".repeat(40);
    expect(outcome.value).toEqual({ success: true, report_id: "report-1", repo: SCENARIO_REPOSITORY, ref: "refs/heads/main", commit_sha: revision, sha256: digest(REPORT) });
    expect(outcome.writes).toHaveLength(1);
    const [write] = outcome.writes;
    expect([write.method, write.route]).toEqual(["PUT", "/repos/owner/repo/code-coverage/report"]);
    expect(write.params).toMatchObject({ commit_oid: revision, ref: "refs/heads/main", language_name: "go", label: `unit/claim/${outcome.rig.namespace}`, coverage_report: { gunzipped: REPORT } });
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0]).toMatchObject({ kind: "code_coverage", outcome: "succeeded" });
    expect(outcome.records[0]).not.toHaveProperty("status");
  });

  it("reads the report under RUNNER_TEMP and marks a processing report unverified", async () => {
    const outcome = await runEffect({
      kind: "code_coverage",
      config: `{"target-ref":"refs/heads/main"}`,
      message: `{"type":"upload_code_coverage","file":"cover.out","language":"go","label":"unit"}`,
      prepare: rig => writeRigFile(rig, `runner/gh-aw/safeoutputs/upload-code-coverage/claims/${rig.namespace}/cover.out`, "mode: set\n"),
    });
    expect(outcome.error).toBeUndefined();
    expect(outcome.value.report_id).toBe("report-1");
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0].status).toBe("unverified");
  });

  it("returns a staged preview before the limit, metadata and file checks", async () => {
    const outcome = await runEffect({ kind: "code_coverage", config: `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage","max":"x"}`, message: `{"type":"upload_code_coverage","file":"missing.info"}`, staged: true });
    expect(outcome.value).toEqual({ success: true, staged: true, claim_handle: outcome.rig.handle });
    expect(outcome.writes).toEqual([]);
  });

  const TRUSTED = "Queue coverage requires a trusted ref and immutable native revision";
  const MAXIMUM = "Queue coverage exceeds its trusted per-Claim maximum";
  const METADATA = "Queue coverage requires declared isolated report metadata";
  const BOUNDED = "Queue coverage report is not a bounded isolated regular file";
  /** @param {string} file @param {string} language @param {string} label */
  const metadata = (file, language, label) => JSON.stringify({ type: "upload_code_coverage", file, language, label });
  it.each([
    ["invalid repository", { env: { GITHUB_REPOSITORY: "owner" } }, { error: "Queue coverage requires its trusted native repository" }, 0],
    ["missing target ref", { config: `{"coverage-dir":"%DIR%/coverage"}` }, { error: TRUSTED }, 0],
    ["untrusted ref", { config: `{"target-ref":"main","coverage-dir":"%DIR%/coverage"}` }, { error: TRUSTED }, 0],
    ["mutable revision", { env: { GITHUB_SHA: "HEAD" } }, { error: TRUSTED }, 0],
    [
      "explicit repository conflict",
      { message: `{"type":"upload_code_coverage","file":"lcov.info","language":"go","label":"unit","repo":"other/repo"}` },
      { error: "Queue coverage explicit repository conflicts with its trusted adapter" },
      0,
    ],
    ["non-decimal max", { config: `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage","max":"one"}` }, { error: MAXIMUM }, 0],
    ["negative max", { config: `{"target-ref":"refs/heads/main","coverage-dir":"%DIR%/coverage","max":"-1"}` }, { error: MAXIMUM }, 0],
    ["ordinal beyond default max", { ordinal: 2 }, { error: MAXIMUM }, 0],
    ["nested file", { message: metadata("dir/lcov.info", "go", "unit") }, { error: METADATA }, 0],
    ["parent file", { message: metadata("..", "go", "unit") }, { error: METADATA }, 0],
    ["control character file", { message: metadata("a\u0001.info", "go", "unit") }, { error: METADATA }, 0],
    ["file name too long", { message: metadata("f".repeat(257), "go", "unit") }, { error: METADATA }, 0],
    ["missing language", { message: metadata("lcov.info", "", "unit") }, { error: METADATA }, 0],
    ["language too long", { message: metadata("lcov.info", "g".repeat(129), "unit") }, { error: METADATA }, 0],
    ["missing label", { message: metadata("lcov.info", "go", "") }, { error: METADATA }, 0],
    ["label too long", { message: metadata("lcov.info", "go", "l".repeat(129)) }, { error: METADATA }, 0],
    ["missing report", { prepare: (/** @type {Rig} */ rig) => fs.mkdirSync(path.join(rig.dir, ...reportPath(rig, "").split("/")), { recursive: true }) }, { code: "ENOENT" }, 0],
    [
      "symlinked report",
      {
        prepare: (/** @type {Rig} */ rig) => {
          const target = writeRigFile(rig, reportPath(rig, "real.info"), REPORT);
          fs.symlinkSync(target, path.join(path.dirname(target), "lcov.info"));
        },
      },
      { code: "claim_scope_invalid", error: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: artifact file redirects or escapes its original Claim namespace" },
      0,
    ],
    ["directory report", { prepare: (/** @type {Rig} */ rig) => fs.mkdirSync(path.join(rig.dir, ...reportPath(rig, "lcov.info").split("/")), { recursive: true }) }, { error: BOUNDED }, 0],
    ["hard-linked report", { prepare: (/** @type {Rig} */ rig) => fs.linkSync(stageReport(rig), path.join(rig.dir, "elsewhere.info")) }, { error: BOUNDED }, 0],
    ["oversized report", { prepare: (/** @type {Rig} */ rig) => fs.truncateSync(writeRigFile(rig, reportPath(rig, "lcov.info"), ""), req("./work_queue_runtime_schema.cjs").LIMITS.coverageReportBytes + 1) }, { error: BOUNDED }, 0],
    ["ref moved", { env: { GITHUB_SHA: "d".repeat(40) } }, { error: "Trusted coverage target differs from the immutable worker revision" }, 0],
    [
      "upload without receipt",
      { intercept: (/** @type {Rig} */ _, /** @type {any} */ r) => (r.method === "PUT" && r.path === "/repos/owner/repo/code-coverage/report" ? [201, { id: "not a receipt" }] : undefined) },
      { error: "Queue coverage has no exact service upload receipt" },
      1,
    ],
    ["processing failed", { intercept: reportStatus("failed") }, { error: "Queue coverage report report-1 failed processing" }, 1],
    ["processing errors", { intercept: reportStatus("succeeded", ["parse"]) }, { error: "Queue coverage report report-1 failed processing" }, 1],
  ])("rejects %s", async (_, /** @type {Partial<EffectCase>} */ options, want, writes) => {
    const outcome = await runEffect({ kind: "code_coverage", config: CONFIG, message: MESSAGE, prepare: stageReport, ...options });
    expectRejected(outcome, want);
    expect(outcome.writes).toHaveLength(writes);
  });
});

describe("upload_asset adapter", () => {
  const CONFIG = `{"assets-dir":"%DIR%/assets"}`;
  const SOURCE = "/tmp/chart.png";
  const MESSAGE = `{"type":"upload_asset","path":"/tmp/chart.png"}`;
  /** Stages the asset of source, named by its digest and lower-cased extension. @param {Rig} rig @param {string} source @param {string} extension @param {string} content */
  const stage = (rig, source, extension, content) => writeRigFile(rig, `assets/claims/${rig.namespace}/${sha256Text(source)}${extension}`, content);
  /** The fake's tree of commit as path → blob content. @param {Rig} rig @param {string} commit */
  const treeOf = (rig, commit) => {
    const { blobs, trees, commits } = rig.fake.objects();
    return Object.fromEntries(trees.get(commits.get(commit).tree).map((/** @type {any} */ entry) => [entry.path, blobs.get(entry.sha)]));
  };

  it("publishes on a new and then an existing branch", async () => {
    const first = "PNGDATA";
    const second = "JPEGDATA";
    /** @type {any} */
    const seen = {};
    const outcome = await runEffect({
      kind: "upload_asset",
      config: CONFIG,
      message: MESSAGE,
      env: { GH_AW_WORKFLOW_ID: "scenario" },
      prepare: rig => {
        stage(rig, SOURCE, ".png", first);
        stage(rig, "/tmp/Photo.JPG", ".jpg", second);
      },
      intercept: (rig, request) => {
        const branch = `assets/scenario-claims/${rig.namespace}`;
        if (request.method !== "PATCH" || request.path !== `/repos/owner/repo/git/refs/${encodeURIComponent(`heads/${branch}`)}`) return undefined;
        rig.fake.refs().set(`heads/${branch}`, request.body.sha);
        return [200, { ref: `refs/heads/${branch}`, object: { sha: request.body.sha } }];
      },
      then: async (rig, result) => {
        const branch = `assets/scenario-claims/${rig.namespace}`;
        seen.first = result;
        seen.firstCommit = rig.fake.refs().get(`heads/${branch}`);
        seen.firstTree = treeOf(rig, seen.firstCommit);
        seen.firstParents = rig.fake.objects().commits.get(seen.firstCommit).parents;
        seen.firstMessage = rig.fake.objects().commits.get(seen.firstCommit).message;
        rig.x.ordinal = 2;
        const effect = { kind: "upload_asset", adapter: null, config: decodeStrict(CONFIG.replaceAll("%DIR%", rig.dir)), message: { type: "upload_asset", path: "/tmp/Photo.JPG", sha: digest(second) }, staged: false };
        const next = await executeClaimEffect(rig.x, effect);
        seen.secondHead = rig.fake.refs().get(`heads/${branch}`);
        seen.secondTree = treeOf(rig, next.commit);
        seen.secondParents = rig.fake.objects().commits.get(next.commit).parents;
        return next;
      },
    });
    expect(outcome.error).toBeUndefined();
    const { namespace, handle } = outcome.rig;
    const branch = `assets/scenario-claims/${namespace}`;
    const firstPath = `claims/${namespace}/${digest(first)}.png`;
    expect(seen.firstCommit).toBeTruthy();
    expect(seen.first).toEqual({ success: true, repo: SCENARIO_REPOSITORY, branch, path: firstPath, sha: digest(first), commit: seen.firstCommit, url: `https://github.com/${SCENARIO_REPOSITORY}/blob/${branch}/${firstPath}?raw=true` });
    expect(seen.firstTree).toEqual({ [firstPath]: first });
    expect(seen.firstParents).toEqual([]);
    expect(seen.firstMessage).toBe(`Publish Claim ${handle} asset ${digest(first)}`);
    const result = outcome.value;
    const secondPath = `claims/${namespace}/${digest(second)}.jpg`;
    expect(result.path).toBe(secondPath);
    expect(seen.secondHead).toBe(result.commit);
    expect(seen.secondParents).toEqual([seen.firstCommit]);
    expect(seen.secondTree).toEqual({ [firstPath]: first, [secondPath]: second });
    expect(outcome.writes).toEqual([{ method: "PATCH", route: `/repos/owner/repo/git/refs/${encodeURIComponent(`heads/${branch}`)}`, params: { sha: result.commit, force: false } }]);
  });

  it("normalizes a configured branch and honors configured extensions", async () => {
    const outcome = await runEffect({
      kind: "upload_asset",
      config: `{"assets-dir":"%DIR%/assets","branch":"assets/My Branch!!","allowed-exts":[".gif",1],"max-size":"1","max":"3","target-repo":"owner/repo"}`,
      message: `{"type":"upload_asset","path":"/tmp/anim.gif"}`,
      prepare: rig => stage(rig, "/tmp/anim.gif", ".gif", "GIF89a"),
    });
    expect(outcome.error).toBeUndefined();
    expect(outcome.value).toMatchObject({ branch: `assets/My-Branch-claims/${outcome.rig.namespace}`, path: `claims/${outcome.rig.namespace}/${digest("GIF89a")}.gif` });
  });

  it("returns a staged preview before the limit, extension and file checks", async () => {
    const outcome = await runEffect({ kind: "upload_asset", config: `{"assets-dir":"%DIR%/assets","max":"x"}`, message: `{"type":"upload_asset","path":"/tmp/missing.exe"}`, staged: true });
    expect(outcome.value).toEqual({ success: true, staged: true, claim_handle: outcome.rig.handle });
    expect(outcome.writes).toEqual([]);
    expect(outcome.rig.fake.refs().get(`heads/assets/work-queue-claims/${outcome.rig.namespace}`)).toBeUndefined();
  });

  const MAXIMUM = "Queue asset output exceeds its trusted per-Claim maximum";
  const EXTENSION = "Queue asset extension is outside the trusted adapter policy";
  it.each([
    ["invalid target repository", { config: `{"assets-dir":"%DIR%/assets","target-repo":"a/b/c"}` }, { error: "Queue asset requires its trusted repository destination" }],
    ["explicit repository conflict", { message: `{"type":"upload_asset","path":"/tmp/chart.png","repo":"other/repo"}` }, { error: "Queue asset explicit repository conflicts with its trusted adapter" }],
    ["non-decimal max", { config: `{"assets-dir":"%DIR%/assets","max":"ten"}` }, { error: MAXIMUM }],
    ["zero max string", { config: `{"assets-dir":"%DIR%/assets","max":"0"}` }, { error: MAXIMUM }],
    ["ordinal beyond default max", { ordinal: 11 }, { error: MAXIMUM }],
    ["missing source path", { message: `{"type":"upload_asset"}` }, { error: "Queue asset requires its original staged source path" }],
    ["extension outside default policy", { message: `{"type":"upload_asset","path":"/tmp/chart.gif"}` }, { error: EXTENSION }],
    ["extensionless source", { message: `{"type":"upload_asset","path":"/tmp/.png"}` }, { error: EXTENSION }],
    ["extension outside configured policy", { config: `{"assets-dir":"%DIR%/assets","allowed-exts":[".svg"]}` }, { error: EXTENSION }],
    ["missing staged file", { prepare: (/** @type {Rig} */ rig) => fs.mkdirSync(path.join(rig.dir, "assets", "claims", rig.namespace), { recursive: true }) }, { code: "ENOENT" }],
    [
      "symlinked staged file",
      {
        prepare: (/** @type {Rig} */ rig) => {
          const target = writeRigFile(rig, `assets/claims/${rig.namespace}/other.png`, "PNGDATA");
          fs.symlinkSync(target, path.join(path.dirname(target), `${sha256Text(SOURCE)}.png`));
        },
      },
      { code: "claim_scope_invalid", error: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: artifact file redirects or escapes its original Claim namespace" },
    ],
    ["non-decimal max size", { config: `{"assets-dir":"%DIR%/assets","max-size":"big"}` }, { code: "ERR_VALIDATION", error: "ERR_VALIDATION: Invalid asset maximum size" }],
    ["negative max size", { config: `{"assets-dir":"%DIR%/assets","max-size":-1}` }, { code: "ERR_VALIDATION", error: "ERR_VALIDATION: Invalid asset maximum size" }],
    [
      "asset above max size",
      { config: `{"assets-dir":"%DIR%/assets","max-size":1}`, prepare: (/** @type {Rig} */ rig) => stage(rig, SOURCE, ".png", "p".repeat(1025)) },
      { code: "ERR_VALIDATION", error: "ERR_VALIDATION: Asset exceeds maximum allowed size 1 KB" },
    ],
    [
      "hard-linked staged file",
      { prepare: (/** @type {Rig} */ rig) => fs.linkSync(stage(rig, SOURCE, ".png", "PNGDATA"), path.join(rig.dir, "elsewhere.png")) },
      { code: "ERR_VALIDATION", error: "ERR_VALIDATION: Asset must be an isolated regular file" },
    ],
    [
      "directory staged file",
      { prepare: (/** @type {Rig} */ rig) => fs.mkdirSync(path.join(rig.dir, "assets", "claims", rig.namespace, `${sha256Text(SOURCE)}.png`), { recursive: true }) },
      { code: "ERR_VALIDATION", error: "ERR_VALIDATION: Asset must be an isolated regular file" },
    ],
    ["declared digest differs", { message: `{"type":"upload_asset","path":"/tmp/chart.png","sha":"${"0".repeat(64)}"}` }, { error: "Queue asset staged content differs from its declared digest" }],
    ["new branch outside assets namespace", { config: `{"assets-dir":"%DIR%/assets","branch":"uploads"}` }, { error: "Only the approved assets/ namespace can create a new asset branch" }],
    [
      "branch lookup failure",
      {
        intercept: (/** @type {Rig} */ rig, /** @type {any} */ r) =>
          r.method === "GET" && decodeURIComponent(r.path) === `/repos/owner/repo/git/ref/heads/assets/work-queue-claims/${rig.namespace}` ? [500, { message: "boom" }] : undefined,
      },
      { status: 500 },
    ],
  ])("rejects %s", async (_, /** @type {Partial<EffectCase>} */ options, want) => {
    const outcome = await runEffect({ kind: "upload_asset", config: CONFIG, message: MESSAGE, prepare: rig => stage(rig, SOURCE, ".png", "PNGDATA"), ...options });
    expectRejected(outcome, want);
    expect(outcome.writes).toEqual([]);
    expect(outcome.records).toEqual([]);
  });
});

describe("git_tree adapter", () => {
  const MEMORY = `{"mode":"script","effect-type":"git_tree","target-repo":"owner/repo","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"memory.json","branch-prefix":"memory/claims-test"}}`;
  const CODE = `{"mode":"prepared","effect-type":"git_tree","target-repo":"owner/repo","field-map":{"files":"files","title":"title","body":"body"},"git-tree":{"base-revision":"dddddddddddddddddddddddddddddddddddddddd","branch-prefix":"code/agent","pull-request":true,"base-branch":"main"}}`;
  const REVISION = "d".repeat(40);
  const BASE_TREE = "e".repeat(40);
  const SHA = /^[0-9a-f]{40}$/;
  const SNAPSHOT = { type: "git_tree", files: [{ path: "memory.json", content: '{"notes":[]}\n' }] };
  /** @param {string} text @param {(adapter: any, config: any) => void} [edit] */
  const adapterOf = (text, edit) => {
    const adapter = JSON.parse(text);
    edit?.(adapter, adapter["git-tree"]);
    return adapter;
  };
  /** @param {(adapter: any, config: any) => void} [edit] */
  const code = edit => adapterOf(CODE, edit);
  /** @param {(adapter: any, config: any) => void} [edit] */
  const mem = edit => adapterOf(MEMORY, edit);
  /** A message declaring files. @param {string} files */
  const filesMessage = files => `{"type":"git_tree","title":"Change","body":"Body","files":${files}}`;
  /** Seeds the code adapter's base revision: README.md and docs/guide.md. @param {Rig} rig */
  const seedBase = rig => {
    const { commits, trees } = rig.fake.objects();
    commits.set(REVISION, { tree: BASE_TREE, parents: [], message: "" });
    trees.set(BASE_TREE, [
      { path: "README.md", mode: "100644", type: "blob", sha: "1".repeat(40) },
      { path: "docs", mode: "040000", type: "tree", sha: "2".repeat(40) },
      { path: "docs/guide.md", mode: "100644", type: "blob", sha: "3".repeat(40) },
    ]);
  };
  /** The Claim branch under prefix. @param {Rig} rig @param {string} prefix */
  const branchOf = (rig, prefix) => `${prefix}/claims/${rig.namespace}`;
  /** Non-GET requests from index start on. @param {any[]} requests @param {number} [start] */
  const sent = (requests, start = 0) => requests.slice(start).filter(request => request.method !== "GET");
  /** Answers method requests whose path starts with prefix. @param {string} method @param {string} prefix @param {number} status @param {unknown} body */
  const on = (method, prefix, status, body) => (/** @type {Rig} */ _, /** @type {any} */ request) => (request.method === method && request.path.startsWith(prefix) ? [status, body] : undefined);
  /** @param {number} status @param {unknown} body */
  const pull = (status, body) => on("POST", "/repos/owner/repo/pulls", status, body);
  /** Re-executes the effect after a fresh RPC: no effect inventory of the first attempt. @param {Rig} rig @param {Record<string, unknown>} message */
  const replayAs = async (rig, message) => {
    rig.x.effects = [];
    return executeClaimEffect(rig.x, { kind: "git_tree", adapter: mem(), config: {}, message, staged: false });
  };

  it("publishes a parentless memory snapshot", async () => {
    const outcome = await runEffect({ kind: "git_tree", adapter: mem(), message: SNAPSHOT, outputType: "persist_memory", prepare: seedBase });
    expect(outcome.error).toBeUndefined();
    const { rig, value } = outcome;
    const branch = branchOf(rig, "memory/claims-test");
    expect(value.commit).toMatch(SHA);
    expect(value).toEqual({ success: true, repo: SCENARIO_REPOSITORY, branch, commit: value.commit });
    expect(rig.fake.refs().get(`heads/${branch}`)).toBe(value.commit);
    const { commits, trees, blobs } = rig.fake.objects();
    const root = commits.get(value.commit);
    expect(root.parents).toEqual([]);
    expect(trees.get(root.tree)).toHaveLength(1);
    const [entry] = trees.get(root.tree);
    expect(entry.path).toBe("memory.json");
    expect(blobs.get(entry.sha)).toBe(SNAPSHOT.files[0].content);
    const writes = sent(outcome.requests);
    expect(writes.map(write => `${write.method} ${write.path}`)).toEqual(["POST /repos/owner/repo/git/blobs", "POST /repos/owner/repo/git/trees", "POST /repos/owner/repo/git/commits", "POST /repos/owner/repo/git/refs"]);
    expect(writes[0].body).toEqual({ encoding: "base64", content: Buffer.from(SNAPSHOT.files[0].content).toString("base64") });
    expect(writes[3].body).toEqual({ ref: `refs/heads/${branch}`, sha: value.commit });
    const marked = outcome.records.filter((/** @type {any} */ record) => record.claim_ref === `refs/heads/${branch}`);
    expect(marked).toHaveLength(1);
    expect(marked[0].claim_ref_prefix).toBe("memory/claims-test");
  });

  it.each([
    ["delayed blob", "trees", 422, 2, 3],
    ["permanent blob rejection", "trees", 422, Infinity, 5],
    ["unrelated SHA", "trees", 422, Infinity, 1],
    ["ambiguous tree write", "trees", 503, Infinity, 1],
    ["delayed commit read", "commits/", 404, 1, 2],
    ["delayed tree read", "trees/", 404, 1, 2],
    ["delayed ref", "ref", 404, 2, 3],
    ["missing ref", "ref", 404, Infinity, 5],
    ["denied ref read", "ref", 403, Infinity, 1],
    ["ambiguous ref write", "refs", 503, Infinity, 1],
  ])("handles %s during memory publication", async (name, resource, status, failures, attempts) => {
    const timeout = globalThis.setTimeout;
    const delays = [];
    const timer = vi.spyOn(globalThis, "setTimeout").mockImplementation((callback, delay, ...args) => {
      if (typeof callback === "function" && callback.name === "gitVisibilityRetry") {
        delays.push(delay);
        return timeout(callback, 0, ...args);
      }
      return timeout(callback, delay, ...args);
    });
    let calls = 0;
    try {
      const outcome = await runEffect({
        kind: "git_tree",
        adapter: mem(),
        message: SNAPSHOT,
        intercept: (rig, request) => {
          if (resource === "ref") {
            if (!request.path.startsWith("/repos/owner/repo/git/ref/") || !rig.fake.refs().has(`heads/${branchOf(rig, "memory/claims-test")}`)) return;
          } else if (resource.endsWith("/")) {
            if (request.method !== "GET" || !request.path.startsWith(`/repos/owner/repo/git/${resource}`)) return;
          } else if (request.method !== "POST" || request.path !== `/repos/owner/repo/git/${resource}`) return;
          if (++calls > failures) return;
          const sha = name === "unrelated SHA" ? "f".repeat(40) : request.body?.tree?.[0]?.sha;
          return [status, { message: sha ? `tree.sha ${sha} is not a valid blob` : "Unavailable" }];
        },
      });
      expect(calls).toBe(attempts);
      expect(delays).toEqual([500, 1000, 2000, 4000].slice(0, attempts - 1));
      expect(outcome.rig.x.runtime.core.records.info.filter((/** @type {string} */ line) => line.startsWith("Claim Git visibility retry:"))).toEqual(
        delays.map((/** @type {number} */ delay, /** @type {number} */ index) => `Claim Git visibility retry: status ${status}, retry ${index + 1}, delay ${delay}ms`)
      );
      const writes = sent(outcome.requests);
      expect(writes.filter(write => write.path.endsWith("/blobs"))).toHaveLength(1);
      expect(writes.filter(write => write.path.endsWith("/refs"))).toHaveLength(resource === "trees" && failures === Infinity ? 0 : 1);
      if (failures === Infinity) {
        expectRejected(outcome, { status });
        expect(outcome.records.some((/** @type {any} */ record) => record.claim_ref)).toBe(false);
        if (resource === "ref") {
          expect(outcome.records.filter((/** @type {any} */ record) => record.kind === "git_ref")).toEqual([
            expect.objectContaining({ outcome: "succeeded", expected: expect.objectContaining({ ref: `refs/heads/${branchOf(outcome.rig, "memory/claims-test")}` }) }),
          ]);
        }
      } else {
        expect(outcome.error).toBeUndefined();
        expect(outcome.records.map((/** @type {any} */ record) => record.outcome)).toEqual(["succeeded", "succeeded", "succeeded", "succeeded"]);
        expect(outcome.records.at(-1).claim_ref).toBe(`refs/heads/${outcome.value.branch}`);
      }
    } finally {
      timer.mockRestore();
    }
  });

  it("reauthorizes a rejected tree before retrying", async () => {
    const timeout = globalThis.setTimeout;
    const timer = vi.spyOn(globalThis, "setTimeout").mockImplementation((callback, delay, ...args) => timeout(callback, typeof callback === "function" && callback.name === "gitVisibilityRetry" ? 0 : delay, ...args));
    try {
      const outcome = await runEffect({
        kind: "git_tree",
        adapter: mem(),
        message: SNAPSHOT,
        intercept: (rig, request) => {
          if (request.method !== "POST" || request.path !== "/repos/owner/repo/git/trees") return;
          rig.x.runtime.runAttempt = () => 2;
          return [422, { message: `tree.sha ${request.body.tree[0].sha} is not a valid blob` }];
        },
      });
      expectRejected(outcome, { code: "claim_not_authorized" });
      expect(sent(outcome.requests).map(request => request.path)).toEqual(["/repos/owner/repo/git/blobs", "/repos/owner/repo/git/trees"]);
      expect(outcome.records.filter((/** @type {any} */ record) => record.kind === "git_tree")).toEqual([expect.objectContaining({ outcome: "unknown" })]);
    } finally {
      timer.mockRestore();
    }
  });

  it("fails closed when the observed GitHub blob rejection wording changes", async () => {
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: mem(),
      message: SNAPSHOT,
      intercept: (_rig, request) => {
        if (request.method !== "POST" || request.path !== "/repos/owner/repo/git/trees") return;
        // Issue #92305 records "tree.sha <redacted> is not a valid blob"; preserve the SHA but change the wording.
        return [422, { message: `tree.sha ${request.body.tree[0].sha} is not a valid object` }];
      },
    });
    expectRejected(outcome, { status: 422 });
    expect(sent(outcome.requests).filter(request => request.path.endsWith("/trees"))).toHaveLength(1);
    expect(outcome.records.filter((/** @type {any} */ record) => record.kind === "git_tree")).toEqual([expect.objectContaining({ outcome: "unknown" })]);
  });

  it.each(["wrong ref", "wrong type", "wrong sha", "missing object", "missing ref"])("rejects %s in a successful createRef response", async mismatch => {
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: mem(),
      message: SNAPSHOT,
      intercept: (_rig, request) => {
        if (request.method !== "POST" || request.path !== "/repos/owner/repo/git/refs") return;
        const data = { ref: request.body.ref, object: { type: "commit", sha: request.body.sha } };
        if (mismatch === "wrong ref") data.ref = "refs/heads/other";
        if (mismatch === "wrong type") data.object.type = "tree";
        if (mismatch === "wrong sha") data.object.sha = "f".repeat(40);
        if (mismatch === "missing object") return [201, { ref: data.ref }];
        if (mismatch === "missing ref") return [201, { object: data.object }];
        return [201, data];
      },
    });
    expectRejected(outcome, { error: "Memory snapshot ref differs from the verified root commit" });
    expect(outcome.requests.filter((/** @type {any} */ request) => request.method === "GET" && request.path.includes("/git/ref/"))).toHaveLength(1);
    expect(outcome.records.some((/** @type {any} */ record) => record.claim_ref)).toBe(false);
  });

  it("recovers a landed memory publication without writing", async () => {
    /** @type {any} */
    const seen = {};
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: mem(),
      message: SNAPSHOT,
      outputType: "persist_memory",
      then: async (rig, first) => {
        seen.first = first;
        seen.start = rig.requests.length;
        return replayAs(rig, SNAPSHOT);
      },
    });
    expect(outcome.error).toBeUndefined();
    expect(outcome.value).toEqual(seen.first);
    expect(sent(outcome.requests, seen.start)).toEqual([]);
    const branch = branchOf(outcome.rig, "memory/claims-test");
    expect(outcome.records).toHaveLength(1);
    expect(outcome.records[0]).toMatchObject({ kind: "git_ref", outcome: "succeeded", id: seen.first.commit, output_type: "persist_memory", claim_ref: `refs/heads/${branch}`, claim_ref_prefix: "memory/claims-test" });
  });

  it("rejects recovering a different snapshot", async () => {
    /** @type {any} */
    const seen = {};
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: mem(),
      message: SNAPSHOT,
      then: async rig => {
        seen.start = rig.requests.length;
        return replayAs(rig, { type: "git_tree", files: [{ path: "memory.json", content: '{"notes":["different"]}\n' }] });
      },
    });
    expectRejected(outcome, { error: "Memory snapshot tree differs from the prepared file" });
    expect(sent(outcome.requests, seen.start)).toEqual([]);
    expect(outcome.records).toEqual([]);
  });

  it("rejects a memory ref replaced after verification", async () => {
    /** @type {any} */
    const seen = { reads: 0, recovering: false };
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: mem(),
      message: SNAPSHOT,
      intercept: (rig, request) => {
        const ref = `heads/${branchOf(rig, "memory/claims-test")}`;
        if (!seen.recovering || request.method !== "GET" || decodeURIComponent(request.path) !== `/repos/owner/repo/git/ref/${ref}`) return undefined;
        seen.reads++;
        return [200, { ref: `refs/${ref}`, object: { type: "commit", sha: seen.reads > 2 ? "f".repeat(40) : seen.commit } }];
      },
      then: async (rig, first) => {
        Object.assign(seen, { commit: first.commit, recovering: true, start: rig.requests.length });
        return replayAs(rig, SNAPSHOT);
      },
    });
    expectRejected(outcome, { error: "Memory snapshot ref differs from the verified root commit" });
    expect(seen.reads).toBe(3);
    expect(sent(outcome.requests, seen.start)).toEqual([]);
    expect(outcome.records).toEqual([]);
  });

  it("rechecks authorization when recovering a memory publication", async () => {
    /** @type {any} */
    const seen = {};
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: mem(),
      message: SNAPSHOT,
      then: async rig => {
        // The run attempt changes between the attempts (Go sets GITHUB_RUN_ATTEMPT; the JS runtime memoizes it).
        rig.x.runtime.runAttempt = () => 2;
        seen.start = rig.requests.length;
        return replayAs(rig, SNAPSHOT);
      },
    });
    expectRejected(outcome, { code: "claim_not_authorized" });
    expect(sent(outcome.requests, seen.start)).toEqual([]);
    expect(outcome.records).toEqual([]);
  });

  it("delivers prepared code as a pull request", async () => {
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: code(),
      message: filesMessage(`[{"path":"src/a.go","content":"package a\\n","mode":"100755"},{"path":".gİt/notes","content":"eA==","encoding":"base64"},{"path":"README.md","delete":true}]`),
      prepare: seedBase,
      intercept: pull(201, { number: 5, id: 500 }),
    });
    expect(outcome.error).toBeUndefined();
    const { rig, value } = outcome;
    const branch = branchOf(rig, "code/agent");
    expect(value.commit).toMatch(SHA);
    expect(value).toEqual({ success: true, repo: SCENARIO_REPOSITORY, branch, commit: value.commit, number: 5, id: "500" });
    const writes = sent(outcome.requests);
    expect(writes).toHaveLength(6);
    for (const [index, content] of ["package a\n", "x"].entries()) {
      expect(writes[index].path).toBe("/repos/owner/repo/git/blobs");
      expect(writes[index].body).toEqual({ encoding: "base64", content: Buffer.from(content).toString("base64") });
    }
    const { blobs } = rig.fake.objects();
    const tree = writes[2];
    expect(tree.path).toBe("/repos/owner/repo/git/trees");
    expect(tree.body.base_tree).toBe(BASE_TREE);
    const entries = tree.body.tree;
    expect(entries).toHaveLength(3);
    expect(blobs.get(entries[0].sha)).toBe("package a\n");
    expect(entries[0]).toEqual({ path: "src/a.go", mode: "100755", type: "blob", sha: entries[0].sha });
    expect(blobs.get(entries[1].sha)).toBe("x");
    expect(entries[1]).toEqual({ path: ".gİt/notes", mode: "100644", type: "blob", sha: entries[1].sha });
    expect(entries[2]).toEqual({ path: "README.md", mode: "100644", type: "blob", sha: null });
    expect(writes[3].path).toBe("/repos/owner/repo/git/commits");
    expect(writes[3].body.parents).toEqual([REVISION]);
    expect(writes[4].body).toEqual({ ref: `refs/heads/${branch}`, sha: value.commit });
    expect(writes[5]).toEqual({ method: "POST", path: "/repos/owner/repo/pulls", body: { head: branch, base: "main", title: "Change", body: "Body" } });
  });

  it("sends nothing when staged", async () => {
    /** @type {any} */
    const seen = {};
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: code(),
      message: filesMessage(`[{"path":"a","content":"x"}]`),
      staged: true,
      prepare: rig => {
        seedBase(rig);
        seen.start = rig.requests.length;
      },
    });
    expect(outcome.value).toEqual({ success: true, staged: true, claim_handle: outcome.rig.handle });
    expect(outcome.requests.slice(seen.start)).toEqual([]);
  });

  it("rejects a .git path through the adapter", async () => {
    const outcome = await runEffect({ kind: "git_tree", adapter: code(), message: filesMessage(`[{"path":".GIT/hooks/pre-commit","content":"x"}]`), prepare: seedBase });
    expectRejected(outcome, { error: "Prepared code has an invalid or duplicate file path" });
    expect(sent(outcome.requests)).toEqual([]);
  });

  const FILE = `[{"path":"src/a.go","content":"x"}]`;
  const MEMORY_FILE = `[{"path":"memory.json","content":"{}"}]`;
  /** Answers the Claim branch reads: first missing, then body. @param {unknown} body */
  const refAnswers = body => {
    let reads = 0;
    return (/** @type {Rig} */ _, /** @type {any} */ request) => {
      if (request.method !== "GET" || !request.path.startsWith("/repos/owner/repo/git/ref/")) return undefined;
      reads++;
      return reads === 1 ? [404, { message: "Not Found" }] : [200, body];
    };
  };
  /** Answers tree reads with entries under the requested SHA. @param {unknown[]} entries */
  const treeAnswer = entries => (/** @type {Rig} */ _, /** @type {any} */ request) => {
    const prefix = "/repos/owner/repo/git/trees/";
    return request.method === "GET" && request.path.startsWith(prefix) ? [200, { sha: request.path.slice(prefix.length), truncated: false, tree: entries }] : undefined;
  };
  const DECLARATION = "Trusted code adapter requires a bounded nonempty file declaration";
  const DUPLICATE = "Prepared code has an invalid or duplicate file path";
  const DELETION = "Prepared code deletion requires one existing exact base file";
  const REGULAR = "Prepared code requires declared regular file content, encoding and mode";
  const CONFLICT = "Prepared code conflicts with an existing file or directory";
  const ONLY = "Memory snapshot requires only the configured file";
  const PR_FIELDS = "Prepared code pull request requires bounded declared title and body";
  const PR_NUMBER = "Native code pull request has no exact resource number";
  const MEMORY_CONFIG = "Parentless memory requires a fixed JSON path and memory script";
  const COMPLETE = "Trusted code adapter requires complete declared file and pull request fields";
  /** @type {Array<[string, unknown, string, Partial<EffectCase> & {existing?: string}, {code?: string, error?: string, status?: number}]>} */
  const cases = [
    ["adapter not an object", 7, filesMessage(FILE), {}, { code: "request_invalid", error: "request_invalid: Claim adapter must be an object" }],
    ["memory path under .git", mem((_, c) => (c["orphan-memory-path"] = ".Git/memory.json")), filesMessage(MEMORY_FILE), {}, { error: MEMORY_CONFIG }],
    ["memory path not JSON", mem((_, c) => (c["orphan-memory-path"] = "memory.txt")), filesMessage(MEMORY_FILE), {}, { error: MEMORY_CONFIG }],
    ["memory with prepared mode", mem(a => (a.mode = "prepared")), filesMessage(MEMORY_FILE), {}, { error: MEMORY_CONFIG }],
    ["memory with extra config", mem((_, c) => (c["base-revision"] = REVISION)), filesMessage(MEMORY_FILE), {}, { code: "ledger_invalid" }],
    ["code without base revision", code((_, c) => delete c["base-revision"]), filesMessage(FILE), {}, { code: "ledger_invalid" }],
    ["mutable base revision", code((_, c) => (c["base-revision"] = "main")), filesMessage(FILE), {}, { error: "E001: Trusted code adapter requires an immutable base revision" }],
    ["invalid branch prefix", code((_, c) => (c["branch-prefix"] = "code/../x")), filesMessage(FILE), {}, { error: "E001: Trusted code adapter requires an immutable base revision and fixed branch namespace" }],
    ["non-boolean pull request", code((_, c) => (c["pull-request"] = "true")), filesMessage(FILE), {}, { error: "Trusted code adapter pull-request must be boolean" }],
    ["pull request without base branch", code((_, c) => delete c["base-branch"]), filesMessage(FILE), {}, { error: "Trusted code adapter pull request requires a fixed base branch" }],
    ["pull request without title field", code(a => delete a["field-map"].title), filesMessage(FILE), {}, { error: COMPLETE }],
    ["title field without pull request", code((_, c) => (c["pull-request"] = false)), filesMessage(FILE), {}, { error: COMPLETE }],
    ["unbound run attempt", code(), filesMessage(FILE), { env: { GITHUB_RUN_ATTEMPT: "2" } }, { code: "claim_not_authorized" }],
    ["base revision missing", code((_, c) => (c["base-revision"] = "f".repeat(40))), filesMessage(FILE), {}, { status: 404 }],
    [
      "base commit mismatch",
      code(),
      filesMessage(FILE),
      { intercept: on("GET", "/repos/owner/repo/git/commits/", 200, { sha: "f".repeat(40), tree: { sha: BASE_TREE } }) },
      { error: "Code adapter base commit does not match its trusted immutable revision" },
    ],
    ["base tree truncated", code(), filesMessage(FILE), { intercept: on("GET", "/repos/owner/repo/git/trees/", 200, { sha: BASE_TREE, truncated: true, tree: [] }) }, { error: "Code delivery requires a complete immutable native tree" }],
    ["files not an array", code(), filesMessage(`{}`), {}, { error: DECLARATION }],
    ["no files", code(), filesMessage(`[]`), {}, { error: DECLARATION }],
    ["unknown file member", code(), filesMessage(`[{"path":"a","content":"x","owner":"o"}]`), {}, { code: "ledger_invalid" }],
    ["duplicate path", code(), filesMessage(`[{"path":"a","content":"x"},{"path":"a","content":"y"}]`), {}, { error: DUPLICATE }],
    ["deleting a missing file", code(), filesMessage(`[{"path":"missing.md","delete":true}]`), {}, { error: DELETION }],
    ["deletion with content", code(), filesMessage(`[{"path":"README.md","delete":true,"content":"x"}]`), {}, { error: DELETION }],
    ["symlink mode", code(), filesMessage(`[{"path":"a","content":"x","mode":"120000"}]`), {}, { error: REGULAR }],
    ["unknown encoding", code(), filesMessage(`[{"path":"a","content":"x","encoding":"hex"}]`), {}, { error: REGULAR }],
    ["missing content", code(), filesMessage(`[{"path":"a"}]`), {}, { error: REGULAR }],
    ["non-canonical base64", code(), filesMessage(`[{"path":"a","content":"eA","encoding":"base64"}]`), {}, { error: "Prepared binary code requires exact canonical base64" }],
    ["content over byte ceiling", code(), filesMessage(`[{"path":"a","content":"${"x".repeat(1024 * 1024 + 1)}"}]`), {}, { error: "Prepared code content exceeds the Claim byte ceiling" }],
    ["file under an existing file", code(), filesMessage(`[{"path":"README.md/a","content":"x"}]`), {}, { error: CONFLICT }],
    ["file over an existing directory", code(), filesMessage(`[{"path":"docs","content":"x"}]`), {}, { error: CONFLICT }],
    ["memory with another file", mem(), filesMessage(`[{"path":"other.json","content":"{}"}]`), {}, { error: ONLY }],
    ["memory with an executable file", mem(), filesMessage(`[{"path":"memory.json","content":"{}","mode":"100755"}]`), {}, { error: ONLY }],
    ["pull request without title", code(), `{"type":"git_tree","files":${FILE}}`, {}, { error: PR_FIELDS }],
    ["pull request with a non-string body", code(), `{"type":"git_tree","title":"T","body":1,"files":${FILE}}`, {}, { error: PR_FIELDS }],
    ["repository identity mismatch", mem(), filesMessage(MEMORY_FILE), { intercept: on("GET", "/repos/owner/repo", 200, { id: 1, full_name: "other/repo" }) }, { error: "Claim effect repository identity mismatch" }],
    ["existing code Claim branch", code(), filesMessage(FILE), { existing: "code/agent" }, { error: "Code adapter cannot overwrite an existing Claim branch" }],
    ["Claim branch read fails", mem(), filesMessage(MEMORY_FILE), { intercept: on("GET", "/repos/owner/repo/git/ref/", 502, { message: "down" }) }, { status: 502 }],
    ["blob creation fails", mem(), filesMessage(MEMORY_FILE), { intercept: on("POST", "/repos/owner/repo/git/blobs", 403, { message: "denied" }) }, { status: 403 }],
    ["blob without identity", mem(), filesMessage(MEMORY_FILE), { intercept: on("POST", "/repos/owner/repo/git/blobs", 201, { sha: "x" }) }, { error: "Native code blob has no immutable identity" }],
    ["blob of other content", code(), filesMessage(FILE), { intercept: on("POST", "/repos/owner/repo/git/blobs", 201, { sha: "f".repeat(40) }) }, { error: "Native code blob differs from its exact prepared content" }],
    ["tree without identity", code(), filesMessage(FILE), { intercept: on("POST", "/repos/owner/repo/git/trees", 201, {}) }, { error: "Native code tree has no immutable identity" }],
    ["commit without identity", code(), filesMessage(FILE), { intercept: on("POST", "/repos/owner/repo/git/commits", 201, { sha: "" }) }, { error: "Native code commit has no immutable identity" }],
    ["memory commit mismatch", mem(), filesMessage(MEMORY_FILE), { intercept: on("GET", "/repos/owner/repo/git/commits/", 200, { sha: "f".repeat(40), tree: {}, parents: [] }) }, { error: "Memory snapshot is not the expected root commit" }],
    ["memory tree of other files", mem(), filesMessage(MEMORY_FILE), { intercept: treeAnswer([{ path: "other.json", mode: "100644", type: "blob", sha: "f".repeat(40) }]) }, { error: "Memory snapshot tree differs from the prepared file" }],
    [
      "memory ref of another commit",
      mem(),
      filesMessage(MEMORY_FILE),
      { intercept: refAnswers({ ref: "refs/heads/x", object: { type: "commit", sha: "f".repeat(40) } }) },
      { error: "Memory snapshot ref differs from the verified root commit" },
    ],
    ["ref creation fails", code(), filesMessage(FILE), { intercept: on("POST", "/repos/owner/repo/git/refs", 422, { message: "exists" }) }, { status: 422 }],
    ["pull request creation fails", code(), filesMessage(FILE), { intercept: pull(422, { message: "no" }) }, { status: 422 }],
    ["pull request without number", code(), filesMessage(FILE), { intercept: pull(201, { number: "5", id: 500 }) }, { error: PR_NUMBER }],
    ["pull request with zero number", code(), filesMessage(FILE), { intercept: pull(201, { number: 0, id: 500 }) }, { error: PR_NUMBER }],
    ["pull request without identity", code(), filesMessage(FILE), { intercept: pull(201, { number: 5, id: "x" }) }, { error: "Code delivery has an invalid native resource identity" }],
  ];
  it.each(cases)("rejects %s", async (_, adapter, message, { existing, ...options }, want) => {
    const outcome = await runEffect({
      kind: "git_tree",
      adapter,
      message,
      ...options,
      prepare: rig => {
        seedBase(rig);
        if (existing) rig.fake.refs().set(`heads/${branchOf(rig, existing)}`, "f".repeat(40));
      },
    });
    expectRejected(outcome, want);
  });
});

// One effect reads the ledger once while the queue head is unchanged, and re-reads it when the head moves.
describe("Claim effect ledger reuse", () => {
  const { DEFAULT_BRANCH } = req("./work_queue_schema.cjs");
  const MEMORY = `{"mode":"script","effect-type":"git_tree","target-repo":"owner/repo","field-map":{"files":"files"},"git-tree":{"orphan-memory-path":"memory.json","branch-prefix":"memory/claims-test"}}`;
  const MESSAGE = `{"type":"git_tree","title":"Change","body":"Body","files":[{"path":"memory.json","content":"{}"}]}`;
  /** Counts the store opens and ledger reads of the worker queue; counts.open opens an uncounted store. @param {Rig} rig @param {{opens: number, reads: number, open?: () => any}} counts */
  const countStore = (rig, counts) => {
    const open = rig.fake.store;
    counts.open = open;
    rig.fake.store = () => {
      counts.opens++;
      const store = open();
      return { ...store, read: (/** @type {string} */ head) => (counts.reads++, store.read(head)) };
    };
  };
  /** Non-GET requests. @param {any[]} requests */
  const sentCount = requests => requests.filter(request => request.method !== "GET").length;
  /** @param {any} rig @param {any} request */
  const isBlobWrite = (rig, request) => rig && request.method === "POST" && request.path === "/repos/owner/repo/git/blobs";

  it.each([
    ["unchanged", false],
    ["head changed", true],
  ])("%s queue head", async (_, change) => {
    /** @type {{opens: number, reads: number, open?: () => any}} */
    const counts = { opens: 0, reads: 0 };
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: JSON.parse(MEMORY),
      message: MESSAGE,
      prepare: rig => countStore(rig, counts),
      intercept: (rig, request) => {
        if (change && isBlobWrite(rig, request)) {
          // An empty queue replaces the ledger; the write's body runs synchronously.
          void counts.open?.().write(rig.fake.refs().get(`heads/${DEFAULT_BRANCH}`), "", Buffer.alloc(0), "empty queue");
        }
        return undefined;
      },
    });
    expect(outcome.rig.x.ledger).toBeNull();
    expect(counts.opens).toBe(1);
    if (change) {
      expect(outcome.error).toBeInstanceOf(Error);
      expect(outcome.error.message).toContain("work_queue_claim_ownership_invalid");
      expect(counts.reads).toBe(2);
      expect(sentCount(outcome.requests)).toBe(1);
    } else {
      expect(outcome.error).toBeUndefined();
      expect(counts.reads).toBe(1);
      expect(sentCount(outcome.requests)).toBe(4);
    }
  });

  it.each([
    ["succeeds", false],
    ["fails", true],
  ])("keeps and updates an inherited pass replay when the effect %s", async (_, change) => {
    /** @type {{opens: number, reads: number, open?: () => any}} */
    const counts = { opens: 0, reads: 0 };
    /** @type {{previous: any}} */
    const holder = { previous: undefined };
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: JSON.parse(MEMORY),
      message: MESSAGE,
      prepare: rig => {
        countStore(rig, counts);
        rig.x.ledger = holder;
      },
      intercept: (rig, request) => {
        if (change && isBlobWrite(rig, request)) {
          void counts.open?.().write(rig.fake.refs().get(`heads/${DEFAULT_BRANCH}`), "", Buffer.alloc(0), "empty queue");
        }
        return undefined;
      },
      // A later authorization of the pass reuses the replay the effect left in the holder.
      then: async (rig, first) => (await rig.x.authorize({ type: "noop", message: "done" }, { requireCompletion: false }), first),
    });
    expect(outcome.rig.x.ledger).toBe(holder);
    expect(holder.previous.head).toBe(outcome.rig.fake.refs().get(`heads/${DEFAULT_BRANCH}`));
    if (change) {
      expect(outcome.error.message).toContain("work_queue_claim_ownership_invalid");
      expect(counts.reads).toBe(2);
    } else {
      expect(outcome.error).toBeUndefined();
      expect(counts.reads).toBe(1);
    }
  });

  it("rechecks the finish intent on a reused replay", async () => {
    /** @type {{opens: number, reads: number, open?: () => any}} */
    const counts = { opens: 0, reads: 0 };
    const outcome = await runEffect({
      kind: "git_tree",
      adapter: JSON.parse(MEMORY),
      message: MESSAGE,
      prepare: rig => countStore(rig, counts),
      intercept: (rig, request) => {
        if (isBlobWrite(rig, request)) fs.rmSync(rig.x.runtime.env.GH_AW_WORK_QUEUE_FINISH_INTENT);
        return undefined;
      },
    });
    expect(codeOf(outcome.error)).toBe("claim_failed");
    expect(counts.opens).toBe(1);
    expect(counts.reads).toBe(1);
    expect(sentCount(outcome.requests)).toBe(1);
    expect(outcome.rig.x.ledger).toBeNull();
  });
});
