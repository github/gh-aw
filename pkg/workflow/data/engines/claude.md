---
engine:
  id: claude
  display-name: Claude Code
  options:
    model-selection:
      endpoints: ["/v1/messages"]
      allow-endpoint-override: true
      candidate-models: ["claude-*"]
      supported-efforts: [low, medium, high, xhigh, max]
  description: Uses Claude Code with full MCP tool support and allow-listing
  runtime-id: claude
  provider:
    name: anthropic
---

<!-- # Claude Code

Shared engine configuration for Claude Code. -->
