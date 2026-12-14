# ADR-87512: Return Post-Compile Results Explicitly and Remove the Dry-Run Copy-Back

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87500](https://github.com/github/gh-aw/issues/87500), [PR #87512](https://github.com/github/gh-aw/pull/87512), [ADR-87476](87476-move-compile-scratch-data-into-per-compile-state.md)

## Context

ADR-87476 moved compile-only scratch data off `WorkflowData` but kept four post-compile results on it and deferred their move to a follow-up:

- computed secret selectors (`dynamicSecretReferences`), read by safe update
- action-resolution failures (`ActionResolutionFailures`), read by protected authorization verification
- the compiled version (`CompiledVersion`) and runtime requirements (`runtimeRequirements`), read by SBOM export

Because these values live on the shared `WorkflowData`, dry-run compiles work on a copy and must copy some values back to the caller's data. The API does not show which values a compile produces, and compiling can mutate the input passed in. Issue #87500 tracks this follow-up.

Forces on the design:

- Safe update must still flag newly introduced computed secret selectors, including in dry-run mode.
- Protected verification must still reject unresolved action pins.
- `compile --sbom` must still emit both the compiler and runtime entries, and the exported SBOM must still validate.
- Action-pin failures recorded at parse time must stay scoped to the workflow that was parsed, so reusing one compiler cannot leak or drop them.

## Decision

1. **Return results from the compile step.** Add a `CompileResult` type (`DynamicSecretReferences`, `ActionResolutionFailures`, `CompiledVersion`, `RuntimeRequirements`) and a `Compiler.CompileWorkflowDataWithResult` method that returns it. `CompileWorkflowData` and `CompileWorkflowDataWithValidation` remain error-only wrappers.
2. **Hold results in `compileState` during a compile.** The compiler tracks secret selectors, compile-time action-resolution failures, the compiled version, and runtime requirements there, and builds the `CompileResult` after YAML generation. Runtime requirements describe the rendered workflow, even when validation checks a different workflow instance.
3. **Stop writing results to `WorkflowData`.** Remove the four result fields from `WorkflowData`. Parse-time pin failures move to a separate `parseActionResolutionFailures` field scoped to the parsed workflow, and are merged with compile-time failures when the result is built.
4. **Route readers through the result.** Safe update uses `CompileResult.DynamicSecretReferences`. `CompileAuthorizationSnapshot` checks `CompileResult.ActionResolutionFailures`. `WithSBOMMetadata` takes a `*CompileResult` argument, and `compile --sbom` passes it through `ValidationResult.compileResult`.
5. **Delete the dry-run copy-back.** Dry-run compiles return their results directly and no longer copy values back.

## Alternatives Considered

1. **Keep the results on `WorkflowData` and keep the copy-back.** This is the state ADR-87476 deferred. It keeps two owners for the same values and keeps the dry-run special case, so callers cannot see what a compile produces.
2. **Expose results through a compiler accessor, such as a "last result" getter.** This avoids changing the return path, but results would depend on call order and shared mutable compiler state, which is the stale-state problem ADR-87476 removed.
3. **Chosen: return `CompileResult` from a new `CompileWorkflowDataWithResult` method.** Results are explicit and per call, `CompileWorkflowData` keeps its signature for existing callers, and the change is limited to the `pkg/workflow` and `pkg/cli` readers.

## Consequences

**Positive**

- `WorkflowData` no longer carries post-compile results, and dry-run compiles no longer copy results back.
- Repeated compiles of the same parsed workflow return equal results. `TestCompileResult_ExplicitHandoffAndSafeUpdateDynamicSecrets` covers this.
- Parse-time action pin failures stay with the workflow they came from. `TestCompileResult_ParseActionFailuresStayScopedToParsedWorkflow` covers both compile orders.
- Each reader's input is visible in its function signature.
- Local validation confirmed no repository workflow lock drift and passing Wasm goldens.

**Negative**

- During compilation, action-resolution failures live in two places: `parseActionResolutionFailures` on `WorkflowData` and `compileState` on the compiler. `allActionResolutionFailures` merges them, so callers must read the merged `CompileResult`, not the `WorkflowData` field.
- `WithSBOMMetadata` gains a parameter. It is exported and documented in `pkg/workflow/README.md`, so external callers must be updated.
- The new exported type and method add public API surface to `pkg/workflow`.
- Results are now valid only through the value returned by the compile call, so any code still reading the removed `WorkflowData` fields will fail to compile.

Reviewed by the PR author.
