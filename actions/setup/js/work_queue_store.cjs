// @ts-check
"use strict";

// The Git-backed queue ledger of one repository branch. Mirrors Branch of
// pkg/workqueue/branch.go: reads replay the single ledger file of the branch
// head, publications append one commit with compare-and-swap retries, and a
// checkpoint replaces the whole ledger with one Checkpoint commit.

const { VERSION, DEFAULT_BRANCH, LIMITS } = require("./work_queue_schema.cjs");
const { queueError, errorCode, canonicalValue } = require("./work_queue_codec.cjs");
const { REPOSITORY_PART_PATTERN, SHA256_HEX_PATTERN, REVISION_PATTERN, identity } = require("./work_queue_validate.cjs");
const { newProjection, committedRequest } = require("./work_queue_projection.cjs");
const { validateActor, newRequest, buildCommit } = require("./work_queue_request.cjs");
const { checkpointCommit } = require("./work_queue_checkpoint.cjs");
const { unsupportedProtocol, replayLedger, appendCommit } = require("./work_queue_replay.cjs");
const { publicationAttempt, publicationRecovery } = require("./work_queue_telemetry.cjs");
const { PATTERNS } = require("./work_queue_runtime_schema.cjs");

/**
 * @typedef {import("./work_queue_projection.cjs").Projection} Projection
 * @typedef {import("./work_queue_projection.cjs").WireRecord} WireRecord
 * @typedef {{id: string, kind: string, parameters: any}} QueueRequest
 * @typedef {{
 *   head(): Promise<string>,
 *   read(head: string): Promise<{data: Buffer, tree: string}>,
 *   write(parent: string, baseTree: string, content: Buffer, message: string): Promise<string>,
 *   defaultBranch(): Promise<string>,
 *   advertisedRef(ref: string): Promise<string>,
 *   deleteRef(ref: string, expected: string): Promise<void>,
 * }} LedgerStore
 * @typedef {{head: string, tree: string, data: Buffer, state: Projection}} Snapshot
 * @typedef {(state: Projection, request: QueueRequest) => any[] | Promise<any[]>} OperationsFor
 * @typedef {{
 *   committed: boolean,
 *   recovered: boolean,
 *   head: string,
 *   request_id: string,
 *   commit_id: string,
 *   operations: number,
 *   work_ids: string[] | null,
 *   commit: WireRecord | null,
 *   state: Projection,
 *   request: QueueRequest,
 * }} Publication
 * @typedef {{
 *   checkpointed: boolean,
 *   head: string,
 *   lines: number,
 *   tip: string,
 *   commit: WireRecord | null,
 *   state: Projection,
 *   cleanupPending?: boolean,
 *   retainedClaims?: Record<string, WireRecord>,
 * }} CheckpointResult
 * @typedef {(state: Projection, retainedClaims: Record<string, WireRecord>) => boolean | Promise<boolean>} BeforeCheckpoint
 * @typedef {<T extends {state?: Projection}>(operation: string, execute: () => Promise<T>) => Promise<T>} Observe
 */

// Go RE2 \s is ASCII white space only.
const BRANCH_FORBIDDEN_CHARS = /[\t\n\f\r ~^:?*[\\]/;
const PROTOCOL_PATTERN = /,"version":([0-9]+)}\r?$/;
const MAX_INT64 = (1n << 63n) - 1n;

/**
 * Applies the queue branch rules.
 * @param {string} name
 */
function validateQueueBranchName(name) {
  identity(name, "queue branch");
  if (name === "@" || name.startsWith("-") || name.startsWith("/") || name.endsWith("/") || name.includes("//") || name.includes("..") || BRANCH_FORBIDDEN_CHARS.test(name) || name.includes("@{")) {
    throw queueError("branch_invalid", "invalid queue branch");
  }
  for (const part of name.split("/")) {
    if (part.startsWith(".") || part.endsWith(".") || part.endsWith(".lock")) {
      throw queueError("branch_invalid", "invalid queue branch");
    }
  }
}

/**
 * Requires repository to be owner/name.
 * @param {string} repository
 */
function validateRepository(repository) {
  const slash = typeof repository === "string" ? repository.indexOf("/") : -1;
  const owner = slash < 0 ? "" : repository.slice(0, slash);
  const repo = slash < 0 ? "" : repository.slice(slash + 1);
  if (slash < 0 || !REPOSITORY_PART_PATTERN.test(owner) || !REPOSITORY_PART_PATTERN.test(repo) || owner === "." || owner === ".." || repo === "." || repo === "..") {
    throw queueError("repository_scope_invalid", "invalid queue repository");
  }
}

/**
 * The protocol version of a canonical ledger, read from the end of its first
 * line (canonical JSON sorts version last), or null when unknown.
 * @param {Buffer} data
 * @returns {bigint | null}
 */
function ledgerProtocol(data) {
  if (data.length === 0) {
    return null;
  }
  const newline = data.indexOf(0x0a);
  let line = newline < 0 ? data : data.subarray(0, newline);
  if (line.length > 32) {
    line = line.subarray(line.length - 32);
  }
  const match = PROTOCOL_PATTERN.exec(line.toString("latin1"));
  if (!match) {
    return null;
  }
  const version = BigInt(match[1]);
  return version > MAX_INT64 ? null : version;
}

/**
 * @param {boolean} committed
 * @param {boolean} recovered
 * @param {WireRecord | null} commit
 * @param {Projection} state
 * @param {string} head
 * @param {QueueRequest} request
 * @returns {Publication}
 */
function newPublication(committed, recovered, commit, state, head, request) {
  return {
    committed,
    recovered,
    head,
    request_id: request.id,
    commit_id: commit ? commit.id : "",
    operations: commit ? commit.operations.length : 0,
    work_ids: null,
    commit,
    state,
    request,
  };
}

/**
 * A lost write is a conflict, anything else an ambiguous outcome (Go writeFailureKind).
 * @param {unknown} error
 * @returns {"conflict" | "ambiguous"}
 */
function writeFailureKind(error) {
  return errorCode(error) === "publication_conflict" ? "conflict" : "ambiguous";
}

/**
 * Opens the queue ledger of repository's branch over a ledger store.
 * onPublished receives every new (committed, unrecovered) publication;
 * observe wraps each read and publication (telemetry); info prints
 * step-visible lines.
 * @param {{
 *   store: LedgerStore,
 *   repository: string,
 *   branch?: string,
 *   now?: () => number,
 *   onPublished?: (publication: Publication) => void | Promise<void>,
 *   observe?: Observe,
 *   info?: (line: string) => void,
 * }} options
 */
function createQueueStore({ store, repository, branch = DEFAULT_BRANCH, now = Date.now, onPublished, observe = (_operation, execute) => execute(), info = () => {} }) {
  function open() {
    validateQueueBranchName(branch);
    validateRepository(repository);
  }

  /**
   * Reads and replays the head; a ledger of an older protocol fails with
   * unsupported_protocol. previous, a snapshot of the live head, is reused
   * without reading (Go snapshotWithPrevious).
   * @param {Snapshot} [previous]
   * @returns {Promise<Snapshot>}
   */
  function snapshot(previous) {
    return observe("read", () => readLedgerOnce(previous));
  }

  /** @param {Snapshot} [previous] @returns {Promise<Snapshot>} */
  async function readLedgerOnce(previous) {
    const head = await store.head();
    if (head === "") {
      return { head: "", tree: "", data: Buffer.alloc(0), state: newProjection() };
    }
    if (previous && previous.head === head) {
      return previous;
    }
    const { data, tree } = await store.read(head);
    // A v3 conversion that carried no Work left an empty ledger.
    if (data.length === 0) {
      return { head, tree, data, state: newProjection() };
    }
    const version = ledgerProtocol(data);
    if (version !== null && version < BigInt(VERSION)) {
      throw unsupportedProtocol();
    }
    const state = replayLedger(data);
    info(`Work queue: replayed ${state.transactions.length} commits`);
    return { head, tree, data, state };
  }

  /**
   * Writes the whole ledger within its byte bound.
   * @param {string} parent
   * @param {string} baseTree
   * @param {Buffer} content
   * @param {string} message
   * @returns {Promise<string>}
   */
  async function writeContent(parent, baseTree, content, message) {
    if (content.length > LIMITS.ledgerBytes) {
      throw queueError("ledger_limit", "the ledger would exceed its byte bound; a checkpoint is required");
    }
    return store.write(parent, baseTree, content, message);
  }

  /**
   * The unreplayed ledger and tree of a commit of the queue branch history.
   * @param {string} sha
   * @returns {Promise<{head: string, tree: string, data: Buffer}>}
   */
  async function readAt(sha) {
    open();
    const { data, tree } = await store.read(sha);
    return { head: sha, tree, data };
  }

  /**
   * @param {WireRecord} actor
   */
  function checkActor(actor) {
    validateActor(actor);
    if (String(actor.repository).toLowerCase() !== repository.toLowerCase()) {
      throw queueError("actor_unauthorized", "actor belongs to another repository");
    }
  }

  /**
   * The replayed queue; an absent branch or empty ledger is an empty queue.
   * previous, when its head is still live, is returned without a read.
   * @param {Snapshot} [previous]
   * @returns {Promise<Snapshot>}
   */
  async function read(previous) {
    open();
    const current = await snapshot(previous);
    if (current.state.repository === "") {
      current.state.repository = repository;
    }
    return current;
  }

  /**
   * Commits one request with up to casAttempts compare-and-swap attempts. Each
   * attempt re-reads the ledger and first recovers a request that is already
   * committed; operationsFor is re-planned on every attempt and no operations
   * commits nothing.
   * @param {WireRecord} actor
   * @param {string} kind
   * @param {unknown} parameters
   * @param {OperationsFor} operationsFor
   * @param {string} [message] commit message ("work queue: <kind>" when empty)
   * @returns {Promise<Publication>}
   */
  async function publish(actor, kind, parameters, operationsFor, message) {
    validateQueueBranchName(branch);
    checkActor(actor);
    if (typeof operationsFor !== "function") {
      throw queueError("request_invalid", "publication requires an operationsFor(state) planner");
    }
    open();
    const publication = await observe("publish", () => publishOnce(actor, kind, parameters, operationsFor, message));
    if (onPublished && publication.committed && !publication.recovered && publication.commit) {
      await onPublished(publication);
    }
    return publication;
  }

  /**
   * @param {WireRecord} actor
   * @param {string} kind
   * @param {unknown} parameters
   * @param {OperationsFor} operationsFor
   * @param {string | undefined} message
   * @returns {Promise<Publication>}
   */
  async function publishOnce(actor, kind, parameters, operationsFor, message) {
    const request = newRequest(kind, actor, parameters);
    const commitMessage = message || `work queue: ${request.kind}`;
    for (let attempt = 1; attempt <= LIMITS.casAttempts; attempt++) {
      publicationAttempt();
      const current = await snapshot();
      const prior = committedRequest(current.state, request.id);
      if (prior.ok) {
        if (attempt > 1) {
          publicationRecovery("ambiguous");
        }
        return newPublication(true, true, prior.commit, current.state, current.head, request);
      }
      const operations = await operationsFor(current.state, request);
      if (!operations || operations.length === 0) {
        return newPublication(false, false, null, current.state, current.head, request);
      }
      const commit = buildCommit(current.state, actor, request, operations, now());
      const next = appendCommit(current.state, commit);
      const line = canonicalValue(commit);
      const content = Buffer.concat([current.data, Buffer.from(`${line}\n`, "utf8")]);
      let head;
      try {
        head = await writeContent(current.head, current.tree, content, commitMessage);
      } catch (error) {
        // Every write failure re-reads: a lost lease replans, an unknown
        // outcome recovers the request if it landed.
        publicationRecovery(writeFailureKind(error));
        continue;
      }
      info(`Work queue: committed ${request.kind} (${operations.length} operations)`);
      return newPublication(true, false, commit, next, head, request);
    }
    const latest = await snapshot();
    const prior = committedRequest(latest.state, request.id);
    if (prior.ok) {
      return newPublication(true, true, prior.commit, latest.state, latest.head, request);
    }
    throw queueError("cas_exhausted", `work queue head changed on all ${LIMITS.casAttempts} publication attempts`);
  }

  /**
   * Replaces the whole ledger with one Checkpoint commit (the Git parent keeps
   * the prior content) when it has more than minimumLines lines. before runs
   * ahead of every checkpoint write with the state and the Claims the
   * checkpoint keeps; true defers the checkpoint (cleanupPending).
   * @param {WireRecord} actor
   * @param {number} minimumLines
   * @param {BeforeCheckpoint} [before]
   * @returns {Promise<CheckpointResult>}
   */
  async function checkpoint(actor, minimumLines, before) {
    validateQueueBranchName(branch);
    validateActor(actor);
    open();
    for (let attempt = 1; attempt <= LIMITS.casAttempts; attempt++) {
      const current = await snapshot();
      const lines = current.state.transactions.length;
      if (current.head === "" || lines <= Math.max(1, minimumLines)) {
        return { checkpointed: false, head: current.head, lines, tip: current.state.tip, commit: null, state: current.state };
      }
      const commit = checkpointCommit(current.state, actor, now());
      const retainedClaims = commit.operations[0].state.claims;
      if (before && (await before(current.state, retainedClaims))) {
        return { checkpointed: false, head: current.head, lines, tip: current.state.tip, commit: null, state: current.state, cleanupPending: true };
      }
      const line = canonicalValue(commit);
      let head;
      try {
        head = await writeContent(current.head, current.tree, Buffer.from(`${line}\n`, "utf8"), "work queue: checkpoint");
      } catch {
        continue;
      }
      info(`Work queue: checkpointed ${lines} lines`);
      return { checkpointed: true, head, lines, tip: commit.id, commit, state: current.state, retainedClaims };
    }
    throw queueError("cas_exhausted", `work queue head changed on all ${LIMITS.casAttempts} checkpoint attempts`);
  }

  /**
   * Whether ref is a Claim branch under prefix, not the default or queue
   * branch, currently advertised at expected.
   * @param {string} ref
   * @param {string} expected
   * @param {string} prefix
   * @returns {Promise<boolean>}
   */
  async function claimRefMatches(ref, expected, prefix) {
    open();
    const defaultBranch = await store.defaultBranch();
    if (defaultBranch === "") {
      return false;
    }
    const claims = `refs/heads/${prefix}/claims/`;
    if (ref === `refs/heads/${defaultBranch}` || ref === `refs/heads/${branch}` || !PATTERNS.gitBranch.test(prefix) || !ref.startsWith(claims) || !SHA256_HEX_PATTERN.test(ref.slice(claims.length)) || !REVISION_PATTERN.test(expected)) {
      return false;
    }
    return (await store.advertisedRef(ref)) === expected;
  }

  /**
   * Deletes a matching Claim branch leased at expected (the advertisement is
   * only a prefilter); false when it does not match.
   * @param {string} ref
   * @param {string} expected
   * @param {string} prefix
   * @returns {Promise<boolean>}
   */
  async function pruneClaimRef(ref, expected, prefix) {
    if (!(await claimRefMatches(ref, expected, prefix))) {
      return false;
    }
    await store.deleteRef(ref, expected);
    return true;
  }

  return { read, readAt, publish, checkpoint, claimRefMatches, pruneClaimRef };
}

module.exports = { validateQueueBranchName, validateRepository, ledgerProtocol, createQueueStore };
