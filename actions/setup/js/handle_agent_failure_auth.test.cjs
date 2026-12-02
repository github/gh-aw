import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import path from "node:path";
import { randomUUID } from "node:crypto";
import { createRequire } from "node:module";
import { syncRuntimePromptTemplates } from "./test_prompt_templates.js";

const require = createRequire(import.meta.url);
const { collectUnifiedSession } = require("./unified_session.cjs");
const { collectAgentExecution } = require("./agent_execution.cjs");
const { buildEmptyOutputOutcome } = require("./empty_output_outcome.cjs");
const { main, buildCopilotAuthenticationErrorContext, buildFailureIssueTitle, buildFailureMatchCategories, readCopilotAuthenticationFailure } = require("./handle_agent_failure.cjs");
const { renderReport } = require("./report_ast.cjs");
const { serializeSessionArtifact } = require("./session_artifact.cjs");
const { validateSession } = require("./scripts/validate_session.cjs");

const reflect401 = "[copilot-harness] awf-reflect: models fetch returned 401 for http://api-proxy:10002/models";
const runUrl = "https://github.com/owner/repo/actions/runs/123";

describe("Copilot inference credential diagnosis", () => {
  let root;
  const write = (file, value) => {
    const target = path.join(root, file);
    fs.mkdirSync(path.dirname(target), { recursive: true });
    fs.writeFileSync(target, typeof value === "string" ? value : JSON.stringify(value));
  };
  const upstream = overrides => ({
    event: "UPSTREAM_ERROR_RESPONSE",
    provider: "copilot",
    method: "GET",
    upstream_host: "api.githubcopilot.com",
    endpoint: "/models",
    status: 401,
    request_id: "req-auth",
    response_body: "PRIVATE_RESPONSE",
    response_headers: { authorization: "PRIVATE_HEADER" },
    ...overrides,
  });
  const collect = () => collectUnifiedSession({ rootDir: root, engine: "copilot", warn: () => {} });
  const execution = session => session.events.find(event => event.type === "agent.execution")?.data;

  beforeEach(() => {
    root = path.resolve(`.gh-aw-auth-diagnostics-${randomUUID()}`);
    fs.mkdirSync(root);
    vi.stubEnv("GH_AW_AGENT_OUTPUT", path.join(root, "agent_output.json"));
    vi.stubEnv("GH_AW_UNIFIED_SESSION", "");
    vi.stubEnv("GH_AW_ENGINE_ID", "copilot");
    vi.stubEnv("RUNNER_TEMP", root);
    vi.stubEnv("GITHUB_RUN_ID", "123");
    vi.stubEnv("GITHUB_RUN_ATTEMPT", "1");
    global.core = { info: vi.fn(), debug: vi.fn(), warning: vi.fn() };
    write("agent_execution_exit_code.txt", "1");
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
    delete global.core;
    delete global.github;
    delete global.context;
    fs.rmSync(root, { recursive: true, force: true });
  });

  it("classifies the downstream pre-harness /models HTTP 401 signature through sanitized session and outcome paths", () => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n${JSON.stringify(upstream({ request_id: "req-auth-2" }))}\n`);
    write("agent-stdio.log", `${reflect401}\n${reflect401}\n[copilot-harness] model resolution: engine=copilot role=main configured=auto failed cause=catalog_unavailable: model-catalog retrieval prevented alias resolution for auto\n`);
    write("agent/model-resolution.json", [{ engine: "copilot", role: "main", configured_model: "auto", resolved_model: null, provider: null, status: "failed", cause: "catalog_unavailable" }]);
    write("agent_execution.json", { version: 1, component: "agent", state: "started", run_id: "123", run_attempt: 1 });
    const session = collect();
    expect(execution(session)).toMatchObject({
      categories: expect.arrayContaining(["authentication_failed", "copilot_authentication_failed", "copilot_models_authentication_failed"]),
      errorCodes: [401],
    });
    const serialized = serializeSessionArtifact(session.events, session.maskedValues);
    expect(serialized).not.toContain("PRIVATE_RESPONSE");
    expect(serialized).not.toContain("PRIVATE_HEADER");
    expect(validateSession(serialized)).toBe(session.events.length);
    write("usage/aw_session.jsonl", serialized);
    expect(readCopilotAuthenticationFailure()).toEqual({ modelCatalog: true });
    const outcome = buildEmptyOutputOutcome([], root, session);
    expect(outcome).toMatchObject({ failureCause: "request_rejection", engineErrorType: "authentication_failed", driverExitCode: 1 });
    expect(outcome.details).not.toContain("Last engine error type: unknown");
    expect(outcome.details).not.toContain("Failure classification: driver_crash");
    expect(buildFailureIssueTitle({ workflowName: "Example", copilotAuthenticationFailed: true, terminalOutputFailureCause: "request_rejection" })).toBe("[aw] Example: Copilot authentication failed (HTTP 401)");
    expect(buildFailureMatchCategories({ copilotAuthenticationFailed: true })).toContain("authentication_failed");
  });

  it("uses upstream-only provider evidence and records a fixed error type without raw payloads", () => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n`);
    const session = collect();
    expect(execution(session).categories).toContain("copilot_models_authentication_failed");
    expect(buildEmptyOutputOutcome([], root, session)).toMatchObject({ failureCause: "request_rejection", engineErrorType: "authentication_failed" });
  });

  it.each(["host.docker.internal", "localhost", "127.0.0.1", "10.0.0.1", "192.168.1.1", "172.17.0.1"])("recognizes the Copilot proxy catalogue on host bridge %s", host => {
    const execution = collectAgentExecution({ content: reflect401.replace("api-proxy", host) });
    expect(execution.data.categories).toContain("copilot_models_authentication_failed");
  });

  it.each(["10000", "10001", "10003"])("does not attribute local proxy port %s to Copilot", port => {
    const execution = collectAgentExecution({ content: reflect401.replace(":10002", `:${port}`) });
    expect(execution?.data.categories || []).not.toContain("copilot_authentication_failed");
  });

  it("does not treat model resolution or assistant activity as catalogue recovery", () => {
    const execution = collectAgentExecution({
      content: reflect401,
      events: [
        { type: "model.resolution", data: { engine: "copilot", role: "main", status: "resolved" } },
        { type: "assistant.message", data: { content: "Work started" } },
      ],
    });
    expect(execution.data.categories).toContain("copilot_models_authentication_failed");
  });

  it("does not suppress a catalogue rejection after an earlier successful catalogue fetch", () => {
    const execution = collectAgentExecution({
      content: `${reflect401}\n[copilot-harness] awf-reflect: fetched 5 model(s) from http://api-proxy:10002/models\n${reflect401}`,
    });
    expect(execution.data.categories).toContain("copilot_models_authentication_failed");
  });

  it("publishes the specific authentication issue instead of the prior driver-crash classification", async () => {
    syncRuntimePromptTemplates(import.meta.url);
    write("agent-stdio.log", `${reflect401}\n`);
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n`);
    write("agent_output.json", {
      items: [{ type: "report_incomplete", reason: "engine_driver_failure", failureCause: "driver_crash" }],
      collectorEmptyOutputCause: "engine_driver_failure",
      collectorFailureCause: "driver_crash",
    });
    vi.stubEnv("GH_AW_WORKFLOW_NAME", "Example");
    vi.stubEnv("GH_AW_WORKFLOW_ID", "example");
    vi.stubEnv("GH_AW_RUN_URL", runUrl);
    vi.stubEnv("GH_AW_AGENT_CONCLUSION", "failure");
    vi.stubEnv("GITHUB_WORKSPACE", root);
    vi.stubEnv("GITHUB_HEAD_REF", "feature/auth");
    global.context = { repo: { owner: "owner", repo: "repo" }, runId: 123, payload: { workflow_run: { head_branch: "triggered/feature" } } };
    global.core = { ...global.core, error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue(undefined) } };
    const create = vi.fn().mockResolvedValue({ data: { number: 42, html_url: "https://github.com/owner/repo/issues/42" } });
    global.github = {
      rest: {
        search: { issuesAndPullRequests: vi.fn().mockResolvedValue({ data: { total_count: 0, items: [] } }) },
        issues: { create, listForRepo: vi.fn().mockResolvedValue({ data: [] }) },
        actions: { listJobsForWorkflowRun: vi.fn() },
      },
      paginate: vi.fn().mockResolvedValue([{ id: 456, name: "agent", conclusion: "failure", steps: [{ name: "Execute Copilot CLI", number: 7, conclusion: "failure" }] }]),
    };
    // The production telemetry destination is outside this isolated fixture.
    const originalWrite = fs.writeFileSync;
    vi.spyOn(fs, "writeFileSync").mockImplementation((file, ...args) => {
      if (String(file).endsWith("/failure_categories.json")) return;
      return originalWrite(file, ...args);
    });
    await main();
    expect(create).toHaveBeenCalledOnce();
    const issue = create.mock.calls[0][0];
    expect(issue.title).toBe("[aw] Example: Copilot authentication failed (HTTP 401)");
    expect(issue.body).toContain("branch: triggered/feature");
    expect(issue.body).toContain("before agent execution");
    expect(issue.body).toContain(`${runUrl}/job/456#step:7:1`);
    expect(issue.body).toContain("authentication_failed");
    expect(issue.body).not.toContain("PRIVATE_RESPONSE");
    expect(issue.body).not.toContain("PRIVATE_HEADER");
  });

  it("does not turn a recovered 401 into the cause of a subsequent genuine driver crash", () => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n`);
    write("agent-stdio.log", `${reflect401}\n[copilot-harness] awf-reflect: fetched 5 model(s) from http://api-proxy:10002/models\nTypeError: driver crashed\n`);
    write("agent/model-resolution.json", [{ engine: "copilot", role: "main", configured_model: "auto", resolved_model: "gpt-5", provider: "copilot", status: "resolved", cause: null }]);
    write("agent-session.jsonl", `${JSON.stringify({ type: "assistant.message", data: { content: "Work started" } })}\n`);
    const session = collect();
    expect(execution(session).categories).not.toContain("copilot_authentication_failed");
    expect(execution(session).categories).not.toContain("copilot_models_authentication_failed");
    expect(readCopilotAuthenticationFailure()).toBeUndefined();
    const outcome = buildEmptyOutputOutcome([], root, session);
    expect(outcome.failureCause).toBe("driver_crash");
    expect(buildFailureIssueTitle({ workflowName: "Example", terminalOutputFailureCause: outcome.failureCause })).toBe("[aw] Example: engine driver crashed");
  });

  it.each([false, true])("does not retain recovered catalogue rejection as the cause of a terminal 503 (agent work=%s)", agentWork => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n`);
    write("agent-stdio.log", `${reflect401}\n[copilot-harness] awf-reflect: fetched 5 model(s) from http://api-proxy:10002/models\nCAPIError: 503 Service Unavailable\n`);
    write("agent/model-resolution.json", [{ engine: "copilot", role: "main", configured_model: "auto", resolved_model: "gpt-5", provider: "copilot", status: "resolved", cause: null }]);
    if (agentWork) write("agent-session.jsonl", `${JSON.stringify({ type: "assistant.message", data: { content: "Work started" } })}\n`);
    const session = collect();
    expect(execution(session).categories).toContain("capi_server_error");
    expect(execution(session).categories).not.toContain("authentication_failed");
    expect(execution(session).errorCodes).not.toContain(401);
    expect(session.events.some(event => event.type === "firewall.upstream_error" && event.data.httpStatus === 401)).toBe(true);
    expect(readCopilotAuthenticationFailure()).toBeUndefined();
    expect(buildEmptyOutputOutcome([], root, session).failureCause).toBe("engine_outage");
  });

  it.each([false, true])("preserves terminal native authentication errors after catalogue recovery and agent work (structured=%s)", structured => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n`);
    write("agent-stdio.log", `${reflect401}\n[copilot-harness] awf-reflect: fetched 5 model(s) from http://api-proxy:10002/models\n${structured ? "" : "Error: Authentication failed. API Error: 401 Unauthorized\n"}`);
    write(
      "agent-session.jsonl",
      [{ type: "assistant.message", data: { content: "Work started" } }, ...(structured ? [{ type: "session.error", data: { message: "Authentication failed. API Error: 401 Unauthorized", error: "authentication_failed" } }] : [])]
        .map(JSON.stringify)
        .join("\n") + "\n"
    );
    const session = collect();
    expect(execution(session).categories).toContain("authentication_failed");
    expect(execution(session).errorCodes).toContain(401);
    expect(execution(session).categories).not.toContain("copilot_models_authentication_failed");
    expect(buildEmptyOutputOutcome([], root, session).failureCause).toBe("request_rejection");
  });

  it("preserves a terminal inference 401 after catalogue recovery", () => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n${JSON.stringify(upstream({ request_id: "req-inference", method: "POST", endpoint: "/chat/completions" }))}\n`);
    write("agent-stdio.log", `${reflect401}\n[copilot-harness] awf-reflect: fetched 5 model(s) from http://api-proxy:10002/models\n`);
    const session = collect();
    expect(execution(session).categories).toContain("copilot_authentication_failed");
    expect(execution(session).categories).not.toContain("copilot_models_authentication_failed");
    expect(readCopilotAuthenticationFailure()).toEqual({ modelCatalog: false });
  });

  it("does not classify a recovered inference 401 as terminal after a later successful request", () => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream({ method: "POST", endpoint: "/chat/completions", timestamp: "2026-01-01T00:00:00.000Z" }))}\n`);
    write("agent/awf-routing-outcome.json", `${JSON.stringify({ timestamp: "2026-01-01T00:00:01.000Z", provider: "copilot", method: "POST", pathname: "/chat/completions", outcome: "completed", status: 200 })}\n`);
    write("agent-stdio.log", "Error: Authentication failed. API Error: 401 Unauthorized\nCAPIError: 503 Service Unavailable\n");
    const session = collect();
    expect(execution(session).categories).not.toContain("copilot_authentication_failed");
    expect(execution(session).errorCodes).not.toContain(401);
    expect(buildEmptyOutputOutcome([], root, session).failureCause).toBe("engine_outage");
  });

  it.each([
    ["SIGSEGV", 139, "[copilot-harness] done: exitCode=139"],
    ["explicit exception", 1, "TypeError: private-fatal-diagnostic"],
    ["unhandled driver exception", 1, "[copilot-sdk-driver] unhandled error: private-fatal-diagnostic"],
  ])("preserves %s after catalogue rejection even before any agent conversation", (_name, exitCode, fatal) => {
    write("agent-stdio.log", `${reflect401}\n${fatal}\n`);
    write("agent_execution_exit_code.txt", String(exitCode));
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream())}\n`);
    const session = collect();
    expect(execution(session).categories).not.toContain("copilot_authentication_failed");
    expect(readCopilotAuthenticationFailure()).toBeUndefined();
    const outcome = buildEmptyOutputOutcome([], root, session);
    expect(outcome.failureCause).toBe("driver_crash");
    expect(buildFailureIssueTitle({ workflowName: "Example", copilotAuthenticationFailed: true, terminalOutputFailureCause: outcome.failureCause })).toBe("[aw] Example: engine driver crashed");
  });

  it.each([
    ["permission rejection", { status: 403 }],
    ["catalogue server unavailable", { status: 503 }],
    ["unrelated provider", { provider: "unrelated" }],
    ["malformed status", { status: "401" }],
    ["malformed provider", { provider: { name: "copilot" } }],
  ])("does not label %s as Copilot authentication failure", (_name, overrides) => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", `${JSON.stringify(upstream(overrides))}\n`);
    expect(execution(collect()).categories).not.toContain("copilot_authentication_failed");
    expect(readCopilotAuthenticationFailure()).toBeUndefined();
  });

  it.each([
    "[copilot-harness] awf-reflect: models fetch returned 401 for https://unrelated.example/models",
    "[copilot-harness] awf-reflect: models fetch returned 401 for https://api.githubcopilot.com.attacker.example/models",
    "[copilot-harness] awf-reflect: models fetch returned 403 for http://api-proxy:10002/models",
    "[copilot-harness] awf-reflect: models fetch returned 503 for http://api-proxy:10002/models",
    `assistant:\n${reflect401}`,
    `\`\`\`text\n${reflect401}\n\`\`\``,
    `{"type":"assistant.message","data":{"content":${JSON.stringify(reflect401)}}}`,
  ])("does not elevate unrelated, non-401 or quoted diagnostics: %s", content => {
    const events = content.startsWith("{") ? [JSON.parse(content)] : content.startsWith("assistant:") ? [{ type: "assistant.message", data: { content: reflect401 } }] : [];
    expect(collectAgentExecution({ content, events })?.data.categories || []).not.toContain("copilot_authentication_failed");
  });

  it("ignores malformed JSONL and explicit malformed unified sessions", () => {
    write("sandbox/firewall/logs/api-proxy-logs/upstream-errors.jsonl", '{"provider":"copilot","status":401\n');
    expect(execution(collect()).categories).not.toContain("copilot_authentication_failed");
    vi.stubEnv("GH_AW_UNIFIED_SESSION", path.join(root, "malformed.jsonl"));
    write("malformed.jsonl", '{"type":"agent.execution",\n');
    expect(readCopilotAuthenticationFailure()).toBeUndefined();
  });

  it("renders a safe, actionable typed diagnosis with failed-step and artifact links", () => {
    const step = `${runUrl}/job/456#step:7:1`;
    const children = buildCopilotAuthenticationErrorContext({ modelCatalog: true }, runUrl, step);
    expect(children.every(block => block.type === "paragraph" || block.type === "heading")).toBe(true);
    const { body } = renderReport({ type: "report", title: "Authentication", children, agentTainted: false });
    expect(body).toContain("before agent execution");
    expect(body).toContain("COPILOT_GITHUB_TOKEN");
    expect(body).toContain("custom credential override");
    expect(body).toContain("does not prove expiry");
    expect(body).toContain("Replace or reauthorize");
    expect(body).toContain("retrying unchanged will not fix");
    expect(body).toContain(`[Failed step](${step})`);
    expect(body).toContain(`](${runUrl}#artifacts)`);
    expect(body).not.toContain("PRIVATE_");
    const runtime = renderReport({ type: "report", title: "Authentication", children: buildCopilotAuthenticationErrorContext({ modelCatalog: false }, runUrl), agentTainted: false }).body;
    expect(runtime).not.toContain("before agent execution");
  });
});
