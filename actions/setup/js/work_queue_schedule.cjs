// @ts-check
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

const { queueError } = require("./work_queue_codec.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");
const { addTasks } = require("./workqueue.cjs");
const { parseBackoffConfig, producerBackoff } = require("./work_queue_backoff.cjs");

/**
 * The Work one scheduled run submits for its own worker. graph_id binds the run,
 * so re-running the same scheduled run resubmits the same Work ID (a no-op).
 * @param {{worker: string, pool: string, runId: string, schedule: string}} run
 * @returns {import("./workqueue.cjs").NewTask}
 */
function buildScheduledTask({ worker, pool, runId, schedule }) {
  return {
    graph_id: `schedule:${worker}:${runId}`,
    node_key: "root",
    pool,
    worker_profile: worker,
    payload: { plan: "Run this workflow's scheduled mission as written in its instructions.", trigger: "schedule", schedule, scheduled_run_id: runId },
  };
}

/**
 * Whether an earlier attempt of this run already submitted its Work. A checkpoint
 * can drop settled Work, so the stable Work ID alone does not stop a rerun from
 * submitting and running the mission again.
 * @param {any} githubClient
 * @param {any} context
 * @returns {Promise<boolean>}
 */
async function submittedByEarlierAttempt(githubClient, context) {
  for (let attempt = 1; attempt < Number(context.runAttempt); attempt++) {
    const { data } = await githubClient.rest.actions.listJobsForWorkflowRunAttempt({ ...context.repo, run_id: context.runId, attempt_number: attempt, per_page: 100 });
    if (data.jobs.some(/** @param {{name: string, conclusion: string | null}} job */ job => job.name === "work_queue_schedule" && job.conclusion === "success")) return true;
  }
  return false;
}

/**
 * Entry point of a compiled work_queue_schedule job: a scheduled run of a queue
 * worker submits Work for that worker instead of running the agent.
 * Queue errors (pending limit, unapproved profile, missing policy) fail the step.
 * @param {{core?: any, githubClient?: any, context?: any, branch?: string, policy?: import("./work_queue_policy.cjs").PolicyEnv | null, worker?: string, pool?: string}} [options]
 * @returns {Promise<{work_id: string, submitted: boolean}>}
 */
async function main(options = {}) {
  const coreApi = options.core || global.core;
  const githubClient = options.githubClient || global.github;
  const context = options.context || global.context;
  const worker = options.worker || process.env.GH_AW_WORKFLOW_ID;
  const pool = options.pool || process.env.GH_AW_WORK_QUEUE_SCHEDULE_POOL;
  if (!worker || !pool) throw queueError("schedule_invalid", "GH_AW_WORKFLOW_ID or GH_AW_WORK_QUEUE_SCHEDULE_POOL is missing; recompile the workflow");
  const task = buildScheduledTask({ worker, pool, runId: String(context.runId), schedule: String(context.payload.schedule) });
  if (isStagedMode(undefined)) {
    coreApi.info(`Work queue schedule: staged mode; Work for ${worker} not submitted`);
    return { work_id: "", submitted: false };
  }
  if (await submittedByEarlierAttempt(githubClient, context)) {
    coreApi.info(`Work queue schedule: an earlier attempt of run ${context.runId} already submitted Work for ${worker}; not submitting again`);
    return { work_id: "", submitted: false };
  }
  const backoff = parseBackoffConfig(process.env.GH_AW_WORK_QUEUE_BACKOFF);
  if (backoff && !(await producerBackoff({ githubClient, context, core: coreApi, config: backoff, ...(options.branch === undefined ? {} : { branch: options.branch }) })).produce) return { work_id: "", submitted: false };
  const added = await addTasks(
    {
      githubClient,
      context,
      core: coreApi,
      ...(options.branch === undefined ? {} : { branch: options.branch }),
      ...(options.policy === undefined ? {} : { policy: options.policy }),
    },
    [task]
  );
  const workId = added.work_ids[0];
  coreApi.setOutput("work_id", workId);
  coreApi.info(`Work queue schedule: submitted Work ${workId} for ${worker} to pool ${pool}`);
  return { work_id: workId, submitted: true };
}

module.exports = { buildScheduledTask, main };
