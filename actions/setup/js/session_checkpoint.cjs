// @ts-check
"use strict";

/** @param {any} event @returns {boolean} */
function isCollectorSessionCheckpoint(event) {
  return event?.type === "session.checkpoint" && event.provenance?.component === "collector" && event.provenance?.phase === "conclusion" && event.provenance?.path === "usage/aw_session.jsonl";
}

/** @param {any} event @returns {boolean} */
function isLegacyAgyCheckpoint(event) {
  return (
    event?.type === "session.checkpoint" &&
    event.provenance?.component === "agent" &&
    event.provenance?.phase === "agent" &&
    event.provenance?.path === "agent-stdio.log" &&
    isLegacyAgyCheckpointData(event)
  );
}

/** @param {any} event @returns {boolean} */
function isLegacyAgyCheckpointData(event) {
  return event?.data && typeof event.data === "object" && !Array.isArray(event.data) && (Object.keys(event.data).length === 0 || event.data.step_type === "checkpoint");
}

/** @param {any} event @returns {any} */
function migrateLegacyAgyCheckpointEvent(event) {
  return isLegacyAgyCheckpoint(event) ? { ...event, type: "agy.checkpoint" } : event;
}

/** @param {string | Buffer} content @returns {string | Buffer} */
function migrateLegacyAgyCheckpointJsonl(content) {
  const text = typeof content === "string" ? content : content.toString("utf8");
  const lines = text.match(/[^\n]*\n|[^\n]+$/g) ?? [];
  const events = [];
  const parsed = [];
  for (const line of lines) {
    const body = line.endsWith("\n") ? line.slice(0, -1) : line;
    if (!body.trim()) {
      parsed.push(undefined);
      continue;
    }
    try {
      const event = JSON.parse(body);
      parsed.push(event);
      events.push(event);
    } catch {
      return content;
    }
  }
  if (!events.some(isLegacyAgyCheckpoint)) return content;
  const migrated = lines.map((line, lineIndex) => {
    const event = parsed[lineIndex];
    if (!event) return line;
    if (!isLegacyAgyCheckpoint(event)) return line;
    const ending = line.endsWith("\n") ? "\n" : "";
    return JSON.stringify({ ...event, type: "agy.checkpoint" }) + ending;
  });
  const result = migrated.join("");
  return typeof content === "string" ? result : Buffer.from(result, "utf8");
}

module.exports = { isCollectorSessionCheckpoint, isLegacyAgyCheckpoint, isLegacyAgyCheckpointData, migrateLegacyAgyCheckpointEvent, migrateLegacyAgyCheckpointJsonl };
