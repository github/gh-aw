// @ts-check
/// <reference types="@actions/github-script" />

/**
 * Utilities shared by git patch generation and validation code.
 *
 * This module intentionally has no side effects and no coupling to the
 * patch-generation orchestration in generate_git_patch.cjs. Each helper is
 * pure/stateless or performs a well-defined local filesystem operation, which
 * keeps the surface small, easy to test against a real git repo, and reusable
 * by other safe-output handlers (e.g. bundle transport, create_pull_request
 * fallback paths).
 */

const fs = require("fs");
const path = require("path");
const zlib = require("zlib");
const { spawnSync } = require("child_process");

const { getErrorMessage } = require("./error_helpers.cjs");
const { execLocalGitSync: execGitSync } = require("./git_helpers.cjs");
const { scopedArtifactFilename } = require("./work_queue_client.cjs");
const { normalizeCommitSHA } = require("./commit_sha_helpers.cjs");
const { excludePathspecs } = require("./glob_pattern_helpers.cjs");

/** @param {unknown} value @param {string} cwd */
function resolveVerifiedBaseSha(value, cwd) {
  const sha = normalizeCommitSHA(value);
  if (!sha) return "";
  try {
    return execGitSync(["rev-parse", "--verify", `${sha}^{commit}`], { cwd, suppressLogs: true }).trim();
  } catch {
    return "";
  }
}

/**
 * Debug logging helper - logs to stderr when DEBUG env var matches
 * @param {string} message - Debug message to log
 */
function debugLog(message) {
  const debug = process.env.DEBUG || "";
  if (debug === "*" || debug.includes("generate_git_patch") || debug.includes("patch")) {
    console.error(`[git_patch_utils] ${message}`);
  }
}

/**
 * Sanitize a string for use as a patch filename component.
 * Replaces path separators and special characters with dashes.
 * @param {string} value - The value to sanitize
 * @param {string} fallback - Fallback value when input is empty or nullish
 * @returns {string} The sanitized string safe for use in a filename
 */
function sanitizeForFilename(value, fallback) {
  if (!value) return fallback;
  return value
    .replace(/[/\\:*?"<>|]/g, "-")
    .replace(/-{2,}/g, "-")
    .replace(/^-|-$/g, "")
    .toLowerCase();
}

/**
 * Sanitize a branch name for use as a patch filename
 * @param {string} branchName - The branch name to sanitize
 * @returns {string} The sanitized branch name safe for use in a filename
 */
function sanitizeBranchNameForPatch(branchName) {
  const sanitized = sanitizeForFilename(branchName, "unknown");
  if (!sanitized || (branchName && /^-+$/.test(branchName.trim()))) {
    throw new Error("Invalid branch name: provide a name containing more than dashes or filename separators.");
  }
  return sanitized;
}

/**
 * Sanitize a repo slug for use in a filename
 * @param {string} repoSlug - The repo slug (owner/repo)
 * @returns {string} The sanitized slug safe for use in a filename
 */
function sanitizeRepoSlugForPatch(repoSlug) {
  return sanitizeForFilename(repoSlug, "");
}

/** Longest repo label kept in invocation-scoped names. */
const MAX_ARTIFACT_REPO_LABEL = 64;

/**
 * Validate a per-invocation transport identifier.
 * @param {string | undefined} artifactId
 * @returns {string | undefined}
 */
function validateArtifactId(artifactId) {
  if (artifactId === undefined) return undefined;
  if (typeof artifactId !== "string" || !/^[a-f0-9]{32}$/.test(artifactId)) throw new Error("Invalid transport artifact identifier");
  return artifactId;
}

/** @param {string} canonicalPath */
function transportWritePath(canonicalPath) {
  return process.env.GH_AW_PR_TRANSPORT_EXCHANGE === "1" ? canonicalPath.replace(/^\/tmp\/gh-aw\//, "/tmp/gh-aw-safeoutputs-exchange/") : canonicalPath;
}

/**
 * Get the patch file path for a given branch name
 *
 * Without an identifier this is the legacy `aw-<branch>.patch` name written by
 * generate_git_patch.sh. With a validated per-invocation identifier the name is
 * `aw-<id>.patch`: the identifier is unique per call and independent of any
 * branch-name normalization applied between collection and publication, and the
 * name stays within filesystem limits for any branch length.
 * @param {string} branchName - The branch name
 * @param {string} [artifactId] - Per-invocation transport identifier
 * @returns {string} The full patch file path
 */
function getPatchPathForBranch(branchName, artifactId) {
  const sanitized = sanitizeBranchNameForPatch(branchName);
  const id = validateArtifactId(artifactId);
  return scopedArtifactFilename(`/tmp/gh-aw/aw-${id || sanitized}.patch`);
}

/**
 * Get the patch file path for a given branch name and repo slug
 * Used for multi-repo scenarios to prevent patch file collisions
 * @param {string} branchName - The branch name
 * @param {string} repoSlug - The repository slug (owner/repo)
 * @param {string} [artifactId] - Per-invocation transport identifier
 * @returns {string} The full patch file path including repo disambiguation
 */
function getPatchPathForBranchInRepo(branchName, repoSlug, artifactId) {
  const sanitizedBranch = sanitizeBranchNameForPatch(branchName);
  const sanitizedRepo = sanitizeRepoSlugForPatch(repoSlug);
  const id = validateArtifactId(artifactId);
  if (id) {
    const repoLabel = sanitizedRepo.slice(0, MAX_ARTIFACT_REPO_LABEL).replace(/-$/, "");
    return scopedArtifactFilename(`/tmp/gh-aw/aw-${repoLabel ? `${repoLabel}-` : ""}${id}.patch`);
  }
  return scopedArtifactFilename(`/tmp/gh-aw/aw-${sanitizedRepo}-${sanitizedBranch}.patch`);
}

/**
 * Builds the pathspec arguments to exclude specific files from a git command.
 * Produces ["--", ":(exclude)pattern1", ":(exclude)pattern2", ...] or [] when
 * the input is empty/unset. These are passed after a "--" so git treats them
 * as pathspecs, not revisions.
 *
 * @param {string[] | undefined | null} excludedFiles - Glob patterns to exclude
 * @returns {string[]} Arguments to append to a git format-patch or git diff call
 */
function buildExcludePathspecs(excludedFiles) {
  if (!Array.isArray(excludedFiles) || excludedFiles.length === 0) {
    return [];
  }
  return ["--", ...excludePathspecs(excludedFiles)];
}

/**
 * Compute net UTF-8 bytes added by a unified diff.
 *
 * "Net added bytes" per file = (bytes in added lines) − (bytes in deleted lines), clamped to
 * zero per file, then summed across all files in the diff.
 *
 * Using the net value instead of raw additions means that files which are
 * completely rewritten with similar-sized content (e.g. a JSON object whose
 * keys are regenerated) contribute only their actual growth to the patch-size
 * budget rather than their entire new content.  This avoids the false positive
 * where the tool reports "entire source code size" for a rewrite that barely
 * changes the logical payload.
 *
 * Clamping is applied per file, not globally, so that a large deletion in one
 * file cannot mask a large addition in a different file.  Each file's net
 * contribution is clamped to zero independently before being added to the
 * running total.
 *
 * Rules:
 *   - Only lines inside diff hunks (after the first "@@" line) are examined.
 *   - Lines that start with "+++" (file header) are excluded because they appear
 *     before the first "@@" and are never inside a hunk.
 *   - A new "diff " line flushes the current file's net contribution and resets
 *     per-file counters.
 *   - Binary files carry no hunks. For a "GIT binary patch" (`git diff --binary`)
 *     the resulting file size from the first (forward) block is counted as added
 *     bytes: N for "literal N", or the target size decoded from a "delta N" block
 *     (N is only the delta payload size). An undecodable delta or a bare
 *     "Binary files ... differ" line yields Infinity to fail closed.
 *
 * @param {string} patchContent - Output of `git diff` (unified diff format)
 * @returns {number} Sum of per-file net added bytes (≥ 0), or Infinity when a binary size is unknown
 */
function getPatchDiffSizeBytes(patchContent) {
  let inHunk = false;
  let inBinaryPatch = false;
  let binaryCounted = false;
  /** @type {{ size: number, lines: string[] } | null} */
  let pendingDelta = null;
  let fileAdd = 0;
  let fileDel = 0;
  let total = 0;
  const flushDelta = () => {
    if (pendingDelta) {
      fileAdd += getGitBinaryDeltaTargetSize(pendingDelta.lines, pendingDelta.size);
      pendingDelta = null;
    }
  };
  for (const line of patchContent.split("\n")) {
    if (line.startsWith("diff ")) {
      flushDelta();
      total += Math.max(0, fileAdd - fileDel);
      fileAdd = 0;
      fileDel = 0;
      inHunk = false;
      inBinaryPatch = false;
      binaryCounted = false;
    } else if (line.startsWith("@@")) {
      inHunk = true;
    } else if (!inHunk && line.startsWith("Binary files ") && line.endsWith(" differ")) {
      return Infinity;
    } else if (!inHunk && line === "GIT binary patch") {
      inBinaryPatch = true;
      continue;
    }
    if (inBinaryPatch) {
      if (pendingDelta) {
        if (line === "") {
          flushDelta();
        } else {
          pendingDelta.lines.push(line);
        }
        continue;
      }
      const sizeMatch = line.match(/^(literal|delta) (\d+)$/);
      if (sizeMatch && !binaryCounted) {
        binaryCounted = true;
        if (sizeMatch[1] === "literal") {
          fileAdd += Number(sizeMatch[2]);
        } else {
          // "delta N" gives the delta payload size, not the resulting file size.
          pendingDelta = { size: Number(sizeMatch[2]), lines: [] };
        }
      }
      continue;
    }
    if (inHunk) {
      if (line.startsWith("+")) {
        fileAdd += Buffer.byteLength(line + "\n", "utf8");
      } else if (line.startsWith("-")) {
        fileDel += Buffer.byteLength(line + "\n", "utf8");
      }
    }
  }
  flushDelta();
  total += Math.max(0, fileAdd - fileDel);
  return total;
}

const GIT_BASE85_ALPHABET = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz!#$%&()*+-;<=>?@^_`{|}~";

/**
 * Decode the resulting (target) file size from a "GIT binary patch" delta block.
 *
 * Each data line is a length character (A-Z = 1-26, a-z = 27-52 bytes) followed
 * by git base85 data; the decoded bytes are a zlib stream whose inflated payload
 * starts with two varints: the source size and the target size.
 *
 * @param {string[]} lines - Encoded data lines of the delta block
 * @param {number} deltaSize - Declared inflated delta size
 * @returns {number} Target file size, or Infinity when the block cannot be decoded
 */
function getGitBinaryDeltaTargetSize(lines, deltaSize) {
  try {
    /** @type {number[]} */
    const bytes = [];
    for (const line of lines) {
      const lenChar = line.charCodeAt(0);
      let len;
      if (lenChar >= 65 && lenChar <= 90) len = lenChar - 64;
      else if (lenChar >= 97 && lenChar <= 122) len = lenChar - 96 + 26;
      else return Infinity;
      const data = line.slice(1);
      if (data.length !== Math.ceil(len / 4) * 5) return Infinity;
      const lineBytes = [];
      for (let i = 0; i < data.length; i += 5) {
        let acc = 0;
        for (let j = 0; j < 5; j++) {
          const digit = GIT_BASE85_ALPHABET.indexOf(data[i + j]);
          if (digit < 0) return Infinity;
          acc = acc * 85 + digit;
        }
        if (acc > 0xffffffff) return Infinity;
        lineBytes.push((acc >>> 24) & 0xff, (acc >>> 16) & 0xff, (acc >>> 8) & 0xff, acc & 0xff);
      }
      bytes.push(...lineBytes.slice(0, len));
    }
    const inflated = zlib.inflateSync(Buffer.from(bytes), { maxOutputLength: Math.max(1, deltaSize) });
    let pos = 0;
    const readVarint = () => {
      let value = 0;
      let shift = 0;
      for (;;) {
        if (pos >= inflated.length || shift > 49) throw new Error("truncated delta header");
        const byte = inflated[pos++];
        value += (byte & 0x7f) * 2 ** shift;
        shift += 7;
        if (!(byte & 0x80)) return value;
      }
    };
    readVarint();
    return readVarint();
  } catch {
    return Infinity;
  }
}

/**
 * Compute the net patch diff size for staged changes (git diff --cached).
 *
 * Text files use per-file net diff accounting. Files containing NUL bytes on
 * either side count their full staged blob size, independently of attributes.
 *
 * @param {Object} options
 * @param {(args: string[], opts?: Record<string, any>) => string} options.execGitSyncFn
 * @param {string} [options.cwd]
 * @param {string[]} [options.pathspecs] - Optional pathspecs to limit the staged diff
 * @returns {number}
 */
function getStagedPatchDiffSizeBytes({ execGitSyncFn, cwd, pathspecs }) {
  if (Array.isArray(pathspecs) && pathspecs.length === 0) {
    return 0;
  }
  const args = ["diff", "--cached", "--no-renames", "--no-abbrev", "--raw", "-z"];
  if (Array.isArray(pathspecs)) {
    args.push("--", ...pathspecs);
  }
  const raw = execGitSyncFn(args, { stdio: "pipe", cwd });
  if (!raw) return 0;
  const fields = raw.split("\0");
  if (fields.pop() !== "" || fields.length % 2 !== 0) throw new Error("Invalid staged diff metadata");
  const changes = [];
  const ids = new Set();
  for (let i = 0; i < fields.length; i += 2) {
    const match = fields[i].match(/^:(\d{6}) (\d{6}) ([0-9a-f]{40,64}) ([0-9a-f]{40,64}) ([A-Z])$/);
    if (!match || !fields[i + 1] || fields[i + 1].includes("\ufffd") || !["A", "M", "D", "T"].includes(match[5])) {
      throw new Error("Invalid staged diff metadata");
    }
    // A deletion contributes zero regardless of its previous content.
    if (match[5] === "D") continue;
    const oldBlob = match[1] !== "000000" && match[1] !== "160000" ? match[3] : null;
    const newBlob = match[2] !== "000000" && match[2] !== "160000" ? match[4] : null;
    if (oldBlob) ids.add(oldBlob);
    if (newBlob) ids.add(newBlob);
    changes.push({ path: fields[i + 1], oldBlob, newBlob });
  }
  const blobs = inspectStagedBlobs([...ids], cwd);
  let total = 0;
  const textPaths = [];
  for (const change of changes) {
    const oldBlob = change.oldBlob && blobs[change.oldBlob];
    const newBlob = change.newBlob && blobs[change.newBlob];
    if (oldBlob?.binary || newBlob?.binary) {
      total += newBlob?.size || 0;
    } else {
      textPaths.push(`:(literal)${change.path}`);
    }
  }
  // Keep argument lists bounded on repositories with many staged files.
  for (let i = 0; i < textPaths.length; i += 100) {
    const patch = execGitSyncFn(["diff", "--cached", "--no-renames", "--text", "--no-ext-diff", "--no-textconv", "--", ...textPaths.slice(i, i + 100)], { stdio: "pipe", cwd });
    total += getPatchDiffSizeBytes(patch);
  }
  return total;
}

/**
 * @param {string[]} ids
 * @param {string | undefined} cwd
 * @returns {Record<string, {size: number, binary: boolean}>}
 */
function inspectStagedBlobs(ids, cwd) {
  if (!ids.length) return {};
  const result = spawnSync(process.execPath, [path.join(__dirname, "staged_blob_reader.cjs")], {
    cwd,
    input: JSON.stringify(ids),
    encoding: "utf8",
    maxBuffer: 100 * 1024 * 1024,
    timeout: 60_000,
  });
  if (result.error || result.status !== 0) throw new Error("Unable to inspect staged Git blobs");
  return JSON.parse(result.stdout);
}

/**
 * Compute the net diff size in bytes between two refs in the given git repo.
 *
 * This is the value that should be compared against `max_patch_size` in
 * push_to_pull_request_branch: it reflects how much the PR branch will
 * actually change as a result of the push, independent of how the patch or
 * bundle transport encodes the commit history.
 *
 * Implementation note: we use `git diff --binary --output=<tmpfile>` rather
 * than buffering the diff through execGitSync's stdout. That keeps memory
 * usage O(1) regardless of the diff size (we just stat the file) and avoids
 * hitting the execGitSync maxBuffer on large binary diffs. The temp file is
 * removed in `finally` on success, failure, and stat failure alike.
 *
 * @param {Object} args - Arguments
 * @param {string} args.baseRef - Base ref (commit SHA, branch, or ref)
 * @param {string} args.headRef - Head ref (commit SHA, branch, or ref)
 * @param {string} args.cwd - Working directory containing the git repo
 * @param {string} args.tmpPath - Absolute path to the temp diff file (will be
 *   written and removed by this function)
 * @param {string[]} [args.excludedFiles] - Glob patterns to exclude
 * @returns {number | null} The net diff size in bytes, or null on failure
 */
function computeIncrementalDiffSize({ baseRef, headRef, cwd, tmpPath, excludedFiles }) {
  if (!baseRef || !headRef || !cwd || !tmpPath) {
    return null;
  }
  const excludeArgs = buildExcludePathspecs(excludedFiles);
  /** @type {any} */
  let diffSize = null;
  try {
    execGitSync(["diff", "--binary", `--output=${tmpPath}`, `${baseRef}..${headRef}`, ...excludeArgs], { cwd });
    if (fs.existsSync(tmpPath)) {
      diffSize = fs.statSync(tmpPath).size;
      debugLog(`Computed incremental net diffSize=${diffSize} bytes (baseRef=${baseRef}..${headRef})`);
    }
  } catch (diffErr) {
    debugLog(`Failed to compute incremental net diffSize - ${describeGitFailure(getErrorMessage(diffErr), cwd)}`);
  } finally {
    // Best-effort cleanup of the temp diff file; we only needed its size.
    try {
      if (fs.existsSync(tmpPath)) {
        fs.unlinkSync(tmpPath);
      }
    } catch {
      // Cleanup failure is non-fatal.
    }
  }
  return diffSize;
}

/**
 * Returns true when `ancestor` is an ancestor of (or identical to) `descendant`.
 * Any git failure (unknown revision, missing object, corrupt object store) is
 * treated as "not an ancestor" - callers only need a boolean signal for base
 * selection. Failures are suppressed here (suppressLogs: true); callers that
 * need richer diagnostics on an unexpected failure should call
 * describeGitFailure on their own caught error instead.
 * @param {string} ancestor
 * @param {string} descendant
 * @param {string|undefined} cwd
 * @returns {boolean}
 */
function isAncestorCommit(ancestor, descendant, cwd) {
  try {
    execGitSync(["merge-base", "--is-ancestor", "--", ancestor, descendant], { cwd, suppressLogs: true });
    return true;
  } catch {
    return false;
  }
}

/**
 * Returns true when the repository is a partial clone (objects are fetched lazily
 * from a promisor remote). Artifact generation requires these objects locally.
 * @param {string|undefined} cwd
 * @returns {boolean}
 */
function isPartialClone(cwd) {
  try {
    return execGitSync(["config", "--get", "remote.origin.promisor"], { cwd, suppressLogs: true }).trim() === "true";
  } catch {
    return false;
  }
}

/**
 * Appends a partial-clone diagnostic to an error message when the failure looks like
 * unavailable objects in a promisor remote checkout.
 * @param {string} message
 * @param {string|undefined} cwd
 * @returns {string}
 */
function describeGitFailure(message, cwd) {
  const objectFailure = /(?:^|\n|ERR_SYSTEM: )fatal: (?:bad object \S+|(?:unable to read|could not read) [0-9a-f]{40}(?:[0-9a-f]{24})?\b|missing (?:blob|tree|commit) object\b)/i;
  const unavailableObject = /promisor|Authentication failed|Invalid username or token|fetch-pack|object not found/i.test(message) || objectFailure.test(message);
  const safeMessage = "Git operation failed. Ensure the checkout contains the required refs and objects before agent execution.";
  if (!unavailableObject || !isPartialClone(cwd)) return safeMessage;
  return (
    `${safeMessage} ` +
    "This repository is a partial clone (remote.origin.promisor=true) with required objects unavailable locally. " +
    "Artifact generation disables all Git transports, including lazy fetches from the agent-writable checkout. " +
    "Fetch the required objects during checkout (for example checkout.fetch-depth: 0 without a blob filter) to avoid lazy fetches."
  );
}

const BUNDLE_PREVIEW_HEADER = "GH-AW incremental bundle preview v1";

module.exports = {
  BUNDLE_PREVIEW_HEADER,
  resolveVerifiedBaseSha,
  sanitizeForFilename,
  sanitizeBranchNameForPatch,
  sanitizeRepoSlugForPatch,
  getPatchPathForBranch,
  getPatchPathForBranchInRepo,
  transportWritePath,
  buildExcludePathspecs,
  computeIncrementalDiffSize,
  getPatchDiffSizeBytes,
  getStagedPatchDiffSizeBytes,
  isAncestorCommit,
  isPartialClone,
  describeGitFailure,
};
