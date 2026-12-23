// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";
import { BATCH, POOL, WORKER, assignedPull, buildStalePrCleanupPlan, listStalePulls, selectAssignedPull } from "./stale_pr_cleanup_portfolio.cjs";

const require = createRequire(import.meta.url);
const { compiledDispatcherPolicy, policyAllowsWorker, testLedger } = require("./work_queue_client.test_helpers.cjs");
const repository = "owner/repo";
const repositoryId = "7";
const compiledPolicy = compiledDispatcherPolicy("stale-pr-cleanup-producer", repository);
const NOW = Date.parse("2026-12-22T00:00:00Z");

/** @param {number} days */
function daysAgo(days) {
  return new Date(NOW - days * 24 * 60 * 60 * 1000).toISOString();
}

/**
 * @param {number} number
 * @param {Record<string, any>} [overrides]
 */
function candidate(number, overrides = {}) {
  return { number, id: 1000 + number, title: `PR ${number}`, author: "octocat", bot: false, draft: false, labels: [], updated_at: daysAgo(40), ...overrides };
}

/**
 * @param {number} number
 * @param {string} state
 * @param {Record<string, any>} [overrides]
 */
function work(number, state, overrides = {}) {
  return { pool: POOL, graph_id: `stale-pr-cleanup:${number}`, node_key: "k", work_id: `w-${number}-${state}`, state, priority: 3, worker_profile: WORKER, payload: { pull_request: { number } }, depends_on: [], ...overrides };
}

/**
 * @param {any[]} candidates
 * @param {any[]} [works]
 */
function plan(candidates, works = []) {
  return buildStalePrCleanupPlan({ candidates, works, repository, repositoryId });
}

/** @param {{nodes: any[]}} result */
function numbers(result) {
  return result.nodes.map(node => node.payload.pull_request.number);
}

describe("buildStalePrCleanupPlan", () => {
  it("admits likely closures first, then the longest inactive, as policy-approved Work", () => {
    const candidates = [
      candidate(1, { updated_at: daysAgo(31) }),
      candidate(2, { updated_at: daysAgo(90) }),
      candidate(3, { draft: true, updated_at: daysAgo(35) }),
      candidate(4, { bot: true, author: "dependabot[bot]", updated_at: daysAgo(60) }),
      candidate(5, { updated_at: daysAgo(90) }),
    ];
    const result = plan(candidates);
    expect(numbers(result)).toEqual([4, 3, 2, 5, 1]);
    expect(result).toMatchObject({ version: 1, candidates: 5, admitted: 5, skipped: [] });
    for (const node of result.nodes) {
      const { number } = node.payload.pull_request;
      expect(node).toMatchObject({ graph_id: `stale-pr-cleanup:${number}`, pool: POOL, priority: 3, worker_profile: WORKER, depends_on: [] });
      expect(node).not.toHaveProperty("subject");
      expect(node).not.toHaveProperty("tracker");
      expect(node.payload.pull_request).toEqual({ number, title: `PR ${number}` });
      expect(node.payload.effect_contract.targets).toEqual([{ repository, repository_id: repositoryId, kind: "pull_request", number: String(number) }]);
    }
    expect(policyAllowsWorker(compiledPolicy, POOL, WORKER)).toBe(true);
    expect(compiledPolicy.pools[POOL]).toMatchObject({ concurrency: BATCH, max_attempts: 2 });
    const queue = testLedger();
    queue.admit(result.nodes, compiledPolicy);
    expect(queue.works().map(entry => entry.graph_id)).toEqual(result.nodes.map(node => node.graph_id));
    expect(plan(candidates)).toEqual(result);
  });

  it("ranks pull requests with fewer earlier attempts first", () => {
    const result = plan(
      [candidate(1, { draft: true, updated_at: daysAgo(90) }), candidate(2, { updated_at: daysAgo(31) }), candidate(3, { updated_at: daysAgo(60) })],
      [work(1, "completed", { work_id: "a" }), work(3, "completed", { work_id: "b" }), work(3, "cancelled", { work_id: "c" })]
    );
    expect(numbers(result)).toEqual([2, 1, 3]);
  });

  it("skips pull requests held by live Work and ignores other pools", () => {
    const result = plan([candidate(42), candidate(7)], [work(42, "claimed"), work(7, "claimed", { pool: "default" })]);
    expect(numbers(result)).toEqual([7]);
    expect(result.skipped).toEqual([{ number: 42, reason: "live_work" }]);
  });

  it("keeps at most BATCH live Work in the pool", () => {
    const live = Array.from({ length: BATCH - 2 }, (_, index) => work(100 + index, "available"));
    const result = plan(
      [1, 2, 3, 4, 5].map(number => candidate(number)),
      live
    );
    expect(result.admitted).toBe(2);
    expect(numbers(result)).toEqual([1, 2]);
  });

  it("salts a re-admission with the pull request's terminal Work", () => {
    const fresh = plan([candidate(42)]).nodes[0];
    const again = plan([candidate(42)], [work(42, "completed", { work_id: "w1" })]);
    expect(again.admitted).toBe(1);
    expect(again.nodes[0].graph_id).toBe(fresh.graph_id);
    expect(again.nodes[0].node_key).not.toBe(fresh.node_key);
  });

  it("re-stages live stored definitions verbatim when nothing is fresh", () => {
    const works = Array.from({ length: BATCH + 2 }, (_, index) => work(index + 1, "available"));
    const result = plan(
      works.map(entry => candidate(entry.payload.pull_request.number)),
      [work(99, "completed"), ...works]
    );
    expect(result.admitted).toBe(0);
    expect(result.nodes).toEqual(works.slice(0, BATCH).map(({ graph_id, node_key, pool, priority, worker_profile, payload, depends_on }) => ({ graph_id, node_key, pool, priority, worker_profile, payload, depends_on })));
  });

  it("fails when the backlog emptied and only terminal Work remains", () => {
    expect(() => plan([], [])).toThrow("No schedulable stale pull requests");
    expect(() => plan([], [work(1, "completed"), work(2, "cancelled")])).toThrow("No schedulable stale pull requests");
  });

  it("rejects malformed input", () => {
    expect(() => plan([{ ...candidate(1), number: 0 }])).toThrow("candidates are malformed");
    expect(() => plan([{ ...candidate(1), updated_at: "never" }])).toThrow("candidates are malformed");
    expect(() => buildStalePrCleanupPlan({ candidates: [candidate(1)], works: /** @type {any} */ {}, repository, repositoryId })).toThrow("malformed");
    expect(() => plan([candidate(1)], [{ ...work(1, "available"), payload: { pull_request: {} } }])).toThrow("queue Work is malformed");
    expect(() => buildStalePrCleanupPlan({ candidates: [candidate(1)], works: [], repository, repositoryId: "0" })).toThrow("repository ID");
  });
});

describe("listStalePulls", () => {
  it("lists stale pull requests without exemption labels and stops at the first page with a fresh one", async () => {
    /** @param {number} number @param {number} days @param {Record<string, any>} [overrides] */
    const pull = (number, days, overrides = {}) => ({ number, id: 10 + number, title: `PR ${number}`, user: { login: "octocat", type: "User" }, draft: false, labels: [], updated_at: daysAgo(days), ...overrides });
    const pages = [
      [pull(1, 50, { labels: [{ name: "Hold" }] }), pull(2, 45, { user: { login: "dependabot[bot]", type: "Bot" }, draft: true, labels: [{ name: "dependencies" }] })],
      [pull(3, 31, { user: { login: "Copilot", type: "Bot" } }), pull(4, 2, { user: null })],
      [pull(5, 1)],
    ];
    let requested = 0;
    /** @type {any} */
    let parameters;
    const github = {
      rest: { pulls: { list: "pulls.list" } },
      paginate: async (/** @type {unknown} */ _method, /** @type {any} */ options, /** @type {(response: {data: any[]}, done: () => void) => any[]} */ map) => {
        parameters = options;
        const collected = [];
        let stopped = false;
        for (const data of pages) {
          requested += 1;
          collected.push(...map({ data }, () => (stopped = true)));
          if (stopped) break;
        }
        return collected;
      },
    };
    const candidates = await listStalePulls(github, { owner: "owner", repo: "repo" }, NOW);
    expect(candidates.map(entry => entry.number)).toEqual([2, 3]);
    expect(candidates[0]).toEqual({ number: 2, id: 12, title: "PR 2", author: "dependabot[bot]", bot: true, draft: true, labels: ["dependencies"], updated_at: daysAgo(45) });
    expect(candidates[1]).toMatchObject({ author: "Copilot", bot: false });
    expect(requested).toBe(2);
    expect(parameters).toEqual({ owner: "owner", repo: "repo", state: "open", sort: "updated", direction: "asc", per_page: 100 });
  });
});

describe("selectAssignedPull", () => {
  const assignment = { claims: [{ handle: "h1", work: { pull_request: { number: 42, title: "Stored title" } } }] };
  /** @param {Record<string, any>} [overrides] */
  const pull = (overrides = {}) => ({
    number: 42,
    title: "Live title",
    state: "open",
    user: { login: "octocat", type: "User" },
    draft: true,
    labels: [{ name: "a" }],
    updated_at: daysAgo(40),
    mergeable_state: "dirty",
    html_url: "https://github.com/owner/repo/pull/42",
    ...overrides,
  });

  it("selects an open, still inactive pull request", () => {
    expect(selectAssignedPull({ assignment, pull: pull(), now: NOW })).toEqual({
      claim_handle: "h1",
      pull_number: 42,
      title: "Live title",
      author: "octocat",
      bot: false,
      draft: true,
      labels: ["a"],
      updated_at: daysAgo(40),
      days_inactive: 40,
      mergeable_state: "dirty",
      html_url: "https://github.com/owner/repo/pull/42",
      eligible: true,
      reason: null,
    });
  });

  it.each([
    [{ state: "closed" }, "closed"],
    [{ labels: [{ name: "Keep-Open" }] }, "exempt_label:keep-open"],
    [{ updated_at: daysAgo(3) }, "active"],
    [{ state: "closed", labels: [{ name: "hold" }] }, "closed"],
  ])("marks %j ineligible as %s", (overrides, reason) => {
    expect(selectAssignedPull({ assignment, pull: pull(overrides), now: NOW })).toMatchObject({ eligible: false, reason });
  });

  it("marks an unreadable pull request unavailable with only its stored identity", () => {
    expect(selectAssignedPull({ assignment, pull: null })).toEqual({ claim_handle: "h1", pull_number: 42, title: "Stored title", eligible: false, reason: "unavailable" });
    expect(selectAssignedPull({ assignment, pull: null, fetchError: "HTTP 404" }).reason).toBe("unavailable: HTTP 404");
    expect(() => selectAssignedPull({ assignment, pull: pull({ number: 43 }), now: NOW })).toThrow("#43");
  });

  it("requires exactly one Claim with a pull request payload", () => {
    expect(assignedPull(assignment)).toEqual({ handle: "h1", number: 42, title: "Stored title" });
    expect(() => assignedPull({ claims: [] })).toThrow("exactly one original Claim");
    expect(() => assignedPull({ claims: [assignment.claims[0], assignment.claims[0]] })).toThrow("exactly one original Claim");
    expect(() => assignedPull({ claims: [{ handle: "h1", work: {} }] })).toThrow("exactly one original Claim");
  });
});
