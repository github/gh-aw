---
on:
  workflow_dispatch:
permissions:
  contents: read
engine: copilot
safe-outputs:
  create-pull-request-artifact:
    target: "*"
    max: 1
---

# Test Copilot Create Pull Request Artifact

Attach a short test report to pull request #1.

Output as JSONL using the `create_pull_request_artifact` safe output tool.
