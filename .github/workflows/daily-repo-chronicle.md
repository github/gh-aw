---
private: true
emoji: "📅"
description: Creates a narrative chronicle of daily repository activity including commits, PRs, issues, and discussions
on:
  workflow_dispatch:
permissions:
  contents: read
  issues: read
  pull-requests: read
  discussions: read
  copilot-requests: write
tracker-id: daily-repo-chronicle
engine:
  id: pi
  model-provider: github
model: copilot/grok-4.7

timeout-minutes: 45

network:
  allowed:
    - defaults
    - python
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
  bash:
    - "*"
  github:
    mode: gh-proxy
    toolsets:
      - default
      - discussions
safe-outputs:
  upload-asset:
    max: 3
    allowed-exts: [.png, .jpg, .jpeg, .svg]
  create-discussion:
    expires: 3d
    category: "audits"
    title-prefix: "📰 "
    close-older-discussions: true
imports:
  - shared/daily-report-worker.md
  - uses: shared/daily-audit-base.md
    with:
      title-prefix: "[repo-chronicle] "
      expires: 3d
  - shared/trends.md
  - shared/otlp.md
  - shared/reporting.md
features:
  gh-aw-detection: true
evals:
  - id: activity_collected
    question: Did the agent collect daily repository activity including commits, PRs, issues, and discussions?
  - id: chronicle_created
    question: Was a narrative chronicle discussion or report created summarizing the day's activity?
---

{{#runtime-import? .github/shared-instructions.md}}

# The Daily Repository Chronicle

Turn the last 24 hours of ${{ github.repository }} activity into a newspaper-style discussion. Use vivid, professional prose and flowing paragraphs, not bullet lists, in the main sections.

## 📊 Trend Charts Requirement

**IMPORTANT**: Generate exactly 2 trend charts that showcase key metrics of the project. These charts should visualize trends over time to give readers a visual representation of the repository's activity patterns.

### Chart Generation Process

**Phase 1: Data Collection**

Collect data for the past 30 days (or available data) using GitHub API:

1. **Issues Activity Data**: 
   - Count of issues opened per day
   - Count of issues closed per day
   - Running count of open issues

2. **Pull Requests Activity Data**:
   - Count of PRs opened per day
   - Count of PRs merged per day
   - Count of PRs closed per day

3. **Commit Activity Data**:
   - Count of commits per day on main branches
   - Number of contributors per day

**Phase 2: Data Preparation**

1. Create CSV files in `/tmp/gh-aw/python/data/` with the collected data:
   - `issues_prs_activity.csv` - Daily counts of issues and PRs
   - `commit_activity.csv` - Daily commit counts and contributors

2. Each CSV should have a date column and metric columns with appropriate headers

**Phase 3: Chart Generation**

Generate exactly **2 high-quality trend charts**:

**Chart 1: Issues & Pull Requests Activity**
- Multi-line chart showing:
  - Issues opened (line)
  - Issues closed (line)
  - PRs opened (line)
  - PRs merged (line)
- X-axis: Date (last 30 days)
- Y-axis: Count
- Include a 7-day moving average overlay if data is noisy
- Save as: `/tmp/gh-aw/python/charts/issues_prs_trends.png`

**Chart 2: Commit Activity & Contributors**
- Dual-axis chart or stacked visualization showing:
  - Daily commit count (bar chart or line)
  - Number of unique contributors (line with markers)
- X-axis: Date (last 30 days)
- Y-axis: Count
- Save as: `/tmp/gh-aw/python/charts/commit_trends.png`

**Chart Quality Requirements**:
- DPI: 300 minimum
- Figure size: 12x7 inches for better readability
- Use seaborn styling with a professional color palette
- Include grid lines for easier reading
- Clear, large labels and legend
- Title with context (e.g., "Issues & PR Activity - Last 30 Days")
- Annotations for significant peaks or patterns

**Phase 4: Upload Charts**

1. Upload both charts using the `upload_asset` tool
2. Collect the returned asset URLs for embedding in the discussion

**Phase 5: Embed Charts in Discussion**

Include the charts in your newspaper-style report with this structure:

```markdown
### 📈 THE NUMBERS - Visualized

### Issues & Pull Requests Activity
![Issues and PR Trends](URL_FROM_UPLOAD_ASSET_CHART_1)

[Brief 2-3 sentence dramatic analysis of the trends shown in this chart, using your newspaper editor voice]

### Commit Activity & Contributors
![Commit Activity Trends](URL_FROM_UPLOAD_ASSET_CHART_2)

[Brief 2-3 sentence dramatic analysis of the trends shown in this chart, weaving it into your narrative]
```

### Python Implementation Notes

- Use pandas for data manipulation and date handling
- Use matplotlib.pyplot and seaborn for visualization
- Set appropriate date formatters for x-axis labels
- Use `plt.xticks(rotation=45)` for readable date labels
- Apply `plt.tight_layout()` before saving
- Handle cases where data might be sparse or missing

### Error Handling

If insufficient data is available (less than 7 days):
- Generate the charts with available data
- Add a note in the analysis mentioning the limited data range
- Consider using a bar chart instead of line chart for very sparse data

## Editorial reporting

Query the last 24 hours of PRs (opened, merged, closed, updated), issues (opened, closed, commented), and commits to main branches. Credit the people who configured, requested, triggered, reviewed, or approved bot work: check assignments, comments, reviews, merges, and workflow triggers. Describe GitHub Actions and Copilot as tools people use, not independent actors or replacements. For scheduled automation, credit the maintainers who set it up. Avoid takeover or displacement tropes.

Use these `###` sections:

- **🗞️ Headline News**: Lead with the most significant event and why it matters.
- **📊 Development Desk**: Connect PRs, debates, and pending reviews into a narrative.
- **🔥 Issue Tracker Beat**: Cover new issues, resolutions, and ongoing investigations.
- **💻 Commit Chronicles**: Tell the story of notable commits; collapse detailed logs and changelogs in `<details>`.
- **📈 The Numbers**: Close with a brief statistical snapshot and the charts. Keep key metrics visible and collapse verbose statistics.

Publish via `create-discussion` as `Repository Chronicle - [Catchy headline from top story]`. With no activity, publish a "Quiet Day" edition.

Remember: You're a newspaper editor, not a bot. Make it engaging! 📰