// @ts-check
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import fs from "fs";
import path from "path";
import { createAppendFunction, validateCollectedArtifactOutput } from "./safe_outputs_append.cjs";
import { main as collectOutputs } from "./collect_ndjson_output.cjs";

describe("safe_outputs_append", () => {
  let testOutputFile;
  let appendFn;

  beforeEach(() => {
    // Use unique path for each test
    const testId = Math.random().toString(36).substring(7);
    testOutputFile = path.resolve(`.test-safe-outputs-append-${testId}/outputs.jsonl`);

    const outputDir = path.dirname(testOutputFile);
    fs.mkdirSync(outputDir, { recursive: true });

    appendFn = createAppendFunction(testOutputFile);
  });

  afterEach(() => {
    // Clean up test files
    try {
      if (fs.existsSync(testOutputFile)) {
        fs.unlinkSync(testOutputFile);
      }
      const testDir = path.dirname(testOutputFile);
      if (fs.existsSync(testDir)) {
        fs.rmSync(testDir, { recursive: true, force: true });
      }
    } catch (error) {
      // Ignore cleanup errors
    }
  });

  describe("createAppendFunction", () => {
    it("should append entry to output file", () => {
      const entry = {
        type: "test-type",
        data: "test-data",
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const lines = content.trim().split("\n");
      expect(lines).toHaveLength(1);

      const parsedEntry = JSON.parse(lines[0]);
      expect(parsedEntry).toEqual({
        type: "test_type",
        data: "test-data",
      });
    });

    it("should normalize dashes to underscores in type", () => {
      const entry = {
        type: "create-pull-request",
        title: "Test PR",
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const parsedEntry = JSON.parse(content.trim());
      expect(parsedEntry.type).toBe("create_pull_request");
    });

    it("should append multiple entries", () => {
      const entries = [
        { type: "type-1", data: "data-1" },
        { type: "type-2", data: "data-2" },
        { type: "type-3", data: "data-3" },
      ];

      entries.forEach(entry => appendFn(entry));

      const content = fs.readFileSync(testOutputFile, "utf8");
      const lines = content.trim().split("\n");
      expect(lines).toHaveLength(3);

      const parsedEntries = lines.map(line => JSON.parse(line));
      expect(parsedEntries[0].type).toBe("type_1");
      expect(parsedEntries[1].type).toBe("type_2");
      expect(parsedEntries[2].type).toBe("type_3");
    });

    it("should preserve entry fields", () => {
      const entry = {
        type: "upload-asset",
        path: "/test/file.png",
        sha: "abc123",
        size: 1024,
        url: "https://example.com/file.png",
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const parsedEntry = JSON.parse(content.trim());
      expect(parsedEntry).toEqual({
        type: "upload_asset",
        path: "/test/file.png",
        sha: "abc123",
        size: 1024,
        url: "https://example.com/file.png",
      });
    });

    it("should throw error when output file is not configured", () => {
      const badAppendFn = createAppendFunction("");
      const entry = { type: "test", data: "test" };

      expect(() => badAppendFn(entry)).toThrow("No output file configured");
    });

    it("should throw error when write fails", () => {
      // Create a directory where the file should be (will cause write to fail)
      fs.mkdirSync(testOutputFile, { recursive: true });

      const entry = { type: "test", data: "test" };

      expect(() => appendFn(entry)).toThrow("Failed to write to output file");

      // Clean up the directory
      fs.rmSync(testOutputFile, { recursive: true, force: true });
    });

    it("should handle entries with nested objects", () => {
      const entry = {
        type: "complex-type",
        nested: {
          field1: "value1",
          field2: { subfield: "value2" },
        },
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const parsedEntry = JSON.parse(content.trim());
      expect(parsedEntry.nested).toEqual({
        field1: "value1",
        field2: { subfield: "value2" },
      });
    });

    it("should handle entries with arrays", () => {
      const entry = {
        type: "array-type",
        items: ["item1", "item2", "item3"],
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const parsedEntry = JSON.parse(content.trim());
      expect(parsedEntry.items).toEqual(["item1", "item2", "item3"]);
    });

    it("should create file if it doesn't exist", () => {
      expect(fs.existsSync(testOutputFile)).toBe(false);

      const entry = { type: "test", data: "test" };
      appendFn(entry);

      expect(fs.existsSync(testOutputFile)).toBe(true);
    });

    it("should append to existing file", () => {
      // Write initial entry
      fs.writeFileSync(testOutputFile, JSON.stringify({ type: "initial", data: "initial" }) + "\n");

      // Append new entry
      const entry = { type: "new", data: "new" };
      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const lines = content.trim().split("\n");
      expect(lines).toHaveLength(2);
    });

    it.each(["artifact-first", "artifact-last"])("enforces the complete envelope at the boundary: %s", order => {
      const artifact = { type: "create_pull_request_artifact", content: "é" };
      const other = { type: "add_comment", body: "" };
      const items = order === "artifact-first" ? [artifact, other] : [other, artifact];
      const base = Buffer.byteLength(JSON.stringify({ items, errors: [] }));
      other.body = "x".repeat(1048576 - base);

      appendFn(items[0]);
      appendFn(items[1]);
      const before = fs.readFileSync(testOutputFile, "utf8");
      expect(Buffer.byteLength(JSON.stringify({ items: before.trim().split("\n").map(JSON.parse), errors: [] }))).toBe(1048576);
      expect(() => appendFn({ type: "noop", message: "x" })).toThrow("1 MiB");
      expect(fs.readFileSync(testOutputFile, "utf8")).toBe(before);
    });

    it.each(["artifact-first", "artifact-last"])("rejects a one-byte envelope overflow: %s", order => {
      const artifact = { type: "create_pull_request_artifact", content: "ok" };
      const other = { type: "add_comment", body: "" };
      const items = order === "artifact-first" ? [artifact, other] : [other, artifact];
      other.body = "x".repeat(1048577 - Buffer.byteLength(JSON.stringify({ items, errors: [] })));
      appendFn(items[0]);
      const before = fs.readFileSync(testOutputFile, "utf8");
      expect(() => appendFn(items[1])).toThrow("1 MiB");
      expect(fs.readFileSync(testOutputFile, "utf8")).toBe(before);
    });

    it("accounts for JSON escape expansion without changing the existing queue on overflow", () => {
      const artifact = { type: "create_pull_request_artifact", content: "ok" };
      appendFn(artifact);
      const before = fs.readFileSync(testOutputFile, "utf8");
      const other = { type: "add_comment", body: "\u0001".repeat(170000) };
      expect(Buffer.byteLength(other.body)).toBeLessThan(1048576);
      const envelopeSize = () => Buffer.byteLength(JSON.stringify({ items: [artifact, other], errors: [] }));
      other.body += "x".repeat(1048576 - envelopeSize());
      expect(envelopeSize()).toBe(1048576);
      appendFn(other);
      const atLimit = fs.readFileSync(testOutputFile, "utf8");
      expect(atLimit.startsWith(before)).toBe(true);
      expect(() => appendFn({ type: "noop", message: "\u0001" })).toThrow("1 MiB");
      expect(fs.readFileSync(testOutputFile, "utf8")).toBe(atLimit);
      fs.writeFileSync(testOutputFile, before);
      other.body += "x";
      expect(envelopeSize()).toBe(1048577);
      expect(() => appendFn(other)).toThrow("1 MiB");
      expect(fs.readFileSync(testOutputFile, "utf8")).toBe(before);
    });

    it("rejects an artifact that exceeds the envelope when appended to existing entries", () => {
      const other = { type: "add_comment", body: "x".repeat(1048540) };
      appendFn(other);
      const before = fs.readFileSync(testOutputFile, "utf8");
      expect(() => appendFn({ type: "create-pull-request-artifact", content: "test" })).toThrow("1 MiB");
      expect(fs.readFileSync(testOutputFile, "utf8")).toBe(before);
    });

    it.each(["artifact-first", "artifact-last"])("rejects malformed queued records with artifacts: %s", order => {
      const artifact = { type: "create_pull_request_artifact", content: "ok" };
      if (order === "artifact-first") appendFn(artifact);
      fs.appendFileSync(testOutputFile, " \nnot-json\n");
      const before = fs.readFileSync(testOutputFile, "utf8");
      expect(() => appendFn(order === "artifact-first" ? { type: "noop" } : artifact)).toThrow("1 MiB");
      expect(fs.readFileSync(testOutputFile, "utf8")).toBe(before);
    });

    it("allows blank queued lines with artifacts", () => {
      fs.writeFileSync(testOutputFile, " \n\t\n");
      expect(() => appendFn({ type: "create_pull_request_artifact", content: "ok" })).not.toThrow();
    });

    it("includes the collector-added continuation timestamp", () => {
      const artifact = { type: "create_pull_request_artifact", content: "ok" };
      const continuation = { type: "request_continuation", message: "" };
      const projected = { items: [artifact, { ...continuation, timestamp: "2000-01-01T00:00:00.000Z" }], errors: [] };
      continuation.message = "x".repeat(1048576 - Buffer.byteLength(JSON.stringify(projected)));
      appendFn(artifact);
      appendFn(continuation);
      expect(() => appendFn({ type: "noop" })).toThrow("1 MiB");
    });

    it("accounts for configured collector-added workflow names and safe-job defaults", () => {
      const configPath = path.join(path.dirname(testOutputFile), "config.json");
      const previous = process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH;
      fs.writeFileSync(configPath, JSON.stringify({ dispatch_workflow: { workflows: ["deploy"] }, custom_job: { inputs: { result: { default: "success" } } } }));
      process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = configPath;
      try {
        const artifact = { type: "create_pull_request_artifact", content: "" };
        const dispatch = { type: "dispatch_workflow" };
        const job = { type: "custom_job" };
        const projected = { items: [artifact, { ...dispatch, workflow_name: "deploy" }, { ...job, result: "success" }], errors: [] };
        artifact.content = "x".repeat(1048576 - Buffer.byteLength(JSON.stringify(projected)));
        appendFn(artifact);
        appendFn(dispatch);
        appendFn(job);
        expect(() => appendFn({ type: "noop" })).toThrow("1 MiB");
      } finally {
        if (previous === undefined) delete process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH;
        else process.env.GH_AW_SAFE_OUTPUTS_CONFIG_PATH = previous;
      }
    });

    it("does not impose the artifact limit on ordinary outputs", () => {
      appendFn({ type: "add_comment", body: "x".repeat(65536) });
      appendFn({ type: "noop", message: "done" });
      expect(fs.readFileSync(testOutputFile, "utf8").trim().split("\n")).toHaveLength(2);
    });

    it("checks all actual collector-added fields without limiting ordinary outputs", () => {
      const output = { items: [{ type: "create_pull_request_artifact", content: "" }], errors: ["é"], rejectedReviewOutputs: [] };
      const base = Buffer.byteLength(JSON.stringify(output));
      output.items[0].content = "x".repeat(1048576 - base);
      expect(() => validateCollectedArtifactOutput(output)).not.toThrow();
      output.errors.push("extra");
      expect(() => validateCollectedArtifactOutput(output)).toThrow("1 MiB");
      output.items[0].type = "add_comment";
      expect(() => validateCollectedArtifactOutput(output)).not.toThrow();
    });

    it("fails collection before publication if normalization expands the artifact batch", async () => {
      const configPath = path.join(path.dirname(testOutputFile), "config.json");
      const staleOutputPath = path.join(path.dirname(testOutputFile), "agent_output.json");
      fs.writeFileSync(staleOutputPath, JSON.stringify({ items: [{ type: "create_pull_request_artifact", content: "stale" }], errors: [] }));
      fs.writeFileSync(configPath, JSON.stringify({ create_pull_request_artifact: { inputs: { content: { default: "x".repeat(1048576) } } } }));
      fs.writeFileSync(testOutputFile, JSON.stringify({ type: "create_pull_request_artifact" }) + "\n");
      const core = { info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn(), exportVariable: vi.fn() };
      const previousCore = global.core;
      global.core = core;
      const writeSpy = vi.spyOn(fs, "writeFileSync").mockImplementation(() => {
        throw new Error("collector unexpectedly attempted to write output");
      });
      const remove = fs.rmSync;
      const removeSpy = vi.spyOn(fs, "rmSync").mockImplementation((target, options) => {
        expect(path.basename(String(target))).toBe("agent_output.json");
        remove(staleOutputPath, options);
      });
      const open = fs.openSync;
      const openSpy = vi.spyOn(fs, "openSync").mockImplementation((target, ...args) => {
        if (String(target).endsWith("/agent_output.json")) throw Object.assign(new Error("not found"), { code: "ENOENT" });
        return Reflect.apply(open, fs, [target, ...args]);
      });
      vi.stubEnv("GH_AW_SAFE_OUTPUTS", testOutputFile);
      vi.stubEnv("GH_AW_SAFE_OUTPUTS_CONFIG_PATH", configPath);
      vi.stubEnv("GH_AW_VALIDATION_CONFIG_PATH", path.join(path.dirname(testOutputFile), "missing-validation.json"));
      try {
        await expect(collectOutputs()).rejects.toThrow("1 MiB");
        expect(core.setFailed).toHaveBeenCalled();
        expect(core.exportVariable).not.toHaveBeenCalled();
        expect(removeSpy).toHaveBeenCalledOnce();
        expect(fs.existsSync(staleOutputPath)).toBe(false);
      } finally {
        removeSpy.mockRestore();
        openSpy.mockRestore();
        writeSpy.mockRestore();
        global.core = previousCore;
        vi.unstubAllEnvs();
      }
    });

    it.skipIf(process.platform !== "linux").each([false, true])("keeps the output file owner-only: %s", existing => {
      if (existing) {
        fs.writeFileSync(testOutputFile, "existing\n");
        fs.chmodSync(testOutputFile, 0o666);
      }

      appendFn({ type: "private-output", data: true });

      expect(fs.statSync(testOutputFile).mode & 0o777).toBe(0o600);
    });

    it.skipIf(process.platform !== "linux")("does not follow a symlink when appending output", () => {
      const target = `${testOutputFile}.target`;
      fs.writeFileSync(target, "untouched\n");
      fs.symlinkSync(target, testOutputFile);
      try {
        expect(() => appendFn({ type: "private-output", data: true })).toThrow("Failed to write to output file");
        expect(fs.readFileSync(target, "utf8")).toBe("untouched\n");
      } finally {
        fs.unlinkSync(target);
      }
    });

    it("should write single-line JSON without formatting (JSONL format)", () => {
      // Test that JSON is written as a single line, not formatted/pretty-printed
      const entry = {
        type: "complex-type",
        nested: {
          field1: "value1",
          field2: { subfield: "value2" },
        },
        array: ["item1", "item2", "item3"],
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const lines = content.split("\n");

      // Should have exactly 2 lines: one JSON entry + one empty line from trailing \n
      expect(lines).toHaveLength(2);
      expect(lines[1]).toBe("");

      // The first line should be parseable JSON
      const parsed = JSON.parse(lines[0]);
      expect(parsed.type).toBe("complex_type");

      // Verify no internal newlines in the JSON (except the trailing one)
      const firstLine = lines[0];
      expect(firstLine).not.toContain("\n");
      expect(firstLine).not.toContain("\r");

      // Verify the line doesn't have indentation (which would indicate formatting)
      expect(firstLine).not.toMatch(/\n\s+/);
    });

    it("should handle entries with string fields containing newlines", () => {
      // Test that even if entry data contains newlines, the JSON line itself remains single-line
      const entry = {
        type: "text-with-newlines",
        message: "Line 1\nLine 2\nLine 3",
        description: "Multi-line\r\ntext\r\nhere",
      };

      appendFn(entry);

      const content = fs.readFileSync(testOutputFile, "utf8");
      const lines = content.split("\n");

      // Should have exactly 2 lines: one JSON entry + one empty line from trailing \n
      // The newlines in the data should be escaped in JSON, not literal
      expect(lines).toHaveLength(2);
      expect(lines[1]).toBe("");

      // The JSON should be parseable and preserve the newlines in the data
      const parsed = JSON.parse(lines[0]);
      expect(parsed.message).toBe("Line 1\nLine 2\nLine 3");
      expect(parsed.description).toBe("Multi-line\r\ntext\r\nhere");

      // Verify the line contains escaped newlines, not literal ones
      expect(lines[0]).toContain("\\n");
      expect(lines[0]).not.toContain("\nLine 2"); // Should not have literal newline
    });
  });
});
