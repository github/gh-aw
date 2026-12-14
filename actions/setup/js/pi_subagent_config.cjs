// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { canonicalProviderName } = require("./awf_reflect.cjs");
const { RESERVED_SUBAGENT_NAME, ROUTING_REASONING_EFFORTS, canUseAWFMainModelSelector, getAWFSelectorConstraints, isReservedRouterModelName, selectSubagentModelFromAWF } = require("./awf_model_routing.cjs");
const { filterAutomaticallySelectable, isModelCatalogDisabled, loadBuiltinModelAliases, ModelAliasResolutionError, recordModelResolution, resolveConfiguredModel, splitModelIdentifier } = require("./resolve_model_alias.cjs");
const { writeSecureOutput } = require("./convert_gateway_config_shared.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { piSupportsMaxThinkingLevel, verifyPiThinkingEffort } = require("./pi_runtime.cjs");
const { readMarkdownMetadata } = require("./markdown_metadata.cjs");
const { extractFrontmatterAndBody } = require("./frontmatter_hash_pure.cjs");

const MAX_SELECTOR_CANDIDATES = 64;

/** @typedef {import("./awf_model_routing.cjs").SelectedAWFModel} PiSelectorResult */
/** @typedef {import("./awf_model_routing.cjs").SubagentAWFSelectionHandle} PiSubagentSelector */
/** @typedef {ReturnType<typeof readPiSubagents>[number] & {requested: string}} RequestedPiSubagent */
/** @typedef {ReturnType<typeof applyPiSubagentSelection>} AutomaticPiSubagent */
/** @typedef {RequestedPiSubagent & {modelId: string, model: string, thinking?: string, selectedEndpoint?: undefined}} FixedPiSubagent */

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

/**
 * @param {AutomaticPiSubagent} initial
 * @param {PiSubagentSelector} selector
 * @param {(agent: AutomaticPiSubagent) => string|null} accept
 * @param {() => Promise<any>} retryCatalogue
 */
async function reselectConflictingPiSubagent(initial, selector, accept, retryCatalogue) {
  const firstConflict = accept(initial);
  if (!firstConflict) return initial;
  if (selector.auto.isRouter || selector.request.sendRole) {
    // Reselecting a role bound to router-backed POST /select-model would write
    // conflicting protected subagent_selection attribution records.
    throw new Error(`${firstConflict}; cannot reselect a router-backed Pi sub-agent. Pin a compatible model for this role.`);
  }

  const { request } = selector;
  const { provider } = getAWFSelectorConstraints(request);
  let refreshed;
  try {
    refreshed = await retryCatalogue();
  } catch (error) {
    throw new Error(`${firstConflict}; AWF catalogue refresh failed: ${getErrorMessage(error)}`, {
      cause: new ModelAliasResolutionError(request.configuredModel || "auto", "catalog_unavailable", { provider }),
    });
  }
  const reflect = filterAutomaticallySelectable(refreshed);
  const providerKey = canonicalProviderName(provider);
  const rejectedId = initial.modelId.toLowerCase();
  /** @type {Map<string, string>} */
  const candidates = new Map();
  for (const endpoint of Array.isArray(reflect?.endpoints) ? reflect.endpoints : []) {
    if (endpoint?.configured !== true || canonicalProviderName(endpoint.provider) !== providerKey || !Array.isArray(endpoint.models)) continue;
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
      result = await selector.select({ candidateModels });
    } catch (error) {
      if (!(error instanceof ModelAliasResolutionError) || error.reason !== "no_eligible_candidate" || error.rejectedSelection) {
        throw new Error(`${firstConflict}; AWF reselection failed: ${getErrorMessage(error)}`, { cause: error });
      }
      remaining = remaining.slice(candidateModels.length);
      continue;
    }
    if (result.status !== "selected") {
      throw new Error(`${firstConflict}; AWF reselection returned ${result.status}`, {
        cause: new ModelAliasResolutionError(request.configuredModel || "auto", "catalog_unavailable", { provider }),
      });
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
  const scopedProvider = canonicalProviderName(provider);
  const canSelectFromAWF = Boolean(gateway && !noCatalog && canUseAWFMainModelSelector(reflectData, env));
  let piSupportsMax = options.piSupportsMax;
  /** @type {(AutomaticPiSubagent|FixedPiSubagent)[]} */
  const agents = [];
  /** @type {{index: number, agent: AutomaticPiSubagent, selector: PiSubagentSelector}[]} */
  const automatic = [];
  for (const agent of readPiSubagents(agentDir)) {
    const requested = agent.declaredModel || parentModel;
    const { base, params } = splitModelIdentifier(requested);
    if (!base || /[\s*$[\]]/.test(base)) throw new Error(`Pi sub-agent "${agent.name}" model must be a literal model or alias`);
    if (agent.declaredModel && (!catalogDisabled || isReservedRouterModelName(agent.declaredModel))) {
      let selected;
      try {
        selected = await selectSubagentModelFromAWF({
          engine: "pi",
          role: agent.name,
          configuredModel: requested,
          provider: scopedProvider,
          aliasMap: aliases,
          reflectData,
          enabled: canSelectFromAWF && !catalogDisabled,
          env,
          logger,
          fetchImpl: options.fetchSelectModel,
          buildRequest: () => {
            if ([...params.keys()].some(key => key !== "effort")) throw new Error(`Pi sub-agent "${agent.name}" supports only the effort model parameter`);
            const declaredEffort = params.get("effort");
            if (declaredEffort && !ROUTING_REASONING_EFFORTS.includes(declaredEffort)) throw new Error(`Pi sub-agent "${agent.name}" has unsupported thinking effort "${declaredEffort}"`);
            verifyPiThinkingEffort(declaredEffort);
            piSupportsMax ??= piSupportsMaxThinkingLevel(env.GH_AW_PI_COMMAND || "pi");
            return {
              piModelApi: options.piModelApi,
              piSupportsMax,
            };
          },
        });
      } catch (error) {
        if (error instanceof ModelAliasResolutionError) {
          error.message = `Pi sub-agent "${agent.name}" model "${requested}" did not resolve on ${provider}: ${error.message}`;
        }
        throw error;
      }
      if (selected.status === "selected") {
        const prepared = applyPiSubagentSelection({ ...agent, requested }, selected);
        automatic.push({ index: agents.length, agent: prepared, selector: selected });
        agents.push(prepared);
        continue;
      }
    }

    const slash = base.indexOf("/");
    // Restrict resolution to the parent's provisioned provider, never another credential route.
    if (slash >= 0 && canonicalProviderName(base.slice(0, slash)) !== scopedProvider) throw new Error(`Pi sub-agent "${agent.name}" model "${requested}" uses a different provider than ${provider}`);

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
      if (!selector.publish("failed")) {
        const cause = error instanceof ModelAliasResolutionError ? error.reason : error instanceof Error && error.cause instanceof ModelAliasResolutionError ? error.cause.reason : "no_eligible_candidate";
        selector.recordFailure(cause);
      }
      throw error;
    }
    agents[index] = selected;
    logger(`sub-agent ${selected.name}: requested=${selected.requested} resolved=${provider}/${selected.modelId} endpoint=${selected.selectedEndpoint} effort=${selected.selectedEffort || "(unset)"}`);
  }
  writeSecureOutput(path.join(agentDir, "subagents.json"), JSON.stringify(agents, null, 2));
  for (const { selector } of automatic) selector.publish("resolved");
  return agents;
}

module.exports = { readPiSubagents, preparePiSubagents };
