import { afterAll, afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import fs from "fs";
import os from "os";
import path from "path";

// awf_reflect.cjs computes its default reflect-output path once at module load time from
// RUNNER_TEMP, so point it at a scratch directory before importing to avoid writing to (and
// polluting) the shared os.tmpdir() awf-reflect.json used by other test files. Restore the
// original value in afterAll since process.env is a real Node global shared by every test
// file that ends up running in the same worker process.
const originalRunnerTemp = process.env.RUNNER_TEMP;
const scratchRunnerTemp = fs.mkdtempSync(path.join(os.tmpdir(), "pi-models-json-runner-temp-"));
process.env.RUNNER_TEMP = scratchRunnerTemp;

const piModelsJson = await import("./pi_models_json.cjs");
const { preparePiRuntime } = await import("./pi_runtime.cjs");
const { writeUnifiedSession } = await import("./unified_session.cjs");
const { prepareMarkdownFixtures } = await import("../../../scripts/markdown_metadata_test_adapter.cjs");
const loadSDK = async () => ({ ModelRuntime: { create: async () => ({ getModel: () => undefined }) } });
const { resolveProviderEndpointFromReflect } = await import("./awf_reflect.cjs");
const { MODEL_NOT_SUPPORTED_PATTERN } = await import("./agent_error_patterns.cjs");
const reflectFixtures = await import("./fixtures/model_resolution_reflect.cjs");

function writeAgentFixture(file, metadata, body) {
  const content = `---\n${JSON.stringify(metadata)}\n---\n${body}`;
  prepareMarkdownFixtures(content);
  fs.writeFileSync(file, content);
}

afterAll(() => {
  if (originalRunnerTemp === undefined) {
    delete process.env.RUNNER_TEMP;
  } else {
    process.env.RUNNER_TEMP = originalRunnerTemp;
  }
  fs.rmSync(scratchRunnerTemp, { recursive: true, force: true });
});

describe("pi_models_json.cjs", () => {
  let originalEnv;
  let stderrOutput;
  let tmpDir;

  beforeEach(() => {
    originalEnv = { ...process.env };
    stderrOutput = [];
    vi.spyOn(process.stderr, "write").mockImplementation(msg => {
      stderrOutput.push(String(msg));
      return true;
    });
    tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-models-json-test-"));
    process.env.GH_AW_TMP_DIR = tmpDir;
    process.env.GH_AW_PI_MODEL_FILE = path.join(tmpDir, "pi-model");
    process.env.GH_AW_AWF_CONFIG_PATH = path.join(tmpDir, "awf-config.json");
    delete process.env.GH_AW_PI_MODEL;
  });

  afterEach(() => {
    process.env = originalEnv;
    fs.rmSync(tmpDir, { recursive: true, force: true });
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  describe("resolveGatewayBaseUrl", () => {
    it("falls back to the compile-time port when no reflect data is available", () => {
      const result = piModelsJson.resolveGatewayBaseUrl({
        provider: "openai",
        fallbackPort: 10000,
        reflectData: null,
        logger: () => {},
      });
      expect(result).toEqual({ baseUrl: "http://api-proxy:10000", source: "fallback" });
    });

    it("prefers the live baseUrl reported by /reflect when a matching endpoint is configured", () => {
      const reflectData = { endpoints: [{ provider: "openai", configured: true, port: 10000, base_url: "http://api-proxy:10000" }] };
      // Sanity-check the real resolver agrees the fixture resolves to the live port before
      // exercising resolveGatewayBaseUrl(), which delegates to it.
      expect(resolveProviderEndpointFromReflect({ provider: "openai", reflectData, logger: () => {} }).baseUrl).toBe("http://api-proxy:10000");

      const result = piModelsJson.resolveGatewayBaseUrl({
        provider: "openai",
        fallbackPort: 10001,
        reflectData,
        logger: () => {},
      });
      expect(result).toEqual({ baseUrl: "http://api-proxy:10000", source: "reflect" });
    });

    it("falls back to the compile-time port when /reflect has no matching configured endpoint", () => {
      const result = piModelsJson.resolveGatewayBaseUrl({
        provider: "anthropic",
        fallbackPort: 10001,
        reflectData: { endpoints: [] },
        logger: () => {},
      });
      expect(result).toEqual({ baseUrl: "http://api-proxy:10001", source: "fallback" });
    });

    it("falls back to the compile-time port when /reflect only has another provider configured", () => {
      const result = piModelsJson.resolveGatewayBaseUrl({
        provider: "openai",
        fallbackPort: 10000,
        reflectData: { endpoints: [{ provider: "anthropic", configured: true, port: 10001, base_url: "http://api-proxy:10001" }] },
        logger: () => {},
      });
      expect(result).toEqual({ baseUrl: "http://api-proxy:10000", source: "fallback" });
    });
  });

  describe("AWF model routing", () => {
    it.each([
      { price: 0.5, expected: 100000 },
      { price: 0.5, expected: 100000, suffix: "?effort=low" },
      { price: 0.1, expected: 200000 },
      { price: 0.5, configured: 120000, expected: 120000 },
      { price: 0.5, configured: 120000, window: "90000", expected: 90000 },
    ])("uses the selected model price unless overridden: %j", async ({ price, configured, window, expected, suffix = "" }) => {
      const id = "claude-haiku-5.5";
      Object.assign(process.env, {
        GH_AW_MODEL_ROUTING: suffix ? "" : "1",
        GH_AW_PI_MODEL: suffix ? `copilot/${id}${suffix}` : "",
        AWF_REFLECT_ENABLED: "1",
        GH_AW_PI_GATEWAY_SECRET_ENV: "COPILOT_GITHUB_TOKEN",
        GH_AW_PI_GATEWAY_FALLBACK_PORT: "10002",
        PI_CODING_AGENT_DIR: tmpDir,
        GH_AW_PI_MODEL_ROUTING_MODEL_FILE: path.join(tmpDir, "routed-model"),
        GH_AW_PI_CONFIG: JSON.stringify({ model: { contextWindow: configured } }),
        GH_AW_PI_CONTEXT_WINDOW: window || "",
      });
      const reflectData = {
        models_fetch_complete: true,
        endpoints: [
          {
            provider: "copilot",
            configured: true,
            port: 10002,
            models: [id],
            routing_models: [{ model_id: id, candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] }],
            model_metadata: [{ id, pricing: { default: { input: 0.1, threshold: 100000 }, long_context: { input: price } } }],
          },
        ],
        routing: { status: "selected", selection: { provider: "github", wire_model: id, endpoint: "/v1/messages" } },
      };
      await piModelsJson.main({
        loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => ({ api: "anthropic-messages", contextWindow: 200000 }) }) } }),
        fetchReflect: async () => ({ ok: true, reflectData }),
      });
      const [model] = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
      expect(model.contextWindow).toBe(expected);
      const { default: provider } = await import("./pi_provider.cjs");
      provider({ registerProvider: vi.fn(), on: vi.fn() });
      const { parsePiLog } = await import("./parse_pi_log.cjs");
      const events = parsePiLog([...stderrOutput, '{"type":"session","version":3,"id":"test"}'].join("\n")).logEntries;
      const messages = events.filter(event => event.type === "session.info").map(event => event.data.message);
      expect(messages).toEqual(expected === 100000 ? ["compaction_ceilings: copilot/claude-haiku-5.5=100000"] : []);
    });

    it.each([
      { args: ["--model", "gpt-5.4"], selections: 0 },
      { args: ["--thinking=high"], selections: 1 },
    ])("uses $args only for the no-routing baseline", async ({ args, selections }) => {
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE = path.join(tmpDir, "routed-model");
      process.env.GH_AW_PI_BASELINE_ARGS = JSON.stringify(args);
      fs.writeFileSync(path.join(tmpDir, "aw_info.json"), JSON.stringify({ engine_id: "pi", model: "router/balanced", model_config: { routing: { enabled: true } } }));
      fs.writeFileSync(process.env.GH_AW_AWF_CONFIG_PATH, JSON.stringify({ apiProxy: { routing: { endpoints: ["/responses"] } } }));
      const reflectData = {
        models_fetch_complete: true,
        baseline_pricing: true,
        model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
        endpoints: [
          {
            provider: "copilot",
            configured: true,
            port: 10002,
            models: ["gpt-5.4", "gpt-5.6-sol"],
            routing_models: [{ model_id: "gpt-5.6-sol", candidate_metadata_complete: true, supported_endpoints: ["/responses"] }],
          },
        ],
        routing: { status: "selected", selection: { provider: "github", wire_model: "gpt-5.6-sol", effort: "none", endpoint: "/responses" } },
      };
      const fetchSelectModel = vi.fn(async url =>
        new URL(url).pathname === "/baseline-pricing"
          ? new Response(null, { status: 204 })
          : Response.json({ status: "selected", provider: "copilot", wire_model: "gpt-5.4", endpoint: "/responses", effort: "high", tier: "standard", selection_source: "tier_fallback" })
      );
      await piModelsJson.main({ loadSDK, piSupportsMax: false, fetchReflect: async () => ({ ok: true, reflectData }), fetchSelectModel });
      expect(fetchSelectModel).toHaveBeenCalledTimes(selections + 1);
      if (selections) expect(JSON.parse(fetchSelectModel.mock.calls[0][1].body)).toMatchObject({ effort_override: "high" });
      expect(JSON.parse(fetchSelectModel.mock.calls[selections][1].body)).toEqual({ provider: "copilot", model: "gpt-5.4" });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "model-baseline.json"), "utf8")).model).toBe("gpt-5.4");
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "model-routing-selection.json"), "utf8"))).toMatchObject({ wire_model: "gpt-5.6-sol", mapped_effort: "off" });
    });

    it.each([
      { args: ["--model", "gpt-5.4"], aliases: {}, baseline: "gpt-5.4" },
      { args: [], aliases: { "": ["copilot/gpt-5.4"] }, baseline: "gpt-5.4" },
      { args: [], aliases: {}, baseline: null },
    ])("resolves non-legacy baseline without a model selector: $args $aliases", async ({ args, aliases, baseline }) => {
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE = path.join(tmpDir, "routed-model");
      process.env.GH_AW_PI_BASELINE_ARGS = JSON.stringify(args);
      process.env.GH_AW_PI_MODEL_ALIASES = JSON.stringify(aliases);
      fs.writeFileSync(path.join(tmpDir, "aw_info.json"), JSON.stringify({ engine_id: "pi", model: "router/balanced", model_config: { routing: { enabled: true } } }));
      fs.writeFileSync(process.env.GH_AW_AWF_CONFIG_PATH, JSON.stringify({ apiProxy: { routing: { endpoints: ["/responses"] } } }));
      const reflectData = {
        endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.4", "gpt-5.6-sol"], routing_models: [{ model_id: "gpt-5.6-sol", candidate_metadata_complete: true, supported_endpoints: ["/responses"] }] }],
        routing: { status: "selected", selection: { provider: "github", wire_model: "gpt-5.6-sol", effort: "none", endpoint: "/responses" } },
      };
      const fetchSelectModel = vi.fn();
      await piModelsJson.main({ loadSDK, piSupportsMax: false, fetchReflect: async () => ({ ok: true, reflectData }), fetchSelectModel });
      expect(fetchSelectModel).not.toHaveBeenCalled();
      const baselinePath = path.join(tmpDir, "model-baseline.json");
      expect(fs.existsSync(baselinePath)).toBe(baseline !== null);
      if (baseline) expect(JSON.parse(fs.readFileSync(baselinePath, "utf8")).model).toBe(baseline);
    });

    it.each(["/v1/messages", "/responses", "/chat/completions"])("preserves AWF's selected endpoint %s for catalog API resolution", endpoint => {
      const result = piModelsJson.resolvePiModelRouting({
        endpoints: [{ provider: "github", configured: true, models: ["routed-model"] }],
        routing: {
          status: "selected",
          selection: { provider: "github", model: "github-copilot/routed-model", wire_model: "routed-model", effort: "none", endpoint },
        },
      });
      expect(result.error).toBeNull();
      expect(result.selection).toMatchObject({ wire_model: "routed-model", endpoint, selected_endpoint: endpoint, mapped_effort: "off" });
    });

    it.each([
      [null, "required model-routing selection"],
      [{ routing: { status: "pending" } }, "pending"],
      [
        { endpoints: [{ provider: "github", configured: true, models: ["other"] }], routing: { status: "selected", selection: { provider: "github", wire_model: "routed-model", effort: "high", endpoint: "/responses" } } },
        "unavailable Copilot wire model",
      ],
      [
        { endpoints: [{ provider: "github", configured: true, models: ["routed-model"] }], routing: { status: "selected", selection: { provider: "github", wire_model: "routed-model", effort: "high", endpoint: "/unknown" } } },
        "not supported by this engine",
      ],
    ])("fails closed for invalid routing selection: %s", (reflect, error) => {
      expect(piModelsJson.resolvePiModelRouting(reflect).error).toContain(error);
    });

    it.each([
      { name: "direct selection", selected_endpoint: undefined },
      { name: "AWF endpoint override", selected_endpoint: "/chat/completions" },
    ])("uses endpoint-constrained AWF's selection over the Pi catalog API ($name)", async ({ selected_endpoint }) => {
      const agentDir = path.join(tmpDir, "routed-pi");
      const modelsPath = path.join(agentDir, "models.json");
      const routingModelPath = path.join(tmpDir, "routed-model");
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.PI_CODING_AGENT_DIR = agentDir;
      process.env.GH_AW_PI_MODELS_JSON_PATH = modelsPath;
      process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE = routingModelPath;
      delete process.env.GH_AW_AWF_CONFIG_PATH;
      fs.writeFileSync(path.join(tmpDir, "awf-config.json"), JSON.stringify({ apiProxy: { routing: { endpoints: ["/v1/messages", "/responses", "/chat/completions"] } } }));
      const messages = [];
      const reflect = {
        models_fetch_complete: true,
        endpoints: [
          {
            provider: "copilot",
            configured: true,
            port: 10002,
            base_url: "http://api-proxy:10002",
            models: ["gpt-5.6-sol"],
            routing_models: [{ model_id: "gpt-5.6-sol", candidate_metadata_complete: true, supported_endpoints: ["/responses", "/chat/completions"] }],
          },
        ],
        routing: {
          status: "selected",
          selection: { provider: "github", model: "github-copilot/gpt-5.6-sol", wire_model: "gpt-5.6-sol", effort: "none", endpoint: "/responses", selected_endpoint },
        },
      };
      await piModelsJson.main({
        fetchReflect: async () => ({ ok: true, reflectData: reflect }),
        loadModelsJson: () => ({ data: [] }),
        loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => ({ api: "openai-completions" }) }) } }),
        logger: message => messages.push(message),
      });
      const models = JSON.parse(fs.readFileSync(modelsPath, "utf8"));
      expect(models.providers["aw-gateway"].api).toBe("openai-responses");
      expect(models.providers["aw-gateway"].models[0].id).toBe("gpt-5.6-sol");
      expect(fs.readFileSync(routingModelPath, "utf8")).toBe("gpt-5.6-sol");
      expect(JSON.parse(fs.readFileSync(path.join(agentDir, "model-routing-selection.json"), "utf8"))).toMatchObject({
        wire_model: "gpt-5.6-sol",
        endpoint: "/responses",
        mapped_effort: "off",
      });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
        status: "selected",
        endpoint: "/responses",
        selected_endpoint: "/responses",
      });
      expect(messages.join("\n")).toContain("inference routing: mode=awf-routed model=gpt-5.6-sol effort=none endpoint=/responses");
    });

    it.each([
      { name: "no configured constraints", config: { apiProxy: { routing: {} } }, missingConfig: false },
      { name: "missing AWF config", config: null, missingConfig: true },
    ])("uses the Pi catalog API with $name", async ({ config, missingConfig }) => {
      const agentDir = path.join(tmpDir, "routed-claude-pi");
      const modelsPath = path.join(agentDir, "models.json");
      process.env.GH_AW_TMP_DIR = tmpDir;
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.PI_CODING_AGENT_DIR = agentDir;
      process.env.GH_AW_PI_MODELS_JSON_PATH = modelsPath;
      if (config) fs.writeFileSync(process.env.GH_AW_AWF_CONFIG_PATH, JSON.stringify(config));
      const messages = [];
      const reflect = {
        models_fetch_complete: true,
        endpoints: [
          {
            provider: "copilot",
            configured: true,
            port: 10002,
            base_url: "http://api-proxy:10002",
            models: ["claude-opus-5"],
            routing_models: [
              {
                model_id: "claude-opus-5",
                source: "provider",
                supported_endpoints: ["/v1/messages", "/chat/completions"],
                supported_reasoning_efforts: ["low", "medium", "high", "xhigh", "max"],
                context_window_tokens: 1000000,
                candidate_metadata_complete: true,
              },
              { model_id: "claude-haiku-4.5", source: "provider", supported_endpoints: ["/chat/completions", "/v1/messages"], supported_reasoning_efforts: [], context_window_tokens: 200000, candidate_metadata_complete: true },
            ],
          },
        ],
        routing: {
          status: "selected",
          selection: { provider: "github", model: "github-copilot/claude-opus-5", wire_model: "claude-opus-5", effort: "max", endpoint: "/chat/completions" },
        },
      };
      await piModelsJson.main({
        fetchReflect: async () => ({ ok: true, reflectData: reflect }),
        loadModelsJson: () => ({ data: [] }),
        loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => ({ api: "anthropic-messages" }) }) } }),
        logger: message => messages.push(message),
      });
      const models = JSON.parse(fs.readFileSync(modelsPath, "utf8"));
      expect(models.providers["aw-gateway"].api).toBe("anthropic-messages");
      expect(messages.join("\n")).toContain("endpoint=/v1/messages selected_endpoint=/chat/completions");
      expect(messages.some(message => message.startsWith("warning: AWF config not found"))).toBe(missingConfig);
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
        status: "selected",
        endpoint: "/v1/messages",
        selected_endpoint: "/chat/completions",
      });
    });

    it("rejects a reflected endpoint outside the configured constraints without a Pi API override", () => {
      process.env.GH_AW_MODEL_ROUTING = "1";
      const reflect = {
        endpoints: [
          {
            provider: "github",
            configured: true,
            models: ["routed-model"],
            routing_models: [{ model_id: "routed-model", candidate_metadata_complete: true, supported_endpoints: ["/responses", "/chat/completions"] }],
          },
        ],
        routing: { status: "selected", selection: { provider: "github", wire_model: "routed-model", endpoint: "/responses" } },
      };
      expect(piModelsJson.resolvePiModelRouting(reflect, undefined, ["/chat/completions"])).toEqual({
        selection: null,
        error: "AWF /reflect selected endpoint /responses, which is not configured in apiProxy.routing.endpoints",
      });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
        status: "rejected",
        failure_code: "unsupported_endpoint",
      });
    });

    it("stops a routed launch if the AWF config cannot be parsed", async () => {
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      fs.writeFileSync(process.env.GH_AW_AWF_CONFIG_PATH, "{");

      await expect(piModelsJson.main({ fetchReflect: async () => ({ ok: false }) })).rejects.toThrow("Cannot read AWF config for Pi model routing");
      expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
    });

    it.each([false, undefined])("rejects incomplete metadata on the selected model (%s)", candidate_metadata_complete => {
      const reflectData = {
        models_fetch_complete: true,
        endpoints: [
          {
            provider: "copilot",
            configured: true,
            routing_models: [
              { model_id: "claude-haiku-4.5", candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] },
              { model_id: "claude-opus-5", candidate_metadata_complete, supported_endpoints: ["/v1/messages"] },
            ],
          },
        ],
      };
      expect(piModelsJson.resolvePiRoutingEndpoint({ reflectData, modelId: "claude-opus-5", api: "anthropic-messages" }).error).toContain("candidate metadata is incomplete");
    });

    it("fails closed when multiple configured GitHub endpoints list the Pi model", () => {
      const reflectData = {
        endpoints: [
          { provider: "copilot", configured: true, routing_models: [{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] }] },
          { provider: "github", configured: true, routing_models: [{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] }] },
        ],
      };
      const result = piModelsJson.resolvePiRoutingEndpoint({ reflectData, modelId: "claude-opus-5", api: "anthropic-messages" });
      expect(result.endpoint).toBe("/v1/messages");
      expect(result.error).toContain("model claude-opus-5");
      expect(result.error).toContain("[copilot, github]");
    });

    it("fails when the catalog API endpoint is not advertised for the selected model", async () => {
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.PI_CODING_AGENT_DIR = path.join(tmpDir, "routed-claude-pi-mismatch");
      const reflect = {
        endpoints: [
          {
            provider: "github",
            configured: true,
            models: ["claude-opus-5"],
            routing_models: [{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/chat/completions"] }],
          },
        ],
        routing: {
          status: "selected",
          selection: { provider: "github", model: "github-copilot/claude-opus-5", wire_model: "claude-opus-5", effort: "max", endpoint: "/chat/completions" },
        },
      };
      await expect(
        piModelsJson.main({
          fetchReflect: async () => ({ ok: true, reflectData: reflect }),
          loadModelsJson: () => ({ data: [] }),
          loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => ({ api: "anthropic-messages" }) }) } }),
          logger: () => {},
        })
      ).rejects.toThrow("which is not advertised in supported_endpoints");
    });
  });

  describe("buildModelsJSON", () => {
    it("builds the aw-gateway provider payload with the default api", () => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10000",
        apiKeyEnvVar: "CODEX_API_KEY",
        modelId: "gpt-4.1",
      });
      const parsed = JSON.parse(json);
      expect(parsed).toEqual({
        providers: {
          "aw-gateway": {
            baseUrl: "http://api-proxy:10000",
            api: "openai-completions",
            apiKey: "awf-proxy",
            models: [{ id: "gpt-4.1" }],
          },
        },
      });
    });

    it("builds the aw-gateway provider payload with an explicit api", () => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10000",
        apiKeyEnvVar: "CODEX_API_KEY",
        modelId: "gpt-5.4",
        api: "openai-responses",
      });
      const parsed = JSON.parse(json);
      expect(parsed.providers["aw-gateway"].api).toBe("openai-responses");
    });

    it("uses function tools for codemode on Copilot Responses routes while preserving other compatibility metadata", () => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10002",
        apiKeyEnvVar: "COPILOT_GITHUB_TOKEN",
        modelId: "gpt-5.5",
        provider: "github",
        api: "openai-responses",
        metadata: { compat: { supportsOpenAIGrammarTools: true, supportsStrictMode: true, supportsDeveloperRole: false } },
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: "gpt-5.5", compat: { supportsOpenAIGrammarTools: false, supportsStrictMode: true, supportsDeveloperRole: false } }]);
    });

    it("disables Responses grammar tools even without catalog compatibility metadata", () => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10002",
        apiKeyEnvVar: "COPILOT_GITHUB_TOKEN",
        modelId: "custom-model",
        provider: "github",
        api: "openai-responses",
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: "custom-model", compat: { supportsOpenAIGrammarTools: false } }]);
    });

    it.each([
      ["openai", "openai-responses"],
      ["github", "openai-completions"],
      ["anthropic", "anthropic-messages"],
    ])("preserves grammar-tool compatibility for %s using %s", (provider, api) => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10000",
        apiKeyEnvVar: "CODEX_API_KEY",
        modelId: "fixture",
        provider,
        api,
        metadata: { compat: { supportsOpenAIGrammarTools: true } },
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: "fixture", compat: { supportsOpenAIGrammarTools: true } }]);
    });

    it("uses the native Copilot context window for claude-sonnet-5", () => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10002",
        apiKeyEnvVar: "COPILOT_GITHUB_TOKEN",
        modelId: "claude-sonnet-5",
        provider: "github",
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: "claude-sonnet-5", contextWindow: 1000000 }]);
    });

    it("preserves configured reasoning instead of hardcoding Claude Haiku capabilities", () => {
      const options = {
        baseUrl: "http://api-proxy:10002",
        apiKeyEnvVar: "COPILOT_GITHUB_TOKEN",
        modelId: "claude-haiku-4.5",
        metadata: { reasoning: true },
      };
      const github = JSON.parse(piModelsJson.buildModelsJSON({ ...options, provider: "github" }));
      expect(github.providers["aw-gateway"].models).toEqual([{ id: "claude-haiku-4.5", reasoning: true }]);

      const anthropic = JSON.parse(piModelsJson.buildModelsJSON({ ...options, provider: "anthropic" }));
      expect(anthropic.providers["aw-gateway"].models).toEqual([{ id: "claude-haiku-4.5", reasoning: true }]);
    });

    it("uses a configured context window for any routed model", () => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10001",
        apiKeyEnvVar: "ANTHROPIC_API_KEY",
        modelId: "custom-claude",
        provider: "anthropic",
        contextWindow: "256000",
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: "custom-claude", contextWindow: 256000 }]);
    });

    it("warns and falls back when configured context window is invalid", () => {
      const warnings = [];
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10002",
        apiKeyEnvVar: "COPILOT_GITHUB_TOKEN",
        modelId: "claude-sonnet-5",
        provider: "github",
        contextWindow: "not-a-number",
        logger: message => warnings.push(message),
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: "claude-sonnet-5", contextWindow: 1000000 }]);
      expect(warnings).toEqual(['warning: ignoring invalid contextWindow="not-a-number"; expected a positive integer']);
    });

    it.each([
      ["github", "custom-model"],
      ["anthropic", "claude-sonnet-5"],
    ])("does not invent a context window for %s/%s", (provider, modelId) => {
      const json = piModelsJson.buildModelsJSON({
        baseUrl: "http://api-proxy:10002",
        apiKeyEnvVar: "COPILOT_GITHUB_TOKEN",
        modelId,
        provider,
      });
      expect(JSON.parse(json).providers["aw-gateway"].models).toEqual([{ id: modelId }]);
    });
  });

  describe("resolvePiApiForProvider", () => {
    it("routes the openai provider through openai-responses", () => {
      expect(piModelsJson.resolvePiApiForProvider("openai")).toBe("openai-responses");
    });

    it("routes the codex provider through openai-responses", () => {
      expect(piModelsJson.resolvePiApiForProvider("codex")).toBe("openai-responses");
    });

    it("keeps the github provider on openai-completions", () => {
      expect(piModelsJson.resolvePiApiForProvider("github")).toBe("openai-completions");
    });

    it("routes the anthropic provider through its native Messages API", () => {
      expect(piModelsJson.resolvePiApiForProvider("anthropic")).toBe("anthropic-messages");
    });
  });

  describe("resolvePiApiForModel", () => {
    it("routes a Copilot model marked Responses-only through the Responses API", () => {
      expect(
        piModelsJson.resolvePiApiForModel({
          provider: "github",
          modelId: "gpt-5.5",
          modelsJson: { providers: { "github-copilot": { models: { "gpt-5.5": { wire_api: "responses" } } } } },
        })
      ).toBe("openai-responses");
    });

    it("uses AWF wire API metadata when the Pi catalog has no model entry", () => {
      expect(
        piModelsJson.resolvePiApiForModel({
          provider: "github",
          modelId: "claude-opus-5",
          wireApi: "messages",
        })
      ).toBe("anthropic-messages");
    });

    it("rejects a chat-completions override for a Responses-only model", () => {
      const logs = [];
      expect(() =>
        piModelsJson.resolvePiApiForModel({
          provider: "github",
          modelId: "gpt-5.5",
          modelsJson: { providers: { "github-copilot": { models: { "gpt-5.5": { wire_api: "responses" } } } } },
          overrideApi: "openai-completions",
          logger: message => logs.push(message),
        })
      ).toThrow('Pi model "gpt-5.5" requires the OpenAI Responses API');
      expect(logs).toContain("warning: Pi model API override conflicts with Responses-only model (model=gpt-5.5, override_api=openai-completions)");
    });

    it("rejects routed endpoints that conflict with catalog API metadata", () => {
      expect(() =>
        piModelsJson.resolvePiApiForModel({
          provider: "github",
          modelId: "gpt-5.5",
          model: { api: "openai-completions" },
          overrideApi: "openai-responses",
          strictOverrideApi: true,
        })
      ).toThrow('Pi model "gpt-5.5" API metadata is "openai-completions"');
    });
  });

  describe("resolvePiReasoningForModel", () => {
    it.each([
      [[], false],
      [["none"], false],
      [["low", "high"], true],
      [["none", "high"], true],
      [null, undefined],
    ])("uses reflected routing efforts %j to resolve reasoning=%s", (efforts, reasoning) => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "github",
          modelId: "Claude-Haiku-4.5?effort=high",
          reflectData: { models_fetch_complete: true, endpoints: [{ provider: "copilot", configured: true, routing_models: [{ model_id: "claude-haiku-4.5", supported_reasoning_efforts: efforts }] }] },
        })
      ).toBe(reasoning);
    });

    it.each([
      [{ supportedReasoningEfforts: ["high"] }, true],
      [{ capabilities: { supports: { reasoning_effort: [] } } }, false],
      [{ capabilities: { supports: { reasoning_effort: ["medium"] } } }, true],
      [{ capabilities: { supports: { reasoningEffort: false } } }, false],
      [{ capabilities: { supports: { streaming: true } } }, undefined],
      [{ capabilities: { supports: { reasoning_effort: null } } }, undefined],
      [{}, undefined],
    ])("uses reflected provider capabilities %j", (metadata, reasoning) => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "github",
          modelId: "custom-model",
          reflectData: { models_fetch_complete: true, endpoints: [{ provider: "copilot", configured: true, model_metadata: [{ id: "custom-model", ...metadata }] }] },
        })
      ).toBe(reasoning);
    });

    it("returns undefined when a matched Copilot model has no capabilities.supports", () => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "github",
          modelId: "custom-model",
          reflectData: { models_fetch_complete: true, endpoints: [{ provider: "copilot", configured: true, model_metadata: [{ id: "custom-model" }] }] },
        })
      ).toBeUndefined();
    });

    it.each([undefined, null, {}, { models_fetch_complete: false }, { models_fetch_complete: true }])("returns undefined for unavailable reflection or absent metadata: %j", reflectData => {
      expect(piModelsJson.resolvePiReasoningForModel({ provider: "github", modelId: "custom-model", reflectData })).toBeUndefined();
    });

    it.each([undefined, false])("ignores populated reasoning metadata when discovery completion is %s", models_fetch_complete => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "github",
          modelId: "custom-model",
          reflectData: {
            models_fetch_complete,
            endpoints: [
              { provider: "copilot", configured: true, routing_models: [{ model_id: "custom-model", supported_reasoning_efforts: [] }], model_metadata: [{ id: "custom-model", capabilities: { supports: { reasoningEffort: false } } }] },
            ],
          },
        })
      ).toBeUndefined();
    });

    it.each([
      [[], ["high"], false],
      [["high"], [], true],
      [undefined, [], false],
      [undefined, ["high"], true],
    ])("prefers routing efforts %j over model efforts %j", (routingEfforts, modelEfforts, reasoning) => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "github",
          modelId: "custom-model",
          reflectData: {
            models_fetch_complete: true,
            endpoints: [
              {
                provider: "copilot",
                configured: true,
                routing_models: [{ model_id: "custom-model", supported_reasoning_efforts: routingEfforts }],
                model_metadata: [{ id: "custom-model", supportedReasoningEfforts: modelEfforts, capabilities: { supports: { reasoning_effort: ["medium"], reasoningEffort: false } } }],
              },
            ],
          },
        })
      ).toBe(reasoning);
    });

    it("does not use metadata for other models, providers, or unconfigured endpoints", () => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "github",
          modelId: "custom-model",
          reflectData: {
            models_fetch_complete: true,
            endpoints: [
              { provider: "openai", configured: true, routing_models: [{ model_id: "custom-model", supported_reasoning_efforts: ["high"] }] },
              { provider: "copilot", configured: false, routing_models: [{ model_id: "custom-model", supported_reasoning_efforts: ["high"] }] },
              { provider: "copilot", configured: true, routing_models: [{ model_id: "another-model", supported_reasoning_efforts: ["high"] }] },
            ],
          },
        })
      ).toBeUndefined();
    });

    it("does not infer missing effort control for non-Copilot models", () => {
      expect(
        piModelsJson.resolvePiReasoningForModel({
          provider: "anthropic",
          modelId: "custom-model",
          reflectData: { models_fetch_complete: true, endpoints: [{ provider: "anthropic", configured: true, model_metadata: [{ id: "custom-model", capabilities: { supports: { streaming: true } } }] }] },
        })
      ).toBeUndefined();
    });
  });

  describe("validatePiModelAvailability", () => {
    it.each(["github", "copilot", "github-copilot"].flatMap(provider => ["auto", "auto?effort=high"].map(modelId => [provider, modelId])))("accepts the %s/%s routing sentinel without a catalog entry", (provider, modelId) => {
      const logs = [];
      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider,
          modelId,
          logger: message => logs.push(message),
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, models: ["gpt-5.4"] }],
          },
        })
      ).not.toThrow();
      expect(logs).toContain("awf-reflect: Copilot auto selection delegated to the proxy");
    });

    it.each(["openai", "anthropic"].flatMap(provider => ["auto", "auto?effort=high"].map(modelId => [provider, modelId])))("still rejects an unadvertised auto model for %s/%s", (provider, modelId) => {
      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider,
          modelId,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider, configured: true, models: [] }],
          },
        })
      ).toThrow(`The requested model is not supported: '${modelId}' is not available in the workflow's live model catalog. Select a model offered to this workflow.`);
    });

    it("rejects a model absent from a completed reflected endpoint inventory", () => {
      const logs = [];
      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider: "github",
          modelId: "gpt-5.5",
          logger: message => logs.push(message),
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, models: ["gpt-4o"] }],
          },
        })
      ).toThrow(/The requested model is not supported: 'gpt-5\.5'.*agentic-workflows integration/);
      expect(logs).toContain("warning: awf-reflect model availability check failed (provider=copilot, model=gpt-5.5)");
    });

    it("does not reject when reflected model discovery is incomplete", () => {
      const logs = [];
      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider: "github",
          modelId: "gpt-5.5",
          logger: message => logs.push(message),
          reflectData: {
            models_fetch_complete: false,
            endpoints: [{ provider: "copilot", configured: true, models: [] }],
          },
        })
      ).not.toThrow();
      expect(logs).toContain("awf-reflect: model availability check skipped (model discovery incomplete)");
    });
  });

  describe("shared model resolution (recorded /reflect from run 38945917145)", () => {
    function configure(model, aliases = reflectFixtures.builtinAliases()) {
      process.env.GH_AW_PI_MODEL = model;
      delete process.env.GH_AW_PI_MODEL_ID;
      process.env.GH_AW_PI_MODEL_ALIASES = JSON.stringify(aliases);
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.GH_AW_PI_CONFIG = "{}";
      process.env.GH_AW_PI_STAGING_DIR = path.join(tmpDir, "staged");
      delete process.env.GH_AW_MODEL_ROUTING;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
    }
    const records = () => JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"));
    const run = (reflects, extra = {}) => {
      const fetchReflect = vi.fn();
      for (const reflectData of reflects) fetchReflect.mockResolvedValueOnce({ ok: true, reflectData });
      return { fetchReflect, promise: piModelsJson.main({ loadSDK, loadModelsJson: () => ({ providers: {} }), fetchReflect, ...extra }) };
    };

    it.each(["anthropic/claude-sonnet-4", "moonshotai/kimi-k3"])("preserves the exact OpenRouter catalog ID %s through the OpenAI gateway", async modelId => {
      configure(`openrouter/${modelId}`);
      process.env.GH_AW_PI_NATIVE_PROVIDER = "openrouter";
      process.env.GH_AW_LLM_PROVIDER = "openai";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "OPENAI_API_KEY";
      const reflectData = {
        models_fetch_complete: true,
        endpoints: [{ provider: "openai", configured: true, port: 10000, models: [modelId] }],
      };
      await run([reflectData]).promise;
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].baseUrl).toBe("http://api-proxy:10000");
      expect(written.providers["aw-gateway"].models.map(model => model.id)).toEqual([modelId]);
      expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe(modelId);
      expect(() => piModelsJson.validatePiModelAvailability({ provider: "openai", modelId: modelId.slice(modelId.indexOf("/") + 1), reflectData })).toThrow("is not advertised");
    });

    it("resolves copilot/opus to the newest live Opus", async () => {
      configure("copilot/opus");
      const { fetchReflect, promise } = run([reflectFixtures.ddgReflect()]);
      await promise;
      expect(fetchReflect).toHaveBeenCalledTimes(1);
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].models.map(model => model.id)).toEqual(["claude-opus-5.5"]);
      expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe("claude-opus-5.5");
      const lines = stderrOutput
        .join("")
        .split("\n")
        .filter(line => line.includes("model resolution: engine=pi"));
      expect(lines).toHaveLength(1);
      expect(lines[0]).toContain("configured=copilot/opus resolved=claude-opus-5.5");
      expect(records()).toEqual([{ engine: "pi", role: "main", configured_model: "copilot/opus", resolved_model: "claude-opus-5.5", provider: "copilot", status: "resolved", cause: null }]);
    });

    it("escapes control characters in model resolution diagnostics", async () => {
      configure("copilot/opus\n::add-mask::secret");
      const { promise } = run([reflectFixtures.ddgReflect()]);
      await promise.catch(() => {});
      const output = stderrOutput.join("");
      expect(output).not.toContain("\n::add-mask::secret");
      expect(output).toContain("copilot/opus\\u000a::add-mask::secret");
    });

    it("fails closed with model_unavailable for a retired exact id", async () => {
      configure("copilot/claude-opus-5");
      const { promise } = run([reflectFixtures.ddgReflect()]);
      const error = await promise.catch(err => err);
      expect(error.name).toBe("ModelAliasResolutionError");
      expect(error.reason).toBe("model_unavailable");
      expect(error.message).toMatch(
        /^Pi model "claude-opus-5" is not advertised by the configured copilot proxy endpoint; The requested model is not supported: 'copilot\/claude-opus-5' is not available in the workflow's live model catalog\. For Copilot, availability also depends on the agentic-workflows integration/
      );
      expect(MODEL_NOT_SUPPORTED_PATTERN.test(`[gh-aw/pi-models-json] fatal: ${error.message}`)).toBe(true);
      expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      expect(fs.existsSync(process.env.GH_AW_PI_MODEL_FILE)).toBe(false);
      expect(records()).toEqual([{ engine: "pi", role: "main", configured_model: "copilot/claude-opus-5", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);
    });

    // Recorded /reflect from Smoke Pi Routed run https://github.com/github/gh-aw/actions/runs/39325995892
    // (agent artifact, sandbox/firewall/awf-reflect.json): models_fetch_complete: true and 36 Copilot
    // models including claude-haiku-4.5 and gpt-5.6-luna, but not gpt-5.4-mini.
    describe("sub-agent model availability (recorded /reflect from run 39325995892)", () => {
      const piRoutedReflect = () => JSON.parse(fs.readFileSync(path.join(__dirname, "fixtures/awf-reflect-pi-routed-39325995892.json"), "utf8"));
      const runWithSubagents = (subagents, routing = false, parentModel = "copilot/gpt-5.6-luna") => {
        configure(parentModel, {});
        if (routing) process.env.GH_AW_MODEL_ROUTING = "1";
        const agentsDir = path.join(process.env.GH_AW_PI_STAGING_DIR, "agents");
        fs.mkdirSync(agentsDir, { recursive: true });
        for (const [name, model] of subagents) writeAgentFixture(path.join(agentsDir, `${name}.md`), { name, model, description: `Report ${name}` }, name);
        // Directory order is filesystem-dependent; pin it to the declaration order.
        const order = subagents.map(([name]) => `${name}.md`);
        const readdirSync = fs.readdirSync;
        vi.spyOn(fs, "readdirSync").mockImplementation((dir, ...rest) => {
          const entries = readdirSync(dir, ...rest);
          return path.resolve(String(dir)) === path.resolve(tmpDir, "agents") ? entries.sort((a, b) => order.indexOf(a.name) - order.indexOf(b.name)) : entries;
        });
        const catalog = [
          { provider: "github-copilot", id: "gpt-5.6-luna", api: "openai-responses" },
          { provider: "github-copilot", id: "claude-haiku-4.5", api: "anthropic-messages" },
        ];
        const sdk = {
          ModelRuntime: { create: async () => ({ getModels: () => catalog, getModel: (_provider, id) => catalog.find(model => model.id === id) }) },
        };
        return run([piRoutedReflect()], { loadSDK: async () => sdk }).promise;
      };
      const subagentRecords = () => records().filter(record => record.role !== "main");
      const failedMini = role => ({ engine: "pi", role, configured_model: "copilot/gpt-5.4-mini", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" });
      const exactHaiku = role => ({ engine: "pi", role, configured_model: "copilot/claude-haiku-4.5", resolved_model: "claude-haiku-4.5", provider: "copilot", status: "exact", cause: null });

      it.each([false, true])("records failed model_unavailable for a sub-agent pinned to a model missing from /reflect (run 39325995892) (routing=%s)", async routing => {
        const error = await runWithSubagents([["mini-whoami", "copilot/gpt-5.4-mini"]], routing).catch(err => err);
        expect(error.name).toBe("ModelAliasResolutionError");
        expect(error.reason).toBe("model_unavailable");
        expect(error.message).toMatch(/^Pi model "gpt-5\.4-mini" is not advertised by the configured copilot proxy endpoint/);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
        expect(subagentRecords()).toEqual([failedMini("mini-whoami")]);
      });

      it("keeps exact resolution for a sub-agent on a live model", async () => {
        await runWithSubagents([["haiku-whoami", "copilot/claude-haiku-4.5"]]);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(true);
        expect(subagentRecords()).toEqual([exactHaiku("haiku-whoami")]);
      });

      it("keeps the configured parent model for a sub-agent with no model declaration", async () => {
        await runWithSubagents([["inherited-whoami"]]);
        expect(subagentRecords()).toEqual([{ engine: "pi", role: "inherited-whoami", configured_model: "github-copilot/gpt-5.6-luna", resolved_model: "gpt-5.6-luna", provider: "copilot", status: "exact", cause: null }]);
      });

      it("rejects an unavailable inherited parent model before preparing sub-agents", async () => {
        const error = await runWithSubagents([["inherited-whoami"]], false, "copilot/gpt-5.4-mini").catch(err => err);
        expect(error).toMatchObject({ name: "ModelAliasResolutionError", reason: "model_unavailable" });
        expect(records()).toEqual([failedMini("main")]);
        expect(subagentRecords()).toEqual([]);
        expect(fs.existsSync(path.join(tmpDir, "subagents.json"))).toBe(false);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      });

      it.each([
        ["haiku-whoami", "mini-whoami"],
        ["mini-whoami", "haiku-whoami"],
      ])("marks only the unavailable sub-agent failed when one of two sub-agents is live (%s, %s)", async (first, second) => {
        const live = first.includes("haiku") ? first : second;
        const dead = first.includes("mini") ? first : second;
        const error = await runWithSubagents([
          [first, first.includes("haiku") ? "copilot/claude-haiku-4.5" : "copilot/gpt-5.4-mini"],
          [second, second.includes("haiku") ? "copilot/claude-haiku-4.5" : "copilot/gpt-5.4-mini"],
        ]).catch(err => err);
        expect(error.reason).toBe("model_unavailable");
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
        expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "subagents.json"), "utf8")).map(agent => agent.name)).toEqual([first, second]);
        expect(stderrOutput.join("").includes("model availability confirmed (provider=copilot, model=claude-haiku-4.5)")).toBe(first === live);
        const byRole = Object.fromEntries(subagentRecords().map(record => [record.role, record]));
        expect(byRole).toEqual({ [live]: exactHaiku(live), [dead]: failedMini(dead) });
      });

      it("marks every sub-agent sharing the unavailable model failed", async () => {
        const error = await runWithSubagents([
          ["mini-one", "copilot/gpt-5.4-mini"],
          ["mini-two", "copilot/gpt-5.4-mini"],
        ]).catch(err => err);
        expect(error.reason).toBe("model_unavailable");
        const byRole = Object.fromEntries(subagentRecords().map(record => [record.role, record]));
        expect(byRole).toEqual({ "mini-one": failedMini("mini-one"), "mini-two": failedMini("mini-two") });
      });
    });

    // gpt-5-mini is both a built-in alias and a live id in the recorded /reflect; the
    // "absent" case removes it from a copy of the recording.
    it("a live exact id wins over an alias with the same name", async () => {
      for (const model of ["copilot/gpt-5-mini", "gpt-5-mini"]) {
        configure(model);
        await run([reflectFixtures.ddgReflect()]).promise;
        expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe("gpt-5-mini");
        expect(records()).toEqual([{ engine: "pi", role: "main", configured_model: model, resolved_model: "gpt-5-mini", provider: "copilot", status: "exact", cause: null }]);
      }
      configure("gpt-5-mini");
      await run([reflectFixtures.withoutCopilotModels(["gpt-5-mini"])]).promise;
      expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe("gpt-5.4-mini");
      expect(records().at(-1)).toMatchObject({ configured_model: "gpt-5-mini", resolved_model: "gpt-5.4-mini", status: "resolved" });
    });

    it("workflow-defined alias overrides built-in", async () => {
      const reflect = reflectFixtures.withCopilotModels(["claude-opus-6"]);
      configure("copilot/opus");
      await run([reflect]).promise;
      expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe("claude-opus-6");
      configure("copilot/opus", { ...reflectFixtures.builtinAliases(), opus: ["copilot/claude-opus-5*"] });
      await run([reflect]).promise;
      expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe("claude-opus-5.5");
    });

    // Incomplete discovery is derived from the recorded file (models_fetch_complete: false,
    // Copilot models: null); no recorded run with this shape exists.
    it("incomplete discovery passes exact ids through and fails aliases after one refetch", async () => {
      configure("copilot/claude-opus-5.5");
      await run([reflectFixtures.incompleteDiscovery()]).promise;
      expect(fs.readFileSync(process.env.GH_AW_PI_MODEL_FILE, "utf8")).toBe("claude-opus-5.5");

      fs.rmSync(path.join(tmpDir, "models.json"));
      configure("copilot/opus");
      const { fetchReflect, promise } = run([reflectFixtures.incompleteDiscovery(), reflectFixtures.incompleteDiscovery()]);
      const error = await promise.catch(err => err);
      expect(error.name).toBe("ModelAliasResolutionError");
      expect(error.reason).toBe("catalog_unavailable");
      expect(fetchReflect).toHaveBeenCalledTimes(2);
      expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      expect(records().at(-1)).toMatchObject({ role: "main", configured_model: "copilot/opus", status: "failed", cause: "catalog_unavailable" });
    });

    it("incomplete discovery fails sub-agent aliases instead of using Pi's static model list", async () => {
      configure("copilot/claude-opus-5.5");
      fs.mkdirSync(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents"), { recursive: true });
      writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/reader.md"), { description: "Read files", model: "haiku" }, "Read only.");
      const staticCatalog = [{ provider: "github-copilot", id: "claude-haiku-4.5" }];
      const sdk = {
        ModelRuntime: { create: async () => ({ getModels: () => staticCatalog, getModel: () => undefined }) },
      };
      const { fetchReflect, promise } = run([reflectFixtures.incompleteDiscovery(), reflectFixtures.incompleteDiscovery()], { loadSDK: async () => sdk });
      const error = await promise.catch(err => err);
      expect(error.name).toBe("ModelAliasResolutionError");
      expect(error.reason).toBe("catalog_unavailable");
      expect(error.message).toContain('Pi sub-agent "reader" model alias "haiku" did not resolve');
      expect(fetchReflect).toHaveBeenCalledTimes(2);
    });
  });

  describe("main", () => {
    it.each([false, true])("stages delegated models with their own gateway protocol (routing=%s)", async routing => {
      if (routing) process.env.GH_AW_MODEL_ROUTING = "1";
      else delete process.env.GH_AW_MODEL_ROUTING;
      process.env.GH_AW_PI_MODEL_ID = "gpt-5.6-luna";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.GH_AW_PI_CONFIG = "{}";
      process.env.GH_AW_PI_MODEL_ALIASES = '{"small":["copilot/*haiku*"]}';
      process.env.GH_AW_PI_STAGING_DIR = path.join(tmpDir, "staged");
      process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE = path.join(tmpDir, "routing-model");
      // Sub-agent aliases resolve only against the live /reflect catalogue.
      process.env.AWF_REFLECT_ENABLED = "1";
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      fs.mkdirSync(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents"), { recursive: true });
      writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/reader.md"), { description: "Read files", model: "small" }, "Read only.");
      const catalog = [
        { provider: "github-copilot", id: "gpt-5.6-luna", api: "openai-responses", reasoning: true, input: ["text"], contextWindow: 128000, maxTokens: 32000 },
        { provider: "github-copilot", id: "claude-haiku-4.5", api: "openai-completions", reasoning: false, input: ["text"], contextWindow: 200000, maxTokens: 8192 },
      ];
      const sdk = {
        ModelRuntime: { create: async () => ({ getModels: () => catalog, getModel: (_provider, id) => catalog.find(model => model.id === id) }) },
      };
      await piModelsJson.main({
        loadSDK: async () => sdk,
        loadModelsJson: () => ({ providers: {} }),
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [
              {
                provider: "copilot",
                configured: true,
                port: 10002,
                models: catalog.map(model => model.id),
                ...(routing ? { routing_models: [{ model_id: "gpt-5.6-luna", candidate_metadata_complete: true, supported_endpoints: ["/responses"] }] } : {}),
              },
            ],
            routing: { status: "selected", selection: { provider: "github", wire_model: "gpt-5.6-luna", effort: "none", endpoint: "/responses" } },
          },
        }),
      });
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"];
      expect(written.api).toBe("openai-responses");
      expect(written.models).toEqual([
        expect.objectContaining({ id: "gpt-5.6-luna", compat: { supportsOpenAIGrammarTools: false } }),
        expect.objectContaining({ id: "claude-haiku-4.5", api: "openai-completions", contextWindow: 200000, maxTokens: 8192 }),
      ]);
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "subagents.json"), "utf8"))[0]).toMatchObject({ declaredModel: "small", model: "aw-gateway/claude-haiku-4.5" });
    });

    it.each(["auto", "auto?effort=high"])("writes the Copilot %s gateway model when completed discovery only advertises concrete models", async modelId => {
      process.env.GH_AW_PI_MODEL_ID = modelId;
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.GH_AW_PI_CONFIG = "{}";
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue({
          ok: true,
          status: 200,
          json: async () => ({
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.4"] }],
          }),
        })
      );

      await piModelsJson.main({ loadSDK, loadModelsJson: () => ({ providers: {} }) });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"]).toEqual({
        baseUrl: "http://api-proxy:10002",
        api: "openai-completions",
        apiKey: "awf-proxy",
        models: [{ id: modelId }],
      });
      expect(stderrOutput.join("")).toContain("Copilot auto selection delegated to the proxy");
      expect(stderrOutput.join("")).toContain("Copilot auto uses gateway-selected model metadata");
      expect(stderrOutput.join("")).not.toContain("configure engine.config.model for a custom model");
    });

    it.each([
      [[], false],
      [["high"], true],
      [undefined, false],
    ])("writes reflected reasoning support for arbitrary models with efforts %j", async (efforts, reasoning) => {
      process.env.GH_AW_PI_MODEL_ID = "custom-model";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: { reasoning: !reasoning } });
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue({
          ok: true,
          status: 200,
          json: async () => ({
            models_fetch_complete: true,
            endpoints: [
              {
                provider: "copilot",
                configured: true,
                port: 10002,
                models: ["custom-model"],
                routing_models: [{ model_id: "custom-model", supported_reasoning_efforts: efforts }],
                model_metadata: [{ id: "custom-model", capabilities: { supports: { reasoningEffort: false } } }],
              },
            ],
          }),
        })
      );
      await piModelsJson.main({ loadSDK, loadModelsJson: () => ({ providers: {} }) });
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].models[0].reasoning).toBe(reasoning);
      expect(stderrOutput.join("")).toContain(`resolved reasoning=${reasoning} from AWF /reflect`);
    });

    it.each([
      [true, { id: "custom-model", capabilities: { supports: { streaming: true } } }],
      [true, { id: "custom-model" }],
      [true, undefined],
      [false, { id: "custom-model", capabilities: { supports: { reasoningEffort: false } } }],
      [undefined, { id: "custom-model", capabilities: { supports: { reasoningEffort: false } } }],
    ])("preserves catalog and explicit reasoning with discovery=%s and metadata=%j", async (models_fetch_complete, modelMetadata) => {
      process.env.GH_AW_PI_MODEL_ID = "custom-model";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue({
          ok: true,
          status: 200,
          json: async () => ({
            models_fetch_complete,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["custom-model"], model_metadata: modelMetadata ? [modelMetadata] : [] }],
          }),
        })
      );
      for (const configuredReasoning of [undefined, true, false]) {
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: configuredReasoning === undefined ? {} : { reasoning: configuredReasoning } });
        await piModelsJson.main({
          loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => ({ reasoning: true }) }) } }),
          loadModelsJson: () => ({ providers: {} }),
        });
        const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
        expect(written.providers["aw-gateway"].models[0].reasoning).toBe(configuredReasoning ?? true);
      }
      expect(stderrOutput.join("")).toContain("reasoning metadata unavailable; retaining Pi model configuration");
    });

    it("preserves native thinking, vision, token limits, pricing, and cache metadata", async () => {
      process.env.GH_AW_PI_MODEL_ID = "gpt-5.4";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "CODEX_API_KEY";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10000";
      process.env.GH_AW_LLM_PROVIDER = "openai";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.AWF_REFLECT_ENABLED;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      const metadata = { reasoning: true, input: ["text", "image"], contextWindow: 1000000, maxTokens: 32000, promptCache: { short: 300 }, cost: { input: 1, output: 2, cacheRead: 0.1, cacheWrite: 0 } };
      await piModelsJson.main({ loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => metadata }) } }) });
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].models).toEqual([{ ...metadata, id: "gpt-5.4" }]);
      expect(written.providers["aw-gateway"].apiKey).toBe("awf-proxy");
    });

    it.each(["openai", "codex"])("writes models.json using the live /reflect baseUrl and responses api for the %s provider", async provider => {
      process.env.GH_AW_PI_MODEL_ID = "gpt-4.1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "CODEX_API_KEY";
      // Deliberately pass the wrong fallback port (10001 is anthropic's port, not openai's)
      // to prove that the live /reflect data overrides the compile-time fallback value.
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10001";
      process.env.GH_AW_LLM_PROVIDER = provider;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      const reflectPayload = {
        endpoints: [{ provider, configured: true, port: 10000, base_url: "http://api-proxy:10000", models: [] }],
      };
      vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => reflectPayload }));

      await piModelsJson.main({ loadSDK });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].baseUrl).toBe("http://api-proxy:10000");
      expect(written.providers["aw-gateway"].apiKey).toBe("awf-proxy");
      expect(written.providers["aw-gateway"].models).toEqual([{ id: "gpt-4.1" }]);
      expect(written.providers["aw-gateway"].api).toBe("openai-responses");
      expect(fetch).toHaveBeenCalled();
    });

    it("requires fresh Azure OIDC reflection before writing an OpenAI gateway config", async () => {
      process.env.GH_AW_PI_MODEL_ID = "gpt-5.4";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "AWF_AZURE_OIDC";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10000";
      process.env.GH_AW_LLM_PROVIDER = "openai";
      process.env.GH_AW_PI_AZURE_OIDC_AUTH = "azure";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;

      const reflectData = {
        endpoints: [{ provider: "openai", configured: true, auth_type: "github-oidc/azure", port: 10000, base_url: "http://api-proxy:10000", models: ["gpt-5.4"] }],
      };
      await piModelsJson.main({
        fetchReflect: async () => ({ ok: true, reflectData }),
        loadSDK,
      });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].apiKey).toBe("awf-proxy");
      expect(written.providers["aw-gateway"].baseUrl).toBe("http://api-proxy:10000");
    });

    it.each([
      ["missing reflection", undefined, null],
      ["wrong auth", "1", { endpoints: [{ provider: "openai", configured: true, auth_type: "static-key", port: 10000 }] }],
      ["missing endpoint", "1", { endpoints: [{ provider: "anthropic", configured: true, auth_type: "github-oidc/azure", port: 10001 }] }],
    ])("refuses Azure OIDC startup with %s", async (_name, reflectEnabled, reflectData) => {
      process.env.GH_AW_PI_MODEL_ID = "gpt-5.4";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "AWF_AZURE_OIDC";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10000";
      process.env.GH_AW_LLM_PROVIDER = "openai";
      process.env.GH_AW_PI_AZURE_OIDC_AUTH = "azure";
      if (reflectEnabled) process.env.AWF_REFLECT_ENABLED = reflectEnabled;
      else delete process.env.AWF_REFLECT_ENABLED;
      process.env.PI_CODING_AGENT_DIR = tmpDir;

      await expect(
        piModelsJson.main({
          fetchReflect: async () => ({ ok: Boolean(reflectData), reflectData }),
          loadSDK,
        })
      ).rejects.toThrow("Pi Azure OIDC requires a fresh AWF /reflect response");
      expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
    });

    it("routes an advertised Responses-only Copilot model before Pi starts", async () => {
      process.env.GH_AW_PI_MODEL_ID = "gpt-5.5";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue({
          ok: true,
          status: 200,
          json: async () => ({
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.5"] }],
          }),
        })
      );

      await piModelsJson.main({
        loadSDK,
        loadModelsJson: () => ({ providers: { "github-copilot": { models: { "gpt-5.5": { wire_api: "responses" } } } } }),
      });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].api).toBe("openai-responses");
      expect(written.providers["aw-gateway"].models[0].compat).toEqual({ supportsOpenAIGrammarTools: false });
      expect(stderrOutput.join("")).toContain("awf-reflect: model availability confirmed (provider=copilot, model=gpt-5.5)");
      expect(stderrOutput.join("")).toContain("resolved model API=openai-responses");
    });

    it("fails before generating models.json when a completed reflected inventory excludes the model", async () => {
      process.env.GH_AW_PI_MODEL_ID = "gpt-5.5";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      vi.stubGlobal(
        "fetch",
        vi.fn().mockResolvedValue({
          ok: true,
          status: 200,
          json: async () => ({
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
          }),
        })
      );

      await expect(piModelsJson.main({ loadSDK, loadModelsJson: () => ({ providers: {} }) })).rejects.toThrow(/The requested model is not supported: 'gpt-5\.5'/);
      expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
    });

    it("writes models.json using the fallback port when AWF_REFLECT_ENABLED is not set", async () => {
      process.env.GH_AW_PI_MODEL_ID = "claude-opus-4-20251101";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "ANTHROPIC_API_KEY";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10001";
      process.env.GH_AW_LLM_PROVIDER = "anthropic";
      delete process.env.AWF_REFLECT_ENABLED;
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      const fetchSpy = vi.fn();
      vi.stubGlobal("fetch", fetchSpy);

      await piModelsJson.main({ loadSDK });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].baseUrl).toBe("http://api-proxy:10001");
      expect(written.providers["aw-gateway"].api).toBe("anthropic-messages");
      expect(fetchSpy).not.toHaveBeenCalled();
    });

    it("falls back to the compile-time port when /reflect fetch fails", async () => {
      process.env.GH_AW_PI_MODEL_ID = "claude-sonnet-4-20250514";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      vi.stubGlobal("fetch", vi.fn().mockRejectedValue(new Error("network unreachable")));

      await piModelsJson.main({ loadSDK });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].baseUrl).toBe("http://api-proxy:10002");
    });

    it("writes the Copilot context window to models.json", async () => {
      process.env.GH_AW_PI_MODEL_ID = "claude-sonnet-5";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.AWF_REFLECT_ENABLED;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      await piModelsJson.main({ loadSDK });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].models).toEqual([{ id: "claude-sonnet-5", contextWindow: 1000000 }]);
    });

    it("writes configured context window to models.json", async () => {
      process.env.GH_AW_PI_MODEL_ID = "custom-model";
      process.env.GH_AW_PI_CONTEXT_WINDOW = "256000";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      delete process.env.AWF_REFLECT_ENABLED;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      await piModelsJson.main({ loadSDK });

      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].models).toEqual([{ id: "custom-model", contextWindow: 256000 }]);
    });

    it("exits with an error when required env vars are missing", async () => {
      delete process.env.GH_AW_PI_MODEL_ID;
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "CODEX_API_KEY";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10000";

      await piModelsJson.main({ loadSDK });

      expect(process.exitCode).toBe(1);
      process.exitCode = 0;
      expect(stderrOutput.some(line => line.includes("fatal: missing required env vars"))).toBe(true);
    });

    it("calls POST /select-model with Pi static model.api, Pi 1.0-1.2 effort narrowing, and writes model-selection.json", async () => {
      const modelFile = path.join(tmpDir, "pi-model");
      process.env.GH_AW_PI_MODEL = "copilot/auto";
      process.env.GH_AW_PI_MODEL_FILE = modelFile;
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_TMP_DIR = tmpDir;
      process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: { api: "anthropic-messages" } });
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      let captured = null;
      await piModelsJson.main({
        loadSDK,
        piSupportsMax: false,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["claude-sonnet-5"] }],
            model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
          },
        }),
        fetchSelectModel: async (_url, init) => {
          captured = JSON.parse(String(init?.body || "{}"));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "medium", tier: "standard", selection_source: "tier_fallback" }),
          };
        },
      });

      expect(captured).toEqual({
        provider: "copilot",
        endpoints: ["/v1/messages"],
        supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh"],
      });
      expect(fs.readFileSync(modelFile, "utf8")).toBe("claude-sonnet-5");
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "model-routing-selection.json"), "utf8"))).toEqual({
        wire_model: "claude-sonnet-5",
        mapped_effort: "medium",
      });
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].api).toBe("anthropic-messages");
      expect(written.providers["aw-gateway"].models[0].id).toBe("claude-sonnet-5");
    });

    it.each([
      { effort: "medium", catalogReasoning: false, modelId: "claude-sonnet-5", endpoint: "/v1/messages" },
      { effort: null, catalogReasoning: true, modelId: "claude-haiku-4.5", endpoint: "/v1/messages" },
      { effort: "xhigh", catalogReasoning: true, modelId: "gpt-5.4", endpoint: "/responses", configuredThinking: "xhigh", configuredReasoning: false },
      { effort: "none", catalogReasoning: false, modelId: "gpt-5.4", endpoint: "/responses", configuredThinking: "off" },
    ])("applies non-routed AWF effort $effort with stale Pi capability metadata", async ({ effort, catalogReasoning, modelId, endpoint, configuredThinking, configuredReasoning }) => {
      const agentDir = path.join(tmpDir, "pi-agent-dir");
      process.env.GH_AW_PI_MODEL = "copilot/auto";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = agentDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_PHASE = "agent";
      process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: { reasoning: configuredReasoning }, settings: { defaultThinkingLevel: configuredThinking } });
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      fs.mkdirSync(agentDir);
      fs.writeFileSync(path.join(agentDir, "settings.json"), JSON.stringify({ defaultThinkingLevel: "low" }));

      let request;
      await piModelsJson.main({
        loadSDK: async () => ({ ModelRuntime: { create: async () => ({ getModel: () => ({ reasoning: catalogReasoning }) }) } }),
        piSupportsMax: false,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: false,
            endpoints: [{ provider: "copilot", configured: true, port: 10002 }],
            model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
          },
        }),
        fetchSelectModel: async (_url, init) => {
          request = JSON.parse(String(init?.body));
          return new Response(JSON.stringify({ status: "selected", provider: "copilot", wire_model: modelId, endpoint, effort, tier: "standard", selection_source: "tier_fallback" }));
        },
      });
      expect(request).toMatchObject({ provider: "copilot" });
      expect(request.effort_override).toBe(effort === "none" ? "none" : configuredThinking);

      preparePiRuntime();
      const models = JSON.parse(fs.readFileSync(path.join(agentDir, "models.json"), "utf8"));
      const [gatewayModel] = models.providers["aw-gateway"].models;
      expect(gatewayModel).toMatchObject({ id: modelId, reasoning: effort !== null });
      const settings = JSON.parse(fs.readFileSync(path.join(agentDir, "settings.json"), "utf8"));
      const expectedThinking = effort === "none" ? "off" : (effort ?? undefined);
      expect(settings.defaultThinkingLevel).toBe(expectedThinking);
      if (expectedThinking) expect(gatewayModel.thinkingLevelMap).toHaveProperty(expectedThinking, effort);

      writeUnifiedSession({ rootDir: tmpDir, engine: "pi" });
      const events = fs
        .readFileSync(path.join(tmpDir, "usage", "aw_session.jsonl"), "utf8")
        .trim()
        .split("\n")
        .map(JSON.parse);
      expect(events.find(event => event.type === "model.resolution")?.data).toMatchObject({
        engine: "pi",
        role: "main",
        resolved_model: modelId,
        selection_source: "tier_fallback",
        effort,
      });
    });

    it("preserves pre-AW-2a smoke-pi.lock.yml compatibility when mcp.json exists before pi-model, but runs selector when only settings.json exists", async () => {
      const modelFile = path.join(tmpDir, "pi-model");
      // Pre-existing settings.json from engine.extensions does NOT trigger pre-AW-2a compatibility.
      fs.writeFileSync(path.join(tmpDir, "settings.json"), JSON.stringify({ enableInstallTelemetry: false }), "utf8");
      process.env.GH_AW_PI_MODEL = "copilot/auto";
      process.env.GH_AW_PI_MODEL_FILE = modelFile;
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_TMP_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      const fetchSelectForExtensions = vi.fn().mockResolvedValue({
        ok: true,
        status: 200,
        json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "medium", tier: "standard", selection_source: "tier_fallback" }),
      });
      await piModelsJson.main({
        loadSDK,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["claude-sonnet-5"] }],
            model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
          },
        }),
        fetchSelectModel: fetchSelectForExtensions,
      });
      expect(fetchSelectForExtensions).toHaveBeenCalledTimes(1);
      expect(fs.readFileSync(modelFile, "utf8")).toBe("claude-sonnet-5");

      // Pre-AW-2a lock: pi_runtime.cjs already wrote mcp.json before pi_models_json.cjs ran and pi-model does not exist.
      fs.rmSync(modelFile, { force: true });
      fs.writeFileSync(path.join(tmpDir, "mcp.json"), JSON.stringify({ mcpServers: {} }), "utf8");
      const fetchSelectModel = vi.fn();
      await piModelsJson.main({
        loadSDK,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["claude-sonnet-5"] }],
            model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
          },
        }),
        fetchSelectModel,
      });

      expect(fetchSelectModel).not.toHaveBeenCalled();
      expect(fs.existsSync(modelFile)).toBe(false);
      const written = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
      expect(written.providers["aw-gateway"].models[0].id).toBe("auto");
    });

    it("skips POST /select-model and /reflect membership validation when engine.model-catalog is false", async () => {
      const modelFile = path.join(tmpDir, "pi-model");
      process.env.GH_AW_PI_MODEL = "copilot/unlisted-custom-model";
      process.env.GH_AW_PI_MODEL_FILE = modelFile;
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.GH_AW_MODEL_CATALOG = "false";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_TMP_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      const fetchSelectModel = vi.fn();
      await piModelsJson.main({
        loadSDK,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.6-luna"] }],
            model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
          },
        }),
        fetchSelectModel,
      });

      expect(fetchSelectModel).not.toHaveBeenCalled();
      expect(fs.readFileSync(modelFile, "utf8")).toBe("unlisted-custom-model");
    });

    it("hands off unlisted concrete pin to AWF recovery when API metadata exists and fails clearly without it", async () => {
      const recoveryReflect = {
        models_fetch_complete: true,
        endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.6-luna"] }],
        model_fallback_effective: { copilot: { enabled: true, excludeEngines: [], suppressed: false } },
      };
      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider: "github",
          modelId: "retired-model",
          configuredModel: "copilot/retired-model",
          reflectData: recoveryReflect,
          allowRecoveryHandoff: true,
          hasApiMetadata: true,
          logger: () => {},
        })
      ).not.toThrow();

      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider: "github",
          modelId: "retired-model",
          configuredModel: "copilot/retired-model",
          reflectData: recoveryReflect,
          allowRecoveryHandoff: true,
          hasApiMetadata: false,
          logger: () => {},
        })
      ).toThrow(/cannot bind unlisted model "retired-model" on copilot for AWF recovery without Pi catalog metadata or engine\.config\.model\.api/);

      // Sub-agent validation (allowRecoveryHandoff omitted/false) keeps fail-closed model_unavailable.
      expect(() =>
        piModelsJson.validatePiModelAvailability({
          provider: "github",
          modelId: "retired-model",
          configuredModel: "copilot/retired-model",
          reflectData: recoveryReflect,
          hasApiMetadata: true,
          logger: () => {},
        })
      ).toThrow(/Pi model "retired-model" is not advertised/);
    });

    it.each([
      { endpoint: "/chat/completions", rejects: false },
      { endpoint: "/v1/messages", rejects: true },
    ])("honors the static Pi API constraint when endpoint-constrained AWF selects $endpoint", async ({ endpoint, rejects }) => {
      process.env.GH_AW_MODEL_ROUTING = "1";
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_TMP_DIR = tmpDir;
      process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: { api: "openai-completions" } });
      process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE = path.join(tmpDir, "pi-routing-model");
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      fs.writeFileSync(process.env.GH_AW_AWF_CONFIG_PATH, JSON.stringify({ apiProxy: { routing: { endpoints: ["/chat/completions"] } } }));

      const loadClaudeCatalogSDK = async () => ({
        ModelRuntime: {
          create: async () => ({
            getModel: () => ({ id: "claude-sonnet-5", api: "anthropic-messages", reasoning: true }),
          }),
        },
      });

      const launch = piModelsJson.main({
        loadSDK: loadClaudeCatalogSDK,
        loadModelsJson: () => ({ data: [] }),
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            routing: {
              status: "selected",
              selection: { provider: "copilot", model: "github-copilot/claude-sonnet-5", wire_model: "claude-sonnet-5", endpoint, effort: "medium" },
            },
            endpoints: [
              {
                provider: "copilot",
                configured: true,
                port: 10002,
                models: ["claude-sonnet-5"],
                routing_models: [{ model_id: "claude-sonnet-5", candidate_metadata_complete: true, supported_endpoints: ["/chat/completions", "/v1/messages"] }],
              },
            ],
          },
        }),
      });

      const modelsPath = path.join(tmpDir, "models.json");
      if (rejects) {
        await expect(launch).rejects.toThrow('AWF /reflect selected endpoint /v1/messages, which conflicts with engine.config.model.api "openai-completions"');
        expect(fs.existsSync(modelsPath)).toBe(false);
        expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "awf-routing-outcome.json"), "utf8"))).toMatchObject({
          status: "rejected",
          failure_code: "unsupported_endpoint",
        });
      } else {
        await launch;
        const gateway = JSON.parse(fs.readFileSync(modelsPath, "utf8")).providers["aw-gateway"];
        expect(gateway.api).toBe("openai-completions");
        expect(gateway.models[0].api ?? gateway.api).toBe("openai-completions");
      }
    });

    it("resolves the full authored models[''] fallback list without invoking /select-model and clears stale selection", async () => {
      const modelFile = path.join(tmpDir, "pi-model");
      const staleSelection = path.join(tmpDir, "model-routing-selection.json");
      fs.writeFileSync(staleSelection, JSON.stringify({ wire_model: "old-model", mapped_effort: "high" }), "utf8");
      delete process.env.GH_AW_PI_MODEL;
      delete process.env.GH_AW_PI_MODEL_ID;
      process.env.GH_AW_PI_MODEL_FILE = modelFile;
      process.env.GH_AW_PI_MODEL_ALIASES = JSON.stringify({ "": ["copilot/not-in-live-catalog", "copilot/gpt-4o"] });
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_TMP_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      const fetchSelectModel = vi.fn();
      await piModelsJson.main({
        loadSDK,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
            model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
          },
        }),
        fetchSelectModel,
      });

      expect(fetchSelectModel).not.toHaveBeenCalled();
      expect(fs.readFileSync(modelFile, "utf8")).toBe("gpt-4o");
      expect(fs.existsSync(staleSelection)).toBe(false);
    });

    it("refreshes /reflect once for an authored models[''] default alias and records resolved or failed causes", async () => {
      const modelFile = path.join(tmpDir, "pi-model");
      const resolutionFile = path.join(tmpDir, "agent", "model-resolution.json");
      const configureDefault = aliases => {
        delete process.env.GH_AW_PI_MODEL;
        delete process.env.GH_AW_PI_MODEL_ID;
        process.env.GH_AW_PI_MODEL_FILE = modelFile;
        process.env.GH_AW_PI_MODEL_ALIASES = JSON.stringify(aliases);
        process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
        process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
        process.env.GH_AW_LLM_PROVIDER = "github";
        process.env.PI_CODING_AGENT_DIR = tmpDir;
        process.env.AWF_REFLECT_ENABLED = "1";
        process.env.GH_AW_TMP_DIR = tmpDir;
        delete process.env.GH_AW_PI_MODELS_JSON_PATH;
      };

      configureDefault({ "": ["sonnet", "gpt-5"] });
      const fetchReflect = vi
        .fn()
        .mockResolvedValueOnce({ ok: false })
        .mockResolvedValueOnce({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.4"] }],
          },
        });
      await piModelsJson.main({ loadSDK, fetchReflect });
      expect(fetchReflect).toHaveBeenCalledTimes(2);
      expect(fs.readFileSync(modelFile, "utf8")).toBe("gpt-5.4");
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: "gpt-5.4", provider: "copilot", status: "resolved", cause: null }]);

      await expect(
        piModelsJson.main({
          loadSDK,
          fetchReflect: async () => ({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["claude-haiku-4.5"] }],
            },
          }),
        })
      ).rejects.toMatchObject({ reason: "model_unavailable" });
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);

      await expect(piModelsJson.main({ loadSDK, fetchReflect: async () => ({ ok: false }) })).rejects.toMatchObject({ reason: "catalog_unavailable" });
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "catalog_unavailable" }]);

      // A whitespace-only GH_AW_PI_MODEL must not silently activate models[""].
      process.env.GH_AW_PI_MODEL = "   ";
      await expect(
        piModelsJson.main({
          loadSDK,
          fetchReflect: async () => ({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.4"] }],
            },
          }),
        })
      ).rejects.toMatchObject({ reason: "model_unavailable" });
    });

    it("hands a single unlisted concrete default pin to AWF recovery when active and fails closed otherwise", async () => {
      const modelFile = path.join(tmpDir, "pi-model");
      const resolutionFile = path.join(tmpDir, "agent", "model-resolution.json");
      delete process.env.GH_AW_PI_MODEL;
      delete process.env.GH_AW_PI_MODEL_ID;
      process.env.GH_AW_PI_MODEL_FILE = modelFile;
      process.env.GH_AW_PI_MODEL_ALIASES = JSON.stringify({ "": ["copilot/retired-model"] });
      process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: { api: "openai-completions" } });
      process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
      process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
      process.env.GH_AW_LLM_PROVIDER = "github";
      process.env.PI_CODING_AGENT_DIR = tmpDir;
      process.env.AWF_REFLECT_ENABLED = "1";
      process.env.GH_AW_TMP_DIR = tmpDir;
      delete process.env.GH_AW_PI_MODELS_JSON_PATH;

      stderrOutput = [];
      await piModelsJson.main({
        loadSDK,
        fetchReflect: async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
            model_fallback_effective: { copilot: { enabled: true, suppressed: false } },
          },
        }),
      });
      expect(fs.readFileSync(modelFile, "utf8")).toBe("retired-model");
      expect(stderrOutput.join("")).not.toContain("The requested model is not supported");
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: "retired-model", provider: "copilot", status: "resolved", cause: null }]);

      // When initial /reflect fails and refresh returns a complete catalog without recovery, fail closed.
      const refreshWithoutRecovery = vi
        .fn()
        .mockResolvedValueOnce({ ok: false })
        .mockResolvedValueOnce({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
            model_fallback_effective: { copilot: { enabled: false, suppressed: false } },
          },
        });
      await expect(piModelsJson.main({ loadSDK, fetchReflect: refreshWithoutRecovery })).rejects.toMatchObject({ reason: "model_unavailable" });
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);

      // When initial /reflect has a complete inventory without recovery and retry loses the inventory, keep the first snapshot and fail closed.
      const retryLosesInventory = vi
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
            model_fallback_effective: { copilot: { enabled: false, suppressed: false } },
          },
        })
        .mockResolvedValueOnce({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: null }],
          },
        });
      await expect(piModelsJson.main({ loadSDK, fetchReflect: retryLosesInventory })).rejects.toMatchObject({ reason: "model_unavailable" });
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);

      // When initial /reflect is complete without recovery and retry becomes incomplete with a non-empty inventory, keep the complete snapshot and fail closed.
      const retryLosesCompleteness = vi
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
            model_fallback_effective: { copilot: { enabled: false, suppressed: false } },
          },
        })
        .mockResolvedValueOnce({
          ok: true,
          reflectData: {
            models_fetch_complete: false,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-4o"] }],
          },
        });
      await expect(piModelsJson.main({ loadSDK, fetchReflect: retryLosesCompleteness })).rejects.toMatchObject({ reason: "model_unavailable" });
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "model_unavailable" }]);

      // Without any catalog after refresh, fail with catalog_unavailable (no recovery handoff).
      await expect(piModelsJson.main({ loadSDK, fetchReflect: async () => ({ ok: false }) })).rejects.toMatchObject({ reason: "catalog_unavailable" });
      expect(JSON.parse(fs.readFileSync(resolutionFile, "utf8"))).toEqual([{ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: "copilot", status: "failed", cause: "catalog_unavailable" }]);
    });

    describe("automatic Pi sub-agents", () => {
      const { subagentArgs } = require("./pi_subagent_extension.cjs");
      const { collectUnifiedSession, writeUnifiedSession } = require("./unified_session.cjs");
      const catalog = [
        { provider: "github-copilot", id: "gpt-5.6-luna", api: "openai-responses", reasoning: true },
        { provider: "github-copilot", id: "claude-sonnet-5", api: "openai-completions", reasoning: false, thinkingLevelMap: { high: null, xhigh: "high", max: "high" } },
      ];
      const sdkWithCatalog = async () => ({
        ModelRuntime: { create: async () => ({ getModels: () => catalog, getModel: (_provider, id) => catalog.find(model => model.id === id) }) },
      });
      const selectedResponse = (selection = {}) => ({
        ok: true,
        status: 200,
        json: async () => ({
          status: "selected",
          provider: "copilot",
          wire_model: "claude-sonnet-5",
          endpoint: "/v1/messages",
          effort: "high",
          tier: "standard",
          selection_source: "tier_fallback",
          ...selection,
        }),
      });

      beforeEach(() => {
        process.env.GH_AW_PI_MODEL = "copilot/gpt-5.6-luna";
        process.env.GH_AW_PI_GATEWAY_SECRET_ENV = "COPILOT_GITHUB_TOKEN";
        process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT = "10002";
        process.env.GH_AW_LLM_PROVIDER = "github";
        process.env.PI_CODING_AGENT_DIR = tmpDir;
        process.env.GH_AW_PI_STAGING_DIR = path.join(tmpDir, "staged");
        process.env.GH_AW_PI_CONFIG = "{}";
        process.env.AWF_REFLECT_ENABLED = "1";
        process.env.GH_AW_PI_COMMAND = path.join(tmpDir, "pi");
        fs.writeFileSync(process.env.GH_AW_PI_COMMAND, "#!/bin/sh\nprintf '1.6.0\\n'\n", { mode: 0o700 });
        delete process.env.GH_AW_PI_MODELS_JSON_PATH;
        const agentsDir = path.join(process.env.GH_AW_PI_STAGING_DIR, "agents");
        fs.mkdirSync(agentsDir, { recursive: true });
        writeAgentFixture(path.join(agentsDir, "helper.md"), { name: "helper", description: "Inherit parent" }, "Help.");
        writeAgentFixture(path.join(agentsDir, "reviewer.md"), { name: "reviewer", model: "auto", description: "Review code" }, "Review.");
      });

      const runAutomatic = options =>
        piModelsJson.main({
          loadSDK: sdkWithCatalog,
          loadModelsJson: () => ({ providers: {} }),
          piSupportsMax: true,
          fetchReflect: async () => ({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.6-luna", "claude-sonnet-5"] }],
              model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
            },
          }),
          ...options,
        });

      it("uses the workflow context window for both main and distinct subagent models", async () => {
        process.env.GH_AW_PI_CONTEXT_WINDOW = "90000";
        await runAutomatic({ fetchSelectModel: async () => selectedResponse({}) });
        const gateway = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"];
        expect(gateway.models.map(model => model.contextWindow)).toEqual([90000, 90000]);
      });

      it("records one price ceiling for each distinct gateway model", async () => {
        const models = ["gpt-5.6-luna", "claude-sonnet-5"];
        const model_metadata = models.map((id, index) => ({ id, pricing: { default: { input: 1, threshold: index ? 100000 : 272000 }, long_context: { input: 2 } } }));
        await runAutomatic({
          fetchSelectModel: async () => selectedResponse({}),
          fetchReflect: async () => ({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              endpoints: [{ provider: "copilot", configured: true, port: 10002, models, model_metadata }],
              model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] },
            },
          }),
        });
        const gateway = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"];
        expect(gateway.models.map(model => model.contextWindow)).toEqual([272000, 100000]);
        expect(fs.readFileSync(path.join(tmpDir, "compaction-ceiling"), "utf8")).toBe("copilot/gpt-5.6-luna=272000, copilot/claude-sonnet-5=100000");
      });

      it.each(["high", "xhigh", "max", "none", null])("applies AWF's endpoint and effort=%s despite stale Pi metadata or shared thinking defaults", async effort => {
        process.env.GH_AW_PI_SUBAGENT_ARGS = '["--print","--thinking","high"]';
        fs.writeFileSync(path.join(tmpDir, "settings.json"), JSON.stringify({ defaultThinkingLevel: "high" }));
        const fetchSelectModel = vi.fn(async () => selectedResponse({ effort }));
        await runAutomatic({ fetchSelectModel });

        expect(fetchSelectModel).toHaveBeenCalledTimes(1);
        const modelsJson = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8"));
        const reviewerModelEntry = modelsJson.providers["aw-gateway"].models.find(entry => entry.id === "claude-sonnet-5");
        const thinking = effort === null || effort === "none" ? "off" : effort;
        expect(reviewerModelEntry).toMatchObject({ id: "claude-sonnet-5", api: "anthropic-messages", reasoning: effort !== null });
        if (effort !== null) expect(reviewerModelEntry.thinkingLevelMap[thinking]).toBe(effort);

        const subagents = JSON.parse(fs.readFileSync(path.join(tmpDir, "subagents.json"), "utf8"));
        const helper = subagents.find(agent => agent.name === "helper");
        const reviewer = subagents.find(agent => agent.name === "reviewer");
        expect(helper).toMatchObject({ modelId: "gpt-5.6-luna", model: "aw-gateway/gpt-5.6-luna" });
        expect(helper.thinking).toBeUndefined();
        expect(reviewer).toMatchObject({ modelId: "claude-sonnet-5", model: "aw-gateway/claude-sonnet-5", selectedEndpoint: "/v1/messages", thinking });
        const launchArgs = subagentArgs(reviewer, "/tmp/prompt.txt");
        expect(launchArgs[launchArgs.lastIndexOf("--thinking") + 1]).toBe(thinking);

        const { events } = collectUnifiedSession({ rootDir: tmpDir, engine: "pi", render: false });
        const reviewerResolution = events.find(event => event.type === "model.resolution" && event.data?.role === "reviewer");
        expect(reviewerResolution?.data).toEqual({
          engine: "pi",
          role: "reviewer",
          configured_model: "auto",
          resolved_model: "claude-sonnet-5",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort,
          tier: "standard",
          selection_source: "tier_fallback",
        });
      });

      it("uses selector capability evidence when Pi has no model metadata and the initial discovery snapshot is incomplete", async () => {
        await runAutomatic({
          loadSDK,
          fetchReflect: async () => ({ ok: true, reflectData: { models_fetch_complete: false, model_selector: { endpoint: "/select-model", method: "POST" } } }),
          fetchSelectModel: async () => selectedResponse({ effort: "max" }),
        });
        const model = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models[1];
        expect(model).toMatchObject({ id: "claude-sonnet-5", api: "anthropic-messages", reasoning: true, thinkingLevelMap: { max: "max" } });
      });

      it("shares agreeing main and child selections when capability metadata is initially unavailable", async () => {
        process.env.GH_AW_PI_MODEL = "copilot/auto";
        const fetchSelectModel = vi.fn(async () => selectedResponse({ wire_model: "fresh-model", endpoint: "/responses", effort: "high" }));
        await runAutomatic({
          loadSDK,
          fetchReflect: async () => ({ ok: true, reflectData: { models_fetch_complete: false, model_selector: { endpoint: "/select-model", method: "POST" } } }),
          fetchSelectModel,
        });
        expect(fetchSelectModel).toHaveBeenCalledTimes(2);
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models).toHaveLength(1);
        expect(models[0]).toMatchObject({ id: "fresh-model", reasoning: true, thinkingLevelMap: { high: "high" } });
      });

      it.each([false, true])("allows an unused catalogue mapping to change without changing the main effort (automatic main=%s)", async automatic => {
        process.env.GH_AW_PI_MODEL = automatic ? "copilot/auto" : "copilot/claude-sonnet-5";
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { defaultThinkingLevel: "high" } });
        const fetchSelectModel = vi.fn();
        if (automatic) fetchSelectModel.mockResolvedValueOnce(selectedResponse({ endpoint: "/chat/completions", effort: "high" }));
        fetchSelectModel.mockResolvedValueOnce(selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }));
        const reasoningCatalog = catalog.map(model => ({ ...model, reasoning: true, thinkingLevelMap: { high: "high", xhigh: "high" } }));
        await runAutomatic({
          loadSDK: async () => ({
            ModelRuntime: { create: async () => ({ getModel: (_provider, id) => reasoningCatalog.find(model => model.id === id) }) },
          }),
          fetchSelectModel,
        });
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models).toHaveLength(1);
        expect(models[0].thinkingLevelMap).toMatchObject({ xhigh: "xhigh" });
        if (automatic) expect(models[0].thinkingLevelMap.high).toBe("high");
      });

      it.each([false, true])("uses durable SDK resume precedence only for the SDK main (sdk=%s)", async sdk => {
        process.env.GH_AW_MODEL_ROUTING = "1";
        process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE = path.join(tmpDir, "routing-model");
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { modelThinkingLevels: { "aw-gateway/claude-sonnet-5": "xhigh" } } });
        process.env.GH_AW_DURABLE_STORAGE = "artifact";
        process.env.GH_AW_DURABLE_ENGINE = "pi";
        process.env.GH_AW_DURABLE_SESSION_DIR = path.join(tmpDir, "durable");
        if (sdk) process.env.GH_AW_PI_DRIVER = "pi_agent_core_driver.cjs";
        else delete process.env.GH_AW_PI_DRIVER;
        fs.mkdirSync(process.env.GH_AW_DURABLE_SESSION_DIR);
        fs.writeFileSync(
          path.join(process.env.GH_AW_DURABLE_SESSION_DIR, "session.jsonl"),
          JSON.stringify({
            type: "session",
            version: 3,
            id: "00000000-0000-4000-8000-000000000001",
            timestamp: new Date().toISOString(),
            cwd: process.cwd(),
          }) + "\n"
        );
        fs.unlinkSync(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"));
        const reasoningCatalog = catalog.map(model => ({ ...model, reasoning: true, thinkingLevelMap: { high: "high", xhigh: "high" } }));
        const run = runAutomatic({
          loadSDK: async () => ({
            ModelRuntime: { create: async () => ({ getModel: (_provider, id) => reasoningCatalog.find(model => model.id === id) }) },
          }),
          fetchReflect: async () => ({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              routing: { status: "selected", selection: { provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/chat/completions", effort: "high" } },
              endpoints: [
                { provider: "copilot", configured: true, port: 10002, models: ["claude-sonnet-5"], routing_models: [{ model_id: "claude-sonnet-5", candidate_metadata_complete: true, supported_endpoints: ["/chat/completions"] }] },
              ],
              model_selector: { endpoint: "/select-model", method: "POST" },
            },
          }),
          fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }),
        });
        if (!sdk) {
          await expect(run).rejects.toThrow("Pi main agent cannot share");
          return;
        }
        await run;
        const model = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models[0];
        expect(model.thinkingLevelMap).toMatchObject({ high: "high", xhigh: "xhigh" });
      });

      it.each(["configured default", "installed default", "child arguments", "model-specific setting"])("preserves a pinned sibling's inherited effort from %s", async source => {
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5" }, "Help.");
        if (source === "configured default") process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { defaultThinkingLevel: "xhigh" } });
        if (source === "installed default") fs.writeFileSync(path.join(tmpDir, "settings.json"), JSON.stringify({ defaultThinkingLevel: "xhigh" }));
        if (source === "child arguments") process.env.GH_AW_PI_SUBAGENT_ARGS = '["--print","--thinking=xhigh"]';
        if (source === "model-specific setting") process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { defaultThinkingLevel: "low", modelThinkingLevels: { "aw-gateway/claude-sonnet-5": "xhigh" } } });
        await expect(
          runAutomatic({
            loadSDK: async () => ({
              ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
            }),
            fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }),
          })
        ).rejects.toThrow('Pi sub-agent "helper" cannot share "claude-sonnet-5" with incompatible reasoning settings');
      });

      it("uses child arguments ahead of a shared thinking default when checking a pinned sibling", async () => {
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { defaultThinkingLevel: "xhigh" } });
        process.env.GH_AW_PI_SUBAGENT_ARGS = '["--thinking=low"]';
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5" }, "Help.");
        await runAutomatic({
          loadSDK: async () => ({
            ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
          }),
          fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }),
        });
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models[1].thinkingLevelMap.xhigh).toBe("xhigh");
      });

      it("does not change fallback mappings used when Pi clamps an unsupported inherited level", async () => {
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { defaultThinkingLevel: "high" } });
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5" }, "Help.");
        await expect(
          runAutomatic({
            loadSDK: async () => ({
              ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
            }),
            fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }),
          })
        ).rejects.toThrow('Pi sub-agent "helper" cannot share "claude-sonnet-5" with incompatible reasoning settings');
      });

      it("allows unrelated mapping changes without changing a clamped pinned sibling's effort", async () => {
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ settings: { defaultThinkingLevel: "high" } });
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5" }, "Help.");
        await runAutomatic({
          loadSDK: async () => ({
            ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
          }),
          fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: "low" }),
        });
        const model = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models[1];
        expect(model.thinkingLevelMap).toMatchObject({ high: null, xhigh: "high", low: "low" });
      });

      it.each(["claude-sonnet-5?effort=high", "sonnet?effort=high"])("does not disable a pinned or alias-resolved sibling's reasoning: %s", async model => {
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model }, "Help.");
        await expect(
          runAutomatic({
            loadSDK: async () => ({
              ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
            }),
            fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: null }),
          })
        ).rejects.toThrow('Pi sub-agent "helper" cannot share "claude-sonnet-5" with incompatible reasoning settings');
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      });

      it.each(["helper", "reviewer"])("does not replace a pinned sibling's API in either fixture order (pin=%s)", async pinnedName => {
        const autoName = pinnedName === "helper" ? "reviewer" : "helper";
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, `agents/${pinnedName}.md`), { name: pinnedName, model: "claude-sonnet-5" }, "Help.");
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, `agents/${autoName}.md`), { name: autoName, model: "auto" }, "Review.");
        await expect(runAutomatic({ fetchSelectModel: async () => selectedResponse() })).rejects.toThrow('requires openai-completions for "claude-sonnet-5", but its automatic sibling selected anthropic-messages');
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      });

      it("does not overwrite a pinned sibling's thinking-level mapping", async () => {
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5?effort=xhigh" }, "Help.");
        await expect(
          runAutomatic({
            loadSDK: async () => ({
              ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
            }),
            fetchSelectModel: async () => selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }),
          })
        ).rejects.toThrow('Pi sub-agent "helper" cannot share "claude-sonnet-5" with incompatible reasoning settings');
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      });

      it.each(["xhigh", "low", undefined])("checks a main-only selection against a shared child with effort=%s", async effort => {
        process.env.GH_AW_PI_MODEL = "copilot/auto";
        const agentsDir = path.join(process.env.GH_AW_PI_STAGING_DIR, "agents");
        fs.rmSync(path.join(agentsDir, "reviewer.md"));
        writeAgentFixture(path.join(agentsDir, "helper.md"), { name: "helper", model: effort ? `claude-sonnet-5?effort=${effort}` : undefined }, "Help.");
        const fetchSelectModel = vi.fn(async () => selectedResponse({ endpoint: "/chat/completions", effort: "xhigh" }));
        const launch = runAutomatic({
          loadSDK: async () => ({
            ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
          }),
          fetchSelectModel,
        });
        if (effort === "xhigh") {
          await expect(launch).rejects.toThrow('Pi sub-agent "helper" cannot share "claude-sonnet-5" with incompatible reasoning settings');
          expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
        } else {
          await launch;
          const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
          expect(models).toHaveLength(1);
          expect(models[0].thinkingLevelMap.xhigh).toBe("xhigh");
        }
        expect(fetchSelectModel).toHaveBeenCalledTimes(1);
      });

      it.each([
        [{ endpoint: "/v1/messages" }, "shared aw-gateway entry uses openai-responses"],
        [{ endpoint: "/responses", effort: null }, "incompatible reasoning settings"],
      ])("rejects a child selection conflicting with the parent's model entry: %j", async (selection, message) => {
        await expect(runAutomatic({ fetchSelectModel: async () => selectedResponse({ wire_model: "gpt-5.6-luna", ...selection }) })).rejects.toThrow(message);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
        const { events } = collectUnifiedSession({ rootDir: tmpDir, engine: "pi", render: false });
        expect(events.find(event => event.type === "model.resolution" && event.data?.role === "reviewer")?.data).toMatchObject({
          resolved_model: null,
          status: "failed",
          cause: "no_eligible_candidate",
          selection_source: "tier_fallback",
        });
      });

      it("reselects only the conflicting child and publishes its final choice", async () => {
        process.env.GH_AW_PI_MODEL = "copilot/claude-sonnet-5";
        const agentsDir = path.join(process.env.GH_AW_PI_STAGING_DIR, "agents");
        writeAgentFixture(path.join(agentsDir, "reviewer.md"), { name: "reviewer", model: "auto?effort=high" }, "Review.");
        writeAgentFixture(path.join(agentsDir, "writer.md"), { name: "writer", model: "claude-haiku-4.5" }, "Write.");
        const models = ["claude-sonnet-5", "claude-haiku-4.5", "claude-opus-4.8", "disabled-model"];
        const fetchReflect = async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [
              { provider: "anthropic", configured: true, models: ["other-provider-model"] },
              { provider: "copilot", configured: true, port: 10002, models, routing_models: [{ model_id: "disabled-model", automatic_selection_eligible: false }] },
            ],
            model_selector: { endpoint: "/select-model", method: "POST" },
          },
        });
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse())
          .mockResolvedValueOnce(selectedResponse({ wire_model: "claude-haiku-4.5" }))
          .mockImplementationOnce(async () => {
            const records = JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "model-resolution.json"), "utf8"));
            expect(records.find(record => record.role === "reviewer")).toBeUndefined();
            return selectedResponse({ wire_model: "claude-opus-4.8", tier: "premium" });
          });
        await runAutomatic({
          fetchReflect,
          fetchSelectModel,
          piSupportsMax: false,
          loadSDK: async () => ({
            ModelRuntime: {
              create: async () => ({
                getModel: (_provider, id) => (id === "claude-haiku-4.5" ? { id, api: "openai-completions", reasoning: false } : catalog.find(model => model.id === id)),
              }),
            },
          }),
        });

        const requests = fetchSelectModel.mock.calls.map(([, request]) => JSON.parse(request.body));
        expect(requests[0]).toMatchObject({ provider: "copilot", supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh"], effort_override: "high" });
        expect(requests).toEqual([requests[0], { ...requests[0], candidate_models: ["claude-haiku-4.5", "claude-opus-4.8"] }, { ...requests[0], candidate_models: ["claude-opus-4.8"] }]);
        const gateway = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"];
        expect(gateway.api).toBe("openai-completions");
        expect(gateway.models).toMatchObject([
          { id: "claude-sonnet-5", reasoning: false },
          { id: "claude-opus-4.8", api: "anthropic-messages", reasoning: true, thinkingLevelMap: { high: "high" } },
          { id: "claude-haiku-4.5", api: "openai-completions", reasoning: false },
        ]);
        const subagents = JSON.parse(fs.readFileSync(path.join(tmpDir, "subagents.json"), "utf8"));
        expect(subagents).toMatchObject([
          { name: "helper", model: "aw-gateway/claude-sonnet-5" },
          { name: "reviewer", model: "aw-gateway/claude-opus-4.8", selectedEndpoint: "/v1/messages", thinking: "high" },
          { name: "writer", model: "aw-gateway/claude-haiku-4.5" },
        ]);

        writeUnifiedSession({ rootDir: tmpDir, engine: "pi" });
        const events = fs
          .readFileSync(path.join(tmpDir, "usage", "aw_session.jsonl"), "utf8")
          .trim()
          .split("\n")
          .map(line => JSON.parse(line));
        const reviewerResolutions = events.filter(event => event.type === "model.resolution" && event.data?.role === "reviewer");
        expect(reviewerResolutions.map(event => event.data)).toEqual([
          {
            engine: "pi",
            role: "reviewer",
            configured_model: "auto?effort=high",
            resolved_model: "claude-opus-4.8",
            provider: "copilot",
            status: "resolved",
            cause: null,
            effort: "high",
            tier: "premium",
            selection_source: "tier_fallback",
          },
        ]);
      });

      it("refreshes an incomplete discovery snapshot once and uses it to check a pinned sibling", async () => {
        process.env.GH_AW_PI_MODEL = "copilot/auto";
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5" }, "Help.");
        const model_selector = { endpoint: "/select-model", method: "POST" };
        const fetchReflect = vi
          .fn()
          .mockResolvedValueOnce({ ok: true, reflectData: { models_fetch_complete: false, model_selector } })
          .mockResolvedValueOnce({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              model_selector,
              endpoints: [
                {
                  provider: "copilot",
                  configured: true,
                  port: 10002,
                  model_metadata: [
                    { id: "gpt-5.6-luna", pricing: { default: { input: 1, threshold: 272000 }, long_context: { input: 2 } } },
                    { id: "claude-sonnet-5", pricing: { default: { input: 1, threshold: 200000 }, long_context: { input: 2 } } },
                  ],
                  models: ["gpt-5.6-luna", "claude-sonnet-5"],
                  routing_models: [{ model_id: "claude-sonnet-5", supported_reasoning_efforts: [] }],
                },
              ],
            },
          });
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse({ wire_model: "gpt-5.6-luna", endpoint: "/responses" }))
          .mockResolvedValueOnce(selectedResponse({ wire_model: "gpt-5.6-luna", endpoint: "/responses", effort: null }))
          .mockResolvedValueOnce(selectedResponse({ endpoint: "/chat/completions", effort: null }));
        await runAutomatic({
          fetchReflect,
          fetchSelectModel,
          loadSDK: async () => ({
            ModelRuntime: { create: async () => ({ getModel: (_provider, id) => ({ ...catalog.find(model => model.id === id), reasoning: true }) }) },
          }),
        });
        expect(fetchReflect).toHaveBeenCalledTimes(2);
        expect(JSON.parse(fetchSelectModel.mock.calls[2][1].body).candidate_models).toEqual(["claude-sonnet-5"]);
        const agents = JSON.parse(fs.readFileSync(path.join(tmpDir, "subagents.json"), "utf8"));
        expect(agents.find(agent => agent.name === "helper")).toMatchObject({ modelId: "claude-sonnet-5" });
        expect(agents.find(agent => agent.name === "reviewer")).toMatchObject({ modelId: "claude-sonnet-5", thinking: "off" });
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models.find(model => model.id === "gpt-5.6-luna").contextWindow).toBe(272000);
        expect(models.find(model => model.id === "claude-sonnet-5")).toMatchObject({ api: "openai-completions", reasoning: false, contextWindow: 200000 });
      });

      it("keeps the original conflict when AWF has no eligible alternative", async () => {
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse({ wire_model: "gpt-5.6-luna", endpoint: "/responses", effort: null }))
          .mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ status: "no_eligible_candidate", provider: "copilot" }) });
        await expect(runAutomatic({ fetchSelectModel })).rejects.toThrow('Pi sub-agent "reviewer" cannot share "gpt-5.6-luna" with incompatible reasoning settings');
        expect(fetchSelectModel).toHaveBeenCalledTimes(2);
        expect(JSON.parse(fetchSelectModel.mock.calls[1][1].body).candidate_models).toEqual(["claude-sonnet-5"]);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
        const { events } = collectUnifiedSession({ rootDir: tmpDir, engine: "pi", render: false });
        const reviewerResolution = events.find(event => event.type === "model.resolution" && event.data?.role === "reviewer");
        expect(reviewerResolution?.data).toMatchObject({ resolved_model: null, status: "failed", cause: "no_eligible_candidate" });
      });

      it("keeps the initial child choice when refreshed capabilities show it can share a pin", async () => {
        process.env.GH_AW_PI_MODEL = "copilot/auto";
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "claude-sonnet-5" }, "Help.");
        const model_selector = { endpoint: "/select-model", method: "POST" };
        const fetchReflect = vi
          .fn()
          .mockResolvedValueOnce({ ok: true, reflectData: { models_fetch_complete: false, model_selector } })
          .mockResolvedValueOnce({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              model_selector,
              endpoints: [
                {
                  provider: "copilot",
                  configured: true,
                  models: ["gpt-5.6-luna", "claude-sonnet-5"],
                  routing_models: [{ model_id: "claude-sonnet-5", supported_reasoning_efforts: ["high"] }],
                },
              ],
            },
          });
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse({ wire_model: "gpt-5.6-luna", endpoint: "/responses" }))
          .mockResolvedValueOnce(selectedResponse({ endpoint: "/chat/completions" }));
        await runAutomatic({ fetchReflect, fetchSelectModel });
        expect(fetchReflect).toHaveBeenCalledTimes(2);
        expect(fetchSelectModel).toHaveBeenCalledTimes(2);
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models.find(model => model.id === "claude-sonnet-5")).toMatchObject({ api: "openai-completions", reasoning: true, thinkingLevelMap: { high: "high" } });
      });

      it("retains a namespaced candidate beyond AWF's 64-pattern request limit", async () => {
        const namespacedId = "vendor/review-model";
        const alternatives = [...Array.from({ length: 64 }, (_, i) => `review-model-${i + 1}`), namespacedId];
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse({ wire_model: "gpt-5.6-luna", endpoint: "/responses", effort: null }))
          .mockResolvedValueOnce({ ok: true, status: 200, json: async () => ({ status: "no_eligible_candidate", provider: "copilot" }) })
          .mockResolvedValueOnce(selectedResponse({ wire_model: namespacedId, effort: null }));
        await runAutomatic({
          fetchSelectModel,
          fetchReflect: async () => ({
            ok: true,
            reflectData: {
              models_fetch_complete: true,
              endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.6-luna", ...alternatives] }],
              model_selector: { endpoint: "/select-model", method: "POST" },
            },
          }),
        });
        expect(fetchSelectModel.mock.calls.map(([, request]) => JSON.parse(request.body).candidate_models)).toEqual([undefined, alternatives.slice(0, 64), alternatives.slice(64)]);
        const agents = JSON.parse(fs.readFileSync(path.join(tmpDir, "subagents.json"), "utf8"));
        expect(agents.find(agent => agent.name === "reviewer")).toMatchObject({ modelId: namespacedId, model: `aw-gateway/${namespacedId}` });
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models).toContainEqual(expect.objectContaining({ id: namespacedId, api: "anthropic-messages" }));
      });

      it("shares a compatible parent model entry without dropping either child's selected thinking level", async () => {
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "auto" }, "Help.");
        const selection = { wire_model: "gpt-5.6-luna", endpoint: "/responses" };
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse({ ...selection, effort: "xhigh" }))
          .mockResolvedValueOnce(selectedResponse({ ...selection, effort: "max" }));
        await runAutomatic({ fetchSelectModel });
        const models = JSON.parse(fs.readFileSync(path.join(tmpDir, "models.json"), "utf8")).providers["aw-gateway"].models;
        expect(models).toHaveLength(1);
        expect(models[0]).toMatchObject({ id: "gpt-5.6-luna", reasoning: true, thinkingLevelMap: { xhigh: "xhigh", max: "max" } });
      });

      it.each([
        [{ endpoint: "/responses" }, "shared aw-gateway entry"],
        [{ effort: null }, "incompatible reasoning settings"],
      ])("rejects incompatible shared model selections: %j", async (second, message) => {
        writeAgentFixture(path.join(process.env.GH_AW_PI_STAGING_DIR, "agents/helper.md"), { name: "helper", model: "auto" }, "Help.");
        const fetchSelectModel = vi.fn().mockResolvedValueOnce(selectedResponse()).mockResolvedValueOnce(selectedResponse(second));
        await expect(runAutomatic({ fetchSelectModel })).rejects.toThrow(message);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
      });

      it("passes the configured API constraint to the child selector", async () => {
        process.env.GH_AW_PI_CONFIG = JSON.stringify({ model: { api: "openai-responses" } });
        const fetchSelectModel = vi.fn(async () => selectedResponse({ endpoint: "/responses" }));
        await runAutomatic({ fetchSelectModel });
        expect(JSON.parse(fetchSelectModel.mock.calls[0][1].body).endpoints).toEqual(["/responses"]);
      });

      it("records a failed resolution when a conflicting child has no catalogue alternatives to retry", async () => {
        const fetchSelectModel = vi.fn(async () => selectedResponse({ wire_model: "gpt-5.6-luna", endpoint: "/v1/messages" }));
        await expect(
          runAutomatic({
            fetchReflect: async () => ({
              ok: true,
              reflectData: {
                models_fetch_complete: true,
                endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.6-luna"] }],
                model_selector: { endpoint: "/select-model", method: "POST" },
              },
            }),
            fetchSelectModel,
          })
        ).rejects.toThrow("shared aw-gateway entry uses openai-responses");
        expect(fetchSelectModel).toHaveBeenCalledTimes(1);
        const { events } = collectUnifiedSession({ rootDir: tmpDir, engine: "pi", render: false });
        expect(events.find(event => event.type === "model.resolution" && event.data?.role === "reviewer")?.data).toMatchObject({
          resolved_model: null,
          status: "failed",
          cause: "no_eligible_candidate",
          selection_source: "tier_fallback",
        });
      });

      it("does not refresh /reflect and retry child selection after a rejected out-of-contract answer", async () => {
        const fetchReflect = vi.fn(async () => ({
          ok: true,
          reflectData: {
            models_fetch_complete: true,
            endpoints: [{ provider: "copilot", configured: true, port: 10002, models: ["gpt-5.6-luna", "claude-sonnet-5"] }],
            model_selector: { endpoint: "/select-model", method: "POST" },
          },
        }));
        const fetchSelectModel = vi
          .fn()
          .mockResolvedValueOnce(selectedResponse({ provider: "openai" }))
          .mockResolvedValueOnce(selectedResponse());
        await expect(runAutomatic({ fetchReflect, fetchSelectModel })).rejects.toThrow(/provider "openai"/);
        expect(fetchReflect).toHaveBeenCalledTimes(1);
        expect(fetchSelectModel).toHaveBeenCalledTimes(1);
        expect(fs.existsSync(path.join(tmpDir, "models.json"))).toBe(false);
        const { events } = collectUnifiedSession({ rootDir: tmpDir, engine: "pi", render: false });
        expect(events.find(event => event.type === "model.resolution" && event.data?.role === "reviewer")?.data).toMatchObject({
          resolved_model: null,
          status: "failed",
          cause: "catalog_unavailable",
          selection_source: "tier_fallback",
        });
      });
    });
  });
});
