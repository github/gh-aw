// @ts-check
/// <reference types="vitest/globals" />

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { collectChanges } = require("./lsp_snapshot_capture.cjs");
const { analyze, analyzeTransfer, analysisLogSummary, readTransfer, sandboxBudget, sandboxCommand } = require("./lsp_structural_analysis.cjs");
const { diffStructuralSnapshots } = require("./lsp_structural_diff.cjs");

const language = { extension: ".ts", languageId: "typescript", command: "/typescript/bin/server", args: ["--stdio"] };
const image = "node@sha256:" + "b".repeat(64);

test("snapshot transport retains only net changes and distinguishes unreadable sides", () => {
  const before = new Map([
    ["same", { extension: ".ts", text: "same" }],
    ["changed", { extension: ".ts", text: "before" }],
    ["deleted", { extension: ".ts", text: "delete" }],
  ]);
  const after = new Map([
    ["same", { extension: ".ts", text: "same" }],
    ["changed", { extension: ".ts", text: null }],
    ["added", { extension: ".ts", text: "new" }],
  ]);
  expect(collectChanges(before, after)).toEqual({
    version: 1,
    status: "ready",
    skippedFiles: 0,
    changes: [
      { path: "added", extension: ".ts", before: null, after: { text: "new" } },
      { path: "changed", extension: ".ts", before: { text: "before" }, after: { text: null } },
      { path: "deleted", extension: ".ts", before: { text: "delete" }, after: null },
    ],
  });
});

test("unreadable files do not consume transfer slots", () => {
  const unreadable = new Map([
    ["unchanged", { extension: ".ts", text: null }],
    ["changed", { extension: ".ts", text: null }],
  ]);
  expect(collectChanges(unreadable, unreadable)).toEqual({
    version: 1,
    status: "ready",
    skippedFiles: 2,
    changes: [],
  });
});

test("caps the transfer deterministically without treating omitted files as unchanged", () => {
  const after = new Map(Array.from({ length: 70 }, (_, i) => [String(i).padStart(2, "0"), { extension: ".ts", text: "new" }]));
  const transfer = collectChanges(new Map(), after);
  expect(transfer.changes).toHaveLength(64);
  expect(transfer.changes.at(-1)?.path).toBe("63");
  expect(transfer.skippedFiles).toBe(6);
});

test("omits changed files with recognizable secrets on either side", () => {
  const extension = ".ts";
  const credential = 'const password = "private-value";';
  const before = new Map([["deleted", { extension, text: credential }]]);
  const after = new Map([
    ["added", { extension, text: credential }],
    ["ordinary", { extension, text: "const count = 3;" }],
  ]);
  expect(collectChanges(before, after)).toEqual({
    version: 1,
    status: "ready",
    skippedFiles: 2,
    changes: [{ path: "ordinary", extension, before: null, after: { text: "const count = 3;" } }],
  });
});

test("container has no checkout, network, credentials or unbounded resources", () => {
  const args = sandboxCommand("/runner", "/runner-tool-cache/go", image, language.command, language.args);
  expect(args).toEqual(
    expect.arrayContaining([
      "--network=none",
      "--log-driver=none",
      "--read-only",
      "--cap-drop=ALL",
      "--security-opt=no-new-privileges",
      "--pids-limit=64",
      "--cpus=1",
      "--memory=512m",
      "--memory-swap=512m",
      "--user=65532:65532",
      "--pull=never",
    ])
  );
  expect(args.filter(arg => arg.startsWith("type=bind"))).toEqual([
    "type=bind,src=/runner/gh-aw/lsp-analysis,dst=/tools,readonly",
    "type=bind,src=/runner/gh-aw/engine-cli/typescript-lsp,dst=/typescript,readonly",
    "type=bind,src=/runner-tool-cache/go,dst=/go,readonly",
  ]);
  expect(args.slice(-6)).toEqual(["/usr/bin/timeout", image, "--kill-after=1s", "90s", language.command, "--stdio"]);
});

test("starts Marksman without ICU in the same offline sandbox", () => {
  const args = sandboxCommand("/runner", "", image, "/tools/bin/marksman", ["server"]);
  expect(args).toEqual(expect.arrayContaining(["--network=none", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1"]));
  expect(args.slice(-2)).toEqual(["/tools/bin/marksman", "server"]);
});

test("gives Roslyn a larger but still bounded offline sandbox", () => {
  const budget = sandboxBudget("csharp");
  const args = sandboxCommand("/runner", "", image, "/usr/bin/env", ["/tools/csharp/dotnet/dotnet", "--stdio"], budget, "analysis-session");
  expect(args).toEqual(expect.arrayContaining(["--name", "analysis-session", "--network=none", "--read-only", "--pids-limit=256", "--cpus=2", "--memory=1536m", "--memory-swap=1536m", "/tmp:rw,noexec,nosuid,nodev,size=128m"]));
  expect(args.slice(-5)).toEqual(["--kill-after=1s", "90s", "/usr/bin/env", "/tools/csharp/dotnet/dotnet", "--stdio"]);
});

test("allows Go cold starts more time without changing sandbox resource limits", () => {
  const budget = sandboxBudget("go");
  expect(budget).toEqual({ ...sandboxBudget("yaml"), documentTimeoutMs: 15000 });
});

test("publishes cross-run fingerprints only on opt-in without collecting more LSP evidence", async () => {
  const text = "const value = 42;";
  const range = { start: { line: 0, character: 0 }, end: { line: 0, character: text.length } };
  const collect = vi.fn(async () => ({ symbols: [{ name: "value", kind: 14, range }] }));
  const startSession = vi.fn(() => ({ alive: () => true, stopReason: () => undefined, collect, close: async () => {} }));
  const changes = [{ path: "a".repeat(64), extension: ".ts", before: null, after: { text } }];
  const transfer = { status: "ready", skippedFiles: 0, changes };
  const config = { runnerTemp: "", goRoot: "", image, languages: [language] };
  const options = { startSession, preflight: vi.fn(), warn: vi.fn(), key: Buffer.alloc(32, 1) };
  const defaultReport = await analyzeTransfer(transfer, config, options);
  const optInReport = await analyzeTransfer(transfer, { ...config, crossRunFingerprints: true }, options);
  expect(startSession).toHaveBeenCalledTimes(2);
  expect(collect).toHaveBeenCalledTimes(2);
  const { crossRunFingerprint, ...legacyEdit } = optInReport.observations[0].edits[0];
  expect(crossRunFingerprint).toEqual({ version: 1, sha256: expect.stringMatching(/^[a-f0-9]{64}$/) });
  expect(JSON.stringify(optInReport)).not.toContain(text);
  optInReport.observations[0].edits[0] = legacyEdit;
  expect(optInReport).toEqual(defaultReport);
});

test("retries a timed-out Markdown document in a fresh session", async () => {
  const markdown = { extension: ".md", languageId: "markdown", command: "/tools/bin/marksman", args: ["server"] };
  const closed = vi.fn();
  const collect = vi.fn(async (/** @type {{timeoutMs: number}} */ _document) => ({
    symbols: [],
    semanticTokens: null,
    selectionRanges: [],
    references: [],
    coverage: { symbols: "collected", semanticTokens: "collected", selectionRanges: "unsupported", references: "collected" },
  }));
  const startSession = vi
    .fn()
    .mockReturnValueOnce({ alive: vi.fn().mockReturnValueOnce(true).mockReturnValue(false), stopReason: () => "LSP document deadline exceeded", collect, close: closed })
    .mockReturnValueOnce({ alive: () => true, stopReason: () => undefined, collect, close: closed });
  const changes = [{ path: "a".repeat(64), extension: ".md", before: null, after: { text: "# Heading" } }];
  const warn = vi.fn();
  const result = await analyzeTransfer({ status: "ready", skippedFiles: 0, changes }, { runnerTemp: "", goRoot: "", image, languages: [markdown] }, { startSession, preflight: vi.fn(), warn });
  expect(collect.mock.calls.map(([document]) => document.timeoutMs)).toEqual([15000, 15000]);
  expect(startSession).toHaveBeenCalledTimes(2);
  expect(closed).toHaveBeenCalledTimes(2);
  expect(result.coverage.symbols.available).toBe(1);
  expect(warn).toHaveBeenCalledWith("Offline structural analysis session timed out (markdown); retrying in a new session");
});

test("stops retrying after a second document timeout", async () => {
  const collect = vi.fn(async () => ({}));
  const closed = vi.fn();
  const startSession = vi.fn(() => ({ alive: vi.fn().mockReturnValueOnce(true).mockReturnValue(false), stopReason: () => "LSP document deadline exceeded", collect, close: closed }));
  const changes = ["a", "b"].map(id => ({ path: id.repeat(64), extension: ".ts", before: null, after: { text: id } }));
  const warn = vi.fn();
  const result = await analyzeTransfer({ status: "ready", skippedFiles: 0, changes }, { runnerTemp: "", goRoot: "", image, languages: [language] }, { startSession, preflight: vi.fn(), warn });
  expect(startSession).toHaveBeenCalledTimes(2);
  expect(collect).toHaveBeenCalledTimes(2);
  expect(closed).toHaveBeenCalledTimes(2);
  expect(result.status).toBe("partial");
  expect(warn).toHaveBeenCalledWith(expect.stringContaining("using textual fallback"));
});

test("does not retry a document after the analysis deadline", async () => {
  const collect = vi.fn(async () => ({}));
  const closed = vi.fn();
  const startSession = vi.fn(() => ({ alive: vi.fn().mockReturnValueOnce(true).mockReturnValue(false), stopReason: () => "LSP document deadline exceeded", collect, close: closed }));
  const changes = [{ path: "a".repeat(64), extension: ".ts", before: null, after: { text: "value" } }];
  const now = vi.fn().mockReturnValueOnce(0).mockReturnValueOnce(0).mockReturnValue(90000);
  const warn = vi.fn();
  const result = await analyzeTransfer({ status: "ready", skippedFiles: 0, changes }, { runnerTemp: "", goRoot: "", image, languages: [language] }, { startSession, preflight: vi.fn(), warn, now });
  expect(startSession).toHaveBeenCalledTimes(1);
  expect(closed).toHaveBeenCalledTimes(1);
  expect(result.status).toBe("partial");
  expect(warn).toHaveBeenCalledWith(expect.stringContaining("using textual fallback"));
});

test("bounds Go document timeouts by the remaining analysis deadline", async () => {
  const go = { extension: ".go", languageId: "go", command: "/tools/bin/gopls", args: [] };
  const collect = vi.fn(async (/** @type {{timeoutMs: number}} */ _document) => ({}));
  const startSession = vi.fn(() => ({ alive: () => true, stopReason: () => undefined, collect, close: async () => {} }));
  const transfer = { status: "ready", skippedFiles: 0, changes: [{ path: "a".repeat(64), extension: ".go", before: { text: "before" }, after: { text: "after" } }] };
  const now = vi.fn().mockReturnValueOnce(0).mockReturnValueOnce(0).mockReturnValueOnce(85000);
  await analyzeTransfer(transfer, { runnerTemp: "", goRoot: "", image, languages: [go] }, { startSession, preflight: vi.fn(), warn: vi.fn(), now });
  expect(collect.mock.calls.map(([document]) => document.timeoutMs)).toEqual([15000, 5000]);
});

test("analysis logs report aggregate coverage without identifying any edit", () => {
  const source = "const privateIdentifier = 'private source';";
  const file = "private/path/example.ts";
  const result = diffStructuralSnapshots([{ path: file, before: null, after: { text: source } }]);
  const output = analysisLogSummary({ ...result, status: "partial", capture: { skippedFiles: 2 } });
  expect(output).toContain("partial; files: structural=0, mixed=0, textual=1, unavailable=0, unchanged=0, omitted=2");
  expect(output).toContain("symbols=0/0/0/1");
  for (const privateValue of [file, source, "privateIdentifier", result.observations[0].pathId, result.observations[0].fingerprint, result.observations[0].edits[0].fingerprint]) {
    expect(output).not.toContain(privateValue);
  }
});

test.runIf(process.platform === "linux")("rejects traversal manifests and falls back without launching unsandboxed servers", async () => {
  const runnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-lsp-test-"));
  try {
    const input = path.join(runnerTemp, "snapshots.json");
    const base = { path: "a".repeat(64), extension: ".ts", before: null, after: { text: "const example = 1;" } };
    const write = (/** @type {typeof base} */ change) => fs.writeFileSync(input, JSON.stringify({ version: 1, status: "ready", skippedFiles: 0, changes: [change] }));
    write({ ...base, path: "../../untrusted" });
    expect(() => readTransfer(input, new Map([[".ts", language]]))).toThrow("Invalid structural snapshot entry");
    write({ ...base, after: { text: base.after.text, symbols: [], coverage: {} } });
    expect(() => readTransfer(input, new Map([[".ts", language]]))).toThrow("Invalid structural snapshot entry");
    write(base);
    const startSession = vi.fn();
    const result = await analyze(
      { input, runnerTemp, goRoot: "", image, languages: [language] },
      {
        startSession,
        preflight: () => {
          throw new Error("offline sandbox unavailable");
        },
        warn: vi.fn(),
      }
    );
    expect(startSession).not.toHaveBeenCalled();
    expect(result.status).toBe("partial");
    expect(result.observations[0]?.mode).toBe("textual");
    expect(JSON.stringify(result)).not.toContain(base.after.text);
  } finally {
    fs.rmSync(runnerTemp, { recursive: true });
  }
});

test.runIf(process.platform === "linux")("reports budget exhaustion once with no file names or server output", async () => {
  const runnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-lsp-budget-"));
  try {
    const input = path.join(runnerTemp, "snapshots.json");
    const changes = ["a", "b"].map(id => ({ path: id.repeat(64), extension: ".ts", before: null, after: { text: "private source" } }));
    fs.writeFileSync(input, JSON.stringify({ version: 1, status: "ready", skippedFiles: 0, changes }));
    const startSession = vi.fn();
    const warn = vi.fn();
    const now = vi.fn().mockReturnValueOnce(0).mockReturnValue(90000);
    const result = await analyze({ input, runnerTemp, goRoot: "", image, languages: [language] }, { startSession, preflight: vi.fn(), warn, now });
    expect(startSession).not.toHaveBeenCalled();
    expect(warn.mock.calls).toEqual([["Structural analysis deadline reached; using textual fallback for the remaining snapshots"]]);
    expect(result.summary.textualFiles).toBe(2);
  } finally {
    fs.rmSync(runnerTemp, { recursive: true });
  }
});

test("reuses a separate session per backend and snapshot side", async () => {
  const javascript = { ...language, extension: ".js", languageId: "javascript" };
  const yaml = { extension: ".yaml", languageId: "yaml", command: "/tools/bin/yaml-language-server", args: ["--stdio"] };
  const changes = [
    { path: "a".repeat(64), extension: ".ts", before: { text: "before ts" }, after: { text: "after ts" } },
    { path: "b".repeat(64), extension: ".yaml", before: null, after: { text: "after yaml" } },
    { path: "c".repeat(64), extension: ".js", before: { text: "before js" }, after: { text: "after js" } },
    { path: "d".repeat(64), extension: ".ts", before: null, after: { text: "added ts" } },
    { path: "e".repeat(64), extension: ".ts", before: { text: "before deleted" }, after: null },
  ];
  const config = { runnerTemp: "", goRoot: "", image, languages: [language, javascript, yaml] };
  /** @type {{command: string, documents: string[], uris: string[]}[]} */
  const opened = [];
  let active = 0;
  const startSession = vi.fn((/** @type {string} */ _temp, /** @type {string} */ _go, /** @type {string} */ _image, /** @type {typeof language} */ backend) => {
    const entry = { command: backend.command, documents: /** @type {string[]} */ [], uris: /** @type {string[]} */ [] };
    opened.push(entry);
    active++;
    expect(active).toBeLessThanOrEqual(2);
    return {
      alive: () => opened[0] !== entry || entry.documents.length < 2,
      stopReason: () => "LSP response stream closed",
      async collect(/** @type {{text: string, uri: string}} */ doc) {
        entry.documents.push(doc.text);
        entry.uris.push(doc.uri);
        return {
          symbols: [],
          semanticTokens: null,
          selectionRanges: [],
          references: [],
          coverage: /** @type {const} */ { symbols: "collected", semanticTokens: "unsupported", selectionRanges: "unsupported", references: "unsupported" },
        };
      },
      close: async () => {
        active--;
      },
    };
  });
  const warn = vi.fn();
  const preflight = vi.fn();
  const transfer = { status: "ready", skippedFiles: 0, changes };
  expect((await analyzeTransfer({ ...transfer, changes: [] }, config, { startSession, preflight, warn })).summary.inputFiles).toBe(0);
  expect(preflight).not.toHaveBeenCalled();
  expect(startSession).not.toHaveBeenCalled();

  const result = await analyzeTransfer(transfer, config, { startSession, preflight, warn });
  expect(opened.map(({ command, documents }) => [command, documents])).toEqual([
    [language.command, ["before ts", "before js"]],
    [language.command, ["after ts", "after js", "added ts"]],
    [yaml.command, ["after yaml"]],
  ]);
  expect(new Set(opened[1].uris).size).toBe(3);
  expect(active).toBe(0);
  expect(warn).toHaveBeenCalledTimes(1);
  expect(warn).toHaveBeenCalledWith(expect.stringContaining("javascript: LSP response stream closed"));
  expect(result.summary.textualFiles).toBe(5);
});
