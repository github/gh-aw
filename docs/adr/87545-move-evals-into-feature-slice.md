# ADR-87545: Move `evals` into a Standalone Feature Slice

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #87545](https://github.com/github/gh-aw/pull/87545), [Issue #87529](https://github.com/github/gh-aw/issues/87529), [ADR-87097](./87097-introduce-feature-slices-with-pre-activation-skip-conditions.md), [ADR-87485](./87485-group-on-settings-into-feature-slice-families.md)

## Context

The experimental `evals` setting defines yes-or-no questions that run after the agent. Before this change, the setting was decoded from raw frontmatter and stored as a flattened `EvalsConfig` field on `WorkflowData`. The evals job and step builders, the metric validators in `pkg/workflow/compiler_experiments.go`, and the CLI experiment readers in `pkg/cli` all read that field directly. Issue #87529 asks for the setting to follow the feature-slice pattern from ADR-87097, so that only the slice decodes `evals` and the rest of the compiler uses its resolved value.

## Decision

1. `pkg/workflow/feature/evals` decodes and validates only its own section, in both the list form and the object form with optional `model` and `runs-on`. Evals remain main-workflow-only; the job builder renders the preserved runner YAML.
2. The compiler resolves the slice once in the settings phase and stores it in `workflowData.Slices.Evals`. The evals job builder, the steps builder, and the metric validators read that value.
3. The `protected-session-capture` incompatibility check runs as part of that resolution, so it applies during compilation.
4. Consumers query the slice through `Config` methods (`HasEvals`, `HasQuestion`, `FindQuestion`), not through nil-checked pointers or local helpers such as `findEvalQuestion` and `evalQuestionDeclared`.
5. The flattened `WorkflowData.Evals` field is removed.

## Alternatives Considered

- **Keep `evals` on `WorkflowData` as `*EvalsConfig`, decoded in `pkg/workflow` (status quo).** Rejected. Every consumer keeps a raw dependency on the compiler package, and the issue asks for the setting to be decoded only in its slice. The field also keeps `WorkflowData` one field larger.
- **Keep pointer-typed evals values with nil-check wrappers in each consumer.** Rejected. ADR-87485 places query methods on the slice `Config`, and this diff replaces the duplicated `evalQuestionDeclared` and `findEvalQuestion` helpers with `Config` methods that need no nil guard.
- **Pass full frontmatter to the decoder.** Rejected. The shared decoder contract passes only the feature section, which keeps the package independent of other settings.

## Consequences

**Positive**

- There is one decode and validation path for `evals`, and the question-count limit, reserved judge ID checks, and error messages live in one package.
- Consumers depend on `evals.Config` and `evals.Question` instead of the compiler's `EvalsConfig` and `EvalDefinition` types.
- `WorkflowData` loses one field, and its field-count cap drops by one.

**Negative**

- The `protected-session-capture` check needs workflow context and stays in the compiler rather than the standalone decoder.
- The type rename (`EvalsConfig` to `evals.Config`, `EvalDefinition` to `evals.Question`) touches many call sites and test fixtures in one change, which makes the diff harder to review.

Reviewed by the PR author.
