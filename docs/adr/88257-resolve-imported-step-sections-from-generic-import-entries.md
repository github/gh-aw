# ADR-88257: Resolve Imported Step Sections from Generic Import Entries

**Date**: 2026-12-14\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #88251](https://github.com/github/gh-aw/issues/88251), [PR #88257](https://github.com/github/gh-aw/pull/88257), [ADR-88157](88157-resolve-imported-jobs-and-services-from-ordered-imports.md)

## Context

Custom step sections (`steps`, `pre-steps`, `pre-agent-steps`, `post-steps`, and YAML `copilot-setup-steps`) reach the compiler from imports through five dedicated YAML-string builders on the import resolver (`MergedSteps`, `MergedPreSteps`, `MergedPreAgentSteps`, `MergedPostSteps`, `CopilotSetupSteps`). Each builder serializes step lists to YAML during import processing. The compiler, the `gh aw doctor` token scanner, and the post-steps safe-outputs codemod then parse those strings back.

Two merge orders must be preserved:

- `pre-steps` merges in breadth-first (BFS) encounter order.
- `steps`, `pre-agent-steps`, and `post-steps` merge in dependency (topological) order, so nested imports keep their setup and teardown order.

ADR-88157 already moved `jobs` and `services` onto the ordered `Frontmatters` and `YAMLWorkflowImports` entries. The step sections are the remaining consumers of the string builders. Issue #88251 asks for them to resolve directly from those generic entries and for the five merged fields to be deleted.

The forces are:

- Step order, copilot-setup prepending, sandboxed `run` expansion, action pinning, and persist-credentials validation must not change.
- `gh aw doctor` and the post-steps codemod must report the same diagnostics as before.
- The import resolver's field-count ratchets (`maxImportsResultFields`, `maxImportAccumulatorFields`) should shrink rather than grow.

## Decision

1. **Record topological order on Markdown imports.** `ImportedFrontmatter` gains a 1-based `DependencyOrder`, assigned after the BFS completes from the topological sort. `ImportsResult.FrontmattersInDependencyOrder()` returns a stable sorted copy. When `DependencyOrder` is unset (all zero), it keeps slice order.
2. **Read each section from the view that matches its order.** `pre-steps` uses the BFS-ordered `Frontmatters`. `steps`, `pre-agent-steps`, and `post-steps` use `FrontmattersInDependencyOrder()`.
3. **Collect copilot-setup steps from structured YAML imports.** `collectCopilotSetupSteps` reads `YAMLWorkflowImports` where `IsCopilotSetupSteps` is true and prepends them to `steps`.
4. **Share one flatten-and-convert path.** `CollectImportedMarkdownSteps` flattens a section and rejects non-list values. `prepareImportedSteps` applies sandboxed `run` expansion, typed conversion, and action pinning. Both replace code that was duplicated per section.
5. **Delete the merged fields and their builders.** Remove the five fields from `ImportsResult` and the matching builders from `importAccumulator`. Also remove `extractOrderedStepFields`, `appendYAMLBuilderField`, and `marshalCopilotSetupStepsYAML`. Lower the caps to `maxImportsResultFields` 29 → 24 and `maxImportAccumulatorFields` 26 → 21.
6. **Update the callers.** `validateCheckoutPersistCredentials` takes `*parser.ImportsResult` instead of a merged YAML string. `scanDoctorImportedTokens` scans step sections from Markdown frontmatters and copilot-setup steps from YAML imports. The post-steps codemod reads imported post-steps through `CollectImportedMarkdownSteps`.
7. **Preserve ordered step values across alias resolution.** When alias resolution re-marshals frontmatter before input substitution, `handleStandardImportItem` restores the original `steps`, `pre-agent-steps`, and `post-steps` values from `item.frontmatter`. This keeps quoted `${{ github.aw.import-inputs.* }}` conditions as strings.

## Alternatives Considered

1. **Keep the YAML-string builders and fix ordering in the compiler.** This is the smallest diff. It keeps two representations and the YAML round trip that ADR-88157 removed for `jobs` and `services`. Rejected.
2. **Keep the merged fields as derived compatibility values.** Consumers would not change. The data would still have two homes, and the ratchet fields that should shrink would stay. Rejected.
3. **Assign dependency order at encounter time, as `Sequence` is assigned.** This was not viable. Topological order is known only after the BFS finishes and the sort runs, so `DependencyOrder` is assigned after traversal. Rejected for that reason.

## Consequences

**Positive:**

- Step sections keep native `map[string]any` and `[]any` values through the compiler, doctor, and codemod. The YAML round trip is removed.
- The import resolver drops five merged fields and three builder helpers, and the ratchet caps tighten.
- Compiler, doctor, and codemod read the same generic entries, so their diagnostics stay aligned. New tests cover nested dependency order and doctor discovery of imported step sections.

**Negative:**

- Callers must pick the correct view. Using encounter order for `steps` instead of dependency order would silently change output. Tests reduce this risk but do not remove it.
- Hand-built `ImportsResult` values leave `DependencyOrder` at zero, so `FrontmattersInDependencyOrder()` falls back to slice order. Tests that build results manually must set the field when they depend on dependency order.
- Lock-file output and the Wasm golden tests named in issue #88251 are not verified by this draft. The author must confirm them before the ADR moves from Draft to Accepted.

**References:**

- [Issue #88251](https://github.com/github/gh-aw/issues/88251)
- [PR #88257](https://github.com/github/gh-aw/pull/88257)
