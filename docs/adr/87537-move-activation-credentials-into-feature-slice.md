# ADR-87537: Move on.github-token and on.github-app into an Activation Credentials Feature Slice

**Date**: 2026-12-12\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87518](https://github.com/github/gh-aw/issues/87518), [PR #87537](https://github.com/github/gh-aw/pull/87537)

## Context

`on.github-token` and `on.github-app` supply the credentials used for pre-activation reactions, status comments, and skip-if search queries. Imported workflows can also set them. Before this change:

- The import accumulator kept the first-wins values as separate merged results (`MergedActivationGitHubToken`, `MergedActivationGitHubApp`) in `pkg/parser`.
- The compiler copied those results into `WorkflowData.ActivationGitHubToken` and `WorkflowData.ActivationGitHubApp`.
- Consumers read these fields directly. They include the activation job, command failure status, the pre-activation job, checkout gating, activation permissions, and `gh aw doctor`.

Forces on the design:

- Precedence (main workflow first, then the first import that sets each value) was spread across the import accumulator, the compiler, and the doctor scanner.
- The feature-slice pattern in the developer guide expects a feature's settings to be decoded inside its own slice, not read from raw frontmatter or shared workflow fields.
- `gh aw doctor` must keep reporting the same imported tokens. That means the first non-empty imported `on.github-token`, even when the main workflow overrides it, and it must not start reporting shadowed imports.
- Compiled output must not change. Issue #87518 requires that recompiling the repository's workflows produces no lock file changes.

## Decision

Move activation credential decoding and resolution into a new package, `pkg/workflow/feature/activationcredentials`:

- `Decode(on any) (Config, error)` reads `github-token` and `github-app` from the `on:` section. It is the only compile-time reader of these keys.
- `Resolve(main Config, imports []Config) Config` applies precedence separately for each setting. The main workflow wins when it sets a value. Otherwise the first import with a non-empty token, or with an app that has required credentials, is used.
- `Config.WithFallbackApp` applies the top-level `github-app` fallback when no activation credential is set.
- `Config.MayUseGitHubToken` replaces `activationTokenMayUseGitHubToken`. Checkout gating and command failure status use it.

The resolved value is stored in `WorkflowData.Slices.ActivationCredentials`. Reactions, status comments, pre-activation skip-if queries, and the activation permission logic read from that slice. The import resolver no longer carries the merged activation token or app fields, and the hub field-count ratchets drop from 69 to 67.

For `gh aw doctor`, `firstImportedActivationGitHubToken` in `pkg/cli/doctor_tokens.go` selects the first non-empty imported `on.github-token` from the ordered imported frontmatters. `pkg/cli` does not import the feature slice.

## Alternatives Considered

1. **Keep the merged import fields and add accessors.** This is the smallest change. It leaves credential state split across the import accumulator, `WorkflowData`, and each consumer, which is the problem issue #87518 describes.
2. **Have each consumer decode raw `on:` frontmatter.** This removes the shared fields, but it repeats the precedence rules at each call site and risks drift between the compiler and `gh aw doctor`.
3. **Have `pkg/cli` import the activation credentials slice.** This would give doctor one shared implementation, but it couples the CLI to compiler feature slices. Issue #87518 rules this out, so doctor keeps a small first-wins scan over imported frontmatter.

## Consequences

**Positive**

- The compiler has one decoder and one precedence implementation for activation credentials. Consumers read resolved state.
- Three import-result and workflow-data fields are removed, and the hub field-count ratchets lock that in.
- `activationcredentials_test.go` and the updated doctor tests cover main-versus-import precedence and the shadowed-import case.

**Negative**

- The first-wins rule for imported `on.github-token` now exists in two places: `Resolve` in the slice and `firstImportedActivationGitHubToken` in `pkg/cli/doctor_tokens.go`. A future precedence change must update both, and only the doctor tests check the second copy.
- The app-selection rule changed form. The removed accumulator used `validateGitHubAppJSON`, and `Resolve` uses `HasRequiredCredentials`. This draft does not verify that the two select the same import. The author should confirm it.
- The diff is wide, with 34 files changed across call sites and tests. Compiled-output equivalence relies on the existing compile tests and the lock-file recompile check from issue #87518. This draft does not reproduce those results.
