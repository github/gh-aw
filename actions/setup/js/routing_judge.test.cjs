import { afterEach, beforeEach, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const { main } = require("./routing_judge.cjs");
const { sumCoveredComponents } = require("./daily_aic_component_coverage.cjs");
const { recordUsage, writeEvalsExecutionEvidence, classifyJudgeExecution, writeNotEvaluatedStatus } = require("./run_evals.cjs");
const { useModelOverrides } = require("./fixtures/model_overrides.cjs");
const usage = { input_tokens: 100, output_tokens: 3 };
const model = "gpt-6-luna";
const timestamp = "2026-12-02T18:00:00Z";
let root, fetch, getContent, restoreModels;

const stage = (file, value) => fs.writeFileSync(path.join(root, file), typeof value === "string" ? value : JSON.stringify(value));
const read = file => JSON.parse(fs.readFileSync(path.join(root, file), "utf8"));
const rows = () => fs.readFileSync(path.join(root, "evals.jsonl"), "utf8").trim().split("\n").map(JSON.parse);
function response() {
  const { questions } = JSON.parse(fetch.mock.lastCall[1].body);
  return { ok: true, json: async () => ({ model, usage, answers: [{ name: questions[0].name, type: "choice", choice: "NO" }] }) };
}

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "routing-judge-"));
  for (const dir of ["aw-prompts", "agent", "evals"]) fs.mkdirSync(path.join(root, dir));
  for (const method of ["readFileSync", "writeFileSync", "appendFileSync", "existsSync", "rmSync"]) {
    const original = fs[method];
    vi.spyOn(fs, method).mockImplementation((file, ...args) => original(typeof file === "string" && file.startsWith("/tmp/gh-aw/") ? path.join(root, file.slice("/tmp/gh-aw/".length)) : file, ...args));
  }
  restoreModels = useModelOverrides({ "github-copilot": { models: { [model]: { cost: { input: "0.000002", output: "0.000004" } } } } });
  stage("agent_execution.json", { state: "started" });
  stage("evals/execution.json", { version: 1, component: "evals", state: "not_started", run_id: 123, run_attempt: 1 });
  stage("aw-prompts/prompt.txt", "<system>framework instructions</system>\nSummarize Alpha.Model-2 and Alpha.Model.");
  stage("agent_output.json", '{"proposal":"ALPHA.MODEL"}');
  stage("agent/awf-routing-outcome.json", { wire_model: "ALPHA.MODEL-2" });
  stage("agent-errors.jsonl", { type: "agent.execution", data: { categories: ["invocation_cap_exceeded", "UNTRUSTED DIAGNOSTIC"], errorTypes: [], errorCodes: [] } });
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
      errors: ["model_policy_violation", "UNTRUSTED HISTORY DIAGNOSTIC"],
    },
    { number: 31, generation: "previous", pair: "copilot/forgotten@high", outcome: "success", counted: true },
  ];
  getContent = vi.fn(async () => ({ data: { content: Buffer.from(history.map(row => JSON.stringify(row)).join("\n")).toString("base64"), encoding: "base64" } }));
  fetch = vi.fn(response);
  vi.stubGlobal("fetch", fetch);
  vi.stubGlobal("github", { rest: { repos: { getContent } } });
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

function cost() {
  const usageFile = path.join(root, "evals_token_usage.jsonl");
  if (fs.existsSync(usageFile)) fs.copyFileSync(usageFile, path.join(root, "evals/token_usage.jsonl"));
  const statusFile = path.join(root, "evals_status.json");
  if (fs.existsSync(statusFile)) fs.copyFileSync(statusFile, path.join(root, "evals/evals_status.json"));
  const jobs = new Map([["evals", { id: 2, conclusion: "success", run_attempt: 1, started_at: timestamp, completed_at: timestamp }]]);
  return sumCoveredComponents(root, jobs, Date.parse(timestamp), [], "usage", 1, 123);
}

const inputs = () => fetch.mock.calls.map(([_url, { body }]) => JSON.parse(JSON.parse(body).input[1].content));

it("sends separate bounded, model-blind and pseudonymized requests and bills both", async () => {
  await main();

  expect(fetch).toHaveBeenCalledTimes(2);
  expect(fetch.mock.calls.map(([url, { body }]) => [url, JSON.parse(body).questions.map(q => q.name)])).toEqual([
    ["https://example.invalid/v1/decisions", ["routing_quality"]],
    ["https://example.invalid/v1/decisions", ["routing_environment"]],
  ]);
  expect(getContent).toHaveBeenCalledExactlyOnceWith({ owner: "octo", repo: "example", ref: "memory/adaptive-routing/triage", path: "runs.jsonl" });
  const [quality, environment] = inputs();
  expect(quality).toEqual({ instructions: expect.stringContaining("Summarize the model and the model."), proposed_outputs: '{"proposal":"the model"}' });
  expect(quality.instructions).not.toContain("framework instructions");
  expect(environment).toMatchObject({
    instructions: expect.stringContaining("Summarize Model B and Model A."),
    agent_job_result: "failure",
    this_run_model: "Model B",
    error_categories: ["invocation_cap_exceeded"],
    log_tail: expect.stringMatching(/stopped Model B$/),
  });
  expect(environment.log_tail.length).toBeLessThanOrEqual(16000);
  expect(environment.log_tail).not.toContain("line that should be dropped");
  expect(environment.recent_runs).toHaveLength(20);
  expect(environment.recent_runs[0]).toMatchObject({ number: 11, pair: "Model A@low" });
  expect(environment.recent_runs.at(-1)).toEqual({ number: 30, pair: "Model B@high", outcome: "failure", counted: true, note: "Model B", errors: ["model_policy_violation"] });
  expect(JSON.stringify(environment)).not.toMatch(/SECRET PRIOR|Alpha\.Model|forgotten|UNTRUSTED/i);
  expect(rows()).toMatchObject([
    { id: "routing_quality", answer: "NO", model, runid: "123" },
    { id: "routing_environment", answer: "NO", model, runid: "123" },
  ]);
  expect(fs.readFileSync(path.join(root, "evals.jsonl"), "utf8")).not.toMatch(/Summarize|SECRET PRIOR|stopped Model/);
  expect(cost()).toBeCloseTo((2 * (100 * 0.000002 + 3 * 0.000004)) / 0.01, 12);
  expect(read("evals_token_usage.jsonl").input_tokens).toBe(200);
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

it("does not send fallback-only evidence when the current model cannot be anonymized", async () => {
  fs.rmSync(path.join(root, "agent/awf-routing-outcome.json"));
  fs.rmSync(path.join(root, "aw-prompts/prompt.txt"));
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  expect(core.warning).toHaveBeenCalledWith(expect.stringContaining("current model identity is unavailable"));
  expect(read("evals/execution.json").state).toBe("not_started");
  expect(cost()).toBe(0);
});

it("pseudonymizes model names before clipping the evidence", async () => {
  stage("aw-prompts/prompt.txt", "x".repeat(19_990) + "Alpha.Model-2");
  stage("agent_output.json", "x".repeat(19_990) + "Alpha.Model-2");
  stage("agent-stdio.log", "Alpha.Model-2" + "x".repeat(15_995));

  await main();

  const [quality, environment] = inputs();
  expect(quality.instructions).toBe("x".repeat(19_990) + "the model");
  expect(quality.proposed_outputs).toBe(quality.instructions);
  expect(environment.instructions).toBe("x".repeat(19_990) + "Model B");
  expect(environment.log_tail).toBe(("Model B" + "x".repeat(15_995)).slice(-16_000));
});

it("does not ask when workflow evals already marked the job not evaluated", async () => {
  const evidence = writeEvalsExecutionEvidence("started");
  writeNotEvaluatedStatus({ model, runID: evidence.run_id, runAttempt: evidence.run_attempt, ...classifyJudgeExecution("failure", evidence) });
  const marker = read("evals_status.json");
  await main();
  expect(fetch).not.toHaveBeenCalled();
  expect(getContent).not.toHaveBeenCalled();
  expect(read("evals_status.json")).toEqual(marker);
  expect(cost()).toBe(0);
});

it("uses no history on 404 and records a refusal but not a missing answer", async () => {
  getContent.mockRejectedValueOnce({ status: 404 });
  fetch.mockResolvedValueOnce({ ok: true, json: async () => ({ model, usage, answers: [{ name: "routing_quality", type: "refusal" }] }) }).mockResolvedValueOnce({ ok: true, json: async () => ({ model, usage, answers: [] }) });
  await main();
  expect(getContent).toHaveBeenCalledTimes(1);
  expect(inputs()[1]).toMatchObject({ recent_runs: [], this_run_model: "Model A" });
  expect(rows()).toMatchObject([{ id: "routing_quality", answer: "UNKNOWN" }]);
  expect(read("evals_token_usage.jsonl").input_tokens).toBe(200);
  expect(fs.existsSync(path.join(root, "evals_status.json"))).toBe(false);
  expect(cost()).toBeGreaterThan(0);
});

it("keeps only the recorded usage when one response body is unreadable", async () => {
  fetch.mockResolvedValueOnce({
    ok: true,
    json: async () => {
      throw new SyntaxError("SYNTHETIC RESPONSE BODY");
    },
  });
  await main();
  expect(rows()).toMatchObject([{ id: "routing_environment", answer: "NO" }]);
  expect(read("evals_token_usage.jsonl")).toMatchObject({ input_tokens: usage.input_tokens, output_tokens: usage.output_tokens });
  expect(JSON.stringify(core.warning.mock.calls)).not.toContain("SYNTHETIC RESPONSE BODY");
});

it.each([
  [500, {}, "judge_failed", "failure", "started"],
  [422, { error: { code: "model_not_available" } }, "model_unavailable", "success", "model_unavailable"],
])("records the existing no-answer status for HTTP %s when nothing was recorded", async (status, body, reason, outcome, state) => {
  fetch.mockResolvedValue({ ok: false, status, json: async () => body });
  await main();
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(fs.existsSync(path.join(root, "evals.jsonl"))).toBe(false);
  expect(read("evals_status.json")).toMatchObject({ status: "not_evaluated", reason_code: reason, execution_outcome: outcome, execution_state: state });
  expect(read("evals/execution.json").state).toBe(state);
  expect(cost()).toBe(0);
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
