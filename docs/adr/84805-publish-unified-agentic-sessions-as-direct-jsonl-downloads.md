# ADR-84805: Publish Unified Agentic Sessions as Direct JSONL Downloads

**Date:** 2026-12-05\
**Status:** Draft\
**Deciders:** Not recorded in PR evidence (PR authored by pelikhan)\
**Pull Request:** [#84805](https://github.com/github/gh-aw/pull/84805)

## Context

The conclusion job writes the redacted unified agentic session to `usage/aw_session.jsonl` and packages it inside the `usage` artifact. Per the PR body, workflow run readers must extract the `usage` ZIP to reach the session. That extraction step is the problem this PR addresses.

The `usage` artifact and its consumers, including GitHub Enterprise Server (GHES), must keep working unchanged. Reusable workflow calls prefix artifact names (`call-N-`) to avoid collisions between jobs.

Forces:

- Readers need the redacted session without unpacking an archive.
- The `usage` artifact format and its existing consumers cannot change.
- A raw (unarchived) upload takes its artifact name from the file name, so the session file must carry the artifact name without altering the `usage` artifact source.
- The `gh aw` bulk download path extracts run artifacts as ZIP archives, so raw artifacts need special handling there.

## Decision

The conclusion job publishes the redacted unified session as a second, unarchived artifact alongside the unchanged `usage` ZIP.

- `actions/setup/js/generate_usage_artifacts.cjs` copies the redacted session into a fresh `RUNNER_TEMP/gh-aw-uas-*` directory under the artifact file name (`uas.jsonl`, or `call-N-uas.jsonl` for reusable calls). It validates the file name pattern and requires a regular file in a non-symlinked usage directory, then emits a `uas_path` output.
- The compiler adds an `Upload unified agentic session artifact` step after the `usage` upload. The step uses a pinned `actions/upload-artifact` with `archive: false`, `if-no-files-found: error`, and `continue-on-error: true`. It is emitted only when `data.GHES` is false.
- `pkg/cli/logs_download.go` lists known raw artifacts up front so `gh run download` never attempts to unzip them.
- `pkg/constants` defines `UnifiedSessionArtifactName` (`uas.jsonl`), and `docs/src/content/docs/reference/artifacts.md` documents the new artifact.
- Compiled `.lock.yml` files are regenerated to include the step.

## Alternatives Considered

1. **Keep the ZIP-only status quo.** Every reader extracts the `usage` archive to reach the session. Rejected because removing that extraction step is the stated driver for this PR.
2. **Change the `usage` artifact to carry the raw session.** This would alter an artifact that existing consumers, including GHES, depend on. Rejected because the PR body requires the `usage` ZIP and its consumers to remain unchanged.
3. **Upload directly from the usage directory after renaming the session file.** A raw upload names the artifact after the file, so this would modify the `usage` artifact source. The code comment in `generate_usage_artifacts.cjs` records this as the reason for staging a copy instead. Rejected in favor of a staging copy.

## Consequences

Positive:

- Readers can download the redacted session directly from the run's Artifacts section without extracting a ZIP.
- The `usage` artifact format and its existing consumers are unchanged, so no migration is required for them.
- Staging a copy keeps the `usage` artifact source untouched. The new upload step uses `continue-on-error: true`, so a failure does not block the `usage` upload.

Negative:

- Each run stores the redacted session twice, once inside the `usage` ZIP and once as `uas.jsonl`. Storage follows the existing `GH_AW_DEFAULT_ARTIFACT_RETENTION_DAYS` setting.
- GHES compilations do not emit the new artifact, so readers on GHES still extract the ZIP. Behavior differs across hosts.
- The change touches 375 compiled `.lock.yml` files (+4,125 lines), and the reusable-call `call-N-uas.jsonl` naming adds another artifact-name variant to maintain.
- The in-repo download planner special-cases raw artifacts. This PR does not evaluate other external tools that bulk-extract every run artifact as a ZIP.
