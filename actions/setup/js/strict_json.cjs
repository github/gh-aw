// @ts-check
"use strict";

const { createHash } = require("node:crypto");
const { fields: wireFields } = require("./wire_shapes.cjs");

/**
 * Required and optional field names of one work queue wire record: `closed(value, ...fields(name), …)`.
 * @param {string} name a record name under `workqueue.` in wire_shapes.schema.json
 * @returns {[string[], string[]]}
 */
function fields(name) {
  return wireFields(`workqueue.${name}`);
}

const MAX_DEPTH = 64;
const MAX_PARSE_BYTES = 80 * 1024 * 1024;
const MAX_SNAPSHOT_PARSE_BYTES = 161 * 1024 * 1024;

function queueError(code, message) {
  return Object.assign(new Error(`${code}: ${message}`), { code });
}

/** @returns {number} */
function utf8Compare(a, b) {
  // UTF-16 and UTF-8 ordering agree outside surrogate code units.
  if (typeof a === "string" && typeof b === "string" && !/[\uD800-\uDFFF]/.test(a) && !/[\uD800-\uDFFF]/.test(b)) return a < b ? -1 : a > b ? 1 : 0;
  return Buffer.compare(Buffer.from(a, "utf8"), Buffer.from(b, "utf8"));
}

function validString(value) {
  if (typeof value !== "string" || /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/u.test(value)) {
    throw queueError("invalid_unicode", "strings must contain valid Unicode scalar values");
  }
  return value;
}

/**
 * @param {unknown} value
 * @param {number} [depth]
 * @returns {string}
 */
function canonical(value, depth = 0) {
  if (depth > MAX_DEPTH) throw queueError("resource_limit", "JSON nesting exceeds 64");
  if (value === null) return "null";
  if (typeof value === "string") return JSON.stringify(validString(value));
  if (typeof value === "boolean") return String(value);
  if (typeof value === "number") {
    if (!Number.isSafeInteger(value) || Object.is(value, -0)) throw queueError("noncanonical_number", "use finite safe integer numbers or explicit strings for other exact quantities");
    return String(value);
  }
  if (Array.isArray(value)) {
    if (value.length > 16384) throw queueError("resource_limit", "JSON array exceeds 16384 members");
    const items = [];
    for (let index = 0; index < value.length; index++) {
      if (!Object.hasOwn(value, index)) throw queueError("codec_invalid", "sparse JSON arrays are unsupported");
      items.push(canonical(value[index], depth + 1));
    }
    return `[${items.join(",")}]`;
  }
  if (typeof value !== "object" || (Object.getPrototypeOf(value) !== Object.prototype && Object.getPrototypeOf(value) !== null)) {
    throw queueError("codec_invalid", "expected JSON data");
  }
  return `{${Object.keys(value)
    .sort(utf8Compare)
    .map(key => `${JSON.stringify(validString(key))}:${canonical(value[key], depth + 1)}`)
    .join(",")}}`;
}

function canonicalBytes(value) {
  return Buffer.byteLength(canonical(value), "utf8");
}

function digest(value) {
  return createHash("sha256").update(canonical(value), "utf8").digest("hex");
}

// JSON.parse alone cannot detect duplicate (including escaped-equivalent) keys.
/**
 * @param {string} text
 * @param {{maxBytes?: unknown, finiteNumbersIn?: string | string[] | true, exactIntegerAt?: (path: (string | number)[]) => boolean}} [options]
 */
function parseStrictJSON(text, { maxBytes = MAX_PARSE_BYTES, finiteNumbersIn, exactIntegerAt } = {}) {
  if (typeof maxBytes !== "number" || !Number.isSafeInteger(maxBytes) || maxBytes < 1 || maxBytes > MAX_SNAPSHOT_PARSE_BYTES) throw queueError("resource_limit", "JSON parser byte limit must be a positive safe integer at most 161 MiB");
  if (typeof text !== "string" || Buffer.byteLength(text, "utf8") > maxBytes) throw queueError("resource_limit", "JSON input exceeds parser limit");
  let i = 0;
  const skip = () => {
    while (i < text.length && /[\x20\t\r\n]/.test(text[i])) i++;
  };
  const fail = () => {
    throw queueError("codec_invalid", `invalid JSON at offset ${i}`);
  };
  function string() {
    const start = i++;
    while (i < text.length) {
      const char = text[i++];
      if (char === '"') {
        let decoded;
        try {
          decoded = JSON.parse(text.slice(start, i));
        } catch (error) {
          if (!(error instanceof SyntaxError)) throw error;
          return fail();
        }
        return validString(decoded);
      }
      if (char === "\\") i++;
      else if (char.charCodeAt(0) < 32) fail();
    }
    return fail();
  }
  /** @param {string} literal @param {number} value */
  function exactSafeInteger(literal, value) {
    if (!Number.isSafeInteger(value)) return false;
    const parts = /^-?([0-9]+)(?:\.([0-9]+))?(?:[eE]([+-]?[0-9]+))?$/.exec(literal);
    if (!parts) return false;
    const digits = parts[1] + (parts[2] || "");
    if (!/[1-9]/.test(digits)) return true;
    let trailingZeros = 0;
    while (digits[digits.length - 1 - trailingZeros] === "0") trailingZeros++;
    return Number(parts[3] || 0) + trailingZeros >= (parts[2] || "").length;
  }
  /** @param {number} depth @param {boolean} finiteNumbers @param {(string | number)[]} path */
  function read(depth, finiteNumbers, path) {
    if (depth > MAX_DEPTH) throw queueError("resource_limit", "JSON nesting exceeds 64");
    skip();
    const char = text[i];
    if (char === '"') return string();
    if (char === "{") {
      i++;
      const object = Object.create(null);
      skip();
      if (text[i] === "}") {
        i++;
        return object;
      }
      for (;;) {
        skip();
        if (text[i] !== '"') fail();
        const key = string();
        if (Object.hasOwn(object, key)) throw queueError("duplicate_key", "duplicate JSON object key");
        skip();
        if (text[i++] !== ":") fail();
        object[key] = read(depth + 1, finiteNumbers || (depth === 0 && (Array.isArray(finiteNumbersIn) ? finiteNumbersIn.includes(key) : key === finiteNumbersIn)), exactIntegerAt ? [...path, key] : path);
        skip();
        const end = text[i++];
        if (end === "}") return object;
        if (end !== ",") fail();
      }
    }
    if (char === "[") {
      i++;
      const array = [];
      skip();
      if (text[i] === "]") {
        i++;
        return array;
      }
      for (;;) {
        if (array.length >= 16384) throw queueError("resource_limit", "JSON array exceeds 16384 members");
        array.push(read(depth + 1, finiteNumbers, exactIntegerAt ? [...path, array.length] : path));
        skip();
        const end = text[i++];
        if (end === "]") return array;
        if (end !== ",") fail();
      }
    }
    const literal = /^(?:null|true|false|-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?)/.exec(text.slice(i));
    if (!literal) return fail();
    i += literal[0].length;
    const value = JSON.parse(literal[0]);
    if (typeof value === "number" && (finiteNumbers ? !Number.isFinite(value) || (exactIntegerAt?.(path) && !exactSafeInteger(literal[0], value)) : !Number.isSafeInteger(value) || String(value) !== literal[0]))
      throw queueError("noncanonical_number", "use safe integer numbers or canonical decimal strings");
    return value;
  }
  const result = read(0, finiteNumbersIn === true, []);
  skip();
  if (i !== text.length) fail();
  return result;
}

/**
 * @param {unknown} value
 * @param {string[]} required
 * @param {string[]} [optional]
 * @param {string} [name]
 * @param {string} [code]
 */
function closed(value, required, optional = [], name = "record", code = "ledger_invalid") {
  if (!value || typeof value !== "object" || Array.isArray(value)) throw queueError(code, `${name} must be an object`);
  if (required.some(key => !Object.hasOwn(value, key)) || Object.keys(value).some(key => !required.includes(key) && !optional.includes(key))) {
    const allowed = [...required, ...optional];
    const missing = required.filter(key => !Object.hasOwn(value, key));
    const unknown = Object.keys(value).filter(key => !allowed.includes(key));
    const details = [missing.length && `missing: ${missing.join(", ")}`, unknown.length && `unknown: ${JSON.stringify(unknown).slice(0, 512)}`].filter(Boolean);
    throw queueError(code, `${name} has missing or unknown fields (${details.join("; ")}; allowed: ${allowed.join(", ")})`);
  }
}

function identity(value, name = "identity", maxBytes = 256) {
  validString(value);
  if (!value || Buffer.byteLength(value, "utf8") > maxBytes || /[\x00-\x1f\x7f]/.test(value)) throw queueError("ledger_invalid", `invalid ${name}`);
  return value;
}

function integer(value, min, max, name) {
  if (!Number.isSafeInteger(value) || value < min || value > max) throw queueError("ledger_invalid", `invalid ${name}`);
  return value;
}

module.exports = { MAX_PARSE_BYTES, MAX_SNAPSHOT_PARSE_BYTES, canonical, canonicalBytes, closed, digest, fields, identity, integer, parseStrictJSON, queueError, utf8Compare, validString };
