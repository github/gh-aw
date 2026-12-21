// @ts-check
"use strict";

// Test builders for JavaScript tests that need a work queue: ledgers, worker
// assignments and activation snapshots built in memory by the protocol modules,
// and their replayed projections.

const fs = require("fs");
const os = require("os");
const path = require("path");
const { digest } = require("./strict_json.cjs");
const { iterateJsonl } = require("./jsonl_helpers.cjs");
const { canonicalValue, queueError } = require("./work_queue_codec.cjs");
const { newRequest, buildCommit, op } = require("./work_queue_request.cjs");
const { replayLedger, appendCommit } = require("./work_queue_replay.cjs");
const { newProjection } = require("./work_queue_projection.cjs");
const { checkpointCommit, serializeProjection } = require("./work_queue_checkpoint.cjs");
const { planDispatch, assignmentForDispatch } = require("./work_queue_selection.cjs");
const { stagePlanFile } = require("./work_queue_intents.cjs");
const { policyAllowsWorker } = require("./work_queue_runtime.cjs");

const repository = "owner/repo";
const WORKER_WORKFLOW = ".github/workflows/worker.lock.yml";
/** The head_sha of every launched test worker run. */
const WORKER_REVISION = "c".repeat(40);
const PROFILES = { worker: { workflow: WORKER_WORKFLOW } };
const producer = { role: "producer", repository, workflow: ".github/workflows/producer.lock.yml", run_id: "10", run_attempt: 1 };
const dispatcher = { role: "dispatcher", repository, workflow: ".github/workflows/dispatcher.lock.yml", run_id: "100", run_attempt: 1 };
const administrator = { role: "administrator", repository };
const reconciler = { role: "reconciler", repository, workflow: ".github/workflows/agentics-maintenance.yml", run_id: "300", run_attempt: 1 };

/** A temporary directory under the real temporary root (trusted path guards resolve symlinks). @param {string} prefix */
function temporaryDirectory(prefix) {
  return fs.mkdtempSync(path.join(fs.realpathSync(os.tmpdir()), `gh-aw-${prefix}-`));
}

/** A worker actor for one run attempt. */
function workerActor(runId = "200", runAttempt = 1, workflow = WORKER_WORKFLOW) {
  return { role: "worker", repository, workflow, run_id: runId, run_attempt: runAttempt };
}

/** A Work operation in graph "graph", pool "default", profile "worker". @param {string} key @param {Record<string, unknown>} [overrides] */
function work(key, overrides = {}) {
  const graphId = typeof overrides.graph_id === "string" ? overrides.graph_id : "graph";
  return { kind: "Work", work_id: digest({ graph_id: graphId, node_key: key }), graph_id: graphId, node_key: key, pool: "default", priority: 3, worker_profile: "worker", payload: { task: key }, depends_on: [], ...overrides };
}

/**
 * Build a valid ledger in memory: each step is `{actor, kind, parameters, operations?, plan?, at?}`
 * (kind "checkpoint" replaces the ledger built so far); `snapshot` requests the worker
 * activation snapshot of one Dispatch over the built ledger.
 * @param {{ledger?: string, steps: Array<Record<string, any>>, snapshot?: {dispatch_id: string, origin?: Record<string, unknown>}}} request
 * @returns {{ledger: string, ids: Array<{commit_id: string, request_id: string, dispatches: string[]}>, snapshot?: Record<string, any>}}
 */
function buildLedger({ ledger = "", steps, snapshot }) {
  let state = ledger === "" ? newProjection() : replayLedger(ledger);
  const ids = [];
  for (const step of steps) {
    const at = step.at ?? 0;
    if (step.kind === "checkpoint") {
      const commit = checkpointCommit(state, step.actor, at);
      ledger = `${canonicalValue(commit)}\n`;
      state = replayLedger(ledger);
      ids.push({ commit_id: commit.id, request_id: commit.request.id, dispatches: [] });
      continue;
    }
    const request = newRequest(step.kind, step.actor, step.parameters);
    const operations = [...(step.operations ?? [])];
    /** @type {string[]} */
    let planned = [];
    if (step.plan) {
      if (step.parameters === null || typeof step.parameters !== "object") throw queueError("request_invalid", "invalid dispatch_next parameters");
      const decision = planDispatch(state, step.parameters, request.id);
      operations.push(...decision.operations.map(op));
      planned = decision.dispatches;
    }
    const commit = buildCommit(state, step.actor, request, operations, at);
    state = appendCommit(state, commit);
    ledger += `${canonicalValue(commit)}\n`;
    ids.push({ commit_id: commit.id, request_id: request.id, dispatches: planned });
  }
  /** @type {{ledger: string, ids: typeof ids, snapshot?: Record<string, any>}} */
  const result = { ledger, ids };
  if (snapshot) {
    const worker = assignmentForDispatch(state, snapshot.dispatch_id);
    const origin = snapshot.origin ?? { role: "worker", repository: state.repository };
    result.snapshot = { version: 6, sha: state.tip === "" ? null : state.tip, transactionLog: ledger, origin, role: "worker", worker };
  }
  return result;
}

/** The worker job's Actions context for one run attempt of a Dispatch. */
function workerContext(dispatchId, runId = "200", runAttempt = 1) {
  return { repo: { owner: "owner", repo: "repo" }, runId: Number(runId), runAttempt, sha: WORKER_REVISION, payload: { inputs: { work_queue_assignment: JSON.stringify({ version: 6, dispatch_id: dispatchId }) } } };
}

/**
 * A ledger with one Dispatch holding one Claim of `works[0]`, launched as run `runId`
 * and (by default) bound to `runId`/`runAttempt`, with the worker's activation snapshot.
 * @param {{bound?: boolean, runId?: string, runAttempt?: number, works?: any[]}} [options]
 */
function workerQueue({ bound = true, runId = "200", runAttempt = 1, works = [work("n1")] } = {}) {
  const planned = buildLedger({
    steps: [
      { actor: producer, kind: "submit", parameters: { work_ids: works.map(node => node.work_id) }, operations: works },
      { actor: dispatcher, kind: "dispatch_next", plan: true, parameters: { pool: "default", max_claims: 1, max_dispatches: 1, concurrency: 16, profiles: PROFILES } },
    ],
  });
  const [dispatchId] = planned.ids[1].dispatches;
  const actor = workerActor(runId, runAttempt);
  const built = buildLedger({
    ledger: planned.ledger,
    snapshot: { dispatch_id: dispatchId },
    steps: [
      { actor: dispatcher, kind: "launch", parameters: { dispatch_id: dispatchId }, operations: [{ kind: "Dispatch", dispatch_id: dispatchId, state: "started", run_id: runId, revision: WORKER_REVISION }] },
      ...(bound ? [{ actor, kind: "bind", parameters: { dispatch_id: dispatchId }, operations: [{ kind: "Bound", dispatch_id: dispatchId, run_id: runId, run_attempt: runAttempt }] }] : []),
    ],
  });
  const { snapshot } = built;
  if (!snapshot) throw new Error("buildLedger returned no worker snapshot");
  return { ledger: built.ledger, dispatchId, snapshot, assignment: snapshot.worker, context: workerContext(dispatchId, runId, runAttempt) };
}

/** The commits of a ledger text, one parsed JSON line each. @param {string} text */
function ledgerCommits(text) {
  return [...iterateJsonl(text, { strict: true })];
}

/**
 * The replayed projection of a ledger (records keyed by ID, as `showSnapshot()` and
 * `replayQueue()` return it), plus `transactions`: the ledger's commits.
 * @param {string} text
 * @returns {Record<string, any>}
 */
function projectLedger(text) {
  return { ...JSON.parse(serializeProjection(text === "" ? newProjection() : replayLedger(text))), transactions: ledgerCommits(text) };
}

/**
 * Stage a `{version: 1, nodes}` plan into
 * `${runnerTemp}/gh-aw/safeoutputs/work-queue/work-queue.intents.jsonl`; returns its receipt.
 * @param {string} runnerTemp @param {string} planText
 */
const stageTestPlan = (runnerTemp, planText) => {
  const file = path.join(runnerTemp, `plan-${process.hrtime.bigint()}.json`);
  fs.writeFileSync(file, planText);
  try {
    return stagePlanFile(file, { env: { RUNNER_TEMP: runnerTemp } });
  } finally {
    fs.rmSync(file, { force: true });
  }
};

/** The intents staged under `runnerTemp` (empty when none were staged). @param {string} runnerTemp */
function stagedIntents(runnerTemp) {
  const file = path.join(runnerTemp, "gh-aw/safeoutputs/work-queue/work-queue.intents.jsonl");
  return fs.existsSync(file) ? ledgerCommits(fs.readFileSync(file, "utf8")) : [];
}

/** The compiled lock file of a worker profile. @param {string} id */
function workerWorkflow(id) {
  return `.github/workflows/${id}.lock.yml`;
}

/** The policy of a step environment: GH_AW_WORK_QUEUE_POLICY or its chunked transport. @param {Record<string, string>} env */
function policyFromEnv(env) {
  if (env.GH_AW_WORK_QUEUE_POLICY !== undefined) return JSON.parse(env.GH_AW_WORK_QUEUE_POLICY);
  const parts = Number(env.GH_AW_WORK_QUEUE_POLICY_PARTS);
  return JSON.parse(Array.from({ length: parts }, (_, index) => env[`GH_AW_WORK_QUEUE_POLICY_${index}`]).join(""));
}

/**
 * The work queue policy compiled into the trusted controls step of `.github/workflows/<name>.lock.yml`,
 * with `${{ github.repository }}` bound to `target`.
 * @param {string} name @param {string} [target]
 */
function compiledDispatcherPolicy(name, target = repository) {
  const root = path.join(__dirname, "../../..");
  // Loaded here, not at import: the repository-level adapter provisions a Go tool.
  const { readDocumentMetadata } = require(path.join(root, "scripts/markdown_metadata_test_adapter.cjs"));
  const source = fs.readFileSync(path.join(root, `.github/workflows/${name}.lock.yml`), "utf8");
  const steps = readDocumentMetadata(source).value?.jobs?.safe_outputs?.steps ?? [];
  const controls = steps.find(step => step?.id === "work_queue_controls");
  if (!controls?.env) throw new Error(`${name}.lock.yml has no work_queue_controls step`);
  const env = Object.fromEntries(Object.entries(controls.env).map(([key, value]) => [key, typeof value === "string" ? value.replaceAll("${{ github.repository }}", target) : value]));
  return policyFromEnv(env);
}

/**
 * The Work operation a trusted submit admits for one staged plan node that names its
 * graph, node key, pool and worker profile; the pool's compiled deadline applies.
 * @param {Record<string, any>} node @param {any} [policy]
 */
function planWork(node, policy) {
  const deadline = policy?.pools?.[node.pool]?.deadline;
  return { kind: "Work", work_id: digest({ graph_id: node.graph_id, node_key: node.node_key }), priority: 3, depends_on: [], ...node, ...(deadline ? { deadline } : {}) };
}

/**
 * A ledger built step by step in memory. Steps are batched until a read or a
 * planned dispatch needs them; `onCommit(text)` sees the ledger after every commit,
 * as a store publishing one Git commit per append would.
 * @param {{onCommit?: (text: string) => void}} [options]
 */
function testLedger({ onCommit = () => {} } = {}) {
  /** @type {string[]} */
  let lines = [];
  /** @type {Array<Record<string, unknown>>} */
  const pending = [];
  /** @type {Record<string, any> | null} */
  let projected = null;
  /** Claim operations per Dispatch, as their dispatch_next committed them. */
  const claimsOf = new Map();
  let requests = 0;
  const run = steps => {
    const built = buildLedger({ ledger: lines.map(line => `${line}\n`).join(""), steps });
    const next = built.ledger.split("\n").filter(line => line !== "");
    // A checkpoint runs alone and replaces the ledger; other steps each append one line.
    const commits = steps[0].kind === "checkpoint" ? [next] : steps.map((_, index) => next.slice(0, lines.length + index + 1));
    for (const commit of commits) onCommit(commit.map(line => `${line}\n`).join(""));
    lines = next;
    projected = null;
  };
  const flush = () => {
    if (pending.length) run(pending.splice(0));
  };
  const ledger = {
    /** The ledger text with every step committed. */
    text: () => (flush(), lines.map(line => `${line}\n`).join("")),
    /** The replayed projection of the ledger. */
    state: () => {
      const text = ledger.text();
      const state = projected ?? projectLedger(text);
      projected = state;
      return state;
    },
    /** The projection's Work in admission order. */
    works: () => Object.values(ledger.state().works).sort((left, right) => left.position.commit - right.position.commit || left.position.operation - right.position.operation),
    /** Queue one commit. */
    commit(actor, kind, parameters, operations) {
      pending.push({ actor, kind, parameters, operations, at: 1 });
    },
    /** Submit Work operations (a fresh producer run each time). @param {any[]} works */
    submit(works, actor = { ...producer, run_id: String(10 + requests++) }) {
      ledger.commit(actor, "submit", { work_ids: works.map(entry => entry.work_id) }, works);
    },
    /** Admit the staged plan nodes the ledger does not hold yet; returns their Work. */
    admit(nodes, policy) {
      const known = ledger.state().works;
      const fresh = nodes.map(node => planWork(node, policy)).filter(entry => !Object.hasOwn(known, entry.work_id));
      if (fresh.length) ledger.submit(fresh);
      return fresh;
    },
    /** Plan and commit one dispatch_next; returns the Claim operations it committed (none: no commit). */
    dispatchNext(parameters, actor = dispatcher) {
      flush();
      try {
        run([{ actor, kind: "dispatch_next", plan: true, parameters, at: 1 }]);
      } catch (error) {
        // Nothing to claim: an empty commit is refused, as the dispatcher skips it.
        if (error instanceof Error && error.message.includes("QueueCommit requires 1..256 operations")) return [];
        throw error;
      }
      const claims = JSON.parse(lines[lines.length - 1]).operations.filter(operation => operation.kind === "Claim");
      for (const claim of claims) claimsOf.set(claim.dispatch_id, [...(claimsOf.get(claim.dispatch_id) ?? []), claim]);
      return claims;
    },
    /** Record a launch: the Dispatch started as run `runId`. */
    launch(dispatchId, actor, runId, revision = WORKER_REVISION) {
      ledger.commit(actor, "launch", { dispatch_id: dispatchId }, [{ kind: "Dispatch", dispatch_id: dispatchId, state: "started", run_id: runId, revision }]);
    },
    bind(dispatchId, actor) {
      ledger.commit(actor, "bind", { dispatch_id: dispatchId }, [{ kind: "Bound", dispatch_id: dispatchId, run_id: actor.run_id, run_attempt: actor.run_attempt }]);
    },
    /**
     * Finish every Claim of a Dispatch: `outcome` is "completed" or "failed" for all of them,
     * or per handle (default completed).
     * @param {string} dispatchId @param {any} actor @param {string | Record<string, string>} [outcome]
     */
    finish(dispatchId, actor, outcome = {}) {
      const outcomeOf = claim => (typeof outcome === "string" ? outcome : (outcome[claim.handle] ?? "completed"));
      const operations = (claimsOf.get(dispatchId) ?? []).map(claim =>
        outcomeOf(claim) === "completed"
          ? { kind: "Completion", work_id: claim.work_id, claim_id: claim.claim_id, dispatch_id: dispatchId, claim_handle: claim.handle, effects: [] }
          : { kind: "ClaimCancellation", work_id: claim.work_id, claim_id: claim.claim_id, reason: "worker_failed" }
      );
      ledger.commit(actor, "finish", { dispatch_id: dispatchId }, operations);
    },
    release(dispatchId, reason = "run_missing", actor = reconciler) {
      ledger.commit(actor, "release", { dispatch_id: dispatchId, reason }, [{ kind: "Release", dispatch_id: dispatchId, reason }]);
    },
    cancel(workId, reason = "attempts_exhausted", actor = administrator) {
      ledger.commit(actor, "cancel_work", { work_ids: [workId], reason }, [{ kind: "WorkCancellation", work_id: workId, reason }]);
    },
    /** Replace the ledger with one checkpoint commit. */
    checkpoint(actor = reconciler) {
      flush();
      run([{ actor, kind: "checkpoint", at: 1 }]);
    },
    /** The worker assignment of one Dispatch, as its activation snapshot carries it. */
    assignment(dispatchId) {
      const built = buildLedger({ ledger: ledger.text(), steps: [], snapshot: { dispatch_id: dispatchId } });
      if (!built.snapshot) throw new Error("buildLedger returned no worker snapshot");
      return built.snapshot.worker;
    },
  };
  return ledger;
}

module.exports = {
  buildLedger,
  compiledDispatcherPolicy,
  dispatcher,
  ledgerCommits,
  policyAllowsWorker,
  policyFromEnv,
  producer,
  projectLedger,
  repository,
  stagePlan: stageTestPlan,
  stagedIntents,
  temporaryDirectory,
  testLedger,
  work,
  workerActor,
  workerQueue,
  workerWorkflow,
};
