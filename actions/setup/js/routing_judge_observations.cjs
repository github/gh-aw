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

module.exports = { routingJudgeObservations };
