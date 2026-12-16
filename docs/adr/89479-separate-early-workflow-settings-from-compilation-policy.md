# ADR-89479: Separate Early Workflow Settings from Compilation Policy

**Date**: 2026-12-16
**Status**: Draft
**PR**: [#89479](https://github.com/github/gh-aw/pull/89479)
**Related issue**: [#89475](https://github.com/github/gh-aw/issues/89475)

> Drafted by the Design Decision Gate from PR evidence. The PR body does not record the design discussion, so the alternatives below are inferred from the diff and the linked issue. The author should confirm or correct them before merging.

## Context

The compiler bound one `compilePolicy` per compile run (`bindCompilePolicy`) and read it through `activePolicy(data)`. That helper returned the active compile snapshot during a compile and rebound from the host otherwise. Helpers therefore had to infer whether to reuse a setting or recompute it, based on whether compilation was running.

Forces in play:

- Early import lookups need the sample setting before the workflow is fully resolved. The bound policy required workflow data to answer that question.
- Source-only lookups must not read repository configuration. The issue requires no extra repository reads during these lookups.
- Dry-run generation must validate the original declarations before it narrows the jobs that will run.
- The `action-mode` feature flag is a per-workflow override. It was written to compiler-level state during validation, so it could carry over to the next workflow compiled with the same compiler. The PR body states that the next workflow uses the configured default even when both builds share one compiler.

## Decision

Give each operation only the inputs it needs.

1. **Host-fixed settings** (dry-run, trial, environment override) are read from the compiler at the point of use (`c.dryRun`, `c.environmentOverride`, `c.trialMode`). The compile-state-dependent `activePolicy(data)` lookups are removed.
2. **Workflow-dependent settings** are bound from the workflow data when a compile starts (`compileState.policy.Strict` and `compileState.policy.UseSamples` in `resetForCompile`). Source-only pin lookups use only the host flags (`c.useSamples`). Build lookups also use the bound sample value.
3. **The `action-mode` override** is returned by `validateFeatureConfig` as `(ActionMode, error)` instead of being written to the compiler. It is stored in `compileState.policy.actionModeOverride` only after the feature validation succeeds. Because the compile state is recreated on each compile, the override cannot carry over to the next workflow.
4. **Early and emitted choices are documented separately.** Before resolution, the host flags and the authored strictness determine what is validated. Dry-run narrowing, telemetry stripping, and the environment override only affect the jobs that are emitted.

`compilePolicy` is reduced to `Strict`, `UseSamples`, and `actionModeOverride`.

## Alternatives Considered

1. **Keep the single bound compile policy and fix only the action-mode leak.** Not chosen. Helpers would still switch between the compile snapshot and a fresh rebind depending on whether a compile is active, and early import lookups would still depend on workflow-bound values.
2. **Bind every feature, including all dry-run, trial, environment, and feature-flag values, at compile start.** Not chosen. The issue lists this as a non-goal. It would also widen what each operation can see, including source-only lookups.
3. **Pass an explicit policy struct as a parameter through every helper.** Not chosen, as far as the diff shows. This would require signature changes across the compiler package, while the PR changes only the call sites that read the policy.
4. **Reset a compiler-level action-mode override at the start of each compile.** Not chosen. Any reset point can be missed, and the override would still live outside the compile state that already scopes the other per-run values.

## Consequences

**Positive**

- Source-only pin lookups no longer depend on compile state. The new test `TestValidateFeatureConfig` asserts that checking dry-run features does not load repository strictness.
- An `action-mode` override no longer carries over to the next workflow. `TestCompilePolicy_DirectInput` verifies that the following compile on the same compiler uses the default `uses: ./actions/setup`.
- The same invalid input produces the same validation error in normal and dry-run compiles. Compiling the same input in normal, restricted, and normal modes yields identical output for the normal case.
- The `activePolicy` branch that depended on compile state is removed.

**Negative**

- Dry-run settings are now read directly from the compiler at about 14 call sites in the package. A future dry-run check must read `c.dryRun` rather than the policy, or it can drift.
- `pinServices` reads samples from two sources (`c.useSamples` and `compileState.policy.UseSamples`). Readers must know which applies to a given lookup.
- `compileState.policy` returns zero values outside an active compile. Code that reads it before `resetForCompile` or after compilation ends will see defaults.
- The action-mode override now takes effect only after feature validation succeeds. Code that reads the action mode earlier sees the configured default.
- The change touches 18 files. Most edits are mechanical, but the validation-order change requires care in review.
