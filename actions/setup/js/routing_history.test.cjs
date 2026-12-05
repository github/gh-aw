import { describe, expect, it } from "vitest";

const req = require;
const vectors = req("./fixtures/routing-history/aw2-reducer.json");
const { applyRun, averages, emptyState, trimRuns } = req("./routing_history.cjs");

// Numbers agree to a relative tolerance of 1e-9 (vectors.arithmetic); everything else exactly.
function expectSame(actual, expected, path = "state") {
  if (typeof expected === "number" && typeof actual === "number") {
    const scale = Math.max(Math.abs(expected), Math.abs(actual));
    if (Math.abs(actual - expected) > Math.max(1e-12, 1e-9 * scale)) throw new Error(`${path}: expected ${expected}, received ${actual}`);
    return;
  }
  if (expected === null || typeof expected !== "object") {
    if (actual !== expected) throw new Error(`${path}: expected ${JSON.stringify(expected)}, received ${JSON.stringify(actual)}`);
    return;
  }
  expect(Array.isArray(actual), path).toBe(Array.isArray(expected));
  expect(Object.keys(actual ?? {}).sort(), path).toEqual(Object.keys(expected).sort());
  for (const key of Object.keys(expected)) expectSame(actual[key], expected[key], `${path}.${key}`);
}

// Project away post-AW2 fields when comparing against frozen AW-2 oracle fixtures that omit them,
// while still asserting exact `unexplained` counts and every AW-2 field.
function stripPostAW2State(state, expected) {
  const copy = structuredClone(state);
  if (!Object.hasOwn(expected, "unexplained_window")) delete copy.unexplained_window;
  return copy;
}

function stripPostAW2Lines(lines, expected) {
  return lines.map((entry, idx) => {
    const copy = { ...entry };
    const exp = expected[idx];
    if (!exp || !Object.hasOwn(exp, "unexplained")) delete copy.unexplained;
    return copy;
  });
}

// Per-step expectations reduce each pair's history to its length and newest entry.
function project(state) {
  const projected = structuredClone(state);
  for (const scope of Object.values(projected.scopes)) {
    for (const pair of Object.values(scope.pairs)) {
      pair.history = { length: pair.history.length, newest: pair.history.at(-1) ?? null };
    }
  }
  return projected;
}

describe("routing history oracle vectors", () => {
  it.each(vectors.timelines.map(timeline => [timeline.name, timeline]))("replays the %s timeline", (_name, timeline) => {
    let state = timeline.initial.state;
    let runs = [];
    timeline.steps.forEach((step, index) => {
      const result = applyRun(state, runs, step.run);
      expectSame(stripPostAW2Lines(result.lines, step.lines), step.lines, `${timeline.name}[${index}].lines`);
      expectSame(stripPostAW2State(project(result.state), step.state), step.state, `${timeline.name}[${index}].state`);
      state = result.state;
      runs = trimRuns([...runs, ...result.lines]);
    });
    expectSame(stripPostAW2State(state, timeline.final.state), timeline.final.state, `${timeline.name}.final`);
  });

  it.each(vectors.cases.filter(vector => vector.run).map(vector => [vector.name, vector]))("%s", (_name, vector) => {
    const before = structuredClone(vector.state);
    const result = applyRun(vector.state, vector.runs, vector.run, { bounds: vector.bounds });
    expectSame(stripPostAW2State(result.state, vector.expect.state), vector.expect.state);
    expectSame(stripPostAW2Lines(result.lines, vector.expect.lines), vector.expect.lines, "lines");
    if (vector.expect.runs) expectSame(stripPostAW2Lines(trimRuns([...vector.runs, ...result.lines], vector.bounds), vector.expect.runs), vector.expect.runs, "runs");
    expect(vector.state).toEqual(before);
  });
});

describe("routing history state", () => {
  it("starts empty, as a missing branch reads", () => {
    expect(emptyState("pr-sous-chef")).toEqual({
      v: 2,
      workflow: "pr-sous-chef",
      seq: 0,
      generation: null,
      reset_after_run: 0,
      last_run: 0,
      unexplained: 0,
      scopes: {},
      updated: null,
    });
  });

  it("ignores standalone model_credits on legacy entries whose total credits are null", () => {
    const partial = [1, "2026-11-01T00:00:00Z", true, null, 30.0, [40000, 300000, 0, 9000, null]];
    const full = [2, "2026-11-02T00:00:00Z", true, 10.0, 10.0, null];
    expect(averages([partial])).toEqual({ credits: null, modelCredits: null, bills: 0 });
    expect(averages([partial, full])).toEqual({ credits: 10.0, modelCredits: 10.0, bills: 1 });
  });
});

describe("live no_agent exploration accounting", () => {
  const GENERATION = "9f2c41d0";
  const SCOPE = "copilot/cost/shared";
  const INCUMBENT = "github-copilot/model-b@high";
  const CHALLENGER = "github-copilot/model-a@high";

  function baseLiveState() {
    const first = applyRun(emptyState("pr-sous-chef"), [], {
      workflow: "pr-sous-chef",
      run: { id: "45000000001", number: 1, attempt: 1 },
      at: "2026-11-01T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: { outcome: "success" },
      pair: INCUMBENT,
      cost: { credits: 10, model_credits: 10, tokens: null },
      receipt: {
        workflow: "pr-sous-chef",
        run: { id: "45000000001", attempt: 1 },
        generation: GENERATION,
        mode: "live",
        scope: SCOPE,
        role: "serve",
        selected: INCUMBENT,
        incumbent: { before: null, after: INCUMBENT },
      },
      prepare: { explore_allowed: true },
    });
    return { state: first.state, runs: first.lines };
  }

  it.each([
    ["serve", CHALLENGER],
    ["ordinary", INCUMBENT],
  ])("updates last_role for bound %s receipt without switching incumbent or counting", (role, incumbentAfter) => {
    const { state, runs } = baseLiveState();
    state.scopes[SCOPE].last_role = "test";

    const result = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000002", number: 2, attempt: 1 },
      at: "2026-11-02T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      pair: CHALLENGER,
      cost: null,
      receipt: {
        workflow: "pr-sous-chef",
        run: { id: "45000000002", attempt: 1 },
        generation: GENERATION,
        mode: "live",
        scope: SCOPE,
        role,
        selected: CHALLENGER,
        incumbent: { before: INCUMBENT, after: incumbentAfter },
      },
      prepare: { explore_allowed: true },
    });
    expect(result.state.scopes[SCOPE].last_role).toBe(role);
    expect(result.state.scopes[SCOPE].incumbent).toBe(INCUMBENT);
    expect(result.state.scopes[SCOPE].pairs[CHALLENGER]).toBeUndefined();
    expect(result.state.unexplained).toBe(0);
    expect(result.lines).toMatchObject([{ note: "no_agent", role, pair: CHALLENGER, outcome: null, counted: false }]);
  });

  it("respects the scope bound on live no_agent while leaving scopes untouched in observe mode", () => {
    const { state, runs } = baseLiveState();
    const secondScope = "copilot/cost/balanced";
    const thirdScope = "copilot/cost/robust";
    const step2 = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000002", number: 2, attempt: 1 },
      at: "2026-11-02T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: secondScope,
      observation: { outcome: "success" },
      pair: INCUMBENT,
      cost: { credits: 10, model_credits: 10, tokens: null },
      receipt: {
        workflow: "pr-sous-chef",
        run: { id: "45000000002", attempt: 1 },
        generation: GENERATION,
        mode: "live",
        scope: secondScope,
        role: "serve",
        selected: INCUMBENT,
        incumbent: { before: null, after: INCUMBENT },
      },
      prepare: { explore_allowed: true },
    });
    const combinedRuns = [...runs, ...step2.lines];

    const observeResult = applyRun(
      step2.state,
      combinedRuns,
      {
        workflow: "pr-sous-chef",
        run: { id: "45000000003", number: 3, attempt: 1 },
        at: "2026-11-03T00:00:00Z",
        generation: GENERATION,
        mode: "observe",
        scope: thirdScope,
        observation: null,
        pair: null,
        cost: null,
        receipt: null,
        prepare: null,
      },
      { bounds: { scopes: 2 } }
    );
    expect(Object.keys(observeResult.state.scopes).sort()).toEqual([secondScope, SCOPE]);

    const liveResult = applyRun(
      step2.state,
      combinedRuns,
      {
        workflow: "pr-sous-chef",
        run: { id: "45000000003", number: 3, attempt: 1 },
        at: "2026-11-03T00:00:00Z",
        generation: GENERATION,
        mode: "live",
        scope: thirdScope,
        observation: null,
        pair: CHALLENGER,
        cost: null,
        receipt: {
          workflow: "pr-sous-chef",
          run: { id: "45000000003", attempt: 1 },
          generation: GENERATION,
          mode: "live",
          scope: thirdScope,
          role: "test",
          selected: CHALLENGER,
          incumbent: { before: null, after: null },
        },
        prepare: { explore_allowed: true },
      },
      { bounds: { scopes: 2 } }
    );
    expect(Object.keys(liveResult.state.scopes).sort()).toEqual([secondScope, thirdScope]);
    expect(liveResult.state.scopes[thirdScope].last_role).toBe("test");
    expect(liveResult.state.scopes[thirdScope].pairs[CHALLENGER].tests).toBe(1);
    expect(liveResult.state.scopes[thirdScope].pairs[CHALLENGER].seen).toBe("2026-11-03T00:00:00Z");
  });

  it("treats mismatched or null-selected receipts as unbound on live no_agent", () => {
    const { state, runs } = baseLiveState();

    const mismatched = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000002", number: 2, attempt: 1 },
      at: "2026-11-02T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      pair: CHALLENGER,
      cost: null,
      receipt: {
        workflow: "pr-sous-chef",
        run: { id: "45000000002", attempt: 1 },
        generation: GENERATION,
        mode: "live",
        scope: SCOPE,
        role: "serve",
        selected: INCUMBENT,
        incumbent: { before: INCUMBENT, after: INCUMBENT },
      },
      prepare: { explore_allowed: true },
    });
    expect(mismatched.state.unexplained).toBe(1);
    expect(mismatched.state.scopes[SCOPE].last_role).toBe("test");
    expect(mismatched.lines).toMatchObject([{ note: "no_agent", role: null, pair: CHALLENGER, counted: false }]);

    const nullSelected = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000003", number: 3, attempt: 1 },
      at: "2026-11-03T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      pair: null,
      cost: null,
      receipt: {
        workflow: "pr-sous-chef",
        run: { id: "45000000003", attempt: 1 },
        generation: GENERATION,
        mode: "live",
        scope: SCOPE,
        role: "serve",
        selected: null,
        incumbent: { before: INCUMBENT, after: INCUMBENT },
      },
      prepare: { explore_allowed: true },
    });
    expect(nullSelected.state.unexplained).toBe(1);
    expect(nullSelected.state.scopes[SCOPE].last_role).toBe("test");
    expect(nullSelected.lines).toMatchObject([{ note: "no_agent", role: null, pair: null, counted: false }]);
  });

  it.each([
    ["unknown string", "invalid"],
    ["observe role in live mode", "observe"],
    ["missing role", undefined],
    ["numeric role", 123],
  ])("treats malformed live receipt role (%s) as unbound on live no_agent", (_label, badRole) => {
    const { state, runs } = baseLiveState();
    const receipt = {
      workflow: "pr-sous-chef",
      run: { id: "45000000004", attempt: 1 },
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      selected: CHALLENGER,
      incumbent: { before: INCUMBENT, after: INCUMBENT },
      ...(badRole !== undefined ? { role: badRole } : {}),
    };

    const result = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000004", number: 4, attempt: 1 },
      at: "2026-11-04T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      pair: CHALLENGER,
      cost: null,
      receipt,
      prepare: { explore_allowed: true },
    });

    expect(result.state.unexplained).toBe(1);
    expect(result.state.scopes[SCOPE].last_role).toBe("test");
    expect(result.state.scopes[SCOPE].pairs[CHALLENGER]).toBeUndefined();
    expect(result.lines).toHaveLength(1);
    const serialized = JSON.parse(JSON.stringify(result.lines[0]));
    expect(Object.hasOwn(serialized, "role")).toBe(true);
    expect(serialized).toMatchObject({ note: "no_agent", role: null, pair: CHALLENGER, counted: false });
  });

  it.each([
    ["missing incumbent", undefined],
    ["null incumbent", null],
    ["malformed incumbent fields", { before: 123, after: INCUMBENT }],
  ])("treats live receipt with %s as unbound on live no_agent", (_label, badIncumbent) => {
    const { state, runs } = baseLiveState();
    const receipt = {
      workflow: "pr-sous-chef",
      run: { id: "45000000005", attempt: 1 },
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      role: "serve",
      selected: CHALLENGER,
      ...(badIncumbent !== undefined ? { incumbent: badIncumbent } : {}),
    };

    const result = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000005", number: 5, attempt: 1 },
      at: "2026-11-05T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      pair: CHALLENGER,
      cost: null,
      receipt,
      prepare: { explore_allowed: true },
    });

    expect(result.state.unexplained).toBe(1);
    expect(result.state.scopes[SCOPE].last_role).toBe("test");
    expect(result.lines).toMatchObject([{ note: "no_agent", role: null, pair: CHALLENGER, counted: false }]);
  });

  it("records proven live pre-selection failures as no_agent without incrementing unexplained, changing last_role, or creating a scope", () => {
    const preSelectionRun = {
      workflow: "pr-sous-chef",
      run: { id: "45000000010", number: 1, attempt: 1 },
      at: "2026-11-01T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      pair: null,
      cost: null,
      receipt: null,
      prepare: { explore_allowed: true },
      pre_selection_failure: true,
    };

    const first = applyRun(emptyState("pr-sous-chef"), [], preSelectionRun);
    expect(first.state.unexplained).toBe(0);
    expect(first.state.scopes).toEqual({});
    expect(first.lines).toMatchObject([{ note: "no_agent", role: null, pair: null, outcome: null, counted: false }]);

    const { state, runs } = baseLiveState();
    const afterServe = applyRun(state, runs, {
      ...preSelectionRun,
      run: { id: "45000000011", number: 2, attempt: 1 },
      at: "2026-11-02T00:00:00Z",
    });
    expect(afterServe.state.unexplained).toBe(0);
    expect(afterServe.state.scopes[SCOPE].last_role).toBe("serve");
    expect(afterServe.lines).toMatchObject([{ note: "no_agent", role: null, pair: null, outcome: null, counted: false }]);
  });

  it.each([
    ["pre_selection_failure absent", { pre_selection_failure: undefined, receipt: null, pair: null }],
    ["pre_selection_failure false", { pre_selection_failure: false, receipt: null, pair: null }],
    ["unbound receipt present", { pre_selection_failure: true, pair: null, receipt: {} }],
    ["selected pair present", { pre_selection_failure: true, receipt: null, pair: CHALLENGER }],
  ])("keeps live no_agent unexplained when %s", (_label, overrides) => {
    const { state, runs } = baseLiveState();
    const result = applyRun(state, runs, {
      workflow: "pr-sous-chef",
      run: { id: "45000000012", number: 2, attempt: 1 },
      at: "2026-11-02T00:00:00Z",
      generation: GENERATION,
      mode: "live",
      scope: SCOPE,
      observation: null,
      cost: null,
      prepare: { explore_allowed: true },
      ...overrides,
    });
    expect(result.state.unexplained).toBe(1);
    expect(result.state.scopes[SCOPE].last_role).toBe("test");
    expect(result.lines).toMatchObject([{ note: "no_agent", role: null, pair: overrides.pair, counted: false }]);
  });
});

describe("sibling-effort suspension settlement", () => {
  const scopeKey = "copilot/cost/shared";
  const gen = "9f2c41d0";
  const makeRun = (number, at, pair, outcome, role = "probe") => ({
    workflow: "pr-sous-chef",
    run: { id: String(45_000_000_000 + number), number, attempt: 1 },
    at,
    generation: gen,
    mode: "live",
    scope: scopeKey,
    observation: { outcome },
    pair,
    cost: { credits: 10.0, model_credits: 10.0, tokens: null },
    receipt: {
      workflow: "pr-sous-chef",
      run: { id: String(45_000_000_000 + number), attempt: 1 },
      generation: gen,
      mode: "live",
      scope: scopeKey,
      role,
      selected: pair,
      incumbent: { before: "github-copilot/model-b@high", after: "github-copilot/model-b@high" },
    },
    prepare: { explore_allowed: true },
  });

  const makeSuspendedPair = (history, sinceSeq, pending, seen) => ({
    history,
    credits: 10.0,
    model_credits: 10.0,
    bills: history.length,
    streak: pending,
    tests: history.length,
    suspended: { since_seq: sinceSeq, pending },
    seen,
    summary: null,
  });

  it("preserves prior successes on restore and drops them on confirmed break, emitting settlement events", () => {
    const baseState = {
      ...emptyState("pr-sous-chef"),
      seq: 6,
      generation: { hash: gen, since_run: 1 },
      last_run: 6,
      scopes: {
        [scopeKey]: {
          incumbent: "github-copilot/model-b@high",
          last_role: "serve",
          last_success_seq: 6,
          pairs: {
            "github-copilot/model-a@low": makeSuspendedPair(
              [
                [1, "2026-11-01T00:00:00Z", true, 10.0, 10.0, null],
                [2, "2026-11-02T00:00:00Z", true, 10.0, 10.0, null],
                [3, "2026-11-03T00:00:00Z", false, 10.0, 10.0, null],
                [4, "2026-11-04T00:00:00Z", false, 10.0, 10.0, null],
                [5, "2026-11-05T00:00:00Z", false, 10.0, 10.0, null],
              ],
              5,
              3,
              "2026-11-05T00:00:00Z"
            ),
          },
        },
      },
    };

    const okEvents = [];
    const okResult = applyRun(baseState, [], makeRun(7, "2026-11-07T00:00:00Z", "github-copilot/model-a@high", "success"), { events: okEvents });
    const okScope = okResult.state.scopes[scopeKey];
    expect(okEvents).toEqual([["github-copilot/model-a@high", "back"]]);
    expect(okScope.last_success_seq).toBe(7);
    expect(okScope.pairs["github-copilot/model-a@low"].suspended).toBeNull();
    expect(okScope.pairs["github-copilot/model-a@low"].streak).toBe(0);
    expect(okScope.pairs["github-copilot/model-a@low"].history.map(e => e[0])).toEqual([1, 2]);
    expect(okScope.pairs["github-copilot/model-a@high"].history.map(e => [e[0], e[2]])).toEqual([[7, true]]);

    const failEvents = [];
    const failResult = applyRun(baseState, [], makeRun(7, "2026-11-07T00:00:00Z", "github-copilot/model-a@high", "failure"), { events: failEvents });
    const failScope = failResult.state.scopes[scopeKey];
    expect(failEvents).toEqual([["github-copilot/model-a@high", "broken"]]);
    expect(failScope.last_success_seq).toBe(6);
    expect(failScope.pairs["github-copilot/model-a@low"].suspended).toBeNull();
    expect(failScope.pairs["github-copilot/model-a@low"].streak).toBe(0);
    expect(failScope.pairs["github-copilot/model-a@low"].history.map(e => e[0])).toEqual([3, 4, 5]);
    expect(failScope.pairs["github-copilot/model-a@high"].history.map(e => [e[0], e[2]])).toEqual([[7, false]]);
    expect(failScope.pairs["github-copilot/model-a@high"].streak).toBe(0);
  });

  it("settles only due same-base siblings on failure and never touches other providers or model prefixes", () => {
    const state = {
      ...emptyState("pr-sous-chef"),
      seq: 10,
      generation: { hash: gen, since_run: 1 },
      last_run: 10,
      scopes: {
        [scopeKey]: {
          incumbent: "github-copilot/model-b@high",
          last_role: "serve",
          last_success_seq: 6,
          pairs: {
            "github-copilot/model-a@low": makeSuspendedPair([[3, "2026-11-03T00:00:00Z", false, 10.0, 10.0, null]], 5, 3, "2026-11-03T00:00:00Z"),
            "github-copilot/model-a@medium": makeSuspendedPair([[8, "2026-11-04T00:00:00Z", false, 10.0, 10.0, null]], 8, 1, "2026-11-04T00:00:00Z"),
            "openai/model-a@low": makeSuspendedPair([[4, "2026-11-03T00:00:00Z", false, 10.0, 10.0, null]], 4, 1, "2026-11-03T00:00:00Z"),
            "github-copilot/model-a-mini@low": makeSuspendedPair([[5, "2026-11-03T00:00:00Z", false, 10.0, 10.0, null]], 5, 1, "2026-11-03T00:00:00Z"),
          },
        },
      },
    };

    const failResult = applyRun(state, [], makeRun(11, "2026-11-08T00:00:00Z", "github-copilot/model-a@high", "failure"));
    const failPairs = failResult.state.scopes[scopeKey].pairs;
    expect(failPairs["github-copilot/model-a@low"].suspended).toBeNull();
    expect(failPairs["github-copilot/model-a@medium"].suspended).toEqual({ since_seq: 8, pending: 1 });
    expect(failPairs["openai/model-a@low"].suspended).toEqual({ since_seq: 4, pending: 1 });
    expect(failPairs["github-copilot/model-a-mini@low"].suspended).toEqual({ since_seq: 5, pending: 1 });

    const okResult = applyRun(state, [], makeRun(11, "2026-11-08T00:00:00Z", "github-copilot/model-a@high", "success"));
    const okPairs = okResult.state.scopes[scopeKey].pairs;
    expect(okPairs["github-copilot/model-a@low"].suspended).toBeNull();
    expect(okPairs["github-copilot/model-a@medium"].suspended).toBeNull();
    expect(okPairs["openai/model-a@low"].suspended).toEqual({ since_seq: 4, pending: 1 });
    expect(okPairs["github-copilot/model-a-mini@low"].suspended).toEqual({ since_seq: 5, pending: 1 });
  });
});

describe("verified reconciliation coverage", () => {
  const GEN1 = "11111111";
  const GEN2 = "22222222";
  const PAIR = "github-copilot/model-a@high";
  const makeRun = (number, overrides = {}) => ({
    workflow: "triage",
    run: { id: String(9000 + number), number, attempt: 1 },
    at: `2026-11-24T10:${String(number % 60).padStart(2, "0")}:00Z`,
    generation: GEN1,
    mode: "observe",
    scope: "copilot/cost/shared",
    observation: { outcome: "success" },
    pair: PAIR,
    cost: { credits: 2, model_credits: 2, tokens: [100, 0, 0, 50, null] },
    receipt: null,
    prepare: null,
    listing: [],
    reconciliation: { verified: true, unresolved: [], resolved: [] },
    ...overrides,
  });

  it("does not re-charge an evicted run already at or below reconciled_through", () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 555,
      reconciled_through: 555,
      unresolved_runs: [],
      unexplained: 1,
    };
    // runs.jsonl retains only #56..#555; #50 was already charged at #51 and aged out.
    const runs = [
      { run: "9555", number: 555, attempt: 1, at: "2026-11-24T09:00:00Z", generation: GEN1, scope: "copilot/cost/shared", mode: "observe", role: "observe", pair: PAIR, outcome: "success", credits: 2, counted: true, note: null },
    ];
    const result = applyRun(
      state,
      runs,
      makeRun(556, {
        listing: [{ id: "9050", number: 50, conclusion: "failure", agent_ran: true }],
      })
    );
    expect(result.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([{ number: 556, note: null }]);
    expect(result.state.unexplained).toBe(1);
    expect(result.state.reconciled_through).toBe(556);
    expect(result.state.unresolved_runs).toEqual([]);
  });

  it("reconciles a failed first run of a new generation instead of discarding it at since_run", () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 99,
      reconciled_through: 99,
      unresolved_runs: [],
      unexplained: 2,
    };
    const result = applyRun(
      state,
      [],
      makeRun(101, {
        generation: GEN2,
        listing: [{ id: "9100", number: 100, conclusion: "failure", agent_ran: true }],
      })
    );
    expect(result.state.generation).toEqual({ hash: GEN2, since_run: 101 });
    expect(result.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([
      { number: 100, note: "unsaved" },
      { number: 101, note: null },
    ]);
    // GEN1's unexplained count clears on edit, then GEN2's failed run #100 charges 1.
    expect(result.state.unexplained).toBe(1);
    expect(result.state.reconciled_through).toBe(101);
    expect(result.state.unresolved_runs).toEqual([]);
  });

  it("retains unresolved active runs across a generation transition until resolved or self-saved", () => {
    let state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 99,
      reconciled_through: 99,
      unresolved_runs: [],
    };
    let runs = [];

    // #102 saves while #100 and #101 are still in progress.
    let step = applyRun(state, runs, makeRun(102, { reconciliation: { verified: true, unresolved: [100, 101], resolved: [] } }));
    state = step.state;
    runs = trimRuns([...runs, ...step.lines]);
    expect(state.reconciled_through).toBe(102);
    expect(state.unresolved_runs).toEqual([100, 101]);

    // #103 starts GEN2 while #100 and #101 are still unresolved.
    step = applyRun(state, runs, makeRun(103, { generation: GEN2, reconciliation: { verified: true, unresolved: [100, 101], resolved: [] } }));
    state = step.state;
    runs = trimRuns([...runs, ...step.lines]);
    expect(state.reconciled_through).toBe(103);
    expect(state.unresolved_runs).toEqual([100, 101]);

    // #100 (GEN1) finishes late as older_definition: removes itself from unresolved_runs without advancing reconciled_through.
    step = applyRun(state, runs, makeRun(100, { generation: GEN1, reconciliation: { verified: true, unresolved: [], resolved: [] } }));
    state = step.state;
    runs = trimRuns([...runs, ...step.lines]);
    expect(step.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([{ number: 100, note: "older_definition" }]);
    expect(state.reconciled_through).toBe(103);
    expect(state.unresolved_runs).toEqual([101]);

    // #104 (GEN2) sees #101 completed with a failed save: charges #101 even though 101 <= 103.
    step = applyRun(
      state,
      runs,
      makeRun(104, {
        generation: GEN2,
        listing: [{ id: "9101", number: 101, conclusion: "failure", agent_ran: true }],
        reconciliation: { verified: true, unresolved: [], resolved: [101] },
      })
    );
    expect(step.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([
      { number: 101, note: "unsaved" },
      { number: 104, note: null },
    ]);
    expect(step.state.unexplained).toBe(1);
    expect(step.state.reconciled_through).toBe(104);
    expect(step.state.unresolved_runs).toEqual([]);
  });

  it("does not advance reconciled_through on unverified listings and starts legacy states from reset_after_run rather than since_run or last_run", () => {
    const legacy = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 100 },
      last_run: 100,
    };
    // Legacy state lacks reconciled_through: start from reset_after_run (0), not since_run (100) or last_run (100), so unverified #99 is still reconciled.
    const unverified = applyRun(legacy, [], makeRun(101, { reconciliation: { verified: false } }));
    expect(unverified.state.last_run).toBe(101);
    expect(unverified.state.reconciled_through).toBe(0);
    expect(unverified.state.unresolved_runs).toEqual([]);

    const upgraded = applyRun(
      legacy,
      [],
      makeRun(101, {
        listing: [{ id: "9099", number: 99, conclusion: "failure", agent_ran: true }],
        reconciliation: { verified: true, unresolved: [], resolved: [] },
      })
    );
    expect(upgraded.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([
      { number: 99, note: "unsaved" },
      { number: 101, note: null },
    ]);
    expect(upgraded.state.reconciled_through).toBe(101);
    expect(upgraded.state.unexplained).toBe(1);

    // When a previously unresolved run saves itself during an unverified listing, it still clears itself.
    const withUnresolved = { ...unverified.state, reconciled_through: 60, unresolved_runs: [55, 58] };
    const second = applyRun(withUnresolved, [], makeRun(58, { reconciliation: { verified: false } }));
    expect(second.state.reconciled_through).toBe(60);
    expect(second.state.unresolved_runs).toEqual([55]);
  });

  it("clamps reconciled_through before charging so runs above the final ceiling are deferred, and preserves runs at the ceiling", () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 100,
      reconciled_through: 100,
      unresolved_runs: [95],
    };
    // Consecutive active runs #101 and #102 at the cap: clamping to cutoff - 1 = 101 keeps #101 in unresolved_runs
    // and defers failed run #103 (above the final clamped ceiling 101) so eviction cannot double-charge it.
    const result = applyRun(
      state,
      [],
      makeRun(105, {
        listing: [{ id: "9103", number: 103, conclusion: "failure", agent_ran: true }],
        reconciliation: { verified: true, unresolved: [101, 102], resolved: [] },
      }),
      { bounds: { unresolved_runs: 2 } }
    );
    expect(result.state.reconciled_through).toBe(101);
    expect(result.state.unresolved_runs).toEqual([95, 101]);
    expect(result.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([{ number: 105, note: null }]);
    expect(result.state.unexplained).toBe(0);

    // A later run charges #101 (at the ceiling), #102, and #103 once the ceiling advances past them.
    const next = applyRun(
      result.state,
      result.lines,
      makeRun(106, {
        listing: [
          { id: "9101", number: 101, conclusion: "failure", agent_ran: true },
          { id: "9102", number: 102, conclusion: "failure", agent_ran: true },
          { id: "9103", number: 103, conclusion: "failure", agent_ran: true },
        ],
        reconciliation: { verified: true, unresolved: [], resolved: [95, 101] },
      }),
      { bounds: { unresolved_runs: 2 } }
    );
    expect(next.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([
      { number: 101, note: "unsaved" },
      { number: 102, note: "unsaved" },
      { number: 103, note: "unsaved" },
      { number: 106, note: null },
    ]);
    expect(next.state.reconciled_through).toBe(106);
    expect(next.state.unresolved_runs).toEqual([]);
  });

  it("records a confirmed older-definition failed save as older_definition without incrementing unexplained", () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN2, since_run: 101 },
      last_run: 101,
      reconciled_through: 101,
      unresolved_runs: [99],
      unexplained: 0,
    };
    const result = applyRun(
      state,
      [],
      makeRun(102, {
        generation: GEN2,
        listing: [{ id: "9099", number: 99, conclusion: "failure", agent_ran: true, generation: GEN1 }],
        reconciliation: { verified: true, unresolved: [], resolved: [99] },
      })
    );
    expect(result.lines.map(line => ({ number: line.number, note: line.note, generation: line.generation }))).toEqual([
      { number: 99, note: "older_definition", generation: GEN1 },
      { number: 102, note: null, generation: GEN2 },
    ]);
    expect(result.state.unexplained).toBe(0);
    expect(result.state.reconciled_through).toBe(102);
    expect(result.state.unresolved_runs).toEqual([]);
  });

  it("defers runs above reconciled_through on unverified scans and never lets an older writer consume a newer run", () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 98,
      reconciled_through: 98,
      unresolved_runs: [95],
    };
    // Unverified scan at #160: resolves #95 (in unresolved_runs), defers #100 (above reconciled_through).
    const unverified = applyRun(
      state,
      [],
      makeRun(160, {
        listing: [
          { id: "9095", number: 95, conclusion: "failure", agent_ran: true },
          { id: "9100", number: 100, conclusion: "failure", agent_ran: true },
        ],
        reconciliation: { verified: false, unresolved: [], resolved: [95] },
      })
    );
    expect(unverified.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([
      { number: 95, note: "unsaved" },
      { number: 160, note: null },
    ]);
    expect(unverified.state.reconciled_through).toBe(98);
    expect(unverified.state.unresolved_runs).toEqual([]);

    // Older writer #99 (GEN1) ignores newer failed run #100 (GEN2), leaving #100 for GEN2's #101.
    const olderWriter = applyRun(
      { ...state, unresolved_runs: [] },
      [],
      makeRun(99, {
        generation: GEN1,
        listing: [{ id: "9100", number: 100, conclusion: "failure", agent_ran: true }],
        reconciliation: { verified: true, unresolved: [], resolved: [] },
      })
    );
    expect(olderWriter.lines.map(line => ({ number: line.number, note: line.note }))).toEqual([{ number: 99, note: null }]);
    expect(olderWriter.state.unexplained).toBe(0);
    expect(olderWriter.state.reconciled_through).toBe(99);
  });

  it("strips legacy first_write_run, unresolved_run_ids, and unresolved_lookup_cursor on write", () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 100,
      first_write_run: 12,
      reconciled_through: 100,
      unresolved_runs: [50, 51],
      unresolved_run_ids: { "50": "9050", "51": "9051" },
      unresolved_lookup_cursor: 50,
    };
    const step1 = applyRun(
      state,
      [],
      makeRun(101, {
        reconciliation: { verified: true, unresolved: [], resolved: [] },
      })
    );
    expect(step1.state.reconciled_through).toBe(101);
    expect(step1.state.unresolved_runs).toEqual([50, 51]);
    expect(step1.state).not.toHaveProperty("first_write_run");
    expect(step1.state).not.toHaveProperty("unresolved_run_ids");
    expect(step1.state).not.toHaveProperty("unresolved_lookup_cursor");

    // Also stripped on unverified writes and before_reset writes.
    const unverified = applyRun(state, [], makeRun(102, { reconciliation: { verified: false } }));
    expect(unverified.state).not.toHaveProperty("first_write_run");
    expect(unverified.state).not.toHaveProperty("unresolved_run_ids");
    expect(unverified.state).not.toHaveProperty("unresolved_lookup_cursor");
  });
});

describe("routing judge quality answer", () => {
  const GEN = "9f2c41d0";
  const SCOPE = "copilot/cost/shared";
  const PAIR = "github-copilot/model-a@high";
  const OTHER = "github-copilot/model-b@high";

  const makeRun = (number, outcome, overrides = {}) => ({
    workflow: "triage",
    run: { id: String(8000 + number), number, attempt: 1 },
    at: `2026-12-04T0${number}:00:00Z`,
    generation: GEN,
    mode: "observe",
    scope: SCOPE,
    observation: { outcome },
    pair: PAIR,
    cost: { credits: 5, model_credits: 5, tokens: null },
    ...overrides,
  });

  it("counts a pass graded NO as a failed history entry while resetting streak and advancing last_success_seq", () => {
    let state = emptyState("triage");
    let runs = [];
    // Two failures build a streak of 2 (one short of STREAK_NEW=3).
    for (const n of [1, 2]) {
      const step = applyRun(state, runs, makeRun(n, "failure"));
      state = step.state;
      runs = trimRuns([...runs, ...step.lines]);
    }
    expect(state.scopes[SCOPE].pairs[PAIR].streak).toBe(2);
    expect(state.scopes[SCOPE].last_success_seq).toBe(0);

    const noPass = applyRun(state, runs, makeRun(3, "success", { quality: "NO" }));
    const pair = noPass.state.scopes[SCOPE].pairs[PAIR];
    expect(pair.history.at(-1)[2]).toBe(false);
    expect(pair.streak).toBe(0);
    expect(pair.suspended).toBeNull();
    expect(noPass.state.scopes[SCOPE].last_success_seq).toBe(3);
    expect(noPass.lines).toMatchObject([{ number: 3, outcome: "success", counted: true, note: null }]);

    // Compare against a normal pass from the same starting state: rate is strictly lower.
    const normalPass = applyRun(state, runs, makeRun(3, "success"));
    expect(pair.summary.rate).toBeLessThan(normalPass.state.scopes[SCOPE].pairs[PAIR].summary.rate);
  });

  const failUntilSuspended = (state, runs, pair, startNumber) => {
    let next = { state, runs };
    for (let i = 0; i < 3; i += 1) {
      const step = applyRun(next.state, next.runs, makeRun(startNumber + i, "failure", { pair }));
      next = { state: step.state, runs: trimRuns([...next.runs, ...step.lines]) };
    }
    return next;
  };

  it("releases a suspended pair and a workflow hold on a pass graded NO while storing a failed entry", () => {
    let { state, runs } = failUntilSuspended(emptyState("triage"), [], PAIR, 1);
    ({ state, runs } = failUntilSuspended(state, runs, OTHER, 4));
    expect(state.scopes[SCOPE].pairs[PAIR].suspended).toEqual({ since_seq: 3, pending: 3 });
    expect(state.scopes[SCOPE].pairs[OTHER].suspended).toEqual({ since_seq: 6, pending: 3 });

    const events = [];
    const result = applyRun(state, runs, makeRun(7, "success", { quality: "NO" }), { events });
    const scope = result.state.scopes[SCOPE];
    expect(events).toEqual([[PAIR, "back"]]);
    expect(scope.pairs[PAIR].suspended).toBeNull();
    expect(scope.pairs[PAIR].streak).toBe(0);
    expect(scope.pairs[PAIR].history.map(e => [e[0], e[2]])).toEqual([[7, false]]);
    // Advancing last_success_seq ends the hold and makes the other suspended pair's retry due.
    expect(scope.last_success_seq).toBe(7);
    expect(scope.last_success_seq).toBeGreaterThan(scope.pairs[OTHER].suspended.since_seq);
  });

  it("releases a suspended same-base sibling on a pass graded NO while storing a failed entry", () => {
    const sibling = "github-copilot/model-a@low";
    const { state, runs } = failUntilSuspended(emptyState("triage"), [], sibling, 1);
    expect(state.scopes[SCOPE].pairs[sibling].suspended).toEqual({ since_seq: 3, pending: 3 });

    const events = [];
    const result = applyRun(state, runs, makeRun(4, "success", { quality: "NO" }), { events });
    const scope = result.state.scopes[SCOPE];
    expect(events).toEqual([[PAIR, "back"]]);
    expect(scope.pairs[sibling].suspended).toBeNull();
    expect(scope.pairs[sibling].streak).toBe(0);
    expect(scope.pairs[PAIR].history.map(e => [e[0], e[2]])).toEqual([[4, false]]);
    expect(scope.last_success_seq).toBe(4);
  });

  it.each(["YES", "UNKNOWN", null, undefined])("keeps a pass unchanged when quality is %s", quality => {
    const overrides = quality === undefined ? {} : { quality };
    const result = applyRun(emptyState("triage"), [], makeRun(1, "success", overrides));
    const pair = result.state.scopes[SCOPE].pairs[PAIR];
    expect(pair.history.at(-1)[2]).toBe(true);
    expect(pair.streak).toBe(0);
    expect(result.state.scopes[SCOPE].last_success_seq).toBe(1);
  });

  it.each(["NO", "UNKNOWN", null, undefined])("keeps a failure counted when environment is %s", environment => {
    const overrides = environment === undefined ? {} : { environment };
    const result = applyRun(emptyState("triage"), [], makeRun(1, "failure", { quality: "YES", ...overrides }));
    const pair = result.state.scopes[SCOPE].pairs[PAIR];
    expect(pair.history.at(-1)[2]).toBe(false);
    expect(pair.streak).toBe(1);
    expect(result.state.scopes[SCOPE].last_success_seq).toBe(0);
    expect(result.lines).toMatchObject([{ number: 1, outcome: "failure", counted: true, note: null }]);
  });

  const makeLiveReceipt = (number, pair, role, incumbent = pair) => ({
    workflow: "triage",
    run: { id: String(8000 + number), attempt: 1 },
    generation: GEN,
    mode: "live",
    scope: SCOPE,
    role,
    selected: pair,
    incumbent: { before: incumbent, after: incumbent },
  });

  it.each(["observe", "live"])("records a failure graded environment YES as not counted (%s mode) without changing model state", mode => {
    // Seed an active incumbent and a suspended pair with a due retry so every invariant is exercised.
    let { state, runs } = failUntilSuspended(emptyState("triage"), [], PAIR, 1);
    const okStep = applyRun(state, runs, makeRun(4, "success", { pair: OTHER }));
    state = okStep.state;
    runs = trimRuns([...runs, ...okStep.lines]);
    state.scopes[SCOPE].incumbent = OTHER;

    const beforeScope = structuredClone(state.scopes[SCOPE]);
    const beforeSeq = state.seq;
    const events = [];
    const run = makeRun(5, "failure", {
      mode,
      pair: PAIR,
      environment: "YES",
      ...(mode === "live" ? { receipt: makeLiveReceipt(5, PAIR, "probe", OTHER) } : {}),
    });
    const result = applyRun(state, runs, run, { events });
    const afterScope = result.state.scopes[SCOPE];

    expect(events).toEqual([]);
    expect(result.lines).toMatchObject([{ number: 5, role: mode === "live" ? "probe" : "observe", pair: PAIR, outcome: "failure", credits: 5, counted: false, note: "environment_failure" }]);
    expect(result.state.seq).toBe(beforeSeq);
    expect(afterScope.incumbent).toBe(beforeScope.incumbent);
    expect(afterScope.last_success_seq).toBe(beforeScope.last_success_seq);
    expect(afterScope.pairs[PAIR]).toEqual(beforeScope.pairs[PAIR]);
    expect(afterScope.pairs[OTHER]).toEqual(beforeScope.pairs[OTHER]);
  });

  it.each([
    ["receipt_missing", null],
    ["receipt_mismatch", { ...makeLiveReceipt(1, PAIR, "serve"), selected: OTHER }],
  ])("preserves %s on a live failure even when environment is YES", (expectedNote, receipt) => {
    const result = applyRun(emptyState("triage"), [], makeRun(1, "failure", { mode: "live", environment: "YES", receipt }));
    expect(result.lines).toMatchObject([{ number: 1, outcome: "failure", counted: false, note: expectedNote }]);
    expect(result.state.seq).toBe(0);
  });

  it("still counts a passing run as a success even when environment is YES", () => {
    const result = applyRun(emptyState("triage"), [], makeRun(1, "success", { environment: "YES" }));
    const pair = result.state.scopes[SCOPE].pairs[PAIR];
    expect(result.lines).toMatchObject([{ number: 1, outcome: "success", counted: true, unexplained: false, note: null }]);
    expect(pair.history.at(-1)[2]).toBe(true);
    expect(result.state.scopes[SCOPE].last_success_seq).toBe(1);
  });
});

describe("50-run sliding unexplained-run window", () => {
  const GEN1 = `${"1".repeat(64)}:${"2".repeat(64)}`;
  const GEN2 = `${"3".repeat(64)}:${"4".repeat(64)}`;
  const SCOPE = "copilot/cost/shared";
  const PAIR = "github-copilot/model-a@high";

  const makeLiveReceipt = (number, generation = GEN1) => ({
    workflow: "triage",
    run: { id: String(10000 + number), attempt: 1 },
    generation,
    mode: "live",
    scope: SCOPE,
    role: "serve",
    selected: PAIR,
    incumbent: { before: PAIR, after: PAIR },
  });

  const makeRun = (number, overrides = {}) => ({
    workflow: "triage",
    run: { id: String(10000 + number), number, attempt: 1 },
    at: new Date(Date.UTC(2026, 10, 1, 0, number, 0)).toISOString().replace(/\.\d{3}Z$/, "Z"),
    generation: GEN1,
    mode: "live",
    scope: SCOPE,
    observation: { outcome: "success" },
    pair: PAIR,
    cost: { credits: 4, model_credits: 4, tokens: [100, 0, 0, 50, null] },
    receipt: makeLiveReceipt(number, overrides.generation || GEN1),
    prepare: { explore_allowed: true },
    listing: [],
    reconciliation: { verified: true, unresolved: [], resolved: [] },
    ...overrides,
  });

  it("pauses at 2 charges within the newest 50 verified runs and resumes automatically once 50 newer verified runs displace the first charge, independent of runs.jsonl trimming", () => {
    let state = emptyState("triage");
    let runs = [];
    // #1: live missing receipt (+1 charge).
    let res = applyRun(state, runs, makeRun(1, { receipt: null }), { bounds: { runs_lines: 5 } });
    expect(res.lines).toMatchObject([{ number: 1, generation: GEN1, unexplained: true, note: "receipt_missing" }]);
    expect(res.state.unexplained).toBe(1);
    expect(res.state.unexplained_window).toEqual({ runs: [1], charged: [1] });
    state = res.state;
    runs = trimRuns([...runs, ...res.lines], { runs_lines: 5 });

    // #2..#30: 29 clean verified runs.
    for (let n = 2; n <= 30; n += 1) {
      res = applyRun(state, runs, makeRun(n), { bounds: { runs_lines: 5 } });
      state = res.state;
      runs = trimRuns([...runs, ...res.lines], { runs_lines: 5 });
    }
    expect(runs).toHaveLength(5);
    expect(state.unexplained).toBe(1);
    expect(state.scopes[SCOPE].pairs[PAIR].history.length).toBe(29);

    // #32 reconciles #31 as a verified current-definition unsaved run (+1 charge -> total 2, paused).
    res = applyRun(
      state,
      runs,
      makeRun(32, {
        listing: [{ id: "10031", number: 31, conclusion: "failure", agent_ran: true, generation: GEN1 }],
      }),
      { bounds: { runs_lines: 5 } }
    );
    expect(res.lines).toMatchObject([
      { number: 31, generation: GEN1, unexplained: true, note: "unsaved" },
      { number: 32, generation: GEN1, unexplained: false, note: null },
    ]);
    expect(res.state.unexplained).toBe(2);
    expect(res.state.unexplained_window.charged).toEqual([1, 31]);
    state = res.state;
    runs = trimRuns([...runs, ...res.lines], { runs_lines: 5 });

    // #33..#50: window fills to 50 runs (#1..#50); both charges remain inside the window.
    for (let n = 33; n <= 50; n += 1) {
      res = applyRun(state, runs, makeRun(n), { bounds: { runs_lines: 5 } });
      state = res.state;
      runs = trimRuns([...runs, ...res.lines], { runs_lines: 5 });
    }
    expect(state.unexplained_window.runs).toHaveLength(50);
    expect(state.unexplained_window.runs[0]).toBe(1);
    expect(state.unexplained).toBe(2);

    // #51: 50th newer verified run displaces #1 -> unexplained drops 2 -> 1 while preserving learned history.
    res = applyRun(state, runs, makeRun(51), { bounds: { runs_lines: 5 } });
    expect(res.state.unexplained_window.runs).toHaveLength(50);
    expect(res.state.unexplained_window.runs[0]).toBe(2);
    expect(res.state.unexplained_window.charged).toEqual([31]);
    expect(res.state.unexplained).toBe(1);
    expect(res.state.scopes[SCOPE].pairs[PAIR].history.length).toBe(49);
  });

  it("ages the window only with verified current-definition runs, bounds unverified unsaved charges without aging, and ignores late reconciliation older than the newest 50", () => {
    let state = emptyState("triage");
    let runs = [];
    // Seed 49 verified runs #2..#50 with one charge at #2.
    let res = applyRun(state, runs, makeRun(2, { receipt: null }));
    state = res.state;
    runs = trimRuns([...runs, ...res.lines]);
    for (let n = 3; n <= 50; n += 1) {
      res = applyRun(state, runs, makeRun(n));
      state = res.state;
      runs = trimRuns([...runs, ...res.lines]);
    }
    expect(state.unexplained_window.runs).toHaveLength(49);
    expect(state.unexplained).toBe(1);

    // #53 reconciles:
    // - #51: clean run with unknown definition (e.g. pull_request_target skipped) -> must NOT age the window.
    // - #52: clean run with older definition -> must NOT age the window.
    // - #53: own verified run -> window reaches 50 runs (#2..#50, #53), so #2 is NOT displaced.
    res = applyRun(
      state,
      runs,
      makeRun(53, {
        listing: [
          { id: "10051", number: 51, conclusion: "skipped" },
          { id: "10052", number: 52, conclusion: "success", generation: GEN2 },
        ],
      })
    );
    expect(res.state.unexplained_window.runs).toHaveLength(50);
    expect(res.state.unexplained_window.runs[0]).toBe(2);
    expect(res.state.unexplained_window.charged).toEqual([2]);
    expect(res.state.unexplained).toBe(1);
    state = res.state;
    runs = trimRuns([...runs, ...res.lines]);

    // #55 reconciles #54 as an unverified-definition unsaved run (e.g. pull_request_target):
    // #54 charges conservatively in `unverified` without aging `runs`, while #55 (verified) displaces #2.
    // Then check with 49 runs first to prove unverified #54 does not displace an earlier charge on its own.
    const stateBefore55 = structuredClone(state);
    stateBefore55.unexplained_window.runs = stateBefore55.unexplained_window.runs.slice(0, 49); // [2..50]
    stateBefore55.reconciled_through = 53;
    const withUnverified = applyRun(
      stateBefore55,
      runs,
      makeRun(55, {
        listing: [{ id: "10054", number: 54, conclusion: "failure", agent_ran: true }],
      })
    );
    expect(withUnverified.lines).toMatchObject([
      { number: 54, generation: null, unexplained: true, note: "unsaved" },
      { number: 55, generation: GEN1, unexplained: false, note: null },
    ]);
    // 50 verified runs ([2..50, 55]) keep #2, AND unverified #54 adds +1 -> total 2.
    expect(withUnverified.state.unexplained_window.runs).toHaveLength(50);
    expect(withUnverified.state.unexplained_window.runs[0]).toBe(2);
    expect(withUnverified.state.unexplained_window.charged).toEqual([2]);
    expect(withUnverified.state.unexplained_window.unverified).toEqual([54]);
    expect(withUnverified.state.unexplained).toBe(2);

    // Late reconciliation of runs older than the newest 50 (#1 verified unsaved and #2 unverified unsaved
    // when runs holds [101..150]) must not re-trigger or extend a pause.
    const newerState = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 150,
      reconciled_through: 150,
      unresolved_runs: [10, 11],
      unexplained: 1,
      unexplained_window: {
        runs: Array.from({ length: 50 }, (_, i) => 101 + i),
        charged: [140],
      },
    };
    const late = applyRun(
      newerState,
      [],
      makeRun(151, {
        listing: [
          { id: "10010", number: 10, conclusion: "failure", agent_ran: true, generation: GEN1 },
          { id: "10011", number: 11, conclusion: "failure", agent_ran: true },
        ],
        reconciliation: { verified: true, unresolved: [], resolved: [10, 11] },
      })
    );
    expect(late.lines).toMatchObject([
      { number: 10, generation: GEN1, unexplained: false, note: "unsaved" },
      { number: 11, generation: null, unexplained: false, note: "unsaved" },
      { number: 151, generation: GEN1, unexplained: false, note: null },
    ]);
    expect(late.state.unexplained).toBe(1);
    expect(late.state.unexplained_window).toEqual({
      runs: Array.from({ length: 50 }, (_, i) => 102 + i),
      charged: [140],
    });

    // Verified non-matching definitions above since_run (e.g. after reverting GEN1 -> GEN2 -> GEN1)
    // settle as older_definition without charging unexplained or entering unverified.
    const reverted = applyRun(
      {
        ...emptyState("triage"),
        generation: { hash: GEN1, since_run: 50 },
        last_run: 100,
        reconciled_through: 100,
        unresolved_runs: [],
        unexplained: 0,
        unexplained_window: { runs: [100], charged: [] },
      },
      [],
      makeRun(103, {
        listing: [
          { id: "10101", number: 101, conclusion: "failure", agent_ran: true, generation: GEN2 },
          { id: "10102", number: 102, conclusion: "failure", agent_ran: true, generation: GEN2 },
        ],
      })
    );
    expect(reverted.lines).toMatchObject([
      { number: 101, generation: GEN2, unexplained: false, note: "older_definition" },
      { number: 102, generation: GEN2, unexplained: false, note: "older_definition" },
      { number: 103, generation: GEN1, unexplained: false, note: null },
    ]);
    expect(reverted.state.unexplained).toBe(0);
    expect(reverted.state.unexplained_window).toEqual({ runs: [100, 103], charged: [] });

    // Verified current-definition clean reconciled runs DO advance the window and displace unverified #54 after 50 newer verified runs.
    let s = withUnverified.state;
    let r = trimRuns([...runs, ...withUnverified.lines]);
    // #55 is already 1 newer verified run after #54; add 48 reconciled verified clean runs (#56..#103) + #104 own run = 50 newer verified runs.
    const verifiedCleanListing = Array.from({ length: 48 }, (_, i) => ({
      id: String(10056 + i),
      number: 56 + i,
      conclusion: "skipped",
      generation: GEN1,
    }));
    const cleared = applyRun(s, r, makeRun(104, { listing: verifiedCleanListing }));
    expect(cleared.state.unexplained_window.runs).toEqual(Array.from({ length: 50 }, (_, i) => 55 + i));
    expect(cleared.state.unexplained_window.unverified).toBeUndefined();
    expect(cleared.state.unexplained).toBe(0);
  });

  it("carries forward pre-upgrade legacy unexplained counts, combines with new charges, expires after 50 verified post-cutover runs, and clears immediately on edit", () => {
    const preUpgrade = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 200,
      reconciled_through: 200,
      unresolved_runs: [199],
      unexplained: 1,
    };

    // #201 clean: carries forward legacy 1 anchored through 200.
    let res = applyRun(preUpgrade, [], makeRun(201));
    expect(res.state.unexplained).toBe(1);
    expect(res.state.unexplained_window).toEqual({ runs: [201], charged: [], legacy: { count: 1, through: 200 } });
    let state = res.state;
    let runs = res.lines;

    // #202 missing receipt: 1 legacy + 1 new in-window charge -> unexplained = 2 (paused).
    res = applyRun(state, runs, makeRun(202, { receipt: null }));
    expect(res.lines).toMatchObject([{ number: 202, generation: GEN1, unexplained: true, note: "receipt_missing" }]);
    expect(res.state.unexplained).toBe(2);
    expect(res.state.unexplained_window).toEqual({ runs: [201, 202], charged: [202], legacy: { count: 1, through: 200 } });
    state = res.state;
    runs = trimRuns([...runs, ...res.lines]);

    // Late pre-cutover #199 (<= 200) saves cleanly: enters runs, but does NOT count as a post-cutover run displacing legacy.
    res = applyRun(state, runs, makeRun(199));
    state = res.state;
    runs = trimRuns([...runs, ...res.lines]);

    // #203..#249 (47 post-cutover runs -> total 49 post-cutover runs plus #199 = 50 runs, oldest is 199 <= 200): legacy stays active.
    for (let n = 203; n <= 249; n += 1) {
      res = applyRun(state, runs, makeRun(n));
      state = res.state;
      runs = trimRuns([...runs, ...res.lines]);
    }
    expect(state.unexplained_window.runs).toHaveLength(50);
    expect(state.unexplained_window.runs[0]).toBe(199);
    expect(state.unexplained_window.legacy).toEqual({ count: 1, through: 200 });
    expect(state.unexplained).toBe(2);

    // #250 (50th verified post-cutover run > 200): displaces #199 and expires legacy cleanly -> unexplained drops 2 -> 1.
    res = applyRun(state, runs, makeRun(250));
    expect(res.state.unexplained_window.runs[0]).toBe(201);
    expect(res.state.unexplained_window.legacy).toBeUndefined();
    expect(res.state.unexplained_window.charged).toEqual([202]);
    expect(res.state.unexplained).toBe(1);

    // A workflow edit clears legacy immediately without waiting 50 runs.
    const edited = applyRun(preUpgrade, [], makeRun(201, { generation: GEN2 }));
    expect(edited.state.unexplained).toBe(0);
    expect(edited.state.unexplained_window).toEqual({ runs: [201], charged: [] });
  });

  it("carries scalar-only charges from an overlapping legacy writer for 50 more verified runs", () => {
    let state = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 100,
      reconciled_through: 100,
      unexplained: 2,
      unexplained_window: { runs: [100], charged: [100] },
    };
    let runs = [];
    for (let n = 101; n <= 149; n += 1) {
      const result = applyRun(state, runs, makeRun(n));
      state = result.state;
      runs = trimRuns([...runs, ...result.lines]);
      expect(state.unexplained).toBe(2);
    }
    expect(state.unexplained_window.legacy).toEqual({ count: 1, through: 100 });
    expect(applyRun(state, runs, makeRun(150)).state.unexplained).toBe(0);
  });

  it("anchors legacy migration at the first upgraded writer rather than the last pre-upgrade save", () => {
    const old = { ...emptyState("triage"), generation: { hash: GEN1, since_run: 1 }, last_run: 100, reconciled_through: 100, unexplained: 2 };
    const listing = Array.from({ length: 50 }, (_, i) => ({ id: String(101 + i), number: 101 + i, generation: GEN1, conclusion: "skipped" }));
    let result = applyRun(old, [], makeRun(151, { listing, reconciliation: { verified: true, ceiling: 151 } }));
    expect(result.state.unexplained_window.legacy).toEqual({ count: 2, through: 150 });
    expect(result.state.unexplained).toBe(2);
    let runs = result.lines;
    for (let n = 152; n <= 199; n += 1) {
      result = applyRun(result.state, runs, makeRun(n));
      runs = trimRuns([...runs, ...result.lines]);
    }
    expect(result.state.unexplained).toBe(2);
    expect(applyRun(result.state, runs, makeRun(200)).state.unexplained).toBe(0);
  });

  it.each([null, GEN1])("does not double-charge an evicted legacy failure with definition %s", generation => {
    const old = { ...emptyState("triage"), generation: { hash: GEN1, since_run: 1 }, last_run: 100, reconciled_through: 0, unexplained: 1 };
    const result = applyRun(
      old,
      [],
      makeRun(101, {
        listing: [{ id: "50", number: 50, conclusion: "failure", agent_ran: true, generation }],
        reconciliation: { verified: true, ceiling: 101 },
      })
    );
    expect(result.state.unexplained).toBe(1);
    expect(result.lines.some(line => line.number === 50)).toBe(false);
    expect(result.state.unresolved_runs).toEqual([50]);
    expect(result.state.unexplained_window.legacy).toEqual({ count: 1, through: 100, possible_duplicate_range: [1, 100] });
    let state = result.state;
    let runs = result.lines;
    for (let n = 102; n <= 150; n += 1) {
      const next = applyRun(state, runs, makeRun(n));
      state = next.state;
      runs = trimRuns([...runs, ...next.lines]);
    }
    expect(state.unexplained_window.legacy).toBeUndefined();
    expect(state.unresolved_runs).toEqual([50]);
    const retried = applyRun(
      state,
      runs,
      makeRun(151, {
        listing: [{ id: "50", number: 50, conclusion: "failure", agent_ran: true, generation }],
        reconciliation: { verified: true, resolved: [50] },
      })
    );
    expect(retried.state.unresolved_runs).toEqual([]);
    expect(retried.state.unexplained).toBe(0);
    expect(retried.lines.find(line => line.number === 50)).toMatchObject({ note: "unsaved", unexplained: false });
  });

  it("charges failures known to be distinct even if they finish after the first upgraded save", () => {
    const old = { ...emptyState("triage"), generation: { hash: GEN1, since_run: 1 }, last_run: 100, reconciled_through: 100, unresolved_runs: [99], unexplained: 1 };
    const migrated = applyRun(old, [], makeRun(102, { reconciliation: { verified: true, unresolved: [101] } }));
    expect(migrated.state.unresolved_runs).toEqual([99, 101]);
    const result = applyRun(
      migrated.state,
      migrated.lines,
      makeRun(103, {
        listing: [99, 101].map(number => ({ id: String(number), number, conclusion: "failure", agent_ran: true, generation: GEN1 })),
        reconciliation: { verified: true, resolved: [99, 101] },
      })
    );
    expect(result.state.unresolved_runs).toEqual([]);
    expect(result.state.unexplained).toBe(3);
    expect(result.state.unexplained_window.charged).toEqual([99, 101]);
  });

  it("records explicit generation and unexplained charge status on live receipt-denied, skip, and no_agent records", () => {
    const base = {
      ...emptyState("triage"),
      generation: { hash: GEN1, since_run: 1 },
      last_run: 1,
      reconciled_through: 1,
      unresolved_runs: [],
    };
    // Live missing receipt with explore_allowed: false does not charge unexplained.
    const deniedMissing = applyRun(base, [], makeRun(2, { receipt: null, prepare: { explore_allowed: false } }));
    expect(deniedMissing.lines).toMatchObject([{ number: 2, generation: GEN1, unexplained: false, note: "receipt_missing" }]);
    expect(deniedMissing.state.unexplained).toBe(0);

    // Live skip with unbound receipt and explore_allowed: true DOES charge unexplained.
    const unboundSkip = applyRun(base, [], makeRun(3, { receipt: null, observation: { outcome: "skip", reason: "cancelled" } }));
    expect(unboundSkip.lines).toMatchObject([{ number: 3, generation: GEN1, unexplained: true, note: "cancelled" }]);
    expect(unboundSkip.state.unexplained).toBe(1);

    // Live proven pre-selection failure does not charge unexplained.
    const preSel = applyRun(base, [], makeRun(4, { receipt: null, observation: null, pair: null, pre_selection_failure: true }));
    expect(preSel.lines).toMatchObject([{ number: 4, generation: GEN1, unexplained: false, note: "no_agent" }]);
    expect(preSel.state.unexplained).toBe(0);
  });
});
