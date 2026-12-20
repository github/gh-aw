// @ts-check
"use strict";

// Wire schema of work queue protocol v6, read from the file generated from
// specs/work-queue/protocol.tsp. Mirrors pkg/workqueue/protocol/fields.go and
// schema_generated.go.

const schema = require("./work_queue_schema_generated.json");

/** Protocol version of every ledger commit. */
const VERSION = schema.version;
/** Name of the ledger file on the queue branch. */
const FILE_NAME = schema.fileName;
/** Default queue branch. */
const DEFAULT_BRANCH = schema.defaultBranch;

/** Protocol v6 bounds. They are constants of the wire format, never Policy. */
const LIMITS = Object.freeze({ ...schema.limits });

/**
 * Closed string unions in their declared order (error messages list them).
 * @type {Readonly<Record<string, readonly string[]>>}
 */
const ENUMS = Object.freeze(Object.fromEntries(Object.entries(schema.enums).map(([name, values]) => [name, Object.freeze([...values])])));

/** @type {Record<string, {required: string[], optional: string[]}>} */
const records = schema.records;

/**
 * Closed field sets of one wire record, in declaration order.
 * @param {string} name a record name, e.g. "WorkDefinition"
 * @returns {{required: string[], optional: string[]}}
 */
function fields(name) {
  if (!Object.hasOwn(records, name)) {
    throw new Error(`unknown work queue record ${name}`);
  }
  const record = records[name];
  return { required: [...record.required], optional: [...record.optional] };
}

module.exports = { VERSION, FILE_NAME, DEFAULT_BRANCH, LIMITS, ENUMS, fields };
