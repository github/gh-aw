// @ts-check

const { isDeepStrictEqual } = require("node:util");
const { sourceInventoryIssue } = require("./grader_session.cjs");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} SessionLookups */

const AUDIT_PATHS = new Set(["sandbox/firewall/logs/audit.jsonl", "sandbox/firewall/audit/audit.jsonl"]);
// AWF's audit_jsonl emits bare Squid %Ss tags, not the %Ss:%Sh of access.log.
const ALLOWED = new Set(["TCP_TUNNEL", "TCP_MISS", "TCP_HIT", "TCP_MEM_HIT", "TCP_REFRESH_HIT", "TCP_REFRESH_MODIFIED"]);

/** @param {string} reason @param {string} message */
function unavailable(reason, message) {
  return { value: null, diagnostics: { reason }, message };
}

/** @param {SessionLookups} lookups */
function networkDenialCount(lookups) {
  const access = lookups.eventsOfSource("firewall", "agent", AUDIT_PATHS);
  const issue = sourceInventoryIssue(lookups, "firewall", "agent", AUDIT_PATHS, access);
  if (issue) return unavailable("inconsistent_capture", issue);
  if (!access.length) return unavailable("missing_access", "No protected agent-phase AWF audit access records.");
  if (access.some(event => event.type !== "firewall.http_access")) return unavailable("malformed_audit", "The protected audit stream contains an unrecognized record.");
  const path = access[0].provenance.path;
  if (access.some(event => event.provenance.path !== path)) return unavailable("multiple_streams", "Access records identify more than one protected audit stream.");

  const records = new Map();
  let allowed = 0;
  let denied = 0;
  let ignored = 0;
  for (const event of access) {
    const { index } = event.provenance;
    if (!Number.isSafeInteger(index) || index < 0) return unavailable("missing_coordinate", "A protected access record has no usable source index.");
    // A coordinate names one normalized source record. Equal payloads at *different*
    // indices are separate observations, even at the same time and destination.
    const previous = records.get(index);
    if (previous) {
      if (!isDeepStrictEqual(previous, event)) return unavailable("conflicting_coordinate", "Different audit records claim the same source index.");
      continue;
    }
    records.set(index, event);
    // Host and method are optional in the projection. Neither can override the recorded decision.
    const { decision } = event.data;
    if (decision === "TCP_DENIED") denied++;
    else if (typeof decision === "string" && ALLOWED.has(decision)) allowed++;
    else if (decision === "NONE" || decision === "NONE_NONE") ignored++;
    else return unavailable("unrecognized_decision", "An audit request lacks a recognized Squid access decision.");
  }

  if (allowed + denied === 0) return unavailable("no_decisions", "The protected audit stream contains no applicable access decisions.");
  return { value: denied, diagnostics: { allowedRecords: allowed, deniedRecords: denied, ignoredRecords: ignored } };
}

/** @param {SessionLookups} lookups */
function analyzeEnforcementEvidence(lookups) {
  return { "network-denial-count": networkDenialCount(lookups) };
}

module.exports = { analyzeEnforcementEvidence };
