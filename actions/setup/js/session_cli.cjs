// @ts-check

const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");
const fs = require("fs");
const { isSessionEvent } = require("./agent_session.cjs");
const { collectUnifiedSession, parseEngineSession } = require("./unified_session.cjs");
const { serializeSessionArtifact, inspectSessionCheckpoint } = require("./session_artifact.cjs");
const { generateCopilotCliStyleSummary } = require("./log_parser_shared.cjs");
const { validateSessionFileHeader } = require("./unified_session_render.cjs");
const { normalizeEngineLogEntries, normalizeEngineSessionEvents, parseBehaviorLog } = require("./engine_log_parser.cjs");
const { normalizeUnifiedSessionEvent } = require("./unified_session_payload.cjs");
const { isCollectorSessionCheckpoint, migrateLegacyAgyCheckpointJsonl } = require("./session_checkpoint.cjs");

class UnrecognizedSessionError extends Error {
  constructor() {
    super("No recognizable agent session found in the agent artifact");
    this.name = "UnrecognizedSessionError";
  }
}

/** @param {string | number} inputPath @returns {Buffer} */
function readSessionInput(inputPath) {
  try {
    return fs.readFileSync(inputPath);
  } catch (error) {
    throw new Error(`Failed to read session input ${inputPath}`, { cause: error });
  }
}

/**
 * CLI adapter for the same parsers and renderers used by workflow summaries.
 * Diagnostics go to stderr; stdout contains only the requested session text.
 * @param {string[]} args
 * @param {Buffer} [input]
 * @returns {string}
 */
function sessionCLI(args, input) {
  const [mode, inputPath, engine, customParser] = args;
  if (mode === "inspect-checkpoint") {
    if (!input) throw new Error("inspect-checkpoint requires session input");
    return JSON.stringify(inspectSessionCheckpoint(input));
  }
  if (!inputPath) throw new Error("A session input path is required");
  if (mode === "reconstruct") {
    const { events, maskedValues } = collectUnifiedSession({
      rootDir: inputPath,
      ...(engine ? { engine } : {}),
      warn: message => console.error(message),
    });
    if (!events.some(event => event.provenance?.component === "agent" || event.type === "agent.execution")) throw new UnrecognizedSessionError();
    return serializeSessionArtifact(events, maskedValues, { checkpoint: true });
  }
  if (mode === "markdown" || mode === "normalize" || mode === "normalize-indexed") {
    const bytes = readSessionInput(inputPath);
    const integrity = inspectSessionCheckpoint(bytes);
    if (integrity.status === "invalid") throw new Error(`Invalid unified session: ${integrity.reason}`);
    const content = migrateLegacyAgyCheckpointJsonl(bytes);
    const events = [];
    for (const entry of iterateJsonlEvents(content.toString("utf8"))) {
      if (entry.type === "invalid") {
        if (entry.reason === "blank") continue;
        throw new Error(`Malformed session JSONL at record ${events.length + 1}`, { cause: entry.error });
      }
      if (!isSessionEvent(entry.value)) throw new Error(`Invalid session event at record ${events.length + 1}`);
      events.push(entry.value);
    }
    validateSessionFileHeader(events);
    if (mode === "normalize" || mode === "normalize-indexed") {
      const activity = integrity.status === "valid" ? events.filter(event => !isCollectorSessionCheckpoint(event)) : events;
      // A Pi dispatch can emit several events with the same native provenance.
      // Carry the published array position through the adapter's deep copies.
      if (mode === "normalize-indexed") {
        for (const [index, event] of activity.entries()) {
          event.provenance = { ...event.provenance, publishedIndex: index };
        }
      }
      const normalized = normalizeEngineSessionEvents(activity, engine ?? "custom", event => ({ ...normalizeUnifiedSessionEvent(event), provenance: event.provenance }));
      if (mode === "normalize-indexed") {
        const indices = normalized.map(event => {
          const index = event.provenance?.publishedIndex;
          if (!Number.isSafeInteger(index) || index < 0 || index >= activity.length) throw new Error("Missing published session index");
          delete event.provenance.publishedIndex;
          return index;
        });
        return JSON.stringify({ indices, eventCount: events.length, content: serializeSessionArtifact(normalized) });
      }
      if (normalized === activity && content === bytes) return bytes.toString("utf8");
      return serializeSessionArtifact(normalized, [], { checkpoint: true });
    }
    return generateCopilotCliStyleSummary(events) + "\n";
  }
  if (mode === "agent-markdown") {
    if (!engine) throw new Error("An engine is required to parse an agent log");
    if (customParser) {
      if (customParser !== "behavior_log_parser.cjs") throw new Error("Invalid custom log parser");
      const content = readSessionInput(inputPath).toString("utf8");
      const parsed = parseBehaviorLog(content, engine) ?? require("./" + customParser).parseLog(content);
      if (typeof parsed === "string") return parsed + "\n";
      if (Array.isArray(parsed?.mcpFailures) && parsed.mcpFailures.length > 0) {
        throw new Error(`MCP server(s) failed to launch: ${parsed.mcpFailures.join(", ")}`);
      }
      if (parsed?.maxTurnsHit) throw new Error("Agent execution stopped: max-turns limit reached");
      if (Array.isArray(parsed?.logEntries) && parsed.logEntries.length > 0) {
        return generateCopilotCliStyleSummary(normalizeEngineLogEntries(parsed.logEntries, engine)) + "\n";
      }
      if (typeof parsed?.markdown === "string") return parsed.markdown + "\n";
      return generateCopilotCliStyleSummary(parsed?.logEntries ?? []) + "\n";
    }
    return generateCopilotCliStyleSummary(parseEngineSession(readSessionInput(inputPath).toString("utf8"), engine)) + "\n";
  }
  throw new Error(`Unsupported session CLI mode: ${mode}`);
}

/** Go bridge. @param {{args: string[], input_path?: string}} request @returns {Promise<{output: string}>} */
async function run(request) {
  const input = request.input_path ? readSessionInput(request.input_path) : undefined;
  return { output: sessionCLI(request.args, input) };
}

module.exports = { sessionCLI, run, UnrecognizedSessionError };
