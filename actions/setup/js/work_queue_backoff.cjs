// @ts-check
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

const { closed, parseStrictJSON, queueError } = require("./work_queue_codec.cjs");
const { actorFromContext } = require("./work_queue_policy.cjs");
const { loadQueue } = require("./work_queue_binding.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");

/**
 * @typedef {{size: number, step?: number, schedules: string[]}} BackoffConfig
 * @typedef {{produce: boolean, pending: number, level: number}} BackoffDecision
 */

const MAX_BACKOFF = 4096;
const MAX_SCHEDULES = 16;
const CRON = /^[0-9*\/,-]+( [0-9*\/,-]+){4}$/;
const MAX_WINDOW_MINUTES = 366 * 1440;
/** Minute, hour, day-of-month, month and day-of-week bounds. */
const CRON_FIELDS = [
  { name: "minute", min: 0, max: 59 },
  { name: "hour", min: 0, max: 23 },
  { name: "day of month", min: 1, max: 31 },
  { name: "month", min: 1, max: 12 },
  { name: "day of week", min: 0, max: 7 },
];

/** @param {string} message */
function invalid(message) {
  return queueError("backoff_invalid", message);
}

/**
 * Parse the compiled GH_AW_WORK_QUEUE_BACKOFF value of a scheduled producer.
 * @param {string | undefined} raw
 * @returns {BackoffConfig | null}
 */
function parseBackoffConfig(raw) {
  if (raw === undefined || raw === "") return null;
  /** @type {unknown} */
  let value;
  try {
    value = parseStrictJSON(raw);
  } catch {
    throw invalid("GH_AW_WORK_QUEUE_BACKOFF must be a JSON object; recompile the workflow");
  }
  closed(value, ["size", "schedules"], ["step"], "backoff config", "backoff_invalid");
  /** @type {Record<string, unknown>} */
  const fields = Object(value);
  const { size, step, schedules } = fields;
  const bounded = /** @param {unknown} n */ n => typeof n === "number" && Number.isSafeInteger(n) && n >= 1 && n <= MAX_BACKOFF;
  if (!bounded(size)) throw invalid(`size must be an integer in 1..${MAX_BACKOFF}; recompile the workflow`);
  if (step !== undefined && !bounded(step)) throw invalid(`step must be an integer in 1..${MAX_BACKOFF}; recompile the workflow`);
  if (!Array.isArray(schedules) || schedules.length < 1 || schedules.length > MAX_SCHEDULES || !schedules.every(cron => typeof cron === "string" && CRON.test(cron))) {
    throw invalid(`schedules must be 1..${MAX_SCHEDULES} cron expressions; recompile the workflow`);
  }
  return { size: Number(size), ...(step === undefined ? {} : { step: Number(step) }), schedules };
}

/**
 * The backoff level for a pending Work count: 0 produces on the base schedule;
 * level L >= 1 produces on config.schedules[L - 1].
 * @param {number} pending
 * @param {BackoffConfig} config
 * @returns {number}
 */
function backoffLevel(pending, config) {
  if (pending < config.size) return 0;
  return Math.min(config.step ? 1 + Math.floor((pending - config.size) / config.step) : 1, config.schedules.length);
}

/**
 * Parse one cron field into the set of values it matches.
 * @param {string} field
 * @param {{name: string, min: number, max: number}} bounds
 * @returns {Set<number>}
 */
function parseCronField(field, { name, min, max }) {
  const values = new Set();
  for (const part of field.split(",")) {
    const match = /^(\*|\d+)(?:-(\d+))?(?:\/(\d+))?$/.exec(part);
    if (!match || (match[1] === "*" && match[2] !== undefined)) throw invalid(`cron ${name} field "${field}" is not supported`);
    const [, start, end, step] = match;
    const from = start === "*" ? min : Number(start);
    const to = end !== undefined ? Number(end) : start === "*" || step !== undefined ? max : from;
    const stride = step === undefined ? 1 : Number(step);
    if (from < min || to > max || from > to || stride < 1) throw invalid(`cron ${name} field "${field}" is out of range`);
    for (let v = from; v <= to; v += stride) values.add(v);
  }
  return values;
}

/**
 * Whether the 5-field UTC cron fires at a minute boundary t with afterMs < t <= untilMs.
 * @param {string} cron
 * @param {number} afterMs
 * @param {number} untilMs
 * @returns {boolean}
 */
function cronFiresWithin(cron, afterMs, untilMs) {
  const fields = cron.trim().split(/\s+/);
  if (fields.length !== 5) throw invalid(`cron "${cron}" must have 5 fields`);
  const [minutes, hours, days, months, weekdays] = fields.map((field, i) => parseCronField(field, CRON_FIELDS[i]));
  if (weekdays.delete(7)) weekdays.add(0);
  // POSIX: when both day fields are restricted, a day matches either.
  const eitherDay = !fields[2].startsWith("*") && !fields[4].startsWith("*");
  const first = Math.floor(afterMs / 60000) + 1;
  let minute = Math.floor(untilMs / 60000);
  if (minute - first + 1 > MAX_WINDOW_MINUTES) return true;
  while (minute >= first) {
    const at = new Date(minute * 60000);
    const dayOfMonth = days.has(at.getUTCDate());
    const dayOfWeek = weekdays.has(at.getUTCDay());
    if (!months.has(at.getUTCMonth() + 1) || !(eitherDay ? dayOfMonth || dayOfWeek : dayOfMonth && dayOfWeek)) {
      minute = Math.floor(minute / 1440) * 1440 - 1;
      continue;
    }
    if (!hours.has(at.getUTCHours())) {
      minute = Math.floor(minute / 60) * 60 - 1;
      continue;
    }
    if (minutes.has(at.getUTCMinutes())) return true;
    minute--;
  }
  return false;
}

/**
 * Decide whether this scheduled producer run produces. While the producer has
 * backed-off pending Work, a run produces only when the selected doubled schedule
 * fired since the producer's previous scheduled run. Manual and delivery runs are
 * never gated; any error reading the queue or run history fails open.
 * @param {{githubClient: any, context: any, core: any, config: BackoffConfig, branch?: string}} options
 * @returns {Promise<BackoffDecision>}
 */
async function producerBackoff({ githubClient, context, core, config, branch }) {
  if (context.eventName !== "schedule") return { produce: true, pending: 0, level: 0 };
  try {
    const actor = actorFromContext(context, "observer");
    if (!actor.workflow) throw new Error("this run's workflow path is unknown");
    const { state } = await loadQueue({ githubClient, context, role: "observer", core, ...(branch === undefined ? {} : { branch }) });
    let pending = 0;
    for (const work of state.works.values()) {
      if (work.state !== "available" && work.state !== "claimed") continue;
      const creator = state.workCreators.get(work.work_id);
      if (creator?.workflow === actor.workflow && creator.repository === actor.repository) pending++;
    }
    const level = backoffLevel(pending, config);
    core.info(`Work queue backoff: ${pending} pending Work submitted by ${actor.workflow} (backoff-size ${config.size}); level ${level}`);
    if (level === 0) return { produce: true, pending, level };

    const { data: run } = await githubClient.rest.actions.getWorkflowRun({ ...context.repo, run_id: context.runId });
    const {
      data: { workflow_runs: runs },
    } = await githubClient.rest.actions.listWorkflowRuns({ ...context.repo, workflow_id: run.workflow_id, event: "schedule", created: "<=" + run.created_at, per_page: 10 });
    const previous = runs.find(/** @param {{id: number}} candidate */ candidate => candidate.id < run.id);
    if (!previous) {
      core.info("Work queue backoff: no earlier scheduled run; producing");
      return { produce: true, pending, level };
    }
    const cron = config.schedules[level - 1];
    const produce = cronFiresWithin(cron, Date.parse(previous.created_at), Date.parse(run.created_at));
    core.info(produce ? `Work queue backoff: schedule "${cron}" fired since scheduled run ${previous.id}; producing` : `Work queue backoff: schedule "${cron}" has not fired since scheduled run ${previous.id}; not producing`);
    return { produce, pending, level };
  } catch (error) {
    core.warning(`Work queue backoff check failed: ${getErrorMessage(error)}; producing`);
    return { produce: true, pending: 0, level: 0 };
  }
}

module.exports = { backoffLevel, cronFiresWithin, parseBackoffConfig, producerBackoff };
