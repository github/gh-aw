# ADR-92320: Read Structured Steps Wherever a Job's Steps Are Read

**Date**: 2026-12-23\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92320, issue #92316, ADR-91668 (keep a job's generated steps private), ADR-91554 (give generated steps final settings)

## Context

A job can hold steps in two forms: authored text fragments (`LegacyText`) and typed structured steps (`actions.Step`) that are lowered and rendered later. Structured steps were added late in the build, so code that ran earlier, such as secret redaction, token binding, duplicate-name checks and interpolation reference checks, read only the text steps and missed the structured ones.

Examples from the PR and issue #92316:

- A step using `${{ secrets.DEPLOY_KEY }}` moved from text to a structured step would drop out of the list of secrets hidden in logs.
- A structured step placed after an App token is minted would not receive the default token that its text equivalent receives.

The agent job is still written mostly as text, so structured steps must be inserted at complete step boundaries inside that text. The change must leave lock files and warnings unchanged, and must not convert existing steps.

## Decision

Keep structured and text steps in one `jobsteps.List` and make every reader use that list, including the readers that run before late steps are placed.

- `jobsteps.Generated` wraps a compiler-owned structured step. `GeneratedOptions` marks compiler-owned checkouts and the default-token environment entries that may be rebound.
- Agent-job insertions are recorded as `agentInsertion` values at a byte offset. `stepSlots` turns each offset into a named `jobsteps.Slot` at a complete step boundary, and `fillSteps` fills that slot before the YAML is rendered.
- Readers that need the full view use `job.stepsForInspection()`. It returns the job's list plus the structured steps from `job.Actions`. Secret redaction, interpolation references and dry-run output references use this view.
- Token binding, permissions, duplicate names, step IDs and checkout origins are computed from the same list, so one step gives the same result whether it is written as text or as a structured step.

## Alternatives Considered

- **Convert all text steps to structured steps first.** This would give one form everywhere, but it is out of scope for this change (issue #92316 lists converting existing steps as a non-goal). It would also change more rendered output and raise the risk of lock-file churn.
- **Run each reader twice, once before and once after late steps are added.** This keeps the current list shape, but every reader must know about both passes and the results can drift. Secret and token rules would then be implemented twice.
- **Keep structured steps in a separate list and merge them only at render time.** This leaves redaction, token binding and duplicate checks unchanged, so they still miss the structured steps, which is the bug being fixed.

## Consequences

**Positive**

- Secret redaction, token binding, permissions, duplicate names and step IDs give the same result for the same step in either form.
- The PR body reports that all 384 workflows recompile with no lock-file changes, and tests compare one step written both ways.

**Negative**

- `jobsteps` gains more state to keep in sync: slot offsets, checkout origins, generated-option token fields and `agentInsertion` positions.
- Readers now have two views, `job.steps` and `job.stepsForInspection()`. Choosing the wrong one can reintroduce the bug, and the compiler does not enforce the choice.
- Agent-job insertions are still computed from byte offsets in the text buffer, which is fragile if the text generation order changes.

Drafted by the Design Decision Gate from PR evidence. The author should confirm the context, alternatives and consequences before merging.
