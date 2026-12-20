// @ts-check
"use strict";

// The ledger store of a queue branch over the GitHub Git Data REST API: the
// branch head is a ref, the ledger is the work-queue.jsonl blob of the head
// commit's tree, and a write creates blob, tree and commit and then moves the
// ref without force (the compare-and-swap of a publication).

const { FILE_NAME } = require("./work_queue_schema.cjs");
const { plainError, queueError } = require("./work_queue_codec.cjs");

/**
 * @typedef {{status: number, data: any}} GitHubResponse
 * @typedef {(method: string, path: string, body?: unknown) => Promise<GitHubResponse>} GitHubRequest
 */

const API_VERSION = "2022-11-28";
const REQUEST_TIMEOUT_MS = 30000;

/**
 * @param {number} status
 * @returns {boolean}
 */
function success(status) {
  return status >= 200 && status < 300;
}

/**
 * A plain error for an unexpected response; the publication loop re-reads.
 * @param {string} action
 * @param {GitHubResponse} response
 * @returns {Error}
 */
function httpFailure(action, response) {
  const error = plainError(`work queue: ${action} failed with HTTP ${response.status}`);
  return Object.assign(error, { status: response.status });
}

/**
 * The SHA of a created Git object.
 * @param {string} action
 * @param {GitHubResponse} response
 * @returns {string}
 */
function createdSha(action, response) {
  if (!success(response.status)) {
    throw httpFailure(action, response);
  }
  const sha = response.data && response.data.sha;
  if (typeof sha !== "string" || sha === "") {
    throw plainError(`work queue: ${action} returned no SHA`);
  }
  return sha;
}

/**
 * A ledger store over the Git Data API of owner/repo's branch.
 * @param {{request: GitHubRequest, owner: string, repo: string, branch: string}} options
 * @returns {import("./work_queue_store.cjs").LedgerStore}
 */
function createGitHubStore({ request, owner, repo, branch }) {
  const base = `/repos/${encodeURIComponent(owner)}/${encodeURIComponent(repo)}`;
  const branchPath = branch.split("/").map(encodeURIComponent).join("/");

  /**
   * The branch head, or "" when the branch is absent from a readable repository.
   * @returns {Promise<string>}
   */
  async function head() {
    const ref = await request("GET", `${base}/git/ref/heads/${branchPath}`);
    if (ref.status === 404) {
      const repository = await request("GET", base);
      if (repository.status === 200) {
        return "";
      }
      throw queueError("repository_unavailable", "cannot establish contents access before treating the queue as absent");
    }
    if (!success(ref.status)) {
      throw httpFailure("reading the queue branch", ref);
    }
    const sha = ref.data && ref.data.object && ref.data.object.sha;
    if (typeof sha !== "string" || sha === "") {
      throw plainError("work queue: the queue branch reference has no commit");
    }
    return sha;
  }

  /**
   * The ledger bytes and tree of a commit; an absent ledger file is empty.
   * @param {string} commitSha
   * @returns {Promise<{data: Buffer, tree: string}>}
   */
  async function read(commitSha) {
    const commit = await request("GET", `${base}/git/commits/${encodeURIComponent(commitSha)}`);
    if (!success(commit.status)) {
      throw httpFailure("reading the queue commit", commit);
    }
    const tree = commit.data && commit.data.tree && commit.data.tree.sha;
    if (typeof tree !== "string" || tree === "") {
      throw plainError("work queue: the queue commit has no tree");
    }
    const listing = await request("GET", `${base}/git/trees/${encodeURIComponent(tree)}`);
    if (!success(listing.status)) {
      throw httpFailure("reading the queue tree", listing);
    }
    const entries = Array.isArray(listing.data && listing.data.tree) ? listing.data.tree : [];
    const entry = entries.find(item => item && item.path === FILE_NAME && item.type === "blob");
    if (!entry) {
      return { data: Buffer.alloc(0), tree };
    }
    const blob = await request("GET", `${base}/git/blobs/${encodeURIComponent(entry.sha)}`);
    if (!success(blob.status)) {
      throw httpFailure("reading the queue ledger", blob);
    }
    const content = blob.data && blob.data.content;
    if (typeof content !== "string") {
      throw plainError("work queue: the queue ledger blob has no content");
    }
    const encoding = blob.data.encoding === "utf-8" ? "utf8" : "base64";
    return { data: Buffer.from(content, encoding), tree };
  }

  /**
   * Commits content as the whole ledger on parent ("" creates the branch) and
   * moves the branch leased at parent; publication_conflict when it moved.
   * @param {string} parent
   * @param {string} baseTree
   * @param {Buffer} content
   * @param {string} message
   * @returns {Promise<string>}
   */
  async function write(parent, baseTree, content, message) {
    const blob = createdSha("creating the ledger blob", await request("POST", `${base}/git/blobs`, { content: content.toString("base64"), encoding: "base64" }));
    /** @type {Record<string, unknown>} */
    const treeBody = { tree: [{ path: FILE_NAME, mode: "100644", type: "blob", sha: blob }] };
    if (baseTree) {
      treeBody.base_tree = baseTree;
    }
    const tree = createdSha("creating the ledger tree", await request("POST", `${base}/git/trees`, treeBody));
    const commit = createdSha("creating the ledger commit", await request("POST", `${base}/git/commits`, { message, tree, parents: parent ? [parent] : [] }));
    const ref = parent ? await request("PATCH", `${base}/git/refs/heads/${branchPath}`, { sha: commit, force: false }) : await request("POST", `${base}/git/refs`, { ref: `refs/heads/${branch}`, sha: commit });
    if (ref.status === 409 || ref.status === 422) {
      throw queueError("publication_conflict", "reference update failed: queue head changed");
    }
    if (!success(ref.status)) {
      throw httpFailure("moving the queue branch", ref);
    }
    return commit;
  }

  return { head, read, write };
}

/**
 * A GitHub REST request function over global fetch. It resolves for every HTTP
 * status and rejects only when no response arrived.
 * @param {{token: string, apiUrl?: string}} options
 * @returns {GitHubRequest}
 */
function fetchRequest({ token, apiUrl = "https://api.github.com" }) {
  const root = apiUrl.replace(/\/+$/, "");
  return async (method, path, body) => {
    /** @type {Record<string, string>} */
    const headers = {
      Authorization: `Bearer ${token}`,
      Accept: "application/vnd.github+json",
      "X-GitHub-Api-Version": API_VERSION,
      "User-Agent": "gh-aw-work-queue",
    };
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
    }
    let status;
    let text;
    try {
      const response = await fetch(`${root}${path}`, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
        signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
      });
      status = response.status;
      text = await response.text();
    } catch (error) {
      throw new Error(`work queue: ${method} ${path} got no response: ${error instanceof Error ? error.message : String(error)}`, { cause: error });
    }
    /** @type {any} */
    let data = null;
    if (text.trim() !== "") {
      try {
        data = JSON.parse(text);
      } catch {
        data = text;
      }
    }
    return { status, data };
  };
}

module.exports = { createGitHubStore, fetchRequest };
