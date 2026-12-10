import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";

const require = createRequire(import.meta.url);
const outputId = expect.stringMatching(/^so_[A-Za-z0-9_-]{12}$/);
const root = fs.mkdtempSync(path.join(process.cwd(), ".safe-output-routing-parity-"));
// Redirect the manager's fixed artifact destinations without changing runtime defaults.
const constants = require("./constants.cjs");
const originalConstants = { ...constants };
for (const [key, value] of Object.entries(constants)) {
  if (typeof value === "string" && value.startsWith("/tmp/gh-aw/")) constants[key] = path.join(root, value.slice("/tmp/gh-aw/".length));
}
const redact = require("./redact_secrets.cjs");
const originalGatewayPaths = [...redact.MCP_GATEWAY_CONFIG_PATHS];
redact.MCP_GATEWAY_CONFIG_PATHS.splice(0, redact.MCP_GATEWAY_CONFIG_PATHS.length, path.join(root, "missing-gateway.json"));
const scope = require("./work_queue_claim_scope.cjs");
const manager = require("./safe_output_handler_manager.cjs");
const { processSafeOutput } = require("./safe_output_processor.cjs");
const { createHandlers } = require("./safe_outputs_handlers.cjs");
const { createAppendFunction } = require("./safe_outputs_append.cjs");
const manifest = require("./safe_output_manifest.cjs");
const { main: actionFactory } = require("./safe_output_action_handler.cjs");
const { withClaimEffectClients } = require("./work_queue_effect_client.cjs");
const { createRestEffectHandler } = require("./work_queue_rest_adapter.cjs");
const { createGraphqlEffectHandler } = require("./work_queue_graphql_adapter.cjs");
const { workerPolicy, workerQueue } = require("./work_queue_worker.test_helpers.cjs");

const processorConfig = { itemType: "noop", configKey: "noop", displayName: "Noop", itemTypeName: "noop", supportsIssue: true, envVars: {} };
const preview = { title: "Preview", description: "Preview", renderItem: item => item.message };
const authorize = request => ({ authorized: true, claim_handle: request.claim_handle });
let oldEnv;
let oldGlobals;

function assignment(count = 1) {
  return { dispatch_id: "dispatch", claims: Array.from({ length: count }, (_, index) => ({ handle: `h${index + 1}`, claim_id: `c${index + 1}`, work_id: `w${index + 1}`, work: {}, result_refs: [] })) };
}

/** A valid singleton of another Dispatch that reuses the local handle `h1`. */
function otherDispatch() {
  return { dispatch_id: "dispatch-2", claims: [{ handle: "h1", claim_id: "c2", work_id: "w2", work: {}, result_refs: [] }] };
}

function writeOutput(items) {
  process.env.GH_AW_AGENT_OUTPUT = path.join(root, "agent-output.json");
  fs.writeFileSync(process.env.GH_AW_AGENT_OUTPUT, JSON.stringify({ items }));
}

function activate(count, items, options = {}) {
  const value = assignment(count);
  for (const member of value.claims) Object.assign(member.work, options.work);
  process.env.GH_AW_WORK_QUEUE_ENABLED = "true";
  process.env.GH_AW_WORK_QUEUE_ROLE = "worker";
  process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(root, "snapshot.json");
  fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, JSON.stringify({ version: 5, sha: "head", transactionLog: "", origin: { role: "worker", repository: "owner/repo" }, worker: value, role: "worker" }));
  global.context = { repo: { owner: "owner", repo: "repo" }, runId: 42, runAttempt: 1, payload: { inputs: { work_queue_assignment: JSON.stringify({ version: 5, dispatch_id: value.dispatch_id }) } } };
  writeOutput(items(value.claims));
  return { assignment: value };
}

function managerOptions(overrides = {}) {
  return { authorize: vi.fn(authorize), ...overrides };
}

beforeEach(() => {
  oldEnv = { ...process.env };
  oldGlobals = Object.fromEntries(["core", "context", "github", "getOctokit", "exec"].map(key => [key, Object.getOwnPropertyDescriptor(global, key)]));
  for (const key of Object.keys(process.env)) if (key.startsWith("GH_AW_")) delete process.env[key];
  process.env.RUNNER_TEMP = root;
  process.env.GITHUB_WORKSPACE = root;
  process.env.GITHUB_REPOSITORY = "owner/repo";
  process.env.GITHUB_REPOSITORY_ID = "1036865607";
  process.env.GITHUB_RUN_ID = "42";
  process.env.GITHUB_RUN_ATTEMPT = "1";
  process.env.GITHUB_JOB = "safe_outputs";
  process.env.GH_AW_JOB_CHECK_RUN_ID = "789";
  process.env.GH_AW_WORKFLOW_ID = "parity-test";
  process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ noop: {} });
  global.core = Object.fromEntries(["info", "debug", "warning", "error", "notice", "setOutput", "setFailed"].map(key => [key, vi.fn()]));
  global.core.summary = { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue(undefined) };
  global.context = { repo: { owner: "owner", repo: "repo" }, payload: { issue: { number: 42 } }, eventName: "issues", runId: "42" };
  global.github = { rest: { rateLimit: { get: vi.fn(async () => ({ data: { resources: { core: { remaining: 5000, limit: 5000 } } } })) } } };
  global.getOctokit = vi.fn(() => global.github);
});

afterEach(() => {
  for (const key of Object.keys(process.env)) if (!Object.hasOwn(oldEnv, key)) delete process.env[key];
  Object.assign(process.env, oldEnv);
  for (const [key, descriptor] of Object.entries(oldGlobals)) {
    if (descriptor) Object.defineProperty(global, key, descriptor);
    else delete global[key];
  }
  vi.restoreAllMocks();
});

afterAll(() => {
  Object.assign(constants, originalConstants);
  redact.MCP_GATEWAY_CONFIG_PATHS.splice(0, redact.MCP_GATEWAY_CONFIG_PATHS.length, ...originalGatewayPaths);
  fs.rmSync(root, { recursive: true, force: true });
});

describe("disabled safe-output behavioral parity", () => {
  it.each([undefined, "false"].flatMap(enabled => [undefined, "worker", "dispatcher", "observer", "invalid"].map(role => [enabled, role])))(
    "preserves action inputs, append payloads and API calls with enabled=%s and stray role=%s",
    async (enabled, role) => {
      if (enabled !== undefined) process.env.GH_AW_WORK_QUEUE_ENABLED = enabled;
      if (role !== undefined) process.env.GH_AW_WORK_QUEUE_ROLE = role;
      process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(root, "not-a-snapshot");
      global.context.payload.inputs = { work_queue_assignment: "malformed stray assignment" };
      const message = { type: "custom", claim_handle: null, claim_id: "user-input", work_id: "user-work", _claimScopeError: "ordinary input", body: "Body" };
      const outputFile = path.join(root, "ordinary.jsonl");
      fs.writeFileSync(outputFile, "");
      createAppendFunction(outputFile)(message);
      expect(JSON.parse(fs.readFileSync(outputFile, "utf8"))).toEqual(message);
      const action = await actionFactory({ action_name: "custom" });
      const result = await manager.processMessages(new Map([["custom", action]]), [message]);
      expect(result.success).toBe(true);
      expect(JSON.parse(result.results[0].result.payload)).toEqual({ claim_handle: null, claim_id: "user-input", work_id: "user-work", _claimScopeError: "ordinary input", body: "Body" });
      const client = global.github;
      client.rest.issues = { create: vi.fn(async args => ({ data: { number: 10, ...args } })) };
      const apiHandler = vi.fn(async input => {
        await global.github.rest.issues.create({ owner: "owner", repo: "repo", title: input.body });
        return { success: true };
      });
      expect((await manager.processMessages(new Map([["custom", apiHandler]]), [message])).success).toBe(true);
      expect(global.github).toBe(client);
      expect(client.rest.issues.create).toHaveBeenCalledWith({ owner: "owner", repo: "repo", title: "Body" });
      expect(global.getOctokit).not.toHaveBeenCalled();
      for (const type of ["work_queue_submit", "work_queue_dispatch_next", "work_queue_claim_finish"]) expect(scope.normalizeRuntimeMessage({ type })).toEqual({ type });
    }
  );

  it("keeps legacy processor selection, staged preview, missing messages and ordinary budgets", async () => {
    const message = { type: "noop", message: "Nothing to do", _claimScopeError: "user-defined optional field" };
    writeOutput([message]);
    expect((await processSafeOutput(processorConfig, preview, {})).item).toEqual(message);
    expect((await processSafeOutput({ ...processorConfig, findMultiple: true }, preview, {})).items).toEqual([message]);
    process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";
    expect((await processSafeOutput(processorConfig, preview, {})).reason).toBe("Staged mode - preview generated");
    expect(global.core.summary.write).toHaveBeenCalled();
    delete process.env.GH_AW_SAFE_OUTPUTS_STAGED;
    const result = await manager.processMessages(new Map(), [message]);
    expect(result.missings.noopMessages).toEqual([{ message: "Nothing to do" }]);
    expect(result.results[0]).toMatchObject({ delegated: true, reason: "Handled by standalone step" });
    const append = vi.fn();
    const handlers = createHandlers({ debug() {} }, append, { add_comment: { max: 1 } });
    handlers.defaultHandler("add_comment")({ body: "First" });
    expect(() => handlers.defaultHandler("add_comment")({ body: "Second" })).toThrow(/limit reached/);
    expect(append).toHaveBeenCalledTimes(1);
  });

  it("runs the real manager and issue handler with legacy authenticated-client and result/manifest semantics", async () => {
    process.env.GH_AW_WORK_QUEUE_ENABLED = "false";
    process.env.GH_AW_WORK_QUEUE_ROLE = "worker";
    const create = vi.fn(async args => ({ data: { number: 19, id: 190, html_url: "https://github.com/owner/repo/issues/19", ...args } }));
    global.github.rest.issues = { create };
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: { max: 1, footer: false, "github-token": "configured-test-token" } });
    writeOutput([{ type: "create_issue", title: "Ordinary issue", body: "Body", claim_handle: "arbitrary", _claimScopeError: "ordinary field" }]);
    expect(await manager.main()).toMatchObject({ success: true });
    expect(global.getOctokit).toHaveBeenCalledWith("configured-test-token");
    expect(create).toHaveBeenCalledTimes(1);
    expect(create.mock.calls[0][0]).toMatchObject({ owner: "owner", repo: "repo", title: "Ordinary issue" });
    expect(create.mock.calls[0][0].body).toContain("Body\n\nRelated to #42");
    expect(create.mock.calls[0][0].body).toContain("<!-- gh-aw-execution:");
    const entry = JSON.parse(fs.readFileSync(constants.MANIFEST_FILE_PATH, "utf8").trim());
    expect(entry).toMatchObject({ type: "create_issue", number: 19, repo: "owner/repo" });
    expect(entry).not.toHaveProperty("claim_handle");
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it("preserves the direct ledger_append MCP response rather than returning a handler factory", () => {
    const append = vi.fn();
    const handlers = createHandlers({ debug() {} }, append, {
      ledger_append: {
        ledgers: [
          { name: "history", type: "log" },
          { name: "knowledge", type: "notes" },
        ],
      },
    });
    const result = handlers.ledgerAgentAppendHandler({ ledger: "history", operation: "append", value: "Entry" });
    const response = JSON.parse(result.content[0].text);
    expect(response).toEqual({ result: "success", output_id: outputId });
    expect(handlers.ledgerAgentAppendHandler({ ledger: "knowledge", operation: "note", note: "Use dedicated notes tools" }).isError).toBe(true);
    expect(append).toHaveBeenCalledExactlyOnceWith({ type: "ledger_append", ledger: "history", operation: "append", value: "Entry", output_id: response.output_id });
  });
});

describe("real immutable Claim routing", () => {
  it("applies a completed Claim's effects through the real authorizer and records them for the finish step", async () => {
    const queue = workerQueue();
    process.env.GH_AW_WORK_QUEUE_ENABLED = "true";
    process.env.GH_AW_WORK_QUEUE_ROLE = "worker";
    process.env.GH_AW_WORK_QUEUE_POLICY = JSON.stringify(workerPolicy());
    process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(root, "bound-snapshot.json");
    process.env.GH_AW_WORK_QUEUE_FINISH_INTENT = path.join(root, "bound-finish.jsonl");
    process.env.GH_AW_WORK_QUEUE_EFFECTS = path.join(root, "bound-effects.jsonl");
    fs.rmSync(process.env.GH_AW_WORK_QUEUE_EFFECTS, { force: true });
    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, JSON.stringify({ version: 5, sha: "head", transactionLog: "", origin: { role: "worker", repository: "owner/repo" }, role: "worker", worker: queue.assignment }));
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: { max: 1, footer: false } });
    global.context = { ...queue.context, eventName: "workflow_dispatch" };
    global.github.rest.repos = { get: vi.fn(async () => ({ data: { full_name: "owner/repo", id: 7 } })) };
    global.github.rest.issues = { create: vi.fn(async args => ({ data: { ...args, id: 19, number: 19, html_url: "https://github.com/owner/repo/issues/19" } })) };
    writeOutput([{ type: "create_issue", title: "Scoped", body: "Body" }]);

    let result = await manager.main({ queueClient: queue.githubClient });
    expect(result.settlements[0]).toMatchObject({ success: true, suppressed: true, state: "failed" });
    expect(global.github.rest.issues.create).not.toHaveBeenCalled();

    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_FINISH_INTENT, `${JSON.stringify({ version: 5, claim_handle: "h1", outcome: "completed" })}\n`);
    result = await manager.main({ queueClient: queue.githubClient });
    expect(result.settlements[0], JSON.stringify(global.core.setFailed.mock.calls)).toMatchObject({ claim_handle: "h1", success: true });
    expect(global.github.rest.issues.create).toHaveBeenCalledTimes(1);
    const lines = fs
      .readFileSync(process.env.GH_AW_WORK_QUEUE_EFFECTS, "utf8")
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
    expect(lines).toEqual([{ claim_handle: "h1", kind: "create_issue", resource: { repository: "owner/repo", number: 19, id: "19" } }]);
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it.each([
    ["detection did not run", {}, true],
    ["detection passed", { GH_AW_RUN_DETECTION: "true", GH_AW_DETECTION_CONCLUSION: "success" }, true],
    ["detection warned", { GH_AW_RUN_DETECTION: "true", GH_AW_DETECTION_CONCLUSION: "warning" }, false],
    ["detection failed", { GH_AW_RUN_DETECTION: "true", GH_AW_DETECTION_CONCLUSION: "failure" }, false],
    ["required detection reported nothing", { GH_AW_RUN_DETECTION: "true" }, false],
  ])("stages a failed Claim's noop message for the finish step only when threat detection cleared it: %s", async (_, detection, staged) => {
    const queue = workerQueue();
    Object.assign(process.env, detection);
    process.env.GH_AW_WORK_QUEUE_ENABLED = "true";
    process.env.GH_AW_WORK_QUEUE_ROLE = "worker";
    process.env.GH_AW_WORK_QUEUE_POLICY = JSON.stringify(workerPolicy());
    process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(root, "noted-snapshot.json");
    process.env.GH_AW_WORK_QUEUE_FINISH_INTENT = path.join(root, "noted-finish.jsonl");
    process.env.GH_AW_WORK_QUEUE_EFFECTS = path.join(root, "noted-effects.jsonl");
    process.env.GH_AW_WORK_QUEUE_FAILURE_NOTES = path.join(root, "failure-notes.jsonl");
    fs.rmSync(process.env.GH_AW_WORK_QUEUE_FINISH_INTENT, { force: true });
    fs.rmSync(process.env.GH_AW_WORK_QUEUE_FAILURE_NOTES, { force: true });
    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, JSON.stringify({ version: 5, sha: "head", transactionLog: "", origin: { role: "worker", repository: "owner/repo" }, role: "worker", worker: queue.assignment }));
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: { max: 1, footer: false } });
    global.context = { ...queue.context, eventName: "workflow_dispatch" };
    global.github.rest.repos = { get: vi.fn(async () => ({ data: { full_name: "owner/repo", id: 7 } })) };
    writeOutput([{ type: "noop", claim_handle: "h1", message: "Alert details were unavailable" }]);

    const result = await manager.main({ queueClient: queue.githubClient });
    expect(result.settlements[0]).toMatchObject({ success: true, suppressed: true, state: "failed" });
    const notes = fs.existsSync(process.env.GH_AW_WORK_QUEUE_FAILURE_NOTES) ? fs.readFileSync(process.env.GH_AW_WORK_QUEUE_FAILURE_NOTES, "utf8") : "";
    expect(notes).toBe(staged ? '{"claim_handle":"h1","message":"Alert details were unavailable"}\n' : "");
  });

  it.each([
    ["worker", { ...workerPolicy(), workers: ["other"] }],
    ["pool", { ...workerPolicy(), pools: { reports: workerPolicy().pools.default } }],
  ])("denies a completed Claim's effects with E004 once its %s leaves the live policy", async (_, policy) => {
    const queue = workerQueue();
    process.env.GH_AW_WORK_QUEUE_ENABLED = "true";
    process.env.GH_AW_WORK_QUEUE_ROLE = "worker";
    process.env.GH_AW_WORK_QUEUE_POLICY = JSON.stringify(policy);
    process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(root, "removed-snapshot.json");
    process.env.GH_AW_WORK_QUEUE_FINISH_INTENT = path.join(root, "removed-finish.jsonl");
    process.env.GH_AW_WORK_QUEUE_EFFECTS = path.join(root, "removed-effects.jsonl");
    fs.rmSync(process.env.GH_AW_WORK_QUEUE_EFFECTS, { force: true });
    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, JSON.stringify({ version: 5, sha: "head", transactionLog: "", origin: { role: "worker", repository: "owner/repo" }, role: "worker", worker: queue.assignment }));
    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_FINISH_INTENT, `${JSON.stringify({ version: 5, claim_handle: "h1", outcome: "completed" })}\n`);
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: { max: 1, footer: false } });
    global.context = { ...queue.context, eventName: "workflow_dispatch" };
    global.github.rest.repos = { get: vi.fn(async () => ({ data: { full_name: "owner/repo", id: 7 } })) };
    global.github.rest.issues = { create: vi.fn() };
    writeOutput([{ type: "create_issue", title: "Scoped", body: "Body" }]);

    const result = await manager.main({ queueClient: queue.githubClient });
    expect(global.github.rest.issues.create).not.toHaveBeenCalled();
    expect(fs.existsSync(process.env.GH_AW_WORK_QUEUE_EFFECTS) ? fs.readFileSync(process.env.GH_AW_WORK_QUEUE_EFFECTS, "utf8") : "").toBe("");
    expect(global.core.setFailed).toHaveBeenCalled();
    // authorizeWorkerClaim's E004 denial (work_queue_effect_scope_denied) settles the Claim unsuccessfully.
    expect(result.settlements).toEqual([{ claim_handle: "h1", success: false, error: "work_queue_effect_scope_denied" }]);
  });

  it("allows only noop safe outputs for a genuinely absent dispatcher queue", () => {
    process.env.GH_AW_WORK_QUEUE_ENABLED = "true";
    process.env.GH_AW_WORK_QUEUE_ROLE = "dispatcher";
    process.env.GH_AW_WORK_QUEUE_SNAPSHOT = path.join(root, "absent-dispatcher-snapshot.json");
    const snapshot = { version: 5, sha: null, transactionLog: "", origin: { role: "dispatcher", repository: "owner/repo" }, worker: null, role: "dispatcher" };
    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, JSON.stringify(snapshot));
    const outputFile = path.join(root, "absent-dispatcher-output.jsonl");
    fs.writeFileSync(outputFile, "");
    const append = createAppendFunction(outputFile);

    append({ type: "noop", message: "Queue branch does not exist" });
    expect(fs.readFileSync(outputFile, "utf8").trim()).toBe(JSON.stringify({ type: "noop", message: "Queue branch does not exist" }));
    for (const type of ["create_issue", "work_queue_submit", "work_queue_dispatch_next", "work_queue_claim_finish", "dispatch_workflow"]) {
      expect(() => append({ type })).toThrow(/unassigned dispatcher/);
    }
    fs.writeFileSync(process.env.GH_AW_WORK_QUEUE_SNAPSHOT, JSON.stringify({ ...snapshot, sha: "existing" }));
    expect(() => append({ type: "noop", message: "Existing queue" })).toThrow(/unassigned dispatcher/);
    expect(fs.readFileSync(outputFile, "utf8").trim().split("\n")).toHaveLength(1);
  });

  it("cannot disable an already trusted Claim execution by changing ambient enablement or role", async () => {
    const fixture = activate(1, () => []);
    const handle = fixture.assignment.claims[0].handle;
    const denied = vi.fn(request => ({ authorized: false, claim_handle: request.claim_handle }));
    const append = vi.fn();
    await scope.withClaimExecution({ assignment: fixture.assignment, claim_handle: handle, authorize: denied }, async () => {
      const handlers = createHandlers({ debug: vi.fn() }, append, { ledger_append: { max: 2, ledgers: [{ name: "cache", type: "map" }] } });
      const put = handlers.ledgerBuiltinHandler("map", "put");
      for (const [enabled, role] of [
        ["false", "invalid"],
        ["true", "observer"],
      ]) {
        process.env.GH_AW_WORK_QUEUE_ENABLED = enabled;
        process.env.GH_AW_WORK_QUEUE_ROLE = role;
        if (enabled === "false") expect(scope.readClaimScopeContext()).toBeNull();
        expect(scope.currentClaimHandle()).toBe(handle);
        await expect(scope.assertClaimAuthorized({ type: "noop" })).rejects.toThrow(/not authorized/);
        for (const otherHandle of ["h2", "foreign"]) {
          expect(() => scope.normalizeRuntimeMessage({ type: "noop", claim_handle: otherHandle })).toThrow(/foreign|escape/);
          expect(() => put({ claim_handle: otherHandle, key: "foreign", value: "rejected" })).toThrow(/foreign|escape/);
        }
        expect(put({ key: role, value: "selected" }).isError).not.toBe(true);
      }
    });
    expect(denied).toHaveBeenCalledTimes(2);
    expect(append).toHaveBeenCalledTimes(2);
    expect(append.mock.calls.every(([entry]) => entry.claim_handle === handle)).toBe(true);
    expect(global.getOctokit).not.toHaveBeenCalled();
  });

  it.each([false, true])("runs the manager's single Claim pass (explicit handle: %s)", async explicit => {
    const fixture = activate(1, members => [
      { type: "noop", message: "first", ...(explicit ? { claim_handle: members[0].handle } : {}) },
      { type: "noop", message: "second" },
    ]);
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ noop: { max: 2 } });
    const options = managerOptions();
    const result = await manager.main(options);
    expect(result.rejected).toEqual([]);
    expect(result.settlements).toEqual([expect.objectContaining({ claim_handle: fixture.assignment.claims[0].handle, success: true })]);
    expect(JSON.parse(global.core.setOutput.mock.calls.find(([key]) => key === "claim_results")[1])).toEqual({ settlements: result.settlements });
    expect(global.core.setFailed).not.toHaveBeenCalled();
    expect(global.getOctokit).not.toHaveBeenCalled();
  });

  it("rejects a two-member snapshot before any handler, credential, authorization or artifact write", async () => {
    activate(2, members => members.map(member => ({ type: "create_issue", title: member.handle, body: "Body", claim_handle: member.handle })));
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: { max: 2, footer: false, "github-token": "private-test-token" } });
    process.env.GH_AW_WORK_QUEUE_EFFECTS = path.join(root, "grouped-effects.jsonl");
    fs.rmSync(process.env.GH_AW_WORK_QUEUE_EFFECTS, { force: true });
    const createIssue = require("./create_issue.cjs");
    const createIssueFactory = vi.spyOn(createIssue, "main");
    const manifestRoot = path.dirname(constants.MANIFEST_FILE_PATH);
    const before = fs.existsSync(manifestRoot) ? fs.readdirSync(manifestRoot) : [];
    const options = managerOptions();
    await expect(manager.main(options)).rejects.toThrow(/exactly one open Claim/);
    expect(createIssueFactory).not.toHaveBeenCalled();
    expect(options.authorize).not.toHaveBeenCalled();
    expect(global.getOctokit).not.toHaveBeenCalled();
    expect(global.core.setOutput).not.toHaveBeenCalled();
    expect(fs.existsSync(process.env.GH_AW_WORK_QUEUE_EFFECTS)).toBe(false);
    expect(fs.existsSync(manifestRoot) ? fs.readdirSync(manifestRoot) : []).toEqual(before);
  });

  it("binds an accepted message to its original record index and the complete batch digest after rejecting a foreign one", async () => {
    const items = [
      { type: "create_issue", title: "Foreign", body: "Body", claim_handle: "h2" },
      { type: "create_issue", title: "Scoped", body: "Body" },
    ];
    activate(1, () => items);
    Object.assign(process.env, {
      GITHUB_WORKFLOW_REF: "owner/repo/.github/workflows/test.yml@refs/heads/main",
      GITHUB_WORKFLOW_SHA: "a".repeat(40),
      GH_AW_AUTHORIZATION_WORKFLOW_HASH: "b".repeat(64),
      GH_AW_SAFE_OUTPUTS_STAGED: "false",
      GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG: JSON.stringify({ create_issue: { max: 1, footer: false, authorization: { endpoint: "https://authority.example/authorize", audience: "safe-outputs", source: "local" } } }),
    });
    global.github.rest.issues = { create: vi.fn() };
    const protocol = require("./safe_output_authorization.cjs");
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    vi.spyOn(protocol, "recordAuthorizationOutcome").mockReturnValue({ evidenceRecorded: true });
    vi.spyOn(protocol, "authorizePreparedInvocation").mockImplementation(async () => {
      throw new protocol.SafeOutputAuthorizationError("denied", { state: "denied", reason_code: "denied" });
    });
    const result = await manager.main(managerOptions());
    expect(result.rejected).toEqual([expect.objectContaining({ type: "create_issue", claim_handle: "h2", errorCode: "claim_scope_invalid" })]);
    expect(prepare).toHaveBeenCalledTimes(1);
    // The digest covers the complete loaded batch, including the rejected record that precedes it.
    const loaded = require("./load_agent_output.cjs").loadAgentOutput({ partitioning: true }).items;
    expect(loaded).toHaveLength(2);
    expect(prepare.mock.calls[0][0]).toMatchObject({ batchDigest: protocol.canonicalDigest(loaded), recordIndex: 1 });
    expect(prepare.mock.calls[0][0].batchDigest).not.toBe(protocol.canonicalDigest([loaded[1]]));
    expect(global.github.rest.issues.create).not.toHaveBeenCalled();
    expect(global.core.setFailed).toHaveBeenCalledWith("1 safe-output message(s) have invalid Claim scope");
  });

  it("refuses an undeclared output type before loading or running its handler", async () => {
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: {} });
    const createIssue = require("./create_issue.cjs");
    const createIssueHandler = vi.fn();
    const createIssueFactory = vi.spyOn(createIssue, "main").mockResolvedValue(createIssueHandler);
    activate(1, () => [{ type: "create_issue", title: "Undeclared", body: "Must not be created" }], { work: { effect_contract: { version: 1, outputs: [{ type: "noop", min: 0, max: 1 }] } } });
    const options = managerOptions();

    const result = await manager.main(options);

    expect(createIssueFactory).not.toHaveBeenCalled();
    expect(createIssueHandler).not.toHaveBeenCalled();
    expect(options.authorize).not.toHaveBeenCalled();
    expect(result.settlements[0]).toMatchObject({ success: false, error: expect.stringMatching(/Undeclared output type\(s\).*create_issue/) });
    expect(global.core.setFailed).toHaveBeenCalledWith("The Claim-scoped safe-output pass failed");
  });

  it("redacts every persisted Claim diagnostic before JSON encoding and keeps files private", async () => {
    const original = assignment(1);
    const handle = original.claims[0].handle;
    const base = path.join(root, "privacy");
    const secret = 'private"\\credential\nsecond-line';
    const token = "ghp_" + "q".repeat(36);
    const temporaryIds = { aw_example: { repo: `owner/${secret}`, number: 19 }, [secret]: { value: token } };
    process.env.GH_AW_SECRET_NAMES = "CLAIM_PRIVACY";
    process.env.SECRET_CLAIM_PRIVACY = secret;
    await scope.withClaimExecution({ assignment: original, claim_handle: handle, authorize }, async () => {
      manifest.createManifestLogger(path.join(base, "safe-output-items.jsonl"))({
        type: "create_issue",
        repo: "owner/repo",
        metadata: { [secret]: [secret, token] },
      });
      manifest.writeTemporaryIdMapFile(temporaryIds, path.join(base, "temporary-id-map.json"));
      manifest.writeSafeOutputErrorReport({ message: secret, failures: [{ type: "create_issue", error: `${secret} ${token}` }] }, path.join(base, "safe-output-errors.json"));
    });
    const directory = scope.claimArtifactPath(base, handle, original);
    const assertPrivate = value => {
      if (typeof value === "string") {
        expect(value).not.toContain(secret);
        expect(value).not.toContain(token);
      } else if (Array.isArray(value)) value.forEach(assertPrivate);
      else if (value && typeof value === "object") {
        for (const [key, nested] of Object.entries(value)) {
          assertPrivate(key);
          assertPrivate(nested);
        }
      }
    };
    expect(fs.statSync(directory).mode & 0o777).toBe(0o700);
    for (const file of ["safe-output-items.jsonl", "temporary-id-map.json", "safe-output-errors.json"]) {
      const filename = path.join(directory, file);
      assertPrivate(JSON.parse(fs.readFileSync(filename, "utf8")));
      expect(fs.statSync(filename).mode & 0o777).toBe(0o600);
      expect(fs.existsSync(path.join(base, file))).toBe(false);
    }
    expect(fs.existsSync(scope.claimArtifactPath(base, handle, otherDispatch()))).toBe(false);
    expect(temporaryIds.aw_example.repo).toBe(`owner/${secret}`);
    expect(temporaryIds[secret].value).toBe(token);
  });

  it.each(["symbolic link", "dangling symbolic link", "hard link"])("rejects redirected Claim diagnostic files (%s)", async kind => {
    const original = assignment(1);
    const handle = original.claims[0].handle;
    const base = path.join(root, `redirected-${kind}`);
    const directory = scope.claimArtifactPath(base, handle, original);
    const outside = path.join(root, "unrelated.txt");
    const missing = path.join(root, "must-not-be-created.txt");
    const filename = path.join(directory, "temporary-id-map.json");
    fs.mkdirSync(directory, { recursive: true });
    fs.writeFileSync(outside, "unchanged", { mode: 0o644 });
    if (kind === "hard link") fs.linkSync(outside, filename);
    else fs.symlinkSync(kind === "symbolic link" ? outside : missing, filename);
    await scope.withClaimExecution({ assignment: original, claim_handle: handle, authorize }, async () => {
      expect(() => manifest.writeTemporaryIdMapFile({ aw_example: { repo: "owner/repo", number: 19 } }, path.join(base, "temporary-id-map.json"))).toThrow();
    });
    expect(fs.readFileSync(outside, "utf8")).toBe("unchanged");
    expect(fs.statSync(outside).mode & 0o777).toBe(0o644);
    expect(fs.existsSync(missing)).toBe(false);
  });

  it("does not persist or log raw Claim records when redaction fails", async () => {
    const original = assignment(1);
    const handle = original.claims[0].handle;
    const base = path.join(root, "failed-redaction");
    const metadata = { secret: "opaque-must-not-leak" };
    metadata.self = metadata;
    await scope.withClaimExecution({ assignment: original, claim_handle: handle, authorize }, async () => {
      const logger = manifest.createManifestLogger(path.join(base, "safe-output-items.jsonl"));
      expect(() => logger({ type: "create_issue", metadata })).toThrow("Failed to redact Claim manifest entry");
      expect(() => manifest.writeTemporaryIdMapFile(metadata, path.join(base, "temporary-id-map.json"))).toThrow("Failed to safely export Claim temporary ID map");
    });
    const directory = scope.claimArtifactPath(base, handle, original);
    expect(fs.readFileSync(path.join(directory, "safe-output-items.jsonl"), "utf8")).toBe("");
    expect(fs.existsSync(path.join(directory, "temporary-id-map.json"))).toBe(false);
    expect(core.warning.mock.calls.flat().join("\n")).not.toContain(metadata.secret);
  });

  it("rejects malformed, foreign and conflicting selectors while the Claim's valid output proceeds", async () => {
    const fixture = activate(1, members => [
      { type: "noop", message: "malformed", claim_handle: null },
      { type: "noop", message: "foreign", claim_handle: "foreign" },
      { type: "noop", message: "conflicting handle", claim_handle: "h2" },
      { type: "noop", message: "conflict", claim_handle: members[0].handle, claim_id: "c2" },
      { type: "noop", message: "valid omitted selector" },
    ]);
    const result = await manager.main(managerOptions());
    expect(result.rejected).toHaveLength(4);
    expect(result.settlements).toEqual([expect.objectContaining({ claim_handle: fixture.assignment.claims[0].handle, success: true })]);
    expect(global.core.setOutput).toHaveBeenCalledWith("claim_scope_errors", JSON.stringify(result.rejected));
    expect(global.core.setFailed).toHaveBeenCalledWith("4 safe-output message(s) have invalid Claim scope");
  });

  it.each([
    ["cancelled", true],
    ["completed", true],
    ["failed", true],
    ["unbound", false],
  ])("does not provision credentials or handlers for a %s Claim", async (state, suppressed) => {
    activate(1, members => members.map(member => ({ type: "noop", message: member.handle })));
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ noop: { "github-token": "private-test-token" } });
    const options = managerOptions({
      authorize: vi.fn(request => ({ claim_handle: request.claim_handle, authorized: false, state, ...(suppressed ? { suppressed } : {}) })),
    });
    const result = await manager.main(options);
    expect(result.settlements).toEqual([expect.objectContaining({ claim_handle: "h1", success: suppressed, ...(suppressed ? { suppressed: true, state } : {}) })]);
    expect(global.getOctokit).not.toHaveBeenCalled();
    expect(options.authorize).toHaveBeenCalledTimes(1);
    expect(global.core.setFailed).toHaveBeenCalledTimes(suppressed ? 0 : 1);
  });

  it("keeps a staged Claim read-only and authorizes its preview before finish", async () => {
    activate(1, members => members.map(member => ({ type: "noop", message: member.handle })));
    process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = "invalid configuration must not be loaded";
    const options = managerOptions();
    const result = await manager.main(options);
    expect(result.settlements).toEqual([expect.objectContaining({ success: true, messages: [{ type: "noop", message: "h1", claim_handle: "h1" }] })]);
    expect(options.authorize.mock.calls.every(([request]) => request.requireCompletion === false)).toBe(true);
    expect(global.getOctokit).not.toHaveBeenCalled();
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it("scopes MCP limits and review state, including run_id on the actual approve_workflow_run tool", () => {
    activate(1, () => []);
    const append = vi.fn();
    const handlers = createHandlers({ debug() {} }, append, { approve_workflow_run: { max: 1 } });
    const approve = handlers.defaultHandler("approve_workflow_run");
    expect(() => approve({ claim_handle: "h2", run_id: "99" })).toThrow(/foreign/);
    approve({ run_id: "99" });
    expect(() => approve({ claim_handle: "h1", run_id: "100" })).toThrow(/limit reached/);
    expect(append.mock.calls.map(([entry]) => entry)).toEqual([{ type: "approve_workflow_run", claim_handle: "h1", run_id: "99", output_id: outputId }]);
    expect(() => handlers.defaultHandler("noop")({ claim_handle: "h1", run_id: "99" })).toThrow(/trusted authority/);
    expect(() => handlers.submitPullRequestReviewHandler({ claim_handle: "h1" })).toThrow(/contentless review/);
    handlers.createPullRequestReviewCommentHandler({ claim_handle: "h1", body: "Claim review", path: "file.js", line: 1 });
    handlers.submitPullRequestReviewHandler({ claim_handle: "h1" });
    expect(() => handlers.submitPullRequestReviewHandler({ claim_handle: "h1" })).toThrow(/contentless review/);
  });

  it("gives direct ledger_append and built-in ledger tools the Claim's handle and shared limits", () => {
    activate(1, () => []);
    const append = vi.fn();
    const handlers = createHandlers({ debug() {} }, append, {
      ledger_append: {
        max: 1,
        ledgers: [
          { name: "history", type: "log" },
          { name: "cache", type: "map" },
        ],
      },
    });
    expect(() => handlers.ledgerAgentAppendHandler({ claim_handle: "h2", ledger: "history", operation: "append", value: "foreign" })).toThrow(/foreign/);
    expect(handlers.ledgerAgentAppendHandler({ ledger: "history", operation: "append", value: "h1" }).isError).not.toBe(true);
    expect(() => handlers.ledgerAgentAppendHandler({ claim_handle: "h1", ledger: "history", operation: "append", value: "again" })).toThrow(/limit reached/);
    expect(() => handlers.ledgerBuiltinHandler("map", "put")({ ledger: "cache", key: "key", value: "value" })).toThrow(/limit reached/);
    expect(append.mock.calls.map(([entry]) => entry.claim_handle)).toEqual(["h1"]);
  });

  it("normalizes singleton MCP append scope and strips queue fields only from scoped action inputs", async () => {
    activate(1, () => []);
    const output = path.join(root, "singleton.jsonl");
    fs.writeFileSync(output, "");
    const handlers = createHandlers({ debug() {} }, createAppendFunction(output));
    handlers.defaultHandler("approve_workflow_run")({ run_id: "99" });
    const message = JSON.parse(fs.readFileSync(output, "utf8"));
    expect(message).toMatchObject({ type: "approve_workflow_run", run_id: "99" });
    createAppendFunction(output)({ type: "approve-workflow-run", run_id: "100" });
    const dashed = JSON.parse(fs.readFileSync(output, "utf8").trim().split("\n")[1]);
    expect(dashed).toMatchObject({ type: "approve_workflow_run", claim_handle: message.claim_handle, run_id: "100" });
    const original = scope.readClaimScopeContext().assignment;
    await scope.withClaimExecution({ assignment: original, claim_handle: original.claims[0].handle, authorize }, async () => {
      const action = await actionFactory({ action_name: "scoped" });
      const result = await action({ ...message, claim_id: original.claims[0].claim_id, work_id: original.claims[0].work_id, title: "Scoped" }, {});
      expect(JSON.parse(result.payload)).toEqual({ run_id: "99", title: "Scoped" });
    });
  });

  it("keeps processor previews pre-Completion but authorizes ordinary processing and rejects invalid scope", async () => {
    const checks = vi.fn(authorize);
    const original = activate(1, () => [{ type: "noop", message: "Preview" }]).assignment;
    const handle = original.claims[0].handle;
    await scope.withClaimExecution({ assignment: original, claim_handle: handle, authorize: checks }, async () => {
      expect((await processSafeOutput(processorConfig, preview, { target: "42" })).item.claim_handle).toBe(handle);
      expect(checks.mock.calls[0][0].requireCompletion).toBe(true);
      process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";
      expect((await processSafeOutput(processorConfig, preview, {})).reason).toBe("Staged mode - preview generated");
      expect(checks.mock.calls[1][0].requireCompletion).toBe(false);
      writeOutput([{ type: "noop", message: "Foreign", claim_handle: "h2" }]);
      expect((await processSafeOutput(processorConfig, preview, {})).success).toBe(false);
      expect(checks).toHaveBeenCalledTimes(2);
    });
  });

  it("rejects retained handler factories from a different dispatch even when their local handle is identical", async () => {
    const original = assignment();
    let handlers;
    await scope.withClaimExecution({ assignment: original, claim_handle: "h1", authorize }, async () => {
      handlers = await manager.loadHandlers({ noop: { max: 1 } }, undefined, []);
    });
    const other = structuredClone(original);
    other.dispatch_id = "another-dispatch";
    other.claims[0].claim_id = "another-claim";
    await scope.withClaimExecution({ assignment: other, claim_handle: "h1", authorize }, async () => {
      const result = await manager.processMessages(handlers, [{ type: "noop", message: "Not the factory's Claim" }]);
      expect(result.results[0]).toMatchObject({ success: false });
      expect(result.results[0].error).toMatch(/original immutable Claim identity/);
    });
  });

  it("does not construct replaced builtin clients before prepared adapter authorization, while retaining disabled loading", async () => {
    const config = {
      create_issue: { max: 1, "github-token": "prepared-test-token" },
      claim_adapters: { create_issue: { mode: "prepared", "effect-type": "create_issue", "target-repo": "owner/repo", "field-map": { title: "title" } } },
    };
    const ordinary = await manager.loadHandlers(config, undefined, []);
    expect(ordinary.has("create_issue")).toBe(true);
    expect(global.getOctokit).toHaveBeenCalledWith("prepared-test-token");
    global.getOctokit.mockClear();
    const original = activate(1, () => []).assignment;
    const denied = vi.fn(request => ({ authorized: false, claim_handle: request.claim_handle }));
    await scope.withClaimExecution({ assignment: original, claim_handle: original.claims[0].handle, authorize: denied }, async () => {
      const handlers = await manager.loadHandlers(config, undefined, []);
      expect(handlers.has("create_issue")).toBe(true);
      expect(global.getOctokit).not.toHaveBeenCalled();
      await expect(handlers.get("create_issue")({ type: "create_issue", title: "Rejected" })).rejects.toThrow(/not authorized/);
      expect(global.getOctokit).not.toHaveBeenCalled();
    });
  });

  it("rejects ordinary builtin/action factories borrowed by a later Claim before exporting payloads or using raw clients", async () => {
    const create = vi.fn(async args => ({ data: { ...args, id: 19, number: 19, html_url: "https://github.com/owner/repo/issues/19" } }));
    global.github.rest.issues = { create };
    const handlers = await manager.loadHandlers({ create_issue: { footer: false } }, undefined, []);
    const action = await actionFactory({ action_name: "ordinary" });
    const original = activate(1, () => []).assignment;
    await scope.withClaimExecution({ assignment: original, claim_handle: original.claims[0].handle, authorize }, async () => {
      const result = await manager.processMessages(handlers, [{ type: "create_issue", title: "Borrowed", body: "Body" }]);
      expect(result.results[0]).toMatchObject({ success: false });
      expect(result.results[0].error).toMatch(/factory context/);
      expect(create).not.toHaveBeenCalled();
      await expect(action({ type: "ordinary", title: "Borrowed" }, {})).rejects.toThrow(/original Claim factory/);
      expect(global.core.setOutput).not.toHaveBeenCalledWith("action_ordinary_payload", expect.anything());
    });
  });

  it("isolates real handler budgets, API effect receipts, temporary IDs and errors across Dispatches sharing a handle", async () => {
    const originals = [assignment(1), otherDispatch()];
    global.github.rest.repos = { get: vi.fn(async () => ({ data: { full_name: "owner/repo", id: 7 } })) };
    global.github.rest.issues = { create: vi.fn(async args => ({ data: { ...args, id: 19, number: 19, html_url: "https://github.com/owner/repo/issues/19" } })) };
    const source = global.github;
    const effects = [[], []];
    const results = [];
    for (const [index, original] of originals.entries()) {
      results.push(
        await scope.withClaimExecution({ assignment: original, claim_handle: "h1", authorize, effects: effects[index] }, () =>
          withClaimEffectClients({ claim_handle: "h1", authorize, authorizeGithub: source }, async () => {
            const handlers = await manager.loadHandlers({ create_issue: { max: 1, footer: false } }, undefined, []);
            return manager.processMessages(handlers, [
              { type: "create_issue", title: "Scoped", body: "Body", temporary_id: "aw_shared", claim_handle: "h1" },
              { type: "create_issue", title: "Over budget", body: "Body", claim_handle: "h1" },
            ]);
          })
        )
      );
    }
    expect(source.rest.issues.create).toHaveBeenCalledTimes(2);
    expect(results.every(result => result.results[0].success && !result.results[1].success)).toBe(true);
    expect(results.map(result => result.temporaryIdMap.aw_shared.number)).toEqual([19, 19]);
    expect(effects.map(entries => entries.length)).toEqual([1, 1]);
    expect(effects.map(entries => [entries[0].dispatch_id, entries[0].claim_id, entries[0].claim_handle])).toEqual([
      ["dispatch", "c1", "h1"],
      ["dispatch-2", "c2", "h1"],
    ]);
    expect(global.github).toBe(source);
  });

  it("fails the Claim's pass on a native API failure while independently valid outputs of the same Claim run", async () => {
    const fixture = activate(1, () => ["First", "Second"].map(title => ({ type: "create_issue", title, body: "Body" })), {
      work: { effect_contract: { version: 1, outputs: [{ type: "create_issue", min: 1, max: 2 }] } },
    });
    process.env.GH_AW_SAFE_OUTPUTS_HANDLER_CONFIG = JSON.stringify({ create_issue: { max: 2, footer: false } });
    global.github.rest.repos = { get: vi.fn(async () => ({ data: { full_name: "owner/repo", id: 7 } })) };
    global.github.rest.issues = {
      create: vi.fn(async args => {
        if (args.title === "First") throw Object.assign(new Error("First output API failure"), { status: 422 });
        return { data: { ...args, id: 19, number: 19, html_url: "https://github.com/owner/repo/issues/19" } };
      }),
    };
    const create = global.github.rest.issues.create;
    const result = await manager.main(managerOptions());
    expect(create).toHaveBeenCalledTimes(2);
    expect(result.settlements).toEqual([expect.objectContaining({ claim_handle: fixture.assignment.claims[0].handle, success: false })]);
    expect(global.core.setFailed).toHaveBeenCalledWith("The Claim-scoped safe-output pass failed");
  });

  it("never allows manifest filename spelling or retained logger state to escape its original Claim", async () => {
    const original = assignment(1);
    const filename = path.join(root, "ordinary", "claims", "items.jsonl");
    let logger;
    await scope.withClaimExecution({ assignment: original, claim_handle: "h1" }, () => {
      manifest.ensureManifestExists(filename);
      expect(fs.existsSync(filename)).toBe(false);
      const destination = path.join(scope.claimArtifactPath(path.dirname(filename), "h1"), "items.jsonl");
      expect(fs.existsSync(destination)).toBe(true);
      logger = manifest.createManifestLogger(filename);
      logger({ type: "create_issue", number: 1 });
      expect(JSON.parse(fs.readFileSync(destination, "utf8")).claim_handle).toBe("h1");
    });
    // Another Dispatch's Claim reuses `h1`; the logger stays bound to its full original identity.
    await scope.withClaimExecution({ assignment: otherDispatch(), claim_handle: "h1" }, () => {
      expect(() => logger({ type: "create_issue", number: 2 })).toThrow(/original immutable Claim identity/);
    });
  });
});

describe("native adapter input boundaries", () => {
  const restAdapter = {
    "target-repo": "owner/repo",
    "field-map": { title: "title" },
    request: { method: "POST", route: "/repos/{owner}/{repo}/issues", permission: "issues" },
    verifier: { route: "/repos/{owner}/{repo}/issues/{receipt_id}", fields: { title: "title" }, "resource-kind": "issue", "number-field": "number" },
  };

  it("rejects missing REST inputs, oversized payloads and foreign repositories before native reads/writes", async () => {
    const source = { request: vi.fn(async () => ({ data: { id: 1 } })) };
    await scope.withClaimExecution({ assignment: assignment(), claim_handle: "h1", authorize }, async () => {
      const handler = createRestEffectHandler(restAdapter, source);
      await expect(handler({ type: "custom" })).rejects.toThrow(/missing a declared input field/);
      await expect(handler({ type: "custom", title: "x".repeat(1024 * 1024 + 1) })).rejects.toThrow(/byte ceiling/);
      await expect(handler({ type: "custom", title: "Title", repo: "foreign/repo" })).rejects.toThrow(/conflicts/);
      expect(source.request).not.toHaveBeenCalled();
      expect((await handler({ type: "custom", title: "Title" })).success).toBe(true);
      expect(source.request).toHaveBeenCalledWith("POST /repos/owner/repo/issues", { title: "Title" });
    });
  });

  it("preserves REST and GraphQL staged behavior without touching client credentials", async () => {
    process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";
    const source = { request: vi.fn(), graphql: vi.fn() };
    const graphqlAdapter = {
      "target-repo": "owner/repo",
      "field-map": { title: "title" },
      graphql: {
        mutation: "createIssue",
        "input-type": "CreateIssueInput",
        "response-field": "issue",
        "resource-type": "Issue",
        "resource-kind": "issue",
        "repository-field": "repository.nameWithOwner",
        "repository-input": "repositoryId",
        permission: "issues",
        fields: { title: "title" },
      },
    };
    const checks = vi.fn(authorize);
    await scope.withClaimExecution({ assignment: assignment(), claim_handle: "h1", authorize: checks }, async () => {
      for (const factory of [createRestEffectHandler, createGraphqlEffectHandler]) {
        expect(await factory(factory === createRestEffectHandler ? restAdapter : graphqlAdapter, source)({ type: "custom", title: "Title" })).toMatchObject({ success: true, staged: true, claim_handle: "h1" });
      }
    });
    expect(checks.mock.calls.every(([request]) => request.requireCompletion === false)).toBe(true);
    expect(source.request).not.toHaveBeenCalled();
    expect(source.graphql).not.toHaveBeenCalled();
  });
});

describe("tool schema gating", () => {
  it.each([undefined, false, true])("injects the optional immutable selector only for work_queue_scoped=%s", scoped => {
    const source = path.join(root, "tools-source.json");
    const config = path.join(root, "tools-config.json");
    const meta = path.join(root, "tools-meta.json");
    const output = path.join(root, "tools.json");
    const builtin = { name: "noop", description: "Noop", inputSchema: { type: "object", additionalProperties: false, properties: { message: { type: "string" } }, required: ["message"] } };
    const dynamic = { name: "custom", description: "Custom", inputSchema: { type: "object", additionalProperties: false, properties: { title: { type: "string" } }, required: ["title"] } };
    fs.writeFileSync(source, JSON.stringify([builtin]));
    fs.writeFileSync(config, JSON.stringify({ noop: {} }));
    fs.writeFileSync(meta, JSON.stringify({ dynamic_tools: [dynamic], ...(scoped === undefined ? {} : { work_queue_scoped: scoped }) }));
    execFileSync(process.execPath, [path.join(import.meta.dirname, "generate_safe_outputs_tools.cjs")], {
      env: { ...process.env, GH_AW_SAFE_OUTPUTS_TOOLS_SOURCE_PATH: source, GH_AW_SAFE_OUTPUTS_CONFIG_PATH: config, GH_AW_SAFE_OUTPUTS_TOOLS_META_PATH: meta, GH_AW_SAFE_OUTPUTS_TOOLS_PATH: output },
      stdio: "pipe",
    });
    const tools = JSON.parse(fs.readFileSync(output, "utf8"));
    for (const tool of tools) {
      expect(Object.hasOwn(tool.inputSchema.properties, "claim_handle")).toBe(scoped === true);
      expect(tool.inputSchema.required).not.toContain("claim_handle");
      expect(tool.inputSchema.additionalProperties).toBe(false);
    }
  });

  it("preserves a legacy custom claim_handle input but refuses to overwrite it in queue schemas", async () => {
    const source = path.join(root, "reserved-source.json");
    const config = path.join(root, "reserved-config.json");
    const meta = path.join(root, "reserved-meta.json");
    const output = path.join(root, "reserved-tools.json");
    fs.writeFileSync(source, "[]");
    fs.writeFileSync(config, "{}");
    const dynamic = { name: "custom", inputSchema: { type: "object", properties: { claim_handle: { type: "integer" } } } };
    const env = { ...process.env, GH_AW_SAFE_OUTPUTS_TOOLS_SOURCE_PATH: source, GH_AW_SAFE_OUTPUTS_CONFIG_PATH: config, GH_AW_SAFE_OUTPUTS_TOOLS_META_PATH: meta, GH_AW_SAFE_OUTPUTS_TOOLS_PATH: output };
    const run = () => execFileSync(process.execPath, [path.join(import.meta.dirname, "generate_safe_outputs_tools.cjs")], { env, stdio: "pipe" });
    fs.writeFileSync(meta, JSON.stringify({ dynamic_tools: [dynamic] }));
    run();
    expect(JSON.parse(fs.readFileSync(output, "utf8"))[0].inputSchema.properties.claim_handle).toEqual({ type: "integer" });
    fs.writeFileSync(meta, JSON.stringify({ work_queue_scoped: true, dynamic_tools: [dynamic] }));
    Object.assign(process.env, env);
    await expect(require("./generate_safe_outputs_tools.cjs").main()).rejects.toThrow(/claim_handle is reserved/);
  });
});
