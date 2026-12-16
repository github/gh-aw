# ADR-89211: Honor --repo for Job and Pull Request Lookups in `gh aw logs`

**Date**: 2026-12-16\
**Status**: Draft\
**Deciders**: SivaKesava1 (PR author, pending review)

---

### Context

`gh aw logs --repo` already selects the repository for artifact and log downloads. The job-list and pull-request lifecycle lookups did not follow that selection. They used `repos/{owner}/{repo}/...` placeholders, which `gh` resolves from the current Git checkout or `GH_REPO`. As a result, the lookups fail outside a checkout and can query the wrong repository when `GH_REPO` conflicts with `--repo` ([Issue #89210](https://github.com/github/gh-aw/issues/89210)).

Batch downloads can mix runs from different repositories and hosts. Without `--repo`, each run's repository is derived from its run URL, so the target must be resolved per run. Job results must also match the requested attempt across all pages, an unavailable job list must not be treated as zero jobs, and a pull-request lifecycle check should run only for eligible attempts with confirmed zero jobs.

### Decision

Resolve the `[HOST/]owner/repo` target for each download and carry it on the `DownloadResult` (`repoTarget`). `processSingleRunDownload` sets it from the per-run repository context. Job-detail and pull-request lifecycle lookups receive an explicit `jobDetailsTarget{runID, attempt, repo}` value in place of a bare run ID and variadic `attempts ...int`.

When the target repository is set, the request is built with `repositoryAPIArgs`, so `gh` receives the explicit repository and host. When it is empty, the existing `repos/{owner}/{repo}` placeholder path is kept, so behavior without `--repo` does not change. The command does not set or override `GH_REPO` in the process environment.

The user-facing precedence (`--repo` over `GH_REPO` and the current checkout) is documented in `docs/src/content/docs/setup/cli.md`.

### Alternatives Considered

- **Set `GH_REPO` for each subprocess call.** This keeps call sites unchanged. However, it moves the target into ambient process state rather than the data flow, and each run's target still has to reach the call site, so it does not remove the need to carry per-run data.
- **Keep the variadic `attempts ...int` signature and add a separate `repo string` parameter.** This is a smaller conceptual change. It keeps run identity, attempt, and repository in separate arguments, which is harder to keep consistent across the job and lifecycle call paths.
- **Resolve one repository for the whole command.** This is rejected because a batch can contain runs from different repositories and hosts, and without `--repo` the repository is derived per run from its URL.

### Consequences

**Positive**

- Job and pull-request lifecycle lookups work from an empty directory or an unrelated checkout. In batches, each run uses its own repository and host. `TestLogsEvidenceUsesDownloadRepository` covers these cases.
- The target is explicit on the call path, so no process-wide environment is modified.
- Job-detail and lifecycle lookups share one target type and one request-building helper.

**Negative**

- The signatures of `fetchJobDetails`, `fetchJobDetailsWithCounts`, `fetchObsoletePREvidence`, and `fetchPRLifecycleForProcessedRun` change. Callers and test stubs must move together.
- Two request shapes now exist: placeholder paths without `--repo` and explicit `repositoryAPIArgs` with `--repo`. They must stay behaviorally equivalent, and the tests are the only guard.
- Any new code path that creates a `DownloadResult` must set `repoTarget`. If it does not, lookups fall back to the current checkout.
