---
on:
  workflow_dispatch:
permissions:
  contents: read
engine: copilot
safe-outputs:
  create-issue-artifact:
    target: "*"
    max: 1
---

# Test Copilot Create Issue Artifact

Attach a short test report to issue #1.

Output as JSONL using the `create_issue_artifact` safe output tool.
