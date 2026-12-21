# ADR-91056: Separate Repository Settings from Workflow Compilation

**Status:** Draft
**Date:** 2026-12-21
**PR:** #91056
**Issue:** #91051

## Context

Repository settings in `.github/workflows/aw.json` were read and validated inside `pkg/workflow`, the same package as the workflow compiler. Any command that needs project defaults (for example `utc`, `issue_label`, or `help_command`) therefore depended on the compiler package and its caching and rendering state. No entry point validated settings that were already held in memory.

The same loader also enforced `gh_aw_version` against the running CLI. A command that only needs to inspect a valid settings file could not do so when the installed CLI was outside the configured range. Normal CLI startup must still reject that mismatch before a command writes anything.

Forces:

- Validation (schema, version range syntax, work-queue settings, and value checks) must give the same result whether the JSON comes from a file or from memory.
- Version enforcement must remain on CLI startup but must be separable from validation.
- Existing Go callers in `pkg/workflow` must keep their names, methods, and error handling.
- The settings format, defaults, version rules, compiler caching, and precedence must not change.

## Decision

Move the settings reader into a new package, `pkg/workflow/repoconfig`, with three entry points:

- `LoadRepoConfig(gitRoot)` reads and validates `.github/workflows/aw.json` without enforcing the running CLI version. A missing file or unsupported filesystem returns defaults.
- `Parse(data)` validates the same JSON in memory, in the same order as the file path (version range syntax, work-queue settings, schema, then values).
- `LoadForVersion(gitRoot, version)` loads the file and also enforces the `gh_aw_version` range against the supplied version. CLI startup uses this path.

The `pkg/workflow` package keeps its existing names (`LoadRepoConfig`, `LoadCLIRepoConfig`, `RepoConfig`, `MaintenanceConfig`, and others) as wrappers or type aliases. The compiler keeps caching, diagnostics, effective overrides, pin handling, and YAML rendering. Go reflection now reports `pkg/workflow/repoconfig` as the defining package of the moved types.

Evidence in the PR: the new `repoconfig` package, its `Parse` and `LoadForVersion` functions, the `pkg/workflow/repo_config.go` wrappers, and the equivalence test `TestParseMatchesFile`. The package README (`pkg/workflow/repoconfig/README.md`) describes the same split.

## Alternatives Considered

1. **Add an in-memory parse function inside `pkg/workflow`.** This is the smallest change and avoids any change to type identity. It was not chosen because commands that only need settings would still import the compiler package and its state, which is the coupling that issue #91051 asks to remove.
2. **Keep a separate, CLI-only copy of the reader or schema.** This would avoid touching the compiler. It was not chosen because two validators drift apart, and the issue requires identical results from either entry point.
3. **Move validation but keep version enforcement in the default loader.** This would make every `LoadRepoConfig` caller fail on a version mismatch. It was not chosen because that is the exact case the issue asks tools to be able to inspect.

## Consequences

**Positive**

- Settings can be validated from a file or from memory through one set of checks. A tool can inspect a valid configuration even when the installed CLI is outside its range.
- Range checks are separated from validation, and CLI startup still enforces them through `LoadCLIRepoConfig`.
- Existing `pkg/workflow` callers keep their names and error handling.

**Negative**

- Go reflection and any tooling that keys on type package paths now sees `pkg/workflow/repoconfig` for `RepoConfig`, `MaintenanceConfig`, and related types. Documentation must call this out, as the issue requires.
- The file and in-memory loaders must stay in sync. The file-versus-memory equivalence test is the guard against drift.
- Wrappers and type aliases add an indirection layer until callers migrate.
- The PR also moves `MatchesVersionComparison` into `pkg/semverutil` and removes one test from `pkg/workflow`. The linked issue does not describe these moves. Reviewers should confirm that the removed test's coverage exists in `repoconfig`.
