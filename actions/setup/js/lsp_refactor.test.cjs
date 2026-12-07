import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import { afterEach, describe, expect, it, vi } from "vitest";

const require = createRequire(import.meta.url);
const { RefactorError, applyWorkspaceEdit, captureWorkspace, computeEdit, refactorTool, validateArguments } = require("./lsp_refactor.cjs");
const { createSymbolSession } = require("./lsp_mcp_server.cjs");
const { openTypeScriptProject, documentSymbols } = require("./lsp_mcp_typescript.cjs");
const { LSP_INITIALIZING } = require("./lsp_mcp_common.cjs");
const dirs = [];
const accepts = name => name.endsWith(".ts");
const range = (start, end) => ({ start: { line: 0, character: start }, end: { line: 0, character: end } });
const uri = (root, file) => pathToFileURL(path.join(root, file)).href;
function workspace(files = { "a.ts": "export const old = 1;\n", "b.ts": "import { old } from './a';\nold;\n" }) {
  const root = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "aw-refactor-")));
  dirs.push(root);
  for (const [name, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, name)), { recursive: true });
    fs.writeFileSync(path.join(root, name), text);
  }
  return root;
}
afterEach(() => {
  vi.restoreAllMocks();
  for (const dir of dirs.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});
function renameEdit(root) {
  return {
    changes: {
      [uri(root, "a.ts")]: [{ range: range(13, 16), newText: "renamed" }],
      [uri(root, "b.ts")]: [
        { range: range(9, 12), newText: "renamed" },
        { range: { start: { line: 1, character: 0 }, end: { line: 1, character: 3 } }, newText: "renamed" },
      ],
    },
  };
}
function apply(root, edit, baseline = captureWorkspace(root, accepts), protectedFiles = [], version = () => undefined, protectedPrefixes = []) {
  return applyWorkspaceEdit(root, edit, baseline, accepts, protectedFiles, version, protectedPrefixes);
}

describe("guarded refactor workspace edits", () => {
  it("advertises a flattened schema and validates action-specific arguments", () => {
    expect(refactorTool.inputSchema.oneOf).toBeUndefined();
    expect(refactorTool.inputSchema.properties.action.enum).toEqual(["rename", "move", "extract"]);
    expect(refactorTool.inputSchema.properties).toHaveProperty("position");
    expect(refactorTool.inputSchema.properties).toHaveProperty("range");
    expect(() => validateArguments({ action: "rename", path: "a.ts", position: { line: 0, character: 0 }, new_name: "new" })).not.toThrow();
    expect(() => validateArguments({ action: "rename", path: "a.ts", range: range(0, 1), kind: "function" })).toThrow("action-specific");
  });

  it("mutates multiple files and preserves their modes", () => {
    const root = workspace();
    fs.chmodSync(path.join(root, "a.ts"), 0o660);
    expect(apply(root, renameEdit(root))).toEqual({ status: "applied", files: ["a.ts", "b.ts"] });
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("export const renamed = 1;\n");
    expect(fs.readFileSync(path.join(root, "b.ts"), "utf8")).toBe("import { renamed } from './a';\nrenamed;\n");
    expect(fs.statSync(path.join(root, "a.ts")).mode & 0o777).toBe(0o660);
    expect(fs.readdirSync(root).sort()).toEqual(["a.ts", "b.ts"]);
  });

  it("applies a 2,000-file transaction", () => {
    const names = Array.from({ length: 2000 }, (_, i) => `file-${i}.ts`);
    const root = workspace(Object.fromEntries(names.map(name => [name, "old\n"])));
    const changes = Object.fromEntries(names.map(name => [uri(root, name), [{ range: range(0, 3), newText: "new" }]]));

    expect(apply(root, { changes })).toEqual({ status: "applied", files: names });
    expect(names.every(name => fs.readFileSync(path.join(root, name), "utf8") === "new\n")).toBe(true);
    expect(fs.readdirSync(root).sort()).toEqual([...names].sort());
  });

  it("creates a native destination and edits the original as one transformation", () => {
    const root = workspace({ "a.ts": "export const old = 1;\n" });
    const changes = [
      { kind: "create", uri: uri(root, "moved.ts") },
      { textDocument: { uri: uri(root, "moved.ts"), version: null }, edits: [{ range: range(0, 0), newText: "export const old = 1;\n" }] },
      { textDocument: { uri: uri(root, "a.ts"), version: null }, edits: [{ range: range(0, 21), newText: "" }] },
    ];
    expect(apply(root, { documentChanges: changes }).status).toBe("applied");
    expect(fs.readFileSync(path.join(root, "moved.ts"), "utf8")).toBe("export const old = 1;\n");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("\n");
  });

  it("rejects a native create with a missing parent before staging any files", () => {
    const root = workspace({ "src/a.ts": "old\n" });
    const source = uri(root, "src/a.ts");
    const destination = uri(root, "src/newdir/b.ts");
    const baseline = captureWorkspace(root, accepts);
    const write = vi.spyOn(fs, "writeFileSync");
    const documentChanges = [
      { textDocument: { uri: source, version: null }, edits: [{ range: range(0, 3), newText: "" }] },
      { kind: "create", uri: destination },
      { textDocument: { uri: destination, version: null }, edits: [{ range: range(0, 0), newText: "old" }] },
    ];

    expect(() => apply(root, { documentChanges }, baseline)).toThrow(expect.objectContaining({ constructor: RefactorError, message: "Workspace edit destination parent directory must already exist" }));
    expect(write).not.toHaveBeenCalled();
    expect(fs.readFileSync(path.join(root, "src/a.ts"), "utf8")).toBe("old\n");
    expect(fs.readdirSync(path.join(root, "src"))).toEqual(["a.ts"]);
  });

  it("reports source capture failures with the path and per-file limit", () => {
    const root = workspace({ "large.ts": "" });
    fs.writeFileSync(path.join(root, "large.ts"), Buffer.alloc(1024 * 1024 + 1));

    expect(() => captureWorkspace(root, accepts)).toThrow(expect.objectContaining({ constructor: RefactorError, message: expect.stringContaining("large.ts (maximum 1048576 bytes per file)") }));
  });

  it("reports workspace enumeration failures with the directory", () => {
    const root = workspace();
    vi.spyOn(fs, "readdirSync").mockImplementationOnce(() => {
      throw new Error("permission denied");
    });

    expect(() => captureWorkspace(root, accepts)).toThrow(expect.objectContaining({ constructor: RefactorError, message: expect.stringContaining("workspace directory .") }));
  });

  it("rejects edits under protected manifest prefixes", () => {
    const root = workspace({ "CONVENTIONS/guide.ts": "old\n" });
    const baseline = captureWorkspace(root, accepts);

    expect(() => apply(root, { changes: { [uri(root, "CONVENTIONS/guide.ts")]: [{ range: range(0, 3), newText: "new" }] } }, baseline, [], undefined, ["CONVENTIONS"])).toThrow("protected file");
    expect(fs.readFileSync(path.join(root, "CONVENTIONS/guide.ts"), "utf8")).toBe("old\n");
  });

  it("allows stable same-position insertions followed by a replacement", () => {
    const root = workspace({ "a.ts": "abc\n" });
    apply(root, {
      changes: {
        [uri(root, "a.ts")]: [
          { range: range(0, 0), newText: "A" },
          { range: range(0, 0), newText: "B" },
          { range: range(0, 3), newText: "X" },
        ],
      },
    });

    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("ABX\n");
  });

  it.each(["version", "content", "overlap", "protected", "outside", "hidden", "unsupported-resource", "snippet", "invalid-encoding"])("rejects %s before any source mutation", reason => {
    const root = workspace();
    const baseline = captureWorkspace(root, accepts);
    const edit = renameEdit(root);
    let protectedFiles = [];
    if (reason === "version") {
      delete edit.changes;
      edit.documentChanges = [{ textDocument: { uri: uri(root, "a.ts"), version: 7 }, edits: [{ range: range(13, 16), newText: "renamed" }] }];
    } else if (reason === "content") fs.appendFileSync(path.join(root, "b.ts"), "// concurrent edit\n");
    else if (reason === "overlap") edit.changes[uri(root, "b.ts")].push({ range: range(10, 13), newText: "" });
    else if (reason === "protected") protectedFiles = ["b.ts"];
    else if (reason === "outside") edit.changes["file:///outside.ts"] = [{ range: range(0, 0), newText: "bad" }];
    else if (reason === "hidden") edit.changes[uri(root, ".github/a.ts")] = [{ range: range(0, 0), newText: "bad" }];
    else if (reason === "snippet") edit.changes[uri(root, "b.ts")][0].insertTextFormat = 2;
    else if (reason === "invalid-encoding") edit.changes[uri(root, "b.ts")][0].newText = "\uD800";
    else {
      delete edit.changes;
      edit.documentChanges = [{ kind: "delete", uri: uri(root, "a.ts") }];
    }
    const before = ["a.ts", "b.ts"].map(name => fs.readFileSync(path.join(root, name), "utf8"));
    expect(() => apply(root, edit, baseline, protectedFiles, () => 8)).toThrow();
    expect(["a.ts", "b.ts"].map(name => fs.readFileSync(path.join(root, name), "utf8"))).toEqual(before);
    expect(fs.readdirSync(root).sort()).toEqual(["a.ts", "b.ts"]);
  });

  it.each(["file", "directory", "hardlink"])("rejects %s links without writing their targets", type => {
    const root = workspace();
    const outside = workspace({ "a.ts": "untouched" });
    const baseline = captureWorkspace(root, accepts);
    const edit = renameEdit(root);
    if (type === "directory") {
      fs.symlinkSync(outside, path.join(root, "linked"));
      edit.changes[uri(root, "linked/a.ts")] = [{ range: range(0, 0), newText: "bad" }];
    } else {
      fs.unlinkSync(path.join(root, "b.ts"));
      if (type === "file") fs.symlinkSync(path.join(outside, "a.ts"), path.join(root, "b.ts"));
      else fs.linkSync(path.join(outside, "a.ts"), path.join(root, "b.ts"));
    }
    expect(() => apply(root, edit, baseline)).toThrow();
    expect(fs.readFileSync(path.join(outside, "a.ts"), "utf8")).toBe("untouched");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe(baseline.get("a.ts").text);
  });

  it("rolls back an I/O failure partway through a multi-file commit", () => {
    const root = workspace();
    const baseline = captureWorkspace(root, accepts);
    const link = fs.linkSync;
    let calls = 0;
    vi.spyOn(fs, "linkSync").mockImplementation((...args) => {
      if (++calls === 2) throw new Error("injected installation failure");
      return link(...args);
    });
    expect(() => apply(root, renameEdit(root), baseline)).toThrow("injected");
    for (const [name, state] of baseline) expect(fs.readFileSync(path.join(root, name), "utf8")).toBe(state.text);
    expect(fs.readdirSync(root).sort()).toEqual(["a.ts", "b.ts"]);
  });

  it("preserves a same-size source edit at replacement time and rolls back prior installations", () => {
    const root = workspace();
    const source = path.join(root, "b.ts");
    const timestamp = 1000000000;
    fs.utimesSync(source, timestamp, timestamp);
    const baseline = captureWorkspace(root, accepts);
    const concurrent = baseline.get("b.ts").text.replace("old", "new");
    const rename = fs.renameSync;
    vi.spyOn(fs, "renameSync").mockImplementation((from, to) => {
      if (path.basename(from) === "b.ts") {
        fs.writeFileSync(source, concurrent);
        fs.utimesSync(source, timestamp, timestamp);
      }
      return rename(from, to);
    });

    expect(() => apply(root, renameEdit(root), baseline)).toThrow("Stale workspace source during commit");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe(baseline.get("a.ts").text);
    expect(fs.readFileSync(source, "utf8")).toBe(concurrent);
    expect(fs.readdirSync(root).sort()).toEqual(["a.ts", "b.ts"]);
  });

  it("retains a backup when rollback would overwrite a concurrently created destination", () => {
    const root = workspace();
    const baseline = captureWorkspace(root, accepts);
    const source = path.join(root, "b.ts");
    const link = fs.linkSync;
    vi.spyOn(fs, "linkSync").mockImplementation((from, to) => {
      if (path.basename(to) === "b.ts" && !from.endsWith(".bak")) fs.writeFileSync(source, "concurrent\n", { flag: "wx" });
      return link(from, to);
    });

    expect(() => apply(root, renameEdit(root), baseline)).toThrow("Workspace edit rollback failed");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe(baseline.get("a.ts").text);
    expect(fs.readFileSync(source, "utf8")).toBe("concurrent\n");
    const backups = fs.readdirSync(root).filter(name => name.endsWith(".bak"));
    expect(backups).toHaveLength(1);
    expect(fs.readFileSync(path.join(root, backups[0]), "utf8")).toBe(baseline.get("b.ts").text);
  });

  it("preserves a concurrently replaced installed target during rollback", () => {
    const root = workspace();
    const baseline = captureWorkspace(root, accepts);
    const link = fs.linkSync;
    let installations = 0;
    vi.spyOn(fs, "linkSync").mockImplementation((from, to) => {
      if (from.endsWith(".bak")) return link(from, to);
      if (++installations === 1) {
        link(from, to);
        fs.unlinkSync(to);
        fs.writeFileSync(to, "concurrent\n");
        return;
      }
      throw new Error("injected later installation failure");
    });

    expect(() => apply(root, renameEdit(root), baseline)).toThrow("Workspace edit rollback failed");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("concurrent\n");
    expect(fs.readFileSync(path.join(root, "b.ts"), "utf8")).toBe(baseline.get("b.ts").text);
    const backups = fs.readdirSync(root).filter(name => name.endsWith(".bak"));
    expect(backups).toHaveLength(1);
    expect(fs.readFileSync(path.join(root, backups[0]), "utf8")).toBe(baseline.get("a.ts").text);
  });

  it("reports post-commit cleanup failures without claiming source was unchanged", () => {
    const root = workspace();
    const unlink = fs.unlinkSync;
    let failed = false;
    vi.spyOn(fs, "unlinkSync").mockImplementation(filename => {
      if (!failed && filename.includes(".aw-refactor-")) {
        failed = true;
        throw new Error("injected cleanup failure");
      }
      return unlink(filename);
    });
    expect(() => apply(root, renameEdit(root))).toThrow("Workspace edit was applied, but transaction cleanup failed");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("export const renamed = 1;\n");
    expect(fs.readFileSync(path.join(root, "b.ts"), "utf8")).toBe("import { renamed } from './a';\nrenamed;\n");
  });

  it("rejects offsets splitting UTF-16 characters and accepts CRLF positions", () => {
    const root = workspace({ "a.ts": "// 😀\r\nconst old = 1;\r\n" });
    expect(() => apply(root, { changes: { [uri(root, "a.ts")]: [{ range: range(4, 5), newText: "" }] } })).toThrow("UTF-16");
    apply(root, { changes: { [uri(root, "a.ts")]: [{ range: { start: { line: 1, character: 6 }, end: { line: 1, character: 9 } }, newText: "renamed" }] } });
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("// 😀\r\nconst renamed = 1;\r\n");
  });

  it("preserves a UTF-8 BOM when applying native source edits", () => {
    const root = workspace({ "a.ts": "\uFEFFold\n" });
    apply(root, { changes: { [uri(root, "a.ts")]: [{ range: range(1, 4), newText: "renamed" }] } });
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("\uFEFFrenamed\n");
  });
});

describe("native refactor routing", () => {
  it("tries later matching code actions after an unresolved command-only action", async () => {
    const edit = { changes: { "file:///a.ts": [{ range: range(0, 1), newText: "new" }] } };
    const project = {
      codeActions: vi.fn(async () => [{ kind: "refactor.extract.function", command: { command: "unresolved" } }, { kind: "refactor.extract.function" }]),
      resolveCodeAction: vi.fn(async action => (action.command ? null : { ...action, edit })),
    };

    expect(await computeEdit(project, "typescript", "file:///a.ts", { action: "extract", range: range(0, 1), kind: "function" })).toEqual(edit);
    expect(project.resolveCodeAction).toHaveBeenCalledTimes(2);
  });

  it("resolves Rust extraction by native assist ID rather than localized titles", async () => {
    const edit = { changes: { "file:///a.rs": [{ range: range(0, 1), newText: "native()" }] } };
    const project = {
      codeActions: vi.fn(async () => [
        { kind: "refactor.extract", data: { id: "extract_variable:refactor.extract:0:" } },
        { kind: "refactor.extract", data: { id: "extract_function:refactor.extract:1:" } },
      ]),
      resolveCodeAction: vi.fn(async action => ({ ...action, edit })),
    };
    expect(await computeEdit(project, "rust", "file:///a.rs", { action: "extract", range: range(0, 1), kind: "function" })).toEqual(edit);
    expect(project.codeActions).toHaveBeenCalledWith("file:///a.rs", range(0, 1), "refactor.extract");
    expect(project.resolveCodeAction.mock.calls[0][0].data.id).toBe("extract_function:refactor.extract:1:");
    expect(await computeEdit(project, "rust", "file:///a.rs", { action: "extract", range: range(0, 1), kind: "method" })).toBeNull();
  });

  it.each(["existing", "new", "missing parent"])("validates and applies native TypeScript edits for the %s destination case", async destination => {
    const files = { "a.ts": "export const old = 1;\n" };
    const target = destination === "missing parent" ? "src/newdir/moved.ts" : "moved.ts";
    if (destination === "existing") files["moved.ts"] = "";
    const root = workspace(files);
    const baseline = captureWorkspace(root, accepts);
    const project = {
      codeActions: async () => [{ kind: "refactor.move.file", command: { command: "_typescript.applyRefactoring", arguments: [{ action: "Move to file" }] } }],
      typeScriptRefactorEdits: async () => ({
        body: {
          edits: [
            { fileName: path.join(root, "a.ts"), textChanges: [{ start: { line: 1, offset: 1 }, end: { line: 1, offset: 23 }, newText: "" }] },
            {
              fileName: path.join(root, target),
              textChanges: [{ start: destination === "existing" ? { line: 1, offset: 2 } : { line: 0, offset: 0 }, end: destination === "existing" ? { line: 1, offset: 2 } : { line: 0, offset: 0 }, newText: "\nexport const old = 1;\n" }],
            },
          ],
        },
      }),
    };
    const args = { action: "move", range: range(0, 21), destination: target };
    const texts = new Map([...baseline].map(([file, state]) => [uri(root, file), state.text]));
    const edit = await computeEdit(project, "typescript", uri(root, "a.ts"), args, path.join(root, target), texts);
    if (destination === "missing parent") {
      expect(() => apply(root, edit, baseline)).toThrow("Workspace edit destination parent directory must already exist");
      expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe(files["a.ts"]);
      expect(fs.readdirSync(root)).toEqual(["a.ts"]);
      return;
    }
    expect(apply(root, edit, baseline).status).toBe("applied");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("");
    expect(fs.readFileSync(path.join(root, "moved.ts"), "utf8")).toBe("\nexport const old = 1;\n");
  });

  it("rejects invalid native TypeScript offsets before mutation", async () => {
    const root = workspace({ "a.ts": "" });
    const project = {
      codeActions: async () => [{ kind: "refactor.extract.function", command: { command: "_typescript.applyRefactoring", arguments: [{}] } }],
      typeScriptRefactorEdits: async () => ({ body: { edits: [{ fileName: path.join(root, "a.ts"), textChanges: [{ start: { line: 1, offset: 3 }, end: { line: 1, offset: 3 }, newText: "bad" }] }] } }),
    };
    await expect(computeEdit(project, "typescript", uri(root, "a.ts"), { action: "extract", range: range(0, 0), kind: "function" }, undefined, new Map([[uri(root, "a.ts"), ""]]))).rejects.toThrow("outside the document");
    expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("");
  });

  it("does not execute arbitrary commands or commands accompanying an edit", async () => {
    const project = { codeActions: vi.fn(async () => [{ kind: "refactor.extract.function", edit: {}, command: { command: "runAnything" } }]) };
    expect(await computeEdit(project, "go", "file:///a.go", { action: "extract", range: range(0, 1), kind: "function" })).toBeNull();
    expect(await computeEdit(project, "go", "file:///a.go", { action: "move", range: range(0, 1), destination: "b.go" })).toBeNull();
  });

  it("denies mutations under filesystem restrictions while preserving symbol reads", async () => {
    const root = workspace();
    const collect = vi.fn(async () => [{ name: "old", kind: 13, range: range(13, 16), selectionRange: range(13, 16) }]);
    const call = createSymbolSession([{ path: "a.ts", languageId: "typescript", text: "export const old = 1;\n" }], collect, { workspace: root, mutationsAllowed: false });
    await expect(call("refactor", { action: "rename", path: "a.ts", position: { line: 0, character: 13 }, new_name: "renamed" })).rejects.toThrow("filesystem restrictions");
    expect((await call("list_symbols", { path: "a.ts" })).symbols[0].name).toBe("old");
    expect((await call("get_symbol", { id: (await call("list_symbols", { path: "a.ts" })).symbols[0].id })).symbol.name).toBe("old");
  });

  it("denies refactoring a source under a protected manifest prefix", async () => {
    const root = workspace({ "CONVENTIONS/a.ts": "old\n" });
    const project = { alive: () => true, open: () => {}, change: () => {}, analyzed: async () => true, close: async () => {} };
    const call = createSymbolSession([{ path: "CONVENTIONS/a.ts", languageId: "typescript", text: "old\n" }], undefined, {
      workspace: root,
      protectedPrefixes: ["CONVENTIONS"],
      openProject: async () => ({ project, anchors: ["CONVENTIONS/a.ts"] }),
    });
    try {
      await expect(ready(call, "refactor", { action: "rename", path: "CONVENTIONS/a.ts", position: { line: 0, character: 0 }, new_name: "new" })).rejects.toThrow("protected file");
      expect(fs.readFileSync(path.join(root, "CONVENTIONS/a.ts"), "utf8")).toBe("old\n");
    } finally {
      await call.close();
    }
  });

  it("returns not_supported for a server without refactoring and rejects extra operations", async () => {
    const root = workspace();
    const project = { alive: () => true, open: () => {}, change: () => {}, analyzed: async () => true, close: async () => {} };
    const call = createSymbolSession([], undefined, { workspace: root, openProject: async () => ({ project, anchors: ["a.ts"] }) });
    try {
      expect(await ready(call, "refactor", { action: "rename", path: "a.ts", position: { line: 0, character: 13 }, new_name: "renamed" })).toEqual({ status: "not_supported" });
      await expect(call("refactor", { action: "format", path: "a.ts" })).rejects.toThrow("arguments");
      await expect(call("refactor", { action: "rename", path: "a.ts", position: { line: 0, character: 13 }, new_name: "renamed", command: "anything" })).rejects.toThrow("arguments");
    } finally {
      await call.close();
    }
  });

  it("reports language-server shutdown failures after mutations explicitly", async () => {
    const root = workspace();
    const project = {
      alive: () => true,
      open: () => {},
      change: () => {},
      analyzed: async () => true,
      rename: async () => renameEdit(root),
      close: async () => {
        throw new Error("injected shutdown failure");
      },
    };
    const call = createSymbolSession([], undefined, { workspace: root, openProject: async () => ({ project, anchors: ["a.ts"] }) });
    try {
      await expect(ready(call, "refactor", { action: "rename", path: "a.ts", position: { line: 0, character: 13 }, new_name: "renamed" })).rejects.toThrow("Workspace edit was applied, but language-server shutdown failed");
      expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("export const renamed = 1;\n");
    } finally {
      await call.close();
    }
  });

  it("reports unexpected post-commit guard failures without claiming edits were unapplied", async () => {
    const root = workspace();
    const project = {
      alive: () => true,
      open: () => {},
      change: () => {},
      analyzed: async () => true,
      rename: async () => renameEdit(root),
      close: async () => {},
    };
    const collect = vi.fn(async () => [{ name: "old", kind: 13, range: range(13, 16), selectionRange: range(13, 16) }]);
    const call = createSymbolSession([{ path: "a.ts", languageId: "typescript", text: "export const old = 1;\n" }], collect, {
      workspace: root,
      openProject: async () => ({ project, anchors: ["a.ts"] }),
    });
    try {
      await ready(call, "list_symbols", { path: "a.ts" });
      vi.spyOn(Map.prototype, "clear").mockImplementationOnce(() => {
        throw new Error("injected post-commit guard failure");
      });

      await expect(ready(call, "refactor", { action: "rename", path: "a.ts", position: { line: 0, character: 13 }, new_name: "renamed" })).rejects.toThrow("Workspace edit was applied, but a post-commit guard failed");
      expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("export const renamed = 1;\n");
    } finally {
      await call.close();
    }
  });
});

async function ready(call, name, args) {
  const deadline = Date.now() + 60000;
  for (;;) {
    try {
      return await call(name, args);
    } catch (error) {
      if (error.message !== LSP_INITIALIZING || Date.now() >= deadline) throw error;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
  }
}

const executable = process.env.GH_AW_TEST_TYPESCRIPT_LSP;
const required = (process.env.GH_AW_LSP_INTEGRATION_REQUIRED ?? "").split(",").includes("typescript");
describe.skipIf(!executable && !required)("pinned TypeScript semantic refactoring", () => {
  function session(root) {
    expect(executable, "GH_AW_TEST_TYPESCRIPT_LSP must name the pinned server executable").toBeTruthy();
    const toolRoot = path.dirname(path.dirname(executable));
    const scratch = workspace({});
    return createSymbolSession([], undefined, {
      workspace: root,
      openProject: () => openTypeScriptProject(root, toolRoot, scratch),
    });
  }

  it("typescript mcp: native rename mutates declarations and cross-file references; navigation still works", async () => {
    const root = workspace({ "a.ts": "export function old(n: number) { return n + 1; }\n", "b.ts": "import { old } from './a';\nexport const result = old(2);\n", "tsconfig.json": '{"include":["*.ts"]}' });
    const call = session(root);
    try {
      const before = await ready(call, "find_symbol", { query: "old" });
      expect(before.symbols.some(symbol => symbol.name === "old")).toBe(true);
      expect((await ready(call, "refactor", { action: "rename", path: "a.ts", position: { line: 0, character: 16 }, new_name: "increment" })).status).toBe("applied");
      expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).toBe("export function increment(n: number) { return n + 1; }\n");
      expect(fs.readFileSync(path.join(root, "b.ts"), "utf8")).toBe("import { increment } from './a';\nexport const result = increment(2);\n");
      const after = await ready(call, "find_symbol", { query: "increment" });
      const symbol = after.symbols.find(item => item.name === "increment");
      expect((await ready(call, "find_references", { id: symbol.id })).references.some(item => item.path === "b.ts")).toBe(true);
      expect((await call("get_symbol", { id: before.symbols[0].id })).symbol.name).toBe(before.symbols[0].name);
    } finally {
      await call.close();
    }
  }, 90000);

  it("typescript mcp: native extract function mutates source without executing the apply command", async () => {
    const root = workspace({ "a.ts": "export function calculate(n: number) {\n  const doubled = n * 2;\n  return doubled + 1;\n}\n", "tsconfig.json": '{"include":["*.ts"]}' });
    const call = session(root);
    try {
      const result = await ready(call, "refactor", { action: "extract", path: "a.ts", range: { start: { line: 1, character: 2 }, end: { line: 2, character: 21 } }, kind: "function" });
      expect(result.status).toBe("applied");
      const text = fs.readFileSync(path.join(root, "a.ts"), "utf8");
      expect(text).not.toBe("export function calculate(n: number) {\n  const doubled = n * 2;\n  return doubled + 1;\n}\n");
      const symbols = await documentSymbols({ path: "a.ts", languageId: "typescript", text }, path.dirname(path.dirname(executable)), workspace({}));
      const countSymbols = items => items.reduce((count, symbol) => count + 1 + (symbol.children ? countSymbols(symbol.children) : 0), 0);
      expect(countSymbols(symbols)).toBeGreaterThanOrEqual(2);
    } finally {
      await call.close();
    }
  }, 90000);

  it.each(["existing", "new"])(
    "typescript mcp: native move updates a %s destination and cross-file imports",
    async destination => {
      const files = { "a.ts": "export function old(n: number) { return n + 1; }\n", "b.ts": "import { old } from './a';\nexport const result = old(2);\n", "tsconfig.json": '{"include":["*.ts"]}' };
      if (destination === "existing") files["moved.ts"] = "";
      const root = workspace(files);
      const call = session(root);
      try {
        const result = await ready(call, "refactor", { action: "move", path: "a.ts", range: { start: { line: 0, character: 0 }, end: { line: 1, character: 0 } }, destination: "moved.ts" });
        expect(result.status).toBe("applied");
        expect(fs.readFileSync(path.join(root, "a.ts"), "utf8")).not.toContain("function old");
        expect(fs.readFileSync(path.join(root, "moved.ts"), "utf8")).toContain("export function old");
        expect(fs.readFileSync(path.join(root, "b.ts"), "utf8")).toMatch(/from ["']\.\/moved["']/u);
      } finally {
        await call.close();
      }
    },
    90000
  );
});
