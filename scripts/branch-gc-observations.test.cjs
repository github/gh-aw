"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { test } = require("node:test");
const { ARTIFACT_NAME, DAY, MAX_OBSERVATION_GAP, loadPriorObservations, observationTempDirectory, observe, parseState, readRegularFile, writeObservations } = require("./branch-gc-observations.cjs");

const now = Date.parse("2026-06-01T00:00:00Z");
const sha = "a".repeat(40);
const fingerprint = "b".repeat(64);
const candidate = { name: "human/closed", sha, fingerprint, reason: "closed", notBefore: now - 30 * DAY };

test("cleanup reads only regular files within the supplied size limit", t => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "branch-gc-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const file = path.join(dir, "state");
  fs.writeFileSync(file, "data");
  fs.symlinkSync(file, `${file}.link`);
  assert.equal(readRegularFile(file, "invalid state", 4), "data");
  assert.throws(() => readRegularFile(file, "invalid state", 3), /invalid state/);
  assert.throws(() => readRegularFile(dir, "invalid state"), /invalid state/);
  assert.throws(() => readRegularFile(`${file}.link`, "invalid state"), /invalid state/);
});

test("artifact downloads preserve configured temp directories and fall back to the platform default", () => {
  assert.equal(observationTempDirectory({ RUNNER_TEMP: "runner-temp", TMPDIR: "tmp-dir" }), "runner-temp");
  assert.equal(observationTempDirectory({ TMPDIR: "tmp-dir" }), "tmp-dir");
  assert.equal(observationTempDirectory({}), os.tmpdir());
});

function prior(firstObservedAt, observedAt = now - DAY) {
  return {
    observedAt,
    branches: new Map([[candidate.name, { name: candidate.name, sha, fingerprint, firstObservedAt }]]),
  };
}

function artifactFixture() {
  const runStart = now - DAY;
  const run = {
    id: 123,
    path: ".github/workflows/copilot-maintenance.yml",
    head_branch: "main",
    head_sha: sha,
    repository: { full_name: "github/gh-aw", id: 456 },
    head_repository: { full_name: "github/gh-aw", id: 456 },
    event: "schedule",
    status: "completed",
    conclusion: "success",
    run_attempt: 1,
    run_started_at: new Date(runStart).toISOString(),
  };
  const artifact = {
    name: ARTIFACT_NAME,
    expired: false,
    created_at: new Date(runStart + 60000).toISOString(),
    workflow_run: { id: run.id, head_branch: "main", head_sha: sha, repository_id: 456, head_repository_id: 456 },
  };
  const state = {
    version: 1,
    repository: "github/gh-aw",
    defaultBranch: "main",
    runId: "123",
    runAttempt: 1,
    observedAt: runStart + 1000,
    branches: [{ name: candidate.name, sha, fingerprint, firstObservedAt: now - 16 * DAY }],
  };
  const fixture = { run, artifact, state, runs: [run], artifacts: [artifact] };
  fixture.api = args => {
    const endpoint = args.at(-1);
    if (endpoint.includes("/workflows/copilot-maintenance.yml/runs?")) return [{ total_count: fixture.runs.length, workflow_runs: fixture.runs }];
    if (endpoint === `repos/github/gh-aw/actions/runs/${run.id}/artifacts?per_page=100`) return { total_count: fixture.artifacts.length, artifacts: fixture.artifacts };
    if (endpoint === `repos/github/gh-aw/compare/${run.head_sha}...main?per_page=1`) return { status: "ahead" };
    throw new Error(`Unexpected API request: ${endpoint}`);
  };
  fixture.download = () => JSON.stringify(fixture.state);
  fixture.load = () => loadPriorObservations({ repository: "github/gh-aw", defaultBranch: "main", now, api: fixture.api, download: fixture.download });
  return fixture;
}

test("unchanged tips become eligible only after a continuous fifteen-day observation period", () => {
  const start = now - 15 * DAY;
  let state = null;
  for (const days of [0, 3, 6, 9, 12]) {
    const result = observe([candidate], state, start + days * DAY);
    assert.deepEqual(result.ready, []);
    state = { observedAt: start + days * DAY, branches: result.branches };
  }
  assert.deepEqual(observe([candidate], state, now - 1).ready, []);
  const result = observe([candidate], state, now);
  assert.equal(result.ready[0].name, candidate.name);
  assert.equal(result.ready[0].since, start);
});

test("operator observation periods honor their threshold and zero allows an initial observation", () => {
  const state = prior(now - 3 * DAY);
  assert.equal(observe([candidate], state, now - 1, 3).ready.length, 0);
  assert.equal(observe([candidate], state, now, 3).ready.length, 1);
  assert.equal(observe([candidate], null, now, 3).ready.length, 0);
  const initial = observe([candidate], null, now, 0);
  assert.equal(initial.ready[0].name, candidate.name);
  assert.equal(initial.branches.get(candidate.name).firstObservedAt, now);
  const changed = { ...candidate, sha: "c".repeat(40) };
  assert.equal(observe([changed], state, now, 0).ready[0].sha, changed.sha);
  for (const days of [-1, 1.5, NaN, Number.MAX_SAFE_INTEGER]) assert.throws(() => observe([candidate], null, now, days), /nonnegative integer/);
});

test("tip changes, PR transitions, missing observations and disappeared branches reset the timer", () => {
  const state = prior(now - 20 * DAY);
  for (const changed of [
    { ...candidate, sha: "c".repeat(40) },
    { ...candidate, fingerprint: "d".repeat(64) },
    { ...candidate, notBefore: now - 2 * DAY },
  ]) {
    const result = observe([changed], state, now);
    assert.deepEqual(result.ready, []);
    assert.equal(result.branches.get(candidate.name).firstObservedAt, now);
  }
  assert.equal(observe([], state, now).branches.size, 0);
  assert.throws(() => observe([candidate], prior(now - 20 * DAY, now - MAX_OBSERVATION_GAP - 1), now), /observation interval/);
  assert.throws(() => observe([candidate], prior(now - 20 * DAY, now + 1), now), /observation interval/);
});

test("trusted completed workflow artifacts restore validated observations", () => {
  const fixture = artifactFixture();
  const state = fixture.load();
  assert.equal(state.observedAt, fixture.state.observedAt);
  assert.deepEqual(state.branches.get(candidate.name), fixture.state.branches[0]);
  assert.equal(observe([candidate], state, now).ready.length, 1);
});

test("missing, expired, old or rerun snapshots start a new baseline", () => {
  const missing = artifactFixture();
  missing.artifacts = [];
  assert.equal(missing.load(), null);
  const expired = artifactFixture();
  expired.artifact.expired = true;
  assert.equal(expired.load(), null);
  const old = artifactFixture();
  old.run.run_started_at = new Date(now - MAX_OBSERVATION_GAP - 1).toISOString();
  assert.equal(old.load(), null);
  const staleState = artifactFixture();
  staleState.run.run_started_at = new Date(now - MAX_OBSERVATION_GAP).toISOString();
  staleState.state.observedAt = now - MAX_OBSERVATION_GAP - 1;
  assert.equal(staleState.load(), null);
  const rerun = artifactFixture();
  rerun.run.run_attempt = 2;
  assert.equal(rerun.load(), null);
  const absent = artifactFixture();
  absent.runs = [];
  assert.equal(absent.load(), null);
});

test("a later completed run without a snapshot cannot fall back to older observations", () => {
  const fixture = artifactFixture();
  const latest = { ...fixture.run, id: 124, run_started_at: new Date(now - 60000).toISOString(), conclusion: "failure" };
  fixture.runs.push(latest);
  fixture.api = args => {
    if (args.at(-1).includes("/workflows/copilot-maintenance.yml/runs?")) return [{ total_count: 2, workflow_runs: fixture.runs }];
    assert.equal(args.at(-1), "repos/github/gh-aw/actions/runs/124/artifacts?per_page=100");
    return { total_count: 0, artifacts: [] };
  };
  fixture.download = () => {
    throw new Error("An older artifact must not be downloaded");
  };
  assert.equal(fixture.load(), null);
});

test("incomplete inventories and mismatched artifact origins fail closed", () => {
  const incomplete = artifactFixture();
  incomplete.api = () => [{ total_count: 2, workflow_runs: [incomplete.run] }];
  assert.throws(() => incomplete.load(), /inventory is incomplete/);
  const wrongRun = artifactFixture();
  wrongRun.run.path = ".github/workflows/other.yml";
  assert.throws(() => wrongRun.load(), /run identity/);
  const fork = artifactFixture();
  fork.run.head_repository.id++;
  assert.throws(() => fork.load(), /run identity/);
  const wrongSha = artifactFixture();
  wrongSha.artifact.workflow_run.head_sha = "d".repeat(40);
  assert.throws(() => wrongSha.load(), /provenance/);
  const wrongRepository = artifactFixture();
  wrongRepository.artifact.workflow_run.repository_id = 999;
  wrongRepository.artifact.workflow_run.head_repository_id = 999;
  assert.throws(() => wrongRepository.load(), /provenance/);
  const unrelated = artifactFixture();
  const baseApi = unrelated.api;
  unrelated.api = args => (args.at(-1).includes("/compare/") ? { status: "diverged" } : baseApi(args));
  assert.throws(() => unrelated.load(), /default-branch history/);
});

test("corrupt, duplicate, future or wrong-run state is never accepted", () => {
  const fixture = artifactFixture();
  const parse = state => parseState(JSON.stringify(state), { repository: "github/gh-aw", defaultBranch: "main", run: fixture.run, artifact: fixture.artifact, now });
  assert.throws(() => parse({ ...fixture.state, runId: "999" }), /metadata/);
  assert.throws(() => parse({ ...fixture.state, observedAt: now + 1 }), /metadata/);
  assert.throws(() => parse({ ...fixture.state, branches: [fixture.state.branches[0], fixture.state.branches[0]] }), /entry/);
  assert.throws(() => parse({ ...fixture.state, branches: [{ ...fixture.state.branches[0], firstObservedAt: now }] }), /entry/);
  assert.throws(() => parse({ ...fixture.state, branches: [{ ...fixture.state.branches[0], fingerprint: "invalid" }] }), /entry/);
  fixture.artifact.created_at = new Date(now + 6 * 60 * 1000).toISOString();
  assert.throws(() => parse(fixture.state), /metadata/);
});

test("snapshots are written atomically with the workflow output marker", t => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-observations-"));
  t.after(() => fs.rmSync(directory, { recursive: true, force: true }));
  const file = path.join(directory, "state/observations.json");
  const output = path.join(directory, "output");
  const branches = prior(now - 16 * DAY).branches;
  writeObservations(file, { repository: "github/gh-aw", defaultBranch: "main", runId: "123", observedAt: now, branches }, output);
  const state = JSON.parse(fs.readFileSync(file, "utf8"));
  assert.equal(state.runId, "123");
  assert.equal(state.runAttempt, 1);
  assert.deepEqual(state.branches, [...branches.values()]);
  assert.equal(fs.readFileSync(output, "utf8"), "observations_written=true\n");
  assert.deepEqual(fs.readdirSync(path.dirname(file)), ["observations.json"]);
});
