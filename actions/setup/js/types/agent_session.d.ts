export type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue };

/**
 * @minimum 0
 * @maximum 9007199254740991
 * @multipleOf 1
 */
export type SessionCount = number;

/** @minimum 0 */
export type SessionMetric = number;

/**
 * @minimum 0
 * @maximum 255
 * @multipleOf 1
 */
export type SessionExitCode = number;

/**
 * @minimum -9007199254740991
 * @maximum 9007199254740991
 * @multipleOf 1
 */
export type SessionErrorNumber = number;

/** @minLength 1 */
export type SessionDiagnosticName = string;

export type ContextActionKind = "task" | "polling" | "retry" | "history";

/** Each true field attests complete observation across every scope in the run. */
export type ContextCoverageData = {
  inference?: boolean;
  taskInference?: boolean;
  compaction?: boolean;
  history?: boolean;
  actions?: boolean;
};

export interface ContextInferenceUsage {
  inputTokens: SessionCount;
  outputTokens: SessionCount;
  cacheReadInputTokens?: SessionCount;
  cacheCreationInputTokens?: SessionCount;
  inputTokensIncludeCache?: boolean;
}

export type ContextInferenceData = {
  callId: SessionDiagnosticName;
  agentId: SessionDiagnosticName;
  conversationId: SessionDiagnosticName;
  segmentId?: SessionDiagnosticName;
  usage: ContextInferenceUsage;
  model?: string;
  provider?: string;
  contextWindowTokens?: SessionCount;
  purpose: "task" | "compaction" | "auxiliary";
  status: "completed" | "failed";
  durationMs?: SessionMetric;
};

/** Older engines may publish native observations without canonical fields. */
export interface SessionCompactionStartData {
  compactionId?: SessionDiagnosticName;
  agentId?: SessionDiagnosticName;
  conversationId?: SessionDiagnosticName;
  beforeSegmentId?: SessionDiagnosticName;
  strategy?: string;
  trigger?: string;
  preContextTokens?: SessionCount;
  [key: string]: unknown;
}

export interface SessionCompactionEndData extends SessionCompactionStartData {
  afterSegmentId?: SessionDiagnosticName;
  postContextTokens?: SessionCount;
  summaryTokens?: SessionCount;
  inferenceCallIds?: SessionDiagnosticName[];
  status?: "success" | "failed";
  durationMs?: SessionMetric;
}

export type HistoryRetrievalData = {
  retrievalId: SessionDiagnosticName;
  agentId: SessionDiagnosticName;
  conversationId: SessionDiagnosticName;
  toolCallId?: SessionDiagnosticName;
  mechanism: SessionDiagnosticName;
  status: "success" | "failed";
  matchCount?: SessionCount;
  returnedTokens?: SessionCount;
  attributions?: { callId: SessionDiagnosticName; tokens: SessionCount }[];
  truncated?: boolean;
  durationMs?: SessionMetric;
  sourceId?: SessionDiagnosticName;
  sourceSequence?: SessionCount;
  evidence?: { id: SessionDiagnosticName; sourceId: SessionDiagnosticName; sequence: SessionCount }[];
};

export interface EventMetadata {
  id?: string;
  parentId?: string | null;
  timestamp?: string | number;
  [key: string]: unknown;
}

export interface SessionInitData {
  sourceEngine?: string;
  agentVersion?: string;
  provider?: string;
  model?: string;
  reasoningEffort?: string;
  sessionId?: string | null;
  cwd?: string;
  tools?: JsonValue[];
  mcpServers?: JsonValue[];
  slashCommands?: JsonValue[];
  modelInfo?: JsonValue;
  [key: string]: unknown;
}

export interface MessageData {
  content?: JsonValue;
  [key: string]: unknown;
}

export interface AssistantRefusalData {
  reason: "refusal" | "content_filter";
  content?: JsonValue;
  policyCategory?: string | null;
  explanation?: string | null;
  /** True for an observed streaming fragment, not a finalized refusal. */
  partial?: boolean;
  [key: string]: unknown;
}

export interface ToolExecutionStartData {
  toolCallId?: string;
  stepIndex?: SessionCount;
  toolName?: string;
  input?: JsonValue;
  inputTruncated?: boolean;
  parameters?: JsonValue;
  command?: string;
  mcpServerName?: string;
  contextActionKind?: ContextActionKind;
  conversationId?: string;
  [key: string]: unknown;
}

export interface ToolExecutionCompleteData {
  toolCallId?: string;
  stepIndex?: SessionCount;
  toolName?: string;
  taskId?: string;
  taskType?: string;
  workflowName?: string;
  workflowRunId?: string;
  success?: boolean;
  output?: JsonValue;
  /** Native output truncation, not a collector completeness guarantee. */
  outputTruncated?: boolean;
  structuredContent?: JsonValue;
  result?: JsonValue;
  error?: JsonValue;
  fileEdits?: JsonValue;
  durationMs?: SessionMetric;
  exitCode?: number | null;
  status?: string;
  is_error?: boolean;
  isError?: boolean;
  mcpServerName?: string;
  contextActionKind?: ContextActionKind;
  conversationId?: string;
  [key: string]: unknown;
}

export interface SessionUsage {
  total_tokens?: SessionCount;
  input_tokens?: SessionCount;
  output_tokens?: SessionCount;
  reasoning_output_tokens?: SessionCount;
  cache_creation_input_tokens?: SessionCount;
  cache_read_input_tokens?: SessionCount;
  totalTokens?: SessionCount;
  inputTokens?: SessionCount;
  outputTokens?: SessionCount;
  reasoningOutputTokens?: SessionCount;
  cacheCreationInputTokens?: SessionCount;
  cacheReadInputTokens?: SessionCount;
  input_tokens_include_cache?: boolean;
  /** Unavailable aggregate fields whose contributions exceeded safe integer precision. */
  overflowed_tokens?: string[];
  [key: string]: unknown;
}

export interface SessionResultData {
  sourceEngine?: string;
  numTurns?: SessionCount;
  durationMs?: SessionMetric;
  totalCostUsd?: SessionMetric;
  status?: string;
  sourceType?: string;
  usage?: SessionUsage;
  errors?: JsonValue[];
  permissionDenials?: JsonValue[];
  /** Exact per-agent accounting snapshot supplied by the engine, not additive usage. */
  agentMetrics?: JsonValue;
  [key: string]: unknown;
}

export interface SessionInitEvent extends EventMetadata {
  type: "session.init";
  data: SessionInitData;
}

export interface UserMessageEvent extends EventMetadata {
  type: "user.message";
  data: MessageData;
}

export interface AssistantMessageEvent extends EventMetadata {
  type: "assistant.message";
  data: MessageData;
}

export interface AssistantRefusalEvent extends EventMetadata {
  type: "assistant.refusal";
  data: AssistantRefusalData;
}

export interface AssistantReasoningEvent extends EventMetadata {
  type: "assistant.reasoning";
  data: MessageData;
}

export interface ToolExecutionStartEvent extends EventMetadata {
  type: "tool.execution_start";
  data: ToolExecutionStartData;
}

export interface ToolExecutionCompleteEvent extends EventMetadata {
  type: "tool.execution_complete";
  data: ToolExecutionCompleteData;
}

export interface SessionResultEvent extends EventMetadata {
  type: "session.result";
  data: SessionResultData;
}

export interface AgentExecutionData {
  /** @uniqueItems true */
  categories: SessionDiagnosticName[];
  /** @uniqueItems true */
  errorCodes: (SessionDiagnosticName | SessionErrorNumber)[];
  /** @uniqueItems true */
  errorTypes: SessionDiagnosticName[];
  exitCode?: SessionExitCode;
  [key: string]: unknown;
}

export interface AgentExecutionEvent extends EventMetadata {
  type: "agent.execution";
  data: AgentExecutionData;
}

export interface SessionFileFormatData {
  /** @minimum 1 @multipleOf 1 */
  version: number;
  [key: string]: unknown;
}

export interface SessionFileFormatEvent extends EventMetadata {
  type: "session.format";
  data: SessionFileFormatData;
}

export interface DetectionResultData {
  jobResult?: string;
  conclusion?: string;
  reason?: string;
  promptInjection?: boolean;
  secretLeak?: boolean;
  maliciousPatch?: boolean;
  [key: string]: unknown;
}

export interface DetectionResultEvent extends EventMetadata {
  type: "detection.result";
  data: DetectionResultData;
}

export type CoreSessionEvent =
  | SessionInitEvent
  | UserMessageEvent
  | AssistantMessageEvent
  | AssistantRefusalEvent
  | AssistantReasoningEvent
  | ToolExecutionStartEvent
  | ToolExecutionCompleteEvent
  | SessionResultEvent
  | SessionFileFormatEvent
  | DetectionResultEvent
  | AgentExecutionEvent;

export interface SessionEventDataMap {
  "agent.execution": AgentExecutionData;
  "context.coverage": ContextCoverageData;
  "context.inference": ContextInferenceData;
  "history.retrieval": HistoryRetrievalData;
  "detection.result": DetectionResultData;
  "session.format": SessionFileFormatData;
  "session.init": SessionInitData;
  "user.message": MessageData;
  "assistant.message": MessageData;
  "assistant.refusal": AssistantRefusalData;
  "assistant.reasoning": MessageData;
  "tool.execution_start": ToolExecutionStartData;
  "tool.execution_complete": ToolExecutionCompleteData;
  "session.result": SessionResultData;
  "session.compaction_start": SessionCompactionStartData;
  "session.compaction_end": SessionCompactionEndData;
}

export type SessionEventData<T extends string> = T extends keyof SessionEventDataMap ? SessionEventDataMap[T] : Record<string, unknown>;
export type SessionEventFor<T extends string> = EventMetadata & { type: T; data: SessionEventData<T> };

export interface NativeSessionEvent extends EventMetadata {
  type: `${string}.${string}`;
  data: Record<string, unknown>;
}

export type SessionEvent = CoreSessionEvent | NativeSessionEvent;
export type AgentSession = SessionEvent[];

/** Collector metadata is separate from native engine event metadata. */
export interface SessionProvenance {
  component: string;
  phase: string;
  path: string;
  /** Position in the source's normalized event array, not necessarily a raw line. */
  index: SessionCount;
  /** Ordering key only; numeric native timestamp units are schema-dependent. */
  timestampMs?: number;
  /** Retry attempt correlation, assigned only when the source evidence is unambiguous. @pattern ^(harness:[1-9][0-9]{0,2}|startup:[1-9][0-9]{0,2}(:harness:[1-9][0-9]{0,2})?)$ */
  attemptId?: string;
  /** Optional startup scope for an unambiguous nested harness correlation. @pattern ^startup:[1-9][0-9]{0,2}$ */
  startupAttemptId?: string;
  /** Preserves a source event's preexisting provenance field. */
  native?: unknown;
}
