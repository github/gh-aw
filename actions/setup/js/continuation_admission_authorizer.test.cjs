// @ts-check
import { afterEach, describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const protocol = require("./safe_output_authorization.cjs");
const { authorizeAdmission } = require("./continuation_admission_authorizer.cjs");

const WALL = Date.parse("2026-01-01T00:00:00Z");

describe("continuation_admission_authorizer", () => {
  afterEach(() => vi.restoreAllMocks());

  it.each([
    // 5 s pass on the deadline clock; the wall clock stands still.
    ["the authorization deadline", 60_000, protocol.TOTAL_TIMEOUT_MS - 5000],
    ["the decision expiry, measured on the protocol's UTC clock", 10_000, 10_000 - 5000 - protocol.MIN_VALIDITY_MS],
  ])("bounds remaining_validity_ms by %s using the injected clocks", async (_, validity, expected) => {
    let tick = 1000;
    const now = () => tick;
    const wallNow = () => WALL;
    vi.spyOn(protocol, "buildAuthorizationCaller").mockReturnValue(/** @type {any} */ {});
    vi.spyOn(protocol, "prepareInvocation").mockReturnValue(/** @type {any} */ {});
    const authorize = vi.spyOn(protocol, "authorizePreparedInvocation").mockImplementation(async () => {
      tick += 5000;
      return /** @type {any} */ { state: "allowed", expires_at: new Date(WALL + validity).toISOString() };
    });
    const evidencePath = path.join(fs.mkdtempSync(path.join(os.tmpdir(), "admission-")), "evidence.jsonl");

    const inputs = { artifact: { sha256: "0".repeat(64), index: 0 }, repository: "owner/repo", child: { work_id: "w" }, parent: { claim_id: "c", dispatch_id: "d" } };

    const result = await authorizeAdmission({ requirement: {}, inputs, handlerConfig: {}, config: { route: "r", maxDepth: 1 }, env: {}, authorization: { evidencePath, now, wallNow } });

    expect(result.remaining_validity_ms).toBe(expected);
    expect(authorize.mock.calls[0][0]).toMatchObject({ now, wallNow, evidencePath });
  });
});
