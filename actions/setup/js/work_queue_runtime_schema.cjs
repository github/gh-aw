// @ts-check
"use strict";

// Runtime schema of the work queue Actions runtime, read from the file
// generated from specs/work-queue/runtime.tsp. Mirrors
// pkg/workqueue/runtime_schema_generated.go.

const json = require("./work_queue_runtime_schema_generated.json");
const { schemaView } = require("./work_queue_schema.cjs");

const view = schemaView(json);

/**
 * Runtime patterns by name. A source that starts with the RE2 flag group `(?i)`
 * compiles with the `i` flag. Global matching builds
 * `new RegExp(PATTERNS.x, PATTERNS.x.flags + "g")` at the call site.
 * @type {Readonly<Record<string, RegExp>>}
 */
const PATTERNS = Object.freeze(Object.fromEntries(Object.entries(/** @type {Record<string, string>} */ json.patterns).map(([name, source]) => [name, source.startsWith("(?i)") ? new RegExp(source.slice(4), "i") : new RegExp(source)])));

module.exports = { ...view, PATTERNS };
