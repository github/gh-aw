// @ts-check

const fs = require("node:fs");
const path = require("node:path");

const MAX_PATH_LENGTH = 512;
const MAX_WALK_ENTRIES = 50000;
const MAX_PROJECTS = 8;
// UUID v4 generation cannot issue the nil UUID. The startup probe uses it to reach the
// authenticated stdio session without indexing a document or exposing a new MCP tool.
const LSP_WARMUP_ID = "00000000-0000-0000-0000-000000000000";
const LSP_STALE_ID = "Unknown or stale symbol ID; call list_symbols or find_symbol again";
const LSP_INITIALIZING = "LSP workspace is initializing; wait a few seconds and retry the same call";

/**
 * A language backend for the LSP MCP server. Backends own their trusted tool
 * paths and launch environment; the server owns confinement, IDs, limits, and routing.
 * @typedef {{path: string, languageId: string, text: string}} Source
 * @typedef {{
 *   alive: () => boolean,
 *   open: (document: {uri: string, languageId: string, text: string}) => void,
 *   change: (document: {uri: string, text: string}) => void,
 *   analyzed: (uri: string, waitMs: number) => Promise<boolean>,
 *   closeDocument: (uri: string) => void,
 *   workspaceSymbols: (query: string) => Promise<import("./lsp_client.cjs").SymbolInformation[]>,
 *   references: (uri: string, position: import("./lsp_client.cjs").Position) => Promise<{uri: string, range: import("./lsp_client.cjs").Range}[]>,
 *   supportsReferences?: boolean,
 *   refactorCapabilities?: Record<string, unknown>,
 *   documentVersion?: (uri: string) => number | undefined,
 *   rename?: (uri: string, position: import("./lsp_client.cjs").Position, newName: string) => Promise<unknown>,
 *   codeActions?: (uri: string, range: import("./lsp_client.cjs").Range, kind: string) => Promise<unknown[]>,
 *   resolveCodeAction?: (action: Record<string, unknown>) => Promise<unknown>,
 *   typeScriptRefactorEdits?: (args: Record<string, unknown>) => Promise<unknown>,
 *   close: () => Promise<void>,
 * }} LspProject
 * @typedef {{project: LspProject, anchors: string[]}} ProjectState
 * `workspaceSymbols: false` and `references: false` declare operations the backend cannot serve
 * safely; the server then reports them as unsupported instead of returning empty results, while
 * snapshot document symbols stay available. A backend with neither never starts a workspace server.
 * `ready` replaces waiting for `project.analyzed` (diagnostics) before a newly opened file is queried.
 * @typedef {{
 *   name: string,
 *   extensions: Record<string, string>,
 *   workspaceSymbols?: boolean,
 *   references?: boolean,
 *   ready?: (project: LspProject, uri: string, waitMs: number) => Promise<unknown>,
 *   documentSymbols: (source: Source, scratch?: string) => Promise<any[]>,
 *   openProject: (workspace: string, scratch?: string) => Promise<ProjectState>,
 * }} LspMcpBackend
 */

/**
 * A known backend condition whose fixed message may be shown to the agent, such as a missing
 * project marker. Messages must be static text and never include repository content or paths.
 */
class LspMcpUnavailableError extends Error {}

/** @param {unknown} value @returns {value is Record<string, unknown>} */
function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** @param {unknown} value @returns {value is string} */
function isSourcePath(value) {
  return (
    typeof value === "string" &&
    value.length > 0 &&
    value.length <= MAX_PATH_LENGTH &&
    !/[\x00-\x1f\x7f\\:]/u.test(value) &&
    value.split("/").every(part => part && !part.startsWith(".") && !["node_modules", "vendor"].includes(part.toLowerCase()))
  );
}

/**
 * Choose one source file per project so a language server loads each project.
 * The walk is breadth-first, bounded, and skips links, hidden, vendored, and dependency trees.
 * @param {string} workspace
 * @param {{configs: string[], isSource: (relative: string) => boolean}} selector
 */
function findWorkspaceAnchors(workspace, { configs, isSource }) {
  /** @type {string[]} */
  const projectDirs = [];
  /** @type {string[]} */
  const sources = [];
  const queue = [""];
  let seen = 0;
  while (queue.length && seen < MAX_WALK_ENTRIES) {
    const dir = queue.shift() ?? "";
    let entries;
    try {
      entries = fs.readdirSync(path.join(workspace, dir), { withFileTypes: true });
    } catch {
      continue;
    }
    entries.sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
    for (const entry of entries) {
      if (++seen > MAX_WALK_ENTRIES) break;
      const relative = dir ? `${dir}/${entry.name}` : entry.name;
      if (!isSourcePath(relative)) continue;
      if (entry.isDirectory()) queue.push(relative);
      else if (entry.isFile() && configs.includes(entry.name) && !projectDirs.includes(dir)) projectDirs.push(dir);
      else if (entry.isFile() && isSource(relative)) sources.push(relative);
    }
  }
  /** @type {string[]} */
  const anchors = [];
  /** @param {string} source */
  const projectOf = source => projectDirs.filter(dir => !dir || source.startsWith(`${dir}/`)).reduce((a, b) => (b.length > a.length ? b : a), "");
  for (const dir of projectDirs) {
    const anchor = sources.find(source => projectOf(source) === dir);
    if (anchor && !anchors.includes(anchor)) anchors.push(anchor);
    if (anchors.length >= MAX_PROJECTS) break;
  }
  if (!anchors.length && sources.length) anchors.push(sources[0]);
  return anchors;
}

module.exports = { LspMcpUnavailableError, findWorkspaceAnchors, isRecord, isSourcePath, MAX_PATH_LENGTH, LSP_WARMUP_ID, LSP_STALE_ID, LSP_INITIALIZING };
