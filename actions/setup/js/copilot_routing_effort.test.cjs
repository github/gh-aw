import { describe, it, expect } from "vitest";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const { ROUTING_REASONING_EFFORTS, isRoutingReasoningEffort, resolveRoutingReasoningEffort } = require("./copilot_routing_effort.cjs");

describe("copilot_routing_effort.cjs", () => {
  it("documents the expected Copilot CLI --reasoning-effort values for manual sync", () => {
    // Manually verify against `copilot --help` when updating the pinned CLI version.
    expect(ROUTING_REASONING_EFFORTS).toEqual(["none", "minimal", "low", "medium", "high", "xhigh", "max"]);
    expect(Object.isFrozen(ROUTING_REASONING_EFFORTS)).toBe(true);
  });

  it("rejects unknown efforts", () => {
    expect(isRoutingReasoningEffort("extreme")).toBe(false);
    expect(isRoutingReasoningEffort("")).toBe(false);
    expect(isRoutingReasoningEffort(undefined)).toBe(false);
  });

  it.each(["none", "minimal", "low", "medium", "high", "xhigh", "max"])("forwards %s to the SDK session when routing is enabled", effort => {
    expect(resolveRoutingReasoningEffort({ GH_AW_MODEL_ROUTING: "1", GH_AW_COPILOT_ROUTING_EFFORT: effort })).toBe(effort);
  });

  it.each(["none", "minimal", "low", "medium", "high", "xhigh", "max"])("forwards %s to the SDK session when tier selector is active", effort => {
    expect(resolveRoutingReasoningEffort({ GH_AW_COPILOT_TIER_EFFORT: "1", GH_AW_COPILOT_ROUTING_EFFORT: effort })).toBe(effort);
  });

  it("does not forward an effort when routing is disabled or the effort is unknown or unset", () => {
    expect(resolveRoutingReasoningEffort({ GH_AW_COPILOT_ROUTING_EFFORT: "max" })).toBeUndefined();
    expect(resolveRoutingReasoningEffort({ GH_AW_MODEL_ROUTING: "1", GH_AW_COPILOT_ROUTING_EFFORT: "extreme" })).toBeUndefined();
    expect(resolveRoutingReasoningEffort({ GH_AW_MODEL_ROUTING: "1" })).toBeUndefined();
  });
});
