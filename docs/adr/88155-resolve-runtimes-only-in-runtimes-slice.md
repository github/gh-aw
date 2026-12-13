# ADR-88155: Resolve Runtimes Settings Only in the Runtimes Slice

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88155](https://github.com/github/gh-aw/pull/88155), [Issue #88145](https://github.com/github/gh-aw/issues/88145)

## Context

The `runtimes` frontmatter section overrides runtime versions and setup for workflows, such as Node.js and Python. Before this PR, its settings were resolved in more than one place:

- The import resolver serialized each imported `runtimes` block as newline-delimited JSON (`MergedRuntimes`). It also scanned imports separately for `runtimes.node.run-install-scripts: true` (`MergedRunInstallScripts`).
- The compiler decoded main-workflow `runtimes` from raw frontmatter, and again into a separate central typed copy (`RuntimesConfig`).

Issue #88145 notes that more than twenty compiler files read runtimes. Migrating every reader in one PR would be too large to review safely.

Forces:

- There should be one owner for decoding, validation, and import precedence.
- Imports must not start inheriting main-only settings. Readers that inspect only main-workflow runtimes must keep their current view.
- Downstream readers and generated lock files should not change in this PR.
- The change should follow the existing feature-slice pattern.

Evidence: a search of non-test Go under `pkg/` and `cmd/` finds no remaining references to `MergedRuntimes`, `MergedRunInstallScripts`, `extractRuntimesMapFromFrontmatter`, or `hasNodeRuntimeRunInstallScripts`.

## Decision

1. **Add `pkg/workflow/feature/runtimes` as the only decoder, validator, and resolver for `runtimes`.** `Decode` validates one section. `Resolve(main, imports)` returns `Resolved{Merged, Main, RunInstallScripts}`.
2. **Keep the current precedence.** For each runtime ID, a later import replaces earlier imports and main entries wholesale. `RunInstallScripts` is true when main or any import sets `runtimes.node.run-install-scripts: true`. Only `node` counts.
3. **Resolve main and each ordered import in the compiler adapter** (`pkg/workflow/feature_runtimes.go`). Imports using relaxed validation (Markdown outside `.github/workflows`) drop invalid keys instead of failing.
4. **Populate the existing compatibility views from slice output.** `WorkflowData.Runtimes` gets the merged view. `FrontmatterConfig.Runtimes` and `RuntimesTyped` get the main-only view.
5. **Delete the import resolver's producers** (`MergedRuntimes`, `MergedRunInstallScripts`) and the `mergeRuntimes` and `resolveRunInstallScripts` helpers. The follow-up PR moves readers to the slice and removes the compatibility fields.

## Alternatives Considered

- **Migrate every reader to the slice in this PR.** Rejected. More than twenty compiler files read runtimes (Issue #88145). One PR would be too large to review, and it would mix behavior-preserving decoding with reader changes.
- **Keep the string-based import merge and add a second install-scripts scanner.** Rejected. Two import paths would still decode the same section, which keeps the drift this PR is meant to remove.
- **Expose one merged view and have each reader filter out imports.** Rejected. Readers that inspect main-workflow runtimes would start seeing imported entries unless every call site changed. A separate main-only view keeps current behavior by construction.

## Consequences

**Positive**

- There is one decoder, one merge function, and one precedence rule for `runtimes`. Import validation errors name the failing import path.
- Main-only readers keep their current view. The slice tests check that imports do not add entries to `Main`.
- No reader changes are needed in this PR. The PR reports no lock-file drift and passing Wasm golden tests.
- The newline-delimited JSON round trip for imported runtimes is removed.

**Negative**

- Two shapes coexist until the follow-up PR: the `Resolved` slice and the legacy `map[string]any` and `RuntimesConfig` views. The compatibility copies could drift before they are removed.
- Main-workflow validation is stricter. The slice rejects unknown runtime properties and wrong-typed values, and `ParseFrontmatterConfig` now returns an error for them. The previous typed parser silently skipped such entries. Whether the JSON schema already rejects these cases was not checked in this draft.
- Relaxed imports (Markdown outside `.github/workflows`) silently drop invalid keys, so typos in those files are not reported.
