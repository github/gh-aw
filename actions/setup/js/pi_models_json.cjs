// @ts-check

/**
 * Pi models.json generator
 *
 * Runs before the Pi CLI starts (when the AWF firewall/api-proxy sidecar is
 * enabled) and writes the models.json that registers the "aw-gateway"
 * provider Pi routes its inference calls through.
 *
 * The provider's gateway port is compiled into gh-aw as a fallback, but AWF's
 * actual port assignment is authoritative and can only be confirmed at
 * runtime via the api-proxy sidecar's /reflect endpoint (see
 * docs/src/content/docs/experimental/awf-reflect.md). This script queries
 * /reflect first and only falls back to the compile-time port when /reflect
 * is unavailable or does not report a configured endpoint for the resolved
 * provider, so Pi always targets the live gateway port instead of a
 * potentially stale compiled-in value.
 *
 * Environment variables:
 *   GH_AW_PI_MODEL_ID              — legacy Pi model ID override (without provider prefix)
 *   GH_AW_PI_MODEL                 — configured model (exact id or gh-aw alias, optional provider/ prefix)
 *   GH_AW_PI_MODEL_ALIASES         — workflow-defined and imported gh-aw aliases (JSON; built-ins ship in model_aliases.json)
 *   GH_AW_PI_MODEL_FILE            — where the resolved main model id is written for the Pi CLI
 *                                    (defaults to /tmp/gh-aw/pi-model)
 *   GH_AW_PI_CONTEXT_WINDOW        — optional model context window to write into models.json
 *   GH_AW_PI_GATEWAY_SECRET_ENV    — name of the env var holding the provider API key
 *   GH_AW_PI_GATEWAY_FALLBACK_PORT — compile-time api-proxy port, used when /reflect
 *                                    is unavailable or has no matching configured endpoint
 *   GH_AW_LLM_PROVIDER             — normalized provider name ("github", "anthropic", "openai")
 *   GH_AW_PI_MODELS_JSON_PATH      — output path (defaults to PI_CODING_AGENT_DIR/models.json)
 *   PI_CODING_AGENT_DIR            — Pi agent config directory (defaults to /tmp/gh-aw/pi-agent-dir)
 *   AWF_REFLECT_ENABLED            — "1" when the AWF api-proxy sidecar is running
 */

"use strict";

const fs = require("fs");
const path = require("path");
const { fetchAWFReflect, getCatalogModelEntry, normalizeReflectProviderName, REFLECT_PROVIDER_ALIASES, resolveProviderEndpointFromReflect, hasAzureOIDCProviderEndpoint } = require("./awf_reflect.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { loadModelsJson } = require("./model_costs.cjs");
const { openPiDurableSession } = require("./durable_native_session.cjs");
const { applyPiThinkingSelection, findPiDoubleDash, loadPiSDK, nativePiProvider, parsePiConfig, PI_VALUE_FLAGS, piSupportsMaxThinkingLevel, readPiSettings, resolvePiMainThinkingLevel, stagePiArtifacts } = require("./pi_runtime.cjs");
const { preparePiSubagents } = require("./pi_subagent_config.cjs");
const {
  buildProviderCatalog,
  canonicalModelProvider,
  filterAutomaticallySelectable,
  isModelCatalogDisabled,
  loadModelAliasMap,
  ModelAliasResolutionError,
  recordModelResolution,
  resolveEngineModel,
  resolveModelAlias,
  splitModelIdentifier,
} = require("./resolve_model_alias.cjs");
const {
  ROUTING_REASONING_EFFORTS,
  PI_ROUTING_ENDPOINT_APIS,
  PI_API_ROUTING_ENDPOINTS,
  resolveAWFModelRoutingSelection,
  getAWFRoutingModel,
  getAWFRoutingModelAmbiguityError,
  mapAWFRoutingEffort,
  recordAWFModelRoutingOutcome,
  getAWFModelRoutingPolicy,
  getAWFModelRoutingFailureCode,
  canUseAWFMainModelSelector,
  hasAuthoredDefaultAlias,
  hasAWFModelRecovery,
  parseAutomaticModelSelector,
  selectModelFromAWF,
} = require("./awf_model_routing.cjs");

const DEFAULT_PI_CODING_AGENT_DIR = "/tmp/gh-aw/pi-agent-dir";
const PI_ROUTING_POLICY = getAWFModelRoutingPolicy("pi");
const PI_ROUTING_ENDPOINTS = PI_ROUTING_POLICY.endpoints;
const PI_THINKING_LEVELS = ROUTING_REASONING_EFFORTS.map(effort => (effort === "none" ? "off" : effort));
const COPILOT_CLAUDE_SONNET_5_CONTEXT_WINDOW = 1000000;
const CONTROL_CHARACTERS_RE = /[\u0000-\u001f\u007f-\u009f]/g;

/** @typedef {{api: string, reasoning: boolean, thinkingLevelMap: Record<string, string|null>}} PiGatewaySelection */

// prettier-ignore
const DEFAULT_LOGGER = /** @type {(msg: string) => void} */ (msg => process.stderr.write(`[gh-aw/pi-models-json] ${new Date().toISOString()} ${msg}\n`));

function escapeControlCharacters(value) {
  return String(value).replace(CONTROL_CHARACTERS_RE, character => `\\u${character.charCodeAt(0).toString(16).padStart(4, "0")}`);
}

/**
 * Resolve the models.json gateway base URL for the given provider, preferring
 * the live /reflect data and falling back to the compile-time port.
 *
 * @param {{
 *   provider: string,
 *   fallbackPort: number,
 *   reflectData?: any,
 *   logger: (msg: string) => void,
 * }} options
 * @returns {{ baseUrl: string, source: "reflect"|"fallback" }}
 */
function resolveGatewayBaseUrl(options) {
  const { provider, fallbackPort, reflectData, logger } = options;
  const fallbackBaseUrl = `http://api-proxy:${fallbackPort}`;
  if (!reflectData) {
    return { baseUrl: fallbackBaseUrl, source: "fallback" };
  }
  const resolved = resolveProviderEndpointFromReflect({ provider, reflectData, logger });
  const normalizedProvider = normalizeReflectProviderName(provider, "openai");
  const normalizedEndpointProvider = normalizeReflectProviderName(resolved?.endpointProvider);
  const providerAliases = REFLECT_PROVIDER_ALIASES[normalizedProvider] || new Set([normalizedProvider]);
  if (resolved && resolved.baseUrl && providerAliases.has(normalizedEndpointProvider)) {
    return { baseUrl: resolved.baseUrl, source: "reflect" };
  }
  if (resolved && resolved.baseUrl) {
    logger(`warning: /reflect resolved provider=${normalizedProvider} to endpointProvider=${normalizedEndpointProvider}; using fallback port ${fallbackPort}`);
  }
  return { baseUrl: fallbackBaseUrl, source: "fallback" };
}

/**
 * Build the Pi models.json payload that registers a single custom provider
 * named "aw-gateway" pointing at the resolved AWF LLM gateway base URL.
 *
 * Pi's resolveConfigValue() resolves the "apiKey" value by looking up
 * process.env[apiKey], so passing the secret env-var name (e.g.
 * "COPILOT_GITHUB_TOKEN") causes Pi to automatically use the value that is
 * already present in the container environment.
 *
 * @param {{ baseUrl: string, apiKeyEnvVar: string, modelId: string, api?: string, provider?: string, nativeProvider?: string, contextWindow?: number|string, metadata?: Record<string, any>, models?: Record<string, any>[], logger?: (msg: string) => void }} options
 * @returns {string}
 */
function buildModelsJSON(options) {
  const { baseUrl, modelId, api, provider, nativeProvider, metadata = {}, contextWindow: configuredContextWindow, logger = () => {} } = options;
  // Pi's built-in github-copilot catalog lists claude-sonnet-5 with a 1M context window.
  const fallbackContextWindow = provider === "github" && modelId === "claude-sonnet-5" ? COPILOT_CLAUDE_SONNET_5_CONTEXT_WINDOW : undefined;
  const resolvedContextWindow = resolveContextWindow(configuredContextWindow, logger);
  const contextWindow = resolvedContextWindow === undefined ? fallbackContextWindow : resolvedContextWindow;
  return JSON.stringify({
    providers: {
      "aw-gateway": {
        baseUrl,
        api: api || "openai-completions",
        // AWF owns the upstream credential; Pi only needs a non-secret placeholder.
        apiKey: "awf-proxy",
        models: [
          {
            ...metadata,
            id: modelId,
            ...(contextWindow ? { contextWindow } : {}),
            // Copilot's Responses adapter only supports apply_patch custom tools.
            ...(provider === "github" && api === "openai-responses" ? { compat: { ...metadata.compat, supportsOpenAIGrammarTools: false } } : {}),
          },
          ...(options.models || []),
        ],
      },
      ...(nativeProvider && !["github-copilot", "anthropic", "openai", "google"].includes(nativeProvider) ? { [nativeProvider]: { baseUrl, apiKey: "awf-proxy" } } : {}),
    },
  });
}

/**
 * Resolve a configured context window, returning undefined for empty or invalid values so callers can apply a fallback.
 *
 * @param {number|string|undefined} value
 * @param {(msg: string) => void} logger
 * @returns {number|undefined}
 */
function resolveContextWindow(value, logger) {
  if (value === undefined || value === "") {
    return undefined;
  }
  const parsed = typeof value === "number" ? value : Number(value);
  if (!Number.isSafeInteger(parsed) || parsed <= 0) {
    logger(`warning: ignoring invalid contextWindow=${JSON.stringify(value)}; expected a positive integer`);
    return undefined;
  }
  return parsed;
}

/**
 * Resolve the Pi API family for a given normalized GH_AW_LLM_PROVIDER value.
 *
 * Real OpenAI models are only published under the "openai-responses" API in Pi's
 * upstream model catalog (@earendil-works/pi-ai) — the "openai-completions" family
 * is reserved for OpenAI-compatible-but-not-OpenAI providers (Groq, DeepSeek, etc.).
 * Since OpenAI's Chat Completions endpoint rejects function tools whenever
 * reasoning_effort is anything other than "none" (see
 * https://developers.openai.com/api/docs/guides/responses-vs-chat-completions),
 * routing the "openai" provider through /responses keeps tool calling working for
 * all reasoning-capable models without requiring workflow authors to opt in.
 *
 * GitHub/Copilot models keep their chat-completions-style gateway protocol.
 * Anthropic uses its native Messages API so the proxy receives /v1/messages and
 * can apply Anthropic prompt caching.
 *
 * @param {string} provider - normalized GH_AW_LLM_PROVIDER value (e.g. "openai", "anthropic", "github")
 * @returns {string}
 */
function resolvePiApiForProvider(provider) {
  if (provider === "openai" || provider === "codex") {
    return "openai-responses";
  }
  if (provider === "google" || provider === "gemini") return "google-generative-ai";
  return provider === "anthropic" ? "anthropic-messages" : "openai-completions";
}

/**
 * Load the optional runtime copy of the AWF config.
 * @param {NodeJS.ProcessEnv} [env]
 * @param {(msg: string) => void} [routingLogger] - Enables routed startup diagnostics and rejects unreadable configs.
 * @returns {any}
 */
function loadPiAwfConfig(env = process.env, routingLogger) {
  const configPath = env.GH_AW_AWF_CONFIG_PATH || path.join(env.GH_AW_TMP_DIR || "/tmp/gh-aw", "awf-config.json");
  try {
    return JSON.parse(fs.readFileSync(configPath, "utf8"));
  } catch (error) {
    if (!routingLogger) return null;
    if (error instanceof Error && "code" in error && error.code === "ENOENT") {
      routingLogger(`warning: AWF config not found at ${configPath}; using the Pi catalog to resolve the routed API`);
      return null;
    }
    throw new Error(`Cannot read AWF config for Pi model routing at ${configPath}`, { cause: error });
  }
}

const PI_THINKING_SUFFIX_RE = /^(.*):(off|none|minimal|low|medium|high|xhigh|max)$/i;

/**
 * Extract an explicit Pi CLI `--model` / `-m` argument from `GH_AW_PI_ARGS`, separating
 * Pi's optional `:<thinking>` suffix so model ID validation and effort stay accurate.
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {{ model: string, thinking: string | null } | null}
 */
function extractPiCLIModelOverride(env = process.env) {
  if (!env.GH_AW_PI_ARGS) return null;
  try {
    const args = JSON.parse(env.GH_AW_PI_ARGS);
    if (!Array.isArray(args)) return null;
    const stopIndex = findPiDoubleDash(args);
    const limit = stopIndex >= 0 ? stopIndex : args.length;
    let raw = "";
    for (let i = 0; i < limit; i++) {
      const arg = args[i];
      if ((arg === "--model" || arg === "-m") && i + 1 < limit) raw = String(args[++i] || "").trim();
      else if (typeof arg === "string" && arg.startsWith("--model=")) raw = arg.slice("--model=".length).trim();
      else if (typeof arg === "string" && arg.startsWith("-m=")) raw = arg.slice("-m=".length).trim();
      else if (PI_VALUE_FLAGS.has(arg) && i + 1 < limit) i++;
    }
    if (!raw) return null;
    const match = PI_THINKING_SUFFIX_RE.exec(raw);
    if (match && match[1].trim()) {
      return { model: match[1].trim(), thinking: match[2].toLowerCase() };
    }
    return { model: raw, thinking: null };
  } catch {
    // Ignore invalid JSON; pi_runtime.cjs validates GH_AW_PI_ARGS.
  }
  return null;
}

/**
 * Extract an explicit Pi CLI `--thinking` argument from `GH_AW_PI_ARGS`, if present.
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {string | null}
 */
function extractPiCLIThinkingOverride(env = process.env) {
  if (!env.GH_AW_PI_ARGS) return null;
  try {
    const args = JSON.parse(env.GH_AW_PI_ARGS);
    if (!Array.isArray(args)) return null;
    const stopIndex = findPiDoubleDash(args);
    const limit = stopIndex >= 0 ? stopIndex : args.length;
    /** @type {string | null} */
    let thinking = null;
    for (let i = 0; i < limit; i++) {
      const arg = args[i];
      if (arg === "--thinking" && i + 1 < limit) thinking = String(args[++i] || "").trim() || null;
      else if (typeof arg === "string" && arg.startsWith("--thinking=")) thinking = arg.slice("--thinking=".length).trim() || null;
      else if (PI_VALUE_FLAGS.has(arg) && i + 1 < limit) i++;
    }
    return thinking;
  } catch {
    // Ignore invalid JSON; pi_runtime.cjs validates GH_AW_PI_ARGS.
  }
  return null;
}

/**
 * Fail before inference when a completed proxy model inventory excludes the selected model,
 * unless `engine.model-catalog: false` is set or AWF has active recovery/fallbackModels and
 * Pi can bind the unlisted pin unambiguously via catalog metadata or `engine.config.model.api`.
 * Throws ModelAliasResolutionError with cause model_unavailable when failing closed.
 *
 * @param {{ provider: string, modelId: string, configuredModel?: string, reflectData?: any, awfConfig?: any, allowRecoveryHandoff?: boolean, hasApiMetadata?: boolean, env?: NodeJS.ProcessEnv, logger?: (msg: string) => void }} options
 */
function validatePiModelAvailability(options) {
  const { provider, modelId, configuredModel, reflectData, logger = () => {} } = options;
  const env = options.env || process.env;
  if (isModelCatalogDisabled(env)) {
    logger("awf-reflect: model availability check skipped (engine.model-catalog is false)");
    return;
  }
  if (!reflectData) {
    logger("awf-reflect: model availability check skipped (reflection data unavailable)");
    return;
  }
  if (reflectData.models_fetch_complete !== true) {
    logger("awf-reflect: model availability check skipped (model discovery incomplete)");
    return;
  }

  const normalizedProvider = normalizeReflectProviderName(provider);
  const isCopilotProvider = REFLECT_PROVIDER_ALIASES.github.has(normalizedProvider);
  const aliases = isCopilotProvider ? REFLECT_PROVIDER_ALIASES.github : REFLECT_PROVIDER_ALIASES[normalizedProvider] || new Set([normalizedProvider]);
  const endpoint = reflectData.endpoints?.find(endpoint => endpoint?.configured === true && aliases.has(normalizeReflectProviderName(endpoint.provider)));
  if (!endpoint) {
    logger(`awf-reflect: model availability check skipped (no configured endpoint for provider=${normalizedProvider})`);
    return;
  }
  const normalizedModelId = modelId.split("?")[0].toLowerCase();
  // Copilot auto is a gateway routing sentinel, not a concrete catalog model.
  if (isCopilotProvider && normalizedModelId === "auto") {
    logger("awf-reflect: Copilot auto selection delegated to the proxy");
    return;
  }
  if (!Array.isArray(endpoint.models)) {
    logger(`awf-reflect: model availability check skipped (endpoint=${endpoint.provider} has no model inventory)`);
    return;
  }

  const advertisedModels = endpoint.models.map(model => {
    if (typeof model === "string") return model.toLowerCase();
    if (model && typeof model === "object") return String(model.id || model.name || "").toLowerCase();
    return "";
  });
  if (advertisedModels.includes(normalizedModelId)) {
    logger(`awf-reflect: model availability confirmed (provider=${endpoint.provider}, model=${modelId})`);
    return;
  }
  if (options.allowRecoveryHandoff) {
    const awfConfig = options.awfConfig !== undefined ? options.awfConfig : loadPiAwfConfig(env);
    if (hasAWFModelRecovery(reflectData, endpoint.provider, awfConfig)) {
      if (options.hasApiMetadata) {
        logger(`awf-reflect: model "${modelId}" is absent from ${endpoint.provider} inventory, but AWF recovery/fallback is active and wire API is bound; handing off to AWF`);
        return;
      }
      logger(`warning: awf-reflect model availability check failed (provider=${endpoint.provider}, model=${modelId}, missing API metadata for AWF recovery handoff)`);
      const error = new ModelAliasResolutionError(configuredModel || modelId, "model_unavailable", { provider: canonicalModelProvider(endpoint.provider) });
      error.message = `Pi cannot bind unlisted model "${modelId}" on ${endpoint.provider} for AWF recovery without Pi catalog metadata or engine.config.model.api; ${error.message}`;
      throw error;
    }
  }
  logger(`warning: awf-reflect model availability check failed (provider=${endpoint.provider}, model=${modelId})`);
  const error = new ModelAliasResolutionError(configuredModel || modelId, "model_unavailable", { provider: canonicalModelProvider(endpoint.provider) });
  // Keep the Pi startup phrase that `gh aw audit` classifies as model_unavailable,
  // followed by the shared message that detect_agent_errors classifies as model not supported.
  error.message = `Pi model "${modelId}" is not advertised by the configured ${endpoint.provider} proxy endpoint; ${error.message}`;
  throw error;
}

/**
 * Resolve a model-specific Pi API from model metadata, rejecting an explicit
 * chat-completions override when the model only supports the Responses API.
 *
 * @param {{ provider: string, modelId: string, model?: any, modelsJson?: any, wireApi?: string, overrideApi?: string, strictOverrideApi?: boolean, logger?: (msg: string) => void }} options
 * @returns {string}
 */
function resolvePiApiForModel(options) {
  const { provider, modelId, model, modelsJson, wireApi: reflectedWireApi, overrideApi, strictOverrideApi = false, logger = () => {} } = options;
  const catalogProvider = ["github", "copilot", "github-copilot"].includes(provider) ? "github-copilot" : provider;
  const catalogEntry = getCatalogModelEntry(modelsJson, modelId, catalogProvider);
  const wireApi = String(catalogEntry?.wire_api || catalogEntry?.wireApi || reflectedWireApi || "")
    .toLowerCase()
    .trim();
  const requiresResponses = model?.api === "openai-responses" || wireApi === "responses";
  const wireApiFamily = {
    responses: "openai-responses",
    "chat-completions": "openai-completions",
    chat_completions: "openai-completions",
    messages: "anthropic-messages",
    "anthropic-messages": "anthropic-messages",
  }[wireApi];
  const catalogApi = model?.api || wireApiFamily;
  if (strictOverrideApi && overrideApi && catalogApi && catalogApi !== overrideApi) {
    throw new Error(`Pi model "${modelId}" API metadata is "${catalogApi}", which does not match routed API "${overrideApi}"`);
  }
  logger(`Pi model API metadata (provider=${provider}, model=${modelId}, catalog_wire_api=${wireApi || "(unset)"}, catalog_api=${model?.api || "(unset)"}, override_api=${overrideApi || "(unset)"})`);
  if (requiresResponses && overrideApi && overrideApi !== "openai-responses") {
    logger(`warning: Pi model API override conflicts with Responses-only model (model=${modelId}, override_api=${overrideApi})`);
    throw new Error(`Pi model "${modelId}" requires the OpenAI Responses API, but engine.config.model.api is "${overrideApi}"`);
  }
  const api = requiresResponses ? "openai-responses" : overrideApi || model?.api || wireApiFamily || resolvePiApiForProvider(provider);
  const source = overrideApi ? "engine.config.model.api" : model?.api ? "Pi model catalog" : wireApiFamily ? "AWF model catalog" : "provider default";
  logger(`resolved model API=${api} (provider=${provider}, model=${modelId}, source=${source})`);
  return api;
}

/**
 * Resolve reasoning support from the selected provider's reflected model metadata.
 *
 * @param {{ provider: string, modelId: string, reflectData?: any }} options
 * @returns {boolean|undefined}
 */
function resolvePiReasoningForModel({ provider, modelId, reflectData }) {
  if (reflectData?.models_fetch_complete !== true) return undefined;
  const normalizedProvider = normalizeReflectProviderName(provider);
  const aliases = REFLECT_PROVIDER_ALIASES[normalizedProvider] || new Set([normalizedProvider]);
  const endpoint = reflectData?.endpoints?.find(endpoint => endpoint?.configured === true && aliases.has(normalizeReflectProviderName(endpoint.provider)));
  if (!endpoint) return undefined;
  const normalizedModelId = modelId.split("?")[0].toLowerCase();
  const routingModel = endpoint.routing_models?.find(model => typeof model?.model_id === "string" && model.model_id.toLowerCase() === normalizedModelId);
  const model = endpoint.model_metadata?.find(model => typeof model?.id === "string" && model.id.toLowerCase() === normalizedModelId);
  const supports = model?.capabilities?.supports;
  const efforts = routingModel?.supported_reasoning_efforts ?? model?.supportedReasoningEfforts ?? supports?.reasoning_effort;
  if (Array.isArray(efforts) && efforts.every(effort => typeof effort === "string")) {
    return efforts.some(effort => effort !== "none");
  }
  if (supports?.reasoningEffort === false) return false;
  return undefined;
}

/**
 * @param {{reasoning?: boolean, thinkingLevelMap?: Record<string, string|null>}} metadata
 * @param {string|null} effort
 * @param {Record<string, string|null>} [thinkingOverrides]
 */
function applyPiSelectedReasoning(metadata, effort, thinkingOverrides) {
  // An effort-free selection must not let Pi fill in its default thinking.
  metadata.reasoning = effort !== null;
  if (effort === null) return;
  const mapped = mapAWFRoutingEffort("pi", effort);
  if (mapped.error) throw new Error(mapped.error);
  if (mapped.effort !== null && thinkingOverrides?.[mapped.effort] === undefined) {
    // Pi requires a mapping to advertise xhigh and max.
    metadata.thinkingLevelMap = { ...metadata.thinkingLevelMap, [mapped.effort]: effort };
  }
}

/** @param {any} model @param {string} thinking */
function piThinkingMapping(model, thinking) {
  if (!model.reasoning) return null;
  const supported = PI_THINKING_LEVELS.filter(level => {
    const mapped = model.thinkingLevelMap?.[level];
    return mapped !== null && ((level !== "xhigh" && level !== "max") || mapped !== undefined);
  });
  // Pi clamps upward to a supported level, then falls back to the highest available level.
  const effective = supported.find(level => PI_THINKING_LEVELS.indexOf(level) >= PI_THINKING_LEVELS.indexOf(thinking)) ?? supported.at(-1) ?? "off";
  const mapped = model.thinkingLevelMap?.[effective];
  return mapped === undefined ? (effective === "off" ? "none" : effective) : mapped;
}

/** @param {any} model @param {string} thinking @param {{reasoning: boolean, thinkingLevelMap: Record<string, string|null>}} selection */
function hasPiThinkingMappingConflict(model, thinking, selection) {
  const original = { ...model, reasoning: model?.reasoning ?? selection.reasoning };
  const selected = { ...original, reasoning: selection.reasoning, thinkingLevelMap: { ...original.thinkingLevelMap, ...selection.thinkingLevelMap } };
  return piThinkingMapping(original, thinking) !== piThinkingMapping(selected, thinking);
}

/**
 * @param {any} reflectData
 * @param {string} [overrideApi]
 * @param {unknown[] | null} [routingEndpoints]
 * @returns {{selection: any, error: string|null}}
 */
function resolvePiModelRouting(reflectData, overrideApi, routingEndpoints = null) {
  const mappedOverride = overrideApi ? PI_API_ROUTING_ENDPOINTS[String(overrideApi).trim()] : "";
  const allowedEndpoints = !routingEndpoints && mappedOverride ? [mappedOverride] : PI_ROUTING_ENDPOINTS;
  const result = resolveAWFModelRoutingSelection(reflectData, true, allowedEndpoints, PI_ROUTING_POLICY.allowEndpointOverride);
  if (result.error || !result.selection) {
    recordAWFModelRoutingOutcome({
      status: reflectData?.routing?.status === "failed" ? "failed" : "rejected",
      failure_code: reflectData?.routing?.failure_code || getAWFModelRoutingFailureCode(result.error),
      detail: result.error,
    });
    return { selection: null, error: result.error || "AWF model routing selection is missing" };
  }
  if (routingEndpoints) {
    const { endpoint } = result.selection;
    const error =
      overrideApi !== undefined && endpoint !== mappedOverride
        ? `AWF /reflect selected endpoint ${endpoint}, which conflicts with engine.config.model.api "${overrideApi}"`
        : !routingEndpoints.includes(endpoint)
          ? `AWF /reflect selected endpoint ${endpoint}, which is not configured in apiProxy.routing.endpoints`
          : null;
    if (error) {
      recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_endpoint", detail: error });
      return { selection: null, error };
    }
  }
  const mappedEffort = mapAWFRoutingEffort("pi", result.selection.effort);
  if (mappedEffort.error) {
    recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_effort", detail: mappedEffort.error });
    return { selection: null, error: mappedEffort.error };
  }
  return {
    selection: { ...result.selection, mapped_effort: mappedEffort.effort },
    error: null,
  };
}

/**
 * @param {{ reflectData: any, modelId: string, api: string }} options
 * @returns {{ endpoint: string|null, error: string|null }}
 */
function resolvePiRoutingEndpoint({ reflectData, modelId, api }) {
  const endpoint = PI_API_ROUTING_ENDPOINTS[api] || null;
  const routingModelAmbiguity = getAWFRoutingModelAmbiguityError(reflectData, modelId);
  if (routingModelAmbiguity) return { endpoint, error: routingModelAmbiguity };
  const routingModel = getAWFRoutingModel(reflectData, modelId);
  const supportedEndpoints = routingModel?.supported_endpoints;
  if (routingModel?.candidate_metadata_complete !== true || !Array.isArray(supportedEndpoints) || !supportedEndpoints.every(value => typeof value === "string")) {
    return { endpoint, error: `AWF /reflect cannot verify endpoints for Pi model ${modelId}; candidate metadata is incomplete` };
  }
  if (!endpoint || !supportedEndpoints.includes(endpoint)) {
    return {
      endpoint,
      error: `Pi model "${modelId}" API "${api}" maps to endpoint ${endpoint || "(unsupported)"}, which is not advertised in supported_endpoints [${supportedEndpoints.join(", ")}]`,
    };
  }
  return { endpoint, error: null };
}

/**
 * Resolve the endpoint for a Pi routing selection and record the final outcome.
 * @param {{ reflectData: any, modelId: string, api: string, selection: any }} options
 * @returns {{ endpoint: string|null, error: string|null }}
 */
function resolveAndRecordPiModelRoutingEndpoint({ reflectData, modelId, api, selection }) {
  const result = resolvePiRoutingEndpoint({ reflectData, modelId, api });
  if (result.error) {
    recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_endpoint", detail: result.error });
    return result;
  }
  recordAWFModelRoutingOutcome({
    status: "selected",
    wire_model: selection.wire_model,
    endpoint: result.endpoint,
    selected_endpoint: selection.selected_endpoint,
    effort: selection.effort,
    applied_effort: selection.mapped_effort,
  });
  return result;
}

/** @param {{ loadSDK?: typeof loadPiSDK, loadModelsJson?: typeof loadModelsJson, fetchReflect?: typeof fetchAWFReflect, fetchSelectModel?: typeof fetch, piSupportsMax?: boolean, logger?: (message: string) => void }} [options] */
async function main(options = {}) {
  const outputLogger = options.logger || DEFAULT_LOGGER;
  const logger = message => outputLogger(escapeControlCharacters(message));
  const configuredModel = process.env.GH_AW_PI_MODEL || "";
  const modelSlash = configuredModel.indexOf("/");
  let modelId = process.env.GH_AW_PI_MODEL_ID || (modelSlash >= 0 ? configuredModel.slice(modelSlash + 1) : configuredModel);
  const routingRequired = process.env.GH_AW_MODEL_ROUTING === "1";
  const apiKeyEnvVar = process.env.GH_AW_PI_GATEWAY_SECRET_ENV || "";
  const contextWindow = process.env.GH_AW_PI_CONTEXT_WINDOW || "";
  const fallbackPort = Number.parseInt(process.env.GH_AW_PI_GATEWAY_FALLBACK_PORT || "", 10);
  const provider = routingRequired ? "github" : process.env.GH_AW_LLM_PROVIDER || "github";
  const agentDir = process.env.PI_CODING_AGENT_DIR || DEFAULT_PI_CODING_AGENT_DIR;
  const outputPath = process.env.GH_AW_PI_MODELS_JSON_PATH || path.join(agentDir, "models.json");
  const modelFile = process.env.GH_AW_PI_MODEL_FILE || "/tmp/gh-aw/pi-model";

  const catalogDisabled = isModelCatalogDisabled(process.env);
  const initialAliasMap = !routingRequired && !catalogDisabled ? loadModelAliasMap({ envVar: "GH_AW_PI_MODEL_ALIASES" }) : null;
  const hasDefaultAlias = !routingRequired && !modelId && hasAuthoredDefaultAlias(initialAliasMap);

  if ((!modelId && !routingRequired && !hasDefaultAlias) || !apiKeyEnvVar || !Number.isFinite(fallbackPort)) {
    logger("fatal: missing required env vars (GH_AW_PI_MODEL or GH_AW_PI_MODEL_ID, GH_AW_PI_GATEWAY_SECRET_ENV, GH_AW_PI_GATEWAY_FALLBACK_PORT)");
    process.exitCode = 1;
    return;
  }

  /** @type {any} */
  let reflectData = null;
  if (process.env.AWF_REFLECT_ENABLED === "1" || routingRequired) {
    try {
      const result = await (options.fetchReflect || fetchAWFReflect)({ logger });
      if (result && result.ok && result.reflectData) {
        reflectData = result.reflectData;
      }
    } catch (error) {
      logger(`warning: /reflect fetch failed: ${getErrorMessage(error)}`);
    }
  }

  if (process.env.GH_AW_PI_AZURE_OIDC_AUTH === "azure" && (process.env.AWF_REFLECT_ENABLED !== "1" || provider !== "openai" || !hasAzureOIDCProviderEndpoint(reflectData, provider))) {
    throw new Error("Pi Azure OIDC requires a fresh AWF /reflect response with a configured OpenAI endpoint using github-oidc/azure; refusing to start");
  }

  const piConfig = parsePiConfig();
  const overrides = piConfig.model || {};
  // The compiler only emits endpoint constraints for AWF releases and proxy images that honor them.
  const configuredEndpoints = routingRequired ? loadPiAwfConfig(process.env, logger)?.apiProxy?.routing?.endpoints : undefined;
  const routingEndpoints = Array.isArray(configuredEndpoints) && configuredEndpoints.length > 0 ? configuredEndpoints : null;
  /** @type {any} */
  let routingSelection = null;
  if (routingRequired) {
    const result = resolvePiModelRouting(reflectData, overrides.api, routingEndpoints);
    if (result.error || !result.selection) throw new Error(`${result.error || "AWF model routing selection is missing"}; refusing to start Pi`);
    routingSelection = result.selection;
    modelId = routingSelection.wire_model;
  }

  const refetchReflectData = async () => {
    if (process.env.AWF_REFLECT_ENABLED !== "1" && !routingRequired) return null;
    try {
      const result = await (options.fetchReflect || fetchAWFReflect)({ logger });
      return result && result.ok && result.reflectData ? result.reflectData : null;
    } catch (error) {
      logger(`warning: /reflect refetch failed: ${getErrorMessage(error)}`);
      return null;
    }
  };
  const cliModelOverride = !routingRequired ? extractPiCLIModelOverride(process.env) : null;
  const configuredModelForResolution = routingRequired ? modelId : cliModelOverride?.model || configuredModel || modelId;
  /** @type {{ wire_model: string, mapped_effort: string | null, endpoint: string, effort: string | null } | null} */
  let tierSelection = null;
  let piSupportsMax = options.piSupportsMax;
  let preAW2aLock = false;
  if (!routingRequired) {
    const aliasMap = catalogDisabled ? null : loadModelAliasMap({ reflectData, envVar: "GH_AW_PI_MODEL_ALIASES" });
    if (!configuredModelForResolution && aliasMap && hasAuthoredDefaultAlias(aliasMap)) {
      const defaultAliasMap = { ...aliasMap, __gh_aw_default__: aliasMap[""] };
      // Resolve the full authored models[""] fallback list against the live catalog without invoking /select-model.
      const resolveDefault = (/** @type {any} */ data) => {
        const catalog = buildProviderCatalog({ reflectData: data, provider });
        if (catalog.length === 0) return { resolved: null, reason: "catalog_unavailable" };
        const selectableData = filterAutomaticallySelectable(data);
        const wildcardCatalog = selectableData !== data ? buildProviderCatalog({ reflectData: selectableData, provider }) : catalog;
        const resolved = resolveModelAlias("__gh_aw_default__", defaultAliasMap, catalog, { logger, wildcardCatalog });
        return { resolved, reason: resolved ? null : "model_unavailable" };
      };
      let attempt = resolveDefault(reflectData);
      if (!attempt.resolved) {
        const refreshed = await refetchReflectData();
        if (refreshed) {
          const retry = resolveDefault(refreshed);
          if (retry.resolved || attempt.reason !== "model_unavailable") {
            reflectData = refreshed;
            attempt = retry;
          }
        }
      }
      if (!attempt.resolved) {
        const defaultEntries = aliasMap[""];
        const singlePin = defaultEntries.length === 1 ? String(defaultEntries[0] || "").trim() : "";
        const singleParts = singlePin ? splitModelIdentifier(singlePin) : null;
        const singleSlash = singleParts ? singleParts.base.indexOf("/") : -1;
        const singlePrefix = singleParts && singleSlash > 0 ? singleParts.base.slice(0, singleSlash) : "";
        const singleKey = singleParts ? (singleSlash >= 0 ? singleParts.base.slice(singleSlash + 1) : singleParts.base) : "";
        const providerMatches = !singlePrefix || canonicalModelProvider(singlePrefix) === canonicalModelProvider(provider);
        const isConcretePin = Boolean(singleKey && providerMatches && !singleKey.includes("*") && !Object.prototype.hasOwnProperty.call(aliasMap, singleKey));
        if (attempt.reason === "model_unavailable" && isConcretePin && singleParts) {
          // Hand an unlisted single concrete default pin to the main-model recovery validator below.
          modelId = singleKey + (singleParts.params.toString() ? `?${singleParts.params.toString()}` : "");
        } else {
          const cause = attempt.reason === "model_unavailable" ? "model_unavailable" : "catalog_unavailable";
          recordModelResolution({ engine: "pi", role: "main", configured_model: "", resolved_model: null, provider: canonicalModelProvider(provider) || null, status: "failed", cause });
          throw new ModelAliasResolutionError("", cause, { provider });
        }
      } else {
        const parts = splitModelIdentifier(attempt.resolved);
        const slash = parts.base.indexOf("/");
        modelId = (slash >= 0 ? parts.base.slice(slash + 1) : parts.base) + (parts.params.toString() ? `?${parts.params.toString()}` : "");
        recordModelResolution({ engine: "pi", role: "main", configured_model: "", resolved_model: modelId, provider: canonicalModelProvider(provider) || null, status: "resolved", cause: null });
      }
    } else {
      const autoMatch = catalogDisabled ? null : parseAutomaticModelSelector(configuredModelForResolution, { aliasMap, engineProvider: provider });
      // Pre-AW-2a locks (such as smoke-pi.lock.yml) run pi_runtime.cjs before pi_models_json.cjs
      // and launch `pi --model aw-gateway/auto`. Check mcp.json (written specifically by
      // pi_runtime.cjs, not by engine.extensions which may create settings.json beforehand).
      preAW2aLock = Boolean(autoMatch) && fs.existsSync(path.join(agentDir, "mcp.json")) && !fs.existsSync(modelFile);
      let usedUnsupportedOpenAIFallback = false;
      if (!preAW2aLock && autoMatch && canUseAWFMainModelSelector(reflectData, process.env)) {
        const standaloneCliThinking = extractPiCLIThinkingOverride(process.env);
        const settingsThinking = typeof piConfig.settings?.defaultThinkingLevel === "string" ? piConfig.settings.defaultThinkingLevel.trim() : "";
        const effortOverride = standaloneCliThinking || cliModelOverride?.thinking || settingsThinking || autoMatch.effortOverride || null;
        piSupportsMax ??= piSupportsMaxThinkingLevel();
        const effectiveSelectorProvider = autoMatch.providerPrefix || provider;
        const selected = await selectModelFromAWF({
          engine: "pi",
          provider: effectiveSelectorProvider,
          piModelApi: overrides.api,
          piSupportsMax,
          effortOverride,
          configuredModel: configuredModelForResolution,
          reflectData,
          logger,
          fetchImpl: options.fetchSelectModel,
        });
        if (selected.status === "selected") {
          modelId = selected.selection.wire_model;
          tierSelection = {
            wire_model: modelId,
            mapped_effort: !standaloneCliThinking && (!settingsThinking || Boolean(cliModelOverride?.thinking)) ? selected.mappedEffort : null,
            endpoint: selected.selection.endpoint,
            effort: selected.selection.effort,
          };
        } else if (selected.status === "unsupported_provider" && canonicalModelProvider(effectiveSelectorProvider) === "openai") {
          // Restore legacy concrete OpenAI default when AWF rejects a custom OpenAI-compatible target.
          modelId = "gpt-5.4";
          usedUnsupportedOpenAIFallback = true;
          logger("model selector: OpenAI target is unsupported by /select-model; falling back to legacy default gpt-5.4");
        }
      }
      if (!tierSelection && !usedUnsupportedOpenAIFallback) {
        // Compatibility branch (concrete pins, shadowed aliases, engine.model-catalog: false,
        // older AWF without /select-model, pre-AW-2a locks, or unsupported_provider).
        const resolution = await resolveEngineModel({
          engine: "pi",
          role: "main",
          configuredModel: configuredModelForResolution,
          provider,
          aliasMap,
          reflectData,
          refetchReflectData,
          preserveAuto: true,
          normalize: result => result.modelId,
          logger,
        });
        if (resolution.reflectData) reflectData = resolution.reflectData;
        modelId = resolution.engineModel;
      }
    }
  }

  const nativeProvider = routingRequired ? nativePiProvider("github") : nativePiProvider(process.env.GH_AW_PI_NATIVE_PROVIDER || provider);
  const modelsJson = (options.loadModelsJson || loadModelsJson)();
  let catalogModel;
  const hasFullExplicitMetadata = ["reasoning", "input", "contextWindow", "maxTokens"].every(key => Object.hasOwn(overrides, key));
  if (hasFullExplicitMetadata) {
    logger(`using explicit model metadata for ${nativeProvider}/${modelId}`);
  } else {
    const sdk = await (options.loadSDK || loadPiSDK)();
    const runtime = await sdk.ModelRuntime.create({ modelsPath: null });
    catalogModel = runtime.getModel(nativeProvider, modelId.split("?")[0]);
  }
  const catalogProvider = ["github", "copilot", "github-copilot"].includes(provider) ? "github-copilot" : provider;
  const catalogEntry = getCatalogModelEntry(modelsJson, modelId, catalogProvider);
  const hasApiMetadata = Boolean(overrides.api || catalogModel?.api || catalogEntry?.wire_api || catalogEntry?.wireApi);

  try {
    if (!tierSelection) {
      validatePiModelAvailability({
        provider,
        modelId,
        configuredModel: configuredModelForResolution,
        reflectData,
        allowRecoveryHandoff: true,
        hasApiMetadata,
        logger,
      });
    }
  } catch (error) {
    if (error instanceof ModelAliasResolutionError && !routingRequired) {
      recordModelResolution({ engine: "pi", role: "main", configured_model: configuredModelForResolution, resolved_model: null, provider: error.provider || null, status: "failed", cause: error.reason });
    }
    throw error;
  }
  if (!routingRequired && !preAW2aLock) {
    fs.mkdirSync(path.dirname(modelFile), { recursive: true, mode: 0o700 });
    const standaloneCliThinking = extractPiCLIThinkingOverride(process.env);
    const launchSuffix = !standaloneCliThinking && cliModelOverride?.thinking ? `:${tierSelection?.mapped_effort || cliModelOverride.thinking}` : "";
    fs.writeFileSync(modelFile, `${modelId}${launchSuffix}`, { encoding: "utf8", mode: 0o600 });
  }
  const { baseUrl, source } = resolveGatewayBaseUrl({ provider, fallbackPort, reflectData, logger });
  logger(`resolved gateway baseUrl=${baseUrl} (source=${source}, provider=${provider}, fallbackPort=${fallbackPort})`);

  let api;
  if (routingSelection && routingEndpoints) {
    api = PI_ROUTING_ENDPOINT_APIS[routingSelection.endpoint];
  } else if (tierSelection && PI_ROUTING_ENDPOINT_APIS[tierSelection.endpoint]) {
    api = PI_ROUTING_ENDPOINT_APIS[tierSelection.endpoint];
  } else {
    api = resolvePiApiForModel({
      provider,
      modelId,
      model: catalogModel,
      modelsJson,
      wireApi: routingRequired ? getAWFRoutingModel(reflectData, modelId)?.wire_api : undefined,
      overrideApi: overrides.api,
      logger,
    });
  }
  if (routingRequired) {
    const result = resolveAndRecordPiModelRoutingEndpoint({ reflectData, modelId, api, selection: routingSelection });
    if (result.error) throw new Error(`${result.error}; refusing to start Pi`);
    const endpointOverride = routingSelection.selected_endpoint && routingSelection.selected_endpoint !== result.endpoint ? ` selected_endpoint=${routingSelection.selected_endpoint}` : "";
    logger(`inference routing: mode=awf-routed model=${modelId} effort=${routingSelection.effort || "(unset)"} endpoint=${result.endpoint}${endpointOverride}`);
  }
  logger(`resolved gateway api=${api} (provider=${provider}, model=${modelId})`);
  const metadata = {};
  if (catalogModel) {
    for (const key of ["name", "reasoning", "thinkingLevelMap", "input", "inputLimits", "cost", "promptCache", "contextWindow", "maxTokens", "samplingParams", "compat"]) {
      if (catalogModel[key] !== undefined) metadata[key] = catalogModel[key];
    }
  } else if (nativeProvider === "github-copilot" && modelId.split("?")[0].toLowerCase() === "auto") {
    logger("Copilot auto uses gateway-selected model metadata");
  } else {
    logger(`warning: Pi has no catalog metadata for ${nativeProvider}/${modelId}; configure engine.config.model for a custom model`);
  }
  for (const key of Object.keys(overrides)) {
    if (!["api", "name", "reasoning", "thinkingLevelMap", "input", "inputLimits", "cost", "promptCache", "contextWindow", "maxTokens", "samplingParams", "compat"].includes(key)) {
      throw new Error(`Unsupported Pi model metadata field: ${key}`);
    }
  }
  if (!routingRequired && overrides.api !== undefined) {
    if (!["openai-completions", "openai-responses", "anthropic-messages", "google-generative-ai"].includes(overrides.api)) throw new Error("Pi model API must match a supported AWF protocol");
    api = overrides.api;
  }
  Object.assign(metadata, overrides);
  if (routingEndpoints && overrides.api !== undefined) metadata.api = api;
  const reflectedReasoning = resolvePiReasoningForModel({ provider, modelId, reflectData });
  const beforeMainTier = tierSelection ? { reasoning: reflectedReasoning ?? metadata.reasoning, thinkingLevelMap: metadata.thinkingLevelMap } : null;
  if (tierSelection) {
    applyPiSelectedReasoning(metadata, tierSelection.effort, overrides.thinkingLevelMap);
    logger(`resolved reasoning=${metadata.reasoning} from AWF /select-model (provider=${provider}, model=${modelId})`);
  } else if (reflectedReasoning !== undefined) {
    metadata.reasoning = reflectedReasoning;
    logger(`resolved reasoning=${reflectedReasoning} from AWF /reflect (provider=${provider}, model=${modelId})`);
  } else {
    logger(`awf-reflect: reasoning metadata unavailable; retaining Pi model configuration (provider=${provider}, model=${modelId})`);
  }
  const models = [];
  stagePiArtifacts(agentDir);
  if (fs.existsSync(path.join(agentDir, "agents"))) {
    const sdk = await (options.loadSDK || loadPiSDK)();
    const runtime = await sdk.ModelRuntime.create({ modelsPath: null });
    const settings = { ...readPiSettings(agentDir), ...piConfig.settings };
    applyPiThinkingSelection(settings, piConfig.settings, routingSelection, tierSelection);
    const inheritedThinking = (/** @type {string} */ id) => settings.modelThinkingLevels?.[`aw-gateway/${id}`] ?? settings.defaultThinkingLevel ?? "medium";
    const childCLIThinking = extractPiCLIThinkingOverride({ GH_AW_PI_ARGS: process.env.GH_AW_PI_SUBAGENT_ARGS });
    const mainThinking = resolvePiMainThinkingLevel({
      resumedSDK: process.env.GH_AW_PI_DRIVER === "pi_agent_core_driver.cjs" && Boolean(openPiDurableSession()?.id),
      routingSelection,
      tierSelection,
      configuredThinking: extractPiCLIThinkingOverride() || cliModelOverride?.thinking || settings.modelThinkingLevels?.[`aw-gateway/${modelId}`],
      defaultThinking: settings.defaultThinkingLevel,
    });
    const sharedMainMetadata = { ...metadata };
    if (routingSelection) applyPiSelectedReasoning(sharedMainMetadata, routingSelection.effort);
    /** @type {Map<string, PiGatewaySelection>} */
    const selectedModels = new Map();
    /**
     * @param {import("./pi_subagent_config.cjs").FixedPiSubagent} agent
     * @param {PiGatewaySelection} selection
     * @param {any} data
     */
    const fixedConflict = (agent, selection, data, mainMetadata = sharedMainMetadata) => {
      const sharedMain = agent.modelId === modelId;
      const model = sharedMain ? mainMetadata : runtime.getModel(nativeProvider, agent.modelId);
      const pinnedApi = sharedMain ? api : resolvePiApiForModel({ provider, modelId: agent.modelId, model, modelsJson, logger });
      if (pinnedApi !== selection.api) {
        return `Pi sub-agent "${agent.name}" requires ${pinnedApi} for "${agent.modelId}", but its automatic sibling selected ${selection.api}; pin different child models or use compatible protocols`;
      }
      const pinnedReasoning = sharedMain ? model.reasoning : (resolvePiReasoningForModel({ provider, modelId: agent.modelId, reflectData: data }) ?? model?.reasoning);
      const thinking = agent.thinking || childCLIThinking || inheritedThinking(agent.modelId);
      if ((typeof pinnedReasoning === "boolean" && pinnedReasoning !== selection.reasoning) || hasPiThinkingMappingConflict({ ...model, reasoning: pinnedReasoning }, thinking, selection)) {
        return `Pi sub-agent "${agent.name}" cannot share "${agent.modelId}" with incompatible reasoning settings; pin a different child model`;
      }
      return null;
    };
    // Sub-agent aliases resolve against the live /reflect catalogue only (never Pi's static
    // model list); an incomplete catalogue is refetched once before failing.
    const parentModel = `${nativeProvider}/${modelId}`;
    const prepare = () => {
      selectedModels.clear();
      return preparePiSubagents({
        agentDir,
        sdk,
        provider: nativeProvider,
        reflectData,
        gateway: true,
        parentModel,
        piModelApi: overrides.api,
        piSupportsMax,
        fetchSelectModel: options.fetchSelectModel,
        refetchReflectData: async () => {
          const refreshed = await refetchReflectData();
          if (refreshed) reflectData = refreshed;
          return refreshed;
        },
        logger,
        acceptGatewaySelection(agent, fixed) {
          const sharedMain = agent.modelId === modelId;
          const previous = selectedModels.get(agent.modelId);
          const existingApi = sharedMain ? api : previous?.api;
          const selectedApi = PI_ROUTING_ENDPOINT_APIS[agent.selectedEndpoint];
          if (existingApi && existingApi !== selectedApi) {
            return `Pi sub-agent "${agent.name}" selected endpoint ${agent.selectedEndpoint} for "${agent.modelId}", but its shared aw-gateway entry uses ${existingApi}; set engine.config.model.api to a common protocol or pin a different child model`;
          }
          const reasoning = agent.selectedEffort !== null;
          const mainReasoning = sharedMain ? sharedMainMetadata.reasoning : undefined;
          if ((previous && previous.reasoning !== reasoning) || (typeof mainReasoning === "boolean" && mainReasoning !== reasoning)) {
            return `Pi sub-agent "${agent.name}" cannot share "${agent.modelId}" with incompatible reasoning settings; pin a different child model`;
          }
          const thinkingLevelMap = { ...previous?.thinkingLevelMap };
          if (agent.selectedEffort !== null) thinkingLevelMap[agent.thinking] = agent.selectedEffort;
          const selection = { api: selectedApi, reasoning, thinkingLevelMap };
          if (sharedMain && hasPiThinkingMappingConflict(sharedMainMetadata, mainThinking, selection)) {
            return `Pi main agent cannot share "${modelId}" with incompatible reasoning settings; pin a different child model`;
          }
          for (const pin of fixed) {
            if (pin.modelId !== agent.modelId) continue;
            const conflict = fixedConflict(pin, selection, reflectData);
            if (conflict) return conflict;
          }
          selectedModels.set(agent.modelId, selection);
          return null;
        },
      });
    };
    let agents;
    try {
      agents = await prepare();
    } catch (error) {
      if (!(error instanceof ModelAliasResolutionError) || error.reason !== "catalog_unavailable" || error.rejectedSelection) throw error;
      logger(`model alias resolution: retrying awf-reflect model-catalog fetch once before failing for '${error.configuredModel}'`);
      const refreshed = await refetchReflectData();
      if (!refreshed) throw error;
      reflectData = refreshed;
      agents = await prepare();
    }
    const mainSelection = selectedModels.get(modelId);
    if (mainSelection) {
      metadata.reasoning = sharedMainMetadata.reasoning ?? mainSelection.reasoning;
      metadata.thinkingLevelMap = { ...sharedMainMetadata.thinkingLevelMap, ...mainSelection.thinkingLevelMap };
    } else if (beforeMainTier) {
      // The main tier can change a declared pin's shared entry even without an automatic child.
      const selection = { api, reasoning: metadata.reasoning, thinkingLevelMap: metadata.thinkingLevelMap ?? {} };
      for (const agent of agents) {
        if (agent.selectedEndpoint !== undefined || agent.modelId !== modelId || !agent.declaredModel) continue;
        const conflict = fixedConflict(agent, selection, reflectData, beforeMainTier);
        if (conflict) throw new Error(conflict);
      }
    }
    // Deduplicate emitted gateway metadata separately from availability checks so a sub-agent
    // pinning the same unlisted model as a main-agent recovery handoff still fails closed.
    const validatedSubagents = new Set();
    const emittedModels = new Set([modelId]);
    for (const agent of agents) {
      if (!agent.selectedEndpoint && !validatedSubagents.has(agent.modelId)) {
        validatedSubagents.add(agent.modelId);
        try {
          validatePiModelAvailability({ provider, modelId: agent.modelId, configuredModel: agent.requested, reflectData, logger });
        } catch (error) {
          if (error instanceof ModelAliasResolutionError) {
            // Replace the earlier "exact"/"resolved" record for every role sharing the unavailable model.
            for (const failed of agents) {
              if (failed.modelId !== agent.modelId || failed.selectedEndpoint) continue;
              recordModelResolution({ engine: "pi", role: failed.name, configured_model: failed.requested, resolved_model: null, provider: error.provider || null, status: "failed", cause: error.reason });
            }
          }
          throw error;
        }
      }
      if (emittedModels.has(agent.modelId)) continue;
      emittedModels.add(agent.modelId);
      const catalogModel = runtime.getModel(nativeProvider, agent.modelId);
      const selection = selectedModels.get(agent.modelId);
      const childApi = selection ? selection.api : resolvePiApiForModel({ provider, modelId: agent.modelId, model: catalogModel, modelsJson, logger });
      const childMetadata = {};
      if (catalogModel) {
        for (const key of ["name", "reasoning", "thinkingLevelMap", "input", "inputLimits", "cost", "promptCache", "contextWindow", "maxTokens", "samplingParams", "compat"]) {
          if (catalogModel[key] !== undefined) childMetadata[key] = catalogModel[key];
        }
      }
      const childReasoning = resolvePiReasoningForModel({ provider, modelId: agent.modelId, reflectData });
      if (childReasoning !== undefined) childMetadata.reasoning = childReasoning;
      if (selection) {
        childMetadata.reasoning = selection.reasoning;
        childMetadata.thinkingLevelMap = { ...childMetadata.thinkingLevelMap, ...selection.thinkingLevelMap };
      }
      const payload = JSON.parse(buildModelsJSON({ baseUrl, apiKeyEnvVar, modelId: agent.modelId, api: childApi, provider, metadata: childMetadata, logger }));
      models.push({ ...payload.providers["aw-gateway"].models[0], api: childApi });
    }
  }
  const modelsJSON = buildModelsJSON({ baseUrl, apiKeyEnvVar, modelId, api, provider, nativeProvider, contextWindow, metadata, models, logger });
  fs.mkdirSync(path.dirname(outputPath), { recursive: true });
  fs.writeFileSync(outputPath, modelsJSON, { encoding: "utf8", mode: 0o600 });
  const selectionPath = path.join(agentDir, "model-routing-selection.json");
  if (routingSelection) {
    fs.writeFileSync(selectionPath, JSON.stringify(routingSelection), { encoding: "utf8", mode: 0o600 });
    const routingModelFile = process.env.GH_AW_PI_MODEL_ROUTING_MODEL_FILE || "/tmp/gh-aw/pi-routing-model";
    fs.mkdirSync(path.dirname(routingModelFile), { recursive: true, mode: 0o700 });
    fs.writeFileSync(routingModelFile, modelId, { encoding: "utf8", mode: 0o600 });
  } else if (tierSelection) {
    fs.mkdirSync(agentDir, { recursive: true });
    fs.writeFileSync(selectionPath, JSON.stringify({ wire_model: tierSelection.wire_model, mapped_effort: tierSelection.mapped_effort }), { encoding: "utf8", mode: 0o600 });
  } else {
    // Clear any stale tier-selection effort from a prior run in a reused PI_CODING_AGENT_DIR.
    fs.rmSync(selectionPath, { force: true });
  }
  logger(`wrote ${outputPath}`);
}

if (require.main === module) {
  main().catch(error => {
    process.stderr.write(`[gh-aw/pi-models-json] fatal: ${escapeControlCharacters(getErrorMessage(error))}\n`);
    process.exitCode = 1;
  });
}

module.exports = {
  main,
  resolveGatewayBaseUrl,
  buildModelsJSON,
  resolvePiApiForProvider,
  resolvePiApiForModel,
  resolvePiModelRouting,
  resolvePiRoutingEndpoint,
  resolveAndRecordPiModelRoutingEndpoint,
  resolvePiReasoningForModel,
  validatePiModelAvailability,
  DEFAULT_PI_CODING_AGENT_DIR,
};
