// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { decodeStrict } = require("./work_queue_codec.cjs");
const { replay, replayLedger, serialize } = require("./work_queue_replay.cjs");
const { newProjection } = require("./work_queue_projection.cjs");
const { releaseOperations } = require("./work_queue_plan.cjs");
const { assignmentForDispatch } = require("./work_queue_selection.cjs");
const { validatePolicy, attemptsOf } = require("./work_queue_runtime.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const ledger = require("./work_queue_ledger.test_helpers.cjs");
const { abandonedReason, orderedClaims } = require("./work_queue_reconcile.cjs");
const { openQueue } = require("./work_queue.cjs");
const { MemoryLedgerStore } = require("./work_queue_memory_store.test_helpers.cjs");

/** The lifecycle fixture of differential_lifecycle_test.go: d[0] bound to run 500. */
function lifecycleFixture() {
  let log = ledger.testSubmit([], ...["a", "b", "c", "d"].map(key => ledger.testWork(key)));
  const next = ledger.testDispatchNext(log, ledger.testDispatchParameters());
  const [d0, d1, d2] = next.decision.dispatches;
  log = ledger.testLaunch(next.log, d0, "500");
  log = ledger.testLaunch(log, d1, "501");
  log = ledger.testLaunch(log, d2, "502");
  log = ledger.testBind(log, d0, ledger.testWorker("500", 1));
  return { log, dispatches: next.decision.dispatches };
}

/** @param {string} text */
const replayText = text => (text === "" ? newProjection() : replayLedger(text));

describe("work_queue_reconcile", () => {
  it("releases Dispatches and reads assignments as Go does (goldens releaseOperations, assignmentForDispatch)", () => {
    const fixture = lifecycleFixture();
    const [d0, d1, , d3] = fixture.dispatches;
    const base = serialize(fixture.log);
    const closed = serialize(ledger.appendTestCommit(fixture.log, ledger.testWorker("500", 1), "finish", { dispatch_id: d0 }, ledger.testFinishOperations(fixture.log, d0)));
    const exhausted = validatePolicy(decodeStrict(`{"version":6,"pending_limit":16,"issues":false,"effect_scope":"owner/repo","workers":["worker"],"pools":{"default":{"concurrency":4,"max_attempts":1}}}`));
    /** @type {Array<[string, string, string, string, any]>} */
    const cases = [
      ["bound", base, d0, "run_terminal", null],
      ["launched", base, d1, "run_missing", null],
      ["reserved", base, d3, "run_missing", null],
      ["unknown", base, "d_unknown", "run_missing", null],
      ["closed", closed, d0, "worker_terminated", null],
      ["empty ledger", "", "d_x", "worker_terminated", null],
      ["exhausted", base, d0, "worker_terminated", exhausted],
    ];
    const labels = cases.map(([label]) => label);
    expectGolden(
      "releaseOperations",
      "cases",
      cases.map(([, text, id, reason, policy]) => oracleResult(() => releaseOperations(replayText(text), id, reason, attemptsOf(policy)))),
      labels
    );
    expectGolden(
      "assignmentForDispatch",
      "cases",
      cases.map(([, text, id]) => oracleResult(() => assignmentForDispatch(replayText(text), id))),
      labels
    );
  });

  it("judges a Dispatch by its run or reserving attempt", async () => {
    const state = replay(lifecycleFixture().log);
    /** @type {string[]} */
    const routes = [];
    /** @param {Record<string, {status?: number, data?: unknown}>} responses */
    const client = responses => ({
      request: async (/** @type {any} */ options) => {
        routes.push(options.url);
        const response = responses[options.url] ?? { data: { status: "in_progress" } };
        if (response.status) {
          throw Object.assign(new Error("failed"), { status: response.status, response: { status: response.status, data: {}, headers: {} } });
        }
        return { status: 200, data: response.data, headers: {} };
      },
    });
    const [d0, d1, , d3] = state.dispatchOrder.map((/** @type {string} */ id) => state.dispatches[id]);
    const runs = "/repos/owner/repo/actions/runs/";
    const github = client({ [`${runs}500`]: { data: { status: "completed" } }, [`${runs}501`]: { status: 404 }, [`${runs}100/attempts/1`]: { data: null } });
    expect(await abandonedReason(github, "owner", "repo", d0)).toBe("run_terminal");
    expect(await abandonedReason(github, "owner", "repo", d1)).toBe("run_missing");
    expect(await abandonedReason(github, "owner", "repo", d3)).toBe("");
    expect(routes).toEqual([`${runs}500`, `${runs}501`, `${runs}100/attempts/1`]);
    await expect(abandonedReason(client({ [`${runs}500`]: { status: 500 } }), "owner", "repo", d0)).rejects.toThrow("HTTP 500");
  });

  it.each([
    [
      "the run cannot be read",
      () => Promise.reject(new Error("HTTP 403: Resource not accessible")),
      false,
      "could not read the judged run of dispatch %s; it stays open.",
      "reading the judged run of dispatch %s failed: HTTP 403: Resource not accessible",
    ],
    ["every publication of the release conflicts", async () => "run_terminal", true, "could not release dispatch %s.", "releasing dispatch %s failed: cas_exhausted: work queue head changed on all 8 publication attempts"],
  ])("keeps each Dispatch open and logs the cause at debug level when %s", async (_, runStatus, conflicting, warning, cause) => {
    const fixture = lifecycleFixture();
    // Every Dispatch of the fixture holds an open Claim (bound, launched or reserved).
    const order = replay(fixture.log).dispatchOrder;
    expect(order).toHaveLength(4);
    const store = new MemoryLedgerStore();
    store.install(Buffer.from(serialize(fixture.log)));
    if (conflicting) {
      store.conflicts = Number.POSITIVE_INFINITY;
    }
    /** @type {string[]} */
    const debug = [];
    const queue = openQueue({ store, repository: "owner/repo", actor: { role: "reconciler", repository: "owner/repo" }, now: () => 2000, debug: line => debug.push(line) });
    const result = await queue.maintain({ runStatus });
    expect(result.released).toBe(0);
    expect(result.warnings).toEqual(order.map((/** @type {string} */ id) => `Work queue maintenance ${warning.replace("%s", id)}`));
    expect(debug).toEqual(order.map((/** @type {string} */ id) => `Work queue maintenance: ${cause.replace("%s", id)}`));
  });

  it("orders Claims by Dispatch after a checkpoint's restored keys", () => {
    const state = replay(lifecycleFixture().log);
    expect(orderedClaims(state).map((/** @type {any} */ claim) => claim.dispatch_id)).toEqual(state.dispatchOrder);
  });
});
