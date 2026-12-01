// @ts-check
"use strict";

/**
 * Program-facing work-queue SDK: `import { WorkQueue } from "gh-aw/workqueue"`.
 *
 * Wraps the work-queue MCP tools behind one object. Every call runs the mounted
 * `work-queue` CLI, so the workflow needs `tools.work-queue` and the program holds no
 * queue credentials. Calls stage intents against the activation snapshot; the trusted
 * safe_outputs job commits them after the program exits. Staged is not committed,
 * launched or completed.
 */

const { execFileSync } = require("node:child_process");
const { getSetupTimeoutMs } = require("./child_process_timeouts.cjs");

const WORK_QUEUE_CLI_TIMEOUT_MS = getSetupTimeoutMs("workQueueCli");

/**
 * @typedef {Record<string, unknown>} Task A Work payload: the JSON object a worker receives as `claim().work`.
 * @typedef {{graph_id: string, node_key: string, pool?: string, worker_profile?: string, payload: Task} & Record<string, unknown>} WorkNode
 * @typedef {{claim_handle: string, claim_id: string, work_id: string, work: Task, result_refs: unknown[], continuation?: Record<string, unknown>}} Claim
 * @typedef {(tool: string, args: object) => any} CallTool
 * @typedef {{pool?: string, worker?: string, graph?: string, call?: CallTool}} WorkQueueOptions
 */

// Node keys count up across every WorkQueue in the process, so two instances never collide in one graph.
let sequence = 0;

/**
 * Run one work-queue tool through the mounted CLI and decode its JSON result. The CLI prints
 * the tool result on stdout and exits non-zero on any transport or tool error, reason on stderr.
 * @type {CallTool}
 */
function callWorkQueue(tool, args) {
  let stdout;
  try {
    stdout = execFileSync("work-queue", [tool, JSON.stringify(args)], { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"], timeout: WORK_QUEUE_CLI_TIMEOUT_MS });
  } catch (error) {
    /** @type {{code?: string, status?: number | null}} */
    const failure = error ?? {};
    if (failure.code === "ENOENT") throw new Error("work-queue CLI is not on PATH; enable tools.work-queue in the workflow", { cause: error });
    throw new Error(`work-queue ${tool} failed (${failure.code ?? `exit ${failure.status}`})`, { cause: error });
  }
  try {
    return JSON.parse(stdout);
  } catch (error) {
    throw new Error(`work-queue ${tool} returned malformed output`, { cause: error });
  }
}

/** @param {any} ack @param {string} tool */
function requireStaged(ack, tool) {
  if (ack?.status !== "staged") throw new Error(`${tool} was not staged`);
}

class WorkQueue {
  /** @param {WorkQueueOptions} [options] `pool` and `worker` (a worker workflow ID) route submitted Work; `graph` defaults to this run. */
  constructor({ pool, worker, graph, call = callWorkQueue } = {}) {
    this.pool = pool;
    this.worker = worker;
    this.graph = graph;
    this.call = call;
  }

  /**
   * The activation snapshot of this queue's pool. Without a pool, a worker reads its assigned Work's pool.
   * @param {{work?: string, limit?: number, offset?: number, sort?: object[]}} [query]
   */
  read(query = {}) {
    return this.call("work_queue_read", { ...(this.pool === undefined ? {} : { pool: this.pool }), ...query });
  }

  /**
   * Stage one Work whose payload is `task`. `node` overrides any work_queue_submit node field
   * (node_key, priority, depends_on, fairness_key, …).
   * @param {Task} task
   * @param {Partial<WorkNode>} [node]
   * @returns {WorkNode} the staged node
   */
  submit(task, node = {}) {
    const graph = node.graph_id ?? this.graph ?? (process.env.GITHUB_RUN_ID ? `run:${process.env.GITHUB_RUN_ID}` : undefined);
    if (graph === undefined) throw new Error("WorkQueue needs a graph: pass { graph } or run in GitHub Actions (GITHUB_RUN_ID)");
    /** @type {WorkNode} */
    const staged = {
      graph_id: graph,
      node_key: String(++sequence),
      ...(this.pool === undefined ? {} : { pool: this.pool }),
      ...(this.worker === undefined ? {} : { worker_profile: this.worker }),
      ...node,
      payload: task,
    };
    requireStaged(this.call("work_queue_submit", { nodes: [staged] }), "work_queue_submit");
    return staged;
  }

  /**
   * Stage a request to launch workers for up to `count` of this pool's next eligible Work
   * (priority, then FIFO). It names no Work.
   * @param {number} [count]
   */
  dispatchNext(count = 1) {
    requireStaged(this.call("work_queue_dispatch_next", { pool: this.pool ?? "default", max_claims: count, max_dispatches: count }), "work_queue_dispatch_next");
  }

  /**
   * Stage `task` and one worker launch. The launched worker takes the pool's next eligible
   * Work, which is `task` unless the pool holds older Work.
   * @param {Task} task
   * @param {Partial<WorkNode>} [node]
   * @returns {WorkNode}
   */
  dispatch(task, node = {}) {
    const staged = this.submit(task, node);
    this.dispatchNext();
    return staged;
  }

  /**
   * The Claim assigned to this worker run.
   * @returns {Claim}
   */
  claim() {
    const claims = this.read({ limit: 1 }).assignment?.claims;
    if (!Array.isArray(claims) || claims.length !== 1) throw new Error("WorkQueue.claim: this run has no assigned Claim; the workflow needs tools.work-queue.worker");
    return claims[0];
  }

  /**
   * Stage the assigned Claim's outcome. A Claim without a staged outcome counts as failed.
   * @param {"completed" | "failed"} [outcome]
   */
  finish(outcome = "completed") {
    const ack = this.call("work_queue_claim_finish", { outcome });
    if (ack?.status !== "staged" || ack.outcome !== outcome) throw new Error("work_queue_claim_finish was not staged");
  }
}

module.exports = { WorkQueue };
