// @ts-check
"use strict";

const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const crypto = require("node:crypto");
const { spawnSync } = require("node:child_process");
const { buildExcludePathspecs, getPatchPathForBranchInRepo } = require("./git_patch_utils.cjs");
const { getBundlePathForBranchInRepo } = require("./generate_git_bundle.cjs");
const { createTransportIntegrity } = require("./transport_integrity.cjs");
const { extractPatchBaseCommit } = require("./commit_sha_helpers.cjs");
const { checkFileProtectionPostApply } = require("./manifest_file_helpers.cjs");
const { getExcludedFiles } = require("./workflow_file_exclusions.cjs");
const { digest: jsonDigest } = require("./work_queue_codec.cjs");

const MiB = 1024 * 1024;
const MAX_FILES = 32768;
const MAX_BLOB = 64 * MiB;
const MAX_TREE_BYTES = 256 * MiB;
const MAX_TRANSPORT = 64 * MiB;
const SHA = /^[a-f0-9]{40}$/;
const utf8 = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });
const sha256 = data => crypto.createHash("sha256").update(data).digest("hex");

// Ignore unrelated agent logs and reports, but never choose among alternate transports.
function transportPaths(dir, repository, branch) {
  const patch = path.join(dir, path.basename(getPatchPathForBranchInRepo(branch, repository)));
  const bundle = path.join(dir, path.basename(getBundlePathForBranchInRepo(branch, repository)));
  const missing = new Set([patch, bundle]);
  let count = 0;
  function visit(parent, depth) {
    if (depth > 32) throw new Error("Agent artifact exceeds directory depth limit");
    const listing = fs.opendirSync(parent);
    try {
      for (let entry; (entry = listing.readSync());) {
        if (++count > MAX_FILES) throw new Error("Agent artifact exceeds entry limit");
        const name = path.join(parent, entry.name);
        if (/\.(patch|bundle)$/i.test(entry.name)) {
          if (!missing.delete(name) || !entry.isFile()) throw new Error("Unexpected or ambiguous candidate transport");
          const stat = fs.lstatSync(name);
          if (!stat.isFile() || !stat.size || stat.size > MAX_TRANSPORT) throw new Error("Candidate transport exceeds input limits");
        } else if (entry.isDirectory()) visit(name, depth + 1);
        // Ignore unrelated entries; never follow a link while discovering transports.
      }
    } finally {
      listing.closeSync();
    }
  }
  if (!fs.lstatSync(dir).isDirectory()) throw new Error("Expected an agent artifact directory");
  visit(dir, 0);
  if (missing.size) throw new Error("Expected exactly one repo-qualified candidate patch and bundle pair");
  return { patch, bundle };
}

// The producer advertises refs/heads/<branch>, or HEAD for filtered bundles.
// Parse only its narrow bundle format. Never accept filters, an object recovery
// envelope, extra tips, a different prerequisite, or an arbitrary refspec.
function parseBundle(bundle, base, branch) {
  const end = bundle.subarray(0, 65536).indexOf("\n\n");
  if (end < 0) throw new Error("Invalid candidate bundle header");
  const lines = bundle.subarray(0, end).toString("utf8").split("\n");
  const version = lines.shift();
  if (version === "# v3 git bundle" && lines[0] === "@object-format=sha1") lines.shift();
  else if (version !== "# v2 git bundle") throw new Error("Unsupported candidate bundle format");
  if (lines[0]?.startsWith(`-${base} `) || lines[0] === `-${base}`) lines.shift();
  const head = lines[0]?.match(/^([0-9a-f]{40}) ([^\s]+)$/u);
  if (lines.length !== 1 || !head || (head[2] !== "HEAD" && head[2] !== `refs/heads/${branch}`)) throw new Error("Expected exactly one advertised candidate for this branch and base");
  const pack = bundle.subarray(end + 2);
  if (pack.length < 32 || !pack.subarray(0, 4).equals(Buffer.from("PACK")) || !pack.readUInt32BE(8) || pack.readUInt32BE(8) > MAX_FILES) throw new Error("Invalid or oversized candidate pack");
  return { commit: head[1], pack };
}

// Do not inherit injected config, object replacements, ambient credentials,
// alternate indexes or a worktree from the runner environment. The candidate
// is processed in a fresh bare repo with only the checkout's object database.
/** @returns {(args:string[], input?:Buffer|string, maxBuffer?:number) => Buffer} */
function gitRunner(cwd, variables = {}) {
  const env = {
    PATH: process.env.PATH,
    LC_ALL: "C",
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_CONFIG_GLOBAL: "/dev/null",
    GIT_ATTR_NOSYSTEM: "1",
    GIT_ALLOW_PROTOCOL: "",
    GIT_NO_LAZY_FETCH: "1",
    GIT_NO_REPLACE_OBJECTS: "1",
    GIT_TERMINAL_PROMPT: "0",
    ...variables,
  };
  return (args, input = undefined, maxBuffer = 8 * MiB) => {
    // On the supported Linux runners also bound Git itself, including zlib
    // expansion, delta resolution and temporary pack files (not just stdout).
    const result = spawnSync("prlimit", ["--as=1073741824", "--fsize=536870912", "--cpu=45", "--", "git", "--no-pager", "-c", "core.hooksPath=/dev/null", "-c", `safe.directory=${cwd}`, ...args], {
      cwd,
      env,
      input,
      maxBuffer,
      timeout: 60_000,
      killSignal: "SIGKILL",
    });
    // stderr may contain attacker-controlled paths, patch lines or commit text.
    if (result.error || result.status !== 0) throw new Error(`Cannot prepare tested candidate: git ${args[0]} failed`);
    return result.stdout;
  };
}

function validatePath(file) {
  const parts = file.split("/");
  if (
    parts.length > 64 ||
    Buffer.byteLength(file) > 4095 ||
    /[\p{Cc}\p{Cf}\\:]/u.test(file) ||
    parts.some(part => !part || part === "." || part === ".." || /[. ]$/.test(part) || /^(\.git|git~[1-9][0-9]*)$/i.test(part) || Buffer.byteLength(part) > 255)
  )
    throw new Error("Unsafe path in candidate tree");
}

function nulRecords(bytes) {
  if (bytes.length && bytes[bytes.length - 1] !== 0) throw new Error("Incomplete Git path listing");
  return bytes.length ? utf8.decode(bytes.subarray(0, -1)).split("\0") : [];
}

function treeInventory(git, tree) {
  const entries = nulRecords(git(["ls-tree", "-rzlt", "--full-tree", tree]));
  if (entries.length > MAX_FILES) throw new Error("Candidate tree exceeds entry limit");
  let total = 0;
  return entries.map(entry => {
    const match = /^(100644|100755|040000) (blob|tree) ([0-9a-f]{40}) +([0-9]+|-)\t(.+)$/su.exec(entry);
    if (!match) throw new Error("Unsupported mode or object in candidate tree");
    const [, mode, type, oid, sizeString, file] = match;
    validatePath(file);
    const size = type === "tree" ? 0 : Number(sizeString);
    if ((type === "tree") !== (mode === "040000") || !Number.isSafeInteger(size) || size > MAX_BLOB || (total += size) > MAX_TREE_BYTES) throw new Error("Invalid or oversized candidate tree");
    return { mode, oid, file, size };
  });
}

function positiveLimit(value, fallback) {
  if (value === undefined) return fallback;
  if (!/^[1-9][0-9]*$/.test(String(value)) || !Number.isSafeInteger(Number(value))) throw new Error("Invalid configured candidate limit");
  return Number(value);
}

function validateDelta(git, base, tree, config, patchBytes) {
  // --no-renames ensures both ends of moves (including deletions) are evaluated.
  const list = ["diff-tree", "-r", "--no-commit-id", "--name-only", "--no-renames", "-z", base, tree];
  const files = nulRecords(git([...list, "--"]));
  if (!files.length) throw new Error("Empty candidate tree delta");
  files.forEach(validatePath);
  if (config) {
    if (files.length > positiveLimit(config.max_patch_files, 100)) throw new Error("Candidate exceeds max-patch-files");
    const maxBytes = Math.min(MAX_TRANSPORT, positiveLimit(config.max_patch_size, 4096) * 1024);
    if (patchBytes > maxBytes) throw new Error("Candidate exceeds max-patch-size");
    const excludes = buildExcludePathspecs(getExcludedFiles(config));
    if (excludes.length && nulRecords(git([...list, ...excludes])).length !== files.length) throw new Error("Candidate modifies an excluded file");
    if (checkFileProtectionPostApply(files, config).action !== "allow") throw new Error("Candidate tree violates configured file protection");
    // The mail may use a different amount of context or a compact encoding.
    // Bound a fresh, deterministic binary diff of the actual objects as well.
    const diff = git(["diff", "--no-ext-diff", "--no-textconv", "--binary", "--no-renames", base, tree, "--"], undefined, maxBytes + 1);
    if (diff.length > maxBytes) throw new Error("Candidate exceeds max-patch-size");
  }
}

function createScratch(prefix) {
  try {
    return fs.mkdtempSync(prefix);
  } catch (cause) {
    throw new Error("Unable to create private candidate preparation directory", { cause });
  }
}

function removeScratch(directory) {
  try {
    if (directory) fs.rmSync(directory, { recursive: true, force: true });
  } catch (cause) {
    throw new Error("Unable to clean private candidate preparation directory", { cause });
  }
}

function exportTree(git, entries, filesDir, cwd) {
  const dest = path.resolve(filesDir);
  const parent = path.dirname(dest);
  let stage;
  try {
    const parentReal = fs.realpathSync(parent);
    const worktree = fs.realpathSync(cwd);
    if (parent !== parentReal || parent === worktree || parent.startsWith(worktree + path.sep)) throw new Error("Candidate files must be exported outside the checkout to a real directory");
    const existing = fs.lstatSync(dest, { throwIfNoEntry: false });
    if (existing && (!existing.isDirectory() || fs.readdirSync(dest).length)) throw new Error("Candidate export destination is not an empty real directory");
    // Build in a fresh private directory so no path in an existing tree is ever
    // followed or overwritten, and a failed export cannot return a partial tree.
    stage = createScratch(path.join(parent, ".candidate-files-"));
    const blobs = entries.filter(entry => entry.mode !== "040000");
    for (const { file } of entries.filter(entry => entry.mode === "040000")) {
      fs.mkdirSync(path.join(stage, file));
      fs.chmodSync(path.join(stage, file), 0o755);
    }
    for (let start = 0; start < blobs.length;) {
      let end = start;
      let bytes = 0;
      do {
        bytes += blobs[end++].size + 80;
      } while (end < blobs.length && end - start < 256 && bytes + blobs[end].size < 4 * MiB);
      const batch = blobs.slice(start, end);
      const result = git(["cat-file", "--batch"], batch.map(item => item.oid + "\n").join(""), bytes + 1024);
      let offset = 0;
      for (const { file, oid, size, mode } of batch) {
        const header = Buffer.from(`${oid} blob ${size}\n`);
        if (!result.subarray(offset, offset + header.length).equals(header)) throw new Error("Unexpected candidate blob");
        offset += header.length;
        if (result[offset + size] !== 10) throw new Error("Truncated candidate blob");
        const output = path.join(stage, file);
        fs.writeFileSync(output, result.subarray(offset, offset + size), { flag: "wx", mode: 0o600 });
        fs.chmodSync(output, mode === "100755" ? 0o755 : 0o644);
        offset += size + 1;
      }
      if (offset !== result.length) throw new Error("Unexpected candidate blob data");
      start = end;
    }
    fs.chmodSync(stage, 0o755);
    fs.renameSync(stage, dest);
    stage = undefined;
  } catch (cause) {
    if (cause && typeof cause === "object" && "syscall" in cause) throw new Error("Unable to export candidate files safely", { cause });
    throw cause;
  } finally {
    removeScratch(stage);
  }
}

/**
 * Bind the one producer transport pair to independently trusted run inputs.
 * `base` must be the supported branch run's GITHUB_SHA, not a message field.
 * Publisher passes the complete trusted handler `config` (never agent JSON).
 * The supervisor can omit config. Only the test `policy` enters the evidence.
 * @param {{cwd:string, artifactDir:string, repository:string, base:string, branch:string, policy:object, runId:string|number, runAttempt:string|number, filesDir?:string, config?:object}} options
 */
function prepareTestedCandidate({ cwd, artifactDir, repository, base, branch, policy, runId, runAttempt, filesDir, config }) {
  if (!SHA.test(base) || !/^[A-Za-z0-9._-]+\/[A-Za-z0-9._-]+$/.test(repository) || !branch || branch.startsWith("-") || branch.length > 255 || !policy || typeof policy !== "object") throw new Error("Invalid tested candidate identity");
  if (![runId, runAttempt].every(id => /^[1-9][0-9]{0,19}$/.test(String(id)))) throw new Error("Invalid tested candidate run identity");
  const checkoutGit = gitRunner(cwd);
  checkoutGit(["check-ref-format", `refs/heads/${branch}`]);
  if (checkoutGit(["rev-parse", "--verify", "HEAD^{commit}"]).toString().trim() !== base) throw new Error("Checkout HEAD does not match trusted base");
  const objects = checkoutGit(["rev-parse", "--path-format=absolute", "--git-path", "objects"]).toString().trim();
  const paths = transportPaths(path.resolve(artifactDir), repository, branch);
  const capture = createTransportIntegrity();
  const scratch = createScratch(path.join(os.tmpdir(), "gh-aw-tested-candidate-"));
  try {
    capture.captureOptional(paths.patch);
    capture.captureOptional(paths.bundle);
    const patch = capture.read(paths.patch);
    const bundle = capture.read(paths.bundle);
    const { commit, pack } = parseBundle(bundle, base, branch);
    const patchHeader = patch.subarray(0, 65536).toString("utf8");
    if (!patchHeader.startsWith(`From ${commit} Mon Sep 17 00:00:00 2001\n`) || extractPatchBaseCommit(patchHeader) !== base) throw new Error("Companion patch identity does not match candidate");

    gitRunner(scratch)(["init", "--bare", "--template=", "."]);
    const git = gitRunner(scratch, { GIT_OBJECT_DIRECTORY: objects });
    const imported = /^pack\t([a-f0-9]{40})\n$/.exec(git(["index-pack", "--stdin", "--strict", "--fix-thin", "--threads=1"], pack).toString());
    if (!imported) throw new Error("Could not identify imported candidate pack");
    // Do not accidentally validate an advertised tip found only in the local
    // checkout (which might already have unreferenced objects or other refs).
    const indexPath = path.join(objects, "pack", `pack-${imported[1]}.idx`);
    if (
      fs.statSync(indexPath).size > 8 * MiB ||
      !git(["show-index"], fs.readFileSync(indexPath))
        .toString()
        .split("\n")
        .some(line => line.split(" ")[1] === commit)
    )
      throw new Error("Advertised candidate commit is missing from bundle");
    if (git(["cat-file", "-t", commit]).toString().trim() !== "commit") throw new Error("Candidate must be a commit");
    const header = git(["cat-file", "commit", commit]).toString().split("\n\n", 1)[0].split("\n");
    const [treeLine] = header;
    const tree = treeLine.slice(5);
    const parents = header.filter(line => line.startsWith("parent "));
    if (!treeLine.startsWith("tree ") || !SHA.test(tree) || parents.length !== 1 || parents[0] !== `parent ${base}`) throw new Error("Expected exactly one candidate commit directly on the trusted base");
    validateDelta(git, base, tree, config, patch.length);
    const entries = treeInventory(git, tree);

    // Reconstruct only an index in the private bare repo. No checkout, hooks,
    // smudge/clean filters, git archive attributes or external diff drivers.
    git(["read-tree", base]);
    git(["apply", "--cached", "--binary", "--whitespace=nowarn", "-"], patch);
    if (git(["write-tree"]).toString().trim() !== tree) throw new Error("Companion patch does not produce the advertised candidate tree");
    const evidence = {
      repository,
      base_commit: base,
      branch,
      candidate_commit: commit,
      candidate_tree: tree,
      bundle_sha256: sha256(bundle),
      patch_sha256: sha256(patch),
      policy_sha256: jsonDigest(policy),
      run_id: String(runId),
      run_attempt: String(runAttempt),
    };
    if (filesDir !== undefined) exportTree(git, entries, filesDir, cwd);
    capture.assertUnchanged();
    return { evidence };
  } catch (cause) {
    if (cause && typeof cause === "object" && "syscall" in cause) throw new Error("Unable to inspect candidate transport or objects", { cause });
    throw cause;
  } finally {
    capture.dispose();
    removeScratch(scratch);
  }
}

module.exports = { prepareTestedCandidate, testedCandidateGit: gitRunner };
