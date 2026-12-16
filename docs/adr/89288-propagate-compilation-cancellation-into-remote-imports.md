# ADR-89288: Propagate Compilation Cancellation into Remote Workflow Imports

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Linked issue**: [#89275](https://github.com/github/gh-aw/issues/89275)

---

### Context

Canceling a compile (for example Ctrl+C) did not stop remote workflow imports. Remote ref-to-SHA resolution and file downloads, including the Git fallback, ran under `context.Background()`. A stalled remote fetch could keep serial and parallel compilation blocked until it timed out or finished (issue #89275).

After a cancelled lookup, the include path could fall through to an uncached download. An interrupted optional import could also be treated as missing, which changes lock state.

`downloadIncludeFromWorkflowSpec` carried a note that threading `ctx` through `ResolveIncludePath` and its 6+ callers across packages was a deferred follow-up.

The issue sets these constraints: keep existing public include-resolution signatures working, leave caching policy, host routing, and `--read-only` semantics unchanged, and keep parallel workers isolated from one another and from the parent compiler.

### Decision

Carry the compilation context on the per-compiler `parser.ImportCache` handle. `SetContext` stores it, and `Context()` falls back to background through `ctxutil.OrBackground`, so callers without a context keep their current behaviour. `Compiler.SetContext` binds the shared cache to the compilation context, and `getSharedImportCache` does the same when it creates the cache.

Remote lookups in `downloadIncludeFromWorkflowSpec` use that context for `resolveRefToSHA` and `DownloadFileFromGitHubForHost`. When a lookup fails and the context is already cancelled, the include path returns the cancellation error. It does not treat an optional import as missing, and it does not start an uncached download.

The sequential and parallel compile loops return `ctx.Err()`, so a cancelled run reports cancellation instead of success.

`CloneForWorker` clears `importCache` before calling `SetContext`. Each worker therefore gets its own handle, and the parent's handle is not modified.

### Alternatives Considered

1. **Thread `context.Context` explicitly through `ResolveIncludePath` and all callers.** This is the approach the in-code note defers. It is the cleanest long-term design, but it changes the include-resolution call graph across packages, and the issue asks that existing signatures keep working. Deferred to a follow-up.
2. **Check cancellation only between files in the compile loop.** This is cheap, but it cannot interrupt an in-flight SHA lookup or download. The issue requires the in-flight request to terminate promptly, so this option does not meet the requirement.
3. **Keep `context.Background()` and rely on the existing network timeout.** This is the current behaviour. The issue reports that a stalled fetch blocks compilation until the timeout, so cancellation does not reach it. Rejected.

### Consequences

**Positive**
- Cancelling a serial or parallel compile interrupts in-flight remote SHA lookups and downloads, and returns `context.Canceled` without writing partial lock files. The cancellation tests in `pkg/cli/compile_parallel_test.go` and `pkg/parser/include_readonly_test.go` cover this.
- No public include-resolution signatures change, and callers that supply no context keep background behaviour.
- Each worker has an isolated import-cache handle, so context changes in one worker do not affect the parent or sibling workers.

**Negative**
- The request-scoped context is stored in a mutable struct field, which departs from the usual Go convention of passing `ctx` as the first argument. Correctness depends on `SetContext` being called before lookups begin.
- An `ImportCache` used without `SetContext` silently falls back to background behaviour, so a missing binding would fail without any error.
- Until the deferred explicit-threading follow-up is done, the hidden-state pattern remains in the include path.
