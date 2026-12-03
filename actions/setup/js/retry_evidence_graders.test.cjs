const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { analyzeRetryEvidence, startupScope } = require("./retry_evidence_graders.cjs");
const { createSessionLookups, startupScope: sharedStartupScope } = require("./grader_session.cjs");
const { recordStartupAttempt, runHarnessRetryLoop } = require("./harness_retry_runner.cjs");
const { collectUnifiedSession } = require("./unified_session.cjs");

const source = { component: "harness", phase: "agent", path: "agent/harness_retry.json", index: 0 };
const event = (type, data, provenance = source) => ({ type, data, provenance });
const attempt = (i, code, fields) => ({
  attempt: i,
  attemptId: `harness:${i}`,
  outcome: code === 0 ? "success" : "failure",
  exitCode: code,
  failureClasses: code === 0 ? [] : ["server_error"],
  startedAt: i * 100,
  finishedAt: i * 100 + 10,
  ...fields,
});
const manifest = (rows, extra = {}, provenance = source) => event("harness.retry", { attempts: rows.length, exitCode: rows.at(-1)?.exitCode ?? 1, attemptResults: rows, ...extra }, provenance);
const wrapped = (rows, exitCode = 1, provenance = source) =>
  manifest(
    rows.map(row => ({ ...row, startupAttemptId: "startup:1" })),
    { exitCode, startupAttemptResults: [attempt(1, exitCode, { attemptId: "startup:1", startedAt: 0, finishedAt: 1000, failureClasses: [] })] },
    provenance
  );
const projection = (row, extra = {}, provenance = source) => event("harness.attempt", { layer: "harness", ...row, ...extra }, provenance);
const grade = events => analyzeRetryEvidence(createSessionLookups(events));
const values = events => {
  const grades = grade(events);
  return ["retry-duration-overhead", "retry-recovery-rate", "repeated-failure-signature-count"].map(id => grades[id].value);
};
const missing = [null, null, null];

it("uses the shared startup-scope parser for the zero boundary", () => {
  const attemptId = "startup:0:harness:1";
  expect(sharedStartupScope(attemptId)).toBeUndefined();
  expect(startupScope({ attemptId })).toBe("");
  expect(startupScope({ attemptId: "startup:1:harness:1" })).toBe("startup:1");
});

it.each([
  [false, 0, [18, 1, 1]],
  [false, 17, missing],
  [true, 0, [18, 1, 1]],
  [true, 17, [18, 0, 2]],
])("distinguishes real mid-backoff and terminal manifests (wrapped=%s final exit=%s)", async (withWrapper, finalCode, expected) => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-retry-grade-"));
  const file = path.join(root, "agent/harness_retry.json");
  let now = 0;
  const clock = vi.spyOn(Date, "now").mockImplementation(() => now);
  try {
    vi.stubEnv("GH_AW_HARNESS_TELEMETRY_DIR", path.dirname(file));
    vi.stubEnv("GH_AW_PHASE", "agent");
    if (withWrapper) {
      recordStartupAttempt("start", 1, 0);
      now = 50;
      recordStartupAttempt("finish", 1, 1, true);
      now = 100;
      recordStartupAttempt("start", 2, 50);
    }
    let midBackoff;
    await runHarnessRetryLoop({
      telemetryPath: file,
      harnessName: "test",
      maxRetries: 2,
      initialDelayMs: 1000,
      backoffMultiplier: 2,
      maxDelayMs: 2000,
      driverStartTime: now,
      softTimeoutGuard: null,
      log() {},
      evaluateDecision: async () => null,
      sleepFn: async ms => {
        if (ms === 2000) midBackoff = collectUnifiedSession({ rootDir: root, engine: "claude" }).events;
        now += ms;
      },
      runAttempt: async i => {
        now += [40, 13, 5][i];
        return { exitCode: i < 2 ? 17 : finalCode, output: "", hasOutput: true, failureClasses: i === 0 ? ["watchdog", "server_error"] : ["server_error", "watchdog", "server_error"] };
      },
      handleFailure: () => ({ action: "retry" }),
    });
    expect(midBackoff.find(item => item.type === "harness.retry").data).toMatchObject({ attempts: 2, exitCode: 17 });
    expect(values([...midBackoff, event("workflow.job_result", { jobId: "agent", result: "success" }), event("execution.result", { conclusion: "success", exitCode: 0 })])).toEqual(missing);
    if (withWrapper) recordStartupAttempt("finish", 2, finalCode);
    const { events } = collectUnifiedSession({ rootDir: root, engine: "claude" });
    const replay = JSON.parse(JSON.stringify(events));
    replay.push(
      event("engine.retry", { attempt: 9, backoffMs: 600 }, { ...source, component: "agent" }),
      event("execution.result", { conclusion: "failure" }, { ...source, component: "execution" }),
      manifest([attempt(1, 1), attempt(2, 1)], {}, { ...source, phase: "detection" })
    );
    expect(values(replay)).toEqual(expected);
  } finally {
    clock.mockRestore();
    vi.unstubAllEnvs();
    fs.rmSync(root, { recursive: true, force: true });
  }
});

it("keeps local attempt IDs and failure signatures scoped, including multiple nested invocations at one path", () => {
  const local = i => [attempt(1, 7), attempt(2, i === 1 ? 7 : 0)].map(row => ({ ...row, startedAt: i * 1000 + row.startedAt, finishedAt: i * 1000 + row.finishedAt, startupAttemptId: `startup:${i}` }));
  const a = local(1),
    b = local(2);
  // The wrapper can report success (e.g. after a denied next invocation) without recovering the failed process.
  const firstWrapper = attempt(1, 1, { attemptId: "startup:1", startedAt: 1000, finishedAt: 1300, failureClasses: [] });
  const secondWrapper = attempt(2, 0, { attemptId: "startup:2", startedAt: 2000, finishedAt: 2300 });
  const events = [
    manifest(a, { exitCode: 0, startupAttemptResults: [firstWrapper] }),
    manifest(b, { startupAttemptResults: [firstWrapper, secondWrapper] }),
    ...a.map(row => projection(row)),
    ...b.map(row => projection(row, { attemptId: `startup:2:${row.attemptId}` })),
  ].reverse();
  const result = grade(events);
  expect(result["retry-duration-overhead"]).toMatchObject({ value: 20, diagnostics: { retries: 2 } });
  expect(result["retry-recovery-rate"]).toMatchObject({ value: 0.5, diagnostics: { recovered: 1, eligible: 2 } });
  expect(result["repeated-failure-signature-count"].value).toBe(1);
});

it("counts repeats beyond the first per set and exit code, not consecutive errors, individual class matches or common causes", () => {
  const c = ["server_error", "watchdog"];
  const rows = [attempt(1, 7, { failureClasses: c }), attempt(2, 8, { failureClasses: c }), attempt(3, 7), attempt(4, 7, { failureClasses: [...c].reverse() }), attempt(5, 7, { failureClasses: [...c, "watchdog"] })];
  const other = { ...source, path: "separate.json" };
  const outcomes = [wrapped(rows, 0), wrapped([attempt(1, 7, { failureClasses: c })], 1, other), event("session.result", { success: true })];
  expect(values(outcomes)).toEqual([40, 0, 2]);
});

it("deduplicates equivalent manifests, canonical events, reordered sets and compatibility copies without relying on event order", () => {
  const rows = [attempt(1, 1, { failureClasses: ["no_output", "transient_error"] }), attempt(2, 0)];
  const duplicate = projection(rows[0], { failureClasses: [...rows[0].failureClasses].reverse() });
  const usageCopy = { ...source, path: "usage/agent/harness_retry.json" };
  expect(values([duplicate, projection(rows[1]), manifest(rows), duplicate, manifest(rows, {}, usageCopy), manifest(rows)].reverse())).toEqual([10, 1, 0]);
  expect(values([manifest(rows)])).toEqual([10, 1, 0]);
});

it("separates measured zero and no recovery opportunity from missing evidence", () => {
  expect(values([manifest([attempt(1, 0)])])).toEqual([0, null, 0]);
  expect(values([wrapped([attempt(1, 1)])])).toEqual([0, null, 0]);
  expect(values([manifest([attempt(1, 1, { startedAt: 0, finishedAt: 0 }), attempt(2, 0, { startedAt: 0, finishedAt: 0 })])])).toEqual([0, 1, 0]);
  for (const events of [[], [event("engine.retry", { attempt: 1 })], [projection(attempt(1, 0))], [manifest([])], [manifest([attempt(1, 0)], {}, { ...source, component: "agent" })]]) expect(values(events)).toEqual(missing);
});

it("does not use another invocation's finished wrapper to seal a failure-ending retry list", () => {
  const rows = [attempt(1, 1), attempt(2, 1)];
  const unsealed = wrapped(rows);
  delete unsealed.data.startupAttemptResults[0].finishedAt;
  expect(values([unsealed, wrapped(rows, 1, { ...source, path: "other.json" })])).toEqual(missing);
});

it("preserves independently knowable metrics when optional timestamps or a required failure signature are absent", () => {
  const failed = attempt(1, 8);
  const recovered = attempt(2, 0);
  delete failed.finishedAt;
  delete recovered.startedAt;
  expect(values([manifest([failed, recovered])])).toEqual([null, 1, 0]);
  expect(values([wrapped([attempt(1, 8, { failureClasses: [], reason: "watchdog" }), attempt(2, 8)])])).toEqual([10, 0, null]);
});

it.each([
  [null, "interrupted"],
  [130, "cancelled"],
])("charges an observed finished interval, not recovery or a repeat, for a censored retry (%s, %s)", (exitCode, outcome) => {
  const rows = [attempt(1, 1), attempt(2, exitCode, { outcome })];
  expect(values([manifest(rows)])).toEqual([10, null, null]);
  delete rows[1].finishedAt;
  expect(values([manifest(rows)])).toEqual(missing);
});

it.each([
  [130, "cancelled"],
  [null, "interrupted"],
])("only censors recovery when the %s/%s process was a reached retry", (exitCode, outcome) => {
  const recovered = manifest([attempt(1, 1), attempt(2, 0)]);
  const other = { ...source, path: "unrelated.json" };
  const beforeRetry = manifest([attempt(1, exitCode, { outcome })], {}, other);
  const afterRetry = manifest([attempt(1, 1), attempt(2, exitCode, { outcome })], {}, other);
  expect(grade([beforeRetry])["retry-recovery-rate"]).toMatchObject({ value: null, message: expect.stringContaining("no failed-first"), diagnostics: { eligible: 0, censored: 0 } });
  expect(values([beforeRetry, recovered])).toEqual([10, 1, null]);
  expect(grade([afterRetry, recovered])["retry-recovery-rate"]).toMatchObject({ value: null, message: expect.stringContaining("censored"), diagnostics: { recovered: 1, eligible: 1, censored: 1 } });
});

it.each([
  ["count mismatch", [manifest([attempt(1, 0)], { attempts: 2 })]],
  ["no process list", [event("harness.retry", { attempts: 0, exitCode: 0 })]],
  ["no invocation path", [manifest([attempt(1, 0)], {}, { ...source, path: "" })]],
  ["collector-synthesized legacy ID", [manifest([attempt(1, 0, { attemptId: undefined })]), projection(attempt(1, 0))]],
  ["wrong ordinal", [manifest([attempt(1, 1), attempt(3, 0)])]],
  ["retry after success", [manifest([attempt(1, 0), attempt(2, 1)])]],
  ["unknown failure class", [manifest([attempt(1, 1, { failureClasses: ["arbitrary private text"] })])]],
  ["null summary exit", [manifest([attempt(1, 0)], { exitCode: null })]],
  ["success with nonzero exit", [manifest([attempt(1, 1, { outcome: "success" })])]],
  ["unobserved exit", [manifest([attempt(1, null)])]],
  ["unfinished retry", [manifest([attempt(1, 1), attempt(2, null, { outcome: "running", finishedAt: null })])]],
  ["fractional timestamp", [manifest([attempt(1, 1, { finishedAt: 110.5 })])]],
  ["string timestamp", [manifest([attempt(1, 0, { startedAt: "100" })])]],
  ["inverted interval", [manifest([attempt(1, 0, { finishedAt: 5 })])]],
  ["overlapping retries", [manifest([attempt(1, 1), attempt(2, 0, { startedAt: 109 })])]],
  ["canonical extra tail", [manifest([attempt(1, 1)]), projection(attempt(2, 0))]],
  ["malformed canonical ordinal", [manifest([attempt(1, 0)]), projection(attempt(0, 0))]],
  ["conflicting canonical duplicate", [manifest([attempt(1, 0)]), projection(attempt(1, 1)), projection(attempt(1, 0))]],
  ["conflicting compatibility projection", [manifest([attempt(1, 1)]), projection(attempt(1, 0))]],
  ["conflicting summaries", [manifest([attempt(1, 1)]), manifest([attempt(1, 1), attempt(2, 0)])]],
  ["missing startup prefix", [manifest([attempt(1, 0, { startupAttemptId: "startup:2" })])]],
  ["mixed startup scopes", [manifest([attempt(1, 1, { startupAttemptId: "startup:1" }), attempt(2, 0, { startupAttemptId: "startup:2" })])]],
  ["inconsistent compound identity", [manifest([attempt(1, 0, { attemptId: "startup:2:harness:1", startupAttemptId: "startup:1" })])]],
])("does not present %s as a complete closed population", (_reason, events) => {
  const results = grade(events);
  for (const result of Object.values(results)) {
    expect(result).toMatchObject({ value: null, message: expect.stringMatching(/^unavailable:/) });
  }
  expect(JSON.stringify(results)).not.toContain("arbitrary private text");
});

it("rejects censored earlier nested invocations and parent/child clock conflicts", () => {
  const parents = [attempt(1, 1, { attemptId: "startup:1" }), attempt(2, 0, { attemptId: "startup:2" })];
  const child = attempt(1, 0, { startupAttemptId: "startup:2", startedAt: 200, finishedAt: 210 });
  expect(values([manifest([child], { startupAttemptResults: parents })])).toEqual(missing);
  parents[0].failureClasses = ["startup_error"];
  expect(values([manifest([child], { startupAttemptResults: parents })])).toEqual([0, null, 0]);
  expect(values([manifest([{ ...child, finishedAt: 211 }], { startupAttemptResults: parents })])).toEqual(missing);
});

it("does not round cumulative process milliseconds outside the exact numeric range", () => {
  const rows = [attempt(1, 1, { startedAt: 0, finishedAt: 0 }), attempt(2, 0, { startedAt: 0, finishedAt: Number.MAX_SAFE_INTEGER })];
  expect(values([manifest(rows), manifest(rows, {}, { ...source, path: "independent.json" })])).toEqual([null, 1, 0]);
});
