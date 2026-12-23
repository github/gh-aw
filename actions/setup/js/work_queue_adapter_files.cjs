// @ts-check
"use strict";
// @safe-outputs-exempt SEC-005 — target-repo is the trusted compiled adapter repository (or the workflow repository), never agent-supplied; every effect passes x.assertAuthorized (per-Claim profile allowlist) before it runs.

// Claim adapters that deliver files: git_tree (code and parentless memory
// snapshots), upload_asset, sarif and code_coverage.

const fs = require("node:fs");
const path = require("node:path");
const { createHash } = require("node:crypto");
const { gzipSync } = require("node:zlib");
const { plainError, queueError } = require("./work_queue_codec.cjs");
const { closed, has, safeInteger } = require("./work_queue_validate.cjs");
const { ENUMS, LIMITS, PATTERNS } = require("./work_queue_runtime_schema.cjs");
const { readBounded, rest, httpStatus } = require("./work_queue_runtime.cjs");
const { normalizeBranchName } = require("./normalize_branch_name.cjs");

/** @typedef {Record<string, any>} Obj */
/** @typedef {{path: string, mode: string, type: string, sha: unknown}} TreeLeaf */
/** @typedef {{path: string, mode: string, kind: string, content?: Buffer, deleted: boolean}} PreparedFile */

const adapters = () => require("./work_queue_adapters.cjs");
const claim = () => require("./work_queue_claim.cjs");
const effects = () => require("./work_queue_effects.cjs");

/** @param {string} repository */
const split = repository => {
  const slash = repository.indexOf("/");
  return slash < 0 ? [repository, ""] : [repository.slice(0, slash), repository.slice(slash + 1)];
};

/** @param {any} x @param {string[]} target @param {string} ref */
const readRef = (x, [owner, repo], ref) => rest(x.client, "GET", `/repos/${owner}/${repo}/git/ref/${encodeURIComponent(ref)}`);

/**
 * A segment a checkout can resolve to .git: any case, with Unicode format
 * characters (ignored by HFS+, as git's protectHFS check knows), with trailing
 * dots or spaces or an NTFS stream suffix (both dropped by Windows), or the
 * 8.3 short name git~1, as git's protectNTFS check rejects.
 * @param {string} segment
 */
function isDotGit(segment) {
  const name = segment
    .replace(/\p{Cf}/gu, "")
    .replace(/:.*$/, "")
    .replace(/[. ]+$/, "")
    .toLowerCase();
  return name === ".git" || name === "git~1";
}

/** A clean repository-relative path without a .git component. @param {unknown} value */
function validGitPath(value) {
  return (
    typeof value === "string" &&
    value !== "" &&
    Buffer.byteLength(value) <= LIMITS.gitTreePathBytes &&
    !PATTERNS.forbiddenPath.test(value) &&
    !value.split("/").some(segment => segment === "" || segment === "." || segment === ".." || isDotGit(segment))
  );
}

/** Checks a git_tree adapter: a parentless memory snapshot or trusted code on an immutable base revision. @param {Obj} adapter */
function validateGitTreeAdapter(adapter) {
  const config = adapter["git-tree"];
  const record = config && typeof config === "object" && !Array.isArray(config) ? config : {};
  if (has(record, "orphan-memory-path")) {
    closed(config, ["orphan-memory-path", "branch-prefix"], null, "parentless memory adapter", "ledger_invalid");
    const memoryPath = record["orphan-memory-path"];
    if (adapter.mode !== "script" || !validGitPath(memoryPath) || !memoryPath.endsWith(".json") || adapter["field-map"]?.files !== "files" || has(adapter, "expected"))
      throw plainError("Parentless memory requires a fixed JSON path and memory script");
  } else {
    closed(config, ["base-revision", "branch-prefix"], ["pull-request", "base-branch"], "trusted code adapter", "ledger_invalid");
    if (typeof record["base-revision"] !== "string" || !PATTERNS.gitRevision.test(record["base-revision"])) throw plainError("E001: Trusted code adapter requires an immutable base revision");
  }
  const branchName = /** @param {unknown} value */ value => typeof value === "string" && PATTERNS.gitBranch.test(value) && Buffer.byteLength(value) <= LIMITS.gitTreeBranchBytes;
  if (!branchName(record["branch-prefix"])) throw plainError("E001: Trusted code adapter requires an immutable base revision and fixed branch namespace");
  const pull = record["pull-request"];
  if (has(record, "pull-request") && typeof pull !== "boolean") throw plainError("Trusted code adapter pull-request must be boolean");
  if (pull === true && !branchName(record["base-branch"])) throw plainError("Trusted code adapter pull request requires a fixed base branch");
  const allowed = pull === true ? ["files", "title", "body"] : ["files"];
  const declared = adapters().adapterDeclarations(adapter);
  if (!declared.includes("files") || declared.some(field => !allowed.includes(field)) || (pull === true && !declared.includes("title"))) throw plainError("Trusted code adapter requires complete declared file and pull request fields");
}

/** Validates a complete recursive tree and returns its leaves by path. @param {Obj | null | undefined} data @param {string} sha @returns {Map<string, TreeLeaf>} */
function gitTreeLeaves(data, sha) {
  const entries = data?.tree;
  if (!data || data.sha !== sha || data.truncated !== false || !Array.isArray(entries) || entries.length > LIMITS.gitTreeListEntries) throw plainError("Code delivery requires a complete immutable native tree");
  /** @type {Map<string, TreeLeaf>} */
  const leaves = new Map();
  /** @type {string[]} */
  const directories = [];
  for (const entry of entries) {
    const entrySHA = typeof entry?.sha === "string" ? entry.sha : "";
    if (!entry || typeof entry !== "object" || !validGitPath(entry.path) || !PATTERNS.gitRevision.test(entrySHA)) throw plainError("Code delivery has a malformed native tree entry");
    const { path: name, type: kind, mode } = entry;
    if (kind === "tree" && mode === "040000") {
      if (directories.includes(name)) throw plainError("Code delivery has duplicate native directories");
      directories.push(name);
    } else if ((kind === "blob" && ["100644", "100755", "120000"].includes(mode)) || (kind === "commit" && mode === "160000")) {
      if (leaves.has(name)) throw plainError("Code delivery has duplicate native file paths");
      leaves.set(name, { path: name, mode, type: kind, sha: entrySHA });
    } else {
      throw plainError("Code delivery has unsupported native tree entries");
    }
  }
  const parents = [...parentDirectories(leaves.keys())].sort();
  directories.sort();
  if (parents.length !== directories.length || parents.some((parent, index) => parent !== directories[index])) throw plainError("Code delivery tree contains incomplete or undeclared directories");
  return leaves;
}

/** The proper ancestor directories of paths. @param {Iterable<string>} paths @returns {Set<string>} */
function parentDirectories(paths) {
  const parents = new Set();
  for (const name of paths) {
    const segments = name.split("/");
    for (let length = 1; length < segments.length; length++) {
      parents.add(segments.slice(0, length).join("/"));
    }
  }
  return parents;
}

/** Validates a prepared file declaration against the base tree. @param {unknown} value @param {Map<string, TreeLeaf>} base @returns {PreparedFile[]} */
function normalizeGitFiles(value, base) {
  if (!Array.isArray(value) || value.length === 0 || value.length > LIMITS.gitTreeFiles) throw plainError("Trusted code adapter requires a bounded nonempty file declaration");
  let total = 0;
  /** @type {PreparedFile[]} */
  const files = [];
  for (const item of value) {
    const entry = closed(item, ["path"], ["content", "encoding", "mode", "delete"], "prepared code file", "ledger_invalid");
    if (!validGitPath(entry.path) || files.some(file => file.path === entry.path)) throw plainError("Prepared code has an invalid or duplicate file path");
    if (entry.delete === true) {
      const leaf = base.get(entry.path);
      if (has(entry, "content") || has(entry, "encoding") || has(entry, "mode") || !leaf) throw plainError("Prepared code deletion requires one existing exact base file");
      files.push({ path: entry.path, mode: leaf.mode, kind: leaf.type, deleted: true });
      continue;
    }
    const mode = entry.mode ?? "100644";
    const encoding = entry.encoding;
    if (has(entry, "delete") || typeof entry.content !== "string" || (mode !== "100644" && mode !== "100755") || (has(entry, "encoding") && encoding !== "utf-8" && encoding !== "base64"))
      throw plainError("Prepared code requires declared regular file content, encoding and mode");
    let content = Buffer.from(entry.content, "utf8");
    if (encoding === "base64") {
      content = Buffer.from(entry.content, "base64");
      if (content.toString("base64") !== entry.content) throw plainError("Prepared binary code requires exact canonical base64");
    }
    total += content.length;
    if (total > LIMITS.gitTreeFileBytes) throw plainError("Prepared code content exceeds the Claim byte ceiling");
    files.push({ path: entry.path, mode, kind: "blob", content, deleted: false });
  }
  const expected = new Set(base.keys());
  for (const file of files) {
    file.deleted ? expected.delete(file.path) : expected.add(file.path);
  }
  const directories = parentDirectories(expected);
  if ([...directories].some(directory => expected.has(directory))) throw plainError("Prepared code conflicts with an existing file or directory");
  if (expected.size + directories.size > LIMITS.gitTreeListEntries) throw plainError("Prepared code cannot exceed the complete native tree readback bound");
  return files;
}

/** The Git object ID of a blob in a repository of revision's hash. @param {Buffer} content @param {string} revision */
function gitBlobIdentity(content, revision) {
  return createHash(revision.length === 64 ? "sha256" : "sha1")
    .update(`blob ${content.length}\0`)
    .update(content)
    .digest("hex");
}

/** The immutable revision of a Git Data response, or "". @param {Obj | null | undefined} data */
const gitShaOf = data => (typeof data?.sha === "string" && PATTERNS.gitRevision.test(data.sha) ? data.sha : "");

/** @param {TreeLeaf | undefined} a @param {TreeLeaf} b */
const sameLeaf = (a, b) => !!a && a.path === b.path && a.mode === b.mode && a.type === b.type && a.sha === b.sha;

/** Confirms sha is a parentless commit whose complete tree holds only entry. @param {any} x @param {string[]} target @param {string} sha @param {string} expectedTree @param {TreeLeaf} entry */
async function verifyMemoryRoot(x, [owner, repo], sha, expectedTree, entry) {
  const read = (/** @type {string} */ path) => {
    const get = () => rest(x.client, "GET", `/repos/${owner}/${repo}/git/${path}`);
    return expectedTree ? effects().withGitVisibility(get, undefined, effects().gitVisibilityLogger(x)) : get();
  };
  const commit = await read(`commits/${sha}`);
  const treeSHA = typeof commit?.tree?.sha === "string" ? commit.tree.sha : "";
  if (commit?.sha !== sha || !PATTERNS.gitRevision.test(treeSHA) || (expectedTree !== "" && treeSHA !== expectedTree) || !Array.isArray(commit.parents) || commit.parents.length !== 0)
    throw plainError("Memory snapshot is not the expected root commit");
  const leaves = gitTreeLeaves(await read(`trees/${treeSHA}?recursive=1`), treeSHA);
  if (leaves.size !== 1 || !sameLeaf(leaves.get(entry.path), entry)) throw plainError("Memory snapshot tree differs from the prepared file");
}

/** Whether a ref readback names commit sha (any commit when sha is ""). @param {Obj} data @param {string} ref @param {string} sha */
const refIsCommit = (data, ref, sha) => data?.ref === ref && data?.object?.type === "commit" && (sha === "" ? gitShaOf(data.object) !== "" : data.object.sha === sha);

const REF_DIFFERS = "Memory snapshot ref differs from the verified root commit";

/** Accepts only an existing Claim ref that points to the exact prepared snapshot. @param {any} x @param {string[]} target @param {string} ref @param {string} file @param {Buffer} content */
async function recoverMemoryRoot(x, target, ref, file, content) {
  const actual = await readRef(x, target, ref.slice("refs/".length));
  if (!refIsCommit(actual, ref, "")) throw plainError(REF_DIFFERS);
  const sha = actual.object.sha;
  await verifyMemoryRoot(x, target, sha, "", { path: file, mode: "100644", type: "blob", sha: gitBlobIdentity(content, sha) });
  if (!refIsCommit(await readRef(x, target, ref.slice("refs/".length)), ref, sha)) throw plainError(REF_DIFFERS);
  return sha;
}

/** Delivers prepared files as one immutable Claim branch (and, when configured, its pull request). @param {any} x claim execution @param {{adapter: unknown, message: Obj}} effect @param {boolean} staged */
async function executeGitTreeAdapter(x, effect, staged) {
  const adapter = cloneAdapter(effect.adapter);
  validateGitTreeAdapter(adapter);
  const { message } = effect;
  const config = adapter["git-tree"];
  const repository = adapter["target-repo"];
  const target = split(repository);
  const [owner, repo] = target;
  const branch = `${config["branch-prefix"]}/claims/${claim().claimNamespace(x.identity)}`;
  await x.assertAuthorized(message, !staged);
  if (staged) return adapters().adapterStagedResult(x.identity.claim_handle);
  const revision = config["base-revision"] ?? "";
  /** @type {Map<string, TreeLeaf>} */
  let leaves = new Map();
  /** @type {Obj} */
  let baseTree = {};
  if (revision !== "") {
    const base = await rest(x.client, "GET", `/repos/${owner}/${repo}/git/commits/${revision}`);
    const treeSHA = typeof base?.tree?.sha === "string" ? base.tree.sha : "";
    if (base?.sha !== revision || !PATTERNS.gitRevision.test(treeSHA)) throw plainError("Code adapter base commit does not match its trusted immutable revision");
    leaves = gitTreeLeaves(await rest(x.client, "GET", `/repos/${owner}/${repo}/git/trees/${treeSHA}?recursive=1`), treeSHA);
    baseTree = { base_tree: treeSHA };
  }
  const files = normalizeGitFiles(message.files, leaves);
  const memoryPath = config["orphan-memory-path"] ?? "";
  if (memoryPath !== "" && (files.length !== 1 || files[0].path !== memoryPath || files[0].mode !== "100644")) throw plainError("Memory snapshot requires only the configured file");
  const pull = config["pull-request"] === true;
  if (pull) {
    const { title, body } = message;
    if (typeof title !== "string" || title === "" || title.length > LIMITS.gitTreeTitleLength || (has(message, "body") && (typeof body !== "string" || Buffer.byteLength(body) > LIMITS.gitTreeBodyBytes)))
      throw plainError("Prepared code pull request requires bounded declared title and body");
  }
  const ref = `refs/heads/${branch}`;
  const authority = [];
  for (const file of files) {
    authority.push(await effects().resolveRepositoryTarget(x.runtime.env, x.client, { repository, path: file.path, ref }));
  }
  const operations = [...ENUMS.GitTreeWriteOperation, ...(pull ? ["rest.pulls.create"] : [])];
  const call = (/** @type {string} */ name, /** @type {Obj} */ parameters, /** @type {string | undefined} */ verifiedBlob = undefined) =>
    effects().restCall(x, ["rest", "git", name], "POST", `/repos/{owner}/{repo}/git/${name.toLowerCase().slice(6)}s`, { owner, repo, ...parameters }, verifiedBlob);
  const markRef = (/** @type {string} */ commitSHA) =>
    x.mark("git_ref", { claim_ref: ref, claim_ref_prefix: config["branch-prefix"] }, (/** @type {Obj} */ recorded) => recorded.repository === repository && recorded.expected?.ref === ref && recorded.id === commitSHA);
  /** @type {Obj} */
  let result = {};
  await x.withResourceEffects(authority, operations, async () => {
    let existing = true;
    try {
      await readRef(x, target, `heads/${branch}`);
    } catch (error) {
      if (httpStatus(error) !== 404) throw error;
      existing = false;
    }
    if (existing) {
      if (memoryPath === "") throw plainError("Code adapter cannot overwrite an existing Claim branch");
      const commitSHA = await recoverMemoryRoot(x, target, ref, memoryPath, files[0].content ?? Buffer.alloc(0));
      x.record({ repository, number: null, kind: "git_ref", expected: { ref, sha: commitSHA }, outcome: "succeeded", id: commitSHA });
      markRef(commitSHA);
      result = { success: true, repo: repository, branch, commit: commitSHA };
      return;
    }
    const tree = [];
    for (const file of files) {
      if (file.deleted) {
        tree.push({ path: file.path, mode: file.mode, type: file.kind, sha: null });
        continue;
      }
      const content = file.content ?? Buffer.alloc(0);
      const blob = await call("createBlob", { encoding: "base64", content: content.toString("base64") });
      if (gitShaOf(blob) === "") throw plainError("Native code blob has no immutable identity");
      const sha = gitBlobIdentity(content, revision || gitShaOf(blob));
      if (blob?.sha !== sha) throw plainError("Native code blob differs from its exact prepared content");
      tree.push({ path: file.path, mode: file.mode, type: "blob", sha });
    }
    const treeSHA = gitShaOf(await call("createTree", { tree, ...baseTree }, memoryPath ? (tree[0].sha ?? undefined) : undefined));
    if (treeSHA === "") throw plainError("Native code tree has no immutable identity");
    const commitSHA = gitShaOf(await call("createCommit", { tree: treeSHA, parents: revision ? [revision] : [], message: `Apply work ${x.identity.work_id} for Claim ${x.identity.claim_id}` }));
    if (commitSHA === "") throw plainError("Native code commit has no immutable identity");
    let created;
    if (memoryPath !== "") {
      await verifyMemoryRoot(x, target, commitSHA, treeSHA, /** @type {TreeLeaf} */ tree[0]);
      created = await call("createRef", { ref, sha: commitSHA });
      if (!created || !refIsCommit(created, ref, commitSHA)) throw plainError(REF_DIFFERS);
      const actual = await effects().withGitVisibility(() => readRef(x, target, ref.slice("refs/".length)), undefined, effects().gitVisibilityLogger(x));
      if (!refIsCommit(actual, ref, commitSHA)) throw plainError(REF_DIFFERS);
    } else {
      created = await call("createRef", { ref, sha: commitSHA });
    }
    // A branch that backs a pull request is not marked as a collectable Claim
    // ref. If pulls.create fails after createRef, the branch stays; a retry
    // fails closed on the existing-branch guard above.
    if (!pull && (memoryPath !== "" || refIsCommit(created, ref, commitSHA))) {
      markRef(commitSHA);
    }
    result = { success: true, repo: repository, branch, commit: commitSHA };
    if (pull) {
      const data = await effects().restCall(x, ["rest", "pulls", "create"], "POST", "/repos/{owner}/{repo}/pulls", {
        owner,
        repo,
        head: branch,
        base: config["base-branch"],
        title: message.title,
        body: typeof message.body === "string" ? message.body : "",
      });
      const number = safeInteger(data?.number);
      if (number === null || number < 1) throw plainError("Native code pull request has no exact resource number");
      let id;
      try {
        id = effects().nativeDecimalIdentity(data?.id);
      } catch {
        throw plainError("Code delivery has an invalid native resource identity");
      }
      result.number = number;
      result.id = id;
    }
  });
  return result;
}

/** A private copy of an adapter object. @param {unknown} value @returns {Obj} */
function cloneAdapter(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw queueError("request_invalid", "Claim adapter must be an object");
  return structuredClone(value);
}

/** The last ".ext" of the base name (not a leading dot). @param {string} file */
function pathExtension(file) {
  const base = file.slice(file.lastIndexOf("/") + 1);
  const index = base.lastIndexOf(".");
  return index <= 0 || (base.replace(/^\.+|\.+$/g, "") === "" && index === base.length - 1 && base.length <= 2) ? "" : base.slice(index);
}

/** The trusted repository of a config-driven effect: target-repo or the workflow repository. @param {any} x @param {Obj} config @param {string} what */
function effectRepository(x, config, what) {
  const repository = adapters().configString(config, "target-repo") || (x.runtime.env.GITHUB_REPOSITORY ?? "");
  if (!PATTERNS.adapterRepository.test(repository)) throw plainError(`${what} requires its trusted repository destination`);
  return repository;
}

/** Publishes one staged asset on the Claim's asset branch. @param {any} x @param {{config: Obj, message: Obj}} effect @param {boolean} staged */
async function executeUploadAsset(x, effect, staged) {
  const { configString, configNumber, configStrings, authorizeEffect } = adapters();
  const { config } = effect;
  const env = x.runtime.env;
  const handle = x.identity.claim_handle;
  const repository = effectRepository(x, config, "Queue asset");
  const target = split(repository);
  const [owner, repo] = target;
  const namespace = claim().claimNamespace(x.identity);
  const branch = `${normalizeBranchName(configString(config, "branch") || `assets/${env.GH_AW_WORKFLOW_ID || "work-queue"}`)}-claims/${namespace}`;
  const allowed = configStrings(config, "allowed-exts", [".png", ".jpg", ".jpeg"]);
  const maximumKB = configNumber(config, "max-size", 10240);
  const limit = configNumber(config, "max", 10);
  const root = claim().claimArtifactPath(configString(config, "assets-dir") || "/tmp/gh-aw/safeoutputs/assets", handle, x.assignment);
  const { message, preview } = await authorizeEffect(x, effect.message, repository, "Queue asset explicit repository conflicts with its trusted adapter", staged);
  if (preview) return preview;
  if (limit === null || limit < 1 || x.effectOrdinal() > limit) throw plainError("Queue asset output exceeds its trusted per-Claim maximum");
  const source = typeof message.path === "string" ? message.path : "";
  if (source === "") throw plainError("Queue asset requires its original staged source path");
  const extension = pathExtension(source).toLowerCase();
  if (!allowed.includes(extension)) throw plainError("Queue asset extension is outside the trusted adapter policy");
  const filename = path.join(root, createHash("sha256").update(source).digest("hex") + extension);
  claim().assertClaimArtifactFile(filename, root, handle, x.assignment);
  if (maximumKB === null || maximumKB < 0) throw queueError("ERR_VALIDATION", "Invalid asset maximum size");
  if (fs.lstatSync(filename).isSymbolicLink()) throw queueError("ERR_VALIDATION", "Asset symlinks are not allowed");
  const content = readBounded(filename, {
    limit: maximumKB * 1024,
    isolated: true,
    code: reason => queueError("ERR_VALIDATION", reason === "size" ? `Asset exceeds maximum allowed size ${maximumKB} KB` : "Asset must be an isolated regular file"),
  });
  const digest = createHash("sha256").update(content).digest("hex");
  if (has(message, "sha") && message.sha !== digest) throw plainError("Queue asset staged content differs from its declared digest");
  const assetPath = `claims/${namespace}/${digest}${extension}`;
  const authority = await effects().resolveRepositoryTarget(env, x.client, { repository, ref: `refs/heads/${branch}`, path: assetPath });
  let head = "";
  try {
    const data = await readRef(x, target, `heads/${branch}`);
    head = typeof data?.object?.sha === "string" ? data.object.sha : "";
  } catch (error) {
    if (httpStatus(error) !== 404) throw error;
    if (!branch.startsWith("assets/")) throw plainError("Only the approved assets/ namespace can create a new asset branch");
  }
  let baseTree = "";
  if (head !== "") {
    const commit = await rest(x.client, "GET", `/repos/${owner}/${repo}/git/commits/${head}`);
    baseTree = typeof commit?.tree?.sha === "string" ? commit.tree.sha : "";
  }
  let commitSHA = "";
  const restCall = effects().restCall;
  const git = (/** @type {string} */ name, /** @type {string} */ method, /** @type {string} */ route, /** @type {Obj} */ parameters) => restCall(x, ["rest", "git", name], method, route, { owner, repo, ...parameters });
  await x.withResourceEffects([authority], ["rest.git.createBlob", "rest.git.createTree", "rest.git.createCommit", "rest.git.updateRef", "rest.git.createRef"], async () => {
    const blob = await git("createBlob", "POST", "/repos/{owner}/{repo}/git/blobs", { content: content.toString("base64"), encoding: "base64" });
    const tree = await git("createTree", "POST", "/repos/{owner}/{repo}/git/trees", { tree: [{ path: assetPath, mode: "100644", type: "blob", sha: blob?.sha }], ...(baseTree ? { base_tree: baseTree } : {}) });
    const commit = await git("createCommit", "POST", "/repos/{owner}/{repo}/git/commits", { message: `Publish Claim ${handle} asset ${digest}`, tree: tree?.sha, parents: head ? [head] : [] });
    commitSHA = typeof commit?.sha === "string" ? commit.sha : "";
    if (head !== "") {
      await git("updateRef", "PATCH", "/repos/{owner}/{repo}/git/refs/{ref}", { ref: `heads/${branch}`, sha: commit?.sha, force: false });
    } else {
      await git("createRef", "POST", "/repos/{owner}/{repo}/git/refs", { ref: `refs/heads/${branch}`, sha: commit?.sha });
    }
  });
  const server = env.GITHUB_SERVER_URL || "https://github.com";
  return { success: true, repo: repository, branch, path: assetPath, sha: digest, commit: commitSHA, url: `${server}/${repository}/blob/${branch}/${assetPath}?raw=true` };
}

/** Checks the trusted ref and revision of a report effect, authorizes it and enforces its per-Claim maximum; returns the authorized message, or the preview. @param {any} x @param {{config: Obj, message: Obj}} effect @param {boolean} staged @param {{repository: string, maximum: number | null, what: string, limit: string}} options */
async function openReport(x, effect, staged, { repository, maximum, what, limit }) {
  const ref = effect.config["target-ref"];
  const revision = x.runtime.env.GITHUB_SHA ?? "";
  if (typeof ref !== "string" || !PATTERNS.gitRevision.test(revision) || !PATTERNS.trustedRef.test(ref)) throw plainError(`${what} requires a trusted ref and immutable native revision`);
  const { message, preview } = await adapters().authorizeEffect(x, effect.message, repository, `${what} explicit repository conflicts with its trusted adapter`, staged);
  if (!preview && (maximum === null || maximum < 1 || x.effectOrdinal() > maximum)) throw plainError(limit);
  return { ref, revision, message, preview };
}

/** Requires ref to resolve to the worker revision. @param {any} x @param {string[]} target @param {string} ref @param {string} revision @param {string} what */
async function assertRefRevision(x, [owner, repo], ref, revision, what) {
  const resolved = await rest(x.client, "GET", `/repos/${owner}/${repo}/commits/${encodeURIComponent(ref)}`);
  if (resolved?.sha !== revision) throw plainError(`Trusted ${what} differs from the immutable worker revision`);
}

/** Uploads report gzip+base64-encoded with upload as the one native operation on the resolved authority of target, then reads its processing status. @param {any} x @param {Obj} resource @param {Buffer} report @param {string} operation @param {(encoded: string) => Promise<any>} upload */
async function uploadReport(x, resource, report, operation, upload) {
  const authority = await effects().resolveRepositoryTarget(x.runtime.env, x.client, resource);
  const encoded = gzipSync(report).toString("base64");
  /** @type {Obj} */
  let data = {};
  await x.withResourceEffects([authority], [operation], async () => {
    data = await upload(encoded);
  });
  return data;
}

/** A safe integer >= 1, else null. @param {unknown} value */
const positiveSafeInteger = value => {
  const number = safeInteger(value);
  return number !== null && number >= 1 ? number : null;
};

/** Uploads one code scanning finding as a Claim-namespaced SARIF. @param {any} x @param {{config: Obj, message: Obj}} effect @param {boolean} staged */
async function executeSARIF(x, effect, staged) {
  const { configString, configNumber } = adapters();
  const { config } = effect;
  const repository = effectRepository(x, config, "Queue code scanning");
  const target = split(repository);
  const [owner, repo] = target;
  const driver = configString(config, "driver") || "GitHub Agentic Workflows Security Scanner";
  const prefix = `gh-aw/claims/${claim().claimNamespace(x.identity)}`;
  const opened = await openReport(x, effect, staged, { repository, maximum: configNumber(config, "max", 128), what: "Queue code scanning", limit: "Queue code scanning exceeds the trusted per-Claim limit" });
  if (opened.preview) return opened.preview;
  const { ref, revision, message } = opened;
  const line = positiveSafeInteger(message.line);
  const column = has(message, "column") ? positiveSafeInteger(message.column) : 1;
  const { severity, message: text, file } = message;
  const relative = typeof file === "string" && file !== "" && file.length <= 256 && !file.startsWith("/") && !PATTERNS.forbiddenPath.test(file) && !file.split("/").some(part => part === "" || part === "." || part === "..");
  if (!relative || line === null || !ENUMS.SarifSeverity.includes(severity) || typeof text !== "string" || text === "" || text.length > LIMITS.sarifMessageLength || column === null)
    throw plainError("Queue code scanning finding is malformed");
  const resource = effects().canonicalResourceTarget(x.runtime.env, { repository, ref, path: file });
  await assertRefRevision(x, target, ref, revision, "code scanning ref");
  const suffix = (typeof message.ruleIdSuffix === "string" && message.ruleIdSuffix) || "security-finding";
  const finding = {
    ruleId: `${configString(config, "workflow_filename") || "workflow"}-${suffix}`,
    message: { text },
    level: severity === "info" ? "note" : severity,
    locations: [{ physicalLocation: { artifactLocation: { uri: file }, region: { startLine: line, startColumn: column } } }],
  };
  const run = { tool: { driver: { name: driver, version: "1.0.0" } }, automationDetails: { id: `${prefix}/${x.effectOrdinal()}` }, results: [finding] };
  const report = Buffer.from(JSON.stringify({ version: "2.1.0", $schema: "https://json.schemastore.org/sarif-2.1.0.json", runs: [run] }));
  const upload = await uploadReport(x, resource, report, "rest.codeScanning.uploadSarif", sarif =>
    effects().restCall(x, ["rest", "codeScanning", "uploadSarif"], "POST", "/repos/{owner}/{repo}/code-scanning/sarifs", { owner, repo, commit_sha: revision, ref, sarif, tool_name: driver, validate: true })
  );
  const id = typeof upload?.id === "string" ? upload.id : "";
  if (id === "") throw plainError("Queue code scanning has no exact service receipt");
  const status = await rest(x.client, "GET", `/repos/${owner}/${repo}/code-scanning/sarifs/${encodeURIComponent(id)}`);
  if (status?.processing_status === "pending") {
    x.mark("sarif", { status: "unverified" });
  } else if (status?.processing_status !== "complete" || (Array.isArray(status.errors) && status.errors.length > 0)) throw plainError(`Queue code scanning SARIF ${id} failed processing`);
  return { success: true, sarif_id: id, repo: repository, ref, commit_sha: revision };
}

/** Uploads one staged coverage report under the Claim's label. @param {any} x @param {{config: Obj, message: Obj}} effect @param {boolean} staged */
async function executeCoverage(x, effect, staged) {
  const { configString, configNumber } = adapters();
  const { config } = effect;
  const env = x.runtime.env;
  const handle = x.identity.claim_handle;
  const repository = env.GITHUB_REPOSITORY ?? "";
  if (!PATTERNS.adapterRepository.test(repository)) throw plainError("Queue coverage requires its trusted native repository");
  const target = split(repository);
  const [owner, repo] = target;
  const base = configString(config, "coverage-dir") || path.join(env.RUNNER_TEMP || "/tmp", "gh-aw", "safeoutputs", "upload-code-coverage");
  const root = claim().claimArtifactPath(base, handle, x.assignment);
  const opened = await openReport(x, effect, staged, { repository, maximum: configNumber(config, "max", 1), what: "Queue coverage", limit: "Queue coverage exceeds its trusted per-Claim maximum" });
  if (opened.preview) return opened.preview;
  const { ref, revision, message } = opened;
  const { file, language, label } = message;
  const text = /** @param {unknown} value */ value => typeof value === "string" && value !== "" && value.length <= 128;
  if (typeof file !== "string" || file === "" || path.basename(file) !== file || file === "." || file === ".." || Buffer.byteLength(file) > 256 || PATTERNS.forbiddenPath.test(file) || !text(language) || !text(label))
    throw plainError("Queue coverage requires declared isolated report metadata");
  const resource = effects().canonicalResourceTarget(env, { repository, ref, path: file });
  const filename = path.join(root, file);
  claim().assertClaimArtifactFile(filename, root, handle, x.assignment);
  const content = readBounded(filename, { limit: LIMITS.coverageReportBytes, isolated: true, code: "Queue coverage report is not a bounded isolated regular file" });
  await assertRefRevision(x, target, ref, revision, "coverage target");
  const digest = createHash("sha256").update(content).digest("hex");
  const claimLabel = `${label}/claim/${claim().claimNamespace(x.identity)}`;
  const data = await uploadReport(x, resource, content, "request:PUT /repos/{owner}/{repo}/code-coverage/report", coverage_report =>
    effects().restCall(x, ["request"], "PUT", "/repos/{owner}/{repo}/code-coverage/report", { owner, repo, commit_oid: revision, ref, language_name: language, label: claimLabel, coverage_report })
  );
  const id = typeof data?.id === "string" ? data.id : "";
  if (!PATTERNS.coverageReceipt.test(id)) throw plainError("Queue coverage has no exact service upload receipt");
  const status = await rest(x.client, "GET", `/repos/${owner}/${repo}/code-coverage/reports/${encodeURIComponent(id)}`);
  if (status?.processing_status === "pending" || status?.processing_status === "processing") {
    x.mark("code_coverage", { status: "unverified" });
  } else if (status?.processing_status !== "succeeded" || (Array.isArray(status.errors) && status.errors.length > 0)) throw plainError(`Queue coverage report ${id} failed processing`);
  return { success: true, report_id: id, repo: repository, ref, commit_sha: revision, sha256: digest };
}

module.exports = {
  validGitPath,
  validateGitTreeAdapter,
  gitTreeLeaves,
  normalizeGitFiles,
  gitBlobIdentity,
  cloneAdapter,
  pathExtension,
  executeGitTreeAdapter,
  executeUploadAsset,
  executeSARIF,
  executeCoverage,
};
