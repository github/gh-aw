# ADR-83611: Check parent-directory prefixes by path segment

**Date**: 2026-12-03
**Status**: Draft
**PR**: [#83611](https://github.com/github/gh-aw/pull/83611)

## Context

Several path-containment guards in gh-aw decided whether a path escapes its root with `strings.HasPrefix(path, "..")`. That test matches any name that begins with two dots, so a legitimate local name such as `..foo` is treated as a parent-directory escape. The lint-monster pre-check reported five such `strings.HasPrefix(value, "..")` findings across:

- `pkg/gitutil/gitutil.go` (`ReadFileFromHEAD`)
- `pkg/cli/poutine.go` (`parseAndDisplayPoutineOutputForDirectory`)
- `pkg/parser/include_expander.go` (`relativizeIncludedFilePath`)
- `pkg/parser/remote_download_file.go` (`resolveRemoteSymlinkComponent`, `resolveAndValidateRemoteSymlinkBase`)

The guards must still reject real parent-directory paths (`..`, `../secret`). Local filesystem paths and remote POSIX repository paths follow different rules. No linked issue is referenced in the PR body, and the PR body states that open PR searches found no matching implementation.

## Decision

Replace the raw string-prefix checks with segment-aware checks:

- **Local relative paths** (`pkg/gitutil`, `pkg/cli`, `pkg/parser/include_expander.go`): use `filepath.IsLocal`, keeping `.` explicitly accepted where the previous code accepted it.
- **Remote POSIX repository paths** (`pkg/parser/remote_download_file.go`): add `remotePathEscapesRepositoryRoot`, which rejects `""`, `.`, `..`, absolute paths, and paths with the exact `../` prefix. It uses `path` semantics, not `filepath`, because remote repository paths are always slash-separated.

Regression tests cover `..foo` (accepted), `..` and `../secret` (rejected), and absolute remote paths (rejected).

## Alternatives Considered

1. **Keep `strings.HasPrefix` and add a separator check** (`p == ".." || strings.HasPrefix(p, ".."+sep)`). This is a smaller diff, but every call site would repeat hand-rolled separator logic, and it would not handle OS-specific details that `filepath.IsLocal` covers.
2. **Suppress or allowlist the five lint findings.** This is the lowest-effort option, but it leaves the incorrect `..foo` classification in place and hides a real correctness gap behind the linter.
3. **Create one shared helper for local and remote paths.** This would centralize the policy, but local and remote paths use different path packages and separators, so a single helper would be more complex than the current two-helper design. It is not chosen for this PR.

## Consequences

**Positive**
- Names such as `..foo` are no longer rejected as parent-directory escapes, and real escapes (`..`, `../secret`) are still rejected.
- The five reported `strings.HasPrefix(..)` findings are removed from the custom golint output.
- Local checks use the standard library's `filepath.IsLocal`, so they stay aligned with the platform's path rules.

**Negative**
- Local and remote paths now use two different escape policies, which must be maintained separately.
- `poutine.go` duplicates the local check through `isLocalRelativePath`, which is a small amount of new code.
- Behavior on Windows is not covered by the new tests. `filepath.IsLocal` may reject additional inputs on that platform (for example, reserved device names), and this PR does not verify that case.
