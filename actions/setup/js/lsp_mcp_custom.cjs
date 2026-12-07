// @ts-check

const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { collectLspDocumentSymbols, openLspProject } = require("./lsp_client.cjs");
const { findWorkspaceAnchors, isRecord } = require("./lsp_mcp_common.cjs");

// Author-installed server trees are mounted read-only at /lsp-mcp/custom/<name> by the compiler.
const CUSTOM_ROOT = "/lsp-mcp/custom";
const NAME = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const COMMAND = /^[A-Za-z0-9._+-]+$/;
const EXTENSION = /^\.[a-z0-9_+-]{1,16}$/;
const LANGUAGE_ID = /^[A-Za-z0-9._+-]{1,64}$/;

/**
 * @typedef {{name: string, command: string, args: string[], extensions: Record<string, string>}} CustomSpec
 */

/** @param {string} name @param {unknown} command */
function validCommand(name, command) {
  if (typeof command !== "string") return false;
  if (COMMAND.test(command)) return command !== "." && command !== "..";
  const root = `${CUSTOM_ROOT}/${name}/`;
  return (
    command.startsWith(root) &&
    command
      .slice(root.length)
      .split("/")
      .every(part => part !== "." && part !== ".." && COMMAND.test(part))
  );
}

/**
 * Decode and validate a compiler-provided `custom:<base64url JSON>` backend argument. The compiler
 * already validates the same constraints; the server re-checks them before launching anything.
 * @param {string} encoded
 * @returns {CustomSpec}
 */
function parseCustomSpec(encoded) {
  /** @type {unknown} */
  let value;
  try {
    value = JSON.parse(Buffer.from(encoded, "base64url").toString("utf8"));
  } catch {
    throw new Error("Invalid custom LSP MCP backend");
  }
  if (!isRecord(value) || typeof value.name !== "string" || !NAME.test(value.name)) throw new Error("Invalid custom LSP MCP backend");
  const { name, command, args, extensions } = value;
  if (typeof command !== "string" || !validCommand(name, command)) throw new Error("Invalid custom LSP MCP backend");
  if (!Array.isArray(args) || !args.every(arg => typeof arg === "string" && arg && !/[\0\r\n]/.test(arg))) throw new Error("Invalid custom LSP MCP backend");
  if (!isRecord(extensions) || !Object.keys(extensions).length) throw new Error("Invalid custom LSP MCP backend");
  /** @type {Record<string, string>} */
  const mapped = {};
  for (const [extension, languageId] of Object.entries(extensions)) {
    if (!EXTENSION.test(extension) || typeof languageId !== "string" || !LANGUAGE_ID.test(languageId)) throw new Error("Invalid custom LSP MCP backend");
    mapped[extension] = languageId;
  }
  return { name, command: /** @type {string} */ command, args: /** @type {string[]} */ [...args], extensions: Object.freeze(mapped) };
}

/** @param {string} name @param {string} scratch */
function customEnv(name, scratch, customRoot = CUSTOM_ROOT) {
  const root = `${customRoot}/${name}`;
  return {
    HOME: scratch,
    TMPDIR: scratch,
    XDG_CACHE_HOME: `${scratch}/cache`,
    XDG_CONFIG_HOME: `${scratch}/config`,
    PATH: `${root}/bin:${root}:${path.dirname(process.execPath)}:/usr/bin:/bin`,
  };
}

/**
 * Create a read-only MCP backend for an author-provided language server. It runs with the same
 * container confinement as built-in backends: no network, read-only mounts, and bounded resources.
 * @param {CustomSpec} spec
 * @param {{customRoot?: string}} [options] the mount root; overridden only by tests
 * @returns {import("./lsp_mcp_common.cjs").LspMcpBackend}
 */
function createCustomBackend(spec, { customRoot = CUSTOM_ROOT } = {}) {
  const { name, command, args, extensions } = spec;
  /** @param {string} scratch */
  const launch = scratch => ({ command, args, cwd: scratch, env: customEnv(name, scratch, customRoot) });
  const extensionList = Object.keys(extensions);
  return {
    name: `custom:${name}`,
    extensions,
    documentSymbols(source, scratch = "/tmp") {
      const extension = path.posix.extname(source.path).toLowerCase();
      return collectLspDocumentSymbols({ ...launch(scratch), uri: pathToFileURL(path.join(scratch, `document${extension}`)).href, languageId: source.languageId, text: source.text });
    },
    async openProject(workspace, scratch = "/tmp") {
      const anchors = findWorkspaceAnchors(workspace, { configs: [], isSource: relative => extensionList.includes(path.posix.extname(relative).toLowerCase()) });
      if (!anchors.length) throw new Error("No matching sources in the workspace");
      const project = await openLspProject({ ...launch(scratch), rootUri: pathToFileURL(workspace).href });
      return { project, anchors };
    },
  };
}

/** @param {string} encoded */
function loadCustomBackend(encoded) {
  return createCustomBackend(parseCustomSpec(encoded));
}

module.exports = { createCustomBackend, customEnv, loadCustomBackend, parseCustomSpec, CUSTOM_ROOT };
