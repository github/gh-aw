// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";

const manifestRoot = path.join(import.meta.dirname, ".complete-steering-issue-fixtures");
const resource = suffix => `https://github.com/owner/repo/${suffix}`;
const writeManifest = (items, root = manifestRoot) => {
  fs.mkdirSync(root, { recursive: true });
  fs.writeFileSync(path.join(root, "safe-output-items.jsonl"), items.map(item => JSON.stringify(item)).join("\n"));
};

describe("complete_steering_issue", () => {
  let originalGlobals;
  let originalEnv;

  beforeEach(() => {
    originalGlobals = {
      core: global.core,
      github: global.github,
      context: global.context,
    };
    originalEnv = { ...process.env };
    fs.mkdirSync(manifestRoot, { recursive: true });
    process.env.GH_AW_SAFE_OUTPUTS_DIR = manifestRoot;
    global.core = { info: vi.fn(), warning: vi.fn(), debug: vi.fn(), setFailed: vi.fn() };
    global.context = { repo: { owner: "owner", repo: "repo" } };
    global.github = {
      rest: {
        issues: {
          get: vi.fn().mockResolvedValue({ data: { title: "[WIP] Test workflow: work in progress", state: "open" } }),
          createComment: vi.fn().mockResolvedValue({ data: {} }),
          update: vi.fn().mockResolvedValue({ data: {} }),
        },
      },
    };
    process.env.GH_AW_STEERING_ISSUE_NUMBER = "42";
    delete process.env.GH_AW_FAILURE_ISSUE_NUMBER;
    delete process.env.GH_AW_CREATED_PR_NUMBER;
    delete process.env.GH_AW_CREATED_PR_URL;
    process.env.GH_AW_NEEDS = JSON.stringify({
      agent: { result: "success" },
      safe_outputs: { result: "success" },
    });
  });

  afterEach(() => {
    global.core = originalGlobals.core;
    global.github = originalGlobals.github;
    global.context = originalGlobals.context;
    process.env = originalEnv;
    fs.rmSync(manifestRoot, { recursive: true, force: true });
    vi.useRealTimers();
    vi.resetModules();
  });

  it("closes the steering issue and links the created pull request", async () => {
    writeManifest([{ type: "create_pull_request", status: "success", url: resource("pull/7"), number: 7 }]);
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).toHaveBeenCalledWith(
      expect.objectContaining({
        issue_number: 42,
        body: expect.stringContaining("[https://github.com/owner/repo/pull/7](https://github.com/owner/repo/pull/7)"),
      })
    );
    expect(global.github.rest.issues.update).toHaveBeenCalledWith({ owner: "owner", repo: "repo", issue_number: 42, title: "Test workflow: completed", state: "closed", state_reason: "completed" });
  });

  it("lists every successful creation, including multiple outputs of the same type and claim-scoped results", async () => {
    const { extractCreatedItemFromResult } = await import("./safe_output_manifest.cjs");
    const creations = [
      ["create_issue", "issues/1"],
      ["create_issue", "issues/2"],
      ["create_pull_request", "pull/7"],
      ["add_comment", "issues/1#issuecomment-11"],
      ["add_comment", "issues/1#issuecomment-12"],
      ["create_discussion", "discussions/3"],
      ["add_comment", "discussions/3#discussioncomment-13"],
      ["create_pull_request_review_comment", "pull/7#discussion_r14"],
      ["submit_pull_request_review", "pull/7#pullrequestreview-15"],
      ["reply_to_pull_request_review_comment", "pull/7#discussion_r16"],
      ["create_project", "https://github.com/orgs/owner/projects/4"],
      ["create_project_status_update", "https://github.com/orgs/owner/projects/4#issuecomment-17"],
      ["create_code_scanning_alert", "security/code-scanning/5"],
      ["autofix_code_scanning_alert", "security/code-scanning/6"],
      ["create_security_advisory", "security/advisories/GHSA-2345-6789-cfgh"],
      ["add_security_advisory_comment", "security/advisories/GHSA-2345-6789-cfgh#advisory-comment-18"],
    ].map(([type, suffix]) => ({ type, url: suffix.startsWith("https:") ? suffix : resource(suffix) }));
    writeManifest(creations.map(({ type, url }) => extractCreatedItemFromResult(type, { success: true, url, repo: "owner/repo", pull_request_number: 7 })));
    writeManifest([{ type: "create_issue", status: "success", url: resource("issues/8") }, creations[0]], path.join(manifestRoot, "claims", "claim-1"));

    const { main, buildCompletionReport } = await import("./complete_steering_issue.cjs");
    const report = buildCompletionReport(manifestRoot);
    expect(report.children[2]).toMatchObject({ type: "list", ordered: false, items: expect.any(Array), agentTainted: false });
    expect(report.children[2].items).toHaveLength(creations.length - 1);
    await main();

    const { body } = global.github.rest.issues.createComment.mock.calls[0][0];
    for (const { type, url } of creations) {
      if (type.includes("security_advisory")) expect(body).not.toContain(url);
      else expect(body).toContain(`](${url})`);
    }
    expect(body).toContain(`](${resource("issues/8")})`);
    expect(global.github.rest.issues.update).toHaveBeenCalledWith(expect.objectContaining({ state: "closed" }));
  });

  it("deduplicates canonical resource URLs without collapsing separate comments", async () => {
    writeManifest([
      { type: "add_comment", status: "success", url: `${resource("issues/1#issuecomment-11")}` },
      { type: "add_comment", status: "success", url: `${resource("issues/1")}?token=private#issuecomment-11` },
      { type: "add_comment", status: "success", url: resource("issues/1#issuecomment-12") },
    ]);
    const { buildCompletionReport } = await import("./complete_steering_issue.cjs");
    const report = buildCompletionReport(manifestRoot);
    expect(report.children[2].items).toHaveLength(2);
    expect(JSON.stringify(report)).not.toContain("private");
  });

  it("excludes failed, staged, deferred, non-creation, legacy, malformed, and unsafe results", async () => {
    writeManifest([
      null,
      [],
      "not an item",
      { type: "create_issue", status: "failure", url: resource("issues/1") },
      { type: "create_issue", status: "staged", url: resource("issues/2") },
      { type: "create_issue", status: "success", staged: true, url: resource("issues/3") },
      { type: "create_issue", status: "deferred", url: resource("issues/4") },
      { type: "create_issue", url: resource("issues/5") },
      { type: "update_issue", status: "success", url: resource("issues/6") },
      { type: "noop", status: "success", url: resource("issues/7") },
      { type: "create_issue", status: "success", url: "javascript:alert(1)" },
      { type: "create_issue", status: "success", url: "https://attacker.example/issues/1" },
      { type: "create_issue", status: "success", url: 123 },
      { type: "create_issue", status: "success" },
    ]);
    fs.writeFileSync(path.join(manifestRoot, "safeoutputs.jsonl"), JSON.stringify({ type: "create_issue", status: "success", url: resource("issues/99") }));
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).toHaveBeenCalledWith(expect.objectContaining({ body: "The workflow completed successfully." }));
    expect(global.github.rest.issues.update).toHaveBeenCalled();
  });

  it("recovers valid manifest entries around malformed lines", async () => {
    fs.writeFileSync(
      path.join(manifestRoot, "safe-output-items.jsonl"),
      [JSON.stringify({ type: "create_issue", status: "success", url: resource("issues/1") }), "{bad json", JSON.stringify({ type: "create_discussion", status: "success", url: resource("discussions/2") })].join("\n")
    );
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.core.warning).toHaveBeenCalledWith("Ignoring malformed safe-output manifest entry at line 2");
    const { body } = global.github.rest.issues.createComment.mock.calls[0][0];
    expect(body).toContain(`](${resource("issues/1")})`);
    expect(body).toContain(`](${resource("discussions/2")})`);
    expect(global.github.rest.issues.update).toHaveBeenCalled();
  });

  it.each(["missing", "empty", "unreadable"])("preserves the created pull request fallback with a %s manifest", async state => {
    if (state === "empty") writeManifest([]);
    if (state === "unreadable") fs.mkdirSync(path.join(manifestRoot, "safe-output-items.jsonl"));
    process.env.GH_AW_CREATED_PR_NUMBER = "100";
    process.env.GH_AW_CREATED_PR_URL = resource("pull/100");
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).toHaveBeenCalledWith(expect.objectContaining({ body: expect.stringContaining("[https://github.com/owner/repo/pull/100](https://github.com/owner/repo/pull/100)") }));
    expect(global.github.rest.issues.update).toHaveBeenCalledWith(expect.objectContaining({ state: "closed" }));
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it("splits oversized lists into bounded comments without dropping or duplicating items", async () => {
    writeManifest(Array.from({ length: 1000 }, (_, index) => ({ type: "create_issue", status: "success", url: resource(`issues/${index + 1}`) })));
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment.mock.calls.length).toBeGreaterThan(1);
    const bodies = global.github.rest.issues.createComment.mock.calls.map(([{ body }]) => body);
    for (const body of bodies) expect(body.length).toBeLessThanOrEqual(65536);
    for (let index = 1; index <= 1000; index++) expect(bodies.filter(body => body.includes(`](${resource(`issues/${index}`)})`))).toHaveLength(1);
    expect(global.core.warning).not.toHaveBeenCalled();
    expect(global.github.rest.issues.update).toHaveBeenCalled();
  });

  it("lists successful items with no canonical URL using their recorded identity", async () => {
    writeManifest([
      { type: "create_issue", status: "success", number: 12, repo: "owner/other" },
      { type: "add_comment", status: "success", id: 123, number: 7, repo: "owner/repo" },
      { type: "add_comment", status: "success", id: 456, number: 7, repo: "owner/repo" },
      { type: "submit_pull_request_review", status: "success", id: 789, number: 7, repo: "owner/repo" },
      { type: "create_discussion", status: "success", id: "D_123" },
      { type: "create_issue", status: "success", identifier: "ENG-123" },
    ]);
    writeManifest([{ type: "add_comment", status: "success", id: 123, number: 7, repo: "owner/repo" }], path.join(manifestRoot, "claims", "claim-1"));
    writeManifest([{ type: "submit_pull_request_review", status: "success", id: 789, number: 7, repo: "owner/repo" }], path.join(manifestRoot, "claims", "claim-2"));
    const { main } = await import("./complete_steering_issue.cjs");
    await main();
    const { body } = global.github.rest.issues.createComment.mock.calls[0][0];
    expect(body).toContain("owner/other \\#12 (URL unavailable)");
    expect(body).toContain("comment: owner/repo 123 (URL unavailable)");
    expect(body).toContain("comment: owner/repo 456 (URL unavailable)");
    expect(body.match(/comment: owner\/repo 123 \(URL unavailable\)/g)).toHaveLength(1);
    expect(body).toContain("pull request review: owner/repo 789 (URL unavailable)");
    expect(body.match(/pull request review: owner\/repo 789 \(URL unavailable\)/g)).toHaveLength(1);
    expect(body).not.toContain("\\#7 (URL unavailable)");
    expect(body).toContain("discussion: D\\_123 (URL unavailable)");
    expect(body).toContain("ENG-123 (URL unavailable)");
  });

  it("lists the real project status update and code-scanning autofix handler result shapes", async () => {
    const { extractCreatedItemFromResult } = await import("./safe_output_manifest.cjs");
    writeManifest([
      extractCreatedItemFromResult("create_project_status_update", { success: true, status_update_id: "PVTSU_123", project_id: "PVT_456", status: "ON_TRACK" }),
      extractCreatedItemFromResult("autofix_code_scanning_alert", { success: true, alertNumber: 12, autofixUrl: resource("security/code-scanning/12") }),
    ]);
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    const { body } = global.github.rest.issues.createComment.mock.calls[0][0];
    expect(body).toContain("project status update: PVTSU\\_123 (URL unavailable)");
    expect(body).toContain(`](${resource("security/code-scanning/12")})`);
  });

  it("lists actual review replies and grouped-issue comments as their created resources", async () => {
    const { extractCreatedItemFromResult } = await import("./safe_output_manifest.cjs");
    writeManifest([
      extractCreatedItemFromResult("reply_to_pull_request_review_comment", { success: true, comment_id: 123, reply_id: 456, reply_url: resource("pull/7#discussion_r456") }),
      extractCreatedItemFromResult("create_issue", { success: true, grouped: true, existingIssueNumber: 12, existingIssueUrl: resource("issues/12"), commentUrl: resource("issues/12#issuecomment-789") }),
    ]);
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    const { body } = global.github.rest.issues.createComment.mock.calls[0][0];
    expect(body).toContain(`](${resource("pull/7#discussion_r456")})`);
    expect(body).toContain(`](${resource("issues/12#issuecomment-789")})`);
    expect(body).not.toContain("discussion_r123");
    expect(body).not.toContain(`](${resource("issues/12")})`);
  });

  it.each(["null", "[]", "{invalid"])("tolerates malformed downstream result data %s", async needs => {
    process.env.GH_AW_NEEDS = needs;
    const { main } = await import("./complete_steering_issue.cjs");
    await main();
    expect(global.github.rest.issues.update).toHaveBeenCalled();
  });

  it("keeps the issue open when a downstream job was cancelled", async () => {
    process.env.GH_AW_NEEDS = JSON.stringify({ safe_outputs: { result: "cancelled" } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();
    expect(global.github.rest.issues.createComment).not.toHaveBeenCalled();
    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
  });

  it("removes WIP even when no pull request was created", async () => {
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).toHaveBeenCalledWith(expect.objectContaining({ body: "The workflow completed successfully." }));
    expect(global.github.rest.issues.update).toHaveBeenCalledWith(expect.objectContaining({ title: "Test workflow: completed", state: "closed" }));
  });

  it("closes the issue without overwriting a title that no longer starts with WIP", async () => {
    global.github.rest.issues.get.mockResolvedValue({ data: { title: "Manually edited title", state: "open" } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).toHaveBeenCalledWith({ owner: "owner", repo: "repo", issue_number: 42, state: "closed", state_reason: "completed" });
  });

  it("preserves a title changed while posting the completion comment", async () => {
    global.github.rest.issues.get.mockResolvedValueOnce({ data: { title: "[WIP] Example", state: "open" } }).mockResolvedValueOnce({ data: { title: "Manually edited title", state: "open" } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).toHaveBeenCalledWith({ owner: "owner", repo: "repo", issue_number: 42, state: "closed", state_reason: "completed" });
  });

  it("does not update an issue closed while posting the completion comment", async () => {
    global.github.rest.issues.get.mockResolvedValueOnce({ data: { title: "[WIP] Example", state: "open" } }).mockResolvedValueOnce({ data: { title: "Closed", state: "closed" } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Target is not an open issue"));
  });

  it("preserves valid Unicode when truncating a closed title", async () => {
    global.github.rest.issues.get.mockResolvedValue({ data: { title: `[WIP] ${"a".repeat(244)}😀: work in progress`, state: "open" } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).toHaveBeenCalledWith(expect.objectContaining({ title: `${"a".repeat(244)}: completed` }));
  });

  it.each([
    ["a closed issue", { state: "closed" }],
    ["a pull request", { state: "open", pull_request: {} }],
  ])("rejects %s without commenting or updating", async (_description, issue) => {
    global.github.rest.issues.get.mockResolvedValueOnce({ data: { title: "[WIP] Example", ...issue } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).not.toHaveBeenCalled();
    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Target is not an open issue"));
  });

  it("fails closed when the issue cannot be read", async () => {
    global.github.rest.issues.get.mockRejectedValue(new Error("read failed"));
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).not.toHaveBeenCalled();
    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("read failed"));
  });

  it("keeps the issue open when it was reused for failure reporting", async () => {
    process.env.GH_AW_FAILURE_ISSUE_NUMBER = "42";
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.github.rest.issues.get).not.toHaveBeenCalled();
    expect(global.core.info).toHaveBeenCalledWith("Keeping steering issue #42 open as the agent failure issue");
  });

  it("retries a rate-limited completion comment before closing the issue", async () => {
    vi.useFakeTimers();
    global.github.rest.issues.createComment.mockRejectedValueOnce(Object.assign(new Error("API rate limit exceeded for installation"), { status: 403 })).mockResolvedValueOnce({ data: {} });
    const { main } = await import("./complete_steering_issue.cjs");
    const completion = main();
    await vi.runAllTimersAsync();
    await completion;

    expect(global.github.rest.issues.createComment).toHaveBeenCalledTimes(2);
    expect(global.github.rest.issues.update).toHaveBeenCalledWith(expect.objectContaining({ issue_number: 42, state: "closed" }));
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it("fails visibly and leaves the issue open when a later completion chunk cannot be published", async () => {
    writeManifest(Array.from({ length: 1000 }, (_, index) => ({ type: "create_issue", status: "success", url: resource(`issues/${index + 1}`) })));
    global.github.rest.issues.createComment.mockResolvedValueOnce({ data: {} }).mockRejectedValueOnce(Object.assign(new Error("Resource not accessible by integration"), { status: 403 }));
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.createComment).toHaveBeenCalledTimes(2);
    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("leaving it open"));
    expect(global.core.info).not.toHaveBeenCalledWith("Closed steering issue #42");
  });

  it("retries a rate-limited closure without duplicating the completion comment", async () => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    global.github.rest.issues.update.mockRejectedValueOnce(Object.assign(new Error("API rate limit exceeded for installation"), { status: 403 }));
    const { main } = await import("./complete_steering_issue.cjs");
    const completion = main();
    await vi.runAllTimersAsync();
    await completion;

    expect(Date.now() - startedAt).toBeGreaterThanOrEqual(30_000);
    expect(global.github.rest.issues.createComment).toHaveBeenCalledTimes(1);
    expect(global.github.rest.issues.update).toHaveBeenCalledTimes(2);
    expect(global.core.info).toHaveBeenCalledWith("Closed steering issue #42");
    expect(global.core.setFailed).not.toHaveBeenCalled();
  });

  it("fails the step when rate limiting persists through all closure retries", async () => {
    vi.useFakeTimers();
    const startedAt = Date.now();
    global.github.rest.issues.update.mockRejectedValue(Object.assign(new Error("API rate limit exceeded for installation"), { status: 403 }));
    const { main } = await import("./complete_steering_issue.cjs");
    const completion = main();
    await vi.runAllTimersAsync();
    await completion;

    expect(global.github.rest.issues.update).toHaveBeenCalledTimes(4);
    expect(Date.now() - startedAt).toBeGreaterThanOrEqual(210_000);
    expect(Date.now() - startedAt).toBeLessThan(225_000);
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Failed to close steering issue #42:"));
    expect(global.core.info).not.toHaveBeenCalledWith("Closed steering issue #42");
  });

  it("fails the step without retrying a non-transient closure error", async () => {
    global.github.rest.issues.update.mockRejectedValue(Object.assign(new Error("Resource not accessible by integration"), { status: 403 }));
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).toHaveBeenCalledTimes(1);
    expect(global.core.setFailed).toHaveBeenCalledWith(expect.stringContaining("Failed to close steering issue #42:"));
  });

  it("keeps the issue open when a job failed and failure reporting did not complete", async () => {
    process.env.GH_AW_NEEDS = JSON.stringify({ agent: { result: "failure" } });
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.core.info).toHaveBeenCalledWith("Keeping steering issue #42 open because the workflow did not complete successfully");
  });

  it("does nothing when no steering issue was created", async () => {
    delete process.env.GH_AW_STEERING_ISSUE_NUMBER;
    const { main } = await import("./complete_steering_issue.cjs");
    await main();

    expect(global.github.rest.issues.update).not.toHaveBeenCalled();
    expect(global.core.info).toHaveBeenCalledWith("No steering issue to complete");
  });
});
