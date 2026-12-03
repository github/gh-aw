// @ts-check

const { calculateWorkingSetFromEntries } = require("./working_set_metrics_core.cjs");

/**
 * @typedef {object} WorkingSetMetrics
 * @property {"measured" | "partial" | "unavailable"} measurement_state
 * @property {number} [rebuild_factor]
 * @property {number} cumulative_input_tokens
 * @property {number} peak_input_tokens
 * @property {number} rebuild_excess_tokens
 * @property {number} invocations
 */

/**
 * @param {string} content
 * @returns {{ workingSet: WorkingSetMetrics, ignoredRecords: number }}
 */
function calculateWorkingSetFromJSONL(content) {
  const { iterateJsonl } = require("./jsonl_helpers.cjs");
  let ignoredRecords = 0;
  const entries = iterateJsonl(content, { onError: () => ignoredRecords++ });
  const result = calculateWorkingSetFromEntries(entries);
  result.ignoredRecords += ignoredRecords;
  if (result.workingSet.measurement_state === "measured" && ignoredRecords > 0) result.workingSet.measurement_state = "partial";
  return result;
}

module.exports = {
  calculateWorkingSetFromEntries,
  calculateWorkingSetFromJSONL,
};
