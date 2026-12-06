// @ts-check
const { iterateJsonlEvents } = require("../jsonl_helpers.cjs");

const fs = require("node:fs");
const path = require("node:path");
const { Ajv } = require("ajv");
const { validateSessionFileHeader } = require("../unified_session_render.cjs");
const { sessionOrderingEntries, sessionTimestampNs } = require("../unified_session_order.cjs");
const { inspectSessionCheckpoint } = require("../session_artifact.cjs");
const { isLegacyAgyCheckpoint, migrateLegacyAgyCheckpointJsonl } = require("../session_checkpoint.cjs");

const SCHEMA_DIRECTORY = path.resolve(__dirname, "../../../../docs/public/schemas");

/** @param {"agent" | "unified"} kind */
function createSessionValidator(kind) {
  const schema = JSON.parse(fs.readFileSync(path.join(SCHEMA_DIRECTORY, `${kind}-session.schema.json`), "utf8"));
  const ajv = new Ajv({ allErrors: true, strict: false, strictNumbers: true });
  ajv.addSchema(schema);
  return { array: ajv.getSchema(schema.$id), event: ajv.compile({ $ref: `${schema.$id}#/items` }), ajv };
}

/** @param {import("ajv").ErrorObject[] | null | undefined} errors */
function schemaDiagnostic(errors) {
  // Instance paths can contain private, source-supplied object keys.
  return [...new Set(errors?.map(error => `${error.schemaPath}: ${error.message}`) ?? ["Schema validation failed without diagnostics"])].join("; ");
}

/** @param {string | Buffer} content @param {"agent" | "unified"} kind @param {"json" | "jsonl"} format */
function validateSession(content, kind = "unified", format = "jsonl") {
  const bytes = content;
  const serialized = kind === "unified" && format === "jsonl" ? migrateLegacyAgyCheckpointJsonl(bytes) : bytes;
  const text = typeof serialized === "string" ? serialized : serialized.toString("utf8");
  const validators = createSessionValidator(kind);
  let events = [];
  if (format === "json") {
    let value;
    try {
      value = JSON.parse(text);
    } catch {
      throw new Error("Invalid session JSON");
    }
    if (!Array.isArray(value)) throw new Error("Session JSON must be an event array, not a wrapper");
    events = value;
    if (kind === "unified") events = events.map(event => (isLegacyAgyCheckpoint(event) ? { ...event, type: "agy.checkpoint" } : event));
  } else {
    if (kind === "unified" && !text.endsWith("\n")) throw new Error("Unified session JSONL must end with a newline");
    for (const entry of iterateJsonlEvents(text)) {
      const index = entry.lineNumber - 1;
      const line = entry.rawLine.replace(/\n$/, "");
      if (entry.type === "invalid") {
        if (entry.reason === "blank") {
          if (kind === "unified") throw new Error(`Blank unified session JSONL line ${index + 1}`);
          continue;
        }
        throw new Error(`Malformed session JSONL at line ${index + 1}`);
      }
      const event = entry.value;
      if (kind === "unified" && /\s/.test(line.replace(/"(?:[^"\\]|\\.)*"/g, ""))) throw new Error(`Unified session JSONL must use compact JSON at line ${index + 1}`);
      if (!validators.event(event)) throw new Error(`Invalid session event at line ${index + 1}: ${schemaDiagnostic(validators.event.errors)}`);
      events.push(event);
    }
  }
  if (!validators.array) throw new Error("Session array schema is unavailable");
  if (!validators.array(events)) throw new Error(`Invalid ${kind} session: ${schemaDiagnostic(validators.array.errors)}`);
  // Legacy Agy checkpoints are not collector checkpoints, despite sharing their original event type.
  if (kind === "unified") {
    if (format === "jsonl") {
      const integrity = inspectSessionCheckpoint(bytes);
      if (integrity.status === "invalid") throw new Error(`Invalid unified session: ${integrity.reason}`);
    }
    validateSessionFileHeader(events);
    const checkpoints = events.filter(event => event.type === "session.checkpoint");
    if (checkpoints.length > 1 || (checkpoints.length && (events.at(-1) !== checkpoints[0] || checkpoints[0].data.eventCount !== events.length - 1 || checkpoints[0].provenance.index !== checkpoints[0].data.eventCount)))
      throw new Error("Invalid final session checkpoint");
    const activity = events.filter(event => event.type !== "session.checkpoint");
    const sourceKey = source => JSON.stringify([source.component, source.phase, source.path]);
    const sources = new Map();
    const units = new Map(events.find(event => event.type === "session.collection" && event.provenance.component === "collector")?.data.sources?.map(source => [sourceKey(source), source.timestampUnit]) ?? []);
    for (const [index, event] of activity.entries()) {
      const sourcePath = event.provenance.path;
      if (!sourcePath || /^(?:[/\\]|[a-z]:)/i.test(sourcePath) || sourcePath.split(/[/\\]/).includes("..")) throw new Error(`Invalid relative provenance path at record ${index + 1}`);
      if (index === 0) continue;
      const key = sourceKey(event.provenance);
      let source = sources.get(key);
      if (!source) {
        const timestampUnit = units.get(key);
        const component = event.provenance.component;
        source = { component, timestampUnit: timestampUnit ?? (component === "otel" ? "nanoseconds" : "milliseconds"), useProvenanceTimestamp: timestampUnit === undefined && component !== "otel", events: [] };
        sources.set(key, source);
      }
      if (source.component !== "otel" && source.events.at(-1)?.provenance.index > event.provenance.index) throw new Error(`Unified session is not source ordered at record ${index + 1}`);
      source.events.push(event);
    }
    const ordered = sessionOrderingEntries(
      [...sources.values()].map(source => ({
        ...source,
        events: source.events.map(event => ({
          timestamp: source.useProvenanceTimestamp && !(typeof event.timestamp === "string" && sessionTimestampNs(event) !== undefined) ? event.provenance.timestampMs : (event.timestamp ?? event.provenance.timestampMs),
          event,
        })),
      }))
    );
    const keys = new Map(ordered.map(({ event, time }) => [event.event, time]));
    let previousTime;
    let unanchored = false;
    for (const [index, event] of activity.entries()) {
      if (index === 0) continue;
      const time = keys.get(event);
      if (time === undefined) unanchored = true;
      else {
        if (unanchored || (previousTime !== undefined && time < previousTime)) throw new Error(`Unified session is not timestamp ordered at record ${index + 1}`);
        previousTime = time;
      }
    }
  }
  return events.length;
}

/** @param {string[]} args */
function main(args) {
  const [kind, filename, format = filename?.endsWith(".json") ? "json" : "jsonl"] = args;
  if (args.length < 2 || args.length > 3 || !["agent", "unified"].includes(kind) || !["json", "jsonl"].includes(format)) {
    throw new Error("Usage: validate_session.cjs <agent|unified> <file> [json|jsonl]");
  }
  if (kind !== "agent" && kind !== "unified") throw new Error("Invalid session kind");
  if (format !== "json" && format !== "jsonl") throw new Error("Invalid session format");
  const count = validateSession(fs.readFileSync(filename), kind, format);
  process.stdout.write(`Valid ${kind} session: ${count} record(s)\n`);
}

if (require.main === module) {
  try {
    main(process.argv.slice(2));
  } catch (error) {
    // Report structural diagnostics only, never source payloads or parser errors.
    console.error(error instanceof Error ? error.message : String(error));
    process.exitCode = 1;
  }
}

module.exports = { validateSession, createSessionValidator, main };
