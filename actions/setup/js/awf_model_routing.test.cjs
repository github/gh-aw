import { describe, expect, it, vi } from "vitest";
import { createRequire } from "module";
import fs from "fs";
import os from "os";
import path from "path";

const require = createRequire(import.meta.url);
const { ROUTING_REASONING_EFFORTS, getAWFModelRoutingFailureCode, mapAWFRoutingEffort, recordAWFModelRoutingOutcome, resolveAWFModelRoutingSelection, resolveAWFRoutingProvider, routingEndpointPaths } = require("./awf_model_routing.cjs");
const reflectFixtures = require("./fixtures/model_resolution_reflect.cjs");

const reflectData = {
  endpoints: [{ provider: "github", configured: true, models: ["claude-opus-5", "gpt-5.6-sol"] }],
  routing: {
    status: "selected",
    selection: { provider: "github", model: "github-copilot/claude-opus-5", wire_model: "claude-opus-5", effort: "high", endpoint: "/v1/messages" },
  },
};

describe("awf_model_routing.cjs", () => {
  it("resolves the routing provider from the engine and its resolved LLM provider", () => {
    expect(resolveAWFRoutingProvider("claude", undefined)).toBe("anthropic");
    expect(resolveAWFRoutingProvider("claude", "anthropic")).toBe("anthropic");
    expect(resolveAWFRoutingProvider("claude", "github")).toBe("github");
    expect(resolveAWFRoutingProvider("claude", "openai")).toBe("");
    expect(resolveAWFRoutingProvider("codex", "")).toBe("openai");
    expect(resolveAWFRoutingProvider("codex", "copilot")).toBe("github");
    expect(resolveAWFRoutingProvider("codex", "anthropic")).toBe("");
    expect(resolveAWFRoutingProvider("copilot", undefined)).toBe("github");
    expect(resolveAWFRoutingProvider("pi", "anthropic")).toBe("");
  });

  it("maps native protocol names and paths to routing endpoints", () => {
    expect(routingEndpointPaths(["messages"])).toEqual(["/v1/messages"]);
    expect(routingEndpointPaths(["chat_completions", "responses"])).toEqual(["/chat/completions", "/responses"]);
    expect(routingEndpointPaths(["/v1/responses", "/chat/completions", "/v1/messages", "embeddings", 7])).toEqual(["/responses", "/chat/completions", "/v1/messages"]);
  });

  it("keeps Copilot selections on the default GitHub provider", () => {
    const anthropic = { ...reflectData, endpoints: [{ provider: "anthropic", configured: true, models: ["claude-opus-5"] }] };
    expect(resolveAWFModelRoutingSelection(anthropic, true, ["/v1/messages"], true).error).toContain("unavailable Copilot wire model");
    expect(resolveAWFModelRoutingSelection(reflectData, true, ["/v1/messages"], true, "anthropic").error).toContain("native routing does not cross providers");
    expect(resolveAWFModelRoutingSelection(reflectData, true, ["/v1/messages"], true, "gemini").error).toContain("not supported by this engine");
  });

  it("accepts the AWF effort set and validates endpoint compatibility", () => {
    expect(ROUTING_REASONING_EFFORTS).toEqual(["none", "minimal", "low", "medium", "high", "xhigh", "max"]);
    expect(resolveAWFModelRoutingSelection(reflectData, true, ["/v1/messages"]).selection).toMatchObject({
      wire_model: "claude-opus-5",
      endpoint: "/v1/messages",
      effort: "high",
    });
    expect(resolveAWFModelRoutingSelection(reflectData, true, ["/responses"]).error).toContain("not supported by this engine");
  });

  it("uses an engine-compatible endpoint from complete routing metadata and preserves AWF's selection", () => {
    const reflect = {
      ...reflectData,
      models_fetch_complete: true,
      endpoints: [
        {
          ...reflectData.endpoints[0],
          provider: "copilot",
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
        ...reflectData.routing,
        selection: { ...reflectData.routing.selection, endpoint: "/chat/completions" },
      },
    };
    expect(resolveAWFModelRoutingSelection(reflect, true, ["/v1/messages"], true).selection).toMatchObject({
      endpoint: "/v1/messages",
      selected_endpoint: "/chat/completions",
    });
  });

  it("fails closed when multiple configured GitHub endpoints list the routed model", () => {
    const reflect = {
      ...reflectData,
      endpoints: [
        {
          provider: "copilot",
          configured: true,
          models: ["claude-opus-5"],
          routing_models: [{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] }],
        },
        {
          provider: "github",
          configured: true,
          models: ["claude-opus-5"],
          routing_models: [{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] }],
        },
      ],
    };
    const result = resolveAWFModelRoutingSelection(reflect, true, ["/v1/messages"]);
    expect(result.selection).toBeNull();
    expect(result.error).toContain("model claude-opus-5");
    expect(result.error).toContain("[copilot, github]");
  });

  it.each([
    [[{ model_id: "claude-opus-5", candidate_metadata_complete: false, supported_endpoints: ["/v1/messages"] }], "metadata is incomplete"],
    [
      [
        { model_id: "claude-opus-5", supported_endpoints: ["/v1/messages"] },
        { model_id: "claude-haiku-4.5", candidate_metadata_complete: true, supported_endpoints: ["/v1/messages"] },
      ],
      "metadata is incomplete",
    ],
    [[{ model_id: "claude-opus-5", candidate_metadata_complete: true, supported_endpoints: ["/responses"] }], "advertises endpoints"],
    [[], "metadata is incomplete"],
  ])("fails closed when the model endpoint metadata cannot verify a compatible endpoint: %s", (routing_models, error) => {
    const reflect = {
      ...reflectData,
      endpoints: [{ ...reflectData.endpoints[0], routing_models }],
      routing: { ...reflectData.routing, selection: { ...reflectData.routing.selection, endpoint: "/chat/completions" } },
    };
    expect(resolveAWFModelRoutingSelection(reflect, true, ["/v1/messages"], true).error).toContain(error);
  });

  it("checks routed model availability only against configured GitHub provider aliases", () => {
    const mixedProviders = {
      ...reflectData,
      endpoints: [
        { provider: "openai", configured: true, models: ["claude-opus-5"] },
        { provider: "github-copilot", configured: true, models: ["gpt-5.6-sol"] },
      ],
    };
    expect(resolveAWFModelRoutingSelection(mixedProviders, true, ["/v1/messages"]).error).toContain("unavailable Copilot wire model");
  });

  it.each([
    [null, null],
    ["none", "off"],
    ["minimal", "minimal"],
    ["max", "max"],
  ])("maps Pi effort %s to %s", (input, expected) => {
    expect(mapAWFRoutingEffort("pi", input)).toEqual({ effort: expected, error: null });
  });

  it.each(ROUTING_REASONING_EFFORTS)("preserves the %s effort for Copilot", effort => {
    expect(mapAWFRoutingEffort("copilot", effort)).toEqual({ effort, error: null });
  });

  it("records successful and refused harness outcomes only when routing is enabled", () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-routing-outcome-"));
    const env = { GH_AW_MODEL_ROUTING: "1", GH_AW_TMP_DIR: tmpDir };
    const recordPath = path.join(tmpDir, "agent", "awf-routing-outcome.json");
    try {
      expect(
        recordAWFModelRoutingOutcome(
          {
            status: "selected",
            wire_model: "gpt-5.6-luna",
            endpoint: "/responses",
            selected_endpoint: "/chat/completions",
            effort: "high",
            applied_effort: "high",
          },
          env
        )
      ).toBe(true);
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject({
        status: "selected",
        wire_model: "gpt-5.6-luna",
        endpoint: "/responses",
        selected_endpoint: "/chat/completions",
        effort: "high",
        applied_effort: "high",
      });
      expect(recordAWFModelRoutingOutcome({ status: "selected", wire_model: "gpt-5.6-luna", endpoint: "/invalid", selected_endpoint: "\n" }, env)).toBe(true);
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).not.toHaveProperty("endpoint");
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).not.toHaveProperty("selected_endpoint");
      expect(recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_effort" }, env)).toBe(true);
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject({ status: "rejected", failure_code: "unsupported_effort" });
      expect(recordAWFModelRoutingOutcome({ status: "selected", wire_model: "gpt-5.6-luna\nrouted: false" }, env)).toBe(false);
      expect(recordAWFModelRoutingOutcome({ status: "selected", wire_model: "gpt-5.6-luna" }, { ...env, GH_AW_MODEL_ROUTING: "0" })).toBe(false);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each([
    ["claude", "none"],
    ["claude", "minimal"],
  ])("rejects unsupported %s effort %s", (engine, effort) => {
    expect(mapAWFRoutingEffort(engine, effort).error).toContain(`"${effort}"`);
  });

  it.each(["none", "max"])("maps a selected Codex %s effort unchanged", effort => {
    // Derived fixture: recorded /reflect with an added selected routing block.
    const selected = resolveAWFModelRoutingSelection(reflectFixtures.withRoutingSelection("gpt-5.6-luna", effort), true, ["/responses"], true);
    expect(selected.error).toBeNull();
    expect(selected.selection).toMatchObject({ wire_model: "gpt-5.6-luna", effort, endpoint: "/responses" });
    expect(mapAWFRoutingEffort("codex", selected.selection.effort)).toEqual({ effort, error: null });
  });

  it("codex_routing_effort_contract_requires_pin_review", () => {
    // Reviewed pair: Codex 0.172.0 preserves all seven AWF routing-contract efforts unchanged
    // (openai/codex rust-v0.172.0 codex-rs/protocol/src/openai_models.rs). Its additional parser
    // values remain outside this contract. Both values are hard-coded on purpose; a pin bump must
    // re-review the model-selection capabilities in pkg/workflow/data/engines/codex.md.
    const reviewedCodexVersion = "0.172.0";
    const reviewedCodexEfforts = ["none", "minimal", "low", "medium", "high", "xhigh", "max"];
    const versionConstants = fs.readFileSync(new URL("../../../pkg/constants/version_constants.go", import.meta.url), "utf8");
    const pinned = versionConstants.match(/^const DefaultCodexVersion Version = "([^"]+)"/m)?.[1];
    expect(
      pinned,
      `Review required: DefaultCodexVersion is ${pinned}, but the supported-efforts list in pkg/workflow/data/engines/codex.md was reviewed for ${reviewedCodexVersion}. Check the Codex ReasoningEffort parser, then update the definition and this test together.`
    ).toBe(reviewedCodexVersion);
    expect(reviewedCodexEfforts.filter(effort => mapAWFRoutingEffort("codex", effort).error === null)).toEqual(reviewedCodexEfforts);
    for (const effort of reviewedCodexEfforts) expect(mapAWFRoutingEffort("codex", effort)).toEqual({ effort, error: null });
    for (const effort of ["ultra", "persistent", "off", "custom"]) expect(mapAWFRoutingEffort("codex", effort).error).toContain(`"${effort}"`);
  });

  it("ships a model_routing_engines.json copy identical to pkg/workflow/data/model_routing_engines.json", () => {
    expect(fs.readFileSync(path.join(__dirname, "model_routing_engines.json"), "utf8")).toBe(fs.readFileSync(path.join(__dirname, "../../../pkg/workflow/data/model_routing_engines.json"), "utf8"));
  });

  it.each([
    ["missing", {}],
    ["not an array", { supported_efforts: "low" }],
    ["an unknown effort", { supported_efforts: ["ultra"] }],
  ])("rejects routing metadata with supported_efforts %s", (_label, fields) => {
    const modulePath = require.resolve("./awf_model_routing.cjs");
    const cachedModule = require.cache[modulePath];
    const { engines } = require("./model_routing_engines.json");
    const { goose } = engines;
    try {
      engines.goose = { endpoints: goose.endpoints, ...fields };
      delete require.cache[modulePath];
      expect(() => require(modulePath)).toThrow(/Invalid supported_efforts for the goose engine/);
    } finally {
      engines.goose = goose;
      require.cache[modulePath] = cachedModule;
    }
  });

  it("engine_capability_table_drives_policies_efforts_and_selector_constraints", () => {
    const table = JSON.parse(fs.readFileSync(path.join(__dirname, "model_routing_engines.json"), "utf8"));
    const { getAWFModelRoutingPolicy, getAWFSelectorConstraints } = require("./awf_model_routing.cjs");
    expect(ROUTING_REASONING_EFFORTS).toEqual(table.reasoning_efforts);
    for (const [engine, entry] of Object.entries(table.engines)) {
      const policy = getAWFModelRoutingPolicy(engine);
      expect(Object.isFrozen(policy)).toBe(true);
      expect(Object.isFrozen(policy.endpoints)).toBe(true);
      expect(Object.isFrozen(policy.supportedEfforts)).toBe(true);
      expect(Object.isFrozen(policy.effortMap)).toBe(true);
      expect(policy.endpoints).toEqual(entry.endpoints);
      expect(policy.allowEndpointOverride).toBe(Boolean(entry.allow_endpoint_override));
      expect(policy.supportedEfforts).toEqual(entry.supported_efforts);
      expect(policy.candidateModels).toEqual(entry.candidate_models || null);
      for (const effort of table.reasoning_efforts) {
        const expected =
          Array.isArray(entry.supported_efforts) && entry.supported_efforts.includes(effort)
            ? { effort: entry.effort_map?.[effort] ?? effort, error: null }
            : { effort: null, error: `AWF model routing effort "${effort}" is not supported by the ${engine} engine` };
        expect(mapAWFRoutingEffort(engine, effort)).toEqual(expected);
      }
      expect(mapAWFRoutingEffort(engine, null)).toEqual({ effort: null, error: null });
      expect(getAWFSelectorConstraints({ engine, provider: "github" })).toEqual({
        provider: "copilot",
        endpoints: entry.endpoints,
        candidate_models: entry.candidate_models || null,
        supported_efforts: entry.supported_efforts,
      });
    }
    expect(getAWFModelRoutingPolicy("unknown")).toMatchObject({ endpoints: [], allowEndpointOverride: false, supportedEfforts: [], candidateModels: null });
    expect(mapAWFRoutingEffort("unknown", "high").error).toBe('AWF model routing effort "high" is not supported by the unknown engine');
    expect(resolveAWFModelRoutingSelection(reflectFixtures.withRoutingSelection("gpt-5.6-luna", null), true, ["/responses"], true).selection?.effort).toBeNull();
    expect(resolveAWFModelRoutingSelection(reflectFixtures.withRoutingSelection("gpt-5.6-luna", "ultra"), true, ["/responses"], true).error).toBe("AWF /reflect returned unsupported reasoning effort ultra");
    expect(getAWFModelRoutingFailureCode("AWF /reflect returned unsupported reasoning effort ultra")).toBe("invalid_selection");
  });

  it.each([
    [null, "required model-routing selection"],
    [{ routing: { status: "pending" } }, "pending"],
    [{ ...reflectData, routing: { ...reflectData.routing, selection: { ...reflectData.routing.selection, endpoint: "/responses" } } }, "not supported by this engine"],
    [{ ...reflectData, endpoints: [{ provider: "github", configured: true, models: ["gpt-5.6-sol"] }] }, "unavailable Copilot wire model"],
  ])("fails closed for incomplete routing data", (data, message) => {
    expect(resolveAWFModelRoutingSelection(data, true, ["/v1/messages"]).error).toContain(message);
  });
});

describe("AWF POST /select-model tier selector core", () => {
  const { hasAWFModelSelector, canUseAWFMainModelSelector, hasAWFModelRecovery, parseAutomaticModelSelector, getAWFSelectorConstraints, selectModelFromAWF } = require("./awf_model_routing.cjs");
  const { ModelAliasResolutionError } = require("./resolve_model_alias.cjs");

  it("detects unshadowed automatic spellings and preserves shadowed/authored overrides", () => {
    expect(parseAutomaticModelSelector("")).toEqual({ configuredModel: "", providerPrefix: "", effortOverride: null });
    expect(parseAutomaticModelSelector("auto")).toEqual({ configuredModel: "auto", providerPrefix: "", effortOverride: null });
    expect(parseAutomaticModelSelector("copilot/auto")).toEqual({ configuredModel: "copilot/auto", providerPrefix: "copilot", effortOverride: null });
    expect(parseAutomaticModelSelector("github-copilot/auto?effort=high")).toEqual({ configuredModel: "github-copilot/auto?effort=high", providerPrefix: "copilot", effortOverride: "high" });
    expect(parseAutomaticModelSelector("openai/auto", { engineProvider: "openai" })).toEqual({ configuredModel: "openai/auto", providerPrefix: "openai", effortOverride: null });
    expect(parseAutomaticModelSelector("cursor/auto", { engineProvider: "copilot" })).toBeNull();
    expect(parseAutomaticModelSelector("gpt-5.6-luna")).toBeNull();
    // Detection and sub-agent callers disable empty-model automatic selection.
    expect(parseAutomaticModelSelector("", { allowEmpty: false })).toBeNull();
    expect(parseAutomaticModelSelector("auto", { allowEmpty: false })).toEqual({ configuredModel: "auto", providerPrefix: "", effortOverride: null });
    // Authored "" default alias blocks automatic empty-model selection.
    expect(parseAutomaticModelSelector("", { aliasMap: { "": ["copilot/gpt-5.6-luna"] } })).toBeNull();
    // Workflow-defined models.auto shadows built-in auto.
    expect(parseAutomaticModelSelector("auto", { aliasMap: { auto: ["copilot/gpt-5.6-luna"] } })).toBeNull();
    // Built-in auto ["copilot/auto", "large"] does not shadow automatic selection.
    expect(parseAutomaticModelSelector("auto", { aliasMap: { auto: ["copilot/auto", "large"] } })).not.toBeNull();
  });

  it("matches routed static launch constraints across copilot, claude, codex, and pi", () => {
    expect(getAWFSelectorConstraints({ engine: "copilot", driver: "cli", provider: "github" })).toEqual({
      provider: "copilot",
      endpoints: ["/responses", "/chat/completions"],
      candidate_models: null,
      supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
    });
    expect(getAWFSelectorConstraints({ engine: "copilot", driver: "cli", provider: "github", wireApi: "responses" }).endpoints).toEqual(["/responses"]);
    expect(getAWFSelectorConstraints({ engine: "copilot", driver: "sdk", provider: "anthropic" }).endpoints).toEqual(["/v1/messages"]);
    expect(getAWFSelectorConstraints({ engine: "claude", provider: "github" })).toEqual({
      provider: "copilot",
      endpoints: ["/v1/messages"],
      candidate_models: ["claude-*"],
      supported_efforts: ["low", "medium", "high", "xhigh", "max"],
    });
    expect(getAWFSelectorConstraints({ engine: "codex", provider: "openai" })).toEqual({
      provider: "openai",
      endpoints: ["/responses"],
      candidate_models: null,
      supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
    });
    expect(getAWFSelectorConstraints({ engine: "pi", provider: "github", piModelApi: "anthropic-messages", piSupportsMax: false })).toEqual({
      provider: "copilot",
      endpoints: ["/v1/messages"],
      candidate_models: null,
      supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh"],
    });
    expect(getAWFSelectorConstraints({ engine: "copilot", provider: "github", candidateModels: ["claude-*"] }).candidate_models).toEqual(["claude-*"]);
  });

  it("checks AWF recovery/fallback ownership from model_fallback_effective and fallbackModels", () => {
    expect(hasAWFModelRecovery({ model_fallback_effective: { copilot: { enabled: true, suppressed: false } } }, "github")).toBe(true);
    expect(hasAWFModelRecovery({ model_fallback_effective: { copilot: { enabled: false, suppressed: true, suppression_reason: "explicit_fallback_chain" } } }, "copilot")).toBe(true);
    // Compiler emits apiProxy.fallbackModels alongside modelFallback.enabled: false (AWF reflects enabled: false, suppressed: false).
    expect(hasAWFModelRecovery({ model_fallback_effective: { copilot: { enabled: false, suppressed: false } } }, "copilot", { apiProxy: { fallbackModels: ["gpt-5.6-luna"], modelFallback: { enabled: false } } })).toBe(true);
    expect(hasAWFModelRecovery({ model_fallback_effective: { copilot: { enabled: false, suppressed: true, suppression_reason: "copilot_standard_authoritative" } } }, "copilot")).toBe(false);
    expect(hasAWFModelRecovery({ model_fallback_effective: { copilot: { enabled: false, suppressed: false } } }, "copilot")).toBe(false);
    expect(hasAWFModelRecovery({}, "copilot", { apiProxy: { fallbackModels: ["gpt-5.6-luna"] } })).toBe(true);
    // Provider-prefixed fallbackModels only authorize recovery for the matching provider.
    expect(hasAWFModelRecovery({}, "copilot", { apiProxy: { fallbackModels: ["openai/gpt-5.6-luna"] } })).toBe(false);
    expect(hasAWFModelRecovery({}, "openai", { apiProxy: { fallbackModels: ["openai/gpt-5.6-luna"] } })).toBe(true);
    expect(hasAWFModelRecovery({}, "copilot", {})).toBe(false);
  });

  it("gates selector strictly to agent/detection phases, sandboxed AWF, and enabled model catalog", () => {
    const reflect = { model_selector: { endpoint: "/select-model", method: "POST" } };
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1" })).toBe(true);
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "agent" })).toBe(true);
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection" })).toBe(true);
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "DETECTION" })).toBe(true);
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "evals" })).toBe(false);
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1", GH_AW_PHASE: "detection", GH_AW_MODEL_CATALOG: "false" })).toBe(false);
    expect(canUseAWFMainModelSelector(reflect, { AWF_REFLECT_ENABLED: "1", GH_AW_MODEL_CATALOG: "false" })).toBe(false);
    expect(canUseAWFMainModelSelector(reflect, {})).toBe(false);
  });

  it("logs role=detection and keeps agent/model-resolution.json untouched during detection phase", async () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-select-detection-"));
    try {
      const selectorReflect = { model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] } };
      const logs = [];
      const selected = await selectModelFromAWF({
        engine: "copilot",
        provider: "github",
        configuredModel: "auto",
        reflectData: selectorReflect,
        env: { GH_AW_PHASE: "detection", GH_AW_TMP_DIR: tmpDir },
        logger: msg => logs.push(msg),
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({
            status: "selected",
            provider: "copilot",
            wire_model: "gpt-6-sol",
            endpoint: "/responses",
            effort: "medium",
            tier: "standard",
            selection_source: "tier_fallback",
          }),
        }),
      });
      expect(selected.status).toBe("selected");
      expect(logs.join("\n")).toContain("role=detection");
      expect(fs.existsSync(path.join(tmpDir, "agent", "model-resolution.json"))).toBe(false);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each(["https://example.invalid/select-model", "//example.invalid/select-model", "http://[", "/not-the-selector", "/select-model?unexpected", "/select-model#unexpected"])(
    "rejects selector endpoint %s without sending a request",
    async endpoint => {
      const fetchImpl = vi.fn();
      const logger = vi.fn();
      const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-select-endpoint-"));
      try {
        await expect(
          selectModelFromAWF({
            engine: "goose",
            provider: "copilot",
            configuredModel: "copilot/auto",
            reflectData: { model_selector: { endpoint, method: "POST" } },
            env: { GH_AW_TMP_DIR: tmpDir },
            logger,
            fetchImpl,
          })
        ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
        expect(fetchImpl).not.toHaveBeenCalled();
        expect(logger).toHaveBeenCalledWith(expect.stringContaining("model selector: POST error"));
        expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"))).toMatchObject([{ status: "failed", cause: "catalog_unavailable" }]);
      } finally {
        fs.rmSync(tmpDir, { recursive: true, force: true });
      }
    }
  );

  it("handles selected, unsupported_provider, catalog_unavailable, and terminal no_eligible_candidate", async () => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-select-model-"));
    try {
      const selectorReflect = { model_selector: { endpoint: "/select-model", method: "POST", supported_providers: ["copilot"] } };
      expect(hasAWFModelSelector(selectorReflect)).toBe(true);
      expect(hasAWFModelSelector({})).toBe(false);

      let capturedBody = null;
      const selected = await selectModelFromAWF({
        engine: "pi",
        provider: "github",
        piModelApi: "openai-responses",
        effortOverride: "off",
        configuredModel: "",
        reflectData: selectorReflect,
        env: { GH_AW_TMP_DIR: tmpDir },
        fetchImpl: async (url, init) => {
          expect(url).toBe("http://api-proxy:10000/select-model");
          expect(init?.redirect).toBe("error");
          capturedBody = JSON.parse(String(init?.body || "{}"));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "copilot",
              wire_model: "gpt-5.6-luna",
              endpoint: "/responses",
              effort: "none",
              tier: "standard",
              selection_source: "tier_fallback",
            }),
          };
        },
      });
      expect(capturedBody).toEqual({
        provider: "copilot",
        endpoints: ["/responses"],
        supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
        effort_override: "none",
      });
      expect(selected).toMatchObject({
        status: "selected",
        mappedEffort: "off",
        selection: { provider: "copilot", wire_model: "gpt-5.6-luna", endpoint: "/responses", effort: "none", tier: "standard", selection_source: "tier_fallback" },
      });
      const records = JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"));
      expect(records).toEqual([
        {
          engine: "pi",
          role: "main",
          configured_model: "",
          resolved_model: "gpt-5.6-luna",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort: "none",
          tier: "standard",
          selection_source: "tier_fallback",
        },
      ]);

      const childFetch = vi.fn(async () => ({ ok: true, json: async () => ({ ...selected.selection, status: "selected" }) }));
      await selectModelFromAWF({
        engine: "pi",
        role: "reviewer",
        provider: "github",
        candidateModels: ["gpt-*"],
        configuredModel: "auto",
        reflectData: selectorReflect,
        env: { GH_AW_TMP_DIR: tmpDir },
        fetchImpl: childFetch,
      });
      expect(JSON.parse(childFetch.mock.calls[0][1].body).candidate_models).toEqual(["gpt-*"]);
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"))).toEqual([records[0], { ...records[0], role: "reviewer", configured_model: "auto" }]);

      const unsupported = await selectModelFromAWF({
        engine: "copilot",
        provider: "openrouter",
        reflectData: selectorReflect,
        env: { GH_AW_TMP_DIR: tmpDir },
        fetchImpl: async () => /** @type {any} */ ({ ok: true, status: 200, json: async () => ({ status: "unsupported_provider", provider: "openrouter" }) }),
      });
      expect(unsupported).toEqual({ status: "unsupported_provider", provider: "openrouter" });

      await expect(
        selectModelFromAWF({
          engine: "claude",
          provider: "github",
          configuredModel: "copilot/auto",
          reflectData: selectorReflect,
          env: { GH_AW_TMP_DIR: tmpDir },
          fetchImpl: async () => /** @type {any} */ ({ ok: true, status: 200, json: async () => ({ status: "no_eligible_candidate", provider: "copilot" }) }),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "no_eligible_candidate" });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8")).find(r => r.engine === "claude")).toMatchObject({
        engine: "claude",
        role: "main",
        status: "failed",
        cause: "no_eligible_candidate",
        selection_source: "tier_fallback",
      });

      await expect(
        selectModelFromAWF({
          engine: "pi",
          provider: "github",
          piSupportsMax: false,
          configuredModel: "copilot/auto",
          reflectData: selectorReflect,
          env: { GH_AW_TMP_DIR: tmpDir },
          fetchImpl: async () => /** @type {any} */ ({
            ok: true,
            status: 200,
            json: async () => ({ status: "selected", provider: "copilot", wire_model: "claude-sonnet-5", endpoint: "/v1/messages", effort: "max", tier: "standard", selection_source: "tier_fallback" }),
          }),
        })
      ).rejects.toThrow(/outside supported_efforts/);

      await expect(
        selectModelFromAWF({
          engine: "codex",
          provider: "openai",
          configuredModel: "auto",
          reflectData: selectorReflect,
          env: { GH_AW_TMP_DIR: tmpDir },
          fetchImpl: async () => /** @type {any} */ ({ ok: true, status: 200, json: async () => ({ status: "catalog_unavailable", provider: "openai", discovery_state: "failed" }) }),
        })
      ).rejects.toBeInstanceOf(ModelAliasResolutionError);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each([
    ["invalid wire model", {}, { wire_model: "bad model" }, "catalog_unavailable", /invalid wire model ID/],
    ["invalid endpoint", {}, { endpoint: "/unknown" }, "catalog_unavailable", /invalid endpoint/],
    ["missing provider", {}, { provider: undefined }, "catalog_unavailable", /provider "\(none\)" instead of "copilot"/],
    ["wrong provider", {}, { provider: "openai" }, "catalog_unavailable", /provider "openai" instead of "copilot"/],
    ["blank effort string", {}, { effort: "   " }, "catalog_unavailable", /invalid reasoning effort/],
    ["endpoint outside request", { wireApi: "responses" }, { endpoint: "/chat/completions" }, "unsupported_endpoint", /outside requested endpoints/],
    ["wire model outside candidate_models", { candidateModels: ["claude-*"] }, { wire_model: "gpt-5.6-luna" }, "no_eligible_candidate", /outside candidate_models/],
    ["effort ignoring effort_override", { effortOverride: "medium" }, { effort: "high" }, "no_eligible_candidate", /requested reasoning effort "medium"/],
    ["omitted effort when allow_no_effort is false", { allowNoEffort: false }, { effort: null }, "no_eligible_candidate", /explicit reasoning effort/],
    ["effort outside supported_efforts", { supportedEfforts: ["low", "medium"] }, { effort: "high" }, "no_eligible_candidate", /outside supported_efforts/],
    ["non-null effort when supported_efforts is null", { engine: "goose" }, { endpoint: "/chat/completions", effort: "medium" }, "no_eligible_candidate", /outside supported_efforts/],
  ])("selectModelFromAWF rejects %s and emits a failed record", async (_label, reqOverrides, respOverrides, cause, pattern) => {
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-select-validate-"));
    try {
      const selectorReflect = { model_selector: { endpoint: "/select-model", method: "POST" } };
      const response = {
        status: "selected",
        provider: "copilot",
        wire_model: "claude-sonnet-5",
        endpoint: "/responses",
        effort: "medium",
        tier: "standard",
        selection_source: "tier_fallback",
        ...respOverrides,
      };
      await expect(
        selectModelFromAWF({
          engine: "copilot",
          role: "reviewer",
          provider: "copilot",
          configuredModel: "auto",
          reflectData: selectorReflect,
          env: { GH_AW_TMP_DIR: tmpDir },
          fetchImpl: async () => /** @type {any} */ ({ ok: true, status: 200, json: async () => response }),
          ...reqOverrides,
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: cause, rejectedSelection: true, message: expect.stringMatching(pattern) });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent/model-resolution.json"), "utf8"))).toEqual([
        {
          engine: "engine" in reqOverrides && reqOverrides.engine ? reqOverrides.engine : "copilot",
          role: "reviewer",
          configured_model: "auto",
          resolved_model: null,
          provider: "copilot",
          status: "failed",
          cause,
          selection_source: "tier_fallback",
        },
      ]);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("selectSubagentModelFromAWF enforces reserved main, shadowing, provider prefix, and deferred provenance", async () => {
    const { selectSubagentModelFromAWF, RESERVED_SUBAGENT_NAME } = require("./awf_model_routing.cjs");
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-subagent-select-"));
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir };
      const reflectData = { model_selector: { endpoint: "/select-model", method: "POST" } };
      const recordPath = path.join(tmpDir, "agent/model-resolution.json");

      await expect(selectSubagentModelFromAWF({ engine: "codex", role: RESERVED_SUBAGENT_NAME, configuredModel: "auto", provider: "openai", reflectData, env })).rejects.toThrow(/reserved/);

      const shadowed = await selectSubagentModelFromAWF({
        engine: "codex",
        role: "reviewer",
        configuredModel: "auto",
        provider: "openai",
        aliasMap: { auto: ["gpt-5.3-codex"] },
        reflectData,
        env,
      });
      expect(shadowed).toEqual({ status: "skipped" });

      for (const [configuredModel, provider, expectedProvider] of [
        ["copilot/auto", "openai", "copilot"],
        ["openai/auto", "copilot", "openai"],
        ["anthropic/auto", "openai", "anthropic"],
      ]) {
        await expect(
          selectSubagentModelFromAWF({
            engine: "codex",
            role: "reviewer",
            configuredModel,
            provider,
            reflectData,
            env,
          })
        ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "model_unavailable" });
        expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
          { engine: "codex", role: "reviewer", configured_model: configuredModel, resolved_model: null, provider: expectedProvider, status: "failed", cause: "model_unavailable" },
        ]);
        fs.unlinkSync(recordPath);
      }

      const handle = await selectSubagentModelFromAWF({
        engine: "codex",
        role: "reviewer",
        configuredModel: "auto",
        provider: "openai",
        allowNoEffort: false,
        reflectData,
        env,
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({ status: "selected", provider: "openai", wire_model: "gpt-5.3-codex", endpoint: "/responses", effort: "medium", tier: "standard" }),
        }),
      });
      expect(handle.status).toBe("selected");
      // Resolved record is deferred until the caller applies the child definition and publishes.
      expect(fs.existsSync(recordPath)).toBe(false);
      if (handle.status === "selected") {
        expect(handle.publish("resolved")).toBe(true);
        expect(handle.publish("resolved")).toBe(false);
      }
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        {
          engine: "codex",
          role: "reviewer",
          configured_model: "auto",
          resolved_model: "gpt-5.3-codex",
          provider: "openai",
          status: "resolved",
          cause: null,
          effort: "medium",
          tier: "standard",
          selection_source: "tier_fallback",
        },
      ]);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("selectDeclarativeModelFromAWF gates opt-in engines/providers, validates answers, and defers resolved provenance", async () => {
    const { selectDeclarativeModelFromAWF, getAWFModelRoutingPolicy } = require("./awf_model_routing.cjs");
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-declarative-select-"));
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir };
      const reflectData = { model_selector: { endpoint: "/select-model", method: "POST" } };
      const recordPath = path.join(tmpDir, "agent/model-resolution.json");

      expect(getAWFModelRoutingPolicy("aider")).toMatchObject({
        endpoints: ["/chat/completions"],
        allowEndpointOverride: false,
        selectorProviders: ["copilot"],
      });
      expect(getAWFModelRoutingPolicy("crush")).toMatchObject({
        endpoints: ["/chat/completions"],
        allowEndpointOverride: false,
        selectorProviders: ["copilot"],
      });
      expect(getAWFModelRoutingPolicy("opencode")).toMatchObject({
        endpoints: ["/chat/completions"],
        allowEndpointOverride: false,
        selectorProviders: ["copilot"],
      });

      const unusedFetch = vi.fn();
      for (const [label, opts] of [
        ["non-opted-in engine", { engine: "custom", configuredModel: "copilot/auto", provider: "github", reflectData, env }],
        ["unknown engine", { engine: "custom-engine", configuredModel: "copilot/auto", provider: "github", reflectData, env }],
        ["non-opted-in provider openai", { engine: "aider", configuredModel: "openai/auto", provider: "openai", reflectData, env }],
        ["non-opted-in provider anthropic", { engine: "aider", configuredModel: "anthropic/auto", provider: "anthropic", reflectData, env }],
        ["concrete pin", { engine: "aider", configuredModel: "copilot/claude-haiku-5.5", provider: "github", reflectData, env }],
        ["shadowed models.auto", { engine: "aider", configuredModel: "copilot/auto", provider: "github", aliasMap: { auto: ["copilot/claude-haiku-5.5"] }, reflectData, env }],
        ["older AWF without model_selector", { engine: "aider", configuredModel: "copilot/auto", provider: "github", reflectData: { endpoints: [] }, env }],
        ["disabled model catalog", { engine: "aider", configuredModel: "copilot/auto", provider: "github", reflectData, env: { ...env, GH_AW_MODEL_CATALOG: "false" } }],
        ["detection phase", { engine: "aider", configuredModel: "copilot/auto", provider: "github", reflectData, env: { ...env, GH_AW_PHASE: "detection" } }],
      ]) {
        const skipped = await selectDeclarativeModelFromAWF({ ...opts, fetchImpl: unusedFetch });
        expect(skipped, label).toEqual({ status: "skipped" });
      }
      expect(unusedFetch).not.toHaveBeenCalled();

      let capturedBody = null;
      const selected = await selectDeclarativeModelFromAWF({
        engine: "aider",
        configuredModel: "copilot/auto?effort=high",
        provider: "github",
        reflectData,
        env,
        fetchImpl: async (_url, init) => {
          capturedBody = JSON.parse(String(init?.body || "{}"));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "copilot",
              wire_model: "claude-sonnet-5.5",
              endpoint: "/chat/completions",
              effort: "high",
              tier: "standard",
              selection_source: "tier_fallback",
            }),
          };
        },
      });
      expect(capturedBody).toEqual({
        provider: "copilot",
        endpoints: ["/chat/completions"],
        supported_efforts: ["none", "minimal", "low", "medium", "high", "xhigh", "max"],
        effort_override: "high",
      });
      expect(selected.status).toBe("selected");
      expect(fs.existsSync(recordPath)).toBe(false);
      if (selected.status === "selected") {
        expect(selected.mappedEffort).toBe("high");
        expect(selected.publish()).toBe(true);
        expect(selected.publish()).toBe(false);
      }
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        {
          engine: "aider",
          role: "main",
          configured_model: "copilot/auto?effort=high",
          resolved_model: "claude-sonnet-5.5",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort: "high",
          tier: "standard",
          selection_source: "tier_fallback",
        },
      ]);

      // Effort omission is allowed by default; Goose sends model-only supported_efforts: null.
      /** @type {Array<[string, string[] | null]>} */
      const omittedCases = [
        ["aider", ["none", "minimal", "low", "medium", "high", "xhigh", "max"]],
        ["goose", null],
      ];
      for (const [engine, expectedSupportedEfforts] of omittedCases) {
        let omittedBody = null;
        const omitted = await selectDeclarativeModelFromAWF({
          engine,
          configuredModel: "copilot/auto",
          provider: "github",
          reflectData,
          env,
          fetchImpl: async (_url, init) => {
            omittedBody = JSON.parse(String(init?.body || "{}"));
            return /** @type {any} */ {
              ok: true,
              status: 200,
              json: async () => ({
                status: "selected",
                provider: "copilot",
                wire_model: "gpt-5.4-mini",
                endpoint: "/chat/completions",
                effort: null,
                tier: "lightweight",
                selection_source: "tier_fallback",
              }),
            };
          },
        });
        expect(omittedBody, engine).toEqual({
          provider: "copilot",
          endpoints: ["/chat/completions"],
          supported_efforts: expectedSupportedEfforts,
        });
        expect(omitted, engine).toMatchObject({ status: "selected", mappedEffort: null, selection: { wire_model: "gpt-5.4-mini", effort: null } });
      }

      // Out-of-constraint endpoint answer is rejected and writes a failed record immediately.
      fs.unlinkSync(recordPath);
      await expect(
        selectDeclarativeModelFromAWF({
          engine: "aider",
          configuredModel: "copilot/auto",
          provider: "github",
          reflectData,
          env,
          fetchImpl: async () => /** @type {any} */ ({
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "copilot",
              wire_model: "gpt-6.2-sol",
              endpoint: "/responses",
              effort: "medium",
              tier: "standard",
              selection_source: "tier_fallback",
            }),
          }),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "unsupported_endpoint", rejectedSelection: true });
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        {
          engine: "aider",
          role: "main",
          configured_model: "copilot/auto",
          resolved_model: null,
          provider: "copilot",
          status: "failed",
          cause: "unsupported_endpoint",
          selection_source: "tier_fallback",
        },
      ]);

      // Empty eligible pool fails closed without inventing a fallback picker.
      fs.unlinkSync(recordPath);
      await expect(
        selectDeclarativeModelFromAWF({
          engine: "aider",
          configuredModel: "copilot/auto",
          provider: "github",
          reflectData,
          env,
          fetchImpl: async () => /** @type {any} */ ({
            ok: true,
            status: 200,
            json: async () => ({ status: "no_eligible_candidate", provider: "copilot" }),
          }),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "no_eligible_candidate" });
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        {
          engine: "aider",
          role: "main",
          configured_model: "copilot/auto",
          resolved_model: null,
          provider: "copilot",
          status: "failed",
          cause: "no_eligible_candidate",
          selection_source: "tier_fallback",
        },
      ]);

      // unsupported_provider falls back to compatibility path without writing a failure.
      fs.unlinkSync(recordPath);
      const unsupported = await selectDeclarativeModelFromAWF({
        engine: "aider",
        configuredModel: "copilot/auto",
        provider: "github",
        reflectData,
        env,
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({ status: "unsupported_provider", provider: "copilot" }),
        }),
      });
      expect(unsupported).toEqual({ status: "unsupported_provider", provider: "copilot" });
      expect(fs.existsSync(recordPath)).toBe(false);

      // Goose opts into /chat/completions on Copilot with model-only selection (supported_efforts: null).
      expect(getAWFModelRoutingPolicy("goose")).toMatchObject({
        endpoints: ["/chat/completions"],
        allowEndpointOverride: false,
        supportedEfforts: null,
        selectorProviders: ["copilot"],
      });

      // DeepSeek Harness opts into Copilot with all three llm-pi-ai endpoints and excludes "none" effort.
      expect(getAWFModelRoutingPolicy("deepseek-harness")).toMatchObject({
        endpoints: ["/v1/messages", "/responses", "/chat/completions"],
        allowEndpointOverride: false,
        supportedEfforts: ["minimal", "low", "medium", "high", "xhigh", "max"],
        selectorProviders: ["copilot"],
      });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("selectModelFromAWF and selectSubagentModelFromAWF preserve selection_source='router' and reject invalid selection_source", async () => {
    const { selectModelFromAWF, selectSubagentModelFromAWF } = require("./awf_model_routing.cjs");
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-router-source-"));
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir };
      const reflectData = { model_selector: { endpoint: "/select-model", method: "POST" } };
      const recordPath = path.join(tmpDir, "agent/model-resolution.json");

      const routerSelected = await selectModelFromAWF({
        engine: "copilot",
        role: "helper",
        configuredModel: "router/economy",
        provider: "copilot",
        reflectData,
        env,
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () => ({
            status: "selected",
            provider: "copilot",
            wire_model: "claude-haiku-5.5",
            endpoint: "/chat/completions",
            effort: "medium",
            tier: "lightweight",
            selection_source: "router",
          }),
        }),
      });
      expect(routerSelected.status).toBe("selected");
      if (routerSelected.status === "selected") {
        expect(routerSelected.selection.selection_source).toBe("router");
      }
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        {
          engine: "copilot",
          role: "helper",
          configured_model: "router/economy",
          resolved_model: "claude-haiku-5.5",
          provider: "copilot",
          status: "resolved",
          cause: null,
          effort: "medium",
          tier: "lightweight",
          selection_source: "router",
        },
      ]);

      // Rejecting a router-backed selection preserves selection_source="router" on the failed record.
      fs.unlinkSync(recordPath);
      let retry = false;
      const subagentHandle = await selectSubagentModelFromAWF({
        engine: "copilot",
        role: "helper",
        configuredModel: "auto",
        provider: "copilot",
        reflectData,
        env,
        fetchImpl: async () => /** @type {any} */ ({
          ok: true,
          status: 200,
          json: async () =>
            retry
              ? { status: "unsupported_provider", provider: "copilot" }
              : {
                  status: "selected",
                  provider: "copilot",
                  wire_model: "claude-haiku-5.5",
                  endpoint: "/chat/completions",
                  effort: null,
                  tier: "lightweight",
                  selection_source: "router",
                },
        }),
      });
      expect(subagentHandle.status).toBe("selected");
      if (subagentHandle.status === "selected") {
        expect(subagentHandle.selection.selection_source).toBe("router");
        retry = true;
        expect((await subagentHandle.select()).status).toBe("unsupported_provider");
        subagentHandle.recordFailure("unsupported_endpoint", "rejected by harness");
      }
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        {
          engine: "copilot",
          role: "helper",
          configured_model: "auto",
          resolved_model: null,
          provider: "copilot",
          status: "failed",
          cause: "unsupported_endpoint",
          selection_source: "router",
        },
      ]);

      fs.unlinkSync(recordPath);
      await expect(
        selectModelFromAWF({
          engine: "copilot",
          role: "helper",
          configuredModel: "auto",
          provider: "copilot",
          reflectData,
          env,
          fetchImpl: async () => /** @type {any} */ ({ ok: true, status: 200, json: async () => ({ status: "no_eligible_candidate", provider: "copilot", selection_source: "router" }) }),
        })
      ).rejects.toMatchObject({ reason: "no_eligible_candidate" });
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject([{ status: "failed", cause: "no_eligible_candidate", selection_source: "router" }]);

      // Invalid selection_source fails closed with catalog_unavailable.
      fs.unlinkSync(recordPath);
      await expect(
        selectModelFromAWF({
          engine: "copilot",
          role: "helper",
          configuredModel: "auto",
          provider: "copilot",
          reflectData,
          env,
          fetchImpl: async () => /** @type {any} */ ({
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "copilot",
              wire_model: "claude-haiku-5.5",
              endpoint: "/chat/completions",
              effort: "medium",
              tier: "lightweight",
              selection_source: "bogus",
            }),
          }),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it("selectSubagentModelFromAWF resolves explicit router values with objective+role and fails closed when unavailable or invalid", async () => {
    const { selectSubagentModelFromAWF, parseRouterModelSelector, hasAWFRouterBackedSelector } = require("./awf_model_routing.cjs");
    expect(parseRouterModelSelector("router")).toMatchObject({ objective: "auto", isRouter: true });
    expect(parseRouterModelSelector("router/economy")).toMatchObject({ objective: "economy", isRouter: true });
    expect(parseRouterModelSelector("router/balanced")).toMatchObject({ objective: "balanced", isRouter: true });
    expect(parseRouterModelSelector("router/robust")).toMatchObject({ objective: "robust", isRouter: true });
    expect(parseRouterModelSelector("router/economy?effort=high")).toBeNull();
    expect(parseRouterModelSelector("router/fast")).toBeNull();
    expect(parseRouterModelSelector("Router/Economy")).toBeNull();

    const routerReflect = { model_selector: { endpoint: "/select-model", method: "POST", router_backed: true } };
    const plainReflect = { model_selector: { endpoint: "/select-model", method: "POST" } };
    expect(hasAWFRouterBackedSelector(routerReflect)).toBe(true);
    expect(hasAWFRouterBackedSelector(plainReflect)).toBe(false);

    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-subagent-router-"));
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir, GH_AW_PHASE: "agent" };
      const recordPath = path.join(tmpDir, "agent", "model-resolution.json");

      /** @type {any[]} */
      const bodies = [];
      const handle = await selectSubagentModelFromAWF({
        engine: "codex",
        role: "failure-classifier",
        configuredModel: "router/economy",
        provider: "openai",
        reflectData: routerReflect,
        allowNoEffort: false,
        env,
        fetchImpl: async (_url, init) => {
          bodies.push(JSON.parse(String(init?.body || "{}")));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "openai",
              wire_model: "gpt-5.4-mini",
              endpoint: "/responses",
              effort: "low",
              tier: "lightweight",
              selection_source: "router",
            }),
          };
        },
      });
      expect(handle.status).toBe("selected");
      expect(bodies).toEqual([
        expect.objectContaining({
          provider: "openai",
          endpoints: ["/responses"],
          objective: "economy",
          role: "failure-classifier",
          allow_no_effort: false,
        }),
      ]);
      if (handle.status === "selected") {
        expect(handle.selection.selection_source).toBe("router");
        expect(handle.publish("resolved")).toBe(true);
      }
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toEqual([
        expect.objectContaining({
          engine: "codex",
          role: "failure-classifier",
          configured_model: "router/economy",
          resolved_model: "gpt-5.4-mini",
          selection_source: "router",
          status: "resolved",
        }),
      ]);

      // Without router_backed: true, explicit router value fails closed (never skips).
      fs.unlinkSync(recordPath);
      await expect(
        selectSubagentModelFromAWF({
          engine: "codex",
          role: "failure-classifier",
          configuredModel: "router/economy",
          provider: "openai",
          reflectData: plainReflect,
          env,
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject([{ role: "failure-classifier", configured_model: "router/economy", status: "failed", cause: "catalog_unavailable", selection_source: "router" }]);

      // unsupported_provider fails closed for explicit router values rather than falling through.
      fs.unlinkSync(recordPath);
      await expect(
        selectSubagentModelFromAWF({
          engine: "codex",
          role: "failure-classifier",
          configuredModel: "router",
          provider: "openai",
          reflectData: routerReflect,
          env,
          fetchImpl: async () => /** @type {any} */ ({ ok: true, status: 200, json: async () => ({ status: "unsupported_provider", provider: "openai" }) }),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "model_unavailable" });
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject([{ role: "failure-classifier", configured_model: "router", status: "failed", cause: "model_unavailable", selection_source: "router" }]);

      fs.unlinkSync(recordPath);
      await expect(
        selectSubagentModelFromAWF({
          engine: "codex",
          role: "failure-classifier",
          configuredModel: "router/economy",
          provider: "openai",
          reflectData: routerReflect,
          env,
          fetchImpl: async () => Response.error(),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject([{ role: "failure-classifier", configured_model: "router/economy", status: "failed", cause: "catalog_unavailable", selection_source: "router" }]);

      // Query params and unknown router values fail closed without fetching.
      const unexpectedFetch = vi.fn();
      await expect(
        selectSubagentModelFromAWF({
          engine: "codex",
          role: "failure-classifier",
          configuredModel: "router/economy?effort=high",
          provider: "openai",
          reflectData: routerReflect,
          env,
          fetchImpl: unexpectedFetch,
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "model_unavailable" });
      expect(unexpectedFetch).not.toHaveBeenCalled();
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each(["transport", "preflight"])("does not attribute an automatic sub-agent %s failure to a router selection", async failure => {
    const { selectSubagentModelFromAWF } = require("./awf_model_routing.cjs");
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-subagent-auto-failure-"));
    const fetchImpl = vi.fn(async () => Response.error());
    try {
      await expect(
        selectSubagentModelFromAWF({
          engine: "codex",
          role: "checker",
          configuredModel: "auto",
          provider: "openai",
          reflectData: { model_selector: { endpoint: "/select-model", method: "POST", router_backed: true } },
          env: { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir },
          fetchImpl,
          ...(failure === "preflight"
            ? {
                buildRequest: () => {
                  throw new ModelAliasResolutionError("auto", "catalog_unavailable", { provider: "openai" });
                },
              }
            : {}),
        })
      ).rejects.toMatchObject({ name: "ModelAliasResolutionError", reason: "catalog_unavailable" });
      expect(JSON.parse(fs.readFileSync(path.join(tmpDir, "agent", "model-resolution.json"), "utf8"))).toMatchObject([{ role: "checker", status: "failed", cause: "catalog_unavailable", selection_source: "tier_fallback" }]);
      expect(fetchImpl).toHaveBeenCalledTimes(failure === "transport" ? 1 : 0);
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });

  it.each([
    ["small", "economy"],
    ["medium", "balanced"],
    ["large", "robust"],
  ])("routes staged %s by role even during a router outage", async (configuredModel, objective) => {
    const { selectSubagentModelFromAWF } = require("./awf_model_routing.cjs");
    const env = { AWF_REFLECT_ENABLED: "1", GH_AW_ROUTED_SIZE_ALIASES: `helper=${configuredModel}` };
    const reflectData = { model_selector: { endpoint: "/select-model", method: "POST", router_backed: true } };
    const bodies = [];
    const options = {
      engine: "codex",
      role: "helper",
      provider: "openai",
      configuredModel,
      env,
      reflectData,
      fetchImpl: async (_url, init) => {
        bodies.push(JSON.parse(init.body));
        return { ok: true, status: 200, json: async () => ({ status: "selected", provider: "openai", wire_model: "gpt-5.4", endpoint: "/responses", selection_source: "tier_fallback" }) };
      },
    };
    for (const override of [
      { role: "unstaged" },
      { configuredModel: `${configuredModel}?effort=low` },
      { env: { ...env, GH_AW_MODEL_ROUTING_DISABLED: "1" } },
      { reflectData: { model_selector: { endpoint: "/select-model", method: "POST" } } },
      { enabled: false },
    ]) {
      expect(await selectSubagentModelFromAWF({ ...options, ...override })).toEqual({ status: "skipped" });
    }
    const result = await selectSubagentModelFromAWF(options);
    expect(result.status).toBe("selected");
    expect(bodies).toEqual([expect.objectContaining({ objective, role: "helper", provider: "openai" })]);
  });

  it("selectSubagentModelFromAWF unifies unshadowed auto with router objective+role when router_backed is active and respects model-routing opt-out", async () => {
    const { selectSubagentModelFromAWF } = require("./awf_model_routing.cjs");
    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "awf-subagent-auto-router-"));
    try {
      const env = { AWF_REFLECT_ENABLED: "1", GH_AW_TMP_DIR: tmpDir };
      const routerReflect = { model_selector: { endpoint: "/select-model", method: "POST", router_backed: true } };
      const recordPath = path.join(tmpDir, "agent", "model-resolution.json");

      // 1. Unshadowed auto?effort=high on router_backed sends objective="auto", role, and effort_override.
      /** @type {any[]} */
      const bodies = [];
      const handle = await selectSubagentModelFromAWF({
        engine: "codex",
        role: "checker",
        configuredModel: "openai/auto?effort=high",
        provider: "openai",
        reflectData: routerReflect,
        env,
        fetchImpl: async (_url, init) => {
          bodies.push(JSON.parse(String(init?.body || "{}")));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "openai",
              wire_model: "gpt-5.4-mini",
              endpoint: "/responses",
              effort: "high",
              tier: "lightweight",
              selection_source: "router",
            }),
          };
        },
      });
      expect(handle.status).toBe("selected");
      if (handle.status === "selected") handle.publish("resolved");
      expect(bodies).toEqual([
        expect.objectContaining({
          provider: "openai",
          objective: "auto",
          role: "checker",
          effort_override: "high",
        }),
      ]);
      expect(JSON.parse(fs.readFileSync(recordPath, "utf8"))).toMatchObject([{ role: "checker", configured_model: "openai/auto?effort=high", resolved_model: "gpt-5.4-mini", selection_source: "router", status: "resolved" }]);

      // 2. Repository agent with spaces in role name still sends objective="auto" while omitting invalid AWF role.
      bodies.length = 0;
      const spaceHandle = await selectSubagentModelFromAWF({
        engine: "copilot",
        role: "Code Reviewer",
        configuredModel: "auto",
        provider: "copilot",
        reflectData: routerReflect,
        env,
        fetchImpl: async (_url, init) => {
          bodies.push(JSON.parse(String(init?.body || "{}")));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "copilot",
              wire_model: "claude-sonnet-5",
              endpoint: "/responses",
              effort: "medium",
              tier: "standard",
              selection_source: "router",
            }),
          };
        },
      });
      expect(spaceHandle.status).toBe("selected");
      expect(bodies[0].objective).toBe("auto");
      expect(bodies[0].role).toBeUndefined();

      // 3. GH_AW_MODEL_ROUTING_DISABLED=1 keeps auto on pure tier fallback (omits objective and role).
      bodies.length = 0;
      const optOutHandle = await selectSubagentModelFromAWF({
        engine: "copilot",
        role: "helper",
        configuredModel: "auto",
        provider: "copilot",
        reflectData: routerReflect,
        env: { ...env, GH_AW_MODEL_ROUTING_DISABLED: "1" },
        fetchImpl: async (_url, init) => {
          bodies.push(JSON.parse(String(init?.body || "{}")));
          return /** @type {any} */ {
            ok: true,
            status: 200,
            json: async () => ({
              status: "selected",
              provider: "copilot",
              wire_model: "gpt-5.4",
              endpoint: "/responses",
              effort: "medium",
              tier: "standard",
              selection_source: "tier_fallback",
            }),
          };
        },
      });
      expect(optOutHandle.status).toBe("selected");
      expect(bodies[0].objective).toBeUndefined();
      expect(bodies[0].role).toBeUndefined();

      // 4. Unsupported provider on auto degrades cleanly (never fails closed like explicit router).
      const unsupported = await selectSubagentModelFromAWF({
        engine: "pi",
        role: "helper",
        configuredModel: "auto",
        provider: "google",
        reflectData: routerReflect,
        env,
        fetchImpl: async (_url, init) => {
          const parsed = JSON.parse(String(init?.body || "{}"));
          expect(parsed.objective).toBeUndefined();
          expect(parsed.role).toBeUndefined();
          return /** @type {any} */ { ok: true, status: 200, json: async () => ({ status: "unsupported_provider", provider: "google" }) };
        },
      });
      expect(unsupported).toEqual({ status: "unsupported_provider", provider: "google" });
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true });
    }
  });
});
