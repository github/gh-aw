// @ts-check

const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { findWorkspaceAnchors } = require("./lsp_mcp_common.cjs");

const TS_ROOT = "/typescript/node_modules";
// The one-CPU container also warms a workspace server while this server starts.
const DOCUMENT_TIMEOUT_MS = 15000;
const EXTENSIONS = { ".ts": "typescript", ".mts": "typescript", ".cts": "typescript", ".tsx": "typescriptreact", ".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "javascriptreact" };
const PROJECT_CONFIGS = ["tsconfig.json", "jsconfig.json"];

/** @param {string} toolRoot @param {string} scratch */
function launchOptions(toolRoot, scratch) {
  return {
    command: `${toolRoot}/.bin/typescript-language-server`,
    args: ["--stdio"],
    cwd: scratch,
    env: { HOME: scratch, TMPDIR: scratch, PATH: `${path.dirname(process.execPath)}:/usr/local/bin:/usr/bin:/bin` },
    initializationOptions: {
      disableAutomaticTypingAcquisition: true,
      supportsMoveToFileCodeAction: true,
      tsserver: { path: `${toolRoot}/typescript/lib/tsserver.js` },
    },
  };
}

/** @param {import("./lsp_mcp_common.cjs").Source} source */
function documentSymbols(source, toolRoot = TS_ROOT, scratch = "/tmp") {
  return collectLspDocumentSymbols({
    ...launchOptions(toolRoot, scratch),
    uri: `file:///virtual/document${path.posix.extname(source.path).toLowerCase()}`,
    languageId: source.languageId,
    text: source.text,
    timeoutMs: DOCUMENT_TIMEOUT_MS,
  });
}

/** @param {string} workspace */
function findProjectAnchors(workspace) {
  return findWorkspaceAnchors(workspace, {
    configs: PROJECT_CONFIGS,
    isSource: relative => Object.hasOwn(EXTENSIONS, path.posix.extname(relative).toLowerCase()) && !/\.d\.[cm]?ts$/iu.test(relative),
  });
}

/**
 * Open the live checkout as one long-lived TypeScript project server.
 * @param {string} workspace
 */
async function openTypeScriptProject(workspace, toolRoot = TS_ROOT, scratch = "/tmp") {
  const anchors = findProjectAnchors(workspace);
  if (!anchors.length) throw new Error("No TypeScript or JavaScript sources in the workspace");
  const project = await openLspProject({ ...launchOptions(toolRoot, scratch), rootUri: pathToFileURL(workspace).href });
  return { project, anchors };
}

/** @type {import("./lsp_mcp_common.cjs").LspMcpBackend} */
const backend = {
  name: "typescript",
  extensions: EXTENSIONS,
  documentSymbols: source => documentSymbols(source),
  openProject: workspace => openTypeScriptProject(workspace),
};

module.exports = { backend, documentSymbols, findProjectAnchors, openTypeScriptProject };
