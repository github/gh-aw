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

/**
 * @typedef {object} SchemaView
 * @property {Readonly<Record<string, number>>} LIMITS bounds by name
 * @property {Readonly<Record<string, readonly string[]>>} ENUMS closed string unions in their declared order (error messages list them)
 * @property {(name: string) => {required: string[], optional: string[]}} fields closed field sets of one record, in declaration order
 */

/**
 * The bounds, enums and record field sets of a generated schema table.
 * @param {{limits: Record<string, number>, enums: Record<string, string[]>, records: Record<string, {required: string[], optional: string[]}>}} json
 * @returns {SchemaView}
 */
function schemaView(json) {
  const records = json.records;
  return {
    LIMITS: Object.freeze({ ...json.limits }),
    ENUMS: Object.freeze(Object.fromEntries(Object.entries(json.enums).map(([name, values]) => [name, Object.freeze([...values])]))),
    fields(name) {
      if (!Object.hasOwn(records, name)) {
        throw new Error(`unknown work queue record ${name}`);
      }
      const record = records[name];
      return { required: [...record.required], optional: [...record.optional] };
    },
  };
}

/** Protocol v6 bounds (LIMITS; constants of the wire format, never Policy), enums and wire records (fields("WorkDefinition")). */
const { LIMITS, ENUMS, fields } = schemaView(schema);

module.exports = { VERSION, FILE_NAME, DEFAULT_BRANCH, LIMITS, ENUMS, fields, schemaView };
