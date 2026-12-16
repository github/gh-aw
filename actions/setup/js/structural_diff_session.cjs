// @ts-check

const fs = require("node:fs");
const path = require("node:path");
const { isDeepStrictEqual } = require("node:util");
const { readBoundedRegularFile } = require("./validate_recovery_envelopes.cjs");
const { collectArtifactSecretValues, redactManifestValue } = require("./safe_output_manifest.cjs");
const { MAX_ARTIFACT_BYTES, MAX_FILES, MAX_EDITS_PER_FILE, MAX_PUBLISHED_EDITS, MAX_GROUPS, MAX_CROSS_RUN_ARTIFACT_BYTES, CROSS_RUN_FINGERPRINT_VERSION } = require("./structural_diff_limits.cjs");

/** @typedef {import("./types/agent_session").SessionEvent} SessionEvent */
/** @typedef {import("./types/unified_session").StructuralDiffCoverageData} StructuralDiffCoverageData */
/** @typedef {Extract<StructuralDiffCoverageData, { reason: string }>["reason"]} UnavailableReason */

const ARTIFACT_FILE = "structural-diffs.json";
const COMPONENT = "sdiff";
const OBSERVATION = "sdiff.observation";
const GROUP = "sdiff.group";
const COVERAGE = "sdiff.coverage";
const PATH_ID = /^p1:[a-f0-9]{64}(?![\s\S])/;
const FINGERPRINT = /^s1:[a-f0-9]{64}(?![\s\S])/;
const SHA256 = /^[a-f0-9]{64}(?![\s\S])/;
/** @type {readonly import("./types/unified_session").StructuralDiffOperation[]} */
const OPERATIONS = ["added", "deleted", "modified"];
/** @type {readonly import("./types/unified_session").StructuralDiffObservationData["mode"][]} */
const MODES = ["structural", "mixed", "textual", "unavailable"];
/** @type {readonly import("./types/unified_session").StructuralDiffFeature[]} */
const FEATURES = ["symbols", "semanticTokens", "selectionRanges", "references"];
/** @type {readonly StructuralDiffCoverageData["status"][]} */
const STATUSES = ["complete", "partial", "unavailable"];
/** @type {readonly UnavailableReason[]} */
const UNAVAILABLE_REASONS = ["download_unavailable", "missing_artifact", "invalid_artifact", "redacted"];
/** @type {Readonly<Extract<StructuralDiffCoverageData, { provenance: unknown }>["provenance"]>} */
const PROVENANCE = { source: "agent-worktree-snapshots", analysis: "isolated-lsp", attested: false };
/** @type {readonly (keyof import("./types/unified_session").StructuralDiffFeatureCounts)[]} */
const COVERAGE_KEYS = ["available", "partial", "unsupported", "missing"];
/** @type {readonly (keyof import("./types/unified_session").StructuralDiffSummary)[]} */
const SUMMARY_KEYS = ["inputFiles", "structuralFiles", "mixedFiles", "textualFiles", "unavailableFiles", "unchangedFiles", "skippedFiles", "groups", "omittedGroups"];

/** @param {unknown} value @returns {value is Record<string, unknown>} */
function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** @param {unknown} value @returns {value is number} */
function isCount(value) {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}

/** @param {RegExp} pattern @param {unknown} value @returns {value is string} */
function matches(pattern, value) {
  return typeof value === "string" && pattern.test(value);
}

/** @param {unknown} source @param {readonly string[]} keys @returns {source is Record<string, number>} */
function hasCounts(source, keys) {
  return isRecord(source) && keys.every(key => isCount(source[key]));
}

/** @param {unknown} source */
function projectFeatureCounts(source) {
  if (!hasCounts(source, COVERAGE_KEYS)) return undefined;
  const { available, partial, unsupported, missing } = source;
  return { available, partial, unsupported, missing };
}

/**
 * The analysis artifact keeps descriptive keys; only the session wire format is compact.
 * @param {unknown} source
 * @param {boolean} compact
 * @param {boolean} allowCrossRun
 * @returns {import("./types/unified_session").StructuralDiffObservationData | undefined}
 */
function projectObservation(source, compact, allowCrossRun) {
  if (!isRecord(source)) return undefined;
  const { pathId, mode, edits } = source;
  const change = source[compact ? "op" : "change"];
  const fingerprint = source[compact ? "fp" : "fingerprint"];
  const omittedEdits = source[compact ? "omitted" : "omittedEdits"];
  const projectedChange = OPERATIONS.find(operation => operation === change);
  const projectedMode = MODES.find(candidate => candidate === mode);
  if (
    !matches(PATH_ID, pathId) ||
    !projectedChange ||
    !projectedMode ||
    (fingerprint !== null && !matches(FINGERPRINT, fingerprint)) ||
    (fingerprint === null) !== (projectedMode === "unavailable") ||
    !Array.isArray(edits) ||
    edits.length > MAX_EDITS_PER_FILE ||
    !isCount(omittedEdits) ||
    (projectedMode === "unavailable" && (edits.length !== 0 || omittedEdits !== 0))
  )
    return undefined;

  const projectedEdits = [];
  for (const edit of edits) {
    if (!isRecord(edit)) return undefined;
    const operation = edit[compact ? "op" : "operation"];
    const fingerprint = edit[compact ? "fp" : "fingerprint"];
    const evidence = edit[compact ? "ev" : "evidence"];
    const projectedOperation = OPERATIONS.find(candidate => candidate === operation);
    if (!projectedOperation || !matches(FINGERPRINT, fingerprint) || !Array.isArray(evidence) || evidence.length > FEATURES.length || new Set(evidence).size !== evidence.length || !evidence.every(feature => FEATURES.includes(feature)))
      return undefined;
    const projectedEdit = { op: projectedOperation, fp: fingerprint, ev: [...evidence] };
    const crossRun = edit[compact ? "xfp" : "crossRunFingerprint"];
    if (crossRun !== undefined) {
      if (!allowCrossRun || projectedMode === "textual" || !evidence.length || !isRecord(crossRun) || crossRun.version !== CROSS_RUN_FINGERPRINT_VERSION || !matches(SHA256, crossRun.sha256)) return undefined;
      projectedEdits.push({ ...projectedEdit, xfp: { version: CROSS_RUN_FINGERPRINT_VERSION, sha256: crossRun.sha256 } });
    } else {
      projectedEdits.push(projectedEdit);
    }
  }
  return { pathId, op: projectedChange, mode: projectedMode, fp: fingerprint, edits: projectedEdits, omitted: omittedEdits };
}

/**
 * @param {unknown} source
 * @param {boolean} compact
 * @returns {import("./types/unified_session").StructuralDiffGroupData | undefined}
 */
function projectGroup(source, compact) {
  if (!isRecord(source)) return undefined;
  const { pathIds } = source;
  const fingerprint = source[compact ? "fp" : "fingerprint"];
  const operation = source[compact ? "op" : "operation"];
  const occurrences = source[compact ? "n" : "occurrences"];
  const projectedOperation = OPERATIONS.find(candidate => candidate === operation);
  if (
    !matches(FINGERPRINT, fingerprint) ||
    !projectedOperation ||
    !isCount(occurrences) ||
    occurrences < 2 ||
    occurrences > MAX_PUBLISHED_EDITS ||
    !Array.isArray(pathIds) ||
    pathIds.length < 2 ||
    pathIds.length > Math.min(MAX_FILES, occurrences) ||
    new Set(pathIds).size !== pathIds.length ||
    !pathIds.every(pathId => matches(PATH_ID, pathId))
  )
    return undefined;
  return { fp: fingerprint, op: projectedOperation, n: occurrences, pathIds: [...pathIds] };
}

/** @param {unknown} source @returns {StructuralDiffCoverageData | undefined} */
function projectCoverage(source) {
  if (!isRecord(source) || source.version !== 1) return undefined;
  const { provenance, coverage, capture, summary } = source;
  const status = STATUSES.find(candidate => candidate === source.status);
  if (!status) return undefined;
  const reason = UNAVAILABLE_REASONS.find(candidate => candidate === source.reason);
  if (status === "unavailable" && reason) return { version: 1, status, reason };
  if (!isRecord(provenance) || !Object.entries(PROVENANCE).every(([key, value]) => provenance[key] === value) || !isRecord(coverage)) return undefined;
  if (!hasCounts(summary, SUMMARY_KEYS)) return undefined;
  const { inputFiles, structuralFiles, mixedFiles, textualFiles, unavailableFiles, unchangedFiles, skippedFiles, groups, omittedGroups } = summary;
  const symbols = projectFeatureCounts(coverage.symbols);
  const semanticTokens = projectFeatureCounts(coverage.semanticTokens);
  const selectionRanges = projectFeatureCounts(coverage.selectionRanges);
  const references = projectFeatureCounts(coverage.references);
  if (!symbols || !semanticTokens || !selectionRanges || !references) return undefined;
  if (capture !== undefined && (!hasCounts(capture, ["skippedFiles"]) || capture.skippedFiles > 20000)) return undefined;
  const captureCounts = capture === undefined ? undefined : { skippedFiles: capture.skippedFiles };
  return {
    version: 1,
    status,
    provenance: { ...PROVENANCE },
    summary: { inputFiles, structuralFiles, mixedFiles, textualFiles, unavailableFiles, unchangedFiles, skippedFiles, groups, omittedGroups },
    coverage: { symbols, semanticTokens, selectionRanges, references },
    ...(captureCounts ? { capture: captureCounts } : {}),
  };
}

/** @param {string} type @param {unknown} data */
function projectStructuralDiffEvent(type, data) {
  switch (type) {
    case OBSERVATION:
      return projectObservation(data, true, true);
    case GROUP:
      return projectGroup(data, true);
    case COVERAGE:
      return projectCoverage(data);
    default:
      return undefined;
  }
}

/** @param {unknown} source @param {boolean} allowCrossRun @returns {SessionEvent[] | undefined} */
function projectArtifact(source, allowCrossRun) {
  const result = projectCoverage(source);
  if (!isRecord(source) || !result || !("summary" in result)) return undefined;
  const { summary } = result;
  const { observations, groups } = source;
  if (
    !Array.isArray(observations) ||
    observations.length > MAX_FILES ||
    !Array.isArray(groups) ||
    groups.length > MAX_GROUPS ||
    summary.groups !== groups.length ||
    summary.inputFiles !== observations.length + summary.unchangedFiles + summary.skippedFiles ||
    (result.status === "unavailable" && (observations.length !== 0 || groups.length !== 0))
  )
    return undefined;
  /** @type {SessionEvent[]} */
  const events = [{ type: COVERAGE, data: { ...result } }];
  const paths = new Set();
  const editsByFingerprint = new Map();
  const filesByMode = { structural: 0, mixed: 0, textual: 0, unavailable: 0 };
  let remainingEdits = MAX_PUBLISHED_EDITS;
  for (const observation of observations) {
    const data = projectObservation(observation, false, allowCrossRun);
    if (!data || paths.has(data.pathId) || data.edits.length > remainingEdits) return undefined;
    remainingEdits -= data.edits.length;
    paths.add(data.pathId);
    filesByMode[data.mode]++;
    events.push({ type: OBSERVATION, data: { ...data } });
    for (const edit of data.edits) {
      if (edit.ev.length === 0) continue;
      const key = `${edit.op}:${edit.fp}`;
      const occurrences = editsByFingerprint.get(key) ?? { count: 0, paths: new Set() };
      occurrences.count++;
      occurrences.paths.add(data.pathId);
      editsByFingerprint.set(key, occurrences);
    }
  }
  if (!MODES.every(mode => filesByMode[mode] === summary[`${mode}Files`])) return undefined;
  for (const group of groups) {
    const data = projectGroup(group, false);
    if (!data) return undefined;
    const key = `${data.op}:${data.fp}`;
    const edits = editsByFingerprint.get(key);
    if (!edits || edits.count !== data.n || edits.paths.size !== data.pathIds.length || !data.pathIds.every(pathId => edits.paths.has(pathId))) return undefined;
    editsByFingerprint.delete(key);
    events.push({ type: GROUP, data: { ...data } });
  }
  return events;
}

/**
 * The directory is allocated by conclusion, not supplied by the downloaded artifact.
 * @param {string | undefined} directory
 * @param {string[]} maskedValues
 * @param {(reason: string) => void} warn
 * @param {boolean} [allowCrossRun]
 * @returns {SessionEvent[]}
 */
function collectStructuralDiffEvents(directory, maskedValues, warn, allowCrossRun = false) {
  /** @param {UnavailableReason} reason @returns {SessionEvent[]} */
  const unavailable = reason => {
    warn(reason);
    return [{ type: COVERAGE, data: { version: 1, status: "unavailable", reason } }];
  };
  if (!directory) return unavailable("download_unavailable");
  const file = path.join(directory, ARTIFACT_FILE);
  let events;
  try {
    if (!fs.lstatSync(directory).isDirectory()) return unavailable("invalid_artifact");
    fs.lstatSync(file);
    const text = readBoundedRegularFile(file, allowCrossRun ? MAX_CROSS_RUN_ARTIFACT_BYTES : MAX_ARTIFACT_BYTES);
    if (text !== null) events = projectArtifact(JSON.parse(text), allowCrossRun);
  } catch (error) {
    return unavailable(error instanceof Error && "code" in error && error.code === "ENOENT" ? "missing_artifact" : "invalid_artifact");
  }
  if (!events) return unavailable("invalid_artifact");
  // A masked digest cannot serve as a correlation key or satisfy the typed schema.
  const redacted = redactManifestValue(events, collectArtifactSecretValues(), { maskedValues, maskKeys: false });
  return isDeepStrictEqual(redacted, events) ? events : unavailable("redacted");
}

/** @param {string} type */
function isStructuralDiffEventType(type) {
  return type.startsWith(`${COMPONENT}.`);
}

module.exports = { ARTIFACT_FILE, COMPONENT, collectStructuralDiffEvents, isStructuralDiffEventType, projectStructuralDiffEvent };
