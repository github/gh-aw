# ADR-89173: Split Workflow Policy Settings Into Destination Homes

**Date**: 2026-12-15\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)

---

### Context

The `workflowpolicy` feature slice bundled six unrelated top-level frontmatter settings into one resolved struct:

- `strict` and `features` (authored workflow policy)
- `inlined-imports` (prompt assembly)
- `metadata.docs` (workflow identity metadata)
- `docker-image-pull-policy` (sandbox runtime behavior)
- top-level `github-app` (fallback credentials for sections without their own)

Because these keys shared one struct, readers had to know that `inlined-imports`, `docker-image-pull-policy`, or `metadata.docs` lived inside a policy slice. Several compiler paths read `data.Slices.WorkflowPolicy.InlinedImports` even though the value concerns prompt and checkout behavior, not policy. The [linked issue #89167](https://github.com/github/gh-aw/issues/89167) asks for each key to live in its domain before the temporary slice wrapper is retired.

### Decision

Move each non-policy key to the feature domain that consumes it. Keep only authored `strict` and `features` in `workflowpolicy`.

- `metadata.docs` is decoded by `resolveWorkflowMetadata` and stored on `WorkflowData.Metadata.Docs`.
- `inlined-imports` is decoded by `decodePromptConfig` and stored on `WorkflowData.Prompt.InlinedImports`.
- `docker-image-pull-policy` is decoded by `sandbox.DecodeDockerImagePullPolicy` and stored on `Slices.Sandbox.DockerImagePullPolicy`.
- Top-level `github-app` is resolved by `resolveTopLevelGitHubApp` and stored on `WorkflowData.GitHubApp`.
- `workflowpolicy` exposes `DecodeStrict` and `DecodeFeatures` for the remaining authored keys. Effective strictness and samples selection stay bound at compile time, outside this package.

Use the first nonempty trimmed documentation link and the first complete top-level GitHub App credentials in source/import order. Section-specific GitHub App credentials still take precedence. Imported workflows cannot opt the caller into inline imports, change its image pull policy, or supply the feature flags used to allow unrestricted `pull_request_target` forks in strict mode. Imported workflow samples opt-in remains independent. Author-facing YAML syntax and compiled workflow bytes do not change. The temporary `FeatureSlices` wrapper stays in place for this change.

### Alternatives Considered

1. **Keep the grab-bag `workflowpolicy` slice and document it.** This avoids a broad diff but preserves the mismatch between key names and owning code. Rejected because the mismatch is the problem the issue describes.
2. **Replace the slice with a single top-level `WorkflowSettings` struct.** This would move the grouping problem rather than solve it.
3. **Move the keys and retire `FeatureSlices` in the same PR.** This would finish more of the model cleanup at once, but it would make preserving precedence and compiled output harder to review.

### Consequences

**Positive**

- Each moved key has one owner, with no duplicate copies between `workflowpolicy` and its destination.
- Prompt, sandbox, metadata, and GitHub App readers use their owning fields instead of reaching into policy.
- `workflowpolicy` is limited to authored `strict` and `features`, which makes its zero-value semantics easier to state.

**Negative**

- Moving the fields requires updating their compiler and CLI readers together. Focused tests cover precedence and fork safety; the Wasm goldens and full repository recompilation check output compatibility.
- `FeatureSlices` remains a temporary layer until the follow-up.

---

*Drafted by the Design Decision Gate and reviewed by the PR author.*
