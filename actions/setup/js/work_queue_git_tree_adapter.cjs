// @ts-check
"use strict";
const { SAFE_OUTPUT_E001 } = require("./error_codes.cjs");
// @safe-outputs-exempt SEC-005 — work_queue_claim_adapters.cjs:119 validates the fixed adapter repository; assertClaimAuthorized and the guarded effect client enforce per-Claim resource authority before Git writes.

const crypto = require("crypto");
const path = require("path");
const { canonical, closed, utf8Compare } = require("./work_queue_codec.cjs");
const {
  assertClaimAuthorized,
  currentClaimHandle,
  claimIdentity,
  assertClaimIdentity,
  claimArtifactPath,
  markClaimEffects,
  withClaimResourceEffects,
  createClaimEffectBatch,
  withClaimEffectBatch,
  discardClaimEffectBatch,
} = require("./work_queue_claim_scope.cjs");
const { wrapClaimEffectClient } = require("./work_queue_effect_client.cjs");
const { resolveRepositoryTarget } = require("./work_queue_effect_resource.cjs");
const { isStagedMode } = require("./safe_output_helpers.cjs");

const REVISION = /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/;

function validateGitTreeAdapter(adapter) {
  const config = adapter["git-tree"];
  const memoryPath = config?.["orphan-memory-path"];
  // Two mutually exclusive closed shapes (parentless memory vs trusted code); kept
  // hand-maintained because one Go struct's tags cannot express both shapes.
  if (memoryPath !== undefined) {
    closed(config, ["orphan-memory-path", "branch-prefix"], [], "parentless memory adapter");
    if (adapter.mode !== "script" || !validPath(memoryPath) || !memoryPath.endsWith(".json") || adapter["field-map"]?.files !== "files" || adapter.expected !== undefined)
      throw new Error("Parentless memory requires a fixed JSON path and memory script");
  } else {
    closed(config, ["base-revision", "branch-prefix"], ["pull-request", "base-branch"], "trusted code adapter");
    if (typeof config["base-revision"] !== "string" || !REVISION.test(config["base-revision"])) throw new Error(`${SAFE_OUTPUT_E001}: Trusted code adapter requires an immutable base revision`);
  }
  if (typeof config["branch-prefix"] !== "string" || !/^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/.test(config["branch-prefix"]) || config["branch-prefix"].length > 128)
    throw new Error(`${SAFE_OUTPUT_E001}: Trusted code adapter requires an immutable base revision and fixed branch namespace`);
  if (config["pull-request"] !== undefined && typeof config["pull-request"] !== "boolean") throw new Error("Trusted code adapter pull-request must be boolean");
  if (config["pull-request"] === true && (typeof config["base-branch"] !== "string" || !/^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*$/.test(config["base-branch"]) || config["base-branch"].length > 128))
    throw new Error("Trusted code adapter pull request requires a fixed base branch");
  const fields = new Set([...Object.keys(adapter["field-map"] || {}), ...Object.keys(adapter.expected || {})]);
  if (!fields.has("files") || [...fields].some(field => !["files", ...(config["pull-request"] ? ["title", "body"] : [])].includes(field)) || (config["pull-request"] && !fields.has("title")))
    throw new Error("Trusted code adapter requires complete declared file and pull request fields");
  return adapter;
}

function treeLeaves(data, sha) {
  if (!data || data.sha !== sha || data.truncated !== false || !Array.isArray(data.tree) || data.tree.length > 4096) throw new Error("Code delivery requires a complete immutable native tree");
  const leaves = new Map();
  const directories = new Set();
  for (const entry of data.tree) {
    if (!entry || typeof entry.path !== "string" || !validPath(entry.path) || !REVISION.test(entry.sha)) throw new Error("Code delivery has a malformed native tree entry");
    if (entry.type === "tree" && entry.mode === "040000") {
      if (directories.has(entry.path)) throw new Error("Code delivery has duplicate native directories");
      directories.add(entry.path);
    } else if ((entry.type === "blob" && ["100644", "100755", "120000"].includes(entry.mode)) || (entry.type === "commit" && entry.mode === "160000")) {
      if (leaves.has(entry.path)) throw new Error("Code delivery has duplicate native file paths");
      leaves.set(entry.path, { path: entry.path, mode: entry.mode, type: entry.type, sha: entry.sha });
    } else throw new Error("Code delivery has unsupported native tree entries");
  }
  const parents = new Set();
  for (const name of leaves.keys()) {
    const segments = name.split("/");
    for (let length = 1; length < segments.length; length++) parents.add(segments.slice(0, length).join("/"));
  }
  if (canonical([...parents].sort(utf8Compare)) !== canonical([...directories].sort(utf8Compare))) throw new Error("Code delivery tree contains incomplete or undeclared directories");
  return leaves;
}

function validPath(value) {
  return (
    typeof value === "string" &&
    value.length > 0 &&
    Buffer.byteLength(value) <= 1024 &&
    !/[\\\u0000-\u001f\u007f]/.test(value) &&
    value.split("/").every(segment => segment && segment !== "." && segment !== ".." && segment.toLowerCase() !== ".git")
  );
}

/** @returns {Array<{path: string, mode: string, type: string, sha: null, content?: never} | {path: string, mode: string, type: string, content: Buffer, sha?: never}>} */
function normalizeFiles(value, baseLeaves) {
  if (!Array.isArray(value) || value.length === 0 || value.length > 128) throw new Error("Trusted code adapter requires a bounded nonempty file declaration");
  let bytes = 0;
  const seen = new Set();
  const files = value.map(entry => {
    closed(entry, ["path"], ["content", "encoding", "mode", "delete"], "prepared code file");
    if (!validPath(entry.path) || seen.has(entry.path)) throw new Error("Prepared code has an invalid or duplicate file path");
    seen.add(entry.path);
    if (entry.delete === true) {
      if (entry.content !== undefined || entry.encoding !== undefined || entry.mode !== undefined || !baseLeaves.has(entry.path)) throw new Error("Prepared code deletion requires one existing exact base file");
      return { path: entry.path, mode: baseLeaves.get(entry.path).mode, type: baseLeaves.get(entry.path).type, sha: null };
    }
    if (entry.delete !== undefined || typeof entry.content !== "string" || !["100644", "100755"].includes(entry.mode || "100644") || ![undefined, "utf-8", "base64"].includes(entry.encoding))
      throw new Error("Prepared code requires declared regular file content, encoding and mode");
    const content = Buffer.from(entry.content, entry.encoding === "base64" ? "base64" : "utf8");
    if (entry.encoding === "base64" && content.toString("base64") !== entry.content) throw new Error("Prepared binary code requires exact canonical base64");
    bytes += content.length;
    if (bytes > 1024 * 1024) throw new Error("Prepared code content exceeds the Claim byte ceiling");
    return { path: entry.path, mode: entry.mode || "100644", type: "blob", content };
  });
  const expectedPaths = new Set(baseLeaves.keys());
  for (const file of files) file.sha === null ? expectedPaths.delete(file.path) : expectedPaths.add(file.path);
  const directories = new Set();
  for (const name of expectedPaths) {
    const segments = name.split("/");
    for (let length = 1; length < segments.length; length++) {
      const parent = segments.slice(0, length).join("/");
      if (expectedPaths.has(parent)) throw new Error("Prepared code conflicts with an existing file or directory");
      directories.add(parent);
    }
  }
  if (expectedPaths.size + directories.size > 4096) throw new Error("Prepared code cannot exceed the complete native tree readback bound");
  return files;
}

function blobIdentity(content, revision) {
  const bytes = Buffer.from(content);
  return crypto
    .createHash(revision.length === 64 ? "sha256" : "sha1")
    .update(`blob ${bytes.length}\0`)
    .update(bytes)
    .digest("hex");
}

function nativeId(value) {
  const id = typeof value === "number" && Number.isSafeInteger(value) ? String(value) : value;
  if (typeof id !== "string" || !/^[1-9][0-9]{0,255}$/.test(id)) throw new Error("Code delivery has an invalid native resource identity");
  return id;
}

async function readBase(git, owner, repo, revision) {
  if (revision === undefined) return { leaves: new Map(), parents: [], tree: {} };
  const { data: base } = await git.getCommit({ owner, repo, commit_sha: revision });
  if (base?.sha !== revision || !REVISION.test(base.tree?.sha)) throw new Error("Code adapter base commit does not match its trusted immutable revision");
  const { data: original } = await git.getTree({ owner, repo, tree_sha: base.tree.sha, recursive: "1" });
  return { leaves: treeLeaves(original, base.tree.sha), parents: [base.sha], tree: { base_tree: base.tree.sha } };
}

async function publishMemoryRoot(git, target, treeSha, entry) {
  const { owner, repo, ref, sha } = target;
  const { data: commit } = await git.getCommit({ owner, repo, commit_sha: sha });
  if (commit?.sha !== sha || commit.tree?.sha !== treeSha || !Array.isArray(commit.parents) || commit.parents.length !== 0) throw new Error("Memory snapshot is not the expected root commit");
  const { data: tree } = await git.getTree({ owner, repo, tree_sha: treeSha, recursive: "1" });
  const leaves = treeLeaves(tree, treeSha);
  if (leaves.size !== 1 || !leaves.has(entry.path) || canonical(leaves.get(entry.path)) !== canonical(entry)) throw new Error("Memory snapshot tree differs from the prepared file");

  // A successful createRef response alone must not become a verified Claim effect.
  const batch = createClaimEffectBatch();
  try {
    const created = await withClaimEffectBatch(batch, () => git.createRef(target));
    const { data: actual } = await git.getRef({ owner, repo, ref: ref.slice(5) });
    if (created.data?.object?.sha !== sha || actual?.ref !== ref || actual.object?.type !== "commit" || actual.object.sha !== sha) throw new Error("Memory snapshot ref differs from the verified root commit");
    return created;
  } catch (error) {
    discardClaimEffectBatch(batch);
    throw error;
  }
}

function createGitTreeEffectHandler(adapter, suppliedClient) {
  adapter = validateGitTreeAdapter(structuredClone(adapter));
  const identity = claimIdentity(currentClaimHandle());
  const github = wrapClaimEffectClient(suppliedClient, { claim_handle: identity.claim_handle });
  const config = adapter["git-tree"];
  const repository = adapter["target-repo"];
  const [owner, repo] = repository.split("/");
  const branch = `${config["branch-prefix"]}/claims/${path.basename(claimArtifactPath("", identity.claim_handle))}`;
  const stagedMode = isStagedMode();
  let attempted = false;
  return async message => {
    assertClaimIdentity(identity);
    await assertClaimAuthorized(message, { requireCompletion: !stagedMode });
    if (stagedMode) return { success: true, staged: true, claim_handle: identity.claim_handle };
    if (attempted) throw new Error("Code adapter allows only one immutable delivery per Claim");
    const base = await readBase(github.rest.git, owner, repo, config["base-revision"]);
    const files = normalizeFiles(message.files, base.leaves);
    const memoryPath = config["orphan-memory-path"];
    if (memoryPath && (files.length !== 1 || files[0].path !== memoryPath || files[0].mode !== "100644")) throw new Error("Memory snapshot requires only the configured file");
    if (config["pull-request"] && (typeof message.title !== "string" || !message.title || message.title.length > 256 || (message.body !== undefined && (typeof message.body !== "string" || Buffer.byteLength(message.body) > 65536))))
      throw new Error("Prepared code pull request requires bounded declared title and body");
    const authorityResources = await Promise.all(files.map(file => resolveRepositoryTarget(github, { repository, path: file.path, ref: `refs/heads/${branch}` })));
    try {
      await github.rest.git.getRef({ owner, repo, ref: `heads/${branch}` });
      throw new Error("Code adapter cannot overwrite an existing Claim branch");
    } catch (error) {
      if (error.status !== 404) throw error;
    }
    return withClaimResourceEffects(authorityResources, ["rest.git.createBlob", "rest.git.createTree", "rest.git.createCommit", "rest.git.createRef", ...(config["pull-request"] ? ["rest.pulls.create"] : [])], async () => {
      attempted = true;
      const tree = [];
      for (const file of files) {
        if (file.sha === null) {
          tree.push(file);
          continue;
        }
        const response = await github.rest.git.createBlob({ owner, repo, encoding: "base64", content: Buffer.from(file.content).toString("base64") });
        if (!REVISION.test(response.data?.sha)) throw new Error("Native code blob has no immutable identity");
        const sha = blobIdentity(file.content, config["base-revision"] ?? response.data.sha);
        if (response.data?.sha !== sha) throw new Error("Native code blob differs from its exact prepared content");
        tree.push({ path: file.path, mode: file.mode, type: "blob", sha });
      }
      const createdTree = await github.rest.git.createTree({ owner, repo, ...base.tree, tree });
      if (!REVISION.test(createdTree.data?.sha)) throw new Error("Native code tree has no immutable identity");
      const commitMessage = `Apply work ${identity.work_id} for Claim ${identity.claim_id}`;
      const commit = await github.rest.git.createCommit({ owner, repo, tree: createdTree.data.sha, parents: base.parents, message: commitMessage });
      if (!REVISION.test(commit.data?.sha)) throw new Error("Native code commit has no immutable identity");
      const target = { owner, repo, ref: `refs/heads/${branch}`, sha: commit.data.sha };
      const created = memoryPath ? await publishMemoryRoot(github.rest.git, target, createdTree.data.sha, tree[0]) : await github.rest.git.createRef(target);
      // Keep only verified, branch-only snapshot receipts for maintenance. Never mark PR heads.
      if (!config["pull-request"] && (memoryPath || (created?.data?.ref === target.ref && created.data.object?.type === "commit" && created.data.object.sha === target.sha))) {
        markClaimEffects("git_ref", { claim_ref: target.ref, claim_ref_prefix: config["branch-prefix"] }, effect => effect.repository === repository && effect.expected?.ref === target.ref && effect.id === target.sha);
      }
      let pull;
      if (config["pull-request"]) {
        const { data } = await github.rest.pulls.create({ owner, repo, head: branch, base: config["base-branch"], title: message.title, body: message.body || "" });
        if (!data || !Number.isSafeInteger(data.number) || data.number < 1) throw new Error("Native code pull request has no exact resource number");
        pull = { id: nativeId(data.id), number: data.number };
      }
      return { success: true, repo: repository, branch, commit: commit.data.sha, ...(pull ? { number: pull.number, id: pull.id } : {}) };
    });
  };
}

module.exports = { validateGitTreeAdapter, createGitTreeEffectHandler };
