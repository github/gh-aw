// @ts-check
import { describe, expect, it, vi } from "vitest";
import { main } from "./steer_work_queue_issue.cjs";
import { replayTransactions } from "./work_queue_replay.cjs";
import { commit, fakeQueueGitHub, ledgerText, projector, submit, work } from "./work_queue_test_helpers.cjs";

const tracker = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "77", resource_id: "1000", number: "1" };

/** @param {any[]} [log] */
function linkedLog(log = submit([], [work("a")])) {
  const link = { kind: "TrackerLink", work_id: work("a").work_id, tracker };
  return commit(log, projector, "tracker_link", { operations: [link] }, [link]);
}

function commentEvent({ body = "Only touch Go files", login = "maintainer", type = "User", id = 31, action = "created", issueId = 1000 } = {}) {
  return { repo: { owner: "owner", repo: "repo" }, runId: 400, runAttempt: 1, eventName: "issue_comment", payload: { action, issue: { id: issueId, number: 1 }, comment: { id, body, user: { login, type } } } };
}

const PERMISSIONS = { maintainer: { permission: "write", role_name: "write" }, reader: { permission: "read", role_name: "read" } };

/** @param {string} text */
function ledger(text) {
  return text
    .trim()
    .split("\n")
    .map(line => JSON.parse(line));
}

async function run(log, context = commentEvent()) {
  const queue = fakeQueueGitHub(ledgerText(log));
  const reactions = [];
  queue.githubClient.rest.repos.getCollaboratorPermissionLevel = vi.fn(async ({ username }) => {
    if (!PERMISSIONS[username]) throw Object.assign(new Error("Not Found"), { status: 404 });
    return { data: PERMISSIONS[username] };
  });
  queue.githubClient.rest.reactions = { createForIssueComment: async ({ comment_id, content }) => reactions.push({ comment_id, content }) };
  const result = await main({ githubClient: queue.githubClient, context, core: { info() {}, warning() {} } });
  return { result, reactions, queue, state: replayTransactions(ledger(queue.contents())) };
}

describe("steer_work_queue_issue", () => {
  it("records a writer's comment as steering and reacts with eyes", async () => {
    const { result, reactions, state } = await run(linkedLog());
    expect(result).toEqual({ status: "steered", committed: true });
    expect(state.works.get(work("a").work_id).steering).toEqual([{ comment_id: "31", message: "Only touch Go files" }]);
    expect(reactions).toEqual([{ comment_id: 31, content: "eyes" }]);
  });

  it("does not commit a replayed comment twice", async () => {
    const first = await run(linkedLog());
    const again = await run(ledger(first.queue.contents()));
    expect(again.result.status).toBe("steered");
    expect(again.queue.state.writes).toBe(0);
    expect(again.state.works.get(work("a").work_id).steering).toHaveLength(1);
  });

  it("ignores readers, unknown accounts and bots without writing or reacting", async () => {
    for (const [context, status] of [
      [commentEvent({ login: "reader" }), "unauthorized"],
      [commentEvent({ login: "stranger" }), "unauthorized"],
      [commentEvent({ type: "Bot" }), "ignored"],
      [commentEvent({ body: "  \r\n " }), "ignored"],
      [commentEvent({ action: "edited" }), "ignored"],
      [commentEvent({ issueId: 999 }), "unbound"],
    ]) {
      const { result, reactions, queue } = await run(linkedLog(), /** @type {any} */ context);
      expect(result).toEqual({ status });
      expect(reactions).toEqual([]);
      expect(queue.state.writes).toBe(0);
    }
  });

  it("rejects oversized messages and terminal Work with a confused reaction", async () => {
    const oversized = await run(linkedLog(), commentEvent({ body: "x".repeat(1100) }));
    expect(oversized.result).toEqual({ status: "rejected" });
    expect(oversized.reactions).toEqual([{ comment_id: 31, content: "confused" }]);
    expect(oversized.queue.state.writes).toBe(0);

    const cancellation = { kind: "WorkCancellation", work_id: work("a").work_id, reason: "operator" };
    const cancelled = commit(linkedLog(), { role: "administrator", repository: "owner/repo" }, "cancel_work", { work_ids: [work("a").work_id], reason: "operator" }, [cancellation]);
    const terminal = await run(cancelled);
    expect(terminal.result).toEqual({ status: "rejected" });
    expect(terminal.reactions).toEqual([{ comment_id: 31, content: "confused" }]);
    expect(terminal.queue.state.writes).toBe(0);
  });
});
