# workqueue Package

> Versioned Git-backed work queue ledger, replay, scheduling, and lifecycle contracts.

## Overview

The `workqueue` package implements protocol version 6 of gh-aw's native work queue in Go. `work-queue.jsonl` on the `work-queue` branch is the only authority: an append-only JSONL log with one `QueueCommit` per line. Every write is a Git commit whose parent is the observed head, published with a non-force ref update (compare-and-swap); a lost race re-reads the ledger and re-plans. Issues can be used as a projection, but are not queue storage.

The package parses and validates commits, replays them into a `Projection`, plans `dispatch_next` selections, and publishes requests through `Branch`. Scheduling settings come from the `work_queue` section of `aw.json`, compiled into the `GH_AW_WORK_QUEUE_POLICY` environment (`PolicyEnv`); they are not stored in the ledger.

For the full queue behavior and operator configuration, see the [work queue reference](../../docs/src/content/docs/reference/work-queue.md), the [specification](../../docs/src/content/docs/specs/work-queue-specification.md), and [protocol models](../../specs/work-queue/README.md).

## Layout and Commands

The pure engine lives in the subpackage `protocol` (`codec.go`, `validate.go`, `host.go`, `request.go`, `operation.go`, `graph.go`, `projection.go`, `replay.go`, `lifecycle.go`, `checkpoint.go`, `selection.go`, `garbage.go`, `fields.go`, `limits.go`, `types.go`); it imports nothing from this package and builds for WASM. `render.go` stays here and is also WASM-visible; `branch.go`/`branch_git.go` hold the Git ledger store (CAS publish, checkpoint, claim-ref pruning). Runtime files cover the control plane (`control.go`, `dispatcher.go`, `schedule.go`, `backoff.go`, `dependency_resolver.go`, `native.go`), the worker lifecycle (`snapshot_write.go`, `finish.go`, `continuation.go`, `reconcile.go`, `summary*.go`), Issue projection (`issues.go`, `issue_*.go`, `sanitize.go`, `redact.go`, `report.go`, `provenance.go`), and the claim/effect plane (`claim_*.go`, `effect_*.go`, `adapter*.go`, `memory.go`). Files that use cobra, the MCP SDK, `os/exec` or HTTP are tagged `!js && !wasm`.

`RuntimeCommands()` (`cli*.go`) adds runtime subcommands to `gh aw work-queue`; they read the repository and tokens from the job environment, not from `--repo` or `gh` config:

- `step <name>` (hidden): `dispatch`, `schedule`, `backoff`, `snapshot`, `collect-intents`, `controls`, `finish`, `terminate`, `maintain`, `issue-event`, `summary`, `prepare-claim-adapter` — the generated workflow steps.
- `mcp-server` (`mcp.go`): the agent-facing work queue MCP server over stdio.
- `plan stage`, `snapshot show`, `memory restore`: helpers for workflow-authored steps.
- `rpc <op>` (hidden, `cli_rpc.go`): the seam used by `actions/setup/js/work_queue_client.cjs`. One JSON request on stdin; stdout is `{"ok":true,"result":…}` or `{"ok":false,"error":{"code",…}}` with exit code 0. Ops cover `runtime.*`, `claim.*`, `effect.*`, `adapter.project`, `git.authorize-push`, `memory.prepare`, `finish.failure-note`, `continuation.*`, `control.dispatch-intent` and `testing.build-ledger`.

## Tests

Differential tests (`differential_*_test.go`) compare Go output byte for byte with goldens in `specs/work-queue/fixtures/golden/<op>/` (scenario inputs in `specs/work-queue/fixtures/scenarios/`). `go test ./pkg/workqueue -update` rewrites every golden from the Go implementation. The fixtures under `specs/work-queue/fixtures/` are a static contract that `shared_native_fixtures_test.go` checks and nothing regenerates. The protocol goldens (`replay/`, `renderPool/`) and the fixtures change only with a specification change; review any other golden diff as a behavior change. `branch_git_test.go` exercises the Git transport against a local bare repository; `stress_test.go` (build tag `stress`) runs long lifecycle, saturation and history workloads.

## Public API

The wire types, `Projection`, replay, codec and error helpers below are declared in `pkg/workqueue/protocol`; `Branch`, `Publication`, settings, policy and the runtime commands are declared here.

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
| `ObservationOperation`, `ClaimOperation`, `DispatchOperation`, `BoundOperation`, `CompletionOperation`, `WorkCancellationOperation`, `ReleaseOperation`, `CheckpointOperation`, `TrackerLinkOperation` | struct | Remaining closed operation variants. |
| `WorkIDsParameters`, `DispatchParameters`, `DispatchProfile`, `DispatchIDParameters`, `ReleaseParameters`, `CancelWorkParameters`, `TrackerLinkParameters` | struct | Closed request parameters per request kind. |
| `Position` | struct | FIFO position: commit ordinal and operation index. |
| `Projection` | struct | State derived by replaying the ledger: Work, Claims, Dispatches, Observations, committed requests, and `Stats`. |
| `WorkState` | struct | Work definition plus state, position, attempts, Completion effects, and cancellation data. |
| `ClaimState` | struct | One Claim: ids, handle, state, terminal commit, cancellation reason, and effects. |
| `DispatchState` | struct | One dispatch: pool, profile, workflow, reserving dispatcher attempt (`ReservedBy`), state, launch (`LaunchRecord`), run binding, and its sole Claim. |
| `LaunchRecord` | struct | Run ID and head revision recorded by the dispatcher when it launches a Dispatch. |
| `RunBinding` | struct | Run id and attempt: the run bound to a dispatch, or the dispatcher attempt that reserved it. |
| `Stats` | struct | Aggregate counts of Work by state, Claims, Dispatches, transactions, and graph nodes. |
| `Decision` | struct | Planned `dispatch_next` Claims, dispatch ids, and plan reason. |
| `Assignment`, `AssignmentClaim`, `ResultReference` | struct | Worker view of one dispatch, its Claims, and predecessor effects. |
| `Branch` | struct | Git-backed ledger transport for one repository and branch. |
| `Snapshot` | struct | One read of the queue branch: head, tree, raw data, and replayed state. |
| `Publication` | struct | Outcome of one request publication, including `Committed` and `Recovered`. |
| `NewWorkRequest` | struct | Payload, optional graph ID, node key, pool, worker profile, and priority for one independent Work submission. |
| `MaxAttempts` | struct | Default and per-pool attempt limits for operator releases. |
| `PredictionRequest`, `Prediction` | struct | Bounds and result of a dispatch prediction; a prediction is not a grant. |
| `SnapshotReplay` | struct | Replayed activation snapshot, including its envelope, projection, finish intents, and optional prediction. |
| `OperationsFor` | func type | Plans a request's operations against the current projection; re-run after each lost compare-and-swap. |
| `CheckpointResult` | struct | Outcome of `Branch.Checkpoint`. |
| `PolicyEnv`, `IssuesEnv`, `PoolEnv` | struct | Compiled `GH_AW_WORK_QUEUE_POLICY` environment. |
| `Settings`, `SettingsRetry`, `PoolSettings`, `IssuesSettings` | struct | Parsed `aw.json` `work_queue` settings. A pool's omitted `frequency` uses `DefaultFrequency`. |
| `ProtocolError` | struct | Error carrying a stable protocol error code. |
| `WorkSteering` | struct | Recorded maintainer steering message associated with a Work item. |

### Constants and Variables

| Name | Value | Description |
|------|-------|-------------|
| `FileName` | `work-queue.jsonl` | Ledger file name. |
| `DefaultBranch` | `work-queue` | Default queue branch. |
| `Version`, `PolicyEnvVersion` | `6` | Ledger and policy-environment protocol versions. |
| `ModeIssue`, `ModeProject` | `issue`, `project` | Tracker modes of `work_queue.mode` and `work_queue.pools.<pool>.mode`; a pool inherits the repository mode and `PoolEnv.Mode` is set only for `project`. Project mode implies `issues` with its defaults; its task Issues carry the pool label `<label>:<pool>` (at most 50 characters). |
| `OperationsPerCommit` | 256 | Maximum operations per commit. |
| `LedgerBytes` | 64 MiB | Maximum ledger size. |
| `WorkCancellationReasons`, `ReleaseReasons` | variable | Closed reason sets. |
| `DefaultFrequency` | `"every 1h"` | Dispatcher schedule used when a pool omits its frequency. |

### Ledger Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `Serialize` | `func Serialize(commits []QueueCommit) ([]byte, error)` | Encodes commits as canonical JSONL. |
| `ReplayLog` | `func ReplayLog(ctx context.Context, data []byte) (Projection, error)` | Validates and replays operator-supplied ledger bytes. |
| `ReplayLedger` | `func ReplayLedger(data []byte) (Projection, error)` | Parses and replays a ledger. |
| `ReplaySnapshot` | `func ReplaySnapshot(ctx context.Context, data []byte, finishIntentsPath string, prediction *PredictionRequest) (SnapshotReplay, error)` | Validates and replays an activation snapshot, optionally reading finish intents and predicting dispatch. |
| `NewProjection` | `func NewProjection() Projection` | Returns an empty projection. |
| `AppendCommit` | `func AppendCommit(state Projection, commit QueueCommit) (Projection, error)` | Applies one commit to a cloned projection. |
| `SerializeProjection` | `func SerializeProjection(state Projection) ([]byte, error)` | Serializes a projection in the Checkpoint `state` format, unpruned. |
| `CheckpointCommit` | `func CheckpointCommit(state Projection, actor Actor, at int64) (QueueCommit, error)` | Builds a root Checkpoint with live Work, predecessors, terminal Work awaiting its Issue comment, related Claims, Dispatches, creators and gate Observations, and up to 4096 recent request IDs from the folded log. |
| `Projection.Clone` | `func (state Projection) Clone() Projection` | Copies projection maps and their top-level work, claim, and dispatch values for speculative appends; nested values such as work payload bytes remain shared. |
| `Projection.CommittedRequest` | `func (state Projection) CommittedRequest(requestID string) (*QueueCommit, bool)` | Finds the commit for a request id. |
| `Projection.OpenClaim` | `func (state Projection) OpenClaim(dispatch *DispatchState) *ClaimState` | Returns a dispatch's sole Claim while open, or nil once settled. |
| `Projection.DispatchOrder` | `func (state Projection) DispatchOrder() []string` | Lists dispatch ids in commit order. |
| `Projection.DependencyStatus` | `func (state Projection) DependencyStatus(work *WorkState) (bool, string)` | Reports whether a Work's dependencies are satisfied. |

### Request and Identity Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `NewRequest` | `func NewRequest(kind string, actor Actor, parameters any) (Request, error)` | Builds a request with its canonical id. |
| `CommitID` | `func CommitID(previous *string, requestID string) string` | Computes `q_<sha256>`. |
| `BuildCommit` | `func BuildCommit(state Projection, actor Actor, request Request, operations []Operation, at int64) QueueCommit` | Builds the next commit. |
| `Op` | `func Op(value any) (Operation, error)` | Canonically encodes an operation. |
| `CanonicalValue` | `func CanonicalValue(value any) ([]byte, error)` | Canonical JSON encoding. |
| `ErrorCode` | `func ErrorCode(err error) string` | Extracts a protocol error code. |

### Graph and Scheduling Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `NodeID` | `func NodeID(graphID, nodeKey string) string` | Computes a Work id. |
| `FIFOCompare` | `func FIFOCompare(a, b Position) int` | Orders Work by FIFO position. |
| `PlanDispatch` | `func PlanDispatch(state Projection, parameters DispatchParameters, requestID string) (Decision, error)` | Plans a priority-FIFO `dispatch_next` selection. |
| `Projection.EligibleWork` | `func (state Projection) EligibleWork(pool string, profiles map[string]DispatchProfile) []*WorkState` | Lists eligible Work in scheduling order. |
| `Projection.PoolOccupancy` | `func (state Projection) PoolOccupancy(pool string) int` | Counts the pool's occupied slots (open Claims). |
| `AssignmentForDispatch` | `func AssignmentForDispatch(state Projection, dispatchID string) (Assignment, error)` | Builds a worker assignment. |

### Transport and Settings Functions

| Function | Signature | Description |
|----------|-----------|-------------|
| `Branch.Read` | `func (b Branch) Read(ctx context.Context) (Snapshot, error)` | Reads and replays the queue branch. |
| `Branch.SubmitWork` | `func (b Branch) SubmitWork(ctx context.Context, actor Actor, request NewWorkRequest) (Publication, error)` | Submits one independent Work item from a JSON payload. |
| `Branch.SubmitGraph` | `func (b Branch) SubmitGraph(ctx context.Context, actor Actor, works []byte) (Publication, error)` | Submits a JSON array of 1–256 complete Work operations. |
| `Branch.CancelWork` | `func (b Branch) CancelWork(ctx context.Context, actor Actor, workIDs []string, reason string, availableOnly bool) (Publication, error)` | Cancels Work as an operator; `availableOnly` skips absent or unavailable items. |
| `Branch.Release` | `func (b Branch) Release(ctx context.Context, actor Actor, dispatchID, reason string, attempts MaxAttempts) (Publication, error)` | Releases a Dispatch and cancels Work whose attempts are exhausted. |
| `Branch.Publish` | `func (b Branch) Publish(ctx context.Context, actor Actor, kind string, parameters any, operationsFor OperationsFor) (Publication, error)` | Publishes one request with compare-and-swap retries. |
| `Branch.Checkpoint` | `func (b Branch) Checkpoint(ctx context.Context, actor Actor, minimumLines int) (CheckpointResult, error)` | Replaces the log with one Checkpoint commit. |
| `ParseSettings` | `func ParseSettings(data []byte) (Settings, error)` | Parses a `work_queue` settings object. |
| `Settings.ResolvedPools` | `func (s Settings) ResolvedPools() map[string]PoolSettings` | Returns declared pools and adds an implicit `default` pool, inheriting global concurrency and retry settings and using `DefaultFrequency` when it is absent. |
| `BuildPolicyEnv` | `func BuildPolicyEnv(settings Settings, repository string, workflows []string) (PolicyEnv, error)` | Compiles settings and worker workflows into the policy environment. |
| `ParsePolicyEnv` | `func ParsePolicyEnv(data []byte) (PolicyEnv, error)` | Parses a policy environment. |
| `ValidatePolicyEnv` | `func ValidatePolicyEnv(env PolicyEnv) error` | Validates a policy environment. |
| `PolicyEnv.MarshalJSON` | `func (env PolicyEnv) MarshalJSON() ([]byte, error)` | Canonical policy-environment encoding. |

The internal method `limitedOutput.Write` enforces bounded subprocess output
and is excluded from the public API because its receiver is private.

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
fmt.Println(state.Repository, state.Stats.Work)
```

## Design Decisions

The ledger is the durable source of truth; `Projection` is derived state. Replay revalidates every commit, role, and transition instead of trusting a supplied snapshot, and never reads the informational `At` field. Request ids are content hashes, so retrying the same intent is idempotent and a request found on re-read is reported as `Recovered`.

Scheduling is priority then FIFO inside one pool, except that available Work takes the turn of the available Work waiting on it, bounded by pool concurrency; pools are scheduled independently. `PlanDispatch` produces a plan without mutating the projection; replay does not re-plan selection. A Claim owns one attempt; a Completion records the applied effects, and a cancelled Claim returns its Work to the pool. Configuration lives in the compiled policy environment, so changing `aw.json` needs no ledger change. Replay reads the commit `at` field only to record Work admission and to validate `deadline_exceeded` cancellations; Claims and Dispatches have no expiry, and producer backoff is outside the ledger. A Dispatch records the dispatcher run attempt that reserved it (`reserved_by`), and only that attempt may record its launch, so recovery of an unlaunched Dispatch depends on that attempt's run state, not on elapsed time.

## Dependencies

Core serialization and ledger logic use the Go standard library. Settings parsing uses `pkg/parser` and `pkg/sliceutil`; wire-shape definitions use `pkg/wireshape`. Runtime code uses `pkg/constants`. Git transport uses the `git` executable and `github.com/cli/go-gh/v2/pkg/auth` for credentials. Logging and environment helpers use `pkg/logger` and `pkg/envutil`.

## Concurrency

`Projection` and its nested maps are mutable caller-visible state. Callers should not mutate a projection concurrently with replay or planning operations; this package does not provide a package-wide synchronization guarantee. Concurrent writers coordinate only through compare-and-swap ref updates on the queue branch.

---

*This specification is automatically maintained by the [spec-extractor](../../.github/workflows/spec-extractor.md) workflow.*
