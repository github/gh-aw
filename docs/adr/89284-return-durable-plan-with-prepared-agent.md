# ADR-89284: Return the durable plan with the prepared agent

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: rabeckett (PR author), pending review

---

### Context

A durable engine supplies a `DurableExecutionPlan` with execution steps, installation steps, and session files. Before this change, the plan was stored on compiler-wide state (`compileState.durableExecutionPlan`). `generateEngineInstallAndPreAgentSteps` cleared that field, then set it when the workflow declared `durable`. Restore, execution, file staging, secret redaction, and artifact upload all read the shared field.

Because one compiler instance can run several compiles, a failed compile or an earlier workflow could leave a plan behind. Tests had to reset the field by hand (`redaction_upload_gating_test.go`). Issue #89277 asks for the plan to belong to the main agent that uses it, with no compiler-wide copy or reset. The plan must still be computed before MCP setup, because its cached execution steps must not inherit safe-output input variables.

### Decision

Compute the validated plan once inside `generateEngineInstallAndPreAgentSteps`, through a new `validatedDurablePlan` helper. That helper rejects empty execution steps and validates session files. Return the plan on `preparedAgent.durablePlan`, and remove `compileState.durableExecutionPlan`.

Pass the plan explicitly to `generateDurableArtifactRestore`, `generateEngineExecutionSteps`, `generateDurableFileStage`, `generateTrackedSecretRedactionStep`, and `generateDurableArtifactUpload`. A nil plan means no durable steps are emitted. The `writeFilesEnv` helper centralizes `GH_AW_DURABLE_FILES` encoding.

The plan's lifetime is one main-job preparation. Passing it explicitly means a failed compile, a retry, and a non-durable compile do not depend on each other, and no cleanup is needed.

### Alternatives Considered

1. **Keep the compiler field and reset it on every compile path.** Rejected. It remains shared mutable state that every path must reset correctly. The diff already shows tests manipulating `compileState` directly.
2. **Recompute the plan in each consumer from engine and workflow data.** Rejected. It multiplies `GetDurableExecutionPlan` calls per compile. The new `TestDurableAgentPreparation` asserts exactly one call. Separate calls could also drift from the execution steps pinned before MCP setup.

### Consequences

**Positive**
- A failed durable compile, its retry, and a fresh non-durable compile all start from empty state. `TestDurableRetryIsolation` compares output and diagnostics against fresh compilers.
- Restore, execution, staging, redaction, and upload share one plan value, and the engine is queried once per prepared agent.
- Compiler state loses one field, and durable file encoding lives in one helper.

**Negative**
- `generateEngineExecutionSteps` now takes a `*preparedAgent`, so callers and tests must construct one. Call sites in `compiler_string_api_test.go` and `copilot_exit_code_annotation_test.go` were updated.
- Durable gating now depends on the plan being non-nil instead of `data.Engine.Durable`. The copilot staging condition dereferences `data.Engine.ID` without the earlier nil check, so callers must keep the plan and engine configuration consistent.
- Ordering is a constraint: the plan must still be computed before MCP setup to keep existing lock bytes unchanged.
