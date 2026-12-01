// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { ROUTING_REASONING_EFFORTS, canUseAWFMainModelSelector, getAWFSelectorConstraints, parseAutomaticModelSelector, selectModelFromAWF } = require("./awf_model_routing.cjs");
const {
  canonicalModelProvider,
  filterAutomaticallySelectable,
  isModelCatalogDisabled,
  loadBuiltinModelAliases,
  ModelAliasResolutionError,
  recordModelResolution,
  resolveConfiguredModel,
  splitModelIdentifier,
} = require("./resolve_model_alias.cjs");
const { writeSecureOutput } = require("./convert_gateway_config_shared.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { piSupportsMaxThinkingLevel, verifyPiThinkingEffort } = require("./pi_runtime.cjs");
const { readMarkdownMetadata } = require("./markdown_metadata.cjs");
const { extractFrontmatterAndBody } = require("./frontmatter_hash_pure.cjs");

const RESERVED_SUBAGENT_NAME = "main";
const MAX_SELECTOR_CANDIDATES = 64;

/** @typedef {Parameters<typeof selectModelFromAWF>[0]} PiSelectorRequest */
/** @typedef {Extract<Awaited<ReturnType<typeof selectModelFromAWF>>, {status: "selected"}>} PiSelectorResult */
/** @typedef {ReturnType<typeof readPiSubagents>[number] & {requested: string}} RequestedPiSubagent */
/** @typedef {ReturnType<typeof applyPiSubagentSelection>} AutomaticPiSubagent */
/** @typedef {RequestedPiSubagent & {modelId: string, model: string, thinking?: string, selectedEndpoint?: undefined}} FixedPiSubagent */

/** @param {string} provider */
function aliasProvider(provider) {
  return { github: "copilot", "github-copilot": "copilot", codex: "openai", gemini: "google" }[provider] || provider;
}

/** @param {string} agentDir */
function readPiSubagents(agentDir) {
  const dir = path.join(agentDir, "agents");
  if (!fs.existsSync(dir)) return [];
  const names = new Set();
  try {
    return fs
      .readdirSync(dir, { withFileTypes: true })
      .filter(entry => entry.isFile() && entry.name.endsWith(".md"))
      .map(entry => {
        const content = fs.readFileSync(path.join(dir, entry.name), "utf8");
        const frontmatter = readMarkdownMetadata("agent", content).value;
        const { markdown: body } = extractFrontmatterAndBody(content);
        const filenameName = entry.name.replace(/(?:\.agent)?\.md$/, "");
        const name = frontmatter.name ?? filenameName;
        if (typeof name !== "string" || !/^[a-z][a-z0-9_-]*$/.test(name) || names.has(name)) throw new Error(`Invalid or duplicate Pi sub-agent name in ${entry.name}`);
        if (name === RESERVED_SUBAGENT_NAME) throw new Error(`Pi sub-agent name "${RESERVED_SUBAGENT_NAME}" is reserved for the main agent's model resolution record`);
        if (name !== filenameName) throw new Error(`Pi sub-agent "${name}" name must match its agent filename`);
        names.add(name);
        if (frontmatter.model !== undefined && (typeof frontmatter.model !== "string" || !frontmatter.model.trim())) throw new Error(`Pi sub-agent "${name}" model must be a non-empty string`);
        const tools = typeof frontmatter.tools === "string" ? frontmatter.tools.split(",").map(tool => tool.trim()) : frontmatter.tools;
        if (tools !== undefined && (!Array.isArray(tools) || tools.some(tool => typeof tool !== "string" || !/^[a-zA-Z0-9_*-]+$/.test(tool)))) throw new Error(`Pi sub-agent "${name}" tools must be a list of tool names`);
        return { name, prompt: body, declaredModel: frontmatter.model, tools };
      });
  } catch (error) {
    throw new Error(`Cannot read Pi sub-agent definitions: ${getErrorMessage(error)}`, { cause: error });
  }
}

/** @param {RequestedPiSubagent} agent @param {PiSelectorResult} result */
function applyPiSubagentSelection(agent, result) {
  const { wire_model: modelId, endpoint, effort } = result.selection;
  verifyPiThinkingEffort(effort);
  return { ...agent, modelId, model: `aw-gateway/${modelId}`, selectedEndpoint: endpoint, selectedEffort: effort, thinking: result.mappedEffort || "off" };
}

/** @param {PiSelectorRequest} request */
function deferPiSelectorRecord(request) {
  /** @type {Parameters<typeof recordModelResolution>[0] | undefined} */
  let outcome;
  return {
    request,
    /** @param {string[]} [candidateModels] */
    select(candidateModels) {
      outcome = undefined;
      return selectModelFromAWF({
        ...request,
        candidateModels,
        record: record => {
          outcome = record;
        },
      });
    },
    /** @param {"resolved"|"failed"} status */
    publish(status) {
      if (outcome?.status === status) recordModelResolution(outcome, request.env);
    },
  };
}

/**
 * @param {AutomaticPiSubagent} initial
 * @param {ReturnType<typeof deferPiSelectorRecord>} selector
 * @param {(agent: AutomaticPiSubagent) => string|null} accept
 * @param {() => Promise<any>} retryCatalogue
 */
async function reselectConflictingPiSubagent(initial, selector, accept, retryCatalogue) {
  const firstConflict = accept(initial);
  if (!firstConflict) return initial;

  const { request } = selector;
  const { provider, endpoints } = getAWFSelectorConstraints(request);
  const reflect = filterAutomaticallySelectable(await retryCatalogue());
  const providerKey = canonicalModelProvider(provider);
  const rejectedId = initial.modelId.toLowerCase();
  /** @type {Map<string, string>} */
  const candidates = new Map();
  for (const endpoint of Array.isArray(reflect?.endpoints) ? reflect.endpoints : []) {
    if (endpoint?.configured !== true || canonicalModelProvider(endpoint.provider) !== providerKey || !Array.isArray(endpoint.models)) continue;
    for (const model of endpoint.models) {
      if (typeof model !== "string") continue;
      const id = model.trim();
      const key = id.toLowerCase();
      // These are wire IDs from this provider, not the provider-qualified alias catalogue.
      if (id && id.length <= 128 && !/[\s*?]/.test(id) && !id.includes("${{") && key !== rejectedId && !candidates.has(key)) candidates.set(key, id);
    }
  }
  let remaining = [...candidates.values()];
  let conflict = firstConflict;
  while (remaining.length > 0) {
    // AWF accepts at most 64 candidate patterns. Each retry removes a rejected model
    // or an entire batch with no eligible candidate, never widening the other constraints.
    const candidateModels = remaining.slice(0, MAX_SELECTOR_CANDIDATES);
    request.logger?.(`${conflict}; trying another model through AWF`);
    let result;
    try {
      result = await selector.select(candidateModels);
    } catch (error) {
      if (!(error instanceof ModelAliasResolutionError) || error.reason !== "no_eligible_candidate") {
        throw new Error(`${firstConflict}; AWF reselection failed: ${getErrorMessage(error)}`, { cause: error });
      }
      remaining = remaining.slice(candidateModels.length);
      continue;
    }
    if (
      result.status !== "selected" ||
      result.selection.provider !== provider ||
      !candidateModels.some(id => id.toLowerCase() === result.selection.wire_model.toLowerCase()) ||
      !endpoints.includes(result.selection.endpoint) ||
      (request.effortOverride && result.selection.effort !== request.effortOverride)
    ) {
      throw new Error(`${firstConflict}; AWF reselection returned a result outside the child selector constraints`);
    }
    const agent = applyPiSubagentSelection(initial, result);
    const retryConflict = accept(agent);
    if (!retryConflict) return agent;
    conflict = retryConflict;
    remaining = remaining.filter(id => id.toLowerCase() !== agent.modelId.toLowerCase());
  }
  throw new Error(firstConflict);
}

/**
 * Resolve each sub-agent's model with the shared "resolve configured model" step,
 * limited to the parent's provider. When a sub-agent explicitly declares unshadowed `auto`
 * on sandboxed AWF v0.29.22+ with the catalogue enabled, calls AWF's `POST /select-model`
 * helper and forwards AWF's selected endpoint and thinking effort.
 * Sub-agents that omit `model` inherit `parentModel` with zero selector calls.
 * Pass `reflectData` (the live /reflect catalogue) or an explicit `catalog`; without
 * either, aliases fail with catalog_unavailable. Set `noCatalog` when no catalogue can
 * exist (AWF disabled) so bundled model ids pass through. When `GH_AW_MODEL_CATALOG=false`
 * (`engine.model-catalog: false`), declared and inherited models are used verbatim; the
 * parent-provider restriction still applies.
 *
 * @param {{
 *   agentDir: string,
 *   sdk: any,
 *   provider: string,
 *   catalog?: string[],
 *   reflectData?: any,
 *   noCatalog?: boolean,
 *   gateway: boolean,
 *   parentModel: string,
 *   piModelApi?: string,
 *   piSupportsMax?: boolean,
 *   fetchSelectModel?: typeof fetch,
 *   refetchReflectData?: () => Promise<any>,
 *   acceptGatewaySelection?: (selected: AutomaticPiSubagent, fixed: FixedPiSubagent[]) => string|null,
 *   logger?: (message: string) => void,
 *   env?: NodeJS.ProcessEnv,
 * }} options
 */
async function preparePiSubagents(options) {
  const { agentDir, provider, catalog, reflectData, noCatalog, gateway, parentModel, logger = () => {}, env = process.env } = options;
  let aliases;
  try {
    aliases = JSON.parse(env.GH_AW_PI_MODEL_ALIASES || "{}");
  } catch (error) {
    throw new Error("Cannot parse Pi sub-agent model aliases", { cause: error });
  }
  if (!aliases || typeof aliases !== "object" || Array.isArray(aliases)) throw new Error("Pi sub-agent model aliases must be an object");
  // GH_AW_PI_MODEL_ALIASES carries only workflow-defined and imported aliases; built-ins ship with the setup action.
  // With engine.model-catalog: false, models are used verbatim: no alias or catalogue lookup.
  const catalogDisabled = isModelCatalogDisabled(env);
  aliases = catalogDisabled ? null : { ...loadBuiltinModelAliases(), ...aliases };
  const scopedProvider = aliasProvider(provider);
  const canSelectFromAWF = Boolean(gateway && !noCatalog && canUseAWFMainModelSelector(reflectData, env));
  let piSupportsMax = options.piSupportsMax;
  /** @type {(AutomaticPiSubagent|FixedPiSubagent)[]} */
  const agents = [];
  /** @type {{index: number, agent: AutomaticPiSubagent, selector: ReturnType<typeof deferPiSelectorRecord>}[]} */
  const automatic = [];
  for (const agent of readPiSubagents(agentDir)) {
    const requested = agent.declaredModel || parentModel;
    const { base, params } = splitModelIdentifier(requested);
    if (!base || /[\s*$[\]]/.test(base)) throw new Error(`Pi sub-agent "${agent.name}" model must be a literal model or alias`);
    const slash = base.indexOf("/");
    // Restrict resolution to the parent's provisioned provider, never another credential route.
    if (slash >= 0 && aliasProvider(base.slice(0, slash)) !== scopedProvider) throw new Error(`Pi sub-agent "${agent.name}" model "${requested}" uses a different provider than ${provider}`);

    const autoMatch = agent.declaredModel && !catalogDisabled ? parseAutomaticModelSelector(requested, { aliasMap: aliases, engineProvider: scopedProvider }) : null;
    if (autoMatch && canSelectFromAWF) {
      if ([...params.keys()].some(key => key !== "effort")) throw new Error(`Pi sub-agent "${agent.name}" supports only the effort model parameter`);
      const declaredEffort = params.get("effort");
      if (declaredEffort && !ROUTING_REASONING_EFFORTS.includes(declaredEffort)) throw new Error(`Pi sub-agent "${agent.name}" has unsupported thinking effort "${declaredEffort}"`);
      verifyPiThinkingEffort(declaredEffort);
      piSupportsMax ??= piSupportsMaxThinkingLevel(env.GH_AW_PI_COMMAND || "pi");
      const selector = deferPiSelectorRecord({
        engine: "pi",
        role: agent.name,
        provider: autoMatch.providerPrefix || scopedProvider,
        piModelApi: options.piModelApi,
        piSupportsMax,
        effortOverride: autoMatch.effortOverride,
        configuredModel: requested,
        reflectData,
        env,
        logger,
        fetchImpl: options.fetchSelectModel,
      });
      let selected;
      try {
        selected = await selector.select();
      } catch (error) {
        selector.publish("failed");
        if (error instanceof ModelAliasResolutionError) {
          error.message = `Pi sub-agent "${agent.name}" model "${requested}" did not resolve on ${provider}: ${error.message}`;
        }
        throw error;
      }
      if (selected.status === "selected") {
        const prepared = applyPiSubagentSelection({ ...agent, requested }, selected);
        automatic.push({ index: agents.length, agent: prepared, selector });
        agents.push(prepared);
        continue;
      }
    }

    let resolution;
    try {
      resolution = resolveConfiguredModel({ configuredModel: requested, aliasMap: aliases, reflectData, catalog, noCatalog, provider: scopedProvider, logger });
    } catch (error) {
      if (!(error instanceof ModelAliasResolutionError)) throw error;
      recordModelResolution({ engine: "pi", role: agent.name, configured_model: requested, resolved_model: null, provider: error.provider || null, status: "failed", cause: error.reason }, env);
      error.message = `Pi sub-agent "${agent.name}" model alias "${requested}" did not resolve on ${provider}: ${error.message}`;
      throw error;
    }
    const resolved = resolution.modelId;
    const selected = splitModelIdentifier(resolved);
    const modelId = selected.base.includes("/") ? selected.base.slice(selected.base.indexOf("/") + 1) : selected.base;
    const effort = selected.params.get("effort") || params.get("effort");
    if ([...selected.params.keys(), ...params.keys()].some(key => key !== "effort")) throw new Error(`Pi sub-agent "${agent.name}" supports only the effort model parameter`);
    if (effort && !ROUTING_REASONING_EFFORTS.includes(effort)) throw new Error(`Pi sub-agent "${agent.name}" has unsupported thinking effort "${effort}"`);
    verifyPiThinkingEffort(effort);
    logger(`sub-agent ${agent.name}: requested=${requested} resolved=${provider}/${modelId}`);
    recordModelResolution({ engine: "pi", role: agent.name, configured_model: requested, resolved_model: modelId, provider: resolution.provider || null, status: resolution.status, cause: null }, env);
    agents.push({ ...agent, requested, modelId, model: `${gateway ? "aw-gateway" : provider}/${modelId}`, ...(effort ? { thinking: effort === "none" ? "off" : effort } : {}) });
  }
  const accept = options.acceptGatewaySelection;
  const fixed = agents.filter(agent => agent.selectedEndpoint === undefined);
  let refreshedCatalogue;
  const retryCatalogue = async () => {
    if (reflectData?.models_fetch_complete === true || !options.refetchReflectData) return reflectData;
    // The first selector call may have waited for discovery after the initial /reflect snapshot.
    refreshedCatalogue ??= options.refetchReflectData();
    return (await refreshedCatalogue) ?? reflectData;
  };
  // Decide whether an initial choice can share a pin using fresh capability data, not a stale Pi fallback.
  if (accept && automatic.some(({ agent }) => fixed.some(pin => pin.declaredModel && pin.modelId === agent.modelId))) {
    await retryCatalogue();
  }
  for (const { index, agent, selector } of automatic) {
    let selected;
    try {
      selected = accept ? await reselectConflictingPiSubagent(agent, selector, candidate => accept(candidate, fixed), retryCatalogue) : agent;
    } catch (error) {
      selector.publish("failed");
      throw error;
    }
    agents[index] = selected;
    logger(`sub-agent ${selected.name}: requested=${selected.requested} resolved=${provider}/${selected.modelId} endpoint=${selected.selectedEndpoint} effort=${selected.selectedEffort || "(unset)"}`);
  }
  writeSecureOutput(path.join(agentDir, "subagents.json"), JSON.stringify(agents, null, 2));
  for (const { selector } of automatic) selector.publish("resolved");
  return agents;
}

module.exports = { readPiSubagents, preparePiSubagents, aliasProvider };
