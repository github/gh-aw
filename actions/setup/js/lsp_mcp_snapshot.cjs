// @ts-check
/// <reference types="@actions/github-script" />

const path = require("node:path");
const { execGitFileSync } = require("./git_helpers.cjs");
const { isRepositoryPath, localGitOptions } = require("./lsp_snapshot_capture.cjs");
const { containsSensitiveContent } = require("./redact_secrets.cjs");
const { readGuardedFile, withGuardedDirectory, writeGuardedFile } = require("./symlink_guard.cjs");
const { MAX_FILE_BYTES, MAX_SNAPSHOT_BYTES, MAX_SNAPSHOT_FILES, isSourcePath } = require("./lsp_mcp_server.cjs");

/**
 * @param {string} workspace
 * @param {Record<string, string>} extensions
 */
function snapshotSources(workspace, extensions) {
  withGuardedDirectory(path.join(workspace, ".git"), false, () => {});
  const git = localGitOptions(workspace);
  if (execGitFileSync(["rev-parse", "--show-prefix"], git).toString().trim()) {
    throw new Error("LSP MCP requires a primary checkout root");
  }
  const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
  const pathspecs = Object.keys(extensions).map(extension => `:(icase,glob)**/*${extension}`);
  const names = execGitFileSync(["-c", "core.fsmonitor=false", "ls-files", "-z", "--cached", "--deduplicate", "--", ...pathspecs], git);
  /** @type {Buffer[]} */
  const entries = [];
  let bytes = 2;
  let omitted = 0;
  const deadline = Date.now() + 15000;
  const paths = names.toString("binary").split("\0").filter(Boolean);
  paths.sort((left, right) => left.toLowerCase().localeCompare(right.toLowerCase()) || left.localeCompare(right));
  for (const raw of paths) {
    if (Date.now() > deadline) throw new Error("LSP MCP snapshot exceeded its time limit");
    if (!raw) continue;
    let relative;
    try {
      relative = decoder.decode(Buffer.from(raw, "binary"));
    } catch {
      omitted++;
      continue;
    }
    const extension = path.extname(relative).toLowerCase();
    if (!Object.hasOwn(extensions, extension)) continue;
    if (!isSourcePath(relative) || !isRepositoryPath(relative) || entries.length >= MAX_SNAPSHOT_FILES) {
      omitted++;
      continue;
    }

    let text;
    try {
      text = decoder.decode(readGuardedFile(path.join(workspace, relative), MAX_FILE_BYTES));
    } catch {
      omitted++;
      continue;
    }
    if (text.includes("\0") || containsSensitiveContent(text)) {
      omitted++;
      continue;
    }
    const entry = Buffer.from(JSON.stringify({ path: relative, languageId: extensions[extension], text }));
    if (bytes + entry.length + 1 > MAX_SNAPSHOT_BYTES) {
      omitted++;
      continue;
    }
    if (entries.length) bytes++;
    entries.push(entry);
    bytes += entry.length;
  }
  const snapshot = "[" + entries.map(entry => entry.toString()).join(",") + "]";
  return { snapshot, count: entries.length, omitted };
}

/** @param {{info: (message: string) => void, exportVariable: (name: string, value: string) => void}} log */
function main(log) {
  try {
    const { GITHUB_WORKSPACE, RUNNER_TEMP, GH_AW_LSP_MCP_CHECKOUT, GH_AW_LSP_MCP_EXTENSIONS } = process.env;
    if (!GITHUB_WORKSPACE || !RUNNER_TEMP || !GH_AW_LSP_MCP_EXTENSIONS) throw new Error("Missing LSP MCP snapshot inputs");
    const checkout = GH_AW_LSP_MCP_CHECKOUT || "";
    if (checkout && !isRepositoryPath(checkout)) throw new Error("Invalid primary checkout path");
    const { snapshot, count, omitted } = snapshotSources(path.join(GITHUB_WORKSPACE, checkout), JSON.parse(GH_AW_LSP_MCP_EXTENSIONS));
    writeGuardedFile(path.join(RUNNER_TEMP, "gh-aw/lsp-mcp/snapshot.json"), Buffer.from(snapshot), { mode: 0o644, directoryMode: 0o755 });
    if (!process.env.GH_AW_LSP_MCP_REFACTOR_POLICY || !process.getuid || !process.getgid || process.getuid() === 0) throw new Error("LSP MCP requires a non-root checkout owner and a refactoring policy");
    writeGuardedFile(path.join(RUNNER_TEMP, "gh-aw/lsp-mcp/refactor-policy.json"), Buffer.from(process.env.GH_AW_LSP_MCP_REFACTOR_POLICY), { mode: 0o644, directoryMode: 0o755 });
    log.exportVariable("GH_AW_LSP_MCP_UID", String(process.getuid()));
    log.exportVariable("GH_AW_LSP_MCP_GID", String(process.getgid()));
    log.info(`LSP MCP snapshot: captured ${count} tracked source file(s); omitted ${omitted}`);
  } catch {
    throw new Error("LSP MCP could not initialize; a non-root Linux checkout owner, usable primary checkout, and refactoring policy are required");
  }
}

module.exports = { main, snapshotSources };
