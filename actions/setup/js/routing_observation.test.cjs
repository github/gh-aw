import { afterEach, describe, expect, it } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { collectUnifiedSession, writeUnifiedSession } from "./unified_session.cjs";
import { validateSession } from "./scripts/validate_session.cjs";

const req = require;
const { routedRun, routingOutcome, summarizeAgentOutput, detectionVerdict } = req("./routing_observation.cjs");
const { sessionEvidence } = req("./routing_evidence.cjs");
const fixtures = req("./fixtures/routing_analytics_runs.cjs");
const { useModelOverrides } = req("./fixtures/model_overrides.cjs");
const { readJsonlFile } = req("./jsonl_helpers.cjs");

const PROXY_LOGS = "sandbox/firewall/logs/api-proxy-logs";
// Routed run 39147795806 created its required report, but a later check failed its agent job.
const FAILED_CHECK_RUN = fixtures.runDir("39147795806");
const { routed, unrouted, routedClaude } = fixtures.RUNS;

/** @param {string} dir @param {string} name */
const proxyRecords = (dir, name) => [...readJsonlFile(path.join(dir, PROXY_LOGS, name), { strict: true })];
/** @param {string} reason */
const skip = reason => ({ outcome: "skip", reason });

describe("routedRun", () => {
  // Run 39508154330 routed gpt-5.6-luna; its declared haiku-whoami sub-agent ran claude-haiku-4.5.
  const dir = fixtures.runDir(routed.id);
  const tokenUsage = proxyRecords(dir, "token-usage.jsonl");
  const routing = proxyRecords(dir, "model-routing.jsonl");
  const subAgentModels = fixtures.awInfo(routed.id).sub_agent_models;
  const mainRequest = tokenUsage.find(record => !record.purpose && record.model === "gpt-5.6-luna").request_id;

  it("matches when the main requests ran as selected beside a declared sub-agent", () => {
    expect(routedRun({ tokenUsage, routing, subAgentModels })).toEqual({ routed: true, started: true, pair: "match", statuses: [] });
  });

  it("reports the statuses AWF recorded for the agent's failed requests, not the classifier's", () => {
    const classifierRequest = tokenUsage.find(record => record.purpose === "routing_classification").request_id;
    const upstreamErrors = [
      { request_id: mainRequest, status: 429 },
      { request_id: classifierRequest, status: 503 },
      // A failed classifier call can leave no usage or routing record at all.
      { request_id: "classifier-without-records", status: 503 },
    ];
    expect(routedRun({ tokenUsage, routing, upstreamErrors, subAgentModels }).statuses).toEqual([429]);
  });

  it("reports attributed non-AWF 429 and 5xx statuses recorded on model-routing.jsonl", () => {
    const routingWithErrors = [
      { stage: "selection", provider: "copilot", wire_model: "gpt-5.6-luna" },
      { stage: "request", request_id: "clf-503", purpose: "routing_classification", routed: "as_selected", status: 503 },
      { stage: "request", request_id: "awf-429", routed: "as_selected", provider: "copilot", requested_model: "gpt-5.6-luna", error_source: "awf", status: 429 },
      { stage: "request", request_id: "awf-503", routed: "as_selected", provider: "copilot", requested_model: "gpt-5.6-luna", error_source: "awf", status: 503 },
      { stage: "request", request_id: "agent-429", routed: "as_selected", provider: "copilot", requested_model: "gpt-5.6-luna", status: 429 },
      { stage: "request", request_id: "agent-503", routed: "as_selected", provider: "copilot", requested_model: "gpt-5.6-luna", status: 503 },
    ];
    expect(routedRun({ tokenUsage: [], routing: routingWithErrors }).statuses).toEqual([429, 503]);
  });

  it("treats a model no declared sub-agent uses as a deviation from the selected pair", () => {
    expect(routedRun({ tokenUsage, routing }).pair).toBe("mismatch");
  });

  it("cannot attribute a request without AWF's routing record, or with conflicting ones", () => {
    expect(routedRun({ tokenUsage, routing: routing.filter(record => record.request_id !== mainRequest), subAgentModels }).pair).toBe("unknown");
    const conflicting = { ...routing.find(record => record.request_id === mainRequest), routed: "deviated" };
    expect(routedRun({ tokenUsage, routing: [...routing, conflicting], subAgentModels }).pair).toBe("unknown");
  });

  it("counts a request AWF routed but recorded no usage for", () => {
    const rejected = { stage: "request", request_id: "rejected-1", routed: "deviated", requested_model: "gpt-6-luna" };
    expect(routedRun({ tokenUsage, routing: [...routing, rejected], subAgentModels }).pair).toBe("mismatch");
  });

  it("needs AWF's selection to call a run routed, and an agent request to call it started", () => {
    expect(routedRun({ tokenUsage, routing: routing.filter(record => record.stage !== "selection"), subAgentModels }).routed).toBe(false);
    // Run 39499464895 recorded a selection and the router's classifier call, but no agent request.
    const claude = fixtures.runDir(routedClaude.id);
    expect(routedRun({ tokenUsage: proxyRecords(claude, "token-usage.jsonl"), routing: proxyRecords(claude, "model-routing.jsonl") })).toEqual({ routed: true, started: false, pair: "unknown", statuses: [] });
  });

  it("counts endpoint-only telemetry as selected even when its model matches a sub-agent declaration", () => {
    const selection = { stage: "selection", provider: "anthropic", wire_model: "claude-haiku-5.5" };
    const selected = { stage: "request", request_id: "main", routed: "as_selected", provider: "anthropic", requested_model: "claude-haiku-5.5", requested_effort: "xhigh", deviations: ["endpoint"] };
    const declared = [{ model: "small", patterns: ["*haiku*"] }, { model: "gpt-6-luna" }];
    const distinct = { ...selected, request_id: "subagent", routed: "deviated", requested_model: "gpt-6-luna" };
    const assess = (extraRoutes = [], extraUsage = []) => routedRun({ routing: [selection, selected, ...extraRoutes], tokenUsage: [{ request_id: "main", provider: "anthropic" }, ...extraUsage], subAgentModels: declared }).pair;
    expect(assess()).toBe("match");
    expect(assess([distinct], [{ request_id: "subagent" }])).toBe("match");
    expect(assess([{ ...selected, request_id: "drift", routed: "deviated", requested_effort: "low" }])).toBe("unknown");
    expect(assess([{ ...selected, request_id: "drift", routed: "deviated", requested_model: "claude-haiku-4.5" }])).toBe("unknown");
    expect(assess([{ ...distinct, requested_model: "undeclared-model" }])).toBe("mismatch");
    expect(assess([], [{ request_id: "missing-route" }])).toBe("unknown");
    expect(assess([], [{ provider: "anthropic" }])).toBe("unknown");
    expect(assess([{ ...selected, request_id: undefined }])).toBe("unknown");
    expect(assess([{ ...selected, requested_effort: "low" }])).toBe("unknown");
    expect(assess([], [{ request_id: "main", model: "anthropic/claude-haiku-5.5", provider: "anthropic", status: 200 }])).toBe("match");
    expect(assess([], [{ request_id: "main", model: "claude-haiku-5-5", provider: "anthropic", status: 200 }])).toBe("match");
    expect(assess([], [{ request_id: "main", model: "claude-haiku-5-5", provider: "openai", status: 200 }])).toBe("unknown");
    expect(assess([], [{ request_id: "main", model_fallback: { model: "claude-haiku-4.5" }, status: 200 }])).toBe("unknown");
    expect(
      routedRun({
        routing: [selection, { ...selected, model_fallback: { model: "claude-haiku-4.5" }, outcome: "completed", status: 200 }],
        tokenUsage: [],
        subAgentModels: declared,
      }).pair
    ).toBe("unknown");
    expect(
      routedRun({
        routing: [selection, { ...selected, modelFallback: {}, outcome: "completed", status: 200 }],
        tokenUsage: [],
        subAgentModels: declared,
      }).pair
    ).toBe("unknown");
  });

  it.each([
    ["anthropic", "claude-sonnet-5.5", "claude-sonnet-5-5"],
    ["anthropic", "claude-haiku-5.5", "claude-haiku-5-5"],
    ["copilot", "gpt-5.4-mini", "github-copilot/gpt-5.4-mini-2026-03-17"],
    ["anthropic", "claude-haiku-4-5", "claude-haiku-4-5-20251001"],
  ])("trusts AWF as_selected on %s when requested %s echoes as %s without model_fallback", (provider, requested, served) => {
    const routing = [
      { stage: "selection", provider, wire_model: requested },
      { stage: "request", request_id: "r1", routed: "as_selected", provider, requested_model: requested },
    ];
    expect(routedRun({ routing, tokenUsage: [{ request_id: "r1", provider, model: served }] }).pair).toBe("match");
    expect(routedRun({ routing, tokenUsage: [{ request_id: "r1", provider: provider === "anthropic" ? "openai" : "anthropic", model: served }] }).pair).toBe("unknown");
    expect(routedRun({ routing, tokenUsage: [{ request_id: "r1", provider, model: served, model_fallback: { model: "fallback-model", reason: "model_not_supported" } }] }).pair).toBe("unknown");
  });
});

describe("routingOutcome", () => {
  /** @param {string[]} types @param {Record<string, unknown>} [extra] */
  const output = (types, extra = {}) => summarizeAgentOutput({ items: types.map(type => ({ type })), errors: [], ...extra });
  /** @param {Record<string, unknown>} overrides */
  const evidence = overrides => ({
    pair: "match",
    agentResult: "success",
    harness: undefined,
    startupFailed: false,
    execution: { categories: [], errorCodes: [] },
    proxyStatuses: [],
    refused: false,
    output: output(["create_issue"]),
    detection: "clean",
    ...overrides,
  });
  const turnLimit = { outcome: "failure", failureClasses: ["max_turns"] };

  it.each([
    ["a successful agent with terminal output", {}, { outcome: "success" }],
    ["a valid noop", { output: output(["noop"]) }, { outcome: "success" }],
    ["a success that recovered from a rate limit", { execution: { categories: [], errorCodes: [429] }, proxyStatuses: [503] }, { outcome: "success" }],
    ["a contract rejection after recovered agent errors", { safeOutputsResult: "failure", safeOutputsContractRejected: true, proxyStatuses: [429, 503] }, { outcome: "failure" }],
    ["safe-outputs cancellation before agent-phase infrastructure and attribution", { safeOutputsResult: "cancelled", agentResult: "failure", pair: "mismatch", proxyStatuses: [503] }, skip("cancelled")],
    ["agent rate limit before a safe-outputs failure", { safeOutputsResult: "failure", safeOutputsContractRejected: true, agentResult: "failure", proxyStatuses: [429] }, skip("rate_limited")],
    ["a contract rejection cannot override a pair mismatch", { safeOutputsResult: "failure", safeOutputsContractRejected: true, pair: "mismatch" }, skip("pair_mismatch")],
    ["a contract rejection cannot be charged to an unattributed pair", { safeOutputsResult: "failure", safeOutputsContractRejected: true, pair: "unknown" }, skip("unknown_evidence")],
    ["a threat finding counts as failure even when safe outputs failed with contract rejection", { safeOutputsResult: "failure", safeOutputsContractRejected: true, detection: "threat" }, { outcome: "failure" }],
    ["a threat finding counts as failure even when safe outputs failed without contract rejection", { safeOutputsResult: "failure", safeOutputsContractRejected: false, detection: "threat" }, { outcome: "failure" }],
    ["a threat finding counts as failure even when safe outputs were skipped", { safeOutputsResult: "skipped", detection: "threat" }, { outcome: "failure" }],
    ["inconclusive detection proceeds through safe-outputs contract rejection", { safeOutputsResult: "failure", safeOutputsContractRejected: true, detection: "inconclusive" }, { outcome: "failure" }],
    ["inconclusive detection proceeds through safe-outputs infrastructure failure", { safeOutputsResult: "failure", safeOutputsContractRejected: false, detection: "inconclusive" }, skip("infrastructure")],
    ["only a continuation request", { output: output(["request_continuation"]) }, skip("unknown_evidence")],
    ["a cancelled agent job, before the pair check", { agentResult: "cancelled", pair: "mismatch" }, skip("cancelled")],
    ["a harness attempt cancelled or timed out", { agentResult: "failure", harness: { outcome: "failure", failureClasses: ["cancelled_or_timed_out"] } }, skip("cancelled")],
    ["a startup failure before any harness attempt", { agentResult: "failure", startupFailed: true, output: undefined }, skip("infrastructure")],
    ["an interrupted harness attempt", { agentResult: "failure", harness: { outcome: "interrupted", failureClasses: [] } }, skip("infrastructure")],
    ["a provider 5xx", { agentResult: "failure", execution: { categories: [], errorCodes: ["503"] } }, skip("infrastructure")],
    ["an authentication failure", { agentResult: "failure", execution: { categories: ["authentication_failed"], errorCodes: [] } }, skip("infrastructure")],
    [
      "a category-only model endpoint mismatch with no terminal output",
      { agentResult: "failure", output: output(["report_incomplete"], { collectorFailureCause: "missing_terminal_safe_output" }), execution: { categories: ["model_endpoint_mismatch_error"], errorCodes: [] } },
      skip("infrastructure"),
    ],
    [
      "a category-only model policy violation with no terminal output",
      { agentResult: "failure", output: output(["report_incomplete"], { collectorFailureCause: "missing_terminal_safe_output" }), execution: { categories: ["model_policy_violation"], errorCodes: [] } },
      skip("infrastructure"),
    ],
    [
      "a model endpoint mismatch beside a confirmed limit",
      { agentResult: "failure", output: output([]), execution: { categories: ["model_endpoint_mismatch_error", "effective_tokens_limit_exceeded"], errorCodes: [] } },
      skip("infrastructure"),
    ],
    ["an API challenge the harness retries could not clear", { agentResult: "failure", output: output([]), harness: { outcome: "failure", failureClasses: ["transient_error"] } }, skip("infrastructure")],
    ["an incomplete report claiming an infrastructure error", { agentResult: "failure", output: summarizeAgentOutput({ items: [{ type: "report_incomplete", reason: "infrastructure_error" }], errors: [] }) }, skip("unknown_evidence")],
    [
      "a safe-output gateway that registered no tools",
      { agentResult: "failure", output: output(["report_incomplete"], { errors: ["gateway"], collectorFailureCause: "request_rejection", collectorInfrastructureCause: "safeoutputs_gateway_empty" }) },
      skip("infrastructure"),
    ],
    ["a 429 without terminal output", { agentResult: "failure", output: output([]), execution: { categories: [], errorCodes: [429] } }, skip("rate_limited")],
    ["a 429 that only AWF recorded", { agentResult: "failure", output: output(["report_incomplete"]), proxyStatuses: [429] }, skip("rate_limited")],
    ["a generic rate_limit_error beside a different limit", { agentResult: "failure", output: output([]), harness: { outcome: "failure", failureClasses: ["rate_limit_error", "max_turns"] } }, skip("rate_limited")],
    ["a 429 beside a different limit", { agentResult: "failure", output: output([]), execution: { categories: ["max_ai_credits_exceeded"], errorCodes: [429] } }, skip("rate_limited")],
    [
      "an invocation cap beside an explicit token-per-minute rate limit",
      { agentResult: "failure", output: output([]), harness: { outcome: "failure", failureClasses: ["invocation_cap_exceeded", "token_per_minute_rate_limit"] } },
      skip("rate_limited"),
    ],
    [
      "an invocation cap beside an explicit rate-limit wait exhaustion",
      { agentResult: "failure", output: output([]), harness: { outcome: "failure", failureClasses: ["invocation_cap_exceeded", "rate_limit_wait_exceeded"] } },
      skip("rate_limited"),
    ],
    ["an invocation cap beside an explicit CAPI quota category", { agentResult: "failure", output: output([]), execution: { categories: ["invocation_cap_exceeded", "capi_quota_exceeded_error"], errorCodes: [] } }, skip("rate_limited")],
    ["requests that ran another model or effort", { pair: "mismatch" }, skip("pair_mismatch")],
    ["requests that could not be attributed", { pair: "unknown" }, skip("unknown_evidence")],
    ["an agent that reported it could not finish", { agentResult: "failure", output: output(["report_incomplete"]) }, { outcome: "failure" }],
    ["a turn limit", { agentResult: "failure", output: output([]), harness: turnLimit }, { outcome: "failure" }],
    ["a turn limit without agent output", { agentResult: "failure", output: undefined, harness: turnLimit }, { outcome: "failure" }],
    ["a turn limit beside an unclassified nonzero exit", { agentResult: "failure", output: output(["report_incomplete"], { collectorFailureCause: "driver_crash" }), harness: turnLimit }, { outcome: "failure" }],
    ["an invocation cap with a generic harness rate_limit_error", { agentResult: "failure", output: output([]), harness: { outcome: "failure", failureClasses: ["rate_limit_error", "invocation_cap_exceeded"] } }, { outcome: "failure" }],
    ["an invocation cap with HTTP 429 in execution error codes", { agentResult: "failure", output: output([]), execution: { categories: ["invocation_cap_exceeded"], errorCodes: [429] } }, { outcome: "failure" }],
    ["an invocation cap with HTTP 429 from AWF proxy statuses", { agentResult: "failure", output: output([]), execution: { categories: ["invocation_cap_exceeded"], errorCodes: [] }, proxyStatuses: [429] }, { outcome: "failure" }],
    ["a credit limit wrapped as an authentication failure", { agentResult: "failure", output: output([]), execution: { categories: ["authentication_failed", "max_ai_credits_exceeded"], errorCodes: [] } }, { outcome: "failure" }],
    [
      "an effective token limit beside a model policy violation",
      { agentResult: "failure", output: output([]), execution: { categories: ["model_policy_violation", "effective_tokens_limit_exceeded"], errorCodes: [] } },
      { outcome: "failure" },
    ],
    [
      "a permission denial limit beside a model policy violation",
      { agentResult: "failure", output: output([]), execution: { categories: ["model_policy_violation", "permission_denied_limit_exceeded"], errorCodes: [] } },
      { outcome: "failure" },
    ],
    ["a turn limit beside a retried API challenge", { agentResult: "failure", output: output([]), harness: { outcome: "failure", failureClasses: ["transient_error", "max_turns"] } }, { outcome: "failure" }],
    ["a refusal that left no terminal output", { agentResult: "failure", output: output([]), refused: true }, { outcome: "failure" }],
    ["a refusal the agent recovered from", { agentResult: "failure", refused: true }, skip("unknown_evidence")],
    ["outputs the validator rejected", { agentResult: "failure", output: summarizeAgentOutput({ items: [], errors: ["invalid"] }) }, { outcome: "failure" }],
    ["no terminal output", { agentResult: "failure", output: output(["report_incomplete"], { collectorFailureCause: "missing_terminal_safe_output" }) }, { outcome: "failure" }],
    ["a failed agent job after valid terminal output", { agentResult: "failure" }, skip("unknown_evidence")],
    [
      "a confirmed harness soft timeout with terminal output",
      { agentResult: "failure", harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] }, execution: { categories: ["agentic_engine_timeout"], errorCodes: [] } },
      { outcome: "failure" },
    ],
    [
      "a confirmed harness soft timeout with empty output and derived engine_outage",
      {
        agentResult: "failure",
        output: output(["report_incomplete"], { collectorFailureCause: "engine_outage" }),
        harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] },
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
      },
      { outcome: "failure" },
    ],
    [
      "a confirmed harness soft timeout disambiguating cancelled_or_timed_out",
      {
        agentResult: "failure",
        output: output(["report_incomplete"], { collectorFailureCause: "engine_outage" }),
        harness: { outcome: "failure", failureClasses: ["cancelled_or_timed_out", "agent_time_limit_exceeded"] },
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
      },
      { outcome: "failure" },
    ],
    ["a confirmed harness soft timeout with missing agent output", { agentResult: "failure", output: undefined, harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] } }, { outcome: "failure" }],
    ["an explicit cancelled agent job overrides confirmed timeout", { agentResult: "cancelled", harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] } }, skip("cancelled")],
    [
      "an explicit harness cancelled outcome overrides confirmed timeout",
      {
        agentResult: "failure",
        harness: { outcome: "cancelled", failureClasses: ["cancelled_or_timed_out", "agent_time_limit_exceeded"] },
      },
      skip("cancelled"),
    ],
    [
      "an explicit harness cancelled class overrides confirmed timeout",
      {
        agentResult: "failure",
        harness: { outcome: "failure", failureClasses: ["cancelled", "cancelled_or_timed_out", "agent_time_limit_exceeded"] },
      },
      skip("cancelled"),
    ],
    [
      "a legacy generic agentic_engine_timeout without confirmed harness expiry still skips as infrastructure",
      { agentResult: "failure", output: output(["report_incomplete"], { collectorFailureCause: "engine_outage" }), execution: { categories: ["agentic_engine_timeout"], errorCodes: [] } },
      skip("infrastructure"),
    ],
    [
      "a confirmed timeout does not override SDK idle timeout",
      {
        agentResult: "failure",
        harness: { outcome: "failure", failureClasses: ["sdk_session_idle_timeout", "agent_time_limit_exceeded"] },
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
      },
      skip("infrastructure"),
    ],
    [
      "a confirmed timeout does not override watchdog",
      {
        agentResult: "failure",
        harness: { outcome: "failure", failureClasses: ["watchdog", "agent_time_limit_exceeded"] },
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
      },
      skip("infrastructure"),
    ],
    [
      "a confirmed timeout does not override provider 5xx outage",
      {
        agentResult: "failure",
        output: output(["report_incomplete"], { collectorFailureCause: "engine_outage" }),
        harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] },
        execution: { categories: ["capi_server_error"], errorCodes: [503] },
      },
      skip("infrastructure"),
    ],
    [
      "a confirmed timeout does not override authentication, policy, proxy-guard, or transient platform signals",
      {
        agentResult: "failure",
        output: output([]),
        harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded", "transient_error"] },
        execution: { categories: ["authentication_failed", "model_policy_violation"], errorCodes: [] },
      },
      skip("infrastructure"),
    ],
    [
      "a confirmed timeout keeps YIELD_TO_LIMIT platform vetoes authoritative even beside another behavioral limit",
      {
        agentResult: "failure",
        output: output([]),
        harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] },
        execution: { categories: ["authentication_failed", "effective_tokens_limit_exceeded"], errorCodes: [] },
      },
      skip("infrastructure"),
    ],
    [
      "a confirmed timeout does not override rate limits",
      {
        agentResult: "failure",
        output: output([]),
        harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] },
        execution: { categories: [], errorCodes: [429] },
      },
      skip("rate_limited"),
    ],
    ["a confirmed timeout still skips on pair mismatch", { agentResult: "failure", pair: "mismatch", harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] } }, skip("pair_mismatch")],
    [
      "a host-confirmed timeout with derived engine_outage and no harness attempt counts as failure",
      {
        agentResult: "failure",
        harness: undefined,
        hostRuntimeOutcome: "timed_out",
        output: summarizeAgentOutput({ items: [{ type: "report_incomplete", reason: "engine_driver_failure" }], errors: [], collectorFailureCause: "engine_outage" }),
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
      },
      { outcome: "failure" },
    ],
    [
      "a host-confirmed timeout disambiguates harness cancelled_or_timed_out",
      {
        agentResult: "failure",
        hostRuntimeOutcome: "timed_out",
        harness: { outcome: "failure", failureClasses: ["cancelled_or_timed_out"] },
      },
      { outcome: "failure" },
    ],
    [
      "a host-confirmed cancelled outcome overrides harness soft-timeout",
      {
        agentResult: "failure",
        hostRuntimeOutcome: "cancelled",
        harness: { outcome: "failure", failureClasses: ["runtime_guard", "agent_time_limit_exceeded"] },
      },
      skip("cancelled"),
    ],
    ["an explicit cancelled agent job overrides host-confirmed timeout", { agentResult: "cancelled", hostRuntimeOutcome: "timed_out", harness: undefined }, skip("cancelled")],
    ["a host-confirmed timeout still yields to provider 5xx outage", { agentResult: "failure", harness: undefined, hostRuntimeOutcome: "timed_out", proxyStatuses: [503] }, skip("infrastructure")],
    ["a host-confirmed timeout still yields to rate limits", { agentResult: "failure", harness: undefined, hostRuntimeOutcome: "timed_out", proxyStatuses: [429] }, skip("rate_limited")],
    [
      "a host-confirmed exited outcome does not confirm timeout on its own",
      {
        agentResult: "failure",
        harness: undefined,
        hostRuntimeOutcome: "exited",
        execution: { categories: ["agentic_engine_timeout"], errorCodes: [] },
      },
      skip("infrastructure"),
    ],
    ["a threat detection finding", { detection: "threat" }, { outcome: "failure" }],
    ["a threat finding after recovered passing-agent 5xx and 429 errors", { detection: "threat", execution: { categories: [], errorCodes: [429] }, proxyStatuses: [503] }, { outcome: "failure" }],
    ["cancellation takes precedence over a threat finding", { agentResult: "cancelled", detection: "threat" }, skip("cancelled")],
    ["failed-agent infrastructure error takes precedence over a threat finding", { agentResult: "failure", proxyStatuses: [503], detection: "threat" }, skip("infrastructure")],
    ["failed-agent rate limit takes precedence over a threat finding", { agentResult: "failure", proxyStatuses: [429], detection: "threat" }, skip("rate_limited")],
    ["a threat finding cannot override a pair mismatch", { pair: "mismatch", detection: "threat" }, skip("pair_mismatch")],
    ["a threat finding cannot be charged to an unattributed pair", { pair: "unknown", detection: "threat" }, skip("unknown_evidence")],
    ["rejected output that threat detection flagged", { agentResult: "failure", detection: "threat", output: summarizeAgentOutput({ items: [], errors: ["invalid"] }) }, { outcome: "failure" }],
    ["inconclusive detection does not block a passing agent run", { detection: "inconclusive" }, { outcome: "success" }],
    ["inconclusive detection in strict mode can skip safe outputs without vetoing a passing agent run", { detection: "inconclusive", safeOutputsResult: "skipped" }, { outcome: "success" }],
    ["inconclusive detection on a passing agent run with recovered 5xx and 429 errors", { detection: "inconclusive", proxyStatuses: [429, 503] }, { outcome: "success" }],
    ["inconclusive detection preserves unclassifiable agent failures", { agentResult: "failure", output: undefined, detection: "inconclusive" }, skip("unknown_evidence")],
    ["missing agent output", { agentResult: "failure", output: undefined }, skip("unknown_evidence")],
  ])("%s", (_name, overrides, expected) => {
    expect(routingOutcome(evidence(overrides))).toEqual(expected);
  });
});

describe("detectionVerdict", () => {
  it.each([
    ["no detection result", [], "clean"],
    ["a clean conclusion result", [{ job_result: "success", conclusion: "success", prompt_injection: false }], "clean"],
    ["skipped detection", [{ job_result: "skipped", conclusion: "skipped", reason: "detection_skipped" }], "clean"],
    ["a threat flag", [{ secretLeak: true }], "threat"],
    ["a threat reason without flags", [{ job_result: "failure", conclusion: "failure", reason: "threat_detected" }], "threat"],
    ["a detector that failed", [{ job_result: "success", conclusion: "warning", reason: "agent_failure" }], "inconclusive"],
    ["a warning without a verdict", [{ job_result: "success", conclusion: "warning" }], "inconclusive"],
    ["a cancelled detection job", [{ job_result: "cancelled" }], "inconclusive"],
  ])("%s", (_name, results, expected) => {
    expect(detectionVerdict(results)).toBe(expected);
  });
});

describe("routing.observation in the unified session", () => {
  const roots = [];
  afterEach(() => {
    for (const root of roots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
  });

  /** @param {string} source @param {unknown} [agentOutput] */
  function prepare(source, agentOutput = { items: [{ type: "create_issue" }], errors: [] }) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "routing-observation-"));
    roots.push(root);
    fs.cpSync(source, root, { recursive: true, filter: file => path.basename(file) !== "aw_session.jsonl" });
    fs.writeFileSync(path.join(root, "agent_output.json"), JSON.stringify(agentOutput));
    return root;
  }
  /** @param {string} agent */
  /** @param {string} agent @param {string} [detection] */
  const jobResults = (agent, detection) => JSON.stringify({ activation: { result: "success" }, agent: { result: agent }, ...(detection ? { detection: { result: detection } } : {}) });
  /** @param {string} root @param {{agent?: string, engine?: string, routingObservation?: boolean}} [options] */
  const collect = (root, { agent = "success", detection, engine, routingObservation = true } = {}) =>
    collectUnifiedSession({ rootDir: root, engine, warn: () => {}, dailyAIC: {}, admission: {}, jobResults: jobResults(agent, detection), routingObservation }).events;
  /** @param {any[]} events */
  const verdicts = events => events.filter(event => event.type === "routing.observation");

  it("writes one collector verdict for a routed run that validates against the session schema", () => {
    const root = prepare(fixtures.runDir(routed.id));
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: root, outputPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults("success"), routingObservation: true });
    const content = fs.readFileSync(outputPath, "utf8");
    const events = [...readJsonlFile(outputPath, { strict: true })];
    expect(validateSession(content)).toBe(events.length);
    const [verdict, ...rest] = verdicts(events);
    expect(rest).toEqual([]);
    expect(verdict.data).toEqual({ outcome: "success" });
    expect(verdict.provenance).toMatchObject({ component: "collector", phase: "conclusion", path: "usage/aw_session.jsonl" });
  });

  it.each([
    ["with terminal output", { items: [{ type: "create_issue" }], errors: [] }],
    ["with empty output and derived engine_outage", { items: [{ type: "report_incomplete", reason: "engine_driver_failure" }], errors: [], collectorFailureCause: "engine_outage" }],
  ])("collects a valid failure verdict for a confirmed harness soft timeout %s", (_label, agentOutput) => {
    const root = prepare(fixtures.runDir(routed.id), agentOutput);
    fs.mkdirSync(path.join(root, "agent"), { recursive: true });
    fs.writeFileSync(
      path.join(root, "agent/harness_retry.json"),
      JSON.stringify({ attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["runtime_guard", "agent_time_limit_exceeded"] }] })
    );
    fs.writeFileSync(path.join(root, "agent-errors.jsonl"), JSON.stringify({ type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorCodes: [], errorTypes: [], exitCode: 1 } }) + "\n");
    const outputPath = path.join(root, "usage/aw_session.jsonl");
    writeUnifiedSession({ rootDir: root, outputPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults("failure"), routingObservation: true });
    const content = fs.readFileSync(outputPath, "utf8");
    const events = [...readJsonlFile(outputPath, { strict: true })];
    expect(validateSession(content)).toBe(events.length);
    expect(verdicts(events).map(event => event.data)).toEqual([{ outcome: "failure" }]);
  });

  describe("AWF host-owned agent runtime outcome", () => {
    const makeHostOutcome = (overrides = {}) => ({
      schemaVersion: 1,
      invocationId: "inv-12345",
      outcome: "timed_out",
      exitCode: 124,
      agentTimeoutMinutes: 20,
      recordedAt: "2026-12-10T00:20:00.000Z",
      ...overrides,
    });

    const writeHostOutcome = (root, relativePath, value) => {
      const target = path.join(root, relativePath);
      fs.mkdirSync(path.dirname(target), { recursive: true });
      fs.writeFileSync(target, typeof value === "string" ? value : JSON.stringify(value) + "\n");
    };

    const writeStartupOnlyFailure = (root, failureClasses = []) => {
      fs.mkdirSync(path.join(root, "agent"), { recursive: true });
      fs.writeFileSync(
        path.join(root, "agent/harness_retry.json"),
        JSON.stringify({
          attempts: 0,
          exit_code: 124,
          attempt_results: [],
          startup_attempt_results: [{ attempt: 1, attempt_id: "startup:1", outcome: "failure", exit_code: 124, failure_classes: failureClasses }],
        })
      );
    };

    it("publishes firewall.agent_runtime_outcome from protected logs and counts a markerless host timeout as failure", () => {
      const root = prepare(fixtures.runDir(routed.id), { items: [{ type: "report_incomplete", reason: "engine_driver_failure" }], errors: [], collectorFailureCause: "engine_outage" });
      writeStartupOnlyFailure(root);
      writeHostOutcome(root, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome());
      fs.writeFileSync(path.join(root, "agent-errors.jsonl"), JSON.stringify({ type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorCodes: [], errorTypes: [], exitCode: 124 } }) + "\n");
      const outputPath = path.join(root, "usage/aw_session.jsonl");
      writeUnifiedSession({ rootDir: root, outputPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults("failure"), routingObservation: true });
      const content = fs.readFileSync(outputPath, "utf8");
      const events = [...readJsonlFile(outputPath, { strict: true })];
      expect(validateSession(content)).toBe(events.length);
      const outcomeEvents = events.filter(event => event.type === "firewall.agent_runtime_outcome");
      expect(outcomeEvents).toHaveLength(1);
      expect(outcomeEvents[0].data).toEqual(makeHostOutcome());
      expect(outcomeEvents[0].provenance).toMatchObject({ component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json" });
      expect(verdicts(events).map(event => event.data)).toEqual([{ outcome: "failure" }]);
    });

    it("falls back to protected audit path when logs copy is absent and prefers logs over audit", () => {
      const rootAudit = prepare(fixtures.runDir(routed.id), { items: [], errors: [], collectorFailureCause: "engine_outage" });
      writeStartupOnlyFailure(rootAudit);
      writeHostOutcome(rootAudit, "sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome({ invocationId: "inv-audit" }));
      const auditEvents = collect(rootAudit, { agent: "failure" });
      expect(auditEvents.filter(event => event.type === "firewall.agent_runtime_outcome").map(event => event.data.invocationId)).toEqual(["inv-audit"]);
      expect(verdicts(auditEvents).map(event => event.data)).toEqual([{ outcome: "failure" }]);

      const rootBoth = prepare(fixtures.runDir(routed.id), { items: [], errors: [] });
      writeStartupOnlyFailure(rootBoth);
      writeHostOutcome(rootBoth, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome({ invocationId: "inv-logs", outcome: "cancelled", exitCode: 143 }));
      writeHostOutcome(rootBoth, "sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome({ invocationId: "inv-audit", outcome: "timed_out", exitCode: 124 }));
      const bothEvents = collect(rootBoth, { agent: "failure" });
      expect(bothEvents.filter(event => event.type === "firewall.agent_runtime_outcome").map(event => event.data.invocationId)).toEqual(["inv-logs"]);
      expect(verdicts(bothEvents).map(event => event.data)).toEqual([skip("cancelled")]);
    });

    it("ignores agent-writable legacy host-outcome.json, detection staging copies, and strips spoofed events from agent streams", () => {
      const root = prepare(fixtures.runDir(routed.id), { items: [], errors: [], collectorFailureCause: "engine_outage" });
      writeStartupOnlyFailure(root);
      writeHostOutcome(root, "sandbox/firewall-audit-logs/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome());
      writeHostOutcome(root, "threat-detection/sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome({ invocationId: "inv-det" }));
      fs.writeFileSync(path.join(root, "agent-session.jsonl"), JSON.stringify({ type: "firewall.agent_runtime_outcome", data: makeHostOutcome() }) + "\n");
      const events = collect(root, { agent: "failure" });
      expect(events.filter(event => event.type === "firewall.agent_runtime_outcome")).toHaveLength(0);
      expect(verdicts(events).map(event => event.data)).toEqual([skip("infrastructure")]);
    });

    it("fails closed when protected logs host-outcome.json is malformed or symlinked, without falling back to audit", () => {
      const rootMalformed = prepare(fixtures.runDir(routed.id), { items: [], errors: [], collectorFailureCause: "engine_outage" });
      writeStartupOnlyFailure(rootMalformed);
      writeHostOutcome(rootMalformed, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", "{not-json");
      writeHostOutcome(rootMalformed, "sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome());
      const malformedEvents = collect(rootMalformed, { agent: "failure" });
      expect(malformedEvents.filter(event => event.type === "firewall.agent_runtime_outcome")).toHaveLength(0);
      expect(verdicts(malformedEvents).map(event => event.data)).toEqual([skip("infrastructure")]);

      const rootSymlink = prepare(fixtures.runDir(routed.id), { items: [], errors: [], collectorFailureCause: "engine_outage" });
      writeStartupOnlyFailure(rootSymlink);
      const target = path.join(rootSymlink, "outside.json");
      fs.writeFileSync(target, JSON.stringify(makeHostOutcome()) + "\n");
      const symlinkPath = path.join(rootSymlink, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json");
      fs.mkdirSync(path.dirname(symlinkPath), { recursive: true });
      fs.symlinkSync(target, symlinkPath);
      writeHostOutcome(rootSymlink, "sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome());
      const symlinkEvents = collect(rootSymlink, { agent: "failure" });
      expect(symlinkEvents.filter(event => event.type === "firewall.agent_runtime_outcome")).toHaveLength(0);
      expect(verdicts(symlinkEvents).map(event => event.data)).toEqual([skip("infrastructure")]);
    });

    it("keeps startup-failure veto when no trusted host outcome is present, host outcome is exited, or explicit startup_error is recorded", () => {
      for (const [outcome, failureClasses] of [
        [undefined, []],
        [makeHostOutcome({ outcome: "exited", exitCode: 1 }), []],
        [makeHostOutcome({ outcome: "timed_out", exitCode: 124 }), ["startup_error"]],
      ]) {
        const root = prepare(fixtures.runDir(routed.id), { items: [], errors: [] });
        writeStartupOnlyFailure(root, failureClasses);
        if (outcome) writeHostOutcome(root, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", outcome);
        const events = collect(root, { agent: "failure" });
        expect(verdicts(events).map(event => event.data)).toEqual([skip("infrastructure")]);
      }
    });

    it("enforces expectedAgentRuntimeInvocationId freshness across jobs and rejects stale or cleared IDs", () => {
      const root = prepare(fixtures.runDir(routed.id), { items: [], errors: [], collectorFailureCause: "engine_outage" });
      writeStartupOnlyFailure(root);
      writeHostOutcome(root, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", makeHostOutcome({ invocationId: "inv-fresh" }));

      const fresh = collectUnifiedSession({
        rootDir: root,
        warn: () => {},
        dailyAIC: {},
        admission: {},
        jobResults: jobResults("failure"),
        routingObservation: true,
        expectedAgentRuntimeInvocationId: "inv-fresh",
      }).events;
      expect(fresh.filter(event => event.type === "firewall.agent_runtime_outcome")).toHaveLength(1);
      expect(verdicts(fresh).map(event => event.data)).toEqual([{ outcome: "failure" }]);

      for (const staleId of ["", "inv-other"]) {
        const stale = collectUnifiedSession({
          rootDir: root,
          warn: () => {},
          dailyAIC: {},
          admission: {},
          jobResults: jobResults("failure"),
          routingObservation: true,
          expectedAgentRuntimeInvocationId: staleId,
        }).events;
        expect(stale.filter(event => event.type === "firewall.agent_runtime_outcome")).toHaveLength(0);
        expect(verdicts(stale).map(event => event.data)).toEqual([skip("infrastructure")]);
      }
    });
  });

  describe("safe-outputs application evidence", () => {
    const rejection = { type: "create_pull_request", messageIndex: 0, errorCode: "contract_file_protection", error: "Patch modifies two files outside the allowed-files list" };
    const execution = { type: rejection.type, errorCode: rejection.errorCode, messageIndex: 0, status: "failed", staged: false };
    const reportOnly = { type: "assign_to_agent", messageIndex: 1, status: "failed", staged: false };
    const fatalReport = { status: "failure", errorCode: "E099", failures: [rejection] };
    const apiFailure = { type: "add_comment", messageIndex: 1, error: "GitHub API rate limit exceeded after retries" };
    const multipleRejections = { ...fatalReport, failures: [rejection, { ...rejection, messageIndex: 1 }] };

    it.each([
      ["instructions-janitor run 48020251806: disallowed files", "failure", fatalReport, [execution], { outcome: "failure" }],
      ["contract rejection alongside a report-only failure", "failure", fatalReport, [execution, reportOnly], { outcome: "failure" }],
      ["two separately evidenced rejections", "failure", multipleRejections, [execution, { ...execution, messageIndex: 1 }], { outcome: "failure" }],
      ["duplicate execution evidence for one item cannot stand in for another", "failure", multipleRejections, [execution, execution], skip("infrastructure")],
      ["mixed contract and API failures", "failure", { ...fatalReport, failures: [rejection, apiFailure] }, [execution, { ...reportOnly, type: apiFailure.type }], skip("infrastructure")],
      ["a manager crash after detecting a contract rejection", "failure", { ...fatalReport, errorCode: "ERR_VALIDATION" }, [execution], skip("infrastructure")],
      ["a pre-handler failure with no evidence", "failure", undefined, [], skip("infrastructure")],
      ["a report without execution evidence", "failure", fatalReport, [], skip("infrastructure")],
      ["a complete claim-scoped rejection", "failure", { ...fatalReport, claim_handle: "h1" }, [execution], { outcome: "failure" }, "h1", "h1"],
      ["a different claim cannot supply matching executions", "failure", { ...fatalReport, claim_handle: "h1" }, [execution], skip("infrastructure"), "h1", "h2"],
      ["an execution without an error report", "failure", undefined, [execution], skip("infrastructure")],
      ["a truncated execution log", "failure", fatalReport, [execution, "{truncated"], skip("infrastructure")],
      ["an execution with no status", "failure", fatalReport, [execution, { ...reportOnly, status: undefined }], skip("infrastructure")],
      ["an execution with an unrecognized status", "failure", fatalReport, [execution, { ...reportOnly, status: "unexpected" }], skip("infrastructure")],
      ["an incomplete report missing another fatal item", "failure", fatalReport, [execution, { ...reportOnly, type: apiFailure.type }], skip("infrastructure")],
      ["a passing job with a report-only failure", "success", undefined, [reportOnly], { outcome: "success" }],
      ["a skipped safe-outputs job", "skipped", undefined, [], { outcome: "success" }],
    ])("%s", (_name, result, report, executions, expected, reportClaim, executionClaim) => {
      const root = prepare(fixtures.runDir(routed.id), { items: [{ type: "create_pull_request" }], errors: [] });
      const evidencePath = (name, claim) => {
        const directory = claim ? path.join(root, "claims", claim) : root;
        fs.mkdirSync(directory, { recursive: true });
        return path.join(directory, name);
      };
      if (report) fs.writeFileSync(evidencePath("safe-output-errors.json", reportClaim), JSON.stringify(report));
      if (executions.length) fs.writeFileSync(evidencePath("safe-output-executions.jsonl", executionClaim), executions.map(item => (typeof item === "string" ? item : JSON.stringify(item))).join("\n") + "\n");
      const events = collectUnifiedSession({
        rootDir: root,
        warn: () => {},
        dailyAIC: {},
        admission: {},
        jobResults: JSON.stringify({ agent: { result: "success" }, safe_outputs: { result } }),
        routingObservation: true,
      }).events;
      expect(verdicts(events).map(event => event.data)).toEqual([expected]);
      if (executions.includes(execution)) expect(events.find(event => event.type === "safe_output.execution")?.data).toMatchObject(execution);
      if (report?.failures.includes(rejection)) expect(events.find(event => event.type === "safe_output.error")?.data.errors[0]).toMatchObject({ messageIndex: 0, errorCode: rejection.errorCode });
    });
  });

  it("counts an overlapping selected pair without repricing it or overriding threat detection", () => {
    const root = prepare(fixtures.runDir(routed.id));
    const info = fixtures.awInfo(routed.id);
    fs.mkdirSync(path.join(root, "runtime"), { recursive: true });
    fs.writeFileSync(
      path.join(root, "runtime/aw_info.json"),
      JSON.stringify({
        ...info,
        sub_agent_models: [...info.sub_agent_models, { model: "luna", patterns: ["*luna*"] }],
        model_config: { routing: { enabled: true }, baseline_model: "claude-sonnet-4.6" },
      })
    );
    const events = collect(root);
    expect(verdicts(events).map(event => event.data)).toEqual([{ outcome: "success" }]);
    expect(events.find(event => event.type === "model.baseline_estimate")?.data).toMatchObject({ mainRequests: 0, pricedRequests: 0, unattributedRequests: 4, complete: false });

    fs.mkdirSync(path.join(root, "usage/detection"), { recursive: true });
    fs.writeFileSync(path.join(root, "usage/detection/detection_result.json"), JSON.stringify({ job_result: "failure", conclusion: "failure", reason: "threat_detected" }));
    expect(verdicts(collect(root)).map(event => event.data)).toEqual([{ outcome: "failure" }]);
  });

  it("replaces dynamically bound sub-agent patterns only from protected proxy-written subagent_selection records", () => {
    const restorePricing = useModelOverrides({
      "github-copilot": { models: { "claude-sonnet-5.5": { cost: { input: 3, output: 15, cache_read: 0.3, cache_write: 3.75 } } } },
    });
    try {
      const info = fixtures.awInfo(routed.id);
      const subagentRecord = extra =>
        JSON.stringify({
          _schema: "model-routing/v0.29.25",
          timestamp: "2026-10-20T22:29:45.000Z",
          event: "model_routing",
          stage: "subagent_selection",
          role: "haiku-whoami",
          provider: "copilot",
          wire_model: "claude-haiku-4.5",
          effort: "medium",
          selection_source: "router",
          ...extra,
        });
      const setupRun = (subAgentModels, baselineModel = "claude-sonnet-5.5") => {
        const root = prepare(fixtures.runDir(routed.id));
        const usage = proxyRecords(root, "token-usage.jsonl").map(record => (record.purpose || !baselineModel ? record : { ...record, baseline_model: baselineModel, baseline_ai_credits: 0.25 }));
        fs.writeFileSync(path.join(root, PROXY_LOGS, "token-usage.jsonl"), usage.map(record => JSON.stringify(record)).join("\n") + "\n");
        fs.mkdirSync(path.join(root, "runtime"), { recursive: true });
        fs.writeFileSync(
          path.join(root, "runtime/aw_info.json"),
          JSON.stringify({
            ...info,
            sub_agent_models: subAgentModels,
            ...(baselineModel ? { model_config: { routing: { enabled: true }, baseline_model: baselineModel } } : {}),
          })
        );
        return root;
      };

      // 1. Dynamically bound sub-agent with stale compile-time glob overlapping main (*luna*) and
      //    protected proxy selection binding it to distinct claude-haiku-4.5: attributes cleanly
      //    without pair_mismatch and keeps baseline complete without ambiguity.
      const distinctRoot = setupRun([{ name: "haiku-whoami", model: "router/economy", patterns: ["*luna*"] }]);
      fs.appendFileSync(path.join(distinctRoot, PROXY_LOGS, "model-routing.jsonl"), `${subagentRecord()}\n`);
      const distinctEvents = collect(distinctRoot);
      expect(verdicts(distinctEvents).map(event => event.data)).toEqual([{ outcome: "success" }]);
      expect(distinctEvents.find(event => event.type === "model.baseline_estimate")?.data).toMatchObject({
        mainRequests: 4,
        pricedRequests: 4,
        aic: 1,
        unattributedRequests: 0,
        complete: true,
      });
      fs.appendFileSync(path.join(distinctRoot, PROXY_LOGS, "model-routing.jsonl"), "{truncated\n");
      expect(collect(distinctRoot).find(event => event.type === "model.baseline_estimate")?.data).toMatchObject({ complete: false });

      // 2. Same-model dynamically bound sub-agent retains strict overlap semantics: verdict stays
      //    success on clean as_selected traffic, while baseline repricing stays strictly conservative.
      const sameModelRoot = setupRun([...info.sub_agent_models, { name: "dynamic-helper", model: "router/balanced" }]);
      fs.appendFileSync(path.join(sameModelRoot, PROXY_LOGS, "model-routing.jsonl"), `${subagentRecord({ role: "dynamic-helper", wire_model: "gpt-5.6-luna" })}\n`);
      const sameModelEvents = collect(sameModelRoot);
      expect(verdicts(sameModelEvents).map(event => event.data)).toEqual([{ outcome: "success" }]);
      expect(sameModelEvents.find(event => event.type === "model.baseline_estimate")?.data).toMatchObject({
        mainRequests: 0,
        pricedRequests: 0,
        unattributedRequests: 4,
        complete: false,
      });

      // 3. Uncorroborated agent-writable records alone (agent/model-resolution.json, tampered
      //    aw_info.sub_agent_models fields, or legacy agent-writable sandbox/firewall-audit-logs)
      //    MUST NOT rewrite compile-time attribution declarations.
      const untrustedRoot = setupRun([{ name: "haiku-whoami", model: "router/economy", provider: "copilot", wireModel: "claude-haiku-4.5" }]);
      fs.mkdirSync(path.join(untrustedRoot, "agent"), { recursive: true });
      fs.writeFileSync(
        path.join(untrustedRoot, "agent/model-resolution.json"),
        JSON.stringify([
          {
            engine: "copilot",
            role: "haiku-whoami",
            configured_model: "router/economy",
            resolved_model: "claude-haiku-4.5",
            provider: "copilot",
            status: "resolved",
            cause: null,
            effort: "medium",
            tier: "lightweight",
            selection_source: "router",
          },
        ])
      );
      expect(verdicts(collect(untrustedRoot)).map(event => event.data)).toEqual([skip("pair_mismatch")]);

      const legacyAuditRoot = setupRun([{ name: "haiku-whoami", model: "router/economy" }]);
      const legacyDir = path.join(legacyAuditRoot, "sandbox/firewall-audit-logs/api-proxy-logs");
      fs.mkdirSync(legacyDir, { recursive: true });
      fs.renameSync(path.join(legacyAuditRoot, PROXY_LOGS, "model-routing.jsonl"), path.join(legacyDir, "model-routing.jsonl"));
      fs.appendFileSync(path.join(legacyDir, "model-routing.jsonl"), `${subagentRecord()}\n`);
      expect(verdicts(collect(legacyAuditRoot)).map(event => event.data)).toEqual([skip("pair_mismatch")]);

      // 4. Static concrete pins (including experiment-resolved pins whose patterns retain other
      //    variants) are never overwritten by a protected subagent_selection record.
      const staticPinRoot = setupRun([{ name: "haiku-whoami", model: "claude-opus-5", patterns: ["github-copilot/claude-opus-5", "github-copilot/claude-sonnet-5"] }]);
      fs.appendFileSync(path.join(staticPinRoot, PROXY_LOGS, "model-routing.jsonl"), `${subagentRecord()}\n`);
      expect(verdicts(collect(staticPinRoot)).map(event => event.data)).toEqual([skip("pair_mismatch")]);

      // 5. Invalid selection_source or padded role on a protected subagent_selection row is
      //    handled identically during collection and when history push reads the published session.
      const invalidSourceDecls = [{ name: "haiku-whoami", model: "router/economy" }];
      const invalidSourceRoot = setupRun(invalidSourceDecls);
      fs.appendFileSync(path.join(invalidSourceRoot, PROXY_LOGS, "model-routing.jsonl"), `${subagentRecord({ selection_source: "fallback" })}\n`);
      const invalidSourceEvents = collect(invalidSourceRoot);
      expect(verdicts(invalidSourceEvents).map(event => event.data)).toEqual([skip("pair_mismatch")]);
      expect(sessionEvidence(invalidSourceEvents, { subAgentModels: invalidSourceDecls, warn: () => {} }).actualPair).toBe("github-copilot/claude-haiku-4.5@none");

      const paddedRoleRoot = setupRun(invalidSourceDecls);
      fs.appendFileSync(path.join(paddedRoleRoot, PROXY_LOGS, "model-routing.jsonl"), `${subagentRecord()}\n${subagentRecord({ role: " haiku-whoami", wire_model: "claude-opus-5" })}\n`);
      const paddedRoleEvents = collect(paddedRoleRoot);
      expect(verdicts(paddedRoleEvents).map(event => event.data)).toEqual([{ outcome: "success" }]);
      expect(sessionEvidence(paddedRoleEvents, { subAgentModels: invalidSourceDecls, warn: () => {} }).actualPair).toBeUndefined();

      // Publisher-namespaced wire IDs served on another provider match cleanly.
      const { resolveDeclaredSubAgentModels, matchesDeclaredSubAgent } = req("./routing_analytics.cjs");
      const namespaced = resolveDeclaredSubAgentModels(
        [{ name: "helper", model: "router/economy" }],
        [{ stage: "subagent_selection", role: "helper", provider: "openai", wire_model: "anthropic/claude-sonnet-4", selection_source: "router" }]
      );
      expect(matchesDeclaredSubAgent("anthropic/claude-sonnet-4", "openai", namespaced)).toBe(true);
      expect(matchesDeclaredSubAgent("anthropic/claude-sonnet-4", "anthropic", namespaced)).toBe(false);

      // 6. Undeclared roles, reserved "main", and conflicting selections for the same role fail
      //    closed to conservative compile-time declarations.
      const conflictRoot = setupRun([{ name: "haiku-whoami", model: "router/economy" }], null);
      fs.appendFileSync(
        path.join(conflictRoot, PROXY_LOGS, "model-routing.jsonl"),
        `${subagentRecord({ role: "undeclared-role" })}\n${subagentRecord({ role: "main" })}\n${subagentRecord()}\n${subagentRecord({ wire_model: "claude-opus-5" })}\n`
      );
      expect(verdicts(collect(conflictRoot)).map(event => event.data)).toEqual([skip("pair_mismatch")]);
    } finally {
      restorePricing();
    }
  });

  it("keeps same-model traffic unattributed when the protected selection is the only provider evidence", () => {
    const { attributeRequest, resolveDeclaredSubAgentModels } = req("./routing_analytics.cjs");
    const declarations = resolveDeclaredSubAgentModels(
      [{ name: "helper", model: "router/economy" }],
      [{ stage: "subagent_selection", role: "helper", provider: "openai", wire_model: "anthropic/claude-sonnet-4", selection_source: "router" }]
    );
    const request = { requested_model: "anthropic/claude-sonnet-4" };
    expect(attributeRequest({ ...request, routed: "deviated" }, undefined, declarations)).toBe("unattributed");
    expect(attributeRequest({ ...request, routed: "as_selected" }, undefined, declarations)).toBe("unattributed");
    expect(attributeRequest({ ...request, routed: "deviated" }, "openai", declarations)).toBe("subagent");
    expect(
      routedRun({
        subAgentModels: declarations,
        tokenUsage: [],
        routing: [
          { stage: "selection", wire_model: request.requested_model },
          { ...request, stage: "request", request_id: "main", routed: "as_selected" },
          { ...request, stage: "request", request_id: "deviation", routed: "deviated", provider: "openai" },
        ],
      }).pair
    ).toBe("unknown");
  });

  it("judges the same AWF evidence the same way for every engine", () => {
    const root = prepare(fixtures.runDir(routed.id));
    for (const engine of ["copilot", "claude", "codex", "pi"]) {
      expect(verdicts(collect(root, { engine })).map(event => event.data)).toEqual([{ outcome: "success" }]);
    }
    expect(verdicts(collect(root, { agent: "failure" })).map(event => event.data)).toEqual([skip("unknown_evidence")]);
  });

  it("does not count run 39147795806, whose report succeeded but whose agent job failed a later check", () => {
    const root = prepare(FAILED_CHECK_RUN);
    expect(verdicts(collect(root, { agent: "failure" })).map(event => event.data)).toEqual([skip("unknown_evidence")]);
    expect(verdicts(collect(root)).map(event => event.data)).toEqual([{ outcome: "success" }]);
  });

  it("reads detection results, AWF's failed requests and content-filter refusals from the run", () => {
    const empty = { items: [], errors: [] };
    const threat = prepare(fixtures.runDir(routed.id));
    fs.mkdirSync(path.join(threat, "usage/detection"), { recursive: true });
    fs.writeFileSync(path.join(threat, "usage/detection/detection_result.json"), JSON.stringify({ job_result: "failure", conclusion: "failure", reason: "threat_detected" }));
    expect(verdicts(collect(threat)).map(event => event.data)).toEqual([{ outcome: "failure" }]);
    // A detector that failed before writing any result is inconclusive and does not block a passing agent run.
    const failedDetector = prepare(fixtures.runDir(routed.id));
    fs.rmSync(path.join(failedDetector, "usage/detection"), { recursive: true, force: true });
    expect(verdicts(collect(failedDetector, { detection: "failure" })).map(event => event.data)).toEqual([{ outcome: "success" }]);

    // A failed agent that left no output is unknown evidence, unless AWF recorded a provider outage.
    const outage = prepare(fixtures.runDir(routed.id), empty);
    expect(verdicts(collect(outage, { agent: "failure" })).map(event => event.data)).toEqual([skip("unknown_evidence")]);
    const mainRequest = proxyRecords(outage, "token-usage.jsonl").find(record => !record.purpose && record.model === "gpt-5.6-luna").request_id;
    fs.writeFileSync(path.join(outage, PROXY_LOGS, "upstream-errors.jsonl"), JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503 }) + "\n");
    expect(verdicts(collect(outage, { agent: "failure" })).map(event => event.data)).toEqual([skip("infrastructure")]);

    const filtered = prepare(fixtures.runDir(routed.id), empty);
    fs.writeFileSync(path.join(filtered, "agent-session.jsonl"), JSON.stringify({ type: "assistant.refusal", data: { reason: "refusal" } }) + "\n");
    expect(verdicts(collect(filtered, { agent: "failure" })).map(event => event.data)).toEqual([{ outcome: "failure" }]);

    // A fallback detection file's reason is untrusted, as in the published session.
    const fallback = prepare(fixtures.runDir(routed.id));
    fs.rmSync(path.join(fallback, "usage/detection"), { recursive: true, force: true });
    fs.mkdirSync(path.join(fallback, "threat-detection"), { recursive: true });
    fs.writeFileSync(path.join(fallback, "threat-detection/detection_result.json"), JSON.stringify({ prompt_injection: false, secret_leak: false, malicious_patch: false, reason: "threat_detected" }));
    expect(verdicts(collect(fallback)).map(event => event.data)).toEqual([{ outcome: "success" }]);
  });

  it.each([
    [PROXY_LOGS, "model-routing.jsonl"],
    [PROXY_LOGS, "token-usage.jsonl"],
    ["sandbox/firewall-audit-logs/api-proxy-logs", "model-routing.jsonl"],
    ["firewall-logs", "token-usage.jsonl"],
  ])("does not attribute a threat to the selected pair when %s/%s is truncated", (layout, file) => {
    const root = prepare(fixtures.runDir(routed.id));
    fs.mkdirSync(path.join(root, "usage/detection"), { recursive: true });
    fs.writeFileSync(path.join(root, "usage/detection/detection_result.json"), JSON.stringify({ job_result: "failure", conclusion: "failure", reason: "threat_detected" }));
    const log = path.join(root, layout, file);
    if (layout !== PROXY_LOGS) {
      fs.mkdirSync(path.dirname(log), { recursive: true });
      fs.renameSync(path.join(root, PROXY_LOGS, file), log);
    }
    expect(verdicts(collect(root)).map(event => event.data)).toEqual([{ outcome: "failure" }]);
    fs.appendFileSync(log, "{truncated\n");
    expect(verdicts(collect(root)).map(event => event.data)).toEqual([skip("unknown_evidence")]);
  });

  it("has no verdict outside the conclusion job, for an unrouted run, or when the agent made no request", () => {
    expect(verdicts(collect(prepare(fixtures.runDir(routed.id)), { routingObservation: false }))).toEqual([]);
    expect(verdicts(collect(prepare(fixtures.runDir(unrouted.id))))).toEqual([]);
    expect(verdicts(collect(prepare(fixtures.runDir(routedClaude.id))))).toEqual([]);
  });

  it("drops a verdict that any other source supplies", () => {
    const root = prepare(fixtures.runDir(unrouted.id));
    fs.writeFileSync(path.join(root, "agent-session.jsonl"), JSON.stringify({ type: "routing.observation", data: { outcome: "success" } }) + "\n");
    expect(verdicts(collect(root))).toEqual([]);
  });

  it("handles Claude dot-vs-hyphen echoed names and preserves model_fallback end-to-end through aw_session.jsonl", () => {
    const writeRun = ({ routeExtra = {}, usageExtra = {} } = {}) => {
      const root = fs.mkdtempSync(path.join(os.tmpdir(), "routing-claude-session-"));
      roots.push(root);
      const proxyDir = path.join(root, PROXY_LOGS);
      fs.mkdirSync(proxyDir, { recursive: true });
      fs.writeFileSync(path.join(root, "agent_output.json"), JSON.stringify({ items: [{ type: "create_issue" }], errors: [] }));
      fs.writeFileSync(
        path.join(proxyDir, "adaptive-selection.jsonl"),
        JSON.stringify({ v: 2, event: "adaptive_selection", workflow: "triage", run: { id: "1", attempt: 1 }, mode: "live", scope: "claude/cost/shared", role: "test", explore_allowed: true, selected: "anthropic/claude-haiku-5.5@xhigh" }) +
          "\n"
      );
      fs.writeFileSync(
        path.join(proxyDir, "model-routing.jsonl"),
        [
          { event: "model_routing", stage: "selection", provider: "anthropic", selected_provider: "anthropic", wire_model: "claude-haiku-5.5", selected_effort: "xhigh" },
          { event: "model_routing", stage: "request", request_id: "r1", provider: "anthropic", requested_model: "claude-haiku-5.5", requested_effort: "xhigh", routed: "as_selected", outcome: "completed", status: 200, ...routeExtra },
        ]
          .map(row => JSON.stringify(row))
          .join("\n") + "\n"
      );
      fs.writeFileSync(
        path.join(proxyDir, "token-usage.jsonl"),
        JSON.stringify({
          event: "token_usage",
          request_id: "r1",
          provider: "anthropic",
          model: "claude-haiku-5-5",
          status: 200,
          input_tokens: 1200,
          cache_read_tokens: 400,
          cache_write_tokens: 50,
          output_tokens: 180,
          ai_credits_this_response: 1.25,
          ...usageExtra,
        }) + "\n"
      );
      const outputPath = path.join(root, "usage/aw_session.jsonl");
      writeUnifiedSession({ rootDir: root, outputPath, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults("success"), routingObservation: true });
      const content = fs.readFileSync(outputPath, "utf8");
      const events = [...readJsonlFile(outputPath, { strict: true })];
      expect(validateSession(content)).toBe(events.length);
      return { events, evidence: sessionEvidence(events, { warn: () => {} }) };
    };

    const clean = writeRun();
    expect(clean.evidence).toMatchObject({
      observation: { outcome: "success" },
      pair: "anthropic/claude-haiku-5.5@xhigh",
      servedSelected: true,
      cost: { credits: 1.25, model_credits: 1.25, tokens: [1200, 400, 50, 180, null] },
    });

    const fallback = { requested_model: "claude-haiku-5.5", from_model: "claude-haiku-5.5", model: "claude-haiku-4.5", provider: "anthropic", reason: "model_not_supported" };
    for (const variant of [{ routeExtra: { model_fallback: fallback } }, { usageExtra: { model_fallback: fallback } }]) {
      const recovered = writeRun(variant);
      expect(recovered.evidence.observation).toEqual(skip("unknown_evidence"));
      expect(recovered.evidence.cost).toEqual({ credits: 1.25, model_credits: null, tokens: null });
      expect(recovered.evidence.servedSelected).toBeUndefined();
    }
  });

  describe("agent-output-fallback parity with the full agent artifact", () => {
    const { persistUpstreamErrorFallback } = req("./parse_token_usage.cjs");
    const { persistRoutingRefusalIndicator } = req("./log_parser_bootstrap.cjs");
    const LAYOUTS = ["sandbox/firewall/logs/api-proxy-logs", "sandbox/firewall/audit/api-proxy-logs", "sandbox/firewall-audit-logs/api-proxy-logs"];

    /**
     * Build a full-artifact run directory and a fallback-only recovery directory containing only
     * the files uploaded by `agent-output-fallback` (no `agent-session.jsonl`, no `agent-stdio.log`,
     * no native session logs, and no raw `upstream-errors.jsonl`).
     * @param {{layout?: string, agentOutput?: unknown, upstreamError?: Record<string, unknown>, sessionEvents?: unknown[]}} options
     */
    function buildFullAndFallback({ layout = PROXY_LOGS, agentOutput = { items: [], errors: [] }, upstreamError, sessionEvents = [], agentExecution }) {
      const full = fs.mkdtempSync(path.join(os.tmpdir(), "routing-full-"));
      const fallback = fs.mkdtempSync(path.join(os.tmpdir(), "routing-fallback-"));
      roots.push(full, fallback);
      const source = fixtures.runDir(routed.id);
      const awInfo = JSON.stringify(fixtures.awInfo(routed.id));
      // Write activation metadata (from the info artifact) and proxy files into the selected layout.
      fs.writeFileSync(path.join(full, "aw_info.json"), awInfo);
      fs.writeFileSync(path.join(fallback, "aw_info.json"), awInfo);
      fs.writeFileSync(path.join(full, "agent_output.json"), JSON.stringify(agentOutput));
      fs.writeFileSync(path.join(fallback, "agent_output.json"), JSON.stringify(agentOutput));
      const fullProxyDir = path.join(full, layout);
      const fallbackProxyDir = path.join(fallback, layout);
      fs.mkdirSync(fullProxyDir, { recursive: true });
      fs.mkdirSync(fallbackProxyDir, { recursive: true });
      for (const name of ["token-usage.jsonl", "model-routing.jsonl"]) {
        fs.copyFileSync(path.join(source, PROXY_LOGS, name), path.join(fullProxyDir, name));
        fs.copyFileSync(path.join(source, PROXY_LOGS, name), path.join(fallbackProxyDir, name));
      }
      if (upstreamError) {
        fs.writeFileSync(path.join(fullProxyDir, "upstream-errors.jsonl"), JSON.stringify(upstreamError) + "\n");
      }
      if (sessionEvents.length > 0) {
        fs.writeFileSync(path.join(full, "agent-session.jsonl"), sessionEvents.map(e => JSON.stringify(e)).join("\n") + "\n");
      }
      if (agentExecution) {
        fs.writeFileSync(path.join(full, "agent-errors.jsonl"), JSON.stringify({ type: "agent.execution", data: agentExecution }) + "\n");
      }
      // Run the agent-job producers on the full directory, then copy ONLY fallback-manifest files.
      persistUpstreamErrorFallback(full);
      persistRoutingRefusalIndicator(full, sessionEvents);
      for (const rel of ["agent-errors.jsonl", "agent/upstream-errors-fallback.jsonl", "agent/routing-refusal.json"]) {
        const src = path.join(full, rel);
        if (fs.existsSync(src)) {
          fs.mkdirSync(path.join(fallback, path.dirname(rel)), { recursive: true });
          fs.copyFileSync(src, path.join(fallback, rel));
        }
      }
      return { full, fallback };
    }

    const mainRequest = proxyRecords(fixtures.runDir(routed.id), "token-usage.jsonl").find(record => !record.purpose && record.model === "gpt-5.6-luna").request_id;

    it.each(LAYOUTS)("matches full-artifact verdicts in fallback-only recovery across layout %s", layout => {
      const scenarios = [
        {
          name: "report_incomplete with AWF-only HTTP 429",
          agent: "failure",
          agentOutput: { items: [{ type: "report_incomplete" }], errors: [] },
          upstreamError: { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 429, response_headers: { "x-debug": "secret-header" }, response_body: "rate limited" },
          expected: skip("rate_limited"),
        },
        {
          name: "failed agent with no terminal output and AWF-only HTTP 503",
          agent: "failure",
          agentOutput: { items: [], errors: [] },
          upstreamError: { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503, response_body: "upstream outage" },
          expected: skip("infrastructure"),
        },
        {
          name: "failed agent with no terminal output and main-agent assistant.refusal",
          agent: "failure",
          agentOutput: { items: [], errors: [] },
          sessionEvents: [{ type: "assistant.refusal", data: { reason: "content_filter", content: "Private refusal content" } }],
          expected: { outcome: "failure" },
        },
        {
          name: "failed agent with no terminal output and nested subagent refusal only",
          agent: "failure",
          agentOutput: { items: [], errors: [] },
          sessionEvents: [{ type: "assistant.refusal", data: { reason: "refusal", agentId: "subagent-1", content: "Subagent refusal" } }],
          expected: skip("unknown_evidence"),
        },
        {
          name: "failed agent with agentic_engine_timeout in agent-errors.jsonl",
          agent: "failure",
          agentOutput: { items: [], errors: [] },
          agentExecution: { categories: ["agentic_engine_timeout"], errorCodes: [], errorTypes: [], exitCode: 124 },
          expected: skip("infrastructure"),
        },
        {
          name: "failed agent with effective_tokens_limit_exceeded in agent-errors.jsonl",
          agent: "failure",
          agentOutput: { items: [], errors: [] },
          agentExecution: { categories: ["effective_tokens_limit_exceeded"], errorCodes: [], errorTypes: [], exitCode: 1 },
          expected: { outcome: "failure" },
        },
        {
          name: "report_incomplete with HTTP 429 and space-containing errorType in agent-errors.jsonl",
          agent: "failure",
          agentOutput: { items: [{ type: "report_incomplete" }], errors: [] },
          agentExecution: { categories: [], errorCodes: [429], errorTypes: ["Too Many Requests"], exitCode: 1 },
          expected: skip("rate_limited"),
        },
      ];

      const { main: validateRecovery } = req("./validate_recovery_envelopes.cjs");
      for (const scenario of scenarios) {
        const { full, fallback } = buildFullAndFallback({
          layout,
          agentOutput: scenario.agentOutput,
          upstreamError: scenario.upstreamError,
          sessionEvents: scenario.sessionEvents,
          agentExecution: scenario.agentExecution,
        });
        // Run the pre-upload recovery validator on the fallback root before collection.
        validateRecovery({ roots: [fallback] });
        const fullOut = path.join(full, "usage/aw_session.jsonl");
        const fallbackOut = path.join(fallback, "usage/aw_session.jsonl");
        writeUnifiedSession({ rootDir: full, outputPath: fullOut, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults(scenario.agent), routingObservation: true });
        writeUnifiedSession({ rootDir: fallback, outputPath: fallbackOut, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults(scenario.agent), routingObservation: true });

        const fullContent = fs.readFileSync(fullOut, "utf8");
        const fallbackContent = fs.readFileSync(fallbackOut, "utf8");
        const fullEvents = [...readJsonlFile(fullOut, { strict: true })];
        const fallbackEvents = [...readJsonlFile(fallbackOut, { strict: true })];
        expect(validateSession(fullContent)).toBe(fullEvents.length);
        expect(validateSession(fallbackContent)).toBe(fallbackEvents.length);
        expect(verdicts(fullEvents).map(e => e.data)).toEqual([scenario.expected]);
        expect(verdicts(fallbackEvents).map(e => e.data)).toEqual([scenario.expected]);
        // Fallback recovery must never copy response headers, bodies, or refusal prose.
        expect(fallbackContent).not.toContain("secret-header");
        expect(fallbackContent).not.toContain("Private refusal content");
      }
    });

    it("does not duplicate upstream errors or override full session evidence when both artifacts merge", () => {
      const { full } = buildFullAndFallback({
        agentOutput: { items: [], errors: [] },
        upstreamError: { event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503, provider: "copilot", model: "gpt-5.6-luna", error_code: "server_error" },
        sessionEvents: [{ type: "assistant.message", data: { content: "no refusal here" } }],
      });
      // Simulate a stale/conflicting refusal indicator beside a merged full agent-session.jsonl.
      fs.mkdirSync(path.join(full, "agent"), { recursive: true });
      fs.writeFileSync(path.join(full, "agent/routing-refusal.json"), '{"refused":true}\n');

      const events = collect(full, { agent: "failure" });
      const upstreamEvents = events.filter(event => event.type === "firewall.upstream_error");
      expect(upstreamEvents).toHaveLength(1);
      expect(upstreamEvents[0].data).toMatchObject({ requestId: mainRequest, httpStatus: 503, provider: "copilot", model: "gpt-5.6-luna", errorCode: "server_error" });
      expect(upstreamEvents[0].provenance.path).toContain("upstream-errors.jsonl");
      expect(verdicts(events).map(e => e.data)).toEqual([skip("infrastructure")]);

      // Remove upstream errors to confirm full agent-session.jsonl takes precedence over routing-refusal.json.
      fs.rmSync(path.join(full, PROXY_LOGS, "upstream-errors.jsonl"));
      fs.rmSync(path.join(full, "agent/upstream-errors-fallback.jsonl"));
      expect(verdicts(collect(full, { agent: "failure" })).map(e => e.data)).toEqual([skip("unknown_evidence")]);
    });

    it("rejects over-64-char fallback request_ids and ignores fallback upstream errors in protected session capture", () => {
      const { fallback } = buildFullAndFallback({
        agentOutput: { items: [], errors: [] },
      });
      const overBoundaryId = "r".repeat(65);
      fs.mkdirSync(path.join(fallback, "agent"), { recursive: true });
      fs.writeFileSync(path.join(fallback, "agent/upstream-errors-fallback.jsonl"), JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: overBoundaryId, status: 503 }) + "\n");
      const overBoundaryEvents = collect(fallback, { agent: "failure" });
      expect(overBoundaryEvents.filter(event => event.type === "firewall.upstream_error")).toEqual([]);
      expect(overBoundaryEvents.some(event => event.type === "session.collection_warning" && event.data.code === "invalid_upstream_error_fallback")).toBe(true);

      // In protected session capture, sandbox-side fallback upstream-error files are ignored.
      fs.writeFileSync(path.join(fallback, "agent-session.jsonl"), JSON.stringify({ type: "assistant.message", data: { content: "verified" } }) + "\n");
      fs.writeFileSync(path.join(fallback, "agent/upstream-errors-fallback.jsonl"), JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503 }) + "\n");
      const protectedEvents = collectUnifiedSession({
        rootDir: fallback,
        protectedSessionCapture: true,
        warn: () => {},
        dailyAIC: {},
        admission: {},
        jobResults: jobResults("failure"),
        routingObservation: true,
      }).events;
      expect(protectedEvents.filter(event => event.type === "firewall.upstream_error")).toEqual([]);
    });
  });

  it("produces identical routing.observation and model.baseline_estimate when AWF v0.29.24+ proxy-events.jsonl is present", () => {
    const restorePricing = useModelOverrides({
      "github-copilot": { models: { "claude-sonnet-4.6": { cost: { input: 3, output: 15, cache_read: 0.3, cache_write: 3.75 } } } },
    });
    try {
      const baseSource = fixtures.runDir(routed.id);
      const usageRecords = proxyRecords(baseSource, "token-usage.jsonl");
      const routingRecords = proxyRecords(baseSource, "model-routing.jsonl");
      const classifierRecord = usageRecords.find(record => record.purpose === "routing_classification");
      const mainRecord = usageRecords.find(record => !record.purpose && record.model === "gpt-5.6-luna");
      const mainRequest = mainRecord.request_id;
      // Mirror AWF persistSessionEvent: strips purpose, token counts, stage, routed, and requested_model.
      const strippedProxyEvents = [
        { timestamp: "2026-12-01T00:00:00.000Z", level: "info", event: "startup" },
        ...[classifierRecord, mainRecord].map(record => ({
          timestamp: record.timestamp,
          level: "info",
          event: "token_usage",
          request_id: record.request_id,
          provider: record.provider,
          model: record.model,
          status: record.status,
        })),
        { timestamp: mainRecord.timestamp, level: "info", event: "model_routing", request_id: mainRequest, provider: mainRecord.provider },
        { timestamp: "2026-12-01T00:00:05.000Z", level: "info", event: "ai_credit_steering", request_id: mainRequest, provider: "copilot", threshold: 80 },
      ];

      /** @param {string} dir @param {unknown[]} extraProxyEvents */
      const addProxyEvents = (dir, extraProxyEvents = []) => {
        fs.writeFileSync(path.join(dir, PROXY_LOGS, "proxy-events.jsonl"), [...strippedProxyEvents, ...extraProxyEvents].map(e => JSON.stringify(e)).join("\n") + "\n");
      };
      /** @param {unknown} [agentOutput] */
      const prepareConfigured = agentOutput => {
        const dir = prepare(baseSource, agentOutput);
        const infoPath = path.join(dir, "runtime/aw_info.json");
        fs.mkdirSync(path.dirname(infoPath), { recursive: true });
        fs.writeFileSync(infoPath, JSON.stringify({ ...fixtures.awInfo(routed.id), model_config: { routing: { enabled: true }, baseline_model: "claude-sonnet-4.6" } }));
        return dir;
      };
      const baselineOf = events => events.filter(event => event.type === "model.baseline_estimate").map(event => event.data);

      // 1. Attributable passing run: adding proxy-events.jsonl keeps outcome=success and identical baseline estimate.
      const passDir = prepareConfigured();
      const passWithoutEvents = collect(passDir);
      addProxyEvents(passDir);
      const passOut = path.join(passDir, "usage/aw_session.jsonl");
      const passWithEvents = writeUnifiedSession({ rootDir: passDir, outputPath: passOut, warn: () => {}, dailyAIC: {}, admission: {}, jobDurations: {}, jobResults: jobResults("success"), routingObservation: true });
      expect(validateSession(fs.readFileSync(passOut, "utf8"))).toBe(passWithEvents.length + 1);
      expect(verdicts(passWithEvents).map(e => e.data)).toEqual([{ outcome: "success" }]);
      expect(verdicts(passWithEvents).map(e => e.data)).toEqual(verdicts(passWithoutEvents).map(e => e.data));
      expect(baselineOf(passWithEvents)).toEqual(baselineOf(passWithoutEvents));
      // Older AWF records have no quotes. Neither proxy-events nor a local price override can supply them.
      expect(baselineOf(passWithEvents)[0]).toMatchObject({ estimated: true, baselineModel: "claude-sonnet-4.6", mainRequests: 4, pricedRequests: 0, unpricedRequests: 4, unattributedRequests: 0, complete: false });
      expect(passWithEvents.filter(e => e.type === "firewall.token_usage")).toHaveLength(passWithoutEvents.filter(e => e.type === "firewall.token_usage").length);
      expect(passWithEvents.filter(e => e.type === "firewall.model_routing")).toHaveLength(passWithoutEvents.filter(e => e.type === "firewall.model_routing").length);
      expect(passWithEvents.filter(e => e.type === "firewall.steering")).toHaveLength(1);
      expect(passWithEvents.filter(e => e.type === "firewall.event")).toHaveLength(1);

      // 2. Evidenced behavioral failure: adding proxy-events.jsonl keeps outcome=failure.
      const failDir = prepareConfigured({ items: [], errors: [] });
      fs.writeFileSync(path.join(failDir, "agent-session.jsonl"), JSON.stringify({ type: "assistant.refusal", data: { reason: "refusal" } }) + "\n");
      const failWithout = verdicts(collect(failDir, { agent: "failure" })).map(e => e.data);
      addProxyEvents(failDir);
      const failWith = verdicts(collect(failDir, { agent: "failure" })).map(e => e.data);
      expect(failWith).toEqual([{ outcome: "failure" }]);
      expect(failWith).toEqual(failWithout);

      // 3. Legitimate skip and incomplete baseline estimate (missing canonical routing record for main request) stay intact.
      const skipDir = prepareConfigured();
      fs.writeFileSync(
        path.join(skipDir, PROXY_LOGS, "model-routing.jsonl"),
        routingRecords
          .filter(record => record.request_id !== mainRequest)
          .map(r => JSON.stringify(r))
          .join("\n") + "\n"
      );
      const skipWithoutEvents = collect(skipDir);
      addProxyEvents(skipDir);
      const skipWithEvents = collect(skipDir);
      expect(verdicts(skipWithEvents).map(e => e.data)).toEqual([skip("unknown_evidence")]);
      expect(baselineOf(skipWithEvents)).toEqual(baselineOf(skipWithoutEvents));
      expect(baselineOf(skipWithEvents)[0]).toMatchObject({ complete: false, unattributedRequests: 1 });

      // 4. Infrastructure skip: dedicated upstream-errors.jsonl deduplicates proxy-events.jsonl, and
      // when absent, overlapping camelCase proxy + snake_case fallback still attributes the 503 once.
      const outageDir = prepareConfigured({ items: [], errors: [] });
      const upstreamErr = { timestamp: "2026-12-01T00:00:06.000Z", event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, provider: "copilot", status: 503 };
      fs.writeFileSync(path.join(outageDir, PROXY_LOGS, "upstream-errors.jsonl"), JSON.stringify(upstreamErr) + "\n");
      addProxyEvents(outageDir, [upstreamErr]);
      const outageEvents = collect(outageDir, { agent: "failure" });
      expect(verdicts(outageEvents).map(e => e.data)).toEqual([skip("infrastructure")]);
      expect(outageEvents.filter(e => e.type === "firewall.upstream_error")).toHaveLength(1);

      fs.rmSync(path.join(outageDir, PROXY_LOGS, "upstream-errors.jsonl"));
      fs.mkdirSync(path.join(outageDir, "agent"), { recursive: true });
      fs.writeFileSync(path.join(outageDir, "agent/upstream-errors-fallback.jsonl"), JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: mainRequest, status: 503 }) + "\n");
      addProxyEvents(outageDir, [{ timestamp: "2026-12-01T00:00:06.000Z", event: "UPSTREAM_ERROR_RESPONSE", requestId: mainRequest, provider: "copilot", httpStatus: 503 }]);
      const mixedEvents = collect(outageDir, { agent: "failure" });
      expect(verdicts(mixedEvents).map(e => e.data)).toEqual([skip("infrastructure")]);
      expect(mixedEvents.filter(e => e.type === "firewall.upstream_error")).toHaveLength(1);
    } finally {
      restorePricing();
    }
  });
});
