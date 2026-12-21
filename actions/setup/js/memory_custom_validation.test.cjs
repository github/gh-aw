import { describe, it, expect, afterEach, beforeEach, vi } from "vitest";
import childProcess from "child_process";
import fs from "fs";
import os from "os";
import path from "path";
import { clearValidationMarker, formatJSONFiles, getValidationMarkerPath, runCustomMemoryValidation, validateMemoryJSONSchemas, writeValidationMarker } from "./memory_custom_validation.cjs";
import { validateSchemaContract } from "./memory_schema_contract.cjs";
import schemaContractFixtures from "./memory_schema_contract.fixtures.json";

describe("memory_custom_validation", () => {
  let tempDir;

  beforeEach(() => {
    tempDir = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-memory-validation-test-"));
  });

  afterEach(() => {
    fs.rmSync(tempDir, { recursive: true, force: true });
    clearValidationMarker("repo", "default");
  });

  it("runs a successful validator with memory globals", () => {
    fs.writeFileSync(path.join(tempDir, "state.json"), JSON.stringify({ ok: true }));
    const result = runCustomMemoryValidation({
      script: `
        const state = JSON.parse(fs.readFileSync(path.join(memoryRoot, "state.json"), "utf8"));
        if (!state.ok || memoryKind !== "repo" || memoryId !== "default") throw new Error("bad context");
        console.log("domain ok");
      `,
      memoryDir: tempDir,
      memoryId: "default",
      kind: "repo",
      timeoutSeconds: 5,
    });

    expect(result.ok).toBe(true);
    expect(result.stdout).toContain("domain ok");
  });

  it("enforces the dreaming view budgets and shape in every persistence phase", () => {
    const workflow = fs.readFileSync(new URL("../../../.github/workflows/weekly-git-simulator-dreaming.md", import.meta.url), "utf8");
    const scriptStart = workflow.indexOf("      script: |\n");
    const scriptEnd = workflow.indexOf("\n  ledger:", scriptStart);
    expect(scriptStart).toBeGreaterThanOrEqual(0);
    expect(scriptEnd).toBeGreaterThan(scriptStart);
    const script = workflow
      .slice(scriptStart + "      script: |\n".length, scriptEnd)
      .split("\n")
      .map(line => (line.startsWith("        ") ? line.slice(8) : line))
      .join("\n");
    const review = {
      version: 1,
      source_hashes: { "git-sim-state.json": "a".repeat(64) },
      repository_files: { "pkg/workflow/repo_memory.go": "b".repeat(64) },
      reviewed_note_ids: ["persisted-note"],
      lesson_count: 1,
      signals: [],
    };
    const files = {
      "dreaming-index.md": "index\n",
      "dreaming-lessons.md": "### Lesson 1\nSupported, scoped lesson.\n",
      "dreaming-review.json": JSON.stringify(review),
    };
    const cases = [
      ["cold-start", {}, true],
      ["complete-view", files, true],
      ["partial-view", { "dreaming-index.md": "index" }, false],
      ["index-at-byte-limit", { ...files, "dreaming-index.md": "é".repeat(1024) }, true],
      ["index-over-byte-limit", { ...files, "dreaming-index.md": "é".repeat(1025) }, false],
      ["lessons-at-byte-limit", { ...files, "dreaming-lessons.md": `### Lesson 1\n${"x".repeat(12288 - 13)}` }, true],
      ["lessons-over-byte-limit", { ...files, "dreaming-lessons.md": `### Lesson 1\n${"x".repeat(12289 - 13)}` }, false],
      ["review-over-byte-limit", { ...files, "dreaming-review.json": `${JSON.stringify(review)}${" ".repeat(16384)}` }, false],
      ["malformed-review", { ...files, "dreaming-review.json": "{" }, false],
      ["too-many-lessons", { ...files, "dreaming-review.json": JSON.stringify({ ...review, lesson_count: 11 }) }, false],
      ["count-mismatch", { ...files, "dreaming-review.json": JSON.stringify({ ...review, lesson_count: 0 }) }, false],
      ["bad-hash", { ...files, "dreaming-review.json": JSON.stringify({ ...review, source_hashes: { "git-sim-state.json": "not-a-hash" } }) }, false],
      ["unsafe-path", { ...files, "dreaming-review.json": JSON.stringify({ ...review, repository_files: { "../secret": "a".repeat(64) } }) }, false],
      ["too-many-notes", { ...files, "dreaming-review.json": JSON.stringify({ ...review, reviewed_note_ids: Array.from({ length: 21 }, (_, index) => String(index)) }) }, false],
      ["too-many-sources", { ...files, "dreaming-review.json": JSON.stringify({ ...review, source_hashes: Object.fromEntries(Array.from({ length: 21 }, (_, index) => [String(index), "a".repeat(64)])) }) }, false],
      ["nonconsecutive-headings", { ...files, "dreaming-lessons.md": "### Lesson 2\n" }, false],
      [
        "ten-lessons",
        {
          ...files,
          "dreaming-lessons.md": Array.from({ length: 10 }, (_, index) => `### Lesson ${index + 1}\nScoped lesson.\n`).join(""),
          "dreaming-review.json": JSON.stringify({ ...review, lesson_count: 10 }),
        },
        true,
      ],
      [
        "review-at-byte-limit",
        {
          ...files,
          "dreaming-review.json": `${JSON.stringify(review)}${" ".repeat(16384 - Buffer.byteLength(JSON.stringify(review)))}`,
        },
        true,
      ],
    ];

    for (const phase of ["baseline", "upload", "push"]) {
      for (const [name, caseFiles, expected] of cases) {
        const memoryDir = path.join(tempDir, `${phase}-${name}`);
        fs.mkdirSync(memoryDir);
        for (const [file, contents] of Object.entries(caseFiles)) {
          fs.writeFileSync(path.join(memoryDir, file), contents);
        }
        const result = runCustomMemoryValidation({
          script,
          memoryDir,
          kind: "repo",
          phase,
          timeoutSeconds: 5,
        });
        expect(result.ok, `${phase}: ${name}: ${result.stderr}`).toBe(expected);
      }
    }
  });

  it.each(["baseline", "upload", "push"])("provides runtime-controlled %s phase metadata", phase => {
    const result = runCustomMemoryValidation({
      script: `if (memoryPhase !== ${JSON.stringify(phase)}) throw new Error("incorrect phase");`,
      memoryDir: tempDir,
      kind: "repo",
      phase,
    });
    expect(result.ok).toBe(true);
  });

  it("defaults existing validator callers to the upload phase", () => {
    const result = runCustomMemoryValidation({
      script: 'if (memoryPhase !== "upload") throw new Error("incorrect default phase");',
      memoryDir: tempDir,
      kind: "cache",
    });
    expect(result.ok).toBe(true);
  });

  it("provides source job status without exposing publisher credentials", () => {
    const result = runCustomMemoryValidation({
      script: 'if (memorySourceJobResult !== "failure" || process.env.GH_TOKEN) throw new Error("incorrect source context");',
      memoryDir: tempDir,
      kind: "repo",
      phase: "push",
      sourceJobResult: "failure",
    });
    expect(result.ok).toBe(true);
  });

  it("defaults source job status to unknown for existing callers", () => {
    const result = runCustomMemoryValidation({
      script: 'if (memorySourceJobResult !== "") throw new Error("unexpected source status");',
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(result.ok).toBe(true);
  });

  it("filters the disposable validation copy without changing sibling files", () => {
    fs.mkdirSync(path.join(tempDir, "nested"));
    fs.mkdirSync(path.join(tempDir, "sibling-only"));
    fs.mkdirSync(path.join(tempDir, ".git"));
    fs.writeFileSync(path.join(tempDir, "state.json"), '{"ok":true}');
    fs.writeFileSync(path.join(tempDir, "sibling.json"), "not JSON");
    fs.writeFileSync(path.join(tempDir, "nested", "state.json"), '{"nested":true}');
    fs.writeFileSync(path.join(tempDir, "nested", "sibling.json"), "not JSON");
    fs.writeFileSync(path.join(tempDir, "sibling-only", "sibling.json"), "not JSON");
    fs.writeFileSync(path.join(tempDir, ".git", "state.json"), "not JSON");

    const result = runCustomMemoryValidation({
      script: `
        for (const relativePath of ["state.json", "nested/state.json"]) {
          JSON.parse(fs.readFileSync(path.join(memoryRoot, relativePath), "utf8"));
        }
        if (fs.existsSync(path.join(memoryRoot, "sibling.json"))
          || fs.existsSync(path.join(memoryRoot, "nested", "sibling.json"))
          || fs.existsSync(path.join(memoryRoot, "sibling-only"))
          || fs.existsSync(path.join(memoryRoot, ".git"))) throw new Error("ineligible files copied");
      `,
      memoryDir: tempDir,
      kind: "repo",
      timeoutSeconds: 5,
      isEligibleFile: relativePath => relativePath === "state.json" || relativePath === "nested/state.json" || relativePath === ".git/state.json",
    });

    expect(result.ok).toBe(true);
    expect(fs.readFileSync(path.join(tempDir, "sibling.json"), "utf8")).toBe("not JSON");
    expect(fs.readFileSync(path.join(tempDir, "nested", "sibling.json"), "utf8")).toBe("not JSON");
    expect(fs.readFileSync(path.join(tempDir, "sibling-only", "sibling.json"), "utf8")).toBe("not JSON");
  });

  it("reports a nonzero validator separately from stdout", () => {
    const result = runCustomMemoryValidation({
      script: `
        console.log("generic-looking stdout");
        console.error("domain schema failed");
        return false;
      `,
      memoryDir: tempDir,
      memoryId: "default",
      kind: "cache",
      timeoutSeconds: 5,
    });
    expect(result.ok).toBe(false);
    expect(result.stdout).toContain("generic-looking stdout");
    expect(result.stderr).toContain("domain schema failed");
  });

  it("validates nested JSON schemas without rewriting data", () => {
    const file = path.join(tempDir, "state.json");
    const contents = '{"items":["open",null]}';
    fs.writeFileSync(file, contents);
    const result = runCustomMemoryValidation({
      jsonSchemas: [
        {
          file: "state.json",
          format: "json",
          schema: {
            type: "object",
            required: ["items"],
            additionalProperties: false,
            properties: { items: { type: "array", items: { enum: ["open", "closed", null] } } },
          },
        },
      ],
      memoryDir: tempDir,
      memoryId: "schema-test",
      kind: "cache",
      timeoutSeconds: 5,
    });

    expect(result.ok).toBe(true);
    expect(fs.readFileSync(file, "utf8")).toBe(contents);
  });

  it("validates every file matched by a recursive schema glob", () => {
    fs.mkdirSync(path.join(tempDir, "events", "nested"), { recursive: true });
    fs.writeFileSync(path.join(tempDir, "events", "first.json"), '{"ok":true}');
    fs.writeFileSync(path.join(tempDir, "events", "nested", "second.json"), '{"ok":true}');
    const jsonSchemas = [
      {
        file: "events/**/*.json",
        format: "json",
        schema: { type: "object", required: ["ok"], properties: { ok: { type: "boolean" } } },
      },
    ];
    expect(runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);

    fs.writeFileSync(path.join(tempDir, "events", "nested", "second.json"), '{"ok":"no"}');
    const result = runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("events/nested/second.json");
    expect(result.stderr).toContain("ok");
  });

  it("keeps a ** glued to a name from matching files outside its directories", () => {
    fs.mkdirSync(path.join(tempDir, "events", "nested"), { recursive: true });
    fs.writeFileSync(path.join(tempDir, "events", "nested", "first.json"), '{"ok":true}');
    fs.writeFileSync(path.join(tempDir, "eventsfoo.json"), '{"ok":"outside"}');
    const jsonSchemas = [{ file: "events**/*.json", format: "json", schema: { type: "object", properties: { ok: { type: "boolean" } } } }];
    expect(runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);
  });

  it("fails when a schema glob matches no files", () => {
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ file: "events/**/*.json", format: "json", schema: { type: "object" } }],
      memoryDir: tempDir,
      kind: "repo",
    });

    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("events/**/*.json");
    expect(result.stderr).toContain("matched no files");
  });

  it("infers formats independently for JSON and JSONL wildcard matches", () => {
    fs.mkdirSync(path.join(tempDir, "nested"));
    fs.writeFileSync(path.join(tempDir, "state.JSON"), '{"ok":true}');
    fs.writeFileSync(path.join(tempDir, "nested", "events.JSONL"), '{"ok":true}\n{"ok":false}\n');
    const jsonSchemas = [{ file: "**/*", schema: { type: "object", required: ["ok"], properties: { ok: { type: "boolean" } } } }];
    expect(runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);

    fs.writeFileSync(path.join(tempDir, "nested", "events.JSONL"), '{"ok":true}\n{"ok":"bad"}\n');
    const result = runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("nested/events.JSONL");
    expect(result.stderr).toContain("line 2");
    expect(result.stderr).toContain("ok");
  });

  it("validates every owned JSON and JSONL file when file is omitted", () => {
    fs.mkdirSync(path.join(tempDir, "nested"));
    fs.mkdirSync(path.join(tempDir, ".git"));
    fs.writeFileSync(path.join(tempDir, "state.JSON"), '{"ok":true}');
    fs.writeFileSync(path.join(tempDir, "nested", "events.JSONL"), '{"ok":true}\n{"ok":false}\n');
    fs.writeFileSync(path.join(tempDir, "ignored.md"), "not JSON");
    fs.writeFileSync(path.join(tempDir, ".git", "internal.json"), "not JSON");
    const jsonSchemas = [{ schema: { type: "object", required: ["ok"], properties: { ok: { type: "boolean" } } } }];
    expect(runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);

    fs.writeFileSync(path.join(tempDir, "nested", "events.JSONL"), '{"ok":true}\n{"ok":"bad"}\n');
    const result = runCustomMemoryValidation({ jsonSchemas, memoryDir: tempDir, kind: "repo" });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("nested/events.JSONL");
    expect(result.stderr).toContain("line 2");
  });

  it("allows omitted file when no owned JSON or JSONL files exist", () => {
    fs.writeFileSync(path.join(tempDir, "notes.md"), "not JSON");
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ schema: { type: "object" } }],
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(result.ok).toBe(true);
  });

  it("rejects format when file is omitted", () => {
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ format: "json", schema: { type: "object" } }],
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("format cannot be set when file is omitted");
  });

  it.each(["state.json", "events.jsonl"])("infers the format of an exact %s target", file => {
    fs.writeFileSync(path.join(tempDir, file), file.endsWith(".jsonl") ? "{}\n{}\n" : "{}");
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ file, schema: { type: "object" } }],
      memoryDir: tempDir,
      kind: "cache",
    });
    expect(result.ok).toBe(true);
  });

  it("requires an explicit format for unknown extensions", () => {
    fs.writeFileSync(path.join(tempDir, "state.txt"), "{}");
    const declaration = { file: "state.txt", schema: { type: "object" } };
    const result = runCustomMemoryValidation({ jsonSchemas: [declaration], memoryDir: tempDir, kind: "repo" });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("state.txt");
    expect(result.stderr).toContain("set format to json or jsonl");
    expect(runCustomMemoryValidation({ jsonSchemas: [{ ...declaration, format: "json" }], memoryDir: tempDir, kind: "repo" }).ok).toBe(true);
  });

  it.each(["", null, "yaml"])("rejects an invalid explicit format %s rather than inferring it", format => {
    fs.writeFileSync(path.join(tempDir, "state.json"), "{}");
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ file: "state.json", format, schema: { type: "object" } }],
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("unsupported format");
  });

  it("reports nested schema paths and checks schemas before custom scripts", () => {
    fs.writeFileSync(path.join(tempDir, "state.json"), '{"items":[1]}');
    const result = runCustomMemoryValidation({
      script: 'throw new Error("script should run only after schema validation");',
      jsonSchemas: [
        {
          file: "state.json",
          format: "json",
          schema: { type: "object", properties: { items: { type: "array", items: { type: "string" } } } },
        },
      ],
      memoryDir: tempDir,
      memoryId: "schema-test",
      kind: "repo",
    });

    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("state.json");
    expect(result.stderr).toContain("items[0]");
    expect(result.stderr).not.toContain("script should run only");
  });

  it("validates JSONL records independently and reports physical line numbers", () => {
    fs.writeFileSync(path.join(tempDir, "events.jsonl"), '{"id":1}\r\n{"id":"bad"}\r\n');
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ file: "events.jsonl", format: "jsonl", schema: { type: "object", properties: { id: { type: "integer" } } } }],
      memoryDir: tempDir,
      memoryId: "schema-test",
      kind: "drive",
    });

    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("events.jsonl");
    expect(result.stderr).toContain("line 2");
    expect(result.stderr).toContain("id");
  });

  it("accepts an empty JSONL file but rejects blank and malformed records", () => {
    const file = path.join(tempDir, "events.jsonl");
    const declaration = [{ file: "events.jsonl", format: "jsonl", schema: { type: "object" } }];
    fs.writeFileSync(file, "");
    expect(runCustomMemoryValidation({ jsonSchemas: declaration, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);
    fs.writeFileSync(file, "{}\n\n");
    expect(runCustomMemoryValidation({ jsonSchemas: declaration, memoryDir: tempDir, kind: "repo" }).stderr).toContain("line 2");
    fs.writeFileSync(file, "{broken}\n");
    expect(runCustomMemoryValidation({ jsonSchemas: declaration, memoryDir: tempDir, kind: "repo" }).stderr).toContain("line 1");
  });

  it("streams JSONL records and checks exactness only at numeric enum locations", () => {
    const file = path.join(tempDir, "events.jsonl");
    fs.writeFileSync(file, `${'{"status":"open"}\n'.repeat(10000)}`);
    const declaration = [{ file: "events.jsonl", format: "jsonl", schema: { type: "object", properties: { status: { enum: ["open", "closed"] } } } }];
    expect(runCustomMemoryValidation({ jsonSchemas: declaration, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);

    const numericEnum = [
      {
        file: "events.jsonl",
        format: "jsonl",
        schema: { type: "object", properties: { version: { enum: [1] }, measurement: { type: "number" } } },
      },
    ];
    fs.writeFileSync(file, '{"version":1,"measurement":1.0000000000000001}\n');
    expect(runCustomMemoryValidation({ jsonSchemas: numericEnum, memoryDir: tempDir, kind: "repo" }).ok).toBe(true);

    fs.writeFileSync(file, '{"version":1.0000000000000001,"measurement":0.1}\n');
    const result = runCustomMemoryValidation({ jsonSchemas: numericEnum, memoryDir: tempDir, kind: "repo" });
    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("line 1");
    expect(result.stderr).toContain("cannot be represented exactly");
  });

  it("uses shared streaming validation for multi-megabyte JSONL records and closes on schema failure", () => {
    fs.writeFileSync(path.join(tempDir, "events.jsonl"), `{"id":1,"text":"${"x".repeat(2 * 1024 * 1024)}"}\n{"id":"bad"}\n`);
    const declaration = [{ file: "events.jsonl", schema: { type: "object", properties: { id: { type: "integer" } } } }];
    const readFile = vi.spyOn(fs, "readFileSync");
    const read = vi.spyOn(fs, "readSync");
    const close = vi.spyOn(fs, "closeSync");
    try {
      expect(() => validateMemoryJSONSchemas(tempDir, declaration, "repo", "streamed")).toThrow("file 'events.jsonl' line 2 at id");
      expect(readFile).not.toHaveBeenCalled();
      expect(read.mock.calls.length).toBeGreaterThan(1);
      expect(read.mock.calls.every(call => call[3] === 64 * 1024)).toBe(true);
      expect(close).toHaveBeenCalledTimes(1);
    } finally {
      vi.restoreAllMocks();
    }
  });

  it.each(["\ufeff", "\u00a0", "\v", "\f"])("retains strict JSONL whitespace validation (%j)", whitespace => {
    fs.writeFileSync(path.join(tempDir, "events.jsonl"), `${whitespace}{"ok":true}\n`);
    expect(() => validateMemoryJSONSchemas(tempDir, [{ file: "events.jsonl", schema: { type: "object" } }], "repo", "strict")).toThrow("line 1 contains malformed JSON");
  });

  it("does not apply numeric enum exactness checks to unrelated JSON values", () => {
    fs.writeFileSync(path.join(tempDir, "state.json"), '{"version":1,"measurement":1.0000000000000001}');
    const result = runCustomMemoryValidation({
      jsonSchemas: [
        {
          file: "state.json",
          schema: { type: "object", properties: { version: { enum: [1] }, measurement: { type: "number" } } },
        },
      ],
      memoryDir: tempDir,
      kind: "repo",
    });

    expect(result.ok).toBe(true);
  });

  it.each([
    ["JSONL", "events.jsonl", "jsonl", Buffer.concat([Buffer.from('{"value":"ok"}\n{"value":"'), Buffer.from([0xff]), Buffer.from('"}\n')])],
    ["JSON", "state.json", "json", Buffer.concat([Buffer.from('{"value":"'), Buffer.from([0xff]), Buffer.from('"}')])],
  ])("rejects malformed UTF-8 in %s with file diagnostics", (_formatName, file, format, contents) => {
    fs.writeFileSync(path.join(tempDir, file), contents);
    const result = runCustomMemoryValidation({
      jsonSchemas: [{ file, format, schema: { type: "object" } }],
      memoryDir: tempDir,
      kind: "repo",
    });

    expect(result.ok).toBe(false);
    expect(result.stderr).toContain(file);
    expect(result.stderr).toContain("invalid UTF-8");
    if (format === "jsonl") expect(result.stderr).toContain("line 2");
  });

  it("applies the configured timeout to declarative schema validation", () => {
    fs.writeFileSync(path.join(tempDir, "state.json"), "{}");
    const timeoutError = Object.assign(new Error("timed out"), { code: "ETIMEDOUT" });
    const spawnSync = vi.spyOn(childProcess, "spawnSync").mockReturnValue({
      pid: 123,
      output: [],
      stdout: "",
      stderr: "",
      status: null,
      signal: "SIGTERM",
      error: timeoutError,
    });

    try {
      const result = runCustomMemoryValidation({
        jsonSchemas: [{ file: "state.json", schema: { type: "object" } }],
        memoryDir: tempDir,
        kind: "repo",
        timeoutSeconds: 1,
      });

      expect(spawnSync).toHaveBeenCalledWith(process.execPath, expect.any(Array), expect.objectContaining({ timeout: 1000 }));
      expect(result.ok).toBe(false);
      expect(result.timedOut).toBe(true);
      expect(result.stderr).toContain("timed out");
    } finally {
      spawnSync.mockRestore();
    }
  });

  it("fails closed for missing, malformed, unsupported, or escaping schema targets", () => {
    const validSchema = { type: "object" };
    const missing = runCustomMemoryValidation({
      jsonSchemas: [{ file: "missing.json", format: "json", schema: validSchema }],
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(missing.ok).toBe(false);
    expect(missing.stderr).toContain("missing.json");

    const unsupported = runCustomMemoryValidation({
      jsonSchemas: [{ file: "missing.jsonl", format: "jsonl", schema: { type: "object", format: "date-time" } }],
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(unsupported.ok).toBe(false);
    expect(unsupported.stderr).toContain("Unsupported memory schema keyword");

    const traversal = runCustomMemoryValidation({
      jsonSchemas: [{ file: "../outside.json", format: "json", schema: validSchema }],
      memoryDir: tempDir,
      kind: "repo",
    });
    expect(traversal.ok).toBe(false);
    expect(traversal.stderr).toContain("relative path");

    const required = runCustomMemoryValidation({ requireJSONSchemas: true, memoryDir: tempDir, kind: "repo" });
    expect(required.ok).toBe(false);
    expect(required.stderr).toContain("missing or empty");
  });

  it("rejects schema targets that are directories or external symlinks", () => {
    fs.mkdirSync(path.join(tempDir, "folder"));
    fs.writeFileSync(path.join(tempDir, "external.json"), '{"ok":true}');
    const outsideDir = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-schema-outside-"));
    const outsideFile = path.join(outsideDir, "outside.json");
    fs.writeFileSync(outsideFile, '{"ok":true}');
    fs.symlinkSync(outsideFile, path.join(tempDir, "external-link.json"));
    try {
      for (const file of ["folder", "external-link.json"]) {
        const result = runCustomMemoryValidation({
          jsonSchemas: [{ file, format: "json", schema: { type: "object" } }],
          memoryDir: tempDir,
          kind: "repo",
        });
        expect(result.ok).toBe(false);
        expect(result.stderr).toContain(file);
      }
      const wildcardResult = runCustomMemoryValidation({
        jsonSchemas: [{ file: "external-*.json", format: "json", schema: { type: "object" } }],
        memoryDir: tempDir,
        kind: "repo",
      });
      expect(wildcardResult.ok).toBe(false);
      expect(wildcardResult.stderr).toContain("external-link.json");
      expect(wildcardResult.stderr).toContain("outside the memory directory");
    } finally {
      fs.rmSync(outsideDir, { recursive: true, force: true });
    }
  });

  it("keeps compiler and runtime schema contract checks aligned", () => {
    for (const fixture of schemaContractFixtures) {
      if (fixture.valid) {
        expect(() => validateSchemaContract(fixture.schema, "Memory"), fixture.name).not.toThrow();
      } else {
        expect(() => validateSchemaContract(fixture.schema, "Memory"), fixture.name).toThrow();
      }
    }
  });

  it("rejects validators that modify memory files", () => {
    const statePath = path.join(tempDir, "state.json");
    fs.writeFileSync(statePath, JSON.stringify({ ok: true }));

    const result = runCustomMemoryValidation({
      script: `fs.writeFileSync(path.join(memoryRoot, "state.json"), JSON.stringify({ ok: false }));`,
      memoryDir: tempDir,
      memoryId: "default",
      kind: "cache",
      timeoutSeconds: 5,
    });

    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("must not modify memory files");
  });

  it("keeps the working directory intact when a validator removes its memory root", () => {
    const statePath = path.join(tempDir, "state.json");
    fs.writeFileSync(statePath, JSON.stringify({ ok: true }));

    const result = runCustomMemoryValidation({
      script: `fs.rmSync(memoryRoot, { recursive: true, force: true });`,
      memoryDir: tempDir,
      memoryId: "default",
      kind: "repo",
      timeoutSeconds: 5,
    });

    expect(result.ok).toBe(false);
    expect(result.stderr).toContain("Unable to snapshot memory after custom validation");
    expect(fs.existsSync(tempDir)).toBe(true);
    expect(fs.readFileSync(statePath, "utf8")).toBe(JSON.stringify({ ok: true }));
  });

  it("times out long-running validators", () => {
    const result = runCustomMemoryValidation({
      script: "while (true) {}",
      memoryDir: tempDir,
      memoryId: "default",
      kind: "repo",
      timeoutSeconds: 1,
    });

    expect(result.ok).toBe(false);
    expect(result.timedOut).toBe(true);
  });

  it("formats JSON before validation can inspect it", () => {
    const file = path.join(tempDir, "state.json");
    fs.writeFileSync(file, '{"b":2,"a":1}');

    const formatted = formatJSONFiles(tempDir, 1024);

    expect(formatted).toEqual(["state.json"]);
    expect(fs.readFileSync(file, "utf8")).toBe('{\n  "b": 2,\n  "a": 1\n}\n');
  });

  it("writes and clears validation markers", () => {
    const marker = writeValidationMarker("repo", "default");
    expect(marker).toBe(getValidationMarkerPath("repo", "default"));
    expect(fs.existsSync(marker)).toBe(true);

    clearValidationMarker("repo", "default");

    expect(fs.existsSync(marker)).toBe(false);
  });
});
