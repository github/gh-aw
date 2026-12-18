# Enforce gh_aw_version ranges at CLI startup

- **Status:** Draft
- **Deciders:** pelikhan (PR author)
- **Date:** 2026-12-17
- **PR:** [#89844](https://github.com/github/gh-aw/pull/89844)
- **Issue:** None linked

## Context

Repositories configure gh-aw through `aw.json`. Before this change, the `gh aw` CLI ran regardless of which version a repository expected. An incompatible compiler could therefore rewrite generated workflow files with no signal to the repository.

The PR adds a `gh_aw_version` key to `aw.json` that holds a SemVer range such as `>=1.2.0 <2.0.0`. The forces are:

- Compiled output can change between CLI releases, so the mismatch must stop the command before any file is written.
- Help and version output must remain available so users can troubleshoot a mismatch.
- Repositories that omit the key must keep today's behavior.
- A stale range needs a recovery path that does not require hand-editing JSON.

## Decision

Check `gh_aw_version` at CLI startup for every subcommand, before the command runs:

1. The root `PersistentPreRunE` hook loads `aw.json` through `workflow.LoadCLIRepoConfig`. A mismatch, an invalid range, or an unversioned build such as `dev` returns `ErrCompilerVersion` and stops the command. `cobra.EnableTraverseRunHooks` is enabled so the check also runs for subcommands that define their own hooks. `version` and `help` are exempt.
2. Library callers of `workflow.LoadRepoConfig` do not perform the version check. A nil version validates the range syntax only.
3. Two explicit escape hatches are provided:
   - `--ignore-gh-aw-version` skips the check for one invocation and leaves `aw.json` unchanged.
   - `--update-gh-aw-version[=range]` writes `gh_aw_version` to `aw.json`, creating the file if needed, before the command runs. The default value is the running version. The new range must include the running version.

Range syntax: comparisons are separated by spaces or commas and use `<`, `<=`, `>`, `>=`, or `=`. A bare version is an exact match.

## Alternatives Considered

- **Warn and continue.** The CLI would print a message and still compile. This does not prevent an incompatible compiler from changing generated files, which is the problem this change addresses. The diff returns an error from startup, so the hard stop is the chosen behavior.
- **Check inside individual commands such as `compile`.** This keeps the change local, but commands with their own run hooks could skip the check, and each new command would have to repeat it. The diff enables traversal of parent run hooks so one root check covers all subcommands.

## Consequences

Positive:

- An incompatible CLI stops before it writes generated files. The error names the running version and the required range.
- One root-level check covers every subcommand. `--update-gh-aw-version` gives a single-step fix that also validates the new range.
- Repositories that omit `gh_aw_version` see no change.

Negative:

- Unversioned builds such as `dev` fail in any repository that sets a range, which adds friction for local development.
- `--ignore-gh-aw-version` bypasses the check on each invocation and leaves no record in `aw.json`.
- `cobra.EnableTraverseRunHooks` is a global setting. It changes hook execution for every command that has parent hooks, not only for the version check.
- An invalid `gh_aw_version` value, such as a non-string, a blank string, or a malformed range, stops every command, including commands that do not compile anything.

---

*Drafted by the Design Decision Gate; pending review by the PR author.*
