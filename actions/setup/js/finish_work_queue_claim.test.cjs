// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "fs";
import os from "os";
import path from "path";
import { authorizeWorkerClaim, failureNote, finishOperations, main, readClaimEffects } from "./finish_work_queue_claim.cjs";
import { canonicalBytes } from "./work_queue_codec.cjs";
import { replayTransactions } from "./work_queue_replay.cjs";
import { continuationChild } from "./work_queue_graph.cjs";
import { messageDigest } from "./request_continuation_routes.cjs";
import { readWorkQueueLog } from "./work_queue_store.cjs";
import { workerContext, workerPolicy, workerQueue } from "./work_queue_worker.test_helpers.cjs";
import { ledgerText, release } from "./work_queue_test_helpers.cjs";

const directories = [];

function tempFile(name) {
  const directory = fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), "gh-aw-queue-finish-"));
  directories.push(directory);
  return path.join(directory, name);
}

function core() {
  return { info: vi.fn(), warning: vi.fn(), setOutput: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue(undefined) } };
}

function setup(queueOptions = {}) {
  const queue = workerQueue(queueOptions);
  vi.stubEnv("GITHUB_WORKFLOW_REF", queue.workflowRef);
  vi.stubEnv("GH_AW_WORK_QUEUE_FAILURE_NOTES", tempFile("failure-notes.jsonl"));
  const intents = tempFile("finish.jsonl");
  const effects = tempFile("effects.jsonl");
  const stage = (handle, outcome) => fs.appendFileSync(intents, `${JSON.stringify({ version: 6, claim_handle: handle, outcome })}\n`);
  return { queue, intents, effects, stage, core: core() };
}

async function ledger(queue) {
  return readWorkQueueLog({ githubClient: queue.githubClient, owner: "owner", repo: "repo" });
}

function lastCommit(current) {
  return current.transactions[current.transactions.length - 1];
}

beforeEach(() => {
  vi.stubEnv("GH_AW_PROMPTS_DIR", path.resolve(import.meta.dirname, "../md"));
  vi.stubEnv("GH_AW_SAFE_OUTPUTS_STAGED", "");
});

afterEach(() => {
  vi.unstubAllEnvs();
  for (const directory of directories.splice(0)) fs.rmSync(directory, { recursive: true, force: true });
});

describe("finish step", () => {
  it("publishes one Completion carrying the recorded effects for a completed intent", async () => {
    const { queue, intents, effects, stage, core: coreApi } = setup();
    stage("h1", "completed");
    fs.writeFileSync(effects, `${JSON.stringify({ claim_handle: "h1", kind: "add_comment", resource: { repository: "owner/repo", number: 7, id: "99" } })}\n`);
    const result = await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects });
    expect(result).toMatchObject({ dispatch_id: queue.dispatchId, outcome: "completed", committed: true });
    const current = await ledger(queue);
    const commit = lastCommit(current);
    expect(commit.request).toMatchObject({ kind: "finish", parameters: { dispatch_id: queue.dispatchId } });
    expect(commit.actor).toMatchObject({ role: "worker", run_id: "200", run_attempt: 1 });
    expect(commit.operations).toEqual([
      {
        kind: "Completion",
        work_id: queue.assignment.claims[0].work_id,
        claim_id: queue.assignment.claims[0].claim_id,
        dispatch_id: queue.dispatchId,
        claim_handle: "h1",
        effects: [{ kind: "add_comment", resource: { repository: "owner/repo", number: 7, id: "99" } }],
      },
    ]);
    expect(current.state.works.get(queue.assignment.claims[0].work_id).state).toBe("completed");
    expect(current.state.dispatches.get(queue.dispatchId).state).toBe("closed");
    expect(coreApi.setOutput).toHaveBeenCalledWith("work_queue_outcome", "completed");
  });

  it("cancels a Claim without a finish intent and returns its Work to the pool", async () => {
    const { queue, intents, effects, core: coreApi } = setup();
    await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects });
    const current = await ledger(queue);
    expect(lastCommit(current).operations).toEqual([{ kind: "ClaimCancellation", work_id: queue.assignment.claims[0].work_id, claim_id: queue.assignment.claims[0].claim_id, reason: "worker_failed" }]);
    expect(current.state.works.get(queue.assignment.claims[0].work_id)).toMatchObject({ state: "available", attempts: 1 });
    expect(coreApi.setOutput).toHaveBeenCalledWith("work_queue_outcome", "failed");
  });

  it("records the staged failure note on the ClaimCancellation", async () => {
    const { queue, intents, effects, core: coreApi } = setup();
    const failureNotesPath = tempFile("failure-notes.jsonl");
    fs.writeFileSync(failureNotesPath, '{"claim_handle":"h1","message":"Alert details were unavailable"}\n');
    await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects, failureNotesPath });
    const current = await ledger(queue);
    const claim = queue.assignment.claims[0];
    expect(lastCommit(current).operations).toEqual([{ kind: "ClaimCancellation", work_id: claim.work_id, claim_id: claim.claim_id, reason: "worker_failed", message: "Alert details were unavailable" }]);
    expect(current.state.claims.get(claim.claim_id).cancellation_message).toBe("Alert details were unavailable");
  });

  it.each([
    ["any line is invalid", '{"claim_handle":"h1","message":"First reason"}\nnot json\n{"claim_handle":"h1","message":"Second reason"}\n'],
    ["the file exceeds its size bound", `{"claim_handle":"h1","message":"First reason"}\n${" ".repeat(64 * 1024)}\n`],
  ])("records no reason when %s", async (_, content) => {
    const { queue, intents, effects, core: coreApi } = setup();
    const failureNotesPath = tempFile("failure-notes.jsonl");
    fs.writeFileSync(failureNotesPath, content);
    await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects, failureNotesPath });
    const claim = queue.assignment.claims[0];
    expect(lastCommit(await ledger(queue)).operations).toEqual([{ kind: "ClaimCancellation", work_id: claim.work_id, claim_id: claim.claim_id, reason: "worker_failed" }]);
    expect(coreApi.warning).toHaveBeenCalledWith(expect.stringContaining("failure notes are invalid"));
  });

  it("takes the last stated reason among a Claim's outputs, flattened and bounded", () => {
    expect(
      failureNote([
        { type: "noop", message: "first" },
        { type: "create_issue", title: "x" },
        { type: "report_incomplete", reason: "second\n  line" },
      ])
    ).toBe("second line");
    const long = failureNote([{ type: "noop", message: "x".repeat(5000) }]);
    expect(long?.endsWith("…")).toBe(true);
    expect(canonicalBytes(long)).toBeLessThanOrEqual(1024);
    expect(failureNote([])).toBeUndefined();
    expect(failureNote([{ type: "noop", message: "  " }])).toBeUndefined();
    // The last diagnostic item speaks for the attempt even without text; an earlier one never does.
    expect(
      failureNote([
        { type: "noop", message: "first" },
        { type: "report_missing_data", data_type: "alert" },
      ])
    ).toBeUndefined();
  });

  it("cancels the Work after a failed intent on its last attempt", async () => {
    const { queue, intents, effects, stage, core: coreApi } = setup();
    stage("h1", "failed");
    await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: workerPolicy({ maxAttempts: 1 }), finishIntentPath: intents, effectsPath: effects });
    const current = await ledger(queue);
    const claim = queue.assignment.claims[0];
    expect(lastCommit(current).operations).toEqual([
      { kind: "ClaimCancellation", work_id: claim.work_id, claim_id: claim.claim_id, reason: "worker_failed" },
      { kind: "WorkCancellation", work_id: claim.work_id, reason: "attempts_exhausted", claim_id: claim.claim_id },
    ]);
    expect(current.state.works.get(claim.work_id)).toMatchObject({ state: "cancelled", cancellation_reason: "attempts_exhausted" });
    expect(coreApi.setOutput).toHaveBeenCalledWith("work_queue_outcome", "failed");
  });

  it("drops effects above the Completion bound with a warning", async () => {
    const { queue, intents, effects, stage, core: coreApi } = setup();
    stage("h1", "completed");
    const line = `${JSON.stringify({ claim_handle: "h1", kind: "add_comment", resource: { repository: "owner/repo", body: "x".repeat(5000) } })}\n`;
    fs.writeFileSync(effects, line);
    await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects });
    expect(lastCommit(await ledger(queue)).operations[0]).toMatchObject({ kind: "Completion", effects: [] });
    expect(coreApi.warning).toHaveBeenCalledWith(expect.stringContaining("exceed 4096 bytes"));
  });

  it("drops optional Claim cleanup metadata before discarding valid completion receipts", async () => {
    const { queue, intents, effects, stage, core: coreApi } = setup();
    stage("h1", "completed");
    const receipts = Array.from({ length: 40 }, (_, index) => ({
      claim_handle: "h1",
      kind: "add_comment",
      resource: {
        repository: "owner/repo",
        number: index + 1,
        id: String(index + 1),
        claim_ref: `refs/heads/memory/claims/${String(index).padStart(64, "a")}`,
        claim_ref_prefix: "memory",
      },
    }));
    const effectEntries = receipts.map(({ claim_handle: _handle, ...effect }) => effect);
    const withoutMetadata = effectEntries.map(({ resource, ...effect }) => {
      const { claim_ref: _claimRef, claim_ref_prefix: _claimRefPrefix, ...kept } = resource;
      return { ...effect, resource: kept };
    });
    expect(canonicalBytes(effectEntries)).toBeGreaterThan(4096);
    expect(canonicalBytes(withoutMetadata)).toBeLessThanOrEqual(4096);
    fs.writeFileSync(effects, receipts.map(receipt => JSON.stringify(receipt)).join("\n") + "\n");

    await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects });

    const completion = lastCommit(await ledger(queue)).operations[0];
    expect(completion.effects).toEqual(withoutMetadata);
    expect(coreApi.warning).toHaveBeenCalledWith(expect.stringContaining("optional Claim branch cleanup metadata"));
  });

  it("commits nothing when maintenance already released the Dispatch", async () => {
    const { queue, intents, effects, stage, core: coreApi } = setup();
    queue.fake.install(ledgerText(release(queue.log, queue.dispatchId, "run_missing")));
    stage("h1", "completed");
    const result = await main({ githubClient: queue.githubClient, context: queue.context, core: coreApi, policy: queue.policy, finishIntentPath: intents, effectsPath: effects });
    expect(result).toMatchObject({ outcome: "failed", committed: false });
    expect(lastCommit(await ledger(queue)).request.kind).toBe("release");
  });

  it("skips runs without an assignment", async () => {
    const coreApi = core();
    expect(await main({ githubClient: {}, context: { repo: { owner: "owner", repo: "repo" }, payload: {} }, core: coreApi })).toBeNull();
    expect(coreApi.setOutput).not.toHaveBeenCalled();
  });

  it("groups effects-file lines by Claim handle", () => {
    const file = tempFile("effects.jsonl");
    fs.writeFileSync(file, ['{"claim_handle":"h1","kind":"create_issue","resource":{"repository":"owner/repo","number":1}}', "", '{"claim_handle":"h2","kind":"add_comment","resource":{"repository":"owner/repo"}}'].join("\n"));
    expect(Object.fromEntries(readClaimEffects(file))).toEqual({
      h1: [{ kind: "create_issue", resource: { repository: "owner/repo", number: 1 } }],
      h2: [{ kind: "add_comment", resource: { repository: "owner/repo" } }],
    });
    expect(readClaimEffects(tempFile("missing.jsonl")).size).toBe(0);
  });
});

describe("finishOperations with routed continuations", () => {
  const message = "Audit page 2";
  function plan(queue, { status = "ready", route = "workqueue", maxDepth = 1, outcome = "completed", entry = undefined, requested = true, policy = queue.policy } = {}) {
    const state = replayTransactions(queue.log);
    const claim = queue.assignment.claims[0];
    const receipt = { claim_handle: "h1", claim_id: claim.claim_id, message_sha256: messageDigest(message), status };
    const continuations = { config: { route, maxDepth }, entry: !requested ? undefined : entry === undefined ? { message, message_sha256: receipt.message_sha256, index: 0, receipt } : entry };
    return { state, claim, operations: () => finishOperations(state, queue.dispatchId, new Map([["h1", outcome]]), new Map(), policy, continuations) };
  }

  it("places the successor immediately after its parent's Completion", () => {
    const queue = workerQueue();
    const { state, claim, operations } = plan(queue);
    const parent = state.works.get(claim.work_id);
    expect(operations()).toEqual([
      { kind: "Completion", work_id: claim.work_id, claim_id: claim.claim_id, dispatch_id: queue.dispatchId, claim_handle: "h1", effects: [] },
      continuationChild(parent, { route: "workqueue", message, remaining: 0 }, undefined),
    ]);
  });

  it("derives the remaining budget from the ledger and rejects a disagreeing receipt", () => {
    const queue = workerQueue();
    expect(plan(queue, { status: "ready", maxDepth: 3 }).operations()[1].continuation.remaining).toBe(2);
    expect(() => plan(queue, { status: "depth_limit" }).operations()).toThrow(/depth status/);
  });

  it("never falls back to a bare Completion for a request without a receipt", () => {
    expect(() => plan(workerQueue(), { entry: null }).operations()).toThrow(/without an accepted receipt/);
  });

  it("completes without a successor when nothing was requested or the depth is exhausted", () => {
    expect(
      plan(workerQueue(), { requested: false })
        .operations()
        .map(operation => operation.kind)
    ).toEqual(["Completion"]);
    const queue = workerQueue();
    const { state, claim } = plan(queue);
    const parent = state.works.get(claim.work_id);
    parent.continuation = { route: "workqueue", message, remaining: 0 };
    const receipt = { claim_handle: "h1", claim_id: claim.claim_id, message_sha256: messageDigest(message), status: "depth_limit" };
    const operations = finishOperations(state, queue.dispatchId, new Map([["h1", "completed"]]), new Map(), queue.policy, {
      config: { route: "workqueue", maxDepth: 1 },
      entry: { message, message_sha256: receipt.message_sha256, index: 0, receipt },
    });
    expect(operations.map(operation => operation.kind)).toEqual(["Completion"]);
  });

  it("plans nothing for a settled Claim", () => {
    const queue = workerQueue();
    const { state, claim, operations } = plan(queue);
    state.claims.get(claim.claim_id).state = "completed";
    expect(operations()).toEqual([]);
  });

  it("emits only the cancellation for a failed finish", () => {
    const queue = workerQueue();
    expect(
      plan(queue, { outcome: "failed" })
        .operations()
        .map(operation => operation.kind)
    ).toEqual(["ClaimCancellation"]);
  });

  it("enforces pending_limit on the net transition", () => {
    expect(plan(workerQueue(), { policy: { ...workerPolicy(), pending_limit: 1 } }).operations()).toHaveLength(2);
    expect(plan(workerQueue({ count: 2 }), { policy: { ...workerPolicy(), pending_limit: 2 } }).operations()).toHaveLength(2);
    expect(() => plan(workerQueue({ count: 2 }), { policy: { ...workerPolicy(), pending_limit: 1 } }).operations()).toThrow(/pending_limit/);
  });
});

describe("authorizeWorkerClaim", () => {
  function authorize(queue, overrides = {}) {
    return authorizeWorkerClaim({ githubClient: queue.githubClient, context: queue.context, assignment: queue.assignment, claim_handle: "h1", policy: queue.policy, finishIntents: new Map([["h1", "completed"]]), ...overrides });
  }

  it("authorizes an open Claim bound to this run attempt with a completed intent", async () => {
    const { queue } = setup();
    await expect(authorize(queue, { resource: { repository: "owner/repo", number: "7" } })).resolves.toMatchObject({ claim_handle: "h1", authorized: true, state: "open", effect_scope: "owner/repo" });
  });

  it("suppresses outputs when the finish intent is missing or failed", async () => {
    const { queue } = setup();
    await expect(authorize(queue, { finishIntents: new Map() })).resolves.toMatchObject({ authorized: false, suppressed: true, state: "failed" });
    await expect(authorize(queue, { finishIntents: new Map([["h1", "failed"]]) })).resolves.toMatchObject({ authorized: false, suppressed: true, state: "failed" });
    await expect(authorize(queue, { finishIntents: new Map(), requireCompletion: false })).resolves.toMatchObject({ authorized: true });
  });

  it("suppresses outputs as failed when the finish intent file is invalid", async () => {
    const { queue, intents, stage, core: coreApi } = setup();
    stage("h1", "completed");
    stage("h1", "failed");
    await expect(authorize(queue, { finishIntents: undefined, finishIntentPath: intents, core: coreApi })).resolves.toMatchObject({ authorized: false, suppressed: true, state: "failed" });
    expect(coreApi.warning).toHaveBeenCalledWith(expect.stringContaining("work_queue_finish_intent_invalid"));
  });

  it("rejects another run attempt of the bound run", async () => {
    const { queue } = setup();
    await expect(authorize(queue, { context: workerContext(queue.dispatchId, "200", 2) })).resolves.toMatchObject({ authorized: false, state: "unbound" });
    await expect(authorize(queue, { context: workerContext(queue.dispatchId, "201", 1) })).resolves.toMatchObject({ authorized: false, state: "unbound" });
  });

  it("rejects an unbound Dispatch", async () => {
    const { queue } = setup({ bound: false });
    await expect(authorize(queue)).resolves.toMatchObject({ authorized: false, state: "unbound" });
  });

  it("rejects a foreign repository with E004", async () => {
    const { queue } = setup();
    await expect(authorize(queue, { resource: { repository: "other/repo" } })).rejects.toMatchObject({ code: "E004" });
    await expect(authorize(queue, { message: { type: "add_comment", claim_handle: "h1", repo: "other/repo" } })).rejects.toMatchObject({ code: "E004" });
    await expect(authorize(queue, { policy: workerPolicy({ effectScope: "other/repo" }), resource: { repository: "owner/repo" } })).rejects.toMatchObject({ code: "E004" });
  });

  it("rejects with E004 once the Dispatch's worker or pool leaves the live policy", async () => {
    const { queue } = setup();
    const before = queue.fake.contents();
    for (const policy of [
      { ...workerPolicy(), workers: ["other"] },
      { ...workerPolicy(), pools: { reports: workerPolicy().pools.default } },
    ]) {
      await expect(authorize(queue, { policy, resource: { repository: "owner/repo" } })).rejects.toMatchObject({ code: "E004" });
    }
    expect(queue.fake.contents()).toBe(before);
  });

  it("suppresses a Claim that is no longer open", async () => {
    const { queue } = setup();
    queue.fake.install(ledgerText(release(queue.log, queue.dispatchId, "run_missing")));
    await expect(authorize(queue)).resolves.toMatchObject({ authorized: false, suppressed: true, state: "cancelled" });
  });
});
