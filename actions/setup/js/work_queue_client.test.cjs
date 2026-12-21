// @ts-check
import { afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const runtimeModule = require("./work_queue_runtime.cjs");
const claim = require("./work_queue_claim.cjs");
const { authorizeWorkerClaim } = require("./work_queue_client.cjs");

describe("work_queue_client", () => {
  afterEach(() => vi.restoreAllMocks());

  it.each([
    ["resolves", () => Promise.resolve({ authorized: true }), { authorized: true }],
    ["rejects", () => Promise.reject(Object.assign(new Error("claim_cancelled: Claim is cancelled"), { code: "claim_cancelled" })), null],
  ])("closes the runtime of an in-process handler when the handler %s", async (_, outcome, expected) => {
    /** @type {any[]} */
    const runtimes = [];
    const create = runtimeModule.createRuntime;
    vi.spyOn(runtimeModule, "createRuntime").mockImplementation((/** @type {any} */ options) => {
      const runtime = create(options);
      vi.spyOn(runtime, "close");
      runtimes.push(runtime);
      return runtime;
    });
    vi.spyOn(claim, "claimAuthorize").mockImplementation(outcome);

    const call = authorizeWorkerClaim({ assignment: {}, message: {}, github: {} });
    if (expected) await expect(call).resolves.toEqual(expected);
    else await expect(call).rejects.toMatchObject({ code: "claim_cancelled" });

    expect(runtimes).toHaveLength(1);
    expect(runtimes[0].close).toHaveBeenCalledTimes(1);
  });
});
