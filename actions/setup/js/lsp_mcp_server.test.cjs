import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { Readable, Writable } from "node:stream";
import { pathToFileURL } from "node:url";
import { describe, expect, it, vi } from "vitest";

const require = createRequire(import.meta.url);
const { createSymbolSession, loadBackends, serve, MAX_FILE_BYTES } = require("./lsp_mcp_server.cjs");
const { applyWorkspaceEdit } = require("./lsp_refactor.cjs");
const { documentSymbols, findProjectAnchors, openTypeScriptProject } = require("./lsp_mcp_typescript.cjs");
const { LspMcpUnavailableError, LSP_INITIALIZING, LSP_WARMUP_ID, LSP_STALE_ID } = require("./lsp_mcp_common.cjs");
const { snapshotSources } = require("./lsp_mcp_snapshot.cjs");
const source = { path: "src/app.ts", languageId: "typescript", text: "export class Example { check() { return true; } }" };
const range = (start, end) => ({ start: { line: 0, character: start }, end: { line: 0, character: end } });
const declaration = (name, start = 0, end = 4) => ({ name, kind: 12, range: range(start, end), selectionRange: range(start, end) });
const message = (id, method, params) => ({ jsonrpc: "2.0", id, method, params });

async function requests(call, messages) {
  let output = "";
  const input = messages.map(msg => JSON.stringify(msg) + "\n").join("");
  await serve(
    call,
    Readable.from([Buffer.from(input.slice(0, 13)), Buffer.from(input.slice(13))]),
    new Writable({
      write(chunk, _encoding, callback) {
        output += chunk.toString();
        callback();
      },
    })
  );
  return output.trim().split("\n").map(JSON.parse);
}

const payload = reply => JSON.parse(reply.result.content[0].text);

async function callWhenReady(call, name, args) {
  const deadline = Date.now() + 65000;
  for (;;) {
    try {
      return await call(name, args);
    } catch (error) {
      if (error.message !== LSP_INITIALIZING || Date.now() >= deadline) throw error;
      await new Promise(resolve => setTimeout(resolve, 20));
    }
  }
}

describe("LSP MCP", () => {
  it("advertises guarded refactoring and unchanged symbol reads with reusable IDs", async () => {
    const collect = vi.fn(async () => [{ ...declaration("Example", 0, 45), children: [declaration("check", 23, 28)] }, declaration("check", 39, 43)]);
    const call = createSymbolSession([source], collect, { mutationsAllowed: true });
    const [init, list, read] = await requests(call, [
      message(1, "initialize", { protocolVersion: "2025-06-18" }),
      message(undefined, "notifications/initialized"),
      message(2, "tools/list"),
      message(3, "tools/call", { name: "list_symbols", arguments: { path: source.path } }),
    ]);
    expect(init.result.protocolVersion).toBe("2025-06-18");
    expect(list.result.tools.map(tool => [tool.name, tool.annotations.readOnlyHint])).toEqual([
      ["list_symbols", true],
      ["get_symbol", true],
      ["find_symbol", true],
      ["find_references", true],
      ["refactor", false],
    ]);
    const symbols = payload(read).symbols;
    expect(new Set(symbols.map(symbol => symbol.id)).size).toBe(3);
    expect(symbols[1].parent_id).toBe(symbols[0].id);
    const [resolved, listedAgain, mutation] = await requests(call, [
      message(4, "tools/call", { name: "get_symbol", arguments: { id: symbols[1].id } }),
      message(5, "tools/call", { name: "list_symbols", arguments: { path: source.path } }),
      message(6, "tools/call", { name: "rename", arguments: { id: symbols[1].id } }),
    ]);
    expect(payload(resolved)).toEqual({ symbol: symbols[1] });
    expect(payload(listedAgain).symbols).toEqual(symbols);
    expect(mutation.result.isError).toBe(true);
    expect(collect).toHaveBeenCalledOnce();

    const fresh = createSymbolSession([source], collect);
    const [stale] = await requests(fresh, [message(7, "tools/call", { name: "get_symbol", arguments: { id: symbols[1].id } })]);
    expect(stale.result).toMatchObject({ isError: true, content: [{ text: expect.stringContaining("stale") }] });
    expect((await fresh("list_symbols", { path: source.path })).symbols[1].id).not.toBe(symbols[1].id);
  });

  it.each([undefined, false])("serves navigation but hides and denies refactoring when mutation permission is %s", async mutationsAllowed => {
    const call = createSymbolSession([source], async () => [declaration("Example")], { mutationsAllowed });
    const [list, read, denied] = await requests(call, [
      message(1, "tools/list"),
      message(2, "tools/call", { name: "list_symbols", arguments: { path: source.path } }),
      message(3, "tools/call", { name: "refactor", arguments: { action: "rename", path: source.path, position: range(0, 0).start, new_name: "New" } }),
    ]);
    expect(list.result.tools.map(tool => tool.name)).toEqual(["list_symbols", "get_symbol", "find_symbol", "find_references"]);
    expect(payload(read).symbols).toMatchObject([{ name: "Example" }]);
    expect(denied.result).toMatchObject({ isError: true, content: [{ text: expect.stringContaining("tools.lsp.refactor: true") }] });
  });

  it("rejects engine-protected source paths before requesting edits", async () => {
    const openProject = vi.fn();
    const call = createSymbolSession([], undefined, { mutationsAllowed: true, protectedFiles: ["CONVENTIONS.md"], protectedPathPrefixes: ["instructions/"], openProject });
    for (const relative of ["instructions/nested/settings.ts", "nested/CONVENTIONS.md"]) {
      await expect(call("refactor", { action: "rename", path: relative, position: range(0, 0).start, new_name: "New" })).rejects.toThrow("Refactor source is a protected file");
    }
    expect(openProject).not.toHaveBeenCalled();
  });

  it("rejects protected text edit and creation targets throughout a workspace edit", () => {
    const workspace = path.resolve("fixture-workspace");
    const apply = edit =>
      applyWorkspaceEdit(
        workspace,
        edit,
        new Map(),
        file => file.endsWith(".ts"),
        [],
        () => undefined,
        ["instructions/"]
      );
    const uri = file => pathToFileURL(path.join(workspace, file)).href;
    const changes = target => ({ changes: { [uri(target)]: [{ range: range(0, 0), newText: "new" }] } });
    expect(() => apply(changes("instructions/nested/settings.ts"))).toThrow("Workspace edit targets a protected file");
    expect(() => apply({ documentChanges: [{ kind: "create", uri: uri("instructions/new.ts") }] })).toThrow("Workspace edit targets a protected file");
    expect(() => apply(changes("src/instructions/settings.ts"))).toThrow("Workspace edit targets an uncaptured file");
  });

  it("never passes unknown, absolute, metadata, or traversing paths to LSP", async () => {
    const collect = vi.fn();
    const call = createSymbolSession([source], collect);
    for (const pathname of ["absent.ts", "/src/app.ts", "../src/app.ts", "src/../app.ts", "file:///src/app.ts", ".git/app.ts", "src\\app.ts", "node_modules/pkg/app.ts"]) {
      await expect(call("list_symbols", { path: pathname })).rejects.toThrow();
    }
    await expect(call("list_symbols", { path: source.path, command: "anything" })).rejects.toThrow();
    expect(collect).not.toHaveBeenCalled();
  });

  it("bounds pagination, filters invalid positions, and never evicts issued IDs", async () => {
    const call = createSymbolSession([source], async () => [declaration("invalid", 0, 9999), ...Array.from({ length: 501 }, (_, i) => declaration(`symbol${i}`))]);
    const first = await call("list_symbols", { path: source.path });
    const last = await call("list_symbols", { path: source.path, offset: 450 });
    expect(first).toMatchObject({ next_offset: 50, truncated: true });
    expect(first.symbols).toHaveLength(50);
    expect(first.symbols[0].name).toBe("symbol0");
    expect(last).toMatchObject({ next_offset: null, truncated: true });
    expect(last.symbols.at(-1).name).toBe("symbol499");
    expect((await call("get_symbol", { id: first.symbols[0].id })).symbol).toEqual(first.symbols[0]);
  });

  it("confines, filters, deduplicates, and pages workspace symbols and references from a warm project", async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-workspace-"));
    try {
      fs.mkdirSync(path.join(workspace, "src"));
      fs.mkdirSync(path.join(workspace, "pkg"));
      fs.mkdirSync(path.join(workspace, "node_modules/dep"), { recursive: true });
      fs.writeFileSync(path.join(workspace, "tsconfig.json"), "{}");
      fs.writeFileSync(path.join(workspace, "pkg/jsconfig.json"), "{}");
      fs.writeFileSync(path.join(workspace, "src/app.ts"), "export class Example {\n  check() { return true; }\n}\n");
      fs.writeFileSync(path.join(workspace, "src/types.d.ts"), "declare const Example: number;\n");
      fs.writeFileSync(path.join(workspace, "pkg/use.js"), "new Example().check();\n");
      fs.writeFileSync(path.join(workspace, "node_modules/dep/index.js"), "class Example {}\n");
      const uri = relative => `file://${path.join(workspace, relative)}`;
      const at = (relative, line, start, end) => ({ uri: uri(relative), range: { start: { line, character: start }, end: { line, character: end } } });
      const opened = [];
      const project = {
        alive: () => true,
        open: vi.fn(document => opened.push(path.relative(workspace, new URL(document.uri).pathname))),
        change: vi.fn(document => opened.push(`~${path.relative(workspace, new URL(document.uri).pathname)}`)),
        analyzed: vi.fn(async () => true),
        closeDocument: vi.fn(),
        workspaceSymbols: vi.fn(async query => [
          { name: query, kind: 5, location: { uri: uri("src/app.ts"), range: { start: { line: 0, character: 0 }, end: { line: 2, character: 1 } } } },
          { name: query, kind: 5, location: at("node_modules/dep/index.js", 0, 0, 16) },
          { name: query, kind: 5, location: { uri: "file:///typescript/node_modules/typescript/lib/lib.d.ts", range: range(0, 1) } },
          { name: query, kind: 5, location: at("src/app.ts", 99, 0, 1) },
          ...Array.from({ length: 60 }, (_, i) => ({ name: `${query}${i}`, kind: 6, location: at("src/app.ts", 1, 2, 7) })),
        ]),
        references: vi.fn(async () => [at("pkg/use.js", 0, 4, 11), at("src/app.ts", 0, 13, 20), at("pkg/use.js", 0, 4, 11), { uri: "file:///etc/passwd", range: range(0, 1) }]),
        close: vi.fn(async () => {}),
      };
      const openProject = vi.fn(async () => ({ project, anchors: findProjectAnchors(workspace) }));
      expect(findProjectAnchors(workspace)).toEqual(["src/app.ts", "pkg/use.js"]);
      const call = createSymbolSession([], undefined, { workspace, openProject });
      call.warm();
      for (const args of [{}, { query: "" }, { query: "x", path: "../src" }, { query: "x", path: "/etc" }, { query: "x", kind: 27 }, { query: "x", offset: -1 }, { query: "x\n" }, { query: "x", extra: 1 }]) {
        await expect(call("find_symbol", args)).rejects.toThrow("Expected");
      }
      const found = await callWhenReady(call, "find_symbol", { query: "Example", path: "src/", kind: 5 });
      expect(found).toMatchObject({ next_offset: null, truncated: false });
      expect(found.symbols).toEqual([
        {
          id: expect.any(String),
          path: "src/app.ts",
          name: "Example",
          kind: 5,
          range: { start: { line: 0, character: 0 }, end: { line: 2, character: 1 } },
          selectionRange: { start: { line: 0, character: 13 }, end: { line: 0, character: 20 } },
        },
      ]);
      expect(project.workspaceSymbols).toHaveBeenCalledTimes(2);
      expect(opened).toEqual(["src/app.ts", "pkg/use.js", "~src/app.ts", "~pkg/use.js"]);
      expect(project.analyzed).toHaveBeenCalledTimes(2);
      expect((await call("get_symbol", { id: found.symbols[0].id })).symbol).toEqual(found.symbols[0]);
      const methods = await call("find_symbol", { query: "Example", kind: 6 });
      expect(methods.symbols).toHaveLength(50);
      expect((await call("find_symbol", { query: "Example", kind: 6, offset: methods.next_offset })).symbols).toHaveLength(10);
      expect(project.workspaceSymbols).toHaveBeenCalledTimes(4);
      const references = await call("find_references", { id: found.symbols[0].id });
      expect(references).toEqual({
        references: [
          { path: "pkg/use.js", range: range(4, 11) },
          { path: "src/app.ts", range: range(13, 20) },
        ],
        next_offset: null,
        truncated: false,
      });
      expect(project.references).toHaveBeenCalledWith(uri("src/app.ts"), { line: 0, character: 13 });
      await expect(call("find_references", { id: "00000000-0000-4000-8000-000000000000" })).rejects.toThrow("stale");
      expect(openProject).toHaveBeenCalledOnce();
      await call.close();
      expect(project.close).toHaveBeenCalledOnce();
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("warms before a symbol query, reports initialization immediately, then returns symbols", async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-slow-"));
    try {
      fs.writeFileSync(path.join(workspace, "app.ts"), "export const Slow = 1;\n");
      const loaded = Promise.withResolvers();
      const started = Promise.withResolvers();
      const project = {
        alive: () => true,
        open: vi.fn(),
        change: vi.fn(),
        analyzed: vi.fn(() => {
          started.resolve();
          return loaded.promise.then(() => true);
        }),
        closeDocument: vi.fn(),
        workspaceSymbols: vi.fn(async () => [{ name: "Slow", kind: 14, location: { uri: `file://${path.join(workspace, "app.ts")}`, range: range(13, 17) } }]),
        references: vi.fn(async () => []),
        close: vi.fn(async () => {}),
      };
      const openProject = vi.fn(async () => ({ project, anchors: ["app.ts"] }));
      const collect = vi.fn(async () => [declaration("Slow", 13, 17)]);
      const call = createSymbolSession([{ path: "app.ts", languageId: "typescript", text: "export const Slow = 1;\n" }], collect, { workspace, openProject });
      const tool = (name, args) => requests(call, [message(1, "tools/call", { name, arguments: args })]).then(([reply]) => reply.result);
      try {
        await requests(call, [message(1, "tools/list")]);
        expect(openProject).not.toHaveBeenCalled();
        expect(await tool("get_symbol", { id: LSP_WARMUP_ID })).toMatchObject({ isError: true, content: [{ text: LSP_STALE_ID }] });
        await started.promise;
        await tool("get_symbol", { id: LSP_WARMUP_ID });
        expect(openProject).toHaveBeenCalledOnce();
        for (const [name, args] of [
          ["find_symbol", { query: "Slow" }],
          ["list_symbols", { path: "app.ts" }],
        ]) {
          expect(await tool(name, args)).toMatchObject({ isError: true, content: [{ text: LSP_INITIALIZING }] });
        }
        expect(project.workspaceSymbols).not.toHaveBeenCalled();
        expect(collect).not.toHaveBeenCalled();
        loaded.resolve();
        expect((await callWhenReady(call, "find_symbol", { query: "Slow" })).symbols).toMatchObject([{ path: "app.ts", name: "Slow" }]);
        expect((await call("list_symbols", { path: "app.ts" })).symbols).toMatchObject([{ path: "app.ts", name: "Slow" }]);
        expect(project.workspaceSymbols).toHaveBeenCalledOnce();
      } finally {
        loaded.resolve();
        await call.close();
      }
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("closes an unready workspace without hiding its failure or disabling snapshot reads", async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-unready-"));
    const file = { path: "app.ts", languageId: "typescript", text: "Slow" };
    fs.writeFileSync(path.join(workspace, file.path), file.text);
    const project = { alive: () => true, open: vi.fn(), analyzed: vi.fn(async () => false), workspaceSymbols: vi.fn(), close: vi.fn(async () => {}) };
    const openProject = vi.fn(async () => ({ project, anchors: [file.path] }));
    const call = createSymbolSession([file], async () => [declaration("Slow")], { workspace, openProject });
    try {
      call.warm();
      await expect(callWhenReady(call, "find_symbol", { query: "Slow" })).rejects.toThrow(/^LSP workspace server did not become ready within the startup limit$/u);
      await expect(call("find_symbol", { query: "Slow" })).rejects.toThrow("startup limit");
      expect(project.workspaceSymbols).not.toHaveBeenCalled();
      expect(openProject).toHaveBeenCalledOnce();
      expect(project.close).toHaveBeenCalledOnce();
      expect((await call("list_symbols", { path: file.path })).symbols).toMatchObject([{ name: "Slow" }]);
    } finally {
      await call.close();
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("counts restarts after successful refactors against the workspace startup limit", async () => {
    const file = "app.ts";
    const text = "export const old = 1;\n";
    const result = { status: "applied", files: [file] };
    const apply = vi.fn(() => result);
    // Isolate the Linux-only filesystem transaction from the server lifecycle.
    const serverPath = require.resolve("./lsp_mcp_server.cjs");
    const cachedServer = require.cache[serverPath];
    const transaction = require.cache[require.resolve("./lsp_refactor.cjs")];
    const transactionExports = transaction.exports;
    let createTestSession;
    try {
      transaction.exports = { ...transactionExports, captureWorkspace: () => new Map([[file, { text }]]), applyWorkspaceEdit: apply };
      delete require.cache[serverPath];
      ({ createSymbolSession: createTestSession } = require(serverPath));
    } finally {
      require.cache[serverPath] = cachedServer;
      transaction.exports = transactionExports;
    }

    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-refactor-launches-"));
    const rename = async (uri, _position, newText) => ({ changes: { [uri]: [{ range: range(13, 16), newText }] } });
    const close = vi.fn(async () => {});
    const openProject = vi.fn(async () => ({
      project: { alive: () => true, open: () => {}, change: () => {}, analyzed: async () => true, rename, close },
      anchors: [file],
    }));
    const call = createTestSession([], undefined, { workspace, openProject, mutationsAllowed: true });
    const refactor = new_name => callWhenReady(call, "refactor", { action: "rename", path: file, position: { line: 0, character: 13 }, new_name });
    try {
      fs.writeFileSync(path.join(workspace, file), text);
      for (const name of ["one", "two", "six"]) {
        expect(await refactor(name)).toEqual(result);
      }
      await expect(refactor("ten")).rejects.toThrow(/^LSP workspace server is unavailable for this session$/u);
      expect(apply).toHaveBeenCalledTimes(3);
      expect(openProject).toHaveBeenCalledTimes(3);
      expect(close).toHaveBeenCalledTimes(3);
    } finally {
      await call.close();
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("refreshes repeated workspace queries while preserving pagination and pending retries", async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-refresh-"));
    try {
      fs.writeFileSync(path.join(workspace, "app.ts"), "Alpha\n".repeat(65));
      const uri = `file://${path.join(workspace, "app.ts")}`;
      const location = line => ({ uri, range: { start: { line, character: 0 }, end: { line, character: 5 } } });
      let updated = false;
      let holdReferences = false;
      let releaseReferences = () => {};
      const project = {
        alive: () => true,
        open: vi.fn(),
        change: vi.fn(),
        analyzed: vi.fn(async () => true),
        closeDocument: vi.fn(),
        workspaceSymbols: vi.fn(async () => (updated ? [{ name: "Alpha", kind: 12, location: location(0) }] : Array.from({ length: 60 }, (_, index) => ({ name: `Alpha${index}`, kind: 12, location: location(0) })))),
        references: vi.fn(async () => {
          if (holdReferences) return await new Promise(resolve => (releaseReferences = () => resolve([location(64)])));
          return updated ? [location(64)] : Array.from({ length: 60 }, (_, index) => location(index));
        }),
        close: vi.fn(async () => {}),
      };
      const call = createSymbolSession([], undefined, { workspace, openProject: async () => ({ project, anchors: ["app.ts"] }), callDeadlineMs: 20 });
      try {
        const first = await callWhenReady(call, "find_symbol", { query: "Alpha" });
        expect(first.symbols).toHaveLength(50);
        const references = await call("find_references", { id: first.symbols[0].id });
        expect(references.references).toHaveLength(50);

        updated = true;
        const nextSymbols = await call("find_symbol", { query: "Alpha", offset: first.next_offset });
        const nextReferences = await call("find_references", { id: first.symbols[0].id, offset: references.next_offset });
        expect(nextSymbols.symbols.map(symbol => symbol.name)).toEqual(Array.from({ length: 10 }, (_, index) => `Alpha${50 + index}`));
        expect(nextReferences.references).toHaveLength(10);
        expect(project.workspaceSymbols).toHaveBeenCalledTimes(1);
        expect(project.references).toHaveBeenCalledTimes(1);

        expect((await call("find_symbol", { query: "Alpha" })).symbols.map(symbol => symbol.name)).toEqual(["Alpha"]);
        expect((await call("find_references", { id: first.symbols[0].id })).references).toEqual([{ path: "app.ts", range: location(64).range }]);
        expect(project.workspaceSymbols).toHaveBeenCalledTimes(2);
        expect(project.references).toHaveBeenCalledTimes(2);

        holdReferences = true;
        await expect(call("find_references", { id: first.symbols[1].id })).rejects.toThrow("still running; retry shortly");
        releaseReferences();
        await new Promise(resolve => setImmediate(resolve));
        expect((await call("find_references", { id: first.symbols[1].id })).references).toEqual([{ path: "app.ts", range: location(64).range }]);
        expect(project.references).toHaveBeenCalledTimes(3);
      } finally {
        await call.close();
      }
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("routes snapshot listing, workspace search, and references across backends", async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-multi-"));
    try {
      fs.writeFileSync(path.join(workspace, "app.ts"), "export const Shared = 1;\n");
      fs.writeFileSync(path.join(workspace, "main.go"), "package main\n\nfunc Shared() {}\n");
      fs.writeFileSync(path.join(workspace, "lib.lua"), "local shared = 1\n");
      const uri = relative => `file://${path.join(workspace, relative)}`;
      const fakeProject = (relative, name, start, line = 0, foreign = "lib.lua") => ({
        alive: () => true,
        open: vi.fn(),
        change: vi.fn(),
        analyzed: vi.fn(async () => true),
        closeDocument: vi.fn(),
        workspaceSymbols: vi.fn(async () => [
          { name, kind: 12, location: { uri: uri(relative), range: { start: { line, character: 0 }, end: { line, character: start + 6 } } } },
          // Results for another backend's files are dropped.
          { name, kind: 12, location: { uri: uri(foreign), range: range(0, 1) } },
        ]),
        references: vi.fn(async () => [{ uri: uri(relative), range: range(0, 1) }]),
        supportsReferences: true,
        close: vi.fn(async () => {}),
      });
      const projects = { typescript: fakeProject("app.ts", "Shared", 13), go: fakeProject("main.go", "main.Shared", 5, 2), lua: fakeProject("lib.lua", "shared", 6, 0, "app.ts") };
      const backend = (name, extensions, extra = {}) => ({ name, extensions, documentSymbols: vi.fn(async () => [declaration(name)]), openProject: vi.fn(), ...extra });
      const backends = [backend("go", { ".go": "go" }), backend("lua", { ".lua": "lua" }, { references: false }), backend("typescript", { ".ts": "typescript" })];
      const openProject = vi.fn(async (_root, selected) => ({
        project: projects[selected.name],
        anchors: [Object.keys(selected.extensions)[0] === ".go" ? "main.go" : Object.keys(selected.extensions)[0] === ".lua" ? "lib.lua" : "app.ts"],
      }));
      const snapshot = [source, { path: "main.go", languageId: "go", text: "package main" }];
      const call = createSymbolSession(snapshot, undefined, { workspace, backends, openProject });
      expect((await call("list_symbols", { path: "main.go" })).symbols).toMatchObject([{ name: "go" }]);
      expect((await call("list_symbols", { path: source.path })).symbols).toMatchObject([{ name: "typescript" }]);
      expect(backends[0].documentSymbols).toHaveBeenCalledOnce();
      expect(() => createSymbolSession([{ path: "x.py", languageId: "python", text: "" }], undefined, { backends })).toThrow("Invalid source");

      const found = await callWhenReady(call, "find_symbol", { query: "shared" });
      expect(found.symbols.map(symbol => [symbol.path, symbol.name, symbol.selectionRange.start])).toEqual([
        ["main.go", "main.Shared", { line: 2, character: 5 }],
        ["lib.lua", "shared", { line: 0, character: 6 }],
        ["app.ts", "Shared", { line: 0, character: 13 }],
      ]);
      expect(found).not.toHaveProperty("unavailable");
      const [goSymbol, luaSymbol, tsSymbol] = found.symbols;
      expect((await call("find_references", { id: goSymbol.id })).references).toEqual([{ path: "main.go", range: range(0, 1) }]);
      expect(projects.go.references).toHaveBeenCalledWith(uri("main.go"), { line: 2, character: 5 });
      await expect(call("find_references", { id: luaSymbol.id })).rejects.toThrow("find_references is not supported for lua files");
      expect(projects.lua.references).not.toHaveBeenCalled();
      projects.typescript.supportsReferences = false;
      await expect(call("find_references", { id: tsSymbol.id })).rejects.toThrow("find_references is not supported for typescript files");

      expect((await call("find_symbol", { query: "x", path: "app.ts" })).symbols).toMatchObject([{ path: "app.ts" }]);
      expect(projects.go.workspaceSymbols).toHaveBeenCalledOnce();
      projects.lua.workspaceSymbols.mockRejectedValueOnce(new Error("crash"));
      const partial = await call("find_symbol", { query: "other" });
      expect(partial.unavailable).toEqual([{ language: "lua", error: "Language server could not find workspace symbols" }]);
      expect(partial.symbols.map(symbol => symbol.path)).toEqual(["main.go", "app.ts"]);
      await call.close();
      for (const project of Object.values(projects)) expect(project.close).toHaveBeenCalledOnce();
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("supports document-only backends, sanitized startup errors, and backend readiness", async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-partial-"));
    try {
      fs.writeFileSync(path.join(workspace, "a.md"), "# Title\n");
      const uri = `file://${path.join(workspace, "a.md")}`;
      const project = {
        alive: () => true,
        open: vi.fn(),
        change: vi.fn(),
        analyzed: vi.fn(async () => true),
        closeDocument: vi.fn(),
        workspaceSymbols: vi.fn(async () => [{ name: "Title", kind: 15, location: { uri, range: { start: { line: 0, character: 0 }, end: { line: 0, character: 7 } } } }]),
        references: vi.fn(async () => []),
        close: vi.fn(async () => {}),
      };
      const ready = vi.fn(async () => {});
      const yaml = { name: "yaml", extensions: { ".yml": "yaml" }, workspaceSymbols: false, references: false, documentSymbols: vi.fn(async () => [declaration("key")]), openProject: vi.fn() };
      const markdown = { name: "markdown", extensions: { ".md": "markdown" }, ready, documentSymbols: vi.fn(async () => []), openProject: vi.fn() };
      const snapshot = [{ path: "c.yml", languageId: "yaml", text: "key: 1" }];
      const openProject = vi.fn(async () => ({ project, anchors: ["a.md"] }));

      const yamlOnly = createSymbolSession(snapshot, undefined, { workspace, backends: [yaml], openProject });
      yamlOnly.warm();
      expect((await yamlOnly("list_symbols", { path: "c.yml" })).symbols).toMatchObject([{ name: "key" }]);
      await expect(yamlOnly("find_symbol", { query: "key" })).rejects.toThrow("find_symbol is not supported for yaml files");
      expect(openProject).not.toHaveBeenCalled();

      const mixed = createSymbolSession(snapshot, undefined, { workspace, backends: [markdown, yaml], openProject });
      const found = await callWhenReady(mixed, "find_symbol", { query: "Title" });
      expect(found.symbols).toMatchObject([{ path: "a.md", name: "Title" }]);
      expect(found).not.toHaveProperty("unavailable");
      expect(ready).toHaveBeenCalledWith(project, uri, expect.any(Number));
      expect(project.analyzed).not.toHaveBeenCalled();
      await expect(mixed("find_symbol", { query: "key", path: "c.yml" })).rejects.toThrow("find_symbol is not supported for yaml files");
      const [yamlSymbol] = (await mixed("list_symbols", { path: "c.yml" })).symbols;
      await expect(mixed("find_references", { id: yamlSymbol.id })).rejects.toThrow("find_references is not supported for yaml files");
      await mixed.close();

      const failing = createSymbolSession([], undefined, {
        workspace,
        backends: [markdown],
        openProject: vi.fn(async () => {
          throw new LspMcpUnavailableError("No Markdown root marker in the workspace");
        }),
      });
      await expect(callWhenReady(failing, "find_symbol", { query: "Title" })).rejects.toThrow("No Markdown root marker in the workspace");
      const fail = vi.fn(async () => {
        throw new Error(`secret ${workspace}`);
      });
      const generic = createSymbolSession([], undefined, {
        workspace,
        backends: [markdown],
        openProject: fail,
      });
      await expect(callWhenReady(generic, "find_symbol", { query: "Title" })).rejects.toThrow(/^Language server could not find workspace symbols$/u);
      await expect(generic("find_symbol", { query: "Title" })).rejects.toThrow(/^Language server could not find workspace symbols$/u);
      expect(fail).toHaveBeenCalledOnce();
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });

  it("selects only known built-in backends", () => {
    expect(loadBackends([]).map(backend => backend.name)).toEqual(["typescript"]);
    expect(loadBackends(["go", "typescript"]).map(backend => backend.name)).toEqual(["go", "typescript"]);
    const [markdown, yaml] = loadBackends(["markdown", "yaml"]);
    expect(markdown).toMatchObject({ name: "markdown", extensions: { ".md": "markdown", ".markdown": "markdown" } });
    expect(markdown.workspaceSymbols).not.toBe(false);
    expect(markdown.references).not.toBe(false);
    expect(yaml).toMatchObject({ name: "yaml", extensions: { ".yaml": "yaml", ".yml": "yaml" }, workspaceSymbols: false, references: false });
    expect(loadBackends(["csharp", "java", "python", "rust", "typescript"]).map(backend => backend.name)).toEqual(["csharp", "java", "python", "rust", "typescript"]);
    expect(() => loadBackends(["ruby"])).toThrow("Unknown");
    expect(() => loadBackends(["go", "go"])).toThrow("Unknown");
  });

  it("fails closed on oversized MCP frames without dispatching them", async () => {
    const call = vi.fn();
    await expect(requests(call, [message(1, "tools/call", { name: "list_symbols", arguments: { path: "x".repeat(20000) } })])).rejects.toThrow("Oversized");
    expect(call).not.toHaveBeenCalled();
  });
});

it.skipIf(process.platform !== "linux")("captures only bounded, tracked primary-checkout source without following links", () => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-snapshot-"));
  const git = (...args) => execFileSync("/usr/bin/git", args, { cwd: root });
  try {
    git("init", "--quiet");
    fs.mkdirSync(path.join(root, "src"));
    fs.writeFileSync(path.join(root, source.path), source.text);
    fs.writeFileSync(path.join(root, "scratch.ts"), "function untracked() {}");
    fs.writeFileSync(path.join(root, "tsconfig.json"), '{"compilerOptions":{"plugins":[{"name":"untrusted"}]}}');
    fs.writeFileSync(path.join(root, "big.ts"), "x".repeat(MAX_FILE_BYTES + 1));
    fs.writeFileSync(path.join(root, "secret.ts"), "/* -----BEGIN PRIVATE KEY----- */");
    fs.writeFileSync(path.join(root, "Uppercase.TS"), "export const uppercase = true;");
    fs.writeFileSync(path.join(root, "skip.js"), "function skip() {}");
    fs.symlinkSync(source.path, path.join(root, "link.ts"));
    git("add", "--", source.path, "secret.ts", "big.ts", "tsconfig.json", "skip.js", "link.ts", "Uppercase.TS");
    const result = snapshotSources(root, { ".ts": "typescript" });
    expect(JSON.parse(result.snapshot)).toEqual([source, { path: "Uppercase.TS", languageId: "typescript", text: "export const uppercase = true;" }]);
    expect(result.omitted).toBe(3);
  } finally {
    fs.rmSync(root, { force: true, recursive: true });
  }
});

const pinnedModules = process.env.GH_AW_TEST_TYPESCRIPT_LSP_MODULES;
// CI sets GH_AW_LSP_INTEGRATION_REQUIRED so missing provisioning fails instead of skipping.
const requiredLanguages = new Set((process.env.GH_AW_LSP_INTEGRATION_REQUIRED ?? "").split(",").map(value => value.trim()));
const skipPinned = language => !pinnedModules && !requiredLanguages.has(language);
const pinnedRoot = () => {
  expect(pinnedModules, "GH_AW_TEST_TYPESCRIPT_LSP_MODULES must point to the pinned node_modules").toBeTruthy();
  return pinnedModules;
};

it.skipIf(skipPinned("typescript"))("typescript mcp: queries the pinned TypeScript server without a workspace root", async () => {
  const modules = pinnedRoot();
  const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-server-"));
  try {
    const call = createSymbolSession([source], document => documentSymbols(document, modules, scratch));
    const { symbols } = await call("list_symbols", { path: source.path });
    expect(symbols.map(symbol => symbol.name)).toEqual(["Example", "check"]);
    expect((await call("get_symbol", { id: symbols[1].id })).symbol).toEqual(symbols[1]);
  } finally {
    fs.rmSync(scratch, { force: true, recursive: true });
  }
});

for (const [language, extension, files] of [
  ["typescript", "ts", { "tsconfig.json": '{"include":["src"]}', "src/a.ts": "export class Greeter {\n  greet(name: string) { return name; }\n}\n", "src/b.ts": 'import { Greeter } from "./a";\nnew Greeter().greet("x");\n' }],
  ["javascript", "js", { "jsconfig.json": '{"include":["src"]}', "src/a.js": "export class Greeter {\n  greet(name) { return name; }\n}\n", "src/b.js": 'import { Greeter } from "./a";\nnew Greeter().greet("x");\n' }],
]) {
  it.skipIf(skipPinned(language))(
    `${language} mcp: finds workspace symbols and cross-file references with the pinned TypeScript server`,
    async () => {
      const modules = pinnedRoot();
      const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-workspace-"));
      const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-server-"));
      try {
        fs.mkdirSync(path.join(workspace, "src"));
        for (const [name, text] of Object.entries(files)) fs.writeFileSync(path.join(workspace, name), text);
        const filename = `src/a.${extension}`;
        const call = createSymbolSession([{ path: filename, languageId: language, text: files[filename] }], document => documentSymbols(document, modules, scratch), {
          workspace,
          openProject: root => openTypeScriptProject(root, modules, scratch),
        });
        call.warm();
        try {
          expect((await callWhenReady(call, "list_symbols", { path: filename })).symbols.map(symbol => symbol.name)).toEqual(["Greeter", "greet"]);
          const { symbols } = await call("find_symbol", { query: "greet", kind: 6 });
          expect(symbols.map(symbol => [symbol.path, symbol.name, symbol.selectionRange.start])).toEqual([[filename, "greet", { line: 1, character: 2 }]]);
          expect((await call("find_references", { id: symbols[0].id })).references).toEqual([{ path: `src/b.${extension}`, range: { start: { line: 1, character: 14 }, end: { line: 1, character: 19 } } }]);
        } finally {
          await call.close();
        }
      } finally {
        fs.rmSync(workspace, { force: true, recursive: true });
        fs.rmSync(scratch, { force: true, recursive: true });
      }
    },
    60000
  );
}

const gopls = process.env.GH_AW_TEST_GOPLS;
it.skipIf(!gopls && !requiredLanguages.has("go"))(
  "go mcp: lists document symbols, workspace symbols, and cross-package references with gopls",
  async () => {
    expect(gopls, "GH_AW_TEST_GOPLS must point to the pinned gopls").toBeTruthy();
    const { documentSymbols: goSymbols, openGoProject, backend: goBackend } = require("./lsp_mcp_go.cjs");
    const goRoot = process.env.GH_AW_TEST_GO_ROOT;
    expect(goRoot, "GH_AW_TEST_GO_ROOT must point to the provisioned Go toolchain").toBeTruthy();
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-go-"));
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-go-scratch-"));
    try {
      // Disable the gopls telemetry sidecar before it can write to the fixture during cleanup.
      const config = process.platform === "darwin" ? path.join(scratch, "Library", "Application Support") : scratch;
      const telemetry = path.join(config, "go", "telemetry");
      fs.mkdirSync(telemetry, { recursive: true });
      fs.writeFileSync(path.join(telemetry, "mode"), "off\n");
      fs.mkdirSync(path.join(workspace, "greet"));
      fs.writeFileSync(path.join(workspace, "go.mod"), "module example.com/demo\n\ngo 1.21\n");
      const lib = "package greet\n\ntype Greeter struct{}\n\nfunc (Greeter) Greet(name string) string { return name }\n";
      fs.writeFileSync(path.join(workspace, "greet/greet.go"), lib);
      fs.writeFileSync(path.join(workspace, "main.go"), 'package main\n\nimport "example.com/demo/greet"\n\nfunc main() { greet.Greeter{}.Greet("x") }\n');
      const backend = { ...goBackend, documentSymbols: document => goSymbols(document, gopls, goRoot, scratch) };
      const call = createSymbolSession([{ path: "greet/greet.go", languageId: "go", text: lib }], undefined, { workspace, backends: [backend], openProject: root => openGoProject(root, gopls, goRoot, scratch) });
      call.warm();
      try {
        expect((await callWhenReady(call, "list_symbols", { path: "greet/greet.go" })).symbols.map(symbol => symbol.name)).toEqual(["Greeter", "(Greeter).Greet"]);
        const { symbols } = await call("find_symbol", { query: "Greet", kind: 6 });
        expect(symbols.map(symbol => [symbol.path, symbol.selectionRange.start])).toEqual([["greet/greet.go", { line: 4, character: 15 }]]);
        expect((await call("find_references", { id: symbols[0].id })).references).toEqual([{ path: "main.go", range: { start: { line: 4, character: 30 }, end: { line: 4, character: 35 } } }]);
      } finally {
        await call.close();
      }
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
      fs.rmSync(scratch, { force: true, recursive: true, maxRetries: 10, retryDelay: 100 });
    }
  },
  90000
);

const pyright = process.env.GH_AW_TEST_PYRIGHT_LSP;
it.skipIf(!pyright && process.env.GH_AW_LSP_INTEGRATION_REQUIRED !== "python")(
  "python mcp: routes Python and stub symbol tools to the pinned Pyright server",
  async () => {
    expect(pyright, "GH_AW_TEST_PYRIGHT_LSP must point to the pinned Pyright server").toBeTruthy();
    const { documentSymbols: pythonSymbols, openProject: openPythonProject } = require("./lsp_mcp_python.cjs");
    for (const [extension, body] of [
      [".py", "class Greeter:\n    def greet(self, name: str) -> str:\n        return name\n"],
      [".pyi", "class Greeter:\n    def greet(self, name: str) -> str: ...\n"],
    ]) {
      const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-python-workspace-"));
      const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-python-scratch-"));
      const filename = `api${extension}`;
      const usage = 'from api import Greeter\ninstance = Greeter()\ninstance.greet("Ada")\n';
      fs.writeFileSync(path.join(workspace, filename), body);
      fs.writeFileSync(path.join(workspace, "usage.py"), usage);
      const backend = {
        ...loadBackends(["python"])[0],
        documentSymbols: document => pythonSymbols(document, scratch, pyright),
        openProject: root => openPythonProject(root, scratch, pyright),
      };
      const call = createSymbolSession([{ path: filename, languageId: "python", text: body }], undefined, { workspace, backends: [backend] });
      call.warm();
      try {
        const listed = await callWhenReady(call, "list_symbols", { path: filename });
        expect(listed.symbols.map(symbol => symbol.name)).toEqual(expect.arrayContaining(["Greeter", "greet"]));
        const greet = listed.symbols.find(symbol => symbol.name === "greet");
        expect(greet).toBeDefined();
        expect((await call("get_symbol", { id: greet.id })).symbol).toEqual(greet);
        const found = await call("find_symbol", { query: "greet", path: filename, kind: 6 });
        expect(found.symbols.map(symbol => [symbol.path, symbol.name])).toEqual([[filename, "greet"]]);
        const expected = [{ path: "usage.py", range: { start: { line: 2, character: 9 }, end: { line: 2, character: 14 } } }];
        expect((await call("find_references", { id: greet.id })).references).toEqual(expected);
        if (extension === ".py") {
          expect((await call("find_symbol", { query: "live_marker", path: "usage.py", kind: 12 })).symbols).toEqual([]);
          fs.writeFileSync(path.join(workspace, "usage.py"), `${usage}\ndef live_marker():\n    instance.greet("Grace")\n`);
          expect((await call("find_symbol", { query: "live_marker", path: "usage.py", kind: 12 })).symbols.map(symbol => symbol.name)).toEqual(["live_marker"]);
          expected.push({ path: "usage.py", range: { start: { line: 5, character: 13 }, end: { line: 5, character: 18 } } });
          expect((await call("find_references", { id: greet.id })).references).toEqual(expected);

          fs.writeFileSync(path.join(workspace, filename), `${body}\ndef live_definition():\n    pass\n`);
          expect((await call("list_symbols", { path: filename })).symbols).toEqual(listed.symbols);
          expect((await call("find_symbol", { query: "live_definition", path: filename, kind: 12 })).symbols.map(symbol => symbol.name)).toEqual(["live_definition"]);

          fs.writeFileSync(path.join(workspace, "added.py"), "def new_file_symbol():\n    pass\n");
          expect((await call("find_symbol", { query: "new_file_symbol", path: "added.py", kind: 12 })).symbols.map(symbol => symbol.name)).toEqual(["new_file_symbol"]);
          fs.unlinkSync(path.join(workspace, "added.py"));
          expect((await call("find_symbol", { query: "new_file", path: "added.py", kind: 12 })).symbols).toEqual([]);

          fs.writeFileSync(path.join(scratch, "outside.py"), "def outside_symbol():\n    pass\n");
          fs.symlinkSync(path.join(scratch, "outside.py"), path.join(workspace, "escape.py"));
          expect((await call("find_symbol", { query: "outside_symbol" })).symbols).toEqual([]);
        }
        expect((await call("find_references", { id: found.symbols[0].id })).references).toEqual(expected);
        if (extension === ".py") {
          const content = Buffer.alloc(1024 * 1024, 0x20);
          for (let index = 0; index < 9; index++) fs.writeFileSync(path.join(workspace, `large${index}.py`), content);
          await expect(call("find_symbol", { query: "budget_check" })).rejects.toThrow("Python workspace changes exceed the source synchronization limit");
        }
      } finally {
        await call.close();
        fs.rmSync(workspace, { force: true, recursive: true });
        fs.rmSync(scratch, { force: true, recursive: true });
      }
    }
  },
  90000
);
