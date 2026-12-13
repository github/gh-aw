// @ts-check
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

require("./shim.cjs");

const fs = require("node:fs");
const { TextDecoder } = require("node:util");
const { WorkQueue } = require("./work_queue.cjs");
const { MAX_SNAPSHOT_PARSE_BYTES, parseStrictJSON, queueError } = require("./work_queue_codec.cjs");
const { LEDGER_BYTES } = require("./work_queue_limits.cjs");

const CLI_IDENTITY = { name: "GitHub Work Queue", email: "work-queue@github.com" };
const MAX_INPUT_JSON_BYTES = 4 * 1024 * 1024;

/**
 * Strip a leading "<code>: " prefix from a queue error message.
 * @param {unknown} error
 * @returns {{code: string | null, message: string}}
 */
function errorParts(error) {
  const code = error && typeof error === "object" && "code" in error && typeof error.code === "string" ? error.code : null;
  const raw = error instanceof Error ? error.message : String(error);
  const message = code && raw.startsWith(`${code}: `) ? raw.slice(code.length + 2) : raw;
  return { code, message };
}

/**
 * Read a file bounded in bytes and decode as fatal UTF-8.
 * @param {string} filePath
 * @param {number} maxBytes
 * @param {string} limitCode
 * @param {string} invalidCode
 * @returns {string}
 */
function readBoundedUTF8(filePath, maxBytes, limitCode, invalidCode) {
  if (typeof filePath !== "string" || filePath === "") {
    throw queueError(invalidCode, "input file path must be a non-empty string");
  }
  const stat = fs.statSync(filePath);
  if (stat.size > maxBytes) {
    throw queueError(limitCode, `input exceeds ${maxBytes} bytes`);
  }
  const buf = fs.readFileSync(filePath);
  if (buf.length > maxBytes) {
    throw queueError(limitCode, `input exceeds ${maxBytes} bytes`);
  }
  try {
    return new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(buf);
  } catch (error) {
    throw queueError(invalidCode, `input is not valid UTF-8: ${error instanceof Error ? error.message : String(error)}`);
  }
}

/**
 * @param {Record<string, any>} request
 */
function queueFromRequest(request) {
  return WorkQueue.withToken({
    repository: request.repository,
    branch: request.branch,
    token: request.token,
    identity: CLI_IDENTITY,
  });
}

/**
 * @returns {Promise<Record<string, any>>}
 */
async function constants() {
  return WorkQueue.constants();
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function read(request) {
  const queue = queueFromRequest(request);
  const { head, state } = await queue.read();
  return { head, ...WorkQueue.describe(state) };
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function replay(request) {
  const text = readBoundedUTF8(request.log_path, LEDGER_BYTES, "resource_limit", "ledger_invalid");
  const state = WorkQueue.replayLog(text);
  return { head: null, ...WorkQueue.describe(state) };
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function render(request) {
  const queue = queueFromRequest(request);
  const { state } = await queue.read();
  return { markdown: WorkQueue.renderPool(state, request.pool) };
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function renderLog(request) {
  const text = readBoundedUTF8(request.log_path, LEDGER_BYTES, "resource_limit", "ledger_invalid");
  const state = WorkQueue.replayLog(text);
  return { markdown: WorkQueue.renderPool(state, request.pool) };
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function snapshot(request) {
  const text = readBoundedUTF8(request.path, MAX_SNAPSHOT_PARSE_BYTES, "snapshot_invalid", "snapshot_invalid");
  const { envelope, state } = WorkQueue.replaySnapshot(text);
  /** @type {Array<{version: number, claim_handle: string, outcome: "completed" | "failed"}>} */
  let finish_intents = [];
  if (Object.hasOwn(request, "finish_intents_path") && request.finish_intents_path !== "") {
    try {
      finish_intents = WorkQueue.readFinishIntents(request.finish_intents_path);
    } catch (error) {
      throw queueError("finish_intents_invalid", errorParts(error).message);
    }
  }
  const prediction =
    Object.hasOwn(request, "pool") && request.pool !== ""
      ? WorkQueue.predictDispatch(state, {
          pool: request.pool,
          max_claims: request.max_claims,
          max_dispatches: request.max_dispatches,
          concurrency: request.concurrency,
        })
      : undefined;
  return {
    envelope,
    ...WorkQueue.describe(state),
    finish_intents,
    ...(prediction !== undefined ? { prediction } : {}),
  };
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function submitWork(request) {
  const text = readBoundedUTF8(request.payload_path, MAX_INPUT_JSON_BYTES, "resource_limit", "request_invalid");
  const payload = parseStrictJSON(text, { maxBytes: MAX_INPUT_JSON_BYTES });
  const work = WorkQueue.newWork({
    payload,
    graph_id: Object.hasOwn(request, "graph_id") ? request.graph_id : undefined,
    node_key: request.node_key,
    pool: request.pool,
    priority: request.priority,
    worker_profile: request.worker_profile,
  });
  const queue = queueFromRequest(request);
  return queue.submit(request.actor, [work]);
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function submitGraph(request) {
  const text = readBoundedUTF8(request.works_path, MAX_INPUT_JSON_BYTES, "resource_limit", "graph_invalid");
  const works = parseStrictJSON(text, { maxBytes: MAX_INPUT_JSON_BYTES });
  const queue = queueFromRequest(request);
  return queue.submit(request.actor, /** @type {any} */ works);
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function cancelWork(request) {
  const queue = queueFromRequest(request);
  return queue.cancelWork(request.actor, request.work_ids, request.reason, { availableOnly: request.available_only });
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function release(request) {
  const queue = queueFromRequest(request);
  return queue.release(request.actor, request.dispatch_id, request.reason, {
    default: request.max_attempts,
    pools: request.pool_max_attempts,
  });
}

/**
 * @param {Record<string, any>} request
 * @returns {Promise<Record<string, any>>}
 */
async function checkpoint(request) {
  const queue = queueFromRequest(request);
  return queue.checkpoint(request.actor, request.minimum_lines);
}

module.exports = {
  constants,
  read,
  replay,
  render,
  renderLog,
  snapshot,
  submitWork,
  submitGraph,
  cancelWork,
  release,
  checkpoint,
};
