// @ts-check
import { describe, expect, it } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const { STEPS, main } = require("./work_queue_step.cjs");
const { ENUMS } = require("./work_queue_runtime_schema.cjs");

/** A runtime whose core records failures and whose close is counted. */
function fakeRuntime() {
  const failed = /** @type {string[]} */ [];
  const runtime = { core: { setFailed: (/** @type {string} */ message) => failed.push(message) }, closed: 0, close: () => runtime.closed++ };
  return { runtime, failed };
}

describe("work_queue_step main", () => {
  it("lists exactly the generated step names", () => {
    expect(Object.keys(STEPS).sort()).toEqual([...ENUMS.StepName].sort());
  });

  it.each([
    ["nope", {}, 'unknown work queue step "nope"'],
    ["toString", {}, 'unknown work queue step "toString"'],
    ["backoff", { requireAssignment: true }, 'unknown work queue step option "requireAssignment"'],
    ["summary", { projectIssues: true }, 'unknown work queue step option "projectIssues"'],
  ])("rejects %s %j", async (name, options, message) => {
    const { runtime, failed } = fakeRuntime();
    await expect(main(name, options, /** @type {any} */ runtime)).resolves.toBe(1);
    expect(failed).toEqual([message]);
    expect(runtime.closed).toBe(1);
  });

  it("reports a step failure through setFailed and resolves 1 (Go runStep)", async () => {
    const { runtime, failed } = fakeRuntime();
    const original = STEPS.summary.run;
    try {
      // @ts-ignore test override of a frozen table entry's member
      STEPS.summary.run = async () => {
        throw new Error("it broke");
      };
      await expect(main("summary", { snapshot: "x" }, /** @type {any} */ runtime)).resolves.toBe(1);
    } finally {
      // @ts-ignore restore
      STEPS.summary.run = original;
    }
    expect(failed).toEqual(["it broke"]);
    expect(runtime.closed).toBe(1);
  });

  it("resolves 0 on success and 1 when the step reported its own errors", async () => {
    const { runtime, failed } = fakeRuntime();
    const original = STEPS.terminate.run;
    try {
      // @ts-ignore test override
      STEPS.terminate.run = async () => undefined;
      await expect(main("terminate", {}, /** @type {any} */ runtime)).resolves.toBe(0);
      // @ts-ignore test override
      STEPS.terminate.run = async () => 1;
      await expect(main("terminate", {}, /** @type {any} */ runtime)).resolves.toBe(1);
    } finally {
      // @ts-ignore restore
      STEPS.terminate.run = original;
    }
    expect(failed).toEqual([]);
    expect(runtime.closed).toBe(2);
  });
});
