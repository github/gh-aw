// @ts-check
import { describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { inspect } from "node:util";
import { BATCH, CLUSTER_SIZE, POOL, WORKER, alertFingerprint, buildCodeScanningPlan, clusterId, describeSelectedAlerts, hasUncoveredAlert, listOpenPullFiles, selectAssignedCluster } from "./code_scanning_portfolio.cjs";
import { createRequire } from "node:module";
import { sanitizeContent } from "./sanitize_content.cjs";

const require = createRequire(import.meta.url);
const { compiledDispatcherPolicy, policyAllowsWorker, stagePlan, stagedIntents, testLedger, workerWorkflow } = require("./work_queue_client.test_helpers.cjs");
const { digest } = require("./strict_json.cjs");
/** The scheduled pool dispatcher's request for the code-scanning pool. */
const maintenanceDispatch = { pool: POOL, max_claims: BATCH, max_dispatches: BATCH };
const repository = "owner/repo";
const repositoryId = "7";
const compiledPolicy = compiledDispatcherPolicy("code-scanning-dispatcher", repository);

/**
 * @param {number} number
 * @param {{tool?: string, rule?: string, level?: string, path?: string, line?: number, message?: string}} [options]
 */
function alert(number, { tool = "CodeQL", rule = `js/rule-${number}`, level = "medium", path = `src/dir-${number}/file.js`, line = 10, message = `Untrusted finding ${number}` } = {}) {
  const severity = ["critical", "high", "medium", "low"].includes(level) ? { security_severity_level: level } : { severity: level };
  return { number, state: "open", tool: { name: tool }, rule: { id: rule, ...severity }, most_recent_instance: { location: { path, start_line: line }, message: { text: message } } };
}

/**
 * @param {any[]} alerts
 * @param {{pulls?: any[], works?: any[]}} [options]
 */
function plan(alerts, { pulls = [], works = [] } = {}) {
  return buildCodeScanningPlan({ alerts, pulls, works, repository, repositoryId });
}

/** @param {{nodes: Array<{payload: {alerts: Array<{number: number}>}}>}} result */
function clusters(result) {
  return result.nodes.map(node => node.payload.alerts.map(member => member.number));
}

/**
 * @param {number} number
 * @param {{title?: string, body?: string, files?: string[]}} fields
 */
function pull(number, { title = "Unrelated PR", body = "", files = [] }) {
  return { number, title, body, files };
}

/**
 * Base64 cluster key that Work and fixer pull requests carried before versioned cluster IDs.
 * @param {any} source
 */
function legacyKey(source) {
  return Buffer.from(JSON.stringify([source.tool.name, source.rule.id, source.most_recent_instance.location.path.split("/").slice(0, -1).join("/")])).toString("base64");
}

/**
 * The node the dispatcher staged for this cluster before versioned cluster IDs.
 * @param {any} node
 * @param {any} lead
 */
function legacyNode(node, lead) {
  const { cluster_id, ...payload } = node.payload;
  return { ...node, graph_id: `code-scanning-cluster:${digest(legacyKey(lead))}`, payload: { ...payload, cluster_key: legacyKey(lead) } };
}

/** The compiled queue over the Go engine: trusted submissions, pool dispatch and worker assignments. */
function ledger() {
  const policy = compiledPolicy;
  const queue = testLedger();
  return {
    policy,
    state: queue.state,
    works: queue.works,
    /** @param {any[]} nodes */
    submit: nodes => queue.admit(nodes, policy),
    /** @param {{pool: string, max_claims: number, max_dispatches: number}} request */
    dispatch: request => {
      const pool = policy.pools[request.pool];
      // The dispatcher may launch only this portfolio's worker.
      const profiles = { [WORKER]: { workflow: workerWorkflow(WORKER) } };
      queue.dispatchNext({ ...request, concurrency: pool.concurrency, profiles });
    },
    /** @param {string} work_id */
    cancel: work_id => queue.cancel(work_id),
    /** The worker assignment of every Dispatch. */
    assignments: () => Object.keys(queue.state().dispatches).map(queue.assignment),
  };
}

/**
 * Minimal Octokit double: paginate resolves list endpoints from fixtures.
 * @param {{pulls: any[], files: Record<number, any[] | Error>}} fixtures
 */
function fakeGithub(fixtures) {
  const github = {
    rest: { pulls: { list: () => {}, listFiles: () => {} } },
    /** @type {any[]} */
    calls: [],
    /**
     * @param {any} method
     * @param {any} params
     */
    paginate: async (method, params) => {
      github.calls.push(params);
      if (method === github.rest.pulls.list) return fixtures.pulls;
      const files = fixtures.files[params.pull_number];
      if (files instanceof Error) throw files;
      if (!files) throw new Error(`unexpected pull request ${params.pull_number}`);
      return files;
    },
  };
  return github;
}

const ai = Array.from({ length: 7 }, (_, index) => alert(50 + index, { tool: "AI Scan", rule: "ai-scan/cwe-79", level: "low", path: `pkg/web/file-${index}.go` }));
const aiRuleOnly = alert(9, { tool: "", rule: "ai-scan/cwe-22", level: "note" });
const backlog = [alert(4, { level: "high" }), ...ai, alert(3, { level: "critical" }), aiRuleOnly];

describe("code scanning work-queue portfolio", () => {
  it("stages AI Scan-first clusters of related alerts as three bounded fixer tasks", () => {
    const result = plan(backlog);
    expect(plan([...backlog].reverse())).toEqual(result);
    expect(plan([...backlog, ai[3]])).toEqual(result);
    expect(result).toMatchObject({ version: 1, open_alerts: 10, admitted: 3, covered: [] });
    expect(result).not.toHaveProperty("dispatch");
    expect(clusters(result)).toEqual([[9], [50, 51, 52, 53, 54], [3]]);
    expect(result.nodes.map(node => node.priority)).toEqual([1, 1, 2]);
    expect(Buffer.byteLength(JSON.stringify(result))).toBeLessThan(16384);
    for (const node of result.nodes) {
      const lead = backlog.find(candidate => candidate.number === node.payload.alerts[0].number);
      expect(node).toMatchObject({ pool: POOL, worker_profile: WORKER, depends_on: [] });
      expect(node.graph_id).toMatch(/^code-scanning-cluster:[0-9a-f]{64}$/);
      expect(node.node_key).toMatch(/^[0-9a-f]{64}$/);
      expect(node.payload).toMatchObject({ cluster_id: clusterId(lead), tool: lead?.tool.name, rule_id: lead?.rule.id });
      expect(node.payload).not.toHaveProperty("cluster_key");
      expect(node.payload.alerts.length).toBeLessThanOrEqual(CLUSTER_SIZE);
      for (const member of node.payload.alerts) {
        const source = backlog.find(candidate => candidate.number === member.number);
        expect(member).toEqual({ number: source?.number, severity: expect.any(String), path: source?.most_recent_instance.location.path, fingerprint: alertFingerprint(source) });
      }
      expect(node.payload.resource_scope).toEqual({ version: 1, resources: [{ host: "github.com", repository, repository_id: repositoryId }] });
      expect(node.payload.effect_contract).toEqual({ version: 1, outputs: expect.arrayContaining([{ type: "create_pull_request", min: 1, max: 1 }]) });
    }
    expect(result.nodes.map(node => node.payload.ai_scan)).toEqual([true, true, false]);
    const severity = plan([alert(9, { level: "note" }), alert(2, { level: "error" }), alert(5, { level: "warning" }), alert(6, { level: "low" }), { number: 1 }]);
    expect(clusters(severity)).toEqual([[2], [5], [9]]);
    expect(severity.nodes.map(node => node.priority)).toEqual([2, 3, 4]);
    expect(plan([{ number: 1 }]).nodes[0]).toMatchObject({ priority: 5, payload: { severity: "unknown", rule_id: "", tool: "", alerts: [{ number: 1, path: "", fingerprint: '["","",0,""]' }] } });
    const astral = plan([alert(8, { level: "high", message: `${"x".repeat(255)}😀😀` })]).nodes[0].payload.alerts[0].fingerprint;
    expect(JSON.parse(astral)[3]).toBe(`${"x".repeat(255)}😀`);
  });

  it("splits clusters by scanner, rule and parent directory and never stages one file twice", () => {
    const otherDirectory = alert(60, { tool: "AI Scan", rule: "ai-scan/cwe-79", level: "low", path: "pkg/other/file.go" });
    const sameFileOtherRule = alert(61, { tool: "AI Scan", rule: "ai-scan/other", level: "low", path: "pkg/web/file-0.go" });
    const otherScanner = alert(62, { tool: "CodeQL", rule: "ai-scan/cwe-79", level: "low", path: "pkg/web/scanner.go" });
    expect(clusters(plan([otherDirectory, sameFileOtherRule, otherScanner, ...ai]))).toEqual([[50, 51, 52, 53, 54], [60], [62]]);
    expect(clusters(plan([sameFileOtherRule]))).toEqual([[61]]);
    const id = clusterId(ai[0]);
    expect(id).toBe("code-scanning-cluster-v1-b4841c7f557b44962ecb6f203a75e636ea071a947f3fa2e2efeb345c362c26ba");
    expect(ai.map(clusterId)).toEqual(ai.map(() => id));
    expect(new Set([id, ...[otherDirectory, sameFileOtherRule, otherScanner].map(clusterId)]).size).toBe(4);
  });

  it("skips every alert an open pull request covers and reports the blocking pull requests", () => {
    const target = alert(42, { level: "critical", path: "example.go" });
    const other = alert(77, { level: "low", path: "unrelated.go" });
    const fresh = (/** @type {any[]} */ pulls) => clusters(plan([target, other], { pulls }));
    expect(fresh([])).toEqual([[42], [77]]);
    const renamed = plan([target, other], { pulls: [pull(101, { title: "Refactor example", files: ["example.go", "renamed.go"] })] });
    expect(clusters(renamed)).toEqual([[77]]);
    expect(renamed.covered).toEqual([{ number: 42, pull_numbers: [101] }]);
    const url = `https://github.com/${repository}/security/code-scanning/42`;
    expect(fresh([pull(100, { body: `Fixes ${url}.` })])).toEqual([[77]]);
    for (const body of [`${url}0`, "https://github.com/other/repo/security/code-scanning/42", "Fix issue #42; unrelated work"]) expect(fresh([pull(100, { body })])).toEqual([[42], [77]]);
    for (const body of ["**Alert Number**: #42", "**Alerts**: #43, #42", "Fix AI Scan #42"]) expect(fresh([pull(100, { body })])).toEqual([[77]]);
    expect(fresh([pull(100, { title: "Fix code scanning alert #42" })])).toEqual([[77]]);
    expect(hasUncoveredAlert({ alerts: [target], pulls: [pull(100, { body: `Fixes ${url}` })], repository })).toBe(false);
    expect(hasUncoveredAlert({ alerts: [target, other], pulls: [pull(100, { body: `Fixes ${url}` })], repository })).toBe(true);
  });

  it("lets a fixer pull request's cluster marker block that cluster only, including unbatched alerts", () => {
    const marker = `Code scanning cluster: ${clusterId(ai[0])}`;
    const body = sanitizeContent(`# Security Fix\n\n${marker}`);
    expect(body).toContain(marker);
    const fixer = pull(100, { title: "[code-scanning-fix] Escape rendered HTML", body });
    const result = plan(backlog, { pulls: [fixer] });
    expect(clusters(result)).toEqual([[9], [3], [4]]);
    expect(result.covered.map(entry => entry.number)).toEqual([50, 51, 52, 53, 54, 55, 56]);
    expect(clusters(plan(backlog, { pulls: [{ ...fixer, title: "Unrelated PR" }] }))).toEqual(clusters(plan(backlog)));
  });

  it("keeps queued Work's alerts, clusters and files out of new Work and re-stages stored Work when nothing is new", () => {
    const queue = ledger();
    const first = plan(backlog);
    queue.submit(first.nodes);
    expect(queue.works()).toHaveLength(3);
    const sameFile = alert(70, { rule: "js/other", path: "pkg/web/file-0.go", level: "critical" });
    const second = plan([...backlog, sameFile], { works: queue.works() });
    expect(clusters(second)).toEqual([[4]]);
    queue.submit(second.nodes);
    const admitted = queue.works();
    const third = plan(
      backlog.filter(candidate => candidate.number !== 55 && candidate.number !== 56),
      { works: admitted }
    );
    expect(third).toMatchObject({ admitted: 0, open_alerts: 8 });
    expect(third.nodes).toEqual([...first.nodes, ...second.nodes].slice(0, BATCH));
    queue.submit(third.nodes);
    expect(queue.works()).toEqual(admitted);
    const directory = fs.mkdtempSync(path.join(os.tmpdir(), "code-scanning-plan-"));
    try {
      stagePlan(directory, JSON.stringify(third));
      expect(stagedIntents(directory).map(intent => intent.kind)).toEqual(["submit"]);
    } finally {
      fs.rmSync(directory, { recursive: true, force: true });
    }
  });

  it("re-admits alerts after a closed remediation pull request but suppresses fingerprints whose retries ran out", () => {
    const queue = ledger();
    const target = alert(42, { level: "critical", path: "example.go" });
    const first = plan([target]);
    queue.submit(first.nodes);
    const [work] = queue.works();
    const completed = [{ ...work, state: "completed" }];
    const markerPull = pull(100, { title: "[code-scanning-fix] Fix example", body: `Code scanning cluster: ${clusterId(target)}` });
    const covered = plan([target], { pulls: [markerPull], works: completed });
    expect(covered).toMatchObject({ admitted: 0, covered: [{ number: 42, pull_numbers: [100] }] });
    expect(covered.nodes).toEqual(first.nodes);
    const reopened = plan([target], { works: completed });
    expect(reopened.admitted).toBe(1);
    expect(reopened.nodes[0].graph_id).toBe(first.nodes[0].graph_id);
    expect(reopened.nodes[0].node_key).not.toBe(first.nodes[0].node_key);
    queue.submit(reopened.nodes);
    expect(queue.works()).toHaveLength(2);
    const exhausted = ledger();
    exhausted.submit(first.nodes);
    exhausted.cancel(exhausted.works()[0].work_id);
    expect(exhausted.works()[0].state).toBe("cancelled");
    const suppressed = plan([target], { works: exhausted.works() });
    expect(suppressed.admitted).toBe(0);
    expect(suppressed.nodes).toEqual(first.nodes);
    const moved = plan([alert(42, { level: "critical", path: "example.go", line: 99 })], { works: exhausted.works() });
    expect(moved.admitted).toBe(1);
    exhausted.submit(moved.nodes);
    expect(exhausted.works().map(entry => entry.state)).toEqual(["cancelled", "available"]);
  });

  it("treats legacy cluster keys of queued Work and open pull requests as the same cluster during the transition", () => {
    const fresh = plan(backlog);
    const leads = fresh.nodes.map(node => backlog.find(candidate => candidate.number === node.payload.alerts[0].number));
    const legacy = fresh.nodes.map((node, index) => legacyNode(node, leads[index]));
    const queue = ledger();
    queue.submit(legacy);
    expect(queue.works().map(work => work.payload.cluster_key)).toEqual(leads.map(legacyKey));
    // Live legacy Work holds its cluster, so unbatched alerts 55 and 56 stay out of new Work.
    const next = plan(backlog, { works: queue.works() });
    expect(clusters(next)).toEqual([[4]]);
    expect(next.nodes[0].payload.cluster_id).toBe(clusterId(backlog[0]));
    expect(next.nodes[0].payload).not.toHaveProperty("cluster_key");
    const restaged = plan(
      backlog.filter(candidate => candidate.number !== 4),
      { works: queue.works() }
    );
    expect(restaged.admitted).toBe(0);
    expect(restaged.nodes).toEqual(legacy);
    queue.submit(restaged.nodes);
    expect(queue.works()).toHaveLength(3);

    const legacyPull = pull(100, { title: "[code-scanning-fix] Escape rendered HTML", body: sanitizeContent(`# Security Fix\n\nCode scanning cluster: ${legacyKey(ai[0])}`) });
    expect(plan(backlog, { pulls: [legacyPull] }).covered.map(entry => entry.number)).toEqual([50, 51, 52, 53, 54, 55, 56]);
    expect(hasUncoveredAlert({ alerts: ai, pulls: [legacyPull], repository })).toBe(false);
    expect(hasUncoveredAlert({ alerts: ai, pulls: [{ ...legacyPull, body: `Code scanning cluster: ${legacyKey(ai[0]).slice(0, -4)}` }], repository })).toBe(true);

    queue.dispatch(maintenanceDispatch);
    const assignment = queue.assignments().find(entry => entry.claims[0].work.alerts.length === CLUSTER_SIZE);
    expect(assignment.claims[0].work.cluster_key).toBe(legacyKey(ai[0]));
    expect(selectAssignedCluster({ assignment, pulls: [], repository })).toMatchObject({ cluster_id: clusterId(ai[0]), covered_alerts: [] });
    expect(selectAssignedCluster({ assignment, pulls: [legacyPull], repository })).toMatchObject({ alerts: [], covered_alerts: [50, 51, 52, 53, 54].map(number => ({ number, pull_numbers: [100] })) });
  });

  it("keeps retry behavior for legacy Work: re-admits after a closed pull request and suppresses exhausted fingerprints", () => {
    const target = alert(42, { level: "critical", path: "example.go" });
    const [first] = plan([target]).nodes;
    const legacy = legacyNode(first, target);
    const queue = ledger();
    queue.submit([legacy]);
    const [work] = queue.works();
    const completed = [{ ...work, state: "completed" }];
    const legacyPull = pull(100, { title: "[code-scanning-fix] Fix example", body: `Code scanning cluster: ${legacyKey(target)}` });
    expect(plan([target], { pulls: [legacyPull], works: completed })).toMatchObject({ admitted: 0, covered: [{ number: 42, pull_numbers: [100] }], nodes: [legacy] });
    const reopened = plan([target], { works: completed });
    expect(reopened.admitted).toBe(1);
    expect(reopened.nodes[0].payload.cluster_id).toBe(clusterId(target));
    expect(reopened.nodes[0].node_key).toBe(digest({ alerts: [[42, alertFingerprint(target)]], after: [work.work_id] }));
    queue.submit(reopened.nodes);
    expect(queue.works()).toHaveLength(2);
    const exhausted = ledger();
    exhausted.submit([legacy]);
    exhausted.cancel(exhausted.works()[0].work_id);
    expect(plan([target], { works: exhausted.works() })).toMatchObject({ admitted: 0, nodes: [legacy] });
    expect(plan([alert(42, { level: "critical", path: "example.go", line: 99 })], { works: exhausted.works() }).admitted).toBe(1);
  });

  it("grants three Claims from the dedicated pool and projects each worker's cluster without covered alerts", () => {
    const queue = ledger();
    expect(queue.policy.pools[POOL]).toMatchObject({ concurrency: 3, max_attempts: 3 });
    expect(policyAllowsWorker(queue.policy, POOL, WORKER)).toBe(true);
    expect(queue.policy.effect_scope).toBe(repository);
    const first = plan(backlog);
    queue.submit(first.nodes);
    queue.dispatch(maintenanceDispatch);
    expect(Object.keys(queue.state().claims)).toHaveLength(3);
    const assignment = queue.assignments().find(entry => entry.claims[0].work.alerts.length === CLUSTER_SIZE);
    const selection = selectAssignedCluster({ assignment, pulls: [pull(200, { title: "Refactor", files: ["pkg/web/file-1.go"] })], repository });
    expect(selection).toMatchObject({ claim_handle: assignment.claims[0].handle, cluster_id: clusterId(ai[0]), tool: "AI Scan", ai_scan: true, rule_id: "ai-scan/cwe-79" });
    expect(selection.alerts.map(member => member.number)).toEqual([50, 52, 53, 54]);
    expect(selection.alerts[0]).toEqual({ number: 50, severity: "low", fingerprint: alertFingerprint(ai[0]) });
    expect(selection.covered_alerts).toEqual([{ number: 51, pull_numbers: [200] }]);
    expect(() => selectAssignedCluster({ assignment: { ...assignment, claims: [...assignment.claims, ...assignment.claims] }, pulls: [], repository })).toThrow(/exactly one original Claim/);
    const malformed = { ...assignment, claims: [{ ...assignment.claims[0], work: { ...assignment.claims[0].work, alerts: [] } }] };
    expect(() => selectAssignedCluster({ assignment: malformed, pulls: [], repository })).toThrow(/malformed/);
  });

  it("lists every open pull request with renamed paths and fails closed on incomplete coverage", async () => {
    const pulls = [
      { number: 100, title: "Unrelated PR", body: null },
      { number: 101, title: "Rename", body: "Moves code" },
    ];
    const github = fakeGithub({ pulls, files: { 100: [{ filename: "unrelated.go" }], 101: [{ filename: "another.go" }, { filename: "renamed.go", previous_filename: "example.go" }] } });
    const inventory = await listOpenPullFiles(github, { owner: "owner", repo: "repo" });
    expect(inventory).toEqual([
      { number: 100, title: "Unrelated PR", body: "", files: ["unrelated.go"] },
      { number: 101, title: "Rename", body: "Moves code", files: ["another.go", "example.go", "renamed.go"] },
    ]);
    expect(github.calls).toEqual([
      { owner: "owner", repo: "repo", state: "open", per_page: 100 },
      { owner: "owner", repo: "repo", pull_number: 100, per_page: 100 },
      { owner: "owner", repo: "repo", pull_number: 101, per_page: 100 },
    ]);
    const covered = plan([alert(42, { path: "example.go" }), alert(43, { path: "unrelated.go" }), alert(44, { path: "other.go" })], { pulls: inventory });
    expect(covered.covered).toEqual([
      { number: 42, pull_numbers: [101] },
      { number: 43, pull_numbers: [100] },
    ]);
    expect(clusters(covered)).toEqual([[44]]);
    for (const files of [new Error("API unavailable"), [{ status: "modified" }], Array.from({ length: 3000 }, (_, index) => ({ filename: `file-${index}.go` }))]) {
      await expect(listOpenPullFiles(fakeGithub({ pulls: [pulls[1]], files: { 101: files } }), { owner: "owner", repo: "repo" })).rejects.toThrow(/API unavailable|pull request #101/);
    }
  });

  it("rejects malformed alerts, pull requests, queue Work, unverified repository identity, and an empty schedule", () => {
    expect(() => plan([{ ...alert(7), number: "7" }])).toThrow(/malformed/);
    expect(() => plan([alert(7)], { pulls: [{ number: 1, files: "a.go" }] })).toThrow(/pull request entry is malformed/);
    expect(() => plan([alert(7)], { works: [{ pool: POOL, graph_id: "code-scanning-alert:7", payload: {} }] })).toThrow(/Work is malformed/);
    const truncated = Buffer.from('["AI Scan","ai-scan/cwe-79"]').toString("base64");
    const validId = clusterId(alert(7));
    const validKey = legacyKey(alert(7));
    for (const payload of [
      { cluster_id: "code-scanning-cluster-v1-AAAA" },
      { cluster_key: "not-a-cluster-key" },
      { cluster_key: truncated },
      { cluster_key: validKey.replace(/=*$/, "") },
      { cluster_id: null, cluster_key: validKey },
      { cluster_id: undefined, cluster_key: validKey },
      { cluster_id: validId, cluster_key: "not-a-cluster-key" },
      { cluster_id: validId, cluster_key: validKey },
      { cluster_id: validId, cluster_key: legacyKey(alert(8)) },
    ]) {
      expect(() => plan([alert(7)], { works: [{ pool: POOL, graph_id: "code-scanning-cluster:x", payload: { ...payload, alerts: [] } }] })).toThrow(/Work is malformed/);
    }
    expect(() => plan([])).toThrow(/No schedulable/);
    for (const id of ["0", "007", "github-actions[bot]"]) expect(() => buildCodeScanningPlan({ alerts: [alert(7)], pulls: [], works: [], repository, repositoryId: id })).toThrow(/identity/);
    expect(() => buildCodeScanningPlan({ alerts: [alert(7)], pulls: [], works: [], repository: "not-a-repo", repositoryId })).toThrow(/owner\/name/);
  });

  it("releases only the queued fingerprint's fields for unchanged open alerts and sets closed, deleted or moved alerts aside", async () => {
    const repo = { owner: "owner", repo: "repo" };
    const open = alert(1, { rule: "go/sql-injection", path: "db/q.go", line: 12, message: "x".repeat(400) });
    open.rule = { ...open.rule, name: "SQL injection", description: "Private rule detail", tags: ["external/cwe/cwe-089"] };
    const moved = alert(7, { path: "db/old.go" });
    const alerts = { 1: open, 2: { ...alert(2), state: "dismissed" }, 3: { ...alert(3), state: "fixed" }, 7: alert(7, { path: "db/new.go" }) };
    const github = {
      rest: {
        codeScanning: {
          getAlert: async (/** @type {any} */ { owner, repo: name, alert_number }) => {
            expect({ owner, repo: name }).toEqual(repo);
            if (alert_number === 4) throw Object.assign(new Error("Not Found"), { status: 404 });
            if (alert_number === 5) throw Object.assign(new Error("secret upstream detail"), { status: 503 });
            return { data: alerts[alert_number] };
          },
        },
      },
    };
    const member = (/** @type {number} */ number) => ({ number, severity: "high", fingerprint: alertFingerprint(number === 7 ? moved : (alerts[number] ?? alert(number))) });
    const selection = { claim_handle: "h1", cluster_id: "c", tool: "CodeQL", ai_scan: false, rule_id: "go/sql-injection", alerts: [1, 2, 3, 4, 7].map(member), covered_alerts: [{ number: 6, pull_numbers: [9] }] };
    const described = await describeSelectedAlerts(github, repo, selection);
    expect(described).toMatchObject({ claim_handle: "h1", covered_alerts: [{ number: 6, pull_numbers: [9] }] });
    expect(described.closed_alerts).toEqual([
      { number: 2, state: "dismissed" },
      { number: 3, state: "fixed" },
      { number: 4, state: "missing" },
      { number: 7, state: "changed" },
    ]);
    expect(described.alerts).toEqual([{ ...member(1), rule_id: "go/sql-injection", location: { path: "db/q.go", start_line: 12 }, message: "x".repeat(256) }]);
    expect(JSON.stringify(described)).not.toContain("Private rule detail");
    // Fails closed; github-script logs the thrown error, so it must not carry the upstream one.
    const failure = await describeSelectedAlerts(github, repo, { ...selection, alerts: [member(5)] }).catch(error => error);
    expect(failure.message).toBe("Code scanning alert #5 could not be read (HTTP 503)");
    expect(inspect(failure)).not.toContain("secret upstream detail");
  });
});
