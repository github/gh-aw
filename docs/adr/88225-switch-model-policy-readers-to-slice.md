# ADR-88225: Read Model Policy Settings Only from the Model Policy Slice and Remove the Legacy Fields

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88225](https://github.com/github/gh-aw/pull/88225), [Issue #88219](https://github.com/github/gh-aw/issues/88219), [ADR-88200: Read mcp-scripts Only from the MCP Scripts Slice](88200-switch-mcp-scripts-readers-to-slice.md)

## Context

The model policy slice (`WorkflowData.Slices.ModelPolicy`, type `modelpolicy.Resolved`) now resolves `models`, `model-routing`, and the top-level `model`. Before this PR, the compiler copied those resolved values back into eight compatibility fields on `WorkflowData` so that downstream readers could keep using them. The diff removes at least these fields: `ModelMappings`, `ModelPolicyAllowed`, `ModelPolicyBlocked`, `ModelCosts`, `ModelCostOverrides`, `DefaultAiCreditsPricing`, and `AdaptiveRouting`. The PR body states the count as eight.

The legacy readers were in:

- AWF API-proxy config generation (`pkg/workflow/awf_config_build.go`, `pkg/workflow/awf_config_policy.go`)
- Adaptive routing wiring (`pkg/workflow/adaptive_routing.go`) and Claude model environment selection (`pkg/workflow/claude_engine.go`)
- CLI compile-time model validation (`pkg/cli/compile_model_validation.go`)
- Dry-run handling (`pkg/workflow/compiler_development.go`), which used `applyDryRunModelPolicy` and the `syncModelPolicyCompatFields` helper to keep the mirror in step

Forces:

- Two representations of the same value can drift. The mirror fields are a second source of truth.
- Compiled output must not change. The PR body reports zero lock-file drift across 379 repository workflows. This is author-reported and was not re-run by the gate.
- The `WorkflowData` field-count ratchet (`maxWorkflowDataFields`) should go down as fields are removed. The diff lowers it from 144 to 136.
- Issue #88219 scopes the reader migration and field removal as one change.

## Decision

1. **Delete the eight compatibility fields** from `WorkflowData`, and delete the `syncModelPolicyCompatFields` helper.
2. **Read from the slice.** Compiler and CLI readers use `Slices.ModelPolicy` (`Aliases`, `Allowed`, `Blocked`, `Costs`, `DefaultPricing`, `AdaptiveRouting`).
3. **Move dry-run model policy handling into the slice.** `result.Slices.ModelPolicy = result.Slices.ModelPolicy.DryRun()` replaces `applyDryRunModelPolicy`.
4. **Lower the ratchet** `maxWorkflowDataFields` from 144 to 136 to match the removed fields.
5. **Keep the stated boundary.** The resolved effective engine model stays on `WorkflowData` next to the engine settings. The CLI validator's raw `engine` checks remain until the engine cutover.

## Alternatives Considered

The PR body does not list alternatives. The following are inferred from the diff and from the sibling pattern in ADR-88200, and the author should confirm them.

- **Keep the mirror fields until a later cleanup.** Rejected. This keeps the drift risk and leaves the ratchet unchanged.
- **Migrate readers across several PRs.** Rejected. Each intermediate PR extends the period in which the mirror is kept in sync, and the issue scopes the work as one change.
- **Add accessor methods on `WorkflowData` that forward to the slice.** Rejected. This adds a second name for the resolved value without removing the field.

## Consequences

**Positive**

- `Slices.ModelPolicy` becomes the only place model policy, pricing, and routing settings live on `WorkflowData`.
- Compile-time checks catch any missed reader, because the removed fields no longer exist.
- The `WorkflowData` field budget drops by eight (ratchet 144 → 136).

**Negative**

- The change is wide. The diff touches 68 files across compiler, CLI, and tests, and many test fixtures move to nested `FeatureSlices{ModelPolicy: ...}` literals.
- The diff folds `ModelCosts` (reporting-only) and `ModelCostOverrides` (apiProxy overrides) into the single `Costs` field read by `Slices.ModelPolicy.Costs`. The diff also removes the assertion that reporting-only defaults must not become apiProxy overrides, along with the fixture that exercised it. **Unverified:** the author should confirm that `Slices.ModelPolicy.Costs` does not leak reporting-only defaults into `apiProxy.providers`.
- Hand-built `WorkflowData` values, in tests or out-of-tree code, that set the removed fields will no longer compile and must move to the slice.
