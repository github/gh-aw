# ADR-86421: Add Work Queue Producer Backoff

**Date**: 2026-12-09
**Status**: Draft
**Deciders**: Not recorded in PR evidence (PR author: elefthei)

---

### Context

Scheduled work-queue producers submit Work at a fixed rate regardless of queue depth. When pools drain Work more slowly than producers submit it, pending Work accumulates faster than it is consumed. This PR adds producer backoff under `tools.work-queue` so that a scheduled producer submits less often as its own backlog grows.

Forces the design has to satisfy, as stated in [PR #86421](https://github.com/github/gh-aw/pull/86421):

- Pending Work is counted per producer: only `available` or `claimed` Work whose ledger creator is this workflow.
- Consecutive scheduled runs must cover schedule ticks with no gaps and no overlaps, and a rerun must reach the same decision.
- Manual and delivery runs must not be gated.
- Errors reading the queue or run history must not stop production indefinitely.
- Existing workflows must not require lock-file changes.

Not stated in the PR evidence: the queue growth incident or backlog target that motivated the thresholds. The example values (`backoff-size: 10`, `backoff-step: 5`) are illustrative.

### Decision

Add two optional fields under `tools.work-queue` for scheduled workers and dispatchers:

- `backoff-size` (integer 1..4096): pending Work count at which the schedule interval doubles.
- `backoff-step` (integer 1..4096, requires `backoff-size`): each further step of pending Work doubles the interval again. Without `backoff-step`, the interval doubles once.

**Compile time** (`pkg/parser/schedule_fuzzy_double.go`, `pkg/workflow/`):

- `parser.DoubleSchedule` returns the fuzzy schedule with twice the interval, rounded up to the next interval the schedule syntax can express. Time-of-day and weekday hints are dropped. Doubling stops at 12 months.
- The compiler builds a ladder of doubled schedules, scatters each one with the workflow's scatter seed, and emits the ladder as `GH_AW_WORK_QUEUE_BACKOFF`. The lock file's `on.schedule` does not change.
- Compile errors cover: `backoff-step` without `backoff-size`; values outside 1..4096; workflows that are not a scheduled worker or scheduled dispatcher; more than one `on.schedule` entry; a cron expression instead of a fuzzy schedule; and a schedule that cannot be doubled.

**Run time** (`actions/setup/js/work_queue_backoff.cjs`):

- A scheduled run counts the workflow's pending Work and selects a ladder rung. Level 0 produces on the base schedule.
- The run produces only if the selected rung's cron fired in the window (previous scheduled run's `created_at`, this run's `created_at`].
- Manual and delivery runs are never gated.
- Errors reading the queue or run history log a warning and produce (fail open, as with `on.cooldown`).
- **Scheduled workers:** the check runs inside the existing `work_queue_schedule` job, so delivery runs gain no job.
- **Scheduled dispatchers:** a new `pre_activation` step, `check_work_queue_backoff` (`actions: read`, `contents: read`), sets `activated`. A backed-off run skips activation and the agent, and writes a step summary explaining why.

### Alternatives Considered

#### Alternative 1: Single doubling only

Double the interval once when pending Work reaches a threshold, with no further steps. This remains the behaviour when `backoff-step` is omitted. The ladder is kept as an optional extension so that a growing backlog can lengthen the interval further.

#### Alternative 2: Fail closed on read errors

Skip production when the queue or run history cannot be read. Not chosen: the PR fails open, matching `on.cooldown`, so a transient API error does not halt a producer. Trade-off: a sustained read failure produces at the full rate.

#### Alternative 3: Rewrite `on.schedule` in the lock file

Emit the backed-off cron directly into the lock file's `on.schedule`. Not chosen: a compile-time rewrite cannot reflect the pending Work count at run time, and each change in backlog would require a recompile and lock-file change. The PR keeps `on.schedule` unchanged and evaluates the backlog at run time.

### Consequences

#### Positive

- The producer's submission rate falls as its own backlog grows, bounding queue growth without changing consumers.
- Each ladder tick is handled by exactly one scheduled run, and a rerun reaches the same decision.
- Workflows that do not opt in are unchanged, and no lock file changes.
- Scheduled workers gain no additional job.

#### Negative

- Doubling drops time-of-day and weekday hints from the fuzzy schedule and stops at 12 months.
- Fail-open on read errors means a sustained failure produces at the full rate.
- Scheduled dispatchers gain a `pre_activation` step that needs `actions: read` and `contents: read`.
- The previous-run lookup reads one page of 10 scheduled runs. The tests cover a previous run in the second position, not a crowded run history.

#### Neutral

- No workflow in this repository opts in, so the behaviour is exercised only by the unit and integration tests listed in the PR.
