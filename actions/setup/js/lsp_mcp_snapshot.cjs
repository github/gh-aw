// @ts-check
/// <reference types="@actions/github-script" />

const { execFileSync } = require("node:child_process");
const path = require("node:path");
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
  if (execFileSync("/usr/bin/git", ["rev-parse", "--show-prefix"], git).toString().trim()) {
    throw new Error("LSP MCP requires a primary checkout root");
  }
  const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
  const pathspecs = Object.keys(extensions).map(extension => `:(icase,glob)**/*${extension}`);
  const names = execFileSync("/usr/bin/git", ["-c", "core.fsmonitor=false", "ls-files", "-z", "--cached", "--deduplicate", "--", ...pathspecs], git);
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

/** @param {{info: (message: string) => void}} log */
function main(log) {
  try {
    const { GITHUB_WORKSPACE, RUNNER_TEMP, GH_AW_LSP_MCP_CHECKOUT, GH_AW_LSP_MCP_EXTENSIONS } = process.env;
    if (!GITHUB_WORKSPACE || !RUNNER_TEMP || !GH_AW_LSP_MCP_EXTENSIONS) throw new Error("Missing LSP MCP snapshot inputs");
    const checkout = GH_AW_LSP_MCP_CHECKOUT || "";
    if (checkout && !isRepositoryPath(checkout)) throw new Error("Invalid primary checkout path");
    const { snapshot, count, omitted } = snapshotSources(path.join(GITHUB_WORKSPACE, checkout), JSON.parse(GH_AW_LSP_MCP_EXTENSIONS));
    writeGuardedFile(path.join(RUNNER_TEMP, "gh-aw/lsp-mcp/snapshot.json"), Buffer.from(snapshot), { mode: 0o644, directoryMode: 0o755 });
    log.info(`LSP MCP snapshot: captured ${count} tracked source file(s); omitted ${omitted}`);
  } catch {
    throw new Error("Read-only LSP MCP could not capture the primary checkout; a Linux runner and a usable checkout are required");
  }
}

module.exports = { main, snapshotSources };
