# Configure compiler hosts at construction and report batch warnings together

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-15
- **PR:** [#88849](https://github.com/github/gh-aw/pull/88849)
- **Issue:** [#88840](https://github.com/github/gh-aw/issues/88840)

## Context

The workflow compiler is configured by calling many individual setter methods after construction, and batch results are read through a dozen separate counter and warning getters (issue #88840).

Problems stated in the PR and issue:

- Protected verification, CLI file compilation, and editor/Wasm compilation each assemble their required mode by mutating a different subset of flags. A required safety setting is easy to miss when a new option is added.
- Immutable build options and mutable batch accumulators live on the same object, so it is unclear which fields are safe to share across workflows.
- Repository settings (protected-file exclusions, pin redirect tables, GHES compatibility) are carried on workflow data. Protected-file exclusions are written mid-render.
- Repository configuration can change during a batch. Without a shared snapshot, a worker could use different protected-file exclusions from the parent.

## Decision

Make compiler configuration immutable and supplied at construction, and return batch results as one explicit value.

- Define an immutable options configuration supplied at compiler construction, with named host profiles for standard CLI file compilation, in-memory string/Wasm compilation, and offline, read-only protected verification.
- Keep repository settings separate from the workflow. Host settings (action mode, GHES compatibility, pin redirect tables, strict, allow-action-ref, and AWF-validation flags, string-source mode) move onto host options and repository inputs.
- Supply protected-file exclusions to rendering from the same repository snapshot the host uses. A worker then uses the same exclusions as the parent even if repository configuration changes during the batch.
- Collect batch counters and warnings (warning counts, experimental notices, schedule warnings, safe-update warnings, tips, feature usage) in a batch coordinator that returns a single batch report value.
- Migrate CLI, Wasm, and verification callers to the options constructor and batch report, and remove redundant post-construction setters and individual counter getters.

Non-goals, which this decision does not change: CLI flags, summary wording, and exit codes; splitting internal compiler methods into new sub-types; moving process globals (handled separately); redesigning dry-run policy.

## Alternatives Considered

The PR and issue do not record rejected alternatives. The options below are inferred from the issue's Problem and Non-Goals sections and should be confirmed by the author.

1. **Keep post-construction setters and add per-entry-point helpers.** Each entry point would call a helper that sets its required flags. This avoids most of the migration churn, but the object stays mutable and a missed setting remains possible when a new option is added.
2. **Split the compiler into per-lifecycle sub-types.** Out of scope: the issue lists this as a non-goal.
3. **Move process globals in the same change.** Deferred: the issue states this is handled separately.

## Consequences

Positive:

- Each entry point's configuration is visible in one place. Protected verification becomes one named profile instead of a sequence of roughly eight flag and field mutations (issue #88840 example).
- Batch summary counts and warnings come from one returned report, so CLI summary output reads from a single source.
- Workers and the parent share one protected-file exclusion snapshot, so batch results do not depend on mid-batch repository configuration changes.
- Repository workflows recompile with no lock-file changes (PR body), so generated output is unchanged.

Negative:

- The change is large: 424 files and +1,880 / −2,696 lines in the PR file list. Most changed files migrate tests to the new API (PR body).
- Callers of removed setters and getters must migrate. The PR evidence does not establish whether external importers of the compiler package exist.
- The batch report becomes a contract. Future batch-level warnings must be added to it rather than to separate getters.
