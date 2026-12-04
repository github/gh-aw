// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { UNTRACKED, projectCards, projectTitle } from "./work_queue_projects.cjs";
import { replayTransactions } from "./work_queue_replay.cjs";
import { bind, commit, dispatchNext, fakeQueueGitHub, finish, launch, ledgerText, producer, projector, submit, work } from "./work_queue_test_helpers.cjs";

const context = { repo: { owner: "owner", repo: "repo" }, serverUrl: "https://github.com", workflow: "Queue dispatcher", runId: 100, runAttempt: 1 };
const policy = {
  version: 5,
  pending_limit: 30,
  issues: false,
  effect_scope: "owner/repo",
  workers: ["worker"],
  pools: { default: { concurrency: 16, per_account_limit: 0, max_attempts: 3, mode: "project" } },
};

/** In-memory Projects v2 GraphQL API holding the repository's projects and their items. */
function fakeProjects() {
  /** @type {any[]} */
  const projects = [];
  /** @type {Map<string, any>} */
  const items = new Map();
  /** @type {string[]} */
  const calls = [];
  let serial = 0;
  /** @type {Error | null} */
  let lookupError = null;
  const board = project => ({
    id: project.id,
    number: project.number,
    title: project.title,
    closed: false,
    viewerCanUpdate: project.canUpdate,
    field: { id: project.fieldId, options: project.options.map(option => ({ ...option })) },
  });
  const find = id => projects.find(project => project.id === id);
  const client = {
    /** @param {string} query @param {any} variables */
    graphql: async (query, variables) => {
      const name = /(createProjectV2View|createProjectV2|updateProjectV2Field\(|updateProjectV2ItemFieldValue|addProjectV2DraftIssue|updateProjectV2DraftIssue|deleteProjectV2Item|projectsV2|nodes\(ids)/.exec(query)?.[1] ?? "unknown";
      calls.push(name.replace("(", ""));
      const input = variables.input;
      switch (name) {
        case "projectsV2":
          return { repository: { projectsV2: { pageInfo: { hasNextPage: false, endCursor: null }, nodes: projects.map(board) } } };
        case "createProjectV2": {
          const project = {
            id: `PVT_${++serial}`,
            number: projects.length + 1,
            title: input.title,
            ownerId: input.ownerId,
            repositoryId: input.repositoryId,
            canUpdate: true,
            fieldId: `PVTSSF_${serial}`,
            views: [],
            options: [
              { id: "opt_todo", name: "Todo", color: "GRAY", description: "This item hasn't been started" },
              { id: "opt_progress", name: "In Progress", color: "YELLOW", description: "This is actively being worked on" },
              { id: "opt_done", name: "Done", color: "PURPLE", description: "This has been completed" },
            ],
          };
          projects.push(project);
          return { createProjectV2: { projectV2: board(project) } };
        }
        case "createProjectV2View":
          find(input.projectId).views.push({ name: input.name, layout: input.layout });
          return { createProjectV2View: { projectV2View: { id: `PVTV_${++serial}` } } };
        case "updateProjectV2Field(": {
          const project = projects.find(candidate => candidate.fieldId === input.fieldId);
          project.options = input.singleSelectOptions.map(option => ({ ...option, id: option.id ?? `opt_${option.name.toLowerCase()}` }));
          return { updateProjectV2Field: { projectV2Field: { id: project.fieldId, options: project.options } } };
        }
        case "nodes(ids": {
          if (lookupError) throw lookupError;
          const nodes = variables.ids.map(id => {
            const item = items.get(id);
            return item ? { id, isArchived: item.archived, project: { id: item.projectId }, content: { id: item.draftId } } : null;
          });
          const errors = nodes.flatMap((node, index) => (node ? [] : [{ type: "NOT_FOUND", path: ["nodes", index], message: `Could not resolve to a node with the global id of '${variables.ids[index]}'` }]));
          if (errors.length) throw Object.assign(new Error(errors[0].message), { errors, data: { nodes } });
          return { nodes };
        }
        case "addProjectV2DraftIssue": {
          const item = { id: `PVTI_${++serial}`, draftId: `DI_${serial}`, projectId: input.projectId, title: input.title, body: input.body, archived: false, status: null };
          items.set(item.id, item);
          return { addProjectV2DraftIssue: { projectItem: { id: item.id } } };
        }
        case "updateProjectV2ItemFieldValue":
          items.get(input.itemId).status = input.value.singleSelectOptionId;
          return { updateProjectV2ItemFieldValue: { projectV2Item: { id: input.itemId } } };
        case "updateProjectV2DraftIssue":
          for (const item of items.values()) if (item.draftId === input.draftIssueId) item.body = input.body;
          return { updateProjectV2DraftIssue: { draftIssue: { id: input.draftIssueId } } };
        case "deleteProjectV2Item":
          items.delete(input.itemId);
          return { deleteProjectV2Item: { deletedItemId: input.itemId } };
      }
      throw new Error(`unexpected query ${query}`);
    },
  };
  return {
    client,
    projects,
    items,
    calls,
    /** @param {Error | null} error */
    failLookups: error => (lookupError = error),
    /** @param {string} id */
    status: id => {
      const item = items.get(id);
      return find(item.projectId).options.find(option => option.id === item.status)?.name;
    },
  };
}

function setup(works = [work("a")]) {
  const queue = fakeQueueGitHub(ledgerText(submit([], works)));
  const queueGraphql = queue.githubClient.graphql;
  queue.githubClient.graphql = async (query, ...rest) => (query.includes("owner { id }") ? { repository: { id: "R_repo", owner: { id: "O_owner" } } } : queueGraphql(query, ...rest));
  queue.githubClient.rest.repos.get = async () => ({ data: { id: 77, full_name: "owner/repo", default_branch: "main", size: 1 } });
  const board = fakeProjects();
  const log = () =>
    queue
      .contents()
      .trim()
      .split("\n")
      .map(line => JSON.parse(line));
  const state = () => replayTransactions(log());
  const warning = vi.fn();
  const info = vi.fn();
  const project = (overrides = {}) => projectCards({ githubClient: queue.githubClient, projectClient: board.client, context, core: { warning, info }, policy, pools: ["default"], ...overrides });
  /** @param {string} key */
  const tracked = key => state().works.get(work(key).work_id);
  /** Claim Work and record its launch; returns the Dispatch id. */
  const claim = () => {
    const { log: claimed, decision } = dispatchNext(log(), { max_claims: 1, max_dispatches: 1 });
    const dispatchId = decision.dispatches[0];
    queue.install(ledgerText(launch(claimed, dispatchId)));
    return dispatchId;
  };
  return { queue, board, log, state, project, tracked, claim, warning, info };
}

describe("projectCards", () => {
  beforeEach(() => {
    vi.stubEnv("GH_AW_WORKFLOW_NAME", "");
    vi.stubEnv("GITHUB_REPOSITORY", "owner/repo");
    vi.stubEnv("GITHUB_SERVER_URL", "https://github.com");
    vi.stubEnv("GITHUB_WORKFLOW_REF", "owner/repo/.github/workflows/agentics-maintenance.yml@refs/heads/main");
    vi.stubEnv("GITHUB_RUN_ID", "100");
    vi.stubEnv("GITHUB_RUN_ATTEMPT", "1");
    vi.stubEnv("GITHUB_REPOSITORY_ID", "77");
    vi.stubEnv("GITHUB_JOB", "work_queue_dispatch_default");
    vi.stubEnv("GH_AW_JOB_CHECK_RUN_ID", "7");
    vi.stubEnv("GH_AW_WORKFLOW_ID", "agentics-maintenance");
  });
  afterEach(() => vi.unstubAllEnvs());

  it("creates the pool board with its columns and links one Pending card per Work", async () => {
    const { board, project, tracked, info } = setup();
    const result = await project();
    expect(result).toMatchObject({ created: 1, warnings: [] });
    expect(info).toHaveBeenCalledWith("Work queue project boards #1 default: 1 created, 0 moved, 0 cancelled");
    expect(board.projects).toHaveLength(1);
    const [created] = board.projects;
    expect(created).toMatchObject({ title: projectTitle("default"), ownerId: "O_owner", repositoryId: "R_repo", views: [{ name: "Board", layout: "BOARD_LAYOUT" }] });
    expect(created.options.map(option => [option.name, option.id])).toEqual([
      ["Pending", "opt_todo"],
      ["Running", "opt_progress"],
      ["Done", "opt_done"],
      ["Cancelled", "opt_cancelled"],
    ]);
    const [item] = board.items.values();
    expect(board.status(item.id)).toBe("Pending");
    expect(item.title).toBe("a");
    expect(item.body).toContain("Removing it while it is Pending cancels the Work.");
    expect(item.body).toContain(`<!-- gh-aw-work-queue-card:${work("a").work_id} -->`);
    expect(tracked("a").tracker).toEqual({ kind: "project_item", host: "github.com", repository: "owner/repo", repository_id: "77", resource_id: item.id, number: "1" });

    // A second pass adopts the board and adds nothing.
    await project();
    expect(board.projects).toHaveLength(1);
    expect(board.items.size).toBe(1);
    expect(board.calls.filter(call => call === "updateProjectV2Field")).toHaveLength(1);
  });

  it("cancels available Work whose card was deleted, then records it untracked", async () => {
    const { board, project, tracked } = setup();
    await project();
    board.items.clear();
    expect(await project()).toMatchObject({ cancelled: 1 });
    expect(tracked("a")).toMatchObject({ state: "cancelled", cancellation_reason: "tracker_closed" });
    expect(tracked("a").tracker_update).toBeUndefined();
    await project();
    expect(tracked("a").tracker_update).toBe(UNTRACKED);
  });

  it("never cancels claimed Work, archived cards, or cards on another project", async () => {
    const { board, log, project, tracked, claim } = setup([work("a"), work("b"), work("c")]);
    await project();
    const card = key => board.items.get(tracked(key).tracker.resource_id);
    claim();
    expect(tracked("a").state).toBe("claimed");
    board.items.delete(card("a").id);
    card("b").archived = true;
    card("c").projectId = "PVT_elsewhere";
    expect(await project()).toMatchObject({ cancelled: 0 });
    expect(tracked("a").state).toBe("claimed");
    expect(tracked("b").state).toBe("available");
    expect(tracked("c").state).toBe("available");
    // The claimed Work's card is gone, so its Running move is recorded untracked.
    expect(replayTransactions(log()).claims.get(tracked("a").claim_id).tracker_update).toBe(UNTRACKED);
  });

  it("commits nothing when lookups fail, the board is read-only, or no token is set", async () => {
    const lookup = setup();
    await lookup.project();
    const before = lookup.log().length;
    lookup.board.items.clear();
    lookup.board.failLookups(Object.assign(new Error("rate limited"), { errors: [{ type: "RATE_LIMITED" }], data: { nodes: [null] } }));
    const failed = await lookup.project();
    expect(lookup.log()).toHaveLength(before);
    expect(failed.warnings).toEqual([expect.stringContaining("rate limited")]);

    const readOnly = setup();
    await readOnly.project();
    readOnly.board.projects[0].canUpdate = false;
    readOnly.board.items.clear();
    const length = readOnly.log().length;
    expect((await readOnly.project()).warnings).toEqual([expect.stringContaining("is not writable")]);
    expect(readOnly.log()).toHaveLength(length);

    const tokenless = setup();
    vi.stubEnv("GH_AW_PROJECT_GITHUB_TOKEN", "");
    const skipped = await tokenless.project({ projectClient: undefined });
    expect(skipped.warnings).toEqual(["Work queue project projection skipped: GH_AW_PROJECT_GITHUB_TOKEN is not set"]);
    expect(tokenless.log()).toHaveLength(1);
    expect(tokenless.board.calls).toEqual([]);
  });

  it("moves cards to Running, Done and Cancelled and records each move", async () => {
    const { queue, board, log, project, tracked, claim } = setup([work("a"), work("b")]);
    await project();
    const card = key => board.items.get(tracked(key).tracker.resource_id);
    const dispatchId = claim();
    await project();
    expect(board.status(card("a").id)).toBe("Running");
    expect(card("a").body).toContain("https://github.com/owner/repo/actions/runs/200");
    const claimId = tracked("a").claim_id;
    expect(replayTransactions(log()).claims.get(claimId).tracker_update).toBe("opt_progress");

    queue.install(ledgerText(finish(bind(log(), dispatchId), dispatchId)));
    queue.install(ledgerText(commit(log(), producer, "cancel_work", { work_ids: [work("b").work_id], reason: "operator" }, [{ kind: "WorkCancellation", work_id: work("b").work_id, reason: "operator" }])));
    await project();
    expect(board.status(card("a").id)).toBe("Done");
    expect(card("a").body).toContain("Work completed.");
    expect(tracked("a").tracker_update).toBe("opt_done");
    expect(board.status(card("b").id)).toBe("Cancelled");
    expect(card("b").body).toContain("operator");
    expect(tracked("b").tracker_update).toBe("opt_cancelled");
  });

  it("only moves existing cards when transitionsOnly", async () => {
    const { queue, board, project, tracked, claim, log } = setup([work("a"), work("b")]);
    await project();
    claim();
    board.items.delete(tracked("b").tracker.resource_id);
    queue.install(ledgerText(submit(log(), [work("c")])));
    board.calls.length = 0;
    const result = await project({ pools: undefined, transitionsOnly: true });
    expect(result).toMatchObject({ created: 0, cancelled: 0, moved: 1, warnings: [] });
    expect(board.status(tracked("a").tracker.resource_id)).toBe("Running");
    expect(tracked("b").state).toBe("available");
    expect(tracked("c").tracker).toBeUndefined();
    expect(board.calls).not.toContain("createProjectV2");
    expect(board.calls).not.toContain("addProjectV2DraftIssue");
    expect(board.calls).not.toContain("updateProjectV2Field");
  });

  it("deletes its new card when another writer linked the Work first", async () => {
    const { queue, board, log, project, tracked } = setup();
    const other = { kind: "project_item", host: "github.com", repository: "owner/repo", repository_id: "77", resource_id: "PVTI_other", number: "1" };
    queue.state.beforeUpdate = () => {
      const operations = [{ kind: "TrackerLink", work_id: work("a").work_id, tracker: other }];
      queue.install(ledgerText(commit(log(), projector, "tracker_link", { operations }, operations)));
    };
    await project();
    expect(tracked("a").tracker).toEqual(other);
    expect(board.items.size).toBe(0);
    expect(board.calls).toContain("deleteProjectV2Item");
  });
});
