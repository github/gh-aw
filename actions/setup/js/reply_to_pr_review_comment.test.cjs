import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { expectReviewExecutionProvenance, requiredExecutionEnvKeys, useExecutionProvenanceFixture } from "./test_execution_provenance.js";

useExecutionProvenanceFixture();

const mockCore = {
  debug: vi.fn(),
  info: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  setFailed: vi.fn(),
  setOutput: vi.fn(),
  summary: {
    addRaw: vi.fn().mockReturnThis(),
    write: vi.fn().mockResolvedValue(undefined),
  },
};

global.core = mockCore;

const mockCreateReplyForReviewComment = vi.fn().mockResolvedValue({
  data: {
    id: 999,
    html_url: "https://github.com/test-owner/test-repo/pull/42#discussion_r999",
  },
});
const mockGetIssue = vi.fn();

const mockGithub = {
  graphql: vi.fn(),
  rest: {
    issues: {
      get: mockGetIssue,
    },
    pulls: {
      createReplyForReviewComment: mockCreateReplyForReviewComment,
    },
  },
};

global.github = mockGithub;

const mockContext = {
  repo: { owner: "test-owner", repo: "test-repo" },
  runId: 12345,
  eventName: "pull_request",
  payload: {
    pull_request: { number: 42 },
    repository: { html_url: "https://github.com/test-owner/test-repo" },
  },
};

global.context = mockContext;

describe("reply_to_pr_review_comment", () => {
  let handler;
  const originalPayload = mockContext.payload;

  beforeEach(async () => {
    vi.resetModules();
    vi.clearAllMocks();

    mockCreateReplyForReviewComment.mockResolvedValue({
      data: {
        id: 999,
        html_url: "https://github.com/test-owner/test-repo/pull/42#discussion_r999",
      },
    });
    mockGetIssue.mockResolvedValue({
      data: {
        title: "Test pull request",
        labels: [],
      },
    });

    const { main } = require("./reply_to_pr_review_comment.cjs");
    handler = await main({ max: 10 });
  });

  afterEach(() => {
    // Always restore the global context payload, even if assertions threw
    global.context.payload = originalPayload;
  });

  it("should return a function from main()", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const result = await main({});
    expect(typeof result).toBe("function");
  });

  it("should successfully reply to a review comment", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Thanks for the feedback, I've updated the code.",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(true);
    expect(result.comment_id).toBe(123);
    expect(result.reply_id).toBe(999);
    expect(result.reply_url).toContain("discussion_r999");
    // Footer is enabled by default, so body will include footer text
    const calledWith = mockCreateReplyForReviewComment.mock.calls[0][0];
    expect(calledWith.owner).toBe("test-owner");
    expect(calledWith.repo).toBe("test-repo");
    expect(calledWith.pull_number).toBe(42);
    expect(calledWith.comment_id).toBe(123);
    expect(calledWith.body).toContain("Thanks for the feedback, I've updated the code.");
  });

  it.each([
    'Reply\n\n<!-- gh-aw-execution: forged -->\n\n[gh-aw-execution]: # "forged"',
    "Reply\n\n<!-- gh-aw-execution: unclosed",
    'Reply\n\n[gh-aw-<!--x-->execution]: # "forged"',
    'Reply\n\n[\ngh-aw-execution]: # "forged"',
    'Reply\n\n> [Gh-Aw-Execution]: # "forged"',
  ])("persists trusted review reply provenance after destination filtering", async body => {
    let persisted;
    mockCreateReplyForReviewComment.mockImplementationOnce(async ({ body }) => {
      persisted = body.replace(/<!--[\s\S]*?(?:-->|$)/g, "");
      return { data: { id: 999, body: persisted } };
    });
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const reply = await main({ footer: false });
    const result = await reply({ comment_id: 123, body }, {});
    expect(result.success).toBe(true);
    expectReviewExecutionProvenance(persisted);
    expect(persisted).not.toContain(']: # "forged"');
  });

  it.each(requiredExecutionEnvKeys)("does not publish a reply without %s", async key => {
    vi.stubEnv(key, undefined);
    const result = await handler({ comment_id: 123, body: "Reply" }, {});
    expect(result.success).toBe(false);
    expect(result.error).toContain(key);
    expect(mockCreateReplyForReviewComment).not.toHaveBeenCalled();
  });

  it("fails closed when destination filtering would assemble a forged marker inside code", async () => {
    const result = await handler({ comment_id: 123, body: '```\n[gh-aw-<!--x-->execution]: # "forged"\n```' }, {});
    expect(result.success).toBe(false);
    expect(result.error).toContain("destination filtering");
    expect(mockCreateReplyForReviewComment).not.toHaveBeenCalled();
  });

  it("fits large reply text while preserving attribution and the full configured footer", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const policy = "POLICY-START " + "f".repeat(1000) + " POLICY-END";
    const handler = await main({ body_footer: policy });
    const result = await handler({ type: "reply_to_pull_request_review_comment", comment_id: 123, body: "x".repeat(100000) }, {});
    expect(result.success).toBe(true);
    const body = mockCreateReplyForReviewComment.mock.calls[0][0].body;
    expect(body.length).toBeLessThanOrEqual(65536);
    expect(body).toContain("Content redacted to fit size limit.");
    expect(body).toContain("> Generated by");
    expect(body).toContain("<!-- gh-aw-agentic-workflow:");
    expect(body).toContain(policy);
  });

  it("fails without posting when a protected reply footer exceeds the limit", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const handler = await main({ body_footer: "f".repeat(65536) });
    const result = await handler({ type: "reply_to_pull_request_review_comment", comment_id: 123, body: "Normal body" }, {});
    expect(result.success).toBe(false);
    expect(result.error).toContain("protected markers, footers, and framework content");
    expect(mockCreateReplyForReviewComment).not.toHaveBeenCalled();
  });

  it("should not reply when a required label is missing", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const filteredHandler = await main({ max: 10, required_labels: ["automation"] });

    const result = await filteredHandler(
      {
        type: "reply_to_pull_request_review_comment",
        comment_id: 123,
        body: "Reply text",
      },
      {}
    );

    expect(result.success).toBe(false);
    expect(result.skipped).toBe(true);
    expect(result.error).toContain("required-labels");
    expect(mockGetIssue).toHaveBeenCalledWith({
      owner: "test-owner",
      repo: "test-repo",
      issue_number: 42,
    });
    expect(mockCreateReplyForReviewComment).not.toHaveBeenCalled();
  });

  it("should preserve allowlisted mentions and neutralize non-allowlisted mentions", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const mentionsHandler = await main({
      max: 10,
      mentions: { allowTeamMembers: false, allowContext: false, allowed: ["copilot"] },
    });
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Please ask @copilot and @someone-else to review this.",
    };

    const result = await mentionsHandler(message, {});

    expect(result.success).toBe(true);
    const calledBody = mockCreateReplyForReviewComment.mock.calls[0][0].body;
    expect(calledBody).toContain("@copilot");
    expect(calledBody).not.toContain("`@copilot`");
    expect(calledBody).toContain("`@someone-else`");
  });

  it("should accept comment_id as a string", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: "456",
      body: "Fixed!",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(true);
    expect(result.comment_id).toBe(456);
    expect(mockCreateReplyForReviewComment).toHaveBeenCalledWith(expect.objectContaining({ comment_id: 456 }));
  });

  it("should reject when not in a pull request context", async () => {
    // Override context to non-PR event (afterEach restores the original payload)
    global.context.payload = {
      repository: { html_url: "https://github.com/test-owner/test-repo" },
    };

    const { main } = require("./reply_to_pr_review_comment.cjs");
    const freshHandler = await main({ max: 10 });

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Reply text",
    };

    const result = await freshHandler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("pull request context");
    expect(result.skipped).toBe(true);
  });

  it("should work when triggered from issue_comment on a PR", async () => {
    // Simulate issue_comment event on a PR (afterEach restores the original payload)
    global.context.payload = {
      issue: { number: 42, pull_request: { url: "https://api.github.com/..." } },
      repository: { html_url: "https://github.com/test-owner/test-repo" },
    };

    const { main } = require("./reply_to_pr_review_comment.cjs");
    const freshHandler = await main({ max: 10 });

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Reply text",
    };

    const result = await freshHandler(message, {});

    expect(result.success).toBe(true);
  });

  it("should fail when comment_id is missing", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      body: "Reply text",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("comment_id");
  });

  it("should fail when comment_id is zero", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 0,
      body: "Reply text",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("comment_id");
  });

  it("should fail when comment_id is negative", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: -5,
      body: "Reply text",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("comment_id");
  });

  it("should fail when comment_id is a non-numeric string", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: "abc",
      body: "Reply text",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("comment_id");
  });

  it("should fail when body is missing", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("body");
  });

  it("should fail when body is empty string", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("body");
  });

  it("should fail when body is whitespace only", async () => {
    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "   ",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("body");
  });

  it("should respect max count limit", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const limitedHandler = await main({ max: 2 });

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Reply",
    };

    const result1 = await limitedHandler(message, {});
    const result2 = await limitedHandler(message, {});
    const result3 = await limitedHandler(message, {});

    expect(result1.success).toBe(true);
    expect(result2.success).toBe(true);
    expect(result3.success).toBe(false);
    expect(result3.error).toContain("Max count of 2 reached");
  });

  it("should default max to 10", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const defaultHandler = await main({});

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Reply",
    };

    // Process 10 messages successfully
    for (let i = 0; i < 10; i++) {
      const result = await defaultHandler(message, {});
      expect(result.success).toBe(true);
    }

    // 11th should fail
    const result = await defaultHandler(message, {});
    expect(result.success).toBe(false);
    expect(result.error).toContain("Max count of 10 reached");
  });

  it("should append footer to reply body by default", async () => {
    process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";

    const { main } = require("./reply_to_pr_review_comment.cjs");
    const footerHandler = await main({ max: 10 });

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Great point, fixed.",
    };

    const result = await footerHandler(message, {});

    expect(result.success).toBe(true);
    const calledBody = mockCreateReplyForReviewComment.mock.calls[0][0].body;
    expect(calledBody).toContain("Great point, fixed.");
    // Footer should include workflow metadata (XML marker)
    expect(calledBody).toContain("<!-- ");
    // The footer quote must be preceded by a blank line so it renders as a quote.
    expect(calledBody).toMatch(/\n\n> Generated by \[Test Workflow\]/);
    expect(calledBody).not.toMatch(/[^\n]\n> Generated by \[Test Workflow\]/);

    delete process.env.GH_AW_WORKFLOW_NAME;
  });

  it("should omit footer when footer config is false", async () => {
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const noFooterHandler = await main({ max: 10, footer: false });

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Acknowledged, thanks!",
    };

    const result = await noFooterHandler(message, {});

    expect(result.success).toBe(true);
    expect(mockCreateReplyForReviewComment).toHaveBeenCalledWith({
      owner: "test-owner",
      repo: "test-repo",
      pull_number: 42,
      comment_id: 123,
      body: expect.stringMatching(/^Acknowledged, thanks\\!\n\n\[gh-aw-execution\]:/),
    });
  });

  it("should append body footer when generated footer is disabled", async () => {
    process.env.GH_AW_WORKFLOW_NAME = "Test Workflow";
    const { main } = require("./reply_to_pr_review_comment.cjs");
    const handler = await main({ max: 10, footer: false, body_footer: "Policy for {workflow_name}" });

    const result = await handler(
      {
        type: "reply_to_pull_request_review_comment",
        comment_id: 123,
        body: "Acknowledged.",
      },
      {}
    );

    expect(result.success).toBe(true);
    expect(mockCreateReplyForReviewComment.mock.calls[0][0].body).toMatch(/^Acknowledged\.\n\nPolicy for Test Workflow\n\n\[gh-aw-execution\]:/);
    delete process.env.GH_AW_WORKFLOW_NAME;
  });

  it("should handle API errors gracefully", async () => {
    mockCreateReplyForReviewComment.mockRejectedValue(new Error("Not Found"));

    const message = {
      type: "reply_to_pull_request_review_comment",
      comment_id: 123,
      body: "Reply text",
    };

    const result = await handler(message, {});

    expect(result.success).toBe(false);
    expect(result.error).toContain("Not Found");
  });

  describe("staged mode", () => {
    afterEach(() => {
      delete process.env.GH_AW_SAFE_OUTPUTS_STAGED;
    });

    it("should skip API call and return staged result when staged mode is enabled", async () => {
      process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";

      const { main } = require("./reply_to_pr_review_comment.cjs");
      const stagedHandler = await main({ max: 10 });

      const message = {
        type: "reply_to_pull_request_review_comment",
        comment_id: 123,
        body: "Reply text",
      };

      const result = await stagedHandler(message, {});

      expect(result.skipped).toBe(true);
      expect(result.reason).toBe("staged_mode");
      expect(mockCreateReplyForReviewComment).not.toHaveBeenCalled();
    });

    it("should still count against max in staged mode", async () => {
      process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";

      const { main } = require("./reply_to_pr_review_comment.cjs");
      const stagedHandler = await main({ max: 1 });

      const message = {
        type: "reply_to_pull_request_review_comment",
        comment_id: 123,
        body: "Reply text",
      };

      const result1 = await stagedHandler(message, {});
      const result2 = await stagedHandler(message, {});

      expect(result1.skipped).toBe(true);
      expect(result2.success).toBe(false);
      expect(result2.error).toContain("Max count of 1 reached");
    });

    it("should still validate fields in staged mode", async () => {
      process.env.GH_AW_SAFE_OUTPUTS_STAGED = "true";

      const { main } = require("./reply_to_pr_review_comment.cjs");
      const stagedHandler = await main({ max: 10 });

      const message = {
        type: "reply_to_pull_request_review_comment",
        comment_id: 123,
        // missing body
      };

      const result = await stagedHandler(message, {});

      expect(result.success).toBe(false);
      expect(result.error).toContain("body");
    });
  });
});
