import "@typespec/json-schema";

using TypeSpec.JsonSchema;

/**
 * Wire contract of work queue ledger protocol v6: the records of
 * work-queue.jsonl, request parameters, the checkpoint projection and the
 * protocol bounds. Data only; pkg/workqueue/protocol and
 * actions/setup/js/work_queue_*.cjs implement it.
 */
@jsonSchema
namespace GH.AW.WorkQueue;

// ---------------------------------------------------------------------------
// Constants

/** Ledger protocol constants. */
model Protocol {
  /** Version is the ledger protocol version; replay rejects every other version. */
  version: 6;

  fileName: "work-queue.jsonl";
  defaultBranch: "work-queue";
}

/**
 * Protocol v6 bounds. They are constants of the wire format, never Policy: the
 * compiled policy environment carries only pool scheduling preferences.
 */
model Limits {
  /** Canonical bytes of one Work payload. */
  payloadBytes: 16384;

  /** Operations of one ledger commit. */
  operationsPerCommit: 256;

  /** Work nodes of one graph. */
  graphNodes: 4096;

  /** Predecessors (depends_on entries) of one Work. */
  predecessors: 64;

  /** Canonical bytes of one worker assignment. */
  assignmentBytes: 49152;

  /** Canonical bytes of the effects of one Completion. */
  effectsBytes: 4096;

  /** Bytes of the ledger file. */
  ledgerBytes: 67108864;

  /** Ledger lines after which maintenance writes a Checkpoint. */
  checkpointAfterLines: 512;

  /** maxPendingWork bounds available plus claimed Work per pool during replay. */
  maxPendingWork: 4096;

  /**
   * retainedRequests bounds the request IDs a Checkpoint keeps: the most recent of
   * the log it folds, so request_reused deduplicates through at least the next epoch.
   */
  retainedRequests: 4096;

  /**
   * casAttempts bounds publication; each failed compare-and-swap re-reads the
   * ledger before retrying and the re-read is the only backoff.
   */
  casAttempts: 8;

  /** deadlineMinutesMax bounds the optional Work deadline (minutes after admission). */
  deadlineMinutesMax: 525600;

  /** continuationMessageBytes bounds the remaining-work context of a continuation. */
  continuationMessageBytes: 16384;

  /** continuationRemainingMax bounds the automatic hops a continuation may still spend. */
  continuationRemainingMax: 15;

  /** steerMessageBytes bounds one steering message in canonical JSON bytes. */
  steerMessageBytes: 1024;

  /** steerMessages bounds the steering messages one Work carries. */
  steerMessages: 8;

  /** cancellationMessageBytes bounds one Claim cancellation message in canonical JSON bytes. */
  cancellationMessageBytes: 1024;

  /** maxSafeInteger is the largest integer the canonical profile admits (2^53-1). */
  maxSafeInteger: 9007199254740991;
}

// ---------------------------------------------------------------------------
// Scalars

/** A non-empty string of at most 256 UTF-8 bytes without ASCII control characters. */
@minLength(1)
@maxLength(256)
@extension("x-utf8-max-bytes", 256)
@extension("x-forbid-ascii-controls", true)
scalar Identity extends string;

/** A positive decimal identity string (GitHub numeric IDs). */
@pattern("^[1-9][0-9]*$")
@maxLength(256)
scalar Decimal extends string;

/** A full Git commit revision (SHA-1 or SHA-256). */
@pattern("^[0-9a-f]{40}(?:[0-9a-f]{24})?$")
scalar Revision extends string;

/** Milliseconds since the Unix epoch. */
@minValue(0)
@extension("x-go-type", "int64")
scalar Timestamp extends safeint;

/** Work priority; 1 is most urgent. */
@minValue(1)
@maxValue(5)
scalar Priority extends int32;

/** A GitHub Actions run attempt. */
@minValue(1)
@maxValue(4096)
scalar RunAttempt extends int32;

/** Work deadline in minutes after admission. */
@minValue(1)
@maxValue(525600)
scalar DeadlineMinutes extends int32;

// ---------------------------------------------------------------------------
// Enumerations

/** roles are closed; replay checks only repository identity and the per-operation role table. */
union Role {
  "administrator",
  "producer",
  "dispatcher",
  "worker",
  "reconciler",
  "projector",
  "observer",
}

union ClaimCancellationReason {
  "worker_failed",
  "worker_terminated",
  "launch_failed",
  "run_terminal",
  "run_missing",
  "operator",
}

union WorkCancellationReason {
  "attempts_exhausted",
  "operator",
  "tracker_closed",
  "worker_contract_obsolete",
  "deadline_exceeded",
  "dependency_failed",
}

union ReleaseReason {
  "launch_failed",
  "worker_terminated",
  "run_terminal",
  "run_missing",
  "operator",
}

/** Conditions of an Issue gate. */
union IssueCondition {
  "completed",
  "closed",
  "approved",
}

/** Conditions of a Pull Request gate. */
union PullRequestCondition {
  "merged",
}

union ObservationState {
  "ready",
  "waiting",
  "failed",
  "unknown",
}

union ContinuationRoute {
  "workqueue",
  "issue",
}

/** The closed request kinds. */
union RequestKind {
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

/** The closed ledger operation kinds. */
union OperationKind {
  "Work",
  "Observation",
  "Claim",
  "Dispatch",
  "Bound",
  "Completion",
  "ClaimCancellation",
  "WorkCancellation",
  "Release",
  "Checkpoint",
  "TrackerLink",
  "TrackerUpdate",
  "WorkSteer",
}

// ---------------------------------------------------------------------------
// Ledger commit

/**
 * Actor is built from the publishing job's own context; write access to the
 * queue branch is the only authority v6 relies on.
 */
model Actor {
  role: Role;
  repository: Identity;
  workflow?: Identity;
  run_id?: Decimal;
  run_attempt?: RunAttempt;
}

/** Request binds an actor, a closed request kind and its parameters. */
model Request {
  id: Identity;
  kind: RequestKind;

  @extension("x-go-type", "json.RawMessage")
  parameters: Record<unknown>;
}

/** QueueCommit is one line of work-queue.jsonl. At is read only for Work admission and deadline_exceeded. */
model QueueCommit {
  version: int32;
  id: Identity;
  previous: Identity | null;
  request: Request;
  actor: Actor;
  at: Timestamp;

  @minItems(1)
  @maxItems(256)
  @extension("x-go-type", "[]Operation")
  operations: Operation[];
}

/** An Issue or Pull Request coordinate. */
model Resource {
  kind: "issue" | "pull_request";
  host: Identity;
  repository: Identity;
  repository_id: Decimal;
  resource_id: Decimal;
  number: Decimal;
}

/** A Work edge: the Work waits until the predecessor Work completed. */
model WorkEdge {
  kind: "work";
  work_id: Identity;
}

/** An external Issue/Pull Request gate. */
model ExternalEdge {
  kind: "issue" | "pull_request";
  resource: Resource;

  /** An IssueCondition for an Issue, a PullRequestCondition for a Pull Request. */
  condition: string;
}

/** Dependency is either a Work edge (WorkID) or an external Issue/Pull Request gate. */
union Dependency {
  WorkEdge,
  ExternalEdge,
}

model Replacement {
  work_id: Identity;
}

/**
 * WorkContinuation is the remaining-work context a finish hands to its successor,
 * kept beside (never inside) the inherited payload.
 */
model WorkContinuation {
  route: ContinuationRoute;
  message: string;

  @minValue(0)
  remaining: int32;
}

// ---------------------------------------------------------------------------
// Operations

/** WorkDefinition is the immutable Work operation. */
model WorkDefinition {
  kind: "Work";
  work_id: Identity;
  graph_id: Identity;
  node_key: Identity;
  pool: Identity;
  priority: Priority;
  worker_profile: Identity;

  @extension("x-go-type", "json.RawMessage")
  payload: Record<unknown>;

  @maxItems(64)
  depends_on: Dependency[];

  subject?: Resource;
  tracker?: Resource;
  replacement_of?: Replacement;
  continuation?: WorkContinuation;
  deadline?: DeadlineMinutes;
}

model ObservationOperation {
  kind: "Observation";
  observation_id: Identity;
  resource: Resource;

  /** An IssueCondition for an Issue, a PullRequestCondition for a Pull Request. */
  condition: string;

  state: ObservationState;
  state_reason?: string;
  merged?: boolean;
  merge_commit?: Identity;

  /** ApprovedBy is the account ID of the writer whose close as completed approved the gate. */
  approved_by?: Decimal;
}

model ClaimOperation {
  kind: "Claim";
  work_id: Identity;
  claim_id: Identity;
  dispatch_id: Identity;
  handle: Identity;
}

model DispatchOperation {
  kind: "Dispatch";
  dispatch_id: Identity;
  state: "started";
  run_id: Decimal;
  revision: Revision;
}

model BoundOperation {
  kind: "Bound";
  dispatch_id: Identity;
  run_id: Decimal;
  run_attempt: RunAttempt;
}

model CompletionOperation {
  kind: "Completion";
  work_id: Identity;
  claim_id: Identity;
  dispatch_id: Identity;
  claim_handle: Identity;

  @extension("x-go-type", "json.RawMessage")
  effects: Record<unknown>[];
}

model ClaimCancellationOperation {
  kind: "ClaimCancellation";
  work_id: Identity;
  claim_id: Identity;
  reason: ClaimCancellationReason;
  message?: string;
}

model WorkCancellationOperation {
  kind: "WorkCancellation";
  work_id: Identity;
  reason: WorkCancellationReason;
  claim_id?: Identity;
}

model ReleaseOperation {
  kind: "Release";
  dispatch_id: Identity;
  reason: ReleaseReason;
}

model CheckpointOperation {
  kind: "Checkpoint";
  prior_tip: Identity;

  @extension("x-go-type", "json.RawMessage")
  state: ProjectionRecord;
}

model TrackerLinkOperation {
  kind: "TrackerLink";
  work_id: Identity;
  tracker: Resource;
  claim_id?: Identity;
}

model TrackerUpdateOperation {
  kind: "TrackerUpdate";
  work_id: Identity;
  update_id: Identity;
  claim_id?: Identity;
}

/** WorkSteerOperation records one maintainer instruction posted on a Work's Issue. */
model WorkSteerOperation {
  kind: "WorkSteer";
  work_id: Identity;
  comment_id: Identity;
  message: string;
}

/** One closed ledger operation. */
union Operation {
  WorkDefinition,
  ObservationOperation,
  ClaimOperation,
  DispatchOperation,
  BoundOperation,
  CompletionOperation,
  ClaimCancellationOperation,
  WorkCancellationOperation,
  ReleaseOperation,
  CheckpointOperation,
  TrackerLinkOperation,
  TrackerUpdateOperation,
  WorkSteerOperation,
}

/** WorkSteering is one recorded steering message of a Work. */
model WorkSteering {
  comment_id: Identity;
  message: string;
}

// ---------------------------------------------------------------------------
// Request parameters (closed per request kind)

model WorkIDsParameters {
  work_ids: Identity[];
}

model DispatchProfile {
  workflow: string;
}

model DispatchParameters {
  pool: Identity;

  @minValue(0)
  max_claims: int32;

  @minValue(0)
  max_dispatches: int32;

  @minValue(0)
  concurrency: int32;

  profiles: Record<DispatchProfile>;
}

model DispatchIDParameters {
  dispatch_id: Identity;
}

model ReleaseParameters {
  dispatch_id: Identity;
  reason: ReleaseReason;
}

model CancelWorkParameters {
  work_ids: Identity[];
  reason: WorkCancellationReason;
}

model CheckpointParameters {
  prior_tip: Identity;
}

model TrackerLinkParameters {
  @extension("x-go-type", "[]Operation")
  operations: Operation[];
}

// ---------------------------------------------------------------------------
// Operator submissions

/**
 * NewWorkRequest describes one independent Work an operator submits. An
 * absent graph_id derives the graph from the canonical payload digest, unless
 * blocked_by lists Work: the Work then joins the graph of its first blocker,
 * that blocker's pool when pool is absent, and the canonical payload digest is
 * its node key when node_key is absent. Each blocked_by entry becomes a Work
 * edge of the Work.
 */
model NewWorkRequest {
  @extension("x-go-type", "json.RawMessage")
  payload: Record<unknown>;

  graph_id?: Identity | null;
  node_key?: Identity;
  pool?: Identity;
  worker_profile: Identity;
  priority: Priority;

  /** BlockedBy lists the Work IDs the Work waits for, in order. */
  @maxItems(64)
  blocked_by?: Identity[];
}

// ---------------------------------------------------------------------------
// Projection records (also the checkpoint state format)

model Position {
  @minValue(0)
  commit: int32;

  @minValue(0)
  operation: int32;
}

@extension("x-go-embed", "WorkDefinition")
model WorkState {
  ...WorkDefinition;
  state: "available" | "claimed" | "completed" | "cancelled";
  position: Position;

  @minValue(0)
  attempts: int32;

  admitted_at: Timestamp;
  claim_id?: Identity;
  completion_id?: Identity;

  @extension("x-go-type", "json.RawMessage")
  effects?: Record<unknown>[];

  cancellation_reason?: WorkCancellationReason;
  cancellation_commit_id?: Identity;
  tracker_update?: Identity;
  steering?: WorkSteering[];
}

model ClaimState {
  claim_id: Identity;
  work_id: Identity;
  dispatch_id: Identity;
  handle: Identity;
  state: "open" | "completed" | "cancelled";
  commit_id: Identity;
  request_id: Identity;

  @minValue(0)
  attempt?: int32;

  terminal_commit_id?: Identity;
  cancellation_reason?: ClaimCancellationReason;
  cancellation_message?: string;

  @extension("x-go-type", "json.RawMessage")
  effects?: Record<unknown>[];

  tracker_update?: Identity;
}

model RunBinding {
  run_id: Decimal;
  run_attempt: RunAttempt;
}

/** LaunchRecord is the run and head revision a dispatcher recorded launching for a Dispatch. */
model LaunchRecord {
  run_id: Decimal;
  revision: Revision;
}

model DispatchState {
  dispatch_id: Identity;
  request_id: Identity;
  commit_id: Identity;
  pool: Identity;
  worker_profile: Identity;
  workflow: string;

  /**
   * ReservedBy is the dispatcher run attempt whose dispatch_next reserved the Dispatch;
   * only it records the launch, so maintenance judges a reserved Dispatch by its state.
   */
  reserved_by: RunBinding;

  state: "reserved" | "started" | "bound" | "closed";
  run: RunBinding | null;
  launch: LaunchRecord | null;

  /** Claims holds the Dispatch's sole Claim: one Claim per Dispatch is a replay rule. */
  @minItems(1)
  @maxItems(1)
  claims: Identity[];
}

model Stats {
  @minValue(0) work: int32;
  @minValue(0) available: int32;
  @minValue(0) claimed: int32;
  @minValue(0) completed: int32;
  @minValue(0) cancelled: int32;
  @minValue(0) claims: int32;
  @minValue(0) dispatches: int32;
  @minValue(0) transactions: int32;
  @minValue(0) nodes: int32;
}

/** ProjectionRecord is the canonical checkpoint `state` record (wire CheckpointState). */
model ProjectionRecord {
  repository: string;
  tip: string;

  /** Commits is the ordinal of the next commit, including history folded into a checkpoint. */
  @minValue(0)
  commits: int32;

  works: Record<WorkState>;
  claims: Record<ClaimState>;
  dispatches: Record<DispatchState>;
  observations: Record<ObservationOperation>;
  requests: Identity[];
  work_creators: Record<Actor>;
}

// ---------------------------------------------------------------------------
// Planning and worker views

/** Decision is a planned dispatch_next selection. */
model Decision {
  operations: ClaimOperation[];
  dispatches: Identity[];
  reason: string;
}

/** Assignment is the worker's view of one Dispatch. */
model Assignment {
  dispatch_id: Identity;
  claims: AssignmentClaim[];
}

model AssignmentClaim {
  handle: Identity;
  claim_id: Identity;
  work_id: Identity;

  @extension("x-go-type", "json.RawMessage")
  work: Record<unknown>;

  result_refs: ResultReference[];
  continuation?: WorkContinuation;
  steering?: WorkSteering[];
}

model ResultReference {
  work_id: Identity;
  result_commit_id: Identity;

  @extension("x-go-type", "json.RawMessage")
  descriptor: Record<unknown>[];
}
