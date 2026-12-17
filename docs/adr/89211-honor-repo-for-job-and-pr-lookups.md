# ADR-89211: Honor --repo for Job and Pull Request Lookups in `gh aw logs`

**Date**: 2026-12-16\
**Status**: Accepted\
**Deciders**: SivaKesava1 (PR author)

---

### Context

`gh aw logs --repo` already selects the repository for artifact and log downloads. The job-list and pull-request lifecycle lookups did not follow that selection. They used `repos/{owner}/{repo}/...` placeholders, which `gh` resolves from the current Git checkout or `GH_REPO`. As a result, the lookups fail outside a checkout and can query the wrong repository when `GH_REPO` conflicts with `--repo` ([Issue #89210](https://github.com/github/gh-aw/issues/89210)).

Batch downloads can mix runs from different repositories and hosts. Without `--repo`, each run's repository is derived from its run URL, so the target must be resolved per run. Job results must also match the requested attempt across all pages, an unavailable job list must not be treated as zero jobs, and a pull-request lifecycle check should run only for eligible attempts with confirmed zero jobs.

### Decision

Reuse the repository and host selected for each download for both saved summaries and processed results. Pass the repository, run ID and attempt together to the job-detail and pull-request lifecycle lookups. Keep the existing attempt selection, pagination and lifecycle eligibility rules.

Use `repositoryAPIArgs` when the target is known, whether from the explicit override or from the run URL. Reject dot segments in the owner or repository before requesting evidence. Keep the existing `repos/{owner}/{repo}` placeholder only when no target can be resolved. The command does not modify `GH_REPO`, and audit still looks up jobs by run ID alone.

The user-facing precedence (`--repo` over `GH_REPO` and the current checkout) is documented in `docs/src/content/docs/setup/cli.md`.

### Alternatives Considered

- **Set `GH_REPO` for each subprocess call.** The target still has to reach each lookup, and passing it through environment variables would duplicate the explicit request construction already used by artifact downloads.
- **Keep the variadic `attempts ...int` signature and add a separate `repo string` parameter.** This is a smaller conceptual change. It keeps run identity, attempt, and repository in separate arguments, which is harder to keep consistent across the job and lifecycle call paths.
- **Resolve one repository for the whole command.** This is rejected because a batch can contain runs from different repositories and hosts, and without `--repo` the repository is derived per run from its URL.

### Consequences

**Positive**

- Job and pull-request lifecycle lookups work from an empty directory or an unrelated checkout. In batches, each run uses its own repository and host. `TestLogsEvidenceUsesDownloadRepository` covers these cases.
- The target is explicit on the call path, so no process-wide environment is modified.
- Job-detail and lifecycle lookups share one target type and one request-building helper.

**Negative**

- Paths that construct a download result must carry its resolved target forward; otherwise evidence lookups fall back to ambient GitHub CLI context. The regression test exercises both the saved summary and the processed result.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
