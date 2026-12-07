# ADR-85715: Constrain local include destinations with rooted filesystem writes

- **Status:** Draft
- **Date:** 2026-12-07
- **PR:** #85715
- **Deciders:** Unknown (generated from the PR #85715 diff and PR body)

## Context

- `gh aw add` copies the local `@include` dependencies of a workflow into the destination workflow directory (`.github/workflows` by default, or the `--dir` target). Before this change, `copyIncludeDependenciesFromPackageWithForce` in `pkg/cli/packages.go` joined each include target onto the destination directory and then used `os.MkdirAll`, `os.ReadFile`, and `os.WriteFile`, without checking that the result stayed inside that directory.
- Include targets containing `..`, absolute paths, or symlinks already present in the destination could therefore resolve outside the destination. With `--force`, the escaped write could overwrite an existing file. The PR body describes this as local includes resolving outside the intended destination during `gh aw add`.
- `fetchWorkflowDependencies` in `pkg/cli/add_workflow_content.go` reported include collection and copy failures as warnings and still returned success.
- `resolveWorkflowTargetDir` created the `--dir` destination with `os.MkdirAll` without checking that it stays within the repository.
- Related: ADR-48318 adds a similar `fileutil.ValidatePathWithinBase` boundary for remote includes in `fetchAndSaveRemoteIncludes`. This decision covers the local-include path used by `gh aw add`.

## Decision

We will constrain local include writes in four layers:

1. **Validate before writing.** Every include target must satisfy `filepath.IsLocal` and `fileutil.ValidatePathWithinBase` against the destination directory. Validation runs over all dependencies before any include file is written, so an invalid target aborts the add.
2. **Write through `os.Root`.** Directory creation, existence checks, reads, and writes for include files go through an `os.Root` opened on the destination directory. Symlinks inside the destination cannot redirect writes outside it, including under `--force`.
3. **Fail closed.** Include collection and copy errors are returned to the caller instead of being logged as warnings. The `--dir` destination must be within the repository, and it is created through an `os.Root` on the repository root.
4. **Document the constraints.** `docs/src/content/docs/setup/cli.md` states that copied `@include` paths must stay within the destination workflow directory and that `--dir` must stay within the repository.

## Alternatives Considered

#### Alternative 1: Lexical validation only

Clean the path and check its prefix before calling `os.WriteFile`. This is cheap and blocks `..` traversal, but it cannot see symlinks already inside the destination (the `linked-dir`, `linked-file`, and `dangling` cases in the PR tests) or a symlink swapped in between the check and the write. It is kept as the first layer but is not sufficient alone.

#### Alternative 2: Resolve symlinks with `filepath.EvalSymlinks` before writing

Resolve each target and compare it with the resolved destination before writing. This handles existing symlinks, but it leaves a check-then-use window and needs separate handling for dangling links, which do not resolve. Rejected in favor of `os.Root`, which confines operations, including symlink resolution, to the opened directory.

#### Alternative 3: Keep warning-and-continue behavior

Leave the dependency errors as warnings so that `gh aw add` still succeeds with a partial install. Rejected because a skipped include produces a workflow that fails later with a less direct error, and a containment failure should not be silently downgraded.

#### Alternative 4: Reject any include path containing `..`

This is simpler to state but stricter than necessary. Once the resolved path is checked for containment, paths such as `sub/../shared.md` that stay inside the destination can be allowed. Rejected as an overly broad syntactic rule.

## Consequences

### Positive

- Local include writes cannot leave the destination through `..`, absolute paths, or symlinks, including with `--force`.
- Invalid includes fail the add with an explicit error instead of silently producing a workflow with missing dependencies.
- Regression tests cover traversal, nested includes, symlinked directories, files, and dangling links, forced overwrites, and a symlinked `.github/workflows`.

### Negative

- This is a behavior change. Commands that previously printed a warning and succeeded will now return an error, and this may surprise users who relied on the partial-install path.
- A `--dir` destination reached through a symlink, or located outside the repository, is now rejected.
- The guarantee depends on `os.Root` semantics from the Go standard library (Go 1.24+). The module targets Go 1.27.4, so the requirement is met, but the containment behavior is tied to that implementation.
- Validation is split between `resolveWorkflowTargetDir` and `copyIncludeDependenciesFromPackageWithForce`. The two checks must stay in sync as the add flow changes.
