---
title: Work Queue Specification
spec: true
description: Normative protocol version 6 for the gh-aw Git-backed work queue — ledger format, roles, operations, deadlines, scheduling, garbage collection, worker lifecycle, maintenance, and conversion from versions 3 and 5.
sidebar:
  order: 1380
---

# Work Queue Specification

This page is the normative contract of work queue protocol version 6. For configuration and operator commands, see [Work queues](/gh-aw/reference/work-queue/). The bounded formal model and the shared conformance fixtures live in [`specs/work-queue/`](https://github.com/github/gh-aw/tree/main/specs/work-queue).

The key words MUST, MUST NOT, SHOULD, and MAY are used as described in RFC 2119. The reference implementation is `pkg/workqueue` (Go), shipped as `gh aw work-queue` subcommands of the `gh-aw` binary; every queue job step, the work queue MCP server, and the JavaScript safe-outputs client (`actions/setup/js/work_queue_client.cjs`, which calls `gh aw work-queue rpc`) use it. An independent implementation MUST accept and reject the same ledgers with the same error codes.

## 1. Design principles

1. **One append-only ledger.** Queue state is the replay of `work-queue.jsonl`. No other store is authoritative.
2. **One clock.** Replay reads the commit `at` field for exactly two things: recording a Work's admission time, and validating `WorkCancellation{deadline_exceeded}`. Nothing else reads time: Claims and Dispatches have no expiry, backoff, lease or observation age. Producer backoff ([section 10.1](#101-producer-backoff)) is outside the ledger: it only decides whether a scheduled producer run submits, and adds no field, operation, or replay rule.
3. **No installed configuration.** Pool limits and worker routes come from compiled configuration on every invocation. The ledger records the limits a dispatcher used, but replay never enforces them.
4. **Branch write access is the authority.** Publishers identify themselves from their own job context. Replay checks role tables and run binding, not API-verified identity.
5. **Run state drives recovery.** A Claim is released when its launch fails, its worker run ends, or its run is missing, as observed through GitHub Actions run state. A Dispatch whose launch is unrecorded is judged by the dispatcher run attempt that reserved it, the only actor that can record that launch.

## 2. Storage and publication

The ledger is the file `work-queue.jsonl` at the root of branch `work-queue` (operators MAY select another branch). Each line is one canonical JSON QueueCommit terminated by `\n`. The file MUST be non-empty, newline terminated, contain no empty lines, and be at most `LEDGER_BYTES` long. An absent branch is an empty queue.

A publisher MUST:

1. Read the branch head, replay the ledger, and stop with the recorded commit if the ledger already contains its `request.id`.
2. Compute the operations from the replayed state. An empty operation list commits nothing.
3. Append the commit and write a Git commit whose parent is the observed head, then update the ref without force (compare-and-swap).
4. On a ref conflict or ambiguous write, repeat from step 1, at most 8 attempts in total, without sleeping. After the last attempt, if the re-read ledger contains the request, report it committed; otherwise fail with `cas_exhausted`.

Because operations are recomputed from each re-read state, a publisher that loses the race re-plans against the winner's commit.

### 2.1 Canonical JSON

All hashed and stored JSON uses the canonical encoding:

- Object keys sorted by UTF-8 byte order; no insignificant whitespace; HTML characters and `/` are not escaped.
- Numbers MUST be safe integers (`|n| ≤ 2^53 − 1`, not `-0`), else `noncanonical_number`. Encode other exact quantities as strings.
- Strings MUST be valid Unicode scalar values, else `invalid_unicode`. Duplicate object keys are rejected on parse.
- Nesting depth ≤ 64 and arrays ≤ 16,384 members, else `resource_limit`.

Identity strings (IDs, pool and profile names) are non-empty, at most 256 UTF-8 bytes, and contain no control characters. Run IDs and resource IDs are positive decimal strings.

## 3. Commit line

```json
{"version":6,"id":"q_<sha256>","previous":"q_<sha256>"|null,
 "request":{"id":"request:<sha256>","kind":"<kind>","parameters":{}},
 "actor":{"role":"<role>","repository":"owner/repo","workflow":".github/workflows/x.lock.yml","run_id":"123","run_attempt":1},
 "at":1795099690785,"operations":[]}
```

| Field | Rule |
| --- | --- |
| `version` | MUST be `6`; any other value fails with `unsupported_protocol`. |
| `request.id` | `"request:" + sha256(canonical({actor, kind, parameters}))`. A request ID already in the ledger fails with `request_reused`. |
| `id` | `"q_" + sha256(previous + "\n" + request.id)`, or `"q_" + sha256(request.id)` when `previous` is null. |
| `previous` | The `id` of the preceding line, or `null` on line 1. Otherwise `ledger_invalid`. |
| `actor` | Closed: `role`, `repository`, optional `workflow`, optional `run_id` with `run_attempt` (1–4,096). A worker actor MUST carry `workflow` and its run. |
| `at` | Safe integer milliseconds; read only for Work admission (`admitted_at`) and `WorkCancellation{deadline_exceeded}`. |
| `operations` | 1–256 operations permitted for the request kind. |

Unknown or missing fields anywhere in the line fail with `request_invalid` (or `ledger_invalid` for the commit envelope).

## 4. Roles and actors

Roles are `administrator`, `producer`, `dispatcher`, `worker`, `reconciler`, `projector`, and `observer`. Observers never publish. A publisher builds its actor from its own job: `repository` from the job's repository, `workflow` from the path in `GITHUB_WORKFLOW_REF`, and `run_id`/`run_attempt` from the run. No API call authenticates the actor.

The first commit MAY be published by any non-worker role and sets `state.repository = actor.repository`. Every later commit MUST have the same `actor.repository`, else `actor_unauthorized`. A worker cannot publish the first commit (`actor_unauthorized`).

## 5. Request kinds

| Kind | Parameters (closed) | Permitted operations |
| --- | --- | --- |
| `submit` | `work_ids` (1–256 unique) | `Work` |
| `dispatch_next` | `pool`, `max_claims`, `max_dispatches`, `concurrency`, `profiles` | `Observation`, `Claim` |
| `launch` | `dispatch_id` | `Dispatch`, `Release`, `WorkCancellation` |
| `bind` | `dispatch_id` | `Bound` |
| `finish` | `dispatch_id` | `Completion`, `ClaimCancellation`, `WorkCancellation`, `Work` (continuation only, [section 8.2](#82-continuation-successors)) |
| `release` | `dispatch_id`, `reason` | `Release`, `WorkCancellation` |
| `cancel_work` | `work_ids`, `reason` | `WorkCancellation` |
| `checkpoint` | `prior_tip` | `Checkpoint` |
| `tracker_link` | `operations` (MUST equal the commit's operations) | `TrackerLink`, `TrackerUpdate`, `WorkSteer` |
| `migrate` | `work_ids` | `Work` |

An operation outside its request kind fails with `request_invalid`. `dispatch_next` parameters: `max_claims` and `max_dispatches` 1–256, `concurrency` 1–4,096, `profiles` an object of 1–256 entries `{"<profile>": {"workflow": ".github/workflows/<name>.lock.yml"}}`. Replay uses `profiles` only to record each Dispatch's workflow; it does not enforce the limits. `migrate` commits MUST be published by an `administrator` and MUST form a prefix of the ledger.

## 6. Operations

### 6.1 Fields

Every operation is a closed object. Unknown or missing fields fail with `request_invalid`.

| Kind | Required fields | Optional fields |
| --- | --- | --- |
| `Work` | `kind`, `work_id`, `graph_id`, `node_key`, `pool`, `priority`, `worker_profile`, `payload`, `depends_on` | `subject`, `tracker`, `replacement_of`, `continuation`, `deadline` |
| `Observation` | `kind`, `observation_id`, `resource`, `condition`, `state` | `state_reason`, `merged`, `merge_commit`, `approved_by` |
| `Claim` | `kind`, `work_id`, `claim_id`, `dispatch_id`, `handle` | — |
| `Dispatch` | `kind`, `dispatch_id`, `state`, `run_id`, `revision` | — |
| `Bound` | `kind`, `dispatch_id`, `run_id`, `run_attempt` | — |
| `Completion` | `kind`, `work_id`, `claim_id`, `dispatch_id`, `claim_handle`, `effects` | — |
| `ClaimCancellation` | `kind`, `work_id`, `claim_id`, `reason` | `message` |
| `WorkCancellation` | `kind`, `work_id`, `reason` | `claim_id` |
| `Release` | `kind`, `dispatch_id`, `reason` | — |
| `Checkpoint` | `kind`, `prior_tip`, `state` | — |
| `TrackerLink` | `kind`, `work_id`, `tracker` | `claim_id` |
| `TrackerUpdate` | `kind`, `work_id`, `update_id` | `claim_id` |
| `WorkSteer` | `kind`, `work_id`, `comment_id`, `message` | — |

Field rules:

- `Work.work_id` MUST equal `sha256(canonical({graph_id, node_key}))`, else `work_identity_invalid`. `priority` is 1–5 (1 is dispatched first). `payload` is a JSON object of at most `PAYLOAD_BYTES` canonical bytes (`work_invalid`, `resource_limit`). `replacement_of` is `{"work_id": …}` naming other Work. Optional `deadline` is an integer in `1..DEADLINE_MINUTES_MAX` (minutes after admission).
- `depends_on` holds at most `PREDECESSORS` unique edges: `{"kind":"work","work_id":…}`, `{"kind":"issue","resource":…,"condition":"completed"|"closed"|"approved"}`, or `{"kind":"pull_request","resource":…,"condition":"merged"}` (`dependency_invalid`). The payload plus `continuation` plus `EFFECTS_BYTES` per Work edge MUST fit `ASSIGNMENT_BYTES` (`assignment_limit`).
- `continuation` is `{"route","message","remaining"}`: `route` is `workqueue` or `issue`; `message` is a nonblank string of at most 16,384 UTF-8 bytes (`resource_limit` when longer); `remaining` is an integer 0–15, and `0` for `issue`. Other values fail with `request_invalid`. The continuation is kept beside, never inside, `payload`: the canonical bytes of `payload` plus `continuation` MUST fit `PAYLOAD_BYTES` (`resource_limit`). Oversized values are rejected, never truncated.
- An `approved` edge appears exactly on Work whose `continuation.route` is `issue`, and at most once (`request_invalid`).
- A resource is `{"kind","host","repository","repository_id","resource_id","number"}` with decimal-string IDs. `host` MUST equal the configured GitHub server (`resource_unauthorized`).
- A tracker (`Work.tracker`, `TrackerLink.tracker`) is a resource of kind `issue` or `project_item` (`resource_invalid` otherwise). An `issue` tracker follows the resource rules. A `project_item` tracker is a GitHub Projects card: `number` is the project number and `resource_id` is the project item's node ID, a non-empty string of at most 256 bytes without control characters that is not all digits (`resource_invalid`); `host`, `repository`, and `repository_id` follow the resource rules. Issue and item trackers therefore never share a `resource_id`.
- `TrackerUpdate.update_id` identifies the tracker's last update: the Issue comment ID for an `issue` tracker; for a `project_item` tracker the Status option ID the card was moved to, or `untracked` when the card is gone, archived, or not on the pool's board.
- `Observation.state` is `ready`, `waiting`, `failed`, or `unknown`; `condition` matches the resource kind; `state_reason` is `completed`, `not_planned`, or `reopened`. A `ready` pull request observation requires `merged: true` and `merge_commit`; a `ready` `completed` or `approved` Issue observation requires `state_reason: "completed"` (`observation_invalid`). `approved_by` is the positive decimal account ID of the writer who closed the Issue; it is REQUIRED on a `ready` `approved` observation and forbidden on every other observation (`observation_invalid`).
- `Dispatch.state` MUST be `"started"`. `Bound.run_id` is a decimal string and `run_attempt` 1–4,096.
- `Completion.effects` is an array of objects of at most `EFFECTS_BYTES` canonical bytes.
- `WorkSteer.message` is a nonblank string of at most `STEER_MESSAGE_BYTES` canonical bytes (`request_invalid` when blank, `resource_limit` when longer). Oversized messages are rejected, never truncated. `comment_id` is the ID of the Issue comment that carried the message.
- `ClaimCancellation.message` is the worker's stated reason for not completing the Claim: a nonblank string of at most `CANCELLATION_MESSAGE_BYTES` canonical bytes (`request_invalid` when blank, `resource_limit` when longer). It is untrusted text. Oversized messages are rejected, never truncated; the publisher shortens its text before writing the operation.

### 6.2 Reasons

Reasons are closed enums; any other value fails with `reason_invalid`.

| Operation | Reasons |
| --- | --- |
| `ClaimCancellation` | `worker_failed`, `worker_terminated`, `launch_failed`, `run_terminal`, `run_missing`, `operator` |
| `WorkCancellation` | `attempts_exhausted`, `operator`, `tracker_closed`, `worker_contract_obsolete`, `deadline_exceeded`, `dependency_failed` |
| `Release` | `launch_failed`, `worker_terminated`, `run_terminal`, `run_missing`, `operator` |

### 6.3 Roles

| Operation | Roles |
| --- | --- |
| `Work` | `producer`, `dispatcher`, `administrator`, `worker` |
| `Observation`, `Claim`, `Dispatch` | `dispatcher`, `administrator` |
| `Bound`, `Completion`, `ClaimCancellation` | `worker` |
| `WorkCancellation` | `producer`, `administrator`, `reconciler`; `worker` only in `finish`; `dispatcher` only in `launch` |
| `Release` | `reconciler`, `administrator`; `dispatcher` only with reason `launch_failed` |
| `Checkpoint` | `administrator`, `reconciler` |
| `TrackerLink`, `TrackerUpdate`, `WorkSteer` | `projector` |

A role outside this table fails with `unauthorized_operation`.

## 7. Projection

Replay produces:

| Field | Content |
| --- | --- |
| `repository`, `tip`, `commits` | Queue repository, last commit ID, and commit ordinal (including history folded into a checkpoint) |
| `works` | Work definition plus `state`, `position {commit, operation}`, `attempts`, `admitted_at`, and when applicable `claim_id`, `completion_id`, `effects`, `cancellation_reason`, `cancellation_commit_id`, `tracker`, `tracker_update`, `steering` (`[{comment_id, message}]` in recording order) |
| `claims` | `claim_id`, `work_id`, `dispatch_id`, `handle`, `state` (`open`, `completed`, `cancelled`), `commit_id`, `request_id`, and when applicable `attempt` (the Work's 1-based attempt the Claim was reserved for, `attempts + 1` at reservation; absent on Claims restored from a checkpoint that predates it), `terminal_commit_id`, `cancellation_reason`, `cancellation_message`, `effects`, `tracker_update` |
| `dispatches` | `dispatch_id`, `request_id`, `commit_id`, `pool`, `worker_profile`, `workflow`, `reserved_by` (`{run_id, run_attempt}` of the dispatcher run attempt whose `dispatch_next` reserved it), `state` (`reserved`, `started`, `bound`, `closed`), `launch` (`{run_id, revision}` of the launched run, or null), `run` (`{run_id, run_attempt}` or null), `claims` (a one-element array naming the Dispatch's sole Claim) |
| `observations` | Latest Observation per gate key `canonical({host, repository_id, resource_id, kind, condition})` |
| `requests`, `work_creators` | Committed request IDs and the actor that created each Work |

Work states are `available`, `claimed`, `completed`, and `cancelled`. `position` is the FIFO key: the commit ordinal and operation index where the Work was admitted.

## 8. Transitions

Operations apply in order within a commit; a commit applies atomically or fails as a whole.

| Operation | Precondition (error code) | Effect |
| --- | --- | --- |
| `Work` | If `work_id` exists: no-op. Otherwise graph admission: Work predecessors exist in the same graph and pool or the same commit (`dependency_invalid`), no cycle (`dependency_cycle`), one pool per graph and unique node keys per commit (`graph_invalid`), one Work per tracker (`tracker_binding_conflict`), at most `GRAPH_NODES` Work and gate vertices per graph and `MAX_PENDING_WORK` pending Work per pool (`resource_limit`). | Work `available`, `attempts` 0, `admitted_at = commit.at`. |
| `Observation` | — | Replace the observation of its gate key. |
| `Claim` | Work exists (`work_missing`), is `available` and unowned (`ownership_conflict`); `claim_id` unused (`claim_conflict`); Work profile in request `profiles` (`request_invalid`); an `issue` continuation's `approved` gate has a `ready` observation in the projection at that operation (`approval_required`); `dispatch_id` unused, because a Dispatch carries exactly one Claim (`dispatch_state_conflict`); the actor carries `run_id` and `run_attempt` (`actor_unauthorized`). Replay does not re-plan the selection. Several Claims of one request use distinct Dispatches. | Claim `open`; Work `claimed` with `claim_id`; Dispatch created `reserved` with `claims = [claim_id]`, `workflow = profiles[worker_profile].workflow` and `reserved_by = {actor.run_id, actor.run_attempt}`. |
| `Dispatch` | `state` is `"started"`, `run_id` a canonical positive integer, `revision` a 40- or 64-digit lowercase hex commit (`request_invalid`); Dispatch exists (`dispatch_missing`) and is `reserved` (`dispatch_state_conflict`); `actor.run_id` and `actor.run_attempt` equal `reserved_by` (`actor_unauthorized`), so only the reserving dispatcher attempt records a launch. | Dispatch `started`, `launch = {run_id, revision}`. |
| `Bound` | Dispatch is `started` or `bound` with an open Claim (`dispatch_state_conflict`); `actor.workflow = dispatch.workflow`, `actor.run_id = run_id`, `actor.run_attempt = run_attempt`, and `run_id = dispatch.launch.run_id` (`run_binding_conflict`). If already bound: the same run and attempt is a no-op, the same run with a higher attempt rebinds, anything else fails (`run_binding_conflict`). | Dispatch `bound`, `run` set. |
| `Completion` | Claim exists (`claim_missing`) and is `open` (`claim_ineffective`); `work_id`, `dispatch_id`, `claim_handle` match the Claim and the Dispatch is bound to the actor's workflow, run, and attempt (`claim_scope_invalid`). | Claim and Work `completed`; `effects` stored on both; `work.completion_id` = commit ID; Dispatch `closed`, retaining its `launch` and `run`. |
| `ClaimCancellation` | Claim names the Work (`claim_scope_invalid`). Already `cancelled`: no-op. Otherwise `open` (`claim_ineffective`) and the Work's current Claim (`ownership_conflict`); a worker actor must be the bound run (`claim_scope_invalid`). | Claim `cancelled` with reason and, when the operation carries `message`, `cancellation_message`; Work `available`, `attempts + 1`, `claim_id` removed; its Dispatch `closed`. |
| `WorkCancellation` | Work exists (`work_missing`) and is not `completed` (`work_terminal`). Already `cancelled`: no-op with the same reason, else `work_terminal`. `claimed` Work fails (`ownership_conflict`). A `claim_id` MUST name a cancelled Claim of this Work (`claim_scope_invalid`). `deadline_exceeded` requires `work.deadline` and `commit.at >= work.admitted_at + work.deadline * 60000` (`request_invalid`). `dependency_failed` requires at least one missing or `cancelled` Work predecessor (`request_invalid`). The dispatcher tick publishes both as `reconciler` through `cancel_work`. | Work `cancelled`, `cancellation_reason`, `cancellation_commit_id`. |
| `Release` | Dispatch exists and is not `closed` (`dispatch_state_conflict`). | The Dispatch's open Claim is cancelled with the Release reason (as `ClaimCancellation`); Dispatch `closed`. |
| `Checkpoint` | Only as the sole operation of line 1 (`checkpoint_invalid`). | See [section 14](#14-checkpoint). |
| `TrackerLink` | Work exists; optional Claim belongs to it (`claim_scope_invalid`). The Work has no other tracker and the tracker tracks no other Work (`tracker_binding_conflict`); the same binding is a no-op. | `work.tracker` set. |
| `TrackerUpdate` | Work (and optional Claim) exists; an existing different `tracker_update` fails (`tracker_binding_conflict`); the same value is a no-op. | `tracker_update` set on the Claim, or on the Work without `claim_id`. |
| `WorkSteer` | Work exists (`work_missing`) and is not `completed` or `cancelled` (`work_terminal`). A `comment_id` already in `steering` is a no-op. The Work holds fewer than `STEER_MESSAGES` messages (`resource_limit`). | `{comment_id, message}` appended to `work.steering`. |

### 8.1 Attempts rule

Replay never cancels Work on its own. Whenever a publisher cancels a Claim (`finish` with a failed outcome, `release`, or a failed `launch`), it MUST append `WorkCancellation{reason: "attempts_exhausted", claim_id}` to the same commit, after the cancelling operation, for each affected Work whose `attempts + 1 >= max_attempts`. `max_attempts` comes from the pool configuration at publish time (default 3). Every cancelled Claim therefore consumes one attempt, and Work settles after at most `max_attempts` Claims.

### 8.2 Continuation successors

A `finish` commit MAY admit the continuation successor of a Claim it completes. The `Work` operation MUST immediately follow that Claim's `Completion` of the commit's Dispatch in the same commit, and MUST equal the successor derived from the completed parent:

- `node_key` is `"continuation:" + parent.work_id` and `work_id` is `sha256(canonical({graph_id, node_key}))` in the parent's graph;
- `graph_id`, `pool`, `priority`, `worker_profile`, `payload`, `subject` (when present), and `deadline` (when present) are copied from the parent; `tracker` and `replacement_of` are absent;
- `depends_on` is `[{"kind":"work","work_id":parent.work_id}]` for `workqueue`, followed by exactly one `{"kind":"issue","resource":…,"condition":"approved"}` edge for `issue`;
- `continuation` is present, and when the parent itself carries a `workqueue` continuation its `remaining` is strictly smaller than the parent's.

An unpaired, duplicate, pre-existing, foreign-parent, or capability-widening successor fails with `request_invalid`. The successor is admitted immediately after its Completion, against the projection that already counts the parent as completed, so a pool at its pending ceiling can replace one completed Work with one successor; normal graph admission codes still apply. Two successors MUST NOT share an approval Issue (`issue_binding_conflict`). `submit` and `migrate` commits cannot carry `continuation` (`request_invalid`), and therefore no `approved` edge.

An `approved` gate is distinct from `completed`: its gate key includes the condition, so an observation of the same Issue under another condition never satisfies it. The dispatcher publishes a `ready` `approved` observation only when the Issue was closed as completed by a GitHub `User` with `write`, `maintain`, or `admin` permission, and only in the same `dispatch_next` commit that claims the pinned successor.

Compatibility: a reader that predates this section rejects a `finish` commit carrying `Work`. Every reader of a shared ledger (workers, dispatchers, maintenance, and the operator CLI) MUST be upgraded before any workflow enables a `request_continuation` route. Ledgers without these fields replay identically.

### 8.3 Steering

`WorkSteer` records a maintainer instruction posted as a comment on the Work's tracking Issue. The projector publishes it only for a comment by a GitHub `User` with `write`, `maintain`, or `admin` permission. The worker assignment copies `steering` beside the payload, so it reaches the next Claim of the Work; an already running worker keeps its immutable snapshot. Continuation successors do not inherit steering. Steering never changes ownership, eligibility, or attempts.

Compatibility: a reader that predates this section rejects a `tracker_link` commit carrying `WorkSteer`. Every reader of a shared ledger (workers, dispatchers, maintenance, and the operator CLI) MUST be upgraded before the projector records the first steering message. Ledgers without these fields replay identically.

## 9. Configuration

The compiler emits `GH_AW_WORK_QUEUE_POLICY` (chunked when large) to every queue job:

```json
{"version":6,"pending_limit":30,"issues":{"label":"work","title_prefix":"[WQ]"},
 "effect_scope":"owner/repo","workers":["reviewer","worker"],
 "pools":{"default":{"concurrency":3,"max_attempts":3},"board":{"concurrency":1,"max_attempts":3,"mode":"project","deadline":4320}}}
```

The object is closed. `pending_limit` 1–4,096; `effect_scope` is `owner/repo`; `workers` lists 1–256 approved worker workflow IDs, sorted and unique, each with a workflow path `.github/workflows/<id>.lock.yml` of at most 256 bytes; per pool `concurrency` 1–4,096, `max_attempts` 1–16, optional `mode`, which is present only as `"project"` (absent means issue mode, [section 16](#16-tracker-projection)), and optional `deadline` (integer minutes in `1..DEADLINE_MINUTES_MAX`). Every pool routes to every worker: worker profile `<id>` runs `.github/workflows/<id>.lock.yml` and its effects stay within the shared `effect_scope`. `issues` is `false` or `{label, title_prefix, orphaned_after_days?}`. Invalid environments fail with `policy_invalid`. The environment is derived from `.github/workflows/aw.json` `work_queue` and the workflows declaring `tools.work-queue.worker: true`; see [repository scheduling settings](/gh-aw/reference/work-queue/#repository-scheduling-settings).

The optional boolean `prune_claim_branches` defaults to `false`. When enabled, maintenance MAY remove same-repository Claim branches before checkpointing drops the completed Claims. It MUST retain the uncheckpointed cleanup receipts and defer the checkpoint when a bounded cleanup batch is incomplete or fails, so a later maintenance run can retry. Deletion MUST match the Claim namespace, recorded adapter branch prefix and ref, and be conditional on the recorded commit still being the branch tip.

## 10. Submission

If a worker declares `tools.work-queue.allow-submit: false`, its MCP server MUST omit `work_queue_submit` and trusted ingestion MUST reject its `submit` intents. Omission of the setting preserves child submission.

A producer, dispatcher, administrator, or worker publishes `submit` with `work_ids` and the new `Work` operations. Existing Work IDs are omitted from the operations; when every ID exists, nothing is committed. Before publishing, the publisher MUST check that the pool's `available` plus `claimed` Work, plus the new Work, does not exceed `pending_limit` (`work_queue_pending_limit`).

Staged agent submissions default `graph_id` to the canonical payload digest, `node_key` to `root`, `pool` to `default`, `priority` to 3, and `worker_profile` to the first approved worker ID, and stamp the pool's configured `deadline` when present; a profile the pool does not route to fails with `work_queue_profile_not_approved`. A worker MAY submit child Work only while its bound Claim is open; omitted graph, pool, priority, and same-pool profile are inherited from the Claim's Work. Issue and pull request references without numeric IDs are resolved before publication (`external_admission_unverified` on failure).

### 10.1 Producer backoff

A scheduled producer MAY be compiled with `tools.work-queue.backoff-size` (`S`, 1–4,096) and optional `backoff-step` (`T`, 1–4,096). Scheduled producers are scheduled workers (the compiler-owned `work_queue_schedule` job) and dispatchers triggered by `on.schedule`. The workflow MUST have exactly one `on.schedule` entry, and it MUST be a fuzzy schedule. The compiler emits `GH_AW_WORK_QUEUE_BACKOFF`:

```json
{"size":10,"step":5,"schedules":["23 4 */2 * *","23 4 */4 * *","23 4 */8 * *"]}
```

`schedules[i]` is the authored schedule with its interval doubled `i + 1` times, each time rounded up to the next interval the schedule syntax expresses and at most 12 months, scattered with the authored schedule's seed to the form `minute hour day month *`. The object is closed, `step` is optional, and `schedules` holds 1–16 entries. An invalid value fails with `backoff_invalid`.

On a `schedule` event, `pending` is the number of Work in state `available` or `claimed` whose creating actor has this run's workflow path and repository. The level `L` is 0 when `pending < S`; otherwise it is `min(1 + floor((pending − S) / T), len(schedules))`, or 1 without `T`. At level 0 the run submits. At level `L ≥ 1` the run submits only when `schedules[L − 1]` has a fire time `t` with `previous < t ≤ current`, where `current` is this run's `created_at` and `previous` is the `created_at` of the workflow's preceding `schedule` run, both as recorded by the GitHub Actions API. Without a preceding scheduled run, the run submits. A scheduled worker that does not submit publishes nothing. A scheduled dispatcher that does not submit is not activated (`pre_activation` step `check_work_queue_backoff`).

The gate fails open: when the queue or the run history cannot be read, the run submits. It never applies to other events and never writes the ledger. Replay, transitions, and dispatcher scheduling ignore it. Consecutive scheduled runs cover adjacent windows, so each fire time of a schedule is seen by exactly one run. `schedules` are evaluated in UTC even when the `on.schedule` entry sets a `timezone`; because the windows are adjacent, this changes only which run sees a fire time, not how often runs submit. A rerun evaluates the same window against the `pending` count at the time of the rerun, so a rerun of a run that did not submit submits once `pending` has dropped below the threshold or the level has fallen; no decision is stored.

## 11. Scheduling and launch

### 11.1 Eligibility and order

For `dispatch_next` with parameters `P`, Work is eligible when it is in pool `P.pool`, `available`, routed to a profile in `P.profiles`, and every dependency is satisfied: a Work predecessor is `completed`, and an Issue or pull request edge has an observation of its gate key with state `ready`. Cancelled or missing predecessors never satisfy an edge.

Eligible Work is ordered by `priority` ascending, then `position` (commit ordinal, then operation index) ascending. The planner walks that order and, for each Work:

1. stops with `capacity_blocked` when the pool's non-closed Dispatches reach `P.concurrency`;
2. stops with `claim_budget_reached` when `min(P.max_claims, P.max_dispatches)` Claims are planned;
3. otherwise plans one Claim in its own Dispatch.

Planning is pure. Identities are derived from `seed = sha256(request.id + "\n" + work_id)`: `claim_id = "c_" + seed + "_1"`, `dispatch_id = "d_" + seed + "_1"`, `handle = "h1"`. Plan reasons are `no_work`, `no_eligible_work`, `capacity_blocked`, `claim_budget_reached`, and `prefix_complete`. The shared fixture `specs/work-queue/fixtures/selection.json` fixes the expected decisions.

### 11.2 Dispatcher

A scheduled pool dispatcher tick executes a two-state machine: `gc` followed by `dispatch`. In `gc`, the tick cancels the pool's `available` Work that is past its deadline (`deadline_exceeded`) and then `available` Work with a cancelled Work predecessor (`dependency_failed`, transitively), publishing `cancel_work` commits as `reconciler` in batches of at most `OPERATIONS_PER_COMMIT`; `claimed` Work is never collected, and a `gc` failure logs a warning without blocking `dispatch`. In `dispatch`, the dispatcher copies `concurrency` from the configuration into the `dispatch_next` parameters, with the `workflow` of each pool profile whose workflow is in its compiled `safe-outputs.dispatch-workflow` allowlist (a `work_queue_workflows` name that is also in `workflows`, with its compiled file extension). Profiles outside the allowlist are omitted, so the scheduler never grants them Claims; when no profile remains the request is blocked with `work_queue_worker_not_allowlisted` and nothing is committed. Before planning it MAY refresh observations of unresolved external edges of the pool's available Work whose Work predecessors completed, at most `min(128, 256 − max_claims)` edges; read failures leave edges unsatisfied. The commit carries the changed `Observation` operations followed by the planned `Claim` operations, re-planned on every compare-and-swap retry.

### 11.3 Launch

For each new `reserved` Dispatch the dispatcher re-checks `dispatch.workflow` against the same allowlist (a workflow outside it is never requested and its launch is `launch_failed` with reason `not_allowlisted`), then sends exactly one `workflow_dispatch` request for `dispatch.workflow` at its configured `target-ref` with `return_run_details: true` and input:

```text
work_queue_assignment = {"version":6,"dispatch_id":"d_…"}
```

It reads back the run named by the response's `workflow_run_id` and verifies it is that run of this repository, of `dispatch.workflow`, with event `workflow_dispatch` and a full commit `head_sha`. A just-created run may not be visible to the Actions API yet: when that read returns HTTP 404, the dispatcher MAY repeat the same read of the same run ID at most twice, waiting 1 s before the first repetition and 2 s before the second. Any other read failure, a run that is readable but fails verification, or a third 404 ends the read. The waits pace these HTTP reads only; they add no timestamp, deadline, ledger backoff, wire field or worker-side wait. It then publishes a `launch` commit: `[Dispatch{state:"started", run_id, revision: head_sha}]` for that verified run, or `[Release{reason:"launch_failed"}]` plus the attempts rule after any failure, including a response without a run ID or a run that cannot be read or verified (receipt reason `unverified`). If the Dispatch is no longer `reserved` when the launch commit is planned, nothing is committed. The dispatcher MUST NOT discover other runs, poll for a run's state or completion, or resend the `workflow_dispatch` request. If the launch commit cannot be published, the Dispatch stays `reserved`, no run can bind it, and maintenance resolves it.

### 11.4 Control receipt

Trusted controls set the step output `work_queue_requests`:

```json
{"version":6,"success":true,"status":"committed",
 "receipts":[{"intent_id":"…","request_id":"request:…","commit_id":"q_…","status":"committed","dispatches":1,
   "launches":[{"dispatch_id":"d_…","state":"started"}]}],
 "remaining_dispatches":0,"summary":"…"}
```

A receipt is `committed` or `blocked` (with `reason`). A launch is `started` or `launch_failed` (with `reason`). The controls step MUST fail when any receipt is `blocked` or a dispatcher staged no intents, and MUST NOT fail for `launch_failed`, because that Work is back in the pool. A dispatcher MAY explicitly end a tick with `work_queue_idle`. Its `idle` marker MUST have empty parameters, no Claim handle and no other intents or errors. It produces no receipts, ledger writes or launches.

## 12. Worker lifecycle

### 12.1 Bind and snapshot

The worker's activation step reads the ledger once as `worker` (a version 3, 4, or 5 head fails with `unsupported_protocol`) and finds `dispatch_id` (`work_queue_assignment_unknown` if absent). A Dispatch that is still `reserved` has no recorded launch, so the run fails at once with `work_queue_launch_unverified`; it never waits or re-reads for the dispatcher's launch commit. If the Dispatch has an open Claim, the run MUST prove launch provenance before it binds or receives any Claim data: `dispatch.launch.run_id` equals this run, the run read from the Actions API is that run of this repository, of `dispatch.workflow`, with event `workflow_dispatch` and `head_sha = dispatch.launch.revision`, and the job's checked-out `GITHUB_SHA` equals that revision. Any missing or mismatched evidence fails with `work_queue_launch_unverified`; a failed run read fails the step. Either way nothing is bound and no snapshot is written. With provenance, it publishes `bind` with `[Bound{dispatch_id, run_id, run_attempt}]` for its own run; when the Dispatch is already bound to this attempt it publishes nothing. A re-run attempt rebinds the Dispatch.

The dispatcher commits the launch right after its POST, normally seconds before a worker reaches activation. A worker that activates before that commit lands fails. Its conclusion job releases the Dispatch when the launch has landed by then ([section 12.5](#125-termination)); otherwise maintenance releases it, judging the completed worker run once the launch lands or the ended dispatcher attempt if it never does. Either way one attempt is consumed.

If no Claim is open, the step sets output `work_queue_assignment_settled=true`; the agent and safe-output jobs MUST then be skipped.

The snapshot `/tmp/gh-aw/work-queue.snapshot.json` is:

```json
{"version":6,"sha":"<git sha>","transactionLog":"<jsonl>","origin":{"role":"worker"},"role":"worker",
 "worker":{"dispatch_id":"d_…","claims":[{"handle":"h1","claim_id":"c_…","work_id":"…","work":{},
   "result_refs":[{"work_id":"…","result_commit_id":"q_…","descriptor":[]}],
   "continuation":{"route":"workqueue","message":"…","remaining":0},
   "steering":[{"comment_id":"…","message":"…"}]}]}}
```

`worker.claims` holds exactly one member; readers MUST reject a snapshot with zero or several members (`claim_scope_invalid`) before selecting it. `work` is the Work payload. `result_refs` list the Work predecessors, with the commit that completed each and its recorded `effects` as `descriptor`. `continuation` is present only for a continuation successor; it is untrusted remaining-work context, and the worker still finishes its own Claim explicitly. `steering` is present only when maintainers steered the Work ([section 8.3](#83-steering)); the worker presents each entry as `steer: <message>`. `worker` is `null` for other roles and for a settled worker.

### 12.2 Finish intents

The agent stages one line for its Claim in `work-queue.finish.jsonl`; `claim_handle` MAY be omitted and otherwise MUST equal the member's handle:

```json
{"version":6,"claim_handle":"h1","outcome":"completed"}
```

`outcome` is `completed` or `failed`. A missing intent means `failed`; conflicting outcomes are invalid, and an invalid file fails the Claim.

### 12.3 Effects

A Claim-scoped safe output MAY be applied only when its Claim is `open`, its Dispatch is `bound` to the current run and attempt, the Claim's finish intent is `completed`, and every target repository equals the profile's `effect_scope`. Otherwise it MUST be rejected (`E004`, `work_queue_effect_scope_denied`) or suppressed. Each applied effect appends `{"claim_handle","kind","resource"}` to `/tmp/gh-aw/work-queue.effects.jsonl`. Each configured prepared or script Claim adapter compiles to exactly one isolated, read-only preparation job (`work_queue_prepare_<name>_0`), whose artifact the trusted job downloads by its exact artifact ID; it prepares the sole member or stays inactive.

### 12.4 Finish

After safe outputs are processed, the worker publishes one `finish` commit for its Dispatch. If its Claim is open:

- `completed`: `Completion` with that handle's effects, or `[]` with a warning when they exceed `EFFECTS_BYTES`;
- `completed` with an accepted continuation request: that `Completion` immediately followed by its successor `Work` ([section 8.2](#82-continuation-successors)); if the successor cannot be admitted the finish fails and never falls back to a bare `Completion`;
- otherwise: `ClaimCancellation{reason:"worker_failed"}` plus the attempts rule. When threat detection passed or was not required, and the run's Claim-scoped outputs include a `noop`, `report_incomplete`, `report_missing_tool`, or `report_missing_data` item, the operation carries the text of the last such item (`noop.message`, otherwise `reason`) as `message`, with whitespace runs collapsed to one space and the text shortened to fit `CANCELLATION_MESSAGE_BYTES`. When that last item has no text, the operation carries no `message`.

The step output `work_queue_outcome` is `completed` when the Dispatch's Claim is completed, else `failed`. Effects are applied before the commit; if the job stops in between, the Claim is later released and the next attempt MAY repeat the effects (at-least-once).

### 12.5 Termination

The worker's conclusion job reads the ledger as `reconciler`. If the run's Dispatch is not `closed`, has an open Claim, and is `started` with `launch.run_id` equal to this run or bound to this run, it publishes `release` with `[Release{reason:"worker_terminated"}]` plus the attempts rule. A `reserved` Dispatch names no launched run, so no worker run may release it.

## 13. Maintenance

Scheduled maintenance (role `reconciler`) MUST:

1. Convert a version 3 or version 5 head ([section 15](#15-conversion-from-versions-3-and-5)).
2. For each non-closed Dispatch with an open Claim:
   - `bound` or `started`: read the bound run (`run`) or the launched run (`launch.run_id`). `status: "completed"` → `Release{run_terminal}`; HTTP 404 → `Release{run_missing}`; otherwise leave it.
   - `reserved`: the launch outcome is unrecorded, and only the dispatcher run attempt in `reserved_by` can record it ([section 8](#8-transitions)). Read that attempt (`GET /repos/{owner}/{repo}/actions/runs/{run_id}/attempts/{run_attempt}`). Not `completed` → leave it, because the attempt may still launch; `status: "completed"` → `Release{run_terminal}`; HTTP 404 → `Release{run_missing}`. Once that attempt has ended, no launch can be recorded, and any run it POSTed finds no recorded launch at activation and can never bind the Dispatch. No clock, run listing, or run title is read.
   Each release is one `release` commit with the attempts rule, planned only while the latest head still shows the judged state, `run` and `launch` with an open Claim; a stale observation commits nothing. A read error skips that Dispatch with a warning.
3. Write a checkpoint when the ledger has more than `CHECKPOINT_AFTER_LINES` lines.
4. Run the Issue projection.

Only conversion and checkpoint failures fail maintenance. A run released while still queued later finds no open Claim at bind and exits as settled.

## 14. Checkpoint

A checkpoint replaces the file content with one root line (`previous: null`) whose request is `checkpoint {prior_tip}` and whose only operation is `Checkpoint{prior_tip, state}`. The Git commit's parent is the previous head, so the folded history stays reachable. `state` has the canonical projection fields `repository`, `tip` (equal to `prior_tip`), `commits`, `works`, `claims`, `dispatches`, `observations`, `requests` (sorted), and `work_creators`, but it carries only what a later valid commit can still read. Its size depends on the live set and the request window, not on how many Work have ever been submitted.

The builder MUST fold the projection as follows:

1. **Work.** Keep every `available` and `claimed` Work, and each Work named by one of their `work` dependencies, because its completion and effects feed `result_refs`. Also keep a `completed` or `cancelled` Work that has a `tracker` but no `tracker_update`, because the projector's terminal `TrackerUpdate` still names it. Drop every other terminal Work. A kept terminal Work can name a dropped predecessor, since nothing reads it again.
2. **Claims and Dispatches.** Keep every Claim of a kept Work and the Dispatch whose sole Claim it is. Drop the rest. A dropped Work is terminal, so its Claims are settled and their Dispatches closed.
3. **`work_creators`.** Keep the entries of kept Work.
4. **`observations`.** Keep the Observation of each external gate (`issue` or `pull_request` edge) of a kept Work. Observations are read only through a Work's gate edges, by eligibility and by the approval check on `Claim`. A later Work naming a dropped gate is `external_unobserved` until a dispatcher observes it again, the same as a gate that was never observed.
5. **`requests`.** Keep only the request IDs committed in the log being folded: its lines from line 1, including a previous checkpoint's own request, but not the `requests` that checkpoint inherited. Cap them at the most recent `RETAINED_REQUESTS` by log order. Every request therefore stays deduplicated (`request_reused`) for the rest of its own checkpoint interval and the whole next one, or for 4096 commits when an interval is longer. That outlasts a publisher's bounded compare-and-swap retry loop. An older retry is no longer recognized. A committed request whose commit was folded stays known to `committedRequest` (returning `null`) only while it is inside the window.

A dropped Work ID is unknown to later commits. Resubmitting the same graph and node creates new Work, which runs again. Submitting Work that depends on a dropped Work fails with `dependency_invalid`, like any missing predecessor. `WorkCancellation`, `TrackerLink`, `TrackerUpdate`, and `WorkSteer` naming a dropped Work fail with `work_missing`. The one-Work-per-tracker and one-successor-per-approval-Issue rules hold among retained Work. Graph vertex counts and the one-pool-per-graph rule also count only retained Work. Inspect folded records in the checkpoint commit's Git parent.

Restoring a checkpoint MUST validate every record and cross-reference (`checkpoint_invalid`): every Work record carries its optional `deadline` (when set) and requires `admitted_at` (safe integer milliseconds), open Claims and `claimed` Work agree, completed Work carries its completion and effects, cancelled Work carries its reason, every Dispatch carries a closed `reserved_by {run_id, run_attempt}`, only bound or closed Dispatches carry a run, every Dispatch's `claims` holds exactly one Claim whose `dispatch_id` names it back (so no second Claim may point at a Dispatch), its pool and profile match that Claim's Work, a Dispatch is non-closed exactly when its Claim is open, and every Work has a creator. Every Claim must name a present Work. Every `work` predecessor of a non-terminal Work must be present. `requests` must be unique and must hold at most `RETAINED_REQUESTS` IDs. Restore is strict about missing records that are read and permissive about extra terminal records: a checkpoint that keeps an unneeded terminal Work is valid. A grouped Dispatch is rejected, never split or truncated. Work `continuation` and observation `approved_by` are validated with the same rules as their operations. A Work's `steering` holds 1–`STEER_MESSAGES` closed `{comment_id, message}` entries with distinct `comment_id`s (`checkpoint_invalid`), each message validated like its `WorkSteer` operation. A Claim's `cancellation_message` is validated like its `ClaimCancellation` operation's `message`. A Claim's `attempt`, when present, is a positive integer. Replay continues with the following lines; the checkpoint's own request ID joins `requests` and `commits` increases by one.

## 15. Conversion from versions 3 and 5

A job with role `dispatcher`, `producer`, `administrator`, or `reconciler` that reads a version 3 or version 5 head MUST convert it to version 6 before any other publication; other roles fail with `unsupported_protocol`. Version 5 conversion can be blocked while old ownership settles.

### 15.1 Version 5 to version 6

1. Replay the version 5 ledger in full (accepting `version: 5` commits and version 5 checkpoints without `admitted_at`).
2. If any Work is `claimed`, Claim is `open`, or Dispatch is not `closed`, fail with `unsupported_protocol` without writing. Stop new version 5 dispatches and let version 5 workers finish, or use version 5 maintenance to settle abandoned ownership, before retrying. Version 6 workers cannot finish version 5 Claims.
3. Preserve the entire replayed projection, including terminal Work, settled Claims, closed Dispatches, unused Observations and creators. This conversion checkpoint does not apply the ordinary checkpoint record-pruning rules. Set `admitted_at` on every Work record to the conversion time `at`, and set `deadline = CONVERSION_DEADLINE_MINUTES` (4,320 minutes / 3 days) on every `available` Work.
4. Retain up to `RETAINED_REQUESTS` request IDs: first the most recent version 5 log lines, including a prior checkpoint's own request, then inherited checkpoint IDs in canonical ID order to fill remaining slots. Inherited IDs have no recorded recency order. The new checkpoint's own request is added on replay, outside the snapshot limit. If the complete conversion checkpoint exceeds the ledger byte bound, conversion fails without writing; do not silently discard records.
5. Write one version 6 `Checkpoint` commit by an `administrator` actor whose Git parent is the version 5 head, retrying on compare-and-swap conflicts like any publication. Recheck ownership and limits against each new head.

To drain a version 5 queue, pause new producers and dispatch scheduling without cancelling dispatchers that have already reserved Work. Let in-flight version 5 dispatchers record their launch outcomes and version 5 workers finish. Run maintenance from a version 5 revision to release abandoned ownership; version 6 maintenance cannot release it because conversion runs first. Once all Claims are settled and Dispatches closed, stop the remaining version 5 writers and retry conversion with a version 6 writer. Resume scheduling only on the version 6 revision. The compare-and-swap protects against a concurrent version 5 write, but pausing old writers prevents the drain from continually acquiring new ownership.

### 15.2 Version 3 to version 6

Only the converter reads version 3 fields.

1. If line 1 is a version 3 `Checkpoint` (root commit, sole operation), start from its Work map with each Work's state and delivery status; otherwise start empty and replay from line 1, which MUST be the version 3 genesis (`previous: null`).
2. Apply the remaining version 3 lines in order. Each line MUST parse as a version 3 commit whose `previous` is the prior line's `id`. `Work` adds Work, `Claim` marks it claimed, `ClaimCancellation` returns claimed Work to available, `Completion` completes it (or returns it when the version 3 Completion kept the Work open) with delivery pending, `Result` verifies delivery (or reopens kept-open Work), a version 3 delivery failure fails it, `WorkCancellation` cancels the Work, `WorkPriority` sets its effective priority, and a version 3 Issue link records its Issue. Available Work is carried regardless of any version 3 deadline and receives the `CONVERSION_DEADLINE_MINUTES` (3-day) conversion deadline.
3. Abort with `ledger_invalid`, without writing, when a line is unreadable or not a version 3 commit, breaks the `previous` chain, carries a `Checkpoint` after line 1, or names unknown Work in an event. The converter never replaces a version 3 log it cannot replay completely.
4. Keep `available` Work, sorted by version 3 position. Skip, with a warning each, Work whose pool or worker profile is not configured, Work that is invalid as version 6 `Work`, and claimed Work (its version 3 run cannot finish into the version 6 log).
5. Resolve Work predecessors that are not carried. A predecessor completed with a verified version 3 `Result` satisfies the edge: the edge is removed from `depends_on` with a warning, and the version 3 Result is not forwarded as a result reference. Any other predecessor (completed without a verified Result, failed delivery, cancelled, claimed, or skipped) can never complete in version 6; its dependent is skipped with a warning, transitively. Edges to carried Work are kept.
6. Map each to a version 6 `Work` operation with `work_id`, `graph_id`, `node_key`, `pool`, `priority` (the version 3 effective priority when present), `worker_profile`, `payload`, `depends_on`, `deadline: CONVERSION_DEADLINE_MINUTES`, and optional `subject`, `tracker` (the version 3 linked Issue), and `replacement_of`. Any version 3 deadline is replaced by the 3-day conversion deadline (warning).
7. Write `migrate` commits by an `administrator` actor, at most `OPERATIONS_PER_COMMIT` operations each and the first with `previous: null`, as the new file content (empty when no Work is pending). The Git parent is the version 3 head. Retry on compare-and-swap conflicts like any publication.

Claims, Dispatches, completed and cancelled Work, and request history of version 3 are not carried.

A version 4 ledger is not converted. Every role, the converter included, fails with `unsupported_protocol` on a version 4 head until an operator archives the queue branch and deletes it; producers then resubmit their pending Work into a new version 6 ledger.
A version 5 ledger written before `fairness_key` and `per_account_limit` were removed is not converted either. Its `Work` operations, Checkpoint Work records and `dispatch_next` requests fail replay with `request_invalid` or `checkpoint_invalid` until an operator resets the queue. A reset discards pending Work; producers are not required to resubmit it, so the operator restages what must survive. Every queue writer MUST be paused and running the new revision before the reset, or an old-revision run can write old-format records into the new ledger.

## 16. Tracker projection

A `projector` publishes best-effort `tracker_link` commits, each carrying the operations of one tracker mutation. Both modes track Work with Issues when `issues` is configured; project mode, which implies `issues`, labels a pool's task Issues for a GitHub Project in place of a board Issue. Projection failures MUST NOT fail the calling job.

### 16.1 Issue mode

When `issues` is configured, per run the projector handles at most 50 Work of the configured pools in FIFO order. It skips Work tracked by a `project_item`:

- `available` or `claimed` Work without `tracker`: create an Issue titled with `title_prefix` and labelled `label`, or adopt an open labelled Issue that the projector's principal authored and that carries the Work's marker, then publish `TrackerLink`.
- A claimed Work whose open Claim has no `tracker_update` and whose Dispatch is `bound`: comment and publish `TrackerUpdate{claim_id}` with the comment ID.
- `completed` or `cancelled` Work without `tracker_update`: comment, close the Issue if open (reason `completed` or `not_planned`), and publish `TrackerUpdate` with the comment ID.
- An open labelled Issue that the projector's principal authored and whose marked Work is absent from the ledger: comment and close it with reason `not_planned`.

The projector's principal is the account of its token (GraphQL `viewer.databaseId`); markers are editable text, so an Issue or comment by any other account MUST NOT be adopted, reused, or closed for its marker. If the principal cannot be verified, nothing is reused. The projector writes only Issues of its own repository: Work whose `tracker.repository_id` differs is skipped without counting toward the 50, and a tracking Issue's live `id` must equal its `resource_id`.

Where an Issue carries a native status, the projector SHOULD keep each task Issue it created in the status category of its Work: `planned` for `available`, `started` for `claimed`, `completed` for `completed`, and `not_planned` for `cancelled`. A status of the right category is left unchanged. Status writes are not recorded in the ledger.

A task Issue the projector created lists each cancelled Claim of its Work with its reason, its worker run, and its `cancellation_message` when recorded, in `attempt` order.

Comments carry `<!-- gh-aw-work-queue:<work_id>:<state> -->` markers and are not repeated when the marker is among the principal's recent comments. Closing the tracking Issue of `available` Work publishes `cancel_work` with `[WorkCancellation{reason:"tracker_closed"}]`; closing one of `claimed` Work publishes `release` with `[Release{reason:"operator"}, WorkCancellation{reason:"tracker_closed", claim_id}]`; terminal Work is unchanged. A comment on a tracking Issue by a writer publishes `tracker_link` with `[WorkSteer]` ([section 8.3](#83-steering)).

### 16.2 Project mode

A project-mode pool's task Issues carry a second label, `<label>:<pool>` (at most 50 characters), so a GitHub Project can add them by label and follow their native statuses. The projector adds the pool label to each open task Issue it created that lacks it, and to the task Issue it closes. A project-mode pool has no board Issue; the projector closes an open board Issue of the pool. The projector does not write `project_item` trackers; Work that a ledger tracks by one is not projected.

## 17. Limits

| Constant | Value | Bound |
| --- | --- | --- |
| `PAYLOAD_BYTES` | 16384 | Canonical bytes of one Work payload plus its `continuation` |
| `OPERATIONS_PER_COMMIT` | 256 | Operations per commit |
| `GRAPH_NODES` | 4096 | Work and external gate vertices per graph |
| `PREDECESSORS` | 64 | Dependencies per Work |
| `ASSIGNMENT_BYTES` | 49152 | Payload, continuation, and predecessor effects per Claim |
| `EFFECTS_BYTES` | 4096 | Canonical bytes of one Completion's effects |
| `LEDGER_BYTES` | 67108864 | Ledger file size |
| `CHECKPOINT_AFTER_LINES` | 512 | Lines before maintenance checkpoints |
| `MAX_PENDING_WORK` | 4096 | Pending Work per pool in replay; upper bound of `pending_limit` |
| `RETAINED_REQUESTS` | 4096 | Request IDs a checkpoint keeps (the deduplication window) |
| `STEER_MESSAGE_BYTES` | 1024 | Canonical bytes of one steering message |
| `STEER_MESSAGES` | 8 | Steering messages per Work |
| `CANCELLATION_MESSAGE_BYTES` | 1024 | Canonical bytes of one Claim cancellation message |
| `DEADLINE_MINUTES_MAX` | 525600 | Maximum optional Work `deadline` in minutes (365 days) |
| `CONVERSION_DEADLINE_MINUTES` | 4320 | Default Work `deadline` stamped during v3 and v5 conversion (3 days) |

These are protocol constants, not configuration. Publication makes at most 8 compare-and-swap attempts.

## 18. Error codes

| Code | Meaning |
| --- | --- |
| `unsupported_protocol` | A line or head is not version 6 |
| `ledger_invalid` | Malformed envelope, chain, identity, or log framing |
| `request_invalid` | Unknown field, kind, or operation outside its request kind |
| `request_reused` | Request ID already committed in the ledger or inside the checkpoint's request window ([section 14](#14-checkpoint)) |
| `actor_unauthorized` | Worker genesis, foreign repository, a Claim by an actor without a run, or a launch recorded by another attempt than `reserved_by` |
| `unauthorized_operation` | Role not permitted for the operation |
| `reason_invalid` | Reason outside its enum |
| `work_identity_invalid`, `work_invalid`, `dependency_invalid`, `dependency_cycle`, `graph_invalid` | Work admission failures |
| `resource_invalid`, `resource_unauthorized`, `observation_invalid` | Resource or observation shape |
| `resource_limit`, `assignment_limit` | Size bounds |
| `work_missing`, `claim_missing`, `dispatch_missing` | Unknown referenced record |
| `ownership_conflict`, `claim_conflict` | Work owned by another Claim or duplicate Claim identity |
| `dispatch_state_conflict` | Dispatch in the wrong state |
| `run_binding_conflict` | Bind from another workflow, run, or older attempt |
| `claim_ineffective`, `claim_scope_invalid` | Settling a non-open Claim or a Claim outside the bound run |
| `work_terminal` | Cancelling completed Work, re-cancelling with another reason, or steering terminal Work |
| `issue_binding_conflict` | A second successor pinned to one approval Issue |
| `tracker_binding_conflict` | Changing an immutable tracker binding or tracker update, or a second Work for one tracker |
| `approval_required` | Claiming an `issue` continuation before its `approved` gate is ready |
| `checkpoint_invalid` | Misplaced or inconsistent checkpoint |
| `noncanonical_number`, `invalid_unicode`, `codec_invalid` | Canonical JSON violations |
| `cas_exhausted` | Head changed on every publication attempt |
| `policy_invalid` | Invalid compiled configuration |
| `backoff_invalid` | Invalid compiled producer backoff ([section 10.1](#101-producer-backoff)) |

## 19. Conformance

An implementation MUST produce the recorded results for the shared fixtures in [`specs/work-queue/fixtures`](https://github.com/github/gh-aw/tree/main/specs/work-queue/fixtures); `pkg/workqueue` checks them in its Go tests:

| Fixture | Contract |
| --- | --- |
| `canonical.json`, `canonical-typed.json` | Canonical JSON encoding and typed-number rejection |
| `identity-validation.json` | Identity byte and decimal-string bounds |
| `reason-validation.json` | Closed reason enums per operation |
| `selection.json` | Priority-then-FIFO scheduling decisions |
| `canonical-prefix.json` | Every ledger prefix: projection summary, rejection code, and next plan; the `continuation`, `steering`, and `deadline` ledgers add accepted and rejected handoffs, steering, deadlines, failed-dependency cancellations, assignments, and checkpoint restoration |

`actions/setup/js/work_queue_conformance_fixtures.json` adds codec and replay cases consumed by the `pkg/workqueue` tests.

Producer backoff ([section 10.1](#101-producer-backoff)) is evaluated by `gh aw work-queue step backoff` (`pkg/workqueue/backoff.go`) and does not affect replay; `TestDoubleSchedule` (`pkg/parser`) covers the doubled schedules.

## 20. Formal model

[`WorkQueueV4.tla`](https://github.com/github/gh-aw/blob/main/specs/work-queue/WorkQueueV4.tla) models each Dispatch slot as one attempt carrying exactly one Claim, and covers submission, `CancelWork` (abstracting `operator`, `tracker_closed`, `deadline_exceeded`, and `dependency_failed` cancellations of `available` Work), planning, launch, bind, completion (optionally admitting one previously absent continuation successor in the same commit), failure, termination, maintenance release, dispatcher-attempt completion, and re-runs. TLC checks, within the bounds in its [README](https://github.com/github/gh-aw/blob/main/specs/work-queue/README.md), that each Work has at most one open Claim, a completed Claim was completed by the run attempt its Dispatch is bound to, non-closed Dispatches never exceed `concurrency`, attempts never decrease or exceed `max_attempts`, terminal Work never changes, a reserved Dispatch is released only by its reserving dispatcher attempt's failed launch or after that attempt completed, and every submitted Work eventually completes or is cancelled under fair scheduling, maintenance, run progress, and dispatcher-attempt completion. Approval gates, deadline time, and dependency failure are abstracted; the shared fixtures cover them.

## 21. Guarantees and non-guarantees

The protocol guarantees that replay is deterministic, that a Work has at most one open Claim, that only the run bound to a Dispatch can complete its Claims, that pool concurrency is never exceeded by planned Dispatches, and that every Work settles within `max_attempts` Claims (or earlier via `deadline_exceeded` or `dependency_failed`) once scheduling and maintenance run.

It does not guarantee exactly-once effects (effects are at-least-once across attempts), that a launched run starts, that observations reflect the current state of an Issue or pull request, or that repository writers do not rewrite the queue branch. Fairness is limited to priority order and FIFO order within a priority, inside one pool; nothing is guaranteed across pools.
