// @ts-check

const fs = require("fs");
const path = require("path");

const MAX_MANIFEST_BYTES = 1024 * 1024;
const ARTIFACT_PATTERN = /^parallel-experiment-(\d+)-(entry-\d+)-agent$/;
const EXPERIMENT_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/;
const VALID_STATES = new Set(["configured", "admitted", "executed", "completed", "failed", "skipped", "missing"]);

function isSafeVariant(value) {
  return typeof value === "string" && value.length > 0 && value.length <= 256 && !/[\u0000-\u001f\u007f]/.test(value) && !["__proto__", "constructor", "prototype"].includes(value);
}

function readJSONFile(root, relative) {
  const target = path.resolve(root, relative);
  if (!target.startsWith(path.resolve(root) + path.sep)) throw new Error("Invalid parallel artifact path");
  let current = path.parse(target).root;
  for (const part of target.slice(current.length).split(path.sep)) {
    current = path.join(current, part);
    if (fs.lstatSync(current).isSymbolicLink()) return null;
  }
  const info = fs.lstatSync(target);
  if (!info.isFile() || info.size > MAX_MANIFEST_BYTES) return null;
  return JSON.parse(fs.readFileSync(target, "utf8"));
}

function validManifest(artifactName, manifest, runID, runAttempt) {
  const match = ARTIFACT_PATTERN.exec(artifactName);
  if (!match || !manifest || manifest.version !== 1) return false;
  const identity = manifest.identity;
  const configured = manifest.configured;
  return (
    identity &&
    identity.run_id === runID &&
    identity.run_attempt === runAttempt &&
    identity.job === "parallel_experiments" &&
    identity.matrix_id === match[2] &&
    configured &&
    configured.id === match[2] &&
    typeof configured.experiment === "string" &&
    EXPERIMENT_NAME_PATTERN.test(configured.experiment) &&
    isSafeVariant(configured.variant)
  );
}

function summarizeEntry(configured, manifest) {
  const state = VALID_STATES.has(manifest?.state) ? manifest.state : configured.admitted ? "missing" : "skipped";
  return {
    id: configured.id,
    experiment: configured.experiment,
    variant: configured.variant,
    admitted: configured.admitted === true,
    executed: manifest?.executed === true,
    completed: manifest?.completed === true,
    failed: manifest?.failed === true,
    skipped: manifest?.skipped === true || (!manifest && configured.admitted !== true),
    state,
  };
}

function addCount(counts, entry) {
  if (!Object.hasOwn(counts, entry.experiment)) counts[entry.experiment] = Object.create(null);
  const variants = counts[entry.experiment];
  if (!Object.hasOwn(variants, entry.variant)) {
    variants[entry.variant] = Object.assign(Object.create(null), { configured: 0, admitted: 0, executed: 0, completed: 0, failed: 0, skipped: 0 });
  }
  const count = variants[entry.variant];
  count.configured++;
  for (const field of ["admitted", "executed", "completed", "failed", "skipped"]) {
    if (entry[field]) count[field]++;
  }
}

function collectParallelExperimentState(artifactRoot, runID, runAttempt) {
  const root = path.resolve(artifactRoot);
  const rootInfo = fs.lstatSync(root);
  if (!rootInfo.isDirectory() || rootInfo.isSymbolicLink()) throw new Error("Parallel artifact root must be a real directory");

  const manifests = new Map();
  let admission;
  for (const name of fs.readdirSync(root)) {
    const match = ARTIFACT_PATTERN.exec(name);
    if (!match) continue;
    if (match[1] !== runAttempt) continue;
    const info = fs.lstatSync(path.join(root, name));
    if (!info.isDirectory() || info.isSymbolicLink()) continue;
    let manifest;
    try {
      manifest = readJSONFile(path.join(root, name), "parallel.json");
    } catch {
      continue;
    }
    if (!validManifest(name, manifest, runID, runAttempt)) continue;
    manifests.set(manifest.identity.matrix_id, manifest);
    if (Array.isArray(manifest.admission?.entries) && manifest.admission.entries.length <= 16) {
      admission ??= manifest.admission.entries;
    }
  }

  if (manifests.size === 0 && !admission) return null;
  const configured = new Map();
  for (const entry of admission ?? []) {
    if (entry && typeof entry.id === "string" && typeof entry.experiment === "string" && typeof entry.variant === "string" && /^entry-\d+$/.test(entry.id) && EXPERIMENT_NAME_PATTERN.test(entry.experiment) && isSafeVariant(entry.variant)) {
      configured.set(entry.id, entry);
    }
  }
  for (const manifest of manifests.values()) {
    if (!configured.has(manifest.configured.id)) configured.set(manifest.configured.id, manifest.configured);
  }

  const entries = [...configured.values()].map(entry => summarizeEntry(entry, manifests.get(entry.id)));
  if (entries.length === 0) return null;
  const timestampCandidate = [...manifests.values()]
    .map(manifest => manifest.finalized_at || manifest.configured_at)
    .filter(value => typeof value === "string" && value.length <= 64 && Number.isFinite(Date.parse(value)))
    .sort()
    .at(-1);
  const timestamp = timestampCandidate || new Date().toISOString();
  const counts = Object.create(null);
  for (const entry of entries) addCount(counts, entry);

  return {
    version: 1,
    total_runs: 1,
    counts,
    runs: [{ run_id: runID, run_attempt: runAttempt, timestamp, entries }],
  };
}

function main({ env = process.env } = {}) {
  const artifactsDir = env.GH_AW_PARALLEL_ARTIFACTS_DIR;
  const stateDir = env.GH_AW_EXPERIMENT_STATE_DIR || "/tmp/gh-aw/experiments";
  const runID = env.GITHUB_RUN_ID;
  const runAttempt = env.GITHUB_RUN_ATTEMPT;
  if (!artifactsDir || !runID || !runAttempt) throw new Error("Parallel experiment state inputs are missing");

  const state = collectParallelExperimentState(artifactsDir, runID, runAttempt);
  if (!state) return null;
  fs.mkdirSync(stateDir, { recursive: true, mode: 0o700 });
  const stateDirInfo = fs.lstatSync(stateDir);
  if (!stateDirInfo.isDirectory() || stateDirInfo.isSymbolicLink()) throw new Error("Parallel experiment state directory must be real");
  const statePath = path.join(stateDir, "parallel.json");
  try {
    const stateFileInfo = fs.lstatSync(statePath);
    if (!stateFileInfo.isFile() || stateFileInfo.isSymbolicLink()) throw new Error("Parallel experiment state must not follow symlinks");
  } catch (error) {
    if (!(error && typeof error === "object" && Object.hasOwn(error, "code") && error["code"] === "ENOENT")) throw error;
  }
  fs.writeFileSync(statePath, JSON.stringify(state, null, 2) + "\n", { mode: 0o600 });
  return state;
}

if (require.main === module) {
  try {
    main();
  } catch {
    console.error("Parallel experiment state collection failed");
    process.exitCode = 1;
  }
}

module.exports = { collectParallelExperimentState, main };
