// @ts-check
"use strict";

const { ERR_CONFIG } = require("./error_codes.cjs");

const STATE_VERSION = 3;
const STATE_FILE = "state.json";
const RUNS_FILE = "runs.jsonl";
const UNEXPLAINED_WINDOW = 10;
const UNEXPLAINED_WINDOW_READ_LIMIT = 50;
const WORKFLOW_ID = /^[A-Za-z0-9][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)*$/;
const GENERATION_HASH = /^[0-9a-f]{64}:[0-9a-f]{64}$/;
const SCOPE_PART = /^[a-z0-9][a-z0-9-]*$/;
const CONCRETE_LEVELS = new Set(["economy", "balanced", "robust"]);

/** @param {unknown} value @returns {value is Record<string, any>} */
const isRecord = value => value !== null && typeof value === "object" && !Array.isArray(value);

/** @param {string | undefined} workflow */
const routingHistoryBranch = workflow => `memory/adaptive-routing/${workflow}`;

/** @param {string} engine @param {string} goal @param {string} level */
const routingScope = (engine, goal, level) => `${engine}/${goal}/${level}`;

/** @param {string} level */
const isConcreteLevel = level => CONCRETE_LEVELS.has(level);

/** @param {unknown} value */
const isGenerationHash = value => typeof value === "string" && GENERATION_HASH.test(value);

/** @param {Record<string, string | undefined>} env */
function readRoutingIdentity(env) {
  const workflow = env.GH_AW_ROUTING_WORKFLOW || "";
  if (!WORKFLOW_ID.test(workflow) || workflow.length > 100 || workflow.endsWith(".lock")) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_WORKFLOW is not a workflow ID: ${JSON.stringify(workflow)}`);
  }
  const generation = env.GH_AW_ROUTING_GENERATION || "";
  if (!isGenerationHash(generation)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_GENERATION is not a workflow definition hash`);
  }
  const engine = env.GH_AW_ROUTING_ENGINE || "";
  const goal = env.GH_AW_ROUTING_GOAL || "";
  if (!SCOPE_PART.test(engine) || !SCOPE_PART.test(goal)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_ENGINE and GH_AW_ROUTING_GOAL must name the routing scope`);
  }
  return { workflow, generation, engine, goal };
}

/**
 * The judge reads the run log without using the scopes or generation fence in state.json.
 * @param {unknown} value
 * @param {string | undefined} workflow
 * @returns {value is Record<string, any>}
 */
function hasRoutingStateIdentity(value, workflow) {
  return isRecord(value) && value.v === STATE_VERSION && value.workflow === workflow;
}

/**
 * @param {unknown} value
 * @param {string} workflow
 * @returns {value is Record<string, any> & {scopes: Record<string, unknown>}}
 */
function hasRoutingStateEnvelope(value, workflow) {
  return hasRoutingStateIdentity(value, workflow) && isRecord(value.scopes);
}

/** @param {unknown} generation */
function hasValidGenerationFence(generation) {
  return generation === null || (isRecord(generation) && isGenerationHash(generation.hash) && Number.isSafeInteger(generation.since_run) && generation.since_run >= 1);
}

/** @param {Record<string, unknown>} scopes */
function hasValidScopeRecords(scopes) {
  return Object.values(scopes).every(scope => isRecord(scope) && isRecord(scope.pairs) && Number.isSafeInteger(scope.seq) && scope.seq >= 0);
}

/** @param {unknown} window */
function hasRetiredUnexplainedUnverified(window) {
  return isRecord(window) && Object.hasOwn(window, "unverified");
}

/**
 * @param {any} win
 * @param {number} resetAfterRun
 * @returns {boolean}
 */
function isValidUnexplainedWindow(win, resetAfterRun) {
  const validAscUnique = (/** @type {unknown} */ list) => Array.isArray(list) && list.length <= UNEXPLAINED_WINDOW_READ_LIMIT && list.every((n, i) => Number.isSafeInteger(n) && n > resetAfterRun && (i === 0 || n > list[i - 1]));
  if (!Number.isSafeInteger(resetAfterRun) || resetAfterRun < 0) return false;
  if (!isRecord(win) || hasRetiredUnexplainedUnverified(win)) return false;
  if (!validAscUnique(win.runs) || !validAscUnique(win.charged)) return false;
  const runSet = new Set(win.runs);
  return win.charged.every((/** @type {number} */ n) => runSet.has(n));
}

/** @param {unknown} version @param {string} workflow */
function routingStateReadGuidance(version, workflow) {
  if (typeof version === "number" && Number.isSafeInteger(version) && version > 0 && version !== STATE_VERSION) {
    return `unsupported routing history version ${version} (expected v${STATE_VERSION}) for ${workflow}; inspect the routing history branch or update gh aw`;
  }
  return `invalid v${STATE_VERSION} ${STATE_FILE} for ${workflow}; inspect the routing history branch or restore a known-good state`;
}

/**
 * Validate persisted v3 state before preparing a summary or applying a save.
 * @param {unknown} parsed
 * @param {string} workflow
 * @returns {string | null}
 */
function persistedStateValidationError(parsed, workflow) {
  if (!hasRoutingStateEnvelope(parsed, workflow)) return routingStateReadGuidance(isRecord(parsed) ? parsed.v : undefined, workflow);
  if (!hasValidGenerationFence(parsed.generation)) return `${STATE_FILE} has an invalid generation fence`;
  if (!hasValidScopeRecords(parsed.scopes)) return `${STATE_FILE} has an invalid scope record`;

  const win = parsed.unexplained_window;
  const invalidState = routingStateReadGuidance(parsed.v, workflow);
  if (hasRetiredUnexplainedUnverified(win)) return `retired unexplained_window.unverified; ${invalidState}`;
  if (!Number.isSafeInteger(parsed.reset_after_run) || parsed.reset_after_run < 0) return win === undefined ? invalidState : `invalid unexplained_window; ${invalidState}`;
  if (!Number.isSafeInteger(parsed.last_run) || parsed.last_run < 0) return invalidState;
  if (!Number.isSafeInteger(parsed.unexplained) || parsed.unexplained < 0) return invalidState;
  // Older v3 states may omit the window; the next save initializes it.
  if (win === undefined) return null;

  if (!isValidUnexplainedWindow(win, parsed.reset_after_run) || win.charged.length > parsed.unexplained) return `invalid unexplained_window; ${invalidState}`;
  return null;
}

module.exports = {
  STATE_VERSION,
  STATE_FILE,
  RUNS_FILE,
  UNEXPLAINED_WINDOW,
  isRecord,
  routingHistoryBranch,
  routingScope,
  isConcreteLevel,
  readRoutingIdentity,
  hasRoutingStateIdentity,
  hasRetiredUnexplainedUnverified,
  isValidUnexplainedWindow,
  persistedStateValidationError,
  routingStateReadGuidance,
};
