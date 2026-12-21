// @ts-check
"use strict";

// Producer backoff (step "backoff"): a scheduled producer with too much
// pending Work produces only when its doubled schedule fired since its
// previous scheduled run. Ports backoff.go of pkg/workqueue.

const { queueError } = require("./work_queue_codec.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { closed, has, memberString, memberInt } = require("./work_queue_validate.cjs");
const { fields, PATTERNS, LIMITS } = require("./work_queue_runtime_schema.cjs");
const { jsonEnv, rest } = require("./work_queue_runtime.cjs");
const { writeDenialSummary } = require("./pre_activation_summary.cjs");

/**
 * @typedef {ReturnType<typeof import("./work_queue_runtime.cjs").createRuntime>} Runtime
 * @typedef {{size: number, step?: number, schedules: string[]}} BackoffConfig
 * @typedef {{produce: boolean, pending: number, level: number}} BackoffDecision
 */

/** The fields of a doubled schedule `minute hour day month *` with their bounds. */
const CRON_FIELDS = [
  { name: "minute", min: 0, max: 59 },
  { name: "hour", min: 0, max: 23 },
  { name: "day of month", min: 1, max: 31 },
  { name: "month", min: 1, max: 12 },
];

/**
 * Parses GH_AW_WORK_QUEUE_BACKOFF of env; null when unset or empty.
 * @param {Record<string, string | undefined>} env
 * @returns {BackoffConfig | null}
 */
function parseBackoffConfig(env) {
  const value = jsonEnv(env, "GH_AW_WORK_QUEUE_BACKOFF", { code: "backoff_invalid", invalid: "GH_AW_WORK_QUEUE_BACKOFF must be a JSON object; recompile the workflow" });
  if (value === undefined) {
    return null;
  }
  const shape = fields("BackoffConfig");
  const record = closed(value, shape.required, shape.optional, "backoff config", "backoff_invalid");
  const bounded = value => typeof value === "number" && Number.isSafeInteger(value) && value >= 1 && value <= LIMITS.backoff;
  if (!bounded(record.size)) {
    throw queueError("backoff_invalid", `size must be an integer in 1..${LIMITS.backoff}; recompile the workflow`);
  }
  /** @type {BackoffConfig} */
  const config = { size: record.size, schedules: [] };
  if (has(record, "step")) {
    if (!bounded(record.step)) {
      throw queueError("backoff_invalid", `step must be an integer in 1..${LIMITS.backoff}; recompile the workflow`);
    }
    config.step = record.step;
  }
  const schedules = record.schedules;
  if (!Array.isArray(schedules) || schedules.length < 1 || schedules.length > LIMITS.backoffCrons || !schedules.every(schedule => typeof schedule === "string" && PATTERNS.backoffCron.test(schedule))) {
    throw queueError("backoff_invalid", `schedules must be 1..${LIMITS.backoffCrons} cron expressions of the form "minute hour day month *"; recompile the workflow`);
  }
  config.schedules = schedules;
  return config;
}

/**
 * The backoff level of a pending Work count: 0 produces on the base schedule;
 * level L ≥ 1 produces on config.schedules[L-1].
 * @param {number} pending
 * @param {BackoffConfig} config
 * @returns {number}
 */
function backoffLevel(pending, config) {
  if (pending < config.size) {
    return 0;
  }
  const level = config.step ? 1 + Math.floor((pending - config.size) / config.step) : 1;
  return Math.min(level, config.schedules.length);
}

/**
 * The set of values one cron field matches; numbers saturate at 2^31-1.
 * @param {string} field
 * @param {{name: string, min: number, max: number}} bounds
 * @returns {Set<number>}
 */
function cronFieldValues(field, { name, min, max }) {
  const match = PATTERNS.backoffCronField.exec(field);
  if (!match) {
    throw queueError("backoff_invalid", `cron ${name} field "${field}" is not supported`);
  }
  /** @param {string} digits */
  const number = digits => Math.min(Number(digits), 2 ** 31 - 1);
  const from = match[1] === "*" ? min : number(match[1]);
  const to = match[1] === "*" || match[2] !== undefined ? max : from;
  const stride = match[2] === undefined ? 1 : number(match[2]);
  if (from < min || from > max || stride < 1) {
    throw queueError("backoff_invalid", `cron ${name} field "${field}" is out of range`);
  }
  const values = new Set();
  for (let value = from; value <= to; value += stride) {
    values.add(value);
  }
  return values;
}

/**
 * Whether the UTC cron `minute hour day month *` fires at a minute boundary t
 * with after < t ≤ until (Unix milliseconds); NaN never fires and windows over
 * 366 days always do.
 * @param {string} cron
 * @param {number} after
 * @param {number} until
 * @returns {boolean}
 */
function cronFiresWithin(cron, after, until) {
  const parts = cron.split(" ");
  if (parts.length !== 5 || parts[4] !== "*") {
    throw queueError("backoff_invalid", `cron "${cron}" must have the form "minute hour day month *"`);
  }
  const [minutes, hours, days, months] = CRON_FIELDS.map((bounds, index) => cronFieldValues(parts[index], bounds));
  const first = Math.floor(after / 60000) + 1;
  let minute = Math.floor(until / 60000);
  if (minute - first + 1 > LIMITS.backoffMinutes) {
    return true;
  }
  while (minute >= first) {
    const at = new Date(minute * 60000);
    if (!months.has(at.getUTCMonth() + 1) || !days.has(at.getUTCDate())) {
      minute = Math.floor(minute / 1440) * 1440 - 1;
    } else if (!hours.has(at.getUTCHours())) {
      minute = Math.floor(minute / 60) * 60 - 1;
    } else if (minutes.has(at.getUTCMinutes())) {
      return true;
    } else {
      minute--;
    }
  }
  return false;
}

/**
 * Whether this scheduled producer run produces. Manual and delivery runs are
 * never gated; any error reading the queue or run history fails open.
 * @param {Runtime} runtime
 * @param {BackoffConfig} config
 * @returns {Promise<BackoffDecision>}
 */
async function producerBackoff(runtime, config) {
  if (runtime.env.GITHUB_EVENT_NAME !== "schedule") {
    return { produce: true, pending: 0, level: 0 };
  }
  try {
    return await producerBackoffDecision(runtime, config);
  } catch (error) {
    runtime.core.warning(`Work queue backoff check failed: ${getErrorMessage(error)}; producing`);
    return { produce: true, pending: 0, level: 0 };
  }
}

/**
 * @param {Runtime} runtime
 * @param {BackoffConfig} config
 * @returns {Promise<BackoffDecision>}
 */
async function producerBackoffDecision(runtime, config) {
  const actor = runtime.actor("observer");
  if (!actor.workflow) {
    throw new Error("this run's workflow path is unknown");
  }
  const { state } = await runtime.queue("observer").read();
  let pending = 0;
  for (const work of Object.values(state.works)) {
    const creator = state.work_creators[work.work_id];
    if ((work.state === "available" || work.state === "claimed") && creator && creator.workflow === actor.workflow && creator.repository === actor.repository) {
      pending++;
    }
  }
  const level = backoffLevel(pending, config);
  runtime.core.info(`Work queue backoff: ${pending} pending Work submitted by ${actor.workflow} (backoff-size ${config.size}); level ${level}`);
  if (level === 0) {
    return { produce: true, pending, level };
  }
  const client = runtime.github("queue");
  const { owner, repo } = runtime.repository();
  const base = `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}/actions`;
  const run = await rest(client, "GET", `${base}/runs/${runtime.runID()}`);
  const created = memberString(run, "created_at");
  const workflowID = memberInt(run, "workflow_id");
  if (created === "" || workflowID === null) {
    throw queueError("request_invalid", "GitHub workflow run has no created_at or workflow_id");
  }
  const query = new URLSearchParams({ created: `<=${created}`, event: "schedule", per_page: "10" });
  const listing = await rest(client, "GET", `${base}/workflows/${workflowID}/runs?${query}`);
  if (!Array.isArray(listing?.workflow_runs)) {
    throw queueError("request_invalid", "GitHub response has no workflow_runs array");
  }
  const currentID = memberInt(run, "id");
  const previous = listing.workflow_runs.find((/** @type {any} */ entry) => {
    const id = entry && typeof entry === "object" ? memberInt(entry, "id") : null;
    return id !== null && currentID !== null && id < currentID;
  });
  if (!previous) {
    runtime.core.info("Work queue backoff: no earlier scheduled run; producing");
    return { produce: true, pending, level };
  }
  const cron = config.schedules[level - 1];
  const produce = cronFiresWithin(cron, Date.parse(memberString(previous, "created_at")), Date.parse(created));
  const previousID = memberInt(previous, "id");
  runtime.core.info(produce ? `Work queue backoff: schedule "${cron}" fired since scheduled run ${previousID}; producing` : `Work queue backoff: schedule "${cron}" has not fired since scheduled run ${previousID}; not producing`);
  return { produce, pending, level };
}

/**
 * The pre-activation gate of a scheduled queue producer.
 * @param {Runtime} runtime
 */
async function runBackoffStep(runtime) {
  const config = parseBackoffConfig(runtime.env);
  if (!config) {
    throw queueError("backoff_invalid", "GH_AW_WORK_QUEUE_BACKOFF is missing; recompile the workflow");
  }
  const decision = await producerBackoff(runtime, config);
  runtime.core.setOutput("work_queue_backoff_ok", String(decision.produce));
  if (!decision.produce) {
    await writeDenialSummary(
      `Work queue backoff: ${decision.pending} pending Work submitted by this workflow (backoff-size ${config.size}).`,
      "Wait for the queue to drain, or raise `tools.work-queue.backoff-size` in the workflow frontmatter."
    );
  }
}

module.exports = { parseBackoffConfig, backoffLevel, cronFiresWithin, producerBackoff, runBackoffStep };
