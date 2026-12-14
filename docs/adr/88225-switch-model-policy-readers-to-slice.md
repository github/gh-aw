# ADR-88225: Read Model Policy Settings Only from the Model Policy Slice and Remove the Legacy Fields

**Date**: 2026-12-14\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88225](https://github.com/github/gh-aw/pull/88225), [Issue #88219](https://github.com/github/gh-aw/issues/88219), [ADR-88200: Read mcp-scripts Only from the MCP Scripts Slice](88200-switch-mcp-scripts-readers-to-slice.md), [ADR-77326: Separate Authored Pricing Overrides from Reporting Costs](77326-separate-authored-pricing-overrides-from-reporting-costs.md)

## Context

The model policy slice (`WorkflowData.Slices.ModelPolicy`, type `modelpolicy.Resolved`) resolves `models`, `model-routing`, and the top-level `model`. Before this PR, the compiler mirrored those resolved values into eight compatibility fields on `WorkflowData` for downstream readers.

The legacy readers were in:

- AWF API-proxy config generation (`pkg/workflow/awf_config_build.go`, `pkg/workflow/awf_config_policy.go`)
- Adaptive routing wiring (`pkg/workflow/adaptive_routing.go`) and Claude model environment selection (`pkg/workflow/claude_engine.go`)
- CLI compile-time model validation (`pkg/cli/compile_model_validation.go`)
- Dry-run handling (`pkg/workflow/compiler_development.go`), which used `applyDryRunModelPolicy` and the `syncModelPolicyCompatFields` helper to keep the mirror in step

Forces:

- Two representations of the same value can drift. The mirror fields are a second source of truth.
- Compiled output must not change. Validation found no lock-file changes.
- The `WorkflowData` field-count ratchet (`maxWorkflowDataFields`) should go down as fields are removed.
- Issue #88219 scopes the reader migration and field removal as one change.

## Decision

1. **Delete the eight compatibility fields** from `WorkflowData`, and delete the `syncModelPolicyCompatFields` helper.
2. **Read from the slice.** Compiler and CLI readers use the resolved model policy directly.
3. **Move dry-run model policy handling into the slice.** `result.Slices.ModelPolicy = result.Slices.ModelPolicy.DryRun()` replaces `applyDryRunModelPolicy`.
4. **Lower the ratchet** `maxWorkflowDataFields` by eight to match the removed fields.
5. **Keep the stated boundary.** The resolved effective engine model stays on `WorkflowData` next to the engine settings. The CLI validator's raw `engine` checks remain until the engine cutover.
6. **Keep AWF's pricing authority.** `Costs` contains only explicit `models.providers` overlays from the workflow and its imports. Before this PR, both legacy pricing fields already pointed to that same map. AWF config generation and external detection now read the map directly. This supersedes the two-field storage detail in ADR-77326, not its rule that compiler-generated reporting defaults must never enter AWF provider overrides.

## Alternatives Considered

- **Keep the mirror fields until a later cleanup.** Rejected. This keeps the drift risk and leaves the ratchet unchanged.
- **Migrate readers across several PRs.** Rejected. Each intermediate PR extends the period in which the mirror is kept in sync, and the issue scopes the work as one change.
- **Add accessor methods on `WorkflowData` that forward to the slice.** Rejected. This adds a second name for the resolved value without removing the field.

## Consequences

**Positive**

- `Slices.ModelPolicy` becomes the only place model policy, pricing, and routing settings live on `WorkflowData`.
- Compile-time checks catch any missed reader, because the removed fields no longer exist.
- The `WorkflowData` field budget drops by eight.

**Negative**

- Any future compiler-generated reporting pricing needs a separate path from `Costs` so it cannot change AWF provider overrides.
- Hand-built `WorkflowData` values, in tests or out-of-tree code, that set the removed fields will no longer compile and must move to the slice.

---

*Reviewed by the PR author.*
