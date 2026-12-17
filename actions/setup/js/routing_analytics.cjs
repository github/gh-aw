// @ts-check
"use strict";

/**
 * Routing analytics recorded in the unified session: the runner-written
 * configured model policy (aw_info.model_config) and the collector-written
 * counterfactual baseline estimate. All values are identifier-shaped metadata;
 * prompts, transcripts, secrets and free-form diagnostics are never copied.
 */

const fs = require("fs");
const path = require("path");
const { getErrorMessage } = require("./error_helpers.cjs");
const { canonicalProviderName, reflectProviderAliases } = require("./provider_names.cjs");
const { isValidAWFWireModel } = require("./awf_wire_model.cjs");
const { buildProviderCatalog, isModelCatalogDisabled, loadModelAliasMap, resolveConfiguredModel, splitModelIdentifier } = require("./resolve_model_alias.cjs");
const { readBoundedRegularFile } = require("./validate_recovery_envelopes.cjs");

/** Model IDs, aliases and policy patterns, such as `github-copilot/*haiku*`. */
const MODEL_IDENTIFIER = /^[A-Za-z0-9*][A-Za-z0-9._:/*@+-]{0,127}$/;
const BASELINE_FILE = "model-baseline.json";
const BASELINE_ENGINES = new Set(["copilot", "claude", "codex", "pi"]);
/** Host-staged sub-agent role identifier (matches model.resolution role pattern; excludes reserved `main`). */
const SUBAGENT_ROLE_PATTERN = /^[a-zA-Z0-9][a-zA-Z0-9 ._:@/-]{0,127}$/;
// Module-private map so JSON-parsed aw_info.sub_agent_models can never forge a protected binding.
/** @type {WeakMap<object, { provider: string, wireModel: string }>} */
const PROTECTED_SUBAGENT_BINDINGS = new WeakMap();

/** @param {unknown} value @returns {value is string} */
const isValidSubAgentRole = value => typeof value === "string" && value !== "main" && SUBAGENT_ROLE_PATTERN.test(value);

/**
 * Strip a leading `<provider>/` prefix only when it names the same canonical provider,
 * preserving publisher-namespaced wire IDs served through another provider (for example
 * `anthropic/claude-sonnet-4` on an OpenAI-compatible endpoint).
 * @param {string} model
 * @param {string} provider
 * @returns {string}
 */
function stripMatchingProviderPrefix(model, provider) {
  const slash = model.indexOf("/");
  if (slash <= 0) return model;
  const prefix = model.slice(0, slash);
  return reflectProviderAliases(prefix) && canonicalProviderName(prefix) === provider ? model.slice(slash + 1) : model;
}
/** Provider error identifiers; matches AWF's identifier-only extraction. */
const ERROR_IDENTIFIER = /^[A-Za-z0-9_.:-]{1,64}$/;
const ENGINE_HARNESSES = new Set(["copilot-cli", "copilot-sdk"]);
const NATIVE_ROUTING_PROVIDERS = new Set(["anthropic", "openai"]);
/** Router model values (`model: router`, `router/<mode>`) that request model routing. */
const ROUTER_MODEL_VALUES = new Set(["router", "router/economy", "router/balanced", "router/robust"]);
const MAX_AI_CREDITS_SOURCES = new Set(["frontmatter", "default"]);
const MAX_AI_CREDITS = /^[1-9][0-9]{0,9}$/;
const MAX_AI_CREDITS_LIMIT = 2147483647;

/** @param {unknown} value @returns {value is Record<string, any>} */
const isObject = value => value !== null && typeof value === "object" && !Array.isArray(value);

/** @param {unknown} value @returns {value is string} */
const isModelIdentifier = value => typeof value === "string" && MODEL_IDENTIFIER.test(value);

/**
 * Whether a model value uses the reserved router namespace (`router` or
 * `router/...`, in any case, with or without parameters).
 * @param {unknown} value
 * @returns {boolean}
 */
function isRouterModelValue(value) {
  if (typeof value !== "string") return false;
  const base = value.trim().split("?")[0].toLowerCase();
  return base === "router" || base.startsWith("router/");
}

/** @param {unknown} value @returns {value is string} */
function isConcreteBaseline(value) {
  return isModelIdentifier(value) && !value.includes("*") && !/(^|\/)(auto$|router(?:\/|$))/i.test(value);
}

/** @param {unknown} value @returns {value is string} */
const isErrorIdentifier = value => typeof value === "string" && ERROR_IDENTIFIER.test(value);

/** @param {unknown} value @returns {value is number} */
const isBudget = value => Number.isSafeInteger(value) && Number(value) >= 1 && Number(value) <= MAX_AI_CREDITS_LIMIT;

/**
 * Copy an identifier list only when every entry is identifier-shaped, so a
 * partially valid policy is unknown rather than silently narrowed.
 * @param {unknown} value
 * @returns {string[] | undefined}
 */
function identifierList(value) {
  return Array.isArray(value) && value.every(isModelIdentifier) ? [...value] : undefined;
}

/**
 * @param {unknown} value
 * @returns {string}
 */
function normalizeEngineHarness(value) {
  return typeof value === "string" && ENGINE_HARNESSES.has(value) ? value : "";
}

/**
 * Validate a snake_case model configuration as written to aw_info.json.
 * Returns undefined when the routing state itself is not recorded.
 * @param {unknown} value
 * @returns {Record<string, any> | undefined}
 */
function sanitizeModelConfig(value) {
  if (!isObject(value) || !isObject(value.routing) || typeof value.routing.enabled !== "boolean") return undefined;
  /** @type {Record<string, any>} */
  const routing = { enabled: value.routing.enabled };
  for (const key of ["goal", "mode"]) {
    if (isModelIdentifier(value.routing[key])) routing[key] = value.routing[key];
  }
  if (ROUTER_MODEL_VALUES.has(value.routing.requested)) routing.requested = value.routing.requested;
  if (NATIVE_ROUTING_PROVIDERS.has(value.routing.provider)) routing.provider = value.routing.provider;
  const allowedModels = identifierList(value.routing.allowed_models);
  if (allowedModels) routing.allowed_models = allowedModels;
  const candidateModels = identifierList(value.routing.candidate_models);
  if (candidateModels) routing.candidate_models = candidateModels;
  /** @type {Record<string, any>} */
  const config = { routing };
  if (isObject(value.models)) {
    const allowed = identifierList(value.models.allowed);
    const blocked = identifierList(value.models.blocked);
    if (allowed && blocked) config.models = { allowed, blocked };
  }
  if (MAX_AI_CREDITS_SOURCES.has(value.max_ai_credits_source)) {
    config.max_ai_credits_source = value.max_ai_credits_source;
    if (isBudget(value.max_ai_credits)) config.max_ai_credits = value.max_ai_credits;
  }
  if (isConcreteBaseline(value.baseline_model)) config.baseline_model = value.baseline_model;
  return config;
}

/**
 * Parse the compiler-wired configuration published by generate_aw_info.
 * The budget is the evaluated literal or repository-default expression.
 * @param {string | undefined} rawConfig GH_AW_INFO_MODEL_CONFIG
 * @param {string | undefined} rawBudget GH_AW_INFO_MAX_AI_CREDITS
 * @param {(message: string) => void} [warn]
 * @returns {Record<string, any> | undefined}
 */
function parseCompiledModelConfig(rawConfig, rawBudget, warn = () => {}) {
  if (!rawConfig) return undefined;
  let parsed;
  try {
    parsed = JSON.parse(rawConfig);
  } catch {
    warn("Ignoring GH_AW_INFO_MODEL_CONFIG: invalid JSON");
    return undefined;
  }
  const budget = typeof rawBudget === "string" ? rawBudget.trim() : "";
  const withBudget = isObject(parsed) && MAX_AI_CREDITS.test(budget) && Number(budget) <= MAX_AI_CREDITS_LIMIT ? { ...parsed, max_ai_credits: Number(budget) } : parsed;
  const config = sanitizeModelConfig(withBudget);
  if (!config) warn("Ignoring GH_AW_INFO_MODEL_CONFIG: routing state is not recorded");
  return config;
}

/**
 * Snapshot the no-routing choice while the selector is live. Only the runner
 * post-step publishes workflow metadata; this is not a launch resolution.
 * @param {Pick<Parameters<typeof import("./awf_model_routing.cjs").selectModelFromAWF>[0],
 *   "engine" | "provider" | "reflectData" | "driver" | "wireApi" | "piModelApi" | "piSupportsMax" |
 *   "supportedEfforts" | "effortOverride" | "env" | "fetchImpl"> & {
 *   runtimeModel?: string, logger: (message: string) => void
 * }} options
 */
async function recordRoutedBaseline(options) {
  const { engine, reflectData, env = process.env, logger } = options;
  if (!BASELINE_ENGINES.has(engine) || env.GH_AW_MODEL_ROUTING !== "1" || (env.GH_AW_PHASE && env.GH_AW_PHASE !== "agent") || env.AWF_REFLECT_ENABLED !== "1" || isModelCatalogDisabled(env)) return;
  const root = env.GH_AW_TMP_DIR || "/tmp/gh-aw";
  const info = readJSON(path.join(root, "aw_info.json"));
  const routing = info?.model_config?.routing;
  const provider = canonicalProviderName(options.provider);
  if (info?.engine_id !== engine || routing?.enabled !== true || canonicalProviderName(routing.provider, "copilot") !== provider) return;

  try {
    // Keep the harness/Actions shim out of pure session readers.
    const { canUseAWFMainModelSelector, parseAutomaticModelSelector, selectModelFromAWF } = require("./awf_model_routing.cjs");
    const { normalizeClaudeModel, normalizeCodexModel } = require("./model_fallback.cjs");
    const aliasMap = loadModelAliasMap({ reflectData, env, envVar: engine === "pi" ? "GH_AW_PI_MODEL_ALIASES" : undefined });
    // Activation displays "agent" for an omitted Claude/Pi model and "auto" for Copilot.
    const configured = String(info.model || "").trim();
    const displayDefault = (engine === "claude" || engine === "pi") && configured === "agent";
    const useDefault = !configured || displayDefault || configured === "auto" || isRouterModelValue(configured);
    const runtimeModel = options.runtimeModel?.trim() || "";
    const model = useDefault ? runtimeModel || (info.model_authored === true ? configured : "") : configured;
    let effective = isRouterModelValue(model) ? "" : model;
    const slash = effective.indexOf("/");
    if (env.GH_AW_LLM_PROVIDER_EXPLICIT === "1" && slash > 0 && canonicalProviderName(effective.slice(0, slash)) !== provider) {
      if (engine === "claude") effective = normalizeClaudeModel(effective, provider, env, { reflectData, logger });
      else if (engine === "codex") effective = normalizeCodexModel(effective, provider, { env, logger });
    }
    const automatic = parseAutomaticModelSelector(effective, { aliasMap, engineProvider: provider });
    let baseline;
    if (automatic) {
      if (!canUseAWFMainModelSelector(reflectData, env) || (automatic.providerPrefix && automatic.providerPrefix !== provider)) return;
      const effortOverride = options.supportedEfforts?.length === 0 ? null : options.effortOverride || automatic.effortOverride;
      const result = await selectModelFromAWF({ ...options, provider, effortOverride, record: false });
      if (result.status !== "selected" || result.selection.selection_source !== "tier_fallback") return;
      baseline = result.selection.wire_model;
    } else {
      const resolved = resolveConfiguredModel({ configuredModel: effective, aliasMap, provider, reflectData, logger });
      if (resolved.provider !== provider) return;
      const modelId = engine === "claude" ? normalizeClaudeModel(resolved.modelId, provider, env, { reflectData, logger }) : resolved.modelId;
      baseline = splitModelIdentifier(modelId).base;
    }
    if (!isConcreteBaseline(baseline) || !buildProviderCatalog({ provider, reflectData }).includes(baseline)) return;
    fs.writeFileSync(path.join(root, BASELINE_FILE), JSON.stringify({ engine, provider, model: baseline }), { flag: "wx" });
    if (reflectData.baseline_pricing === true) await registerBaselinePricing({ provider, model: baseline, fetchImpl: options.fetchImpl, logger });
  } catch {
    logger("warning: no-routing baseline unavailable");
  }
}

/** @param {{provider: string, model: string, fetchImpl?: typeof fetch, logger: (message: string) => void}} options */
async function registerBaselinePricing({ provider, model, fetchImpl = globalThis.fetch, logger }) {
  const { AWF_API_PROXY_REFLECT_URL } = require("./awf_reflect.cjs");
  try {
    const response = await fetchImpl(new URL("/baseline-pricing", AWF_API_PROXY_REFLECT_URL), {
      method: "POST",
      redirect: "error",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ provider, model }),
      signal: AbortSignal.timeout(5000),
    });
    if (response.status !== 204) logger(`warning: no-routing baseline pricing unavailable (HTTP ${response.status})`);
  } catch {
    // Keep the verified model even if AWF cannot quote it. Never echo provider errors into launch diagnostics.
    logger("warning: no-routing baseline pricing unavailable");
  }
}

/**
 * @param {{info: Record<string, any>, resolutions?: any[], startup?: any, reflectData?: any}} options
 * @returns {string | undefined}
 */
function resolveBaselineModel({ info, resolutions = [], startup, reflectData }) {
  const config = info?.model_config;
  if (!isObject(config) || !isObject(config.routing)) return undefined;
  if (config.routing.enabled === true) {
    const provider = canonicalProviderName(config.routing.provider, "copilot");
    if (!BASELINE_ENGINES.has(info.engine_id) || startup?.engine !== info.engine_id || startup.provider !== provider || !isConcreteBaseline(startup.model)) return undefined;
    return buildProviderCatalog({ provider, reflectData }).includes(startup.model) ? startup.model : undefined;
  }
  const recorded = resolutions.find(record => isObject(record) && record.role === "main" && (record.status === "resolved" || record.status === "exact"));
  const selection = info.model_selection;
  const model = recorded ? recorded.resolved_model : selection?.status !== "unavailable" && selection?.resolved_model;
  return isConcreteBaseline(model) ? model : undefined;
}

/** @param {string} file @param {number} [maxBytes] @returns {any} */
function readJSON(file, maxBytes) {
  try {
    const content = maxBytes ? readBoundedRegularFile(file, maxBytes) : fs.readFileSync(file, "utf8");
    return content ? JSON.parse(content) : undefined;
  } catch {
    return undefined;
  }
}

/**
 * Record model_config.baseline_model in aw_info.json after the agent exits.
 * Agent phase only; an unknown baseline is left absent.
 * @param {NodeJS.ProcessEnv} [env]
 * @returns {string | undefined}
 */
function persistModelConfigBaseline(env = process.env) {
  if (env.GH_AW_PHASE && env.GH_AW_PHASE !== "agent") return undefined;
  const root = env.GH_AW_TMP_DIR || "/tmp/gh-aw";
  const file = path.join(root, "aw_info.json");
  const info = readJSON(file);
  if (!isObject(info) || !isObject(info.model_config) || info.model_config.baseline_model !== undefined) return undefined;
  let baseline;
  if (info.model_config.routing?.enabled === true) {
    const startup = readJSON(path.join(root, BASELINE_FILE), 1024);
    if (!startup) return undefined;
    const reflectData = readJSON(path.join(root, "agent/awf-reflect.json")) ?? readJSON(path.join(root, "sandbox/firewall/awf-reflect.json"));
    baseline = resolveBaselineModel({ info, startup, reflectData });
  } else {
    const resolutions = readJSON(path.join(root, "agent/model-resolution.json"));
    baseline = resolveBaselineModel({ info, resolutions: Array.isArray(resolutions) ? resolutions : [] });
  }
  if (!baseline) return undefined;
  info.model_config = { ...info.model_config, baseline_model: baseline };
  try {
    fs.writeFileSync(file, JSON.stringify(info, null, 2));
  } catch (error) {
    throw new Error(`Cannot record baseline model: ${getErrorMessage(error)}`, { cause: error });
  }
  return baseline;
}

/**
 * Project aw_info.model_config as the unified `model.config` payload.
 * A validated admission allowance replaces the configured budget for this run.
 * @param {unknown} value
 * @param {Record<string, any>} [admission] Projected guardrail.admission data
 * @returns {Record<string, any> | undefined}
 */
function projectModelConfig(value, admission) {
  const config = sanitizeModelConfig(value);
  if (!config) return undefined;
  const { allowed_models: allowedModels, candidate_models: candidateModels, ...routing } = config.routing;
  /** @type {Record<string, any>} */
  const data = { routing: { ...routing, ...(allowedModels ? { allowedModels } : {}), ...(candidateModels ? { candidateModels } : {}) } };
  if (config.models) data.models = config.models;
  if (config.max_ai_credits_source) {
    if (admission?.status === "admitted" && isBudget(admission.maxAiCredits)) {
      data.maxAiCredits = admission.maxAiCredits;
      data.maxAiCreditsSource = "admission";
    } else {
      if (config.max_ai_credits !== undefined) data.maxAiCredits = config.max_ai_credits;
      data.maxAiCreditsSource = config.max_ai_credits_source;
    }
  }
  if (config.baseline_model) data.baselineModel = config.baseline_model;
  return data;
}

/** @param {string} pattern @returns {RegExp} */
function globPattern(pattern) {
  return new RegExp(`^${pattern.replace(/[.+?^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*")}$`, "i");
}

/**
 * Whether a compile-time sub-agent declaration can be dynamically bound at launch
 * (`router`, `router/*`, `auto`, wildcard globs, or expanded aliases) rather than
 * statically pinned to a concrete model ID. Experiment-resolved concrete pins keep
 * variant patterns from other branches, so a declaration whose concrete model appears
 * verbatim in `patterns` stays static.
 * @param {Record<string, any>} entry
 * @returns {boolean}
 */
function isDynamicSubAgentDeclaration(entry) {
  const rawModel = typeof entry.model === "string" ? entry.model.trim() : "";
  if (!rawModel) return false;
  if (isRouterModelValue(rawModel)) return true;
  const base = rawModel.split("?")[0].toLowerCase();
  const slash = base.indexOf("/");
  const bareModel = slash > 0 && reflectProviderAliases(base.slice(0, slash)) ? base.slice(slash + 1) : base;
  if (bareModel === "auto" || bareModel.includes("*")) return true;
  if (!Array.isArray(entry.patterns) || entry.patterns.length === 0) return false;
  const hasExactConcretePattern = entry.patterns.some(pattern => {
    if (typeof pattern !== "string" || !pattern.trim() || pattern.includes("*")) return false;
    const p = pattern.trim().toLowerCase();
    const pSlash = p.indexOf("/");
    const pBare = pSlash > 0 && reflectProviderAliases(p.slice(0, pSlash)) ? p.slice(pSlash + 1) : p;
    return p === base || pBare === bareModel;
  });
  return !hasExactConcretePattern;
}

/**
 * Replace dynamically bound declared sub-agents' compile-time model and glob patterns
 * with their concrete resolved provider and model from protected AWF `subagent_selection`
 * records. Only dynamically bound declared roles with unambiguous, provenance-valid
 * protected proxy-written evidence are replaced; static pins, undeclared roles, `main`,
 * malformed records, and conflicting selections fail closed to compile-time declarations.
 * @param {unknown} declarations aw_info.sub_agent_models
 * @param {unknown[]} [protectedSelections] protected firewall.model_routing records
 * @returns {unknown}
 */
function resolveDeclaredSubAgentModels(declarations, protectedSelections) {
  if (!Array.isArray(declarations) || !Array.isArray(protectedSelections) || protectedSelections.length === 0) {
    return declarations;
  }
  /** @type {Map<string, { provider: string, wireModel: string } | null>} */
  const byRole = new Map();
  for (const record of protectedSelections) {
    if (!isObject(record) || record.stage !== "subagent_selection") continue;
    if (!isValidSubAgentRole(record.role)) continue;
    const role = record.role;
    const rawProvider =
      typeof record.selected_provider === "string" && record.selected_provider.trim() ? record.selected_provider : typeof record.selectedProvider === "string" && record.selectedProvider.trim() ? record.selectedProvider : record.provider;
    const provider = typeof rawProvider === "string" ? canonicalProviderName(rawProvider) : "";
    const rawModel = typeof record.wire_model === "string" && record.wire_model.trim() ? record.wire_model.trim() : typeof record.wireModel === "string" && record.wireModel.trim() ? record.wireModel.trim() : "";
    const rawSource = record.selection_source ?? record.selectionSource;
    const validSource = rawSource === "router" || rawSource === "tier_fallback";
    if (!provider || !isValidAWFWireModel(rawModel) || !validSource) {
      byRole.set(role, null);
      continue;
    }
    const bareModel = stripMatchingProviderPrefix(rawModel, provider);
    if (!isValidAWFWireModel(bareModel)) {
      byRole.set(role, null);
      continue;
    }
    const previous = byRole.get(role);
    if (previous === undefined) {
      byRole.set(role, { provider, wireModel: bareModel });
    } else if (previous !== null && (previous.provider !== provider || previous.wireModel.toLowerCase() !== bareModel.toLowerCase())) {
      byRole.set(role, null);
    }
  }
  if (byRole.size === 0) return declarations;
  return declarations.map(entry => {
    if (!isObject(entry) || typeof entry.name !== "string" || !entry.name || !isDynamicSubAgentDeclaration(entry)) return entry;
    const resolved = byRole.get(entry.name);
    if (!resolved) return entry;
    const binding = Object.freeze({ name: entry.name });
    PROTECTED_SUBAGENT_BINDINGS.set(binding, resolved);
    return binding;
  });
}

/**
 * Whether a requested model matches a runner-declared sub-agent model.
 * Matching is deliberately broad so a possible sub-agent is never counted as main.
 * Entries backed by a protected proxy selection match strictly on resolved provider and model.
 * @param {string} requested
 * @param {unknown} provider
 * @param {unknown} declarations aw_info.sub_agent_models
 * @param {boolean} [includeAmbiguous] also match a protected model when the request provider is unknown
 * @returns {boolean}
 */
function matchesDeclaredSubAgent(requested, provider, declarations, includeAmbiguous = false) {
  if (!Array.isArray(declarations) || typeof requested !== "string" || !requested) return false;
  const slash = requested.indexOf("/");
  const explicitProvider = typeof provider === "string" && provider.trim() ? canonicalProviderName(provider) : "";
  const bare = slash > 0 ? requested.slice(slash + 1) : requested;
  const candidates = [requested, bare, `github-copilot/${bare}`, `copilot/${bare}`, ...(typeof provider === "string" ? [`${provider}/${bare}`] : [])].map(value => value.toLowerCase());
  return declarations.some(entry => {
    if (!isObject(entry)) return false;
    const protectedBinding = PROTECTED_SUBAGENT_BINDINGS.get(entry);
    if (protectedBinding) {
      if (explicitProvider ? explicitProvider !== protectedBinding.provider : !includeAmbiguous) return false;
      return stripMatchingProviderPrefix(requested, protectedBinding.provider).toLowerCase() === protectedBinding.wireModel.toLowerCase();
    }
    const patterns = [entry.model, ...(Array.isArray(entry.patterns) ? entry.patterns : [])].filter(value => typeof value === "string" && value);
    return patterns.some(pattern => candidates.some(candidate => globPattern(pattern).test(candidate)));
  });
}

/** @param {unknown} record @returns {boolean} */
const hasModelFallback = record => isObject(record) && (isObject(record.model_fallback) || isObject(record.modelFallback));

/**
 * AWF's per-request routing records by request ID. Conflicting records for one
 * request are ambiguous and map to null.
 * @param {unknown[]} routing firewall.model_routing records
 * @param {{pairEvidence?: boolean}} [options] check the additional fields used to observe and report served pairs
 * @returns {Map<string, Record<string, any> | null>}
 */
function routedRequests(routing, { pairEvidence = false } = {}) {
  /** @type {Map<string, Record<string, any> | null>} */
  const requests = new Map();
  for (const record of routing) {
    if (!isObject(record) || record.stage !== "request" || typeof record.request_id !== "string" || !record.request_id) continue;
    const previous = requests.get(record.request_id);
    const agrees =
      previous &&
      previous.routed === record.routed &&
      previous.requested_model === record.requested_model &&
      canonicalProviderName(previous.provider) === canonicalProviderName(record.provider) &&
      (!pairEvidence || (hasModelFallback(previous) === hasModelFallback(record) && ["provider", "requested_effort", "purpose", "outcome", "status", "error_source"].every(field => (previous[field] ?? null) === (record[field] ?? null))));
    requests.set(record.request_id, previous === undefined || agrees ? record : null);
  }
  return requests;
}

/**
 * Attribute one proxy request from AWF's record of it and the runner-declared
 * sub-agents: `main` ran as selected, `subagent` is a declared sub-agent's model
 * that AWF recorded as deviated, `deviated` ran another model or effort, and
 * anything else, including a missing or conflicting record, is `unattributed`.
 * @param {Record<string, any> | null | undefined} route
 * @param {unknown} provider
 * @param {unknown} subAgentModels aw_info.sub_agent_models
 * @returns {"main" | "subagent" | "deviated" | "unattributed"}
 */
function attributeRequest(route, provider, subAgentModels) {
  const requested = route?.requested_model;
  const requestProvider = route?.provider ?? provider;
  const declared = typeof requested === "string" && matchesDeclaredSubAgent(requested, requestProvider, subAgentModels);
  if (!declared && typeof requested === "string" && matchesDeclaredSubAgent(requested, requestProvider, subAgentModels, true)) return "unattributed";
  if (route?.routed === "deviated") return declared ? "subagent" : "deviated";
  return route?.routed === "as_selected" && !declared ? "main" : "unattributed";
}

/**
 * A usage record contradicts what AWF observed on the incoming request when AWF
 * records per-request model fallback on either record or when their providers disagree.
 * Raw requested-vs-echoed model names are intentionally not compared here because
 * upstream endpoints normalize model IDs differently (such as dot vs hyphen versions).
 * @param {Record<string, any>} route
 * @param {Record<string, any>} usage
 */
function usageConflictsWithRequest(route, usage) {
  if (hasModelFallback(route) || hasModelFallback(usage)) return true;
  if (route.provider && usage.provider && route.provider !== usage.provider) return true;
  return false;
}

/** @param {Record<string, any>} record */
function baselineQuote(record) {
  const { baseline_model: baselineModel, baseline_ai_credits: baselineAic } = record;
  if (!isConcreteBaseline(baselineModel) || !Number.isFinite(baselineAic) || baselineAic < 0 || record.purpose === "routing_classification") return undefined;
  const counts = [record.input_tokens, record.output_tokens, record.cache_read_tokens ?? 0, record.cache_write_tokens ?? 0, record.reasoning_tokens ?? 0];
  if (!counts.every(count => Number.isSafeInteger(count) && count >= 0)) return undefined;
  return { baselineModel, baselineAic };
}

/**
 * Sum AWF's per-response estimates without repricing recorded usage.
 * Attribution uses only proxy-written request records and runner-declared sub-agents:
 * classifier calls (`purpose: routing_classification`) and declared sub-agent requests
 * that AWF recorded as `deviated` are excluded; `as_selected` requests not matching a
 * declared sub-agent are main; anything else is unattributed and keeps the estimate incomplete.
 * Returns undefined unless routing is explicitly enabled.
 * @param {{
 *   config: Record<string, any> | undefined,
 *   subAgentModels?: unknown,
 *   tokenUsage: Record<string, any>[],
 *   routing: Record<string, any>[],
 * }} options
 * @returns {Record<string, any> | undefined}
 */
function estimateBaseline({ config, subAgentModels, tokenUsage, routing }) {
  if (config?.routing?.enabled !== true) return undefined;
  const baseline = config.baselineModel;
  const provider = canonicalProviderName(config.routing.provider, "copilot");
  const requests = routedRequests(routing);
  /** @type {Map<string, number | undefined>} */
  const main = new Map();
  const unattributed = new Set();
  let missingIds = 0;
  for (const record of tokenUsage) {
    if (!isObject(record) || record.purpose === "routing_classification") continue;
    const id = record.request_id;
    if (typeof id !== "string" || !id.trim()) {
      missingIds++;
      continue;
    }
    const route = requests.get(id);
    const role = attributeRequest(route, record.provider, subAgentModels);
    if (role === "subagent") continue;
    if (role !== "main") {
      unattributed.add(id);
      continue;
    }
    const quote = baselineQuote(record);
    const matches = quote && quote.baselineModel === baseline && canonicalProviderName(record.provider) === provider && canonicalProviderName(route?.provider) === provider;
    const credits = matches ? quote.baselineAic : undefined;
    // Replicas count once. Disagreement, including a missing quote, cannot be resolved by log order.
    main.set(id, main.has(id) && main.get(id) !== credits ? undefined : credits);
  }
  let aic = 0;
  let pricedRequests = 0;
  for (const credits of main.values()) {
    if (credits === undefined) continue;
    aic += credits;
    pricedRequests++;
  }
  const mainRequests = main.size;
  const unpricedRequests = mainRequests - pricedRequests;
  const unattributedRequests = missingIds + unattributed.size;
  return {
    estimated: true,
    ...(baseline ? { baselineModel: baseline } : {}),
    ...(pricedRequests > 0 ? { aic: Number(aic.toFixed(6)) } : {}),
    mainRequests,
    pricedRequests,
    unpricedRequests,
    unattributedRequests,
    complete: Boolean(baseline) && mainRequests > 0 && unpricedRequests === 0 && unattributedRequests === 0,
  };
}

module.exports = {
  ERROR_IDENTIFIER,
  isErrorIdentifier,
  isModelIdentifier,
  normalizeEngineHarness,
  sanitizeModelConfig,
  parseCompiledModelConfig,
  isRouterModelValue,
  ROUTER_MODEL_VALUES,
  recordRoutedBaseline,
  resolveBaselineModel,
  persistModelConfigBaseline,
  projectModelConfig,
  isValidSubAgentRole,
  resolveDeclaredSubAgentModels,
  matchesDeclaredSubAgent,
  routedRequests,
  attributeRequest,
  hasModelFallback,
  usageConflictsWithRequest,
  baselineQuote,
  estimateBaseline,
};
