import { describe, expect, it, vi } from "vitest";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const require = createRequire(import.meta.url);
const { analyzeRequestEvidence } = require("./request_evidence_graders.cjs");
const { createSessionLookups } = require("./grader_session.cjs");
const { collectUnifiedSession, normalizeRuntimeEvent } = require("./unified_session.cjs");
const { normalizeUnifiedSessionEvent } = require("./unified_session_payload.cjs");
const { iterateJsonl, readJsonlFile } = require("./jsonl_helpers.cjs");
const { serializeSessionArtifact } = require("./session_artifact.cjs");

const GOLDENS = path.join(__dirname, "../../../pkg/cli/testdata/model_routing_golden");
const LOG = "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl";
const AUDIT = "sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl";
const provenance = { component: "firewall", phase: "agent", path: LOG, index: 0 };
const coverage = "token-accounting-coverage";
const peak = "peak-context-input-tokens";
const share = "subagent-token-ratio";
const calls = "model-routing-call-count";
const routing = "model-routing-input-token-ratio";

function row(id, input, output, purpose = "agent", usage = {}) {
  const callerSource = purpose === "routing_classification" ? "awf" : "caller_header";
  return { type: "firewall.token_usage", provenance, data: { requestId: id, purpose, callerSource, usage: { inputTokens: input, outputTokens: output, inputTokensIncludeCache: true, ...usage } } };
}
const grade = events => analyzeRequestEvidence(createSessionLookups(events));
const values = results => Object.fromEntries(Object.entries(results).map(([id, result]) => [id, result.value]));

function collected(lines) {
  const rootDir = fs.mkdtempSync(path.join(os.tmpdir(), "request-evidence-"));
  try {
    const file = path.join(rootDir, LOG);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, `${lines.join("\n")}\n`);
    return collectUnifiedSession({ rootDir, warn: vi.fn() }).events;
  } finally {
    fs.rmSync(rootDir, { recursive: true, force: true });
  }
}

describe("protected request evidence", () => {
  it("counts logical input once per request, including child traffic but excluding the classifier from the subagent share", () => {
    const main = row("main", 80, 10, "agent", { cacheReadInputTokens: 64, reasoningOutputTokens: 5, totalTokens: 9999 });
    const child = row("child", 3, 5, "subagent", { inputTokensIncludeCache: false, cacheReadInputTokens: 60, cacheCreationInputTokens: 7 });
    child.data.agentName = "researcher";
    const classifier = row("classifier", 10, 300, "routing_classification", { inputTokensIncludeCache: undefined, cacheReadInputTokens: 0, cacheCreationInputTokens: 0 });
    const mirror = { ...child, provenance: { ...provenance, path: AUDIT, index: 9 }, data: { ...child.data, aic: 100 } };
    const lookups = createSessionLookups([main, child, mirror, classifier]);
    const eventsOfSource = vi.spyOn(lookups, "eventsOfSource");
    const results = analyzeRequestEvidence(lookups);
    expect(eventsOfSource.mock.calls).toEqual([["firewall", "agent", new Set([LOG, AUDIT])]]);
    expect(values(results)).toEqual({ [coverage]: 1, [peak]: 80, [share]: 75 / 165, [calls]: 1, [routing]: 10 / 160 });
    expect(results[coverage].diagnostics).toMatchObject({ coveredRequests: 3, recordedRequests: 3, duplicateRows: 1 });
    expect(grade([classifier, mirror, main, child])).toEqual(results);
  });

  it("accepts only canonical protected evidence, never aliases, file suffixes, other phases, or native totals", () => {
    const main = row("main", 9, 2);
    const irrelevant = [
      { type: "usage.report", provenance: { ...provenance, component: "usage", path: "agent_usage.json" } },
      { type: "session.result", provenance: { ...provenance, component: "agent", path: "agent-session.jsonl" } },
      { type: "firewall.model_routing", provenance: { ...provenance, path: LOG.replace("token-usage.jsonl", "model-routing.jsonl") } },
      { provenance: { ...provenance, component: "agent" } },
      { provenance: { ...provenance, phase: "detection" } },
      { provenance: { ...provenance, phase: "evals" } },
      { provenance: { ...provenance, path: `copy/${LOG}` } },
      { provenance: { ...provenance, path: "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl" } },
      { provenance: { ...provenance, path: "sandbox/firewall/logs/api-proxy-logs/events.jsonl" } },
    ].map(fields => ({ ...row("other", 100, 100, "routing_classification"), ...fields }));
    expect(grade([...irrelevant, main])).toEqual(grade([main]));
    for (const result of Object.values(grade(irrelevant))) expect(result).toMatchObject({ value: null, message: expect.stringMatching(/No protected/) });
    expect(values(grade([{ ...main, provenance: { ...provenance, path: AUDIT } }]))).toEqual({ [peak]: 9, [coverage]: 1, [share]: 0, [calls]: 0, [routing]: 0 });
  });

  it.each([undefined, null, "", " ", " padded ", 0])("does not invent a denominator when a protected row has ambiguous identity (%j)", id => {
    const results = grade([row("ok", 4, 1), row(id, 4, 1)]);
    for (const result of Object.values(results)) expect(result).toMatchObject({ value: null, diagnostics: { recordedRequests: 1, unidentifiedRows: 1, reason: expect.stringMatching(/request ID/) } });
  });

  it.each([
    ["", "***", "mask"],
    ["request-", "request-***", "mask"],
    ["", "***REDACTED***", "secret"],
    ["request-", "request-***REDACTED***", "secret"],
  ])("rejects published ID collisions (%j becoming %j)", (prefix, maskedID, method) => {
    const masked = ["first-secret-value", "second-secret-value"];
    const events = masked.map(s => row(prefix + s, 9, 2));
    const published = [...iterateJsonl(serializeSessionArtifact(events, method === "mask" ? masked : [], { secretValues: method === "secret" ? masked : [] }))];
    expect(published.map(event => event.data.requestId)).toEqual([maskedID, maskedID]);
    expect(grade(events)[coverage].diagnostics.recordedRequests).toBe(2);
    for (const result of Object.values(grade(published))) expect(result).toMatchObject({ value: null, diagnostics: { unidentifiedRows: 2 } });
  });

  const valid = JSON.stringify({ event: "token_usage", request_id: "r1", input_tokens: 4, output_tokens: 1, cache_read_tokens: 0, cache_write_tokens: 0, purpose: "agent", caller_source: "caller_header" });

  it("fails closed on a real collector warning for a lost input line, but not a warning from another source", () => {
    const events = collected([valid, "not json"]);
    const warning = events.find(event => event.type === "session.collection_warning");
    expect(warning).toMatchObject({ data: { path: LOG, code: "malformed_jsonl", line: 2 }, provenance: { component: "collector", phase: "conclusion" } });
    for (const result of Object.values(grade(events))) expect(result).toMatchObject({ value: null, message: expect.stringMatching(/incomplete/i) });
    expect(grade(events.map(event => (event === warning ? { ...event, provenance: { ...event.provenance, component: "agent" } } : event)))[coverage].value).toBe(1);
  });

  it("rejects a truncated session even when all remaining request rows are valid", () => {
    const events = collected([valid, valid.replace("r1", "r2")]);
    expect(grade(events)[coverage].value).toBe(1);
    for (const result of Object.values(grade(events.filter(event => event.data.requestId !== "r2")))) expect(result).toMatchObject({ value: null, message: expect.stringMatching(/inventory/i) });
  });

  it.each([
    [{ request_id: "r2", input_tokens: 5 }, "firewall.event"],
    [{ event: "model_routing", request_id: "r2" }, "firewall.model_routing"],
  ])("rejects a non-usage object in the protected stream: %j", (object, normalizedType) => {
    const events = collected([valid, JSON.stringify(object)]);
    expect(events.filter(event => event.provenance.path === LOG).map(event => event.type)).toEqual(["firewall.token_usage", normalizedType]);
    for (const result of Object.values(grade(events))) expect(result).toMatchObject({ value: null, message: expect.stringMatching(/unexpected/i) });
  });

  it("invalidates only measurements that rely on the conflicting request field", () => {
    const first = row("one", 12, 4);
    const changedOutput = row("one", 12, 5);
    expect(values(grade([first, changedOutput, first]))).toEqual({ [coverage]: null, [peak]: 12, [share]: null, [calls]: 0, [routing]: 0 });
    const changedPurpose = row("one", 12, 4, "routing_classification");
    expect(values(grade([first, changedPurpose]))).toEqual({ [coverage]: 1, [peak]: 12, [share]: null, [calls]: null, [routing]: null });
    expect(values(grade([first, row("one", 13, 4)]))).toEqual({ [coverage]: null, [peak]: null, [share]: null, [calls]: 0, [routing]: null });
    const changedCache = row("one", 12, 4, "agent", { inputTokensIncludeCache: false, cacheReadInputTokens: 12, cacheCreationInputTokens: 0 });
    expect(values(grade([first, changedCache]))).toEqual({ [coverage]: 1, [peak]: null, [share]: null, [calls]: 0, [routing]: null });
  });

  it.each([undefined, null, "4", -1, 0.1, Number.MAX_SAFE_INTEGER + 1])("counts incomplete input (%j) in the denominator only", input => {
    const results = grade([row("failed", input, 1), row("ok", 4, 1)]);
    expect(values(results)).toEqual({ [coverage]: 0.5, [peak]: null, [share]: null, [calls]: 0, [routing]: null });
  });

  it("uses only the non-overflowed counters needed by each metric", () => {
    const child = row("child", 10, 2, "subagent", { overflowedTokens: ["cacheReadInputTokens", "reasoningOutputTokens", "totalTokens"] });
    const classifier = row("classifier", 5, 1, "routing_classification", { overflowedTokens: ["outputTokens"] });
    expect(values(grade([child, classifier]))).toEqual({ [coverage]: 0.5, [peak]: 10, [share]: 1, [calls]: 1, [routing]: 1 / 3 });
    expect(values(grade([row("overflow", 9, 1, "agent", { overflowedTokens: ["inputTokens"] })]))).toEqual({ [coverage]: 0, [peak]: null, [share]: null, [calls]: 0, [routing]: null });
  });

  it.each([
    { inputTokensIncludeCache: undefined, cacheCreationInputTokens: 0 },
    { inputTokensIncludeCache: undefined, cacheReadInputTokens: 2, cacheCreationInputTokens: 0 },
    { inputTokensIncludeCache: false, cacheReadInputTokens: 0 },
    { inputTokensIncludeCache: false, cacheReadInputTokens: 1, cacheCreationInputTokens: -1 },
    { inputTokensIncludeCache: false, cacheReadInputTokens: 1, cacheCreationInputTokens: 3, overflowedTokens: ["cacheReadInputTokens"] },
    { inputTokensIncludeCache: undefined, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, overflowedTokens: ["cacheCreationInputTokens"] },
    { inputTokensIncludeCache: false, cacheReadInputTokens: Number.MAX_SAFE_INTEGER, cacheCreationInputTokens: 0 },
  ])("rejects ambiguous, missing, invalid, or overflowed cache volume: %j", usage => {
    expect(values(grade([row("one", 5, 2, "agent", usage)]))).toEqual({ [coverage]: 1, [peak]: null, [share]: null, [calls]: 0, [routing]: null });
  });

  it("does not turn a zero denominator or an overflowed sum into a token share", () => {
    expect(values(grade([row("zero", 0, 0)]))).toEqual({ [coverage]: 1, [peak]: 0, [share]: null, [calls]: 0, [routing]: null });
    expect(values(grade([row("main", Number.MAX_SAFE_INTEGER, 0), row("child", 2, 0, "subagent")]))).toEqual({ [coverage]: 1, [peak]: Number.MAX_SAFE_INTEGER, [share]: null, [calls]: 0, [routing]: null });
  });

  it.each([
    [undefined, undefined],
    ["agent", undefined],
    ["agent", "awf"],
    ["routing_classification", "caller_header"],
    ["subagent", "awf"],
    ["supervisor", "caller_header"],
  ])("does not infer caller identity from other evidence for %j/%j", (purpose, callerSource) => {
    const request = row("unattributed", 5, 3);
    Object.assign(request.data, { purpose, callerSource, agentName: "child", xInitiator: "agent", model: "router" });
    expect(values(grade([request]))).toEqual({ [coverage]: 1, [peak]: 5, [share]: null, [calls]: null, [routing]: null });
  });

  it("gives equivalent Copilot and Codex proxy evidence identical grades through the real collector projection", () => {
    // Both captured classifier rows have 802 input tokens, explicit zero caches,
    // valid output and no caller_source. They predate AWF caller attribution.
    const project = name => {
      const file = path.join(GOLDENS, name, LOG);
      const [raw] = readJsonlFile(file, { strict: true });
      return { ...normalizeUnifiedSessionEvent(normalizeRuntimeEvent("firewall", raw, LOG)), provenance };
    };
    const codex = grade([project("codex-routed-provider-unavailable")]);
    expect(grade([project("copilot-routed-gpt-responses")])).toEqual(codex);
    expect(values(codex)).toEqual({ [coverage]: 1, [peak]: 802, [share]: null, [calls]: null, [routing]: null });
  });

  it.each([
    ["copilot-routed-gpt-responses", 5, null],
    ["copilot-sdk-claude-subagent-completions", 9, null],
    ["pi-claude-two-subagents", 9, null],
    ["claude-awf-selected-messages", 4, null],
    ["codex-routed-provider-unavailable", 2, 8742],
  ])("grades the unmodified normalized %s capture without borrowing native or correlated evidence", (name, count, peakInput) => {
    const results = grade([...readJsonlFile(path.join(GOLDENS, name, "usage/aw_session.jsonl"), { strict: true })]);
    expect(results[coverage].diagnostics).toMatchObject({ coveredRequests: count, recordedRequests: count });
    expect(values(results)).toEqual({ [coverage]: 1, [peak]: peakInput, [share]: null, [calls]: null, [routing]: null });
  });
});
