# ADR-87826: Resolve Imported Job Controls from Ordered Imported Frontmatters

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87811](https://github.com/github/gh-aw/issues/87811), [PR #87826](https://github.com/github/gh-aw/pull/87826)

## Context

Imported workflows can contribute the core GitHub Actions job controls: `permissions`, `concurrency` (including `concurrency.group` and `concurrency.job-discriminator`), and `runs-on` / `runs-on-slim`. The import resolver previously folded these into four dedicated merged fields on `ImportsResult` and the import accumulator (`MergedPermissions`, `MergedConcurrency`, `MergedJobDiscriminator`, `MergedRunsOn`). Three side paths compounded this:

- The compiler patched the first imported `runs-on` back into the main workflow's raw frontmatter map before typed decoding, so later readers could not distinguish author-written values from inherited ones.
- Lock-file header generation re-read the raw `runs-on` frontmatter map to identify the agent image runner.
- Typed fields for the same controls (`permissions`, `concurrency`, `runs-on`, `runs-on-slim`) were duplicated on the central frontmatter config, so the same value had several homes.

Issue #87811 asks for these controls to be resolved directly from the ordered imported frontmatters, with the four merged fields and the raw-map patching removed. The import-resolver change must keep existing precedence (first-wins for imported `concurrency.group`, `concurrency.job-discriminator`, and `runs-on` when the main workflow omits them) and must keep secrets-serialization scanning covering the selected effective `runs-on` value without widening it to shadowed imports.

## Decision

1. **Permissions validation reads ordered imports.** `validateImportedPermissions` checks the main workflow's permissions against each entry in `ImportsResult.Frontmatters`. `MergedPermissions` and its accumulator builder are removed.
2. **Concurrency inheritance is first-wins on ordered imports.** The imported `concurrency.group` (import-safe, first-wins) and `concurrency.job-discriminator` (first-wins) are read directly from the ordered imported frontmatters. The main workflow's explicit values still take precedence. `MergedConcurrency` and `MergedJobDiscriminator` are removed.
3. **`runs-on` is resolved, not patched.** `resolveEffectiveRunsOn(main, importedFrontmatters)` returns the effective value and whether it came from an import. The compiler no longer writes that value into the raw frontmatter map. The resolved value is stored on typed workflow data: `WorkflowData.RunsOn` for rendering, and `WorkflowData.AgentImageRunner` (via `formatAgentImageRunnerIdentifier`) for lock-header metadata. `MergedRunsOn` is removed.
4. **Secrets scanning follows the selected runner.** `runsOnSecretsSerializationExpressions` scans only the effective runner identifier. Shadowed imports are not scanned.
5. **Central duplicate fields are removed.** The central typed permissions parsing and the permissions shorthand normalization are removed. `validateRunsOnValue` now validates the raw `runs-on` and `runs-on-slim` values. The hub field-count ratchets are lowered from 43 to 39 (`maxImportsResultFields`) and from 40 to 36 (`maxImportAccumulatorFields`).

## Alternatives Considered

- **Keep the four merged import-resolver fields (status quo).** Every consumer keeps using pre-merged values, so the resolver keeps owning job-control merge rules. Rejected because issue #87811 asks for these fields to be deleted.
- **Keep `MergedRunsOn` but stop patching the raw map.** This removes the raw-map mutation but leaves a job-control merge field on the import resolver. Rejected because the acceptance criteria require the resolver to hold no merged fields for these controls.
- **Resolve `runs-on` in lock-header generation from the raw frontmatter.** This keeps the header self-contained but preserves the raw-map read that issue #87811 asks to remove. Rejected.

## Consequences

**Positive**

- The import resolver no longer holds merged fields for `permissions`, `concurrency`, `job-discriminator`, or `runs-on`. The hub field-count ratchets are lowered to match.
- Compiling no longer writes imported `runs-on` into the raw frontmatter map, so the raw map again reflects only author-written configuration.
- Lock-header runner identification reads typed `WorkflowData.AgentImageRunner` instead of the raw frontmatter map.
- Tests added in this PR cover first-import-wins for group and discriminator, main-discriminator inheritance, permissions validation across ordered imports, and secrets-serialization scanning of the selected runner.

**Negative**

- The resolution logic depends on the ordering of `ImportsResult.Frontmatters`. A change to breadth-first import order or to the first-wins rule now affects permissions validation, concurrency, and `runs-on` together.
- `CompileWorkflowData` gained a backfill for direct callers that set `RunsOn` without parsing. `AgentImageRunner` is therefore set on two paths, which must stay in sync.
- The issue's stated acceptance check (recompiling the repository's workflows produces no lock-file changes, and Wasm golden tests pass) is not re-run as part of this draft. It needs to be confirmed by the author before merge.

*Drafted by the Design Decision Gate for PR #87826 and pending review by the PR author.*
