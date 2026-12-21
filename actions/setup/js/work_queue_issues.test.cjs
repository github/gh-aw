// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { serialize, replay, replayLedger } = require("./work_queue_replay.cjs");
const { checkpointCommit } = require("./work_queue_checkpoint.cjs");
const { createRuntime } = require("./work_queue_runtime.cjs");
const { createFakeGitHub, ISSUE_SCENARIO_VIEWER } = require("./work_queue_fake_github.test_helpers.cjs");
const { runScenarioStep, createFakeCore } = require("./work_queue_scenario.test_helpers.cjs");
const { TEST_ACTORS, testWork, testSubmit, appendTestCommit, testDispatchNext, testDispatchParameters, testLaunch, testBind, testWorker, testFinishOperations } = require("./work_queue_ledger.test_helpers.cjs");
const { commentMarker, BOARD_LABEL } = require("./work_queue_issue_messages.cjs");
const { handleIssueEvent } = require("./work_queue_issues.cjs");

// Projection cases the scenario goldens do not pin.

const POLICY = { version: 6, pending_limit: 100, issues: { label: "wq", title_prefix: "[wq]" }, effect_scope: "owner/repo", workers: ["worker"], pools: { default: { concurrency: 4, max_attempts: 3 } } };
const STEP_ENV = { GITHUB_REPOSITORY_ID: "1", GITHUB_WORKFLOW: "Queue events", GITHUB_JOB: "issue_events", GH_AW_WORKFLOW_ID: "queue-events", GH_AW_JOB_CHECK_RUN_ID: "7" };
const TRACKER = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "5010", number: "10" };

const work = testWork("tracked", w => Object.assign(w, { graph_id: "default-graph", payload: { title: "Task tracked", task: "Handle the tracked shard." } }));

/** The tracked Work linked to Issue #10, optionally run to completion. @param {boolean} finished */
function trackedLedger(finished) {
  return serialize(trackedLog(finished));
}

/** The commits of trackedLedger. @param {boolean} finished */
function trackedLog(finished) {
  const link = [{ kind: "TrackerLink", work_id: work.work_id, tracker: TRACKER }];
  let log = appendTestCommit(testSubmit([], work), TEST_ACTORS.projector, "tracker_link", { operations: link }, link);
  if (finished) {
    const planned = testDispatchNext(log, testDispatchParameters());
    const dispatchId = planned.decision.dispatches[0];
    log = testBind(testLaunch(planned.log, dispatchId, "700"), dispatchId, testWorker("700", 1));
    log = appendTestCommit(log, testWorker("700", 1), "finish", { dispatch_id: dispatchId }, testFinishOperations(log, dispatchId));
  }
  return log;
}

/** @param {Record<string, any>} [extra] */
function issueTen(extra) {
  return { id: 5010, number: 10, title: "Tracked task", body: "Task description", state: "open", labels: ["wq"], user: { id: 77, type: "User", login: "maintainer" }, ...extra };
}

/** The tracked Work's card: marked and written by the projector. @param {Record<string, any>} [extra] */
const trackedCard = extra => issueTen({ body: `<!-- gh-aw-work-queue-issue:${work.work_id} -->`, user: { id: ISSUE_SCENARIO_VIEWER, type: "Bot", login: "github-actions[bot]" }, ...extra });

/** The open Issues listing of label, as the fake routes it. @param {string} label */
const listingRoute = label => `/repos/owner/repo/issues?labels=${label}&page=1&per_page=100&state=open`;

/**
 * Runs one projection pass; returns its result and the fake.
 * @param {Record<string, any>} data
 * @param {string} ledger
 * @param {Record<string, any>} [policy]
 * @param {import("./work_queue_fake_github.test_helpers.cjs").FakeIntercept} [intercept]
 */
async function project(data, ledger, policy = POLICY, intercept) {
  const fake = createFakeGitHub({ repository: "owner/repo", data, ledger, scope: "issues", intercept });
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-issues-")));
  try {
    const report = JSON.parse(await runScenarioStep(fake, /** @type {any} */ { entry: "project_issues", env: STEP_ENV, now: 1_000_000 }, { dir, policy }));
    return { report, projection: JSON.parse(report.outputs.projection), fake };
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

describe("projectQueueIssues", () => {
  it("comments on and closes the tracking Issue of finished Work", async () => {
    const { projection, fake } = await project({ issues: { 10: issueTen() } }, trackedLedger(true));
    expect(projection.warnings).toEqual([]);
    const issue = fake.object("issues")["10"];
    expect([issue.state, issue.state_reason]).toEqual(["closed", "completed"]);
    const comments = fake.object("comments")["10"];
    expect(comments).toHaveLength(1);
    expect(comments[0].body).toContain("Finished on the first try.");
    expect(comments[0].body).toContain(commentMarker(work.work_id, "completed"));
  });

  it("warns and leaves the Issue open when Issue writes are forbidden", async () => {
    const forbidden = (/** @type {string} */ method, /** @type {string} */ route) => ({ method, route, status: 403, times: 0, body: { message: "Issues write permission required" } });
    const fail = [forbidden("POST", "/repos/owner/repo/issues/10/comments"), forbidden("PATCH", "/repos/owner/repo/issues/10"), forbidden("POST", "/repos/owner/repo/issues")];
    const { projection, fake } = await project({ issues: { 10: issueTen() }, fail }, trackedLedger(true));
    expect(projection.warnings).toContain(`Work queue Issue projection failed for Work ${work.work_id}: Issues write permission required`);
    expect(fake.object("issues")["10"].state).toBe("open");
    expect(fake.object("comments")["10"] ?? []).toEqual([]);
  });

  it("moves a stale card to the first non-Draft status of its category", async () => {
    const card = issueTen({ body: `<!-- gh-aw-work-queue-issue:${work.work_id} -->`, user: { id: ISSUE_SCENARIO_VIEWER, type: "Bot", login: "github-actions[bot]" }, status: { id: 1, name: "Backlog", category: "backlog" } });
    const planning_statuses = [
      { id: 1, name: "Backlog", category: "backlog" },
      { id: 2, name: "Draft", category: "planned" },
      { id: 3, name: "Todo", category: "planned" },
    ];
    const { projection, report } = await project({ issues: { 10: card }, planning_statuses }, trackedLedger(false));
    expect(projection.warnings).toEqual([]);
    expect(report.api_writes).toContainEqual({ method: "PATCH", route: "/repos/owner/repo/issues/10", params: { status: "Todo" } });
  });

  it.each([
    ["the Issue listings fail", {}, [`Work queue Issue listing failed: Server Error`, `Work queue board listing failed: Server Error`]],
    [
      "a stale board cannot be rewritten",
      { 20: { id: 5020, number: 20, title: "Old board", body: "<!-- gh-aw-work-queue-board:default -->", state: "open", labels: [BOARD_LABEL], user: { id: 1, type: "Bot", login: "github-actions[bot]" } } },
      ["Work queue board #20 could not be updated: Server Error"],
    ],
    [
      "an orphaned card cannot be closed",
      { 30: { id: 5030, number: 30, title: "Orphan", body: "<!-- gh-aw-work-queue-issue:gone -->", state: "open", labels: ["wq"], user: { id: ISSUE_SCENARIO_VIEWER, type: "Bot", login: "github-actions[bot]" } } },
      ["Work queue orphaned Issue #30 could not be closed: Server Error"],
    ],
  ])("warns and continues when %s", async (_, issues, warnings) => {
    const failure = (/** @type {string} */ method, /** @type {string} */ route) => ({ method, route, status: 500, body: { message: "Server Error" } });
    const fail = [failure("GET", listingRoute("wq")), failure("GET", listingRoute(BOARD_LABEL)), failure("PATCH", "/repos/owner/repo/issues/20"), failure("POST", "/repos/owner/repo/issues/30/comments")];
    const listed = Object.keys(issues).length > 0;
    const { projection } = await project({ issues: { 10: trackedCard(), ...issues }, fail: listed ? fail.slice(2) : fail }, trackedLedger(false));
    expect(projection.warnings).toEqual(warnings);
  });

  it("creates one board per pool with Work", async () => {
    const other = testWork("other", w => Object.assign(w, { pool: "alpha", graph_id: "alpha-graph", payload: { title: "Task other" } }));
    const policy = { ...POLICY, pools: { ...POLICY.pools, alpha: { concurrency: 1, max_attempts: 1 } } };
    const { projection, report } = await project({ issues: { 10: trackedCard() } }, serialize(testSubmit(trackedLog(false), other)), policy);
    expect(projection.warnings).toEqual([]);
    expect(report.api_writes.filter((/** @type {any} */ write) => write.method === "POST" && write.route === "/repos/owner/repo/issues" && write.params.labels.includes(BOARD_LABEL))).toHaveLength(2);
  });

  it("adds the pool label to a card of a project-mode pool", async () => {
    const policy = { ...POLICY, pools: { default: { concurrency: 4, max_attempts: 3, mode: "project" } } };
    const labels = "/repos/owner/repo/issues/10/labels";
    const intercept = (/** @type {{method: string, path: string}} */ request) => (request.method === "POST" && request.path === labels ? /** @type {[number, unknown]} */ [200, [{ name: "wq" }, { name: "wq:default" }]] : undefined);
    const { projection, report } = await project({ issues: { 10: trackedCard() } }, trackedLedger(false), policy, intercept);
    expect(projection.warnings).toEqual([]);
    expect(report.api_writes).toContainEqual({ method: "POST", route: labels, params: { labels: ["wq:default"] } });
    expect(projection.updated).toBe(1);
  });

  it("refreshes a card without dependency links when the repository ID cannot be read", async () => {
    const fail = [{ method: "GET", route: "/repos/owner/repo", status: 500, body: { message: "Server Error" } }];
    const { projection, report } = await project({ issues: { 10: trackedCard() }, blocked_by: {}, fail }, trackedLedger(false));
    expect(projection.warnings).toEqual([]);
    expect(projection.updated).toBe(1);
    expect(report.api_writes.filter((/** @type {any} */ write) => write.route.endsWith("/dependencies/blocked_by"))).toEqual([]);
  });

  it("lists checkpointed attempts without attempt numbers in launch order", async () => {
    let log = trackedLog(false);
    for (const [index, runId] of ["701", "700"].entries()) {
      // Distinct parameters make distinct dispatch_next requests of the same dispatcher run.
      const planned = testDispatchNext(
        log,
        testDispatchParameters(parameters => (parameters.max_claims = index + 1))
      );
      const dispatchId = planned.decision.dispatches[0];
      log = testLaunch(planned.log, dispatchId, runId);
      log = appendTestCommit(log, TEST_ACTORS.reconciler, "release", { dispatch_id: dispatchId, reason: "run_missing" }, [{ kind: "Release", dispatch_id: dispatchId, reason: "run_missing" }]);
    }
    const state = replay(log);
    for (const claim of Object.values(state.claims)) delete claim.attempt;
    const { projection, report } = await project({ issues: { 10: trackedCard() } }, serialize([checkpointCommit(state, TEST_ACTORS.reconciler, 1)]));
    expect(projection.warnings).toEqual([]);
    const card = report.api_writes.find((/** @type {any} */ write) => write.method === "PATCH" && write.route === "/repos/owner/repo/issues/10");
    const runs = [...String(card.params.body).matchAll(/Attempt (\d)\*\* ended: .*?actions\/runs\/(\d+)/g)].map(match => [match[1], match[2]]);
    expect(runs).toEqual([
      ["1", "700"],
      ["2", "701"],
    ]);
  });
});

describe("handleIssueEvent", () => {
  it.each([
    ["push", {}],
    ["issues", { action: "opened" }],
    ["issue_comment", { action: "edited" }],
  ])("ignores %s %j without GitHub access", async (eventName, payload) => {
    const core = createFakeCore();
    const runtime = createRuntime({ core, context: { payload }, getOctokit: undefined, env: { GITHUB_EVENT_NAME: eventName } });
    await expect(handleIssueEvent(runtime)).resolves.toBeUndefined();
    expect(core.records.warning).toEqual([]);
  });
});

// Task cards of blocked
// Work list their blockers and are linked through the dependency API.
describe("projectQueueIssues blocked_by", () => {
  const DEPENDENCIES = "/dependencies/blocked_by";
  /** @param {string} key @param {(w: any) => void} [mutate] */
  const scenarioWork = (key, mutate) =>
    testWork(key, w => {
      Object.assign(w, { pool: "default", graph_id: "default-graph", payload: { title: `Task ${key}`, task: `Handle the ${key} shard.` } });
      mutate?.(w);
    });
  const blocker = scenarioWork("blocker");
  const blocked = scenarioWork("blocked", w => (w.depends_on = [{ kind: "work", work_id: blocker.work_id }]));
  const marker = `<!-- gh-aw-work-queue-issue:${blocked.work_id} -->`;
  /** @param {any} write */
  const body = write => (typeof write.params?.body === "string" ? write.params.body : "");
  /** @param {any} report */
  const dependencyWrites = report => report.api_writes.filter((/** @type {any} */ write) => write.route.endsWith(DEPENDENCIES));
  /** @param {any} report */
  const cardWrites = report => report.api_writes.filter((/** @type {any} */ write) => body(write).includes(marker));

  /**
   * Two projection passes over one fake; the trackers of both Work exist after the second.
   * @param {Record<string, any>} data
   * @param {string} [ledger]
   */
  async function run(data, ledger = serialize(testSubmit([], blocker, blocked))) {
    const fake = createFakeGitHub({ repository: "owner/repo", data, ledger, scope: "issues" });
    const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-blocked-")));
    try {
      const reports = [];
      for (const now of [1_000_000, 2_000_000]) {
        reports.push(JSON.parse(await runScenarioStep(fake, /** @type {any} */ { entry: "project_issues", env: STEP_ENV, now }, { dir, policy: POLICY })));
      }
      const works = replayLedger(fake.ledger()).works;
      return { reports, blockerTracker: works[blocker.work_id].tracker, blockedTracker: works[blocked.work_id].tracker };
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  }
  /** @param {any} report @param {string} text */
  function expectCreatedBody(report, text) {
    const writes = cardWrites(report);
    expect(writes[0].route).toBe("/repos/owner/repo/issues");
    expect(body(writes[0])).toContain(text);
  }

  it("links the blocker's Issue once through the dependency API", async () => {
    const { reports, blockerTracker, blockedTracker } = await run({ blocked_by: {} });
    const writes = dependencyWrites(reports[0]);
    expect(writes).toHaveLength(1);
    expect(writes[0].route).toBe(`/repos/owner/repo/issues/${blockedTracker.number}${DEPENDENCIES}`);
    expect(String(writes[0].params.issue_id)).toBe(blockerTracker.resource_id);
    expect(dependencyWrites(reports[1])).toEqual([]);
    expectCreatedBody(reports[0], `### Blocked by\n\n- #${blockerTracker.number} · pending`);
  });

  it("lists blockers without writing links when Issues have no dependency summary", async () => {
    const { reports, blockerTracker } = await run({});
    expect(dependencyWrites(reports[0])).toEqual([]);
    expect(dependencyWrites(reports[1])).toEqual([]);
    expectCreatedBody(reports[0], `### Blocked by\n\n- #${blockerTracker.number} · pending`);
  });

  it("links and rewrites the card once the blocker's card exists", async () => {
    const { reports, blockerTracker, blockedTracker } = await run({ blocked_by: {}, fail: [{ method: "POST", route: "/repos/owner/repo/issues", status: 502, times: 2 }] });
    expect(dependencyWrites(reports[0])).toEqual([]);
    const writes = dependencyWrites(reports[1]);
    expect(writes).toHaveLength(1);
    expect(writes[0].route).toBe(`/repos/owner/repo/issues/${blockedTracker.number}${DEPENDENCIES}`);
    expectCreatedBody(reports[0], `- task \`${blocker.work_id.slice(0, 8)}\` · pending`);
    expect(cardWrites(reports[1]).some((/** @type {any} */ write) => write.route === `/repos/owner/repo/issues/${blockedTracker.number}` && body(write).includes(`- #${blockerTracker.number} · pending`))).toBe(true);
  });

  /** @param {any} report @returns {string[]} */
  const warnings = report => JSON.parse(report.outputs.projection).warnings;

  it("links only the blocker a failed link write left out", async () => {
    const second = scenarioWork("second");
    const both = scenarioWork("blocked", w => (w.depends_on = [blocker, second].map(item => ({ kind: "work", work_id: item.work_id }))));
    let posts = 0;
    const intercept = (/** @type {{method: string, path: string}} */ request) =>
      request.method === "POST" && request.path.endsWith(DEPENDENCIES) && ++posts === 2 ? /** @type {[number, unknown]} */ [502, { message: "Bad Gateway" }] : undefined;
    const ledger = serialize(testSubmit([], blocker, second, both));
    const fake = createFakeGitHub({ repository: "owner/repo", data: { blocked_by: {} }, ledger, scope: "issues", intercept });
    const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-blocked-")));
    try {
      const reports = [];
      for (const now of [1_000_000, 2_000_000]) {
        reports.push(JSON.parse(await runScenarioStep(fake, /** @type {any} */ { entry: "project_issues", env: STEP_ENV, now }, { dir, policy: POLICY })));
      }
      const works = replayLedger(fake.ledger()).works;
      const card = works[both.work_id].tracker.number;
      expect(warnings(reports[0])).toEqual([`Work queue Issue projection failed for Work ${both.work_id}: Bad Gateway`]);
      const links = reports.map(report => dependencyWrites(report).map((/** @type {any} */ write) => [write.route, String(write.params.issue_id)]));
      const route = `/repos/owner/repo/issues/${card}${DEPENDENCIES}`;
      expect(links).toEqual([
        [
          [route, works[blocker.work_id].tracker.resource_id],
          [route, works[second.work_id].tracker.resource_id],
        ],
        [[route, works[second.work_id].tracker.resource_id]],
      ]);
      expect(warnings(reports[1])).toEqual([]);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("warns on every pass when the blocked-by list is forbidden", async () => {
    const fail = [{ method: "GET", route: `/repos/owner/repo/issues/102${DEPENDENCIES}?per_page=100`, status: 403, body: { message: "Resource not accessible by integration" } }];
    const { reports, blockedTracker } = await run({ blocked_by: {}, fail });
    expect(blockedTracker.number).toBe("102");
    expect(warnings(reports[0])).toEqual([`Work queue Issue projection failed for Work ${blocked.work_id}: Resource not accessible by integration`]);
    expect(warnings(reports[1])).toEqual(["Work queue card #102 could not be refreshed: Resource not accessible by integration"]);
    expect(dependencyWrites(reports[0])).toEqual([]);
    expect(dependencyWrites(reports[1])).toEqual([]);
  });

  it("never links a tracker whose ID is not its Issue's ID", async () => {
    const forged = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "999", number: "10" };
    const link = [{ kind: "TrackerLink", work_id: blocker.work_id, tracker: forged }];
    const ledger = serialize(appendTestCommit(testSubmit([], blocker, blocked), TEST_ACTORS.projector, "tracker_link", { operations: link }, link));
    const filed = { id: 5010, number: 10, title: "Filed by hand", body: "A maintainer filed this Issue.", state: "open", labels: [], user: { id: 77, type: "User", login: "maintainer" } };
    const { reports, blockedTracker } = await run({ blocked_by: {}, issues: { 10: filed } }, ledger);
    expect(blockedTracker).toBeTruthy();
    expect(dependencyWrites(reports[0])).toEqual([]);
  });
});
