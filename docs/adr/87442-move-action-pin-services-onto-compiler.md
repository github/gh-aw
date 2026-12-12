# ADR-87442: Move Action Pin Services from Workflow Data onto the Compiler

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87418](https://github.com/github/gh-aw/issues/87418), [PR #87442](https://github.com/github/gh-aw/pull/87442)

## Context

Before this PR, `WorkflowData` carried three live action-pinning services alongside workflow settings: the action cache (`ActionCache`), the action resolver (`ActionResolver`), and the shared pin-warning deduplication map (`ActionPinWarnings`). A batch compile attached these to every workflow data struct. The shared warning map was recovered by walking the workflow list (`actionPinWarningsForWorkflows`).

Standalone post-processing generators (centralized slash command, maintenance, work queue dispatcher, and work queue event workflows) run after a batch compile without a compiler in scope. They recovered the shared resolver and warning map from `workflowDataList`. Issue #87418 describes this as hiding batch-scoped state on per-workflow data and making `WorkflowData` awkward to construct in tests.

Forces on the design:

- Action-pin caching and warning deduplication must stay shared across every workflow in a batch, and across the centralized slash command workflow generated from that batch.
- Lock-file output and Wasm golden fixtures must not change.
- Engine implementations (`CodingAgentEngine`) are numerous. Changing their public method signatures in one step would touch every implementation.

*Not verified from PR evidence:* whether any caller outside `pkg/workflow` and `pkg/cli` depends on the removed `WorkflowData` fields.

## Decision

1. **The compiler owns the batch's action-pinning services.** The action cache, action resolver, and pin-warning map live on `Compiler`. Compilation code reads them from the compiler (for example `c.actionResolver`, `c.actionCache`, and `GetSharedActionPinWarnings()`). `WorkflowData` no longer has fields for them.
2. **Services are passed explicitly as a value.** An internal `actionPinServices` struct carries the cache, resolver, shared warnings, and the active request context into pin-resolution helpers. Compiler methods such as `c.getActionPinWithData` and `c.applyActionPinToTypedStep` obtain those values from `c.pinServices()`, preserving cancellation without storing the context on `WorkflowData`.
3. **Standalone generators receive services through their options.** The slash-command, maintenance, dispatcher, and queue-event generators take the resolver and warning map as options. The generators do not depend on the compiler, and the wrappers in `pkg/cli` pull the services from the compiler at the call site.
4. **Engines use optional internal interfaces.** Engines that need pin services implement optional interfaces (`actionPinInstallEngine`, `actionPinExecEngine`, `actionPinMCPEngine`, `actionPinPluginEngine`, `actionPinDurableEngine`). Helpers such as `getEngineInstallationStepsWithPins` type-assert for them. The public `CodingAgentEngine` methods remain as wrappers that pass an empty `actionPinServices{}`.
5. **Programmatic builders can opt into shared pins.** Callers can use `Compiler.GenerateRuntimeSetupSteps` or supply an AWF configuration produced by `AWFCommandConfig.WithCompilerActionPins` when they need the same cached pins as the compiler.

## Alternatives Considered

- **Keep the services on `WorkflowData` (status quo).** Rejected. This keeps batch-scoped runtime state on per-workflow settings. It also forces generators to search the workflow list for shared maps, as `actionPinWarningsForWorkflows` did. Issue #87418 lists this as the problem to solve.
- **Pass the compiler into the standalone generators.** Rejected. Issue #87418 requires the generators to work "without depending on the compiler." The PR passes only the resolver and warning map through options.
- **Change `CodingAgentEngine` method signatures to accept pin services.** Not taken in this PR. It would change the interface and every engine implementation at once. The PR adds optional internal interfaces and keeps the existing methods as wrappers, so the migration can proceed incrementally.

## Consequences

**Positive**

- `WorkflowData` holds workflow settings only, so tests can construct it without runtime services.
- Batch-scoped cache and warning state has a single, visible owner: the compiler.
- Standalone generators declare their dependencies in options structs instead of recovering them from workflow lists.
- Lock-file output and Wasm goldens are unchanged, per the PR description.

**Negative**

- Many helpers now exist in two forms: a legacy wrapper that passes `actionPinServices{}`, and a `...WithPins` or compiler-method variant. Callers that use the wrapper silently bypass the compiler's shared cache, resolver, and warning map.
- Warning deduplication is skipped when the warning map is nil (`warnIfOutdatedActionVersionWithPins` only dedupes when `pins.warnings != nil`). Wrapper callers can therefore emit repeated warnings.
- Engines that implement only the legacy methods will not receive batch pin services. The optional-interface pattern depends on each engine opting in, and nothing in the type system enforces that.

Reviewed by the PR author, @rabeckett.
