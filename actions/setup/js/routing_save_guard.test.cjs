import { describe, expect, it } from "vitest";

const req = require;
const { checkRoutingSaveCoverage, epochSeconds, isDefaultBranchWorkflowRef, oldestCreatedSecond, runCreatedSecond, settledMinRunNumber, workflowRefTarget } = req("./routing_save_guard.cjs");

const run = (run_number, overrides = {}) => ({ run_number, event: "push", head_branch: "main", status: "completed", conclusion: "success", ...overrides });
const running = { status: "in_progress", conclusion: null };
const failure = { conclusion: "failure" };
const through = (n, unresolved_runs = []) => ({ last_run: n, reconciled_through: n, reset_after_run: 0, unresolved_runs });
const check = (state, runs, extra = {}) => checkRoutingSaveCoverage({ state, runNumber: 11, defaultBranch: "main", runs, pagesVerified: true, reachesStart: false, ...extra });
const clear = { hasUnsaved: false, listingIncomplete: false };

describe("live routing save coverage", () => {
  const delayed = [run(12, failure), run(11, running), run(10)];

  it("checks a higher-numbered run that finished before this decision, until it is reconciled", () => {
    expect(check(through(10), delayed)).toEqual({ ...clear, hasUnsaved: true });
    expect(check(through(12, [11]), delayed)).toEqual(clear);
    expect(check(through(12, [12]), delayed)).toEqual({ ...clear, hasUnsaved: true });
  });

  it("retains a completion visible on a later page even if the first page still showed it running", () => {
    expect(check(through(10), [run(12, running), ...delayed])).toEqual({ ...clear, hasUnsaved: true });
  });

  it("requires the tracked run itself, not just an older page boundary", () => {
    const state = through(12, [9]);
    expect(check(state, [run(12), run(8)], { reachesStart: true })).toEqual({ ...clear, listingIncomplete: true });
    expect(check({ ...state, reset_after_run: 9 }, [run(12), run(8)])).toEqual(clear);
    expect(check(state, [run(13, failure), run(8)])).toEqual({ hasUnsaved: true, listingIncomplete: true });
  });

  it("cannot infer page completeness from a low run number, including on a known new history", () => {
    for (const state of [through(10), null]) {
      expect(check(state, [run(11, running), run(10)], { pagesVerified: false })).toEqual({ ...clear, listingIncomplete: true });
    }
    expect(check(through(10), delayed, { pagesVerified: false })).toEqual({ hasUnsaved: true, listingIncomplete: true });
  });

  it.each([{}, "11", [9, null]])("withholds a test on malformed unresolved history (%j)", holes => {
    expect(check({ ...through(10), unresolved_runs: holes }, delayed)).toEqual({ ...clear, listingIncomplete: true });
  });

  it("does not use legacy last_run as verified coverage or mistake it for new history", () => {
    expect(check({ last_run: 12, reset_after_run: 0 }, delayed, { reachesStart: true })).toEqual({ ...clear, listingIncomplete: true });
    expect(check(null, [run(11, running)], { reachesStart: true })).toEqual(clear);
    expect(check({ ...through(0), last_run: 12 }, [run(11, running)])).toEqual({ ...clear, listingIncomplete: true });
    expect(check({ ...through(0), last_run: 10 }, [run(11, running), run(10)], { reachesStart: true })).toEqual({ ...clear, listingIncomplete: true });
  });

  it("requires the writer to catch up after a reset even if Actions returns a complete short listing", () => {
    const state = { ...through(100), reset_after_run: 100, last_run: 351 };
    const listing = [run(352, running), run(351)];
    const options = { runNumber: 352, reachesStart: true };
    expect(check(state, listing, options)).toEqual({ ...clear, listingIncomplete: true });
    expect(check({ ...state, reconciled_through: 351 }, listing, options)).toEqual(clear);
  });

  it.each([
    ["failure", true],
    [null, true],
    ["success", false],
  ])("checks attempt one (%s) while a re-run is active, on either listing", (first_attempt_conclusion, hasUnsaved) => {
    const rerun = run(10, { ...running, run_attempt: 2, first_attempt_conclusion });
    expect(check(through(9), [rerun, run(9)])).toEqual({ ...clear, hasUnsaved });
    expect(check(through(9), [run(9)], { activeRuns: [rerun] })).toEqual({ ...clear, hasUnsaved });
  });

  it("ignores an active first attempt and ineligible failures, but checks pull_request_target on a topic branch", () => {
    const runs = [run(14, running), run(13, { ...failure, event: "pull_request" }), run(12, { ...failure, head_branch: "topic" }), run(10)];
    expect(check(through(10), runs)).toEqual(clear);
    expect(check(through(10), [run(15, { ...failure, event: "pull_request_target", head_branch: "topic" }), ...runs])).toEqual({ ...clear, hasUnsaved: true });
  });

  it("combines first-attempt conclusions by run without letting a success erase an observed failure", () => {
    const rerun = run(10, { ...running, run_attempt: 2 });
    const success = { ...rerun, first_attempt_conclusion: "success" };
    expect(check(through(9), [rerun, run(9)], { activeRuns: [success] })).toEqual(clear);
    expect(check(through(9), [success, run(9)], { activeRuns: [rerun] })).toEqual(clear);
    expect(check(through(9), [success, run(9)], { activeRuns: [{ ...rerun, first_attempt_conclusion: "failure" }] })).toEqual({ ...clear, hasUnsaved: true });
  });
});

describe("shared save-guard timestamp and workflow-ref helpers", () => {
  it("converts whole-second timestamps, computes oldest second, and settles runs strictly above the oldest second", () => {
    expect(epochSeconds("2026-11-25T10:00:00.999Z")).toBe(1795600800);
    expect(runCreatedSecond({ created_at: "2026-11-25T10:00:00.999Z" })).toBe(1795600800);
    expect(runCreatedSecond({ created_at: "not-a-date" })).toBeNull();
    expect(runCreatedSecond({})).toBeNull();

    const runs = [
      { run_number: 12, created_at: "2026-11-25T10:00:02.100Z" },
      { run_number: 11, created_at: "2026-11-25T10:00:01.900Z" },
      { run_number: 10, created_at: "2026-11-25T10:00:01.100Z" },
    ];
    expect(oldestCreatedSecond([])).toBe(Infinity);
    expect(oldestCreatedSecond(runs)).toBe(1795600801);
    expect(oldestCreatedSecond([...runs, { run_number: 9 }])).toBeNaN();
    expect(settledMinRunNumber(runs)).toBe(12);
    expect(settledMinRunNumber([...runs, { run_number: 9 }])).toBe(Infinity);
  });

  it("extracts workflow ref targets and checks default-branch workflow refs", () => {
    expect(workflowRefTarget("octo/repo/.github/workflows/triage.lock.yml@refs/heads/main")).toBe("refs/heads/main");
    expect(workflowRefTarget("octo/repo@org/.github/workflows/triage.lock.yml@refs/heads/main")).toBe("refs/heads/main");
    expect(workflowRefTarget("refs/heads/main")).toBe("refs/heads/main");
    expect(workflowRefTarget("")).toBe("");

    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/heads/main", "main")).toBe(true);
    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/heads/feature", "main")).toBe(false);
    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/pull/7/merge", "main")).toBe(false);
    expect(isDefaultBranchWorkflowRef("octo/repo/.github/workflows/triage.lock.yml@refs/heads/main", "")).toBe(false);
    expect(isDefaultBranchWorkflowRef("", "main")).toBe(false);
  });
});
