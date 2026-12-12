# ADR-87758: Consolidate Duplicated Feature-Slice Decoding Helpers onto Shared Helpers

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87757](https://github.com/github/gh-aw/issues/87757), [PR #87758](https://github.com/github/gh-aw/pull/87758), [ADR-87751](87751-add-shared-decoding-and-imported-trigger-helpers.md), [ADR-87097](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md)

## Context

ADR-87751 added shared decoding helpers (`pkg/workflow/slicedecode`, `githubapp.Decode` and `(*githubapp.Config).Clone()`, and `actionslanguageservice.IsWholeExpression`) and deliberately left existing feature slices unchanged. It deferred their migration to follow-up work and noted that existing slices should migrate after Stage 8 Wave 01 settles.

Feature slices written before those helpers existed still carry private copies of the same logic:

- String-list and scalar-or-list decoding.
- Strict integer decoding. Some integer fields silently truncate fractional floats and overflow (for example `on.skip-if-match.max`, `on.skip-if-no-match.min`, `user-rate-limit.max-runs-per-window`, and `user-rate-limit.window`), while `checkout.fetch-depth` and `network.hosted-web.max-uses` already reject them. Issue #87757 reports this inconsistency.
- `on:` section unwrapping for trigger-option slices.
- Whole-expression detection and GitHub App object decoding and cloning.

PR #87758 (which fixes #87757) touches 14 feature-slice packages and their unit tests. It does not modify workflow adapter files or lock files. The PR body reports that all 379 workflows recompile with zero lock-file drift. The PR evidence does not show whether Stage 8 Wave 01 has settled.

## Decision

Migrate the existing feature-slice packages to the shared helpers from ADR-87751 and remove their private copies of string-list, scalar-or-list, integer, `on:` unwrapping, whole-expression, and GitHub App decode and clone logic.

1. Integer fields use `slicedecode.Int`, which rejects fractional, NaN, Inf, and out-of-range values instead of truncating them.
2. Each slice keeps its own domain validation, feature-specific error examples, custom empty-item rules, and permissive fallback policies. For example, `mcp-scripts` timeout decoding keeps its duration-string and default fallback behavior.
3. Changes stay inside the feature-slice packages and their tests, so workflow adapters and lock files are unchanged.

## Alternatives Considered

- **Keep per-slice helpers (status quo).** Each slice keeps its own type switches. The integer truncation inconsistency from issue #87757 remains, and duplicated tests stay in every package. Rejected.
- **Migrate but keep lenient integer decoding per field.** Behavior stays identical for existing workflows, but the inconsistency that issue #87757 asks to remove stays in place. Rejected.
- **Defer migration until Stage 8 Wave 01 settles (as ADR-87751 suggested).** This avoids conflicts with active migration work, but leaves the duplication in place for longer. Open: confirm before merge whether Wave 01 has settled or whether this PR should wait.

## Consequences

**Positive**

- Each shared rule (strict integers, string lists, `on:` unwrapping, whole-expression checks, GitHub App clone) has one implementation.
- Integer fields behave consistently across slices, and the PR adds regression tests for fractional and out-of-range values.
- Lock-file output is unchanged, as the PR's recompilation check shows.

**Negative**

- This is a user-visible behavior change. Workflows that set a previously lenient integer field to a fractional or out-of-range value (for example `skip-if-match.max: 3.9`) now fail to compile instead of truncating. Authors must update their frontmatter.
- The change spans 14 packages in an area that ADR-87751 flagged as having active migrations, so merge conflicts with in-flight slice work are possible.

---

*Drafted by the Design Decision Gate from PR #87758, issue #87757, and ADR-87751. Pending review by the PR author.*
