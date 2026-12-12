# ADR-87507: Move Cached Permissions and Scope-Name Validation from Workflow Data into Per-Compile State

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87501](https://github.com/github/gh-aw/issues/87501), [PR #87507](https://github.com/github/gh-aw/pull/87507), [ADR-87476](87476-move-compile-scratch-data-into-per-compile-state.md)

## Context

`WorkflowData` carried three compile-time memoization fields for permissions:

- `CachedPermissions`: the parsed `*Permissions` for `data.Permissions`
- `CachedPermissionScopeNamesErr`: the cached result of `ValidatePermissionScopeNames`
- `CachedPermissionScopeNamesSet`: the "already computed" flag for that result

These were filled while the workflow was parsed. Because they live on the parsed structure, a cache filled during one compile can persist into a second compile of the same parsed workflow. Each cache also adds bookkeeping fields to a struct that is otherwise a parse result. Issue #87501 asks for the permissions cache to move into the per-compile state that ADR-87476 introduced.

Permissions are read at many call sites in `pkg/workflow`, including checkout app-token minting, the GitHub MCP app-token steps, PR checkout generation, call-workflow permissions, evals, threat detection, system prompt features, and `validatePermissions`.

Forces on the design:

- Repeated compiles of the same parsed workflow must produce byte-identical output and preserve permission scope-name errors.
- The `Compiler` already owns a `compileState` that is reset at the start of each compile and cleared on return (ADR-87476).
- The PR is meant to stay small. The remaining compile caches on `WorkflowData` move in a sibling PR, so this change should not touch them.
- Permission consumers read the parsed value, and some of them mutate it (for example, the GitHub App override path). Any shared cached value must be protected from in-place mutation.

Not inferable from the PR evidence: measured compile-time impact of the change. The PR does not include benchmarks.

## Decision

1. **Remove the three permissions cache fields from `WorkflowData`.** Parsing no longer populates them, and `threat_detection_external.go` no longer copies them.
2. **Hold the memoized values on `compileState`.** The fields `parsedPermissionsRaw`, `parsedPermissions`, `permissionScopeNamesRaw`, `permissionScopeNamesErr`, and `permissionScopeNamesSet` live on the compiler's `compileState`. Each cache is keyed by the raw `data.Permissions` string, so a changed value is recomputed instead of returning a stale result.
3. **Expose the caches through two `Compiler` methods.** `cachedPermissions(data)` returns the memoized `*Permissions`, and `cachedPermissionScopeNamesErr(data)` returns the memoized scope-name result. Callers that mutate the returned `*Permissions` must call `Clone()` first.
4. **Control the lifecycle with the existing compile entry points.** `buildJobsAndValidate` resets only the generated-action refs and emit scratch, so the permissions cache filled during validation stays available to job builders. `generateYAML` clears the emit scratch and the permissions cache with a `defer`, so the cache is also cleared on failure.
5. **Turn helpers that read the cache into `Compiler` methods.** Examples are `resolveCheckoutAppTokenPermissions`, `shouldRestoreAgentConfigFolders`, `addCallWorkflowPermissions`, `buildEvalsJobPermissions`, and `appendEvalsDecisionEnvLines`. `ShouldGeneratePRCheckoutStep` stays as a parse-on-call wrapper for callers outside the compiler.

## Alternatives Considered

1. **Keep the caches on `WorkflowData` and reset them at the start of each compile.** This is the smallest change. It keeps the cross-compile leak and the bookkeeping fields that the issue asks to remove.
2. **Parse on every call with no memoization.** This removes all cache state and is the simplest model. It repeats YAML parsing across the many permission checks in one compile. The PR already does this for `hasCopilotRequestsWritePermission`, which no longer reads a cache.
3. **Use a package-level or global cache keyed by the raw permissions string.** This would avoid changing signatures, but it creates shared mutable state across compiler instances, adds concurrency hazards, and grows without bound. It is rejected.
4. **Pass a parsed `*Permissions` explicitly through every call site.** This keeps state out of the compiler, but it changes many function signatures at once and expands the PR beyond the issue's scope. It is rejected for this PR.
5. **Chosen: compiler-held memoization keyed by the raw permissions string, cleared at compile boundaries.** This matches ADR-87476, removes the three fields from `WorkflowData`, and keeps the change local to `pkg/workflow`.

## Consequences

### Positive

- `WorkflowData` no longer carries compile-time memoization for permissions. Compiling the same parsed workflow twice computes permissions fresh each time, and the new test confirms identical output.
- The permissions cache is cleared when compilation finishes, including on error. A cache filled by one compile cannot be observed by the next.
- Three fields are removed from `WorkflowData`, and the reset behavior is in one place (`clearPermissionsCache`).
- Permission scope-name errors are preserved, and the new test covers repeated failing compiles.

### Negative

- Several helpers change from free functions to `Compiler` methods, so call sites need the compiler in scope. This is wider churn than the field removal alone.
- Some paths parse on every call. `hasCopilotRequestsWritePermission` and the non-compiler path of `ShouldGeneratePRCheckoutStep` do not use the cache. Their cost is not measured in this PR.
- Memoized `*Permissions` values are shared within a compile. Mutating one without calling `Clone()` would corrupt later reads, so this depends on caller discipline.
- The sibling PR still has to move the remaining compile caches. Until it lands, compile-scoped state is split across `WorkflowData` and `compileState`.
- The updated tests inspect `compiler.compileState` directly, so they are coupled to internal field names.
