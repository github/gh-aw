---
engine:
  id: pi
  display-name: Pi
  options:
    model-selection:
      endpoints: ["/v1/messages", "/responses", "/chat/completions"]
      allow-endpoint-override: true
      supported-efforts: [none, minimal, low, medium, high, xhigh, max]
      effort-min-versions:
        max: "1.3.0"
      effort-map:
        none: "off"
  description: Pi AI coding agent
  runtime-id: pi
  provider:
    name: github
---

<!-- # Pi

Shared engine configuration for Pi AI coding agent. -->
