---
name: Daily Agentic Workflow Health
description: Check recent agentic workflow runs in the caller repository and record a read-only health summary.
intent: Help maintainers spot recurring agentic workflow failures without creating duplicate issues or changing workflows.
split: true
on:
  schedule: daily
permissions:
  actions: read
  contents: read
  copilot-requests: write
strict: true
timeout-minutes: 10
features:
  # The caller cannot resolve local setup actions; this is gh-aw-actions v1.4.15.
  action-tag: d07a5b1faab1b49fe2a841f847c519f03a53eb71
tools:
  github:
    mode: gh-proxy
    toolsets: [actions]
safe-outputs:
  create-issue: false
  report-issues: false
  report-incomplete:
    create-issue: false
  noop:
---

# Daily Agentic Workflow Health

Check only `${{ github.repository }}`, the repository that triggered this run.
Use `gh workflow list --all` and `gh run list` through the read-only GitHub
proxy. Inspect workflow inventory and run metadata, not run logs.
Identify agentic workflows by their `.lock.yml` paths. For the previous 24 hours,
sample up to 100 completed runs on the default branch and exclude this workflow.
Group failures and cancellations by workflow, distinguishing repeated failures
from isolated ones. Include links to representative runs and disclose any sample cap.

Record the findings in the `noop` message. If there were no completed runs, say
there was no activity rather than declaring the workflows healthy. If the
inventory or run data cannot be read, use `report_incomplete` and name the
missing evidence. Never change workflows, rerun jobs, or publish issues or comments.
