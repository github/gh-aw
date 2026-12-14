// @ts-check
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

const { releaseOperations } = require("./work_queue_binding.cjs");
const { digest, queueError } = require("./work_queue_codec.cjs");
const { queueLedgerClient } = require("./work_queue_git_transport.cjs");
const { dependencyStatus, gateKey, nodeId, validateWork } = require("./work_queue_graph.cjs");
const { LEDGER_BYTES, OPERATIONS_PER_COMMIT } = require("./work_queue_limits.cjs");
const { validateActor, workerWorkflow } = require("./work_queue_policy.cjs");
const { renderPool } = require("./work_queue_render.cjs");
const { PROTOCOL_VERSION, RELEASE_REASONS, WORK_CANCELLATION_REASONS, newState, openClaim, projectStats, replayTransactionLog, serializeProjection } = require("./work_queue_replay.cjs");
const { fifoCompare, planDispatch } = require("./work_queue_scheduler.cjs");
const { WORK_QUEUE_BRANCH, WORK_QUEUE_LOG_PATH, publishWorkQueueCheckpoint, publishWorkQueueRequest, readWorkQueueLog, validateBranch } = require("./work_queue_store.cjs");

/**
 * @typedef {import("./work_queue_policy.cjs").QueueActor} QueueActor
 * @typedef {import("./work_queue_replay.cjs").QueueState} QueueState
 * @typedef {{default: number, pools: Record<string, number>}} MaxAttemptsConfig
 * @typedef {{committed: boolean, recovered: boolean, head: string | null, request_id: string, commit_id: string | null, operations: number}} QueuePublication
 */

/**
 * Quote a string as ASCII JSON, escaping all code units >= 0x7f as \uXXXX.
 * @param {string} value
 * @returns {string}
 */
function quoteASCII(value) {
  return JSON.stringify(value).replace(/[\u007f-\uffff]/g, ch => `\\u${ch.charCodeAt(0).toString(16).padStart(4, "0")}`);
}

/**
 * Strip a leading "<code>: " prefix from a queue error message.
 * @param {unknown} error
 * @returns {string}
 */
function stripErrorCode(error) {
  const message = error instanceof Error ? error.message : String(error);
  const code = error && typeof error === "object" && "code" in error && typeof error.code === "string" ? error.code : null;
  if (code && message.startsWith(`${code}: `)) return message.slice(code.length + 2);
  return message;
}

class WorkQueue {
  /**
   * @param {{githubClient: any, repository: string, branch?: string}} options
   */
  constructor({ githubClient, repository, branch = WORK_QUEUE_BRANCH }) {
    if (typeof repository !== "string") throw queueError("repository_scope_invalid", "repo must be owner/repo");
    const parts = repository.split("/");
    if (parts.length !== 2 || !parts[0] || !parts[1]) throw queueError("repository_scope_invalid", "repo must be owner/repo");
    this.githubClient = githubClient;
    this.owner = parts[0];
    this.repo = parts[1];
    this.branch = branch;
  }

  /**
   * @param {{repository: string, branch?: string, token: string, identity?: {name: string, email: string}}} options
   * @returns {WorkQueue}
   */
  static withToken({ repository, branch = WORK_QUEUE_BRANCH, token, identity = undefined }) {
    if (typeof token !== "string" || token === "") throw queueError("repository_unavailable", "queue Git transport requires a repository token");
    validateBranch(branch);
    const githubClient = { auth: async () => ({ type: "token", token }) };
    const queue = new WorkQueue({ githubClient, repository, branch });
    queueLedgerClient(githubClient, queue.owner, queue.repo, queue.branch, { identity });
    return queue;
  }

  #target() {
    return { githubClient: this.githubClient, owner: this.owner, repo: this.repo, branch: this.branch };
  }

  /**
   * @param {QueueActor} actor
   * @param {string} kind
   * @param {Record<string, any>} parameters
   * @param {(state: QueueState, request: {id: string, kind: string, parameters: any}) => Array<any> | Promise<Array<any>>} operationsFor
   * @returns {Promise<QueuePublication>}
   */
  async #publish(actor, kind, parameters, operationsFor) {
    const result = await publishWorkQueueRequest({
      ...this.#target(),
      actor,
      request: { kind, parameters },
      operationsFor,
    });
    return {
      committed: result.committed,
      recovered: result.recovered,
      head: result.sha,
      request_id: result.request.id,
      commit_id: result.commit?.id ?? null,
      operations: result.commit?.operations.length ?? 0,
    };
  }

  /**
   * @returns {Promise<{head: string | null, state: QueueState}>}
   */
  async read() {
    const log = await readWorkQueueLog(this.#target());
    if (!log.state.repository) log.state.repository = `${this.owner}/${this.repo}`;
    return { head: log.sha, state: log.state };
  }

  /**
   * @param {QueueActor} actor
   * @param {Array<Record<string, any>>} works
   * @returns {Promise<QueuePublication & {work_ids: string[]}>}
   */
  async submit(actor, works) {
    if (!Array.isArray(works) || works.length === 0 || works.length > OPERATIONS_PER_COMMIT) {
      throw queueError("graph_invalid", "expected a JSON array of 1..256 complete Work operations");
    }
    for (const work of works) validateWork(work);
    const work_ids = works.map(work => work.work_id);
    const publication = await this.#publish(actor, "submit", { work_ids }, state => works.filter(work => !state.works.has(work.work_id)));
    return { ...publication, work_ids };
  }

  /**
   * @param {{payload: unknown, graph_id?: string | null, node_key: string, pool: string, priority: number, worker_profile: string}} options
   * @returns {Record<string, any>}
   */
  static newWork({ payload, graph_id = undefined, node_key, pool, priority, worker_profile }) {
    const graphId = graph_id ?? digest(payload);
    const work = {
      kind: "Work",
      work_id: nodeId(graphId, node_key),
      graph_id: graphId,
      node_key,
      pool,
      priority,
      worker_profile,
      payload,
      depends_on: [],
    };
    validateWork(work);
    return work;
  }

  /**
   * @param {QueueActor} actor
   * @param {string[]} workIds
   * @param {string} reason
   * @param {{availableOnly?: boolean}} [options]
   * @returns {Promise<QueuePublication>}
   */
  async cancelWork(actor, workIds, reason, { availableOnly = false } = {}) {
    return this.#publish(actor, "cancel_work", { work_ids: workIds, reason }, state => {
      const operations = [];
      for (const id of workIds) {
        const work = state.works.get(id);
        if (availableOnly) {
          if (!work || work.state !== "available") continue;
        } else {
          if (!work) throw queueError("work_missing", `unknown Work ${quoteASCII(id)}`);
          if (work.state === "cancelled" && work.cancellation_reason === reason) continue;
          if (work.state === "claimed") {
            const claim = state.claims.get(work.claim_id);
            const dispatchId = claim ? claim.dispatch_id : "";
            throw queueError("ownership_conflict", `Work ${id} is claimed; release dispatch ${dispatchId} first`);
          }
          if (work.state !== "available") throw queueError("work_terminal", `Work ${id} is ${work.state}`);
        }
        operations.push({ kind: "WorkCancellation", work_id: id, reason });
      }
      return operations;
    });
  }

  /**
   * @param {QueueActor} actor
   * @param {string} dispatchId
   * @param {string} reason
   * @param {MaxAttemptsConfig} maxAttempts
   * @returns {Promise<QueuePublication>}
   */
  async release(actor, dispatchId, reason, maxAttempts) {
    return this.#publish(actor, "release", { dispatch_id: dispatchId, reason }, state => {
      const dispatch = state.dispatches.get(dispatchId);
      if (!dispatch) throw queueError("dispatch_missing", `unknown dispatch ${quoteASCII(dispatchId)}`);
      const claim = openClaim(state, dispatch);
      if (!claim) return [];
      const work = state.works.get(claim.work_id);
      const pools = maxAttempts?.pools;
      const limit = pools && Object.hasOwn(pools, work.pool) ? pools[work.pool] : maxAttempts.default;
      /** @type {any} */
      const policy = { pools: { [work.pool]: { max_attempts: limit } } };
      return releaseOperations(state, dispatchId, reason, policy);
    });
  }

  /**
   * @param {QueueActor} actor
   * @param {number} [minimumLines]
   * @returns {Promise<{checkpointed: boolean, head: string | null, lines: number, tip: string}>}
   */
  async checkpoint(actor, minimumLines = 0) {
    validateActor(actor);
    if (actor.repository.toLowerCase() !== `${this.owner}/${this.repo}`.toLowerCase()) {
      throw queueError("actor_unauthorized", "actor belongs to another repository");
    }
    const result = await publishWorkQueueCheckpoint({ ...this.#target(), actor, minimumLines });
    return {
      checkpointed: result.checkpointed,
      head: result.sha,
      lines: result.lines,
      tip: result.tip,
    };
  }

  /**
   * @param {string} contents
   * @returns {QueueState}
   */
  static replayLog(contents) {
    return replayTransactionLog(contents);
  }

  /**
   * @param {string} text
   * @returns {{envelope: Record<string, any>, state: QueueState}}
   */
  static replaySnapshot(text) {
    const { parseSnapshotEnvelope } = require("./work_queue_mcp_server.cjs");
    let parsed;
    try {
      parsed = parseSnapshotEnvelope(text);
      validateActor(parsed.origin);
      if (parsed.origin.role !== parsed.role) throw new Error("snapshot origin role does not match snapshot role");
    } catch (error) {
      throw queueError("snapshot_invalid", stripErrorCode(error));
    }
    let state;
    if (parsed.transactionLog === "") {
      state = newState();
      state.repository = String(parsed.origin.repository);
    } else {
      state = replayTransactionLog(parsed.transactionLog);
    }
    const { transactionLog: _transactionLog, ...envelope } = parsed;
    return { envelope, state };
  }

  /**
   * @param {QueueState} state
   */
  static describe(state) {
    const dispatch_order = [...state.dispatches.keys()];
    /** @type {Map<string, {ready: boolean, reason: string}>} */
    const dependenciesMap = new Map();
    /** @type {Map<string, Array<Record<string, any>>>} */
    const eligibleWorksByPool = new Map();
    /** @type {Map<string, string[]>} */
    const gatesMap = new Map();

    for (const work of state.works.values()) {
      if (!eligibleWorksByPool.has(work.pool)) eligibleWorksByPool.set(work.pool, []);
      if (work.state === "available") {
        const status = dependencyStatus(state, work);
        dependenciesMap.set(work.work_id, { ready: status.ready, reason: status.reason });
        if (status.ready) eligibleWorksByPool.get(work.pool)?.push(work);
      }
      if (work.depends_on.some(edge => edge.kind !== "work")) {
        gatesMap.set(
          work.work_id,
          work.depends_on.map(edge => (edge.kind === "work" ? "" : (state.observations.get(gateKey(edge.resource, edge.condition))?.state ?? "unobserved")))
        );
      }
    }

    /** @type {Map<string, string[]>} */
    const eligibleMap = new Map();
    for (const [pool, works] of eligibleWorksByPool) {
      works.sort((a, b) => a.priority - b.priority || fifoCompare(a, b));
      eligibleMap.set(
        pool,
        works.map(work => work.work_id)
      );
    }

    return {
      projection: serializeProjection(state),
      stats: projectStats(state).stats,
      view: {
        dispatch_order,
        dependencies: Object.fromEntries(dependenciesMap),
        eligible: Object.fromEntries(eligibleMap),
        gates: Object.fromEntries(gatesMap),
      },
    };
  }

  /**
   * @param {QueueState} state
   * @param {string} pool
   * @returns {string}
   */
  static renderPool(state, pool) {
    return renderPool(state, pool);
  }

  /**
   * @param {QueueState} state
   * @param {{pool: string, max_claims: number, max_dispatches: number, concurrency: number}} options
   * @returns {{reason: string, work_ids: string[], dispatches: string[]}}
   */
  static predictDispatch(state, { pool, max_claims, max_dispatches, concurrency }) {
    /** @type {Map<string, {workflow: string}>} */
    const profilesMap = new Map();
    for (const work of state.works.values()) {
      if (work.pool === pool) {
        profilesMap.set(work.worker_profile, { workflow: workerWorkflow(work.worker_profile) });
      }
    }
    const decision = planDispatch(state, { pool, max_claims, max_dispatches, concurrency, profiles: Object.fromEntries(profilesMap) }, "request:artifact_prediction");
    return {
      reason: decision.reason,
      work_ids: decision.operations.map(op => op.work_id),
      dispatches: decision.dispatches,
    };
  }

  /**
   * @param {string} filePath
   * @returns {Array<{version: number, claim_handle: string, outcome: "completed" | "failed"}>}
   */
  static readFinishIntents(filePath) {
    const { INTENT_VERSION, readFinishIntents } = require("./work_queue_intents.cjs");
    return [...readFinishIntents(filePath)].map(([claim_handle, outcome]) => ({ version: INTENT_VERSION, claim_handle, outcome }));
  }

  static constants() {
    return {
      version: PROTOCOL_VERSION,
      default_branch: WORK_QUEUE_BRANCH,
      file_name: WORK_QUEUE_LOG_PATH,
      operations_per_commit: OPERATIONS_PER_COMMIT,
      ledger_bytes: LEDGER_BYTES,
      work_cancellation_reasons: [...WORK_CANCELLATION_REASONS],
      release_reasons: [...RELEASE_REASONS],
    };
  }
}

module.exports = { WorkQueue };
