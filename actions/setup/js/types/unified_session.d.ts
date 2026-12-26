import type {
  AgentExecutionData,
  AssistantRefusalData,
  ContextCoverageData,
  ContextInferenceData,
  DetectionResultData,
  EventMetadata,
  HistoryRetrievalData,
  JsonValue,
  MessageData,
  SessionCount,
  SessionCompactionEndData,
  SessionCompactionStartData,
  SessionEvent,
  SessionEventDataMap,
  SessionFileFormatData,
  SessionInitData,
  SessionMetric,
  SessionProvenance,
  SessionResultData,
  ToolExecutionCompleteData,
  ToolExecutionStartData,
} from "./agent_session";

/** Essential accounting projection; parser traces retain their snake_case usage. */
export interface UnifiedSessionUsage {
  totalTokens?: SessionCount;
  inputTokens?: SessionCount;
  outputTokens?: SessionCount;
  reasoningOutputTokens?: SessionCount;
  cacheReadInputTokens?: SessionCount;
  cacheCreationInputTokens?: SessionCount;
  inputTokensIncludeCache?: boolean;
  overflowedTokens?: string[];
}

export interface UnifiedSessionContextData {
  sessionId?: JsonValue;
  parentToolUseId?: JsonValue;
  parentToolCallId?: JsonValue;
  agentId?: JsonValue;
}

export interface UnifiedSessionResultData extends UnifiedSessionContextData, Pick<SessionResultData, "sourceEngine" | "numTurns" | "durationMs" | "totalCostUsd" | "status" | "sourceType" | "errors" | "permissionDenials" | "agentMetrics"> {
  usage?: UnifiedSessionUsage | null;
}

/** Observed engine-native retry progress, not a process attempt or session result. */
export interface EngineRetryData extends UnifiedSessionContextData, Pick<SessionResultData, "sourceEngine" | "sourceType" | "errors"> {
  /** @asType integer @minimum 1 @maximum 9007199254740991 */
  attempt: number;
  maxRetries?: SessionCount;
  backoffMs?: SessionCount;
}

export interface UnifiedMessageData extends Pick<MessageData, "content"> {
  sourceEngine?: string;
  delta?: JsonValue;
  partial?: JsonValue;
  messageId?: JsonValue;
  contentIndex?: JsonValue;
  channel?: JsonValue;
  sessionId?: JsonValue;
  agentId?: JsonValue;
  parentToolUseId?: JsonValue;
  model?: JsonValue;
  apiCallId?: JsonValue;
  interactionId?: JsonValue;
  turnId?: JsonValue;
  parentToolCallId?: JsonValue;
}

export interface DynamicWorkflowTaskData {
  taskId?: string;
  toolCallId?: string;
  taskType?: string;
  workflowName?: string;
  status?: string;
  sessionId?: string;
  parentToolUseId?: string | null;
}

export interface DynamicWorkflowProgressData {
  type?: string;
  index?: SessionCount;
  phaseIndex?: SessionCount;
  agentId?: string;
  model?: string;
  state?: string;
  attempt?: SessionCount;
  startedAt?: SessionMetric;
  queuedAt?: SessionMetric;
  lastProgressAt?: SessionMetric;
}

export interface DynamicWorkflowObservationData extends DynamicWorkflowTaskData {
  usage?: {
    totalTokens?: SessionCount;
    toolUses?: SessionCount;
    durationMs?: SessionMetric;
  };
  tasks?: DynamicWorkflowTaskData[];
  workflowProgress?: DynamicWorkflowProgressData[];
}

/** Runtime observations retain supplied JSON values, including null and false. */
export interface RuntimeObservationData {
  event?: JsonValue;
  level?: JsonValue;
  status?: JsonValue;
  message?: JsonValue;
  reason?: JsonValue;
  requestId?: JsonValue;
}

export interface PluginInstallationData {
  plugin: string;
  repository: string;
  ref: string;
  path: string;
  status: "installed";
}

/** Runner-observed durable state; restoration is distinct from native startup. */
export interface DurableSessionMetadata {
  engine: string;
  storage: "artifact";
  runId: string;
  runAttempt: string;
  parentRunId?: string;
}

export interface DurableRestoreData extends DurableSessionMetadata {
  status: "restored" | "fresh" | "failed";
  artifactId?: string;
}

export interface DurableStartupData extends DurableSessionMetadata {
  status: "resumed" | "fresh";
  sessionId: string;
}

/** AWF API proxy steering event-log observation. */
export interface FirewallSteeringData extends RuntimeObservationData {
  /** Budget percentage of the notice; null for a `little_left` notice. */
  threshold?: JsonValue;
  /** Why AWF sent the notice: `threshold` or `little_left`; absent before per-conversation delivery. */
  trigger?: JsonValue;
  /** Opaque 12-character conversation key, comparable only within the run; null when AWF could not key the conversation. */
  conversation?: JsonValue;
}

/** AWF steering notice delivered on a model request. */
export interface SteeringNotice {
  type: "ai_credit" | "timeout" | "token";
  threshold: 80 | 90 | 95 | 99;
}

interface SteeringDeliveryBase {
  type: "ai_credit" | "timeout";
  /**
   * Opaque per-run conversation key; null when AWF could not key the conversation.
   * @pattern ^[0-9a-f]{12}$
   */
  conversation: string | null;
  /** Whether this was the run's first delivery of the notice. */
  first: boolean;
}

/** Steering notice delivered because a budget percentage was crossed. */
export interface SteeringThresholdDelivery extends SteeringDeliveryBase {
  /** A budget percentage was crossed. */
  trigger: "threshold";
  /** Budget percentage that was crossed. */
  threshold: 80 | 90 | 95 | 99;
}

/** Steering notice delivered because only a few requests' worth of credits, or a few minutes, remain. */
export interface SteeringLittleLeftDelivery extends SteeringDeliveryBase {
  /** Only a few requests' worth of credits, or a few minutes, remain. */
  trigger: "little_left";
  /** Always null: no budget percentage applies. */
  threshold: null;
}

/**
 * One delivery of an AWF steering notice to a conversation; AWF records one per conversation per notice.
 * `threshold` is null exactly when `trigger` is `little_left`.
 * @discriminator trigger
 */
export type SteeringDelivery = SteeringThresholdDelivery | SteeringLittleLeftDelivery;

export interface ModelRoutingData {
  schema?: JsonValue;
  stage?: JsonValue;
  purpose?: JsonValue;
  /** Host-staged sub-agent role name on protected `subagent_selection` records. */
  role?: string;
  attempt?: JsonValue;
  classifier_model?: JsonValue;
  classifier_attempts?: JsonValue;
  classifierModel?: JsonValue;
  classifierEffort?: JsonValue;
  objective?: JsonValue;
  provider?: JsonValue;
  labels?: JsonValue;
  mode?: JsonValue;
  degradedClassification?: JsonValue;
  degradedReason?: JsonValue;
  selectedId?: JsonValue;
  selectedProvider?: JsonValue;
  routed?: JsonValue;
  outcome?: JsonValue;
  selected_model?: JsonValue;
  selected_effort?: JsonValue;
  selectedModel?: JsonValue;
  selectedEffort?: JsonValue;
  /** Selected reasoning effort on protected `subagent_selection` records, or null when omitted. */
  effort?: "none" | "minimal" | "low" | "medium" | "high" | "xhigh" | "max" | null;
  wireModel?: JsonValue;
  endpoint?: JsonValue;
  router?: JsonValue;
  latencyMs?: JsonValue;
  code?: JsonValue;
  requestId?: JsonValue;
  request_id?: JsonValue;
  classifierAttempts?: JsonValue;
  deviations?: JsonValue;
  requestedModel?: JsonValue;
  requestedEffort?: JsonValue;
  /** AWF route choices in rank order; ranks are one-based array positions. */
  rankedChoices?: ModelRoutingRankedChoice[];
  eligibleChoices?: JsonValue;
  catalogueOverlap?: JsonValue;
  /**
   * How many times AWF asked the routing provider for its model list; absent on older AWF releases.
   * @asType integer @minimum 1 @maximum 9007199254740991
   */
  modelListAttempts?: number;
  /**
   * What the run ended up with, such as `loaded`, `empty`, `error`, or `auth_rejected`; absent on older AWF releases.
   * @pattern ^[A-Za-z0-9_.:-]{1,64}$
   */
  modelListResult?: string;
  selectedEndpoint?: JsonValue;
  requestedEndpoint?: JsonValue;
  upstreamEndpoint?: JsonValue;
  /** Request-telemetry dimensions AWF did not observe, such as `model` and `effort`; not unavailable models. */
  unavailable?: string[];
  /** Observed HTTP status, independent of `outcome`. */
  status?: JsonValue;
  /** AWF failure phase, such as `primary` or `bootstrap`; not the collection provenance phase. */
  phase?: JsonValue;
  /** Identifier-only provider or AWF error code on failed request records; absent means unknown. */
  errorCode?: string;
  /** Identifier-only provider or AWF error type on failed request records; absent means unknown. */
  errorType?: string;
  /** Whether a failed request was rejected by the upstream provider or by AWF; absent means unknown. */
  errorSource?: "upstream" | "awf";
  /** Whether AWF selected the model via the router or fallback (`router`/`fallback` for main-agent selection; `router`/`tier_fallback` for `subagent_selection`); absent on older AWF releases. */
  selectionSource?: "router" | "fallback" | "tier_fallback";
  /** Routing failure code that triggered fallback, or null on a router pick; absent on older AWF releases. */
  fallbackReason?: string | null;
  /** Coding tier chosen by the fallback walk, or null on a router pick; absent on older AWF releases. */
  fallbackTier?: "standard" | "premium" | "unclassified" | "lightweight" | "none" | null;
  /** Per-request model recovery metadata recorded by AWF when fallback switched the request away from the requested model. */
  modelFallback?: RequestModelFallback;
}

/** Per-request model recovery metadata recorded by AWF on firewall.model_routing and firewall.token_usage events. */
export interface RequestModelFallback {
  /** @pattern ^[A-Za-z0-9*][A-Za-z0-9._:/*@+-]{0,127}$ */
  model?: string;
  /** @pattern ^[A-Za-z0-9*][A-Za-z0-9._:/*@+-]{0,127}$ */
  fromModel?: string;
  /** @pattern ^[A-Za-z0-9*][A-Za-z0-9._:/*@+-]{0,127}$ */
  requestedModel?: string;
  /** @pattern ^[A-Za-z0-9_.:-]{1,64}$ */
  provider?: string;
  /** @pattern ^[A-Za-z0-9_.:-]{1,64}$ */
  reason?: string;
}

/** Measured or estimated per-pair credits recorded in an adaptive routing selection receipt. */
export interface FirewallAdaptiveRoutingCost {
  credits: number;
  basis: "measured" | "estimated";
}

/** Incumbent transition recorded in an adaptive routing selection receipt. */
export interface FirewallAdaptiveRoutingIncumbent {
  before: string | null;
  after: string | null;
}

/** Concurrency turn, in-flight count, and challenger capacity recorded in an adaptive routing receipt. */
export interface FirewallAdaptiveRoutingConcurrency {
  turn: boolean;
  /** @asType integer */
  in_flight: number;
  capacity: number | null;
}

/** Adaptive routing selection receipt written by the AWF host before the primary starts. */
export interface FirewallAdaptiveRoutingData {
  /** @asType integer */
  v?: number;
  workflow?: string;
  run?: {
    id: string;
    /** @asType integer */
    attempt: number;
  };
  generation?: string | null;
  mode?: "live" | null;
  scope?: string | null;
  role?: "serve" | "test" | "ordinary";
  exploreAllowed?: boolean;
  selected?: string;
  ordinary?: string;
  incumbent?: FirewallAdaptiveRoutingIncumbent | null;
  costs?: Record<string, FirewallAdaptiveRoutingCost>;
  concurrency?: FirewallAdaptiveRoutingConcurrency | null;
  reason?:
    | "summary_missing"
    | "invalid_evidence"
    | "selection_rejected"
    | "router_fallback"
    | "incumbent_chosen"
    | "incumbent_switched"
    | "no_challenger"
    | "explore_denied"
    | "attempt_not_first"
    | "no_turn"
    | "challenger_hopeful_clears_need"
    | "lower_effort"
    | "go_down"
    | "go_up"
    | "next_model";
}

/** Host-owned AWF agent runtime termination outcome from protected `api-proxy-logs/agent-runtime/host-outcome.json`. */
export interface FirewallAgentRuntimeOutcomeData {
  schemaVersion: 1;
  /** @pattern ^[A-Za-z0-9._:-]{1,128}$ */
  invocationId: string;
  outcome: "exited" | "timed_out" | "cancelled";
  /** @asType integer @minimum 0 @maximum 255 */
  exitCode: number;
  /** @exclusiveMinimum 0 */
  agentTimeoutMinutes?: number;
  recordedAt: string;
}

/** Proxy-written upstream error response, projected without bodies, headers or messages. */
export interface FirewallUpstreamErrorData {
  requestId?: string;
  provider?: string;
  model?: string;
  /** @asType integer */
  httpStatus?: number;
  /** Identifier-shaped provider error code; absent means the provider did not supply one. */
  errorCode?: string;
  errorType?: string;
  errorParam?: string;
}

/** Runner-written configured model policy; absent fields are unknown, not false, empty or zero. */
export interface ModelConfigData {
  /** Configured routing policy, never the router's per-run selection. */
  routing: {
    enabled: boolean;
    goal?: string;
    mode?: string;
    /** Router value the workflow set as its model (for example `router/economy`); absent when routing comes from `engine.model-routing` or the implicit default. */
    requested?: "router" | "router/economy" | "router/balanced" | "router/robust";
    /** Native routing provider (`anthropic` or `openai`) sent to AWF as `apiProxy.routing.provider`; absent for GitHub Copilot routing. */
    provider?: "anthropic" | "openai";
    /** Configured routing candidates as authored (exact ids or gh-aw aliases) without provider prefix; absent means the router default or unknown. */
    allowedModels?: string[];
    /** Effective router pool sent to AWF: `github-copilot/` ids or patterns for Copilot routing, or bare ids or patterns of the native `provider`; aliases expanded, narrowed by the model policy; absent when unknown or expression-valued. */
    candidateModels?: string[];
  };
  /** Configured model allow/block policy; empty lists mean no restriction was configured. */
  models?: { allowed: string[]; blocked: string[] };
  /**
   * Effective per-run AI credit budget.
   * @asType integer
   * @minimum 1
   * @maximum 2147483647
   */
  maxAiCredits?: number;
  /** Provenance of the budget: compiled frontmatter, the repository default, or the admission allowance. */
  maxAiCreditsSource?: "frontmatter" | "default" | "admission";
  /** Concrete main model the run would use without routing, after alias resolution. */
  baselineModel?: string;
}

/** Sum of AWF's baseline estimates for main-agent requests; routed runs only. */
export interface ModelBaselineEstimateData {
  estimated: true;
  baselineModel?: string;
  /** Sum over priced main-agent requests; absent when no request could be priced. */
  aic?: number;
  /** @asType integer @minimum 0 */
  mainRequests: number;
  /** @asType integer @minimum 0 */
  pricedRequests: number;
  /** @asType integer @minimum 0 */
  unpricedRequests: number;
  /** @asType integer @minimum 0 */
  unattributedRequests: number;
  /** True only when every agent-phase request was attributed and every main request was priced. */
  complete: boolean;
}

/** Why a routed run's result does not count as evidence about the selected pair. */
export type RoutingSkipReason = "cancelled" | "infrastructure" | "rate_limited" | "pair_mismatch" | "unknown_evidence";

/** A routed run whose result counts: the selected pair succeeded or failed on its own. */
export interface RoutingCountedObservationData {
  outcome: "success" | "failure";
}

/** A routed run whose result does not count, and why. */
export interface RoutingSkippedObservationData {
  outcome: "skip";
  reason: RoutingSkipReason;
}

/** Collector-written verdict on a routed run (T-UAS-094). */
export type RoutingObservationData = RoutingCountedObservationData | RoutingSkippedObservationData;

export interface ModelRoutingRankedChoice {
  rank: number;
  id?: string;
  model?: string;
  effort?: string | null;
}

export interface ModelEndpointMismatchData {
  category: "model_endpoint_mismatch";
  phase: "startup" | "runtime";
  configured_model: string;
  resolved_model: string;
  wire_api: string;
  wire_api_source: string;
  supported_endpoints: string[];
  detail: string;
  fix: string;
  model?: string;
  endpoint?: string;
}

export interface ModelResolutionSuccessData {
  engine: string;
  role: string;
  configured_model: string;
  /** @minLength 1 */
  resolved_model: string;
  provider: string | null;
  status: "resolved" | "exact";
  cause: null;
  /** Selected reasoning effort for automatic model selection (null when omitted-effort is selected); absent on legacy records. */
  effort?: "none" | "minimal" | "low" | "medium" | "high" | "xhigh" | "max" | null;
  /** Coding tier chosen by automatic model selection; absent on legacy records. */
  tier?: "standard" | "premium" | "unclassified" | "lightweight" | "none" | null;
  /** Automatic model selection source (`tier_fallback` or `router`); absent on legacy records. */
  selection_source?: "tier_fallback" | "router" | null;
}

export interface ModelResolutionFailureData {
  engine: string;
  role: string;
  configured_model: string;
  resolved_model: null;
  provider: string | null;
  status: "failed";
  cause: "model_unavailable" | "catalog_unavailable" | "unsupported_endpoint" | "no_eligible_candidate";
  /** Omitted or null on failed resolution records. */
  effort?: null;
  /** Omitted or null on failed resolution records. */
  tier?: null;
  /** Automatic model selection source (`tier_fallback` or `router`); absent on legacy records. */
  selection_source?: "tier_fallback" | "router" | null;
}

export type ModelResolutionData = ModelResolutionSuccessData | ModelResolutionFailureData;

export interface UnifiedModelRoutingData {
  status?: JsonValue;
  source?: JsonValue;
  provider?: JsonValue;
  wireModel?: JsonValue;
  model?: JsonValue;
  effort?: JsonValue;
  appliedEffort?: JsonValue;
  effectiveEndpoint?: JsonValue;
  selectedEndpoint?: JsonValue;
  mode?: JsonValue;
  selectedId?: JsonValue;
  routerVersion?: JsonValue;
  /** Whether AWF selected the model via the router or the fallback walk; absent on older AWF releases. */
  selectionSource?: "router" | "fallback";
  /** Routing failure code that triggered fallback, or null on a router pick; absent on older AWF releases. */
  fallbackReason?: string | null;
  /** Coding tier chosen by the fallback walk, or null on a router pick; absent on older AWF releases. */
  fallbackTier?: "standard" | "premium" | "unclassified" | "lightweight" | "none" | null;
  failureCode?: JsonValue;
}

export interface ModelRoutingOutcomeData {
  status?: JsonValue;
  wireModel?: JsonValue;
  effectiveEndpoint?: JsonValue;
  selectedEndpoint?: JsonValue;
  effort?: JsonValue;
  appliedEffort?: JsonValue;
  failureCode?: JsonValue;
}

export interface ModelInventoryData {
  endpoints: {
    provider: string;
    /** AWF's endpoint configuration state; absent when the source did not supply it. */
    configured?: boolean;
    /** Advertised model IDs in source order; absent means unknown, not empty. */
    models?: string[];
    /** Routing metadata in source order; absent means unknown, not empty. */
    routingModels?: {
      modelId: string;
      supportedEndpoints?: string[];
      /** Identifier-shaped reasoning efforts; absent means unknown; a supplied empty array stays empty. */
      supportedReasoningEfforts?: string[];
      /**
       * Positive context window size in tokens; absent means unknown.
       * @asType integer
       * @minimum 1
       * @maximum 9007199254740991
       */
      contextWindowTokens?: number;
    }[];
  }[];
  modelsFetchComplete?: boolean;
}

export interface McpObservationData {
  serverName?: JsonValue;
  direction?: JsonValue;
  rpcId?: JsonValue;
  method?: JsonValue;
  toolName?: JsonValue;
  toolCallId?: JsonValue;
  requestId?: JsonValue;
  durationMs?: JsonValue;
  inputSize?: JsonValue;
  outputSize?: JsonValue;
  status?: JsonValue;
  httpStatus?: number;
  retryHint?: string;
  integrityBelowMinimum?: true;
  reason?: JsonValue;
  error?: JsonValue;
}

export interface McpConfigurationData {
  servers: {
    serverName: string;
    transport?: "stdio" | "http" | "sse" | "streamable-http";
    required?: boolean;
    tools?: string[];
  }[];
}

export interface FirewallAccessData {
  host?: JsonValue;
  method?: JsonValue;
  status?: JsonValue;
  decision?: JsonValue;
  bytes?: JsonValue;
  durationMs?: JsonValue;
}

export interface UsageReportData extends UnifiedSessionContextData {
  stepIndex?: SessionCount;
  provider?: JsonValue;
  model?: JsonValue;
  purpose?: JsonValue;
  /** AWF caller declaration: declared sub-agent name for `purpose: subagent`; absent for the main agent and AWF-owned traffic. */
  agentName?: JsonValue;
  /** Origin of `purpose`: `awf` for AWF-owned traffic, `caller_header` for an `x-awf-caller` declaration. */
  callerSource?: JsonValue;
  path?: JsonValue;
  xInitiator?: JsonValue;
  requestId?: JsonValue;
  status?: JsonValue;
  aic?: JsonValue;
  totalAic?: JsonValue;
  premiumRequests?: JsonValue;
  durationMs?: JsonValue;
  steering?: SteeringNotice;
  steeringDelivery?: SteeringDelivery;
  /** Per-request model recovery metadata recorded by AWF when fallback switched the request away from the requested model. */
  modelFallback?: RequestModelFallback;
  usage?: UnifiedSessionUsage | null;
}

/**
 * @minimum 1
 * @maximum 9007199254740991
 * @multipleOf 1
 */
type ArtifactResourceNumber = number;

/** Execution evidence only; never the artifact body, input file or attachments. */
export interface PullRequestArtifactEvidence {
  identifier?: ArtifactResourceNumber;
  name?: string;
  artifact_type?: "generic" | "embedded_html";
  repository?: string;
  pull_request_number?: ArtifactResourceNumber;
  commit_oid?: string;
  size_bytes?: SessionCount;
  sha256?: string;
  outcome?: "created" | "versioned" | "staged" | "failed" | "indeterminate";
  error_class?: string;
}

export interface PullRequestArtifactResultEvidence {
  name?: string;
  success: boolean;
  url?: string;
  number?: ArtifactResourceNumber;
  error?: string;
}

export interface PricedBaselineUsageData extends UsageReportData {
  /** Concrete comparison model registered with AWF. */
  baselineModel: string;
  /** Estimated credits for this response only, never charged.
   * @minimum 0
   */
  baselineAic: number;
}

export interface SafeOutputData {
  type?: JsonValue;
  repo?: JsonValue;
  number?: JsonValue;
  provider?: JsonValue;
  identifier?: JsonValue;
  url?: JsonValue;
  status?: JsonValue;
  errorCode?: JsonValue;
  output_id?: string;
  messageIndex?: number;
  staged?: boolean;
  /**
   * Repository containing the published commits and branch head, as owner/repo.
   * @pattern ^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$
   * @maxLength 200
   */
  headRepo?: string;
  /**
   * Confirmed code commit produced by this safe output, when available.
   * @pattern ^(?:[A-Fa-f0-9]{40}|[A-Fa-f0-9]{64})$
   */
  commitSha?: string;
  /**
   * Final remote branch head after all safe-output pushes, when confirmed.
   * @pattern ^(?:[A-Fa-f0-9]{40}|[A-Fa-f0-9]{64})$
   */
  headSha?: string;
  /** Whether the final remote branch head was confirmed for this result. */
  revisionStatus?: "confirmed" | "unavailable";
  /** The operation may have applied even though processing failed to confirm it. */
  operation_outcome?: "indeterminate";
  /**
   * Ordered four-letter branch mnemonics joined by underscores, not a correlation ID.
   * @pattern ^[A-Za-z]{4}(?:_[A-Za-z]{4})*$
   * @minLength 4
   * @maxLength 1024
   */
  execution_trace?: string;
}

export interface SafeOutputExecutionData extends SafeOutputData {
  artifact?: PullRequestArtifactEvidence;
  artifacts?: PullRequestArtifactResultEvidence[];
}

export interface SafeOutputResultData extends SafeOutputExecutionData {
  /** Explicit create-pull-request fallback evidence; arbitrary metadata is omitted. */
  metadata?: { fallback_used: true };
}

export interface SafeOutputErrorData extends SafeOutputData {
  errors?: SafeOutputData[];
}

/** Post-run lifecycle supplement; never append this event to its source run session. */
export interface LifecycleAdoptionData {
  sourceRunId: string;
  sourceWorkflow?: string;
  repository?: string;
  outputType: string;
  deliveryState: "delivered";
  deliverySignal: string;
  deliveryAt: string;
  deliveryObservedAt: string;
  deliverySource: string;
  adoptionState: "pending" | "accepted" | "rejected" | "lifecycle" | "not_applicable" | "unknown";
  adoptionSignal: string;
  adoptionAt?: string;
  adoptionObservedAt: string;
  adoptionSource: string;
  adoptionRuleVersion: string;
  acceptanceKind?: "explicit_human" | "automation" | "fallback_delivery";
  humanVerified: boolean;
  adoptionCoverage: "available" | "unobserved" | "unsupported" | "unavailable";
  survivalState: "observed" | "reversed" | "unknown";
  survivalSignal?: string;
  survivalObservedAt?: string;
  survivalCoverage: "snapshot" | "unobserved" | "unsupported" | "unavailable";
}

export interface ExperimentStateData {
  runId?: JsonValue;
  assignments?: JsonValue;
  counts?: JsonValue;
}

export interface ExperimentAssignmentData {
  assignments: JsonValue;
}

export interface GraderData {
  id?: JsonValue;
  name?: JsonValue;
  status?: JsonValue;
  value?: JsonValue;
  score?: JsonValue;
  unit?: JsonValue;
  passed?: JsonValue;
  direction?: JsonValue;
  threshold?: JsonValue;
  error?: JsonValue;
  source?: JsonValue;
  enabled?: JsonValue;
  min?: JsonValue;
  max?: JsonValue;
  digest?: JsonValue;
  severity?: JsonValue;
  message?: JsonValue;
}

export interface GraderManifestData {
  version?: JsonValue;
  graders?: (GraderData & { research?: { reference: string; section: string; relationship: string } })[];
  customGraders?: string[];
}

export interface GraderEvidence {
  mode: "observed";
  interpretation: "lower-bound" | "sample-statistic";
  sampleSize: SessionCount;
}

export interface GraderMeasurementData extends GraderData {
  evidence?: GraderEvidence;
  implementation?: {
    id?: JsonValue;
    version?: JsonValue;
    digest?: JsonValue;
  } | null;
  metrics?: { id?: JsonValue; value?: JsonValue }[];
}

export interface GraderResultData extends GraderMeasurementData {
  version?: JsonValue;
  run?: {
    id?: JsonValue;
    attempt?: JsonValue;
    graderCount?: JsonValue;
    passed?: JsonValue;
    failed?: JsonValue;
    errors?: JsonValue;
  } | null;
  results?: GraderMeasurementData[];
}

export interface EvalResultData {
  id?: JsonValue;
  answer?: JsonValue;
  limitAnswer?: "YES" | "NO" | "UNKNOWN" | "UNAVAILABLE";
  recordedLimit?: "credits" | "other";
  model?: JsonValue;
  error?: JsonValue;
  runId?: JsonValue;
  assignments?: JsonValue;
}

export interface ExecutionResultData {
  failureStreak?: { failures: number; excused: number; models: string[] };
  outcome?: JsonValue;
  conclusion?: JsonValue;
  exitCode?: JsonValue;
  durationMs?: JsonValue;
  startedAt?: JsonValue;
  finishedAt?: JsonValue;
}

export type HarnessFailureClass =
  | "cancelled"
  | "runtime_guard"
  | "watchdog"
  | "unknown_error"
  | "no_output"
  | "content_filter"
  | "model_endpoint_mismatch"
  | "model_routing_failed"
  | "invocation_cap_exceeded"
  | "ai_credits_exhausted"
  | "api_proxy_guard_rejected"
  | "capi_quota_exceeded"
  | "capi_server_error"
  | "mcp_policy_blocked"
  | "model_not_supported"
  | "tool_call_id_schema_error"
  | "incomplete_tool_call_stream"
  | "http_400_response_error"
  | "null_type_tool_call"
  | "no_auth_info"
  | "authentication_failed"
  | "transient_error"
  | "sdk_session_idle_timeout"
  | "mcp_gateway_shutdown"
  | "permission_denied"
  | "capi_error_400"
  | "long_run_exit"
  | "partial_execution"
  | "copilot_model_verification"
  | "overloaded_error"
  | "rate_limit_error"
  | "rate_limit_wait_exceeded"
  | "max_turns"
  | "no_deferred_marker"
  | "invalid_model"
  | "invalid_json_body"
  | "connection_refused"
  | "sandbox_runtime_crash"
  | "cancelled_or_timed_out"
  | "token_per_minute_rate_limit"
  | "missing_api_key"
  | "server_error"
  | "unsupported_model_tools"
  | "invalid_request"
  | "startup_error"
  | "agent_time_limit_exceeded";

/** @asType integer */
export type HarnessRetryExitCode = number;

export interface HarnessRetryAttemptData {
  /** @asType integer @minimum 1 @maximum 101 */
  attempt: number;
  exitCode: HarnessRetryExitCode | null;
  failureClasses: string[];
  /** Stable identifier including the startup scope when present. @pattern ^(harness:[1-9][0-9]{0,2}|startup:[1-9][0-9]{0,2}(:harness:[1-9][0-9]{0,2})?)$ */
  attemptId?: string;
  /** Startup retry scope for a nested harness attempt. @pattern ^startup:[1-9][0-9]{0,2}$ */
  startupAttemptId?: string;
  /** Observed Date.now() milliseconds. */
  startedAt?: SessionCount;
  /** Observed Date.now() milliseconds; omitted until completion is recorded. */
  finishedAt?: SessionCount | null;
  strategy?: "restart" | "resume";
  /** Observed delay before this attempt, in milliseconds. */
  backoffMs?: SessionCount;
  outcome?: "running" | "success" | "failure" | "cancelled" | "interrupted";
  /** Existing allowlisted harness failure class, never free-form diagnostic text. */
  reason?: HarnessFailureClass;
}

export interface HarnessAttemptData extends HarnessRetryAttemptData {
  layer: "harness" | "startup";
}

export type HarnessDecisionOutcome = "allow" | "deny" | "unknown";
export type HarnessDecisionError =
  "invalid_configuration" | "sandbox_unavailable" | "proxy_unavailable" | "invalid_proxy_endpoint" | "model_unavailable" | "timeout" | "evaluation_failed" | "file_reference_failed" | "sensitive_content_blocked";

/** Advisory decision preceding a proposed invocation, not authorization or an agent attempt. */
export interface HarnessDecisionData {
  /** @asType integer @minimum 1 @maximum 101 */
  proposedAttempt: number;
  /** @pattern ^startup:[1-9][0-9]{0,2}$ */
  startupAttemptId?: string;
  outcome: HarnessDecisionOutcome;
  /** @maxItems 400 */
  questions: {
    /** One-based index in workflow skip-if-decision. @asType integer @minimum 1 @maximum 400 */
    question: number;
    outcome: HarnessDecisionOutcome;
    error?: HarnessDecisionError;
  }[];
  latencyMs: SessionCount;
  timestamp: SessionCount;
  error?: HarnessDecisionError;
  avoidedInvocation: boolean;
}

export interface HarnessRetryData {
  /** @asType integer @minimum 0 @maximum 101 */
  attempts: number;
  exitCode: HarnessRetryExitCode | null;
  attemptResults: HarnessRetryAttemptData[];
  startupAttemptResults?: HarnessRetryAttemptData[];
  decisionResults?: HarnessDecisionData[];
}

/** Conclusion's dependency snapshot, not the still-running conclusion job. */
export interface WorkflowJobResultData {
  /** @pattern ^[A-Za-z_][A-Za-z0-9_-]*$ */
  jobId: string;
  result: "success" | "failure" | "cancelled" | "skipped";
  durationMs?: SessionCount;
}

/** Trusted persistence evidence, separate from an agent's request to save memory. */
export interface MemorySaveResultData {
  memoryId: string;
  jobResult: "success" | "failure" | "cancelled" | "skipped";
  outcome?: "success" | "failure" | "cancelled" | "skipped";
  status: "saved" | "unchanged" | "skipped" | "failure" | "cancelled" | "unknown";
  /** Target branch of a successful push. */
  branch?: string;
  /** Commit that landed remotely, which may differ from the local commit. */
  commit?: string;
}

/** Validated admission allowances, not spend or credentials. */
export interface AdmissionDecisionData {
  status: "admitted" | "ignored" | "skipped";
  /** @minimum 1
   * @maximum 2147483647
   * @asType integer */
  maxAiCredits?: number;
  /** @minimum 1
   * @maximum 2147483647
   * @asType integer */
  threatDetectionMaxAiCredits?: number;
  /** @minimum 1
   * @maximum 2147483647
   * @asType integer */
  evalsMaxAiCredits?: number;
}

export interface DailyAICDecisionData {
  status: "disabled" | "skipped" | "under_budget" | "exceeded" | "structural_error" | "transient_error" | "quota_blocked";
  exceeded?: boolean;
  total?: number;
  estimated?: number;
  threshold?: number;
}

/** Observed lineage from aw_info.context; hopId identifies the recorded caller. */
export interface EpisodeLineageData {
  episodeId?: JsonValue;
  hopId?: JsonValue;
  parentHopId?: JsonValue;
  originEvent?: JsonValue;
  rootRepo?: JsonValue;
  rootWorkflowId?: JsonValue;
  rootRunId?: JsonValue;
  parentRepo?: JsonValue;
  parentRunId?: JsonValue;
  parentRunAttempt?: JsonValue;
  parentWorkflowId?: JsonValue;
  parentWorkflowCallId?: JsonValue;
  parentEventType?: JsonValue;
}

export interface ModelSelectionData {
  status?: JsonValue;
  configuredModel?: JsonValue;
  resolvedModel?: JsonValue;
  effectiveModel?: JsonValue;
}

export interface WorkflowInfoData {
  engineId?: JsonValue;
  systemPromptMode?: "eager" | "lazy";
  /** Compiled Copilot harness; absent means unknown, never inferred from engineId. */
  engineHarness?: "copilot-cli" | "copilot-sdk";
  /** Configured engine version from aw_info.agent_version, not an observed installed version. */
  agentVersion?: JsonValue;
  cliVersion?: JsonValue;
  awfVersion?: JsonValue;
  mcpgVersion?: JsonValue;
  cacheMemory?: true;
  subagentModels?: { name: string; model?: string }[];
  model?: JsonValue;
  requestedModel?: JsonValue;
  fallbackModel?: JsonValue;
  modelRouting?: UnifiedModelRoutingData;
  modelSelection?: ModelSelectionData;
  triggerType?: JsonValue;
  dryRun?: JsonValue;
  workflow?: JsonValue;
  /** Executing workflow reference supplied by the compiler from job.workflow_ref. */
  workflowId?: JsonValue;
  /** Executing workflow reference (job.workflow_ref); same value as workflowId. */
  workflowRef?: JsonValue;
  /**
   * Executing workflow commit from job.workflow_sha, never the caller's GITHUB_WORKFLOW_SHA.
   * @pattern ^(?:[0-9a-f]{40}|[0-9a-f]{64})$
   */
  workflowSha?: string;
  /** Allowlisted activation runner metadata; absence means unknown, not an engine-host attestation. */
  executionEnvironment?: {
    os?: string;
    architecture?: string;
    imageOS?: string;
    imageVersion?: string;
  };
  /** Current workflow invocation ID from aw_info, separate from the caller's ID. */
  workflowCallId?: JsonValue;
  /** GITHUB_WORKFLOW_REF; identifies the top-level caller in reusable workflows. */
  callerWorkflowRef?: JsonValue;
  /**
   * Split contract signature recorded by the executing reusable workflow.
   * @pattern ^sha256:[0-9a-f]{64}$
   */
  splitSignature?: string;
  /** @minimum 1 */
  splitFormatVersion?: number;
  /** Compiler version of the executing callee, not the caller or local CLI. */
  splitCalleeVersion?: string;
  repository?: JsonValue;
  runId?: JsonValue;
  runAttempt?: JsonValue;
  /** GitHub server origin, such as https://github.com. */
  serverUrl?: JsonValue;
  ref?: JsonValue;
  sha?: JsonValue;
  actor?: JsonValue;
  targetRepo?: JsonValue;
  awContext?: Record<string, JsonValue>;
  /** Allowlisted identifiers from the triggering GitHub event; never the raw payload, titles, bodies, or inputs. */
  githubEvent?: GithubEventInfo;
  episode?: EpisodeLineageData | null;
}

export interface GithubEventItem {
  number?: number;
  url?: string;
}

export interface GithubEventInfo {
  /** GitHub Actions event name, such as issues or pull_request. */
  name?: string;
  action?: string;
  /** Login of the webhook sender. */
  sender?: string;
  /** Cron expression for schedule events. */
  schedule?: string;
  issue?: GithubEventItem;
  pullRequest?: GithubEventItem & { headSha?: string; headRef?: string; baseRef?: string };
  discussion?: GithubEventItem;
  comment?: { id?: number; url?: string };
  review?: { id?: number; url?: string };
  workflowRun?: { id?: number; conclusion?: string; event?: string; headSha?: string };
  release?: { tagName?: string };
  /** Push range start commit. */
  before?: string;
  /** Push range end commit. */
  after?: string;
  /** workflow_dispatch, workflow_call, or repository_dispatch invocation shape; values are never retained. */
  dispatch?: {
    /** repository_dispatch event_type. */
    eventType?: string;
    /** Sorted input or client_payload key names, excluding aw_context. */
    inputs?: string[];
    /** True when the invocation relayed an aw_context value. */
    awContext?: boolean;
  };
  /** Untrusted caller-supplied claims from shape-validated aw_context; not verified identity. */
  callerMetadata?: {
    eventType?: string;
    originEvent?: string;
    repo?: string;
    runId?: string;
    workflowId?: string;
    itemType?: string;
    itemNumber?: string;
    commentId?: string;
    actor?: string;
  };
  /** Validated webhook-gateway batch; delivery payloads are never retained. */
  webhook?: {
    event?: string;
    deliveryIds?: string[];
    items?: { itemType?: string; itemNumber?: string; repo?: string; source?: string; url?: string }[];
  };
}

/** @pattern ^[a-z0-9][a-z0-9.:/_-]*@sha256:[0-9a-f]{64}(?![\s\S]) */
type RuntimeRepoDigest = string;

/** Runner-reported container telemetry, never an authenticated or cryptographic attestation. */
export interface RuntimeContainerData {
  component?: "mcp-gateway";
  /**
   * Observed Docker image configuration digest, not a registry manifest digest.
   * @pattern ^sha256:[0-9a-f]{64}(?![\s\S])
   */
  imageId?: string;
  /** Observed registry repository manifest digest references; empty when unavailable. */
  repoDigests?: RuntimeRepoDigest[];
  /** @pattern ^[1-9][0-9]*(?![\s\S]) */
  runId?: string;
  /** @pattern ^[1-9][0-9]*(?![\s\S]) */
  runAttempt?: string;
  evidenceIntegrity?: "unverified";
}

export interface McpInventoryData {
  runId: string;
  runAttempt: string;
  servers: {
    name: string;
    availability: "available" | "unavailable";
    version?: string;
    endpoint?: string;
    toolListComplete?: boolean;
    tools?: string[];
  }[];
}

export interface SkillInventoryData {
  skills: { name: string; source: string; scope: string; digest: string; purpose?: string }[];
}

export interface RuntimeSkillData {
  skill: string;
  enabled: boolean;
  names: string[];
  loaded: string[];
  loadStatus: "disabled" | "loaded" | "not_loaded" | "unknown";
}

export interface SkillConflictData {
  name: string;
  kind: "name_collision" | "scope_collision";
  sources: string[];
}

export interface SkillInvokedData {
  name?: JsonValue;
  path?: JsonValue;
  source?: JsonValue;
  trigger?: JsonValue;
  model?: JsonValue;
  invokedAtTurn?: JsonValue;
}

export interface GitHubApiRateLimitData {
  source?: JsonValue;
  credentialSource?: JsonValue;
  operation?: JsonValue;
  resource?: JsonValue;
  limit?: JsonValue;
  remaining?: JsonValue;
  used?: JsonValue;
  reset?: JsonValue;
  attempt?: JsonValue;
  delayMs?: JsonValue;
  status?: JsonValue;
}

export interface CollectionWarningData {
  code: string;
  path?: string;
  /** @minimum 1 @multipleOf 1 */
  line?: number;
  [key: string]: unknown;
}

export interface CollectionData {
  sources: {
    component: string;
    phase: string;
    path: string;
    events: SessionCount;
    timestampUnit?: "seconds" | "milliseconds" | "nanoseconds";
  }[];
  warnings: SessionCount;
  untimedEvents: SessionCount;
  absentComponents: string[];
}

/** @pattern ^p1:[a-f0-9]{64}(?![\s\S]) */
export type StructuralDiffPathId = string;
/** @pattern ^s1:[a-f0-9]{64}(?![\s\S]) */
export type StructuralDiffFingerprint = string;
export type StructuralDiffOperation = "added" | "deleted" | "modified";
export type StructuralDiffFeature = "symbols" | "semanticTokens" | "selectionRanges" | "references";

/** @pattern ^[a-f0-9]{64}(?![\s\S]) */
export type StructuralDiffSHA256 = string;

export interface StructuralDiffCrossRunFingerprint {
  version: 1;
  sha256: StructuralDiffSHA256;
}

export interface StructuralDiffEdit {
  op: StructuralDiffOperation;
  fp: StructuralDiffFingerprint;
  /** @maxItems 4 @uniqueItems true */
  ev: StructuralDiffFeature[];
  xfp?: StructuralDiffCrossRunFingerprint;
}

export interface StructuralDiffObservationData {
  pathId: StructuralDiffPathId;
  op: StructuralDiffOperation;
  mode: "structural" | "mixed" | "textual" | "unavailable";
  fp: StructuralDiffFingerprint | null;
  /** @maxItems 16 */
  edits: StructuralDiffEdit[];
  omitted: SessionCount;
}

export interface StructuralDiffGroupData {
  fp: StructuralDiffFingerprint;
  op: StructuralDiffOperation;
  /** @minimum 2 @maximum 384 @multipleOf 1 */
  n: number;
  /** @minItems 2 @maxItems 64 @uniqueItems true */
  pathIds: StructuralDiffPathId[];
}

export interface StructuralDiffFeatureCounts {
  available: SessionCount;
  partial: SessionCount;
  unsupported: SessionCount;
  missing: SessionCount;
}

export interface StructuralDiffSummary {
  inputFiles: SessionCount;
  structuralFiles: SessionCount;
  mixedFiles: SessionCount;
  textualFiles: SessionCount;
  unavailableFiles: SessionCount;
  unchangedFiles: SessionCount;
  skippedFiles: SessionCount;
  groups: SessionCount;
  omittedGroups: SessionCount;
}

export type StructuralDiffCoverageData =
  | {
      version: 1;
      status: "complete" | "partial" | "unavailable";
      /** Describes the evidence sources, not an attestation of agent edits. */
      provenance: { source: "agent-worktree-snapshots"; analysis: "isolated-lsp"; attested: false };
      summary: StructuralDiffSummary;
      coverage: Record<StructuralDiffFeature, StructuralDiffFeatureCounts>;
      capture?: { skippedFiles: SessionCount };
    }
  | {
      version: 1;
      status: "unavailable";
      reason: "download_unavailable" | "missing_artifact" | "invalid_artifact" | "redacted";
    };

/** Known essential payloads. Unknown native extensions remain open. */
export interface SessionCheckpointData {
  algorithm: "sha256";
  /** @pattern ^[0-9a-f]{64}$(?![\s\S]) */
  digest: string;
  eventCount: SessionCount;
  version: 1;
}

/** Opaque native checkpoint observation retained from the Agy transcript. */
export type AgyCheckpointData = Record<string, JsonValue>;

export interface UnifiedSessionEventDataMap {
  "session.checkpoint": SessionCheckpointData;
  "agy.checkpoint": AgyCheckpointData;
  "sdiff.observation": StructuralDiffObservationData;
  "sdiff.group": StructuralDiffGroupData;
  "sdiff.coverage": StructuralDiffCoverageData;
  "context.coverage": ContextCoverageData;
  "context.inference": ContextInferenceData;
  "history.retrieval": HistoryRetrievalData;
  "session.compaction_start": SessionCompactionStartData;
  "session.compaction_end": SessionCompactionEndData;
  "durable.restore": DurableRestoreData;
  "durable.session": DurableStartupData;
  "workflow.job_result": WorkflowJobResultData;
  "memory.push": MemorySaveResultData;
  "model.inventory": ModelInventoryData;
  "model.config": ModelConfigData;
  "model.baseline_estimate": ModelBaselineEstimateData;
  "routing.observation": RoutingObservationData;
  "skill.inventory": SkillInventoryData;
  "agbom.skills": { skills: RuntimeSkillData[] };
  "skill.conflict": SkillConflictData;
  "skill.invoked": SkillInvokedData;
  "skill.context_delivered_ref": { interactionId?: JsonValue; source?: JsonValue; contentId?: JsonValue };
  "session.format": SessionFileFormatData;
  "agent.execution": AgentExecutionData;
  "session.init": Pick<SessionInitData, "sourceEngine" | "agentVersion" | "provider" | "model" | "sessionId" | "cwd" | "reasoningEffort"> & UnifiedSessionContextData & { availableTools?: string[] };
  "session.start": Pick<SessionInitData, "sourceEngine" | "agentVersion" | "provider" | "model" | "sessionId" | "cwd" | "reasoningEffort"> & UnifiedSessionContextData & { availableTools?: string[] };
  "session.error": {
    error?: JsonValue;
    message?: JsonValue;
    content?: JsonValue;
    code?: JsonValue;
    statusCode?: JsonValue;
    errorType?: JsonValue;
    model?: JsonValue;
    severity?: JsonValue;
    status?: JsonValue;
    sourceType?: JsonValue;
    exitCode?: JsonValue;
  } & UnifiedSessionContextData;
  "session.info": {
    message?: JsonValue;
    content?: JsonValue;
    model?: JsonValue;
    status?: JsonValue;
    sourceType?: JsonValue;
    role?: JsonValue;
    messageId?: JsonValue;
    toolCallId?: JsonValue;
    toolName?: JsonValue;
    /** Repeated observed metadata, never additive inference usage. */
    usageSnapshot?: JsonValue;
    /** Native estimates, not measured or additive token usage. */
    estimatedTokens?: JsonValue;
    estimatedTokensDelta?: JsonValue;
    cwd?: JsonValue;
    branch?: JsonValue;
    kind?: JsonValue;
    rateLimitInfo?: JsonValue;
    isAuthenticating?: JsonValue;
    output?: JsonValue;
  } & UnifiedSessionContextData;
  "session.shutdown": {
    shutdownType?: JsonValue;
    errorReason?: JsonValue;
    premiumRequests?: JsonValue;
    totalNanoAiu?: JsonValue;
    aiCreditsStatus?: "complete" | "partial" | "unavailable";
    totalApiDurationMs?: JsonValue;
    sessionStartTime?: JsonValue;
    currentModel?: JsonValue;
  } & UnifiedSessionContextData;
  "session.task_complete": { success?: JsonValue; summary?: JsonValue } & UnifiedSessionContextData;
  "user.message": UnifiedMessageData;
  "prompt.system": Pick<MessageData, "content">;
  "prompt.user": Pick<MessageData, "content">;
  "assistant.message": UnifiedMessageData;
  "assistant.refusal": Pick<AssistantRefusalData, "reason" | "content" | "policyCategory" | "explanation" | "partial"> & UnifiedMessageData;
  "assistant.reasoning": UnifiedMessageData;
  "assistant.message_update": UnifiedMessageData & {
    sourceType?: JsonValue;
    /** Native update subtype distinguishes historical Pi text and thinking controls. */
    type?: JsonValue;
    /** Observed native usage, not an additive accounting contribution. */
    usageSnapshot?: JsonValue;
  };
  "tool.execution_start": Pick<ToolExecutionStartData, "toolCallId" | "stepIndex" | "toolName" | "input" | "inputTruncated" | "command" | "mcpServerName" | "contextActionKind" | "conversationId"> &
    Pick<UnifiedMessageData, "messageId" | "model"> &
    UnifiedSessionContextData;
  "tool.execution_update": Pick<ToolExecutionStartData, "toolCallId" | "stepIndex" | "toolName" | "input" | "mcpServerName"> &
    Pick<UnifiedMessageData, "messageId" | "model"> & {
      output?: JsonValue;
      partial?: JsonValue;
      delta?: JsonValue;
      contentIndex?: JsonValue;
      sourceType?: JsonValue;
      /** Repeated observed metadata, never additive inference usage. */
      usageSnapshot?: JsonValue;
      durationMs?: JsonValue;
      status?: JsonValue;
      command?: JsonValue;
      taskId?: string;
      taskType?: string;
      error?: JsonValue;
    } & UnifiedSessionContextData;
  "tool.execution_complete": Pick<
    ToolExecutionCompleteData,
    | "toolCallId"
    | "stepIndex"
    | "toolName"
    | "success"
    | "output"
    | "outputTruncated"
    | "structuredContent"
    | "result"
    | "error"
    | "fileEdits"
    | "durationMs"
    | "exitCode"
    | "status"
    | "mcpServerName"
    | "isError"
    | "taskId"
    | "taskType"
    | "workflowName"
    | "workflowRunId"
    | "contextActionKind"
    | "conversationId"
  > &
    Pick<UnifiedMessageData, "messageId" | "model"> &
    UnifiedSessionContextData;
  "dynamicWorkflows.task_started": DynamicWorkflowObservationData;
  "dynamicWorkflows.task_progress": DynamicWorkflowObservationData;
  "dynamicWorkflows.task_updated": DynamicWorkflowObservationData;
  "dynamicWorkflows.task_notification": DynamicWorkflowObservationData;
  "dynamicWorkflows.background_tasks_changed": DynamicWorkflowObservationData;
  "session.result": UnifiedSessionResultData;
  "engine.retry": EngineRetryData;
  "mcp.rpc.request": McpObservationData;
  "mcp.rpc.response": McpObservationData;
  "mcp.difc.filtered": McpObservationData;
  "mcp.guard.blocked": McpObservationData;
  "mcp.tool_call": McpObservationData;
  "mcp.event": RuntimeObservationData & { serverName?: JsonValue };
  "mcp.configuration": McpConfigurationData;
  "mcp.inventory": McpInventoryData;
  "runtime.container": RuntimeContainerData;
  "firewall.http_access": FirewallAccessData;
  "firewall.token_usage": UsageReportData | PricedBaselineUsageData;
  "firewall.model_routing": ModelRoutingData;
  "firewall.adaptive_routing": FirewallAdaptiveRoutingData;
  "firewall.routing_learning": FirewallAdaptiveRoutingData;
  "firewall.agent_runtime_outcome": FirewallAgentRuntimeOutcomeData;
  "firewall.upstream_error": FirewallUpstreamErrorData;
  "model_routing.outcome": ModelRoutingOutcomeData;
  "model_endpoint.mismatch": ModelEndpointMismatchData;
  "model.resolution": ModelResolutionData;
  "firewall.steering": FirewallSteeringData;
  "firewall.event": RuntimeObservationData;
  "safe_output.request": SafeOutputData;
  "safe_output.result": SafeOutputResultData;
  "safe_output.execution": SafeOutputExecutionData;
  "safe_output.error": SafeOutputErrorData;
  "lifecycle.adoption": LifecycleAdoptionData;
  "experiment.state": ExperimentStateData;
  "experiment.assignment": ExperimentAssignmentData;
  "grader.manifest": GraderManifestData;
  "grader.result": GraderResultData;
  "eval.result": EvalResultData;
  "usage.report": UsageReportData;
  "execution.result": ExecutionResultData;
  "harness.retry": HarnessRetryData;
  "harness.attempt": HarnessAttemptData;
  "harness.decision": HarnessDecisionData;
  "detection.result": DetectionResultData;
  "guardrail.admission": AdmissionDecisionData;
  "guardrail.daily_aic": DailyAICDecisionData;
  "workflow.info": WorkflowInfoData;
  "plugin.installation": PluginInstallationData;
  "github_api.rate_limit": GitHubApiRateLimitData;
  "session.collection_warning": CollectionWarningData;
  "session.collection": CollectionData;
}

export type KnownUnifiedSessionEvent = {
  [T in keyof UnifiedSessionEventDataMap]: EventMetadata & { type: T; data: UnifiedSessionEventDataMap[T] & Record<string, unknown>; provenance: SessionProvenance };
}[keyof UnifiedSessionEventDataMap];

export type UnifiedSessionEvent = KnownUnifiedSessionEvent | (SessionEvent & { provenance: SessionProvenance });
export type UnifiedSession = UnifiedSessionEvent[];

/** Schema generator entry point, not a serialized session wrapper. */
export interface SessionSchemaDefinitions {
  metadata: EventMetadata;
  provenance: SessionProvenance;
  agent: SessionEventDataMap;
  unified: UnifiedSessionEventDataMap;
}
