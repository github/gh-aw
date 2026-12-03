const { inspect } = require("./threat_artifacts.cjs");
const { fingerprint, filename } = require("./stage_npm_metadata.cjs");

const tupleFields = new Set(["name", "version", "resolved", "integrity"]);
const safeVersionPattern = /^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$/;

function packageNameFromKey(key) {
  return /(?:^|\/)node_modules\/(@[^/]+\/[^/]+|[^/]+)$/.exec(key)?.[1];
}

function decodeJSONString(value) {
  try {
    const decoded = JSON.parse(value);
    return typeof decoded === "string" ? decoded : undefined;
  } catch {
    return undefined;
  }
}

function hunkCounts(line) {
  const match = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(?:.*)$/.exec(line);
  if (!match) return undefined;
  const oldCount = Number(match[2] ?? 1);
  const newCount = Number(match[4] ?? 1);
  if (!Number.isSafeInteger(oldCount) || !Number.isSafeInteger(newCount)) return undefined;
  return { oldRemaining: oldCount, newRemaining: newCount };
}

// Read only complete metadata tuples visible in a single unified-diff hunk.
// Never infer a package from a URL or join fields across hunks or files.
function compareDiff(diff, metadata, observations) {
  let patchHeader = false;
  let formatPatch = false;
  let formatPatchDiffs = false;
  let commitHeader = 0;
  let diffFile;
  let fileHeader = 0;
  let lock = false;
  let hunk;
  let entry;
  let hunkRows = [];

  function finishEntry() {
    const identity = entry?.fields.name ?? entry?.keyName;
    const version = entry?.fields.version;
    const resolved = entry?.fields.resolved;
    const integrity = entry?.fields.integrity;
    if (entry?.changed && !entry.invalid && identity && version !== undefined && resolved && integrity && metadata && Object.hasOwn(metadata, identity)) {
      const safeVersion = safeVersionPattern.test(version);
      const versions = safeVersion ? metadata[identity] : undefined;
      const published = versions && Object.hasOwn(versions, version);
      const expected = published ? versions[version] : undefined;
      const status = !safeVersion || !versions ? "unavailable" : !published ? "not-published" : expected === null ? "unsupported" : expected === fingerprint(resolved, integrity) ? "match" : "mismatch";
      hunkRows.push({
        package: identity,
        version: safeVersion ? version : "invalid",
        status,
      });
    }
    entry = undefined;
  }

  function finishHunk() {
    finishEntry();
    if (hunk && hunk.oldRemaining === 0 && hunk.newRemaining === 0) {
      observations.push(...hunkRows.slice(0, Math.max(0, 32 - observations.length)));
    }
    hunkRows = [];
    hunk = undefined;
  }

  function resetFile() {
    finishHunk();
    patchHeader = false;
    diffFile = undefined;
    fileHeader = 0;
    lock = false;
  }

  for (const line of diff.split(/\r?\n/)) {
    if (observations.length === 32) break;
    if (/^From [a-f0-9]{40,64} Mon Sep 17 00:00:00 2001$/.test(line)) {
      resetFile();
      formatPatch = true;
      formatPatchDiffs = false;
      commitHeader = 0;
      continue;
    }
    if (/^commit [a-f0-9]{40,64}(?: .*)?$/.test(line)) {
      resetFile();
      commitHeader = 1;
      formatPatch = false;
      continue;
    }
    if (formatPatch && !formatPatchDiffs) {
      if (line === "---") formatPatchDiffs = true;
      continue;
    }
    if (commitHeader === 1) {
      if (/^(?:Author|Date|Merge): /.test(line)) commitHeader = -1;
      else commitHeader = 2;
      continue;
    }
    if (commitHeader === 2) {
      if (line === "") commitHeader = 0;
      else commitHeader = -1;
      continue;
    }
    if (commitHeader === -1) {
      continue;
    }
    if (line.startsWith("diff --git ")) {
      resetFile();
      const match = /^diff --git a\/(.+) b\/(.+)$/.exec(line);
      if (match) {
        diffFile = { oldPath: match[1], newPath: match[2] };
        patchHeader = true;
        fileHeader = 1;
      }
      continue;
    }
    if (!hunk && patchHeader && fileHeader === 1 && line.startsWith("--- ")) {
      const oldPath = /^--- (?:a\/(.+)|\/dev\/null)$/.exec(line);
      if (!oldPath || (oldPath[1] !== undefined && oldPath[1] !== diffFile.oldPath)) {
        resetFile();
      } else {
        fileHeader = 2;
      }
      continue;
    }
    if (!hunk && patchHeader && fileHeader === 2 && line.startsWith("+++ ")) {
      const newPath = /^\+\+\+ (?:b\/(.+)|\/dev\/null)$/.exec(line);
      if (!newPath || (newPath[1] !== undefined && newPath[1] !== diffFile.newPath)) {
        resetFile();
      } else {
        lock = newPath[1] !== undefined && /(?:^|\/)package-lock\.json$/.test(newPath[1]);
        fileHeader = 3;
      }
      continue;
    }
    if (!hunk && patchHeader && fileHeader === 1 && !/^(?:index |new file mode |deleted file mode |old mode |new mode |similarity index |dissimilarity index |rename from |rename to )/.test(line)) {
      resetFile();
      continue;
    }
    if (!hunk && patchHeader && fileHeader === 2) {
      resetFile();
      continue;
    }
    if (line.startsWith("@@ ")) {
      finishHunk();
      if (patchHeader && fileHeader === 3 && lock) hunk = hunkCounts(line);
      continue;
    }
    if (!hunk && patchHeader && fileHeader === 3 && lock) {
      resetFile();
      continue;
    }
    if (!hunk) continue;

    if (line === "\\ No newline at end of file") continue;
    const operation = line[0];
    if (operation === " " || operation === "+") {
      hunk.oldRemaining -= operation === " " ? 1 : 0;
      hunk.newRemaining -= 1;
    } else if (operation === "-") {
      hunk.oldRemaining -= 1;
    } else {
      hunk.oldRemaining = -1;
      hunk.newRemaining = -1;
    }

    if (operation === " " || operation === "+") {
      const text = line.slice(1);
      if (/^ {0,4}\S/.test(text)) {
        finishEntry();
        const key = /^    ("(?:\\.|[^"\\])*"): \{$/.exec(text);
        if (key) {
          const decodedKey = decodeJSONString(key[1]);
          const keyName = decodedKey && packageNameFromKey(decodedKey);
          if (keyName) {
            entry = { keyName, changed: operation === "+", fields: Object.create(null), seen: new Set(), invalid: false };
          }
        }
      } else if (entry) {
        const field = /^      ("(?:\\.|[^"\\])*"):\s*(.*)$/.exec(text);
        if (field) {
          const fieldName = decodeJSONString(field[1]);
          if (fieldName && tupleFields.has(fieldName)) {
            if (entry.seen.has(fieldName)) {
              entry.invalid = true;
            } else {
              entry.seen.add(fieldName);
              let value;
              try {
                const rawValue = field[2].replace(/,\s*$/, "");
                value = JSON.parse(rawValue);
              } catch {
                entry.invalid = true;
              }
              if (typeof value !== "string" || value.length > 2048 || /[\u0000-\u001f\u007f]/.test(value)) {
                entry.invalid = true;
              } else {
                entry.fields[fieldName] = value;
                entry.changed ||= operation === "+";
              }
            }
          }
        }
      }
    }

    if (hunk.oldRemaining < 0 || hunk.newRemaining < 0) {
      hunk.oldRemaining = -1;
      hunk.newRemaining = -1;
      continue;
    }
    if (hunk.oldRemaining === 0 && hunk.newRemaining === 0) finishHunk();
  }
  finishHunk();
}

function npmEvidence(dir, patches) {
  const snapshot = inspect(dir, filename, { limit: 4 * 1024 * 1024 });
  if (snapshot.status !== "ok") return { status: "unavailable" };
  let metadata;
  try {
    metadata = JSON.parse(snapshot.content);
  } catch {
    return { status: "unavailable" };
  }
  if (!metadata || typeof metadata !== "object" || Array.isArray(metadata)) return { status: "unavailable" };
  const observations = [];
  const budget = { remaining: 1024 * 1024 };
  for (const file of patches.files.filter(name => name.endsWith(".patch")).slice(0, 8)) {
    const input = inspect(dir, file, { budget });
    if (input.status === "ok") compareDiff(input.content, metadata, observations);
  }
  for (const { diff } of patches.bundleDiffs) compareDiff(diff, metadata, observations);
  return { observations, scope: "Only listed tuples were checked. Match confirms registry metadata, not package safety. Mismatch and not-published need investigation. Unsupported and unavailable are not automatic threat verdicts." };
}

module.exports = { npmEvidence, compareDiff };
