// @ts-check

const path = require("node:path");
const { collectLspDocumentSymbols } = require("./lsp_client.cjs");

// Locked yaml-language-server npm project, provisioned on the runner and mounted read-only.
const TOOL_ROOT = "/lsp-mcp/yaml/node_modules";
const EXTENSIONS = Object.freeze({ ".yaml": "yaml", ".yml": "yaml" });
// yaml-language-server 1.15.0 advertises neither workspaceSymbolProvider nor referencesProvider.
const WORKSPACE_UNSUPPORTED = "The pinned YAML language server does not support workspace symbol search or references";
// Requested even when the client does not advertise workspace/configuration; disable everything that resolves schemas.
const CONFIGURATION = Object.freeze({
  yaml: { validate: false, hover: false, completion: false, format: { enable: false }, schemaStore: { enable: false, url: "" }, schemas: {}, customTags: [], disableDefaultProperties: true },
  http: { proxy: "", proxyStrictSSL: true },
  "[yaml]": {},
  editor: {},
  files: {},
});
// Unroutable proxy: defence in depth behind --network none if a schema fetch is ever attempted.
const BLACKHOLE_PROXY = "http://127.0.0.1:9";

/** @param {string} scratch */
function spawnEnv(scratch) {
  return {
    HOME: scratch,
    TMPDIR: scratch,
    PATH: `${path.dirname(process.execPath)}:/usr/bin:/bin`,
    HTTP_PROXY: BLACKHOLE_PROXY,
    HTTPS_PROXY: BLACKHOLE_PROXY,
    http_proxy: BLACKHOLE_PROXY,
    https_proxy: BLACKHOLE_PROXY,
    NO_PROXY: "",
    no_proxy: "",
  };
}

/**
 * @param {{toolRoot?: string}} [options]
 * @returns {import("./lsp_mcp_common.cjs").LspMcpBackend & {unsupported: string}}
 */
function createYamlBackend({ toolRoot = TOOL_ROOT } = {}) {
  const server = `${toolRoot}/yaml-language-server/bin/yaml-language-server`;
  return {
    name: "yaml",
    extensions: EXTENSIONS,
    // The server reports find_symbol and find_references as unsupported and never opens a workspace project.
    workspaceSymbols: false,
    references: false,
    unsupported: WORKSPACE_UNSUPPORTED,
    documentSymbols(source, scratch = "/tmp") {
      return collectLspDocumentSymbols({
        command: process.execPath,
        args: [server, "--stdio"],
        cwd: scratch,
        env: spawnEnv(scratch),
        uri: `file:///virtual/document${path.posix.extname(source.path).toLowerCase()}`,
        languageId: source.languageId,
        text: source.text,
        configuration: { ...CONFIGURATION },
      });
    },
    async openProject() {
      throw new Error(WORKSPACE_UNSUPPORTED);
    },
  };
}

const backend = createYamlBackend();

module.exports = { backend, createYamlBackend, CONFIGURATION, WORKSPACE_UNSUPPORTED };
