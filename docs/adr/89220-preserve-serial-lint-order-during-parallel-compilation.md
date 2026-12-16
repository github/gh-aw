# ADR-89220: Preserve Serial Lint Diagnostic Order During Parallel Compilation

**Date**: 2026-12-16
**Status**: Draft
**Deciders**: Not stated in PR evidence (PR author: rabeckett)
**Linked issue**: [#89213](https://github.com/github/gh-aw/issues/89213)

---

### Context

Parallel directory compilation (`--workers N`) must produce the same diagnostics as serial compilation (`--workers 1`), in the same order, as established by [ADR-89106](89106-verify-serial-parallel-compilation-parity.md).

Before this PR, a worker deferred commit-reachability lint through a `lint` hook on `deferredWorkflowOutput`. That hook ran in `MergeBatchState` only after post-lint effects had already been applied to the parent compiler: default and auto model-routing reports, safe-update warnings, warning counters, and the routing count. Two problems followed:

- Reachability warnings were emitted after lint-stage warnings that serial compilation would have sorted them alongside, and after safe-update warnings.
- If writing lint diagnostics failed, post-lint state had already leaked into the batch report.

Commit-reachability checks call out to the network through a shared fail-once circuit breaker. Speculative worker attempts that are later discarded must not advance that breaker or emit diagnostics. Issue #89213 lists running reachability lookups inside worker goroutines as a non-goal.

### Decision

Replay worker lint and post-lint effects in the ordered merge stage, using the same reporting path as serial compilation:

- `lint.Runner.PrepareWorkerLint` runs all local rules during the worker phase, removes `CommitVerifier` from the worker input, and returns a completion function. The completion function runs the commit-reachability rule and returns the combined diagnostics. `Run` and `PrepareWorkerLint` share one `prepare` path.
- In `lintCompiledWorkflow`, a worker appends a replay closure to `c.worker.replay`. The closure calls the completion function and reports through the same `report` function that serial compilation uses. The `lint` field on `deferredWorkflowOutput` is removed.
- Default and auto model-routing reports, safe-update warnings, warning counters, and `MarkCompilerGeneratedActionsAsUsed` move into a `publish` closure. Workers enqueue it for replay after lint. Serial compilation calls it directly.
- `WorkerOutcome` no longer carries `safeUpdateWarnings` or `defaultRoutingCount`, because those effects now arrive through replay.

Commit-reachability checks run only for accepted workflows, during merge.

### Alternatives Considered

1. **Keep the deferred `lint` hook and sort its output into the buffered diagnostics.** Rejected. The hook still runs after post-lint effects have been applied to the parent, so a lint write failure would still leak routing, safe-update, and counter state. Sorting fixes only the output order.
2. **Run commit-reachability checks inside each speculative worker, as before the deferral.** Rejected. Discarded attempts would advance the shared circuit breaker and perform lookups for workflows that are never accepted. The issue lists this as a non-goal.

### Consequences

**Positive**

- `--workers 4` emits lint diagnostics in the same order as `--workers 1`, including reachability warnings, which now sort with other lint findings and precede safe-update warnings. `TestCompileParallelLintOrder` checks this for success and for a failed write.
- When lint reporting fails, post-lint warnings and batch counters are not merged, so pre-lint state matches serial compilation.
- Discarded speculative attempts neither perform commit-reachability lookups nor advance the circuit breaker.

**Negative**

- Correct ordering now depends on the sequence of replay closures. A new worker-side effect that bypasses `publish` or `replay` can run out of order without a compile error.
- Commit-reachability lookups now run during the ordered merge, so accepted workflows wait for them there instead of overlapping with other workers' compile work.
- The lint runner and compiler worker gain more indirection (`prepare`, `PrepareWorkerLint`, `replay`, `publish`), which raises the cost of future changes to the lint pipeline.
