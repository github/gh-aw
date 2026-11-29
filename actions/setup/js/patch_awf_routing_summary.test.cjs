// @ts-check

import { afterEach, beforeEach, describe, expect, it } from "vitest";
const fs = require("fs");
const os = require("os");
const path = require("path");
const { patchAWFRoutingSummary } = require("./patch_awf_routing_summary.cjs");

describe("patchAWFRoutingSummary", () => {
  let tempDir;
  let configPath;

  /** @param {unknown} config */
  const writeConfig = config => fs.writeFileSync(configPath, JSON.stringify(config));
  const readRaw = () => fs.readFileSync(configPath, "utf8");

  beforeEach(() => {
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "patch-awf-routing-"));
    configPath = path.join(tempDir, "awf-config.json");
  });

  afterEach(() => {
    fs.rmSync(tempDir, { recursive: true, force: true });
  });

  it("sets adaptiveSummaryFile from the verified summary path and keeps a trailing newline", () => {
    writeConfig({ apiProxy: { routing: { endpoints: ["/responses"] } }, other: 1 });

    expect(patchAWFRoutingSummary(configPath, "  /tmp/summary.json \n")).toBe(true);

    const raw = readRaw();
    expect(raw.endsWith("\n")).toBe(true);
    expect(JSON.parse(raw)).toEqual({
      apiProxy: { routing: { endpoints: ["/responses"], adaptiveSummaryFile: "/tmp/summary.json" } },
      other: 1,
    });
  });

  it("removes adaptiveSummaryFile when no safe summary was written", () => {
    writeConfig({ apiProxy: { routing: { adaptiveSummaryFile: "${RUNNER_TEMP}/x.json", endpoints: [] } } });

    expect(patchAWFRoutingSummary(configPath, "   ")).toBe(true);

    expect(JSON.parse(readRaw())).toEqual({ apiProxy: { routing: { endpoints: [] } } });
  });

  it("treats an undefined summary path as empty", () => {
    writeConfig({ apiProxy: { routing: { adaptiveSummaryFile: "x" } } });
    const previous = process.env.GH_AW_ROUTING_SUMMARY_FILE;
    delete process.env.GH_AW_ROUTING_SUMMARY_FILE;
    try {
      expect(patchAWFRoutingSummary(configPath)).toBe(true);
    } finally {
      if (previous !== undefined) process.env.GH_AW_ROUTING_SUMMARY_FILE = previous;
    }
    expect(JSON.parse(readRaw())).toEqual({ apiProxy: { routing: {} } });
  });

  it("reads the summary path from GH_AW_ROUTING_SUMMARY_FILE by default", () => {
    writeConfig({ apiProxy: { routing: {} } });
    const previous = process.env.GH_AW_ROUTING_SUMMARY_FILE;
    process.env.GH_AW_ROUTING_SUMMARY_FILE = "/tmp/from-env.json";
    try {
      patchAWFRoutingSummary(configPath);
    } finally {
      if (previous === undefined) delete process.env.GH_AW_ROUTING_SUMMARY_FILE;
      else process.env.GH_AW_ROUTING_SUMMARY_FILE = previous;
    }
    expect(JSON.parse(readRaw()).apiProxy.routing.adaptiveSummaryFile).toBe("/tmp/from-env.json");
  });

  it("leaves configs without apiProxy.routing untouched", () => {
    const original = JSON.stringify({ apiProxy: { enabled: true } });
    fs.writeFileSync(configPath, original);

    expect(patchAWFRoutingSummary(configPath, "/tmp/summary.json")).toBe(false);

    expect(readRaw()).toBe(original);
  });

  it("throws when the config path is missing or the file is not valid JSON", () => {
    expect(() => patchAWFRoutingSummary("", "/tmp/s.json")).toThrow("AWF config path is required");
    fs.writeFileSync(configPath, "{not json");
    expect(() => patchAWFRoutingSummary(configPath, "/tmp/s.json")).toThrow(/Failed to parse AWF config file/);
  });
});
