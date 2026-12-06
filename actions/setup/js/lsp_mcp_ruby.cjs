// @ts-check

const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { findWorkspaceAnchors } = require("./lsp_mcp_common.cjs");

// Pinned Solargraph behind the hardened launcher from run_ruby_lsp.sh. The launcher never evaluates
// checkout Gemfiles or gemspecs, never loads .solargraph.yml plugins or RuboCop configuration, and
// refuses subprocesses and Ruby code outside the trusted interpreter and gem roots.
const SOLARGRAPH = "/ruby-lsp/bin/gh-aw-solargraph";
// Gemfile, *.gemspec and Rakefile are executable configuration, so only plain Ruby sources are indexed.
const EXTENSIONS = { ".rb": "ruby" };
// Solargraph loads the RBS core signatures before it answers initialize.
const STARTUP_TIMEOUT_MS = 30000;

/**
 * Operations served, and features deliberately unavailable because they would load or execute
 * checkout-selected code. Reported to callers instead of silently returning partial results.
 */
const CAPABILITIES = Object.freeze({
  supported: Object.freeze(["textDocument/documentSymbol", "workspace/symbol", "textDocument/references"]),
  disabled: Object.freeze({
    diagnostics: "RuboCop would load .rubocop.yml and its require: entries; empty diagnostics only signal readiness",
    formatting: "RuboCop formatting would load checkout configuration",
    bundler: "Bundler would evaluate the checkout Gemfile; bundled gem documentation is not loaded",
    gemspecs: "Gemspecs are not evaluated; lib/ is the only workspace require path",
    plugins: ".solargraph.yml and global Solargraph configuration are ignored",
    gemDocumentation: "$/solargraph extension messages are removed; the runtime is offline",
  }),
});

const initializationOptions = {
  diagnostics: true,
  formatting: false,
  autoformat: false,
  completion: false,
  hover: false,
  definitions: false,
  rename: false,
  folding: false,
  highlights: false,
  symbols: true,
  references: true,
};

/** @param {string} toolRoot @param {string} scratch */
function launchOptions(toolRoot, scratch) {
  return { command: toolRoot, args: [], cwd: scratch, env: { TMPDIR: scratch, PATH: "/usr/local/bin:/usr/bin:/bin" }, initializationOptions, timeoutMs: STARTUP_TIMEOUT_MS };
}

/** @param {import("./lsp_mcp_common.cjs").Source} source */
function documentSymbols(source, toolRoot = SOLARGRAPH, scratch = "/tmp") {
  return collectLspDocumentSymbols({ ...launchOptions(toolRoot, scratch), uri: pathToFileURL(path.join(scratch, "document.rb")).href, languageId: "ruby", text: source.text });
}

/** @param {string} workspace */
function findRubyAnchors(workspace) {
  return findWorkspaceAnchors(workspace, { configs: [], isSource: relative => relative.toLowerCase().endsWith(".rb") });
}

/**
 * Open the live checkout as one long-lived Solargraph server; Solargraph maps the whole root.
 * @param {string} workspace
 */
async function openRubyProject(workspace, toolRoot = SOLARGRAPH, scratch = "/tmp") {
  const anchors = findRubyAnchors(workspace);
  if (!anchors.length) throw new Error("No Ruby sources in the workspace");
  const { timeoutMs: _startup, ...options } = launchOptions(toolRoot, scratch);
  const project = await openLspProject({ ...options, rootUri: pathToFileURL(workspace).href });
  return { project, anchors };
}

/** @type {import("./lsp_mcp_common.cjs").LspMcpBackend} */
const backend = {
  name: "ruby",
  extensions: EXTENSIONS,
  documentSymbols: (source, scratch) => documentSymbols(source, SOLARGRAPH, scratch),
  openProject: (workspace, scratch) => openRubyProject(workspace, SOLARGRAPH, scratch),
};

module.exports = { CAPABILITIES, backend, documentSymbols, findRubyAnchors, openRubyProject };
