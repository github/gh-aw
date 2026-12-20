// @ts-check
"use strict";

// Generic validators over strictly decoded JSON. Each rejection carries a
// stable protocol error code. Mirrors pkg/workqueue/protocol/validate.go.

const { MAX_SAFE_INTEGER, queueError, canonicalGeneric, genericValue, marshalJSON, utf8Compare, utf8Length } = require("./work_queue_codec.cjs");

const DECIMAL_PATTERN = /^[1-9][0-9]*$/;
// Go RE2 \s is ASCII white space only.
const SHA256_HEX_PATTERN = /^[a-f0-9]{64}$/;
const REPOSITORY_PATTERN = /^[^/\t\n\f\r ]+\/[^/\t\n\f\r ]+$/u;
const REVISION_PATTERN = /^[0-9a-f]{40}(?:[0-9a-f]{24})?$/;
const REPOSITORY_PART_PATTERN = /^[A-Za-z0-9_.-]+$/;

/**
 * @param {unknown} value
 * @returns {value is Record<string, any>}
 */
function plainObject(value) {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * @param {unknown} record
 * @param {string} key
 * @returns {boolean}
 */
function has(record, key) {
  return plainObject(record) && Object.hasOwn(record, key);
}

/**
 * Requires value to be an object whose members are all of required and only
 * required or optional ones.
 * @param {unknown} value
 * @param {readonly string[]} required
 * @param {readonly string[] | null | undefined} optional
 * @param {string} name
 * @param {string} code
 * @returns {Record<string, any>}
 */
function closed(value, required, optional, name, code) {
  if (!plainObject(value)) {
    throw queueError(code, `${name} must be an object`);
  }
  const allowedOptional = optional || [];
  let valid = required.every(key => Object.hasOwn(value, key));
  if (valid) {
    valid = Object.keys(value).every(key => required.includes(key) || allowedOptional.includes(key));
  }
  if (valid) {
    return value;
  }
  throw queueError(code, `${name} has missing or unknown fields (${closedViolation(value, required, allowedOptional)})`);
}

/**
 * Lists the missing and unknown members of record and the allowed members.
 * @param {Record<string, any>} record
 * @param {readonly string[]} required
 * @param {readonly string[]} optional
 * @returns {string}
 */
function closedViolation(record, required, optional) {
  const allowed = [...required, ...optional];
  const details = [];
  const missing = required.filter(key => !Object.hasOwn(record, key));
  if (missing.length > 0) {
    details.push(`missing: ${missing.join(", ")}`);
  }
  const unknown = Object.keys(record)
    .filter(key => !allowed.includes(key))
    .sort(utf8Compare);
  if (unknown.length > 0) {
    let encoded = Buffer.from(marshalJSON(unknown), "utf8");
    if (encoded.length > 512) {
      let cut = 512;
      while ((encoded[cut] & 0xc0) === 0x80) {
        cut--;
      }
      encoded = encoded.subarray(0, cut);
    }
    details.push(`unknown: ${encoded.toString("utf8")}`);
  }
  details.push(`allowed: ${allowed.join(", ")}`);
  return details.join("; ");
}

/**
 * Whether record[key] is JSON true.
 * @param {Record<string, any>} record
 * @param {string} key
 */
function memberBool(record, key) {
  return record[key] === true;
}

/**
 * record[key] when it is a string, else "".
 * @param {Record<string, any>} record
 * @param {string} key
 * @returns {string}
 */
function memberString(record, key) {
  const value = record[key];
  return typeof value === "string" ? value : "";
}

/**
 * record[key] when it is a safe integer, else null.
 * @param {Record<string, any>} record
 * @param {string} key
 * @returns {number | null}
 */
function memberInt(record, key) {
  return safeInteger(record[key]);
}

/**
 * value when it is a safe integer, else null.
 * @param {unknown} value
 * @returns {number | null}
 */
function safeInteger(value) {
  return typeof value === "number" && Number.isSafeInteger(value) ? (Object.is(value, -0) ? 0 : value) : null;
}

/**
 * A JSON string, or the decimal text of a safe integer; "" otherwise.
 * @param {unknown} value
 * @returns {string}
 */
function scalarText(value) {
  if (typeof value === "string") {
    return value;
  }
  const number = safeInteger(value);
  return number === null ? "" : String(number);
}

/**
 * Parses a decimal safe integer (Go strconv.ParseInt syntax), else null.
 * @param {string} text
 * @returns {number | null}
 */
function parseSafeInteger(text) {
  if (!/^[+-]?[0-9]+$/.test(text)) {
    return null;
  }
  const parsed = BigInt(text);
  if (parsed < -BigInt(MAX_SAFE_INTEGER) || parsed > BigInt(MAX_SAFE_INTEGER)) {
    return null;
  }
  return Number(parsed);
}

/**
 * Whether char is white space or a line terminator (the ECMAScript \s class).
 * @param {string} char
 */
function isSpace(char) {
  return /^\s$/u.test(char);
}

/**
 * Whether text holds only white space.
 * @param {string} text
 */
function isBlank(text) {
  return /^\s*$/u.test(text);
}

/**
 * @param {unknown} value
 * @param {string} name
 * @returns {string}
 */
function identity(value, name) {
  if (typeof value !== "string") {
    throw queueError("invalid_unicode", "strings must contain valid Unicode scalar values");
  }
  if (value === "" || utf8Length(value) > 256 || /[\x00-\x1f\x7f]/.test(value)) {
    throw queueError("ledger_invalid", `invalid ${name}`);
  }
  return value;
}

/**
 * @param {unknown} value
 * @param {number} minimum
 * @param {number} maximum
 * @param {string} name
 * @returns {number}
 */
function integer(value, minimum, maximum, name) {
  if (typeof value !== "number" || !Number.isSafeInteger(value) || value < minimum || value > maximum) {
    throw queueError("ledger_invalid", `invalid ${name}`);
  }
  return value;
}

/**
 * @param {unknown} value
 * @param {string} name
 * @param {string} code
 * @returns {string}
 */
function decimal(value, name, code) {
  if (typeof value !== "string" || !DECIMAL_PATTERN.test(value) || value.length > 256) {
    throw queueError(code, `${name} must be a positive decimal identity string`);
  }
  return value;
}

/**
 * @param {unknown} value
 * @param {number} limit
 * @param {string} name
 */
function boundedBytes(value, limit, name) {
  if (utf8Length(canonicalGeneric(value)) > limit) {
    throw queueError("resource_limit", `${name} exceeds ${limit} canonical bytes`);
  }
}

/**
 * @param {unknown} value
 * @param {readonly string[]} allowed
 * @param {string} name
 * @returns {string}
 */
function oneOf(value, allowed, name) {
  if (typeof value !== "string" || !allowed.includes(value)) {
    throw queueError("reason_invalid", `${name} reason must be one of ${allowed.join(", ")}`);
  }
  return value;
}

/**
 * Converts a validated generic record into its typed form: a deep copy that
 * the projection may own and mutate.
 * @param {unknown} value
 * @returns {any}
 */
function decodeInto(value) {
  return genericValue(value);
}

module.exports = {
  DECIMAL_PATTERN,
  SHA256_HEX_PATTERN,
  REPOSITORY_PATTERN,
  REVISION_PATTERN,
  REPOSITORY_PART_PATTERN,
  closed,
  closedViolation,
  has,
  memberBool,
  memberString,
  memberInt,
  safeInteger,
  scalarText,
  parseSafeInteger,
  isSpace,
  isBlank,
  identity,
  integer,
  decimal,
  plainObject,
  boundedBytes,
  oneOf,
  decodeInto,
};
