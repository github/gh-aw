// @ts-check
// @safe-outputs-exempt USE-001 — work-queue runtime module, not a safe-output handler; it raises queueError with the work queue's own stable error codes, so the E001-E010 handler error codes do not apply.
"use strict";

// The job context of the work queue runtime under actions/github-script, and
// the primitives every runtime module shares: bounded file reads, JSONL,
// environment parsing and GitHub calls.

const fs = require("node:fs");
const path = require("node:path");
const { isUtf8 } = require("node:buffer");
const { randomUUID } = require("node:crypto");
const { DEFAULT_BRANCH, LIMITS } = require("./work_queue_schema.cjs");
const { fields, PATTERNS, ENUMS, LIMITS: RUNTIME_LIMITS } = require("./work_queue_runtime_schema.cjs");
const { queueError, plainError, decodeStrict, goJSON, utf8Length } = require("./work_queue_codec.cjs");
const { DECIMAL_PATTERN, REPOSITORY_PATTERN, closed, isBlank, parseSafeInteger, plainObject } = require("./work_queue_validate.cjs");
const { validateActor } = require("./work_queue_request.cjs");
const { expectedGitHubHost } = require("./work_queue_host.cjs");
const { openQueue } = require("./work_queue.cjs");
const { createGitStore } = require("./work_queue_git_store.cjs");
const { observeQueueOperation } = require("./work_queue_telemetry.cjs");
const { resolveWorkQueueRuntime } = require("./aw_context.cjs");
const { getErrorStatus } = require("./error_helpers.cjs");

/** The only pool mode (Go ModeProject). */
const MODE_PROJECT = "project";
/** The REST API version Go sends where it pins one. */
const API_VERSION = "2026-03-10";

/**
 * @typedef {Record<string, string | undefined>} Env
 * @typedef {"missing" | "type" | "size" | "utf8" | "lines"} ReadFailure
 * @typedef {string | ((reason: ReadFailure) => Error)} ReadCode a plain error text, or the error of each failure
 * @typedef {{
 *   version: number,
 *   pending_limit: number,
 *   issues: false | {label: string, title_prefix: string, orphaned_after_days?: number},
 *   effect_scope: string,
 *   workers: string[],
 *   pools: Record<string, {concurrency: number, max_attempts: number, mode?: string, deadline?: number}>,
 *   prune_claim_branches?: boolean,
 * }} Policy
 * @typedef {{request(options: any): Promise<{data: any}>, paginate(options: any): Promise<any[]>, graphql(query: string, variables?: any): Promise<any>}} GitHubClient
 */

/**
 * @param {ReadCode} code
 * @param {ReadFailure} reason
 * @returns {Error}
 */
function readFailure(code, reason) {
  return typeof code === "function" ? code(reason) : plainError(code);
}

/**
 * Reads a regular file of at most limit bytes without blocking on a FIFO.
 * missing "empty" reads an absent file as no bytes; isolated also requires a
 * single-link file that is not a symlink; utf8 rejects malformed UTF-8.
 * @param {string} file
 * @param {{limit: number, code: ReadCode, missing?: "empty", isolated?: boolean, utf8?: boolean}} options
 * @returns {Buffer}
 */
function readBounded(file, { limit, code, missing, isolated = false, utf8 = false }) {
  let fd;
  try {
    fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NONBLOCK | (isolated ? fs.constants.O_NOFOLLOW : 0));
  } catch (error) {
    const errno = /** @type {NodeJS.ErrnoException} */ error.code;
    if (errno === "ENOENT" && missing === "empty") {
      return Buffer.alloc(0);
    }
    if (errno === "ELOOP" && isolated) {
      throw readFailure(code, "type");
    }
    throw error;
  }
  try {
    const info = fs.fstatSync(fd);
    if (!info.isFile() || (isolated && info.nlink !== 1)) {
      throw readFailure(code, "type");
    }
    if (info.size > limit) {
      throw readFailure(code, "size");
    }
    const data = fs.readFileSync(fd);
    if (data.length > limit) {
      throw readFailure(code, "size");
    }
    if (utf8 && !isUtf8(data)) {
      throw readFailure(code, "utf8");
    }
    return data;
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * The strictly decoded nonblank lines of a bounded JSONL file (at most
 * maxLines of them).
 * @param {string} file
 * @param {{limit: number, maxLines?: number, code: ReadCode, missing?: "empty"}} options
 * @returns {unknown[]}
 */
function readJSONL(file, { limit, maxLines = Infinity, code, missing }) {
  const lines = readBounded(file, { limit, code, missing })
    .toString("utf8")
    .split("\n")
    .filter(line => !isBlank(line));
  if (lines.length > maxLines) {
    throw readFailure(code, "lines");
  }
  return lines.map(line => decodeStrict(line));
}

/**
 * Appends one line per value (a string is an encoded line, anything else is
 * written as Go json.Marshal) to file, creating it and its directory; with
 * limit the file must stay within limit bytes. Returns the lines written.
 * @param {string} file
 * @param {unknown[]} values
 * @param {{limit?: number, code?: string}} [options]
 * @returns {number}
 */
function appendJSONL(file, values, { limit, code = "" } = {}) {
  if (values.length === 0) {
    return 0;
  }
  const text = values.map(value => `${typeof value === "string" ? value : goJSON(value)}\n`).join("");
  if (limit !== undefined) {
    let size = 0;
    try {
      size = fs.statSync(file).size;
    } catch {
      // An absent file is empty.
    }
    if (size + Buffer.byteLength(text, "utf8") > limit) {
      throw plainError(code);
    }
  }
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.appendFileSync(file, text, { mode: 0o644 });
  fs.chmodSync(file, 0o644);
  return values.length;
}

/**
 * The strictly decoded JSON of variable name, or undefined when it is unset
 * or empty. With parts the value may instead come in chunks <name>_0.. of
 * <name>_PARTS (label names the configuration in its errors, and an empty
 * complete value is an error). A decoding failure is code's error with
 * message invalid when code is given.
 * @param {Env} env
 * @param {string} name
 * @param {{parts?: number, label?: string, code?: string, invalid?: string}} [options]
 * @returns {unknown}
 */
function jsonEnv(env, name, { parts, label = name, code, invalid = `${name} must be a JSON object` } = {}) {
  const raw = parts === undefined ? env[name] || undefined : chunkedEnv(env, name, parts, label);
  if (raw === undefined) {
    return undefined;
  }
  if (code === undefined) {
    return decodeStrict(raw);
  }
  try {
    return decodeStrict(raw);
  } catch {
    throw queueError(code, invalid);
  }
}

/**
 * @param {Env} env
 * @param {string} name
 * @param {number} parts
 * @param {string} label
 * @returns {string | undefined}
 */
function chunkedEnv(env, name, parts, label) {
  const raw = env[name];
  const count = env[`${name}_PARTS`];
  const chunk = new RegExp(`^${name}_[0-9]+$`);
  const chunks = Object.keys(env).filter(key => env[key] !== undefined && chunk.test(key)).length;
  if (count === undefined) {
    if (chunks > 0) {
      throw plainError(`work-queue: ${label} chunks require ${name}_PARTS`);
    }
    if (raw === undefined) {
      return undefined;
    }
    if (raw === "") {
      throw plainError(`work-queue: protected ${label} configuration must be a nonempty JSON string`);
    }
    return raw;
  }
  if (raw !== undefined) {
    throw plainError(`work-queue: conflicting complete and chunked ${label} configuration`);
  }
  const total = parseSafeInteger(count);
  if (!DECIMAL_PATTERN.test(count) || total === null || total > parts) {
    throw plainError(`work-queue: ${name}_PARTS must be an integer from 1 to ${parts}`);
  }
  if (chunks !== total) {
    throw plainError(`work-queue: missing or extra protected ${label} chunks`);
  }
  let joined = "";
  for (let index = 0; index < total; index++) {
    const part = env[`${name}_${index}`];
    if (!part) {
      throw plainError(`work-queue: missing or invalid protected ${label} chunk ${index}`);
    }
    joined += part;
  }
  return joined;
}

/**
 * The decimal integer of variable name in min..max, or undefined when unset.
 * A value outside that is code's error (a plain error without code) with
 * message, default "<name> must be an integer <min>..<max>".
 * @param {Env} env
 * @param {string} name
 * @param {{min: number, max: number, code?: string, message?: string}} options
 * @returns {number | undefined}
 */
function intEnv(env, name, { min, max, code, message = `${name} must be an integer ${min}..${max}` }) {
  const raw = env[name];
  if (raw === undefined) {
    return undefined;
  }
  const value = /^(?:0|[1-9][0-9]*)$/.test(raw) ? parseSafeInteger(raw) : null;
  if (value === null || value < min || value > max) {
    throw code === undefined ? plainError(message) : queueError(code, message);
  }
  return value;
}

/**
 * One REST call; returns the response data. apiVersion pins
 * X-GitHub-Api-Version where Go sends it.
 * @param {GitHubClient} client
 * @param {string} method
 * @param {string} route a path relative to the API URL
 * @param {{body?: unknown, query?: Record<string, unknown>, apiVersion?: boolean, timeoutMs?: number}} [options]
 * @returns {Promise<any>}
 */
async function rest(client, method, route, { body, query, apiVersion = false, timeoutMs } = {}) {
  try {
    const response = await client.request({
      method,
      url: route,
      ...query,
      data: body,
      headers: apiVersion ? { "X-GitHub-Api-Version": API_VERSION } : undefined,
      ...(timeoutMs === undefined ? {} : { request: { signal: AbortSignal.timeout(timeoutMs) } }),
    });
    return response.data;
  } catch (error) {
    throw apiError(error, method, route, query);
  }
}

/**
 * The Go error of a failed call (github.go httpError / transportError /
 * graphQLError): message text as Go prints it, with `status`, `headers`,
 * `data` (response body) or `errors` attached.
 * @param {unknown} cause
 * @param {string} method
 * @param {string} route
 * @param {Record<string, unknown>} [query]
 * @returns {Error}
 */
function apiError(cause, method, route, query) {
  /** @type {any} */
  const failure = cause;
  const path = query && Object.keys(query).length > 0 ? `${route}?${new URLSearchParams(Object.entries(query).map(([key, value]) => [key, String(value)]))}` : route;
  if (Array.isArray(failure?.errors) && failure.errors.length > 0 && getErrorStatus(cause) === undefined) {
    return Object.assign(new Error(`GraphQL request failed: ${failure.errors[0].message}`), { errors: failure.errors, data: failure.data, cause });
  }
  const status = getErrorStatus(cause);
  if (status === undefined) {
    return Object.assign(new Error(`GitHub API ${method} ${path} failed before a response`), { cause });
  }
  const data = failure?.response?.data;
  const message = data && typeof data === "object" && typeof data.message === "string" ? data.message : "";
  return Object.assign(new Error(`GitHub API ${method} ${path} failed with HTTP ${status}: ${message}`), { status, headers: failure?.response?.headers ?? {}, data, cause });
}

/**
 * Every item of a paginated GET.
 * @param {GitHubClient} client
 * @param {string} route
 * @param {Record<string, unknown>} [query]
 * @returns {Promise<any[]>}
 */
async function paginate(client, route, query) {
  try {
    return await client.paginate({ method: "GET", url: route, ...query });
  } catch (error) {
    throw apiError(error, "GET", route, query);
  }
}

/**
 * One GraphQL query.
 * @param {GitHubClient} client
 * @param {string} query
 * @param {Record<string, unknown>} [variables]
 * @returns {Promise<any>}
 */
async function graphql(client, query, variables) {
  try {
    return await client.graphql(query, variables ?? {});
  } catch (error) {
    throw apiError(error, "POST", "/graphql");
  }
}

/**
 * The HTTP status of a failed call, or undefined.
 * @param {unknown} error
 * @returns {number | undefined}
 */
function httpStatus(error) {
  return getErrorStatus(error);
}

/**
 * @param {unknown} value
 * @param {number} minimum
 * @param {number} maximum
 * @param {string} name
 */
function policyInteger(value, minimum, maximum, name) {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < minimum || value > maximum) {
    throw queueError("policy_invalid", `${name} must be an integer in ${minimum}..${maximum}`);
  }
}

/**
 * The codec's identity check with a byte bound.
 * @param {unknown} value
 * @param {string} name
 * @param {number} maxBytes
 * @returns {string}
 */
function policyIdentity(value, name, maxBytes) {
  if (typeof value !== "string") {
    throw queueError("invalid_unicode", "strings must contain valid Unicode scalar values");
  }
  if (value === "" || utf8Length(value) > maxBytes || /[\x00-\x1f\x7f]/.test(value)) {
    throw queueError("ledger_invalid", `invalid ${name}`);
  }
  return value;
}

/**
 * Validates the decoded compiled v6 policy environment; checks run in a fixed
 * order, so the first failing check determines the error.
 * @param {unknown} value
 * @returns {Policy}
 */
function validatePolicy(value) {
  if (!plainObject(value)) {
    throw queueError("policy_invalid", "work queue policy must be an object");
  }
  if (value.version !== RUNTIME_LIMITS.policyEnvVersion) {
    throw queueError("unsupported_protocol", "work queue policy environment v6 required");
  }
  const shape = fields("PolicyEnv");
  /** @type {any} */
  const policy = closed(value, shape.required, shape.optional, "work queue policy", "policy_invalid");
  policyInteger(policy.pending_limit, 1, LIMITS.maxPendingWork, "pending_limit");
  if (Object.hasOwn(policy, "prune_claim_branches") && typeof policy.prune_claim_branches !== "boolean") {
    throw queueError("policy_invalid", "prune_claim_branches must be a boolean");
  }
  if (policy.issues !== false) {
    const issuesShape = fields("PolicyIssues");
    const issues = closed(policy.issues, issuesShape.required, issuesShape.optional, "work queue issues", "policy_invalid");
    policyIdentity(issues.label, "Issue label", RUNTIME_LIMITS.policyIssueLabelBytes);
    policyIdentity(issues.title_prefix, "Issue title prefix", RUNTIME_LIMITS.policyIssueTitlePrefixBytes);
    if (Object.hasOwn(issues, "orphaned_after_days")) {
      policyInteger(issues.orphaned_after_days, 1, RUNTIME_LIMITS.policyOrphanedAfterDays, "orphaned_after_days");
    }
  }
  if (!REPOSITORY_PATTERN.test(policyIdentity(policy.effect_scope, "effect scope", RUNTIME_LIMITS.policyIdentityBytes))) {
    throw queueError("policy_invalid", "effect_scope must be owner/name");
  }
  const workers = policy.workers;
  if (!Array.isArray(workers) || workers.length === 0 || workers.length > RUNTIME_LIMITS.policyWorkers) {
    throw queueError("policy_invalid", `policy must approve 1..${RUNTIME_LIMITS.policyWorkers} workers`);
  }
  workers.forEach((value, index) => {
    const worker = policyIdentity(value, "worker", RUNTIME_LIMITS.policyIdentityBytes);
    if (!PATTERNS.workerID.test(worker) || worker.includes("..")) {
      throw queueError("policy_invalid", `invalid worker ${worker}`);
    }
    policyIdentity(`.github/workflows/${worker}.lock.yml`, "worker workflow", RUNTIME_LIMITS.policyIdentityBytes);
    if (index > 0 && typeof workers[index - 1] === "string" && workers[index - 1] >= worker) {
      throw queueError("policy_invalid", "workers must be sorted and unique");
    }
  });
  const pools = policy.pools;
  if (!plainObject(pools)) {
    throw queueError("policy_invalid", "pools must be an object");
  }
  const names = Object.keys(pools);
  if (names.length === 0 || names.length > RUNTIME_LIMITS.policyPools) {
    throw queueError("policy_invalid", `policy must define 1..${RUNTIME_LIMITS.policyPools} pools`);
  }
  const poolShape = fields("PolicyPool");
  for (const name of names) {
    policyIdentity(name, "pool", RUNTIME_LIMITS.policyIdentityBytes);
    const pool = closed(pools[name], poolShape.required, poolShape.optional, `pool ${name}`, "policy_invalid");
    if (Object.hasOwn(pool, "mode") && pool.mode !== MODE_PROJECT) {
      throw queueError("policy_invalid", `${name}.mode must be project when set`);
    }
    policyInteger(pool.concurrency, 1, RUNTIME_LIMITS.policyPoolConcurrency, `${name}.concurrency`);
    policyInteger(pool.max_attempts, 1, RUNTIME_LIMITS.policyPoolMaxAttempts, `${name}.max_attempts`);
    if (Object.hasOwn(pool, "deadline")) {
      policyInteger(pool.deadline, 1, LIMITS.deadlineMinutesMax, `${name}.deadline`);
    }
  }
  return policy;
}

/**
 * Whether policy approves worker profile id in pool.
 * @param {Policy | null} policy
 * @param {string} pool
 * @param {string} id
 * @returns {boolean}
 */
function policyAllowsWorker(policy, pool, id) {
  return Boolean(policy && Object.hasOwn(policy.pools, pool) && policy.workers.includes(id));
}

/**
 * The attempt limits of policy.
 * @param {Policy | null} policy
 * @returns {import("./work_queue_plan.cjs").MaxAttempts}
 */
function attemptsOf(policy) {
  return { default: RUNTIME_LIMITS.defaultMaxAttempts, pools: policy ? Object.fromEntries(Object.entries(policy.pools).map(([name, pool]) => [name, pool.max_attempts])) : {} };
}

/**
 * Memoizes a successful result; a failure is recomputed on the next call.
 * @template T
 * @param {() => T} compute
 * @returns {() => T}
 */
function once(compute) {
  /** @type {{value: T} | null} */
  let cached = null;
  return () => {
    if (!cached) {
      cached = { value: compute() };
    }
    return cached.value;
  };
}

/**
 * The runtime of one queue step. Its members read the job environment, the
 * github-script context and clients; ledger access goes through queue(role).
 * openStore replaces the Git transport (tests, a Claim pass's store pool); ledger is a Claim pass's shared last replay.
 * @param {{
 *   core?: any,
 *   context?: any,
 *   getOctokit?: (token: string) => any,
 *   env?: Env,
 *   now?: () => number,
 *   newUUID?: () => string,
 *   openStore?: (options: {remote: string, branch: string, host: string, token: string}) => import("./work_queue_store.cjs").LedgerStore & {close?(): void},
 *   ledger?: {previous: any} | null,
 * }} [options]
 */
function createRuntime({ core = global.core, context = global.context, getOctokit = global.getOctokit, env = process.env, now = Date.now, newUUID = randomUUID, openStore, ledger = null } = {}) {
  /** @type {Map<string, any>} */
  const clients = new Map();
  /** @type {Map<string, ReturnType<typeof openQueue>>} */
  const queues = new Map();
  /**
   * The Git ledger store every role's queue shares: a step fetches and verifies the queue history once.
   * It must hold no per-role or per-actor state; queue(name) passes the actor and options of a role to openQueue.
   * @type {(import("./work_queue_store.cjs").LedgerStore & {close?(): void}) | null}
   */
  let ledgerStore = null;

  /**
   * GITHUB_REPOSITORY as owner and name.
   * @returns {{owner: string, repo: string}}
   */
  const repository = once(() => {
    const text = env.GITHUB_REPOSITORY ?? "";
    const slash = text.indexOf("/");
    const owner = slash < 0 ? "" : text.slice(0, slash);
    const repo = slash < 0 ? "" : text.slice(slash + 1);
    if (owner === "" || repo === "" || repo.includes("/")) {
      throw queueError("request_invalid", "actor requires the repository context");
    }
    return { owner, repo };
  });

  /** The validated GitHub host of GITHUB_SERVER_URL. */
  const host = once(() => expectedGitHubHost(env.GITHUB_SERVER_URL ?? ""));

  /**
   * The token of a purpose: its own variable, else the queue token.
   * @param {"queue" | "dispatch" | "projector"} purpose
   * @returns {string}
   */
  function token(purpose) {
    if (purpose === "dispatch" && env.GH_AW_WORK_QUEUE_DISPATCH_TOKEN) {
      return env.GH_AW_WORK_QUEUE_DISPATCH_TOKEN;
    }
    if (purpose === "projector") {
      if (env.GH_AW_WORK_QUEUE_PROJECTOR_TOKEN) {
        return env.GH_AW_WORK_QUEUE_PROJECTOR_TOKEN;
      }
      if (env.GH_AW_WORK_QUEUE_PROJECTOR_TOKEN_REQUIRED === "true") {
        return "";
      }
    }
    for (const name of ENUMS.QueueTokenVariable) {
      if (env[name]) {
        return env[name] ?? "";
      }
    }
    return "";
  }

  /**
   * The API client of a token purpose, one per token.
   * @param {"queue" | "dispatch" | "projector"} purpose
   * @returns {any}
   */
  function github(purpose) {
    const value = token(purpose);
    if (value === "") {
      throw purpose === "projector" ? queueError("repository_unavailable", "Work queue Issue projection requires a projector token") : queueError("repository_unavailable", "queue Git transport requires a repository token");
    }
    return newGitHub(value);
  }

  /**
   * The API client of a token, one per token.
   * @param {string} value
   * @returns {any}
   */
  function newGitHub(value) {
    if (typeof getOctokit !== "function") {
      throw plainError("work queue GitHub access requires the github-script runtime");
    }
    if (!clients.has(value)) {
      clients.set(value, getOctokit(value));
    }
    return clients.get(value);
  }

  /** GITHUB_RUN_ID, a positive canonical decimal. */
  const runID = once(() => {
    const id = env.GITHUB_RUN_ID ?? "";
    if (parseSafeInteger(id) === null || !DECIMAL_PATTERN.test(id)) {
      throw queueError("request_invalid", "GITHUB_RUN_ID must be a positive decimal integer");
    }
    return id;
  });

  /** GITHUB_RUN_ATTEMPT, a positive decimal. */
  const runAttempt = once(() => {
    const text = env.GITHUB_RUN_ATTEMPT ?? "";
    const attempt = parseSafeInteger(text);
    if (attempt === null || !DECIMAL_PATTERN.test(text)) {
      throw queueError("request_invalid", "GITHUB_RUN_ATTEMPT must be a positive decimal integer");
    }
    return attempt;
  });

  /** @returns {Record<string, any>} the event payload */
  function event() {
    return context?.payload ?? {};
  }

  /** @returns {boolean} */
  function staged() {
    return require("./safe_output_helpers.cjs").isStagedMode();
  }

  /**
   * The compiled policy (GH_AW_WORK_QUEUE_POLICY, possibly chunked), or null when absent.
   * @returns {Policy | null}
   */
  const policy = once(() => {
    const value = jsonEnv(env, "GH_AW_WORK_QUEUE_POLICY", { parts: 256, label: "Policy" });
    return value === undefined ? null : validatePolicy(value);
  });

  /**
   * The resolved work queue role and assignment of this job.
   * @param {{role?: string, requireAssignment?: boolean}} [options]
   */
  function role(options) {
    return resolveWorkQueueRuntime(event(), options);
  }

  /**
   * The publishing actor of role from the job's own context. No API call
   * proves it: write access to the queue branch is the only authority.
   * @param {string} name
   * @returns {Record<string, any>}
   */
  function actor(name) {
    let owner = "";
    let repo = "";
    if (env.GITHUB_REPOSITORY) {
      [owner, repo = ""] = env.GITHUB_REPOSITORY.split("/");
    } else if (plainObject(event().repository)) {
      const record = event().repository;
      owner = typeof record.owner?.login === "string" ? record.owner.login : "";
      repo = typeof record.name === "string" ? record.name : "";
    } else {
      throw plainError("context.repo requires a GITHUB_REPOSITORY environment variable like 'owner/repo'");
    }
    if (owner === "" || repo === "") {
      throw queueError("request_invalid", "actor requires the repository context");
    }
    const full = `${owner}/${repo}`;
    /** @type {Record<string, any>} */
    const record = { role: name, repository: full };
    const prefix = `${full}/`;
    const ref = env.GITHUB_WORKFLOW_REF;
    if (ref !== undefined && ref.length >= prefix.length && ref.slice(0, prefix.length).toLowerCase() === prefix.toLowerCase()) {
      record.workflow = ref.slice(prefix.length).split("@")[0];
    }
    record.run_id = runID();
    record.run_attempt = runAttempt();
    validateActor(record);
    return record;
  }

  /**
   * The queue branch of this repository, publishing as role.
   * @param {string} name
   * @returns {ReturnType<typeof openQueue>}
   */
  function queue(name) {
    const cached = queues.get(name);
    if (cached) {
      return cached;
    }
    const { owner, repo } = repository();
    const remote = `${owner}/${repo}`;
    const publisher = actor(name);
    ledgerStore ??= (openStore ?? createGitStore)({ remote, branch: DEFAULT_BRANCH, host: host(), token: token("queue") });
    const store = ledgerStore;
    const current = policy();
    const opened = openQueue({
      store,
      repository: remote,
      branch: DEFAULT_BRANCH,
      actor: publisher,
      attempts: attemptsOf(current),
      pendingLimit: current ? current.pending_limit : LIMITS.maxPendingWork,
      now,
      observe: (operation, execute) => observeQueueOperation({ env, repository: remote, branch: DEFAULT_BRANCH, operation }, execute),
      info: line => core.info(line),
      debug: line => core.debug(line),
      onPublished: async ({ state, commit, head }) => {
        if (commit) {
          await require("./work_queue_summary.cjs").writeUpdateSummary(runtime, state, commit, head, DEFAULT_BRANCH);
        }
      },
    });
    queues.set(name, opened);
    return opened;
  }

  /** Removes the temporary repository of the opened queues. */
  function close() {
    ledgerStore?.close?.();
    ledgerStore = null;
    queues.clear();
  }

  const runtime = { core, context, env, now, newUUID, repository, host, token, github, newGitHub, runID, runAttempt, event, staged, policy, role, actor, queue, close, ledger };
  return runtime;
}

module.exports = {
  createRuntime,
  validatePolicy,
  attemptsOf,
  policyAllowsWorker,
  readBounded,
  readJSONL,
  appendJSONL,
  jsonEnv,
  intEnv,
  rest,
  paginate,
  graphql,
  httpStatus,
};
