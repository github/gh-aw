// @ts-check
"use strict";

// The Git transport of the queue ledger (Go pkg/workqueue/branch_git.go): ref
// advertisement with ls-remote, verified fetches into an isolated temporary
// bare repository, object reads with cat-file, and leased pushes. It never
// touches the caller's checkout, and the credential reaches Git only through
// the child environment (buildGitAuthEnv).

const { execGitFileSync } = require("./git_helpers.cjs");
const childProcess = require("node:child_process");
const { mkdtempSync, rmSync, existsSync } = require("node:fs");
const { devNull, tmpdir } = require("node:os");
const path = require("node:path");
const { isUtf8 } = require("node:buffer");
const { FILE_NAME, LIMITS } = require("./work_queue_schema.cjs");
const { queueError } = require("./work_queue_codec.cjs");
const { RESOURCE_HOST_PATTERN } = require("./work_queue_host.cjs");
const { PATTERNS, ENUMS, LIMITS: RUNTIME_LIMITS } = require("./work_queue_runtime_schema.cjs");
const { validateQueueBranchName } = require("./work_queue_store.cjs");
const { buildGitAuthEnv } = require("./git_auth_env.cjs");

const { gitCommandTimeoutMs: COMMAND_TIMEOUT_MS, gitOutputBytes: OUTPUT_BYTES, gitObjectBytes: MAX_OBJECT_BYTES, gitTreeEntries: MAX_TREE_ENTRIES, gitObjectHeaderBytes: OBJECT_HEADER_MAX } = RUNTIME_LIMITS;
const DIAGNOSTIC_BYTES = 1024 * 1024;
const COMMIT_IDENTITY = ["github-actions[bot]", "41898282+github-actions[bot]@users.noreply.github.com"];

/** @type {Set<(code: string) => void>} */
const runningGitCommands = new Set();
const terminationSignals = /** @type {const} */ ["SIGINT", "SIGTERM"];

/** @param {"SIGINT" | "SIGTERM"} signal */
function terminateGitCommands(signal) {
  for (const cancel of runningGitCommands) cancel("ECANCELED");
  if (process.listenerCount(signal) === 1) {
    process.removeListener(signal, signalHandlers[signal]);
    process.kill(process.pid, signal);
  }
}

const signalHandlers = {
  SIGINT: () => terminateGitCommands("SIGINT"),
  SIGTERM: () => terminateGitCommands("SIGTERM"),
};

/**
 * @param {string[]} args
 * @param {{env: NodeJS.ProcessEnv, input: Buffer | string, maxBuffer: number, timeout: number, stderr: boolean, onCancel: () => void}} options
 * @returns {Promise<Buffer>}
 */
function queueGit(args, options) {
  return new Promise((resolve, reject) => {
    const detached = process.platform !== "win32";
    /** @type {import("node:child_process").ChildProcess | undefined} */
    let child;
    /** @type {Buffer[]} */
    const stdout = [];
    /** @type {Buffer[]} */
    const stderr = [];
    let stdoutBytes = 0;
    let stderrBytes = 0;
    let failureCode = "";
    /** @type {NodeJS.ErrnoException | undefined} */
    let spawnError;
    const cancel = (/** @type {string} */ code) => {
      if (code === "ECANCELED") options.onCancel();
      if (failureCode) return;
      failureCode = code;
      if (!child) return;
      try {
        if (detached && child.pid && child.pid > 1) process.kill(-child.pid, "SIGKILL");
        else child.kill("SIGKILL");
      } catch (error) {
        if (!(error instanceof Error && "code" in error && error.code === "ESRCH")) throw error;
      }
    };
    if (runningGitCommands.size === 0 && detached) {
      for (const signal of terminationSignals) process.prependListener(signal, signalHandlers[signal]);
    }
    runningGitCommands.add(cancel);
    try {
      child = childProcess.spawn("git", args, {
        env: { ...options.env, GIT_TERMINAL_PROMPT: options.env.GIT_TERMINAL_PROMPT ?? "0", GCM_INTERACTIVE: options.env.GCM_INTERACTIVE ?? "Never", GIT_ASKPASS: options.env.GIT_ASKPASS ?? "/bin/echo" },
        detached,
        stdio: ["pipe", "pipe", options.stderr ? "pipe" : "ignore"],
      });
    } catch (error) {
      runningGitCommands.delete(cancel);
      if (runningGitCommands.size === 0 && detached) {
        for (const signal of terminationSignals) process.removeListener(signal, signalHandlers[signal]);
      }
      reject(error);
      return;
    }
    const timer = setTimeout(() => cancel("ETIMEDOUT"), options.timeout);
    child.stdout?.on("data", (/** @type {Buffer} */ chunk) => {
      stdoutBytes += chunk.length;
      if (stdoutBytes > options.maxBuffer) cancel("ENOBUFS");
      else stdout.push(chunk);
    });
    child.stderr?.on("data", (/** @type {Buffer} */ chunk) => {
      stderrBytes += chunk.length;
      if (stderrBytes > options.maxBuffer) cancel("ENOBUFS");
      if (stderrBytes - chunk.length < DIAGNOSTIC_BYTES) stderr.push(chunk.subarray(0, Math.max(0, DIAGNOSTIC_BYTES - (stderrBytes - chunk.length))));
    });
    child.on("error", error => {
      spawnError = error;
    });
    child.stdin?.on("error", () => {});
    child.stdin?.end(options.input);
    child.on("close", status => {
      clearTimeout(timer);
      runningGitCommands.delete(cancel);
      if (runningGitCommands.size === 0 && detached) {
        for (const signal of terminationSignals) process.removeListener(signal, signalHandlers[signal]);
      }
      const output = Buffer.concat(stdout);
      if (!failureCode && !spawnError && status === 0) return resolve(output);
      const error = Object.assign(new Error("queue Git command failed"), { code: failureCode || spawnError?.code, status, stdout: output, stderr: Buffer.concat(stderr) });
      reject(error);
    });
  });
}

/** A lost compare-and-swap: the leased ref moved. */
function ledgerConflict() {
  return queueError("publication_conflict", "reference update failed: queue head changed");
}

function objectReaderFailure() {
  return queueError("git_transport_failed", "queue Git object reader failed; check the complete queue history and repository access");
}

function objectInvalid() {
  return queueError("ledger_invalid", "queue Git object has an invalid identity, type or size");
}

/**
 * @typedef {{retry: boolean, ambiguous: boolean, permanent: boolean, cancelled?: boolean, status?: string}} GitFailure
 * @typedef {{mode: string, kind: string, sha: string, path: string}} TreeEntry
 */

/**
 * Opens the Git ledger store of remote's branch on host (remoteURL overrides
 * https://<host>/<remote>.git, e.g. a local bare repository in tests).
 * @param {{remote: string, branch: string, host: string, token: string, remoteURL?: string}} options
 */
function createGitStore({ remote, branch, host, token, remoteURL }) {
  const lowerHost = String(host ?? "").toLowerCase();
  if (!RESOURCE_HOST_PATTERN.test(lowerHost)) {
    throw queueError("repository_scope_invalid", "queue Git transport requires the configured HTTPS GitHub origin");
  }
  if (!token) {
    throw queueError("repository_unavailable", "queue Git transport requires a repository token");
  }
  const dir = path.resolve(mkdtempSync(path.join(tmpdir(), "gh-aw-queue-git-")));
  const url = remoteURL || `https://${lowerHost}/${remote}.git`;
  const ref = `refs/heads/${branch}`;
  /** @type {Record<string, string>} */
  const baseEnv = {};
  for (const [key, value] of Object.entries(process.env)) {
    if (value !== undefined && (!key.startsWith("GIT_") || key === "GIT_EXEC_PATH")) {
      baseEnv[key] = value;
    }
  }
  Object.assign(baseEnv, {
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_CONFIG_GLOBAL: devNull,
    GIT_TERMINAL_PROMPT: "0",
    GIT_ASKPASS: "",
    SSH_ASKPASS: "",
    GIT_NO_REPLACE_OBJECTS: "1",
    GIT_NO_LAZY_FETCH: "1",
    GIT_AUTHOR_NAME: COMMIT_IDENTITY[0],
    GIT_AUTHOR_EMAIL: COMMIT_IDENTITY[1],
    GIT_COMMITTER_NAME: COMMIT_IDENTITY[0],
    GIT_COMMITTER_EMAIL: COMMIT_IDENTITY[1],
  });
  const networkEnv = { ...baseEnv, ...buildGitAuthEnv(token) };
  const base = ["-c", "credential.helper=", "-c", `core.hooksPath=${devNull}`, "-c", "http.followRedirects=false", "-c", "fetch.fsckObjects=true", "--git-dir", dir];

  /** @type {Map<string, string>} */
  let advertised = new Map();
  let advertisedOnce = false;
  let defaultName = "";
  let verifiedHead = "";
  let cancelled = false;

  function close() {
    rmSync(dir, { recursive: true, force: true });
  }

  /**
   * One Git command; failures never carry Git's arguments, environment or stderr.
   * @param {boolean} network
   * @param {Buffer | string | null} input
   * @param {string[]} args
   * @returns {Promise<{output: Buffer, failure: GitFailure, error: Error | null}>}
   */
  async function attempt(network, input, args) {
    try {
      if (cancelled) throw Object.assign(new Error("queue Git store cancelled"), { code: "ECANCELED" });
      const output = await queueGit([...base, ...args], {
        env: network ? networkEnv : baseEnv,
        input: input ?? "",
        maxBuffer: OUTPUT_BYTES,
        timeout: COMMAND_TIMEOUT_MS,
        stderr: network,
        onCancel: () => {
          cancelled = true;
        },
      });
      return { output, failure: { retry: false, ambiguous: false, permanent: false }, error: null };
    } catch (error) {
      const failed = /** @type {{status?: number | null, stderr?: Buffer, code?: string}} */ error;
      const status = typeof failed.status === "number" && failed.status >= 0 && failed.code !== "ENOBUFS" ? String(failed.status) : "transport";
      const stderr = Buffer.isBuffer(failed.stderr) ? failed.stderr.subarray(0, DIAGNOSTIC_BYTES).toString("utf8").toLowerCase() : "";
      const permanent = network && status === "128" && ENUMS.GitAuthFailureMarker.some(marker => stderr.includes(marker));
      const retry = network && status === "128" && !permanent;
      return {
        output: Buffer.alloc(0),
        failure: { status, retry, ambiguous: network && (retry || status === "transport"), permanent, cancelled: failed.code === "ECANCELED" },
        error: queueError("git_transport_failed", `queue Git ${args[0]} failed (${status}); check queue credentials and repository access`),
      };
    }
  }

  /**
   * Repeats only the same transport operation (including the original push
   * lease) on a retryable failure, at most three times with jittered backoff.
   * @param {boolean} network
   * @param {Buffer | string | null} input
   * @param {...string} args
   * @returns {Promise<{output: Buffer, failure: GitFailure, error: Error | null}>}
   */
  async function gitWithFailure(network, input, ...args) {
    let ambiguous = false;
    for (let index = 0; ; index++) {
      const result = await attempt(network, input, args);
      ambiguous = ambiguous || result.failure.ambiguous;
      result.failure.ambiguous = ambiguous;
      if (!result.failure.retry || index >= 3) {
        return result;
      }
      const delay = 250 * 2 ** index;
      await new Promise(resolve => setTimeout(resolve, delay + Math.floor(Math.random() * delay)));
    }
  }

  /**
   * @param {boolean} network
   * @param {Buffer | string | null} input
   * @param {...string} args
   * @returns {Promise<Buffer>}
   */
  async function git(network, input, ...args) {
    const { output, error } = await gitWithFailure(network, input, ...args);
    if (error) {
      throw error;
    }
    return output;
  }

  /** Refreshes the default branch and every advertised branch head. */
  async function advertise() {
    const output = await git(true, null, "ls-remote", "--symref", url, "HEAD", "refs/heads/*");
    advertised = new Map();
    defaultName = "";
    advertisedOnce = true;
    for (const line of output.toString("utf8").trim().split("\n")) {
      const tab = line.indexOf("\t");
      const value = tab < 0 ? line : line.slice(0, tab);
      const name = tab < 0 ? "" : line.slice(tab + 1);
      if (name === "HEAD" && value.startsWith("ref: refs/heads/")) {
        defaultName = value.slice("ref: refs/heads/".length);
      } else if (name !== "" && PATTERNS.gitRevision.test(value)) {
        advertised.set(name, value);
      }
    }
  }

  async function ensureAdvertised() {
    if (!advertisedOnce) {
      await advertise();
    }
  }

  /**
   * The queue branch head; an absent queue branch is "" only when the
   * repository is empty or its default branch is readable.
   * @returns {Promise<string>}
   */
  async function head() {
    await advertise();
    const sha = advertised.get(ref);
    if (sha) {
      return sha;
    }
    if (advertised.size > 0 && (defaultName === "" || !advertised.get(`refs/heads/${defaultName}`))) {
      throw queueError("repository_unavailable", "cannot establish contents access before treating the queue as absent");
    }
    return "";
  }

  /** @returns {Promise<string>} */
  async function defaultBranch() {
    await ensureAdvertised();
    return defaultName;
  }

  /**
   * @param {string} name a full ref name
   * @returns {Promise<string>}
   */
  async function advertisedRef(name) {
    await ensureAdvertised();
    return advertised.get(name) ?? "";
  }

  function rejectShallow() {
    if (existsSync(path.join(dir, "shallow"))) {
      throw queueError("checkpoint_invalid", "queue history must not be shallow");
    }
  }

  /** @param {string} pinned Empty only for a full historical fetch. */
  async function fetchObjects(pinned) {
    if (pinned && pinned === verifiedHead) return;
    if (!pinned) rejectShallow();
    verifiedHead = "";
    // Detached maintenance can recreate files after the temporary store closes.
    await git(true, null, "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-auto-maintenance", ...(pinned ? ["--depth=1"] : []), url, `+${pinned || ref}:refs/heads/queue`);
    if (!pinned) rejectShallow();
    const actual = (await git(false, null, "rev-parse", "--verify", "refs/heads/queue")).toString("utf8").trim();
    if (pinned && actual !== pinned) throw objectInvalid();
    await git(false, null, "fsck", "--connectivity-only", "--no-dangling", "--no-reflogs", "refs/heads/queue");
    verifiedHead = actual;
  }

  /**
   * One verified object of the fetched history (cat-file --batch).
   * @param {string} oid
   * @param {string} kind
   * @returns {Promise<Buffer>}
   */
  async function object(oid, kind) {
    if (!PATTERNS.gitRevision.test(oid)) {
      throw queueError("ledger_invalid", "invalid queue Git object identity");
    }
    if (cancelled) throw objectReaderFailure();
    let data;
    let failed = false;
    let exceeded = false;
    try {
      data = await queueGit([...base, "cat-file", "--batch"], {
        env: baseEnv,
        input: `${oid}\n`,
        maxBuffer: MAX_OBJECT_BYTES + OBJECT_HEADER_MAX + 2,
        timeout: COMMAND_TIMEOUT_MS,
        stderr: false,
        onCancel: () => {
          cancelled = true;
        },
      });
    } catch (error) {
      const failure = /** @type {{stdout?: Buffer, code?: string}} */ error;
      failed = true;
      exceeded = failure.code === "ENOBUFS";
      data = Buffer.isBuffer(failure.stdout) ? failure.stdout : Buffer.alloc(0);
    }
    const end = data.indexOf(0x0a);
    if (end === -1) {
      throw exceeded || data.length > OBJECT_HEADER_MAX ? objectInvalid() : objectReaderFailure();
    }
    const match = end > OBJECT_HEADER_MAX ? null : PATTERNS.gitObjectHeader.exec(data.subarray(0, end).toString("latin1"));
    if (!match || match[1] !== oid || match[2] !== kind) {
      throw objectInvalid();
    }
    const size = Number(match[3]);
    if (size > MAX_OBJECT_BYTES) {
      throw objectInvalid();
    }
    const body = data.subarray(end + 1);
    if (body.length > size + 1 || (body.length === size + 1 && body[size] !== 0x0a)) {
      throw objectInvalid();
    }
    if (failed || body.length < size + 1) {
      throw objectReaderFailure();
    }
    return body.subarray(0, size);
  }

  /**
   * @param {string} sha
   * @returns {Promise<string>}
   */
  async function commitTree(sha) {
    const text = (await object(sha, "commit")).toString("utf8");
    const separator = text.indexOf("\n\n");
    for (const line of (separator < 0 ? text : text.slice(0, separator)).split("\n")) {
      if (line.startsWith("tree ")) {
        return line.slice("tree ".length);
      }
    }
    return "";
  }

  /**
   * @param {string} sha
   * @returns {Promise<TreeEntry[]>}
   */
  async function tree(sha) {
    const data = await object(sha, "tree");
    /** @type {TreeEntry[]} */
    const entries = [];
    const oidBytes = sha.length / 2;
    for (let offset = 0; offset < data.length;) {
      const space = data.indexOf(0x20, offset);
      const nul = space < 0 ? -1 : data.indexOf(0x00, space + 1);
      if (space < 0 || nul < 0 || nul + 1 + oidBytes > data.length || entries.length >= MAX_TREE_ENTRIES) {
        throw queueError("ledger_invalid", "queue Git tree is malformed or oversized");
      }
      const mode = data.subarray(offset, space).toString("latin1").padStart(6, "0");
      const name = data.subarray(space + 1, nul);
      if (!isUtf8(name)) {
        throw queueError("request_invalid", "queue Git tree entry name must be valid UTF-8");
      }
      const kind = mode === "040000" ? "tree" : mode === "160000" ? "commit" : "blob";
      entries.push({ mode, kind, sha: data.subarray(nul + 1, nul + 1 + oidBytes).toString("hex"), path: name.toString("utf8") });
      offset = nul + 1 + oidBytes;
    }
    return entries;
  }

  /**
   * The ledger of a commit of the queue history and its tree.
   * @param {string} commit
   * @param {boolean} [historical]
   * @returns {Promise<{data: Buffer, tree: string}>}
   */
  async function read(commit, historical = false) {
    if (!PATTERNS.gitRevision.test(commit)) throw objectInvalid();
    if (historical && (advertisedOnce || verifiedHead)) {
      // Never mix a full audit with shallow boundaries or old objects from a pool.
      const audit = createGitStore({ remote, branch, host, token, remoteURL });
      try {
        return await audit.read(commit);
      } finally {
        audit.close();
      }
    }
    const pinned = advertised.get(ref) ?? "";
    if (advertisedOnce && pinned !== commit) throw objectInvalid();
    await fetchObjects(pinned);
    const treeSHA = await commitTree(commit);
    if (!pinned) {
      const { failure, error } = await gitWithFailure(false, null, "merge-base", "--is-ancestor", commit, verifiedHead);
      if (failure.status === "1") throw queueError("ledger_invalid", "requested commit is not in queue history");
      if (error) throw error;
    }
    if (treeSHA === "") {
      throw queueError("ledger_invalid", "queue commit has no tree");
    }
    const logs = (await tree(treeSHA)).filter(entry => entry.path === FILE_NAME);
    if (logs.length !== 1 || logs[0].kind !== "blob" || logs[0].mode !== "100644") {
      throw queueError("ledger_invalid", "existing queue must contain exactly one regular log");
    }
    const data = await object(logs[0].sha, "blob");
    // The bounds of the JS store's base64 blob transfer.
    if (Math.ceil(data.length / 3) * 4 > Math.floor((LIMITS.ledgerBytes + 2) / 3) * 4) {
      throw queueError("resource_limit", "queue blob exceeds the ledger bound");
    }
    if (data.length > LIMITS.ledgerBytes) {
      throw queueError("ledger_invalid", "queue blob is oversized or truncated");
    }
    if (!isUtf8(data)) {
      throw queueError("ledger_invalid", "queue blob contains malformed UTF-8");
    }
    return { data, tree: treeSHA };
  }

  /** Refuses a first publication the repository cannot hold beside a separate default branch. */
  async function prepareEmptyRepository() {
    await advertise();
    if (advertised.size !== 0) {
      return;
    }
    validateQueueBranchName(defaultName);
    if (defaultName === branch) {
      throw queueError("branch_invalid", "queue branch cannot be the default branch of an empty repository");
    }
    throw queueError("repository_unavailable", "queue publication requires a readable, separate default branch");
  }

  /**
   * Moves name from expected ("" = absent) to sha ("" = delete) with a lease;
   * a lease lost to a proven race is publication_conflict, anything else ambiguous.
   * @param {string} name
   * @param {string} sha
   * @param {string} expected
   */
  async function push(name, sha, expected) {
    if (!name.startsWith("refs/heads/") || (sha !== "" && !PATTERNS.gitRevision.test(sha)) || (expected !== "" && !PATTERNS.gitRevision.test(expected))) {
      throw queueError("publication_invalid", "invalid checked queue ref update");
    }
    await git(false, null, "check-ref-format", name);
    if (name === ref && expected === "") {
      const output = (await git(true, null, "ls-remote", "--symref", url, "HEAD")).toString("utf8");
      const resolved = output.split("\n").some(line => PATTERNS.gitRevision.test(line.split("\t")[0]));
      if (!resolved || output.includes(`ref: ${name}\tHEAD`)) {
        throw queueError("repository_unavailable", "queue publication requires a readable, separate default branch");
      }
    }
    const { failure, error } = await gitWithFailure(true, null, "push", "--quiet", "--porcelain", `--force-with-lease=${name}:${expected}`, url, `${sha}:${name}`);
    if (error) {
      if (failure.cancelled) {
        throw queueError("git_transport_failed", "queue Git push was cancelled; publication outcome is unconfirmed");
      }
      if (failure.permanent) {
        throw error;
      }
      // Resolve a lost response only when the desired change is visible;
      // otherwise classify a proven race or keep the failure ambiguous.
      await advertise();
      const current = advertised.get(name) ?? "";
      if (failure.ambiguous && sha !== expected && current === sha) {
        return;
      }
      throw current !== expected ? ledgerConflict() : error;
    }
    if (sha === "") {
      advertised.delete(name);
    } else {
      advertised.set(name, sha);
    }
  }

  /**
   * Commits content as the whole ledger on baseTree and pushes it leased at parent.
   * @param {string} parent
   * @param {string} baseTree
   * @param {Buffer} content
   * @param {string} message
   * @returns {Promise<string>}
   */
  async function write(parent, baseTree, content, message) {
    if (parent === "") {
      await prepareEmptyRepository();
    }
    const blob = (await git(false, content, "hash-object", "-w", "--stdin")).toString("utf8").trim();
    const entries = baseTree === "" ? [] : await tree(baseTree);
    const logEntry = { mode: "100644", kind: "blob", sha: blob, path: FILE_NAME };
    let replaced = false;
    for (let index = 0; index < entries.length; index++) {
      if (entries[index].path === FILE_NAME) {
        entries[index] = logEntry;
        replaced = true;
      }
    }
    if (!replaced) {
      entries.push(logEntry);
    }
    const input = entries.map(entry => `${entry.mode} ${entry.kind} ${entry.sha}\t${entry.path}\0`).join("");
    const treeSHA = (await git(false, input, "mktree", "-z")).toString("utf8").trim();
    const args = ["commit-tree", treeSHA, ...(parent === "" ? [] : ["-p", parent]), "-F", "-"];
    const sha = (await git(false, message, ...args)).toString("utf8").trim();
    await push(ref, sha, parent);
    return sha;
  }

  /**
   * Deletes a full ref name leased at expected.
   * @param {string} name
   * @param {string} expected
   */
  async function deleteRef(name, expected) {
    await push(name, "", expected);
  }

  try {
    for (const args of [
      ["init", "--bare", "--quiet", "--template="],
      ["check-ref-format", ref],
    ]) {
      execGitFileSync([...base, ...args], { env: baseEnv, timeout: COMMAND_TIMEOUT_MS, maxBuffer: OUTPUT_BYTES, stdio: "ignore" });
    }
  } catch (error) {
    close();
    throw queueError("git_transport_failed", "queue Git initialization failed; check queue credentials and repository access");
  }

  function resetAdvertisement() {
    advertisedOnce = false;
    advertised.clear();
    defaultName = "";
  }

  return { head, read, write, defaultBranch, advertisedRef, deleteRef, close, resetAdvertisement, isCancelled: () => cancelled };
}

/** Lease isolated stores to successive runtimes in one safe-output pass. */
function createGitStorePool() {
  /** @type {Array<{options: Parameters<typeof createGitStore>[0], store: ReturnType<typeof createGitStore>, busy: boolean}>} */
  const entries = [];
  let closed = false;

  /** @param {Parameters<typeof createGitStore>[0]} options */
  function openStore(options) {
    if (closed) throw queueError("git_transport_failed", "queue Git store pool is closed");
    const { host, remote, branch, token, remoteURL } = options;
    let entry = entries.find(({ busy, options: o }) => !busy && o.host === host && o.remote === remote && o.branch === branch && o.token === token && o.remoteURL === remoteURL);
    if (!entry) {
      entry = { options: { ...options }, store: createGitStore(options), busy: false };
      entries.push(entry);
    }
    entry.busy = true;
    const leased = entry;
    return {
      ...leased.store,
      close() {
        if (leased.store.isCancelled()) {
          const index = entries.indexOf(leased);
          if (index >= 0) entries.splice(index, 1);
          leased.store.close();
          return;
        }
        leased.store.resetAdvertisement();
        leased.busy = false;
      },
    };
  }

  function close() {
    closed = true;
    for (const { store } of entries.splice(0)) store.close();
  }

  return { openStore, close };
}

/**
 * Runs git in cwd (a caller's working tree, not the ledger) and returns its
 * stdout; a failure throws the child-process error (status, message).
 * @param {string[]} args
 * @param {{cwd?: string, env?: NodeJS.ProcessEnv}} options
 * @returns {string}
 */
function localGit(args, { cwd, env }) {
  return execGitFileSync(args, { cwd: cwd || undefined, env, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] });
}

module.exports = { createGitStore, createGitStorePool, localGit };
