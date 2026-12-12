# ADR-87583: Move Workflow Policy and Top-Level Metadata into a Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author; to be confirmed)\
**Related**: [Issue #87563](https://github.com/github/gh-aw/issues/87563), [PR #87583](https://github.com/github/gh-aw/pull/87583)

## Context

Six top-level keys were decoded by separate raw-map extractors and import-resolver accumulators: `strict`, `features` (including the hidden `samples` replay flag), `inlined-imports`, `metadata.docs`, `docker-image-pull-policy`, and top-level `github-app`. Before this change:

- `importAccumulator` kept merged `features`, `metadataDocs`, `topLevelGitHubApp`, and `labels` fields. `ImportsResult` exposed them as `MergedFeatures`, `MergedMetadataDocs`, `MergedTopLevelGitHubApp`, and `MergedLabels`. The imported `labels` list was never read.
- `mergeImportedWorkflowConfiguration` ran `MergeFeatures` over those merged results.
- Samples, inlined-imports, and docs checks read raw frontmatter in several places (`samplesEnabledFromImports`, `resolveInlinedImports`, `extractMetadataDocs`).
- Issue #87563 notes that more than fifty files read these settings, so a single-step migration would be large.

Forces on the design:

- Precedence rules were spread across the accumulator, compiler, and builder. Strict mode is CLI flag, then repository `aw.json`, then frontmatter. Features, docs, and GitHub App use main-first, then first-import.
- The strict `pull_request_target` unrestricted-fork opt-in must come from the main workflow only, so main-only features must stay separate from import-merged features.
- Downstream readers still expect the existing `WorkflowData` fields, so those fields must stay populated during the transition.
- Compiled output must not change. Issue #87563 requires that recompiling the repository's workflows produces no lock-file changes. This draft does not verify that.

## Decision

Create `pkg/workflow/feature/workflowpolicy` to own decoding and resolution of the six settings:

- `Decode(Section) (Config, error)` decodes the main frontmatter values and validates their types. `docker-image-pull-policy` must be `always` or `never` when set.
- `Resolve(main Config, imports []Config, Options) Resolved` applies the precedence rules:
  - `strict`: CLI flag, then repository `aw.json`, then frontmatter, then the default of `true`.
  - `features`: main wins per key, then the first import in order. `MainFeatures` keeps main-only flags separately.
  - `UseSamples`: CLI flag, main `features.samples: true`, or any import with `features.samples: true`.
  - `metadata.docs` and top-level `github-app`: main first, then the first import that supplies a usable value.
  - `inlined-imports` and `docker-image-pull-policy`: main workflow only.
- The compiler adapter (`pkg/workflow/feature_workflow_policy.go`) builds sections from frontmatter and `ImportsResult.Frontmatters`, and passes the CLI strict flag and repository strict setting as options. The slice performs no file I/O.
- The result is stored in `FeatureSlices.WorkflowPolicy`. `WorkflowData.Features` is populated from it for compatibility, and `buildInitialWorkflowData` reads `Docs`, `UseSamples`, and `InlinedImports` from it.
- The import resolver stops producing merged `features`, `metadata.docs`, top-level `github-app`, and `labels`. `MergeFeatures`, `samplesEnabledFromImports`, and the duplicate raw-map extractors are removed. The hub field-count ratchets drop from 67 to 63 (`ImportsResult`) and from 67 to 62 (`importAccumulator`).

## Alternatives Considered

1. **Keep the merged import fields and add accessors.** This is the smallest diff, but it leaves state split across the import accumulator, `ImportsResult`, and each reader. Issue #87563 describes that split as the problem.
2. **Have each reader decode raw frontmatter.** This removes the shared fields, but it repeats the precedence rules at each call site, including the strict-mode and fork checks, and risks drift.
3. **Migrate every reader in one PR.** This would reach the end state in one step, but it touches more than fifty files and widens the risk to compiled output. Issue #87563 splits the work into two PRs: this one moves decoding and merging, and a follow-up migrates the readers.

## Consequences

**Positive**

- One decoder and one precedence implementation now exist for the six settings, in `workflowpolicy`. Unit tests cover strict precedence, feature merging, docs and GitHub App fallback, and validation errors.
- The import resolver no longer carries unused merged results, including the unread imported `labels` list. The hub field-count ratchets enforce the smaller shape.
- Main-only features stay separate from merged features, so the strict fork opt-in cannot come from a shared import.

**Negative**

- During the transition, `WorkflowData.Features` duplicates `FeatureSlices.WorkflowPolicy`. Readers must stay in sync until the follow-up PR removes the compatibility field.
- Imported values now come from the ordered `ImportsResult.Frontmatters` list rather than merged results. Any import path that does not populate `Frontmatters` would drop these settings. Not verified in this draft.
- Imported `features`, `metadata`, and `github-app` values are filtered by shape in `importedWorkflowPolicySection`, which differs from how the main frontmatter is validated. Whether malformed imported values error or are ignored has not been verified against the old behavior.

---

_Draft generated by the Design Decision Gate from PR evidence. The author should review, confirm the deciders, and complete any missing context before merge._
