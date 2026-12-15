# workqueue Package

> Versioned Git-backed work queue ledger, replay, scheduling, and lifecycle contracts.

## Overview

The `workqueue` package exposes Go types and a Node.js-backed interface to protocol version 5 of gh-aw's native work queue. `work-queue.jsonl` on the `work-queue` branch is the authority: an append-only JSONL log with one `QueueCommit` per line. Every write is a Git commit whose parent is the observed head, published with a non-force ref update (compare-and-swap); a lost race re-reads the ledger and re-plans. Issues can be used as a projection, but are not queue storage.

The JavaScript runtime validates and replays commits into a `Projection`, plans `dispatch_next` selections, and publishes requests through `Branch`. Scheduling settings come from the `work_queue` section of `aw.json`, compiled into the `GH_AW_WORK_QUEUE_POLICY` environment (`PolicyEnv`); they are not stored in the ledger.

For the full queue behavior and operator configuration, see the [work queue reference](../../docs/src/content/docs/reference/work-queue.md), the [specification](../../docs/src/content/docs/specs/work-queue-specification.md), and [protocol models](../../specs/work-queue/README.md).

## Public API

### Core Types

| Type | Kind | Description |
|------|------|-------------|
| `Actor` | struct | Role, repository, and optional workflow/run identity of a request, taken from the job's own context. |
| `Request` | struct | Request id, closed kind, and canonical parameters. |
| `QueueCommit` | struct | One ledger line: version, id, previous id, request, actor, informational `At`, and 1–256 operations. |
| `Operation` | alias | Canonical JSON of one closed ledger operation (`json.RawMessage`). |
| `Resource` | struct | GitHub Issue or pull request reference used by dependencies, Observations, and Issue links. |
| `Dependency` | struct | Work predecessor or external Issue/pull-request edge. |
| `Replacement` | struct | Optional `replacement_of` reference on a Work definition. |
| `WorkContinuation` | struct | Follow-up route, remaining-work message, and hop budget carried beside the inherited payload. |
| `WorkDefinition` | struct | Work operation: identity, pool, priority, worker profile, payload, and dependencies. |
| `ObservationOperation`, `ClaimOperation`, `DispatchOperation`, `BoundOperation`, `CompletionOperation`, `ClaimCancellationOperation`, `WorkCancellationOperation`, `ReleaseOperation`, `CheckpointOperation`, `TrackerLinkOperation`, `TrackerUpdateOperation` | struct | Remaining closed operation variants. |
| `WorkIDsParameters`, `DispatchParameters`, `DispatchProfile`, `DispatchIDParameters`, `ReleaseParameters`, `CancelWorkParameters`, `CheckpointParameters`, `TrackerLinkParameters` | struct | Closed request parameters per request kind. |
| `Position` | struct | FIFO position: commit ordinal and operation index. |
| `Projection` | struct | State derived by replaying the ledger: Work, Claims, Dispatches, Observations, committed requests, and `Stats`. |
| `WorkState` | struct | Work definition plus state, position, attempts, Completion effects, and cancellation data. |
| `ClaimState` | struct | One Claim: ids, handle, state, terminal commit, cancellation reason, and effects. |
| `DispatchState` | struct | One dispatch: pool, profile, workflow, reserving dispatcher attempt (`ReservedBy`), state, launch (`LaunchRecord`), run binding, and its sole Claim. |
| `LaunchRecord` | struct | Run ID and head revision recorded by the dispatcher when it launches a Dispatch. |
| `RunBinding` | struct | Run id and attempt: the run bound to a dispatch, or the dispatcher attempt that reserved it. |
| `Stats` | struct | Aggregate counts of Work by state, Claims, Dispatches, transactions, and graph nodes. |
| `Assignment`, `AssignmentClaim`, `ResultReference` | struct | Worker view of one dispatch, its Claims, and predecessor effects. |
| `Branch` | struct | Git-backed ledger transport for one repository and branch. |
| `Snapshot` | struct | One read of the queue branch: head and replayed state. |
| `Publication` | struct | Outcome of one request publication, including `Committed` and `Recovered`. |
| `CheckpointResult` | struct | Outcome of `Branch.Checkpoint`. |
| `NewWorkRequest`, `MaxAttempts` | struct | Submission and release parameters. |
| `PredictionRequest`, `Prediction`, `SnapshotReplay` | struct | Snapshot prediction inputs and replay results. |
| `ProjectionView`, `DependencyStatus` | struct | Runtime-computed projection views and dependency status. |
| `PolicyEnv`, `IssuesEnv`, `PoolEnv` | struct | Compiled `GH_AW_WORK_QUEUE_POLICY` environment. |
| `Settings`, `SettingsRetry`, `PoolSettings`, `IssuesSettings` | struct | Parsed `aw.json` `work_queue` settings. A pool's omitted `frequency` uses `DefaultFrequency`. |
| `ProtocolError` | struct | Error carrying a stable protocol error code. |
| `WorkSteerOperation` | struct | Ledger operation recording a maintainer instruction posted on a Work issue. |
| `WorkSteering` | struct | Recorded maintainer steering message associated with a Work item. |

### Constants and Variables

| Name | Value | Description |
|------|-------|-------------|
| `FileName` | `work-queue.jsonl` | Ledger file name. |
| `DefaultBranch` | `work-queue` | Default queue branch. |
| `Version`, `PolicyEnvVersion` | `5` | Ledger and policy-environment protocol versions. |
| `ModeIssue`, `ModeProject` | `issue`, `project` | Tracker modes of `work_queue.mode` and `work_queue.pools.<pool>.mode`; a pool inherits the repository mode and `PoolEnv.Mode` is set only for `project`. Project mode implies `issues` with its defaults; its task Issues carry the pool label `<label>:<pool>` (at most 50 characters). |
| `OperationsPerCommit` | 256 | Maximum operations per commit. |
| `LedgerBytes` | 64 MiB | Maximum ledger size. |
| `WorkCancellationReasons`, `ReleaseReasons` | variable | Closed reason sets. |
| `DefaultFrequency` | `"every 1h"` | Dispatcher schedule used when a pool omits its frequency. |

### Runtime and Projection Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `ReplayLog` | `func ReplayLog(ctx context.Context, data []byte) (Projection, error)` | Validates and replays a ledger. |
| `RenderLog` | `func RenderLog(ctx context.Context, data []byte, pool string) (string, error)` | Renders a pool from ledger bytes. |
| `ReplaySnapshot` | `func ReplaySnapshot(ctx context.Context, data []byte, finishIntentsPath string, prediction *PredictionRequest) (SnapshotReplay, error)` | Replays a snapshot, optionally predicting dispatch. |
| `Projection.DispatchOrder` | `func (state Projection) DispatchOrder() []string` | Lists dispatch ids in commit order. |
| `Projection.DependencyStatus` | `func (state Projection) DependencyStatus(work *WorkState) (bool, string)` | Reports whether a Work's dependencies are satisfied. |
| `Projection.EligibleWork` | `func (state Projection) EligibleWork(pool string) []*WorkState` | Lists eligible Work in the runtime-provided order. |
| `FIFOCompare` | `func FIFOCompare(a, b Position) int` | Orders Work by FIFO position. |
| `ErrorCode` | `func ErrorCode(err error) string` | Extracts a protocol error code. |
| `WireTypes` | `func WireTypes() map[string]reflect.Type` | Returns the closed wire-record types used by the schema. |

### Transport and Settings Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `Branch.Read` | `func (b Branch) Read(ctx context.Context) (Snapshot, error)` | Reads and replays the queue branch. |
| `Branch.Render` | `func (b Branch) Render(ctx context.Context, pool string) (string, error)` | Renders a pool from the queue branch. |
| `Branch.SubmitWork` | `func (b Branch) SubmitWork(ctx context.Context, actor Actor, work NewWorkRequest) (Publication, error)` | Submits one work item. |
| `Branch.SubmitGraph` | `func (b Branch) SubmitGraph(ctx context.Context, actor Actor, works []byte) (Publication, error)` | Submits a graph of work items. |
| `Branch.CancelWork` | `func (b Branch) CancelWork(ctx context.Context, actor Actor, workIDs []string, reason string, availableOnly bool) (Publication, error)` | Cancels work items. |
| `Branch.Release` | `func (b Branch) Release(ctx context.Context, actor Actor, dispatchID, reason string, attempts MaxAttempts) (Publication, error)` | Releases a dispatch using retry limits. |
| `Branch.Checkpoint` | `func (b Branch) Checkpoint(ctx context.Context, actor Actor, minimumLines int) (CheckpointResult, error)` | Replaces the log with one Checkpoint commit. |
| `ParseSettings` | `func ParseSettings(data []byte) (Settings, error)` | Parses a `work_queue` settings object. |
| `Settings.ResolvedPools` | `func (s Settings) ResolvedPools() map[string]PoolSettings` | Returns declared pools and adds an implicit `default` pool, inheriting global concurrency and retry settings and using `DefaultFrequency` when it is absent. |
| `BuildPolicyEnv` | `func BuildPolicyEnv(settings Settings, repository string, workflows []string) (PolicyEnv, error)` | Compiles settings and worker workflows into the policy environment. |
| `ParsePolicyEnv` | `func ParsePolicyEnv(data []byte) (PolicyEnv, error)` | Parses a policy environment. |
| `ValidatePolicyEnv` | `func ValidatePolicyEnv(env PolicyEnv) error` | Validates a policy environment. |
| `PolicyEnv.MarshalJSON` | `func (env PolicyEnv) MarshalJSON() ([]byte, error)` | Canonical policy-environment encoding. |

## Usage Example

```go
branch := workqueue.Branch{Remote: "owner/repo", Name: workqueue.DefaultBranch}
snapshot, err := branch.Read(ctx)
if err != nil {
	panic(err)
}
fmt.Println(snapshot.Head, snapshot.State.Stats.Work, snapshot.State.Stats.Available)

data, err := os.ReadFile(workqueue.FileName)
if err != nil {
	panic(err)
}
state, err := workqueue.ReplayLog(ctx, data)
if err != nil {
	panic(err)
}
fmt.Println(state.Stats.Work)
```

## Design Decisions

The ledger is the durable source of truth; `Projection` is derived state. Replay revalidates every commit, role, and transition instead of trusting a supplied snapshot, and never reads the informational `At` field. Request ids are content hashes, so retrying the same intent is idempotent and a request found on re-read is reported as `Recovered`.

Scheduling is priority then FIFO inside one pool, bounded by pool concurrency; pools are scheduled independently. The runtime plans dispatch without mutating the projection; replay does not re-plan selection. A Claim owns one attempt; a Completion records the applied effects, and a cancelled Claim returns its Work to the pool. Configuration lives in the compiled policy environment, so changing `aw.json` needs no ledger change. The protocol has no clocks: no deadlines, expiry, or backoff. A Dispatch records the dispatcher run attempt that reserved it (`reserved_by`), and only that attempt may record its launch, so recovery of an unlaunched Dispatch depends on that attempt's run state, not on elapsed time.

## Dependencies

Settings parsing uses `pkg/parser`. Queue operations call the embedded JavaScript runtime from `actions/setup` via `pkg/nodejs`; runtime setup uses `pkg/constants` and `pkg/logger`. Branch operations resolve credentials with `github.com/cli/go-gh/v2/pkg/auth`.

## Concurrency

`Projection` and its nested maps are mutable caller-visible state. Callers must synchronize concurrent access when mutating a projection; this package does not provide a package-wide synchronization guarantee. Concurrent writers coordinate through compare-and-swap ref updates on the queue branch.

---

*This specification is automatically maintained by the [spec-extractor](../../.github/workflows/spec-extractor.md) workflow.*
