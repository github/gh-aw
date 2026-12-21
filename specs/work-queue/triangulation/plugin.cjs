// @ts-check
"use strict";

// Work queue plug-in of .github/scripts/spec_triangulation.cjs: writes the
// TLC model of a scenario, turns a WorkQueueV6Trace behavior into one oracle
// "trace" case (ledger operations) or one "runtime_trace" case (Actions
// runtime steps), and abstracts a ledger projection back to the TLA variables
// work and attempt.

const crypto = require("node:crypto");

const REPOSITORY = "octo/queue";
const POOL = "default";
const PROFILE = "worker";
const WORKER_WORKFLOW = ".github/workflows/worker.lock.yml";
const DISPATCHER_WORKFLOW = ".github/workflows/wq-default.yml";
const GRAPH = "g";
const REVISION = "a".repeat(40);

/** NodeID of the Go protocol: SHA-256 hex of the canonical {graph_id, node_key}. */
function nodeId(graphId, nodeKey) {
  return crypto
    .createHash("sha256")
    .update(JSON.stringify({ graph_id: graphId, node_key: nodeKey }))
    .digest("hex");
}

const tlaString = value => JSON.stringify(value);
const tlaSet = values => `{${values.join(", ")}}`;

/**
 * The MC module and configuration of a scenario.
 * @param {any} scenario validated scenario
 * @param {{traceModule: string, invariants: string[]}} model
 */
function modelFiles(scenario, model) {
  const c = scenario.constants;
  const tla = ["---- MODULE MC ----", `EXTENDS ${model.traceModule}`, `MCPriority == <<${c.Priority.join(", ")}>>`, `MCBlockers == <<${c.Blockers.map(list => tlaSet(list.map(String))).join(", ")}>>`, "====", ""].join("\n");
  const cfg = [
    "CONSTANTS",
    `    NumWorks = ${c.NumWorks}`,
    "    Priority <- MCPriority",
    "    Blockers <- MCBlockers",
    `    DispatchSlots = ${c.DispatchSlots}`,
    `    Concurrency = ${c.Concurrency}`,
    `    MaxAttempts = ${c.MaxAttempts}`,
    `    MaxRunAttempts = ${c.MaxRunAttempts}`,
    `    Mute = ${tlaSet((scenario.mute ?? []).map(tlaString))}`,
    "",
    "INIT TraceInit",
    "NEXT TraceNext",
    "",
    "CHECK_DEADLOCK FALSE",
    "",
    "INVARIANTS",
    ...model.invariants.map(name => `    ${name}`),
    "",
  ].join("\n");
  return { "MC.tla": tla, "MC.cfg": cfg };
}

const producer = () => ({ role: "producer", repository: REPOSITORY });
const administrator = () => ({ role: "administrator", repository: REPOSITORY });
const reconciler = () => ({ role: "reconciler", repository: REPOSITORY });
const dispatcher = k => ({ role: "dispatcher", repository: REPOSITORY, workflow: DISPATCHER_WORKFLOW, run_id: String(1000 + k), run_attempt: 1 });
const worker = (d, runAttempt) => ({ role: "worker", repository: REPOSITORY, workflow: WORKER_WORKFLOW, run_id: String(2000 + d), run_attempt: runAttempt });

/** Last entry of the log variable of a TLA state. */
function lastLog(state) {
  const log = state.log;
  return Array.isArray(log) && log.length > 0 ? log[log.length - 1] : null;
}

/** Actions that only move GitHub runs; the next step sees them through its github member. */
const ENVIRONMENT_ACTIONS = new Set(["RunStart", "RunComplete", "Rerun", "DispatcherEnd"]);
const LEDGER_ACTIONS = new Set(["Submit", "CancelWork", "CollectGarbage", "Plan", "LaunchOK", "LaunchFail", "Bind", "Complete", "Fail", "Terminate", "MaintainRelease"]);

/**
 * @typedef {{
 *   action: string, pre: any, post: any, w: number, d: number,
 *   k: number, at: number, runAttempt: number, continuation: boolean,
 *   blockers: number[], priority: number, ids: Record<number, string>,
 * }} TraceEvent
 */

/**
 * Walks a WorkQueueV6Trace behavior: tracks Work IDs (continuation successors
 * included) and the Plan that reserved each slot, and asks step for the case
 * step of every ledger action (null skips it).
 * @param {any[]} trace TLA states, each {work, attempt, run, dispatcher, log}
 * @param {any} scenario validated scenario
 * @param {(event: TraceEvent) => any} step
 * @returns {{steps: any[], tags: {step: number, state: number, action: string}[], context: {numWorks: number, dispatchSlots: number, ids: Record<number, string>}}}
 */
function walk(trace, scenario, step) {
  const c = scenario.constants;
  /** @type {Record<number, string>} TLA Work identity -> Work ID */
  const ids = {};
  for (let w = 1; w <= c.NumWorks; w++) ids[w] = nodeId(GRAPH, `w${w}`);
  /** @type {Record<number, number>} slot -> k of the Plan that reserved it */
  const reservedBy = {};
  let plans = 0;
  const steps = [];
  const tags = [];
  for (let n = 0; n + 1 < trace.length; n++) {
    const pre = trace[n];
    const post = trace[n + 1];
    const entry = lastLog(post);
    if (!entry) throw new Error(`state ${n + 2} has no log entry`);
    const action = entry.action;
    if (ENVIRONMENT_ACTIONS.has(action)) continue;
    if (!LEDGER_ACTIONS.has(action)) throw new Error(`unknown action ${action}`);
    const w = entry.work;
    const d = entry.slot;
    let continuation = false;
    if (action === "Plan") {
      plans++;
      for (let slot = 1; slot <= c.DispatchSlots; slot++) {
        if (pre.attempt[slot - 1].phase === "unused" && post.attempt[slot - 1].phase !== "unused") reservedBy[slot] = plans;
      }
    }
    if (action === "Complete") {
      for (let x = 1; x <= c.NumWorks; x++) {
        if (pre.work[x - 1].state === "none" && post.work[x - 1].state !== "none") {
          ids[x] = nodeId(GRAPH, `continuation:${ids[pre.attempt[d - 1].work]}`);
          continuation = true;
        }
      }
    }
    const at = 1000 * (steps.length + 1);
    const event = {
      action,
      pre,
      post,
      w,
      d,
      k: action === "Plan" ? plans : (reservedBy[d] ?? 0),
      at,
      runAttempt: d > 0 ? pre.run[d - 1].attempt : 0,
      continuation,
      blockers: w > 0 ? c.Blockers[w - 1] : [],
      priority: w > 0 ? c.Priority[w - 1] : 0,
      ids,
    };
    const value = step(event);
    if (value === null) continue;
    tags.push({ step: steps.length, state: n + 1, action });
    steps.push({ ...value, at });
  }
  return { steps, tags, context: { numWorks: c.NumWorks, dispatchSlots: c.DispatchSlots, ids } };
}

/** The node of Work w: payload {n: w}, graph g, node key w<w>. */
function workNode(event) {
  const node = { payload: { n: event.w }, graph_id: GRAPH, node_key: `w${event.w}`, pool: POOL, worker_profile: PROFILE, priority: event.priority };
  return event.blockers.length === 0 ? node : { ...node, depends_on: event.blockers.map(b => ({ kind: "work", work_id: event.ids[b] })) };
}

/**
 * One oracle "trace" case of ledger operations for a WorkQueueV6Trace behavior.
 * @param {any[]} trace TLA states, each {work, attempt, run, dispatcher, log}
 * @param {any} scenario validated scenario
 * @returns {{case: {op: string, input: any}, tags: {step: number, state: number, action: string}[], context: any}}
 */
function concretize(trace, scenario) {
  const c = scenario.constants;
  const { steps, tags, context } = walk(trace, scenario, event => {
    const { action, pre, post, d, ids } = event;
    switch (action) {
      case "Submit": {
        const node = workNode(event);
        if (!node.depends_on) return { op: "submit_work", actor: producer(), request: node };
        return { op: "submit", actor: producer(), works: [{ kind: "Work", work_id: ids[event.w], ...node }] };
      }
      case "CancelWork":
        return { op: "cancel_work", actor: administrator(), work_ids: [ids[event.w]], reason: "operator", available_only: false };
      case "CollectGarbage":
        return { op: "garbage", actor: reconciler(), pool: POOL, now: event.at };
      case "Plan": {
        const parameters = { pool: POOL, max_claims: 1, max_dispatches: 1, concurrency: c.Concurrency, profiles: { [PROFILE]: { workflow: WORKER_WORKFLOW } } };
        return { op: "dispatch_next", actor: dispatcher(event.k), parameters, observations: [] };
      }
      case "LaunchOK":
        return post.attempt[d - 1].phase === "started" ? { op: "launch", actor: dispatcher(event.k), slot: d, run_id: String(2000 + d), revision: REVISION } : null;
      case "LaunchFail":
        return post.attempt[d - 1].phase === "cancelled" ? { op: "launch", actor: dispatcher(event.k), slot: d, failed: true } : null;
      case "Bind":
        return { op: "bind", actor: worker(d, event.runAttempt), slot: d, run_id: String(2000 + d), run_attempt: event.runAttempt };
      case "Complete": {
        const step = { op: "finish", actor: worker(d, event.runAttempt), slot: d, outcome: "completed", effects: [] };
        return event.continuation ? { ...step, continuation: { route: "workqueue", message: "next", remaining: 3 } } : step;
      }
      case "Fail":
        return { op: "finish", actor: worker(d, event.runAttempt), slot: d, outcome: "failed", note: "boom" };
      case "Terminate":
        return ["started", "bound"].includes(pre.attempt[d - 1].phase) ? { op: "release", actor: reconciler(), slot: d, reason: "worker_terminated" } : null;
      default: // MaintainRelease
        return { op: "release", actor: reconciler(), slot: d, reason: "run_terminal" };
    }
  });
  const input = { repository: REPOSITORY, attempts: { default: c.MaxAttempts, pools: {} }, pending_limit: 4096, steps };
  return { case: { op: "trace", input }, tags, context };
}

/**
 * One "runtime_trace" case for a WorkQueueV6Trace behavior: each ledger action
 * becomes the Actions runtime step that performs it
 * (specs/work-queue/triangulation/runtime_trace.cjs). Every step carries the
 * GitHub runs of the TLA+ state before it (run and dispatcher). Terminate is
 * emitted also for a reserved Dispatch (the ledger stays unchanged).
 * @param {any[]} trace TLA states, each {work, attempt, run, dispatcher, log}
 * @param {any} scenario validated scenario
 * @returns {{case: {op: string, input: any}, tags: {step: number, state: number, action: string}[], context: any}}
 */
function concretizeRuntime(trace, scenario) {
  const { steps, tags, context } = walk(trace, scenario, event => {
    const { action, pre, post, d } = event;
    const github = { run: pre.run, dispatcher: pre.dispatcher };
    switch (action) {
      case "Submit":
        return { op: "submit", node: workNode(event), github };
      case "CancelWork":
        return { op: "cancel", work_id: event.ids[event.w], github };
      case "CollectGarbage":
        return { op: "garbage", pool: POOL, github };
      case "Plan":
        return { op: "plan", k: event.k, github };
      case "LaunchOK":
        return post.attempt[d - 1].phase === "started" ? { op: "launch", slot: d, k: event.k, outcome: "started", github } : null;
      case "LaunchFail":
        return post.attempt[d - 1].phase === "cancelled" ? { op: "launch", slot: d, k: event.k, outcome: "failed", github } : null;
      case "Bind":
        return { op: "bind", slot: d, run_attempt: event.runAttempt, github };
      case "Complete":
      case "Fail":
        return { op: "finish", slot: d, run_attempt: event.runAttempt, outcome: action === "Complete" ? "completed" : "failed", continuation: event.continuation, github };
      case "Terminate":
        return { op: "terminate", slot: d, run_attempt: event.runAttempt, github };
      default: // MaintainRelease
        return { op: "maintain", slot: d, github };
    }
  });
  const input = { repository: REPOSITORY, constants: scenario.constants, steps };
  return { case: { op: "runtime_trace", input }, tags, context };
}

const positionLess = (a, b) => a.position.commit - b.position.commit || a.position.operation - b.position.operation;

/**
 * Abstracts a serialized projection to the TLA variables work and attempt.
 * @param {string | any} state ProjectionRecord (object or its JSON text)
 * @param {{numWorks: number, dispatchSlots: number, ids: Record<number, string>, results: any[]}} context
 */
function abstract(state, context) {
  const projection = typeof state === "string" ? JSON.parse(state) : state;
  /** Dispatch IDs by slot, in the order the trace minted them. */
  const slots = [];
  for (const result of context.results) {
    if (result && Array.isArray(result.dispatches)) slots.push(...result.dispatches);
  }
  const slotOf = dispatchId => {
    const index = slots.indexOf(dispatchId);
    return index < 0 ? -1 : index + 1;
  };
  const identities = new Map(Object.entries(context.ids).map(([w, id]) => [id, Number(w)]));
  const ranked = Object.values(projection.works).sort(positionLess);
  const rank = new Map(ranked.map((work, index) => [work.work_id, index + 1]));
  const work = [];
  for (let w = 1; w <= context.numWorks; w++) {
    const entry = projection.works[context.ids[w]];
    if (!entry) {
      work.push({ state: "none", attempts: 0, pos: 0, claim: 0 });
      continue;
    }
    const claim = entry.claim_id ? projection.claims[entry.claim_id] : null;
    work.push({ state: entry.state, attempts: entry.attempts, pos: rank.get(entry.work_id), claim: claim ? slotOf(claim.dispatch_id) : 0 });
  }
  const attempt = [];
  for (let d = 1; d <= context.dispatchSlots; d++) {
    const dispatch = d <= slots.length ? projection.dispatches[slots[d - 1]] : null;
    if (!dispatch) {
      attempt.push({ phase: "unused", work: 0, bound: 0 });
      continue;
    }
    const claim = projection.claims[dispatch.claims[0]];
    attempt.push({
      phase: dispatch.state === "closed" ? claim.state : dispatch.state,
      work: identities.get(claim.work_id) ?? -1,
      bound: dispatch.run ? dispatch.run.run_attempt : 0,
    });
  }
  const unmapped = Object.keys(projection.works).filter(id => !identities.has(id)).length;
  return { work, attempt, unmapped };
}

/**
 * The first field where the abstraction differs from the TLA state, or null.
 * attempt[d].by, run and dispatcher are not ledger state and are not compared.
 * @returns {{path: string, tla: any, impl: any} | null}
 */
function compare(tla, abstraction) {
  if (abstraction.unmapped !== 0) return { path: "unmapped", tla: 0, impl: abstraction.unmapped };
  for (let w = 0; w < tla.work.length; w++) {
    for (const field of ["state", "attempts", "pos", "claim"]) {
      if (tla.work[w][field] !== abstraction.work[w][field]) return { path: `work[${w + 1}].${field}`, tla: tla.work[w][field], impl: abstraction.work[w][field] };
    }
  }
  for (let d = 0; d < tla.attempt.length; d++) {
    for (const field of ["phase", "work", "bound"]) {
      if (tla.attempt[d][field] !== abstraction.attempt[d][field]) return { path: `attempt[${d + 1}].${field}`, tla: tla.attempt[d][field], impl: abstraction.attempt[d][field] };
    }
  }
  return null;
}

module.exports = { modelFiles, concretize, concretizeRuntime, abstract, compare, nodeId, REPOSITORY, POOL, PROFILE, WORKER_WORKFLOW, DISPATCHER_WORKFLOW, REVISION };
