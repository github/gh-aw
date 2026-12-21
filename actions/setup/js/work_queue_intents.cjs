// @ts-check
"use strict";

// Staged queue intents: the control intents (submit, dispatch_next, idle) and
// Claim outcomes a job stages under ${RUNNER_TEMP}/gh-aw/safeoutputs/work-queue,
// trusted plans staged by workflow scripts, and the collect-intents step that
// copies the agent's staged files out of the safe-outputs directory as bytes.
// Ports intents.go, collect_intents*.go and planCommand (cli_control.go) of
// pkg/workqueue.

const fs = require("node:fs");
const path = require("node:path");
const { LIMITS } = require("./work_queue_schema.cjs");
const { ENUMS, LIMITS: RUNTIME_LIMITS, fields } = require("./work_queue_runtime_schema.cjs");
const { queueError, plainError, canonicalGeneric, canonicalValue, decodeStrict, hashBytes, nodeId } = require("./work_queue_codec.cjs");
const { closed, has, identity, integer, isBlank, plainObject } = require("./work_queue_validate.cjs");
const { readBounded, appendJSONL, policyAllowsWorker } = require("./work_queue_runtime.cjs");

/**
 * @typedef {Record<string, any>} Intent
 * @typedef {{line: number, intent_id?: string, reason: string}} IntentError
 * @typedef {{version: number, claim_handle: string, outcome: string}} FinishIntent
 * @typedef {import("./work_queue_runtime.cjs").Env} Env
 * @typedef {import("./work_queue_runtime.cjs").Policy} Policy
 */

const INTENT_VERSION = 6;
const [CONTROL_INTENT_FILE, FINISH_INTENT_FILE] = ENUMS.CollectedIntentFile;
const CONTROL_INTENT = fields("ControlIntent");
const FINISH_INTENT = fields("FinishIntent");
const STAGED_NODE = fields("StagedNode");

/** filename in ${RUNNER_TEMP:-/tmp}/gh-aw/safeoutputs/work-queue (the directory itself for ""). @param {Env} env @param {string} filename */
function stagedIntentPath(env, filename) {
  return path.join(env.RUNNER_TEMP || "/tmp", "gh-aw", "safeoutputs", "work-queue", filename);
}

/** GH_AW_WORK_QUEUE_INTENTS or the staged control intents file. @param {Env} env */
function controlIntentPath(env) {
  return env.GH_AW_WORK_QUEUE_INTENTS || stagedIntentPath(env, CONTROL_INTENT_FILE);
}

/** GH_AW_WORK_QUEUE_FINISH_INTENT or the staged finish intents file. @param {Env} env */
function finishIntentPath(env) {
  return env.GH_AW_WORK_QUEUE_FINISH_INTENT || stagedIntentPath(env, FINISH_INTENT_FILE);
}

/** GH_AW_WORK_QUEUE_ALLOW_SUBMIT; older compiled workers omit the flag and may submit children. @param {Env} env */
function workerSubmitAllowed(env) {
  return env.GH_AW_WORK_QUEUE_ALLOW_SUBMIT === undefined || env.GH_AW_WORK_QUEUE_ALLOW_SUBMIT === "true";
}

/**
 * The lines of a staged intent file (an absent file is empty), each without a
 * trailing "\r", holding at most RUNTIME_LIMITS.intents nonblank lines.
 * @param {string} file @returns {string[]}
 */
function intentLines(file) {
  const code = (/** @type {string} */ reason) => plainError(reason === "utf8" ? "work_queue_intent_transport_invalid" : "work_queue_intent_limit");
  const text = readBounded(file, { limit: RUNTIME_LIMITS.intentBytes, missing: "empty", utf8: true, code }).toString("utf8");
  const lines = text.split("\n").map(line => (line.endsWith("\r") ? line.slice(0, -1) : line));
  if (lines.filter(line => !isBlank(line)).length > RUNTIME_LIMITS.intents) {
    throw plainError("work_queue_intent_limit");
  }
  return lines;
}

/**
 * Validates one staged intent line: the intent, or the rejection reason and
 * the intent ID when one could be read.
 * @param {string} line @returns {{intent?: Intent, intentId: string, reason: string}}
 */
function parseStagedIntent(line) {
  const invalid = { intentId: "", reason: "work_queue_intent_invalid" };
  let record;
  let intentId;
  try {
    record = decodeStrict(line);
    intentId = identity(plainObject(record) ? record.intent_id : undefined, "intent ID");
  } catch {
    return invalid;
  }
  try {
    closed(record, CONTROL_INTENT.required, CONTROL_INTENT.optional, "staged queue intent", "ledger_invalid");
    if (record.version !== INTENT_VERSION || !ENUMS.IntentKind.includes(record.kind)) {
      return { ...invalid, intentId };
    }
    if (has(record, "claim_handle")) {
      identity(record.claim_handle, "Claim handle");
    }
  } catch {
    return { ...invalid, intentId };
  }
  return { intent: record, intentId, reason: "" };
}

/**
 * The parsed staged control intents: valid intents in first-staged order, and
 * every rejected line by line number. Identical duplicate lines collapse;
 * conflicting lines for one intent ID are rejected.
 * @param {string} file @returns {{intents: Intent[], errors: IntentError[]}}
 */
function readStagedIntentBatch(file) {
  /** @type {Map<string, {intent: Intent, line: number}>} */
  const staged = new Map();
  const invalid = new Set();
  /** @type {IntentError[]} */
  const errors = [];
  /** @type {(line: number, intentId: string, reason: string) => void} */
  const reject = (line, intentId, reason) => errors.push(intentId === "" ? { line, reason } : { line, intent_id: intentId, reason });
  intentLines(file).forEach((text, index) => {
    if (isBlank(text)) {
      return;
    }
    const { intent, intentId, reason } = parseStagedIntent(text);
    const previous = staged.get(intentId);
    if (!intent) {
      if (intentId !== "") {
        invalid.add(intentId);
      }
      reject(index + 1, intentId, reason);
    } else if (!previous) {
      staged.set(intentId, { intent, line: index + 1 });
    } else if (canonicalGeneric(previous.intent) !== canonicalGeneric(intent)) {
      invalid.add(intentId);
      reject(index + 1, intentId, "work_queue_intent_conflict");
    }
  });
  /** @type {Intent[]} */
  const intents = [];
  for (const [intentId, { intent, line }] of staged) {
    if (invalid.has(intentId)) {
      reject(line, intentId, "work_queue_intent_conflict");
    } else {
      intents.push(intent);
    }
  }
  errors.sort((a, b) => a.line - b.line);
  return { intents, errors };
}

/** readStagedIntentBatch failing on any rejected line. @param {string} file @returns {Intent[]} */
function readStagedIntents(file) {
  const { intents, errors } = readStagedIntentBatch(file);
  if (errors.length > 0) {
    throw plainError(errors.some(error => error.reason === "work_queue_intent_conflict") ? "work_queue_intent_conflict" : "work_queue_intent_invalid");
  }
  return intents;
}

/** Appends one encoded line within the intent file bound. @param {string} file @param {string} line */
function appendIntentLine(file, line) {
  appendJSONL(file, [line], { limit: RUNTIME_LIMITS.intentBytes, code: "work_queue_intent_limit" });
}

/** Appends one canonical staged control intent. @param {string} file @param {Intent} intent */
function stageIntent(file, intent) {
  if (readStagedIntents(file).length >= RUNTIME_LIMITS.intents) {
    throw plainError("work_queue_intent_limit");
  }
  appendIntentLine(file, canonicalGeneric(intent));
}

/** The Work IDs of a staged node's blocked_by; absent or null is none. @param {Record<string, any>} node @returns {string[]} */
function stagedBlockers(node) {
  const value = node.blocked_by;
  if (value === undefined || value === null) {
    return [];
  }
  if (!Array.isArray(value) || value.length > LIMITS.predecessors) {
    throw queueError("work_queue_intent_invalid", `blocked_by must be an array of at most ${LIMITS.predecessors} Work IDs`);
  }
  return value.map(entry => identity(entry, "blocked_by Work ID"));
}

/** Validates one staged Work node. @param {unknown} value @returns {Record<string, any>} */
function validateStagedNode(value) {
  const node = closed(value, STAGED_NODE.required, STAGED_NODE.optional, "submitted Work", "work_queue_intent_invalid");
  if (!plainObject(node.payload)) {
    throw queueError("work_queue_intent_invalid", "Work payload must be a JSON object");
  }
  canonicalGeneric(node.payload);
  for (const field of ["graph_id", "node_key", "work_id", "pool", "worker_profile"].filter(field => has(node, field))) {
    identity(node[field], field);
  }
  stagedBlockers(node);
  return node;
}

/** The deterministic identity of a staged plan's submit. @param {unknown} parameters @returns {string} */
function planSubmitIntentID(parameters) {
  return `plan:${hashBytes(canonicalGeneric([{ kind: "submit", parameters }]))}:submit`;
}

/**
 * Stages the deterministic submission of a trusted plan {version: 1, nodes: […]};
 * restaging the same plan is a no-op.
 * @param {string} file @param {unknown} plan @returns {Intent[]}
 */
function stagePlanIntents(file, plan) {
  const nodes = plainObject(plan) ? plan.nodes : undefined;
  if (!plainObject(plan) || plan.version !== 1 || !Array.isArray(nodes) || nodes.length < 1 || nodes.length > LIMITS.operationsPerCommit) {
    throw plainError("work_queue_plan_invalid");
  }
  nodes.forEach(validateStagedNode);
  const parameters = { nodes };
  const intents = [{ version: INTENT_VERSION, intent_id: planSubmitIntentID(parameters), kind: "submit", parameters }];
  const previous = readStagedIntents(file);
  if (previous.length > intents.length || previous.some((intent, index) => canonicalGeneric(intent) !== canonicalGeneric(intents[index]))) {
    throw plainError("work_queue_plan_intents_conflict");
  }
  for (const intent of intents.filter(intent => !previous.some(existing => existing.intent_id === intent.intent_id))) {
    stageIntent(file, intent);
  }
  return intents;
}

/**
 * Stages the plan JSON file for this run's controls, into intents or the
 * staged control intents file (Go `work-queue plan stage`).
 * @param {string} file @param {{intents?: string, env?: Env}} [options] @returns {{intent_id: string}}
 */
function stagePlanFile(file, { intents, env = process.env } = {}) {
  const staged = stagePlanIntents(intents || stagedIntentPath(env, CONTROL_INTENT_FILE), decodeStrict(fs.readFileSync(file)));
  return { intent_id: staged[0].intent_id };
}

/**
 * Requires a batch holding plan intents to be exactly one intact staged plan
 * submit; returns the failure code or "".
 * @param {Intent[]} intents @param {IntentError[]} errors @returns {string}
 */
function validatePreparedPlanIntentBatch(intents, errors) {
  const planned = intents.some(intent => typeof intent.intent_id === "string" && intent.intent_id.startsWith("plan:")) || errors.some(error => (error.intent_id ?? "").startsWith("plan:"));
  if (!planned) {
    return "";
  }
  const invalid = "work_queue_plan_intent_batch_invalid";
  const [submit] = intents;
  const nodes = errors.length === 0 && intents.length === 1 && plainObject(submit.parameters) ? submit.parameters.nodes : undefined;
  if (submit?.kind !== "submit" || !Array.isArray(nodes) || nodes.length === 0) {
    return invalid;
  }
  try {
    return submit.intent_id === planSubmitIntentID(submit.parameters) ? "" : invalid;
  } catch {
    return invalid;
  }
}

/** Validates staged dispatch_next parameters. @param {unknown} value @returns {{pool: string, max_claims: number, max_dispatches: number}} */
function normalizeDispatchParameters(value) {
  const parameters = closed(value, ["pool", "max_claims", "max_dispatches"], null, "dispatch_next intent", "work_queue_intent_invalid");
  return {
    pool: identity(parameters.pool, "pool"),
    max_claims: integer(parameters.max_claims, 1, LIMITS.operationsPerCommit, "max_claims"),
    max_dispatches: integer(parameters.max_dispatches, 1, LIMITS.operationsPerCommit, "max_dispatches"),
  };
}

/** The configured pool of policy. @param {Policy | null} policy @param {string} name @returns {Policy["pools"][string]} */
function poolEnvOf(policy, name) {
  if (policy && Object.hasOwn(policy.pools, name)) {
    return policy.pools[name];
  }
  throw queueError("pool_invalid", `pool ${name} is not configured`);
}

/**
 * Builds v6 Work operations from a staged submission. Defaults: graph_id =
 * payload digest, node_key "root", pool "default", priority 3, profile = the
 * first approved worker, deadline = the pool's.
 * @param {unknown} value @param {Policy} policy @returns {Record<string, any>[]}
 */
function normalizeSubmitParameters(value, policy) {
  const { nodes } = closed(value, ["nodes"], null, "submit intent", "work_queue_intent_invalid");
  if (!Array.isArray(nodes) || nodes.length < 1 || nodes.length > LIMITS.operationsPerCommit) {
    throw queueError("work_queue_graph_limit", `submission requires 1..${LIMITS.operationsPerCommit} nodes`);
  }
  return nodes.map(value => {
    const node = validateStagedNode(value);
    /** @type {(field: string, fallback: string) => string} */
    const text = (field, fallback) => (typeof node[field] === "string" ? node[field] : fallback);
    const graphId = typeof node.graph_id === "string" ? node.graph_id : hashBytes(canonicalGeneric(node.payload));
    const nodeKey = text("node_key", "root");
    const pool = text("pool", "default");
    const poolEnv = poolEnvOf(policy, pool);
    const profile = text("worker_profile", policy.workers[0]);
    if (!policyAllowsWorker(policy, pool, profile)) {
      throw queueError("work_queue_profile_not_approved", `worker profile ${profile} is not configured for pool ${pool}`);
    }
    const workId = nodeId(graphId, nodeKey);
    if (has(node, "work_id") && node.work_id !== workId) {
      throw queueError("work_identity_invalid", "work_id must bind graph_id/node_key");
    }
    /** @type {Record<string, any>} */
    const work = { kind: "Work", work_id: workId, graph_id: graphId, node_key: nodeKey, pool, priority: node.priority ?? 3, worker_profile: profile, payload: node.payload, depends_on: node.depends_on ?? [] };
    const blockers = stagedBlockers(node);
    if (blockers.length > 0) {
      if (!Array.isArray(work.depends_on)) {
        throw queueError("request_invalid", "work.depends_on must be an array");
      }
      work.depends_on = [...work.depends_on, ...blockers.map(id => ({ kind: "work", work_id: id }))];
    }
    for (const field of ["subject", "tracker", "replacement_of"].filter(field => has(node, field))) {
      work[field] = node[field];
    }
    if (poolEnv.deadline) {
      work.deadline = poolEnv.deadline;
    }
    return work;
  });
}

/** Staged Claim outcomes in first-staged order; a malformed or conflicting line fails the whole file. @param {string} file @returns {FinishIntent[]} */
function readFinishIntents(file) {
  /** @type {FinishIntent[]} */
  const intents = [];
  for (const line of intentLines(file).filter(line => !isBlank(line))) {
    const intent = parseFinishIntent(line);
    const existing = intent && intents.find(staged => staged.claim_handle === intent.claim_handle);
    if (!intent || (existing && existing.outcome !== intent.outcome)) {
      throw plainError("work_queue_finish_intent_invalid");
    }
    if (!existing) {
      intents.push(intent);
    }
  }
  return intents;
}

/** One valid staged finish intent line, else null. @param {string} line @returns {FinishIntent | null} */
function parseFinishIntent(line) {
  try {
    const record = closed(decodeStrict(line), FINISH_INTENT.required, FINISH_INTENT.optional, "finish intent", "ledger_invalid");
    const handle = identity(record.claim_handle, "Claim handle");
    return record.version === INTENT_VERSION && ENUMS.FinishOutcome.includes(record.outcome) ? { version: INTENT_VERSION, claim_handle: handle, outcome: record.outcome } : null;
  } catch {
    return null;
  }
}

/** Stages one Claim's outcome; restaging the same outcome is a no-op (false). @param {string} file @param {string} claimHandle @param {string} outcome @returns {boolean} */
function stageFinishIntent(file, claimHandle, outcome) {
  identity(claimHandle, "Claim handle");
  if (!ENUMS.FinishOutcome.includes(outcome)) {
    throw plainError("outcome must be completed or failed");
  }
  const existing = readFinishIntents(file).find(intent => intent.claim_handle === claimHandle);
  if (existing && existing.outcome !== outcome) {
    throw plainError("work_queue_finish_conflict");
  }
  if (!existing) {
    appendIntentLine(file, canonicalValue({ version: INTENT_VERSION, claim_handle: claimHandle, outcome }));
  }
  return !existing;
}

/** Copies one bounded staged intent file without following links; returns its bytes. @param {string} source @param {string} destination @returns {number} */
function copyIntentFile(source, destination) {
  if (!fs.lstatSync(source).isFile()) {
    throw plainError("work_queue_collection_source_invalid");
  }
  const data = readBounded(source, { limit: RUNTIME_LIMITS.intentBytes, code: "work_queue_collection_limit" });
  if (
    data
      .toString("utf8")
      .split("\n")
      .filter(line => !isBlank(line)).length > RUNTIME_LIMITS.intents
  ) {
    throw plainError("work_queue_collection_limit");
  }
  const output = fs.openSync(destination, fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK, 0o600);
  try {
    const info = fs.fstatSync(output);
    if (!info.isFile() || info.nlink !== 1) {
      throw plainError("work_queue_collection_destination_invalid");
    }
    fs.ftruncateSync(output, 0);
    fs.writeSync(output, data);
    return data.length;
  } finally {
    fs.closeSync(output);
  }
}

/**
 * Copies each present staged file of sourceDir into outputDir; a rejected file is reported as an error.
 * @param {{core: any}} runtime @param {string} sourceDir @param {string} outputDir @returns {Array<{filename: string, bytes?: number, status: string}>}
 */
function collectIntents(runtime, sourceDir, outputDir) {
  fs.mkdirSync(outputDir, { recursive: true, mode: 0o755 });
  if (!fs.lstatSync(outputDir).isDirectory()) {
    throw plainError("work_queue_collection_destination_invalid");
  }
  return ENUMS.CollectedIntentFile.filter(filename => fs.existsSync(path.join(sourceDir, filename))).map(filename => {
    try {
      if (!fs.lstatSync(sourceDir).isDirectory()) {
        throw plainError("work_queue_collection_source_invalid");
      }
      return { filename, bytes: copyIntentFile(path.join(sourceDir, filename), path.join(outputDir, filename)), status: "collected" };
    } catch {
      runtime.core.error(`Work queue intent collection rejected ${filename}`);
      return { filename, status: "rejected" };
    }
  });
}

/**
 * The collect-intents step: copies the agent's staged intents from
 * ${RUNNER_TEMP}/gh-aw/safeoutputs/work-queue to /tmp/gh-aw. Resolves 1 when a file was rejected.
 * @param {{core: any, env: Env}} runtime @returns {Promise<0 | 1>}
 */
async function runCollectIntentsStep(runtime) {
  if (!runtime.env.RUNNER_TEMP) {
    throw plainError("work_queue_collection_runner_temp_missing");
  }
  const results = collectIntents(runtime, stagedIntentPath(runtime.env, ""), "/tmp/gh-aw");
  return results.some(result => result.status === "rejected") ? 1 : 0;
}

module.exports = {
  INTENT_VERSION,
  stagedIntentPath,
  controlIntentPath,
  finishIntentPath,
  workerSubmitAllowed,
  readStagedIntentBatch,
  readStagedIntents,
  stageIntent,
  validateStagedNode,
  planSubmitIntentID,
  stagePlanIntents,
  stagePlanFile,
  validatePreparedPlanIntentBatch,
  normalizeDispatchParameters,
  poolEnvOf,
  normalizeSubmitParameters,
  readFinishIntents,
  stageFinishIntent,
  collectIntents,
  runCollectIntentsStep,
};
