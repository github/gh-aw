// @ts-check

const { ERR_VALIDATION } = require("./error_codes.cjs");

/** @param {string} value */
function serializeString(value) {
  // In Unicode mode this range matches only unpaired surrogates.
  if (/[\uD800-\uDFFF]/u.test(value)) throw new Error(`${ERR_VALIDATION}: Session JSON contains an unpaired Unicode surrogate`);
  return JSON.stringify(value);
}

/**
 * Serialize a decoded session value using RFC 8785. Undefined optional object
 * fields are omitted, and undefined array entries keep their position as null.
 * @param {unknown} value
 * @returns {string}
 */
function canonicalSessionJSON(value) {
  if (value === null || typeof value === "boolean") return JSON.stringify(value);
  if (typeof value === "string") return serializeString(value);
  if (typeof value === "number") {
    if (!Number.isFinite(value)) throw new Error(`${ERR_VALIDATION}: Session JSON contains a non-finite number`);
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return "[" + Array.from(value, item => canonicalSessionJSON(item ?? null)).join(",") + "]";
  }
  if (typeof value === "object" && value) {
    const record = /** @type {Record<string, unknown>} */ value;
    // Emit keys directly: JSON.stringify would reorder integer-like keys.
    const members = Object.keys(record)
      .sort()
      .filter(key => record[key] !== undefined)
      .map(key => `${serializeString(key)}:${canonicalSessionJSON(record[key])}`);
    return "{" + members.join(",") + "}";
  }
  throw new Error(`${ERR_VALIDATION}: Unsupported session JSON value`);
}

module.exports = { canonicalSessionJSON };
