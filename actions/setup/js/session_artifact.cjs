// @ts-check

const fs = require("fs");
const path = require("path");
const { createHash } = require("node:crypto");
const { collectArtifactSecretValues, redactManifestValue } = require("./safe_output_manifest.cjs");
const { collectAddMaskedValues, redactMaskedValues } = require("./add_mask_redaction.cjs");
const { isLegacyAgyCheckpoint, migrateLegacyAgyCheckpointEvent } = require("./session_checkpoint.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { ERR_SYSTEM, ERR_VALIDATION } = require("./error_codes.cjs");
const { canonicalSessionJSON } = require("./canonical_session_json.cjs");
const { redactArtifactToolCalls } = require("./agent_session.cjs");
const { routingJudgeObservations } = require("./routing_judge_observations.cjs");

/** @param {string[]} files @param {unknown} originalError */
function removeFailedSessionArtifacts(files, originalError) {
  try {
    for (const file of files) if (fs.existsSync(file)) fs.unlinkSync(file);
  } catch (cleanupError) {
    throw new AggregateError([originalError, cleanupError], `${ERR_SYSTEM}: Failed to remove incomplete session artifact: ${getErrorMessage(cleanupError)}`);
  }
}

/**
 * Redact decoded string values before JSON serialization, including correlation IDs.
 * @param {import("./types/agent_session").AgentSession} events
 * @param {string[]} [maskedValues]
 * @param {{rejectStructuralRedaction?: boolean, secretValues?: string[], checkpoint?: boolean}} [options]
 * @returns {string}
 */
function serializeSessionArtifact(events, maskedValues = [], options = {}) {
  if (!Array.isArray(events)) throw new Error(`${ERR_VALIDATION}: Expected a session event array`);
  events = redactArtifactToolCalls(events.map(migrateLegacyAgyCheckpointEvent));
  if (options.checkpoint && events.some(event => event.type === "session.checkpoint")) throw new Error(`${ERR_VALIDATION}: Remove existing checkpoints before assembling a unified session`);
  const secretValues = options.secretValues ?? collectArtifactSecretValues();
  const redacted = redactManifestValue(events, secretValues, { maskedValues, maskKeys: !!options.rejectStructuralRedaction });
  if (!Array.isArray(redacted)) throw new Error(`${ERR_VALIDATION}: Expected a session event array`);
  const maskedSourceClocks = redacted.map((event, index) => {
    const sourceTimestamp = events[index]?.timestamp;
    return typeof sourceTimestamp === "string" && (redacted[index]?.timestamp !== sourceTimestamp || redactMaskedValues(sourceTimestamp, maskedValues) !== sourceTimestamp);
  });
  const serialized = redacted.map((event, index) => {
    const original = events[index];
    // Reproject after masking: raw events can have extra fields, and mask markers are not answers.
    if (original.type === "eval.result" && event?.data?.observations !== undefined) {
      event.data.observations = event.provenance?.component === "eval" && event.provenance?.phase === "evals" ? routingJudgeObservations(event.data.id, event.data.observations) : undefined;
    }
    if (original.type === "firewall.model_routing" || original.type === "firewall.token_usage") {
      const before = original.data?.modelFallback;
      const after = event?.data?.modelFallback;
      if (before && after && typeof before === "object" && typeof after === "object" && !Array.isArray(before) && !Array.isArray(after)) {
        // Mask markers need not be valid identifiers; keep the fallback signal without them.
        const redactedFields = new Map(Object.entries(after));
        event.data.modelFallback = Object.fromEntries(Object.entries(before).filter(([key, value]) => redactedFields.has(key) && redactedFields.get(key) === value));
      }
    }
    const serializableEvent = maskedSourceClocks[index] && event?.provenance && typeof event.provenance === "object" ? { ...event, provenance: { ...event.provenance, timestampMs: undefined } } : event;
    return canonicalSessionJSON(serializableEvent);
  });
  if (options.rejectStructuralRedaction) {
    try {
      events.forEach((event, index) => {
        const serializedEvent = JSON.parse(serialized[index]);
        // Compare the JSON shape so ordinary omission of undefined optional fields is ignored.
        // eslint-disable-next-line gh-aw-custom/prefer-structured-clone -- Structural validation must match JSON serialization semantics.
        const originalSerializedEvent = JSON.parse(JSON.stringify(event));
        assertSessionStructurePreserved(originalSerializedEvent, serializedEvent, maskedValues, event.type);
      });
    } catch (error) {
      throw new Error(`${ERR_VALIDATION}: Session redaction changed structural fields or serialization`, { cause: error });
    }
  }
  const content = serialized.join("\n") + (events.length ? "\n" : "");
  if (!options.checkpoint) return content;
  // Hash only final UTF-8 bytes, after redaction; never redact the checkpoint.
  const hash = createHash("sha256");
  for (const line of serialized) hash.update(line + "\n", "utf8");
  const checkpoint = {
    type: "session.checkpoint",
    data: { algorithm: "sha256", digest: hash.digest("hex"), eventCount: events.length, version: 1 },
    provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: events.length },
  };
  return content + canonicalSessionJSON(checkpoint) + "\n";
}

/**
 * Find root type members without recursively inspecting ordinary event payloads.
 * @param {string} json
 * @returns {string[]}
 */
function findRootJsonTypes(json) {
  let position = 0;
  const skipWhitespace = () => {
    while (/\s/.test(json[position] ?? "")) position++;
  };
  const scanString = () => {
    const start = position++;
    while (position < json.length) {
      if (json[position] === "\\") position += 2;
      else if (json[position++] === '"') break;
    }
    return json.slice(start, position);
  };
  const skipValue = () => {
    skipWhitespace();
    const start = position;
    if (json[position] === '"') {
      scanString();
    } else if (json[position] === "{" || json[position] === "[") {
      /** @type {string[]} */
      const closing = [json[position] === "{" ? "}" : "]"];
      position++;
      while (position < json.length && closing.length) {
        if (json[position] === '"') {
          scanString();
        } else if (json[position] === "{") {
          closing.push("}");
          position++;
        } else if (json[position] === "[") {
          closing.push("]");
          position++;
        } else if (json[position] === closing.at(-1)) {
          closing.pop();
          position++;
        } else {
          position++;
        }
      }
    } else {
      while (position < json.length && !/[\s,[\]{}]/.test(json[position])) position++;
    }
    return json.slice(start, position);
  };
  skipWhitespace();
  if (json[position++] !== "{") return [];
  /** @type {string[]} */
  const types = [];
  while (position < json.length) {
    skipWhitespace();
    if (json[position] === "}") break;
    const name = JSON.parse(scanString());
    skipWhitespace();
    position++;
    const value = skipValue();
    if (name === "type" && value.startsWith('"')) {
      const type = JSON.parse(value);
      if (typeof type === "string") types.push(type);
    }
    skipWhitespace();
    if (json[position++] === "}") break;
  }
  return types;
}

/**
 * Preserve JSON object member names and numeric tokens before JSON.parse erases
 * duplicate keys and rounds numbers.
 * @param {string} json
 */
function scanJsonMembers(json) {
  let position = 0;
  let hasDuplicateMember = false;
  let hasDuplicateType = false;
  const numberTokens = new Map();
  const skipWhitespace = () => {
    while (/\s/.test(json[position] ?? "")) position++;
  };
  const scanString = () => {
    const start = position++;
    while (position < json.length) {
      if (json[position] === "\\") position += 2;
      else if (json[position++] === '"') break;
    }
    return JSON.parse(json.slice(start, position));
  };
  /** @param {(string | number)[]} memberPath */
  const scanValue = memberPath => {
    skipWhitespace();
    const first = json[position];
    if (first === '"') {
      scanString();
      return;
    }
    if (first === "{") {
      position++;
      skipWhitespace();
      const names = new Set();
      if (json[position] === "}") {
        position++;
        return;
      }
      while (position < json.length) {
        skipWhitespace();
        const name = scanString();
        if (names.has(name)) {
          hasDuplicateMember = true;
          if (memberPath.length === 0 && name === "type") hasDuplicateType = true;
        }
        names.add(name);
        skipWhitespace();
        position++;
        scanValue([...memberPath, name]);
        skipWhitespace();
        if (json[position++] === "}") break;
      }
      return;
    }
    if (first === "[") {
      position++;
      skipWhitespace();
      if (json[position] === "]") {
        position++;
        return;
      }
      let index = 0;
      while (position < json.length) {
        scanValue([...memberPath, index++]);
        skipWhitespace();
        if (json[position++] === "]") break;
      }
      return;
    }
    if (first === "-" || (first >= "0" && first <= "9")) {
      const start = position;
      while (position < json.length && !/[\s,[\]{}]/.test(json[position])) position++;
      if (memberPath.length === 2 && memberPath[0] === "data" && ["eventCount", "version"].includes(String(memberPath[1]))) {
        numberTokens.set(memberPath.join("."), json.slice(start, position));
      } else if (memberPath.length === 2 && memberPath[0] === "provenance" && memberPath[1] === "index") {
        numberTokens.set(memberPath.join("."), json.slice(start, position));
      }
      return;
    }
    while (position < json.length && !/[\s,[\]{}]/.test(json[position])) position++;
  };
  scanValue([]);
  return { hasDuplicateMember, hasDuplicateType, numberTokens };
}

/**
 * Inspect original uncompressed bytes, not parsed/reserialized events.
 * @param {string | Buffer} content
 * @returns {{status: "absent"} | {status: "invalid", reason: string} | {status: "valid", checkpoint: {algorithm: "sha256", digest: string, eventCount: number, version: 1}}}
 */
function inspectSessionCheckpoint(content) {
  const bytes = typeof content === "string" ? Buffer.from(content, "utf8") : content;
  let start = 0;
  let count = 0;
  let checkpoint;
  let checkpointStart = 0;
  let checkpointEnd = 0;
  let checkpointMembers;
  let malformed = false;
  let invalidJson = false;
  /** @param {string} reason @returns {{status: "invalid", reason: string}} */
  const invalid = reason => ({ status: "invalid", reason });
  while (start < bytes.length) {
    const newline = bytes.indexOf(10, start);
    const end = newline === -1 ? bytes.length : newline + 1;
    const line = bytes.subarray(start, end);
    let event;
    let members;
    try {
      const json = line.toString("utf8");
      const isCheckpoint = findRootJsonTypes(json).includes("session.checkpoint");
      event = JSON.parse(json);
      if (isCheckpoint) members = scanJsonMembers(json);
    } catch {
      malformed = true;
      if (line.toString("utf8").trim()) invalidJson = true;
    }
    if (members && (!isLegacyAgyCheckpoint(event) || members.hasDuplicateType)) {
      if (checkpoint) return invalid("Multiple session checkpoints");
      checkpoint = event;
      checkpointStart = start;
      checkpointEnd = end;
      checkpointMembers = members;
    } else if (!checkpoint) {
      if (!event || typeof event.type !== "string" || !event.data || typeof event.data !== "object" || Array.isArray(event.data)) malformed = true;
      count++;
    }
    start = end;
  }
  if (!checkpoint) return invalidJson ? invalid("Malformed session JSONL") : { status: "absent" };
  if (checkpointEnd !== bytes.length) return invalid("Unexpected content following session checkpoint");
  if (malformed || !bytes.equals(Buffer.from(bytes.toString("utf8"), "utf8")) || bytes.at(-1) !== 10) return invalid("Malformed checkpointed session JSONL");
  if (checkpointMembers?.hasDuplicateMember) return invalid("Duplicate session checkpoint fields");
  const { data, provenance } = checkpoint;
  const eventCountToken = checkpointMembers?.numberTokens.get("data.eventCount");
  const indexToken = checkpointMembers?.numberTokens.get("provenance.index");
  const isExactNonnegativeInteger = value => typeof value === "string" && /^(?:0|[1-9]\d*)$/.test(value);
  if (
    Object.keys(checkpoint).sort().join(",") !== "data,provenance,type" ||
    !data ||
    typeof data !== "object" ||
    Array.isArray(data) ||
    Object.keys(data).sort().join(",") !== "algorithm,digest,eventCount,version" ||
    data.algorithm !== "sha256" ||
    typeof data.digest !== "string" ||
    !/^[0-9a-f]{64}$(?![\s\S])/.test(data.digest) ||
    !Number.isSafeInteger(data.eventCount) ||
    data.eventCount < 0 ||
    !isExactNonnegativeInteger(eventCountToken) ||
    !isExactNonnegativeInteger(indexToken) ||
    eventCountToken !== indexToken ||
    !provenance ||
    Object.keys(provenance).sort().join(",") !== "component,index,path,phase" ||
    provenance.component !== "collector" ||
    provenance.phase !== "conclusion" ||
    provenance.path !== "usage/aw_session.jsonl" ||
    provenance.index !== data.eventCount
  )
    return invalid("Malformed session checkpoint");
  if (data.version !== 1 || checkpointMembers?.numberTokens.get("data.version") !== "1") return invalid("Unsupported session checkpoint version");
  if (data.eventCount !== count) return invalid("Session checkpoint event count mismatch");
  const digest = createHash("sha256").update(bytes.subarray(0, checkpointStart)).digest("hex");
  if (digest !== data.digest) return invalid("Session checkpoint digest mismatch");
  return { status: "valid", checkpoint: { algorithm: "sha256", digest, eventCount: count, version: 1 } };
}

const sessionPayloadFields = new Map([
  ["user.message", ["content"]],
  ["assistant.message", ["content"]],
  ["assistant.reasoning", ["content"]],
  ["assistant.refusal", ["content", "explanation"]],
  ["tool.execution_start", ["input", "parameters", "command"]],
  ["tool.execution_complete", ["output", "structuredContent", "result", "error", "fileEdits"]],
  ["firewall.model_routing", ["modelFallback"]],
  ["firewall.token_usage", ["modelFallback"]],
]);

/** @param {unknown} original @param {unknown} redacted @param {string[]} maskedValues @param {string} eventType @param {string[]} [fields] */
function assertSessionStructurePreserved(original, redacted, maskedValues, eventType, fields = []) {
  // Only schema-defined payloads may change; matching a nested key is not enough.
  if (fields.length === 2 && fields[0] === "data" && sessionPayloadFields.get(eventType)?.includes(fields[1])) return;
  if (Array.isArray(original)) {
    if (!Array.isArray(redacted) || original.length !== redacted.length) throw new Error(`${ERR_VALIDATION}: Session redaction changed event structure`);
    original.forEach((value, index) => assertSessionStructurePreserved(value, redacted[index], maskedValues, eventType, [...fields, String(index)]));
  } else if (original && typeof original === "object") {
    const keys = Object.keys(original);
    if (!redacted || typeof redacted !== "object" || keys.length !== Object.keys(redacted).length || keys.some(key => !Object.hasOwn(redacted, key))) {
      throw new Error(`${ERR_VALIDATION}: Session redaction changed structural field names`);
    }
    const redactedEntries = new Map(Object.entries(redacted));
    for (const [key, value] of Object.entries(original)) {
      if (redactMaskedValues(key, maskedValues) !== key) throw new Error(`${ERR_VALIDATION}: Session mask collides with a structural field name`);
      assertSessionStructurePreserved(value, redactedEntries.get(key), maskedValues, eventType, [...fields, key]);
    }
  } else if (original !== redacted) {
    throw new Error(`${ERR_VALIDATION}: Session redaction changed a structural field`);
  }
}

/**
 * A failed write must not publish a truncated session or retain an old output.
 * @param {string} outputPath
 * @param {import("./types/agent_session").AgentSession} events
 * @param {string[]} [maskedValues]
 * @param {{rejectStructuralRedaction?: boolean, checkpoint?: boolean}} [options]
 */
function writeSessionArtifact(outputPath, events, maskedValues = [], options = {}) {
  const temporaryPath = `${outputPath}.tmp`;
  try {
    const content = serializeSessionArtifact(events, maskedValues, options);
    fs.mkdirSync(path.dirname(outputPath), { recursive: true });
    fs.writeFileSync(temporaryPath, content, { encoding: "utf8", mode: 0o600, flag: "wx" });
    fs.renameSync(temporaryPath, outputPath);
  } catch (error) {
    removeFailedSessionArtifacts([temporaryPath, outputPath], error);
    throw new Error(`${ERR_SYSTEM}: Failed to write session artifact ${outputPath}: ${getErrorMessage(error)}`, { cause: error });
  }
}

module.exports = { serializeSessionArtifact, inspectSessionCheckpoint, writeSessionArtifact, removeFailedSessionArtifacts, collectAddMaskedValues };
