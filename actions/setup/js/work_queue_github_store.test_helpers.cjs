// @ts-check
"use strict";

// In-memory GitHub REST fake of the Git Data routes a queue ledger store uses
// (refs, commits, trees, blobs) and of the Actions routes the work queue CLI
// uses (workflow dispatch, runs). Shared by work_queue_github_store.test.cjs
// and work_queue_cli.test.cjs.

const { createHash } = require("node:crypto");

/**
 * @typedef {{status: number, data: any}} FakeResponse
 * @typedef {{method: string, path: string, body?: any}} FakeCall
 */

/**
 * @param {{owner?: string, repo?: string, headSha?: string}} [options]
 */
function createGitHubFake({ owner = "octo", repo = "queue", headSha = "b".repeat(40) } = {}) {
  /** @type {Map<string, any>} */
  const objects = new Map();
  /** @type {Map<string, string>} */
  const refs = new Map();
  /** @type {Map<string, any>} */
  const runs = new Map();
  /** @type {FakeCall[]} */
  const calls = [];
  let serial = 0;
  const faults = {
    /** Ref updates that fail with 422 without moving the ref. */
    conflicts: 0,
    /** Ref updates that land but whose response is lost. */
    lostResponses: 0,
    /** Runs once before the next ref update (a concurrent writer). */
    /** @type {null | (() => Promise<void>)} */
    beforeRefUpdate: null,
    /** Whether the repository is readable. */
    repositoryReadable: true,
  };
  const base = `/repos/${owner}/${repo}`;

  /**
   * @param {string} type
   * @param {any} value
   * @returns {string}
   */
  function store(type, value) {
    serial++;
    const sha = createHash("sha1").update(`${type}-${serial}`).digest("hex");
    objects.set(sha, { type, ...value });
    return sha;
  }

  /**
   * @param {number} status
   * @param {any} [data]
   * @returns {FakeResponse}
   */
  const reply = (status, data = null) => ({ status, data });

  /**
   * @param {string} name
   * @param {string} sha
   * @returns {Promise<FakeResponse>}
   */
  async function updateRef(name, sha) {
    if (faults.beforeRefUpdate) {
      const hook = faults.beforeRefUpdate;
      faults.beforeRefUpdate = null;
      await hook();
    }
    if (faults.conflicts > 0) {
      faults.conflicts--;
      return reply(422, { message: "Update is not a fast forward" });
    }
    const current = refs.get(name);
    const commit = objects.get(sha);
    if (current !== undefined && !(commit && commit.parents.includes(current))) {
      return reply(422, { message: "Update is not a fast forward" });
    }
    refs.set(name, sha);
    if (faults.lostResponses > 0) {
      faults.lostResponses--;
      throw new Error("socket hang up");
    }
    return reply(200, { ref: `refs/${name}`, object: { sha, type: "commit" } });
  }

  /**
   * @param {string} method
   * @param {string} path
   * @param {any} [body]
   * @returns {Promise<FakeResponse>}
   */
  async function request(method, path, body) {
    calls.push({ method, path, body });
    if (method === "GET" && path === base) {
      return faults.repositoryReadable ? reply(200, { full_name: `${owner}/${repo}` }) : reply(404, { message: "Not Found" });
    }
    if (!path.startsWith(`${base}/`)) {
      return reply(404, { message: "Not Found" });
    }
    const route = path.slice(base.length + 1);
    let match;
    if (method === "GET" && (match = /^git\/ref\/(heads\/.+)$/.exec(route))) {
      const sha = refs.get(match[1]);
      return sha ? reply(200, { ref: `refs/${match[1]}`, object: { sha, type: "commit" } }) : reply(404, { message: "Not Found" });
    }
    if (method === "GET" && (match = /^git\/(commits|trees|blobs)\/([0-9a-f]+)$/.exec(route))) {
      const object = objects.get(match[2]);
      const type = { commits: "commit", trees: "tree", blobs: "blob" }[match[1]];
      if (!object || object.type !== type) {
        return reply(404, { message: "Not Found" });
      }
      if (type === "commit") {
        return reply(200, { sha: match[2], tree: { sha: object.tree }, parents: object.parents.map(/** @param {string} sha */ sha => ({ sha })), message: object.message });
      }
      if (type === "tree") {
        return reply(200, { sha: match[2], tree: object.entries, truncated: false });
      }
      return reply(200, { sha: match[2], content: object.content.toString("base64"), encoding: "base64", size: object.content.length });
    }
    if (method === "POST" && route === "git/blobs") {
      return reply(201, { sha: store("blob", { content: Buffer.from(body.content, body.encoding === "base64" ? "base64" : "utf8") }) });
    }
    if (method === "POST" && route === "git/trees") {
      const entries = body.base_tree ? [...objects.get(body.base_tree).entries] : [];
      for (const entry of body.tree) {
        const index = entries.findIndex(item => item.path === entry.path);
        if (index >= 0) {
          entries.splice(index, 1);
        }
        entries.push({ ...entry });
      }
      return reply(201, { sha: store("tree", { entries }) });
    }
    if (method === "POST" && route === "git/commits") {
      return reply(201, { sha: store("commit", { tree: body.tree, parents: body.parents, message: body.message }) });
    }
    if (method === "PATCH" && (match = /^git\/refs\/(heads\/.+)$/.exec(route))) {
      const name = match[1];
      if (!refs.has(name)) {
        return reply(422, { message: "Reference does not exist" });
      }
      return updateRef(name, body.sha);
    }
    if (method === "POST" && route === "git/refs") {
      const name = String(body.ref).replace(/^refs\//, "");
      if (refs.has(name)) {
        return reply(422, { message: "Reference already exists" });
      }
      if (faults.beforeRefUpdate) {
        const hook = faults.beforeRefUpdate;
        faults.beforeRefUpdate = null;
        await hook();
        if (refs.has(name)) {
          return reply(422, { message: "Reference already exists" });
        }
      }
      refs.set(name, body.sha);
      return reply(201, { ref: body.ref, object: { sha: body.sha, type: "commit" } });
    }
    if (method === "POST" && (match = /^actions\/workflows\/([^/]+)\/dispatches$/.exec(route))) {
      const id = 5000 + runs.size + 1;
      runs.set(String(id), {
        id,
        repository: { full_name: `${owner}/${repo}` },
        path: `.github/workflows/${match[1]}@${body.ref}`,
        event: "workflow_dispatch",
        head_sha: headSha,
        status: "queued",
        inputs: body.inputs,
      });
      return reply(200, { workflow_run_id: id, run_url: `https://api.github.com${base}/actions/runs/${id}` });
    }
    if (method === "GET" && (match = /^actions\/runs\/([0-9]+)(?:\/attempts\/[0-9]+)?$/.exec(route))) {
      const run = runs.get(match[1]);
      return run ? reply(200, run) : reply(404, { message: "Not Found" });
    }
    return reply(404, { message: `no fake route for ${method} ${path}` });
  }

  /**
   * The ledger text at the head of branch, or "" when absent.
   * @param {string} [branch]
   * @returns {string}
   */
  function ledger(branch = "work-queue") {
    const head = refs.get(`heads/${branch}`);
    if (!head) {
      return "";
    }
    const tree = objects.get(objects.get(head).tree);
    const entry = tree.entries.find(/** @param {any} item */ item => item.path === "work-queue.jsonl");
    return entry ? objects.get(entry.sha).content.toString("utf8") : "";
  }

  return { request, refs, runs, calls, faults, ledger };
}

module.exports = { createGitHubFake };
