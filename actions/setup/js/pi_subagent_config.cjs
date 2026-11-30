// @ts-check
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { ROUTING_REASONING_EFFORTS, canUseAWFMainModelSelector, parseAutomaticModelSelector, selectModelFromAWF } = require("./awf_model_routing.cjs");
const { isModelCatalogDisabled, loadBuiltinModelAliases, ModelAliasResolutionError, recordModelResolution, resolveConfiguredModel, splitModelIdentifier } = require("./resolve_model_alias.cjs");
const { writeSecureOutput } = require("./convert_gateway_config_shared.cjs");
const { getErrorMessage } = require("./error_helpers.cjs");
const { piSupportsMaxThinkingLevel, verifyPiThinkingEffort } = require("./pi_runtime.cjs");
const { readMarkdownMetadata } = require("./markdown_metadata.cjs");
const { extractFrontmatterAndBody } = require("./frontmatter_hash_pure.cjs");

const RESERVED_SUBAGENT_NAME = "main";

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
  const agents = [];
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
      let selected;
      try {
        selected = await selectModelFromAWF({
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
      } catch (error) {
        if (error instanceof ModelAliasResolutionError) {
          error.message = `Pi sub-agent "${agent.name}" model "${requested}" did not resolve on ${provider}: ${error.message}`;
        }
        throw error;
      }
      if (selected.status === "selected") {
        const modelId = selected.selection.wire_model;
        const thinking = selected.mappedEffort || "off";
        verifyPiThinkingEffort(selected.selection.effort);
        logger(`sub-agent ${agent.name}: requested=${requested} resolved=${provider}/${modelId} endpoint=${selected.selection.endpoint} effort=${selected.selection.effort || "(unset)"}`);
        agents.push({
          ...agent,
          requested,
          modelId,
          model: `aw-gateway/${modelId}`,
          selectedEndpoint: selected.selection.endpoint,
          selectedEffort: selected.selection.effort,
          thinking,
        });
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
  writeSecureOutput(path.join(agentDir, "subagents.json"), JSON.stringify(agents, null, 2));
  return agents;
}

module.exports = { readPiSubagents, preparePiSubagents, aliasProvider };
