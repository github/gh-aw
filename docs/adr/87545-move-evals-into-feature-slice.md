# ADR-87545: Move `evals` into a Standalone Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #87545](https://github.com/github/gh-aw/pull/87545), [Issue #87529](https://github.com/github/gh-aw/issues/87529), [ADR-87097](./87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [ADR-87485](./87485-group-on-settings-into-feature-slice-families.md)

## Context

The experimental `evals` setting defines yes-or-no questions that run after the agent. Before this change, the setting was decoded from raw frontmatter and stored as a flattened `EvalsConfig` field on `WorkflowData`. The evals job and step builders, the metric validators in `pkg/workflow/compiler_experiments.go`, and the CLI experiment readers in `pkg/cli` all read that field directly. Issue #87529 asks for the setting to follow the feature-slice pattern from ADR-87097, so that only the slice decodes `evals` and the rest of the compiler uses its resolved value.

PR evidence:

- The new package `pkg/workflow/feature/evals/evals.go` owns `FieldName`, `Question`, `Config`, `Decode`, and the 1 to 400 question limit. It imports only `constants` and `logger`. Its value-typed `Config` exposes `HasEvals`, `HasQuestion`, and `FindQuestion`.
- `resolveSettingsFeatures` in `pkg/workflow/feature_slices.go` decodes `evals` into `FeatureSlices.Evals` and runs the existing `protected-session-capture` incompatibility check.
- `WorkflowData.Evals` is removed, and `maxWorkflowDataFields` drops from 222 to 221 in `hub_field_ratchet_test.go`.
- The CLI readers (`experiments_fetch.go`, `experiments_eval_observations.go`, `experiments_analyze_statistics.go`) take `evals.Config` instead of `*workflow.EvalsConfig`.

## Decision

1. `pkg/workflow/feature/evals` is the only code that decodes or validates the `evals` frontmatter key, in both the list form and the object form with optional `model` and `runs-on`.
2. The compiler resolves the slice once in the settings phase and stores it in `workflowData.Slices.Evals`. The evals job builder, the steps builder, and the metric validators read that value.
3. The `protected-session-capture` incompatibility check runs as part of that resolution, so it applies during compilation.
4. Consumers query the slice through `Config` methods (`HasEvals`, `HasQuestion`, `FindQuestion`), not through nil-checked pointers or local helpers such as `findEvalQuestion` and `evalQuestionDeclared`.
5. The flattened `WorkflowData.Evals` field is removed.

## Alternatives Considered

- **Keep `evals` on `WorkflowData` as `*EvalsConfig`, decoded in `pkg/workflow` (status quo).** Rejected. Every consumer keeps a raw dependency on the compiler package, and the issue asks for the setting to be decoded only in its slice. The field also keeps `WorkflowData` one field larger.
- **Keep pointer-typed evals values with nil-check wrappers in each consumer.** Rejected. ADR-87485 places query methods on the slice `Config`, and this diff replaces the duplicated `evalQuestionDeclared` and `findEvalQuestion` helpers with `Config` methods that need no nil guard.

## Consequences

**Positive**

- There is one decode and validation path for `evals`, and the question-count limit, reserved judge ID checks, and error messages live in one package.
- Consumers depend on `evals.Config` and `evals.Question` instead of the compiler's `EvalsConfig` and `EvalDefinition` types.
- `WorkflowData` loses one field, and the field ratchet drops to 221.

**Negative**

- As far as the diff shows, the CLI path decodes with `evals.Decode` directly and does not call the `protected-session-capture` check. That check runs only during workflow compilation.
- The type rename (`EvalsConfig` to `evals.Config`, `EvalDefinition` to `evals.Question`) touches many call sites and test fixtures in one change, which makes the diff harder to review.
