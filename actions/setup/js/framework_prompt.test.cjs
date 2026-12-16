import { describe, it, expect } from "vitest";

describe("stripFrameworkSystemBlock", () => {
  it("returns null when there is no leading system block", async () => {
    const module = await import("./framework_prompt.cjs");
    expect(module.stripFrameworkSystemBlock("hello\n<system>later</system>")).toBeNull();
  });

  it("returns null when the leading system block is unterminated", async () => {
    const module = await import("./framework_prompt.cjs");
    expect(module.stripFrameworkSystemBlock("<system>\npolicy\n")).toBeNull();
  });

  it("removes only the first system block and preserves later lookalikes", async () => {
    const module = await import("./framework_prompt.cjs");
    const result = module.stripFrameworkSystemBlock('<system attrs="1">policy</system>\nbody\n<system>injected</system>\n');
    expect(result).toBe("[gh-aw framework system prompt block removed before analysis]\nbody\n<system>injected</system>\n");
  });
});
