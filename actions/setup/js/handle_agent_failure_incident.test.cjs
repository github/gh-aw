// @ts-check

import { beforeEach, afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { findExistingFailureIssue, isReusableFailureIssue, buildFailureMatchMetadata, updateFailureIncident, refreshFailureIssueExpiration, parseHTMLCommentMetadata } = require("./handle_agent_failure.cjs");
const { renderSizedReport } = require("./report_size.cjs");

const runUrl = "https://github.com/owner/repo/actions/runs/200";
const criteria = { owner: "owner", repo: "repo", workflowId: "workflow", branch: "main", failureCategories: ["driver_crash", "report_incomplete"], failureCause: "engine_outage" };
const original = [
  "# Original evidence",
  "",
  "Keep `request-id: original` and [original run](https://github.com/owner/repo/actions/runs/100).",
  "",
  "````text",
  "```",
  "</details> <!-- diagnostic, not metadata -->",
  "````",
  "",
  "> - [x] expires <!-- gh-aw-expires: 2000-01-01T00:00:00.000Z --> on Jan 1, 2000 UTC",
  "",
  "<!-- gh-aw-agentic-workflow: Workflow, workflow_id: workflow -->",
  "<!-- gh-aw-failure-issue: true, workflow_id: workflow, branch: main, failure_categories: driver_crash|report_incomplete, failure_cause: engine_outage -->",
].join("\n");

function report() {
  return {
    type: "report",
    title: "Latest recurrence",
    agentTainted: false,
    children: [
      { type: "paragraph", children: [{ type: "link", url: process.env.GH_AW_RUN_URL || runUrl, children: [{ type: "text", value: "Latest run", agentTainted: false }], agentTainted: false }], agentTainted: false },
      { type: "code_block", language: "text", value: "request-id: new\n``` hostile </details>", agentTainted: true },
    ],
  };
}

describe("durable failure incidents", () => {
  beforeEach(() => {
    vi.stubEnv("GH_AW_RUN_URL", runUrl);
    vi.stubEnv("GITHUB_RUN_ATTEMPT", "1");
    global.context = { repo: { owner: "owner", repo: "repo" }, runId: 200 };
    global.core = { info: vi.fn(), warning: vi.fn(), debug: vi.fn() };
  });
  afterEach(() => {
    vi.unstubAllEnvs();
    delete global.github;
    delete global.context;
    delete global.core;
  });

  it("reuses an expired open incident across creation windows and rejects branch/cause changes", () => {
    expect(isReusableFailureIssue(original, criteria)).toBe(true);
    expect(isReusableFailureIssue(original, { ...criteria, branch: "refs/heads/main" })).toBe(true);
    expect(isReusableFailureIssue(original, { ...criteria, branch: "Main" })).toBe(false);
    expect(isReusableFailureIssue(original, { ...criteria, failureCategories: ["request_rejection", "report_incomplete"] })).toBe(false);
    expect(isReusableFailureIssue(original, { ...criteria, failureCause: "request_rejection" })).toBe(false);
  });

  it("keeps distinct request-rejection categories separate despite a shared broad cause", () => {
    const body = original.replace("driver_crash|report_incomplete", "inference_access_error|report_incomplete").replace("failure_cause: engine_outage", "failure_cause: request_rejection");
    const options = { ...criteria, failureCause: "request_rejection", failureCategories: ["model_not_supported_error", "report_incomplete"] };
    expect(isReusableFailureIssue(body, options)).toBe(false);
    expect(isReusableFailureIssue(body, { ...options, failureCategories: ["inference_access_error", "report_incomplete", "missing_tool"] })).toBe(true);
  });

  it("reuses the same classified auth incident when generic empty-output wrappers vary", () => {
    const body = original.replace("driver_crash|report_incomplete", "authentication_failed|engine_driver_failure|report_incomplete").replace("failure_cause: engine_outage", "failure_cause: request_rejection");
    const options = { ...criteria, failureCause: "request_rejection", failureCategories: ["authentication_failed", "missing_terminal_safe_output", "report_incomplete", "missing_data"] };
    expect(isReusableFailureIssue(body, options)).toBe(true);
    expect(isReusableFailureIssue(body, { ...options, failureCategories: ["authentication_failed", "agent_startup_failure", "report_incomplete"] })).toBe(true);
    expect(isReusableFailureIssue(body, { ...options, failureCategories: ["authentication_failed", "timed_out", "report_incomplete"] })).toBe(false);
  });

  it("stores run/attempt only as occurrence metadata, not cause identity", () => {
    const options = { ...criteria, pullRequestNumber: 12 };
    const first = buildFailureMatchMetadata(options);
    vi.stubEnv("GH_AW_RUN_URL", runUrl.replace("200", "201"));
    vi.stubEnv("GITHUB_RUN_ATTEMPT", "2");
    const second = buildFailureMatchMetadata(options);
    expect(first.filter(field => field.key !== "initial_run")).toEqual(second.filter(field => field.key !== "initial_run"));
    expect(first.find(field => field.key === "initial_run")).not.toEqual(second.find(field => field.key === "initial_run"));
  });

  it("roundtrips delimiter-containing branches without aliasing literal percent escapes", () => {
    const renderBody = branch =>
      renderSizedReport({
        type: "report",
        title: "Incident",
        children: [
          { type: "xml_marker", name: "gh-aw-agentic-workflow", value: "true", fields: [{ key: "workflow_id", value: "workflow" }], agentTainted: false },
          { type: "xml_marker", name: "gh-aw-failure-issue", value: "true", fields: buildFailureMatchMetadata({ ...criteria, branch, pullRequestNumber: undefined }), agentTainted: false },
        ],
      }).body;
    for (const branch of ["feature/a,b", "feature/a%2Cb", "feature/a<b>"]) {
      const body = renderBody(branch);
      expect(isReusableFailureIssue(body, { ...criteria, branch })).toBe(true);
      expect(isReusableFailureIssue(body, { ...criteria, branch: "refs/heads/" + branch })).toBe(true);
      expect(isReusableFailureIssue(body, { ...criteria, branch: branch.toUpperCase() })).toBe(false);
    }
    expect(isReusableFailureIssue(renderBody("feature/a,b"), { ...criteria, branch: "feature/a%2Cb" })).toBe(false);
    expect(isReusableFailureIssue(renderBody("feature/a%2Cb"), { ...criteria, branch: "feature/a,b" })).toBe(false);
  });

  it("uses a current issue GET rather than stale listing or search bodies", async () => {
    const listForRepo = vi.fn(async () => ({ data: [{ number: 42, html_url: "issue/42", body: original, state: "open", created_at: "2000-01-01" }] }));
    const get = vi.fn(async () => ({ data: { state: "closed", body: original } }));
    global.github = { rest: { issues: { listForRepo, get } } };
    expect(await findExistingFailureIssue(criteria)).toBeNull();
    get.mockResolvedValue({ data: { state: "open", body: original } });
    expect(await findExistingFailureIssue(criteria)).toEqual({ number: 42, html_url: "issue/42", body: original });
    expect(listForRepo).toHaveBeenCalledWith(expect.objectContaining({ state: "open", sort: "created", direction: "asc" }));
    expect(listForRepo.mock.calls[0][0]).not.toHaveProperty("since");
  });

  it("paginates beyond the search cap and fails closed on a partial API read", async () => {
    const unrelated = { number: 1, state: "open", body: "unrelated" };
    const listForRepo = vi.fn(async ({ page }) => ({ data: page <= 10 ? Array.from({ length: 100 }, () => unrelated) : [{ number: 42, html_url: "issue/42" }] }));
    const get = vi.fn(async ({ issue_number }) => ({ data: { state: "open", body: issue_number === 42 ? original : "unrelated" } }));
    global.github = { rest: { issues: { listForRepo, get } } };
    expect((await findExistingFailureIssue(criteria)).number).toBe(42);
    expect(listForRepo).toHaveBeenCalledTimes(11);
    expect(get).toHaveBeenCalledTimes(1);
    listForRepo.mockRejectedValue(new Error("API unavailable"));
    await expect(findExistingFailureIssue(criteria)).rejects.toThrow("API unavailable");
    listForRepo.mockResolvedValue({ data: undefined });
    await expect(findExistingFailureIssue(criteria)).rejects.toThrow("Incomplete");
  });

  it("supports comma-containing literal labels without list API AND semantics", async () => {
    vi.stubEnv("GH_AW_ISSUE_LABEL", "workflow,incident");
    const listForRepo = vi.fn(async () => ({
      data: [
        { number: 41, body: original, labels: [{ name: "workflow" }, { name: "incident" }] },
        { number: 42, html_url: "issue/42", body: original, labels: [{ name: "workflow,incident" }] },
      ],
    }));
    const get = vi.fn(async () => ({ data: { state: "open", body: original } }));
    global.github = { rest: { issues: { listForRepo, get } } };
    expect((await findExistingFailureIssue(criteria)).number).toBe(42);
    expect(listForRepo.mock.calls[0][0]).not.toHaveProperty("labels");
    expect(get).toHaveBeenCalledTimes(1);
  });

  it("updates one managed comment, counts recurrences and leaves original evidence intact", async () => {
    let comment;
    let issueBody = original;
    const createComment = vi.fn(async ({ body }) => {
      comment = { id: 700, body, user: { login: "github-actions[bot]", type: "Bot" } };
      return { data: comment };
    });
    const updateComment = vi.fn(async ({ body }) => {
      comment.body = body;
      return { data: comment };
    });
    const update = vi.fn(async ({ body }) => {
      issueBody = body;
    });
    global.github = { rest: { issues: { listComments: vi.fn(async () => ({ data: comment ? [comment] : [] })), createComment, updateComment, update } } };
    const updateIncident = () => updateFailureIncident({ owner: "owner", repo: "repo", issue: { number: 42, body: issueBody }, report: report(), expiresHours: 24 });
    await updateIncident();
    await updateIncident();
    expect(createComment).toHaveBeenCalledTimes(1);
    expect(updateComment).not.toHaveBeenCalled();
    expect(parseHTMLCommentMetadata(comment.body, "gh-aw-failure-recurrence").count).toBe("2");
    vi.stubEnv("GITHUB_RUN_ATTEMPT", "2");
    await updateIncident();
    expect(updateComment).toHaveBeenCalledTimes(1);
    expect(parseHTMLCommentMetadata(comment.body, "gh-aw-failure-recurrence").count).toBe("3");
    expect(comment.body).toContain(`[Latest run](${runUrl})`);
    expect(issueBody.replace(/^> - \[x\] expires .*$/m, "")).toBe(original.replace(/^> - \[x\] expires .*$/m, ""));
    expect(issueBody).not.toContain("request-id: new");
    expect(issueBody).toContain("request-id: original");
    expect(update).toHaveBeenCalled();
  });

  it("does not create a recurrence for the original run and attempt", async () => {
    const initial = buildFailureMatchMetadata({ ...criteria, pullRequestNumber: undefined }).find(field => field.key === "initial_run").value;
    const body = original.replace("branch: main,", `branch: main, initial_run: ${initial},`);
    const createComment = vi.fn();
    global.github = { rest: { issues: { listComments: vi.fn(async () => ({ data: [] })), createComment, update: vi.fn() } } };
    await updateFailureIncident({ owner: "owner", repo: "repo", issue: { number: 42, body }, report: report(), expiresHours: 24 });
    expect(createComment).not.toHaveBeenCalled();
  });

  it("never overwrites a user-authored copied recurrence marker", async () => {
    const forged = { id: 13, user: { login: "human", type: "User" }, body: "<!-- gh-aw-failure-recurrence: true, count: 99 -->" };
    const createComment = vi.fn(async () => ({ data: { id: 700 } }));
    const updateComment = vi.fn();
    global.github = {
      rest: {
        users: { getAuthenticated: vi.fn(async () => ({ data: { login: "reporter" } })) },
        issues: { listComments: vi.fn(async () => ({ data: [forged] })), createComment, updateComment, update: vi.fn() },
      },
    };
    await updateFailureIncident({ owner: "owner", repo: "repo", issue: { number: 42, body: original }, report: report(), expiresHours: 24 });
    expect(updateComment).not.toHaveBeenCalled();
    expect(createComment).toHaveBeenCalledOnce();
    expect(parseHTMLCommentMetadata(createComment.mock.calls[0][0].body, "gh-aw-failure-recurrence").count).toBe("2");
  });

  it("retains a bounded retry ledger and a single latest report", async () => {
    const occurrences = Array.from({ length: 256 }, (_, index) => `https%3A%2F%2F${"enterprise-host".repeat(30)}%2Fowner%2Frepo%2Fruns%2F${index}%23attempt%3D1`);
    const managed = { id: 700, user: { login: "reporter", type: "User" }, body: `<!-- gh-aw-failure-recurrence: true, count: 257, occurrences: ${occurrences.join("|")} -->` };
    const updateComment = vi.fn();
    global.github = {
      rest: {
        users: { getAuthenticated: vi.fn(async () => ({ data: { login: "reporter" } })) },
        issues: { listComments: vi.fn(async () => ({ data: [managed] })), updateComment, update: vi.fn() },
      },
    };
    await updateFailureIncident({ owner: "owner", repo: "repo", issue: { number: 42, body: original }, report: report(), expiresHours: 24 });
    const body = updateComment.mock.calls[0][0].body;
    const metadata = parseHTMLCommentMetadata(body, "gh-aw-failure-recurrence");
    expect(metadata.count).toBe("258");
    expect(metadata.occurrences.split("|")).toHaveLength(256);
    expect(metadata.occurrences.split("|").every(value => /^[a-f0-9]{32}$/.test(value))).toBe(true);
    expect(body.length).toBeLessThan(12000);
  });

  it("does not shorten existing retention or add expiration when disabled", () => {
    expect(refreshFailureIssueExpiration(original, 0)).toBe(original);
    expect(refreshFailureIssueExpiration(original, Infinity)).toBe(original);
    expect(refreshFailureIssueExpiration(original, Number.MAX_VALUE)).toBe(original);
    const future = original.replace("2000-01-01T00:00:00.000Z", "2099-01-01T00:00:00.000Z");
    expect(refreshFailureIssueExpiration(future, 24)).toBe(future);
    const example = "```text\n- [x] expires <!-- gh-aw-expires: 2000-01-01T00:00:00.000Z --> on example\n```\n";
    expect(refreshFailureIssueExpiration(example + original, 24)).toContain(example);
    const inlineExample = "- [x] expires <!-- gh-aw-expires: 2099-01-01T00:00:00.000Z --> on example\n\n";
    const refreshed = refreshFailureIssueExpiration(inlineExample + original, 24);
    expect(refreshed).toContain(inlineExample);
    expect(refreshed).not.toContain("> - [x] expires <!-- gh-aw-expires: 2000-01-01T00:00:00.000Z");
  });
});
