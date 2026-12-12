# ADR-87785: Resolve Per-Run Engine Budget Limits in a Budgets Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87775](https://github.com/github/gh-aw/issues/87775), [PR #87785](https://github.com/github/gh-aw/pull/87785), [ADR-87751](87751-add-shared-decoding-and-imported-trigger-helpers.md), [ADR-87758](87758-consolidate-feature-slice-decoding-helpers.md)

## Context

Six per-run engine budget and safeguard limits (`max-turns`, `max-runs`, `max-ai-credits`, `max-turn-cache-misses`, `max-tool-denials`, and `max-tool-calls`) are currently handled in several places:

- Six separate fields on the central typed settings, with a custom JSON pass for `max-ai-credits`.
- Six JSON-encoded first-wins fields on the import resolver (`ImportsResult`, `importAccumulator`).
- Re-parsing of those JSON strings in the engine config helpers (`applyEngineBudgetImportDefaults`, `applyImportedMaxToolCalls`, `applyMainWorkflowEngineOverrides`).
- Dry-run patching of `max-ai-credits` inside the daily AI credit helper, which edits raw frontmatter.

The same rules (integer, `K`/`M` suffix, `-1` disable sentinel, and Actions expression forms; main-workflow-wins precedence; first-import-wins precedence) are therefore duplicated across these layers. Issue #87775 asks for these limits to be resolved in a single feature slice. Because the existing compatibility readers (AWF, engine, and metadata) depend on the current fields, the migration is split into two PRs to keep each reviewable.

## Decision

Create a `budgets` feature slice (`pkg/workflow/feature/budgets`) that owns:

1. Decoding of all six limits for the main workflow and each import, including integers, K/M suffixes, `-1`, and expressions.
2. Resolution of main-workflow, `engine.*`, and ordered import precedence, producing a single `budgets.Config`.
3. Dry-run conversion of an explicit daily AI credit limit into a per-run `max-ai-credits` budget, without patching raw frontmatter.

In this PR, the compiler adapter passes the slice's resolved values into engine config and keeps the existing compatibility fields populated for AWF, engine, and metadata readers. The six import-resolver fields and their central typed settings fields are deleted, and the hub struct field-count ratchets are lowered to match. The follow-up PR switches those readers to the slice directly.

## Alternatives Considered

- **Keep per-layer decoding (status quo).** The six limits keep their import-resolver JSON strings, central typed fields, engine helper re-parsing, and dry-run patching. This leaves the same rules in four places and keeps the raw-frontmatter mutation in the dry-run path. Rejected.
- **Resolve only in the engine config layer.** Import precedence would stay on the import resolver, and dry-run conversion would stay in the daily AI credit helper. This moves less code, but the rules remain split across the import and engine layers. Rejected.
- **Switch all readers in one PR.** This removes the compatibility fields immediately, but the diff spans AWF, engine, and metadata readers and is harder to review. Deferred to a follow-up PR.

## Consequences

**Positive**

- One decode and precedence path covers all six limits, and the dry-run credit-limit conversion is owned by the slice.
- The import resolver and central typed settings no longer hold budget limit fields, and the hub struct field-count caps are lowered (`maxImportsResultFields` 58 to 52, `maxImportAccumulatorFields` 55 to 49).
- Recompiling the repository's workflows produces no lock-file drift, per the PR validation.

**Negative**

- Compatibility fields remain populated until the follow-up PR, so the old and new paths coexist temporarily.
- Import and engine precedence rules moved, so subtle regressions are possible. The slice's unit tests and updated import tests are the main safeguard.

---

*Drafted by the Design Decision Gate from PR #87785, issue #87775, and the PR diff (new `pkg/workflow/feature/budgets` package); pending review by the PR author.*
