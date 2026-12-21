// @ts-check
import { describe, it, expect } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const control = require("./work_queue_control.cjs");
const { queueError, plainError, utf8Compare } = require("./work_queue_codec.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");
const { runScenarioStep, SCENARIO_ENTRIES } = require("./work_queue_scenario.test_helpers.cjs");
const { createFakeGitHub } = require("./work_queue_fake_github.test_helpers.cjs");

const SCENARIOS = path.resolve(path.dirname(require.resolve("./work_queue_step.cjs")), "../../../specs/work-queue/fixtures/scenarios");
/** @param {string} name */
const scenarioFixture = name => JSON.parse(fs.readFileSync(path.join(SCENARIOS, `${name}.json`), "utf8")).scenario;
/** The dispatcher controls scenario: Work "existing" in pool default, Issue 1 open. */
const DISPATCHER = scenarioFixture("S4");
/** The worker controls scenario: run 100 holds the bound open Claim of its parent Work. */
const WORKER = scenarioFixture("S4worker");
const CONTROL_CONFIG = JSON.parse(DISPATCHER.steps[0].env.GH_AW_WORK_QUEUE_CONTROL_CONFIG);
const DISPATCH_NEXT = { intent_id: "intent:next", kind: "dispatch_next", parameters: { max_claims: 1, max_dispatches: 1, pool: "default" } };
const ISSUE_ONE = { host: "github.com", kind: "issue", number: "1", repository: "owner/repo" };

/**
 * The staged intents file of intents (version 6).
 * @param {...Record<string, any>} intents
 */
function intentsFile(...intents) {
  return { "intents.jsonl": intents.map(intent => JSON.stringify({ version: 6, ...intent })).join("\n") };
}

/**
 * Runs run(runtime) (default: the controls step) as a step of scenario against its claims-free fake; env entries set to
 * undefined are removed from the scenario step's environment.
 * @param {{scenario?: any, env?: Record<string, string | undefined>, files?: Record<string, string>, data?: Record<string, any>, policy?: unknown, run?: (runtime: any) => Promise<unknown>}} [options]
 */
async function controlStep({ scenario = DISPATCHER, env = {}, files = {}, data = scenario.github ?? {}, policy = scenario.policy, run } = {}) {
  const base = scenario.steps[0];
  const fake = createFakeGitHub({ data, ledger: scenario.ledger, scope: "control" });
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-wq-control-")));
  /** @type {{value?: any, error?: any, warnings: string[]}} */
  const outcome = { warnings: [] };
  const requireAssignment = (base.args ?? []).includes("--require-assignment");
  SCENARIO_ENTRIES.control_test = async (/** @type {any} */ _step, /** @type {any} */ scope) => {
    try {
      outcome.value = await (run ?? (runtime => control.runControlsStep(runtime, { requireAssignment })))(scope.runtime());
    } catch (error) {
      outcome.error = error;
    }
    outcome.warnings = scope.core.records.warning;
  };
  try {
    const stepEnv = Object.fromEntries(Object.entries({ ...base.env, ...env }).filter(([, value]) => value !== undefined));
    const report = JSON.parse(await runScenarioStep(fake, { entry: "control_test", env: stepEnv, event: base.event, files, now: 90000 }, { dir, policy }));
    const requests = report.outputs.work_queue_requests;
    const lines = report.ledger
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    return {
      ...outcome,
      receipts: requests ? JSON.parse(requests).receipts : undefined,
      writes: report.api_writes.map((/** @type {any} */ write) => `${write.method} ${write.route}`),
      commits: lines.slice(scenario.ledger.trim().split("\n").length),
    };
  } finally {
    delete SCENARIO_ENTRIES.control_test;
    fs.rmSync(dir, { recursive: true, force: true });
  }
}

/**
 * Golden lines of compute over every JSON case text.
 * @param {string} family
 * @param {string[]} texts
 * @param {(input: any) => unknown} compute
 */
function expectCases(family, texts, compute) {
  const lines = texts.map(text => oracleResult(() => compute(JSON.parse(text))).replaceAll("DEBUG=workqueue:*", "DEBUG=work-queue:*"));
  expectGolden(family, "cases", lines, texts);
}

/**
 * The error of a REST call as work_queue_runtime.cjs rest raises it.
 * @param {number} status
 * @param {string} message
 * @param {Record<string, string>} [headers]
 */
function httpFailure(status, message, headers = {}) {
  return Object.assign(new Error(`GitHub API GET /x failed with HTTP ${status}: ${message}`), { status, headers, data: { message } });
}

describe("work_queue_control goldens", () => {
  it("controlResult", () => {
    const cases = [
      `{"receipts":[],"remaining":1}`,
      `{"receipts":[{"intent_id":"i1","request_id":"r1","commit_id":"c1","status":"committed"}],"remaining":0}`,
      `{"receipts":[{"status":"blocked","reason":"work_queue_dispatcher_intents_missing"}],"remaining":1}`,
      `{"receipts":[{"intent_id":"i1","status":"blocked","reason":"work_queue_pending_limit"},{"intent_id":"i2","status":"blocked","reason":"queue_control_authority_or_publication_failed"}],"remaining":2}`,
      `{"receipts":[{"intent_id":"i3","request_id":"r3","status":"committed","dispatches":2,"launches":[{"dispatch_id":"d1","state":"started"},{"dispatch_id":"d2","state":"launch_failed","reason":"http_5xx"}]}],"remaining":0}`,
      `{"receipts":[{"request_id":"r4","status":"committed","dispatches":0,"launches":[]},{"intent_id":"i5","status":"blocked","reason":"staged_queue_intents_invalid"}],"remaining":4}`,
    ];
    expectCases("controlResult", cases, input => control.newControlResult(input.receipts, input.remaining));
  });

  it("queueControlErrorCode", () => {
    /** @type {Array<[string, unknown]>} */
    const cases = [
      ["boom", plainError("boom")],
      ["work_missing", plainError("work_missing")],
      ["transport", new Error("GitHub API GET /x failed before a response")],
      ["graphql rate limited", Object.assign(new Error("GraphQL request failed: x"), { errors: [{ type: "NOT_FOUND" }, { type: "RATE_LIMITED" }] })],
      ["graphql forbidden", Object.assign(new Error("GraphQL request failed: x"), { errors: [{ type: "FORBIDDEN" }] })],
    ];
    for (const code of [...Object.keys(control.CONTROL_ERROR_EXPLANATIONS).sort(utf8Compare), "git_transport_failed"]) {
      cases.push([code, queueError(code, "x")]);
    }
    for (const status of [400, 401, 403, 404, 408, 409, 422, 429, 500, 502, 599, 600]) {
      cases.push([`HTTP ${status}`, httpFailure(status, "x")]);
    }
    for (const headers of [{ "x-ratelimit-remaining": "0" }, { "x-ratelimit-remaining": "00" }, { "x-ratelimit-remaining": "5" }, { "retry-after": "30" }, { "retry-after": "soon" }]) {
      cases.push([JSON.stringify(headers), httpFailure(403, "", headers)]);
    }
    for (const message of ["API rate limit exceeded for installation", "You have exceeded a secondary rate limit", "You have triggered an abuse detection mechanism", "Resource not accessible by integration"]) {
      cases.push([message, httpFailure(403, message)], [`${message} (exhausted)`, httpFailure(403, message, { "x-ratelimit-remaining": "0" })]);
    }
    for (const message of ["No ref found for: main", 'Unexpected inputs provided: ["x"]', "Workflow does not have 'workflow_dispatch' trigger", "Validation Failed", "No ref found for:".repeat(500)]) {
      cases.push([message.slice(0, 40), httpFailure(422, message)]);
    }
    expectGolden(
      "queueControlErrorCode",
      "cases",
      cases.map(([, error]) => oracleResult(() => control.controlErrorCode(error))),
      cases.map(([label]) => label)
    );
  });

  it("dependencyPredicate", () => {
    const issue = (/** @type {string} */ condition, /** @type {string} */ data) => `{"resource":{"kind":"issue","condition":"${condition}"},"data":${data}}`;
    const pull = (/** @type {string} */ data) => `{"resource":{"kind":"pull_request","condition":"merged"},"data":${data}}`;
    const sha = "a".repeat(40);
    const cases = [
      issue("completed", `{"state":"open"}`),
      issue("completed", `{"state":"closed","state_reason":"completed"}`),
      issue("completed", `{"state":"closed","state_reason":"not_planned"}`),
      issue("closed", `{"state":"closed","state_reason":null}`),
      issue("closed", `{"state":"closed","state_reason":"not_planned"}`),
      issue("completed", `{"state":"closed","state_reason":"duplicate"}`),
      issue("completed", `{"state":"closed"}`),
      issue("completed", `{"state":"locked"}`),
      issue("completed", `{"state":"open","pull_request":null}`),
      pull(`{"merged":true,"merge_commit_sha":"${sha}"}`),
      pull(`{"merged":true,"merge_commit_sha":"${"A".repeat(40)}"}`),
      pull(`{"merged":true}`),
      pull(`{"merged":false,"state":"closed"}`),
      pull(`{"merged":false,"state":"open"}`),
      pull(`{"merged":false,"state":"draft"}`),
      pull(`{"merged":"true","state":"closed"}`),
      pull(`{"state":"open"}`),
    ];
    expectCases("dependencyPredicate", cases, input => control.dependencyPredicate(input.resource, input.data));
  });

  it("dependencyKey", () => {
    const cases = [
      `{"resource":{"kind":"issue","host":"github.com","repository":"Owner/Repo","number":"5","condition":"completed"}}`,
      `{"resource":{"kind":"issue","host":"github.com","repository":"owner/repo","number":5,"condition":"completed"}}`,
      `{"resource":{"kind":"pull_request","host":"github.com","repository":"owner/repo","repository_id":"1","resource_id":"77","number":"9","condition":"merged"}}`,
      `{"resource":{"kind":"issue","host":"github.com","repository_id":12,"resource_id":13,"condition":"approved"}}`,
      `{"resource":{"kind":"issue","host":"github.com","repository_id":"0","resource_id":"13","condition":"approved"}}`,
      `{"resource":{"kind":"issue","repository_id":"1","resource_id":"13","condition":"approved"}}`,
      `{"resource":{"kind":"issue","host":"github.com","repository":"owner/repo","number":"05","condition":"completed"}}`,
      `{"resource":{"kind":"issue","host":"github.com","number":"5","condition":"completed"}}`,
      `{"resource":{"kind":"issue","host":"github.com","repository":null,"number":"5","condition":"completed"}}`,
      `{"resource":{"kind":"issue","host":"github.com","repository":7,"number":"5","condition":"completed"}}`,
      `{"resource":{"kind":"issue","repository":"owner/repo","number":"5","condition":"completed"}}`,
    ];
    expectCases("dependencyKey", cases, input => control.dependencyKey(input.resource));
  });

  it("dependencyScope", () => {
    const scopes = `[{"host":"github.com","repository":"Owner/Repo"},{"host":"github.com","repository":"other/lib"}]`;
    const resource = (/** @type {string} */ fields) => `{"scopes":${scopes},"resource":{${fields}}}`;
    const cases = [
      resource(`"kind":"issue","host":"github.com","repository":"owner/repo","number":"5","condition":"completed"`),
      resource(`"kind":"pull_request","host":"github.com","repository":"OTHER/lib","number":5,"condition":"merged"`),
      resource(`"kind":"issue","host":"github.com","repository":"elsewhere/repo","number":"5","condition":"closed"`),
      resource(`"kind":"issue","host":"ghe.example","repository":"owner/repo","number":"5","condition":"approved"`),
      resource(`"kind":"discussion","host":"github.com","repository":"owner/repo","number":"5","condition":"completed"`),
      resource(`"kind":"issue","host":"GitHub.com","repository":"owner/repo","number":"5","condition":"completed"`),
      resource(`"kind":"issue","host":"github.com","repository":"owner","number":"5","condition":"completed"`),
      resource(`"kind":"issue","host":"github.com","repository":["owner/repo"],"number":"5","condition":"completed"`),
      resource(`"kind":"issue","host":"github.com","repository":"owner/repo","number":"0","condition":"completed"`),
      resource(`"kind":"issue","host":"github.com","repository":"owner/repo","number":"5","condition":"merged"`),
      resource(`"kind":"pull_request","host":"github.com","repository":"owner/repo","number":"5","condition":"completed"`),
      resource(`"kind":"issue","host":7,"repository":"owner/repo","number":"5","condition":"completed"`),
    ];
    expectCases("dependencyScope", cases, input => control.allowedScope(input.scopes, input.resource));
  });

  it("credentialBindings", () => {
    const entries = Array.from({ length: 65 }, (_, index) => `"o/r${index}":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_${index}"`);
    const raws = [
      "",
      "{}",
      "x",
      "[]",
      "null",
      `{${entries.join(",")}}`,
      `{${entries.slice(0, 64).join(",")}}`,
      `{"o/r":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0","other/lib":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_1"}`,
      `{"o/r":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_01"}`,
      `{"o/r":"TOKEN"}`,
      `{"o/r":1}`,
      `{"o":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0"}`,
      `{"O/R":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0","o/r":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_1"}`,
      `{"O/R":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0","o/r":"bad"}`,
    ];
    expectCases(
      "credentialBindings",
      raws.map(raw => JSON.stringify({ raw })),
      input => [...control.dependencyCredentialBindings(input.raw).values()].sort((a, b) => utf8Compare(a.repository, b.repository))
    );
  });

  it("allowedWorkerWorkflows", () => {
    const cases = [
      `{"config":{}}`,
      `{"config":{"workflows":["worker","alpha"],"work_queue_workflows":["worker","alpha","beta"],"workflow_files":{"worker":".lock.yml","alpha":".yml","beta":".lock.yml"}}}`,
      `{"config":{"workflows":["worker"],"work_queue_workflows":["worker"],"workflow_files":{"worker":7}}}`,
      `{"config":{"workflows":"worker","work_queue_workflows":["worker"],"workflow_files":{"worker":".lock.yml"}}}`,
      `{"config":{"workflows":["worker",3],"work_queue_workflows":[3,"worker"],"workflow_files":{"worker":".lock.yml","3":".lock.yml"}}}`,
    ];
    expectCases("allowedWorkerWorkflows", cases, input => [...control.allowedWorkerWorkflows(input.config)].sort(utf8Compare));
  });
});

describe("work_queue_control dependency resolver", () => {
  const repository = { id: 1, full_name: "owner/repo" };
  const issue = { id: 77, number: 5, state: "closed", state_reason: "completed", closed_by: { type: "User", id: 9, login: "maintainer" } };

  /**
   * A resolver over fake API data by route; reads lists every route read.
   * @param {Record<string, any>} data
   * @param {Record<string, string>} [env]
   */
  function resolver(data, env = {}) {
    /** @type {string[]} */
    const reads = [];
    const client = {
      /** @param {{url: string}} request */
      async request({ url }) {
        reads.push(url);
        if (!Object.hasOwn(data, url)) {
          throw Object.assign(new Error("Not Found"), { status: 404, response: { status: 404, data: { message: "Not Found" }, headers: {} } });
        }
        if (typeof data[url] === "number") {
          throw Object.assign(new Error("failed"), { status: data[url], response: { status: data[url], data: { message: "failed" }, headers: {} } });
        }
        return { data: data[url] };
      },
    };
    const runtime = { env: { GITHUB_SERVER_URL: "https://github.com", ...env }, repository: () => ({ owner: "owner", repo: "repo" }), newGitHub: () => client };
    return { resolver: control.newCompilerDependencyResolver(runtime, client), reads };
  }
  const reference = { kind: "issue", host: "github.com", repository: "owner/repo", number: "5", condition: "completed" };

  it("binds a reference and observes it, reading the repository once", async () => {
    const { resolver: resolve, reads } = resolver({ "/repos/owner/repo": repository, "/repos/owner/repo/issues/5": issue, "/repos/owner/repo/issues/6": { ...issue, id: 78, number: 6, state: "open" } });
    const { results } = await control.resolveDependencies(resolve, [reference, { ...reference, number: "6" }], 2, 4);
    const [first, second] = [...results.values()];
    expect(first.binding).toEqual({ kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "77", number: "5" });
    expect(first.observation).toMatchObject({ kind: "Observation", condition: "completed", state: "ready", state_reason: "completed" });
    expect(first.observation.observation_id).toMatch(/^observation:[a-f0-9]{64}$/);
    expect(second.observation).toMatchObject({ state: "waiting", state_reason: "reopened" });
    expect(reads).toEqual(["/repos/owner/repo", "/repos/owner/repo/issues/5", "/repos/owner/repo/issues/6"]);
  });

  it("approves a completed close only by a writer", async () => {
    const approved = { ...reference, condition: "approved" };
    const permission = (/** @type {string} */ level) => ({
      "/repos/owner/repo": repository,
      "/repos/owner/repo/issues/5": issue,
      "/repos/owner/repo/collaborators/maintainer/permission": { permission: level, user: { id: 9, login: "Maintainer" } },
    });
    const write = await control.resolveDependencies(resolver(permission("write")).resolver, [approved], 1, 3);
    expect([...write.results.values()][0].observation).toMatchObject({ state: "ready", approved_by: "9" });
    const read = await control.resolveDependencies(resolver(permission("read")).resolver, [approved], 1, 3);
    expect([...read.results.values()][0].observation).toMatchObject({ state: "failed", state_reason: "completed" });
  });

  it("reports unreadable references by external code without failing", async () => {
    const { resolver: resolve } = resolver({ "/repos/owner/repo": repository });
    const { results } = await control.resolveDependencies(resolve, [reference, { ...reference, repository: "other/lib" }], 2, 1);
    expect([...results.values()].map(result => result.error)).toEqual(["external_read_budget_exhausted", "external_not_allowlisted"]);
    await expect(control.resolveDependencies(resolve, [reference], 0, 1)).rejects.toThrow("external_resolver_budget_invalid");
  });

  it("reads bound repositories with their own token and rejects an unsafe API host", () => {
    const env = { GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS: `{"other/lib":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0"}` };
    const { resolver: resolve } = resolver({}, env);
    expect(resolve.scopes).toEqual([
      { host: "github.com", repository: "other/lib" },
      { host: "github.com", repository: "owner/repo" },
    ]);
    expect(resolve.getClient({ host: "github.com", repository: "other/lib" })).toBeNull();
    expect(resolver({}, { ...env, GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0: "t" }).resolver.getClient({ host: "github.com", repository: "OTHER/lib" })).toMatchObject({ collaborators: false });
    expect(() => resolver({}, { GITHUB_API_URL: "http://api.github.com" })).toThrow("work_queue_dependency_host_invalid");
  });

  it("derives the API host of a GitHub Enterprise server and rejects foreign or unusable credentials", () => {
    expect(() => resolver({}, { GITHUB_SERVER_URL: "https://ghe.example" })).not.toThrow();
    expect(() => resolver({}, { GITHUB_SERVER_URL: "https://ghe.example", GITHUB_API_URL: "https://api.github.com" })).toThrow("work_queue_dependency_host_invalid");
    expect(() => resolver({}, { GITHUB_SERVER_URL: "::" })).toThrow("Invalid URL");
    const { resolver: resolve } = resolver({});
    expect(() => resolve.getClient({ host: "ghe.example", repository: "owner/repo" })).toThrow("external_not_allowlisted");
    const env = { GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS: `{"other/lib":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0"}`, GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0: "a\nb" };
    expect(() => resolver({}, env).resolver.getClient({ host: "github.com", repository: "other/lib" })).toThrow("work_queue_dependency_credentials_invalid");
    const own = resolver({}).resolver;
    expect(own.getClient({ host: "github.com", repository: "owner/repo" })).toBe(own.getClient({ host: "github.com", repository: "OWNER/REPO" }));
  });

  it.each([
    ["an Issue that is a pull request", { ...issue, pull_request: {} }, undefined, { error: "external_resource_type_mismatch" }],
    ["an open Issue", { ...issue, state: "open" }, undefined, { state: "waiting", state_reason: "reopened" }],
    ["a locked Issue", { ...issue, state: "locked" }, undefined, { state: "unknown" }],
    ["a not planned close", { ...issue, state_reason: "not_planned" }, undefined, { state: "failed", state_reason: "not_planned" }],
    ["a close without reason", { ...issue, state_reason: null }, undefined, { state: "unknown" }],
    ["a close without closer", { ...issue, closed_by: null }, undefined, { state: "unknown" }],
    ["a close by a bot", { ...issue, closed_by: { ...issue.closed_by, type: "Bot" } }, undefined, { state: "failed", state_reason: "completed" }],
    ["a closer with a string ID", { ...issue, closed_by: { ...issue.closed_by, id: "9" } }, { permission: "admin", user: { id: "9", login: "maintainer" } }, { state: "ready", state_reason: "completed", approved_by: "9" }],
    ["a closer with ID 0", { ...issue, closed_by: { ...issue.closed_by, id: 0 } }, undefined, { state: "unknown" }],
    ["a closer with a malformed ID", { ...issue, closed_by: { ...issue.closed_by, id: "x9" } }, undefined, { state: "unknown" }],
    ["a closer with an invalid login", { ...issue, closed_by: { ...issue.closed_by, login: "-bad" } }, undefined, { state: "unknown" }],
    ["an unreadable permission", issue, 500, { state: "unknown" }],
    ["a permission of another account", issue, { permission: "admin", user: { id: 8, login: "maintainer" } }, { state: "unknown" }],
    ["a permission of another login", issue, { permission: "admin", user: { id: 9, login: "other" } }, { state: "unknown" }],
    ["a permission without level", issue, { user: { id: 9, login: "maintainer" } }, { state: "unknown" }],
    ["a permission without user", issue, { permission: "admin" }, { state: "unknown" }],
  ])("observes an approval gate on %s", async (_label, data, permission, expected) => {
    const approved = { ...reference, condition: "approved" };
    const { results } = await control.resolveDependencies(
      resolver({ "/repos/owner/repo": repository, "/repos/owner/repo/issues/5": data, ...(permission === undefined ? {} : { "/repos/owner/repo/collaborators/maintainer/permission": permission }) }).resolver,
      [approved],
      1,
      3
    );
    const [result] = [...results.values()];
    expect(result.error ? { error: result.error } : { state: result.observation.state, state_reason: result.observation.state_reason, approved_by: result.observation.approved_by }).toEqual(
      expected.error ? expected : { state_reason: undefined, approved_by: undefined, ...expected }
    );
  });

  it("stops an approval gate at the read budget and refuses approvals without collaborator reads", async () => {
    const approved = { ...reference, condition: "approved" };
    const data = { "/repos/owner/repo": repository, "/repos/owner/repo/issues/5": issue, "/repos/other/lib": { id: 2, full_name: "other/lib" }, "/repos/other/lib/issues/5": issue };
    const exhausted = await control.resolveDependencies(resolver(data).resolver, [approved], 1, 2);
    expect([...exhausted.results.values()][0].error).toBe("external_read_budget_exhausted");
    const env = { GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS: `{"other/lib":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0"}`, GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0: "t" };
    const bound = await control.resolveDependencies(resolver(data, env).resolver, [{ ...approved, repository: "other/lib" }], 1, 3);
    expect([...bound.results.values()][0].observation).toMatchObject({ state: "unknown" });
  });

  it.each([
    ["a missing read credential", { ...reference, repository: "other/lib" }, {}, "external_read_credentials_missing"],
    ["a renamed repository", reference, { "/repos/owner/repo": { id: 1, full_name: "owner/renamed" } }, "external_redirect_not_allowlisted"],
    ["another repository ID", { ...reference, repository_id: "2" }, {}, "external_identity_mismatch"],
    ["another resource ID", { ...reference, resource_id: "78" }, {}, "external_identity_mismatch"],
    ["another number", reference, { "/repos/owner/repo/issues/5": { ...issue, number: 6 } }, "external_identity_mismatch"],
    ["an access denial", reference, { "/repos/owner/repo/issues/5": 403 }, "external_access_denied"],
    ["an authentication failure", reference, { "/repos/owner/repo/issues/5": 401 }, "external_access_denied"],
    ["a rate limit", reference, { "/repos/owner/repo/issues/5": 429 }, "external_rate_limited"],
    ["a server error", reference, { "/repos/owner/repo/issues/5": 502 }, "external_unavailable"],
    ["a missing Issue", reference, { "/repos/owner/repo/issues/5": undefined }, "external_not_found"],
    ["a pull request of another base", { ...reference, kind: "pull_request", condition: "merged" }, { "/repos/owner/repo/pulls/5": { id: 90, number: 5, merged: true, base: { repo: { id: 2 } } } }, "external_resource_type_mismatch"],
    ["a pull request without base", { ...reference, kind: "pull_request", condition: "merged" }, { "/repos/owner/repo/pulls/5": { id: 90, number: 5, merged: true } }, "external_resource_type_mismatch"],
  ])("reports %s by its external code", async (_label, resource, overrides, code) => {
    const env = { GH_AW_WORK_QUEUE_DEPENDENCY_READ_CREDENTIALS: `{"other/lib":"GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_0"}` };
    const data = Object.fromEntries(Object.entries({ "/repos/owner/repo": repository, "/repos/owner/repo/issues/5": issue, ...overrides }).filter(([, value]) => value !== undefined));
    const { results } = await control.resolveDependencies(resolver(data, env).resolver, [resource], 1, 2);
    expect([...results.values()][0].error).toBe(code);
  });

  it("binds a merged pull request of its own base repository", async () => {
    const pull = { ...reference, kind: "pull_request", condition: "merged" };
    const sha = "b".repeat(40);
    const { results } = await control.resolveDependencies(
      resolver({ "/repos/owner/repo": repository, "/repos/owner/repo/pulls/5": { id: 90, number: 5, merged: true, merge_commit_sha: sha, base: { repo: { id: 1 } } } }).resolver,
      [pull],
      1,
      2
    );
    expect([...results.values()][0].observation).toMatchObject({ resource: { kind: "pull_request", repository_id: "1", resource_id: "90", number: "5" }, state: "ready", merged: true, merge_commit: sha });
  });

  it("bounds the references and reads of a resolution", async () => {
    const { resolver: resolve } = resolver({});
    await expect(control.resolveDependencies(resolve, [reference, { ...reference, number: "6" }], 1, 2)).rejects.toThrow("external_resolver_budget_exceeded");
    await expect(control.resolveDependencies(resolve, [reference], 1, 513)).rejects.toThrow("external_resolver_budget_invalid");
  });

  it("classifies a thrown non-Error value by its text", () => {
    expect(control.controlErrorCode("work_missing")).toBe("work_missing");
    expect(control.controlErrorCode("boom")).toBe("queue_control_authority_or_publication_failed");
  });
});

describe("work_queue_control controls step", () => {
  it.each([
    ["an unset control config", { GH_AW_WORK_QUEUE_CONTROL_CONFIG: undefined }, "request_invalid: GH_AW_WORK_QUEUE_CONTROL_CONFIG is not set"],
    ["a control config that is not JSON", { GH_AW_WORK_QUEUE_CONTROL_CONFIG: "{" }, "work queue control configuration is not valid JSON"],
    ["an unusable queue token", { GH_AW_WORK_QUEUE_TOKEN: "a\nb" }, "work_queue_publisher_credential_token_invalid"],
    ["an unusable dispatch token", { GH_AW_WORK_QUEUE_DISPATCH_TOKEN: "a\u0001" }, "work_queue_dispatch_credential_token_invalid"],
    ["a non-string dispatch-workflow token", { GH_AW_WORK_QUEUE_CONTROL_CONFIG: JSON.stringify({ "github-token": 7 }) }, "work_queue_dispatch_credential_token_invalid"],
    ["an invalid server URL", { GITHUB_SERVER_URL: "::" }, "Invalid URL"],
  ])("fails before any intent on %s", async (_label, env, message) => {
    const { error, receipts } = await controlStep({ env, files: intentsFile(DISPATCH_NEXT) });
    expect(error.message).toBe(message);
    expect(receipts).toBeUndefined();
  });

  it("reports a dispatch-workflow token whose client cannot be created", async () => {
    const env = { GH_AW_WORK_QUEUE_CONTROL_CONFIG: JSON.stringify({ "github-token": "token" }) };
    const unavailable = await controlStep({
      env,
      run: runtime =>
        control.runControlsStep({
          ...runtime,
          newGitHub: () => {
            throw new Error("no client");
          },
        }),
    });
    expect(unavailable.error.message).toBe("work_queue_dispatch_credential_client_unavailable");
    const failing = await controlStep({
      env: { GH_AW_WORK_QUEUE_DISPATCH_TOKEN: "token" },
      run: runtime =>
        control.runControlsStep({
          ...runtime,
          github: () => {
            throw new Error("no client");
          },
        }),
    });
    expect(failing.error.message).toBe("no client");
  });

  it.each([
    ["the dispatch token", { GH_AW_WORK_QUEUE_DISPATCH_TOKEN: "dispatch-token" }],
    ["the dispatch-workflow token and target ref", { GH_AW_WORK_QUEUE_CONTROL_CONFIG: JSON.stringify({ ...CONTROL_CONFIG, "github-token": "config-token", "target-ref": "refs/heads/release" }) }],
    ["the default API URL and dispatch budget", { GITHUB_SERVER_URL: "https://github.com", GITHUB_API_URL: "", GH_AW_WORK_QUEUE_DISPATCH_BUDGET: "" }],
  ])("launches the reserved worker with %s", async (_label, env) => {
    const { receipts, writes } = await controlStep({ env, files: intentsFile(DISPATCH_NEXT) });
    expect(receipts).toEqual([expect.objectContaining({ intent_id: "intent:next", status: "committed", dispatches: 1, launches: [expect.objectContaining({ state: "started" })] })]);
    expect(writes).toEqual(["POST /repos/owner/repo/actions/workflows/worker.lock.yml/dispatches"]);
  });

  it.each([
    ["a non-string target ref", { "target-ref": 7, aw_context_workflows: [] }, {}, "transport", []],
    ["a failing launch", {}, { fail: [{ method: "POST", route: "/repos/owner/repo/actions/workflows/worker.lock.yml/dispatches", status: 500 }] }, "http_5xx", ["POST /repos/owner/repo/actions/workflows/worker.lock.yml/dispatches"]],
  ])("returns the Work of %s to the pool", async (_label, config, data, reason, expectedWrites) => {
    const { receipts, writes, commits } = await controlStep({ env: { GH_AW_WORK_QUEUE_CONTROL_CONFIG: JSON.stringify({ ...CONTROL_CONFIG, ...config }) }, data, files: intentsFile(DISPATCH_NEXT) });
    expect(receipts[0].launches).toEqual([expect.objectContaining({ state: "launch_failed", reason })]);
    expect(writes).toEqual(expectedWrites);
    expect(commits.map(commit => commit.request.kind)).toEqual(["dispatch_next", "launch"]);
  });

  it.each([
    ["an unparsable dispatch budget", { GH_AW_WORK_QUEUE_DISPATCH_BUDGET: "x" }, "staged_queue_intents_invalid"],
    ["a dispatch budget above its bound", { GH_AW_WORK_QUEUE_DISPATCH_BUDGET: "99999" }, "staged_queue_intents_invalid"],
    ["an observer job", { GH_AW_WORK_QUEUE_ROLE: "observer" }, "staged_queue_intents_invalid"],
    ["a dispatcher without allowlisted worker", { GH_AW_WORK_QUEUE_CONTROL_CONFIG: "[]" }, "work_queue_worker_not_allowlisted"],
  ])("blocks the intents of %s", async (_label, env, reason) => {
    const { error, receipts } = await controlStep({ env, files: intentsFile(DISPATCH_NEXT) });
    expect(receipts).toEqual([expect.objectContaining({ status: "blocked", reason })]);
    expect(error.message).toBe(`Work queue controls blocked: ${reason}. Inspect the work_queue_requests output and step summary.`);
  });

  it("blocks a submission without the compiled policy", async () => {
    const { receipts } = await controlStep({ policy: null, files: intentsFile({ intent_id: "intent:submit", kind: "submit", parameters: { nodes: [{ payload: { task: "x" } }] } }) });
    expect(receipts).toEqual([{ intent_id: "intent:submit", status: "blocked", reason: "policy_missing" }]);
  });

  it("previews a staged pass without credentials", async () => {
    const { receipts, writes } = await controlStep({ env: { GH_AW_SAFE_OUTPUTS_STAGED: "true", GH_AW_WORK_QUEUE_TOKEN: "\n" }, files: intentsFile(DISPATCH_NEXT) });
    expect(receipts).toEqual([{ intent_id: "intent:next", status: "committed", dispatches: 0, launches: [] }]);
    expect(writes).toEqual([]);
  });

  it("binds incomplete subject and tracker references before committing", async () => {
    const pulls = { 3: { id: 33, number: 3, merged: true, merge_commit_sha: "b".repeat(40), base: { repo: { id: 1 } } } };
    const nodes = [
      { payload: { task: "issue" }, subject: ISSUE_ONE, tracker: ISSUE_ONE },
      { payload: { task: "pull" }, subject: { ...ISSUE_ONE, kind: "pull_request", number: "3" } },
    ];
    const { receipts, commits } = await controlStep({ data: { ...DISPATCHER.github, pulls }, files: intentsFile({ intent_id: "intent:submit", kind: "submit", parameters: { nodes } }) });
    expect(receipts).toEqual([expect.objectContaining({ intent_id: "intent:submit", status: "committed" })]);
    const works = commits[0].operations;
    expect(works.map((/** @type {any} */ work) => [work.subject?.resource_id, work.tracker?.resource_id])).toEqual(
      expect.arrayContaining([
        ["11", "11"],
        ["33", undefined],
      ])
    );
  });

  it("refreshes the unresolved external edges of eligible Work when dispatching", async () => {
    const submit = { intent_id: "intent:submit", kind: "submit", parameters: { nodes: [{ payload: { task: "ext" }, depends_on: [{ condition: "completed", kind: "issue", resource: ISSUE_ONE }] }] } };
    const { commits } = await controlStep({ files: intentsFile(submit, { ...DISPATCH_NEXT, parameters: { ...DISPATCH_NEXT.parameters, max_claims: 2 } }) });
    const dispatch = commits.find(commit => commit.request.kind === "dispatch_next");
    expect(dispatch.operations[0]).toMatchObject({ kind: "Observation", condition: "completed", resource: { repository_id: "1", resource_id: "11" }, state: "waiting", state_reason: "reopened" });
  });

  it("places a node beside its first blocker", async () => {
    const existing = JSON.parse(DISPATCHER.ledger.trim().split("\n")[0]).operations[0];
    const { commits } = await controlStep({ files: intentsFile({ intent_id: "intent:submit", kind: "submit", parameters: { nodes: [{ payload: { task: "after" }, blocked_by: [existing.work_id] }] } }) });
    expect(commits[0].operations[0]).toMatchObject({ graph_id: existing.graph_id, pool: existing.pool });
  });

  it.each([
    ["non-array nodes", { nodes: {} }, "work_queue_graph_limit"],
    ["a non-object node", { nodes: [1] }, "work_queue_intent_invalid"],
    [
      "a node of another pool",
      {
        nodes: [
          { node_key: "c", payload: { task: "c" }, worker_profile: "worker" },
          { node_key: "d", payload: { task: "d" }, pool: "other" },
        ],
      },
      "graph_invalid",
    ],
  ])("blocks a worker submission with %s", async (_label, parameters, reason) => {
    const policy = { ...WORKER.policy, pools: { ...WORKER.policy.pools, other: { concurrency: 1, max_attempts: 1 } } };
    const { receipts } = await controlStep({ scenario: WORKER, policy, files: intentsFile({ intent_id: "intent:children", kind: "submit", parameters }) });
    expect(receipts).toEqual([{ intent_id: "intent:children", status: "blocked", reason }]);
  });

  it.each([
    ["without the dependency resolver", { nodes: [{ payload: { task: "x" }, tracker: ISSUE_ONE }] }, "external_admission_unverified: external references need the dependency resolver"],
    ["with a non-array depends_on", { nodes: [{ payload: { task: "x" }, depends_on: "x" }] }, "request_invalid: work.depends_on must be an array"],
    ["with a non-object edge", { nodes: [{ payload: { task: "x" }, depends_on: [1] }] }, "request_invalid: work.depends_on entries must be objects"],
  ])("rejects a direct submission %s", async (_label, parameters, message) => {
    const { error } = await controlStep({ run: runtime => control.submitIntent(control.newControlOptions(runtime), { role: "dispatcher" }, "intent:direct", parameters) });
    expect(error.message).toBe(message);
  });

  it("records a refused launch and warns when the launch cannot be recorded", async () => {
    const dispatch = { dispatch_id: "d_unknown", workflow: ".github/workflows/worker.lock.yml" };
    const refused = await controlStep({ run: runtime => control.launchDispatch(control.newControlOptions(runtime), runtime.policy(), dispatch, new Set()) });
    expect(refused.value).toEqual({ dispatch_id: "d_unknown", state: "launch_failed", reason: "not_allowlisted" });
    const unrecorded = await controlStep({
      run: runtime =>
        control.launchDispatch(
          control.newControlOptions({
            ...runtime,
            queue: () => {
              throw queueError("repository_unavailable", "x");
            },
          }),
          runtime.policy(),
          dispatch,
          new Set()
        ),
    });
    expect(unrecorded.warnings).toEqual(["Work queue could not record the launch of d_unknown; maintenance resolves the dispatch."]);
  });
});

describe("work_queue_control dispatch intent", () => {
  it("validates the request before any GitHub access", async () => {
    const runtime = /** @type {any} */ {};
    await expect(control.dispatchIntent(runtime, { message: [], remaining_dispatches: 1 })).rejects.toThrow("request_invalid: message must be an object");
    await expect(control.dispatchIntent(runtime, { message: {} })).rejects.toThrow("request_invalid: remaining_dispatches must be an integer");
  });

  it.each([
    ["an unsupported message type", { message: { ...DISPATCH_NEXT.parameters, type: "x" }, remaining_dispatches: 1 }, "work_queue_intent_invalid: unsupported queue control message"],
    ["a non-boolean staged flag", { message: {}, remaining_dispatches: 1, staged: "yes" }, "request_invalid: invalid rpc request: staged must be a boolean"],
  ])("rejects %s", async (_label, request, message) => {
    const { error } = await controlStep({ run: runtime => control.dispatchIntent(runtime, request) });
    expect(error.message).toBe(message);
  });

  it("launches the claimed Work with the request's config, or previews it when staged", async () => {
    const message = { ...DISPATCH_NEXT.parameters, type: "work_queue_dispatch_next", intent_id: "intent:rpc" };
    const launched = await controlStep({ run: runtime => control.dispatchIntent(runtime, { message, config: CONTROL_CONFIG, remaining_dispatches: 1, staged: null }) });
    expect(launched.value).toMatchObject({ intent_id: "intent:rpc", status: "committed", dispatches: 1, launches: [{ state: "started" }] });
    const staged = await controlStep({ run: runtime => control.dispatchIntent(runtime, { message: DISPATCH_NEXT.parameters, config: CONTROL_CONFIG, remaining_dispatches: 1, staged: true }) });
    expect(staged.value).toEqual({ status: "committed", dispatches: 0, launches: [] });
    expect(staged.writes).toEqual([]);
  });
});
