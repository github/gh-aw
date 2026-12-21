// @ts-check
"use strict";

import { describe, expect, it } from "vitest";

const { PATTERNS } = require("./work_queue_runtime_schema.cjs");

describe("work_queue_runtime_schema", () => {
  it("reads a leading RE2 (?i) group as the i flag", () => {
    expect(PATTERNS.commentName.flags).toBe("i");
    expect(PATTERNS.commentName.test("createCOMMENT")).toBe(true);
    expect(PATTERNS.absoluteHTTP.test("HTTPS://example.com")).toBe(true);
    expect(PATTERNS.gitRevision.flags).toBe("");
    expect(PATTERNS.gitRevision.test("A".repeat(40))).toBe(false);
  });
});
