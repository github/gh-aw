# ADR-87751: Add Shared Decoding and Imported-Trigger Helpers for Compiler Feature Slices

**Date**: 2026-12-12\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87748](https://github.com/github/gh-aw/issues/87748), [PR #87751](https://github.com/github/gh-aw/pull/87751), [ADR-87097](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md)

## Context

Compiler feature slices follow the pattern from ADR-87097 and each decode their own frontmatter section from raw YAML values (`map[string]any`, `[]any`, `float64`, and similar). Issue #87748 reports that the same small checks are hand-written in many slices with subtle differences:

- String lists and scalar-or-list fields are reimplemented with variations across slices.
- Integer decoding is inconsistent. The issue reports that some slices reject fractional floats and overflows while others silently truncate values such as `1.5` to `1`, naming `user-rate-limit.max` and `skip-if-match.max` as examples.
- Trigger-option slices repeat the check that treats scalar, list, or null `on:` values as having no option keys.
- Whole-expression checks and GitHub App object decoding and cloning are copy-pasted across slices.
- Non-workflow Markdown imports can carry `on: true`, and each trigger adapter repeats a guard that skips non-mapping `on:` values.

Active migration PRs touch these slices. New slices can adopt the helpers immediately. Existing slices migrate after Stage 8 Wave 01 settles; existing adapters migrate separately after Stage 8 Wave 02 and its trigger-summary work settle. Keeping adoption separate avoids conflicts with active migrations.

## Decision

Add shared helpers as an additive change, and leave existing slices and compiled lock files unchanged:

1. Create the leaf package `pkg/workflow/slicedecode` with pure decoders that take a raw value and a field name:
   - `StringList` and `StringOrList` decode string lists and scalar-or-list strings. An explicit empty list returns a non-nil empty slice.
   - `Int` decodes strictly. It rejects fractional floats, NaN and Inf, and out-of-range values rather than truncating.
   - `OnMap` unwraps a workflow's `on:` mapping. Absent, nil, string, list, and typed-nil map forms return "no options". Other types are errors. Imported frontmatter can also come from non-workflow Markdown, so the import helper skips all non-mapping values instead.
   - The package imports only `fmt`, `math`, and `slices`, so it does not depend on `pkg/workflow` or `pkg/parser`.
2. Add `actionslanguageservice.IsWholeExpression(source)`, which reports whether a string is exactly one `${{ ... }}` span without parsing the inner expression.
3. Add `githubapp.Decode(raw, field)`, which returns `nil` for nil and typed-nil maps and errors for non-object values. It applies no credential policy; callers decide. Also add `(*githubapp.Config).Clone()`, which deep-copies `Repositories` and `Permissions`.
4. Add `decodeImportedOnMappings` to `pkg/workflow/feature_slices.go`. It decodes each import's `on:` mapping in order, wraps errors with the import path, and skips non-mapping values.
5. Update contributor guidance (`DEVGUIDE.md`, `.github/skills/developer-internals/SKILL.md`, `.github/agents/developer.instructions.md`, and the `actionslanguageservice` README) to direct new feature slices to these helpers.

## Alternatives Considered

- **Keep per-slice decoders (status quo).** Each slice keeps its own type switches and edge-case rules. This keeps the integer inconsistency described in issue #87748 and repeats tests in every package. Rejected.
- **Migrate existing slices to the helpers in the same PR.** This would remove the duplicates immediately, but it would touch active migration slices and risk merge conflicts. The issue requires the change to be strictly additive. Deferred to follow-up work.
- **Place the decoders in `pkg/workflow` (for example, in `feature_slices.go`).** This is the simplest location, but the issue requires feature slices and the shared decoders to stay isolated from the compiler and parser packages. Rejected in favor of a leaf package.

## Consequences

**Positive**

- Strict integer decoding has one implementation and one test location, and new slices can reuse it.
- The `slicedecode` decoders have no compiler or parser dependency, so their unit tests run without constructing a compiler.
- Whole-expression checks, GitHub App decode and clone, and non-mapping `on:` guards are each defined once.

**Negative**

- Existing slices keep their own copies until they are migrated, so the integer truncation inconsistency remains in the codebase for now.
- Two decoding conventions coexist until migration completes, so reviewers must check which one a slice uses.
- The change adds exported API across three packages (`slicedecode`, `githubapp`, and `actionslanguageservice`) that must be maintained.

---

*Drafted by the Design Decision Gate from PR #87751 and issue #87748; reviewed by the PR author.*
