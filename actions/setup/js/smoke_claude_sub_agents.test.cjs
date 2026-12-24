import fs from "node:fs";
import { createRequire } from "node:module";
import { describe, test, expect } from "vitest";
import { Readable } from "node:stream";
import { readLockFileHeaders } from "./lock_file_headers.cjs";

const require = createRequire(import.meta.url);
const runs = require("./fixtures/claude_codex_subagent_runs.cjs");
const workflow = fs.readFileSync(new URL("../../../.github/workflows/smoke-claude-sub-agents.md", import.meta.url), "utf8");
const script = workflow
  .split("      script: |\n")[1]
  .split("\n---")[0]
  .replace(/^        /gm, "");
const AsyncFunction = Object.getPrototypeOf(async function () {}).constructor;
const MARKER = "GH-AW-CLAUDE-SUBAGENT-MARKER-7F3A";
const ROUTED_MARKER = "GH-AW-CLAUDE-SUBAGENT-ROUTED-MARKER-9C4E";
const PROTECTED_ROUTING_PROVENANCE = {
  component: "firewall",
  phase: "agent",
  path: "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl",
};
const clone = value => JSON.parse(JSON.stringify(value));

/**
 * Passing evidence derived from the Typist run 39415087125 record shapes (fixture mutation:
 * both workers are registered, the first two `Agent` calls name them in the foreground, and
 * their started/configured/completed records belong to them on their resolved ids). The worker
 * prompt records follow smoke-claude-sub-agents run 39536972987 (Claude Code 2.1.296): the
 * stream carries each worker's `user` prompt with `parent_tool_use_id`, but none of its
 * assistant messages.
 */
function passingEvidence() {
  const model = "claude-haiku-5-5";
  const routedModel = "claude-sonnet-4-6";
  const toolUse = { ...clone(runs.typistAgentToolUse), input: { description: "Return marker", subagent_type: "marker-worker", prompt: "marker?" } };
  const routedToolUse = { ...clone(runs.typistAgentToolUse), id: "toolu_routed_worker_1", input: { description: "Return routed marker", subagent_type: "routed-worker", prompt: "marker?" } };
  const started = clone(runs.typistFallbackSubagentStarted);
  Object.assign(started.data, { toolCallId: toolUse.id, agentName: "marker-worker", agentType: "marker-worker", executionMode: "foreground" });
  const configured = clone(runs.typistFallbackSubagentConfigured);
  configured.data.model = model;
  const routedStarted = clone(runs.typistFallbackSubagentStarted);
  routedStarted.agentId = "agent-routed-worker";
  Object.assign(routedStarted.data, { toolCallId: routedToolUse.id, agentName: "routed-worker", agentType: "routed-worker", executionMode: "foreground" });
  const routedConfigured = clone(runs.typistFallbackSubagentConfigured);
  routedConfigured.agentId = routedStarted.agentId;
  routedConfigured.data.model = routedModel;
  return {
    model,
    routedModel,
    events: [
      { type: "model.resolution", data: { engine: "claude", role: "marker-worker", configured_model: "small", resolved_model: model, provider: "anthropic", status: "resolved", cause: null } },
      { type: "model.resolution", data: { engine: "claude", role: "routed-worker", configured_model: "router/economy", resolved_model: routedModel, provider: "anthropic", status: "resolved", selection_source: "router", cause: null } },
      { type: "firewall.model_routing", provenance: clone(PROTECTED_ROUTING_PROVENANCE), data: { stage: "subagent_classification", role: "routed-worker", provider: "anthropic", degradedClassification: false, classifierAttempts: 1 } },
      {
        type: "firewall.model_routing",
        provenance: clone(PROTECTED_ROUTING_PROVENANCE),
        data: { stage: "subagent_selection", role: "routed-worker", provider: "anthropic", wireModel: routedModel, effort: "low", selectionSource: "router" },
      },
      started,
      configured,
      { type: "subagent.completed", agentId: started.agentId, data: { toolCallId: toolUse.id, durationMs: 1200, totalTokens: 50, totalToolCalls: 0 } },
      routedStarted,
      routedConfigured,
      { type: "subagent.completed", agentId: routedStarted.agentId, data: { toolCallId: routedToolUse.id, durationMs: 1100, totalTokens: 45, totalToolCalls: 0 } },
    ],
    stream: [
      { ...clone(runs.typistInit), agents: [...runs.typistInit.agents, "marker-worker", "routed-worker"] },
      { type: "assistant", parent_tool_use_id: null, message: { id: "msg_parent_1", model: "claude-sonnet-5", content: [toolUse] } },
      { type: "user", parent_tool_use_id: toolUse.id, message: { role: "user", content: [{ type: "text", text: "marker?" }] } },
      { type: "user", message: { role: "user", content: [{ type: "tool_result", tool_use_id: toolUse.id, content: [{ type: "text", text: MARKER }] }] } },
      { type: "assistant", parent_tool_use_id: null, message: { id: "msg_parent_2", model: "claude-sonnet-5", content: [routedToolUse] } },
      { type: "user", parent_tool_use_id: routedToolUse.id, message: { role: "user", content: [{ type: "text", text: "marker?" }] } },
      { type: "user", message: { role: "user", content: [{ type: "tool_result", tool_use_id: routedToolUse.id, content: [{ type: "text", text: ROUTED_MARKER }] }] } },
    ],
    requests: [
      { provider: "anthropic", model: routedModel, path: "/v1/messages", status: 200, purpose: "routing_classification" },
      { provider: "anthropic", model: "claude-sonnet-5", path: "/v1/messages?beta=true", status: 200 },
      { provider: "anthropic", model, path: "/v1/messages?beta=true", status: 200 },
      { provider: "anthropic", model: routedModel, path: "/v1/messages?beta=true", status: 200 },
    ],
    upstreamErrors: null,
    definition: `---\nname: "marker-worker"\ndescription: Returns a fixed marker\nmodel: "${model}"\n---\nReply.\n`,
    routedDefinition: `---\nname: "routed-worker"\ndescription: Returns a fixed routed marker\nmodel: "${routedModel}"\n---\nReply.\n`,
  };
}

async function assertEvidence({ events, stream, requests, upstreamErrors, definition, routedDefinition }) {
  const files = {
    "aw_session.jsonl": events,
    "agent-stdio.log": stream,
    "token-usage.jsonl": requests,
    "upstream-errors.jsonl": upstreamErrors,
  };
  const mockRequire = name => {
    if (name.endsWith("unified_session.cjs")) return { writeUnifiedSession() {} };
    if (name === "node:fs") {
      return {
        existsSync: file => !file.endsWith("upstream-errors.jsonl") || files["upstream-errors.jsonl"] !== null,
        readFileSync: file => {
          if (file.endsWith("marker-worker.md")) return definition;
          if (file.endsWith("routed-worker.md")) return routedDefinition;
          const key = Object.keys(files).find(suffix => file.endsWith(suffix));
          return files[key].map(record => JSON.stringify(record)).join("\n");
        },
      };
    }
    return require(name);
  };
  await new AsyncFunction("require", "process", script)(mockRequire, {
    env: { RUNNER_TEMP: "/tmp", GITHUB_WORKSPACE: "/workspace", SMOKE_EXECUTION: "success" },
  });
}

describe("claude_small_subagent_smoke_runs_resolved_model_first (post-step checks)", () => {
  test("accepts both declared workers invoked in order on their resolved and routed models", async () => {
    await expect(assertEvidence(passingEvidence())).resolves.toBeUndefined();
  });

  test("accepts routed-worker when its resolved model overlaps the main model, returns a dated response id, or main recovered from an upstream 529", async () => {
    const data = passingEvidence();
    const sharedModel = "claude-sonnet-5";
    data.events.find(e => e.type === "model.resolution" && e.data?.role === "routed-worker").data.resolved_model = sharedModel;
    data.events.find(e => e.type === "firewall.model_routing" && e.data?.stage === "subagent_selection").data.wireModel = sharedModel;
    data.events.find(e => e.type === "subagent.configured" && e.agentId === "agent-routed-worker").data.model = sharedModel;
    data.routedDefinition = `---\nname: "routed-worker"\ndescription: Returns a fixed routed marker\nmodel: "${sharedModel}"\n---\nReply.\n`;
    data.requests = [
      { provider: "anthropic", model: "claude-sonnet-5-20260401", path: "/v1/messages?beta=true", status: 200 },
      { provider: "anthropic", model: data.model, path: "/v1/messages?beta=true", status: 200 },
    ];
    data.upstreamErrors = [{ request_id: "req-main-retry", provider: "anthropic", model: sharedModel, status: 529, path: "/v1/messages?beta=true" }];
    await expect(assertEvidence(data)).resolves.toBeUndefined();
  });

  test("rejects the recorded Typist registration failure and general-purpose fallback", async () => {
    // Recorded Typist records: init without the custom agent, a failed named delegation and
    // a built-in general-purpose sub-agent on the main model.
    const data = passingEvidence();
    data.stream[0] = clone(runs.typistInit);
    await expect(assertEvidence(data)).rejects.toThrow("native initialization did not register marker-worker");

    const fallback = passingEvidence();
    fallback.events.splice(1, 0, clone(runs.typistFallbackSubagentStarted));
    await expect(assertEvidence(fallback)).rejects.toThrow("fell back to general-purpose");

    const failed = passingEvidence();
    failed.stream[3].message.content[0] = { ...clone(runs.typistAgentToolResult), tool_use_id: failed.stream[1].message.content[0].id };
    await expect(assertEvidence(failed)).rejects.toThrow("marker-worker delegation failed");
  });

  test("rejects a resolution record without the worker being invoked first", async () => {
    const data = passingEvidence();
    data.stream.splice(1, 0, { type: "assistant", parent_tool_use_id: null, message: { id: "msg_read", content: [{ type: "tool_use", id: "toolu_read", name: "Read", input: { file_path: "README.md" } }] } });
    await expect(assertEvidence(data)).rejects.toThrow("first agent action must invoke marker-worker");

    const missing = passingEvidence();
    missing.events.shift();
    await expect(assertEvidence(missing)).rejects.toThrow("marker-worker has no model.resolution record");
  });

  test("rejects a worker configured, served or staged on another model", async () => {
    const configured = passingEvidence();
    configured.events.find(e => e.type === "subagent.configured" && e.agentId !== "agent-routed-worker").data.model = "claude-sonnet-5";
    await expect(assertEvidence(configured)).rejects.toThrow("was not configured on claude-haiku-5-5");

    // The main agent on the small worker's model makes the proxy evidence ambiguous.
    const ambiguous = passingEvidence();
    ambiguous.stream[1].message.model = ambiguous.model;
    await expect(assertEvidence(ambiguous)).rejects.toThrow("main agent also used claude-haiku-5-5");

    const proxy = passingEvidence();
    proxy.requests = proxy.requests.filter(request => request.model !== proxy.model);
    await expect(assertEvidence(proxy)).rejects.toThrow("the proxy served no 200 request on claude-haiku-5-5");

    // AWF logs failed requests to upstream-errors.jsonl, not token-usage.jsonl (record fields as
    // in gh-aw-firewall's upstream-log.test.js capture of run 38327292581). A failure on the
    // worker's model fails the check even when a retry succeeded.
    const rejected = passingEvidence();
    rejected.upstreamErrors = [{ request_id: "req-1", provider: "anthropic", model: rejected.model, status: 400, path: "/v1/messages?beta=true" }];
    await expect(assertEvidence(rejected)).rejects.toThrow("a request on claude-haiku-5-5 failed");

    // A failure on another model is not either worker's.
    const unrelated = passingEvidence();
    unrelated.upstreamErrors = [{ request_id: "req-2", provider: "anthropic", model: "claude-sonnet-5", status: 529, path: "/v1/messages?beta=true" }];
    await expect(assertEvidence(unrelated)).resolves.toBeUndefined();

    const staged = passingEvidence();
    staged.definition = "---\ndescription: Returns a fixed marker\nmodel: small\n---\nReply.\n";
    await expect(assertEvidence(staged)).rejects.toThrow("definition has no native name");
  });

  test("rejects missing, spoofed, fallback, or main-routed firewall evidence for routed-worker", async () => {
    const fallbackResolution = passingEvidence();
    fallbackResolution.events.find(e => e.type === "model.resolution" && e.data?.role === "routed-worker").data.selection_source = "tier_fallback";
    await expect(assertEvidence(fallbackResolution)).rejects.toThrow("routed-worker model.resolution selection_source is tier_fallback, expected router");

    const classifierOnly = passingEvidence();
    classifierOnly.requests = classifierOnly.requests.filter(request => !(request.model === classifierOnly.routedModel && request.purpose !== "routing_classification"));
    await expect(assertEvidence(classifierOnly)).rejects.toThrow(`routed-worker: the proxy served no 200 request on ${classifierOnly.routedModel}`);

    const missingClassification = passingEvidence();
    missingClassification.events = missingClassification.events.filter(e => e.data?.stage !== "subagent_classification");
    await expect(assertEvidence(missingClassification)).rejects.toThrow("routed-worker has no protected firewall subagent_classification record");

    const degradedClassification = passingEvidence();
    Object.assign(degradedClassification.events.find(e => e.data?.stage === "subagent_classification").data, { degradedClassification: true, classifierAttempts: 0, degradedReason: "router_unavailable" });
    await expect(assertEvidence(degradedClassification)).rejects.toThrow("routed-worker startup classification degraded");

    const unprotectedSelection = passingEvidence();
    unprotectedSelection.events.find(e => e.data?.stage === "subagent_selection").provenance.path = "sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl";
    await expect(assertEvidence(unprotectedSelection)).rejects.toThrow("routed-worker has no protected firewall subagent_selection record");

    const fallbackSelection = passingEvidence();
    fallbackSelection.events.find(e => e.data?.stage === "subagent_selection").data.selectionSource = "tier_fallback";
    await expect(assertEvidence(fallbackSelection)).rejects.toThrow("routed-worker subagent_selection source mismatch");

    const mismatchedWireModel = passingEvidence();
    mismatchedWireModel.events.find(e => e.data?.stage === "subagent_selection").data.wireModel = "claude-opus-5";
    await expect(assertEvidence(mismatchedWireModel)).rejects.toThrow("routed-worker subagent_selection wireModel mismatch");

    const unexpectedMainSelection = passingEvidence();
    unexpectedMainSelection.events.push({
      type: "firewall.model_routing",
      provenance: clone(PROTECTED_ROUTING_PROVENANCE),
      data: { stage: "selection", provider: "anthropic", wireModel: "claude-sonnet-5", selectionSource: "router" },
    });
    await expect(assertEvidence(unexpectedMainSelection)).rejects.toThrow("unexpected main-agent routing selection in sub-agent-only smoke");
  });
});

describe("smoke-claude-sub-agents is read-only and sub-agent-only routed", () => {
  const lock = fs.readFileSync(new URL("../../../.github/workflows/smoke-claude-sub-agents.lock.yml", import.meta.url), "utf8");

  test("the compiled lock grants no issues: write and exposes no issue-creating safe output", () => {
    expect(lock).not.toMatch(/^\s*issues:\s*write\s*$/m);
    expect(lock).not.toMatch(/create_issue|create_report_incomplete_issue/);
    expect(lock).toContain('GH_AW_FAILURE_REPORT_AS_ISSUE: "false"');
  });

  test("the agent finishes through a non-publishing noop", async () => {
    const { manifest } = await readLockFileHeaders(Readable.from([lock]));
    expect(manifest.mcp_servers.find(server => server.name === "safeoutputs").tools).toContain("noop");
    expect(lock).toContain('GH_AW_NOOP_REPORT_AS_ISSUE: "false"');
    expect(workflow).toContain("Finish by calling the `noop` safe output once");
  });

  test("the compiled lock enables sub-agent-only router config and keeps workflow_dispatch only", async () => {
    const onBlock = lock.match(/^on:\r?\n([\s\S]*?)\r?\n\r?\n/m);
    expect(onBlock?.[1]).toMatch(/^  workflow_dispatch:/m);
    expect(onBlock?.[1]).not.toMatch(/^  (pull_request|schedule|push):/m);
    expect(lock).toMatch(/^\s*GH_AW_ROUTING_SUBAGENTS_FILE: "?\$\{\{ runner\.temp \}\}\/awf-routing-subagents\.json"?\s*$/m);
    expect(lock).toContain('GH_AW_ROUTING_SUBAGENTS_PROVIDER: "anthropic"');
    const modelConfig = JSON.parse(JSON.parse(lock.match(/^\s+GH_AW_INFO_MODEL_CONFIG: (".+")$/m)[1]));
    expect(modelConfig.routing).toEqual({ enabled: false });
    const { manifest } = await readLockFileHeaders(Readable.from([lock]));
    expect(manifest.containers.some(container => container.image.startsWith("ghcr.io/github/gh-aw-firewall/router:"))).toBe(true);
  });
});
