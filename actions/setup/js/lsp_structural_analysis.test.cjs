// @ts-check
/// <reference types="vitest/globals" />

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { collectChanges } = require("./lsp_snapshot_capture.cjs");
const { SANDBOX_BUDGETS, analyze, analysisLogSummary, readTransfer, sandboxBudget, sandboxCommand } = require("./lsp_structural_analysis.cjs");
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
  expect(args.slice(-6)).toEqual(["/usr/bin/timeout", image, "--kill-after=1s", "7s", language.command, "--stdio"]);
});

test("starts Marksman without ICU in the same offline sandbox", () => {
  const args = sandboxCommand("/runner", "", image, "/tools/bin/marksman", ["server"]);
  expect(args).toEqual(expect.arrayContaining(["--network=none", "DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1"]));
  expect(args.slice(-2)).toEqual(["/tools/bin/marksman", "server"]);
});

test("gives Roslyn a larger but still bounded offline sandbox", () => {
  expect(sandboxBudget("typescript")).toBe(SANDBOX_BUDGETS.default);
  const budget = sandboxBudget("csharp");
  const args = sandboxCommand("/runner", "", image, "/usr/bin/env", ["/tools/csharp/dotnet/dotnet", "--stdio"], budget);
  expect(args).toEqual(expect.arrayContaining(["--network=none", "--read-only", "--pids-limit=256", "--cpus=2", "--memory=1536m", "--memory-swap=1536m", "/tmp:rw,noexec,nosuid,nodev,size=128m"]));
  expect(args.slice(-5)).toEqual(["--kill-after=1s", "30s", "/usr/bin/env", "/tools/csharp/dotnet/dotnet", "--stdio"]);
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
    const collect = vi.fn();
    const result = await analyze(
      { input, runnerTemp, goRoot: "", image, languages: [language] },
      {
        collect,
        preflight: () => {
          throw new Error("offline sandbox unavailable");
        },
        warn: vi.fn(),
      }
    );
    expect(collect).not.toHaveBeenCalled();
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
    const collect = vi.fn();
    const warn = vi.fn();
    const now = vi.fn().mockReturnValueOnce(0).mockReturnValue(90000);
    const result = await analyze({ input, runnerTemp, goRoot: "", image, languages: [language] }, { collect, preflight: vi.fn(), warn, now });
    expect(collect).not.toHaveBeenCalled();
    expect(warn.mock.calls).toEqual([["Structural analysis deadline reached; using textual fallback for the remaining snapshots"]]);
    expect(result.summary.textualFiles).toBe(2);
  } finally {
    fs.rmSync(runnerTemp, { recursive: true });
  }
});

test.runIf(process.platform === "linux")("opens C# documents only through the project-loading guard", async () => {
  const runnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-lsp-csharp-"));
  try {
    const input = path.join(runnerTemp, "snapshots.json");
    const csharp = { extension: ".cs", languageId: "csharp", command: "/usr/bin/env", args: ["/tools/csharp/dotnet/dotnet"] };
    const changes = [{ path: "c".repeat(64), extension: ".cs", before: null, after: { text: "class A {}" } }];
    fs.writeFileSync(input, JSON.stringify({ version: 1, status: "ready", skippedFiles: 0, changes }));
    const coverage = { symbols: "collected", semanticTokens: "collected", selectionRanges: "collected", references: "collected" };
    const collect = vi.fn().mockResolvedValue({ symbols: [], semanticTokens: { legend: { tokenTypes: [], tokenModifiers: [] }, data: [] }, selectionRanges: [], references: [], coverage });
    const result = await analyze({ input, runnerTemp, goRoot: "", image, languages: [csharp] }, { collect, preflight: vi.fn(), warn: vi.fn(), now: () => 0 });
    expect(result.coverage.semanticTokens.unsupported).toBe(1);
    const [options] = collect.mock.calls[0];
    expect(options).toMatchObject({ languageId: "csharp", timeoutMs: 29000, workspaceCapabilities: { configuration: true } });
    expect(options.args).toEqual(expect.arrayContaining(["--memory=1536m", "30s"]));
    const items = ["projects.dotnet_load_on_demand", "projects.dotnet_enable_file_based_programs", "projects.dotnet_enable_automatic_restore", "unrelated"].map(section => ({ section }));
    expect(options.onRequest("workspace/configuration", { items })).toEqual({ result: ["false", "false", "false", null] });
    await expect(options.beforeOpen()).resolves.toBeUndefined();
  } finally {
    fs.rmSync(runnerTemp, { recursive: true });
  }
});
