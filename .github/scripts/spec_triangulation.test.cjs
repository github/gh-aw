"use strict";

const assert = require("node:assert/strict");
const { test } = require("node:test");
const { parseTrace, validateScenario, signature, refinementMismatch, ScenarioError } = require("./spec_triangulation.cjs");

const TWO_STATES = `---------------- MODULE tr_0_0 -----------------
STATE_1 ==
/\\ work = << [state |-> "none", attempts |-> 0, pos |-> 0, claim |-> 0],
   [state |-> "none", attempts |-> 0, pos |-> 0, claim |-> 0] >>
/\\ log = <<>>
/\\ dispatcher = <<"none", "none">>
/\\ blocked = {}


STATE_2 ==
/\\ work = << [state |-> "available", attempts |-> 0, pos |-> 1, claim |-> 0],
   [state |-> "none", attempts |-> 0, pos |-> 0, claim |-> 0] >>
/\\ log = <<[action |-> "Submit", work |-> 1, slot |-> 0]>>
/\\ dispatcher = <<"none", "none">>
/\\ blocked = {1, 2}


=================================================
`;

const SCENARIO = {
  name: "urgent-dependent",
  description: "fixture",
  constants: { NumWorks: 3, Priority: [3, 1, 2], Blockers: [[], [1], []], DispatchSlots: 6, Concurrency: 2, MaxAttempts: 2, MaxRunAttempts: 2 },
  mute: ["CancelWork"],
  require_actions: ["Plan"],
  seed: 2,
  depth: 80,
  traces: 300,
  faults: { conflict: 0.1, ambiguous: 0.05 },
  mutations: 200,
};

const withConstants = constants => ({ ...SCENARIO, constants: { ...SCENARIO.constants, ...constants } });

test("parseTrace reads every STATE block of a TLC trace file", () => {
  const states = parseTrace(TWO_STATES);
  assert.equal(states.length, 2);
  assert.deepEqual(states[0], {
    work: [
      { state: "none", attempts: 0, pos: 0, claim: 0 },
      { state: "none", attempts: 0, pos: 0, claim: 0 },
    ],
    log: [],
    dispatcher: ["none", "none"],
    blocked: [],
  });
  assert.deepEqual(states[1].work[0], { state: "available", attempts: 0, pos: 1, claim: 0 });
  assert.deepEqual(states[1].log, [{ action: "Submit", work: 1, slot: 0 }]);
  assert.deepEqual(states[1].blocked, [1, 2]);
});

test("validateScenario accepts a committed scenario", () => {
  const scenario = validateScenario(SCENARIO);
  assert.equal(scenario.name, "urgent-dependent");
  assert.deepEqual(scenario.faults, { conflict: 0.1, ambiguous: 0.05 });
});

test("validateScenario rejects a string priority", () => {
  assert.throws(() => validateScenario(withConstants({ Priority: [3, "1", 2] })), ScenarioError);
});

test("validateScenario rejects a forward blocker", () => {
  assert.throws(() => validateScenario(withConstants({ Blockers: [[2], [], []] })), ScenarioError);
  assert.throws(() => validateScenario(withConstants({ Blockers: [[], [2], []] })), ScenarioError);
});

test("validateScenario rejects an unknown key", () => {
  assert.throws(() => validateScenario({ ...SCENARIO, extra: true }), /scenario_invalid: scenario has unknown key "extra"/);
  assert.throws(() => validateScenario(withConstants({ Extra: 1 })), ScenarioError);
});

// A plug-in whose abstraction is the step state itself and whose comparison
// reports the first differing work[w].state.
const STUB_PLUGIN = {
  abstract: state => JSON.parse(state),
  compare: (tla, abstraction) => {
    for (let w = 0; w < tla.work.length; w++) {
      if (tla.work[w].state !== abstraction.work[w].state) return { path: `work[${w + 1}].state`, tla: tla.work[w].state, impl: abstraction.work[w].state };
    }
    return null;
  },
};

const workState = (...states) => ({ work: states.map(state => ({ state })) });
const REFINEMENT_TRACE = { states: [workState("none", "none"), workState("available", "none"), workState("available", "available")] };
const REFINEMENT_ITEM = {
  case: { op: "runtime_trace", input: { steps: [{ op: "submit" }, { op: "submit" }] } },
  tags: [
    { step: 0, state: 1, action: "Submit" },
    { step: 1, state: 2, action: "Submit" },
  ],
  context: {},
};
const runtimeResult = (...states) => ({ ok: true, value: { steps: states.map(state => ({ ok: true, dispatches: [], state: JSON.stringify(state), artifacts: [] })) } });

test("refinementMismatch accepts a runtime ledger equal to every TLA+ state", () => {
  const result = runtimeResult(workState("available", "none"), workState("available", "available"));
  assert.equal(refinementMismatch(STUB_PLUGIN, REFINEMENT_ITEM, result, REFINEMENT_TRACE), null);
});

test("refinementMismatch names the first diverging state path", () => {
  const result = runtimeResult(workState("available", "none"), workState("claimed", "available"));
  const found = refinementMismatch(STUB_PLUGIN, REFINEMENT_ITEM, result, REFINEMENT_TRACE);
  assert.equal(found?.path, "work[1].state");
  assert.equal(found?.tag.action, "Submit");
  assert.equal(found?.step, 1);
  assert.equal(found?.code, "ok");
  assert.deepEqual(found?.mismatch, { path: "work[1].state", tla: "available", impl: "claimed" });
});

test("refinementMismatch reports a rejected case", () => {
  const found = refinementMismatch(STUB_PLUGIN, REFINEMENT_ITEM, { ok: false, code: "request_invalid" }, REFINEMENT_TRACE);
  assert.equal(found?.path, "case");
  assert.equal(found?.code, "request_invalid");
  assert.equal(found?.tag, null);
});

test("signatures are stable for equal findings and differ otherwise", () => {
  const first = signature("work-queue", "differential", ["dispatch_next", "ok", "ownership_conflict"]);
  assert.match(first, /^[0-9a-f]{12}$/);
  assert.equal(signature("work-queue", "differential", ["dispatch_next", "ok", "ownership_conflict"]), first);
  assert.notEqual(signature("work-queue", "differential", ["dispatch_next", "ownership_conflict", "ok"]), first);
  assert.notEqual(signature("other", "differential", ["dispatch_next", "ok", "ownership_conflict"]), first);
});
