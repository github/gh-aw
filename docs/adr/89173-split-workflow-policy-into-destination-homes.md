# ADR-89173: Split Workflow Policy Settings Into Destination Homes

**Date**: 2026-12-15
**Status**: Draft
**Deciders**: rabeckett (PR author)

---

### Context

The `workflowpolicy` feature slice bundled six unrelated top-level frontmatter settings into one resolved struct:

- `strict` and `features` (authored workflow policy, including the hidden `samples` replay flag)
- `inlined-imports` (prompt assembly)
- `metadata.docs` (workflow identity metadata)
- `docker-image-pull-policy` (sandbox runtime behavior)
- top-level `github-app` (fallback credentials for sections without their own)

Because these keys shared one struct, readers had to know that `inlined-imports`, `docker-image-pull-policy`, or `metadata.docs` lived inside a policy slice. Several compiler paths read `data.Slices.WorkflowPolicy.InlinedImports` even though the value concerns prompt and checkout behavior, not policy. The [linked issue #89167](https://github.com/github/gh-aw/issues/89167) asks for each key to live in its domain before the temporary slice wrapper is retired.

Evidence from the PR diff: `workflowpolicy.Config` and `Resolved` drop the moved fields, `WorkflowData` gains `Metadata`, `Prompt`, and `GitHubApp`, `sandbox` gains `DockerImagePullPolicy`, and about 40 files switch their readers to the new owners. The PR body reports that all 381 repository workflows recompile with no lock-file changes; this was not re-run as part of this gate.

### Decision

Move each non-policy key to the feature domain that consumes it. Keep only authored `strict` and `features` in `workflowpolicy`.

- `metadata.docs` is decoded by `resolveWorkflowMetadata` and stored on `WorkflowData.Metadata.Docs`.
- `inlined-imports` is decoded by `decodePromptConfig` and stored on `WorkflowData.Prompt.InlinedImports`.
- `docker-image-pull-policy` is decoded by `sandbox.DecodeDockerImagePullPolicy` and stored on `Slices.Sandbox.DockerImagePullPolicy`.
- Top-level `github-app` is resolved by `resolveTopLevelGitHubApp` and stored on `WorkflowData.GitHubApp`.
- `workflowpolicy` exposes `DecodeStrict` and `DecodeFeatures` for the remaining authored keys. Effective strictness and samples selection stay bound at compile time, outside this package.

Existing precedence and fork-safety checks are preserved, including main-only feature flags for strict `pull_request_target` checks. Author-facing YAML syntax does not change. The `WorkflowPolicy` slice wrapper stays in place for now and is retired in a follow-up.

### Alternatives Considered

1. **Keep the grab-bag `workflowpolicy` slice and document it.** This avoids a broad diff but preserves the mismatch between key names and owning code. Rejected because the mismatch is the problem the issue describes.
2. **Replace the slice with a single top-level `WorkflowSettings` struct.** This would put all settings in one flat bag. It removes the slice wrapper in one step but moves the grouping problem rather than solving it, and it is larger than this change needs. Deferred to the follow-up that retires the wrapper.
3. **Move the keys and retire the `WorkflowPolicy` wrapper in the same PR.** This would finish the cleanup in one change, but it raises review and risk cost. Rejected in favor of a staged change.

### Consequences

**Positive**

- Each moved key has one owner, with no duplicate copies between `workflowpolicy` and its destination.
- Prompt, sandbox, metadata, and GitHub App readers import their own domain types instead of reaching into policy.
- `workflowpolicy` is limited to authored `strict` and `features`, which makes its zero-value semantics easier to state.

**Negative**

- The change touches about 40 files, including many test fixtures, so review load is high and missed readers are possible.
- The `WorkflowPolicy` wrapper still exists until the follow-up lands, so the structure is only partly simplified.
- Correctness depends on the full workflow recompilation and golden tests catching every reader. The PR reports these passed; this gate did not re-run them.
