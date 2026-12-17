import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { normalizeRuntimeEvent, writeUnifiedSession } from "./unified_session.cjs";
import { normalizeUnifiedSessionEvent } from "./unified_session_payload.cjs";
import { validateSession } from "./scripts/validate_session.cjs";

const req = require;
const { estimateBaseline, persistModelConfigBaseline, projectModelConfig, recordRoutedBaseline } = req("./routing_analytics.cjs");
const fixtures = req("./fixtures/routing_analytics_runs.cjs");
const { readJsonlFile } = req("./jsonl_helpers.cjs");

const { routed, unrouted, routedClaude } = fixtures.RUNS;
const NEW_INFO_KEYS = ["engine_harness", "workflow_ref", "server_url", "model_config"];
const roots = [];

const mockCore = { debug: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn(), setFailed: vi.fn(), setOutput: vi.fn(), summary: { addRaw: vi.fn().mockReturnThis(), write: vi.fn().mockResolvedValue() } };

/**
 * Run generate_aw_info with the compiled env of the run's workflow and the
 * recorded run context, keeping its fixed /tmp/gh-aw writes in memory.
 */
async function generateAwInfo(run) {
  const recorded = fixtures.awInfo(run.id);
  const env = fixtures.compiledInfoEnv(run.workflow, recorded);
  const saved = { ...process.env };
  const files = new Map();
  const realRead = fs.readFileSync.bind(fs);
  const realExists = fs.existsSync.bind(fs);
  const realWrite = fs.writeFileSync.bind(fs);
  const realMkdir = fs.mkdirSync.bind(fs);
  const inTmp = filename => String(filename).startsWith("/tmp/gh-aw");
  const spies = [
    vi.spyOn(fs, "mkdirSync").mockImplementation((dir, ...args) => (inTmp(dir) ? undefined : realMkdir(dir, ...args))),
    vi.spyOn(fs, "writeFileSync").mockImplementation((filename, content, ...args) => (inTmp(filename) ? void files.set(String(filename), String(content)) : realWrite(filename, content, ...args))),
    vi.spyOn(fs, "existsSync").mockImplementation(filename => (inTmp(filename) ? files.has(String(filename)) : realExists(filename))),
    vi.spyOn(fs, "readFileSync").mockImplementation((filename, ...args) => {
      if (files.has(String(filename))) return files.get(String(filename));
      if (inTmp(filename)) throw Object.assign(new Error("missing"), { code: "ENOENT" });
      return realRead(filename, ...args);
    }),
  ];
  try {
    for (const key of Object.keys(process.env)) if (key.startsWith("GH_AW_") || key.startsWith("GITHUB_")) delete process.env[key];
    Object.assign(process.env, env, { GITHUB_RUN_ATTEMPT: recorded.run_attempt, GITHUB_WORKFLOW_REF: recorded.caller_workflow_ref, GITHUB_SERVER_URL: "https://github.com" });
    global.core = mockCore;
    const { main } = await import("./generate_aw_info.cjs");
    const workflowPath = `.github/workflows/${run.workflow}.lock.yml`;
    const contents = fs.readFileSync(path.resolve(__dirname, "../../..", workflowPath), "utf8");
    const githubClient = {
      rest: {
        repos: {
          getContent: vi.fn(async ({ path: requestedPath, ref }) => {
            expect(requestedPath).toBe(workflowPath);
            expect(ref).toBe(recorded.sha);
            return { data: { type: "file", path: workflowPath, encoding: "base64", content: Buffer.from(contents).toString("base64") } };
          }),
        },
      },
    };
    await main(mockCore, fixtures.runContext(recorded), githubClient);
    return JSON.parse(files.get("/tmp/gh-aw/aw_info.json"));
  } finally {
    for (const spy of spies) spy.mockRestore();
    for (const key of Object.keys(process.env)) if (!(key in saved)) delete process.env[key];
    Object.assign(process.env, saved);
  }
}

/**
 * Copy a recorded run into a collector root. With `published`, the recorded
 * runtime aw_info gains the runner-published fields and the agent-phase
 * baseline, exactly as generate_aw_info and parse_token_usage write them.
 */
async function prepareRoot(run, { published = true } = {}) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), `routing-analytics-${run.id}-`));
  roots.push(root);
  fs.cpSync(fixtures.runDir(run.id), root, { recursive: true, filter: source => path.basename(source) !== "aw_session.jsonl" });
  if (!published) return root;
  const generated = await generateAwInfo(run);
  const env = { GH_AW_TMP_DIR: root, GH_AW_PHASE: "agent", GH_AW_MODEL_ROUTING: "1", AWF_REFLECT_ENABLED: "1" };
  if (generated.model_config.routing.enabled) {
    fs.writeFileSync(path.join(root, "aw_info.json"), JSON.stringify(generated));
    // Replay the captured inventory with a selector-capable proxy, before routing replaces aw_info.model.
    const reflectData = JSON.parse(fs.readFileSync(path.join(root, "sandbox/firewall/awf-reflect.json"), "utf8"));
    reflectData.model_selector = { endpoint: "/select-model", method: "POST" };
    const fetchImpl = vi.fn(async () => Response.json({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5.5", endpoint: "/chat/completions", effort: null, selection_source: "tier_fallback" }));
    await recordRoutedBaseline({ engine: "copilot", driver: "sdk", provider: "github", env, reflectData, fetchImpl, logger: vi.fn() });
    expect(fetchImpl).toHaveBeenCalledTimes(1);
    const request = JSON.parse(fetchImpl.mock.calls[0][1].body);
    expect(request).toMatchObject({ provider: "copilot", endpoints: ["/responses", "/chat/completions"] });
    expect(request).not.toHaveProperty("objective");
    expect(request).not.toHaveProperty("candidate_models");
  }
  const recorded = fixtures.awInfo(run.id);
  const info = { ...recorded, ...Object.fromEntries(NEW_INFO_KEYS.filter(key => key in generated).map(key => [key, generated[key]])) };
  fs.writeFileSync(path.join(root, "aw_info.json"), JSON.stringify(info, null, 2));
  persistModelConfigBaseline(env);
  fs.copyFileSync(path.join(root, "aw_info.json"), path.join(root, "runtime/aw_info.json"));
  fs.rmSync(path.join(root, "aw_info.json"));
  return root;
}

function collect(root) {
  const outputPath = path.join(root, "usage/aw_session.jsonl");
  writeUnifiedSession({ rootDir: root, outputPath, warn: () => {}, admission: {}, jobDurations: {} });
  const events = [...readJsonlFile(outputPath, { strict: true })];
  expect(validateSession(fs.readFileSync(outputPath, "utf8"))).toBe(events.length);
  return events;
}

const ofType = (events, type) => events.filter(event => event.type === type);

/** The proxy token usage of one run, as the four main tuples are recorded. */
const proxyTokenUsage = id => [...readJsonlFile(path.join(fixtures.runDir(id), "sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl"), { strict: true })];
const proxyRouting = id => [...readJsonlFile(path.join(fixtures.runDir(id), "sandbox/firewall/logs/api-proxy-logs/model-routing.jsonl"), { strict: true })];
const quotedUsage = () => proxyTokenUsage(routed.id).map(record => (record.purpose === "routing_classification" ? record : { ...record, baseline_model: "claude-sonnet-5.5", baseline_ai_credits: 0.125 }));

function writeProxyLog(root, file, records, layout = "sandbox/firewall/logs") {
  const dir = path.join(root, layout, "api-proxy-logs");
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, file), records.map(record => JSON.stringify(record)).join("\n") + "\n");
}

describe("routing analytics in aw_session.jsonl", () => {
  let savedEnv;
  beforeEach(() => {
    savedEnv = { ...process.env };
    delete process.env.GH_AW_MODELS_JSON_PATH;
  });
  afterEach(() => {
    for (const root of roots.splice(0)) fs.rmSync(root, { recursive: true, force: true });
    for (const key of Object.keys(process.env)) if (!(key in savedEnv)) delete process.env[key];
    Object.assign(process.env, savedEnv);
    vi.restoreAllMocks();
  });

  it("workflow_info_records_sdk_and_cli_identity", async () => {
    for (const [run, harness] of [
      [routed, "copilot-sdk"],
      [routedClaude, "copilot-sdk"],
      [unrouted, "copilot-cli"],
    ]) {
      const recorded = fixtures.awInfo(run.id);
      const generated = await generateAwInfo(run);
      expect(generated).toMatchObject({
        engine_id: "copilot",
        engine_harness: harness,
        workflow_id: recorded.workflow_id,
        workflow_ref: recorded.workflow_id,
        workflow_call_id: recorded.workflow_call_id,
        caller_workflow_ref: recorded.caller_workflow_ref,
        run_attempt: "1",
        server_url: "https://github.com",
      });
      expect(generated.workflow_ref).toMatch(new RegExp(`^github/gh-aw/\\.github/workflows/${run.workflow}\\.lock\\.yml@refs/heads/`));

      const [info] = ofType(collect(await prepareRoot(run)), "workflow.info");
      expect(info.data).toMatchObject({
        engineId: "copilot",
        engineHarness: harness,
        workflowRef: recorded.workflow_id,
        workflowId: recorded.workflow_id,
        workflowCallId: recorded.workflow_call_id,
        callerWorkflowRef: recorded.caller_workflow_ref,
        runAttempt: "1",
        serverUrl: "https://github.com",
      });
    }
  });

  it("model_config_records_routed_compiled_policy", async () => {
    const events = collect(await prepareRoot(routed));
    expect(ofType(events, "model.resolution").some(event => event.data.role === "main")).toBe(false);
    const configs = ofType(events, "model.config");
    expect(configs).toHaveLength(1);
    expect(configs[0].provenance).toMatchObject({ component: "workflow", phase: "agent" });
    expect(configs[0].data).toEqual({
      routing: { enabled: true, goal: "cost", mode: "economy", requested: "router/economy", allowedModels: ["gpt-5.6-luna"], candidateModels: ["github-copilot/gpt-5.6-luna"] },
      models: { allowed: [], blocked: [] },
      maxAiCredits: 1000,
      maxAiCreditsSource: "default",
      baselineModel: "claude-sonnet-5.5",
    });
    // Configured policy, never the selection's resulting mode or routed model.
    expect(fixtures.awInfo(routed.id).model_routing.mode).toBe("balanced");
    expect(configs[0].data.baselineModel).not.toBe(fixtures.awInfo(routed.id).routed_model);
    // Supplied model allow/block policy is retained separately from routing candidates.
    const supplied = projectModelConfig({ routing: { enabled: true }, models: { allowed: ["github-copilot/*sonnet*"], blocked: ["openai/gpt-5*"] }, max_ai_credits: 250, max_ai_credits_source: "frontmatter" });
    expect(supplied).toEqual({ routing: { enabled: true }, models: { allowed: ["github-copilot/*sonnet*"], blocked: ["openai/gpt-5*"] }, maxAiCredits: 250, maxAiCreditsSource: "frontmatter" });
    // Native routing records its provider; Copilot routing omits it and unknown values are dropped.
    expect(projectModelConfig({ routing: { enabled: true, provider: "anthropic", candidate_models: ["claude-sonnet-5"] } })).toEqual({ routing: { enabled: true, provider: "anthropic", candidateModels: ["claude-sonnet-5"] } });
    expect(projectModelConfig({ routing: { enabled: true, provider: "copilot" } })).toEqual({ routing: { enabled: true } });
    // A router model value is recorded as requested; anything else is dropped.
    expect(projectModelConfig({ routing: { enabled: true, goal: "cost", mode: "economy", requested: "router/economy" } })).toEqual({ routing: { enabled: true, goal: "cost", mode: "economy", requested: "router/economy" } });
    expect(projectModelConfig({ routing: { enabled: true, requested: "router/fast" } })).toEqual({ routing: { enabled: true } });
    expect(projectModelConfig({ routing: { enabled: true }, baseline_model: "router/balanced" })).not.toHaveProperty("baselineModel");
  });

  function baselineRun(engine, model, selector = true) {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "baseline-"));
    roots.push(root);
    const env = { GH_AW_TMP_DIR: root, GH_AW_MODEL_ROUTING: "1", AWF_REFLECT_ENABLED: "1" };
    const reflectData = { model_selector: selector ? { endpoint: "/select-model" } : undefined, endpoints: [{ provider: "github", configured: true, models: ["claude-sonnet-5.5", "other", "router/balanced"] }] };
    fs.writeFileSync(path.join(root, "aw_info.json"), JSON.stringify({ engine_id: engine, model, model_config: { routing: { enabled: true } } }));
    fs.mkdirSync(path.join(root, "agent"));
    fs.writeFileSync(path.join(root, "agent/awf-reflect.json"), JSON.stringify(reflectData));
    return { engine, provider: "github", env, reflectData, logger: vi.fn() };
  }

  it.each([
    ["router/balanced", "", { "": ["copilot/claude-sonnet-5.5"] }],
    ["auto", "claude-sonnet-5.5", { "": ["copilot/other"] }],
    ["large", "", { large: ["copilot/claude-sonnet-*"] }],
    ["claude-sonnet-5.5", "", { "": ["copilot/other"] }],
  ])("resolves %s with runtime model '%s' before consulting the selector", async (model, runtimeModel, aliases) => {
    const run = baselineRun("copilot", model);
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify(aliases);
    const fetchImpl = vi.fn();
    await recordRoutedBaseline({ ...run, runtimeModel, fetchImpl });
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(persistModelConfigBaseline(run.env)).toBe("claude-sonnet-5.5");
  });

  it.each([
    ["copilot", "auto", { auto: ["copilot/other"] }, "", "other"],
    ["claude", "agent", { agent: ["copilot/other"] }, "", "other"],
    ["pi", "agent", { agent: ["copilot/other"] }, "", "other"],
    ["claude", "agent", { agent: ["copilot/other"] }, "claude-sonnet-5.5", "claude-sonnet-5.5"],
  ])("resolves authored %s %s and honors runtime overrides", async (engine, model, aliases, runtimeModel, expected) => {
    const run = baselineRun(engine, model);
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify(aliases);
    const infoPath = path.join(run.env.GH_AW_TMP_DIR, "aw_info.json");
    const info = JSON.parse(fs.readFileSync(infoPath, "utf8"));
    info.model_authored = true;
    fs.writeFileSync(infoPath, JSON.stringify(info));
    const fetchImpl = vi.fn();
    await recordRoutedBaseline({ ...run, runtimeModel, fetchImpl });
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(persistModelConfigBaseline(run.env)).toBe(expected);
  });

  it("uses the authored default alias instead of a synthetic Copilot auto model", async () => {
    const run = baselineRun("copilot", "auto", false);
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ "": ["copilot/other"] });
    const fetchImpl = vi.fn();
    await recordRoutedBaseline({ ...run, runtimeModel: "", fetchImpl });
    expect(fetchImpl).not.toHaveBeenCalled();
    expect(persistModelConfigBaseline(run.env)).toBe("other");
  });

  it.each([204, 409, "timeout"])("registers a pinned comparison once without losing its identity on %s", async status => {
    const run = baselineRun("copilot", "other", false);
    run.reflectData.baseline_pricing = true;
    const fetchImpl = vi.fn(async () => {
      if (status === "timeout") throw new Error("The requested model is not supported");
      return new Response(null, { status });
    });
    await recordRoutedBaseline({ ...run, fetchImpl });
    expect(fetchImpl).toHaveBeenCalledTimes(1);
    const [url, init] = fetchImpl.mock.calls[0];
    expect(String(url)).toBe("http://api-proxy:10000/baseline-pricing");
    expect(init).toMatchObject({ method: "POST", redirect: "error", signal: expect.any(AbortSignal) });
    expect(JSON.parse(init.body)).toEqual({ provider: "copilot", model: "other" });
    expect(persistModelConfigBaseline(run.env)).toBe("other");
    if (status !== 204) expect(run.logger).toHaveBeenCalledWith(expect.stringMatching(/^warning: no-routing baseline pricing unavailable/));
    expect(run.logger).not.toHaveBeenCalledWith(expect.stringContaining("not supported"));
  });

  it("keeps unavailable baseline details out of launch diagnostics", async () => {
    const run = baselineRun("claude", "missing", false);
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ missing: ["copilot/unlisted"] });
    await recordRoutedBaseline(run);
    expect(run.logger).toHaveBeenCalledWith("warning: no-routing baseline unavailable");
    expect(run.logger).not.toHaveBeenCalledWith(expect.stringContaining("requested model is not supported"));
  });

  it.each([
    ["codex", "copilot/gpt-5.4", "openai", ["gpt-5.4"]],
    ["claude", "copilot/claude-opus-5-5", "anthropic", ["claude-opus-5-5"]],
  ])("normalizes explicit %s provider overrides before catalogue resolution", async (engine, model, provider, models) => {
    const run = baselineRun(engine, model, false);
    run.provider = provider;
    run.env.GH_AW_LLM_PROVIDER_EXPLICIT = "1";
    run.reflectData.endpoints = [{ provider, configured: true, models }];
    const infoPath = path.join(run.env.GH_AW_TMP_DIR, "aw_info.json");
    const info = JSON.parse(fs.readFileSync(infoPath, "utf8"));
    info.model_config.routing.provider = provider;
    fs.writeFileSync(infoPath, JSON.stringify(info));
    fs.writeFileSync(path.join(run.env.GH_AW_TMP_DIR, "agent/awf-reflect.json"), JSON.stringify(run.reflectData));

    await recordRoutedBaseline(run);
    expect(persistModelConfigBaseline(run.env)).toBe(models[0]);
  });

  it("normalizes Claude model pins before checking the live catalogue", async () => {
    const run = baselineRun("claude", "claude-opus-5-5", false);
    run.reflectData.endpoints[0].models.push("claude-opus-5.5");
    fs.writeFileSync(path.join(run.env.GH_AW_TMP_DIR, "agent/awf-reflect.json"), JSON.stringify(run.reflectData));
    await recordRoutedBaseline(run);
    expect(persistModelConfigBaseline(run.env)).toBe("claude-opus-5.5");
  });

  it.each(["claude", "pi"])("uses the default alias rather than the display model for omitted %s model", async engine => {
    const run = baselineRun(engine, "agent", false);
    run.env.GH_AW_MODEL_ALIASES = JSON.stringify({ "": ["copilot/other"], agent: ["copilot/claude-sonnet-5.5"] });
    await recordRoutedBaseline(run);
    expect(persistModelConfigBaseline(run.env)).toBe("other");
  });

  it.each([
    ["declarative", "aider", false],
    ["no selector", "copilot", false],
    ["disabled catalogue", "codex", false],
    ["unavailable", "copilot", true],
    ["router response", "copilot", true],
    ["unlisted model", "copilot", true],
  ])("leaves routed baseline unknown for %s", async (scenario, engine, lookup) => {
    const run = baselineRun(engine, "router/balanced", scenario !== "no selector");
    const root = run.env.GH_AW_TMP_DIR;
    if (scenario === "disabled catalogue") run.env.GH_AW_MODEL_CATALOG = "false";
    const fetchImpl = vi.fn(async () =>
      Response.json(scenario === "unavailable" ? { status: "catalog_unavailable" } : { status: "selected", provider: "copilot", endpoint: "/responses", wire_model: scenario === "router response" ? "router/balanced" : "unlisted" })
    );
    await recordRoutedBaseline({ ...run, fetchImpl });
    expect(fetchImpl).toHaveBeenCalledTimes(lookup ? 1 : 0);
    expect(fs.existsSync(path.join(root, "agent/model-resolution.json"))).toBe(false);
    fs.writeFileSync(path.join(root, "agent/model-resolution.json"), JSON.stringify([{ role: "main", status: "resolved", resolved_model: "other" }]));
    expect(persistModelConfigBaseline(run.env)).toBeUndefined();
  });

  it("model_config_records_unrouted_resolved_baseline", async () => {
    const events = collect(await prepareRoot(unrouted));
    const configs = ofType(events, "model.config");
    expect(configs).toHaveLength(1);
    expect(configs[0].data.routing).toEqual({ enabled: false });
    expect(configs[0].data.baselineModel).toBe("claude-sonnet-5.5");
    expect(fixtures.awInfo(unrouted.id).requested_model).toBe("auto");
    expect(configs[0].data).toMatchObject({ maxAiCredits: 1000, maxAiCreditsSource: "default" });
    // Unrouted runs keep their configuration but omit the counterfactual estimate.
    expect(ofType(events, "model.baseline_estimate")).toEqual([]);
  });

  it("model_config_survives_selection_or_startup_failure", async () => {
    // Runner publication precedes selection: the compiled policy is already recorded.
    const compiled = JSON.parse(fixtures.compiledInfoEnv(routedClaude.workflow, fixtures.awInfo(routedClaude.id)).GH_AW_INFO_MODEL_CONFIG);
    const { allowed_models, candidate_models } = compiled.routing;
    const published = await generateAwInfo(routedClaude);
    expect(published.model_routing).toBeUndefined();
    expect(published.model_config).toEqual({
      routing: { enabled: true, goal: "cost", mode: "economy", requested: "router/economy", allowed_models, candidate_models },
      models: { allowed: [], blocked: [] },
      max_ai_credits: 1000,
      max_ai_credits_source: "default",
    });

    const events = collect(await prepareRoot(routedClaude));
    expect(ofType(events, "model.resolution").map(event => event.data)).toEqual([expect.objectContaining({ role: "mini-whoami", status: "failed", cause: "model_unavailable" })]);
    const configs = ofType(events, "model.config");
    expect(configs).toHaveLength(1);
    expect(configs[0].data).toEqual({
      routing: { enabled: true, goal: "cost", mode: "economy", requested: "router/economy", allowedModels: allowed_models, candidateModels: candidate_models },
      models: { allowed: [], blocked: [] },
      maxAiCredits: 1000,
      maxAiCreditsSource: "default",
      baselineModel: "claude-sonnet-5.5",
    });
    expect(fixtures.awInfo(routedClaude.id).model_routing.mode).toBe("unknown");
    // No main-agent inference followed selection, so the estimate is explicitly incomplete.
    const [estimate] = ofType(events, "model.baseline_estimate");
    expect(estimate.data).toMatchObject({ estimated: true, mainRequests: 0, pricedRequests: 0, complete: false });
    expect(estimate.data.aic).toBeUndefined();
  });

  it("sums only AWF quotes for attributed main requests", async () => {
    const root = await prepareRoot(routed);
    const tokenUsage = quotedUsage();
    writeProxyLog(root, "token-usage.jsonl", tokenUsage);
    const events = collect(root);
    const estimates = ofType(events, "model.baseline_estimate");
    expect(estimates).toHaveLength(1);
    expect(estimates[0].provenance).toMatchObject({ component: "collector", phase: "conclusion" });

    expect(estimates[0].data).toEqual({ estimated: true, baselineModel: "claude-sonnet-5.5", aic: 0.5, mainRequests: 4, pricedRequests: 4, unpricedRequests: 0, unattributedRequests: 0, complete: true });

    // Sub-agent, classifier and detection usage are present but excluded.
    const usage = ofType(events, "firewall.token_usage");
    expect(usage.filter(event => event.provenance.phase === "detection")).toHaveLength(2);
    expect(usage.filter(event => event.provenance.phase === "agent")).toHaveLength(6);
    // Replicated proxy copies of the same request are counted once.
    const config = ofType(events, "model.config")[0].data;
    const doubled = estimateBaseline({ config, subAgentModels: fixtures.awInfo(routed.id).sub_agent_models, tokenUsage: [...tokenUsage, ...tokenUsage], routing: proxyRouting(routed.id) });
    expect(doubled).toEqual(estimates[0].data);
  });

  // Sanitized main request IDs, token counts and actual credits from runs 49851918755,
  // 49851913996 and 49851903459. Only the comparison quotes are synthetic.
  it.each([
    [
      "copilot",
      "gpt-5.6-luna",
      "gpt-6.2-sol",
      [
        ["f68ec1d5-410c-4758-a707-21c4150bdabf", 17594, 307, 0, 0, 0.38872],
        ["5f85e72c-010b-49aa-be87-c8360e9d2c12", 18109, 330, 17591, 0, 0.085142],
        ["d6d2fcd2-210d-42e8-9947-cf4c8bf182ef", 20139, 273, 18106, 0, 0.109632],
        ["d5534b13-ac25-44c7-ab04-e4581312e574", 20756, 59, 20136, 0, 0.059752],
      ],
    ],
    [
      "openai",
      "gpt-5.6-luna",
      "gpt-6.1-sol",
      [
        ["23ee2a5d-2e93-489c-ab8f-b90d539abab5", 10208, 344, 0, 0, 0.24544],
        ["ee9a5d9f-5876-4994-8a7a-5193ef0fe18d", 14176, 352, 10205, 0, 0.14207],
        ["943b43f8-b9bc-422a-a137-d02b4eb5a8fc", 16505, 672, 14173, 0, 0.155626],
        ["5dec0b98-d413-4db3-beb7-28e6ab06a015", 17230, 81, 16502, 0, 0.057284],
      ],
    ],
    [
      "anthropic",
      "claude-sonnet-5",
      "claude-sonnet-5-5",
      [
        ["9bb7dac0-6007-489a-b112-6fc02c9aa2da", 2, 65, 0, 20062, 5.0809],
        ["ff304bce-a197-466c-a042-c5e3770dd2a3", 2, 153, 20062, 71, 0.57239],
        ["ced9ade4-dde3-4ce3-a064-48cccd2e6e62", 2, 5, 20133, 186, 0.45456],
      ],
    ],
  ])("replays %s after proxy shutdown with and without baseline quotes", (provider, model, baselineModel, rows) => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "baseline-replay-"));
    roots.push(root);
    const routing = { enabled: true, ...(provider !== "copilot" ? { provider } : {}) };
    fs.mkdirSync(path.join(root, "runtime"));
    fs.writeFileSync(path.join(root, "runtime/aw_info.json"), JSON.stringify({ model_config: { routing, baseline_model: baselineModel } }));
    const records = rows.map(([request_id, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, ai_credits_this_response]) => ({
      event: "token_usage",
      provider,
      model,
      request_id,
      input_tokens,
      output_tokens,
      cache_read_tokens,
      cache_write_tokens,
      ai_credits_this_response,
    }));
    writeProxyLog(
      root,
      "model-routing.jsonl",
      records.map(({ request_id }) => ({ event: "model_routing", stage: "request", request_id, provider, requested_model: model, routed: "as_selected" })),
      "sandbox/firewall/audit"
    );
    const replay = usage => {
      writeProxyLog(root, "token-usage.jsonl", usage, "sandbox/firewall/audit");
      const events = collect(root);
      expect(ofType(events, "model.config").map(event => event.data.baselineModel)).toEqual([baselineModel]);
      const estimates = ofType(events, "model.baseline_estimate");
      expect(estimates).toHaveLength(1);
      return { estimate: estimates[0].data, projected: ofType(events, "firewall.token_usage").map(event => event.data) };
    };
    const old = replay(records);
    expect(old.estimate).toMatchObject({ complete: false, pricedRequests: 0, unpricedRequests: rows.length });
    expect(old.estimate).not.toHaveProperty("aic");
    const priced = records.map((record, i) => ({ ...record, baseline_model: baselineModel, baseline_ai_credits: i / 10 }));
    const { estimate, projected } = replay(priced);
    expect(estimate).toEqual({ estimated: true, baselineModel, aic: rows.length === 4 ? 0.6 : 0.3, mainRequests: rows.length, pricedRequests: rows.length, unpricedRequests: 0, unattributedRequests: 0, complete: true });
    expect(projected).toEqual(old.projected.map((data, i) => ({ ...data, baselineModel, baselineAic: i / 10 })));
    expect(projected.map(row => [row.requestId, row.aic])).toEqual(rows.map(row => [row[0], row[5]]));
    expect(replay([records[0], ...priced.slice(1)]).estimate).toMatchObject({ complete: false, pricedRequests: rows.length - 1, unpricedRequests: 1 });
    expect(replay(priced.map(record => ({ ...record, baseline_ai_credits: 0 }))).estimate).toMatchObject({ complete: true, aic: 0 });
  });

  it("rejects unprotected prices and routes without losing actual usage", async () => {
    const root = await prepareRoot(routed);
    const untrusted = "sandbox/firewall-audit-logs";
    writeProxyLog(root, "token-usage.jsonl", quotedUsage(), untrusted);
    writeProxyLog(root, "model-routing.jsonl", proxyRouting(routed.id), untrusted);
    const dir = path.join(root, "sandbox/firewall/logs/api-proxy-logs");
    fs.renameSync(path.join(dir, "token-usage.jsonl"), path.join(dir, "original.jsonl"));
    const events = collect(root);
    expect(ofType(events, "firewall.token_usage").some(event => event.data.aic > 0)).toBe(true);
    expect(ofType(events, "firewall.token_usage").some(event => "baselineAic" in event.data)).toBe(false);
    expect(ofType(events, "model.baseline_estimate")[0].data).toMatchObject({ complete: false, pricedRequests: 0 });
    writeProxyLog(root, "token-usage.jsonl", quotedUsage());
    fs.renameSync(path.join(dir, "model-routing.jsonl"), path.join(dir, "original-routing.jsonl"));
    expect(ofType(collect(root), "model.baseline_estimate")[0].data).toMatchObject({ complete: false, mainRequests: 0, unattributedRequests: 5 });
  });

  it("baseline_estimate_reports_unknown_pricing_and_coverage", () => {
    const info = fixtures.awInfo(routed.id);
    const tokenUsage = quotedUsage();
    const routing = proxyRouting(routed.id);
    const base = { routing: { enabled: true }, baselineModel: "claude-sonnet-5.5" };
    const estimate = config => estimateBaseline({ config, subAgentModels: info.sub_agent_models, tokenUsage, routing });

    // Unknown baseline pricing is unpriced, never a complete zero.
    const unknown = estimate({ ...base, baselineModel: "no-such-model-for-pricing" });
    expect(unknown).toEqual({ estimated: true, baselineModel: "no-such-model-for-pricing", mainRequests: 4, pricedRequests: 0, unpricedRequests: 4, unattributedRequests: 0, complete: false });
    const unpriced = estimate({ ...base, baselineModel: "unpriced" });
    expect(unpriced).toMatchObject({ complete: false, unpricedRequests: 4 });
    expect(unpriced).not.toHaveProperty("aic");
    // An unknown baseline model is unpriced and incomplete.
    expect(estimate({ routing: { enabled: true } })).toMatchObject({ mainRequests: 4, pricedRequests: 0, unpricedRequests: 4, complete: false });
    expect(estimate({ routing: { enabled: true } }).aic).toBeUndefined();

    // A request with unknown token counts is unpriced; the priced subtotal is incomplete.
    const partial = estimateBaseline({ config: base, subAgentModels: info.sub_agent_models, tokenUsage: tokenUsage.map(record => (record.request_id.startsWith("962c7fa8") ? { ...record, output_tokens: "n/a" } : record)), routing });
    expect(partial).toMatchObject({ mainRequests: 4, pricedRequests: 3, unpricedRequests: 1, complete: false });
    expect(partial.aic).toBeGreaterThan(0);
    const first = tokenUsage.find(record => record.request_id.startsWith("962c7fa8"));
    for (const change of [{ provider: "openai" }, { baseline_model: "other" }, { baseline_ai_credits: 1 }, { baseline_ai_credits: -1 }, { baseline_ai_credits: Infinity }, { baseline_ai_credits: null }, { input_tokens: null }]) {
      const conflicting = estimateBaseline({ config: base, subAgentModels: info.sub_agent_models, routing, tokenUsage: [{ ...first, ...change }, ...tokenUsage] });
      expect(conflicting).toMatchObject({ mainRequests: 4, pricedRequests: 3, unpricedRequests: 1, complete: false, aic: 0.375 });
    }

    // Requests without proxy request attribution are not silently included.
    const ambiguous = estimateBaseline({ config: base, subAgentModels: info.sub_agent_models, tokenUsage, routing: routing.filter(record => !String(record.request_id).startsWith("786666b6")) });
    expect(ambiguous).toMatchObject({ mainRequests: 3, pricedRequests: 3, unattributedRequests: 1, complete: false });
    // An as_selected request matching a declared sub-agent is ambiguous, not main.
    const declared = estimateBaseline({ config: base, subAgentModels: [{ model: "gpt-5.6-luna", patterns: ["github-copilot/gpt-5.6-luna"] }], tokenUsage, routing });
    expect(declared).toMatchObject({ mainRequests: 0, unattributedRequests: 5, complete: false });

    // Unrouted (or unknown routing) runs omit the estimate.
    expect(estimate({ routing: { enabled: false }, baselineModel: "claude-sonnet-5.5" })).toBeUndefined();
    expect(estimate(undefined)).toBeUndefined();
  });

  it("upstream_error_preserves_identifiers_without_payloads", () => {
    const records = [...readJsonlFile(path.join(fixtures.DIR, "awf-10211/upstream-errors.jsonl"), { strict: true })];
    const projected = records.map(record => normalizeUnifiedSessionEvent(normalizeRuntimeEvent("firewall", record), "agent"));
    expect(projected.map(event => event.type)).toEqual(Array(4).fill("firewall.upstream_error"));
    expect(projected.map(event => event.data)).toEqual([
      { requestId: "req-1", provider: "copilot", model: "claude-haiku-4.5", httpStatus: 400, errorCode: "invalid_reasoning_effort" },
      { requestId: "req-2", provider: "copilot", model: "gpt-5.6-luna", httpStatus: 400, errorCode: "c", errorType: "t", errorParam: "p" },
      { requestId: "req-3", provider: "copilot", model: "claude-haiku-4.5", httpStatus: 400, errorType: "overloaded_error" },
      { requestId: "req-4", provider: "copilot", model: "claude-haiku-4.5", httpStatus: 400 },
    ]);
    const serialized = JSON.stringify(projected);
    for (const fragment of ["response_body", "responseBody", "response_headers", "content-type", "output_config", "does not support", "The requested model", '"m"']) {
      expect(serialized).not.toContain(fragment);
    }
    // Non-identifier codes are dropped rather than copied.
    const invalid = normalizeUnifiedSessionEvent(normalizeRuntimeEvent("firewall", { ...records[0], error_code: "bad code with spaces" }), "agent");
    expect(invalid.data.errorCode).toBeUndefined();
  });

  it("failed_request_preserves_error_source", () => {
    const records = [...readJsonlFile(path.join(fixtures.DIR, "awf-10211/model-routing.jsonl"), { strict: true })];
    const projected = records.map(record => normalizeUnifiedSessionEvent(normalizeRuntimeEvent("firewall", record), "agent"));
    expect(projected.map(event => event.type)).toEqual(["firewall.model_routing", "firewall.model_routing"]);
    expect(projected[0].data).toMatchObject({ stage: "request", requestId: "local-req-5", outcome: "failed", status: 400, errorCode: "invalid_reasoning_effort", errorSource: "upstream" });
    expect(projected[0].data).not.toHaveProperty("errorType");
    expect(projected[1].data).toMatchObject({ stage: "request", requestId: "request-1", outcome: "failed", status: 400, errorCode: "unsupported_reasoning_effort", errorType: "invalid_request_error", errorSource: "awf" });
    const invalid = normalizeUnifiedSessionEvent(normalizeRuntimeEvent("firewall", { ...records[1], error_source: "agent", error_type: "free form text" }), "agent");
    expect(invalid.data).not.toHaveProperty("errorSource");
    expect(invalid.data).not.toHaveProperty("errorType");
  });

  it("older_sessions_keep_missing_routing_data_unknown", async () => {
    for (const run of [routed, unrouted, routedClaude]) {
      const recorded = fixtures.session(run.id);
      const content = fs.readFileSync(path.join(fixtures.runDir(run.id), "aw_session.jsonl"), "utf8");
      expect(validateSession(content)).toBe(recorded.length);
      const [info] = ofType(recorded, "workflow.info");
      expect(info.data).toMatchObject({ engineId: "copilot", runAttempt: "1" });
      for (const key of ["engineHarness", "workflowRef", "serverUrl"]) expect(info.data).not.toHaveProperty(key);
      expect(ofType(recorded, "model.config")).toEqual([]);
      expect(ofType(recorded, "model.baseline_estimate")).toEqual([]);

      // Re-collecting the unmodified older artifacts invents no routing metadata.
      const events = collect(await prepareRoot(run, { published: false }));
      const [collected] = ofType(events, "workflow.info");
      for (const key of ["engineHarness", "workflowRef", "serverUrl"]) expect(collected.data).not.toHaveProperty(key);
      expect(ofType(events, "model.config")).toEqual([]);
      expect(ofType(events, "model.baseline_estimate")).toEqual([]);
    }
  });
});
