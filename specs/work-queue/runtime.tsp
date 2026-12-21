import "./protocol.tsp";

/**
 * Runtime contract of the work queue Actions runtime: the bounds, patterns,
 * closed string sets and records that cross a process, file, environment
 * variable, step output, MCP or operation boundary. Data only;
 * actions/setup/js/work_queue_*.cjs implement it and the Go code that stays in
 * pkg/workqueue reads the generated tables (runtime_schema_generated.go).
 *
 * Patterns hold regular-expression source in the common subset of RE2 and
 * ECMAScript; a leading `(?i)` marks a case-insensitive pattern (JavaScript
 * reads it as the `i` flag).
 */
namespace GH.AW.WorkQueue;

// ---------------------------------------------------------------------------
// Bounds

/** Runtime bounds of the work queue Actions runtime (pkg/workqueue constants). */
model RuntimeLimits {
  /** Bytes of one staged intent file (intents.go maxIntentBytes). */
  intentBytes: 4194304;

  /** Nonblank lines of one staged intent file (intents.go maxIntents). */
  intents: 256;

  /** Bytes of the ledger an activation snapshot carries (snapshot.go maxParseBytes). */
  parseBytes: 83886080;

  /** Bytes of one activation snapshot file (snapshot.go maxSnapshotParseBytes). */
  snapshotParseBytes: 168820736;

  /** Largest work_queue_read page (mcp.go maxMCPRead). */
  mcpRead: 128;

  /** Default work_queue_read page (mcp.go readWorkQueueState). */
  mcpReadDefault: 32;

  /** Largest work_queue_read offset (mcp.go readWorkQueueState). */
  mcpReadOffset: 1000000;

  /** Presentation sort operators of one work_queue_read (mcp.go validateReadSort). */
  mcpSortTerms: 4;

  /** Bytes of the activation snapshot a Claim authorization reads (claim_authorize.go maxClaimSnapshotFileBytes). */
  claimSnapshotFileBytes: 169869312;

  /** Bytes of the effects file the finish step folds into Completions (finish.go maxEffectsFileBytes). */
  effectsFileBytes: 1048576;

  /** Bytes of the failure-notes file (finish.go maxFailureNotesFileBytes). */
  failureNotesFileBytes: 65536;

  /** Bytes of one REST adapter input (adapter_rest.go maxAdapterInputBytes). */
  adapterInputBytes: 1048576;

  /** Bytes of one prepared Claim adapter artifact (adapters.go maxPreparedAdapterBytes). */
  preparedAdapterBytes: 1048576;

  /** Messages of one prepared Claim adapter artifact (adapters.go loadPreparedPayload). */
  preparedAdapterMessages: 128;

  /** Claim adapter slots of one assignment: slot indexes 0..15 (adapters.go prepareAdapterContext). */
  claimAdapterSlots: 16;

  /**
   * Bytes of one snapshot assignment: protocol assignmentBytes plus 16 KiB of
   * predecessor effects (claim_scope.go maxAssignmentBytes).
   */
  assignmentBytes: 65536;

  /** Bytes of the original Claim assignment file, a newline included (memory.go maxMemoryAssignmentFileBytes). */
  memoryAssignmentFileBytes: 65537;

  /** Bytes of one code-coverage report (adapter_coverage.go maxCoverageReportBytes). */
  coverageReportBytes: 10485760;

  /** UTF-16 length of one SARIF finding message (adapter_sarif.go). */
  sarifMessageLength: 2048;

  /** Doubled backoff schedules (backoff.go maxBackoffCrons). */
  backoffCrons: 16;

  /** Minutes a backoff schedule search spans (backoff.go maxBackoffMinutes). */
  backoffMinutes: 527040;

  /** Largest backoff size and step (settings_parse.go MaxBackoff). */
  backoff: 4096;

  /** Milliseconds one git process may run (branch_git.go gitCommandTimeout). */
  gitCommandTimeoutMs: 120000;

  /** Bytes of one git process output (branch_git.go gitOutputBytes). */
  gitOutputBytes: 84934656;

  /** Bytes of one git object (branch_git.go gitMaxObjectBytes). */
  gitObjectBytes: 83886080;

  /** Entries of the ledger commit tree (branch_git.go gitMaxTreeEntries). */
  gitTreeEntries: 16384;

  /** Bytes of one `git cat-file` object header (branch_git.go gitObjectHeaderMax). */
  gitObjectHeaderBytes: 128;

  /** Bytes of a routed request_continuation message (continuation.go maxRoutedMessageBytes). */
  routedMessageBytes: 16384;

  /** Largest compiled continuation depth (continuation.go maxContinuationDepth). */
  continuationDepth: 16;

  /** Bytes of the work_queue_continuations receipts (continuation.go maxContinuationReceipts). */
  continuationReceipts: 65536;

  /** Bytes of the bound agent output a continuation reads (continuation.go maxBoundAgentOutputBytes). */
  boundAgentOutputBytes: 67108864;

  /** Claims of one dispatcher tick (dispatcher.go maxTickClaims). */
  tickClaims: 128;

  /** Largest dispatcher parallelism (dispatcher.go parseDispatcherConfig). */
  dispatcherParallel: 4096;

  /** Largest dispatcher retry count (dispatcher.go parseDispatcherConfig). */
  dispatcherRetry: 16;

  /** Bytes of a dispatcher frequency expression (dispatcher.go dispatcherFrequency). */
  dispatcherFrequency: 128;

  /** Largest dispatch budget of one run (control.go configuredDispatchBudget). */
  dispatchBudget: 4096;

  /** Claim refs one checkpoint prunes (reconcile.go maxClaimPrunesPerCheckpoint). */
  claimPrunesPerCheckpoint: 32;

  /** Attempts of a pool without max_attempts (release.go defaultMaxAttempts). */
  defaultMaxAttempts: 3;

  /** Protocol version of the compiled policy environment (policy_env.go PolicyEnvVersion). */
  policyEnvVersion: 6;

  /** Rows of one summary table (summary_renderer.go maxSummaryRows). */
  summaryRows: 32;

  /** Bytes of one step summary (summary_renderer.go maxSummaryBytes). */
  summaryBytes: 32768;

  /** Update summaries of one step (summary_renderer.go maxUpdateSummaries). */
  updateSummaries: 8;

  /** Recent comments an Issue read returns (issue_api.go issueRecentComments). */
  issueRecentComments: 30;

  /** Pages of labelled Issues one projection reads (issue_api.go issueLabelledPages). */
  issueLabelledPages: 3;

  /** Page size of Issue reads (issue_api.go issuePageSize). */
  issuePageSize: 100;

  /** Issues one projection writes (issues.go issueMaxProjected). */
  issueProjected: 50;

  /** Layout version of an Issue card (issue_messages.go issueCardLayout). */
  issueCardLayout: 2;

  /** Layout version of an Issue board (issue_messages.go issueBoardLayout). */
  issueBoardLayout: 2;

  /** Rows of one Issue board (render.go renderBoardRows). */
  renderBoardRows: 30;

  /** Largest declarative memory max_bytes (memory.go prepareMemorySnapshot). */
  memoryMaxBytes: 262144;

  /** Bytes of the memory file path (memory.go prepareMemorySnapshot). */
  memoryPathBytes: 256;

  /** Nested levels of memory data (memory.go assertMemoryData). */
  memoryDataDepth: 32;

  /** Members of one memory array (memory.go assertMemoryData). */
  memoryArrayMembers: 16384;

  /** Bytes of one memory history file (memory.go memoryHistoryFileLimit). */
  memoryHistoryFileBytes: 1048576;

  /** Bytes of one memory history (memory.go memoryHistoryLimit). */
  memoryHistoryBytes: 16777216;

  /** Claim snapshots of one memory history (memory.go restoreMemory). */
  memorySnapshots: 128;

  /** Entries of one memory history tree (memory.go restoreMemory). */
  memoryTreeEntries: 4096;

  /** Nested schemas of a declarative memory schema (memory_schema.go validateMemorySchema). */
  memorySchemaDepth: 16;

  /** Canonical bytes of a declarative memory schema (memory_schema.go compileMemorySchema). */
  memorySchemaBytes: 16384;

  /** Bytes of a git_tree branch prefix or base branch (adapter_git_tree.go). */
  gitTreeBranchBytes: 128;

  /** Bytes of one git_tree file path (adapter_git_tree.go validGitPath). */
  gitTreePathBytes: 1024;

  /** Entries of one git_tree base or result tree (adapter_git_tree.go). */
  gitTreeListEntries: 4096;

  /** Files of one prepared git_tree change (adapter_git_tree.go). */
  gitTreeFiles: 128;

  /** Total content bytes of one prepared git_tree change (adapter_git_tree.go). */
  gitTreeFileBytes: 1048576;

  /** UTF-16 length of a git_tree pull request title (adapter_git_tree.go). */
  gitTreeTitleLength: 256;

  /** Bytes of a git_tree pull request body (adapter_git_tree.go). */
  gitTreeBodyBytes: 65536;
}

// ---------------------------------------------------------------------------
// Patterns

/** Regular-expression sources of the runtime (pkg/workqueue regexp variables). */
model RuntimePatterns {
  /** A mapped message or effect field name (adapter_tables.go AdapterFieldPattern). */
  adapterField: "^[A-Za-z_][A-Za-z_0-9]*$";

  /** A fixed repository-relative REST route (adapter_tables.go RESTRoutePattern). */
  restRoute: "^/repos/\\{owner\\}/\\{repo\\}/[A-Za-z0-9_{}./-]+$";

  /** One {selector} of a REST route (adapter_tables.go RouteTemplateField). */
  routeTemplateField: "\\{([A-Za-z_][A-Za-z_0-9]*)\\}";

  /** A GraphQL operation, type or field name (adapter_tables.go GraphQLNamePattern). */
  graphQLName: "^[A-Za-z][A-Za-z_0-9]*$";

  /** A dotted path of at most eight GraphQL field names (adapter_tables.go GraphQLPathPattern). */
  graphQLPath: "^[A-Za-z][A-Za-z_0-9]*(?:\\.[A-Za-z][A-Za-z_0-9]*){0,7}$";

  /** An immutable SHA-1 or SHA-256 git revision (adapter_tables.go GitRevisionPattern). */
  gitRevision: "^(?:[a-f0-9]{40}|[a-f0-9]{64})$";

  /** A git_tree branch namespace (adapter_tables.go GitBranchPattern). */
  gitBranch: "^[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*$";

  /** An owner/name repository (patterns.go canonicalRepositoryPattern). */
  canonicalRepository: "^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$";

  /** A worker workflow ID (patterns.go workerIDPattern). */
  workerID: "^[A-Za-z0-9][A-Za-z0-9._-]*$";

  /** Characters a relative path cannot contain (patterns.go forbiddenPathPattern). */
  forbiddenPath: "[\\\\\\x00-\\x1f\\x7f]";

  /** An ANSI escape sequence (patterns.go ansiPattern). */
  ansi: "\\x1b\\[[0-?]*[ -/]*[@-~]";

  /** One {key} of a message template (patterns.go templateKeyPattern). */
  templateKey: "\\{(\\w+)\\}";

  /** The fixed target repository of a Claim adapter (adapters.go adapterRepository). */
  adapterRepository: "^[A-Za-z0-9_-]+/[A-Za-z0-9._-]+$";

  /** A code-coverage receipt label (adapter_coverage.go coverageReceiptPattern). */
  coverageReceipt: "^[A-Za-z0-9_-]{1,256}$";

  /** A trusted branch or tag ref of a SARIF upload (adapter_sarif.go trustedRefPattern). */
  trustedRef: "^refs/(?:heads|tags)/[A-Za-z0-9._/-]+$";

  /** A doubled backoff schedule `minute hour day month *` (backoff.go backoffCron). */
  backoffCron: "^(\\*|\\d+)(\\/\\d+)?( (\\*|\\d+)(\\/\\d+)?){3} \\*$";

  /** One field of a backoff schedule (backoff.go backoffCronField). */
  backoffCronField: "^(\\*|\\d+)(?:/(\\d+))?$";

  /** Characters a queue branch name cannot contain (branch.go branchForbiddenChars). */
  branchForbiddenChars: "[\\s~^:?*\\[\\\\]";

  /** The protocol version suffix of a ledger line (branch.go protocolPattern). */
  ledgerProtocol: ",\"version\":([0-9]+)}\\r?$";

  /** A `git cat-file --batch` object header (branch_git.go gitObjectHeaderPattern). */
  gitObjectHeader: "^([a-f0-9]+) ([a-z]+) (0|[1-9][0-9]*)$";

  /** GH_AW_CONTINUATION_MAX_DEPTH (continuation.go continuationDepthPattern). */
  continuationDepth: "^(?:[1-9]|1[0-6])$";

  /** A `<run_id>:<run_attempt>:<sha256>` continuation binding (continuation.go continuationEvidencePattern). */
  continuationEvidence: "^([1-9][0-9]{0,19}):([1-9][0-9]{0,9}):([0-9a-f]{64})$";

  /** GH_AW_WORK_QUEUE_MAX_DISPATCHES (control.go dispatchBudgetPattern). */
  dispatchBudget: "^(?:0|[1-9][0-9]*)$";

  /** An x-github-request-id header (control_errors.go gitHubRequestIDPattern). */
  gitHubRequestID: "(?i)^[0-9a-f]{1,16}(?::[0-9a-f]{1,16}){4}$";

  /** An integer rate-limit header (control_errors.go controlHeaderIntegerPattern). */
  controlHeaderInteger: "^(?:0|[1-9][0-9]{0,15})$";

  /** A dependency host (dependency_resolver.go dependencyHostPattern). */
  dependencyHost: "^[a-z0-9.-]+$";

  /** A dependency repository (dependency_resolver.go dependencyRepoPattern). */
  dependencyRepo: "^[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+$";

  /** An external dependency failure code (dependency_resolver.go dependencyExternalCode). */
  dependencyExternalCode: "^external_[a-z_]+$";

  /** A native account ID (dependency_resolver.go dependencyAccountPattern). */
  dependencyAccount: "^[1-9][0-9]{0,19}$";

  /** The repository of a dependency read credential (dependency_resolver.go dependencyCredentialRepo). */
  dependencyCredentialRepo: "^[A-Za-z0-9_.-]+/[A-Za-z0-9._-]+$";

  /** The variable of a dependency read credential (dependency_resolver.go dependencyCredentialEnvVar). */
  dependencyCredentialEnvVar: "^GH_AW_WORK_QUEUE_DEPENDENCY_READ_TOKEN_(?:0|[1-9][0-9]*)$";

  /** A dispatcher schedule expression (dispatcher.go dispatcherFrequency). */
  dispatcherFrequency: "^[A-Za-z0-9:+*/, -]{1,128}$";

  /** An OpenTelemetry trace ID (dispatcher.go dispatcherTraceID). */
  dispatcherTraceID: "^[0-9a-f]{32}$";

  /** The method prefix of a REST route (effect_gate.go routeMethodPrefix). */
  routeMethodPrefix: "^[A-Z]+\\s+";

  /** An absolute HTTP URL (effect_gate.go absoluteHTTPPattern). */
  absoluteHTTP: "(?i)^https?://";

  /** A URL scheme (effect_gate.go schemePattern). */
  scheme: "(?i)^[a-z][a-z0-9+.-]*:";

  /** The repository of a concrete REST route (effect_gate.go routeRepositoryPattern). */
  routeRepository: "^/repos/([^/{}]+)/([^/{}]+)(?:/|$)";

  /** The repository of a templated REST route (effect_gate.go templateRepository). */
  templateRepository: "^/repos/\\{owner\\}/\\{repo\\}(?:/|$)";

  /** An Issue, pull or discussion number of a route (effect_gate.go concreteNumberPattern). */
  concreteNumber: "/(?:issues|pulls|discussions)/([1-9][0-9]*)(?:/|$)";

  /** A comment of a route (effect_gate.go commentRoutePattern). */
  commentRoute: "/(issues|pulls)/comments/([1-9][0-9]*)(?:/|$)";

  /** An Actions run of a route (effect_gate.go actionsRunPattern). */
  actionsRun: "/actions/runs/([1-9][0-9]*)(?:/|$)";

  /** A contents route (effect_gate.go contentsPattern). */
  contents: "/contents/";

  /** The path of a contents route (effect_gate.go concretePathPattern). */
  concretePath: "/contents/(.+)$";

  /** A git refs route (effect_gate.go gitRefsPattern). */
  gitRefs: "/git/refs(?:/|$)";

  /** The ref of a git refs route (effect_gate.go concreteRefPattern). */
  concreteRef: "/git/refs/(.+)$";

  /** A pull request creation route (effect_gate.go pullCreationPattern). */
  pullCreation: "/pulls/?$";

  /** A SARIF upload route (effect_gate.go sarifUploadPattern). */
  sarifUpload: "/code-scanning/sarifs/?$";

  /** A code-coverage upload route (effect_gate.go coverageUploadPattern). */
  coverageUpload: "/code-coverage/report/?$";

  /** A code-coverage route with an optional query (effect_gate.go coverageRoutePattern). */
  coverageRoute: "/code-coverage/report(?:$|\\?)";

  /** A comment client path name (effect_gate.go commentNamePattern). */
  commentName: "(?i)comment";

  /** A comments route (effect_gate.go commentsRoutePattern). */
  commentsRoute: "/comments(?:/|$)";

  /** A check runs route (effect_gate.go checkRunsRoutePattern). */
  checkRunsRoute: "/repos/[^/]+/[^/]+/check-runs(?:/|$)";

  /** A releases route (effect_gate.go releasesRoutePattern). */
  releasesRoute: "/repos/[^/]+/[^/]+/releases(?:/|$)";

  /** A deployments route (effect_gate.go deploymentsRoutePattern). */
  deploymentsRoute: "/repos/[^/]+/[^/]+/deployments(?:/|$)";

  /** An Issues route (effect_gate.go issuesRoutePattern). */
  issuesRoute: "/repos/[^/]+/[^/]+/issues(?:/|$)";

  /** A pulls route (effect_gate.go pullsRoutePattern). */
  pullsRoute: "/repos/[^/]+/[^/]+/pulls(?:/|$)";

  /** A git tree creation route (effect_gate.go gitTreesPattern). */
  gitTrees: "/git/trees/?$";

  /** A git object creation route (effect_gate.go gitObjectsPattern). */
  gitObjects: "/git/(?:blobs|trees|commits)/?$";

  /** A release asset upload route (effect_gate.go releaseAssetPattern). */
  releaseAsset: "/releases/[1-9][0-9]*/assets/?$";

  /** A semantic (SARIF or coverage) upload route (effect_gate.go semanticUploadPattern). */
  semanticUpload: "/(?:code-scanning/sarifs|code-coverage/report)/?$";

  /** A branch or tag ref without its refs/ prefix (effect_gate.go headsTagsPattern). */
  headsTags: "^(?:heads|tags)/";

  /** A GraphQL string token (effect_graphql.go graphStringToken). */
  graphStringToken: "^\"(?:[^\"\\\\\\r\\n]|\\\\.)*\"";

  /** A GraphQL name token (effect_graphql.go graphNameToken). */
  graphNameToken: "^[_A-Za-z][_0-9A-Za-z]*";

  /** A GraphQL number token (effect_graphql.go graphNumberToken). */
  graphNumberToken: "^-?(?:0|[1-9][0-9]*)(?:\\.[0-9]+)?(?:[eE][+-]?[0-9]+)?";

  /** A GraphQL argument holding node IDs (effect_graphql.go graphNodeIDKey). */
  graphNodeIDKey: "(?:^id$|Id$|Ids$|_id$|_ids$)";

  /** A GraphQL client mutation ID argument (effect_graphql.go clientMutationKey). */
  clientMutationKey: "(?i)^(?:clientMutationId|client_mutation_id)$";

  /** A positive canonical decimal resource number (effect_resource.go nativeDecimalPattern). */
  nativeDecimal: "^[1-9][0-9]{0,255}$";

  /** A URL git remote (effect_resource.go gitRemoteURLPattern). */
  gitRemoteURL: "^(?:https?|ssh)://";

  /** An scp-like git remote (effect_resource.go scpRemotePattern). */
  scpRemote: "^(?:[^@/:]+@)?([^/:]+):(.+)$";

  /** A git remote alias (effect_resource.go gitRemoteAliasPattern). */
  gitRemoteAlias: "^[A-Za-z0-9_.-]{1,256}$";

  /** The Work marker of an Issue card (issue_messages.go issueMarker). */
  issueMarker: "<!-- gh-aw-work-queue-issue:([^\\s>]+) -->";

  /** The pool marker of an Issue board (issue_messages.go boardMarker). */
  boardMarker: "<!-- gh-aw-work-queue-board:([^\\s>]+) -->";

  /** The render digest marker of an Issue body (issue_messages.go renderMarker). */
  renderMarker: "<!-- gh-aw-work-queue-render:([0-9a-f]{16}) -->";

  /** Backticks and line breaks an inline Issue text drops (issue_messages.go issueInlineBreaks). */
  issueInlineBreaks: "[`\\r\\n]+";

  /** A code span or Issue reference of a board cell (issue_messages.go boardCellToken). */
  boardCellToken: "`[^`]*`|#[1-9][0-9]*";

  /** A memory history file (memory.go memoryHistoryFile). */
  memoryHistoryFile: "\\.(json|jsonl)$";

  /** One part of a split policy environment (policy_read.go policyPartPattern). */
  policyPart: "^GH_AW_WORK_QUEUE_POLICY_[0-9]+$";

  /** Characters a summary state drops (summary.go summaryStatePattern). */
  summaryState: "[^a-z_]";

  /** A queue branch shown in a summary (summary_renderer.go summaryBranchPattern). */
  summaryBranch: "^[A-Za-z0-9._/-]+$";

  /** A GitHub host shown in a summary (summary_renderer.go summaryHostPattern). */
  summaryHost: "^(?:[a-z0-9.-]+|\\[[0-9a-f:.]+\\])$";

  /** An OpenTelemetry trace ID (telemetry.go telemetryTraceIDPattern). */
  telemetryTraceID: "^[a-f0-9]{32}$";
}

// ---------------------------------------------------------------------------
// Closed string sets

/** Effect types a Claim adapter may declare (adapter_tables.go AdapterEffects). */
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

/** Native write permissions of REST and GraphQL adapters (adapter_tables.go AdapterWritePermissions). */
union AdapterWritePermission {
  "checks",
  "contents",
  "issues",
  "pull-requests",
  "deployments",
  "discussions",
}

/** Mutation methods of a github_rest adapter (adapter_tables.go RESTAdapterMethods). */
union RESTAdapterMethod {
  "POST",
  "PUT",
  "PATCH",
}

/** Names a github_rest adapter cannot declare (adapter_tables.go RESTReservedFields). */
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

/** Names a github_graphql adapter cannot declare (adapter_tables.go GraphQLReservedFields). */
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

/** Repository bindings of a github_graphql adapter (adapter_tables.go GraphQLRepositoryInputs). */
union GraphQLRepositoryInput {
  "none",
  "repositoryId",
  "repositoryNameWithOwner",
}

/** Explicit resource number fields of a built-in effect (adapter_tables.go resourceNumberFields). */
union ResourceNumberField {
  "item_number",
  "issue_number",
  "pull_request_number",
}

/** Modes of a Claim adapter (adapters.go validateClaimAdapter). */
union AdapterMode {
  "prepared",
  "script",
}

/** Claim-scoped native effect handlers (cli_claims.go effectExecutors). */
union AdapterKind {
  "github_rest",
  "github_graphql",
  "git_tree",
  "upload_asset",
  "sarif",
  "code_coverage",
}

/** Write operations of a git_tree adapter (adapter_git_tree.go gitTreeWriteOps). */
union GitTreeWriteOperation {
  "rest.git.createBlob",
  "rest.git.createTree",
  "rest.git.createCommit",
  "rest.git.createRef",
}

/** Severities of a SARIF finding (adapter_sarif.go). */
union SarifSeverity {
  "error",
  "warning",
  "info",
  "note",
}

/** Runtime roles an activation snapshot may carry (snapshot.go snapshotRoles). */
union RuntimeRole {
  "observer",
  "dispatcher",
  "worker",
}

/** Staged control intent kinds (intents.go intentKinds). */
union IntentKind {
  "submit",
  "dispatch_next",
  "idle",
}

/** Outcomes a worker may stage for its Claim (intents.go finishOutcomes). */
union FinishOutcome {
  "completed",
  "failed",
}

/** Staged files the agent job collects (collect_intents.go collectedIntentFiles). */
union CollectedIntentFile {
  "work-queue.intents.jsonl",
  "work-queue.finish.jsonl",
}

/** Outcomes of one collected intent file (collect_intents.go intentCollection). */
union CollectionStatus {
  "collected",
  "rejected",
}

/** Launch states of a committed Dispatch (receipts.go launchReceipt). */
union LaunchState {
  "started",
  "launch_failed",
}

/** Receipt reasons of a failed launch (native.go launchFailureReason). */
union LaunchFailureReason {
  "unverified",
  "http_4xx",
  "http_5xx",
  "transport",
}

/** Statuses of a control receipt and result (receipts.go controlReceipt, controlResult). */
union ControlStatus {
  "committed",
  "blocked",
}

/** States of one pool dispatcher tick, in order (dispatcher.go dispatcherTickStates). */
union DispatcherTickState {
  "gc",
  "dispatch",
}

/** Statuses of a manager continuation receipt (continuation.go parseContinuationReceipt). */
union ContinuationReceiptStatus {
  "ready",
  "depth_limit",
}

/** Statuses of a committed continuation (finish.go continuationResult). */
union ContinuationResultStatus {
  "admitted",
  "depth_limit",
}

/** Claim-scoped output types that carry a failure note, by text field (finish.go failureNoteFields). */
union FailureNoteType {
  "noop",
  "report_incomplete",
  "report_missing_tool",
  "report_missing_data",
}

/** Message fields only trusted runtime context may set (claim_scope.go claimAuthorityFields). */
union ClaimAuthorityField {
  "work_queue_claim",
  "work_queue_assignment",
  "assignment",
  "run_id",
  "run_attempt",
  "authorized",
}

/** Proof states that suppress a Claim's outputs instead of failing them (claim_scope.go suppressedClaimStates). */
union SuppressedClaimState {
  "cancelled",
  "completed",
  "failed",
}

/** Queue-control outputs a protected observer cannot emit (claim_scope.go observerControlTypes). */
union ObserverControlType {
  "work_queue_submit",
  "work_queue_dispatch_next",
  "work_queue_claim_finish",
}

/** Effect fields a built-in adapter may fix (effect_gate.go expectedEffectFields). */
union ExpectedEffectField {
  "title",
  "body",
  "state",
  "state_reason",
  "milestone",
  "labels",
  "assignees",
}

/** Fields of an independently resolved effect resource (effect_resource.go effectResourceFields). */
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

/** Decimal fields of an effect resource (effect_resource.go effectDecimalFields). */
union EffectDecimalField {
  "repository_id",
  "resource_id",
  "number",
  "comment_id",
  "run_id",
}

/** Effect kinds recorded as receipts (effect_resource.go effectReceiptKinds). */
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

/** Effect kinds that carry a native identity (effect_resource.go effectIdentityKinds). */
union EffectIdentityKind {
  "issue",
  "pull_request",
  "release",
  "check_run",
  "deployment",
  "comment",
}

/** Staged Git objects: effects that are not visible (effects_file.go internalEffectKinds). */
union InternalEffectKind {
  "git_blob",
  "git_tree",
  "git_commit",
}

/** Kinds of a GraphQL document definition (effect_graphql.go). */
union GraphQLDocumentKind {
  "query",
  "mutation",
  "subscription",
  "fragment",
}

/** git stderr markers of an authentication failure (branch_git.go). */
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

/** Credential variables of the queue client, in fallback order (runtime_env.go). */
union QueueTokenVariable {
  "GH_AW_WORK_QUEUE_TOKEN",
  "GH_TOKEN",
  "GITHUB_TOKEN",
}

/** Credential purposes of the runtime's GitHub clients (runtime_env.go tokenQueue, tokenDispatch, tokenProjector). */
union TokenPurpose {
  "queue",
  "dispatch",
  "projector",
}

/** Repository roles whose approval satisfies an Issue gate (dependency_resolver.go dependencyApproverRoles). */
union DependencyApproverRole {
  "write",
  "maintain",
  "admin",
}

/** Repository roles whose Issue comments steer Work (issue_events.go issueSteeringRoles). */
union IssueSteeringRole {
  "admin",
  "maintain",
  "write",
}

/** Outcomes of an Issue event handler besides a Work state (issue_events.go issueEventResult). */
union IssueEventStatus {
  "ignored",
  "unbound",
  "unauthorized",
  "rejected",
  "steered",
}

/** Standard repository roles (repository_role.go standardRepositoryRoles). */
union StandardRepositoryRole {
  "admin",
  "maintain",
  "write",
  "triage",
  "read",
}

/** Base roles of a custom repository role (repository_role.go customRoleBaseRepositoryRoles). */
union CustomRoleBaseRepositoryRole {
  "maintain",
  "write",
  "triage",
  "read",
}

/** Ledger operation kinds a summary counts, in order (summary.go summaryOperationKinds). */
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

/** Span outcomes (telemetry.go telemetryOutcomes). */
union TelemetryOutcome {
  "started",
  "launch_failed",
  "bound",
  "released",
  "settled",
  "blocked",
}

/** Span dispatch reasons (telemetry.go telemetryReasons). */
union TelemetryReason {
  "no_work",
  "no_eligible_work",
  "capacity_blocked",
  "claim_budget_reached",
  "prefix_complete",
}

/** Span request kinds (telemetry.go telemetryRequests). */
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

/** Span transition counters (telemetry.go telemetryTransitions). */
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

/** Queue error codes a span reports (telemetry.go telemetryQueueErrors). */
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

/** Runtime steps of the compiled workflows (cli.go steps). */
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

/** Tools of the work-queue MCP server (mcp.go workQueueTools). */
union ToolName {
  "work_queue_read",
  "work_queue_submit",
  "work_queue_dispatch_next",
  "work_queue_idle",
  "work_queue_claim_finish",
}

/** Presentation sort keys of work_queue_read (mcp.go validateReadSort). */
union ReadSortKey {
  "id",
  "position",
  "priority",
}

/** Presentation sort directions of work_queue_read (mcp.go validateReadSort). */
union ReadSortDirection {
  "asc",
  "desc",
}

/** Types of the declarative memory schema subset (memory_schema.go memorySchemaTypes). */
union MemorySchemaType {
  "object",
  "array",
  "string",
  "number",
  "integer",
  "boolean",
  "null",
}

/** Optional keywords of the declarative memory schema subset (memory_schema.go memorySchemaOptional). */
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

/** SnapshotEnvelope is the activation snapshot file (snapshot.go, snapshot_write.go snapshotDocument). */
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

/** ControlIntent is one staged line of work-queue.intents.jsonl (intents.go parseStagedIntent). */
model ControlIntent {
  version: 6;
  intent_id: Identity;
  kind: IntentKind;

  /** A SubmitInput without claim_handle, a DispatchNextInput, or {} for idle. */
  parameters: Record<unknown>;

  claim_handle?: Identity;
}

/** StagedNode is one submitted Work node; the trusted publisher fills the rest (intents.go stagedNodeOptional). */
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

/** PlanFile is a trusted plan `work-queue plan stage` stages (intents.go stagePlanIntents). */
model PlanFile {
  version: 1;

  @minItems(1)
  @maxItems(256)
  nodes: StagedNode[];
}

/** FinishIntent is one staged line of work-queue.finish.jsonl (intents.go finishIntentFields). */
model FinishIntent {
  version: 6;
  claim_handle: Identity;
  outcome: FinishOutcome;
}

/** IntentError is one rejected staged intent line (intents.go intentError). */
model IntentError {
  line: int32;
  intent_id?: string;
  reason: string;
}

/** IntentCollection is the outcome of one collected intent file (collect_intents.go intentCollection). */
model IntentCollection {
  filename: string;
  bytes?: int32;
  status: CollectionStatus;
}

/** AssignmentInput is the dispatched worker input work_queue_assignment (awcontext.go workQueueAssignmentInput). */
model AssignmentInput {
  version: 6;
  dispatch_id: Identity;
}

// ---------------------------------------------------------------------------
// Compiled configuration (environment variables)

/** PolicyEnv is GH_AW_WORK_QUEUE_POLICY (policy_env.go policyEnvWire). */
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

/** PolicyPool is one pool of the policy environment (policy_env.go policyEnvPoolWire). */
model PolicyPool {
  concurrency: int32;
  max_attempts: int32;
  mode?: string;
  deadline?: unknown;
}

/** PolicyIssues configures the best-effort Issue projection (policy_env.go IssuesEnv). */
model PolicyIssues {
  label: string;
  title_prefix: string;
  orphaned_after_days?: int32;
}

/** DispatcherConfig is GH_AW_WORK_QUEUE_DISPATCHER of a pool dispatcher (dispatcher.go dispatcherConfig). */
model DispatcherConfig {
  pool: string;
  parallel: int32;
  retry: int32;
  frequency: string;
}

/** BackoffConfig is GH_AW_WORK_QUEUE_BACKOFF of a scheduled producer (settings_parse.go BackoffConfig). */
model BackoffConfig {
  size: int32;
  step?: int32;
  schedules: string[];
}

/**
 * ControlConfig is the members of GH_AW_WORK_QUEUE_CONTROL_CONFIG (the
 * dispatch_workflow handler configuration) the runtime reads; other members are
 * ignored (control.go, cli_control.go).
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

/** ContinuationConfig is the compiled route of a routed worker (continuation.go continuationConfig). */
model ContinuationConfig {
  route: ContinuationRoute;
  maxDepth: int32;
}

/** ContinuationReceipt is the manager's accepted-request receipt (continuation.go parseContinuationReceipt). */
model ContinuationReceipt {
  claim_handle: string;
  claim_id: string;
  message_sha256: string;
  status: ContinuationReceiptStatus;

  /** The approval Issue of an issue-routed ready receipt. */
  issue?: Resource;
}

/** ContinuationEvidence is a parsed `<run_id>:<run_attempt>:<sha256>` binding (continuation.go continuationEvidence). */
model ContinuationEvidence {
  run_id: string;
  run_attempt: int64;
  sha256: string;
}

/** CollectedContinuationRequest is one collected request_continuation item (continuation.go collectedRequestFields). */
model CollectedContinuationRequest {
  type?: string;
  message: string;
  claim_handle?: string;
  output_id?: unknown;
  output_ids?: unknown;
  timestamp?: unknown;
}

/** RoutedRequest is the one collected request_continuation of a scope (continuation.go routedRequest). */
model RoutedRequest {
  message: string;
  message_sha256: string;
  index: int32;
  claim_handle?: string;
}

// ---------------------------------------------------------------------------
// Control results (step outputs)

/** LaunchReceipt is the launch outcome of one committed Dispatch (receipts.go launchReceipt). */
model LaunchReceipt {
  dispatch_id: Identity;
  state: LaunchState;
  reason?: LaunchFailureReason;
}

/** DispatchOutcome is the dispatch count and launches of a dispatch_next receipt (receipts.go DispatchOutcome). */
model DispatchOutcome {
  dispatches: int32;
  launches: LaunchReceipt[];
}

/** ControlReceipt is the outcome of one staged control intent (receipts.go controlReceipt). */
model ControlReceipt {
  intent_id?: unknown;
  request_id?: Identity;
  commit_id?: Identity;
  status: ControlStatus;
  reason?: string;
  dispatches?: int32;
  launches?: LaunchReceipt[];
}

/** ControlResult is the work_queue_requests step output (receipts.go controlResult). */
model ControlResult {
  version: 6;
  success: boolean;
  status: ControlStatus;
  receipts: ControlReceipt[];
  remaining_dispatches: int32;
  summary: string;
}

/** GarbageCounts are the Work one garbage collection cancelled per reason (dispatcher.go garbageCounts). */
model GarbageCounts {
  deadline_exceeded: int32;
  dependency_failed: int32;
}

/** AddedTasks is the outcome of a producer submission (dispatcher.go addedTasks). */
model AddedTasks {
  work_ids: Identity[];
  request_id: Identity;
  commit_id?: Identity;
}

/** BackoffDecision is whether a scheduled run produces (backoff.go backoffDecision). */
model BackoffDecision {
  produce: boolean;
  pending: int32;
  level: int32;
}

/** DependencyScope is a dependency read credential's scope (dependency_resolver.go dependencyScope). */
model DependencyScope {
  host: string;
  repository: string;
}

/** DependencyFields are the observed fields of an external dependency (dependency_resolver.go dependencyFields). */
model DependencyFields {
  state: ObservationState;
  state_reason?: string;
  merged?: boolean;
  merge_commit?: string;
  approved_by?: string;
}

// ---------------------------------------------------------------------------
// Claims

/** ClaimIdentity is the immutable identity of one Claim of an assignment (claim_scope.go claimIdentityRecord). */
model ClaimIdentity {
  dispatch_id: Identity;
  claim_id: Identity;
  work_id: Identity;
  claim_handle: Identity;
}

/** ClaimSnapshotSummary is what message normalization needs of a snapshot (claim_scope.go claimSnapshotSummary). */
model ClaimSnapshotSummary {
  sha: string | null;
  empty_log: boolean;
  worker_null: boolean;
  visible_work_ids?: string[];
}

/** ClaimWork is the Work fields a Claim context reports (cli_claims.go claimContextResult). */
model ClaimWork {
  node_key: Identity;
  graph_id: Identity;
  pool: Identity;
}

/** ClaimContext is the trusted Claim context of a process (cli_claims.go claimContextResult). */
model ClaimContext {
  role: string;
  assignment: Assignment | null;
  snapshot: ClaimSnapshotSummary;
  identity?: ClaimIdentity;

  /** SHA-256 of the identity's canonical JSON. */
  `namespace`?: string;

  work?: ClaimWork;
}

/** ClaimProof is the trusted per-Claim authorization of one output or effect (claim_scope.go claimProof). */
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

/** FailureNote is one line of the failure-notes file (finish.go readFailureNotes). */
model FailureNote {
  claim_handle: Identity;
  message: string;
}

/** EffectResource is the resource of one effects-file line (effects_file.go effectLine). */
model EffectResource {
  repository: unknown;
  number?: unknown;
  id?: string;
  claim_ref?: string;
  claim_ref_prefix?: string;
  commit?: string;
  status?: string;
}

/** EffectRecord is one line of the effects file: a succeeded visible effect (effects_file.go effectLine). */
model EffectRecord {
  claim_handle: Identity;

  /** The safe-output type, else the effect kind. */
  kind: string;

  resource: EffectResource;
}

/** EffectGateRecord is the effect record an effect gate opens (effect_gate.go effectRecord). */
model EffectGateRecord {
  repository: unknown;
  number: unknown;
  kind: string;
  expected?: Record<unknown>;
  operation?: string;
  branch_name?: unknown;
  expected_head_oid?: unknown;
}

/** GitEffectScope is the git push an effect.resources request scopes (cli_claims.go rpcEffectResources). */
model GitEffectScope {
  repository: string;
  branch: string;
  paths: string[];
}

/** GraphIdentity is the GraphQL mutation an effect.append request identifies (cli_claims.go rpcEffectAppend). */
model GraphIdentity {
  query: string;
  variables: unknown;
  response: unknown;
}

// ---------------------------------------------------------------------------
// Claim adapters

/** ClaimAdapter is a compiled Claim adapter configuration (adapters.go claimAdapterRequired/Optional). */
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

/** RESTAdapterRequest is the request of a github_rest adapter (adapter_rest.go validateRESTAdapter). */
model RESTAdapterRequest {
  method: RESTAdapterMethod;
  route: string;
  permission: AdapterWritePermission;
}

/** GraphQLAdapterConfig is the configuration of a github_graphql adapter (adapter_graphql.go validateGraphQLAdapter). */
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

/** GitTreeMemoryConfig is a parentless memory git_tree adapter (adapter_git_tree.go validateGitTreeAdapter). */
model GitTreeMemoryConfig {
  `orphan-memory-path`: string;
  `branch-prefix`: string;
}

/** GitTreeCodeConfig is a trusted code git_tree adapter (adapter_git_tree.go validateGitTreeAdapter). */
model GitTreeCodeConfig {
  `base-revision`: string;
  `branch-prefix`: string;
  `pull-request`?: boolean;
  `base-branch`?: string;
}

/** PreparedCodeFile is one file of a prepared git_tree change (adapter_git_tree.go). */
model PreparedCodeFile {
  path: string;
  content?: string;
  encoding?: "utf-8" | "base64";
  mode?: "100644" | "100755";
  delete?: unknown;
}

/** PreparedAdapter is a prepared Claim adapter artifact (adapters.go loadPreparedPayload). */
model PreparedAdapter {
  version: 3;
  claim_handle: Identity;
  type: string;
  messages: PreparedAdapterMessage[];
}

/** PreparedAdapterMessage is one prepared message of an adapter artifact (adapters.go loadPreparedPayload). */
model PreparedAdapterMessage {
  input: unknown;
  payload: Record<unknown>;
}

/** CreateIssueEffect is the effect fields of a create_issue adapter (adapter_tables.go builtinAdapterEffects). */
model CreateIssueEffect {
  title?: string;
  body?: string;
  labels?: string[];
  assignees?: string[];
  milestone?: unknown;
}

/** UpdateIssueEffect is the effect fields of an update_issue adapter (adapter_tables.go builtinAdapterEffects). */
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

/** CloseIssueEffect is the effect fields of a close_issue adapter (adapter_tables.go builtinAdapterEffects). */
model CloseIssueEffect {
  state_reason?: string;
}

/** AddCommentEffect is the effect fields of an add_comment adapter (adapter_tables.go builtinAdapterEffects). */
model AddCommentEffect {
  body?: string;
}

/** AddLabelsEffect is the effect fields of an add_labels adapter (adapter_tables.go builtinAdapterEffects). */
model AddLabelsEffect {
  labels?: string[];
}

/** RemoveLabelsEffect is the effect fields of a remove_labels adapter (adapter_tables.go builtinAdapterEffects). */
model RemoveLabelsEffect {
  labels?: string[];
}

/** ReplaceLabelEffect is the effect fields of a replace_label adapter (adapter_tables.go builtinAdapterEffects). */
model ReplaceLabelEffect {
  label_to_add?: string;
  label_to_remove?: string;
}

// ---------------------------------------------------------------------------
// Memory

/** MemoryConfig is a declarative memory configuration (memory.go prepareMemorySnapshot). */
model MemoryConfig {
  max_bytes: int32;
  path: string;
  schema: Record<unknown>;
}

/** MemoryFile is one file of a prepared memory snapshot (memory.go memoryFile). */
model MemoryFile {
  path: string;
  content: string;
}

/** MemorySnapshot is a prepared memory snapshot (memory.go memorySnapshot). */
model MemorySnapshot {
  files: MemoryFile[];
}

/** MemoryRestore locates a memory history: a legacy branch and Claim snapshot refs (memory.go memoryRestoreOptions). */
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

/** ReadSort is one presentation sort operator of work_queue_read (mcp.go validateReadSort). */
model ReadSort {
  key: ReadSortKey;
  direction: ReadSortDirection;
}

/** ReadInput is the input of work_queue_read (mcp.go readWorkQueueState). */
model ReadInput {
  work?: Identity;
  pool?: Identity;
  limit?: int32;
  offset?: int32;
  sort?: ReadSort[];
}

/** SubmitInput is the input of work_queue_submit (mcp.go workQueueTools). */
model SubmitInput {
  nodes: StagedNode[];
  claim_handle?: Identity;
}

/** DispatchNextInput is the input of work_queue_dispatch_next and the dispatch_next intent parameters (intents.go dispatchIntent). */
model DispatchNextInput {
  pool: Identity;
  max_claims: int32;
  max_dispatches: int32;
}

/** IdleInput is the input of work_queue_idle (mcp.go workQueueTools). */
model IdleInput {}

/** ClaimFinishInput is the input of work_queue_claim_finish (mcp.go workQueueTools). */
model ClaimFinishInput {
  claim_handle?: Identity;
  outcome?: FinishOutcome;
}

/** StagedIntentResult is the answer of a control-intent tool (mcp.go stageControlIntent). */
model StagedIntentResult {
  intent_id: Identity;
  status: "staged";
  claim_handle?: Identity;
}

/** ClaimFinishResult is the answer of work_queue_claim_finish (mcp.go workQueueTools). */
model ClaimFinishResult {
  claim_handle: Identity;
  outcome: FinishOutcome;
  status: "staged";
}

// ---------------------------------------------------------------------------
// Issue projection

/** IssueProjection counts one Issue projection's writes (issues.go issueProjection). */
model IssueProjection {
  created: int32;
  commented: int32;
  closed: int32;
  updated: int32;
  warnings: string[];
}

/** IssueRun is a worker run of an Issue card (issue_messages.go issueRun). */
model IssueRun {
  run_id: string;
  run_attempt?: int32;
}

/** IssueEndedAttempt is one ended attempt of an Issue card (issue_messages.go issueEndedAttempt). */
model IssueEndedAttempt {
  number: int32;
  reason: string;
  message?: string;
  run?: IssueRun;
}

/** IssueBlocker is why an Issue card's Work waits (issue_messages.go issueBlocker). */
model IssueBlocker {
  reason: string;
  work_id?: string;
  issue?: string;
  resource?: Resource;
  condition?: string;
}

/** IssueCardBlocker is one blocking Work of an Issue card (issue_messages.go issueCardBlocker). */
model IssueCardBlocker {
  work_id: string;
  issue?: string;
  state?: string;
}

/** IssueCardView is the projection input of one Issue card besides its Work (issue_messages.go issueCardView). */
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

/** IssueFooterContext is the run context of an Issue footer (issue_messages.go issueFooterContext). */
model IssueFooterContext {
  workflow: string;
  serverUrl: string;
  runId: string;
  runAttempt: string;
  owner: string;
  repo: string;
}

// ---------------------------------------------------------------------------
// Runtime operations (former `work-queue rpc <op>`; cli_rpc.go rpcOps)

/** ExecutionRequest is the members every per-Claim operation carries (cli_claims.go executionRequest). */
model ExecutionRequest {
  assignment: unknown;
  staged?: boolean;
  output_type?: string;
}

/** ClaimContextRequest is a claim.context request; payload overrides the run's event payload (cli_claims.go rpcClaimContext). */
model ClaimContextRequest {
  payload?: unknown;
}

/** ClaimContextResult is a claim.context answer: {scope: null} without a Claim scope, else a ClaimContext (cli_claims.go claimContextResult). */
model ClaimContextResult {
  scope?: null;
  role?: string;
  assignment?: Assignment | null;
  snapshot?: ClaimSnapshotSummary;
  identity?: ClaimIdentity;
  `namespace`?: string;
  work?: ClaimWork;
}

/** ClaimNormalizeRequest is a claim.normalize request (cli_claims.go rpcClaimNormalize). */
model ClaimNormalizeRequest {
  assignment?: unknown;
  snapshot?: ClaimSnapshotSummary;
  role?: string;
  current_handle?: string;
  messages?: unknown[];
}

/** ClaimNormalizeItem is one normalized or rejected message (cli_claims.go rpcClaimNormalize). */
model ClaimNormalizeItem {
  ok: boolean;

  /** The scoped message when ok, else the rejection text. */
  message: unknown;

  code?: string;
}

/** ClaimNormalizeResult is a claim.normalize answer (cli_claims.go rpcClaimNormalize). */
model ClaimNormalizeResult {
  items: ClaimNormalizeItem[];
}

/** ClaimAuthorizeRequest is a claim.authorize request (cli_claims.go rpcClaimAuthorize). */
model ClaimAuthorizeRequest {
  ...ExecutionRequest;
  message?: unknown;
  resource?: unknown;
  effect?: boolean;
  require_completion?: boolean;
}

/** ClaimAuthorizeResult is a claim.authorize answer: the Claim proof (cli_claims.go rpcClaimAuthorize). */
model ClaimAuthorizeResult {
  ...ClaimProof;
}

/** ClaimArtifactRequest is a claim.artifact request (cli_claims.go rpcClaimArtifact). */
model ClaimArtifactRequest {
  assignment: unknown;
  base?: string;
  filename?: string;
  check_dir?: string;
  check_file?: string;
}

/** ClaimArtifactResult is a claim.artifact answer (cli_claims.go rpcClaimArtifact). */
model ClaimArtifactResult {
  `namespace`: string;
  path: string | null;
}

/** AssertBudgetRequest is a continuation.assert-budget request (cli_lifecycle.go rpcAssertBudget). */
model AssertBudgetRequest {
  payload?: unknown;
  continuation?: unknown;
}

/** AssertBudgetResult is a continuation.assert-budget answer; the operation answers null (cli_lifecycle.go rpcAssertBudget). */
model AssertBudgetResult {}

/** DispatchIntentRequest is a control.dispatch-intent request (cli_control.go rpcDispatchIntent). */
model DispatchIntentRequest {
  message: Record<unknown>;
  config?: ControlConfig;
  remaining_dispatches: int64;
  staged?: boolean;
}

/** DispatchIntentResult is a control.dispatch-intent answer: the control receipt (control.go dispatchQueueIntent). */
model DispatchIntentResult {
  ...ControlReceipt;
}

/** EffectAppendRequest is an effect.append request (cli_claims.go rpcEffectAppend). */
model EffectAppendRequest {
  effects?: unknown[];
  file?: string;
  graph_identity?: GraphIdentity;
}

/** EffectAppendResult is an effect.append answer (cli_claims.go rpcEffectAppend). */
model EffectAppendResult {
  /** The GraphQL node ID of graph_identity. */
  id?: unknown;

  lines: int32;
}

/** EffectExecuteRequest is an effect.execute request (cli_claims.go rpcEffectExecute). */
model EffectExecuteRequest {
  ...ExecutionRequest;
  kind: AdapterKind;
  ordinal?: int64;
  adapter?: unknown;
  config?: Record<unknown>;
  message: Record<unknown>;
}

/** EffectExecuteResult is an effect.execute answer (cli_claims.go rpcEffectExecute). */
model EffectExecuteResult {
  result: Record<unknown>;
  effects: Record<unknown>[];
}

/** EffectGateRequest is an effect.gate request (cli_claims.go rpcGateRequest). */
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

/** EffectGateResult is an effect.gate answer (effect_gate.go effectGate). */
model EffectGateResult {
  kind: "read" | "write";
  record?: EffectGateRecord;
  targets?: Record<unknown>[];
}

/** EffectResourcesRequest is an effect.resources request (cli_claims.go rpcEffectResources). */
model EffectResourcesRequest {
  ...ExecutionRequest;
  resources?: unknown[];
  operations?: string[];
  git?: GitEffectScope;
}

/** EffectResourcesResult is an effect.resources answer (cli_claims.go rpcEffectResources). */
model EffectResourcesResult {
  targets: Record<unknown>[] | null;
}

/** FailureNoteRequest is a finish.failure-note request (cli_lifecycle.go rpcFailureNote). */
model FailureNoteRequest {
  claim_handle: string;
  messages: unknown[];
  file?: string;
}

/** FailureNoteResult is a finish.failure-note answer (cli_lifecycle.go rpcFailureNote). */
model FailureNoteResult {
  staged: boolean;
}

/** GitAuthorizePushRequest is a git.authorize-push request (cli_claims.go rpcGitAuthorizePush). */
model GitAuthorizePushRequest {
  ...ExecutionRequest;
  remote?: string;
  branch?: string;
  cwd?: string;
}

/** GitAuthorizePushResult is a git.authorize-push answer (cli_claims.go rpcGitAuthorizePush). */
model GitAuthorizePushResult {
  repositories: string[];
}

/** AdapterProjectRequest is an adapter.project request (cli_claims.go rpcAdapterProject). */
model AdapterProjectRequest {
  assignment: unknown;
  type?: string;
  message?: unknown;
  adapter?: unknown;
  file?: string;
}

/** AdapterProjectResult is an adapter.project answer (cli_claims.go rpcAdapterProject). */
model AdapterProjectResult {
  projected: Record<unknown>;
}

/** MemoryPrepareRequest is a memory.prepare request; without assignment it reads GH_AW_CLAIM_ASSIGNMENT (cli_claims.go rpcMemoryPrepare). */
model MemoryPrepareRequest {
  message?: unknown;
  config: MemoryConfig;
  assignment?: unknown;
}

/** MemoryPrepareResult is a memory.prepare answer: the snapshot files (memory.go memorySnapshot). */
model MemoryPrepareResult {
  ...MemorySnapshot;
}
