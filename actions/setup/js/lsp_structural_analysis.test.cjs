// @ts-check
/// <reference types="vitest/globals" />

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { collectChanges } = require("./lsp_snapshot_capture.cjs");
const { analyze, readTransfer, sandboxCommand } = require("./lsp_structural_analysis.cjs");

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

test("caps the transfer deterministically without treating omitted files as unchanged", () => {
  const after = new Map(Array.from({ length: 70 }, (_, i) => [String(i).padStart(2, "0"), { extension: ".ts", text: "new" }]));
  const transfer = collectChanges(new Map(), after);
  expect(transfer.changes).toHaveLength(64);
  expect(transfer.changes.at(-1)?.path).toBe("63");
  expect(transfer.skippedFiles).toBe(6);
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

test.runIf(process.platform === "linux")("rejects traversal manifests and falls back without launching unsandboxed servers", async () => {
  const runnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-lsp-test-"));
  try {
    const input = path.join(runnerTemp, "snapshots.json");
    const base = { path: "a".repeat(64), extension: ".ts", before: null, after: { text: "const example = 1;" } };
    const write = (/** @type {typeof base} */ change) => fs.writeFileSync(input, JSON.stringify({ version: 1, status: "ready", skippedFiles: 0, changes: [change] }));
    write({ ...base, path: "../../untrusted" });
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
