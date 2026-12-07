import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { collectLspEvidence, openLspProject, startLspEvidenceSession } = require("./lsp_client.cjs");
const { structuralSession } = require("./lsp_mcp_csharp.cjs");
const uri = "file:///workspace/sample.fake";
const foreignUri = "file:///outside/secret.fake";
const text = "  🐙 fn\r\ncall()";
const legend = { tokenTypes: ["function"], tokenModifiers: ["declaration"] };
const allError = { symbols: "error", semanticTokens: "error", selectionRanges: "error", references: "error" };
const allCollected = { symbols: "collected", semanticTokens: "collected", selectionRanges: "collected", references: "collected" };

function range(line, start, end) {
  return { start: { line, character: start }, end: { line, character: end } };
}

function mockServer({ uri, foreignUri, text, legend, mode, exitMarker }) {
  const assert = require("node:assert/strict");
  const separator = "\r\n\r\n";
  let buffer = Buffer.alloc(0);
  let methodPhase = 0;
  let remaining = 4;
  let delayedSymbols;
  let openDocument;
  let configured = false;
  const roslyn = mode === "roslyn" || mode === "roslyn-incomplete";
  const range = (line, start, end) => ({ start: { line, character: start }, end: { line, character: end } });
  const frame = message => {
    const payload = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...message }));
    return Buffer.concat([Buffer.from(`content-length: ${payload.length}\r\nContent-Type: application/vscode-jsonrpc; charset=utf-8${separator}`), payload]);
  };
  const send = message => process.stdout.write(frame(message));
  const reply = (id, result) => send({ id, result });

  function receive(message) {
    assert.equal(message.jsonrpc, "2.0");
    const { method, id, params } = message;
    if (method === "initialize") {
      assert.equal(methodPhase++, 0);
      assert.equal(params.processId, null);
      assert.equal(params.rootUri, null);
      assert.equal(params.workspaceFolders, null);
      assert.deepEqual(params.capabilities.general.positionEncodings, ["utf-16"]);
      assert.equal(params.capabilities.textDocument.semanticTokens.requests.full, true);
      assert.equal(params.capabilities.textDocument.documentSymbol.hierarchicalDocumentSymbolSupport, true);
      assert.equal(process.env.HOME, undefined);
      if (mode === "oversized") return process.stdout.write(`Content-Length: ${2 * 1024 * 1024 + 1}${separator}`);
      if (mode === "duplicate-length") return process.stdout.write(`Content-Length: 2\r\nContent-Length: 2${separator}{}`);
      if (mode === "oversized-header") return process.stdout.write(`Header: ${"x".repeat(8192)}`);
      if (mode === "invalid-utf8") return process.stdout.write(Buffer.concat([Buffer.from(`Content-Length: 1${separator}`), Buffer.from([0xff])]));
      if (mode === "invalid-json") return process.stdout.write(`Content-Length: 1${separator}{`);
      if (mode === "notification-flood") {
        return process.stdout.write(Buffer.concat(Array.from({ length: 513 }, () => frame({ method: "$/progress", params: {} }))));
      }
      const capabilities = { documentSymbolProvider: true, selectionRangeProvider: {}, referencesProvider: true, semanticTokensProvider: { full: { delta: true }, legend } };
      if (mode === "reuse" || mode === "exit-after-stdout") return reply(id, { capabilities: { documentSymbolProvider: true } });
      if (roslyn) {
        assert.deepEqual(params.capabilities.workspace, { configuration: true });
        return reply(id, { capabilities: { documentSymbolProvider: true, semanticTokensProvider: capabilities.semanticTokensProvider, referencesProvider: true } });
      }
      if (mode === "non-utf16") capabilities.positionEncoding = "utf-8";
      if (mode === "mixed-coverage") {
        delete capabilities.referencesProvider;
        capabilities.semanticTokensProvider = { range: true, legend };
      }
      return reply(id, { capabilities });
    }
    if (method === "initialized") {
      assert.equal(methodPhase++, 1);
      if (roslyn) {
        const sections = ["projects.dotnet_load_on_demand", "projects.dotnet_enable_file_based_programs", "projects.dotnet_enable_automatic_restore"];
        if (mode === "roslyn-incomplete") sections.pop();
        send({ id: "roslyn-config", method: "workspace/configuration", params: { items: sections.map(section => ({ section })) } });
      }
      return;
    }
    if (mode === "reuse" || mode === "exit-after-stdout" || roslyn) {
      if (id === "roslyn-config" && method === undefined) {
        assert.deepEqual(message.result, Array(mode === "roslyn" ? 3 : 2).fill("false"));
        configured = mode === "roslyn";
        return;
      }
      if (method === "textDocument/didOpen") {
        if (roslyn) assert.ok(configured);
        assert.equal(openDocument, undefined);
        openDocument = params.textDocument;
        return;
      }
      if (method === "textDocument/documentSymbol") {
        assert.equal(params.textDocument.uri, openDocument.uri);
        const span = range(0, 0, openDocument.text.length);
        return reply(id, [{ name: openDocument.text, kind: 12, range: span, selectionRange: span }]);
      }
      if (method === "textDocument/didClose") {
        assert.equal(params.textDocument.uri, openDocument.uri);
        openDocument = undefined;
        return;
      }
      if (method === "shutdown") {
        assert.equal(openDocument, undefined);
        return reply(id, null);
      }
      if (method === "exit") {
        if (mode === "exit-after-stdout") {
          const fs = require("node:fs");
          fs.closeSync(1);
          setTimeout(() => {
            fs.writeFileSync(exitMarker, "");
            process.exit(0);
          }, 30);
          return;
        }
        return process.exit(0);
      }
      assert.fail("Unexpected reusable-session method");
    }
    if (method === "textDocument/didOpen") {
      assert.equal(methodPhase++, 2);
      assert.notEqual(mode, "non-utf16");
      return assert.deepEqual(params.textDocument, { uri, languageId: "fake", version: 1, text });
    }
    if (method === "shutdown") {
      assert.equal(methodPhase, mode === "non-utf16" ? 2 : 4);
      if (mode !== "hung-shutdown") return reply(id, null);
      return;
    }
    if (method === "exit") return process.exit(0);
    if (typeof method !== "string") {
      assert.deepEqual(message, { jsonrpc: "2.0", id, error: { code: -32601, message: "Method not supported" } });
      assert.ok(["fs", 0, "config", "ui"].includes(id));
      if (--remaining === 0) {
        const payload = frame({
          id: delayedSymbols,
          result: [
            { name: "🐙", kind: 12, range: { ...range(0, 2, 7), data: "ignore" }, selectionRange: range(0, 5, 7), children: [{ name: "fn", kind: 12, range: range(0, 5, 7), selectionRange: range(0, 5, 7) }] },
            { name: "also here", kind: 12, location: { uri, range: range(1, 0, 4) } },
            { name: "foreign symbol", kind: 12, location: { uri: foreignUri, range: range(0, 0, 1) } },
          ],
        });
        const split = payload.indexOf(Buffer.from("🐙")) + 2;
        process.stdout.write(payload.subarray(0, 9));
        setTimeout(() => {
          process.stdout.write(payload.subarray(9, split));
          setTimeout(() => process.stdout.write(payload.subarray(split)), 10);
        }, 10);
      }
      return;
    }

    assert.equal(methodPhase, 3);
    assert.equal(params.textDocument.uri, uri);
    switch (method) {
      case "textDocument/documentSymbol":
        if (mode === "mixed-coverage") return send({ id, error: { code: -32603, message: "Do not echo me" } });
        if (mode === "deadline" || mode === "hung-shutdown") return reply(id, null);
        delayedSymbols = id;
        return process.stdout.write(
          Buffer.concat([
            frame({ method: "workspace/applyEdit", id: 0, params: { edit: { changes: { [uri]: [] } } } }),
            frame({ method: "workspace/configuration", id: "config", params: {} }),
            frame({ method: "custom/readFile", id: "fs", params: { uri: foreignUri } }),
            frame({ method: "window/showMessageRequest", id: "ui", params: { message: "Do not echo me" } }),
            frame({ method: "window/logMessage", params: { message: "Do not echo me" } }),
          ])
        );
      case "textDocument/semanticTokens/full":
        assert.notEqual(mode, "mixed-coverage");
        return reply(id, { data: [0, 5, 2, 0, 1] });
      case "textDocument/selectionRange":
        if (mode === "deadline") return;
        assert.deepEqual(params.positions, [
          { line: 0, character: 2 },
          { line: 1, character: 0 },
        ]);
        if (mode === "mixed-coverage") return reply(id, [null]);
        return reply(id, [{ range: range(0, 2, 4), parent: { range: range(0, 0, 7) } }, { range: range(1, 0, 4) }]);
      case "textDocument/references":
        assert.deepEqual(params.context, { includeDeclaration: false });
        assert.notEqual(mode, "mixed-coverage");
        if (mode === "deadline" || mode === "hung-shutdown") return reply(id, null);
        assert.ok(params.position.line === 0 ? params.position.character === 5 : params.position.line === 1 && params.position.character === 0);
        return reply(id, [
          { uri: foreignUri, range: range(1, 0, 4) },
          { uri, range: range(1, 0, 4) },
        ]);
      case "textDocument/didClose":
        methodPhase++;
        return;
      default:
        assert.fail("Unexpected client method");
    }
  }

  process.stderr.write("Do not echo me\n");
  process.stdin.on("data", chunk => {
    buffer = Buffer.concat([buffer, chunk]);
    for (;;) {
      const end = buffer.indexOf(separator);
      if (end < 0) return;
      const length = Number(buffer.subarray(0, end).toString().split(":")[1]);
      const start = end + separator.length;
      if (buffer.length < start + length) return;
      const message = JSON.parse(buffer.subarray(start, start + length).toString("utf8"));
      buffer = buffer.subarray(start + length);
      receive(message);
    }
  });
}

function collect(mode, timeoutMs = 3000) {
  return collectLspEvidence({
    command: process.execPath,
    args: ["-e", `(${mockServer.toString()})(${JSON.stringify({ uri, foreignUri, text, legend, mode })})`],
    uri,
    languageId: "fake",
    text,
    timeoutMs,
  });
}

describe("collectLspEvidence", () => {
  it("collects fragmented UTF-16 evidence and rejects server requests without disclosing data", async () => {
    expect(await collect("normal")).toEqual({
      symbols: [
        { name: "🐙", kind: 12, range: range(0, 2, 7), selectionRange: range(0, 5, 7), children: [{ name: "fn", kind: 12, range: range(0, 5, 7), selectionRange: range(0, 5, 7) }] },
        { name: "also here", kind: 12, location: { uri, range: range(1, 0, 4) } },
      ],
      semanticTokens: { legend, data: [0, 5, 2, 0, 1] },
      selectionRanges: [{ range: range(0, 2, 4), parent: { range: range(0, 0, 7) } }, { range: range(1, 0, 4) }],
      references: [{ uri, range: range(1, 0, 4) }],
      coverage: allCollected,
    });
  });

  it("initializes once and opens and closes distinct documents within the same server", async () => {
    const session = startLspEvidenceSession({ command: process.execPath, args: ["-e", `(${mockServer.toString()})(${JSON.stringify({ mode: "reuse" })})`] });
    try {
      for (const [name, extension] of [
        ["first", "ts"],
        ["second", "js"],
      ]) {
        const evidence = await session.collect({ uri: `file:///tmp/${name}.${extension}`, languageId: extension === "ts" ? "typescript" : "javascript", text: name });
        expect(evidence.symbols.map(symbol => symbol.name)).toEqual([name]);
        expect(session.alive()).toBe(true);
      }
    } finally {
      await session.close();
    }
    expect(session.alive()).toBe(false);
  });

  it.each(["roslyn", "roslyn-incomplete"])("requires Roslyn safety configuration before reusing a session (%s)", async mode => {
    const session = startLspEvidenceSession({
      ...structuralSession(mode === "roslyn" ? 3000 : 500),
      command: process.execPath,
      args: ["-e", `(${mockServer.toString()})(${JSON.stringify({ mode, legend })})`],
    });
    try {
      for (const name of ["First", "Second"]) {
        const source = `class ${name} {}`;
        const evidence = await session.collect({ uri: `file:///tmp/${name}.cs`, languageId: "csharp", text: source });
        if (mode === "roslyn") {
          expect(evidence.symbols.map(symbol => symbol.name)).toEqual([source]);
          expect(evidence.coverage.semanticTokens).toBe("unsupported");
          expect(evidence.coverage.references).toBe("unsupported");
          expect(session.alive()).toBe(true);
        } else {
          expect(evidence.coverage).toEqual(allError);
          expect(session.alive()).toBe(false);
          expect(session.stopReason()).toBe("LSP pre-open configuration failed");
        }
      }
    } finally {
      await session.close();
    }
  });

  it("distinguishes unsupported capabilities from malformed or failed feature responses", async () => {
    expect(await collect("mixed-coverage")).toEqual({
      symbols: [],
      semanticTokens: null,
      selectionRanges: [],
      references: [],
      coverage: { symbols: "error", semanticTokens: "unsupported", selectionRanges: "error", references: "unsupported" },
    });
  });

  it.each(["oversized", "oversized-header", "duplicate-length", "invalid-utf8", "invalid-json", "notification-flood", "non-utf16"])("fails closed for %s", async mode => {
    expect(await collect(mode)).toEqual({ symbols: [], semanticTokens: null, selectionRanges: [], references: [], coverage: allError });
  });

  it("retains completed evidence when another request reaches the shared deadline", async () => {
    expect(await collect("deadline", 700)).toEqual({
      symbols: [],
      semanticTokens: { legend, data: [0, 5, 2, 0, 1] },
      selectionRanges: [],
      references: [],
      coverage: { ...allCollected, selectionRanges: "error" },
    });
  });

  it("does not wait for the collection timeout when a server stalls during shutdown", async () => {
    const start = performance.now();
    expect((await collect("hung-shutdown", 6000)).coverage).toEqual(allCollected);
    expect(performance.now() - start).toBeLessThan(3000);
  });

  it("waits for the child to finish shutdown after it closes stdout", async () => {
    const scratch = mkdtempSync(join(tmpdir(), "lsp-shutdown-"));
    try {
      const exitMarker = join(scratch, "exiting");
      const evidence = await collectLspEvidence({
        command: process.execPath,
        args: ["-e", `(${mockServer.toString()})(${JSON.stringify({ mode: "exit-after-stdout", exitMarker })})`],
        uri,
        languageId: "fake",
        text,
      });
      expect(evidence.coverage.symbols).toBe("collected");
      expect(existsSync(exitMarker)).toBe(true);
    } finally {
      rmSync(scratch, { recursive: true, force: true });
    }
  });
});

function projectServer(options = {}) {
  const separator = "\r\n\r\n";
  let buffer = Buffer.alloc(0);
  const send = message => {
    const payload = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...message }));
    process.stdout.write(Buffer.concat([Buffer.from(`Content-Length: ${payload.length}${separator}`), payload]));
  };
  const at = (uri, line) => ({ uri, range: { start: { line, character: 0 }, end: { line, character: 3 } } });
  let prepared = false;
  function receive({ method, id, params }) {
    if (method === "initialize")
      return send({ id, result: { capabilities: { workspaceSymbolProvider: true, referencesProvider: true, ...(options.refactor ? { renameProvider: { prepareProvider: true }, codeActionProvider: { resolveProvider: true } } : {}) } } });
    if (method === "textDocument/prepareRename") {
      if (options.unsupportedMethod === method) return send({ id, error: { code: -32601, message: "Unsupported" } });
      prepared = true;
      return send({ id, result: at(params.textDocument.uri, 0).range });
    }
    if (method === "textDocument/rename") {
      if (options.unsupported) return send({ id, error: { code: -32601, message: "Unsupported" } });
      if (!prepared) return send({ id, error: { code: -32600, message: "Prepare first" } });
      return send({ id, result: { changes: { [params.textDocument.uri]: [{ range: at(params.textDocument.uri, 0).range, newText: params.newName }] } } });
    }
    if (method === "textDocument/codeAction") return send({ id, result: [{ title: "Extract function", kind: params.context.only[0], data: { uri: params.textDocument.uri, range: params.range } }] });
    if (method === "codeAction/resolve") {
      if (options.unsupportedMethod === method) return send({ id, error: { code: -32601, message: "Unsupported" } });
      return send({ id, result: { ...params, edit: { changes: { [params.data.uri]: [{ range: params.data.range, newText: "nativeFunction()" }] } } } });
    }
    if (method === "workspace/symbol") {
      if (params.query === "hang") return;
      return send({
        id,
        result: [
          { name: params.query, kind: 12, location: at("file:///workspace/a.ts", 1) },
          { name: "rangeless", kind: 12, location: { uri: "file:///workspace/a.ts" } },
        ],
      });
    }
    if (method === "textDocument/references") return send({ id, result: [at("file:///workspace/b.ts", 2)] });
    if (method === "shutdown") return send({ id, result: null });
    if (method === "exit") process.exit(0);
  }
  process.stdin.on("data", chunk => {
    buffer = Buffer.concat([buffer, chunk]);
    for (;;) {
      const end = buffer.indexOf(separator);
      if (end < 0) return;
      const length = Number(buffer.subarray(0, end).toString().split(":")[1]);
      const start = end + separator.length;
      if (buffer.length < start + length) return;
      receive(JSON.parse(buffer.subarray(start, start + length).toString("utf8")));
      buffer = buffer.subarray(start + length);
    }
  });
}

describe("openLspProject", () => {
  it("uses prepareRename and resolves native code action edits while retaining document versions", async () => {
    const project = await openLspProject({ command: process.execPath, args: ["-e", `(${projectServer.toString()})({refactor:true})`], rootUri: "file:///workspace", timeoutMs: 1000 });
    try {
      const file = "file:///workspace/a.ts";
      project.open({ uri: file, languageId: "typescript", text: "old" });
      const version = project.documentVersion(file);
      expect(await project.rename(file, { line: 0, character: 0 }, "renamed")).toEqual({ changes: { [file]: [{ range: range(0, 0, 3), newText: "renamed" }] } });
      const [action] = await project.codeActions(file, range(0, 0, 3), "refactor.extract.function");
      expect((await project.resolveCodeAction(action)).edit.changes[file][0].newText).toBe("nativeFunction()");
      project.change({ uri: file, text: "new" });
      expect(project.documentVersion(file)).toBeGreaterThan(version);
      project.closeDocument(file);
      expect(project.documentVersion(file)).toBeUndefined();
    } finally {
      await project.close();
    }
  });

  it("returns unsupported for a native rename method-not-found response", async () => {
    const project = await openLspProject({ command: process.execPath, args: ["-e", `(${projectServer.toString()})({refactor:true,unsupported:true})`], rootUri: "file:///workspace", timeoutMs: 1000 });
    try {
      expect(await project.rename("file:///workspace/a.ts", { line: 0, character: 0 }, "new")).toBeNull();
    } finally {
      await project.close();
    }
  });
  it.each(["textDocument/prepareRename", "codeAction/resolve"])("returns unsupported when advertised %s is unavailable", async method => {
    const project = await openLspProject({ command: process.execPath, args: ["-e", `(${projectServer.toString()})(${JSON.stringify({ refactor: true, unsupportedMethod: method })})`], rootUri: "file:///workspace", timeoutMs: 1000 });
    try {
      if (method === "textDocument/prepareRename") expect(await project.rename("file:///workspace/a.ts", { line: 0, character: 0 }, "new")).toBeNull();
      else {
        const [action] = await project.codeActions("file:///workspace/a.ts", range(0, 0, 3), "refactor.extract.function");
        expect(await project.resolveCodeAction(action)).toBeNull();
      }
    } finally {
      await project.close();
    }
  });
  it("serves repeated workspace queries until a single request exceeds its own deadline", async () => {
    const project = await openLspProject({ command: process.execPath, args: ["-e", `(${projectServer.toString()})()`], rootUri: "file:///workspace", timeoutMs: 400 });
    try {
      for (const query of ["first", "second"]) {
        expect(await project.workspaceSymbols(query)).toEqual([{ name: query, kind: 12, location: { uri: "file:///workspace/a.ts", range: range(1, 0, 3) } }]);
        await new Promise(resolve => setTimeout(resolve, 250));
      }
      expect(await project.references("file:///workspace/a.ts", { line: 1, character: 0 })).toEqual([{ uri: "file:///workspace/b.ts", range: range(2, 0, 3) }]);
      expect(project.alive()).toBe(true);
      await expect(project.workspaceSymbols("hang")).rejects.toThrow("deadline");
      expect(project.alive()).toBe(false);
    } finally {
      await project.close();
    }
  });
});
