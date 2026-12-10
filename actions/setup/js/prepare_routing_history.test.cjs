import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";

const req = require;
const turnVectors = req("./fixtures/routing-history/aw3-turns.json");
const overlapVectors = req("./fixtures/routing-history/overlap-timelines.json");
const reducerVectors = req("./fixtures/routing-history/aw2-reducer.json");
const { emptyState, applyRun, trimRuns } = req("./routing_history.cjs");
const { buildSummary, computeTurns, fetchRunsForPrepare, isValidPersistedState, main, readPrepareConfig, readStateFromBranch, resolveSafeSummaryFile } = req("./prepare_routing_history.cjs");

const GEN_A = "a".repeat(64) + ":" + "b".repeat(64);
const GEN_B = "c".repeat(64) + ":" + "d".repeat(64);

function stubCore() {
  const outputs = {};
  const exported = {};
  const infos = [];
  const warnings = [];
  globalThis.core = {
    info: msg => infos.push(msg),
    warning: msg => warnings.push(msg),
    setOutput: (k, v) => {
      outputs[k] = v;
    },
    exportVariable: (k, v) => {
      exported[k] = v;
    },
  };
  return { outputs, exported, infos, warnings };
}

afterEach(() => {
  delete globalThis.core;
  delete globalThis.github;
  delete globalThis.context;
});

describe("AW-3 oracle turn vectors (aw3-turns.json)", () => {
  it.each(turnVectors.cases.map(v => [v.name, v]))("case: %s", (_name, vector) => {
    const actual = computeTurns(vector.input);
    expect(actual).toEqual(vector.expect);
  });

  it.each(turnVectors.recorded_decisions.map(v => [v.name, v]))("recorded: %s", (_name, vector) => {
    const actual = computeTurns(vector.input);
    expect(actual).toEqual(vector.expect);
  });
});

describe("AW-3 overlapping timeline replay (overlap-timelines.json)", () => {
  // Synthetic timelines include every run in turns_steps, so point-in-time replay checks exact
  // equality for both turn and in_flight across every step. (Recorded PR Finisher and Auto-Triage
  // Issues unfiltered run lists are checked for exact equality by the 56 recorded_decisions in aw3-turns.json.)
  const syntheticTimelines = overlapVectors.timelines.filter(t => t.kind === "synthetic");
  it.each(syntheticTimelines.map(t => [t.name, t]))("replays exact point-in-time turn and in_flight decisions across %s", (_name, timeline) => {
    const steps = timeline.turns_steps;
    let verifiedCount = 0;
    for (const step of steps) {
      if (step.explore_reason === "listing_incomplete" || step.explore_reason === "stale_run") continue;
      const decidedMs = Date.parse(step.decided_at);
      const snapshot = [];
      for (const other of steps) {
        const createdMs = Date.parse(other.created_at);
        if (createdMs > decidedMs) continue;
        const endedMs = Date.parse(other.ended_at);
        const completed = endedMs <= decidedMs;
        snapshot.push({
          id: String(46_000_000_000 + other.run_number),
          run_number: other.run_number,
          run_attempt: 1,
          event: "workflow_dispatch",
          head_branch: "main",
          status: completed ? "completed" : "in_progress",
          conclusion: completed ? "success" : null,
          created_at: other.created_at,
        });
      }
      snapshot.sort((a, b) => b.run_number - a.run_number);
      const actual = computeTurns({
        listing: { runs: snapshot, pages_verified: true, reaches_start: timeline.reaches_start },
        this_run: { run_number: step.run_number, run_attempt: 1, created_at: step.created_at },
        concurrency_mode: "overlapping",
        max_run_time_minutes: timeline.max_run_time_minutes,
        mode: "observe",
        default_branch: "main",
        now: step.decided_at,
      });
      expect(actual.turn, `step ${step.run_number} turn`).toBe(step.turn);
      expect(actual.in_flight, `step ${step.run_number} in_flight`).toBe(step.in_flight);
      verifiedCount += 1;
    }
    expect(verifiedCount).toBeGreaterThan(0);
  });
});

describe("buildSummary (contract 2)", () => {
  it("applies the edit rule on a newer generation and denies exploration on an older generation or unexplained >= 2", () => {
    let state = emptyState("triage");
    let runs = [];
    const apply = run => {
      const res = applyRun(state, runs, run);
      state = res.state;
      runs = trimRuns([...runs, ...res.lines]);
    };
    const mkRun = (num, day, ok, pair, role = "serve") => ({
      workflow: "triage",
      run: { id: String(100 + num), number: num, attempt: 1 },
      at: `2026-11-0${day}T10:00:00Z`,
      generation: GEN_A,
      mode: "live",
      scope: "copilot/cost/shared",
      observation: { outcome: ok ? "success" : "failure" },
      pair,
      cost: { credits: 12, model_credits: 10, tokens: [1000, 2000, 300, 400, null] },
      receipt: {
        workflow: "triage",
        run: { id: String(100 + num), attempt: 1 },
        generation: GEN_A,
        mode: "live",
        scope: "copilot/cost/shared",
        role,
        selected: pair,
        incumbent: { before: num === 1 ? null : "github-copilot/model-b@high", after: "github-copilot/model-b@high" },
      },
      prepare: { explore_allowed: true },
    });
    apply(mkRun(1, 1, true, "github-copilot/model-b@high"));
    apply(mkRun(2, 2, false, "github-copilot/model-a@high", "test"));
    state.unexplained = 2;
    state.unexplained_window = { runs: [1, 2], charged: [1, 2] };

    // Same generation with unexplained >= 2 -> denied with unexplained_runs; minimal v2 summary omits share/streak/suspended and emits last_ok.
    const sameGen = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "103", number: 3, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "auto",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(sameGen.level).toBe("auto");
    expect(sameGen.explore).toEqual({ allowed: false, reason: "unexplained_runs", mode: "queued", turn: true, in_flight: 0 });
    const modelA = sameGen.pairs.find(p => p.pair === "github-copilot/model-a@high");
    const modelB = sameGen.pairs.find(p => p.pair === "github-copilot/model-b@high");
    expect(modelA.losses).toBeGreaterThan(0);
    expect(modelA.last_ok).toBe(false);
    expect(modelA).not.toHaveProperty("streak");
    expect(modelA).not.toHaveProperty("suspended");
    // Per-scope decay: modelB's outcome at seq 1 was aged by modelA's counted outcome at seq 2.
    expect(modelB.wins).toBeCloseTo(0.98, 12);
    expect(modelB.last_ok).toBe(true);

    // Newer generation -> edit rule clears failures and tests (last_ok resets to null when no successes remain),
    // while preserving active unexplained charges across workflow edits.
    const newerGen = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "103", number: 3, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_B, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(newerGen.explore.allowed).toBe(false);
    expect(newerGen.explore.reason).toBe("unexplained_runs");
    expect(newerGen.pairs.find(p => p.pair === "github-copilot/model-a@high")).toMatchObject({ wins: 0, losses: 0, runs: 0, tests: 0, last_ok: null });
    expect(newerGen.pairs.find(p => p.pair === "github-copilot/model-b@high").tokens).toEqual({ input: 1000, cache_read: 2000, cache_write: 300, output: 400, reasoning: null });

    // Newer generation with fewer than 2 active charges allows exploration.
    const newerGenClean = buildSummary({
      state: { ...state, unexplained: 1, unexplained_window: { runs: [1, 2], charged: [2] } },
      run: { workflow: "triage", run: { id: "103", number: 3, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_B, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(newerGenClean.explore.allowed).toBe(true);
    expect(newerGenClean.explore.reason).toBe("clear");

    // Older generation (run number <= since_run) -> older_definition.
    state.generation = { hash: GEN_B, since_run: 5 };
    const olderGen = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "104", number: 4, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(olderGen.explore.allowed).toBe(false);
    expect(olderGen.explore.reason).toBe("older_definition");
  });

  it("clears failing non-incumbent challengers on workflow edit consistently with applyRun", () => {
    const vector = reducerVectors.cases.find(c => c.name === "edit-clears-failed-challenger");
    const MODEL_I = "github-copilot/model-i@high";
    const MODEL_B = "github-copilot/model-b@high";
    const MODEL_C = "github-copilot/model-c@high";
    const nextRun = { workflow: vector.run.workflow, run: vector.run.run, at: vector.run.at, generation: vector.run.generation, mode: vector.run.mode, scope: vector.run.scope };

    const preRunSummary = buildSummary({
      state: vector.state,
      run: nextRun,
      level: "economy",
      explore: { allowed: true, reason: "clear", mode: "overlapping", turn: false, in_flight: 1 },
    });

    expect(preRunSummary.incumbent).toBe(MODEL_I);
    expect(preRunSummary.pairs.find(p => p.pair === MODEL_B)).toEqual({
      pair: MODEL_B,
      wins: 0,
      losses: 0,
      runs: 0,
      credits: null,
      model_credits: null,
      bills: 0,
      tokens: null,
      tests: 0,
      last_ok: null,
    });
    expect(preRunSummary.pairs.find(p => p.pair === MODEL_I)).toMatchObject({ runs: 2, credits: 10, bills: 2, tests: 0, last_ok: true });
    expect(preRunSummary.pairs.find(p => p.pair === MODEL_C)).toMatchObject({ runs: 1, credits: 8, bills: 1, tests: 0, last_ok: true });

    // Persisting a non-counting first run of the new generation must produce the exact same edited pairs view.
    const persisted = applyRun(vector.state, vector.runs, {
      ...nextRun,
      observation: null,
      pair: null,
      cost: null,
      receipt: null,
      prepare: { explore_allowed: false },
      pre_selection_failure: true,
    });
    const postPersistSummary = buildSummary({
      state: persisted.state,
      run: { ...nextRun, run: { id: "45000000011", number: 11, attempt: 1 } },
      level: "economy",
      explore: { allowed: true, reason: "clear", mode: "overlapping", turn: false, in_flight: 1 },
    });
    expect(postPersistSummary.pairs).toEqual(preRunSummary.pairs);
  });

  it("enforces Contract 2's 32-pair and 16 KiB bounds without dropping the incumbent", () => {
    const state = emptyState("triage");
    state.generation = { hash: GEN_A, since_run: 1 };
    const pairs = {};
    pairs["github-copilot/incumbent@high"] = {
      history: [[1, "2026-11-01T10:00:00Z", true, 10, 10, [100, 200, 0, 50, null]]],
      credits: 10,
      model_credits: 10,
      bills: 1,
      tests: 0,
      seen: "2026-11-01T00:00:00Z",
      summary: null,
    };
    for (let i = 0; i < 40; i += 1) {
      pairs[`github-copilot/model-${String(i).padStart(2, "0")}@high`] = {
        history: [[i + 2, "2026-11-02T10:00:00Z", true, 10, 10, [100, 200, 0, 50, null]]],
        credits: 10,
        model_credits: 10,
        bills: 1,
        tests: 0,
        seen: `2026-11-02T00:${String(i).padStart(2, "0")}:00Z`,
        summary: null,
      };
    }
    state.scopes["copilot/cost/shared"] = { incumbent: "github-copilot/incumbent@high", seq: 41, pairs };
    const summary = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "50", number: 50, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
    });
    expect(summary.pairs.length).toBeLessThanOrEqual(32);
    expect(Buffer.byteLength(JSON.stringify(summary), "utf8")).toBeLessThanOrEqual(16 * 1024);
    expect(summary.pairs.some(p => p.pair === "github-copilot/incumbent@high")).toBe(true);
  });

  it("matches reducer vector initial states cleanly", () => {
    const timeline = reducerVectors.timelines[0];
    const summary = buildSummary({
      state: timeline.initial.state,
      run: timeline.steps[0].run,
      level: "balanced",
    });
    expect(summary.v).toBe(2);
    expect(summary.pairs.length).toBeGreaterThan(0);
  });
});

describe("prepare_routing_history runtime (fetchRunsForPrepare & main)", () => {
  const baseEnv = summaryFile => ({
    GH_AW_ROUTING_WORKFLOW: "triage",
    GH_AW_ROUTING_GENERATION: GEN_A,
    GH_AW_ROUTING_ENGINE: "copilot",
    GH_AW_ROUTING_GOAL: "cost",
    GH_AW_ROUTING_LEVEL: "balanced",
    GH_AW_ROUTING_CONCURRENCY_MODE: "queued",
    GH_AW_ROUTING_MAX_RUN_TIME_MINUTES: "120",
    GH_AW_ROUTING_SUMMARY_FILE: summaryFile,
    GITHUB_RUN_ATTEMPT: "1",
    GITHUB_WORKFLOW_REF: "octo/repo/.github/workflows/triage.lock.yml@refs/heads/main",
  });

  it("skips listing calls on queued observe runs and exports a verified absent summary path when state is missing", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-prep-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
    fs.writeFileSync(summaryFile, "stale");
    const { outputs, exported } = stubCore();
    const listWorkflowRuns = vi.fn();
    const githubClient = {
      rest: {
        repos: { getContent: vi.fn().mockRejectedValue({ status: 404 }) },
        actions: { listWorkflowRuns },
      },
    };
    await main({
      github: githubClient,
      context: { repo: { owner: "octo", repo: "repo" }, runId: 500, runNumber: 12, payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GH_AW_ROUTING_MODE: "observe" },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(listWorkflowRuns).not.toHaveBeenCalled();
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(outputs).toEqual({
      adaptive_routing_explore_allowed: "false",
      adaptive_routing_explore_reason: "observe",
      adaptive_routing_summary_file: outputs.adaptive_routing_summary_file,
      adaptive_routing_trusted: "true",
      routing_learning_explore_allowed: "false",
      routing_learning_explore_reason: "observe",
      routing_learning_summary_file: outputs.adaptive_routing_summary_file,
      routing_learning_trusted: "true",
    });
    expect(outputs.adaptive_routing_summary_file).toBeTruthy();
    expect(fs.existsSync(outputs.adaptive_routing_summary_file)).toBe(false);
    expect(exported).toEqual({ GH_AW_ROUTING_LEARNING_MODE: "observe", GH_AW_ROUTING_LEARNING_EXPLORE_REASON: "observe" });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("writes a live summary and trusted outputs without a mode variable when history is verified", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-prep-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs, exported } = stubCore();
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 10,
      reconciled_through: 10,
      unresolved_runs: [],
      scopes: {
        "copilot/cost/shared": {
          incumbent: "github-copilot/model-b@high",
          seq: 1,
          pairs: {
            "github-copilot/model-b@high": {
              history: [[1, "2026-11-26T10:00:00Z", true, 20, 18, [1000, 2000, 0, 500, null]]],
              credits: 20,
              model_credits: 18,
              bills: 1,
              tests: 0,
              seen: "2026-11-26T10:00:00Z",
              summary: null,
            },
          },
        },
      },
    };
    const githubClient = {
      rest: {
        repos: {
          getContent: vi.fn().mockImplementation(params => {
            if (params?.headers?.["if-none-match"] === '"abc123"') return Promise.reject({ status: 304 });
            return Promise.resolve({
              data: { sha: "abc123", encoding: "base64", content: Buffer.from(JSON.stringify(state)).toString("base64") },
            });
          }),
        },
        actions: {
          listWorkflowRuns: vi.fn().mockResolvedValue({
            data: {
              total_count: 2,
              workflow_runs: [
                { id: 511, run_number: 11, run_attempt: 1, event: "workflow_dispatch", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:00:00Z" },
                { id: 510, run_number: 10, run_attempt: 1, event: "workflow_dispatch", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T09:00:00Z" },
              ],
            },
          }),
        },
      },
    };
    await main({
      github: githubClient,
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: baseEnv(summaryFile),
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(outputs).toMatchObject({
      adaptive_routing_explore_allowed: "true",
      adaptive_routing_explore_reason: "clear",
      adaptive_routing_summary_file: outputs.adaptive_routing_summary_file,
      adaptive_routing_trusted: "true",
    });
    expect(outputs.adaptive_routing_summary_file).toBeTruthy();
    expect(exported).toEqual({ GH_AW_ROUTING_LEARNING_MODE: "live", GH_AW_ROUTING_LEARNING_EXPLORE_REASON: "clear" });
    const written = JSON.parse(fs.readFileSync(outputs.adaptive_routing_summary_file, "utf8"));
    expect(written.v).toBe(2);
    expect(written.mode).toBe("live");
    expect(written.workflow).toBe("triage");
    expect(written.incumbent).toBe("github-copilot/model-b@high");
    expect(written.explore).toEqual({ allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 });
    expect(written.pairs[0]).toMatchObject({ pair: "github-copilot/model-b@high", last_ok: true });
    expect(written.pairs[0]).not.toHaveProperty("streak");
    expect(written.pairs[0]).not.toHaveProperty("suspended");
    fs.rmSync(outputs.adaptive_routing_summary_file, { force: true });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("denies exploration when an active re-run masks a failed attempt 1", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-prep-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs } = stubCore();
    const state = { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 9, reconciled_through: 9, unresolved_runs: [] };
    const githubClient = {
      rest: {
        repos: { getContent: vi.fn().mockResolvedValue({ data: { sha: "abc", encoding: "utf8", content: JSON.stringify(state) } }) },
        actions: {
          listWorkflowRuns: vi.fn().mockResolvedValue({
            data: {
              total_count: 3,
              workflow_runs: [
                { id: 511, run_number: 11, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:00:00Z" },
                { id: 510, run_number: 10, run_attempt: 2, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T09:50:00Z" },
                { id: 509, run_number: 9, run_attempt: 1, event: "push", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T09:00:00Z" },
              ],
            },
          }),
          getWorkflowRunAttempt: vi.fn().mockResolvedValue({ data: { conclusion: "failure" } }),
        },
      },
    };
    await main({
      github: githubClient,
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: baseEnv(summaryFile),
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(outputs).toMatchObject({
      adaptive_routing_explore_allowed: "false",
      adaptive_routing_explore_reason: "earlier_run_unsaved",
      adaptive_routing_summary_file: outputs.adaptive_routing_summary_file,
      adaptive_routing_trusted: "true",
    });
    const written = JSON.parse(fs.readFileSync(outputs.adaptive_routing_summary_file, "utf8"));
    expect(written.explore.allowed).toBe(false);
    expect(written.explore.reason).toBe("earlier_run_unsaved");
    fs.rmSync(outputs.adaptive_routing_summary_file, { force: true });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("fails closed when a brand-new branch cannot verify workflow start (reaches_start=false)", async () => {
    const runs100 = Array.from({ length: 100 }, (_, i) => ({
      id: 1000 - i,
      run_number: 250 - i,
      run_attempt: 1,
      event: "push",
      head_branch: "main",
      status: i === 0 ? "in_progress" : "completed",
      conclusion: i === 0 ? null : "success",
      created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - i * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
    }));
    const runs200 = Array.from({ length: 100 }, (_, i) => ({
      id: 900 - i,
      run_number: 150 - i,
      run_attempt: 1,
      event: "push",
      head_branch: "main",
      status: "completed",
      conclusion: "success",
      created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - (100 + i) * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
    }));
    const githubClient = {
      rest: {
        actions: {
          listWorkflowRuns: vi.fn().mockImplementation(({ page, status }) => {
            if (status) return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
            return Promise.resolve({ data: { total_count: 250, workflow_runs: page === 1 ? runs100 : runs200 } });
          }),
        },
      },
    };
    const fetched = await fetchRunsForPrepare({
      githubClient,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "1000",
      runNumber: 250,
      attempt: 1,
      mode: "live",
      concurrencyMode: "queued",
      maxRunTimeMinutes: 120,
      nowIso: "2026-11-27T10:01:00Z",
      state: null,
    });
    expect(fetched.listing.pages_verified).toBe(false);
    const turns = computeTurns({
      listing: fetched.listing,
      this_run: fetched.thisRun,
      concurrency_mode: "queued",
      max_run_time_minutes: 120,
      mode: "live",
      last_run: null,
      reconciled_through: null,
      now: "2026-11-27T10:01:00Z",
    });
    expect(turns.allowed).toBe(false);
    expect(turns.reason).toBe("listing_incomplete");
  });

  it("skips non-default-branch runs without writing a summary", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-prep-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs, exported } = stubCore();
    await main({
      github: { rest: { repos: {}, actions: {} } },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GITHUB_WORKFLOW_REF: "octo/repo/.github/workflows/triage.lock.yml@refs/heads/feature" },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(outputs).toMatchObject({ adaptive_routing_explore_allowed: "false", adaptive_routing_explore_reason: "ineligible", adaptive_routing_summary_file: "", adaptive_routing_trusted: "false" });
    expect(exported).toEqual({});
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("validates readPrepareConfig and dynamic level scopes", () => {
    const cfg = readPrepareConfig({ ...baseEnv("/tmp/summary.json"), GH_AW_ROUTING_LEVEL: "economy", GH_AW_ROUTING_DYNAMIC_LEVEL: "true" });
    expect(cfg.scope).toBe("copilot/cost/economy");
    expect(cfg.level).toBe("economy");
    const shared = readPrepareConfig({ ...baseEnv("/tmp/summary.json"), GH_AW_ROUTING_LEVEL: "economy", GH_AW_ROUTING_DYNAMIC_LEVEL: "false" });
    expect(shared.scope).toBe("copilot/cost/shared");
    expect(shared.level).toBe("economy");
  });

  it("reports unreadable state cleanly on malformed JSON or invalid nested scopes", async () => {
    const res = await readStateFromBranch({
      githubClient: { rest: { repos: { getContent: vi.fn().mockResolvedValue({ data: { sha: "x", encoding: "utf8", content: "{bad" } }) } } },
      owner: "octo",
      repo: "repo",
      branch: "memory/adaptive-routing/triage",
      workflow: "triage",
    });
    expect(res.status).toBe("unreadable");

    const badScope = { ...emptyState("triage"), scopes: { "copilot/cost/shared": { incumbent: null } } };
    const nestedRes = await readStateFromBranch({
      githubClient: { rest: { repos: { getContent: vi.fn().mockResolvedValue({ data: { sha: "x", encoding: "utf8", content: JSON.stringify(badScope) } }) } } },
      owner: "octo",
      repo: "repo",
      branch: "memory/adaptive-routing/triage",
      workflow: "triage",
    });
    expect(nestedRes.status).toBe("unreadable");
    expect(nestedRes).toMatchObject({ error: "invalid v3 state.json for triage; inspect the routing history branch or restore a known-good state" });
  });

  it("stands aside cleanly when activation bypassed model routing (GH_AW_ROUTING_ENABLED=false)", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-bypass-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    fs.writeFileSync(summaryFile, "stale");
    const { outputs, exported } = stubCore();
    await main({
      github: { rest: { repos: {}, actions: {} } },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GH_AW_ROUTING_ENABLED: "false" },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(outputs).toMatchObject({ adaptive_routing_explore_allowed: "false", adaptive_routing_explore_reason: "routing_disabled", adaptive_routing_summary_file: "", adaptive_routing_trusted: "false" });
    expect(exported).toEqual({});
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("withholds exploration on reset-fenced runs, malformed unresolved_runs: null, and active re-runs over completed attempt 1", () => {
    const fenced = buildSummary({
      state: { ...emptyState("triage"), reset_after_run: 10, generation: { hash: GEN_A, since_run: 1 } },
      run: { workflow: "triage", run: { id: "110", number: 10, attempt: 1 }, at: "2026-11-27T10:01:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(fenced.explore.allowed).toBe(false);
    expect(fenced.explore.reason).toBe("before_reset");

    const nullHoles = computeTurns({
      listing: {
        runs: [{ id: "11", run_number: 11, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:00:00Z" }],
        pages_verified: true,
        reaches_start: true,
      },
      this_run: { run_number: 11, run_attempt: 1, created_at: "2026-11-27T10:00:00Z" },
      concurrency_mode: "queued",
      max_run_time_minutes: 60,
      mode: "live",
      last_run: 10,
      reconciled_through: 10,
      unresolved_runs: null,
      now: "2026-11-27T10:01:00Z",
    });
    expect(nullHoles.allowed).toBe(false);
    expect(nullHoles.reason).toBe("listing_incomplete");

    // Active re-run (attempt 2) of run 10 overrides completed attempt 1 for in_flight capacity.
    const rerunActive = computeTurns({
      listing: {
        runs: [
          { id: "11", run_number: 11, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:15:00Z" },
          { id: "10", run_number: 10, run_attempt: 1, event: "push", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T10:00:00Z" },
        ],
        pages_verified: true,
        reaches_start: true,
      },
      active_runs: [{ id: "10", run_number: 10, run_attempt: 2, event: "push", head_branch: "main", status: "in_progress", conclusion: null, first_attempt_conclusion: "success", created_at: "2026-11-27T10:00:00Z" }],
      this_run: { run_number: 11, run_attempt: 1, created_at: "2026-11-27T10:15:00Z" },
      concurrency_mode: "overlapping",
      max_run_time_minutes: 60,
      mode: "live",
      last_run: 10,
      reconciled_through: 10,
      now: "2026-11-27T10:16:00Z",
    });
    expect(rerunActive.in_flight).toBe(1);
  });

  it("revalidates state.json after listing so a run settled during listing updates last_ok before building the summary", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-reval-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs } = stubCore();
    const beforeState = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 9,
      reconciled_through: 9,
      unresolved_runs: [],
      scopes: {
        "copilot/cost/shared": {
          incumbent: "github-copilot/model-b@high",
          seq: 1,
          pairs: {
            "github-copilot/model-a@high": {
              history: [[1, "2026-11-26T00:00:00Z", true, 5, 5, null]],
              credits: 5,
              model_credits: 5,
              bills: 1,
              tests: 1,
              seen: "2026-11-26T00:00:00Z",
              summary: null,
            },
          },
        },
      },
    };
    const afterState = {
      ...beforeState,
      last_run: 10,
      reconciled_through: 10,
      scopes: {
        "copilot/cost/shared": {
          incumbent: "github-copilot/model-b@high",
          seq: 2,
          pairs: {
            "github-copilot/model-a@high": {
              history: [
                [1, "2026-11-26T00:00:00Z", true, 5, 5, null],
                [2, "2026-11-27T09:59:00Z", false, 5, 5, null],
              ],
              credits: 5,
              model_credits: 5,
              bills: 2,
              tests: 2,
              seen: "2026-11-27T09:59:00Z",
              summary: null,
            },
          },
        },
      },
    };
    let readCount = 0;
    const githubClient = {
      rest: {
        repos: {
          getContent: vi.fn().mockImplementation(() => {
            readCount += 1;
            const payload = readCount === 1 ? beforeState : afterState;
            return Promise.resolve({ data: { sha: `sha-${readCount}`, encoding: "utf8", content: JSON.stringify(payload) } });
          }),
        },
        actions: {
          listWorkflowRuns: vi.fn().mockResolvedValue({
            data: {
              total_count: 2,
              workflow_runs: [
                { id: 511, run_number: 11, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:00:00Z" },
                { id: 510, run_number: 10, run_attempt: 1, event: "push", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T09:55:00Z" },
              ],
            },
          }),
        },
      },
    };
    await main({
      github: githubClient,
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: baseEnv(summaryFile),
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(readCount).toBe(2);
    const written = JSON.parse(fs.readFileSync(outputs.adaptive_routing_summary_file, "utf8"));
    expect(written.pairs[0]).toMatchObject({ pair: "github-copilot/model-a@high", last_ok: false, tests: 2 });
    fs.rmSync(outputs.adaptive_routing_summary_file, { force: true });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("rejects unsettled same-second floor boundaries and displaced-duplicate pages", async () => {
    const sameSecond = "2026-11-27T09:00:00Z";
    // Page 1 ends at run 100 on sameSecond, while run 101 also sits on sameSecond (unsettled boundary)
    // and page 2 duplicates a run from page 1 with unchanged total_count (199 distinct runs across 200 rows).
    const page1 = Array.from({ length: 100 }, (_, i) => ({
      id: 2000 - i,
      run_number: i === 99 ? 100 : 200 - i,
      run_attempt: 1,
      event: "push",
      head_branch: "main",
      status: i === 0 ? "in_progress" : "completed",
      conclusion: i === 0 ? null : "success",
      created_at: i >= 98 ? sameSecond : new Date(Date.parse("2026-11-27T10:00:00Z") - i * 1000).toISOString().replace(/\.\d{3}Z$/, "Z"),
    }));
    const page2 = [
      page1[99], // duplicate displacing another run when total_count is unchanged
      ...Array.from({ length: 99 }, (_, i) => ({
        id: 1899 - i,
        run_number: 99 - i,
        run_attempt: 1,
        event: "push",
        head_branch: "main",
        status: "completed",
        conclusion: "success",
        created_at: new Date(Date.parse("2026-11-27T08:59:00Z") - i * 1000).toISOString().replace(/\.\d{3}Z$/, "Z"),
      })),
    ];
    const githubClient = {
      rest: {
        actions: {
          listWorkflowRuns: vi.fn().mockImplementation(({ page, status }) => {
            if (status) return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
            return Promise.resolve({ data: { total_count: 300, workflow_runs: page === 1 ? page1 : page2 } });
          }),
        },
      },
    };
    const fetched = await fetchRunsForPrepare({
      githubClient,
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "2000",
      runNumber: 200,
      attempt: 1,
      mode: "live",
      concurrencyMode: "queued",
      maxRunTimeMinutes: 60,
      nowIso: "2026-11-27T10:01:00Z",
      state: { ...emptyState("triage"), last_run: 100, reconciled_through: 100, unresolved_runs: [] },
    });
    expect(fetched.listing.pages_verified).toBe(false);
  });

  it("relocates the summary file outside /tmp and GITHUB_WORKSPACE", () => {
    const home = os.homedir();
    for (const unsafe of ["/tmp/runner/awf-adaptive-routing-summary.json", "/tmp/..cache/awf-adaptive-routing-summary.json", "/workspace/awf-adaptive-routing-summary.json"]) {
      const relocated = resolveSafeSummaryFile(unsafe, {
        workflow: "triage",
        runId: "99",
        attempt: 1,
        env: { HOME: home, GITHUB_WORKSPACE: "/workspace" },
      });
      expect(relocated).toBe(path.join(home, ".gh-aw-routing-learning", "triage-99-1.json"));
    }
    const blocked = resolveSafeSummaryFile("/tmp/runner/awf-adaptive-routing-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      env: { HOME: home, GITHUB_WORKSPACE: home },
    });
    expect(blocked).toBeNull();
  });

  it("verifies pull_request lockfile trust separately from exploration allowance and fails closed on mismatch or error", async () => {
    const execSha = "a".repeat(40);
    const blobSha = "b".repeat(40);
    const otherBlobSha = "c".repeat(40);
    const prPayload = {
      repository: { id: 10, default_branch: "main" },
      sender: { login: "alice", type: "User" },
      pull_request: { base: { ref: "main" }, head: { repo: { id: 10 } }, user: { login: "alice", type: "User" } },
    };
    const runPreparePR = async ({ github, payload = prPayload, runNumber = 11, envOverrides = {}, useBaseEnv = false }) => {
      const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-pr-"));
      const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
      const { outputs } = stubCore();
      try {
        await main({
          github,
          context: { repo: { owner: "octo", repo: "repo" }, runId: 500 + runNumber, runNumber, eventName: "pull_request", sha: execSha, actor: "alice", payload },
          env: {
            ...baseEnv(summaryFile),
            GITHUB_EVENT_NAME: "pull_request",
            ...(useBaseEnv
              ? {}
              : {
                  GITHUB_WORKFLOW_REF: "octo/repo/.github/workflows/triage.lock.yml@refs/pull/7/merge",
                  GITHUB_WORKFLOW_SHA: execSha,
                  GITHUB_ACTOR: "alice",
                }),
            ...envOverrides,
          },
          now: () => new Date("2026-11-27T10:01:00Z"),
        });
        const summaryExists = Boolean(outputs.adaptive_routing_summary_file) && fs.existsSync(outputs.adaptive_routing_summary_file);
        return { outputs, summaryExists, defaultPathExists: fs.existsSync(summaryFile) };
      } finally {
        if (outputs.adaptive_routing_summary_file) fs.rmSync(outputs.adaptive_routing_summary_file, { force: true });
        fs.rmSync(tmp, { recursive: true, force: true });
      }
    };

    // 1. Missing PR metadata fails closed even when GITHUB_WORKFLOW_REF ends in default branch.
    const missing = await runPreparePR({
      github: { rest: { repos: {}, actions: {} } },
      payload: { repository: { default_branch: "main" } },
      useBaseEnv: true,
    });
    expect(missing.defaultPathExists).toBe(false);
    expect(missing.outputs).toMatchObject({
      adaptive_routing_explore_allowed: "false",
      adaptive_routing_explore_reason: "untrusted_pull_request",
      adaptive_routing_summary_file: "",
      adaptive_routing_trusted: "false",
    });

    // 1b. Bot-triggered or bot-authored PRs (including non-[bot] accounts with type: "Bot") deny trust without API calls.
    for (const botPayload of [
      { ...prPayload, sender: { login: "Copilot", type: "Bot" } },
      { ...prPayload, pull_request: { ...prPayload.pull_request, user: { login: "Copilot", type: "Bot" } } },
      { ...prPayload, pull_request: { ...prPayload.pull_request, user: { login: "dependabot[bot]" } } },
    ]) {
      const getRepo = vi.fn();
      const res = await runPreparePR({
        github: { rest: { repos: { get: getRepo, getContent: vi.fn() }, actions: {} } },
        payload: botPayload,
      });
      expect(getRepo).not.toHaveBeenCalled();
      expect(res.defaultPathExists).toBe(false);
      expect(res.outputs).toMatchObject({
        adaptive_routing_explore_allowed: "false",
        adaptive_routing_explore_reason: "untrusted_pull_request",
        adaptive_routing_summary_file: "",
        adaptive_routing_trusted: "false",
      });
    }

    // 2. Lockfile mismatch denies trust and omits summary so AWF runs ordinary routing.
    const mismatch = await runPreparePR({
      runNumber: 12,
      github: {
        rest: {
          repos: {
            get: vi.fn().mockResolvedValue({ data: { default_branch: "main" } }),
            getContent: vi.fn().mockImplementation(({ ref }) => Promise.resolve({ data: { type: "file", sha: ref === execSha ? blobSha : otherBlobSha } })),
          },
          actions: {},
        },
      },
    });
    expect(mismatch.defaultPathExists).toBe(false);
    expect(mismatch.outputs).toMatchObject({
      adaptive_routing_explore_allowed: "false",
      adaptive_routing_explore_reason: "lockfile_mismatch",
      adaptive_routing_summary_file: "",
      adaptive_routing_trusted: "false",
    });

    // 3. Trusted PR in observe mode on a brand-new history grants trust while keeping explore_allowed=false.
    const observe = await runPreparePR({
      runNumber: 13,
      envOverrides: { GH_AW_ROUTING_MODE: "observe" },
      github: {
        rest: {
          repos: {
            get: vi.fn().mockResolvedValue({ data: { default_branch: "main" } }),
            getContent: vi.fn().mockImplementation(({ path: p }) => {
              if (p === ".github/workflows/triage.lock.yml") return Promise.resolve({ data: { type: "file", sha: blobSha } });
              return Promise.reject({ status: 404 });
            }),
          },
          actions: {},
        },
      },
    });
    expect(observe.outputs).toMatchObject({ adaptive_routing_trusted: "true", adaptive_routing_explore_allowed: "false", adaptive_routing_explore_reason: "observe" });

    // 4. Trusted PR in live mode with verified history writes summary and grants both trust and exploration.
    const state = { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 10, reconciled_through: 10, unresolved_runs: [] };
    const live = await runPreparePR({
      github: {
        rest: {
          repos: {
            get: vi.fn().mockResolvedValue({ data: { default_branch: "main" } }),
            getContent: vi.fn().mockImplementation(({ path: p, headers }) => {
              if (p === ".github/workflows/triage.lock.yml") return Promise.resolve({ data: { type: "file", sha: blobSha } });
              if (headers?.["if-none-match"]) return Promise.reject({ status: 304 });
              return Promise.resolve({ data: { sha: "state-sha", encoding: "utf8", content: JSON.stringify(state) } });
            }),
          },
          actions: {
            listWorkflowRuns: vi.fn().mockResolvedValue({
              data: {
                total_count: 2,
                workflow_runs: [
                  {
                    id: 511,
                    run_number: 11,
                    run_attempt: 1,
                    event: "pull_request",
                    head_branch: "feat",
                    status: "in_progress",
                    conclusion: null,
                    created_at: "2026-11-27T10:00:00Z",
                    actor: { login: "alice", type: "User" },
                    repository: { id: 10, full_name: "octo/repo" },
                    head_repository: { id: 10, full_name: "octo/repo" },
                  },
                  { id: 510, run_number: 10, run_attempt: 1, event: "push", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T09:00:00Z" },
                ],
              },
            }),
          },
        },
      },
    });
    expect(live.outputs).toMatchObject({ adaptive_routing_trusted: "true", adaptive_routing_explore_allowed: "true", adaptive_routing_explore_reason: "clear" });
    expect(live.summaryExists).toBe(true);
  });

  it("withholds summary on present-to-missing state revalidation 404", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-404-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs } = stubCore();
    const okState = { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 10, reconciled_through: 10, unresolved_runs: [] };
    let reads = 0;
    await main({
      github: {
        rest: {
          repos: {
            getContent: vi.fn().mockImplementation(() => {
              reads += 1;
              if (reads === 1) return Promise.resolve({ data: { sha: "s1", encoding: "utf8", content: JSON.stringify(okState) } });
              return Promise.reject({ status: 404 });
            }),
          },
          actions: {
            listWorkflowRuns: vi.fn().mockResolvedValue({
              data: {
                total_count: 1,
                workflow_runs: [{ id: 511, run_number: 11, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:00:00Z" }],
              },
            }),
          },
        },
      },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: baseEnv(summaryFile),
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(outputs).toMatchObject({
      adaptive_routing_explore_allowed: "false",
      adaptive_routing_explore_reason: "state_unreadable",
      adaptive_routing_summary_file: outputs.adaptive_routing_summary_file,
      adaptive_routing_trusted: "true",
    });
    expect(fs.existsSync(outputs.adaptive_routing_summary_file)).toBe(false);
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("skips status-filtered active-run queries across queued and overlapping modes while catching page-1 failures and cutoff-second spills", async () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 298,
      reconciled_through: 298,
      unresolved_runs: [],
    };
    const nowIso = "2026-11-30T00:53:48Z";
    const makePage1 = override299 =>
      Array.from({ length: 100 }, (_, i) => {
        const n = 300 - i;
        if (n === 299 && override299) return override299;
        return {
          id: 1000 + n,
          run_number: n,
          run_attempt: 1,
          event: "issues",
          head_branch: "main",
          status: n === 300 ? "in_progress" : "completed",
          conclusion: n === 300 ? null : "success",
          created_at: new Date(Date.parse("2026-11-30T00:50:26Z") - i * 60 * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
        };
      });

    // 1. Healthy runs (queued live, overlapping live, overlapping observe) and active page-1 re-runs
    //    with failed attempt 1 (queued live, overlapping live) all make 1 unfiltered call and 0 status calls.
    const failedRerun299 = { id: 1299, run_number: 299, run_attempt: 2, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-11-30T00:35:00Z" };
    const cases = [
      { concurrencyMode: "queued", mode: "live", override299: null, expectDecision: { allowed: true, turn: true, in_flight: 0, reason: "clear" } },
      { concurrencyMode: "overlapping", mode: "live", override299: null, expectDecision: { allowed: true, turn: true, in_flight: 0, reason: "clear" } },
      { concurrencyMode: "overlapping", mode: "observe", override299: null, expectDecision: { allowed: false, turn: true, in_flight: 0, reason: "observe" } },
      { concurrencyMode: "queued", mode: "live", override299: failedRerun299, expectDecision: { allowed: false, reason: "earlier_run_unsaved" } },
      { concurrencyMode: "overlapping", mode: "live", override299: failedRerun299, expectDecision: { allowed: false, reason: "earlier_run_unsaved" } },
    ];
    for (const tc of cases) {
      const listWorkflowRuns = vi.fn().mockResolvedValue({ data: { total_count: 5139, workflow_runs: makePage1(tc.override299) } });
      const getWorkflowRunAttempt = vi.fn().mockResolvedValue({ data: { conclusion: "failure" } });
      const fetched = await fetchRunsForPrepare({
        githubClient: { rest: { actions: { listWorkflowRuns, getWorkflowRunAttempt } } },
        owner: "octo",
        repo: "repo",
        workflowFile: "auto-triage-issues.lock.yml",
        defaultBranch: "main",
        runId: "1300",
        runNumber: 300,
        attempt: 1,
        mode: tc.mode,
        concurrencyMode: tc.concurrencyMode,
        maxRunTimeMinutes: 30,
        nowIso,
        state,
      });
      expect(listWorkflowRuns).toHaveBeenCalledTimes(1);
      expect(listWorkflowRuns.mock.calls.every(([params]) => params.status === undefined)).toBe(true);
      if (tc.override299) expect(getWorkflowRunAttempt).toHaveBeenCalledWith({ owner: "octo", repo: "repo", run_id: 1299, attempt_number: 1 });
      const decision = computeTurns({
        listing: fetched.listing,
        this_run: fetched.thisRun,
        concurrency_mode: tc.concurrencyMode,
        max_run_time_minutes: 30,
        mode: tc.mode,
        last_run: state.last_run,
        default_branch: "main",
        now: nowIso,
        reset_after_run: 0,
        reconciled_through: 298,
        unresolved_runs: [],
      });
      expect(decision).toMatchObject(tc.expectDecision);
    }

    // 2. Tied timestamp at the exact lookback cutoff (60 min for maxRunTimeMinutes=30): page 1 ends at
    //    now - 60m and an active turn-holder created in that same second sits at the top of page 2.
    //    fetchRunsForPrepare must fetch page 2 so the active holder is counted (in_flight: 1), and must
    //    fail closed (listing_incomplete) if page 2 still ends at the cutoff while more rows remain.
    const boundaryNow = "2026-11-30T10:00:00Z";
    const cutoffIso = "2026-11-30T09:00:00Z";
    const olderIso = "2026-11-30T08:59:59Z";
    const buildBoundaryPages = page2OldestIso => ({
      1: Array.from({ length: 100 }, (_, i) => ({
        id: 2300 - i,
        run_number: 300 - i,
        run_attempt: 1,
        event: "issues",
        head_branch: "main",
        status: i === 0 ? "in_progress" : "completed",
        conclusion: i === 0 ? null : "success",
        created_at: i === 0 ? "2026-11-30T09:59:00Z" : i === 99 ? cutoffIso : "2026-11-30T09:40:00Z",
      })),
      2: Array.from({ length: 100 }, (_, i) => ({
        id: 2200 - i,
        run_number: 200 - i,
        run_attempt: 1,
        event: "issues",
        head_branch: "main",
        status: i === 0 ? "in_progress" : "completed",
        conclusion: i === 0 ? null : "success",
        created_at: i === 0 ? cutoffIso : page2OldestIso,
      })),
    });

    for (const [page2OldestIso, expectDecision] of [
      [olderIso, { allowed: true, turn: true, in_flight: 1, reason: "clear" }],
      [cutoffIso, { allowed: false, turn: false, in_flight: 0, reason: "listing_incomplete" }],
    ]) {
      const pages = buildBoundaryPages(page2OldestIso);
      const listWorkflowRuns = vi.fn().mockImplementation(({ page }) => Promise.resolve({ data: { total_count: 250, workflow_runs: pages[page] } }));
      const fetched = await fetchRunsForPrepare({
        githubClient: { rest: { actions: { listWorkflowRuns } } },
        owner: "octo",
        repo: "repo",
        workflowFile: "auto-triage-issues.lock.yml",
        defaultBranch: "main",
        runId: "2300",
        runNumber: 300,
        attempt: 1,
        mode: "live",
        concurrencyMode: "overlapping",
        maxRunTimeMinutes: 30,
        nowIso: boundaryNow,
        state: { ...state, last_run: 299, reconciled_through: 299 },
      });
      expect(listWorkflowRuns).toHaveBeenCalledTimes(2);
      expect(
        computeTurns({
          listing: fetched.listing,
          this_run: fetched.thisRun,
          concurrency_mode: "overlapping",
          max_run_time_minutes: 30,
          mode: "live",
          last_run: 299,
          default_branch: "main",
          now: boundaryNow,
          reset_after_run: 0,
          reconciled_through: 299,
          unresolved_runs: [],
        })
      ).toMatchObject(expectDecision);
    }
  });

  it("ignores expired zombie runs in in_flight while keeping fresh queued, recent in_progress, and turn ownership intact", () => {
    const now = "2026-11-30T00:53:48Z";
    const baseRuns = [
      { id: 5139, run_number: 5139, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-30T00:50:26Z" },
      { id: 5138, run_number: 5138, run_attempt: 1, event: "schedule", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-29T22:00:00Z" },
    ];
    // 6-month-old queued zombie (#2139), 31-min-old queued (#5137), and 25-hour-old stuck in_progress (#5100) -> all ignored.
    const zombieDecision = computeTurns({
      listing: {
        pages_verified: true,
        reaches_start: false,
        runs: [
          ...baseRuns,
          { id: 5137, run_number: 5137, run_attempt: 1, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-11-30T00:22:00Z" },
          { id: 5100, run_number: 5100, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-28T23:50:00Z" },
          { id: 2139, run_number: 2139, run_attempt: 1, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-05-15T07:53:08Z" },
        ],
      },
      this_run: { run_number: 5139, run_attempt: 1, created_at: "2026-11-30T00:50:26Z" },
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 5138,
      reconciled_through: 5138,
      default_branch: "main",
      now,
    });
    expect(zombieDecision).toMatchObject({ allowed: true, turn: true, in_flight: 0, reason: "clear" });

    // Queued mode ignores >24h zombie runs on page 1, but keeps 31-min-old queued runs counted
    // because stale_run applies only to overlapping mode.
    expect(
      computeTurns({
        listing: {
          pages_verified: true,
          reaches_start: true,
          runs: [
            ...baseRuns,
            { id: 5137, run_number: 5137, run_attempt: 1, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-11-30T00:22:00Z" },
            { id: 2139, run_number: 2139, run_attempt: 1, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-05-15T07:53:08Z" },
          ],
        },
        this_run: { run_number: 5139, run_attempt: 1, created_at: "2026-11-30T00:50:26Z" },
        concurrency_mode: "queued",
        max_run_time_minutes: 30,
        mode: "live",
        last_run: 5138,
        reconciled_through: 5138,
        default_branch: "main",
        now,
      })
    ).toMatchObject({ allowed: true, turn: true, in_flight: 1, reason: "clear" });

    // 29-min-old queued run (#5137), 43-min-old waiting run (#5136, e.g. downstream environment
    // approval after agent ran), and 5h in_progress run (#5120) still count (in_flight: 3).
    const activeDecision = computeTurns({
      listing: {
        pages_verified: true,
        reaches_start: false,
        runs: [
          ...baseRuns,
          { id: 5137, run_number: 5137, run_attempt: 1, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-11-30T00:24:48Z" },
          { id: 5136, run_number: 5136, run_attempt: 1, event: "issues", head_branch: "main", status: "waiting", conclusion: null, created_at: "2026-11-30T00:10:00Z" },
          { id: 5120, run_number: 5120, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-29T19:53:48Z" },
        ],
      },
      this_run: { run_number: 5139, run_attempt: 1, created_at: "2026-11-30T00:50:26Z" },
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 5138,
      reconciled_through: 5138,
      default_branch: "main",
      now,
    });
    expect(activeDecision).toMatchObject({ allowed: true, turn: true, in_flight: 3, reason: "clear" });

    // A 31-min-old queued run in the SAME quarter-hour window as a newer run (#5137 at 00:22Z,
    // #5138 in_progress at 00:26Z) still held that quarter-hour's turn (so #5138 is not a holder),
    // and #5137 itself is expired so in_flight is 0.
    const sameQhExpired = computeTurns({
      listing: {
        pages_verified: true,
        reaches_start: false,
        runs: [
          { id: 5139, run_number: 5139, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-30T00:50:26Z" },
          { id: 5138, run_number: 5138, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-30T00:26:00Z" },
          { id: 5137, run_number: 5137, run_attempt: 1, event: "issues", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-11-30T00:22:00Z" },
          { id: 5136, run_number: 5136, run_attempt: 1, event: "issues", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-29T22:00:00Z" },
        ],
      },
      this_run: { run_number: 5139, run_attempt: 1, created_at: "2026-11-30T00:50:26Z" },
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 5138,
      reconciled_through: 5138,
      default_branch: "main",
      now,
    });
    expect(sameQhExpired).toMatchObject({ allowed: true, turn: true, in_flight: 0, reason: "clear" });
  });

  it("writes a valid non-exploring summary on first live run (missing state) using 1 REST call", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-first-live-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs, exported } = stubCore();
    const getContent = vi.fn().mockRejectedValue({ status: 404 });
    const listWorkflowRuns = vi.fn();
    const getWorkflowRun = vi.fn();
    await main({
      github: {
        rest: {
          repos: { getContent },
          actions: { listWorkflowRuns, getWorkflowRun },
        },
      },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 5130, runNumber: 5130, payload: { repository: { default_branch: "main" } } },
      env: baseEnv(summaryFile),
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(getContent).toHaveBeenCalledTimes(1);
    expect(listWorkflowRuns).not.toHaveBeenCalled();
    expect(getWorkflowRun).not.toHaveBeenCalled();
    expect(outputs.adaptive_routing_explore_allowed).toBe("false");
    expect(outputs.adaptive_routing_explore_reason).toBe("listing_incomplete");
    expect(exported).toEqual({ GH_AW_ROUTING_LEARNING_MODE: "live", GH_AW_ROUTING_LEARNING_EXPLORE_REASON: "listing_incomplete" });
    const written = JSON.parse(fs.readFileSync(outputs.adaptive_routing_summary_file, "utf8"));
    expect(written).toEqual({
      v: 2,
      workflow: "triage",
      run: { id: "5130", number: 5130, attempt: 1 },
      generation: GEN_A,
      mode: "live",
      scope: "copilot/cost/shared",
      level: "balanced",
      explore: { allowed: false, reason: "listing_incomplete", mode: "queued", turn: false, in_flight: 0 },
      incumbent: null,
      pairs: [],
    });
    fs.rmSync(outputs.adaptive_routing_summary_file, { force: true });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it.each(["live", "observe"])("fails closed with state_unreadable and reset guidance in 1 REST call on a non-v3 branch (%s mode)", async mode => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-legacy-v2-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    fs.writeFileSync(summaryFile, "stale-summary");
    const { outputs, exported, warnings } = stubCore();
    const getContent = vi.fn().mockResolvedValue({ data: { sha: "legacy-sha", encoding: "utf8", content: JSON.stringify({ v: 2, workflow: "triage", scopes: {} }) } });
    const listWorkflowRuns = vi.fn();
    await main({
      github: { rest: { repos: { getContent }, actions: { listWorkflowRuns } } },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 5102, runNumber: 102, payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GH_AW_ROUTING_MODE: mode },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(getContent).toHaveBeenCalledTimes(1);
    expect(listWorkflowRuns).not.toHaveBeenCalled();
    expect(outputs.adaptive_routing_explore_allowed).toBe("false");
    expect(outputs.adaptive_routing_explore_reason).toBe("state_unreadable");
    expect(outputs.adaptive_routing_summary_file).toBeTruthy();
    expect(fs.existsSync(outputs.adaptive_routing_summary_file)).toBe(false);
    expect(exported).toEqual({ GH_AW_ROUTING_LEARNING_MODE: mode, GH_AW_ROUTING_LEARNING_EXPLORE_REASON: "state_unreadable" });
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(warnings).toEqual([
      expect.stringContaining("unsupported routing history version 2 (expected v3) for triage; run gh aw routing reset triage or update gh aw. Before resetting, drain all active and queued runs using the old format"),
    ]);
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("denies live exploration for an out-of-order run at or below reconciled_through unless listed in unresolved_runs", async () => {
    const bootstrapped = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 100 },
      last_run: 100,
      reconciled_through: 100,
      unresolved_runs: [],
    };
    const denied = buildSummary({
      state: bootstrapped,
      run: { workflow: "triage", run: { id: "9099", number: 99, attempt: 1 }, at: "2026-11-27T10:01:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "overlapping", turn: true, in_flight: 0 },
    });
    expect(denied.explore.allowed).toBe(false);
    expect(denied.explore.reason).toBe("listing_incomplete");

    // When #99 is explicitly tracked in unresolved_runs, it remains eligible to explore.
    const tracked = buildSummary({
      state: { ...bootstrapped, unresolved_runs: [99] },
      run: { workflow: "triage", run: { id: "9099", number: 99, attempt: 1 }, at: "2026-11-27T10:01:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "overlapping", turn: true, in_flight: 0 },
    });
    expect(tracked.explore.allowed).toBe(true);
    expect(tracked.explore.reason).toBe("clear");

    // End-to-end through main(): #99 seeing reconciled_through: 100 without #99 in unresolved_runs is denied.
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-ooo-"));
    const summaryFile = path.join(tmp, "awf-adaptive-routing-summary.json");
    const { outputs } = stubCore();
    await main({
      github: {
        rest: {
          repos: {
            getContent: vi.fn().mockImplementation(params => {
              if (params?.headers?.["if-none-match"]) return Promise.reject({ status: 304 });
              return Promise.resolve({ data: { sha: "boot", encoding: "utf8", content: JSON.stringify(bootstrapped) } });
            }),
          },
          actions: {
            listWorkflowRuns: vi.fn().mockResolvedValue({
              data: {
                total_count: 2,
                workflow_runs: [
                  { id: 9100, run_number: 100, run_attempt: 1, event: "push", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T10:00:00Z" },
                  { id: 9099, run_number: 99, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T09:59:00Z" },
                ],
              },
            }),
          },
        },
      },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 9099, runNumber: 99, payload: { repository: { default_branch: "main" } } },
      env: baseEnv(summaryFile),
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(outputs.adaptive_routing_explore_allowed).toBe("false");
    fs.rmSync(outputs.adaptive_routing_summary_file, { force: true });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("keeps RUNNER_TEMP sibling summary path when outside /tmp and GITHUB_WORKSPACE", () => {
    const preferred = "/var/runner-temp/awf-adaptive-routing-summary.json";
    const resolved = resolveSafeSummaryFile(preferred, {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      env: {
        RUNNER_TEMP: "/var/runner-temp",
        HOME: "/home/runner",
        GITHUB_WORKSPACE: "/var/work/repo",
      },
    });
    expect(resolved).toBe(preferred);
  });

  it("merges page-2 re-runs, rejects malformed generation hashes, and preserves page-1 unsaved failures on page-2 errors", async () => {
    // 1. Page-2 active re-run sighting supersedes page-1 completed attempt 1 for in_flight in both modes.
    for (const cm of ["queued", "overlapping"]) {
      const page2Decision = computeTurns({
        listing: {
          pages_verified: true,
          reaches_start: true,
          runs: [
            { id: 1047, run_number: 47, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:16:00Z" },
            { id: 1046, run_number: 46, run_attempt: 1, event: "push", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T10:01:00Z" },
            { id: 1046, run_number: 46, run_attempt: 2, event: "push", head_branch: "main", status: "queued", conclusion: null, first_attempt_conclusion: "success", created_at: "2026-11-27T10:01:00Z" },
          ],
        },
        this_run: { run_number: 47, run_attempt: 1, created_at: "2026-11-27T10:16:00Z" },
        concurrency_mode: cm,
        max_run_time_minutes: 30,
        mode: "live",
        last_run: 45,
        default_branch: "main",
        now: "2026-11-27T10:16:30Z",
        reset_after_run: 0,
        reconciled_through: 45,
        unresolved_runs: [],
        active_runs: [],
      });
      expect(page2Decision).toMatchObject({ allowed: true, turn: true, in_flight: 1, reason: "clear" });
    }

    // 2. Malformed generation.hash ("") is rejected as unreadable rather than clearing unexplained.
    const badGenState = {
      ...emptyState("triage"),
      generation: { hash: "", since_run: 1 },
      last_run: 10,
      reconciled_through: 10,
      unresolved_runs: [],
      unexplained: 2,
    };
    const readBad = await readStateFromBranch({
      githubClient: {
        rest: {
          repos: { getContent: vi.fn().mockResolvedValue({ data: { sha: "s-bad", encoding: "utf8", content: JSON.stringify(badGenState) } }) },
        },
      },
      owner: "octo",
      repo: "repo",
      branch: "memory/adaptive-routing/triage",
      workflow: "triage",
    });
    expect(readBad.status).toBe("unreadable");

    // 3. When page 1 sees a completed failed save (#199) and page 2 throws, preserve page 1 so
    //    computeTurns reports Contract 2's higher-priority earlier_run_unsaved (with turn=false, in_flight=0).
    const page2ThrowsList = vi.fn().mockImplementation(({ page, status }) => {
      if (status) return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
      if (page === 1) {
        return Promise.resolve({
          data: {
            total_count: 250,
            workflow_runs: Array.from({ length: 100 }, (_, i) => {
              const n = 200 - i;
              return {
                id: 3000 + n,
                run_number: n,
                run_attempt: 1,
                event: "issues",
                head_branch: "main",
                status: n === 200 ? "in_progress" : "completed",
                conclusion: n === 200 ? null : n === 199 ? "failure" : "success",
                created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - i * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
              };
            }),
          },
        });
      }
      return Promise.reject(new Error("502 Bad Gateway"));
    });
    const page2Failed = await fetchRunsForPrepare({
      githubClient: { rest: { actions: { listWorkflowRuns: page2ThrowsList } } },
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "3200",
      runNumber: 200,
      attempt: 1,
      mode: "live",
      concurrencyMode: "overlapping",
      maxRunTimeMinutes: 30,
      nowIso: "2026-11-27T10:01:00Z",
      state: { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 15, reconciled_through: 15, unresolved_runs: [] },
    });
    expect(page2Failed.listing?.fetch_failed).toBe(true);
    const page2Decision = computeTurns({
      listing: page2Failed.listing,
      this_run: page2Failed.thisRun,
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 15,
      default_branch: "main",
      now: "2026-11-27T10:01:00Z",
      reset_after_run: 0,
      reconciled_through: 15,
      unresolved_runs: [],
    });
    expect(page2Decision).toMatchObject({ allowed: false, turn: false, in_flight: 0, reason: "earlier_run_unsaved" });

    // 6. Failed current-run getWorkflowRun lookup AND inconsistent total_count/length both preserve
    //    readable rows so a visible eligible failed save (#11 above floor 10) still wins as earlier_run_unsaved.
    for (const badPageMode of ["missing_own", "bad_total"]) {
      const failedLookupList = vi.fn().mockImplementation(({ status }) => {
        if (status) return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
        return Promise.resolve({
          data: {
            total_count: badPageMode === "bad_total" ? 50 : 2,
            workflow_runs: [
              { id: 4011, run_number: 11, run_attempt: 1, event: "issues", head_branch: "main", status: "completed", conclusion: "failure", created_at: "2026-11-27T09:59:00Z" },
              { id: 4010, run_number: 10, run_attempt: 1, event: "issues", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T09:50:00Z" },
            ],
          },
        });
      });
      const fetched = await fetchRunsForPrepare({
        githubClient: {
          rest: {
            actions: {
              listWorkflowRuns: failedLookupList,
              getWorkflowRun: vi.fn().mockRejectedValue(new Error("500 Internal Server Error")),
            },
          },
        },
        owner: "octo",
        repo: "repo",
        workflowFile: "triage.lock.yml",
        defaultBranch: "main",
        runId: "4012",
        runNumber: 12,
        attempt: 1,
        mode: "live",
        concurrencyMode: "queued",
        maxRunTimeMinutes: 30,
        nowIso: "2026-11-27T10:01:00Z",
        state: { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 10, reconciled_through: 10, unresolved_runs: [] },
      });
      const decision = computeTurns({
        listing: fetched.listing,
        this_run: fetched.thisRun,
        concurrency_mode: "queued",
        max_run_time_minutes: 30,
        mode: "live",
        last_run: 10,
        default_branch: "main",
        now: "2026-11-27T10:01:00Z",
        reset_after_run: 0,
        reconciled_through: 10,
        unresolved_runs: [],
      });
      expect(decision).toMatchObject({ allowed: false, turn: false, in_flight: 0, reason: "earlier_run_unsaved" });
      expect(decision.used.map(u => u.run_number)).toContain(11);
    }
  });

  it("validates unexplained_window invariants and tally agreement on persisted state and resumes exploration once unexplained drops below 2", () => {
    const valid = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 51,
      reconciled_through: 51,
      unresolved_runs: [],
      unexplained: 1,
      unexplained_window: {
        runs: Array.from({ length: 50 }, (_, i) => 2 + i),
        charged: [31],
      },
    };
    const validWithUnverified = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 55,
      reconciled_through: 55,
      unresolved_runs: [],
      unexplained: 2,
      unexplained_window: {
        runs: [51, 52, 54, 55],
        charged: [52],
        unverified: [53],
      },
    };
    expect(isValidPersistedState(valid, "triage")).toBe(true);
    expect(isValidPersistedState(validWithUnverified, "triage")).toBe(true);
    expect(isValidPersistedState({ ...validWithUnverified, unexplained_window: undefined }, "triage")).toBe(true);
    expect(isValidPersistedState({ ...valid, unexplained: 2 }, "triage")).toBe(true);
    expect(isValidPersistedState({ ...valid, unexplained_window: { runs: "bad", charged: [] } }, "triage")).toBe(false);
    // Tally mismatch: charged has 2 runs while unexplained claims 0.
    expect(isValidPersistedState({ ...valid, unexplained: 0, unexplained_window: { runs: [10, 11], charged: [10, 11] } }, "triage")).toBe(false);
    // Overlapping unverified and runs.
    expect(isValidPersistedState({ ...valid, unexplained: 2, unexplained_window: { runs: [10, 11], charged: [10], unverified: [11] } }, "triage")).toBe(false);
    // Charged entry not in runs.
    expect(isValidPersistedState({ ...valid, unexplained: 1, unexplained_window: { runs: [10], charged: [11] } }, "triage")).toBe(false);
    // Exceeds 50-run window bound.
    expect(isValidPersistedState({ ...valid, unexplained: 0, unexplained_window: { runs: Array.from({ length: 51 }, (_, i) => 1 + i), charged: [] } }, "triage")).toBe(false);

    const resumed = buildSummary({
      state: valid,
      run: { workflow: "triage", run: { id: "5200", number: 52, attempt: 1 }, at: "2026-11-27T10:10:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/balanced" },
      level: "balanced",
    });
    expect(resumed.explore).toMatchObject({ allowed: true, reason: "clear" });

    // Legacy v3 state with `unverified` entries normalizes identically to applyRun:
    // 1. When both charges survive inside the newest 50 runs, exploration stays paused.
    const pausedLegacy = buildSummary({
      state: validWithUnverified,
      run: { workflow: "triage", run: { id: "5600", number: 56, attempt: 1 }, at: "2026-11-27T10:10:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/balanced" },
      level: "balanced",
    });
    expect(pausedLegacy.explore).toMatchObject({ allowed: false, reason: "unexplained_runs" });

    // 2. When merging `unverified` into a full 50-run window displaces the oldest charge, only 1 charge survives.
    const displacedLegacy = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 52,
      reconciled_through: 52,
      unresolved_runs: [],
      unexplained: 2,
      unexplained_window: {
        runs: Array.from({ length: 50 }, (_, i) => 2 + i),
        charged: [2],
        unverified: [52],
      },
    };
    expect(isValidPersistedState(displacedLegacy, "triage")).toBe(true);
    const normalizedSummary = buildSummary({
      state: displacedLegacy,
      run: { workflow: "triage", run: { id: "5300", number: 53, attempt: 1 }, at: "2026-11-27T10:10:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/balanced" },
      level: "balanced",
    });
    expect(normalizedSummary.explore).toMatchObject({ allowed: true, reason: "clear" });
  });
});
