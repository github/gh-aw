// @ts-check
import { afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
const runtimeModule = require("./work_queue_runtime.cjs");
const claim = require("./work_queue_claim.cjs");
const { authorizeWorkerClaim, withClaimExecution, withClaimEffectClients } = require("./work_queue_client.cjs");
const { workerQueue } = require("./work_queue_client.test_helpers.cjs");

describe("work_queue_client", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("shares the store pool across calls and closes it on pass failure", async () => {
    const { assignment } = workerQueue();
    const claim_handle = assignment.claims[0].handle;
    vi.stubGlobal("github", {});
    const pool = { openStore: vi.fn(), close: vi.fn() };
    vi.spyOn(require("./work_queue_git_store.cjs"), "createGitStorePool").mockReturnValue(pool);
    const create = vi.spyOn(runtimeModule, "createRuntime");
    vi.spyOn(claim, "claimAuthorize").mockResolvedValueOnce({ authorized: true }).mockRejectedValueOnce(new Error("cancelled"));
    const run = () => authorizeWorkerClaim({ assignment, message: {}, github: {} });
    await expect(
      withClaimExecution({ assignment, claim_handle }, () =>
        withClaimEffectClients({ claim_handle }, async () => {
          await run();
          await run();
        })
      )
    ).rejects.toThrow("cancelled");
    expect(create.mock.calls.slice(-2).map(([options]) => options.openStore)).toEqual([pool.openStore, pool.openStore]);
    const [first, second] = create.mock.calls.slice(-2).map(([options]) => options.ledger);
    expect(first).toEqual({ previous: undefined });
    expect(second).toBe(first);
    expect(pool.close).toHaveBeenCalledTimes(1);
  });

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
