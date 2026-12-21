// @ts-check
"use strict";

// Strict JSON codec of the work queue. Mirrors pkg/workqueue/protocol/codec.go:
// the integer-only, duplicate-free decoding profile and the canonical encoding
// (object keys in UTF-8 byte order, no HTML escaping, U+2028/U+2029 raw).

const { createHash } = require("node:crypto");
const { isUtf8 } = require("node:buffer");
const { LIMITS } = require("./work_queue_schema.cjs");

const MAX_DEPTH = 64;
const MAX_ARRAY_MEMBERS = 16384;

/** A validation failure without a protocol code (Go InputError). */
class InputError extends Error {
  /** @param {string} message */
  constructor(message) {
    super(message);
    this.name = "InputError";
  }
}

/**
 * @param {string} message
 * @returns {InputError}
 */
function plainError(message) {
  return new InputError(message);
}

/** A rejection with a stable protocol code (Go ProtocolError); the message is `code: text`. */
class WorkQueueError extends Error {
  /**
   * @param {string} code
   * @param {string} text
   */
  constructor(code, text) {
    super(`${code}: ${text}`);
    this.name = "WorkQueueError";
    this.code = code;
    this.text = text;
  }
}

/**
 * A WorkQueueError; with `bare` its message is text alone, without the code
 * (Go messageError).
 * @param {string} code
 * @param {string} text
 * @param {{bare?: boolean}} [options]
 * @returns {WorkQueueError}
 */
function queueError(code, text, { bare = false } = {}) {
  const error = new WorkQueueError(code, text);
  if (bare) error.message = text;
  return error;
}

/**
 * The protocol code of error, or "" when it is not a WorkQueueError.
 * @param {unknown} error
 * @returns {string}
 */
function errorCode(error) {
  return error instanceof WorkQueueError ? error.code : "";
}

/**
 * Compares strings by their UTF-8 bytes (Go string order).
 * @param {string} a
 * @param {string} b
 * @returns {number}
 */
function utf8Compare(a, b) {
  // UTF-16 code unit order agrees with UTF-8 byte order outside surrogates.
  if (!/[\uD800-\uDFFF]/.test(a) && !/[\uD800-\uDFFF]/.test(b)) {
    return a < b ? -1 : a > b ? 1 : 0;
  }
  return Buffer.compare(Buffer.from(a, "utf8"), Buffer.from(b, "utf8"));
}

/**
 * Sorted copy of strings in Go string order.
 * @param {Iterable<string>} values
 * @returns {string[]}
 */
function sortedStrings(values) {
  return [...values].sort(utf8Compare);
}

/**
 * Own keys of a JSON object in Go string order (Go sorts map keys this way).
 * @param {object} value
 * @returns {string[]}
 */
function sortedKeys(value) {
  return Object.keys(value).sort(utf8Compare);
}

/**
 * UTF-8 byte length of text.
 * @param {string} text
 * @returns {number}
 */
function utf8Length(text) {
  return Buffer.byteLength(text, "utf8");
}

const HEX4 = /^[0-9a-fA-F]{4}$/;

/**
 * Go rejects lone surrogate escapes (encoding/json would replace them); the scan
 * is the byte scan of DecodeStrict.
 * @param {Buffer} data
 */
function rejectLoneSurrogateEscapes(data) {
  let skipUntil = 0;
  for (let i = data.indexOf(0x5c); i >= 0 && i < data.length; i = data.indexOf(0x5c, i + 1)) {
    if (i < skipUntil || i + 1 >= data.length) {
      continue;
    }
    if (data[i + 1] === 0x5c) {
      skipUntil = i + 2;
      continue;
    }
    if (data[i + 1] !== 0x75 || i + 6 > data.length) {
      continue;
    }
    const digits = data.toString("latin1", i + 2, i + 6);
    if (!HEX4.test(digits)) {
      continue;
    }
    const unit = parseInt(digits, 16);
    if (unit >= 0xdc00 && unit <= 0xdfff) {
      throw queueError("invalid_unicode", "unpaired surrogate escape");
    }
    if (unit >= 0xd800 && unit <= 0xdbff) {
      if (i + 12 > data.length || data[i + 6] !== 0x5c || data[i + 7] !== 0x75) {
        throw queueError("invalid_unicode", "unpaired surrogate escape");
      }
      const lowDigits = data.toString("latin1", i + 8, i + 12);
      const low = HEX4.test(lowDigits) ? parseInt(lowDigits, 16) : -1;
      if (low < 0xdc00 || low > 0xdfff) {
        throw queueError("invalid_unicode", "unpaired surrogate escape");
      }
      skipUntil = i + 12;
    }
  }
}

const NUMBER = /-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?/y;

/**
 * Parses one JSON value under the integer-only, duplicate-free profile. Objects
 * are null-prototype records; numbers are safe integers.
 * @param {Buffer | Uint8Array | string} input
 * @returns {any}
 */
function decodeStrict(input) {
  const data = typeof input === "string" ? Buffer.from(input, "utf8") : Buffer.isBuffer(input) ? input : Buffer.from(input.buffer, input.byteOffset, input.byteLength);
  if (!isUtf8(data)) {
    throw queueError("invalid_utf8", "JSON must be valid UTF-8");
  }
  rejectLoneSurrogateEscapes(data);
  const text = data.toString("utf8");
  const length = text.length;
  let i = 0;

  /** @returns {never} */
  const fail = () => {
    throw queueError("codec_invalid", i >= length ? "invalid JSON: unexpected EOF" : `invalid JSON: invalid character at offset ${i}`);
  };
  const skip = () => {
    for (; i < length; i++) {
      const c = text.charCodeAt(i);
      if (c !== 0x20 && c !== 0x09 && c !== 0x0a && c !== 0x0d) {
        return;
      }
    }
  };
  const readString = () => {
    const start = i++;
    let escaped = false;
    for (;;) {
      if (i >= length) {
        fail();
      }
      const c = text.charCodeAt(i);
      if (c === 0x22) {
        break;
      }
      if (c === 0x5c) {
        escaped = true;
        i += 2;
        continue;
      }
      if (c < 0x20) {
        fail();
      }
      i++;
    }
    i++;
    if (!escaped) {
      return text.slice(start + 1, i - 1);
    }
    try {
      return JSON.parse(text.slice(start, i));
    } catch {
      i = start;
      return fail();
    }
  };
  /**
   * @param {number} depth
   * @returns {any}
   */
  const read = depth => {
    if (depth > MAX_DEPTH) {
      throw queueError("resource_limit", "JSON nesting exceeds 64");
    }
    skip();
    const c = text.charCodeAt(i);
    if (c === 0x22) {
      return readString();
    }
    if (c === 0x7b) {
      i++;
      /** @type {Record<string, any>} */
      const record = Object.create(null);
      skip();
      if (text.charCodeAt(i) === 0x7d) {
        i++;
        return record;
      }
      for (;;) {
        skip();
        if (text.charCodeAt(i) !== 0x22) {
          fail();
        }
        const key = readString();
        if (Object.hasOwn(record, key)) {
          throw queueError("duplicate_key", JSON.stringify(key));
        }
        if (depth + 1 > MAX_DEPTH) {
          throw queueError("resource_limit", "JSON nesting exceeds 64");
        }
        skip();
        if (text.charCodeAt(i) !== 0x3a) {
          fail();
        }
        i++;
        record[key] = read(depth + 1);
        skip();
        const end = text.charCodeAt(i);
        if (end === 0x7d) {
          i++;
          return record;
        }
        if (end !== 0x2c) {
          fail();
        }
        i++;
      }
    }
    if (c === 0x5b) {
      i++;
      /** @type {any[]} */
      const array = [];
      skip();
      if (text.charCodeAt(i) === 0x5d) {
        i++;
        return array;
      }
      if (i >= length || text.charCodeAt(i) === 0x7d) {
        fail();
      }
      for (;;) {
        array.push(read(depth + 1));
        skip();
        const end = text.charCodeAt(i);
        if (end === 0x5d) {
          i++;
          return array;
        }
        if (i >= length || end === 0x7d) {
          fail();
        }
        if (array.length >= MAX_ARRAY_MEMBERS) {
          throw queueError("resource_limit", "JSON array exceeds 16384 members");
        }
        if (end !== 0x2c) {
          fail();
        }
        i++;
      }
    }
    if (text.startsWith("null", i)) {
      i += 4;
      return null;
    }
    if (text.startsWith("true", i)) {
      i += 4;
      return true;
    }
    if (text.startsWith("false", i)) {
      i += 5;
      return false;
    }
    NUMBER.lastIndex = i;
    const match = NUMBER.exec(text);
    if (!match) {
      return fail();
    }
    i += match[0].length;
    const number = Number(match[0]);
    if (!Number.isSafeInteger(number) || String(number) !== match[0]) {
      throw queueError("noncanonical_number", "use safe integer numbers or canonical decimal strings");
    }
    return number;
  };
  const value = read(0);
  skip();
  if (i !== length) {
    throw queueError("codec_invalid", "trailing JSON content");
  }
  return value;
}

const LONE_SURROGATE = /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/;

/**
 * Canonical text of value. strict also rejects null beyond the nesting bound
 * (the decoding profile); otherwise only non-null values count (typed validation).
 * @param {any} value
 * @param {number} depth
 * @param {boolean} strict
 * @param {boolean} validate
 * @returns {string}
 */
function encode(value, depth, strict, validate) {
  if (validate && depth > MAX_DEPTH && (strict || (value !== null && value !== undefined))) {
    throw queueError("resource_limit", "JSON nesting exceeds 64");
  }
  if (value === null || value === undefined) {
    return "null";
  }
  switch (typeof value) {
    case "string":
      if (validate && LONE_SURROGATE.test(value)) {
        throw queueError("invalid_utf8", "JSON must be valid UTF-8");
      }
      return JSON.stringify(value);
    case "boolean":
      return value ? "true" : "false";
    case "number":
      if (validate && (!Number.isSafeInteger(value) || Object.is(value, -0))) {
        throw queueError("noncanonical_number", "typed numbers must be finite safe integers without negative zero");
      }
      return String(value);
    case "object":
      break;
    default:
      throw queueError("codec_invalid", `unsupported JSON value of type ${typeof value}`);
  }
  if (Array.isArray(value)) {
    if (validate && value.length > MAX_ARRAY_MEMBERS) {
      throw queueError("resource_limit", "JSON array exceeds 16384 members");
    }
    let out = "[";
    for (let index = 0; index < value.length; index++) {
      if (index > 0) {
        out += ",";
      }
      out += encode(value[index], depth + 1, strict, validate);
    }
    return out + "]";
  }
  const prototype = Object.getPrototypeOf(value);
  if (prototype !== Object.prototype && prototype !== null) {
    throw queueError("codec_invalid", "expected JSON data");
  }
  const record = value;
  let out = "{";
  let first = true;
  for (const key of sortedKeys(record)) {
    const member = record[key];
    if (member === undefined) {
      continue;
    }
    if (validate && LONE_SURROGATE.test(key)) {
      throw queueError("invalid_utf8", "JSON must be valid UTF-8");
    }
    out += `${first ? "" : ","}${JSON.stringify(key)}:${encode(member, depth + 1, strict, validate)}`;
    first = false;
  }
  return out + "}";
}

/**
 * Compact JSON without HTML escaping, object keys in UTF-8 byte order and
 * U+2028/U+2029 raw (Go MarshalJSON); no validation.
 * @param {unknown} value
 * @returns {string}
 */
function marshalJSON(value) {
  return encode(value, 0, false, false);
}

const GO_ESCAPED = /[<>&\u2028\u2029]/g;

/**
 * JSON for another process exactly as Go json.Marshal writes it: members in
 * the order given (struct order; callers sort map keys), and <, >, &,
 * U+2028, U+2029 escaped as \uXXXX.
 * @param {unknown} value
 * @returns {string}
 */
function goJSON(value) {
  return JSON.stringify(value).replace(GO_ESCAPED, char => `\\u${char.charCodeAt(0).toString(16).padStart(4, "0")}`);
}

/**
 * Canonical encoding of a JSON value (Go CanonicalGeneric).
 * @param {unknown} value
 * @returns {string}
 */
function canonicalGeneric(value) {
  return encode(value, 0, false, true);
}

/**
 * Canonical encoding of JSON text under the integer-only profile (Go Canonical).
 * @param {Buffer | Uint8Array | string} data
 * @returns {string}
 */
function canonical(data) {
  return canonicalGeneric(decodeStrict(data));
}

/**
 * Canonical encoding of a typed value: members whose value is undefined are
 * absent (Go omitempty), and the result satisfies the decoding profile (Go CanonicalValue).
 * @param {unknown} value
 * @returns {string}
 */
function canonicalValue(value) {
  return encode(value, 0, true, true);
}

/**
 * The strict generic representation of a typed value: a deep copy with
 * null-prototype objects and no undefined members (Go GenericValue).
 * @param {unknown} value
 * @returns {any}
 */
function genericValue(value) {
  return decodeStrict(canonicalValue(value));
}

/**
 * Hex SHA-256 of data.
 * @param {Buffer | Uint8Array | string} data
 * @returns {string}
 */
function hashBytes(data) {
  return createHash("sha256").update(data).digest("hex");
}

/**
 * Hex SHA-256 of the UTF-8 bytes of text.
 * @param {string} text
 * @returns {string}
 */
function sha256Text(text) {
  return hashBytes(Buffer.from(text, "utf8"));
}

/**
 * Binds a Work identity to its graph and node key.
 * @param {string} graphId
 * @param {string} nodeKey
 * @returns {string}
 */
function nodeId(graphId, nodeKey) {
  return hashBytes(Buffer.from(marshalJSON({ graph_id: graphId, node_key: nodeKey }), "utf8"));
}

module.exports = {
  MAX_SAFE_INTEGER: LIMITS.maxSafeInteger,
  InputError,
  WorkQueueError,
  plainError,
  queueError,
  errorCode,
  utf8Compare,
  sortedStrings,
  sortedKeys,
  utf8Length,
  decodeStrict,
  marshalJSON,
  goJSON,
  canonicalGeneric,
  canonical,
  canonicalValue,
  genericValue,
  hashBytes,
  sha256Text,
  nodeId,
};
