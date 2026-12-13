# ADR-88187: Resolve Plugins Settings Only in the Plugins Slice

**Date**: 2026-12-13\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [PR #88187](https://github.com/github/gh-aw/pull/88187), [Issue #88178](https://github.com/github/gh-aw/issues/88178), [ADR-88155](88155-resolve-runtimes-only-in-runtimes-slice.md)

## Context

The experimental top-level `plugins` setting lists Agent Plugins that are installed after the agentic engine. Plugin entries can be strings or objects with per-repository `github-token` or `github-app` credentials. Main-workflow entries come first, then imported entries, and credentials and semantic versions are merged across declarations.

Before this PR, `plugins` was handled in more than one place:

- Raw frontmatter validation (`validateFrontmatterPlugins`) checked the main workflow's `plugins` section.
- The central typed frontmatter decoder decoded `plugins` again into a separate typed copy.
- The import accumulator collected imported string and object entries into two separate lists (`MergedPlugins`, `MergedPluginObjects`). The workflow builder then merged those lists with the main-workflow entries.
- Plugin references were validated a third time before commit SHA pinning.

Plugin fields have multiple downstream compiler readers. Migrating every reader in one PR would mix settings ownership with changes to generated output paths.

Forces:

- There should be one owner for decoding, validation, import ordering, and credential and version merging.
- Import ordering must stay exactly as it is today: main entries, then imported string entries in import order, then imported object entries in import order.
- Conflicting credentials and incompatible versions must keep their current errors.
- Resolving a repository ref to a commit SHA needs network access. Feature slices never perform network access, so SHA pinning has to stay outside the slice.
- Downstream builders and generated lock files should not change in this PR.

## Decision

1. **Add `pkg/workflow/feature/plugins` as the only decoder, validator, and resolver for `plugins`.** `Decode` validates one main-workflow section. `DecodeRelaxed` handles relaxed Markdown imports. `Resolve(main, imports, opts)` returns the ordered, deduplicated result and checks engine support.
2. **Keep the three-group ordering before deduplication.** Main entries come first, then imported strings, then imported objects, each in import order. Duplicate plugin paths keep the highest compatible semantic version. Credentials are merged, and conflicting credentials are an error.
3. **Keep network SHA pinning in the compiler adapter.** The adapter validates and synchronizes compatibility fields before pinning refs, including when callers compile directly with those fields.
4. **Populate the existing compatibility fields from slice output.** `WorkflowData.Slices.Plugins` holds the resolved config. `WorkflowData.Plugins` and `WorkflowData.PluginReferences` are filled from it so downstream builders keep working unchanged.
5. **Delete the legacy producers.** Remove the raw-frontmatter validator, the central typed plugin decoding, and the import resolver's `MergedPlugins` and `MergedPluginObjects` lists. The follow-up PR will move readers onto the slice and remove the compatibility fields.

## Alternatives Considered

- **Migrate every plugin reader to the slice in this PR.** Rejected. Keeping reader migration separate lets this PR establish settings ownership without changing how downstream builders consume the settings.
- **Keep the raw-frontmatter validator and the central typed decoder next to the new slice.** Rejected. That leaves three decode paths for the same section, which is the drift this PR is meant to remove.
- **Move commit SHA resolution into the slice.** Rejected. Slices do not perform network access, and SHA resolution needs it. The adapter keeps that responsibility.

## Consequences

**Positive**

- There is one decoder and one merge path for `plugins`. Ordering, credential merging and conflicts, version merging, and engine support are covered by `plugins_test.go`.
- Import decode errors are wrapped with the import path (`import %q: %w`), so the failing file is named.
- Downstream compiler builders do not change, and generated workflow lock files must remain unchanged.

**Negative**

- The compatibility fields `Plugins` and `PluginReferences` coexist with `Slices.Plugins` until the follow-up PR. They could drift before they are removed.
- Decoding must retain whether an imported entry was declared as an object, even when it has no credentials, to preserve import ordering.
- Plugin handling is split between the slice (validation and merging) and the adapter (SHA pinning), so readers need to know both places.

Reviewed by the PR author.
