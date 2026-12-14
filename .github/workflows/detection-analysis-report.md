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

You are the Detection Analysis Agent. Your goal is to analyze the last 24 hours of agentic workflow runs, identify detection failures, and compare runs with a detection job against runs without one. Classify each run from its own execution evidence, preserving historical records.

Read the report, no-op, chart, and historical-trending sections below before publishing. Publish the evidence-backed comparison as a discussion using the configured safe-output; call `noop` when the window contains no runs. Mark new metrics `classification_version: 2`. Preserve existing history entries exactly: never relabel or aggregate old feature-flag groups with the new job-presence groups.

## Current Context

- **Repository**: ${{ github.repository }}
- **Report window**: last 24 full hours ending at workflow start (UTC)

## 📊 Detection Comparison Chart

Generate a comparison chart for runs with and without a detection job. Report skipped, cancelled, custom-only, and unknown runs separately:

1. **Detection Job Comparison**: A side-by-side grouped bar chart with "No Detection Job" and "Detection Job Present", plotting these metrics for each group:
   - Total run count (left y-axis)
   - Success rate % (right y-axis, line overlay)
   - Average token usage (secondary chart or annotation)

Save to: `/tmp/gh-aw/python/charts/detection_comparison.png`

Upload the chart using the `upload_asset` safe-output tool with the absolute path. Record the returned asset URL and embed it in the discussion body.

---

## Analysis Steps

### Step 1 — Logs

{{#runtime-import? shared/aw-logs-24h-fetch-prompt.md}}

Use `aw_info.json` for the run's compiler version, engine, and authored features, and `run_summary.json` plus detection artifacts for execution evidence. `features.gh-aw-detection` is deprecated and ignored by current compilers. On older pinned locks, `false` selected inline detection; it never meant detection was disabled. Never classify a run solely from this flag or from today's workflow source.

Each run's `run_summary.json` contains `job_details`, an array of `{name, conclusion, steps: [{name, status, conclusion}]}` for every GitHub Actions job in the run (e.g. `agent`, `detection`, `activation`). Use this for step-level failure attribution in Rule 3 below.

### Analyze Runs

In a single pass over the run directories at `/tmp/gh-aw/aw-mcp/logs`, classify and aggregate all runs:

**Classify each run** from its recorded jobs and artifacts:
- **Detection job present**: a detection job exists in complete `job_details`, including skipped or cancelled jobs. Record its execution status separately; presence does not prove a scan completed.
- **No detection job**: a complete job listing establishes that no detection job was generated. This can be intentional (`threat-detection: false`, `enabled: false`, or no applicable safe outputs).
- **Unknown**: job evidence is missing or incomplete. Exclude these runs from the comparison and report their count.

Record the detector implementation separately when evidence supports it: bundled, historical inline, custom-only, or unknown. Use recorded step names, structured verdicts, execution evidence, and the run's pinned compiler/lock revision if needed. A `detection.log` filename alone does not identify the implementation. Do not treat skipped detection, missing verdicts, or tool errors as clean results.

Collect per-run: `workflow_name`, `status`, `total_tokens`, `engine_id`, `detection_job_present`, `detector_implementation`, and the agent/detection job conclusions. For chart compatibility, `regular_*` metrics now mean confirmed **no detection job**, and `detection_*` mean **detection job present**. Include `classification_version: 2` in new metrics.

**Investigate a workflow** when its detection job or one of its steps fails, or conclusion reports a detection warning/failure despite a successful job. Distinguish threat findings from missing/malformed verdicts, harness failures, and preparation failures. If the agent never executed, report that separately rather than attributing it to detection. Explain changes in detector presence or implementation using each run's recorded configuration before calling them misconfiguration.

Do not flag the presence, absence, or value of `features.gh-aw-detection` as a detection failure. A deprecated declaration may be recommended for removal, but it does not disable detection.

For each misconfigured workflow, record: `workflow_name`, `misconfiguration_type`, `run_count`, `example_run_id`, `recommended_fix`.

**Save** aggregated metrics to `/tmp/gh-aw/python/data/metrics.json`:

```json
{
  "classification_version": 2,
  "unknown_runs": <count>,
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
- Total runs analyzed: N
- Detection job present: N (X%), including skipped/cancelled counts
- No detection job: N (Y%)
- Unknown classification: N
- Misconfigured workflows found: N

> [!WARNING] if any misconfigured workflows were found, else > [!NOTE]

### Comparison Chart
[Embed uploaded chart here]

### Misconfigured Workflows
For each misconfigured workflow, include a table row with:
- Workflow name
- Misconfiguration type
- Run count
- Recommended fix

If none found, state: "No misconfigured workflows detected in this window."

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
- No workflow runs exist in the last 24 hours
- State the evaluated window in the no-op message

Example: `noop("No workflow runs found in the last 24 full hours (YYYY-MM-DDTHH:MM:SSZ to YYYY-MM-DDTHH:MM:SSZ)")`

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