// @ts-check
import { describe, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { readFileSync } = require("node:fs");
const path = require("node:path");
const { nodeId } = require("./work_queue_codec.cjs");
const { replay, replayValues } = require("./work_queue_replay.cjs");
const { releaseOperations } = require("./work_queue_plan.cjs");
const { attemptsOf } = require("./work_queue_runtime.cjs");
const { expectGolden, resultLine, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const { TEST_ACTORS, TEST_REPOSITORY, testWork, testSubmit, testDispatchNext, testDispatchParameters, testLaunch, testBind, testWorker, testFinishOperations, appendTestCommit } = require("./work_queue_ledger.test_helpers.cjs");
const messages = require("./work_queue_issue_messages.cjs");

// Differential rendering (pkg/workqueue/differential_issues_test.go,
// render_parity_test.go): titles, card, board and comment bodies, and the pool
// kanban board.

const BASE_ENV = {
  GITHUB_REPOSITORY: "owner/repo",
  GITHUB_SERVER_URL: "https://github.com",
  GITHUB_API_URL: "https://api.github.com",
  GITHUB_RUN_ID: "100",
  GITHUB_RUN_ATTEMPT: "2",
  GITHUB_REPOSITORY_ID: "1",
  GITHUB_WORKFLOW: "Queue events",
  GITHUB_JOB: "issue_events",
  GH_AW_WORKFLOW_ID: "queue-events",
  GH_AW_JOB_CHECK_RUN_ID: "7",
};
const CONFIG = { label: "wq", title_prefix: "[wq]" };

/** The test environment with overrides ("" removes a variable). @param {Record<string, string>} [overrides] */
function testEnv(overrides = {}) {
  /** @type {Record<string, string>} */
  const env = { ...BASE_ENV };
  for (const [key, value] of Object.entries(overrides)) {
    if (value === "") delete env[key];
    else env[key] = value;
  }
  return env;
}

/**
 * Runs fn with process.env holding only env (plus PATH).
 * @template T
 * @param {Record<string, string>} env
 * @param {() => T} fn
 * @returns {T}
 */
function withEnv(env, fn) {
  const saved = process.env;
  process.env = { PATH: saved.PATH, ...env };
  try {
    return fn();
  } finally {
    process.env = saved;
  }
}

/** A result line; an error without a protocol code is the `Error: <message>` form. @param {() => unknown} fn */
function issueResult(fn) {
  try {
    return resultLine(fn());
  } catch (error) {
    return resultLine(undefined, new Error(`Error: ${error instanceof Error ? error.message : String(error)}`));
  }
}

/** @param {(work: Record<string, any>) => void} [mutate] */
function cardWork(mutate) {
  /** @type {Record<string, any>} */
  const work = {
    kind: "Work",
    work_id: nodeId("graph", "alpha"),
    graph_id: "graph",
    node_key: "alpha",
    pool: "default",
    priority: 3,
    worker_profile: "worker",
    payload: { task: "Rebuild the index" },
    depends_on: [],
    state: "available",
    attempts: 0,
    position: { commit: 1, operation: 0 },
  };
  mutate?.(work);
  return work;
}

/** @param {(view: Record<string, any>) => void} [mutate] */
function cardView(mutate) {
  /** @type {Record<string, any>} */
  const view = { repository: "owner/repo", branch: "work-queue", maxAttempts: 3 };
  mutate?.(view);
  return view;
}

function cardCases() {
  const long = "Rebuild the search index for every shard, ".repeat(12);
  const other = { kind: "issue", host: "github.com", repository: "other/repo", repository_id: "2", resource_id: "900", number: "44" };
  const local = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "901", number: "45" };
  const parent = nodeId("graph", "alpha");
  /** @type {Array<[string, Record<string, any>, Record<string, any>, Record<string, string>?]>} */
  const entries = [
    ["queued next", cardWork(), cardView(v => Object.assign(v, { position: 1, board: 12 }))],
    ["queued 2nd", cardWork(), cardView(v => (v.position = 2))],
    ["queued 3rd retry", cardWork(w => (w.attempts = 1)), cardView(v => Object.assign(v, { position: 3, poolLabel: "wq:default" }))],
    ["queued 11th", cardWork(), cardView(v => (v.position = 11))],
    ["queued 22nd", cardWork(), cardView(v => (v.position = 22))],
    ["queued 113th", cardWork(), cardView(v => (v.position = 113))],
    ["unplaced", cardWork(), cardView()],
    ["waiting pending local", cardWork(), cardView(v => (v.blocker = { reason: "dependency_pending", work_id: parent, issue: "7" }))],
    ["waiting pending task", cardWork(), cardView(v => (v.blocker = { reason: "dependency_pending", work_id: parent }))],
    ["waiting failed", cardWork(), cardView(v => (v.blocker = { reason: "dependency_failed", work_id: parent }))],
    ["waiting approval", cardWork(), cardView(v => (v.blocker = { reason: "external_unobserved", resource: local, condition: "approved" }))],
    ["waiting other repository", cardWork(), cardView(v => (v.blocker = { reason: "external_waiting", resource: other, condition: "completed" }))],
    ["payload title and description", cardWork(w => (w.payload = { title: "Fix the parser", description: "Make the parser accept trailing commas, then rerun the suite.", task: "ignored" })), cardView()],
    ["long title and intent", cardWork(w => (w.payload = { plan: long, title: long })), cardView()],
    ["subject local", cardWork(w => (w.subject = local)), cardView()],
    ["subject root", cardWork(w => Object.assign(w, { node_key: "root", payload: {} })), cardView()],
    ["named node", cardWork(w => (w.payload = { count: 3 })), cardView()],
    [
      "continuation with handoff",
      cardWork(w => Object.assign(w, { node_key: `continuation:${parent}`, continuation: { route: "workqueue", message: "Finish the remaining shards (3 of 8 done).\nThen report.", remaining: 2 }, payload: { title: "Rebuild the index" } })),
      cardView(v => (v.parentIssue = "5")),
    ],
    ["continuation untitled", cardWork(w => Object.assign(w, { node_key: `continuation:${parent}`, payload: {} })), cardView()],
    [
      "steering and attempts",
      cardWork(w =>
        Object.assign(w, {
          attempts: 2,
          steering: [
            { comment_id: "1", message: "Prefer the smaller shards first." },
            { comment_id: "2", message: "Skip shard 4." },
          ],
        })
      ),
      cardView(
        v =>
          (v.attempts = [
            { number: 1, reason: "worker_failed", message: "The build timed out (exit 124).", run: { run_id: "300", run_attempt: 1 } },
            { number: 2, reason: "launch_failed", run: { run_id: "301" } },
            { number: 3, reason: "custom_reason" },
          ])
      ),
    ],
    [
      "running bound",
      cardWork(w => Object.assign(w, { state: "claimed", attempts: 1 })),
      cardView(v => Object.assign(v, { run: { run_id: "400", run_attempt: 2 }, creator: { role: "producer", repository: "owner/repo", workflow: ".github/workflows/producer.lock.yml", run_id: "10", run_attempt: 1 } })),
    ],
    ["running unbound", cardWork(w => (w.state = "claimed")), cardView(v => (v.creator = { role: "administrator", repository: "owner/repo" }))],
    ["done first try", cardWork(w => (w.state = "completed")), cardView()],
    ["done retry", cardWork(w => Object.assign(w, { state: "completed", attempts: 2 })), cardView()],
    ["not planned", cardWork(w => Object.assign(w, { state: "cancelled", cancellation_reason: "tracker_closed" })), cardView()],
    ["not planned unknown", cardWork(w => Object.assign(w, { state: "cancelled", cancellation_reason: "operator_cleanup" })), cardView()],
    ["engine attribution", cardWork(), cardView(), { GH_AW_ENGINE_ID: "copilot", GH_AW_ENGINE_VERSION: "1.2.3", GH_AW_ENGINE_MODEL: "gpt-5", GH_AW_TRACKER_ID: "tracker-1", GH_AW_WORKFLOW_NAME: "Queue projector" }],
    ["routed attribution", cardWork(), cardView(), { GH_AW_MODEL_ROUTING_STATUS: "selected", GH_AW_ENGINE_MODEL: "gpt-5", GH_AW_ENGINE_MODEL_EFFORT: "high" }],
    ["pending routing", cardWork(), cardView(), { GH_AW_MODEL_ROUTING_STATUS: "pending", GH_AW_INFO_MODEL: "auto" }],
    ["missing check run", cardWork(), cardView(), { GH_AW_JOB_CHECK_RUN_ID: "" }],
    ["invalid run id", cardWork(), cardView(), { GITHUB_RUN_ID: "x1" }],
    ["server with path", cardWork(), cardView(), { GITHUB_SERVER_URL: "https://github.com/x" }],
    ["other branch", cardWork(), cardView(v => (v.branch = "queues/main"))],
    [
      "blocked by list",
      cardWork(),
      cardView(v =>
        Object.assign(v, {
          blocker: { reason: "dependency_pending", work_id: parent, issue: "7" },
          blockedBy: [{ work_id: parent, issue: "7", state: "available" }, { work_id: parent, state: "claimed" }, { work_id: parent, issue: "9", state: "completed" }, { work_id: parent, state: "cancelled" }, { work_id: parent }],
        })
      ),
    ],
    ["blocked by done while running", cardWork(w => (w.state = "claimed")), cardView(v => (v.blockedBy = [{ work_id: parent, issue: "7", state: "completed" }]))],
  ];
  return entries.map(([label, work, view, overrides]) => ({ label, work, view, env: testEnv(overrides) }));
}

// issueBoardLedger: tracked, blocked, claimed, done and cancelled Work, plus Work of another pool.
function boardLedger() {
  const first = testWork("first", w => (w.priority = 1));
  const second = testWork("second", w => (w.depends_on = [{ kind: "work", work_id: nodeId("graph", "first") }]));
  const third = testWork("third");
  const fourth = testWork("fourth", w => (w.priority = 5));
  const other = testWork("other", w => Object.assign(w, { pool: "batch", graph_id: "batch" }));
  let log = testSubmit([], first, second, third, fourth, other);
  const link = (/** @type {any[]} */ log, /** @type {string} */ workId, /** @type {any} */ tracker) => {
    const operation = { kind: "TrackerLink", work_id: workId, tracker };
    return appendTestCommit(log, TEST_ACTORS.projector, "tracker_link", { operations: [operation] }, [operation]);
  };
  log = link(log, third.work_id, { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "5001", number: "12" });
  log = link(log, fourth.work_id, { kind: "issue", host: "github.com", repository: "other_org/repo.js", repository_id: "2", resource_id: "5002", number: "7" });
  const planned = testDispatchNext(
    log,
    testDispatchParameters(p => Object.assign(p, { max_claims: 3, max_dispatches: 3, concurrency: 3 }))
  );
  log = planned.log;
  planned.decision.dispatches.forEach((dispatchId, index) => {
    log = testLaunch(log, dispatchId, String(500 + index));
    const worker = testWorker(String(500 + index), 1);
    log = testBind(log, dispatchId, worker);
    if (index === 0) log = appendTestCommit(log, worker, "finish", { dispatch_id: dispatchId }, testFinishOperations(log, dispatchId));
    else if (index === 1) log = appendTestCommit(log, TEST_ACTORS.reconciler, "release", { dispatch_id: dispatchId, reason: "run_terminal" }, releaseOperations(replay(log), dispatchId, "run_terminal", attemptsOf(null)));
  });
  const cancel = { kind: "WorkCancellation", work_id: second.work_id, reason: "operator" };
  return appendTestCommit(log, TEST_ACTORS.administrator, "cancel_work", { work_ids: [second.work_id], reason: "operator" }, [cancel]);
}

/** @param {string} number */
function issueResource(number) {
  return { kind: "issue", host: "github.com", repository: TEST_REPOSITORY, repository_id: "1", resource_id: number, number };
}

// pruningLedger (native_parity_test.go): a completed chain, gated, cancelled and tracked Work.
function pruningLedger() {
  const gate = (/** @type {string} */ number) => (/** @type {any} */ w) => (w.depends_on = [{ kind: "issue", resource: issueResource(number), condition: "completed" }]);
  const x = testWork("x");
  const y = testWork("y", w => (w.depends_on = [{ kind: "work", work_id: x.work_id }]));
  const z = testWork("z", w => (w.depends_on = [{ kind: "work", work_id: y.work_id }]));
  const [gated, lost, backed] = [testWork("gated", gate("71")), testWork("lost", gate("72")), testWork("backed")];
  const parameters = testDispatchParameters();
  const grant = (/** @type {any[]} */ log, /** @type {any} */ actor, /** @type {any[]} */ ...values) => {
    const planned = testDispatchNext(log, parameters);
    return { log: appendTestCommit(log, actor, "dispatch_next", parameters, [...values, ...planned.decision.operations]), dispatches: planned.decision.dispatches };
  };
  const run = (/** @type {any[]} */ log, /** @type {string} */ dispatchId, /** @type {string} */ runId) => {
    log = testBind(testLaunch(log, dispatchId, runId), dispatchId, testWorker(runId, 1));
    return appendTestCommit(log, testWorker(runId, 1), "finish", { dispatch_id: dispatchId }, testFinishOperations(log, dispatchId));
  };
  const waiting = (/** @type {string} */ number) => ({ kind: "Observation", observation_id: `o-${number}`, resource: issueResource(number), condition: "completed", state: "waiting" });
  let granted = grant(testSubmit([], x, y, z, gated, lost, backed), { ...TEST_ACTORS.dispatcher, run_id: "101" }, waiting("71"), waiting("72"));
  let log = run(run(granted.log, granted.dispatches[0], "7"), granted.dispatches[1], "8");
  const link = [{ kind: "TrackerLink", work_id: backed.work_id, tracker: issueResource("73") }];
  log = appendTestCommit(log, TEST_ACTORS.projector, "tracker_link", { operations: link }, link);
  granted = grant(log, { ...TEST_ACTORS.dispatcher, run_id: "102" });
  log = run(granted.log, granted.dispatches[0], "9");
  return appendTestCommit(log, TEST_ACTORS.producer, "cancel_work", { work_ids: [lost.work_id], reason: "operator" }, [{ kind: "WorkCancellation", work_id: lost.work_id, reason: "operator" }]);
}

// renderCapLedger: 70 densely chained Work plus 40 single-Work graphs with hostile keys.
function capLedger() {
  /** @type {Record<string, any>[]} */
  const works = [];
  for (let index = 0; index < 70; index++) {
    works.push(
      testWork(`chain-${index}`, w => {
        w.graph_id = "é😀<>";
        w.priority = 1 + (index % 5);
        for (let back = 1; back <= 5 && back <= index; back++) w.depends_on.push({ kind: "work", work_id: works[index - back].work_id });
        if (index % 10 === 0) w.depends_on.push({ kind: "issue", resource: issueResource(String(80 + (index % 3))), condition: "completed" });
      })
    );
  }
  for (let index = 0; index < 40; index++) {
    works.push(
      testWork(`a b|c<d>"é😀#@x${index}`, w => {
        w.graph_id = `single ${index}`;
        if (index % 2 === 0) w.depends_on = [{ kind: "issue", resource: issueResource(String(80 + (index % 3))), condition: "completed" }];
      })
    );
  }
  return testDispatchNext(testSubmit([], ...works), testDispatchParameters()).log;
}

describe("work_queue_issue_messages", () => {
  it("renders Issue titles (golden issueTitle)", () => {
    const cases = cardCases();
    expectGolden(
      "issueTitle",
      "cards",
      cases.map(item => withEnv(item.env, () => oracleResult(() => messages.issueTitle(item.work, CONFIG)))),
      cases.map(item => item.label)
    );
  });

  it("renders task cards (golden cardBody)", () => {
    const cases = cardCases();
    const lines = cases.map(item =>
      withEnv(item.env, () =>
        issueResult(() => {
          const { title, body } = messages.renderCard(item.work, item.view, CONFIG);
          return { digest: messages.cardDigest(item.work, item.view, messages.issueTitle(item.work, CONFIG)), title, body };
        })
      )
    );
    expectGolden(
      "cardBody",
      "cards",
      lines,
      cases.map(item => item.label)
    );
  });

  it("renders pool boards (golden boardBody)", () => {
    const state = replay(boardLedger());
    const cases = [
      ["default pool", "default", CONFIG, "work-queue"],
      ["batch pool", "batch", CONFIG, "work-queue"],
      ["empty pool", "idle_pool", CONFIG, "work-queue"],
      ["other branch", "default", { label: "wq", title_prefix: "Tasks:" }, "queues/main"],
    ];
    const lines = cases.map(([, pool, config, branch]) =>
      withEnv(testEnv(), () =>
        issueResult(() => {
          const content = messages.boardContent(state, pool, config, "owner/repo", branch);
          const { title, body } = messages.renderBoard(content);
          return { digest: content.digest, title, body };
        })
      )
    );
    expectGolden(
      "boardBody",
      "boards",
      lines,
      cases.map(([label]) => String(label))
    );
  });

  it("renders projector comments (golden issueComment)", () => {
    const work = testWork("claimed");
    let log = testSubmit([], work);
    const planned = testDispatchNext(log, testDispatchParameters());
    log = testLaunch(planned.log, planned.decision.dispatches[0], "600");
    log = testBind(log, planned.decision.dispatches[0], testWorker("600", 3));
    const state = replay(log);
    const claimed = state.works[work.work_id];
    const claim = state.claims[claimed.claim_id];
    const env = testEnv();
    /** @type {Array<[string, Record<string, string>, () => any[]]>} */
    const cases = [
      ["claim", env, () => messages.claimComment(claimed, claim, state.dispatches[claim.dispatch_id], "owner/repo", 4)],
      ["terminal done", env, () => messages.terminalComment(cardWork(w => (w.state = "completed")))],
      ["terminal retry", env, () => messages.terminalComment(cardWork(w => Object.assign(w, { state: "completed", attempts: 1 })))],
      ["terminal not planned", env, () => messages.terminalComment(cardWork(w => Object.assign(w, { state: "cancelled", cancellation_reason: "attempts_exhausted" })))],
      ["terminal unknown", env, () => messages.terminalComment(cardWork(w => (w.state = "cancelled")))],
      ["orphan", env, () => messages.orphanComment(work.work_id)],
      ["duplicate", env, () => messages.duplicateComment(work.work_id, "41")],
      ["footer", env, () => []],
      ["footer attributed", testEnv({ GH_AW_WORKFLOW_NAME: "Nightly queue", GITHUB_RUN_ATTEMPT: "1" }), () => []],
      ["footer missing provenance", testEnv({ GITHUB_REPOSITORY_ID: "" }), () => []],
    ];
    expectGolden(
      "issueComment",
      "comments",
      cases.map(([, caseEnv, blocks]) => withEnv(caseEnv, () => issueResult(() => messages.renderComment(blocks())))),
      cases.map(([label]) => label)
    );
  });

  it("renders the pool kanban board (golden renderPool)", () => {
    const fixture = JSON.parse(readFileSync(path.join(__dirname, "..", "..", "..", "specs", "work-queue", "fixtures", "canonical-prefix.json"), "utf8"));
    /** @type {Array<{label: string, state: any, pool: string}>} */
    const inputs = [{ label: "empty", state: replayValues([]), pool: "missing" }];
    const addPrefixes = (/** @type {string} */ name, /** @type {any[]} */ records, /** @type {(records: any[]) => any} */ replayer) => {
      records.forEach((_, index) => inputs.push({ label: `${name} prefix ${index}`, state: replayer(records.slice(0, index + 1)), pool: "default" }));
      inputs.push({ label: `${name} missing pool`, state: replayer(records), pool: "missing" });
    };
    addPrefixes("lifecycle", fixture.commits, replayValues);
    addPrefixes("continuation", fixture.continuation.commits, replayValues);
    addPrefixes("steering", fixture.steering.commits, replayValues);
    addPrefixes("pruning", pruningLedger(), replay);
    addPrefixes("caps", capLedger(), replay);
    expectGolden(
      "renderPool",
      "fixtures",
      inputs.map(input => oracleResult(() => messages.renderPool(input.state, input.pool))),
      inputs.map(input => input.label)
    );
  });
});
