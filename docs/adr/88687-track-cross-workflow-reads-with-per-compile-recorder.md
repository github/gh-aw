# Track cross-workflow reads with a per-compile recorder

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88687](https://github.com/github/gh-aw/pull/88687)
- **Issue:** [#88683](https://github.com/github/gh-aw/issues/88683)

## Context

The planned parallel directory compiler will defer `.lock.yml` writes until all workers finish, so no workflow reads a half-written file. A small set of workflows still inspects other local workflows or generated lock files: `call-workflow`, `dispatch-workflow`, `request-continuation` (declared directly or through imports), work-queue target validation, and local runtime imports that target a `.lock.yml`. Workflow target lookups prefer the target's `.lock.yml` when it exists.

If an earlier workflow in the same batch changes a lock file, a parallel compile can produce different output for these workflows than a serial compile. Exact serial parity needs a race-free signal that identifies which workflows performed such a lookup. The signal must also cover lookups that failed validation or hit a missing or stale lock file.

Constraints from issue #88683:

- No package-level mutable state. Separate compiler instances must not interfere, and the tests must pass under `-race`.
- No dependency graph and no change to compilation scheduling.
- File selection, lookup resolution, generated output, and compilation order stay unchanged.

## Decision

Record local workflow lookups in an explicit recorder that each `Compiler` owns and that is reset for every workflow.

- `workflowReadRecorder` (`pkg/workflow/dispatch_workflow_file_resolver.go`) holds one `read` flag. The compiler stores it as `Compiler.workflowReads` and exposes it through `Compiler.ReadOtherWorkflow()`.
- Every local lookup receives the recorder as an explicit argument. This includes `findWorkflowFile(reads, ...)` and its callers (call and dispatch validation, call-job inputs, secrets, and permissions, dispatch and call file mapping, request-continuation and work-queue discovery) and `runtimeImportAnalysisRealPathAllowed(reads, ...)`.
- `findWorkflowFile` sets the flag before it checks whether files exist, so failed and skipped lookups are still recorded.
- A runtime import sets the flag when its path ends in `.lock.yml`. It also sets the flag when a symlink resolves to a `.lock.yml` target, including a dangling alias.
- Hash computation reads through `workflowReads.readHashFile`, so raw Markdown scanned for hashes is also recorded.
- `resetForParse` and `resetForCompile` clear the recorder at the start of each workflow, so a reused compiler never carries a flag from an earlier file.

## Alternatives Considered

1. **Package-level or process-wide flag.** Rejected. Compilations that run concurrently on separate compiler instances would share and clear the same state, which issue #88683 forbids.
2. **Record a lookup only after it succeeds.** Rejected. A workflow that fails validation against a stale `.lock.yml`, or that skips a lock file not yet emitted, is exactly the case the parallel compile must detect. The flag must be set before the existence check.
3. **Build a workflow dependency graph and compile in topological order.** Rejected for this change. Issue #88683 lists it as a non-goal. It would change scheduling, while this change only supplies the signal that a later pass needs.

## Consequences

**Positive**

- The signal is race-free and scoped to each compiler instance, so concurrent compiles cannot interfere.
- Failed and missing-target lookups are recorded, so a parallel compile can find the workflows that need another pass.
- The recorder only observes lookups. The PR states that file selection, generated output, and compilation order are unchanged. The issue's acceptance criteria require that recompiling the repository's workflows produces no lock-file changes.

**Negative**

- The `reads` parameter spreads across `findWorkflowFile` and many helpers. Many test call sites pass a throwaway `new(workflowReadRecorder)`. Production call sites all pass the compiler's recorder.
- The flag is conservative. It is set for any lookup, including lookups that do not affect output, so a parallel compile may run extra passes. This costs time, not correctness.
- Correctness depends on the reset in `resetForParse` and `resetForCompile`. A new compile entry point that skips the reset could leak a stale flag. `TestCrossWorkflowReadsReset` covers the current entry points.
- `ReadOtherWorkflow()` reports only the most recent compile. Callers must read it before the next compile starts.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
