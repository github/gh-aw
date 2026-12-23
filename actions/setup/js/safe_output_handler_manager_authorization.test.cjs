import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import { createHash } from "node:crypto";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const protocol = require("./safe_output_authorization.cjs");
const nativeModule = require("./create_issue.cjs");
const { loadHandlers, processMessages } = require("./safe_output_handler_manager.cjs");
const { withClaimExecution } = require("./work_queue_client.cjs");
const { computeSafeOutputsStatus } = require("./safe_outputs_status.cjs");
const { currentSafeOutputInvocation, buildSafeOutputExecutions, authorizeSafeOutputInvocation } = require("./safe_output_execution.cjs");
const root = path.resolve(`.manager-authorization-${process.pid}`);
const scriptPath = path.join(root, "gh-aw/actions/protected.cjs");
const requirement = { endpoint: "https://authority.example/authorize", audience: "safe-outputs", source: "local" };

beforeEach(() => {
  vi.stubGlobal("core", { info: vi.fn(), debug: vi.fn(), warning: vi.fn(), error: vi.fn(), setOutput: vi.fn(), setFailed: vi.fn() });
  vi.stubGlobal("github", { rest: {} });
  vi.stubGlobal("context", { repo: { owner: "org", repo: "repo" }, payload: {} });
  for (const [key, value] of Object.entries({
    RUNNER_TEMP: root,
    GITHUB_REPOSITORY_ID: "123",
    GITHUB_WORKFLOW_REF: "org/repo/.github/workflows/test.yml@refs/heads/main",
    GITHUB_WORKFLOW_SHA: "a".repeat(40),
    GH_AW_AUTHORIZATION_WORKFLOW_HASH: "b".repeat(64),
    GITHUB_RUN_ID: "456",
    GITHUB_RUN_ATTEMPT: "1",
    GH_AW_SAFE_OUTPUTS_STAGED: "false",
  }))
    vi.stubEnv(key, value);
  vi.spyOn(protocol, "recordAuthorizationOutcome").mockReturnValue({ evidenceRecorded: true });
  vi.spyOn(protocol, "assertAuthorizationFresh").mockImplementation(({ authorization }) => authorization);
  fs.mkdirSync(path.dirname(scriptPath), { recursive: true });
  fs.writeFileSync(
    scriptPath,
    "global.__authorizationScriptLoads++; exports.main = async () => { global.__authorizationScriptFactories++; return async message => { global.__authorizationScriptCalls++; return {success:true, observed:message}; }; };"
  );
  global.__authorizationScriptLoads = 0;
  global.__authorizationScriptFactories = 0;
  global.__authorizationScriptCalls = 0;
});

afterEach(() => {
  delete require.cache[scriptPath];
  fs.rmSync(root, { recursive: true, force: true });
  delete global.__authorizationScriptLoads;
  delete global.__authorizationScriptFactories;
  delete global.__authorizationScriptCalls;
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

function allow() {
  return vi.spyOn(protocol, "authorizePreparedInvocation").mockImplementation(async ({ invocation }) => ({
    state: "allowed",
    invocation_id: invocation.invocation_id,
    decision_id: "decision-1",
    expires_at: new Date(Date.now() + 30000).toISOString(),
  }));
}

function deny() {
  return vi.spyOn(protocol, "authorizePreparedInvocation").mockImplementation(async () => {
    throw new protocol.SafeOutputAuthorizationError("denied", { state: "denied", reason_code: "denied" });
  });
}

describe("manager prepared authorization boundary", () => {
  function withLinkClaim(callback) {
    const assignment = { dispatch_id: "dispatch-1", claims: [{ handle: "h1", claim_id: "claim-1", work_id: "work-1", work: {}, result_refs: [] }] };
    const authorize = vi.fn(async request => ({ claim_handle: request.claim_handle, authorized: true, state: "open" }));
    return withClaimExecution({ assignment, claim_handle: "h1", authorize }, callback);
  }

  function linkClient() {
    const getIssue = vi.fn(async ({ issue_number }) => ({ data: { number: issue_number, node_id: `I_${issue_number}`, labels: [] } }));
    const graphql = vi
      .fn()
      .mockResolvedValueOnce({ repository: { issue: { parent: null } } })
      .mockResolvedValueOnce({ addSubIssue: {} });
    vi.stubGlobal("github", { rest: { issues: { get: getIssue } }, graphql });
    return { getIssue, graphql };
  }

  it("keeps a Claim link reservation across copied retries but not identical proposals", async () => {
    const { getIssue, graphql } = linkClient();
    const beforeProduction = [];
    const proposal = { type: "link_sub_issue", parent_issue_number: "aw_parent", sub_issue_number: 42, proposalIdentity: "forged" };
    await withLinkClaim(async () => {
      const handlers = await loadHandlers({ link_sub_issue: { max: 1, target: "*" } });
      handlers.set("create_issue", async () => {
        beforeProduction.push(getIssue.mock.calls.length, graphql.mock.calls.length);
        return { success: true, temporaryId: "aw_parent", repo: "org/repo", number: 100 };
      });
      const result = await processMessages(handlers, [proposal, proposal, { type: "create_issue" }]);
      expect(result.results.find(r => r.messageIndex === 0)).toMatchObject({ success: true, deferred: false });
      expect(result.results.find(r => r.messageIndex === 1)).toMatchObject({ success: false, error: "Max count of 1 reached" });
      const nextBatch = await processMessages(handlers, [proposal]);
      expect(nextBatch.results[0]).toMatchObject({ success: false, error: "Max count of 1 reached" });
    });
    expect(beforeProduction).toEqual([0, 0]);
    expect(getIssue.mock.calls).toEqual([[{ owner: "org", repo: "repo", issue_number: 100 }], [{ owner: "org", repo: "repo", issue_number: 42 }]]);
    expect(graphql).toHaveBeenCalledTimes(2);
    expect(graphql).toHaveBeenLastCalledWith(expect.stringContaining("addSubIssue"), { parentId: "I_100", subIssueId: "I_42" });
  });

  it("does not reuse an unresolved reservation in another batch", async () => {
    const { getIssue, graphql } = linkClient();
    const proposal = { type: "link_sub_issue", parent_issue_number: "aw_missing", sub_issue_number: 42 };
    await withLinkClaim(async () => {
      const handlers = await loadHandlers({ link_sub_issue: { max: 1, target: "*" } });
      const first = await processMessages(handlers, [proposal]);
      expect(first.results[0]).toMatchObject({ success: false, deferred: true });
      const second = await processMessages(handlers, [proposal]);
      expect(second.results[0]).toMatchObject({ success: false, error: "Max count of 1 reached" });
    });
    expect(getIssue).not.toHaveBeenCalled();
    expect(graphql).not.toHaveBeenCalled();
  });

  it("counts a failed Claim link against the quota", async () => {
    const { getIssue, graphql } = linkClient();
    await withLinkClaim(async () => {
      const handlers = await loadHandlers({ link_sub_issue: { max: 1, target: "*" } });
      const result = await processMessages(handlers, [
        { type: "link_sub_issue", parent_issue_number: 100, sub_issue_number: 100 },
        { type: "link_sub_issue", parent_issue_number: 100, sub_issue_number: 42 },
      ]);
      expect(result.results[0]).toMatchObject({ success: false, error: "Parent and sub-issue must be different (both resolve to #100)" });
      expect(result.results[1]).toMatchObject({ success: false, error: "Max count of 1 reached" });
    });
    expect(getIssue).not.toHaveBeenCalled();
    expect(graphql).not.toHaveBeenCalled();
  });

  it("requires reconciliation rather than retrying a protected link that defers after authorization", async () => {
    const authority = allow();
    const handler = vi.fn(async () => ({ success: false, deferred: true }));
    vi.spyOn(require("./link_sub_issue.cjs"), "main").mockResolvedValue(handler);
    await withLinkClaim(async () => {
      const handlers = await loadHandlers({ link_sub_issue: { max: 1, target: "*", authorization: requirement } });
      const result = await processMessages(handlers, [{ type: "link_sub_issue", parent_issue_number: 100, sub_issue_number: 42 }]);
      expect(result.results[0]).toMatchObject({ success: false, error: expect.stringContaining("reconcile before retrying") });
    });
    expect(authority).toHaveBeenCalledOnce();
    expect(handler).toHaveBeenCalledOnce();
  });

  it("defers a protected Claim link before handler entry and authorizes its resolved target once", async () => {
    const { getIssue, graphql } = linkClient();
    const authority = allow();
    const beforeProduction = [];
    await withLinkClaim(async () => {
      const handlers = await loadHandlers({ link_sub_issue: { max: 1, target: "*", authorization: requirement } });
      handlers.set("create_issue", async () => {
        beforeProduction.push(authority.mock.calls.length, getIssue.mock.calls.length, graphql.mock.calls.length);
        return { success: true, temporaryId: "aw_parent", repo: "org/repo", number: 100 };
      });
      const result = await processMessages(handlers, [{ type: "link_sub_issue", parent_issue_number: "aw_parent", sub_issue_number: 42 }, { type: "create_issue" }]);
      expect(result.results.find(r => r.messageIndex === 0)).toMatchObject({ success: true, deferred: false, authorization: { state: "allowed" } });
    });
    expect(beforeProduction).toEqual([0, 0, 0]);
    expect(authority).toHaveBeenCalledOnce();
    expect(getIssue.mock.calls).toEqual([[{ owner: "org", repo: "repo", issue_number: 100 }], [{ owner: "org", repo: "repo", issue_number: 42 }]]);
    expect(graphql).toHaveBeenCalledTimes(2);
    expect(graphql).toHaveBeenLastCalledWith(expect.stringContaining("addSubIssue"), { parentId: "I_100", subIssueId: "I_42" });
  });

  it("does not reserve quota for a protected link deferred before handler entry", async () => {
    const { getIssue, graphql } = linkClient();
    const authority = allow();
    await withLinkClaim(async () => {
      const handlers = await loadHandlers({ link_sub_issue: { max: 1, target: "*", authorization: requirement } });
      handlers.set("create_issue", async () => ({ success: true, temporaryId: "aw_parent", repo: "org/repo", number: 100 }));
      const result = await processMessages(handlers, [
        { type: "link_sub_issue", parent_issue_number: "aw_parent", sub_issue_number: 42 },
        { type: "link_sub_issue", parent_issue_number: 100, sub_issue_number: 43 },
        { type: "create_issue" },
      ]);
      expect(result.results.find(r => r.messageIndex === 0)).toMatchObject({ success: false, error: "Max count of 1 reached", authorization: { state: "allowed" } });
      expect(result.results.find(r => r.messageIndex === 1)).toMatchObject({ success: true, authorization: { state: "allowed" } });
    });
    expect(authority).toHaveBeenCalledTimes(2);
    expect(getIssue.mock.calls).toEqual([[{ owner: "org", repo: "repo", issue_number: 100 }], [{ owner: "org", repo: "repo", issue_number: 43 }]]);
    expect(graphql).toHaveBeenCalledTimes(2);
    expect(graphql).toHaveBeenLastCalledWith(expect.stringContaining("addSubIssue"), { parentId: "I_100", subIssueId: "I_43" });
  });

  it.each(["add_labels", "remove_labels", "replace_label"])("binds and rechecks the shared selector for %s", async type => {
    const handlerPath = require.resolve(`./${type}.cjs`);
    const helperPath = require.resolve("./label_target_helpers.cjs");
    const hash = data => createHash("sha256").update(data).digest("hex");
    const expectedDigest = protocol.canonicalDigest([hash(fs.readFileSync(handlerPath)), hash(fs.readFileSync(helperPath))]);
    const factory = vi.spyOn(require(handlerPath), "main").mockResolvedValue(vi.fn());
    const readFile = fs.readFileSync.bind(fs);
    let changed = false;
    vi.spyOn(fs, "readFileSync").mockImplementation((file, ...options) => {
      const contents = readFile(file, ...options);
      return file === helperPath && changed ? Buffer.concat([Buffer.from(contents), Buffer.from("\n// changed")]) : contents;
    });
    const authorize = allow();
    const allowed = authorize.getMockImplementation();
    authorize.mockImplementation(async input => {
      expect(input.invocation.output.implementation_digest).toBe(expectedDigest);
      changed = true;
      return allowed(input);
    });
    const handlers = await loadHandlers({ [type]: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type, item_number: 21 }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(factory).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, error: expect.stringContaining("Safe-output implementation changed after preparation") });
  });

  it("defers an MCP duplicate alias before authorization until its canonical issue is produced", async () => {
    const authorize = allow();
    const producerObservations = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async (message, resolved) => {
      if (message._dropped_duplicate_by_title) {
        expect(message._duplicate_temporary_id).toBe("aw_canonical");
        return { success: true, dropped_duplicate: true, temporaryId: message.temporary_id, ...resolved.aw_canonical };
      }
      return { success: true, temporaryId: message.temporary_id, repo: "org/repo", number: 42 };
    });
    vi.spyOn(require("./create_discussion.cjs"), "main").mockResolvedValue(async () => {
      producerObservations.push(authorize.mock.calls.length);
      return { success: true, temporaryId: "aw_canonical", repo: "org/repo", number: 42 };
    });
    const handlers = await loadHandlers({ create_issue: { authorization: requirement }, create_discussion: {} });
    const result = await processMessages(handlers, [
      { type: "create_issue", title: "Duplicate", temporary_id: "aw_duplicate", _dropped_duplicate_by_title: true, _duplicate_temporary_id: "aw_canonical" },
      { type: "create_discussion", title: "Canonical producer" },
    ]);
    expect(producerObservations).toEqual([0]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(result.results[0]).toMatchObject({ success: true, deferred: false, result: { dropped_duplicate: true, temporaryId: "aw_duplicate", repo: "org/repo", number: 42 } });
    expect(result.temporaryIdMap.aw_duplicate).toEqual({ repo: "org/repo", number: 42, producerType: "create_issue" });
  });

  it("never requests authorization for a permanently unresolved MCP duplicate alias", async () => {
    const authorize = allow();
    const factory = vi.spyOn(nativeModule, "main");
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    const result = await processMessages(handlers, [{ type: "create_issue", title: "Duplicate", temporary_id: "aw_duplicate", _dropped_duplicate_by_title: true, _duplicate_temporary_id: "aw_missing" }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(factory).not.toHaveBeenCalled();
    expect(result.results[0]).toMatchObject({ success: false, deferred: false, error: expect.stringContaining("Canonical issue") });
    expect(computeSafeOutputsStatus(result.results)).toMatchObject({ itemsDeferred: 0, itemsFailed: 1, status: "failure" });
  });

  it("fails an MCP duplicate alias after canonical issue creation fails", async () => {
    const authorize = allow();
    const factory = vi.spyOn(nativeModule, "main").mockResolvedValue(async message => ({
      success: false,
      error: `Creation failed for ${message.title}`,
    }));
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    const result = await processMessages(handlers, [
      { type: "create_issue", title: "Canonical", temporary_id: "aw_canonical" },
      { type: "create_issue", title: "Duplicate", temporary_id: "aw_duplicate", _dropped_duplicate_by_title: true, _duplicate_title: "Canonical", _duplicate_temporary_id: "aw_canonical" },
    ]);

    expect(factory).toHaveBeenCalledOnce();
    expect(authorize).toHaveBeenCalledOnce();
    expect(result.results[1]).toMatchObject({ success: false, deferred: false, error: expect.stringContaining("Canonical issue") });
    expect(computeSafeOutputsStatus(result.results)).toMatchObject({ itemsDeferred: 0, itemsFailed: 2, status: "failure" });
  });

  it.each([
    ["add_labels", "item_number", '"AW_later"'],
    ["replace_label", "pull_number", "#AW_later"],
    ["add_comment", "pr-number", "'aw_later'"],
    ["update_issue", "issue_number", "  AW_later  "],
    ["update_pull_request", "pull_request_number", '"aw_later"'],
    ["close_issue", "issue_number", "#AW_later"],
    ["link_sub_issue", "parent_issue_number", '"AW_later"'],
    ["link_sub_issue", "sub_issue_number", "'aw_later'"],
    ["assign_milestone", "issue_number", "  AW_later  "],
    ["assign_to_agent", "issue_number", "#AW_later"],
    ["set_issue_status", "issue_number", '"AW_later"'],
    ["set_issue_type", "issue_number", '"AW_later"'],
    ["set_issue_field", "issue_number", "'aw_later'"],
    ["update_discussion", "discussion_number", "  AW_later  "],
    ["close_discussion", "discussion_number", "#AW_later"],
    ["update_project", "content_number", '"AW_later"'],
  ])("defers unresolved %s %s before authority or native initialization", async (type, field, reference) => {
    const factory = vi.spyOn(require(`./${type}.cjs`), "main");
    const authorize = allow();
    const handlers = await loadHandlers({ [type]: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type, [field]: reference }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(factory).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({
      success: false,
      deferred: true,
      authorization: { state: "not_requested", reason_code: "execution_prevented" },
    });
  });

  it("defers protected draft-project updates until the referenced draft item exists", async () => {
    const createProject = require("./create_project.cjs");
    const updateProject = require("./update_project.cjs");
    vi.spyOn(createProject, "main").mockResolvedValue(async () => ({
      success: true,
      temporaryId: "aw_later",
      temporaryIdEntry: { draftItemId: "draft-item-1" },
    }));
    const updateFactory = vi.spyOn(updateProject, "main").mockResolvedValue(async message => ({ success: true, observed: message }));
    const authorize = allow();
    const handlers = await loadHandlers({
      create_project: {},
      update_project: { authorization: requirement },
    });

    const { results } = await processMessages(handlers, [
      { type: "update_project", project: "org/project/1", content_type: "draft_issue", draft_issue_id: "aw_later" },
      { type: "create_project", project: "org/project/1" },
    ]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(updateFactory).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "update_project")).toMatchObject({
      success: true,
      authorization: { state: "allowed" },
    });
  });

  it.each([
    ["contentNumber", "issue"],
    ["issue", "issue"],
    ["pull_request", "pull_request"],
  ])("defers update_project's effective %s target before authorization", async (field, contentType) => {
    const createIssue = require("./create_issue.cjs");
    const updateProject = require("./update_project.cjs");
    vi.spyOn(createIssue, "main").mockResolvedValue(async () => ({ success: true, temporaryId: "aw_later", repo: "org/repo", number: 21 }));
    const updateFactory = vi.spyOn(updateProject, "main").mockResolvedValue(async message => ({ success: true, observed: message }));
    const authorize = allow();
    const handlers = await loadHandlers({
      create_issue: {},
      update_project: { authorization: requirement },
    });

    const { results } = await processMessages(handlers, [
      { type: "update_project", project: "org/project/1", content_type: contentType, [field]: "AW_later" },
      { type: "create_issue", title: "Later" },
    ]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(updateFactory).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "update_project")).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("does not defer ignored project content targets in draft-issue mode", async () => {
    const updateProject = require("./update_project.cjs");
    const updateFactory = vi.spyOn(updateProject, "main").mockResolvedValue(async () => ({ success: true }));
    const authorize = allow();
    const handlers = await loadHandlers({ update_project: { authorization: requirement } });

    const { results } = await processMessages(handlers, [{ type: "update_project", project: "org/project/1", content_type: "draft_issue", draft_title: "Draft", draft_issue_id: "AW_missing", content_number: "AW_missing" }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(updateFactory).toHaveBeenCalledOnce();
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("uses the strict temporary-number resolver for merge_pull_request targets", async () => {
    const mergePullRequest = require("./merge_pull_request.cjs");
    const factory = vi.spyOn(mergePullRequest, "main");
    const authorize = deny();
    const handlers = await loadHandlers({ merge_pull_request: { authorization: requirement, target: "*" } });

    const { results } = await processMessages(handlers, [{ type: "merge_pull_request", pull_request_number: '"AW_later"' }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(factory).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "denied" } });
    expect(results[0].deferred).not.toBe(true);
  });

  it("preserves a resolved temporary target for its native resolver", async () => {
    vi.stubEnv("GH_AW_TARGET_REPO_SLUG", "org/repo");
    const createIssue = require("./create_issue.cjs");
    const assignToAgent = require("./assign_to_agent.cjs");
    vi.spyOn(createIssue, "main").mockResolvedValue(async () => ({ success: true, temporaryId: "aw_later", repo: "other/allowed", number: 21 }));
    const { loadTemporaryIdMapFromResolved, resolveRepoIssueTarget } = require("./temporary_id.cjs");
    const handler = vi.fn(async (message, resolvedTemporaryIds) => ({
      success: true,
      target: resolveRepoIssueTarget(message.issue_number, loadTemporaryIdMapFromResolved(resolvedTemporaryIds), "org", "repo").resolved,
    }));
    vi.spyOn(assignToAgent, "main").mockResolvedValue(handler);
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    authorize.mockImplementation(async () => {
      expect(prepare.mock.calls[0][0].normalizedInputs.message.issue_number).toBe("#AW_later");
      expect(prepare.mock.calls[0][0].normalizedInputs.resolvedTemporaryIds.aw_later).toMatchObject({ repo: "other/allowed", number: 21 });
      return { state: "allowed", expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers({
      create_issue: {},
      assign_to_agent: { authorization: requirement, target: "*", allowed_repos: ["other/*"] },
    });

    const { results } = await processMessages(handlers, [
      { type: "assign_to_agent", issue_number: "#AW_later", agent: "copilot" },
      { type: "create_issue", title: "Later" },
    ]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "assign_to_agent")).toMatchObject({ success: true });
    expect(handler).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "assign_to_agent").result.target).toEqual({ owner: "other", repo: "allowed", number: 21 });
  });

  it("does not defer target fields ignored by wildcard precedence or configured parent selection", async () => {
    const removeLabels = require("./remove_labels.cjs");
    const linkSubIssue = require("./link_sub_issue.cjs");
    const removeFactory = vi.spyOn(removeLabels, "main").mockResolvedValue(async () => ({ success: true }));
    const linkFactory = vi.spyOn(linkSubIssue, "main").mockResolvedValue(async () => ({ success: true }));
    const authorize = allow();
    const handlers = await loadHandlers({
      remove_labels: { authorization: requirement, target: "*" },
      link_sub_issue: { authorization: requirement, target: "42" },
    });

    const { results } = await processMessages(handlers, [
      { type: "remove_labels", item_number: 21, issue_number: '"AW_later"', labels: ["bug"] },
      { type: "link_sub_issue", parent_issue_number: "AW_later", sub_issue_number: 22 },
    ]);

    expect(authorize).toHaveBeenCalledTimes(2);
    expect(removeFactory).toHaveBeenCalledOnce();
    expect(linkFactory).toHaveBeenCalledOnce();
    expect(results.every(result => result.success)).toBe(true);
  });

  it.each(["update_discussion", "close_discussion"])("does not defer quoted targets unsupported by %s", async type => {
    const authorize = deny();
    const handlers = await loadHandlers({ [type]: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type, discussion_number: '"AW_later"' }]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "denied" } });
    expect(results[0].deferred).not.toBe(true);
  });

  it.each([
    ["triggering", 42],
    ["7", 7],
  ])("authorizes and updates configured discussion target %s without deferring an ignored temporary ID", async (target, expectedNumber) => {
    vi.stubGlobal("context", { repo: { owner: "org", repo: "repo" }, eventName: "discussion", payload: { discussion: { number: 42 } } });
    const mutations = [];
    const client = {
      rest: {},
      graphql: vi.fn(async (query, variables) => {
        if (query.includes("discussion(number:")) return { repository: { discussion: { id: `D_${variables.number}`, title: "Original", body: "", url: "https://github.com/org/repo/discussions/42" } } };
        mutations.push(variables.discussionId);
        return { updateDiscussion: { discussion: { id: variables.discussionId, title: variables.title, body: "", url: "https://github.com/org/repo/discussions/42" } } };
      }),
    };
    vi.stubGlobal("github", client);
    const authorize = allow();
    const handlers = await loadHandlers({ update_discussion: { authorization: requirement, target, allow_title: true } });

    const { results } = await processMessages(handlers, [{ type: "update_discussion", discussion_number: "AW_missing", title: "Updated" }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
    expect(mutations).toEqual([`D_${expectedNumber}`]);
  });

  it.each([
    ["update_discussion", "triggering", 42],
    ["close_discussion", "triggering", 42],
    ["close_discussion", "7", 7],
  ])("binds the %s %s discussion before authorization", async (type, target, expectedNumber) => {
    vi.stubGlobal("context", { repo: { owner: "org", repo: "repo" }, eventName: "discussion", payload: { discussion: { number: 42 } } });
    const mutations = [];
    vi.stubGlobal("github", {
      rest: {},
      graphql: vi.fn(async (query, variables) => {
        if (query.includes("repository(owner")) {
          const number = variables.number ?? variables.num;
          return {
            repository: {
              discussion: { id: `D_${number}`, title: "Original", body: "", closed: false, category: { name: "General" }, labels: { nodes: [], pageInfo: { hasNextPage: false } }, url: `https://github.com/org/repo/discussions/${number}` },
            },
          };
        }
        if (query.includes("updateDiscussion")) {
          mutations.push(variables.discussionId);
          return { updateDiscussion: { discussion: { id: variables.discussionId, title: "Updated", url: "https://github.com/org/repo/discussions/42" } } };
        }
        mutations.push(variables.dId);
        return { closeDiscussion: { discussion: { id: variables.dId, url: "https://github.com/org/repo/discussions/42" } } };
      }),
    });
    const authorize = vi.spyOn(protocol, "authorizePreparedInvocation").mockImplementation(async ({ invocation }) => {
      global.context.payload.discussion.number = 999;
      return { state: "allowed", invocation_id: invocation.invocation_id, decision_id: "decision-1", expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers({ [type]: { authorization: requirement, target, allow_title: true } });
    const { results } = await processMessages(handlers, [{ type, discussion_number: "AW_missing", title: "Updated" }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(authorize.mock.calls[0][0].invocation.scope.refs).toContain(`validated-discussion-selector:org/repo#${expectedNumber}`);
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
    expect(mutations).toEqual([`D_${expectedNumber}`]);
  });

  it("uses the routed discussion context for protected updates", async () => {
    vi.stubGlobal("context", {
      repo: { owner: "org", repo: "repo" },
      eventName: "workflow_dispatch",
      payload: { inputs: { aw_context: JSON.stringify({ event_type: "discussion", item_type: "discussion", item_number: 31 }) } },
    });
    const targets = [];
    vi.stubGlobal("github", {
      rest: {},
      graphql: vi.fn(async (query, variables) => {
        if (query.includes("discussion(number:")) {
          targets.push(variables.number);
          return { repository: { discussion: { id: `D_${variables.number}`, title: "Original", body: "", url: "https://github.com/org/repo/discussions/31" } } };
        }
        return { updateDiscussion: { discussion: { id: variables.discussionId, title: "Updated", url: "https://github.com/org/repo/discussions/31" } } };
      }),
    });
    const authorize = allow();
    const handlers = await loadHandlers({ update_discussion: { authorization: requirement, allow_title: true } });
    const { results } = await processMessages(handlers, [{ type: "update_discussion", discussion_number: 999, title: "Updated" }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(authorize.mock.calls[0][0].invocation.scope.refs).toContain("validated-discussion-selector:org/repo#31");
    expect(results[0].success).toBe(true);
    expect(targets).toEqual([31]);
  });

  it("does not adopt a discussion introduced during authorization", async () => {
    vi.stubGlobal("context", { repo: { owner: "org", repo: "repo" }, eventName: "schedule", payload: {} });
    const graphql = vi.fn();
    vi.stubGlobal("github", { rest: {}, graphql });
    vi.spyOn(protocol, "authorizePreparedInvocation").mockImplementation(async ({ invocation }) => {
      global.context.eventName = "discussion";
      global.context.payload.discussion = { number: 99 };
      return { state: "allowed", invocation_id: invocation.invocation_id, decision_id: "decision-1", expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers({ update_discussion: { authorization: requirement, allow_title: true } });
    const { results } = await processMessages(handlers, [{ type: "update_discussion", title: "Updated" }]);
    expect(results[0]).toMatchObject({ success: false, error: "Not in discussion context" });
    expect(graphql).not.toHaveBeenCalled();
  });

  it("defers a wildcard discussion close until its temporary target exists", async () => {
    const mutations = [];
    const authorize = allow();
    const observedAtProduction = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => {
      observedAtProduction.push({ authorityCalls: authorize.mock.calls.length, mutations: [...mutations] });
      return { success: true, temporaryId: "aw_later", repo: "org/repo", number: 21 };
    });
    vi.stubGlobal("github", {
      rest: {},
      graphql: vi.fn(async (query, variables) => {
        if (query.includes("repository(owner")) {
          return {
            repository: {
              discussion: { id: `D_${variables.num}`, title: "Original", closed: false, category: { name: "General" }, labels: { nodes: [], pageInfo: { hasNextPage: false } }, url: "https://github.com/org/repo/discussions/21" },
            },
          };
        }
        mutations.push(variables.dId);
        return { closeDiscussion: { discussion: { id: variables.dId, url: "https://github.com/org/repo/discussions/21" } } };
      }),
    });
    const handlers = await loadHandlers({ create_issue: {}, close_discussion: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [
      { type: "close_discussion", discussion_number: "#AW_later" },
      { type: "create_issue", title: "Producer" },
    ]);

    expect(observedAtProduction).toEqual([{ authorityCalls: 0, mutations: [] }]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "close_discussion")).toMatchObject({ success: true, authorization: { state: "allowed" } });
    expect(mutations).toEqual(["D_21"]);
  });

  it("defers a wildcard discussion update until production, then authorizes and mutates the resolved discussion once", async () => {
    const mutations = [];
    const authorize = allow();
    const observedAtProduction = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => {
      observedAtProduction.push({ authorityCalls: authorize.mock.calls.length, mutations: [...mutations] });
      return { success: true, temporaryId: "aw_later", repo: "org/repo", number: 21 };
    });
    vi.stubGlobal("github", {
      rest: {},
      graphql: vi.fn(async (query, variables) => {
        if (query.includes("discussion(number:")) return { repository: { discussion: { id: `D_${variables.number}`, title: "Original", body: "", url: "https://github.com/org/repo/discussions/21" } } };
        mutations.push(variables.discussionId);
        return { updateDiscussion: { discussion: { id: variables.discussionId, title: variables.title, body: "", url: "https://github.com/org/repo/discussions/21" } } };
      }),
    });
    const handlers = await loadHandlers({
      create_issue: {},
      update_discussion: { authorization: requirement, target: "*", allow_title: true },
    });

    const { results } = await processMessages(handlers, [
      { type: "update_discussion", discussion_number: "  #AW_later  ", title: "Updated" },
      { type: "create_issue", title: "Producer" },
    ]);

    expect(observedAtProduction).toEqual([{ authorityCalls: 0, mutations: [] }]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "update_discussion")).toMatchObject({ success: true, authorization: { state: "allowed" } });
    expect(mutations).toEqual(["D_21"]);
  });

  it("authorizes an issue-artifact write only after its wildcard issue is produced", async () => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
    const authorize = allow();
    const request = vi.fn().mockResolvedValue({ data: { number: 1 } });
    const observedAtProduction = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => {
      observedAtProduction.push([authorize.mock.calls.length, request.mock.calls.length]);
      return { success: true, temporaryId: "aw_later", repo: "org/repo", number: 21 };
    });
    vi.stubGlobal("github", { rest: { issues: { get: vi.fn().mockResolvedValue({ data: { number: 21 } }) } }, request });
    const handlers = await loadHandlers({
      create_issue: {},
      create_issue_artifact: { authorization: requirement, target: "*", "target-repo": "org/repo", allowed_types: ["plan"], max: 5, max_size: 512 },
    });

    const { results } = await processMessages(handlers, [
      { type: "create_issue_artifact", issue_number: '  "#AW_later"  ', artifact: { type: "plan", name: "Notes", body: "Details for #aw_later" } },
      { type: "create_issue", title: "Producer" },
    ]);

    expect(observedAtProduction).toEqual([[0, 0]]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(authorize.mock.calls[0][0].invocation.scope.refs).toContain("validated-issue-selector:org/repo#21");
    expect(request).toHaveBeenCalledExactlyOnceWith("POST /repos/{owner}/{repo}/issues/{issue_number}/artifacts", expect.objectContaining({ owner: "org", repo: "repo", issue_number: 21, body: "Details for #aw_later" }));
    expect(results.find(result => result.type === "create_issue_artifact")).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("preserves issue producer type when a deferred issue is resolved", async () => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
    allow();
    vi.spyOn(nativeModule, "main").mockResolvedValue(vi.fn().mockResolvedValueOnce({ deferred: true }).mockResolvedValueOnce({ success: true, temporaryId: "aw_created", repo: "org/repo", number: 21 }));
    const artifactHandler = vi.fn().mockResolvedValue({ success: true });
    vi.spyOn(require("./create_issue_artifact.cjs"), "main").mockResolvedValue(artifactHandler);
    const handlers = await loadHandlers({
      create_issue: {},
      create_issue_artifact: { authorization: requirement, target: "*", "target-repo": "org/repo" },
    });

    const { results } = await processMessages(handlers, [
      { type: "create_issue", title: "Deferred issue", temporary_id: "aw_created" },
      { type: "create_issue_artifact", issue_number: "aw_created", artifact: { name: "Notes", body: "Details" } },
    ]);

    expect(artifactHandler).toHaveBeenCalledOnce();
    expect(results.find(result => result.type === "create_issue_artifact")).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("keeps the authorized triggering issue even if live context changes during the authority wait", async () => {
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
    const triggering = { repo: { owner: "org", repo: "repo" }, eventName: "issues", payload: { issue: { number: 21 } } };
    vi.stubGlobal("context", triggering);
    const request = vi.fn().mockResolvedValue({ data: { number: 1 } });
    vi.stubGlobal("github", { rest: { issues: { get: vi.fn().mockResolvedValue({ data: { number: 21 } }) } }, request });
    const authorize = allow();
    const allowed = authorize.getMockImplementation();
    authorize.mockImplementation(async input => {
      triggering.payload.issue.number = 99;
      return allowed(input);
    });
    const handlers = await loadHandlers({ create_issue_artifact: { authorization: requirement } });

    const { results } = await processMessages(handlers, [{ type: "create_issue_artifact", item_number: 88, artifact: { name: "Notes", body: "Details" } }]);

    expect(authorize).toHaveBeenCalledOnce();
    expect(authorize.mock.calls[0][0].invocation.scope.refs).toContain("validated-issue-selector:org/repo#21");
    expect(request).toHaveBeenCalledExactlyOnceWith(expect.any(String), expect.objectContaining({ issue_number: 21 }));
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("does not fall back to shared evidence storage when RUNNER_TEMP is missing", async () => {
    vi.stubEnv("RUNNER_TEMP", "");
    const factory = vi.spyOn(nativeModule, "main");
    const authorize = allow();
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "create_issue", title: "Protected" }]);
    expect(results[0]).toMatchObject({ success: false, error: expect.stringContaining("trusted evidence storage") });
    expect(authorize).not.toHaveBeenCalled();
    expect(factory).not.toHaveBeenCalled();
  });

  it("passes inherited managed authority into executor factories", async () => {
    const factory = vi.spyOn(nativeModule, "main").mockResolvedValue(async () => ({ success: true }));
    allow();
    const handlers = await loadHandlers({ authorization: { from_environment: true, source: "global" }, create_issue: {} });
    await processMessages(handlers, [{ type: "create_issue", title: "Protected" }]);
    expect(factory.mock.calls[0][0]).toMatchObject({ authorization: { from_environment: true, source: "global" } });
  });

  it("does not evaluate a custom module or initialize its factory before allow", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    const authorize = allow();
    authorize.mockImplementation(async ({ invocation }) => {
      expect(global.__authorizationScriptLoads).toBe(0);
      expect(global.__authorizationScriptFactories).toBe(0);
      expect(global.__authorizationScriptCalls).toBe(0);
      expect(invocation.scope.binding).toBe("invocation");
      return { state: "allowed", expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers({ protected: { authorization: requirement, builtin: false } });
    expect(global.__authorizationScriptLoads).toBe(0);
    const { results } = await processMessages(handlers, [{ type: "protected", body: "private-body" }]);
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
    expect(global.__authorizationScriptLoads).toBe(1);
    expect(global.__authorizationScriptFactories).toBe(1);
    expect(global.__authorizationScriptCalls).toBe(1);
    expect(JSON.stringify(authorize.mock.calls)).not.toContain("private-body");
  });

  it("does not let a direct handler-map call bypass the prepared invocation boundary", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    const authorize = allow();
    const handlers = await loadHandlers({ protected: { authorization: requirement } });
    await expect(handlers.get("protected")({ type: "protected" })).rejects.toThrow("trusted prepared invocation context");
    expect(authorize).not.toHaveBeenCalled();
    expect(global.__authorizationScriptLoads).toBe(0);
    expect(global.__authorizationScriptFactories).toBe(0);
  });

  it("never enters native initialization on denial and preserves independent outputs", async () => {
    const factory = vi.spyOn(nativeModule, "main").mockResolvedValue(vi.fn());
    const authorize = deny();
    const handlers = await loadHandlers({
      create_issue: { authorization: requirement, builtin: false },
      report_incomplete: { builtin: true },
    });
    expect(factory).not.toHaveBeenCalled();
    const { results } = await processMessages(handlers, [
      { type: "create_issue", output_id: "so_aaaaaaaaaaaa", title: "Blocked" },
      { type: "create_issue", "depends-on": ["so_aaaaaaaaaaaa"], title: "Dependent" },
      { type: "report_incomplete", reason: "Independent diagnostic" },
    ]);
    expect(factory).not.toHaveBeenCalled();
    expect(authorize).toHaveBeenCalledTimes(1);
    expect(results).toHaveLength(3);
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "denied" } });
    expect(results[1].success).toBe(false);
    expect(results[2].success).toBe(true);
  });

  it.each(["partial", "indeterminate"])("retains a native %s outcome instead of reporting a retryable failure", async operation_outcome => {
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => ({ success: false, operation_outcome }));
    allow();
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    await processMessages(handlers, [{ type: "create_issue", title: "Native result" }]);
    expect(protocol.recordAuthorizationOutcome).toHaveBeenCalledWith(expect.objectContaining({ operationStatus: operation_outcome }));
  });

  it.each(["noop", "report_missing_tool", "report_missing_data", "report_incomplete"])("exempts compiler-classified %s from global inheritance only", async type => {
    const authorize = deny();
    const handlers = await loadHandlers({ authorization: { ...requirement, source: "global" }, [type]: { builtin: true } });
    const { results } = await processMessages(handlers, [{ type, message: "diagnostic", reason: "diagnostic" }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(results[0].authorization).toMatchObject({ state: "exempt_builtin" });
    const explicit = await loadHandlers({ authorization: { ...requirement, source: "global" }, [type]: { builtin: true, authorization: requirement } });
    const denied = await processMessages(explicit, [{ type, message: "diagnostic" }]);
    expect(authorize).toHaveBeenCalledTimes(1);
    expect(denied.results[0]).toMatchObject({ success: false, authorization: { state: "denied" } });
  });

  it("never trusts payload builtin flags or a diagnostic-looking custom name", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    const authorize = deny();
    const handlers = await loadHandlers({ authorization: { ...requirement, source: "global" }, protected: { builtin: false } });
    const { results } = await processMessages(handlers, [{ type: "protected", builtin: true, authorization: false }]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(global.__authorizationScriptLoads).toBe(0);
    expect(results[0].authorization.state).toBe("denied");
  });

  it.each([true, "true"])("renders effective staged custom invocations without author/OIDC calls: %s", async staged => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    vi.stubEnv("GITHUB_REPOSITORY_ID", "");
    const authorize = deny();
    const handlers = await loadHandlers({ protected: { staged, authorization: { endpoint: "unavailable" } } });
    const { results } = await processMessages(handlers, [{ type: "protected" }]);
    expect(results[0]).toMatchObject({ success: true, staged: true, authorization: { state: "skipped_staged" } });
    expect(authorize).not.toHaveBeenCalled();
    expect(global.__authorizationScriptLoads).toBe(0);
    expect(global.__authorizationScriptFactories).toBe(0);
    expect(global.__authorizationScriptCalls).toBe(0);
  });

  it.each([
    ["prepared", true, false],
    ["prepared", "true", false],
    ["prepared", false, true],
    ["script", true, false],
    ["prepared", false, false],
  ])("enforces prepared adapter staging without authorization: mode=%s local=%s global=%s", async (mode, staged, globalStaged) => {
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_STAGED", String(globalStaged));
    const authorize = deny();
    const execute = vi.fn().mockResolvedValue({ success: true });
    const handlers = await loadHandlers({
      custom: { staged },
      claim_adapters: { custom: { mode } },
    });
    handlers.set("custom", execute);
    const { results } = await processMessages(handlers, [{ type: "custom" }]);
    if (staged || globalStaged) {
      expect(execute).not.toHaveBeenCalled();
      expect(results[0]).toMatchObject({ success: true, staged: true, authorization: { state: "skipped_staged" } });
      expect(buildSafeOutputExecutions(results, true)[0]).toMatchObject({ status: "staged", staged: true });
    } else {
      expect(execute).toHaveBeenCalledOnce();
      expect(results[0]).toMatchObject({ success: true });
    }
    expect(authorize).not.toHaveBeenCalled();
  });

  it("preserves native staged validation failures when authorization is not configured", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUTS_STAGED", "true");
    const execute = vi.fn().mockResolvedValue({ success: false, error: "Existing native validation failure" });
    vi.spyOn(nativeModule, "main").mockResolvedValue(execute);
    const authorize = deny();
    const handlers = await loadHandlers({ create_issue: {} });
    const { results } = await processMessages(handlers, [{ type: "create_issue" }]);
    expect(execute).toHaveBeenCalledOnce();
    expect(authorize).not.toHaveBeenCalled();
    expect(buildSafeOutputExecutions(results, true)[0]).toMatchObject({ status: "failed", staged: true });
  });

  it("suppresses live effects for a staged prepared Claim adapter without authorization", async () => {
    vi.stubEnv("GH_AW_CLAIM_ADAPTER_STAGED", "true");
    const execute = vi.fn().mockResolvedValue({ success: true });
    vi.spyOn(nativeModule, "main").mockResolvedValue(execute);
    const authorize = deny();
    const handlers = await loadHandlers({ create_issue: {} });
    const { results } = await processMessages(handlers, [{ type: "create_issue", title: "Prepared preview" }]);
    expect(execute).not.toHaveBeenCalled();
    expect(authorize).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: true, staged: true });
  });

  it("preserves threat-detection policy before preparing a staged custom preview", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "failure");
    const authorize = deny();
    const handlers = await loadHandlers({ protected: { staged: true, authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "protected" }]);
    expect(results[0]).toMatchObject({ success: false, errorCode: "threat_detection_failure_blocked", authorization: { state: "not_requested" } });
    expect(authorize).not.toHaveBeenCalled();
    expect(global.__authorizationScriptLoads).toBe(0);
  });

  it("binds immutable normalized target inputs and distinguishes duplicate records", async () => {
    const observed = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async message => {
      observed.push(currentSafeOutputInvocation());
      expect(Object.isFrozen(message)).toBe(true);
      expect(Object.isFrozen(message.nested)).toBe(true);
      return { success: true };
    });
    const authorize = allow();
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    const message = { type: "create_issue", title: "Identical", nested: { value: 1 } };
    await processMessages(handlers, [message, { ...message }]);
    expect(authorize).toHaveBeenCalledTimes(2);
    expect(observed[0].invocation.invocation_id).not.toBe(observed[1].invocation.invocation_id);
    expect(observed[0].batchDigest).toBe(observed[1].batchDigest);
    expect(observed.map(item => item.recordIndex)).toEqual([0, 1]);
  });

  it("binds caller/default repository and inherited mentions to the same frozen factory policy", async () => {
    vi.stubEnv("GH_AW_TARGET_REPO_SLUG", "org/original");
    const config = { mentions: { "allowed-aliases": ["maintainers"] }, create_issue: { authorization: requirement, title_prefix: "Reviewed" } };
    const factory = vi.spyOn(nativeModule, "main").mockResolvedValue(async message => {
      expect(Object.isFrozen(message)).toBe(true);
      expect(Object.isFrozen(currentSafeOutputInvocation().config)).toBe(true);
      return { success: true };
    });
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    authorize.mockImplementation(async ({ invocation }) => {
      config.create_issue.title_prefix = "Changed after preparation";
      process.env.GH_AW_TARGET_REPO_SLUG = "org/changed";
      expect(invocation.scope).toMatchObject({
        binding: "invocation",
        refs: ["source-repository-id:123", "configured-repository:org/original", "validated-repository-selector:org/original"],
      });
      return { state: "allowed", expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers(config, undefined, []);
    await processMessages(handlers, [{ type: "create_issue", title: "Bound defaults" }]);
    expect(prepare.mock.calls[0][0].normalizedInputs.defaults).toEqual({ repository: "org/original", mentions: { "allowed-aliases": ["maintainers"] } });
    expect(factory).toHaveBeenCalledWith(expect.objectContaining({ "target-repo": "org/original", title_prefix: "Reviewed", mentions: { "allowed-aliases": ["maintainers"] } }), null);
  });

  it("exposes a validated native target selector without claiming resolved-effect binding", async () => {
    const update = require("./update_issue.cjs");
    vi.spyOn(update, "main").mockResolvedValue(async () => ({ success: true }));
    const authorize = allow();
    const handlers = await loadHandlers({ update_issue: { authorization: requirement, target: "*", allowed_repos: ["other/*"] } });
    await processMessages(handlers, [{ type: "update_issue", repo: "other/allowed", issue_number: 42, body: "private target content" }]);
    const invocation = authorize.mock.calls[0][0].invocation;
    expect(invocation.scope.binding).toBe("invocation");
    expect(invocation.scope.refs).toContain("validated-repository-selector:other/allowed");
    expect(invocation.scope.refs).toContain("validated-issue-selector:other/allowed#42");
    expect(JSON.stringify(invocation)).not.toContain("private target content");
  });

  it("rejects a disallowed native repository before authority or handler initialization", async () => {
    const factory = vi.spyOn(nativeModule, "main").mockResolvedValue(vi.fn());
    const authorize = allow();
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "create_issue", repo: "other/disallowed", title: "Not authorized" }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(factory).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "not_requested", reason_code: "target_selector_invalid" } });
  });

  it("retains authorization separately from operation failure and post-effect audit errors", async () => {
    const handler = vi.fn().mockResolvedValue({ success: false, error: "operation failed" });
    vi.spyOn(nativeModule, "main").mockResolvedValue(handler);
    allow();
    protocol.recordAuthorizationOutcome.mockReturnValue({ evidenceRecorded: false, reason_code: "evidence_failed" });
    const handlers = await loadHandlers({ create_issue: { authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "create_issue", title: "One attempt" }]);
    expect(handler).toHaveBeenCalledOnce();
    expect(buildSafeOutputExecutions(results)[0]).toMatchObject({ status: "failed", authorization: { state: "allowed", evidenceRecorded: false } });
  });

  it("resolves temporary targets before consuming a decision and initializes the script only on the resolved retry", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => ({ success: true, temporaryId: "aw_parent", repo: "org/repo", number: 42 }));
    const authorize = allow();
    const handlers = await loadHandlers({ create_issue: {}, protected: { authorization: requirement } });
    const { results } = await processMessages(handlers, [
      { type: "protected", item_number: "aw_parent", body: "See #aw_parent" },
      { type: "create_issue", title: "Parent" },
    ]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(global.__authorizationScriptFactories).toBe(1);
    expect(global.__authorizationScriptCalls).toBe(1);
    expect(results.find(record => record.type === "protected")).toMatchObject({
      success: true,
      deferred: false,
      result: { observed: { item_number: 42, body: "See #42" } },
      authorization: { state: "allowed" },
    });
  });

  it("does not consume custom-action decisions in the payload-export manager", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_ACTIONS", JSON.stringify({ custom_action: "custom_action" }));
    const authorize = deny();
    const action = require("./safe_output_action_handler.cjs");
    const execute = vi.fn(async () => {
      expect(currentSafeOutputInvocation().authorization).toMatchObject({ state: "not_requested", reason_code: "deferred_executor" });
      return { success: true };
    });
    vi.spyOn(action, "main").mockResolvedValue(execute);
    const handlers = await loadHandlers({ custom_action: { authorization: requirement, authorization_executor: "action" } });
    const { results } = await processMessages(handlers, [{ type: "custom_action", value: "resolved" }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(execute).toHaveBeenCalledOnce();
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "not_requested", reason_code: "deferred_executor" } });
  });

  it("fails closed without evaluating the custom script when decision evidence cannot persist", async () => {
    vi.stubEnv("GH_AW_SAFE_OUTPUT_SCRIPTS", JSON.stringify({ protected: "protected.cjs" }));
    vi.spyOn(protocol, "authorizePreparedInvocation").mockRejectedValue(new protocol.SafeOutputAuthorizationError("evidence_failed", { state: "error", reason_code: "evidence_failed" }));
    const handlers = await loadHandlers({ protected: { authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "protected" }]);
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "error", reason_code: "evidence_failed" } });
    expect(global.__authorizationScriptLoads).toBe(0);
    expect(global.__authorizationScriptFactories).toBe(0);
    expect(global.__authorizationScriptCalls).toBe(0);
  });

  it("uses the trusted named repository-dispatch requirement before loading its implementation", async () => {
    const dispatch = require("./dispatch_repository.cjs");
    const execute = vi.fn().mockResolvedValue({ success: true });
    const factory = vi.spyOn(dispatch, "main").mockResolvedValue(execute);
    const authorize = allow();
    const handlers = await loadHandlers({ dispatch_repository: { tools: { launch: { authorization: requirement, repository: "org/repo" } } } });
    expect(factory).not.toHaveBeenCalled();
    await processMessages(handlers, [{ type: "dispatch_repository", tool_name: "launch" }]);
    expect(authorize).toHaveBeenCalledWith(expect.objectContaining({ requirement, invocation: expect.objectContaining({ output: expect.objectContaining({ name: "launch" }) }) }));
    expect(execute).toHaveBeenCalledOnce();
  });

  it("records the actual late native authorization rather than the deferred preparation placeholder", async () => {
    const upload = require("./upload_artifact.cjs");
    vi.spyOn(upload, "main").mockResolvedValue(async () => {
      const state = currentSafeOutputInvocation();
      expect(state.authorization.state).toBe("not_requested");
      state.authorization = { state: "allowed", decision_id: "late-native-decision" };
      return { success: true };
    });
    const authorize = deny();
    const handlers = await loadHandlers({ upload_artifact: { authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "upload_artifact", file: "reviewed-file" }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed", decision_id: "late-native-decision" } });
    expect(protocol.recordAuthorizationOutcome).toHaveBeenCalledWith(expect.objectContaining({ authorization: expect.objectContaining({ decision_id: "late-native-decision" }), operationStatus: "success" }));
  });

  it("binds the isolated adapter hook to the trusted late gate before any live effect", async () => {
    const upload = require("./upload_artifact.cjs");
    const effect = vi.fn();
    vi.spyOn(upload, "main").mockResolvedValue(async () => {
      await authorizeSafeOutputInvocation({ inputs: { files: ["reviewed-file"] } });
      effect();
      return { success: true };
    });
    const authorize = vi.spyOn(require("./safe_output_authorization_gate.cjs"), "authorizeHandlerInvocation").mockRejectedValue(new protocol.SafeOutputAuthorizationError("denied", { state: "denied", reason_code: "denied" }));
    const handlers = await loadHandlers({ upload_artifact: { authorization: requirement } });
    const { results } = await processMessages(handlers, [{ type: "upload_artifact", file: "reviewed-file" }]);
    expect(authorize).toHaveBeenCalledExactlyOnceWith({ inputs: { files: ["reviewed-file"] } });
    expect(effect).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "denied", reason_code: "denied" } });
  });

  it("blocks buffered publication when the original permission is no longer fresh", async () => {
    const review = require("./submit_pr_review.cjs");
    vi.spyOn(review, "main").mockResolvedValue(async () => ({ success: true, deferred_manifest: true, repo: "org/repo", pull_request_number: 7 }));
    allow();
    protocol.assertAuthorizationFresh
      .mockImplementationOnce(({ authorization }) => authorization)
      .mockImplementation(() => {
        throw new protocol.SafeOutputAuthorizationError("invalid_validity", { state: "error", reason_code: "invalid_validity" });
      });
    let writes = 0;
    const finalize = vi.fn(async (records, protectedTargets) => {
      if (!protectedTargets.has("org/repo#7")) writes++;
    });
    const handlers = await loadHandlers({ submit_pull_request_review: { authorization: requirement, target: "*", "target-repo": "org/repo" } });
    const { results } = await processMessages(handlers, [{ type: "submit_pull_request_review", pull_request_number: 7, event: "COMMENT" }], null, finalize);
    expect(finalize).toHaveBeenCalledOnce();
    expect(writes).toBe(0);
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "error", reason_code: "invalid_validity" } });
    expect(protocol.recordAuthorizationOutcome).not.toHaveBeenCalled();
  });
});

describe("remove_labels authorization-to-execution consistency", () => {
  function recordingGithub(item = { labels: [], title: "" }) {
    const removals = [];
    const client = {
      rest: {
        issues: {
          get: vi.fn(async () => ({ data: item })),
          removeLabel: vi.fn(async ({ owner, repo, issue_number, name }) => {
            removals.push(`${owner}/${repo}#${issue_number}:${name}`);
            return {};
          }),
        },
      },
    };
    vi.stubGlobal("github", client);
    return { client, removals };
  }

  /** Assert that the authority request digest is the digest of the canonical inputs captured at preparation. */
  function boundInputs(prepare, authorize, call = 0) {
    const inputs = prepare.mock.calls[call][0].normalizedInputs;
    expect(authorize.mock.calls[call][0].invocation.input_digest).toBe(protocol.canonicalDigest(inputs));
    return inputs;
  }

  it("removes only a policy-narrowed subset of the bound labels on the bound explicit target", async () => {
    vi.stubEnv("GH_AW_TARGET_REPO_SLUG", "org/repo");
    const { removals } = recordingGithub();
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const config = { remove_labels: { authorization: requirement, target: "*", allowed: ["bug", "wontfix", "blocked-*"], blocked: ["blocked-*"], max: 5 } };
    const message = { type: "remove_labels", item_number: 7, labels: ["bug", "bug", " wontfix ", "blocked-x", "enhancement"] };
    const authorize = allow();
    authorize.mockImplementation(async ({ invocation }) => {
      // Values changed during the authority wait must not redirect or expand execution.
      message.item_number = 99;
      message.labels.push("enhancement", "security");
      message.repo = "other/repo";
      config.remove_labels.allowed.push("*");
      config.remove_labels.target = "triggering";
      process.env.GH_AW_TARGET_REPO_SLUG = "org/changed";
      return { state: "allowed", invocation_id: invocation.invocation_id, expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers(config);
    const { results } = await processMessages(handlers, [message]);
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.message).toMatchObject({ item_number: 7, labels: ["bug", "bug", " wontfix ", "blocked-x", "enhancement"] });
    expect(removals).toEqual(["org/repo#7:bug", "org/repo#7:wontfix"]);
    const boundLabels = new Set(inputs.message.labels.map(label => label.trim()));
    expect(removals.every(removal => boundLabels.has(removal.split(":")[1]))).toBe(true);
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("binds undefined fields with JSON semantics and preserves null fields", async () => {
    const { removals } = recordingGithub();
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type: "remove_labels", item_number: 11, labels: ["bug"], repo: undefined, note: null, extra: { skipped: undefined, items: [undefined, null] } }]);
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.message).not.toHaveProperty("repo");
    expect(inputs.message).toMatchObject({ note: null, extra: { items: [null, null] } });
    expect(inputs.message.extra).not.toHaveProperty("skipped");
    expect(Object.isFrozen(inputs.message.extra.items)).toBe(true);
    expect(removals).toEqual(["org/repo#11:bug"]);
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("executes the handler with a mutable copy of the digested message", async () => {
    recordingGithub();
    const received = [];
    vi.spyOn(require("./remove_labels.cjs"), "main").mockResolvedValue(async message => {
      received.push(message);
      message.labels.push("mutated");
      return { success: true };
    });
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type: "remove_labels", item_number: 11, labels: ["bug"], repo: undefined, extra: { items: [undefined] } }]);
    const inputs = boundInputs(prepare, authorize);
    expect(received[0]).toEqual({ ...inputs.message, labels: [...inputs.message.labels, "mutated"] });
    expect(received[0]).not.toHaveProperty("repo");
    expect(received[0].extra.items).toEqual([null]);
    expect(inputs.message.labels).toEqual(["bug"]);
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("binds provider resolution entries with methods and Dates by their JSON data", async () => {
    const { removals } = recordingGithub();
    const createdAt = new Date("2026-01-02T03:04:05.000Z");
    const entry = { repo: "org/repo", number: 42, createdAt, describe: () => "issue", note: undefined };
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => ({ success: true, temporaryId: "aw_other", temporaryIdEntry: entry }));
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    const handlers = await loadHandlers({ create_issue: {}, remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [
      { type: "create_issue", title: "Unrelated" },
      { type: "remove_labels", item_number: 11, labels: ["bug"] },
    ]);
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.resolvedTemporaryIds.aw_other).toEqual({ repo: "org/repo", number: 42, createdAt: createdAt.toISOString() });
    expect(removals).toEqual(["org/repo#11:bug"]);
    expect(results.find(record => record.type === "remove_labels")).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it.each([
    ["explicit item_number", { target: "*" }, { item_number: 11 }, "org/repo#11"],
    ["issue_number alias", { target: "*" }, { issue_number: 12 }, "org/repo#12"],
    ["pr_number alias", { target: "*" }, { pr_number: 13 }, "org/repo#13"],
    ["pull_number alias", { target: "*" }, { pull_number: 14 }, "org/repo#14"],
    ["configured number", { target: "15" }, { item_number: 99 }, "org/repo#15"],
    ["triggering default", {}, { item_number: 99 }, "org/repo#9"],
    ["wildcard triggering fallback", { target: "*" }, {}, "org/repo#9"],
    ["allowed cross-repository selector", { target: "*", allowed_repos: ["other/*"] }, { repo: "other/allowed", item_number: 16 }, "other/allowed#16"],
  ])("executes on the target justified by bound inputs and trusted context: %s", async (_name, options, fields, target) => {
    vi.stubGlobal("context", { repo: { owner: "org", repo: "repo" }, eventName: "issues", payload: { issue: { number: 9 } } });
    const { removals } = recordingGithub();
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, ...options } });
    await processMessages(handlers, [{ type: "remove_labels", labels: ["bug"], ...fields }]);
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.message).toMatchObject(fields);
    expect(removals).toEqual([`${target}:bug`]);
  });

  it.each(["aw_target", "AW_target", '"aw_target"'])("does not let a resolution entry mutated during the authority wait redirect the bound target: %s", async reference => {
    const { removals } = recordingGithub();
    const entry = { repo: "org/repo", number: 42 };
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => ({ success: true, temporaryId: "aw_target", temporaryIdEntry: entry }));
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    authorize.mockImplementation(async ({ invocation }) => {
      entry.number = 99;
      return { state: "allowed", invocation_id: invocation.invocation_id, expires_at: new Date(Date.now() + 30000).toISOString() };
    });
    const handlers = await loadHandlers({ create_issue: {}, remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [
      { type: "create_issue", title: "Parent" },
      { type: "remove_labels", item_number: reference, labels: ["bug"] },
    ]);
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.resolvedTemporaryIds.aw_target).toEqual({ repo: "org/repo", number: 42 });
    expect(removals).toEqual(["org/repo#42:bug"]);
    expect(results.find(record => record.type === "remove_labels")).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it.each([
    ["item_number", "aw_later"],
    ["item_number", "AW_later"],
    ["issue_number", "#AW_later"],
    ["pr_number", '"aw_later"'],
    ["pull_number", "'aw_later'"],
    ["item_number", "  AW_later  "],
  ])("defers an unresolved %s target %s before consuming its single decision", async (alias, reference) => {
    const { removals } = recordingGithub();
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    const producerObservations = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => {
      producerObservations.push({ authorityCalls: authorize.mock.calls.length, removals: [...removals] });
      expect(authorize).not.toHaveBeenCalled();
      expect(removals).toEqual([]);
      return { success: true, temporaryId: "aw_later", repo: "org/repo", number: 21 };
    });
    const handlers = await loadHandlers({ create_issue: {}, remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [
      { type: "remove_labels", repo: "org/repo", [alias]: reference, labels: ["bug"] },
      { type: "create_issue", title: "Later" },
    ]);
    expect(producerObservations).toEqual([{ authorityCalls: 0, removals: [] }]);
    expect(authorize).toHaveBeenCalledOnce();
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.resolvedTemporaryIds.aw_later).toEqual({ repo: "org/repo", number: 21, producerType: "create_issue" });
    expect(removals).toEqual(["org/repo#21:bug"]);
    expect(results.find(record => record.type === "remove_labels")).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  /** Record each label mutation a consumer performs, so a test can assert exactly how many ran and against which item. */
  function recordingLabelMutations() {
    const mutations = [];
    vi.stubGlobal("github", {
      graphql: vi.fn(async (query, variables) => {
        if (query.includes("repository(owner")) {
          return {
            repository: {
              labels: {
                nodes: [
                  { id: "label-bug", name: "bug" },
                  { id: "label-done", name: "done" },
                ],
                pageInfo: { hasNextPage: false, endCursor: null },
              },
            },
          };
        }
        mutations.push(`graphql:${variables.labelableId}`);
        const result = { labelable: { labels: { nodes: [{ name: "done" }] } } };
        return {
          ...(query.includes("removeLabelsFromLabelable") ? { removeLabelsFromLabelable: result } : {}),
          ...(query.includes("addLabelsToLabelable") ? { addLabelsToLabelable: result } : {}),
        };
      }),
      rest: {
        issues: {
          get: vi.fn(async ({ issue_number }) => ({ data: { node_id: `I_${issue_number}`, title: "", labels: [{ name: "bug" }] } })),
          addLabels: vi.fn(async ({ issue_number, labels }) => {
            mutations.push(`add:${issue_number}:${labels.join(",")}`);
            return { data: [] };
          }),
          removeLabel: vi.fn(async ({ issue_number, name }) => {
            mutations.push(`remove:${issue_number}:${name}`);
            return {};
          }),
        },
      },
    });
    return { mutations };
  }

  it.each([
    ["add_labels", "pr_number", '"aw_later"', { labels: ["bug"] }, "add:21:bug"],
    ["remove_labels", "item_number", "aw_later", { labels: ["bug"] }, "remove:21:bug"],
    ["replace_label", "pull_number", "#AW_later", { label_to_remove: "bug", label_to_add: "done" }, "graphql:I_21"],
  ])("defers an unresolved %s %s target before its single decision and performs exactly one mutation after resolution", async (type, alias, reference, fields, expectedMutation) => {
    const { mutations } = recordingLabelMutations();
    const prepare = vi.spyOn(protocol, "prepareInvocation");
    const authorize = allow();
    const producerObservations = [];
    vi.spyOn(nativeModule, "main").mockResolvedValue(async () => {
      producerObservations.push({ authorityCalls: authorize.mock.calls.length, mutations: [...mutations] });
      return { success: true, temporaryId: "aw_later", repo: "org/repo", number: 21 };
    });
    const handlers = await loadHandlers({ create_issue: {}, [type]: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [
      { type, repo: "org/repo", [alias]: reference, ...fields },
      { type: "create_issue", title: "Later" },
    ]);
    expect(producerObservations).toEqual([{ authorityCalls: 0, mutations: [] }]);
    expect(authorize).toHaveBeenCalledOnce();
    const inputs = boundInputs(prepare, authorize);
    expect(inputs.resolvedTemporaryIds.aw_later).toEqual({ repo: "org/repo", number: 21, producerType: "create_issue" });
    expect(mutations).toEqual([expectedMutation]);
    expect(results.find(record => record.type === type)).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it("reports a permanently unresolved quoted target without requesting authorization", async () => {
    const { removals } = recordingGithub();
    const authorize = allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type: "remove_labels", issue_number: '  "#AW_later"  ', labels: ["bug"] }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(removals).toEqual([]);
    expect(results[0]).toMatchObject({
      success: false,
      deferred: true,
      result: { deferred: true, reason: "Waiting for temporary target resolution" },
      authorization: { state: "not_requested", reason_code: "execution_prevented" },
    });
    expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("still deferred - some temporary IDs remain unresolved"));
  });

  it.each(["aw_ab", "aw_abcdefghijklm", "aw_bad-id", "\"AW_later'"])("does not defer malformed target %s", async reference => {
    const { removals } = recordingGithub();
    const authorize = allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type: "remove_labels", item_number: reference, labels: ["bug"] }]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(removals).toEqual([]);
    expect(results[0]).toMatchObject({ success: false, error: expect.stringContaining("Invalid item number") });
    expect(results[0].deferred).not.toBe(true);
  });

  it("does not defer output-producing IDs, unrelated identity fields or arbitrary strings", async () => {
    const { removals } = recordingGithub();
    const authorize = allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [
      {
        type: "remove_labels",
        item_number: 21,
        labels: ["bug"],
        temporary_id: "aw_created",
        output_id: "so_aaaaaaaaaaaa",
        claim_id: "AW_claim",
        work_id: "aw_work",
        user_id: "aw_user",
        comment_id: "AW_comment",
        note: "AW_later",
        arbitrary_number: "AW_later",
      },
    ]);
    expect(authorize).toHaveBeenCalledOnce();
    expect(removals).toEqual(["org/repo#21:bug"]);
    expect(results[0]).toMatchObject({ success: true, authorization: { state: "allowed" } });
  });

  it.each([
    ["invalid labels payload", { labels: "bug" }, false],
    ["labels filtered by policy", { labels: ["enhancement", "blocked-x"] }, true],
    ["required label not present", { labels: ["bug"], required: true }, false],
  ])("performs no write when validation or policy filtering yields no operation: %s", async (_name, { labels, required }, success) => {
    const { client } = recordingGithub({ labels: [{ name: "other" }], title: "" });
    allow();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*", allowed: ["bug"], blocked: ["blocked-*"], ...(required ? { required_labels: ["triage"] } : {}) } });
    const { results } = await processMessages(handlers, [{ type: "remove_labels", item_number: 7, labels }]);
    expect(client.rest.issues.removeLabel).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success, authorization: { state: "allowed" } });
  });

  it("performs no write and never initializes the handler on denial", async () => {
    const { client } = recordingGithub();
    const factory = vi.spyOn(require("./remove_labels.cjs"), "main");
    deny();
    const handlers = await loadHandlers({ remove_labels: { authorization: requirement, target: "*" } });
    const { results } = await processMessages(handlers, [{ type: "remove_labels", item_number: 7, labels: ["bug"] }]);
    expect(factory).not.toHaveBeenCalled();
    expect(client.rest.issues.removeLabel).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, authorization: { state: "denied" } });
  });

  it.each(["create_pull_request", "create_issue"])("preserves the contract code when protected %s targets a disallowed repository", async type => {
    const authorize = deny();
    const handlers = await loadHandlers({ [type]: { authorization: requirement, allowed_repos: ["other/allowed"] } });
    const { results } = await processMessages(handlers, [{ type, title: "Test item", repo: "other/denied" }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, errorCode: "contract_target_repo", authorization: { state: "not_requested", reason_code: "target_selector_invalid" } });
  });

  it.each([
    ["global", { remove_labels: { target: "*" }, authorization: { ...requirement, source: "global" } }, true],
    ["per-output", { remove_labels: { authorization: requirement, target: "*", staged: true } }, false],
  ])("previews %s staged protected removals without authority requests or mutations", async (_name, config, globalStaged) => {
    if (globalStaged) vi.stubEnv("GH_AW_SAFE_OUTPUTS_STAGED", "true");
    const { client } = recordingGithub();
    const factory = vi.spyOn(require("./remove_labels.cjs"), "main");
    const authorize = deny();
    const handlers = await loadHandlers(config);
    const { results } = await processMessages(handlers, [{ type: "remove_labels", item_number: 7, labels: ["bug"] }]);
    expect(authorize).not.toHaveBeenCalled();
    expect(factory).not.toHaveBeenCalled();
    expect(client.rest.issues.removeLabel).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: true, staged: true, authorization: { state: "skipped_staged" } });
  });

  it.each(["create_discussion", "create_pull_request"])("filters protected staged labels without initializing %s", async type => {
    if (type === "create_pull_request") vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "warning");
    const factory = vi.spyOn(require(`./${type}.cjs`), "main");
    const handlers = await loadHandlers({ [type]: { authorization: requirement, staged: true, labels: ["workflow"], allowed_labels: ["bug"] } });
    const { results } = await processMessages(handlers, [{ type, title: "Report", body: "Summary", labels: ["deploy", "bug"] }]);
    const labels = type === "create_pull_request" ? ["workflow", "bug", "agentic-threat-detected"] : ["workflow", "bug"];
    expect(results[0]).toMatchObject({ success: true, staged: true, result: { previewInfo: { labels } } });
    expect(factory).not.toHaveBeenCalled();
  });

  it("checks the category without authorizing or mutating a staged discussion", async () => {
    const graphql = vi.fn().mockResolvedValue({ repository: { discussion: { id: "D_7", category: { name: "General" } } } });
    vi.stubGlobal("github", { graphql, rest: {} });
    const authorize = deny();
    const handlers = await loadHandlers({ close_discussion: { authorization: requirement, staged: true, required_category: "Ideas", target: "*" } });
    const { results } = await processMessages(handlers, [{ type: "close_discussion", discussion_number: 7, body: "Closing" }]);
    expect(results[0]).toMatchObject({ success: false, staged: true, error: expect.stringContaining("required category") });
    expect(graphql).toHaveBeenCalledOnce();
    expect(authorize).not.toHaveBeenCalled();
  });

  it.each(["create_issue", "create_issue_artifact", "set_issue_status"])("runs %s read-only validation for protected staged previews", async type => {
    if (type === "create_issue_artifact") vi.stubEnv("GH_AW_DETECTION_CONCLUSION", "success");
    const validatePreview = vi.fn().mockResolvedValue({ success: false, error: "invalid planning status" });
    const handler = vi.fn();
    handler.validatePreview = validatePreview;
    vi.spyOn(require(`./${type}.cjs`), "main").mockResolvedValue(handler);
    const authorize = deny();
    const config = { [type]: { authorization: requirement, staged: true } };
    if (type === "create_issue_artifact") config[type].target = "*";
    const handlers = await loadHandlers(config);
    const message = type === "create_issue_artifact" ? { artifact: { name: "analysis", body: "report" }, issue_number: 7 } : { status: "bad", planning_status: "bad" };
    const { results } = await processMessages(handlers, [{ type, ...message }]);
    expect(validatePreview).toHaveBeenCalledOnce();
    expect(handler).not.toHaveBeenCalled();
    expect(authorize).not.toHaveBeenCalled();
    expect(results[0]).toMatchObject({ success: false, staged: true, error: "invalid planning status" });
  });
});
