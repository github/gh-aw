"use strict";

// Deterministic v6 ledgers shared by the JS and Go replay engines. The committed
// fixture is regenerated from this script; Go must reproduce every expectation.
const h = require("./work_queue_test_helpers.cjs");
const { buildCommit, checkpointCommit, newRequest, replayTransactions, requestId, serializeProjection } = require("./work_queue_replay.cjs");
const { assignmentForDispatch, planDispatch } = require("./work_queue_scheduler.cjs");
const { continuationChild } = require("./work_queue_graph.cjs");

const NEXT_PARAMETERS = { pool: "default", max_claims: 16, max_dispatches: 16, concurrency: 2, profiles: h.PROFILES };
const NEXT_REQUEST = "request:prefix-fixture";
const RESOURCE = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "9007199254740993", number: "7" };
const BACKING = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "8", number: "8" };
const APPROVAL = { kind: "issue", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "55", number: "5" };
const CARD = { kind: "project_item", host: "github.com", repository: "owner/repo", repository_id: "1", resource_id: "PVTI_fixture", number: "7" };

const dispatcherRun = runId => ({ ...h.dispatcher, run_id: runId });

function summary(state) {
  const decision = planDispatch(state, NEXT_PARAMETERS, NEXT_REQUEST);
  return {
    tip: state.tip,
    commits: state.commits,
    stats: state.stats,
    works: Object.fromEntries([...state.works.values()].map(work => [work.node_key, { state: work.state, attempts: work.attempts }])),
    dispatches: Object.fromEntries([...state.dispatches.values()].map(dispatch => [dispatch.dispatch_id, dispatch.state])),
    next: { keys: decision.operations.map(operation => state.works.get(operation.work_id).node_key), reason: decision.reason },
  };
}

/** An unvalidated commit appended to a log prefix (for rejection fixtures). */
function raw(log, actor, kind, parameters, operations, at = 1) {
  return buildCommit(replayTransactions(log), actor, newRequest(kind, actor, parameters), operations, at);
}

function lifecycle() {
  const a = h.work("a");
  const b = h.work("b", { depends_on: [{ kind: "work", work_id: a.work_id }] });
  const c = h.work("c", { depends_on: [{ kind: "issue", resource: RESOURCE, condition: "completed" }] });
  const d = h.work("d", { priority: 1 });
  let log = h.submit([], [a, b, c, d]);
  const waiting = { kind: "Observation", observation_id: "o-waiting", resource: RESOURCE, condition: "completed", state: "waiting" };
  let step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("101"), [waiting]);
  log = step.log;
  const [dispatchD, dispatchA] = step.decision.dispatches;
  log = h.launch(log, dispatchD, true, dispatcherRun("101"), "7");
  log = h.launch(log, dispatchA, false, dispatcherRun("101"));
  const run7 = h.workerActor("7");
  log = h.bind(log, dispatchD, run7);
  log = h.finish(log, dispatchD, run7, {}, [{ kind: "create_issue", resource: { repository: "owner/repo", number: 42 } }]);
  const ready = { kind: "Observation", observation_id: "o-ready", resource: RESOURCE, condition: "completed", state: "ready", state_reason: "completed" };
  step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("102"), [ready]);
  log = step.log;
  const [dispatchA2, dispatchC] = step.decision.dispatches;
  log = h.launch(log, dispatchA2, true, dispatcherRun("102"), "8");
  const run8 = h.workerActor("8");
  log = h.bind(log, dispatchA2, run8);
  log = h.finish(log, dispatchA2, run8, { h1: "failed" }, [], { h1: "Required alert details were unavailable" });
  log = h.release(log, dispatchC, "run_missing");
  log = h.commit(log, h.producer, "cancel_work", { work_ids: [c.work_id], reason: "operator" }, [{ kind: "WorkCancellation", work_id: c.work_id, reason: "operator" }]);
  const claimD = replayTransactions(log).dispatches.get(dispatchD).claims[0];
  const links = [
    { kind: "TrackerLink", work_id: d.work_id, tracker: BACKING },
    { kind: "TrackerUpdate", work_id: d.work_id, update_id: "IC_1", claim_id: claimD },
    { kind: "TrackerLink", work_id: b.work_id, tracker: CARD },
  ];
  log = h.commit(log, h.projector, "tracker_link", { operations: links }, links);
  step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("103"));
  log = step.log;
  const [dispatchA3] = step.decision.dispatches;
  log = h.launch(log, dispatchA3, true, dispatcherRun("103"), "9");
  log = h.bind(log, dispatchA3, h.workerActor("9", 1));
  log = h.bind(log, dispatchA3, h.workerActor("9", 2));
  log = h.finish(log, dispatchA3, h.workerActor("9", 2), {}, [{ kind: "create_pull_request", resource: { repository: "owner/repo", number: 43 } }]);
  step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("104"));
  log = step.log;
  const [dispatchB] = step.decision.dispatches;
  return { log, dispatchB, dispatchA3, claimD };
}

function rejections(log, { dispatchB, dispatchA3 }) {
  const state = replayTransactions(log);
  const claimB = state.dispatches.get(dispatchB).claims[0];
  const claimA = state.dispatches.get(dispatchA3).claims[0];
  const a = h.work("a");
  const b = h.work("b", { depends_on: [{ kind: "work", work_id: a.work_id }] });
  const started = h.launch(log, dispatchB, true, dispatcherRun("104"), "11");
  const bound = h.bind(started, dispatchB, h.workerActor("11"));
  const completeB = [{ kind: "Completion", work_id: b.work_id, claim_id: claimB, dispatch_id: dispatchB, claim_handle: "h1", effects: [] }];
  const launchB = { dispatch_id: dispatchB };
  const startedB = [{ kind: "Dispatch", dispatch_id: dispatchB, state: "started", run_id: "11", revision: h.WORKER_REVISION }];
  const cancelB = message => [{ kind: "ClaimCancellation", work_id: b.work_id, claim_id: claimB, reason: "worker_failed", message }];
  const removedLimit = { ...NEXT_PARAMETERS, per_account_limit: 0 };
  const removedLimitRequest = { id: requestId(dispatcherRun("107"), "dispatch_next", removedLimit), kind: "dispatch_next", parameters: removedLimit };
  const cases = [
    { name: "Completion from another run", prefix: bound, commit: raw(bound, h.workerActor("12"), "finish", launchB, completeB), code: "claim_scope_invalid" },
    {
      name: "Bound from another workflow",
      prefix: started,
      commit: raw(started, h.workerActor("11", 1, ".github/workflows/other.lock.yml"), "bind", launchB, [{ kind: "Bound", dispatch_id: dispatchB, run_id: "11", run_attempt: 1 }]),
      code: "run_binding_conflict",
    },
    { name: "Bound to a second run", prefix: bound, commit: raw(bound, h.workerActor("12"), "bind", launchB, [{ kind: "Bound", dispatch_id: dispatchB, run_id: "12", run_attempt: 1 }]), code: "run_binding_conflict" },
    { name: "Bound before the launch is recorded", prefix: log, commit: raw(log, h.workerActor("11"), "bind", launchB, [{ kind: "Bound", dispatch_id: dispatchB, run_id: "11", run_attempt: 1 }]), code: "dispatch_state_conflict" },
    {
      name: "Bound by a run the dispatcher did not launch",
      prefix: started,
      commit: raw(started, h.workerActor("12"), "bind", launchB, [{ kind: "Bound", dispatch_id: dispatchB, run_id: "12", run_attempt: 1 }]),
      code: "run_binding_conflict",
    },
    { name: "Dispatch started without its launched run", prefix: log, commit: raw(log, dispatcherRun("104"), "launch", launchB, [{ kind: "Dispatch", dispatch_id: dispatchB, state: "started" }]), code: "request_invalid" },
    {
      name: "Dispatch started with an abbreviated revision",
      prefix: log,
      commit: raw(log, dispatcherRun("104"), "launch", launchB, [{ kind: "Dispatch", dispatch_id: dispatchB, state: "started", run_id: "11", revision: "c".repeat(7) }]),
      code: "request_invalid",
    },
    {
      name: "Completion of an already completed Claim",
      prefix: log,
      commit: raw(log, h.workerActor("9", 1), "finish", { dispatch_id: dispatchA3 }, [{ kind: "Completion", work_id: a.work_id, claim_id: claimA, dispatch_id: dispatchA3, claim_handle: "h1", effects: [] }]),
      code: "claim_ineffective",
    },
    {
      name: "worker WorkCancellation outside finish",
      prefix: bound,
      commit: raw(bound, h.workerActor("11"), "release", { dispatch_id: dispatchB, reason: "operator" }, [{ kind: "WorkCancellation", work_id: b.work_id, reason: "operator" }]),
      code: "unauthorized_operation",
    },
    {
      name: "dispatcher Release other than launch_failed",
      prefix: started,
      commit: raw(started, dispatcherRun("104"), "release", { dispatch_id: dispatchB, reason: "operator" }, [{ kind: "Release", dispatch_id: dispatchB, reason: "operator" }]),
      code: "unauthorized_operation",
    },
    {
      name: "cancel claimed Work before release",
      prefix: bound,
      commit: raw(bound, h.producer, "cancel_work", { work_ids: [b.work_id], reason: "operator" }, [{ kind: "WorkCancellation", work_id: b.work_id, reason: "operator" }]),
      code: "ownership_conflict",
    },
    {
      name: "reason outside the closed enum",
      prefix: bound,
      commit: raw(bound, h.reconciler, "release", { dispatch_id: dispatchB, reason: "operator" }, [{ kind: "Release", dispatch_id: dispatchB, reason: "work_expired" }]),
      code: "reason_invalid",
    },
    { name: "blank ClaimCancellation message", prefix: bound, commit: raw(bound, h.workerActor("11"), "finish", launchB, cancelB("  \n")), code: "request_invalid" },
    { name: "oversized Unicode ClaimCancellation message", prefix: bound, commit: raw(bound, h.workerActor("11"), "finish", launchB, cancelB("é".repeat(512))), code: "resource_limit" },
    {
      name: "Release carrying a message",
      prefix: bound,
      commit: raw(bound, h.reconciler, "release", { dispatch_id: dispatchB, reason: "operator" }, [{ kind: "Release", dispatch_id: dispatchB, reason: "operator", message: "Not here" }]),
      code: "request_invalid",
    },
    { name: "Dispatch started twice", prefix: started, commit: raw(started, dispatcherRun("105"), "launch", launchB, startedB), code: "dispatch_state_conflict" },
    {
      name: "operation not allowed for the request kind",
      prefix: log,
      commit: raw(log, h.reconciler, "release", { dispatch_id: dispatchB, reason: "operator" }, [{ kind: "Claim", work_id: b.work_id, claim_id: "c_x", dispatch_id: "d_x", handle: "h1" }]),
      code: "request_invalid",
    },
    { name: "request reused", prefix: started, commit: raw(started, dispatcherRun("104"), "launch", launchB, startedB), code: "request_reused" },
    { name: "commit that does not extend the tip", prefix: started, commit: raw(log, dispatcherRun("106"), "launch", launchB, startedB), code: "ledger_invalid" },
    { name: "foreign repository", prefix: log, commit: raw(log, { ...h.producer, repository: "other/repo" }, "submit", { work_ids: [h.work("e").work_id] }, [h.work("e")]), code: "actor_unauthorized" },
    { name: "Work carrying the removed fairness_key", prefix: log, commit: raw(log, h.producer, "submit", { work_ids: [h.work("e").work_id] }, [{ ...h.work("e"), fairness_key: "" }]), code: "request_invalid" },
    {
      name: "dependency cycle",
      prefix: log,
      commit: raw(log, h.producer, "submit", { work_ids: [h.work("x").work_id, h.work("y").work_id] }, [
        h.work("x", { depends_on: [{ kind: "work", work_id: h.work("y").work_id }] }),
        h.work("y", { depends_on: [{ kind: "work", work_id: h.work("x").work_id }] }),
      ]),
      code: "dependency_cycle",
    },
    {
      name: "project item tracker with a numeric node ID",
      prefix: log,
      commit: raw(log, h.projector, "tracker_link", { operations: [{ kind: "TrackerLink", work_id: a.work_id, tracker: { ...CARD, resource_id: "12" } }] }, [
        { kind: "TrackerLink", work_id: a.work_id, tracker: { ...CARD, resource_id: "12" } },
      ]),
      code: "resource_invalid",
    },
    {
      name: "dispatch_next carrying the removed per_account_limit",
      prefix: log,
      commit: buildCommit(replayTransactions(log), dispatcherRun("107"), removedLimitRequest, [{ kind: "Claim", work_id: b.work_id, claim_id: "c_x", dispatch_id: "d_x", handle: "h1" }], 1),
      code: "request_invalid",
    },
  ];
  // Each case replays fixture.commits, then `extra`, then `commit`.
  return cases.map(({ name, prefix, commit, code }) => ({ name, extra: prefix.slice(log.length), commit, code }));
}

function migration() {
  const actor = { ...h.administrator, workflow: ".github/workflows/agentics-maintenance.yml", run_id: "500", run_attempt: 1 };
  const works = [h.work("m1", { tracker: BACKING }), h.work("m2", { priority: 2 }), h.work("m3")];
  let log = h.commit([], actor, "migrate", { work_ids: works.slice(0, 2).map(work => work.work_id) }, works.slice(0, 2));
  log = h.commit(log, actor, "migrate", { work_ids: [works[2].work_id] }, [works[2]]);
  log = h.submit(log, [h.work("n1")]);
  const late = raw(log, actor, "migrate", { work_ids: [h.work("m4").work_id] }, [h.work("m4")]);
  return { commits: log, canonical: h.ledgerText(log), projection: serializeProjection(replayTransactions(log)), late_migrate: { commit: late, code: "request_invalid" } };
}

function completion(state, dispatchId) {
  const claim = state.claims.get(state.dispatches.get(dispatchId).claims[0]);
  return { kind: "Completion", work_id: claim.work_id, claim_id: claim.claim_id, dispatch_id: dispatchId, claim_handle: claim.handle, effects: [] };
}

function approvalObservation(state, extra = {}) {
  return { kind: "Observation", observation_id: `o-approval-${state}`, resource: APPROVAL, condition: "approved", state, ...extra };
}

/** Queue handoffs: a workqueue continuation, then an issue-gated one released by an approval. */
function continuationLedger() {
  const p = h.work("p", { payload: { task: "audit pages", effect_contract: { kind: "none" } }, subject: RESOURCE });
  let log = h.submit([], [p]);
  let step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("201"));
  log = h.launch(step.log, step.decision.dispatches[0], true, dispatcherRun("201"), "21");
  const dispatchP = step.decision.dispatches[0];
  const run21 = h.workerActor("21");
  log = h.bind(log, dispatchP, run21);
  const boundP = log;
  const c1 = continuationChild(p, { route: "workqueue", message: "Audit page 2", remaining: 1 });
  log = h.commit(log, run21, "finish", { dispatch_id: dispatchP }, [completion(replayTransactions(log), dispatchP), c1]);
  step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("202"));
  const dispatchC1 = step.decision.dispatches[0];
  log = h.launch(step.log, dispatchC1, true, dispatcherRun("202"), "22");
  const run22 = h.workerActor("22");
  log = h.bind(log, dispatchC1, run22);
  const boundC1 = log;
  const c2 = continuationChild(c1, { route: "issue", message: "Audit page 3", remaining: 0 }, APPROVAL);
  log = h.commit(log, run22, "finish", { dispatch_id: dispatchC1 }, [completion(replayTransactions(log), dispatchC1), c2]);
  const gated = log;
  log = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("203"), [approvalObservation("waiting")]).log;
  step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("204"), [approvalObservation("ready", { state_reason: "completed", approved_by: "583231" })]);
  log = step.log;
  const dispatchC2 = step.decision.dispatches[0];
  const state = replayTransactions(log);
  const checkpoint = checkpointCommit(state, h.reconciler, 1);
  const claimRequest = (prefix, run, observations) => {
    const claim = { kind: "Claim", work_id: c2.work_id, claim_id: `c_${run}`, dispatch_id: `d_${run}`, handle: "h1" };
    return raw(prefix, dispatcherRun(run), "dispatch_next", NEXT_PARAMETERS, [...observations, claim]);
  };
  const finishP = operations => raw(boundP, run21, "finish", { dispatch_id: dispatchP }, [completion(replayTransactions(boundP), dispatchP), ...operations]);
  const preexisting = h.submit(boundP, [h.work(c1.node_key)]);
  const boundC2 = h.bind(h.launch(log, dispatchC2, true, dispatcherRun("204"), "24"), dispatchC2, h.workerActor("24"));
  // An ordinary producer cannot mint the continuation member, even for a fresh graph.
  const forged = { ...c1, graph_id: "forged", work_id: h.work(c1.node_key, { graph_id: "forged" }).work_id, depends_on: [] };
  const cases = [
    { name: "continuation with a different worker profile", prefix: boundP, commit: finishP([{ ...c1, worker_profile: "other" }]), code: "request_invalid" },
    { name: "continuation without its parent edge", prefix: boundP, commit: finishP([{ ...c1, depends_on: [] }]), code: "request_invalid" },
    { name: "unpaired continuation", prefix: boundP, commit: raw(boundP, run21, "finish", { dispatch_id: dispatchP }, [c1, completion(replayTransactions(boundP), dispatchP)]), code: "request_invalid" },
    { name: "two continuations for one Completion", prefix: boundP, commit: finishP([c1, c1]), code: "request_invalid" },
    { name: "pre-existing deterministic continuation ID", prefix: preexisting, commit: raw(preexisting, run21, "finish", { dispatch_id: dispatchP }, [completion(replayTransactions(preexisting), dispatchP), c1]), code: "request_invalid" },
    {
      name: "issue continuation gated on completed",
      prefix: boundP,
      commit: finishP([{ ...c1, continuation: { ...c1.continuation, route: "issue", remaining: 0 }, depends_on: [...c1.depends_on, { kind: "issue", resource: APPROVAL, condition: "completed" }] }]),
      code: "request_invalid",
    },
    { name: "oversized Unicode continuation message", prefix: boundP, commit: finishP([{ ...c1, continuation: { ...c1.continuation, message: "é".repeat(8193) } }]), code: "resource_limit" },
    {
      name: "automatic continuation without a smaller budget",
      prefix: boundC1,
      commit: raw(boundC1, run22, "finish", { dispatch_id: dispatchC1 }, [completion(replayTransactions(boundC1), dispatchC1), continuationChild(c1, { route: "workqueue", message: "Audit page 3", remaining: 1 })]),
      code: "request_invalid",
    },
    { name: "submit minting a continuation", prefix: log, commit: raw(log, h.producer, "submit", { work_ids: [forged.work_id] }, [forged]), code: "request_invalid" },
    { name: "Claim before approval", prefix: gated, commit: claimRequest(gated, "205", []), code: "approval_required" },
    {
      name: "Claim on a completed observation of the approval Issue",
      prefix: gated,
      commit: claimRequest(gated, "206", [{ kind: "Observation", observation_id: "o-completed", resource: APPROVAL, condition: "completed", state: "ready", state_reason: "completed" }]),
      code: "approval_required",
    },
    {
      name: "approved_by on a completed gate",
      prefix: gated,
      commit: claimRequest(gated, "207", [{ kind: "Observation", observation_id: "o-closer", resource: APPROVAL, condition: "completed", state: "ready", state_reason: "completed", approved_by: "583231" }]),
      code: "observation_invalid",
    },
    { name: "ready approval without its approver", prefix: gated, commit: claimRequest(gated, "208", [approvalObservation("ready", { state_reason: "completed" })]), code: "observation_invalid" },
    { name: "approval closed as not planned", prefix: gated, commit: claimRequest(gated, "209", [approvalObservation("ready", { state_reason: "not_planned", approved_by: "583231" })]), code: "observation_invalid" },
    {
      name: "second successor pinned to one approval Issue",
      prefix: boundC2,
      commit: raw(boundC2, h.workerActor("24"), "finish", { dispatch_id: dispatchC2 }, [completion(replayTransactions(boundC2), dispatchC2), continuationChild(c2, { route: "issue", message: "Audit page 4", remaining: 0 }, APPROVAL)]),
      code: "issue_binding_conflict",
    },
  ];
  return {
    commits: log,
    canonical: h.ledgerText(log),
    prefixes: log.map((_, index) => summary(replayTransactions(log.slice(0, index + 1)))),
    projection: serializeProjection(state),
    assignment: assignmentForDispatch(state, dispatchC2),
    checkpoint: { commit: checkpoint, projection: serializeProjection(replayTransactions([checkpoint])) },
    // Each case replays continuation.commits[0:base], then `extra`, then `commit`.
    rejections: cases.map(({ name, prefix, commit, code }) => {
      const diverged = prefix.findIndex((entry, index) => entry !== log[index]);
      const base = diverged === -1 ? Math.min(prefix.length, log.length) : diverged;
      return { name, base, extra: prefix.slice(base), commit, code };
    }),
  };
}

/** Maintainer steering through the projector: recorded, replayed idempotently, bounded, delivered with a Claim. */
function steeringLedger() {
  const s = h.work("s");
  const t = h.work("t");
  const steer = (work, comment_id, message) => ({ kind: "WorkSteer", work_id: work.work_id, comment_id, message });
  const link = operations => h.commit(log, h.projector, "tracker_link", { operations }, operations);
  let log = h.submit([], [s, t]);
  log = link([{ kind: "TrackerLink", work_id: s.work_id, tracker: BACKING }, steer(s, "IC_10", "Only touch Go files")]);
  const step = h.dispatchNext(log, NEXT_PARAMETERS, dispatcherRun("301"));
  log = step.log;
  const claimed = replayTransactions(log);
  const dispatchOf = work => step.decision.dispatches.find(id => claimed.claims.get(claimed.dispatches.get(id).claims[0]).work_id === work.work_id);
  const dispatchS = dispatchOf(s);
  const dispatchT = dispatchOf(t);
  log = h.launch(log, dispatchT, true, dispatcherRun("301"), "31");
  log = h.bind(log, dispatchT, h.workerActor("31"));
  log = h.finish(log, dispatchT, h.workerActor("31"));
  log = h.launch(log, dispatchS, true, dispatcherRun("301"), "32");
  log = h.bind(log, dispatchS, h.workerActor("32"));
  log = link([steer(s, "IC_11", "Skip generated files")]);
  log = link([steer(s, "IC_10", "Only touch Go files")]);
  const state = replayTransactions(log);
  const checkpoint = checkpointCommit(state, h.reconciler, 1);
  let full = log;
  for (let index = 20; index <= 25; index++) full = h.commit(full, h.projector, "tracker_link", { operations: [steer(s, `IC_${index}`, `Note ${index}`)] }, [steer(s, `IC_${index}`, `Note ${index}`)]);
  const ninth = [steer(s, "IC_26", "Note 26")];
  const linked = operations => raw(log, h.projector, "tracker_link", { operations }, operations);
  const cases = [
    { name: "steer of terminal Work", prefix: log, commit: linked([steer(t, "IC_12", "Too late")]), code: "work_terminal" },
    { name: "steer by a producer", prefix: log, commit: raw(log, h.producer, "tracker_link", { operations: [steer(s, "IC_13", "Not mine")] }, [steer(s, "IC_13", "Not mine")]), code: "unauthorized_operation" },
    { name: "steer inside cancel_work", prefix: log, commit: raw(log, h.producer, "cancel_work", { work_ids: [s.work_id], reason: "operator" }, [steer(s, "IC_14", "Wrong request")]), code: "request_invalid" },
    { name: "blank steer message", prefix: log, commit: linked([steer(s, "IC_15", "  \n")]), code: "request_invalid" },
    { name: "oversized Unicode steer message", prefix: log, commit: linked([steer(s, "IC_16", "é".repeat(512))]), code: "resource_limit" },
    { name: "ninth steering message", prefix: full, commit: raw(full, h.projector, "tracker_link", { operations: ninth }, ninth), code: "resource_limit" },
    { name: "steer of missing Work", prefix: log, commit: linked([steer(h.work("zz"), "IC_17", "Nobody home")]), code: "work_missing" },
    { name: "steer with an empty comment ID", prefix: log, commit: linked([steer(s, "", "No comment")]), code: "ledger_invalid" },
  ];
  return {
    commits: log,
    canonical: h.ledgerText(log),
    prefixes: log.map((_, index) => summary(replayTransactions(log.slice(0, index + 1)))),
    projection: serializeProjection(state),
    assignment: assignmentForDispatch(state, dispatchS),
    checkpoint: { commit: checkpoint, projection: serializeProjection(replayTransactions([checkpoint])) },
    // Each case replays steering.commits[0:base], then `extra`, then `commit`.
    rejections: cases.map(({ name, prefix, commit, code }) => {
      const diverged = prefix.findIndex((entry, index) => entry !== log[index]);
      const base = diverged === -1 ? Math.min(prefix.length, log.length) : diverged;
      return { name, base, extra: prefix.slice(base), commit, code };
    }),
  };
}

function deadlineLedger() {
  const x = h.work("x", { deadline: 1 });
  const y = h.work("y", { depends_on: [{ kind: "work", work_id: x.work_id }] });
  const z = h.work("z", { deadline: 4320 });
  let log = h.commit([], h.producer, "submit", { work_ids: [x.work_id, y.work_id, z.work_id] }, [x, y, z], 1000);
  const submitOnly = log;
  const cancelX = { kind: "WorkCancellation", work_id: x.work_id, reason: "deadline_exceeded" };
  const cancelY = { kind: "WorkCancellation", work_id: y.work_id, reason: "dependency_failed" };
  log = h.commit(log, h.reconciler, "cancel_work", { work_ids: [x.work_id], reason: "deadline_exceeded" }, [cancelX], 61000);
  log = h.commit(log, h.reconciler, "cancel_work", { work_ids: [y.work_id], reason: "dependency_failed" }, [cancelY], 61001);
  const state = replayTransactions(log);
  const checkpoint = checkpointCommit(state, h.reconciler, 1);
  const badDeadline = h.work("q", { deadline: 0 });
  const rejections = [
    {
      name: "deadline_exceeded before the deadline",
      base: 1,
      extra: [],
      commit: raw(submitOnly, h.reconciler, "cancel_work", { work_ids: [x.work_id], reason: "deadline_exceeded" }, [cancelX], 60999),
      code: "request_invalid",
    },
    {
      name: "deadline_exceeded without a deadline",
      base: 1,
      extra: [],
      commit: raw(submitOnly, h.reconciler, "cancel_work", { work_ids: [y.work_id], reason: "deadline_exceeded" }, [{ kind: "WorkCancellation", work_id: y.work_id, reason: "deadline_exceeded" }], 61000),
      code: "request_invalid",
    },
    {
      name: "dependency_failed with a live predecessor",
      base: 1,
      extra: [],
      commit: raw(submitOnly, h.reconciler, "cancel_work", { work_ids: [y.work_id], reason: "dependency_failed" }, [cancelY], 61000),
      code: "request_invalid",
    },
    {
      name: "deadline_exceeded by a dispatcher",
      base: 1,
      extra: [],
      commit: raw(submitOnly, h.dispatcher, "cancel_work", { work_ids: [x.work_id], reason: "deadline_exceeded" }, [cancelX], 61000),
      code: "unauthorized_operation",
    },
    {
      name: "deadline below its bound",
      base: 1,
      extra: [],
      commit: raw(submitOnly, h.producer, "submit", { work_ids: [badDeadline.work_id] }, [badDeadline], 1001),
      code: "ledger_invalid",
    },
  ];
  return {
    commits: log,
    canonical: h.ledgerText(log),
    projection: serializeProjection(state),
    checkpoint: { commit: checkpoint, projection: serializeProjection(replayTransactions([checkpoint])) },
    rejections,
  };
}

function buildFixtures() {
  const scenario = lifecycle();
  const { log } = scenario;
  const state = replayTransactions(log);
  const checkpoint = checkpointCommit(state, h.reconciler, 1);
  return {
    version: 6,
    description: "Generated by work_queue_conformance_fixture_generator.cjs; Go and JS must reproduce every prefix summary, projection, rejection code and plan.",
    next_parameters: NEXT_PARAMETERS,
    next_request_id: NEXT_REQUEST,
    commits: log,
    canonical: h.ledgerText(log),
    prefixes: log.map((_, index) => summary(replayTransactions(log.slice(0, index + 1)))),
    projection: serializeProjection(state),
    assignment: assignmentForDispatch(state, scenario.dispatchB),
    checkpoint: { commit: checkpoint, projection: serializeProjection(replayTransactions([checkpoint])) },
    rejections: rejections(log, scenario),
    migration: migration(),
    continuation: continuationLedger(),
    steering: steeringLedger(),
    deadline: deadlineLedger(),
  };
}

if (require.main === module) process.stdout.write(JSON.stringify(buildFixtures(), null, 2) + "\n");

module.exports = { NEXT_PARAMETERS, NEXT_REQUEST, buildFixtures };
