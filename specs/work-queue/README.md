---
title: Work Queue protocol model
description: Bounded TLA+ model of the work queue protocol lifecycle (protocol v6) and how to check it with TLC.
---

# Work Queue protocol model

[`WorkQueueV6.tla`](WorkQueueV6.tla) models the work queue protocol v6 lifecycle
replayed by the Go engine `pkg/workqueue/protocol` and the JavaScript library
`actions/setup/js/work_queue_*.cjs`.
[`WorkQueueV6.cfg`](WorkQueueV6.cfg) (retries) and
[`WorkQueueV6Graph.cfg`](WorkQueueV6Graph.cfg) (priorities and Work
dependencies) are its TLC configurations.
[`WorkQueueV6Trace.tla`](WorkQueueV6Trace.tla) is the simulation harness used by
the `spec-triangulation` workflow: the same behaviors with a log naming the
action of every step, which the runner replays on both implementations. Earlier models of protocol v3 (installed Policy, epochs,
delivery barriers, expiry) were removed with that protocol; they remain in Git
history.

The design rationale is recorded in
[ADR-64955](../../docs/adr/64955-git-backed-work-queue-coordination.md).

## What the model covers

Each action is one ledger commit. Commits are serialized by compare-and-swap
on `refs/heads/work-queue`, so the interleaving of actions is the log order.
The only clock in protocol v6 is the Work deadline, modelled as the always-enabled
`CancelWork` step. Work priority and Work predecessors (`depends_on` Work
edges) are immutable, so they are the constants `Priority` and `Blockers`;
Work identities `1..NumWorks` are numbered in a topological order of the edges. Claims and Dispatches have no deadlines, grace periods, expiry,
backoff or observation ages, and the commit `at` field is not modelled.

| Variable | Values |
|---|---|
| `work[w]` | `none → available → claimed → completed`, or back to `available`, or `cancelled`; `attempts`, FIFO `pos`, current `claim` |
| `attempt[d]` | `unused → reserved → started → bound → completed \| cancelled` (`reserved`, `started` and `bound` mean the Claim is open and its Dispatch is not closed; `completed` and `cancelled` mean the Claim is settled and the Dispatch closed); the Work; the bound run attempt; the run attempt that completed it |
| `run[d]` | `none → queued → activation → agent → finishing → completed`; run attempt (re-runs keep the run id) |
| `dispatcher[d]` | `none` unless the Dispatch is `reserved`, since nothing reads it otherwise; while `reserved`, the dispatcher run attempt that reserved it (`reserved_by`) is `launching` (its launch is still ahead), `running` (it decided the launch but the commit was lost) or `completed` (or gone) |

Replay accepts exactly one Claim per Dispatch, so a Claim and the Dispatch
that launched it form one attempt identified by its Dispatch slot. A worker
run is started by the `workflow_dispatch` of one Dispatch and carries only
that `dispatch_id`, so a run is also identified by its Dispatch slot. The run
stays a separate variable: GitHub can queue, re-run or complete it
independently of what the ledger recorded. So does the dispatcher run attempt
recorded as `reserved_by` (from the actor of the `dispatch_next` commit). A
re-run of the dispatcher is a new attempt with new request and dispatch IDs,
so only the reserving attempt can launch a Dispatch. One attempt can reserve
several Dispatches; one `dispatcher[d]` per slot lets them end independently,
which includes ending together.

| Action | Protocol step |
|---|---|
| `Submit` | `submit` commit with a `Work` operation, once every Work predecessor is admitted |
| `CancelWork` | `cancel_work` commit (`operator`, `tracker_closed`, `deadline_exceeded`) for any `available` Work |
| `CollectGarbage` | `cancel_work{dependency_failed}`: one commit for every unreachable `available` Work (a predecessor is cancelled or itself unreachable) |
| `Plan` | `dispatch_next`: one `Claim` in a new `reserved` Dispatch for the ready Work first in turn order, while non-closed pool Dispatches are below `Concurrency`; the reserving dispatcher attempt is `launching` |
| `LaunchOK` | the reserving dispatcher attempt, still in progress, made a successful `workflow_dispatch` and read back and verified the created run; `launch` commit `[Dispatch{started, run_id, revision}]` naming that run, which may be lost (Dispatch stays `reserved`) |
| `LaunchFail` | the reserving attempt's `workflow_dispatch` failed or returned no verifiable run; `launch` commit `[Release{launch_failed}]` (+ attempts rule) or lost; an ambiguous failure may still queue a run, which can never bind |
| `DispatcherEnd` | the reserving dispatcher attempt completes, is cancelled or crashes, before or after its launch, while its Dispatch is `reserved` |
| `RunStart`, `RunComplete` | GitHub run environment; a run can stop at any point |
| `Rerun` | GitHub re-run: same run id, increment the run attempt while it is below `MaxRunAttempts` |
| `Bind` | activation job `bind` commit `[Bound]` only for the run the launch recorded (`started`) or a later attempt of the bound run; a run without a recorded launch (`reserved`: `LAUNCH_UNVERIFIED` at once, no waiting) or open Claim gets no Claims and the agent is skipped |
| `Complete`, `Fail` | finish step `[Completion]`, `[Completion, Work]` admitting one previously absent continuation successor (no Work predecessors, the parent's priority), or `[ClaimCancellation{worker_failed}]` (+ attempts rule); rejected unless the Claim is open and the Dispatch is bound to this run attempt |
| `Terminate` | conclusion job `[Release{worker_terminated}]` when the Dispatch still has an open Claim and was launched as or bound to this run; never for a `reserved` Dispatch |
| `MaintainRelease` | maintenance `[Release{run_terminal}]` (`run_missing` if GitHub no longer has it) for a `started` or `bound` Dispatch whose recorded run completed, or for a `reserved` Dispatch whose reserving dispatcher attempt completed |

The attempts rule: when a Claim is cancelled, the publisher appends
`WorkCancellation{attempts_exhausted}` in the same commit if
`attempts + 1 >= MaxAttempts`.

Maintenance judges a `reserved` Dispatch only by its reserving dispatcher
attempt and never lists or correlates worker runs. While that attempt is in
progress it may still record the launch, so the Dispatch stays open. Once it
completed, no launch can be recorded any more: a run it POSTed meets a closed
Dispatch at bind and gets no Claim. If a worker run reaches activation before
the launch commit lands, it fails at once and its conclusion job releases the
then `started` Dispatch, consuming one attempt. Those are the ledger steps of
`LaunchOK` followed by a run that stops before `Bind`, so the model keeps the
launch one step.

## Properties

| Property | Kind | Statement |
|---|---|---|
| `TypeOK` | invariant | variables stay in their domains |
| `OneOpenClaimPerWork` | invariant | at most one open Claim per Work; `claimed` Work is owned by exactly the open Claim it records |
| `BoundRunOwnsCompletion` | invariant | a completed Claim was completed by the run attempt its Dispatch is bound to; completed Work has exactly one completed Claim |
| `CapacityBound` | invariant | non-closed Dispatches never exceed `Concurrency` |
| `AttemptsBound` | invariant | `attempts <= MaxAttempts`; `available`/`claimed` Work has attempts left |
| `AdmissionOrder` | invariant | FIFO positions of admitted Work are distinct; a Work predecessor is admitted before its dependent |
| `DependencyGate` | invariant | Work is claimed only after every Work predecessor completed |
| `AttemptsMonotone` | action property | `attempts` never decreases |
| `NoReopenCompleted` | action property | `completed` and `cancelled` Work never change state |
| `ReservedReleaseAwaitsDispatcher` | action property | a `reserved` Dispatch is released only by its reserving dispatcher attempt in its launch step (`launch_failed`) or after that attempt completed; never by maintenance or a worker run while the attempt is in progress |
| `DispatchOrder` | action property | `dispatch_next` claims only the ready Work first in turn order |
| `EventualSettlement` | liveness | every submitted Work is eventually `completed` or `cancelled` |

`EventualSettlement` assumes weak fairness of `Plan` (the scheduled
dispatcher), `MaintainRelease` and `CollectGarbage` (scheduled maintenance), GitHub run progress
(`RunStart`, `RunComplete`) and `DispatcherEnd` (GitHub ends every run
attempt, at the latest at its job timeout). Launch, worker steps and re-runs
are not fair: a dispatcher or worker may crash at any point, and maintenance
recovers its Claim. Every cancelled Claim consumes one attempt, so settlement
needs no clock.

## Bounds

| Constant | `WorkQueueV6.cfg` | `WorkQueueV6Graph.cfg` |
|---|---:|---:|
| `NumWorks` | 2 | 3 |
| `Priority` | `FlatPriority` (all 3) | `UrgentDependentPriority` (3, 1, 2) |
| `Blockers` | `NoBlockers` | `ChainBlockers` (Work 2 waits for Work 1) |
| `DispatchSlots` | 4 | 3 |
| `Concurrency` | 2 | 2 |
| `MaxAttempts` | 2 | 1 |
| `MaxRunAttempts` | 2 | 1 |
| States generated | 40,783,041 | 94,215 |
| Distinct states | 6,083,311 | 19,991 |
| Search depth | 37 | 22 |

The turn of an available Work is the first, by priority then FIFO position, of
the available Work that is it or waits on it through a chain of available Work
(`Turn`). `dispatch_next` claims the ready Work of the earliest turn, and Work
sharing a turn by priority then FIFO position, so an available blocker runs in
the place of the most urgent Work waiting on it.

`WorkQueueV6.cfg` checks retries and re-runs; `WorkQueueV6Graph.cfg` checks
dispatch order across a Work edge: Work 2 is urgent but waits for Work 1, so
once Work 2 is admitted Work 1 takes its turn and is claimed before Work 3, and
Work 2 only once Work 1 completed.
`MaxRunAttempts` includes the
initial run attempt. The module accepts `Concurrency` values 1..2 and requires
`DispatchSlots >= NumWorks * MaxAttempts`; larger bounds are not model checked.
TLC results apply only to these bounds and the pinned TLA+ Tools v1.7.4
installed by `.github/scripts/install_tla_runtime.sh`. Settled queues stop, so
the configurations set `CHECK_DEADLOCK FALSE`. `WorkQueueV6.cfg` takes about
25 minutes on 8 workers; `WorkQueueV6Graph.cfg` a few seconds.

## Run the model

Install the pinned TLC jar (TLA+ Tools v1.7.4, checksum-verified) and run TLC
from the repository root:

```bash
bash .github/scripts/install_tla_runtime.sh "$PWD/.queue-validation-cache/tla-tools" --jar-only
java -XX:+UseParallelGC -Xmx4g -cp .queue-validation-cache/tla-tools/tla2tools.jar tlc2.TLC \
  -workers 8 -fp 0 -config specs/work-queue/WorkQueueV6.cfg \
  -metadir .queue-validation-cache/tlc-WorkQueueV6 specs/work-queue/WorkQueueV6.tla
```

Use `-config specs/work-queue/WorkQueueV6Graph.cfg` for the graph bounds. A pass ends with `Model checking completed. No error has been found.`

## Daily evidence collection

[`daily-work-queue-formal-verification.md`](../../.github/workflows/daily-work-queue-formal-verification.md)
runs both configurations daily (and on manual dispatch) through
`.github/scripts/work-queue-formal-check.cjs`. The collector records the model
and configuration snapshots with their SHA-256 hashes, the TLC command and
checksum, the raw log, the verdict (`passed`, `violation`, `timed_out`,
`tool_error`, `setup_incomplete`) and state counts in the
`work-queue-formal-<config>-<run-id>-<attempt>` artifacts. A read-only agent
writes a `work-queue-formal-handoff-<run-id>-<attempt>` artifact summarizing
that evidence; it does not rerun TLC.

## Simulation harness

[`WorkQueueV6Trace.tla`](WorkQueueV6Trace.tla) extends `WorkQueueV6` with a
`log` variable naming the action of every step and a `Mute` constant of action
names a scenario disables. The daily `spec-triangulation` workflow
(`.github/scripts/spec_triangulation.cjs`) simulates it with TLC per scenario
of `triangulation/scenarios/`, replays each trace on
the Go and JavaScript implementations, and compares both with each other and
with the TLA+ state. Its refinement leg replays each trace once more through
the JavaScript Actions runtime (`work_queue_step.cjs` steps against a fake
GitHub API), compares the resulting ledger with the TLA+ state after every
action, and validates the files the steps write against `runtime.tsp`.
[`WorkQueueV6Trace.cfg`](WorkQueueV6Trace.cfg) holds the default simulation
bounds.

## Limits

The model is a bounded check, not an unbounded proof, and it does not prove
that the `pkg/workqueue` replay refines it; the shared fixtures under
`fixtures/` pin that replay's results. It abstracts external Issue and
pull request gates, deadline time, observations, checkpoints and the Issue
projection. Effects are
`finish` commit, so a run that dies in between can repeat effects on the next
Claim (at-least-once); the model tracks Claim ownership, not external effects.
