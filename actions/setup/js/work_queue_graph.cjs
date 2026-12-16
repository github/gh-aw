// @ts-check
"use strict";

const { canonical, canonicalBytes, closed, digest, fields, identity, integer, queueError, utf8Compare, validString } = require("./work_queue_codec.cjs");
const { ASSIGNMENT_BYTES, DEADLINE_MINUTES_MAX, EFFECTS_BYTES, GRAPH_NODES, MAX_PENDING_WORK, PAYLOAD_BYTES, PREDECESSORS, boundedBytes } = require("./work_queue_limits.cjs");
const { decimal } = require("./work_queue_policy.cjs");
const { expectedGitHubHost } = require("./work_queue_host.cjs");

const [WORK_REQUIRED, WORK_OPTIONAL] = fields("Work");
const RESOURCE_FIELDS = fields("Resource");
const WORK_EDGE_FIELDS = fields("WorkEdge");
const EXTERNAL_EDGE_FIELDS = fields("ExternalEdge");
const CONTINUATION_FIELDS = fields("WorkContinuation");
const STEERING_FIELDS = fields("WorkSteering");
const REPLACEMENT_FIELDS = fields("Replacement");
const ISSUE_CONDITIONS = ["completed", "closed", "approved"];
const CONTINUATION_ROUTES = ["workqueue", "issue"];
// A continuation message is bounded remaining-work context, never a payload extension.
const CONTINUATION_MESSAGE_BYTES = 16384;
const CONTINUATION_REMAINING_MAX = 15;
// A steering message is one maintainer instruction, rejected rather than truncated.
const STEER_MESSAGE_BYTES = 1024;
const STEER_MESSAGES = 8;
// A cancellation message is the worker's stated reason for one failed attempt, rejected rather than truncated.
const CANCELLATION_MESSAGE_BYTES = 1024;
// JavaScript `\s` whitespace matching for nonblank message validation.
const BLANK = /^\s*$/u;

function nodeId(graph_id, node_key) {
  return digest({ graph_id, node_key });
}

function gateKey(resource, condition) {
  return canonical({ host: resource.host, repository_id: resource.repository_id, resource_id: resource.resource_id, kind: resource.kind, condition });
}

function issueKey(resource) {
  return canonical([resource.host, resource.repository_id, resource.resource_id]);
}

function validateResource(resource) {
  closed(resource, ...RESOURCE_FIELDS, "resource", "resource_invalid");
  if (!["issue", "pull_request"].includes(resource.kind)) throw queueError("resource_invalid", "resource kind must be Issue or Pull Request");
  for (const field of ["host", "repository"]) identity(resource[field], field);
  if (resource.host !== expectedGitHubHost() || !/^[^/\s]+\/[^/\s]+$/.test(resource.repository)) throw queueError("resource_unauthorized", "resource host/repository must be the configured GitHub server and owner/name");
  for (const field of ["repository_id", "resource_id", "number"]) decimal(resource[field], field, "resource_invalid");
  return resource;
}

/**
 * A Work tracker: an Issue (resource rules) or a Projects v2 draft card, whose
 * `resource_id` is the item node ID and `number` the project number. A node ID is
 * never all digits, so Issue and item trackers share one `issueKey` space.
 */
function validateTracker(tracker) {
  closed(tracker, ...RESOURCE_FIELDS, "tracker", "resource_invalid");
  if (tracker.kind === "issue") return validateResource(tracker);
  if (tracker.kind !== "project_item") throw queueError("resource_invalid", "tracker must be an Issue or a project item");
  for (const field of ["host", "repository"]) identity(tracker[field], field);
  if (tracker.host !== expectedGitHubHost() || !/^[^/\s]+\/[^/\s]+$/.test(tracker.repository)) throw queueError("resource_unauthorized", "resource host/repository must be the configured GitHub server and owner/name");
  for (const field of ["repository_id", "number"]) decimal(tracker[field], field, "resource_invalid");
  const id = tracker.resource_id;
  if (typeof id !== "string" || !id || Buffer.byteLength(validString(id), "utf8") > 256 || /[\x00-\x1f\x7f]/.test(id)) throw queueError("resource_invalid", "invalid resource_id");
  if (/^[0-9]+$/.test(id)) throw queueError("resource_invalid", "a project item tracker is identified by its node ID");
  return tracker;
}

function validateDependency(dependency) {
  if (dependency?.kind === "work") {
    closed(dependency, ...WORK_EDGE_FIELDS, "Work edge", "dependency_invalid");
    identity(dependency.work_id, "predecessor Work");
    return;
  }
  closed(dependency, ...EXTERNAL_EDGE_FIELDS, "external edge", "dependency_invalid");
  validateResource(dependency.resource);
  if (dependency.kind !== dependency.resource.kind || !(dependency.kind === "issue" ? ISSUE_CONDITIONS : ["merged"]).includes(dependency.condition)) {
    throw queueError("dependency_invalid", "typed external condition does not match resource");
  }
}

function approvalEdge(dependency) {
  return dependency.kind === "issue" && dependency.condition === "approved";
}

/** The approval gate of an issue-routed continuation (its only `approved` edge). */
function approvalGate(work) {
  return work.continuation?.route === "issue" ? work.depends_on.find(approvalEdge) : undefined;
}

/** Structural validation of the optional Work `continuation` member. */
function validateContinuation(continuation) {
  closed(continuation, ...CONTINUATION_FIELDS, "continuation", "request_invalid");
  if (!CONTINUATION_ROUTES.includes(continuation.route)) throw queueError("request_invalid", `continuation route must be one of ${CONTINUATION_ROUTES.join(", ")}`);
  validString(continuation.message);
  if (BLANK.test(continuation.message)) throw queueError("request_invalid", "continuation message must be nonblank");
  if (Buffer.byteLength(continuation.message, "utf8") > CONTINUATION_MESSAGE_BYTES) throw queueError("resource_limit", `continuation message exceeds ${CONTINUATION_MESSAGE_BYTES} UTF-8 bytes`);
  if (!Number.isSafeInteger(continuation.remaining) || continuation.remaining < 0 || continuation.remaining > CONTINUATION_REMAINING_MAX)
    throw queueError("request_invalid", `continuation remaining must be an integer 0..${CONTINUATION_REMAINING_MAX}`);
  if (continuation.route === "issue" && continuation.remaining !== 0) throw queueError("request_invalid", "an issue-routed continuation carries no automatic budget");
  return continuation;
}

/** One bounded protocol message: valid Unicode, nonblank, at most `limit` canonical bytes. */
function boundedMessage(message, limit, name) {
  validString(message);
  if (BLANK.test(message)) throw queueError("request_invalid", `${name} must be nonblank`);
  boundedBytes(message, limit, name);
  return message;
}

/** Validation of one WorkSteer message: nonblank and bounded in canonical bytes. */
function validateSteerMessage(message) {
  return boundedMessage(message, STEER_MESSAGE_BYTES, "steer message");
}

/** Validation of one ClaimCancellation message: nonblank and bounded in canonical bytes. */
function validateCancellationMessage(message) {
  return boundedMessage(message, CANCELLATION_MESSAGE_BYTES, "cancellation message");
}

/** Structural validation of a Work's recorded `steering` list. */
function validateSteering(entries) {
  if (!Array.isArray(entries) || entries.length < 1 || entries.length > STEER_MESSAGES) throw queueError("checkpoint_invalid", `checkpoint Work steering must hold 1..${STEER_MESSAGES} messages`);
  const seen = new Set();
  for (const entry of entries) {
    closed(entry, ...STEERING_FIELDS, "checkpoint Work steering", "checkpoint_invalid");
    identity(entry.comment_id, "comment_id");
    validateSteerMessage(entry.message);
    if (seen.has(entry.comment_id)) throw queueError("checkpoint_invalid", "checkpoint Work steering repeats a comment");
    seen.add(entry.comment_id);
  }
  return entries;
}

function edgeKey(dependency) {
  return dependency.kind === "work" ? `work:${dependency.work_id}` : `gate:${gateKey(dependency.resource, dependency.condition)}`;
}

/** Structural validation of one Work operation; admission against state is validateGraphAdmission. */
function validateWork(node) {
  closed(node, WORK_REQUIRED, WORK_OPTIONAL, "Work", "request_invalid");
  if (node.kind !== "Work") throw queueError("request_invalid", "graph admission requires Work operations");
  for (const field of ["work_id", "graph_id", "node_key", "pool", "worker_profile"]) identity(node[field], field);
  if (node.work_id !== nodeId(node.graph_id, node.node_key)) throw queueError("work_identity_invalid", "Work identity must bind graph_id/node_key");
  integer(node.priority, 1, 5, "priority");
  if (!node.payload || typeof node.payload !== "object" || Array.isArray(node.payload)) throw queueError("work_invalid", "payload must be a JSON object");
  boundedBytes(node.payload, PAYLOAD_BYTES, "Work payload");
  const continuation = Object.hasOwn(node, "continuation") ? validateContinuation(node.continuation) : undefined;
  // The continuation travels with the payload and shares its budget.
  const workBytes = canonicalBytes(node.payload) + (continuation ? canonicalBytes(continuation) : 0);
  if (workBytes > PAYLOAD_BYTES) throw queueError("resource_limit", `Work payload and continuation exceed ${PAYLOAD_BYTES} canonical bytes`);
  if (!Array.isArray(node.depends_on) || node.depends_on.length > PREDECESSORS) throw queueError("resource_limit", `Work may declare at most ${PREDECESSORS} predecessors`);
  const edges = new Set();
  let workEdges = 0;
  let approvals = 0;
  for (const dependency of node.depends_on) {
    validateDependency(dependency);
    const key = edgeKey(dependency);
    if (edges.has(key)) throw queueError("dependency_invalid", "duplicate predecessor");
    edges.add(key);
    if (dependency.kind === "work") workEdges++;
    if (approvalEdge(dependency)) approvals++;
  }
  if (approvals !== (continuation?.route === "issue" ? 1 : 0)) throw queueError("request_invalid", "exactly an issue-routed continuation carries one approval gate");
  if (Object.hasOwn(node, "subject")) validateResource(node.subject);
  if (Object.hasOwn(node, "tracker")) validateTracker(node.tracker);
  if (Object.hasOwn(node, "replacement_of")) {
    closed(node.replacement_of, ...REPLACEMENT_FIELDS, "replacement", "request_invalid");
    identity(node.replacement_of.work_id, "replaced Work");
    if (node.replacement_of.work_id === node.work_id) throw queueError("work_invalid", "Work cannot replace itself");
  }
  if (Object.hasOwn(node, "deadline")) integer(node.deadline, 1, DEADLINE_MINUTES_MAX, "deadline");
  // A worker receives its payload and continuation plus each predecessor's recorded effects.
  if (workBytes + workEdges * EFFECTS_BYTES > ASSIGNMENT_BYTES) throw queueError("assignment_limit", "Work payload and predecessor effects cannot fit one assignment");
  return node;
}

/**
 * The successor a finish commit admits for a completed parent: inherited graph,
 * pool, scheduling, profile, payload and subject; the parent edge, plus the
 * approval gate of an issue-routed continuation.
 * @param {Record<string, any>} parent Work record or definition
 * @param {{route: string, message: string, remaining: number}} continuation
 * @param {Record<string, any>} [approval] Issue resource gating an issue-routed continuation
 */
function continuationChild(parent, { route, message, remaining }, approval = undefined) {
  const node_key = `continuation:${parent.work_id}`;
  /** @type {Record<string, any>} */
  const child = {
    kind: "Work",
    work_id: nodeId(parent.graph_id, node_key),
    graph_id: parent.graph_id,
    node_key,
    pool: parent.pool,
    priority: parent.priority,
    worker_profile: parent.worker_profile,
    payload: structuredClone(parent.payload),
    depends_on: [{ kind: "work", work_id: parent.work_id }, ...(approval ? [{ kind: "issue", resource: structuredClone(approval), condition: "approved" }] : [])],
    continuation: { route, message, remaining },
  };
  if (Object.hasOwn(parent, "subject")) child.subject = structuredClone(parent.subject);
  if (Object.hasOwn(parent, "deadline")) child.deadline = parent.deadline;
  return validateWork(child);
}

function workDefinition(work) {
  return Object.fromEntries([...WORK_REQUIRED, ...WORK_OPTIONAL].filter(field => Object.hasOwn(work, field)).map(field => [field, work[field]]));
}

function pendingWork(work) {
  return work.state === "available" || work.state === "claimed";
}

const admissionIndexes = new WeakMap();

// Derived admission bookkeeping; rebuilt from state.works whenever absent.
function admissionIndex(state) {
  let index = admissionIndexes.get(state);
  if (!index) {
    index = { graphs: new Map(), pending: new Map(), trackers: new Map(), approvals: new Map() };
    for (const work of state.works.values()) indexAdmittedWork(index, work);
    admissionIndexes.set(state, index);
  }
  return index;
}

function indexAdmittedWork(index, work) {
  let graph = index.graphs.get(work.graph_id);
  if (!graph) index.graphs.set(work.graph_id, (graph = { pool: work.pool, vertices: new Set() }));
  graph.vertices.add(`work:${work.work_id}`);
  for (const edge of work.depends_on) if (edge.kind !== "work") graph.vertices.add(edgeKey(edge));
  if (pendingWork(work)) index.pending.set(work.pool, (index.pending.get(work.pool) ?? 0) + 1);
  if (work.tracker) index.trackers.set(issueKey(work.tracker), work.work_id);
  const approval = approvalGate(work);
  if (approval) index.approvals.set(issueKey(approval.resource), work.work_id);
}

/** Record a Work state transition in the admission index. */
function trackWorkState(state, work, previousState) {
  const index = admissionIndexes.get(state);
  if (!index) return;
  const before = previousState === "available" || previousState === "claimed";
  const after = pendingWork(work);
  if (before !== after) index.pending.set(work.pool, (index.pending.get(work.pool) ?? 0) + (after ? 1 : -1));
}

function trackTracker(state, work) {
  const index = admissionIndexes.get(state);
  if (index && work.tracker) index.trackers.set(issueKey(work.tracker), work.work_id);
}

function trackerOwner(state, resource) {
  return admissionIndex(state).trackers.get(issueKey(resource));
}

/**
 * Validate new Work against the projection: DAG shape, graph bounds and the
 * per-pool pending ceiling. Existing Work is never re-validated (idempotent).
 * @param {{works: Map<string, any>}} state
 * @param {Array<any>} nodes new Work operations, none already admitted
 */
function validateGraphAdmission(state, nodes) {
  const index = admissionIndex(state);
  const admitted = new Map();
  for (const node of nodes) {
    validateWork(node);
    if (admitted.has(node.work_id)) throw queueError("graph_invalid", "duplicate node key within one submission");
    admitted.set(node.work_id, node);
    if (node.tracker) {
      const owner = index.trackers.get(issueKey(node.tracker));
      if (owner !== undefined && owner !== node.work_id) throw queueError("tracker_binding_conflict", "one Work per tracker");
      for (const other of admitted.values()) if (other !== node && other.tracker && issueKey(other.tracker) === issueKey(node.tracker)) throw queueError("tracker_binding_conflict", "one Work per tracker");
    }
    const approval = approvalGate(node);
    // One successor per approval resource; finish admits continuations one at a time.
    if (approval && (index.approvals.get(issueKey(approval.resource)) ?? node.work_id) !== node.work_id) throw queueError("issue_binding_conflict", "one successor per approval Issue");
  }
  const candidate = id => admitted.get(id) || state.works.get(id);
  const graphVertices = new Map();
  const graphPools = new Map();
  const pending = new Map();
  for (const node of admitted.values()) {
    const existing = index.graphs.get(node.graph_id);
    const vertices = graphVertices.get(node.graph_id) ?? new Set(existing?.vertices);
    vertices.add(`work:${node.work_id}`);
    for (const edge of node.depends_on) {
      if (edge.kind === "work") {
        const parent = candidate(edge.work_id);
        if (!parent || parent.graph_id !== node.graph_id || parent.pool !== node.pool) throw queueError("dependency_invalid", `missing, foreign, or self predecessor of ${node.node_key}`);
      } else vertices.add(edgeKey(edge));
    }
    graphVertices.set(node.graph_id, vertices);
    const pool = graphPools.get(node.graph_id) ?? existing?.pool;
    if (pool !== undefined && pool !== node.pool) throw queueError("graph_invalid", "graph must stay in one pool");
    graphPools.set(node.graph_id, node.pool);
    pending.set(node.pool, (pending.get(node.pool) ?? index.pending.get(node.pool) ?? 0) + 1);
  }
  for (const vertices of graphVertices.values()) if (vertices.size > GRAPH_NODES) throw queueError("resource_limit", `graph exceeds ${GRAPH_NODES} Work and gate vertices`);
  for (const count of pending.values()) if (count > MAX_PENDING_WORK) throw queueError("resource_limit", `pool exceeds ${MAX_PENDING_WORK} pending Work`);
  const colors = new Map();
  for (const id of [...admitted.keys()].sort(utf8Compare)) {
    if (colors.get(id) === 2) continue;
    const stack = [{ id, next: 0 }];
    colors.set(id, 1);
    while (stack.length) {
      const frame = stack[stack.length - 1];
      const edges = admitted.get(frame.id).depends_on;
      if (frame.next === edges.length) {
        colors.set(frame.id, 2);
        stack.pop();
        continue;
      }
      const edge = edges[frame.next++];
      // An admitted predecessor cannot point back into a new batch.
      if (edge.kind !== "work" || !admitted.has(edge.work_id) || colors.get(edge.work_id) === 2) continue;
      if (colors.get(edge.work_id) === 1) {
        const start = stack.findIndex(entry => entry.id === edge.work_id);
        const cycle = [...stack.slice(start).map(entry => entry.id), edge.work_id].map(member => candidate(member).node_key);
        throw queueError("dependency_cycle", cycle.join(" -> "));
      }
      colors.set(edge.work_id, 1);
      stack.push({ id: edge.work_id, next: 0 });
    }
  }
  return nodes;
}

/** Record newly admitted Work in the admission index (after validateGraphAdmission). */
function trackAdmittedWork(state, work) {
  const index = admissionIndexes.get(state);
  if (index) indexAdmittedWork(index, work);
}

/** An external edge is satisfied only by a ready Observation of its exact gate. */
function observationSatisfies(observation) {
  return observation?.state === "ready";
}

/**
 * @returns {{ready: boolean, reason: string, work_id?: string, resource?: Record<string, any>, condition?: string}}
 */
function dependencyStatus(state, work) {
  for (const edge of work.depends_on) {
    if (edge.kind === "work") {
      const parent = state.works.get(edge.work_id);
      if (!parent || parent.state === "cancelled") return { ready: false, reason: "dependency_failed", work_id: edge.work_id };
      if (parent.state !== "completed") return { ready: false, reason: "dependency_pending", work_id: edge.work_id };
    } else {
      const observation = state.observations.get(gateKey(edge.resource, edge.condition));
      if (!observation) return { ready: false, reason: "external_unobserved", resource: edge.resource, condition: edge.condition };
      if (!observationSatisfies(observation)) return { ready: false, reason: "external_waiting", resource: edge.resource, condition: edge.condition };
    }
  }
  return { ready: true, reason: "ready" };
}

/** Whether `work` has any Work predecessor that is missing or cancelled. */
function hasFailedDependency(state, work) {
  return work.depends_on.some(edge => edge.kind === "work" && (state.works.get(edge.work_id)?.state ?? "cancelled") === "cancelled");
}

function resultReferences(state, work) {
  return work.depends_on
    .filter(edge => edge.kind === "work")
    .map(edge => {
      const parent = state.works.get(edge.work_id);
      if (!parent || parent.state !== "completed") throw queueError("dependency_pending", "predecessor Work has not completed");
      return { work_id: parent.work_id, result_commit_id: parent.completion_id, descriptor: parent.effects };
    });
}

module.exports = {
  CANCELLATION_MESSAGE_BYTES,
  CONTINUATION_MESSAGE_BYTES,
  CONTINUATION_REMAINING_MAX,
  CONTINUATION_ROUTES,
  ISSUE_CONDITIONS,
  STEER_MESSAGES,
  STEER_MESSAGE_BYTES,
  approvalGate,
  trackerOwner,
  continuationChild,
  dependencyStatus,
  hasFailedDependency,
  gateKey,
  issueKey,
  nodeId,
  observationSatisfies,
  resultReferences,
  trackAdmittedWork,
  trackTracker,
  trackWorkState,
  validateDependency,
  validateGraphAdmission,
  validateResource,
  validateContinuation,
  validateCancellationMessage,
  validateSteerMessage,
  validateSteering,
  validateTracker,
  validateWork,
  workDefinition,
};
