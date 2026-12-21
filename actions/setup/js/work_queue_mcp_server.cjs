// @ts-check
"use strict";

// The agent-facing work queue MCP server: a bounded read view of the immutable
// activation snapshot and staging of control and finish intents, by role.
// Run as `node work_queue_mcp_server.cjs`; no network, no git.

const path = require("node:path");
const { decodeStrict, marshalJSON, plainError, utf8Compare } = require("./work_queue_codec.cjs");
const { closed, has, identity, integer } = require("./work_queue_validate.cjs");
const { ENUMS, LIMITS, fields } = require("./work_queue_runtime_schema.cjs");
const { LIMITS: PROTOCOL_LIMITS } = require("./work_queue_schema.cjs");
const { eligibleWork, fifoCompare } = require("./work_queue_selection.cjs");
const { dependencyStatus } = require("./work_queue_graph.cjs");

/** @typedef {Record<string, any>} WireRecord */
/** @typedef {{envelope: WireRecord, projection: import("./work_queue_projection.cjs").Projection}} ActivationSnapshot */
/** @typedef {{env: Record<string, string | undefined>, intentPath?: string, finishIntentPath?: string, newIntentID: () => string}} ToolOptions */

const STARTUP_FAILURE = "Error starting work queue MCP server: current activation snapshot is unavailable or invalid";

// Input schemas are copied from mcp.go so the tool listing stays byte-stable.
const IDENTITY_SCHEMA = `{"type":"string","minLength":1,"maxLength":256}`;
const SORT_SCHEMA = `{"type":"array","minItems":1,"maxItems":4,"description":"Presentation only; sorting never changes the scheduler's priority-then-FIFO order.","items":{"type":"object","properties":{"key":{"enum":["id","position","priority"]},"direction":{"enum":["asc","desc"]}},"required":["key","direction"],"additionalProperties":false}}`;
const STAGED_NODE_SCHEMA =
  `{"type":"object","required":["payload"],"additionalProperties":false,"properties":{` +
  `"payload":{"type":"object"},` +
  `"graph_id":${IDENTITY_SCHEMA},"node_key":${IDENTITY_SCHEMA},"work_id":${IDENTITY_SCHEMA},` +
  `"pool":${IDENTITY_SCHEMA},"priority":{"type":"integer","minimum":1,"maximum":5},"worker_profile":${IDENTITY_SCHEMA},` +
  `"depends_on":{"type":"array","maxItems":${PROTOCOL_LIMITS.predecessors},"items":{"type":"object"}},` +
  `"blocked_by":{"type":"array","maxItems":${PROTOCOL_LIMITS.predecessors},"items":${IDENTITY_SCHEMA}},` +
  `"subject":{"type":"object"},"tracker":{"type":"object"},"replacement_of":{"type":"object"}}}`;

const intents = () => require("./work_queue_intents.cjs");

/** Presentation sort terms of a read, or [] when absent. @param {unknown} value @param {boolean} present @returns {WireRecord[]} */
function validateReadSort(value, present) {
  if (!present) {
    return [];
  }
  if (!Array.isArray(value) || value.length < 1 || value.length > LIMITS.mcpSortTerms) {
    throw plainError("sort must contain one to four presentation operators");
  }
  return value.map(term => {
    const record = closed(term, ["key", "direction"], [], "sort operator", "ledger_invalid");
    if (!ENUMS.ReadSortKey.includes(record.key) || !ENUMS.ReadSortDirection.includes(record.direction)) {
      throw plainError("sort must use supported presentation keys and directions");
    }
    return record;
  });
}

/** @param {WireRecord} left @param {WireRecord} right @param {string} key */
function compareReadKey(left, right, key) {
  if (key === "id") {
    return utf8Compare(left.work_id, right.work_id);
  }
  if (key === "priority") {
    return left.priority - right.priority;
  }
  return left.position.commit * 1024 + left.position.operation - (right.position.commit * 1024 + right.position.operation);
}

/** The worker's assignment as read shows it, continuation and steering text sanitized again. @param {WireRecord | null} worker @returns {WireRecord | null} */
function assignmentView(worker) {
  if (!worker) {
    return null;
  }
  const { sanitizeContinuationMessage } = require("./request_continuation_routes.cjs");
  const claims = (Array.isArray(worker.claims) ? worker.claims : []).map((/** @type {WireRecord} */ member) => {
    /** @type {WireRecord} */
    const claim = { claim_handle: member.handle, claim_id: member.claim_id, work_id: member.work_id, work: member.work, result_refs: member.result_refs };
    if (member.continuation && typeof member.continuation === "object" && !Array.isArray(member.continuation)) {
      claim.continuation = { ...member.continuation, message: sanitizeContinuationMessage(String(member.continuation.message)) };
    }
    if (Array.isArray(member.steering)) {
      claim.steering = member.steering.map((/** @type {WireRecord} */ entry) => `steer: ${sanitizeContinuationMessage(String(entry?.message))}`);
    }
    return claim;
  });
  return { dispatch_id: worker.dispatch_id, claims };
}

/** The assignment's first Claim member. @param {WireRecord} assignment */
function firstMember(assignment) {
  return require("./work_queue_claim.cjs").assignmentMember(assignment);
}

/** The bounded read-only view of one pool; a worker's pool defaults to its assigned Work's. @param {ActivationSnapshot} snapshot @param {WireRecord} args */
function readWorkQueueState(snapshot, args) {
  const shape = fields("ReadInput");
  closed(args, shape.required, shape.optional, "work_queue_read", "ledger_invalid");
  const hasWork = has(args, "work");
  if (hasWork) {
    identity(args.work, "Work ID");
  }
  const limit = integer(args.limit ?? LIMITS.mcpReadDefault, 1, LIMITS.mcpRead, "read limit");
  const offset = integer(args.offset ?? 0, 0, LIMITS.mcpReadOffset, "read offset");
  const sortTerms = validateReadSort(args.sort, has(args, "sort"));
  const state = snapshot.projection;
  const { envelope } = snapshot;
  const assignment = assignmentView(envelope.worker);
  let pool = args.pool;
  if (pool == null) {
    pool = (assignment && state.works[String(firstMember(assignment)?.work_id)]?.pool) || "default";
  }
  const poolName = identity(pool, "pool");
  const visibleIDs = envelope.visible_work_ids;
  /** @param {WireRecord} work */
  const visible = work => visibleIDs === undefined || visibleIDs.includes(work.work_id);
  const works = Object.values(state.works)
    .filter(work => work.pool === poolName && visible(work) && (!hasWork || args.work === work.work_id))
    .sort((left, right) => {
      for (const term of sortTerms) {
        const difference = compareReadKey(left, right, term.key);
        if (difference !== 0) {
          return term.direction === "asc" ? difference : -difference;
        }
      }
      return fifoCompare(left.position, right.position);
    });
  const next = eligibleWork(state, poolName).find(visible);
  /** @type {Record<string, number>} */
  const counts = {};
  const selected = new Set();
  for (const work of works) {
    counts[work.state] = (counts[work.state] ?? 0) + 1;
    selected.add(work.work_id);
  }
  /** @type {Record<string, number>} */
  const claimCounts = {};
  for (const claim of Object.values(state.claims)) {
    if (selected.has(claim.work_id)) {
      claimCounts[claim.state] = (claimCounts[claim.state] ?? 0) + 1;
    }
  }
  const open = Object.values(state.dispatches).filter(dispatch => dispatch.pool === poolName && dispatch.state !== "closed");
  /** @type {WireRecord} */
  const view = {
    view: "activation_snapshot",
    snapshot_sha: envelope.sha ?? null,
    queue_tip: state.tip,
    pool: poolName,
    prediction: { work_id: next ? next.work_id : null, authoritative: false },
    counts,
    claim_counts: claimCounts,
    open_dispatches: { total: open.length, unbound: open.filter(dispatch => dispatch.state !== "bound").length },
    total: works.length,
    offset,
  };
  if (assignment) {
    view.assignment = assignment;
  }
  if (hasWork) {
    view.work = { id: args.work, state: works.length > 0 ? works[0].state : "absent" };
  }
  view.next_offset = offset + limit < works.length ? offset + limit : null;
  view.works = works.slice(offset, offset + limit).map(work => {
    /** @type {WireRecord} */
    const entry = {
      id: work.work_id,
      graph_id: work.graph_id,
      node_key: work.node_key,
      state: work.state,
      pool: work.pool,
      priority: work.priority,
      worker_profile: work.worker_profile,
      attempts: work.attempts,
      position: work.position,
      claim_id: work.claim_id || null,
    };
    if (work.state === "available") {
      entry.readiness = dependencyStatus(state, work).reason;
    }
    if (work.cancellation_reason) {
      entry.cancellation_reason = work.cancellation_reason;
    }
    return entry;
  });
  return view;
}

/** The worker's own Claim handle; a supplied handle must equal it. @param {ActivationSnapshot} snapshot @param {WireRecord} args @returns {{handle: string, hasHandle: boolean}} */
function assignedHandle(snapshot, args) {
  const supplied = has(args, "claim_handle");
  const worker = snapshot.envelope.worker;
  if (!worker) {
    if (supplied) {
      throw plainError("work_queue_claim_scope_invalid");
    }
    return { handle: "", hasHandle: false };
  }
  const assigned = firstMember(worker)?.handle;
  const handle = typeof assigned === "string" ? assigned : "";
  if (supplied && args.claim_handle !== handle) {
    throw plainError("work_queue_claim_scope_invalid");
  }
  return { handle, hasHandle: true };
}

/** Stages one control intent; returns its identity. @param {ToolOptions} options @param {string} kind @param {WireRecord} parameters @param {{handle: string, hasHandle: boolean}} [claim] */
function stageControlIntent(options, kind, parameters, { handle, hasHandle } = { handle: "", hasHandle: false }) {
  const intentID = options.newIntentID();
  /** @type {WireRecord} */
  const intent = { version: 6, intent_id: intentID, kind, parameters };
  if (hasHandle) {
    intent.claim_handle = handle;
  }
  intents().stageIntent(options.intentPath || intents().controlIntentPath(options.env), intent);
  /** @type {WireRecord} */
  const result = { intent_id: intentID, status: "staged" };
  if (hasHandle) {
    result.claim_handle = handle;
  }
  return result;
}

/** @param {string} model @param {WireRecord} args */
function closedInput(model, args) {
  const shape = fields(model);
  return closed(args, shape.required, shape.optional, model, "ledger_invalid");
}

/**
 * One tool: name, description, input schema JSON, offering roles, handler.
 * @typedef {{name: string, description: string, schema: string, offered(role: string, env: ToolOptions["env"]): boolean, handler(snapshot: ActivationSnapshot, options: ToolOptions, args: WireRecord): unknown}} Tool
 */

/** @type {readonly Tool[]} */
const TOOLS = Object.freeze([
  {
    name: "work_queue_read",
    description:
      "Read a bounded immutable activation snapshot of one pool. The prediction is the next eligible Work by priority then FIFO, where an available blocker takes its blocked Work's turn; it may be stale and is never a grant. A Claim's `steering` lists maintainer instructions recorded on its Issue; follow them within the Claim's task and effect scope.",
    schema: `{"type":"object","properties":{"work":{"type":"string","minLength":1,"maxLength":256},"pool":{"type":"string","minLength":1,"maxLength":256},"limit":{"type":"integer","minimum":1,"maximum":128},"offset":{"type":"integer","minimum":0,"maximum":1000000},"sort":${SORT_SCHEMA}},"additionalProperties":false}`,
    offered: () => true,
    handler: (snapshot, _options, args) => readWorkQueueState(snapshot, args),
  },
  {
    name: "work_queue_submit",
    description:
      "Stage a bounded graph of immutable Work payloads. Omitted graph/node IDs default to the canonical payload hash and root; use explicit IDs for distinct nodes. Workers' children default to their own Work's graph, pool and priority. Trusted ingestion resolves dependencies and pool limits; staging grants no authority. `blocked_by` lists Work IDs a node waits for; a node that omits `graph_id` joins the graph and pool of its first listed blocker already in the queue.",
    schema: `{"type":"object","properties":{"nodes":{"type":"array","minItems":1,"maxItems":256,"items":${STAGED_NODE_SCHEMA}},"claim_handle":{"type":"string","minLength":1,"maxLength":256}},"required":["nodes"],"additionalProperties":false}`,
    offered: (role, env) => role === "dispatcher" || (role === "worker" && intents().workerSubmitAllowed(env)),
    handler(snapshot, options, args) {
      if (snapshot.envelope.role === "worker" && !intents().workerSubmitAllowed(options.env)) {
        throw plainError("work_queue_worker_submit_disabled");
      }
      closedInput("SubmitInput", args);
      const nodes = args.nodes;
      if (!Array.isArray(nodes) || nodes.length < 1 || nodes.length > LIMITS.intents) {
        throw plainError("submission must contain 1 to 256 nodes");
      }
      nodes.forEach(node => intents().validateStagedNode(node));
      return stageControlIntent(options, "submit", { nodes }, assignedHandle(snapshot, args));
    },
  },
  {
    name: "work_queue_dispatch_next",
    description:
      "Stage a bounded request for the trusted scheduler to claim the pool's next eligible Work (priority, then FIFO; available blockers first) and launch workers. Accepts no Work selector; returns the staged intent identity, not Claims.",
    schema: `{"type":"object","properties":{"pool":{"type":"string","minLength":1,"maxLength":256},"max_claims":{"type":"integer","minimum":1,"maximum":256},"max_dispatches":{"type":"integer","minimum":1,"maximum":256}},"required":["pool","max_claims","max_dispatches"],"additionalProperties":false}`,
    offered: role => role === "dispatcher",
    handler(_snapshot, options, args) {
      const { pool, max_claims, max_dispatches } = intents().normalizeDispatchParameters(args);
      return stageControlIntent(options, "dispatch_next", { pool, max_claims, max_dispatches });
    },
  },
  {
    name: "work_queue_idle",
    description: "End an idle or terminal dispatcher tick without submitting or dispatching Work. Call once, only when no other queue controls were staged.",
    schema: `{"type":"object","properties":{},"additionalProperties":false}`,
    offered: role => role === "dispatcher",
    handler(_snapshot, options, args) {
      closed(args, [], [], "work_queue_idle", "ledger_invalid");
      return stageControlIntent(options, "idle", {});
    },
  },
  {
    name: "work_queue_claim_finish",
    description:
      "Stage the outcome of the assigned Claim: completed (default) authorizes its safe-output effects; failed returns the Work to the queue. A missing outcome counts as failed. claim_handle may be omitted; if supplied it must be the assigned handle. Staging is not completion.",
    schema: `{"type":"object","properties":{"claim_handle":{"type":"string","minLength":1,"maxLength":256},"outcome":{"enum":["completed","failed"]}},"additionalProperties":false}`,
    offered: role => role === "worker",
    handler(snapshot, options, args) {
      closedInput("ClaimFinishInput", args);
      if (!snapshot.envelope.worker) {
        throw plainError("work_queue_assignment_required");
      }
      const { handle } = assignedHandle(snapshot, args);
      const outcome = args.outcome ?? "completed";
      if (typeof outcome !== "string") {
        throw plainError("outcome must be completed or failed");
      }
      intents().stageFinishIntent(options.finishIntentPath || intents().finishIntentPath(options.env), handle, outcome);
      return { claim_handle: handle, outcome, status: "staged" };
    },
  },
]);

/** The tools the snapshot's role is offered, in TOOLS order. @param {ActivationSnapshot} snapshot @param {ToolOptions} options @returns {Array<{name: string, description: string, schema: string, handler(args: WireRecord): unknown}>} */
function workQueueTools(snapshot, options) {
  return TOOLS.filter(tool => tool.offered(snapshot.envelope.role, options.env)).map(tool => ({ ...tool, handler: (/** @type {WireRecord} */ args) => tool.handler(snapshot, options, args) }));
}

/** Serves the role's tools over stdio; an unloadable snapshot prints the startup failure and exits 1. @param {{env?: Record<string, string | undefined>, newUUID?: () => string}} [options] */
function serveWorkQueueMCP({ env = process.env, newUUID = require("node:crypto").randomUUID } = {}) {
  /** @type {ActivationSnapshot} */
  let snapshot;
  try {
    snapshot = require("./work_queue_snapshot.cjs").loadActivationSnapshot(env, "");
  } catch {
    process.stderr.write(`${STARTUP_FAILURE}\n`);
    process.exitCode = 1;
    return null;
  }
  const { createServer, registerTool, start } = require("./mcp_server_core.cjs");
  const logDir = env.GH_AW_MCP_LOG_DIR;
  const server = createServer({ name: "work-queue", version: "6.0.0" }, { logDir: logDir ? path.resolve(logDir) : undefined });
  for (const tool of workQueueTools(snapshot, { env, newIntentID: () => `intent:${newUUID()}` })) {
    registerTool(server, {
      name: tool.name,
      description: tool.description,
      inputSchema: JSON.parse(tool.schema),
      // Go's strict profile: integers only, no duplicate keys after re-encoding.
      handler: (/** @type {unknown} */ args) => ({ content: [{ type: "text", text: marshalJSON(tool.handler(args == null ? {} : decodeStrict(JSON.stringify(args)))) }] }),
    });
  }
  start(server);
  return server;
}

if (require.main === module) {
  serveWorkQueueMCP();
}

module.exports = { STARTUP_FAILURE, TOOLS, readWorkQueueState, workQueueTools, serveWorkQueueMCP };
