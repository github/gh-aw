---
title: Work queues
description: Native work-queue configuration, Claim-scoped tools, lifecycle rules, and operator commands.
---

`tools.work-queue` provides a native, Git-backed queue with priority-then-FIFO scheduling and task dependencies. The protocol version 6 transaction log, `work-queue.jsonl` on the `work-queue` branch, is authoritative. Issues or a project board can mirror tasks but cannot store the queue. There is no `storage` option.

For architecture, a [minimal deployment example](/gh-aw/patterns/workqueue-ops/#deploy-a-native-queue), and lightweight alternatives, see [WorkQueueOps](/gh-aw/patterns/workqueue-ops/). The [protocol specification](/gh-aw/specs/work-queue-specification/) and the [formal model](https://github.com/github/gh-aw/blob/main/specs/work-queue/README.md) cover implementation contracts and verification.

## Queue model

The queue has no installed configuration. Every workflow that uses the queue receives the compiled pool configuration in `GH_AW_WORK_QUEUE_POLICY`, so a change to `aw.json` takes effect on the next run after recompilation. The first commit of any non-worker role creates the queue; an absent branch is an empty queue.

| Record | Meaning |
| --- | --- |
| Work | Immutable task definition with pool, priority, worker profile, payload, and dependencies. |
| Claim | One attempt at one Work, identified inside its Dispatch by a `claim_handle`. |
| Dispatch | One worker launch. States: `reserved` → `started` → `bound` → `closed`. |
| Completion | The worker finished its Claim; records the effects the run applied. |
| Release | Closes a Dispatch and returns its open Claims' Work to the pool. |

Work states are `available`, `claimed`, `completed`, and `cancelled`. Every cancelled Claim adds one to the Work's `attempts`; when `attempts` reaches the pool's `max_attempts`, the same commit cancels the Work with reason `attempts_exhausted`. Work may carry an optional `deadline` (minutes after admission) stamped from the pool's configuration; each scheduled pool dispatcher tick first collects expired (`deadline_exceeded`) and unreachable (`dependency_failed`) `available` Work before dispatching. Claims and Dispatches have no expiry, backoff, observation age, or lease. [Producer backoff](#producer-backoff) only changes how often a scheduled producer submits.

Write access to the queue branch is the only authority. Each job writes as the role compiled into it (producer, dispatcher, worker, reconciler, or projector) and identifies itself with its own repository, workflow path, and run. Replay checks which role may publish each operation and that a worker settles only the Dispatch bound to its own run attempt. Agents receive a read-only snapshot, never queue-write credentials.

> [!CAUTION]
> Repository writers can alter or delete the queue branch. A deleted branch is treated as a fresh queue, losing Work and request deduplication. Checkpoints do not recover a deleted branch.

## Repository scheduling settings

Configure the optional `work_queue` object in `.github/workflows/aw.json`. A missing file, missing section, or `{}` uses defaults. Unknown properties, nulls, invalid types, and out-of-range values are compile errors.

| Field | Default | Accepted values |
| --- | --- | --- |
| `concurrency` | 16 | Integer 1–4,096; maximum non-closed Dispatches per pool |
| `pending_limit` | 4,096 | Integer 1–4,096; maximum `available` plus `claimed` Work per pool |
| `retry.max_attempts` | 3 | Integer 1–16; Claims per Work, including the first, before `attempts_exhausted`; 1 means no retries |
| `mode` | `"issue"` | `"issue"` or `"project"`; how pools track their Work, see [Trackers](#trackers) |
| `deadline` | None (daily pools: `"3 days"`) | `false` or a duration such as `"3 days"`, `"12h"`, or `"2 weeks"` (1 minute to 365 days); repository default Work deadline before `gc` cancels `available` Work |
| `pools` | One `default` pool | Up to 64 named objects overriding `concurrency`, `retry.max_attempts`, `frequency`, `mode`, and `deadline` |
| `pools.<name>.frequency` | `"every 1h"` | [Schedule expression](/gh-aw/reference/schedule-syntax/) such as `"every 10m"`, `"hourly"`, `"daily"`, or a cron expression; when the pool's [scheduled dispatcher](#scheduled-dispatchers) runs |
| `issues` | Disabled | Boolean or settings object; see [Issue mode](#issue-mode) |
| `prune_claim_branches` | `false` | Boolean; remove eligible Claim branches before a [maintenance checkpoint](#recovery) |

```json title=".github/workflows/aw.json"
{
  "work_queue": {
    "concurrency": 3,
    "pending_limit": 30,
    "retry": { "max_attempts": 3 }
  }
}
```

A `default` pool always exists. Every pool can route to every workflow declared with `tools.work-queue.worker: true`; the worker profile name is the workflow ID, and the pool's default profile is the first worker ID in sorted order. Each profile's effect scope is the current repository.

## Workflow roles and tools

```yaml title="Producer or dispatcher"
tools:
  work-queue: true
```

```yaml title="Worker"
tools:
  work-queue:
    require-assignment: true
    worker: true
```

Dispatchers also declare the worker workflows in `safe-outputs.dispatch-workflow.workflows` and bound launches per run with `max`. The [deployment example](/gh-aw/patterns/workqueue-ops/#deploy-a-native-queue) combines these declarations. A dispatcher can use [repo-memory](/gh-aw/reference/repo-memory/) for planner state across runs. Memory updates and queue submissions are separate writes. Workers must use [Claim-scoped memory](#claim-scoped-memory) instead.

If worker completion wakes the dispatcher through `on.workflow_run`, configure a global `safe-outputs.github-app` or set `safe-outputs.dispatch-workflow.github-token` to a personal access token with Actions write permission. Handler-level Apps are minted after work-queue controls, so they cannot authorize queue dispatch. Without an explicit token, the dispatcher uses `GH_AW_GITHUB_TOKEN` when configured and falls back to `GITHUB_TOKEN`, which can suppress downstream `workflow_run` events. You can set `GH_AW_GITHUB_TOKEN` to a PAT or use a required GitHub App. Use `${{ github.event.workflow_run.name }}` to distinguish the workflows that wake the dispatcher.

A worker with `on.schedule` does not run its agent on scheduled runs. A compiler-owned `work_queue_schedule` job instead submits one Work item for the worker, after the workflow's activation checks (`skip-if-match`, `stop-after`, `if:`, `manual-approval` and `environment` protection) pass, and every other job is skipped. Re-running a scheduled run does not submit a second item once an earlier attempt submitted one. The Work goes to the `default` pool unless `tools.work-queue.schedule-pool` names another pool configured in `aw.json`. The pool dispatcher delivers the Work as a `workflow_dispatch` run, so a scheduled worker's `if:` cannot test `github.event_name` or `github.event.schedule`, and `jobs.work_queue_schedule` cannot be customized:

```yaml title="Scheduled worker"
on:
  schedule: daily
  workflow_dispatch:
tools:
  work-queue:
    require-assignment: true
    worker: true
    schedule-pool: daily
```

| Role | Agent tools |
| --- | --- |
| Observer | `work_queue_read` only. |
| Dispatcher | `work_queue_read`, `work_queue_submit`, `work_queue_dispatch_next`, `work_queue_idle`. |
| Worker | `work_queue_read`, `work_queue_submit` (unless `allow-submit: false`), `work_queue_claim_finish`. |

Set `tools.work-queue.allow-submit: false` on a worker to hide `work_queue_submit` and reject worker `submit` intents during trusted processing. The default is `true`. For a leaf worker, also omit any separately configured `request-continuation` route that creates successor Work.

| MCP tool | Input | Purpose |
| --- | --- | --- |
| `work_queue_read` | `work`, `pool`, `limit`, `offset`, `sort` | Read the activation snapshot: counts, open Dispatches, Work rows with `attempts` and readiness, and a non-authoritative prediction of the next Work. |
| `work_queue_submit` | `nodes` (1–256), `claim_handle` | Stage Work nodes. Omitted `graph_id`/`node_key` default to the payload hash and `root`; a worker's children inherit its Work's graph, pool, priority, and profile. |
| `work_queue_dispatch_next` | `pool`, `max_claims`, `max_dispatches` | Stage a request for the scheduler to claim and launch the pool's next eligible Work. It accepts no Work selector. |
| `work_queue_idle` | `{}` | End an idle or terminal dispatcher tick without submitting Work or launching a worker. Call once, without other queue controls. |
| `work_queue_claim_finish` | `claim_handle`, `outcome` | Stage `completed` (default) or `failed` for one Claim. |

When listed in `<mcp-clis>`, invoke tools as `work-queue work_queue_read '{}'`. Staging writes an intent file; trusted steps after the agent publish it. These are agent tools, not `gh aw work-queue` operator subcommands.

### Dispatch and launch

The trusted control step publishes one `dispatch_next` commit per staged request. The scheduler takes eligible Work of the pool in priority order (1 first), then submission order, while the pool has fewer non-closed Dispatches than `concurrency` and fewer than `min(max_claims, max_dispatches)` Claims were taken. Each Dispatch carries one Claim. Order and limits apply inside one pool; pools are scheduled independently. Work is eligible when every Work predecessor is `completed` and every Issue or pull request dependency has a `ready` observation; the dispatcher refreshes those observations in the same commit.

For each new Dispatch the step sends one `workflow_dispatch` of the worker at the dispatcher's `target-ref` with the input `work_queue_assignment: {"version":6,"dispatch_id":"d_…"}`. A successful request is recorded as `Dispatch{started}`. A failed request releases the Dispatch with reason `launch_failed`, returning its Work to the pool; it does not fail the step.

### Scheduled dispatchers

Every pool, including the implicit `default` pool, gets its own generated workflow, `.github/workflows/wq-<pool>.yml`, scheduled by the pool's `frequency` (`"every 1h"` when omitted). It runs no agent and creates no Issues. On each scheduled run it claims up to the pool's `concurrency` Work, in the order described above, and launches one worker per Dispatch; `workflow_dispatch` runs one tick on demand. A launch that fails counts as an attempt against the pool's `retry.max_attempts`. Pool names must start with a letter or digit and contain only ASCII letters, digits, `_`, and `-` (at most 64 characters), and must be unique ignoring case. Compilation deletes the generated workflow of a removed pool and fails rather than overwrite a `wq-<pool>.yml` it did not generate or write one whose name differs from another file only in case. A compile with any failing workflow leaves the dispatcher workflows unchanged. The `dispatch` job runs on `work_queue.runs_on` from `aw.json`, else `maintenance.runs_on`, else `ubuntu-slim`; `work_queue.runs_on` also works with `"maintenance": false`. `require_self_hosted_runners` fails compilation unless the selected runner is self-hosted.

`frequency` takes the same syntax as `on.schedule`. [Fuzzy schedules](/gh-aw/reference/schedule-syntax/#fuzzy-schedules) such as `"every 10m"`, `"hourly"`, `"daily"`, `"daily around 9:00"`, or `"weekly on monday"` are scattered to a deterministic time per repository and pool; a cron expression is used as written. The dispatcher needs at least one compiled worker and is independent of `agentics-maintenance.yml`, so it also runs while maintenance is disabled. Dispatcher workflows using `work_queue_dispatch_next` can serve the same pools.

```json title=".github/workflows/aw.json"
{
  "work_queue": {
    "pools": {
      "reports": { "concurrency": 2, "retry": { "max_attempts": 4 }, "frequency": "every 10m" },
      "nightly": { "concurrency": 8, "frequency": "daily" }
    }
  }
}
```

### Producer backoff

A scheduled producer, either a scheduled worker or a dispatcher triggered by `on.schedule`, can submit less often while its own Work piles up. While the workflow has at least `backoff-size` pending (`available` or `claimed`) Work items it submitted, its scheduled runs follow the schedule with twice the interval. Each further `backoff-step` pending items doubles the interval again. Without `backoff-step`, the interval doubles once:

```yaml title="Scheduled worker with backoff"
on:
  schedule: daily
tools:
  work-queue:
    worker: true
    backoff-size: 10   # 10+ pending: every 2 days
    backoff-step: 5    # 15+: every 4 days, 20+: every 8 days, …
```

The workflow needs exactly one `on.schedule` entry written as a fuzzy schedule such as `daily` or `every 30m`; cron expressions are rejected. A doubled interval that the schedule syntax cannot express is rounded up (`every 20m` becomes `hourly`), time-of-day and weekday hints are dropped, and doubling stops at 12 months. A backed-off scheduled worker submits nothing on that run; a backed-off dispatcher skips activation and writes a step summary saying why. The dispatcher's `pre_activation` job receives `actions: read` and `contents: read` permissions to read run history and the queue. Manual runs are never held back, and if the queue or run history cannot be read the run submits as usual. The `on.schedule` in the lock file does not change. See [section 10.1](/gh-aw/specs/work-queue-specification/#101-producer-backoff) of the specification for the exact rule.

### Claim-scoped effects

- The worker's activation job binds the Dispatch to its run attempt. If the Dispatch has no open Claim (for example, maintenance already released it), the run writes a settled snapshot and skips the agent and safe-output jobs.
- Every safe output belongs to one Claim. A one-Claim assignment may omit `claim_handle`.
- A safe output is applied only when its Claim is open, its Dispatch is bound to this run attempt, the Claim's finish outcome is `completed`, and every target repository equals the profile's effect scope. Otherwise the handler rejects it with `E004`.
- Each applied effect is appended to `/tmp/gh-aw/work-queue.effects.jsonl`. The **Finish work queue claim** step, after **Process Safe Outputs**, publishes one `finish` commit: a Completion with those effects (dropped with a warning above 4,096 bytes) for `completed` Claims, and a `worker_failed` Claim cancellation for `failed` or missing outcomes.
- Effects are applied before the `finish` commit. If the job stops between the two, maintenance releases the Dispatch and the next attempt can repeat the effects. Write idempotent workers.
- A Work predecessor is satisfied by its Completion. Its recorded effects are passed to successors as `result_refs[].descriptor`.

Beyond built-in safe outputs, declare `safe-outputs.claim-adapters` for Claim-scoped effects with custom handlers; adapters use the same authorization.

### Claim-scoped memory

`tools.work-queue.memory` generates a structured output tool and protected Git-tree publication adapter for a worker. It is not standalone `tools.repo-memory`. Configuration fields are `name` (default `persist_work_queue_memory`), `path`, `target-repo`, `base-revision`, `branch-prefix`, `schema`, and `max-bytes` (default and maximum `262144`, including the final newline).

Omit `base-revision` to publish a parentless commit containing only the configured JSON file. This mode does not read the repository's base tree. To build on an existing tree instead, supply a full 40- or 64-character commit SHA. The pinned tree must be complete and contain at most 4,096 entries.

Each call supplies the Claim's `claim_handle` and a `memory` object matching the schema. Preparation validates the selector and any `memory.work_id` without repository credentials.

Schemas are limited to 16 KiB and 16 nested levels. Supported keywords are `type`, `description`, `properties`, `required`, boolean `additionalProperties`, `items`, scalar `enum`, `minimum`, `maximum`, `minLength`, `maxLength`, `minItems`, and `maxItems`. Each nested schema declares one type; references, regexes, combinators, and executable validators are unsupported.

Data is limited to 32 nested levels and 16,384 members per array. Numbers must be safe integers; encode fractional or other exact quantities as strings. See the [Linter Factory example](/gh-aw/gallery/linter-factory/#refiner-memory) for its use.

## Recovery

Recovery is driven by GitHub run state, never by elapsed time:

| Situation | Who acts | Ledger result |
| --- | --- | --- |
| `workflow_dispatch` request fails | Dispatcher | `Release{launch_failed}` |
| Worker run ends with an open Claim | Worker conclusion job **Terminate work queue worker** | `Release{worker_terminated}` |
| Bound or launched run completed or was deleted | Scheduled maintenance | `Release{run_terminal}` or `Release{run_missing}` |
| Launch never recorded | Scheduled maintenance | Judged by the dispatcher run attempt that reserved the Dispatch, the only one that can record its launch: `Release{run_terminal}` once that attempt completed, `Release{run_missing}` if GitHub no longer has it; open while it runs. |
| Operator decision | `gh aw work-queue release` or `cancel-work` | `Release{operator}` or `WorkCancellation{operator}` |

A worker whose Dispatch has no recorded launch yet fails activation at once instead of waiting. The dispatcher records the launch seconds after its request, so this is rare; the failed run consumes one attempt and the Work returns to the pool.

Maintenance runs in `agentics-maintenance.yml`. It also converts a protocol version 3 or settled version 5 ledger, writes a checkpoint when the log exceeds 512 lines, and runs the tracker projection. A run that starts after its Dispatch was released finds no open Claim and exits without effects.

Set `work_queue.prune_claim_branches` to `true` in `aw.json` to prune completed Claim branches before maintenance drops their Work from a checkpoint. Cleanup applies only to same-repository Git-tree deliveries with a recorded Claim branch, adapter branch prefix, and matching commit. It skips retained Claims, changed branches, pull-request deliveries, and older receipts without a recorded ref and prefix. Maintenance processes at most 32 branches per checkpoint attempt and defers checkpointing after a failed or incomplete batch, leaving the receipts in the ledger for the next run to retry. Archive snapshots you need beyond this point before enabling cleanup.

A checkpoint keeps the live queue and drops finished history. That bounds the ledger by the work in flight, not by how much work the queue has ever run. Completed and cancelled Work stays in the checkpoint only while available or claimed Work depends on it, or while its tracker still needs its final update. Their Claims and Dispatches stay with it. Request IDs stay deduplicated for at least one more checkpoint interval, up to the most recent 4096. After that, a dropped Work ID is unknown: resubmitting the same graph node creates new Work that runs again, and new Work that depends on a dropped Work is rejected with `dependency_invalid`. `gh aw work-queue` commands show only the retained records. The checkpoint commit's Git parent still holds the full history (`git log work-queue`).

### Version 3 ledgers

The first dispatcher, producer, administrator, or maintenance job that reads a version 3 head converts it. The converter keeps `available` Work whose pool and worker profile are still configured, in their original order, and writes it as administrator `migrate` commits into a new log whose Git parent is the version 3 head. Claimed, completed, and cancelled version 3 Work is not carried; the old log stays in Git history. Workers, observers, and projectors fail with `unsupported_protocol` until conversion has run.

### Version 4 ledgers

A version 4 ledger is not converted: every job fails with `unsupported_protocol` until it is reset. Wait for running workers to finish, archive the branch, and delete it; producers resubmit pending Work on their next run:

```bash
git fetch origin work-queue
git push origin origin/work-queue:refs/heads/work-queue-v4
git push origin --delete work-queue
```

### Version 5 ledgers

Before upgrading a version 5 ledger, pause new producers and dispatch scheduling without cancelling dispatchers that already reserved Work. Let in-flight version 5 dispatchers and workers finish; use version 5 maintenance to release abandoned Claims. Version 6 maintenance cannot release these Claims before conversion. Once all Claims are settled and Dispatches closed, stop the remaining version 5 writers and retry conversion with a version 6 dispatcher, producer, administrator, or maintenance job. Resume scheduling on version 6.

The converter preserves the replayed records and a bounded request-ID window, and gives available Work a three-day deadline. Conversion fails without writing if the complete checkpoint exceeds the ledger size limit. See the [conversion specification](/gh-aw/specs/work-queue-specification/#151-version-5-to-version-6).

### Version 5 ledgers with fairness_key

A version 5 ledger written before `fairness_key` and `per_account_limit` were removed is not converted: every job fails with `request_invalid` or `checkpoint_invalid` until it is reset. Resetting discards every pending Work item, and producers do not necessarily resubmit it: a date-keyed producer such as the daily-report dispatcher stages a new cohort instead of the old one. Reset in this order:

1. Pause every queue writer (producers, dispatchers including the `wq-<pool>` workflows, workers and `agentics-maintenance`) and wait for their in-flight runs to finish. A run still on the old revision can write old-format records into the new branch.
2. While the old release of `gh aw` is still installed, list the pending Work with `gh aw work-queue replay` and note anything that must survive.
3. Upgrade `gh aw`, recompile every workflow and merge the recompiled lock files.
4. Archive and delete the branch:

   ```bash
   git fetch origin work-queue
   git push origin origin/work-queue:refs/heads/work-queue-v5-fairness
   git push origin --delete work-queue
   ```

5. Restage the Work you noted with `gh aw work-queue submit-work` or `submit-graph`, or let its producer stage it again, then resume the paused workflows.

## Trackers

Each pool tracks its Work in one of two modes, set by `work_queue.mode` (repository default) or `work_queue.pools.<name>.mode` (per pool) in `aw.json`. Tracking is best-effort and never fails a job; the ledger stays authoritative.

### Issue mode

```json title=".github/workflows/aw.json"
{
  "work_queue": {
    "issues": { "label": "work", "title_prefix": "[WQ]" }
  }
}
```

| Setting | Behavior |
| --- | --- |
| Absent or `false` | Disable projection. |
| `true` or `{}` | Use label `work` and title prefix `[WQ]`. |
| `label` | Nonblank literal, at most 33 UTF-8 bytes. |
| `title_prefix` | Nonblank literal, at most 80 UTF-8 bytes. |
| `orphaned_after_days` | Accepted for compatibility (integer 1–3,650); the projection does not use it. |

The projection is best-effort and never fails a job. It runs after dispatcher controls, worker finish and termination, and maintenance, and handles at most 50 Work per run, oldest first:

- `available` or `claimed` Work without a tracker gets a new labelled task Issue (or adopts a labelled Issue the projector created that carries its marker), bound by an immutable `TrackerLink`. The Issue is titled `[WQ] <name>`, where the name is the Work's `payload.title`, else its subject (`owner/repo#N`), else `<pool>: <node key>`; a continuation adds ` (follow-up)`, and Work without any of these is named `<pool> task <first 8 characters of the Work ID>` (`<pool> follow-up …` for a continuation).
- A Claim whose Dispatch is bound gets one comment on the Work's Issue.
- `completed` or `cancelled` Work gets a final comment and its Issue is closed, as completed or as not planned.
- A labelled open Issue the projector created whose marked Work is absent from the ledger is commented on and closed as not planned.

Each task Issue the projector created is a card. It leads with the task's status (`Queued` with its place in line, `Waiting` with what it waits for, `Running (attempt N of M)` with a link to the run, `Done`, or `Not planned` with the reason), the first of `payload.description`, `payload.task` or `payload.plan` (up to 300 characters), and a link to the pool's board (to the pool-label Issue search in project mode). A continuation links the task it follows up and shows its handoff message. Steering messages and how to steer or cancel follow; IDs, graph, node, pool, worker profile, subject, the submitting run and the ledger link sit under **Technical details**. The projector rewrites a card only when its content changes. Each configured pool with Work also gets one board Issue, `[WQ] <pool> board`, labelled with the configured label and `wq-board`. The board is a `Todo | In progress | Done | Not planned` table of at most 30 cards per column. Done and Not planned tasks stay on the board until the next ledger checkpoint drops them. The dispatcher also refreshes cards and boards after each scheduled run. `gh aw work-queue graph --pool POOL` prints the same board view.

Maintainers act on a task through its Issue:

- **Close** the Issue to remove the task. `available` Work is cancelled with `tracker_closed`. Claimed Work has its Dispatch released (`operator`) and is cancelled in the same commit; the running worker is not stopped, but it can no longer complete its Claim.
- **Comment** to steer the task. A comment by a user with `write`, `maintain`, or `admin` permission is recorded in the ledger as a `WorkSteer` message (at most 8 per task, 1,024 bytes each; longer comments are rejected, never truncated) and the comment gets an 👀 reaction. A rejected comment gets a 😕 reaction. Steering applies from the next attempt: the worker's `work_queue_read` view lists each message as `steer: <message>`. An attempt that is already running keeps its original instructions.

New Issues and comments include a **Generated by** footer linking to the workflow run that published them. When the workflow has a `tracker-id`, the body also records it as `gh-aw-tracker-id` metadata.

Comments carry `<!-- gh-aw-work-queue:… -->` markers so a repeated projection does not duplicate them. Only Issues and comments authored by the projector token's own account count: copying a marker into another Issue or comment has no effect. Submitted Work can also name an existing Issue in `tracker`; the projection comments on and closes it only when it is in the queue's repository:

```json
{
  "kind": "issue",
  "host": "github.com",
  "repository": "owner/repo",
  "repository_id": "123",
  "resource_id": "456",
  "number": "7"
}
```

Resource hosts must match `GITHUB_SERVER_URL` (default `github.com`); one tracker tracks at most one Work. The projector rewrites only task Issues it created, never a tracking Issue supplied with the Work. The compiler generates `agentic-workqueue.yml` for Issue events: closing a tracking Issue removes its `available` or claimed Work as described above and leaves terminal Work unchanged, and a comment on a tracking Issue steers its Work.

### Project mode

```json title=".github/workflows/aw.json"
{
  "work_queue": {
    "pools": { "triage": { "mode": "project", "frequency": "every 30m" } }
  }
}
```

A project-mode pool is shown on a GitHub Project that you create; it needs no token. Its Work is tracked with task Issues as in issue mode (project mode turns on `issues` with the defaults when it is absent, and rejects `issues: false`). Each task Issue also carries the pool label `<label>:<pool>`, here `work:triage`, which must fit GitHub's 50-character label limit, and the pool gets no board Issue: the projector labels the open task Issues of a pool moved to project mode and closes its board Issue.

In a repository with [issue statuses](https://docs.github.com/en/issues/tracking-your-work-with-issues/learning-about-issues/about-issue-statuses), the projector keeps each task Issue it created in the status of its Work, in either mode:

| Work | Issue status | Issue state |
| --- | --- | --- |
| `available` | Todo | Open |
| `claimed` | In progress | Open |
| `completed` | Done | Closed as completed |
| `cancelled` | Not planned | Closed as not planned |

Statuses are matched by category, so a running task that someone moved to In review stays there. Without issue statuses, task Issues are only open or closed, with the same closing reasons.

To set up the pool's project:

1. Create a project owned by the same organization or user as the repository, with the **Board** layout and **Status** as its column field.
2. In the project's **Status** field, add a `Not planned` option. `Todo`, `In Progress`, and `Done` exist by default; `Backlog` and `In review` are optional.
3. Open the project menu, select **Workflows**, and under **Statuses** turn on **Sync with issue status**.
4. In **Workflows**, edit **Auto-add to project**: select the repository, set the filter to `is:issue label:work:triage`, and select **Save and turn on workflow**.
5. Auto-add skips Issues that already exist. Add the pool's open task Issues once: in the bottom row of a view select **+**, then **Add item from repository**, filter by the pool label, and select **Add selected items**.

Dragging a card to **Done** or **Not planned** closes its Issue, which removes unfinished Work from the queue as described above; the card then settles in **Not planned**. The projector undoes any other move the next time it runs, and reopening a card does not requeue its Work. An issue-mode pool can feed a project the same way, with the filter `is:issue label:work -label:wq-board`.

## Operator commands

```bash
gh aw work-queue --repo OWNER/REPO [--branch QUEUE_BRANCH] [--json] COMMAND
```

`work` is an alias of `work-queue`. Repository selection is `--repo`, then `GH_REPO`, then local `origin`, then `gh repo view`. Offline `replay --file` needs no repository. `--branch` selects a separate queue. Commands that write publish as the repository `administrator` role and need push access to the queue branch.

| Command | Purpose |
| --- | --- |
| `replay` (alias `read`) | Replay the live ledger and list Work states; JSON output is the full projection. |
| `stats` | Count Work, Claims, and Dispatches per pool. |
| `state [--graph ID] [--pool POOL] [--state STATE] [--search TEXT] [--offset N] [--limit N]` | Metadata-only ASCII Work/Claim forest, at most 256 rows and 64 KiB per page (default 80 rows). |
| `inspect --work-id ID` or `--claim-id ID` | Metadata, dependencies, Dispatch, bound run, and effects of one Work or Claim. |
| `tui` (alias `interactive`) | Keyboard-driven Work/Claim browser with checked operator actions. |
| `submit-work --file PATH --worker-profile WORKER` | Submit one Work item. Optional `--graph-id` (default: payload hash), `--node-key` (default `root`), `--pool` (default `default`), `--priority` 1–5 (default 3). |
| `submit-graph --file PATH` | Atomically submit a JSON array of 1–256 complete Work operations, including Issue and pull request dependencies. |
| `cancel-work --work-id ID[,ID...] [--reason REASON]` | Cancel `available` Work (default reason `operator`). Claimed Work must be released first. |
| `release --dispatch-id ID [--reason REASON]` | Release a non-closed Dispatch (default reason `operator`); its Work returns to the pool or is cancelled with `attempts_exhausted`. |
| `clear [--dry-run]` | Release every open Dispatch and cancel all `available` Work; see below. |
| `compact [--min-lines N]` | Replace the log with one checkpoint commit when it has more than N lines (default 1). Finished Work that nothing still reads is dropped from the queue state; see [Recovery](#recovery). |
| `dispatch DISPATCHER [--dry-run] [--wait]` | Run a dispatcher workflow on the default branch; `--wait` waits for the dispatcher only. |
| `graph [--pool POOL] [--file PATH]` | Print one pool's kanban board as Markdown (default pool `default`). `--file` renders a local `work-queue.jsonl` (`-` for stdin) and needs no repository. |

Resubmitting an existing Work ID is a no-op, so retrying a submission is safe. `release` and `cancel-work` do not stop running workflow runs: a late worker finds its Claims closed and cannot complete them.

### Clear unfinished Work

```bash
gh aw work-queue --repo OWNER/REPO clear --dry-run
```

`clear` releases every non-closed Dispatch with reason `operator`, then cancels every `available` Work with reason `operator` in batches of at most 256. Released Work that reaches its pool's `max_attempts` is cancelled with `attempts_exhausted`. Completed Work and ledger history are retained; Work admitted after the preview is not cancelled. Mutations show a preview and require interactive confirmation; non-TTY input and CI environments are refused. `--dry-run` previews without publishing.

### Replay an Actions snapshot

```bash
gh aw work-queue --repo OWNER/REPO replay --run-id RUN_ID \
  --pool default --max-claims 3 --max-dispatches 3 --concurrency 3 --json
```

`--run-id` downloads the activation snapshot of that run; `--file PATH` reads a downloaded `work-queue.snapshot.json` offline. `--pool`, `--max-claims`, `--max-dispatches`, and `--concurrency` (default 1) predict the next dispatch from the captured ledger. Snapshot replay is read-only: it never writes the ledger or launches workers.

## OpenTelemetry queue health

Ledger reads and publications emit `work_queue.read` and `work_queue.publish` spans. Nested reads and publications contribute to the outer span. They reuse the workflow's trace and job parent, [OTLP configuration](/gh-aw/reference/open-telemetry/), and sanitized `otel.jsonl` mirror. Without valid workflow trace context, queue instrumentation is disabled.

Attributes use the `gh-aw.work_queue.` prefix. `queue.id` is a SHA-256 digest of the lowercased repository coordinates and queue branch, allowing correlation across runs without exporting queue identifiers or task content.

| Attribute suffix | Meaning |
| --- | --- |
| `operation`, `request.kind`, `reason`, `outcome` | Operation, last committed request kind, scheduler plan reason, and launch or settlement outcome |
| `snapshot.present` | Whether a replayed ledger was observed |
| `work.total`, `work.available`, `work.claimed`, `work.completed`, `work.cancelled` | Work counts of the observed ledger |
| `claims.open`, `dispatches.reserved`, `dispatches.started`, `dispatches.bound` | Open Claims and non-closed Dispatches by state |
| `publication.attempts`, `publication.conflict`, `publication.ambiguous`, `publication.commits`, `publication.recovered` | Compare-and-swap attempts, ref conflicts, ambiguous writes, new commits, and requests found already committed |
| `committed.<kind>` | Newly committed `Work`, `Claim`, `Dispatch`, `Bound`, `Completion`, `ClaimCancellation`, `WorkCancellation`, and `Release` operations |
| `error.type` | Allowlisted error category, never raw provider messages |

These are span attributes, not sampled metrics. Group by `queue.id` and use the latest span; never sum counts across spans. Queue telemetry excludes payloads, effects, and Work, Claim, Dispatch, and request IDs.

## Diagnostics

| Setting | Scope |
| --- | --- |
| `DEBUG=work-queue:*` | All JavaScript runtime queue events |
| `DEBUG=work-queue:store,work-queue:dispatch` | Selected components (`claims`, `dispatch`, `effects`, `intents`, `mcp`, `memory`, `native`, `reconciler`, `replay`, `run`, `scheduler`, `store`, `workflow-dispatch`) |
| `DEBUG=workqueue:*` | Go CLI ledger operations |
| `ACTIONS_RUNNER_DEBUG=true` or `RUNNER_DEBUG=1` | All runtime queue events |

Events go to stderr with sanitized counts, flags, and error categories, not payloads or credentials.

| Code | Meaning and recovery |
| --- | --- |
| `unsupported_protocol` | The job cannot convert a version 3 or 5 ledger, version 5 ownership is still active, or version 4 must be reset. See [Version 5 ledgers](#version-5-ledgers) and [Version 4 ledgers](#version-4-ledgers). |
| `cas_exhausted` | The branch head changed on all 8 publication attempts. Rerun the job; publication is idempotent by request ID. |
| `work_queue_pending_limit` | A submission would exceed the pool's `pending_limit`. |
| `work_queue_profile_not_approved` | The Work names a worker profile that is not configured for its pool. Declare the worker with `tools.work-queue.worker: true` and recompile. |
| `pool_invalid` | The pool is not in the compiled configuration. Add it to `aw.json` and recompile. |
| `work_queue_assignment_unknown` | The worker's `dispatch_id` is not in the ledger. |
| `claim_scope_invalid`, `run_binding_conflict` | A run tried to bind or settle a Dispatch bound to another run or workflow. |
| `attempts_exhausted` | Terminal Work cancellation after `max_attempts` cancelled Claims. Inspect the Claims' cancellation reasons before resubmitting with a new `node_key`. |
| `deadline_exceeded` | Terminal Work cancellation published by the dispatcher `gc` state when `available` Work passes its `deadline`. |
| `dependency_failed` | Terminal Work cancellation published by the dispatcher `gc` state when an `available` Work has a cancelled Work predecessor. |

### Diagnostic artifacts

The `safe_outputs` job exposes `work_queue_outcome` (`completed` when the Dispatch's Claim completed, otherwise `failed`). When trusted queue controls run, `safe_outputs.outputs.work_queue_requests` contains their receipt:

```json
{
  "version": 6,
  "success": true,
  "status": "committed",
  "receipts": [
    {
      "intent_id": "intent:…",
      "request_id": "request:…",
      "commit_id": "q_…",
      "status": "committed",
      "dispatches": 1,
      "launches": [{ "dispatch_id": "d_…", "state": "started" }]
    }
  ],
  "remaining_dispatches": 0,
  "summary": "## Work queue controls…"
}
```

A launch with `state: "launch_failed"` carries a `reason` and returned its Work to the pool. The controls step fails when a receipt is `blocked` or a dispatcher stages neither a queue request nor `work_queue_idle`.

The activation snapshot `/tmp/gh-aw/work-queue.snapshot.json` contains the ledger at activation and, for a worker, `worker.claims` with exactly one member carrying `handle`, `claim_id`, `work_id`, the Work payload as `work`, and predecessor `result_refs`. Claim audit files live under `/tmp/gh-aw/claims/<identity-hash>/` and contain executed operations and structured errors, not raw handler output. Writers redact configured secrets and built-in credential patterns; redaction does not anonymize repository names, IDs, URLs, or unknown secrets.
