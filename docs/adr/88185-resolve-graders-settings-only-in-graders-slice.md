# Resolve graders settings only in the graders feature slice

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-13
- **PR:** [#88185](https://github.com/github/gh-aw/pull/88185)
- **Issue:** [#88176](https://github.com/github/gh-aw/issues/88176)

## Context

The top-level `graders` frontmatter configures built-in and custom session graders. It was handled in several places. Imported grader settings were serialized by the import accumulator into a `MergedGraders` JSON-lines string and deep-merged into a patched copy of the raw frontmatter before decoding. The central typed settings also carried a `graders` copy that nothing read. Seventeen files read the resolved graders configuration, so compiler readers are deferred to a follow-up PR and the existing compatibility field on workflow data must stay populated.

## Decision

Move decoding, validation, and ordered import merging for `graders` into `pkg/workflow/feature/graders`:

- `Decode` reads one workflow's partial `graders` section, including the zero-config `{}` form and explicit `null` per grader.
- `Resolve` deep-merges imported declarations in import order, applies the main workflow on top, applies built-in defaults, and validates the merged definitions once. An explicit `null` discards earlier overrides for that grader; an empty mapping leaves them in place.
- The removed `graders.operational-value.run` key still fails compilation with migration guidance to `graders.operational-value.script`.

A compiler adapter writes the slice's resolved output into the existing graders field on workflow data. Raw-frontmatter patching for imported graders, the import resolver's `MergedGraders` producer, and the unused central typed `graders` field are removed.

## Alternatives Considered

1. **Keep the JSON-lines import merge and move only validation.** The accumulator would still serialize graders into strings and the slice would re-parse them. Override precedence would stay split between raw-map patching and slice code.
2. **Migrate all readers to the slice and delete the compatibility field in the same PR.** This removes the duplicate representation immediately, but it touches the seventeen reader files and widens the review. The linked issue splits the work into two PRs to keep each reviewable.

## Consequences

Positive:

- One decoder and one merge path own `graders`. Partial per-grader overrides from imports and the main workflow resolve in declaration order before validation.
- Compilation no longer mutates raw frontmatter for graders, and the unused central typed copy is removed.

Negative:

- The compatibility field on workflow data remains until the follow-up reader-migration PR, so two representations of the same configuration coexist temporarily.
- The slice owns the merge semantics, including explicit `null` resets. Its unit tests cover these semantics, and pre-push validation found no workflow lock file changes.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
