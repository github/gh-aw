const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");

// Execute the actual trusted collection script, with no network or credentials.
const workflow = fs.readFileSync(path.join(__dirname, "../.github/workflows/auditor.md"), "utf8");
const script = workflow
  .split("          script: |\n")[1]
  .split("      - name: Upload compact collection")[0]
  .split("\n")
  .map(line => line.replace(/^ {12}/, ""))
  .join("\n");
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const collect = new AsyncFunction("require", "process", "context", "github", "core", "Date", script);
const now = new Date().toISOString();
const timeoutError = () => Object.assign(new Error("spawnSync gh ETIMEDOUT"), { code: "ETIMEDOUT" });

test("final PR refresh includes pagination headers and fails closed", () => {
  const refresh = workflow.split("Immediately before publication refresh")[1].split("## Make one focused fix")[0];
  assert.match(refresh, /gh api --include/);
  assert.match(refresh, /sort=created&direction=asc&per_page=100&page=N/);
  assert.match(refresh, /response Link headers/);
  assert.match(refresh, /Stop after ten pages/);
  assert.match(refresh, /identities\s+repeat/);
  assert.match(refresh, /call `noop`/);
});

const run = (id, overrides = {}) => ({
  id,
  run_attempt: 1,
  path: `.github/workflows/example-${id}.lock.yml`,
  status: "completed",
  conclusion: "failure",
  created_at: now,
  updated_at: now,
  html_url: `https://github.com/example/repo/actions/runs/${id}`,
  ...overrides,
});

async function fixture(t, options = {}) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "auditor-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const cache = path.join(root, "cache");
  const data = path.join(root, "data");
  fs.mkdirSync(cache);
  if (options.state) {
    fs.writeFileSync(path.join(cache, "checkpoint.json"), JSON.stringify(options.state));
  }
  const runs = options.runs || [];
  const calls = [];
  const outputs = {};
  const warnings = [];
  const clock = { time: options.time || now };
  let rateLimitCalls = 0;
  class FixtureDate extends Date {
    constructor(...args) {
      super(...(args.length ? args : [clock.time]));
    }
    static now() {
      return Date.parse(clock.time);
    }
  }
  let used = 20;
  const github = {
    rest: {
      actions: {
        listWorkflowRunsForRepo: async () => assert.fail("Discovery must use health, not an all-run census"),
        listWorkflowRuns: async params => {
          calls.push(["prior-history", params.workflow_id]);
          assert.equal(params.status, undefined);
          assert.equal(params.per_page, 2);
          if (options.historyError) throw new Error("Prior collection history unavailable");
          return {
            data: {
              total_count: options.previousRun ? 2 : 1,
              workflow_runs: [{ id: 99, conclusion: null }, ...(options.previousRun ? [{ id: 41, conclusion: options.previousRun }] : [])],
            },
          };
        },
        getWorkflowRun: async params => {
          calls.push(["tracked", params.run_id]);
          const selected = runs.find(r => r.id === params.run_id);
          if (!selected) throw new Error("Tracked run unavailable");
          return { data: selected };
        },
      },
      pulls: {
        list: async params => {
          calls.push(["prs", params.page]);
          if (options.prError) throw new Error("PR access denied");
          const prs = options.prs || [];
          return {
            data: prs.slice((params.page - 1) * 100, params.page * 100),
            headers: {
              link: options.prOverflow || params.page * 100 < prs.length ? '<next>; rel="next"' : "",
            },
          };
        },
      },
      rateLimit: {
        get: async () => {
          rateLimitCalls++;
          if ((options.rateLimitFailures || []).includes(rateLimitCalls)) {
            throw new Error("Rate limit unavailable");
          }
          return {
            data: { resources: { core: { remaining: 1000, used, reset: (options.rateResetCalls || []).includes(rateLimitCalls) ? 10000 : 9999 } } },
          };
        },
      },
    },
  };
  const mockRequire = name => {
    if (name !== "node:child_process") return require(name);
    return {
      execFileSync: (command, args) => {
        assert.equal(command, "gh");
        calls.push(args);
        if (args[1] === "version") return "gh aw test-version";
        assert.ok(!args.includes("all"));
        if (args[1] === "health") {
          if (options.healthTimeout) throw timeoutError();
          assert.ok(args.includes("--full"));
          assert.equal(args[args.indexOf("--repo") + 1], "example/repo");
          const start = args[args.indexOf("--start-date") + 1];
          const end = args[args.indexOf("--end-date") + 1];
          assert.equal(Date.parse(start), Date.parse(clock.time) - 86400000);
          assert.equal(end, clock.time);
          const recent = runs.filter(r => Date.parse(r.created_at) >= Date.parse(start) && Date.parse(r.created_at) <= Date.parse(end) && r.path.endsWith(".lock.yml"));
          clock.time = new Date(Date.parse(clock.time) + (options.healthElapsedMs || 0)).toISOString();
          return JSON.stringify({
            schema_version: 1,
            coverage: {
              partial: false,
              inventory_complete: true,
              verification_complete: true,
              ...options.healthCoverage,
            },
            details: {
              failure_representatives: recent.filter(r => r.conclusion === "failure" && !options.representativeStatus).map(r => ({ workflow_path: r.path, run_id: r.id })),
              workflows: recent.map(r => ({
                workflow_path: r.path,
                intentional_failure: options.intentional,
                revisions: [
                  {
                    status: options.representativeStatus === "revision_unknown" ? "revision_unknown" : "failures_observed",
                    current: { run_ids: options.representativeStatus === "superseded" ? [] : [r.id] },
                  },
                ],
              })),
            },
          });
        }
        if (args[1] === "logs") {
          clock.time = new Date(Date.parse(clock.time) + (options.logElapsedMs || 0)).toISOString();
          used += options.logCost || 0;
          const id = Number(args[args.indexOf("--after-run-id") + 1]) + 1;
          assert.equal(args[args.indexOf("--count") + 1], "2");
          const timeout = (options.logTimeouts || []).find(item => item.id === id && item.audit === args.includes("--audit"));
          if (timeout?.kind === "subprocess") throw timeoutError();
          const selected = runs.find(item => item.id === id);
          assert.equal(args[args.indexOf("--end-date") + 1], new Date(Date.parse(selected.created_at) + 1000).toISOString());
          const report = {
            runs: [
              {
                run_id: id,
                run_attempt: String(selected.run_attempt),
                updated_at: selected.updated_at,
                status: selected.status,
                conclusion: selected.conclusion,
                intentional_failure: options.intentional,
              },
            ],
            failure_clusters: [
              {
                id: "local-cluster",
                signal: { kind: "error", value: "E001", job: "agent", step: "execute" },
                signal_role: "failure_boundary",
                failure_kind: "driver_exit",
                evidence: "observed",
              },
            ],
            ...(options.partial ? { continuation: { before_run_id: id } } : {}),
            ...(timeout?.kind === "cli" ? { runs: [], partial: true, continuation: { message: "Timeout reached. Use these parameters to continue fetching more logs.", before_run_id: id + 1 } } : {}),
            ...(options.changedAttempt ? { runs: [{ run_id: id, run_attempt: "2" }] } : {}),
          };
          if (args.includes("--audit") && report.runs.length) {
            const output = args[args.indexOf("--output") + 1];
            fs.mkdirSync(output, { recursive: true });
            const auditFile = path.join(output, "audit.json");
            fs.writeFileSync(
              auditFile,
              JSON.stringify({
                overview: { run_id: id, conclusion: "failure" },
              })
            );
            report.runs[0].audit_path = auditFile;
          }
          return JSON.stringify(report);
        }
        assert.fail("Only health and budgeted logs queries may contact GitHub");
      },
    };
  };
  const core = {
    warning: message => warnings.push(message),
    setOutput: (key, value) => {
      outputs[key] = value;
    },
    summary: { addRaw: () => ({ write: async () => {} }) },
  };
  const execute = () => collect(mockRequire, { env: { CACHE_DIR: cache, DATA_DIR: data, GITHUB_RUN_ATTEMPT: String(options.runAttempt || 1) } }, { repo: { owner: "example", repo: "repo" }, runId: 99 }, github, core, FixtureDate);
  return { execute, calls, outputs, warnings, cache, data, runs, clock };
}

test("empty complete collection checkpoints but never audits or activates", async t => {
  const f = await fixture(t);
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.ok(fs.existsSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 0);
  assert.deepEqual(
    f.calls.filter(call => call[0] === "prior-history"),
    [["prior-history", "auditor.lock.yml"]]
  );
});

for (const conclusion of ["success", "failure", "cancelled"]) {
  test(`cache loss after collection with overall ${conclusion} cannot silently bootstrap`, async t => {
    const options = { runs: [run(42)] };
    const f = await fixture(t, options);
    await f.execute();
    assert.equal(f.outputs.has_new_failures, "true");
    options.previousRun = conclusion;
    fs.rmSync(f.cache, { recursive: true, force: true });
    f.calls.length = 0;
    await assert.rejects(f.execute(), /checkpoint cache is missing with prior Auditor execution history/);
    assert.equal(fs.existsSync(path.join(f.cache, "checkpoint.json")), false);
    assert.equal(f.outputs.has_new_failures, "false");
    assert.deepEqual(f.calls, [["prior-history", "auditor.lock.yml"]]);
  });
}

test("retry cannot bootstrap lost state from an earlier attempt", async t => {
  const f = await fixture(t, { runAttempt: 2 });
  await assert.rejects(f.execute(), /prior Auditor execution history/);
  assert.equal(fs.existsSync(path.join(f.cache, "checkpoint.json")), false);
  assert.equal(f.calls.filter(call => call[1] === "health").length, 0);
});

test("unavailable bootstrap history fails closed before discovery", async t => {
  const f = await fixture(t, { historyError: true });
  await assert.rejects(f.execute(), /Prior collection history unavailable/);
  assert.equal(fs.existsSync(path.join(f.cache, "checkpoint.json")), false);
  assert.equal(f.calls.filter(call => call[1] === "health").length, 0);
});

test("repeated observation is not new", async t => {
  const f = await fixture(t, { runs: [run(42)] });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.clusters[0].count, 1);
  assert.ok(fs.existsSync(path.join(f.data, manifest.clusters[0].audit_file)));
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 2);
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 1);
});

test("old-run rerun attempt is independently collected", async t => {
  const old = run(42);
  const f = await fixture(t, {
    runs: [run(42, { run_attempt: 2, created_at: new Date(Date.parse(now) - 7200000).toISOString() })],
    state: {
      version: 1,
      repository: "example/repo",
      checkpoint: now,
      seen: [`42-1-${old.updated_at}`],
      backlog: [],
      pending: [42],
    },
  });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
});

test("query-local symptom clusters merge by unique run identity", async t => {
  const f = await fixture(t, { runs: [run(42), run(43), run(44)] });
  await f.execute();
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.new_failures, 3);
  assert.equal(manifest.clusters.length, 1);
  assert.equal(manifest.clusters[0].count, 3);
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 1);
});

test("intentional failures and auditor never activate the agent", async t => {
  const f = await fixture(t, {
    runs: [run(42), run(43, { path: ".github/workflows/auditor.lock.yml" })],
    intentional: true,
  });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 0);
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 0);
});

test("PR pagination includes human and draft PRs on subsequent pages", async t => {
  const prs = Array.from({ length: 101 }, (_, n) => ({
    number: n + 1,
    title: `Human fix ${n}`,
    body: "",
    html_url: "https://github.com/pr",
    draft: true,
    head: { sha: "123" },
    base: { ref: "main" },
  }));
  const f = await fixture(t, { prs });
  await f.execute();
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.open_prs.length, 101);
  assert.equal(manifest.open_prs.at(-1).draft, true);
});

for (const [name, options] of [
  ["health API error", { healthCoverage: { partial: true, reason: "api_error" } }],
  ["incomplete request-budget discovery", { healthCoverage: { partial: true, reason: "request_budget", verification_complete: false } }],
  ["boundary cap with incomplete inventory", { healthCoverage: { partial: true, reason: "revision_boundary_incomplete", inventory_complete: false } }],
  ["boundary cap with incomplete verification", { healthCoverage: { partial: true, reason: "revision_boundary_incomplete", verification_complete: false } }],
  ["missing health completeness", { healthCoverage: { partial: undefined } }],
  ["incomplete PR pagination", { prOverflow: true }],
  ["PR access denied", { prError: true }],
  ["partial logs query", { runs: [run(42)], partial: true }],
  ["changed run attempt", { runs: [run(42)], changedAttempt: true }],
]) {
  test(`${name} fails closed without saving a checkpoint`, async t => {
    const f = await fixture(t, options);
    await assert.rejects(f.execute());
    assert.equal(f.outputs.has_new_failures, "false");
    assert.equal(fs.existsSync(path.join(f.cache, "checkpoint.json")), false);
    if (options.changedAttempt) {
      assert.equal(fs.existsSync(path.join(f.cache, "queries", `42-1-${now.replaceAll(":", "-")}`, "report.json")), false);
    }
  });
}

test("large historical failure inventory is outside recent discovery", async t => {
  const history = Array.from({ length: 40000 }, (_, n) => run(n + 1, { created_at: "2020-01-01T00:00:00Z" }));
  const f = await fixture(t, { runs: [...history, run(40001)] });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(f.calls.filter(call => call[1] === "health").length, 1);
  assert.equal(f.calls.filter(call => call[0] === "tracked").length, 1);
});

test("busy recent non-agentic runs do not overflow health discovery", async t => {
  const history = Array.from({ length: 1500 }, (_, n) => run(n + 1, { path: ".github/workflows/ci.yml" }));
  const f = await fixture(t, { runs: [...history, run(1501)] });
  await f.execute();
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(Date.parse(manifest.window_start), Date.parse(now) - 86400000);
  assert.equal(Date.parse(manifest.retention_start), Date.parse(now) - 86400000);
  assert.equal(manifest.new_failures, 1);
  assert.deepEqual(
    f.calls.filter(call => call[0] === "tracked"),
    [["tracked", 1501]]
  );
});

test("health cohorts retain processed backlog identities until expiry", async t => {
  const checkpoint = new Date(Date.parse(now) - 3600000).toISOString();
  const f = await fixture(t, {
    runs: [run(42)],
    state: { version: 1, repository: "example/repo", checkpoint, seen: [], backlog: [], pending: [] },
  });
  await f.execute();
  for (let hour = 1; hour <= 24; hour++) {
    f.clock.time = new Date(Date.parse(now) + hour * 3600000).toISOString();
    await f.execute();
    const state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
    assert.deepEqual(state.seen, [`42-1-${now}`]);
    assert.equal(state.backlog.length, 1);
    assert.equal(f.outputs.has_new_failures, "false");
  }
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 2);
  assert.equal(f.calls.filter(call => call[0] === "tracked").length, 25);
  f.clock.time = new Date(Date.parse(now) + 25 * 3600000).toISOString();
  await f.execute();
  const state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.deepEqual(state.seen, []);
  assert.deepEqual(state.backlog, []);
  assert.equal(f.calls.filter(call => call[0] === "tracked").length, 25);
});

for (const [name, age] of [
  ["failed health discovery", 3600000],
  ["failed discovery after a stale sample", 86400001],
]) {
  test(`${name} preserves an existing checkpoint and does not activate`, async t => {
    const state = {
      version: 1,
      repository: "example/repo",
      checkpoint: new Date(Date.parse(now) - age).toISOString(),
      seen: [],
      backlog: [],
      pending: [42],
    };
    const f = await fixture(t, { state, healthCoverage: { partial: true, reason: "api_error" } });
    await assert.rejects(f.execute(), /checkpoint|scope/);
    assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))), state);
    assert.equal(f.outputs.has_new_failures, "false");
    assert.equal(f.calls.filter(call => call[0] === "tracked").length, 0);
    assert.equal(f.calls.filter(call => call[1] === "health").length, 1);
    assert.deepEqual(f.warnings, []);
  });
}

test("a sample gap of exactly 24 hours adds no missed interval", async t => {
  const checkpoint = new Date(Date.parse(now) - 86400000).toISOString();
  const f = await fixture(t, {
    state: { version: 1, repository: "example/repo", checkpoint, seen: [], backlog: [], pending: [] },
  });
  await f.execute();
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(Date.parse(manifest.window_start), Date.parse(checkpoint));
  assert.deepEqual(manifest.sampling_gaps, []);
  assert.deepEqual(f.warnings, []);
});

test("stale samples resume current monitoring while preserving full prior state and explicit gaps", async t => {
  const f = await fixture(t, { runs: [run(42)] });
  await f.execute();
  const previousState = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"), "utf8"));
  const priorReport = previousState.backlog[0].report_file;
  const previousReport = JSON.parse(fs.readFileSync(path.join(f.cache, priorReport), "utf8"));
  assert.equal(previousState.backlog.length, 1);
  f.clock.time = new Date(Date.parse(now) + 25 * 3600000).toISOString();
  f.runs.push(run(43, { created_at: f.clock.time, updated_at: f.clock.time }));
  await f.execute();
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  const state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(state.checkpoint, f.clock.time);
  assert.equal(manifest.new_failures, 1);
  assert.equal(manifest.sampling_gaps.length, 1);
  const gap = manifest.sampling_gaps[0];
  assert.deepEqual(gap, {
    start: now,
    end: new Date(Date.parse(now) + 3600000).toISOString(),
    observed_at: f.clock.time,
    state_file: gap.state_file,
  });
  assert.match(gap.state_file, /^checkpoint-[a-f0-9]{64}\.json$/);
  const preserved = JSON.parse(fs.readFileSync(path.join(f.cache, "recovery", gap.state_file), "utf8"));
  assert.deepEqual(preserved, { state: previousState, reports: { [priorReport]: previousReport } });
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.data, "recovery", gap.state_file), "utf8")), preserved);
  assert.deepEqual(state.sampling_gaps, manifest.sampling_gaps);
  assert.match(f.warnings[0], /historical sampling gap.*remain unresolved/);

  f.clock.time = new Date(Date.parse(f.clock.time) + 3600000).toISOString();
  await f.execute();
  const next = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.deepEqual(next.sampling_gaps, state.sampling_gaps);
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(f.warnings.length, 2);
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.data, "recovery", gap.state_file), "utf8")), preserved);
});

for (const damage of ["missing", "changed"]) {
  test(`${damage} sampling-gap snapshot fails closed without advancing state`, async t => {
    const f = await fixture(t, {
      state: {
        version: 1,
        repository: "example/repo",
        checkpoint: new Date(Date.parse(now) - 25 * 3600000).toISOString(),
        seen: ["42-1-old"],
        backlog: [],
        pending: [42],
      },
    });
    await f.execute();
    const previous = fs.readFileSync(path.join(f.cache, "checkpoint.json"), "utf8");
    const state = JSON.parse(previous);
    const snapshot = path.join(f.cache, "recovery", state.sampling_gaps[0].state_file);
    if (damage === "missing") fs.unlinkSync(snapshot);
    else fs.writeFileSync(snapshot, "{}");
    f.clock.time = new Date(Date.parse(now) + 3600000).toISOString();
    await assert.rejects(f.execute(), damage === "missing" ? /ENOENT/ : /snapshot changed/);
    assert.equal(fs.readFileSync(path.join(f.cache, "checkpoint.json"), "utf8"), previous);
    assert.equal(f.outputs.has_new_failures, "false");
  });
}

test("invalid sampling-gap paths fail before collection", async t => {
  const state = {
    version: 1,
    repository: "example/repo",
    checkpoint: now,
    seen: [],
    backlog: [],
    pending: [],
    sampling_gaps: [
      {
        start: new Date(Date.parse(now) - 25 * 3600000).toISOString(),
        end: new Date(Date.parse(now) - 24 * 3600000).toISOString(),
        observed_at: now,
        state_file: "../checkpoint.json",
      },
    ],
  };
  const f = await fixture(t, { state });
  await assert.rejects(f.execute(), /Invalid sampling gap/);
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))), state);
  assert.deepEqual(f.calls, []);
});

test("stale backlog report traversal fails before discovery", async t => {
  const state = {
    version: 1,
    repository: "example/repo",
    checkpoint: new Date(Date.parse(now) - 25 * 3600000).toISOString(),
    seen: [],
    backlog: [{ report_file: "queries/../report.json" }],
    pending: [],
  };
  const f = await fixture(t, { state });
  await assert.rejects(f.execute(), /Invalid prior report reference/);
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))), state);
  assert.equal(f.outputs.has_new_failures, "false");
  assert.deepEqual(f.calls, []);
});

test("unfinished run is discovered by health after failing", async t => {
  const f = await fixture(t, { runs: [run(42, { status: "in_progress", conclusion: null })] });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))).pending, []);
  Object.assign(f.runs[0], { status: "completed", conclusion: "failure" });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
  assert.ok(f.calls.some(call => call[0] === "tracked" && call[1] === 42));
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))).pending, []);
});

test("26 failures checkpoint the excess and proceed without newly created runs", async t => {
  const f = await fixture(t, { runs: Array.from({ length: 26 }, (_, n) => run(n + 1)) });
  await f.execute();
  let manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.new_failures, 25);
  assert.equal(manifest.evidence_complete, false);
  assert.equal(manifest.deferred_failures, 1);
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 0);
  let state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(state.seen.length, 25);
  assert.deepEqual(state.pending, [26]);
  f.clock.time = new Date(Date.parse(now) + 3600000).toISOString();
  await f.execute();
  manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.new_failures, 1);
  assert.equal(manifest.evidence_complete, true);
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(manifest.clusters[0].count, 26);
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 1);
  state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(state.seen.length, 26);
  assert.deepEqual(state.pending, []);
});

test("over 100 deferred failures drain in bounded batches", async t => {
  const f = await fixture(t, { runs: Array.from({ length: 126 }, (_, n) => run(n + 1)) });
  for (let n = 0; n < 6; n++) {
    f.clock.time = new Date(Date.parse(now) + n * 3600000).toISOString();
    await f.execute();
    assert.equal(f.outputs.has_new_failures, n === 5 ? "true" : "false");
  }
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.clusters[0].count, 126);
  assert.equal(manifest.deferred_failures, 0);
  assert.equal(f.calls.filter(call => call[1] === "logs" && !call.includes("--audit")).length, 126);
});

test("shared API budget interruption checkpoints a resumable evidence batch", async t => {
  const f = await fixture(t, {
    runs: Array.from({ length: 6 }, (_, n) => run(n + 1)),
    logCost: 30,
  });
  await f.execute();
  let state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(state.seen.length, 5);
  assert.deepEqual(state.pending, [6]);
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json"))).evidence_complete, false);
  assert.equal(f.outputs.has_new_failures, "false");
  await f.execute();
  state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(state.seen.length, 6);
  assert.deepEqual(state.pending, []);
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json"))).clusters[0].count, 6);
});

test("near-exhausted API budget defers audits and resumes from cached reports", async t => {
  const f = await fixture(t, {
    runs: Array.from({ length: 5 }, (_, n) => run(n + 1)),
    logCost: 25,
  });
  await f.execute();
  let state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  let manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.deepEqual(state.seen, []);
  assert.deepEqual(state.pending, [1, 2, 3, 4, 5]);
  assert.equal(state.backlog.length, 5);
  assert.equal(manifest.evidence_complete, false);
  assert.equal(manifest.deferred_failures, 5);
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 0);
  assert.ok(f.warnings.some(message => message.includes("deferring audits")));

  await f.execute();
  state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(state.seen.length, 5);
  assert.deepEqual(state.pending, []);
  assert.equal(manifest.evidence_complete, true);
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(f.calls.filter(call => call[1] === "logs" && !call.includes("--audit")).length, 5);
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 1);
});

test("exceeded API budget or reset during audit leaves the checkpoint unchanged", async t => {
  for (const options of [{ logCost: 151 }, { rateResetCalls: [3] }]) {
    await t.test(JSON.stringify(options), async t => {
      const state = {
        version: 1,
        repository: "example/repo",
        checkpoint: new Date(Date.parse(now) - 3600000).toISOString(),
        seen: [],
        backlog: [],
        pending: [],
      };
      const f = await fixture(t, { state, runs: [run(42)], ...options });
      await assert.rejects(f.execute(), /API (budget exceeded or reset|rate window reset)/);
      assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))), state);
      assert.equal(f.outputs.has_new_failures, "false");
      assert.equal(f.calls.filter(call => call.includes("--audit")).length, 0);
    });
  }
});

test("initial rate-limit lookup failure does not advance the checkpoint", async t => {
  const state = {
    version: 1,
    repository: "example/repo",
    checkpoint: new Date(Date.parse(now) - 3600000).toISOString(),
    seen: [],
    backlog: [],
    pending: [],
  };
  const f = await fixture(t, { state, rateLimitFailures: [1] });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))), state);
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.complete, false);
  assert.equal(manifest.evidence_complete, false);
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 0);
});

test("rate-limit lookup failure after a deferred log leaves the checkpoint unchanged", async t => {
  const state = {
    version: 1,
    repository: "example/repo",
    checkpoint: new Date(Date.parse(now) - 3600000).toISOString(),
    seen: [],
    backlog: [],
    pending: [],
  };
  const f = await fixture(t, {
    runs: [run(42), run(43)],
    state,
    logTimeouts: [{ id: 42, audit: false, kind: "cli" }],
    rateLimitFailures: [3, 4],
  });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))), state);
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.complete, false);
  assert.equal(manifest.evidence_complete, false);
  assert.ok(f.warnings.some(message => message.includes("checkpoint unchanged")));
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 1);
});

test("tracked successful completion and superseded failure drop obsolete opportunities", async t => {
  const f = await fixture(t, { runs: [run(42), run(43, { status: "queued", conclusion: null })] });
  await f.execute();
  f.runs.forEach(r =>
    Object.assign(r, {
      created_at: "2020-01-01T00:00:00Z",
      run_attempt: 2,
      status: "completed",
      conclusion: "success",
    })
  );
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  const state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.deepEqual(state.pending, []);
  assert.deepEqual(state.backlog, []);
});

test("unobserved rerun outside the health horizon is explicitly not covered", async t => {
  const f = await fixture(t, {
    runs: [run(42, { created_at: "2020-01-01T00:00:00Z", run_attempt: 2 })],
  });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 0);
});

for (const status of ["superseded", "jobless", "unverified", "revision_unknown"]) {
  test(`health ${status} representatives never activate or download logs`, async t => {
    const f = await fixture(t, { runs: [run(42)], representativeStatus: status });
    await f.execute();
    assert.equal(f.outputs.has_new_failures, "false");
    assert.equal(f.calls.filter(call => call[1] === "logs").length, 0);
  });
}

for (const status of ["superseded", "revision_unknown"]) {
  test(`historic boundary cap does not make ${status} representatives actionable`, async t => {
    const f = await fixture(t, {
      runs: [run(42)],
      representativeStatus: status,
      healthCoverage: { partial: true, reason: "revision_boundary_incomplete", workflows_with_incomplete_revision_evidence: 2 },
    });
    await f.execute();
    assert.equal(f.outputs.has_new_failures, "false");
    assert.equal(f.calls.filter(call => call[1] === "logs").length, 0);
  });
}

test("historic boundary probe cap keeps revision-verified current failures actionable", async t => {
  const f = await fixture(t, {
    runs: [run(42)],
    healthCoverage: { partial: true, reason: "revision_boundary_incomplete", workflows_with_incomplete_revision_evidence: 2 },
  });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.discovery.partial, true);
  assert.equal(manifest.discovery.reason, "revision_boundary_incomplete");
  assert.equal(manifest.discovery.workflows_with_incomplete_revision_evidence, 2);
  assert.ok(fs.existsSync(path.join(f.cache, "checkpoint.json")));
});

test("missing job-step details keep revision-verified failures actionable", async t => {
  const f = await fixture(t, {
    runs: [run(42)],
    healthCoverage: { partial: true, reason: "job_evidence_incomplete" },
  });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
  const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
  assert.equal(manifest.discovery.partial, true);
  assert.equal(manifest.discovery.reason, "job_evidence_incomplete");
});

for (const incomplete of ["inventory_complete", "verification_complete"]) {
  test(`timed-out ${incomplete} defers and retries without losing checkpoint state`, async t => {
    const options = { runs: [run(42)] };
    const f = await fixture(t, options);
    await f.execute();
    const checkpoint = fs.readFileSync(path.join(f.cache, "checkpoint.json"), "utf8");
    const previous = JSON.parse(checkpoint);
    const reportFile = path.join(f.cache, previous.backlog[0].report_file);
    const report = fs.readFileSync(reportFile, "utf8");
    options.healthCoverage = { partial: true, reason: "time_budget", [incomplete]: false };
    f.calls.length = 0;
    for (const [timeout, nextTimeout] of [
      [300, 600],
      [600, 900],
      [900, 900],
    ]) {
      await f.execute();
      assert.equal(f.outputs.has_new_failures, "false");
      assert.equal(fs.readFileSync(path.join(f.cache, "checkpoint.json"), "utf8"), checkpoint);
      assert.equal(fs.readFileSync(reportFile, "utf8"), report);
      const call = f.calls.filter(call => call[1] === "health").at(-1);
      assert.equal(call[call.indexOf("--timeout") + 1], `${timeout}s`);
      assert.equal(JSON.parse(fs.readFileSync(path.join(f.cache, "health-retry.json"))).timeout_seconds, nextTimeout);
      const manifest = JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json")));
      assert.equal(manifest.complete, false);
      assert.equal(manifest.evidence_complete, false);
      assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "health.json"))).coverage[incomplete], false);
    }
    assert.equal(f.calls.filter(call => call[1] === "logs" || call[0] === "tracked" || call[0] === "prs").length, 0);
    assert.match(f.warnings.at(-1), /maximum was reached.*unverified/);
    options.healthCoverage = undefined;
    await f.execute();
    assert.equal(fs.existsSync(path.join(f.cache, "health-retry.json")), false);
    assert.deepEqual(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))).seen, previous.seen);
    f.calls.length = 0;
    await f.execute();
    const call = f.calls.find(call => call[1] === "health");
    assert.equal(call[call.indexOf("--timeout") + 1], "300s");
  });
}

test("deferred bootstrap resumes validated initial state without fabricating a successful checkpoint", async t => {
  const options = {
    runs: [run(42)],
    healthCoverage: { partial: true, reason: "time_budget", verification_complete: false },
  };
  const f = await fixture(t, options);
  await f.execute();
  assert.equal(fs.existsSync(path.join(f.cache, "checkpoint.json")), false);
  const retry = JSON.parse(fs.readFileSync(path.join(f.cache, "health-retry.json")));
  assert.equal(retry.initial_state.checkpoint, new Date(Date.parse(now) - 3600000).toISOString());
  options.previousRun = "success";
  options.healthCoverage = undefined;
  f.calls.length = 0;
  await f.execute();
  assert.equal(f.calls.filter(call => call[0] === "prior-history").length, 0);
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json"))).checkpoint, now);
  assert.equal(fs.existsSync(path.join(f.cache, "health-retry.json")), false);
});

test("retry cannot conceal a later API error or advance its saved checkpoint", async t => {
  const options = { healthCoverage: { partial: true, reason: "time_budget", verification_complete: false } };
  const f = await fixture(t, options);
  await f.execute();
  const retry = fs.readFileSync(path.join(f.cache, "health-retry.json"), "utf8");
  options.healthCoverage = { partial: true, reason: "api_error" };
  await assert.rejects(f.execute(), /Incomplete health discovery/);
  assert.equal(fs.readFileSync(path.join(f.cache, "health-retry.json"), "utf8"), retry);
  assert.equal(fs.existsSync(path.join(f.cache, "checkpoint.json")), false);
  assert.equal(f.outputs.has_new_failures, "false");
});

test("invalid retry budget fails before discovery", async t => {
  const f = await fixture(t, {
    state: { version: 1, repository: "example/repo", checkpoint: now, seen: [], backlog: [], pending: [] },
  });
  fs.writeFileSync(
    path.join(f.cache, "health-retry.json"),
    JSON.stringify({
      version: 1,
      repository: "example/repo",
      checkpoint: now,
      timeout_seconds: 3600,
    })
  );
  await assert.rejects(f.execute(), /Invalid health retry state/);
  assert.deepEqual(f.calls, []);
});

test("slow discovery and logs defer audits durably and reuse reports next hour", async t => {
  const options = { runs: [run(42)], healthElapsedMs: 900000, logElapsedMs: 120000 };
  const f = await fixture(t, options);
  await f.execute();
  let state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.deepEqual(state.seen, []);
  assert.deepEqual(state.pending, [42]);
  assert.equal(state.backlog.length, 1);
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 0);
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json"))).evidence_complete, false);
  options.healthElapsedMs = 0;
  options.logElapsedMs = 0;
  await f.execute();
  state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(state.backlog.length, 1);
  assert.deepEqual(state.pending, []);
  assert.deepEqual(state.seen, [`42-1-${now}`]);
  assert.equal(f.calls.filter(call => call[1] === "logs" && !call.includes("--audit")).length, 1);
  assert.equal(f.calls.filter(call => call.includes("--audit")).length, 1);
});

test("evidence deadline leaves unqueried failures pending rather than overrunning the job", async t => {
  const options = { runs: [run(42), run(43)], healthElapsedMs: 900000, logElapsedMs: 120000 };
  const f = await fixture(t, options);
  await f.execute();
  const state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.deepEqual(state.seen, [`42-1-${now}`]);
  assert.deepEqual(state.pending, [43]);
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 1);
  assert.equal(f.outputs.has_new_failures, "false");
  options.healthElapsedMs = 0;
  options.logElapsedMs = 0;
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "true");
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json"))).clusters[0].count, 2);
});

for (const kind of ["subprocess", "cli"]) {
  test(`${kind} logs timeout defers only that run and keeps collecting`, async t => {
    const options = { runs: [run(42), run(43)], logTimeouts: [{ id: 42, audit: false, kind }] };
    const f = await fixture(t, options);
    await f.execute();
    let state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
    assert.deepEqual(state.seen, [`43-1-${now}`]);
    assert.deepEqual(state.pending, [42]);
    assert.deepEqual(
      state.backlog.map(item => item.run.id),
      [43]
    );
    assert.equal(f.outputs.has_new_failures, "false");
    assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json"))).evidence_complete, false);
    assert.match(f.warnings.join("\n"), /Deferred run 42/);
    options.logTimeouts = [];
    await f.execute();
    state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
    assert.deepEqual(state.pending, []);
    assert.equal(f.outputs.has_new_failures, "true");
  });
}

for (const kind of ["subprocess", "cli"]) {
  test(`${kind} audit timeout leaves new failures pending without activating`, async t => {
    const options = { runs: [run(42)], logTimeouts: [{ id: 42, audit: true, kind }] };
    const f = await fixture(t, options);
    await f.execute();
    let state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
    assert.deepEqual(state.seen, []);
    assert.deepEqual(state.pending, [42]);
    assert.equal(state.backlog.length, 1);
    assert.equal(f.outputs.has_new_failures, "false");
    assert.match(f.warnings.join("\n"), /Deferred audit of run 42/);
    options.logTimeouts = [];
    await f.execute();
    assert.equal(f.outputs.has_new_failures, "true");
  });
}

test("health subprocess timeout uses the bounded retry path", async t => {
  const f = await fixture(t, { healthTimeout: true });
  await f.execute();
  assert.equal(f.outputs.has_new_failures, "false");
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.cache, "health-retry.json"))).timeout_seconds, 600);
  assert.equal(JSON.parse(fs.readFileSync(path.join(f.data, "manifest.json"))).complete, false);
  assert.equal(f.calls.filter(call => call[1] === "logs").length, 0);
});

test("health removes previously collected superseded failures from the backlog", async t => {
  const options = { runs: [run(42)] };
  const f = await fixture(t, options);
  await f.execute();
  options.representativeStatus = "superseded";
  await f.execute();
  const state = JSON.parse(fs.readFileSync(path.join(f.cache, "checkpoint.json")));
  assert.deepEqual(state.backlog, []);
  assert.equal(f.outputs.has_new_failures, "false");
});

test("native exclusion and recovery-only dispatch policy are explicit", () => {
  assert.match(workflow, /excluded-files:\n\s+- "\*\*\/\*\.lock\.yml"/);
  assert.doesNotMatch(workflow, /ignore-files:/);
  assert.match(workflow, /workflow_dispatch:\n\s+inputs:/);
  assert.match(workflow, /if: github\.event_name == 'schedule' && needs\.collect\.outputs\.has_new_failures == 'true'/);
  assert.match(workflow, /github-token-for-extra-empty-commit: none/);
  assert.match(workflow, /name: Collect failure evidence\n\s+if: github\.event_name == 'schedule' \|\| \(github\.event_name == 'workflow_dispatch'.*inputs\.acknowledge_gap == true\)/);
  assert.match(workflow, /tools:\n\s+bash: \["\*"\]\n\s+edit:/);
});

test("agent prompt states success and checks before publication", () => {
  const prompt = workflow.split("\n# Auditor\n")[1];
  assert.ok(prompt);
  assert.match(prompt, /## Success criteria and self-check/);
  assert.match(prompt, /one validated, novel draft PR/);
  assert.match(prompt, /`noop` explaining why no safe fix can be published/);
  assert.match(prompt, /fresh PR deduplication/);
  assert.match(prompt, /Never publish when a required check is incomplete/);
});
