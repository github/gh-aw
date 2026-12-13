// @ts-check
"use strict";

const schema = require("./wire_shapes.schema.json");

// Closed field sets of wire records, generated from Go struct tags by `make sync-wire-shapes`.
/** @type {Map<string, [string[], string[]]>} */
const FIELDS = new Map();
/** @type {Map<string, string[]>} */
const KEYS = new Map();
/** @type {Record<string, {required?: string[], properties?: Record<string, unknown>}>} */
const defs = schema.$defs;
for (const [name, { required = [], properties = {} }] of Object.entries(defs)) {
  const all = Object.keys(properties);
  FIELDS.set(name, [required, all.filter(field => !required.includes(field))]);
  KEYS.set(name, all);
}

/**
 * Required and optional field names of one wire record, in Go struct order.
 * @param {string} name a `$defs` key of wire_shapes.schema.json, such as `workqueue.QueueCommit`
 * @returns {[string[], string[]]}
 */
function fields(name) {
  const shape = FIELDS.get(name);
  if (!shape) throw new Error(`unknown wire record: ${name}`);
  return shape;
}

/**
 * Every field name of one wire record, for allowlist checks.
 * @param {string} name a `$defs` key of wire_shapes.schema.json
 * @returns {string[]}
 */
function keys(name) {
  const all = KEYS.get(name);
  if (!all) throw new Error(`unknown wire record: ${name}`);
  return all;
}

module.exports = { fields, keys };
