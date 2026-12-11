// Deterministic edit grouping is inspired by Deligiannis, Ghosh Peshawaria,
// Martinez Sanchez, and Hunt (2026), "Compose: Orchestrating Coding Agents for
// Large-Scale Multi-Repository Code Migrations," arXiv:2612.06202v1, section 4.1:
// https://arxiv.org/html/2612.06202v1#S4.SS1. This implementation uses standard LSP
// evidence and does not reproduce Compose's AST grouping or LLM clustering.
const { createHash, createHmac } = require("node:crypto");
const { MAX_FILES, MAX_FILE_BYTES, MAX_EDITS_PER_FILE, MAX_PUBLISHED_EDITS, MAX_GROUPS, CROSS_RUN_FINGERPRINT_VERSION } = require("./structural_diff_limits.cjs");

const VERSION = 1;
const MAX_ENTRIES = 4096;
const MAX_DEPTH = 32;
const FEATURES = /** @type {const} */ ["symbols", "semanticTokens", "selectionRanges", "references"];

/** @typedef {typeof FEATURES[number]} Feature */
/** @typedef {"added" | "deleted" | "modified"} Operation */
/** @typedef {"available" | "partial" | "unsupported" | "missing"} Coverage */
/** @typedef {{text: string | null, uri?: string, symbols?: unknown, semanticTokens?: unknown, selectionRanges?: unknown, references?: unknown, coverage?: Partial<Record<Feature, Coverage | "collected" | "error">>}} Snapshot */
/** @typedef {{path: string, languageId?: string, before: Snapshot | null, after: Snapshot | null}} Change */
/** @typedef {[number, number]} Span */
/** @typedef {{anchors: Map<string, number | null>, boundaries: number[], byKind: Map<number, Span[]>}} SymbolData */
/** @typedef {{ranges: Span[], status: Coverage, symbols?: SymbolData}} Evidence */
/** @typedef {{operation: Operation, fingerprint: string, evidence: Feature[], crossRunFingerprint?: import("./types/unified_session").StructuralDiffCrossRunFingerprint}} Edit */
/** @typedef {{pathId: string, change: Operation, mode: "structural" | "mixed" | "textual" | "unavailable", fingerprint: string | null, edits: Edit[], omittedEdits: number}} Observation */

const compare = (a, b) => (a < b ? -1 : a > b ? 1 : 0);
const uint = value => Number.isSafeInteger(value) && value >= 0;
const hash = key => (key ? createHmac("sha256", key) : createHash("sha256"));
const digest = (domain, value, key) =>
  hash(key)
    .update(JSON.stringify([VERSION, domain, value]))
    .digest("hex");
const fingerprint = (domain, value, key) => `s${VERSION}:${digest(domain, value, key)}`;

function lowerBound(length, test) {
  let lo = 0;
  let hi = length;
  while (lo < hi) {
    const mid = (lo + hi) >>> 1;
    if (test(mid)) hi = mid;
    else lo = mid + 1;
  }
  return lo;
}

function document(text) {
  if (typeof text !== "string" || Buffer.byteLength(text) > MAX_FILE_BYTES) return null;
  const starts = [0];
  const ends = [];
  for (const newline of text.matchAll(/\r\n|\r|\n/g)) {
    ends.push(newline.index);
    starts.push(newline.index + newline[0].length);
  }
  ends.push(text.length);
  return { text, starts, ends };
}

function offset(doc, position) {
  const { line, character } = position ?? {};
  if (!uint(line) || !uint(character) || line >= doc.starts.length || character > doc.ends[line] - doc.starts[line]) return -1;
  return doc.starts[line] + character;
}

/** @returns {Span | null} */
function span(doc, range) {
  const start = offset(doc, range?.start);
  const end = offset(doc, range?.end);
  return start >= 0 && end > start ? [start, end] : null;
}

/** @returns {Span | null} */
function selectionSpan(doc, range, allowTrailingNewline) {
  const start = offset(doc, range?.start);
  const end = offset(doc, range?.end);
  if (start < 0) return null;
  // tsserver includes the final newline in its outer smart-selection range,
  // but can place it one character past the end of the preceding line.
  const line = range?.end?.line;
  const normalizedEnd = allowTrailingNewline && end === -1 && line >= 0 && line === doc.starts.length - 2 && doc.starts[line + 1] === doc.text.length && range.end.character === doc.ends[line] - doc.starts[line] + 1 ? doc.text.length : end;
  return normalizedEnd >= start ? [start, normalizedEnd] : null;
}

/** @returns {{ranges: Span[], complete: boolean, symbols?: SymbolData}} */
function symbolEvidence(doc, items, uri) {
  /** @type {Span[]} */
  const ranges = [];
  /** @type {Map<string, number | null>} */
  const anchors = new Map();
  const boundaries = [];
  /** @type {Map<number, Span[]>} */
  const byKind = new Map();
  let complete = true;
  let visited = 0;
  const visit = (symbols, parent, depth) => {
    if (symbols.length > MAX_ENTRIES - visited || depth > MAX_DEPTH) return false;
    for (const symbol of symbols) {
      if (++visited > MAX_ENTRIES) return false;
      if (symbol?.location?.uri && uri !== undefined && symbol.location.uri !== uri) {
        complete = false;
        continue;
      }
      const range = span(doc, symbol?.range ?? symbol?.location?.range);
      const kind = symbol?.kind;
      const name = symbol?.name;
      /** @type {string | null} */
      let key = null;
      // File symbols cannot localize an edit.
      if (!range || !uint(kind) || kind < 1 || kind > 26) {
        complete = false;
      } else if (kind !== 1) {
        ranges.push(range);
        const kinds = byKind.get(kind) ?? [];
        kinds.push(range);
        byKind.set(kind, kinds);
        if (depth === 0 && symbol.containerName === undefined) boundaries.push(range[0]);
        const container = symbol.containerName;
        if (typeof name === "string" && name.length > 0 && name.length <= 1024 && (container === undefined || (typeof container === "string" && container.length <= 1024))) {
          key = digest("symbol-anchor", [parent, container ?? null, kind, name]);
          anchors.set(key, anchors.has(key) ? null : range[0]);
        }
      }
      if (Array.isArray(symbol?.children) && symbol.children.length && !visit(symbol.children, key ?? parent, depth + 1)) return false;
    }
    return true;
  };
  if (!visit(items, null, 0)) return { ranges: [], complete: false };
  return { ranges, symbols: { anchors, boundaries, byKind }, complete };
}

function tokenSpan(doc, line, start, length) {
  if (!uint(start) || !uint(length) || length === 0) return null;
  return span(doc, { start: { line, character: start }, end: { line, character: start + length } });
}

function tokenEvidence(doc, tokens) {
  const ranges = [];
  let complete = true;
  if (Array.isArray(tokens)) {
    for (const token of tokens) {
      const range = tokenSpan(doc, token?.line, token?.start, token?.length);
      if (range) ranges.push(range);
      else complete = false;
    }
  } else {
    const { data, legend } = tokens;
    if (data.length % 5 !== 0 || !Array.isArray(legend?.tokenTypes)) return { ranges: [], complete: false };
    let line = 0;
    let start = 0;
    for (let i = 0; i < data.length; i += 5) {
      const [deltaLine, deltaStart, length, type, modifiers] = data.slice(i, i + 5);
      if (!uint(deltaLine) || !uint(deltaStart)) return { ranges: [], complete: false };
      line += deltaLine;
      start = deltaLine > 0 ? deltaStart : start + deltaStart;
      const range = tokenSpan(doc, line, start, length);
      if (range && uint(type) && type < legend.tokenTypes.length && uint(modifiers)) ranges.push(range);
      else complete = false;
    }
  }
  return { ranges, complete };
}

function locationEvidence(doc, items, feature, uri, smartSelection) {
  const ranges = [];
  let complete = true;
  let visited = 0;
  for (const item of items) {
    if (feature === "references" && uri !== undefined && item?.uri !== undefined && item.uri !== uri) continue;
    let previous;
    let depth = 0;
    for (let entry = item; ; entry = entry.parent) {
      if (++visited > MAX_ENTRIES) return { ranges: [], complete: false };
      const range = feature === "selectionRanges" ? selectionSpan(doc, entry?.range, smartSelection && depth > 0 && !entry?.parent) : span(doc, entry?.range);
      if (!range || (previous && (range[0] > previous[0] || range[1] < previous[1]))) {
        complete = false;
        break;
      }
      if (feature === "references") {
        ranges.push(range);
        break;
      }
      if (range[0] < range[1] && (range[0] !== 0 || range[1] !== doc.text.length)) ranges.push(range);
      if (!entry.parent) break;
      if (++depth > MAX_DEPTH) {
        complete = false;
        break;
      }
      previous = range;
    }
  }
  return { ranges, complete };
}

/** @returns {Evidence} */
function readEvidence(doc, side, feature, smartSelection) {
  const declared = side?.coverage?.[feature];
  if (declared === "unsupported" || declared === "missing") return { status: declared, ranges: [] };
  const value = side?.[feature];
  const entries = feature === "semanticTokens" && !Array.isArray(value) ? value?.data : value;
  if (!Array.isArray(entries) || !doc) return { status: declared === "partial" ? "partial" : "missing", ranges: [] };
  if (entries.length > MAX_ENTRIES * (value === entries ? 1 : 5)) return { status: "partial", ranges: [] };
  const result = feature === "symbols" ? symbolEvidence(doc, entries, side.uri) : feature === "semanticTokens" ? tokenEvidence(doc, value) : locationEvidence(doc, entries, feature, side.uri, smartSelection);
  const status = declared === "error" ? (result.ranges.length ? "partial" : "missing") : declared === "partial" || !result.complete ? "partial" : "available";
  return { ...result, status };
}

function overlapIndex(ranges) {
  ranges.sort(([a], [b]) => a - b);
  let maxEnd = 0;
  const prefixEnd = ranges.map(([, end]) => (maxEnd = Math.max(maxEnd, end)));
  return (start, end) => ranges.length > 0 && start < end && prefixEnd[lowerBound(ranges.length, i => ranges[i][0] >= end) - 1] > start;
}

function snapshot(side, coverage, smartSelection) {
  if (side === null) return { doc: document(""), anchors: new Map(), boundaries: [], supports: [], kinds: [] };
  const doc = document(side?.text);
  let anchors = new Map();
  let boundaries = [];
  let kinds = [];
  const supports = FEATURES.map(feature => {
    const result = readEvidence(doc, side, feature, smartSelection);
    coverage[feature][result.status]++;
    if (result.symbols) {
      anchors = result.symbols.anchors;
      boundaries = result.symbols.boundaries;
      kinds = [...result.symbols.byKind].sort(([a], [b]) => a - b).map(([kind, ranges]) => [kind, overlapIndex(ranges)]);
    }
    return overlapIndex(result.ranges);
  });
  return { doc, anchors, boundaries, supports, kinds };
}

function monotonicPairs(pairs) {
  pairs.sort((a, b) => a[0] - b[0] || b[1] - a[1]);
  const tails = [];
  const predecessors = [];
  for (let i = 0; i < pairs.length; i++) {
    const slot = lowerBound(tails.length, j => pairs[tails[j]][1] >= pairs[i][1]);
    predecessors[i] = tails[slot - 1];
    tails[slot] = i;
  }
  const matched = [];
  for (let i = tails.at(-1); i !== undefined; i = predecessors[i]) matched.push(pairs[i]);
  return matched.reverse();
}

function symbolPairs(before, after, operation) {
  if (operation !== "modified") {
    const added = operation === "added";
    const side = added ? after : before;
    return [...new Set(side.boundaries)]
      .filter(start => start > 0 && start < side.doc.text.length)
      .sort((a, b) => a - b)
      .map(start => (added ? [0, start] : [start, 0]));
  }
  const pairs = [];
  for (const [key, a] of before.anchors) {
    const b = after.anchors.get(key);
    if (a !== null && b != null && (a > 0 || b > 0)) pairs.push([a, b]);
  }
  return monotonicPairs(pairs);
}

function uniqueLines(doc, start, end) {
  const lines = new Map();
  for (let line = lowerBound(doc.starts.length, i => doc.starts[i] >= start); line + 1 < doc.starts.length && doc.starts[line + 1] <= end; line++) {
    const from = doc.starts[line];
    const to = doc.starts[line + 1];
    const text = doc.text.slice(from, to);
    lines.set(text, lines.has(text) ? null : [from, to]);
  }
  return lines;
}

function linePairs(before, after, a, b, c, d) {
  const left = uniqueLines(before, a, b);
  const right = uniqueLines(after, c, d);
  const pairs = [];
  for (const [key, range] of left) {
    const other = right.get(key);
    if (range && other) pairs.push([range[0], other[0], range[1], other[1]]);
  }
  return monotonicPairs(pairs);
}

function trimEqual(before, after, a, b, c, d) {
  while (a < b && c < d && before.charCodeAt(a) === after.charCodeAt(c)) {
    a++;
    c++;
  }
  while (a < b && c < d && before.charCodeAt(b - 1) === after.charCodeAt(d - 1)) {
    b--;
    d--;
  }
  return [a, b, c, d];
}

function* changedSpans(before, after, operation) {
  let fromA = 0;
  let fromB = 0;
  const aText = before.doc.text;
  const bText = after.doc.text;
  for (const [endA, endB] of [...symbolPairs(before, after, operation), [aText.length, bText.length]]) {
    // Unique unchanged lines supplement symbol boundaries without parsing text or using an unbounded LCS.
    const [a, b, c, d] = trimEqual(aText, bText, fromA, endA, fromB, endB);
    let left = a;
    let right = c;
    const matches = a < b && c < d ? linePairs(before.doc, after.doc, a, b, c, d) : [];
    for (const [startA, startB, nextA, nextB] of [...matches, [b, d, b, d]]) {
      const hunk = trimEqual(aText, bText, left, startA, right, startB);
      if (hunk[0] !== hunk[1] || hunk[2] !== hunk[3]) yield hunk;
      left = nextA;
      right = nextB;
    }
    fromA = endA;
    fromB = endB;
  }
}

function editShape(before, after, a, b, c, d, evidence) {
  const kinds = (side, start, end) => side.kinds.filter(([, overlap]) => overlap(start, end)).map(([kind]) => kind);
  return evidence.includes("symbols") ? [kinds(before, a, b), kinds(after, c, d)] : evidence.length ? "localized" : "textual";
}

function observe(change, pathId, coverage, maxEdits, key, crossRunFingerprints) {
  const smartSelection = /^(?:typescript|javascript)(?:react)?$/.test(change.languageId ?? "");
  const before = snapshot(change.before, coverage, smartSelection);
  const after = snapshot(change.after, coverage, smartSelection);
  const operation = change.before === null ? "added" : change.after === null ? "deleted" : "modified";
  /** @type {Observation} */
  const observation = { pathId, change: operation, mode: "unavailable", fingerprint: null, edits: [], omittedEdits: 0 };
  if (!before.doc || !after.doc) return observation;
  if (operation === "modified" && before.doc.text === after.doc.text) return null;

  const fileHash = hash(key).update(JSON.stringify([VERSION, "file", operation]));
  let structural = 0;
  let textual = 0;
  for (const [a, b, c, d] of changedSpans(before, after, operation)) {
    const editOperation = a === b ? "added" : c === d ? "deleted" : "modified";
    const evidence = FEATURES.filter((_, i) => before.supports[i]?.(a, b) || after.supports[i]?.(c, d));
    if (evidence.length) structural++;
    else textual++;

    const canonicalEdit = [editOperation, editShape(before, after, a, b, c, d, evidence), before.doc.text.slice(a, b), after.doc.text.slice(c, d)];
    /** @type {Edit} */
    const edit = {
      operation: editOperation,
      fingerprint: fingerprint("edit", canonicalEdit, key),
      evidence,
    };
    // Keep the legacy file fingerprint independent of optional publication fields.
    fileHash.update(JSON.stringify(edit));
    if (observation.edits.length < maxEdits) {
      if (crossRunFingerprints && evidence.length && change.languageId) {
        const version = CROSS_RUN_FINGERPRINT_VERSION;
        const sha256 = createHash("sha256")
          .update(JSON.stringify([version, "structural-edit", change.languageId, canonicalEdit]))
          .digest("hex");
        edit.crossRunFingerprint = { version, sha256 };
      }
      observation.edits.push(edit);
    } else observation.omittedEdits++;
  }
  observation.mode = structural ? (textual ? "mixed" : "structural") : "textual";
  observation.fingerprint = `s${VERSION}:${fileHash.digest("hex")}`;
  return observation;
}

function repeatedEdits(observations) {
  const candidates = new Map();
  for (const { pathId, edits } of observations) {
    for (const edit of edits) {
      if (!edit.evidence.length) continue;
      if (!candidates.has(edit.fingerprint)) candidates.set(edit.fingerprint, { fingerprint: edit.fingerprint, operation: edit.operation, occurrences: 0, pathIds: [] });
      const group = candidates.get(edit.fingerprint);
      group.occurrences++;
      if (group.pathIds.at(-1) !== pathId) group.pathIds.push(pathId);
    }
  }
  return [...candidates.values()].filter(group => group.pathIds.length > 1).sort((a, b) => compare(a.fingerprint, b.fingerprint));
}

/**
 * Diff immutable UTF-16 LSP snapshots. A null side means absent, not unreadable.
 * Evidence localizes text changes; it is not an AST edit script. Groups match
 * exact changed fragments and structural context, not semantic equivalence.
 * References must already be scoped to the document when no side URI is given.
 * Coverage counts received evidence, not completeness of workspace resolution.
 *
 * @param {readonly Change[]} changes
 * @param {Buffer} [key] Secret run-local key for published identifiers.
 * @param {boolean} [crossRunFingerprints] Publish unkeyed fingerprints on retained structural edits.
 */
function diffStructuralSnapshots(changes, key, crossRunFingerprints = false) {
  if (!Array.isArray(changes)) throw new TypeError("Structural diff snapshots must be an array");
  const coverage = Object.fromEntries(FEATURES.map(feature => [feature, { available: 0, partial: 0, unsupported: 0, missing: 0 }]));
  const summary = {
    inputFiles: changes.length,
    structuralFiles: 0,
    mixedFiles: 0,
    textualFiles: 0,
    unavailableFiles: 0,
    unchangedFiles: 0,
    skippedFiles: 0,
    groups: 0,
    omittedGroups: 0,
  };
  const observations = [];
  if (changes.length > MAX_FILES) {
    summary.skippedFiles = changes.length;
    return { version: VERSION, observations, groups: [], summary, coverage };
  }

  const paths = new Map();
  for (const change of changes) {
    const path = change?.path;
    if (typeof path !== "string" || !path.length || path.length > 4096 || (change.before === null && change.after === null)) {
      summary.skippedFiles++;
    } else if (paths.has(path)) {
      if (paths.get(path)) summary.skippedFiles++;
      summary.skippedFiles++;
      paths.set(path, null);
    } else {
      paths.set(path, change);
    }
  }
  let remainingEdits = MAX_PUBLISHED_EDITS;
  // Choose retained detail in stable path order even when the input is reordered.
  for (const [path, change] of [...paths].sort(([a], [b]) => compare(a, b))) {
    if (!change) continue;
    const result = observe(change, `p${VERSION}:${digest("path", path, key)}`, coverage, Math.min(MAX_EDITS_PER_FILE, remainingEdits), key, crossRunFingerprints);
    if (result) {
      observations.push(result);
      summary[`${result.mode}Files`]++;
      remainingEdits -= result.edits.length;
    } else {
      summary.unchangedFiles++;
    }
  }
  observations.sort((a, b) => compare(a.pathId, b.pathId));
  const groups = repeatedEdits(observations);
  summary.groups = Math.min(groups.length, MAX_GROUPS);
  summary.omittedGroups = groups.length - summary.groups;
  return { version: VERSION, observations, groups: groups.slice(0, MAX_GROUPS), summary, coverage };
}

module.exports = { diffStructuralSnapshots };
