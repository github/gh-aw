// @ts-check
import { describe, it, expect } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const control = require("./work_queue_control.cjs");
const { queueError, plainError, utf8Compare } = require("./work_queue_codec.cjs");
const { expectGolden, oracleResult } = require("./work_queue_golden.test_helpers.cjs");

/**
 * Golden lines of compute over every JSON case text (Go requireControlOp).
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
});

describe("work_queue_control dispatch intent", () => {
  it("validates the request before any GitHub access", async () => {
    const runtime = /** @type {any} */ {};
    await expect(control.dispatchIntent(runtime, { message: [], remaining_dispatches: 1 })).rejects.toThrow("request_invalid: message must be an object");
    await expect(control.dispatchIntent(runtime, { message: {} })).rejects.toThrow("request_invalid: remaining_dispatches must be an integer");
  });
});
