import { describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { analyzeEnforcementEvidence } from "./enforcement_evidence_graders.cjs";
import { createSessionLookups } from "./grader_session.cjs";
import { collectUnifiedSession, mergeSessionSources, normalizeRuntimeEvent } from "./unified_session.cjs";
import { serializeSessionArtifact } from "./session_artifact.cjs";

const primary = "sandbox/firewall/logs/audit.jsonl";
const replica = "sandbox/firewall/audit/audit.jsonl";
const legacy = "sandbox/firewall-audit-logs/audit.jsonl";
const grade = events => analyzeEnforcementEvidence(createSessionLookups(events))["network-denial-count"];
const raw = (decision, fields = {}) => ({ event: "http_access", timestamp: "2026-11-01T10:00:00.000Z", host: "docs.example:443", method: "CONNECT", decision, ...fields });
const access = (index, decision, fields = {}, source = {}) => ({
  type: "firewall.http_access",
  data: { host: "docs.example:443", method: "CONNECT", decision, ...fields },
  provenance: { component: "firewall", phase: "agent", path: primary, index, ...source },
});

describe("network-denial-count", () => {
  it("counts source records, not destinations, requests across gates, or HTTP errors", () => {
    const rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-decision-fixture-"));
    const write = (name, rows) => {
      const file = path.join(rootDir, name);
      fs.mkdirSync(path.dirname(file), { recursive: true });
      fs.writeFileSync(file, rows.map(row => JSON.stringify(row)).join("\n") + "\n");
    };
    try {
      write(primary, [raw("TCP_DENIED", { status: 200 }), raw("TCP_DENIED", { status: 200 }), raw("TCP_TUNNEL", { status: 403 }), raw("NONE_NONE", { host: "-", method: "-", status: 0 })]);
      for (const name of [replica, legacy, "threat-detection/" + primary, "sandbox/firewall/logs/api-proxy-logs/events.jsonl"]) write(name, [raw("TCP_DENIED")]);
      const { events, maskedValues } = collectUnifiedSession({ rootDir });
      const session = serializeSessionArtifact(events, maskedValues)
        .trim()
        .split("\n")
        .map(line => JSON.parse(line));
      const replay = session.find(event => event.provenance.path === primary && event.provenance.index === 0);
      expect(grade([...session, structuredClone(replay)])).toMatchObject({ value: 2, diagnostics: { allowedRecords: 1, deniedRecords: 2, ignoredRecords: 1 } });
      fs.appendFileSync(path.join(rootDir, primary), "not json\n");
      expect(grade(collectUnifiedSession({ rootDir, warn: () => {} }).events)).toMatchObject({ value: null, diagnostics: { reason: "inconsistent_capture" } });
    } finally {
      fs.rmSync(rootDir, { recursive: true, force: true });
    }
  });

  it("returns zero only for observed recognized allows and excludes non-decisions", () => {
    const allowed = ["TCP_TUNNEL", "TCP_MISS", "TCP_HIT", "TCP_MEM_HIT", "TCP_REFRESH_HIT", "TCP_REFRESH_MODIFIED"];
    const rows = allowed.map((decision, index) => access(index, decision, { status: 403 }, { path: replica }));
    expect(grade(rows)).toMatchObject({ value: 0, diagnostics: { allowedRecords: allowed.length } });
    expect(grade([access(0, "NONE", { method: "-", host: "-" }), access(1, "NONE_NONE")]).value).toBeNull();
    expect(grade([]).value).toBeNull();
  });

  it("counts explicit denials even when the producer omits the method or writes placeholders", () => {
    const records = [raw("TCP_TUNNEL"), { ts: 1790899201.25, host: "example.com", decision: "TCP_DENIED", status: 403, extra: false }, raw("TCP_DENIED", { host: "-", method: "-" }), raw("NONE_NONE", { host: "-", method: "-" })];
    const session = mergeSessionSources([{ component: "firewall", phase: "agent", path: replica, timestampUnit: "seconds", events: records.map(record => normalizeRuntimeEvent("firewall", record, replica)) }]);
    expect(grade(session)).toMatchObject({ value: 2, diagnostics: { allowedRecords: 1, deniedRecords: 2, ignoredRecords: 1 } });
  });

  it("does not accept detector, native agent, legacy, or lookalike paths as protected evidence", () => {
    const spoof = access(0, "TCP_DENIED", {}, { component: "agent", native: { component: "firewall", path: primary } });
    const rows = [
      spoof,
      access(0, "TCP_DENIED", {}, { phase: "detection" }),
      ...[legacy, "firewall-logs/audit.jsonl", "sandbox/firewall/logs/other/audit.jsonl", "threat-detection/" + primary, ""].map(path => access(0, "TCP_DENIED", {}, { path })),
      { type: "detection.result", data: { decision: "TCP_DENIED" }, provenance: { component: "detection", phase: "detection", path: "detection.json", index: 0 } },
    ];
    expect(grade(rows).value).toBeNull();
    expect(grade([...rows, access(0, "TCP_TUNNEL")]).value).toBe(0);
  });

  it.each([undefined, null, "DENY", "TCP_DENIED_UNKNOWN", "TCP_TUNNEL_UNKNOWN", "TCP_DENIED:HIER_NONE", {}])("withholds the count for a missing or unrecognized decision %j even alongside an allow", decision => {
    expect(grade([access(0, "TCP_TUNNEL"), access(1, decision, { status: 403 })]).value).toBeNull();
  });

  it("rejects malformed, conflicting or ambiguous coordinates instead of guessing", () => {
    for (const index of [undefined, -1, 0.5, "0", Number.MAX_SAFE_INTEGER + 1]) expect(grade([access(index, "TCP_DENIED")]).value).toBeNull();
    const first = access(0, "TCP_DENIED");
    for (const conflicting of [access(0, "TCP_TUNNEL"), access(0, "TCP_DENIED", { host: "other.example" }), access(1, "TCP_DENIED", {}, { path: replica })]) {
      expect(grade([first, conflicting]).value).toBeNull();
      expect(grade([conflicting, first]).value).toBeNull();
    }
  });

  it("does not grade a capture missing records named by its collector", () => {
    const inventory = {
      type: "session.collection",
      data: { sources: [{ component: "firewall", phase: "agent", path: primary, events: 2 }] },
      provenance: { component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl", index: 1 },
    };
    expect(grade([inventory, access(0, "TCP_TUNNEL")]).value).toBeNull();
    expect(grade([inventory, access(0, "TCP_TUNNEL"), access(2, "TCP_TUNNEL")]).value).toBeNull();
  });

  it("does not filter away unexpected projected types at an audit coordinate", () => {
    const allow = access(0, "TCP_TUNNEL");
    const other = { ...allow, type: "firewall.steering", data: { threshold: 80 } };
    expect(grade([allow, other]).value).toBeNull();
  });
});
