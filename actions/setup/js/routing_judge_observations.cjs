// @ts-check
"use strict";

const { ROUTING_JUDGE_IDS } = require("./evals_constants.cjs");

// Older sessions include these diagnostic answers alongside the grade.
const LEGACY_OBSERVATIONS = ["access", "prereq", "policy", "delivery", "recovered", "gap", "progress", "limit", "noop"];

/** @param {unknown} id @param {unknown} value @returns {Record<string, string> | undefined} */
function routingJudgeObservations(id, value) {
  if (!ROUTING_JUDGE_IDS.some(name => name === id) || !value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const observations = {};
  for (const name of LEGACY_OBSERVATIONS) {
    const answer = value[name];
    if (!Object.hasOwn(value, name) || !["YES", "NO", "UNKNOWN", "UNAVAILABLE"].includes(answer)) return undefined;
    observations[name] = answer;
  }
  return observations;
}

/** @param {unknown} value */
function routingFailureStreak(value) {
  if (!value || typeof value !== "object" || !("failures" in value && "excused" in value && "models" in value)) return;
  const { failures, excused, models } = value;
  if (typeof failures !== "number" || !Number.isInteger(failures) || failures < 3 || failures > 20) return;
  if (typeof excused !== "number" || !Number.isInteger(excused) || excused < 0 || excused > failures) return;
  if (!Array.isArray(models) || !models.length || models.length > failures || new Set(models).size !== models.length) return;
  if (!models.every(model => typeof model === "string" && /^[a-z0-9][a-z0-9._:-]{0,127}$/.test(model))) return;
  return { failures, excused, models };
}

module.exports = { routingJudgeObservations, routingFailureStreak };
