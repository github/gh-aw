# ADR-87445: Move `on.reaction` into a Feature Slice

**Date:** 2026-12-12
**Status:** Draft
**Pull Request:** #87445
**Related Issue:** #87434 (closed by this PR)

## Context

`on.reaction` was decoded inside the trigger parser (`trigger_parser.go`), stored as five flattened fields on `WorkflowData`, defaulted to `eyes` during trigger finalization when a slash or label command trigger is present, and suppressed by two separate dry-run helpers (`dryRunWorkflowData` and the central dry-run override). Three consumers read those fields directly: the activation reaction step, the conclusion cleanup step, and centralized slash command routing (`resolveCentralizedEventReaction`).

Issue #87434 asks for this behavior to move into a standalone feature slice, following the feature-slice pattern in the developer guide. Earlier slice work (ADR-87097, ADR-87346) established the precedent. This is the first activation-side migration and the first slice whose default depends on another feature (command triggers).

## Decision

Make `pkg/workflow/feature/reactions` the single owner of `on.reaction` semantics:

- **Decoding and validation:** `reactions.Decode` accepts the scalar form (reaction name, including `none`, or integer `+1`/`-1`) and the object form (`type`, `issues`, `pull-requests`, `discussions`, `remove-on-complete`). Error messages are unchanged.
- **Defaults:** `reactions.Resolve(cfg, hasCommandTrigger)` sets `eyes` when a command trigger is present and no reaction was configured (including an explicit `none`).
- **Dry run:** `Config.DryRun()` disables reactions and completion cleanup in one place.
- **Compiler adapter** (`pkg/workflow/feature_reactions.go`): `resolveReactions` reads `on.reaction` from parsed frontmatter, passes command-trigger presence as a plain boolean, and stores the result in `WorkflowData.Slices.Reactions`. The activation reaction step, conclusion cleanup step, and central slash command routing all consume that resolved value.
- **Cleanup:** Remove the five flattened reaction fields, raw `on.reaction` decoding from the trigger parser, and the reaction-specific dry-run overrides.

The slice never reads trigger settings directly. The compiler supplies that fact.

## Alternatives Considered

1. **Keep the flattened fields and trigger-parser decoding (status quo).** Rejected. Decoding, defaulting, and dry-run rules stay split across the trigger parser, trigger finalization, two dry-run helpers, and the central routing code. Its advantage is zero test churn.
2. **Let the reactions slice read trigger settings from frontmatter directly.** Rejected. It would couple the slice to trigger parsing. Passing "command trigger present" as a boolean keeps the slice's inputs explicit and testable in isolation.
3. **Migrate only defaults and dry-run rules, leaving decoding in the trigger parser.** Rejected. It would still split the reaction contract across two packages, and the decoder is the part most in need of unit coverage.

## Consequences

### Positive

- One decode point for `on.reaction`. Scalar/object decoding, validation errors, command-trigger defaults, and dry-run behavior are unit-tested in `reactions_test.go` (188 lines added).
- Activation, conclusion, and central routing read one resolved value, so they cannot disagree about the reaction type or target groups.
- Dry-run suppression becomes a single `Config.DryRun()` method instead of two helpers.

### Negative

- Broad test churn: about 15 existing test files change from `AIReaction`/`Reaction*` literals to `Slices: FeatureSlices{Reactions: reactions.Config{...}}`.
- The `eyes` default depends on `resolveReactions` running after command triggers are parsed. Reordering the compiler would silently drop the default. Golden parity tests (compiled workflow and Wasm output, per the PR description) are the main guard against this.
- Compiled output must stay byte-identical across the activation, conclusion, and routing paths. The PR relies on golden tests to detect drift; this ADR does not add independent verification.

## Evidence Notes

- Drafted from PR body, PR file list (32 files, including new `feature/reactions/reactions.go` and `feature_reactions.go`), and the closed-by issue #87434 body.
- Context not inferable from PR evidence: none that blocks the decision.
- Tests were not run as part of drafting this ADR.
