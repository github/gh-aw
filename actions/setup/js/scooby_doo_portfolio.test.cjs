// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";
import { BATCH, POOL, WORKER, assignedIssueNumber, buildScoobyDooPlan, selectAssignedIssue } from "./scooby_doo_portfolio.cjs";
import { policyAllowsWorker } from "./work_queue_policy.cjs";
import { normalizeSubmitParameters } from "./work_queue_intents.cjs";

const require = createRequire(import.meta.url);
const h = require("./work_queue_test_helpers.cjs");
const repository = "owner/repo";
const repositoryId = "7";
const compiledPolicy = h.compiledDispatcherPolicy("scooby-doo-dispatcher", repository);

/**
 * @param {number} number
 * @param {{score?: number, title?: string, labels?: string[]}} [options]
 */
function candidate(number, { score = 30, title = `Distinct scooby task number ${number}`, labels = ["scooby-snack"] } = {}) {
  return { number, id: 1000 + number, title, labels, score, created_at: "2024-01-01T00:00:00Z" };
}

/**
 * @param {number} number
 * @param {string} state
 * @param {{work_id?: string, title?: string, pool?: string}} [options]
 */
function work(number, state, { work_id = `w-${number}-${state}`, title = `Distinct scooby task number ${number}`, pool = POOL } = {}) {
  return { pool, graph_id: `scooby-doo:${number}`, node_key: "k", work_id, state, priority: 3, fairness_key: "", worker_profile: WORKER, payload: { issue: { number, title } }, depends_on: [], subject: { kind: "issue" } };
}

/**
 * @param {any[]} candidates
 * @param {any[]} [works]
 */
function plan(candidates, works = []) {
  return buildScoobyDooPlan({ candidates, works, repository, repositoryId });
}

/** @param {{nodes: any[]}} result */
function numbers(result) {
  return result.nodes.map(node => node.payload.issue.number);
}

describe("buildScoobyDooPlan", () => {
  it("admits the three highest-scored issues as policy-approved Work with issue subjects", () => {
    const candidates = [candidate(5, { score: 50 }), candidate(4, { score: 60 }), candidate(3, { score: 70, labels: ["scooby-snack", "Community"] }), candidate(2, { score: 80 }), candidate(1, { score: 40 })];
    const result = plan(candidates);
    expect(numbers(result)).toEqual([2, 3, 4]);
    expect(result).toMatchObject({ version: 1, candidates: 5, admitted: 3, skipped: [] });
    expect(result.nodes.map(node => node.priority)).toEqual([2, 1, 2]);
    expect(plan([candidate(1, { score: 49.9 })]).nodes[0].priority).toBe(3);
    for (const node of result.nodes) {
      expect(node.subject).toEqual({ kind: "issue", host: "github.com", repository, repository_id: repositoryId, resource_id: String(1000 + node.payload.issue.number), number: String(node.payload.issue.number) });
      expect(node).not.toHaveProperty("backing_issue");
      expect(node.graph_id).toBe(`scooby-doo:${node.payload.issue.number}`);
    }
    expect(policyAllowsWorker(compiledPolicy, POOL, WORKER)).toBe(true);
    expect(normalizeSubmitParameters({ nodes: result.nodes }, compiledPolicy)).toHaveLength(3);
    expect(plan(candidates)).toEqual(result);
  });

  it("skips issues held by live Work and ignores other pools", () => {
    const result = plan([candidate(42, { score: 90 }), candidate(7)], [work(42, "claimed"), work(7, "claimed", { pool: "default" })]);
    expect(numbers(result)).toEqual([7]);
    expect(result.skipped).toEqual([{ number: 42, reason: "live_work" }]);
  });

  it("salts retries with prior Work and stops after two terminal attempts", () => {
    const fresh = plan([candidate(42)]).nodes[0];
    const retry = plan([candidate(42)], [work(42, "cancelled", { work_id: "w1" })]);
    expect(retry.admitted).toBe(1);
    expect(retry.nodes[0].node_key).not.toBe(fresh.node_key);

    const exhausted = plan([candidate(42), candidate(8)], [work(42, "cancelled", { work_id: "w1" }), work(42, "completed", { work_id: "w2" })]);
    expect(numbers(exhausted)).toEqual([8]);
    expect(exhausted.skipped).toEqual([{ number: 42, reason: "attempts_exhausted" }]);
  });

  it("dedups exact normalized topics within the batch and against live Work", () => {
    const batch = plan([candidate(1, { score: 90, title: "[WIP] Fix flaky scheduler test" }), candidate(2, { score: 80, title: "Fix flaky scheduler test!" }), candidate(3, { title: "Fix docs" }), candidate(4, { title: "fix docs" })]);
    expect(numbers(batch)).toEqual([1, 3, 4]);
    expect(batch.skipped).toEqual([{ number: 2, reason: "duplicate_topic" }]);

    const live = plan([candidate(2, { title: "Fix flaky scheduler test!" }), candidate(3)], [work(1, "queued", { title: "[WIP] Fix flaky scheduler test" })]);
    expect(numbers(live)).toEqual([3]);
    expect(live.skipped).toEqual([{ number: 2, reason: "duplicate_topic" }]);
  });

  it("re-stages stored definitions verbatim when nothing is fresh", () => {
    const works = [1, 2, 3, 4].map(number => work(number, "queued"));
    const result = plan(
      [1, 2, 3, 4].map(number => candidate(number)),
      works
    );
    expect(result.admitted).toBe(0);
    expect(result.nodes).toHaveLength(BATCH);
    expect(result.nodes).toEqual(
      works.slice(0, BATCH).map(({ graph_id, node_key, pool, priority, fairness_key, worker_profile, payload, depends_on, subject }) => ({ graph_id, node_key, pool, priority, fairness_key, worker_profile, payload, depends_on, subject }))
    );
    expect(() => plan([], [])).toThrow("No schedulable scooby-snack issues");
  });

  it("rejects malformed input", () => {
    expect(() => plan([{ ...candidate(1), number: 0 }])).toThrow("candidates are malformed");
    expect(() => buildScoobyDooPlan({ candidates: [candidate(1)], works: /** @type {any} */ {}, repository, repositoryId })).toThrow("malformed");
    expect(() => plan([candidate(1)], [{ ...work(1, "queued"), payload: { issue: {} } }])).toThrow("queue Work is malformed");
    expect(() => buildScoobyDooPlan({ candidates: [candidate(1)], works: [], repository, repositoryId: "0" })).toThrow("repository ID");
  });
});

describe("selectAssignedIssue", () => {
  const assignment = { claims: [{ handle: "h1", work: { issue: { number: 42, title: "Stored title", labels: ["scooby-snack"], url: "https://github.com/owner/repo/issues/42" } } }] };
  /** @param {Record<string, any>} [overrides] */
  const issue = (overrides = {}) => ({
    number: 42,
    title: "Live title",
    state: "open",
    labels: [{ name: "scooby-snack" }, { name: "bug" }],
    assignees: [],
    html_url: "https://github.com/owner/repo/issues/42",
    body: `${"word \n\t ".repeat(200)}`,
    ...overrides,
  });

  it("selects an eligible open scooby-snack issue with a collapsed body excerpt", () => {
    const selection = selectAssignedIssue({ assignment, issue: issue() });
    expect(selection).toMatchObject({ claim_handle: "h1", issue_number: 42, title: "Live title", labels: ["scooby-snack", "bug"], eligible: true, reason: null });
    expect(selection.body_excerpt).toBe(`${"word ".repeat(120)}`.slice(0, 600) + "…");
    expect(selectAssignedIssue({ assignment, issue: issue({ body: "  short\n body " }) }).body_excerpt).toBe("short body");
  });

  it.each([
    [{ pull_request: { url: "x" } }, "pull_request"],
    [{ state: "closed" }, "closed"],
    [{ labels: [{ name: "cookie" }, { name: "bug" }] }, "missing_scooby_snack_label"],
    [{ labels: [{ name: "scooby-snack" }, { name: "copilot-retry-blocked" }] }, "excluded_label:copilot-retry-blocked"],
    [{ labels: [{ name: "scooby-snack" }, { name: "campaign:x" }] }, "excluded_label:campaign:x"],
    [{ assignees: [{ login: "someone" }] }, "assigned"],
  ])("marks %j ineligible as %s", (overrides, reason) => {
    expect(selectAssignedIssue({ assignment, issue: issue(overrides) })).toMatchObject({ eligible: false, reason });
  });

  it("marks an unreadable issue unavailable", () => {
    expect(selectAssignedIssue({ assignment, issue: null })).toMatchObject({ eligible: false, reason: "unavailable", title: "Stored title", html_url: "https://github.com/owner/repo/issues/42" });
    expect(selectAssignedIssue({ assignment, issue: null, fetchError: "HTTP 403" }).reason).toBe("unavailable: HTTP 403");
    expect(() => selectAssignedIssue({ assignment, issue: issue({ number: 43 }) })).toThrow();
  });

  it("requires exactly one Claim with an issue payload", () => {
    expect(assignedIssueNumber(assignment)).toEqual({ handle: "h1", number: 42, title: "Stored title" });
    expect(() => assignedIssueNumber({ claims: [] })).toThrow("exactly one original Claim");
    expect(() => assignedIssueNumber({ claims: [assignment.claims[0], assignment.claims[0]] })).toThrow("exactly one original Claim");
    expect(() => assignedIssueNumber({ claims: [{ handle: "h1", work: {} }] })).toThrow("exactly one original Claim");
  });
});
