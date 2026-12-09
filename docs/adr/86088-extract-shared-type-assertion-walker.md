# ADR-86088: Extract Shared Type-Assertion Walker for Type-Assertion Linters

**Date**: 2026-12-08
**Status**: Draft
**Deciders**: Not recorded (automated duplicate-code refactor; reviewer to confirm)
**Related**: [PR #86088](https://github.com/github/gh-aw/pull/86088)

## Context

Three type-assertion linters (`typeassertionnil`, `typeassertionokdiscarded`, and `uncheckedtypeassertion`) each carried a near-identical skeleton of about 45 lines. Each one loaded the nolint and generated-file indexes, loaded the per-package parent maps, built a `TypeAssertExpr` node filter, ran a preorder walk, skipped type-switch guards (`Type == nil`), skipped generated files, and resolved the per-file parent map. Each linter also had its own wrapper around `astutil.TwoValueTypeAssertionOKIdent`.

Duplicated skeletons can drift apart without any compile error. A change to generated-file handling, parent lookup, or type-switch guard handling had to be made in three places, and a nil-parent-map edge case could be fixed in one copy and missed in the others. The PR also reports 18 overlapping 9-line windows between two of the linters.

## Decision

Move the shared walk into `pkg/linters/internal/analyzerutil/typeassert.go` and have each linter supply only its own detection and reporting logic:

- `ForEachTypeAssertion(pass, fn)` performs the shared setup and filtering. It skips type-switch guards and generated files, and it attaches the file's parent map to each visit.
- `TypeAssertion` carries `Expr`, `Pos`, `NoLint`, and `Parents`.
- `TwoValueOKIdent()` returns `(nil, false)` when parent information is unavailable, which keeps the nil-parents behavior of the original code.
- `IsSuppressed(name)` wraps the per-linter nolint check.

Each analyzer keeps its own name, its own nolint directive, and its own diagnostic message. The checks run in the same order as before, so the set of reported diagnostics does not change.

## Alternatives Considered

1. **Keep the three copies and rely on review to keep them in sync.** This needs no code movement, but every future change to the shared rules must be repeated three times, and the drift risk stays.
2. **Merge the three analyzers into one pass that emits all three diagnostics.** This removes the duplication, but each linter is currently enabled, named, and suppressed separately through its own nolint directive. Merging them would change that public surface, which goes beyond removing duplicate code.
3. **Share only the filter and return raw nodes, without a callback.** This keeps the helper smaller, but each analyzer would still have to repeat the parent-map lookup and the nil-parents guard. The chosen callback form puts those rules in one place.

## Consequences

- **Positive**: Generated-file handling, parent-map lookup, and type-switch guard handling are defined once. A nil-parent-map fix now applies to all three linters.
- **Positive**: The three linters now contain only detection and reporting logic. The change removes about 156 net lines (56 added, 212 deleted, including the new helper file).
- **Negative**: The callback-based helper adds one layer of indirection to each linter. Readers must check `analyzerutil/typeassert.go` to see the shared filtering.
- **Negative**: All three analyzers now depend on the helper's filtering behavior. A change there affects every type-assertion linter at once, which is intended but raises the review bar for future edits.

*ADR drafted by the Design Decision Gate from PR #86088 evidence. Review and complete the Context and Alternatives before merging.*
