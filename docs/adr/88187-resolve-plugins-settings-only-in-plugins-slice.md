# ADR-88187: Resolve Plugins Settings Only in the Plugins Slice

**Date**: 2026-12-13\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88187](https://github.com/github/gh-aw/pull/88187), [Issue #88178](https://github.com/github/gh-aw/issues/88178), [ADR-88155](88155-resolve-runtimes-only-in-runtimes-slice.md)

## Context

The experimental top-level `plugins` setting lists Agent Plugins that are installed after the agentic engine. Plugin entries can be strings or objects with per-repository `github-token` or `github-app` credentials. Main-workflow entries come first, then imported entries, and credentials and semantic versions are merged across declarations.

Before this PR, `plugins` was handled in more than one place:

- Raw frontmatter validation (`validateFrontmatterPlugins`) checked the main workflow's `plugins` section.
- The central typed frontmatter decoder decoded `plugins` again into a separate typed copy.
- The import accumulator collected imported string and object entries into two separate lists (`MergedPlugins`, `MergedPluginObjects`). The workflow builder then merged those lists with the main-workflow entries.
- Plugin references were validated a third time before commit SHA pinning.

Issue #88178 notes that plugin fields are read across about fourteen compiler files. Migrating every reader in one PR would be too large to review safely.

Forces:

- There should be one owner for decoding, validation, import ordering, and credential and version merging.
- Import ordering must stay exactly as it is today: main entries, then imported string entries in import order, then imported object entries in import order.
- Conflicting credentials and incompatible versions must keep their current errors.
- Resolving a repository ref to a commit SHA needs network access. Feature slices never perform network access, so SHA pinning has to stay outside the slice.
- Downstream builders and generated lock files should not change in this PR.

Evidence: the PR adds `pkg/workflow/feature/plugins/plugins.go` (`Decode`, `DecodeRelaxed`, `Resolve`) and its tests. It removes `validateFrontmatterPlugins` from `compiler_orchestrator_frontmatter.go`, removes `extractPlugins` and the `MergedPlugins` and `MergedPluginObjects` producers from the import pipeline, and routes `WorkflowData.Slices.Plugins` through `syncResolvedPlugins` in `pkg/workflow/feature_plugins.go`. The compatibility fields `WorkflowData.Plugins` and `WorkflowData.PluginReferences` are still populated from the slice output.

## Decision

1. **Add `pkg/workflow/feature/plugins` as the only decoder, validator, and resolver for `plugins`.** `Decode` validates one main-workflow section. `DecodeRelaxed` handles relaxed Markdown imports. `Resolve(main, imports, opts)` returns the ordered, deduplicated result and checks engine support.
2. **Keep the three-group ordering before deduplication.** Main entries come first, then imported strings, then imported objects, each in import order. Duplicate plugin paths keep the highest compatible semantic version. Credentials are merged, and conflicting credentials are an error.
3. **Keep network SHA pinning in the compiler adapter.** The adapter passes the engine's plugin capability into the slice and resolves refs to commit SHAs after the slice has validated them.
4. **Populate the existing compatibility fields from slice output.** `WorkflowData.Slices.Plugins` holds the resolved config. `WorkflowData.Plugins` and `WorkflowData.PluginReferences` are filled from it so downstream builders keep working unchanged.
5. **Delete the legacy producers.** Remove the raw-frontmatter validator, the central typed plugin decoding, and the import resolver's `MergedPlugins` and `MergedPluginObjects` lists. The follow-up PR will move readers onto the slice and remove the compatibility fields.

## Alternatives Considered

- **Migrate every plugin reader to the slice in this PR.** Rejected. Plugin fields are read across about fourteen compiler files (Issue #88178). One PR would be too large to review and would mix decoding changes with reader changes. The issue splits this into two PRs.
- **Keep the raw-frontmatter validator and the central typed decoder next to the new slice.** Rejected. That leaves three decode paths for the same section, which is the drift this PR is meant to remove.
- **Move commit SHA resolution into the slice.** Rejected. Slices do not perform network access, and SHA resolution needs it. The adapter keeps that responsibility.

## Consequences

**Positive**

- There is one decoder and one merge path for `plugins`. Ordering, credential merging and conflicts, version merging, and engine support are covered by `plugins_test.go`.
- Import decode errors are wrapped with the import path (`import %q: %w`), so the failing file is named.
- Downstream compiler builders do not change in this PR. The issue's acceptance criteria call for no lock-file drift and passing Wasm golden tests. This ADR does not verify those results.

**Negative**

- The compatibility fields `Plugins` and `PluginReferences` coexist with `Slices.Plugins` until the follow-up PR. They could drift before they are removed.
- Import ordering depends on hidden state (`Config.isObject`). A `Config` built without `Decode` falls back to `HasAuth()` to decide grouping, which is a subtle invariant.
- Plugin handling is split between the slice (validation and merging) and the adapter (SHA pinning), so readers need to know both places.
