---
title: Ephemerals
description: Features for automatically expiring workflow resources and reducing noise in your repositories
sidebar:
  order: 9
---

GitHub Agentic Workflows includes "ephemeral" features that expire resources and reduce repository noise. They stop scheduled workflows at deadlines, auto-close issues and discussions, hide older comments, and isolate automation via the [side repository pattern](/gh-aw/patterns/multi-repo-ops/#using-a-side-repository).

## Expiration Features

### Workflow Stop-After

Disable workflow triggering after a deadline to control costs and prevent indefinite runs.

```yaml wrap
on: weekly on monday
  stop-after: "+25h"  # 25 hours from compilation time
```

Accepted formats are absolute dates (`YYYY-MM-DD`, `MM/DD/YYYY`, `DD/MM/YYYY`, `January 2 2006`, `1st June 2025`, ISO 8601) and relative deltas such as `+7d`, `+25h`, or `+1d12h30m`, all calculated from compilation time. The minimum granularity is hours, so minute-only units such as `+30m` are not allowed.

At the deadline, new runs are prevented while existing runs complete. Recompiling keeps the stored stop time unless you pass `gh aw compile --refresh-stop-time`.

See [Triggers Reference](/gh-aw/reference/triggers/#stop-after-configuration-stop-after) for complete documentation.

### Safe Output Expiration

Auto-close issues, discussions, and pull requests after a set period. This generates a maintenance workflow that runs at suitable intervals.

```yaml wrap
safe-outputs:
  create-issue:
    expires: 7  # Auto-close after 7 days
    labels: [automation, agentic]
  create-discussion:
    expires: 3  # Auto-close after 3 days as "OUTDATED"
    category: "general"
  create-pull-request:
    expires: 14  # Auto-close after 14 days (same-repo only)
    draft: true
```

Supported formats are an integer day count (for example, `7`) or a relative duration such as `2h`, `7d`, `2w`, `1m`, or `1y`. Values under 24 hours are rounded up to a 1-day minimum.

**Maintenance generation is lazy**: `agentics-maintenance.yml` is generated only when a workflow sets `expires` on `create-issue`, `create-discussion`, or `create-pull-request`, or explicitly configures `safe-outputs.noop`. The implicit `noop` fallback added with `safe-outputs` (with `report-as-issue: false`) does not trigger generation.

Enabled steering (`safe-outputs.steer`) also generates maintenance, even without expiring safe outputs. The `cleanup-stale-steering-issues` job runs on the maintenance schedule (daily unless an expiration needs a shorter interval). It closes `[WIP]` steering issues older than 24 hours whose run has finished: as completed after a successful run, or as not planned after a failed or cancelled run left the issue behind instead of reusing it for the failure report. Issues from any other conclusion stay open. Each issue is re-checked before closing, so one retitled into a failure report is kept. At most 100 issues close per run.

Closing removes `[WIP]` from the title and sets the status to `completed`, `failed`, or `cancelled`, matching the run outcome.

**Maintenance frequency** is set by the shortest expiration across all workflows:

| Shortest Expiration | Maintenance Frequency |
|---------------------|----------------------|
| 1 day or less | Every 2 hours |
| 2 days | Every 6 hours |
| 3-4 days | Every 12 hours |
| 5+ days | Daily |

**Expiration markers**: Created items get a visible checkbox line with an XML comment:
```markdown
- [x] expires <!-- gh-aw-expires: 2026-01-14T15:30:00.000Z --> on Jan 14, 2026, 3:30 PM UTC
```

The maintenance workflow closes items with a checked marker (with or without a `> ` blockquote prefix; markers in fenced code blocks are ignored), adding a comment and resolution reason. To prevent expiration, uncheck the box.

### Cache-Memory Cleanup

Each scheduled maintenance run removes outdated [cache-memory](/gh-aw/reference/cache-memory/) entries. Keys follow `memory-{workflow}-{run-id}`. The cleanup groups caches by workflow prefix, keeps the latest run ID per group, and deletes older entries, so storage stays bounded.

The cleanup pauses if the API rate limit runs low, and its job summary reports caches found, kept, and deleted.

You can also run cleanup manually with the `clean_cache_memories` operation (see [Manual maintenance operations](#manual-maintenance-operations)).

### Manual Maintenance Operations

Admins and maintainers can run bulk operations on `agentics-maintenance.yml` via `workflow_dispatch` (Actions UI or CLI). Operations are unavailable on forks.

Available operations:

| Operation | Description |
|-----------|-------------|
| `disable` | Disable all agentic workflows in the repository |
| `enable` | Re-enable all agentic workflows in the repository |
| `update` | Recompile workflows and create a PR if files changed |
| `upgrade` | Upgrade to the latest version and open a PR if files changed |
| `safe_outputs` | Replay safe outputs from a specific workflow run (requires a run URL or run ID) |
| `create_labels` | Create any repository labels referenced in safe-outputs that do not yet exist |
| `clean_cache_memories` | Clean up outdated cache-memory entries (same as the automated scheduled cleanup) |
| `validate` | Run all linters and file an issue if findings are detected |
| `activity_report` | Create an issue with an activity report for the last 24 hours, week, and month |
| `forecast` | Create an issue with a workflow token-usage forecast (JSON results) |

**Details for select operations:**

`update` and `upgrade` run `gh aw update` or `gh aw upgrade`, stage changes, and open a PR for review. After merging, run `gh aw compile`. See [Upgrading Workflows](/gh-aw/setup/working-with-workflows/#upgrading-workflows) for the manual process.

`safe_outputs` replays safe outputs from a previous run, given as a run URL or numeric ID in `run_url`.

`create_labels` runs `gh aw compile --json --no-emit` and creates any missing labels referenced by safe outputs, using deterministic pastel colors. It requires `issues: write`.

`validate` runs `gh aw compile --validate --no-emit --zizmor --actionlint --poutine --verbose` and creates or updates `[aw] workflow validation findings` if errors or warnings are found.

`activity_report` runs `gh aw logs --format markdown` for the last 24 hours, 7 days, and 30 days (up to 1000 runs each) and creates `[aw] agentic status report`, with one collapsible `<details>` block per range. Logs are cached under `./.cache/gh-aw/activity-report-logs`. The job times out after 2 hours and skips the 30-day query when the API is rate-limited.

`forecast` warms the cache with `gh aw logs --artifacts agent`, then runs `gh aw forecast --repo <owner/repo> --timeout 30 --json` with a 30-minute graceful timeout. It always creates a summary issue: `[aw] workflow forecast report`, or `[aw] workflow forecast report (error)` on timeout or failure.

### Maintenance Configuration

Customize the maintenance runner, or disable maintenance, in `.github/workflows/aw.json`:

```json
{
  "maintenance": {
    "runs_on": "ubuntu-latest",
    "action_failure_issue_expires": 72,
    "disabled_jobs": [
      "close-expired-entities",
      "apply_safe_outputs",
      "label_apply_safe_outputs"
    ]
  }
}
```

`runs_on` accepts a string or an array for multi-label runners, such as `["self-hosted", "linux"]`. The default runner is `ubuntu-slim`.

`action_failure_issue_expires` sets expiration, in hours, for failure issues opened by the conclusion job, including grouped parent issues when `group-reports: true`. The default is `168` (7 days).

Setting `action_failure_issue_expires` explicitly opts in: it generates `agentics-maintenance.yml` (if no other expiring output already does) so the scheduled `close-expired-entities` job can enforce it. If it is unset and no output needs scheduled maintenance, failure issues get no expiration marker, because no job would close them.

If `aw.json` cannot be loaded or validated, compilation keeps the default 168-hour expiration and warns with the config path and fallback value.

`disabled_jobs` omits maintenance jobs from the generated workflow. Job IDs are case-insensitive, and `_` and `-` are equivalent.

Supported job IDs:

| Job ID | Effect when disabled |
| --- | --- |
| `close-expired-entities` | Omits `close-expired-discussions`, `close-expired-issues`, and `close-expired-pull-requests`. |
| `apply_safe_outputs` | Omits the `safe_outputs` replay job. `workflow_call.outputs.applied_run_url` then falls back to `inputs.run_url`. |
| `label_disable_agentic_workflow` | Omits the label-triggered disable workflow job. |
| `label_apply_safe_outputs` | Omits the label-triggered safe-outputs replay job. |
| `run_operation` | Omits the job handling `disable`, `enable`, `update`, and `upgrade`. |
| `update_pull_request_branches` | Omits the pull request branch update job. |
| `validate_workflows` | Omits the `validate` operation job. Use the job ID, not `validate`, in `disabled_jobs`. |
| `activity_report` | Omits the activity report job. |
| `forecast_report` | Omits the `forecast` operation job. |
| `close_agentic_workflows_issues` | Omits the issue cleanup job. |
| `create_labels` | Omits the label creation job. |
| `cleanup-cache-memory` | Omits the cache-memory cleanup job (generated only when a workflow uses cache memory). |
| `cleanup-stale-steering-issues` | Omits scheduled stale steering issue cleanup (generated only when a workflow enables steering). |

Unrecognized job IDs are rejected during config validation.

See [Self-Hosted Runners](/gh-aw/reference/self-hosted-runners/#configuring-the-maintenance-workflow-runner) for more details.

**Disable maintenance entirely:**

```json
{
  "maintenance": false
}
```

When disabled, the compiler deletes any existing `agentics-maintenance.yml` and warns about workflows that use `expires`, since expiration depends on that workflow.

> [!WARNING]
> Disabling maintenance stops automatic expiration of issues, discussions, and pull requests. Any `expires` setting becomes a no-op until maintenance is re-enabled.

### Close Older Issues

```yaml wrap
safe-outputs:
  create-issue:
    close-older-issues: true  # Close previous reports
```

Up to 10 older issues with the same workflow-id marker are closed as "not planned" when a new one is created, each with a linking comment. Requires `GH_AW_WORKFLOW_ID` and permissions.

## Noise Reduction Features

### Hide Older Comments

Minimize earlier comments from the same workflow before posting a new one, for status updates.

```yaml wrap
safe-outputs:
  add-comment:
    hide-older-comments: true
    allowed-reasons: [outdated]  # Optional: restrict hiding reasons
```

Earlier comments are matched by `GITHUB_WORKFLOW` and hidden, not deleted. Use `allowed-reasons` to restrict the minimization reason: `spam`, `abuse`, `off_topic`, `outdated` (default), `resolved`, or `low_quality`.

See [Safe Outputs Reference](/gh-aw/reference/safe-outputs/#hide-older-comments) for complete documentation.

### Side Repository Pattern

Run workflows from a separate "side" repository that targets your main codebase, keeping AI-generated issues, comments, and runs out of production. See [MultiRepoOps — Side Repository](/gh-aw/patterns/multi-repo-ops/#using-a-side-repository) for setup.

### Text Sanitization

Control which repository references (`#123`, `owner/repo#456`) may appear in workflow output. References to unlisted repositories are wrapped in backticks so GitHub creates no timeline items.

```yaml wrap
safe-outputs:
  allowed-github-references: []  # Escape all references
  create-issue:
    target-repo: "my-org/main-repo"
```

### Use Discussions Instead of Issues

For ephemeral content, prefer discussions: they carry less search weight and don't clutter project boards.

```yaml wrap
safe-outputs:
  create-discussion:
    category: "Status Updates"
    expires: 14  # Close after 2 weeks
    close-older-discussions: true  # Replace previous reports
```

## Learn More

- [Triggers Reference](/gh-aw/reference/triggers/) for complete trigger configuration, including `stop-after`
- [Safe Outputs Reference](/gh-aw/reference/safe-outputs/) for all safe output types and expiration options
- [MultiRepoOps](/gh-aw/patterns/multi-repo-ops/) for side-repository setup
