# ADR-87733: Resolve Command Triggers Only in the Commands Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87727](https://github.com/github/gh-aw/issues/87727), [PR #87733](https://github.com/github/gh-aw/pull/87733)

## Context

`on.slash_command` (and its deprecated alias `on.command`) and `on.label_command` are coupled trigger-level command systems. Before this change, their handling was split across three places:

- Raw frontmatter extractors `extractCommandConfig` and `extractLabelCommandConfig` in `pkg/workflow/frontmatter_extraction_yaml.go` decoded the settings (names, events, strategy, placeholder, `remove_label`).
- Trigger-parser helpers `parseCommandTriggerFromOnMap` and `parseLabelCommandFromOnMap` in `pkg/workflow/trigger_parser.go` performed event-conflict checks and defaulted names.
- A central dry-run override in `pkg/workflow/compiler_development.go` cleared `LabelCommandRemoveLabel`.

Results were carried on ten flat `WorkflowData` fields (`Command*`, `LabelCommand*`). Forces on the design:

- The feature-slice pattern expects a feature's settings to be decoded and validated inside its own slice, not from raw frontmatter or shared trigger helpers. Sibling ADRs (for example ADR-87587 for `mcp-scripts`) follow the same approach.
- Downstream readers (activation, conclusion, and the centralized dispatcher builders) consume the flat fields. Migrating them in the same PR would widen review scope, so the migration is split across two PRs.
- Issue #87727 requires that only the commands slice decodes these keys during compilation, that the slice has unit tests, and that recompiling repository workflows produces no lock file changes.

## Decision

Move decoding, validation, dispatch-strategy resolution, default naming, placeholder handling, and dry-run label-removal suppression for `on.slash_command`, `on.command`, and `on.label_command` into a new package, `pkg/workflow/feature/commands`:

- `Decode(onSection any) (Config, error)` decodes the `on:` section. It accepts the string and object forms, `events`, `strategy` (`centralized` or `decentralized`), `placeholder`, and `remove_label`, which defaults to `true`.
- `Resolve(cfg Config, opts ResolveOptions) (Config, error)` applies the default name from the markdown file, validates event conflicts (`issues`, `issue_comment`, `pull_request`, `pull_request_review_comment` for slash commands; `issues`, `pull_request`, `discussion` for label commands) unless the strategy is centralized or decentralized, and attaches non-command events.
- `Config.DryRun()` suppresses automatic label removal. It is the only dry-run rule the commands slice owns.
- The resolved value is stored in `WorkflowData.Slices.Commands` (`pkg/workflow/feature_slices.go`) by the adapter `resolveCommands` in `pkg/workflow/feature_commands.go`. The adapter also keeps the ten legacy compatibility fields populated through `syncCommandsCompatFields`. `applyDryRunCommands` replaces the central override.
- The deprecation warning for `on.command` is emitted by the adapter, not by the decoder.
- The legacy extraction helpers and the trigger-parser command functions are removed. `parseOnSection` now calls `resolveCommands` and `finalizeNonCommandOnSection`.

The slice performs no file or network I/O and does not import the compiler.

## Alternatives Considered

1. **Move only validation into the slice and keep raw extraction in the compiler.** This is a smaller diff. Decoding would still be split between frontmatter extractors and the slice, which is the pattern the feature-slice approach is meant to remove.
2. **Migrate all downstream readers to `Slices.Commands` and delete the ten compatibility fields in this PR.** This removes the duplicate representation sooner, but it broadens review to activation, conclusion, and dispatcher builders. The PR defers that work to a follow-up.
3. **Keep the label-removal dry-run rule in the central compiler override.** This keeps all dry-run rules in one file, but it leaves a command-specific rule outside the owning feature.

## Consequences

**Positive:**

- One package owns decoding, conflict validation, strategy resolution, defaults, and dry-run label suppression for both command triggers.
- Duplicated extraction and parser logic is removed from `frontmatter_extraction_yaml.go`, `trigger_parser.go`, and `comment.go`.
- Dry-run label suppression is expressed as a slice method, so it can be tested in isolation.
- The PR's stated acceptance criteria are identical validation errors and identical compiled output. The new unit tests in `commands_test.go` and `feature_commands_test.go` cover shorthand and object forms, conflicts, strategies, defaults, and dry-run behavior.

**Negative:**

- Until the follow-up migration, `WorkflowData.Slices.Commands` and the ten compatibility fields hold the same data. `syncCommandsCompatFields` must keep them in step.
- Event-type checks moved from `parser.IsNonConflictingCommandEvent` and `parser.IsLabelOnlyEvent` into the slice as `hasOnlyAllowedEventTypes`. Behavioral parity relies on the new tests and the existing compile tests, not on a side-by-side comparison.
- The `ParseCommandEvents` wrapper in `comment.go` is kept, so there are two entry points for event parsing until readers migrate.

---

*Drafted by the Design Decision Gate for PR #87733 from PR diff evidence. Review and complete before merging.*
