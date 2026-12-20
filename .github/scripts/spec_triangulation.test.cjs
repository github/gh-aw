"use strict";

const assert = require("node:assert/strict");
const { test } = require("node:test");
const { parseTrace, validateScenario, signature, ScenarioError } = require("./spec_triangulation.cjs");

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

test("signatures are stable for equal findings and differ otherwise", () => {
  const first = signature("work-queue", "differential", ["dispatch_next", "ok", "ownership_conflict"]);
  assert.match(first, /^[0-9a-f]{12}$/);
  assert.equal(signature("work-queue", "differential", ["dispatch_next", "ok", "ownership_conflict"]), first);
  assert.notEqual(signature("work-queue", "differential", ["dispatch_next", "ownership_conflict", "ok"]), first);
  assert.notEqual(signature("other", "differential", ["dispatch_next", "ok", "ownership_conflict"]), first);
});
