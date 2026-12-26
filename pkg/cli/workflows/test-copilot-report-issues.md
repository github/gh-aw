---
on:
  workflow_dispatch:
permissions:
  contents: read
engine: copilot
safe-outputs:
  report-issues: false
  noop:
---

# Test Copilot Report Issues

Confirm issue reporting is disabled, then emit one JSONL result using the `noop` safe-output tool.
