# ADR-83189: Prefer filepath.WalkDir for Filesystem Traversal in pkg/cli

**Date:** 2026-12-02\
**Status:** Draft\
**Deciders:** pelikhan (PR author: github-actions LintMonster)\
**Pull Request:** [#83189](https://github.com/github/gh-aw/pull/83189)

## Context

The custom lint pre-check reported 27 `filepath.Walk` call sites across 13 files in `pkg/cli`. `filepath.Walk` calls `os.Lstat` for every entry before invoking the callback, including directories. Most of these walks only need an entry's name, type, or path, so the metadata reads are wasted work. The log-processing walks run over workflow run directories, which can hold many artifact files, so the cost grows with log volume.

Forces in play:

- The lint rule flags `filepath.Walk` and prefers `filepath.WalkDir`, which passes `fs.DirEntry` and reads metadata only when asked.
- Some log-cache paths need file size and mode, so they still need metadata for regular files. Those paths must keep the current behavior for entries that disappear during the walk.
- The repository enforces a function-length limit. Rewriting the cache-stat and prune walks inline would push them over it.
- The PR is bounded to the `walkdir` finding group. Other lint categories (`indexing`, `ignored-results`, `function-length`) are deferred.

## Decision

Use `filepath.WalkDir` with `fs.DirEntry` for all production filesystem traversal in `pkg/cli`. Call `entry.Info()` only where size or mode is needed, through a shared helper `regularFileInfo`. The helper returns `(info, isRegular, err)`, treats directories as non-regular, and treats `fs.ErrNotExist` as a skip rather than an error. Extract helpers (`finalizeLogsCacheStats`, `collectLogsPruneCandidates`, `logsPruneCandidateForPath`) so the converted functions stay within the function-length limit. Helper signatures that took `os.FileInfo` (for example `flattenArtifactPath`) take `fs.DirEntry` instead. These are internal to the package.

Test code that still calls `filepath.Walk` (`pkg/cli/packages_test.go`) is out of scope for this decision.

## Alternatives Considered

- **Keep `filepath.Walk` and accept the lint finding.** This avoids touching 13 files, but leaves a known per-entry `Lstat` cost on directory walks and keeps the lint pre-check failing for this category.
- **Replace the walks with a custom recursive `os.ReadDir` walker.** This gives full control over ordering and error handling, but duplicates logic that `filepath.WalkDir` already provides, adds a new traversal implementation to maintain, and changes the skip and error semantics that the existing callbacks depend on.
- **Convert only the walks that do not need metadata.** This would avoid the `regularFileInfo` helper, but the log-cache size and prune paths need metadata and would keep the lint finding for the most performance-sensitive code. It would also split the traversal style within the same package.

## Consequences

### Positive

- Walks that only inspect names or types no longer read metadata for every entry, which reduces filesystem calls over large run directories.
- The lint pre-check no longer reports `filepath.Walk` findings in production code. The author reports the custom diagnostics count dropping from 3,121 to 3,093 with no new normalized diagnostics.
- Metadata reads are concentrated in one helper, so the rule for regular-file and vanished-entry handling lives in one place.

### Negative

- The log-cache size and prune paths still call `entry.Info()` for every regular file, so the saving there is limited to directory entries.
- Three new helper functions add indirection to the cache-stat and prune code.
- Validation is incomplete. Focused tests for logs-cache sizing and pruning, artifact flattening, token-usage discovery, dependency graphs, redacted-domain discovery, and include removal passed. The package-wide `go test ./pkg/cli` run was interrupted and did not finish, and `make golint-custom` still exits non-zero because of other categories.
- Callers that previously received `os.FileInfo` now receive `fs.DirEntry`. Any future caller that needs size or mode must call `Info()` and handle its error.
