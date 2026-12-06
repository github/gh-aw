import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { createSymbolSession } = require("./lsp_mcp_server.cjs");
const { LSP_INITIALIZING } = require("./lsp_mcp_common.cjs");
const { backend, rustProjectLayout, rustInitializationOptions, rustEnvironment, openRustProject, rustDocumentSymbols } = require("./lsp_mcp_rust.cjs");

function temporaryWorkspace(run) {
  const workspace = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-rust-")));
  try {
    return run(workspace);
  } finally {
    fs.rmSync(workspace, { recursive: true });
  }
}

describe("source-only Rust LSP backend", () => {
  it("excludes repository config, dependencies, build products, links and non-source files", () => {
    temporaryWorkspace(workspace => {
      fs.mkdirSync(path.join(workspace, "src"));
      fs.mkdirSync(path.join(workspace, ".cargo"));
      fs.mkdirSync(path.join(workspace, "target"));
      fs.writeFileSync(path.join(workspace, "src/lib.rs"), "mod helper;");
      fs.writeFileSync(path.join(workspace, "src/helper.rs"), "pub fn helper() {}");
      fs.writeFileSync(path.join(workspace, "Cargo.toml"), "not even valid TOML");
      fs.writeFileSync(path.join(workspace, "rust-analyzer.toml"), "untrusted");
      fs.writeFileSync(path.join(workspace, "src/rust-analyzer.toml"), "untrusted");
      fs.symlinkSync(path.join(workspace, "src/lib.rs"), path.join(workspace, "linked.rs"));
      const layout = rustProjectLayout(workspace);
      expect(layout.anchors).toEqual(["src/lib.rs"]);
      expect(layout.exclude.sort()).toEqual([".cargo", "Cargo.toml", "linked.rs", "rust-analyzer.toml", "src/rust-analyzer.toml", "target"].map(file => path.join(workspace, file)).sort());
      const options = rustInitializationOptions(layout.root, layout.anchors, layout.exclude);
      expect(options.linkedProjects[0]).toMatchObject({ sysroot: null, crates: [{ root_module: path.join(workspace, "src/lib.rs"), deps: [], env: {} }] });
      expect(options).toMatchObject({
        procMacro: { enable: false },
        checkOnSave: false,
        cargo: { autoreload: false, buildScripts: { enable: false }, sysroot: null },
        workspace: { discoverConfig: null },
        files: { watcher: "client", exclude: layout.exclude },
      });
      expect(rustEnvironment("/scratch")).toEqual({ HOME: "/scratch", TMPDIR: "/scratch", XDG_CONFIG_HOME: "/scratch", CARGO_HOME: "/scratch", RUSTUP_HOME: "/scratch", PATH: "" });
      expect(backend.extensions).toEqual({ ".rs": "rust" });
    });
  });

  it("fails explicitly on oversized source, excessive crates, and symlink workspace roots", () => {
    temporaryWorkspace(workspace => {
      const file = path.join(workspace, "lib.rs");
      fs.writeFileSync(file, Buffer.alloc(1024 * 1024 + 1));
      expect(() => rustProjectLayout(workspace)).toThrow("file-size limit");
      fs.unlinkSync(file);
      for (let i = 0; i < 9; i++) {
        fs.mkdirSync(path.join(workspace, `crate${i}`));
        fs.writeFileSync(path.join(workspace, `crate${i}/lib.rs`), "");
      }
      expect(() => rustProjectLayout(workspace)).toThrow("eight-crate limit");
      fs.symlinkSync(workspace, path.join(workspace, "alias"));
      expect(() => rustProjectLayout(path.join(workspace, "alias"))).toThrow("symlink");
    });
  });

  it("rejects empty workspaces and identifies standalone Rust files without Cargo", () => {
    temporaryWorkspace(workspace => {
      expect(() => rustProjectLayout(workspace)).toThrow("No Rust sources");
      fs.writeFileSync(path.join(workspace, "hello.rs"), "fn main() {}");
      expect(rustProjectLayout(workspace).anchors).toEqual(["hello.rs"]);
    });
  });
});

// Supply an already verified release binary; tests never download or build repository code.
const toolRoot = process.env.GH_AW_RUST_ANALYZER_ROOT;
describe.skipIf(!toolRoot)("pinned rust-analyzer integration", () => {
  it("resolves live cross-file references while ignoring executable repository configuration", async () => {
    const workspace = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-rust-live-")));
    const scratch = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-rust-home-")));
    let project;
    try {
      fs.mkdirSync(path.join(workspace, "src"));
      fs.mkdirSync(path.join(workspace, ".cargo"));
      const wrapper = JSON.stringify(path.join(workspace, "wrapper"));
      const texts = {
        "src/lib.rs": "mod helper;\npub fn entry() { helper::greet(); }\n",
        "src/helper.rs": "pub fn greet() {}\n",
        "Cargo.toml": '[package]\nname="hostile"\nversion="0.1.0"\nbuild="build.rs"\n',
        "build.rs": 'fn main() { std::fs::write("executed", "bad").unwrap(); }\n',
        ".cargo/config.toml": '[build]\nrustc-wrapper="./wrapper"\n',
        wrapper: `#!/bin/sh\nprintf unsafe > '${path.join(scratch, "executed")}'\n`,
        "rust-analyzer.toml": `[cargo.buildScripts]\nenable=true\n[procMacro]\nenable=true\n[workspace.discoverConfig]\ncommand=[${wrapper}]\n`,
        "src/rust-analyzer.toml": `checkOnSave=true\n[check]\noverrideCommand=[${wrapper}]\n`,
      };
      for (const [file, text] of Object.entries(texts)) fs.writeFileSync(path.join(workspace, file), text);
      fs.chmodSync(path.join(workspace, "wrapper"), 0o755);
      const opened = await openRustProject(workspace, toolRoot, scratch);
      project = opened.project;
      const uri = file => pathToFileURL(path.join(workspace, file)).href;
      project.open({ uri: uri("src/lib.rs"), languageId: "rust", text: texts["src/lib.rs"] });
      let symbols = [];
      // Indexing is asynchronous; queries can return empty results while VFS loading finishes.
      for (let i = 0; i < 50 && !symbols.length; i++) {
        symbols = await project.workspaceSymbols("greet");
        if (!symbols.length) await new Promise(resolve => setTimeout(resolve, 100));
      }
      expect(symbols).toEqual([expect.objectContaining({ name: "greet", location: { uri: uri("src/helper.rs"), range: expect.any(Object) } })]);
      expect(await project.references(uri("src/helper.rs"), { line: 0, character: 7 })).toEqual([
        {
          uri: uri("src/lib.rs"),
          range: { start: { line: 1, character: 25 }, end: { line: 1, character: 30 } },
        },
      ]);
      const changed = "mod helper;\npub fn entry() { helper::greet(); helper::greet(); }\n";
      fs.writeFileSync(path.join(workspace, "src/lib.rs"), changed);
      project.change({ uri: uri("src/lib.rs"), text: changed });
      expect(await project.references(uri("src/helper.rs"), { line: 0, character: 7 })).toHaveLength(2);
      texts["src/helper.rs"] = "pub fn greet() {}\npub fn wave() {}\n";
      fs.writeFileSync(path.join(workspace, "src/helper.rs"), texts["src/helper.rs"]);
      expect(await project.workspaceSymbols("wave")).toEqual([expect.objectContaining({ name: "wave", location: { uri: uri("src/helper.rs"), range: expect.any(Object) } })]);
      const document = await rustDocumentSymbols({ path: "virtual.rs", languageId: "rust", text: "pub struct Example;" }, toolRoot, scratch);
      expect(document).toEqual([expect.objectContaining({ name: "Example", kind: 23 })]);
      expect(fs.existsSync(path.join(workspace, "executed"))).toBe(false);
      expect(fs.existsSync(path.join(scratch, "executed"))).toBe(false);
      for (const [file, text] of Object.entries(texts)) {
        expect(fs.readFileSync(path.join(workspace, file), "utf8")).toBe(file === "src/lib.rs" ? changed : text);
      }
    } finally {
      await project?.close();
      fs.rmSync(workspace, { recursive: true });
      fs.rmSync(scratch, { recursive: true });
    }
  }, 30000);

  it("serves list_symbols, find_symbol, and find_references through the shared MCP session", async () => {
    const workspace = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-rust-mcp-")));
    const scratch = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), "lsp-rust-mcp-home-")));
    const rust = { ...backend, documentSymbols: source => rustDocumentSymbols(source, toolRoot, scratch), openProject: root => openRustProject(root, toolRoot, scratch) };
    const texts = { "src/lib.rs": "mod shapes;\npub fn area() -> u32 { shapes::square(2) }\n", "src/shapes.rs": "pub fn square(side: u32) -> u32 { side * side }\n" };
    for (const file of Object.keys(texts)) fs.mkdirSync(path.dirname(path.join(workspace, file)), { recursive: true });
    for (const [file, text] of Object.entries(texts)) fs.writeFileSync(path.join(workspace, file), text);
    const call = createSymbolSession([{ path: "src/shapes.rs", languageId: "rust", text: texts["src/shapes.rs"] }], undefined, { workspace, backends: [rust] });
    try {
      const listed = await call("list_symbols", { path: "src/shapes.rs" });
      expect(listed.symbols).toEqual([expect.objectContaining({ name: "square", path: "src/shapes.rs" })]);
      let found;
      const deadline = Date.now() + 50000;
      for (;;) {
        try {
          found = await call("find_symbol", { query: "square" });
          break;
        } catch (error) {
          if (error.message !== LSP_INITIALIZING || Date.now() >= deadline) throw error;
          await new Promise(resolve => setTimeout(resolve, 100));
        }
      }
      expect(found).not.toHaveProperty("unavailable");
      expect(found.symbols).toEqual([expect.objectContaining({ name: "square", path: "src/shapes.rs" })]);
      const references = await call("find_references", { id: found.symbols[0].id });
      expect(references.references).toEqual([{ path: "src/lib.rs", range: { start: { line: 1, character: 31 }, end: { line: 1, character: 37 } } }]);
    } finally {
      await call.close();
      fs.rmSync(workspace, { recursive: true });
      fs.rmSync(scratch, { recursive: true });
    }
  }, 60000);
});
