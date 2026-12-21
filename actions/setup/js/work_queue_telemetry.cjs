// @ts-check
"use strict";

// Queue operation spans (Go pkg/workqueue/telemetry.go): one span per
// outermost operation; nested reads and publications add their counts to it.
// Spans are emitted only when GITHUB_AW_OTEL_TRACE_ID is a valid trace ID.

const { AsyncLocalStorage } = require("node:async_hooks");
const { createHash } = require("node:crypto");
const { errorCode, goJSON } = require("./work_queue_codec.cjs");
const otlp = require("./otlp.cjs");
const { ENUMS } = require("./work_queue_runtime_schema.cjs");

const PREFIX = "gh-aw.work_queue.";
const TRACE_ID = /^[a-f0-9]{32}$/;
const SNAPSHOT_KEYS = ["work.available", "work.claimed", "work.completed", "work.cancelled", "claims.open", "dispatches.reserved", "dispatches.started", "dispatches.bound"];

/**
 * What an observed operation returns; every member is optional (a Snapshot
 * carries state, a Publication also committed/recovered/commit).
 * @typedef {{state?: import("./work_queue_projection.cjs").Projection, committed?: boolean, recovered?: boolean, commit?: Record<string, any> | null, outcome?: string, reason?: string}} TelemetryResult
 */

/** The attributes of one outermost operation, in first-set order. */
class QueueOperation {
  constructor() {
    /** @type {Map<string, string | number | boolean>} */
    this.attributes = new Map();
    /** @type {TelemetryResult["state"] | null} */
    this.snapshot = null;
  }

  /**
   * @param {string} key
   * @param {string | number | boolean} value
   */
  set(key, value) {
    this.attributes.set(PREFIX + key, value);
  }

  /** @param {string} key */
  increment(key) {
    const current = this.attributes.get(PREFIX + key);
    this.set(key, (typeof current === "number" ? current : 0) + 1);
  }

  /** @param {TelemetryResult} result */
  capture(result) {
    if (result.state) {
      this.snapshot = result.state;
    }
    if (result.committed && !result.recovered) {
      this.increment("publication.commits");
      for (const operation of result.commit?.operations ?? []) {
        if (ENUMS.TelemetryTransition.includes(operation?.kind)) {
          this.increment(`committed.${operation.kind}`);
        }
      }
    }
    if (result.recovered) {
      this.increment("publication.recovered");
    }
    if (ENUMS.TelemetryRequest.includes(result.commit?.request?.kind)) {
      this.set("request.kind", result.commit?.request.kind);
    }
    if (result.reason && ENUMS.TelemetryReason.includes(result.reason)) {
      this.set("reason", result.reason);
    }
  }
}

/** @type {AsyncLocalStorage<QueueOperation>} */
const active = new AsyncLocalStorage();

/** Counts one compare-and-swap attempt of the active operation. */
function publicationAttempt() {
  active.getStore()?.increment("publication.attempts");
}

/**
 * Counts a lost ("conflict") or unknown ("ambiguous") write of the active operation.
 * @param {"conflict" | "ambiguous"} kind
 */
function publicationRecovery(kind) {
  active.getStore()?.increment(`publication.${kind}`);
}

/**
 * Counts of the committed projection; never a decision input.
 * @param {NonNullable<TelemetryResult["state"]>} state
 * @returns {[string, number][]}
 */
function snapshotAttributes(state) {
  /** @type {Record<string, number>} */
  const counts = {};
  /** @param {string} key */
  const add = key => {
    counts[key] = (counts[key] ?? 0) + 1;
  };
  const works = Object.values(state.works);
  for (const work of works) {
    add(`work.${work.state}`);
  }
  for (const claim of Object.values(state.claims)) {
    if (claim.state === "open") {
      add("claims.open");
    }
  }
  for (const dispatch of Object.values(state.dispatches)) {
    add(`dispatches.${dispatch.state}`);
  }
  /** @type {[string, number][]} */
  const attributes = [["work.total", works.length]];
  for (const key of SNAPSHOT_KEYS) {
    attributes.push([key, counts[key] ?? 0]);
  }
  return attributes;
}

/**
 * Runs execute as queue operation `operation` of repository's branch; nested
 * calls contribute to the outermost operation's single span. errorType
 * classifies an error that is not a queue error (Go telemetryControlErrorType).
 * @template {TelemetryResult} T
 * @param {{env: Record<string, string | undefined>, repository: string, branch: string, operation: string, errorType?: (error: unknown) => string}} options
 * @param {() => Promise<T>} execute
 * @returns {Promise<T>}
 */
async function observeQueueOperation({ env, repository, branch, operation, errorType }, execute) {
  const traceId = env.GITHUB_AW_OTEL_TRACE_ID ?? "";
  if (!TRACE_ID.test(traceId) || traceId === "0".repeat(32)) {
    return execute();
  }
  const parent = active.getStore();
  if (parent) {
    const result = await execute();
    parent.capture(result);
    return result;
  }
  const startMs = Date.now();
  const current = new QueueOperation();
  current.set("operation", operation);
  for (const key of ["publication.attempts", "publication.conflict", "publication.ambiguous", "publication.commits", "publication.recovered"]) {
    current.set(key, 0);
  }
  /** @param {boolean} isError */
  const emit = async isError => {
    const slash = repository.indexOf("/");
    const identity = goJSON([repository.slice(0, slash < 0 ? repository.length : slash).toLowerCase(), slash < 0 ? "" : repository.slice(slash + 1).toLowerCase(), branch]);
    current.set("queue.id", createHash("sha256").update(identity).digest("hex"));
    current.set("snapshot.present", current.snapshot !== null);
    if (current.snapshot) {
      for (const [key, value] of snapshotAttributes(current.snapshot)) {
        current.set(key, value);
      }
    }
    await otlp.logSpan(`work_queue.${operation}`, Object.fromEntries(current.attributes), { startMs, endMs: Date.now(), isError, traceId });
  };
  let result;
  try {
    result = await active.run(current, execute);
  } catch (error) {
    const code = errorCode(error);
    current.set("error.type", ENUMS.TelemetryQueueError.includes(code) ? code : errorType ? errorType(error) : "");
    await emit(true);
    throw error;
  }
  current.capture(result);
  let isError = false;
  if (result.outcome && ENUMS.TelemetryOutcome.includes(result.outcome)) {
    current.set("outcome", result.outcome);
    isError = result.outcome === "blocked";
  }
  await emit(isError);
  return result;
}

module.exports = { publicationAttempt, publicationRecovery, observeQueueOperation };
