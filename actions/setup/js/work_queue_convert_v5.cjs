// @ts-check
"use strict";

const { canonical, queueError } = require("./work_queue_codec.cjs");
const { CONVERSION_DEADLINE_MINUTES } = require("./work_queue_limits.cjs");
const { validateActor } = require("./work_queue_policy.cjs");
const { checkpointCommit, replayTransactionLog } = require("./work_queue_replay.cjs");
const { CAS_ATTEMPTS, WORK_QUEUE_BRANCH, ambiguousWrite, readWorkQueueLog, refConflict, writeQueueContent } = require("./work_queue_store.cjs");

/**
 * Convert a v5 ledger to a single v6 Checkpoint commit. Every record is preserved;
 * every Work receives `admitted_at = at`, and every pending (`available` or `claimed`)
 * Work receives the 3-day conversion deadline.
 * @param {string} contents
 * @param {import("./work_queue_policy.cjs").QueueActor} actor administrator actor
 * @param {number} at conversion time in milliseconds
 * @returns {string} the v6 log: one Checkpoint line
 */
function convertV5Contents(contents, actor, at) {
  const state = replayTransactionLog(contents, { version: 5 });
  for (const work of state.works.values()) {
    work.admitted_at = at;
    if (work.state === "available" || work.state === "claimed") work.deadline = CONVERSION_DEADLINE_MINUTES;
  }
  return canonical(checkpointCommit(state, actor, at)) + "\n";
}

/**
 * One-shot conversion of a v5 queue head into a v6 Checkpoint log.
 * @param {{githubClient: any, owner: string, repo: string, branch?: string, actor: import("./work_queue_policy.cjs").QueueActor, core?: {info?: (message: string) => void}, now?: () => number}} options
 * @returns {Promise<{converted: boolean, sha?: string}>}
 */
async function convertV5Ledger({ githubClient, owner, repo, branch = WORK_QUEUE_BRANCH, actor, core: coreApi = undefined, now = Date.now }) {
  const administrator = validateActor({ ...actor, role: "administrator" });
  for (let attempt = 1; attempt <= CAS_ATTEMPTS; attempt++) {
    const current = await readWorkQueueLog({ githubClient, owner, repo, branch, core: coreApi, allowLegacy: true });
    if (current.protocol !== 5) return { converted: false };
    const content = convertV5Contents(current.contents, administrator, now());
    try {
      const sha = await writeQueueContent({ githubClient, owner, repo, branch, parent: current.sha, treeSha: current.treeSha, content, message: "work queue: convert v5 ledger to v6" });
      coreApi?.info?.("Work queue: converted the v5 ledger to v6");
      return { converted: true, sha };
    } catch (error) {
      if (!refConflict(error) && !ambiguousWrite(error)) throw error;
    }
  }
  throw queueError("cas_exhausted", "work queue head changed during v5 conversion");
}

module.exports = { convertV5Contents, convertV5Ledger };
