// @ts-check
import { describe, it, expect, afterEach, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const claim = require("./work_queue_claim.cjs");
const { decodeStrict, canonicalValue } = require("./work_queue_codec.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const { createRuntime } = require("./work_queue_runtime.cjs");
const { MemoryLedgerStore } = require("./work_queue_memory_store.test_helpers.cjs");
const { buildLedger, workerQueue } = require("./work_queue_client.test_helpers.cjs");

const ASSIGNMENT = `{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":{"task":"x"},"result_refs":[]}]}`;
const INBOUND = `{"inputs":{"work_queue_assignment":"{\\"version\\":6,\\"dispatch_id\\":\\"d1\\"}"}}`;
const ENABLED = { GH_AW_WORK_QUEUE_ENABLED: "true" };
const OBSERVER = { GH_AW_WORK_QUEUE_ENABLED: "true", GH_AW_WORK_QUEUE_ROLE: "observer" };

/** @param {string} role @param {string} worker */
const snapshot = (role, worker) => `{"version":6,"sha":"abc","transactionLog":"","origin":{},"role":"${role}","worker":${worker}}`;
/** @param {string} tail */
const dispatcher = (tail = "") => `{"version":${tail === "v5" ? 5 : 6},"sha":null,"transactionLog":"","origin":{},"role":"dispatcher","worker":null${tail === "v5" ? "" : tail}}`;

const dirs = [];
function tempDir() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "wq-claim-"));
  dirs.push(dir);
  return dir;
}
afterEach(() => {
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

/** The context cases: [label, {env?, snapshot?, event?}]. */
const CONTEXT_CASES = [
  ["disabled", { snapshot: snapshot("worker", ASSIGNMENT) }],
  ["worker", { env: ENABLED, snapshot: snapshot("worker", ASSIGNMENT), event: decodeStrict(INBOUND) }],
  ["worker without event", { env: ENABLED, snapshot: snapshot("worker", ASSIGNMENT) }],
  ["worker foreign dispatch", { env: ENABLED, snapshot: snapshot("worker", ASSIGNMENT), event: decodeStrict(INBOUND.replace("d1", "d2")) }],
  ["worker without inbound", { env: ENABLED, snapshot: snapshot("worker", ASSIGNMENT), event: {} }],
  ["missing snapshot", { env: ENABLED }],
  ["missing observer snapshot", { env: OBSERVER }],
  ["invalid role", { env: { ...ENABLED, GH_AW_WORK_QUEUE_ROLE: "admin" }, snapshot: snapshot("worker", ASSIGNMENT) }],
  ["role conflict", { env: { ...ENABLED, GH_AW_WORK_QUEUE_ROLE: "dispatcher" }, snapshot: snapshot("worker", ASSIGNMENT) }],
  ["dispatcher", { env: ENABLED, snapshot: dispatcher() }],
  ["dispatcher with worker", { env: ENABLED, snapshot: snapshot("dispatcher", ASSIGNMENT) }],
  ["observer snapshot", { env: ENABLED, snapshot: snapshot("observer", "null") }],
  ["observer configured", { env: OBSERVER, snapshot: snapshot("observer", "null") }],
  ["settled worker", { env: ENABLED, snapshot: snapshot("worker", "null"), event: decodeStrict(INBOUND) }],
  ["visible ids", { env: ENABLED, snapshot: dispatcher(`,"visible_work_ids":["a","b"]`) }],
  ["invalid visible id", { env: ENABLED, snapshot: dispatcher(`,"visible_work_ids":[""]`) }],
  ["version 5", { env: ENABLED, snapshot: dispatcher("v5") }],
  ["unknown field", { env: ENABLED, snapshot: dispatcher(`,"x":1`) }],
  ["malformed", { env: ENABLED, snapshot: "{" }],
];

/** readClaimTestScope: the Claim scope of a context case. @param {any} input */
function scopeOf(input) {
  const dir = tempDir();
  const env = { ...input.env, GH_AW_WORK_QUEUE_SNAPSHOT: path.join(dir, input.snapshot === undefined ? "absent.json" : "snapshot.json") };
  if (input.snapshot !== undefined) fs.writeFileSync(env.GH_AW_WORK_QUEUE_SNAPSHOT, input.snapshot);
  return claim.readClaimScopeContext({ env }, input.event ?? null, input.event !== undefined);
}

describe("work_queue_claim goldens", () => {
  it("normalizeAssignment", () => {
    const shape = (/** @type {string} */ extra, work = "{}", refs = "[]") => `{"dispatch_id":"d1","claims":[{"handle":"h1","claim_id":"c1","work_id":"w1","work":${work},"result_refs":${refs}${extra}}]}`;
    const values = [
      ASSIGNMENT,
      "null",
      `{"claims":[]}`,
      `{"dispatch_id":"d1","claims":[{},{}]}`,
      shape("").replace(/\}$/, `,"extra":1}`),
      shape("").replace(`"dispatch_id":"d1",`, ""),
      shape("").replace(`"d1"`, `""`),
      shape("", "[]"),
      shape("", "{}", "{}"),
      shape(`,"other":1`),
      shape(`,"continuation":{}`),
      shape(`,"steering":{}`),
      shape("").replace(`"h1"`, "5"),
      shape("", "{}", `[{"work_id":"a","result_commit_id":"r","descriptor":[]}]`),
      shape("", "{}", `[{"work_id":"a","result_commit_id":"r"}]`),
      shape("", "{}", `[{"work_id":"a","result_commit_id":"r","descriptor":{}}]`),
      shape("", "{}", `[{"work_id":"a","result_commit_id":"r","descriptor":[]},{"work_id":"a","result_commit_id":"s","descriptor":[]}]`),
      shape("", `{"big":"${"x".repeat(70000)}"}`),
    ];
    expectGolden(
      "normalizeAssignment",
      "cases",
      values.map(value => oracleResult(() => claim.normalizeAssignment(decodeStrict(value)))),
      values
    );
  });

  it("normalizeClaimScope", () => {
    const messages = [
      `{"type":"noop"}`,
      `{"type":"noop","claim_handle":"h1"}`,
      `{"type":"noop","claim_handle":"h2"}`,
      `{"type":"noop","claim_handle":7}`,
      `{"type":"noop","claim_id":"c1","work_id":"w1"}`,
      `{"type":"noop","claim_id":"c2"}`,
      `{"type":"noop","work_id":{}}`,
      `{"type":"noop","run_id":"1"}`,
      `{"type":"approve_workflow_run","run_id":"1"}`,
      `{"type":"noop","authorized":true}`,
      `{"type":"noop","assignment":{}}`,
      `{"type":"noop","work_queue_claim":"x"}`,
      `{"type":"noop","run_attempt":1}`,
      `[]`,
      `"text"`,
    ];
    const lines = messages.map(message => oracleResult(() => claim.normalizeClaimScope(decodeStrict(message), decodeStrict(ASSIGNMENT))));
    lines.push(oracleResult(() => claim.normalizeClaimScope({}, {})));
    expectGolden("normalizeClaimScope", "cases", lines, messages);
  });

  it("claimContext", () => {
    const lines = CONTEXT_CASES.map(([, input]) => oracleResult(() => claim.claimContextResult(scopeOf(input))));
    expectGolden(
      "claimContext",
      "cases",
      lines,
      CONTEXT_CASES.map(([label]) => String(label))
    );
  });

  it("normalizeRuntimeMessage", () => {
    /** @type {[string, any][]} */
    const cases = [];
    for (const message of [`{"type":"noop"}`, `{"type":"missing_tool","claim_handle":"h1"}`, `{"type":"add_comment","claim_handle":"h2"}`, `{"type":"work_queue_submit"}`]) {
      for (const [label, input] of CONTEXT_CASES) cases.push([`${label} ${message}`, { .../** @type {any} */ input, message }]);
    }
    for (const message of [`{"type":"work_queue_submit"}`, `{"type":"noop"}`]) cases.push([`observer without snapshot ${message}`, { env: OBSERVER, message }]);
    const lines = cases.map(([, input]) =>
      oracleResult(() => {
        const env = input.env ?? {};
        return claim.normalizeRuntimeMessage(decodeStrict(input.message), scopeOf(input), "", claim.queueEnabled(env), env.GH_AW_WORK_QUEUE_ROLE ?? "");
      })
    );
    expectGolden(
      "normalizeRuntimeMessage",
      "cases",
      lines,
      cases.map(([label]) => label)
    );
  });

  it("effectLine", () => {
    const effects = [
      `{"claim_handle":"h1","kind":"issue","repository":"o/r","number":5,"id":7,"outcome":"succeeded"}`,
      `{"claim_handle":"h1","kind":"git_ref","output_type":"git_tree","repository":"o/r","id":"abc","claim_ref":"refs/heads/x","claim_ref_prefix":"x"}`,
      `{"claim_handle":"h1","kind":"issue","repository":"o/r","claim_ref":"refs/heads/x","commit":"c","status":"unverified"}`,
      `{"claim_handle":"h1","kind":"graphql","repository":null,"output_type":null}`,
      `{"claim_handle":"h1","kind":"issue","number":0,"id":""}`,
      `{"kind":"issue"}`,
      `{"claim_handle":"h1"}`,
    ];
    expectGolden(
      "effectLine",
      "cases",
      effects.map(effect => oracleResult(() => canonicalValue(claim.effectLine(decodeStrict(effect))))),
      effects
    );
  });

  it("failureNote", () => {
    const note = (/** @type {string} */ type, /** @type {string} */ field, /** @type {unknown} */ value) => ({ type, [field]: value });
    const cases = [
      [],
      [note("noop", "message", "  Nothing   to\tdo here \n")],
      [note("report_incomplete", "reason", "Blocked on review")],
      [note("report_missing_tool", "reason", "needs jq")],
      [note("report_missing_data", "reason", "no logs")],
      [note("noop", "message", "first"), note("create_issue", "title", "x"), note("report_incomplete", "reason", "second")],
      [note("noop", "message", "earlier"), note("noop", "message", 7)],
      [note("noop", "message", " \n\t ")],
      [note("create_issue", "title", "x"), note("report-incomplete", "reason", "dashed")],
      [note("noop", "message", "word ".repeat(400))],
      [note("noop", "message", `"q" `.repeat(300))],
      [note("noop", "message", "é ü ".repeat(300))],
      [note("noop", "message", "x".repeat(1022))],
      [note("noop", "message", "x".repeat(1023))],
      [note("noop", "message", "a\u00a0\u2003b\u2028c\u0085d")],
    ];
    expectGolden(
      "failureNote",
      "cases",
      cases.map(messages => oracleResult(() => claim.failureNoteText(messages)))
    );
  });
});

describe("work_queue_claim artifacts and files", () => {
  const assignment = claim.normalizeAssignment(decodeStrict(ASSIGNMENT));
  const runtime = (/** @type {Record<string, string>} */ env = {}) => {
    const warnings = /** @type {string[]} */ [];
    return { env, warnings, core: { warning: (/** @type {string} */ text) => warnings.push(text) } };
  };

  it("checks Claim artifact namespaces and refuses redirects", () => {
    const dir = fs.realpathSync(tempDir());
    const { namespace, path: base } = claim.claimArtifact(runtime(), { assignment, base: dir });
    expect(base).toBe(path.join(dir, "claims", namespace));
    expect(claim.claimArtifact(runtime(), { assignment, filename: path.join(dir, "out.json") }).path).toBe(path.join(base, "out.json"));
    fs.mkdirSync(base, { recursive: true });
    fs.writeFileSync(path.join(base, "a.txt"), "x");
    expect(() => claim.claimArtifact(runtime(), { assignment, check_dir: base, check_file: path.join(base, "a.txt") })).not.toThrow();
    const escape = /** @param {() => unknown} fn */ fn => expect(fn).toThrow(/work_queue_claim_scope: artifact (file|directory)/);
    escape(() => claim.claimArtifact(runtime(), { assignment, check_dir: base, check_file: path.join(dir, "a.txt") }));
    escape(() => claim.claimArtifact(runtime(), { assignment, check_dir: path.join(dir, "claims", "other") }));
    fs.symlinkSync(path.join(dir, "outside.txt"), path.join(base, "link.txt"));
    fs.writeFileSync(path.join(dir, "outside.txt"), "y");
    escape(() => claim.claimArtifact(runtime(), { assignment, check_dir: base, check_file: path.join(base, "link.txt") }));
    const other = path.join(dir, "elsewhere", "claims", namespace);
    fs.mkdirSync(other, { recursive: true });
    fs.mkdirSync(path.join(dir, "linked", "claims"), { recursive: true });
    fs.symlinkSync(other, path.join(dir, "linked", "claims", namespace));
    escape(() => claim.claimArtifact(runtime(), { assignment, check_dir: path.join(dir, "linked", "claims", namespace) }));
    expect(() => claim.claimArtifact(runtime(), {})).toThrow(/unexpected EOF/);
  });

  it("appends succeeded visible effects and reads them back by Claim", () => {
    const file = path.join(tempDir(), "nested", "effects.jsonl");
    const effects = [
      { claim_handle: "h1", kind: "issue", repository: "o/r", number: 5, outcome: "succeeded" },
      { claim_handle: "h1", kind: "git_blob", repository: "o/r", outcome: "succeeded" },
      { claim_handle: "h2", kind: "comment", repository: "o/r", id: 9, outcome: "failed" },
      "not an effect",
    ];
    expect(claim.effectAppend(runtime(), { effects, file })).toEqual({ lines: 1 });
    expect(fs.readFileSync(file, "utf8")).toBe(`{"claim_handle":"h1","kind":"issue","resource":{"number":5,"repository":"o/r"}}\n`);
    expect({ ...claim.readClaimEffects(file) }).toEqual({ h1: [{ kind: "issue", resource: { number: 5, repository: "o/r" } }] });
    expect({ ...claim.readClaimEffects(path.join(tempDir(), "absent")) }).toEqual({});
    fs.appendFileSync(file, `{"claim_handle":"h1"}\n`);
    expect(() => claim.readClaimEffects(file)).toThrow("work_queue_effects_invalid");
    const link = path.join(path.dirname(file), "link.jsonl");
    fs.symlinkSync(file, link);
    expect(() => claim.readClaimEffects(link)).toThrow("work_queue_effects_invalid");
    expect(claim.effectsFilePath({})).toBe("/tmp/gh-aw/work-queue.effects.jsonl");
  });

  it("stages failure notes and reads the latest per Claim", () => {
    const file = path.join(tempDir(), "notes.jsonl");
    const step = runtime({ GH_AW_WORK_QUEUE_FAILURE_NOTES: file });
    expect(claim.failureNote(step, { claim_handle: "h1", messages: [{ type: "noop", message: "first" }] })).toEqual({ staged: true });
    expect(claim.failureNote(step, { claim_handle: "h1", messages: [{ type: "missing_data", reason: "x" }] })).toEqual({ staged: false });
    expect(claim.failureNote(step, { claim_handle: "h1", messages: [{ type: "report_incomplete", reason: "second  try" }] })).toEqual({ staged: true });
    expect(() => claim.failureNote(step, { messages: [] })).toThrow("request_invalid: finish.failure-note requires claim_handle and messages");
    expect({ ...claim.readFailureNotes(file, step) }).toEqual({ h1: "second try" });
    fs.appendFileSync(file, `{"claim_handle":"h2"}\n`);
    expect({ ...claim.readFailureNotes(file, step) }).toEqual({});
    expect(step.warnings).toEqual(["Work queue failure notes are invalid; no reason is recorded: request_invalid: failure note has missing or unknown fields (missing: message; allowed: claim_handle, message)"]);
    expect({ ...claim.readFailureNotes(path.join(file, "absent"), step) }).toEqual({});
    const directory = path.join(tempDir(), "notes.jsonl");
    fs.mkdirSync(directory);
    expect({ ...claim.readFailureNotes(directory, step) }).toEqual({});
    expect(step.warnings.at(-1)).toBe("Work queue failure notes are invalid; no reason is recorded: the file is not a regular file of at most 65536 bytes");
  });

  it("refuses an activation snapshot that is not a bounded regular UTF-8 file", () => {
    const dir = tempDir();
    const read = (/** @type {string} */ file) => () => claim.readClaimScopeContext({ env: { ...ENABLED, GH_AW_WORK_QUEUE_SNAPSHOT: file } }, null, false);
    const transport = "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: trusted activation snapshot exceeds its bounded regular-file transport";
    fs.mkdirSync(path.join(dir, "directory"));
    expect(read(path.join(dir, "directory"))).toThrow(expect.objectContaining({ code: "claim_scope_invalid", message: transport }));
    fs.writeFileSync(path.join(dir, "target.json"), snapshot("worker", ASSIGNMENT));
    fs.symlinkSync(path.join(dir, "target.json"), path.join(dir, "link.json"));
    expect(read(path.join(dir, "link.json"))).toThrow(expect.objectContaining({ code: "claim_scope_invalid", message: transport }));
    fs.writeFileSync(path.join(dir, "latin1.json"), Buffer.from([0x7b, 0xff, 0x7d]));
    expect(read(path.join(dir, "latin1.json"))).toThrow(expect.objectContaining({ code: "request_invalid", message: "request_invalid: activation snapshot must be valid UTF-8" }));
  });

  it("drops Claim branch metadata, then every effect, beyond the effect bound", () => {
    const step = runtime();
    const effect = (/** @type {number} */ size) => ({ kind: "git_ref", resource: { repository: "o/r", claim_ref: "x".repeat(size), claim_ref_prefix: "p" } });
    const small = [effect(10)];
    expect(claim.boundedEffects(small, "h1", step)).toBe(small);
    expect(claim.boundedEffects([effect(5000)], "h1", step)).toEqual([{ kind: "git_ref", resource: { repository: "o/r" } }]);
    const many = Array.from({ length: 200 }, () => ({ kind: "issue", resource: { repository: "o/r", number: 1 } }));
    expect(claim.boundedEffects(many, "h1", step)).toEqual([]);
    expect(step.warnings).toEqual(["Claim h1: optional Claim branch cleanup metadata exceeded 4096 bytes and was omitted", "Claim h1: 200 recorded effects exceed 4096 bytes; the Completion records no effects"]);
  });

  it("decides proofs as assertClaimAuthorized", () => {
    const base = { claim_handle: "h1", claim_id: "c1", work_id: "w1", run_id: "1", run_attempt: 1 };
    expect(() => claim.checkClaimProof({ ...base, authorized: true, state: "open" }, "h1")).not.toThrow();
    expect(() => claim.checkClaimProof({ ...base, authorized: false, suppressed: true, state: "open" }, "h1")).toThrow(/cannot suppress an open Claim/);
    expect(() => claim.checkClaimProof({ ...base, authorized: true, suppressed: true, state: "failed" }, "h1")).toThrow(/cannot authorize a suppressed Claim/);
    expect(() => claim.checkClaimProof({ ...base, authorized: true, state: "open" }, "h2")).toThrow(/same-Claim ownership/);
    for (const [state, code, suppressed] of [
      ["cancelled", "claim_cancelled", true],
      ["completed", "claim_already_settled", true],
      ["failed", "claim_failed", true],
      ["unbound", "claim_not_authorized", false],
    ]) {
      let failure;
      try {
        claim.checkClaimProof({ ...base, authorized: false, state, ...(suppressed ? { suppressed } : {}) }, "h1");
      } catch (error) {
        failure = error;
      }
      expect(failure).toBeInstanceOf(claim.ClaimDeniedError);
      expect(failure).toMatchObject({ code, state, suppressed });
      expect(/** @type {any} */ failure.message).toMatch(/^ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: /);
    }
  });

  it("answers claim.context from the request payload", () => {
    const dir = tempDir();
    const env = { ...ENABLED, GH_AW_WORK_QUEUE_SNAPSHOT: path.join(dir, "snapshot.json") };
    fs.writeFileSync(env.GH_AW_WORK_QUEUE_SNAPSHOT, snapshot("worker", ASSIGNMENT));
    const result = claim.claimContext({ env }, { payload: decodeStrict(INBOUND) });
    expect(result).toMatchObject({ role: "worker", assignment: { dispatch_id: "d1" }, identity: { claim_handle: "h1" } });
    expect(claim.claimContext({ env: {} }, {})).toEqual({ scope: null });
  });

  it("authorizes through the ledger state of the bound run", async () => {
    const dispatch = { dispatch_id: "d1", state: "bound", run: { run_id: "7", run_attempt: 1 }, pool: "p", worker_profile: "w" };
    const stub = (/** @type {string} */ state, /** @type {any} */ run = dispatch.run) => ({
      env: { ...ENABLED, GH_AW_WORK_QUEUE_FINISH_INTENT: path.join(tempDir(), "absent.jsonl") },
      core: { warning() {} },
      github: () => ({}),
      runID: () => "7",
      runAttempt: () => 1,
      policy: () => ({ pools: { p: {} }, workers: ["w"], effect_scope: "o/r" }),
      queue: () => ({ read: async () => ({ state: { claims: { c1: { dispatch_id: "d1", work_id: "w1", handle: "h1", state } }, dispatches: { d1: { ...dispatch, run } } } }) }),
    });
    const request = { assignment: decodeStrict(ASSIGNMENT), message: { type: "noop" }, require_completion: false };
    expect(await claim.claimAuthorize(stub("open"), request)).toMatchObject({ authorized: true, state: "open", claim_handle: "h1", run_id: "7", effect_scope: "o/r" });
    await expect(claim.claimAuthorize(stub("open"), { ...request, require_completion: true })).rejects.toMatchObject({ code: "claim_failed", state: "failed", suppressed: true });
    await expect(claim.claimAuthorize(stub("open", { run_id: "8", run_attempt: 1 }), request)).rejects.toMatchObject({ code: "claim_not_authorized", state: "unbound" });
    await expect(claim.claimAuthorize(stub("cancelled"), request)).rejects.toMatchObject({ code: "claim_cancelled", suppressed: true });
  });

  it("replays the ledger once across a pass's runtimes while the queue head is unchanged", async () => {
    const queue = workerQueue();
    const store = new MemoryLedgerStore();
    store.install(Buffer.from(queue.ledger));
    const read = vi.spyOn(store, "read");
    const head = vi.spyOn(store, "head");
    const ledger = { previous: undefined };
    const env = {
      ...ENABLED,
      GITHUB_REPOSITORY: "owner/repo",
      GITHUB_RUN_ID: "200",
      GITHUB_RUN_ATTEMPT: "1",
      GITHUB_WORKFLOW_REF: "owner/repo/.github/workflows/worker.lock.yml@refs/heads/main",
      GH_TOKEN: "t",
      GH_AW_WORK_QUEUE_POLICY: JSON.stringify({ version: 6, pending_limit: 10, issues: false, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 1, max_attempts: 3 } } }),
    };
    const request = decodeStrict(JSON.stringify({ assignment: queue.assignment, message: { type: "noop" }, require_completion: false }));
    const authorize = async () => {
      const runtime = createRuntime({ env, core: { info() {}, warning() {}, debug() {} }, context: { payload: {} }, getOctokit: () => ({}), openStore: () => store, ledger });
      try {
        return await claim.claimAuthorize(runtime, request);
      } finally {
        runtime.close();
      }
    };
    expect(await authorize()).toMatchObject({ authorized: true, state: "open" });
    const headsPerAuthorization = head.mock.calls.length;
    expect(headsPerAuthorization).toBeGreaterThan(0);
    expect(await authorize()).toMatchObject({ authorized: true, state: "open" });
    expect(head).toHaveBeenCalledTimes(2 * headsPerAuthorization);
    expect(read).toHaveBeenCalledTimes(1);
    const workId = queue.assignment.claims[0].work_id;
    const cancelled = buildLedger({
      ledger: queue.ledger,
      steps: [
        {
          actor: { role: "reconciler", repository: "owner/repo", workflow: ".github/workflows/agentics-maintenance.yml", run_id: "300", run_attempt: 1 },
          kind: "release",
          parameters: { dispatch_id: queue.dispatchId, reason: "run_missing" },
          operations: [{ kind: "Release", dispatch_id: queue.dispatchId, reason: "run_missing" }],
        },
        {
          actor: { role: "administrator", repository: "owner/repo" },
          kind: "cancel_work",
          parameters: { work_ids: [workId], reason: "attempts_exhausted" },
          operations: [{ kind: "WorkCancellation", work_id: workId, reason: "attempts_exhausted" }],
        },
      ],
    });
    store.install(Buffer.from(cancelled.ledger));
    await expect(authorize()).rejects.toMatchObject({ code: "claim_cancelled" });
    expect(read).toHaveBeenCalledTimes(2);
  });

  it("normalizes messages against an explicit scope", () => {
    const step = runtime({ GH_AW_WORK_QUEUE_ENABLED: "true" });
    const { items } = claim.claimNormalize(step, {
      assignment,
      snapshot: { sha: null, empty_log: false, worker_null: false },
      current_handle: "h1",
      messages: [{ type: "missing_tool", z: 1, a: 2 }, { type: "noop", claim_handle: "h2" }, "text"],
    });
    expect(items[0]).toEqual({ ok: true, message: { a: 2, claim_handle: "h1", type: "report_missing_tool", z: 1 } });
    expect(Object.keys(items[0].message)).toEqual(["a", "claim_handle", "type", "z"]);
    expect(items[1]).toMatchObject({ ok: false, code: "claim_scope_invalid", message: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: claim_handle is foreign to this assignment" });
    expect(items[2]).toMatchObject({ ok: false, message: "ERR_WORK_QUEUE_CLAIM_SCOPE: work_queue_claim_scope: safe-output message must be an object" });
    expect(claim.claimNormalize(runtime({ GH_AW_WORK_QUEUE_ENABLED: "true", GH_AW_WORK_QUEUE_ROLE: "observer" }), { messages: [{ type: "work_queue_submit" }] }).items[0]).toMatchObject({ ok: false });
  });
});
