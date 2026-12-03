// @ts-check

const { stableStringify, startupScope: sharedStartupScope } = require("./grader_session.cjs");
const { normalizeHarnessAttemptData, normalizeHarnessRetryRecord } = require("./harness_retry_record.cjs");

/** @typedef {import("./types/unified_session").HarnessRetryAttemptData} Attempt */
/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} SessionLookups */

const ids = ["retry-duration-overhead", "retry-recovery-rate", "repeated-failure-signature-count"];
const inScope = provenance => provenance.phase === "agent" && provenance.component === "harness";
const manifestPath = path => (path === "usage/agent/harness_retry.json" ? "agent/harness_retry.json" : path);

/** @param {Attempt} attempt */
function startupScope(attempt) {
  return sharedStartupScope(attempt.attemptId, attempt.startupAttemptId) ?? "";
}

/** Both accepted ID spellings refer to the same process within a manifest and startup scope. @param {Attempt} attempt */
function fingerprint(attempt) {
  return stableStringify({ ...attempt, attemptId: attempt.attempt, startupAttemptId: startupScope(attempt), failureClasses: [...new Set(attempt.failureClasses)].sort() });
}

function unavailable(message, diagnostics = {}) {
  return { value: null, diagnostics, message: `unavailable: ${message}` };
}

/**
 * Validate the producer's expected population before trusting the shared attempt index:
 * its canonical events can shadow a conflicting summary, and duplicate keys can overwrite.
 * @param {SessionLookups} lookups
 */
function readChains({ eventsOfType, trace }) {
  const expected = new Map();
  const manifests = new Map();
  const sources = new Map();
  const finishedWrappers = new Set();
  const key = (path, layer, attempt) => JSON.stringify([path, layer, startupScope(attempt), attempt.attempt]);
  for (const { data, provenance } of eventsOfType("harness.retry")) {
    if (!inScope(provenance)) continue;
    const path = manifestPath(provenance.path);
    const manifest = normalizeHarnessRetryRecord(data);
    if (typeof path !== "string" || !path.trim() || !manifest || manifest.exitCode === null) return { error: "missing or malformed harness manifest" };

    const { attemptResults: children, startupAttemptResults: parents = [] } = manifest;
    const scope = children.length ? startupScope(children[0]) : (parents.at(-1)?.attemptId ?? "");
    if (children.some(attempt => startupScope(attempt) !== scope)) return { error: "manifest mixes harness invocations" };
    const childKey = JSON.stringify([path, scope]);
    const shape = stableStringify([manifest.exitCode, children.map(fingerprint), parents.map(fingerprint)]);
    if (manifests.has(childKey) && manifests.get(childKey) !== shape) return { error: "conflicting harness manifests" };
    manifests.set(childKey, shape);
    const wrapper = parents.find(parent => parent.attemptId === scope);
    if (wrapper?.finishedAt != null && (wrapper.outcome === "success" || wrapper.outcome === "failure")) finishedWrappers.add(childKey);

    const source = sources.get(path) ?? { scopes: new Set(), parents: new Map() };
    sources.set(path, source);
    source.scopes.add(scope);
    for (const parent of parents) source.parents.set(parent.attemptId, parent);
    /** @type {Array<["harness" | "startup", Attempt[]]>} */
    const layers = [
      ["harness", children],
      ["startup", parents],
    ];
    for (const [layer, rows] of layers) {
      for (const row of rows) {
        if (!row.attemptId) return { error: "manifest lacks explicit attempt identity" };
        const id = key(path, layer, row);
        const signature = fingerprint(row);
        if (expected.has(id) && expected.get(id) !== signature) return { error: "conflicting manifest attempt records" };
        expected.set(id, signature);
      }
    }
  }

  const matchesManifest = (data, provenance) => {
    if (data.layer !== "harness" && data.layer !== "startup") return false;
    const row = normalizeHarnessAttemptData(data, data.layer);
    if (!row?.attemptId) return false;
    const scope = startupScope(row);
    if (provenance.startupAttemptId !== undefined && provenance.startupAttemptId !== scope) return false;
    if (provenance.attemptId !== undefined && provenance.attemptId !== row.attemptId) return false;
    return expected.get(key(manifestPath(provenance.path), data.layer, row)) === fingerprint(row);
  };
  for (const { data, provenance } of eventsOfType("harness.attempt")) {
    if (inScope(provenance) && !matchesManifest(data, provenance)) return { error: "attempt conflicts with or lacks its complete manifest" };
  }
  if (!manifests.size) return { error: "no main-agent harness manifest" };

  /** @type {Map<string, Attempt[]>} */
  const chains = new Map();
  const seen = new Set();
  for (const entry of trace.attempts) {
    if (!inScope(entry.provenance)) continue;
    const path = manifestPath(entry.provenance.path);
    const attempt = normalizeHarnessAttemptData(entry, entry.layer);
    if (!attempt?.attemptId) return { error: "malformed indexed attempt" };
    const id = key(path, entry.layer, attempt);
    if (expected.get(id) !== fingerprint(attempt)) return { error: "attempt index disagrees with manifest" };
    if (seen.has(id)) continue;
    seen.add(id);
    if (entry.layer !== "harness") continue;
    const scope = startupScope(attempt);
    const parent = sources.get(path)?.parents.get(scope);
    if (parent) {
      if (parent.failureClasses.includes("startup_error") || [attempt.startedAt, attempt.finishedAt].some(time => time != null && (time < parent.startedAt || (parent.finishedAt != null && time > parent.finishedAt)))) {
        return { error: "harness attempt contradicts its enclosing startup" };
      }
    }
    const chainKey = JSON.stringify([path, scope]);
    const chain = chains.get(chainKey) ?? [];
    chain.push(attempt);
    chains.set(chainKey, chain);
  }
  if (seen.size !== expected.size) return { error: "incomplete harness attempt projection" };

  for (const [path, { scopes, parents }] of sources) {
    if (parents.size || scopes.size > 1 || !scopes.has("")) {
      if (scopes.has("") || [...scopes].some(scope => parents.size && !parents.has(scope))) return { error: "missing enclosing startup identity" };
      // The runner replaces its inner list each time it starts. Only an explicit
      // pre-harness startup failure accounts for a missing earlier inner history.
      for (const parent of parents.values()) {
        if (!scopes.has(parent.attemptId) && !parent.failureClasses.includes("startup_error")) return { error: "unaccounted startup invocation" };
      }
      const observed = new Set([...scopes, ...parents.keys()]);
      let latest = 0;
      for (let i = 1; i <= observed.size; i++) {
        const scope = `startup:${i}`;
        if (!observed.has(scope)) return { error: "gapped startup history" };
        const rows = [...(chains.get(JSON.stringify([path, scope])) ?? [])];
        if (parents.has(scope)) rows.push(parents.get(scope));
        const times = rows.flatMap(row => [row.startedAt, row.finishedAt]).filter(time => time != null);
        if (times.some(time => time < latest)) return { error: "overlapping or reversed startup invocations" };
        latest = times.reduce((end, time) => Math.max(end, time), latest);
      }
      const startupError = validateSequence([...parents.values()]);
      if (startupError) return { error: startupError };
    }
  }
  return { chains, finishedWrappers };
}

/** The ordinal is causal within one producer chain; available clocks must agree with it. @param {Attempt[]} chain */
function validateSequence(chain) {
  chain.sort((a, b) => a.attempt - b.attempt);
  let latest = 0;
  for (const [index, attempt] of chain.entries()) {
    const { outcome, exitCode, startedAt, finishedAt } = attempt;
    if (attempt.attempt !== index + 1 || (index > 0 && chain[index - 1].outcome !== "failure")) return "gapped or noncausal process sequence";
    if (!outcome || outcome === "running") return "incomplete process outcome";
    if ((exitCode === null) !== (outcome === "interrupted") || (outcome === "failure" && exitCode === 0) || (outcome === "success" && (exitCode !== 0 || attempt.failureClasses.length))) return "conflicting process outcome";
    if (finishedAt === null || (startedAt !== undefined && startedAt < latest) || (finishedAt !== undefined && finishedAt < latest)) return "conflicting process timestamps";
    latest = finishedAt ?? startedAt ?? latest;
  }
  return undefined;
}

/**
 * One-session process diagnostics, not task success, attribution of root cause, or a cross-run estimator.
 * @param {SessionLookups} lookups
 */
function analyzeRetryEvidence(lookups) {
  const { chains, finishedWrappers, error } = readChains(lookups);
  const missing = reason => Object.fromEntries(ids.map(id => [id, unavailable(reason)]));
  if (!chains?.size) return missing(error ?? "no reached harness process");
  let retryMs = 0;
  let retries = 0;
  let recovered = 0;
  let retriedChains = 0;
  let repeats = 0;
  let failures = 0;
  let untimed = 0;
  let unsigned = 0;
  let censored = 0;
  let censoredRetries = 0;
  for (const [key, chain] of chains) {
    const sequenceError = validateSequence(chain);
    if (sequenceError) return missing(sequenceError);
    const outcome = chain.at(-1)?.outcome;
    // Both the attempt exit and the summary exit are written before backoff. Only a
    // terminal enclosing wrapper in this same snapshot seals a failure-ending list.
    if (outcome === "failure" && !finishedWrappers.has(key)) return missing("failure-ending harness manifest lacks a completed enclosing wrapper");
    const signatures = new Set();
    for (const attempt of chain) {
      if (attempt.attempt > 1) {
        retries++;
        if (attempt.startedAt === undefined || attempt.finishedAt == null) untimed++;
        else retryMs += attempt.finishedAt - attempt.startedAt;
      }
      if (attempt.outcome !== "failure") continue;
      failures++;
      if (!attempt.failureClasses.length) {
        unsigned++;
        continue;
      }
      const signature = JSON.stringify([attempt.exitCode, [...new Set(attempt.failureClasses)].sort()]);
      if (signatures.has(signature)) repeats++;
      signatures.add(signature);
    }
    if (outcome === "cancelled" || outcome === "interrupted") {
      censored++;
      if (chain.length > 1) censoredRetries++;
    } else if (chain.length > 1) {
      retriedChains++;
      if (outcome === "success") recovered++;
    }
  }
  const timing = { chains: chains.size, retries, untimed };
  const recovery = { recovered, eligible: retriedChains, censored: censoredRetries };
  const signatures = { chains: chains.size, failures, unsigned, censored };
  return {
    "retry-duration-overhead": untimed || !Number.isSafeInteger(retryMs) ? unavailable("incomplete or unrepresentable retry duration", timing) : { value: retryMs, diagnostics: timing },
    "retry-recovery-rate": censoredRetries
      ? unavailable("censored retry outcome", recovery)
      : retriedChains
        ? { value: recovered / retriedChains, diagnostics: recovery }
        : unavailable("no failed-first harness chain with a reached retry", recovery),
    "repeated-failure-signature-count": censored
      ? unavailable("censored process outcome", signatures)
      : unsigned
        ? unavailable("failed process lacks an allowlisted failure signature", signatures)
        : { value: repeats, diagnostics: signatures },
  };
}

module.exports = { analyzeRetryEvidence, startupScope };
