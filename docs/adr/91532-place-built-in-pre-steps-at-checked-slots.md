# ADR-91532: Place Built-in Pre-Steps at Checked Setup Slots

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: PR author (drafted by Design Decision Gate; to confirm)\
**Related**: PR #91532, issue #91526, ADR-91515, ADR-91463, ADR-91514

## Context

Built-in jobs (pre-activation, activation, agent, detection, safe outputs, evals, unlock, upload assets, and upload code coverage) emit framework setup steps followed by masks, downloads, and other generated work. Author `pre-steps` were previously inserted by locating the boundary in the generated YAML text (an `id: setup` line, and an `id: admission` line when admission is enabled).

Issue #91526 identifies the risk: regrouping generated text can move author pre-steps ahead of a download or other work. Activation pre-steps must also run after admission when admission is enabled. Imported `pre-activation` and `pre_activation` hooks can be spelled differently, so their encounter order across the two aliases must be preserved.

Custom jobs and jobs without framework setup keep their existing hook placement. This is a non-goal for this decision.

## Decision

- Built-in jobs with framework setup record a named `builtinPreStepsSlot` (a `jobStepSlot`) immediately after the setup group, through `setupResult.preStepSlots()`. Masks and downloads are emitted after this slot.
- On activation, the slot is placed after the admission step, so pre-steps run only after admission succeeds.
- `applyBuiltinJobPreSteps` inserts pre-steps at the recorded slot. For jobs where `requiresPreStepsSlot` is true, a missing slot is a compiler error. The compiler does not fall back to a text search.
- Jobs without framework setup keep the earliest-boundary insertion, which no longer takes an admission flag.
- Imported and local `pre-activation` / `pre_activation` pre-steps are merged in encounter order by `mergePreActivationAliasHooks`, without merging their regular steps, outputs, or protected fields.
- The JSON schema and documentation describe `setup-steps` and `pre-steps` in terms of this built-in order.

## Alternatives Considered

1. **Keep text-boundary search and add more patterns.** Extending the search for admission and other IDs keeps the placement tied to how generated text is split, which is the failure mode in issue #91526. Rejected.
2. **Fall back to text search when no slot is recorded.** This keeps older builders working without changes, but a migrated job could then silently regress to the unsafe placement. Rejected in favor of a compile-time error, as the issue's acceptance criteria require.

## Consequences

### Positive

- Placement is fixed when the steps are built. Later masking or download work cannot move the boundary, and tests cover equivalent setup stored as one fragment or as several.
- Pre-activation hooks from imports and local workflow definitions run in encounter order across both alias spellings.

### Negative

- Every new built-in job builder that emits framework setup must record a slot through `preStepsSlot`/`preStepSlots()`. A missing slot fails compilation, which adds a requirement for contributors.
- `requiresPreStepsSlot` must be maintained as built-in jobs are added. The signature change to `insertPreStepsAtEarliestBoundary` and the new `coverageNeedsSetup` helper expand the internal surface.
- The schema, `DEVGUIDE.md`, and `steps-jobs.md` wording must stay aligned with the ordering behavior.
