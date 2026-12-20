// @ts-check
"use strict";

// Work graph: Work validation, admission and dependency status. Mirrors
// pkg/workqueue/protocol/graph.go.

const { LIMITS, ENUMS, fields } = require("./work_queue_schema.cjs");
const { queueError, canonical, canonicalGeneric, canonicalValue, genericValue, decodeStrict, marshalJSON, nodeId, sortedKeys, utf8Length } = require("./work_queue_codec.cjs");
const { REPOSITORY_PATTERN, closed, decimal, identity, integer, plainObject, boundedBytes, has, isBlank, decodeInto } = require("./work_queue_validate.cjs");
const { expectedResourceHost } = require("./work_queue_host.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 */

const WORK_SHAPE = fields("WorkDefinition");
const resourceShape = fields("Resource");
const workEdgeShape = fields("WorkEdge");
const externalEdgeShape = fields("ExternalEdge");
const continuationShape = fields("WorkContinuation");
const steeringShape = fields("WorkSteering");
const replacementShape = fields("Replacement");

/**
 * Identifies an external dependency gate independently of repository renames.
 * @param {WireRecord} resource
 * @param {string} condition
 * @returns {string}
 */
function gateKey(resource, condition) {
  return marshalJSON({ host: resource.host, repository_id: resource.repository_id, resource_id: resource.resource_id, kind: resource.kind, condition });
}

/**
 * @param {WireRecord} resource
 * @returns {string}
 */
function issueKey(resource) {
  return marshalJSON([resource.host, resource.repository_id, resource.resource_id]);
}

/**
 * @param {string} kind
 * @returns {readonly string[]}
 */
function conditionsFor(kind) {
  return kind === "issue" ? ENUMS.IssueCondition : ENUMS.PullRequestCondition;
}

/**
 * Validates a generic Issue or Pull Request coordinate and returns its typed form.
 * @param {unknown} value
 * @returns {WireRecord}
 */
function validateResourceValue(value) {
  const resource = closed(value, resourceShape.required, resourceShape.optional, "resource", "resource_invalid");
  const kind = resource.kind;
  if (kind !== "issue" && kind !== "pull_request") {
    throw queueError("resource_invalid", "resource kind must be Issue or Pull Request");
  }
  const coordinates = resourceCoordinates(resource);
  const resourceId = decimal(resource.resource_id, "resource_id", "resource_invalid");
  const number = decimal(resource.number, "number", "resource_invalid");
  return { kind, host: coordinates.host, repository: coordinates.repository, repository_id: coordinates.repository_id, resource_id: resourceId, number };
}

/**
 * Validates a resource's host, repository and repository_id.
 * @param {WireRecord} resource
 * @returns {{host: string, repository: string, repository_id: string}}
 */
function resourceCoordinates(resource) {
  const host = identity(resource.host, "host");
  const repository = identity(resource.repository, "repository");
  const expected = expectedResourceHost();
  if (host !== expected || !REPOSITORY_PATTERN.test(repository)) {
    throw queueError("resource_unauthorized", "resource host/repository must be normalized GitHub coordinates");
  }
  const repositoryId = decimal(resource.repository_id, "repository_id", "resource_invalid");
  return { host, repository, repository_id: repositoryId };
}

/**
 * Validates a Work tracker: an Issue, or a project item identified by its
 * ProjectV2Item node ID and its project number.
 * @param {unknown} value
 * @returns {WireRecord}
 */
function validateTrackerValue(value) {
  const resource = closed(value, resourceShape.required, resourceShape.optional, "tracker", "resource_invalid");
  if (resource.kind === "issue") {
    return validateResourceValue(value);
  }
  if (resource.kind !== "project_item") {
    throw queueError("resource_invalid", "tracker must be an Issue or a project item");
  }
  const coordinates = resourceCoordinates(resource);
  const resourceId = resource.resource_id;
  if (typeof resourceId !== "string" || resourceId === "" || utf8Length(resourceId) > 256 || /[\x00-\x1f\x7f]/.test(resourceId)) {
    throw queueError("resource_invalid", "invalid resource_id");
  }
  if (/^[0-9]*$/.test(resourceId)) {
    throw queueError("resource_invalid", "a project item tracker is identified by its node ID");
  }
  const number = decimal(resource.number, "number", "resource_invalid");
  return { kind: "project_item", host: coordinates.host, repository: coordinates.repository, repository_id: coordinates.repository_id, resource_id: resourceId, number };
}

/**
 * Validates one predecessor edge and returns its edge key.
 * @param {unknown} value
 * @returns {string}
 */
function validateDependencyValue(value) {
  if (plainObject(value) && value.kind === "work") {
    closed(value, workEdgeShape.required, workEdgeShape.optional, "Work edge", "dependency_invalid");
    return `work:${identity(value.work_id, "predecessor Work")}`;
  }
  const dependency = closed(value, externalEdgeShape.required, externalEdgeShape.optional, "external edge", "dependency_invalid");
  const resource = validateResourceValue(dependency.resource);
  const condition = dependency.condition;
  if (dependency.kind !== resource.kind || typeof condition !== "string" || !conditionsFor(resource.kind).includes(condition)) {
    throw queueError("dependency_invalid", "typed external condition does not match resource");
  }
  return `gate:${gateKey(resource, condition)}`;
}

/**
 * @param {WireRecord} dependency
 * @returns {string}
 */
function edgeKey(dependency) {
  if (dependency.kind === "work") {
    return `work:${dependency.work_id || ""}`;
  }
  return `gate:${gateKey(dependency.resource, dependency.condition || "")}`;
}

/**
 * The structural validation of one Work operation.
 * @param {unknown} value
 * @returns {WireRecord}
 */
function validateWorkValue(value) {
  const node = closed(value, WORK_SHAPE.required, WORK_SHAPE.optional, "Work", "request_invalid");
  if (node.kind !== "Work") {
    throw queueError("request_invalid", "graph admission requires Work operations");
  }
  /** @type {Record<string, string>} */
  const identities = {};
  for (const field of ["work_id", "graph_id", "node_key", "pool", "worker_profile"]) {
    identities[field] = identity(node[field], field);
  }
  const workId = identities.work_id;
  if (workId !== nodeId(identities.graph_id, identities.node_key)) {
    throw queueError("work_identity_invalid", "Work identity must bind graph_id/node_key");
  }
  integer(node.priority, 1, 5, "priority");
  if (!plainObject(node.payload)) {
    throw queueError("work_invalid", "payload must be a JSON object");
  }
  boundedBytes(node.payload, LIMITS.payloadBytes, "Work payload");
  const workBytes = workPayloadBytes(node);
  const { workEdges, approvals } = validateWorkEdges(node.depends_on);
  const continuation = node.continuation;
  const expected = plainObject(continuation) && continuation.route === "issue" ? 1 : 0;
  if (approvals !== expected) {
    throw queueError("request_invalid", "exactly an issue-routed continuation carries one approval gate");
  }
  validateWorkReferences(node, workId);
  if (has(node, "deadline")) {
    integer(node.deadline, 1, LIMITS.deadlineMinutesMax, "deadline");
  }
  // A worker receives its payload and continuation plus each predecessor's recorded effects.
  if (workBytes + workEdges * LIMITS.effectsBytes > LIMITS.assignmentBytes) {
    throw queueError("assignment_limit", "Work payload and predecessor effects cannot fit one assignment");
  }
  return node;
}

/**
 * Validates the optional continuation and returns the canonical bytes it
 * shares with the payload under the payload bound.
 * @param {WireRecord} node
 * @returns {number}
 */
function workPayloadBytes(node) {
  let total = utf8Length(canonicalGeneric(node.payload));
  if (has(node, "continuation")) {
    validateContinuationValue(node.continuation);
    total += utf8Length(canonicalGeneric(node.continuation));
  }
  if (total > LIMITS.payloadBytes) {
    throw queueError("resource_limit", `Work payload and continuation exceed ${LIMITS.payloadBytes} canonical bytes`);
  }
  return total;
}

/**
 * The structural validation of a Work `continuation`.
 * @param {unknown} value
 */
function validateContinuationValue(value) {
  const continuation = closed(value, continuationShape.required, continuationShape.optional, "continuation", "request_invalid");
  const route = continuation.route;
  if (typeof route !== "string" || !ENUMS.ContinuationRoute.includes(route)) {
    throw queueError("request_invalid", `continuation route must be one of ${ENUMS.ContinuationRoute.join(", ")}`);
  }
  const message = continuation.message;
  if (typeof message !== "string") {
    throw queueError("invalid_unicode", "strings must contain valid Unicode scalar values");
  }
  if (isBlank(message)) {
    throw queueError("request_invalid", "continuation message must be nonblank");
  }
  if (utf8Length(message) > LIMITS.continuationMessageBytes) {
    throw queueError("resource_limit", `continuation message exceeds ${LIMITS.continuationMessageBytes} UTF-8 bytes`);
  }
  const remaining = continuation.remaining;
  if (typeof remaining !== "number" || !Number.isSafeInteger(remaining) || remaining < 0 || remaining > LIMITS.continuationRemainingMax) {
    throw queueError("request_invalid", `continuation remaining must be an integer 0..${LIMITS.continuationRemainingMax}`);
  }
  if (route === "issue" && remaining !== 0) {
    throw queueError("request_invalid", "an issue-routed continuation carries no automatic budget");
  }
}

/**
 * Validates one bounded protocol message: valid Unicode, nonblank, at most
 * limit canonical bytes, never truncated.
 * @param {unknown} value
 * @param {number} limit
 * @param {string} name
 */
function validateMessage(value, limit, name) {
  if (typeof value !== "string") {
    throw queueError("invalid_unicode", "strings must contain valid Unicode scalar values");
  }
  if (isBlank(value)) {
    throw queueError("request_invalid", `${name} must be nonblank`);
  }
  boundedBytes(value, limit, name);
}

/**
 * Validates one WorkSteer message.
 * @param {unknown} value
 */
function validateSteerMessage(value) {
  validateMessage(value, LIMITS.steerMessageBytes, "steer message");
}

/**
 * Validates one ClaimCancellation message.
 * @param {unknown} value
 */
function validateCancellationMessage(value) {
  validateMessage(value, LIMITS.cancellationMessageBytes, "cancellation message");
}

/**
 * The structural validation of a checkpoint Work `steering`.
 * @param {unknown} value
 */
function validateSteeringValue(value) {
  if (!Array.isArray(value) || value.length < 1 || value.length > LIMITS.steerMessages) {
    throw queueError("checkpoint_invalid", `checkpoint Work steering must hold 1..${LIMITS.steerMessages} messages`);
  }
  const seen = new Set();
  for (const entry of value) {
    const record = closed(entry, steeringShape.required, steeringShape.optional, "checkpoint Work steering", "checkpoint_invalid");
    const commentId = identity(record.comment_id, "comment_id");
    validateSteerMessage(record.message);
    if (seen.has(commentId)) {
      throw queueError("checkpoint_invalid", "checkpoint Work steering repeats a comment");
    }
    seen.add(commentId);
  }
}

/**
 * Validates a Work's predecessor list and returns its counts of Work edges and
 * approval gates.
 * @param {unknown} value
 * @returns {{workEdges: number, approvals: number}}
 */
function validateWorkEdges(value) {
  if (!Array.isArray(value) || value.length > LIMITS.predecessors) {
    throw queueError("resource_limit", `Work may declare at most ${LIMITS.predecessors} predecessors`);
  }
  const seen = new Set();
  let workEdges = 0;
  let approvals = 0;
  for (const edge of value) {
    const key = validateDependencyValue(edge);
    if (seen.has(key)) {
      throw queueError("dependency_invalid", "duplicate predecessor");
    }
    seen.add(key);
    if (key.startsWith("work:")) {
      workEdges++;
    } else if (plainObject(edge) && edge.condition === "approved") {
      approvals++;
    }
  }
  return { workEdges, approvals };
}

/**
 * Validates a Work's optional subject, backing Issue and replacement.
 * @param {WireRecord} node
 * @param {string} workId
 */
function validateWorkReferences(node, workId) {
  if (has(node, "subject")) {
    validateResourceValue(node.subject);
  }
  if (has(node, "tracker")) {
    validateTrackerValue(node.tracker);
  }
  if (has(node, "replacement_of")) {
    const replacement = closed(node.replacement_of, replacementShape.required, replacementShape.optional, "replacement", "request_invalid");
    const replaced = identity(replacement.work_id, "replaced Work");
    if (replaced === workId) {
      throw queueError("work_invalid", "Work cannot replace itself");
    }
  }
}

/**
 * Checks one typed Work definition structurally.
 * @param {WireRecord} work
 */
function validateWork(work) {
  validateWorkValue(genericValue(work));
}

/**
 * Builds a Work definition whose identity binds graph and node key.
 * @param {string} graphId
 * @param {string} nodeKey
 * @param {string} pool
 * @param {string} profile
 * @param {number} priority
 * @param {Buffer | Uint8Array | string} payload JSON text
 * @param {WireRecord[] | null | undefined} dependsOn
 * @returns {WireRecord}
 */
function newWork(graphId, nodeKey, pool, profile, priority, payload, dependsOn) {
  const canonicalPayload = decodeStrict(canonical(payload));
  const work = { kind: "Work", work_id: nodeId(graphId, nodeKey), graph_id: graphId, node_key: nodeKey, pool, priority, worker_profile: profile, payload: canonicalPayload, depends_on: dependsOn || [] };
  validateWork(work);
  return work;
}

/**
 * The approval edge of an issue-routed continuation, or null.
 * @param {WireRecord} work
 * @returns {WireRecord | null}
 */
function approvalGate(work) {
  if (!work.continuation || work.continuation.route !== "issue") {
    return null;
  }
  return (work.depends_on || []).find(edge => edge.kind === "issue" && edge.condition === "approved") || null;
}

/**
 * The successor a finish commit admits for a completed parent: inherited
 * graph, pool, scheduling, profile, payload and subject; the parent edge, plus
 * the approval gate of an issue-routed continuation.
 * @param {WireRecord} parent
 * @param {WireRecord} continuation
 * @param {WireRecord | null | undefined} approval
 * @returns {WireRecord}
 */
function continuationChild(parent, continuation, approval) {
  const nodeKey = `continuation:${parent.work_id}`;
  /** @type {WireRecord[]} */
  const dependsOn = [{ kind: "work", work_id: parent.work_id }];
  if (approval) {
    dependsOn.push({ kind: "issue", resource: { ...approval }, condition: "approved" });
  }
  /** @type {WireRecord} */
  const child = {
    kind: "Work",
    work_id: nodeId(parent.graph_id, nodeKey),
    graph_id: parent.graph_id,
    node_key: nodeKey,
    pool: parent.pool,
    priority: parent.priority,
    worker_profile: parent.worker_profile,
    payload: parent.payload,
    depends_on: dependsOn,
    continuation: { route: continuation.route, message: continuation.message, remaining: continuation.remaining },
  };
  if (parent.subject) {
    child.subject = { ...parent.subject };
  }
  if (parent.deadline) {
    child.deadline = parent.deadline;
  }
  validateWork(child);
  return child;
}

/**
 * @param {string} state
 * @returns {boolean}
 */
function pendingWork(state) {
  return state === "available" || state === "claimed";
}

/**
 * Derived admission bookkeeping, rebuilt from Works whenever absent.
 * @typedef {{
 *   graphs: Map<string, {pool: string, vertices: Set<string>}>,
 *   pending: Map<string, number>,
 *   trackers: Map<string, string>,
 *   approvals: Map<string, string>,
 * }} AdmissionIndex
 */

/**
 * @param {Projection} state
 * @returns {AdmissionIndex}
 */
function admissionIndex(state) {
  if (!state.admission) {
    /** @type {AdmissionIndex} */
    const index = { graphs: new Map(), pending: new Map(), trackers: new Map(), approvals: new Map() };
    for (const id of sortedKeys(state.works)) {
      admissionAdd(index, state.works[id]);
    }
    state.admission = index;
  }
  return state.admission;
}

/**
 * @param {AdmissionIndex} index
 * @param {WireRecord} work
 */
function admissionAdd(index, work) {
  let graph = index.graphs.get(work.graph_id);
  if (!graph) {
    graph = { pool: work.pool, vertices: new Set() };
    index.graphs.set(work.graph_id, graph);
  }
  graph.vertices.add(`work:${work.work_id}`);
  for (const edge of work.depends_on || []) {
    if (edge.kind !== "work") {
      graph.vertices.add(edgeKey(edge));
    }
  }
  if (pendingWork(work.state)) {
    index.pending.set(work.pool, (index.pending.get(work.pool) || 0) + 1);
  }
  if (work.tracker) {
    index.trackers.set(issueKey(work.tracker), work.work_id);
  }
  const approval = approvalGate(work);
  if (approval) {
    index.approvals.set(issueKey(approval.resource), work.work_id);
  }
}

/**
 * @param {Projection} state
 * @param {WireRecord} work
 * @param {string} next
 */
function setWorkState(state, work, next) {
  const previous = work.state;
  work.state = next;
  if (state.admission && pendingWork(previous) !== pendingWork(next)) {
    const pending = state.admission.pending;
    pending.set(work.pool, (pending.get(work.pool) || 0) + (pendingWork(next) ? 1 : -1));
  }
}

/**
 * Validates new Work against the projection: DAG shape, graph bounds and the
 * per-pool pending ceiling. Existing Work is never re-validated.
 * @param {Projection} state
 * @param {unknown[]} nodes
 */
function validateGraphAdmission(state, nodes) {
  const index = admissionIndex(state);
  const { admitted, order } = admitWorkNodes(index, nodes);
  checkAdmissionBounds(state, index, admitted, order);
  detectCycles(admitted);
}

/**
 * Validates and decodes new Work in submission order and enforces one Work per
 * backing Issue.
 * @param {AdmissionIndex} index
 * @param {unknown[]} nodes
 * @returns {{admitted: Record<string, WireRecord>, order: string[]}}
 */
function admitWorkNodes(index, nodes) {
  /** @type {Record<string, WireRecord>} */
  const admitted = Object.create(null);
  /** @type {string[]} */
  const order = [];
  for (const value of nodes) {
    const work = decodeInto(validateWorkValue(value));
    if (Object.hasOwn(admitted, work.work_id)) {
      throw queueError("graph_invalid", "duplicate node key within one submission");
    }
    admitted[work.work_id] = work;
    order.push(work.work_id);
    checkIssueBindings(index, work, admitted, order.slice(0, -1));
  }
  return { admitted, order };
}

/**
 * Enforces one Work per backing Issue and one successor per approval Issue.
 * @param {AdmissionIndex} index
 * @param {WireRecord} work
 * @param {Record<string, WireRecord>} admitted
 * @param {string[]} earlier
 */
function checkIssueBindings(index, work, admitted, earlier) {
  if (work.tracker) {
    const key = issueKey(work.tracker);
    const owner = index.trackers.get(key);
    if (owner !== undefined && owner !== work.work_id) {
      throw queueError("tracker_binding_conflict", "one Work per tracker");
    }
    for (const id of earlier) {
      const other = admitted[id];
      if (other.tracker && issueKey(other.tracker) === key) {
        throw queueError("tracker_binding_conflict", "one Work per tracker");
      }
    }
  }
  const approval = approvalGate(work);
  if (approval) {
    const owner = index.approvals.get(issueKey(approval.resource));
    if (owner !== undefined && owner !== work.work_id) {
      throw queueError("issue_binding_conflict", "one successor per approval Issue");
    }
  }
}

/**
 * Checks predecessors, graph pools, graph vertex counts and per-pool pending
 * counts of new Work.
 * @param {Projection} state
 * @param {AdmissionIndex} index
 * @param {Record<string, WireRecord>} admitted
 * @param {string[]} order
 */
function checkAdmissionBounds(state, index, admitted, order) {
  // Insertion order is the order in which graphs first appear.
  /** @type {Map<string, Set<string>>} */
  const graphVertices = new Map();
  /** @type {Map<string, string>} */
  const graphPools = new Map();
  /** @type {Map<string, number>} */
  const pending = new Map();
  for (const id of order) {
    const node = admitted[id];
    const existing = index.graphs.get(node.graph_id);
    const vertices = graphVertices.get(node.graph_id) || new Set(existing ? existing.vertices : []);
    vertices.add(`work:${node.work_id}`);
    addEdgeVertices(state, node, admitted, vertices);
    graphVertices.set(node.graph_id, vertices);
    let pool = graphPools.get(node.graph_id);
    if (pool === undefined && existing) {
      pool = existing.pool;
    }
    if (pool !== undefined && pool !== node.pool) {
      throw queueError("graph_invalid", "graph must stay in one pool");
    }
    graphPools.set(node.graph_id, node.pool);
    const count = pending.get(node.pool) ?? index.pending.get(node.pool) ?? 0;
    pending.set(node.pool, count + 1);
  }
  for (const vertices of graphVertices.values()) {
    if (vertices.size > LIMITS.graphNodes) {
      throw queueError("resource_limit", `graph exceeds ${LIMITS.graphNodes} Work and gate vertices`);
    }
  }
  for (const count of pending.values()) {
    if (count > LIMITS.maxPendingWork) {
      throw queueError("resource_limit", `pool exceeds ${LIMITS.maxPendingWork} pending Work`);
    }
  }
}

/**
 * Requires every Work predecessor of node to exist in its graph and pool, and
 * adds its external gates to the graph vertices.
 * @param {Projection} state
 * @param {WireRecord} node
 * @param {Record<string, WireRecord>} admitted
 * @param {Set<string>} vertices
 */
function addEdgeVertices(state, node, admitted, vertices) {
  for (const edge of node.depends_on) {
    if (edge.kind !== "work") {
      vertices.add(edgeKey(edge));
      continue;
    }
    const placement = predecessorPlacement(state, edge.work_id, admitted);
    if (!placement || placement.graph !== node.graph_id || placement.pool !== node.pool) {
      throw queueError("dependency_invalid", `missing, foreign, or self predecessor of ${node.node_key}`);
    }
  }
}

/**
 * The graph and pool of new or existing Work, or null.
 * @param {Projection} state
 * @param {string} id
 * @param {Record<string, WireRecord>} admitted
 * @returns {{graph: string, pool: string} | null}
 */
function predecessorPlacement(state, id, admitted) {
  if (Object.hasOwn(admitted, id)) {
    const node = admitted[id];
    return { graph: node.graph_id, pool: node.pool };
  }
  const work = state.works[id];
  if (work) {
    return { graph: work.graph_id, pool: work.pool };
  }
  return null;
}

/**
 * Reports the first Work dependency cycle among newly admitted Work, visiting
 * depth-first roots in Work identity order.
 * @param {Record<string, WireRecord>} admitted
 */
function detectCycles(admitted) {
  /** @type {Map<string, number>} */
  const colors = new Map();
  /** @type {string[]} */
  const path = [];
  /** @param {string} id */
  const visit = id => {
    colors.set(id, 1);
    path.push(id);
    for (const edge of admitted[id].depends_on) {
      if (edge.kind !== "work" || !Object.hasOwn(admitted, edge.work_id) || colors.get(edge.work_id) === 2) {
        continue;
      }
      if (colors.get(edge.work_id) === 1) {
        const cycle = path.slice(path.indexOf(edge.work_id)).map(entry => admitted[entry].node_key);
        cycle.push(admitted[edge.work_id].node_key);
        throw queueError("dependency_cycle", cycle.join(" -> "));
      }
      visit(edge.work_id);
    }
    colors.set(id, 2);
    path.pop();
  };
  for (const id of sortedKeys(admitted)) {
    if (colors.get(id) === 2) {
      continue;
    }
    visit(id);
  }
}

/**
 * Whether every predecessor edge of work is satisfied, and why not.
 * @param {Projection} state
 * @param {WireRecord} work
 * @returns {{ready: boolean, reason: string}}
 */
function dependencyStatus(state, work) {
  for (const edge of work.depends_on || []) {
    if (edge.kind === "work") {
      const parent = state.works[edge.work_id];
      if (!parent || parent.state === "cancelled") {
        return { ready: false, reason: "dependency_failed" };
      }
      if (parent.state !== "completed") {
        return { ready: false, reason: "dependency_pending" };
      }
      continue;
    }
    const observation = state.observations[gateKey(edge.resource, edge.condition)];
    if (!observation) {
      return { ready: false, reason: "external_unobserved" };
    }
    if (observation.state !== "ready") {
      return { ready: false, reason: "external_waiting" };
    }
  }
  return { ready: true, reason: "ready" };
}

/**
 * Whether work has any Work predecessor that is missing or cancelled.
 * @param {Projection} state
 * @param {WireRecord} work
 * @returns {boolean}
 */
function hasFailedDependency(state, work) {
  for (const edge of work.depends_on || []) {
    if (edge.kind !== "work") {
      continue;
    }
    const parent = state.works[edge.work_id];
    if (!parent || parent.state === "cancelled") {
      return true;
    }
  }
  return false;
}

/**
 * The result references of work: each Work predecessor's completion and effects.
 * @param {Projection} state
 * @param {WireRecord} work
 * @returns {WireRecord[]}
 */
function resultReferences(state, work) {
  const refs = [];
  for (const edge of work.depends_on || []) {
    if (edge.kind !== "work") {
      continue;
    }
    const parent = state.works[edge.work_id];
    if (!parent || parent.state !== "completed") {
      throw queueError("dependency_pending", "predecessor Work has not completed");
    }
    refs.push({ work_id: parent.work_id, result_commit_id: parent.completion_id || "", descriptor: parent.effects === undefined ? null : parent.effects });
  }
  return refs;
}

/**
 * Per predecessor edge of work, "" for a Work edge and the observed state (or
 * "unobserved") of an external gate; null when work has no external gate.
 * @param {Projection} state
 * @param {WireRecord | null | undefined} work
 * @returns {string[] | null}
 */
function gates(state, work) {
  if (!work || !(work.depends_on || []).some(edge => edge.kind !== "work")) {
    return null;
  }
  return work.depends_on.map(edge => {
    if (edge.kind === "work") {
      return "";
    }
    const observation = state.observations[gateKey(edge.resource, edge.condition)];
    return observation ? observation.state : "unobserved";
  });
}

module.exports = {
  WORK_SHAPE,
  gateKey,
  issueKey,
  conditionsFor,
  validateResourceValue,
  validateTrackerValue,
  validateDependencyValue,
  edgeKey,
  validateWorkValue,
  validateContinuationValue,
  validateSteerMessage,
  validateCancellationMessage,
  validateSteeringValue,
  validateWork,
  newWork,
  approvalGate,
  continuationChild,
  pendingWork,
  admissionIndex,
  admissionAdd,
  setWorkState,
  validateGraphAdmission,
  dependencyStatus,
  hasFailedDependency,
  resultReferences,
  gates,
};
