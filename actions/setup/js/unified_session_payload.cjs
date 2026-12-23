// @ts-check

/** @typedef {import("./types/agent_session").SessionEvent} SessionEvent */
/** @typedef {Record<string, string[]>} Fields */
const { computeInferenceAIC, findModelPricing } = require("./model_costs.cjs");
const { COPILOT_WORKFLOW_EVENT_FIELDS } = require("./copilot_workflow_events.cjs");
const { DYNAMIC_WORKFLOW_EVENT_TYPES } = require("./dynamic_workflow_session.cjs");
const { isTokenCount, sessionContext, redactArtifactToolCalls } = require("./agent_session.cjs");
const { normalizeMcpConfigurationData } = require("./mcp_configuration.cjs");

/** @param {unknown} value @returns {value is string} */
function isInventoryIdentifier(value) {
  return typeof value === "string" && value.length <= 200 && /^[a-zA-Z0-9][a-zA-Z0-9_.:+/@-]*$(?![\s\S])/.test(value);
}

/** @param {unknown} value @returns {import("./types/unified_session").McpInventoryData | undefined} */
function normalizeMCPInventory(value) {
  if (!value || typeof value !== "object" || !("runId" in value) || !("runAttempt" in value) || !("servers" in value)) return undefined;
  const { runId, runAttempt, servers } = value;
  if (typeof runId !== "string" || !/^[1-9]\d{0,19}$(?![\s\S])/.test(runId) || typeof runAttempt !== "string" || !/^[1-9]\d{0,19}$(?![\s\S])/.test(runAttempt) || !Array.isArray(servers)) return undefined;
  /** @type {import("./types/unified_session").McpInventoryData["servers"]} */
  const projected = [];
  for (const server of servers.slice(0, 1000)) {
    if (!server || typeof server.name !== "string" || !/^[A-Za-z0-9_-]{1,100}$(?![\s\S])/.test(server.name)) continue;
    if (server.availability === "unavailable") {
      projected.push({ name: server.name, availability: "unavailable" });
    } else if (server.availability === "available" && Array.isArray(server.tools)) {
      const tools = [...new Set(server.tools.slice(0, 10000).filter(isInventoryIdentifier))].sort();
      projected.push({
        name: server.name,
        availability: "available",
        ...(isInventoryIdentifier(server.version) ? { version: server.version } : {}),
        ...(server.endpoint === `urn:gh-aw:mcp-gateway:${server.name}` ? { endpoint: server.endpoint } : {}),
        toolListComplete: server.toolListComplete === true && tools.length === server.tools.length,
        tools,
      });
    }
  }
  return { runId, runAttempt, servers: projected };
}
const { ERR_VALIDATION } = require("./error_codes.cjs");
const { getMcpRateLimitHint, getRpcRateLimitHint } = require("./mcp_rate_limit.cjs");
const { redactWebhookPayloads } = require("./webhook_context.cjs");
const { sanitizeGithubEventInfo } = require("./github_event_info.cjs");
const { isErrorIdentifier, isModelIdentifier, isValidSubAgentRole, normalizeEngineHarness } = require("./routing_analytics.cjs");
const { normalizeAgentRuntimeOutcome } = require("./routing_firewall_paths.cjs");
const { routingJudgeObservations, routingFailureStreak } = require("./routing_judge_observations.cjs");
const { projectSafeOutputData, projectPullRequestArtifact } = require("./safe_output_execution.cjs");
const { normalizeHarnessRetryRecord, normalizeHarnessAttemptEvent, normalizeHarnessDecisionData } = require("./harness_retry_record.cjs");
const { sessionMessageTimestamp } = require("./unified_session_order.cjs");
const { isStructuralDiffEventType, projectStructuralDiffEvent } = require("./structural_diff_session.cjs");

/** AWF failed-request origins: provider response versus AWF-originated rejection. */
const ERROR_SOURCES = new Set(["upstream", "awf"]);
const SELECTION_SOURCES = new Set(["router", "fallback"]);
const SUBAGENT_SELECTION_SOURCES = new Set(["router", "tier_fallback"]);
const MODEL_ROUTING_EFFORTS = new Set(["none", "minimal", "low", "medium", "high", "xhigh", "max"]);
const FALLBACK_TIERS = new Set(["standard", "premium", "unclassified", "lightweight", "none"]);
const ADAPTIVE_ROUTING_ROLES = new Set(["observe", "serve", "test", "probe", "ordinary"]);
const ADAPTIVE_ROUTING_MODES = new Set(["observe", "live"]);
const AZURE_BROKER_EVENTS = [
  "broker.ready",
  "broker.request",
  "broker.request.failed",
  "broker.audit.truncated",
  "token.cache.hit",
  "token.renew.start",
  "token.renew.join",
  "token.renew.success",
  "token.renew.failed",
  "azure.assertion.start",
  "azure.assertion.success",
  "azure.agent.exchange.start",
  "azure.agent.exchange.success",
  "azure.exchange.start",
  "azure.exchange.success",
  "azure.exchange.failed",
];

/** @param {unknown} event @returns {string | undefined} */
function azureBrokerEvent(event) {
  return AZURE_BROKER_EVENTS.find(allowed => allowed === event);
}

const SCOPED_AGENT_TYPES = new Set([
  "session.init",
  "session.start",
  "session.error",
  "session.info",
  "session.shutdown",
  "session.task_complete",
  "user.message",
  "assistant.message",
  "assistant.reasoning",
  "assistant.message_update",
  "assistant.refusal",
  "tool.execution_start",
  "tool.execution_update",
  "tool.execution_complete",
  "usage.report",
  "session.result",
  "engine.retry",
  "model.call_final_result",
]);

/** @type {Fields} */
const USAGE_FIELDS = {
  totalTokens: ["totalTokens", "total_tokens"],
  inputTokens: ["inputTokens", "input_tokens"],
  outputTokens: ["outputTokens", "output_tokens"],
  reasoningOutputTokens: ["reasoningOutputTokens", "reasoning_output_tokens", "reasoning_tokens"],
  cacheReadInputTokens: ["cacheReadInputTokens", "cache_read_input_tokens", "cache_read_tokens"],
  cacheCreationInputTokens: ["cacheCreationInputTokens", "cache_creation_input_tokens", "cache_write_tokens"],
  inputTokensIncludeCache: ["inputTokensIncludeCache", "input_tokens_include_cache"],
  overflowedTokens: ["overflowedTokens", "overflowed_tokens"],
};
const AIC_RESOLVABLE_PHASES = new Set(["detection", "evals"]);

/** @type {Fields} */
const TOOL_FIELDS = {
  toolCallId: ["toolCallId", "tool_call_id", "tool_use_id"],
  toolName: ["toolName", "tool_name"],
  messageId: ["messageId", "message_id"],
  model: ["model"],
  mcpServerName: ["mcpServerName"],
  parentToolCallId: ["parentToolCallId"],
  stepIndex: ["stepIndex", "step_index"],
};
const CONTEXT_ACTION_FIELDS = { conversationId: ["conversationId"], contextActionKind: ["contextActionKind"] };
const CONTEXT_ACTION_KINDS = new Set(["task", "polling", "retry", "history"]);
const CONTEXT_USAGE_FIELDS = ["inputTokens", "outputTokens", "cacheReadInputTokens", "cacheCreationInputTokens", "inputTokensIncludeCache"];
const CONTEXT_COMPACTION_START_FIELDS = ["compactionId", "agentId", "conversationId", "beforeSegmentId", "strategy", "trigger", "preContextTokens"];
const CONTEXT_COMPACTION_END_FIELDS = [...CONTEXT_COMPACTION_START_FIELDS, "afterSegmentId", "postContextTokens", "summaryTokens", "inferenceCallIds", "status", "durationMs"];

/** @param {string[]} keys @returns {Fields} */
const exactFields = keys => Object.fromEntries(keys.map(key => [key, [key]]));
/** @type {Fields} */
const RUNTIME_FIELDS = {
  event: ["event", "type", "event_name", "eventName"],
  level: ["level"],
  status: ["status"],
  message: ["message"],
  reason: ["reason"],
  requestId: ["requestId", "request_id", "rid"],
};
/** @type {Fields} */
const STEERING_FIELDS = { type: ["type"], threshold: ["threshold"] };
const STEERING_TYPES = new Set(["ai_credit", "timeout", "token"]);
const STEERING_THRESHOLDS = new Set([80, 90, 95, 99]);
/** @type {Fields} */
const STEERING_DELIVERY_FIELDS = { type: ["type"], trigger: ["trigger"], threshold: ["threshold"], conversation: ["conversation"], first: ["first"] };
const STEERING_DELIVERY_TYPES = new Set(["ai_credit", "timeout"]);
const STEERING_CONVERSATION = /^[0-9a-f]{12}$/;

/**
 * Projects an AWF steering_delivery record, or returns undefined when it does not
 * match the AWF contract: a threshold notice carries 80, 90, 95 or 99, a
 * little_left notice a null threshold, and the conversation is a 12-hex-digit
 * per-run key or null.
 * @param {any} value
 * @returns {Record<string, any> | undefined}
 */
function normalizeSteeringDelivery(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const delivery = selectFields(value, STEERING_DELIVERY_FIELDS);
  if (!STEERING_DELIVERY_TYPES.has(delivery.type) || typeof delivery.first !== "boolean") return undefined;
  if (delivery.trigger === "threshold" ? !STEERING_THRESHOLDS.has(delivery.threshold) : delivery.trigger !== "little_left" || delivery.threshold !== null) return undefined;
  if (delivery.conversation !== null && !(typeof delivery.conversation === "string" && STEERING_CONVERSATION.test(delivery.conversation))) return undefined;
  return delivery;
}
/** @type {Fields} */
const MCP_FIELDS = {
  serverName: ["serverName", "server_name", "server_id"],
  sessionId: ["sessionId", "session_id"],
  direction: ["direction"],
  rpcId: ["rpcId"],
  method: ["method"],
  toolName: ["toolName", "tool_name"],
  toolCallId: ["toolCallId", "tool_call_id"],
  requestId: ["requestId", "request_id"],
  durationMs: ["durationMs", "duration_ms", "duration"],
  inputSize: ["inputSize", "input_size"],
  outputSize: ["outputSize", "output_size"],
  status: ["status"],
  httpStatus: ["httpStatus"],
  retryHint: ["retryHint"],
  integrityBelowMinimum: ["integrityBelowMinimum"],
  reason: ["reason"],
  error: ["error"],
};
/** @type {Fields} */
const GRADER_FIELDS = {
  id: ["id"],
  name: ["name"],
  status: ["status"],
  value: ["value"],
  score: ["score"],
  unit: ["unit"],
  passed: ["passed"],
  direction: ["direction"],
  threshold: ["threshold"],
  error: ["error"],
  source: ["source"],
  enabled: ["enabled"],
  min: ["min"],
  max: ["max"],
  digest: ["digest"],
  severity: ["severity"],
  message: ["message"],
};
const MODEL_ROUTING_FIELDS = {
  status: ["status"],
  source: ["source"],
  provider: ["provider"],
  wireModel: ["wire_model", "wireModel"],
  model: ["model"],
  effort: ["effort"],
  appliedEffort: ["applied_effort", "appliedEffort"],
  effectiveEndpoint: ["effective_endpoint", "effectiveEndpoint", "endpoint"],
  selectedEndpoint: ["selected_endpoint", "selectedEndpoint"],
  mode: ["mode"],
  selectedId: ["selected_id", "selectedId"],
  routerVersion: ["router_version", "routerVersion"],
  selectionSource: ["selection_source", "selectionSource"],
  fallbackReason: ["fallback_reason", "fallbackReason"],
  fallbackTier: ["fallback_tier", "fallbackTier"],
  failureCode: ["failure_code", "failureCode"],
};
const MODEL_SELECTION_FIELDS = {
  status: ["status"],
  configuredModel: ["configured_model", "configuredModel"],
  resolvedModel: ["resolved_model", "resolvedModel"],
  effectiveModel: ["effective_model", "effectiveModel"],
};
/** @type {Fields} */
const EPISODE_LINEAGE_FIELDS = {
  episodeId: ["episodeId", "episode_id"],
  hopId: ["hopId", "hop_id"],
  parentHopId: ["parentHopId", "parent_hop_id"],
  originEvent: ["originEvent", "origin_event"],
  rootRepo: ["rootRepo", "root_repo"],
  rootWorkflowId: ["rootWorkflowId", "root_workflow_id"],
  rootRunId: ["rootRunId", "root_run_id"],
  parentRepo: ["parentRepo", "repo"],
  parentRunId: ["parentRunId", "run_id"],
  parentRunAttempt: ["parentRunAttempt", "run_attempt"],
  parentWorkflowId: ["parentWorkflowId", "workflow_id"],
  parentWorkflowCallId: ["parentWorkflowCallId", "workflow_call_id"],
  parentEventType: ["parentEventType", "event_type"],
};
/** @type {Fields} */
const SAFE_OUTPUT_FIELDS = {
  type: ["type"],
  repo: ["repo", "repository"],
  number: ["number"],
  provider: ["provider"],
  identifier: ["identifier"],
  url: ["url"],
  status: ["status"],
  errorCode: ["errorCode", "error_code"],
  messageIndex: ["messageIndex"],
  staged: ["staged"],
};
/** @type {Fields} */
const MESSAGE_FIELDS = {
  sourceEngine: ["sourceEngine"],
  content: ["content"],
  delta: ["delta"],
  partial: ["partial"],
  messageId: ["messageId", "message_id"],
  contentIndex: ["contentIndex"],
  channel: ["channel"],
  sessionId: ["sessionId", "session_id"],
  agentId: ["agentId"],
  parentToolUseId: ["parentToolUseId", "parent_tool_use_id"],
  model: ["model"],
  apiCallId: ["apiCallId"],
  interactionId: ["interactionId"],
  turnId: ["turnId"],
  parentToolCallId: ["parentToolCallId"],
};

/** @type {Fields} */
const TASK_FIELDS = {
  taskId: ["taskId", "task_id"],
  toolCallId: ["toolCallId", "tool_use_id"],
  taskType: ["taskType", "task_type"],
  workflowName: ["workflowName", "workflow_name"],
  status: ["status"],
  sessionId: ["sessionId", "session_id"],
  parentToolUseId: ["parentToolUseId", "parent_tool_use_id"],
};

/** @type {Record<string, Fields>} */
const EVENT_FIELDS = {
  "runtime.container": {},
  "durable.restore": { engine: ["engine"], storage: ["storage"], runId: ["runId"], runAttempt: ["runAttempt"], status: ["status"], parentRunId: ["parentRunId"], artifactId: ["artifactId"] },
  "durable.session": { engine: ["engine"], storage: ["storage"], runId: ["runId"], runAttempt: ["runAttempt"], status: ["status"], parentRunId: ["parentRunId"], sessionId: ["sessionId"] },
  "model.inventory": {},
  "mcp.inventory": {},
  "plugin.installation": {
    plugin: ["plugin"],
    repository: ["repository"],
    ref: ["ref"],
    path: ["path"],
    status: ["status"],
  },
  ...COPILOT_WORKFLOW_EVENT_FIELDS,
  "session.format": { version: ["version"] },
  "workflow.job_result": { jobId: ["jobId"], result: ["result"], durationMs: ["durationMs"] },
  "memory.push": { memoryId: ["memoryId"], jobResult: ["jobResult"], outcome: ["outcome"], status: ["status"], branch: ["branch"], commit: ["commit"] },
  "agent.execution": { categories: ["categories"], errorCodes: ["errorCodes"], errorTypes: ["errorTypes"], exitCode: ["exitCode", "exit_code"] },
  "harness.retry": {},
  "harness.attempt": {},
  "harness.decision": {},
  "engine.retry": { sourceEngine: ["sourceEngine"], sourceType: ["sourceType"], errors: ["errors"] },
  "session.compaction_start": exactFields(["compactionAttemptId", "trigger"]),
  "session.compaction_summarized": exactFields(["compactionAttemptId", "applyPending", "outcome"]),
  "session.compaction_complete": exactFields(["compactionAttemptId", "success", "outcome", "outcomeReason", "trigger", "tokenAccountingBasis"]),
  "session.usage_record": {},
  "skill.invoked": { name: ["name"], path: ["path"], source: ["source"], trigger: ["trigger"], model: ["model"], invokedAtTurn: ["invokedAtTurn"] },
  "skill.context_delivered_ref": { interactionId: ["interactionId"], source: ["source"], contentId: ["contentId"] },
  "skill.inventory": { skills: ["skills"] },
  "agbom.skills": { skills: ["skills"] },
  "skill.conflict": { name: ["name"], kind: ["kind"], sources: ["sources"] },
  "session.init": {
    sourceEngine: ["sourceEngine"],
    agentVersion: ["agentVersion", "agent_version"],
    provider: ["provider"],
    model: ["model", "selectedModel"],
    sessionId: ["sessionId", "session_id"],
    cwd: ["cwd"],
    reasoningEffort: ["reasoningEffort"],
  },
  "session.shutdown": {
    shutdownType: ["shutdownType"],
    errorReason: ["errorReason"],
    premiumRequests: ["premiumRequests", "totalPremiumRequests"],
    totalNanoAiu: ["totalNanoAiu"],
    totalApiDurationMs: ["totalApiDurationMs"],
    sessionStartTime: ["sessionStartTime"],
    currentModel: ["currentModel"],
  },
  "session.task_complete": { success: ["success"] },
  "user.message": MESSAGE_FIELDS,
  "prompt.system": { content: ["content"] },
  "prompt.user": { content: ["content"] },
  "assistant.message": MESSAGE_FIELDS,
  "assistant.refusal": { ...MESSAGE_FIELDS, reason: ["reason"], policyCategory: ["policyCategory"], explanation: ["explanation"] },
  "assistant.reasoning": MESSAGE_FIELDS,
  "assistant.message_update": { ...MESSAGE_FIELDS, sourceType: ["sourceType"], type: ["type"], usageSnapshot: ["usageSnapshot", "usage"] },
  "tool.execution_start": { ...TOOL_FIELDS, ...CONTEXT_ACTION_FIELDS, input: ["input", "parameters", "arguments", "argumentText"], inputTruncated: ["inputTruncated"], command: ["command"] },
  "tool.execution_update": {
    ...TOOL_FIELDS,
    input: ["input", "parameters", "arguments"],
    output: ["output", "partialResult"],
    partial: ["partial"],
    delta: ["delta"],
    contentIndex: ["contentIndex"],
    sourceType: ["sourceType"],
    usageSnapshot: ["usageSnapshot"],
    durationMs: ["durationMs"],
    status: ["status"],
    command: ["command"],
    taskId: ["taskId", "task_id"],
    taskType: ["taskType", "task_type"],
    error: ["error"],
  },
  "tool.execution_complete": {
    ...TOOL_FIELDS,
    ...CONTEXT_ACTION_FIELDS,
    success: ["success"],
    output: ["output"],
    outputTruncated: ["outputTruncated"],
    structuredContent: ["structuredContent"],
    result: ["result"],
    error: ["error"],
    fileEdits: ["fileEdits"],
    durationMs: ["durationMs", "duration_ms"],
    exitCode: ["exitCode", "exit_code"],
    status: ["status"],
    isError: ["isError", "is_error"],
    taskId: ["taskId"],
    taskType: ["taskType"],
    workflowName: ["workflowName"],
    workflowRunId: ["workflowRunId"],
  },
  "session.result": {
    sourceEngine: ["sourceEngine"],
    numTurns: ["numTurns", "num_turns"],
    durationMs: ["durationMs", "duration_ms"],
    totalCostUsd: ["totalCostUsd", "total_cost_usd"],
    status: ["status"],
    sourceType: ["sourceType"],
    errors: ["errors"],
    permissionDenials: ["permissionDenials", "permission_denials"],
    agentMetrics: ["agentMetrics"],
  },
  "session.error": {
    error: ["error"],
    message: ["message"],
    content: ["content"],
    code: ["code"],
    statusCode: ["statusCode"],
    errorType: ["errorType"],
    model: ["model"],
    severity: ["severity"],
    status: ["status"],
    sourceType: ["sourceType"],
    exitCode: ["exitCode", "exit_code"],
  },
  "session.info": {
    message: ["message"],
    content: ["content"],
    model: ["model"],
    status: ["status"],
    sourceType: ["sourceType"],
    role: ["role"],
    messageId: ["messageId"],
    toolCallId: ["toolCallId"],
    toolName: ["toolName"],
    usageSnapshot: ["usageSnapshot"],
    estimatedTokens: ["estimatedTokens"],
    estimatedTokensDelta: ["estimatedTokensDelta"],
    cwd: ["cwd"],
    branch: ["branch"],
    kind: ["kind"],
    rateLimitInfo: ["rateLimitInfo", "rate_limit_info"],
    isAuthenticating: ["isAuthenticating", "is_authenticating"],
    output: ["output"],
  },
  "mcp.rpc.request": MCP_FIELDS,
  "mcp.rpc.response": MCP_FIELDS,
  "mcp.difc.filtered": MCP_FIELDS,
  "mcp.guard.blocked": MCP_FIELDS,
  "mcp.tool_call": MCP_FIELDS,
  "mcp.event": { ...RUNTIME_FIELDS, serverName: ["serverName", "server_name"] },
  "firewall.http_access": {
    host: ["host", "domain"],
    method: ["method"],
    status: ["status", "http_status"],
    decision: ["decision", "squid_request_status"],
    bytes: ["bytes"],
    durationMs: ["durationMs", "duration_ms"],
  },
  "firewall.steering": { ...RUNTIME_FIELDS, threshold: ["threshold"], trigger: ["trigger"], conversation: ["conversation"] },
  "firewall.event": RUNTIME_FIELDS,
  "firewall.token_usage": {
    provider: ["provider"],
    model: ["model"],
    purpose: ["purpose"],
    agentName: ["agentName", "agent_name"],
    callerSource: ["callerSource", "caller_source"],
    path: ["path", "endpoint"],
    xInitiator: ["x_initiator", "xInitiator"],
    requestId: ["requestId", "request_id"],
    status: ["status"],
    aic: ["aic", "ai_credits_this_response", "aiCreditsThisResponse"],
    totalAic: ["totalAic", "aiCreditsTotal", "ai_credits_total", "ai_credits", "aiCredits"],
    premiumRequests: ["premiumRequests", "premium_requests"],
    durationMs: ["durationMs", "duration_ms"],
    steering: ["steering"],
    steeringDelivery: ["steeringDelivery", "steering_delivery"],
  },
  "firewall.model_routing": {
    schema: ["_schema", "schema"],
    stage: ["stage"],
    purpose: ["purpose"],
    role: ["role"],
    attempt: ["attempt"],
    classifierModel: ["classifier_model", "classifierModel"],
    classifierEffort: ["classifier_effort", "classifierEffort"],
    objective: ["objective"],
    provider: ["provider"],
    labels: ["labels"],
    mode: ["mode"],
    classifierAttempts: ["classifier_attempts", "classifierAttempts"],
    degradedClassification: ["degraded_classification", "degradedClassification"],
    degradedReason: ["degraded_reason", "degradedReason"],
    selectedId: ["selected_id", "selectedId"],
    selectedProvider: ["selected_provider", "selectedProvider"],
    selectedModel: ["selected_model", "selectedModel"],
    selectedEffort: ["selected_effort", "selectedEffort"],
    effort: ["effort"],
    wireModel: ["wire_model", "wireModel"],
    endpoint: ["endpoint"],
    router: ["router"],
    latencyMs: ["latency_ms", "latencyMs"],
    code: ["code"],
    requestId: ["request_id", "requestId"],
    routed: ["routed"],
    deviations: ["deviations"],
    requestedModel: ["requested_model", "requestedModel"],
    requestedEffort: ["requested_effort", "requestedEffort"],
    outcome: ["outcome"],
    rankedChoices: ["ranked_choices", "rankedChoices"],
    eligibleChoices: ["eligible_choices", "eligibleChoices"],
    catalogueOverlap: ["catalogue_overlap", "catalogueOverlap"],
    modelListAttempts: ["model_list_attempts", "modelListAttempts"],
    modelListResult: ["model_list_result", "modelListResult"],
    selectedEndpoint: ["selected_endpoint", "selectedEndpoint"],
    requestedEndpoint: ["requested_endpoint", "requestedEndpoint"],
    upstreamEndpoint: ["upstream_endpoint", "upstreamEndpoint"],
    unavailable: ["unavailable"],
    status: ["status"],
    phase: ["phase"],
    errorCode: ["error_code", "errorCode"],
    errorType: ["error_type", "errorType"],
    errorSource: ["error_source", "errorSource"],
    selectionSource: ["selection_source", "selectionSource"],
    fallbackReason: ["fallback_reason", "fallbackReason"],
    fallbackTier: ["fallback_tier", "fallbackTier"],
  },
  // Selection receipt written by the AWF host before the primary starts (AWF event "adaptive_selection").
  "firewall.adaptive_routing": {
    v: ["v"],
    workflow: ["workflow"],
    run: ["run"],
    generation: ["generation"],
    mode: ["mode"],
    scope: ["scope"],
    role: ["role"],
    exploreAllowed: ["explore_allowed", "exploreAllowed"],
    selected: ["selected"],
    ordinary: ["ordinary"],
    would: ["would"],
    incumbent: ["incumbent"],
    costs: ["costs"],
    concurrency: ["concurrency"],
    reason: ["reason"],
  },
  "firewall.agent_runtime_outcome": {},
  // Identifier-only projection; response bodies, headers and messages are never copied.
  "firewall.upstream_error": {
    requestId: ["request_id", "requestId"],
    provider: ["provider"],
    model: ["model"],
    httpStatus: ["status", "httpStatus"],
    errorCode: ["error_code", "errorCode"],
    errorType: ["error_type", "errorType"],
    errorParam: ["error_param", "errorParam"],
  },
  "safe_output.request": SAFE_OUTPUT_FIELDS,
  "safe_output.result": SAFE_OUTPUT_FIELDS,
  "safe_output.execution": SAFE_OUTPUT_FIELDS,
  "safe_output.error": SAFE_OUTPUT_FIELDS,
  "lifecycle.adoption": {
    sourceRunId: ["sourceRunId"],
    sourceWorkflow: ["sourceWorkflow"],
    repository: ["repository"],
    outputType: ["outputType"],
    deliveryState: ["deliveryState"],
    deliverySignal: ["deliverySignal"],
    deliveryAt: ["deliveryAt"],
    deliveryObservedAt: ["deliveryObservedAt"],
    deliverySource: ["deliverySource"],
    adoptionState: ["adoptionState"],
    adoptionSignal: ["adoptionSignal"],
    adoptionAt: ["adoptionAt"],
    adoptionObservedAt: ["adoptionObservedAt"],
    adoptionSource: ["adoptionSource"],
    adoptionRuleVersion: ["adoptionRuleVersion"],
    acceptanceKind: ["acceptanceKind"],
    humanVerified: ["humanVerified"],
    adoptionCoverage: ["adoptionCoverage"],
    survivalState: ["survivalState"],
    survivalSignal: ["survivalSignal"],
    survivalObservedAt: ["survivalObservedAt"],
    survivalCoverage: ["survivalCoverage"],
  },
  "experiment.state": { runId: ["runId", "run_id"], assignments: ["assignments"], counts: ["counts"] },
  "grader.manifest": { version: ["version"], customGraders: ["customGraders"] },
  "grader.result": GRADER_FIELDS,
  "eval.result": { id: ["id"], answer: ["answer"], model: ["model"], error: ["error"], runId: ["runId", "runid", "run_id"], assignments: ["assignments", "experiments"] },
  "github_api.rate_limit": {
    source: ["source"],
    credentialSource: ["credentialSource", "credential_source"],
    operation: ["operation"],
    resource: ["resource"],
    limit: ["limit"],
    remaining: ["remaining"],
    used: ["used"],
    reset: ["reset"],
    attempt: ["attempt"],
    delayMs: ["delayMs", "delay_ms"],
    status: ["status"],
  },
  "execution.result": { outcome: ["outcome"], conclusion: ["conclusion"], exitCode: ["exitCode", "exit_code"], durationMs: ["durationMs", "duration_ms"], startedAt: ["startedAt", "started_at"], finishedAt: ["finishedAt", "finished_at"] },
  "detection.result": {
    jobResult: ["jobResult", "job_result"],
    conclusion: ["conclusion"],
    reason: ["reason"],
    promptInjection: ["promptInjection", "prompt_injection"],
    secretLeak: ["secretLeak", "secret_leak"],
    maliciousPatch: ["maliciousPatch", "malicious_patch"],
  },
  "guardrail.admission": {
    status: ["status"],
    maxAiCredits: ["maxAiCredits"],
    threatDetectionMaxAiCredits: ["threatDetectionMaxAiCredits"],
    evalsMaxAiCredits: ["evalsMaxAiCredits"],
  },
  "guardrail.daily_aic": {
    status: ["status"],
    exceeded: ["exceeded"],
    total: ["total"],
    estimated: ["estimated"],
    threshold: ["threshold"],
  },
  "workflow.info": {
    dryRun: ["dryRun", "dry_run"],
    systemPromptMode: ["systemPromptMode", "system_prompt_mode"],
    engineId: ["engineId", "engine_id", "engine"],
    engineHarness: ["engineHarness", "engine_harness"],
    agentVersion: ["agentVersion", "agent_version"],
    cliVersion: ["cliVersion", "cli_version"],
    awfVersion: ["awfVersion", "awf_version"],
    mcpgVersion: ["mcpgVersion", "mcpg_version", "awmg_version"],
    model: ["model"],
    requestedModel: ["requested_model", "requestedModel", "model"],
    fallbackModel: ["fallback_model", "fallbackModel"],
    modelRouting: ["modelRouting", "model_routing"],
    modelSelection: ["modelSelection", "model_selection"],
    triggerType: ["triggerType", "event_name"],
    workflow: ["workflow", "workflow_name"],
    workflowId: ["workflowId", "workflow_id"],
    workflowRef: ["workflowRef", "workflow_ref"],
    workflowSha: ["workflowSha", "workflow_sha"],
    workflowCallId: ["workflowCallId", "workflow_call_id"],
    callerWorkflowRef: ["callerWorkflowRef", "caller_workflow_ref"],
    splitSignature: ["splitSignature", "split_signature"],
    splitFormatVersion: ["splitFormatVersion", "split_format_version"],
    splitCalleeVersion: ["splitCalleeVersion", "split_callee_version"],
    repository: ["repository"],
    runId: ["runId", "run_id"],
    runAttempt: ["runAttempt", "run_attempt"],
    serverUrl: ["serverUrl", "server_url"],
    ref: ["ref"],
    sha: ["sha"],
    actor: ["actor"],
    // @safe-outputs-exempt SEC-005: display/telemetry-only metadata, not a cross-repo API write target.
    // Remove this exemption and validate the allowlist if this module gains cross-repo writes.
    targetRepo: ["targetRepo", "target_repo"],
    episode: ["episode"],
  },
  "model_routing.outcome": {
    status: ["status"],
    wireModel: ["wire_model", "wireModel"],
    effectiveEndpoint: ["effective_endpoint", "effectiveEndpoint", "endpoint"],
    selectedEndpoint: ["selected_endpoint", "selectedEndpoint"],
    effort: ["effort"],
    appliedEffort: ["applied_effort", "appliedEffort"],
    failureCode: ["failure_code", "failureCode"],
  },
};
EVENT_FIELDS["session.start"] = EVENT_FIELDS["session.init"];
EVENT_FIELDS["firewall.routing_learning"] = EVENT_FIELDS["firewall.adaptive_routing"];
EVENT_FIELDS["usage.report"] = { ...EVENT_FIELDS["firewall.token_usage"], stepIndex: ["stepIndex", "step_index"] };
EVENT_FIELDS["context.coverage"] = exactFields(["inference", "taskInference", "compaction", "history", "actions"]);
EVENT_FIELDS["context.inference"] = exactFields(["callId", "agentId", "conversationId", "segmentId", "model", "provider", "contextWindowTokens", "purpose", "status", "durationMs"]);
EVENT_FIELDS["history.retrieval"] = exactFields(["retrievalId", "agentId", "conversationId", "toolCallId", "mechanism", "status", "matchCount", "returnedTokens", "truncated", "durationMs", "sourceId", "sourceSequence"]);
for (const type of Object.values(DYNAMIC_WORKFLOW_EVENT_TYPES)) {
  EVENT_FIELDS[type] = TASK_FIELDS;
}

/** @param {string} type */
function hasUnifiedSessionPayload(type) {
  return Object.hasOwn(EVENT_FIELDS, type);
}

/**
 * Prefer an explicitly supplied canonical field, including false, zero, and null.
 * @param {any} value
 * @param {Fields} fields
 * @returns {Record<string, any>}
 */
function selectFields(value, fields) {
  const result = {};
  for (const [key, aliases] of Object.entries(fields)) {
    const alias = aliases.find(name => value != null && Object.hasOwn(value, name) && value[name] !== undefined);
    if (alias !== undefined) result[key] = structuredClone(value[alias]);
  }
  return result;
}

/** @param {Record<string, any>} record @returns {any} */
function evalResultRunId(record) {
  return EVENT_FIELDS["eval.result"].runId.reduce((runId, alias) => runId ?? record[alias], undefined);
}

/** @param {any} source @param {Record<string, any>} data @param {Record<string, any>} usage */
function resolveUsageAic(source, data, usage) {
  if (data.aic !== undefined || data.totalAic !== undefined) return;
  const provider = data.provider ?? source.usage?.provider;
  const model = data.model ?? source.usage?.model;
  if (typeof provider !== "string" || typeof model !== "string" || !findModelPricing(provider, model)) return;
  const tokens = [usage.inputTokens, usage.outputTokens, usage.cacheReadInputTokens, usage.cacheCreationInputTokens, usage.reasoningOutputTokens];
  if (!tokens.some(value => typeof value === "number" && value > 0) || tokens.some(value => value !== undefined && (typeof value !== "number" || !Number.isFinite(value) || value < 0))) return;
  const aic = computeInferenceAIC({
    provider,
    model,
    inputTokens: usage.inputTokens ?? 0,
    outputTokens: usage.outputTokens ?? 0,
    cacheReadTokens: usage.cacheReadInputTokens ?? 0,
    cacheWriteTokens: usage.cacheCreationInputTokens ?? 0,
    reasoningTokens: usage.reasoningOutputTokens ?? 0,
    ...(typeof usage.inputTokensIncludeCache === "boolean" ? { inputTokensIncludeCache: usage.inputTokensIncludeCache } : {}),
  });
  if (Number.isFinite(aic)) data.aic = aic;
}

/**
 * Validate and project inventory formats together so collectors cannot accept
 * malformed snapshots that would otherwise look like genuinely empty inventories.
 * AWF writes null model and routing collections for unconfigured endpoints and
 * pending fetches; those stay unknown (omitted), never become empty arrays.
 * @param {any} value
 * @returns {import("./types/unified_session").ModelInventoryData | undefined}
 */
function normalizeModelInventoryData(value) {
  const isObject = entry => entry !== null && typeof entry === "object" && !Array.isArray(entry);
  // Model IDs, providers, and endpoints only need to be nonblank strings.
  const isNonBlank = entry => typeof entry === "string" && entry.trim().length > 0;
  // Reasoning efforts are short identifier tokens such as "low" or "xhigh", never free-form text.
  const isEffortToken = entry => typeof entry === "string" && /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/.test(entry);
  const firstField = (entry, names) => names.map(name => entry[name]).find(field => field !== undefined);
  const normalizeRouting = entries => {
    if (!Array.isArray(entries)) return undefined;
    const result = [];
    for (const entry of entries) {
      if (!isObject(entry)) return undefined;
      const modelId = firstField(entry, ["modelId", "model_id"]);
      const supportedEndpoints = firstField(entry, ["supportedEndpoints", "supported_endpoints"]);
      const efforts = firstField(entry, ["supportedReasoningEfforts", "supported_reasoning_efforts"]);
      const contextWindow = firstField(entry, ["contextWindowTokens", "context_window_tokens"]);
      if (!isNonBlank(modelId) || (supportedEndpoints !== undefined && (!Array.isArray(supportedEndpoints) || !supportedEndpoints.every(isNonBlank)))) return undefined;
      if (efforts != null && (!Array.isArray(efforts) || !efforts.every(isEffortToken))) return undefined;
      if (contextWindow != null && (!Number.isSafeInteger(contextWindow) || contextWindow <= 0)) return undefined;
      result.push({
        modelId,
        ...(supportedEndpoints !== undefined ? { supportedEndpoints: [...supportedEndpoints] } : {}),
        ...(efforts != null ? { supportedReasoningEfforts: [...efforts] } : {}),
        ...(contextWindow != null ? { contextWindowTokens: contextWindow } : {}),
      });
    }
    return result;
  };
  if (!isObject(value)) return undefined;
  let entries;
  if (value.endpoints !== undefined) {
    if (!Array.isArray(value.endpoints)) return undefined;
    entries = value.endpoints;
  } else if (value.providers !== undefined) {
    if (!isObject(value.providers)) return undefined;
    entries = [];
    for (const [provider, entry] of Object.entries(value.providers)) {
      if (!isObject(entry)) return undefined;
      entries.push({ ...entry, provider });
    }
  } else if (value.provider !== undefined) {
    entries = [value];
  } else {
    return undefined;
  }
  const topRouting = firstField(value, ["routingModels", "routing_models"]);
  const topRoutingModels = topRouting == null ? undefined : normalizeRouting(topRouting);
  if (topRouting != null && topRoutingModels === undefined) return undefined;
  /** @type {import("./types/unified_session").ModelInventoryData["endpoints"]} */
  const endpoints = [];
  for (const entry of entries) {
    if (!isObject(entry) || !isNonBlank(entry.provider)) return undefined;
    const configured = entry.configured;
    if (configured !== undefined && typeof configured !== "boolean") return undefined;
    const rawModels = firstField(entry, ["models", "available_models", "detected_models", "model_ids", "availableModels"]);
    /** @type {string[] | undefined} */
    let modelIds;
    if (rawModels == null) {
      // Only AWF's explicit endpoint state makes a missing model list an unknown rather than malformed inventory.
      if (configured === undefined) return undefined;
    } else {
      if (!Array.isArray(rawModels)) return undefined;
      modelIds = [];
      for (const model of rawModels) {
        const id = typeof model === "string" ? model : isObject(model) ? firstField(model, ["id", "name", "model"]) : undefined;
        if (!isNonBlank(id)) return undefined;
        modelIds.push(id);
      }
    }
    const endpointRouting = firstField(entry, ["routingModels", "routing_models"]);
    // An explicit endpoint-local null means no routing metadata; only an absent field inherits the top-level list.
    const routingModels = endpointRouting === undefined ? topRoutingModels : endpointRouting === null ? undefined : normalizeRouting(endpointRouting);
    if (endpointRouting != null && routingModels === undefined) return undefined;
    endpoints.push({
      provider: entry.provider,
      ...(configured !== undefined ? { configured } : {}),
      ...(modelIds !== undefined ? { models: modelIds } : {}),
      ...(routingModels !== undefined ? { routingModels: structuredClone(routingModels) } : {}),
    });
  }
  const modelsFetchComplete = firstField(value, ["modelsFetchComplete", "models_fetch_complete"]);
  if (modelsFetchComplete !== undefined && typeof modelsFetchComplete !== "boolean") return undefined;
  return { endpoints, ...(modelsFetchComplete !== undefined ? { modelsFetchComplete } : {}) };
}

/**
 * AWF persists route choices in rank order; keep only the position, optional ID, model, and supplied effort.
 * @param {any} choices
 * @returns {import("./types/unified_session").ModelRoutingRankedChoice[] | undefined}
 */
function normalizeRankedChoices(choices) {
  if (!Array.isArray(choices)) return undefined;
  return choices.map((choice, index) => {
    /** @type {import("./types/unified_session").ModelRoutingRankedChoice} */
    const entry = { rank: index + 1 };
    if (choice === null || typeof choice !== "object" || Array.isArray(choice)) return entry;
    if (typeof choice.id === "string") entry.id = choice.id;
    if (typeof choice.model === "string") entry.model = choice.model;
    if (typeof choice.effort === "string" || choice.effort === null) entry.effort = choice.effort;
    return entry;
  });
}

/**
 * Drop malformed AWF selection-provenance fields while keeping valid strings and explicit nulls.
 * @param {Record<string, any>} target
 * @param {ReadonlySet<string>} [allowedSources]
 */
function sanitizeModelRoutingFallbackFields(target, allowedSources = SELECTION_SOURCES) {
  if (Object.hasOwn(target, "selectionSource") && !allowedSources.has(target.selectionSource)) delete target.selectionSource;
  if (Object.hasOwn(target, "fallbackReason") && target.fallbackReason !== null && !isErrorIdentifier(target.fallbackReason)) delete target.fallbackReason;
  if (Object.hasOwn(target, "fallbackTier") && target.fallbackTier !== null && !FALLBACK_TIERS.has(target.fallbackTier)) delete target.fallbackTier;
}

const REQUEST_MODEL_FALLBACK_FIELDS = {
  model: ["model"],
  fromModel: ["fromModel", "from_model"],
  requestedModel: ["requestedModel", "requested_model"],
  provider: ["provider"],
  reason: ["reason"],
};

/**
 * Project AWF's per-request `model_fallback` object to safe identifier-only metadata.
 * Preserves an empty object when any non-array object is supplied so malformed subfields
 * never erase the structured fallback signal for downstream conflict checks.
 * @param {unknown} value
 * @returns {import("./types/unified_session").RequestModelFallback | undefined}
 */
function normalizeRequestModelFallback(value) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return undefined;
  const raw = selectFields(value, REQUEST_MODEL_FALLBACK_FIELDS);
  /** @type {import("./types/unified_session").RequestModelFallback} */
  const projected = {};
  for (const key of /** @type {const} */ ["model", "fromModel", "requestedModel"]) {
    if (isModelIdentifier(raw[key])) projected[key] = raw[key];
  }
  for (const key of /** @type {const} */ ["provider", "reason"]) {
    if (isErrorIdentifier(raw[key])) projected[key] = raw[key];
  }
  return projected;
}

/**
 * @param {unknown} type
 * @returns {type is "firewall.adaptive_routing" | "firewall.routing_learning"}
 */
function isAdaptiveRoutingReceiptType(type) {
  return type === "firewall.adaptive_routing" || type === "firewall.routing_learning";
}

/**
 * Sanitize adaptive routing receipt fields in place to match unified-session.schema.json.
 * @param {Record<string, any>} data
 */
function sanitizeAdaptiveRoutingFields(data) {
  const isObj = (/** @type {unknown} */ v) => v !== null && typeof v === "object" && !Array.isArray(v);
  if (Object.hasOwn(data, "v") && !(Number.isInteger(data.v) && data.v > 0)) delete data.v;
  if (Object.hasOwn(data, "role") && !ADAPTIVE_ROUTING_ROLES.has(data.role)) delete data.role;
  if (Object.hasOwn(data, "mode") && data.mode !== null && !ADAPTIVE_ROUTING_MODES.has(data.mode)) delete data.mode;
  if (Object.hasOwn(data, "exploreAllowed") && typeof data.exploreAllowed !== "boolean") delete data.exploreAllowed;
  if (Object.hasOwn(data, "reason") && !isErrorIdentifier(data.reason)) delete data.reason;
  for (const k of ["workflow", "selected", "ordinary"]) if (Object.hasOwn(data, k) && typeof data[k] !== "string") delete data[k];
  for (const k of ["generation", "scope", "would"]) if (Object.hasOwn(data, k) && data[k] !== null && typeof data[k] !== "string") delete data[k];
  if (Object.hasOwn(data, "run")) {
    const r = data.run;
    if (!isObj(r) || typeof r.id !== "string" || !Number.isInteger(r.attempt) || r.attempt < 1) delete data.run;
    else data.run = { id: r.id, attempt: r.attempt };
  }
  if (Object.hasOwn(data, "incumbent") && data.incumbent !== null) {
    const inc = data.incumbent;
    if (!isObj(inc) || (inc.before !== null && typeof inc.before !== "string") || (inc.after !== null && typeof inc.after !== "string")) delete data.incumbent;
    else data.incumbent = { before: inc.before, after: inc.after };
  }
  if (Object.hasOwn(data, "concurrency") && data.concurrency !== null) {
    const c = data.concurrency;
    const inFlight = isObj(c) ? (c.in_flight ?? c.inFlight) : undefined;
    if (!isObj(c) || typeof c.turn !== "boolean" || !Number.isInteger(inFlight) || inFlight < 0 || (c.capacity !== null && (!Number.isInteger(c.capacity) || c.capacity < 0))) {
      delete data.concurrency;
    } else {
      data.concurrency = { turn: c.turn, in_flight: inFlight, capacity: c.capacity };
    }
  }
  if (Object.hasOwn(data, "costs")) {
    if (!isObj(data.costs)) delete data.costs;
    else {
      /** @type {Record<string, { credits: number, basis: "measured" | "estimated" }>} */
      const clean = {};
      for (const [pair, e] of Object.entries(data.costs)) {
        if (pair && isObj(e) && typeof e.credits === "number" && Number.isFinite(e.credits) && e.credits >= 0 && (e.basis === "measured" || e.basis === "estimated")) {
          clean[pair] = { credits: e.credits, basis: e.basis };
        }
      }
      data.costs = clean;
    }
  }
}

/**
 * Compact known payloads without truncating text or changing native parser traces.
 * Unknown extension data remains opaque for forward compatibility.
 * @param {SessionEvent} event
 * @param {string} [phase]
 * @param {boolean} [copilotSource] Set by the collector for raw sources; omitted when reprojecting unified data.
 * @returns {SessionEvent}
 */
function normalizeUnifiedSessionEvent(event, phase, copilotSource) {
  /** @type {any} */
  const source = event.type.startsWith("tool.") ? redactArtifactToolCalls([event.data])[0] : event.data;
  if (isStructuralDiffEventType(event.type)) {
    const data = projectStructuralDiffEvent(event.type, source);
    if (!data) throw new Error(`${ERR_VALIDATION}: Invalid structural diff event`);
    return { type: event.type, data: { ...data } };
  }
  if (event.type === "connector.azure_token_broker") {
    const name = azureBrokerEvent(source?.event);
    if (!name) throw new Error(`${ERR_VALIDATION}: Invalid Azure token broker event`);
    return { type: "connector.azure_token_broker", timestamp: event.timestamp, data: { event: name } };
  }
  if (event.type === "session.result") {
    const retry =
      source.engineRetry && typeof source.engineRetry === "object" && !Array.isArray(source.engineRetry)
        ? source.engineRetry
        : source.subtype === "api_retry"
          ? { attempt: source.attempt, maxRetries: source.max_retries, backoffMs: source.retry_delay_ms }
          : { attempt: event.reconnectAttempt, maxRetries: event.maxReconnects };
    if (Number.isSafeInteger(retry.attempt) && retry.attempt >= 1) {
      return normalizeUnifiedSessionEvent(
        {
          ...event,
          type: "engine.retry",
          data: {
            ...source,
            attempt: retry.attempt,
            maxRetries: retry.maxRetries,
            backoffMs: retry.backoffMs,
            sourceEngine: source.sourceEngine ?? (source.subtype === "api_retry" ? "claude" : event.reconnectAttempt !== undefined ? "codex" : undefined),
          },
        },
        phase
      );
    }
  }
  const known = hasUnifiedSessionPayload(event.type);
  const compactionFields = event.type === "session.compaction_start" ? CONTEXT_COMPACTION_START_FIELDS : event.type === "session.compaction_end" ? CONTEXT_COMPACTION_END_FIELDS : undefined;
  const data =
    event.type === "mcp.configuration"
      ? normalizeMcpConfigurationData(source)
      : compactionFields && typeof source.compactionId === "string"
        ? selectFields(source, exactFields(compactionFields))
        : known
          ? selectFields(source, EVENT_FIELDS[event.type])
          : structuredClone(source);
  if (event.type === "execution.result" && phase === "evals") {
    const streak = routingFailureStreak(source.failureStreak);
    if (streak) data.failureStreak = streak;
  }
  if (event.type === "eval.result") {
    const observations = routingJudgeObservations(data.id, source.observations);
    if (observations) data.observations = observations;
    if (data.id === "routing_environment" && data.answer === "NO") {
      if (["credits", "other"].includes(source.recordedLimit)) data.recordedLimit = source.recordedLimit;
      else if (["YES", "NO", "UNKNOWN", "UNAVAILABLE"].includes(source.limitAnswer)) data.limitAnswer = source.limitAnswer;
    }
  }
  if (event.type === "context.inference") data.usage = selectFields(source.usage, exactFields(CONTEXT_USAGE_FIELDS));
  if (event.type === "history.retrieval") {
    for (const [field, keys] of Object.entries({ attributions: ["callId", "tokens"], evidence: ["id", "sourceId", "sequence"] })) {
      if (Array.isArray(source[field])) data[field] = source[field].map(entry => selectFields(entry, exactFields(keys)));
    }
  }
  if (event.type === "tool.execution_start" || event.type === "tool.execution_complete") {
    if (!CONTEXT_ACTION_KINDS.has(data.contextActionKind)) delete data.contextActionKind;
    if (typeof data.conversationId !== "string") delete data.conversationId;
  }
  if (event.type === "session.shutdown" && (copilotSource === true || (copilotSource === undefined && Object.hasOwn(source, "aiCreditsStatus")))) {
    const snapshot = copilotSource ? source.accountingSnapshot : source;
    const status = snapshot?.aiCreditsStatus;
    const total = snapshot?.totalNanoAiu;
    if ((status === "complete" || status === "partial") && isTokenCount(total) && (source.totalNanoAiu === undefined || source.totalNanoAiu === total)) {
      data.aiCreditsStatus = status;
      data.totalNanoAiu = total;
    } else {
      data.aiCreditsStatus = "unavailable";
      delete data.totalNanoAiu;
    }
  }
  if (event.type === "session.init" || event.type === "session.start") {
    for (const field of ["agentVersion", "provider"]) {
      if (typeof data[field] !== "string") delete data[field];
    }
    if (Array.isArray(source.tools)) {
      data.availableTools = [...new Set(source.tools.slice(0, 10000).filter(isInventoryIdentifier))].sort();
    } else if (Array.isArray(source.availableTools)) {
      data.availableTools = [...new Set(source.availableTools.slice(0, 10000).filter(isInventoryIdentifier))].sort();
    }
  }
  if (event.type === "mcp.inventory") {
    const inventory = normalizeMCPInventory(source);
    if (!inventory) throw new Error(`${ERR_VALIDATION}: Invalid MCP inventory snapshot`);
    Object.assign(data, inventory);
  }
  if (event.type === "harness.decision") {
    const decision = normalizeHarnessDecisionData(source);
    if (!decision) throw new Error(`${ERR_VALIDATION}: Harness decision evidence must contain bounded outcomes and latency metadata`);
    Object.assign(data, decision);
  }
  if (event.type === "harness.retry" || event.type === "harness.attempt") {
    const retry = event.type === "harness.retry" ? normalizeHarnessRetryRecord(source) : normalizeHarnessAttemptEvent(source);
    if (!retry) throw new Error(`${ERR_VALIDATION}: Harness retry evidence must contain valid bounded attempt metadata`);
    Object.assign(data, retry);
  }
  if (event.type === "engine.retry") {
    if (!Number.isSafeInteger(source.attempt) || source.attempt < 1) throw new Error(`${ERR_VALIDATION}: Engine retry evidence must contain a positive safe integer attempt`);
    data.attempt = source.attempt;
    for (const field of ["maxRetries", "backoffMs"]) {
      if (Number.isSafeInteger(source[field]) && source[field] >= 0) data[field] = source[field];
    }
  }
  if (event.type === "model.inventory") {
    const inventory = normalizeModelInventoryData(source);
    if (inventory === undefined) throw new Error(`${ERR_VALIDATION}: Model inventory snapshot must contain valid endpoint model collections`);
    Object.assign(data, inventory);
  }
  if (event.type === "firewall.model_routing") {
    if (Object.hasOwn(data, "rankedChoices")) {
      const rankedChoices = normalizeRankedChoices(data.rankedChoices);
      if (rankedChoices === undefined) delete data.rankedChoices;
      else data.rankedChoices = rankedChoices;
    }
    // AWF lists unobserved request-telemetry dimensions here, not unavailable models.
    if (Object.hasOwn(data, "unavailable") && !(Array.isArray(data.unavailable) && data.unavailable.every(value => typeof value === "string"))) delete data.unavailable;
    for (const key of ["eligibleChoices", "catalogueOverlap", "selectedEndpoint", "requestedEndpoint", "upstreamEndpoint", "status", "phase"]) {
      if (data[key] !== null && typeof data[key] === "object") delete data[key];
    }
    if (Object.hasOwn(data, "modelListAttempts") && !(Number.isSafeInteger(data.modelListAttempts) && data.modelListAttempts > 0)) delete data.modelListAttempts;
    for (const key of ["errorCode", "errorType", "modelListResult"]) {
      if (Object.hasOwn(data, key) && !isErrorIdentifier(data[key])) delete data[key];
    }
    if (Object.hasOwn(data, "errorSource") && !ERROR_SOURCES.has(data.errorSource)) delete data.errorSource;
    if (Object.hasOwn(data, "role") && !isValidSubAgentRole(data.role)) delete data.role;
    if (Object.hasOwn(data, "effort") && data.effort !== null && !MODEL_ROUTING_EFFORTS.has(data.effort)) delete data.effort;
    sanitizeModelRoutingFallbackFields(data, data.stage === "subagent_selection" ? SUBAGENT_SELECTION_SOURCES : SELECTION_SOURCES);
  }
  if (event.type === "firewall.model_routing" || event.type === "firewall.token_usage") {
    // Prefer whichever alias carries an object so a malformed sibling (e.g. model_fallback: null) cannot hide fallback evidence.
    const rawFallback = source.modelFallback && typeof source.modelFallback === "object" && !Array.isArray(source.modelFallback) ? source.modelFallback : source.model_fallback;
    const fallback = normalizeRequestModelFallback(rawFallback);
    if (fallback !== undefined) data.modelFallback = fallback;
  }
  if (isAdaptiveRoutingReceiptType(event.type)) sanitizeAdaptiveRoutingFields(data);
  if (event.type === "firewall.agent_runtime_outcome") {
    const outcome = normalizeAgentRuntimeOutcome(source);
    if (!outcome) throw new Error(`${ERR_VALIDATION}: Invalid firewall agent runtime outcome record`);
    Object.assign(data, outcome);
  }
  if (event.type === "firewall.upstream_error") {
    for (const key of ["errorCode", "errorType", "errorParam"]) {
      if (Object.hasOwn(data, key) && !isErrorIdentifier(data[key])) delete data[key];
    }
    for (const key of ["requestId", "provider", "model"]) {
      if (Object.hasOwn(data, key) && typeof data[key] !== "string") delete data[key];
    }
    if (Object.hasOwn(data, "httpStatus") && !(Number.isInteger(data.httpStatus) && data.httpStatus >= 100 && data.httpStatus <= 599)) delete data.httpStatus;
  }
  if (event.type === "runtime.container") {
    if (source.component === "mcp-gateway" && typeof source.imageId === "string" && source.imageId.length === 71 && /^sha256:[0-9a-f]{64}$/.test(source.imageId)) {
      data.component = source.component;
      data.imageId = source.imageId;
      data.evidenceIntegrity = "unverified";
      data.repoDigests = Array.isArray(source.repoDigests) ? [...new Set(source.repoDigests.filter(value => typeof value === "string" && value.trim() === value && /^[a-z0-9][a-z0-9.:/_-]*@sha256:[0-9a-f]{64}$/.test(value)))].sort() : [];
      for (const field of ["runId", "runAttempt"]) {
        if (typeof source[field] === "string" && /^[1-9]\d*$/.test(source[field]) && source[field].trim() === source[field]) data[field] = source[field];
      }
    }
  }
  if (event.type === "workflow.info") {
    if (data.systemPromptMode !== "eager" && data.systemPromptMode !== "lazy") delete data.systemPromptMode;
    if (source.cache_memory === true || source.cacheMemory === true) data.cacheMemory = true;
    const peers = source.sub_agent_models ?? source.subagentModels;
    if (Array.isArray(peers)) {
      data.subagentModels = peers.slice(0, 1000).flatMap(peer => {
        if (!peer || !isInventoryIdentifier(peer.name)) return [];
        return [{ name: peer.name, ...(isInventoryIdentifier(peer.model) ? { model: peer.model } : {}) }];
      });
    }
    if (Object.hasOwn(data, "engineHarness") && !normalizeEngineHarness(data.engineHarness)) delete data.engineHarness;
    if (typeof data.splitSignature !== "string" || !/^sha256:[0-9a-f]{64}$/.test(data.splitSignature)) delete data.splitSignature;
    if (!data.splitSignature || !isInventoryIdentifier(data.splitCalleeVersion)) delete data.splitCalleeVersion;
    if (!data.splitSignature || !Number.isSafeInteger(data.splitFormatVersion) || data.splitFormatVersion < 1 || data.splitFormatVersion > 999999999) delete data.splitFormatVersion;
    if (Object.hasOwn(data, "workflowSha") && !(typeof data.workflowSha === "string" && [40, 64].includes(data.workflowSha.length) && /^(?:[0-9a-f]{40}|[0-9a-f]{64})$/.test(data.workflowSha))) delete data.workflowSha;
    const environment = source.executionEnvironment ?? source.execution_environment;
    if (environment && typeof environment === "object" && !Array.isArray(environment)) {
      const projected = {};
      for (const field of ["os", "architecture", "imageOS", "imageVersion"]) {
        if (typeof environment[field] === "string" && environment[field]) projected[field] = environment[field];
      }
      if (Object.keys(projected).length) data.executionEnvironment = projected;
    }
    const githubEvent = sanitizeGithubEventInfo(source.githubEvent ?? source.github_event);
    if (githubEvent) data.githubEvent = githubEvent;
    const awContext = Object.hasOwn(source, "awContext") ? source.awContext : source.context;
    if (awContext && typeof awContext === "object" && !Array.isArray(awContext)) {
      data.awContext = structuredClone(redactWebhookPayloads(awContext));
    }
    const modelRouting = source.modelRouting ?? source.model_routing;
    if (modelRouting && typeof modelRouting === "object" && !Array.isArray(modelRouting)) {
      data.modelRouting = selectFields(modelRouting, MODEL_ROUTING_FIELDS);
      sanitizeModelRoutingFallbackFields(data.modelRouting);
    }
    const modelSelection = source.modelSelection ?? source.model_selection;
    if (modelSelection && typeof modelSelection === "object" && !Array.isArray(modelSelection)) {
      data.modelSelection = selectFields(modelSelection, MODEL_SELECTION_FIELDS);
      // When configured_model is explicitly empty (omitted-model default) and no requested_model
      // was recorded, do not fall back to copying the effective model as an authored pin.
      if (data.modelSelection.configuredModel === "" && source.requested_model === undefined && source.requestedModel === undefined) {
        delete data.requestedModel;
      }
    }
    const episode = Object.hasOwn(source, "episode") ? source.episode : awContext;
    if (episode && typeof episode === "object" && !Array.isArray(episode)) {
      const lineage = selectFields(episode, EPISODE_LINEAGE_FIELDS);
      if (Object.keys(lineage).length || Object.hasOwn(source, "episode")) data.episode = lineage;
    }
  }
  if (event.type === "skill.inventory" && Array.isArray(source.skills)) {
    data.skills = source.skills.map(skill =>
      selectFields(skill, {
        name: ["name"],
        source: ["source"],
        scope: ["scope"],
        digest: ["digest"],
        purpose: ["purpose"],
      })
    );
  }
  if (SCOPED_AGENT_TYPES.has(event.type) || (Object.hasOwn(COPILOT_WORKFLOW_EVENT_FIELDS, event.type) && event.type.startsWith("subagent."))) {
    const parentToolCallId = Object.hasOwn(source, "parentToolCallId") ? source.parentToolCallId : event.parentToolCallId;
    const hasParentToolUseId = ["parentToolUseId", "parent_tool_use_id"].some(key => Object.hasOwn(source, key) || Object.hasOwn(event, key));
    for (const [key, value] of Object.entries(sessionContext(event))) {
      if (key === "parentToolUseId" && parentToolCallId !== undefined && !hasParentToolUseId) continue;
      if (!Object.hasOwn(data, key)) data[key] = value;
    }
    if (parentToolCallId !== undefined && !Object.hasOwn(data, "parentToolCallId")) data.parentToolCallId = structuredClone(parentToolCallId);
  }
  if (event.type === "session.task_complete" && Object.hasOwn(source, "summary") && typeof source.summary !== "string") data.summary = structuredClone(source.summary);
  if (known && event.type.startsWith("dynamicWorkflows.")) {
    if (!Object.hasOwn(data, "status") && source.patch?.status !== undefined) data.status = structuredClone(source.patch.status);
    const usage = selectFields(source.usage, { totalTokens: ["totalTokens", "total_tokens"], toolUses: ["toolUses", "tool_uses"], durationMs: ["durationMs", "duration_ms"] });
    if (Object.keys(usage).length) data.usage = usage;
    if (Array.isArray(source.tasks)) data.tasks = source.tasks.map(task => selectFields(task, TASK_FIELDS));
    const progress = source.workflowProgress ?? source.workflow_progress;
    if (Array.isArray(progress)) {
      data.workflowProgress = progress.map(item =>
        selectFields(item, {
          type: ["type"],
          index: ["index"],
          phaseIndex: ["phaseIndex"],
          agentId: ["agentId"],
          model: ["model"],
          state: ["state"],
          attempt: ["attempt"],
          startedAt: ["startedAt"],
          queuedAt: ["queuedAt"],
          lastProgressAt: ["lastProgressAt"],
        })
      );
    }
  }
  if (event.type === "user.message" || event.type === "assistant.message" || event.type === "assistant.reasoning" || event.type === "assistant.refusal") {
    const metadata = selectFields(event, MESSAGE_FIELDS);
    delete metadata.content;
    for (const [key, value] of Object.entries(metadata)) if (!Object.hasOwn(data, key)) data[key] = value;
    const message = event.message;
    if (!Object.hasOwn(data, "messageId") && message && typeof message === "object" && !Array.isArray(message) && "id" in message && message.id !== undefined) data.messageId = structuredClone(message.id);
    if (event.copilotProjection === "assistant.message_delta") data.delta = true;
  }
  if (known && event.type.startsWith("mcp.") && event.type !== "mcp.event") {
    if (event.type !== "mcp.rpc.response" || data.integrityBelowMinimum !== true) delete data.integrityBelowMinimum;
    const rpc = source.payload;
    for (const [key, value] of Object.entries({ rpcId: rpc?.id, method: rpc?.method, toolName: rpc?.params?.name, error: rpc?.error })) {
      if (!Object.hasOwn(data, key) && value !== undefined) data[key] = structuredClone(value);
    }
    if (data.error && typeof data.error === "object") data.error = selectFields(data.error, { code: ["code"], message: ["message"] });
    const retryHint =
      data.httpStatus === 429 && typeof data.retryHint === "string"
        ? data.retryHint
        : event.type === "mcp.rpc.response"
          ? getRpcRateLimitHint({ payload: rpc })
          : event.type === "mcp.tool_call" && typeof source.error === "string"
            ? getMcpRateLimitHint(source.error)
            : null;
    if (retryHint !== null) {
      data.httpStatus = 429;
      data.retryHint = retryHint;
      if (typeof data.error === "string") data.error = `HTTP 429: ${retryHint}`;
      else if (data.error && typeof data.error === "object") data.error.message = `HTTP 429: ${retryHint}`;
    }
  }
  if (["session.result", "firewall.token_usage", "usage.report"].includes(event.type)) {
    const usage = selectFields(event.type === "session.result" ? source.usage : (source.usage ?? source), USAGE_FIELDS);
    if (Array.isArray(usage.overflowedTokens)) {
      const aliases = Object.entries(USAGE_FIELDS);
      usage.overflowedTokens = usage.overflowedTokens.map(name => aliases.find(([, names]) => names.includes(name))?.[0] ?? name);
    }
    if (Object.keys(usage).length || (source.usage && typeof source.usage === "object")) data.usage = usage;
    else if (source.usage === null) data.usage = null;
    if (event.type === "usage.report" && source.usage && typeof source.usage === "object") {
      const nested = selectFields(source.usage, EVENT_FIELDS["usage.report"]);
      for (const key of ["provider", "model", "aic", "totalAic", "premiumRequests"]) {
        if (data[key] === undefined && nested[key] !== undefined) data[key] = nested[key];
      }
    }
    if (event.type === "usage.report" && phase !== undefined && AIC_RESOLVABLE_PHASES.has(phase)) resolveUsageAic(source, data, usage);
    if (Object.hasOwn(data, "steering")) {
      // Keep only the AWF steering notice type and threshold; drop unrecognized notices.
      const steering = data.steering && typeof data.steering === "object" && !Array.isArray(data.steering) ? selectFields(data.steering, STEERING_FIELDS) : {};
      if (STEERING_TYPES.has(steering.type) && STEERING_THRESHOLDS.has(steering.threshold)) data.steering = steering;
      else delete data.steering;
    }
    if (Object.hasOwn(data, "steeringDelivery")) {
      // Keep every AWF notice delivery with its conversation; drop malformed records.
      const delivery = normalizeSteeringDelivery(data.steeringDelivery);
      if (delivery) data.steeringDelivery = delivery;
      else delete data.steeringDelivery;
    }
  }
  if (event.type === "tool.execution_complete" && (source.is_error === true || source.result?.isError === true || source.result?.is_error === true)) data.isError = true;
  if (event.type === "experiment.assignment") {
    for (const key of Object.keys(data)) delete data[key];
    const assignments = source.assignments;
    // Only non-array objects identify the normalized wrapper; otherwise preserve the raw assignment map.
    data.assignments = structuredClone(assignments && typeof assignments === "object" && !Array.isArray(assignments) ? assignments : source);
  }
  if (event.type === "grader.manifest" && Array.isArray(source.graders)) {
    data.graders = source.graders.map(grader => {
      const entry = selectFields(grader, GRADER_FIELDS);
      const { reference, section, relationship } = grader?.research ?? {};
      if ([reference, section, relationship].every(value => typeof value === "string" && value.trim() !== "")) entry.research = { reference, section, relationship };
      return entry;
    });
  }
  if (event.type === "grader.result") {
    if (source.version !== undefined) data.version = structuredClone(source.version);
    if (source.run !== undefined) data.run = source.run === null ? null : selectFields(source.run, { id: ["id"], attempt: ["attempt"], graderCount: ["graderCount"], passed: ["passed"], failed: ["failed"], errors: ["errors"] });
    const projectResult = result => ({
      ...selectFields(result, GRADER_FIELDS),
      ...(result?.evidence?.mode === "observed" ? { evidence: selectFields(result.evidence, exactFields(["mode", "interpretation", "sampleSize"])) } : {}),
      ...(result?.implementation !== undefined ? { implementation: result.implementation === null ? null : selectFields(result.implementation, { id: ["id"], version: ["version"], digest: ["digest"] }) } : {}),
      ...(Array.isArray(result?.metrics) ? { metrics: result.metrics.map(metric => selectFields(metric, { id: ["id"], value: ["value"] })) } : {}),
    });
    Object.assign(data, projectResult(source));
    if (Array.isArray(source.results)) data.results = source.results.map(projectResult);
  }
  if (event.type.startsWith("safe_output.")) {
    for (const key of Object.keys(data)) delete data[key];
    const request = event.type === "safe_output.request" && source.type === "create_pull_request_artifact";
    const executionResult = event.type === "safe_output.result" || event.type === "safe_output.execution";
    Object.assign(data, projectSafeOutputData(request ? { type: source.type, output_id: source.output_id } : source, event.type === "safe_output.result", executionResult));
    if ((event.type === "safe_output.result" || event.type === "safe_output.execution") && source.type === "create_pull_request_artifact") {
      const artifact = projectPullRequestArtifact(source.artifact);
      if (artifact) data.artifact = artifact;
    }
  }
  if (event.type === "safe_output.error") {
    const errors = source.errors ?? source.failures;
    if (Array.isArray(errors)) data.errors = errors.filter(error => error && typeof error === "object" && !Array.isArray(error)).map(error => projectSafeOutputData(error));
  }
  const metadata = selectFields(event, { id: ["id"], parentId: ["parentId"], timestamp: ["timestamp", "ts", "time", "created_at"], agentId: ["agentId"], ephemeral: ["ephemeral"] });
  const nativeTimestamp = sessionMessageTimestamp(event);
  if (!Object.hasOwn(metadata, "timestamp") && nativeTimestamp !== undefined) metadata.timestamp = nativeTimestamp;
  return {
    type: event.type,
    ...metadata,
    data,
  };
}

module.exports = { normalizeUnifiedSessionEvent, normalizeModelInventoryData, normalizeMCPInventory, evalResultRunId, azureBrokerEvent, hasUnifiedSessionPayload, isAdaptiveRoutingReceiptType };
