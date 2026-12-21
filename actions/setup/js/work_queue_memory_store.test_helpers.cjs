// @ts-check
"use strict";

// An in-memory queue branch (Go memoryLedgerStore of
// pkg/workqueue/memory_ledger_store.go) for tests and the spec-triangulation
// driver.

const { createHash } = require("node:crypto");
const { queueError } = require("./work_queue_codec.cjs");

/**
 * `conflicts` fails that many next writes with publication_conflict;
 * `ambiguousOnce` lands the next write but loses its response. Commit
 * identities are the first 40 hex digits of SHA-256 over "commit-<serial>".
 */
class MemoryLedgerStore {
  constructor() {
    /** @type {Map<string, {parent: string, data: Buffer}>} */
    this.commits = new Map();
    this.headSHA = "";
    this.serial = 0;
    this.conflicts = 0;
    this.ambiguousOnce = false;
  }

  /**
   * @param {Buffer} data
   * @returns {string}
   */
  install(data) {
    this.serial++;
    const sha = createHash("sha256").update(`commit-${this.serial}`).digest("hex").slice(0, 40);
    this.commits.set(sha, { parent: this.headSHA, data });
    this.headSHA = sha;
    return sha;
  }

  async head() {
    return this.headSHA;
  }

  /** @param {string} head */
  async read(head) {
    const commit = this.commits.get(head);
    if (!commit) {
      throw new Error("missing commit");
    }
    return { data: commit.data, tree: `tree-${head}` };
  }

  /**
   * @param {string} parent
   * @param {string} _baseTree
   * @param {Buffer} content
   */
  async write(parent, _baseTree, content) {
    if (this.conflicts > 0) {
      this.conflicts--;
      throw queueError("publication_conflict", "reference update failed: queue head changed");
    }
    if (parent !== this.headSHA) {
      throw queueError("publication_conflict", "reference update failed: queue head changed");
    }
    const sha = this.install(Buffer.from(content));
    if (this.ambiguousOnce) {
      this.ambiguousOnce = false;
      throw new Error("connection reset");
    }
    return sha;
  }

  async defaultBranch() {
    return "main";
  }

  async advertisedRef() {
    return "";
  }

  async deleteRef() {
    throw new Error("memory ledger store has no other refs");
  }

  close() {}
}

module.exports = { MemoryLedgerStore };
