// @ts-check
"use strict";

// Work queue plug-in of .github/scripts/spec_triangulation.cjs: writes the
// TLC model of a scenario, turns a WorkQueueV6Trace behavior into one oracle
// "trace" case, and abstracts a ledger projection back to the TLA variables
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

/**
 * One oracle "trace" case for a WorkQueueV6Trace behavior.
 * @param {any[]} trace TLA states, each {work, attempt, run, dispatcher, log}
 * @param {any} scenario validated scenario
 * @returns {{case: {op: string, input: any}, tags: {step: number, state: number, action: string}[], context: any}}
 */
function concretize(trace, scenario) {
  const c = scenario.constants;
  /** @type {Record<number, string>} TLA Work identity -> Work ID */
  const ids = {};
  for (let w = 1; w <= c.NumWorks; w++) ids[w] = nodeId(GRAPH, `w${w}`);
  /** @type {Record<number, number>} slot -> k of the Plan that reserved it */
  const reservedBy = {};
  let plans = 0;
  const steps = [];
  const tags = [];
  const emit = (n, action, step) => {
    tags.push({ step: steps.length, state: n + 1, action });
    steps.push({ ...step, at: 1000 * (steps.length + 1) });
  };
  for (let n = 0; n + 1 < trace.length; n++) {
    const pre = trace[n];
    const post = trace[n + 1];
    const entry = lastLog(post);
    if (!entry) throw new Error(`state ${n + 2} has no log entry`);
    const action = entry.action;
    const w = entry.work;
    const d = entry.slot;
    switch (action) {
      case "Submit": {
        const blockers = c.Blockers[w - 1];
        if (blockers.length === 0) {
          const request = { payload: { n: w }, graph_id: GRAPH, node_key: `w${w}`, pool: POOL, worker_profile: PROFILE, priority: c.Priority[w - 1] };
          emit(n, action, { op: "submit_work", actor: producer(), request });
          break;
        }
        const work = {
          kind: "Work",
          work_id: ids[w],
          graph_id: GRAPH,
          node_key: `w${w}`,
          pool: POOL,
          priority: c.Priority[w - 1],
          worker_profile: PROFILE,
          payload: { n: w },
          depends_on: blockers.map(b => ({ kind: "work", work_id: ids[b] })),
        };
        emit(n, action, { op: "submit", actor: producer(), works: [work] });
        break;
      }
      case "CancelWork":
        emit(n, action, { op: "cancel_work", actor: administrator(), work_ids: [ids[w]], reason: "operator", available_only: false });
        break;
      case "CollectGarbage": {
        const at = 1000 * (steps.length + 1);
        emit(n, action, { op: "garbage", actor: reconciler(), pool: POOL, now: at });
        break;
      }
      case "Plan": {
        plans++;
        for (let slot = 1; slot <= c.DispatchSlots; slot++) {
          if (pre.attempt[slot - 1].phase === "unused" && post.attempt[slot - 1].phase !== "unused") reservedBy[slot] = plans;
        }
        const parameters = { pool: POOL, max_claims: 1, max_dispatches: 1, concurrency: c.Concurrency, profiles: { [PROFILE]: { workflow: WORKER_WORKFLOW } } };
        emit(n, action, { op: "dispatch_next", actor: dispatcher(plans), parameters, observations: [] });
        break;
      }
      case "LaunchOK":
        if (post.attempt[d - 1].phase === "started") {
          emit(n, action, { op: "launch", actor: dispatcher(reservedBy[d]), slot: d, run_id: String(2000 + d), revision: REVISION });
        }
        break;
      case "LaunchFail":
        if (post.attempt[d - 1].phase === "cancelled") {
          emit(n, action, { op: "launch", actor: dispatcher(reservedBy[d]), slot: d, failed: true });
        }
        break;
      case "Bind": {
        const runAttempt = pre.run[d - 1].attempt;
        emit(n, action, { op: "bind", actor: worker(d, runAttempt), slot: d, run_id: String(2000 + d), run_attempt: runAttempt });
        break;
      }
      case "Complete": {
        const step = { op: "finish", actor: worker(d, pre.run[d - 1].attempt), slot: d, outcome: "completed", effects: [] };
        for (let x = 1; x <= c.NumWorks; x++) {
          if (pre.work[x - 1].state === "none" && post.work[x - 1].state !== "none") {
            ids[x] = nodeId(GRAPH, `continuation:${ids[pre.attempt[d - 1].work]}`);
            step.continuation = { route: "workqueue", message: "next", remaining: 3 };
          }
        }
        emit(n, action, step);
        break;
      }
      case "Fail":
        emit(n, action, { op: "finish", actor: worker(d, pre.run[d - 1].attempt), slot: d, outcome: "failed", note: "boom" });
        break;
      case "Terminate":
        if (["started", "bound"].includes(pre.attempt[d - 1].phase)) {
          emit(n, action, { op: "release", actor: reconciler(), slot: d, reason: "worker_terminated" });
        }
        break;
      case "MaintainRelease":
        emit(n, action, { op: "release", actor: reconciler(), slot: d, reason: "run_terminal" });
        break;
      case "RunStart":
      case "RunComplete":
      case "Rerun":
      case "DispatcherEnd":
        break;
      default:
        throw new Error(`unknown action ${action}`);
    }
  }
  const input = { repository: REPOSITORY, attempts: { default: c.MaxAttempts, pools: {} }, pending_limit: 4096, steps };
  return { case: { op: "trace", input }, tags, context: { numWorks: c.NumWorks, dispatchSlots: c.DispatchSlots, ids } };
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

module.exports = { modelFiles, concretize, abstract, compare, nodeId };
