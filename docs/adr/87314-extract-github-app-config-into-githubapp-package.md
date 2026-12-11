# ADR-87314: Extract GitHub App Config and Parser into pkg/workflow/githubapp

**Date**: 2026-12-11\
**Status**: Draft\
**Deciders**: rabeckett (PR author, to confirm)\
**Related**: [Issue #87305](https://github.com/github/gh-aw/issues/87305), [PR #87314](https://github.com/github/gh-aw/pull/87314), [ADR-87097](87097-introduce-feature-slices-with-pre-activation-skip-conditions.md)

## Context

`GitHubAppConfig`, its parser (`parseAppConfig`), and its helper methods live in `pkg/workflow`. Upcoming feature slices (`observability`, `max-daily-ai-credits`, and `on.github-app`) each need to decode a `github-app` block, but they live in standalone packages under `pkg/workflow/feature/` that cannot import `pkg/workflow`. Without a shared package, each slice would have to duplicate the type and parser.

The change must preserve behavior. Parsing, validation, error messages, and compiled output stay the same.

## Decision

1. Create the leaf package `pkg/workflow/githubapp`. It owns the `Config` type, `Parse(map[string]any) *Config`, `ShouldIgnoreMissingKey()`, and `HasRequiredCredentials()`. It imports only `pkg/logger` and must not import `pkg/workflow` or `pkg/parser`.
2. Keep `type GitHubAppConfig = githubapp.Config` in `pkg/workflow`, and make `parseAppConfig` delegate to `githubapp.Parse`. Existing compiler and safe-output code keeps the old name and its behavior.
3. Export the two helper methods (`ShouldIgnoreMissingKey`, `HasRequiredCredentials`) so code outside `pkg/workflow` can use them. Update the `pkg/workflow` call sites to match.
4. Move the parser and type tests into `pkg/workflow/githubapp/githubapp_test.go` so they run without constructing a compiler.

## Alternatives Considered

- **Duplicate the type and parser in each feature slice.** Rejected: three copies would drift in validation rules and error messages.
- **Let feature slices import `pkg/workflow`.** Rejected: feature slices are designed to stay standalone, and importing the compiler package would break that boundary.

## Consequences

**Positive**

- One `github-app` type and parser serve all feature slices.
- The leaf package's unit tests run without constructing a compiler.
- Existing callers compile unchanged through the type alias.

**Negative**

- The new package exports `ShouldIgnoreMissingKey` and `HasRequiredCredentials`, which widens its public API.
- `GitHubAppConfig` and `githubapp.Config` are two names for one type, which may confuse readers.
- This gate did not verify compiled output, lock-file stability, or Wasm golden tests. The PR acceptance criteria require them to pass.

---

*Drafted by the Design Decision Gate from PR #87314 and issue #87305; pending author review.*
