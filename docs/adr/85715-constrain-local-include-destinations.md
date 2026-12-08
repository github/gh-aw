# ADR-85715: Constrain local include destinations with rooted filesystem writes

**Date**: 2026-12-07
**Status**: Draft
**PR**: #85715
**Deciders**: Unknown (generated from PR #85715 diff and PR body)

---

### Context

`gh aw add` copies local `@include` dependencies into the workflow destination (`.github/workflows` by default, or the `--dir` target). Before this change, `copyIncludeDependenciesFromPackageWithForce` joined each include target to the destination and used ordinary filesystem operations without checking that the result remained inside the destination. Relative traversal, absolute targets, or destination symlinks could therefore redirect writes; with `--force`, an escaped write could overwrite an existing file.

The add flow also logged required include collection and copy failures as warnings and could still report success with an incomplete installation. Likewise, `resolveWorkflowTargetDir` created a relative `--dir` destination with `os.MkdirAll` without enforcing that it remained within the repository. The PR body describes the local-include issue as resolving outside the intended destination during `gh aw add`.

Related: [ADR-48318](48318-harden-secret-delivery-and-include-write-boundaries.md) adds a `fileutil.ValidatePathWithinBase` boundary for remote includes. This decision covers local includes and the workflow destination used by `gh aw add`.

### Decision

The implementation constrains local include installation at the path-validation, filesystem, and error-handling layers:

1. **Validate all destinations before writing.** Each cleaned include target must pass `filepath.IsLocal` and `fileutil.ValidatePathWithinBase` against the workflow destination. The complete dependency list is checked before any include is copied, so an invalid target aborts the add without partially copying includes.
2. **Use rooted destination operations.** Directory creation, target inspection, existing-content reads, and writes use an `os.Root` opened on the destination directory. The final target is checked with `Lstat` and symlink targets are rejected. Rooted operations prevent links in destination path components from redirecting operations outside the opened root, including when `--force` is used. Source files are still read from their package paths.
3. **Fail on required dependency errors.** Collection and copy errors for required includes are returned to the caller instead of being downgraded to warnings. Missing optional includes remain skippable; when an optional include is readable but its Markdown cannot be extracted, the file is still copied and nested includes from it are skipped. The workflow destination is validated as repository-relative, created through a root opened on the repository, and then opened as its own root.
4. **Preserve rollback and document the contract.** File tracking records root-relative paths for rooted writes so rollback can act through the same confined root. `docs/src/content/docs/setup/cli.md` documents that copied `@include` paths must stay within the workflow destination and that `--dir` must stay within the repository.

### Alternatives Considered

#### Alternative 1: Keep only lexical path validation

Cleaning the target and checking it against the destination before using ordinary file operations is inexpensive and blocks direct `..` traversal. It does not constrain later filesystem operations through symlinks or protect against a path component changing between validation and use. Lexical validation is retained as a first layer, but is insufficient on its own.

#### Alternative 2: Resolve symlinks with `filepath.EvalSymlinks` before writing

Resolving each target and comparing it with the destination would detect existing links that escape the destination. It leaves a check-then-use window and requires special handling for dangling links. Rooted operations enforce containment at the point of filesystem access, so this approach was not selected.

#### Alternative 3: Preserve warning-and-continue behavior

The add command could continue to succeed after a required include failed, preserving the previous partial-install behavior. That leaves users with a workflow missing a required dependency and a later, less direct failure. The implementation therefore returns required collection and copy errors; optional includes remain skippable.

#### Alternative 4: Reject every include path containing `..`

A blanket textual rejection would be simple, but would also reject paths such as `sub/../shared.md` whose cleaned destination remains inside the workflow directory. Validating the normalized destination and then confining filesystem operations avoids that unnecessary restriction.

### Consequences

#### Positive

- Local include writes remain within the workflow destination despite traversal attempts or symlinks, including when `--force` is used.
- Invalid destinations and failures to install required includes return explicit errors rather than silently producing an incomplete workflow.
- Regression tests cover traversal, nested targets, symlinked directories and files, dangling links, forced overwrites, and a `.github/workflows` symlink that escapes the repository.

#### Negative

- Commands that previously warned and continued after required include failures now return an error; users relying on partial installation must address the missing dependency.
- A `--dir` path outside the repository, including one that escapes through a symlink, is rejected.
- Confinement relies on Go's `os.Root` filesystem semantics (available from Go 1.24); the module's Go 1.27.4 requirement satisfies that API dependency.
- Validation and rooted operations are split between workflow-target resolution and include copying, so both paths must remain aligned as the add flow changes.

#### Neutral

- Missing optional includes and optional include parsing failures retain their skip behavior; a readable optional file is still copied if its Markdown cannot be parsed for nested includes.
- `@include` source files continue to be read from the package source; rooted operations apply to the installation destination.
