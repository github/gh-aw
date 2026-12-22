# ADR-91657: Support Downstream Repository Batches in gh aw upgrade

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: pelikhan (PR author)\
**Related**: PR #91657

## Context

Downstream rollouts of agentic workflow upgrades were driven by `scripts/upgrade-downstream-repos.sh`. The script invoked `gh aw upgrade` once per repository and reconstructed each outcome from separate processes. Operators need to upgrade several repositories in one command without losing successful pull requests when one repository fails. The PR body states this goal directly.

The rollout also had two version-pin gaps:

- Existing `gh_aw_version` pins in `.github/workflows/aw.json` were not refreshed to the running compiler version.
- Legacy `compiler_version` keys were not migrated to the key recognized by the current schema.

Pre-existing org-mode upgrade (`--org` with `--repos`) covers one organization per invocation. It does not cover an explicit set of repositories across owners.

## Decision

Move batch orchestration into `gh aw upgrade` and keep the downstream script as a thin caller:

- **Repeatable `--repo`.** `--repo` becomes a string array (`pkg/cli/upgrade_command.go`). Each value is `[HOST/]owner/repo`, or an `owner/repo*` glob that is resolved through repository discovery (`pkg/cli/upgrade_repos.go`, `resolveUpgradeRepos`). Matches are deduplicated. Repositories without workflow Markdown sources are skipped with status `skipped: no workflow Markdown files` (`hasUpgradeWorkflowSources`).
- **Per-repository outcomes and partial failure.** `runUpgradeForRepos` continues after an individual failure and emits one `repository_completed` JSONL outcome per repository, including any PR URL created before a later step failed. The command returns a nonzero status when any repository fails (`errors.Join`).
- **One compiler version per batch.** Batch runs set `skipExtensionUpgrade`, matching org rollout workers, so the whole batch uses the running CLI version.
- **Version pin handling.** `updateUpgradeProjectVersion` sets an existing `gh_aw_version` to the exact running version and migrates `compiler_version` (`pkg/cli/version.go`). It does not add a pin to an unpinned repository. An explicit `--update-gh-aw-version` override is honored.
- **Script.** `scripts/upgrade-downstream-repos.sh` makes one batch invocation when the binary advertises repeatable `--repo`. Older prereleases fall back to one invocation per repository. The compilation-failure recovery check now reads the last `repository_completed` or `command_completed` event.

## Alternatives Considered

1. **Keep orchestration in the shell script.** The script would keep calling `gh aw upgrade` per repository and parse JSON in `jq`. Rejected because the script must rebuild per-repository outcomes, cannot reuse the CLI's glob discovery or workflow-source detection, and cannot share version-pin logic. *Inferred from the diff; the author should confirm.*
2. **Add a new top-level batch command.** A separate command would duplicate `upgrade`'s flags, PR creation, and JSONL reporting. Rejected in favor of widening the existing `--repo` flag. *Inferred from the diff; the author should confirm.*
3. **Use org mode only.** `--org` with `--repos` already accepts glob patterns, but it takes one organization per invocation and cannot express an explicit set across owners. Rejected. *Inferred from the existing CLI documentation; the author should confirm.*

## Consequences

### Positive

- One invocation can upgrade an explicit set of repositories, including `owner/repo*` patterns.
- Successful PR URLs are kept in JSONL output even when a later repository or step fails. Partial failure is visible through a nonzero exit status.
- All repositories in a batch use the same compiler version.
- Existing `gh_aw_version` pins and legacy `compiler_version` keys are brought up to date during upgrade.

### Negative

- The `upgrade` command surface grows. `--repo` now accepts repeated and glob values, a glob needs `GH_HOST` for host selection, and `--rollout-worker` rejects batch use.
- Batch repositories are processed sequentially in a single loop.
- Local upgrades now refresh an existing `gh_aw_version` pin without an explicit flag. This is a behavior change for operators who rely on the old pin.
- The script keeps a fallback path for older prereleases, which adds maintenance until those releases are no longer in use.
