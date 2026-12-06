import fs from "node:fs";
import http from "node:http";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { createMarkdownBackend, findMarkdownAnchor, NO_ROOT_MARKER, NO_SOURCES } = require("./lsp_mcp_markdown.cjs");
const { createYamlBackend, WORKSPACE_UNSUPPORTED } = require("./lsp_mcp_yaml.cjs");
const { openLspProject } = require("./lsp_client.cjs");
const { LspMcpUnavailableError } = require("./lsp_mcp_common.cjs");

const temps = [];
function tempDir() {
  const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-backend-")));
  temps.push(dir);
  return dir;
}
function write(root, files) {
  for (const [name, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, name)), { recursive: true });
    fs.writeFileSync(path.join(root, name), text);
  }
}
afterEach(() => {
  for (const dir of temps.splice(0)) fs.rmSync(dir, { recursive: true, force: true });
});

// A minimal stdio LSP server: answers initialize with the given capabilities, records
// workspace/configuration replies, and returns canned results per method.
function fakeServer(dir, name, { capabilities, results = {}, askConfiguration = false, executable = true }) {
  const file = path.join(dir, name);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(
    file,
    `${executable ? `#!${process.execPath}\n` : ""}const capabilities = ${JSON.stringify(capabilities)};
const results = ${JSON.stringify(results)};
let buffer = Buffer.alloc(0);
let configuration = null;
let pending = null;
const symbols = id => send({ id, result: [{ name: JSON.stringify(configuration), kind: 2, range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } }, selectionRange: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } } }] });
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
    if (message.id === "config") {
      configuration = message.result ?? { error: message.error };
      if (pending !== null) symbols(pending);
    }
    else if (message.method === "initialize") send({ id: message.id, result: { capabilities } });
    else if (message.method === "initialized" && ${askConfiguration}) send({ id: "config", method: "workspace/configuration", params: { items: [{ section: "yaml" }, { section: "http" }, { section: "unknown" }] } });
    else if (message.method === "textDocument/documentSymbol") {
      if (${askConfiguration} && configuration === null) pending = message.id;
      else symbols(message.id);
    }
    else if (message.method === "shutdown") send({ id: message.id, result: null });
    else if (message.method === "exit") process.exit(0);
    else if (message.id !== undefined) send({ id: message.id, result: results[message.method] ?? null });
  }
});
`,
    { mode: 0o755 }
  );
  return file;
}

describe("Markdown LSP MCP backend", () => {
  it("anchors on the first Markdown file, skipping hidden, dependency, and linked trees", () => {
    const root = tempDir();
    write(root, { ".github/a.md": "#", "node_modules/b.md": "#", "vendor/c.md": "#", "z.txt": "", "docs/guide.markdown": "#", "src/x.md": "#" });
    fs.symlinkSync(path.join(root, "docs"), path.join(root, "a-link"));
    expect(findMarkdownAnchor(root)).toBe("docs/guide.markdown");
    expect(findMarkdownAnchor(tempDir())).toBeUndefined();
  });

  it("refuses workspace queries without a Marksman root marker or Markdown sources", async () => {
    const backend = createMarkdownBackend({ toolRoot: tempDir() });
    const root = tempDir();
    write(root, { "README.md": "# Title\n" });
    await expect(backend.openProject(root, tempDir())).rejects.toThrow(LspMcpUnavailableError);
    await expect(backend.openProject(root, tempDir())).rejects.toThrow(NO_ROOT_MARKER);
    const empty = tempDir();
    fs.mkdirSync(path.join(empty, ".git"));
    await expect(backend.openProject(empty, tempDir())).rejects.toThrow(NO_SOURCES);
  });

  it("strips heading level prefixes from workspace symbols and does not wait for diagnostics", async () => {
    const tools = tempDir();
    const location = { uri: "file:///workspace/README.md", range: { start: { line: 0, character: 0 }, end: { line: 0, character: 7 } } };
    fakeServer(tools, "marksman", {
      capabilities: { workspaceSymbolProvider: true, referencesProvider: true },
      results: {
        "workspace/symbol": [
          { name: "H1: Title", kind: 15, location },
          { name: "H2: H1: Odd", kind: 15, location },
        ],
      },
    });
    const root = tempDir();
    write(root, { "README.md": "# Title\n", ".marksman.toml": "" });
    const backend = createMarkdownBackend({ toolRoot: tools });
    const { project, anchors } = await backend.openProject(root, tempDir());
    try {
      expect(anchors).toEqual(["README.md"]);
      expect(await backend.ready(project, "file:///workspace/README.md", 60000)).toBe(true);
      expect((await project.workspaceSymbols("t")).map(symbol => symbol.name)).toEqual(["Title", "H1: Odd"]);
    } finally {
      await project.close();
    }
  });
});

describe("YAML LSP MCP backend", () => {
  it("declares workspace symbol search and references unsupported", async () => {
    const backend = createYamlBackend({ toolRoot: tempDir() });
    expect(backend).toMatchObject({ workspaceSymbols: false, references: false });
    await expect(backend.openProject()).rejects.toThrow(WORKSPACE_UNSUPPORTED);
  });

  it("answers configuration requests with schema resolution disabled", async () => {
    const tools = tempDir();
    fakeServer(path.join(tools, "yaml-language-server/bin"), "yaml-language-server", { capabilities: { documentSymbolProvider: true }, askConfiguration: true, executable: false });
    const symbols = await createYamlBackend({ toolRoot: tools }).documentSymbols({ path: "a.yml", languageId: "yaml", text: "a: 1\n" }, tempDir());
    const [yaml, httpSettings, unknown] = JSON.parse(symbols[0].name);
    expect(yaml).toMatchObject({ validate: false, schemaStore: { enable: false }, schemas: {} });
    expect(httpSettings).toEqual({ proxy: "", proxyStrictSSL: true });
    expect(unknown).toBeNull();
  });
});

// Real pinned servers: GH_AW_TEST_MARKSMAN is the absolute marksman executable path,
// GH_AW_TEST_YAML_LSP_MODULES is the node_modules directory of the locked yaml-language-server project.
// CI sets GH_AW_LSP_INTEGRATION_REQUIRED so missing provisioning fails instead of skipping.
const marksman = process.env.GH_AW_TEST_MARKSMAN;
const yamlTools = process.env.GH_AW_TEST_YAML_LSP_MODULES;
const requiredLanguages = new Set((process.env.GH_AW_LSP_INTEGRATION_REQUIRED ?? "").split(",").map(value => value.trim()));

describe.skipIf(!marksman && !requiredLanguages.has("markdown"))("pinned Marksman", () => {
  it("markdown mcp: serves document symbols, unopened workspace symbols, and cross-file references", async () => {
    expect(marksman, "GH_AW_TEST_MARKSMAN must point to the pinned marksman").toBeTruthy();
    const tools = tempDir();
    fs.symlinkSync(marksman, path.join(tools, "marksman"));
    const backend = createMarkdownBackend({ toolRoot: tools });
    const scratch = tempDir();
    const readme = "# Project Title\n\nSee [setup](docs/setup.md#install-steps).\n\n## Usage\n\nRefer to [the usage](#usage) section.\n";
    const symbols = await backend.documentSymbols({ path: "README.md", languageId: "markdown", text: readme }, scratch);
    expect(symbols.map(symbol => symbol.name)).toEqual(["Project Title"]);
    expect(symbols[0].children.map(symbol => symbol.name)).toEqual(["Usage"]);

    const root = tempDir();
    fs.mkdirSync(path.join(root, ".git"));
    write(root, { "README.md": readme, "docs/setup.md": "# Setup\n\n## Install Steps\n\nBack to [readme](../README.md#usage).\n" });
    const { project, anchors } = await backend.openProject(root, scratch);
    try {
      expect(anchors).toEqual(["README.md"]);
      const found = await project.workspaceSymbols("Install");
      expect(found).toEqual([{ name: "Install Steps", kind: 15, location: { uri: `file://${root}/docs/setup.md`, range: { start: { line: 2, character: 0 }, end: { line: 2, character: 16 } } } }]);
      const references = await project.references(`file://${root}/docs/setup.md`, { line: 2, character: 0 });
      expect(references).toEqual([{ uri: `file://${root}/README.md`, range: { start: { line: 2, character: 4 }, end: { line: 2, character: 40 } } }]);
    } finally {
      await project.close();
    }
  }, 30000);
});

describe.skipIf(!yamlTools && !requiredLanguages.has("yaml"))("pinned yaml-language-server", () => {
  it("yaml mcp: serves document symbols without fetching modeline schemas and lacks workspace queries", async () => {
    expect(yamlTools, "GH_AW_TEST_YAML_LSP_MODULES must point to the locked yaml-language-server node_modules").toBeTruthy();
    let hits = 0;
    const listener = http.createServer((_request, response) => {
      hits++;
      response.end("{}");
    });
    await new Promise(resolve => listener.listen(0, "127.0.0.1", resolve));
    try {
      const port = /** @type {import("node:net").AddressInfo} */ listener.address().port;
      const text = `# yaml-language-server: $schema=http://127.0.0.1:${port}/schema.json\ndefaults: &defaults\n  host: localhost\ndevelopment:\n  <<: *defaults\n`;
      const backend = createYamlBackend({ toolRoot: yamlTools });
      const symbols = await backend.documentSymbols({ path: "config.yaml", languageId: "yaml", text }, tempDir());
      expect(symbols.map(symbol => symbol.name)).toEqual(["defaults", "development"]);
      expect(symbols[0].children.map(symbol => symbol.name)).toEqual(["host"]);
      await new Promise(resolve => setTimeout(resolve, 500));
      expect(hits).toBe(0);

      const root = tempDir();
      await expect(
        openLspProject({ command: process.execPath, args: [`${yamlTools}/yaml-language-server/bin/yaml-language-server`, "--stdio"], cwd: root, env: { PATH: "/usr/bin:/bin" }, rootUri: `file://${root}`, configuration: {} })
      ).rejects.toThrow("LSP workspace queries are unsupported");
    } finally {
      listener.close();
    }
  }, 30000);
});
