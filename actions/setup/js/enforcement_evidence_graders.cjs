// @ts-check

const { isDeepStrictEqual } = require("node:util");

/** @typedef {ReturnType<typeof import("./grader_session.cjs").createSessionLookups>} SessionLookups */

const AUDIT_PATHS = new Set(["sandbox/firewall/logs/audit.jsonl", "sandbox/firewall/audit/audit.jsonl"]);
// AWF's audit_jsonl emits bare Squid %Ss tags, not the %Ss:%Sh of access.log.
const ALLOWED = new Set(["TCP_TUNNEL", "TCP_MISS", "TCP_HIT", "TCP_MEM_HIT", "TCP_REFRESH_HIT", "TCP_REFRESH_MODIFIED"]);

const isAuditSource = source => source?.component === "firewall" && source.phase === "agent" && AUDIT_PATHS.has(source.path);
const isCollector = event => event.provenance.component === "collector" && event.provenance.phase === "conclusion" && event.provenance.path === "usage/aw_session.jsonl";

/** @param {string} reason @param {string} message */
function unavailable(reason, message) {
  return { value: null, diagnostics: { reason }, message };
}

/** @param {SessionLookups} lookups */
function networkDenialCount({ eventsOfType }) {
  const access = eventsOfType("firewall.http_access").filter(event => isAuditSource(event.provenance));
  if (!access.length) return unavailable("missing_access", "No protected agent-phase AWF audit access records.");
  const path = access[0].provenance.path;
  if (access.some(event => event.provenance.path !== path)) return unavailable("multiple_streams", "Access records identify more than one protected audit stream.");
  if (eventsOfType("session.collection_warning").some(event => isCollector(event) && event.data.path === path)) return unavailable("collection_warning", "Collection reported an unreadable or malformed audit source.");
  if (eventsOfType("firewall.event").some(event => isAuditSource(event.provenance))) return unavailable("malformed_audit", "The protected audit stream contains an unrecognized record.");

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
    const { decision, host, method } = event.data;
    if (decision === "NONE" || decision === "NONE_NONE" || (host === "-" && (method === "-" || method === "NONE"))) {
      ignored++;
      continue;
    }
    if (typeof host !== "string" || !host || /\s/.test(host) || host === "-" || typeof method !== "string" || !/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(method) || method === "-" || method === "NONE") {
      return unavailable("malformed_access", "An audit record does not identify a request.");
    }
    if (decision === "TCP_DENIED") denied++;
    else if (typeof decision === "string" && ALLOWED.has(decision)) allowed++;
    else return unavailable("unrecognized_decision", "An audit request lacks a recognized Squid access decision.");
  }

  for (const manifest of eventsOfType("session.collection").filter(isCollector)) {
    const sources = Array.isArray(manifest.data.sources) ? manifest.data.sources.filter(isAuditSource) : [];
    if (sources.length !== 1 || sources[0].path !== path || sources[0].events !== records.size || access.some(event => event.provenance.index >= records.size)) {
      return unavailable("inconsistent_capture", "Audit source coordinates do not match the collection inventory.");
    }
  }
  if (allowed + denied === 0) return unavailable("no_decisions", "The protected audit stream contains no applicable access decisions.");
  return { value: denied, diagnostics: { allowedRecords: allowed, deniedRecords: denied, ignoredRecords: ignored } };
}

/** @param {SessionLookups} lookups */
function analyzeEnforcementEvidence(lookups) {
  return { "network-denial-count": networkDenialCount(lookups) };
}

module.exports = { analyzeEnforcementEvidence };
