import { execFileSync } from "node:child_process";
import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { Readable, Writable } from "node:stream";
import { describe, expect, it, vi } from "vitest";

const require = createRequire(import.meta.url);
const { createSymbolSession, documentSymbols, serve, MAX_FILE_BYTES } = require("./lsp_mcp_server.cjs");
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

describe("read-only LSP MCP", () => {
  it("advertises only symbol reads and keeps distinct, reusable IDs across calls", async () => {
    const collect = vi.fn(async () => [{ ...declaration("Example", 0, 45), children: [declaration("check", 23, 28)] }, declaration("check", 39, 43)]);
    const call = createSymbolSession([source], collect);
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
it.skipIf(!pinnedModules)("queries the pinned TypeScript server without a workspace root", async () => {
  const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-server-"));
  try {
    const call = createSymbolSession([source], document => documentSymbols(document, pinnedModules, scratch));
    const { symbols } = await call("list_symbols", { path: source.path });
    expect(symbols.map(symbol => symbol.name)).toEqual(["Example", "check"]);
    expect((await call("get_symbol", { id: symbols[1].id })).symbol).toEqual(symbols[1]);
  } finally {
    fs.rmSync(scratch, { force: true, recursive: true });
  }
});
