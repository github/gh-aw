# ADR-87476: Move Compile-Only Scratch Data from Workflow Data into Per-Compile State

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87466](https://github.com/github/gh-aw/issues/87466), [PR #87476](https://github.com/github/gh-aw/pull/87476), [ADR-87442](docs/adr/87442-move-action-pin-services-onto-compiler.md)

## Context

While compiling a workflow, the compiler wrote several values onto the shared `WorkflowData` struct that only matter for the duration of one compile:

- `generatedActionRefs` (compiler-owned action references, including tag fallbacks)
- `compiledMarkdownMetadata` (the markdown metadata catalog built for the compile)
- `durableExecutionPlan` (the durable execution plan for the agent job)
- `DeferredPromptExpressions` (prompt values resolved after activation)
- `MainWorkflowPromptPath` (compiler-selected author source path)

Nothing reads these after compilation finishes. Because they live on `WorkflowData`, a second compile of the same parsed workflow starts with leftovers, and a direct rendering helper called on a reused compiler can inherit state from an earlier workflow. Issue #87466 also notes that dry-run compiles have to copy data to stay correct.

Forces on the design:

- Repeated compiles of the same parsed workflow must produce identical output.
- Results that callers still read after compiling must keep working unchanged: computed secret selectors, action-resolution failures, the compiled version, and runtime requirements. The PR leaves these on `WorkflowData` for follow-up work.
- Engine implementations and generators have many call sites, so widely changing their signatures in one step is costly.
- ADR-87442 already moved action-pinning services from `WorkflowData` onto the `Compiler`, which sets a precedent for compile-scoped state living on the compiler.

*Not verified from PR evidence:* whether any caller outside `pkg/workflow` and `pkg/cli` reads the removed `WorkflowData` fields.

## Decision

1. **Introduce a per-compile scratch struct on the compiler.** A `compileState` struct (in `compiler_types.go`) is held by `Compiler` and contains the five fields listed above. The five fields are removed from `WorkflowData`.
2. **Tie the lifecycle to compile entry points.** `compileState` is reset at the start of `resetForCompile` and in `buildJobsAndValidate`. It is cleared with `defer` in `CompileWorkflowData`, `CompileToYAML`, and `generateAndValidateYAML`. `generateYAML` clears its emit-time fields on return, while `generatedActionRefs` is kept until linting finishes.
3. **Move helpers that wrote scratch state onto the compiler.** `recordGeneratedActionRef` and `compilerGeneratedActionRefs` become `Compiler` methods. `actionPinServices` receives a `recordGeneratedRef` callback so pin resolution can record generated references without touching `WorkflowData`.
4. **Keep post-compile results on `WorkflowData`.** Fields that callers still read after compiling stay where they are. Moving them is deferred to a follow-up PR.

## Alternatives Considered

1. **Keep the scratch fields on `WorkflowData` and reset them at the start of each compile.** This is the smallest change, but the values remain visible on the parsed struct between calls. Every new entry point would also need to remember to reset them, and direct helper calls would still see stale values.
2. **Thread a per-compile context object through every helper signature.** This is the most explicit option, but it changes many generator and engine signatures in one step, which the PR's scope and the engine interface make costly.
3. **Chosen: compiler-held `compileState` with entry-point reset and clear.** This keeps the change local to `pkg/workflow`, mirrors the ADR-87442 pattern, and makes stale state unobservable across compiles and direct helper calls.

## Consequences

**Positive**

- Compiling the same parsed `WorkflowData` twice produces byte-identical output. `TestCompileScratchState_IsolatedAcrossCompiles` covers this.
- A reused compiler starts direct helper calls and simpler compiles with empty scratch state, matching a fresh compiler.
- `WorkflowData` loses five compile-only fields, which simplifies its construction in tests.

**Negative**

- Correct behavior now depends on the lifecycle convention. Any new helper that reads scratch state must run inside a compile entry point or set `compileState` explicitly, as the updated tests now do.
- Scratch state (on the compiler) and results (on `WorkflowData`) are split across two owners until the follow-up PR moves the remaining results.
- Several test files change to set compiler state instead of `WorkflowData` fields.
- *Not verified from PR evidence:* the acceptance criterion that recompiling the repository's workflows produces no lock-file changes and that Wasm golden tests pass. These are stated in Issue #87466 but are not shown in the PR diff.
