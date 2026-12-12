# ADR-87511: Move Concurrency, Toolset, and Allowed-Domains Caches from Workflow Data into Per-Compile State

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87502](https://github.com/github/gh-aw/issues/87502), [PR #87511](https://github.com/github/gh-aw/pull/87511), [ADR-87476](87476-move-compile-scratch-data-into-per-compile-state.md), [ADR-87442](87442-move-action-pin-services-onto-compiler.md)

## Context

`WorkflowData` still carries three groups of compile-only memoization that the compiler computes once per compile:

- Concurrency: `ConcurrencyGroupExpr`, `CachedConcurrencyGroupExprErr`, and `CachedConcurrencyGroupExprSet`, covering the group expression and its validation result.
- Toolsets: `CachedParsedToolsets`, the parsed GitHub toolsets for the `github` tool.
- Allowed domains: `CachedAllowedDomainsStr` and `CachedAllowedDomainsComputed`, the agent firewall policy string and its "computed" flag.

ADR-87476 moved five scratch fields onto a compiler-held `compileState` and deferred the remaining results and caches to follow-up work. These three groups were not part of that change. Because they live on the parsed struct, compiling the same parsed workflow twice, or reusing one compiler across workflows with different network, toolset, or concurrency settings, depends on values left behind by an earlier compile (issue #87502).

Forces on the design:

- Compiled output must not change. Lock files and Wasm golden output must stay identical.
- These values are emit-time memoization, not parsed workflow settings, so they should not sit on the parsed struct.
- Permissions caching and runtime requirements are out of scope. Runtime requirements are read after compilation (for the SBOM export), so they stay on `WorkflowData` for a separate change.
- The allowed-domains helper is called from several engines (Claude, Codex, Copilot, Gemini, Pi, and the universal LLM consumer), so threading a new parameter through every call site must be contained.

## Decision

1. **Hold the caches in `compileState`.** Add paired fields to the compiler-held `compileState` (in `compiler_types.go`): `concurrencyData` with `concurrencyGroupExprErr`, `parsedToolsetsData` with `parsedToolsets`, and `allowedDomainsData` with `allowedDomains`. Each cache entry records the `*WorkflowData` it was computed for. A nil data pointer means "not yet computed".
2. **Remove the fields from `WorkflowData`.** Delete the six cache fields listed above from `workflow_data.go`. `populateWorkflowDataCache` in `tools.go` stops computing them and keeps only the permissions cache.
3. **Key cache hits by data identity.** `cachedAllowedDomains`, `cachedParsedGitHubToolsets`, and `validateCachedConcurrencyGroupExpr` return a cached value only when the stored `*WorkflowData` pointer matches the argument. Pointer keying lets a legitimately empty result count as cached, without a separate boolean sentinel.
4. **Expose the allowed-domains cache to engines through `actionPinServices`.** `pinServices()` wires `allowedDomains: c.cachedAllowedDomains`. Engine helpers that read the cache (`claudeAllowedDomains`, `codexAllowedDomains`, `buildCopilotAllowedDomains`, `piAllowedDomains`, and the Gemini execution path) take `pins actionPinServices`.
5. **Reset with the existing lifecycle.** The new fields start empty on each compile and are cleared when compilation finishes, matching ADR-87476. `TestCompileCaches_IsolatedAcrossCompiles` asserts the empty state after compiles.

## Alternatives Considered

1. **Keep the caches on `WorkflowData` and reset them at the start of each compile.** This is the smallest change, but the parsed struct keeps emit-time memoization between calls. Every new entry point would also have to remember to reset it, and direct helper calls on a reused compiler would still see stale values. This is the problem issue #87502 asks to remove.
2. **Thread a per-compile context through every engine and generator signature.** This is the most explicit option, but it changes many engine and generator signatures at once, which conflicts with the scope of this change. The chosen approach changes signatures only on the helpers that read the cache.
3. **Chosen: compiler-held `compileState` entries keyed by `*WorkflowData` identity, read through `actionPinServices`.** This follows the ADR-87476 and ADR-87442 patterns, keeps the change inside `pkg/workflow`, and makes stale values unobservable across compiles and direct helper calls.

## Consequences

**Positive**

- `WorkflowData` holds only parsed workflow settings plus the permissions cache and runtime requirements that are deferred to follow-up work.
- A reused compiler produces the same output for each workflow as a fresh compiler, including different network and toolset configurations and repeated concurrency validation errors. `TestCompileCaches_IsolatedAcrossCompiles` covers these cases.
- Compiling the same parsed workflow twice produces identical output, as required by the acceptance criteria in issue #87502.

**Negative**

- Cache hits depend on pointer identity. A shallow copy of `WorkflowData` misses the cache, and a miss recomputes the allow-list through a different path. `pi_engine.go` therefore rebinds the cache for its model-only copy. The Pi test covers a configured proxy host that would otherwise be dropped. Any future copy site needs the same explicit handling.
- Scratch state is split across owners. Caches live on the compiler, while the permissions cache and runtime requirements stay on `WorkflowData` until the follow-up changes land.
- Several engine helper signatures change to accept `actionPinServices`, and tests that call them must construct it.

Reviewed by the PR author.
