# Route compiler diagnostics through a host sink

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-15
- **PR:** [#88848](https://github.com/github/gh-aw/pull/88848)
- **Issue:** [#88841](https://github.com/github/gh-aw/issues/88841)

## Context

The workflow compiler wrote warnings, notices, and tips directly to standard error. In-memory callers, editor integrations, and Wasm hosts could not capture these messages without redirecting the process stream. Parallel batch compilation also needs warnings published in input order, and a discarded speculative attempt must not publish a warning or consume a once-per-batch warning.

Issue #88841 requires that default CLI output keep the same text and ordering on standard error. Process-wide globals and Wasm build-tag stubs are out of scope for this change.

## Decision

Add an explicit diagnostics sink to the compiler and keep standard error as the default:

- `WithDiagnosticSink(w io.Writer)` sets the compiler's output writer. With no option, or a nil writer, output goes to the current standard error stream.
- Compiler code emits through `emitDiagnostic`. Components that run outside the compiler carry the same sink: `ImportCache` (via `SetDiagnosticSink`), `fileWorkflowOutput`, and `actionPinServices`.
- Worker clones write into `deferredWorkflowOutput`. Each write is recorded as a replay entry. The parent applies entries in input order only when that attempt is accepted, so discarded attempts publish nothing and claim no once-per-batch warning.
- Checked diagnostics, such as lint warnings, propagate write errors during replay. A failed checked write prevents lock publication.
- Message wording, formatting, and ordering are unchanged.

## Alternatives Considered

1. **Keep direct stderr writes and capture the process stream.** This is the status quo. Hosts would redirect file descriptors to capture output. The issue calls this unreliable for in-memory and structured hosts. Redirection also cannot separate discarded parallel attempts from accepted output.
2. **Use a process-wide diagnostic writer variable.** A shared global would be visible to concurrent worker clones. It would need synchronization, and it would still need extra state to drop discarded attempts. The issue leaves process-wide globals for separate work, so this PR does not add one.
3. **Thread a writer parameter through every call chain.** This is used in a few places, such as `generateCacheSteps`, which now takes a `diagnosticSink`. It is not the uniform approach because it would change far more signatures across the call graph.

## Consequences

**Positive**

- In-memory, editor, and Wasm hosts can capture every compiler warning and notice through `WithDiagnosticSink` without touching standard error.
- Parallel batch compilation reuses the existing ordered worker replay. Only the accepted attempt contributes warnings and counts, in input order.
- The offline host comparison and Wasm goldens pass, and repository recompilation produces no lock-file changes. `TestCompilerHostDiagnosticSink` checks that sink output, warning counts, and diagnostics match the CLI path.

**Negative**

- Diagnostics are routed across the compiler, parser, and renderers, so this change has a broad review surface.
- Diagnostics now have several emit paths (`Compiler.emitDiagnostic`, `ImportCache.emitDiagnostic`, embedded sinks) plus a checked variant. New code that writes to `os.Stderr` directly would bypass capture.
- Some code must know whether output is deferred. For example, `actionPinServices` checks whether its writer is a `*deferredWorkflowOutput` before sharing warning state. These checks are easy to get wrong.
- Replay entries must stay in order and must not run for discarded attempts. Changing that behavior would silently change output ordering and warning counts.

Reviewed by the PR author.
