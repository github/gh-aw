// @ts-check
"use strict";
// @safe-outputs-exempt SEC-005 — a Claim adapter's target-repo is the literal repository pkg/workqueue/adapters.go validates ("fixed repository scope"); projection fixes that destination and assertClaimAuthorized enforces the per-Claim profile allowlist before effects.

/**
 * JavaScript seam of the Go work queue runtime (`gh aw work-queue rpc <op>`).
 *
 * Go owns every queue decision: Claim-scope normalization, authorization, the
 * effect gate, resource resolution, adapters, effects-file lines and memory.
 * This module keeps only what must live in the Node process: the per-Claim
 * AsyncLocalStorage state of a safe-output pass, the Octokit proxy that routes
 * each client call through the Go gate before forwarding it, and the transport.
 */

const fs = require("fs");
const path = require("path");
const { promisify } = require("util");
const { execFile, spawnSync } = require("child_process");
const { AsyncLocalStorage } = require("async_hooks");
const { canonical, digest, identity, parseStrictJSON } = require("./strict_json.cjs");
const { ERR_SYSTEM, ERR_WORK_QUEUE_CLAIM_SCOPE, SAFE_OUTPUT_E001 } = require("./error_codes.cjs");
const { normalizeSafeOutputName } = require("./safe_output_names.cjs");
const log = require("./github_request_log.cjs").createRequestLogger("effects");

const RPC_MAX_BUFFER = 256 * 1024 * 1024;
const RPC_TIMEOUT_MS = 120 * 1000;
const READ_METHODS = new Set(["get", "list", "getSarif", "getAnalysis", "getComment", "getCommit", "getRef", "getTree", "getBlob", "getArtifact", "getBranch", "getByUsername", "getWorkflowRun", "getWorkflowRunAttempt", "compareCommits"]);
// Native operations a Claim's git writes may use for one resolved branch.
const GIT_EFFECT_OPERATIONS = Object.freeze(["rest.git.createBlob", "rest.git.createTree", "rest.git.createCommit", "rest.git.createRef", "git.push"]);
// Proof states that suppress a Claim's outputs instead of failing them.
const SUPPRESSED_STATES = new Set(["cancelled", "completed", "failed"]);
/** Safe-output types whose Claim-scoped handler is a native Go effect. */
const CLAIM_EFFECT_KINDS = Object.freeze({ upload_asset: "upload_asset", create_code_scanning_alert: "sarif", upload_code_coverage: "code_coverage" });

/**
 * @typedef {{
 *   assignment: any,
 *   claim_handle: string,
 *   authorize?: (request: Record<string, unknown>) => unknown,
 *   effects?: Array<Record<string, any>>,
 *   staged?: boolean,
 *   github?: any,
 *   snapshot?: Record<string, unknown>,
 * }} ClaimExecution
 */

/** @type {AsyncLocalStorage<ClaimExecution>} */
const claimExecution = new AsyncLocalStorage();
/** @type {AsyncLocalStorage<{identity: Record<string, string>, effects: Array<Record<string, any>>, discarded: boolean}>} */
const claimEffectBatch = new AsyncLocalStorage();
const claimEffectBatches = new WeakMap();
/** @type {AsyncLocalStorage<string>} */
const claimOutputType = new AsyncLocalStorage();
/** @type {AsyncLocalStorage<{identity: Record<string, string>, targets: readonly Record<string, unknown>[], operations: readonly string[]}>} */
const resourceExecution = new AsyncLocalStorage();
/** @type {WeakMap<object, {identity: Record<string, string>, options: Record<string, unknown>}>} */
const claimClients = new WeakMap();
/** Dispatch state of each Claim GraphQL request: "pre_dispatch" until the gate forwards it. @type {WeakMap<object, {dispatch_state: string}>} */
const claimGraphqlRequests = new WeakMap();
/** Validated assignments by canonical text: the frozen assignment and its Claim namespace. */
const assignments = new Map();
/** @type {{key: string, scope: any} | undefined} */
let contextMemo;

const object = value => value !== null && typeof value === "object" && !Array.isArray(value);

/** @param {string} message @param {string} [code] */
function scopeError(message, code = "claim_scope_invalid") {
  return Object.assign(new Error(`${ERR_WORK_QUEUE_CLAIM_SCOPE}: work_queue_claim_scope: ${message}`), { code });
}

// The binary is fixed for the process when this module loads; job steps do not move it.
const LOADED_CLI_PATH = process.env.GH_AW_WORK_QUEUE_CLI || (process.env.RUNNER_TEMP ? path.join(process.env.RUNNER_TEMP, "gh-aw", "gh-aw") : undefined);

function cliPath() {
  const binary = LOADED_CLI_PATH || process.env.GH_AW_WORK_QUEUE_CLI || (process.env.RUNNER_TEMP && path.join(process.env.RUNNER_TEMP, "gh-aw", "gh-aw"));
  if (!binary) throw new Error("Work queue runtime requires the gh-aw binary: set GH_AW_WORK_QUEUE_CLI or RUNNER_TEMP");
  return binary;
}

/** @param {{code?: string, message: string, state?: string, suppressed?: boolean}} failure */
function rpcError(failure) {
  const error = new Error(failure.message);
  if (failure.code) Object.assign(error, { code: failure.code });
  if (failure.state !== undefined) Object.assign(error, { state: failure.state });
  if (failure.suppressed !== undefined) Object.assign(error, { suppressed: failure.suppressed });
  return error;
}

/** @param {string} op @param {string} stdout */
function rpcResult(op, stdout) {
  let response;
  try {
    response = JSON.parse(stdout);
  } catch {
    response = undefined;
  }
  if (response?.ok === true) return response.result;
  if (response?.ok === false && object(response.error) && typeof response.error.message === "string") throw rpcError(response.error);
  throw new Error(`Work queue rpc ${op} returned no valid response`);
}

/** @param {Record<string, string | undefined>} [extra] */
function rpcEnv(extra = {}) {
  return { ...process.env, ...extra };
}

/** @param {string} op @param {unknown} cause */
function checkRpcTimeout(op, cause) {
  if (!cause || typeof cause !== "object") return;
  const code = "code" in cause ? cause.code : undefined;
  // execFile kills the child for both timeouts and output buffer overflows.
  if (code === "ETIMEDOUT" || ("killed" in cause && cause.killed && code !== "ERR_CHILD_PROCESS_STDIO_MAXBUFFER")) {
    throw new Error(`${ERR_SYSTEM}: Work queue rpc ${op} timed out after ${RPC_TIMEOUT_MS} ms`, { cause });
  }
}

/**
 * Run one rpc synchronously (operations without GitHub access).
 * @param {string} op @param {Record<string, unknown>} request
 */
function rpcSync(op, request) {
  const child = spawnSync(cliPath(), ["work-queue", "rpc", op], { input: JSON.stringify(request), env: rpcEnv(), encoding: "utf8", maxBuffer: RPC_MAX_BUFFER, timeout: RPC_TIMEOUT_MS });
  if (child.stderr) process.stderr.write(child.stderr);
  checkRpcTimeout(op, child.error);
  if (child.error) throw new Error(`Work queue rpc ${op} could not run the gh-aw binary: ${child.error.message}`, { cause: child.error });
  if (child.status !== 0) throw new Error(`Work queue rpc ${op} failed (${child.status === null ? `signal ${child.signal}` : `exit ${child.status}`})`);
  return rpcResult(op, child.stdout);
}

const execFileAsync = promisify(execFile);

/** The token of an Octokit client, for the Go child's GitHub requests. @param {any} client */
async function clientToken(client) {
  if (!client || typeof client.auth !== "function") return undefined;
  const auth = await client.auth({ type: "token" });
  return typeof auth?.token === "string" && auth.token ? auth.token : undefined;
}

/**
 * Run one rpc that may reach GitHub; the token comes from `client`.
 * @param {string} op @param {Record<string, unknown>} request
 * @param {{client?: any, env?: Record<string, string | undefined>}} [options]
 */
async function rpcAsync(op, request, { client, env = {} } = {}) {
  const token = await clientToken(client);
  const childEnv = rpcEnv({ ...env, ...(token ? { GH_AW_WORK_QUEUE_TOKEN: token } : {}) });
  const input = JSON.stringify(request);
  // Memory publication rechecks Claim authorization and cannot overwrite a Claim branch.
  /** @type {Record<string, any> | undefined} */
  const adapter = request.adapter && typeof request.adapter === "object" ? request.adapter : undefined;
  const retryPipe =
    op === "effect.execute" &&
    request.kind === "git_tree" &&
    adapter?.mode === "script" &&
    adapter["field-map"]?.files === "files" &&
    typeof adapter["git-tree"]?.["orphan-memory-path"] === "string" &&
    adapter["git-tree"]["orphan-memory-path"].length > 0 &&
    !adapter["git-tree"]?.["pull-request"];
  for (let attempt = 0; ; attempt++) {
    const pending = execFileAsync(cliPath(), ["work-queue", "rpc", op], {
      env: childEnv,
      encoding: "utf8",
      maxBuffer: RPC_MAX_BUFFER,
      timeout: RPC_TIMEOUT_MS,
    });
    /** @type {NodeJS.ErrnoException | undefined} */
    let writeError;
    pending.child.stdin?.once("error", error => {
      writeError = error;
    });
    pending.child.stdin?.end(input);
    let result;
    try {
      result = await pending;
    } catch (error) {
      if (typeof error?.stderr === "string" && error.stderr) process.stderr.write(error.stderr);
      checkRpcTimeout(op, error);
      if (retryPipe && !error?.killed && attempt < 2 && (error?.signal === "SIGPIPE" || (!error?.signal && (error?.code === "EPIPE" || writeError?.code === "EPIPE")))) {
        const delay = 250 * 2 ** attempt;
        await new Promise(resolve => setTimeout(resolve, delay + Math.random() * delay));
        continue;
      }
      throw new Error(`Work queue rpc ${op} failed (${typeof error?.code === "number" ? `exit ${error.code}` : error?.signal ? `signal ${error.signal}` : error?.message})`, { cause: error });
    }
    if (result.stderr) process.stderr.write(result.stderr);
    return rpcResult(op, result.stdout);
  }
}

function freeze(value) {
  if (value && typeof value === "object") {
    for (const nested of Object.values(value)) freeze(nested);
    Object.freeze(value);
  }
  return value;
}

/**
 * Validate an assignment once per process: `{dispatch_id, claims:[one open Claim]}`.
 * @returns {{assignment: any, namespace: string}}
 */
function validatedAssignment(value) {
  const key = canonical(value);
  let entry = assignments.get(key);
  if (!entry) {
    const { namespace } = rpcSync("claim.artifact", { assignment: value });
    entry = { assignment: freeze(JSON.parse(key)), namespace };
    assignments.set(key, entry);
  }
  return entry;
}

function snapshotPath() {
  return process.env.GH_AW_WORK_QUEUE_SNAPSHOT || "/tmp/gh-aw/work-queue.snapshot.json";
}

/**
 * The trusted Claim context of this process from its activation snapshot: null
 * when the queue is disabled or the process is an observer, else
 * `{role, assignment|null, snapshot, identity?, namespace?, work?}`.
 */
function readClaimScopeContext() {
  if (process.env.GH_AW_WORK_QUEUE_ENABLED !== "true") return null;
  const payload = global.context?.payload;
  const filename = snapshotPath();
  let stat;
  try {
    stat = fs.lstatSync(filename);
  } catch {
    stat = undefined;
  }
  const key = JSON.stringify([
    process.env.GH_AW_WORK_QUEUE_ROLE ?? null,
    filename,
    stat ? [stat.ino, stat.size, stat.mtimeMs] : null,
    process.env.GITHUB_EVENT_PATH ?? null,
    payload === undefined ? null : [payload?.inputs ?? null, payload?.client_payload ?? null],
  ]);
  if (contextMemo?.key === key) return contextMemo.scope;
  const result = rpcSync("claim.context", payload === undefined ? {} : { payload });
  const scope = Object.hasOwn(result, "scope") ? null : freeze({ ...result });
  if (scope?.assignment) assignments.set(canonical(scope.assignment), { assignment: scope.assignment, namespace: scope.namespace });
  contextMemo = { key, scope };
  return scope;
}

/** The execution's (or the snapshot's) normalization scope for claim.normalize. */
function normalizationScope(execution) {
  if (execution) return { assignment: execution.assignment, snapshot: { sha: null, empty_log: false, worker_null: false } };
  const scope = readClaimScopeContext();
  return scope ? { assignment: scope.assignment, snapshot: scope.snapshot } : {};
}

/** @param {any} message */
function withNormalizedType(message) {
  if (message && typeof message.type === "string") {
    const type = normalizeSafeOutputName(message.type);
    if (type !== message.type) return { ...message, type };
  }
  return message;
}

// Claim-scope fields whose mere presence matters: an own undefined value must
// survive JSON encoding (as null) so Go rejects it as JavaScript did.
const SCOPE_FIELDS = ["claim_handle", "claim_id", "work_id", "work_queue_claim", "work_queue_assignment", "assignment", "run_id", "run_attempt", "authorized"];

/** @param {any} message */
function encodableMessage(message) {
  if (!object(message) || !SCOPE_FIELDS.some(field => Object.hasOwn(message, field) && message[field] === undefined)) return message;
  return Object.fromEntries(Object.entries(message).map(([key, value]) => [key, value === undefined && SCOPE_FIELDS.includes(key) ? null : value]));
}

/**
 * Normalize messages against the trusted Claim scope in one rpc. Each item is
 * `{ok:true, message}` or `{ok:false, error}`.
 * @param {any[]} messages
 * @param {{assignment?: any}} [options] an explicit assignment instead of the process scope
 * @returns {Array<{ok: true, message: any} | {ok: false, error: Error & {code?: string}}>}
 */
function normalizeRuntimeMessages(messages, options = {}) {
  const execution = claimExecution.getStore();
  if (!Object.hasOwn(options, "assignment") && !execution && process.env.GH_AW_WORK_QUEUE_ENABLED !== "true") return messages.map(message => ({ ok: true, message: withNormalizedType(message) }));
  if (!messages.length) return [];
  const scope = Object.hasOwn(options, "assignment") ? { assignment: options.assignment, snapshot: { sha: null, empty_log: false, worker_null: false } } : normalizationScope(execution);
  const { items } = rpcSync("claim.normalize", {
    ...scope,
    ...(execution?.claim_handle ? { current_handle: execution.claim_handle } : {}),
    messages: messages.map(encodableMessage),
  });
  return items.map(item => (item.ok ? { ok: true, message: item.message } : { ok: false, error: Object.assign(new Error(item.message), item.code ? { code: item.code } : {}) }));
}

/** @param {any} message */
function normalizeRuntimeMessage(message) {
  const [item] = normalizeRuntimeMessages([message]);
  if (!item.ok) throw item.error;
  return item.message;
}

/** @param {any} message @param {any} assignment */
function normalizeClaimScope(message, assignment) {
  if (!object(message)) throw scopeError("safe-output message must be an object");
  const [item] = normalizeRuntimeMessages([message], { assignment });
  if (!item.ok) throw item.error;
  return item.message;
}

/** Whether a Work payload's effect_contract forbids resource writes. */
function writesProhibited(work) {
  const contract = work?.effect_contract;
  return object(contract) && (contract.kind === "none" || contract.no_writes === true);
}

/** The decision of assertClaimAuthorized on an injected authorizer's proof. */
function checkClaimProof(proof, handle) {
  if (proof?.suppressed !== undefined && typeof proof.suppressed !== "boolean") throw scopeError("trusted per-Claim proof has an invalid suppression flag");
  if (proof?.suppressed === true && !SUPPRESSED_STATES.has(proof.state)) throw scopeError("trusted per-Claim proof cannot suppress an open Claim");
  if (proof?.authorized === true && proof.suppressed === true) throw scopeError("trusted per-Claim proof cannot authorize a suppressed Claim");
  if (proof?.claim_handle === handle && proof.authorized === false) {
    const reasons = {
      cancelled: ["Claim was cancelled; scoped outputs are suppressed", "claim_cancelled"],
      completed: ["Claim already completed; scoped effects cannot be replayed", "claim_already_settled"],
      failed: ["Claim finish intent is not completed; scoped effects are suppressed", "claim_failed"],
    };
    const [reason, code] = reasons[proof.state] || ["same-Claim run binding is not authorized: the Claim is not open and bound to this run attempt", "claim_not_authorized"];
    throw Object.assign(scopeError(reason, code), { state: proof.state, suppressed: proof.suppressed === true });
  }
  if (!proof || proof.authorized !== true || proof.claim_handle !== handle) throw scopeError("same-Claim ownership, run binding, or repository scope is not authorized");
}

/** The client whose token the Go child uses for this execution's GitHub reads. */
function executionClient(execution = claimExecution.getStore()) {
  return execution?.github || global.github;
}

/**
 * The Go authorizer: the Claim is open, its Dispatch is bound to this run attempt,
 * the policy still routes its pool to this worker, every target repository equals
 * the profile's effect scope and, unless `requireCompletion` is false, its finish
 * intent is completed. A denial throws with `code`, `state` and `suppressed`.
 * @param {{assignment: unknown, message: unknown, resource?: unknown, effect?: boolean, requireCompletion?: boolean, staged?: boolean, github?: unknown}} request
 */
async function authorizeWorkerClaim(request) {
  return rpcAsync(
    "claim.authorize",
    {
      assignment: request.assignment,
      message: request.message,
      ...(request.resource === undefined ? {} : { resource: request.resource }),
      effect: request.effect === true,
      require_completion: request.requireCompletion !== false,
      staged: request.staged === true,
    },
    { client: request.github || executionClient() }
  );
}

/**
 * Authorize a Claim-scoped output or effect. An injected `authorize` (option or
 * execution) receives the scoped request and returns a proof; otherwise Go decides.
 * @template {Record<string, unknown>} Message
 * @param {Message} message
 * @param {{authorize?: (request: Record<string, unknown>) => unknown, github?: unknown, context?: unknown, effect?: boolean, resource?: object, requireCompletion?: boolean}} [options]
 */
async function assertClaimAuthorized(message, options = {}) {
  const normalized = normalizeRuntimeMessage(message);
  const execution = claimExecution.getStore();
  const scope = execution || readClaimScopeContext();
  if (!scope?.assignment) return normalized;
  const authorize = options.authorize || execution?.authorize;
  if (!authorize) {
    await authorizeWorkerClaim({
      assignment: scope.assignment,
      message: normalized,
      resource: options.resource,
      effect: options.effect,
      requireCompletion: options.requireCompletion,
      staged: execution?.staged,
      github: options.github || executionClient(execution),
    });
    return normalized;
  }
  if (options.effect === true) {
    if (process.env.GH_AW_SAFE_OUTPUTS_STAGED === "true" || execution?.staged === true) {
      console.log("🎭 Staged Mode Preview — blocking resource effects for read-only Claim preview");
      throw scopeError("read-only Claim preview cannot perform resource effects");
    }
    if (writesProhibited(scope.assignment.claims[0].work)) throw scopeError("Work effect_contract prohibits resource writes");
    if (options.resource === undefined) throw scopeError("resource effects require an independently resolved target");
  }
  const proof = await authorize({
    github: options.github || global.github,
    context: options.context || global.context,
    assignment: scope.assignment,
    claim_handle: normalized.claim_handle,
    message: normalized,
    ...(options.resource === undefined ? {} : { resource: options.resource }),
    requireCompletion: options.requireCompletion !== false,
  });
  checkClaimProof(proof, normalized.claim_handle);
  return normalized;
}

/**
 * Run `callback` in the trusted per-Claim execution of `scope.claim_handle`.
 * @template T
 * @param {ClaimExecution} scope
 * @param {() => T} callback
 * @returns {T}
 */
function withClaimExecution(scope, callback) {
  const { assignment } = validatedAssignment(scope.assignment);
  if (assignment.claims[0].handle !== scope.claim_handle) throw scopeError("execution context has a foreign Claim");
  const existing = claimExecution.getStore();
  if (existing && (existing.claim_handle !== scope.claim_handle || canonical(existing.assignment) !== canonical(assignment))) {
    throw scopeError("nested execution cannot replace its original assignment or Claim context");
  }
  return claimExecution.run({ ...scope, assignment }, callback);
}

function currentClaimHandle() {
  return claimExecution.getStore()?.claim_handle;
}

function currentClaimAssignment() {
  return claimExecution.getStore()?.assignment;
}

/**
 * The immutable identity of a Claim of the current (or supplied) assignment.
 * @param {string | undefined} handle @param {unknown} [suppliedAssignment]
 */
function claimIdentity(handle, suppliedAssignment) {
  identity(handle, "claim_handle");
  const assignment = suppliedAssignment === undefined ? currentClaimAssignment() || readClaimScopeContext()?.assignment : validatedAssignment(suppliedAssignment).assignment;
  if (!assignment) throw scopeError("Claim identity requires its original assignment");
  const [member] = assignment.claims;
  if (member.handle !== handle) throw scopeError("Claim identity is foreign to its original assignment");
  return Object.freeze({ dispatch_id: assignment.dispatch_id, claim_id: member.claim_id, work_id: member.work_id, claim_handle: member.handle });
}

function assertClaimIdentity(expected) {
  if (canonical(claimIdentity(currentClaimHandle())) !== canonical(expected)) throw scopeError("factory cannot escape its original immutable Claim identity");
}

/** The assignment a Claim identity was taken from. */
function identityAssignment(handle, suppliedAssignment) {
  claimIdentity(handle, suppliedAssignment);
  return suppliedAssignment === undefined ? currentClaimAssignment() || readClaimScopeContext()?.assignment : suppliedAssignment;
}

/** The Claim's private artifact directory under `base`. @param {string} base @param {string | undefined} handle @param {unknown} [assignment] */
function claimArtifactPath(base, handle, assignment) {
  return path.join(base, "claims", validatedAssignment(identityAssignment(handle, assignment)).namespace);
}

/** @param {string} directory */
function assertClaimArtifactDirectory(directory) {
  rpcSync("claim.artifact", { assignment: identityAssignment(currentClaimHandle()), check_dir: directory });
  return path.resolve(directory);
}

/** @param {string} filename @param {string} directory */
function assertClaimArtifactFile(filename, directory) {
  rpcSync("claim.artifact", { assignment: identityAssignment(currentClaimHandle()), check_dir: directory, check_file: filename });
}

/** The Claim-private path of an artifact file inside a Claim execution. @param {string} filename */
function scopedArtifactFilename(filename) {
  const handle = currentClaimHandle();
  return handle ? path.join(claimArtifactPath(path.dirname(filename), handle), path.basename(filename)) : filename;
}

/**
 * Run one safe-output invocation with its type attached to the Claim effects it records.
 * @template T
 * @param {string} type
 * @param {() => T} callback
 * @returns {T}
 */
function withClaimOutputType(type, callback) {
  return claimOutputType.run(type, callback);
}

/** Request fields every per-Claim effect rpc carries. */
function executionRequest() {
  const execution = claimExecution.getStore();
  if (!execution) throw scopeError("Claim effects require a trusted per-Claim execution context");
  const outputType = claimOutputType.getStore();
  return { assignment: execution.assignment, staged: execution.staged === true, ...(outputType ? { output_type: outputType } : {}) };
}

/**
 * @template T
 * @param {readonly Record<string, unknown>[]} targets @param {readonly string[]} operations @param {() => T | Promise<T>} callback
 */
async function withResourceTargets(targets, operations, callback) {
  const scope = freeze({ identity: claimIdentity(currentClaimHandle()), targets: [...targets], operations: [...operations] });
  return resourceExecution.run(scope, async () => callback());
}

/**
 * Authorize a compiled adapter's concrete targets, then run `callback` with them
 * bound to their native operations.
 * @template T
 * @param {ReadonlyArray<Record<string, unknown>>} resources
 * @param {readonly string[]} operations
 * @param {() => T | Promise<T>} callback
 * @returns {Promise<T>}
 */
async function withClaimResourceEffects(resources, operations, callback) {
  const { targets } = await rpcAsync("effect.resources", { ...executionRequest(), resources, operations }, { client: executionClient() });
  return withResourceTargets(targets, operations, callback);
}

/** @param {string} operation */
function currentClaimResourceEffects(operation) {
  const scope = resourceExecution.getStore();
  if (!scope || !scope.operations.includes(operation)) return null;
  assertClaimIdentity(scope.identity);
  return scope.targets;
}

/** Append one attempt to the current execution's inventory and batch. */
function inventory(attempt) {
  const execution = claimExecution.getStore();
  if (!execution || !Array.isArray(execution.effects)) return null;
  execution.effects.push(attempt);
  const batch = claimEffectBatch.getStore();
  if (batch) {
    if (canonical(batch.identity) !== canonical(claimIdentity(execution.claim_handle))) throw scopeError("Claim effect batch escaped its original Claim context");
    batch.effects.push(attempt);
  }
  return attempt;
}

/**
 * Record one attempted resource effect in the current Claim's inventory; the handler
 * manager appends the succeeded ones to the effects file after the Claim's pass.
 * @returns {Record<string, any> | null}
 */
function recordClaimEffect(effect) {
  const execution = claimExecution.getStore();
  if (!execution || !Array.isArray(execution.effects)) return null;
  const outputType = claimOutputType.getStore();
  return inventory({ ...effect, ...(outputType ? { output_type: outputType } : {}), ...claimIdentity(execution.claim_handle) });
}

/**
 * Complete the single unknown effect whose remote outcome was verified by read-only evidence.
 * @param {string} kind
 * @param {(effect: any) => boolean} matches
 * @param {Record<string, unknown>} fields
 * @returns {number | null} The number reconciled, or null outside a Claim execution.
 */
function reconcileClaimEffect(kind, matches, fields) {
  const execution = claimExecution.getStore();
  if (!execution || !Array.isArray(execution.effects)) return null;
  const matching = execution.effects.filter(effect => effect.kind === kind && effect.outcome === "unknown" && matches(effect));
  if (matching.length !== 1) return 0;
  Object.assign(matching[0], fields);
  return 1;
}

function createClaimEffectBatch() {
  const execution = claimExecution.getStore();
  if (!execution || !Array.isArray(execution.effects)) return null;
  const batch = Object.freeze({});
  claimEffectBatches.set(batch, { identity: claimIdentity(execution.claim_handle), effects: [], discarded: false });
  return batch;
}

function withClaimEffectBatch(batch, callback) {
  if (batch === null) return callback();
  const state = batch && typeof batch === "object" ? claimEffectBatches.get(batch) : undefined;
  const execution = claimExecution.getStore();
  if (!state || !execution || state.discarded || canonical(state.identity) !== canonical(claimIdentity(execution.claim_handle))) {
    throw scopeError("Claim effect batch is unavailable or belongs to another Claim");
  }
  return claimEffectBatch.run(state, callback);
}

function discardClaimEffectBatch(batch) {
  if (batch === null) return 0;
  const state = batch && typeof batch === "object" ? claimEffectBatches.get(batch) : undefined;
  const execution = claimExecution.getStore();
  if (!state || !execution || !execution.effects || canonical(state.identity) !== canonical(claimIdentity(execution.claim_handle))) {
    throw scopeError("Claim effect batch cannot be discarded outside its original open Claim");
  }
  const discarded = new Set(state.effects);
  if (state.effects.some(effect => !execution.effects?.includes(effect))) throw scopeError("Claim effect batch is not present in the original write inventory");
  for (let index = execution.effects.length - 1; index >= 0; index--) {
    if (discarded.has(execution.effects[index])) execution.effects.splice(index, 1);
  }
  state.discarded = true;
  return discarded.size;
}

/**
 * Append a Claim's succeeded effects to the effects file the finish step folds into
 * its Completion. Returns the lines written.
 * @param {ReadonlyArray<Record<string, any>>} effects
 * @param {string} [filename]
 */
function appendClaimEffects(effects, filename) {
  if (!effects.some(effect => effect.outcome === "succeeded")) return 0;
  return rpcSync("effect.append", { effects, ...(filename === undefined ? {} : { file: filename }) }).lines;
}

/** @param {unknown} value @returns {Record<string, unknown>} */
function requestObject(value) {
  if (value === undefined) return {};
  if (!value || typeof value !== "object" || Array.isArray(value)) throw new Error("Claim transport requires resolved object parameters");
  return Object.fromEntries(Object.entries(value));
}

/** @param {string} value @param {string | URL} [base] */
function nativeUrl(value, base) {
  try {
    return new URL(value, base);
  } catch (cause) {
    throw new Error("Claim API target is not a valid URL", { cause });
  }
}

/** @param {unknown} value @returns {unknown} */
function snapshotBody(value) {
  if (value === undefined || value === "") return undefined;
  if (typeof value === "string") return parseStrictJSON(value);
  if (!value || typeof value !== "object" || value instanceof Uint8Array) throw new Error("Claim effects require a resolved JSON request body");
  return parseStrictJSON(JSON.stringify(value));
}

/**
 * The resolved wire request of a native Octokit call, and the arguments that
 * forward exactly that request after the gate.
 * @param {any} target @param {unknown[]} args @param {string} [fallbackRoute]
 */
function requestSnapshot(target, args, fallbackRoute = "") {
  const endpoint = target.endpoint;
  const defaults = endpoint?.DEFAULTS || {};
  const supplied = requestObject(typeof args[0] === "string" ? args[1] : args[0]);
  const merge = endpoint?.merge;
  const parse = endpoint?.parse;
  const native = typeof merge === "function" && typeof parse === "function";
  const merged = native ? merge(...args) : { ...defaults, ...supplied };
  const route = merged.url || (typeof args[0] === "string" ? args[0] : defaults.url || fallbackRoute);
  const method = String(merged.method || (typeof args[0] === "string" ? args[0].match(/^([A-Z]+)\s/)?.[1] : undefined) || defaults.method || "POST").toUpperCase();
  const parsed = native ? parse(merged) : { url: String(route), method, body: Object.hasOwn(merged, "data") ? merged.data : supplied, headers: merged.headers };
  const body = snapshotBody(parsed.body);
  const fields = body && typeof body === "object" && !Array.isArray(body) ? requestObject(body) : {};
  const parameters = { ...merged };
  for (const field of ["branch", "ref", "path", "tree", "head", "head_repo"]) delete parameters[field];
  Object.assign(parameters, fields);
  // Forward the same resolved wire payload after authorization, even if SDK
  // defaults change during a native read or Claim authorization callback.
  const forwarded = native ? [{ ...merged, ...fields, url: parsed.url, method: parsed.method, headers: parsed.headers, data: body === undefined ? "" : JSON.stringify(body) }] : args;
  return { route: parsed.url, method: String(parsed.method).toUpperCase(), parameters, body, forwarded, native };
}

/** @param {any} target @param {unknown[]} args */
function graphRequestSnapshot(target, args) {
  const source = typeof args[0] === "string" ? { query: args[0], ...requestObject(args[1]) } : requestObject(args[0]);
  if (typeof source.query !== "string") throw new Error("Claim GraphQL request has no explicit operation");
  const transport = new Set(["method", "baseUrl", "url", "headers", "request", "query", "mediaType", "operationName"]);
  /** @type {Record<string, unknown> & {variables: Record<string, unknown>}} */
  const options = { variables: {} };
  for (const [key, value] of Object.entries(source)) {
    if (transport.has(key)) options[key] = value;
    else options.variables[key] = value;
  }
  const snapshot = requestSnapshot(target, [options], "/graphql");
  const approved = nativeUrl(process.env.GITHUB_API_URL || "https://api.github.com");
  const actual = nativeUrl(snapshot.route, approved);
  if (actual.origin !== approved.origin || actual.pathname !== `${approved.pathname.replace(/\/$/, "")}/graphql` || actual.search || actual.hash || snapshot.method !== "POST")
    throw new Error("Claim GraphQL clients require the approved GraphQL transport");
  const body = requestObject(snapshot.body);
  if (body.query !== source.query || canonical(requestObject(body.variables)) !== canonical(options.variables)) throw new Error("Claim GraphQL defaults cannot override the authorized operation or variables");
  if (snapshot.native && typeof target.defaults !== "function") throw new Error("Claim GraphQL transport cannot pin its resolved request body");
  const forwardedTarget =
    snapshot.native && typeof target.defaults === "function" ? target.defaults({ url: actual.href, method: "POST", headers: snapshot.parameters.headers, request: snapshot.parameters.request, data: JSON.stringify(body) }) : target;
  return { query: source.query, variables: options.variables, target: forwardedTarget };
}

/** Request parameters for the gate: JSON fields only (signals and hooks are local). */
function gateParameters(parameters, defaults) {
  const value = JSON.parse(JSON.stringify(requestObject(parameters)));
  if (value.baseUrl === undefined && typeof defaults?.baseUrl === "string") value.baseUrl = defaults.baseUrl;
  return value;
}

/** The compiled adapter targets bound to one of a REST call's native operations. */
function compiledResources(names, method, route, url) {
  const scope = resourceExecution.getStore();
  if (!scope) return undefined;
  const strip = value => String(value).replace(/^[A-Z]+\s+/, "");
  const operation = [names.join("."), `request:${method} ${strip(route)}`, `request:${method} ${strip(url)}`].find(candidate => scope.operations.includes(candidate));
  return operation === undefined ? undefined : currentClaimResourceEffects(operation) || undefined;
}

/**
 * Route every call of an Octokit client through the Go effect gate: reads pass,
 * writes are resolved, authorized and recorded before the pinned request runs.
 * @template {object} Client
 * @param {Client} client
 * @param {{claim_handle: string, targetRepository?: string, signal?: AbortSignal, authorizeGithub?: object}} options
 * @returns {Client}
 */
function wrapClaimEffectClient(client, options) {
  const factoryIdentity = claimIdentity(options.claim_handle);
  const existing = claimClients.get(client);
  if (existing && Object.keys(options).every(key => existing.options[key] === Reflect.get(options, key))) {
    assertClaimIdentity(existing.identity);
    return client;
  }
  const cache = new WeakMap();
  const checkContext = () => {
    if (currentClaimHandle() !== options.claim_handle) throw new Error("GitHub effect client cannot escape its trusted Claim context");
    assertClaimIdentity(factoryIdentity);
  };
  const read = (target, receiver, args) => {
    const signal = options.signal;
    if (!signal) return Reflect.apply(target, receiver, args);
    signal.throwIfAborted();
    const index = typeof args[0] === "string" || typeof args[0] === "function" ? 1 : 0;
    const scopedArgs = [...args];
    if (typeof scopedArgs[index] === "function") scopedArgs.splice(index, 0, {});
    const parameters = scopedArgs[index] || {};
    scopedArgs[index] = { ...parameters, request: { ...parameters.request, signal } };
    const result = Reflect.apply(target, receiver, scopedArgs);
    if (result && typeof result.then === "function")
      return result.then(value => {
        signal.throwIfAborted();
        return value;
      });
    return result;
  };
  /** @param {Record<string, unknown>} request */
  const gate = request => {
    checkContext();
    return rpcAsync("effect.gate", { ...executionRequest(), ...(options.targetRepository ? { target_repository: options.targetRepository } : {}), ...request }, { client: options.authorizeGithub || executionClient() || client });
  };
  /** @param {any} target @param {any} receiver @param {any[]} args @param {Record<string, any>} record @param {(effect: Record<string, any>, response: any) => void} complete @param {{dispatch_state: string}} [requestState] */
  const forward = async (target, receiver, args, record, complete, requestState) => {
    log.debug("effect.mutate.start", { graphql: record.kind === "graphql" });
    const effect = recordClaimEffect({ ...record, outcome: "unknown" });
    let response;
    try {
      if (requestState) requestState.dispatch_state = "dispatched";
      response = await Reflect.apply(target, receiver, args);
    } catch (error) {
      log.failure("effect.mutate.failed", error);
      throw error;
    }
    if (effect) complete(effect, response);
    log.debug("effect.mutate.complete", { recorded: !!effect });
    return response;
  };
  const wrap = (value, names, owner = undefined) => {
    if (!value || !["object", "function"].includes(typeof value)) return value;
    if (cache.has(value)) return cache.get(value);
    const facade = typeof value === "function" ? function () {} : {};
    const proxy = new Proxy(facade, {
      ownKeys() {
        return [...new Set([...Reflect.ownKeys(facade), ...Reflect.ownKeys(value)])];
      },
      getOwnPropertyDescriptor(_target, key) {
        const invariant = Reflect.getOwnPropertyDescriptor(facade, key);
        if (invariant && !invariant.configurable) return invariant;
        const descriptor = Reflect.getOwnPropertyDescriptor(value, key);
        if (!descriptor) return invariant;
        if ("value" in descriptor) return { ...descriptor, value: wrap(descriptor.value, [...names, String(key)], value), configurable: true };
        return { ...descriptor, get: () => wrap(Reflect.get(value, key, value), [...names, String(key)], value), configurable: true };
      },
      has(_target, key) {
        return key in value;
      },
      get(_target, key) {
        if (typeof value === "function") {
          if (key === "call") return (_receiver, ...args) => Reflect.apply(proxy, undefined, args);
          if (key === "apply") return (_receiver, args) => Reflect.apply(proxy, undefined, args || []);
          if (key === "bind")
            return (_receiver, ...bound) =>
              (...args) =>
                Reflect.apply(proxy, undefined, [...bound, ...args]);
        }
        const nested = Reflect.get(value, key, value);
        return wrap(nested, [...names, String(key)], value);
      },
      apply(_target, receiver, args) {
        const target = value;
        receiver = owner || receiver;
        checkContext();
        const name = names[names.length - 1];
        if (name === "defaults") return wrap(Reflect.apply(target, receiver, args), names.slice(0, -1));
        if (names[0] === "paginate") {
          const metadata = typeof args[0] === "function" ? args[0].endpoint?.DEFAULTS : args[0];
          const method = typeof metadata === "string" ? metadata.match(/^([A-Z]+)\s/)?.[1] : metadata?.method;
          if (method !== "GET" || (args[1]?.method && String(args[1].method).toUpperCase() !== "GET")) throw new Error("Claim effect clients only paginate explicit read endpoints");
          const route = String(args[1]?.url || (typeof metadata === "string" ? metadata : metadata?.url) || "");
          return gate({ protocol: "rest", names, method, url: route, route, params: gateParameters(args[1], typeof metadata === "object" ? metadata : {}) }).then(() => read(target, receiver, args));
        }
        if (names.includes("graphql")) {
          const query = typeof args[0] === "string" ? args[0] : args[0]?.query;
          const variables = typeof args[0] === "string" ? args[1] || {} : args[0] || {};
          if (typeof query !== "string") throw new Error("Claim GraphQL request has no explicit operation");
          if (typeof args[0] === "string" && Object.prototype.hasOwnProperty.call(variables, "query")) throw new Error("Claim GraphQL variables cannot override the authorized operation");
          const immutableArgs = structuredClone(args);
          const snapshot = graphRequestSnapshot(target, immutableArgs);
          const requestState = { dispatch_state: "pre_dispatch" };
          const request = gate({ protocol: "graphql", names, method: "POST", url: "/graphql", query, variables: snapshot.variables }).then(decision => {
            if (decision.kind !== "write") {
              requestState.dispatch_state = "dispatched";
              return read(snapshot.target, receiver, immutableArgs);
            }
            return forward(
              snapshot.target,
              receiver,
              immutableArgs,
              decision.record,
              (effect, response) => {
                effect.id = digest({ query, variables: snapshot.variables, response });
                effect.outcome = "succeeded";
                if (decision.record.operation === "createCommitOnBranch" && typeof response?.createCommitOnBranch?.commit?.oid === "string") effect.commit = response.createCommitOnBranch.commit.oid;
              },
              requestState
            );
          });
          claimGraphqlRequests.set(request, requestState);
          return request;
        }
        if (names[0] === "rest" || names[0] === "request") {
          const parameters = typeof args[0] === "string" ? args[1] || {} : args[0] || {};
          const defaults = target.endpoint?.DEFAULTS || {};
          const route = parameters.url || (typeof args[0] === "string" ? args[0] : defaults.url || "");
          const explicitMethod = typeof args[0] === "string" ? args[0].match(/^([A-Z]+)\s/)?.[1] : undefined;
          const method = String(parameters.method || explicitMethod || defaults.method || (READ_METHODS.has(name) ? "GET" : "POST")).toUpperCase();
          if (["GET", "HEAD", "OPTIONS"].includes(method)) {
            return gate({ protocol: "rest", names, method, url: String(route), route: String(route), params: gateParameters(parameters, defaults) }).then(() => read(target, receiver, args));
          }
          const immutableArgs = structuredClone(args);
          const snapshot = requestSnapshot(target, immutableArgs);
          const resources = compiledResources(names, snapshot.method, route, snapshot.route);
          return gate({
            protocol: "rest",
            names,
            method: snapshot.method,
            url: snapshot.route,
            route: String(route),
            params: gateParameters(snapshot.parameters, defaults),
            ...(snapshot.body === undefined ? {} : { body: snapshot.body }),
            ...(resources ? { compiled_resources: resources } : {}),
          }).then(decision =>
            forward(target, receiver, snapshot.forwarded, { ...decision.record, expected: decision.record.expected ?? {} }, (effect, response) => {
              const data = response?.data;
              effect.outcome = "succeeded";
              if (data?.number) effect.number = data.number;
              if (data?.id) effect.id = String(data.id);
              if (effect.kind.startsWith("git_") && (data?.sha || data?.object?.sha)) effect.id = String(data.sha || data.object.sha);
            })
          );
        }
        return Reflect.apply(target, receiver, args);
      },
    });
    cache.set(value, proxy);
    return proxy;
  };
  const wrapped = wrap(client, []);
  claimClients.set(wrapped, { identity: factoryIdentity, options: { ...options } });
  return wrapped;
}

/**
 * Run `callback` with `global.github` and `global.getOctokit` routed through the gate.
 * @template T
 * @param {{claim_handle: string, targetRepository?: string, signal?: AbortSignal, authorizeGithub?: object}} options
 * @param {() => Promise<T>} callback
 */
async function withClaimEffectClients(options, callback) {
  const github = global.github;
  const getOctokit = global.getOctokit;
  global.github = wrapClaimEffectClient(github, options);
  if (typeof getOctokit === "function") global.getOctokit = (...args) => wrapClaimEffectClient(getOctokit(...args), options);
  try {
    return await callback();
  } finally {
    global.github = github;
    global.getOctokit = getOctokit;
  }
}

/**
 * The dispatch state of a GraphQL request a Claim effect client returned, or null
 * for any other value: `pre_dispatch` while the gate has not forwarded it.
 * @param {unknown} request
 * @returns {{dispatch_state: string} | null}
 */
function claimGraphqlRequestState(request) {
  if (!request || (typeof request !== "object" && typeof request !== "function")) return null;
  return claimGraphqlRequests.get(request) || null;
}

/** Whether `client` is a Claim effect client (wrapClaimEffectClient). @param {unknown} client */
function isClaimEffectClient(client) {
  return client !== null && typeof client === "object" && claimClients.has(client);
}

/** Effects a Go handler recorded, added to the current inventory. @param {Array<Record<string, any>>} effects */
function inventoryEffects(effects) {
  for (const effect of effects) inventory(effect);
}

/**
 * Bind a branch's git writes to the Claim: authorize the branch and its paths,
 * then run `callback` with them bound to the native git operations.
 * @template T
 * @param {{github?: object, repository: string, branch: string, paths?: string[]}} options
 * @param {() => T | Promise<T>} callback
 */
async function withGitClaimEffects(options, callback) {
  if (!currentClaimHandle() && !readClaimScopeContext()) return callback();
  const git = { repository: options.repository, branch: options.branch, paths: options.paths ?? [] };
  const { targets } = await rpcAsync("effect.resources", { ...executionRequest(), git }, { client: options.github || executionClient() });
  return withResourceTargets(targets, GIT_EFFECT_OPERATIONS, callback);
}

/**
 * Authorize every repository a `git push` to `remote` reaches for this Claim.
 * @param {{remote?: string, cwd?: string, branch: string, gitAuthEnv?: NodeJS.ProcessEnv, github?: object}} options
 */
async function assertGitPushAuthorized(options) {
  if (!currentClaimHandle() && !readClaimScopeContext()) return;
  if (!currentClaimHandle()) throw new Error("Queue git pushes require a trusted per-Claim context");
  await rpcAsync(
    "git.authorize-push",
    { ...executionRequest(), remote: options.remote || "origin", branch: options.branch, cwd: options.cwd || process.cwd() },
    { client: options.github || executionClient(), env: options.gitAuthEnv || {} }
  );
}

/**
 * The factory of a Claim-scoped native effect handler (upload_asset, SARIF, coverage).
 * @param {"upload_asset" | "sarif" | "code_coverage"} kind
 * @param {Record<string, unknown>} [config]
 * @param {object} [suppliedClient]
 */
function createClaimEffectHandler(kind, config = {}, suppliedClient) {
  const handle = currentClaimHandle();
  if (!handle) throw new Error(`${SAFE_OUTPUT_E001}: Queue ${kind} effects require a Claim factory`);
  const factoryIdentity = claimIdentity(handle);
  const staged = require("./safe_output_helpers.cjs").isStagedMode(config);
  let ordinal = 0;
  return async message => {
    if (currentClaimHandle() !== handle) throw new Error(`Queue ${kind} effects cannot escape their original Claim`);
    assertClaimIdentity(factoryIdentity);
    if (!staged && (config.authorization || require("./safe_output_execution.cjs").currentSafeOutputInvocation()?.requirement)) {
      throw new Error(`${SAFE_OUTPUT_E001}: Queue ${kind} effects do not support safe-output authorization`);
    }
    if (!staged) ordinal++;
    const { result, effects } = await rpcAsync("effect.execute", { ...executionRequest(), kind, config, message, ordinal: Math.max(ordinal, 1) }, { client: suppliedClient || executionClient() });
    inventoryEffects(effects);
    return result;
  };
}

/**
 * Claim adapter handler: project the scoped message through the compiled adapter
 * and its prepared payload, then execute the projected effect.
 * @param {{adapter: Record<string, any>, authorization?: unknown, github?: any, filename?: string, loadEffectHandler: (type: string) => Promise<Function>}} options
 */
async function createClaimAdapterHandler(options) {
  const adapter = structuredClone(options.adapter);
  const factoryClaim = currentClaimHandle();
  if (!factoryClaim) throw new Error("Trusted Claim adapter requires a per-Claim execution factory");
  const factoryIdentity = claimIdentity(factoryClaim);
  const stagedMode = require("./safe_output_helpers.cjs").isStagedMode();
  const native = ["github_rest", "git_tree", "github_graphql"].includes(adapter["effect-type"]);
  /** @type {Function | undefined} */
  let execute;
  return async (message, resolvedIds, temporaryIds) => {
    if (currentClaimHandle() !== factoryClaim) throw new Error("Trusted Claim adapter cannot escape its factory Claim");
    assertClaimIdentity(factoryIdentity);
    const original = normalizeRuntimeMessage(message);
    if (Object.hasOwn(original, "repo") && original.repo !== adapter["target-repo"]) throw new Error("Custom Claim output explicit repository conflicts with its trusted adapter");
    await assertClaimAuthorized({ ...original, repo: adapter["target-repo"] }, { requireCompletion: !stagedMode });
    if (stagedMode) return { success: true, staged: true, claim_handle: factoryClaim };
    const { projected } = rpcSync("adapter.project", { assignment: currentClaimAssignment(), type: original.type, message: original, adapter, ...(options.filename ? { file: options.filename } : {}) });
    await assertClaimAuthorized(projected);
    const authorization = await require("./safe_output_execution.cjs").authorizeSafeOutputInvocation({
      config: options,
      inputs: { message: projected, adapter },
      scope: { binding: "invocation", refs: [] },
    });
    if (authorization.state === "allowed") await assertClaimAuthorized(projected);
    if (native) {
      const { result, effects } = await rpcAsync("effect.execute", { ...executionRequest(), kind: adapter["effect-type"], adapter, message: projected }, { client: options.github || executionClient() });
      inventoryEffects(effects);
      return result;
    }
    execute ??= await options.loadEffectHandler(adapter["effect-type"]);
    if (typeof execute !== "function") throw new Error("Trusted Claim adapter executable is unavailable");
    const result = await execute(projected, resolvedIds, temporaryIds);
    if (!result || typeof result !== "object") throw new Error("Trusted Claim adapter did not return an effect result");
    return result;
  };
}

/** The prepared-adapter artifact path of a Claim's adapter of `type`. @param {string} base @param {string | undefined} handle @param {string} type */
function preparedAdapterPath(base, handle, type) {
  return path.join(claimArtifactPath(base, handle), "adapters", require("crypto").createHash("sha256").update(type).digest("hex") + ".json");
}

/**
 * Stage a failed Claim's stated reason for the finish step of this job.
 * @param {string} handle @param {Array<Record<string, unknown>>} messages @param {string} [filename]
 * @returns {boolean} whether a note was staged
 */
function stageFailureNote(handle, messages, filename) {
  return rpcSync("finish.failure-note", { claim_handle: handle, messages, ...(filename === undefined ? {} : { file: filename }) }).staged;
}

/**
 * Validate a worker's declarative memory output against its compiled schema.
 * @param {Record<string, unknown>} message
 * @param {Record<string, unknown>} config
 * @param {{assignment?: unknown}} [options]
 * @returns {{files: Array<{path: string, content: string}>}}
 */
function prepareMemorySnapshot(message, config, options = {}) {
  return rpcSync("memory.prepare", { message, config, ...(options.assignment === undefined ? {} : { assignment: options.assignment }) });
}

/**
 * Dispatch one `work_queue_dispatch_next` intent of the dispatch_workflow handler.
 * @param {{message: unknown, config: unknown, remainingDispatches: number, staged: boolean, queueClient: any, dispatchClient: any}} options
 */
async function dispatchQueueIntent(options) {
  const dispatchToken = await clientToken(options.dispatchClient);
  return rpcAsync(
    "control.dispatch-intent",
    { message: options.message, config: options.config, remaining_dispatches: options.remainingDispatches, staged: options.staged },
    { client: options.queueClient, env: dispatchToken ? { GH_AW_WORK_QUEUE_DISPATCH_TOKEN: dispatchToken } : {} }
  );
}

/** Synchronous continuation helpers of request_continuation_routes.cjs owned by Go. @param {string} fn @param {Record<string, unknown>} request */
function continuationCall(fn, request) {
  return rpcSync(`continuation.${fn}`, request);
}

module.exports = {
  CLAIM_EFFECT_KINDS,
  appendClaimEffects,
  assertClaimArtifactDirectory,
  assertClaimArtifactFile,
  assertClaimAuthorized,
  assertClaimIdentity,
  assertGitPushAuthorized,
  authorizeWorkerClaim,
  claimArtifactPath,
  claimGraphqlRequestState,
  claimIdentity,
  continuationCall,
  createClaimAdapterHandler,
  createClaimEffectBatch,
  createClaimEffectHandler,
  currentClaimAssignment,
  currentClaimHandle,
  currentClaimResourceEffects,
  discardClaimEffectBatch,
  dispatchQueueIntent,
  isClaimEffectClient,
  normalizeClaimScope,
  normalizeRuntimeMessage,
  normalizeRuntimeMessages,
  prepareMemorySnapshot,
  preparedAdapterPath,
  readClaimScopeContext,
  reconcileClaimEffect,
  recordClaimEffect,
  scopedArtifactFilename,
  stageFailureNote,
  withClaimEffectBatch,
  withClaimEffectClients,
  withClaimExecution,
  withClaimOutputType,
  withClaimResourceEffects,
  withGitClaimEffects,
  wrapClaimEffectClient,
};
