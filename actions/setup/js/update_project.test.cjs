import { describe, it, expect, beforeAll, beforeEach, afterEach, vi } from "vitest";

let updateProject;
let parseProjectInput;
let updateProjectHandlerFactory;
let normalizeUpdateProjectOutput;
let summarizeProjectsV2;
let summarizeEmptyProjectsV2List;
let inferFieldDataType;

const mockCore = {
  debug: vi.fn(),
  info: vi.fn(),
  notice: vi.fn(),
  warning: vi.fn(),
  error: vi.fn(),
  setFailed: vi.fn(),
  setOutput: vi.fn(),
  exportVariable: vi.fn(),
  getInput: vi.fn(),
  summary: {
    addRaw: vi.fn().mockReturnThis(),
    write: vi.fn().mockResolvedValue(),
  },
};

const mockGithub = {
  rest: {
    issues: {
      addLabels: vi.fn().mockResolvedValue({}),
    },
  },
  graphql: vi.fn(),
  request: vi.fn(),
};

const mockContext = {
  runId: 12345,
  repo: {
    owner: "testowner",
    repo: "testrepo",
  },
  payload: {
    repository: {
      html_url: "https://github.com/testowner/testrepo",
    },
  },
};

global.core = mockCore;
global.github = mockGithub;
global.context = mockContext;

beforeAll(async () => {
  const mod = await import("./update_project.cjs");
  const exports = mod.default || mod;
  updateProject = exports.updateProject;
  parseProjectInput = exports.parseProjectInput;
  updateProjectHandlerFactory = exports.main;
  normalizeUpdateProjectOutput = exports.normalizeUpdateProjectOutput;
  summarizeProjectsV2 = exports.summarizeProjectsV2;
  summarizeEmptyProjectsV2List = exports.summarizeEmptyProjectsV2List;
  inferFieldDataType = exports.inferFieldDataType;
  // Call main to execute the module
  if (exports.main) {
    await exports.main();
  }
});

describe("update_project handler config: field_definitions", () => {
  it("auto-creates configured fields before first message", async () => {
    const callOrder = [];
    const projectUrl = "https://github.com/orgs/testowner/projects/60";

    mockGithub.graphql.mockImplementation(async (query, vars) => {
      const q = String(query);

      if (q.includes("repository(owner:") || q.includes("repository(owner:")) {
        return repoResponse("Organization");
      }
      if (q.includes("viewer") && !vars) {
        return viewerResponse("test-bot");
      }
      if (q.includes("projectV2(number:") && q.includes("organization")) {
        return orgProjectV2Response(projectUrl, 60, "project123", "testowner");
      }
      if (q.includes("createProjectV2Field")) {
        callOrder.push("createField");
        return {
          createProjectV2Field: {
            projectV2Field: {
              id: "field123",
              name: vars?.name || "unknown",
              dataType: vars?.dataType || "TEXT",
              options: [],
            },
          },
        };
      }

      throw new Error(`Unexpected graphql query in test: ${q}`);
    });

    mockGithub.request.mockImplementation(async () => {
      callOrder.push("createView");
      return { data: { id: 999, url: "https://github.com/orgs/testowner/projects/60/views/999" } };
    });

    const handler = await updateProjectHandlerFactory({
      max: 10,
      field_definitions: [{ name: "classification", data_type: "TEXT" }],
    });

    await handler(
      {
        type: "update_project",
        project: projectUrl,
        operation: "create_view",
        view: { name: "Test View", layout: "table" },
      },
      {}
    );

    expect(callOrder).toContain("createField");
    expect(callOrder).toContain("createView");
    expect(callOrder.indexOf("createField")).toBeLessThan(callOrder.indexOf("createView"));
  });
});

describe("update_project handler deferral", () => {
  it("defers when content_number is an unresolved temporary ID", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";

    const handler = await updateProjectHandlerFactory({ max: 10 });

    const result = await handler(
      {
        type: "update_project",
        project: projectUrl,
        content_type: "issue",
        content_number: "aw_missing1",
      },
      {},
      new Map()
    );

    expect(result.success).toBe(false);
    expect(result.deferred).toBe(true);
    expect(result.error).toMatch(/Temporary ID 'aw_missing1' not found in map/i);
    expect(mockGithub.graphql).not.toHaveBeenCalled();
  });
});

describe("update_project token guardrails", () => {
  it("fails fast with a clear error when authenticated as github-actions[bot]", async () => {
    delete process.env.GH_AW_PROJECT_GITHUB_TOKEN;

    const projectUrl = "https://github.com/orgs/github/projects/146";

    mockGithub.graphql.mockImplementation(async (query, vars) => {
      const q = String(query);

      if (q.includes("repository(owner:") || q.includes("repository(owner:")) {
        return repoResponse("Organization");
      }
      if (q.includes("viewer") && !vars) {
        return viewerResponse("github-actions[bot]");
      }

      throw new Error(`Unexpected graphql query in test (should fail fast before project resolution): ${q}`);
    });

    await expect(
      updateProject(
        {
          project: projectUrl,
          content_type: "issue",
          content_number: 1,
        },
        new Map(),
        mockGithub
      )
    ).rejects.toThrow(/Projects v2 operations require.*github-actions\[bot\].*GH_AW_PROJECT_GITHUB_TOKEN/i);
  });
});

function clearMock(fn) {
  if (fn && typeof fn.mockClear === "function") {
    fn.mockClear();
  }
}

function clearCoreMocks() {
  clearMock(mockCore.debug);
  clearMock(mockCore.info);
  clearMock(mockCore.notice);
  clearMock(mockCore.warning);
  clearMock(mockCore.error);
  clearMock(mockCore.setFailed);
  clearMock(mockCore.setOutput);
  clearMock(mockCore.exportVariable);
  clearMock(mockCore.getInput);
  clearMock(mockCore.summary.addRaw);
  clearMock(mockCore.summary.write);
}

beforeEach(() => {
  mockGithub.graphql.mockReset();
  mockGithub.request.mockReset();
  mockGithub.rest.issues.addLabels.mockClear();
  clearCoreMocks();
  vi.useRealTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

const repoResponse = (ownerType = "Organization") => ({
  repository: {
    id: "repo123",
    owner: {
      id: ownerType === "User" ? "owner-user-123" : "owner123",
      __typename: ownerType,
    },
  },
});

const viewerResponse = (login = "test-bot") => ({
  viewer: {
    login,
  },
});

const orgProjectV2Response = (url, number = 60, id = "project123", orgLogin = "testowner") => {
  return {
    organization: {
      projectV2: {
        id,
        number,
        title: "Test Project",
        url,
        owner: { __typename: "Organization", login: orgLogin },
      },
    },
  };
};

const userProjectV2Response = (url, number = 60, id = "project123", userLogin = "testowner") => {
  return {
    user: {
      projectV2: {
        id,
        number,
        title: "Test Project",
        url,
        owner: { __typename: "User", login: userLogin },
      },
    },
  };
};

const orgProjectNullResponse = () => ({ organization: { projectV2: null } });
const userProjectNullResponse = () => ({ user: { projectV2: null } });

const issueResponse = (id, body = null) => ({ repository: { issue: { id, body } } });

const pullRequestResponse = (id, body = null) => ({ repository: { pullRequest: { id, body } } });

const emptyItemsResponse = () => ({
  node: {
    items: {
      nodes: [],
      pageInfo: { hasNextPage: false, endCursor: null },
    },
    projectItems: {
      nodes: [],
      pageInfo: { hasNextPage: false, endCursor: null },
    },
  },
});

const existingItemResponse = (projectId, itemId = "existing-item") => ({
  node: {
    projectItems: {
      nodes: [{ id: itemId, project: { id: projectId } }],
      pageInfo: { hasNextPage: false, endCursor: null },
    },
  },
});

const fieldsResponse = (nodes, hasNextPage = false, endCursor = null) => ({
  node: { fields: { nodes, pageInfo: { hasNextPage, endCursor } } },
});

const updateFieldValueResponse = () => ({
  updateProjectV2ItemFieldValue: {
    projectV2Item: {
      id: "item123",
    },
  },
});

const addDraftIssueResponse = (itemId = "draft-item") => ({
  addProjectV2DraftIssue: {
    projectItem: {
      id: itemId,
    },
  },
});

const existingDraftItemResponse = (title, itemId = "existing-draft-item") => ({
  node: {
    items: {
      nodes: [
        {
          id: itemId,
          content: {
            __typename: "DraftIssue",
            id: `draft-content-${itemId}`,
            title: title,
          },
        },
      ],
      pageInfo: { hasNextPage: false, endCursor: null },
    },
  },
});

function queueResponses(responses) {
  responses.forEach(response => {
    mockGithub.graphql.mockResolvedValueOnce(response);
  });
}

function getOutput(name) {
  const call = mockCore.setOutput.mock.calls.find(([key]) => key === name);
  return call ? call[1] : undefined;
}

describe("parseProjectInput", () => {
  it("extracts the project number from a GitHub URL", () => {
    expect(parseProjectInput("https://github.com/orgs/acme/projects/42")).toBe("42");
  });

  it("rejects a numeric string", () => {
    expect(() => parseProjectInput("17")).toThrow(/full GitHub project URL/);
  });

  it("rejects a project name", () => {
    expect(() => parseProjectInput("Engineering Roadmap")).toThrow(/full GitHub project URL/);
  });

  it("throws when the project input is missing", () => {
    expect(() => parseProjectInput(undefined)).toThrow(/Invalid project input/);
  });
});

describe("updateProject", () => {
  it("creates a view for an org-owned project", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      operation: "create_view",
      view: {
        name: "Sprint Board",
        layout: "board",
        filter: "is:issue is:open label:sprint",
        visible_fields: [123, 456, 789],
        description: "Optional description (ignored)",
      },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-view")]);
    mockGithub.request.mockResolvedValueOnce({ data: { id: 101, name: "Sprint Board" } });

    await updateProject(output);

    expect(mockGithub.request).toHaveBeenCalledWith(
      "POST /orgs/{org}/projectsV2/{project_number}/views",
      expect.objectContaining({
        org: "testowner",
        project_number: 60,
        name: "Sprint Board",
        layout: "board",
        filter: "is:issue is:open label:sprint",
        visible_fields: [123, 456, 789],
      })
    );

    expect(getOutput("view-id")).toBe(101);
  });

  it("creates a view for a user-owned project", async () => {
    const projectUrl = "https://github.com/users/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      operation: "create_view",
      view: {
        name: "All Issues",
        layout: "table",
        filter: "is:issue",
      },
    };

    queueResponses([repoResponse(), viewerResponse(), userProjectV2Response(projectUrl, 60, "project-user-view")]);
    mockGithub.request.mockResolvedValueOnce({ data: { id: 202, name: "All Issues" } });

    await updateProject(output);

    expect(mockGithub.request).toHaveBeenCalledWith(
      "POST /users/{user_id}/projectsV2/{project_number}/views",
      expect.objectContaining({
        user_id: "testowner",
        project_number: 60,
        name: "All Issues",
        layout: "table",
        filter: "is:issue",
      })
    );

    expect(getOutput("view-id")).toBe(202);
  });

  it("ignores visible_fields for roadmap views", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      operation: "create_view",
      view: {
        name: "Product Roadmap",
        layout: "roadmap",
        visible_fields: [123],
      },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-roadmap")]);
    mockGithub.request.mockResolvedValueOnce({ data: { id: 303, name: "Product Roadmap" } });

    await updateProject(output);

    const callArgs = mockGithub.request.mock.calls[0][1];
    expect(callArgs).toEqual(
      expect.objectContaining({
        org: "testowner",
        project_number: 60,
        name: "Product Roadmap",
        layout: "roadmap",
      })
    );
    expect(callArgs.visible_fields).toBeUndefined();
  });

  it("rejects project URL when project not found", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/99";

    const output = { type: "update_project", project: projectUrl };

    queueResponses([repoResponse(), viewerResponse(), orgProjectNullResponse()]);

    await expect(updateProject(output)).rejects.toThrow(/not found or not accessible/);
  });

  it("adds an issue to a project board", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_type: "issue", content_number: 42 };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-42"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item123" } } }]);

    await updateProject(output);

    // update_project no longer adds labels as a side effect
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
    expect(getOutput("item-id")).toBe("item123");
  });

  it("finds an existing issue item from the issue side instead of scanning project content", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_type: "issue", content_number: 42 };

    mockGithub.graphql.mockImplementation(async (query, vars) => {
      const q = String(query);
      if (q.includes("repository(owner:") && q.includes("owner {")) return repoResponse();
      if (q.includes("viewer")) return viewerResponse();
      if (q.includes("organization(login:")) return orgProjectV2Response(projectUrl, 60, "project123");
      if (q.includes("issue(number:")) return issueResponse("issue-id-42");
      if (q.includes("node(id: $contentId)") && q.includes("projectItems(")) {
        expect(vars).toMatchObject({ contentId: "issue-id-42" });
        return existingItemResponse("project123", "item-from-content");
      }
      throw new Error(`Unexpected GraphQL query: ${q}`);
    });

    await updateProject(output);

    const itemLookupQueries = mockGithub.graphql.mock.calls.map(([query]) => String(query)).filter(query => query.includes("projectItems(") || query.includes("items(first:"));
    expect(itemLookupQueries).toHaveLength(1);
    expect(itemLookupQueries[0]).toContain("projectItems(");
    expect(itemLookupQueries[0]).not.toContain("content {");
    expect(mockGithub.graphql.mock.calls.some(([query]) => String(query).includes("addProjectV2ItemById"))).toBe(false);
    expect(getOutput("item-id")).toBe("item-from-content");
  });

  it("finds an existing pull request item from the pull request side", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_type: "pull_request", content_number: 17 };

    mockGithub.graphql.mockImplementation(async (query, vars) => {
      const q = String(query);
      if (q.includes("repository(owner:") && q.includes("owner {")) return repoResponse();
      if (q.includes("viewer")) return viewerResponse();
      if (q.includes("organization(login:")) return orgProjectV2Response(projectUrl, 60, "project-pr");
      if (q.includes("pullRequest(number:")) return pullRequestResponse("pr-id-17");
      if (q.includes("node(id: $contentId)") && q.includes("... on PullRequest") && q.includes("projectItems(")) {
        expect(vars).toMatchObject({ contentId: "pr-id-17" });
        return existingItemResponse("project-pr", "pr-item-from-content");
      }
      throw new Error(`Unexpected GraphQL query: ${q}`);
    });

    await updateProject(output);

    expect(mockGithub.graphql.mock.calls.some(([query]) => String(query).includes("addProjectV2ItemById"))).toBe(false);
    expect(mockCore.info).toHaveBeenCalledWith("✓ Item already on board");
    expect(getOutput("item-id")).toBe("pr-item-from-content");
  });

  it("paginates content project items until the target project item is found", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_type: "issue", content_number: 42 };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project123"),
      issueResponse("issue-id-42"),
      // First page holds items for other projects only
      {
        node: {
          projectItems: {
            nodes: [{ id: "other-item", project: { id: "other-project" } }],
            pageInfo: { hasNextPage: true, endCursor: "cursor-items-1" },
          },
        },
      },
      existingItemResponse("project123", "item-page-2"),
    ]);

    await updateProject(output);

    const itemLookupCalls = mockGithub.graphql.mock.calls.filter(([query]) => String(query).includes("projectItems("));
    expect(itemLookupCalls).toHaveLength(2);
    expect(itemLookupCalls[0][1]).toMatchObject({ contentId: "issue-id-42", after: null });
    expect(itemLookupCalls[1][1]).toMatchObject({ contentId: "issue-id-42", after: "cursor-items-1" });
    expect(mockGithub.graphql.mock.calls.some(([query]) => String(query).includes("addProjectV2ItemById"))).toBe(false);
    expect(getOutput("item-id")).toBe("item-page-2");
  });

  it("adds a draft issue to a project board", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Draft title",
      draft_body: "Draft body",
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      emptyItemsResponse(), // No existing drafts with this title
      addDraftIssueResponse("draft-item-1"),
    ]);

    await updateProject(output);

    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("addProjectV2DraftIssue"))).toBe(true);
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
    expect(getOutput("item-id")).toBe("draft-item-1");
    expect(mockCore.info).toHaveBeenCalledWith('✓ Created new draft issue "Draft title"');
  });

  it("adds a draft issue when agent emits camelCase keys", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const title = "Test *draft issue* for `smoke-project`";

    const output = {
      type: "update_project",
      project: projectUrl,
      contentType: "draft_issue",
      draftTitle: title,
      draftBody: "Body",
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      emptyItemsResponse(), // No existing drafts with this title
      addDraftIssueResponse("draft-item-camel"),
    ]);

    await updateProject(output);

    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("addProjectV2DraftIssue"))).toBe(true);
    expect(getOutput("item-id")).toBe("draft-item-camel");
    expect(mockCore.info).toHaveBeenCalledWith(`✓ Created new draft issue "${title}"`);
  });

  it("returns temporary_id when draft issue is created with temporary_id", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryId = "aw_abc123";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Draft with temp ID",
      draft_body: "Draft body",
      temporary_id: temporaryId,
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      emptyItemsResponse(), // No existing drafts with this title
      addDraftIssueResponse("draft-item-2"),
    ]);

    const result = await updateProject(output);

    expect(result).toBeDefined();
    expect(result.temporaryId).toBe(temporaryId);
    expect(result.draftItemId).toBe("draft-item-2");
    expect(getOutput("item-id")).toBe("draft-item-2");
    expect(getOutput("temporary-id")).toBe(temporaryId);
    expect(mockCore.info).toHaveBeenCalledWith(`✓ Stored temporary_id mapping: ${temporaryId} -> draft-item-2`);
  });

  it("rejects draft issues without a title", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "   ",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft")]);

    await expect(updateProject(output)).rejects.toThrow(/draft_title/);
  });

  it("reuses existing draft issue instead of creating duplicate", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Existing Draft",
      fields: { Status: "In Progress" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      existingDraftItemResponse("Existing Draft", "existing-draft-123"), // Draft with same title exists
      fieldsResponse([{ id: "field-status", name: "Status" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Should NOT call addProjectV2DraftIssue since draft already exists
    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("addProjectV2DraftIssue"))).toBe(false);
    // Should call updateProjectV2ItemFieldValue to update the existing draft
    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("updateProjectV2ItemFieldValue"))).toBe(true);
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
    expect(getOutput("item-id")).toBe("existing-draft-123");
    expect(mockCore.info).toHaveBeenCalledWith('✓ Found existing draft issue "Existing Draft" - updating fields instead of creating duplicate');
  });

  it.each([
    { temporaryId: "aw_plan1", existingEntry: undefined },
    { temporaryId: "#AW_plan1", existingEntry: { repo: "testowner/testrepo", number: 42 } },
  ])("registers $temporaryId when reusing an existing draft without dropping other resource mappings", async ({ temporaryId, existingEntry }) => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map(existingEntry ? [["aw_plan1", existingEntry]] : []);

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      existingDraftItemResponse("Sprint plan", "existing-draft-123"),
      fieldsResponse([{ id: "field-notes", name: "Notes" }]),
      updateFieldValueResponse(),
    ]);

    const result = await updateProject({ type: "update_project", project: projectUrl, content_type: "draft_issue", draft_title: "Sprint plan", temporary_id: temporaryId, fields: { Notes: "first" } }, temporaryIdMap);

    expect(result).toEqual({ temporaryId: "aw_plan1", draftItemId: "existing-draft-123" });
    expect(temporaryIdMap.get("aw_plan1")).toEqual({ ...existingEntry, draftItemId: "existing-draft-123" });
    expect(temporaryIdMap.size).toBe(1);
    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("addProjectV2DraftIssue"))).toBe(false);
  });

  it.each(["temporary_id", "draft_issue_id"])("does not register a title-resolved %s when field updates fail", async idField => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const existingEntry = { repo: "testowner/testrepo", number: 42 };
    const temporaryIdMap = new Map([["aw_plan1", existingEntry]]);

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), existingDraftItemResponse("Sprint plan", "existing-draft-123"), fieldsResponse([{ id: "field-notes", name: "Notes" }])]);
    mockGithub.graphql.mockRejectedValueOnce(new Error("Field update failed"));

    await expect(updateProject({ type: "update_project", project: projectUrl, content_type: "draft_issue", draft_title: "Sprint plan", [idField]: "aw_plan1", fields: { Notes: "first" } }, temporaryIdMap)).rejects.toThrow(
      "Field update failed"
    );
    expect(temporaryIdMap.get("aw_plan1")).toBe(existingEntry);
  });

  it("creates draft issue with temporary_id and stores mapping", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Draft with temp ID",
      draft_body: "Body content",
      temporary_id: "aw_9f1112",
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      emptyItemsResponse(), // No existing drafts
      addDraftIssueResponse("draft-item-temp"),
    ]);

    await updateProject(output, temporaryIdMap);

    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("addProjectV2DraftIssue"))).toBe(true);
    expect(getOutput("item-id")).toBe("draft-item-temp");
    expect(getOutput("temporary-id")).toBe("aw_9f1112");
    expect(temporaryIdMap.get("aw_9f1112")).toEqual({ draftItemId: "draft-item-temp" });
    expect(mockCore.info).toHaveBeenCalledWith('✓ Created new draft issue "Draft with temp ID"');
    expect(mockCore.info).toHaveBeenCalledWith("✓ Stored temporary_id mapping: aw_9f1112 -> draft-item-temp");
  });

  it("creates draft issue with temporary_id (with # prefix) and strips prefix", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Draft with hash prefix",
      temporary_id: "#aw_abc123",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), emptyItemsResponse(), addDraftIssueResponse("draft-item-hash")]);

    await updateProject(output, temporaryIdMap);

    expect(getOutput("temporary-id")).toBe("aw_abc123");
    expect(temporaryIdMap.get("aw_abc123")).toEqual({ draftItemId: "draft-item-hash" });
    expect(mockCore.info).toHaveBeenCalledWith("✓ Stored temporary_id mapping: aw_abc123 -> draft-item-hash");
  });

  it("updates draft issue via draft_issue_id using temporary ID map", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    temporaryIdMap.set("aw_9f1112", { draftItemId: "draft-item-existing" });

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: "aw_9f1112",
      fields: { Priority: "High" },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), fieldsResponse([{ id: "field-priority", name: "Priority" }]), updateFieldValueResponse()]);

    await updateProject(output, temporaryIdMap);

    // Should NOT create new draft
    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("addProjectV2DraftIssue"))).toBe(false);
    // Should update fields on existing draft
    expect(mockGithub.graphql.mock.calls.some(([query]) => query.includes("updateProjectV2ItemFieldValue"))).toBe(true);
    expect(getOutput("item-id")).toBe("draft-item-existing");
    expect(mockCore.info).toHaveBeenCalledWith('✓ Resolved draft_issue_id "aw_9f1112" to item draft-item-existing');
  });

  it("updates draft issue via draft_issue_id with # prefix", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    temporaryIdMap.set("aw_abc123", { draftItemId: "draft-item-ref" });

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: "#aw_abc123",
      fields: { Status: "Done" },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), fieldsResponse([{ id: "field-status", name: "Status" }]), updateFieldValueResponse()]);

    await updateProject(output, temporaryIdMap);

    expect(getOutput("item-id")).toBe("draft-item-ref");
    expect(mockCore.info).toHaveBeenCalledWith('✓ Resolved draft_issue_id "aw_abc123" to item draft-item-ref');
  });

  it("returns temporaryId and draftItemId when updating draft issue via draft_issue_id", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const draftIssueId = "aw_9f1112";
    const temporaryIdMap = new Map();
    temporaryIdMap.set(draftIssueId, { draftItemId: "draft-item-existing" });

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: draftIssueId,
      fields: { Status: "In Progress" },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), fieldsResponse([{ id: "field-status", name: "Status" }]), updateFieldValueResponse()]);

    const result = await updateProject(output, temporaryIdMap);

    // Verify the function returns the temporary ID mapping for the handler manager
    expect(result).toBeDefined();
    expect(result.temporaryId).toBe(draftIssueId);
    expect(result.draftItemId).toBe("draft-item-existing");
    expect(getOutput("temporary-id")).toBe(draftIssueId);
  });

  it.each(["aw_aefe5b", "#AW_aefe5b"])("registers title fallback for %s so an ID-only follow-up updates the draft", async draftIssueId => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map(); // Empty map

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: draftIssueId,
      draft_title: "Fallback Draft",
      fields: { Status: "In Progress" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      existingDraftItemResponse("Fallback Draft", "draft-item-fallback"),
      fieldsResponse([{ id: "field-status", name: "Status" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output, temporaryIdMap);

    expect(getOutput("item-id")).toBe("draft-item-fallback");
    expect(mockCore.info).toHaveBeenCalledWith('✓ Found draft issue "Fallback Draft" by title fallback');
    expect(temporaryIdMap.get("aw_aefe5b")).toEqual({ draftItemId: "draft-item-fallback" });

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), fieldsResponse([{ id: "field-status", name: "Status" }]), updateFieldValueResponse()]);

    await updateProject({ ...output, draft_title: undefined, fields: { Status: "Done" } }, temporaryIdMap);

    const updates = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updates.map(([, variables]) => ({ itemId: variables.itemId, value: variables.value }))).toEqual([
      { itemId: "draft-item-fallback", value: { text: "In Progress" } },
      { itemId: "draft-item-fallback", value: { text: "Done" } },
    ]);
  });

  it("throws error when draft_issue_id not found and no title for fallback", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: "aw_1a2b3c",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft")]);

    await expect(updateProject(output, temporaryIdMap)).rejects.toThrow(/draft_issue_id.*not found.*no draft_title/);
  });

  it("throws error when draft_issue_id not in map and title not found", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: "aw_27a9a9",
      draft_title: "Non-existent Draft",
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      emptyItemsResponse(), // No drafts found
    ]);

    await expect(updateProject(output, temporaryIdMap)).rejects.toThrow(/draft_issue_id.*not found.*no draft with title/);
  });

  it("supports strict temporary_id when creating draft", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    const tempId = "aw_deadbe";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "User Friendly Draft",
      temporary_id: tempId,
      fields: { Priority: "High" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft"),
      emptyItemsResponse(),
      addDraftIssueResponse("draft-item-friendly"),
      fieldsResponse([{ id: "field-priority", name: "Priority" }]),
      updateFieldValueResponse(),
    ]);

    const result = await updateProject(output, temporaryIdMap);

    expect(result).toBeDefined();
    expect(result.temporaryId).toBe(tempId);
    expect(result.draftItemId).toBe("draft-item-friendly");
    expect(temporaryIdMap.get(tempId)).toEqual({ draftItemId: "draft-item-friendly" });
    expect(mockCore.info).toHaveBeenCalledWith(`✓ Stored temporary_id mapping: ${tempId} -> draft-item-friendly`);
  });

  it("supports strict draft_issue_id when updating draft", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    const tempId = "aw_deadbe";
    temporaryIdMap.set(tempId, { draftItemId: "draft-item-friendly" });

    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: tempId,
      fields: { Status: "In Progress" },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), fieldsResponse([{ id: "field-status", name: "Status" }]), updateFieldValueResponse()]);

    const result = await updateProject(output, temporaryIdMap);

    expect(result).toBeDefined();
    expect(result.temporaryId).toBe(tempId);
    expect(result.draftItemId).toBe("draft-item-friendly");
    expect(mockCore.info).toHaveBeenCalledWith(`✓ Resolved draft_issue_id "${tempId}" to item draft-item-friendly`);
  });

  it("chains draft create then update via the same temporary ID map", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    const tempId = "aw_deadbe";

    // 1) Create draft issue and store mapping
    const createOutput = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Chained Draft",
      draft_body: "Initial body",
      temporary_id: tempId,
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), emptyItemsResponse(), addDraftIssueResponse("draft-item-chain")]);

    await updateProject(createOutput, temporaryIdMap);

    expect(temporaryIdMap.get(tempId)).toEqual({ draftItemId: "draft-item-chain" });
    expect(mockCore.info).toHaveBeenCalledWith(`✓ Stored temporary_id mapping: ${tempId} -> draft-item-chain`);

    // Reset outputs so getOutput() reads from the second call.
    mockCore.setOutput.mockClear();
    mockCore.info.mockClear();
    mockCore.debug.mockClear();
    mockCore.notice.mockClear();
    mockCore.warning.mockClear();
    mockCore.error.mockClear();
    mockCore.setFailed.mockClear();

    // 2) Update the same draft by referencing the temporary ID (with # prefix + uppercase)
    const updateOutput = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: "#AW_DEADBE",
      fields: { Status: "In Progress" },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft"), fieldsResponse([{ id: "field-status", name: "Status" }]), updateFieldValueResponse()]);

    await updateProject(updateOutput, temporaryIdMap);

    expect(getOutput("item-id")).toBe("draft-item-chain");
    expect(mockCore.info).toHaveBeenCalledWith('✓ Resolved draft_issue_id "aw_deadbe" to item draft-item-chain');
  });

  it("rejects malformed auto-generated temporary_id with aw_ prefix", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Test Draft",
      temporary_id: "aw_toolong123456",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft")]);

    await expect(updateProject(output)).rejects.toThrow(/Invalid temporary_id format.*aw_ followed by 3 to 12 alphanumeric or underscore characters/);
  });

  it("rejects malformed auto-generated draft_issue_id with aw_ prefix", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const temporaryIdMap = new Map();
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_issue_id: "aw_ab",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft")]);

    await expect(updateProject(output, temporaryIdMap)).rejects.toThrow(/Invalid draft_issue_id format.*aw_ followed by 3 to 12 alphanumeric or underscore characters/);
  });

  it("rejects draft_issue without title when creating (no draft_issue_id)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      // No draft_title, no draft_issue_id
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-draft")]);

    await expect(updateProject(output)).rejects.toThrow(/draft_title.*required/);
  });

  it("skips adding an issue that already exists on the board", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_type: "issue", content_number: 99 };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-99"), existingItemResponse("project123", "item-existing")]);

    await updateProject(output);

    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
    expect(mockCore.info).toHaveBeenCalledWith("✓ Item already on board");
    expect(getOutput("item-id")).toBe("item-existing");
  });

  it("adds a pull request to the project board", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_type: "pull_request", content_number: 17 };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-pr"), pullRequestResponse("pr-id-17"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "pr-item" } } }]);

    await updateProject(output);

    // update_project no longer adds labels as a side effect
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
  });

  it("falls back to legacy issue field when content_number missing", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, issue: "101" };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "legacy-project"), issueResponse("issue-id-101"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "legacy-item" } } }]);

    await updateProject(output);

    expect(mockCore.warning).toHaveBeenCalledWith('Field "issue" deprecated; use "content_number" instead.');

    // update_project no longer adds labels as a side effect
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
    expect(getOutput("item-id")).toBe("legacy-item");
  });

  it("rejects invalid content numbers", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = { type: "update_project", project: projectUrl, content_number: "ABC" };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "invalid-project")]);

    await expect(updateProject(output)).rejects.toThrow(/Invalid content number/);
  });

  it("resolves temporary IDs in content_number", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: "aw_abc123",
    };

    // Create temporary ID map with the mapping
    const temporaryIdMap = new Map([["aw_abc123", { repo: "testowner/testrepo", number: 42 }]]);

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-42"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item123" } } }]);

    await updateProject(output, temporaryIdMap);

    // Verify that the temporary ID was resolved and the issue was added
    const getOutput = key => {
      const calls = mockCore.setOutput.mock.calls;
      const call = calls.find(c => c[0] === key);
      return call ? call[1] : undefined;
    };

    expect(getOutput("item-id")).toBe("item123");
    expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Resolved temporary ID aw_abc123 to issue #42"));
  });

  it("rejects unresolved temporary IDs in content_number", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: "aw_abc789", // Valid format but not in map
    };

    const temporaryIdMap = new Map(); // Empty map - ID not resolved

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123")]);

    await expect(updateProject(output, temporaryIdMap)).rejects.toThrow(/Temporary ID 'aw_abc789' not found in map/);
  });

  it("updates an existing text field", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 10,
      fields: { Status: "In Progress" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-field"),
      issueResponse("issue-id-10"),
      existingItemResponse("project-field", "item-field"),
      fieldsResponse([{ id: "field-status", name: "Status" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
  });

  it("updates fields on a draft issue item", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "draft_issue",
      draft_title: "Draft title",
      fields: { Status: "In Progress" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-draft-fields"),
      emptyItemsResponse(), // No existing drafts with this title
      addDraftIssueResponse("draft-item-fields"),
      fieldsResponse([{ id: "field-status", name: "Status" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(mockGithub.rest.issues.addLabels).not.toHaveBeenCalled();
    expect(getOutput("item-id")).toBe("draft-item-fields");
  });

  it("updates a single select field when the option exists", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 15,
      fields: { Priority: "High" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-priority"),
      issueResponse("issue-id-15"),
      existingItemResponse("project-priority", "item-priority"),
      fieldsResponse([
        {
          id: "field-priority",
          name: "Priority",
          options: [
            { id: "opt-low", name: "Low" },
            { id: "opt-high", name: "High" },
          ],
        },
      ]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
  });

  it("fetches fields across multiple pages when project has more than 100 fields (pagination)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    // Simulate a field that lives on the second page (e.g., field #101)
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 15,
      fields: { "Customer Impact": "High" },
    };

    // First page of fields – does NOT contain "Customer Impact"
    const firstPageFields = Array.from({ length: 100 }, (_, i) => ({
      id: `field-${i}`,
      name: `Field ${i}`,
      dataType: "TEXT",
    }));

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-pagination"),
      issueResponse("issue-id-15"),
      existingItemResponse("project-pagination", "item-pagination"),
      // First page of fields (hasNextPage: true)
      fieldsResponse(firstPageFields, true, "cursor-page-1"),
      // Second page contains the field we want to update
      fieldsResponse(
        [
          {
            id: "field-customer-impact",
            name: "Customer Impact",
            options: [{ id: "opt-high", name: "High", color: "RED" }],
          },
        ],
        false,
        null
      ),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Should have used all fields pages (two calls with fields query)
    const fieldsCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("fields(first: 100"));
    expect(fieldsCalls).toHaveLength(2);

    // Should have updated the field found on page 2 (not tried to create it)
    const createFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("createProjectV2Field"));
    expect(createFieldCall).toBeUndefined();

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
  });

  it("warns when attempting to add a new option to a single select field", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 16,
      fields: { Status: "Closed - Not Planned" },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-status"),
      issueResponse("issue-id-16"),
      existingItemResponse("project-status", "item-status"),
      fieldsResponse([
        {
          id: "field-status",
          name: "Status",
          options: [
            { id: "opt-todo", name: "Todo", color: "GRAY" },
            { id: "opt-in-progress", name: "In Progress", color: "YELLOW" },
            { id: "opt-done", name: "Done", color: "GREEN" },
            { id: "opt-closed", name: "Closed", color: "PURPLE" },
          ],
        },
      ]),
    ]);

    await updateProject(output);

    // The updateProjectV2Field mutation does not exist in GitHub's API
    // Verify that no attempt was made to call it
    const updateFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2Field"));
    expect(updateFieldCall).toBeUndefined();

    // Verify that a warning was logged about the missing option
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Option "Closed - Not Planned" not found in field "Status"'));
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Available options: Todo, In Progress, Done, Closed"));
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("please update the field manually in the GitHub Projects UI"));
  });

  it("warns when a field cannot be created", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 20,
      fields: { NonExistentField: "Some Value" },
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-test"), issueResponse("issue-id-20"), existingItemResponse("project-test", "item-test"), fieldsResponse([])]);

    mockGithub.graphql.mockRejectedValueOnce(new Error("Failed to create field"));

    await updateProject(output);

    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Failed to create field "NonExistentField"'));
  });

  it("parses and applies field updates when fields is a JSON-encoded string (double-encoded)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 21,
      // Agent double-encoded the fields object as a JSON string
      fields: '{"Lifecycle":"Sandbox"}',
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-test"),
      issueResponse("issue-id-21"),
      existingItemResponse("project-test", "item-test"),
      fieldsResponse([{ id: "field-lifecycle", name: "Lifecycle", options: [{ id: "opt-sandbox", name: "Sandbox" }] }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Should NOT create bogus numeric fields (0, 1, 2, …)
    const createFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("createProjectV2Field"));
    expect(createFieldCall).toBeUndefined();

    // Should have applied the parsed field update
    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
  });

  it("warns and skips field updates when fields is an invalid JSON string", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 22,
      fields: "not-valid-json",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-test"), issueResponse("issue-id-22"), existingItemResponse("project-test", "item-test")]);

    await updateProject(output);

    // Should warn about the bad string value
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("`fields` was a string and could not be parsed as JSON"));

    // Should NOT attempt any field GraphQL operations
    const createFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("createProjectV2Field"));
    expect(createFieldCall).toBeUndefined();
    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeUndefined();
  });

  it("warns and skips field updates when fields is an array", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 23,
      fields: ["Status", "In Progress"],
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project-test"), issueResponse("issue-id-23"), existingItemResponse("project-test", "item-test")]);

    await updateProject(output);

    // Should warn about the non-object value
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("`fields` must be a JSON object"));

    // Should NOT attempt any field GraphQL operations
    const createFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("createProjectV2Field"));
    expect(createFieldCall).toBeUndefined();
    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeUndefined();
  });

  it("rejects non-URL project identifier", async () => {
    const output = { type: "update_project", project: "Engineering Roadmap" };
    await expect(updateProject(output)).rejects.toThrow(/full GitHub project URL/);
  });

  it("correctly identifies DATE fields and uses date format (not singleSelectOptionId)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 75,
      fields: {
        deadline: "2025-12-31",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-date-field"),
      issueResponse("issue-id-75"),
      existingItemResponse("project-date-field", "item-date-field"),
      // DATE field with dataType explicitly set to "DATE"
      // This tests that the code checks dataType before checking for options
      fieldsResponse([{ id: "field-deadline", name: "Deadline", dataType: "DATE" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Verify the field value is set using date format, not singleSelectOptionId
    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(updateCall[1].value).toEqual({ date: "2025-12-31" });
    // Explicitly verify it's NOT using singleSelectOptionId
    expect(updateCall[1].value).not.toHaveProperty("singleSelectOptionId");
  });

  it("correctly handles NUMBER fields with numeric values", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 80,
      fields: {
        story_points: 5,
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-number-field"),
      issueResponse("issue-id-80"),
      existingItemResponse("project-number-field", "item-number-field"),
      fieldsResponse([{ id: "field-story-points", name: "Story Points", dataType: "NUMBER" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(updateCall[1].value).toEqual({ number: 5 });
  });

  it("correctly converts string to number for NUMBER fields", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 81,
      fields: {
        story_points: "8.5",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-number-field"),
      issueResponse("issue-id-81"),
      existingItemResponse("project-number-field", "item-number-field-string"),
      fieldsResponse([{ id: "field-story-points", name: "Story Points", dataType: "NUMBER" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(updateCall[1].value).toEqual({ number: 8.5 });
  });

  it("handles invalid NUMBER field values with warning", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 82,
      fields: {
        story_points: "not-a-number",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-number-field"),
      issueResponse("issue-id-82"),
      existingItemResponse("project-number-field", "item-number-field-invalid"),
      fieldsResponse([{ id: "field-story-points", name: "Story Points", dataType: "NUMBER" }]),
    ]);

    await updateProject(output);

    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Invalid number value "not-a-number"'));
  });

  it("correctly handles ITERATION fields by matching title", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 85,
      fields: {
        sprint: "Sprint 42",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-iteration-field"),
      issueResponse("issue-id-85"),
      existingItemResponse("project-iteration-field", "item-iteration-field"),
      fieldsResponse([
        {
          id: "field-sprint",
          name: "Sprint",
          dataType: "ITERATION",
          configuration: {
            iterations: [
              { id: "iter-41", title: "Sprint 41", startDate: "2026-01-01", duration: 2 },
              { id: "iter-42", title: "Sprint 42", startDate: "2026-01-15", duration: 2 },
              { id: "iter-43", title: "Sprint 43", startDate: "2026-01-29", duration: 2 },
            ],
          },
        },
      ]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(updateCall[1].value).toEqual({ iterationId: "iter-42" });
  });

  it("handles case-insensitive iteration title matching", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 86,
      fields: {
        sprint: "sprint 42",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-iteration-field"),
      issueResponse("issue-id-86"),
      existingItemResponse("project-iteration-field", "item-iteration-field-case"),
      fieldsResponse([
        {
          id: "field-sprint",
          name: "Sprint",
          dataType: "ITERATION",
          configuration: {
            iterations: [{ id: "iter-42", title: "Sprint 42", startDate: "2026-01-15", duration: 2 }],
          },
        },
      ]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(updateCall[1].value).toEqual({ iterationId: "iter-42" });
  });

  it("handles ITERATION field with non-existent iteration with warning", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 87,
      fields: {
        sprint: "Sprint 99",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-iteration-field"),
      issueResponse("issue-id-87"),
      existingItemResponse("project-iteration-field", "item-iteration-field-missing"),
      fieldsResponse([
        {
          id: "field-sprint",
          name: "Sprint",
          dataType: "ITERATION",
          configuration: {
            iterations: [
              { id: "iter-41", title: "Sprint 41", startDate: "2026-01-01", duration: 2 },
              { id: "iter-42", title: "Sprint 42", startDate: "2026-01-15", duration: 2 },
            ],
          },
        },
      ]),
    ]);

    await updateProject(output);

    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Iteration "Sprint 99" not found'));
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Available iterations: Sprint 41, Sprint 42"));
  });

  it("creates a new DATE field when field doesn't exist and value is in YYYY-MM-DD format", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 90,
      fields: {
        start_date: "2026-01-15",
        end_date: "2026-02-28",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-create-date-field"),
      issueResponse("issue-id-90"),
      existingItemResponse("project-create-date-field", "item-create-date-field"),
      // No existing fields - will need to create them
      fieldsResponse([]),
      // Response for creating start_date field as DATE type
      {
        createProjectV2Field: {
          projectV2Field: {
            id: "field-start-date",
            name: "Start Date",
            dataType: "DATE",
          },
        },
      },
      updateFieldValueResponse(),
      // Response for creating end_date field as DATE type
      {
        createProjectV2Field: {
          projectV2Field: {
            id: "field-end-date",
            name: "End Date",
            dataType: "DATE",
          },
        },
      },
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Verify that DATE fields were created (not SINGLE_SELECT)
    const createCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("createProjectV2Field"));
    expect(createCalls.length).toBe(2);

    // Check that both fields were created with DATE type
    expect(createCalls[0][1].dataType).toBe("DATE");
    expect(createCalls[0][1].name).toBe("Start Date");
    expect(createCalls[1][1].dataType).toBe("DATE");
    expect(createCalls[1][1].name).toBe("End Date");

    // Verify the field values were set using date format
    const updateCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCalls.length).toBe(2);
    expect(updateCalls[0][1].value).toEqual({ date: "2026-01-15" });
    expect(updateCalls[1][1].value).toEqual({ date: "2026-02-28" });
  });

  it("warns when date field name is detected but value is not in YYYY-MM-DD format", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 91,
      fields: {
        start_date: "January 15, 2026",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-invalid-date-format"),
      issueResponse("issue-id-91"),
      existingItemResponse("project-invalid-date-format", "item-invalid-date"),
      // No existing fields
      fieldsResponse([]),
    ]);

    await updateProject(output);

    // Verify a warning was logged about the invalid date format
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Field "start_date" looks like a date field but value "January 15, 2026" is not in YYYY-MM-DD format'));
  });

  it("warns and skips when field name conflicts with unsupported built-in type (REPOSITORY)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 95,
      fields: {
        repository: "github/gh-aw",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-repository-conflict"),
      issueResponse("issue-id-95"),
      existingItemResponse("project-repository-conflict", "item-repository-conflict"),
      // No existing fields - would try to create if not blocked
      fieldsResponse([]),
    ]);

    await updateProject(output);

    // Verify a warning was logged about the unsupported built-in type
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Field "repository" conflicts with unsupported GitHub built-in field type REPOSITORY'));
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Please use a different field name (e.g., "repo", "source_repository", "linked_repo")'));

    // Verify that no attempt was made to create the field
    const createFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("createProjectV2Field"));
    expect(createFieldCall).toBeUndefined();

    // Verify that no attempt was made to update the field value
    const updateFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateFieldCall).toBeUndefined();
  });

  it("warns and skips when existing field has unsupported built-in type (REPOSITORY)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 96,
      fields: {
        repository: "github/gh-aw",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-repository-existing"),
      issueResponse("issue-id-96"),
      existingItemResponse("project-repository-existing", "item-repository-existing"),
      // Field already exists with REPOSITORY type
      fieldsResponse([{ id: "field-repository", name: "Repository", dataType: "REPOSITORY" }]),
    ]);

    await updateProject(output);

    // When the field NAME "repository" is used, it's caught by the name check before type checking
    // This is correct because "repository" normalizes to "Repository" which uppercases to "REPOSITORY"
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Field "repository" conflicts with unsupported GitHub built-in field type REPOSITORY'));
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining("Please use a different field name"));

    // Verify that no attempt was made to update the field value
    const updateFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateFieldCall).toBeUndefined();
  });

  it("warns and skips when existing field has REPOSITORY dataType with different name", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 97,
      fields: {
        // Using "repo" as field name, but it's actually a REPOSITORY type field in the project
        repo: "github/gh-aw",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-repo-datatype"),
      issueResponse("issue-id-97"),
      existingItemResponse("project-repo-datatype", "item-repo-datatype"),
      // Field exists as "Repo" with REPOSITORY dataType (GitHub auto-created it as REPOSITORY type)
      fieldsResponse([{ id: "field-repo", name: "Repo", dataType: "REPOSITORY" }]),
    ]);

    await updateProject(output);

    // When a field EXISTS with REPOSITORY dataType (but name doesn't match "repository"),
    // the type mismatch check should catch it and show the special REPOSITORY warning
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('Field type mismatch for "repo": Expected SINGLE_SELECT but found REPOSITORY'));
    expect(mockCore.warning).toHaveBeenCalledWith(expect.stringContaining('The field "REPOSITORY" is a GitHub built-in type that is not supported for updates via the API'));

    // Verify that no attempt was made to update the field value
    const updateFieldCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateFieldCall).toBeUndefined();
  });

  it("creates classification field as TEXT type (not SINGLE_SELECT)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 100,
      fields: {
        classification: "high",
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-id-60"),
      issueResponse("issue-id-100"),
      existingItemResponse("project-id-60", "item-id-100"),
      // No existing fields - will need to create Classification as TEXT
      fieldsResponse([]),
      // Response for creating Classification field as TEXT type
      {
        createProjectV2Field: {
          projectV2Field: {
            id: "field-id-classification",
            name: "Classification",
          },
        },
      },
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Verify that field was created with TEXT type (not SINGLE_SELECT)
    const createCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("createProjectV2Field"));
    expect(createCalls.length).toBe(1);

    // Check that the field was created with TEXT dataType
    expect(createCalls[0][1].dataType).toBe("TEXT");
    expect(createCalls[0][1].name).toBe("Classification");
    // Verify that singleSelectOptions was NOT provided (which would indicate SINGLE_SELECT)
    expect(createCalls[0][1].singleSelectOptions).toBeUndefined();

    // Verify the field value was set using text format
    const updateCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCalls.length).toBe(1);
    expect(updateCalls[0][1].value).toEqual({ text: "high" });
  });

  it("creates a new NUMBER field when field doesn't exist and value is a finite number", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 101,
      fields: {
        comment_count: 30,
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-create-number-field"),
      issueResponse("issue-id-101"),
      existingItemResponse("project-create-number-field", "item-create-number-field"),
      // No existing fields - will need to create as NUMBER
      fieldsResponse([]),
      // Response for creating the NUMBER field
      {
        createProjectV2Field: {
          projectV2Field: {
            id: "field-comment-count",
            name: "Comment Count",
            dataType: "NUMBER",
          },
        },
      },
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    // Verify that the NUMBER field was created
    const createCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("createProjectV2Field"));
    expect(createCalls.length).toBe(1);
    expect(createCalls[0][1].dataType).toBe("NUMBER");
    expect(createCalls[0][1].name).toBe("Comment Count");
    expect(createCalls[0][1].options).toBeUndefined();

    // Verify the field value was set as a number
    const updateCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCalls.length).toBe(1);
    expect(updateCalls[0][1].value).toEqual({ number: 30 });

    // Verify no type mismatch warning was emitted
    expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("Field type mismatch"));
  });

  it("creates a NUMBER field for zero value and updates without warning", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 102,
      fields: {
        comment_count: 0,
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-create-number-field-zero"),
      issueResponse("issue-id-102"),
      existingItemResponse("project-create-number-field-zero", "item-create-number-field-zero"),
      fieldsResponse([]),
      {
        createProjectV2Field: {
          projectV2Field: {
            id: "field-comment-count-zero",
            name: "Comment Count",
            dataType: "NUMBER",
          },
        },
      },
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCalls.length).toBe(1);
    expect(updateCalls[0][1].value).toEqual({ number: 0 });

    expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("Field type mismatch"));
  });

  it("updates an existing NUMBER field with a numeric value without spurious type mismatch warning", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 103,
      fields: {
        "Comment Count": 30,
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-existing-number-field"),
      issueResponse("issue-id-103"),
      existingItemResponse("project-existing-number-field", "item-existing-number-field"),
      fieldsResponse([{ id: "field-comment-count", name: "Comment Count", dataType: "NUMBER" }]),
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const updateCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCall).toBeDefined();
    expect(updateCall[1].value).toEqual({ number: 30 });

    // No spurious type mismatch warning should be logged
    expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("Field type mismatch"));
  });

  it("creates a NUMBER field when field name contains 'date' but value is numeric", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 104,
      fields: {
        update_date_count: 30,
      },
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project-date-name-number-field"),
      issueResponse("issue-id-104"),
      existingItemResponse("project-date-name-number-field", "item-date-name-number-field"),
      fieldsResponse([]),
      {
        createProjectV2Field: {
          projectV2Field: {
            id: "field-update-date-count",
            name: "Update Date Count",
            dataType: "NUMBER",
          },
        },
      },
      updateFieldValueResponse(),
    ]);

    await updateProject(output);

    const createCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("createProjectV2Field"));
    expect(createCalls.length).toBe(1);
    expect(createCalls[0][1].dataType).toBe("NUMBER");

    const updateCalls = mockGithub.graphql.mock.calls.filter(([query]) => query.includes("updateProjectV2ItemFieldValue"));
    expect(updateCalls.length).toBe(1);
    expect(updateCalls[0][1].value).toEqual({ number: 30 });

    expect(mockCore.warning).not.toHaveBeenCalledWith(expect.stringContaining("looks like a date field"));
  });

  it("should reject update_project message with missing project field", async () => {
    const messageHandler = await updateProjectHandlerFactory({});

    const messageWithoutProject = {
      type: "update_project",
      content_type: "draft_issue",
      draft_title: "Test Draft Issue",
      draft_body: "This is a test",
      fields: {
        status: "Todo",
      },
      // Missing "project" field - this should fail
    };

    const result = await messageHandler(messageWithoutProject, new Map());

    expect(result.success).toBe(false);
    expect(result.error).toContain('Missing required "project" field');
    expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("Missing required"));
  });

  it("should reject update_project message with empty project field", async () => {
    const messageHandler = await updateProjectHandlerFactory({});

    const messageWithEmptyProject = {
      type: "update_project",
      project: "",
      content_type: "issue",
      content_number: 123,
      fields: {
        status: "Todo",
      },
    };

    const result = await messageHandler(messageWithEmptyProject, new Map());

    expect(result.success).toBe(false);
    expect(result.error).toContain('Missing required "project" field');
    expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("Missing required"));
  });

  it("should fail when project field is missing even if GH_AW_PROJECT_URL is set", async () => {
    // Set default project URL in environment (should be ignored)
    const defaultProjectUrl = "https://github.com/orgs/testowner/projects/60";
    process.env.GH_AW_PROJECT_URL = defaultProjectUrl;

    const messageHandler = await updateProjectHandlerFactory({});

    const messageWithoutProject = {
      type: "update_project",
      content_type: "draft_issue",
      draft_title: "Test Draft Issue",
      draft_body: "This is a test",
    };

    const result = await messageHandler(messageWithoutProject, new Map());

    expect(result.success).toBe(false);
    expect(result.error).toBe('Missing required "project" field. The agent must explicitly include the project URL in the output message.');
    expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining('Missing required "project" field'));

    // Cleanup
    delete process.env.GH_AW_PROJECT_URL;
  });

  it("should succeed when project field is explicitly provided", async () => {
    // Set default project URL in environment (should be ignored since message has explicit project)
    process.env.GH_AW_PROJECT_URL = "https://github.com/orgs/testowner/projects/999";

    const messageHandler = await updateProjectHandlerFactory({});

    const messageProjectUrl = "https://github.com/orgs/testowner/projects/60";
    const messageWithProject = {
      type: "update_project",
      project: messageProjectUrl,
      content_type: "draft_issue",
      draft_title: "Test Draft Issue",
      draft_body: "This is a test",
    };

    queueResponses([
      repoResponse(),
      viewerResponse(),
      orgProjectV2Response(messageProjectUrl, 60, "project-message"),
      emptyItemsResponse(), // No existing drafts with this title
      addDraftIssueResponse("draft-item-message"),
    ]);

    const result = await messageHandler(messageWithProject, new Map());

    expect(result.success).toBe(true);
    expect(getOutput("item-id")).toBe("draft-item-message");

    // Cleanup
    delete process.env.GH_AW_PROJECT_URL;
  });

  it("should fail gracefully when both direct query and fallback list query fail", async () => {
    const messageHandler = await updateProjectHandlerFactory({});

    // Mock GraphQL responses - both queries fail
    const notFoundError = new Error("Could not resolve to a ProjectV2 with the number 146.");
    notFoundError.errors = [
      {
        type: "NOT_FOUND",
        message: "Could not resolve to a ProjectV2 with the number 146.",
        path: ["organization", "projectV2"],
      },
    ];

    const apiError = new Error("Request failed due to following response errors:\n - Something went wrong while executing your query.");
    apiError.errors = [
      {
        message: "Something went wrong while executing your query.",
      },
    ];

    // Setup mocks: repo query, viewer query, direct project query (fails), fallback list query (fails)
    mockGithub.graphql
      .mockResolvedValueOnce(repoResponse()) // Repository query
      .mockResolvedValueOnce(viewerResponse()) // Viewer query
      .mockRejectedValueOnce(notFoundError) // Direct projectV2 query fails
      .mockRejectedValueOnce(apiError); // Fallback projectsV2 list query fails

    const projectUrl = "https://github.com/orgs/testowner/projects/146";
    const messageWithProject = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 123,
    };

    const result = await messageHandler(messageWithProject, new Map());

    expect(result.success).toBe(false);
    expect(result.error).toContain("Unable to resolve project #146");
    expect(result.error).toContain("Both direct projectV2 query and fallback projectsV2 list query failed");
    expect(result.error).toContain("transient GitHub API error");
  });
});

describe("update_project temporary project ID resolution", () => {
  let mockSetup;
  let messageHandler;

  beforeEach(() => {
    vi.clearAllMocks();

    // Reset mock implementation
    mockGithub.graphql.mockReset();

    // Create a minimal mock setup for the handler
    mockSetup = {
      core: mockCore,
      github: mockGithub,
      context: mockContext,
      updateProjectHandlerFactory,
    };
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("resolves temporary project ID with 8 alphanumeric characters (generated format)", async () => {
    const temporaryId = "aw_AbC12345"; // 8 chars, mixed case
    const projectUrl = "https://github.com/orgs/testowner/projects/99";
    const tempIdMap = new Map();
    tempIdMap.set("aw_abc12345", { projectUrl }); // Stored in lowercase

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 99, "project-resolved"), issueResponse("issue-id-1"), existingItemResponse("project-resolved", "item-resolved"), fieldsResponse([])]);

    // Create handler with config
    const config = { max: 100 };
    messageHandler = await updateProjectHandlerFactory(config);

    const message = {
      type: "update_project",
      project: temporaryId, // Using temporary ID
      content_type: "issue",
      content_number: 42,
    };

    const result = await messageHandler(message, {}, tempIdMap);

    expect(result.success).toBe(true);
    expect(mockCore.info).toHaveBeenCalledWith(`Resolved temporary project ID ${temporaryId} to ${projectUrl}`);
  });

  it("resolves temporary project ID with # prefix", async () => {
    const temporaryId = "#aw_Test99"; // With hash prefix
    const projectUrl = "https://github.com/orgs/testowner/projects/88";
    const tempIdMap = new Map();
    tempIdMap.set("aw_test99", { projectUrl }); // Stored without hash, lowercase

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 88, "project-hash"), issueResponse("issue-id-2"), existingItemResponse("project-hash", "item-hash"), fieldsResponse([])]);

    const config = { max: 100 };
    messageHandler = await updateProjectHandlerFactory(config);

    const message = {
      type: "update_project",
      project: temporaryId,
      content_type: "issue",
      content_number: 43,
    };

    const result = await messageHandler(message, {}, tempIdMap);

    expect(result.success).toBe(true);
    expect(mockCore.info).toHaveBeenCalledWith(`Resolved temporary project ID ${temporaryId} to ${projectUrl}`);
  });

  it("resolves temporary project ID with 3 characters (minimum)", async () => {
    const temporaryId = "aw_abc"; // 3 chars minimum
    const projectUrl = "https://github.com/orgs/testowner/projects/77";
    const tempIdMap = new Map();
    tempIdMap.set("aw_abc", { projectUrl });

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 77, "project-min"), issueResponse("issue-id-3"), existingItemResponse("project-min", "item-min"), fieldsResponse([])]);

    const config = { max: 100 };
    messageHandler = await updateProjectHandlerFactory(config);

    const message = {
      type: "update_project",
      project: temporaryId,
      content_type: "issue",
      content_number: 44,
    };

    const result = await messageHandler(message, {}, tempIdMap);

    expect(result.success).toBe(true);
    expect(mockCore.info).toHaveBeenCalledWith(`Resolved temporary project ID ${temporaryId} to ${projectUrl}`);
  });

  it("throws error when temporary project ID is not found in map", async () => {
    const temporaryId = "aw_NotFound";
    const tempIdMap = new Map(); // Empty map

    const config = { max: 100 };
    messageHandler = await updateProjectHandlerFactory(config);

    const message = {
      type: "update_project",
      project: temporaryId,
      content_type: "issue",
      content_number: 45,
    };

    const result = await messageHandler(message, {}, tempIdMap);

    expect(result.success).toBe(false);
    expect(result.error).toMatch(/Temporary project ID 'aw_NotFound' not found.*Ensure create_project was called before update_project/);
  });

  it("handles full project URL normally (not treated as temporary ID)", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/66";
    const tempIdMap = new Map();
    // Map has an entry, but it shouldn't be used since we're passing full URL
    tempIdMap.set("aw_other", { projectUrl: "https://github.com/orgs/other/projects/1" });

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 66, "project-full"), issueResponse("issue-id-4"), existingItemResponse("project-full", "item-full"), fieldsResponse([])]);

    const config = { max: 100 };
    messageHandler = await updateProjectHandlerFactory(config);

    const message = {
      type: "update_project",
      project: projectUrl, // Full URL, not temporary ID
      content_type: "issue",
      content_number: 46,
    };

    const result = await messageHandler(message, {}, tempIdMap);

    expect(result.success).toBe(true);
    // Should NOT log temporary ID resolution
    expect(mockCore.info).not.toHaveBeenCalledWith(expect.stringContaining("Resolved temporary project ID"));
  });
});

describe("update_project target_repo cross-repo content resolution", () => {
  it("uses target_repo owner/repo when resolving issue content_number", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 123,
      target_repo: "otherorg/otherrepo",
    };

    // Queue responses - issue is resolved against otherorg/otherrepo
    queueResponses([
      repoResponse(), // repository info for testowner/testrepo (project owner lookup)
      viewerResponse(),
      orgProjectV2Response(projectUrl, 60, "project123"),
      issueResponse("issue-id-123"),
      emptyItemsResponse(),
      { addProjectV2ItemById: { item: { id: "item-cross" } } },
    ]);

    await updateProject(output);

    // Verify the GraphQL query was made with the correct cross-repo owner/repo
    const contentQueryCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("issue(number:"));
    expect(contentQueryCall).toBeDefined();
    expect(contentQueryCall[1]).toMatchObject({ owner: "otherorg", repo: "otherrepo", number: 123 });

    expect(getOutput("item-id")).toBe("item-cross");
    expect(mockCore.info).toHaveBeenCalledWith(expect.stringContaining("Using target_repo otherorg/otherrepo for content resolution"));
  });

  it("normalizes camelCase targetRepo to target_repo", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 5,
      targetRepo: "otherorg/otherrepo", // camelCase alias
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-5"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item-camel" } } }]);

    await updateProject(output);

    const contentQueryCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("issue(number:"));
    expect(contentQueryCall).toBeDefined();
    expect(contentQueryCall[1]).toMatchObject({ owner: "otherorg", repo: "otherrepo", number: 5 });
  });

  it("throws on invalid target_repo format", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 1,
      target_repo: "invalid-no-slash",
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123")]);

    await expect(updateProject(output)).rejects.toThrow(/Invalid target_repo format/);
  });

  it("falls back to context.repo when target_repo is not provided", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const output = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 7,
      // No target_repo - should use context.repo (testowner/testrepo)
    };

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-7"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item-default" } } }]);

    await updateProject(output);

    const contentQueryCall = mockGithub.graphql.mock.calls.find(([query]) => query.includes("issue(number:"));
    expect(contentQueryCall).toBeDefined();
    // Should use context.repo values (testowner/testrepo)
    expect(contentQueryCall[1]).toMatchObject({ owner: "testowner", repo: "testrepo", number: 7 });
    expect(mockCore.info).not.toHaveBeenCalledWith(expect.stringContaining("Using target_repo"));
  });
});

describe("update_project handler: target_repo allowed-repos validation", () => {
  let messageHandler;

  beforeEach(() => {
    mockGithub.graphql.mockReset();
    clearCoreMocks();
  });

  it("rejects target_repo not in allowed-repos", async () => {
    const config = { max: 10, allowed_repos: ["org/allowed-repo"] };
    messageHandler = await updateProjectHandlerFactory(config, mockGithub);

    const message = {
      type: "update_project",
      project: "https://github.com/orgs/testowner/projects/60",
      content_type: "issue",
      content_number: 1,
      target_repo: "org/forbidden-repo",
    };

    const result = await messageHandler(message, {}, new Map());

    expect(result.success).toBe(false);
    expect(result.error).toMatch(/not allowed for cross-repo content resolution/);
    expect(mockCore.error).toHaveBeenCalledWith(expect.stringContaining("org/forbidden-repo"));
  });

  it("allows target_repo that matches the default target-repo config", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const config = { max: 10, "target-repo": "org/target-repo", allowed_repos: [] };
    messageHandler = await updateProjectHandlerFactory(config, mockGithub);

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-2"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item-allowed" } } }]);

    const message = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 2,
      target_repo: "org/target-repo", // Same as configured target-repo
    };

    const result = await messageHandler(message, {}, new Map());

    expect(result.success).toBe(true);
  });

  it("allows target_repo that matches an entry in allowed-repos", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const config = { max: 10, allowed_repos: ["org/allowed-repo", "org/another-repo"] };
    messageHandler = await updateProjectHandlerFactory(config, mockGithub);

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-3"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item-in-list" } } }]);

    const message = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 3,
      target_repo: "org/allowed-repo",
    };

    const result = await messageHandler(message, {}, new Map());

    expect(result.success).toBe(true);
  });

  it("allows wildcard allowed-repo pattern", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const config = { max: 10, allowed_repos: ["org/*"] };
    messageHandler = await updateProjectHandlerFactory(config, mockGithub);

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-4"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item-wildcard" } } }]);

    const message = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 4,
      target_repo: "org/any-repo-in-org",
    };

    const result = await messageHandler(message, {}, new Map());

    expect(result.success).toBe(true);
  });

  it("does not validate target_repo when not provided", async () => {
    const projectUrl = "https://github.com/orgs/testowner/projects/60";
    const config = { max: 10, allowed_repos: ["org/specific-repo"] };
    messageHandler = await updateProjectHandlerFactory(config, mockGithub);

    queueResponses([repoResponse(), viewerResponse(), orgProjectV2Response(projectUrl, 60, "project123"), issueResponse("issue-id-5"), emptyItemsResponse(), { addProjectV2ItemById: { item: { id: "item-no-target" } } }]);

    const message = {
      type: "update_project",
      project: projectUrl,
      content_type: "issue",
      content_number: 5,
      // No target_repo - should pass validation
    };

    const result = await messageHandler(message, {}, new Map());

    expect(result.success).toBe(true);
  });
});

describe("normalizeUpdateProjectOutput", () => {
  it("returns non-object values unchanged", () => {
    expect(normalizeUpdateProjectOutput(null)).toBeNull();
    expect(normalizeUpdateProjectOutput(undefined)).toBeUndefined();
    expect(normalizeUpdateProjectOutput("string")).toBe("string");
    expect(normalizeUpdateProjectOutput(42)).toBe(42);
  });

  it("normalizes camelCase contentType to content_type", () => {
    const result = normalizeUpdateProjectOutput({ contentType: "issue" });
    expect(result.content_type).toBe("issue");
  });

  it("normalizes camelCase contentNumber to content_number", () => {
    const result = normalizeUpdateProjectOutput({ contentNumber: 42 });
    expect(result.content_number).toBe(42);
  });

  it("normalizes camelCase targetRepo to target_repo", () => {
    const result = normalizeUpdateProjectOutput({ targetRepo: "org/repo" });
    expect(result.target_repo).toBe("org/repo");
  });

  it("normalizes camelCase draftTitle to draft_title", () => {
    const result = normalizeUpdateProjectOutput({ draftTitle: "My Draft" });
    expect(result.draft_title).toBe("My Draft");
  });

  it("normalizes camelCase draftBody to draft_body", () => {
    const result = normalizeUpdateProjectOutput({ draftBody: "Body text" });
    expect(result.draft_body).toBe("Body text");
  });

  it("normalizes camelCase draftIssueId to draft_issue_id", () => {
    const result = normalizeUpdateProjectOutput({ draftIssueId: "aw_abc123" });
    expect(result.draft_issue_id).toBe("aw_abc123");
  });

  it("normalizes camelCase temporaryId to temporary_id", () => {
    const result = normalizeUpdateProjectOutput({ temporaryId: "aw_xyz" });
    expect(result.temporary_id).toBe("aw_xyz");
  });

  it("normalizes camelCase fieldDefinitions to field_definitions", () => {
    const defs = [{ name: "Status", data_type: "TEXT" }];
    const result = normalizeUpdateProjectOutput({ fieldDefinitions: defs });
    expect(result.field_definitions).toBe(defs);
  });

  it("does not overwrite existing snake_case keys with camelCase aliases", () => {
    const result = normalizeUpdateProjectOutput({ content_type: "issue", contentType: "pull_request" });
    expect(result.content_type).toBe("issue");
  });

  it("handles a full camelCase payload", () => {
    const result = normalizeUpdateProjectOutput({
      contentType: "draft_issue",
      contentNumber: 7,
      targetRepo: "org/repo",
      draftTitle: "T",
      draftBody: "B",
      draftIssueId: "aw_id1",
      temporaryId: "aw_tmp1",
      fieldDefinitions: [],
    });
    expect(result.content_type).toBe("draft_issue");
    expect(result.content_number).toBe(7);
    expect(result.target_repo).toBe("org/repo");
    expect(result.draft_title).toBe("T");
    expect(result.draft_body).toBe("B");
    expect(result.draft_issue_id).toBe("aw_id1");
    expect(result.temporary_id).toBe("aw_tmp1");
    expect(result.field_definitions).toEqual([]);
  });
});

describe("summarizeProjectsV2", () => {
  it("returns '(none)' for empty array", () => {
    expect(summarizeProjectsV2([])).toBe("(none)");
  });

  it("returns '(none)' for null or non-array input", () => {
    expect(summarizeProjectsV2(null)).toBe("(none)");
    expect(summarizeProjectsV2(undefined)).toBe("(none)");
  });

  it("formats a single open project correctly", () => {
    const projects = [{ number: 42, title: "My Project" }];
    expect(summarizeProjectsV2(projects)).toBe("#42 My Project");
  });

  it("formats a closed project with '(closed)' marker", () => {
    const projects = [{ number: 10, title: "Old Project", closed: true }];
    expect(summarizeProjectsV2(projects)).toBe("#10 (closed) Old Project");
  });

  it("joins multiple projects with semicolons", () => {
    const projects = [
      { number: 1, title: "Alpha" },
      { number: 2, title: "Beta" },
    ];
    expect(summarizeProjectsV2(projects)).toBe("#1 Alpha; #2 Beta");
  });

  it("filters out entries missing number or title", () => {
    const projects = [{ number: 5, title: "Valid" }, { title: "No number" }, { number: 6 }, null];
    expect(summarizeProjectsV2(projects)).toBe("#5 Valid");
  });

  it("respects the limit parameter", () => {
    const projects = Array.from({ length: 5 }, (_, i) => ({ number: i + 1, title: `Project ${i + 1}` }));
    const result = summarizeProjectsV2(projects, 3);
    expect(result.split("; ").length).toBe(3);
  });
});

describe("summarizeEmptyProjectsV2List", () => {
  it("returns '(none)' for empty list with no diagnostics", () => {
    expect(summarizeEmptyProjectsV2List({})).toBe("(none)");
  });

  it("includes totalCount context when items exist but none readable", () => {
    const result = summarizeEmptyProjectsV2List({ totalCount: 3 });
    expect(result).toContain("totalCount=3");
    expect(result).toContain("0 readable project nodes");
  });

  it("includes diagnostic counts in output", () => {
    const result = summarizeEmptyProjectsV2List({
      totalCount: 0,
      diagnostics: { rawNodesCount: 2, nullNodesCount: 2, rawEdgesCount: 1, nullEdgeNodesCount: 1 },
    });
    expect(result).toContain("nodes=2");
    expect(result).toContain("null=2");
    expect(result).toContain("edges=1");
  });

  it("includes SSO hint in message when totalCount > 0", () => {
    const result = summarizeEmptyProjectsV2List({ totalCount: 5, diagnostics: { rawNodesCount: 0, nullNodesCount: 0, rawEdgesCount: 0, nullEdgeNodesCount: 0 } });
    expect(result).toContain("totalCount=5");
    expect(result).toContain("0 readable project nodes");
  });
});

describe("inferFieldDataType", () => {
  const datePattern = /^\d{4}-\d{2}-\d{2}$/;

  it("returns DATE for a date field name with valid date value", () => {
    expect(inferFieldDataType("start_date", "2024-01-15", datePattern)).toBe("DATE");
  });

  it("returns DATE for field containing 'date' in name with valid date value", () => {
    expect(inferFieldDataType("due_date", "2024-06-30", datePattern)).toBe("DATE");
  });

  it("returns SINGLE_SELECT for date field name with non-date value", () => {
    expect(inferFieldDataType("start_date", "Q1", datePattern)).toBe("SINGLE_SELECT");
  });

  it("returns TEXT for 'classification' field regardless of value", () => {
    expect(inferFieldDataType("classification", "some-value", datePattern)).toBe("TEXT");
  });

  it("returns TEXT for 'Classification' (case-insensitive match)", () => {
    expect(inferFieldDataType("Classification", "A", datePattern)).toBe("TEXT");
  });

  it("returns TEXT for pipe-delimited value", () => {
    expect(inferFieldDataType("status", "A|B|C", datePattern)).toBe("TEXT");
  });

  it("returns SINGLE_SELECT for non-date non-text field", () => {
    expect(inferFieldDataType("priority", "High", datePattern)).toBe("SINGLE_SELECT");
  });

  it("returns NUMBER for finite numeric field value", () => {
    expect(inferFieldDataType("score", 42, datePattern)).toBe("NUMBER");
  });

  it("returns NUMBER for zero value", () => {
    expect(inferFieldDataType("count", 0, datePattern)).toBe("NUMBER");
  });

  it("returns NUMBER for negative numeric field value", () => {
    expect(inferFieldDataType("delta", -5, datePattern)).toBe("NUMBER");
  });

  it("returns SINGLE_SELECT for non-finite numeric value (Infinity)", () => {
    expect(inferFieldDataType("score", Infinity, datePattern)).toBe("SINGLE_SELECT");
  });

  it("returns SINGLE_SELECT for boolean field value", () => {
    expect(inferFieldDataType("active", true, datePattern)).toBe("SINGLE_SELECT");
  });

  it("returns DATE for 'updated_date' with valid date value", () => {
    expect(inferFieldDataType("updated_date", "2025-12-31", datePattern)).toBe("DATE");
  });

  it("returns SINGLE_SELECT for date field name with invalid date format", () => {
    expect(inferFieldDataType("end_date", "2024/06/30", datePattern)).toBe("SINGLE_SELECT");
  });

  it("returns NUMBER for a field name containing 'date' with a numeric value", () => {
    expect(inferFieldDataType("update_date_count", 30, datePattern)).toBe("NUMBER");
  });
});
