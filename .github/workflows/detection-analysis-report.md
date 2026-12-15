---
emoji: "🔎"
description: Daily analysis of detection job execution, failures, and performance
on:
  schedule:
    - cron: "05 23 * * *" # Offset from other nightly scheduled workflows
  workflow_dispatch:
timeout-minutes: 45
max-ai-credits: 1500
max-daily-ai-credits: 10000
permissions:
  contents: read
  actions: read
  issues: read
  discussions: read
tracker-id: detection-analysis-report-daily
engine:
  id: claude
  mcp:
    tool-timeout: 10m
tools:
  cli-proxy: true
  agentic-workflows:
  timeout: 300
safe-outputs:
  mentions: false
  allowed-github-references: []
  max-bot-mentions: 1
imports:
  - uses: shared/daily-audit-charts.md
    with:
      title-prefix: "[detection-analysis] "
      expires: 3d
  - uses: shared/aw-logs-24h-fetch-setup.md
  - shared/reporting.md
evals:
  - id: detection_runs_analyzed
    question: Did the agent analyze detection jobs for workflow misconfiguration and performance differences?
  - id: detection_report_created
    question: Did the agent create a report with evidence-backed detection findings or recommendations?
---

# Detection Analysis Report

Analyze collected agentic runs from the last 24 hours for detection failures and compare detection-job presence. Classify from each run's execution evidence; preserve historical records.

Read the report, no-op, chart, and historical-trending sections below before publishing. Publish the evidence-backed comparison as a discussion using the configured safe-output; call `noop` when no runs were collected, stating the collection limits. Mark new metrics `classification_version: 2`. Preserve existing history entries exactly: never relabel or aggregate old feature-flag groups with the new job-presence groups.

## Current Context

- **Repository**: ${{ github.repository }}
- **Report window**: last 24 full hours ending at workflow start (UTC)

Compare collected runs with and without a detection job. Count skipped/cancelled detection jobs, custom-only scans, and unknown classifications separately. The prefetch excludes whole-run skipped/cancelled outcomes: report those overall counts as unavailable, never zero. Label all totals and rates as applying only to collected runs.

## Analysis Steps

### Step 1 — Logs

{{#runtime-import? shared/aw-logs-24h-fetch-prompt.md}}

Use `aw_info.json` for the run's compiler version, engine, and authored features, and `run_summary.json` plus detection artifacts for execution evidence. `features.gh-aw-detection` is deprecated and ignored by current compilers. On older pinned locks, `false` selected inline detection; it never meant detection was disabled. Never classify a run solely from this flag or from today's workflow source.

Override the imported completeness wording: prefetched `job_details` can be partial and covers only the current attempt. Use observed failures for attribution, but never infer job absence from this array alone.

### Analyze Runs

In a single pass over the run directories at `/tmp/gh-aw/aw-mcp/logs`, classify and aggregate all runs:

**Classify each run** from its recorded jobs and artifacts:
- **Detection job present**: a recorded detection job exists in any attempt, including skipped/cancelled jobs. Presence does not prove a completed scan.
- **No detection job**: only with separately validated, complete job evidence covering every attempt and no detection job. Fetch all pages with the jobs API `filter=all`, validate every page/job, deduplicate job IDs, and require the unique count to equal a consistent `total_count`. Reject truncated, malformed, failed, or changing responses.
- **Unknown**: no detection job was observed and complete evidence across all attempts is unavailable. A nonempty or empty prefetched list is insufficient. Exclude these runs from the comparison and report their count.

Do not expand tool permissions to obtain missing evidence; classify it as unknown if permitted tools cannot establish completeness. Record attempt IDs with job statuses; do not combine an earlier scan with a later attempt's verdict or failure. Count each run once in the comparison and each observed detection job once in skipped/cancelled job counts.

Record the detector implementation separately when evidence supports it: bundled, historical inline, custom-only, or unknown. Use recorded step names, structured verdicts, execution evidence, and the run's pinned compiler/lock revision if needed. A `detection.log` filename alone does not identify the implementation. Do not treat skipped detection, missing verdicts, or tool errors as clean results.

Collect per-run: `workflow_name`, `status`, `total_tokens`, `engine_id`, `detection_job_present`, `detector_implementation`, and the agent/detection job conclusions. For chart compatibility, `regular_*` metrics now mean confirmed **no detection job**, and `detection_*` mean **detection job present**. Include `classification_version: 2` in new metrics.

**Investigate a workflow** when its detection job or one of its steps fails, or conclusion reports a detection warning/failure despite a successful job. Distinguish threat findings from missing/malformed verdicts, harness failures, and preparation failures. If the agent never executed, report that separately rather than attributing it to detection. Explain changes in detector presence or implementation using each run's recorded configuration before calling them misconfiguration.

Do not flag the presence, absence, or value of `features.gh-aw-detection` as a detection failure. A deprecated declaration may be recommended for removal, but it does not disable detection.

**Count misconfiguration deterministically:** count distinct workflows with at least one run proving that its recorded configuration caused a detection failure through (1) an invalid engine/model/provider setting, (2) a required credential missing because of its secret/env mapping or permission configuration, or (3) an authored checkout/path/tool requirement incompatible with its configured preparation steps or permissions. Require both the run's pinned configuration and a matching diagnostic; do not infer a cause from a missing verdict alone.

Threat findings, intentional disabling, skipped/cancelled jobs, provider outages/rate limits, unexplained harness failures, and incomplete evidence do not count. Report unresolved investigations separately. `misconfigured_count` is the number of distinct qualifying workflows, not failing runs or categories; each row's `run_count` counts distinct runs with a proven qualifying cause. Deduplicate a workflow across categories and rerun attempts.

For each misconfigured workflow, record: `workflow_name`, `misconfiguration_type`, `run_count`, `example_run_id`, `recommended_fix`.

**Save** aggregated metrics to `/tmp/gh-aw/python/data/metrics.json`:

```json
{
  "classification_version": 2,
  "unknown_runs": <count>,
  "overall_skipped_runs": null,
  "overall_cancelled_runs": null,
  "detection_skipped_jobs": <observed job count>,
  "detection_cancelled_jobs": <observed job count>,
  "custom_only_runs": <confirmed run count>,
  "regular_runs": <count>,
  "detection_runs": <count>,
  "regular_success_rate": <percent>,
  "detection_success_rate": <percent>,
  "regular_failure_count": <count>,
  "detection_failure_count": <count>,
  "regular_avg_tokens": <mean>,
  "detection_avg_tokens": <mean>,
  "misconfigured_count": <count>
}
```

<!-- instruction-prefix-end -->

## 📊 Detection Comparison Chart

1. **Detection Job Comparison**: A side-by-side grouped bar chart with "No Detection Job" and "Detection Job Present", plotting these metrics for each group:
   - Total run count (left y-axis)
   - Success rate % (right y-axis, line overlay)
   - Average token usage (secondary chart or annotation)

Save to: `/tmp/gh-aw/python/charts/detection_comparison.png`

Upload the chart using the `upload_asset` safe-output tool with the absolute path. Record the returned asset URL and embed it in the discussion body.

---


### Step 5 — Generate Chart

```bash
python3 .github/scripts/detection_comparison.py \
  --metrics /tmp/gh-aw/python/data/metrics.json \
  --output /tmp/gh-aw/python/charts/detection_comparison.png
```

Upload the chart using the `upload_asset` safe-output tool. Record the returned asset URL and embed it in the discussion body.

### Step 6 — Historical Trending

Use the `update-detection-trending` agent to append today's metrics to the cache-memory trending history and optionally generate a trend chart.

If `/tmp/gh-aw/python/charts/detection_trend.png` was generated, upload it with `upload_asset` and embed in the report under "View Historical Trend".

---

## Report Structure

Publish a discussion using the configured safe-output. Structure the body as:

### Summary
- Window evaluated: last 24 full hours (UTC)
- Collected runs analyzed: N (not a complete census of all outcomes)
- Whole-run skipped/cancelled totals: unavailable from the prefetch
- Detection job present: N (X% of collected runs); observed skipped/cancelled detection jobs: N/N
- Confirmed custom-only runs: N
- No detection job: N (Y%)
- Unknown classification: N
- Confirmed misconfigured workflows: N (using the counting criteria above)
- Unresolved investigations: N, with missing evidence stated

> [!WARNING] if any misconfigured workflows were found, else > [!NOTE]

### Comparison Chart
[Embed uploaded chart here]

### Misconfigured Workflows
For each misconfigured workflow, include a table row with:
- Workflow name
- Misconfiguration type
- Run count
- Recommended fix

If none found, state: "No configuration-caused detection failures confirmed in collected runs."

<details>
<summary>View All Run Metrics</summary>

Full per-workflow breakdown table with detection status, success rate, and token usage.

</details>

<details>
<summary>View Historical Trend</summary>

[Embed trend chart here if available]

</details>

### Recommendations
Actionable next steps for any misconfigured workflows or patterns.

---

## No-Op Criteria

Call `noop` with a brief explanation when:
- No workflow runs were collected in the window; do not claim no runs existed
- State the evaluated window in the no-op message

Example: `noop("No runs collected for YYYY-MM-DDTHH:MM:SSZ to YYYY-MM-DDTHH:MM:SSZ; skipped/cancelled runs are excluded by the prefetch")`

---

## agent: `update-detection-trending`
---
model: small
description: Appends detection metrics to cache-memory trending history and generates a trend chart when ≥7 days of data exist
---
Append today's detection metrics to the cache-memory trending history store.

Create the directory before writing:

```bash
mkdir -p /tmp/gh-aw/cache-memory/trending/detection-metrics
```

Read `/tmp/gh-aw/python/data/metrics.json` and append one JSON line to `/tmp/gh-aw/cache-memory/trending/detection-metrics/history.jsonl`:

```json
{"timestamp": "<ISO-8601 UTC>", "classification_version": 2, "unknown_runs": N, "regular_runs": N, "detection_runs": N, "regular_success_rate": X.X, "detection_success_rate": X.X, "regular_avg_tokens": X, "detection_avg_tokens": X, "misconfigured_count": N}
```

Preserve existing history entries exactly. Entries without `classification_version: 2` used the old feature-flag grouping; do not relabel them, rewrite them, or aggregate them with version 2 metrics. Show them in a separately labelled legacy series if needed.

If the history file has ≥7 version 2 entries, generate a 30-day trend chart at `/tmp/gh-aw/python/charts/detection_trend.png`:
- Line chart: version 2 `regular_runs` (No Detection Job) vs. `detection_runs` (Detection Job Present) per day for the last 30 days
- Shaded area band for the detection success rate
- Style: seaborn whitegrid, 12×7 inches, 150 DPI