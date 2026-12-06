---
private: true
emoji: "📦"
description: Generates a comprehensive summary of GitHub Actions artifacts usage across all workflows in the repository
on:
  workflow_dispatch:
max-daily-ai-credits: 10000
permissions:
  contents: read
  actions: read
  copilot-requests: write
engine:
  id: codex
  model-provider: openai
model: openai/gpt-6-luna
network:
  allowed:
    - defaults
    - node
sandbox:
  agent:
    id: awf
tools:
  work-queue:
    worker: true
    require-assignment: true
  cli-proxy: true
  edit:
  bash: true
  github:
    mode: local
    toolsets: [actions, repos]
safe-outputs:
  create-discussion:
    expires: 1d
    category: "artifacts"
    max: 1
    fallback-to-issue: false
    close-older-discussions: true
timeout-minutes: 15
strict: true
imports:
  - shared/daily-report-worker.md
  - shared/reporting.md
  - shared/safe-output-app.md
  - shared/otlp.md
  - shared/graders.md
features:
  gh-aw-detection: true
evals:
  - id: artifacts_analyzed
    question: Did the agent analyze GitHub Actions artifacts usage across all workflows in the repository?
  - id: summary_produced
    question: Was a comprehensive summary report of artifacts usage produced?

---

### Artifacts Summary

Use the GitHub API to list all workflows in ${{ github.repository }} and collect run artifacts in the 30-day window ending at midnight UTC after the assigned `report_date`. Include successful and failed runs; exclude cancelled runs and workflows without artifacts. Calculate artifact count, total and average size (MB/GB), latest run date, and active/inactive status per workflow.

Use `###` or lower headings. Keep the summary and decision-relevant metrics visible; collapse long tables, lists, and evidence. Use `- [ ]` for follow-ups and `[§12345](https://github.com/${{ github.repository }}/actions/runs/12345)` for run links.

#### Output Format

Create a discussion titled "Artifacts Usage Report - [report_date]" with a markdown table like this:

```markdown
### Summary

One or two sentences with the outcome and the most important storage metric.

### Key Metrics and Issues

State the total artifacts and storage used, plus the most important trend or concern.

<details>
<summary><b>Artifact usage by workflow</b></summary>

| Workflow Name | Artifacts Count | Total Size | Avg Size | Latest Run | Status |
|---------------|-----------------|------------|----------|------------|--------|
| workflow-1    | 45             | 2.3 GB     | 52 MB    | 2024-01-15 | Active |
| workflow-2    | 12             | 456 MB     | 38 MB    | 2024-01-10 | Active |

### Insights and Recommendations

- Identify leaders by count and storage, trends, relevant retention policies, and specific storage optimizations.

</details>

### Next Actions or Limitations

- [ ] Follow up on the highest-priority storage optimization.
```
