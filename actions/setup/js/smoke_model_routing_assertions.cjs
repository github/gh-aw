// @ts-check
"use strict";

const { iterateJsonlEvents } = require("./jsonl_helpers.cjs");
/**
 * Deterministic model-routing smoke assertions.
 *
 * Smoke workflows call this from a `post-steps` github-script step. Every check
 * reads runner- and proxy-written evidence (the unified session and the
 * api-proxy token-usage log), never the agent's own reply or the agent-writable
 * `agent/awf-routing-outcome.json` (`model_routing.outcome`).
 *
 * Request attribution follows what AWF records: a token-usage record with
 * `purpose: "routing_classification"` is the classifier; every other record is
 * agent traffic (AWF writes no `purpose` for agent requests, and `x_initiator`
 * is only the billing class). Agent traffic is attributed to a declared
 * sub-agent when the session correlates it (request IDs on `subagent.*` events,
 * or sub-agent IDs on proxy records); otherwise by model: requests on a static
 * sub-agent's declared model, or a routed sub-agent's protected
 * `subagent_selection` wire model when disjoint from `allowedModels`, belong to
 * that sub-agent, and all other agent traffic belongs to the main agent. Static
 * sub-agent models must therefore be distinct from each other and disjoint from
 * `allowedModels`; dynamically routed sub-agents (`routed: true`) resolve their
 * concrete model from protected proxy `subagent_selection` records and rely on
 * session correlation when their selected model overlaps the main agent's.
 *
 * Check IDs:
 * - C1 configuration: static sub-agent models are distinct and not in
 *   allowed-models; routed sub-agent expectations have valid options
 * - E1 agent execution outcome; E2 evidence files present and parseable
 * - R1 routing selected (and selection provenance matches
 *   `expectedSelectionSource`, `expectedFallbackReason`, and
 *   `expectedFallbackTier` from `usage/aw_session.jsonl` when configured;
 *   omitted `expectedSelectionSource` allows absent `selectionSource` on older
 *   AWF releases while failing if present and not `"router"`); R2 classifier
 *   call count matches `expectedClassifierRequests` (defaults to `1` plus the
 *   number of routed sub-agents expecting startup classification); R3
 *   main-agent traffic on the selected model and a supported endpoint; R4
 *   main-agent requests exist and use only allowed models
 * - M1 main-agent requests exist and use the expected endpoint (when configured)
 * - P1 the selection record's requested mode (`objective.mode`) equals the
 *   configured mode, its recommended profile (`mode`) is economy, balanced or
 *   robust, and its selected effort is one of the selected model's /reflect
 *   `supported_reasoning_efforts`, or null when that list is empty (when
 *   configured). The recommended profile and selected effort are also printed
 *   as info; they vary between runs and are never pass/fail on their own.
 * - H2 coverage effort (only when `expectSelectedEffort` is set): the proxy
 *   selection record's selected effort equals the expected effort, so a run
 *   that routed to a different effort is not mistaken for coverage of it.
 * - H3 applied effort (only when `expectRequestedEffortMatchesSelection` is
 *   true): every main-agent `firewall.model_routing` `stage: "request"` event
 *   written by the firewall has `requestedEffort` (the effort AWF read from the
 *   forwarded request body) equal to the selection record's `selectedEffort`.
 *   Classifier requests (`purpose: "routing_classification"`) and requests on
 *   a declared sub-agent model are excluded; fails when no main-agent request
 *   events exist.
 * - S1 sub-agent ran exactly once; S2 completed without failing; S3 status 200 on
 *   the declared (or router-selected) model and allowed/supported endpoint; S4
 *   events carry the declared agent name (when configured); S5 (routed
 *   sub-agents only) `model.resolution` (`status: "resolved"`, expected
 *   `selection_source`, optional `configured_model`), matching protected
 *   firewall `subagent_selection` record, and startup `subagent_classification`
 *   record (when expected)
 * - T1–T4 AWF AI-credit steering (only when `steering` is configured):
 *   T1 the main agent was steered: an `ai_credit` 80% notice on a 200 response
 *   in token-usage.jsonl, or an `ai_credit` `little_left` `steering_delivery`
 *   on a 2xx response (AWF can send it before 80% on a small budget, and the
 *   agent may then stop before 80%); every legacy `steering` record matches
 *   the session `firewall.token_usage` event with the same request ID, the
 *   chosen `little_left` delivery matches that event's `steeringDelivery` on
 *   `type`, `trigger`, `threshold`, `conversation` and `first` (nulls compare
 *   as nulls; a missing field is a mismatch), and no `subagent.started` events
 *   (the main agent received it);
 *   T2 each `(type, threshold)` legacy `steering` record at most once,
 *   thresholds in {80, 90, 95, 99}, and each `ai_credit` notice's pre-request
 *   total at or above that share of the budget (order is not checked: AWF
 *   sends the highest pending threshold first); zero threshold notices are
 *   allowed only when T1 passed on a `little_left` delivery, every 2xx
 *   main-agent request carries numeric `ai_credits_total` and
 *   `ai_credits_this_response` (otherwise the exception cannot be verified;
 *   non-2xx requests never reached the model and are ignored), and no 2xx
 *   main-agent request started (`ai_credits_total - ai_credits_this_response`)
 *   at or above 80% of the budget, because AWF ranks `little_left` just above
 *   the highest threshold already crossed and still sends the 80% notice on
 *   the next request (a non-2xx request never delivers it, AWF keeps it
 *   pending, so a later 2xx request also started past 80% and is caught);
 *   both zero-notice checks ignore requests AWF never steers (AWF
 *   `isSteeringExcluded`: paths ending in `/decisions`, token-counting routes
 *   `/count_tokens`, `/count-tokens`, `/input_tokens` and `:countTokens`,
 *   optionally followed by `:rawPredict` or `:streamRawPredict`, and
 *   `/responses/compact`);
 *   T3 the final `ai_credits_total` is below the budget, no
 *   `ai_credits_limit_exceeded` routing failure, and agent execution
 *   succeeded; T4 every other check passed
 *
 * - N1–N3 native provider routing (only when `nativeProvider` is `anthropic` or
 *   `openai`; Copilot smokes never set it): N1 the selection record's
 *   `provider` and `selected_provider` are the native provider, its exact
 *   `wire_model` is in allowed-models (no Copilot normalization) and
 *   `selected_model` is `<provider>/<wire_model>`, with a non-null selected
 *   effort; N2 every main-agent token-usage record and firewall
 *   `stage: "request"` event is on the native provider and the selected wire
 *   model; N3 /reflect has a configured endpoint for the native provider that
 *   lists the wire model with complete routing metadata. With `nativeProvider`,
 *   R3 and P1 read /reflect metadata from that provider's endpoint only, and
 *   protocol names (`messages`, `responses`, `chat_completions`) map to paths.
 * - U1–U3 unified-session contract. `main` runs them only when the smoke opts
 *   in; `sessionContractMain` always runs E2 and U1–U3 alone for unrouted
 *   smokes. Session-contract fields:
 *   - `expectModelInventory: true` opts in and enables U2
 *   - `copilotInventory: true` opts in, enables U2 and also requires a
 *     configured `copilot` endpoint with models
 *   - with `expectModelInventory`, `nativeProvider` makes U2 require a
 *     configured endpoint for that provider with models
 *   - `resolutionRoles` (any array, including `[]`) opts in and lists the
 *     roles U3 requires; `[]` requires none
 *   `false` or omitted booleans and an omitted `resolutionRoles` do not opt
 *   in, so a smoke that sets only `false` values runs no U checks in `main`.
 *   U1 no `session.collection_warning` events; U2 exactly one
 *   agent-phase `model.inventory`, and with `copilotInventory` its `copilot`
 *   endpoint is configured with a non-empty model list (when
 *   `expectModelInventory` or `copilotInventory` is true; otherwise an info
 *   line reports that U2 was not evaluated); U3 every role in `resolutionRoles` has
 *   exactly one `model.resolution` with status exact or resolved and a
 *   resolved model. U1–U3 are not evaluated when the session file is missing.
 *   - `requiredSubAgents` (array of names) opts in and enables U4: each named
 *     sub-agent has at least one `subagent.started`, every started invocation
 *     has a `subagent.completed`, no `subagent.failed` is recorded for it, and
 *     its events record a model that is not an unresolved `${{ ... }}`
 *     expression or `__GH_AW_*__` placeholder. A sub-agent that never started
 *     fails U4. Lifecycle events are correlated as in S1/S2.
 *
 * Every check that iterates over requests fails when there are none to check.
 *
 * Threat-detection checks (`detectionMain`, run from
 * `safe-outputs.threat-detection.post-steps` in the detection job) read the
 * detection run's own evidence under `/tmp/gh-aw/threat-detection`:
 * - D1 detection execution outcome is success and the structured result file
 *   parses with the verdict keys (`execution.json` is not completion evidence)
 * - D2 detection requests exist, all on the configured detection model, which is
 *   disjoint from allowed-models
 * - D3 no routing_classification request, no model-routing selection, and no
 *   model-routing block in the detection's resolved AWF config
 */

const fs = require("fs");
const path = require("path");
const { getErrorMessage } = require("./error_helpers.cjs");
const { PROTECTED_MODEL_ROUTING_LOG_PATHS, PROTECTED_TOKEN_USAGE_PATHS, isProtectedFirewallPath, warningAffectsFirewallPaths } = require("./routing_firewall_paths.cjs");

const DEFAULT_ROOT_DIR = "/tmp/gh-aw";
const SESSION_PATH = "usage/aw_session.jsonl";
const TOKEN_USAGE_PATHS = ["sandbox/firewall/logs/api-proxy-logs/token-usage.jsonl", "sandbox/firewall/audit/api-proxy-logs/token-usage.jsonl", "sandbox/firewall-audit-logs/api-proxy-logs/token-usage.jsonl"];
const MODEL_ROUTING_PATHS = TOKEN_USAGE_PATHS.map(file => file.replace(/token-usage\.jsonl$/, "model-routing.jsonl"));
const REFLECT_PATHS = ["sandbox/firewall/awf-reflect.json", "agent/awf-reflect.json"];
const CLASSIFIER_PURPOSE = "routing_classification";
const MAX_OBSERVED = 12;
const STEERING_THRESHOLDS = [80, 90, 95, 99];
// AWF clamps every budget to a non-overridable hard cap.
const AI_CREDITS_HARD_CAP = 10000;
const AI_CREDITS_LIMIT_CODE = "ai_credits_limit_exceeded";
const CREDIT_EPSILON = 1e-6;
const ROUTING_PROFILES = ["economy", "balanced", "robust"];
const SELECTION_SOURCES = ["router", "fallback"];
const SUBAGENT_SELECTION_SOURCES = ["router", "tier_fallback"];
const FALLBACK_TIERS = ["standard", "premium", "unclassified", "lightweight", "none"];
const RESOLVED_STATUSES = ["exact", "resolved"];
const NATIVE_PROVIDERS = ["anthropic", "openai"];
// AWF native /reflect routing metadata names protocols, not paths.
/** @type {Record<string, string[]>} */
const PROTOCOL_ENDPOINTS = {
  messages: ["/v1/messages"],
  responses: ["/responses", "/v1/responses"],
  chat_completions: ["/chat/completions", "/v1/chat/completions"],
};

/**
 * @typedef {{
 *   name: string,
 *   model?: string,
 *   endpoint?: string | string[],
 *   routed?: boolean,
 *   configuredModel?: string,
 *   expectedSelectionSource?: "router" | "tier_fallback",
 *   expectClassification?: boolean,
 * }} SubAgentExpectation
 * @typedef {{ maxAiCredits: number }} SteeringExpectation
 * @typedef {{
 *   expectModelInventory?: boolean,
 *   copilotInventory?: boolean,
 *   nativeProvider?: "anthropic" | "openai",
 *   resolutionRoles?: string[],
 *   requiredSubAgents?: string[],
 * }} SessionContractExpectations
 * @typedef {SessionContractExpectations & {
 *   allowedModels: string[],
 *   mainEndpoint?: string,
 *   routingMode?: string,
 *   subAgents?: SubAgentExpectation[],
 *   requireDeclaredAgentNames?: boolean,
 *   executionOutcome?: string,
 *   steering?: SteeringExpectation,
 *   expectSelectedEffort?: string,
 *   expectRequestedEffortMatchesSelection?: boolean,
 *   expectedSelectionSource?: "router" | "fallback",
 *   expectedFallbackReason?: string,
 *   expectedFallbackTier?: "standard" | "premium" | "unclassified" | "lightweight" | "none",
 *   expectedClassifierRequests?: number,
 * }} RoutingExpectations
 * @typedef {{ passes: string[], failures: string[], info?: string[] }} RoutingAssertionResults
 */

/**
 * Normalize provider-qualified and dated model IDs to the served model name.
 * @param {unknown} model
 * @returns {string}
 */
function servedModel(model) {
  return String(model || "")
    .trim()
    .replace(/^.*\//, "")
    .replace(/-[0-9]{4}(?:-[0-9]{2}-[0-9]{2}|[0-9]{4})$/, "")
    .replace(/^(claude-.+)-([0-9]+)-([0-9]+)$/, "$1-$2.$3");
}

/**
 * Drop query strings (for example `/v1/messages?beta=true`) and trailing slashes.
 * @param {unknown} endpoint
 * @returns {string}
 */
function normalizeEndpoint(endpoint) {
  return String(endpoint || "")
    .split("?")[0]
    .replace(/(.)\/+$/, "$1");
}

/** @param {any} request @returns {string} */
function requestEndpoint(request) {
  return normalizeEndpoint(request?.path ?? request?.endpoint);
}

/** @param {any} request @returns {string} */
function describeRequest(request) {
  const status = request?.status ?? "<no status>";
  return `${servedModel(request?.model) || "<no model>"} ${requestEndpoint(request) || "<no endpoint>"} ${status}`;
}

/** @param {any[]} requests @returns {string} */
function describeRequests(requests) {
  if (!requests.length) return "none";
  const shown = requests.slice(0, MAX_OBSERVED).map(describeRequest).join(", ");
  return requests.length > MAX_OBSERVED ? `${shown}, … (${requests.length} total)` : shown;
}

/** @param {any} event @returns {string} */
function describeEvent(event) {
  const data = event?.data ?? {};
  const details = [`agentName=${data.agentName ?? "<none>"}`];
  for (const key of ["model", "resolvedModel", "outcome", "errorCode"]) {
    if (data[key] !== undefined) details.push(`${key}=${data[key]}`);
  }
  return `${event?.type ?? "<no type>"}(${details.join(" ")})`;
}

/** @param {any[]} events @returns {string} */
function describeEvents(events) {
  if (!events.length) return "none";
  const shown = events.slice(0, MAX_OBSERVED).map(describeEvent).join(", ");
  return events.length > MAX_OBSERVED ? `${shown}, … (${events.length} total)` : shown;
}

/** @param {any} event @returns {boolean} */
function isClassifierRequest(event) {
  return event?.purpose === CLASSIFIER_PURPOSE;
}

/**
 * @param {any} value
 * @returns {string}
 */
function idString(value) {
  return value === undefined || value === null ? "" : String(value);
}

/** @param {any} request @returns {string} */
function requestId(request) {
  return idString(request?.request_id ?? request?.requestId);
}

/** @param {any} request @returns {string} */
function requestAgentId(request) {
  return idString(request?.agent_id ?? request?.agentId);
}

/** @param {any} event @returns {string} */
function eventRequestId(event) {
  return idString(event?.data?.requestId ?? event?.data?.request_id ?? event?.requestId ?? event?.request_id);
}

/**
 * /reflect endpoints to read routing metadata from: all of them, or only the
 * native provider's endpoint when one is expected.
 * @param {any} reflect
 * @param {string} [provider]
 * @returns {any[]}
 */
function reflectEndpointsFor(reflect, provider) {
  const endpoints = Array.isArray(reflect?.endpoints) ? reflect.endpoints : [];
  return provider ? endpoints.filter(endpoint => endpoint?.provider === provider) : endpoints;
}

/**
 * Supported endpoints for a model, according to the routing selection and the
 * AWF `/reflect` routing metadata. Native protocol names map to request paths.
 * @param {string} model
 * @param {any} selection
 * @param {any} reflect
 * @param {string} [provider] native provider whose endpoint holds the metadata
 * @returns {Set<string>}
 */
function supportedEndpoints(model, selection, reflect, provider) {
  const endpoints = new Set();
  for (const endpoint of reflectEndpointsFor(reflect, provider)) {
    for (const entry of Array.isArray(endpoint?.routing_models) ? endpoint.routing_models : []) {
      if (servedModel(entry?.model_id) !== model || !Array.isArray(entry?.supported_endpoints)) continue;
      for (const value of entry.supported_endpoints) {
        const protocol = PROTOCOL_ENDPOINTS[String(value)];
        if (protocol) for (const pathValue of protocol) endpoints.add(pathValue);
        else endpoints.add(normalizeEndpoint(value));
      }
    }
  }
  // The selection's endpoint is used only when /reflect has no metadata for the model.
  if (!endpoints.size && selection?.endpoint) endpoints.add(normalizeEndpoint(selection.endpoint));
  endpoints.delete("");
  return endpoints;
}

/**
 * Supported reasoning efforts for a model from the AWF `/reflect` routing
 * metadata, or null when /reflect has no effort list for the model.
 * @param {string} model
 * @param {any} reflect
 * @param {string} [provider] native provider whose endpoint holds the metadata
 * @returns {Set<string> | null}
 */
function supportedEfforts(model, reflect, provider) {
  /** @type {Set<string> | null} */
  let efforts = null;
  for (const endpoint of reflectEndpointsFor(reflect, provider)) {
    for (const entry of Array.isArray(endpoint?.routing_models) ? endpoint.routing_models : []) {
      if (servedModel(entry?.model_id) !== model || !Array.isArray(entry?.supported_reasoning_efforts)) continue;
      efforts ??= new Set();
      for (const value of entry.supported_reasoning_efforts) efforts.add(String(value));
    }
  }
  return efforts;
}

/** @param {any} event @returns {string} */
function invocationKey(event) {
  return idString(event?.data?.invocationId ?? event?.agentId ?? event?.data?.toolCallId);
}

/**
 * Lifecycle events for one declared sub-agent: its `subagent.started` events
 * (by agent name) and every `subagent.*` event correlated to them by
 * invocation or agent ID (or tool call ID when no agent ID is recorded).
 * @param {any[]} subagentEvents - All `subagent.*` events in the session.
 * @param {string} name - Declared sub-agent name.
 * @returns {{ started: any[], ids: Set<string>, activity: any[] }}
 */
function subAgentLifecycle(subagentEvents, name) {
  const started = subagentEvents.filter(event => event.type === "subagent.started" && event.data?.agentName === name);
  const ids = new Set(started.map(event => idString(event.data?.invocationId ?? event.agentId)).filter(Boolean));
  const toolCallIds = new Set(
    started
      .filter(event => !idString(event.data?.invocationId ?? event.agentId))
      .map(event => idString(event.data?.toolCallId))
      .filter(Boolean)
  );
  const activity = subagentEvents.filter(event => ids.has(idString(event.data?.invocationId)) || ids.has(idString(event.agentId)) || toolCallIds.has(idString(event.data?.toolCallId)));
  return { started, ids, activity };
}

/** @param {any[]} events @returns {any[]} */
function subagentLifecycleEvents(events) {
  return events.filter(event => typeof event?.type === "string" && event.type.startsWith("subagent."));
}

/** @param {SubAgentExpectation | undefined} agent @returns {boolean} */
function isRoutedSubAgent(agent) {
  return Boolean(agent?.routed);
}

/** @param {SubAgentExpectation} agent @returns {boolean} */
function expectsSubAgentClassification(agent) {
  if (!isRoutedSubAgent(agent)) return false;
  const expectedSource = agent.expectedSelectionSource ?? "router";
  return agent.expectClassification ?? expectedSource === "router";
}

/** @param {unknown} provider @returns {string | undefined} */
function normalizeReflectProvider(provider) {
  if (typeof provider !== "string") return undefined;
  const normalized = provider.trim().toLowerCase();
  if (!normalized) return undefined;
  return normalized === "github-copilot" ? "copilot" : normalized;
}

/**
 * Whether a unified-session event is an agent-phase firewall model-routing
 * record from a protected proxy directory (outside the agent-writable tree).
 * @param {any} event
 * @returns {boolean}
 */
function isProtectedFirewallRoutingEvent(event) {
  return event?.type === "firewall.model_routing" && event.provenance?.component === "firewall" && event.provenance?.phase === "agent" && isProtectedFirewallPath(event.provenance?.path, PROTECTED_MODEL_ROUTING_LOG_PATHS);
}

/**
 * Resolve a dynamically routed sub-agent's concrete model and validate its
 * runner `model.resolution` event against protected firewall `subagent_selection`
 * and (when staged) startup `subagent_classification` evidence.
 * @param {{ agent: SubAgentExpectation, events: any[], routingLogIncomplete: boolean }} input
 * @returns {{
 *   model: string,
 *   provider: string | undefined,
 *   expectedSource: string,
 *   expectClassification: boolean,
 *   classifierAttempts: number,
 *   configuredModel: string | undefined,
 *   problems: string[],
 * }}
 */
function resolveRoutedSubAgentProvenance({ agent, events, routingLogIncomplete }) {
  const expectedSource = agent.expectedSelectionSource ?? "router";
  const expectClassification = expectsSubAgentClassification(agent);
  const validExpectedSource = SUBAGENT_SELECTION_SOURCES.includes(expectedSource);
  /** @type {string[]} */
  const problems = [];

  const allSubAgentSelections = events.filter(event => event?.type === "firewall.model_routing" && event.data?.stage === "subagent_selection" && event.data?.role === agent.name);
  const protectedSelections = routingLogIncomplete ? [] : allSubAgentSelections.filter(isProtectedFirewallRoutingEvent);

  let protectedModel = "";
  /** @type {string | undefined} */
  let protectedProvider;
  if (routingLogIncomplete) {
    problems.push("protected firewall model-routing log has a session.collection_warning");
  } else if (!protectedSelections.length) {
    const ignored = allSubAgentSelections.length ? ` (ignored ${allSubAgentSelections.length} unprotected subagent_selection record(s))` : "";
    problems.push(`no protected firewall subagent_selection record${ignored}`);
  } else {
    const missingWireModel = protectedSelections.filter(event => !servedModel(event.data?.wireModel));
    if (missingWireModel.length) {
      problems.push("protected firewall subagent_selection record has no wireModel");
    } else {
      const observedModels = [...new Set(protectedSelections.map(event => servedModel(event.data?.wireModel)))];
      const observedSources = [...new Set(protectedSelections.map(event => event.data?.selectionSource ?? "<missing>"))];
      if (observedModels.length > 1 || observedSources.length > 1) {
        const described = protectedSelections.map(event => `${servedModel(event.data?.wireModel)} (${event.data?.selectionSource ?? "<missing>"})`).join(", ");
        problems.push(`conflicting protected firewall subagent_selection records: ${described}`);
      } else {
        const latest = protectedSelections.at(-1)?.data;
        protectedProvider = normalizeReflectProvider(latest?.selectedProvider ?? latest?.provider);
        if (protectedProvider) protectedModel = observedModels[0];
        else problems.push("protected subagent_selection has no provider");
        const actualSource = latest?.selectionSource;
        if (validExpectedSource) {
          if (actualSource === undefined || actualSource === null || actualSource === "") {
            problems.push(`protected subagent_selection selectionSource is missing, expected ${expectedSource}`);
          } else if (actualSource !== expectedSource) {
            problems.push(`protected subagent_selection selectionSource is ${actualSource}, expected ${expectedSource}`);
          }
        }
      }
    }
  }

  let classifierAttempts = expectClassification ? 1 : 0;
  if (expectClassification && !routingLogIncomplete) {
    const latestClassification = events.filter(event => isProtectedFirewallRoutingEvent(event) && event.data?.stage === "subagent_classification" && event.data?.role === agent.name).at(-1)?.data;
    if (!latestClassification) {
      problems.push("no protected firewall subagent_classification record");
    } else if (expectedSource === "router" && latestClassification.degradedClassification === true) {
      problems.push(`startup subagent_classification degraded (degraded_reason=${latestClassification.degradedReason ?? "missing"})`);
    } else if (Number.isInteger(latestClassification.classifierAttempts) && latestClassification.classifierAttempts >= 1) {
      classifierAttempts = latestClassification.classifierAttempts;
    }
  }

  const resolutions = events.filter(event => event?.type === "model.resolution" && event.data?.role === agent.name);
  /** @type {string | undefined} */
  let configuredModel;
  if (!resolutions.length) {
    problems.push("no model.resolution event");
  } else if (resolutions.length > 1) {
    problems.push(`expected exactly 1 model.resolution event, observed ${resolutions.length}`);
  } else {
    const data = resolutions[0].data ?? {};
    configuredModel = typeof data.configured_model === "string" && data.configured_model ? data.configured_model : undefined;
    if (data.status !== "resolved") {
      problems.push(`model.resolution status is ${data.status ?? "missing"}${data.cause ? ` (cause ${data.cause})` : ""}, expected resolved`);
    }
    const resolutionModel = servedModel(data.resolved_model);
    if (!resolutionModel) {
      problems.push("model.resolution has no resolved_model");
    } else if (protectedModel && resolutionModel !== protectedModel) {
      problems.push(`model.resolution resolved_model ${resolutionModel} does not match protected subagent_selection wireModel ${protectedModel}`);
    }
    const resolutionProvider = normalizeReflectProvider(data.provider);
    if (protectedProvider && resolutionProvider && resolutionProvider !== protectedProvider) {
      problems.push(`model.resolution provider ${resolutionProvider} does not match protected subagent_selection provider ${protectedProvider}`);
    }
    if (validExpectedSource) {
      const actualSource = data.selection_source;
      if (actualSource === undefined || actualSource === null || actualSource === "") {
        problems.push(`model.resolution selection_source is missing, expected ${expectedSource}`);
      } else if (actualSource !== expectedSource) {
        problems.push(`model.resolution selection_source is ${actualSource}, expected ${expectedSource}`);
      }
    }
    if (typeof agent.configuredModel === "string" && agent.configuredModel.trim() && data.configured_model !== agent.configuredModel.trim()) {
      problems.push(`model.resolution configured_model is ${data.configured_model ?? "missing"}, expected ${agent.configuredModel.trim()}`);
    }
  }

  return { model: protectedModel, provider: protectedProvider, expectedSource, expectClassification, classifierAttempts, configuredModel, problems };
}

/**
 * Resolve declared sub-agents (static and dynamically routed) and attribute
 * non-classifier agent traffic between sub-agents and the main agent.
 * @param {{ subAgents: SubAgentExpectation[], events: any[], agentTraffic: any[], allowed: Set<string> }} input
 */
function resolveSubAgentEvidence({ subAgents, events, agentTraffic, allowed }) {
  const subagentEvents = subagentLifecycleEvents(events);
  const routingLogIncomplete = events.some(event => event?.type === "session.collection_warning" && warningAffectsFirewallPaths(event.data?.path, PROTECTED_MODEL_ROUTING_LOG_PATHS));

  const entries = subAgents.map(agent => {
    const routed = isRoutedSubAgent(agent);
    const provenance = routed ? resolveRoutedSubAgentProvenance({ agent, events, routingLogIncomplete }) : null;
    const model = provenance ? provenance.model : servedModel(agent.model);
    const { started, ids, activity } = subAgentLifecycle(subagentEvents, agent.name);
    const eventRequestIds = new Set(activity.map(eventRequestId).filter(Boolean));
    const correlated = agentTraffic.filter(request => {
      const agentId = requestAgentId(request);
      return ids.has(agentId) || ((!routed || !agentId) && eventRequestIds.has(requestId(request)));
    });
    return { agent, routed, model, provenance, started, activity, correlated };
  });

  const correlatedRequests = new Set(entries.flatMap(entry => entry.correlated));
  const attributed = entries.map(entry => {
    if (!entry.routed && entry.correlated.length) return { related: entry.correlated, exclusive: entry.correlated };
    if (!entry.model) return { related: [], exclusive: [] };
    /** @param {any} request */
    const matchesSelection = request => servedModel(request.model) === entry.model && (!entry.routed || normalizeReflectProvider(request.provider) === entry.provenance?.provider);
    if (entry.correlated.length) {
      // A lifecycle request ID alone is not enough to exempt shared-model traffic from main-agent checks.
      const exclusive = entry.correlated.filter(request => matchesSelection(request) && (requestAgentId(request) || !allowed.has(entry.model)));
      return { related: entry.correlated, exclusive };
    }
    const byModel = agentTraffic.filter(request => !correlatedRequests.has(request) && matchesSelection(request) && (!entry.routed || !requestAgentId(request)));
    // When a routed sub-agent selects a model also in main's allowedModels and
    // no session correlation exists, keep uncorrelated traffic in mainRequests
    // so main-agent checks do not lose all traffic on a valid shared-model run.
    const exclusive = !entry.routed || !allowed.has(entry.model) ? byModel : [];
    return { related: byModel, exclusive };
  });

  const subagentRequests = new Set(attributed.flatMap(item => item.exclusive));
  const mainRequests = agentTraffic.filter(request => !subagentRequests.has(request));
  const exclusiveSubAgentModels = entries.filter(entry => entry.model && !entry.routed).map(entry => entry.model);
  const correlatedRequestIds = new Set(attributed.flatMap((item, index) => (entries[index].routed ? item.exclusive.map(requestId).filter(Boolean) : [])));

  return { subagentEvents, entries, attributed, mainRequests, exclusiveSubAgentModels, correlatedRequestIds };
}

/**
 * Evaluate model-routing evidence and also return resolved sub-agent exclusions
 * so `checkModelRoutingEvidence` can reuse them for H3 without recomputing.
 * @param {{ events: any[], requests: any[], reflect?: any, expectations: RoutingExpectations }} input
 * @returns {{ results: RoutingAssertionResults, exclusiveSubAgentModels: string[], correlatedRequestIds: Set<string> }}
 */
function evaluateModelRoutingEvidenceWithExclusions({ events, requests, reflect = null, expectations }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [], info: [] };
  /** @param {string} id @param {string} message */
  const pass = (id, message) => results.passes.push(`PASS ${id} ${message}`);
  /** @param {string} id @param {string} message */
  const fail = (id, message) => results.failures.push(`FAIL ${id} ${message}`);

  const allowedList = [...new Set((expectations.allowedModels ?? []).map(servedModel).filter(Boolean))];
  const allowed = new Set(allowedList);
  const subAgents = expectations.subAgents ?? [];
  const staticSubAgents = subAgents.filter(agent => !isRoutedSubAgent(agent));
  const routedSubAgents = subAgents.filter(isRoutedSubAgent);
  const nativeProvider = expectations.nativeProvider;
  if (nativeProvider !== undefined && !NATIVE_PROVIDERS.includes(nativeProvider)) fail("N1", `nativeProvider must be one of ${NATIVE_PROVIDERS.join(", ")}, got ${nativeProvider}`);
  const metadataProvider = nativeProvider && NATIVE_PROVIDERS.includes(nativeProvider) ? nativeProvider : undefined;

  // C1: static sub-agent models must be disjoint from the routing candidates
  // and from each other; routed sub-agent expectations must use valid options.
  if (subAgents.length) {
    const c1Problems = [];
    /** @type {Map<string, number>} */
    const nameCounts = new Map();
    for (const agent of subAgents) nameCounts.set(agent.name, (nameCounts.get(agent.name) ?? 0) + 1);
    const duplicateNames = [...nameCounts].filter(([, count]) => count > 1).map(([name]) => name);
    if (duplicateNames.length) c1Problems.push(`duplicate declared sub-agent name(s): ${duplicateNames.join(", ")}`);

    const missingStatic = staticSubAgents.filter(agent => !servedModel(agent.model));
    if (missingStatic.length) c1Problems.push(`static sub-agent(s) missing model: ${missingStatic.map(agent => agent.name).join(", ")}`);
    const overlapping = staticSubAgents.filter(agent => allowed.has(servedModel(agent.model)));
    if (overlapping.length)
      c1Problems.push(
        `declared sub-agent model(s) also in allowed-models [${allowedList.join(", ")}]: ${overlapping.map(agent => `${agent.name}=${servedModel(agent.model)}`).join(", ")}; sub-agent models must be disjoint from the routing candidates`
      );
    /** @type {Map<string, string[]>} */
    const namesByModel = new Map();
    for (const agent of staticSubAgents) {
      const model = servedModel(agent.model);
      if (!model) continue;
      namesByModel.set(model, [...(namesByModel.get(model) ?? []), agent.name]);
    }
    const shared = [...namesByModel].filter(([, names]) => names.length > 1);
    if (shared.length) c1Problems.push(`declared sub-agents share a model: ${shared.map(([model, names]) => `${model} (${names.join(", ")})`).join(", ")}; each sub-agent must declare a distinct model`);

    for (const agent of routedSubAgents) {
      if (agent.model !== undefined && String(agent.model).trim() !== "") {
        c1Problems.push(`routed sub-agent ${agent.name} must not specify a fixed model (${agent.model}); use configuredModel instead`);
      }
      if (agent.configuredModel !== undefined && (typeof agent.configuredModel !== "string" || !agent.configuredModel.trim())) {
        c1Problems.push(`routed sub-agent ${agent.name} configuredModel must be a non-empty string`);
      }
      if (agent.expectedSelectionSource !== undefined && !SUBAGENT_SELECTION_SOURCES.includes(agent.expectedSelectionSource)) {
        c1Problems.push(`routed sub-agent ${agent.name} expectedSelectionSource must be one of ${SUBAGENT_SELECTION_SOURCES.join(", ")}, got ${agent.expectedSelectionSource}`);
      }
      if (agent.expectClassification !== undefined && typeof agent.expectClassification !== "boolean") {
        c1Problems.push(`routed sub-agent ${agent.name} expectClassification must be a boolean`);
      }
      if (agent.endpoint !== undefined) {
        const endpoints = (Array.isArray(agent.endpoint) ? agent.endpoint : [agent.endpoint]).map(normalizeEndpoint).filter(Boolean);
        if (!endpoints.length) c1Problems.push(`routed sub-agent ${agent.name} endpoint must be a non-empty string or string array`);
      }
    }

    if (c1Problems.length) fail("C1", c1Problems.join("; "));
    else if (!routedSubAgents.length) pass("C1", `declared sub-agent models are distinct and disjoint from allowed-models [${allowedList.join(", ")}]`);
    else if (staticSubAgents.length) pass("C1", `static sub-agent models are distinct and disjoint from allowed-models [${allowedList.join(", ")}]; ${routedSubAgents.length} routed sub-agent expectation(s) valid`);
    else pass("C1", `${routedSubAgents.length} routed sub-agent expectation(s) valid`);
  }

  if (expectations.executionOutcome !== undefined) {
    if (expectations.executionOutcome === "success") pass("E1", "agent execution outcome is success");
    else fail("E1", `agent execution outcome is ${expectations.executionOutcome || "<empty>"}, expected success`);
  }

  // R1: runner-written routing status and a firewall selection record.
  const workflowInfo = events.filter(event => event?.type === "workflow.info" && event.provenance?.component === "workflow" && !String(event.provenance?.path ?? "").startsWith("agent/"));
  const runnerRouting = workflowInfo.map(event => event.data?.modelRouting).find(routing => routing && typeof routing.status === "string");
  const runnerStatus = runnerRouting?.status;
  const selections = events.filter(event => event?.type === "firewall.model_routing" && event.provenance?.component === "firewall" && event.data?.stage === "selection");
  const selection = selections.filter(event => event.data?.selectedModel).at(-1)?.data;
  const selectedModel = servedModel(selection?.selectedModel);
  const harnessOutcomes = events.filter(event => event?.type === "model_routing.outcome");
  const r1Problems = [];
  const expectedSelectionSource = expectations.expectedSelectionSource;
  if (expectedSelectionSource !== undefined && !SELECTION_SOURCES.includes(expectedSelectionSource)) {
    r1Problems.push(`expectedSelectionSource must be one of ${SELECTION_SOURCES.join(", ")}, got ${expectedSelectionSource}`);
  }
  if ((expectations.expectedFallbackReason !== undefined || expectations.expectedFallbackTier !== undefined) && expectedSelectionSource !== "fallback") {
    r1Problems.push(`expectedFallbackReason/expectedFallbackTier require expectedSelectionSource="fallback"`);
  }
  if (expectations.expectedFallbackTier !== undefined && !FALLBACK_TIERS.includes(expectations.expectedFallbackTier)) {
    r1Problems.push(`expectedFallbackTier must be one of ${FALLBACK_TIERS.join(", ")}, got ${expectations.expectedFallbackTier}`);
  }
  if (runnerStatus !== "selected") r1Problems.push(`runner-written routing status is ${runnerStatus ?? "missing"}, expected selected`);
  if (!selection) r1Problems.push(`no firewall model_routing selection record with a selected model (observed ${selections.length} selection record(s))`);
  else {
    if (!allowed.has(selectedModel)) r1Problems.push(`selected model ${selectedModel} is outside allowed-models [${allowedList.join(", ")}]`);
    const actualSource = selection.selectionSource;
    if (expectedSelectionSource !== undefined) {
      if (SELECTION_SOURCES.includes(expectedSelectionSource)) {
        if (actualSource === undefined || actualSource === null || actualSource === "") {
          r1Problems.push(`selectionSource is missing, expected ${expectedSelectionSource}`);
        } else if (actualSource !== expectedSelectionSource) {
          r1Problems.push(`selectionSource is ${actualSource}, expected ${expectedSelectionSource}`);
        }
        if (expectedSelectionSource === "fallback") {
          const reason = typeof selection.fallbackReason === "string" ? selection.fallbackReason : "";
          const tier = typeof selection.fallbackTier === "string" ? selection.fallbackTier : "";
          if (!reason) r1Problems.push("fallbackReason is missing for fallback selection");
          else if (expectations.expectedFallbackReason !== undefined && reason !== expectations.expectedFallbackReason) {
            r1Problems.push(`fallbackReason is ${reason}, expected ${expectations.expectedFallbackReason}`);
          }
          if (!tier || !FALLBACK_TIERS.includes(tier)) r1Problems.push(`fallbackTier is ${selection.fallbackTier ?? "missing"}, expected one of ${FALLBACK_TIERS.join(", ")}`);
          else if (expectations.expectedFallbackTier !== undefined && tier !== expectations.expectedFallbackTier) {
            r1Problems.push(`fallbackTier is ${tier}, expected ${expectations.expectedFallbackTier}`);
          }
        }
      }
    } else if (actualSource !== undefined && actualSource !== "router") {
      r1Problems.push(`selectionSource is ${actualSource === null ? "null" : actualSource}, expected router`);
    }
  }
  if (r1Problems.length) {
    const ignored = harnessOutcomes.length ? `; ignored agent-written model_routing.outcome (status=${harnessOutcomes.map(event => event.data?.status ?? "<none>").join(", ")})` : "";
    fail("R1", `routing not selected: ${r1Problems.join("; ")}${ignored}`);
  } else {
    const provenanceDetails =
      selection?.selectionSource === "fallback"
        ? `, selection_source=fallback${selection.fallbackReason ? `, fallback_reason=${selection.fallbackReason}` : ""}${selection.fallbackTier ? `, fallback_tier=${selection.fallbackTier}` : ""}`
        : selection?.selectionSource
          ? `, selection_source=${selection.selectionSource}`
          : "";
    pass("R1", `routing selected ${selectedModel} (runner status=${runnerStatus}, endpoint=${normalizeEndpoint(selection?.endpoint) || "<none>"}${provenanceDetails})`);
  }

  // Every non-classifier request is agent traffic; AWF does not record which
  // agent made it.
  const agentTraffic = requests.filter(request => !isClassifierRequest(request));

  const { subagentEvents, entries: subAgentEvidence, attributed, mainRequests, exclusiveSubAgentModels, correlatedRequestIds } = resolveSubAgentEvidence({ subAgents, events, agentTraffic, allowed });

  // R2: expected classifier request count (defaults to 1 plus protected
  // startup classifier attempts for each staged routed sub-agent; overrides
  // differing from that default are allowed only on explicit fallback smokes).
  const classifierRequests = requests.filter(isClassifierRequest);
  const defaultClassifierRequests = 1 + subAgentEvidence.reduce((sum, entry) => sum + (entry.provenance?.expectClassification ? entry.provenance.classifierAttempts : 0), 0);
  const expectedClassifierRequests = expectations.expectedClassifierRequests === undefined ? defaultClassifierRequests : expectations.expectedClassifierRequests;
  if (typeof expectedClassifierRequests !== "number" || !Number.isInteger(expectedClassifierRequests) || expectedClassifierRequests < 0) {
    fail("R2", `expectedClassifierRequests must be a non-negative integer, got ${expectedClassifierRequests}`);
  } else if (expectedClassifierRequests !== defaultClassifierRequests && expectedSelectionSource !== "fallback") {
    fail("R2", `expectedClassifierRequests=${expectedClassifierRequests} is only allowed when expectedSelectionSource="fallback"`);
  } else if (classifierRequests.length === expectedClassifierRequests) {
    if (expectedClassifierRequests === 1) pass("R2", `one routing_classification request: ${describeRequest(classifierRequests[0])}`);
    else if (expectedClassifierRequests === 0) pass("R2", "0 routing_classification requests as expected");
    else pass("R2", `${expectedClassifierRequests} routing_classification requests: ${describeRequests(classifierRequests)}`);
  } else {
    fail("R2", `expected exactly ${expectedClassifierRequests} routing_classification request${expectedClassifierRequests === 1 ? "" : "s"}, observed ${classifierRequests.length}: ${describeRequests(classifierRequests)}`);
  }

  const startedEvents = subagentEvents.filter(event => event.type === "subagent.started");
  const observedNames = [...new Set(startedEvents.map(event => event.data?.agentName ?? "<none>"))];
  const observedMain = mainRequests.length ? describeRequests(mainRequests) : `none (agent requests: ${describeRequests(agentTraffic)})`;

  // R3: main-agent traffic on the selected model and a supported endpoint.
  if (!selectedModel) {
    fail("R3", `no selected model to verify; observed main-agent requests: ${observedMain}`);
  } else {
    const endpoints = supportedEndpoints(selectedModel, selection, reflect, metadataProvider);
    const onModel = mainRequests.filter(request => servedModel(request.model) === selectedModel);
    if (!endpoints.size) {
      fail("R3", `no supported-endpoint metadata for ${selectedModel} in the routing selection or /reflect; observed: ${onModel.length ? describeRequests(onModel) : observedMain}`);
    } else {
      const ok = onModel.find(request => Number(request.status) === 200 && endpoints.has(requestEndpoint(request)));
      if (ok) pass("R3", `main-agent request on selected model: ${describeRequest(ok)}`);
      else
        fail(
          "R3",
          `no 200 request for ${selectedModel} on a supported endpoint (${[...endpoints].join(", ")}); observed: ${onModel.length ? describeRequests(onModel) : `no ${selectedModel} requests; main-agent requests: ${observedMain}`}`
        );
    }
  }

  // R4: main-agent requests must use allowed-models; sub-agent models are scoped
  // to their own checks and cannot widen the main agent's model policy.
  const outOfPolicy = mainRequests.filter(request => !allowed.has(servedModel(request.model)));
  if (!mainRequests.length) fail("R4", `no main-agent requests to check against allowed-models [${allowedList.join(", ")}]; observed agent requests: ${describeRequests(agentTraffic)}`);
  else if (outOfPolicy.length) fail("R4", `main-agent request(s) on models outside allowed-models [${allowedList.join(", ")}]: ${describeRequests(outOfPolicy)}`);
  else pass("R4", `all ${mainRequests.length} main-agent request(s) used allowed models`);

  // M1: main-agent requests use the expected endpoint.
  if (expectations.mainEndpoint) {
    const expected = normalizeEndpoint(expectations.mainEndpoint);
    const wrong = mainRequests.filter(request => requestEndpoint(request) !== expected);
    if (!mainRequests.length) fail("M1", `no main-agent requests to check for ${expected}; observed agent requests: ${describeRequests(agentTraffic)}`);
    else if (wrong.length) fail("M1", `main-agent request(s) not on ${expected}; observed: ${describeRequests(wrong)}`);
    else pass("M1", `all ${mainRequests.length} main-agent request(s) used ${expected}`);
  }

  // P1: requested mode, recommended profile and selected effort. The
  // recommendation and effort are not deterministic, so only their validity is checked.
  const selectedEffort = selection?.selectedEffort;
  if (selection) results.info?.push(`INFO routing recommended profile=${selection.mode ?? "<none>"} requested mode=${selection.objective?.mode ?? "<none>"} selected effort=${selectedEffort ?? "<none>"}`);
  if (expectations.routingMode) {
    const p1Problems = [];
    const expectingFallback = expectedSelectionSource === "fallback";
    if (!selection) {
      p1Problems.push("no firewall model_routing selection record with a selected model");
    } else {
      if (!expectingFallback && selection.degradedClassification === true) {
        const classification = events.filter(event => event?.type === "firewall.model_routing" && event.data?.stage === "classification").at(-1)?.data;
        const classifierRequest = requests.filter(isClassifierRequest).at(-1);
        const degradedReason = selection.degradedReason ?? "missing";
        const classifierModel = classification?.classifierModel ?? selection.classifierModel ?? classifierRequest?.model ?? "<missing>";
        p1Problems.push(`classification degraded: degraded_reason=${degradedReason}; classifier_model=${classifierModel}`);
      }
      const requested = selection.objective?.mode;
      if (requested !== expectations.routingMode) p1Problems.push(`requested mode (objective.mode) is ${requested ?? "missing"}, expected ${expectations.routingMode}`);
      if (expectingFallback) {
        if (selection.mode != null && !ROUTING_PROFILES.includes(selection.mode)) {
          p1Problems.push(`recommended profile (mode) is ${selection.mode}, expected null or one of ${ROUTING_PROFILES.join(", ")}`);
        }
      } else if (!ROUTING_PROFILES.includes(selection.mode)) {
        p1Problems.push(`recommended profile (mode) is ${selection.mode ?? "missing"}, expected one of ${ROUTING_PROFILES.join(", ")}`);
      }
      const efforts = supportedEfforts(selectedModel, reflect, metadataProvider);
      if (!efforts) p1Problems.push(`no /reflect supported_reasoning_efforts for ${selectedModel} to check selected effort ${selectedEffort ?? "null"} against`);
      else if (!efforts.size && selectedEffort !== null) p1Problems.push(`selected effort is ${selectedEffort}, expected null because /reflect lists no supported efforts for ${selectedModel}`);
      else if (efforts.size && !efforts.has(String(selectedEffort))) p1Problems.push(`selected effort ${selectedEffort ?? "null"} is not among ${selectedModel}'s /reflect supported efforts [${[...efforts].join(", ")}]`);
    }
    if (p1Problems.length) fail("P1", p1Problems.join("; "));
    else pass("P1", `requested mode ${expectations.routingMode}; recommended profile ${selection?.mode ?? "null"} and selected effort ${selectedEffort ?? "null"} are valid for ${selectedModel}`);
  }

  if (metadataProvider) {
    const native = evaluateNativeProviderEvidence({
      events,
      mainRequests,
      selection,
      reflect,
      provider: metadataProvider,
      allowedModels: expectations.allowedModels ?? [],
      subAgentModels: exclusiveSubAgentModels,
      subAgentRequestIds: correlatedRequestIds,
    });
    results.passes.push(...native.passes);
    results.failures.push(...native.failures);
  }

  const subAgentEndpoints = subAgentEvidence.map(({ agent, routed, model, provenance }) =>
    routed && agent.endpoint === undefined ? [...supportedEndpoints(model, null, reflect, provenance?.provider)] : (Array.isArray(agent.endpoint) ? agent.endpoint : [agent.endpoint]).map(normalizeEndpoint)
  );
  for (const [index, { agent, routed, model, provenance, started, activity, correlated }] of subAgentEvidence.entries()) {
    const label = `sub-agent ${agent.name}`;

    // S5 (routed sub-agents only): runner model.resolution, protected proxy
    // subagent_selection, and (when expected) startup subagent_classification.
    if (routed && provenance) {
      if (provenance.problems.length) {
        fail("S5", `${label}: ${provenance.problems.join("; ")}`);
      } else {
        const details = [...(provenance.configuredModel ? [`configured=${provenance.configuredModel}`] : []), `selection_source=${provenance.expectedSource}`, ...(provenance.expectClassification ? ["classification=ok"] : [])];
        pass("S5", `${label} resolved ${model} (${details.join(", ")})`);
      }
    }

    // S1: ran exactly once.
    if (started.length === 1) pass("S1", `${label} started once`);
    else fail("S1", `${label}: expected exactly 1 subagent.started, observed ${started.length}; observed agent names: [${observedNames.join(", ")}]`);

    // S2: completed and did not fail (routed sub-agents reject cancelled-only completions).
    const completed = activity.filter(event => event.type === "subagent.completed" && (!routed || event.data?.cancelled !== true));
    const failed = activity.filter(event => event.type === "subagent.failed");
    if (!started.length) fail("S2", `${label}: never started; observed events: ${describeEvents(subagentEvents)}`);
    else if (!completed.length || failed.length) fail("S2", `${label}: completed=${completed.length} failed=${failed.length}; observed events: ${describeEvents(activity)}`);
    else pass("S2", `${label} completed`);

    // S3: sub-agent traffic on the declared (or router-selected) model and endpoint.
    const related = attributed[index].related;
    if (routed && !model) {
      fail("S3", `${label}: no resolved model from protected subagent_selection to verify`);
    } else {
      const endpoints = subAgentEndpoints[index];
      if (routed && !endpoints.length) {
        fail("S3", `${label}: no supported-endpoint metadata for ${model} in /reflect`);
      } else {
        const requiredProvider = routed ? provenance?.provider : undefined;
        const onModel = related.filter(request => servedModel(request.model) === model && (!requiredProvider || normalizeReflectProvider(request.provider) === requiredProvider));
        const ok = onModel.find(request => Number(request.status) === 200 && endpoints.includes(requestEndpoint(request)));
        const recorded = activity.flatMap(event => [event.data?.model, event.data?.selectedModel, event.data?.resolvedModel, event.data?.firstDispatchedModel]).filter(value => typeof value === "string" && value !== "");
        const mismatched = [...new Set(recorded.filter(value => servedModel(value) !== model))];
        const s3Problems = [];
        if (!ok) s3Problems.push(`no 200 request for ${requiredProvider ? `${requiredProvider}/` : ""}${model} on ${endpoints.join(" or ")}`);
        if (routed && correlated.length && onModel.length !== correlated.length) {
          s3Problems.push(`correlated request(s) on a different model or provider: ${describeRequests(correlated.filter(request => !onModel.includes(request)))}`);
        }
        // Prevent one uncorrelated 200 response from passing both main and a routed child (or two children sharing a model).
        if (routed && ok && !correlated.length) {
          const mainProvider = normalizeReflectProvider(selection?.selectedProvider ?? selection?.provider);
          const sharesMain = selectedModel === model && (!requiredProvider || !mainProvider || mainProvider === requiredProvider);
          const siblings = [...subAgentEvidence.entries()].filter(([, other]) => !other.correlated.length && other.model === model && (!other.provenance?.provider || other.provenance.provider === requiredProvider));
          const sharingAgents = [...(sharesMain ? ["main"] : []), ...siblings.map(([, other]) => other.agent.name)];
          const candidates = siblings.flatMap(([siblingIndex]) => {
            const endpoints = subAgentEndpoints[siblingIndex];
            return attributed[siblingIndex].related.filter(request => !requestAgentId(request) && normalizeReflectProvider(request.provider) === requiredProvider && endpoints.includes(requestEndpoint(request)));
          });
          if (sharesMain) {
            const mainEndpoints = expectations.mainEndpoint ? new Set([normalizeEndpoint(expectations.mainEndpoint)]) : supportedEndpoints(model, selection, reflect, mainProvider);
            candidates.push(
              ...mainRequests.filter(
                request =>
                  servedModel(request.model) === model && normalizeReflectProvider(request.provider) === requiredProvider && (!requestAgentId(request) || requestAgentId(request) === "main") && mainEndpoints.has(requestEndpoint(request))
              )
            );
          }
          const distinct200Count = new Set(candidates.filter(request => Number(request.status) === 200).map(request => requestId(request) || request)).size;
          if (sharingAgents.length > 1 && distinct200Count < sharingAgents.length) {
            s3Problems.push(`only ${distinct200Count} uncorrelated 200 request(s) for ${model}, need at least ${sharingAgents.length} across sharing agents [${sharingAgents.join(", ")}]`);
          }
        }
        if (mismatched.length) s3Problems.push(`recorded model(s) [${mismatched.join(", ")}] differ from ${routed ? "selected" : "declared"} ${model}`);
        if (s3Problems.length) {
          const observed = onModel.length
            ? onModel.map(request => `${requestEndpoint(request) || "<no endpoint>"} ${request.status ?? "<no status>"}`).join(", ")
            : `no ${requiredProvider ? `${requiredProvider}/` : ""}${model} requests; ${correlated.length ? `requests correlated to ${label}: ${describeRequests(correlated)}` : `agent requests: ${describeRequests(agentTraffic)}`}`;
          fail("S3", `${label}: ${s3Problems.join("; ")}; observed: ${observed}`);
        } else {
          pass("S3", `${label} request ${describeRequest(ok)}`);
        }
      }
    }

    // S4: events carry the declared agent name.
    if (expectations.requireDeclaredAgentNames) {
      const renamed = activity.filter(event => event.data?.agentName !== undefined && event.data.agentName !== agent.name);
      if (!started.length) fail("S4", `${label}: no events carry the declared agent name; observed agent names: [${observedNames.join(", ")}]`);
      else if (renamed.length) fail("S4", `${label}: events carry agent name(s) other than the declared name; observed: ${describeEvents(renamed)}`);
      else pass("S4", `${label} events carry the declared agent name`);
    }
  }

  if (expectations.requireDeclaredAgentNames) {
    const declared = new Set(subAgents.map(agent => agent.name));
    const undeclared = startedEvents.filter(event => !declared.has(event.data?.agentName));
    if (undeclared.length) fail("S4", `sub-agent events carry undeclared agent name(s); declared: [${[...declared].join(", ")}]; observed: ${describeEvents(undeclared)}`);
  }

  return { results, exclusiveSubAgentModels, correlatedRequestIds };
}

/**
 * Evaluate model-routing evidence against the smoke expectations.
 * @param {{ events: any[], requests: any[], reflect?: any, expectations: RoutingExpectations }} input
 * @returns {RoutingAssertionResults}
 */
function evaluateModelRoutingEvidence(input) {
  return evaluateModelRoutingEvidenceWithExclusions(input).results;
}

/** @param {unknown} model @returns {string} */
function undatedModel(model) {
  return String(model || "")
    .trim()
    .replace(/-[0-9]{4}(?:-[0-9]{2}-[0-9]{2}|[0-9]{4})$/, "");
}

/**
 * N1–N3: native provider routing evidence. Unlike the provider-blind R checks,
 * these compare exact native provider names and wire model IDs.
 * @param {{ events: any[], mainRequests: any[], selection: any, reflect: any, provider: string, allowedModels: string[], subAgentModels?: string[], subAgentRequestIds?: Set<string> }} input
 * @returns {RoutingAssertionResults}
 */
function evaluateNativeProviderEvidence({ events, mainRequests, selection, reflect, provider, allowedModels, subAgentModels = [], subAgentRequestIds = new Set() }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [], info: [] };
  /** @param {string} id @param {string} message */
  const pass = (id, message) => results.passes.push(`PASS ${id} ${message}`);
  /** @param {string} id @param {string} message */
  const fail = (id, message) => results.failures.push(`FAIL ${id} ${message}`);
  const allowed = new Set(allowedModels.map(model => String(model).trim()).filter(Boolean));
  const wireModel = typeof selection?.wireModel === "string" ? selection.wireModel : "";

  // N1: the proxy selected a native model on the native provider.
  const n1Problems = [];
  if (!selection) n1Problems.push("no firewall model_routing selection record with a selected model");
  else {
    if (selection.provider !== provider) n1Problems.push(`selection provider is ${selection.provider ?? "missing"}, expected ${provider}`);
    if (selection.selectedProvider !== provider) n1Problems.push(`selected_provider is ${selection.selectedProvider ?? "missing"}, expected ${provider}`);
    if (!wireModel) n1Problems.push("selection has no wire_model");
    else if (!allowed.has(wireModel)) n1Problems.push(`wire_model ${wireModel} is not exactly one of allowed-models [${[...allowed].join(", ")}]`);
    if (wireModel && selection.selectedModel !== `${provider}/${wireModel}`) n1Problems.push(`selected_model is ${selection.selectedModel ?? "missing"}, expected ${provider}/${wireModel}`);
    if (selection.selectedEffort === null || selection.selectedEffort === undefined) n1Problems.push("selected effort is null; native routing metadata advertises efforts for every allowed model");
  }
  if (n1Problems.length) fail("N1", `native ${provider} selection: ${n1Problems.join("; ")}`);
  else pass("N1", `native ${provider} selection ${selection.selectedModel} (wire_model=${wireModel}, effort=${selection.selectedEffort})`);

  // N2: main-agent traffic reached the native provider on the selected wire model.
  const subAgentServed = new Set(subAgentModels.map(servedModel).filter(Boolean));
  const requestEvents = events
    .filter(event => event?.type === "firewall.model_routing" && event.provenance?.component === "firewall" && event.data?.stage === "request")
    .map(event => event.data)
    .filter(data => data.purpose !== CLASSIFIER_PURPOSE && !subAgentRequestIds.has(idString(data.requestId)) && !subAgentServed.has(servedModel(data.requestedModel)));
  const n2Problems = [];
  if (!mainRequests.length) n2Problems.push("no main-agent token-usage records");
  const offProvider = mainRequests.filter(request => request?.provider !== provider || undatedModel(request?.model) !== wireModel);
  if (offProvider.length)
    n2Problems.push(
      `token-usage record(s) not on ${provider} ${wireModel || "<no wire model>"}: ${offProvider
        .slice(0, MAX_OBSERVED)
        .map(request => `${request?.provider ?? "<no provider>"} ${request?.model ?? "<no model>"}`)
        .join(", ")}`
    );
  if (!requestEvents.length) n2Problems.push("no main-agent firewall model_routing request events");
  const offEvents = requestEvents.filter(data => data.provider !== provider || data.requestedModel !== wireModel);
  if (offEvents.length)
    n2Problems.push(
      `request event(s) not on ${provider} ${wireModel || "<no wire model>"}: ${offEvents
        .slice(0, MAX_OBSERVED)
        .map(data => `${data.provider ?? "<no provider>"} ${data.requestedModel ?? "<no model>"}`)
        .join(", ")}`
    );
  if (n2Problems.length) fail("N2", n2Problems.join("; "));
  else pass("N2", `all ${mainRequests.length} main-agent request(s) and ${requestEvents.length} request event(s) used ${provider} ${wireModel}`);

  // N3: the native endpoint served the model with complete routing metadata.
  const endpoints = reflectEndpointsFor(reflect, provider);
  const configured = endpoints.find(endpoint => endpoint?.configured === true);
  const n3Problems = [];
  if (!configured) n3Problems.push(`/reflect has no configured ${provider} endpoint (observed: ${endpoints.length ? endpoints.map(endpoint => `configured=${endpoint?.configured}`).join(", ") : "none"})`);
  else {
    const models = Array.isArray(configured.models) ? configured.models : [];
    if (!wireModel || !models.includes(wireModel)) n3Problems.push(`${provider} endpoint does not list ${wireModel || "<no wire model>"} (models: ${models.slice(0, MAX_OBSERVED).join(", ") || "none"})`);
    const metadata = (Array.isArray(configured.routing_models) ? configured.routing_models : []).filter(entry => entry?.model_id === wireModel);
    if (metadata.length !== 1 || metadata[0].candidate_metadata_complete !== true) n3Problems.push(`${provider} endpoint has no complete routing metadata for ${wireModel || "<no wire model>"}`);
  }
  if (n3Problems.length) fail("N3", n3Problems.join("; "));
  else pass("N3", `${provider} endpoint ${configured.base_url ?? "<no base_url>"} lists ${wireModel} with complete routing metadata`);
  return results;
}

/**
 * H2: the proxy-selected effort is the effort this smoke exists to cover.
 * @param {{ events: any[], expectedEffort: string }} evidence
 * @returns {RoutingAssertionResults}
 */
function evaluateSelectedEffortCoverage({ events, expectedEffort }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [], info: [] };
  const selection = events.filter(event => event?.type === "firewall.model_routing" && event.provenance?.component === "firewall" && event.data?.stage === "selection" && event.data?.selectedModel).at(-1)?.data;
  const selectedEffort = selection?.selectedEffort ?? null;
  if (selectedEffort === expectedEffort) results.passes.push(`PASS H2 proxy-selected effort ${selectedEffort} is the covered effort`);
  else results.failures.push(`FAIL H2 proxy-selected effort ${selectedEffort ?? "null"}, expected ${expectedEffort}: this run does not cover the ${expectedEffort} path`);
  return results;
}

/**
 * H3: every main-agent request the proxy forwarded carried the selected effort.
 * @param {{ events: any[], subAgentModels?: string[], subAgentRequestIds?: Set<string> }} evidence
 * @returns {RoutingAssertionResults}
 */
function evaluateRequestedEffort({ events, subAgentModels = [], subAgentRequestIds = new Set() }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [], info: [] };
  const routing = events.filter(event => event?.type === "firewall.model_routing" && event.provenance?.component === "firewall");
  const selection = routing.filter(event => event.data?.stage === "selection" && event.data?.selectedModel).at(-1)?.data;
  const selectedEffort = selection?.selectedEffort ?? null;
  const subAgentServed = new Set(subAgentModels.map(servedModel).filter(Boolean));
  const requests = routing
    .map(event => event.data)
    .filter(data => data?.stage === "request" && data.purpose !== CLASSIFIER_PURPOSE && !subAgentRequestIds.has(idString(data.requestId)) && !subAgentServed.has(servedModel(data.requestedModel)));
  if (!requests.length) {
    results.failures.push("FAIL H3 no main-agent firewall model_routing request events to check the requested effort");
    return results;
  }
  const mismatched = requests.filter(data => (data.requestedEffort ?? null) !== selectedEffort);
  if (mismatched.length) {
    const shown = mismatched
      .slice(0, MAX_OBSERVED)
      .map(data => `${data.requestId ?? "<no request id>"} requested=${data.requestedEffort ?? "null"} selected=${selectedEffort ?? "null"}`)
      .join(", ");
    const observed = mismatched.length > MAX_OBSERVED ? `${shown}, … (${mismatched.length} total)` : shown;
    results.failures.push(`FAIL H3 ${mismatched.length} of ${requests.length} main-agent request(s) did not request the selected effort: ${observed}`);
  } else {
    results.passes.push(`PASS H3 all ${requests.length} main-agent request(s) requested the selected effort ${selectedEffort ?? "null"}`);
  }
  return results;
}

/** @param {unknown} value @returns {number | undefined} */
function finiteNumber(value) {
  return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

/** @param {any} steering @returns {string} */
function steeringKey(steering) {
  return `${steering?.type ?? "<no type>"}@${steering?.threshold ?? "<no threshold>"}`;
}

/** @param {any} delivery @returns {boolean} */
function isCreditLittleLeft(delivery) {
  return delivery?.type === "ai_credit" && delivery?.trigger === "little_left";
}

const STEERING_DELIVERY_FIELDS = ["type", "trigger", "threshold", "conversation", "first"];

/**
 * True when both deliveries carry every field and agree on each; `null`
 * equals only `null`, and a missing field is a mismatch.
 * @param {any} expected @param {any} actual @returns {boolean}
 */
function steeringDeliveriesMatch(expected, actual) {
  if (!expected || typeof expected !== "object" || !actual || typeof actual !== "object") return false;
  return STEERING_DELIVERY_FIELDS.every(field => Object.hasOwn(expected, field) && Object.hasOwn(actual, field) && expected[field] === actual[field]);
}

/** @param {any} delivery @returns {string} */
function describeDelivery(delivery) {
  if (!delivery || typeof delivery !== "object") return "<none>";
  return STEERING_DELIVERY_FIELDS.map(field => `${field}=${Object.hasOwn(delivery, field) ? JSON.stringify(delivery[field]) : "<missing>"}`).join(" ");
}

/** @param {any} request @returns {number | undefined} */
function creditsBefore(request) {
  const total = finiteNumber(request?.ai_credits_total);
  const thisResponse = finiteNumber(request?.ai_credits_this_response);
  return total !== undefined && thisResponse !== undefined ? Number((total - thisResponse).toFixed(6)) : undefined;
}

/**
 * Whether AWF never places a budget notice on a request to this path (AWF
 * `isSteeringExcluded`): evaluation evidence (`/decisions`), token-counting
 * routes and Responses compaction.
 * @param {unknown} requestPath @returns {boolean}
 */
function isSteeringExcludedPath(requestPath) {
  if (typeof requestPath !== "string") return false;
  let pathname;
  try {
    pathname = new URL(requestPath, "https://localhost").pathname.replace(/\/+$/, "");
  } catch {
    return false;
  }
  return pathname.endsWith("/decisions") || /(?:\/(?:count[_-]tokens|input_tokens)|:countTokens)(?::(?:rawPredict|streamRawPredict))?$/i.test(pathname) || pathname.endsWith("/responses/compact");
}

/** @param {unknown} status @returns {boolean} */
function isSuccessStatus(status) {
  const code = Number(status);
  return code >= 200 && code < 300;
}

/** @param {any} request @param {string} [key] @returns {string} */
function describeNotice(request, key = steeringKey(request?.steering)) {
  const total = finiteNumber(request?.ai_credits_total);
  return `${key ? `${key} ` : ""}request=${requestId(request) || "<none>"} status=${request?.status ?? "<none>"} total_before=${creditsBefore(request) ?? "<unknown>"} total_after=${total ?? "<unknown>"}`;
}

/** @param {any[]} requests @returns {string} */
function describeNotices(requests) {
  if (!requests.length) return "none";
  const shown = requests
    .slice(0, MAX_OBSERVED)
    .map(request => describeNotice(request))
    .join(", ");
  return requests.length > MAX_OBSERVED ? `${shown}, … (${requests.length} total)` : shown;
}

/**
 * Evaluate AWF AI-credit steering evidence (T1–T3). Reads only proxy- and
 * runner-written records: the api-proxy token-usage log, the unified session
 * and the api-proxy model-routing log.
 * @param {{ events: any[], requests: any[], routingRecords?: any[], expectations: { steering: SteeringExpectation, executionOutcome?: string } }} input
 * @returns {RoutingAssertionResults}
 */
function evaluateSteeringEvidence({ events, requests, routingRecords = [], expectations }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [] };
  /** @param {string} id @param {string} message */
  const pass = (id, message) => results.passes.push(`PASS ${id} ${message}`);
  /** @param {string} id @param {string} message */
  const fail = (id, message) => results.failures.push(`FAIL ${id} ${message}`);

  const configured = expectations.steering?.maxAiCredits;
  const budgetValid = typeof configured === "number" && Number.isInteger(configured) && configured >= 1;
  const budget = budgetValid ? Math.min(configured, AI_CREDITS_HARD_CAP) : NaN;
  const budgetProblem = `steering.maxAiCredits must be an integer of 1 or more, got ${configured ?? "<none>"}`;

  // The classifier counts toward the budget but never carries a notice.
  const agentTraffic = requests.filter(request => !isClassifierRequest(request));
  const notices = agentTraffic.filter(request => request?.steering && typeof request.steering === "object");
  const sessionUsage = events.filter(event => event?.type === "firewall.token_usage" && event.provenance?.component === "firewall" && event.provenance?.phase === "agent");
  const sessionNotices = sessionUsage.filter(event => event.data?.steering && typeof event.data.steering === "object");
  const describeSessionNotices = () => (sessionNotices.length ? sessionNotices.map(event => `${steeringKey(event.data.steering)} request=${eventRequestId(event) || "<none>"}`).join(", ") : "none");

  // T1: the 80% notice, or a little_left delivery, reached the main agent and
  // both logs agree on it. On a small budget AWF can send little_left before
  // 80%; the agent then stops and no threshold is ever crossed. The session
  // `steeringDelivery` must equal the token-usage `steering_delivery` on all
  // five fields; nulls compare as nulls and a missing field is a mismatch.
  const t1Problems = [];
  const credit80 = notices.filter(request => request.steering.type === "ai_credit" && Number(request.steering.threshold) === 80);
  const credit80Delivered = credit80.find(request => Number(request.status) === 200);
  const littleLeft = agentTraffic.filter(request => isCreditLittleLeft(request?.steering_delivery));
  const littleLeftDelivered = littleLeft.filter(request => isSuccessStatus(request.status));
  const littleLeftMatched = littleLeftDelivered.find(request => {
    const id = requestId(request);
    return Boolean(id) && sessionUsage.some(event => eventRequestId(event) === id && steeringDeliveriesMatch(request.steering_delivery, event.data?.steeringDelivery));
  });
  const describeLittleLeft = (/** @type {any[]} */ list) => (list.length ? list.map(request => describeNotice(request, "ai_credit@little_left")).join(", ") : "none");
  if (!credit80Delivered && !littleLeftMatched) {
    if (credit80.length) t1Problems.push(`ai_credit@80 notice only on non-200 response(s), so it never reached the model`);
    else if (!littleLeft.length) t1Problems.push(`no ai_credit@80 notice or ai_credit little_left delivery in token-usage.jsonl`);
    if (littleLeft.length && !littleLeftDelivered.length) t1Problems.push(`ai_credit little_left delivery only on non-2xx response(s), so it never reached the model`);
    else if (littleLeftDelivered.length) {
      for (const request of littleLeftDelivered) {
        const id = requestId(request);
        const mismatched = id ? sessionUsage.filter(event => eventRequestId(event) === id && event.data?.steeringDelivery) : [];
        if (mismatched.length) {
          t1Problems.push(
            `session steeringDelivery for request=${id} (${mismatched.map(event => describeDelivery(event.data.steeringDelivery)).join("; ")}) does not match token-usage.jsonl steering_delivery (${describeDelivery(request.steering_delivery)})`
          );
        } else t1Problems.push(`no session firewall.token_usage event carries the ai_credit little_left delivery for request=${id || "<none>"}`);
      }
    }
  }
  const noticeKey = (id, steering) => JSON.stringify([id, steeringKey(steering)]);
  const tokenNoticeKeys = new Set(notices.map(request => noticeKey(requestId(request), request.steering)));
  for (const request of notices) {
    const id = requestId(request);
    const matching = sessionUsage.filter(event => eventRequestId(event) === id);
    if (!id) t1Problems.push(`notice ${steeringKey(request.steering)} has no request_id`);
    else if (!matching.length) t1Problems.push(`no session firewall.token_usage event for notice ${steeringKey(request.steering)} request=${id}`);
    else if (!matching.some(event => steeringKey(event.data?.steering) === steeringKey(request.steering))) {
      t1Problems.push(`session event for request=${id} carries steering ${matching.map(event => steeringKey(event.data?.steering)).join(", ")}, expected ${steeringKey(request.steering)}`);
    }
  }
  const unmatchedSession = sessionNotices.filter(event => !tokenNoticeKeys.has(noticeKey(eventRequestId(event), event.data.steering)));
  if (unmatchedSession.length) t1Problems.push(`session notice(s) with no matching token-usage.jsonl record: ${unmatchedSession.map(event => `${steeringKey(event.data.steering)} request=${eventRequestId(event) || "<none>"}`).join(", ")}`);
  const started = events.filter(event => event?.type === "subagent.started");
  if (started.length) t1Problems.push(`${started.length} subagent.started event(s), so a notice may have gone to a sub-agent: ${describeEvents(started)}`);
  if (t1Problems.length) {
    fail("T1", `${t1Problems.join("; ")}; observed token-usage notices: ${describeNotices(notices)}; observed little_left deliveries: ${describeLittleLeft(littleLeft)}; observed session notices: ${describeSessionNotices()}`);
  } else if (credit80Delivered) pass("T1", `main agent received ${describeNotice(credit80Delivered)}; session event matches; no sub-agents`);
  else pass("T1", `main agent received ${describeNotice(littleLeftMatched, "ai_credit@little_left")} before any threshold notice; session event matches; no sub-agents`);
  const t1PassedOnLittleLeft = !t1Problems.length && !credit80Delivered && Boolean(littleLeftMatched);

  // T2: each (type, threshold) once, on a known threshold, and never early.
  // Order is not checked: AWF sends the highest pending threshold first.
  // Uses the legacy `steering` records, written at most once per threshold per
  // run; `steering_delivery` repeats each notice once per conversation. A run
  // steered by little_left before 80% has no threshold notices, but only if no
  // 2xx main-agent request started at or above 80%: AWF ranks little_left just
  // above the highest threshold already crossed, so it still sends the 80%
  // notice on the next 2xx request. Every 2xx request must carry accounting.
  // Requests AWF never steers (/decisions, token counting, /responses/compact)
  // cannot carry the notice, so they are ignored here.
  const t2Problems = [];
  if (!notices.length && !t1PassedOnLittleLeft) t2Problems.push("no steering notices to check");
  else if (!notices.length) {
    if (!budgetValid) t2Problems.push(budgetProblem);
    else {
      const required = (STEERING_THRESHOLDS[0] / 100) * budget;
      // A 2xx request without accounting may have started past 80%, so the
      // exception cannot be verified; non-2xx requests never reached the model.
      const steerable = agentTraffic.filter(request => isSuccessStatus(request?.status) && !isSteeringExcludedPath(request?.path));
      const unaccounted = steerable.filter(request => creditsBefore(request) === undefined);
      if (unaccounted.length) {
        t2Problems.push(
          `no ai_credit@${STEERING_THRESHOLDS[0]} notice, but ${unaccounted.length} 2xx main-agent request(s) lack numeric ai_credits_total/ai_credits_this_response, so they cannot be shown to have started below ${STEERING_THRESHOLDS[0]}% of ${budget}: ${unaccounted
            .slice(0, MAX_OBSERVED)
            .map(request => describeNotice(request, ""))
            .join(", ")}`
        );
      }
      // A non-2xx request never delivers its notice (AWF keeps it pending for
      // the next request), so only 2xx requests can have missed the notice.
      const missed = steerable.filter(request => {
        const before = creditsBefore(request);
        return before !== undefined && before + CREDIT_EPSILON >= required;
      });
      if (missed.length) {
        t2Problems.push(
          `no ai_credit@${STEERING_THRESHOLDS[0]} notice, but ${missed.length} 2xx main-agent request(s) started at or above ${STEERING_THRESHOLDS[0]}% of ${budget} (${Number(required.toFixed(6))}): ${missed
            .slice(0, MAX_OBSERVED)
            .map(request => describeNotice(request, ""))
            .join(", ")}`
        );
      }
    }
  }
  /** @type {Map<string, number>} */
  const counts = new Map();
  for (const request of notices) counts.set(steeringKey(request.steering), (counts.get(steeringKey(request.steering)) ?? 0) + 1);
  const repeated = [...counts].filter(([, count]) => count > 1);
  if (repeated.length) t2Problems.push(`repeated notice(s): ${repeated.map(([key, count]) => `${key} x${count}`).join(", ")}`);
  const unknown = notices.filter(request => !STEERING_THRESHOLDS.includes(request.steering.threshold));
  if (unknown.length) t2Problems.push(`threshold(s) outside [${STEERING_THRESHOLDS.join(", ")}]: ${[...new Set(unknown.map(request => steeringKey(request.steering)))].join(", ")}`);
  const creditNotices = notices.filter(request => request.steering.type === "ai_credit");
  if (creditNotices.length && !budgetValid) t2Problems.push(budgetProblem);
  else {
    for (const request of creditNotices) {
      const total = finiteNumber(request.ai_credits_total);
      const thisResponse = finiteNumber(request.ai_credits_this_response);
      const threshold = Number(request.steering.threshold);
      if (total === undefined || thisResponse === undefined) {
        t2Problems.push(`notice ${steeringKey(request.steering)} request=${requestId(request) || "<none>"} lacks numeric ai_credits_total/ai_credits_this_response`);
        continue;
      }
      const required = (threshold / 100) * budget;
      if (total - thisResponse + CREDIT_EPSILON < required) t2Problems.push(`early notice ${describeNotice(request)}: total before the request is below ${threshold}% of ${budget} (${Number(required.toFixed(6))})`);
    }
  }
  if (t2Problems.length) fail("T2", `${t2Problems.join("; ")}; observed notices: ${describeNotices(notices)}`);
  else if (!notices.length) pass("T2", `no threshold notices: the main agent was steered by an ai_credit little_left delivery before 80% of ${budget}`);
  else pass("T2", `${notices.length} notice(s), each once and at or above its threshold of ${budget}: ${describeNotices(notices)}`);

  // T3: the run ended under budget, without a budget rejection, and succeeded.
  const t3Problems = [];
  const totals = requests.map(request => finiteNumber(request?.ai_credits_total)).filter(value => value !== undefined);
  const finalTotal = totals.length ? totals.reduce((a, b) => Math.max(a, b), -Infinity) : undefined;
  if (!budgetValid) t3Problems.push(budgetProblem);
  if (finalTotal === undefined) t3Problems.push("no ai_credits_total in token-usage.jsonl");
  else if (budgetValid && finalTotal >= budget) t3Problems.push(`final ai_credits_total ${finalTotal} is at or above the budget ${budget}`);
  /** @param {any} record */
  const isBudgetFailure = record => record?.stage === "failure" && record?.code === AI_CREDITS_LIMIT_CODE;
  const routingFailures = routingRecords.filter(isBudgetFailure);
  const sessionFailures = events.filter(event => event?.type === "firewall.model_routing" && event.provenance?.component === "firewall" && isBudgetFailure(event.data));
  if (routingFailures.length) t3Problems.push(`${routingFailures.length} ${AI_CREDITS_LIMIT_CODE} failure record(s) in model-routing.jsonl`);
  if (sessionFailures.length) t3Problems.push(`${sessionFailures.length} ${AI_CREDITS_LIMIT_CODE} firewall.model_routing failure event(s) in the session`);
  if (expectations.executionOutcome !== "success") t3Problems.push(`agent execution outcome is ${expectations.executionOutcome || "<empty>"}, expected success`);
  if (t3Problems.length) fail("T3", t3Problems.join("; "));
  else pass("T3", `final ai_credits_total ${finalTotal} is below the budget ${budget}; no budget rejection; agent execution succeeded`);

  return results;
}

/**
 * Whether the smoke opted in to the unified-session contract: a `true`
 * inventory flag or an explicit `resolutionRoles` array. `false` does not opt in.
 * @param {SessionContractExpectations} expectations
 * @returns {boolean}
 */
function hasSessionContract(expectations) {
  return expectations.expectModelInventory === true || expectations.copilotInventory === true || Array.isArray(expectations.resolutionRoles) || Array.isArray(expectations.requiredSubAgents);
}

/** @param {any} inventory @returns {string} */
function describeInventoryEndpoints(inventory) {
  const endpoints = Array.isArray(inventory?.data?.endpoints) ? inventory.data.endpoints : [];
  if (!endpoints.length) return "none";
  return endpoints.map(endpoint => `${endpoint?.provider ?? "<no provider>"} configured=${endpoint?.configured} models=${Array.isArray(endpoint?.models) ? endpoint.models.length : "<none>"}`).join(", ");
}

/** @param {any[]} resolutions @returns {string} */
function describeResolutions(resolutions) {
  if (!resolutions.length) return "none";
  return resolutions.map(event => `${event.data?.role ?? "<no role>"}: ${event.data?.configured_model ?? "<none>"} -> ${event.data?.resolved_model || "<none>"} (${event.data?.status ?? "<no status>"})`).join(", ");
}

/**
 * Evaluate the unified-session contract (U1–U3). Every expectation is explicit
 * per smoke; nothing is inferred from sub-agent declarations.
 * @param {{ events: any[], expectations: SessionContractExpectations }} input
 * @returns {RoutingAssertionResults}
 */
function evaluateSessionContract({ events, expectations }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [], info: [] };
  /** @param {string} id @param {string} message */
  const pass = (id, message) => results.passes.push(`PASS ${id} ${message}`);
  /** @param {string} id @param {string} message */
  const fail = (id, message) => results.failures.push(`FAIL ${id} ${message}`);

  // U1: the collector reported no data it had to drop.
  const warnings = events.filter(event => event?.type === "session.collection_warning");
  if (warnings.length) {
    const groups = new Map();
    for (const event of warnings) {
      const code = event.data?.code ?? "<no code>";
      const source = event.data?.path ?? "<no path>";
      const key = JSON.stringify([code, source]);
      const group = groups.get(key) ?? { code, source, count: 0, line: undefined };
      group.count++;
      group.line ??= event.data?.line;
      groups.set(key, group);
    }
    const observed = [...groups.values()].map(group => `${group.code} in ${group.source} (${group.count} occurrence(s)${group.line === undefined ? "" : `, example line ${group.line}`})`);
    fail("U1", `${warnings.length} session.collection_warning event(s): ${observed.join(", ")}`);
  } else pass("U1", "no session.collection_warning events");

  // U2: exactly one agent-phase model inventory (the collector can also add
  // detection-phase inventories and one per candidate group).
  if (expectations.expectModelInventory || expectations.copilotInventory) {
    const inventories = events.filter(event => event?.type === "model.inventory");
    const agentInventories = inventories.filter(event => event.provenance?.phase === "agent");
    const observed = inventories.map(event => `${event.provenance?.phase ?? "<no phase>"} ${event.provenance?.path ?? "<no path>"}`).join(", ") || "none";
    if (agentInventories.length !== 1) {
      fail("U2", `expected exactly 1 agent-phase model.inventory, observed ${agentInventories.length}; model.inventory events: ${observed}`);
    } else {
      const inventory = agentInventories[0];
      const source = inventory.provenance?.path ?? "<no path>";
      const inventoryEndpoints = Array.isArray(inventory.data?.endpoints) ? inventory.data.endpoints : [];
      const copilot = inventoryEndpoints.find(endpoint => endpoint?.provider === "copilot");
      const copilotModels = Array.isArray(copilot?.models) ? copilot.models.length : 0;
      const nativeProvider = expectations.nativeProvider;
      const native = nativeProvider ? inventoryEndpoints.find(endpoint => endpoint?.provider === nativeProvider && endpoint?.configured === true) : undefined;
      const nativeModels = Array.isArray(native?.models) ? native.models.length : 0;
      if (expectations.copilotInventory && (copilot?.configured !== true || !copilotModels)) {
        fail("U2", `agent-phase model.inventory from ${source} has no configured copilot endpoint with models; observed endpoints: ${describeInventoryEndpoints(inventory)}`);
      } else if (nativeProvider && !nativeModels) {
        fail("U2", `agent-phase model.inventory from ${source} has no configured ${nativeProvider} endpoint with models; observed endpoints: ${describeInventoryEndpoints(inventory)}`);
      } else if (nativeProvider) {
        pass("U2", `one agent-phase model.inventory from ${source}; ${nativeProvider} endpoint configured with ${nativeModels} model(s)`);
      } else {
        pass("U2", `one agent-phase model.inventory from ${source}${expectations.copilotInventory ? `; copilot endpoint configured with ${copilotModels} model(s)` : ""}`);
      }
    }
  } else (results.info ??= []).push("U2 not evaluated: neither expectModelInventory nor copilotInventory is true");

  // U3: each required role recorded exactly one successful model resolution.
  const roles = expectations.resolutionRoles ?? [];
  const resolutions = events.filter(event => event?.type === "model.resolution");
  const u3Problems = [];
  for (const role of roles) {
    const forRole = resolutions.filter(event => event.data?.role === role);
    if (!forRole.length) {
      u3Problems.push(`no model.resolution for role ${role}`);
      continue;
    }
    if (forRole.length > 1) {
      u3Problems.push(`expected exactly 1 model.resolution for role ${role}, observed ${forRole.length}`);
      continue;
    }
    const data = forRole[0].data ?? {};
    if (!RESOLVED_STATUSES.includes(data.status)) u3Problems.push(`role ${role} status is ${data.status ?? "<none>"}${data.cause ? ` (cause ${data.cause})` : ""}, expected exact or resolved`);
    else if (data.resolved_model === null || data.resolved_model === undefined || data.resolved_model === "") u3Problems.push(`role ${role} has no resolved_model`);
  }
  if (u3Problems.length) fail("U3", `${u3Problems.join("; ")}; observed model.resolution: ${describeResolutions(resolutions)}`);
  else if (roles.length) pass("U3", `model.resolution recorded for ${describeResolutions(resolutions.filter(event => roles.includes(event.data?.role)))}`);
  else pass("U3", `no model.resolution roles required; observed model.resolution: ${describeResolutions(resolutions)}`);

  // U4: each required sub-agent was invoked, every invocation completed, none
  // failed, and its recorded model is not an unresolved expression or placeholder.
  const subagentEvents = subagentLifecycleEvents(events);
  for (const name of expectations.requiredSubAgents ?? []) {
    const label = `sub-agent ${name}`;
    const { started, activity } = subAgentLifecycle(subagentEvents, name);
    const failed = subagentEvents.filter(event => event.type === "subagent.failed" && (activity.includes(event) || event.data?.agentName === name));
    const completedKeys = new Set(activity.filter(event => event.type === "subagent.completed" && event.data?.cancelled !== true).map(invocationKey));
    const incomplete = started.filter(event => !completedKeys.has(invocationKey(event)));
    const models = [
      ...new Set([...activity, ...failed].flatMap(event => [event.data?.model, event.data?.selectedModel, event.data?.resolvedModel, event.data?.firstDispatchedModel]).filter(value => typeof value === "string" && value !== "")),
    ];
    const unresolved = models.filter(model => /\$\{\{|__GH_AW_/.test(model));
    const u4Problems = [];
    if (!started.length) u4Problems.push("never started (no subagent.started)");
    if (failed.length) u4Problems.push(`${failed.length} subagent.failed event(s)${failed.map(event => (event.data?.error ? `: ${String(event.data.error).slice(0, 200)}` : "")).join("")}`);
    if (started.length && incomplete.length) u4Problems.push(`${incomplete.length} of ${started.length} invocation(s) have no subagent.completed`);
    if (started.length && !models.length) u4Problems.push("no model recorded on its lifecycle events");
    if (unresolved.length) u4Problems.push(`unresolved model expression(s) [${unresolved.join(", ")}]`);
    if (u4Problems.length) fail("U4", `${label}: ${u4Problems.join("; ")}; observed events: ${describeEvents(started.length ? [...new Set([...activity, ...failed])] : subagentEvents)}`);
    else pass("U4", `${label} started ${started.length} time(s) and completed on model(s) [${models.join(", ")}]`);
  }

  return results;
}

/**
 * @param {string} file
 * @param {string[]} problems
 * @returns {any[]}
 */
function readJsonl(file, problems) {
  const records = [];
  let content;
  try {
    content = fs.readFileSync(file, "utf8");
  } catch (error) {
    problems.push(`failed to read ${file}: ${getErrorMessage(error)}`);
    return records;
  }
  for (const event of iterateJsonlEvents(content)) {
    if (event.type === "json") records.push(event.value);
    else if (event.reason !== "blank") problems.push(`${file}:${event.lineNumber} is not valid JSON: ${getErrorMessage(event.error)}`);
  }
  return records;
}

/**
 * Collect evidence from the gh-aw temp directory. Post-steps run before the
 * usage-artifact step writes aw_session.jsonl, so the unified session is built first.
 * With `sessionOnly`, only the unified session is read.
 * @param {{ rootDir?: string, engine?: string, buildSession?: boolean, withRoutingRecords?: boolean, sessionOnly?: boolean, requireProtectedTokenUsage?: boolean }} [options]
 * @returns {{ events: any[], requests: any[], routingRecords: any[], reflect: any, problems: string[], sessionFound: boolean }}
 */
function collectModelRoutingEvidence({ rootDir = DEFAULT_ROOT_DIR, engine, buildSession = true, withRoutingRecords = false, sessionOnly = false, requireProtectedTokenUsage = false } = {}) {
  /** @type {string[]} */
  const problems = [];
  if (buildSession) {
    try {
      const { writeUnifiedSession } = require("./unified_session.cjs");
      writeUnifiedSession({ rootDir, ...(engine ? { engine } : {}) });
    } catch (error) {
      problems.push(`failed to build the unified session: ${getErrorMessage(error)}`);
    }
  }

  let events = [];
  const sessionFile = path.join(rootDir, SESSION_PATH);
  const sessionFound = fs.existsSync(sessionFile);
  if (sessionFound) events = readJsonl(sessionFile, problems);
  else problems.push(`missing ${SESSION_PATH}`);
  if (sessionOnly) return { events, requests: [], routingRecords: [], reflect: null, problems, sessionFound };

  let requests = [];
  const tokenPaths = requireProtectedTokenUsage ? PROTECTED_TOKEN_USAGE_PATHS : TOKEN_USAGE_PATHS;
  const tokenFile = tokenPaths.map(file => path.join(rootDir, file)).find(file => fs.existsSync(file));
  if (tokenFile) {
    requests = readJsonl(tokenFile, problems).filter(record => record && typeof record === "object" && !Array.isArray(record) && (record.event === undefined || record.event === "token_usage"));
  } else {
    problems.push(`missing ${requireProtectedTokenUsage ? "protected " : ""}api-proxy token-usage.jsonl (looked in ${tokenPaths.join(", ")})`);
  }

  // model-routing.jsonl is read only for the steering checks (T3), which look
  // for budget rejections in it; a missing file is not an evidence problem.
  let routingRecords = [];
  const routingFile = withRoutingRecords ? MODEL_ROUTING_PATHS.map(file => path.join(rootDir, file)).find(file => fs.existsSync(file)) : undefined;
  if (routingFile) routingRecords = readJsonl(routingFile, problems).filter(record => record && typeof record === "object" && !Array.isArray(record));

  let reflect = null;
  const reflectFile = REFLECT_PATHS.map(file => path.join(rootDir, file)).find(file => fs.existsSync(file));
  if (reflectFile) {
    try {
      reflect = JSON.parse(fs.readFileSync(reflectFile, "utf8"));
    } catch (error) {
      problems.push(`${reflectFile} is not valid JSON: ${getErrorMessage(error)}`);
    }
  }
  return { events, requests, routingRecords, reflect, problems, sessionFound };
}

/**
 * Append U1–U3 to `results`, or note that they were not evaluated when the
 * session file is missing (E2 already reports that).
 * @param {RoutingAssertionResults} results
 * @param {{ events: any[], sessionFound: boolean }} evidence
 * @param {SessionContractExpectations} expectations
 */
function appendSessionContract(results, evidence, expectations) {
  if (!evidence.sessionFound) {
    (results.info ??= []).push(`U1–U3 not evaluated: missing ${SESSION_PATH}`);
    return;
  }
  const contract = evaluateSessionContract({ events: evidence.events, expectations });
  results.passes.push(...contract.passes);
  results.failures.push(...contract.failures);
  (results.info ??= []).push(...(contract.info ?? []));
}

/**
 * Collect evidence and evaluate all checks.
 * @param {RoutingExpectations & { rootDir?: string, engine?: string, buildSession?: boolean }} options
 * @returns {RoutingAssertionResults}
 */
function checkModelRoutingEvidence(options) {
  const { rootDir, engine, buildSession, ...expectations } = options;
  const requireProtectedTokenUsage = (expectations.subAgents ?? []).some(isRoutedSubAgent);
  const evidence = collectModelRoutingEvidence({ rootDir, engine, buildSession, withRoutingRecords: Boolean(expectations.steering), requireProtectedTokenUsage });
  const { results, exclusiveSubAgentModels, correlatedRequestIds } = evaluateModelRoutingEvidenceWithExclusions({
    events: evidence.events,
    requests: evidence.requests,
    reflect: evidence.reflect,
    expectations,
  });
  if (evidence.problems.length) results.failures.unshift(...evidence.problems.map(problem => `FAIL E2 evidence: ${problem}`));
  else results.passes.unshift("PASS E2 evidence: unified session and api-proxy token usage present");
  if (expectations.expectSelectedEffort) {
    const coverage = evaluateSelectedEffortCoverage({ events: evidence.events, expectedEffort: expectations.expectSelectedEffort });
    results.passes.push(...coverage.passes);
    results.failures.push(...coverage.failures);
  }
  if (expectations.expectRequestedEffortMatchesSelection) {
    const applied = evaluateRequestedEffort({ events: evidence.events, subAgentModels: exclusiveSubAgentModels, subAgentRequestIds: correlatedRequestIds });
    results.passes.push(...applied.passes);
    results.failures.push(...applied.failures);
  }
  if (hasSessionContract(expectations)) appendSessionContract(results, evidence, expectations);
  if (expectations.steering) {
    // T4: the existing checks still pass alongside the steering checks.
    const failedIds = [...new Set(results.failures.map(line => line.split(" ")[1]))];
    const steering = evaluateSteeringEvidence({
      events: evidence.events,
      requests: evidence.requests,
      routingRecords: evidence.routingRecords,
      expectations: { steering: expectations.steering, executionOutcome: expectations.executionOutcome },
    });
    results.passes.push(...steering.passes);
    results.failures.push(...steering.failures);
    if (failedIds.length) results.failures.push(`FAIL T4 existing check(s) failed: ${failedIds.join(", ")}`);
    else results.passes.push(`PASS T4 all ${results.passes.length - steering.passes.length} existing check(s) passed`);
  }
  return results;
}

/**
 * @param {any} actionsCore
 * @param {RoutingAssertionResults} results
 * @param {string} label
 */
function reportResults(actionsCore, results, label) {
  for (const line of results.info ?? []) actionsCore.info(line);
  for (const line of results.passes) actionsCore.info(line);
  for (const line of results.failures) actionsCore.error(line);
  if (results.failures.length) {
    actionsCore.setFailed(`${label} smoke assertions failed (${results.failures.length}):\n${results.failures.join("\n")}`);
  } else {
    actionsCore.info(`All ${results.passes.length} ${label.toLowerCase()} smoke assertions passed`);
  }
}

/**
 * Post-step entry point: logs every check and fails the step on any failure.
 * @param {RoutingExpectations & { rootDir?: string, engine?: string, buildSession?: boolean, core?: any }} options
 * @returns {Promise<RoutingAssertionResults>}
 */
async function main(options) {
  const { core: actionsCore = global.core, ...rest } = options;
  const results = checkModelRoutingEvidence(rest);
  reportResults(actionsCore, results, "Model-routing");
  return results;
}

/**
 * Collect the unified session and evaluate E2 (session presence) and U1–U3,
 * without the routing checks.
 * @param {SessionContractExpectations & { rootDir?: string, engine?: string, buildSession?: boolean }} options
 * @returns {RoutingAssertionResults}
 */
function checkSessionContract(options) {
  const { rootDir, engine, buildSession, ...expectations } = options;
  const evidence = collectModelRoutingEvidence({ rootDir, engine, buildSession, sessionOnly: true });
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [], info: [] };
  if (evidence.problems.length) results.failures.push(...evidence.problems.map(problem => `FAIL E2 evidence: ${problem}`));
  else results.passes.push("PASS E2 evidence: unified session present");
  appendSessionContract(results, evidence, expectations);
  return results;
}

/**
 * Post-step entry point for unrouted smokes: logs E2 and U1–U3 and fails the
 * step on any failure.
 * @param {SessionContractExpectations & { rootDir?: string, engine?: string, buildSession?: boolean, core?: any }} options
 * @returns {Promise<RoutingAssertionResults>}
 */
async function sessionContractMain(options) {
  const { core: actionsCore = global.core, ...rest } = options;
  const results = checkSessionContract(rest);
  reportResults(actionsCore, results, "Unified-session");
  return results;
}

const DETECTION_ROOT_DIR = "/tmp/gh-aw/threat-detection";
const DETECTION_RESULT_PATH = "detection_result.json";
const DETECTION_VERDICT_FLAGS = ["prompt_injection", "secret_leak", "malicious_patch"];
const DETECTION_VERDICT_LISTS = ["reasons", "warnings"];
const MODEL_ROUTING_LOG = "model-routing.jsonl";
const RESOLVED_CONFIG_PATH = "sandbox/firewall/audit/awf-resolved-config.json";

/**
 * @typedef {{ detectionModel: string, allowedModels: string[], executionOutcome?: string }} DetectionExpectations
 * @typedef {{ D1?: string[], D2?: string[], D3?: string[] }} DetectionEvidenceProblems
 */

/** @param {any} value @returns {boolean} */
function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

/**
 * Evaluate the threat-detection run's own evidence: detection must complete on
 * its configured model and must not be routed.
 * @param {{ result?: any, requests: any[], routingEvents?: any[], resolvedConfig?: any, problems?: DetectionEvidenceProblems, expectations: DetectionExpectations }} input
 * @returns {RoutingAssertionResults}
 */
function evaluateDetectionEvidence({ result, requests, routingEvents = [], resolvedConfig, problems = {}, expectations }) {
  /** @type {RoutingAssertionResults} */
  const results = { passes: [], failures: [] };
  /** @param {string} id @param {string[]} found @param {string} message */
  const report = (id, found, message) => {
    if (found.length) results.failures.push(`FAIL ${id} ${found.join("; ")}`);
    else results.passes.push(`PASS ${id} ${message}`);
  };

  const allowedList = [...new Set((expectations.allowedModels ?? []).map(servedModel).filter(Boolean))];
  const allowed = new Set(allowedList);
  const detectionModel = servedModel(expectations.detectionModel);

  // D1: the detection step succeeded and the structured result parses with the
  // verdict keys. execution.json stays "started" after success, so it is not used.
  const d1 = [...(problems.D1 ?? [])];
  if (expectations.executionOutcome !== "success") d1.push(`detection execution outcome is ${expectations.executionOutcome || "<empty>"}, expected success`);
  if (!isPlainObject(result)) {
    if (!problems.D1?.length) d1.push(`no parsed ${DETECTION_RESULT_PATH}`);
  } else {
    const badKeys = [...DETECTION_VERDICT_FLAGS.filter(key => typeof result[key] !== "boolean"), ...DETECTION_VERDICT_LISTS.filter(key => !Array.isArray(result[key]))];
    if (badKeys.length) d1.push(`${DETECTION_RESULT_PATH} is missing or has malformed verdict key(s) [${badKeys.join(", ")}]; observed keys: [${Object.keys(result).join(", ")}]`);
  }
  report("D1", d1, `detection completed and ${DETECTION_RESULT_PATH} has verdict keys [${[...DETECTION_VERDICT_FLAGS, ...DETECTION_VERDICT_LISTS].join(", ")}]`);

  // D2: every detection request used the configured detection model, which must
  // be disjoint from the routing candidates.
  const d2 = [...(problems.D2 ?? [])];
  if (!detectionModel) d2.push("no configured detection model to check");
  else if (allowed.has(detectionModel)) d2.push(`configured detection model ${detectionModel} is in allowed-models [${allowedList.join(", ")}]; it must be disjoint from the routing candidates`);
  if (!requests.length) {
    if (!problems.D2?.length) d2.push("no detection requests in the api-proxy token usage");
  } else {
    const offModel = requests.filter(request => servedModel(request?.model) !== detectionModel);
    const routed = requests.filter(request => allowed.has(servedModel(request?.model)));
    if (offModel.length) d2.push(`detection request(s) not on configured model ${detectionModel || "<none>"}: ${describeRequests(offModel)}`);
    if (routed.length) d2.push(`detection request(s) on allowed-models [${allowedList.join(", ")}]: ${describeRequests(routed)}`);
  }
  report("D2", d2, `all ${requests.length} detection request(s) used ${detectionModel}, outside allowed-models [${allowedList.join(", ")}]`);

  // D3: detection was not routed.
  const d3 = [...(problems.D3 ?? [])];
  const classifierRequests = requests.filter(isClassifierRequest);
  if (classifierRequests.length) d3.push(`detection made ${classifierRequests.length} ${CLASSIFIER_PURPOSE} request(s): ${describeRequests(classifierRequests)}`);
  const selections = routingEvents.filter(event => event?.stage === "selection");
  if (selections.length)
    d3.push(
      `detection ${MODEL_ROUTING_LOG} has ${selections.length} selection event(s): ${selections.map(event => `${servedModel(event.wire_model ?? event.selected_model) || "<no model>"} ${normalizeEndpoint(event.endpoint) || "<no endpoint>"}`).join(", ")}`
    );
  if (!isPlainObject(resolvedConfig)) {
    if (!problems.D3?.length) d3.push("no parsed detection AWF resolved config");
  } else {
    const routingKeys = [];
    if (resolvedConfig.modelRouting !== undefined && resolvedConfig.modelRouting !== null) routingKeys.push("modelRouting");
    if (resolvedConfig.experimentalModelRouting === true) routingKeys.push("experimentalModelRouting");
    if (routingKeys.length) d3.push(`detection AWF resolved config has model-routing setting(s) [${routingKeys.join(", ")}]`);
  }
  report("D3", d3, `detection made no ${CLASSIFIER_PURPOSE} request, has no model-routing selection, and its AWF config has no model routing`);

  return results;
}

/**
 * @param {string} file
 * @param {string[]} problems
 * @returns {any}
 */
function readJsonFile(file, problems) {
  if (!fs.existsSync(file)) {
    problems.push(`missing ${file}`);
    return undefined;
  }
  try {
    return JSON.parse(fs.readFileSync(file, "utf8"));
  } catch (error) {
    problems.push(`${file} is not valid JSON: ${getErrorMessage(error)}`);
    return undefined;
  }
}

/**
 * Collect the detection run's own evidence. The detection job copies its AWF
 * proxy and audit logs under the threat-detection directory before post-steps run.
 * @param {{ rootDir?: string }} [options]
 * @returns {{ result: any, requests: any[], routingEvents: any[], resolvedConfig: any, problems: Required<DetectionEvidenceProblems> }}
 */
function collectDetectionEvidence({ rootDir = DETECTION_ROOT_DIR } = {}) {
  /** @type {Required<DetectionEvidenceProblems>} */
  const problems = { D1: [], D2: [], D3: [] };

  const result = readJsonFile(path.join(rootDir, DETECTION_RESULT_PATH), problems.D1);

  /** @type {string[]} */
  const tokenProblems = [];
  let requests = [];
  const tokenFile = TOKEN_USAGE_PATHS.map(file => path.join(rootDir, file)).find(file => fs.existsSync(file));
  if (tokenFile) {
    requests = readJsonl(tokenFile, tokenProblems).filter(record => isPlainObject(record) && (record.event === undefined || record.event === "token_usage"));
  } else {
    tokenProblems.push(`missing api-proxy token-usage.jsonl (looked in ${TOKEN_USAGE_PATHS.join(", ")})`);
  }
  // D3's classifier check reads the same requests, so token-usage problems fail both.
  problems.D2.push(...tokenProblems);
  problems.D3.push(...tokenProblems);

  const routingEvents = [];
  for (const file of [...new Set(TOKEN_USAGE_PATHS.map(tokenPath => path.join(rootDir, path.dirname(tokenPath), MODEL_ROUTING_LOG)))]) {
    if (fs.existsSync(file)) routingEvents.push(...readJsonl(file, problems.D3));
  }

  const resolvedConfig = readJsonFile(path.join(rootDir, RESOLVED_CONFIG_PATH), problems.D3);
  return { result, requests, routingEvents, resolvedConfig, problems };
}

/**
 * Collect detection evidence and evaluate D1–D3.
 * @param {DetectionExpectations & { rootDir?: string }} options
 * @returns {RoutingAssertionResults}
 */
function checkDetectionEvidence(options) {
  const { rootDir, ...expectations } = options;
  const evidence = collectDetectionEvidence({ rootDir });
  return evaluateDetectionEvidence({ ...evidence, expectations });
}

/**
 * Detection-job post-step entry point: logs every check and fails the step on any failure.
 * @param {DetectionExpectations & { rootDir?: string, core?: any }} options
 * @returns {Promise<RoutingAssertionResults>}
 */
async function detectionMain(options) {
  const { core: actionsCore = global.core, ...rest } = options;
  const results = checkDetectionEvidence(rest);
  for (const line of results.passes) actionsCore.info(line);
  for (const line of results.failures) actionsCore.error(line);
  if (results.failures.length) {
    actionsCore.setFailed(`Threat-detection smoke assertions failed (${results.failures.length}):\n${results.failures.join("\n")}`);
  } else {
    actionsCore.info(`All ${results.passes.length} threat-detection smoke assertions passed`);
  }
  return results;
}

module.exports = {
  CLASSIFIER_PURPOSE,
  TOKEN_USAGE_PATHS,
  MODEL_ROUTING_PATHS,
  STEERING_THRESHOLDS,
  servedModel,
  normalizeEndpoint,
  supportedEndpoints,
  supportedEfforts,
  evaluateModelRoutingEvidence,
  evaluateSteeringEvidence,
  evaluateSelectedEffortCoverage,
  evaluateRequestedEffort,
  evaluateNativeProviderEvidence,
  collectModelRoutingEvidence,
  checkModelRoutingEvidence,
  main,
  evaluateSessionContract,
  checkSessionContract,
  sessionContractMain,
  evaluateDetectionEvidence,
  collectDetectionEvidence,
  checkDetectionEvidence,
  detectionMain,
};
