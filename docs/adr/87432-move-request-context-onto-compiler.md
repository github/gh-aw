# ADR-87432: Move the Request Context from Workflow Data onto the Compiler

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87417](https://github.com/github/gh-aw/issues/87417), [PR #87432](https://github.com/github/gh-aw/pull/87432)

## Context

`WorkflowData` carried a live `context.Context` in its `Ctx` field. Compilation copied the compiler's context onto the workflow data (`workflowData.Ctx = c.ctx`), and network-capable helpers read it back through `data.Ctx` or `WorkflowData.PinContext()`. These helpers include action-pin resolution, plugin and skill reference resolution, artifact-retention mapping, runtime setup, and engine installation. The goal is that cancelling a compile call stops further GitHub lookups.

Issue #87417 identifies three problems with this layout:

- Storing a live cancellation context in a data struct goes against standard Go practice.
- Workflow data is harder to construct in unit tests.
- It blurs which state belongs to one compile call and which describes the workflow itself.

The action cache, action resolver, and action-pin warnings also live on `WorkflowData`. This PR leaves them there, and a separate PR will move them. Exported compiler and runtime helper signatures, compiled lock files, and Wasm goldens must not change.

## Decision

1. `WorkflowData` no longer has a `Ctx` field, and `PinContext()` no longer copies a context.
2. The compiler owns the request context for each compile call. `Compiler.requestContext()` returns `c.ctx`, or `context.Background()` when the compiler or its context is nil.
3. Network-capable helpers take `context.Context` as an explicit first parameter, for example `getActionPinWithData`, `applyActionPinToTypedStep`, `applyActionPinsToTypedSteps`, and `resolvedArtifactRetentionConfig`. Compiler call sites pass `c.requestContext()`.
4. Engine installation and durable-plan logic move into unexported context-aware methods (`getInstallationSteps`, `getDurableExecutionPlan`). The exported `GetInstallationSteps` and `GetDurableExecutionPlan` stay as wrappers that pass `context.Background()`. `Compiler.engineInstallationSteps` and `Compiler.engineDurableExecutionPlan` use an interface assertion to call the context-aware variant when the engine provides one.

## Alternatives Considered

- **Keep `Ctx` on `WorkflowData` (status quo).** Rejected. It keeps a live context in a data struct, which the issue identifies as non-idiomatic and harder to test.
- **Add `context.Context` parameters to the exported engine and helper methods.** Not chosen in this PR. It would change exported signatures that this PR keeps stable and force every caller to change. The PR instead adds unexported context-aware variants and keeps the exported wrappers.
- **Move the action cache, action resolver, and pin warnings in the same PR (deferred).** The PR body and issue assign this to a separate PR to keep each change small and easy to review.

## Consequences

**Positive**
- `WorkflowData` holds only workflow settings, so tests can build it without a context.
- Compiler cancellation still reaches pin resolution, plugin and skill resolution, artifact retention, runtime setup, and engine installation. `TestCompilerSetContext_PropagatesCancellationDuringBatchCompile` and `TestCompilerSetContext_PropagatesCancellationToNpmEngineNodeOverride` cover this path.
- Exported signatures are unchanged, so the change stays internal to the package.

**Negative**
- Engines now have two method paths: exported wrappers that use `context.Background()`, which gives direct callers outside the compiler no cancellation, and unexported context-aware variants.
- `Compiler.engineInstallationSteps` and `Compiler.engineDurableExecutionPlan` fall back to the context-free method for engines that do not implement the interface, so cancellation silently does not apply to those engines.
- `getCachedActionPin` still calls `pinContextWithoutActionMappings(context.Background(), ...)`.
- The migration is partial until the follow-up PR moves the action cache, resolver, and pin warnings off `WorkflowData`.
- The lock-file and Wasm-golden acceptance criteria from Issue #87417 were not verified by this gate.
