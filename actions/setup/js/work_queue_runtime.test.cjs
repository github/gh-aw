// @ts-check
import { describe, it, expect, vi, afterEach } from "vitest";
import { createRequire } from "module";
import { mkdtempSync, rmSync, writeFileSync, readFileSync, symlinkSync } from "fs";
import { tmpdir } from "os";
import path from "path";

const req = createRequire(import.meta.url);
const { createRuntime, validatePolicy, readBounded, readJSONL, appendJSONL, jsonEnv, intEnv, rest, paginate, graphql, httpStatus } = req("./work_queue_runtime.cjs");
const { goJSON, decodeStrict } = req("./work_queue_codec.cjs");
const { expectGolden, oracleResult } = req("./work_queue_golden.test_helpers.cjs");
const { observeQueueOperation, publicationAttempt } = req("./work_queue_telemetry.cjs");
const { MemoryLedgerStore } = req("./work_queue_memory_store.test_helpers.cjs");
const otlp = req("./otlp.cjs");

/** @type {string[]} */
const dirs = [];
afterEach(() => {
  vi.restoreAllMocks();
  for (const dir of dirs.splice(0)) {
    rmSync(dir, { recursive: true, force: true });
  }
});

function scratch() {
  const dir = mkdtempSync(path.join(tmpdir(), "wq-runtime-"));
  dirs.push(dir);
  return dir;
}

const POLICY = { version: 6, pending_limit: 10, issues: false, effect_scope: "octo/queue", workers: ["a-worker", "b-worker"], pools: { default: { concurrency: 2, max_attempts: 4 } } };

/** @param {Record<string, string>} env */
const runtimeOf = env => createRuntime({ env, core: { info: vi.fn() }, context: { payload: {} }, getOctokit: token => ({ token }) });

describe("bounded files", () => {
  it("reads within the bound and classifies failures", () => {
    const dir = scratch();
    const file = path.join(dir, "data");
    writeFileSync(file, "abc");
    expect(readBounded(file, { limit: 3, code: "x" }).toString()).toBe("abc");
    expect(() => readBounded(file, { limit: 2, code: "too_big" })).toThrow("too_big");
    expect(readBounded(path.join(dir, "absent"), { limit: 1, code: "x", missing: "empty" }).length).toBe(0);
    expect(() => readBounded(path.join(dir, "absent"), { limit: 1, code: "x" })).toThrow(expect.objectContaining({ code: "ENOENT" }));
    symlinkSync(file, path.join(dir, "link"));
    expect(() => readBounded(path.join(dir, "link"), { limit: 9, code: reason => new Error(`bad ${reason}`), isolated: true })).toThrow("bad type");
    expect(() => readBounded(dir, { limit: 9, code: "not_file" })).toThrow("not_file");
    writeFileSync(file, Buffer.from([0xff]));
    expect(() => readBounded(file, { limit: 9, code: "bad_utf8", utf8: true })).toThrow("bad_utf8");
  });

  it("reads and appends JSONL", () => {
    const file = path.join(scratch(), "nested", "lines.jsonl");
    expect(appendJSONL(file, [{ b: "<&>", a: 1 }, '{"raw":true}'])).toBe(2);
    expect(readFileSync(file, "utf8")).toBe('{"b":"\\u003c\\u0026\\u003e","a":1}\n{"raw":true}\n');
    expect(readJSONL(file, { limit: 1024, code: "x" })).toEqual([{ b: "<&>", a: 1 }, { raw: true }]);
    expect(() => readJSONL(file, { limit: 1024, maxLines: 1, code: "too_many" })).toThrow("too_many");
    expect(() => appendJSONL(file, [{ a: 1 }], { limit: 10, code: "full" })).toThrow("full");
  });
});

describe("environment", () => {
  it("decodes JSON variables, whole or chunked", () => {
    expect(jsonEnv({}, "X")).toBeUndefined();
    expect(jsonEnv({ X: '{"a":1}' }, "X")).toEqual({ a: 1 });
    expect(() => jsonEnv({ X: "{" }, "X", { code: "x_invalid" })).toThrow(expect.objectContaining({ code: "x_invalid", message: "x_invalid: X must be a JSON object" }));
    expect(jsonEnv({ X_PARTS: "2", X_0: '{"a":', X_1: "1}" }, "X", { parts: 4 })).toEqual({ a: 1 });
    expect(() => jsonEnv({ X_0: "{}" }, "X", { parts: 4, label: "Policy" })).toThrow("work-queue: Policy chunks require X_PARTS");
    expect(() => jsonEnv({ X: "" }, "X", { parts: 4, label: "Policy" })).toThrow("work-queue: protected Policy configuration must be a nonempty JSON string");
    expect(() => jsonEnv({ X: "{}", X_PARTS: "1", X_0: "{}" }, "X", { parts: 4, label: "Policy" })).toThrow("conflicting complete and chunked");
    expect(() => jsonEnv({ X_PARTS: "5" }, "X", { parts: 4 })).toThrow("X_PARTS must be an integer from 1 to 4");
    expect(() => jsonEnv({ X_PARTS: "2", X_0: "{}" }, "X", { parts: 4, label: "Policy" })).toThrow("missing or extra protected Policy chunks");
  });

  it("parses bounded integers", () => {
    expect(intEnv({}, "N", { min: 0, max: 4 })).toBeUndefined();
    expect(intEnv({ N: "4" }, "N", { min: 0, max: 4 })).toBe(4);
    expect(() => intEnv({ N: "5" }, "N", { min: 0, max: 4, code: "n_invalid" })).toThrow(expect.objectContaining({ code: "n_invalid" }));
    expect(() => intEnv({ N: "04" }, "N", { min: 0, max: 4 })).toThrow("N must be an integer 0..4");
  });
});

describe("createRuntime", () => {
  const base = { GITHUB_REPOSITORY: "octo/queue", GITHUB_RUN_ID: "42", GITHUB_RUN_ATTEMPT: "2", GITHUB_WORKFLOW_REF: "octo/queue/.github/workflows/w.lock.yml@refs/heads/main" };

  it("resolves tokens by purpose", () => {
    const runtime = runtimeOf({ GH_TOKEN: "gh", GH_AW_WORK_QUEUE_DISPATCH_TOKEN: "d", GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED: "true" });
    expect(runtime.token("queue")).toBe("gh");
    expect(runtime.token("dispatch")).toBe("d");
    expect(runtime.token("projector")).toBe("");
    expect(() => runtime.github("projector")).toThrow("Work queue Issue projection requires a projector token");
    expect(runtime.github("queue")).toBe(runtime.github("queue"));
    expect(runtime.github("queue")).toEqual({ token: "gh" });
    expect(() => createRuntime({ env: { GH_TOKEN: "t" }, getOctokit: undefined, context: {} }).github("queue")).toThrow("requires the github-script runtime");
  });

  it("builds the actor of a role from the run context", () => {
    expect(runtimeOf(base).actor("dispatcher")).toEqual({ role: "dispatcher", repository: "octo/queue", workflow: ".github/workflows/w.lock.yml", run_id: "42", run_attempt: 2 });
    expect(() => runtimeOf({ ...base, GITHUB_RUN_ID: "0" }).actor("dispatcher")).toThrow("GITHUB_RUN_ID must be a positive decimal integer");
    expect(() => runtimeOf({ GITHUB_REPOSITORY: "octo" }).repository()).toThrow(expect.objectContaining({ code: "request_invalid" }));
    expect(() => runtimeOf({}).actor("dispatcher")).toThrow("context.repo requires a GITHUB_REPOSITORY");
  });

  it("reads the repository of the actor from the event payload without GITHUB_REPOSITORY", () => {
    const { GITHUB_REPOSITORY, ...env } = base;
    const runtime = createRuntime({ env, core: { info: vi.fn() }, context: { payload: { repository: { owner: { login: "octo" }, name: "queue" } } }, getOctokit: () => ({}) });
    expect(runtime.event()).toEqual({ repository: { owner: { login: "octo" }, name: "queue" } });
    expect(runtime.actor("dispatcher")).toEqual({ role: "dispatcher", repository: "octo/queue", workflow: ".github/workflows/w.lock.yml", run_id: "42", run_attempt: 2 });
    expect(createRuntime({ env: {}, core: { info: vi.fn() }, context: {}, getOctokit: () => ({}) }).event()).toEqual({});
  });

  it("validates the compiled policy", () => {
    expect(runtimeOf({}).policy()).toBeNull();
    expect(runtimeOf({ GH_AW_WORK_QUEUE_POLICY: JSON.stringify(POLICY) }).policy()).toEqual(POLICY);
    /** @param {object} change */
    const failure = change => () => runtimeOf({ GH_AW_WORK_QUEUE_POLICY: JSON.stringify({ ...POLICY, ...change }) }).policy();
    expect(failure({ version: 5 })).toThrow(expect.objectContaining({ code: "unsupported_protocol" }));
    expect(failure({ extra: 1 })).toThrow(expect.objectContaining({ code: "policy_invalid" }));
    expect(failure({ pending_limit: 0 })).toThrow("pending_limit must be an integer in 1..4096");
    expect(failure({ workers: ["b", "a"] })).toThrow("workers must be sorted and unique");
    expect(failure({ pools: { default: { concurrency: 1, max_attempts: 1, mode: "x" } } })).toThrow("default.mode must be project when set");
    expect(failure({ issues: { label: "l" } })).toThrow(expect.objectContaining({ code: "policy_invalid" }));
  });

  it("opens the queue of a role over the ledger store", async () => {
    const store = new MemoryLedgerStore();
    const runtime = createRuntime({ env: { ...base, GH_TOKEN: "t", GH_AW_WORK_QUEUE_POLICY: JSON.stringify(POLICY) }, core: { info: vi.fn() }, context: { payload: {} }, openStore: () => store });
    const queue = runtime.queue("dispatcher");
    expect(runtime.queue("dispatcher")).toBe(queue);
    expect((await queue.read()).head).toBe("");
    runtime.close();
  });

  it("opens one ledger store for every role and reopens it after close", async () => {
    const store = Object.assign(new MemoryLedgerStore(), { close: vi.fn() });
    const openStore = vi.fn(() => store);
    const runtime = createRuntime({ env: { ...base, GH_TOKEN: "t", GH_AW_WORK_QUEUE_POLICY: JSON.stringify(POLICY) }, core: { info: vi.fn() }, context: { payload: {} }, openStore });
    expect((await runtime.queue("reconciler").read()).head).toBe("");
    expect((await runtime.queue("dispatcher").read()).head).toBe("");
    expect(openStore).toHaveBeenCalledTimes(1);
    runtime.close();
    expect(store.close).toHaveBeenCalledTimes(1);
    runtime.queue("dispatcher");
    expect(openStore).toHaveBeenCalledTimes(2);
    runtime.close();
  });
});

describe("GitHub calls", () => {
  it("delegate to the client", async () => {
    const client = { request: vi.fn(async () => ({ data: 7 })), paginate: vi.fn(async () => [1]), graphql: vi.fn(async () => ({ ok: 1 })) };
    expect(await rest(client, "POST", "/x", { body: { a: 1 }, query: { per_page: 2 }, apiVersion: true })).toBe(7);
    expect(client.request).toHaveBeenCalledWith({ method: "POST", url: "/x", per_page: 2, data: { a: 1 }, headers: { "X-GitHub-Api-Version": "2026-03-10" } });
    expect(await paginate(client, "/y", { state: "open" })).toEqual([1]);
    expect(client.paginate).toHaveBeenCalledWith({ method: "GET", url: "/y", state: "open" });
    expect(await graphql(client, "query", { a: 1 })).toEqual({ ok: 1 });
    expect(httpStatus({ response: { status: 404 } })).toBe(404);
  });
});

describe("goJSON", () => {
  it("escapes as Go json.Marshal", () => {
    expect(goJSON({ z: "<a&b>\u2028\u2029", a: [1] })).toBe('{"z":"\\u003ca\\u0026b\\u003e\\u2028\\u2029","a":[1]}');
  });
});

describe("queue telemetry", () => {
  it("emits one span for the outermost operation", async () => {
    const spans = vi.spyOn(otlp, "logSpan").mockResolvedValue(undefined);
    const env = { GITHUB_AW_OTEL_TRACE_ID: "a".repeat(32) };
    const observe = (/** @type {string} */ operation, /** @type {() => Promise<any>} */ execute) => observeQueueOperation({ env, repository: "Octo/Queue", branch: "work-queue", operation }, execute);
    const result = await observe("publish", async () => {
      publicationAttempt();
      await observe("read", async () => ({ state: { works: { w: { state: "available" } }, claims: {}, dispatches: {} } }));
      return { committed: true, recovered: false, commit: { request: { kind: "submit" }, operations: [{ kind: "Work" }] } };
    });
    expect(result.committed).toBe(true);
    expect(spans).toHaveBeenCalledTimes(1);
    const [name, attributes, options] = spans.mock.calls[0];
    expect(name).toBe("work_queue.publish");
    expect(options).toMatchObject({ isError: false, traceId: "a".repeat(32) });
    expect(attributes).toMatchObject({
      "gh-aw.work_queue.operation": "publish",
      "gh-aw.work_queue.publication.attempts": 1,
      "gh-aw.work_queue.publication.commits": 1,
      "gh-aw.work_queue.committed.Work": 1,
      "gh-aw.work_queue.request.kind": "submit",
      "gh-aw.work_queue.snapshot.present": true,
      "gh-aw.work_queue.work.total": 1,
      "gh-aw.work_queue.work.available": 1,
    });
  });

  it("runs without a span when tracing is off", async () => {
    const spans = vi.spyOn(otlp, "logSpan");
    expect(await observeQueueOperation({ env: {}, repository: "o/r", branch: "b", operation: "read" }, async () => 5)).toBe(5);
    expect(spans).not.toHaveBeenCalled();
  });
});

// The store and runtime-resolution goldens.
describe("runtime goldens", () => {
  const valid = '{"effect_scope":"owner/repo","issues":false,"pending_limit":64,"pools":{"default":{"concurrency":2,"max_attempts":3}},"version":6,"workers":["worker"]}';
  /** @param {string} old @param {string} replacement */
  const replace = (old, replacement) => valid.replace(old, replacement);

  it("validatePolicyEnv", () => {
    const texts = [
      valid,
      "[]",
      '"x"',
      '{"version":5}',
      '{"version":"6"}',
      replace('"version":6', '"version":6,"extra":1'),
      replace('"pending_limit":64', '"pending_limit":0'),
      replace('"pending_limit":64', '"pending_limit":4097'),
      replace('"pending_limit":64', '"pending_limit":1.5'),
      replace('"version":6', '"version":6,"prune_claim_branches":"yes"'),
      replace('"version":6', '"version":6,"prune_claim_branches":true'),
      replace('"issues":false', '"issues":true'),
      replace('"issues":false', '"issues":{"label":"q"}'),
      replace('"issues":false', '"issues":{"label":"q","title_prefix":"[q] "}'),
      replace('"issues":false', '"issues":{"label":"","title_prefix":"[q] "}'),
      replace('"issues":false', `"issues":{"label":"${"l".repeat(65)}","title_prefix":"p"}`),
      replace('"issues":false', '"issues":{"label":"q","title_prefix":7}'),
      replace('"issues":false', '"issues":{"label":"q","title_prefix":"p","orphaned_after_days":0}'),
      replace('"issues":false', '"issues":{"label":"q","title_prefix":"p","orphaned_after_days":30}'),
      replace('"effect_scope":"owner/repo"', '"effect_scope":"owner"'),
      replace('"effect_scope":"owner/repo"', '"effect_scope":""'),
      replace('"workers":["worker"]', '"workers":[]'),
      replace('"workers":["worker"]', '"workers":"worker"'),
      replace('"workers":["worker"]', '"workers":["-bad"]'),
      replace('"workers":["worker"]', '"workers":["a..b"]'),
      replace('"workers":["worker"]', '"workers":["b","a"]'),
      replace('"workers":["worker"]', '"workers":["a","a"]'),
      replace('"workers":["worker"]', '"workers":[1]'),
      replace('"workers":["worker"]', `"workers":["${"w".repeat(240)}"]`),
      replace('"pools":{"default":{"concurrency":2,"max_attempts":3}}', '"pools":{}'),
      replace('"pools":{"default":{"concurrency":2,"max_attempts":3}}', '"pools":[]'),
      replace('"max_attempts":3', '"max_attempts":17'),
      replace('"concurrency":2', '"concurrency":0'),
      replace('"max_attempts":3', '"max_attempts":3,"mode":"queue"'),
      replace('"max_attempts":3', '"max_attempts":3,"mode":"project"'),
      replace('"max_attempts":3', '"max_attempts":3,"deadline":0'),
      replace('"max_attempts":3', '"max_attempts":3,"deadline":60'),
      replace('"max_attempts":3', '"max_attempts":3,"other":1'),
      replace('"default":{"concurrency":2,"max_attempts":3}', '"default":5'),
      replace('"default":{"concurrency":2,"max_attempts":3}', '"default":{"concurrency":2,"max_attempts":3},"bad\\u0001":{"concurrency":2,"max_attempts":3}'),
    ];
    expectGolden(
      "validatePolicyEnv",
      "cases",
      texts.map(text => oracleResult(() => (validatePolicy(decodeStrict(text)), true))),
      texts
    );
  });

  it("readPolicyEnv", () => {
    const P = "GH_AW_WORK_QUEUE_POLICY";
    /** @type {Record<string, string>[]} */
    const envs = [
      {},
      { [P]: valid },
      { [P]: "" },
      { [`${P}_0`]: "x" },
      { [P]: valid, [`${P}_PARTS`]: "1", [`${P}_0`]: valid },
      { [`${P}_PARTS`]: "0" },
      { [`${P}_PARTS`]: "257" },
      { [`${P}_PARTS`]: "x" },
      { [`${P}_PARTS`]: "2", [`${P}_0`]: valid.slice(0, 10) },
      { [`${P}_PARTS`]: "2", [`${P}_0`]: valid.slice(0, 10), [`${P}_1`]: valid.slice(10) },
      { [`${P}_PARTS`]: "2", [`${P}_0`]: valid.slice(0, 10), [`${P}_2`]: valid.slice(10) },
      { [`${P}_PARTS`]: "1", [`${P}_0`]: "" },
      { [P]: "{" },
      { [P]: '{"version":6}' },
    ];
    expectGolden(
      "readPolicyEnv",
      "cases",
      envs.map(env => oracleResult(() => runtimeOf(env).policy() !== null)),
      envs.map(env => JSON.stringify(env))
    );
  });

  it("actorFromContext", () => {
    const base = { GITHUB_REPOSITORY: "owner/repo", GITHUB_RUN_ID: "100", GITHUB_RUN_ATTEMPT: "2", GITHUB_WORKFLOW_REF: "owner/repo/.github/workflows/dispatcher.lock.yml@refs/heads/main" };
    /** @param {Record<string, string | null>} changes @returns {Record<string, string>} */
    const withEnv = changes => {
      /** @type {Record<string, string>} */
      const env = { ...base };
      for (const [key, value] of Object.entries(changes)) {
        if (value === null) delete env[key];
        else env[key] = value;
      }
      return env;
    };
    /** @type {Array<[Record<string, string>, string]>} */
    const cases = [
      [base, "dispatcher"],
      [base, "worker"],
      [base, "nobody"],
      [withEnv({ GITHUB_WORKFLOW_REF: "OWNER/REPO/.github/workflows/x.yml@v1" }), "producer"],
      [withEnv({ GITHUB_WORKFLOW_REF: "other/repo/.github/workflows/x.yml@v1" }), "producer"],
      [withEnv({ GITHUB_WORKFLOW_REF: null }), "worker"],
      [withEnv({ GITHUB_WORKFLOW_REF: "owner/repo/docs/x.md@v1" }), "producer"],
      [withEnv({ GITHUB_RUN_ID: null }), "reconciler"],
      [withEnv({ GITHUB_RUN_ID: "0" }), "reconciler"],
      [withEnv({ GITHUB_RUN_ID: "  42abc" }), "reconciler"],
      [withEnv({ GITHUB_RUN_ATTEMPT: null }), "reconciler"],
      [withEnv({ GITHUB_RUN_ATTEMPT: "4097" }), "reconciler"],
      [withEnv({ GITHUB_RUN_ATTEMPT: "3x" }), "reconciler"],
      [withEnv({ GITHUB_REPOSITORY: "owner" }), "observer"],
      [withEnv({ GITHUB_REPOSITORY: "owner/repo/extra" }), "observer"],
      [withEnv({ GITHUB_REPOSITORY: null }), "observer"],
    ];
    expectGolden(
      "actorFromContext",
      "cases",
      cases.map(([env, role]) => oracleResult(() => runtimeOf(env).actor(role))),
      cases.map(([env, role]) => `${role} ${JSON.stringify(env)}`)
    );
  });

  it("resolveWorkQueueRuntime", () => {
    const assignment = '{"version":6,"dispatch_id":"d_1"}';
    const inbound = { inputs: { work_queue_assignment: assignment } };
    /** @type {Array<{payload: object, role?: string, env?: Record<string, string>, require_assignment?: boolean}>} */
    const inputs = [
      { payload: {} },
      { payload: {}, require_assignment: true },
      { payload: inbound },
      { payload: inbound, role: "observer" },
      { payload: inbound, role: "dispatcher" },
      { payload: inbound, env: { GH_AW_WORK_QUEUE_ROLE: "worker" } },
      { payload: {}, env: { GH_AW_WORK_QUEUE_ROLE: "observer" } },
      { payload: {}, env: { GH_AW_WORK_QUEUE_ROLE: "producer" } },
      { payload: {}, role: "dispatcher", require_assignment: true },
      { payload: {}, role: "worker" },
      { payload: { inputs: { work_queue_assignment: '{"version":5,"dispatch_id":"d_1"}' } } },
      { payload: { inputs: { work_queue_claim: "x" } } },
      { payload: { client_payload: { aw_context: { work_queue_assignment: { version: 6, dispatch_id: "d_2" } } } } },
    ];
    expectGolden(
      "resolveWorkQueueRuntime",
      "cases",
      inputs.map(input => {
        const runtime = createRuntime({ env: input.env ?? {}, core: { info: vi.fn() }, context: { payload: input.payload }, getOctokit: () => ({}) });
        return oracleResult(() => runtime.role({ role: input.role ?? input.env?.GH_AW_WORK_QUEUE_ROLE, requireAssignment: input.require_assignment === true }));
      }),
      inputs.map(input => JSON.stringify(input))
    );
  });
});
