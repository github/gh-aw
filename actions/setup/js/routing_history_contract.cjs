// @ts-check
"use strict";

const { ERR_CONFIG } = require("./error_codes.cjs");

const STATE_VERSION = 3;
const STATE_FILE = "state.json";
const RUNS_FILE = "runs.jsonl";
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

/** @param {unknown} mode */
const isRoutingMode = mode => mode === "observe" || mode === "live";

/** @param {unknown} value */
const isGenerationHash = value => typeof value === "string" && GENERATION_HASH.test(value);

/**
 * @param {Record<string, string | undefined>} env
 * @param {"live"} [modeOverride]
 */
function readRoutingIdentity(env, modeOverride) {
  const workflow = env.GH_AW_ROUTING_WORKFLOW || "";
  if (!WORKFLOW_ID.test(workflow) || workflow.length > 100 || workflow.endsWith(".lock")) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_WORKFLOW is not a workflow ID: ${JSON.stringify(workflow)}`);
  }
  const generation = env.GH_AW_ROUTING_GENERATION || "";
  if (!isGenerationHash(generation)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_GENERATION is not a workflow definition hash`);
  }
  // Only pre-cutover lockfiles rely on the environment to select observe mode.
  const mode = modeOverride ?? env.GH_AW_ROUTING_MODE ?? "live";
  if (!isRoutingMode(mode)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_MODE must be observe or live, not ${JSON.stringify(mode)}`);
  }
  const engine = env.GH_AW_ROUTING_ENGINE || "";
  const goal = env.GH_AW_ROUTING_GOAL || "";
  if (!SCOPE_PART.test(engine) || !SCOPE_PART.test(goal)) {
    throw new Error(`${ERR_CONFIG}: GH_AW_ROUTING_ENGINE and GH_AW_ROUTING_GOAL must name the routing scope`);
  }
  return { workflow, generation, mode, engine, goal };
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

/** @param {unknown} version @param {string} workflow */
function routingStateReadGuidance(version, workflow) {
  if (typeof version === "number" && Number.isSafeInteger(version) && version > 0 && version !== STATE_VERSION) {
    return `unsupported routing history version ${version} (expected v${STATE_VERSION}) for ${workflow}; run gh aw routing reset ${workflow} or update gh aw. Before resetting, drain all active and queued runs using the old format`;
  }
  return `invalid v${STATE_VERSION} ${STATE_FILE} for ${workflow}; inspect the routing history branch or restore a known-good state`;
}

module.exports = {
  STATE_VERSION,
  STATE_FILE,
  RUNS_FILE,
  isRecord,
  routingHistoryBranch,
  routingScope,
  isConcreteLevel,
  isRoutingMode,
  readRoutingIdentity,
  hasRoutingStateIdentity,
  hasRoutingStateEnvelope,
  hasValidGenerationFence,
  hasValidScopeRecords,
  routingStateReadGuidance,
};
