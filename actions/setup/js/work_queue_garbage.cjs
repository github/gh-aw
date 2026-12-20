// @ts-check
"use strict";

// Garbage of one pool: expired and unreachable available Work. Mirrors
// pkg/workqueue/protocol/garbage.go.

const { utf8Compare } = require("./work_queue_codec.cjs");
const { hasFailedDependency } = require("./work_queue_graph.cjs");
const { fifoCompare } = require("./work_queue_selection.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 */

/**
 * Plans the garbage of one pool at now (ms): available Work past its deadline,
 * then available Work with a cancelled Work predecessor, counting earlier
 * dependency cancellations in this plan. Expired Work is not a failed
 * predecessor until its cancellation is committed. A non-null candidates set
 * restricts the plan to those Work IDs. Both lists are in causal admission order.
 * @param {Projection} state
 * @param {string} pool
 * @param {number} now
 * @param {Set<string> | null | undefined} candidates
 * @returns {{expired: string[], unreachable: string[]}}
 */
function garbageWork(state, pool, now, candidates) {
  const available = Object.values(state.works)
    .filter(work => work.pool === pool && work.state === "available" && (!candidates || candidates.has(work.work_id)))
    .sort((a, b) => utf8Compare(a.work_id, b.work_id))
    .sort((a, b) => fifoCompare(a.position, b.position));
  /** @type {string[]} */
  const expired = [];
  const expiredIds = new Set();
  for (const work of available) {
    if (work.deadline && BigInt(now) >= BigInt(work.admitted_at) + BigInt(work.deadline) * 60000n) {
      expired.push(work.work_id);
      expiredIds.add(work.work_id);
    }
  }
  /** @type {string[]} */
  const unreachable = [];
  const dead = new Set();
  for (let added = true; added;) {
    added = false;
    for (const work of available) {
      if (expiredIds.has(work.work_id) || dead.has(work.work_id)) {
        continue;
      }
      if (!hasFailedDependency(state, work) && !(work.depends_on || []).some(edge => edge.kind === "work" && dead.has(edge.work_id))) {
        continue;
      }
      unreachable.push(work.work_id);
      dead.add(work.work_id);
      added = true;
    }
  }
  return { expired, unreachable };
}

module.exports = { garbageWork };
