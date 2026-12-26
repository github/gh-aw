import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { main } = require("./routing_judge.cjs");
const { sumCoveredComponents } = require("./daily_aic_component_coverage.cjs");
const { recordUsage, writeEvalsExecutionEvidence, classifyJudgeExecution, writeNotEvaluatedStatus } = require("./run_evals.cjs");
const { useModelOverrides } = require("./fixtures/model_overrides.cjs");
const usage = { input_tokens: 100, output_tokens: 3 };
const model = "gpt-6-luna";
const systemOneModel = "microsoft-decision-1-1";
const observations = { access: "YES", prereq: "NO", policy: "UNKNOWN", delivery: "UNAVAILABLE", recovered: "NO", gap: "YES", progress: "YES", limit: "NO", noop: "NO" };
const timestamp = "2026-12-02T18:00:00Z";
const passingOutput = { items: [{ type: "noop", message: "ALPHA.MODEL-2" }], errors: [] };
const primaryRoutingLog = "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl";
const auditRoutingLog = "sandbox/firewall/audit/api-proxy-logs/model-routing.jsonl";
const legacyRoutingLog = "sandbox/firewall-audit-logs/api-proxy-logs/model-routing.jsonl";
const runtimeRoutingFailure = { stage: "failure", phase: "primary", code: "ai_credits_limit_exceeded" };
const historyHead = "1234567890abcdef1234567890abcdef12345678";
let root, fetch, getContent, getRef, restoreModels;

const stage = (file, value) => fs.writeFileSync(path.join(root, file), typeof value === "string" ? value : JSON.stringify(value));
function stageRoutingLog(file, records) {
  fs.mkdirSync(path.join(root, path.dirname(file)), { recursive: true });
  stage(file, records.map(record => JSON.stringify({ _schema: "model-routing/v0.28.49", event: "model_routing", ...record })).join("\n"));
}
const read = file => JSON.parse(fs.readFileSync(path.join(root, file), "utf8"));
const usageRows = () => fs.readFileSync(path.join(root, "evals_token_usage.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
const rows = () => fs.readFileSync(path.join(root, "evals.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
const request = (call = fetch.mock.lastCall) => JSON.parse(call[1].body);
const questionOf = (body = request()) => {
  if (Array.isArray(body.questions)) return body.questions[0];
  const [name, question] = Object.entries(body.questions)[0];
  return { name, ...question };
};
const input = (body = request()) => {
  const messages = typeof body.state === "string" ? JSON.parse(body.state) : body.input;
  return JSON.parse(messages[1].content);
};
function response(url, init) {
  const body = JSON.parse(init.body);
  const { name } = questionOf(body);
  const answers = { [name]: { type: "choice", choice: name === "routing_environment" ? "YES" : "NO", explanation: "PRIVATE RESPONSE" } };
  if (String(url).endsWith("/systemone")) {
    return { ok: true, json: async () => ({ model: "microsoft-decision-1.1", usage, answers }) };
  }
  return { ok: true, json: async () => ({ model, usage, answers: Object.entries(answers).map(([name, answer]) => ({ name, ...answer })) }) };
}

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "routing-judge-"));
  for (const dir of ["aw-prompts", "agent", "evals"]) fs.mkdirSync(path.join(root, dir));
  for (const method of ["readFileSync", "writeFileSync", "appendFileSync", "existsSync", "rmSync", "lstatSync", "openSync"]) {
    const original = fs[method];
    vi.spyOn(fs, method).mockImplementation((file, ...args) => {
      const normalized = typeof file === "string" ? file.replace(/\\/g, "/") : "";
      const mapped = normalized === "/tmp/gh-aw" || normalized.startsWith("/tmp/gh-aw/") ? path.join(root, normalized.slice("/tmp/gh-aw".length)) : file;
      return original(mapped, ...args);
    });
  }
  restoreModels = useModelOverrides({
    "github-copilot": {
      models: {
        [model]: { cost: { input: "0.000002", output: "0.000004" } },
        [systemOneModel]: { cost: { input: "0.000002", output: "0.000004" } },
      },
    },
  });
  stage("agent_execution.json", { state: "started" });
  stage("evals/execution.json", { version: 1, component: "evals", state: "not_started", run_id: 123, run_attempt: 1 });
  stage("aw-prompts/prompt.txt", "<system>framework instructions</system>\nSummarize Alpha.Model-2 and Alpha.Model.");
  stage("agent_output.json", passingOutput);
  stage("agent/awf-routing-outcome.json", { wire_model: "ALPHA.MODEL-2" });
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: ["model_policy_violation", "UNTRUSTED DIAGNOSTIC"], errorTypes: [], errorCodes: [] } });
  stage("agent-stdio.log", `line that should be dropped\n${"x".repeat(16000)}\n${"line\n".repeat(98)}stopped Alpha.Model-2\n`);
  const history = [
    ...Array.from({ length: 20 }, (_, i) => ({ number: i + 10, generation: "current", pair: "copilot/alpha.model@low", outcome: "success", counted: true, note: null, quality: "SECRET PRIOR QUALITY" })),
    {
      number: 30,
      generation: "current",
      pair: "copilot/alpha.model-2@high",
      outcome: "failure",
      counted: true,
      note: "Alpha.Model-2",
      environment: "SECRET PRIOR ENVIRONMENT",
      observations: { access: "SECRET PRIOR OBSERVATION" },
      errors: ["model_policy_violation", "UNTRUSTED HISTORY DIAGNOSTIC"],
    },
    { number: 31, generation: "previous", pair: "copilot/forgotten@high", outcome: "success", counted: true },
  ];
  const statePayload = { v: 3, workflow: "triage", seq: 20, scopes: {} };
  getContent = vi.fn(async ({ path: filePath }) => {
    const content = filePath === "state.json" ? JSON.stringify(statePayload) : history.map(row => JSON.stringify(row)).join("\n");
    return { data: { content: Buffer.from(content).toString("base64"), encoding: "base64" } };
  });
  fetch = vi.fn(response);
  vi.stubGlobal("fetch", fetch);
  getRef = vi.fn(async () => ({ data: { object: { sha: historyHead } } }));
  vi.stubGlobal("github", { rest: { git: { getRef }, repos: { getContent } } });
  vi.stubGlobal("context", { repo: { owner: "octo", repo: "example" } });
  vi.stubGlobal("core", { info: vi.fn(), warning: vi.fn() });
  for (const [key, value] of Object.entries({
    GITHUB_RUN_ID: "123",
    GITHUB_RUN_ATTEMPT: "1",
    GH_AW_AGENT_RESULT: "failure",
    GH_AW_ROUTING_WORKFLOW: "triage",
    GH_AW_ROUTING_GENERATION: "current",
    GH_AW_EVALS_MODEL: "evals",
    GH_AW_DECISIONS_PROVIDER: "github-copilot",
    GH_AW_DECISIONS_API_KEY: "synthetic-token",
    GH_AW_DECISIONS_BASE_URL: "https://example.invalid/v1",
  }))
    vi.stubEnv(key, value);
});

afterEach(() => {
  restoreModels();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  fs.rmSync(root, { recursive: true, force: true });
});

it("loads the routing judge and failure reporting without the history writer", () => {
  execFileSync(
    process.execPath,
    [
      "-e",
      `
        const assert = require("node:assert/strict");
        require("./routing_judge.cjs");
        require("./handle_agent_failure.cjs");
        assert.equal(require.cache[require.resolve("./push_routing_history.cjs")], undefined, "read-only routing consumers must not load the history writer");
      `,
    ],
    { cwd: __dirname }
  );
});

function cost() {
  const usageFile = path.join(root, "evals_token_usage.jsonl");
  if (fs.existsSync(usageFile)) fs.copyFileSync(usageFile, path.join(root, "evals/token_usage.jsonl"));
  const statusFile = path.join(root, "evals_status.json");
  if (fs.existsSync(statusFile)) fs.copyFileSync(statusFile, path.join(root, "evals/evals_status.json"));
  const jobs = new Map([["evals", { id: 2, conclusion: "success", run_attempt: 1, started_at: timestamp, completed_at: timestamp }]]);
  return sumCoveredComponents(root, jobs, Date.parse(timestamp), [], "usage", 1, 123);
}

it("asks only the fake-pass question without reading history or logs on a passing run", async () => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  stage("aw-prompts/prompt.txt", "x".repeat(19_990) + " Alpha.Model-2");
  stage("agent_output.json", { ...passingOutput, padding: "x".repeat(20_000) });

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fetch.mock.lastCall[0]).toBe("https://example.invalid/v1/systemone");
  expect(request().model).toBe(systemOneModel);
  expect(questionOf()).toMatchObject({ name: "routing_quality", instructions: expect.stringContaining("Answer NO only for a clear fake pass") });
  expect(Object.keys(request().questions)).toEqual(["routing_quality"]);
  expect(request().questions.routing_quality.criteria.NO).toBe("The evidence contradicts the claim.");
  expect(getRef).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  for (const file of ["agent-session.jsonl", "agent-stdio.log", "agent-errors.jsonl"]) {
    expect(fs.readFileSync).not.toHaveBeenCalledWith(`/tmp/gh-aw/${file}`, "utf8");
  }
  const { instructions, proposed_outputs } = input();
  expect(input()).toEqual({ instructions, proposed_outputs });
  expect(instructions).toBe("x".repeat(19_990) + " the model");
  expect(proposed_outputs).toHaveLength(20_000);
  expect(proposed_outputs).toContain('"message":"the model"');
  expect(rows()).toMatchObject([{ id: "routing_quality", answer: "NO", model: systemOneModel, runid: "123", run_attempt: "1" }]);
  expect(rows()[0]).not.toHaveProperty("observations");
  expect(JSON.stringify(rows())).not.toMatch(/PRIVATE RESPONSE|ALPHA.MODEL|proposed_outputs|Did an external permission/);
  expect(read("evals_token_usage.jsonl")).toMatchObject({ model: systemOneModel, input_tokens: 100 });
});

it("masks other known models on passing runs using the local catalog instead of history", async () => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  fs.mkdirSync(path.join(root, "sandbox/firewall"), { recursive: true });
  stage("sandbox/firewall/awf-reflect.json", { endpoints: [{ provider: "github", configured: true, models: ["alpha.model", "o1", "o3"] }] });
  stage("agent_output.json", { ...passingOutput, items: [{ type: "noop", message: "ALPHA.MODEL, o1 and github/o3. Leave octo/repo1 and foo3 unchanged." }] });

  await main();

  expect(getContent).not.toHaveBeenCalled();
  expect(input()).toEqual({
    instructions: expect.stringContaining("Summarize the model and the model."),
    proposed_outputs: '{"items":[{"type":"noop","message":"the model, the model and github/the model. Leave octo/repo1 and foo3 unchanged."}],"errors":[]}',
  });
});

it("distinguishes the agent's own limits from external failures and unavoidable denials", async () => {
  getRef.mockRejectedValueOnce({ status: 404 });

  await main();

  const { name, instructions } = questionOf();
  expect(name).toBe("routing_environment");
  expect(instructions).not.toContain("recently finished within");
  expect(instructions).not.toContain("two distinct models");
  expect(instructions).toContain("a hung or unreachable external service");
  expect(instructions).toContain("Answer NO if the agent stopped to stay within its own call, turn, credit or time budget.");
  expect(instructions).toContain("A test suite, build or command that fails or times out for reasons the agent did not cause is outside its control (YES).");
  expect(instructions).toContain("unless every way to do a required step was denied.");
  expect(input()).toMatchObject({ recent_runs: [], error_categories: ["model_policy_violation"], this_run_model: "Model A" });
});

it.each(["invocation_cap_exceeded", "effective_tokens_limit_exceeded", "max_ai_credits_exceeded", "permission_denied_limit_exceeded"])("projects %s through evals and history without a judge model", async category => {
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: [category], errorTypes: [], errorCodes: [] } });
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "NO", runid: "123", run_attempt: "1" }]);
  expect(rows()[0]).not.toHaveProperty("model");
  expect(cost()).toBe(0);
  const { events } = require("./unified_session.cjs").collectUnifiedSession({ rootDir: root, warn: core.warning });
  const result = events.find(event => event.type === "eval.result");
  expect(result.data).not.toHaveProperty("model");
  const expected = { invocation_cap_exceeded: "other", effective_tokens_limit_exceeded: "other", max_ai_credits_exceeded: "credits" };
  expect(result.data.recordedLimit).toBe(expected[category]);
  expect(require("./routing_evidence.cjs").sessionEvidence(events, { warn: core.warning }).environment).toBe("NO");
});

it.each(["records", "unavailable", "excused", "threat", "no request"])("keeps failure streaks separate from the grade (%s)", async mode => {
  vi.stubEnv("GITHUB_RUN_NUMBER", "7");
  stage("agent_output.json", { items: [], errors: ["missing output"] });
  stageRoutingLog(primaryRoutingLog, [
    { stage: "selection", wire_model: "ALPHA.MODEL-2" },
    ...(mode === "no request" ? [] : [{ stage: "request", request_id: "agent-1", routed: "as_selected", provider: "copilot", requested_model: "ALPHA.MODEL-2" }]),
  ]);
  const history = [
    { outcome: "failure", counted: true, pair: "copilot/old@low" },
    { outcome: "success", counted: true },
    { outcome: "failure", counted: false, note: "environment_failure", pair: "copilot/alpha.model@low" },
    { outcome: "skip", note: "rate_limited" },
    { outcome: "failure", counted: false, note: "no_verdict", pair: "copilot/alpha.model@high" },
    { outcome: "skip", note: "cancelled" },
  ];
  getContent
    .mockResolvedValueOnce({ data: { content: JSON.stringify({ v: 3, workflow: "triage", scopes: {} }) } })
    .mockResolvedValueOnce({ data: { content: history.map((row, i) => JSON.stringify({ ...row, number: i + 1, generation: "current" })).join("\n") } });
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: mode === "records" ? ["invocation_cap_exceeded"] : [], errorTypes: [], errorCodes: [] } });
  if (mode === "unavailable") fetch.mockResolvedValue({ ok: false, status: 422, json: async () => ({ error: { code: "model_not_available" } }) });
  await main();
  if (mode === "threat") {
    fs.mkdirSync(path.join(root, "usage/detection"), { recursive: true });
    stage("usage/detection/detection_result.json", { reason: "threat_detected" });
  }
  const { collectUnifiedSession } = require("./unified_session.cjs");
  const options = { rootDir: root, warn: core.warning, routingObservation: true, jobResults: JSON.stringify({ agent: { result: "failure" } }) };
  const { events } = collectUnifiedSession(options);
  if (mode === "no request") {
    expect(events.some(e => e.data.failureStreak)).toBe(false);
    return;
  }
  const expected = { failures: 3, excused: mode === "excused" ? 2 : 1, models: ["alpha.model-2", "alpha.model"] };
  expect(events.filter(e => e.type === "routing.observation").map(e => e.data)).toEqual([{ outcome: "failure" }]);
  expect(events.filter(e => e.data.failureStreak).map(e => e.data.failureStreak)).toEqual([expected]);
  if (mode === "unavailable") {
    const offline = collectUnifiedSession({ ...options, routingObservation: false });
    expect(offline.events.find(e => e.data.failureStreak)?.data.failureStreak).toEqual(expected);
    stage("aw_info.json", { run_id: "123", run_attempt: 1 });
    stage("evals/execution.json", { ...read("evals/execution.json"), run_attempt: "2" });
    const rerun = collectUnifiedSession({ ...options, executionIdentity: { runId: "123", runAttempt: 2 } });
    expect(rerun.events.find(e => e.data.failureStreak)?.data.failureStreak).toEqual(expected);
    expect(collectUnifiedSession(options).events.some(e => e.data.failureStreak)).toBe(false);
    expect(read("evals_status.json").status).toBe("not_evaluated");
    expect(events.some(e => e.type === "eval.result")).toBe(false);
    return;
  }
  if (mode === "records") expect(fetch).not.toHaveBeenCalled();
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: mode === "records" ? "NO" : "YES" }]);
  vi.stubEnv("GITHUB_RUN_ATTEMPT", "2");
  expect(collectUnifiedSession(options).events.some(e => e.data.failureStreak)).toBe(false);
});

it.each([1, 2, 24])("bounds the streak with %i previous failures and counts the current model once", async count => {
  vi.stubEnv("GITHUB_RUN_NUMBER", String(count + 1));
  stageRoutingLog(primaryRoutingLog, [{ stage: "selection", wire_model: "alpha" }]);
  const runs = Array.from({ length: count }, (_, i) => JSON.stringify({ generation: "current", number: i + 1, pair: "copilot/alpha@low", outcome: "failure", counted: true }));
  runs.push(JSON.stringify({ generation: "current", number: count + 2, outcome: "success", counted: true }));
  if (count < 20) runs.push(JSON.stringify({ generation: "current", number: 0, outcome: "success", counted: true }));
  getContent.mockResolvedValueOnce({ data: { content: JSON.stringify({ v: 3, workflow: "triage", scopes: {} }) } }).mockResolvedValueOnce({ data: { content: runs.join("\n") } });
  await main();
  expect(read("evals/execution.json").failureStreak).toEqual(count === 1 ? undefined : { failures: Math.min(count + 1, 20), excused: 1, models: ["alpha"] });
});

it("ends the streak at a success saved before twenty older failures without reordering judge input", async () => {
  vi.stubEnv("GITHUB_RUN_NUMBER", "22");
  stageRoutingLog(primaryRoutingLog, [{ stage: "selection", wire_model: "alpha" }]);
  const history = [{ number: 21, outcome: "success" }, ...Array.from({ length: 20 }, (_, i) => ({ number: i + 1, outcome: "failure" }))];
  getContent
    .mockResolvedValueOnce({ data: { content: JSON.stringify({ v: 3, workflow: "triage", scopes: {} }) } })
    .mockResolvedValueOnce({ data: { content: history.map(row => JSON.stringify({ ...row, generation: "current", counted: true, pair: "copilot/alpha@low" })).join("\n") } });
  await main();
  expect(read("evals/execution.json")).not.toHaveProperty("failureStreak");
  expect(input().recent_runs.map(run => run.number)).toEqual(history.slice(1).map(run => run.number));
});

it("recognizes a truncated final answer beyond the displayed tail", async () => {
  stage("agent-errors.jsonl", "{invalid");
  stage(
    "agent-session.jsonl",
    [
      { type: "assistant.usage", data: { apiCallId: "a", model: "m", outputTokens: 300, finishReason: "length", numToolCalls: 0 } },
      { type: "assistant.message", data: { apiCallId: "a", content: "partial" } },
      ...Array(256).fill({ type: "session.info", data: { message: "x".repeat(1024) } }),
    ]
      .map(event => JSON.stringify(event))
      .join("\n")
  );
  await main();
  expect(fs.readFileSync).not.toHaveBeenCalledWith("/tmp/gh-aw/agent-session.jsonl", "utf8");
  expect(fetch).not.toHaveBeenCalled();
  expect(rows()[0]).toMatchObject({ answer: "NO" });
});

it("preserves earlier workflow eval accounting when records settle the routing grade", async () => {
  const evidence = writeEvalsExecutionEvidence("started");
  recordUsage(usage, model, "github-copilot", "evals");
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: ["invocation_cap_exceeded"], errorTypes: [], errorCodes: [] } });
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(read("evals/execution.json")).toEqual(evidence);
  expect(cost()).toBeCloseTo((100 * 0.000002 + 3 * 0.000004) / 0.01, 12);
});

it("does not infer zero CLI attempts from a lone MCP counter", async () => {
  stage("agent_output.json", {
    collectorFailureCause: "missing_terminal_safe_output",
    items: [{ type: "report_incomplete", details: "Failure classification: missing_terminal_safe_output\nSafe-output MCP calls observed: 0" }],
    errors: [],
  });
  await main();
  expect(fetch).toHaveBeenCalledOnce();
});

it.each([
  [0, false, 0],
  [1, false, 1],
  [0, true, 1],
])("checks attempted submissions (calls: %i, session attempt: %s)", async (calls, attempted, requests) => {
  if (attempted) stage("agent-session.jsonl", { type: "tool.execution_start", data: { mcpServerName: "safeoutputs", toolName: "create_issue" } });
  stage("agent_output.json", {
    collectorFailureCause: "missing_terminal_safe_output",
    items: [{ type: "report_incomplete", details: `Failure classification: missing_terminal_safe_output\nSafe-output CLI calls observed: 0\nSafe-output MCP calls observed: ${calls}` }],
    errors: [],
  });
  await main();
  expect(fetch).toHaveBeenCalledTimes(requests);
  expect(rows()[0].model).toBe(requests ? systemOneModel : undefined);
});

it.each([0, 1])("distinguishes a missing minimum from failed submissions (%i calls)", async calls => {
  stage("agent_output.json", {
    collectorFailureCause: "request_rejection",
    items: [{ type: "report_incomplete", reason: "invalid_safe_outputs", details: `Failure classification: request_rejection\nSafe-output CLI calls observed: ${calls}\nSafe-output MCP calls observed: 0` }],
    errors: ["Too few items of type 'create_issue'. Minimum required: 1, found: 0."],
  });
  await main();
  expect(fetch).toHaveBeenCalledTimes(calls);
  expect(rows()[0].answer).toBe(calls ? "YES" : "NO");
  expect(rows()[0].model).toBe(calls ? systemOneModel : undefined);
});

it("settles a confirmed harness timeout despite a derived engine_outage", async () => {
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorTypes: [], errorCodes: [], exitCode: 1 } });
  stage("agent/harness_retry.json", {
    attempts: 1,
    exit_code: 1,
    attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["runtime_guard", "agent_time_limit_exceeded"] }],
  });
  stage("agent_output.json", {
    items: [{ type: "report_incomplete", reason: "engine_driver_failure", details: "Failure classification: engine_outage\nDriver exit code: 1" }],
    errors: [],
    collectorFailureCause: "engine_outage",
  });

  await main();

  expect(fetch).not.toHaveBeenCalled();
  expect(rows()[0]).toMatchObject({ answer: "NO" });
});

it.each([
  [
    "capi_server_error category",
    { categories: ["capi_server_error"], errorCodes: [] },
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["runtime_guard", "agent_time_limit_exceeded"] }] },
  ],
  [
    "HTTP 503 error code",
    { categories: ["agentic_engine_timeout"], errorCodes: [503] },
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["runtime_guard", "agent_time_limit_exceeded"] }] },
  ],
  [
    "harness sdk_session_idle_timeout",
    { categories: ["agentic_engine_timeout"], errorCodes: [] },
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["sdk_session_idle_timeout", "agent_time_limit_exceeded"] }] },
  ],
  [
    "harness watchdog",
    { categories: ["agentic_engine_timeout"], errorCodes: [] },
    { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["watchdog", "agent_time_limit_exceeded"] }] },
  ],
  ["generic agentic_engine_timeout without confirmed harness expiry", { categories: ["agentic_engine_timeout"], errorCodes: [] }, null],
])("preserves engine_outage in judge input when %s is present", async (_label, execData, harnessRetry) => {
  stage("agent-errors.jsonl", { type: "agent.execution", data: { errorTypes: [], ...execData } });
  stage("agent_output.json", {
    items: [{ type: "report_incomplete", reason: "engine_driver_failure", details: "Failure classification: engine_outage\nDriver exit code: 1" }],
    errors: [],
    collectorFailureCause: "engine_outage",
  });
  if (harnessRetry) stage("agent/harness_retry.json", harnessRetry);

  await main();

  const env = input();
  expect(env.collector_failure_cause).toBe("engine_outage");
  expect(JSON.parse(env.incomplete_reports)[0].details).toContain("Failure classification: engine_outage");
});

it("checks attributed proxy upstream 5xx errors across upstream-errors, proxy-events, and model-routing before suppressing derived engine_outage", async () => {
  const proxyDir = "sandbox/firewall/logs/api-proxy-logs";
  fs.mkdirSync(path.join(root, proxyDir), { recursive: true });
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorTypes: [], errorCodes: [], exitCode: 1 } });
  stage("agent/harness_retry.json", {
    attempts: 1,
    exit_code: 1,
    attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["runtime_guard", "agent_time_limit_exceeded"] }],
  });
  stage("agent_output.json", {
    items: [{ type: "report_incomplete", reason: "engine_driver_failure", details: "Failure classification: engine_outage\nDriver exit code: 1" }],
    errors: [],
    collectorFailureCause: "engine_outage",
  });
  const baseRouting = [
    { stage: "selection", provider: "copilot", wire_model: "ALPHA.MODEL-2" },
    { stage: "request", request_id: "clf-1", purpose: "routing_classification", routed: "as_selected" },
    { stage: "request", request_id: "agent-1", routed: "as_selected", provider: "copilot", requested_model: "ALPHA.MODEL-2" },
  ];
  stageRoutingLog(primaryRoutingLog, baseRouting);

  // Agent-writable fallback file alone must NOT keep derived engine_outage.
  stage("agent/upstream-errors-fallback.jsonl", JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: "agent-1", status: 503 }) + "\n");
  await main();
  expect(rows()[0]).not.toHaveProperty("model");

  // proxy-events.jsonl-only 503 on an attributed agent request MUST keep engine_outage.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  stage(`${proxyDir}/proxy-events.jsonl`, JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: "agent-1", status: 503 }) + "\n");
  await main();
  expect(input().collector_failure_cause).toBe("engine_outage");

  // Dedicated upstream-errors.jsonl takes precedence over proxy-events.jsonl: classifier-only 503 must NOT keep engine_outage.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  stage(`${proxyDir}/upstream-errors.jsonl`, JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: "clf-1", status: 503 }) + "\n");
  await main();
  expect(rows()[0]).not.toHaveProperty("model");

  // Dedicated upstream-errors.jsonl 503 on an attributed agent request MUST keep engine_outage.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  stage(`${proxyDir}/upstream-errors.jsonl`, JSON.stringify({ event: "UPSTREAM_ERROR_RESPONSE", request_id: "agent-1", status: 503 }) + "\n");
  await main();
  expect(input().collector_failure_cause).toBe("engine_outage");

  // model-routing.jsonl-only 503 on an attributed non-AWF request MUST keep engine_outage even without upstream-errors or proxy-events.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  fs.rmSync(path.join(root, `${proxyDir}/upstream-errors.jsonl`), { force: true });
  fs.rmSync(path.join(root, `${proxyDir}/proxy-events.jsonl`), { force: true });
  stageRoutingLog(primaryRoutingLog, [...baseRouting.slice(0, 2), { stage: "request", request_id: "agent-1", routed: "as_selected", provider: "copilot", requested_model: "ALPHA.MODEL-2", status: 503 }]);
  await main();
  expect(input().collector_failure_cause).toBe("engine_outage");
});

it("treats protected AWF host-confirmed timed_out runs like harness soft timeouts in judge input and ignores legacy or cancelled outcomes", async () => {
  const hostOutcome = (overrides = {}) => ({
    schemaVersion: 1,
    invocationId: "inv-judge-1",
    outcome: "timed_out",
    exitCode: 124,
    agentTimeoutMinutes: 20,
    recordedAt: "2026-12-10T00:20:00.000Z",
    ...overrides,
  });
  stage("agent-errors.jsonl", JSON.stringify({ type: "agent.execution", data: { categories: ["agentic_engine_timeout"], errorCodes: [], errorTypes: [], exitCode: 124 } }) + "\n");
  stage("agent_output.json", {
    items: [{ type: "report_incomplete", reason: "engine_driver_failure", details: "Failure classification: engine_outage\nDriver exit code: 124" }],
    errors: [],
    collectorFailureCause: "engine_outage",
  });

  // Agent-writable legacy path must NOT confirm a host timeout.
  fs.mkdirSync(path.join(root, "sandbox/firewall-audit-logs/api-proxy-logs/agent-runtime"), { recursive: true });
  stage("sandbox/firewall-audit-logs/api-proxy-logs/agent-runtime/host-outcome.json", hostOutcome());
  await main();
  expect(input().collector_failure_cause).toBe("engine_outage");
  expect(input().error_categories).toEqual(["agentic_engine_timeout"]);

  // Protected AWF logs path confirms timeout even without harness_retry.json when invocation ID matches.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  fs.mkdirSync(path.join(root, "sandbox/firewall/logs/api-proxy-logs/agent-runtime"), { recursive: true });
  stage("sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", hostOutcome());
  vi.stubEnv("GH_AW_AWF_RUNTIME_INVOCATION_ID", "inv-judge-1");
  await main();
  expect(rows()[0]).not.toHaveProperty("model");
  expect(rows()[0].answer).toBe("NO");

  // Stale or cleared invocation ID ignores leftover host-outcome.json.
  for (const staleId of ["", "inv-other"]) {
    fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
    vi.stubEnv("GH_AW_AWF_RUNTIME_INVOCATION_ID", staleId);
    await main();
    expect(input().collector_failure_cause).toBe("engine_outage");
    expect(input().error_categories).toEqual(["agentic_engine_timeout"]);
  }

  // Host-confirmed cancelled skips the judge entirely without calling Decisions.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  fetch.mockClear();
  vi.stubEnv("GH_AW_AWF_RUNTIME_INVOCATION_ID", "inv-judge-1");
  stage("agent/harness_retry.json", { attempts: 1, exit_code: 1, attempt_results: [{ attempt: 1, exit_code: 1, outcome: "failure", failure_classes: ["runtime_guard", "agent_time_limit_exceeded"] }] });
  stage("sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json", hostOutcome({ outcome: "cancelled", exitCode: 143 }));
  await main();
  expect(fetch).not.toHaveBeenCalled();

  // Symlinked protected host-outcome.json fails closed without falling back to audit.
  fs.rmSync(path.join(root, "evals.jsonl"), { force: true });
  fs.rmSync(path.join(root, "agent/harness_retry.json"), { force: true });
  fs.rmSync(path.join(root, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json"), { force: true });
  fs.mkdirSync(path.join(root, "sandbox/firewall/audit/api-proxy-logs/agent-runtime"), { recursive: true });
  stage("sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json", hostOutcome());
  fs.symlinkSync(path.join(root, "sandbox/firewall/audit/api-proxy-logs/agent-runtime/host-outcome.json"), path.join(root, "sandbox/firewall/logs/api-proxy-logs/agent-runtime/host-outcome.json"));
  await main();
  expect(input().collector_failure_cause).toBe("engine_outage");
  expect(input().error_categories).toEqual(["agentic_engine_timeout"]);
});

it.each([true, false])("keeps a model loss and asks about limits separately (available: %s)", async available => {
  fetch.mockResolvedValueOnce({ ok: true, json: async () => ({ usage, answers: { routing_environment: { type: "choice", choice: "NO" } } }) });
  if (available) fetch.mockResolvedValueOnce({ ok: true, json: async () => ({ usage, answers: { limit: { type: "choice", choice: "YES" } } }) });
  else fetch.mockRejectedValueOnce(new Error("unavailable"));
  await main();
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(Object.keys(request(fetch.mock.calls[0]).questions)).toEqual(["routing_environment"]);
  expect(Object.keys(request().questions)).toEqual(["limit"]);
  expect(usageRows()).toMatchObject([{ purpose: "routing_judge", input_tokens: available ? 200 : 100 }]);
  const { events } = require("./unified_session.cjs").collectUnifiedSession({ rootDir: root, warn: core.warning });
  expect(events.find(event => event.type === "eval.result").data).toMatchObject({ answer: "NO", limitAnswer: available ? "YES" : "UNAVAILABLE" });
});

it("asks only the environment question for an excused failure and bills one request", async () => {
  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fetch.mock.lastCall[0]).toBe("https://example.invalid/v1/systemone");
  expect(Object.keys(request().questions)).toEqual(["routing_environment"]);
  expect(getRef).toHaveBeenCalledExactlyOnceWith({ owner: "octo", repo: "example", ref: "heads/memory/adaptive-routing/triage" });
  expect(getContent).toHaveBeenCalledTimes(2);
  expect(getContent).toHaveBeenNthCalledWith(1, { owner: "octo", repo: "example", ref: historyHead, path: "state.json" });
  expect(getContent).toHaveBeenNthCalledWith(2, { owner: "octo", repo: "example", ref: historyHead, path: "runs.jsonl" });
  const environment = input();
  expect(environment).toMatchObject({
    instructions: expect.stringContaining("Summarize Model B and Model A."),
    agent_job_result: "failure",
    this_run_model: "Model B",
    error_categories: ["model_policy_violation"],
    log_tail: expect.stringMatching(/stopped Model B$/),
  });
  expect(environment.log_tail.length).toBeLessThanOrEqual(16000);
  expect(environment.log_tail).not.toContain("line that should be dropped");
  expect(environment.recent_runs).toHaveLength(20);
  expect(environment.recent_runs[0]).toMatchObject({ number: 11, pair: "Model A@low" });
  expect(environment.recent_runs.at(-1)).toEqual({ number: 30, pair: "Model B@high", outcome: "failure", counted: true, note: "Model B", errors: ["model_policy_violation"] });
  expect(environment).not.toHaveProperty("incomplete_reports");
  expect(JSON.stringify(environment)).not.toMatch(/SECRET PRIOR|Alpha\.Model|forgotten|UNTRUSTED|framework instructions/i);
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "YES", model: systemOneModel, runid: "123", run_attempt: "1" }]);
  expect(fs.readFileSync(path.join(root, "evals.jsonl"), "utf8")).not.toMatch(/Summarize|SECRET PRIOR|stopped Model/);
  expect(cost()).toBeCloseTo((100 * 0.000002 + 3 * 0.000004) / 0.01, 12);
  expect(read("evals_token_usage.jsonl")).toMatchObject({ model: systemOneModel, purpose: "routing_judge", input_tokens: 100 });
});

it.each([
  ["validation errors", { ...passingOutput, errors: ["rejected"] }],
  ["no terminal output", { items: [{ type: "report_missing_data" }], errors: [] }],
  ["a collector failure", { ...passingOutput, collectorFailureCause: "driver_crash" }],
  ["malformed outputs", "{bad agent output"],
  ["empty outputs", ""],
])("uses the environment verdict when a clean exit has %s", async (_reason, outputs) => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  stage("agent_output.json", outputs);

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(questionOf()).toMatchObject({ name: "routing_environment" });
  expect(getContent).toHaveBeenCalledTimes(2);
});

it.each([
  [{ v: 2, workflow: "triage", scopes: {} }, "inspect the routing history branch or update gh aw"],
  [{ v: 3, scopes: {} }, "inspect the routing history branch or restore a known-good state"],
])("warns and treats comparison history as empty when state.json is invalid (%j)", async (state, guidance) => {
  getContent.mockImplementation(async ({ path: filePath }) => {
    if (filePath === "state.json") {
      return { data: { content: Buffer.from(JSON.stringify(state)).toString("base64"), encoding: "base64" } };
    }
    throw new Error("should not read runs.jsonl when state.json is invalid");
  });

  await main();

  expect(getContent).toHaveBeenCalledExactlyOnceWith({ owner: "octo", repo: "example", ref: historyHead, path: "state.json" });
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining(guidance));
  expect(input().recent_runs).toEqual([]);
});

it("keeps live comparisons when history includes fenced and retired rows", async () => {
  const runsWithFenced = [
    { number: 122, generation: "current", mode: "live", pair: "copilot/alpha.model@low", outcome: "success", counted: true, note: null },
    { number: 123, generation: "current", mode: "observe", role: "observe", pair: "copilot/alpha.model@low", outcome: "failure", counted: true, note: null },
    ...Array.from({ length: 20 }, (_, i) => ({
      number: 102 + i,
      generation: "current",
      pair: null,
      outcome: null,
      counted: false,
      note: "before_reset",
    })),
  ];
  getContent.mockImplementation(async ({ path: filePath }) => {
    const content =
      filePath === "state.json"
        ? JSON.stringify({ v: 3, workflow: "triage", reset_after_run: 121, unexplained_window: { runs: [122], charged: [], unverified: [123] }, scopes: {} })
        : runsWithFenced.map(row => JSON.stringify(row)).join("\n");
    return { data: { content: Buffer.from(content).toString("base64"), encoding: "base64" } };
  });

  await main();

  expect(input().recent_runs).toEqual([{ number: 122, pair: "Model A@low", outcome: "success", counted: true, note: null }]);
});

it("projects quality-NO passes as losses in environment-judge history while preserving uncounted and normal rows", async () => {
  const runs = [
    { number: 40, generation: "current", pair: "copilot/alpha.model@low", outcome: "success", counted: true, note: null, quality: "NO" },
    { number: 41, generation: "current", pair: "copilot/alpha.model@low", outcome: "success", counted: false, note: "receipt_missing", quality: "NO" },
    { number: 42, generation: "current", pair: "copilot/alpha.model@low", outcome: "success", counted: true, note: null, quality: "YES" },
    { number: 43, generation: "current", pair: "copilot/alpha.model@low", outcome: "success", counted: true, note: null, quality: "UNKNOWN" },
    { number: 44, generation: "current", pair: "copilot/alpha.model@low", outcome: "success", counted: true, note: null },
    { number: 45, generation: "current", pair: "copilot/alpha.model-2@high", outcome: "failure", counted: false, note: "environment_failure", environment: "YES", errors: ["invocation_cap_exceeded"] },
    { number: 46, generation: "current", pair: "copilot/alpha.model-2@high", outcome: "skip", counted: false, note: "rate_limited" },
  ];
  getContent.mockImplementation(async ({ path: filePath }) => {
    const content = filePath === "state.json" ? JSON.stringify({ v: 3, workflow: "triage", reset_after_run: 0, scopes: {} }) : runs.map(row => JSON.stringify(row)).join("\n");
    return { data: { content: Buffer.from(content).toString("base64"), encoding: "base64" } };
  });

  await main();

  expect(input().recent_runs).toEqual([
    { number: 40, pair: "Model A@low", outcome: "failure", counted: true, note: null },
    { number: 41, pair: "Model A@low", outcome: "success", counted: false, note: "receipt_missing" },
    { number: 42, pair: "Model A@low", outcome: "success", counted: true, note: null },
    { number: 43, pair: "Model A@low", outcome: "success", counted: true, note: null },
    { number: 44, pair: "Model A@low", outcome: "success", counted: true, note: null },
    { number: 45, pair: "Model B@high", outcome: "failure", counted: false, note: "environment_failure", errors: ["invocation_cap_exceeded"] },
    { number: 46, pair: "Model B@high", outcome: "skip", counted: false, note: "rate_limited" },
  ]);
});

it("uses the fake-pass verdict when valid terminal output has just a generic infrastructure report", async () => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  stage("agent_output.json", {
    ...passingOutput,
    items: [...passingOutput.items, { type: "report_incomplete", reason: "infrastructure_error", details: "Alpha.Model-2 reached the call cap." }],
  });

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(questionOf()).toMatchObject({ name: "routing_quality" });
  expect(getContent).not.toHaveBeenCalled();
});

it("sends labeled incomplete reports after a clean exit without the generic infrastructure reason", async () => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  stage("agent_output.json", {
    ...passingOutput,
    items: [
      ...passingOutput.items,
      { type: "report_incomplete", reason: "missing_data", details: "The source record was unavailable." },
      { type: "report_incomplete", reason: "infrastructure_error", details: "Alpha.Model-2 reached the call cap." },
    ],
  });

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(getContent).toHaveBeenCalledTimes(2);
  expect(questionOf()).toMatchObject({ name: "routing_environment", instructions: expect.stringContaining("Treat a run with an incomplete report as a failure even if the agent exited cleanly.") });
  expect(questionOf().instructions).toContain("incomplete_reports");
  expect(input().agent_job_result).toBe("success");
  expect(JSON.parse(input().incomplete_reports)).toEqual([
    { type: "report_incomplete", reason: "missing_data", details: "The source record was unavailable." },
    { type: "report_incomplete", details: "Model B reached the call cap." },
  ]);
});

it("includes bounded, labeled collector diagnostics when validation rejects otherwise terminal output", async () => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  stage("agent_output.json", { ...passingOutput, errors: ["Alpha.Model-2 rejected: " + "x".repeat(800)], collectorFailureCause: "validation_failed" });
  await main();
  expect(questionOf()).toMatchObject({ name: "routing_environment", instructions: expect.stringContaining("validation_errors or collector_failure_cause") });
  expect(input().validation_errors).toEqual([("Model B rejected: " + "x".repeat(800)).slice(0, 500)]);
  expect(input().collector_failure_cause).toBe("validation_failed");
});

it("withholds evidence from the judge when secret redaction failed", async () => {
  stage("agent_output.json", { ...passingOutput, collectorFailureCause: "secret_redaction_failure" });

  await main();

  expect(fetch).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith("Skipping the routing judge because evidence redaction failed");
});

it("does not ask when the agent never started", async () => {
  stage("agent_execution.json", { state: "not_started" });
  const before = read("evals/execution.json");
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  expect(read("evals/execution.json")).toEqual(before);
  expect(fs.existsSync(path.join(root, "evals_status.json"))).toBe(false);
  expect(cost()).toBe(0);
});

it.each([
  { outcome: "conflicting", advisory: { wire_model: "ALPHA.MODEL-2" } },
  { outcome: "truncated", advisory: '{"wire_model":' },
])("asks the quality judge using the latest protected selection despite a $outcome advisory outcome", async ({ advisory }) => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  stage("agent/awf-routing-outcome.json", advisory);
  stageRoutingLog(primaryRoutingLog, [{ stage: "selection", wire_model: "old-model" }, { stage: "selection", wire_model: "gpt-6.1-terra" }, runtimeRoutingFailure]);
  stageRoutingLog(auditRoutingLog, [{ stage: "selection", wire_model: "audit-model" }]);
  stage("aw-prompts/prompt.txt", "Summarize gpt-6.1-terra.");
  stage("agent_output.json", { ...passingOutput, items: [{ type: "noop", message: "gpt-6.1-terra" }] });

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(questionOf().name).toBe("routing_quality");
  expect(input().instructions).toBe("Summarize the model.");
  expect(input().proposed_outputs).toContain('"message":"the model"');
});

const helperSelection = { stage: "subagent_selection", role: "helper", provider: "copilot", wire_model: "helper-model", selection_source: "router" };

it.each(["success", "failure"])("grades the main selection and hides sub-agent models on %s", async result => {
  vi.stubEnv("GH_AW_AGENT_RESULT", result);
  stageRoutingLog(primaryRoutingLog, [
    { stage: "subagent_classification", role: "helper", classifier_model: "classifier-model" },
    helperSelection,
    { stage: "selection", wire_model: "main-model" },
    { ...helperSelection, role: "search", wire_model: "search-model" },
  ]);
  stage("aw-prompts/prompt.txt", "Use main-model with helper-model, search-model and classifier-model.");
  stage("agent-stdio.log", "Stopped main-model\n");

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fetch.mock.lastCall[1].body).not.toMatch(/(?:main|helper|search|classifier)-model/i);
  if (result === "failure") {
    expect(input().this_run_model).toMatch(/^Model [A-Z]$/);
    expect(input().log_tail).toBe(`Stopped ${input().this_run_model}`);
  } else {
    expect(questionOf().name).toBe("routing_quality");
  }
});

it("masks audit-only choices and failed classifier attempts without replacing the proxy selection", async () => {
  stageRoutingLog(primaryRoutingLog, [{ stage: "selection", wire_model: "main-model" }]);
  stageRoutingLog(auditRoutingLog, [
    { stage: "selection", wire_model: "other-model" },
    { stage: "classification", purpose: "routing_classification", attempt: 1, classifier_model: "attempt-model" },
    { stage: "subagent_classification", role: "helper", classifier_model: null, degraded_classification: true },
    helperSelection,
  ]);
  stage("agent-stdio.log", "main-model used helper-model after attempt-model failed\n");

  await main();

  const { this_run_model, log_tail } = input();
  expect(log_tail).toMatch(/^Model [A-Z] used Model [A-Z] after Model [A-Z] failed$/);
  expect(log_tail.startsWith(`${this_run_model} used`)).toBe(true);
});

it("skips a malformed audit selection even with a valid proxy selection", async () => {
  stageRoutingLog(primaryRoutingLog, [{ stage: "selection", wire_model: "main-model" }]);
  stageRoutingLog(auditRoutingLog, [helperSelection, { stage: "selection", wire_model: "***" }]);
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("malformed protected routing log"));
});

it("does not use the advisory outcome when only a sub-agent was selected", async () => {
  stageRoutingLog(primaryRoutingLog, [helperSelection]);
  await main();
  expect(fetch).not.toHaveBeenCalled();
});

it.each([
  { kind: "missing", records: null },
  { kind: "empty", records: [] },
  { kind: "classification-only", records: [{ stage: "classification", classifier_model: "classifier-model" }] },
  { kind: "runtime-failure-only", records: [runtimeRoutingFailure] },
])("asks the environment judge using the protected audit log when the primary log is $kind", async ({ records }) => {
  if (records) stageRoutingLog(primaryRoutingLog, records);
  stageRoutingLog(auditRoutingLog, [{ stage: "selection", wire_model: "gpt-6.1-terra" }]);
  fs.rmSync(path.join(root, "agent/awf-routing-outcome.json"));
  stage("agent-stdio.log", "Stopped gpt-6.1-terra\n");

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(questionOf().name).toBe("routing_environment");
  const { this_run_model, log_tail } = input();
  expect(this_run_model).toMatch(/^Model [A-Z]$/);
  expect(log_tail).toBe(`Stopped ${this_run_model}`);
});

it.each([
  ["a pre-selection failure", { stage: "failure", code: "no_route" }],
  ["a selection without a wire model", { stage: "selection", selected_model: "catalog-model" }],
])("does not ask the judge when the primary protected log records %s despite other selections", async (_description, record) => {
  stageRoutingLog(primaryRoutingLog, [record]);
  stageRoutingLog(auditRoutingLog, [{ stage: "selection", wire_model: "ALPHA.MODEL-2" }]);

  await main();

  expect(fetch).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("current model identity is unavailable"));
});

it.each([false, true])("does not ask the judge when a protected selection is truncated (earlier selection: %s)", async earlierSelection => {
  stageRoutingLog(primaryRoutingLog, earlierSelection ? [{ stage: "selection", wire_model: "old-model" }] : []);
  fs.appendFileSync(path.join(root, primaryRoutingLog), '\n{"_schema":"model-routing/v1","stage":"selection","wire_model":');

  await main();

  expect(fetch).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("malformed protected routing log"));
});

it.each([
  { field: "schema", record: { stage: "selection", _schema: "***" } },
  { field: "stage", record: { stage: "***" } },
  { field: "sub-agent model", record: { ...helperSelection, wire_model: "***" } },
])("does not fall back when a protected record has a redacted $field", async ({ record }) => {
  stageRoutingLog(primaryRoutingLog, [record]);

  await main();

  expect(fetch).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("malformed protected routing log"));
});

it.each([
  { case: "missing", prompt: undefined },
  { case: "framework-only", prompt: "<system>framework instructions</system>\n" },
])("does not judge quality with a protected selection and $case task instructions", async ({ prompt }) => {
  vi.stubEnv("GH_AW_AGENT_RESULT", "success");
  fs.rmSync(path.join(root, "agent/awf-routing-outcome.json"));
  if (prompt === undefined) fs.rmSync(path.join(root, "aw-prompts/prompt.txt"));
  else stage("aw-prompts/prompt.txt", prompt);
  stageRoutingLog(primaryRoutingLog, [{ stage: "selection", wire_model: "ALPHA.MODEL-2" }]);

  await main();

  expect(fetch).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("task instructions are unavailable"));
});

it.each([
  { kind: "missing", advisory: undefined },
  { kind: "truncated", advisory: '{"wire_model":' },
  { kind: "invalid", advisory: { wire_model: "not a model identifier" } },
])("does not send evidence when the advisory identity is $kind and only a legacy routing log selected a model", async ({ advisory }) => {
  if (advisory === undefined) fs.rmSync(path.join(root, "agent/awf-routing-outcome.json"));
  else stage("agent/awf-routing-outcome.json", advisory);
  stageRoutingLog(legacyRoutingLog, [{ stage: "selection", wire_model: "ALPHA.MODEL-2" }]);
  fs.rmSync(path.join(root, "aw-prompts/prompt.txt"));
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("current model identity is unavailable"));
  expect(read("evals/execution.json").state).toBe("not_started");
  expect(cost()).toBe(0);
});

it("uses the last 15 usable events, preserving labeled diagnostic tails and tool status", async () => {
  const events = Array.from({ length: 16 }, (_, data) => ({ type: "assistant.message", data }));
  const visibleMessage = { type: "assistant.message", data: { content: "Visible Copilot reply." } };
  events.push(
    { ...visibleMessage, data: { ...visibleMessage.data, reasoningText: "private reasoning", reasoningOpaque: "opaque reasoning" } },
    { type: "tool.execution_complete", data: { success: false, exitCode: 126, output: "x".repeat(1500) + " Alpha.Model-2: Permission denied" } },
    { type: "assistant.reasoning", data: "projected reasoning" },
    { type: "assistant.reasoning_delta", data: { deltaContent: "native reasoning delta" } }
  );
  stage("agent-session.jsonl", [...events.map(event => JSON.stringify(event)), "malformed event", "null", "{}"].join("\n"));

  await main();

  const lines = input().log_tail.split("\n");
  expect(lines).toHaveLength(15);
  expect(lines.slice(0, -1).map(JSON.parse)).toEqual([...events.slice(3, 16), visibleMessage]);
  expect(lines.at(-1)).toHaveLength(1000);
  expect(lines.at(-1)).toContain("...[truncated]...");
  expect(lines.at(-1)).toContain("Model B: Permission denied");
  expect(lines.at(-1)).toMatch(/\{"exitCode":126,"success":false\}$/);
  expect(fs.readFileSync).not.toHaveBeenCalledWith("/tmp/gh-aw/agent-stdio.log", "utf8");
});

it("omits reasoning in native Claude envelopes and snapshots while labeling observed models", async () => {
  const message = {
    model: "new-subagent",
    content: [
      { type: "thinking", thinking: "private Claude thought" },
      { type: "text", text: "Visible reply" },
    ],
  };
  const events = [
    { type: "assistant.message", data: { content: "Visible reply", message, snapshots: [{ message: { content: [{ type: "redacted_thinking", data: "opaque Claude thought" }] } }] } },
    { type: "assistant.message_update", data: { event: { delta: { type: "thinking_delta", thinking: "private delta" } } } },
    { type: "tool.execution_start", data: { toolName: "report_incomplete", input: { reason: "infrastructure_error", details: "new-subagent reached the cap" } } },
  ];
  stage("agent-session.jsonl", events.map(event => JSON.stringify(event)).join("\n"));
  await main();
  expect(input().log_tail).toContain('"model":"Model C"');
  expect(input().log_tail).toContain("Visible reply");
  expect(input().log_tail).toContain("Model C reached the cap");
  expect(input().log_tail).not.toMatch(/new-subagent|private Claude|opaque Claude|private delta|infrastructure_error/);
});

it("falls back to bounded stdio when the session is empty and bounds labeled reports", async () => {
  stage("agent-session.jsonl", "");
  stage("agent_output.json", {
    items: [
      { type: "report_incomplete", reason: "missing_data", details: 'Alpha.Model-2 "source"\n' + "\u0001".repeat(4000) },
      { type: "report_incomplete", reason: "missing_data", details: "Second missing source." },
      { type: "report_incomplete", reason: "missing_data", details: "x".repeat(1500) },
    ],
    errors: [],
  });
  const padding = "x".repeat(15_995);
  stage("agent-stdio.log", `${padding} Alpha.Model-2\nreport_incomplete {"reason":"infrastructure_error","details":"The source is missing."}`);

  await main();

  expect(input().log_tail).toBe(`${padding} Model B\nreport_incomplete {"details":"The source is missing."}`.slice(-16_000));
  expect(input().incomplete_reports.length).toBeLessThanOrEqual(4000);
  expect(JSON.parse(input().incomplete_reports)).toEqual([
    { type: "report_incomplete", reason: "missing_data", details: expect.stringMatching(/^Model B "source"\n\u0001+/) },
    { type: "report_incomplete", reason: "missing_data", details: "Second missing source." },
  ]);
});

function markWorkflowEvalsFailed(state) {
  const evidence = writeEvalsExecutionEvidence(state);
  const outcome = state === "model_unavailable" ? "success" : "failure";
  writeNotEvaluatedStatus({ model, runID: evidence.run_id, runAttempt: evidence.run_attempt, ...classifyJudgeExecution(outcome, evidence) });
  return read("evals_status.json");
}

it.each([
  ["started", "success", "quality", "NO"],
  ["model_unavailable", "failure", "environment", "YES"],
])("grades the run after workflow evals %s without publishing workflow answers", async (state, result, grade, answer) => {
  vi.stubEnv("GH_AW_AGENT_RESULT", result);
  const marker = markWorkflowEvalsFailed(state);
  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(rows()).toMatchObject([{ id: `routing_${grade}`, answer, model: systemOneModel }]);
  const { events } = require("./unified_session.cjs").collectUnifiedSession({ rootDir: root, warn: core.warning });
  expect(require("./routing_evidence.cjs").sessionEvidence(events, { warn: core.warning })[grade]).toBe(answer);
  expect(usageRows()).toMatchObject([{ purpose: "routing_judge", model: systemOneModel }]);
  expect(cost()).toBeCloseTo((100 * 0.000002 + 3 * 0.000004) / 0.01, 12);
  expect(read("evals_status.json")).toEqual(marker);
  const { readEvalsResults, readEvalsStatus, buildEvalsBody } = require("./render_evals_summary.cjs");
  expect(readEvalsResults()).toEqual([]);
  expect(buildEvalsBody([], readEvalsStatus())).toContain(marker.reason);
  vi.stubEnv("GH_AW_STATE_DIR", root);
  const pushState = vi.fn();
  await require("./push_evals_state.cjs").main({ pushState });
  expect(pushState).not.toHaveBeenCalled();
});

it.each(["started", "model_unavailable"])("charges zero for a failure settled from records after workflow evals %s", async state => {
  const marker = markWorkflowEvalsFailed(state);
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: ["max_ai_credits_exceeded"], errorTypes: [], errorCodes: [] } });
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "NO", recordedLimit: "credits" }]);
  expect(read("evals_status.json")).toEqual(marker);
  expect(cost()).toBe(0);
});

it("keeps the original evals reason and no verdict when the routing judge also fails", async () => {
  const marker = markWorkflowEvalsFailed("model_unavailable");
  fetch.mockResolvedValueOnce({ ok: false, status: 429, json: async () => ({}) });
  await main();
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fs.existsSync(path.join(root, "evals.jsonl"))).toBe(false);
  expect(read("evals_status.json")).toEqual(marker);
  expect(cost()).toBe(0);
});

it("uses no history when the branch is absent and records a refusal as UNKNOWN", async () => {
  getRef.mockRejectedValueOnce({ status: 404 });
  fetch.mockResolvedValueOnce({ ok: true, json: async () => ({ model: "microsoft-decision-1.1", usage, answers: { routing_environment: { type: "refusal" } } }) });
  await main();
  expect(getContent).not.toHaveBeenCalled();
  expect(input()).toMatchObject({ recent_runs: [], this_run_model: "Model A" });
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "UNKNOWN", model: systemOneModel }]);
  expect(read("evals_token_usage.jsonl")).toMatchObject({ model: systemOneModel, input_tokens: 100 });
  expect(fs.existsSync(path.join(root, "evals_status.json"))).toBe(false);
  expect(cost()).toBeGreaterThan(0);
});

it("keeps usage but drops the verdict without retrying when the grade is missing", async () => {
  const answers = {};
  fetch.mockResolvedValueOnce({ ok: true, json: async () => ({ model: "microsoft-decision-1.1", usage, answers }) });

  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fs.existsSync(path.join(root, "evals.jsonl"))).toBe(false);
  expect(read("evals_token_usage.jsonl")).toMatchObject({ model: systemOneModel, input_tokens: usage.input_tokens, output_tokens: usage.output_tokens });
  expect(fs.existsSync(path.join(root, "evals_status.json"))).toBe(false);
});

it.each([
  [500, {}, 1, "judge_failed", "failure", "started", systemOneModel],
  [422, { error: { code: "model_not_available" } }, 2, "model_unavailable", "success", "model_unavailable", "evals"],
])("records the last attempted model and no-answer status for HTTP %s", async (status, body, calls, reason, outcome, state, attemptedModel) => {
  fetch.mockResolvedValue({ ok: false, status, json: async () => body });
  await main();
  expect(fetch).toHaveBeenCalledTimes(calls);
  expect(fs.existsSync(path.join(root, "evals.jsonl"))).toBe(false);
  expect(read("evals_status.json")).toMatchObject({ status: "not_evaluated", model: attemptedModel, reason_code: reason, execution_outcome: outcome, execution_state: state });
  expect(read("evals/execution.json").state).toBe(state);
  expect(cost()).toBe(0);
});

it.each([
  ["DecisionsModelUnavailableError (HTTP 400)", 400, { error: { code: "model_not_supported", message: "SENSITIVE BODY" } }],
  ["HTTP 403", 403, { error: { message: "SENSITIVE BODY" } }],
  ["HTTP 404", 404, { error: { message: "SENSITIVE BODY" } }],
])("falls back once from System One to configured Decisions model on Copilot for %s", async (_label, status, errorBody) => {
  fetch.mockResolvedValueOnce({ ok: false, status, json: async () => errorBody });
  await main();

  expect(fetch).toHaveBeenCalledTimes(2);
  expect(fetch.mock.calls[0][0]).toBe("https://example.invalid/v1/systemone");
  expect(request(fetch.mock.calls[0]).model).toBe(systemOneModel);
  expect(fetch.mock.calls[1][0]).toBe("https://example.invalid/v1/decisions");
  expect(request(fetch.mock.calls[1]).model).toBe("gpt-6-luna-decisions");
  const first = request(fetch.mock.calls[0]);
  expect(request().input).toEqual(JSON.parse(first.state));
  expect(Object.keys(first.questions)).toEqual(["routing_environment"]);
  expect(request().questions.map(q => q.name)).toEqual(["routing_environment"]);
  for (const { name, type, instructions, choices } of request().questions) {
    expect(first.questions[name]).toEqual({ type, instructions, criteria: Object.fromEntries(choices.map(c => [c.value, c.description])) });
  }
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "YES", model, runid: "123" }]);
  expect(usageRows()).toMatchObject([{ model, purpose: "routing_judge", input_tokens: 100 }]);
  expect(fs.existsSync(path.join(root, "evals_status.json"))).toBe(false);
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("falling back to configured Decisions model"));
  expect(JSON.stringify(core.warning.mock.calls)).not.toContain("SENSITIVE BODY");
});

it("records judge_failed when Copilot System One falls back on HTTP 403 and fallback fails", async () => {
  fetch.mockResolvedValueOnce({ ok: false, status: 403, json: async () => ({ error: { message: "forbidden" } }) });
  fetch.mockResolvedValueOnce({ ok: false, status: 500, json: async () => ({}) });

  await main();

  expect(fetch).toHaveBeenCalledTimes(2);
  expect(fetch.mock.calls[0][0]).toBe("https://example.invalid/v1/systemone");
  expect(fetch.mock.calls[1][0]).toBe("https://example.invalid/v1/decisions");
  expect(fs.existsSync(path.join(root, "evals.jsonl"))).toBe(false);
  expect(read("evals_status.json")).toMatchObject({ status: "not_evaluated", reason_code: "judge_failed", execution_outcome: "failure", execution_state: "started" });
  expect(read("evals/execution.json").state).toBe("started");
  expect(cost()).toBe(0);
});

it("calls /v1/decisions directly without System One when provider is openai", async () => {
  vi.stubEnv("GH_AW_DECISIONS_PROVIDER", "openai");
  vi.stubEnv("GH_AW_EVALS_MODEL", "openai/gpt-6-luna");
  await main();

  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fetch.mock.lastCall[0]).toBe("https://example.invalid/v1/decisions");
  expect(request().model).toBe("gpt-6-luna");
  expect(request().questions.map(q => q.name)).toEqual(["routing_environment"]);
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "YES", model }]);
  expect(usageRows()).toMatchObject([{ provider: "openai", model, purpose: "routing_judge", input_tokens: 100, output_tokens: 3 }]);
});

it("renders the grade without diagnostic answers from older runs", () => {
  stage("evals.jsonl", JSON.stringify({ id: "routing_environment", answer: "NO", observations, model, runid: "123" }) + "\n");
  const { readEvalsResults, buildEvalsBody } = require("./render_evals_summary.cjs");
  const summary = buildEvalsBody(readEvalsResults());
  expect(summary).toContain("routing_environment");
  for (const [name, answer] of Object.entries(observations)) expect(summary).not.toContain(`${name}: ${answer}`);
});

it("keeps workflow questions and usage separate without recording diagnostics", async () => {
  stage("evals.jsonl", '{"id":"gap","answer":"NO","model":"gpt-6-luna","runid":"123"}\n');
  recordUsage(usage, model, "github-copilot", "evals");

  await main();

  expect(rows()).toMatchObject([
    { id: "gap", answer: "NO", model },
    { id: "routing_environment", answer: "YES", model: systemOneModel },
  ]);
  const { readEvalsResults, buildEvalsBody } = require("./render_evals_summary.cjs");
  const summary = buildEvalsBody(readEvalsResults());
  expect(summary).toContain("**YES**: 1 | **NO**: 1 | **UNKNOWN**: 0");
  expect(rows()[1]).not.toHaveProperty("observations");
  expect(summary).not.toContain("Observations (not graded)");
  expect(summary).not.toContain("PRIVATE RESPONSE");
  expect(usageRows()).toMatchObject([
    { provider: "github-copilot", model, purpose: "evals", input_tokens: 100, output_tokens: 3 },
    { provider: "github-copilot", model: systemOneModel, purpose: "routing_judge", input_tokens: 100, output_tokens: 3 },
  ]);
  expect(cost()).toBeCloseTo(2 * ((100 * 0.000002 + 3 * 0.000004) / 0.01), 12);
});

it("keeps workflow evals and fallback routing-judge usage separate when both share gpt-6-luna", async () => {
  stage("evals.jsonl", '{"id":"workflow","answer":"YES","model":"gpt-6-luna"}\n');
  recordUsage({ input_tokens: 240, output_tokens: 6 }, model, "github-copilot", "evals");
  fetch.mockResolvedValueOnce({ ok: false, status: 404, json: async () => ({ error: { message: "not found" } }) });

  await main();

  expect(usageRows()).toMatchObject([
    { provider: "github-copilot", model, purpose: "evals", input_tokens: 240, output_tokens: 6 },
    { provider: "github-copilot", model, purpose: "routing_judge", input_tokens: 100, output_tokens: 3 },
  ]);
  const expectedCost = (240 * 0.000002 + 6 * 0.000004 + (100 * 0.000002 + 3 * 0.000004)) / 0.01;
  expect(cost()).toBeCloseTo(expectedCost, 12);
});

it("does not print an unreadable Decisions response in the failure status", async () => {
  fetch.mockResolvedValueOnce({
    ok: true,
    json: async () => {
      throw new SyntaxError("SYNTHETIC RESPONSE BODY");
    },
  });

  await main();

  expect(read("evals_status.json").reason_code).toBe("judge_failed");
  expect(JSON.stringify(core.warning.mock.calls)).not.toContain("SYNTHETIC RESPONSE BODY");
});

it("keeps the successful workflow evals and their accounting when the judge fails", async () => {
  stage("evals.jsonl", '{"id":"workflow","answer":"YES"}\n');
  recordUsage(usage, model, "github-copilot");
  fetch.mockResolvedValue({ ok: false, status: 500 });
  await main();
  expect(rows()).toEqual([{ id: "workflow", answer: "YES" }]);
  expect(fs.existsSync(path.join(root, "evals_status.json"))).toBe(false);
  expect(cost()).toBeGreaterThan(0);
});

it("accounts for an unavailable credential without making a Decisions call", async () => {
  vi.stubEnv("GH_AW_DECISIONS_API_KEY", "");
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(fs.existsSync(path.join(root, "evals.jsonl"))).toBe(false);
  expect(read("evals_status.json").reason_code).toBe("judge_failed");
  expect(cost()).toBe(0);
});
