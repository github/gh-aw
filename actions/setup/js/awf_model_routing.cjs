// @ts-check

"use strict";

const { AWF_API_PROXY_REFLECT_URL, REFLECT_PROVIDER_ALIASES, canonicalProviderName, normalizeReflectProviderName, reflectProviderAliases } = require("./awf_reflect.cjs");
const { isValidAWFWireModel } = require("./awf_wire_model.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { globMatch, hasAuthoredDefaultAlias, isModelCatalogDisabled, loadBuiltinModelAliases, loadModelAliasMap, ModelAliasResolutionError, recordModelResolution, splitModelIdentifier } = require("./resolve_model_alias.cjs");
const fs = require("fs");
const path = require("path");

/** The `model.resolution` role of the engine's main model; no sub-agent may use it. */
const RESERVED_SUBAGENT_NAME = "main";

/**
 * @typedef {{
 *   endpoints: string[],
 *   allow_endpoint_override?: boolean,
 *   candidate_models?: string[],
 *   supported_efforts: string[] | null,
 *   effort_min_versions?: Record<string, string>,
 *   effort_map?: Record<string, string>,
 *   selector_providers?: string[],
 * }} RawModelRoutingEngineEntry
 *
 * @typedef {{
 *   version: string,
 *   description: string,
 *   reasoning_efforts: string[],
 *   endpoints: string[],
 *   engines: Record<string, RawModelRoutingEngineEntry>,
 * }} ModelRoutingEnginesTable
 *
 * @typedef {{
 *   endpoints: readonly string[],
 *   allowEndpointOverride: boolean,
 *   candidateModels: readonly string[] | null,
 *   supportedEfforts: readonly string[] | null,
 *   effortMinVersions: Readonly<Record<string, string>>,
 *   effortMap: Readonly<Record<string, string>>,
 *   selectorProviders: readonly string[],
 * }} AWFModelRoutingPolicy
 */

/** @type {ModelRoutingEnginesTable} */
const MODEL_ROUTING_ENGINES_TABLE = /** @type {any} */ require("./model_routing_engines.json");

const ROUTING_REASONING_EFFORTS = Object.freeze([...MODEL_ROUTING_ENGINES_TABLE.reasoning_efforts]);
const ROUTING_ENDPOINTS = Object.freeze([...MODEL_ROUTING_ENGINES_TABLE.endpoints]);
const PI_ROUTING_ENDPOINT_APIS = Object.freeze({
  "/v1/messages": "anthropic-messages",
  "/responses": "openai-responses",
  "/chat/completions": "openai-completions",
});
const PI_API_ROUTING_ENDPOINTS = Object.freeze(Object.fromEntries(Object.entries(PI_ROUTING_ENDPOINT_APIS).map(([endpoint, api]) => [api, endpoint])));
const AWF_MODEL_SELECTOR_TIMEOUT_MS = 15000;

/** @type {Readonly<Record<string, AWFModelRoutingPolicy>>} */
const MODEL_ROUTING_ENGINES = Object.freeze(
  Object.fromEntries(
    Object.entries(MODEL_ROUTING_ENGINES_TABLE.engines).map(([engine, entry]) => {
      const efforts = entry.supported_efforts;
      if (efforts !== null && (!Array.isArray(efforts) || !efforts.every(isRoutingReasoningEffort))) {
        throw new Error(`Invalid supported_efforts for the ${engine} engine: expected null or an array of supported reasoning efforts`);
      }
      return [
        engine.toLowerCase(),
        Object.freeze({
          endpoints: Object.freeze([...entry.endpoints]),
          allowEndpointOverride: Boolean(entry.allow_endpoint_override),
          candidateModels: Array.isArray(entry.candidate_models) && entry.candidate_models.length > 0 ? Object.freeze([...entry.candidate_models]) : null,
          supportedEfforts: efforts === null ? null : Object.freeze([...efforts]),
          effortMinVersions: Object.freeze({ ...(entry.effort_min_versions || {}) }),
          effortMap: Object.freeze({ ...(entry.effort_map || {}) }),
          selectorProviders: Array.isArray(entry.selector_providers) && entry.selector_providers.length > 0 ? Object.freeze(entry.selector_providers.map(provider => canonicalProviderName(provider)).filter(Boolean)) : Object.freeze([]),
        }),
      ];
    })
  )
);

/** @type {AWFModelRoutingPolicy} */
const EMPTY_MODEL_ROUTING_POLICY = Object.freeze({
  endpoints: Object.freeze([]),
  allowEndpointOverride: false,
  candidateModels: null,
  supportedEfforts: Object.freeze([]),
  effortMinVersions: Object.freeze({}),
  effortMap: Object.freeze({}),
  selectorProviders: Object.freeze([]),
});

const MAPPED_ROUTING_EFFORT_SET = new Set(Object.values(MODEL_ROUTING_ENGINES).flatMap(policy => Object.values(policy.effortMap)));
// Engines that can route on their own provider's API (AWF apiProxy.routing.provider).
// AWF native routing never crosses providers; Copilot and pi route only on GitHub Copilot.
const AWF_NATIVE_ROUTING_PROVIDERS = Object.freeze({ claude: "anthropic", codex: "openai" });
// AWF reports native model endpoints as protocol names ("messages", "responses",
// "chat_completions") or as paths; map both to the routing endpoint paths.
const ROUTING_PROTOCOL_ENDPOINTS = Object.freeze({
  messages: "/v1/messages",
  responses: "/responses",
  chat_completions: "/chat/completions",
  "chat-completions": "/chat/completions",
});

/**
 * Resolve the routing provider ("github", "anthropic" or "openai") for an engine and
 * its resolved LLM provider (GH_AW_LLM_PROVIDER). Returns "" when the engine cannot
 * route on that provider.
 * @param {string} engine
 * @param {string|undefined} llmProvider
 * @returns {string}
 */
function resolveAWFRoutingProvider(engine, llmProvider) {
  const engineName = String(engine || "").toLowerCase();
  const nativeProvider = AWF_NATIVE_ROUTING_PROVIDERS[engineName] || "";
  const provider = canonicalProviderName(llmProvider, nativeProvider || "copilot");
  if (provider === "copilot") return "github";
  return nativeProvider && provider === nativeProvider ? nativeProvider : "";
}

/**
 * Map a model's advertised endpoints (protocol names or paths) to routing endpoint paths.
 * @param {unknown[]} supportedEndpoints
 * @returns {string[]}
 */
function routingEndpointPaths(supportedEndpoints) {
  const paths = [];
  for (const value of supportedEndpoints) {
    if (typeof value !== "string") continue;
    const endpoint = value.trim().toLowerCase();
    const mapped = ROUTING_PROTOCOL_ENDPOINTS[endpoint] || (/\/messages$/.test(endpoint) ? "/v1/messages" : /\/responses$/.test(endpoint) ? "/responses" : /\/chat\/completions$/.test(endpoint) ? "/chat/completions" : "");
    if (mapped && !paths.includes(mapped)) paths.push(mapped);
  }
  return paths;
}

/**
 * @param {string} engine
 * @returns {AWFModelRoutingPolicy}
 */
function getAWFModelRoutingPolicy(engine) {
  const key = String(engine || "").toLowerCase();
  return Object.prototype.hasOwnProperty.call(MODEL_ROUTING_ENGINES, key) ? MODEL_ROUTING_ENGINES[key] : EMPTY_MODEL_ROUTING_POLICY;
}

/**
 * @param {unknown} effort
 * @returns {boolean}
 */
function isRoutingReasoningEffort(effort) {
  return typeof effort === "string" && ROUTING_REASONING_EFFORTS.includes(effort);
}

/**
 * @param {string} engine
 * @param {string|null} effort
 * @returns {{effort: string|null, error: string|null}}
 */
function mapAWFRoutingEffort(engine, effort) {
  if (effort === null) return { effort: null, error: null };
  const policy = getAWFModelRoutingPolicy(engine);
  if (!isRoutingReasoningEffort(effort) || !Array.isArray(policy.supportedEfforts) || !policy.supportedEfforts.includes(effort)) {
    return { effort: null, error: `AWF model routing effort "${effort}" is not supported by the ${engine} engine` };
  }
  return { effort: policy.effortMap[effort] ?? effort, error: null };
}

/**
 * @param {string|null|undefined} error
 * @returns {string}
 */
function getAWFModelRoutingFailureCode(error) {
  return /none compatible|not supported by this engine|does not advertise endpoint|not configured in apiProxy\.routing\.endpoints/.test(error || "") ? "unsupported_endpoint" : "invalid_selection";
}

/** @typedef {{engine: string, logger: (message: string) => void, legacyBehavior: string}} AWFRoutingConfigDiagnostics */

/**
 * Load the runtime copy of the AWF config. Routed launches fail closed on
 * unreadable configs, but old locks may not have a runtime copy.
 * @param {NodeJS.ProcessEnv} env
 * @param {AWFRoutingConfigDiagnostics} [routing]
 * @returns {any}
 */
function loadAWFRuntimeConfig(env, routing) {
  const configPath = env.GH_AW_AWF_CONFIG_PATH || path.join(env.GH_AW_TMP_DIR || "/tmp/gh-aw", "awf-config.json");
  try {
    return JSON.parse(fs.readFileSync(configPath, "utf8"));
  } catch (error) {
    if (!routing) return null;
    if (error instanceof Error && "code" in error && error.code === "ENOENT") {
      routing.logger(`warning: AWF config not found at ${configPath}; ${routing.legacyBehavior}`);
      return null;
    }
    throw new Error(`Cannot read AWF config for ${routing.engine} model routing at ${configPath}`, { cause: error });
  }
}

/**
 * The compiler only emits endpoint constraints for AWF releases and proxy images that honor them.
 * @param {NodeJS.ProcessEnv} env
 * @param {AWFRoutingConfigDiagnostics} routing
 * @returns {unknown[]|null}
 */
function loadAWFRoutingEndpoints(env, routing) {
  const endpoints = loadAWFRuntimeConfig(env, routing)?.apiProxy?.routing?.endpoints;
  return Array.isArray(endpoints) && endpoints.length > 0 ? endpoints : null;
}

/**
 * Resolve routed launches whose wire API is fixed by the engine.
 * @param {{engine: "Claude"|"Codex", reflectData: any, env: NodeJS.ProcessEnv, logger: (message: string) => void}} options
 */
function resolveFixedEndpointAWFModelRouting({ engine, reflectData, env, logger }) {
  const provider = resolveAWFRoutingProvider(engine, env.GH_AW_LLM_PROVIDER);
  if (!provider) return { selection: null, error: `AWF model routing is not supported for ${engine} on provider ${env.GH_AW_LLM_PROVIDER}` };

  if (reflectData?.routing?.status !== "selected") return resolveAWFModelRoutingSelection(reflectData, true);

  const policy = getAWFModelRoutingPolicy(engine);
  let configuredEndpoints;
  try {
    configuredEndpoints = loadAWFRoutingEndpoints(env, { engine, logger, legacyBehavior: "using legacy endpoint reconciliation" });
  } catch (error) {
    return { selection: null, error: getErrorMessage(error) };
  }
  const result = resolveAWFModelRoutingSelection(reflectData, true, policy.endpoints, !configuredEndpoints && policy.allowEndpointOverride, provider);
  const endpoint = result.selection?.endpoint;
  if (configuredEndpoints && endpoint && !configuredEndpoints.includes(endpoint)) {
    return { selection: null, error: `AWF /reflect selected endpoint ${endpoint}, which is not configured in apiProxy.routing.endpoints` };
  }
  return result;
}

/**
 * Resolve the task-level AWF model selection when routing is enabled.
 * expectedProvider is the engine's routing provider: "github" (GitHub Copilot, the
 * default) or a native provider ("anthropic" for Claude, "openai" for Codex). A native
 * selection must come from that provider and be backed by its configured /reflect
 * endpoint; it never falls back to another provider that lists the same model.
 * @param {any} reflectData
 * @param {boolean} routingRequired
 * @param {readonly string[]|null} [allowedEndpoints]
 * @param {boolean} [allowEndpointOverride]
 * @param {string} [expectedProvider]
 * @returns {{selection: {provider: string, model: string, wire_model: string, effort: string|null, endpoint: string, selected_endpoint: string}|null, error: string|null}}
 */
function resolveAWFModelRoutingSelection(reflectData, routingRequired = false, allowedEndpoints = null, allowEndpointOverride = false, expectedProvider = "github") {
  const routing = reflectData && typeof reflectData === "object" ? reflectData.routing : null;
  if (routing == null) {
    return routingRequired ? { selection: null, error: "AWF /reflect did not return the required model-routing selection" } : { selection: null, error: null };
  }
  if (routing.status !== "selected") {
    const failure = typeof routing.failure_code === "string" ? ` (${routing.failure_code})` : "";
    return { selection: null, error: `AWF model routing is ${String(routing.status || "pending")}${failure}` };
  }
  const selection = routing.selection;
  if (!selection || typeof selection !== "object") {
    return { selection: null, error: "AWF /reflect reported selected routing without a selection object" };
  }
  const provider = typeof selection.provider === "string" ? selection.provider.trim().toLowerCase() : "";
  const wireModel = typeof selection.wire_model === "string" ? selection.wire_model.trim() : "";
  const endpoint = typeof selection.endpoint === "string" ? selection.endpoint.trim() : "";
  const selectedEndpoint = typeof selection.selected_endpoint === "string" ? selection.selected_endpoint.trim() : endpoint;
  const routingProvider = canonicalProviderName(expectedProvider, "copilot");
  if (routingProvider !== "copilot") {
    return resolveNativeAWFModelRoutingSelection(reflectData, selection, routingProvider, allowedEndpoints, allowEndpointOverride);
  }
  if (canonicalProviderName(provider) !== "copilot" || !wireModel || !endpoint) {
    return { selection: null, error: "AWF /reflect returned an incomplete or unsupported Copilot routing selection" };
  }
  if (endpoint !== selectedEndpoint && allowedEndpoints) {
    if (!allowEndpointOverride) {
      return { selection: null, error: `AWF /reflect selected endpoint ${endpoint}, which is not supported by this engine` };
    }
    const routingModel = getAWFRoutingModel(reflectData, wireModel);
    const supportedEndpoints = routingModel?.supported_endpoints;
    if (routingModel?.candidate_metadata_complete !== true || !Array.isArray(supportedEndpoints) || !supportedEndpoints.every(value => typeof value === "string")) {
      return { selection: null, error: `AWF /reflect cannot verify endpoints for model ${wireModel}; candidate metadata is incomplete for engine API ${allowedEndpoints.join(", ")}` };
    }
    if (!supportedEndpoints.includes(endpoint)) {
      return { selection: null, error: `AWF model ${wireModel} does not advertise endpoint ${endpoint}` };
    }
  }
  if (!isModelAvailableInReflectData(wireModel, reflectData, REFLECT_PROVIDER_ALIASES.github)) {
    return { selection: null, error: `AWF /reflect selected unavailable Copilot wire model ${wireModel}` };
  }
  const routingModelAmbiguity = getAWFRoutingModelAmbiguityError(reflectData, wireModel);
  if (routingModelAmbiguity) return { selection: null, error: routingModelAmbiguity };
  let effectiveEndpoint = endpoint;
  if (allowedEndpoints && !allowedEndpoints.includes(endpoint)) {
    if (!allowEndpointOverride || !ROUTING_ENDPOINTS.includes(endpoint)) {
      return { selection: null, error: `AWF /reflect selected endpoint ${endpoint}, which is not supported by this engine` };
    }
    const routingModel = getAWFRoutingModel(reflectData, wireModel);
    const supportedEndpoints = routingModel?.supported_endpoints;
    if (routingModel?.candidate_metadata_complete !== true || !Array.isArray(supportedEndpoints) || !supportedEndpoints.every(value => typeof value === "string")) {
      return { selection: null, error: `AWF /reflect cannot verify endpoints for model ${wireModel}; candidate metadata is incomplete for engine API ${allowedEndpoints.join(", ")}` };
    }
    effectiveEndpoint = allowedEndpoints.find(candidate => supportedEndpoints.includes(candidate)) || "";
    if (!effectiveEndpoint) {
      return {
        selection: null,
        error: `AWF model ${wireModel} advertises endpoints [${supportedEndpoints.join(", ")}], none compatible with this engine API [${allowedEndpoints.join(", ")}]`,
      };
    }
  }
  const effort = typeof selection.effort === "string" && selection.effort.trim() ? selection.effort.trim().toLowerCase() : null;
  if (effort && !isRoutingReasoningEffort(effort)) {
    return { selection: null, error: `AWF /reflect returned unsupported reasoning effort ${effort}` };
  }
  return {
    selection: { provider, model: String(selection.model || ""), wire_model: wireModel, effort, endpoint: effectiveEndpoint, selected_endpoint: endpoint },
    error: null,
  };
}

/**
 * Validate a native (Anthropic or OpenAI) AWF routing selection against the
 * provider-scoped /reflect endpoint: the selected provider must equal the engine's
 * provider, that provider must have exactly one configured endpoint listing the wire
 * model with complete routing metadata, the endpoint must be one the model advertises
 * (or an engine endpoint it advertises, when overrides are allowed), and a selected
 * effort must be one the model advertises.
 * @param {any} reflectData
 * @param {any} selection
 * @param {string} expectedProvider
 * @param {readonly string[]|null} allowedEndpoints
 * @param {boolean} allowEndpointOverride
 * @returns {{selection: {provider: string, model: string, wire_model: string, effort: string|null, endpoint: string, selected_endpoint: string}|null, error: string|null}}
 */
function resolveNativeAWFModelRoutingSelection(reflectData, selection, expectedProvider, allowedEndpoints, allowEndpointOverride) {
  const providerAliases = Object.values(AWF_NATIVE_ROUTING_PROVIDERS).some(supported => supported === expectedProvider) ? reflectProviderAliases(expectedProvider) : null;
  if (!providerAliases) {
    return { selection: null, error: `AWF model routing provider ${expectedProvider} is not supported by this engine` };
  }
  const provider = normalizeReflectProviderName(selection.provider);
  const wireModel = typeof selection.wire_model === "string" ? selection.wire_model.trim() : "";
  const endpoint = typeof selection.endpoint === "string" ? selection.endpoint.trim() : "";
  if (!wireModel || !endpoint) {
    return { selection: null, error: `AWF /reflect returned an incomplete native ${expectedProvider} routing selection` };
  }
  if (!providerAliases.has(provider)) {
    return { selection: null, error: `AWF /reflect selected provider ${provider || "(none)"}, but this engine routes on the native ${expectedProvider} provider; native routing does not cross providers` };
  }
  const endpoints = Array.isArray(reflectData?.endpoints) ? reflectData.endpoints : [];
  const providerEndpoints = endpoints.filter(candidate => candidate?.configured === true && providerAliases.has(normalizeReflectProviderName(candidate.provider)));
  if (providerEndpoints.length === 0) {
    return { selection: null, error: `AWF /reflect has no configured ${expectedProvider} endpoint for native model routing; refusing to fall back to another provider` };
  }
  if (!isModelAvailableInReflectData(wireModel, reflectData, providerAliases)) {
    return { selection: null, error: `AWF /reflect selected unavailable ${expectedProvider} wire model ${wireModel}` };
  }
  const normalizedModel = wireModel.toLowerCase();
  const routingModels = providerEndpoints.flatMap(candidate =>
    Array.isArray(candidate.routing_models) ? candidate.routing_models.filter(model => typeof model?.model_id === "string" && model.model_id.toLowerCase() === normalizedModel) : []
  );
  if (routingModels.length > 1) {
    return { selection: null, error: `AWF /reflect has ambiguous routing metadata for model ${wireModel}; ${routingModels.length} configured ${expectedProvider} entries list this model` };
  }
  const routingModel = routingModels[0];
  const supportedEndpoints = routingModel?.supported_endpoints;
  if (routingModel?.candidate_metadata_complete !== true || !Array.isArray(supportedEndpoints)) {
    return { selection: null, error: `AWF /reflect cannot verify endpoints for ${expectedProvider} model ${wireModel}; candidate metadata is incomplete` };
  }
  const supportedPaths = routingEndpointPaths(supportedEndpoints);
  let effectiveEndpoint = endpoint;
  if (allowedEndpoints && !allowedEndpoints.includes(endpoint)) {
    if (!allowEndpointOverride || !ROUTING_ENDPOINTS.includes(endpoint)) {
      return { selection: null, error: `AWF /reflect selected endpoint ${endpoint}, which is not supported by this engine` };
    }
    effectiveEndpoint = allowedEndpoints.find(candidate => supportedPaths.includes(candidate)) || "";
    if (!effectiveEndpoint) {
      return {
        selection: null,
        error: `AWF model ${wireModel} advertises endpoints [${supportedPaths.join(", ")}], none compatible with this engine API [${allowedEndpoints.join(", ")}]`,
      };
    }
  } else if (!supportedPaths.includes(endpoint)) {
    return { selection: null, error: `AWF model ${wireModel} does not advertise endpoint ${endpoint}` };
  }
  const effort = typeof selection.effort === "string" && selection.effort.trim() ? selection.effort.trim().toLowerCase() : null;
  if (effort) {
    if (!isRoutingReasoningEffort(effort)) {
      return { selection: null, error: `AWF /reflect returned unsupported reasoning effort ${effort}` };
    }
    const efforts = routingModel.supported_reasoning_efforts;
    if (!Array.isArray(efforts) || !efforts.includes(effort)) {
      return { selection: null, error: `AWF /reflect returned unsupported reasoning effort ${effort} for ${expectedProvider} model ${wireModel}` };
    }
  }
  return {
    selection: { provider, model: String(selection.model || ""), wire_model: wireModel, effort, endpoint: effectiveEndpoint, selected_endpoint: endpoint },
    error: null,
  };
}

/**
 * @param {any} reflectData
 * @param {string} wireModel
 * @returns {any|null}
 */
function getAWFRoutingModel(reflectData, wireModel) {
  const matches = getAWFRoutingModelMatches(reflectData, wireModel);
  return matches.length === 1 ? matches[0].model : null;
}

/**
 * @param {any} reflectData
 * @param {string} wireModel
 * @returns {string|null}
 */
function getAWFRoutingModelAmbiguityError(reflectData, wireModel) {
  const matches = getAWFRoutingModelMatches(reflectData, wireModel);
  if (matches.length <= 1) return null;
  const endpoints = matches.map(match => match.endpoint).join(", ");
  return `AWF /reflect has ambiguous routing metadata for model ${wireModel}; configured GitHub endpoints [${endpoints}] all list this model`;
}

/**
 * @param {any} reflectData
 * @param {string} wireModel
 * @returns {{endpoint: string, model: any}[]}
 */
function getAWFRoutingModelMatches(reflectData, wireModel) {
  const endpoints = Array.isArray(reflectData?.endpoints) ? reflectData.endpoints : [];
  const normalizedModel = wireModel.toLowerCase();
  const matches = [];
  for (const endpoint of endpoints) {
    if (endpoint?.configured !== true || !REFLECT_PROVIDER_ALIASES.github.has(normalizeReflectProviderName(endpoint.provider))) continue;
    const model = endpoint.routing_models?.find(candidate => typeof candidate?.model_id === "string" && candidate.model_id.toLowerCase() === normalizedModel);
    if (model) matches.push({ endpoint: typeof endpoint.provider === "string" ? endpoint.provider.trim().toLowerCase() : "unknown", model });
  }
  return matches;
}

function recordAWFModelRoutingOutcome(outcome, env = process.env, filePath = path.join(env.GH_AW_TMP_DIR || "/tmp/gh-aw", "agent", "awf-routing-outcome.json")) {
  if (env.GH_AW_MODEL_ROUTING !== "1" || !outcome || !["selected", "failed", "rejected"].includes(outcome.status)) return false;
  const wireModel = isValidAWFWireModel(outcome.wire_model) ? outcome.wire_model : "";
  if (outcome.status === "selected" && !wireModel) return false;
  const endpoint = ROUTING_ENDPOINTS.includes(outcome.endpoint) ? outcome.endpoint : "";
  const selectedEndpoint = ROUTING_ENDPOINTS.includes(outcome.selected_endpoint) ? outcome.selected_endpoint : "";
  const effort = outcome.effort == null ? null : isRoutingReasoningEffort(outcome.effort) ? outcome.effort : null;
  if (outcome.effort != null && effort === null) return false;
  const appliedEffort = outcome.applied_effort == null ? null : MAPPED_ROUTING_EFFORT_SET.has(outcome.applied_effort) || isRoutingReasoningEffort(outcome.applied_effort) ? outcome.applied_effort : null;
  if (outcome.applied_effort != null && appliedEffort === null) return false;
  const record = {
    status: outcome.status,
    ...(wireModel ? { wire_model: wireModel } : {}),
    ...(endpoint ? { endpoint } : {}),
    ...(selectedEndpoint ? { selected_endpoint: selectedEndpoint } : {}),
    ...(effort ? { effort } : {}),
    ...(appliedEffort ? { applied_effort: appliedEffort } : {}),
    ...(typeof outcome.failure_code === "string" && /^[A-Za-z0-9_-]{1,64}$/.test(outcome.failure_code) ? { failure_code: outcome.failure_code } : {}),
    ...(typeof outcome.detail === "string" ? { detail: outcome.detail.slice(0, 512) } : {}),
  };
  try {
    fs.mkdirSync(path.dirname(filePath), { recursive: true });
    fs.writeFileSync(filePath, JSON.stringify(record) + "\n");
    return true;
  } catch {
    return false;
  }
}

/**
 * Check whether a model is present in AWF /reflect endpoint data.
 * @param {string} model
 * @param {unknown} reflectData
 * @param {Set<string>|null} [allowedProviders]
 * @returns {boolean}
 */
function isModelAvailableInReflectData(model, reflectData, allowedProviders = null) {
  const normalizedModel = typeof model === "string" ? model.trim() : "";
  if (!normalizedModel || !reflectData || typeof reflectData !== "object") return false;
  const endpoints = "endpoints" in reflectData && Array.isArray(reflectData.endpoints) ? reflectData.endpoints : [];
  return endpoints.some(
    endpoint => endpoint?.configured === true && (!allowedProviders || allowedProviders.has(normalizeReflectProviderName(endpoint.provider))) && Array.isArray(endpoint.models) && endpoint.models.includes(normalizedModel)
  );
}

/**
 * Whether AWF /reflect advertises the read-only POST /select-model endpoint.
 * @param {any} reflectData
 * @returns {boolean}
 */
function hasAWFModelSelector(reflectData) {
  const selector = reflectData?.model_selector;
  if (!selector || typeof selector !== "object") return false;
  if (typeof selector.endpoint !== "string" || !selector.endpoint.trim()) return false;
  return !selector.method || String(selector.method).toUpperCase() === "POST";
}

/**
 * Whether AWF /reflect advertises configured router-backed POST /select-model support
 * (`model_selector.router_backed === true`, AWF v0.29.25+). This reflects configured
 * selector protocol capability rather than transient sidecar health.
 * @param {any} reflectData
 * @returns {boolean}
 */
function hasAWFRouterBackedSelector(reflectData) {
  return hasAWFModelSelector(reflectData) && reflectData?.model_selector?.router_backed === true;
}

const ROUTER_MODEL_OBJECTIVES = Object.freeze({
  router: "auto",
  "router/economy": "economy",
  "router/balanced": "balanced",
  "router/robust": "robust",
});

const MAX_ROUTING_SUBAGENT_ROLE_LENGTH = 128;
const ROUTING_SUBAGENT_ROLE_PATTERN = /^[A-Za-z0-9][A-Za-z0-9_.:/-]*$/;
const ROUTING_SUBAGENT_PROVIDERS = new Set(["copilot", "openai", "anthropic"]);

/** @param {string} model */
function sizeAliasObjective(model) {
  switch (model) {
    case "small":
      return "economy";
    case "medium":
      return "balanced";
    case "large":
      return "robust";
    default:
      return null;
  }
}

/**
 * Report whether `role` is a valid AWF sub-agent role name (1..128 chars, not
 * reserved `main`, matching `^[A-Za-z0-9][A-Za-z0-9_.:/-]*$`).
 * @param {unknown} role
 * @returns {boolean}
 */
function isValidRoutingSubagentRole(role) {
  if (typeof role !== "string") return false;
  return role.length > 0 && role.length <= MAX_ROUTING_SUBAGENT_ROLE_LENGTH && role.toLowerCase() !== RESERVED_SUBAGENT_NAME && ROUTING_SUBAGENT_ROLE_PATTERN.test(role);
}

/**
 * Report whether `configuredModel` uses the reserved `router` or `router/*` namespace
 * (any case, with or without query parameters). Expressions are not reserved.
 * @param {string | null | undefined} configuredModel
 * @returns {boolean}
 */
function isReservedRouterModelName(configuredModel) {
  const raw = String(configuredModel || "").trim();
  if (!raw || raw.includes("${{")) return false;
  const base = raw.split("?", 1)[0].trim().toLowerCase();
  return base === "router" || base.startsWith("router/");
}

/**
 * Parse an explicit router value (`router`, `router/economy`, `router/balanced`,
 * `router/robust`, exact case, no query parameters) into a selector match carrying
 * its POST /select-model `objective`. Returns null for non-router or invalid values.
 * @param {string | null | undefined} configuredModel
 * @returns {{ configuredModel: string, providerPrefix: "", effortOverride: null, objective: "auto" | "economy" | "balanced" | "robust", isRouter: true } | null}
 */
function parseRouterModelSelector(configuredModel) {
  const raw = String(configuredModel || "").trim();
  if (!raw || raw.includes("?")) return null;
  if (!Object.prototype.hasOwnProperty.call(ROUTER_MODEL_OBJECTIVES, raw)) return null;
  return {
    configuredModel: raw,
    providerPrefix: "",
    effortOverride: null,
    objective: ROUTER_MODEL_OBJECTIVES[raw],
    isRouter: true,
  };
}

/**
 * Shared gate for non-routed AWF POST /select-model calls:
 * requires sandboxed AWF /reflect advertising /select-model, enabled model catalog,
 * and an agent or detection phase (excluding evals and other phases).
 * @param {any} reflectData
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {boolean}
 */
function canUseAWFMainModelSelector(reflectData, env = process.env) {
  const phase = String(env.GH_AW_PHASE || "")
    .trim()
    .toLowerCase();
  if (phase && phase !== "agent" && phase !== "detection") return false;
  return env.AWF_REFLECT_ENABLED === "1" && !isModelCatalogDisabled(env) && hasAWFModelSelector(reflectData);
}

/**
 * Derive the full POST /select-model URL from /reflect metadata and base reflect URL.
 * @param {any} reflectData
 * @param {string} [reflectUrl]
 * @returns {string}
 */
function getAWFModelSelectorURL(reflectData, reflectUrl = AWF_API_PROXY_REFLECT_URL) {
  const endpoint = String(reflectData?.model_selector?.endpoint || "/select-model").trim();
  const url = new URL(endpoint, reflectUrl);
  const expected = new URL("/select-model", reflectUrl);
  if ((url.protocol !== "http:" && url.protocol !== "https:") || url.href !== expected.href || url.username || url.password) {
    throw new Error("AWF model selector URL must use /select-model on the /reflect management origin without credentials, query, or fragment.");
  }
  return expected.href;
}

/**
 * Whether AWF has active runtime recovery or an explicit fallback chain for the provider,
 * so drivers can hand unambiguous unlisted concrete pins through to AWF instead of rejecting
 * them prematurely at launch.
 * Checks `apiProxy.fallbackModels` independently of reflected automatic recovery because the
 * compiler emits `modelFallback.enabled: false` alongside explicit fallback chains.
 * @param {any} reflectData
 * @param {string} provider
 * @param {any} [awfConfig]
 * @returns {boolean}
 */
function hasAWFModelRecovery(reflectData, provider, awfConfig = null) {
  const adapter = canonicalProviderName(provider);
  const fallbackModels = awfConfig?.apiProxy?.fallbackModels;
  if (Array.isArray(fallbackModels) && fallbackModels.length > 0) {
    const matchesProvider = fallbackModels.some(entry => {
      const value = String(entry || "").trim();
      if (!value) return false;
      const slash = value.indexOf("/");
      if (slash <= 0) return true;
      return !adapter || canonicalProviderName(value.slice(0, slash)) === adapter;
    });
    if (matchesProvider) return true;
  }
  const effectiveMap = reflectData?.model_fallback_effective;
  if (effectiveMap && typeof effectiveMap === "object" && !Array.isArray(effectiveMap) && adapter && Object.prototype.hasOwnProperty.call(effectiveMap, adapter)) {
    const effective = effectiveMap[adapter];
    return Boolean(effective && (effective.enabled === true || effective.suppression_reason === "explicit_fallback_chain"));
  }
  return false;
}

/**
 * Whether `aliasMap.auto` was overridden by a workflow-defined or imported `models.auto`
 * alias (differing from the built-in `["copilot/auto", "large"]` definition).
 * @param {Record<string, string[]>|null|undefined} aliasMap
 * @returns {boolean}
 */
function isAutoAliasShadowed(aliasMap) {
  if (!aliasMap || !Object.prototype.hasOwnProperty.call(aliasMap, "auto")) return false;
  const entries = aliasMap.auto;
  if (!Array.isArray(entries)) return false;
  const builtin = loadBuiltinModelAliases()?.auto;
  if (!Array.isArray(builtin)) return true;
  return entries.length !== builtin.length || entries.some((entry, idx) => entry !== builtin[idx]);
}

/**
 * Detect whether a configured model string represents an unshadowed automatic selection
 * (`""` when `allowEmpty !== false`, `auto`, `copilot/auto`, `github-copilot/auto`,
 * `github/auto`, or `<engineProvider>/auto`, with optional `?effort=...` parameter).
 * @param {string|null|undefined} configuredModel
 * @param {{ aliasMap?: Record<string, string[]>|null, engineProvider?: string, allowEmpty?: boolean }} [options]
 * @returns {{ configuredModel: string, providerPrefix: string, effortOverride: string|null } | null}
 */
function parseAutomaticModelSelector(configuredModel, options = {}) {
  const raw = String(configuredModel || "").trim();
  const aliasMap = options.aliasMap || null;
  if (!raw) {
    if (options.allowEmpty === false || hasAuthoredDefaultAlias(aliasMap)) return null;
    return { configuredModel: "", providerPrefix: "", effortOverride: null };
  }
  const { base, params } = splitModelIdentifier(raw);
  const slash = base.indexOf("/");
  const prefix = slash > 0 ? base.slice(0, slash).trim().toLowerCase() : "";
  const id = (slash > 0 ? base.slice(slash + 1) : base).trim().toLowerCase();
  if (id !== "auto") return null;
  const engineProvider = canonicalProviderName(options.engineProvider || "");
  let providerPrefix = "";
  if (prefix) {
    const canonicalPrefix = canonicalProviderName(prefix);
    if (canonicalPrefix === "copilot") {
      providerPrefix = "copilot";
    } else if (engineProvider && canonicalPrefix === engineProvider && ["openai", "anthropic"].includes(engineProvider)) {
      providerPrefix = engineProvider;
    } else {
      return null;
    }
  }
  if (isAutoAliasShadowed(aliasMap)) return null;
  const rawEffort = params.get("effort");
  const trimmedEffort = typeof rawEffort === "string" ? rawEffort.trim().toLowerCase() : "";
  const effortOverride = trimmedEffort && trimmedEffort !== "auto" ? trimmedEffort : null;
  return { configuredModel: raw, providerPrefix, effortOverride };
}

/**
 * Use the same automatic-input decision for selector eligibility and the legacy
 * `auto` bypass. Only an eligible main launch honors a shadowed `auto` as explicit.
 * @param {{
 *   configuredModel: string,
 *   provider: string,
 *   aliasMap?: Record<string, string[]> | null,
 *   selectorEnabled: boolean,
 *   isMainLaunch: boolean,
 * }} options
 * @returns {{ kind: "configured" } | { kind: "authored_auto", providerPrefix: string } | { kind: "selector", providerPrefix: string, effortOverride: string | null }}
 */
function getAWFMainModelIntent({ configuredModel, provider, aliasMap, selectorEnabled, isMainLaunch }) {
  if (!selectorEnabled) return { kind: "configured" };
  const explicitMainModel = isMainLaunch && Boolean(configuredModel);
  const auto = parseAutomaticModelSelector(configuredModel, { aliasMap: explicitMainModel ? undefined : aliasMap, engineProvider: provider, allowEmpty: isMainLaunch });
  if (!auto) return { kind: "configured" };
  if (explicitMainModel && isAutoAliasShadowed(aliasMap)) return { kind: "authored_auto", providerPrefix: auto.providerPrefix };
  return { kind: "selector", providerPrefix: auto.providerPrefix, effortOverride: auto.effortOverride };
}

/**
 * Shared static + runtime launch-constraint builder for built-in engines,
 * reading static defaults from `model_routing_engines.json` and narrowing with
 * runtime inputs (matching Go's `modelRoutingEngineEndpointsForWorkflow` and
 * `modelRoutingEngineSupportedEffortsForWorkflow`).
 * @param {{
 *   engine: string,
 *   driver?: "cli" | "sdk" | string,
 *   provider: string,
 *   wireApi?: string,
 *   piModelApi?: string,
 *   piSupportsMax?: boolean,
 *   candidateModels?: string[] | null,
 *   supportedEfforts?: readonly string[],
 * }} options
 * @returns {{ provider: string, endpoints: string[], candidate_models: string[] | null, supported_efforts: string[] | null }}
 */
function getAWFSelectorConstraints(options) {
  const engine = String(options.engine || "").toLowerCase();
  const known = Object.prototype.hasOwnProperty.call(MODEL_ROUTING_ENGINES, engine);
  const policy = known ? MODEL_ROUTING_ENGINES[engine] : EMPTY_MODEL_ROUTING_POLICY;
  const provider = canonicalProviderName(options.provider, AWF_NATIVE_ROUTING_PROVIDERS[engine] || "copilot");
  const wireApi = String(options.wireApi || "")
    .trim()
    .toLowerCase();
  /** @type {string[]} */
  let endpoints = [...(known ? policy.endpoints : MODEL_ROUTING_ENGINES.copilot.endpoints)];
  const candidateModels = known ? policy.candidateModels : null;
  /** @type {readonly string[] | null} */
  let supportedEfforts = known ? policy.supportedEfforts : ROUTING_REASONING_EFFORTS;

  if (engine === "pi") {
    const mappedPiEndpoint = options.piModelApi ? PI_API_ROUTING_ENDPOINTS[String(options.piModelApi).trim()] : "";
    if (mappedPiEndpoint) endpoints = [mappedPiEndpoint];
    if (options.piSupportsMax === false && Array.isArray(supportedEfforts)) {
      supportedEfforts = supportedEfforts.filter(effort => !policy.effortMinVersions[effort]);
    }
  } else if (engine === "copilot" || !known) {
    // Copilot (CLI or SDK) and unknown engines narrowed by wire API
    if ((options.driver === "sdk" && provider === "anthropic") || (options.driver === "cli" && wireApi === "messages")) {
      endpoints = ["/v1/messages"];
    } else if (wireApi === "responses") {
      endpoints = ["/responses"];
    } else if (wireApi === "completions") {
      endpoints = ["/chat/completions"];
    }
  }

  return {
    provider,
    endpoints,
    candidate_models: options.candidateModels?.length ? [...options.candidateModels] : candidateModels ? [...candidateModels] : null,
    supported_efforts: (options.supportedEfforts ?? supportedEfforts)?.slice() ?? null,
  };
}

/**
 * Call AWF's read-only POST /select-model endpoint using the shared launch-constraint contract.
 * Agent-phase calls record unified model-resolution provenance under `role` (default
 * `"main"`) on `selected`, `no_eligible_candidate`, and `catalog_unavailable`. Detection calls
 * default to role `"detection"` without writing main-agent provenance. A `record` callback
 * can defer writing the record until the selection has been applied. Returns
 * `{ status: "unsupported_provider" }` for compatibility branches; throws
 * `ModelAliasResolutionError` on terminal `no_eligible_candidate` or `catalog_unavailable`.
 *
 * @param {{
 *   engine: string,
 *   role?: string,
 *   driver?: "cli" | "sdk" | string,
 *   provider: string,
 *   wireApi?: string,
 *   piModelApi?: string,
 *   piSupportsMax?: boolean,
 *   candidateModels?: string[] | null,
 *   supportedEfforts?: readonly string[],
 *   effortOverride?: string | null,
 *   allowNoEffort?: boolean,
 *   objective?: string | null,
 *   sendRole?: boolean,
 *   configuredModel?: string,
 *   reflectData: any,
 *   env?: NodeJS.ProcessEnv,
 *   record?: boolean | ((record: Parameters<typeof recordModelResolution>[0]) => void),
 *   logger?: (msg: string) => void,
 *   fetchImpl?: typeof fetch,
 *   reflectUrl?: string,
 *   timeoutMs?: number,
 * }} options
 * @returns {Promise<
 *   | { status: "selected", selection: { provider: string, wire_model: string, endpoint: string, effort: string | null, tier: string | null, selection_source: "tier_fallback" | "router" }, mappedEffort: string | null }
 *   | { status: "unsupported_provider", provider: string }
 * >}
 */
async function selectModelFromAWF(options) {
  const logger = options.logger ?? (() => {});
  const env = options.env || process.env;
  const phase = String(env.GH_AW_PHASE || "")
    .trim()
    .toLowerCase();
  const role = options.role ?? (phase === "detection" ? "detection" : "main");
  const configuredModel = String(options.configuredModel || "").trim();
  const constraints = getAWFSelectorConstraints(options);
  const policy = getAWFModelRoutingPolicy(options.engine);
  const rawEffortOverride = typeof options.effortOverride === "string" ? options.effortOverride.trim().toLowerCase() : "";
  const effortOverride = rawEffortOverride && rawEffortOverride !== "auto" ? Object.entries(policy.effortMap).find(([, spelled]) => spelled === rawEffortOverride)?.[0] || rawEffortOverride : null;
  if (effortOverride !== null && !isRoutingReasoningEffort(effortOverride)) {
    throw new Error(`Unsupported reasoning effort "${effortOverride}" for ${options.engine}; expected one of: ${ROUTING_REASONING_EFFORTS.join(", ")}`);
  }

  /** @type {Record<string, any>} */
  const requestBody = {
    provider: constraints.provider,
    endpoints: constraints.endpoints,
    supported_efforts: constraints.supported_efforts,
  };
  if (constraints.candidate_models && constraints.candidate_models.length > 0) {
    requestBody.candidate_models = constraints.candidate_models;
  }
  const allowNoEffort = options.allowNoEffort !== false;
  if (!allowNoEffort) {
    requestBody.allow_no_effort = false;
  }
  if (effortOverride !== null) {
    requestBody.effort_override = effortOverride;
  }
  if (options.objective) {
    requestBody.objective = options.objective;
  }
  if (options.sendRole === true && isValidRoutingSubagentRole(role)) {
    requestBody.role = role;
  }

  /** @type {"tier_fallback" | "router"} */
  let selectionSource = options.objective && isReservedRouterModelName(configuredModel) ? "router" : "tier_fallback";
  const recordOutcome = (/** @type {any} */ fields) => {
    if (options.record === false) return;
    const record = { engine: options.engine, role, configured_model: configuredModel, selection_source: selectionSource, ...fields };
    if (typeof options.record === "function") options.record(record);
    else recordModelResolution(record, env);
  };

  /**
   * @param {"catalog_unavailable" | "unsupported_endpoint" | "no_eligible_candidate"} cause
   * @param {string} detail
   * @returns {never}
   */
  const rejectSelection = (cause, detail) => {
    logger(`model selector: engine=${options.engine} role=${role}: ${detail}`);
    recordOutcome({
      resolved_model: null,
      provider: constraints.provider || null,
      status: "failed",
      cause,
    });
    const error = new ModelAliasResolutionError(configuredModel || "auto", cause, { provider: constraints.provider, rejectedSelection: true });
    error.message = `${error.message} ${detail}`;
    throw error;
  };

  const doFetch = options.fetchImpl || globalThis.fetch;
  const timeoutMs = Number.isFinite(options.timeoutMs) && Number(options.timeoutMs) > 0 ? Number(options.timeoutMs) : AWF_MODEL_SELECTOR_TIMEOUT_MS;

  /** @type {any} */
  let payload;
  try {
    const url = getAWFModelSelectorURL(options.reflectData, options.reflectUrl || AWF_API_PROXY_REFLECT_URL);
    const response = await doFetch(url, {
      method: "POST",
      redirect: "error",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(requestBody),
      signal: typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function" ? AbortSignal.timeout(timeoutMs) : undefined,
    });
    if (!response || !response.ok) {
      const status = response ? response.status : "no_response";
      logger(`model selector: POST ${url} failed with HTTP ${status} for engine=${options.engine} provider=${constraints.provider}`);
      recordOutcome({ resolved_model: null, provider: constraints.provider || null, status: "failed", cause: "catalog_unavailable" });
      throw new ModelAliasResolutionError(configuredModel || "auto", "catalog_unavailable", { provider: constraints.provider });
    }
    payload = await response.json();
  } catch (err) {
    if (err instanceof ModelAliasResolutionError) throw err;
    logger(`model selector: POST error for engine=${options.engine} provider=${constraints.provider}: ${err instanceof Error ? err.message : String(err)}`);
    recordOutcome({ resolved_model: null, provider: constraints.provider || null, status: "failed", cause: "catalog_unavailable" });
    throw new ModelAliasResolutionError(configuredModel || "auto", "catalog_unavailable", { provider: constraints.provider });
  }

  const status = typeof payload?.status === "string" ? payload.status : "";
  if (status === "unsupported_provider") {
    const unsupportedProvider = typeof payload.provider === "string" ? payload.provider : constraints.provider;
    logger(`model selector: provider=${unsupportedProvider} is not supported by AWF /select-model; falling back to compatibility path`);
    return { status: "unsupported_provider", provider: unsupportedProvider };
  }
  const rawSelectionSource = payload?.selection_source;
  if (rawSelectionSource !== undefined && rawSelectionSource !== null && rawSelectionSource !== "tier_fallback" && rawSelectionSource !== "router") {
    rejectSelection("catalog_unavailable", `AWF returned an invalid selection_source ${JSON.stringify(rawSelectionSource)} for ${options.engine}.`);
  }
  if (rawSelectionSource === "router" || rawSelectionSource === "tier_fallback") {
    selectionSource = rawSelectionSource;
  } else if (status === "selected") {
    selectionSource = "tier_fallback";
  }
  if (status === "no_eligible_candidate") {
    const provider = typeof payload.provider === "string" ? payload.provider : constraints.provider;
    logger(`model selector: engine=${options.engine} role=${role} provider=${provider} returned terminal no_eligible_candidate`);
    recordOutcome({ resolved_model: null, provider: canonicalProviderName(provider) || null, status: "failed", cause: "no_eligible_candidate" });
    throw new ModelAliasResolutionError(configuredModel || "auto", "no_eligible_candidate", { provider });
  }
  if (status === "catalog_unavailable") {
    const provider = typeof payload.provider === "string" ? payload.provider : constraints.provider;
    const discoveryState = typeof payload.discovery_state === "string" ? ` (discovery_state=${payload.discovery_state})` : "";
    logger(`model selector: engine=${options.engine} role=${role} provider=${provider} returned catalog_unavailable${discoveryState}`);
    recordOutcome({ resolved_model: null, provider: canonicalProviderName(provider) || null, status: "failed", cause: "catalog_unavailable" });
    throw new ModelAliasResolutionError(configuredModel || "auto", "catalog_unavailable", { provider });
  }
  if (status !== "selected") {
    logger(`model selector: unexpected status '${status}' from POST /select-model`);
    recordOutcome({ resolved_model: null, provider: constraints.provider || null, status: "failed", cause: "catalog_unavailable" });
    throw new ModelAliasResolutionError(configuredModel || "auto", "catalog_unavailable", { provider: constraints.provider });
  }

  const wireModel = typeof payload.wire_model === "string" ? payload.wire_model.trim() : "";
  const endpoint = typeof payload.endpoint === "string" ? payload.endpoint.trim() : "";
  const rawProvider = typeof payload.provider === "string" ? payload.provider.trim() : "";
  const selectedProvider = rawProvider ? canonicalProviderName(rawProvider) : "";
  if (!isValidAWFWireModel(wireModel)) {
    rejectSelection("catalog_unavailable", `AWF returned an invalid wire model ID ${JSON.stringify(payload.wire_model)} for ${options.engine}.`);
  }
  if (!ROUTING_ENDPOINTS.includes(endpoint)) {
    rejectSelection("catalog_unavailable", `AWF returned an invalid endpoint ${JSON.stringify(payload.endpoint)} for ${options.engine}.`);
  }
  if (!selectedProvider || selectedProvider !== constraints.provider) {
    rejectSelection("catalog_unavailable", `AWF selected provider "${rawProvider || "(none)"}" instead of "${constraints.provider}".`);
  }
  if (!constraints.endpoints.includes(endpoint)) {
    rejectSelection("unsupported_endpoint", `AWF selected endpoint "${endpoint}", outside requested endpoints [${constraints.endpoints.join(", ")}] for ${options.engine}.`);
  }
  if (constraints.candidate_models && constraints.candidate_models.length > 0 && !constraints.candidate_models.some(pattern => globMatch(pattern, wireModel))) {
    rejectSelection("no_eligible_candidate", `AWF selected wire model "${wireModel}", outside candidate_models [${constraints.candidate_models.join(", ")}] for ${options.engine}.`);
  }
  if (payload.effort !== null && payload.effort !== undefined && (typeof payload.effort !== "string" || !payload.effort.trim())) {
    rejectSelection("catalog_unavailable", `AWF returned an invalid reasoning effort value for ${options.engine}.`);
  }
  const effort = typeof payload.effort === "string" ? payload.effort.trim().toLowerCase() : null;
  if (effort !== null && !isRoutingReasoningEffort(effort)) {
    rejectSelection("catalog_unavailable", `AWF model selector returned unsupported reasoning effort "${effort}" for ${options.engine}.`);
  }
  if (effortOverride !== null && effort !== effortOverride) {
    rejectSelection("no_eligible_candidate", `AWF selected reasoning effort "${effort ?? "(unset)"}" instead of the requested reasoning effort "${effortOverride}".`);
  }
  if (effort === null && !allowNoEffort) {
    rejectSelection("no_eligible_candidate", `AWF did not select an explicit reasoning effort for ${options.engine}.`);
  }
  if (effort !== null && (!Array.isArray(constraints.supported_efforts) || !constraints.supported_efforts.includes(effort))) {
    const allowed = Array.isArray(constraints.supported_efforts) ? `[${constraints.supported_efforts.join(", ")}]` : "null";
    rejectSelection("no_eligible_candidate", `AWF model selector effort "${effort}" is outside supported_efforts ${allowed} for ${options.engine}.`);
  }
  const mapped = mapAWFRoutingEffort(options.engine, effort);
  if (mapped.error) {
    rejectSelection("no_eligible_candidate", mapped.error);
  }
  const tier = typeof payload.tier === "string" && payload.tier.trim() ? payload.tier.trim().toLowerCase() : null;
  recordOutcome({
    resolved_model: wireModel,
    provider: selectedProvider || null,
    status: "resolved",
    cause: null,
    effort,
    tier,
  });
  logger(`model selector: engine=${options.engine} role=${role} provider=${selectedProvider} selected=${wireModel} endpoint=${endpoint} effort=${effort || "(unset)"} tier=${tier || "(unset)"}`);
  return {
    status: "selected",
    selection: {
      provider: selectedProvider,
      wire_model: wireModel,
      endpoint,
      effort,
      tier,
      selection_source: selectionSource,
    },
    mappedEffort: mapped.effort,
  };
}

/**
 * Shared automatic sub-agent selection flow across engines.
 *
 * Enforces the reserved `main` role name, checks the selector gate, parses unshadowed
 * automatic model selectors (`auto`, `<provider>/auto`, `auto?effort=...`), rejects a
 * mismatched provider prefix before calling AWF, calls `selectModelFromAWF` (which
 * validates the answer against its own request constraints), and defers recording a
 * `resolved` record until the caller publishes provenance after applying the child
 * definition. Failed selections and rejected answers record a `failed` provenance entry
 * with their cause.
 *
 * @typedef {Extract<Awaited<ReturnType<typeof selectModelFromAWF>>, { status: "selected" }>} SelectedAWFModel
 * @typedef {NonNullable<ReturnType<typeof parseAutomaticModelSelector>> & { objective?: "auto" | "economy" | "balanced" | "robust", isRouter?: boolean }} AutomaticModelSelectorMatch
 * @typedef {{
 *   status: "selected",
 *   selection: SelectedAWFModel["selection"],
 *   mappedEffort: string | null,
 *   auto: AutomaticModelSelectorMatch,
 *   request: Parameters<typeof selectModelFromAWF>[0],
 *   select: (overrides?: Partial<Parameters<typeof selectModelFromAWF>[0]>) => ReturnType<typeof selectModelFromAWF>,
 *   publish: (status: "resolved" | "failed") => boolean,
 *   recordFailure: (cause: "catalog_unavailable" | "model_unavailable" | "unsupported_endpoint" | "no_eligible_candidate", detail?: string) => InstanceType<typeof ModelAliasResolutionError>,
 * }} SubagentAWFSelectionHandle
 *
 * @param {{
 *   engine: string,
 *   role: string,
 *   configuredModel: string | null | undefined,
 *   provider: string,
 *   aliasMap?: Record<string, string[]> | null,
 *   reflectData: any,
 *   enabled?: boolean,
 *   allowNoEffort?: boolean,
 *   buildRequest?: (auto: AutomaticModelSelectorMatch) => Partial<Parameters<typeof selectModelFromAWF>[0]> | void,
 *   env?: NodeJS.ProcessEnv,
 *   logger?: (msg: string) => void,
 *   fetchImpl?: typeof fetch,
 * }} options
 * @returns {Promise<{ status: "skipped" } | { status: "unsupported_provider", provider: string } | SubagentAWFSelectionHandle>}
 */
async function selectSubagentModelFromAWF(options) {
  const env = options.env || process.env;
  const logger = options.logger ?? (() => {});
  if (options.role === RESERVED_SUBAGENT_NAME) {
    throw new Error(`Sub-agent name '${RESERVED_SUBAGENT_NAME}' is reserved for the main agent's model resolution record`);
  }
  const engineProvider = canonicalProviderName(options.provider);
  const rawConfigured = String(options.configuredModel || "").trim();
  const isRouter = isReservedRouterModelName(rawConfigured);
  const selectorEnabled = options.enabled !== false && canUseAWFMainModelSelector(options.reflectData, env);
  /**
   * @param {string} provider
   * @param {"model_unavailable" | "catalog_unavailable"} cause
   * @param {string} detail
   * @returns {never}
   */
  const failPreflight = (provider, cause, detail) => {
    recordModelResolution(
      {
        engine: options.engine,
        role: options.role,
        configured_model: rawConfigured,
        resolved_model: null,
        provider: canonicalProviderName(provider) || null,
        status: "failed",
        cause,
        ...(isRouter ? { selection_source: "router" } : {}),
      },
      env
    );
    const failure = new ModelAliasResolutionError(rawConfigured, cause, { provider });
    failure.message = `${failure.message} ${detail}`;
    throw failure;
  };

  /** @type {AutomaticModelSelectorMatch | null} */
  let auto = null;
  if (isRouter) {
    const routerMatch = parseRouterModelSelector(rawConfigured);
    if (!routerMatch) {
      failPreflight(
        engineProvider,
        "model_unavailable",
        rawConfigured.includes("?")
          ? `Sub-agent router value '${rawConfigured}' does not accept query parameters; use one of: router, router/economy, router/balanced, router/robust.`
          : `Unknown sub-agent router value '${rawConfigured}' (router values are case-sensitive); use one of: router, router/economy, router/balanced, router/robust.`
      );
    }
    if (!selectorEnabled || !hasAWFRouterBackedSelector(options.reflectData)) {
      failPreflight(engineProvider, "catalog_unavailable", `Sub-agent model '${rawConfigured}' requires AWF router-backed /select-model (model_selector.router_backed: true) with the model catalogue enabled.`);
    }
    if (!ROUTING_SUBAGENT_PROVIDERS.has(engineProvider)) {
      failPreflight(engineProvider, "model_unavailable", `Sub-agent model '${rawConfigured}' is not supported for provider '${engineProvider || "(unknown)"}'; supported providers are copilot, openai, and anthropic.`);
    }
    auto = routerMatch;
  } else {
    if (!selectorEnabled) {
      return { status: "skipped" };
    }
    auto = parseAutomaticModelSelector(rawConfigured, {
      aliasMap: options.aliasMap,
      engineProvider,
      allowEmpty: false,
    });
    let mismatchedProvider = auto && auto.providerPrefix && auto.providerPrefix !== engineProvider ? auto.providerPrefix : "";
    if (!auto && rawConfigured && !isAutoAliasShadowed(options.aliasMap)) {
      const { base } = splitModelIdentifier(rawConfigured);
      const slash = base.indexOf("/");
      const prefix = slash > 0 ? base.slice(0, slash).trim().toLowerCase() : "";
      const id = (slash > 0 ? base.slice(slash + 1) : base).trim().toLowerCase();
      const parsedProvider = prefix ? canonicalProviderName(prefix) : "";
      if (id === "auto" && ROUTING_SUBAGENT_PROVIDERS.has(parsedProvider) && parsedProvider !== engineProvider) {
        mismatchedProvider = parsedProvider;
      }
    }
    if (mismatchedProvider) {
      failPreflight(mismatchedProvider, "model_unavailable", `Sub-agent model '${rawConfigured}' names provider '${mismatchedProvider}', but ${options.engine} is provisioned for '${engineProvider}'.`);
    }
    if (hasAWFRouterBackedSelector(options.reflectData) && env.GH_AW_MODEL_ROUTING_DISABLED !== "1" && ROUTING_SUBAGENT_PROVIDERS.has(engineProvider)) {
      const objective = sizeAliasObjective(rawConfigured);
      if (auto) {
        auto = { ...auto, objective: "auto" };
      } else if (objective && env.GH_AW_ROUTED_SIZE_ALIASES?.split(",").includes(`${options.role}=${rawConfigured}`)) {
        auto = { configuredModel: rawConfigured, providerPrefix: "", effortOverride: null, objective };
      }
    }
  }
  if (!auto) {
    return { status: "skipped" };
  }
  const requestedSelectionSource = isRouter ? "router" : "tier_fallback";

  /** @type {Partial<Parameters<typeof selectModelFromAWF>[0]>} */
  let extraRequest = {};
  if (options.buildRequest) {
    try {
      extraRequest = options.buildRequest(auto) || {};
    } catch (error) {
      if (error instanceof ModelAliasResolutionError) {
        recordModelResolution(
          {
            engine: options.engine,
            role: options.role,
            configured_model: auto.configuredModel,
            resolved_model: null,
            provider: error.provider || canonicalProviderName(engineProvider) || null,
            status: "failed",
            cause: error.reason,
            selection_source: requestedSelectionSource,
          },
          env
        );
      }
      throw error;
    }
  }

  /** @type {Parameters<typeof selectModelFromAWF>[0]} */
  const baseRequest = {
    engine: options.engine,
    role: options.role,
    provider: engineProvider,
    effortOverride: auto.effortOverride,
    allowNoEffort: options.allowNoEffort,
    ...(auto.objective ? { objective: auto.objective, sendRole: true } : {}),
    configuredModel: auto.configuredModel,
    reflectData: options.reflectData,
    env,
    logger,
    fetchImpl: options.fetchImpl,
    ...extraRequest,
  };

  /** @type {Parameters<typeof recordModelResolution>[0] | undefined} */
  let pendingRecord;
  /** @type {Parameters<typeof recordModelResolution>[0]["selection_source"]} */
  let lastSelectionSource;
  const publish = (/** @type {"resolved" | "failed"} */ status) => {
    if (pendingRecord?.status !== status) return false;
    const record = pendingRecord;
    pendingRecord = undefined;
    recordModelResolution(record, env);
    return true;
  };
  /**
   * @param {"catalog_unavailable" | "model_unavailable" | "unsupported_endpoint" | "no_eligible_candidate"} cause
   * @param {string} [detail]
   */
  const recordFailure = (cause, detail = "") => {
    pendingRecord = {
      engine: options.engine,
      role: options.role,
      configured_model: auto.configuredModel,
      resolved_model: null,
      provider: canonicalProviderName(baseRequest.provider) || null,
      status: "failed",
      cause,
      selection_source: lastSelectionSource ?? requestedSelectionSource,
    };
    publish("failed");
    const error = new ModelAliasResolutionError(auto.configuredModel, cause, { provider: baseRequest.provider });
    if (detail) error.message = `${error.message} ${detail}`;
    return error;
  };
  /** @param {Partial<Parameters<typeof selectModelFromAWF>[0]>} [overrides] */
  const runSelect = (overrides = {}) => {
    pendingRecord = undefined;
    return selectModelFromAWF({
      ...baseRequest,
      ...overrides,
      record: record => {
        pendingRecord = record;
        lastSelectionSource = record.selection_source;
      },
    });
  };

  let result;
  try {
    result = await runSelect();
  } catch (error) {
    publish("failed");
    throw error;
  }
  if (result.status === "unsupported_provider") {
    if (auto.isRouter) {
      throw recordFailure("model_unavailable", `Provider '${result.provider}' is not supported by AWF router-backed /select-model for sub-agent '${options.role}'.`);
    }
    return result;
  }
  return {
    status: "selected",
    selection: result.selection,
    mappedEffort: result.mappedEffort,
    auto,
    request: baseRequest,
    select: runSelect,
    publish,
    recordFailure,
  };
}

/**
 * Validate a required Copilot route against a declarative engine's launch constraints.
 * @param {string} engine
 * @param {any} reflectData
 */
function resolveDeclarativeModelRouting(engine, reflectData) {
  const policy = getAWFModelRoutingPolicy(engine);
  const { selection, error } = resolveAWFModelRoutingSelection(reflectData, true, policy.endpoints, policy.allowEndpointOverride);
  if (!selection || !isValidAWFWireModel(selection.wire_model)) {
    const detail = error || "AWF /reflect returned an invalid wire model";
    recordAWFModelRoutingOutcome({
      status: reflectData?.routing?.status === "failed" ? "failed" : "rejected",
      failure_code: reflectData?.routing?.failure_code || getAWFModelRoutingFailureCode(detail),
      detail,
    });
    throw new Error(detail);
  }
  const mapped = mapAWFRoutingEffort(engine, selection.effort);
  if (mapped.error) {
    recordAWFModelRoutingOutcome({ status: "rejected", failure_code: "unsupported_effort", detail: mapped.error });
    throw new Error(mapped.error);
  }
  return {
    status: "selected",
    selection,
    mappedEffort: mapped.effort,
    publish: () =>
      recordAWFModelRoutingOutcome({
        status: "selected",
        wire_model: selection.wire_model,
        endpoint: selection.endpoint,
        selected_endpoint: selection.selected_endpoint,
        effort: selection.effort,
        applied_effort: mapped.effort,
      }),
  };
}

/**
 * Shared non-routed automatic model selection for AWF-backed declarative engines
 * that explicitly opt in via `selector_providers` in `model_routing_engines.json`.
 *
 * Non-opted-in engines, non-opted-in providers, phases other than agent or
 * detection, concrete pins, shadowed `models.auto` overrides, disabled model
 * catalogues (`GH_AW_MODEL_CATALOG=false`), and older AWF proxies without
 * `/select-model` return `{ status: "skipped" }` without calling AWF or inventing a
 * fallback picker.
 *
 * When active, calls `selectModelFromAWF` using the engine's table constraints,
 * validates the answer against its own request, and defers recording a `resolved`
 * `model.resolution` entry until the launcher calls `publish()` after applying the
 * tuple. Detection uses its own role for diagnostics and never writes main-agent
 * provenance. Failed selections and rejected answers throw `ModelAliasResolutionError`
 * and write a `failed` record immediately in the agent phase.
 *
 * @param {{
 *   engine: string,
 *   configuredModel: string | null | undefined,
 *   provider: string,
 *   reflectData: any,
 *   aliasMap?: Record<string, string[]> | null,
 *   effortOverride?: string | null,
 *   env?: NodeJS.ProcessEnv,
 *   logger?: (msg: string) => void,
 *   fetchImpl?: typeof fetch,
 *   reflectUrl?: string,
 *   timeoutMs?: number,
 * }} options
 * @returns {Promise<
 *   | { status: "skipped" }
 *   | { status: "unsupported_provider", provider: string }
 *   | {
 *       status: "selected",
 *       selection: SelectedAWFModel["selection"],
 *       mappedEffort: string | null,
 *       publish: () => boolean,
 *     }
 * >}
 */
async function selectDeclarativeModelFromAWF(options) {
  const env = options.env || process.env;
  const logger = options.logger ?? (() => {});
  const phase = String(env.GH_AW_PHASE || "")
    .trim()
    .toLowerCase();
  const policy = getAWFModelRoutingPolicy(options.engine);
  const provider = canonicalProviderName(options.provider);
  if (!provider || !policy.selectorProviders.includes(provider)) {
    return { status: "skipped" };
  }
  if (!canUseAWFMainModelSelector(options.reflectData, env)) {
    return { status: "skipped" };
  }
  const aliasMap = options.aliasMap !== undefined ? options.aliasMap : loadModelAliasMap({ reflectData: options.reflectData, env });
  const auto = parseAutomaticModelSelector(options.configuredModel, {
    aliasMap,
    engineProvider: provider,
    allowEmpty: false,
  });
  if (!auto || (auto.providerPrefix && auto.providerPrefix !== provider)) {
    return { status: "skipped" };
  }

  /** @type {Parameters<typeof recordModelResolution>[0] | undefined} */
  let pendingRecord;
  const publish = () => {
    if (!pendingRecord) return false;
    const record = pendingRecord;
    pendingRecord = undefined;
    return recordModelResolution(record, env);
  };

  let result;
  try {
    result = await selectModelFromAWF({
      engine: options.engine,
      role: phase === "detection" ? "detection" : RESERVED_SUBAGENT_NAME,
      provider,
      effortOverride: options.effortOverride || auto.effortOverride || null,
      configuredModel: auto.configuredModel,
      reflectData: options.reflectData,
      env,
      logger,
      fetchImpl: options.fetchImpl,
      reflectUrl: options.reflectUrl,
      timeoutMs: options.timeoutMs,
      record: record => {
        pendingRecord = record;
      },
    });
  } catch (error) {
    if (pendingRecord?.status === "failed") publish();
    throw error;
  }
  if (result.status === "unsupported_provider") {
    return result;
  }
  return {
    status: "selected",
    selection: result.selection,
    mappedEffort: result.mappedEffort,
    publish,
  };
}

module.exports = {
  RESERVED_SUBAGENT_NAME,
  ROUTING_REASONING_EFFORTS,
  ROUTING_ENDPOINTS,
  PI_ROUTING_ENDPOINT_APIS,
  PI_API_ROUTING_ENDPOINTS,
  AWF_NATIVE_ROUTING_PROVIDERS,
  hasAWFModelSelector,
  hasAWFRouterBackedSelector,
  canUseAWFMainModelSelector,
  getAWFModelSelectorURL,
  hasAWFModelRecovery,
  hasAuthoredDefaultAlias,
  isAutoAliasShadowed,
  isReservedRouterModelName,
  isValidRoutingSubagentRole,
  ROUTING_SUBAGENT_PROVIDERS,
  sizeAliasObjective,
  parseAutomaticModelSelector,
  parseRouterModelSelector,
  getAWFMainModelIntent,
  getAWFSelectorConstraints,
  selectModelFromAWF,
  selectSubagentModelFromAWF,
  selectDeclarativeModelFromAWF,
  resolveDeclarativeModelRouting,
  getAWFModelRoutingPolicy,
  resolveAWFRoutingProvider,
  routingEndpointPaths,
  isRoutingReasoningEffort,
  mapAWFRoutingEffort,
  getAWFModelRoutingFailureCode,
  loadAWFRuntimeConfig,
  loadAWFRoutingEndpoints,
  resolveFixedEndpointAWFModelRouting,
  resolveAWFModelRoutingSelection,
  getAWFRoutingModel,
  getAWFRoutingModelAmbiguityError,
  isModelAvailableInReflectData,
  isValidAWFWireModel,
  recordAWFModelRoutingOutcome,
};
