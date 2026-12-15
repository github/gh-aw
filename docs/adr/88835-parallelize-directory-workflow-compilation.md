# Parallelize directory workflow compilation with `--workers`

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-15
- **PR:** [#88835](https://github.com/github/gh-aw/pull/88835)
- **Issue:** [#88800](https://github.com/github/gh-aw/issues/88800)
- **Predecessor:** [ADR-88702: Isolate compiler workers and publish accepted results in order](./88702-isolate-compiler-workers-with-ordered-merge.md)

## Context

ADR-88702 added worker isolation (`PrepareWorkerBatch`, `CloneForWorker`, `WorkerOutcome`, `MergeBatchState`, `FinishWorkerBatch`) but kept the CLI sequential. It explicitly deferred CLI parallel dispatch to a follow-up, and this PR is that follow-up.

The PR description reports that compiling the 381 workflows in this repository with `gh aw compile --validate --no-check-update --purge` took about 198 seconds on a 12-core WSL machine. Issue #88800 identifies this serial compile as a bottleneck and asks for explicit concurrency control. Measurements are reported by the PR author and are not independently reproduced here.

Constraints from the issue and the PR:

- Lock files, `--json` output, `actions-lock.json`, and warning counts must match a sequential compile when starting from the same populated action cache and with healthy or consistently offline advisory checks. The PR author measured parity against `--workers 1` on the 381-workflow corpus.
- Published output must not depend on worker scheduling within those conditions. Discarded speculative attempts must leave no lock file, invalid file, success message, or buffered warning. Unbuffered per-workflow diagnostics can still interleave.
- A workflow that reads another workflow's generated lock (for example `call-workflow`, `dispatch-workflow`, or `runtime-import`) must see the final state of that lock.
- Existing sequential behavior must remain for watch mode, MCP progress tracking, `--force-refresh-action-pins`, explicit file lists, single-file compiles, Wasm builds, and commands that do not expose `--workers`.
- Non-goals: no other concurrency tuning flags, no change to lock-file replacement, and no parallelization of batch scanners or post-processing generators.

## Decision

Add `--workers <n>` to `gh aw compile`. Run directory compiles in parallel only when the resolved worker count is greater than 1 and the batch is eligible. Use a bounded pool of workers that compile in memory. Publish results on the main goroutine in sorted filename order.

- **Flag semantics:** `0` (the default) resolves to `max(1, GOMAXPROCS)` in `gh aw compile`. `1` runs the unmodified sequential loop. `N > 1` uses up to `min(len(files), N)` workers. Negative values fail before `--fix` can run. Callers that leave the internal worker count unset stay sequential.
- **Activation boundary:** `CompileConfig.directoryWorkers` returns 1 for `Workers <= 1`, watch mode, `MCPProgressFile`, `ForceRefreshActionPins`, and Wasm. Parallel compile also requires a directory compile, not explicit file arguments.
- **Upfront SBOM gate:** Existing-lock SBOM validation runs in sorted order before workers start. A failing workflow records its error and does not overwrite its lock.
- **Batch preparation:** `PrepareWorkerBatch` runs once on the parent. Each worker uses `CloneForWorker` and `compileWorkflowFile` splits into `prepareWorkflowFile`, `compile`, and `finish` so the worker stage can run in memory.
- **Ordered replay:** After all workers join, if the context was canceled the batch returns the cancellation error and writes nothing. Otherwise the parent processes files in sorted order. If an earlier lock changed and a later outcome has `ReadOtherWorkflow` set, that outcome is discarded and the file is recompiled synchronously against disk. Otherwise the parent merges batch state (`MergeBatchState`), flushes the lock, and runs the existing post-emit checks.
- **Shared-service concurrency:** Workers share the live resolver and action cache while implicit pin and advisory lookups use the frozen pre-batch view. That view remains active until workers and ordered replay are both finished. Only accepted attempts contribute action usage to cache pruning. Commit reachability checks run in filename order on the parent so discarded attempts cannot trip the shared circuit breaker.
- **Read tracking:** Local include and runtime-import attempts that point at a generated lock are recorded even when the lock does not exist yet. Writes through a lock-file symlink trigger replay of all remaining workflows, since a dependent may read the destination under a non-lock name.

## Alternatives Considered

1. **Keep the sequential loop.** Rejected. The author reports 198 seconds for this repository, and the issue asks for controlled concurrency. ADR-88702 already created the isolation boundary, so the sequential loop no longer needs to stay as the only path.
2. **Let workers write locks and warnings directly, with a mutex around shared state.** Rejected. Output would follow completion order, and discarded speculative attempts would already have printed warnings or written files. Cross-workflow reads would also depend on timing. ADR-88702 rejected the same approach for the same reasons.
3. **Process-level parallelism with subprocesses.** Not chosen for this change. It would avoid in-process shared-state concerns but would add process management and duplicate startup costs. The repository already uses subprocess workers in other flows (see ADR-72418), so this option remains open for a later revision.

## Consequences

**Positive**

- The PR author reports 74.8 seconds with the default worker count (55.7 seconds on warm `--json` runs), compared with 198 seconds sequentially.
- Test `TestCompileParallelReplay` compares a 4-worker run with a sequential run for the same fixture, including locks, JSON results, and warning counts. Test `TestCompileParallelCancellation` checks that cancellation writes no lock files.
- Same-batch cross-workflow updates match a sequential compile in one pass because dependent workflows are recompiled against disk.

**Negative**

- Terminal warnings from individual files can print out of order. JSON results stay ordered. The PR documents this behavior.
- A newly resolved explicit action version or SHA mapping affects other workflows only on the next compile. This differs from a cold sequential run in some cases.
- Under `--validate`, if a partial advisory outage trips the circuit breaker, the workflow that trips it can vary with worker timing.
- Ordered emission and post-emit validation take roughly 14 seconds of the parallel run and are not parallelized in this change.
- Worker branches add conditional paths to several compiler files. Every new `Compiler` field must be classified for worker isolation, which the ADR-88702 reflection test enforces.

Reviewed by the PR author.
