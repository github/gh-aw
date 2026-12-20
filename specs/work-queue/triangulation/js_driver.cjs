// @ts-check
"use strict";

// JavaScript driver of spec-triangulation: answers the oracle request of
// `gh aw work-queue rpc testing.oracle` (pkg/workqueue/cli_oracle.go) with
// actions/setup/js/work_queue*.cjs. stdin {"cases":[{"op","input"}]}; stdout
// {"ok":true,"result":{"results":[…]}}, each result {"ok":true,"value"} or
// {"ok":false,"code"}. Every op mirrors its Go counterpart step for step.

const { createHash } = require("node:crypto");
const { readFileSync } = require("node:fs");

const JS = "../../../actions/setup/js";
const generated = require(`${JS}/work_queue_schema_generated.json`);
const { VERSION, FILE_NAME, DEFAULT_BRANCH, LIMITS, ENUMS, fields } = require(`${JS}/work_queue_schema.cjs`);
const { queueError, errorCode, decodeStrict, canonical, utf8Compare } = require(`${JS}/work_queue_codec.cjs`);
const { plainObject } = require(`${JS}/work_queue_validate.cjs`);
const { OPERATION_KIND_TABLE } = require(`${JS}/work_queue_operation.cjs`);
const { REQUEST_KIND_TABLE } = require(`${JS}/work_queue_request.cjs`);
const { serializeProjection, checkpointCommit } = require(`${JS}/work_queue_checkpoint.cjs`);
const { replayValues, serializeTransactions } = require(`${JS}/work_queue_replay.cjs`);
const { dispatchParametersRecord, planDispatch } = require(`${JS}/work_queue_selection.cjs`);
const { planDispatchWithObservations, launchOperations, bindOperations, releaseOperations } = require(`${JS}/work_queue_plan.cjs`);
const { createQueueStore } = require(`${JS}/work_queue_store.cjs`);
const { openQueue, mintedDispatches, finishPlanner } = require(`${JS}/work_queue.cjs`);

/** The maximum size of one oracle request (Go maxRPCRequestBytes). */
const MAX_REQUEST_BYTES = 256 * 1024 * 1024;

/**
 * The protocol code of error, or its message without one (Go oracleErrorKey).
 * @param {unknown} error
 * @returns {string}
 */
function errorKey(error) {
  return errorCode(error) || (error instanceof Error ? error.message : String(error));
}

/**
 * An in-memory queue branch (Go memoryLedgerStore): `conflicts` fails that
 * many next writes with publication_conflict; `ambiguousOnce` lands the next
 * write but loses its response. Commit identities are the first 40 hex digits
 * of SHA-256 over "commit-<serial>".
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
}

/**
 * Typed decoding of a generic input object (Go oracleDecode): null is the
 * zero value; a member of another type than its field is request_invalid.
 * @param {unknown} value
 * @param {Record<string, "string" | "number" | "boolean" | "array" | "object">} types
 * @returns {Record<string, any>}
 */
function decodeInput(value, types) {
  if (value === null || value === undefined) {
    return {};
  }
  if (!plainObject(value)) {
    throw queueError("request_invalid", "invalid rpc request: expected an object");
  }
  for (const [key, type] of Object.entries(types)) {
    const member = value[key];
    if (member === null || member === undefined) {
      continue;
    }
    const actual = Array.isArray(member) ? "array" : plainObject(member) ? "object" : typeof member;
    if (actual !== type) {
      throw queueError("request_invalid", `invalid rpc request: ${key} must be of type ${type}`);
    }
  }
  return value;
}

const ACTOR_TYPES = Object.freeze({ role: "string", repository: "string", workflow: "string", run_id: "string", run_attempt: "number" });

/**
 * The typed actor of a generic value.
 * @param {unknown} value
 * @returns {Record<string, any>}
 */
function actorInput(value) {
  return decodeInput(value, ACTOR_TYPES);
}

/**
 * The kinds replay implements: the declared order of those in table, then any
 * table kind the declaration lacks (Go tableKinds).
 * @param {readonly string[]} declared
 * @param {Record<string, unknown>} table
 * @returns {string[]}
 */
function tableKinds(declared, table) {
  const kinds = declared.filter(kind => Object.hasOwn(table, kind));
  const extra = Object.keys(table)
    .filter(kind => !declared.includes(kind))
    .sort(utf8Compare);
  return [...kinds, ...extra];
}

function oracleShapes() {
  /** @type {Record<string, {required: string[], optional: string[]}>} */
  const records = {};
  for (const name of Object.keys(generated.records)) {
    records[name] = fields(name);
  }
  return {
    version: VERSION,
    fileName: FILE_NAME,
    defaultBranch: DEFAULT_BRANCH,
    limits: { ...LIMITS },
    enums: {
      ...Object.fromEntries(Object.entries(ENUMS).map(([name, values]) => [name, [...values]])),
      RequestKind: tableKinds(ENUMS.RequestKind, REQUEST_KIND_TABLE),
      OperationKind: tableKinds(ENUMS.OperationKind, OPERATION_KIND_TABLE),
    },
    records,
  };
}

/** @param {unknown} input */
function oracleCanonical(input) {
  const request = decodeInput(input, { text: "string" });
  return { canonical: canonical(Buffer.from(request.text ?? "", "utf8")) };
}

/**
 * The oracle "replay" op: {state, canonical, decision?, checkpoint?}, or
 * {error: code} for a rejected ledger.
 * @param {unknown} input
 */
function oracleReplay(input) {
  const request = decodeInput(input, { transactions: "array", parameters: "object", request_id: "string", checkpoint: "object" });
  let state;
  try {
    state = replayValues(request.transactions || []);
  } catch (error) {
    const code = errorCode(error);
    if (code === "") {
      throw error;
    }
    return { error: code };
  }
  /** @type {Record<string, unknown>} */
  const output = { state: JSON.parse(serializeProjection(state)), canonical: serializeTransactions(state.transactions) };
  if (request.parameters !== null && request.parameters !== undefined) {
    output.decision = planDispatch(state, dispatchParametersRecord(request.parameters), request.request_id ?? "");
  }
  if (request.checkpoint !== null && request.checkpoint !== undefined) {
    output.checkpoint = checkpointCommit(state, actorInput(request.checkpoint), 1);
  }
  return output;
}

const STEP_TYPES = Object.freeze({
  op: "string",
  actor: "object",
  at: "number",
  conflicts: "number",
  ambiguous: "boolean",
  request: "object",
  works: "array",
  parameters: "object",
  observations: "array",
  slot: "number",
  run_id: "string",
  revision: "string",
  failed: "boolean",
  run_attempt: "number",
  outcome: "string",
  effects: "array",
  note: "string",
  continuation: "object",
  reason: "string",
  work_ids: "array",
  available_only: "boolean",
  pool: "string",
  now: "number",
  minimum_lines: "number",
});
const REQUEST_TYPES = Object.freeze({ graph_id: "string", node_key: "string", pool: "string", worker_profile: "string", priority: "number", blocked_by: "array" });
const PARAMETER_TYPES = Object.freeze({ pool: "string", max_claims: "number", max_dispatches: "number", concurrency: "number", profiles: "object" });
const CONTINUATION_TYPES = Object.freeze({ route: "string", message: "string", remaining: "number" });
const OBSERVATION_TYPES = Object.freeze({
  kind: "string",
  observation_id: "string",
  resource: "object",
  condition: "string",
  state: "string",
  state_reason: "string",
  merged: "boolean",
  merge_commit: "string",
  approved_by: "string",
});
const RESOURCE_TYPES = Object.freeze({ kind: "string", host: "string", repository: "string", repository_id: "string", resource_id: "string", number: "string" });

/**
 * Checks the member types of a typed ObservationOperation (the planner
 * zero-fills absent members).
 * @param {unknown} value
 * @returns {Record<string, any>}
 */
function observationInput(value) {
  const observation = decodeInput(value, OBSERVATION_TYPES);
  decodeInput(observation.resource, RESOURCE_TYPES);
  return observation;
}

/**
 * Drives one in-memory queue branch through a trace of ledger steps. A failed
 * step leaves the ledger unchanged and does not stop the trace.
 * @param {unknown} value
 */
async function oracleTrace(value) {
  const input = decodeInput(value, { repository: "string", attempts: "object", pending_limit: "number", steps: "array" });
  const attemptsInput = decodeInput(input.attempts, { default: "number", pools: "object" });
  const attempts = { default: attemptsInput.default ?? 0, pools: attemptsInput.pools ?? null };
  const pendingLimit = input.pending_limit ?? 0;
  const repository = input.repository ?? "";
  const store = new MemoryLedgerStore();
  let at = 0;
  const queueStore = createQueueStore({ store, repository, now: () => at });
  /** @type {string[]} */
  const slots = [];
  /** @param {number} slot */
  const dispatchId = slot => (slot >= 1 && slot <= slots.length ? slots[slot - 1] : `slot:${slot}`);
  const results = [];
  for (const raw of input.steps || []) {
    const step = decodeInput(raw, STEP_TYPES);
    const actor = actorInput(step.actor);
    decodeInput(step.request, REQUEST_TYPES);
    decodeInput(step.parameters, PARAMETER_TYPES);
    decodeInput(step.continuation, CONTINUATION_TYPES);
    const observations = (step.observations || []).map(observationInput);
    at = step.at ?? 0;
    store.conflicts = step.conflicts ?? 0;
    store.ambiguousOnce = step.ambiguous ?? false;
    const before = store.headSHA;
    let outcome = null;
    let failure = null;
    try {
      outcome = await runStep(step, actor, observations);
    } catch (error) {
      failure = error;
    }
    store.conflicts = 0;
    store.ambiguousOnce = false;
    const state = serializeProjection((await queueStore.read()).state);
    if (!outcome) {
      results.push({ ok: false, code: errorKey(failure), state });
      continue;
    }
    slots.push(...outcome.minted);
    const { publication } = outcome;
    const result = { ok: true, committed: publication.committed, recovered: publication.recovered, commit_id: publication.commit_id, dispatches: outcome.minted, state };
    if (step.op === "garbage" || step.op === "checkpoint") {
      result.committed = store.headSHA !== before;
      result.recovered = false;
      result.commit_id = "";
    }
    results.push(result);
  }
  const head = store.commits.get(store.headSHA);
  return { steps: results, ledger: head ? head.data.toString("utf8") : "" };

  /**
   * Executes one trace step; minted lists the Dispatches a dispatch_next reserved.
   * @param {Record<string, any>} step
   * @param {Record<string, any>} actor
   * @param {Record<string, any>[]} observations typed ObservationOperations
   * @returns {Promise<{publication: {committed: boolean, recovered: boolean, commit_id: string}, minted: string[]}>}
   */
  async function runStep(step, actor, observations) {
    const queue = openQueue({ store, repository, actor, attempts, pendingLimit, now: () => at });
    const none = { committed: false, recovered: false, commit_id: "" };
    switch (step.op ?? "") {
      case "submit_work": {
        if (!step.request) {
          throw queueError("request_invalid", "submit_work needs a request");
        }
        const request = step.request;
        const publication = await queue.submitWork({
          payload: request.payload ?? null,
          graph_id: request.graph_id ?? null,
          node_key: request.node_key ?? "",
          pool: request.pool ?? "",
          worker_profile: request.worker_profile ?? "",
          priority: request.priority ?? 0,
          blocked_by: request.blocked_by ?? null,
        });
        return { publication, minted: [] };
      }
      case "submit":
        return { publication: await queue.submit(step.works ?? null), minted: [] };
      case "dispatch_next": {
        const parameters = dispatchParametersRecord(step.parameters ?? {});
        const publication = await queueStore.publish(actor, "dispatch_next", parameters, (state, request) => planDispatchWithObservations(state, parameters, request.id, observations));
        return { publication, minted: mintedDispatches(publication.commit) };
      }
      case "launch": {
        const id = dispatchId(step.slot ?? 0);
        const launch = step.failed ? null : { run_id: step.run_id ?? "", revision: step.revision ?? "" };
        const publication = await queueStore.publish(actor, "launch", { dispatch_id: id }, state => launchOperations(state, id, launch, attempts));
        return { publication, minted: [] };
      }
      case "bind": {
        const id = dispatchId(step.slot ?? 0);
        const run = { run_id: step.run_id ?? "", run_attempt: step.run_attempt ?? 0 };
        const publication = await queueStore.publish(actor, "bind", { dispatch_id: id }, state => bindOperations(state, id, run));
        return { publication, minted: [] };
      }
      case "finish": {
        const id = dispatchId(step.slot ?? 0);
        const finish = { outcome: step.outcome ?? "", effects: step.effects ?? null, note: step.note ?? "", continuation: step.continuation ?? null };
        const publication = await queueStore.publish(actor, "finish", { dispatch_id: id }, finishPlanner(id, finish, attempts, pendingLimit));
        return { publication, minted: [] };
      }
      case "release": {
        const id = dispatchId(step.slot ?? 0);
        const reason = step.reason ?? "";
        const publication = await queueStore.publish(actor, "release", { dispatch_id: id, reason }, state => releaseOperations(state, id, reason, attempts));
        return { publication, minted: [] };
      }
      case "cancel_work":
        return { publication: await queue.cancelWork(step.work_ids ?? null, step.reason ?? "", { availableOnly: step.available_only ?? false }), minted: [] };
      case "garbage":
        await queue.collectGarbage(step.pool ?? "", step.now ?? 0);
        return { publication: none, minted: [] };
      case "checkpoint":
        await queueStore.checkpoint(actor, step.minimum_lines ?? 0);
        return { publication: none, minted: [] };
      default:
        throw queueError("oracle_unknown_step", `unknown trace step ${JSON.stringify(step.op ?? "")}`);
    }
  }
}

/**
 * @param {string} op
 * @param {unknown} input
 */
async function oracleCase(op, input) {
  let value;
  try {
    switch (op) {
      case "shapes":
        value = oracleShapes();
        break;
      case "canonical":
        value = oracleCanonical(input);
        break;
      case "replay":
        value = oracleReplay(input);
        break;
      case "trace":
        value = await oracleTrace(input);
        break;
      default:
        return { ok: false, code: "oracle_unknown_operation" };
    }
  } catch (error) {
    return { ok: false, code: errorKey(error) };
  }
  return { ok: true, value };
}

/**
 * Answers one oracle request: {"ok":true,"result":…} or {"ok":false,"error":{…}}.
 * @param {Buffer} request
 */
async function serve(request) {
  try {
    if (request.length > MAX_REQUEST_BYTES) {
      throw queueError("resource_limit", "rpc request exceeds its bounded input limit");
    }
    const envelope = decodeStrict(request);
    if (!plainObject(envelope)) {
      throw queueError("request_invalid", "oracle request must be an object");
    }
    if (!Array.isArray(envelope.cases)) {
      throw queueError("request_invalid", "oracle request needs a cases array");
    }
    const results = [];
    for (const entry of envelope.cases) {
      const testCase = plainObject(entry) ? entry : {};
      results.push(await oracleCase(typeof testCase.op === "string" ? testCase.op : "", testCase.input));
    }
    return { ok: true, result: { results } };
  } catch (error) {
    return { ok: false, error: { code: errorCode(error), message: error instanceof Error ? error.message : String(error) } };
  }
}

if (require.main === module) {
  serve(readFileSync(0)).then(response => {
    process.stdout.write(`${JSON.stringify(response)}\n`);
  });
}

module.exports = { MemoryLedgerStore, serve };
