// @ts-check
"use strict";

// The projection derived by replaying the ledger. Mirrors
// pkg/workqueue/protocol/projection.go.
//
// A projection is a plain object with the ProjectionRecord field names
// (`repository`, `tip`, `commits`, `works`, `claims`, `dispatches`,
// `observations`, `requests`, `work_creators`) plus `transactions` and `stats`.
// Maps are null-prototype objects keyed by identity, except `requests`, a Set.
// Typed records (WorkState, ClaimState, …) are their wire objects: an omitempty
// field with its zero value is absent. `dispatchOrder` and `admission` are
// derived bookkeeping.

/**
 * @typedef {Record<string, any>} WireRecord
 * @typedef {{
 *   repository: string,
 *   tip: string,
 *   commits: number,
 *   works: Record<string, WireRecord>,
 *   claims: Record<string, WireRecord>,
 *   dispatches: Record<string, WireRecord>,
 *   observations: Record<string, WireRecord>,
 *   requests: Set<string>,
 *   work_creators: Record<string, WireRecord>,
 *   transactions: WireRecord[],
 *   stats: WireRecord,
 *   dispatchOrder: string[],
 *   admission: any,
 * }} Projection
 */

/** @returns {Record<string, any>} */
function emptyMap() {
  return Object.create(null);
}

/** @returns {WireRecord} */
function zeroStats() {
  return { work: 0, available: 0, claimed: 0, completed: 0, cancelled: 0, claims: 0, dispatches: 0, transactions: 0, nodes: 0 };
}

/**
 * The empty queue projection.
 * @returns {Projection}
 */
function newProjection() {
  return {
    repository: "",
    tip: "",
    commits: 0,
    works: emptyMap(),
    claims: emptyMap(),
    dispatches: emptyMap(),
    observations: emptyMap(),
    requests: new Set(),
    work_creators: emptyMap(),
    transactions: [],
    stats: zeroStats(),
    dispatchOrder: [],
    admission: null,
  };
}

/**
 * Copies a projection for a speculative append.
 * @param {Projection} state
 * @returns {Projection}
 */
function cloneProjection(state) {
  const copied = newProjection();
  copied.repository = state.repository;
  copied.tip = state.tip;
  copied.commits = state.commits;
  copied.stats = { ...state.stats };
  for (const [id, work] of Object.entries(state.works)) {
    copied.works[id] = { ...work };
  }
  for (const [id, claim] of Object.entries(state.claims)) {
    copied.claims[id] = { ...claim };
  }
  for (const [id, dispatch] of Object.entries(state.dispatches)) {
    const value = { ...dispatch };
    if (dispatch.run) {
      value.run = { ...dispatch.run };
    }
    copied.dispatches[id] = value;
  }
  Object.assign(copied.observations, state.observations);
  for (const id of state.requests) {
    copied.requests.add(id);
  }
  Object.assign(copied.work_creators, state.work_creators);
  copied.transactions = [...state.transactions];
  copied.dispatchOrder = [...state.dispatchOrder];
  return copied;
}

/**
 * Recomputes the summary counters of state.
 * @param {Projection} state
 */
function projectStats(state) {
  const { gateKey } = require("./work_queue_graph.cjs");
  const works = Object.values(state.works);
  const stats = zeroStats();
  stats.work = works.length;
  stats.claims = Object.keys(state.claims).length;
  stats.transactions = state.commits;
  stats.nodes = works.length;
  const gates = new Set();
  for (const work of works) {
    switch (work.state) {
      case "available":
        stats.available++;
        break;
      case "claimed":
        stats.claimed++;
        break;
      case "completed":
        stats.completed++;
        break;
      case "cancelled":
        stats.cancelled++;
        break;
    }
    for (const edge of work.depends_on || []) {
      if (edge.kind !== "work") {
        gates.add(`${work.graph_id}\n${gateKey(edge.resource, edge.condition)}`);
      }
    }
  }
  for (const dispatch of Object.values(state.dispatches)) {
    if (dispatch.state !== "closed") {
      stats.dispatches++;
    }
  }
  stats.nodes += gates.size;
  state.stats = stats;
}

/**
 * The commit that carried requestId. `ok` reports whether the request is
 * committed; `commit` is null when it was folded into a checkpoint.
 * @param {Projection} state
 * @param {string} requestId
 * @returns {{commit: WireRecord | null, ok: boolean}}
 */
function committedRequest(state, requestId) {
  if (!state.requests.has(requestId)) {
    return { commit: null, ok: false };
  }
  const commit = state.transactions.find(transaction => transaction.request.id === requestId);
  return { commit: commit || null, ok: true };
}

/**
 * A Dispatch's sole Claim while it is open, or null once settled.
 * @param {Projection} state
 * @param {WireRecord} dispatch
 * @returns {WireRecord | null}
 */
function openClaim(state, dispatch) {
  const claim = state.claims[dispatch.claims[0]];
  return claim && claim.state === "open" ? claim : null;
}

/**
 * Dispatch identities in creation order.
 * @param {Projection} state
 * @returns {string[]}
 */
function dispatchOrder(state) {
  return [...state.dispatchOrder];
}

module.exports = { emptyMap, newProjection, cloneProjection, projectStats, committedRequest, openClaim, dispatchOrder };
