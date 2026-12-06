// @ts-check

const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { findWorkspaceAnchors } = require("./lsp_mcp_common.cjs");

const GOPLS = "/gopls/gopls";
const GO_ROOT = "/goroot";
const EXTENSIONS = { ".go": "go" };

/**
 * gopls runs `go list` against the checkout. Keep the go command offline, on the trusted local
 * toolchain, and away from repository-selected drivers, workspaces, env files, and cgo flags.
 * @param {string} goRoot @param {string} scratch
 */
function goEnv(goRoot, scratch) {
  return {
    HOME: scratch,
    TMPDIR: scratch,
    XDG_CACHE_HOME: `${scratch}/cache`,
    PATH: `${goRoot}/bin:/usr/bin:/bin`,
    GOROOT: goRoot,
    GOPATH: `${scratch}/gopath`,
    GOMODCACHE: `${scratch}/gopath/pkg/mod`,
    GOCACHE: `${scratch}/cache/go-build`,
    GOFLAGS: "",
    GOPROXY: "off",
    GOSUMDB: "off",
    GOTOOLCHAIN: "local",
    GOENV: "off",
    GOWORK: "off",
    GOTELEMETRY: "off",
    GOPACKAGESDRIVER: "off",
    CGO_ENABLED: "0",
    GOMAXPROCS: "2",
  };
}

const initializationOptions = { symbolScope: "workspace", vulncheck: "Off", staticcheck: false, analysisProgressReporting: false };

/** @param {string} toolRoot @param {string} goRoot @param {string} scratch */
function launchOptions(toolRoot, goRoot, scratch) {
  return { command: toolRoot, args: ["serve"], cwd: scratch, env: goEnv(goRoot, scratch), initializationOptions };
}

/** @param {import("./lsp_mcp_common.cjs").Source} source */
function documentSymbols(source, toolRoot = GOPLS, goRoot = GO_ROOT, scratch = "/tmp") {
  return collectLspDocumentSymbols({ ...launchOptions(toolRoot, goRoot, scratch), uri: pathToFileURL(path.join(scratch, "document.go")).href, languageId: "go", text: source.text });
}

/** @param {string} workspace */
function findGoAnchors(workspace) {
  return findWorkspaceAnchors(workspace, { configs: ["go.mod"], isSource: relative => relative.toLowerCase().endsWith(".go") && !relative.split("/").includes("testdata") });
}

/**
 * Open the live checkout as one long-lived gopls server.
 * @param {string} workspace
 */
async function openGoProject(workspace, toolRoot = GOPLS, goRoot = GO_ROOT, scratch = "/tmp") {
  const anchors = findGoAnchors(workspace);
  if (!anchors.length) throw new Error("No Go sources in the workspace");
  const project = await openLspProject({ ...launchOptions(toolRoot, goRoot, scratch), rootUri: pathToFileURL(workspace).href });
  return { project, anchors };
}

/** @type {import("./lsp_mcp_common.cjs").LspMcpBackend} */
const backend = {
  name: "go",
  extensions: EXTENSIONS,
  documentSymbols: source => documentSymbols(source),
  openProject: workspace => openGoProject(workspace),
};

module.exports = { backend, documentSymbols, findGoAnchors, goEnv, openGoProject };
