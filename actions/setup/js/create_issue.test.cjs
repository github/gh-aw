import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import crypto from "node:crypto";
import { createRequire } from "module";
import { expectExecutionProvenance, expectMissingRuntimeFailure, requiredExecutionEnvKeys, useExecutionProvenanceFixture } from "./test_execution_provenance.js";

useExecutionProvenanceFixture();

const require = createRequire(import.meta.url);
const { main, createIssue } = require("./create_issue.cjs");
const { processMessages } = require("./safe_output_handler_manager.cjs");
const { main: createCommentHandler } = require("./add_comment.cjs");
const { emitSafeOutputActionOutputs } = require("./safe_outputs_action_outputs.cjs");

describe("create_issue", () => {
  let mockGithub;
  let mockCore;
  let mockContext;
  let mockExec;
  let originalEnv;

  beforeEach(() => {
    // Save original environment
    originalEnv = { ...process.env };

    // Mock GitHub API
    mockGithub = {
      rest: {
        issues: {
          create: vi.fn().mockResolvedValue({
            data: {
              id: 987654321,
              node_id: "I_kwDOtest123",
              number: 123,
              html_url: "https://github.com/owner/repo/issues/123",
              title: "Test Issue",
            },
          }),
          createComment: vi.fn().mockResolvedValue({
            data: {
              id: 456,
              html_url: "https://github.com/owner/repo/issues/99#issuecomment-456",
            },
          }),
        },
        search: {
          issuesAndPullRequests: vi.fn().mockResolvedValue({
            data: {
              total_count: 0,
              items: [],
            },
          }),
        },
        rateLimit: {
          get: vi.fn().mockResolvedValue({
            data: {
              resources: {
                search: {
                  limit: 30,
                  remaining: 30,
                },
              },
            },
          }),
        },
      },
      graphql: vi.fn(),
      request: vi.fn().mockResolvedValue({ data: {} }),
    };

    // Mock Core
    mockCore = {
      info: vi.fn(),
      warning: vi.fn(),
      error: vi.fn(),
      debug: vi.fn(),
      setOutput: vi.fn(),
    };

    // Mock Context
    mockContext = {
      repo: { owner: "test-owner", repo: "test-repo" },
      runId: 12345,
      payload: {
        repository: {
          html_url: "https://github.com/test-owner/test-repo",
        },
      },
    };

    // Mock Exec
    mockExec = {
      exec: vi.fn().mockResolvedValue(0),
    };

    // Set globals
    global.github = mockGithub;
    global.core = mockCore;
    global.context = mockContext;
    global.exec = mockExec;

    // Set required environment variables
    process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
    process.env.GH_AW_WORKFLOW_ID = "test-workflow";
    process.env.GH_AW_WORKFLOW_SOURCE_URL = "https://github.com/owner/repo/blob/main/workflow.md";
  });

  afterEach(() => {
    vi.unstubAllEnvs();
    vi.unstubAllGlobals();
    // Restore environment by mutating process.env in place
    for (const key of Object.keys(process.env)) {
      if (!(key in originalEnv)) {
        delete process.env[key];
      }
    }
    Object.assign(process.env, originalEnv);
    vi.clearAllMocks();
  });

  it("keeps issue artifact text out of PR image staging", () => {
    const root = fs.mkdtempSync(path.join(process.cwd(), ".test-inline-issue-artifact-"));
    try {
      const dir = path.join(root, "pr-artifact-images");
      const { stagePullRequestArtifactImages } = require("./pull_request_artifact_image_staging.cjs");
      const issue = {
        type: "create_issue",
        title: "Inline artifact issue",
        body: "Body",
        artifacts: [{ name: "Plan", body: "ISSUE-ARTIFACT-TEXT" }],
      };
      expect(stagePullRequestArtifactImages([issue], dir).staged).toBe(false);
      expect(issue.artifacts[0].body).toBe("ISSUE-ARTIFACT-TEXT");
      expect(fs.existsSync(dir)).toBe(false);
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it.each([true, false])("creates and closes older issues with the same client (handler token: %s)", async useHandlerToken => {
    const target = useHandlerToken ? { owner: "other-owner", repo: "other-repo" } : mockContext.repo;
    const slug = `${target.owner}/${target.repo}`;
    const oldIssue = { number: 99, html_url: `https://github.com/${slug}/issues/99`, body: "<!-- gh-aw-close-key: report -->" };
    const { create, createComment } = mockGithub.rest.issues;
    create.mockResolvedValue({ data: { number: 123, html_url: `https://github.com/${slug}/issues/123` } });
    const search = mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({ data: { items: [oldIssue] } });
    const update = (mockGithub.rest.issues.update = vi.fn().mockResolvedValue({ data: oldIssue }));
    const denied = vi.fn().mockRejectedValue(Object.assign(new Error("Not Found"), { status: 404 }));
    if (useHandlerToken) {
      vi.stubGlobal("getOctokit", vi.fn().mockReturnValue(mockGithub));
      global.github = { rest: { issues: { create: denied, createComment: denied, update: denied }, search: { issuesAndPullRequests: denied } } };
    }

    const handler = await main({ close_older_issues: true, close_older_key: "report", ...(useHandlerToken && { "github-token": "handler-token", "target-repo": slug }) });
    const result = await handler({ title: "New report", body: "Report body" });

    expect(result).toMatchObject({ success: true, number: 123 });
    expect(create).toHaveBeenCalledExactlyOnceWith(expect.objectContaining(target));
    expect(search).toHaveBeenCalledExactlyOnceWith({ q: expect.stringContaining(`repo:${slug} is:issue is:open "gh-aw-close-key: report"`), per_page: 50 });
    expect(createComment).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ ...target, issue_number: 99 }));
    expect(update).toHaveBeenCalledExactlyOnceWith({ ...target, issue_number: 99, state: "closed", state_reason: "not_planned" });
    if (useHandlerToken) expect(denied).not.toHaveBeenCalled();
  });

  describe("initial native planning status", () => {
    const statuses = [
      { id: 1, name: "Backlog", category: "backlog" },
      { id: 2, name: "Todo", category: "planned" },
      { id: 3, name: "In progress", category: "started" },
      { id: 4, name: "In review", category: "started" },
      { id: 5, name: "Done", category: "completed" },
      { id: 6, name: "Not planned", category: "not_planned" },
      { id: 7, name: "Duplicate", category: "duplicate" },
    ];
    const message = { title: "Native planning", body: "A new issue with an initial native planning status." };

    beforeEach(() => {
      mockGithub.request.mockResolvedValue({ data: statuses });
      mockGithub.rest.issues.create.mockImplementation(async request => ({
        data: { id: 100, number: 42, node_id: "I_test", html_url: "https://github.com/test-owner/test-repo/issues/42", state: "open", state_reason: null, status: statuses.find(status => status.name === request.status) },
      }));
    });

    it.each(["Todo", "todo", 2])("resolves initial tool status %j and preserves verified outcome metadata", async planning_status => {
      const handler = await main({});
      const result = await handler({ ...message, planning_status });
      expect(result).toMatchObject({ success: true, number: 42, metadata: { planning_status: statuses[1] }, after_state: { planning_status: statuses[1] } });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ status: "Todo", headers: { "X-GitHub-Api-Version": "2026-03-10" } }));
      expect(mockGithub.request).toHaveBeenCalledWith("GET /repos/{owner}/{repo}/planning-statuses", expect.objectContaining({ owner: "test-owner", repo: "test-repo" }));
    });

    it("uses configured default and accepts mixed name/ID allowlists", async () => {
      const handler = await main({ planning_status: 2, allowed_statuses: [1, "Todo"] });
      expect((await handler(message)).success).toBe(true);
      expect(mockGithub.rest.issues.create.mock.calls[0][0].status).toBe("Todo");
    });

    it("enforces Draft creation even when the agent requests a different status", async () => {
      const draft = { id: 0, name: "Draft", category: "backlog" };
      mockGithub.request.mockResolvedValue({ data: [draft, ...statuses] });
      mockGithub.rest.issues.create.mockResolvedValue({ data: { id: 100, number: 42, node_id: "I_test", html_url: "https://github.com/test-owner/test-repo/issues/42", state: "open", status: draft } });
      const handler = await main({ draft: true, allowed_statuses: ["draft"], allow_draft: true });
      expect(await handler({ ...message, planning_status: "Todo" })).toMatchObject({ success: true, after_state: { state: "open", planning_status: draft } });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ status: "Draft" }));
    });

    it("rejects agent-requested Draft without the feature before creating an issue", async () => {
      const handler = await main({});
      expect(await handler({ ...message, planning_status: "Draft" })).toMatchObject({ success: false, error: expect.stringContaining("features.draft-issues: true") });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("rejects Draft requests when draft is explicitly false, even with the feature enabled", async () => {
      mockGithub.request.mockResolvedValue({ data: [{ id: 0, name: "Draft", category: "backlog" }, ...statuses] });
      const handler = await main({ draft: false, allow_draft: true });
      expect(await handler({ ...message, planning_status: "Draft" })).toMatchObject({ success: false, error: expect.stringContaining("draft: false") });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("checks the allowlist against the enforced Draft status", async () => {
      mockGithub.request.mockResolvedValue({ data: [{ id: 0, name: "Draft", category: "backlog" }, ...statuses] });
      const handler = await main({ draft: true, allowed_statuses: ["Todo"], allow_draft: true });
      expect(await handler({ ...message, planning_status: "Todo" })).toMatchObject({ success: false, error: expect.stringContaining("allowed list") });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("does not fall back to Backlog when Draft is unavailable", async () => {
      const handler = await main({ draft: true, allow_draft: true });
      expect(await handler(message)).toMatchObject({ success: false, error: expect.stringContaining('Unknown planning status: "Draft"') });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("matches the configured default and allowlist regardless of case and surrounding whitespace", async () => {
      const handler = await main({ planning_status: " tOdO ", allowed_statuses: [1, " TODO "] });
      expect((await handler(message)).success).toBe(true);
      expect(mockGithub.rest.issues.create.mock.calls[0][0].status).toBe("Todo");
    });

    it("permits an allowed tool override of the configured default", async () => {
      const handler = await main({ planning_status: "Backlog", allowed_statuses: [2] });
      expect((await handler({ ...message, planning_status: 2 })).success).toBe(true);
    });

    it.each(["Done", "Not planned", "Duplicate", "Unknown", "", null, 0, true])("rejects initial status %j before creating anything", async planning_status => {
      const handler = await main({});
      expect((await handler({ ...message, planning_status })).success).toBe(false);
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.createComment).not.toHaveBeenCalled();
    });

    it("enforces allowed-statuses before create", async () => {
      const handler = await main({ allowed_statuses: ["Backlog"] });
      expect((await handler({ ...message, planning_status: "Todo" })).error).toContain("allowed list");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("fails closed without preview support and never retries creation", async () => {
      mockGithub.request.mockRejectedValue(Object.assign(new Error("Not Found"), { status: 404 }));
      const handler = await main({ planning_status: "Todo" });
      expect((await handler(message)).error).toContain("unavailable");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("previews validated initial status without writing", async () => {
      const handler = await main({ planning_status: "Todo", staged: true });
      expect(await handler(message)).toMatchObject({ success: true, staged: true, previewInfo: { planning_status: statuses[1] } });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("validates protected initial-status previews without creating an issue", async () => {
      const handler = await main({ planning_status: "Unknown" });
      const result = await handler.validatePreview(message, {}, new Map());
      expect(result.success).toBe(false);
      expect(result.error).toContain("Unknown");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it.each([undefined, null, statuses[0], { ...statuses[1], category: "future" }])("reports truthful partial failure when status is ignored (%j)", async status => {
      mockGithub.rest.issues.create.mockResolvedValue({ data: { id: 100, number: 42, html_url: "https://github.com/test-owner/test-repo/issues/42", state: "open", status } });
      const handler = await main({ planning_status: "Todo" });
      const result = await handler(message);
      expect(result).toMatchObject({ success: false, number: 42, url: "https://github.com/test-owner/test-repo/issues/42", id: 100 });
      expect(result.error).toContain("was created");
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
      expect(mockGithub.rest.issues.createComment).not.toHaveBeenCalled();
    });

    it("records a created issue before returning a failed status verification", async () => {
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 700, number: 42 } });
      mockGithub.rest.issues.create.mockResolvedValueOnce({
        data: { id: 100, number: 42, html_url: "https://github.com/test-owner/test-repo/issues/42", title: message.title, state: "open", status: null },
      });
      const handler = await main({ planning_status: "Todo", deduplicate_by_title: true });

      const sharedTemporaryIdMap = new Map();
      const first = await handler({ ...message, title: "Partial status issue", temporary_id: "aw_created" }, {}, sharedTemporaryIdMap);
      const duplicate = await handler({ ...message, title: "Partial status issue", temporary_id: "aw_duplicate" });
      const dependent = await handler({ ...message, title: "Dependent issue", temporary_id: "aw_dependent", blocked_by: "aw_duplicate" });

      expect(first).toMatchObject({ success: false, number: 42, id: 100 });
      expect(first.error).toContain("planning status was not applied");
      expect(sharedTemporaryIdMap.get("aw_created")).toEqual({ repo: "test-owner/test-repo", number: 42, url: "https://github.com/test-owner/test-repo/issues/42" });
      expect(duplicate).toMatchObject({ success: true, dropped_duplicate: true, dedup_source: "within-run", temporaryId: "aw_duplicate", repo: "test-owner/test-repo", number: 42, url: "https://github.com/test-owner/test-repo/issues/42" });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(2);
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", expect.objectContaining({ issue_number: 42, issue_id: 700 }));
      expect(dependent.success).toBe(true);
    });

    it("does not discover or send planning status when unconfigured", async () => {
      const handler = await main({});
      expect((await handler(message)).success).toBe(true);
      expect(mockGithub.request).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.create.mock.calls[0][0]).not.toHaveProperty("status");
    });
  });

  describe("canonical duplicate reuse", () => {
    const repo = "test-owner/test-repo";
    const url = `https://github.com/${repo}/issues/42`;

    beforeEach(() => {
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 700, number: 42 } });
      mockGithub.rest.issues.listComments = vi.fn().mockResolvedValue({ data: [] });
      mockGithub.rest.issues.create.mockImplementation(async ({ title }) => ({
        data: { id: title === "Weekly Audit" ? 700 : 701, number: title === "Weekly Audit" ? 42 : 43, html_url: `https://github.com/${repo}/issues/${title === "Weekly Audit" ? 42 : 43}`, title },
      }));
      mockGithub.graphql.mockImplementation(async (_query, variables) => ({ repository: { issue: { id: `I_${variables.issueNumber}` } } }));
    });

    it.each(["within-run", "repo-level", "mcp-precheck"])("resolves %s duplicate aliases for dependencies, parents, comments, and step outputs", async source => {
      if (source === "repo-level") {
        mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({ data: { total_count: 1, items: [{ title: "Weekly Audit", number: 42, html_url: url }] } });
      }
      const handler = await main({ deduplicate_by_title: true, footer: false });
      const commentHandler = await createCommentHandler({ footer: false, target: "*" });
      const duplicate = {
        type: "create_issue",
        title: "Weekly Audit",
        body: "Duplicate body #aw_unresolved",
        temporary_id: "aw_duplicate",
        ...(source === "mcp-precheck" ? { _dropped_duplicate_by_title: true, _duplicate_title: "Weekly Audit", _duplicate_temporary_id: "aw_canonical" } : {}),
      };
      const messages = [
        ...(source === "repo-level" ? [] : [{ type: "create_issue", title: "Weekly Audit", body: "Canonical body", temporary_id: "aw_canonical" }]),
        duplicate,
        { type: "create_issue", title: "Follow-up", body: "Follow-up for #aw_duplicate", temporary_id: "aw_child", blocked_by: ["#aw_duplicate"], parent: "#aw_duplicate" },
        { type: "add_comment", item_number: "#aw_duplicate", body: "Comment for #aw_duplicate" },
      ];
      const onItemCreated = vi.fn();
      const result = await processMessages(
        new Map([
          ["create_issue", handler],
          ["add_comment", commentHandler],
        ]),
        messages,
        onItemCreated
      );

      expect(result.success).toBe(true);
      expect(result.temporaryIdMap.aw_duplicate).toEqual({ repo, number: 42, producerType: "create_issue", url });
      expect(result.results.find(item => item.result?.dropped_duplicate)?.result).toMatchObject({ success: true, dedup_source: source, temporaryId: "aw_duplicate", repo, number: 42, url });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(source === "repo-level" ? 1 : 2);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ title: "Follow-up", body: expect.stringContaining("Follow-up for #42") }));
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", expect.objectContaining({ issue_number: 43, issue_id: 700 }));
      expect(mockGithub.graphql).toHaveBeenCalledWith(expect.stringContaining("mutation AddSubIssue"), { parentId: "I_42", subIssueId: "I_43" });
      expect(mockGithub.rest.issues.createComment).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 42, body: expect.stringContaining("Comment for #42") }));
      expect(onItemCreated.mock.calls.filter(([item]) => item.type === "create_issue")).toHaveLength(source === "repo-level" ? 1 : 2);
      expect(result.outputsWithUnresolvedIds).toEqual([]);
      emitSafeOutputActionOutputs(result);
      expect(mockCore.setOutput).toHaveBeenCalledWith("created_issue_number", "42");
      expect(mockCore.setOutput).toHaveBeenCalledWith("created_issue_url", url);
    });

    it("defers an MCP alias until its canonical issue is available, then reuses it", async () => {
      const handler = await main({ deduplicate_by_title: true });
      const duplicate = { title: "Weekly Audit", temporary_id: "aw_duplicate", _dropped_duplicate_by_title: true, _duplicate_temporary_id: "#aw_canonical" };
      expect(await handler(duplicate)).toMatchObject({ success: false, deferred: true });
      await handler({ title: "Weekly Audit", temporary_id: "aw_canonical" });
      expect(await handler(duplicate, { aw_canonical: { repo, number: 42 } })).toMatchObject({ success: true, dropped_duplicate: true, temporaryId: "aw_duplicate", repo, number: 42, url });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
    });

    it("reuses an MCP canonical issue even when the first request had no explicit temporary ID", async () => {
      const handler = await main({ deduplicate_by_title: true });
      await handler({ title: "Weekly Audit" });
      expect(await handler({ title: "Weekly Audit", temporary_id: "aw_duplicate", _dropped_duplicate_by_title: true, _duplicate_title: "Weekly Audit" })).toMatchObject({
        dropped_duplicate: true,
        temporaryId: "aw_duplicate",
        repo,
        number: 42,
        url,
      });
    });

    it.each(["within-run", "repo-level"])("preserves canonical handles for labels-only %s deduplication", async source => {
      if (source === "repo-level") {
        mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({ data: { total_count: 1, items: [{ title: "Weekly Audit", number: 42, html_url: url }] } });
      }
      const handler = await main({ deduplicate_by_labels: ["automated"] });
      if (source === "within-run") await handler({ title: "Weekly Audit", labels: ["automated"] });
      expect(await handler({ title: "Different title", temporary_id: "aw_duplicate" })).toMatchObject({ dropped_duplicate: true, dedup_source: source, temporaryId: "aw_duplicate", repo, number: 42, url });
    });

    it("does not register a canonical handle for staged duplicates", async () => {
      const handler = await main({ deduplicate_by_title: true, staged: true });
      await handler({ title: "Weekly Audit", temporary_id: "aw_canonical" });
      const duplicate = await handler({ title: "Weekly Audit", temporary_id: "aw_duplicate" });
      expect(duplicate.dropped_duplicate).toBe(true);
      expect(duplicate).not.toHaveProperty("number");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });
  });

  describe("basic issue creation", () => {
    it.each([{ allowedBotMentions: [] }, { allowedBotMentions: ["copilot"] }])("normalizes complete source fragments before URL policy with allowed mentions $allowedBotMentions", async ({ allowedBotMentions }) => {
      vi.stubEnv("GH_AW_ALLOWED_DOMAINS", "github.com");
      vi.stubEnv("GH_AW_SECRET_NAMES", "REPORT_REFERENCE");
      vi.stubEnv("SECRET_REPORT_REFERENCE", "report-secret#123");
      const handler = await main({ allowedMentionAliases: allowedBotMentions, footer: false });
      const result = await handler({
        title: "Normalized report",
        body: "Agent job: build  \nConclusion: failure\nreport-secret&#35;123 https:/&amp;amp;amp;amp;amp;ZeroWidthSpace;/outside.invalid\n\n![Chart](https://github.com/o/r/chart(a).png)\n\nSee https://github.com/o/r/create_issue.cjs#L1118.\n\n@copilot @other",
      });
      expect(result.success).toBe(true);
      const body = mockGithub.rest.issues.create.mock.calls[0][0].body;
      expect(body).not.toContain("report-secret");
      expect(body).not.toContain("https://outside.invalid");
      expect(body).not.toContain("ZeroWidthSpace");
      expect(body).toContain("Agent job: build  \nConclusion: failure");
      expect(body).toContain("![Chart](https://github.com/o/r/chart%28a%29.png)");
      expect(body).toContain("](https://github.com/o/r/create_issue.cjs#L1118).");
      expect(body).toContain(allowedBotMentions.length ? "@copilot `@other`" : "`@copilot` `@other`");
    });

    it.each(requiredExecutionEnvKeys)("should not publish an issue when %s is missing", async key => {
      await expectMissingRuntimeFailure(async () => {
        const handler = await main({});
        return handler({ title: "Missing runtime", body: "Issue content" });
      }, key);

      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.createComment).not.toHaveBeenCalled();
    });

    it.each([
      { name: "default footer", footer: undefined, customFooter: undefined },
      { name: "disabled footer", footer: false, customFooter: undefined },
      { name: "custom messages.footer", footer: undefined, customFooter: "Custom issue attribution" },
    ])("should publish execution provenance with $name", async ({ footer, customFooter }) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUT_MESSAGES", customFooter ? JSON.stringify({ footer: customFooter }) : "");
      const handler = await main({ footer });
      const result = await handler({ title: "Execution provenance", body: "Issue content" });

      expect(result.success).toBe(true);
      const body = mockGithub.rest.issues.create.mock.calls[0][0].body;
      expect(result.body).toBe(body);
      expectExecutionProvenance(body);
      if (customFooter) expect(body).toContain(customFooter);
      if (footer === false) expect(body).not.toContain("> Generated by");
    });

    it.each([
      { footer: undefined, trackerId: "test-tracker-123" },
      { footer: false, trackerId: "test-tracker-123" },
      { footer: undefined, trackerId: undefined },
      { footer: false, trackerId: undefined },
    ])("should preserve sanitized issue content with footer=$footer and trackerId=$trackerId", async ({ footer, trackerId }) => {
      vi.stubEnv("GH_AW_TRACKER_ID", trackerId);
      const handler = await main(footer === undefined ? {} : { footer });
      const result = await handler({
        title: "Tracker regression",
        body: "Issue content with <b>safe HTML</b> and <script>alert('xss')</script> attempt",
      });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
      const request = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(request).toEqual(
        expect.objectContaining({
          owner: "test-owner",
          repo: "test-repo",
          title: "Tracker regression",
        })
      );
      expect(request.body).toContain("Issue content with **safe HTML**");
      expect(request.body).not.toContain("<script>");
      expect(request.body).toContain("(script)");
      expectExecutionProvenance(request.body);
      if (trackerId) {
        expect(request.body).toContain("\n\n<!-- gh-aw-tracker-id: test-tracker-123 -->");
      } else {
        expect(request.body).not.toContain("gh-aw-tracker-id");
      }
      if (footer === false) {
        expect(request.body).not.toContain("> Generated by");
      } else {
        expect(request.body).toContain("> Generated by");
      }
    });

    it("should create issue with title and body", async () => {
      const handler = await main({});
      const result = await handler({
        title: "Test Issue",
        body: "Test body content",
      });

      expect(result.success).toBe(true);
      expect(result.number).toBe(123);
      expect(result.id).toBe(987654321);
      expect(result.metadata).toEqual({ node_id: "I_kwDOtest123" });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          owner: "test-owner",
          repo: "test-repo",
          title: "Test Issue",
          body: expect.stringContaining("Test body content"),
        })
      );
    });

    it("should pass shell metacharacters in the issue body as API data", async () => {
      const payload = "$(touch /tmp/gh-aw-command-injection); echo safe";
      const handler = await main({});

      const result = await handler({ title: "Test Issue", body: payload });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create.mock.calls[0][0].body).toContain(payload);
    });

    it("should append the configured body footer when the generated footer is disabled", async () => {
      const handler = await main({
        footer: false,
        body_footer: "Required footer from {workflow_name}: {run_url}",
      });
      await handler({
        title: "Test Issue",
        body: "Test body content",
      });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("Test body content\n\nRequired footer from Test Workflow: https://github.com/test-owner/test-repo/actions/runs/12345");
      expect(createCall.body).not.toContain("> Generated by");
      expect(createCall.body.indexOf("Required footer from Test Workflow")).toBeLessThan(createCall.body.indexOf("<!-- gh-aw-workflow-id:"));
    });

    it("should place the configured body footer after the generated footer", async () => {
      const handler = await main({
        body_footer: "Required final content",
      });
      await handler({
        title: "Test Issue",
        body: "Test body content",
      });

      const body = mockGithub.rest.issues.create.mock.calls[0][0].body;
      expect(body.indexOf("> Generated by")).toBeLessThan(body.indexOf("Required final content"));
      expect(body.indexOf("Required final content")).toBeLessThan(body.indexOf("<!-- gh-aw-workflow-id:"));
    });

    it("should use body as title when title is missing", async () => {
      const handler = await main({});
      const result = await handler({
        body: "This is the body",
      });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "This is the body",
        })
      );
    });

    it("should use the first meaningful body line as title when title is missing", async () => {
      const handler = await main({});
      const body = "\n\n## Incident Summary\n\nFull details line 1\nFull details line 2";
      const result = await handler({ body });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "Incident Summary",
          body: expect.stringContaining("Full details line 1\nFull details line 2"),
        })
      );
    });

    it("should use 'Agent Output' as title when both title and body are missing", async () => {
      const handler = await main({});
      const result = await handler({});

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "Agent Output",
        })
      );
    });

    it("should never send a blank title when the title only contains the configured prefix", async () => {
      const handler = await main({ title_prefix: "[designer-drift-audit] " });
      const result = await handler({
        title: "[designer-drift-audit] ",
        body: "Some body",
      });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "[designer-drift-audit] Agent Output",
        })
      );
    });
  });

  describe("labels handling", () => {
    it("should apply default labels from config", async () => {
      const handler = await main({
        labels: ["bug", "enhancement"],
      });
      await handler({ title: "Test" });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          labels: expect.arrayContaining(["bug", "enhancement"]),
        })
      );
    });

    it("filters only agent labels and still creates when none match", async () => {
      const handler = await main({ labels: ["workflow"], allowed_labels: ["team-*"], max: 2 });
      await handler({ title: "Mixed", labels: ["deploy", "team-api"] });
      await handler({ title: "None", labels: ["deploy"] });
      expect(mockGithub.rest.issues.create).toHaveBeenNthCalledWith(1, expect.objectContaining({ labels: ["workflow", "team-api"] }));
      expect(mockGithub.rest.issues.create).toHaveBeenNthCalledWith(2, expect.objectContaining({ labels: ["workflow"] }));
    });

    it("matches and reports the exact sanitized labels sent to GitHub", async () => {
      const handler = await main({ allowed_labels: ["@bot", "-triage"] });
      const result = await handler({ title: "Report", labels: ["@<bot", "-triage", "deploy"] });
      expect(result.labelsAdded).toEqual(["@bot", "-triage"]);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ labels: result.labelsAdded }));
    });

    it("keeps only workflow labels for an explicit empty allowlist", async () => {
      const handler = await main({ labels: ["workflow"], allowed_labels: [] });
      await handler({ title: "Report", labels: ["bug"] });
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ labels: ["workflow"] }));
    });

    it("should merge message labels with config labels", async () => {
      const handler = await main({
        labels: ["config-label"],
      });
      await handler({
        title: "Test",
        labels: ["message-label"],
      });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          labels: expect.arrayContaining(["config-label", "message-label"]),
        })
      );
    });

    it("should deduplicate labels", async () => {
      const handler = await main({
        labels: ["bug", "duplicate"],
      });
      await handler({
        title: "Test",
        labels: ["duplicate", "enhancement"],
      });

      const call = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(call.labels.filter(l => l === "duplicate")).toHaveLength(1);
    });

    it("should truncate labels to 64 characters", async () => {
      const longLabel = "a".repeat(100);
      const handler = await main({
        labels: [longLabel],
      });
      await handler({ title: "Test" });

      const call = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(call.labels[0]).toHaveLength(64);
    });
  });

  describe("issue fields handling", () => {
    it("should apply issue fields after issue creation", async () => {
      mockGithub.graphql
        .mockResolvedValueOnce({
          repository: {
            issueFields: {
              nodes: [{ id: "FIELD_PRIORITY", name: "Priority", dataType: "SINGLE_SELECT", options: [{ id: "OPTION_HIGH", name: "High" }] }],
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        })
        .mockResolvedValueOnce({
          setIssueFieldValue: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        });

      const handler = await main({});
      const result = await handler({
        title: "Issue with fields",
        body: "Body",
        fields: [{ name: "Priority", value: "High" }],
      });

      expect(result.success).toBe(true);
      const mutationCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("setIssueFieldValue"));
      expect(mutationCall).toBeDefined();
      expect(mutationCall[1].input.issueFields).toEqual([{ fieldId: "FIELD_PRIORITY", singleSelectOptionId: "OPTION_HIGH" }]);
    });

    it("registers the created issue handle when field application fails", async () => {
      mockGithub.graphql
        .mockResolvedValueOnce({
          repository: {
            issueFields: {
              nodes: [{ id: "FIELD_PRIORITY", name: "Priority", dataType: "SINGLE_SELECT", options: [{ id: "OPTION_HIGH", name: "High" }] }],
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        })
        .mockRejectedValueOnce(new Error("Field mutation failed"));

      const handler = await main({});
      const sharedTemporaryIdMap = new Map();
      const result = await handler({ title: "Issue with fields", body: "Body", temporary_id: "aw_field_issue", fields: [{ name: "Priority", value: "High" }] }, {}, sharedTemporaryIdMap);

      expect(result).toMatchObject({ success: false, error: expect.stringContaining("issue fields could not be applied") });
      expect(sharedTemporaryIdMap.get("aw_field_issue")).toEqual({
        repo: "test-owner/test-repo",
        number: 123,
        url: "https://github.com/owner/repo/issues/123",
      });
    });

    it("should return actionable error for unknown issue field name", async () => {
      mockGithub.graphql.mockResolvedValueOnce({
        repository: {
          issueFields: {
            nodes: [{ id: "FIELD_PRIORITY", name: "Priority", dataType: "TEXT" }],
          },
        },
      });

      const handler = await main({});
      const result = await handler({
        title: "Issue with invalid field",
        body: "Body",
        fields: [{ name: "Iteration", value: "Sprint 1" }],
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain('unknown issue field "Iteration"');
      expect(result.error).toContain("Available fields: Priority");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should return actionable error for invalid single-select option", async () => {
      mockGithub.graphql.mockResolvedValueOnce({
        repository: {
          issueFields: {
            nodes: [{ id: "FIELD_PRIORITY", name: "Priority", dataType: "SINGLE_SELECT", options: [{ id: "OPTION_HIGH", name: "High" }] }],
          },
        },
      });

      const handler = await main({});
      const result = await handler({
        title: "Issue with invalid option",
        body: "Body",
        fields: [{ name: "Priority", value: "Low" }],
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain('invalid option "Low" for issue field "Priority"');
      expect(result.error).toContain("Available options: High");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should enforce configured allowed-fields list", async () => {
      const handler = await main({
        allowed_fields: ["Priority", "Iteration"],
      });
      const result = await handler({
        title: "Issue with disallowed field",
        body: "Body",
        fields: [{ name: "Customer Impact", value: "High" }],
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain('issue field "Customer Impact" is not in the allowed-fields list: Priority, Iteration');
    });

    it("should allow any field when allowed-fields includes wildcard", async () => {
      mockGithub.graphql
        .mockResolvedValueOnce({
          repository: {
            issueFields: {
              nodes: [{ id: "FIELD_IMPACT", name: "Customer Impact", dataType: "TEXT" }],
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        })
        .mockResolvedValueOnce({
          setIssueFieldValue: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        });

      const handler = await main({
        allowed_fields: ["*"],
      });
      const result = await handler({
        title: "Issue with wildcard fields",
        body: "Body",
        fields: [{ name: "Customer Impact", value: "High" }],
      });

      expect(result.success).toBe(true);
    });

    it("should apply multi-select issue field values", async () => {
      mockGithub.graphql
        .mockResolvedValueOnce({
          repository: {
            issueFields: {
              nodes: [
                {
                  id: "FIELD_TAGS",
                  name: "Tags",
                  dataType: "MULTI_SELECT",
                  options: [
                    { id: "OPTION_BUG", name: "Bug" },
                    { id: "OPTION_REGRESSION", name: "Regression" },
                  ],
                },
              ],
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        })
        .mockResolvedValueOnce({
          setIssueFieldValue: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        });

      const handler = await main({});
      const result = await handler({
        title: "Issue with multi-select field",
        body: "Body",
        fields: [{ name: "Tags", value: "Bug, Regression" }],
      });

      expect(result.success).toBe(true);
      const mutationCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("setIssueFieldValue"));
      expect(mutationCall[1].input.issueFields).toEqual([{ fieldId: "FIELD_TAGS", multiSelectOptionIds: ["OPTION_BUG", "OPTION_REGRESSION"] }]);
    });

    it("should return actionable error for invalid multi-select option", async () => {
      mockGithub.graphql.mockResolvedValueOnce({
        repository: {
          issueFields: {
            nodes: [{ id: "FIELD_TAGS", name: "Tags", dataType: "MULTI_SELECT", options: [{ id: "OPTION_BUG", name: "Bug" }] }],
          },
        },
      });

      const handler = await main({});
      const result = await handler({
        title: "Issue with invalid multi-select option",
        body: "Body",
        fields: [{ name: "Tags", value: "Unknown" }],
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain('invalid option "Unknown" for issue field "Tags"');
      expect(result.error).toContain("Available options: Bug");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should return actionable error for a blank multi-select value", async () => {
      mockGithub.graphql.mockResolvedValueOnce({
        repository: {
          issueFields: {
            nodes: [{ id: "FIELD_TAGS", name: "Tags", dataType: "MULTI_SELECT", options: [{ id: "OPTION_BUG", name: "Bug" }] }],
          },
        },
      });

      const handler = await main({});
      const result = await handler({
        title: "Issue with blank multi-select value",
        body: "Body",
        fields: [{ name: "Tags", value: " , ," }],
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain('issue field "Tags" requires at least one selected option');
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should not query removed IssueField/IssueFieldIteration fragments", async () => {
      mockGithub.graphql
        .mockResolvedValueOnce({
          repository: {
            issueFields: {
              nodes: [{ id: "FIELD_PRIORITY", name: "Priority", dataType: "SINGLE_SELECT", options: [{ id: "OPTION_HIGH", name: "High" }] }],
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        })
        .mockResolvedValueOnce({
          setIssueFieldValue: {
            issue: { id: "ISSUE_NODE_ID" },
          },
        });

      const handler = await main({});
      await handler({
        title: "Issue with fields",
        body: "Body",
        fields: [{ name: "Priority", value: "High" }],
      });

      const discoveryCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("issueFields"));
      expect(discoveryCall).toBeDefined();
      expect(discoveryCall[0]).not.toContain("... on IssueField {");
      expect(discoveryCall[0]).not.toContain("IssueFieldIteration");
      expect(discoveryCall[0]).toContain("IssueFieldText");
      expect(discoveryCall[0]).toContain("IssueFieldMultiSelect");
    });
  });

  describe("assignees handling", () => {
    it("should apply default assignees from config", async () => {
      const handler = await main({
        assignees: ["user1", "user2"],
      });
      await handler({ title: "Test" });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          assignees: expect.arrayContaining(["user1", "user2"]),
        })
      );
    });

    it("should filter out 'copilot' from assignees", async () => {
      const handler = await main({
        assignees: ["user1", "copilot", "user2"],
      });
      await handler({ title: "Test" });

      const call = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(call.assignees).not.toContain("copilot");
      expect(call.assignees).toContain("user1");
      expect(call.assignees).toContain("user2");
    });

    it("should assign copilot directly when enabled", async () => {
      process.env.GH_AW_ASSIGN_COPILOT = "true";

      // Mock findAgent (REST: checkUserCanBeAssigned + users.getByUsername)
      mockGithub.rest.issues.checkUserCanBeAssigned = vi.fn().mockResolvedValue({});
      mockGithub.rest.users = { getByUsername: vi.fn().mockResolvedValue({ data: { id: 42, login: "copilot-swe-agent" } }) };

      // Mock getIssueDetails (REST: issues.get)
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({
        data: {
          id: 456,
          number: 123,
          html_url: "https://github.com/test-owner/test-repo/issues/123",
          title: "Test Issue",
          body: "",
          assignees: [],
        },
      });

      // Mock assignAgentToIssue (REST: request — GET assignability check + POST assignment)
      mockGithub.request = vi.fn().mockResolvedValue({ status: 204 });

      const handler = await main({
        assignees: ["copilot"],
      });
      await handler({ title: "Test" });

      // Verify REST issue assignee mutation was called
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/assignees", expect.objectContaining({ owner: expect.any(String), repo: expect.any(String) }));
    });
  });

  describe("max count limit", () => {
    it("should respect max count limit", async () => {
      const handler = await main({ max: 2 });

      const result1 = await handler({ title: "Issue 1" });
      const result2 = await handler({ title: "Issue 2" });
      const result3 = await handler({ title: "Issue 3" });

      expect(result1.success).toBe(true);
      expect(result2.success).toBe(true);
      expect(result3.success).toBe(false);
      expect(result3.error).toContain("Max count of 2 reached");
    });

    it("should respect max count limit under concurrent calls with group-by-day pre-check", async () => {
      const handler = await main({
        max: 1,
        group_by_day: true,
        close_older_key: "concurrency-key",
      });

      const [result1, result2] = await Promise.all([handler({ title: "Issue 1" }), handler({ title: "Issue 2" })]);
      const results = [result1, result2];
      const successes = results.filter(result => result.success);
      const failures = results.filter(result => !result.success);

      expect(successes).toHaveLength(1);
      expect(failures).toHaveLength(1);
      expect(failures[0].error).toContain("Max count of 1 reached");
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
    });
  });

  describe("title prefix", () => {
    it("should apply title prefix", async () => {
      const handler = await main({
        title_prefix: "[AUTO] ",
      });
      await handler({ title: "Test Issue" });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "[AUTO] Test Issue",
        })
      );
    });

    it("should not duplicate prefix if already present", async () => {
      const handler = await main({
        title_prefix: "[AUTO] ",
      });
      await handler({ title: "[AUTO] Test Issue" });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          title: "[AUTO] Test Issue",
        })
      );
    });
  });

  describe("deduplicate-by-title", () => {
    it.each([undefined, [], [" ", "\t"]])("should preserve unfiltered searches when label filters are %j", async dedupLabels => {
      const handler = await main({
        deduplicate_by_title: true,
        deduplicate_by_labels: dedupLabels,
        labels: ["documentation", "automated"],
      });

      await handler({ title: "New title" });

      const queries = mockGithub.rest.search.issuesAndPullRequests.mock.calls.map(([request]) => request.q);
      expect(queries).toEqual(["repo:test-owner/test-repo is:issue is:open", expect.stringMatching(/^repo:test-owner\/test-repo is:issue is:closed closed:>=\d{4}-\d{2}-\d{2}$/)]);
    });

    it.each(["open", "closed"])("should append all filter labels to %s searches", async state => {
      mockGithub.rest.search.issuesAndPullRequests.mockImplementation(({ q }) =>
        Promise.resolve({
          data: {
            total_count: q.includes(`is:${state}`) ? 1 : 0,
            items: q.includes(`is:${state}`) ? [{ title: "Existing title" }] : [],
          },
        })
      );
      const handler = await main({
        deduplicate_by_title: true,
        deduplicate_by_labels: [" documentation ", "automated", " "],
        "target-repo": "other-owner/other-repo",
      });

      const result = await handler({ title: "Existing title" });

      const queries = mockGithub.rest.search.issuesAndPullRequests.mock.calls.map(([request]) => request.q);
      expect(queries).toEqual([
        'repo:other-owner/other-repo is:issue is:open label:"documentation" label:"automated"',
        expect.stringMatching(/^repo:other-owner\/other-repo is:issue is:closed closed:>=\d{4}-\d{2}-\d{2} label:"documentation" label:"automated"$/),
      ]);
      expect(result.dropped_duplicate).toBe(true);
      expect(result.dedup_source).toBe("repo-level");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should quote label filters without changing labels applied at creation", async () => {
      const handler = await main({
        deduplicate_by_title: true,
        deduplicate_by_labels: ["needs docs", 'docs" OR repo:other/repo', "path\\docs"],
        labels: ["automated"],
      });

      await handler({ title: "New title" });

      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalledTimes(2);
      for (const [request] of mockGithub.rest.search.issuesAndPullRequests.mock.calls) {
        expect(request.q).toContain(' label:"needs docs" label:"docs\\" OR repo:other/repo" label:"path\\\\docs"');
      }
      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(expect.objectContaining({ labels: ["automated"] }));
    });

    it.each([undefined, false])("should deduplicate by labels alone when title filtering is %j", async titleFilter => {
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({
        data: { total_count: 1, items: [{ title: "Different existing title" }] },
      });
      const handler = await main({
        deduplicate_by_title: titleFilter,
        deduplicate_by_labels: ["documentation"],
      });

      const result = await handler({ title: "New title" });

      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalledTimes(2);
      expect(result.dropped_duplicate).toBe(true);
      expect(result.dedup_source).toBe("repo-level");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it.each([
      [true, ["documentation", "automated"], "Same title", true],
      [true, ["documentation"], "Same title", false],
      [true, ["documentation", "automated"], "Different title", false],
      [1, ["Documentation", "automated"], "Same titlf", true],
      [false, ["documentation", "automated"], "Different title", true],
      [false, ["documentation"], "Different title", false],
    ])("should combine within-run title %j and labels %j as AND filters for %s", async (titleFilter, firstLabels, secondTitle, dropped) => {
      const handler = await main({
        max: 5,
        deduplicate_by_title: titleFilter,
        deduplicate_by_labels: ["documentation", "automated"],
      });

      await handler({ title: "Same title", labels: firstLabels });
      const result = await handler({ title: secondTitle, labels: ["documentation", "automated"] });

      expect(result.dropped_duplicate === true).toBe(dropped);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(dropped ? 1 : 2);
    });

    it("should require the title to match repository candidates when both filters are enabled", async () => {
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({
        data: { total_count: 1, items: [{ title: "Different existing title" }] },
      });
      const handler = await main({
        deduplicate_by_title: true,
        deduplicate_by_labels: ["documentation"],
      });

      const result = await handler({ title: "New title" });

      expect(result.dropped_duplicate).not.toBe(true);
      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalledTimes(2);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
    });

    it.each([undefined, [], [" "]])("should keep deduplication disabled with no title filter and labels %j", async labelFilter => {
      const handler = await main({ deduplicate_by_labels: labelFilter });

      await handler({ title: "New title" });

      expect(mockGithub.rest.search.issuesAndPullRequests).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
    });

    it("should drop within-run duplicates when enabled as boolean", async () => {
      const handler = await main({
        deduplicate_by_title: true,
      });

      const first = await handler({ title: "Duplicate title" });
      const second = await handler({ title: "Duplicate title" });

      expect(first.success).toBe(true);
      expect(second.success).toBe(true);
      expect(second.dropped_duplicate).toBe(true);
      expect(second.dedup_source).toBe("within-run");
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
    });

    it("should drop fuzzy duplicates based on Levenshtein distance", async () => {
      const handler = await main({
        deduplicate_by_title: 1,
      });

      const first = await handler({ title: "Fix login bug" });
      const second = await handler({ title: "Fix login bag" });

      expect(first.success).toBe(true);
      expect(second.success).toBe(true);
      expect(second.dropped_duplicate).toBe(true);
      expect(second.duplicate_distance).toBe(1);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(1);
    });

    it("should accept stringified boolean and integer deduplication values from workflow expressions", async () => {
      const exactMatchHandler = await main({
        deduplicate_by_title: "true",
      });

      const firstExact = await exactMatchHandler({ title: "Duplicate title" });
      const secondExact = await exactMatchHandler({ title: "Duplicate title" });

      expect(firstExact.success).toBe(true);
      expect(secondExact.success).toBe(true);
      expect(secondExact.dropped_duplicate).toBe(true);
      expect(secondExact.dedup_source).toBe("within-run");

      const fuzzyHandler = await main({
        deduplicate_by_title: "1",
      });

      const firstFuzzy = await fuzzyHandler({ title: "Fix login bug" });
      const secondFuzzy = await fuzzyHandler({ title: "Fix login bag" });

      expect(firstFuzzy.success).toBe(true);
      expect(secondFuzzy.success).toBe(true);
      expect(secondFuzzy.dropped_duplicate).toBe(true);
      expect(secondFuzzy.duplicate_distance).toBe(1);
    });

    it("should drop duplicates that already exist in the repository", async () => {
      mockGithub.rest.search.issuesAndPullRequests
        .mockResolvedValueOnce({
          data: {
            items: [{ title: "Existing title in repo", number: 99 }],
          },
        })
        .mockResolvedValueOnce({
          data: {
            items: [],
          },
        });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const result = await handler({ title: "Existing title in repo" });

      expect(result.success).toBe(true);
      expect(result.dropped_duplicate).toBe(true);
      expect(result.dedup_source).toBe("repo-level");
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should deduplicate repeated repo-level duplicates within the same run", async () => {
      mockGithub.rest.search.issuesAndPullRequests
        .mockResolvedValueOnce({
          data: {
            total_count: 1,
            items: [{ title: "Existing title in repo", number: 99 }],
          },
        })
        .mockResolvedValueOnce({
          data: {
            total_count: 0,
            items: [],
          },
        });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const first = await handler({ title: "Existing title in repo" });
      const second = await handler({ title: "Existing title in repo" });

      expect(first.success).toBe(true);
      expect(first.dropped_duplicate).toBe(true);
      expect(first.dedup_source).toBe("repo-level");
      expect(second.success).toBe(true);
      expect(second.dropped_duplicate).toBe(true);
      expect(second.dedup_source).toBe("within-run");
      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalledTimes(2);
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should cache repo-level dedup candidates within a run", async () => {
      const handler = await main({
        deduplicate_by_title: true,
      });

      const first = await handler({ title: "First unique title" });
      const second = await handler({ title: "Second unique title" });

      expect(first.success).toBe(true);
      expect(second.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(2);
      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalledTimes(2);
    });

    it("should paginate repo-level dedup searches", async () => {
      const openPageOneItems = Array.from({ length: 100 }, (_, index) => ({ title: `Open issue ${index}` }));
      mockGithub.rest.search.issuesAndPullRequests.mockImplementation(({ q, page = 1 }) => {
        if (q.includes("is:open")) {
          if (page === 1) {
            return Promise.resolve({
              data: {
                total_count: 101,
                items: openPageOneItems,
              },
            });
          }
          return Promise.resolve({
            data: {
              total_count: 101,
              items: [{ title: "Existing title in repo" }],
            },
          });
        }

        return Promise.resolve({
          data: {
            total_count: 0,
            items: [],
          },
        });
      });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const result = await handler({ title: "Existing title in repo" });

      expect(result.success).toBe(true);
      expect(result.dropped_duplicate).toBe(true);
      expect(result.dedup_source).toBe("repo-level");
      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalledWith(
        expect.objectContaining({
          q: expect.stringContaining("is:open"),
          page: 2,
        })
      );
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should warn when repo-level dedup search is truncated at page cap", async () => {
      const pageItems = Array.from({ length: 100 }, (_, index) => ({ title: `Open issue ${index}` }));
      mockGithub.rest.search.issuesAndPullRequests.mockImplementation(({ q, page = 1 }) => {
        if (q.includes("is:open")) {
          return Promise.resolve({
            data: {
              total_count: 305,
              items: page <= 2 ? pageItems : [],
            },
          });
        }

        return Promise.resolve({
          data: {
            total_count: 0,
            items: [],
          },
        });
      });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const result = await handler({ title: "Completely new title" });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("truncated"));
    });

    it("should skip repo-level search when search rate limit is low and still deduplicate within-run", async () => {
      mockGithub.rest.rateLimit.get.mockResolvedValue({
        data: {
          resources: {
            search: {
              limit: 35,
              remaining: 6,
            },
          },
        },
      });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const first = await handler({ title: "Rate limited title" });
      const second = await handler({ title: "Rate limited title" });

      expect(first.success).toBe(true);
      expect(second.success).toBe(true);
      expect(second.dropped_duplicate).toBe(true);
      expect(second.dedup_source).toBe("within-run");
      expect(mockGithub.rest.rateLimit.get).toHaveBeenCalledTimes(1);
      expect(mockGithub.rest.search.issuesAndPullRequests).not.toHaveBeenCalled();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Skipping repo-level title dedup search"));
    });

    it("should skip repo-level search when search rate limit is exactly at 20 percent threshold", async () => {
      mockGithub.rest.rateLimit.get.mockResolvedValue({
        data: {
          resources: {
            search: {
              limit: 30,
              remaining: 6,
            },
          },
        },
      });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const result = await handler({ title: "At threshold title" });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.search.issuesAndPullRequests).not.toHaveBeenCalled();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Skipping repo-level title dedup search"));
    });

    it("should not skip repo-level search when search rate limit is just above 20 percent threshold", async () => {
      mockGithub.rest.rateLimit.get.mockResolvedValue({
        data: {
          resources: {
            search: {
              limit: 30,
              remaining: 7,
            },
          },
        },
      });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const result = await handler({ title: "Above threshold title" });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalled();
      expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("Skipping repo-level title dedup search"));
    });

    it("should proceed with repo-level search when search rate limit values are missing", async () => {
      mockGithub.rest.rateLimit.get.mockResolvedValue({
        data: {
          resources: {
            search: {
              remaining: 30,
            },
          },
        },
      });

      const handler = await main({
        deduplicate_by_title: true,
      });
      const result = await handler({ title: "Missing limit title" });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.search.issuesAndPullRequests).toHaveBeenCalled();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("remaining=30, limit=undefined"));
    });

    it("should reject invalid deduplicate-by-title configuration", async () => {
      await expect(main({ deduplicate_by_title: "invalid" })).rejects.toThrow("deduplicate-by-title");
      await expect(main({ deduplicate_by_title: 101 })).rejects.toThrow("deduplicate-by-title");
    });
  });

  describe("repository targeting", () => {
    it("should create issue in specified repo", async () => {
      const handler = await main({
        allowed_repos: "owner/other-repo,test-owner/test-repo",
      });
      await handler({
        title: "Test",
        repo: "owner/other-repo",
      });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          owner: "owner",
          repo: "other-repo",
        })
      );
      expectExecutionProvenance(mockGithub.rest.issues.create.mock.calls[0][0].body);
    });

    it("should reject disallowed repository", async () => {
      const handler = await main({
        allowed_repos: "owner/allowed-repo",
      });
      const result = await handler({
        title: "Test",
        repo: "owner/disallowed-repo",
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain("is not in the allowed-repos list");
    });

    it("should use default repo when message repo is not specified", async () => {
      const handler = await main({});
      await handler({ title: "Test" });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          owner: "test-owner",
          repo: "test-repo",
        })
      );
    });
    it("should create issue in specified repo when target-repo is wildcard *", async () => {
      const handler = await main({
        "target-repo": "*",
      });
      await handler({
        title: "Test",
        repo: "any-org/any-repo",
      });

      expect(mockGithub.rest.issues.create).toHaveBeenCalledWith(
        expect.objectContaining({
          owner: "any-org",
          repo: "any-repo",
        })
      );
    });

    it("should reject invalid repo slug when target-repo is wildcard *", async () => {
      const handler = await main({
        "target-repo": "*",
      });
      const result = await handler({
        title: "Test",
        repo: "bare-repo-without-slash",
      });

      expect(result.success).toBe(false);
    });
  });

  describe("temporary ID management", () => {
    it("should generate temporary ID when not provided", async () => {
      const handler = await main({});
      const result = await handler({ title: "Test" });

      expect(result.temporaryId).toMatch(/^aw_[A-Za-z0-9]{3,8}$/);
    });

    it("should use provided temporary ID", async () => {
      const handler = await main({});
      const result = await handler({
        title: "Test",
        temporary_id: "aw_abc123",
      });

      expect(result.temporaryId).toBe("aw_abc123");
    });

    it("should track temporary ID after creating issue", async () => {
      const handler = await main({});

      const result = await handler({
        title: "Test Issue",
        temporary_id: "aw_deadbeef",
      });

      expect(result.success).toBe(true);
      expect(result.temporaryId).toBe("aw_deadbeef");
      expect(result.number).toBe(123);
    });
  });

  describe("error handling", () => {
    it.each([false, true])("fits oversized agent text for publication with staged=%s", async staged => {
      const handler = await main({ max: 1, staged });
      const result = await handler({ title: "Oversized issue", body: "x".repeat(100000) });
      expect(result.success).toBe(true);
      if (staged) expect(result.previewInfo.bodyLength).toBeLessThanOrEqual(65536);
      else {
        expect(result.body.length).toBeLessThanOrEqual(65536);
        expect(result.body).toContain("Content redacted to fit size limit.");
        expect(result.body).toContain("<!-- gh-aw-execution:");
      }
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(staged ? 0 : 1);
    });

    it.each([false, true])("rejects oversized protected footers before reserving a max-count slot with staged=%s", async staged => {
      const handler = await main({ max: 1, staged });

      vi.stubEnv("GH_AW_SAFE_OUTPUT_MESSAGES", JSON.stringify({ footer: "f".repeat(65536) }));
      await expect(handler({ title: "Oversized issue", body: "Normal body" })).rejects.toThrow("protected markers, footers, and framework content cannot be reduced");

      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.createComment).not.toHaveBeenCalled();

      vi.stubEnv("GH_AW_SAFE_OUTPUT_MESSAGES", "");
      const result = await handler({ title: "Valid issue", body: "Issue content" });
      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(staged ? 0 : 1);
    });

    it("should allow a rendered issue body exactly at GitHub's maximum length", async () => {
      const handler = await main({});
      const initial = await handler({ title: "Boundary issue", body: "x" });
      const attributionLength = initial.body.length - 1;

      const result = await handler({ title: "Boundary issue", body: "x".repeat(65536 - attributionLength) });

      expect(result.success).toBe(true);
      expect(result.body).toHaveLength(65536);
      expect(mockGithub.rest.issues.create.mock.calls[1][0].body).toBe(result.body);
    });

    it("should handle issues disabled error gracefully", async () => {
      mockGithub.rest.issues.create.mockRejectedValueOnce(new Error("Issues has been disabled in this repository"));

      const handler = await main({});
      const result = await handler({ title: "Test" });

      expect(result.success).toBe(false);
      expect(result.error).toBe("Issues disabled for repository");
    });

    it("should handle generic API errors", async () => {
      mockGithub.rest.issues.create.mockRejectedValueOnce(new Error("API Error"));

      const handler = await main({});
      const result = await handler({ title: "Test" });

      expect(result.success).toBe(false);
      expect(result.error).toContain("API Error");
    });
  });

  describe("parent issue relationships", () => {
    it.each([
      { applied: true, artifactFails: false },
      { applied: false, artifactFails: false },
      { applied: false, artifactFails: true },
    ])("verifies the enforced Draft status on a new group parent ($applied, artifact failure: $artifactFails)", async ({ applied, artifactFails }) => {
      vi.stubEnv("RUNNER_TEMP", "fixture-runner");
      const fs = require("fs");
      const template = fs.readFileSync(new URL("../md/issue_group_parent.md", import.meta.url), "utf8");
      const originalReadFileSync = fs.readFileSync.bind(fs);
      const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation((file, ...args) => {
        if (String(file) === "fixture-runner/gh-aw/prompts/issue_group_parent.md") return template;
        return originalReadFileSync(file, ...args);
      });
      const draft = { id: 0, name: "Draft", category: "backlog" };
      mockGithub.request.mockImplementation(async route => {
        if (route.startsWith("POST ")) throw new Error("Artifact publication failed");
        return { data: [draft] };
      });
      mockGithub.rest.issues.create
        .mockResolvedValueOnce({ data: { id: 100, number: 42, node_id: "I_child", html_url: "https://github.com/test-owner/test-repo/issues/42", state: "open", status: draft } })
        .mockResolvedValueOnce({ data: { id: 101, number: 43, node_id: "I_parent", html_url: "https://github.com/test-owner/test-repo/issues/43", state: "open", status: applied ? draft : null } });
      try {
        const handler = await main({ group: true, draft: true, allow_draft: true, allowed_statuses: ["Draft"] });
        const result = await handler({ title: "Grouped child", body: "Child content", ...(artifactFails ? { artifacts: [{ name: "Plan", body: "Content" }] } : {}) });
        expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(2);
        for (const [request] of mockGithub.rest.issues.create.mock.calls) {
          expect(request).toMatchObject({ status: "Draft", headers: { "X-GitHub-Api-Version": "2026-03-10" } });
        }
        if (applied) {
          expect(result.success).toBe(true);
        } else {
          expect(result).toMatchObject({ success: false, number: 42, error: expect.stringContaining("Parent issue test-owner/test-repo#43 was created, but its planning status was not applied") });
          if (artifactFails) expect(result.error).toContain("Artifact publication failed");
          expect(mockGithub.graphql).not.toHaveBeenCalled();
        }
      } finally {
        readFileSpy.mockRestore();
      }
    });

    it.each([
      { name: "default footer", footer: undefined, customFooter: undefined },
      { name: "disabled footer", footer: false, customFooter: undefined },
      { name: "custom messages.footer", footer: undefined, customFooter: "Custom grouped issue attribution" },
    ])("should publish execution provenance on a cross-repo group parent and child with $name", async ({ footer, customFooter }) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUT_MESSAGES", customFooter ? JSON.stringify({ footer: customFooter }) : "");
      vi.stubEnv("RUNNER_TEMP", "fixture-runner");
      const fs = require("fs");
      const template = fs.readFileSync(new URL("../md/issue_group_parent.md", import.meta.url), "utf8");
      const originalReadFileSync = fs.readFileSync.bind(fs);
      const readFileSpy = vi.spyOn(fs, "readFileSync").mockImplementation((file, ...args) => {
        if (String(file) === "fixture-runner/gh-aw/prompts/issue_group_parent.md") return template;
        return originalReadFileSync(file, ...args);
      });
      try {
        const handler = await main({ group: true, "target-repo": "*", footer });
        const result = await handler({ title: "Grouped child", body: "Child content", repo: "other-owner/other-repo" });

        expect(result.success).toBe(true);
        expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(2);
        const requests = mockGithub.rest.issues.create.mock.calls.map(call => call[0]);
        for (const request of requests) {
          expect(request.owner).toBe("other-owner");
          expect(request.repo).toBe("other-repo");
          expectExecutionProvenance(request.body);
        }
        const parent = requests.find(request => request.title.includes("Issue Group"));
        expect(parent).toBeDefined();
        expect(parent.body).toContain("<!-- gh-aw-group: Test Workflow -->");
      } finally {
        readFileSpy.mockRestore();
      }
    });

    it("should add 'Related to' reference when parent is numeric", async () => {
      const handler = await main({});
      await handler({
        title: "Test",
        parent: 456,
      });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("Related to #456");
    });

    it("should add parent reference for numeric parent", async () => {
      const handler = await main({});
      await handler({
        title: "Child Issue",
        parent: 456,
      });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("Related to #456");
    });

    it("should link a created child issue to its parent as a sub-issue", async () => {
      mockGithub.graphql
        .mockResolvedValueOnce({
          repository: {
            issue: {
              id: "I_parent_456",
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            issue: {
              id: "I_child_123",
            },
          },
        })
        .mockResolvedValueOnce({
          addSubIssue: {
            issue: { id: "I_parent_456", number: 456 },
            subIssue: { id: "I_child_123", number: 123 },
          },
        });

      const handler = await main({});
      const result = await handler({
        title: "Child Issue",
        parent: 456,
      });

      expect(result.success).toBe(true);
      expect(mockGithub.graphql).toHaveBeenNthCalledWith(1, expect.stringContaining("issue(number: $issueNumber)"), expect.objectContaining({ owner: "test-owner", repo: "test-repo", issueNumber: 456 }));
      expect(mockGithub.graphql).toHaveBeenNthCalledWith(2, expect.stringContaining("issue(number: $issueNumber)"), expect.objectContaining({ owner: "test-owner", repo: "test-repo", issueNumber: 123 }));
      expect(mockGithub.graphql).toHaveBeenNthCalledWith(3, expect.stringContaining("mutation AddSubIssue"), { parentId: "I_parent_456", subIssueId: "I_child_123" });
      expect(mockGithub.rest.issues.createComment).not.toHaveBeenCalled();
    });

    it("should fall back to a parent comment when sub-issue linking fails", async () => {
      mockGithub.graphql.mockRejectedValueOnce(new Error("GraphQL API Error"));

      const handler = await main({});
      const result = await handler({
        title: "Child Issue",
        parent: 456,
      });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.createComment).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        issue_number: 456,
        body: expect.stringContaining("Created related issue: #123"),
      });
      expectExecutionProvenance(mockGithub.rest.issues.createComment.mock.calls[0][0].body);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Warning: Could not link sub-issue to parent"));
    });
  });

  describe("max limit enforcement", () => {
    it("should enforce max limit on labels", async () => {
      const handler = await main({});

      const result = await handler({
        title: "Test Issue",
        body: "Test body",
        labels: [
          "label1",
          "label2",
          "label3",
          "label4",
          "label5",
          "label6",
          "label7",
          "label8",
          "label9",
          "label10",
          "label11", // 11th label exceeds limit
        ],
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain("E003");
      expect(result.error).toContain("Cannot add more than 10 labels");
      expect(result.error).toContain("received 11");
    });

    it("should enforce max limit on assignees", async () => {
      const handler = await main({});

      const result = await handler({
        title: "Test Issue",
        body: "Test body",
        assignees: ["user1", "user2", "user3", "user4", "user5", "user6"], // 6 assignees exceeds limit of 5
      });

      expect(result.success).toBe(false);
      expect(result.error).toContain("E003");
      expect(result.error).toContain("Cannot add more than 5 assignees");
      expect(result.error).toContain("received 6");
    });
  });

  describe("group-by-day mode", () => {
    it.each([
      { footer: undefined, customFooter: undefined },
      { footer: false, customFooter: undefined },
      { footer: undefined, customFooter: "Custom grouped comment attribution" },
    ])("should post attributed content as a comment on today's open issue with footer=$footer and template=$customFooter", async ({ footer, customFooter }) => {
      vi.stubEnv("GH_AW_SAFE_OUTPUT_MESSAGES", customFooter ? JSON.stringify({ footer: customFooter }) : "");
      const today = new Date().toISOString().split("T")[0];
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValueOnce({
        data: {
          total_count: 1,
          items: [
            {
              number: 99,
              title: "[Contribution Check Report] Contribution Check",
              html_url: "https://github.com/test-owner/test-repo/issues/99",
              body: "<!-- gh-aw-workflow-id: test-workflow -->",
              created_at: `${today}T10:00:00Z`,
              state: "open",
              pull_request: undefined,
            },
          ],
        },
      });

      const handler = await main({ group_by_day: true, close_older_issues: true, footer });
      const result = await handler({ title: "Test Issue", body: "Test body" });

      expect(result.success).toBe(true);
      expect(result.grouped).toBe(true);
      expect(result.existingIssueNumber).toBe(99);
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.createComment).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 99 }));
      const body = mockGithub.rest.issues.createComment.mock.calls[0][0].body;
      expectExecutionProvenance(body);
      expect(body).toContain("<!-- gh-aw-workflow-id: test-workflow -->");
      if (customFooter) expect(body).toContain(customFooter);
      if (footer === false) expect(body).not.toContain("> Generated by");
    });

    it("registers a grouped issue handle for an MCP duplicate without counting a new issue", async () => {
      const today = new Date().toISOString().split("T")[0];
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({
        data: {
          total_count: 1,
          items: [
            {
              number: 99,
              title: "[Contribution Check Report] Contribution Check",
              html_url: "https://github.com/test-owner/test-repo/issues/99",
              body: "<!-- gh-aw-workflow-id: test-workflow -->",
              created_at: `${today}T10:00:00Z`,
              state: "open",
            },
          ],
        },
      });
      const handler = await main({ group_by_day: true, close_older_issues: true, deduplicate_by_title: true });
      const onItemCreated = vi.fn();
      const result = await processMessages(
        new Map([["create_issue", handler]]),
        [
          { type: "create_issue", title: "Weekly Audit", body: "Grouped body", temporary_id: "aw_grouped" },
          {
            type: "create_issue",
            title: "Weekly Audit",
            body: "Duplicate body",
            temporary_id: "aw_duplicate",
            _dropped_duplicate_by_title: true,
            _duplicate_title: "Weekly Audit",
            _duplicate_temporary_id: "aw_grouped",
          },
        ],
        onItemCreated
      );

      expect(result.results[0].result).toMatchObject({ grouped: true, temporaryId: "aw_grouped", repo: "test-owner/test-repo", number: 99, url: "https://github.com/test-owner/test-repo/issues/99" });
      expect(result.results[1].result).toMatchObject({ dropped_duplicate: true, temporaryId: "aw_duplicate", repo: "test-owner/test-repo", number: 99, url: "https://github.com/test-owner/test-repo/issues/99" });
      expect(result.temporaryIdMap.aw_grouped).toEqual({ repo: "test-owner/test-repo", number: 99, producerType: "create_issue", url: "https://github.com/test-owner/test-repo/issues/99" });
      expect(result.temporaryIdMap.aw_duplicate).toEqual({ repo: "test-owner/test-repo", number: 99, producerType: "create_issue", url: "https://github.com/test-owner/test-repo/issues/99" });
      expect(result.outputsWithUnresolvedIds).toEqual([]);
      expect(onItemCreated).toHaveBeenCalledOnce();
      expect(onItemCreated).toHaveBeenCalledWith(expect.objectContaining({ type: "create_issue", url: "https://github.com/owner/repo/issues/99#issuecomment-456" }));
      expect(mockGithub.rest.issues.createComment).toHaveBeenCalledTimes(1);
    });

    it("should create issue if no open issue was created today", async () => {
      const yesterday = new Date(Date.now() - 86400000).toISOString().split("T")[0];
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValueOnce({
        data: {
          total_count: 1,
          items: [
            {
              number: 50,
              title: "[Contribution Check Report] Contribution Check",
              html_url: "https://github.com/test-owner/test-repo/issues/50",
              body: "<!-- gh-aw-workflow-id: test-workflow -->",
              created_at: `${yesterday}T10:00:00Z`,
              state: "open",
              pull_request: undefined,
            },
          ],
        },
      });

      const handler = await main({ group_by_day: true, close_older_issues: true });
      const result = await handler({ title: "Test Issue", body: "Test body" });

      expect(result.success).toBe(true);
      expect(result.grouped).toBeUndefined();
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
    });

    it("should create issue if no existing issues are found", async () => {
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValueOnce({
        data: { total_count: 0, items: [] },
      });

      const handler = await main({ group_by_day: true, close_older_issues: true });
      const result = await handler({ title: "Test Issue", body: "Test body" });

      expect(result.success).toBe(true);
      expect(result.grouped).toBeUndefined();
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
    });

    it("should proceed with creation if group-by-day pre-check throws", async () => {
      mockGithub.rest.search.issuesAndPullRequests.mockRejectedValueOnce(new Error("Search API error"));

      const handler = await main({ group_by_day: true, close_older_issues: true });
      const result = await handler({ title: "Test Issue", body: "Test body" });

      expect(result.success).toBe(true);
      expect(result.grouped).toBeUndefined();
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Group-by-day pre-check failed"));
    });

    it("should not group if group-by-day is false even with today's issue", async () => {
      const today = new Date().toISOString().split("T")[0];
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({
        data: {
          total_count: 1,
          items: [
            {
              number: 77,
              title: "Existing Issue",
              html_url: "https://github.com/test-owner/test-repo/issues/77",
              body: "<!-- gh-aw-workflow-id: test-workflow -->",
              created_at: `${today}T10:00:00Z`,
              state: "open",
              pull_request: undefined,
            },
          ],
        },
      });

      // group_by_day is false (default) — creation should NOT be grouped
      const handler = await main({ close_older_issues: false });
      const result = await handler({ title: "Test Issue", body: "Test body" });

      expect(result.success).toBe(true);
      expect(result.grouped).toBeUndefined();
      expect(mockGithub.rest.issues.create).toHaveBeenCalledOnce();
    });

    it("should not consume max count slot when grouped", async () => {
      const today = new Date().toISOString().split("T")[0];
      mockGithub.rest.search.issuesAndPullRequests.mockResolvedValue({
        data: {
          total_count: 1,
          items: [
            {
              number: 88,
              title: "Existing Issue",
              html_url: "https://github.com/test-owner/test-repo/issues/88",
              body: "<!-- gh-aw-workflow-id: test-workflow -->",
              created_at: `${today}T10:00:00Z`,
              state: "open",
              pull_request: undefined,
            },
          ],
        },
      });

      const handler = await main({ group_by_day: true, close_older_issues: true, max: 1 });

      // First call is grouped — max slot should not be consumed
      const result1 = await handler({ title: "First Issue", body: "Body" });
      expect(result1.grouped).toBe(true);

      // Second call also finds today's issue — also grouped
      const result2 = await handler({ title: "Second Issue", body: "Body" });
      expect(result2.grouped).toBe(true);

      // Neither call should have created an issue
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });
  });

  describe("blocked-by dependencies", () => {
    it("should validate blockers before resolving per-item team mentions", async () => {
      mockGithub.rest.teams = {
        listMembersInOrg: vi.fn().mockResolvedValue({ data: [{ login: "reviewer", type: "User" }] }),
      };
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 9001 } });
      const handler = await main({
        allowed_repos: ["approved-org/*"],
        allowedMentionAliases: [],
        mentions: { allowTeamMembers: false, allowContext: false, allowedTeams: ["reviewers"] },
      });
      const message = { title: "Blocked issue", body: "Ask @reviewer.", repo: "approved-org/work", blocked_by: "other-org/other-repo#7" };

      const rejected = await handler(message);

      expect(rejected).toMatchObject({ success: false, error: expect.stringContaining("not in the allowed-repos list") });
      expect(mockGithub.rest.teams.listMembersInOrg).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
      expect(mockGithub.rest.search.issuesAndPullRequests).not.toHaveBeenCalled();
      expect(mockGithub.graphql).not.toHaveBeenCalled();
      expect(mockGithub.request).not.toHaveBeenCalled();

      // The same item with an allowed blocker must actually perform the mention lookup.
      const accepted = await handler({ ...message, blocked_by: "approved-org/work#7" });

      expect(accepted.success).toBe(true);
      expect(mockGithub.rest.teams.listMembersInOrg).toHaveBeenCalledExactlyOnceWith({ org: "approved-org", team_slug: "reviewers", per_page: 100, page: 1 });
      expect(mockGithub.rest.issues.create.mock.calls[0][0].body).toContain("Ask @reviewer.");
    });

    it.each(["other-org/other-repo", "other-org/*"])("should reject mixed-case blocker repositories with case-sensitive allowlist %s", async allowedRepo => {
      mockGithub.rest.issues.get = vi.fn();
      const handler = await main({ allowed_repos: [allowedRepo] });

      const result = await handler({ title: "Blocked issue", body: "Waits for other work.", blocked_by: "Other-Org/Other-Repo#7" });

      expect(result).toMatchObject({ success: false, error: expect.stringContaining("not in the allowed-repos list") });
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Other-Org/Other-Repo"));
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
      expect(mockGithub.rest.search.issuesAndPullRequests).not.toHaveBeenCalled();
      expect(mockGithub.graphql).not.toHaveBeenCalled();
      expect(mockGithub.request).not.toHaveBeenCalled();
    });

    it.each(["other-org/other-repo#7", "https://github.com/other-org/other-repo/issues/7", "aw_prereq", "#aw_prereq"])("should reject disallowed blocker %s before any API calls", async blocked_by => {
      mockGithub.rest.issues.get = vi.fn();
      const handler = await main({ allowed_repos: ["approved-org/*"] });

      const result = await handler({ title: "Blocked issue", body: "Waits for other work.", blocked_by: [42, blocked_by] }, { aw_prereq: { repo: "other-org/other-repo", number: 7 } });

      expect(result).toMatchObject({ success: false, error: expect.stringContaining("not in the allowed-repos list") });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
      expect(mockGithub.rest.search.issuesAndPullRequests).not.toHaveBeenCalled();
      expect(mockGithub.graphql).not.toHaveBeenCalled();
      expect(mockGithub.request).not.toHaveBeenCalled();
      expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("other-org/other-repo"));
    });

    it.each([false, true])("should revalidate a deferred blocker once it resolves (permitted: %s)", async permitted => {
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 9001 } });
      const handler = await main({ allowed_repos: ["approved-org/*"] });
      const message = { title: "Blocked issue", body: "Waits for later work.", blocked_by: "aw_prereq" };
      expect(await handler(message, {})).toMatchObject({ success: false, deferred: true });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
      const repo = permitted ? "approved-org/work" : "other-org/other-repo";

      const result = await handler(message, { aw_prereq: { repo, number: 7 } });

      expect(result.success).toBe(permitted);
      if (permitted) {
        expect(mockGithub.rest.issues.get).toHaveBeenCalledWith({ owner: "approved-org", repo: "work", issue_number: 7 });
        expect(mockGithub.request).toHaveBeenCalledTimes(1);
      } else {
        expect(result.error).toContain("not in the allowed-repos list");
        expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
        expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
        expect(mockGithub.graphql).not.toHaveBeenCalled();
        expect(mockGithub.request).not.toHaveBeenCalled();
      }
    });

    it.each([
      [{ "target-repo": "other-org/other-repo" }, undefined, 7],
      [{ "target-repo": "other-org/other-repo" }, undefined, "#7"],
      [{ allowed_repos: ["other-org/*"] }, undefined, "other-org/other-repo#7"],
      [{ allowed_repos: ["*"] }, undefined, "https://github.com/other-org/other-repo/issues/7"],
      [{ "target-repo": "*" }, "test-owner/test-repo", "other-org/other-repo#7"],
      [{ allowed_repos: ["other-org/other-repo"] }, undefined, "#aw_prereq"],
      [{ allowed_repos: ["other-org/*"] }, "other-org/other-repo", 7],
    ])("should preserve permitted blocker references with config %j, repo %s and reference %s", async (config, repo, blocked_by) => {
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 9001 } });
      const handler = await main(config);

      const result = await handler({ title: "Blocked issue", body: "Waits for other work.", repo, blocked_by }, { aw_prereq: { repo: "other-org/other-repo", number: 7 } });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.get).toHaveBeenCalledWith({ owner: "other-org", repo: "other-repo", issue_number: 7 });
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", expect.objectContaining({ issue_id: 9001 }));
    });

    it("should reject a disallowed blocker in staged mode", async () => {
      mockGithub.rest.issues.get = vi.fn();
      const handler = await main({ staged: true });
      const result = await handler({ title: "Blocked issue", body: "Preview", blocked_by: ["aw_later", "other-org/other-repo#7"] });
      expect(result).toMatchObject({ success: false, error: expect.stringContaining("not in the allowed-repos list") });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
      expect(mockGithub.rest.issues.get).not.toHaveBeenCalled();
      expect(mockGithub.graphql).not.toHaveBeenCalled();
      expect(mockGithub.request).not.toHaveBeenCalled();
    });

    it("should add dependencies for same-repository and cross-repository issue references", async () => {
      mockGithub.rest.issues.get = vi.fn().mockImplementation(({ owner, repo, issue_number }) => Promise.resolve({ data: { id: issue_number === 42 ? 9001 : 9002, owner, repo } }));
      const handler = await main({ allowed_repos: ["other-org/other-repo"] });

      const result = await handler({
        title: "Blocked issue",
        body: "Waits for other work.",
        blocked_by: [42, "other-org/other-repo#7"],
      });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        issue_number: 42,
      });
      expect(mockGithub.rest.issues.get).toHaveBeenCalledWith({
        owner: "other-org",
        repo: "other-repo",
        issue_number: 7,
      });
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", expect.objectContaining({ owner: "test-owner", repo: "test-repo", issue_number: 123, issue_id: 9001 }));
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", expect.objectContaining({ owner: "test-owner", repo: "test-repo", issue_number: 123, issue_id: 9002 }));
    });

    it("should resolve temporary IDs before adding dependencies", async () => {
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 9001 } });
      const handler = await main({});

      await handler({
        title: "Prerequisite",
        body: "Must finish first.",
        temporary_id: "aw_prereq",
      });
      const result = await handler({
        title: "Blocked issue",
        body: "Waits for the prerequisite.",
        blocked_by: "#aw_prereq",
      });

      expect(result.success).toBe(true);
      expect(mockGithub.rest.issues.get).toHaveBeenCalledWith({
        owner: "test-owner",
        repo: "test-repo",
        issue_number: 123,
      });
      expect(mockGithub.request).toHaveBeenCalledWith("POST /repos/{owner}/{repo}/issues/{issue_number}/dependencies/blocked_by", expect.objectContaining({ issue_id: 9001 }));
    });

    it("should defer creation until blocked-by temporary IDs resolve", async () => {
      const handler = await main({});
      const result = await handler({
        title: "Blocked issue",
        body: "Waits for a later prerequisite.",
        blocked_by: "aw_prereq",
      });

      expect(result).toMatchObject({ success: false, deferred: true });
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });

    it("should keep the issue successful when the dependency API fails", async () => {
      mockGithub.rest.issues.get = vi.fn().mockResolvedValue({ data: { id: 9001 } });
      mockGithub.request = vi.fn().mockRejectedValue(new Error("dependency api unavailable"));
      const handler = await main({});

      const result = await handler({
        title: "Blocked issue",
        body: "Waits for other work.",
        blocked_by: 42,
      });

      expect(result.success).toBe(true);
      expect(result.number).toBe(123);
      expect(result.blocked_by_errors).toEqual([expect.stringContaining("dependency api unavailable")]);
    });

    it("should preview unresolved temporary IDs in staged mode instead of deferring", async () => {
      const handler = await main({ staged: true });

      const result = await handler({
        title: "Blocked issue",
        body: "Waits for a prerequisite created in the same run.",
        blocked_by: ["aw_prereq", 42],
      });

      expect(result).toMatchObject({ success: true, staged: true });
      expect(result.previewInfo.blockedBy).toEqual(["aw_prereq", "test-owner/test-repo#42"]);
      expect(mockGithub.rest.issues.create).not.toHaveBeenCalled();
    });
  });

  describe("body sanitization", () => {
    it("should neutralize @mentions in issue body", async () => {
      const handler = await main({});
      await handler({
        title: "Test Issue",
        body: "This issue was caused by @malicious-user and references @another-user.",
      });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("`@malicious-user`");
      expect(createCall.body).toContain("`@another-user`");
      expect(createCall.body).not.toMatch(/(?<![`])@malicious-user(?![`])/);
      expect(createCall.body).not.toMatch(/(?<![`])@another-user(?![`])/);
    });

    it("should sanitize @mentions in body but not affect footer markers", async () => {
      const handler = await main({});
      await handler({
        title: "Test Issue",
        body: "Please notify @someone about this.",
      });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("`@someone`");
      // Footer marker should still be present
      expect(createCall.body).toContain("gh-aw-workflow-id");
    });

    it("should preserve allowlisted mentions when mentions config is provided", async () => {
      const handler = await main({
        mentions: { allowTeamMembers: false, allowContext: false, allowed: ["copilot"] },
      });
      await handler({
        title: "Test Issue",
        body: "Please ask @copilot and @someone-else to review this.",
      });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("@copilot");
      expect(createCall.body).not.toContain("`@copilot`");
      expect(createCall.body).toContain("`@someone-else`");
    });

    it("should escape allowlisted mentions when the configured mention limit is invalid", async () => {
      const handler = await main({
        mentions: { allowTeamMembers: false, allowContext: false, allowed: ["copilot"], max: "invalid" },
      });
      await handler({ title: "Test Issue", body: "Please ask @copilot to review this." });

      const createCall = mockGithub.rest.issues.create.mock.calls[0][0];
      expect(createCall.body).toContain("`@copilot`");
      expect(createCall.body).not.toMatch(/(?<![`])@copilot(?![`])/);
    });

    it.each([
      ["copilot-swe-agent", "copilot"],
      ["org/team.name", "org/team.name"],
    ])("preserves configured alias %s through AST rendering", async (allowed, mention) => {
      const handler = await main({ mentions: { allowTeamMembers: false, allowContext: false, allowed: [allowed, "someone-else"], max: 1 } });
      await handler({ title: "Configured mention", body: `Ask @${mention} and @someone-else; code \`@${mention}\` stays inert.` });
      const body = mockGithub.rest.issues.create.mock.calls[0][0].body;
      expect(body).toContain(`Ask @${mention} and \`@someone-else\``);
      expect(body).toContain(`code \`@${mention}\` stays inert.`);
    });
  });

  describe("retry on rate limit errors", () => {
    beforeEach(() => {
      vi.useFakeTimers();
    });

    afterEach(() => {
      vi.useRealTimers();
    });

    it("should retry issue creation on transient rate limit error and succeed", async () => {
      mockGithub.rest.issues.create = vi
        .fn()
        .mockRejectedValueOnce(new Error("Secondary rate limit hit"))
        .mockResolvedValue({
          data: {
            number: 456,
            html_url: "https://github.com/owner/repo/issues/456",
            title: "Retried Issue",
          },
        });

      const handler = await main({});
      const resultPromise = handler({
        title: "Retried Issue",
        body: "Test body",
      });

      await vi.runAllTimersAsync();
      const result = await resultPromise;

      expect(result.success).toBe(true);
      expect(result.number).toBe(456);
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(2);
    });

    it("should fail after exhausting retries on persistent rate limit error", async () => {
      mockGithub.rest.issues.create = vi.fn().mockRejectedValue(new Error("Secondary rate limit hit"));

      const handler = await main({});
      const resultPromise = handler({
        title: "Failing Issue",
        body: "Test body",
      });

      await vi.runAllTimersAsync();
      const result = await resultPromise;

      expect(result.success).toBe(false);
      expect(result.error).toBeDefined();
      // 1 initial + 5 retries = 6 calls (RATE_LIMIT_RETRY_CONFIG.maxRetries = 5)
      expect(mockGithub.rest.issues.create).toHaveBeenCalledTimes(6);
    });

    it("should have retry delays that never exceed maxDelayMs", async () => {
      const setTimeoutSpy = vi.spyOn(globalThis, "setTimeout");

      mockGithub.rest.issues.create = vi
        .fn()
        .mockRejectedValueOnce(new Error("Secondary rate limit hit"))
        .mockRejectedValueOnce(new Error("Secondary rate limit hit"))
        .mockResolvedValue({
          data: {
            number: 789,
            html_url: "https://github.com/owner/repo/issues/789",
            title: "Bounded Delay Issue",
          },
        });

      const handler = await main({});
      const resultPromise = handler({
        title: "Bounded Delay Issue",
        body: "Test body",
      });

      await vi.runAllTimersAsync();
      await resultPromise;

      // create_issue uses RATE_LIMIT_RETRY_CONFIG with maxDelayMs = 240000.
      const maxBound = 240000;
      // Filter out short setTimeout calls (e.g. from test infrastructure) to isolate retry delays
      const sleepDelays = setTimeoutSpy.mock.calls.filter(([, ms]) => ms > 1000).map(([, ms]) => ms);

      for (const delay of sleepDelays) {
        expect(delay).toBeLessThanOrEqual(maxBound);
      }

      setTimeoutSpy.mockRestore();
    });
  });
});
