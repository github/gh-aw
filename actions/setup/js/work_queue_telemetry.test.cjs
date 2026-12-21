// @ts-check
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "module";
import { createHash } from "node:crypto";

const require = createRequire(import.meta.url);
const otlp = require("./otlp.cjs");
const { goJSON, queueError } = require("./work_queue_codec.cjs");
const { observeQueueOperation, publicationAttempt, publicationRecovery } = require("./work_queue_telemetry.cjs");

const TRACE_ID = "0123456789abcdef0123456789abcdef";
const P = "gh-aw.work_queue.";

/** @type {import("vitest").MockInstance} */
let logSpan;
beforeEach(() => {
  logSpan = vi.spyOn(otlp, "logSpan").mockResolvedValue(undefined);
});
afterEach(() => {
  vi.restoreAllMocks();
});

/**
 * @param {() => Promise<any>} execute
 * @param {Record<string, any>} [options]
 */
function observe(execute, options = {}) {
  return observeQueueOperation({ env: { GITHUB_AW_OTEL_TRACE_ID: TRACE_ID }, repository: "Octo/Repo", branch: "work-queue", operation: "publish", ...options }, execute);
}

/** The attributes and options of the single emitted span. */
function span() {
  expect(logSpan).toHaveBeenCalledTimes(1);
  const [name, attributes, options] = logSpan.mock.calls[0];
  return { name, attributes, options };
}

const STATE = {
  works: { a: { state: "available" }, b: { state: "claimed" }, c: { state: "completed" }, d: { state: "available" } },
  claims: { c1: { state: "open" }, c2: { state: "closed" } },
  dispatches: { d1: { state: "reserved" }, d2: { state: "bound" } },
};

describe("observeQueueOperation", () => {
  it.each([
    ["unset", undefined],
    ["31 characters", TRACE_ID.slice(1)],
    ["uppercase hex", TRACE_ID.toUpperCase()],
    ["all zeros", "0".repeat(32)],
  ])("runs execute without a span when the trace ID is %s", async (_label, traceId) => {
    const execute = vi.fn(async () => ({ committed: true }));
    await expect(observeQueueOperation({ env: { GITHUB_AW_OTEL_TRACE_ID: traceId }, repository: "o/r", branch: "b", operation: "x" }, execute)).resolves.toEqual({ committed: true });
    expect(execute).toHaveBeenCalledTimes(1);
    expect(logSpan).not.toHaveBeenCalled();
  });

  it("emits one span for a committed publication", async () => {
    const result = { state: STATE, committed: true, commit: { request: { kind: "submit" }, operations: [{ kind: "Work" }, { kind: "Work" }, { kind: "Nope" }] } };
    await expect(observe(async () => result)).resolves.toBe(result);
    const { name, attributes, options } = span();
    expect(name).toBe("work_queue.publish");
    expect(options).toMatchObject({ isError: false, traceId: TRACE_ID });
    expect(attributes).toEqual({
      [`${P}operation`]: "publish",
      [`${P}publication.attempts`]: 0,
      [`${P}publication.conflict`]: 0,
      [`${P}publication.ambiguous`]: 0,
      [`${P}publication.commits`]: 1,
      [`${P}publication.recovered`]: 0,
      [`${P}committed.Work`]: 2,
      [`${P}request.kind`]: "submit",
      [`${P}queue.id`]: createHash("sha256")
        .update(goJSON(["octo", "repo", "work-queue"]))
        .digest("hex"),
      [`${P}snapshot.present`]: true,
      [`${P}work.total`]: 4,
      [`${P}work.available`]: 2,
      [`${P}work.claimed`]: 1,
      [`${P}work.completed`]: 1,
      [`${P}work.cancelled`]: 0,
      [`${P}claims.open`]: 1,
      [`${P}dispatches.reserved`]: 1,
      [`${P}dispatches.started`]: 0,
      [`${P}dispatches.bound`]: 1,
    });
  });

  it("reports no snapshot counts for a result without state", async () => {
    await observe(async () => ({ committed: true, commit: { request: { kind: "nope" }, operations: [] } }));
    const { attributes } = span();
    expect(attributes[`${P}snapshot.present`]).toBe(false);
    expect(attributes).not.toHaveProperty(`${P}work.total`);
    expect(attributes).not.toHaveProperty(`${P}request.kind`);
  });

  it("counts a recovered publication instead of a commit", async () => {
    await observe(async () => ({ committed: true, recovered: true, commit: { request: { kind: "finish" }, operations: [{ kind: "Completion" }] } }));
    const { attributes } = span();
    expect(attributes[`${P}publication.recovered`]).toBe(1);
    expect(attributes[`${P}publication.commits`]).toBe(0);
    expect(attributes).not.toHaveProperty(`${P}committed.Completion`);
  });

  it("folds nested operations and publication counters into the outermost span", async () => {
    publicationAttempt();
    publicationRecovery("conflict");
    await observe(async () => {
      publicationAttempt();
      publicationAttempt();
      publicationRecovery("conflict");
      publicationRecovery("ambiguous");
      const inner = await observe(async () => ({ committed: true, commit: { operations: [{ kind: "Claim" }] } }), { operation: "inner" });
      expect(inner.committed).toBe(true);
      return { state: STATE };
    });
    const { name, attributes } = span();
    expect(name).toBe("work_queue.publish");
    expect(attributes).toMatchObject({
      [`${P}operation`]: "publish",
      [`${P}publication.attempts`]: 2,
      [`${P}publication.conflict`]: 1,
      [`${P}publication.ambiguous`]: 1,
      [`${P}publication.commits`]: 1,
      [`${P}committed.Claim`]: 1,
    });
  });

  it.each([
    ["blocked", true, "blocked"],
    ["started", false, "started"],
    ["nope", false, undefined],
  ])("records outcome %s", async (outcome, isError, attribute) => {
    await observe(async () => ({ outcome }));
    const { attributes, options } = span();
    expect(attributes[`${P}outcome`]).toBe(attribute);
    expect(options.isError).toBe(isError);
  });

  it.each([
    ["no_work", "no_work"],
    ["nope", undefined],
  ])("records reason %s only when declared", async (reason, attribute) => {
    await observe(async () => ({ reason }));
    expect(span().attributes[`${P}reason`]).toBe(attribute);
  });

  it.each([
    ["a queue error", queueError("ledger_invalid", "bad ledger"), undefined, "ledger_invalid"],
    ["a classified error", new Error("boom"), () => "x", "x"],
    ["an unclassified error", new Error("boom"), undefined, ""],
  ])("records the error type of %s and rethrows it", async (_label, error, errorType, type) => {
    await expect(
      observe(
        async () => {
          throw error;
        },
        errorType ? { errorType } : {}
      )
    ).rejects.toBe(error);
    const { attributes, options } = span();
    expect(attributes[`${P}error.type`]).toBe(type);
    expect(options.isError).toBe(true);
  });

  it("identifies a repository without an owner separator", async () => {
    await observe(async () => ({}), { repository: "Solo" });
    expect(span().attributes[`${P}queue.id`]).toBe(
      createHash("sha256")
        .update(goJSON(["solo", "", "work-queue"]))
        .digest("hex")
    );
  });
});
