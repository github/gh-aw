// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { nativeID, parseDispatcherConfig, verifyLaunchedRun, launchedRunEvidence, launchFailureReason, postQueueDispatch } = require("./work_queue_dispatcher.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const { queueError, nodeId } = require("./work_queue_codec.cjs");
const { replay } = require("./work_queue_replay.cjs");
const { garbageWork } = require("./work_queue_garbage.cjs");
const { TEST_ACTORS, testWork, appendTestCommit } = require("./work_queue_ledger.test_helpers.cjs");

const HEAD = "b".repeat(40);

describe("work_queue_dispatcher goldens", () => {
  it("parseDispatcherConfig", () => {
    const raws = [
      "",
      "x",
      "[]",
      `{"pool":"default","parallel":2,"retry":2,"frequency":"every 10m"}`,
      `{"pool":"default","parallel":2,"retry":2}`,
      `{"pool":"default","parallel":2,"retry":2,"frequency":"every 10m","extra":1}`,
      `{"pool":"","parallel":2,"retry":2,"frequency":"daily"}`,
      `{"pool":"${"p".repeat(257)}","parallel":2,"retry":2,"frequency":"daily"}`,
      `{"pool":7,"parallel":2,"retry":2,"frequency":"daily"}`,
      `{"pool":"default","parallel":0,"retry":2,"frequency":"daily"}`,
      `{"pool":"default","parallel":4097,"retry":2,"frequency":"daily"}`,
      `{"pool":"default","parallel":"2","retry":2,"frequency":"daily"}`,
      `{"pool":"default","parallel":2,"retry":17,"frequency":"daily"}`,
      `{"pool":"default","parallel":2,"retry":0,"frequency":"daily"}`,
      `{"pool":"default","parallel":2,"retry":2,"frequency":"daily;rm"}`,
      `{"pool":"default","parallel":2,"retry":2,"frequency":""}`,
      `{"pool":"default","parallel":2,"retry":2,"frequency":"${"a".repeat(129)}"}`,
      `{"pool":"default","parallel":4096,"retry":16,"frequency":"*/5 * * * *, +1:30"}`,
    ];
    expectGolden(
      "parseDispatcherConfig",
      "cases",
      raws.map(raw => oracleResult(() => parseDispatcherConfig({ GH_AW_WORK_QUEUE_DISPATCHER: raw }))),
      raws
    );
  });

  it("verifyLaunchedRun", () => {
    const run = `{"id":200,"repository":{"full_name":"Owner/Repo"},"path":".github/workflows/worker.lock.yml@refs/heads/main","event":"workflow_dispatch","head_sha":"${HEAD}"}`;
    const expected = { owner: "owner", repo: "repo", runID: "200", workflow: ".github/workflows/worker.lock.yml" };
    const pinned = { ...expected, revision: HEAD };
    /** @type {Array<[string, Record<string, string>]>} */
    const cases = [
      [run, expected],
      [run, pinned],
      [run, { ...pinned, revision: "c".repeat(40) }],
      [run.replace(`"id":200`, `"id":"200"`), expected],
      [run.replace(`"id":200`, `"id":201`), expected],
      [run.replace(`"Owner/Repo"`, `"owner/other"`), expected],
      [run.replace(`"repository":{"full_name":"Owner/Repo"},`, ""), expected],
      [run.replace("worker.lock.yml@", "other.lock.yml@"), expected],
      [run.replace("@refs/heads/main", ""), expected],
      [run.replace(`"workflow_dispatch"`, `"push"`), expected],
      [run.replace(HEAD, "main"), expected],
      [run.replace(HEAD, "d".repeat(64)), expected],
      ["null", expected],
      [`"200"`, expected],
    ];
    expectGolden(
      "verifyLaunchedRun",
      "cases",
      cases.map(([text, expectation]) => oracleResult(() => verifyLaunchedRun(JSON.parse(text), expectation))),
      cases.map(([text]) => text)
    );
  });

  it("garbageWork", () => {
    // a (deadline 1 minute, admitted at 1000), e depending on a, b cancelled,
    // c depending on b and d depending on c, plus f in another pool.
    /**
     * @param {string} key
     * @param {string} pool
     * @param {number} deadline
     * @param {...string} dependsOn
     */
    const work = (key, pool, deadline, ...dependsOn) =>
      testWork(key, item => {
        item.graph_id = pool === "other" ? "h" : "g";
        item.pool = pool;
        if (deadline) {
          item.deadline = deadline;
        }
        item.depends_on = dependsOn.map(parent => ({ kind: "work", work_id: nodeId("g", parent) }));
      });
    /** @param {Record<string, any>[]} log @param {...Record<string, any>} works */
    const submitAt = (log, ...works) => appendTestCommit(log, TEST_ACTORS.producer, "submit", { work_ids: works.map(item => item.work_id) }, works, 1000);
    let log = submitAt([], work("a", "default", 1), work("e", "default", 0, "a"), work("b", "default", 0), work("c", "default", 0, "b"), work("d", "default", 0, "c"));
    log = submitAt(log, work("f", "other", 0));
    const b = nodeId("g", "b");
    log = appendTestCommit(log, TEST_ACTORS.producer, "cancel_work", { work_ids: [b], reason: "operator" }, [{ kind: "WorkCancellation", work_id: b, reason: "operator" }], 2000);
    const state = replay(log);
    /** @type {Array<[string, number, string[]?]>} */
    const variants = [
      ["default", 1000],
      ["default", 60999],
      ["default", 61000],
      ["default", 61000, [nodeId("g", "c")]],
      ["default", 61000, [nodeId("g", "d"), nodeId("g", "a")]],
      ["other", 999999999],
    ];
    expectGolden(
      "garbageWork",
      "cases",
      variants.map(([pool, now, candidates]) => oracleResult(() => garbageWork(state, pool, now, candidates ? new Set(candidates) : null))),
      variants.map(variant => JSON.stringify(variant))
    );
  });
});

/**
 * A client whose request answers from responses in order (an Error rejects).
 * @param {Array<unknown>} responses
 */
function scriptedClient(responses) {
  /** @type {Array<Record<string, any>>} */
  const calls = [];
  return {
    calls,
    async request(/** @type {Record<string, any>} */ options) {
      calls.push(options);
      const next = responses.shift();
      if (next instanceof Error) {
        throw next;
      }
      return { data: next };
    },
    paginate: async () => [],
    graphql: async () => ({}),
  };
}

/** @param {number} status */
const httpFailure = status => Object.assign(new Error(`HTTP ${status}`), { status, response: { status, data: { message: "nope" } } });

describe("work_queue_dispatcher native launches", () => {
  const destination = { owner: "owner", repo: "repo", workflow: ".github/workflows/worker.lock.yml", ref: "refs/heads/main" };
  const run = { id: 200, repository: { full_name: "owner/repo" }, path: ".github/workflows/worker.lock.yml@refs/heads/main", event: "workflow_dispatch", head_sha: HEAD };

  it.each([
    [5, "5"],
    ["42", "42"],
    [0, null],
    [-1, null],
    [1.5, null],
    ["042", null],
    ["", null],
    ["9".repeat(257), null],
    [Number.MAX_SAFE_INTEGER + 1, null],
    [null, null],
  ])("nativeID(%j) is %j", (value, expected) => {
    if (expected === null) {
      expect(() => nativeID(value, "id")).toThrow("id must be a lossless positive canonical integer");
    } else {
      expect(nativeID(value, "id")).toBe(expected);
    }
  });

  it("posts workflow_dispatch to the workflow file at the ref", async () => {
    const client = scriptedClient([{ workflow_run_id: 200 }]);
    expect(await postQueueDispatch(client, destination, { work_queue_assignment: "{}" })).toEqual({ workflow_run_id: 200 });
    expect(client.calls).toEqual([
      {
        method: "POST",
        url: "/repos/owner/repo/actions/workflows/worker.lock.yml/dispatches",
        data: { ref: "refs/heads/main", inputs: { work_queue_assignment: "{}" }, return_run_details: true },
        headers: { "X-GitHub-Api-Version": "2026-03-10" },
        request: { signal: expect.any(AbortSignal) },
      },
    ]);
    await expect(postQueueDispatch(client, { ...destination, ref: "" }, {})).rejects.toThrow("work_queue_dispatch_ref_missing");
  });

  it("re-reads a just-created run after each 404, then gives up", async () => {
    /** @type {number[]} */
    const waits = [];
    const wait = async (/** @type {number} */ delay) => waits.push(delay);
    const found = scriptedClient([httpFailure(404), httpFailure(404), run]);
    expect(await launchedRunEvidence(found, destination, { workflow_run_id: 200 }, wait)).toEqual({ runID: "200", revision: HEAD });
    expect(waits).toEqual([1000, 2000]);
    expect(found.calls.map(call => call.url)).toEqual(Array(3).fill("/repos/owner/repo/actions/runs/200"));

    const missing = scriptedClient([httpFailure(404), httpFailure(404), httpFailure(404)]);
    await expect(launchedRunEvidence(missing, destination, { workflow_run_id: 200 }, wait)).rejects.toThrow("work_queue_launch_unverified: the launched run could not be read back");
    const denied = scriptedClient([httpFailure(500)]);
    await expect(launchedRunEvidence(denied, destination, { workflow_run_id: 200 }, wait)).rejects.toThrow("the launched run could not be read back");
    expect(denied.calls).toHaveLength(1);
    await expect(launchedRunEvidence(found, destination, {}, wait)).rejects.toThrow("work_queue_launch_unverified: the launch response did not identify the created run");
    const other = scriptedClient([{ ...run, event: "push" }]);
    await expect(launchedRunEvidence(other, destination, { workflow_run_id: "200" }, wait)).rejects.toThrow("the workflow run's event does not match the dispatcher's launch");
  });

  it.each([
    [queueError("work_queue_launch_unverified", "x"), "unverified"],
    [httpFailure(404), "http_4xx"],
    [httpFailure(422), "http_4xx"],
    [httpFailure(502), "http_5xx"],
    [httpFailure(302), "transport"],
    [new Error("socket hang up"), "transport"],
    [queueError("repository_unavailable", "x"), "transport"],
  ])("launchFailureReason(%s) is %s", (error, reason) => {
    expect(launchFailureReason(error)).toBe(reason);
  });
});
