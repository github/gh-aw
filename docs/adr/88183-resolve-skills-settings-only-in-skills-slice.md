# ADR-88183: Resolve Skills Settings Only in the Skills Slice

**Date**: 2026-12-13\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88183](https://github.com/github/gh-aw/pull/88183), [Issue #88177](https://github.com/github/gh-aw/issues/88177), [shared feature-slice pattern](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md)

## Context

The top-level `skills` frontmatter section lists skill references that are installed during activation. Before this PR, its entries were handled in several places:

- Raw frontmatter validation checked `skills` separately (`validateFrontmatterSkills`).
- Central typed frontmatter parsing decoded `skills` into structured references (`parseFrontmatterReferences` and `FrontmatterConfig.SkillReferences`), a second time.
- The workflow builder copied those fields onto `WorkflowData` (`workflow_builder_frontmatter_extract.go`).
- Remote refs were pinned to commit SHAs at compile time (`resolveFrontmatterSkillRefs`), and the result was mirrored into two parallel fields (`Skills` and `SkillReferences`).

Issue #88177 notes that `skills` is read across nearly twenty files. Migrating every reader in one PR would be too large to review.

Forces:

- Only one owner should decode and validate `skills`, and file and string compilation should behave the same way.
- Existing validation errors, such as the rejection of truncated SHA refs, must not change.
- Activation builders and manifest emitters that read the compatibility fields must keep working unchanged in this PR.
- Recompiled workflows should produce no lock-file changes.
- The change should follow the feature-slice pattern used by sibling slices such as `runtimes` (ADR-88155).

## Decision

1. **Add `pkg/workflow/feature/skills` as the only decoder and validator for `skills`.** `Decode` validates the top-level section and returns a `Config` of `Reference` entries (string or object form with `github-token` or `github-app`). The package also exposes spec classification (`ParseSpec`) and SHA-ambiguity helpers.
2. **Decode in both compile paths.** `validateMainWorkflowSchemaAndEventFilters` (file) and `parseStringFrontmatter` (string) call `decodeSection(..., skills.Decode)`. The result is carried on `frontmatterParseResult.skills`.
3. **Populate the slice and compatibility fields through one adapter.** `applySkillsSlice` (`pkg/workflow/feature_skills.go`) sets `WorkflowData.Slices.Skills` and fills `SkillReferences` and `Skills` from that output.
4. **Pin through the slice.** `resolveFrontmatterSkillRefs` clones `Slices.Skills.References`, pins each non-SHA remote ref, and writes the result back with `applySkillsSlice`. The original decoded config is not modified.
   Public APIs that compile pre-parsed data first carry caller edits from the compatibility fields into the slice.
5. **Remove the duplicate decoding.** Remove the `skills` decoding from `parseFrontmatterReferences`, the matching typed fields, and the builder copy. Keep the legacy helpers in `skills_frontmatter.go` only as thin delegates (`SkillReference` alias, `looksLikeAmbiguousSHA`, `parsedSkillRefSpec`) for remaining readers.
6. **Share the credential expression policy.** The `secrets`/`needs`/`steps`/`env` expression pattern moves into `actionslanguageservice.CredentialExpressionPattern`, which the skills slice and `expression_reference_policy.go` both use.

## Alternatives Considered

- **Migrate every compiler reader to the slice in one PR.** Rejected. Roughly twenty files read `skills` (Issue #88177). One PR would mix behavior-preserving decoding with reader changes and would be too large to review safely.
- **Keep two decoders and share only the validators.** Rejected. Raw frontmatter validation and typed parsing would still decode the same section, which allows the two to drift. This PR removes that drift.
- **Keep decoding in the `workflow` package and move only the types into the slice.** Rejected. Decode and validation logic would stay split from the slice's types, and the slice could not be the single owner of `skills` semantics.

## Consequences

**Positive**

- There is one decoder and one validation path for `skills`, shared by file and string compilation.
- Validation behavior and error messages are preserved and covered by slice unit tests (`feature/skills/skills_test.go`) and compiler tests (`feature_skills_test.go`).
- Compile-time SHA pinning writes to the slice and its compatibility mirrors together, so they cannot drift within a compile.
- Readers outside this PR need no changes in this PR.

**Negative**

- Two representations coexist until the follow-up PR (#88177 scope): the `skills.Config` slice and the legacy `Skills`, `SkillReferences`, and `parsedSkillRefSpec` views. They could drift if a later change updates only one.
- Legacy helpers remain as delegates in `skills_frontmatter.go`, which adds indirection until the plugins and readers migrate.
- The credential expression pattern now lives in `actionslanguageservice`. Any other caller of that pattern is coupled to the new location.

Generated by the Design Decision Gate and reviewed by the PR author. Pre-push validation confirmed no lock-file drift and passing focused Wasm tests.
