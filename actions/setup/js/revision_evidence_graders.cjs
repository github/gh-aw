// @ts-check

const { sourceInventoryIssue } = require("./grader_session.cjs");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} SessionLookups */

const memoryPaths = new Set(["usage/aw_session.jsonl"]);
const publicationPaths = new Set(["safe-output-items.jsonl"]);

/** @param {unknown} value @returns {value is string} */
function isKnownCommit(value) {
  return typeof value === "string" && /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/i.test(value) && !/^0+$/.test(value);
}

function isBranch(value) {
  if (typeof value !== "string" || value.length > 1024 || value === "@" || value === "HEAD" || value.startsWith("-") || value.endsWith(".")) return false;
  if (/[\x00-\x20\x7f~^:?*[\\]/.test(value) || value.includes("..") || value.includes("@{")) return false;
  return value.split("/").every(part => part.length > 0 && !part.startsWith(".") && !part.endsWith(".lock"));
}

// Keep one observation per producer identity. Disagreement is sticky and order independent.
function observe(records, key, fingerprint, state) {
  const first = records.get(key);
  if (!first) records.set(key, { fingerprint, state });
  else if (first.fingerprint !== fingerprint) first.state = "conflicting";
}

// R8: HoMe (Xu et al., arXiv:2611.34624v1, section 3.2, p. 5), adapted to store
// checkpoint identity. A known remote commit is not provenance for individual memories.
/** @param {SessionLookups} lookups */
function memoryCoverage(lookups) {
  const memories = new Map();
  const issue = sourceInventoryIssue(lookups, "memory", "conclusion", memoryPaths, lookups.eventsOfSource("memory", "conclusion", memoryPaths));
  const counts = { savedMemories: 0, versionedMemories: 0, excludedMemories: 0, excludedSourceRecords: 0, malformedRecords: 0, conflictingMemories: 0, incompleteInventory: issue !== null };
  for (const { data, provenance } of lookups.eventsOfType("memory.push")) {
    if (provenance.component !== "memory" || provenance.phase !== "conclusion" || !memoryPaths.has(provenance.path)) {
      counts.excludedSourceRecords++;
      continue;
    }
    if (typeof data.memoryId !== "string" || !/^[A-Za-z0-9_-]+$/.test(data.memoryId)) {
      counts.malformedRecords++;
      continue;
    }
    const saved = data.status === "saved";
    const versioned = saved && isBranch(data.branch) && isKnownCommit(data.commit) && data.commit === data.commit.toLowerCase();
    const fingerprint = saved ? JSON.stringify([data.status, data.branch, data.commit]) : "not-saved";
    observe(memories, data.memoryId, fingerprint, !saved ? "excluded" : versioned ? "versioned" : "unversioned");
  }
  for (const { state } of memories.values()) {
    if (state === "conflicting") counts.conflictingMemories++;
    else if (state === "excluded") counts.excludedMemories++;
    else {
      counts.savedMemories++;
      if (state === "versioned") counts.versionedMemories++;
    }
  }
  if (issue !== null) return { value: null, diagnostics: counts, message: `Unavailable: ${issue}` };
  if (counts.malformedRecords || counts.conflictingMemories) return { value: null, diagnostics: counts, message: "Unavailable: malformed or conflicting memory push evidence." };
  if (!counts.savedMemories) return { value: null, diagnostics: counts, message: "Unavailable: no recorded saved repo-memory IDs." };
  return { value: counts.versionedMemories / counts.savedMemories, diagnostics: counts };
}

function publicationState(data) {
  if (data.status !== "success" || data.staged === true || data.operation_outcome === "indeterminate") return "excluded";
  if (!Object.hasOwn(data, "revisionStatus")) return "missing";
  if (data.revisionStatus === "confirmed" && isKnownCommit(data.headSha)) return "confirmed";
  if (data.revisionStatus === "unavailable" && !Object.hasOwn(data, "headSha")) return "unavailable";
  return "malformed";
}

// R11: Peter Seprus, harness.fail/#scaffolding-collapse, Claude Code plugin pin
// bypass; GHSA-pq7j-f95f-qfcv, Description para. 1. Analogy to confirmation only,
// not a security verdict or a general transaction/validation success metric.
/** @param {SessionLookups} lookups */
function publicationHeadRate(lookups) {
  const items = new Map();
  const issue = sourceInventoryIssue(lookups, "safe_output", "safe_outputs", publicationPaths, lookups.eventsOfSource("safe_output", "safe_outputs", publicationPaths));
  const counts = { confirmed: 0, unavailable: 0, missing: 0, excluded: 0, malformed: 0, conflicting: 0, excludedSourceRecords: 0, incompleteManifest: issue !== null };
  for (const { data, provenance } of lookups.eventsOfType("safe_output.result")) {
    if (data.type !== "create_pull_request" && data.type !== "push_to_pull_request_branch") continue;
    if (provenance.component !== "safe_output" || provenance.phase !== "safe_outputs" || !publicationPaths.has(provenance.path)) {
      counts.excludedSourceRecords++;
      continue;
    }
    if (!Number.isSafeInteger(provenance.index) || provenance.index < 0) {
      counts.malformed++;
      continue;
    }
    // The manifest does not supply a unique mutation ID. Its collector index
    // identifies an item, whereas distinct pushes can share a PR URL, number or head.
    const state = publicationState(data);
    const head = typeof data.headSha === "string" ? data.headSha.toLowerCase() : null;
    const commit = typeof data.commitSha === "string" ? data.commitSha.toLowerCase() : null;
    const fingerprint = JSON.stringify([data.type, state, head, commit, data.headRepo, data.repo, data.number, data.url, data.output_id, data.messageIndex]);
    observe(items, provenance.index, fingerprint, state);
  }
  for (const { state } of items.values()) counts[state]++;
  if (issue !== null) return { value: null, diagnostics: counts, message: `Unavailable: ${issue}` };
  if (counts.malformed || counts.conflicting) return { value: null, diagnostics: counts, message: "Unavailable: malformed or conflicting publication evidence." };
  const eligible = counts.confirmed + counts.unavailable;
  if (!eligible) return { value: null, diagnostics: counts, message: "Unavailable: no successful executed publication items with an explicit revision verdict." };
  return { value: counts.unavailable / eligible, diagnostics: counts };
}

/** @param {SessionLookups} lookups */
function analyzeRevisionEvidence(lookups) {
  return { "repo-memory-saved-version-coverage": memoryCoverage(lookups), "unconfirmed-publication-head-rate": publicationHeadRate(lookups) };
}

module.exports = { analyzeRevisionEvidence };
