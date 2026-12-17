# ADR-87785: Resolve Per-Run Engine Budget Limits in a Budgets Feature Slice

**Date**: 2026-12-12\
**Status**: Accepted\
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
2. Resolution of main-workflow settings, the `engine.max-turns` override, and ordered imports, producing a single `budgets.Config`.
3. Dry-run conversion of an explicit daily AI credit limit into a per-run `max-ai-credits` budget without mutating raw frontmatter in the slice.

The compiler adapter passes the slice's resolved values into engine config and keeps the existing compatibility fields populated for AWF, engine, and metadata readers. In dry-run mode, it still publishes resolved `max-ai-credits` expressions to raw frontmatter for compatibility. The follow-up PR switches those readers to the slice directly and removes that write.

## Alternatives Considered

- **Keep per-layer decoding (status quo).** The six limits keep their import-resolver JSON strings, central typed fields, engine helper re-parsing, and dry-run patching. This leaves the same rules in four places and keeps the raw-frontmatter mutation in the dry-run path. Rejected.
- **Resolve only in the engine config layer.** Import precedence would stay on the import resolver, and dry-run conversion would stay in the daily AI credit helper. This moves less code, but the rules remain split across the import and engine layers. Rejected.
- **Switch all readers in one PR.** This removes the compatibility fields immediately, but the diff spans AWF, engine, and metadata readers and is harder to review. Deferred to a follow-up PR.

## Consequences

**Positive**

- One decode and precedence path covers all six limits, and the dry-run credit-limit conversion is owned by the slice.
- The import resolver and central typed settings no longer hold budget limit fields, and their field-count caps are lowered accordingly.
- Recompiling the repository's workflows produces no lock-file drift, per the PR validation.

**Negative**

- The old and new paths coexisted until the follow-up PR below.
- Import and engine precedence rules moved, so subtle regressions are possible. The slice's unit tests and updated import tests are the main safeguard.

## Migration completion (2026-12-14)

[PR #88265](https://github.com/github/gh-aw/pull/88265) completes the reader migration under the [shared feature-slice pattern](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md). Compiler readers and engine capability validators consume the resolved budgets slice. The engine compatibility copies and raw-frontmatter writes for dry-run budgets are gone. The private deprecated `engine.max-turns` value remains a resolution input. Bundled threat detection honors its own explicit engine turn limit without inheriting the main agent's limit.

---

*Drafted by the Design Decision Gate and reviewed by the PR author.*
