import "./protocol.tsp";

/**
 * Runtime contract of the work queue Actions runtime: the bounds, patterns,
 * closed string sets and records that cross a process, file, environment
 * variable, step output, MCP or operation boundary. Data only;
 * actions/setup/js/work_queue_*.cjs implement it and pkg/workqueue reads the
 * tables it needs.
 *
 * Patterns hold regular-expression source in the common subset of RE2 and
 * ECMAScript; a leading `(?i)` marks a case-insensitive pattern (JavaScript
 * reads it as the `i` flag).
 */
namespace GH.AW.WorkQueue;

// ---------------------------------------------------------------------------
// Bounds

/** Runtime bounds of the work queue Actions runtime. */
model RuntimeLimits {
  /** Bytes of one staged intent file. */
  intentBytes: 4194304;

  /** Nonblank lines of one staged intent file. */
  intents: 256;

  /** Bytes of the ledger an activation snapshot carries. */
  parseBytes: 83886080;

  /** Bytes of one activation snapshot file. */
  snapshotParseBytes: 168820736;

  /** Largest work_queue_read page. */
  mcpRead: 128;

  /** Default work_queue_read page. */
  mcpReadDefault: 32;

  /** Largest work_queue_read offset. */
  mcpReadOffset: 1000000;

  /** Presentation sort operators of one work_queue_read. */
  mcpSortTerms: 4;

  /** Bytes of the activation snapshot a Claim authorization reads. */
  claimSnapshotFileBytes: 169869312;

  /** Bytes of the effects file the finish step folds into Completions. */
  effectsFileBytes: 1048576;

  /** Bytes of the failure-notes file. */
  failureNotesFileBytes: 65536;

  /** Bytes of one REST adapter input. */
  adapterInputBytes: 1048576;

  /** Bytes of one prepared Claim adapter artifact. */
  preparedAdapterBytes: 1048576;

  /** Messages of one prepared Claim adapter artifact. */
  preparedAdapterMessages: 128;

  /** Claim adapter slots of one assignment: slot indexes 0..15. */
  claimAdapterSlots: 16;

  /**
   * Bytes of one snapshot assignment: protocol assignmentBytes plus 16 KiB of
   * predecessor effects.
   */
  assignmentBytes: 65536;

  /** Bytes of the original Claim assignment file, a newline included. */
  memoryAssignmentFileBytes: 65537;

  /** Bytes of one code-coverage report. */
  coverageReportBytes: 10485760;

  /** UTF-16 length of one SARIF finding message. */
  sarifMessageLength: 2048;

  /** Doubled backoff schedules. */
  backoffCrons: 16;

  /** Minutes a backoff schedule search spans. */
  backoffMinutes: 527040;

  /** Largest backoff size and step. */
  backoff: 4096;

  /** Milliseconds one git process may run. */
  gitCommandTimeoutMs: 120000;

  /** Bytes of one git process output. */
  gitOutputBytes: 84934656;

  /** Bytes of one git object. */
  gitObjectBytes: 83886080;

  /** Entries of the ledger commit tree. */
  gitTreeEntries: 16384;

  /** Bytes of one `git cat-file` object header. */
  gitObjectHeaderBytes: 128;

  /** Largest compiled continuation depth. */
  continuationDepth: 16;

  /** Bytes of the work_queue_continuations receipts. */
  continuationReceipts: 65536;

  /** Claims of one dispatcher tick. */
  tickClaims: 128;

  /** Largest dispatcher parallelism. */
  dispatcherParallel: 4096;

  /** Largest dispatcher retry count. */
  dispatcherRetry: 16;

  /** Bytes of a dispatcher frequency expression. */
  dispatcherFrequency: 128;

  /** Largest dispatch budget of one run. */
  dispatchBudget: 4096;

  /** Claim refs one checkpoint prunes. */
  claimPrunesPerCheckpoint: 32;

  /** Attempts of a pool without max_attempts. */
  defaultMaxAttempts: 3;

  /** Protocol version of the compiled policy environment. */
  policyEnvVersion: 6;

  /** Bytes of the policy Issue label. */
  policyIssueLabelBytes: 64;

  /** Bytes of the policy Issue title prefix. */
  policyIssueTitlePrefixBytes: 128;

  /** Largest policy orphaned_after_days. */
  policyOrphanedAfterDays: 3650;

  /** Bytes of a policy effect scope, worker ID, worker workflow path or pool name. */
  policyIdentityBytes: 256;

  /** Workers one policy approves. */
  policyWorkers: 256;

  /** Pools of one policy. */
  policyPools: 64;

  /** Largest pool concurrency. */
  policyPoolConcurrency: 4096;

  /** Largest pool max_attempts. */
  policyPoolMaxAttempts: 16;

  /** Rows of one summary table. */
  summaryRows: 32;

  /** Bytes of one step summary. */
  summaryBytes: 32768;

  /** Update summaries of one step. */
  updateSummaries: 8;

  /** Recent comments an Issue read returns. */
  issueRecentComments: 30;

  /** Pages of labelled Issues one projection reads. */
  issueLabelledPages: 3;

  /** Page size of Issue reads. */
  issuePageSize: 100;

  /** Issues one projection writes. */
  issueProjected: 50;

  /** Layout version of an Issue card. */
  issueCardLayout: 2;

  /** Layout version of an Issue board. */
  issueBoardLayout: 2;

  /** Rows of one Issue board. */
  renderBoardRows: 30;

  /** Largest declarative memory max_bytes. */
  memoryMaxBytes: 262144;

  /** Bytes of the memory file path. */
  memoryPathBytes: 256;

  /** Nested levels of memory data. */
  memoryDataDepth: 32;

  /** Members of one memory array. */
  memoryArrayMembers: 16384;

  /** Bytes of one memory history file. */
  memoryHistoryFileBytes: 1048576;

  /** Bytes of one memory history. */
  memoryHistoryBytes: 16777216;

  /** Claim snapshots of one memory history. */
  memorySnapshots: 128;

  /** Entries of one memory history tree. */
  memoryTreeEntries: 4096;

  /** Nested schemas of a declarative memory schema. */
  memorySchemaDepth: 16;

  /** Canonical bytes of a declarative memory schema. */
  memorySchemaBytes: 16384;

  /** Bytes of a git_tree branch prefix or base branch. */
  gitTreeBranchBytes: 128;

  /** Bytes of one git_tree file path. */
  gitTreePathBytes: 1024;

  /** Entries of one git_tree base or result tree. */
  gitTreeListEntries: 4096;

  /** Files of one prepared git_tree change. */
  gitTreeFiles: 128;

  /** Total content bytes of one prepared git_tree change. */
  gitTreeFileBytes: 1048576;

  /** UTF-16 length of a git_tree pull request title. */
  gitTreeTitleLength: 256;

  /** Bytes of a git_tree pull request body. */
  gitTreeBodyBytes: 65536;
}

// ---------------------------------------------------------------------------
// Patterns

/** Regular-expression sources of the runtime. */
model RuntimePatterns {
  /** A mapped message or effect field name. */
  adapterField: "^[A-Za-z_][A-Za-z_0-9]*$";

  /** A fixed repository-relative REST route. */
  restRoute: "^/repos/\\{owner\\}/\\{repo\\}/[A-Za-z0-9_{}./-]+$";

  /** One {selector} of a REST route. */
  routeTemplateField: "\\{([A-Za-z_][A-Za-z_0-9]*)\\}";

  /** A GraphQL operation, type or field name. */
  graphQLName: "^[A-Za-z][A-Za-z_0-9]*$";

  /** A dotted path of at most eight GraphQL field names. */
  graphQLPath: "^[A-Za-z][A-Za-z_0-9]*(?:\\.[A-Za-z][A-Za-z_0-9]*){0,7}$";

  /** An immutable SHA-1 or SHA-256 git revision. */
  gitRevision: "^(?:[a-f0-9]{40}|[a-f0-9]{64})$";

  /** A git_tree branch namespace. */
  gitBranch: "^[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*$";

  /** An owner/name repository. */
  canonicalRepository: "^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$";

  /** A worker workflow ID. */
  workerID: "^[A-Za-z0-9][A-Za-z0-9._-]*$";

  /** Characters a relative path cannot contain. */
  forbiddenPath: "[\\\\\\x00-\\x1f\\x7f]";

  /** The fixed target repository of a Claim adapter. */
  adapterRepository: "^[A-Za-z0-9_-]+/[A-Za-z0-9._-]+$";

  /** A code-coverage receipt label. */
  coverageReceipt: "^[A-Za-z0-9_-]{1,256}$";

  /** A trusted branch or tag ref of a SARIF upload. */
  trustedRef: "^refs/(?:heads|tags)/[A-Za-z0-9._/-]+$";

  /** A doubled backoff schedule `minute hour day month *`. */
  backoffCron: "^(\\*|\\d+)(\\/\\d+)?( (\\*|\\d+)(\\/\\d+)?){3} \\*$";

  /** One field of a backoff schedule. */
  backoffCronField: "^(\\*|\\d+)(?:/(\\d+))?$";

  /** Characters a queue branch name cannot contain. */
  branchForbiddenChars: "[\\t\\n\\f\\r ~^:?*\\[\\\\]";

  /** The protocol version suffix of a ledger line. */
  ledgerProtocol: ",\"version\":([0-9]+)}\\r?$";

  /** A `git cat-file --batch` object header. */
  gitObjectHeader: "^([a-f0-9]+) ([a-z]+) (0|[1-9][0-9]*)$";

  /** GH_AW_CONTINUATION_MAX_DEPTH. */
  continuationDepth: "^(?:[1-9]|1[0-6])$";

  /** GH_AW_WORK_QUEUE_MAX_DISPATCHES. */
  dispatchBudget: "^(?:0|[1-9][0-9]*)$";

  /** An integer rate-limit header. */
  controlHeaderInteger: "^(?:0|[1-9][0-9]{0,15})$";

  /** A dependency host. */
  dependencyHost: "^[a-z0-9.-]+$";

  /** A dependency repository. */
  dependencyRepo: "^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$";

  /** An external dependency failure code. */
  dependencyExternalCode: "^external_[a-z_]+$";

  /** A native account ID. */
  dependencyAccount: "^[1-9][0-9]{0,19}$";

  /** The repository of a dependency read credential. */
  dependencyCredentialRepo: "^[A-Za-z0-9_.-]+/[A-Za-z0-9._-]+$";

  /** The variable of a dependency read credential. */
  dependencyCredentialEnvVar: "^GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_(?:0|[1-9][0-9]*)$";

  /** A dispatcher schedule expression. */
  dispatcherFrequency: "^[A-Za-z0-9:+*/, -]{1,128}$";

  /** An OpenTelemetry trace ID. */
  dispatcherTraceID: "^[0-9a-f]{32}$";

  /** The method prefix of a REST route. */
  routeMethodPrefix: "^[A-Z]+\\s+";

  /** An absolute HTTP URL. */
  absoluteHTTP: "(?i)^https?://";

  /** A URL scheme. */
  scheme: "(?i)^[a-z][a-z0-9+.-]*:";

  /** The repository of a concrete REST route. */
  routeRepository: "^/repos/([^/{}]+)/([^/{}]+)(?:/|$)";

  /** The repository of a templated REST route. */
  templateRepository: "^/repos/\\{owner\\}/\\{repo\\}(?:/|$)";

  /** An Issue, pull or discussion number of a route. */
  concreteNumber: "/(?:issues|pulls|discussions)/([1-9][0-9]*)(?:/|$)";

  /** A comment of a route. */
  commentRoute: "/(issues|pulls)/comments/([1-9][0-9]*)(?:/|$)";

  /** An Actions run of a route. */
  actionsRun: "/actions/runs/([1-9][0-9]*)(?:/|$)";

  /** A contents route. */
  contents: "/contents/";

  /** The path of a contents route. */
  concretePath: "/contents/(.+)$";

  /** A git refs route. */
  gitRefs: "/git/refs(?:/|$)";

  /** The ref of a git refs route. */
  concreteRef: "/git/refs/(.+)$";

  /** A pull request creation route. */
  pullCreation: "/pulls/?$";

  /** A SARIF upload route. */
  sarifUpload: "/code-scanning/sarifs/?$";

  /** A code-coverage upload route. */
  coverageUpload: "/code-coverage/report/?$";

  /** A code-coverage route with an optional query. */
  coverageRoute: "/code-coverage/report(?:$|\\?)";

  /** A comment client path name. */
  commentName: "(?i)comment";

  /** A comments route. */
  commentsRoute: "/comments(?:/|$)";

  /** A check runs route. */
  checkRunsRoute: "/repos/[^/]+/[^/]+/check-runs(?:/|$)";

  /** A releases route. */
  releasesRoute: "/repos/[^/]+/[^/]+/releases(?:/|$)";

  /** A deployments route. */
  deploymentsRoute: "/repos/[^/]+/[^/]+/deployments(?:/|$)";

  /** An Issues route. */
  issuesRoute: "/repos/[^/]+/[^/]+/issues(?:/|$)";

  /** A pulls route. */
  pullsRoute: "/repos/[^/]+/[^/]+/pulls(?:/|$)";

  /** A git tree creation route. */
  gitTrees: "/git/trees/?$";

  /** A git object creation route. */
  gitObjects: "/git/(?:blobs|trees|commits)/?$";

  /** A release asset upload route. */
  releaseAsset: "/releases/[1-9][0-9]*/assets/?$";

  /** A semantic (SARIF or coverage) upload route. */
  semanticUpload: "/(?:code-scanning/sarifs|code-coverage/report)/?$";

  /** A branch or tag ref without its refs/ prefix. */
  headsTags: "^(?:heads|tags)/";

  /** A GraphQL string token. */
  graphStringToken: "^\"(?:[^\"\\\\\\r\\n]|\\\\.)*\"";

  /** A GraphQL name token. */
  graphNameToken: "^[_A-Za-z][_0-9A-Za-z]*";

  /** A GraphQL number token. */
  graphNumberToken: "^-?(?:0|[1-9][0-9]*)(?:\\.[0-9]+)?(?:[eE][+-]?[0-9]+)?";

  /** A GraphQL argument holding node IDs. */
  graphNodeIDKey: "(?:^id$|Id$|Ids$|_id$|_ids$)";

  /** A GraphQL client mutation ID argument. */
  clientMutationKey: "(?i)^(?:clientMutationId|client_mutation_id)$";

  /** A positive canonical decimal resource number. */
  nativeDecimal: "^[1-9][0-9]{0,255}$";

  /** A URL git remote. */
  gitRemoteURL: "^(?:https?|ssh)://";

  /** An scp-like git remote. */
  scpRemote: "^(?:[^@/:]+@)?([^/:]+):(.+)$";

  /** A git remote alias. */
  gitRemoteAlias: "^[A-Za-z0-9_.-]{1,256}$";

  /** The Work marker of an Issue card. */
  issueMarker: "<!-- gh-aw-work-queue-issue:([^\\s>]+) -->";

  /** The pool marker of an Issue board. */
  boardMarker: "<!-- gh-aw-work-queue-board:([^\\s>]+) -->";

  /** The render digest marker of an Issue body. */
  renderMarker: "<!-- gh-aw-work-queue-render:([0-9a-f]{16}) -->";

  /** Backticks and line breaks an inline Issue text drops. */
  issueInlineBreaks: "[`\\r\\n]+";

  /** A code span or Issue reference of a board cell. */
  boardCellToken: "`[^`]*`|#[1-9][0-9]*";

  /** A memory history file. */
  memoryHistoryFile: "\\.(json|jsonl)$";

  /** Characters a summary state drops. */
  summaryState: "[^a-z_]";

  /** A queue branch shown in a summary. */
  summaryBranch: "^[A-Za-z0-9._/-]+$";

  /** A GitHub host shown in a summary. */
  summaryHost: "^(?:[a-z0-9.-]+|\\[[0-9a-f:.]+\\])$";

  /** An OpenTelemetry trace ID. */
  telemetryTraceID: "^[a-f0-9]{32}$";
}

// ---------------------------------------------------------------------------
// Closed string sets

/** Effect types a Claim adapter may declare. */
union AdapterEffect {
  "create_issue",
  "update_issue",
  "close_issue",
  "add_comment",
  "add_labels",
  "remove_labels",
  "replace_label",
  "github_rest",
  "git_tree",
  "github_graphql",
}

/** Native write permissions of REST and GraphQL adapters. */
union AdapterWritePermission {
  "checks",
  "contents",
  "issues",
  "pull-requests",
  "deployments",
  "discussions",
}

/** Mutation methods of a github_rest adapter. */
union RESTAdapterMethod {
  "POST",
  "PUT",
  "PATCH",
}

/** Names a github_rest adapter cannot declare. */
union RESTReservedField {
  "owner",
  "repo",
  "method",
  "url",
  "baseUrl",
  "headers",
  "request",
  "token",
  "auth",
  "data",
  "mediaType",
  "__proto__",
  "constructor",
  "prototype",
  "claim_handle",
  "claim_id",
  "work_id",
  "dispatch_id",
  "receipt_id",
}

/** Names a github_graphql adapter cannot declare. */
union GraphQLReservedField {
  "owner",
  "repo",
  "repositoryId",
  "repositoryNameWithOwner",
  "query",
  "variables",
  "method",
  "url",
  "baseUrl",
  "headers",
  "request",
  "token",
  "auth",
  "data",
  "mediaType",
  "constructor",
  "prototype",
  "claim_handle",
  "claim_id",
  "work_id",
  "dispatch_id",
  "receipt_id",
}

/** Repository bindings of a github_graphql adapter. */
union GraphQLRepositoryInput {
  "none",
  "repositoryId",
  "repositoryNameWithOwner",
}

/** Explicit resource number fields of a built-in effect. */
union ResourceNumberField {
  "item_number",
  "issue_number",
  "pull_request_number",
}

/** Modes of a Claim adapter. */
union AdapterMode {
  "prepared",
  "script",
}

/** Claim-scoped native effect handlers. */
union AdapterKind {
  "github_rest",
  "github_graphql",
  "git_tree",
  "upload_asset",
  "sarif",
  "code_coverage",
}

/** Write operations of a git_tree adapter. */
union GitTreeWriteOperation {
  "rest.git.createBlob",
  "rest.git.createTree",
  "rest.git.createCommit",
  "rest.git.createRef",
}

/** Severities of a SARIF finding. */
union SarifSeverity {
  "error",
  "warning",
  "info",
  "note",
}

/** Runtime roles an activation snapshot may carry. */
union RuntimeRole {
  "observer",
  "dispatcher",
  "worker",
}

/** Staged control intent kinds. */
union IntentKind {
  "submit",
  "dispatch_next",
  "idle",
}

/** Outcomes a worker may stage for its Claim. */
union FinishOutcome {
  "completed",
  "failed",
}

/** Staged files the agent job collects. */
union CollectedIntentFile {
  "work-queue.intents.jsonl",
  "work-queue.finish.jsonl",
}

/** Outcomes of one collected intent file. */
union CollectionStatus {
  "collected",
  "rejected",
}

/** Launch states of a committed Dispatch. */
union LaunchState {
  "started",
  "launch_failed",
}

/** Receipt reasons of a failed launch. */
union LaunchFailureReason {
  "unverified",
  "http_4xx",
  "http_5xx",
  "transport",
}

/** Statuses of a control receipt and result. */
union ControlStatus {
  "committed",
  "blocked",
}

/** Statuses of a manager continuation receipt. */
union ContinuationReceiptStatus {
  "ready",
  "depth_limit",
}

/** Claim-scoped output types that carry a failure note, by text field. */
union FailureNoteType {
  "noop",
  "report_incomplete",
  "report_missing_tool",
  "report_missing_data",
}

/** Message fields only trusted runtime context may set. */
union ClaimAuthorityField {
  "work_queue_claim",
  "work_queue_assignment",
  "assignment",
  "run_id",
  "run_attempt",
  "authorized",
}

/** Proof states that suppress a Claim's outputs instead of failing them. */
union SuppressedClaimState {
  "cancelled",
  "completed",
  "failed",
}

/** Queue-control outputs a protected observer cannot emit. */
union ObserverControlType {
  "work_queue_submit",
  "work_queue_dispatch_next",
  "work_queue_claim_finish",
}

/** Effect fields a built-in adapter may fix. */
union ExpectedEffectField {
  "title",
  "body",
  "state",
  "state_reason",
  "milestone",
  "labels",
  "assignees",
}

/** Fields of an independently resolved effect resource. */
union EffectResourceField {
  "repository",
  "kind",
  "host",
  "repository_id",
  "resource_id",
  "number",
  "comment_id",
  "run_id",
  "ref",
  "path",
}

/** Decimal fields of an effect resource. */
union EffectDecimalField {
  "repository_id",
  "resource_id",
  "number",
  "comment_id",
  "run_id",
}

/** Effect kinds recorded as receipts. */
union EffectReceiptKind {
  "comment",
  "release",
  "check_run",
  "deployment",
  "repository",
  "unknown",
  "graphql",
  "git_blob",
  "git_tree",
  "git_commit",
  "git_ref",
  "queue_commit",
  "sarif",
  "code_coverage",
}

/** Effect kinds that carry a native identity. */
union EffectIdentityKind {
  "issue",
  "pull_request",
  "release",
  "check_run",
  "deployment",
  "comment",
}

/** Staged Git objects: effects that are not visible. */
union InternalEffectKind {
  "git_blob",
  "git_tree",
  "git_commit",
}

/** Kinds of a GraphQL document definition. */
union GraphQLDocumentKind {
  "query",
  "mutation",
  "subscription",
  "fragment",
}

/** git stderr markers of an authentication failure. */
union GitAuthFailureMarker {
  "authentication failed",
  "permission denied",
  "repository not found",
  "could not read username",
  "returned error: 401",
  "returned error: 403",
  "returned error: 404",
  "access denied",
  "write access to repository not granted",
}

/** Credential variables of the queue client, in fallback order. */
union QueueTokenVariable {
  "GH_AW_WORK_QUEUE_TOKEN",
  "GH_TOKEN",
  "GITHUB_TOKEN",
}

/** Repository roles whose approval satisfies an Issue gate. */
union DependencyApproverRole {
  "write",
  "maintain",
  "admin",
}

/** Repository roles whose Issue comments steer Work. */
union IssueSteeringRole {
  "admin",
  "maintain",
  "write",
}

/** Ledger operation kinds a summary counts, in order. */
union SummaryOperationKind {
  "Work",
  "Observation",
  "Claim",
  "Dispatch",
  "Bound",
  "Completion",
  "ClaimCancellation",
  "WorkCancellation",
  "Release",
  "TrackerLink",
  "TrackerUpdate",
  "WorkSteer",
}

/** Span outcomes. */
union TelemetryOutcome {
  "started",
  "launch_failed",
  "bound",
  "released",
  "settled",
  "blocked",
}

/** Span dispatch reasons. */
union TelemetryReason {
  "no_work",
  "no_eligible_work",
  "capacity_blocked",
  "claim_budget_reached",
  "prefix_complete",
}

/** Span request kinds. */
union TelemetryRequest {
  "submit",
  "dispatch_next",
  "launch",
  "bind",
  "finish",
  "release",
  "cancel_work",
  "checkpoint",
  "tracker_link",
  "migrate",
}

/** Span transition counters. */
union TelemetryTransition {
  "Work",
  "Claim",
  "Dispatch",
  "Bound",
  "Completion",
  "ClaimCancellation",
  "WorkCancellation",
  "Release",
}

/** Queue error codes a span reports. */
union TelemetryQueueError {
  "ledger_invalid",
  "checkpoint_invalid",
  "resource_limit",
  "ledger_limit",
  "repository_unavailable",
  "branch_invalid",
  "unsupported_protocol",
  "cas_exhausted",
}

/** Runtime steps of the compiled workflows. */
union StepName {
  "backoff",
  "collect-intents",
  "controls",
  "dispatch",
  "finish",
  "issue-event",
  "maintain",
  "prepare-claim-adapter",
  "schedule",
  "snapshot",
  "summary",
  "terminate",
}

/** Tools of the work-queue MCP server. */
union ToolName {
  "work_queue_read",
  "work_queue_submit",
  "work_queue_dispatch_next",
  "work_queue_idle",
  "work_queue_claim_finish",
}

/** Presentation sort keys of work_queue_read. */
union ReadSortKey {
  "id",
  "position",
  "priority",
}

/** Presentation sort directions of work_queue_read. */
union ReadSortDirection {
  "asc",
  "desc",
}

/** Types of the declarative memory schema subset. */
union MemorySchemaType {
  "object",
  "array",
  "string",
  "number",
  "integer",
  "boolean",
  "null",
}

/** Optional keywords of the declarative memory schema subset. */
union MemorySchemaKeyword {
  "description",
  "properties",
  "required",
  "additionalProperties",
  "items",
  "enum",
  "minimum",
  "maximum",
  "minLength",
  "maxLength",
  "minItems",
  "maxItems",
}

// ---------------------------------------------------------------------------
// Activation snapshot and staged intents

/** SnapshotEnvelope is the activation snapshot file. */
model SnapshotEnvelope {
  version: 6;
  sha: Revision | null;
  transactionLog: string;
  origin: Actor;
  role: RuntimeRole;

  /** The normalized assignment of a worker snapshot, null otherwise. */
  worker: Assignment | null;

  visible_work_ids?: Identity[];
}

/** ControlIntent is one staged line of work-queue.intents.jsonl. */
model ControlIntent {
  version: 6;
  intent_id: Identity;
  kind: IntentKind;

  /** A SubmitInput without claim_handle, a DispatchNextInput, or {} for idle. */
  parameters: Record<unknown>;

  claim_handle?: Identity;
}

/** StagedNode is one submitted Work node; the trusted publisher fills the rest. */
model StagedNode {
  payload: Record<unknown>;
  graph_id?: Identity;
  node_key?: Identity;
  work_id?: Identity;
  pool?: Identity;
  priority?: Priority;
  worker_profile?: Identity;
  depends_on?: unknown[];
  subject?: unknown;
  tracker?: unknown;
  replacement_of?: unknown;
  blocked_by?: Identity[];
}

/** PlanFile is a trusted plan `work-queue plan stage` stages. */
model PlanFile {
  version: 1;

  @minItems(1)
  @maxItems(256)
  nodes: StagedNode[];
}

/** FinishIntent is one staged line of work-queue.finish.jsonl. */
model FinishIntent {
  version: 6;
  claim_handle: Identity;
  outcome: FinishOutcome;
}

/** IntentError is one rejected staged intent line. */
model IntentError {
  line: int32;
  intent_id?: string;
  reason: string;
}

/** IntentCollection is the outcome of one collected intent file. */
model IntentCollection {
  filename: string;
  bytes?: int32;
  status: CollectionStatus;
}

/** AssignmentInput is the dispatched worker input work_queue_assignment. */
model AssignmentInput {
  version: 6;
  dispatch_id: Identity;
}

// ---------------------------------------------------------------------------
// Compiled configuration (environment variables)

/** PolicyEnv is GH_AW_WORK_QUEUE_POLICY. */
model PolicyEnv {
  version: 6;
  pending_limit: int32;

  /** false when Issue projection is disabled. */
  issues: PolicyIssues | false;

  effect_scope: string;
  workers: string[];
  pools: Record<PolicyPool>;
  prune_claim_branches?: boolean;
}

/** PolicyPool is one pool of the policy environment. */
model PolicyPool {
  concurrency: int32;
  max_attempts: int32;
  mode?: string;
  deadline?: unknown;
}

/** PolicyIssues configures the best-effort Issue projection. */
model PolicyIssues {
  label: string;
  title_prefix: string;
  orphaned_after_days?: int32;
}

/** DispatcherConfig is GH_AW_WORK_QUEUE_DISPATCHER of a pool dispatcher. */
model DispatcherConfig {
  pool: string;
  parallel: int32;
  retry: int32;
  frequency: string;
}

/** BackoffConfig is GH_AW_WORK_QUEUE_BACKOFF of a scheduled producer. */
model BackoffConfig {
  size: int32;
  step?: int32;
  schedules: string[];
}

/**
 * ControlConfig is the members of GH_AW_WORK_QUEUE_CONTROL_CONFIG (the
 * dispatch_workflow handler configuration) the runtime reads; other members are
 * ignored.
 */
model ControlConfig {
  `github-token`?: string;
  max?: int32;
  staged?: boolean | "true" | "false";
  workflows?: unknown;
  workflow_files?: unknown;
  work_queue_workflows?: unknown;
  aw_context_workflows?: unknown;
  `target-ref`?: string;
  ...Record<unknown>;
}

/** ContinuationConfig is the compiled route of a routed worker. */
model ContinuationConfig {
  route: ContinuationRoute;
  maxDepth: int32;
}

/** ContinuationReceipt is the manager's accepted-request receipt. */
model ContinuationReceipt {
  claim_handle: string;
  claim_id: string;
  message_sha256: string;
  status: ContinuationReceiptStatus;

  /** The approval Issue of an issue-routed ready receipt. */
  issue?: Resource;
}

/** ContinuationEvidence is a parsed `<run_id>:<run_attempt>:<sha256>` binding. */
model ContinuationEvidence {
  run_id: string;
  run_attempt: int64;
  sha256: string;
}

/** CollectedContinuationRequest is one collected request_continuation item. */
model CollectedContinuationRequest {
  type?: string;
  message: string;
  claim_handle?: string;
  output_id?: unknown;
  output_ids?: unknown;
  timestamp?: unknown;
}

/** RoutedRequest is the one collected request_continuation of a scope. */
model RoutedRequest {
  message: string;
  message_sha256: string;
  index: int32;
  claim_handle?: string;
}

// ---------------------------------------------------------------------------
// Control results (step outputs)

/** LaunchReceipt is the launch outcome of one committed Dispatch. */
model LaunchReceipt {
  dispatch_id: Identity;
  state: LaunchState;
  reason?: LaunchFailureReason;
}

/** DispatchOutcome is the dispatch count and launches of a dispatch_next receipt. */
model DispatchOutcome {
  dispatches: int32;
  launches: LaunchReceipt[];
}

/** ControlReceipt is the outcome of one staged control intent. */
model ControlReceipt {
  intent_id?: unknown;
  request_id?: Identity;
  commit_id?: Identity;
  status: ControlStatus;
  reason?: string;
  dispatches?: int32;
  launches?: LaunchReceipt[];
}

/** ControlResult is the work_queue_requests step output. */
model ControlResult {
  version: 6;
  success: boolean;
  status: ControlStatus;
  receipts: ControlReceipt[];
  remaining_dispatches: int32;
  summary: string;
}

/** GarbageCounts are the Work one garbage collection cancelled per reason. */
model GarbageCounts {
  deadline_exceeded: int32;
  dependency_failed: int32;
}

/** AddedTasks is the outcome of a producer submission. */
model AddedTasks {
  work_ids: Identity[];
  request_id: Identity;
  commit_id?: Identity;
}

/** BackoffDecision is whether a scheduled run produces. */
model BackoffDecision {
  produce: boolean;
  pending: int32;
  level: int32;
}

/** DependencyScope is a dependency read credential's scope. */
model DependencyScope {
  host: string;
  repository: string;
}

/** DependencyFields are the observed fields of an external dependency. */
model DependencyFields {
  state: ObservationState;
  state_reason?: string;
  merged?: boolean;
  merge_commit?: string;
  approved_by?: string;
}

// ---------------------------------------------------------------------------
// Claims

/** ClaimIdentity is the immutable identity of one Claim of an assignment. */
model ClaimIdentity {
  dispatch_id: Identity;
  claim_id: Identity;
  work_id: Identity;
  claim_handle: Identity;
}

/** ClaimSnapshotSummary is what message normalization needs of a snapshot. */
model ClaimSnapshotSummary {
  sha: string | null;
  empty_log: boolean;
  worker_null: boolean;
  visible_work_ids?: string[];
}

/** ClaimWork is the Work fields a Claim context reports. */
model ClaimWork {
  node_key: Identity;
  graph_id: Identity;
  pool: Identity;
}

/** ClaimContext is the trusted Claim context of a process. */
model ClaimContext {
  role: string;
  assignment: Assignment | null;
  snapshot: ClaimSnapshotSummary;
  identity?: ClaimIdentity;

  /** SHA-256 of the identity's canonical JSON. */
  `namespace`?: string;

  work?: ClaimWork;
}

/** ClaimProof is the trusted per-Claim authorization of one output or effect. */
model ClaimProof {
  claim_handle: Identity;
  claim_id: Identity;
  work_id: Identity;
  run_id: string;
  run_attempt: int32;
  effect_scope?: string;
  authorized: boolean;
  suppressed?: boolean;
  state: string;
}

/** FailureNote is one line of the failure-notes file. */
model FailureNote {
  claim_handle: Identity;
  message: string;
}

/** EffectResource is the resource of one effects-file line. */
model EffectResource {
  repository: unknown;
  number?: unknown;
  id?: string;
  claim_ref?: string;
  claim_ref_prefix?: string;
  commit?: string;
  status?: string;
}

/** EffectRecord is one line of the effects file: a succeeded visible effect. */
model EffectRecord {
  claim_handle: Identity;

  /** The safe-output type, else the effect kind. */
  kind: string;

  resource: EffectResource;
}

/** EffectGateRecord is the effect record an effect gate opens. */
model EffectGateRecord {
  repository: unknown;
  number: unknown;
  kind: string;
  expected?: Record<unknown>;
  operation?: string;
  branch_name?: unknown;
  expected_head_oid?: unknown;
}

/** GitEffectScope is the git push an effect.resources request scopes. */
model GitEffectScope {
  repository: string;
  branch: string;
  paths: string[];
}

/** GraphIdentity is the GraphQL mutation an effect.append request identifies. */
model GraphIdentity {
  query: string;
  variables: unknown;
  response: unknown;
}

// ---------------------------------------------------------------------------
// Claim adapters

/** ClaimAdapter is a compiled Claim adapter configuration. */
model ClaimAdapter {
  mode: AdapterMode;
  `effect-type`: AdapterEffect;
  `target-repo`: string;
  `verifier-id`?: unknown;
  `field-map`?: Record<string>;
  expected?: Record<unknown>;
  request?: RESTAdapterRequest;
  verifier?: unknown;
  `git-tree`?: GitTreeMemoryConfig | GitTreeCodeConfig;
  graphql?: GraphQLAdapterConfig;
}

/** RESTAdapterRequest is the request of a github_rest adapter. */
model RESTAdapterRequest {
  method: RESTAdapterMethod;
  route: string;
  permission: AdapterWritePermission;
}

/** GraphQLAdapterConfig is the configuration of a github_graphql adapter. */
model GraphQLAdapterConfig {
  mutation: string;
  `input-type`: string;
  `response-field`: string;
  `resource-type`: string;
  `repository-field`: string;
  `repository-input`: GraphQLRepositoryInput;
  permission: AdapterWritePermission;
  fields?: unknown;
  `number-field`?: string;
  `resource-kind`?: string;
}

/** GitTreeMemoryConfig is a parentless memory git_tree adapter. */
model GitTreeMemoryConfig {
  `orphan-memory-path`: string;
  `branch-prefix`: string;
}

/** GitTreeCodeConfig is a trusted code git_tree adapter. */
model GitTreeCodeConfig {
  `base-revision`: string;
  `branch-prefix`: string;
  `pull-request`?: boolean;
  `base-branch`?: string;
}

/** PreparedCodeFile is one file of a prepared git_tree change. */
model PreparedCodeFile {
  path: string;
  content?: string;
  encoding?: "utf-8" | "base64";
  mode?: "100644" | "100755";
  delete?: unknown;
}

/** PreparedAdapter is a prepared Claim adapter artifact. */
model PreparedAdapter {
  version: 3;
  claim_handle: Identity;
  type: string;
  messages: PreparedAdapterMessage[];
}

/** PreparedAdapterMessage is one prepared message of an adapter artifact. */
model PreparedAdapterMessage {
  input: unknown;
  payload: Record<unknown>;
}

/** CreateIssueEffect is the effect fields of a create_issue adapter. */
model CreateIssueEffect {
  title?: string;
  body?: string;
  labels?: string[];
  assignees?: string[];
  milestone?: unknown;
}

/** UpdateIssueEffect is the effect fields of an update_issue adapter. */
model UpdateIssueEffect {
  title?: string;
  body?: string;
  labels?: string[];
  assignees?: string[];
  milestone?: unknown;
  state?: string;
  status?: string;
  state_reason?: string;
}

/** CloseIssueEffect is the effect fields of a close_issue adapter. */
model CloseIssueEffect {
  state_reason?: string;
}

/** AddCommentEffect is the effect fields of an add_comment adapter. */
model AddCommentEffect {
  body?: string;
}

/** AddLabelsEffect is the effect fields of an add_labels adapter. */
model AddLabelsEffect {
  labels?: string[];
}

/** RemoveLabelsEffect is the effect fields of a remove_labels adapter. */
model RemoveLabelsEffect {
  labels?: string[];
}

/** ReplaceLabelEffect is the effect fields of a replace_label adapter. */
model ReplaceLabelEffect {
  label_to_add?: string;
  label_to_remove?: string;
}

// ---------------------------------------------------------------------------
// Memory

/** MemoryConfig is a declarative memory configuration. */
model MemoryConfig {
  max_bytes: int32;
  path: string;
  schema: Record<unknown>;
}

/** MemoryFile is one file of a prepared memory snapshot. */
model MemoryFile {
  path: string;
  content: string;
}

/** MemorySnapshot is a prepared memory snapshot. */
model MemorySnapshot {
  files: MemoryFile[];
}

/** MemoryRestore locates a memory history: a legacy branch and Claim snapshot refs. */
model MemoryRestore {
  repository: string;
  repositoryId: string;
  legacyRef: string;
  legacyBase: string;
  snapshotPrefix: string;
  file: string;
}

// ---------------------------------------------------------------------------
// MCP tools

/** ReadSort is one presentation sort operator of work_queue_read. */
model ReadSort {
  key: ReadSortKey;
  direction: ReadSortDirection;
}

/** ReadInput is the input of work_queue_read. */
model ReadInput {
  work?: Identity;
  pool?: Identity;
  limit?: int32;
  offset?: int32;
  sort?: ReadSort[];
}

/** SubmitInput is the input of work_queue_submit. */
model SubmitInput {
  nodes: StagedNode[];
  claim_handle?: Identity;
}

/** DispatchNextInput is the input of work_queue_dispatch_next and the dispatch_next intent parameters. */
model DispatchNextInput {
  pool: Identity;
  max_claims: int32;
  max_dispatches: int32;
}

/** IdleInput is the input of work_queue_idle. */
model IdleInput {}

/** ClaimFinishInput is the input of work_queue_claim_finish. */
model ClaimFinishInput {
  claim_handle?: Identity;
  outcome?: FinishOutcome;
}

/** StagedIntentResult is the answer of a control-intent tool. */
model StagedIntentResult {
  intent_id: Identity;
  status: "staged";
  claim_handle?: Identity;
}

/** ClaimFinishResult is the answer of work_queue_claim_finish. */
model ClaimFinishResult {
  claim_handle: Identity;
  outcome: FinishOutcome;
  status: "staged";
}

// ---------------------------------------------------------------------------
// Issue projection

/** IssueProjection counts one Issue projection's writes. */
model IssueProjection {
  created: int32;
  commented: int32;
  closed: int32;
  updated: int32;
  warnings: string[];
}

/** IssueRun is a worker run of an Issue card. */
model IssueRun {
  run_id: string;
  run_attempt?: int32;
}

/** IssueEndedAttempt is one ended attempt of an Issue card. */
model IssueEndedAttempt {
  number: int32;
  reason: string;
  message?: string;
  run?: IssueRun;
}

/** IssueBlocker is why an Issue card's Work waits. */
model IssueBlocker {
  reason: string;
  work_id?: string;
  issue?: string;
  resource?: Resource;
  condition?: string;
}

/** IssueCardBlocker is one blocking Work of an Issue card. */
model IssueCardBlocker {
  work_id: string;
  issue?: string;
  state?: string;
}

/** IssueCardView is the projection input of one Issue card besides its Work. */
model IssueCardView {
  repository: string;
  branch: string;
  board?: int32;
  poolLabel?: string;
  position?: int32;
  maxAttempts: int32;
  blocker?: IssueBlocker;
  blockedBy?: IssueCardBlocker[];
  parentIssue?: string;
  run?: IssueRun;
  creator?: Actor;
  attempts?: IssueEndedAttempt[];
}

/** IssueFooterContext is the run context of an Issue footer. */
model IssueFooterContext {
  workflow: string;
  serverUrl: string;
  runId: string;
  runAttempt: string;
  owner: string;
  repo: string;
}

// ---------------------------------------------------------------------------
// Runtime operations

/** ExecutionRequest is the members every per-Claim operation carries. */
model ExecutionRequest {
  assignment: unknown;
  staged?: boolean;
  output_type?: string;
}

/** ClaimContextRequest is a claim.context request; payload overrides the run's event payload. */
model ClaimContextRequest {
  payload?: unknown;
}

/** ClaimContextResult is a claim.context answer: {scope: null} without a Claim scope, else a ClaimContext. */
model ClaimContextResult {
  scope?: null;
  role?: string;
  assignment?: Assignment | null;
  snapshot?: ClaimSnapshotSummary;
  identity?: ClaimIdentity;
  `namespace`?: string;
  work?: ClaimWork;
}

/** ClaimNormalizeRequest is a claim.normalize request. */
model ClaimNormalizeRequest {
  assignment?: unknown;
  snapshot?: ClaimSnapshotSummary;
  role?: string;
  current_handle?: string;
  messages?: unknown[];
}

/** ClaimNormalizeItem is one normalized or rejected message. */
model ClaimNormalizeItem {
  ok: boolean;

  /** The scoped message when ok, else the rejection text. */
  message: unknown;

  code?: string;
}

/** ClaimNormalizeResult is a claim.normalize answer. */
model ClaimNormalizeResult {
  items: ClaimNormalizeItem[];
}

/** ClaimAuthorizeRequest is a claim.authorize request. */
model ClaimAuthorizeRequest {
  ...ExecutionRequest;
  message?: unknown;
  resource?: unknown;
  effect?: boolean;
  require_completion?: boolean;
}

/** ClaimAuthorizeResult is a claim.authorize answer: the Claim proof. */
model ClaimAuthorizeResult {
  ...ClaimProof;
}

/** ClaimArtifactRequest is a claim.artifact request. */
model ClaimArtifactRequest {
  assignment: unknown;
  base?: string;
  filename?: string;
  check_dir?: string;
  check_file?: string;
}

/** ClaimArtifactResult is a claim.artifact answer. */
model ClaimArtifactResult {
  `namespace`: string;
  path: string | null;
}

/** AssertBudgetRequest is a continuation.assert-budget request. */
model AssertBudgetRequest {
  payload?: unknown;
  continuation?: unknown;
}

/** AssertBudgetResult is a continuation.assert-budget answer; the operation answers null. */
model AssertBudgetResult {}

/** DispatchIntentRequest is a control.dispatch-intent request. */
model DispatchIntentRequest {
  message: Record<unknown>;
  config?: ControlConfig;
  remaining_dispatches: int64;
  staged?: boolean;
}

/** DispatchIntentResult is a control.dispatch-intent answer: the control receipt. */
model DispatchIntentResult {
  ...ControlReceipt;
}

/** EffectAppendRequest is an effect.append request. */
model EffectAppendRequest {
  effects?: unknown[];
  file?: string;
  graph_identity?: GraphIdentity;
}

/** EffectAppendResult is an effect.append answer. */
model EffectAppendResult {
  /** The GraphQL node ID of graph_identity. */
  id?: unknown;

  lines: int32;
}

/** EffectExecuteRequest is an effect.execute request. */
model EffectExecuteRequest {
  ...ExecutionRequest;
  kind: AdapterKind;
  ordinal?: int64;
  adapter?: unknown;
  config?: Record<unknown>;
  message: Record<unknown>;
}

/** EffectExecuteResult is an effect.execute answer. */
model EffectExecuteResult {
  result: Record<unknown>;
  effects: Record<unknown>[];
}

/** EffectGateRequest is an effect.gate request. */
model EffectGateRequest {
  ...ExecutionRequest;
  protocol?: "rest" | "graphql";
  names?: string[];
  method?: string;
  url?: string;
  route?: string;
  params?: unknown;
  body?: unknown;
  query?: string;
  variables?: unknown;
  compiled_resources?: unknown;
  target_repository?: string;
}

/** EffectGateResult is an effect.gate answer. */
model EffectGateResult {
  kind: "read" | "write";
  record?: EffectGateRecord;
  targets?: Record<unknown>[];
}

/** EffectResourcesRequest is an effect.resources request. */
model EffectResourcesRequest {
  ...ExecutionRequest;
  resources?: unknown[];
  operations?: string[];
  git?: GitEffectScope;
}

/** EffectResourcesResult is an effect.resources answer. */
model EffectResourcesResult {
  targets: Record<unknown>[] | null;
}

/** FailureNoteRequest is a finish.failure-note request. */
model FailureNoteRequest {
  claim_handle: string;
  messages: unknown[];
  file?: string;
}

/** FailureNoteResult is a finish.failure-note answer. */
model FailureNoteResult {
  staged: boolean;
}

/** GitAuthorizePushRequest is a git.authorize-push request. */
model GitAuthorizePushRequest {
  ...ExecutionRequest;
  remote?: string;
  branch?: string;
  cwd?: string;
}

/** GitAuthorizePushResult is a git.authorize-push answer. */
model GitAuthorizePushResult {
  repositories: string[];
}

/** AdapterProjectRequest is an adapter.project request. */
model AdapterProjectRequest {
  assignment: unknown;
  type?: string;
  message?: unknown;
  adapter?: unknown;
  file?: string;
}

/** AdapterProjectResult is an adapter.project answer. */
model AdapterProjectResult {
  projected: Record<unknown>;
}

/** MemoryPrepareRequest is a memory.prepare request; without assignment it reads GH_AW_CLAIM_ASSIGNMENT. */
model MemoryPrepareRequest {
  message?: unknown;
  config: MemoryConfig;
  assignment?: unknown;
}

/** MemoryPrepareResult is a memory.prepare answer: the snapshot files. */
model MemoryPrepareResult {
  ...MemorySnapshot;
}
