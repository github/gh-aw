---
emoji: "📅"
name: Weekly Issue Summary
description: Creates weekly summary of issue activity including trends, charts, and insights every Monday
timeout-minutes: 20
strict: true
on:
  schedule:
    - cron: "weekly on monday around 15:00"  # ~3 PM UTC on Mondays (scattered)
  workflow_dispatch:
permissions:
  copilot-requests: write
  issues: read
tracker-id: weekly-issue-summary
engine: pi
model: copilot/grok-4.6
network:
  allowed:
    - defaults
    - python
    - node
sandbox:
  agent:
    id: awf
tools:
  cli-proxy: true
  edit:
  bash:
    - "*"
  github:
    mode: gh-proxy
    min-integrity: approved
    toolsets: 
      - issues
imports:
  - shared/github-guard-policy.md
  - uses: shared/daily-audit-base.md
    with:
      title-prefix: "[Weekly Summary] "
      expires: 1d
  - shared/trends.md

  - shared/otlp.md
---

# Weekly Issue Summary

## Trend charts

Use the GitHub API to collect the last 30 days (or available data). Under `/tmp/gh-aw/python/data/`, write `issue_activity.csv` (daily opened, closed, and running open counts) and `issue_resolution.csv` (time-to-close statistics in days, lifespan distribution, and label categories over time). Include a date column and named metric columns in each.

Generate exactly two charts:

**Chart 1: Issue Activity Trends**
- Multi-line chart showing:
  - Issues opened per week (line or bar)
  - Issues closed per week (line or bar)
  - Net change (opened - closed) per week
  - Running total of open issues (line)
- X-axis: Week (last 12 weeks or 30 days)
- Y-axis: Count
- Save as: `/tmp/gh-aw/python/charts/issue_activity_trends.png`

**Chart 2: Issue Resolution Time Trends**
- Line chart with statistics showing:
  - Average time to close (in days, 7-day moving average)
  - Median time to close
  - Shaded area showing resolution time variance
- X-axis: Date (last 30 days)
- Y-axis: Days to resolution
- Save as: `/tmp/gh-aw/python/charts/issue_resolution_trends.png`

Use pandas for data and dates, matplotlib.pyplot and seaborn for plots. Use a professional palette, grid, large labels and legend, contextual titles and annotations, 12×7-inch figures, and at least 300 DPI. Format dates, rotate labels 45°, and call `plt.tight_layout()` before saving. With fewer than seven days, plot the available data, disclose the range, and consider bars for very sparse data.

Upload both charts via `upload asset` and embed the returned URLs in the discussion:

```markdown
### 📈 Issue Activity Trends

#### Weekly Activity Patterns
![Issue Activity Trends](URL_FROM_UPLOAD_ASSET_CHART_1)

[Brief 2-3 sentence analysis of issue activity trends, highlighting increases/decreases in activity or backlog growth]

#### Resolution Time Analysis
![Issue Resolution Trends](URL_FROM_UPLOAD_ASSET_CHART_2)

[Brief 2-3 sentence analysis of how quickly issues are being resolved, noting improvements or slowdowns]
```

## Weekly Analysis

Analyze all issues opened in ${{ github.repository }} in the last seven days. Report the total and notable patterns (labels and issue types); list issue numbers, titles, and authors in `<details>`. Follow `shared/reporting.md`: use `###` for main sections and `####` for subsections, keeping overview, trends, statistics, and recommendations visible.