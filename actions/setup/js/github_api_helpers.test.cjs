import { describe, it, expect, beforeEach, vi } from "vitest";

const mockCore = {
  info: vi.fn(),
};

global.core = mockCore;

describe("github_api_helpers.cjs", () => {
  let getFileContent;
  let logGraphQLError;
  let fetchAllRepoLabels;
  let applyIssueLabelChanges;
  let resolveTopLevelDiscussionCommentId;
  let createDiscussionComment;
  let mockGithub;

  beforeEach(async () => {
    vi.clearAllMocks();

    mockGithub = {
      rest: {
        repos: {
          getContent: vi.fn(),
        },
      },
    };

    // Dynamically import the module
    const module = await import("./github_api_helpers.cjs");
    getFileContent = module.getFileContent;
    logGraphQLError = module.logGraphQLError;
    fetchAllRepoLabels = module.fetchAllRepoLabels;
    applyIssueLabelChanges = module.applyIssueLabelChanges;
    resolveTopLevelDiscussionCommentId = module.resolveTopLevelDiscussionCommentId;
    createDiscussionComment = module.createDiscussionComment;
  });

  describe("getFileContent", () => {
    it("should fetch and decode base64 file content", async () => {
      const fileContent = "Hello, World!";
      mockGithub.rest.repos.getContent.mockResolvedValueOnce({
        data: {
          type: "file",
          encoding: "base64",
          content: Buffer.from(fileContent).toString("base64"),
        },
      });

      const result = await getFileContent(mockGithub, "owner", "repo", "file.txt", "main");

      expect(result.content).toBe(fileContent);
      expect(result.errorStatus).toBeNull();
      expect(mockGithub.rest.repos.getContent).toHaveBeenCalledWith({
        owner: "owner",
        repo: "repo",
        path: "file.txt",
        ref: "main",
      });
    });

    it("should handle non-base64 content", async () => {
      const fileContent = "Plain text content";
      mockGithub.rest.repos.getContent.mockResolvedValueOnce({
        data: {
          type: "file",
          encoding: "utf-8",
          content: fileContent,
        },
      });

      const result = await getFileContent(mockGithub, "owner", "repo", "file.txt", "main");

      expect(result.content).toBe(fileContent);
      expect(result.errorStatus).toBeNull();
    });

    it("should return null content for directory paths", async () => {
      mockGithub.rest.repos.getContent.mockResolvedValueOnce({
        data: [
          { name: "file1.txt", type: "file" },
          { name: "file2.txt", type: "file" },
        ],
      });

      const result = await getFileContent(mockGithub, "owner", "repo", "directory", "main");

      expect(result.content).toBeNull();
      expect(result.errorStatus).toBeNull();
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("is a directory"));
    });

    it("should return null content for non-file types", async () => {
      mockGithub.rest.repos.getContent.mockResolvedValueOnce({
        data: {
          type: "symlink",
          encoding: "base64",
          content: "link-content",
        },
      });

      const result = await getFileContent(mockGithub, "owner", "repo", "symlink.txt", "main");

      expect(result.content).toBeNull();
      expect(result.errorStatus).toBeNull();
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("is not a file"));
    });

    it("should handle API errors gracefully and return errorStatus", async () => {
      const error = new Error("API error");
      error.status = 404;
      mockGithub.rest.repos.getContent.mockRejectedValueOnce(error);

      const result = await getFileContent(mockGithub, "owner", "repo", "file.txt", "main");

      expect(result.content).toBeNull();
      expect(result.errorStatus).toBe(404);
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Could not fetch content"));
    });

    it("should return null errorStatus when error has no status", async () => {
      mockGithub.rest.repos.getContent.mockRejectedValueOnce(new Error("API error"));

      const result = await getFileContent(mockGithub, "owner", "repo", "file.txt", "main");

      expect(result.content).toBeNull();
      expect(result.errorStatus).toBeNull();
    });

    it("should handle missing content field", async () => {
      mockGithub.rest.repos.getContent.mockResolvedValueOnce({
        data: {
          type: "file",
          encoding: "base64",
          // content field is missing
        },
      });

      const result = await getFileContent(mockGithub, "owner", "repo", "file.txt", "main");

      expect(result.content).toBeNull();
      expect(result.errorStatus).toBeNull();
    });
  });

  describe("logGraphQLError", () => {
    it("should log operation name and message", () => {
      const error = new Error("Something went wrong");
      logGraphQLError(error, "test operation");

      expect(mockCore.info).toHaveBeenCalledWith("GraphQL error during: test operation");
      expect(mockCore.info).toHaveBeenCalledWith("Message: Something went wrong");
    });

    it("should log errors array with type, path, and locations", () => {
      const error = Object.assign(new Error("GraphQL error"), {
        errors: [
          {
            type: "NOT_FOUND",
            message: "Resource not found",
            path: ["repository", "discussion"],
            locations: [{ line: 1, column: 1 }],
          },
        ],
      });

      logGraphQLError(error, "test");

      expect(mockCore.info).toHaveBeenCalledWith("Errors array (1 error(s)):");
      expect(mockCore.info).toHaveBeenCalledWith("  [1] Resource not found");
      expect(mockCore.info).toHaveBeenCalledWith("      Type: NOT_FOUND");
      expect(mockCore.info).toHaveBeenCalledWith('      Path: ["repository","discussion"]');
    });

    it("should log HTTP status when present", () => {
      const error = Object.assign(new Error("Unauthorized"), { status: 401 });
      logGraphQLError(error, "test");

      expect(mockCore.info).toHaveBeenCalledWith("HTTP status: 401");
    });

    it("should omit request and response payloads when present", () => {
      const sentinel = "sentinel-secret";
      const error = Object.assign(new Error("Error"), {
        request: { headers: { Authorization: sentinel } },
        data: { repository: sentinel },
      });
      logGraphQLError(error, "test");

      expect(mockCore.info).toHaveBeenCalledWith("Request details omitted");
      expect(mockCore.info).toHaveBeenCalledWith("Response data omitted");
      expect(JSON.stringify(mockCore.info.mock.calls)).not.toContain(sentinel);
    });

    it("should show insufficientScopesHint when INSUFFICIENT_SCOPES error is present", () => {
      const error = Object.assign(new Error("Scopes error"), {
        errors: [{ type: "INSUFFICIENT_SCOPES", message: "Missing scope" }],
      });

      logGraphQLError(error, "test", {
        insufficientScopesHint: "You need to add permission X.",
      });

      expect(mockCore.info).toHaveBeenCalledWith("You need to add permission X.");
    });

    it("should not show insufficientScopesHint when no INSUFFICIENT_SCOPES error", () => {
      const error = Object.assign(new Error("Other error"), {
        errors: [{ type: "NOT_FOUND", message: "Not found" }],
      });

      logGraphQLError(error, "test", {
        insufficientScopesHint: "You need to add permission X.",
      });

      expect(mockCore.info).not.toHaveBeenCalledWith("You need to add permission X.");
    });

    it("should show notFoundHint when NOT_FOUND error is present and no predicate", () => {
      const error = Object.assign(new Error("Not found"), {
        errors: [{ type: "NOT_FOUND", message: "Resource missing" }],
      });

      logGraphQLError(error, "test", {
        notFoundHint: "Check the resource ID.",
      });

      expect(mockCore.info).toHaveBeenCalledWith("Check the resource ID.");
    });

    it("should show notFoundHint only when notFoundPredicate returns true", () => {
      const errorWithMatch = Object.assign(new Error("projectV2 not found"), {
        errors: [{ type: "NOT_FOUND", message: "projectV2 not found" }],
      });
      const errorNoMatch = Object.assign(new Error("discussion not found"), {
        errors: [{ type: "NOT_FOUND", message: "discussion not found" }],
      });

      const hints = {
        notFoundHint: "Check project settings.",
        notFoundPredicate: /** @param {string} msg */ msg => /projectV2\b/.test(msg),
      };

      logGraphQLError(errorWithMatch, "test", hints);
      expect(mockCore.info).toHaveBeenCalledWith("Check project settings.");

      vi.clearAllMocks();

      logGraphQLError(errorNoMatch, "test", hints);
      expect(mockCore.info).not.toHaveBeenCalledWith("Check project settings.");
    });

    it("should work without hints (no hints argument)", () => {
      const error = Object.assign(new Error("Error"), {
        errors: [{ type: "INSUFFICIENT_SCOPES", message: "Missing scope" }],
      });

      // Should not throw - just logs the generic info without hints
      expect(() => logGraphQLError(error, "test")).not.toThrow();
      expect(mockCore.info).toHaveBeenCalledWith("GraphQL error during: test");
    });
  });

  describe("fetchAllRepoLabels", () => {
    it("should return all labels from a single page", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        repository: {
          labels: {
            nodes: [
              { id: "LA_1", name: "bug" },
              { id: "LA_2", name: "enhancement" },
            ],
            pageInfo: { hasNextPage: false, endCursor: null },
          },
        },
      });

      const result = await fetchAllRepoLabels({ graphql: mockGraphql }, "owner", "repo");

      expect(result).toEqual([
        { id: "LA_1", name: "bug" },
        { id: "LA_2", name: "enhancement" },
      ]);
      expect(mockGraphql).toHaveBeenCalledTimes(1);
      expect(mockGraphql).toHaveBeenCalledWith(expect.stringContaining("labels(first: 100"), {
        owner: "owner",
        repo: "repo",
        cursor: null,
      });
    });

    it("should paginate through multiple pages and return all labels", async () => {
      const mockGraphql = vi
        .fn()
        .mockResolvedValueOnce({
          repository: {
            labels: {
              nodes: [
                { id: "LA_1", name: "bug" },
                { id: "LA_2", name: "enhancement" },
              ],
              pageInfo: { hasNextPage: true, endCursor: "cursor_page1" },
            },
          },
        })
        .mockResolvedValueOnce({
          repository: {
            labels: {
              nodes: [{ id: "LA_3", name: "automation" }],
              pageInfo: { hasNextPage: false, endCursor: null },
            },
          },
        });

      const result = await fetchAllRepoLabels({ graphql: mockGraphql }, "owner", "repo");

      expect(result).toEqual([
        { id: "LA_1", name: "bug" },
        { id: "LA_2", name: "enhancement" },
        { id: "LA_3", name: "automation" },
      ]);
      expect(mockGraphql).toHaveBeenCalledTimes(2);
      expect(mockGraphql).toHaveBeenNthCalledWith(1, expect.stringContaining("labels(first: 100"), {
        owner: "owner",
        repo: "repo",
        cursor: null,
      });
      expect(mockGraphql).toHaveBeenNthCalledWith(2, expect.stringContaining("labels(first: 100"), {
        owner: "owner",
        repo: "repo",
        cursor: "cursor_page1",
      });
    });

    it("should return empty array when repository has no labels", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        repository: {
          labels: {
            nodes: [],
            pageInfo: { hasNextPage: false, endCursor: null },
          },
        },
      });

      const result = await fetchAllRepoLabels({ graphql: mockGraphql }, "owner", "repo");

      expect(result).toEqual([]);
      expect(mockGraphql).toHaveBeenCalledTimes(1);
    });

    it("should handle missing labels data gracefully", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        repository: { labels: null },
      });

      const result = await fetchAllRepoLabels({ graphql: mockGraphql }, "owner", "repo");

      expect(result).toEqual([]);
    });
  });

  describe("applyIssueLabelChanges", () => {
    it("preserves labels added after the caller reads the issue", async () => {
      const repositoryLabels = [
        { id: "LA_old", name: "old" },
        { id: "LA_new", name: "new" },
        { id: "LA_unrelated", name: "unrelated" },
        { id: "LA_concurrent", name: "concurrent" },
      ];
      let issueLabels = ["old", "unrelated"];
      const graphql = vi.fn(async (query, variables) => {
        if (query.includes("repository(owner:")) {
          return {
            repository: {
              labels: {
                nodes: repositoryLabels,
                pageInfo: { hasNextPage: false, endCursor: null },
              },
            },
          };
        }

        issueLabels.push("concurrent");
        issueLabels = issueLabels.filter(name => !variables.removeLabelIds.includes(`LA_${name}`));
        issueLabels.push(...variables.addLabelIds.map(id => repositoryLabels.find(label => label.id === id).name));
        return {
          removeLabelsFromLabelable: {
            labelable: { labels: { nodes: issueLabels.map(name => ({ name })) } },
          },
          addLabelsToLabelable: {
            labelable: { labels: { nodes: issueLabels.map(name => ({ name })) } },
          },
        };
      });

      const result = await applyIssueLabelChanges(
        { graphql },
        {
          owner: "owner",
          repo: "repo",
          labelableId: "I_issue",
          labelsToRemove: ["old"],
          labelsToAdd: [{ name: "new" }],
          currentLabels: ["old", "unrelated"],
        }
      );

      expect(result).toEqual(["unrelated", "concurrent", "new"]);
      expect(graphql.mock.calls[1][0]).toContain("removeLabelsFromLabelable");
      expect(graphql.mock.calls[1][0]).toContain("addLabelsToLabelable");
      expect(graphql.mock.calls[1][1]).toMatchObject({
        labelableId: "I_issue",
        removeLabelIds: ["LA_old"],
        addLabelIds: ["LA_new"],
      });
    });

    it("ignores removals absent from the current labels or repository while still adding labels", async () => {
      const repositoryLabels = [
        { id: "LA_existing", name: "existing" },
        { id: "LA_not_current", name: "not-current" },
        { id: "LA_new", name: "new" },
      ];
      const graphql = vi.fn(async () => ({
        addLabelsToLabelable: {
          labelable: { labels: { nodes: [{ name: "existing" }, { name: "new" }] } },
        },
      }));

      const result = await applyIssueLabelChanges(
        { graphql },
        {
          owner: "owner",
          repo: "repo",
          labelableId: "I_issue",
          labelsToRemove: ["not-current", "deleted"],
          labelsToAdd: [{ name: "new" }],
          currentLabels: ["existing", "deleted"],
          repositoryLabels,
        }
      );

      expect(result).toEqual(["existing", "new"]);
      expect(graphql).toHaveBeenCalledTimes(1);
      expect(graphql.mock.calls[0][0]).not.toContain("removeLabelsFromLabelable");
      expect(graphql.mock.calls[0][1]).toMatchObject({ addLabelIds: ["LA_new"] });
    });

    it("still rejects an add label missing from the repository", async () => {
      await expect(
        applyIssueLabelChanges(
          { graphql: vi.fn() },
          {
            owner: "owner",
            repo: "repo",
            labelableId: "I_issue",
            labelsToRemove: [],
            labelsToAdd: [{ name: "missing" }],
            repositoryLabels: [],
          }
        )
      ).rejects.toThrow('Label "missing" not found. Set "create-if-missing: true" to automatically create missing labels, or ensure the label exists in the target repository.');
    });
  });

  describe("resolveTopLevelDiscussionCommentId", () => {
    it("should return the original node ID when the comment is a top-level comment (no replyTo)", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        node: {
          replyTo: null,
        },
      });

      const result = await resolveTopLevelDiscussionCommentId({ graphql: mockGraphql }, "DC_topLevel123");

      expect(result).toBe("DC_topLevel123");
      expect(mockGraphql).toHaveBeenCalledWith(expect.stringContaining("replyTo"), { nodeId: "DC_topLevel123" });
    });

    it("should return the parent node ID when the comment is itself a threaded reply", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        node: {
          replyTo: {
            id: "DC_parentComment456",
          },
        },
      });

      const result = await resolveTopLevelDiscussionCommentId({ graphql: mockGraphql }, "DC_replyComment789");

      expect(result).toBe("DC_parentComment456");
    });

    it("should return the original node ID when node response has no DiscussionComment data", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        node: null,
      });

      const result = await resolveTopLevelDiscussionCommentId({ graphql: mockGraphql }, "DC_unknown123");

      expect(result).toBe("DC_unknown123");
    });

    it("should return null without calling graphql when commentNodeId is null", async () => {
      const mockGraphql = vi.fn();

      const result = await resolveTopLevelDiscussionCommentId({ graphql: mockGraphql }, null);

      expect(result).toBeNull();
      expect(mockGraphql).not.toHaveBeenCalled();
    });

    it("should return undefined without calling graphql when commentNodeId is undefined", async () => {
      const mockGraphql = vi.fn();

      const result = await resolveTopLevelDiscussionCommentId({ graphql: mockGraphql }, undefined);

      expect(result).toBeUndefined();
      expect(mockGraphql).not.toHaveBeenCalled();
    });

    it("should return the original node ID and log error when graphql throws", async () => {
      const mockGraphql = vi.fn().mockRejectedValueOnce(new Error("GraphQL network error"));

      const result = await resolveTopLevelDiscussionCommentId({ graphql: mockGraphql }, "DC_fallback123");

      expect(result).toBe("DC_fallback123");
      expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("resolving top-level discussion comment"));
    });
  });

  describe("createDiscussionComment", () => {
    it("should create a top-level discussion comment when replyToId is omitted", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        addDiscussionComment: { comment: { id: "DC_1", url: "https://github.com/o/r/discussions/1#discussioncomment-1" } },
      });

      const result = await createDiscussionComment({ graphql: mockGraphql }, "D_1", "hello");

      expect(result).toEqual({ id: "DC_1", url: "https://github.com/o/r/discussions/1#discussioncomment-1" });
      expect(mockGraphql).toHaveBeenCalledWith(expect.stringContaining("addDiscussionComment"), {
        dId: "D_1",
        body: "hello",
      });
      expect(String(mockGraphql.mock.calls[0][0])).not.toContain("$replyToId");
    });

    it("should create a threaded discussion comment when replyToId is provided", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        addDiscussionComment: { comment: { id: "DC_2", url: "https://github.com/o/r/discussions/1#discussioncomment-2" } },
      });

      await createDiscussionComment({ graphql: mockGraphql }, "D_1", "reply", "DC_parent");

      expect(mockGraphql).toHaveBeenCalledWith(expect.stringContaining("$replyToId"), {
        dId: "D_1",
        body: "reply",
        replyToId: "DC_parent",
      });
    });

    it("should treat null replyToId as omitted", async () => {
      const mockGraphql = vi.fn().mockResolvedValueOnce({
        addDiscussionComment: { comment: { id: "DC_3", url: "https://github.com/o/r/discussions/1#discussioncomment-3" } },
      });

      await createDiscussionComment({ graphql: mockGraphql }, "D_1", "top-level", null);

      expect(mockGraphql).toHaveBeenCalledWith(expect.stringContaining("addDiscussionComment"), {
        dId: "D_1",
        body: "top-level",
      });
      expect(String(mockGraphql.mock.calls[0][0])).not.toContain("$replyToId");
    });

    it("should propagate graphql errors", async () => {
      const error = new Error("GraphQL failed");
      const mockGraphql = vi.fn().mockRejectedValueOnce(error);

      await expect(createDiscussionComment({ graphql: mockGraphql }, "D_1", "hello")).rejects.toThrow("GraphQL failed");
    });
  });
});
