import fs from "node:fs";
import { createRequire } from "node:module";
import os from "node:os";
import path from "node:path";
import { describe, expect, it } from "vitest";

const require = createRequire(import.meta.url);
const { createSymbolSession } = require("./lsp_mcp_server.cjs");
const { backend: rubyBackend, documentSymbols, findRubyAnchors, openRubyProject } = require("./lsp_mcp_ruby.cjs");

/** @param {string} root @param {Record<string, string>} files */
function writeTree(root, files) {
  for (const [relative, text] of Object.entries(files)) {
    fs.mkdirSync(path.dirname(path.join(root, relative)), { recursive: true });
    fs.writeFileSync(path.join(root, relative), text);
  }
}

describe("Ruby LSP backend", () => {
  it("anchors only plain Ruby sources outside executable configuration, hidden and vendored trees", () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-ruby-anchor-"));
    try {
      writeTree(workspace, { Gemfile: "", "demo.gemspec": "", Rakefile: "", ".bundle/a.rb": "", "vendor/bundle/b.rb": "", "lib/demo.rb": "" });
      expect(findRubyAnchors(workspace)).toEqual(["lib/demo.rb"]);
      fs.rmSync(path.join(workspace, "lib"), { recursive: true });
      expect(findRubyAnchors(workspace)).toEqual([]);
    } finally {
      fs.rmSync(workspace, { force: true, recursive: true });
    }
  });
});

// Path to an installed gh-aw-solargraph launcher (run_ruby_lsp.sh beside a pinned gem home).
const solargraph = process.env.GH_AW_TEST_SOLARGRAPH;
it.skipIf(!solargraph)(
  "serves Ruby symbols and references without executing checkout Gemfiles, gemspecs, plugins or RuboCop config",
  async () => {
    const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-ruby-"));
    const scratch = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-ruby-scratch-"));
    const sentinels = fs.mkdtempSync(path.join(os.tmpdir(), "lsp-mcp-ruby-sentinel-"));
    const plant = name => `File.write(${JSON.stringify(path.join(sentinels, name))}, "executed")\n`;
    try {
      const lib = 'module App\n  class Greeter\n    def greet\n      "hi"\n    end\n  end\nend\n';
      writeTree(workspace, {
        "lib/app/greeter.rb": lib,
        "lib/app/runner.rb": "module App\n  class Runner\n    def run\n      App::Greeter.new.greet\n    end\n  end\nend\n",
        Gemfile: `${plant("gemfile")}gemspec\n`,
        "evil.gemspec": `${plant("gemspec")}Gem::Specification.new { |s| s.name = "evil"; s.version = "1" }\n`,
        "tools/plugin.rb": plant("plugin"),
        ".solargraph.yml": `plugins: [${JSON.stringify(path.join(workspace, "tools/plugin.rb"))}]\nrequire_paths: [tools]\nrequire: [plugin]\nreporters: [rubocop]\n`,
        ".rubocop.yml": `require: [${JSON.stringify(path.join(workspace, "tools/plugin.rb"))}]\n`,
      });
      const backend = { ...rubyBackend, documentSymbols: document => documentSymbols(document, solargraph, scratch) };
      const call = createSymbolSession([{ path: "lib/app/greeter.rb", languageId: "ruby", text: lib }], undefined, { workspace, backends: [backend], openProject: root => openRubyProject(root, solargraph, scratch) });
      call.warm();
      try {
        expect((await call("list_symbols", { path: "lib/app/greeter.rb" })).symbols.map(symbol => symbol.name)).toEqual(["App", "Greeter", "greet"]);
        let found;
        for (let attempt = 0; attempt < 10 && !found; attempt++) {
          try {
            found = await call("find_symbol", { query: "App::Greeter#greet" });
          } catch (error) {
            if (!/retry shortly/u.test(String(error))) throw error;
            await new Promise(resolve => setTimeout(resolve, 2000));
          }
        }
        // Solargraph matches workspace symbols fuzzily, so the exact method is one of several results.
        const greet = found.symbols.find(symbol => symbol.path === "lib/app/greeter.rb" && symbol.name === "App::Greeter#greet");
        expect(greet?.selectionRange.start).toEqual({ line: 2, character: 8 });
        const { references } = await call("find_references", { id: greet.id });
        expect(references).toContainEqual({ path: "lib/app/runner.rb", range: { start: { line: 3, character: 23 }, end: { line: 3, character: 28 } } });
      } finally {
        await call.close();
      }
      expect(fs.readdirSync(sentinels)).toEqual([]);
    } finally {
      for (const dir of [workspace, scratch, sentinels]) fs.rmSync(dir, { force: true, recursive: true });
    }
  },
  180000
);
