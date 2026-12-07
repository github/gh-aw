import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { createCustomBackend, parseCustomSpec } = require("./lsp_mcp_custom.cjs");
const { loadBackends } = require("./lsp_mcp_server.cjs");

const temps = [];
function tempDir() {
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-custom-")));
  temps.push(dir);
  return dir;
}
afterEach(() => {
  for (const dir of temps.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

const encode = value => Buffer.from(JSON.stringify(value)).toString("base64url");
const valid = { name: "vue", command: "vue-language-server", args: ["--stdio"], extensions: { ".vue": "vue" } };

// A minimal stdio LSP server that reports one document symbol named after its first argument.
function fakeServer(file) {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(
    file,
    `#!${process.execPath}
let buffer = Buffer.alloc(0);
const range = { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } };
const send = message => {
  const body = Buffer.from(JSON.stringify({ jsonrpc: "2.0", ...message }));
  process.stdout.write("Content-Length: " + body.length + "\\r\\n\\r\\n");
  process.stdout.write(body);
};
process.stdin.on("data", chunk => {
  buffer = Buffer.concat([buffer, chunk]);
  for (;;) {
    const end = buffer.indexOf("\\r\\n\\r\\n");
    if (end < 0) return;
    const length = Number(/Content-Length: (\\d+)/i.exec(buffer.subarray(0, end).toString())[1]);
    if (buffer.length < end + 4 + length) return;
    const message = JSON.parse(buffer.subarray(end + 4, end + 4 + length).toString());
    buffer = buffer.subarray(end + 4 + length);
    if (message.method === "initialize") send({ id: message.id, result: { capabilities: { documentSymbolProvider: true } } });
    else if (message.method === "textDocument/documentSymbol") send({ id: message.id, result: [{ name: process.argv[2] + ":" + message.params.textDocument.uri.split(".").pop(), kind: 12, range, selectionRange: range }] });
    else if (message.method === "shutdown") send({ id: message.id, result: null });
    else if (message.method === "exit") process.exit(0);
    else if (message.id !== undefined) send({ id: message.id, result: null });
  }
});
`,
    { mode: 0o755 }
  );
}

describe("custom LSP MCP backend", () => {
  it("decodes a valid compiler-provided specification", () => {
    expect(parseCustomSpec(encode(valid))).toEqual(valid);
    expect(parseCustomSpec(encode({ ...valid, command: "/lsp-mcp/custom/vue/bin/server" })).command).toBe("/lsp-mcp/custom/vue/bin/server");
  });

  it.each([
    ["malformed payload", "%%%"],
    ["invalid name", encode({ ...valid, name: "../vue" })],
    ["path outside the mount", encode({ ...valid, command: "/usr/bin/env" })],
    ["another server's mount", encode({ ...valid, command: "/lsp-mcp/custom/other/bin/server" })],
    ["traversal in the mount", encode({ ...valid, command: "/lsp-mcp/custom/vue/../other/server" })],
    ["multi-line argument", encode({ ...valid, args: ["--stdio\n--other"] })],
    ["missing extensions", encode({ ...valid, extensions: {} })],
    ["uppercase extension", encode({ ...valid, extensions: { ".VUE": "vue" } })],
    ["glob extension", encode({ ...valid, extensions: { ".v*": "vue" } })],
  ])("rejects %s", (_, encoded) => {
    expect(() => parseCustomSpec(encoded)).toThrow("Invalid custom LSP MCP backend");
  });

  it("loads custom backends next to built-ins and rejects duplicates", () => {
    const backends = loadBackends(["yaml", `custom:${encode(valid)}`]);
    expect(backends.map(backend => backend.name)).toEqual(["yaml", "custom:vue"]);
    expect(backends[1].extensions).toEqual({ ".vue": "vue" });
    expect(() => loadBackends([`custom:${encode(valid)}`, `custom:${encode({ ...valid, args: [] })}`])).toThrow("Unknown LSP MCP backend");
    expect(() => loadBackends(["unknown"])).toThrow("Unknown LSP MCP backend");
  });

  it("launches the server from the mounted bin directory with a confined environment", async () => {
    const root = tempDir();
    fakeServer(path.join(root, "vue", "bin", "fake-vue"));
    const backend = createCustomBackend({ ...valid, command: "fake-vue", args: ["custom"] }, { customRoot: root });
    const symbols = await backend.documentSymbols({ path: "src/App.vue", languageId: "vue", text: "<template></template>\n" }, tempDir());
    expect(symbols.map(symbol => symbol.name)).toEqual(["custom:vue"]);
  });

  it("reports no workspace project without matching sources", async () => {
    const backend = createCustomBackend(valid, { customRoot: tempDir() });
    await expect(backend.openProject(tempDir(), tempDir())).rejects.toThrow("No matching sources in the workspace");
  });
});
