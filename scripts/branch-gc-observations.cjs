"use strict";

const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { execFileSync } = require("node:child_process");

const DAY = 24 * 60 * 60 * 1000;
const DEFAULT_OBSERVATION_DAYS = 15;
const MAX_OBSERVATION_GAP = 3 * DAY;
const ARTIFACT_NAME = "gh-aw-branch-gc-observations-v1";
const WORKFLOW_PATH = ".github/workflows/copilot-maintenance.yml";
const STATE_FILE = "observations.json";

function observationTempDirectory(env = process.env) {
  return env.RUNNER_TEMP || env.TMPDIR || os.tmpdir();
}

function readRegularFile(file, invalidMessage, maxBytes = Infinity) {
  if (fs.constants.O_NOFOLLOW === undefined) throw new Error("Safe file reads require O_NOFOLLOW");
  let fd;
  try {
    fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
  } catch (error) {
    if (error.code === "ELOOP") throw new Error(invalidMessage);
    throw error;
  }
  try {
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || stat.size > maxBytes) throw new Error(invalidMessage);
    return fs.readFileSync(fd, "utf8");
  } finally {
    fs.closeSync(fd);
  }
}

function downloadArtifact(runId, repository) {
  const temp = observationTempDirectory();
  const directory = fs.mkdtempSync(path.join(temp, "branch-gc-observations-"));
  try {
    execFileSync("gh", ["run", "download", String(runId), "--repo", repository, "--name", ARTIFACT_NAME, "--dir", directory], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
    });
    const files = fs.readdirSync(directory);
    if (files.length !== 1 || files[0] !== STATE_FILE) throw new Error("Observation artifact must contain exactly observations.json");
    return readRegularFile(path.join(directory, STATE_FILE), "Observation artifact has an invalid state file", 16 * 1024 * 1024);
  } finally {
    fs.rmSync(directory, { recursive: true, force: true });
  }
}

function parseState(content, { repository, defaultBranch, run, artifact, now }) {
  const state = JSON.parse(content);
  const runStartedAt = Date.parse(run.run_started_at);
  const artifactCreatedAt = Date.parse(artifact.created_at);
  if (
    state?.version !== 1 ||
    state.repository !== repository ||
    state.defaultBranch !== defaultBranch ||
    state.runId !== String(run.id) ||
    state.runAttempt !== 1 ||
    !Number.isSafeInteger(state.observedAt) ||
    state.observedAt < 0 ||
    state.observedAt > now ||
    !Number.isFinite(runStartedAt) ||
    !Number.isFinite(artifactCreatedAt) ||
    runStartedAt > now + 5 * 60 * 1000 ||
    artifactCreatedAt > now + 5 * 60 * 1000 ||
    artifactCreatedAt < runStartedAt - 5 * 60 * 1000 ||
    state.observedAt < runStartedAt - 5 * 60 * 1000 ||
    state.observedAt > artifactCreatedAt + 5 * 60 * 1000 ||
    !Array.isArray(state.branches)
  ) {
    throw new Error("Invalid branch observation artifact metadata");
  }
  const branches = new Map();
  for (const entry of state.branches) {
    if (
      !entry ||
      typeof entry.name !== "string" ||
      !entry.name ||
      entry.name.length > 1024 ||
      !/^[a-f0-9]{40,64}$/.test(entry.sha || "") ||
      !/^[a-f0-9]{64}$/.test(entry.fingerprint || "") ||
      !Number.isSafeInteger(entry.firstObservedAt) ||
      entry.firstObservedAt < 0 ||
      entry.firstObservedAt > state.observedAt ||
      branches.has(entry.name)
    ) {
      throw new Error("Invalid branch observation entry");
    }
    branches.set(entry.name, entry);
  }
  return { observedAt: state.observedAt, branches };
}

function loadPriorObservations({ repository, defaultBranch, now, api, download = downloadArtifact }) {
  const cutoff = new Date(now - 7 * DAY).toISOString().slice(0, 10);
  const query = `per_page=100&branch=${encodeURIComponent(defaultBranch)}&status=completed&created=${encodeURIComponent(`>=${cutoff}`)}`;
  const pages = api(["--paginate", "--slurp", `repos/${repository}/actions/workflows/copilot-maintenance.yml/runs?${query}`]);
  const total = Array.isArray(pages) ? pages[0]?.total_count : undefined;
  if (
    !Array.isArray(pages) ||
    pages.length === 0 ||
    !Number.isSafeInteger(total) ||
    pages.some(page => page.total_count !== total || !Array.isArray(page.workflow_runs)) ||
    pages.reduce((count, page) => count + page.workflow_runs.length, 0) !== total
  ) {
    throw new Error("Branch cleanup run inventory is incomplete");
  }
  const runs = pages.flatMap(page => page.workflow_runs);
  if (new Set(runs.map(run => run.id)).size !== runs.length) throw new Error("Branch cleanup run inventory contains duplicates");
  for (const run of runs) {
    if (
      !Number.isSafeInteger(run.id) ||
      run.path !== WORKFLOW_PATH ||
      run.head_branch !== defaultBranch ||
      run.repository?.full_name !== repository ||
      run.head_repository?.full_name !== repository ||
      !Number.isSafeInteger(run.repository?.id) ||
      run.repository.id !== run.head_repository?.id ||
      run.status !== "completed" ||
      !["schedule", "workflow_dispatch"].includes(run.event) ||
      !Number.isFinite(Date.parse(run.run_started_at)) ||
      Date.parse(run.run_started_at) > now + 5 * 60 * 1000
    ) {
      throw new Error("Invalid branch cleanup run identity");
    }
  }
  runs.sort((a, b) => Date.parse(b.run_started_at) - Date.parse(a.run_started_at) || b.id - a.id);
  const run = runs[0];
  if (!run || run.run_attempt !== 1 || now - Date.parse(run.run_started_at) > MAX_OBSERVATION_GAP) {
    console.log("No recent first-attempt cleanup run; starting a new inactivity period.");
    return null;
  }
  const response = api([`repos/${repository}/actions/runs/${run.id}/artifacts?per_page=100`]);
  if (!Number.isSafeInteger(response?.total_count) || !Array.isArray(response.artifacts) || response.total_count !== response.artifacts.length) {
    throw new Error("Branch observation artifact inventory is incomplete");
  }
  const matches = response.artifacts.filter(artifact => artifact.name === ARTIFACT_NAME && artifact.expired === false);
  if (matches.length === 0) {
    console.log("The latest cleanup run has no observation artifact; starting a new inactivity period.");
    return null;
  }
  if (matches.length !== 1) throw new Error("Multiple branch observation artifacts found for the latest cleanup run");
  const artifact = matches[0];
  if (
    artifact.workflow_run?.id !== run.id ||
    artifact.workflow_run.head_branch !== defaultBranch ||
    !Number.isSafeInteger(artifact.workflow_run.repository_id) ||
    artifact.workflow_run.repository_id !== run.repository.id ||
    artifact.workflow_run.repository_id !== artifact.workflow_run.head_repository_id ||
    artifact.workflow_run.head_sha !== run.head_sha ||
    !/^[a-f0-9]{40,64}$/.test(run.head_sha || "") ||
    !["success", "failure", "cancelled"].includes(run.conclusion)
  ) {
    throw new Error("Invalid branch observation artifact provenance");
  }
  const comparison = api([`repos/${repository}/compare/${run.head_sha}...${encodeURIComponent(defaultBranch)}?per_page=1`]);
  if (!["ahead", "identical"].includes(comparison?.status)) throw new Error("Branch observation run is not in the default-branch history");
  const previous = parseState(download(run.id, repository), { repository, defaultBranch, run, artifact, now });
  if (now - previous.observedAt > MAX_OBSERVATION_GAP) {
    console.log("The previous observation is too old; restarting the inactivity period.");
    return null;
  }
  return previous;
}

function observe(candidates, previous, now, observationDays = DEFAULT_OBSERVATION_DAYS) {
  if (!Number.isSafeInteger(observationDays) || observationDays < 0 || !Number.isSafeInteger(observationDays * DAY)) {
    throw new Error("Observation days must be a nonnegative integer representable in milliseconds");
  }
  if (previous && (previous.observedAt > now || now - previous.observedAt > MAX_OBSERVATION_GAP)) {
    throw new Error("Previous branch observations are outside the allowed observation interval");
  }
  const branches = new Map();
  const ready = [];
  for (const candidate of candidates) {
    if (candidate.reason === "merged") continue;
    const prior = previous?.branches.get(candidate.name);
    const unchanged = prior && prior.sha === candidate.sha && prior.fingerprint === candidate.fingerprint && prior.firstObservedAt >= (candidate.notBefore || 0);
    const entry = {
      name: candidate.name,
      sha: candidate.sha,
      fingerprint: candidate.fingerprint,
      firstObservedAt: unchanged ? prior.firstObservedAt : now,
    };
    branches.set(entry.name, entry);
    if (observationDays === 0 || (unchanged && now - entry.firstObservedAt >= observationDays * DAY)) {
      ready.push({ ...candidate, since: entry.firstObservedAt });
    }
  }
  return { branches, ready };
}

function writeObservations(file, { repository, defaultBranch, runId, observedAt, branches }, outputFile) {
  if (!file) throw new Error("BRANCH_GC_STATE_FILE is required");
  fs.mkdirSync(path.dirname(file), { recursive: true });
  const state = {
    version: 1,
    repository,
    defaultBranch,
    runId: String(runId || "local"),
    runAttempt: 1,
    observedAt,
    branches: [...branches.values()].sort((a, b) => a.name.localeCompare(b.name)),
  };
  const temporary = `${file}.${process.pid}.tmp`;
  try {
    fs.writeFileSync(temporary, `${JSON.stringify(state)}\n`, { flag: "wx", mode: 0o600 });
    fs.renameSync(temporary, file);
  } finally {
    if (fs.existsSync(temporary)) fs.unlinkSync(temporary);
  }
  if (outputFile) fs.appendFileSync(outputFile, "observations_written=true\n");
}

module.exports = { ARTIFACT_NAME, DAY, DEFAULT_OBSERVATION_DAYS, MAX_OBSERVATION_GAP, loadPriorObservations, observe, observationTempDirectory, parseState, readRegularFile, writeObservations };
