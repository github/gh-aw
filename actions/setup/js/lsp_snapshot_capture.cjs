// @ts-check

const { createHmac, randomBytes } = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const { execGitSyncResult } = require("./git_helpers.cjs");
const { readGuardedFile, withGuardedDirectory, writeGuardedFile } = require("./symlink_guard.cjs");
const { containsSensitiveContent } = require("./redact_secrets.cjs");
const { MAX_FILE_BYTES, MAX_FILES } = require("./structural_diff_limits.cjs");

const MAX_WORKTREE_FILES = 10000;
const MAX_WORKTREE_BYTES = 32 * 1024 * 1024;
const MAX_TRANSFER_BYTES = 4 * 1024 * 1024;
const SNAPSHOT_TIMEOUT_MS = 15000;
const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });

function unavailable(skippedFiles = 0) {
  return { version: 1, status: "unavailable", skippedFiles, changes: [] };
}

/**
 * @typedef {{extension: string, languageId: string, command: string, args: string[]}} Language
 * @typedef {{text: string|null}} Source
 * @typedef {{path: string, extension: string, before: Source|null, after: Source|null}} Change
 * @typedef {{extension: string, text: string|null, eligible?: boolean}} SnapshotFile
 * @typedef {{includes?: string[], excludes?: string[]}} FileFilters
 */

/** @param {string} filename */
function isRepositoryPath(filename) {
  return !/[\x00-\x1f\x7f\\]/u.test(filename) && filename.split("/").every(part => part && part !== "." && part !== ".." && part.toLowerCase() !== ".git");
}

/** @param {string} workspace @param {FileFilters} [filters] */
function listSnapshotPaths(workspace, { includes = [], excludes = [] } = {}) {
  const args = ["-c", "core.fsmonitor=false", "ls-files", "-z", "--deduplicate", "--cached", "--others", "--exclude-standard"];
  if (includes.length || excludes.length) {
    // Git applies exclusions after includes, or to all candidates if there are no includes.
    args.push("--", ...includes.map(pattern => `:(top,glob)${pattern}`), ...excludes.map(pattern => `:(top,glob,exclude)${pattern}`));
  }
  return decoder.decode(readSnapshotGit(workspace, args)).split("\0").filter(Boolean);
}

/** @param {string} workspace @param {FileFilters} [filters] */
function listIgnoredSnapshotPaths(workspace, { includes = [], excludes = [] } = {}) {
  const args = ["-c", "core.fsmonitor=false", "ls-files", "-z", "--others", "--ignored", "--exclude-standard"];
  if (includes.length || excludes.length) {
    args.push("--", ...includes.map(pattern => `:(top,glob)${pattern}`), ...excludes.map(pattern => `:(top,glob,exclude)${pattern}`));
  }
  return decoder.decode(readSnapshotGit(workspace, args)).split("\0").filter(Boolean);
}

/** @param {string} workspace @param {string[]} args */
function readSnapshotGit(workspace, args) {
  // Preserve path bytes for strict UTF-8 decoding; do not inherit the runner environment or log Git output.
  const result = execGitSyncResult(args, { ...localGitOptions(workspace), encoding: "buffer" });
  if (result.status !== 0 || !Buffer.isBuffer(result.stdout)) {
    throw new Error("Could not read structural snapshot Git metadata", { cause: result.error });
  }
  return result.stdout;
}

/**
 * Git supplies names only. Read actual bytes separately, without following
 * worktree symlinks or running any Git conversion, checkout, or filter.
 * @param {string} workspace
 * @param {Set<string>} extensions
 * @param {Buffer} key
 * @param {FileFilters} [filters]
 */
function snapshot(workspace, extensions, key, filters) {
  if (process.platform !== "linux") throw new Error("Structural diff capture requires Linux guarded reads");
  const deadline = Date.now() + SNAPSHOT_TIMEOUT_MS;
  if (readSnapshotGit(workspace, ["rev-parse", "--show-prefix"]).toString().trim()) {
    throw new Error("Structural diff capture requires the primary checkout root");
  }
  const files = new Map();
  let bytes = 0;
  const ignored = new Set(listIgnoredSnapshotPaths(workspace, filters));
  const filenames = new Set([...listSnapshotPaths(workspace, filters), ...ignored]);
  for (const filename of filenames) {
    const extension = path.extname(filename).toLowerCase();
    if (!extensions.has(extension)) continue;
    if (files.size >= MAX_WORKTREE_FILES || Date.now() > deadline || bytes > MAX_WORKTREE_BYTES) {
      throw new Error("Structural diff capture exceeded its worktree budget");
    }
    const pathId = createHmac("sha256", key).update(filename).digest("hex");
    if (ignored.has(filename)) {
      files.set(pathId, { extension, text: null, eligible: false });
      continue;
    }
    /** @type {Source} */
    const source = { text: null };
    if (isRepositoryPath(filename)) {
      try {
        const content = readGuardedFile(path.join(workspace, filename), MAX_FILE_BYTES);
        bytes += content.length;
        const text = decoder.decode(content);
        if (!text.includes("\0")) source.text = text;
      } catch (error) {
        if (error && typeof error === "object" && Reflect.get(error, "code") === "ENOENT") continue;
        // Unsupported content is still a present side, not a deletion.
      }
    }
    files.set(pathId, { extension, ...source });
  }
  if (bytes > MAX_WORKTREE_BYTES) throw new Error("Structural diff capture exceeded its worktree budget");
  return files;
}

/** @param {string} cwd @returns {import("node:child_process").ExecFileSyncOptionsWithBufferEncoding} */
function localGitOptions(cwd) {
  return {
    cwd,
    env: {
      LANG: "C",
      PATH: "/usr/bin:/bin",
      GIT_CONFIG_NOSYSTEM: "1",
      GIT_CONFIG_GLOBAL: "/dev/null",
      GIT_ALLOW_PROTOCOL: "",
      GIT_NO_LAZY_FETCH: "1",
      GIT_TERMINAL_PROMPT: "0",
      GIT_OPTIONAL_LOCKS: "0",
      // Do not walk into a parent repository if the workspace has no checkout.
      GIT_CEILING_DIRECTORIES: path.dirname(cwd),
    },
    timeout: 5000,
    maxBuffer: 2 * 1024 * 1024,
    stdio: ["ignore", "pipe", "pipe"],
  };
}

/**
 * @param {Map<string,SnapshotFile>} before
 * @param {Map<string,SnapshotFile>} after
 * @param {(text: string) => boolean} [isSensitive]
 */
function collectChanges(before, after, isSensitive = containsSensitiveContent) {
  /** @type {Change[]} */
  const changes = [];
  let skippedFiles = 0;
  let bytes = 0;
  for (const key of [...new Set([...before.keys(), ...after.keys()])].sort()) {
    const old = before.get(key);
    const next = after.get(key);
    if (old && next) {
      if (old.eligible === false || next.eligible === false || old.eligible !== next.eligible) {
        skippedFiles++;
        continue;
      }
      if (old.text === null && next.text === null) {
        skippedFiles++;
        continue;
      }
      if (old.text !== null && old.text === next.text) continue;
    } else if ((old ?? next)?.eligible === false) {
      skippedFiles++;
      continue;
    }
    const extension = (next ?? old)?.extension;
    if (!extension) continue;
    const change = { path: key, extension, before: old ? { text: old.text } : null, after: next ? { text: next.text } : null };
    const changeBytes = Buffer.byteLength(JSON.stringify(change));
    // Keep a deterministic prefix within both input bounds.
    if (changes.length >= MAX_FILES || bytes + changeBytes > MAX_TRANSFER_BYTES - 8192) {
      skippedFiles++;
    } else if ([old?.text, next?.text].some(text => typeof text === "string" && isSensitive(text))) {
      skippedFiles++;
    } else {
      changes.push(change);
      bytes += changeBytes;
    }
  }
  return { version: 1, status: "ready", skippedFiles, changes };
}

/**
 * @param {{phase: string, languages: Language[], workspace: string, runnerTemp: string, filters?: FileFilters}} config
 * @param {{warn: (message: string) => void, info: (message: string) => void}} log
 */
function capture({ phase, languages, workspace, runnerTemp, filters }, { warn, info }) {
  const beforePath = path.join(runnerTemp, "gh-aw-lsp-before.json");
  const extensions = new Set(languages.map(language => language.extension));
  if (phase === "before") {
    try {
      const key = randomBytes(32);
      const baseline = snapshot(workspace, extensions, key, filters);
      const bytes = Buffer.from(JSON.stringify({ key: key.toString("hex"), files: [...baseline] }));
      if (bytes.length > 2 * MAX_WORKTREE_BYTES) throw new Error("Oversized structural diff baseline");
      writeGuardedFile(beforePath, bytes);
      info(`Structural diff baseline: captured ${baseline.size} file(s)`);
    } catch {
      warn("Structural diff baseline was not captured (missing checkout, unsupported runner, or capture limit)");
    }
    return;
  }
  if (phase !== "after") throw new Error("Invalid structural diff capture phase");
  let transfer;
  try {
    const baseline = readGuardedFile(beforePath, 2 * MAX_WORKTREE_BYTES);
    withGuardedDirectory(runnerTemp, false, directory => fs.unlinkSync(path.join(directory, path.basename(beforePath))));
    const { key, files } = JSON.parse(decoder.decode(baseline));
    if (typeof key !== "string" || !/^[0-9a-f]{64}$/u.test(key) || !Array.isArray(files)) throw new Error("Invalid structural diff baseline");
    transfer = collectChanges(new Map(files), snapshot(workspace, extensions, Buffer.from(key, "hex"), filters));
  } catch {
    warn("Structural diff snapshots are unavailable");
    transfer = unavailable();
  }
  try {
    writeGuardedFile(path.join(runnerTemp, "gh-aw/structural-diff-input/snapshots.json"), Buffer.from(JSON.stringify(transfer)));
  } catch {
    throw new Error("Structural diff snapshot transfer could not be staged");
  }
  if (transfer.status === "ready") info(`Structural diff snapshots: selected ${transfer.changes.length} changed file(s); omitted ${transfer.skippedFiles}`);
}

module.exports = { capture, collectChanges, isRepositoryPath, listSnapshotPaths, localGitOptions, MAX_TRANSFER_BYTES };
