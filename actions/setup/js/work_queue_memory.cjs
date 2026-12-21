// @ts-check
"use strict";

// Declarative Claim memory: validation of a worker's memory output against its
// compiled schema (the memory.prepare handler), and restoring a memory
// history. Ports pkg/workqueue/memory.go, the value validation of
// memory_schema.go, and the memory handlers of cli_claims.go.

const path = require("node:path");
const { createHash } = require("node:crypto");
const { isUtf8 } = require("node:buffer");
const { plainError, queueError, decodeStrict, canonicalGeneric, marshalJSON, sortedKeys, utf8Compare, utf8Length } = require("./work_queue_codec.cjs");
const { closed, has, plainObject, safeInteger, integer, scalarText, isSpace, isBlank, SHA256_HEX_PATTERN } = require("./work_queue_validate.cjs");
const { ENUMS, LIMITS, PATTERNS, fields } = require("./work_queue_runtime_schema.cjs");
const { readBounded, rest, paginate, httpStatus } = require("./work_queue_runtime.cjs");

/** @typedef {Record<string, any>} Obj */

const claim = () => require("./work_queue_claim.cjs");

/** Checks the declarative JSON-schema subset of memory. @param {unknown} value @param {number} depth */
function validateMemorySchema(value, depth) {
  if (depth > LIMITS.memorySchemaDepth) throw plainError(`Memory schema exceeds ${LIMITS.memorySchemaDepth} nested schemas`);
  const schema = closed(value, ["type"], ENUMS.MemorySchemaKeyword, "declarative memory schema", "ledger_invalid");
  if (!ENUMS.MemorySchemaType.includes(schema.type)) throw plainError("Memory schema requires one supported type");
  if (has(schema, "description") && typeof schema.description !== "string") throw plainError("Memory schema description must be a string");
  if (has(schema, "additionalProperties") && typeof schema.additionalProperties !== "boolean") throw plainError("Memory additionalProperties must be boolean");
  if (has(schema, "properties")) {
    if (!plainObject(schema.properties)) throw plainError("Memory properties must be an object");
    for (const key of sortedKeys(schema.properties)) {
      validateMemorySchema(schema.properties[key], depth + 1);
    }
  }
  if (has(schema, "items")) {
    validateMemorySchema(schema.items, depth + 1);
  }
  if (has(schema, "required")) {
    const list = schema.required;
    if (!Array.isArray(list) || list.some((key, index) => typeof key !== "string" || list.indexOf(key) !== index)) throw plainError("Memory required must contain unique property names");
  }
  for (const key of ["minLength", "maxLength", "minItems", "maxItems"]) {
    if (has(schema, key) && (safeInteger(schema[key]) ?? -1) < 0) throw plainError("Memory length bounds must be nonnegative integers");
  }
  for (const key of ["minimum", "maximum"]) {
    if (has(schema, key) && safeInteger(schema[key]) === null) throw plainError("Memory numeric bounds must be safe integers");
  }
  if (has(schema, "enum")) {
    const list = schema.enum;
    if (!Array.isArray(list) || list.length === 0 || list.some(choice => choice !== null && !["string", "boolean", "number"].includes(typeof choice))) throw plainError("Memory enum requires scalar choices");
    if (new Set(list).size !== list.length) throw plainError("Memory enum choices must be unique");
  }
}

/** Checks a bounded object schema of the declarative memory subset. @param {any} value @returns {Obj} */
function compileMemorySchema(value) {
  validateMemorySchema(value, 0);
  if (value.type !== "object" || utf8Length(marshalJSON(value)) > LIMITS.memorySchemaBytes) throw plainError("Memory requires a bounded object schema");
  return value;
}

/** The JSON Schema type of a decoded value. @param {unknown} value */
function typeOf(value) {
  if (value === null) return "null";
  if (Array.isArray(value)) return "array";
  if (typeof value === "object") return "object";
  return typeof value;
}

/** Appends the message of every failing leaf of value against schema (Draft 2020-12: a type or enum failure ends a schema's checks). @param {unknown} value @param {Obj} schema @param {string} location @param {string[]} out */
function collectViolations(value, schema, location, out) {
  const fail = (/** @type {string} */ keyword) => out.push(`${location}: violates ${keyword}`);
  const actual = typeOf(value);
  if (actual !== schema.type && !(schema.type === "number" && actual === "number") && !(schema.type === "integer" && Number.isInteger(value))) return void fail("type");
  if (has(schema, "enum") && !schema.enum.includes(value)) return void fail("enum");
  if (typeof value === "number") {
    if (has(schema, "minimum") && value < schema.minimum) fail("minimum");
    if (has(schema, "maximum") && value > schema.maximum) fail("maximum");
  } else if (typeof value === "string") {
    const length = [...value].length;
    if (has(schema, "minLength") && length < schema.minLength) fail("minLength");
    if (has(schema, "maxLength") && length > schema.maxLength) fail("maxLength");
  } else if (Array.isArray(value)) {
    if (has(schema, "minItems") && value.length < schema.minItems) fail("minItems");
    if (has(schema, "maxItems") && value.length > schema.maxItems) fail("maxItems");
    if (has(schema, "items")) {
      value.forEach((item, index) => collectViolations(item, schema.items, `${location}/${index}`, out));
    }
  } else if (plainObject(value)) {
    const properties = plainObject(schema.properties) ? schema.properties : {};
    for (const [key, member] of Object.entries(value)) {
      if (has(properties, key)) {
        collectViolations(member, properties[key], `${location}/${key}`, out);
      }
    }
    if (Array.isArray(schema.required) && schema.required.some((/** @type {string} */ key) => !has(value, key))) fail("required");
    if (schema.additionalProperties === false && Object.keys(value).some(key => !has(properties, key))) fail("additionalProperties");
  }
}

/** Checks memory against its compiled schema. The error names the least failing location and keyword, never instance values. @param {unknown} value @param {Obj} schema */
function validateMemoryValue(value, schema) {
  /** @type {string[]} */
  const violations = [];
  collectViolations(value, schema, "memory", violations);
  if (violations.length > 0) throw plainError(violations.reduce((least, message) => (utf8Compare(message, least) < 0 ? message : least)));
}

/** Requires finite JSON data with safe integers only. @param {unknown} value @param {boolean} present @param {number} depth */
function assertMemoryData(value, present, depth) {
  if (depth > LIMITS.memoryDataDepth) throw plainError(`Memory data exceeds ${LIMITS.memoryDataDepth} nested levels`);
  if (!present) throw plainError("Memory must contain finite JSON data only");
  if (typeof value === "number") {
    if (safeInteger(value) === null || Object.is(value, -0)) throw plainError("Memory numbers must be safe integers; encode fractional or exact quantities as strings");
  } else if (Array.isArray(value)) {
    if (value.length > LIMITS.memoryArrayMembers) throw plainError(`Memory arrays exceed ${LIMITS.memoryArrayMembers} members`);
    value.forEach(item => assertMemoryData(item, true, depth + 1));
  } else if (plainObject(value)) {
    for (const key of sortedKeys(value)) {
      assertMemoryData(/** @type {Obj} */ value[key], true, depth + 1);
    }
  } else if (value !== null && typeof value !== "boolean" && typeof value !== "string") throw plainError("Memory must contain finite JSON data only");
}

/** Reads the compiler-produced original assignment file. @param {string} filename */
function readMemoryAssignment(filename) {
  const unreadable = () => plainError("Memory preparation requires a readable bounded regular original assignment file");
  let data;
  try {
    data = readBounded(filename, {
      limit: LIMITS.memoryAssignmentFileBytes,
      isolated: true,
      utf8: true,
      code: reason => (reason === "utf8" ? queueError("request_invalid", "original Claim assignment must be valid UTF-8") : unreadable()),
    });
  } catch (error) {
    throw error instanceof Error && error.message.startsWith("request_invalid") ? error : unreadable();
  }
  return decodeStrict(data);
}

/** Validates a Claim's memory output against its declarative configuration and returns the snapshot file. Without assignment it is read from GH_AW_CLAIM_ASSIGNMENT. @param {Record<string, string | undefined>} env @param {any} message decoded message (null when absent) @param {unknown} configValue @param {unknown} assignment @param {boolean} hasAssignment @returns {{files: Array<{path: string, content: string}>}} */
function memorySnapshot(env, message, configValue, assignment, hasAssignment) {
  const { required, optional } = fields("MemoryConfig");
  const config = closed(configValue, required, optional, "declarative memory configuration", "ledger_invalid");
  const maxBytes = integer(config.max_bytes, 1, LIMITS.memoryMaxBytes, "memory max_bytes");
  const file = config.path;
  if (
    typeof file !== "string" ||
    utf8Length(file) > LIMITS.memoryPathBytes ||
    file.startsWith("/") ||
    path.posix.normalize(file) !== file ||
    file.startsWith("../") ||
    PATTERNS.forbiddenPath.test(file) ||
    file.split("/").some(component => component.toLowerCase() === ".git") ||
    !file.endsWith(".json")
  ) {
    throw plainError("Memory requires a fixed relative JSON path");
  }
  const schema = compileMemorySchema(config.schema);
  if (!hasAssignment) {
    const filename = env.GH_AW_CLAIM_ASSIGNMENT ?? "";
    if (filename === "") throw plainError("Memory preparation requires the compiler-produced original Claim assignment");
    assignment = readMemoryAssignment(filename);
  }
  const C = claim();
  const normalizedAssignment = C.normalizeAssignment(assignment);
  const normalized = C.normalizeClaimScope(message, normalizedAssignment);
  const memory = normalized.memory;
  assertMemoryData(memory, has(normalized, "memory"), 0);
  validateMemoryValue(memory, schema);
  if (plainObject(memory) && has(memory, "work_id") && memory.work_id !== C.assignmentMember(normalizedAssignment)?.work_id) throw plainError("Memory work_id conflicts with its original Claim");
  const content = `${canonicalGeneric(/** @type {Obj} */ message.memory)}\n`;
  if (utf8Length(content) > maxBytes) throw plainError("Memory snapshot exceeds max-bytes");
  return { files: [{ path: file, content }] };
}

/** The memory.prepare handler: {message, config, assignment?} → {files}. @param {any} runtime @param {Obj} request */
function memoryPrepare(runtime, request) {
  return memorySnapshot(runtime.env, request.message ?? null, request.config ?? null, request.assignment, has(request, "assignment"));
}

/** An exact native commit, tree or blob identity. @param {unknown} value @returns {string} */
function memoryRevision(value) {
  if (typeof value !== "string" || !PATTERNS.gitRevision.test(value)) throw plainError("Memory history requires an exact native commit, tree or blob identity");
  return value;
}

/** Reads a memory history: the legacy branch's JSON files and every Claim snapshot's memory file, each verified against its native blob identity. @param {any} runtime @param {{repository: string, repositoryId: string, legacyRef: string, legacyBase: string, snapshotPrefix: string, file: string}} options */
async function readMemoryHistory(runtime, options) {
  const client = runtime.github("queue");
  const slash = options.repository.indexOf("/");
  const base = `/repos/${options.repository.slice(0, slash < 0 ? undefined : slash)}/${slash < 0 ? "" : options.repository.slice(slash + 1)}`;
  const get = (/** @type {string} */ route) => rest(client, "GET", route);
  const native = await get(base);
  if (native?.full_name !== options.repository || scalarText(native?.id) !== options.repositoryId) throw plainError("Memory history repository identity differs from its protected configuration");
  let bytesRead = 0;
  /** @param {string} commit @returns {Promise<Obj[]>} */
  const readTree = async commit => {
    memoryRevision(commit);
    const data = await get(`${base}/git/commits/${commit}`);
    if (data?.sha !== commit) throw plainError("Memory history returned a different native commit");
    const treeSHA = memoryRevision(data.tree?.sha);
    const tree = await get(`${base}/git/trees/${treeSHA}?recursive=1`);
    const entries = tree?.tree;
    if (tree?.sha !== treeSHA || tree.truncated !== false || !Array.isArray(entries) || entries.length > LIMITS.memoryTreeEntries) throw plainError("Memory history requires a complete bounded immutable tree");
    const seen = new Set();
    for (const entry of entries) {
      const name = entry?.path;
      if (typeof name !== "string" || name.startsWith("/") || name.includes("\\") || name.split("/").some(part => ["", ".", "..", ".git"].includes(part)) || seen.has(name))
        throw plainError("Memory history has a malformed or duplicate native path");
      seen.add(name);
      memoryRevision(entry.sha);
    }
    return entries;
  };
  /** @param {Obj} entry */
  const readBlob = async entry => {
    const limit = LIMITS.memoryHistoryFileBytes;
    if (has(entry, "size")) {
      const size = safeInteger(entry.size);
      if (size === null || size < 0 || size > limit) throw plainError("Memory history file exceeds its protected byte limit");
    }
    const sha = entry.sha;
    const data = await get(`${base}/git/blobs/${sha}`);
    const size = safeInteger(data?.size);
    if (data?.sha !== sha || data.encoding !== "base64" || size === null || size < 0 || size > limit) throw plainError("Memory history has an invalid native blob readback");
    const encoded = [...(typeof data.content === "string" ? data.content : "")].filter(char => !isSpace(char)).join("");
    const decoded = Buffer.from(encoded, "base64");
    bytesRead += decoded.length;
    if (decoded.length !== size || decoded.toString("base64") !== encoded || bytesRead > LIMITS.memoryHistoryBytes) throw plainError("Memory history exceeds its complete readback byte bound");
    const hash = createHash(sha.length === 64 ? "sha256" : "sha1")
      .update(`blob ${decoded.length}\0`)
      .update(decoded)
      .digest("hex");
    if (hash !== sha) throw plainError("Memory history bytes differ from their immutable native blob identity");
    if (!isUtf8(decoded)) throw plainError("Memory history must contain exact UTF-8 JSON");
    const content = decoded.toString("utf8");
    if (entry.path.endsWith(".jsonl")) {
      for (const line of content.split("\n")) {
        const text = line.endsWith("\r") ? line.slice(0, -1) : line;
        if (!isBlank(text)) decodeStrict(text);
      }
    } else {
      decodeStrict(decoded);
    }
    return { blob: sha, content, path: entry.path };
  };
  let legacyCommit = options.legacyBase;
  try {
    const ref = await get(`${base}/git/ref/${options.legacyRef}`);
    if (ref?.ref !== `refs/${options.legacyRef}` || ref.object?.type !== "commit") throw plainError("Legacy memory history has a foreign native ref");
    legacyCommit = memoryRevision(ref.object.sha);
  } catch (error) {
    if (httpStatus(error) !== 404) throw error;
  }
  const legacyFiles = [];
  for (const entry of await readTree(legacyCommit)) {
    if (entry.type === "blob" && entry.mode === "100644" && PATTERNS.memoryHistoryFile.test(entry.path)) {
      legacyFiles.push(await readBlob(entry));
    }
  }
  const pages = await paginate(client, `${base}/git/matching-refs/${options.snapshotPrefix}?per_page=100`);
  if (pages.length > LIMITS.memorySnapshots) throw plainError(`Memory history requires at most ${LIMITS.memorySnapshots} complete Claim snapshots; archive older history before continuing`);
  const refs = pages.map(page => (plainObject(page) ? page : {})).sort((a, b) => utf8Compare(typeof a.ref === "string" ? a.ref : "", typeof b.ref === "string" ? b.ref : ""));
  const prefix = `refs/${options.snapshotPrefix}`;
  const seen = new Set();
  const snapshots = [];
  for (const ref of refs) {
    const name = typeof ref.ref === "string" ? ref.ref : "";
    if (!name.startsWith(prefix) || !SHA256_HEX_PATTERN.test(name.slice(prefix.length)) || ref.object?.type !== "commit" || seen.has(name)) throw plainError("Memory history has a foreign, duplicated or malformed Claim snapshot ref");
    seen.add(name);
    const commit = memoryRevision(ref.object.sha);
    const entry = (await readTree(commit)).find(item => item.path === options.file && item.type === "blob" && item.mode === "100644");
    if (!entry) throw plainError("Claim memory snapshot has no independently readable memory file");
    const file = await readBlob(entry);
    const memory = decodeStrict(file.content);
    if (!plainObject(memory)) throw plainError("Claim memory snapshot must contain a JSON object");
    snapshots.push({ blob: file.blob, commit, memory, ref: name });
  }
  return { legacy: { commit: legacyCommit, files: legacyFiles, ref: `refs/${options.legacyRef}` }, repository: options.repository, snapshots, version: 1 };
}

module.exports = {
  compileMemorySchema,
  validateMemoryValue,
  memorySnapshot,
  memoryPrepare,
  readMemoryHistory,
};
