# Isolate compiler workers and publish accepted results in order

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88702](https://github.com/github/gh-aw/pull/88702)
- **Issue:** [#88697](https://github.com/github/gh-aw/issues/88697)

## Context

The workflow compiler keeps immutable CLI options, per-workflow scratch state, lazily loaded repository configuration, and batch-wide accumulators on one mutable `Compiler` struct. Those accumulators include warning and experimental-feature counts, schedule and safe-update warnings, diagnostics, and once-per-batch deduplication maps for action pins, engine-release cooldown notices, and tips.

Compiling several workflows at once on a shared compiler would have three problems:

- Once-per-batch warnings would print once per workflow. In the issue's example, 17 workers using one outdated action would print 17 warnings.
- Lock files would be written concurrently, and a discarded speculative attempt could still leave a diagnostic file, a success message, or a warning behind.
- Output order would depend on scheduling.

Constraints from issue #88697:

- The compiler itself does not become thread-safe. Each concurrent compilation gets its own compiler state.
- Compilation order and lock-file content stay the same. Single-file direct compiler behavior does not change.
- The CLI does not dispatch workers in this change. Parallel `compile` is a follow-up. Speedup is not measured here.

## Decision

Split batch compilation into three steps: prepare shared state on a parent compiler, compile each file on an isolated worker clone, and merge accepted outcomes back into the parent in caller order.

- `PrepareWorkerBatch()` runs once on the parent before any clone exists. It freezes the pre-batch action-pin view, initializes the engine-release cache, loads `aw.json` and GHES compatibility once, and keeps those results for every clone.
- `CloneForWorker()` copies the configured options and gives the clone fresh per-file scratch state, its own import-cache handle over the same cache directory, and a cloned snapshot of the prior manifests. Only synchronized services are shared (action cache and resolver, owner-type cache, engine-release cache and client, advisory checker). Injected callbacks must be safe for concurrent calls.
- Workers can populate shared caches but never publish workflow output. The remote include downloader rechecks the cache under a lock after downloading, so a late download cannot replace a file another worker is opening. Local dependency inventories belong to individual authorization snapshots, not the batch.
- `deferredWorkflowOutput` keeps the lock YAML and a list of replay actions for invalid output, once-per-batch warnings, diagnostics, safe-update warnings, and tips. A diagnostic can precede a successful lock write. An advisory lookup failure stops further requests immediately, but the first accepted affected workflow reports it.
- `WorkerOutcome()` is read after success or failure, including parse errors. It carries the per-file read signal, counts, schedule and safe-update warnings, and the buffered output.
- `MergeBatchState(outcome)` runs on the parent once per accepted file, in input order. It adds counts and lists, retains the first safe-update baseline, replays buffered output and writes the lock file only when the outcome has one. It returns whether the lock file changed. Discarding an outcome drops its pending output and batch contributions.
- `FinishWorkerBatch()` restores live action pins after all workers and any ordered replays, including when the caller abandons the batch.
- A reflection test classifies every `Compiler` field as copied, isolated per file, or synchronized. It fails when a new field is added without a classification or when an option fails to reach workers.

## Alternatives Considered

1. **Make `Compiler` thread-safe with locks on shared state.** Rejected. Most mutable fields are per-file scratch or batch accumulators that would need locking. Output would still be printed in completion order, and a discarded attempt would already have printed its warnings. Issue #88697 rules this out.
2. **Give each worker its own maps and write to stderr directly.** Rejected. This reproduces the duplicate-warning problem from the issue example, and it still lets discarded attempts print output.
3. **Buffer all per-file stderr.** Rejected for this change. Only once-per-batch warnings, safe-update warnings, and tips are buffered. Other per-file output still goes directly to stderr, and direct callers keep their current output. Broader buffering can follow if parallel dispatch needs it.
4. **Keep compiling sequentially on the parent.** Kept as the CLI's behavior for now. This PR adds the worker lifecycle without enabling concurrency, so the same code path can be tested before parallel dispatch is added.

## Consequences

**Positive**

- With a populated action cache, merged warning counts, notices, diagnostics, and lock-file content match a serial compile. The tests compare them against a serial run.
- Once-per-batch warnings and tips print at most once. Discarded attempts leave no lock file, invalid file, success message, or buffered warning.
- Only the parent writes lock files, and only during the ordered merge. Concurrent lock-file writes do not occur.
- The reflection test makes a missing field classification fail the build instead of becoming a silent race.

**Negative**

- A newly resolved explicit pin is available immediately for exact references, but does not change implicit pins or advisory version inference until the next batch. This can differ from a cold serial run, but makes generated steps independent of which worker finishes first.
- Every new `Compiler` field needs a classification, and some need worker-specific reset or replay logic. The reflection test enforces this, but it adds maintenance work.
- Callbacks that clones inherit must be safe for concurrent use. The type system does not enforce this.
- Per-file stderr output that is not buffered can interleave once workers run in parallel.
- The change does not speed up the CLI yet. Worker branches (`c.worker != nil`) add conditional paths in several compiler files.
- A future directory compiler must join its workers before replaying results in file order. If an earlier lock changed, it can use the read signal to recompile dependent workflows before accepting them. Benchmarks belong with that integration.

Reviewed by the PR author.
