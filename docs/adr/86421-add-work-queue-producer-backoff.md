# ADR-86421: Add Work Queue Producer Backoff

**Date**: 2026-12-09
**Status**: Accepted
**Deciders**: elefthei (PR author), gh-aw maintainers

---

### Context

Scheduled work-queue producers submit Work at a fixed rate regardless of queue depth. A scheduled worker submits one Work per scheduled run through its `work_queue_schedule` job, and a scheduled dispatcher submits whatever its agent stages. When pools drain Work more slowly than producers submit it, pending Work grows until submissions hit `pending_limit` and fail with `work_queue_pending_limit`. Throttling at that hard limit is abrupt and affects every producer of the pool equally.

Forces the design has to satisfy:

- Pending Work is counted per producer: only `available` or `claimed` Work whose ledger creator is this workflow, so one noisy producer does not throttle the others.
- GitHub Actions cron is static in the lock file, so the decision has to happen at run time.
- Consecutive scheduled runs must cover schedule ticks with no gaps and no overlaps, so each tick is counted once.
- Manual and delivery runs must not be gated.
- Errors reading the queue or run history must not stop production indefinitely.
- Existing workflows must not require lock-file changes.
- [Work Queue Specification](../src/content/docs/specs/work-queue-specification.md) §1.2 ("No clocks") forbids any transition, scheduling decision, or recovery rule from reading time, and listed "backoff" among the forbidden mechanisms.

There is no fleet-wide backlog target. Thresholds depend on each producer's schedule and its pool's throughput, so `backoff-size` and `backoff-step` have no default and are chosen per workflow; the documented values (`backoff-size: 10`, `backoff-step: 5`) are illustrative.

### Decision

Add two optional fields under `tools.work-queue` for scheduled workers and dispatchers:

- `backoff-size` (integer 1..4096): pending Work count at which the schedule interval doubles.
- `backoff-step` (integer 1..4096, requires `backoff-size`): each further step of pending Work doubles the interval again. Without `backoff-step`, the interval doubles once.

**Compile time** (`pkg/parser/schedule_fuzzy_double.go`, `pkg/workflow/work_queue_backoff.go`):

- `parser.DoubleSchedule` returns the fuzzy schedule with twice the interval, rounded up to the next interval the schedule syntax can express. Time-of-day and weekday hints are dropped. Doubling stops at 12 months.
- The compiler builds a ladder of doubled schedules, scatters each one with the authored schedule's seed, and emits the ladder as `GH_AW_WORK_QUEUE_BACKOFF`. The lock file's `on.schedule` does not change.
- Compile errors cover: `backoff-step` without `backoff-size`; values outside 1..4096; workflows that are not a scheduled worker or scheduled dispatcher; more than one `on.schedule` entry; a cron expression instead of a fuzzy schedule; and a schedule that cannot be doubled.

**Run time** (`actions/setup/js/work_queue_backoff.cjs`):

- A scheduled run counts the workflow's pending Work and selects a ladder rung. Level 0 produces on the base schedule.
- The run produces only if the selected rung's cron fired in the window (previous scheduled run's `created_at`, this run's `created_at`], both recorded by the GitHub Actions API.
- Manual and delivery runs are never gated.
- Errors reading the queue or run history log a warning and produce (fail open, as with `on.cooldown`).
- **Scheduled workers:** the check runs inside the existing `work_queue_schedule` job, so delivery runs gain no job.
- **Scheduled dispatchers:** a new `pre_activation` step, `check_work_queue_backoff` (`actions: read`, `contents: read`), sets `activated`. A backed-off run skips activation and the agent, and writes a step summary explaining why.

**Specification:** §1.2 is scoped to ledger transitions, dispatcher scheduling, and recovery, which still read no time. A new normative §10.1 "Producer backoff" defines the configuration, the level rule, the run window, and the fail-open rule, and §18 adds the `backoff_invalid` error code. The gate never writes the ledger and adds no wire field, so replay, the formal model, and the shared conformance fixtures are unchanged. This follows the precedent in §11.3, which allows paced Actions API reads during launch because they add no ledger time.

### Alternatives Considered

#### Alternative 1: Clockless run counting

At level `L`, produce on every 2^L-th scheduled run, counting the producer's scheduled runs since its last submitted Work by run ID instead of timestamps. This avoids reading `created_at`, but it still is backoff, so §1.2 would need amending anyway. A run that GitHub delays or drops shifts every later count, so the effective interval drifts from the authored schedule. Not chosen.

#### Alternative 2: Rewrite `on.schedule` in the lock file

Emit the backed-off cron directly into the lock file's `on.schedule`. Not chosen: a compile-time rewrite cannot reflect the pending Work count at run time, and each change in backlog would require a recompile and lock-file change.

#### Alternative 3: Record backoff state in the ledger

Publish a producer-level "next submission" marker to the queue branch. Not chosen: it adds a wire field and a time-dependent replay rule, which is exactly what §1.2 exists to prevent, and it requires a protocol version bump for every reader.

#### Alternative 4: Fail closed on read errors

Skip production when the queue or run history cannot be read. Not chosen: a transient API error would halt a producer. Trade-off: a sustained read failure produces at the full rate, still bounded by `pending_limit`.

#### Alternative 5: Single doubling only

Double the interval once when pending Work reaches a threshold. This remains the behaviour when `backoff-step` is omitted; the ladder is an optional extension so that a growing backlog can lengthen the interval further.

### Consequences

#### Positive

- The producer's submission rate falls as its own backlog grows, well before `pending_limit` rejects submissions.
- Each ladder tick is handled by exactly one scheduled run, whatever timezone the schedule entry sets: the windows are adjacent, so a timezone only moves which run carries a tick.
- Workflows that do not opt in are unchanged, and no lock file changes.
- Scheduled workers gain no additional job.
- The ledger protocol, replay, and the Go and JavaScript conformance fixtures are unchanged.

#### Negative

- The specification's "No clocks" principle now has a documented producer-side exception, which reviewers must keep out of ledger and dispatcher code.
- Doubling drops time-of-day and weekday hints from the fuzzy schedule and stops at 12 months.
- Fail-open on read errors means a sustained failure produces at the full rate.
- Scheduled dispatchers gain a `pre_activation` step that needs `actions: read` and `contents: read`.
- The previous-run lookup reads one page of 10 scheduled runs; a rerun older than that window finds no earlier run and produces.
- A rerun re-checks the same window against the backlog at the time of the rerun, so rerunning a skipped run submits once the backlog has drained. Persisting the first attempt's decision would need state outside the ledger, so it is not stored.
- Doubled schedules are evaluated in UTC, so with a `timezone` the run that submits can differ by up to one base interval from the run a local-time reading of the doubled schedule would pick.

#### Neutral

- No workflow in this repository opts in, so the behaviour is exercised only by the unit and integration tests.
- The runtime gate has only a JavaScript implementation; the Go side compiles the ladder but never evaluates it.
