// @ts-check
"use strict";

// Work queue helpers for workflow-authored actions/github-script steps:
// stage a plan, show the activation snapshot, restore a memory history and
// replay the queue branch.

const { serializeProjection } = require("./work_queue_checkpoint.cjs");
const { createRuntime } = require("./work_queue_runtime.cjs");

/** @typedef {import("./work_queue_projection.cjs").Projection} Projection */

/**
 * The canonical projection (checkpoint state format) and its stats.
 * @param {Projection} state
 */
function projectionView(state) {
  return { projection: JSON.parse(serializeProjection(state)), stats: state.stats };
}

/**
 * Stages the submission of a {version: 1, nodes: […]} plan file.
 * @param {string} file
 * @param {{intents?: string}} [options] staged intent file (default: the control intent file)
 * @returns {{intent_id: string}}
 */
function stagePlan(file, { intents } = {}) {
  return require("./work_queue_intents.cjs").stagePlanFile(file, { intents });
}

/**
 * The activation snapshot of this job and its replayed projection.
 * @param {string} [path] default GH_AW_WORK_QUEUE_SNAPSHOT or the default snapshot path
 */
function showSnapshot(path = "") {
  const { envelope, projection } = require("./work_queue_snapshot.cjs").loadActivationSnapshot(process.env, path);
  return { version: 6, sha: envelope.sha ?? null, role: envelope.role, worker: envelope.worker ?? null, ...projectionView(projection) };
}

/**
 * Reads a memory history: the legacy branch and every Claim snapshot.
 * @param {{repository: string, repositoryId: string, legacyRef: string, legacyBase: string, snapshotPrefix: string, file: string}} options
 * @param {ReturnType<typeof createRuntime>} [runtime]
 * @returns {Promise<object>}
 */
async function restoreMemory({ repository, repositoryId, legacyRef, legacyBase, snapshotPrefix, file }, runtime = createRuntime()) {
  try {
    return await require("./work_queue_memory.cjs").readMemoryHistory(runtime, { repository, repositoryId, legacyRef, legacyBase, snapshotPrefix, file });
  } finally {
    runtime.close();
  }
}

/**
 * Replays this repository's queue branch, at commit sha when given.
 * @param {{sha?: string}} [options]
 * @param {ReturnType<typeof createRuntime>} [runtime]
 * @returns {Promise<{projection: object, stats: object}>}
 */
async function replayQueue({ sha } = {}, runtime = createRuntime()) {
  try {
    const queue = runtime.queue("observer");
    if (sha) {
      const { data } = await queue.queueStore.readAt(sha);
      return projectionView(require("./work_queue_replay.cjs").replayLedger(data));
    }
    return projectionView((await queue.read()).state);
  } finally {
    runtime.close();
  }
}

module.exports = { stagePlan, showSnapshot, restoreMemory, replayQueue };
