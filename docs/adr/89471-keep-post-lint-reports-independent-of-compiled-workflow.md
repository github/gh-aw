# ADR-89471: Keep Post-Lint Reports Independent of the Compiled Workflow

**Date**: 2026-12-16
**Status**: Draft
**Pull Request**: #89471
**Related Issue**: #89443

## Context

After a workflow compiles, the compiler publishes three kinds of notice: the implicit default model-routing notice, the `model: auto` deprecation/auto-routing warning, and the safe-update warning. Publication happens only after lint diagnostics are written, and in batch or worker compilation it may be queued and run later.

Before this PR, the publish closure in `compileWorkflowData` captured the live `*WorkflowData` pointer. At publish time it re-read `Engine.ID`, `Engine.ModelRouting`, and `ModelPolicy.AutoRouting` from that pointer. The caller can reuse these nested settings before a pending result is accepted. The PR's worker test changes `data.Engine.ID` and `data.ModelPolicy.AutoRouting.AuthoredModel` after the worker outcome is captured, which shows the coupling.

Issue #89443 requires that a pending report depend only on facts captured at generation time. Changing a caller-owned setting must not change it. Discarded work and failed lint reporting must contribute no notices, counters, or generated-action usage. Quiet, batch, and direct modes must stay consistent.

The PR body does not state the issue's documentation criterion ("document what is captured before reporting"). That part is not addressed by the PR evidence available to this gate.

## Decision

Capture the report inputs as values at compile time in a small `postLintReport` value:

- `implicitEngine`: the engine ID, set only when model routing is implicit, decided at compile time.
- `autoRouting`: a copy of the `AutoModelRoutingOutcome`, when present.
- `safeUpdateViolation`: the error text from `EnforceSafeUpdate`, when present.

`publish(c)` then uses only these fields, along with `markdownPath`, and applies quiet/batch policy, warning counting (`emitCountedWarning`), and generated-action marking on the accepting compiler. The report functions now take the resolved values (`reportDefaultModelRouting(engineID, ...)`, `reportAutoModelRouting(outcome, ...)`) instead of the workflow.

## Alternatives Considered

1. **Deep-clone the whole `WorkflowData` into the worker outcome and keep the current publish logic.** This would isolate the report from later mutation. It copies much unrelated state and keeps reports tied to the workflow graph's shape, so future report kinds would still depend on it.
2. **Keep the closure over `workflowData` and rely on callers not to mutate it.** This is the current behavior, which the issue and the new test show to be unsafe. It is rejected.

## Consequences

### Positive

- Pending reports are immune to later changes in caller-owned settings, as the new `TestCompilerWorkerPostLintReport` checks.
- Implicit-routing eligibility is decided once, at compile time, instead of again at publish time.
- Failed lint and discarded work produce no later notices, counters, or generated-action usage, as `TestCompilerWorkerLintFailureSkipsPostLintReport` checks.

### Negative

- `postLintReport` must be extended by hand when a new report needs compile-time state, so the struct can drift from what publication needs.
- `new(*outcome)` copies `AutoModelRoutingOutcome` by value. If that type has reference-typed fields (slices, maps, or pointers), they still share memory with the workflow. This was not verified from the diff and should be checked before acceptance.
