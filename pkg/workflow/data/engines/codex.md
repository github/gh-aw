---
engine:
  id: codex
  display-name: Codex
  options:
    model-selection:
      endpoints: ["/responses"]
      allow-endpoint-override: true
      supported-efforts: [none, minimal, low, medium, high, xhigh, max]
  description: Uses OpenAI Codex CLI with MCP server support
  runtime-id: codex
  provider:
    name: openai
---

<!-- # Codex

Shared engine configuration for OpenAI Codex CLI. -->
