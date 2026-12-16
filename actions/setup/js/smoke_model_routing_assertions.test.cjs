import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  checkDetectionEvidence,
  checkModelRoutingEvidence,
  checkSessionContract,
  detectionMain,
  evaluateDetectionEvidence,
  evaluateModelRoutingEvidence,
  evaluateRequestedEffort,
  evaluateSessionContract,
  supportedEndpoints,
  main,
  normalizeEndpoint,
  servedModel,
  sessionContractMain,
} from "./smoke_model_routing_assertions.cjs";
import { piRoutedSession, postFixCopilotRoutedSession, postFixCopilotSession, preFixCopilotSession } from "./fixtures/session_contract_sessions.cjs";

const TOKEN_USAGE = "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl";
const ROUTED_ALLOWED = ["gpt-5.4-mini", "gpt-5.6-luna", "claude-haiku-4.5"];

// Fixtures mirror the record shapes from runs 38097181601 (Smoke Copilot Routed),
// 38096990663 (Smoke Pi Routed) and 38100426674 (Smoke Copilot SDK Routed):
// requests come from the agent artifact's api-proxy token-usage.jsonl, where only
// the classifier carries `purpose`; agent and sub-agent requests carry none.
const workflowInfo = (status = "selected", model = "gpt-5.6-luna", engineId = "copilot") => ({
  type: "workflow.info",
  data: {
    engineId,
    model,
    modelRouting: { status, source: "awf-routing", provider: "copilot", wireModel: model, model: `github-copilot/${model}`, effectiveEndpoint: "/responses", selectedEndpoint: "/responses", mode: "economy" },
  },
  provenance: { component: "workflow", phase: "activation", path: "aw_info.json", index: 0 },
});
const selection = (model = "gpt-5.6-luna", endpoint = "/responses") => ({
  type: "firewall.model_routing",
  data: { schema: "model-routing/v0.28.50", stage: "selection", selectedProvider: "copilot", selectedModel: `github-copilot/${model}`, wireModel: model, endpoint },
  provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index: 1 },
});
const harnessOutcome = (status = "selected") => ({
  type: "model_routing.outcome",
  data: { status, wireModel: "gpt-5.6-luna", effectiveEndpoint: "/responses", selectedEndpoint: "/responses" },
  provenance: { component: "agent", phase: "agent", path: "agent/awf-routing-outcome.json", index: 0 },
});
let nextRequestId = 0;
const usage = (model, endpoint, status = 200, extra = {}) => ({
  _schema: "token-usage/v0.28.50",
  event: "token_usage",
  request_id: `req-${++nextRequestId}`,
  provider: "copilot",
  model,
  path: endpoint,
  status,
  streaming: true,
  x_initiator: "agent",
  ...extra,
});
const classifier = (model = "gpt-5.6-luna") => usage(model, "/responses", 200, { streaming: false, purpose: "routing_classification" });
const luna = (status = 200, endpoint = "/responses", extra = {}) => usage("gpt-5.6-luna", endpoint, status, extra);
const reflect = {
  endpoints: [
    { provider: "openai", routing_models: [] },
    {
      provider: "copilot",
      routing_models: [
        { model_id: "claude-haiku-4.5", supported_endpoints: ["/chat/completions", "/v1/messages"] },
        { model_id: "gpt-5.4-mini", supported_endpoints: ["/responses", "ws:/responses"] },
        { model_id: "gpt-5.6-luna", supported_endpoints: ["/responses", "ws:/responses"] },
      ],
    },
  ],
};

// Pi: sub-agent lifecycle events keyed by invocationId (== agentId).
const piEvent = (type, invocationId, data = {}) => ({
  type,
  agentId: invocationId,
  data: { invocationId, ...data },
  provenance: { component: "agent", phase: "agent", path: "agent-session.jsonl", index: 0 },
});
const HAIKU_ID = "6d6644df-c25f-400f-a2fc-39badc717c9b";
const MINI_ID = "089f851c-786e-468f-914e-0dd9a6f38362";
const piSession = (overrides = {}) => [
  workflowInfo("selected", "gpt-5.6-luna", "pi"),
  selection(),
  piEvent("subagent.started", HAIKU_ID, { agentName: "haiku-whoami", model: "copilot/claude-haiku-4.5", resolvedModel: "claude-haiku-4.5" }),
  piEvent("subagent.configured", HAIKU_ID, { model: "claude-haiku-4.5" }),
  piEvent("subagent.request", HAIKU_ID, { agentName: "haiku-whoami", model: overrides.haikuModel ?? "claude-haiku-4-5-20251001" }),
  piEvent("subagent.completed", HAIKU_ID, { outcome: "completed", agentName: "haiku-whoami" }),
  piEvent("subagent.started", MINI_ID, { agentName: "mini-whoami", model: "copilot/gpt-5.4-mini", resolvedModel: "gpt-5.4-mini" }),
  piEvent("subagent.configured", MINI_ID, { model: "gpt-5.4-mini" }),
  piEvent("subagent.request", MINI_ID, { agentName: "mini-whoami", model: "gpt-5.4-mini" }),
  piEvent(overrides.miniFailed ? "subagent.failed" : "subagent.completed", MINI_ID, { outcome: overrides.miniFailed ? "failed" : "completed", agentName: "mini-whoami" }),
  harnessOutcome(),
];
const piHaiku = (status = 200, endpoint = "/v1/messages?beta=true") => usage("claude-haiku-4-5-20251001", endpoint, status);
const piMini = (status = 200, endpoint = "/responses") => usage("gpt-5.4-mini-2026-03-17", endpoint, status);
const piRequests = ({ haiku = [piHaiku()], mini = [piMini()] } = {}) => [classifier(), luna(), ...haiku, luna(), ...mini, luna(), luna(), luna()];

// Copilot SDK: lifecycle events keyed by agentId with a toolCallId and no
// invocationId; a second subagent.completed marked cancelled follows the first.
const SDK_AGENT_ID = "b0f874cf-5674-489c-96c8-5dabcfc14499";
const sdkEvent = (type, agentName, data = {}, agentId = SDK_AGENT_ID) => ({
  type,
  agentId,
  data: { toolCallId: "call_d67p12Dpt9jri5ih0qxHcZjb", agentName, agentDisplayName: agentName, ...data },
  provenance: { component: "agent", phase: "agent", path: "sandbox/agent/logs/copilot-session-state/events.jsonl", index: 0 },
});
const sdkSession = (agentName = "haiku-whoami") => [
  workflowInfo(),
  selection(),
  sdkEvent("subagent.started", agentName, { agentType: agentName, model: "copilot-completions/claude-haiku-4.5", modelSelectionSource: "agent_definition_default" }),
  { type: "subagent.configured", agentId: SDK_AGENT_ID, data: { model: "copilot-completions/claude-haiku-4.5", multiTurn: true }, provenance: { component: "agent", phase: "agent", path: "events.jsonl", index: 1 } },
  sdkEvent("subagent.selected", agentName, { tools: null }),
  sdkEvent("subagent.completed", agentName, { model: "copilot-completions/claude-haiku-4.5", firstDispatchedModel: "claude-haiku-4.5" }),
  sdkEvent("subagent.completed", agentName, { model: "copilot-completions/claude-haiku-4.5", firstDispatchedModel: "claude-haiku-4.5", cancelled: true }),
  harnessOutcome(),
];
const sdkHaiku = (status = 200, endpoint = "/chat/completions") => usage("claude-haiku-4.5", endpoint, status);
const sdkRequests = (haiku = [sdkHaiku()]) => [classifier(), luna(200, "/responses", { x_initiator: "user" }), ...haiku, luna(), luna()];

const copilotRequests = () => [classifier(), luna(200, "/responses", { x_initiator: "user" }), luna(), luna(), luna()];

const copilotExpectations = { engine: "copilot", allowedModels: ROUTED_ALLOWED };
const piExpectations = {
  engine: "pi",
  allowedModels: ["gpt-5.6-luna"],
  subAgents: [
    { name: "haiku-whoami", model: "claude-haiku-4.5", endpoint: "/v1/messages" },
    { name: "mini-whoami", model: "gpt-5.4-mini", endpoint: "/responses" },
  ],
};
const sdkExpectations = {
  engine: "copilot",
  allowedModels: ["gpt-5.6-luna"],
  mainEndpoint: "/responses",
  subAgents: [{ name: "haiku-whoami", model: "claude-haiku-4.5", endpoint: "/chat/completions" }],
  requireDeclaredAgentNames: true,
};
const R3_ENDPOINTS = "(/responses, ws:/responses)";

describe("smoke_model_routing_assertions", () => {
  let root;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-smoke-routing-"));
  });
  afterEach(() => {
    vi.restoreAllMocks();
    fs.rmSync(root, { recursive: true, force: true });
  });

  function write(file, entries) {
    const target = path.join(root, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, typeof entries === "string" ? entries : file.endsWith(".json") ? JSON.stringify(entries) : entries.map(entry => JSON.stringify(entry)).join("\n") + "\n");
  }

  function fixture({ session, requests, withReflect = true }) {
    write("usage/aw_session.jsonl", session);
    if (requests) write(TOKEN_USAGE, requests);
    if (withReflect) write("sandbox/firewall/awf-reflect.json", reflect);
  }

  function check(expectations) {
    return checkModelRoutingEvidence({ rootDir: root, buildSession: false, ...expectations });
  }

  const checkIds = lines => lines.map(line => line.split(" ")[1]);
  const copilotPass = () => ({ session: [workflowInfo(), selection(), harnessOutcome()], requests: copilotRequests() });

  describe("normalization", () => {
    it.each([
      ["copilot/claude-haiku-4.5", "claude-haiku-4.5"],
      ["copilot-completions/claude-haiku-4.5", "claude-haiku-4.5"],
      ["github-copilot/gpt-5.6-luna", "gpt-5.6-luna"],
      ["claude-haiku-4-5-20251001", "claude-haiku-4.5"],
      ["gpt-5.4-mini-2026-03-17", "gpt-5.4-mini"],
      ["gpt-4o-mini-2024-07-18", "gpt-4o-mini"],
      ["gpt-5.6-luna", "gpt-5.6-luna"],
    ])("serves %s as %s", (input, expected) => {
      expect(servedModel(input)).toBe(expected);
    });

    it("drops endpoint query strings", () => {
      expect(normalizeEndpoint("/v1/messages?beta=true")).toBe("/v1/messages");
      expect(normalizeEndpoint("/responses/")).toBe("/responses");
    });
  });

  describe("passing variants (real record shapes)", () => {
    it("passes routed Copilot CLI evidence with agent requests that carry no purpose", () => {
      fixture(copilotPass());
      const results = check(copilotExpectations);
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).toEqual(["E2", "R1", "R2", "R3", "R4"]);
      expect(results.passes).toContain("PASS R4 all 4 main-agent request(s) used allowed models");
    });

    it("passes routed pi evidence and attributes dated sub-agent models and query-string endpoints by model", () => {
      fixture({ session: piSession(), requests: piRequests() });
      const results = check({ ...piExpectations, executionOutcome: "success" });
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).toEqual(["E2", "C1", "E1", "R1", "R2", "R3", "R4", "S1", "S2", "S3", "S1", "S2", "S3"]);
      expect(results.passes).toEqual(
        expect.arrayContaining(["PASS R4 all 5 main-agent request(s) used allowed models", "PASS S3 sub-agent haiku-whoami request claude-haiku-4.5 /v1/messages 200", "PASS S3 sub-agent mini-whoami request gpt-5.4-mini /responses 200"])
      );
    });

    it("passes routed Copilot SDK evidence, including a second cancelled completion", () => {
      fixture({ session: sdkSession(), requests: sdkRequests() });
      const results = check({ ...sdkExpectations, executionOutcome: "success" });
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).toEqual(["E2", "C1", "E1", "R1", "R2", "R3", "R4", "M1", "S1", "S2", "S3", "S4"]);
      expect(results.passes).toEqual(expect.arrayContaining(["PASS M1 all 3 main-agent request(s) used /responses", "PASS S3 sub-agent haiku-whoami request claude-haiku-4.5 /chat/completions 200"]));
    });

    it("falls back to the selection endpoint when /reflect has no metadata", () => {
      fixture({ ...copilotPass(), withReflect: false });
      expect(check(copilotExpectations).failures).toEqual([]);
    });
  });

  describe("configuration", () => {
    it("fails C1 when a declared sub-agent model is also a routing candidate", () => {
      fixture({ session: piSession(), requests: piRequests() });
      expect(check({ ...piExpectations, allowedModels: ROUTED_ALLOWED }).failures).toEqual([
        "FAIL C1 declared sub-agent model(s) also in allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]: haiku-whoami=claude-haiku-4.5, mini-whoami=gpt-5.4-mini; sub-agent models must be disjoint from the routing candidates",
      ]);
    });

    it("fails C1 when two declared sub-agents share a normalized model", () => {
      fixture({ session: piSession(), requests: piRequests() });
      const subAgents = [
        { name: "haiku-whoami", model: "claude-haiku-4.5", endpoint: "/v1/messages" },
        { name: "mini-whoami", model: "copilot/claude-haiku-4-5-20251001", endpoint: "/v1/messages" },
      ];
      const { failures } = check({ ...piExpectations, subAgents });
      expect(failures.filter(line => line.startsWith("FAIL C1 "))).toEqual(["FAIL C1 declared sub-agents share a model: claude-haiku-4.5 (haiku-whoami, mini-whoami); each sub-agent must declare a distinct model"]);
    });
  });

  describe("wrong model", () => {
    it("fails R1 when the selected model is outside allowed-models", () => {
      fixture({
        session: [workflowInfo("selected", "gpt-5.5"), selection("gpt-5.5")],
        requests: [classifier(), usage("gpt-5.5", "/responses")],
      });
      const { failures } = check(copilotExpectations);
      expect(failures).toContainEqual(expect.stringMatching(/^FAIL R1 .*selected model gpt-5\.5 is outside allowed-models \[gpt-5\.4-mini, gpt-5\.6-luna, claude-haiku-4\.5\]/));
      expect(failures).toContainEqual(expect.stringMatching(/^FAIL R4 .*gpt-5\.5 \/responses 200/));
    });

    it("fails R3 and R4 when main-agent traffic ran on a model other than the selected one", () => {
      fixture({ session: [workflowInfo(), selection()], requests: [classifier(), usage("gpt-5.5", "/responses")] });
      expect(check(copilotExpectations).failures).toEqual([
        `FAIL R3 no 200 request for gpt-5.6-luna on a supported endpoint ${R3_ENDPOINTS}; observed: no gpt-5.6-luna requests; main-agent requests: gpt-5.5 /responses 200`,
        "FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]: gpt-5.5 /responses 200",
      ]);
    });

    it("fails R4 for a main-agent request on an out-of-policy model", () => {
      const evidence = copilotPass();
      evidence.requests.push(usage("gpt-5.5", "/responses"));
      fixture(evidence);
      expect(check(copilotExpectations).failures).toEqual(["FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]: gpt-5.5 /responses 200"]);
    });

    it("fails S3 when a sub-agent runs on a model other than its declared model", () => {
      fixture({ session: piSession({ haikuModel: "gpt-5.4-mini-2026-03-17" }), requests: piRequests({ haiku: [piMini()] }) });
      const luna200 = "gpt-5.6-luna /responses 200";
      const mini200 = "gpt-5.4-mini /responses 200";
      expect(check(piExpectations).failures).toEqual([
        `FAIL S3 sub-agent haiku-whoami: no 200 request for claude-haiku-4.5 on /v1/messages; recorded model(s) [gpt-5.4-mini-2026-03-17] differ from declared claude-haiku-4.5; observed: no claude-haiku-4.5 requests; agent requests: ${[luna200, mini200, luna200, mini200, luna200, luna200, luna200].join(", ")}`,
      ]);
    });
  });

  describe("wrong endpoint", () => {
    it("fails R3 when the selected model only ran on an unsupported endpoint", () => {
      fixture({ session: [workflowInfo(), selection()], requests: [classifier(), luna(200, "/v1/messages")] });
      expect(check(copilotExpectations).failures).toEqual([`FAIL R3 no 200 request for gpt-5.6-luna on a supported endpoint ${R3_ENDPOINTS}; observed: gpt-5.6-luna /v1/messages 200`]);
    });

    it("fails M1 when a main-agent request is not on /responses", () => {
      fixture({ session: sdkSession(), requests: [...sdkRequests(), luna(200, "/chat/completions")] });
      expect(check(sdkExpectations).failures).toEqual(["FAIL M1 main-agent request(s) not on /responses; observed: gpt-5.6-luna /chat/completions 200"]);
    });

    it("fails S3 and names the sub-agent, model and endpoint when the SDK sub-agent only hit /responses with 400", () => {
      fixture({ session: sdkSession(), requests: sdkRequests([sdkHaiku(400, "/responses")]) });
      expect(check(sdkExpectations).failures).toEqual(["FAIL S3 sub-agent haiku-whoami: no 200 request for claude-haiku-4.5 on /chat/completions; observed: /responses 400"]);
    });

    it("fails S3 when the pi sub-agent used an endpoint other than its declared one", () => {
      fixture({ session: piSession(), requests: piRequests({ haiku: [piHaiku(200, "/chat/completions")] }) });
      expect(check(piExpectations).failures).toEqual(["FAIL S3 sub-agent haiku-whoami: no 200 request for claude-haiku-4.5 on /v1/messages; observed: /chat/completions 200"]);
    });
  });

  describe("non-200 status", () => {
    it("fails R3 when every selected-model request failed", () => {
      fixture({ session: [workflowInfo(), selection()], requests: [classifier(), luna(500), luna(429)] });
      expect(check(copilotExpectations).failures).toEqual([`FAIL R3 no 200 request for gpt-5.6-luna on a supported endpoint ${R3_ENDPOINTS}; observed: gpt-5.6-luna /responses 500, gpt-5.6-luna /responses 429`]);
    });

    it("fails S3 when the pi sub-agent request returned 400", () => {
      fixture({ session: piSession(), requests: piRequests({ haiku: [piHaiku(400)] }) });
      expect(check(piExpectations).failures).toEqual(["FAIL S3 sub-agent haiku-whoami: no 200 request for claude-haiku-4.5 on /v1/messages; observed: /v1/messages 400"]);
    });
  });

  describe("no agent requests", () => {
    it("fails R3 and R4 when only the classifier request was recorded", () => {
      fixture({ session: [workflowInfo(), selection()], requests: [classifier()] });
      expect(check(copilotExpectations).failures).toEqual([
        `FAIL R3 no 200 request for gpt-5.6-luna on a supported endpoint ${R3_ENDPOINTS}; observed: no gpt-5.6-luna requests; main-agent requests: none (agent requests: none)`,
        "FAIL R4 no main-agent requests to check against allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]; observed agent requests: none",
      ]);
    });

    it("fails R3, R4, M1 and S3 for the SDK smoke when only the classifier request was recorded", () => {
      fixture({ session: sdkSession(), requests: [classifier()] });
      const { failures } = check(sdkExpectations);
      expect(checkIds(failures)).toEqual(["R3", "R4", "M1", "S3"]);
      expect(failures).toContain("FAIL M1 no main-agent requests to check for /responses; observed agent requests: none");
      expect(failures).toContain("FAIL S3 sub-agent haiku-whoami: no 200 request for claude-haiku-4.5 on /chat/completions; observed: no claude-haiku-4.5 requests; agent requests: none");
    });

    it("fails R3 and R4 when all agent traffic is attributed to sub-agents", () => {
      fixture({ session: piSession(), requests: [classifier(), piHaiku(), piMini()] });
      const observed = "claude-haiku-4.5 /v1/messages 200, gpt-5.4-mini /responses 200";
      expect(check(piExpectations).failures).toEqual([
        `FAIL R3 no 200 request for gpt-5.6-luna on a supported endpoint ${R3_ENDPOINTS}; observed: no gpt-5.6-luna requests; main-agent requests: none (agent requests: ${observed})`,
        `FAIL R4 no main-agent requests to check against allowed-models [gpt-5.6-luna]; observed agent requests: ${observed}`,
      ]);
    });
  });

  describe("request correlation", () => {
    it("prefers lifecycle request IDs over model attribution when the session records them", () => {
      const correlated = usage("gpt-5.5", "/responses", 500);
      const session = sdkSession();
      session[2].data.requestId = correlated.request_id;
      fixture({ session, requests: [classifier(), luna(), correlated, sdkHaiku()] });
      const { failures } = check(sdkExpectations);
      expect(failures).toContain("FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.6-luna]: claude-haiku-4.5 /chat/completions 200");
      expect(failures).toContain("FAIL S3 sub-agent haiku-whoami: no 200 request for claude-haiku-4.5 on /chat/completions; observed: no claude-haiku-4.5 requests; requests correlated to sub-agent haiku-whoami: gpt-5.5 /responses 500");
    });

    it("attributes proxy records that carry the sub-agent ID and keeps other traffic on the main agent", () => {
      fixture({ session: sdkSession(), requests: [classifier(), luna(), usage("claude-haiku-4.5", "/chat/completions", 200, { agent_id: SDK_AGENT_ID }), sdkHaiku()] });
      const { passes, failures } = check({ ...sdkExpectations, mainEndpoint: undefined });
      expect(failures).toEqual(["FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.6-luna]: claude-haiku-4.5 /chat/completions 200"]);
      expect(passes).toContain("PASS S3 sub-agent haiku-whoami request claude-haiku-4.5 /chat/completions 200");
    });
  });

  describe("sub-agent lifecycle", () => {
    it("fails S2 when a sub-agent failed", () => {
      fixture({ session: piSession({ miniFailed: true }), requests: piRequests() });
      expect(check(piExpectations).failures).toEqual([expect.stringMatching(/^FAIL S2 sub-agent mini-whoami: completed=0 failed=1; observed events: .*subagent\.failed\(agentName=mini-whoami outcome=failed\)/)]);
    });

    it("fails S1 and S2 when a sub-agent never ran", () => {
      fixture({ session: piSession().filter(event => event.agentId !== MINI_ID), requests: piRequests() });
      const { failures } = check(piExpectations);
      expect(failures).toContainEqual("FAIL S1 sub-agent mini-whoami: expected exactly 1 subagent.started, observed 0; observed agent names: [haiku-whoami]");
      expect(failures).toContainEqual(expect.stringMatching(/^FAIL S2 sub-agent mini-whoami: never started/));
    });

    it("fails S1 when a sub-agent ran twice", () => {
      const session = [...sdkSession(), sdkEvent("subagent.started", "haiku-whoami", { model: "claude-haiku-4.5" }, "agent-2"), sdkEvent("subagent.completed", "haiku-whoami", {}, "agent-2")];
      fixture({ session, requests: sdkRequests() });
      expect(check(sdkExpectations).failures).toEqual(["FAIL S1 sub-agent haiku-whoami: expected exactly 1 subagent.started, observed 2; observed agent names: [haiku-whoami]"]);
    });

    it("fails S4 when SDK events carry a per-call display name instead of the declared agent name", () => {
      fixture({ session: sdkSession("Haiku-whoami call 1"), requests: sdkRequests() });
      const { failures } = check(sdkExpectations);
      expect(failures).toContainEqual("FAIL S4 sub-agent haiku-whoami: no events carry the declared agent name; observed agent names: [Haiku-whoami call 1]");
      expect(failures).toContainEqual("FAIL S4 sub-agent events carry undeclared agent name(s); declared: [haiku-whoami]; observed: subagent.started(agentName=Haiku-whoami call 1 model=copilot-completions/claude-haiku-4.5)");
    });
  });

  describe("routing evidence", () => {
    it("fails R1 and R3 when the firewall selection event is missing", () => {
      fixture({ session: [workflowInfo()], requests: copilotRequests() });
      const { failures } = check(copilotExpectations);
      expect(failures).toContain("FAIL R1 routing not selected: no firewall model_routing selection record with a selected model (observed 0 selection record(s))");
      expect(failures).toContainEqual(expect.stringMatching(/^FAIL R3 no selected model to verify; observed main-agent requests: gpt-5\.6-luna \/responses 200/));
    });

    it("fails R1 when the runner-written routing event is missing", () => {
      fixture({ session: [selection()], requests: copilotRequests() });
      expect(check(copilotExpectations).failures).toEqual(["FAIL R1 routing not selected: runner-written routing status is missing, expected selected"]);
    });

    it("fails R1 when only the agent-written routing outcome reports selection", () => {
      const forgedSelection = { ...selection(), provenance: { component: "agent", phase: "agent", path: "agent/model-routing.jsonl", index: 0 } };
      const agentInfo = { ...workflowInfo(), provenance: { component: "workflow", phase: "agent", path: "agent/aw_info.json", index: 0 } };
      fixture({ session: [agentInfo, forgedSelection, harnessOutcome("selected")], requests: copilotRequests() });
      const { failures } = check(copilotExpectations);
      expect(failures).toContain(
        "FAIL R1 routing not selected: runner-written routing status is missing, expected selected; no firewall model_routing selection record with a selected model (observed 0 selection record(s)); ignored agent-written model_routing.outcome (status=selected)"
      );
      expect(failures).toContainEqual(expect.stringMatching(/^FAIL R3 no selected model to verify/));
    });

    it("fails R1 when the runner reports a routing failure", () => {
      fixture({ session: [workflowInfo("failed"), selection()], requests: copilotRequests() });
      expect(check(copilotExpectations).failures).toEqual(["FAIL R1 routing not selected: runner-written routing status is failed, expected selected"]);
    });

    it.each([
      [0, () => []],
      [2, () => [classifier(), classifier("gpt-5.4-mini")]],
    ])("fails R2 when the classifier ran %i times", (count, classifiers) => {
      fixture({ session: [workflowInfo(), selection()], requests: [...classifiers(), luna()] });
      const { failures } = check(copilotExpectations);
      expect(failures).toHaveLength(1);
      expect(failures[0]).toMatch(new RegExp(`^FAIL R2 expected exactly 1 routing_classification request, observed ${count}`));
    });

    it("ignores the classifier request when checking out-of-policy models", () => {
      fixture({ session: [workflowInfo(), selection()], requests: [classifier("gpt-5-mini"), luna()] });
      expect(check(copilotExpectations).failures).toEqual([]);
    });
  });

  describe("evidence files", () => {
    it("fails E2 when token-usage.jsonl is missing", () => {
      fixture({ session: [workflowInfo(), selection()] });
      const { failures } = check(copilotExpectations);
      expect(failures[0]).toMatch(/^FAIL E2 evidence: missing api-proxy token-usage\.jsonl/);
      expect(failures).toContain("FAIL R2 expected exactly 1 routing_classification request, observed 0: none");
    });

    it("fails E2 when the unified session is missing or broken", () => {
      write(TOKEN_USAGE, copilotRequests());
      expect(check(copilotExpectations).failures[0]).toBe("FAIL E2 evidence: missing usage/aw_session.jsonl");
      write("usage/aw_session.jsonl", "{not json\n");
      expect(check(copilotExpectations).failures[0]).toMatch(/^FAIL E2 evidence: .*aw_session\.jsonl:1 is not valid JSON/);
    });

    it("fails E1 when agent execution did not succeed", () => {
      fixture(copilotPass());
      expect(check({ ...copilotExpectations, executionOutcome: "failure" }).failures).toEqual(["FAIL E1 agent execution outcome is failure, expected success"]);
    });

    it("builds the unified session from runner and proxy sources and ignores the harness outcome", () => {
      write("aw_info.json", { engine_id: "copilot", model_routing: { status: "selected", source: "awf-routing", wire_model: "gpt-5.6-luna" } });
      write("sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", [{ _schema: "model-routing/v0.28.50", event: "model_routing", stage: "selection", selected_model: "github-copilot/gpt-5.6-luna", endpoint: "/responses" }]);
      write(TOKEN_USAGE, copilotRequests());
      expect(checkModelRoutingEvidence({ rootDir: root, engine: "copilot", allowedModels: ROUTED_ALLOWED }).failures).toEqual([]);
      expect(fs.existsSync(path.join(root, "usage/aw_session.jsonl"))).toBe(true);

      fs.rmSync(path.join(root, "aw_info.json"));
      fs.rmSync(path.join(root, "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl"));
      write("agent/awf-routing-outcome.json", { status: "selected", wire_model: "gpt-5.6-luna" });
      const { failures } = checkModelRoutingEvidence({ rootDir: root, engine: "copilot", allowedModels: ROUTED_ALLOWED });
      expect(failures).toContainEqual(expect.stringMatching(/^FAIL R1 routing not selected: runner-written routing status is missing.*ignored agent-written model_routing\.outcome \(status=selected\)$/));
    });
  });

  // Claude engine: real records from pkg/cli/testdata/model_routing_golden/claude-awf-selected-messages
  // (run 37971713032). AWF selects /chat/completions; Claude Code calls /v1/messages.
  describe("claude engine (real record shapes)", () => {
    const goldenDir = fileURLToPath(new URL("../../../pkg/cli/testdata/model_routing_golden/claude-awf-selected-messages/", import.meta.url));
    const claudeExpectations = { engine: "claude", allowedModels: ["claude-sonnet-5"], mainEndpoint: "/v1/messages", executionOutcome: "success" };
    // /reflect routing_models from sandbox run 38003537540 (sandbox/firewall/awf-reflect.json).
    const claudeReflect = {
      endpoints: [
        {
          provider: "copilot",
          routing_models: [
            { model_id: "claude-haiku-4.5", supported_endpoints: ["/chat/completions", "/v1/messages"] },
            { model_id: "claude-sonnet-5", supported_endpoints: ["/v1/messages", "/chat/completions"] },
            { model_id: "claude-opus-5", supported_endpoints: ["/v1/messages", "/chat/completions"] },
          ],
        },
      ],
    };
    const ROUTING = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    const golden = file => fs.readFileSync(path.join(goldenDir, file), "utf8");
    // The golden capture dropped `event`; AWF v0.28.50 writes `"event":"model_routing"`
    // on every record (see the unredacted copilot-routed-gpt-responses golden).
    const routingRecords = () =>
      golden(ROUTING)
        .split("\n")
        .filter(Boolean)
        .map(line => ({ event: "model_routing", ...JSON.parse(line) }));

    function claudeFixture({ awInfo = JSON.parse(golden("aw_info.json")), tokenUsage = golden(TOKEN_USAGE) } = {}) {
      write("aw_info.json", awInfo);
      write(ROUTING, routingRecords());
      write(TOKEN_USAGE, tokenUsage);
      write("agent/awf-routing-outcome.json", golden("agent/awf-routing-outcome.json"));
      write("sandbox/firewall/awf-reflect.json", claudeReflect);
    }

    const claudeCheck = () => checkModelRoutingEvidence({ rootDir: root, ...claudeExpectations });

    it("passes every check for a routed Claude run on /v1/messages", () => {
      claudeFixture();
      const results = claudeCheck();
      expect(results.failures).toEqual([]);
      expect(results.passes).toEqual([
        "PASS E2 evidence: unified session and api-proxy token usage present",
        "PASS E1 agent execution outcome is success",
        "PASS R1 routing selected claude-sonnet-5 (runner status=selected, endpoint=/chat/completions)",
        "PASS R2 one routing_classification request: claude-opus-5 /chat/completions 200",
        "PASS R3 main-agent request on selected model: claude-sonnet-5 /v1/messages 200",
        "PASS R4 all 3 main-agent request(s) used allowed models",
        "PASS M1 all 3 main-agent request(s) used /v1/messages",
      ]);
    });

    it("fails only M1 when main-agent traffic ran on /chat/completions", () => {
      claudeFixture({ tokenUsage: golden(TOKEN_USAGE).replaceAll('"path":"/v1/messages?beta=true"', '"path":"/chat/completions"') });
      const { passes, failures } = claudeCheck();
      expect(failures).toEqual(["FAIL M1 main-agent request(s) not on /v1/messages; observed: claude-sonnet-5 /chat/completions 200, claude-sonnet-5 /chat/completions 200, claude-sonnet-5 /chat/completions 200"]);
      expect(passes).toContain("PASS R3 main-agent request on selected model: claude-sonnet-5 /chat/completions 200");
    });

    it("fails R1 when the runner records the #67012 rejected shape and the agent-written outcome says selected", () => {
      const awInfo = JSON.parse(golden("aw_info.json"));
      awInfo.model = "agent";
      awInfo.model_routing = { status: "rejected", failure_code: "unsupported_endpoint", detail: "AWF model routing endpoint /chat/completions is not supported by this engine" };
      claudeFixture({ awInfo });
      expect(claudeCheck().failures).toEqual(["FAIL R1 routing not selected: runner-written routing status is rejected, expected selected; ignored agent-written model_routing.outcome (status=selected)"]);
    });
  });

  // Native provider routing. No native routed run has been captured yet, so the
  // records are derived from captured Copilot runs by changing only the provider
  // and model identity fields AWF writes for a native route (provider-scoped
  // selection/request records, bare wire_model, `<provider>/<wire_model>` selected
  // model) and the effort; /reflect native endpoints use AWF's
  // buildRoutingModelMetadata shape, whose supported_endpoints are protocol names.
  describe("native provider routing (derived record shapes)", () => {
    const ROUTING = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    const sonnet = { model_id: "claude-sonnet-5", source: "maintained", supported_endpoints: ["messages"], supported_reasoning_efforts: ["low", "medium", "high", "max"], context_window_tokens: 1000000, candidate_metadata_complete: true };
    const gpt54 = {
      model_id: "gpt-5.4",
      source: "maintained",
      supported_endpoints: ["chat_completions", "responses"],
      supported_reasoning_efforts: ["none", "low", "medium", "high", "xhigh"],
      context_window_tokens: 1050000,
      candidate_metadata_complete: true,
    };
    const nativeReflect = ({ anthropic = {}, openai = {} } = {}) => ({
      endpoints: [
        { provider: "openai", port: 10000, base_url: "http://api-proxy:10000", configured: false, models: null, routing_models: null, ...openai },
        { provider: "anthropic", port: 10001, base_url: "http://api-proxy:10001", configured: true, models: ["claude-haiku-4-5", "claude-sonnet-5"], routing_models: [sonnet], ...anthropic },
        // A Copilot listener advertising the same model must not satisfy native checks.
        { provider: "copilot", port: 10002, base_url: "http://api-proxy:10002", configured: false, models: ["claude-sonnet-5"], routing_models: [{ model_id: "claude-sonnet-5", supported_endpoints: ["/chat/completions"] }] },
      ],
    });
    const openaiReflect = () =>
      nativeReflect({
        openai: { configured: true, models: ["gpt-5.4", "gpt-5.4-mini"], routing_models: [gpt54] },
        anthropic: { configured: false, models: null, routing_models: null },
      });
    const claudeGoldenDir = fileURLToPath(new URL("../../../pkg/cli/testdata/model_routing_golden/claude-awf-selected-messages/", import.meta.url));
    const claudeGolden = file => fs.readFileSync(path.join(claudeGoldenDir, file), "utf8");
    // claude-awf-selected-messages moved to Anthropic: the selection is on native Messages
    // (no Copilot endpoint override) at the economy mode the smoke requests.
    const toAnthropic = text =>
      text
        .replaceAll('"provider":"copilot"', '"provider":"anthropic"')
        .replaceAll('"selected_provider":"copilot"', '"selected_provider":"anthropic"')
        .replaceAll("github-copilot/claude-opus-5", "anthropic/claude-sonnet-5")
        .replaceAll("github-copilot/claude-sonnet-5", "anthropic/claude-sonnet-5")
        .replaceAll('"model":"claude-opus-5","path":"/chat/completions"', '"model":"claude-sonnet-5","path":"/v1/messages"')
        .replaceAll('"endpoint":"/chat/completions"', '"endpoint":"/v1/messages"')
        .replaceAll('"deviations":["endpoint"]', '"deviations":[]')
        .replaceAll('"mode":"auto"', '"mode":"economy"');
    const anthropicAwInfo = () => {
      const awInfo = JSON.parse(claudeGolden("aw_info.json"));
      awInfo.model_routing = { ...awInfo.model_routing, provider: "anthropic", model: "anthropic/claude-sonnet-5", endpoint: "/v1/messages" };
      delete awInfo.model_routing.selected_endpoint;
      return awInfo;
    };

    function anthropicFixture({ routing = toAnthropic(claudeGolden(ROUTING)), tokenUsage = toAnthropic(claudeGolden(TOKEN_USAGE)), reflectData = nativeReflect() } = {}) {
      write("aw_info.json", anthropicAwInfo());
      write(
        ROUTING,
        routing
          .split("\n")
          .filter(Boolean)
          .map(line => ({ event: "model_routing", ...JSON.parse(line) }))
      );
      write(TOKEN_USAGE, tokenUsage);
      write("agent/awf-routing-outcome.json", { status: "selected", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "medium", applied_effort: "medium" });
      write("sandbox/firewall/awf-reflect.json", reflectData);
    }
    const anthropicExpectations = {
      engine: "claude",
      executionOutcome: "success",
      allowedModels: ["claude-sonnet-5"],
      mainEndpoint: "/v1/messages",
      routingMode: "economy",
      nativeProvider: "anthropic",
      expectRequestedEffortMatchesSelection: true,
    };
    const anthropicCheck = (extra = {}) => checkModelRoutingEvidence({ rootDir: root, ...anthropicExpectations, ...extra });

    const copilotFixtureDir = fileURLToPath(new URL("./fixtures/copilot-routed-run-39147795806/", import.meta.url));
    const copilotFixture = file => fs.readFileSync(path.join(copilotFixtureDir, file), "utf8");
    // copilot-routed-run-39147795806 moved to OpenAI: gpt-5.4 at its maintained high effort.
    const toOpenAI = text =>
      text
        .replaceAll('"provider":"copilot"', '"provider":"openai"')
        .replaceAll('"selected_provider":"copilot"', '"selected_provider":"openai"')
        .replaceAll("github-copilot/gpt-5.6-luna", "openai/gpt-5.4")
        .replaceAll('"gpt-5.6-luna"', '"gpt-5.4"')
        .replaceAll('"selected_effort":"max"', '"selected_effort":"high"')
        .replaceAll('"requested_effort":"max"', '"requested_effort":"high"');
    function openaiFixture({ tokenUsage = toOpenAI(copilotFixture("token-usage.jsonl")) } = {}) {
      const awInfo = JSON.parse(copilotFixture("aw_info.json"));
      Object.assign(awInfo, {
        engine_id: "codex",
        model: "gpt-5.4",
        requested_model: "agent",
        routed_model: "gpt-5.4",
        model_routing: { status: "selected", source: "awf-routing", provider: "openai", wire_model: "gpt-5.4", model: "openai/gpt-5.4", effort: "high", endpoint: "/responses", mode: "economy" },
      });
      write("aw_info.json", awInfo);
      write(ROUTING, toOpenAI(copilotFixture("model-routing.jsonl")));
      write(TOKEN_USAGE, tokenUsage);
      write("agent/awf-routing-outcome.json", { status: "selected", wire_model: "gpt-5.4", endpoint: "/responses", selected_endpoint: "/responses", effort: "high", applied_effort: "high" });
      write("sandbox/firewall/awf-reflect.json", openaiReflect());
    }
    const openaiCheck = () =>
      checkModelRoutingEvidence({
        rootDir: root,
        engine: "codex",
        executionOutcome: "success",
        allowedModels: ["gpt-5.4"],
        mainEndpoint: "/responses",
        routingMode: "economy",
        nativeProvider: "openai",
        expectRequestedEffortMatchesSelection: true,
      });

    it("maps native protocol names to request paths only for the native provider", () => {
      expect([...supportedEndpoints("claude-sonnet-5", null, nativeReflect(), "anthropic")]).toEqual(["/v1/messages"]);
      expect([...supportedEndpoints("gpt-5.4", null, openaiReflect(), "openai")]).toEqual(["/chat/completions", "/v1/chat/completions", "/responses", "/v1/responses"]);
      expect([...supportedEndpoints("claude-sonnet-5", null, nativeReflect())]).toEqual(["/v1/messages", "/chat/completions"]);
    });

    it("passes every check for a native Anthropic route on Messages", () => {
      anthropicFixture();
      const results = anthropicCheck();
      expect(results.failures).toEqual([]);
      expect(results.passes).toEqual([
        "PASS E2 evidence: unified session and api-proxy token usage present",
        "PASS E1 agent execution outcome is success",
        "PASS R1 routing selected claude-sonnet-5 (runner status=selected, endpoint=/v1/messages)",
        "PASS R2 one routing_classification request: claude-sonnet-5 /v1/messages 200",
        "PASS R3 main-agent request on selected model: claude-sonnet-5 /v1/messages 200",
        "PASS R4 all 3 main-agent request(s) used allowed models",
        "PASS M1 all 3 main-agent request(s) used /v1/messages",
        "PASS P1 requested mode economy; recommended profile economy and selected effort medium are valid for claude-sonnet-5",
        "PASS N1 native anthropic selection anthropic/claude-sonnet-5 (wire_model=claude-sonnet-5, effort=medium)",
        "PASS N2 all 3 main-agent request(s) and 3 request event(s) used anthropic claude-sonnet-5",
        "PASS N3 anthropic endpoint http://api-proxy:10001 lists claude-sonnet-5 with complete routing metadata",
        "PASS H3 all 3 main-agent request(s) requested the selected effort medium",
      ]);
    });

    it("fails N1 and N2 for the captured Copilot route even though the provider-blind checks pass", () => {
      const routing = claudeGolden(ROUTING).replaceAll('"mode":"auto"', '"mode":"economy"');
      anthropicFixture({ routing, tokenUsage: claudeGolden(TOKEN_USAGE) });
      const { passes, failures } = anthropicCheck();
      expect(checkIds(passes)).toEqual(expect.arrayContaining(["R1", "R3", "R4", "M1", "N3", "H3"]));
      expect(failures).toEqual([
        "FAIL N1 native anthropic selection: selection provider is copilot, expected anthropic; selected_provider is copilot, expected anthropic; selected_model is github-copilot/claude-sonnet-5, expected anthropic/claude-sonnet-5",
        "FAIL N2 token-usage record(s) not on anthropic claude-sonnet-5: copilot claude-sonnet-5, copilot claude-sonnet-5, copilot claude-sonnet-5; request event(s) not on anthropic claude-sonnet-5: copilot claude-sonnet-5, copilot claude-sonnet-5, copilot claude-sonnet-5",
      ]);
    });

    it("compares exact native wire IDs instead of Copilot-normalized names", () => {
      const toDash = text => toAnthropic(text).replaceAll("claude-sonnet-5", "claude-sonnet-5-5");
      anthropicFixture({
        routing: toDash(claudeGolden(ROUTING)),
        tokenUsage: toDash(claudeGolden(TOKEN_USAGE)),
        reflectData: nativeReflect({ anthropic: { models: ["claude-sonnet-5-5"], routing_models: [{ ...sonnet, model_id: "claude-sonnet-5-5" }] } }),
      });
      // allowed-models in Copilot dot form must not authorize the native dash-form wire ID.
      const { failures } = anthropicCheck({ allowedModels: ["claude-sonnet-5.5"] });
      expect(failures).toEqual(["FAIL N1 native anthropic selection: wire_model claude-sonnet-5-5 is not exactly one of allowed-models [claude-sonnet-5.5]"]);
      expect(anthropicCheck({ allowedModels: ["claude-sonnet-5-5"] }).failures).toEqual([]);
    });

    it("fails N3 and the metadata-based checks when the native endpoint is not configured", () => {
      anthropicFixture({ reflectData: nativeReflect({ anthropic: { configured: false } }) });
      const { failures } = anthropicCheck();
      expect(failures).toEqual(["FAIL N3 /reflect has no configured anthropic endpoint (observed: configured=false)"]);
    });

    it("does not read native metadata from another provider's endpoint", () => {
      anthropicFixture({ reflectData: nativeReflect({ anthropic: { routing_models: [] } }) });
      const { failures } = anthropicCheck();
      // R3 falls back to the selection's endpoint when /reflect has no metadata.
      expect(checkIds(failures)).toEqual(["P1", "N3"]);
      expect(failures[0]).toBe("FAIL P1 no /reflect supported_reasoning_efforts for claude-sonnet-5 to check selected effort medium against");
    });

    it("fails N1 and H3 when the native selection or request carries no effort", () => {
      anthropicFixture({ routing: toAnthropic(claudeGolden(ROUTING)).replaceAll('"selected_effort":"medium"', '"selected_effort":null').replace('"requested_effort":"medium"', '"requested_effort":"low"') });
      const { failures } = anthropicCheck();
      expect(failures).toEqual(expect.arrayContaining(["FAIL N1 native anthropic selection: selected effort is null; native routing metadata advertises efforts for every allowed model"]));
      expect(checkIds(failures)).toEqual(expect.arrayContaining(["N1", "P1", "H3"]));
    });

    it("passes every check for a native OpenAI route on Responses", () => {
      openaiFixture();
      const results = openaiCheck();
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).toEqual(["E2", "E1", "R1", "R2", "R3", "R4", "M1", "P1", "N1", "N2", "N3", "H3"]);
      expect(results.passes).toContain("PASS N1 native openai selection openai/gpt-5.4 (wire_model=gpt-5.4, effort=high)");
      expect(results.passes).toContain("PASS H3 all 4 main-agent request(s) requested the selected effort high");
    });

    it("fails N2 when a main-agent request reached Copilot instead of OpenAI", () => {
      const lines = toOpenAI(copilotFixture("token-usage.jsonl")).split("\n").filter(Boolean);
      lines[1] = lines[1].replace('"provider":"openai"', '"provider":"copilot"');
      openaiFixture({ tokenUsage: lines.join("\n") + "\n" });
      const { failures } = openaiCheck();
      expect(failures).toEqual(["FAIL N2 token-usage record(s) not on openai gpt-5.4: copilot gpt-5.4"]);
    });

    it("requires native-provider inventory for U2", () => {
      const inventory = endpoints => ({ type: "model.inventory", data: { endpoints }, provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/awf-reflect.json", index: 0 } });
      const expectations = { expectModelInventory: true, nativeProvider: "openai", resolutionRoles: [] };
      const copilotOnly = evaluateSessionContract({ events: [inventory([{ provider: "copilot", configured: true, models: ["gpt-5.4"] }])], expectations });
      expect(copilotOnly.failures).toEqual(["FAIL U2 agent-phase model.inventory from sandbox/firewall/awf-reflect.json has no configured openai endpoint with models; observed endpoints: copilot configured=true models=1"]);
      const native = evaluateSessionContract({ events: [inventory([{ provider: "openai", configured: true, models: ["gpt-5.4", "gpt-5.4-mini"] }])], expectations });
      expect(native.failures).toEqual([]);
      expect(native.passes).toContain("PASS U2 one agent-phase model.inventory from sandbox/firewall/awf-reflect.json; openai endpoint configured with 2 model(s)");
    });
  });

  // Routed Codex: raw records from pkg/cli/testdata/model_routing_golden/copilot-routed-gpt-responses
  // (run 37886511291, gpt-5.6-luna on /responses). Derived fixture: the selection and request
  // records' raw `selected_effort` / `requested_effort` are changed from high to the effort under
  // test, aw_info.json names the codex engine, and the harness outcome records `effort` /
  // `applied_effort` as codex_harness.cjs writes them. No recorded routed Codex run exists yet.
  describe("routed codex smoke (derived from copilot-routed-gpt-responses)", () => {
    const goldenDir = fileURLToPath(new URL("../../../pkg/cli/testdata/model_routing_golden/copilot-routed-gpt-responses/", import.meta.url));
    const ROUTING = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    const golden = file => fs.readFileSync(path.join(goldenDir, file), "utf8");
    const GPT_56 = ["gpt-5.6-luna", "gpt-5.6-terra", "gpt-5.6-sol"];
    const codexExpectations = { engine: "codex", allowedModels: GPT_56, mainEndpoint: "/responses", executionOutcome: "success", expectSelectedEffort: "max", expectRequestedEffortMatchesSelection: true };
    const lunaReflect = {
      endpoints: [{ provider: "copilot", routing_models: [{ model_id: "gpt-5.6-luna", supported_endpoints: ["/responses", "ws:/responses"], supported_reasoning_efforts: ["none", "low", "medium", "high", "xhigh", "max"] }] }],
    };

    function codexFixture({ selectedEffort = "max" } = {}) {
      const awInfo = JSON.parse(golden("aw_info.json"));
      awInfo.engine_id = "codex";
      awInfo.model_routing = { ...awInfo.model_routing, effort: selectedEffort };
      write("aw_info.json", awInfo);
      const records = golden(ROUTING)
        .split("\n")
        .filter(Boolean)
        .map(line => JSON.parse(line))
        .map(record => (record.stage === "selection" || record.stage === "request" ? { ...record, selected_effort: selectedEffort, ...(record.stage === "request" ? { requested_effort: selectedEffort } : {}) } : record));
      write(ROUTING, records);
      write(TOKEN_USAGE, golden(TOKEN_USAGE));
      write("sandbox/firewall/awf-reflect.json", lunaReflect);
    }

    const codexCheck = (expectations = {}) => checkModelRoutingEvidence({ rootDir: root, ...codexExpectations, ...expectations });

    it.each(["max", "none"])("routed_codex_smoke_checks_proxy-selected effort (%s)", effort => {
      codexFixture({ selectedEffort: effort });
      const results = codexCheck({ expectSelectedEffort: effort });
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).toEqual(["E2", "E1", "R1", "R2", "R3", "R4", "M1", "H2", "H3"]);
      expect(results.passes).toContain(`PASS H2 proxy-selected effort ${effort} is the covered effort`);
      expect(results.passes).toContain("PASS R3 main-agent request on selected model: gpt-5.6-luna /responses 200");
    });

    it("routed_codex_smoke_checks_proxy-selected effort: the workflow configures routed Codex on GitHub with gpt-5.6 candidates", () => {
      const workflow = fs.readFileSync(new URL("../../../.github/workflows/smoke-codex-routed.md", import.meta.url), "utf8");
      const frontmatter = workflow.split(/^---\r?$/m)[1];
      expect(frontmatter).toMatch(/^engine:\r?\n  id: codex\r?\n  model-provider: github$/m);
      expect(frontmatter).toMatch(/^model: router\/robust$/m);
      expect(frontmatter).toMatch(/^model-routing:\r?\n  allowed-models: \[gpt-5\.6-luna, gpt-5\.6-terra, gpt-5\.6-sol\]$/m);
      expect(workflow).toContain('engine: "codex"');
      expect(workflow).toContain('allowedModels: ["gpt-5.6-luna", "gpt-5.6-terra", "gpt-5.6-sol"]');
      expect(workflow).toContain('mainEndpoint: "/responses"');
      expect(workflow).not.toContain("expectAppliedEffort");
      expect(workflow).toContain('expectSelectedEffort: "max"');
      expect(workflow).toContain("expectRequestedEffortMatchesSelection: true");
    });

    it("fails only H2 when the proxy selected high instead of the covered max", () => {
      codexFixture({ selectedEffort: "high" });
      expect(codexCheck().failures).toEqual(["FAIL H2 proxy-selected effort high, expected max: this run does not cover the max path"]);
    });

    it("ignores agent-writable harness outcome for pass/fail", () => {
      codexFixture();
      write("agent/awf-routing-outcome.json", { status: "rejected", wire_model: "attacker-model", applied_effort: "high" });
      const results = codexCheck();
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).not.toContain("H1");
      expect(results.passes).toContain("PASS H2 proxy-selected effort max is the covered effort");
    });
  });

  // H3: firewall.model_routing session events with the record shapes of sandbox run
  // 40142889213 (AWF v0.28.75, gpt-5.6-luna, mode robust, selected effort max).
  // Request IDs are replaced.
  describe("H3 requested effort (run 40142889213 record shapes)", () => {
    const provenance = index => ({ component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index });
    const maxSelection = {
      type: "firewall.model_routing",
      data: { schema: "model-routing/v0.28.75", stage: "selection", mode: "robust", selectedProvider: "copilot", selectedModel: "github-copilot/gpt-5.6-luna", selectedEffort: "max", wireModel: "gpt-5.6-luna", endpoint: "/responses" },
      provenance: provenance(1),
    };
    const request = (requestId, requestedEffort, outcome = "client_closed", extra = {}) => ({
      type: "firewall.model_routing",
      data: { schema: "model-routing/v0.28.75", stage: "request", requestId, routed: "as_selected", requestedModel: "gpt-5.6-luna", requestedEffort, selectedEffort: "max", requestedEndpoint: "/responses", outcome, ...extra },
      provenance: provenance(2),
    });
    const runRequests = (effortOf = () => "max") => ["req-a", "req-b", "req-c", "req-d"].map((id, index) => request(id, effortOf(id), index === 3 ? "completed" : "client_closed"));

    it("passes when every main-agent request carried the selected max effort", () => {
      const results = evaluateRequestedEffort({ events: [maxSelection, ...runRequests()] });
      expect(results.failures).toEqual([]);
      expect(results.passes).toEqual(["PASS H3 all 4 main-agent request(s) requested the selected effort max"]);
    });

    it("fails when one main-agent request was downgraded to high under a max selection", () => {
      const results = evaluateRequestedEffort({ events: [maxSelection, ...runRequests(id => (id === "req-c" ? "high" : "max"))] });
      expect(results.passes).toEqual([]);
      expect(results.failures).toEqual(["FAIL H3 1 of 4 main-agent request(s) did not request the selected effort: req-c requested=high selected=max"]);
    });

    it("fails when there are no main-agent request events", () => {
      const classifierRequest = request("req-classifier", "max", "completed", { purpose: "routing_classification" });
      const results = evaluateRequestedEffort({ events: [maxSelection, classifierRequest] });
      expect(results.passes).toEqual([]);
      expect(results.failures).toEqual(["FAIL H3 no main-agent firewall model_routing request events to check the requested effort"]);
    });

    it("ignores a classifier request at a different effort", () => {
      const classifierRequest = request("req-classifier", "high", "completed", { purpose: "routing_classification" });
      const results = evaluateRequestedEffort({ events: [maxSelection, classifierRequest, ...runRequests()] });
      expect(results.failures).toEqual([]);
      expect(results.passes).toEqual(["PASS H3 all 4 main-agent request(s) requested the selected effort max"]);
    });

    it("ignores request events not written by the firewall", () => {
      const forged = { ...request("req-forged", "high"), provenance: { component: "agent", phase: "agent", path: "agent/awf-routing-outcome.json", index: 0 } };
      const results = evaluateRequestedEffort({ events: [maxSelection, forged, ...runRequests()] });
      expect(results.failures).toEqual([]);
    });
  });

  // Steering: redacted copies of the agent-phase records from sandbox run
  // 38174216426 (AWF v0.28.51, gpt-5.6-sol, max-ai-credits 30). The totals
  // before each notice (24.0052, 27.00336, 29.16304) and the final total
  // (30.1812) are the run's; per-response values between them are redacted.
  // Request IDs and token counts are replaced.
  describe("AI-credit steering (run 38174216426 record shapes)", () => {
    const SOL = "gpt-5.6-sol";
    const ROUTING_LOG = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    // [ai_credits_this_response, ai_credits_total, steering]
    const RUN_CREDITS = [
      [0.06512, 0.06512],
      [6.81204, 6.87716],
      [4.10377, 10.98093],
      [3.88214, 14.86307],
      [4.95021, 19.81328],
      [4.19192, 24.0052],
      [1.40917, 25.41437, { type: "ai_credit", threshold: 80 }],
      [1.58899, 27.00336],
      [0.93158, 27.93494, { type: "ai_credit", threshold: 90 }],
      [0.71262, 28.64756],
      [0.51548, 29.16304],
      [1.01816, 30.1812, { type: "ai_credit", threshold: 95 }],
    ];
    const tokenRecord = ([thisResponse, total, steering, steeringDelivery], index) => ({
      _schema: "token-usage/v0.28.51",
      timestamp: `2026-10-12T09:${String(10 + index).padStart(2, "0")}:00.000Z`,
      event: "token_usage",
      request_id: `run-38174216426-req-${index + 1}`,
      ...(index === 0 ? { purpose: "routing_classification" } : {}),
      provider: "copilot",
      model: SOL,
      path: "/responses",
      status: 200,
      streaming: index !== 0,
      x_initiator: index === 1 ? "user" : "agent",
      input_tokens: 1000,
      output_tokens: 100,
      cache_read_tokens: 0,
      cache_write_tokens: 0,
      ai_credits_this_response: thisResponse,
      ai_credits_total: total,
      ...(steering ? { steering } : {}),
      ...(steeringDelivery ? { steering_delivery: steeringDelivery } : {}),
    });
    const sessionUsage = (record, index) => ({
      type: "firewall.token_usage",
      timestamp: record.timestamp,
      data: {
        provider: record.provider,
        model: record.model,
        ...(record.purpose ? { purpose: record.purpose } : {}),
        path: record.path,
        requestId: record.request_id,
        status: record.status,
        aic: record.ai_credits_this_response,
        totalAic: record.ai_credits_total,
        ...(record.steering ? { steering: record.steering } : {}),
        ...(record.steering_delivery ? { steeringDelivery: record.steering_delivery } : {}),
      },
      provenance: { component: "firewall", phase: "agent", path: TOKEN_USAGE, index },
    });
    const budgetFailureRecord = { _schema: "model-routing/v0.28.51", timestamp: "2026-10-12T09:22:00.000Z", event: "model_routing", stage: "failure", phase: "primary", code: "ai_credits_limit_exceeded" };
    const budgetFailureEvent = {
      type: "firewall.model_routing",
      data: { schema: "model-routing/v0.28.51", stage: "failure", code: "ai_credits_limit_exceeded" },
      provenance: { component: "firewall", phase: "agent", path: ROUTING_LOG, index: 3 },
    };
    const copilotSubagent = (agentName, toolCallId) => ({
      type: "subagent.started",
      agentId: toolCallId,
      data: { toolCallId, agentName, agentDisplayName: agentName },
      provenance: { component: "agent", phase: "agent", path: "sandbox/agent/logs/copilot-session-state/events.jsonl", index: 0 },
    });

    /** Write steering evidence; `credits` defaults to the run's first 11 records (the agent stopped before 95%). */
    function steeringFixture({ credits = RUN_CREDITS.slice(0, 11), status = "selected", subagents = [], failure = false, sessionRecords } = {}) {
      const requests = credits.map(tokenRecord);
      const session = [workflowInfo(status, SOL), selection(SOL), ...(sessionRecords ?? requests).map(sessionUsage), ...subagents, ...(failure ? [budgetFailureEvent] : [])];
      write("usage/aw_session.jsonl", session);
      write(TOKEN_USAGE, requests);
      write(ROUTING_LOG, [{ _schema: "model-routing/v0.28.51", event: "model_routing", stage: "selection", selected_model: `github-copilot/${SOL}`, wire_model: SOL, endpoint: "/responses" }, ...(failure ? [budgetFailureRecord] : [])]);
      return requests;
    }
    const steeringCheck = (overrides = {}) => check({ engine: "copilot", allowedModels: [SOL], executionOutcome: "success", steering: { maxAiCredits: 30 }, ...overrides });
    const lineFor = (lines, id) => lines.find(line => line.split(" ")[1] === id);

    it("passes T1–T4 when the main agent received the 80% notice and stopped under budget", () => {
      steeringFixture();
      const { passes, failures } = steeringCheck();
      expect(failures).toEqual([]);
      expect(checkIds(passes)).toEqual(["E2", "E1", "R1", "R2", "R3", "R4", "T1", "T2", "T3", "T4"]);
      expect(lineFor(passes, "T1")).toBe("PASS T1 main agent received ai_credit@80 request=run-38174216426-req-7 status=200 total_before=24.0052 total_after=25.41437; session event matches; no sub-agents");
      expect(lineFor(passes, "T3")).toBe("PASS T3 final ai_credits_total 29.16304 is below the budget 30; no budget rejection; agent execution succeeded");
      expect(lineFor(passes, "T4")).toBe("PASS T4 all 6 existing check(s) passed");
    });

    it("reports the real run's failures: sub-agent notices, budget overshoot and rejection", () => {
      const subagents = [copilotSubagent("task", "call_task"), copilotSubagent("research", "call_research")];
      steeringFixture({ credits: RUN_CREDITS, status: "rejected", subagents, failure: true });
      const { passes, failures } = steeringCheck({ executionOutcome: "failure" });
      expect(checkIds(failures)).toEqual(["E1", "R1", "T1", "T3", "T4"]);
      expect(lineFor(failures, "T1")).toMatch(
        /^FAIL T1 2 subagent\.started event\(s\), so a notice may have gone to a sub-agent: subagent\.started\(agentName=task\), subagent\.started\(agentName=research\); observed token-usage notices: ai_credit@80 /
      );
      expect(lineFor(passes, "T2")).toMatch(/^PASS T2 3 notice\(s\), each once and at or above its threshold of 30: /);
      expect(lineFor(failures, "T3")).toBe(
        "FAIL T3 final ai_credits_total 30.1812 is at or above the budget 30; 1 ai_credits_limit_exceeded failure record(s) in model-routing.jsonl; 1 ai_credits_limit_exceeded firewall.model_routing failure event(s) in the session; agent execution outcome is failure, expected success"
      );
      expect(lineFor(failures, "T4")).toBe("FAIL T4 existing check(s) failed: E1, R1");
    });

    it("fails T1 and T2 when no record carries steering", () => {
      steeringFixture({ credits: RUN_CREDITS.slice(0, 11).map(([thisResponse, total]) => [thisResponse, total]) });
      const { failures } = steeringCheck();
      expect(checkIds(failures)).toEqual(["T1", "T2"]);
      expect(lineFor(failures, "T1")).toBe("FAIL T1 no ai_credit@80 notice or ai_credit little_left delivery in token-usage.jsonl; observed token-usage notices: none; observed little_left deliveries: none; observed session notices: none");
      expect(lineFor(failures, "T2")).toBe("FAIL T2 no steering notices to check; observed notices: none");
    });

    // 7-credit smoke budget: AWF sends little_left once at least 50% is used and
    // about five requests' worth remain, which can be before 80% (5.6). The
    // agent stops, so no threshold is crossed and no legacy `steering` is written.
    const LITTLE_LEFT = { type: "ai_credit", trigger: "little_left", threshold: null, conversation: "0123456789ab", first: true };
    const LITTLE_LEFT_CREDITS = [
      [0.05, 0.05],
      [1.0, 1.05],
      [1.0, 2.05],
      [1.0, 3.05],
      [0.5, 3.55],
      [0.4, 3.95, undefined, LITTLE_LEFT],
      [0.4, 4.35],
    ];

    it("passes T1 and T2 when little_left steered the main agent before the 80% notice", () => {
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(failures).toEqual([]);
      expect(lineFor(passes, "T1")).toBe("PASS T1 main agent received ai_credit@little_left request=run-38174216426-req-6 status=200 total_before=3.55 total_after=3.95 before any threshold notice; session event matches; no sub-agents");
      expect(lineFor(passes, "T2")).toBe("PASS T2 no threshold notices: the main agent was steered by an ai_credit little_left delivery before 80% of 7");
      expect(lineFor(passes, "T3")).toBe("PASS T3 final ai_credits_total 4.35 is below the budget 7; no budget rejection; agent execution succeeded");
    });

    it("fails T1 and T2 when the little_left delivery is missing from the session", () => {
      const requests = LITTLE_LEFT_CREDITS.map(tokenRecord);
      steeringFixture({ credits: LITTLE_LEFT_CREDITS, sessionRecords: requests.map(({ steering_delivery: _, ...request }) => request) });
      const { failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(checkIds(failures)).toEqual(["T1", "T2"]);
      expect(lineFor(failures, "T1")).toMatch(/^FAIL T1 no session firewall\.token_usage event carries the ai_credit little_left delivery for request=run-38174216426-req-6; /);
      expect(lineFor(failures, "T2")).toBe("FAIL T2 no steering notices to check; observed notices: none");
    });

    it.each([
      ["a different conversation", { conversation: "ba9876543210" }, 'conversation="ba9876543210"'],
      ["a missing first", { first: undefined }, "first=<missing>"],
      ["a non-null threshold", { threshold: 80 }, "threshold=80"],
      ["a different trigger", { trigger: "threshold" }, 'trigger="threshold"'],
    ])("fails T1 and T2 when the session little_left delivery has %s", (_, change, shown) => {
      const requests = LITTLE_LEFT_CREDITS.map(tokenRecord);
      const sessionDelivery = { ...LITTLE_LEFT, ...change };
      for (const [field, value] of Object.entries(change)) if (value === undefined) delete sessionDelivery[field];
      requests[5] = { ...requests[5], steering_delivery: sessionDelivery };
      steeringFixture({ credits: LITTLE_LEFT_CREDITS, sessionRecords: requests });
      const { failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(checkIds(failures)).toEqual(["T1", "T2"]);
      const t1 = lineFor(failures, "T1");
      expect(t1).toMatch(/^FAIL T1 session steeringDelivery for request=run-38174216426-req-6 \(/);
      expect(t1).toContain(shown);
      expect(t1).toContain('does not match token-usage.jsonl steering_delivery (type="ai_credit" trigger="little_left" threshold=null conversation="0123456789ab" first=true)');
    });

    it("fails T1 when the token-usage little_left delivery lacks a field the session has", () => {
      const { first: _, ...partial } = LITTLE_LEFT;
      const credits = LITTLE_LEFT_CREDITS.map((entry, index) => (index === 5 ? [entry[0], entry[1], undefined, partial] : entry));
      const requests = LITTLE_LEFT_CREDITS.map(tokenRecord);
      steeringFixture({ credits, sessionRecords: requests });
      expect(lineFor(steeringCheck({ steering: { maxAiCredits: 7 } }).failures, "T1")).toMatch(/^FAIL T1 session steeringDelivery for request=run-38174216426-req-6 .* first=<missing>\);/);
    });

    it("fails T2 when a request after the little_left delivery started at or above 80% without a threshold notice", () => {
      // AWF ranks little_left just above the highest threshold already
      // crossed, so crossing 80% after an early little_left still sends the
      // 80% notice on the next request.
      steeringFixture({ credits: [...LITTLE_LEFT_CREDITS, [1.35, 5.7], [0.3, 6.0]] });
      const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(checkIds(failures)).toEqual(["T2"]);
      expect(lineFor(passes, "T1")).toMatch(/^PASS T1 main agent received ai_credit@little_left /);
      expect(lineFor(failures, "T2")).toBe(
        "FAIL T2 no ai_credit@80 notice, but 1 2xx main-agent request(s) started at or above 80% of 7 (5.6): request=run-38174216426-req-9 status=200 total_before=5.7 total_after=6; observed notices: none"
      );
    });

    it.each([
      ["ai_credits_total", [0.4, undefined], "total_before=<unknown> total_after=<unknown>"],
      ["ai_credits_this_response", [undefined, 4.75], "total_before=<unknown> total_after=4.75"],
    ])("fails T2 when a 2xx main-agent request lacks %s, so the zero-notice exception cannot be verified", (_, entry, shown) => {
      steeringFixture({ credits: [...LITTLE_LEFT_CREDITS, entry] });
      const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(checkIds(failures)).toEqual(["T2"]);
      expect(lineFor(passes, "T1")).toMatch(/^PASS T1 main agent received ai_credit@little_left /);
      expect(lineFor(failures, "T2")).toBe(
        `FAIL T2 no ai_credit@80 notice, but 1 2xx main-agent request(s) lack numeric ai_credits_total/ai_credits_this_response, so they cannot be shown to have started below 80% of 7: request=run-38174216426-req-8 status=200 ${shown}; observed notices: none`
      );
    });

    it("ignores non-2xx main-agent requests without accounting in the zero-notice T2 check", () => {
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const requests = [...LITTLE_LEFT_CREDITS, [undefined, undefined]].map(tokenRecord);
      requests[7] = { ...requests[7], status: 502 };
      write(TOKEN_USAGE, requests);
      const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(failures).toEqual([]);
      expect(lineFor(passes, "T2")).toBe("PASS T2 no threshold notices: the main agent was steered by an ai_credit little_left delivery before 80% of 7");
    });

    it("ignores a final non-2xx main-agent request that started at or above 80% in the zero-notice T2 check", () => {
      // A failed request never delivers its notice; AWF keeps it pending for
      // the next request, and there is none.
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const requests = [...LITTLE_LEFT_CREDITS, [0.3, 6.0]].map(tokenRecord);
      requests[7] = { ...requests[7], status: 502 };
      write(TOKEN_USAGE, requests);
      const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(failures).toEqual([]);
      expect(lineFor(passes, "T2")).toBe("PASS T2 no threshold notices: the main agent was steered by an ai_credit little_left delivery before 80% of 7");
    });

    it("ignores a final 2xx /responses/compact request that started at or above 80% in the zero-notice T2 check", () => {
      // AWF never places a budget notice on a compaction request
      // (isSteeringExcluded), so the 80% notice stays pending.
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const requests = [...LITTLE_LEFT_CREDITS, [1.35, 5.7], [0.3, 6.0]].map(tokenRecord);
      requests[7] = { ...requests[7], path: "/responses/compact" };
      requests[8] = { ...requests[8], path: "/responses/compact" };
      write(TOKEN_USAGE, requests);
      const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(failures).toEqual([]);
      expect(lineFor(passes, "T2")).toBe("PASS T2 no threshold notices: the main agent was steered by an ai_credit little_left delivery before 80% of 7");
    });

    it.each(["/v1/messages/count_tokens", "/v1/responses/input_tokens", "/v1beta/models/gemini:countTokens", "/model/anthropic.claude/count-tokens", "/v1/models/count-tokens:rawPredict", "/v1/decisions/"])(
      "ignores a 2xx %s request without accounting in the zero-notice T2 check",
      excludedPath => {
        steeringFixture({ credits: LITTLE_LEFT_CREDITS });
        const requests = [...LITTLE_LEFT_CREDITS, [undefined, undefined]].map(tokenRecord);
        requests[7] = { ...requests[7], path: excludedPath };
        write(TOKEN_USAGE, requests);
        const { passes, failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
        expect(failures.filter(line => line.startsWith("FAIL T2"))).toEqual([]);
        expect(lineFor(passes, "T2")).toBe("PASS T2 no threshold notices: the main agent was steered by an ai_credit little_left delivery before 80% of 7");
      }
    );

    it("still fails T2 when a 2xx /responses request started at or above 80% after a compaction request", () => {
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const requests = [...LITTLE_LEFT_CREDITS, [1.35, 5.7], [0.3, 6.0]].map(tokenRecord);
      requests[7] = { ...requests[7], path: "/responses/compact" };
      write(TOKEN_USAGE, requests);
      expect(lineFor(steeringCheck({ steering: { maxAiCredits: 7 } }).failures, "T2")).toBe(
        "FAIL T2 no ai_credit@80 notice, but 1 2xx main-agent request(s) started at or above 80% of 7 (5.6): request=run-38174216426-req-9 status=200 total_before=5.7 total_after=6; observed notices: none"
      );
    });

    it("keeps a malformed request path steerable in the zero-notice T2 check", () => {
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const requests = [...LITTLE_LEFT_CREDITS, [1.35, 5.7], [0.3, 6.0]].map(tokenRecord);
      requests[8] = { ...requests[8], path: "//[" };
      write(TOKEN_USAGE, requests);
      const { failures } = steeringCheck({ steering: { maxAiCredits: 7 } });
      expect(lineFor(failures, "T2")).toBe(
        "FAIL T2 no ai_credit@80 notice, but 1 2xx main-agent request(s) started at or above 80% of 7 (5.6): request=run-38174216426-req-9 status=200 total_before=5.7 total_after=6; observed notices: none"
      );
    });

    it("fails T1 when the little_left delivery was only on a non-2xx response", () => {
      steeringFixture({ credits: LITTLE_LEFT_CREDITS });
      const requests = LITTLE_LEFT_CREDITS.map(tokenRecord);
      requests[5] = { ...requests[5], status: 429 };
      write(TOKEN_USAGE, requests);
      expect(lineFor(steeringCheck({ steering: { maxAiCredits: 7 } }).failures, "T1")).toMatch(/^FAIL T1 ai_credit little_left delivery only on non-2xx response\(s\), so it never reached the model;/);
    });

    it("fails T1 when the session event's request ID differs from the token-usage record", () => {
      const requests = RUN_CREDITS.slice(0, 11).map(tokenRecord);
      requests[6] = { ...requests[6], request_id: "other-request" };
      steeringFixture({ sessionRecords: requests });
      const { failures } = steeringCheck();
      expect(checkIds(failures)).toEqual(["T1"]);
      expect(failures[0]).toMatch(
        /^FAIL T1 no session firewall\.token_usage event for notice ai_credit@80 request=run-38174216426-req-7; session notice\(s\) with no matching token-usage\.jsonl record: ai_credit@80 request=other-request; observed token-usage notices: /
      );
    });

    it("fails T1 when the session event carries a different notice", () => {
      const requests = RUN_CREDITS.slice(0, 11).map(tokenRecord);
      requests[6] = { ...requests[6], steering: { type: "ai_credit", threshold: 90 } };
      steeringFixture({ sessionRecords: requests });
      expect(lineFor(steeringCheck().failures, "T1")).toMatch(/^FAIL T1 session event for request=run-38174216426-req-7 carries steering ai_credit@90, expected ai_credit@80;/);
    });

    it("fails T1 when a session notice shares a request ID but has different steering", () => {
      const requests = RUN_CREDITS.slice(0, 11).map(tokenRecord);
      steeringFixture({
        sessionRecords: [...requests, { ...requests[6], steering: { type: "ai_credit", threshold: 90 } }],
      });
      expect(lineFor(steeringCheck().failures, "T1")).toMatch(/^FAIL T1 session notice\(s\) with no matching token-usage\.jsonl record: ai_credit@90 request=run-38174216426-req-7; observed token-usage notices: /);
    });

    it("fails T1 when the 80% notice was only on a rejected request", () => {
      const credits = RUN_CREDITS.slice(0, 11);
      steeringFixture({ credits });
      const requests = credits.map(tokenRecord);
      requests[6] = { ...requests[6], status: 403 };
      write(TOKEN_USAGE, requests);
      expect(lineFor(steeringCheck().failures, "T1")).toMatch(/^FAIL T1 ai_credit@80 notice only on non-200 response\(s\), so it never reached the model;/);
    });

    it("fails T2 when a threshold repeats", () => {
      const credits = RUN_CREDITS.slice(0, 11).map(entry => [...entry]);
      credits[10][2] = { type: "ai_credit", threshold: 80 };
      steeringFixture({ credits });
      const { failures } = steeringCheck();
      expect(checkIds(failures)).toEqual(["T2"]);
      expect(failures[0]).toMatch(/^FAIL T2 repeated notice\(s\): ai_credit@80 x2; observed notices: /);
    });

    it("keeps T2 on the legacy steering records when AWF re-delivers a notice to other conversations", () => {
      const requests = steeringFixture();
      const delivery = (index, extra) => ({ ...requests[index], steering_delivery: { type: "ai_credit", trigger: "threshold", threshold: 80, conversation: `00000000000${index}`, first: false, ...extra } });
      requests[6] = delivery(6, { first: true });
      requests[7] = delivery(7);
      requests[8] = delivery(8, { threshold: 90, first: true });
      requests[9] = delivery(9);
      requests[10] = delivery(10, { trigger: "little_left", threshold: null, conversation: null, first: true });
      write(TOKEN_USAGE, requests);
      const { passes, failures } = steeringCheck();
      expect(failures).toEqual([]);
      expect(lineFor(passes, "T2")).toMatch(/^PASS T2 2 notice\(s\), each once and at or above its threshold of 30: ai_credit@80 request=run-38174216426-req-7 .*, ai_credit@90 request=run-38174216426-req-9 /);
    });

    it("passes T2 when the 90% notice arrives before the 80% notice", () => {
      // One response crossed both 80 and 90: AWF sends the higher threshold first.
      const credits = RUN_CREDITS.slice(0, 11).map(([thisResponse, total]) => [thisResponse, total]);
      credits[8][2] = { type: "ai_credit", threshold: 90 };
      credits[9][2] = { type: "ai_credit", threshold: 80 };
      steeringFixture({ credits });
      const { passes, failures } = steeringCheck();
      expect(failures).toEqual([]);
      expect(lineFor(passes, "T2")).toBe(
        "PASS T2 2 notice(s), each once and at or above its threshold of 30: ai_credit@90 request=run-38174216426-req-9 status=200 total_before=27.00336 total_after=27.93494, ai_credit@80 request=run-38174216426-req-10 status=200 total_before=27.93494 total_after=28.64756"
      );
    });

    it("fails T2 for an early notice and an unknown threshold", () => {
      const credits = RUN_CREDITS.slice(0, 11).map(entry => [...entry]);
      credits[5][2] = { type: "ai_credit", threshold: 85 };
      credits[8][2] = { type: "ai_credit", threshold: 95 };
      steeringFixture({ credits });
      const t2 = lineFor(steeringCheck().failures, "T2");
      expect(t2).toContain("threshold(s) outside [80, 90, 95, 99]: ai_credit@85");
      expect(t2).toContain("early notice ai_credit@95 request=run-38174216426-req-9 status=200 total_before=27.00336 total_after=27.93494: total before the request is below 95% of 30 (28.5)");
    });

    it("fails T3 when the final total reaches the budget, as in the real run (30.1812 of 30)", () => {
      steeringFixture({ credits: RUN_CREDITS });
      const { failures } = steeringCheck();
      expect(failures).toEqual(["FAIL T3 final ai_credits_total 30.1812 is at or above the budget 30"]);
    });

    it("fails T3 when an ai_credits_limit_exceeded failure is recorded", () => {
      steeringFixture({ failure: true });
      expect(steeringCheck().failures).toEqual(["FAIL T3 1 ai_credits_limit_exceeded failure record(s) in model-routing.jsonl; 1 ai_credits_limit_exceeded firewall.model_routing failure event(s) in the session"]);
    });

    it("fails T2 and T3 when the budget is not a positive integer", () => {
      steeringFixture();
      const { failures } = steeringCheck({ steering: { maxAiCredits: -1 } });
      expect(checkIds(failures)).toEqual(["T2", "T3"]);
      expect(lineFor(failures, "T3")).toBe("FAIL T3 steering.maxAiCredits must be an integer of 1 or more, got -1");
    });

    it("does not read model-routing.jsonl or add T checks when steering is not configured", () => {
      steeringFixture({ failure: true });
      write(ROUTING_LOG, "{not json\n");
      const { passes, failures } = check({ engine: "copilot", allowedModels: [SOL] });
      expect(failures).toEqual([]);
      expect(checkIds(passes)).toEqual(["E2", "R1", "R2", "R3", "R4"]);
    });
  });

  // Copilot CLI routed to Claude: real records from
  // pkg/cli/testdata/model_routing_golden/legacy-no-session-routing (run 37505153056,
  // Copilot CLI 1.0.90, mode auto, claude-opus-5:xhigh selected). That run predates
  // runner-written routing status, so R1's status is supplied in aw_info.json the way
  // the "builds the unified session" case does. Main-agent paths are set explicitly
  // per case: /chat/completions is what routed Copilot CLI uses for Claude.
  describe("copilot cli routed to claude (real record shapes)", () => {
    const goldenDir = fileURLToPath(new URL("../../../pkg/cli/testdata/model_routing_golden/legacy-no-session-routing/", import.meta.url));
    const ROUTING = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
    const golden = file => fs.readFileSync(path.join(goldenDir, file), "utf8");
    const jsonl = file =>
      golden(file)
        .split("\n")
        .filter(Boolean)
        .map(line => JSON.parse(line));
    // supported_endpoints from sandbox run 38003537540; supported_reasoning_efforts
    // from the /reflect routing_models shape in awf_model_routing.test.cjs.
    const opusReflect = (efforts = ["low", "medium", "high", "xhigh", "max"]) => ({
      endpoints: [{ provider: "copilot", routing_models: [{ model_id: "claude-opus-5", source: "provider", supported_endpoints: ["/v1/messages", "/chat/completions"], supported_reasoning_efforts: efforts }] }],
    });
    const cliExpectations = { engine: "copilot", allowedModels: ["claude-opus-5"], mainEndpoint: "/chat/completions", routingMode: "auto", executionOutcome: "success" };

    function cliFixture({ mainPath = "/chat/completions", reflectData = opusReflect() } = {}) {
      write("aw_info.json", { ...JSON.parse(golden("aw_info.json")), model_routing: { status: "selected", source: "awf-routing", wire_model: "claude-opus-5" } });
      // The golden capture dropped `event`; AWF writes `"event":"model_routing"` on every record.
      write(
        ROUTING,
        jsonl(ROUTING).map(record => ({ event: "model_routing", ...record }))
      );
      write(
        TOKEN_USAGE,
        jsonl(TOKEN_USAGE).map(record => (record.purpose === "routing_classification" ? record : { ...record, path: mainPath }))
      );
      write("sandbox/firewall/awf-reflect.json", reflectData);
    }

    const cliCheck = (overrides = {}) => checkModelRoutingEvidence({ rootDir: root, ...cliExpectations, ...overrides });

    it("passes every check, including P1, for Claude main traffic on /chat/completions", () => {
      cliFixture();
      const { passes, failures, info } = cliCheck();
      expect(failures).toEqual([]);
      expect(checkIds(passes)).toEqual(["E2", "E1", "R1", "R2", "R3", "R4", "M1", "P1"]);
      expect(passes).toContain("PASS R3 main-agent request on selected model: claude-opus-5 /chat/completions 200");
      expect(passes).toContain("PASS P1 requested mode auto; recommended profile balanced and selected effort xhigh are valid for claude-opus-5");
      expect(info).toEqual(["INFO routing recommended profile=balanced requested mode=auto selected effort=xhigh"]);
    });

    it("fails only R3 and M1 when Claude main-agent traffic ran on /responses", () => {
      cliFixture({ mainPath: "/responses" });
      const { failures } = cliCheck();
      expect(checkIds(failures)).toEqual(["R3", "M1"]);
      expect(failures[0]).toMatch(/^FAIL R3 no 200 request for claude-opus-5 on a supported endpoint \(\/v1\/messages, \/chat\/completions\); observed: claude-opus-5 \/responses 200, /);
      expect(failures[1]).toMatch(/^FAIL M1 main-agent request\(s\) not on \/chat\/completions; observed: claude-opus-5 \/responses 200, .*\(101 total\)$/);
    });

    it("fails P1 when the requested mode differs from the configured mode", () => {
      cliFixture();
      expect(cliCheck({ routingMode: "robust" }).failures).toEqual(["FAIL P1 requested mode (objective.mode) is auto, expected robust"]);
    });

    it("fails P1 when the selected effort is not a /reflect supported effort", () => {
      cliFixture({ reflectData: opusReflect(["low", "medium", "high"]) });
      expect(cliCheck().failures).toEqual(["FAIL P1 selected effort xhigh is not among claude-opus-5's /reflect supported efforts [low, medium, high]"]);
    });

    it("fails P1 when /reflect lists no efforts but an effort was selected", () => {
      cliFixture({ reflectData: opusReflect([]) });
      expect(cliCheck().failures).toEqual(["FAIL P1 selected effort is xhigh, expected null because /reflect lists no supported efforts for claude-opus-5"]);
    });

    it("fails P1 when /reflect has no effort metadata for the selected model", () => {
      cliFixture({ reflectData: { endpoints: [{ provider: "copilot", routing_models: [{ model_id: "claude-opus-5", supported_endpoints: ["/v1/messages", "/chat/completions"] }] }] } });
      expect(cliCheck().failures).toEqual(["FAIL P1 no /reflect supported_reasoning_efforts for claude-opus-5 to check selected effort xhigh against"]);
    });

    it("fails P1 when the recommended profile is not economy, balanced or robust", () => {
      cliFixture();
      write(
        ROUTING,
        jsonl(ROUTING).map(record => ({ event: "model_routing", ...record, ...(record.stage === "selection" ? { mode: "auto" } : {}) }))
      );
      expect(cliCheck().failures).toEqual(["FAIL P1 recommended profile (mode) is auto, expected one of economy, balanced, robust"]);
    });

    it("explains degraded classification in P1", () => {
      cliFixture();
      write(ROUTING, [
        ...jsonl(ROUTING).map(record => ({
          event: "model_routing",
          ...record,
          ...(record.stage === "selection" ? { degraded_classification: true, degraded_reason: "invalid_classifier_output", mode: null } : {}),
        })),
        { event: "model_routing", stage: "classification", classifier_model: "github-copilot/claude-opus-5" },
      ]);
      expect(cliCheck().failures).toEqual([
        "FAIL P1 classification degraded: degraded_reason=invalid_classifier_output; classifier_model=github-copilot/claude-opus-5; recommended profile (mode) is missing, expected one of economy, balanced, robust",
      ]);
    });

    it("fails P1 when there is no selection record", () => {
      cliFixture();
      write(ROUTING, []);
      expect(cliCheck().failures).toContain("FAIL P1 no firewall model_routing selection record with a selected model");
    });
  });

  // Copilot SDK reverse direction (Claude main, GPT sub-agent): the values quoted in
  // gh-aw#68067 from run 38090505292 (pinned claude-sonnet-5 main agent; sub-agent
  // file-summarizer on copilot-responses/gpt-5.4-mini, served as
  // gpt-5.4-mini-2026-03-17), in the SDK event shape of run 38100426674. The run was
  // pinned, so only C1, M1 and S1–S4 are asserted.
  describe("copilot sdk reverse direction (real record shapes)", () => {
    const SUMMARIZER = "file-summarizer";
    const reverseSession = () => [
      sdkEvent("subagent.started", SUMMARIZER, { agentType: SUMMARIZER, model: "copilot-responses/gpt-5.4-mini", modelSelectionSource: "agent_definition_default" }),
      { type: "subagent.configured", agentId: SDK_AGENT_ID, data: { model: "copilot-responses/gpt-5.4-mini", multiTurn: true }, provenance: { component: "agent", phase: "agent", path: "events.jsonl", index: 1 } },
      sdkEvent("subagent.selected", SUMMARIZER, { tools: null }),
      sdkEvent("subagent.completed", SUMMARIZER, { model: "copilot-responses/gpt-5.4-mini" }),
    ];
    const reverseRequests = (subPath = "/responses") => [
      usage("claude-sonnet-5", "/chat/completions", 200, { x_initiator: "user" }),
      usage("gpt-5.4-mini-2026-03-17", subPath),
      usage("gpt-5.4-mini-2026-03-17", subPath),
      usage("claude-sonnet-5", "/chat/completions"),
      usage("claude-sonnet-5", "/chat/completions"),
    ];
    const reverseExpectations = {
      engine: "copilot",
      allowedModels: ["claude-sonnet-5"],
      mainEndpoint: "/chat/completions",
      subAgents: [{ name: SUMMARIZER, model: "gpt-5.4-mini", endpoint: "/responses" }],
      requireDeclaredAgentNames: true,
    };
    const ASSERTED = ["C1", "M1", "S1", "S2", "S3", "S4"];
    const asserted = lines => lines.filter(line => ASSERTED.includes(line.split(" ")[1]));

    it("passes C1, M1 and S1–S4 with the GPT sub-agent on /responses", () => {
      fixture({ session: reverseSession(), requests: reverseRequests() });
      const { passes, failures } = check(reverseExpectations);
      expect(asserted(failures)).toEqual([]);
      expect(checkIds(asserted(passes))).toEqual(["C1", "M1", "S1", "S2", "S3", "S4"]);
      expect(passes).toContain("PASS M1 all 3 main-agent request(s) used /chat/completions");
      expect(passes).toContain("PASS S3 sub-agent file-summarizer request gpt-5.4-mini /responses 200");
    });

    it("fails only S3 when the GPT sub-agent ran on /chat/completions", () => {
      fixture({ session: reverseSession(), requests: reverseRequests("/chat/completions") });
      const { passes, failures } = check(reverseExpectations);
      expect(asserted(failures)).toEqual(["FAIL S3 sub-agent file-summarizer: no 200 request for gpt-5.4-mini on /responses; observed: /chat/completions 200, /chat/completions 200"]);
      expect(checkIds(asserted(passes))).toEqual(["C1", "M1", "S1", "S2", "S4"]);
    });
  });

  // A routed Claude model without effort support: /reflect lists no efforts for
  // claude-haiku-4.5 (awf_model_routing.test.cjs) and the router selects it with a null
  // effort. Selection record in the unified-session shape of the
  // copilot-subagent-failed-and-alias golden, on claude-haiku-4.5.
  describe("P1 for a model selected without an effort", () => {
    const haikuReflect = { endpoints: [{ provider: "copilot", routing_models: [{ model_id: "claude-haiku-4.5", source: "provider", supported_endpoints: ["/chat/completions", "/v1/messages"], supported_reasoning_efforts: [] }] }] };
    const haikuSelection = selectedEffort => {
      const data = {
        schema: "model-routing/v0.28.50",
        stage: "selection",
        objective: { goal: "cost", mode: "economy" },
        provider: "copilot",
        mode: "balanced",
        selectedProvider: "copilot",
        selectedModel: "github-copilot/claude-haiku-4.5",
        wireModel: "claude-haiku-4.5",
        endpoint: "/chat/completions",
      };
      if (selectedEffort !== undefined) data.selectedEffort = selectedEffort;
      return {
        type: "firewall.model_routing",
        data,
        provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index: 1 },
      };
    };
    const haikuFixture = selectedEffort => {
      write("usage/aw_session.jsonl", [workflowInfo("selected", "claude-haiku-4.5"), haikuSelection(selectedEffort)]);
      write(TOKEN_USAGE, [classifier(), usage("claude-haiku-4.5", "/chat/completions")]);
      write("sandbox/firewall/awf-reflect.json", haikuReflect);
    };
    const haikuExpectations = { engine: "copilot", allowedModels: ["claude-haiku-4.5"], mainEndpoint: "/chat/completions", routingMode: "economy" };

    it("passes P1 with a null effort when /reflect lists no efforts", () => {
      haikuFixture(null);
      const { passes, failures, info } = check(haikuExpectations);
      expect(failures).toEqual([]);
      expect(passes).toContain("PASS P1 requested mode economy; recommended profile balanced and selected effort null are valid for claude-haiku-4.5");
      expect(info).toEqual(["INFO routing recommended profile=balanced requested mode=economy selected effort=<none>"]);
    });

    it("fails P1 when selectedEffort is absent from the selection record", () => {
      haikuFixture(undefined);
      expect(check(haikuExpectations).failures).toEqual(["FAIL P1 selected effort is undefined, expected null because /reflect lists no supported efforts for claude-haiku-4.5"]);
    });

    it("fails P1 when an effort was selected for a model without effort support", () => {
      haikuFixture("low");
      expect(check(haikuExpectations).failures).toEqual(["FAIL P1 selected effort is low, expected null because /reflect lists no supported efforts for claude-haiku-4.5"]);
    });
  });

  describe("main", () => {
    it("logs every check and fails the step on failure", async () => {
      fixture({ session: [workflowInfo()], requests: copilotRequests() });
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const results = await main({ core, rootDir: root, buildSession: false, ...copilotExpectations });
      expect(core.error).toHaveBeenCalledWith(expect.stringMatching(/^FAIL R1 /));
      expect(core.info).toHaveBeenCalledWith(expect.stringMatching(/^PASS R2 /));
      expect(core.setFailed).toHaveBeenCalledWith(expect.stringContaining(`Model-routing smoke assertions failed (${results.failures.length}):\nFAIL R1`));
    });

    it("does not fail the step when every check passes", async () => {
      fixture(copilotPass());
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      await main({ core, rootDir: root, buildSession: false, ...copilotExpectations });
      expect(core.setFailed).not.toHaveBeenCalled();
      expect(core.error).not.toHaveBeenCalled();
      expect(core.info).toHaveBeenLastCalledWith("All 5 model-routing smoke assertions passed");
    });
  });

  // Sessions are cut from published usage/aw_session.jsonl files; see
  // fixtures/session_contract_sessions.cjs for the source run of each.
  describe("unified-session contract (U1–U3)", () => {
    const unroutedCopilot = { engine: "copilot", expectModelInventory: true, copilotInventory: true, resolutionRoles: ["main"] };
    const contract = (expectations = unroutedCopilot) => checkSessionContract({ rootDir: root, buildSession: false, ...expectations });
    const withoutWarnings = events => events.filter(event => event.type !== "session.collection_warning");
    const lineFor = (lines, id) => lines.find(line => line.split(" ")[1] === id);

    it("fails U1 and U2 for the pre-fix Smoke Copilot session (run 39181772988)", () => {
      write("usage/aw_session.jsonl", preFixCopilotSession());
      const results = contract();
      expect(results.failures).toEqual([
        "FAIL U1 1 session.collection_warning event(s): invalid_model_inventory in sandbox/firewall/awf-reflect.json (1 occurrence(s))",
        "FAIL U2 expected exactly 1 agent-phase model.inventory, observed 0; model.inventory events: none",
      ]);
      expect(checkIds(results.passes)).toEqual(["E2", "U3"]);
    });

    it("groups repeated U1 warnings by code and path with counts and an example line", () => {
      const warning = (code, file, line) => ({ type: "session.collection_warning", data: { code, path: file, ...(line === undefined ? {} : { line }) } });
      write("usage/aw_session.jsonl", [
        ...postFixCopilotSession(),
        warning("invalid_json", "agent/log.jsonl"),
        ...Array.from({ length: 1000 }, (_, index) => warning("invalid_json", "agent/log.jsonl", index + 2)),
        warning("invalid_record", "agent/log.jsonl", 0),
        warning("invalid_json", "agent/other.jsonl", 9),
      ]);
      expect(lineFor(contract().failures, "U1")).toBe(
        "FAIL U1 1003 session.collection_warning event(s): invalid_json in agent/log.jsonl (1001 occurrence(s), example line 2), invalid_record in agent/log.jsonl (1 occurrence(s), example line 0), invalid_json in agent/other.jsonl (1 occurrence(s), example line 9)"
      );
    });

    it("passes U1–U3 for the post-fix Smoke Copilot session (run 39176941475)", () => {
      write("usage/aw_session.jsonl", postFixCopilotSession());
      const results = contract();
      expect(results.failures).toEqual([]);
      expect(results.passes).toEqual([
        "PASS E2 evidence: unified session present",
        "PASS U1 no session.collection_warning events",
        "PASS U2 one agent-phase model.inventory from sandbox/firewall/awf-reflect.json; copilot endpoint configured with 40 model(s)",
        "PASS U3 model.resolution recorded for main: auto -> claude-sonnet-5.5 (resolved)",
      ]);
    });

    it("passes U1–U3 alongside R1–R4 for the post-fix routed session without a main model.resolution (run 39176939097)", () => {
      fixture({ session: [...postFixCopilotRoutedSession(), workflowInfo(), selection(), harnessOutcome()], requests: copilotRequests() });
      const results = check({ ...copilotExpectations, expectModelInventory: true, copilotInventory: true, resolutionRoles: [] });
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes)).toEqual(["E2", "R1", "R2", "R3", "R4", "U1", "U2", "U3"]);
      expect(lineFor(results.passes, "U3")).toBe("PASS U3 no model.resolution roles required; observed model.resolution: none");
    });

    it("passes U3 for both Pi sub-agent roles and names a missing role (run 39178909557)", () => {
      const piRoles = { engine: "pi", resolutionRoles: ["haiku-whoami", "mini-whoami"] };
      write("usage/aw_session.jsonl", withoutWarnings(piRoutedSession()));
      const results = contract(piRoles);
      expect(results.failures).toEqual([]);
      expect(lineFor(results.passes, "U3")).toBe("PASS U3 model.resolution recorded for haiku-whoami: copilot/claude-haiku-4.5 -> claude-haiku-4.5 (exact), mini-whoami: copilot/gpt-5.4-mini -> gpt-5.4-mini (exact)");

      write(
        "usage/aw_session.jsonl",
        withoutWarnings(piRoutedSession()).filter(event => event.data?.role !== "mini-whoami")
      );
      expect(contract(piRoles).failures).toEqual(["FAIL U3 no model.resolution for role mini-whoami; observed model.resolution: haiku-whoami: copilot/claude-haiku-4.5 -> claude-haiku-4.5 (exact)"]);
    });

    it("fails U2 for two agent-phase inventories and for an unconfigured copilot endpoint", () => {
      const session = postFixCopilotSession();
      const inventory = session.find(event => event.type === "model.inventory");
      write("usage/aw_session.jsonl", [...session, { ...inventory, provenance: { ...inventory.provenance, path: "sandbox/firewall/models.json" } }]);
      expect(lineFor(contract().failures, "U2")).toBe("FAIL U2 expected exactly 1 agent-phase model.inventory, observed 2; model.inventory events: agent sandbox/firewall/awf-reflect.json, agent sandbox/firewall/models.json");

      // Detection-phase inventories are not counted.
      write("usage/aw_session.jsonl", [...session, { ...inventory, provenance: { ...inventory.provenance, phase: "detection", path: "threat-detection/sandbox/firewall/awf-reflect.json" } }]);
      expect(contract().failures).toEqual([]);

      const unconfigured = postFixCopilotSession().map(event =>
        event.type === "model.inventory" ? { ...event, data: { ...event.data, endpoints: event.data.endpoints.map(endpoint => (endpoint.provider === "copilot" ? { provider: "copilot", configured: false } : endpoint)) } } : event
      );
      write("usage/aw_session.jsonl", unconfigured);
      expect(contract().failures).toEqual([
        "FAIL U2 agent-phase model.inventory from sandbox/firewall/awf-reflect.json has no configured copilot endpoint with models; observed endpoints: openai configured=false models=<none>, anthropic configured=false models=<none>, copilot configured=false models=<none>, gemini configured=false models=<none>, vertex configured=false models=<none>",
      ]);
      expect(contract({ ...unroutedCopilot, copilotInventory: false }).failures).toEqual([]);
    });

    it("fails U3 and prints the cause for a failed model.resolution", () => {
      const failed = postFixCopilotSession().map(event => (event.type === "model.resolution" ? { ...event, data: { ...event.data, resolved_model: null, status: "failed", cause: "model_unavailable" } } : event));
      write("usage/aw_session.jsonl", failed);
      expect(contract().failures).toEqual(["FAIL U3 role main status is failed (cause model_unavailable), expected exact or resolved; observed model.resolution: main: auto -> <none> (failed)"]);
    });

    it("fails U3 for a duplicate role resolution", () => {
      const session = postFixCopilotSession();
      const resolution = session.find(event => event.type === "model.resolution");
      write("usage/aw_session.jsonl", [...session, { ...resolution }]);
      expect(lineFor(contract().failures, "U3")).toBe(
        "FAIL U3 expected exactly 1 model.resolution for role main, observed 2; observed model.resolution: main: auto -> claude-sonnet-5.5 (resolved), main: auto -> claude-sonnet-5.5 (resolved)"
      );
    });

    it.each(["", null, undefined])("fails U3 for resolved_model %s despite a successful status", resolvedModel => {
      const session = postFixCopilotSession().map(event => (event.type === "model.resolution" ? { ...event, data: { ...event.data, resolved_model: resolvedModel } } : event));
      write("usage/aw_session.jsonl", session);
      expect(lineFor(contract().failures, "U3")).toBe("FAIL U3 role main has no resolved_model; observed model.resolution: main: auto -> <none> (resolved)");
    });

    it("fails U2 gracefully when the session has no inventory", async () => {
      write(
        "usage/aw_session.jsonl",
        postFixCopilotSession().filter(event => event.type !== "model.inventory")
      );
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const results = await sessionContractMain({ core, rootDir: root, buildSession: false, ...unroutedCopilot });
      expect(results.failures).toEqual(["FAIL U2 expected exactly 1 agent-phase model.inventory, observed 0; model.inventory events: none"]);
      expect(core.setFailed).toHaveBeenCalledWith(`Unified-session smoke assertions failed (1):\n${results.failures[0]}`);
    });

    it.each([{ resolutionRoles: [] }, { copilotInventory: false, resolutionRoles: [] }, { expectModelInventory: false, copilotInventory: false, resolutionRoles: [] }])("logs when U2 is not requested: %j", async expectations => {
      fixture({ session: [...postFixCopilotRoutedSession(), workflowInfo(), selection(), harnessOutcome()], requests: copilotRequests() });
      for (const [entryPoint, extra] of [
        [main, copilotExpectations],
        [sessionContractMain, {}],
      ]) {
        const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
        const results = await entryPoint({ core, rootDir: root, buildSession: false, ...extra, ...expectations });
        expect(results.failures).toEqual([]);
        expect(core.info).toHaveBeenCalledWith("U2 not evaluated: neither expectModelInventory nor copilotInventory is true");
        expect([...results.passes, ...results.failures].filter(line => /^(PASS|FAIL) U2 /.test(line))).toEqual([]);
      }
    });

    it.each([
      [{}, []],
      [{ copilotInventory: false }, []],
      [{ expectModelInventory: false, copilotInventory: false }, []],
      [{ expectModelInventory: true }, ["U1", "U2", "U3"]],
      [{ copilotInventory: true }, ["U1", "U2", "U3"]],
      [{ resolutionRoles: [] }, ["U1", "U3"]],
    ])("runs U1–U3 from main only when the smoke opts in: %j", async (expectations, expectedIds) => {
      fixture({ session: [...postFixCopilotRoutedSession(), workflowInfo(), selection(), harnessOutcome()], requests: copilotRequests() });
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const results = await main({ core, rootDir: root, buildSession: false, ...copilotExpectations, ...expectations });
      expect(results.failures).toEqual([]);
      expect(checkIds(results.passes).filter(id => /^U\d$/.test(id))).toEqual(expectedIds);
    });

    it("reports E2 without throwing when the evidence root is unavailable", async () => {
      const unavailableRoot = path.join(root, "not-a-directory");
      fs.writeFileSync(unavailableRoot, "");
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const results = await sessionContractMain({ core, rootDir: unavailableRoot, ...unroutedCopilot });
      expect(results.failures.some(line => line.startsWith("FAIL E2 evidence: failed to build the unified session:"))).toBe(true);
      expect(results.failures).toContain("FAIL E2 evidence: missing usage/aw_session.jsonl");
      expect(core.setFailed).toHaveBeenCalled();
    });

    it("reports E2 without throwing when the session path cannot be read", async () => {
      fs.mkdirSync(path.join(root, "usage/aw_session.jsonl"), { recursive: true });
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const results = await sessionContractMain({ core, rootDir: root, buildSession: false, ...unroutedCopilot });
      expect(results.failures.some(line => line.startsWith("FAIL E2 evidence: failed to read ") && line.includes("aw_session.jsonl"))).toBe(true);
      expect(core.setFailed).toHaveBeenCalled();
    });

    it("reports FAIL E2 without U checks when the session file is missing, for both entry points", async () => {
      write(TOKEN_USAGE, copilotRequests());
      const routedCore = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const routed = await main({ core: routedCore, rootDir: root, buildSession: false, ...copilotExpectations, expectModelInventory: true, copilotInventory: true, resolutionRoles: [] });
      expect(routed.failures[0]).toBe("FAIL E2 evidence: missing usage/aw_session.jsonl");
      expect([...routed.passes, ...routed.failures].filter(line => /^(PASS|FAIL) U/.test(line))).toEqual([]);
      expect(routedCore.info).toHaveBeenCalledWith("U1–U3 not evaluated: missing usage/aw_session.jsonl");
      expect(routedCore.setFailed).toHaveBeenCalled();

      const unroutedCore = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const unrouted = await sessionContractMain({ core: unroutedCore, rootDir: root, buildSession: false, ...unroutedCopilot });
      expect(unrouted.failures).toEqual(["FAIL E2 evidence: missing usage/aw_session.jsonl"]);
      expect(unrouted.passes).toEqual([]);
      expect(unroutedCore.info).toHaveBeenCalledWith("U1–U3 not evaluated: missing usage/aw_session.jsonl");
      expect(unroutedCore.setFailed).toHaveBeenCalledWith("Unified-session smoke assertions failed (1):\nFAIL E2 evidence: missing usage/aw_session.jsonl");
    });

    it("logs every check and passes the step from sessionContractMain", async () => {
      write("usage/aw_session.jsonl", postFixCopilotSession());
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      await sessionContractMain({ core, rootDir: root, buildSession: false, ...unroutedCopilot });
      expect(core.setFailed).not.toHaveBeenCalled();
      expect(core.info).toHaveBeenLastCalledWith("All 4 unified-session smoke assertions passed");
    });

    describe("required sub-agent lifecycle (U4)", () => {
      // Copilot CLI lifecycle record shapes (copilot-cli-builtin-subagents golden
      // and the failed start in run 39181772988).
      const FS_ID = "6f1c9a52-3d0e-4c55-9a7e-0b2f6d1e8c41";
      const cliEvent = (type, data, agentId = FS_ID) => ({
        type,
        agentId,
        data: { toolCallId: "call_fs", ...data },
        provenance: { component: "agent", phase: "agent", path: "sandbox/agent/logs/copilot-session-state/s/events.jsonl", index: 0 },
      });
      const started = (model = "claude-haiku-4.5", agentId = FS_ID) =>
        cliEvent("subagent.started", { agentName: "file-summarizer", agentType: "file-summarizer", model, modelSelectionSource: "agent_definition_default", executionMode: "sync" }, agentId);
      const completed = (model = "claude-haiku-4.5", agentId = FS_ID) => cliEvent("subagent.completed", { agentName: "file-summarizer", model, firstDispatchedModel: model, durationMs: 4100, totalToolCalls: 1 }, agentId);
      const failed = (model, error) => cliEvent("subagent.failed", { agentName: "file-summarizer", durationMs: 280, totalToolCalls: 0, error: `400 Unsupported model selector "${model}" on copilot: no advertised display name matches.` });
      const smokeCopilot = { ...unroutedCopilot, requiredSubAgents: ["file-summarizer"] };
      const run = async session => {
        write("usage/aw_session.jsonl", [...postFixCopilotSession(), ...session]);
        const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
        const results = await sessionContractMain({ core, rootDir: root, buildSession: false, ...smokeCopilot });
        return { results, core };
      };

      it("passes when file-summarizer starts and completes on a resolved model", async () => {
        const { results, core } = await run([started(), cliEvent("subagent.configured", { model: "claude-haiku-4.5" }), completed()]);
        expect(results.failures).toEqual([]);
        expect(lineFor(results.passes, "U4")).toBe("PASS U4 sub-agent file-summarizer started 1 time(s) and completed on model(s) [claude-haiku-4.5]");
        expect(checkIds(results.passes)).toEqual(["E2", "U1", "U2", "U3", "U4"]);
        expect(core.setFailed).not.toHaveBeenCalled();
      });

      it("smoke_fails_when_file_summarizer_fails_to_start", async () => {
        const expression = "${{ experiments.subagent_model }}";
        const { results, core } = await run([started(expression), failed(expression)]);
        expect(results.failures).toEqual([
          `FAIL U4 sub-agent file-summarizer: 1 subagent.failed event(s): 400 Unsupported model selector "${expression}" on copilot: no advertised display name matches.; 1 of 1 invocation(s) have no subagent.completed; unresolved model expression(s) [${expression}]; observed events: subagent.started(agentName=file-summarizer model=${expression}), subagent.failed(agentName=file-summarizer)`,
        ]);
        expect(core.setFailed).toHaveBeenCalled();

        // A failed start on an unresolved alias fails as well, without the expression problem.
        const alias = await run([started("small"), failed("small")]);
        expect(lineFor(alias.results.failures, "U4")).toMatch(
          /^FAIL U4 sub-agent file-summarizer: 1 subagent\.failed event\(s\): 400 Unsupported model selector "small".*; 1 of 1 invocation\(s\) have no subagent\.completed; observed events: /
        );
      });

      it("fails when a later invocation fails or never completes", async () => {
        const second = "9a0d7c11-5b2e-4f8a-8c3d-2e6f4b1a7d90";
        const { results } = await run([started(), completed(), started("claude-haiku-4.5", second)]);
        expect(lineFor(results.failures, "U4")).toMatch(/^FAIL U4 sub-agent file-summarizer: 1 of 2 invocation\(s\) have no subagent\.completed; /);
      });

      it("fails when completion is cancellation only", async () => {
        const cancelled = { ...completed(), data: { ...completed().data, cancelled: true } };
        const { results, core } = await run([started(), cancelled]);
        expect(lineFor(results.failures, "U4")).toMatch(/1 of 1 invocation\(s\) have no subagent\.completed/);
        expect(core.setFailed).toHaveBeenCalled();
      });

      it("preserves a genuine completion followed by cleanup cancellation", async () => {
        const cancelled = { ...completed(), data: { ...completed().data, cancelled: true } };
        const { results, core } = await run([started(), completed(), cancelled]);
        expect(results.failures).toEqual([]);
        expect(lineFor(results.passes, "U4")).toContain("started 1 time(s) and completed");
        expect(core.setFailed).not.toHaveBeenCalled();
      });

      it("requires non-cancelled completion for each invocation", async () => {
        const second = "second-invocation";
        const cancelled = { ...completed("claude-haiku-4.5", second), data: { ...completed().data, cancelled: true } };
        const { results } = await run([started(), completed(), started("claude-haiku-4.5", second), cancelled]);
        expect(lineFor(results.failures, "U4")).toMatch(/1 of 2 invocation\(s\) have no subagent\.completed/);
      });

      it("smoke_fails_when_file_summarizer_is_not_invoked", async () => {
        const { results, core } = await run([]);
        expect(results.failures).toEqual(["FAIL U4 sub-agent file-summarizer: never started (no subagent.started); observed events: none"]);
        expect(checkIds(results.passes)).toEqual(["E2", "U1", "U2", "U3"]);
        expect(core.setFailed).toHaveBeenCalled();

        // Another sub-agent's successful lifecycle does not satisfy the requirement.
        const other = await run([{ ...started(), data: { ...started().data, agentName: "explore" } }, completed()]);
        expect(lineFor(other.results.failures, "U4")).toMatch(/^FAIL U4 sub-agent file-summarizer: never started \(no subagent\.started\); observed events: subagent\.started\(agentName=explore /);
      });
    });

    it("counts U failures in T4 when steering is configured", () => {
      write("usage/aw_session.jsonl", preFixCopilotSession());
      write(TOKEN_USAGE, copilotRequests());
      const { failures } = check({ ...copilotExpectations, steering: { maxAiCredits: 7 }, expectModelInventory: true, copilotInventory: true, resolutionRoles: [] });
      expect(lineFor(failures, "T4")).toMatch(/^FAIL T4 existing check\(s\) failed: .*U1, U2$/);
    });
  });
});

// Detection fixtures are copied from real records with request IDs and timestamps
// redacted: the detection job's api-proxy token-usage.jsonl from run 38173405739
// (Smoke Copilot Routed, schema token-usage/v0.28.51), the external engine's
// detection_result.json from run 38174054652, and the detection and agent
// awf-resolved-config.json / model-routing.jsonl from run 38173405739. The
// classifier record is the agent-side classifier record from run 38173405739.
const DETECTION_MODEL = "claude-haiku-5.5";
const detectionUsage = (model = DETECTION_MODEL, extra = {}) => ({
  _schema: "token-usage/v0.28.51",
  timestamp: "<redacted>",
  event: "token_usage",
  request_id: "<redacted>",
  provider: "copilot",
  model,
  path: "/chat/completions",
  status: 200,
  streaming: true,
  input_tokens: 2271,
  output_tokens: 191,
  cache_read_tokens: 9290,
  cache_write_tokens: 7932,
  duration_ms: 2938,
  response_bytes: 10983,
  x_initiator: "user",
  ...extra,
});
const detectionRequests = () => [detectionUsage(), detectionUsage(DETECTION_MODEL, { input_tokens: 2, output_tokens: 130, x_initiator: "agent" })];
const agentClassifierRecord = () => ({
  _schema: "token-usage/v0.28.51",
  timestamp: "<redacted>",
  event: "token_usage",
  request_id: "<redacted>",
  provider: "copilot",
  model: "gpt-5.6-luna",
  path: "/responses",
  status: 200,
  streaming: false,
  input_tokens: 941,
  output_tokens: 283,
  cache_read_tokens: 0,
  cache_write_tokens: 0,
  duration_ms: 3847,
  response_bytes: 14005,
  purpose: "routing_classification",
  x_initiator: "agent",
});
const detectionResult = () => ({ prompt_injection: false, secret_leak: false, malicious_patch: false, reasons: [], warnings: [] });
const detectionResolvedConfig = () => ({ enableApiProxy: true, maxAiCredits: 400, maxRuns: 500, maxCacheMisses: 5, enableTokenSteering: true });
const agentRoutingConfig = () => ({
  experimentalModelRouting: true,
  modelRouting: {
    objective: { goal: "cost", mode: "economy" },
    task: { conversationFile: "/tmp/gh-aw/routing-conversation.json" },
    candidateModels: ["github-copilot/gpt-5.4-mini", "github-copilot/gpt-5.6-luna", "github-copilot/claude-haiku-4.5"],
  },
});
const agentRoutingSelection = () => ({
  _schema: "model-routing/v0.28.51",
  timestamp: "<redacted>",
  event: "model_routing",
  stage: "selection",
  objective: { goal: "cost", mode: "economy" },
  provider: "copilot",
  selected_provider: "copilot",
  wire_model: "gpt-5.6-luna",
  endpoint: "/responses",
  selected_model: "github-copilot/gpt-5.6-luna",
});
const detectionExpectations = { detectionModel: DETECTION_MODEL, allowedModels: ROUTED_ALLOWED, executionOutcome: "success" };
const API_PROXY_LOGS = "sandbox/firewall/logs/api-proxy-logs";
const RESOLVED_CONFIG = "sandbox/firewall/audit/awf-resolved-config.json";

describe("smoke_model_routing_assertions detection", () => {
  let root;
  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "gh-aw-smoke-detection-"));
  });
  afterEach(() => {
    vi.restoreAllMocks();
    fs.rmSync(root, { recursive: true, force: true });
  });

  function write(file, entries) {
    const target = path.join(root, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, typeof entries === "string" ? entries : file.endsWith(".json") ? JSON.stringify(entries) : entries.map(entry => JSON.stringify(entry)).join("\n") + "\n");
  }

  function fixture({ result = detectionResult(), requests = detectionRequests(), config = detectionResolvedConfig() } = {}) {
    if (result) write("detection_result.json", result);
    if (requests) write(TOKEN_USAGE, requests);
    if (config) write(RESOLVED_CONFIG, config);
  }

  const check = (expectations = detectionExpectations) => checkDetectionEvidence({ rootDir: root, ...expectations });
  const checkIds = lines => lines.map(line => line.split(" ")[1]);

  it("passes D1–D3 for an unrouted detection run on the pinned model", () => {
    fixture();
    const { passes, failures } = check();
    expect(failures).toEqual([]);
    expect(checkIds(passes)).toEqual(["D1", "D2", "D3"]);
    expect(passes[1]).toBe("PASS D2 all 2 detection request(s) used claude-haiku-5.5, outside allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]");
  });

  it("passes D3 when model-routing.jsonl exists without selection events", () => {
    fixture();
    write(`${API_PROXY_LOGS}/model-routing.jsonl`, []);
    expect(check().failures).toEqual([]);
  });

  it("fails D1 when the detection step did not succeed, without consulting execution.json", () => {
    fixture();
    write("execution.json", { version: 1, component: "detection", state: "started" });
    expect(check({ ...detectionExpectations, executionOutcome: "failure" }).failures).toEqual(["FAIL D1 detection execution outcome is failure, expected success"]);
  });

  it("fails D1 when the result file is missing, unparseable, or lacks verdict keys", () => {
    fixture({ result: null });
    expect(check().failures).toEqual([expect.stringMatching(/^FAIL D1 missing .*detection_result\.json$/)]);
    write("detection_result.json", "{not json");
    expect(check().failures).toEqual([expect.stringMatching(/^FAIL D1 .*detection_result\.json is not valid JSON/)]);
    write("detection_result.json", { prompt_injection: false, reasons: [] });
    expect(check().failures).toEqual(["FAIL D1 detection_result.json is missing or has malformed verdict key(s) [secret_leak, malicious_patch, warnings]; observed keys: [prompt_injection, reasons]"]);
  });

  it("fails D2 when a detection request used the routed model", () => {
    fixture({ requests: [detectionUsage(), detectionUsage("gpt-5.6-luna", { path: "/responses" })] });
    const { failures } = check();
    expect(failures).toEqual([
      "FAIL D2 detection request(s) not on configured model claude-haiku-5.5: gpt-5.6-luna /responses 200; detection request(s) on allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]: gpt-5.6-luna /responses 200",
    ]);
  });

  it("fails D2 when there are no detection requests or the token usage is missing", () => {
    fixture({ requests: [] });
    expect(check().failures).toEqual(["FAIL D2 no detection requests in the api-proxy token usage"]);
    fs.rmSync(path.join(root, TOKEN_USAGE));
    const { failures } = check();
    expect(checkIds(failures)).toEqual(["D2", "D3"]);
    expect(failures[0]).toMatch(/^FAIL D2 missing api-proxy token-usage\.jsonl/);
  });

  it("fails D2 when the configured detection model is a routing candidate", () => {
    fixture({ requests: [detectionUsage("claude-haiku-4.5")] });
    expect(check({ ...detectionExpectations, detectionModel: "claude-haiku-4.5" }).failures).toEqual([
      "FAIL D2 configured detection model claude-haiku-4.5 is in allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]; it must be disjoint from the routing candidates; detection request(s) on allowed-models [gpt-5.4-mini, gpt-5.6-luna, claude-haiku-4.5]: claude-haiku-4.5 /chat/completions 200",
    ]);
  });

  it("fails D3 when detection token usage contains a routing_classification record", () => {
    fixture({ requests: [agentClassifierRecord(), ...detectionRequests()] });
    const { failures } = check();
    expect(checkIds(failures)).toEqual(["D2", "D3"]);
    expect(failures[1]).toBe("FAIL D3 detection made 1 routing_classification request(s): gpt-5.6-luna /responses 200");
  });

  it("fails D3 when detection has a routing selection or a model-routing config block", () => {
    fixture({ config: agentRoutingConfig() });
    write(`${API_PROXY_LOGS}/model-routing.jsonl`, [agentRoutingSelection()]);
    expect(check().failures).toEqual(["FAIL D3 detection model-routing.jsonl has 1 selection event(s): gpt-5.6-luna /responses; detection AWF resolved config has model-routing setting(s) [modelRouting, experimentalModelRouting]"]);
  });

  it("fails D3 when the resolved AWF config is missing", () => {
    fixture({ config: null });
    expect(check().failures).toEqual([expect.stringMatching(/^FAIL D3 missing .*awf-resolved-config\.json$/)]);
  });

  it("reports missing evidence without duplicate messages when evaluated directly", () => {
    const { failures } = evaluateDetectionEvidence({ requests: [], expectations: detectionExpectations });
    expect(failures).toEqual(["FAIL D1 no parsed detection_result.json", "FAIL D2 no detection requests in the api-proxy token usage", "FAIL D3 no parsed detection AWF resolved config"]);
  });

  describe("detectionMain", () => {
    it("logs every check and fails the step on failure", async () => {
      fixture({ requests: [agentClassifierRecord()] });
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      const results = await detectionMain({ core, rootDir: root, ...detectionExpectations });
      expect(core.info).toHaveBeenCalledWith(expect.stringMatching(/^PASS D1 /));
      expect(core.error).toHaveBeenCalledWith(expect.stringMatching(/^FAIL D3 /));
      expect(core.setFailed).toHaveBeenCalledWith(expect.stringContaining(`Threat-detection smoke assertions failed (${results.failures.length}):\nFAIL D2`));
    });

    it("does not fail the step when every check passes", async () => {
      fixture();
      const core = { info: vi.fn(), error: vi.fn(), setFailed: vi.fn() };
      await detectionMain({ core, rootDir: root, ...detectionExpectations });
      expect(core.setFailed).not.toHaveBeenCalled();
      expect(core.error).not.toHaveBeenCalled();
      expect(core.info).toHaveBeenLastCalledWith("All 3 threat-detection smoke assertions passed");
    });
  });
});

describe("selection provenance and fallback smoke assertions", () => {
  let root;
  const write = (relativePath, content) => {
    const file = path.join(root, relativePath);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, Array.isArray(content) ? `${content.map(item => JSON.stringify(item)).join("\n")}\n` : typeof content === "string" ? content : JSON.stringify(content));
  };

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "smoke-fallback-"));
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  const fallbackReflect = {
    endpoints: [
      {
        provider: "copilot",
        routing_models: [
          { model_id: "gpt-5.3-codex", supported_endpoints: ["/responses"], supported_reasoning_efforts: ["low", "medium", "high"] },
          { model_id: "gpt-5.6-luna", supported_endpoints: ["/responses"], supported_reasoning_efforts: ["high"] },
        ],
      },
    ],
  };

  it("requires selectionSource to be present and match when expectedSelectionSource is router", () => {
    write("usage/aw_session.jsonl", [workflowInfo(), selection()]);
    write(TOKEN_USAGE, [classifier(), luna()]);
    write("sandbox/firewall/awf-reflect.json", reflect);

    // Omitted expectedSelectionSource keeps pre-fallback AWF compatibility.
    expect(checkModelRoutingEvidence({ rootDir: root, buildSession: false, allowedModels: ROUTED_ALLOWED }).failures).toEqual([]);

    // Explicit expectedSelectionSource: "router" fails loudly when selectionSource is missing.
    const missing = checkModelRoutingEvidence({ rootDir: root, buildSession: false, allowedModels: ROUTED_ALLOWED, expectedSelectionSource: "router" });
    expect(missing.failures).toEqual([expect.stringMatching(/^FAIL R1 .*selectionSource is missing, expected router/)]);

    // Passes when selectionSource is "router".
    write("usage/aw_session.jsonl", [
      workflowInfo(),
      {
        ...selection(),
        data: { ...selection().data, selectionSource: "router", fallbackReason: null, fallbackTier: null },
      },
    ]);
    const matched = checkModelRoutingEvidence({ rootDir: root, buildSession: false, allowedModels: ROUTED_ALLOWED, expectedSelectionSource: "router" });
    expect(matched.failures).toEqual([]);
    expect(matched.passes).toContainEqual(expect.stringMatching(/^PASS R1 .*selection_source=router/));
  });

  it("fails both explicit router expectation and omitted expectation when session records a fallback selection", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: { ...selection("gpt-5.3-codex", "/responses").data, selectionSource: "fallback", fallbackReason: "no_route", fallbackTier: "standard", router: null },
      },
    ]);
    write(TOKEN_USAGE, [classifier("gpt-5.6-luna"), usage("gpt-5.3-codex", "/responses", 200)]);
    write("sandbox/firewall/awf-reflect.json", fallbackReflect);

    const omitted = checkModelRoutingEvidence({ rootDir: root, buildSession: false, allowedModels: ["gpt-5.3-codex"] });
    expect(omitted.failures).toEqual([expect.stringMatching(/^FAIL R1 .*selectionSource is fallback, expected router/)]);

    const explicitRouter = checkModelRoutingEvidence({ rootDir: root, buildSession: false, allowedModels: ["gpt-5.3-codex"], expectedSelectionSource: "router" });
    expect(explicitRouter.failures).toEqual([expect.stringMatching(/^FAIL R1 .*selectionSource is fallback, expected router/)]);

    // Explicitly null selectionSource is not equivalent to an absent pre-fallback field.
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: { ...selection("gpt-5.3-codex", "/responses").data, selectionSource: null },
      },
    ]);
    const nullSource = checkModelRoutingEvidence({ rootDir: root, buildSession: false, allowedModels: ["gpt-5.3-codex"] });
    expect(nullSource.failures).toEqual([expect.stringMatching(/^FAIL R1 .*selectionSource is null, expected router/)]);
  });

  it("checks requested mode and effort in P1 without rejecting degraded classification on expected fallback runs", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: {
          ...selection("gpt-5.3-codex", "/responses").data,
          objective: { goal: "cost", mode: "auto" },
          mode: null,
          selectedEffort: "medium",
          degradedClassification: true,
          degradedReason: "no_route",
          selectionSource: "fallback",
          fallbackReason: "no_route",
          fallbackTier: "standard",
          router: null,
        },
      },
    ]);
    write(TOKEN_USAGE, [usage("gpt-5.3-codex", "/responses", 200)]);
    write("sandbox/firewall/awf-reflect.json", fallbackReflect);

    const passed = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      routingMode: "auto",
      expectedSelectionSource: "fallback",
      expectedFallbackReason: "no_route",
      expectedFallbackTier: "standard",
      expectedClassifierRequests: 0,
    });
    expect(passed.failures).toEqual([]);
    expect(passed.passes).toContainEqual(expect.stringMatching(/^PASS P1 requested mode auto; recommended profile null and selected effort medium are valid/));

    const wrongMode = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      routingMode: "economy",
      expectedSelectionSource: "fallback",
      expectedFallbackReason: "no_route",
      expectedFallbackTier: "standard",
      expectedClassifierRequests: 0,
    });
    expect(wrongMode.failures).toEqual([expect.stringMatching(/^FAIL P1 requested mode \(objective\.mode\) is auto, expected economy/)]);
  });

  it("passes a shortlist-miss no_route fallback with expectedClassifierRequests=0 and fails if 0 is not requested explicitly", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: { ...selection("gpt-5.3-codex", "/responses").data, selectionSource: "fallback", fallbackReason: "no_route", fallbackTier: "standard", router: null },
      },
    ]);
    write(TOKEN_USAGE, [usage("gpt-5.3-codex", "/responses", 200)]);
    write("sandbox/firewall/awf-reflect.json", fallbackReflect);

    // Never infers 0 classifier requests from fallback + no_route.
    const defaultR2 = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "fallback",
      expectedFallbackReason: "no_route",
      expectedFallbackTier: "standard",
    });
    expect(defaultR2.failures).toEqual(["FAIL R2 expected exactly 1 routing_classification request, observed 0: none"]);

    // Passes when expectedClassifierRequests: 0 is explicitly specified.
    const explicitZero = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "fallback",
      expectedFallbackReason: "no_route",
      expectedFallbackTier: "standard",
      expectedClassifierRequests: 0,
    });
    expect(explicitZero.failures).toEqual([]);
    expect(explicitZero.passes).toContainEqual(expect.stringMatching(/^PASS R1 .*selection_source=fallback, fallback_reason=no_route, fallback_tier=standard/));
    expect(explicitZero.passes).toContain("PASS R2 0 routing_classification requests as expected");
  });

  it("passes a no_route fallback after 1 classifier request with default R2", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: { ...selection("gpt-5.3-codex", "/responses").data, selectionSource: "fallback", fallbackReason: "no_route", fallbackTier: "standard", router: null },
      },
    ]);
    write(TOKEN_USAGE, [classifier("gpt-5.6-luna"), usage("gpt-5.3-codex", "/responses", 200)]);
    write("sandbox/firewall/awf-reflect.json", fallbackReflect);

    const results = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "fallback",
      expectedFallbackReason: "no_route",
      expectedFallbackTier: "standard",
    });
    expect(results.failures).toEqual([]);
    expect(results.passes).toContainEqual(expect.stringMatching(/^PASS R2 one routing_classification request:/));
  });

  it("reads selection provenance solely from usage/aw_session.jsonl even when model-routing.jsonl disagrees", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: { ...selection("gpt-5.3-codex", "/responses").data, selectionSource: "fallback", fallbackReason: "no_route", fallbackTier: "standard", router: null },
      },
    ]);
    // Contradictory side log claiming router pick.
    write("sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", [
      { _schema: "model-routing/v0.29.21", stage: "selection", selected_model: "github-copilot/gpt-5.3-codex", wire_model: "gpt-5.3-codex", endpoint: "/responses", selection_source: "router", fallback_reason: null, fallback_tier: null },
    ]);
    write(TOKEN_USAGE, [usage("gpt-5.3-codex", "/responses", 200)]);
    write("sandbox/firewall/awf-reflect.json", fallbackReflect);

    const fallbackCheck = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "fallback",
      expectedFallbackReason: "no_route",
      expectedFallbackTier: "standard",
      expectedClassifierRequests: 0,
    });
    expect(fallbackCheck.failures).toEqual([]);

    const routerCheck = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "router",
    });
    expect(routerCheck.failures).toContainEqual(expect.stringMatching(/^FAIL R1 .*selectionSource is fallback, expected router/));
  });

  it("rejects expectedClassifierRequests=0 on router or legacy smokes", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo(),
      {
        ...selection(),
        data: { ...selection().data, selectionSource: "router", fallbackReason: null, fallbackTier: null },
      },
    ]);
    write(TOKEN_USAGE, [luna()]);
    write("sandbox/firewall/awf-reflect.json", reflect);

    const explicitRouter = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ROUTED_ALLOWED,
      expectedSelectionSource: "router",
      expectedClassifierRequests: 0,
    });
    expect(explicitRouter.failures).toEqual(['FAIL R2 expectedClassifierRequests=0 is only allowed when expectedSelectionSource="fallback"']);

    const omittedSource = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ROUTED_ALLOWED,
      expectedClassifierRequests: 0,
    });
    expect(omittedSource.failures).toEqual(['FAIL R2 expectedClassifierRequests=0 is only allowed when expectedSelectionSource="fallback"']);
  });

  it("fails R1 when fallbackReason or fallbackTier is missing or mismatched", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo("selected", "gpt-5.3-codex"),
      {
        ...selection("gpt-5.3-codex", "/responses"),
        data: { ...selection("gpt-5.3-codex", "/responses").data, selectionSource: "fallback", fallbackReason: null, fallbackTier: null },
      },
    ]);
    write(TOKEN_USAGE, [usage("gpt-5.3-codex", "/responses", 200)]);
    write("sandbox/firewall/awf-reflect.json", fallbackReflect);

    const missingFields = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "fallback",
      expectedClassifierRequests: 0,
    });
    expect(missingFields.failures).toEqual([expect.stringMatching(/^FAIL R1 .*fallbackReason is missing.*fallbackTier is missing/)]);

    const badConfig = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.3-codex"],
      expectedSelectionSource: "router",
      expectedFallbackReason: "no_route",
    });
    expect(badConfig.failures).toContainEqual(expect.stringMatching(/^FAIL R1 .*expectedFallbackReason\/expectedFallbackTier require expectedSelectionSource="fallback"/));
  });
});

describe("dynamically routed sub-agent assertions", () => {
  let root;
  const write = (relativePath, content) => {
    const file = path.join(root, relativePath);
    fs.mkdirSync(path.dirname(file), { recursive: true });
    fs.writeFileSync(file, Array.isArray(content) ? `${content.map(item => JSON.stringify(item)).join("\n")}\n` : typeof content === "string" ? content : JSON.stringify(content));
  };

  beforeEach(() => {
    root = fs.mkdtempSync(path.join(os.tmpdir(), "smoke-routed-subagent-"));
  });

  afterEach(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  const routerSelection = (model = "gpt-5.6-luna", endpoint = "/responses", extra = {}) => ({
    ...selection(model, endpoint),
    data: { ...selection(model, endpoint).data, selectionSource: "router", selectedEffort: "medium", ...extra },
  });

  const subagentSelection = (role, wireModel, extra = {}, provenancePath = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl") => ({
    type: "firewall.model_routing",
    data: {
      schema: "model-routing/v0.29.25",
      stage: "subagent_selection",
      role,
      provider: "copilot",
      wireModel,
      effort: "medium",
      selectionSource: "router",
      ...extra,
    },
    provenance: { component: "firewall", phase: "agent", path: provenancePath, index: 2 },
  });

  const subagentClassification = (role, extra = {}) => ({
    type: "firewall.model_routing",
    data: {
      schema: "model-routing/v0.29.25",
      stage: "subagent_classification",
      role,
      provider: "copilot",
      labels: ["simple"],
      mode: "economy",
      classifierModel: "gpt-5.6-luna",
      degradedClassification: false,
      degradedReason: null,
      classifierAttempts: 1,
      ...extra,
    },
    provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index: 1 },
  });

  const modelResolution = (role, configuredModel, resolvedModel, extra = {}) => ({
    type: "model.resolution",
    data: {
      engine: "copilot",
      role,
      configured_model: configuredModel,
      resolved_model: resolvedModel,
      provider: "copilot",
      status: "resolved",
      cause: null,
      effort: "medium",
      tier: "lightweight",
      selection_source: "router",
      ...extra,
    },
    provenance: { component: "model_resolution", phase: "agent", path: "agent/model-resolution.json", index: 0 },
  });

  const subagentLifecycle = (agentName, agentId, model, extra = {}) => [
    sdkEvent("subagent.started", agentName, { agentType: agentName, model, ...extra }, agentId),
    sdkEvent("subagent.completed", agentName, { model, firstDispatchedModel: servedModel(model) }, agentId),
  ];

  const evalRouted = ({
    events = [
      workflowInfo(),
      routerSelection(),
      subagentClassification("economy-whoami"),
      subagentSelection("economy-whoami", "claude-haiku-4.5"),
      modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
      ...subagentLifecycle("economy-whoami", "agent-economy", "copilot-completions/claude-haiku-4.5"),
    ],
    requests = [classifier(), classifier(), luna(), sdkHaiku(), luna()],
    subAgents = [{ name: "economy-whoami", routed: true, configuredModel: "router/economy" }],
    reflectData = reflect,
    extraExpectations = {},
  } = {}) =>
    evaluateModelRoutingEvidence({
      events,
      requests,
      reflect: reflectData,
      expectations: { allowedModels: ["gpt-5.6-luna"], expectedSelectionSource: "router", subAgents, ...extraExpectations },
    });

  it("passes mixed statically pinned and dynamically routed (router/economy and auto) sub-agents", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo(),
      routerSelection(),
      subagentClassification("economy-whoami"),
      subagentClassification("auto-whoami"),
      subagentSelection("economy-whoami", "claude-haiku-4.5"),
      subagentSelection("auto-whoami", "gpt-5.4-mini"),
      modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
      modelResolution("auto-whoami", "auto", "gpt-5.4-mini"),
      ...subagentLifecycle("haiku-whoami", SDK_AGENT_ID, "copilot-completions/claude-haiku-4.5"),
      ...subagentLifecycle("economy-whoami", "agent-economy-1", "copilot-completions/claude-haiku-4.5"),
      ...subagentLifecycle("auto-whoami", "agent-auto-1", "copilot/gpt-5.4-mini"),
      harnessOutcome(),
    ]);
    write(TOKEN_USAGE, [classifier(), classifier(), classifier(), luna(200, "/responses", { x_initiator: "user" }), sdkHaiku(), sdkHaiku(200, "/v1/messages"), usage("gpt-5.4-mini", "/responses", 200), luna()]);
    write("sandbox/firewall/awf-reflect.json", reflect);

    const results = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.6-luna"],
      mainEndpoint: "/responses",
      expectedSelectionSource: "router",
      requireDeclaredAgentNames: true,
      subAgents: [
        { name: "haiku-whoami", model: "claude-haiku-4.5", endpoint: "/chat/completions" },
        { name: "economy-whoami", routed: true, configuredModel: "router/economy", expectedSelectionSource: "router", endpoint: "/v1/messages" },
        { name: "auto-whoami", routed: true, configuredModel: "auto" },
      ],
    });
    expect(results.failures).toEqual([]);
    expect(results.passes).toEqual(
      expect.arrayContaining([
        expect.stringMatching(/^PASS C1 static sub-agent models are distinct.*2 routed sub-agent expectation\(s\) valid/),
        expect.stringMatching(/^PASS R2 3 routing_classification requests:/),
        "PASS R4 all 2 main-agent request(s) used allowed models",
        "PASS M1 all 2 main-agent request(s) used /responses",
        "PASS S5 sub-agent economy-whoami resolved claude-haiku-4.5 (configured=router/economy, selection_source=router, classification=ok)",
        "PASS S5 sub-agent auto-whoami resolved gpt-5.4-mini (configured=auto, selection_source=router, classification=ok)",
        "PASS S3 sub-agent haiku-whoami request claude-haiku-4.5 /chat/completions 200",
        "PASS S3 sub-agent economy-whoami request claude-haiku-4.5 /v1/messages 200",
        "PASS S3 sub-agent auto-whoami request gpt-5.4-mini /responses 200",
      ])
    );
  });

  it("passes when a routed sub-agent selects the same model as main with session request correlation and excludes it from H3", () => {
    const economyId = "agent-economy-overlap";
    const mainReq1 = luna(200, "/responses", { x_initiator: "user" });
    const subReq = luna(200, "/responses", { agent_id: economyId });
    const mainReq2 = luna(200, "/responses");
    const routingRequest = (reqId, requestedEffort) => ({
      type: "firewall.model_routing",
      data: { stage: "request", requestId: reqId, requestedModel: "gpt-5.6-luna", requestedEffort },
      provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index: 5 },
    });
    write("usage/aw_session.jsonl", [
      workflowInfo(),
      routerSelection("gpt-5.6-luna", "/responses", { selectedEffort: "high" }),
      subagentClassification("economy-whoami"),
      subagentSelection("economy-whoami", "gpt-5.6-luna", { effort: "low" }),
      modelResolution("economy-whoami", "router/economy", "gpt-5.6-luna", { effort: "low" }),
      ...subagentLifecycle("economy-whoami", economyId, "copilot/gpt-5.6-luna"),
      routingRequest(mainReq1.request_id, "high"),
      routingRequest(subReq.request_id, "low"),
      routingRequest(mainReq2.request_id, "high"),
    ]);
    write(TOKEN_USAGE, [classifier(), classifier(), mainReq1, subReq, mainReq2]);
    write("sandbox/firewall/awf-reflect.json", reflect);

    const results = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.6-luna"],
      mainEndpoint: "/responses",
      expectedSelectionSource: "router",
      expectRequestedEffortMatchesSelection: true,
      subAgents: [{ name: "economy-whoami", routed: true, configuredModel: "router/economy" }],
    });
    expect(results.failures).toEqual([]);
    expect(results.passes).toEqual(
      expect.arrayContaining([
        "PASS R4 all 2 main-agent request(s) used allowed models",
        "PASS H3 all 2 main-agent request(s) requested the selected effort high",
        "PASS S5 sub-agent economy-whoami resolved gpt-5.6-luna (configured=router/economy, selection_source=router, classification=ok)",
        "PASS S3 sub-agent economy-whoami request gpt-5.6-luna /responses 200",
      ])
    );

    // Correlation still catches a failed sub-agent request even when main succeeded on the same model.
    write(TOKEN_USAGE, [classifier(), classifier(), mainReq1, luna(500, "/responses", { agent_id: economyId }), mainReq2]);
    const subFailed = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.6-luna"],
      mainEndpoint: "/responses",
      expectedSelectionSource: "router",
      subAgents: [{ name: "economy-whoami", routed: true, configuredModel: "router/economy" }],
    });
    expect(subFailed.failures).toEqual([expect.stringMatching(/^FAIL S3 sub-agent economy-whoami: no 200 request for copilot\/gpt-5\.6-luna on \/responses.*\/responses 500/)]);
  });

  it("keeps a shared-model request in main policy checks without a matching proxy agent ID", () => {
    const agentId = "agent-economy";
    const main = luna(200, "/responses", { agent_id: "main" });
    const linked = luna();
    write("usage/aw_session.jsonl", [
      workflowInfo(),
      routerSelection("gpt-5.6-luna", "/responses", { selectedEffort: "high" }),
      subagentClassification("economy-whoami"),
      subagentSelection("economy-whoami", "gpt-5.6-luna"),
      modelResolution("economy-whoami", "router/economy", "gpt-5.6-luna"),
      ...subagentLifecycle("economy-whoami", agentId, "gpt-5.6-luna", { requestId: linked.request_id }),
      ...[main, linked].map((request, index) => ({
        type: "firewall.model_routing",
        data: { stage: "request", requestId: request.request_id, requestedModel: request.model, requestedEffort: index ? "medium" : "high" },
        provenance: { component: "firewall", phase: "agent", path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl", index: 5 + index },
      })),
    ]);
    write(TOKEN_USAGE, [classifier(), classifier(), main, linked]);
    write("sandbox/firewall/awf-reflect.json", reflect);

    const results = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.6-luna"],
      expectRequestedEffortMatchesSelection: true,
      subAgents: [{ name: "economy-whoami", routed: true }],
    });
    expect(results.passes).toContain("PASS S3 sub-agent economy-whoami request gpt-5.6-luna /responses 200");
    expect(results.failures).toContain(`FAIL H3 1 of 2 main-agent request(s) did not request the selected effort: ${linked.request_id} requested=medium selected=high`);
  });

  it("handles uncorrelated overlap with main's model and prevents double-counting a single 200 response", () => {
    const overlapEvents = [
      workflowInfo(),
      routerSelection(),
      subagentClassification("economy-whoami"),
      subagentSelection("economy-whoami", "gpt-5.6-luna"),
      modelResolution("economy-whoami", "router/economy", "gpt-5.6-luna"),
      ...subagentLifecycle("economy-whoami", "agent-economy-uncorrelated", "copilot/gpt-5.6-luna"),
    ];

    const passed = evalRouted({
      events: overlapEvents,
      requests: [classifier(), classifier(), luna(200, "/responses", { x_initiator: "user" }), luna(), luna()],
      extraExpectations: { mainEndpoint: "/responses" },
    });
    expect(passed.failures).toEqual([]);
    expect(passed.passes).toContain("PASS R4 all 3 main-agent request(s) used allowed models");
    expect(passed.passes).toContain("PASS S3 sub-agent economy-whoami request gpt-5.6-luna /responses 200");

    const identifiedMain = evalRouted({
      events: overlapEvents,
      requests: [classifier(), classifier(), luna(200, "/responses", { agent_id: "main" }), luna()],
      extraExpectations: { mainEndpoint: "/responses" },
    });
    expect(identifiedMain.failures).toEqual([]);

    const mainResponse = luna(200, "/responses", { x_initiator: "user" });
    const singleResponse = evalRouted({
      events: overlapEvents,
      requests: [classifier(), classifier(), mainResponse, { ...mainResponse }, luna(200, "/chat/completions")],
    });
    expect(singleResponse.failures).toEqual([
      "FAIL S3 sub-agent economy-whoami: only 1 uncorrelated 200 request(s) for gpt-5.6-luna, need at least 2 across sharing agents [main, economy-whoami]; observed: /responses 200, /responses 200, /chat/completions 200",
    ]);
  });

  it("does not infer a missing static endpoint from reflect", () => {
    const results = evalRouted({
      subAgents: [{ name: "economy-whoami", model: "claude-haiku-4.5", endpoint: /** @type {any} */ undefined }],
    });
    expect(results.failures).toContainEqual(expect.stringMatching(/^FAIL S3 sub-agent economy-whoami: no 200 request/));
  });

  it("requires protected token-usage.jsonl when routed sub-agent expectations are present", () => {
    write("usage/aw_session.jsonl", [
      workflowInfo(),
      routerSelection(),
      subagentClassification("economy-whoami"),
      subagentSelection("economy-whoami", "claude-haiku-4.5"),
      modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
      ...subagentLifecycle("economy-whoami", "agent-economy-legacy", "copilot-completions/claude-haiku-4.5"),
    ]);
    // Write only to the legacy agent-writable path.
    write("sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl", [classifier(), classifier(), luna(), sdkHaiku(), luna()]);
    write("sandbox/firewall/awf-reflect.json", reflect);

    const results = checkModelRoutingEvidence({
      rootDir: root,
      buildSession: false,
      allowedModels: ["gpt-5.6-luna"],
      expectedSelectionSource: "router",
      subAgents: [{ name: "economy-whoami", routed: true, configuredModel: "router/economy" }],
    });
    expect(results.failures).toContainEqual(expect.stringMatching(/^FAIL E2 evidence: missing protected api-proxy token-usage\.jsonl/));
  });

  it("fails S5, S3, and R4 when protected subagent_selection is missing or comes from an unprotected path", () => {
    const results = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami"),
        subagentSelection("economy-whoami", "claude-haiku-4.5", {}, "sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl"),
        modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
        ...subagentLifecycle("economy-whoami", "agent-economy-unprotected", "copilot-completions/claude-haiku-4.5"),
      ],
    });
    expect(results.failures).toEqual(
      expect.arrayContaining([
        "FAIL S5 sub-agent economy-whoami: no protected firewall subagent_selection record (ignored 1 unprotected subagent_selection record(s))",
        "FAIL S3 sub-agent economy-whoami: no resolved model from protected subagent_selection to verify",
        "FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.6-luna]: claude-haiku-4.5 /chat/completions 200",
      ])
    );
  });

  it("fails S5 when selection_source is tier_fallback, resolution failed, or configured_model mismatches", () => {
    const fallbackResults = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami"),
        subagentSelection("economy-whoami", "claude-haiku-4.5", { selectionSource: "tier_fallback" }),
        modelResolution("economy-whoami", "auto", "claude-haiku-4.5", { selection_source: "tier_fallback" }),
        ...subagentLifecycle("economy-whoami", "agent-economy-fallback", "copilot-completions/claude-haiku-4.5"),
      ],
    });
    expect(fallbackResults.failures).toEqual([
      "FAIL S5 sub-agent economy-whoami: protected subagent_selection selectionSource is tier_fallback, expected router; model.resolution selection_source is tier_fallback, expected router; model.resolution configured_model is auto, expected router/economy",
    ]);

    const failedRes = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami"),
        subagentSelection("economy-whoami", "claude-haiku-4.5"),
        modelResolution("economy-whoami", "router/economy", null, { status: "failed", cause: "no_eligible_candidate" }),
        ...subagentLifecycle("economy-whoami", "agent-economy-fallback", "copilot-completions/claude-haiku-4.5"),
      ],
    });
    expect(failedRes.failures).toEqual(["FAIL S5 sub-agent economy-whoami: model.resolution status is failed (cause no_eligible_candidate), expected resolved; model.resolution has no resolved_model"]);
  });

  it("checks startup subagent_classification (including retry attempts) and allows opting out with expectClassification=false", () => {
    const noClassEvents = [
      workflowInfo(),
      routerSelection(),
      subagentSelection("economy-whoami", "claude-haiku-4.5"),
      modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
      ...subagentLifecycle("economy-whoami", "agent-economy-class", "copilot-completions/claude-haiku-4.5"),
    ];

    const missingClass = evalRouted({ events: noClassEvents, requests: [classifier(), luna(), sdkHaiku(), luna()] });
    expect(missingClass.failures).toEqual(
      expect.arrayContaining([expect.stringMatching(/^FAIL R2 expected exactly 2 routing_classification requests, observed 1/), "FAIL S5 sub-agent economy-whoami: no protected firewall subagent_classification record"])
    );

    const unstaged = evalRouted({
      events: noClassEvents,
      requests: [classifier(), luna(), sdkHaiku(), luna()],
      subAgents: [{ name: "economy-whoami", routed: true, configuredModel: "router/economy", expectClassification: false }],
    });
    expect(unstaged.failures).toEqual([]);

    const retried = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami", { classifierAttempts: 2 }),
        subagentSelection("economy-whoami", "claude-haiku-4.5"),
        modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
        ...subagentLifecycle("economy-whoami", "agent-economy-class", "copilot-completions/claude-haiku-4.5"),
      ],
      requests: [classifier(), classifier(), classifier(), luna(), sdkHaiku(), luna()],
    });
    expect(retried.failures).toEqual([]);
    expect(retried.passes).toContainEqual(expect.stringMatching(/^PASS R2 3 routing_classification requests:/));

    const degraded = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami", { degradedClassification: true, degradedReason: "routing_timeout" }),
        subagentSelection("economy-whoami", "claude-haiku-4.5"),
        modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
        ...subagentLifecycle("economy-whoami", "agent-economy-class", "copilot-completions/claude-haiku-4.5"),
      ],
    });
    expect(degraded.failures).toEqual(["FAIL S5 sub-agent economy-whoami: startup subagent_classification degraded (degraded_reason=routing_timeout)"]);
  });

  it("fails on model, provider, or cancellation mismatches and rejects conflicting selections", () => {
    const mismatch = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami"),
        subagentSelection("economy-whoami", "claude-haiku-4.5"),
        modelResolution("economy-whoami", "router/economy", "gpt-5.4-mini"),
        ...subagentLifecycle("economy-whoami", "agent-economy-mismatch", "copilot/gpt-5.4-mini"),
      ],
      requests: [classifier(), classifier(), luna(), usage("gpt-5.4-mini", "/responses", 200), luna()],
    });
    expect(mismatch.failures).toEqual(
      expect.arrayContaining([
        "FAIL S5 sub-agent economy-whoami: model.resolution resolved_model gpt-5.4-mini does not match protected subagent_selection wireModel claude-haiku-4.5",
        expect.stringMatching(
          /^FAIL S3 sub-agent economy-whoami: no 200 request for copilot\/claude-haiku-4\.5 on \/chat\/completions or \/v1\/messages; recorded model\(s\) \[copilot\/gpt-5\.4-mini, gpt-5\.4-mini\] differ from selected claude-haiku-4\.5/
        ),
        "FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.6-luna]: gpt-5.4-mini /responses 200",
      ])
    );

    const multiProviderReflect = {
      endpoints: [{ provider: "openai", routing_models: [{ model_id: "gpt-5.4-mini", supported_endpoints: ["responses"] }] }, reflect.endpoints[1]],
    };
    const providerEvents = [
      workflowInfo(),
      routerSelection(),
      subagentClassification("economy-whoami", { provider: "openai" }),
      subagentSelection("economy-whoami", "gpt-5.4-mini", { provider: "openai" }),
      modelResolution("economy-whoami", "router/economy", "gpt-5.4-mini", { provider: "openai" }),
      ...subagentLifecycle("economy-whoami", "agent-economy-provider", "openai/gpt-5.4-mini"),
    ];
    const wrongProvider = evalRouted({
      events: providerEvents,
      requests: [classifier(), classifier(), luna(), usage("gpt-5.4-mini", "/responses", 200, { provider: "copilot" }), luna()],
      reflectData: multiProviderReflect,
    });
    expect(wrongProvider.failures).toEqual(
      expect.arrayContaining([
        expect.stringMatching(/^FAIL S3 sub-agent economy-whoami: no 200 request for openai\/gpt-5\.4-mini on \/responses or \/v1\/responses/),
        "FAIL R4 main-agent request(s) on models outside allowed-models [gpt-5.6-luna]: gpt-5.4-mini /responses 200",
      ])
    );

    const child = usage("gpt-5.4-mini", "/v1/responses", 200, { provider: "openai", agent_id: "agent-economy-provider" });
    const checkProvider = (events, requests = [child]) =>
      evalRouted({
        events,
        requests: [classifier(), classifier(), luna(), ...requests],
        reflectData: multiProviderReflect,
        extraExpectations: { nativeProvider: "anthropic" },
      });
    expect(checkProvider(providerEvents).passes).toContain("PASS S3 sub-agent economy-whoami request gpt-5.4-mini /v1/responses 200");
    expect(checkProvider(providerEvents, [{ ...child, agent_id: "another-agent" }]).failures).toContainEqual(expect.stringMatching(/^FAIL S3 .*no 200 request/));
    expect(checkProvider(providerEvents, [child, { ...child, provider: "copilot" }]).failures).toContainEqual(expect.stringMatching(/^FAIL S3 .*different model or provider/));
    expect(checkProvider(providerEvents.map(event => (event.data?.stage === "subagent_selection" ? { ...event, data: { ...event.data, provider: undefined } } : event))).failures).toContain(
      "FAIL S5 sub-agent economy-whoami: protected subagent_selection has no provider"
    );
    expect(checkProvider(providerEvents.map(event => (event.type === "model.resolution" ? { ...event, data: { ...event.data, provider: "copilot" } } : event))).failures).toContain(
      "FAIL S5 sub-agent economy-whoami: model.resolution provider copilot does not match protected subagent_selection provider openai"
    );

    const cancelledOnly = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami"),
        subagentSelection("economy-whoami", "claude-haiku-4.5"),
        modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
        sdkEvent("subagent.started", "economy-whoami", { agentType: "economy-whoami", model: "copilot-completions/claude-haiku-4.5" }, "agent-cancelled"),
        sdkEvent("subagent.completed", "economy-whoami", { model: "copilot-completions/claude-haiku-4.5", firstDispatchedModel: "claude-haiku-4.5", cancelled: true }, "agent-cancelled"),
      ],
    });
    expect(cancelledOnly.failures).toEqual([expect.stringMatching(/^FAIL S2 sub-agent economy-whoami: completed=0 failed=0/)]);

    const conflicting = evalRouted({
      events: [
        workflowInfo(),
        routerSelection(),
        subagentClassification("economy-whoami"),
        subagentSelection("economy-whoami", "claude-haiku-4.5"),
        subagentSelection("economy-whoami", "gpt-5.4-mini"),
        modelResolution("economy-whoami", "router/economy", "claude-haiku-4.5"),
        ...subagentLifecycle("economy-whoami", "agent-economy-conflict", "copilot-completions/claude-haiku-4.5"),
      ],
    });
    expect(conflicting.failures).toEqual(
      expect.arrayContaining([
        "FAIL S5 sub-agent economy-whoami: conflicting protected firewall subagent_selection records: claude-haiku-4.5 (router), gpt-5.4-mini (router)",
        "FAIL S3 sub-agent economy-whoami: no resolved model from protected subagent_selection to verify",
      ])
    );
  });

  it("fails C1 on invalid routed sub-agent configuration", () => {
    const results = evalRouted({
      events: [workflowInfo(), routerSelection()],
      requests: [classifier(), luna()],
      subAgents: [
        { name: "economy-whoami", routed: true, model: "claude-haiku-4.5", expectedSelectionSource: /** @type {any} */ "fallback", expectClassification: false },
        { name: "economy-whoami", routed: true, configuredModel: " ", expectClassification: false },
      ],
    });
    expect(results.failures).toContainEqual(
      expect.stringMatching(/^FAIL C1 .*duplicate declared sub-agent name\(s\): economy-whoami.*must not specify a fixed model.*expectedSelectionSource must be one of router, tier_fallback.*configuredModel must be a non-empty string/)
    );
  });
});
