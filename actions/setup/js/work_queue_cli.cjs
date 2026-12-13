// @ts-check
// @safe-outputs-exempt USE-001 — errors are raised via queueError(code, message) from work_queue_codec.cjs and carry stable work-queue protocol codes, not the E/ERR_ catalog codes.
"use strict";

require("./shim.cjs");

const fs = require("node:fs");
const { TextDecoder } = require("node:util");
const { WorkQueue } = require("./work_queue.cjs");
const { MAX_SNAPSHOT_PARSE_BYTES, canonical, closed, fields, parseStrictJSON, queueError } = require("./work_queue_codec.cjs");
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

/** @type {Record<string, (request: Record<string, any>) => Promise<Record<string, any>>>} */
const HANDLERS = {
  async constants() {
    return WorkQueue.constants();
  },
  async read(request) {
    const queue = queueFromRequest(request);
    const { head, state } = await queue.read();
    return { head, ...WorkQueue.describe(state) };
  },
  async replay(request) {
    const text = readBoundedUTF8(request.log_path, LEDGER_BYTES, "resource_limit", "ledger_invalid");
    const state = WorkQueue.replayLog(text);
    return { head: null, ...WorkQueue.describe(state) };
  },
  async render(request) {
    const queue = queueFromRequest(request);
    const { state } = await queue.read();
    return { markdown: WorkQueue.renderPool(state, request.pool) };
  },
  async render_log(request) {
    const text = readBoundedUTF8(request.log_path, LEDGER_BYTES, "resource_limit", "ledger_invalid");
    const state = WorkQueue.replayLog(text);
    return { markdown: WorkQueue.renderPool(state, request.pool) };
  },
  async snapshot(request) {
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
  },
  async submit_work(request) {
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
  },
  async submit_graph(request) {
    const text = readBoundedUTF8(request.works_path, MAX_INPUT_JSON_BYTES, "resource_limit", "graph_invalid");
    const works = parseStrictJSON(text, { maxBytes: MAX_INPUT_JSON_BYTES });
    const queue = queueFromRequest(request);
    return queue.submit(request.actor, /** @type {any} */ works);
  },
  async cancel_work(request) {
    const queue = queueFromRequest(request);
    return queue.cancelWork(request.actor, request.work_ids, request.reason, { availableOnly: request.available_only });
  },
  async release(request) {
    const queue = queueFromRequest(request);
    return queue.release(request.actor, request.dispatch_id, request.reason, {
      default: request.max_attempts,
      pools: request.pool_max_attempts,
    });
  },
  async checkpoint(request) {
    const queue = queueFromRequest(request);
    return queue.checkpoint(request.actor, request.minimum_lines);
  },
};

/**
 * Validate and dispatch one work queue CLI request.
 * @param {unknown} request
 * @returns {Promise<Record<string, any>>}
 */
async function workQueueCLI(request) {
  if (!request || typeof request !== "object" || Array.isArray(request)) {
    throw queueError("request_invalid", "unsupported work queue operation");
  }
  /** @type {Record<string, any>} */
  const req = request;
  if (typeof req.op !== "string" || !Object.hasOwn(HANDLERS, req.op)) {
    throw queueError("request_invalid", "unsupported work queue operation");
  }
  closed(req, ...fields(`runtime.${req.op}`), "runtime request", "request_invalid");
  return HANDLERS[req.op](req);
}

if (require.main === module) {
  (async () => {
    try {
      const raw = fs.readFileSync(0, "utf8");
      const request = parseStrictJSON(raw);
      const result = await workQueueCLI(request);
      process.stdout.write(canonical({ result }) + "\n");
    } catch (error) {
      const { code, message } = errorParts(error);
      process.stdout.write(canonical({ error: { code, message } }) + "\n");
      process.exitCode = 1;
    }
  })();
}

module.exports = { workQueueCLI };
