---
name: Cloudbrowser lifecycle preflight
description: Read the lifecycle status of one approved browser before investigating a smoke test failure.
on: workflow_dispatch
engine: copilot
strict: true
permissions:
  contents: read
  copilot-requests: write
network:
  allowed: [defaults, cloudbrowser.tv]
imports:
  - uses: ".github/workflows/connectors/cloudbrowser.md"
    with:
      browsers: [br_00000000000000000000000000000001]
tools:
  github: false
  bash: false
  cli-proxy: false
  edit: false
  cloudbrowser: [get-browser-status]
safe-outputs:
  staged: true
  create-issue: false
  noop:
    max: 1
---

Call `get_browser_status` once for `br_00000000000000000000000000000001`.
Summarize the lifecycle status using `noop`. If the read fails, report status as
unknown. Running does not establish that Chrome or the app passed a test.
Do not request a browser action, GitHub change or another provider read.
