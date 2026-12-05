// @ts-check
/// <reference types="vitest/globals" />

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { execGitSync } = require("./git_helpers.cjs");
const { capture, listSnapshotPaths, localGitOptions } = require("./lsp_snapshot_capture.cjs");

/** @type {string} */
let runnerTemp;
/** @type {string} */
let workspace;

beforeEach(() => {
  runnerTemp = fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), "gh-aw-lsp-capture-"));
  workspace = path.join(runnerTemp, "checkout");
  fs.mkdirSync(workspace);
  git("init", "--quiet");
});

afterEach(() => {
  vi.restoreAllMocks();
  fs.rmSync(runnerTemp, { recursive: true, force: true });
});

/** @param {...string} args */
function git(...args) {
  execGitSync(args, { ...localGitOptions(workspace), silent: true });
}

/** @param {string} filename @param {string} text */
function write(filename, text) {
  const file = path.join(workspace, filename);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, text);
}

test("Git filters normalized checkout-relative names for tracked and untracked files", () => {
  const tracked = [".hidden.ts", "outside.ts", "outside.generated.ts", "src/deleted.ts", "src/generated.ts", "src/deep/keep.ts", "src/deep/remove.generated.ts"];
  const untracked = ["src/new file.ts", "src/new.generated.ts", "src/generated/nested.ts"];
  write(".gitignore", "/src/ignored.ts\n");
  for (const file of [...tracked, ...untracked, "src/ignored.ts"]) write(file, "");
  git("add", "--", ...tracked);

  expect(listSnapshotPaths(workspace, { includes: [], excludes: [] }).sort()).toEqual([".gitignore", ...tracked, ...untracked].sort());
  expect(listSnapshotPaths(workspace, { includes: ["src/*.ts"] }).sort()).toEqual(["src/deleted.ts", "src/generated.ts", "src/new file.ts", "src/new.generated.ts"]);
  expect(listSnapshotPaths(workspace, { includes: ["src/**/*.ts", ".hidden.ts"], excludes: ["**/*.generated.ts", "**/generated/**"] }).sort()).toEqual([
    ".hidden.ts",
    "src/deep/keep.ts",
    "src/deleted.ts",
    "src/generated.ts",
    "src/new file.ts",
  ]);
  expect(listSnapshotPaths(workspace, { excludes: ["**/*.generated.ts"] })).toEqual(expect.arrayContaining([".hidden.ts", "outside.ts"]));
  expect(listSnapshotPaths(workspace, { excludes: ["**/*.generated.ts"] }).some(file => file.endsWith(".generated.ts"))).toBe(false);
});

test.runIf(process.platform === "linux")("never reads excluded sources in either snapshot and retains selected additions and deletions", () => {
  write("src/deleted.ts", "const deleted = 1;");
  write("src/old.generated.ts", "const oldGenerated = 1;");
  write("other.ts", "const other = 1;");
  git("add", "--", ".");
  const args = {
    languages: [{ extension: ".ts", languageId: "typescript", command: "/typescript/bin/server", args: ["--stdio"] }],
    workspace,
    runnerTemp,
    filters: { includes: ["src/**/*.ts"], excludes: ["**/*.generated.ts"] },
  };
  const log = { info: vi.fn(), warn: vi.fn() };
  const open = vi.spyOn(fs, "openSync");
  capture({ ...args, phase: "before" }, log);
  const baseline = JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw-lsp-before.json"), "utf8"));
  expect(baseline.files).toEqual([[expect.stringMatching(/^[0-9a-f]{64}$/u), { extension: ".ts", text: "const deleted = 1;" }]]);

  fs.unlinkSync(path.join(workspace, "src/deleted.ts"));
  fs.unlinkSync(path.join(workspace, "src/old.generated.ts"));
  write("src/added.ts", "const added = 2;");
  write("src/new.generated.ts", "const newGenerated = 2;");
  write("other.ts", "const other = 2;");
  capture({ ...args, phase: "after" }, log);
  const transfer = JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw/structural-diff-input/snapshots.json"), "utf8"));
  expect(transfer).toEqual({
    version: 1,
    status: "ready",
    skippedFiles: 0,
    changes: expect.arrayContaining([
      { path: baseline.files[0][0], extension: ".ts", before: { text: "const deleted = 1;" }, after: null },
      { path: expect.stringMatching(/^[0-9a-f]{64}$/u), extension: ".ts", before: null, after: { text: "const added = 2;" } },
    ]),
  });

  expect(transfer.changes).toHaveLength(2);
  const opened = open.mock.calls.map(([filename]) => path.basename(String(filename)));
  expect(opened).toEqual(expect.arrayContaining(["deleted.ts", "added.ts"]));
  for (const filename of ["old.generated.ts", "new.generated.ts", "other.ts"]) expect(opened).not.toContain(filename);
  expect(log.warn).not.toHaveBeenCalled();
  expect(log.info.mock.calls).toEqual([["Structural diff baseline: captured 1 file(s)"], ["Structural diff snapshots: selected 2 changed file(s); omitted 0"]]);
});

test.runIf(process.platform === "linux")("does not turn ignore eligibility changes into structural additions or deletions", () => {
  write("src/eligibility.ts", "const value = 1;");
  const args = {
    languages: [{ extension: ".ts", languageId: "typescript", command: "/typescript/bin/server", args: ["--stdio"] }],
    workspace,
    runnerTemp,
  };
  const log = { info: vi.fn(), warn: vi.fn() };

  capture({ ...args, phase: "before" }, log);
  write(".gitignore", "/src/eligibility.ts\n");
  capture({ ...args, phase: "after" }, log);

  const ignoredTransfer = JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw/structural-diff-input/snapshots.json"), "utf8"));
  expect(ignoredTransfer).toMatchObject({ status: "ready", skippedFiles: 1, changes: [] });

  fs.rmSync(path.join(runnerTemp, "gh-aw/structural-diff-input/snapshots.json"));
  fs.writeFileSync(path.join(workspace, ".gitignore"), "");
  capture({ ...args, phase: "before" }, log);
  fs.writeFileSync(path.join(workspace, ".gitignore"), "/src/eligibility.ts\n");
  capture({ ...args, phase: "after" }, log);

  const eligibleTransfer = JSON.parse(fs.readFileSync(path.join(runnerTemp, "gh-aw/structural-diff-input/snapshots.json"), "utf8"));
  expect(eligibleTransfer).toMatchObject({ status: "ready", skippedFiles: 1, changes: [] });
});
