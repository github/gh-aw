// @ts-check
"use strict";

const fs = require("node:fs");
const { createHash } = require("node:crypto");
const { ERR_VALIDATION } = require("./error_codes.cjs");
const { normalizeHarnessRetryRecord, normalizeHarnessAttemptEvent, normalizeHarnessDecisionData, MAX_HARNESS_ATTEMPTS } = require("./harness_retry_record.cjs");
const { normalizeUnifiedSessionEvent } = require("./unified_session_payload.cjs");
const { sanitizeGithubEventInfo } = require("./github_event_info.cjs");
const { isCollectorSessionCheckpoint, isLegacyAgyCheckpoint } = require("./session_checkpoint.cjs");
const { canonicalSessionJSON } = require("./canonical_session_json.cjs");

const COMPACT_UNIFIED_SESSION_VERSION = 1;
const MAX_COMPACT_SESSION_BYTES = 16 * 1024;
const MAX_COMPACT_SESSION_EVENTS = 128;
const MAX_COMPACT_STRING_BYTES = 256;
const MAX_SOURCE_LINE_BYTES = 16 * 1024;
const MAX_SOURCE_SCAN_BYTES = 64 * 1024 * 1024;

/** @type {Record<string, readonly string[]>} */
const EVENT_FIELDS = {
  "runtime.container": ["component", "imageId", "runId", "runAttempt"],
  "durable.restore": ["engine", "storage", "runId", "runAttempt", "status", "parentRunId", "artifactId"],
  "durable.session": ["engine", "storage", "runId", "runAttempt", "status", "parentRunId", "sessionId"],
  "session.format": ["version"],
  "agy.checkpoint": [],
  "workflow.info": [
    "engineId",
    "agentVersion",
    "cliVersion",
    "awfVersion",
    "mcpgVersion",
    "model",
    "requestedModel",
    "triggerType",
    "dryRun",
    "workflowId",
    "workflowRef",
    "workflowSha",
    "callerWorkflowRef",
    "splitSignature",
    "splitFormatVersion",
    "splitCalleeVersion",
    "workflowCallId",
    "repository",
    "runId",
    "runAttempt",
    "ref",
    "sha",
  ],
  "session.result": ["sourceEngine", "numTurns", "durationMs", "totalCostUsd", "status", "sourceType", "sessionId", "agentId"],
  "usage.report": ["stepIndex", "provider", "model", "purpose", "status", "aic", "totalAic", "premiumRequests", "durationMs", "sessionId", "agentId"],
  "guardrail.admission": ["status", "maxAiCredits", "threatDetectionMaxAiCredits", "evalsMaxAiCredits"],
  "guardrail.daily_aic": ["status", "exceeded", "total", "estimated", "threshold"],
  "workflow.job_result": ["jobId", "result", "durationMs"],
  "memory.push": ["memoryId", "jobResult", "outcome", "status", "branch", "commit"],
  "execution.result": ["outcome", "conclusion", "exitCode", "durationMs", "startedAt", "finishedAt"],
  "safe_output.execution": ["type", "messageIndex", "status", "staged", "operation_outcome"],
  "harness.retry": ["attempts", "exitCode"],
  "harness.attempt": [],
  "harness.decision": ["proposedAttempt", "outcome", "latencyMs", "avoidedInvocation", "error"],
  "engine.retry": ["sourceEngine", "sourceType", "sessionId", "agentId"],
  "grader.result": ["id", "status", "value", "score", "unit", "passed", "direction", "threshold", "enabled", "min", "max", "version"],
};
EVENT_FIELDS["firewall.token_usage"] = EVENT_FIELDS["usage.report"];
const USAGE_FIELDS = ["totalTokens", "inputTokens", "outputTokens", "reasoningOutputTokens", "cacheReadInputTokens", "cacheCreationInputTokens", "inputTokensIncludeCache"];
const GRADER_RUN_FIELDS = ["id", "attempt", "graderCount", "passed", "failed", "errors"];

/** @type {Record<string, number>} Lower numbers preserve more essential evidence. */
const SESSION_EVENT_PRIORITIES = {
  "durable.restore": 2,
  "durable.session": 2,
  "session.format": 0,
  "workflow.info": 1,
  "execution.result": 2,
  "safe_output.execution": 2,
  "session.result": 2,
  "workflow.job_result": 2,
  "guardrail.admission": 3,
  "guardrail.daily_aic": 3,
  "grader.result": 3,
  "harness.retry": 4,
  "harness.attempt": 4,
  "harness.decision": 4,
  "engine.retry": 4,
  "usage.report": 5,
  "firewall.token_usage": 5,
  "memory.push": 6,
};
const FAILURE_STATUSES = new Set(["failure", "failed", "fail", "error", "denied", "blocked", "quota_blocked", "exceeded", "structural_error", "transient_error", "timed_out", "cancelled", "interrupted"]);

/** @param {unknown} event @returns {number} */
function sessionEventPriority(event) {
  if (!isRecord(event) || typeof event.type !== "string") return 7;
  const priority = Object.hasOwn(SESSION_EVENT_PRIORITIES, event.type) ? SESSION_EVENT_PRIORITIES[event.type] : 7;
  const data = isRecord(event.data) ? event.data : {};
  const run = data.run;
  const failed =
    ["status", "result", "outcome", "conclusion", "jobResult"].some(key => typeof data[key] === "string" && FAILURE_STATUSES.has(data[key])) ||
    (typeof data.exitCode === "number" && data.exitCode !== 0) ||
    data.exceeded === true ||
    data.passed === false ||
    (isRecord(run) && ["failed", "errors"].some(key => typeof run[key] === "number" && run[key] > 0));
  return failed ? Math.min(priority, 2) : priority;
}

/**
 * Drop the latest least-essential record, preserving earlier evidence on ties.
 * @param {readonly unknown[]} events
 * @returns {number}
 */
function leastEssentialSessionEventIndex(events) {
  let index = -1;
  let priority = -1;
  for (let i = 0; i < events.length; i++) {
    const candidatePriority = sessionEventPriority(events[i]);
    if (candidatePriority >= priority) {
      priority = candidatePriority;
      index = i;
    }
  }
  return index;
}

/**
 * @typedef {{version: number, session: string, includedEvents: number, omittedEvents: number, oversizedLines: number, scanTruncated: boolean, truncated: boolean}} CompactUnifiedSession
 */

/** @param {unknown} value @returns {value is Record<string, unknown>} */
function isRecord(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/** @param {Record<string, unknown>} record @param {readonly string[]} fields */
function projectScalars(record, fields) {
  /** @type {Record<string, string | number | boolean>} */
  const projected = {};
  for (const field of fields) {
    if (!Object.hasOwn(record, field)) continue;
    const value = record[field];
    if (typeof value === "boolean" || (typeof value === "number" && Number.isFinite(value))) projected[field] = value;
    else if (typeof value === "string" && Buffer.byteLength(value) <= MAX_COMPACT_STRING_BYTES && Buffer.from(value).toString("utf8") === value) projected[field] = value;
  }
  return projected;
}

/** @param {unknown} event */
function projectEvent(event) {
  if (!isRecord(event) || typeof event.type !== "string" || !isRecord(event.data)) return undefined;
  const type = isLegacyAgyCheckpoint(event) ? "agy.checkpoint" : event.type;
  if (!Object.hasOwn(EVENT_FIELDS, type)) return undefined;
  /** @type {Record<string, unknown>} */
  const data = projectScalars(event.data, EVENT_FIELDS[type]);
  if (type === "workflow.info" && isRecord(event.data.githubEvent)) {
    const githubEvent = sanitizeGithubEventInfo(event.data.githubEvent);
    if (githubEvent) {
      const identity = projectScalars(githubEvent, ["name", "action"]);
      if (Object.keys(identity).length) data.githubEvent = identity;
    }
  }
  if (type === "runtime.container") {
    const normalized = normalizeUnifiedSessionEvent({ type, data: event.data }).data;
    if (!normalized.component || !normalized.imageId || !normalized.runId || !normalized.runAttempt) return undefined;
    Object.assign(data, projectScalars(normalized, EVENT_FIELDS[type]));
    for (const field of ["runId", "runAttempt"]) {
      if (!Object.hasOwn(normalized, field)) delete data[field];
    }
    data.evidenceIntegrity = normalized.evidenceIntegrity;
    if (Array.isArray(normalized.repoDigests)) data.repoDigests = normalized.repoDigests.filter(value => typeof value === "string" && Buffer.byteLength(value) <= MAX_COMPACT_STRING_BYTES);
  }
  if (type === "workflow.info" && isRecord(event.data.executionEnvironment)) {
    const environment = projectScalars(event.data.executionEnvironment, ["os", "architecture", "imageOS", "imageVersion"]);
    for (const field of Object.keys(environment)) {
      if (typeof environment[field] !== "string" || !environment[field]) delete environment[field];
    }
    if (Object.keys(environment).length) data.executionEnvironment = environment;
  }
  if (type === "harness.decision") {
    const decision = normalizeHarnessDecisionData(event.data);
    if (!decision) return undefined;
    Object.assign(data, decision);
  }
  if (type === "engine.retry") {
    const retry = event.data;
    if (typeof retry.attempt !== "number" || !Number.isSafeInteger(retry.attempt) || retry.attempt < 1) return undefined;
    data.attempt = retry.attempt;
    for (const field of ["maxRetries", "backoffMs"]) {
      const value = retry[field];
      if (typeof value === "number" && Number.isSafeInteger(value) && value >= 0) data[field] = value;
    }
  }
  if (type === "harness.retry" || type === "harness.attempt") {
    const retry = type === "harness.retry" ? normalizeHarnessRetryRecord(event.data) : normalizeHarnessAttemptEvent(event.data);
    if (!retry) return undefined;
    Object.assign(data, retry);
    if (type === "harness.retry") delete data.decisionResults;
  }
  if (["session.result", "usage.report", "firewall.token_usage"].includes(type) && isRecord(event.data.usage)) data.usage = projectScalars(event.data.usage, USAGE_FIELDS);
  if (type === "grader.result" && isRecord(event.data.run)) data.run = projectScalars(event.data.run, GRADER_RUN_FIELDS);
  /** @type {Record<string, unknown>} */
  const projected = { type, data, ...projectScalars(event, ["timestamp"]) };
  if (isRecord(event.provenance)) {
    const provenance = projectScalars(event.provenance, ["component", "phase", "path", "index"]);
    if (typeof event.provenance.timestampMs === "number" && Number.isFinite(event.provenance.timestampMs)) provenance.timestampMs = event.provenance.timestampMs;
    for (const field of ["attemptId", "startupAttemptId"]) {
      const id = event.provenance[field];
      if (typeof id !== "string") continue;
      const parts = id.split(":");
      if (
        /^(harness:[1-9][0-9]{0,2}|startup:[1-9][0-9]{0,2}(:harness:[1-9][0-9]{0,2})?)$/.test(id) &&
        Number(parts[1]) <= MAX_HARNESS_ATTEMPTS &&
        (parts.length === 2 || Number(parts[3]) <= MAX_HARNESS_ATTEMPTS) &&
        (field !== "startupAttemptId" || (parts.length === 2 && parts[0] === "startup"))
      )
        provenance[field] = id;
    }
    projected.provenance = provenance;
  }
  return projected;
}

/**
 * Deterministic, lossy metadata projection. It never mutates its source events.
 * @param {Iterable<unknown>} events
 * @returns {CompactUnifiedSession}
 */
function compactUnifiedSession(events) {
  /** @type {Array<{event: Record<string, unknown>, line: string, length: number}>} */
  const retained = [];
  let bytes = 0;
  let inspectedEvents = 0;
  let truncated = false;
  for (const event of events) {
    if (isCollectorSessionCheckpoint(event)) continue;
    inspectedEvents++;
    const projected = projectEvent(event);
    if (!projected) continue;
    const line = canonicalSessionJSON(projected) + "\n";
    const length = Buffer.byteLength(line);
    if (length > MAX_COMPACT_SESSION_BYTES) {
      truncated = true;
      continue;
    }
    // Simulate eviction so a candidate that cannot fit never costs lower-priority records already retained.
    const trial = [...retained, { event: projected, line, length }];
    let trialBytes = bytes + length;
    let evictedCandidate = false;
    while (trial.length > MAX_COMPACT_SESSION_EVENTS || trialBytes > MAX_COMPACT_SESSION_BYTES) {
      const index = leastEssentialSessionEventIndex(trial.map(candidate => candidate.event));
      if (index === trial.length - 1) evictedCandidate = true;
      trialBytes -= trial[index].length;
      trial.splice(index, 1);
      truncated = true;
      if (evictedCandidate) break;
    }
    if (evictedCandidate) continue;
    retained.splice(0, retained.length, ...trial);
    bytes = trialBytes;
  }
  const session = retained.map(candidate => candidate.line).join("");
  return { version: COMPACT_UNIFIED_SESSION_VERSION, session, includedEvents: retained.length, omittedEvents: inspectedEvents - retained.length, oversizedLines: 0, scanTruncated: false, truncated };
}

/**
 * Skip oversized records without retaining or decoding their unbounded content.
 * @param {number} fd
 * @param {number} size
 * @param {{oversizedLines: number}} stats
 */
function* readEvents(fd, size, stats) {
  const chunk = Buffer.alloc(64 * 1024);
  const line = Buffer.alloc(MAX_SOURCE_LINE_BYTES);
  let length = 0;
  let oversized = false;
  let read = 0;
  let lineStart = 0;
  /** @param {number} lineEnd @returns {unknown} */
  function decode(lineEnd) {
    if (oversized) {
      const recovered = recoverOversizedEvent(fd, line, lineStart, lineEnd);
      if (!isRecord(recovered) || recovered.type !== "grader.result") stats.oversizedLines++;
      return recovered;
    }
    try {
      const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(line.subarray(0, length));
      return text.trim() ? JSON.parse(text) : undefined;
    } catch {
      // Native parser diagnostics can include private source content.
      throw new Error(`${ERR_VALIDATION}: Invalid UTF-8 or JSON in compact unified session source.`);
    }
  }
  while (read < Math.min(size, MAX_SOURCE_SCAN_BYTES)) {
    const count = fs.readSync(fd, chunk, 0, Math.min(chunk.length, size - read, MAX_SOURCE_SCAN_BYTES - read), null);
    if (!count) throw new Error(`${ERR_VALIDATION}: Compact unified session source ended before its snapshot size.`);
    read += count;
    let start = 0;
    while (start < count) {
      const newline = chunk.indexOf(10, start);
      const end = newline < 0 || newline >= count ? count : newline;
      const part = end - start;
      if (!oversized) {
        const copied = Math.min(part, line.length - length);
        if (copied > 0) {
          chunk.copy(line, length, start, start + copied);
          length += copied;
        }
        if (copied < part) oversized = true;
      }
      if (end < count) {
        const lineEnd = read - count + end;
        if (length || oversized) yield decode(lineEnd);
        lineStart = lineEnd + 1;
        length = 0;
        oversized = false;
      }
      start = end + 1;
    }
  }
  // A scan-boundary fragment is not a complete source record.
  if (read === size && (length || oversized)) yield decode(size);
}

/**
 * Validate the collector footer without retaining the source snapshot. Hashing
 * uses positioned reads so the projection pass can keep its own bounded scan.
 * @param {number} fd
 * @param {number} size
 */
function verifyCheckpointSnapshot(fd, size) {
  const tailSize = Math.min(size, MAX_SOURCE_LINE_BYTES + 2);
  const tail = Buffer.alloc(tailSize);
  const tailRead = fs.readSync(fd, tail, 0, tailSize, size - tailSize);
  if (tailRead !== tailSize) throw new Error(`${ERR_VALIDATION}: Compact unified session source ended before its snapshot size.`);
  const lineEnd = tail.at(-1) === 10 ? tail.length - 1 : tail.length;
  const lineStart = tail.lastIndexOf(10, lineEnd - 1) + 1;
  const line = tail.subarray(lineStart, lineEnd);
  let footer;
  try {
    footer = JSON.parse(new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(line));
  } catch {
    if (line.includes(Buffer.from('"session.checkpoint"'))) throw new Error(`${ERR_VALIDATION}: Invalid session checkpoint.`);
    return;
  }
  if (!isRecord(footer) || footer.type !== "session.checkpoint") return;
  if (isLegacyAgyCheckpoint(footer)) return;
  if (tail.at(-1) !== 10 || line.length > MAX_SOURCE_LINE_BYTES) throw new Error(`${ERR_VALIDATION}: Invalid session checkpoint.`);
  const { data, provenance } = footer;
  if (
    Object.keys(footer).sort().join(",") !== "data,provenance,type" ||
    !isRecord(data) ||
    Object.keys(data).sort().join(",") !== "algorithm,digest,eventCount,version" ||
    data.algorithm !== "sha256" ||
    typeof data.digest !== "string" ||
    !/^[0-9a-f]{64}$/.test(data.digest) ||
    typeof data.eventCount !== "number" ||
    !Number.isSafeInteger(data.eventCount) ||
    data.eventCount < 0 ||
    !isRecord(provenance) ||
    Object.keys(provenance).sort().join(",") !== "component,index,path,phase" ||
    provenance.component !== "collector" ||
    provenance.phase !== "conclusion" ||
    provenance.path !== "usage/aw_session.jsonl" ||
    provenance.index !== data.eventCount ||
    (line.toString("utf8").match(/"(?:[^"\\]|\\.)*"\s*:/g) ?? []).length !== 11
  ) {
    throw new Error(`${ERR_VALIDATION}: Invalid session checkpoint.`);
  }
  if (data.version !== 1) throw new Error(`${ERR_VALIDATION}: Unsupported session checkpoint version.`);

  const prefixBytes = size - tailSize + lineStart;
  if (prefixBytes > 0 && tail[lineStart - 1] !== 10) throw new Error(`${ERR_VALIDATION}: Invalid session checkpoint.`);
  const hash = createHash("sha256");
  const chunk = Buffer.alloc(64 * 1024);
  let offset = 0;
  let eventCount = 0;
  while (offset < prefixBytes) {
    const count = fs.readSync(fd, chunk, 0, Math.min(chunk.length, prefixBytes - offset), offset);
    if (!count) throw new Error(`${ERR_VALIDATION}: Compact unified session source ended before its snapshot size.`);
    hash.update(chunk.subarray(0, count));
    for (let index = 0; index < count; index++) if (chunk[index] === 10) eventCount++;
    offset += count;
  }
  if (eventCount !== data.eventCount || hash.digest("hex") !== data.digest) {
    throw new Error(`${ERR_VALIDATION}: Session checkpoint integrity mismatch.`);
  }
}

/** @param {string} text @param {number} index */
function skipWhitespace(text, index) {
  while (index < text.length && /\s/.test(text[index])) index++;
  return index;
}

/** @param {string} text @param {number} index @returns {{value: string, end: number} | undefined} */
function readJSONStringToken(text, index) {
  if (text[index] !== '"') return undefined;
  for (let end = index + 1; end < text.length; end++) {
    if (text[end] === "\\") {
      end++;
      continue;
    }
    if (text[end] === '"') {
      try {
        return { value: JSON.parse(text.slice(index, end + 1)), end: end + 1 };
      } catch {
        return undefined;
      }
    }
  }
  return undefined;
}

/**
 * Recover bounded metadata around a large githubEvent object or grader results
 * array. In JCS records, the run fields and event type can follow that value.
 * @param {number} fd
 * @param {Buffer} line
 * @param {number} lineStart
 * @param {number} lineEnd
 * @returns {unknown}
 */
function recoverOversizedEvent(fd, line, lineStart, lineEnd) {
  const text = line.toString("utf8");
  let depth = 0;
  let dataDepth;
  let field;
  let fieldValueStart = -1;
  for (let index = 0; index < text.length;) {
    if (text[index] === '"') {
      const token = readJSONStringToken(text, index);
      if (!token) break;
      const colon = skipWhitespace(text, token.end);
      if (text[colon] === ":") {
        const valueStart = skipWhitespace(text, colon + 1);
        if (depth === 1 && token.value === "data" && text[valueStart] === "{") {
          dataDepth = depth + 1;
        } else if (depth === dataDepth && ((token.value === "githubEvent" && text[valueStart] === "{") || (token.value === "results" && text[valueStart] === "["))) {
          field = token.value;
          fieldValueStart = valueStart;
          break;
        }
      }
      index = token.end;
      continue;
    }
    if (text[index] === "{") depth++;
    else if (text[index] === "}") depth--;
    index++;
  }
  if (fieldValueStart < 0) return undefined;

  /** @type {Record<string, string>} */
  const identity = {};
  const objectStart = fieldValueStart;
  if (field === "githubEvent") {
    let index = objectStart + 1;
    while (index < text.length) {
      index = skipWhitespace(text, index);
      if (text[index] === "}" || text[index] === undefined) break;
      const key = readJSONStringToken(text, index);
      if (!key) break;
      index = skipWhitespace(text, key.end);
      if (text[index] !== ":") break;
      index = skipWhitespace(text, index + 1);
      const value = readJSONStringToken(text, index);
      if (value) {
        if ((key.value === "name" || key.value === "action") && value.value.length > 0) identity[key.value] = value.value;
        index = value.end;
      } else {
        let nested = 0;
        let inString = false;
        for (; index < text.length; index++) {
          const character = text[index];
          if (inString) {
            if (character === "\\") index++;
            else if (character === '"') inString = false;
          } else if (character === '"') inString = true;
          else if (character === "{" || character === "[") nested++;
          else if (character === "}" || character === "]") {
            if (nested === 0) break;
            nested--;
          } else if (character === "," && nested === 0) break;
        }
      }
      index = skipWhitespace(text, index);
      if (text[index] !== ",") break;
      index++;
    }
  }

  const prefix = text.slice(0, fieldValueStart);
  const prefixBytes = Buffer.byteLength(prefix);
  if (!line.subarray(0, prefixBytes).equals(Buffer.from(prefix))) return undefined;
  const scratch = line.subarray(prefixBytes);
  if (scratch.length === 0) return undefined;
  const end = skipOversizedJSONContainer(fd, scratch, lineStart + prefixBytes, lineEnd);
  if (end < 0) return undefined;
  const suffixBytes = lineEnd - end;
  const eventInfo = field === "results" ? "[]" : canonicalSessionJSON(projectScalars(identity, ["name", "action"]));
  if (suffixBytes + Buffer.byteLength(eventInfo) > scratch.length) return undefined;
  if (fs.readSync(fd, scratch, 0, suffixBytes, end) !== suffixBytes) throw new Error(`${ERR_VALIDATION}: Compact unified session source ended before its snapshot size.`);
  try {
    const suffix = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(scratch.subarray(0, suffixBytes));
    const recovered = JSON.parse(prefix + eventInfo + suffix);
    if (field === "githubEvent" && recovered?.type === "workflow.info") return recovered;
    if (field === "results" && recovered?.type === "grader.result" && isRecord(recovered.data?.run)) return recovered;
    return undefined;
  } catch {
    return undefined;
  }
}

/** @param {number} fd @param {Buffer} scratch @param {number} offset @param {number} limit */
function skipOversizedJSONContainer(fd, scratch, offset, limit) {
  let depth = 0;
  let inString = false;
  let escaped = false;
  while (offset < limit) {
    const count = fs.readSync(fd, scratch, 0, Math.min(scratch.length, limit - offset), offset);
    if (!count) throw new Error(`${ERR_VALIDATION}: Compact unified session source ended before its snapshot size.`);
    for (let index = 0; index < count; index++) {
      const byte = scratch[index];
      if (inString) {
        if (escaped) escaped = false;
        else if (byte === 92)
          escaped = true; // backslash
        else if (byte === 34) inString = false;
      } else if (byte === 34) inString = true;
      else if (byte === 123 || byte === 91)
        depth++; // { or [
      else if ((byte === 125 || byte === 93) && --depth === 0) return offset + index + 1; // } or ]
    }
    offset += count;
  }
  return -1;
}

/** @param {string} filePath @returns {CompactUnifiedSession} */
function readCompactUnifiedSession(filePath) {
  const fd = fs.openSync(filePath, fs.constants.O_RDONLY | fs.constants.O_NOFOLLOW | fs.constants.O_NONBLOCK);
  try {
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || !Number.isSafeInteger(stat.size) || stat.size === 0) throw new Error(`${ERR_VALIDATION}: Compact unified session requires a nonempty regular source file.`);
    verifyCheckpointSnapshot(fd, stat.size);
    const stats = { oversizedLines: 0 };
    const compact = compactUnifiedSession(readEvents(fd, stat.size, stats));
    const scanTruncated = stat.size > MAX_SOURCE_SCAN_BYTES;
    return { ...compact, ...stats, scanTruncated, truncated: compact.truncated || scanTruncated || stats.oversizedLines > 0 };
  } finally {
    fs.closeSync(fd);
  }
}

module.exports = {
  compactUnifiedSession,
  readCompactUnifiedSession,
  sessionEventPriority,
  leastEssentialSessionEventIndex,
  COMPACT_UNIFIED_SESSION_VERSION,
  MAX_COMPACT_SESSION_BYTES,
  MAX_COMPACT_SESSION_EVENTS,
  MAX_COMPACT_STRING_BYTES,
  MAX_SOURCE_LINE_BYTES,
  MAX_SOURCE_SCAN_BYTES,
};
