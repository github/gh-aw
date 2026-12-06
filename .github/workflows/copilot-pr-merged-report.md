---
private: true
emoji: "📊"
name: Daily Copilot PR Merged Report
description: Generates a daily report analyzing Copilot pull requests merged in the last 24 hours, tracking code generation, tests, and token usage
on:
  schedule:
    # ~3 PM UTC, Monday-Friday (scattered to avoid thundering herd)
    - cron: "daily around 15:00 on weekdays"
  workflow_dispatch:

max-daily-ai-credits: 10000
permissions:
  contents: read
  issues: read
  pull-requests: read
  actions: read

  copilot-requests: write
engine:
  id: copilot
  copilot-sdk: true
max-tool-denials: 3
strict: false

tools:
  cli-proxy: true
  github: false

network:
  allowed:
    - defaults
    - github
    - api.github.com

imports:
  - shared/reporting.md
  - uses: shared/daily-audit-base.md
    with:
      title-prefix: "[copilot-pr-merged-report] "
      expires: 1d
  - shared/gh.md
  - shared/copilot-pr-analysis-base.md

  - shared/otlp.md
timeout-minutes: 10
features:
  gh-aw-detection: true
evals:
  - id: merged_prs_analyzed
    question: Did the agent analyze Copilot pull requests merged in the last 24 hours?
  - id: report_created
    question: Was a daily report created tracking code generation, tests, and token usage trends?
---

# Daily Copilot PR Merged Report

Report on Copilot coding agent PRs merged in ${{ github.repository }} in the last 24 hours. Report date: $(date +%Y-%m-%d). Use the `gh` mcp-script tool for all GitHub CLI operations.

### Phase 1: Find Merged Copilot PRs

Filter the pre-fetched dataset by `mergedAt`; do not make an extra `pr list` call. If a search is needed, restrict it to `is:merged`.
```bash
jq '[.[] | select(.mergedAt != null and (.mergedAt | fromdateiso8601) >= (now - 86400))]' /tmp/gh-aw/agent/pr-data/copilot-prs.json
```

Save PR numbers, merged count, summed additions and deletions, and changed files for analysis.

### Phase 2: Analyze Each Merged PR

For each merged PR found in Phase 1:

- **Important**: Build the filtered merged PR list first, then iterate only that filtered list.
- **Do not** call `pr view` for every PR in `/tmp/gh-aw/agent/pr-data/copilot-prs.json`.

**Step 2.1: Get PR Files**

Use the `mcpscripts-gh` tool to get detailed file information:
```
mcpscripts-gh with args: "pr view <PR_NUMBER> --repo ${{ github.repository }} --json files"
```

**Step 2.2: Count Test Files**

From the files list, count how many are test files:
- Go test files: `*_test.go`
- JavaScript test files: `*.test.js`, `*.test.cjs`
- .NET test files: `*Tests.cs`, `*Test.cs`
- Count both added and modified test files

**Step 2.3: Get Workflow Run Information**

For token usage information, we need to find the workflow run associated with the PR:

1. Get commits from the PR:
   ```
   mcpscripts-gh with args: "pr view <PR_NUMBER> --repo ${{ github.repository }} --json commits"
   ```

2. For the latest commit, find associated workflow runs:
   ```
   mcpscripts-gh with args: "api repos/${{ github.repository }}/commits/<COMMIT_SHA>/check-runs"
   ```

3. From the check runs, identify GitHub Actions workflow runs

4. Get workflow run usage data:
   ```
   mcpscripts-gh with args: "api repos/${{ github.repository }}/actions/runs/<RUN_ID>/timing"
   ```

   This returns timing information including billable time.

**Note on Token Usage**: 
- GitHub Actions API provides "billable_ms" (billable milliseconds) for workflow runs
- Token consumption is not directly exposed via API
- We can estimate based on run duration, but exact token counts are not available
- For this report, we'll track workflow run times as a proxy for resource consumption

### Phase 3: Generate Report

Create a concise report with the following structure:

Use `###` or lower for all headers in your report. Never use `#` (h1) or `##` (h2) — these are reserved for the discussion title rendered by GitHub.

Wrap long sections (>5 items, detailed lists, raw data) in `<details><summary><b>Section Name</b></summary>` blocks to keep the report scannable.

```markdown
### 🤖 Daily Copilot PR Merged Report - [DATE]

#### Summary

**Analysis Period**: Last 24 hours (merged PRs only)  
**Total Merged PRs**: [count]  
**Total Lines Added**: [count]  
**Total Lines Deleted**: [count]  
**Net Code Change**: [+/- count] lines

#### 💡 Insights

[Provide 1-2 brief observations about the merged PRs, such as:]
- Trends in code generation volume
- Notable test coverage patterns
- Any PRs with exceptional metrics (very large, many test files, etc.)

<details>
<summary><b>Merged Pull Requests</b></summary>

| PR # | Title | Lines Added | Lines Deleted | Test Files | Merged At |
|------|-------|-------------|---------------|------------|-----------|
| [#123](url) | [title] | [count] | [count] | [count] | [time] |

</details>

<details>
<summary><b>Code Generation Metrics</b></summary>

- **Production Code**: [lines added - test lines added] lines
- **Test Code**: [test lines added] lines
- **Code-to-Test Ratio**: [ratio]

#### Test Coverage

- **Total Test Files Modified/Added**: [count]
- **Test File Types**:
  - Go tests (`*_test.go`): [count]
  - JavaScript tests (`*.test.js`): [count]
  - .NET tests (`*Tests.cs`, `*Test.cs`): [count]

#### Workflow Execution

- **Total Workflow Runs**: [count]
- **Total Billable Time**: [milliseconds] ms ([minutes] min)
- **Average Run Time**: [milliseconds] ms per PR

**Note**: Token consumption data is not directly available via GitHub API. Workflow execution time is used as a proxy for resource usage.

</details>

---

_Generated by Copilot PR Merged Report (Run: [${{ github.run_id }}](https://github.com/${{ github.repository }}/actions/runs/${{ github.run_id }}))_
```

### Phase 4: Create Discussion

Use the safe-outputs `create-discussion` functionality to publish the report:
- The report will be created in the "audits" category
- Title will be prefixed with "[copilot-pr-merged-report] "
- Previous reports will be automatically closed (max: 1, close-older-discussions: true)

Double-check date boundaries and calculations. Keep the daily format consistent, concise, and actionable. Finish within the 10-minute timeout.

### Edge Cases

**No Merged PRs**:
If no Copilot PRs were merged in the last 24 hours:
```markdown
### 🤖 Daily Copilot PR Merged Report - [DATE]

No Copilot coding agent pull requests were merged in the last 24 hours.

---
_Generated by Copilot PR Merged Report (Run: [${{ github.run_id }}](...))_
```

**API Rate Limits**:
If you encounter rate limiting:
- Continue with available data
- Note in the report which data is incomplete
- Suggest running the report again later

**Missing Workflow Data**:
If workflow run data is unavailable:
- Report the metrics you have
- Note that workflow execution data is unavailable
- Provide a report without the workflow execution section
