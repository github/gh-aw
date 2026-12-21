// @ts-check
"use strict";

// Worker termination and agentics maintenance (`main("terminate")`,
// `main("maintain")`): release Dispatches whose worker is gone, prune the
// Claim branches of completed Claims before a checkpoint drops their records,
// and project Issues afterwards. Ports reconcile.go of pkg/workqueue.

const { LIMITS, PATTERNS } = require("./work_queue_runtime_schema.cjs");
const { canonicalGeneric, utf8Compare } = require("./work_queue_codec.cjs");
const { plainObject } = require("./work_queue_validate.cjs");
const { openClaim } = require("./work_queue_projection.cjs");
const { rest, httpStatus } = require("./work_queue_runtime.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {import("./work_queue_runtime.cjs").Policy} Policy
 * @typedef {{attempts: number, attempted: Set<string>, completed: Set<string>}} PruneProgress
 */

/**
 * Projects Issues best-effort after a reconciler publication.
 * @param {any} runtime
 * @param {Policy | null} policy
 */
async function projectIssuesAfterRun(runtime, policy) {
  if (!policy) {
    return;
  }
  let client;
  try {
    client = runtime.github("queue");
  } catch {
    runtime.core.warning("Work queue Issue projection failed; maintenance retries it.");
    return;
  }
  await require("./work_queue_issues.cjs").projectQueueIssues(runtime, client, policy, null);
}

/**
 * main("terminate"): releases this run's Dispatch when it still holds an open
 * Claim and was launched as this run or is bound to it.
 * @param {any} runtime
 */
async function runTerminateStep(runtime) {
  const policy = runtime.policy();
  const inputs = runtime.event().inputs;
  if (runtime.env.GITHUB_EVENT_NAME !== "workflow_dispatch" || !plainObject(inputs) || !Object.hasOwn(inputs, "work_queue_assignment")) {
    return;
  }
  const dispatchId = runtime.role({ role: "worker" }).assignment.dispatch_id;
  if (runtime.staged()) {
    return;
  }
  const runID = runtime.runID();
  /** @param {Projection} state */
  const owned = state => {
    const dispatch = state.dispatches[dispatchId];
    if (!dispatch || !openClaim(state, dispatch)) {
      return false;
    }
    return (dispatch.state === "bound" ? dispatch.run : dispatch.launch)?.run_id === runID;
  };
  const queue = runtime.queue("reconciler");
  if (!owned((await queue.read()).state)) {
    return;
  }
  const published = await queue.releaseAssignment(dispatchId, "worker_terminated", owned);
  if (published.committed) {
    runtime.core.info(`Work queue released dispatch ${dispatchId}: worker_terminated`);
  }
  await projectIssuesAfterRun(runtime, policy);
}

/**
 * The release reason of a Dispatch whose worker is gone, or "" to leave it
 * open. A bound or launched Dispatch is judged by its run, a reserved one by
 * the dispatcher attempt that reserved it.
 * @param {any} client
 * @param {string} owner
 * @param {string} repo
 * @param {WireRecord} dispatch
 * @returns {Promise<string>}
 */
async function abandonedReason(client, owner, repo, dispatch) {
  const base = `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/actions/runs/`;
  let route;
  if (dispatch.state === "bound" && dispatch.run) {
    route = base + dispatch.run.run_id;
  } else if (dispatch.state !== "bound" && dispatch.launch) {
    route = base + dispatch.launch.run_id;
  } else {
    route = `${base}${dispatch.reserved_by.run_id}/attempts/${dispatch.reserved_by.run_attempt}`;
  }
  let run;
  try {
    run = await rest(client, "GET", route, { apiVersion: true });
  } catch (error) {
    if (httpStatus(error) === 404) {
      return "run_missing";
    }
    throw error;
  }
  return run?.status === "completed" ? "run_terminal" : "";
}

/**
 * Claims in the ledger's insertion order: the checkpoint's in key order, then
 * later ones in Dispatch order.
 * @param {Projection} state
 * @returns {WireRecord[]}
 */
function orderedClaims(state) {
  /** @type {WireRecord[]} */
  const claims = [];
  const seen = new Set();
  const add = (/** @type {WireRecord | undefined} */ claim) => {
    if (claim && !seen.has(claim.claim_id)) {
      claims.push(claim);
      seen.add(claim.claim_id);
    }
  };
  for (const id of require("./work_queue_summary.cjs").checkpointRestoredKeys(state, "claims")) {
    add(state.claims[id]);
  }
  for (const dispatchId of state.dispatchOrder) {
    const dispatch = state.dispatches[dispatchId];
    if (dispatch) {
      add(state.claims[dispatch.claims[0]]);
    }
  }
  return claims;
}

/**
 * The Claim branches completed Claims recorded, keyed by ref and SHA in that order.
 * @param {Projection} state
 * @param {Record<string, WireRecord>} retained
 * @returns {Array<[string, {claimId: string, ref: string, prefix: string, sha: string}]>}
 */
function pruneCandidates(state, retained) {
  const { claimNamespace } = require("./work_queue_claim.cjs");
  /** @type {Map<string, {claimId: string, ref: string, prefix: string, sha: string}>} */
  const candidates = new Map();
  const canonical = (/** @type {unknown} */ value) => (value === undefined ? "" : canonicalGeneric(value));
  for (const claim of orderedClaims(state)) {
    const work = state.works[claim.work_id];
    const effects = claim.effects;
    if (claim.state !== "completed" || Object.hasOwn(retained, claim.claim_id) || !work || work.state !== "completed" || work.claim_id !== claim.claim_id || work.completion_id !== claim.terminal_commit_id) {
      continue;
    }
    if (!Array.isArray(effects) || effects.length === 0 || !effects.every(effect => effect === null || plainObject(effect)) || canonical(work.effects) !== canonical(effects)) {
      continue;
    }
    const namespace = claimNamespace({ dispatch_id: claim.dispatch_id, claim_id: claim.claim_id, work_id: claim.work_id, claim_handle: claim.handle });
    for (const effect of effects) {
      const resource = effect?.resource;
      const prefix = resource?.claim_ref_prefix;
      if (
        !plainObject(resource) ||
        resource.repository !== state.repository ||
        typeof prefix !== "string" ||
        !PATTERNS.gitBranch.test(prefix) ||
        resource.claim_ref !== `refs/heads/${prefix}/claims/${namespace}` ||
        typeof resource.id !== "string"
      ) {
        continue;
      }
      candidates.set(`${resource.claim_ref}\0${resource.id}`, { claimId: claim.claim_id, ref: resource.claim_ref, prefix, sha: resource.id });
    }
  }
  return [...candidates].sort(([, a], [, b]) => utf8Compare(a.ref, b.ref) || utf8Compare(a.sha, b.sha));
}

/**
 * Deletes the Claim branches of completed Claims before a checkpoint drops
 * their records; true (pending) defers the checkpoint. progress persists
 * across checkpoint compare-and-swap attempts.
 * @param {any} runtime
 * @param {ReturnType<typeof import("./work_queue_store.cjs").createQueueStore>} queueStore
 * @param {Policy} policy
 * @param {Projection} state
 * @param {Record<string, WireRecord>} retained
 * @param {PruneProgress} progress
 * @returns {Promise<boolean>}
 */
async function pruneClaimBranches(runtime, queueStore, policy, state, retained, progress) {
  const { owner, repo } = runtime.repository();
  if (state.repository !== `${owner}/${repo}` || policy.effect_scope !== state.repository) {
    return false;
  }
  const candidates = pruneCandidates(state, retained);
  let pending = false;
  let deleted = 0;
  for (const [key, candidate] of candidates) {
    if (progress.attempted.has(key)) {
      pending ||= !progress.completed.has(key);
      continue;
    }
    if (!(await queueStore.claimRefMatches(candidate.ref, candidate.sha, candidate.prefix))) {
      progress.completed.add(key);
      continue;
    }
    if (progress.attempts >= LIMITS.claimPrunesPerCheckpoint) {
      pending = true;
      continue;
    }
    progress.attempts++;
    progress.attempted.add(key);
    try {
      if (await queueStore.pruneClaimRef(candidate.ref, candidate.sha, candidate.prefix)) {
        deleted++;
      }
    } catch {
      pending = true;
      runtime.core.warning(`Work queue maintenance could not prune a branch for Claim ${candidate.claimId}.`);
      continue;
    }
    progress.completed.add(key);
  }
  pending ||= candidates.some(([key]) => !progress.completed.has(key));
  if (pending && candidates.length > 0) {
    runtime.core.warning("Work queue maintenance deferred its checkpoint; Claim branch cleanup remains pending.");
  }
  if (!pending) {
    runtime.core.info(`Work queue: pruned ${deleted} completed Claim branches`);
  }
  return pending;
}

/**
 * main("maintain"): releases Dispatches whose worker is gone, checkpoints a
 * long ledger and projects Issues. Release and projection failures only warn;
 * a policy, ledger read or checkpoint failure fails the job.
 * @param {any} runtime
 * @param {{projectIssues?: boolean}} [options]
 */
async function runMaintainStep(runtime, { projectIssues = false } = {}) {
  const policy = runtime.policy();
  const queue = runtime.queue("reconciler");
  const { owner, repo } = runtime.repository();
  /** @type {PruneProgress} */
  const progress = { attempts: 0, attempted: new Set(), completed: new Set() };
  const result = await queue.maintain({
    runStatus: dispatch => abandonedReason(runtime.github("queue"), owner, repo, dispatch),
    beforeCheckpoint: policy?.prune_claim_branches ? (state, retained) => pruneClaimBranches(runtime, queue.queueStore, policy, state, retained, progress) : undefined,
  });
  for (const warning of result.warnings) {
    runtime.core.warning(warning);
  }
  if (projectIssues) {
    await projectIssuesAfterRun(runtime, policy);
  }
}

module.exports = { abandonedReason, orderedClaims, runTerminateStep, runMaintainStep };
