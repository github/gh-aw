# ADR-87574: Fold `on.reaction` into the Activation Feedback Slice

**Date:** 2026-12-12
**Status:** Accepted
**Deciders:** rabeckett (PR author)
**Pull Request:** #87574
**Related Issue:** #87567 (closed by this PR)
**Related ADR:** ADR-87445 (this ADR refines its package-ownership decision for `on.reaction`)

## Context

ADR-87445 moved `on.reaction` into a standalone feature slice, `pkg/workflow/feature/reactions`, with its own `Slices.Reactions` field, its own resolve call (`resolveReactions`, in `pkg/workflow/feature_reactions.go`), and its own dry-run call. At the same time, `on.status-comment` and `on.issues.lock-for-agent` live in `pkg/workflow/feature/activationfeedback`.

All three settings are configured under `on:` and disabled in dry-run mode. Reactions and status comments also have defaults for command triggers.

Because `on.reaction` sits in a separate slice, that lifecycle is split across two fields, two resolve calls, and two dry-run calls (`compiler_development.go` disables both `Slices.Reactions` and `Slices.ActivationFeedback`). Central slash-command routing also calls separate reaction and status-comment resolvers. The reactions package also keeps deprecated aliases (`workflow.ReactionType` and `workflow.ReactionType*`) in `pkg/workflow`. Nothing in the repository uses them.

Issue #87567 asks for a mechanical cleanup that puts the whole `on.*` trigger-feedback family in one slice.

## Decision

Make `pkg/workflow/feature/activationfeedback` the single owner of trigger feedback under `on:`, including `on.reaction`:

- **Types and decoding:** `activationfeedback.Config` gains a `Reaction ReactionConfig` field. `ReactionType` constants, `ReactionConfig`, and the scalar and object decoders for `on.reaction` move into `activationfeedback`. The package remains a standalone leaf with plain value types and no I/O. Decode reactions before status comments to preserve which error is reported when both are invalid.
- **Defaults:** `activationfeedback.Resolve(cfg, hasCommandTrigger)` sets reaction to `eyes` and status comments to enabled in one pass when a command trigger is present. An explicit `none` stays disabled.
- **Dry run:** `Config.DryRun()` disables the reaction type, reaction cleanup, status comments, and issue locking in one method.
- **Compiler wiring:** `Slices.ActivationFeedback` is the only feature-slice field for these settings. The activation reaction step, the conclusion cleanup step, and central routing (`resolveCentralizedEventFeedback`) all read it.
- **Removals:** Delete `pkg/workflow/feature/reactions`, `pkg/workflow/feature_reactions.go`, the `Slices.Reactions` field, and the unused deprecated `ReactionType*` aliases in `pkg/workflow`.

This supersedes the package-ownership decision in ADR-87445 for `on.reaction`. ADR-87445's rule that `Resolve` runs after command triggers are known still holds.

## Alternatives Considered

1. **Keep the standalone reactions slice (ADR-87445 as-is).** Rejected. Reaction and status-comment behavior stay split across two fields, two resolve calls, two dry-run calls, and two routing resolvers, even though they share one lifecycle. The benefit is that no tests need to change.
2. **Keep the deprecated `ReactionType*` aliases in `pkg/workflow` for one release.** Not chosen. Keeping them would leave dead exported names in the package. The cost is that any external importer of those names breaks immediately. The PR chooses removal on the basis that nothing in the repository uses them.

## Consequences

### Positive

- One field (`Slices.ActivationFeedback`), one resolve call, and one `DryRun()` method cover all trigger-feedback settings under `on:`.
- Reaction and status-comment routing share the same event switch (`resolveCentralizedEventFeedback`).
- Unused exported aliases are removed, which shrinks the `pkg/workflow` surface.

### Negative

- Exported identifiers in `pkg/workflow` (`ReactionType` and the `ReactionType*` constants) are removed. Any external importer of those names will fail to compile.
- Output parity depends on resolving the `eyes` default after command triggers are known. `resolveTriggerFeatures` remains the explicit phase for trigger-dependent settings.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
