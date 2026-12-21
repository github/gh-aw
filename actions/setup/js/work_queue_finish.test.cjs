// @ts-check
import { afterEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { sha256Text, decodeStrict } = require("./work_queue_codec.cjs");
const { replay, replayLedger, serialize } = require("./work_queue_replay.cjs");
const { newProjection } = require("./work_queue_projection.cjs");
const { validatePolicy } = require("./work_queue_runtime.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const ledger = require("./work_queue_ledger.test_helpers.cjs");
const routes = require("./request_continuation_routes.cjs");
const { readContinuationConfig, parseContinuationReceipt, assertBudget, finishCommitOperations } = require("./work_queue_finish.cjs");
const { runScenario } = require("./work_queue_scenario.test_helpers.cjs");
const authorizer = require("./continuation_admission_authorizer.cjs");

const SCENARIOS = path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "scenarios");

/** The lifecycle fixture of differential_lifecycle_test.go: d[0] bound to run 500. */
function lifecycleFixture() {
  let log = ledger.testSubmit([], ...["a", "b", "c", "d"].map(key => ledger.testWork(key)));
  const next = ledger.testDispatchNext(log, ledger.testDispatchParameters());
  const [d0, d1, d2] = next.decision.dispatches;
  log = ledger.testLaunch(next.log, d0, "500");
  log = ledger.testLaunch(log, d1, "501");
  log = ledger.testLaunch(log, d2, "502");
  log = ledger.testBind(log, d0, ledger.testWorker("500", 1));
  const state = replay(log);
  const claims = next.decision.dispatches.map((/** @type {string} */ id) => state.claims[state.dispatches[id].claims[0]]);
  return { log, ledger: serialize(log), dispatches: next.decision.dispatches, handles: claims.map(claim => claim.handle), claims: claims.map(claim => claim.claim_id) };
}

/**
 * The validated v6 policy of pool default.
 * @param {number} pendingLimit
 * @param {number} maxAttempts
 */
function lifecyclePolicy(pendingLimit, maxAttempts) {
  return validatePolicy(decodeStrict(`{"version":6,"pending_limit":${pendingLimit},"issues":false,"effect_scope":"owner/repo","workers":["worker"],"pools":{"default":{"concurrency":4,"max_attempts":${maxAttempts}}}}`));
}

/** @param {string} text */
const replayText = text => (text === "" ? newProjection() : replayLedger(text));
/** @param {number} count */
const indexLabels = count => Array.from({ length: count }, (_, index) => String(index));
/** @param {unknown} value */
const generic = value => JSON.parse(JSON.stringify(value));

describe("work_queue_finish finishOperations", () => {
  it("plans finish commits as Go does (golden finishOperations)", () => {
    const fixture = lifecycleFixture();
    const [d0, , , d3] = fixture.dispatches;
    const handle = fixture.handles[0];
    const policy = lifecyclePolicy(16, 3);
    const lastAttempt = lifecyclePolicy(16, 1);
    const tight = lifecyclePolicy(1, 3);
    const effect = [{ kind: "create_issue", resource: { repository: "owner/repo", number: "7" } }];
    const digest = routes.messageDigest("Audit page 2");
    const config = { route: "workqueue", maxDepth: 1 };
    /** @param {string} status @param {string} claimId */
    const entry = (status, claimId) => ({
      config,
      missing: false,
      entry: { message: "Audit page 2", message_sha256: digest, index: 0, receipt: parseContinuationReceipt(JSON.stringify([{ claim_handle: handle, claim_id: claimId, message_sha256: digest, status }])) },
    });
    const completed = { [handle]: "completed" };
    /** @type {Array<[string, {dispatch: string, policy?: any, intents?: Record<string, string>, effects?: Record<string, unknown[]>, notes?: Record<string, string>, continuations?: any}]>} */
    const cases = [
      ["completed", { dispatch: d0, intents: completed, effects: { [handle]: effect } }],
      ["completed no effects", { dispatch: d0, intents: completed }],
      ["failed", { dispatch: d0, intents: { [handle]: "failed" } }],
      ["missing intent with note", { dispatch: d0, notes: { [handle]: "Could not reach the API" } }],
      ["last attempt", { dispatch: d0, policy: lastAttempt }],
      ["unknown dispatch", { dispatch: "d_unknown" }],
      ["reserved", { dispatch: d3, intents: { [fixture.handles[3]]: "completed" } }],
      ["continuation ready", { dispatch: d0, policy, intents: completed, continuations: entry("ready", fixture.claims[0]) }],
      ["continuation without policy", { dispatch: d0, intents: completed, continuations: entry("ready", fixture.claims[0]) }],
      ["continuation depth mismatch", { dispatch: d0, policy, intents: completed, continuations: entry("depth_limit", fixture.claims[0]) }],
      ["continuation other claim", { dispatch: d0, policy, intents: completed, continuations: entry("ready", fixture.claims[1]) }],
      ["continuation pending limit", { dispatch: d0, policy: tight, intents: completed, continuations: entry("ready", fixture.claims[0]) }],
      ["continuation receipt missing", { dispatch: d0, policy, intents: completed, continuations: { config, entry: null, missing: true } }],
      ["continuation failed intent", { dispatch: d0, policy, intents: { [handle]: "failed" }, continuations: entry("ready", fixture.claims[0]) }],
    ];
    expectGolden(
      "finishOperations",
      "cases",
      cases.map(([, input]) => oracleResult(() => finishCommitOperations(replayText(fixture.ledger), input.dispatch, input.intents ?? {}, generic(input.effects ?? {}), input.policy ?? null, input.continuations ?? null, input.notes ?? {}))),
      cases.map(([label]) => label)
    );
  });

  it("verifies a planned successor against its admission", () => {
    const fixture = lifecycleFixture();
    const handle = fixture.handles[0];
    const digest = routes.messageDigest("Audit page 2");
    const receipt = parseContinuationReceipt(JSON.stringify([{ claim_handle: handle, claim_id: fixture.claims[0], message_sha256: digest, status: "ready" }]));
    /** @type {any[]} */
    const verified = [];
    const continuations = {
      config: { route: "workqueue", maxDepth: 1 },
      missing: false,
      entry: { message: "Audit page 2", message_sha256: digest, index: 0, receipt },
      verify: (/** @type {any} */ child, /** @type {any} */ claim) => verified.push([child.kind, claim.handle]),
    };
    const operations = finishCommitOperations(replayText(fixture.ledger), fixture.dispatches[0], { [handle]: "completed" }, {}, lifecyclePolicy(16, 3), continuations, {});
    expect(operations.map((/** @type {any} */ operation) => operation.kind)).toEqual(["Completion", "Work"]);
    expect(verified).toEqual([["Work", handle]]);
  });

  it("plans an issue-route successor and refuses an unapproved destination", () => {
    const fixture = lifecycleFixture();
    const handle = fixture.handles[0];
    const digest = routes.messageDigest("Audit page 2");
    const issue = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "9", number: "4" };
    const receipt = parseContinuationReceipt(JSON.stringify([{ claim_handle: handle, claim_id: fixture.claims[0], message_sha256: digest, status: "ready", issue }]));
    /** @param {string} route */
    const continuations = route => ({ config: { route, maxDepth: 1 }, missing: false, entry: { message: "Audit page 2", message_sha256: digest, index: 0, receipt } });
    const operations = finishCommitOperations(replayText(fixture.ledger), fixture.dispatches[0], { [handle]: "completed" }, {}, lifecyclePolicy(16, 3), continuations("issue"), {});
    expect(operations.map((/** @type {any} */ operation) => operation.kind)).toEqual(["Completion", "Work"]);
    expect(operations[1].continuation).toMatchObject({ route: "issue", message: "Audit page 2", remaining: 0 });
    const unapproved = validatePolicy(decodeStrict(`{"version":6,"pending_limit":16,"issues":false,"effect_scope":"owner/repo","workers":["other"],"pools":{"default":{"concurrency":4,"max_attempts":3}}}`));
    expect(() => finishCommitOperations(replayText(fixture.ledger), fixture.dispatches[0], { [handle]: "completed" }, {}, unapproved, continuations("issue"), {})).toThrow(
      "continuation_destination_invalid: worker worker or pool default is no longer approved"
    );
  });
});

describe("work_queue_finish continuation routes", () => {
  it("bounds the available depth (golden continuation.availableDepth)", () => {
    const inputs = [
      { compiled_max_depth: 1 },
      { compiled_max_depth: 16, inbound_remaining: 3 },
      { compiled_max_depth: 2, inbound_remaining: 9 },
      { compiled_max_depth: 0 },
      { compiled_max_depth: 17 },
      { compiled_max_depth: "2" },
      { compiled_max_depth: 3, inbound_remaining: 16 },
      { compiled_max_depth: 3, inbound_remaining: -1 },
      { compiled_max_depth: 3, inbound_remaining: null },
      { compiled_max_depth: 3, inbound_remaining: 0 },
    ];
    const lines = inputs.map(input => oracleResult(() => routes.availableDepth(/** @type {any} */ input.compiled_max_depth, Object.hasOwn(input, "inbound_remaining") ? input.inbound_remaining : undefined)));
    expectGolden("continuation.availableDepth", "cases", lines, indexLabels(inputs.length));
  });

  it("collects the routed request (golden continuation.collectRoutedRequest)", () => {
    /** @param {Record<string, unknown>} [fields] */
    const request = fields => ({ type: "request_continuation", message: "Audit page 2", ...fields });
    const worker = { claims: [{ handle: "h1" }] };
    /** @type {Array<{items: unknown, assignment?: any}>} */
    const inputs = [
      { items: [] },
      { items: [{ type: "noop", message: "x" }, request()] },
      { items: [request({ type: "request-continuation", timestamp: "t", output_id: "o" })] },
      { items: [request()], assignment: worker },
      { items: [request({ claim_handle: "h1" })], assignment: worker },
      { items: [request({ claim_handle: "h2" })], assignment: worker },
      { items: [request({ claim_handle: "h1" })] },
      { items: [request(), request()] },
      { items: [request({ route: "dispatch" })] },
      { items: [request({ message: "   " })] },
      { items: [request({ message: "x".repeat(16385) })] },
      { items: [request()], assignment: { claims: [] } },
      { items: [request()], assignment: null },
      { items: "x" },
    ];
    const lines = inputs.map(input => oracleResult(() => routes.collectRoutedRequest(input.items, { assignment: input.assignment ?? null })));
    expectGolden("continuation.collectRoutedRequest", "cases", lines, indexLabels(inputs.length));
  });

  it("digests messages and parses evidence (goldens continuation.messageDigest, continuation.parseEvidence)", () => {
    expectGolden(
      "continuation.messageDigest",
      "cases",
      ["Audit page 2", "é", 3].map(message => oracleResult(() => routes.messageDigest(/** @type {any} */ message))),
      indexLabels(3)
    );
    const sha = "ab".repeat(32);
    const evidence = [`500:1:${sha}`, `500:0:${sha}`, `0500:1:${sha}`, `500:1:${sha.toUpperCase()}`, 500, `123456789012345678901:1:${sha}`];
    expectGolden(
      "continuation.parseEvidence",
      "cases",
      evidence.map(value => oracleResult(() => routes.parseContinuationEvidence(value))),
      indexLabels(evidence.length)
    );
  });

  it("reads the bound agent output (golden continuation.readBoundAgentOutput)", () => {
    const output = `{"items":[{"type":"request_continuation","message":"Audit page 2"}],"errors":[]}`;
    const sha = "ab".repeat(32);
    /** @param {string} content */
    const bound = content => ({ content, evidence: `500:1:${sha256Text(content)}` });
    /** @type {Array<{content?: string, evidence: string}>} */
    const reads = [
      bound(output),
      { content: output, evidence: `500:2:${sha256Text(output)}` },
      { content: output, evidence: `501:1:${sha256Text(output)}` },
      { content: output, evidence: `500:1:${sha}` },
      { evidence: `500:1:${sha256Text(output)}` },
      bound(`{"items":[],"errors":["x"]}`),
      bound(`{"items":{}}`),
      bound("nope"),
    ];
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-finish-"));
    try {
      const lines = reads.map((input, index) => {
        const file = path.join(dir, `agent_output_${index}.json`);
        if (input.content !== undefined) {
          fs.writeFileSync(file, input.content);
        }
        return oracleResult(() => routes.readBoundAgentOutput({ path: file, evidence: input.evidence, context: { runId: "500", runAttempt: "1" } }));
      });
      expectGolden("continuation.readBoundAgentOutput", "cases", lines, indexLabels(reads.length));
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("sanitizes continuation messages (golden continuation.sanitizeMessage)", () => {
    const messages = ["Audit page 2 of the docs, then report back.", "Fix lint in pkg/workqueue (step 3; part B)."];
    expectGolden(
      "continuation.sanitizeMessage",
      "cases",
      messages.map(message => oracleResult(() => routes.sanitizeContinuationMessage(message))),
      indexLabels(messages.length)
    );
  });

  it("asserts the continuation budget (golden continuation.assertBudget)", () => {
    const budgets = [
      { payload: { task: "x" }, continuation: { route: "workqueue", message: "m", remaining: 0 } },
      { payload: { task: "x".repeat(16000) }, continuation: { route: "workqueue", message: "m".repeat(1000), remaining: 0 } },
    ];
    expectGolden(
      "continuation.assertBudget",
      "cases",
      budgets.map(input => oracleResult(() => assertBudget(null, input))),
      indexLabels(budgets.length)
    );
  });

  it("parses manager receipts (golden continuation.parseReceipt)", () => {
    const sha = "ab".repeat(32);
    const receipt = { claim_handle: "h1", claim_id: "c1", message_sha256: sha, status: "ready" };
    const issue = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "9", number: "4" };
    /** @param {string} key @param {unknown} value */
    const withField = (key, value) => {
      /** @type {Record<string, unknown>} */
      const copied = { ...receipt };
      if (value === null) {
        delete copied[key];
      } else {
        copied[key] = value;
      }
      return copied;
    };
    const raws = [
      "",
      "[]",
      JSON.stringify([receipt]),
      JSON.stringify([receipt, receipt]),
      "{",
      JSON.stringify([withField("status", "depth_limit")]),
      JSON.stringify([withField("status", "other")]),
      JSON.stringify([withField("extra", true)]),
      JSON.stringify([withField("claim_id", null)]),
      JSON.stringify([withField("claim_handle", "")]),
      JSON.stringify([withField("message_sha256", "x")]),
      JSON.stringify([withField("issue", issue)]),
      JSON.stringify([withField("issue", { kind: "pull_request" })]),
      JSON.stringify([null]),
      JSON.stringify({}),
    ];
    expectGolden(
      "continuation.parseReceipt",
      "cases",
      raws.map(raw => oracleResult(() => parseContinuationReceipt(raw))),
      indexLabels(raws.length)
    );
  });

  it.each([
    ["an oversized list", "[" + " ".repeat(65536) + "]", "continuation_receipt_invalid: work_queue_continuations is not bounded JSON"],
    [
      "an approval Issue on a depth_limit receipt",
      JSON.stringify([{ claim_handle: "h1", claim_id: "c1", message_sha256: "ab".repeat(32), status: "depth_limit", issue: { kind: "issue" } }]),
      "continuation_receipt_invalid: only a ready receipt carries an approval Issue",
    ],
  ])("rejects a receipt with %s", (_label, raw, message) => {
    expect(() => parseContinuationReceipt(raw)).toThrow(message);
  });

  it("reads the compiled route (golden continuation.readConfig)", () => {
    const envs = [
      {},
      { GH_AW_CONTINUATION_ROUTE: "workqueue" },
      { GH_AW_CONTINUATION_ROUTE: "issue", GH_AW_CONTINUATION_MAX_DEPTH: "16" },
      { GH_AW_CONTINUATION_ROUTE: "dispatch" },
      { GH_AW_CONTINUATION_ROUTE: "workqueue", GH_AW_CONTINUATION_MAX_DEPTH: "17" },
      { GH_AW_CONTINUATION_ROUTE: "workqueue", GH_AW_CONTINUATION_MAX_DEPTH: "03" },
    ];
    expectGolden(
      "continuation.readConfig",
      "cases",
      envs.map(env => oracleResult(() => readContinuationConfig(env))),
      indexLabels(envs.length)
    );
  });
});

// The routed finish of S9 under global
// safe-output authorization, with the in-process authorizer stubbed.
describe("work_queue_finish continuation admission", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  const fixture = JSON.parse(fs.readFileSync(path.join(SCENARIOS, "S9.json"), "utf8"));
  const step = fixture.scenario.steps[0];

  /** Runs the admitted step of S9 under global authorization; returns its report. */
  async function finishUnderAuthorization() {
    const env = { ...step.env, GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: `{"authorization":{"endpoint":"https://authority.example/decide"}}` };
    const [report] = await runScenario({ ...fixture, scenario: { ...fixture.scenario, steps: [{ ...step, env }] } });
    return JSON.parse(report);
  }

  /** @param {number} remaining */
  const allowed = remaining => ({ decision: { state: "allowed" }, digest: "d", evidencePath: "/evidence.json", remaining_validity_ms: remaining });

  it("admits the successor and records the confirmed outcome", async () => {
    const authorize = vi.spyOn(authorizer, "authorizeAdmission").mockResolvedValue(allowed(60_000));
    const record = vi.spyOn(authorizer, "recordAuthorizationOutcome").mockReturnValue({ evidenceRecorded: true });
    const report = await finishUnderAuthorization();
    expect(report.exit).toBe(0);
    expect(report.ledger).toContain('"kind":"Work"');
    expect(authorize).toHaveBeenCalledTimes(1);
    const [{ requirement, inputs }] = authorize.mock.calls[0];
    expect(requirement).toEqual({ endpoint: "https://authority.example/decide" });
    expect(Object.keys(inputs)).toEqual(["artifact", "child", "parent", "receipt", "repository"]);
    expect(inputs.artifact).toMatchObject({ run_id: "500", run_attempt: 1 });
    expect(record.mock.calls.map(([options]) => options.operationStatus)).toEqual(["confirmed"]);
  });

  it("fails closed on an expired admission", async () => {
    /** @type {string[]} */
    const calls = [];
    vi.spyOn(authorizer, "authorizeAdmission").mockImplementation(async () => (calls.push("authorize"), allowed(-1000)));
    vi.spyOn(authorizer, "expireAdmission").mockImplementation(() => void calls.push("expire"));
    vi.spyOn(authorizer, "recordAuthorizationOutcome").mockImplementation(({ operationStatus }) => (calls.push(`record ${operationStatus}`), {}));
    const report = await finishUnderAuthorization();
    expect(report.exit).toBe(1);
    expect(report.ledger).toBe(fixture.scenario.ledger);
    expect(calls).toEqual(["authorize", "expire", "record skipped"]);
  });

  it("publishes nothing when the authorizer refuses", async () => {
    vi.spyOn(authorizer, "authorizeAdmission").mockRejectedValue(Object.assign(new Error("ERR_SAFE_OUTPUT_AUTHORIZATION: denied"), { reason_code: "denied" }));
    const record = vi.spyOn(authorizer, "recordAuthorizationOutcome");
    const report = await finishUnderAuthorization();
    expect(report.exit).toBe(1);
    expect(report.ledger).toBe(fixture.scenario.ledger);
    expect(record).not.toHaveBeenCalled();
  });
});

// The finish step of S9 with one input changed; the fake core of the step is
// captured from createRuntime to read its log lines and failure.
describe("work_queue_finish step", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  const runtimeModule = require("./work_queue_runtime.cjs");
  const fixture = JSON.parse(fs.readFileSync(path.join(SCENARIOS, "S9.json"), "utf8"));
  const step = fixture.scenario.steps[0];
  const receipt = JSON.parse(step.env.GH_AW_WORK_QUEUE_CONTINUATIONS)[0];
  const dispatchId = JSON.parse(step.event.inputs.work_queue_assignment).dispatch_id;
  const issue = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "9", number: "4" };
  /** @param {Record<string, unknown>} fields */
  const receipts = fields => JSON.stringify([{ ...receipt, ...fields }]);

  /**
   * Runs the S9 finish step with env overrides.
   * @param {{env?: Record<string, string>, event?: unknown, args?: string[], policy?: unknown}} [change]
   */
  async function finish({ env = {}, event = step.event, args = [], policy = fixture.scenario.policy } = {}) {
    /** @type {any} */
    let core = null;
    const create = runtimeModule.createRuntime;
    vi.spyOn(runtimeModule, "createRuntime").mockImplementation((/** @type {any} */ options) => ((core = options.core), create(options)));
    const [raw] = await runScenario({ ...fixture, scenario: { ...fixture.scenario, policy, steps: [{ ...step, env: { ...step.env, ...env }, event, args }] } });
    const report = JSON.parse(raw);
    const steps = core.records.info.filter((/** @type {string} */ line) => /^Work queue (finish|continuation)/.test(line));
    return { report, records: core.records, steps, successor: report.ledger.includes('"continuation":{') };
  }

  it.each([
    ["a receipt of another handle", { GH_AW_WORK_QUEUE_CONTINUATIONS: receipts({ claim_handle: "h2" }) }, "continuation_receipt_mismatch: receipt does not match a request of its original Claim"],
    ["a receipt of another message", { GH_AW_WORK_QUEUE_CONTINUATIONS: receipts({ message_sha256: "ab".repeat(32) }) }, "continuation_receipt_mismatch: receipt message digest does not match the bound request"],
    ["an issue route without an approval Issue", { GH_AW_CONTINUATION_ROUTE: "issue" }, "continuation_receipt_mismatch: receipt does not match the compiled issue route"],
    ["a workqueue route with an approval Issue", { GH_AW_WORK_QUEUE_CONTINUATIONS: receipts({ issue }) }, "continuation_receipt_mismatch: receipt does not match the compiled workqueue route"],
    ["no receipt for a completed request", { GH_AW_WORK_QUEUE_CONTINUATIONS: "" }, "continuation_receipt_missing: completed Claim h1 requested a continuation without an accepted receipt"],
    ["a receipt without a request", { GH_AW_CONTINUATION_EVIDENCE: "", GH_AW_AGENT_OUTPUT: "" }, "continuation_receipt_mismatch: receipt does not match a request of its original Claim"],
    ["agent output without evidence", { GH_AW_CONTINUATION_EVIDENCE: "" }, "continuation_evidence_invalid: agent output exists without its bound continuation evidence"],
    ["a handler configuration that is not an object", { GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: "[]" }, "continuation_config_invalid: safe-output handler configuration must be an object"],
  ])("fails without publishing on %s", async (_label, env, message) => {
    const { report, records } = await finish({ env });
    expect(report.exit).toBe(1);
    expect(report.ledger).toBe(fixture.scenario.ledger);
    expect(records.failed).toEqual([message]);
  });

  it("fails on an unknown Dispatch", async () => {
    const event = { inputs: { work_queue_assignment: JSON.stringify({ version: 6, dispatch_id: dispatchId.replace(/_1$/, "_9") }) } };
    const { report, records } = await finish({ event });
    expect(report.exit).toBe(1);
    expect(records.failed).toEqual(["work_queue_assignment_unknown: the assigned Dispatch is not in the ledger"]);
  });

  it("warns about the orphaned approval Issue of an unpublished issue-route finish", async () => {
    const { report, records } = await finish({ env: { GH_AW_CONTINUATION_ROUTE: "issue", GH_AW_WORK_QUEUE_CONTINUATIONS: receipts({ issue }), GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: "[]" } });
    expect(report.exit).toBe(1);
    expect(records.warning).toEqual(["Work queue finish was not published; continuation approval Issue(s) #4 pin no successor and cannot release work."]);
  });

  it("queues an issue-route successor awaiting its approval Issue", async () => {
    const { report, records, successor } = await finish({ env: { GH_AW_CONTINUATION_ROUTE: "issue", GH_AW_WORK_QUEUE_CONTINUATIONS: receipts({ issue }) } });
    expect(report.exit).toBe(0);
    expect(successor).toBe(true);
    expect(records.info.filter((/** @type {string} */ line) => line.startsWith("Work queue continuation of h1: queued Work ") && line.endsWith(" awaiting approval Issue #4"))).toHaveLength(1);
  });

  it.each([
    ["no continuation route", { GH_AW_CONTINUATION_ROUTE: "" }, []],
    ["no request and no receipt", { GH_AW_CONTINUATION_EVIDENCE: "", GH_AW_AGENT_OUTPUT: "", GH_AW_WORK_QUEUE_CONTINUATIONS: "" }, ["Work queue finish: no bound agent output; no continuation can be admitted"]],
  ])("completes without a successor on %s", async (_label, env, infos) => {
    const { report, steps, successor } = await finish({ env });
    expect(report.exit).toBe(0);
    expect(report.outputs.work_queue_outcome).toBe("completed");
    expect(successor).toBe(false);
    expect(steps).toEqual([...infos, `Work queue finish: ${dispatchId} completed (committed)`]);
  });

  it("completes without projecting Issues when no policy is compiled", async () => {
    const { report, steps } = await finish({ env: { GH_AW_CONTINUATION_ROUTE: "" }, policy: null });
    expect(report.exit).toBe(0);
    expect(report.api_writes).toEqual([]);
    expect(steps).toEqual([`Work queue finish: ${dispatchId} completed (committed)`]);
  });

  it.each([
    ["no assignment", { inputs: {} }, [], 0, { info: ["Work queue finish: this run has no work_queue_assignment"], failed: [] }],
    ["a required missing assignment", { inputs: {} }, ["--require-assignment"], 1, { info: [], failed: ["work_queue_assignment_required"] }],
  ])("publishes nothing with %s", async (_label, event, args, exit, logs) => {
    const { report, records } = await finish({ event, args });
    expect(report.exit).toBe(exit);
    expect(report.ledger).toBe(fixture.scenario.ledger);
    expect({ info: records.info, failed: records.failed }).toEqual(logs);
  });

  it("publishes nothing in a staged preview", async () => {
    const { report, records } = await finish({ env: { GH_AW_SAFE_OUTPUTS_STAGED: "true" } });
    expect(report.exit).toBe(0);
    expect(report.ledger).toBe(fixture.scenario.ledger);
    expect(records.info).toEqual(["Work queue finish: staged preview; no finish commit published"]);
  });

  it("reads the authorization requirement of the routed handler", async () => {
    const authorize = vi.spyOn(authorizer, "authorizeAdmission").mockResolvedValue({ decision: { state: "allowed" }, evidencePath: "/evidence.json", remaining_validity_ms: 60_000 });
    vi.spyOn(authorizer, "recordAuthorizationOutcome").mockReturnValue({});
    const config = JSON.stringify({ request_continuation: { authorization: { endpoint: "https://routed.example/decide" } }, authorization: { endpoint: "https://global.example/decide" } });
    const { report, successor } = await finish({ env: { GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: config } });
    expect(report.exit).toBe(0);
    expect(successor).toBe(true);
    expect(authorize.mock.calls[0][0].requirement).toEqual({ endpoint: "https://routed.example/decide" });
  });

  it.each([
    ["an error with a code", Object.assign(new Error("authority unreachable"), { code: "authority_down" }), "authority_down: authority unreachable"],
    ["an error without a code", new Error("authority unreachable"), "continuation_authorization_failed: authority unreachable"],
    ["a non-error value", "refused", "continuation_authorization_failed: refused"],
  ])("fails on an authorizer rejection with %s", async (_label, failure, message) => {
    vi.spyOn(authorizer, "authorizeAdmission").mockRejectedValue(failure);
    const { report, records } = await finish({ env: { GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: `{"authorization":{"endpoint":"https://authority.example/decide"}}` } });
    expect(report.exit).toBe(1);
    expect(report.ledger).toBe(fixture.scenario.ledger);
    expect(records.failed).toEqual([message]);
  });
});
