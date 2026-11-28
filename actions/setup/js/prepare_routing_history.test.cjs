import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";

const req = require;
const turnVectors = req("./fixtures/routing-history/aw3-turns.json");
const overlapVectors = req("./fixtures/routing-history/overlap-timelines.json");
const reducerVectors = req("./fixtures/routing-history/aw2-reducer.json");
const { emptyState, applyRun, trimRuns } = req("./routing_history.cjs");
const { buildSummary, computeTurns, fetchRunsForPrepare, main, readPrepareConfig, readStateFromBranch, resolveSafeSummaryFile } = req("./prepare_routing_history.cjs");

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

    // Same generation with unexplained >= 2 -> denied with unexplained_runs, share=false (last_role was test).
    const sameGen = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "103", number: 3, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "auto",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(sameGen.level).toBe("auto");
    expect(sameGen.explore).toEqual({ allowed: false, reason: "unexplained_runs", mode: "queued", share: false, turn: true, in_flight: 0 });
    expect(sameGen.pairs.find(p => p.pair === "github-copilot/model-a@high").losses).toBeGreaterThan(0);

    // Newer generation -> edit rule clears failures, tests, streaks, suspensions, and unexplained.
    const newerGen = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "103", number: 3, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_B, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
      explore: { allowed: true, reason: "clear", mode: "queued", turn: true, in_flight: 0 },
    });
    expect(newerGen.explore.allowed).toBe(true);
    expect(newerGen.explore.reason).toBe("clear");
    expect(newerGen.pairs.find(p => p.pair === "github-copilot/model-a@high")).toMatchObject({ wins: 0, losses: 0, runs: 0, streak: 0, tests: 0, suspended: null });
    expect(newerGen.pairs.find(p => p.pair === "github-copilot/model-b@high").tokens).toEqual({ input: 1000, cache_read: 2000, cache_write: 300, output: 400, reasoning: null });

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

  it("enforces Contract 2's 32-pair and 16 KiB bounds without dropping incumbent or suspended pairs", () => {
    const state = emptyState("triage");
    state.generation = { hash: GEN_A, since_run: 1 };
    const pairs = {};
    pairs["github-copilot/incumbent@high"] = {
      history: [[1, "2026-11-01T10:00:00Z", true, 10, 10, [100, 200, 0, 50, null]]],
      credits: 10,
      model_credits: 10,
      bills: 1,
      streak: 0,
      tests: 0,
      suspended: null,
      seen: "2026-11-01T00:00:00Z",
      summary: null,
    };
    for (let i = 0; i < 40; i += 1) {
      pairs[`github-copilot/model-${String(i).padStart(2, "0")}@high`] = {
        history: [[i + 2, "2026-11-02T10:00:00Z", true, 10, 10, [100, 200, 0, 50, null]]],
        credits: 10,
        model_credits: 10,
        bills: 1,
        streak: 0,
        tests: 0,
        suspended: i === 0 ? { since_seq: 2, pending: 3 } : null,
        seen: `2026-11-02T00:${String(i).padStart(2, "0")}:00Z`,
        summary: null,
      };
    }
    state.scopes["copilot/cost/shared"] = { incumbent: "github-copilot/incumbent@high", last_role: "serve", last_success_seq: 5, pairs };
    const summary = buildSummary({
      state,
      run: { workflow: "triage", run: { id: "50", number: 50, attempt: 1 }, at: "2026-11-03T10:00:00Z", generation: GEN_A, mode: "live", scope: "copilot/cost/shared" },
      level: "balanced",
    });
    expect(summary.pairs.length).toBeLessThanOrEqual(32);
    expect(Buffer.byteLength(JSON.stringify(summary), "utf8")).toBeLessThanOrEqual(16 * 1024);
    expect(summary.pairs.some(p => p.pair === "github-copilot/incumbent@high")).toBe(true);
    expect(summary.pairs.some(p => p.pair === "github-copilot/model-00@high" && p.suspended?.probe_due === true)).toBe(true);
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
    GH_AW_ROUTING_MODE: "live",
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
      routing_learning_explore_allowed: "false",
      routing_learning_explore_reason: "observe",
      routing_learning_summary_file: exported.GH_AW_ROUTING_SUMMARY_FILE,
    });
    expect(exported.GH_AW_ROUTING_LEARNING_MODE).toBe("observe");
    expect(exported.GH_AW_ROUTING_LEARNING_EXPLORE_REASON).toBe("observe");
    expect(exported.GH_AW_ROUTING_SUMMARY_FILE).toBeTruthy();
    expect(fs.existsSync(exported.GH_AW_ROUTING_SUMMARY_FILE)).toBe(false);
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("writes a valid summary and trusted outputs in live mode when history is verified", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-prep-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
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
          last_role: "serve",
          last_success_seq: 1,
          pairs: {
            "github-copilot/model-b@high": {
              history: [[1, "2026-11-26T10:00:00Z", true, 20, 18, [1000, 2000, 0, 500, null]]],
              credits: 20,
              model_credits: 18,
              bills: 1,
              streak: 0,
              tests: 0,
              suspended: null,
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
    expect(outputs).toEqual({ routing_learning_explore_allowed: "true", routing_learning_explore_reason: "clear", routing_learning_summary_file: outputs.routing_learning_summary_file });
    expect(outputs.routing_learning_summary_file).toBeTruthy();
    expect(exported).toEqual({ GH_AW_ROUTING_SUMMARY_FILE: outputs.routing_learning_summary_file, GH_AW_ROUTING_LEARNING_MODE: "live", GH_AW_ROUTING_LEARNING_EXPLORE_REASON: "clear" });
    const written = JSON.parse(fs.readFileSync(outputs.routing_learning_summary_file, "utf8"));
    expect(written.v).toBe(2);
    expect(written.workflow).toBe("triage");
    expect(written.incumbent).toBe("github-copilot/model-b@high");
    expect(written.explore).toEqual({ allowed: true, reason: "clear", mode: "queued", share: true, turn: true, in_flight: 0 });
    fs.rmSync(outputs.routing_learning_summary_file, { force: true });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("denies exploration when an active re-run masks a failed attempt 1", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-prep-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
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
    expect(outputs).toEqual({ routing_learning_explore_allowed: "false", routing_learning_explore_reason: "earlier_run_unsaved", routing_learning_summary_file: outputs.routing_learning_summary_file });
    const written = JSON.parse(fs.readFileSync(outputs.routing_learning_summary_file, "utf8"));
    expect(written.explore.allowed).toBe(false);
    expect(written.explore.reason).toBe("earlier_run_unsaved");
    fs.rmSync(outputs.routing_learning_summary_file, { force: true });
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
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
    const { outputs, exported } = stubCore();
    await main({
      github: { rest: { repos: {}, actions: {} } },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GITHUB_WORKFLOW_REF: "octo/repo/.github/workflows/triage.lock.yml@refs/heads/feature" },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(outputs).toEqual({ routing_learning_explore_allowed: "false", routing_learning_explore_reason: "ineligible", routing_learning_summary_file: "" });
    expect(exported).toEqual({ GH_AW_ROUTING_SUMMARY_FILE: "" });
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

    const badScope = { ...emptyState("triage"), scopes: { "copilot/cost/shared": { incumbent: null, last_success_seq: 0 } } };
    const nestedRes = await readStateFromBranch({
      githubClient: { rest: { repos: { getContent: vi.fn().mockResolvedValue({ data: { sha: "x", encoding: "utf8", content: JSON.stringify(badScope) } }) } } },
      owner: "octo",
      repo: "repo",
      branch: "memory/adaptive-routing/triage",
      workflow: "triage",
    });
    expect(nestedRes.status).toBe("unreadable");
  });

  it("stands aside cleanly when activation bypassed model routing (GH_AW_ROUTING_ENABLED=false)", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-bypass-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
    fs.writeFileSync(summaryFile, "stale");
    const { outputs, exported } = stubCore();
    await main({
      github: { rest: { repos: {}, actions: {} } },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GH_AW_ROUTING_ENABLED: "false" },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(outputs).toEqual({ routing_learning_explore_allowed: "false", routing_learning_explore_reason: "routing_disabled", routing_learning_summary_file: "" });
    expect(exported).toEqual({ GH_AW_ROUTING_SUMMARY_FILE: "" });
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

  it("revalidates state.json after listing so a probe settled during listing is seen before building the summary", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-reval-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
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
          last_role: "serve",
          last_success_seq: 5,
          pairs: {
            "github-copilot/model-a@high": {
              history: [[1, "2026-11-26T00:00:00Z", false, 5, 5, null]],
              credits: 5,
              model_credits: 5,
              bills: 1,
              streak: 3,
              tests: 3,
              suspended: { since_seq: 2, pending: 3 },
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
          last_role: "probe",
          last_success_seq: 6,
          pairs: {
            "github-copilot/model-a@high": {
              history: [[6, "2026-11-27T09:59:00Z", true, 5, 5, null]],
              credits: 5,
              model_credits: 5,
              bills: 1,
              streak: 0,
              tests: 3,
              suspended: null,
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
    const written = JSON.parse(fs.readFileSync(outputs.routing_learning_summary_file, "utf8"));
    // Fresh state settled the probe and set last_role="probe" -> share=false, suspended=null.
    expect(written.explore.share).toBe(false);
    expect(written.pairs[0].suspended).toBeNull();
    fs.rmSync(outputs.routing_learning_summary_file, { force: true });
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

  it("relocates the summary file outside /tmp, .azure, .anthropic, or tool cache mounts", () => {
    const { resolveSafeSummaryFile, isValidPersistedState } = req("./prepare_routing_history.cjs");
    const home = os.homedir();
    for (const unsafe of ["/tmp/runner/awf-routing-learning-summary.json", path.join(home, ".azure", "awf-routing-learning-summary.json"), path.join(home, ".anthropic", "awf-routing-learning-summary.json")]) {
      const relocated = resolveSafeSummaryFile(unsafe, {
        workflow: "triage",
        runId: "99",
        attempt: 1,
        env: { HOME: home, GITHUB_WORKSPACE: "/workspace" },
      });
      expect(relocated).toBe(path.join(home, ".gh-aw-routing-learning", "triage-99-1.json"));
    }
    const blocked = resolveSafeSummaryFile("/tmp/runner/awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      env: { HOME: home, GITHUB_WORKSPACE: home },
    });
    expect(blocked).toBeNull();

    // Non-boolean outcome ("false") or negative token counts in history tuples must be rejected.
    const badOutcome = {
      ...emptyState("triage"),
      scopes: {
        "copilot/cost/shared": {
          incumbent: null,
          last_role: "serve",
          last_success_seq: 1,
          pairs: { "github-copilot/model-a@high": { history: [[1, "2026-11-27T00:00:00Z", "false", 1, 1, null]], streak: 0, tests: 0, suspended: null } },
        },
      },
    };
    expect(isValidPersistedState(badOutcome, "triage")).toBe(false);
    const badTokens = {
      ...emptyState("triage"),
      scopes: {
        "copilot/cost/shared": {
          incumbent: null,
          last_role: "serve",
          last_success_seq: 1,
          pairs: { "github-copilot/model-a@high": { history: [[1, "2026-11-27T00:00:00Z", true, 1, 1, [-1, 0, 0, 30, null]]], streak: 0, tests: 0, suspended: null } },
        },
      },
    };
    expect(isValidPersistedState(badTokens, "triage")).toBe(false);

    // /opt system mount and ${RUNNER_TEMP} custom mounts must relocate the summary cleanly.
    const optRelocated = resolveSafeSummaryFile("/opt/actions-runner/_work/_temp/awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      env: { HOME: home, GITHUB_WORKSPACE: "/workspace" },
    });
    expect(optRelocated).toBe(path.join(home, ".gh-aw-routing-learning", "triage-99-1.json"));

    const unresolvedForbidden = resolveSafeSummaryFile("/var/runner-temp/awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "linux",
      env: { HOME: "/home/runner", GITHUB_WORKSPACE: "/workspace", RUNNER_TEMP: "/var/runner-temp", GH_AW_ROUTING_FORBIDDEN_PATHS: "$UNRESOLVED_AWF_MOUNT" },
    });
    expect(unresolvedForbidden).toBeNull();

    // Windows drive paths compare in WSL /mnt/<drive> namespace against POSIX custom mounts.
    const wslOverlap = resolveSafeSummaryFile("D:\\a\\_temp\\awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      env: { HOME: home, GITHUB_WORKSPACE: "/workspace", GH_AW_ROUTING_FORBIDDEN_PATHS: "/mnt/d/a/_temp" },
    });
    expect(wslOverlap).toBe(path.join(home, ".gh-aw-routing-learning", "triage-99-1.json"));
  });

  it("treats pull_request events as ineligible even when GITHUB_WORKFLOW_REF ends in default branch", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-pr-event-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
    const { outputs } = stubCore();
    await main({
      github: { rest: { repos: {}, actions: {} } },
      context: { repo: { owner: "octo", repo: "repo" }, runId: 511, runNumber: 11, eventName: "pull_request", payload: { repository: { default_branch: "main" } } },
      env: { ...baseEnv(summaryFile), GITHUB_EVENT_NAME: "pull_request" },
      now: () => new Date("2026-11-27T10:01:00Z"),
    });
    expect(fs.existsSync(summaryFile)).toBe(false);
    expect(outputs).toEqual({ routing_learning_explore_allowed: "false", routing_learning_explore_reason: "ineligible", routing_learning_summary_file: "" });
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("withholds summary on present-to-missing state revalidation 404 and when protected pairs exceed 32", async () => {
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "aw3-404-"));
    const summaryFile = path.join(tmp, "awf-routing-learning-summary.json");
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
    expect(outputs).toEqual({
      routing_learning_explore_allowed: "false",
      routing_learning_explore_reason: "state_unreadable",
      routing_learning_summary_file: outputs.routing_learning_summary_file,
    });
    expect(fs.existsSync(outputs.routing_learning_summary_file)).toBe(false);

    // 32 suspended pairs + 1 incumbent = 33 non-droppable pairs -> omit summary with summary_too_large.
    const pairs = {
      "github-copilot/incumbent@high": { history: [[1, "2026-11-26T00:00:00Z", true, 5, 5, null]], streak: 0, tests: 0, suspended: null, seen: "2026-11-26T00:00:00Z" },
    };
    for (let i = 0; i < 32; i += 1) {
      pairs[`github-copilot/susp-${i}@high`] = { history: [[i + 2, "2026-11-26T00:00:00Z", false, 5, 5, null]], streak: 3, tests: 3, suspended: { since_seq: i + 2, pending: 3 }, seen: "2026-11-26T00:00:00Z" };
    }
    const oversized = { ...okState, scopes: { "copilot/cost/shared": { incumbent: "github-copilot/incumbent@high", last_role: "serve", last_success_seq: 1, pairs } } };
    const overCore = stubCore();
    await main({
      github: {
        rest: {
          repos: { getContent: vi.fn().mockResolvedValue({ data: { sha: "s2", encoding: "utf8", content: JSON.stringify(oversized) } }) },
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
    expect(overCore.outputs).toEqual({
      routing_learning_explore_allowed: "false",
      routing_learning_explore_reason: "summary_too_large",
      routing_learning_summary_file: overCore.exported.GH_AW_ROUTING_SUMMARY_FILE,
    });
    expect(fs.existsSync(overCore.outputs.routing_learning_summary_file)).toBe(false);
    fs.rmSync(tmp, { recursive: true, force: true });
  });

  it("preserves queued re-run sightings alongside in-progress attempt 1 when checking active runs", async () => {
    const state = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 298,
      reconciled_through: 298,
      unresolved_runs: [],
    };
    const getWorkflowRunAttempt = vi.fn().mockResolvedValue({ data: { conclusion: "failure" } });
    const listWorkflowRuns = vi.fn().mockImplementation(({ status }) => {
      if (status === "in_progress") {
        return Promise.resolve({
          data: {
            total_count: 1,
            workflow_runs: [{ id: 1300, run_number: 300, run_attempt: 1, event: "push", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:01:00Z" }],
          },
        });
      }
      if (status === "queued") {
        return Promise.resolve({
          data: {
            total_count: 1,
            workflow_runs: [{ id: 1300, run_number: 300, run_attempt: 2, event: "push", head_branch: "main", status: "queued", conclusion: null, created_at: "2026-11-27T10:01:00Z" }],
          },
        });
      }
      if (status === "waiting") {
        return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
      }
      return Promise.resolve({
        data: {
          total_count: 250,
          workflow_runs: Array.from({ length: 100 }, (_, i) => ({
            id: 1299 - i,
            run_number: 299 - i,
            run_attempt: 1,
            event: "push",
            head_branch: "main",
            status: i === 0 ? "in_progress" : "completed",
            conclusion: i === 0 ? null : "success",
            created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - i * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
          })),
        },
      });
    });

    const fetched = await fetchRunsForPrepare({
      githubClient: { rest: { actions: { listWorkflowRuns, getWorkflowRunAttempt } } },
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "1299",
      runNumber: 299,
      attempt: 1,
      mode: "live",
      concurrencyMode: "queued",
      maxRunTimeMinutes: 30,
      nowIso: "2026-11-27T10:02:00Z",
      state,
    });
    expect(getWorkflowRunAttempt).toHaveBeenCalledWith({ owner: "octo", repo: "repo", run_id: 1300, attempt_number: 1 });
    const decision = computeTurns({
      listing: fetched.listing,
      this_run: fetched.thisRun,
      concurrency_mode: "queued",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: state.last_run,
      default_branch: "main",
      now: "2026-11-27T10:02:00Z",
      reset_after_run: 0,
      reconciled_through: 298,
      unresolved_runs: [],
      active_runs: fetched.activeRuns,
      older_active_unknown: fetched.olderActiveUnknown,
    });
    expect(decision).toMatchObject({ allowed: false, reason: "earlier_run_unsaved" });
  });

  it("keeps RUNNER_TEMP sibling summary path when RUNNER_TEMP/gh-aw is visible and handles native win32 POSIX mounts", () => {
    // Sibling file in RUNNER_TEMP must NOT be rejected just because RUNNER_TEMP/gh-aw is visible.
    const preferredPosix = "/var/runner-temp/awf-routing-learning-summary.json";
    const resolvedPosix = resolveSafeSummaryFile(preferredPosix, {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "linux",
      env: {
        RUNNER_TEMP: "/var/runner-temp",
        HOME: "/opt/ci-home",
        GITHUB_WORKSPACE: "/var/work/repo",
      },
    });
    expect(resolvedPosix).toBe(preferredPosix);

    // Native Windows (win32) path resolution must compare POSIX WSL mount paths without prepending C:\.
    const relocatedWin = resolveSafeSummaryFile("D:\\a\\_temp\\awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "win32",
      env: {
        RUNNER_TEMP: "D:\\a\\_temp",
        USERPROFILE: "C:\\Users\\runneradmin",
        GITHUB_WORKSPACE: "D:\\a\\repo\\repo",
        GH_AW_ROUTING_FORBIDDEN_PATHS: "/mnt/d/a/_temp",
      },
    });
    expect(relocatedWin).toBe("C:\\Users\\runneradmin\\.gh-aw-routing-learning\\triage-99-1.json");

    // When both RUNNER_TEMP and USERPROFILE are covered by WSL POSIX mounts, return null.
    const blockedWin = resolveSafeSummaryFile("D:\\a\\_temp\\awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "win32",
      env: {
        RUNNER_TEMP: "D:\\a\\_temp",
        USERPROFILE: "C:\\Users\\runneradmin",
        GITHUB_WORKSPACE: "D:\\a\\repo\\repo",
        GH_AW_ROUTING_FORBIDDEN_PATHS: "/mnt/d/a/_temp\n/mnt/c/Users/runneradmin",
      },
    });
    expect(blockedWin).toBeNull();

    // Root /mnt covers every Windows drive.
    const allMntBlocked = resolveSafeSummaryFile("D:\\a\\_temp\\awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "win32",
      env: {
        RUNNER_TEMP: "D:\\a\\_temp",
        USERPROFILE: "C:\\Users\\runneradmin",
        GITHUB_WORKSPACE: "D:\\a\\repo\\repo",
        GH_AW_ROUTING_FORBIDDEN_PATHS: "/mnt",
      },
    });
    expect(allMntBlocked).toBeNull();

    // Newline-delimited GH_AW_ROUTING_FORBIDDEN_PATHS preserves Windows backslashes without JSON escaping.
    const newlineWin = resolveSafeSummaryFile("D:\\a\\_temp\\awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "win32",
      env: {
        RUNNER_TEMP: "D:\\a\\_temp",
        USERPROFILE: "C:\\Users\\runneradmin",
        GITHUB_WORKSPACE: "D:\\a\\repo\\repo",
        GH_AW_ROUTING_FORBIDDEN_PATHS: "D:\\a\\_temp/gh-aw/scratch\n/mnt/e/custom",
      },
    });
    expect(newlineWin).toBe("D:\\a\\_temp\\awf-routing-learning-summary.json");

    // On Windows, a custom POSIX mount outside /mnt/<drive> (including /tmp descendants such as
    // /tmp/runner-cache that could be a WSL-internal symlink) fails closed.
    for (const unverifiable of ["/srv/wsl-alias", "/tmp/runner-cache"]) {
      const opaqueWslMount = resolveSafeSummaryFile("D:\\a\\_temp\\awf-routing-learning-summary.json", {
        workflow: "triage",
        runId: "99",
        attempt: 1,
        platform: "win32",
        env: {
          RUNNER_TEMP: "D:\\a\\_temp",
          USERPROFILE: "C:\\Users\\runneradmin",
          GITHUB_WORKSPACE: "D:\\a\\repo\\repo",
          GH_AW_ROUTING_FORBIDDEN_PATHS: unverifiable,
        },
      });
      expect(opaqueWslMount).toBeNull();
    }

    // Symlinked tool subdirectory (e.g. $HOME/.cache -> /srv/ci) and nested narrow bind
    // ($HOME/.local/share -> /srv/share) must resolve their symlink targets so a summary under
    // either target is relocated just as AWF's bootstrap overlap check requires.
    if (process.platform !== "win32") {
      const symBase = fs.mkdtempSync(path.join(os.homedir(), ".aw3-symcache-"));
      try {
        const fakeHome = path.join(symBase, "home");
        const target = path.join(symBase, "srv-ci");
        const tempDir = path.join(target, "_temp");
        fs.mkdirSync(path.join(fakeHome, ".local"), { recursive: true });
        fs.mkdirSync(tempDir, { recursive: true });
        fs.symlinkSync(target, path.join(fakeHome, ".cache"));
        const relocated = resolveSafeSummaryFile(path.join(tempDir, "awf-routing-learning-summary.json"), {
          workflow: "triage",
          runId: "99",
          attempt: 1,
          env: {
            HOME: fakeHome,
            RUNNER_TEMP: tempDir,
            GITHUB_WORKSPACE: path.join(symBase, "work"),
          },
        });
        expect(relocated).toBe(path.join(fakeHome, ".gh-aw-routing-learning", "triage-99-1.json"));

        const shareTarget = path.join(symBase, "srv-share");
        const shareTemp = path.join(shareTarget, "_temp");
        fs.mkdirSync(shareTemp, { recursive: true });
        fs.symlinkSync(shareTarget, path.join(fakeHome, ".local", "share"));
        const relocatedNarrow = resolveSafeSummaryFile(path.join(shareTemp, "awf-routing-learning-summary.json"), {
          workflow: "triage",
          runId: "99",
          attempt: 1,
          env: {
            HOME: fakeHome,
            RUNNER_TEMP: shareTemp,
            GITHUB_WORKSPACE: path.join(symBase, "work"),
          },
        });
        expect(relocatedNarrow).toBe(path.join(fakeHome, ".gh-aw-routing-learning", "triage-99-1.json"));
      } finally {
        fs.rmSync(symBase, { recursive: true, force: true });
      }
    }

    // Native Windows WSL mount alias (e.g. /mnt/c/Users/All Users -> C:\ProgramData) must canonicalize
    // through Windows realpath so overlap checks match C:\ProgramData paths.
    if (process.platform === "win32" && fs.existsSync("C:\\Users\\All Users") && fs.existsSync("C:\\ProgramData")) {
      const aliasRelocated = resolveSafeSummaryFile("C:\\ProgramData\\awf-routing-learning-summary.json", {
        workflow: "triage",
        runId: "99",
        attempt: 1,
        platform: "win32",
        env: {
          USERPROFILE: "C:\\Users\\runneradmin",
          RUNNER_TEMP: "C:\\ProgramData",
          GITHUB_WORKSPACE: "D:\\a\\repo\\repo",
          GH_AW_ROUTING_FORBIDDEN_PATHS: "/mnt/c/Users/All Users",
        },
      });
      expect(aliasRelocated).toBe("C:\\Users\\runneradmin\\.gh-aw-routing-learning\\triage-99-1.json");
    }

    // Copilot always passes --session-state-dir, so ambient AWF_SESSION_STATE_DIR is ignored for it.
    const copilotSessionEnv = resolveSafeSummaryFile("/home/runner/work/_temp/awf-routing-learning-summary.json", {
      workflow: "triage",
      runId: "99",
      attempt: 1,
      platform: "linux",
      env: {
        HOME: "/home/runner",
        RUNNER_TEMP: "/home/runner/work/_temp",
        GITHUB_WORKSPACE: "/home/runner/work/repo/repo",
        GH_AW_ROUTING_ENGINE: "copilot",
        AWF_SESSION_STATE_DIR: "/home/runner",
      },
    });
    expect(copilotSessionEnv).toBe("/home/runner/work/_temp/awf-routing-learning-summary.json");
  });

  it("counts active prior-generation runs across a concurrency edit, merges page-2 re-runs, and rejects malformed generation hashes", async () => {
    // 1. Concurrency edit (queued -> overlapping): #51 completed at 10:01, #52 active at 10:10 under old gen,
    //    #53 decides at 10:16 under new gen -> unknown_turn_rule_before=53 counts #52 so in_flight=1.
    const editDecision = computeTurns({
      listing: {
        pages_verified: true,
        reaches_start: true,
        runs: [
          { id: 1053, run_number: 53, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:16:00Z" },
          { id: 1052, run_number: 52, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:10:00Z" },
          { id: 1051, run_number: 51, run_attempt: 1, event: "issues", head_branch: "main", status: "completed", conclusion: "success", created_at: "2026-11-27T10:01:00Z" },
        ],
      },
      this_run: { run_number: 53, run_attempt: 1, created_at: "2026-11-27T10:16:00Z" },
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 51,
      default_branch: "main",
      now: "2026-11-27T10:16:30Z",
      reset_after_run: 0,
      reconciled_through: 51,
      unresolved_runs: [],
      active_runs: [],
      unknown_turn_rule_before: 53,
    });
    expect(editDecision).toMatchObject({ allowed: true, turn: true, in_flight: 1, reason: "clear" });

    // 2. Page-2 active re-run sighting supersedes page-1 completed attempt 1 for in_flight in both modes.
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

    // 3. Malformed generation.hash ("") is rejected as unreadable rather than clearing unexplained/suspensions.
    const badGenState = {
      ...emptyState("triage"),
      generation: { hash: "", since_run: 1 },
      last_run: 10,
      reconciled_through: 10,
      unresolved_runs: [],
      unexplained: 2,
      scopes: {
        "copilot/cost/shared": {
          incumbent: null,
          last_role: "serve",
          last_success_seq: 1,
          pairs: {
            "github-copilot/model-a@high": {
              history: [[1, "2026-11-26T10:00:00Z", false, 5, 5, null]],
              streak: 3,
              tests: 3,
              suspended: { since_seq: 1, pending: 3 },
              seen: "2026-11-26T10:00:00Z",
            },
          },
        },
      },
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

    // 4. An older active turn-holder transitioning queued -> in_progress between status queries
    //    is still caught because pre-start statuses are queried before in_progress.
    let transitionedToInProgress = false;
    const seenOrder = [];
    const transitionList = vi.fn().mockImplementation(({ status }) => {
      if (status) {
        seenOrder.push(status);
        if (status === "queued") {
          // Run #50 transitions to in_progress right before queued finishes.
          transitionedToInProgress = true;
          return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
        }
        if (status === "in_progress") {
          return Promise.resolve({
            data: transitionedToInProgress
              ? {
                  total_count: 1,
                  workflow_runs: [{ id: 1050, run_number: 50, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T08:00:00Z" }],
                }
              : { total_count: 0, workflow_runs: [] },
          });
        }
        return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
      }
      return Promise.resolve({
        data: {
          total_count: 300,
          workflow_runs: Array.from({ length: 100 }, (_, i) => ({
            id: 1299 - i,
            run_number: 299 - i,
            run_attempt: 1,
            event: "issues",
            head_branch: "main",
            status: i === 0 ? "in_progress" : "completed",
            conclusion: i === 0 ? null : "success",
            created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - i * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
          })),
        },
      });
    });
    const transFetched = await fetchRunsForPrepare({
      githubClient: { rest: { actions: { listWorkflowRuns: transitionList } } },
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "1299",
      runNumber: 299,
      attempt: 1,
      mode: "live",
      concurrencyMode: "overlapping",
      maxRunTimeMinutes: 30,
      nowIso: "2026-11-27T10:01:00Z",
      state: { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 298, reconciled_through: 298, unresolved_runs: [] },
    });
    expect(seenOrder.indexOf("queued")).toBeLessThan(seenOrder.indexOf("in_progress"));
    const transDecision = computeTurns({
      listing: transFetched.listing,
      this_run: transFetched.thisRun,
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 298,
      default_branch: "main",
      now: "2026-11-27T10:01:00Z",
      reset_after_run: 0,
      reconciled_through: 298,
      unresolved_runs: [],
      active_runs: transFetched.activeRuns,
      older_active_unknown: transFetched.olderActiveUnknown,
    });
    expect(transDecision).toMatchObject({ allowed: true, turn: true, in_flight: 1, reason: "clear" });

    // 5. Shifted page 2 where total_count grew (199 -> 200) while run #198 is absent from the
    //    covered span must fail closed as listing_incomplete rather than accepting in_flight: 0.
    const shiftedList = vi.fn().mockImplementation(({ page, status }) => {
      if (status) return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
      if (page === 1) {
        // 100 runs: #200, #199, #197..#100 (#198 missing due to lag), total_count = 199.
        const nums = [200, 199, ...Array.from({ length: 98 }, (_, i) => 197 - i)];
        return Promise.resolve({
          data: {
            total_count: 199,
            workflow_runs: nums.map(n => ({
              id: 2000 + n,
              run_number: n,
              run_attempt: 1,
              event: "issues",
              head_branch: "main",
              status: n === 200 ? "in_progress" : "completed",
              conclusion: n === 200 ? null : "success",
              created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - (200 - n) * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
            })),
          },
        });
      }
      // Page 2 after #198 appeared on page 1: total_count = 200, #100..#1 (1 boundary duplicate #100).
      const nums = Array.from({ length: 100 }, (_, i) => 100 - i);
      return Promise.resolve({
        data: {
          total_count: 200,
          workflow_runs: nums.map(n => ({
            id: 2000 + n,
            run_number: n,
            run_attempt: 1,
            event: "issues",
            head_branch: "main",
            status: "completed",
            conclusion: "success",
            created_at: new Date(Date.parse("2026-11-27T10:00:00Z") - (200 - n) * 60_000).toISOString().replace(/\.\d{3}Z$/, "Z"),
          })),
        },
      });
    });
    const shiftedFetched = await fetchRunsForPrepare({
      githubClient: { rest: { actions: { listWorkflowRuns: shiftedList } } },
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "2196",
      runNumber: 196,
      attempt: 1,
      mode: "live",
      concurrencyMode: "overlapping",
      maxRunTimeMinutes: 120,
      nowIso: "2026-11-27T10:01:00Z",
      state: { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 195, reconciled_through: 195, unresolved_runs: [] },
    });
    expect(shiftedFetched.listing?.pages_verified).toBe(false);

    // 6. A delayed observe save that overwrote last_role="observe" must not release a live test's share,
    //    even across a definition edit (GEN_A -> GEN_B).
    const delayedObserveState = {
      ...emptyState("triage"),
      generation: { hash: GEN_A, since_run: 1 },
      last_run: 21,
      reconciled_through: 21,
      unresolved_runs: [],
      scopes: {
        "copilot/cost/balanced": {
          incumbent: "github-copilot/model-b@high",
          last_role: "observe",
          last_live_role: "test",
          last_success_seq: 5,
          pairs: {},
        },
      },
    };
    for (const gen of [GEN_A, GEN_B]) {
      const delayedSummary = buildSummary({
        state: delayedObserveState,
        run: { workflow: "triage", run: { id: "2022", number: 22, attempt: 1 }, at: "2026-11-27T10:10:00Z", generation: gen, mode: "live", scope: "copilot/cost/balanced" },
        level: "balanced",
      });
      expect(delayedSummary.explore.share).toBe(false);
    }

    // 7. When page 1 sees a completed failed save (#199) and page 2 throws, preserve page 1 so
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
      active_runs: page2Failed.activeRuns,
      older_active_unknown: page2Failed.olderActiveUnknown,
    });
    expect(page2Decision).toMatchObject({ allowed: false, turn: false, in_flight: 0, reason: "earlier_run_unsaved" });

    // 8. Failed current-run getWorkflowRun lookup AND inconsistent total_count/length both preserve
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
        active_runs: fetched.activeRuns,
        older_active_unknown: fetched.olderActiveUnknown,
      });
      expect(decision).toMatchObject({ allowed: false, turn: false, in_flight: 0, reason: "earlier_run_unsaved" });
      expect(decision.used.map(u => u.run_number)).toContain(11);
    }

    // 9. Short listing (reaches_start=true) with a recent gap at #10 still runs ACTIVE_STATUSES
    //    so active holder #10 from the previous quarter hour is counted in in_flight=1.
    const shortGapList = vi.fn().mockImplementation(({ status }) => {
      if (status === "in_progress") {
        return Promise.resolve({
          data: {
            total_count: 1,
            workflow_runs: [{ id: 5010, run_number: 10, run_attempt: 1, event: "issues", head_branch: "main", status: "in_progress", conclusion: null, created_at: "2026-11-27T10:12:00Z" }],
          },
        });
      }
      if (status) return Promise.resolve({ data: { total_count: 0, workflow_runs: [] } });
      // Runs 1..9, 11, 12 (missing #10), total_count = 11 -> reaches_start = true.
      const nums = [12, 11, 9, 8, 7, 6, 5, 4, 3, 2, 1];
      return Promise.resolve({
        data: {
          total_count: nums.length,
          workflow_runs: nums.map(n => ({
            id: 5000 + n,
            run_number: n,
            run_attempt: 1,
            event: "issues",
            head_branch: "main",
            status: n === 12 ? "in_progress" : "completed",
            conclusion: n === 12 ? null : "success",
            created_at: n === 12 ? "2026-11-27T10:15:00Z" : n === 11 ? "2026-11-27T10:14:00Z" : `2026-11-27T09:0${n}:00Z`,
          })),
        },
      });
    });
    const shortGapFetched = await fetchRunsForPrepare({
      githubClient: { rest: { actions: { listWorkflowRuns: shortGapList } } },
      owner: "octo",
      repo: "repo",
      workflowFile: "triage.lock.yml",
      defaultBranch: "main",
      runId: "5012",
      runNumber: 12,
      attempt: 1,
      mode: "live",
      concurrencyMode: "overlapping",
      maxRunTimeMinutes: 30,
      nowIso: "2026-11-27T10:15:30Z",
      state: { ...emptyState("triage"), generation: { hash: GEN_A, since_run: 1 }, last_run: 9, reconciled_through: 9, unresolved_runs: [] },
    });
    const shortGapDecision = computeTurns({
      listing: shortGapFetched.listing,
      this_run: shortGapFetched.thisRun,
      concurrency_mode: "overlapping",
      max_run_time_minutes: 30,
      mode: "live",
      last_run: 9,
      default_branch: "main",
      now: "2026-11-27T10:15:30Z",
      reset_after_run: 0,
      reconciled_through: 9,
      unresolved_runs: [],
      active_runs: shortGapFetched.activeRuns,
      older_active_unknown: shortGapFetched.olderActiveUnknown,
    });
    expect(shortGapDecision).toMatchObject({ allowed: true, turn: true, in_flight: 1, reason: "clear" });
  });
});
