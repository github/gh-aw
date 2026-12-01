---
engine:
  id: copilot
  display-name: GitHub Copilot CLI
  options:
    model-selection:
      endpoints: ["/responses", "/chat/completions"]
      allow-endpoint-override: false
      supported-efforts: [none, minimal, low, medium, high, xhigh, max]
  description: Uses GitHub Copilot CLI with MCP server support
  runtime-id: copilot
  provider:
    name: github
---

<!-- # GitHub Copilot CLI

Shared engine configuration for GitHub Copilot CLI. -->
