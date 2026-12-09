# ADR-83116: Scheduled Per-Pool Work Queue Dispatchers

**Date**: 2026-12-02
**Status**: Draft
**Deciders**: elefthei (PR author)

---

### Context

Work queue pools (`work_queue.pools` in `aw.json`) hold Work that workers consume. Per PR #83116, scheduled dispatch was previously available through agentic dispatcher workflows (`work_queue_dispatch_next`), and the PR documentation states those remain supported for the same pools. The PR body does not state the motivating incident, expected throughput, or the reason agentic dispatch was insufficient. Those reasons are not inferable from the PR evidence.

The PR adds an optional `frequency` field to each pool. A pool that sets it gets a generated `work_queue_dispatch_<pool>` job in `.github/workflows/agentics-maintenance.yml`. That job runs on its own cron, claims up to the pool's `concurrency` Work, and launches one worker per Dispatch. It runs no agent and creates no Issues. The PR also adds `actions/setup/js/workqueue.cjs`, a typed API (`readTasks`, `addTasks`, `removeTasks`, `dispatchTasks`, `parseDispatcherConfig`, `main`) over the existing v4 queue code.

Forces in the evidence:
- Existing schedule-gated maintenance jobs key on `github.event.schedule`. A dispatcher cron that fires in the same minute as the maintenance cron, or as another dispatcher cron, would run jobs on the wrong trigger.
- Scheduled workflows run only from the default branch, so the dispatcher cannot be exercised live before merge.

### Decision

Add optional `work_queue.pools.<name>.frequency` to `aw.json`, using `on.schedule` syntax: a fuzzy schedule (for example `every 10m`, `hourly`, `daily around 9:00`) or a 5-field cron. When a pool sets it:

1. **One dispatcher job per pool.** `agentics-maintenance.yml` gets a `work_queue_dispatch_<pool>` job whose `if:` matches only its own cron. The job runs `workqueue.cjs` `main()` with `GH_AW_WORK_QUEUE_DISPATCHER` (pool, parallel, retry, frequency). Each tick claims and launches at most `min(concurrency, 128)` Work.
2. **Non-coinciding crons.** No dispatcher cron fires in the same minute as the maintenance cron or another distinct schedule. Fuzzy schedules are scattered deterministically per repository and re-scattered with salted seeds (up to 256 attempts) until they fit. A fixed cron that coincides with another schedule fails compilation. Pools with the same frequency share one schedule entry.
3. **Gating and concurrency.** Existing schedule-only maintenance jobs are gated on the maintenance cron. Each dispatcher cron gets its own concurrency group.
4. **Typed queue API.** `workqueue.cjs` is the single entry point for reading, adding, removing, and dispatching Work. The only change to existing JS is exporting `submitIntent`.

Without any `frequency`, compiled output is unchanged. The PR reports that `make recompile` produced no diff across 372 workflows.

### Alternatives Considered

#### Alternative 1: Dispatch Only Through Agentic Dispatcher Workflows

Keep `work_queue_dispatch_next` in agentic workflows as the only scheduled dispatch path.

This option already exists and needs no generated jobs. It was not chosen because the PR frames the new path as agent-free, and an agentic dispatcher runs an agent on every tick. Agentic dispatchers remain supported, so this decision complements them rather than replacing them.

#### Alternative 2: One Shared Dispatcher Job for All Pools

Generate a single job with one cron that dispatches every pool.

This would produce one schedule entry and one concurrency group. It was not chosen because each pool carries its own `frequency`, `concurrency`, and `retry`, and the generated job receives one pool's settings through `GH_AW_WORK_QUEUE_DISPATCHER`. A shared job would force one frequency on all pools or add a per-pool loop on a shared cron. This alternative is inferred from the diff; the PR does not record it.

### Consequences

#### Positive
- Scheduled dispatch of a pool runs without an agent and creates no Issues.
- Repositories that do not set `frequency` get unchanged compiled output.
- Dispatcher crons never share a minute with each other or with a maintenance cron, so schedule-gated maintenance jobs keep their trigger semantics.
- Fuzzy frequencies are deterministic per repository, so recompilation is stable.
- The typed API gives callers one entry point for queue reads, writes, cancellations, and dispatch.

#### Negative
- `agentics-maintenance.yml` grows by one job per pool with `frequency`, plus one schedule entry per distinct cron and one concurrency group per dispatcher cron.
- A fixed cron that coincides with another schedule fails compilation, and the author must choose another frequency.
- Each dispatcher job holds `actions: write` and `contents: write` inside the maintenance workflow, so the permission surface grows with each pool that sets `frequency`.
- Frequencies round up to the nearest exact GitHub schedule (5 minutes to 12 hours, 1 day, or 7 days) with a compile warning, so a configured frequency may run less often than requested.
- The first live dispatcher run happens only after merge.

#### Neutral
- Agentic dispatcher workflows continue to serve the same pools.
- Each dispatcher tick is bounded by `min(concurrency, 128)` claims.

### Amendment: One Workflow per Pool

Dispatch moved out of `agentics-maintenance.yml`. Every pool, including the implicit `default` pool, now gets its own generated `.github/workflows/wq-<pool>.yml` workflow with a single `dispatch` job, the pool's cron, and `workflow_dispatch`. Pools without `frequency` dispatch `every 1h`.

- Maintenance jobs no longer need to tell their cron apart from dispatcher crons, so the non-coinciding cron search, salted re-scattering, and per-cron `if:` gates are gone. Fuzzy frequencies are scattered from each workflow's own ID.
- The dispatcher's `actions: write` and `contents: write` live in a workflow that does nothing else, and dispatch keeps running while maintenance is disabled.
- Pool names name files, so they must be unique ignoring case. Compilation deletes the generated workflow of a removed pool and fails rather than overwrite a `wq-<pool>.yml` it did not generate or write one whose name differs from another file only in case. A compile with failing workflows leaves dispatcher workflows unchanged, since their policy may be incomplete.
- The `dispatch` job runs on `work_queue.runs_on`, else the runner it had in maintenance, `maintenance.runs_on`, and is subject to `require_self_hosted_runners`. `work_queue.runs_on` selects a runner while maintenance is disabled.

---

*ADR drafted by the Design Decision Gate from PR #83116 evidence. Review and finalize before changing status from Draft to Accepted.*
