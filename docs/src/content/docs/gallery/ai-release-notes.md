---
title: AI-generated release notes and reports
description: Use gh-aw to generate release notes and release reports automatically from GitHub events with validated safe outputs.
---

AI-generated release notes with GitHub Agentic Workflows means running an agent when a release is published. The agent summarizes the merged work in that release and creates a draft report for human review. The example below uses only the `release` trigger; add a `schedule` trigger to produce periodic reports. gh-aw handles the GitHub-side output through safe outputs instead of direct write access from the agent.

Install the starter with `gh aw add-wizard githubnext/agentics/release-notes`.

```aw wrap title=".github/workflows/release-notes.md"
---
on:
  release:
    types: [published]

permissions:
  contents: read
  pull-requests: read
  issues: read

safe-outputs:
  create-issue:
    title-prefix: "[release-notes] "
    labels: [release-notes]
    close-older-issues: true
---

# Release Notes Generator

Generate release notes for the published release.

Summarize the most important merged pull requests, user-visible fixes, documentation updates, and any upgrade or rollback notes. Create one issue containing the draft release notes and a short follow-up checklist for human review before publication elsewhere.
```

`close-older-issues: true` closes previous issues created by this workflow when a new draft is created, so only the newest draft stays open. Remove the line to keep every draft.

For periodic reports, add a schedule alongside the release trigger:

```aw wrap
on:
  release:
    types: [published]
  schedule: weekly on monday
```

Update the prompt to specify the reporting period for scheduled runs, which do not have a published release event.

## Learn More

- [Run Claude Code in GitHub Actions with gh-aw](/gh-aw/engines/claude/)
- [Run GitHub Copilot agents in GitHub Actions with gh-aw](/gh-aw/engines/copilot/)
- [Engine reference](/gh-aw/reference/engines/)
- [Quick start](/gh-aw/setup/quick-start/)
