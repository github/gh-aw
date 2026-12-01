// @ts-check
import { describe, it, expect, beforeEach, afterEach } from "vitest";
import { createRequire } from "module";

const require = createRequire(import.meta.url);
const fs = require("fs");
const path = require("path");
const { fileURLToPath } = require("url");
const __dirname = path.dirname(fileURLToPath(import.meta.url));
const {
  buildCatalogFromReflect,
  globMatch,
  isExplicitModelId,
  loadBuiltinModelAliases,
  loadModelAliasMap,
  ModelAliasResolutionError,
  normalizeForCopilotCLI,
  resolveConfiguredCopilotModel,
  resolveConfiguredModel,
  resolveEngineModel,
  resolveModelAlias,
  selectLatestGlobMatch,
} = require("./resolve_model_alias.cjs");
const { detectErrors } = require("./agent_error_patterns.cjs");

const ALIAS_MAP = JSON.parse(fs.readFileSync(path.join(__dirname, "../../../pkg/workflow/data/model_aliases.json"), "utf8")).aliases;

describe("resolve_model_alias", () => {
  const catalog = ["copilot/claude-haiku-4.5", "copilot/claude-sonnet-4.6", "copilot/gpt-5-mini", "copilot/gpt-5-nano", "copilot/gemini-2.5-flash-lite"];

  it("matches provider-scoped glob patterns case-insensitively", () => {
    expect(globMatch("copilot/*haiku*", "copilot/claude-haiku-4.5")).toBe(true);
    expect(globMatch("copilot/*haiku*", "anthropic/claude-haiku-4.5")).toBe(false);
  });

  it("selects the highest-version glob match", () => {
    const matches = selectLatestGlobMatch("copilot/*sonnet*", ["copilot/claude-sonnet-4.5", "copilot/claude-sonnet-4.6"]);
    expect(matches).toBe("copilot/claude-sonnet-4.6");
  });

  it("selects the highest-version namespaced glob match", () => {
    const matches = selectLatestGlobMatch("openrouter/anthropic/claude-sonnet-*", ["openrouter/anthropic/claude-sonnet-4.9", "openrouter/anthropic/claude-sonnet-4.10"]);
    expect(matches).toBe("openrouter/anthropic/claude-sonnet-4.10");
  });

  it("preserves the full namespaced model token when matching", () => {
    expect(globMatch("openrouter/anthropic/claude-sonnet-4", "openrouter/anthropic/claude-sonnet-4")).toBe(true);
    expect(globMatch("openrouter/anthropic/claude-sonnet-4", "openrouter/anthropic/claude-opus-4")).toBe(false);
    expect(globMatch("openrouter/*", "openrouter/anthropic/claude-sonnet-4")).toBe(false);
    expect(globMatch("openrouter/anthropic/*sonnet*", "openrouter/anthropic/claude-sonnet-4")).toBe(true);
    expect(resolveModelAlias("sonnet", { sonnet: ["openrouter/anthropic/claude-sonnet-4"] }, ["openrouter/anthropic/claude-opus-4", "openrouter/anthropic/claude-sonnet-4"])).toBe("openrouter/anthropic/claude-sonnet-4");
  });

  it("resolves small -> mini -> haiku glob chain", () => {
    const resolved = resolveModelAlias("small", ALIAS_MAP, catalog);
    expect(resolved).toBe("copilot/claude-haiku-4.5");
  });

  it("resolves gpt-6 to GPT-6.1 Sol when available", () => {
    const resolved = resolveModelAlias("gpt-6", ALIAS_MAP, ["copilot/gpt-6-sol", "copilot/gpt-6.1-sol"]);
    expect(resolved).toBe("copilot/gpt-6.1-sol");
  });

  it("strips copilot/ prefix for native CLI env var without dropping explicit github_models/ pins", () => {
    expect(normalizeForCopilotCLI("copilot/claude-haiku-4.5")).toBe("claude-haiku-4.5");
    expect(normalizeForCopilotCLI("github-copilot/claude-haiku-4.5")).toBe("claude-haiku-4.5");
    expect(normalizeForCopilotCLI("github_models/gpt-5.4")).toBe("github_models/gpt-5.4");
  });

  it("resolveConfiguredCopilotModel rewrites alias when reflect catalog is available", () => {
    const reflectData = {
      endpoints: [
        {
          configured: true,
          provider: "copilot",
          models: ["claude-haiku-4.5", "gpt-5-mini"],
        },
      ],
    };

    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "small",
      aliasMap: ALIAS_MAP,
      reflectData,
    });
    expect(resolved).toBe("claude-haiku-4.5");
  });

  it("leaves concrete configured models unchanged", () => {
    const reflectData = {
      endpoints: [{ configured: true, provider: "copilot", models: ["claude-sonnet-4.6"] }],
    };
    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "claude-sonnet-4.6",
      aliasMap: ALIAS_MAP,
      reflectData,
    });
    expect(resolved).toBe("claude-sonnet-4.6");
  });

  it.each(["smoke-copilot-mai", "actions-aw-linter-factory"])("resolves %s against the advertised MAI catalog", workflowName => {
    const workflow = fs.readFileSync(path.join(__dirname, `../../../.github/workflows/${workflowName}.md`), "utf8");
    const configuredModel = workflow.match(/^model: (.+)$/m)?.[1];
    if (!configuredModel) throw new Error(`Missing model in ${workflowName}`);
    expect(configuredModel).toMatch(/^(copilot\/)?mai-code-1\.1-flash$/);
    const reflectData = {
      models_fetch_complete: true,
      endpoints: [{ configured: true, provider: "copilot", models: ["mai-code-1.1-flash"] }],
    };
    expect(resolveConfiguredCopilotModel({ configuredModel, aliasMap: ALIAS_MAP, reflectData })).toBe("mai-code-1.1-flash");
    expect(ALIAS_MAP).not.toHaveProperty("mai-code-1-flash-picker");
  });

  it("routes Linter Miner's main model and resolves its sub-agent models against the advertised catalog", () => {
    const workflow = fs.readFileSync(path.join(__dirname, "../../../.github/workflows/linter-miner.md"), "utf8");
    const mainModel = workflow.match(/^model: (.+)$/m)?.[1];
    const [, ...agents] = workflow.split(/^## agent: /m);
    const subAgentModels = agents.map(agent => {
      const model = agent.match(/^model: (.+)$/m)?.[1];
      if (!model) throw new Error("Missing model in Linter Miner sub-agent");
      return model;
    });
    const reflectData = {
      endpoints: [{ configured: true, provider: "copilot", models: ["claude-haiku-4.5", "claude-haiku-5.5", "claude-opus-5.5", "claude-sonnet-5", "claude-sonnet-5.5"] }],
    };
    expect(mainModel).toBe("router/economy");
    expect(subAgentModels.length).toBeGreaterThan(0);
    for (const configuredModel of subAgentModels) {
      const resolved = resolveConfiguredCopilotModel({ configuredModel, aliasMap: ALIAS_MAP, reflectData });
      expect(reflectData.endpoints[0].models).toContain(resolved);
    }
  });

  it("throws ModelAliasResolutionError for a known alias when the catalog is empty", () => {
    const logs = [];
    expect(() =>
      resolveConfiguredCopilotModel({
        configuredModel: "small",
        aliasMap: ALIAS_MAP,
        reflectData: null,
        logger: msg => logs.push(msg),
      })
    ).toThrow(ModelAliasResolutionError);
    expect(logs.some(l => l.includes("catalog unavailable") && l.includes("small"))).toBe(true);
  });

  it("throws ModelAliasResolutionError for a known alias when reflect endpoints have no models", () => {
    const reflectData = { endpoints: [{ configured: true, provider: "copilot", models: [] }] };
    expect(() =>
      resolveConfiguredCopilotModel({
        configuredModel: "small",
        aliasMap: ALIAS_MAP,
        reflectData,
      })
    ).toThrow(ModelAliasResolutionError);
  });

  it("throws ModelAliasResolutionError for a known alias when catalog is populated but does not include a matching model", () => {
    const reflectData = {
      endpoints: [{ configured: true, provider: "openai", models: ["gpt-4.1"] }],
    };
    expect(() =>
      resolveConfiguredCopilotModel({
        configuredModel: "small",
        aliasMap: ALIAS_MAP,
        reflectData,
      })
    ).toThrow(ModelAliasResolutionError);
  });

  it.each(["gemini-3.8-flash", "gemini-3.8-flash?effort=high"])("distinguishes unavailable %s from catalog retrieval failure", configuredModel => {
    const options = {
      configuredModel,
      aliasMap: { "gemini-3.8-flash": ["copilot/gemini-3.8-flash"] },
      reflectData: { endpoints: [{ configured: true, provider: "copilot", models: ["claude-sonnet-5"] }] },
    };
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(/not available.*live model catalog/);
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(/agentic-workflows integration/);
    expect(() => resolveConfiguredCopilotModel({ ...options, reflectData: null })).toThrow(/model-catalog retrieval prevented/);
    expect(detectErrors(new ModelAliasResolutionError(configuredModel, "model_unavailable").message).modelNotSupportedError).toBe(true);
  });

  it("does not throw for a concrete model even when the catalog is empty", () => {
    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "claude-sonnet-4.6",
      aliasMap: ALIAS_MAP,
      reflectData: null,
    });
    expect(resolved).toBe("claude-sonnet-4.6");
  });

  it.each(["copilot", "github-copilot"])("preserves retrieval failure for a partial catalog with failed %s models", provider => {
    const options = {
      configuredModel: "gemini-3.8-flash?effort=high",
      aliasMap: { "gemini-3.8-flash": ["copilot/gemini-3.8-flash"] },
      reflectData: {
        endpoints: [
          { configured: true, provider, models: null },
          { configured: true, provider: "openai", models: ["gpt-4.1"] },
        ],
      },
    };
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(expect.objectContaining({ reason: "catalog_unavailable" }));
    options.reflectData.endpoints[0].models = [];
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(expect.objectContaining({ reason: "model_unavailable" }));
  });

  it("checks candidate providers through nested aliases without looping on cycles", () => {
    const options = {
      configuredModel: "nested",
      aliasMap: { nested: ["cycle", "gemini-flash"], cycle: ["nested"], "gemini-flash": ["copilot/gemini-*flash*"] },
      reflectData: {
        endpoints: [
          { configured: true, provider: "copilot", models: null },
          { configured: true, provider: "openai", models: ["gpt-4.1"] },
        ],
      },
    };
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(expect.objectContaining({ reason: "catalog_unavailable" }));
  });

  it.each(["google", "gemini"])("requires complete retrieval from configured %s candidate provider before diagnosing unavailability", endpointProvider => {
    const options = {
      configuredModel: "gemini-flash",
      aliasMap: { "gemini-flash": ["copilot/gemini-*flash*", "google/gemini-*flash*"] },
      reflectData: {
        endpoints: [
          { configured: true, provider: "copilot", models: ["claude-sonnet-5"] },
          { configured: true, provider: endpointProvider },
        ],
      },
    };
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(expect.objectContaining({ reason: "catalog_unavailable" }));
  });

  it("treats failed configured providers as relevant to unqualified alias candidates", () => {
    const options = {
      configuredModel: "custom",
      aliasMap: { custom: ["gemini-*flash*"] },
      reflectData: {
        endpoints: [
          { configured: true, provider: "copilot", models: null },
          { configured: true, provider: "openai", models: ["gpt-4.1"] },
        ],
      },
    };
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(expect.objectContaining({ reason: "catalog_unavailable" }));
  });

  it("ignores failed unrelated and unconfigured provider catalogs", () => {
    const options = {
      configuredModel: "gemini-flash",
      aliasMap: { "gemini-flash": ["copilot/gemini-*flash*"] },
      reflectData: {
        endpoints: [
          { configured: true, provider: "copilot", models: ["claude-sonnet-5"] },
          { configured: true, provider: "openai", models: null },
          { configured: false, provider: "copilot", models: null },
        ],
      },
    };
    expect(() => resolveConfiguredCopilotModel(options)).toThrow(expect.objectContaining({ reason: "model_unavailable" }));
  });

  it("still resolves available candidates when another candidate provider fetch failed", () => {
    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "gpt-5",
      aliasMap: ALIAS_MAP,
      reflectData: {
        endpoints: [
          { configured: true, provider: "copilot", models: null },
          { configured: true, provider: "openai", models: ["gpt-5.4"] },
        ],
      },
    });
    expect(resolved).toBe("openai/gpt-5.4");
  });

  it("resolves the bare gemini engine-name meta-alias to a non-Gemini agent model", () => {
    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "gemini",
      aliasMap: ALIAS_MAP,
      reflectData: { endpoints: [{ configured: true, provider: "copilot", models: ["claude-sonnet-5"] }] },
    });
    expect(resolved).toBe("claude-sonnet-5");
  });

  it("resolveConfiguredCopilotModel normalizes provider-qualified concrete id without alias map", () => {
    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "copilot/claude-haiku-4.5",
      aliasMap: null,
      reflectData: null,
    });
    expect(resolved).toBe("claude-haiku-4.5");
  });

  it("resolveConfiguredCopilotModel normalizes provider-qualified concrete id not in alias map", () => {
    const reflectData = {
      endpoints: [{ configured: true, provider: "copilot", models: ["claude-sonnet-4.6"] }],
    };
    const resolved = resolveConfiguredCopilotModel({
      configuredModel: "copilot/claude-sonnet-4.6",
      aliasMap: ALIAS_MAP,
      reflectData,
    });
    expect(resolved).toBe("claude-sonnet-4.6");
  });

  it("resolves opusplan alias with effort query param", () => {
    const catalog = ["copilot/claude-opus-4.5"];
    const resolved = resolveModelAlias("opusplan", ALIAS_MAP, catalog);
    expect(resolved).toBe("copilot/claude-opus-4.5?effort=high");
  });

  it("buildCatalogFromReflect canonicalizes Copilot aliases and preserves reflected provider spellings", () => {
    const built = buildCatalogFromReflect({
      endpoints: [
        { configured: true, provider: "github", models: ["gpt-4.1"] },
        { configured: true, provider: "github_models", models: ["claude-haiku-4.5"] },
        { configured: true, provider: "google", models: ["imagen-4.0-generate-001"] },
        { configured: true, provider: "gemini", models: ["gemini-3-pro"] },
      ],
    });
    expect(built).toEqual(expect.arrayContaining(["copilot/gpt-4.1", "github/gpt-4.1", "gpt-4.1", "copilot/claude-haiku-4.5", "github_models/claude-haiku-4.5", "google/imagen-4.0-generate-001", "gemini/gemini-3-pro"]));
  });

  it.each(["github", "github_models"])("resolves unscoped and provider-scoped aliases using %s prefixes", providerPrefix => {
    const reflectData = { endpoints: [{ configured: true, provider: providerPrefix, models: ["gpt-5.4"] }] };
    const aliasMap = { fast: [`${providerPrefix}/gpt-*`] };
    expect(resolveConfiguredModel({ configuredModel: "fast", aliasMap, reflectData })).toMatchObject({
      resolvedModel: `${providerPrefix}/gpt-5.4`,
      provider: "copilot",
      status: "resolved",
    });
    expect(resolveConfiguredModel({ configuredModel: `${providerPrefix}/fast`, aliasMap, reflectData })).toMatchObject({
      resolvedModel: `${providerPrefix}/gpt-5.4`,
      provider: "copilot",
      status: "resolved",
    });
  });

  it("resolves google/ and gemini/ aliases without letting upstream model namespaces hijack another provider", () => {
    const reflectData = {
      endpoints: [
        { configured: true, provider: "openai", models: ["google/gemini-2.5-pro"] },
        { configured: true, provider: "gemini", models: ["gemini-2.5-pro"] },
      ],
    };
    expect(resolveConfiguredCopilotModel({ configuredModel: "gpro", aliasMap: { gpro: ["gemini/gemini-2.5-pro"] }, reflectData })).toBe("gemini/gemini-2.5-pro");
    expect(
      resolveConfiguredCopilotModel({
        configuredModel: "image-generation",
        aliasMap: { "image-generation": ["google/imagen*"] },
        reflectData: { endpoints: [{ configured: true, provider: "google", models: ["imagen-4.0-generate-001"] }] },
      })
    ).toBe("google/imagen-4.0-generate-001");
    expect(
      resolveConfiguredModel({
        configuredModel: "gemini-flash",
        provider: "gemini",
        aliasMap: { "gemini-flash": ["google/gemini-*flash*"] },
        reflectData: { endpoints: [{ configured: true, provider: "google", models: ["gemini-3.8-flash"] }] },
      })
    ).toMatchObject({ resolvedModel: "gemini-3.8-flash", provider: "gemini", status: "resolved" });
  });

  it("selectLatestGlobMatch ranks date-stamped models by full date (Aug > May)", () => {
    const result = selectLatestGlobMatch("copilot/gpt-4o*", ["copilot/gpt-4o-2024-05-13", "copilot/gpt-4o-2024-08-06"]);
    expect(result).toBe("copilot/gpt-4o-2024-08-06");
  });

  it("resolves diamond alias graph without false circular-reference error", () => {
    const diamondAliasMap = {
      combo: ["path-a", "path-b"],
      "path-a": ["shared-fail", "shared"],
      "path-b": ["shared"],
      "shared-fail": ["nonexistent-model-xyz"],
      shared: ["copilot/*haiku*"],
    };
    // A non-null result proves no false circular-reference error was raised for "shared"
    // (which is reachable via both path-a and path-b).
    const result = resolveModelAlias("combo", diamondAliasMap, ["copilot/claude-haiku-4.5"]);
    expect(result).toBe("copilot/claude-haiku-4.5");
  });
});

// Without AWF, only explicit overlay metadata can disambiguate aliases from exact IDs.
describe("resolveEngineModel without a possible catalogue", () => {
  const run = (configuredModel, env = {}) => resolveEngineModel({ engine: "test", configuredModel, aliasMap: ALIAS_MAP, reflectData: null, env, record: false });
  const { _resetModelCostsCache } = require("./model_costs.cjs");
  let directory;
  let previousPath;
  beforeEach(() => {
    previousPath = process.env.GH_AW_MODELS_JSON_PATH;
    directory = fs.mkdtempSync(path.join(require("os").tmpdir(), "gh-aw-alias-models-"));
    process.env.GH_AW_MODELS_JSON_PATH = path.join(directory, "models.json");
    fs.writeFileSync(process.env.GH_AW_MODELS_JSON_PATH, JSON.stringify({ providers: { "github-copilot": { models: { "gpt-5-mini": {}, "gpt-5.4": {}, "gpt-5.5": {}, "gpt-5": {} } } } }));
    _resetModelCostsCache();
  });
  afterEach(() => {
    fs.rmSync(directory, { recursive: true, force: true });
    if (previousPath === undefined) delete process.env.GH_AW_MODELS_JSON_PATH;
    else process.env.GH_AW_MODELS_JSON_PATH = previousPath;
    _resetModelCostsCache();
  });

  it("recognizes only explicitly configured model ids", () => {
    for (const id of ["gpt-5-mini", "gpt-5.4", "gpt-5.5", "gpt-5"]) expect(isExplicitModelId(id)).toBe(true);
    for (const alias of ["small", "opus", "auto", "sonnet", "mini"]) expect(isExplicitModelId(alias)).toBe(false);
  });

  it("preserves native model-shaped IDs without a pricing overlay", async () => {
    delete process.env.GH_AW_MODELS_JSON_PATH;
    _resetModelCostsCache();
    expect(isExplicitModelId("gpt-5-mini")).toBe(false);
    for (const model of ["copilot/gpt-5-mini", "gpt-5.5", "gpt-5", "openai/gpt-5.4?effort=high"]) {
      expect(await run(model)).toMatchObject({ engineModel: model, status: "exact", alias: false });
    }
    expect(await run("custom-exact-model")).toMatchObject({ engineModel: "custom-exact-model", status: "exact" });
  });

  it.each(["copilot/gpt-5.4", "copilot/gpt-5-mini", "gpt-5.5", "gpt-5", "copilot/gpt-5"])("passes %s through as exact", async model => {
    expect(await run(model)).toMatchObject({ engineModel: model, alias: false, status: "exact" });
  });

  it.each(["small", "copilot/opus", "auto"])("fails pure alias %s with catalog_unavailable", async model => {
    await expect(run(model)).rejects.toMatchObject({ reason: "catalog_unavailable", message: `model-catalog retrieval prevented alias resolution for '${model}'` });
  });

  it("does not mistake user-defined version-shaped glob aliases for native model IDs", async () => {
    delete process.env.GH_AW_MODELS_JSON_PATH;
    _resetModelCostsCache();
    await expect(resolveEngineModel({ engine: "test", configuredModel: "custom-5", aliasMap: { "custom-5": ["copilot/custom-5*"] }, reflectData: null, env: {}, record: false })).rejects.toMatchObject({ reason: "catalog_unavailable" });
    await expect(resolveEngineModel({ engine: "test", configuredModel: "gpt-5", aliasMap: { "gpt-5": ["copilot/other-model*"] }, reflectData: null, env: {}, record: false })).rejects.toMatchObject({ reason: "catalog_unavailable" });
  });

  it("keeps the with-AWF rule: incomplete discovery fails an alias that is also a model id", async () => {
    await expect(run("copilot/gpt-5-mini", { AWF_REFLECT_ENABLED: "1" })).rejects.toMatchObject({ reason: "catalog_unavailable" });
  });

  it("overlays GH_AW_MODEL_ALIASES on the bundled built-ins", () => {
    expect(loadModelAliasMap({ env: { GH_AW_MODEL_ALIASES: '{"opus":["anthropic/claude-opus-4-7"]}', GH_AW_AWF_CONFIG_PATH: "/nonexistent" } })).toEqual({ ...ALIAS_MAP, opus: ["anthropic/claude-opus-4-7"] });
  });
});

describe("resolveEngineModel with engine.model-catalog: false", () => {
  const run = (configuredModel, aliases) => {
    const logs = [];
    const env = { GH_AW_MODEL_CATALOG: "false", ...(aliases ? { GH_AW_MODEL_ALIASES: JSON.stringify(aliases) } : {}) };
    return resolveEngineModel({ engine: "test", configuredModel, reflectData: null, env, record: false, logger: msg => logs.push(msg) }).then(result => ({ result, logs }));
  };

  it("warns that a workflow-defined alias is passed through verbatim", async () => {
    for (const model of ["gpt-fast", "copilot/gpt-fast?effort=high"]) {
      const { result, logs } = await run(model, { "gpt-fast": ["copilot/gpt-5.6*"] });
      expect(result).toMatchObject({ engineModel: model, status: "exact", alias: false });
      expect(logs.some(msg => msg.includes("warning") && msg.includes("workflow-defined alias 'gpt-fast'"))).toBe(true);
    }
  });

  it("does not warn for built-in aliases or concrete ids", async () => {
    for (const model of ["gpt-5-mini", "small", "my-deployment"]) {
      const { result, logs } = await run(model, { "gpt-fast": ["copilot/gpt-5.6*"] });
      expect(result).toMatchObject({ engineModel: model, status: "exact" });
      expect(logs.some(msg => msg.includes("warning"))).toBe(false);
    }
  });
});

describe("bundled built-in model aliases", () => {
  const env = { GH_AW_AWF_CONFIG_PATH: "/nonexistent" };

  it("ships a copy identical to pkg/workflow/data/model_aliases.json", () => {
    expect(fs.readFileSync(path.join(__dirname, "model_aliases.json"), "utf8")).toBe(fs.readFileSync(path.join(__dirname, "../../../pkg/workflow/data/model_aliases.json"), "utf8"));
  });

  it("loads the built-ins from the bundled file with no alias env var", () => {
    expect(loadBuiltinModelAliases()).toEqual(ALIAS_MAP);
    expect(loadModelAliasMap({ env })).toEqual(ALIAS_MAP);
    expect(loadModelAliasMap({ env, envVar: "GH_AW_PI_MODEL_ALIASES" })).toEqual(ALIAS_MAP);
  });

  it("lets workflow and imported aliases from the env var override and extend the built-ins", () => {
    const overrides = { opus: ["anthropic/claude-opus-4-7"], team: ["copilot/gpt-5.4"] };
    const merged = loadModelAliasMap({ env: { ...env, GH_AW_MODEL_ALIASES: JSON.stringify(overrides) } });
    expect(merged).toEqual({ ...ALIAS_MAP, ...overrides });
    expect(merged?.sonnet).toEqual(ALIAS_MAP.sonnet);
    expect(loadModelAliasMap({ env: { ...env, GH_AW_PI_MODEL_ALIASES: JSON.stringify(overrides) }, envVar: "GH_AW_PI_MODEL_ALIASES" })).toEqual({ ...ALIAS_MAP, ...overrides });
  });

  it("does not let callers mutate the cached built-ins", () => {
    const first = loadBuiltinModelAliases();
    first?.sonnet.push("mutated");
    expect(loadBuiltinModelAliases()?.sonnet).toEqual(ALIAS_MAP.sonnet);
  });
});

// Threat detection selection with the built-in alias map (github/gh-aw#74955).
describe("built-in detection alias selection", () => {
  // Exact 26-model Copilot catalog from cli/cli run 41881019520 (sandbox/firewall/awf-reflect.json).
  const CLI_CLI_CATALOG = [
    "claude-opus-4.8",
    "claude-opus-4.8-fast",
    "claude-opus-5",
    "claude-sonnet-5",
    "gpt-3.5-turbo",
    "gpt-3.5-turbo-0613",
    "gpt-4",
    "gpt-4-0613",
    "gpt-4-o-preview",
    "gpt-4.1",
    "gpt-4.1-2025-04-14",
    "gpt-41-copilot",
    "gpt-4o",
    "gpt-4o-2024-05-13",
    "gpt-4o-2024-08-06",
    "gpt-4o-2024-11-20",
    "gpt-4o-mini",
    "gpt-4o-mini-2024-07-18",
    "gpt-5.3-codex",
    "gpt-5.6-luna",
    "gpt-5.6-luna-utility",
    "gpt-5.6-sol",
    "gpt-5.6-terra",
    "text-embedding-3-small",
    "text-embedding-3-small-inference",
    "text-embedding-ada-002",
  ];

  // Mirrors the compiled detection step: COPILOT_MODEL: ${{ vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || 'detection' }}
  const detectionConfiguredModel = (vars = {}) => vars.GH_AW_MODEL_DETECTION_COPILOT || vars.GH_AW_DEFAULT_MODEL_COPILOT || "detection";

  const resolveDetection = async (models, vars) => {
    const aliasMap = loadBuiltinModelAliases();
    expect(aliasMap).toEqual(ALIAS_MAP);
    const result = await resolveEngineModel({
      engine: "copilot",
      role: "detection",
      configuredModel: detectionConfiguredModel(vars),
      aliasMap,
      reflectData: { models_fetch_complete: true, endpoints: [{ configured: true, provider: "copilot", models }] },
      env: {},
      record: false,
      normalize: r => normalizeForCopilotCLI(r.resolvedModel),
    });
    return result.engineModel;
  };

  it("resolves the real cli/cli catalog to gpt-5.6-luna, never the utility variant", async () => {
    expect(CLI_CLI_CATALOG).toHaveLength(26);
    expect(await resolveDetection(CLI_CLI_CATALOG)).toBe("gpt-5.6-luna");
  });

  it("keeps preferring haiku over Luna models", async () => {
    expect(await resolveDetection(["claude-haiku-5.5", "gpt-5.6-luna", "gpt-6-luna"])).toBe("claude-haiku-5.5");
  });

  it("selects the latest Luna model and ignores suffixed Luna variants", async () => {
    expect(await resolveDetection(["gpt-5.6-luna", "gpt-6-luna", "gpt-5.6-luna-utility", "gpt-6-luna-decisions"])).toBe("gpt-6-luna");
  });

  it("falls back to the agent tier when no small model is available", async () => {
    expect(await resolveDetection(["claude-sonnet-5", "claude-opus-4.8", "gpt-5.6-sol"])).toBe("claude-sonnet-5");
  });

  it("does not match suffixed Luna variants and falls through to the agent tier", async () => {
    expect(await resolveDetection(["gpt-5.6-luna-utility", "gpt-6-luna-decisions", "claude-sonnet-5"])).toBe("claude-sonnet-5");
  });

  it("falls back to the small-agent tier when no small or Luna model is available", async () => {
    expect(await resolveDetection(["gemini-3.8-flash", "claude-sonnet-5", "gpt-5.6-sol"])).toBe("gemini-3.8-flash");
  });

  it("selects Luna when Haiku, GPT-5 Mini/Nano and Gemini Flash Lite are absent", async () => {
    expect(await resolveDetection(["gpt-5.6-luna", "gemini-3.8-flash", "claude-sonnet-5"])).toBe("gpt-5.6-luna");
  });

  it("keeps an explicit GH_AW_MODEL_DETECTION_COPILOT override", async () => {
    expect(await resolveDetection(CLI_CLI_CATALOG, { GH_AW_MODEL_DETECTION_COPILOT: "gpt-5.3-codex" })).toBe("gpt-5.3-codex");
  });
});

// Copilot catalogue from github/gh-aw#76961, where `auto` chose a Decisions-only model.
describe("alias wildcards and automatic selection eligibility", () => {
  const ROUTING_MODELS = [
    { model_id: "claude-haiku-4.5", automatic_selection_eligible: true },
    { model_id: "gpt-5.3-codex", automatic_selection_eligible: true },
    { model_id: "gpt-5.6-luna-utility", automatic_selection_eligible: false, automatic_selection_reason: "model_picker_disabled" },
    { model_id: "gpt-6-luna-decisions", automatic_selection_eligible: false, automatic_selection_reason: "no_agent_endpoint" },
    { model_id: "text-embedding-3-small", automatic_selection_eligible: false, automatic_selection_reason: "no_agent_endpoint" },
  ];
  const reflect = (routingModels = ROUTING_MODELS) => ({
    models_fetch_complete: true,
    endpoints: [{ configured: true, provider: "copilot", models: ROUTING_MODELS.map(model => model.model_id), ...(routingModels ? { routing_models: routingModels } : {}) }],
  });
  const resolve = (configuredModel, options = {}) => resolveConfiguredModel({ configuredModel, aliasMap: ALIAS_MAP, reflectData: reflect(), ...options }).modelId;

  it.each(["auto", "large", "gpt-5"])("resolves %s past models that cannot serve an agent", configuredModel => {
    expect(resolve(configuredModel)).toBe("gpt-5.3-codex");
    expect(resolve(configuredModel, { provider: "copilot" })).toBe("gpt-5.3-codex");
  });

  it("filters a caller-supplied catalogue with the /reflect eligibility", () => {
    const ids = ROUTING_MODELS.map(model => model.model_id);
    expect(resolve("auto", { catalog: ids.map(id => `copilot/${id}`) })).toBe("gpt-5.3-codex");
    expect(resolve("auto", { catalog: ids, provider: "copilot" })).toBe("gpt-5.3-codex");
  });

  it("fails an alias whose only wildcard matches are not automatically selectable", () => {
    expect(() => resolve("gpt-6")).toThrow(expect.objectContaining({ reason: "model_unavailable" }));
  });

  it("logs the wildcard matches it skipped", () => {
    const messages = [];
    resolve("auto", { logger: message => messages.push(message) });
    expect(messages).toContain("model alias resolution: 'copilot/gpt-6*' skipped copilot/gpt-6-luna-decisions: AWF marks them as not automatically selectable");
    expect(messages).toContain("model alias resolution: 'copilot/gpt-5*' skipped copilot/gpt-5.6-luna-utility: AWF marks them as not automatically selectable");
  });

  it.each(["evals", "copilot/gpt-6-luna-decisions"])("keeps the explicit choice %s", configuredModel => {
    expect(resolve(configuredModel)).toBe("gpt-6-luna-decisions");
  });

  it.each([
    ["without routing_models", null],
    ["without the eligibility field", ROUTING_MODELS.map(({ model_id }) => ({ model_id }))],
  ])("leaves resolution unchanged when /reflect is %s", (_, routingModels) => {
    expect(resolveConfiguredModel({ configuredModel: "auto", aliasMap: ALIAS_MAP, reflectData: reflect(routingModels) }).modelId).toBe("gpt-6-luna-decisions");
  });
});

describe("authored default alias ('')", () => {
  const defaultAliasMap = { ...ALIAS_MAP, "": ["sonnet", "gpt-5"] };
  const reflect = (models, extra = {}) => ({
    models_fetch_complete: true,
    endpoints: [{ configured: true, provider: "copilot", models, ...extra }],
  });

  it("resolves an empty model through aliasMap[''] with provider scoping and eligibility filtering", () => {
    const reflectData = reflect(["gpt-5.3-codex", "gpt-5.6-luna-utility"], {
      routing_models: [
        { model_id: "gpt-5.3-codex", automatic_selection_eligible: true },
        { model_id: "gpt-5.6-luna-utility", automatic_selection_eligible: false },
      ],
    });
    expect(resolveConfiguredModel({ configuredModel: "", aliasMap: defaultAliasMap, reflectData, provider: "github" })).toEqual({
      configuredModel: "",
      resolvedModel: "gpt-5.3-codex",
      modelId: "gpt-5.3-codex",
      provider: "copilot",
      alias: true,
      status: "resolved",
    });
    expect(resolveConfiguredModel({ configuredModel: "", aliasMap: { "": ["copilot/claude-sonnet-5?effort=high"] }, reflectData: reflect(["claude-sonnet-5"]), provider: "github" })).toMatchObject({
      resolvedModel: "claude-sonnet-5?effort=high",
      modelId: "claude-sonnet-5?effort=high",
      alias: true,
      status: "resolved",
    });
  });

  it("throws catalog_unavailable or model_unavailable when aliasMap[''] cannot resolve", () => {
    expect(() => resolveConfiguredModel({ configuredModel: "", aliasMap: defaultAliasMap, reflectData: null, provider: "github" })).toThrow(
      expect.objectContaining({ reason: "catalog_unavailable", configuredModel: "", provider: "copilot" })
    );
    expect(() => resolveConfiguredModel({ configuredModel: "", aliasMap: defaultAliasMap, reflectData: reflect(["claude-haiku-4.5"]), provider: "github" })).toThrow(
      expect.objectContaining({ reason: "model_unavailable", configuredModel: "", provider: "copilot" })
    );
    expect(() =>
      resolveConfiguredModel({
        configuredModel: "",
        aliasMap: { "": ["copilot/sonnet", "anthropic/sonnet"], sonnet: ["copilot/*sonnet*", "anthropic/*sonnet*"] },
        reflectData: {
          endpoints: [
            { configured: true, provider: "copilot", models: ["gpt-4o"] },
            { configured: true, provider: "anthropic", models: null },
          ],
        },
      })
    ).toThrow(expect.objectContaining({ reason: "catalog_unavailable", configuredModel: "" }));
  });

  it("treats empty model as exact without a non-empty default alias and ignores malformed empty-key inputs", () => {
    const reflectData = reflect(["claude-sonnet-5"]);
    expect(resolveConfiguredModel({ configuredModel: "", aliasMap: ALIAS_MAP, reflectData, provider: "github" })).toMatchObject({ resolvedModel: "", alias: false, status: "exact" });
    expect(resolveConfiguredModel({ configuredModel: "", aliasMap: { "": [] }, reflectData, provider: "github" })).toMatchObject({ resolvedModel: "", alias: false, status: "exact" });
    expect(resolveConfiguredModel({ configuredModel: "", aliasMap: { "": ["", "   ", "?effort=high"] }, reflectData, provider: "github" })).toMatchObject({ resolvedModel: "", alias: false, status: "exact" });
    expect(resolveConfiguredModel({ configuredModel: " ", aliasMap: defaultAliasMap, reflectData, provider: "github" })).toMatchObject({ resolvedModel: "", alias: false, status: "exact" });
    expect(resolveConfiguredModel({ configuredModel: "copilot/", aliasMap: defaultAliasMap, reflectData })).toMatchObject({ resolvedModel: "copilot/", alias: false, status: "exact" });
    expect(resolveConfiguredModel({ configuredModel: "?effort=high", aliasMap: defaultAliasMap, reflectData })).toMatchObject({ resolvedModel: "?effort=high", alias: false, status: "exact" });
  });

  it("skips empty entries in alias lists without invoking aliasMap[''] or logging a cycle", () => {
    const logs = [];
    const aliasMap = { "": ["", "copilot/gpt-4o"], custom: ["", "copilot/claude-haiku-4.5"] };
    expect(resolveModelAlias("", aliasMap, ["copilot/gpt-4o"], { logger: msg => logs.push(msg) })).toBe("copilot/gpt-4o");
    expect(resolveModelAlias("custom", aliasMap, ["copilot/gpt-4o", "copilot/claude-haiku-4.5"], { logger: msg => logs.push(msg) })).toBe("copilot/claude-haiku-4.5");
    expect(logs).toEqual([]);
  });

  it("refreshes /reflect once in resolveEngineModel for an authored default alias and preserves model_unavailable", async () => {
    const refreshed = reflect(["claude-sonnet-5"]);
    const resolved = await resolveEngineModel({
      engine: "pi",
      configuredModel: "",
      provider: "github",
      aliasMap: defaultAliasMap,
      reflectData: null,
      refetchReflectData: async () => refreshed,
      env: { AWF_REFLECT_ENABLED: "1" },
      record: false,
      normalize: result => result.modelId,
    });
    expect(resolved).toMatchObject({ engineModel: "claude-sonnet-5", status: "resolved", reflectData: refreshed });

    await expect(
      resolveEngineModel({
        engine: "pi",
        configuredModel: "",
        provider: "github",
        aliasMap: defaultAliasMap,
        reflectData: reflect(["claude-haiku-4.5"]),
        refetchReflectData: async () => null,
        env: { AWF_REFLECT_ENABLED: "1" },
        record: false,
      })
    ).rejects.toMatchObject({ reason: "model_unavailable", configuredModel: "" });
  });
});
