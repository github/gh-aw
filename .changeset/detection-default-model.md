---
"gh-aw": minor
---

Threat detection on GitHub Copilot inference now uses the lightweight `detection` default instead of copying the workflow's pinned main model.

For example, a workflow with `model: copilot/gpt-6-astra` no longer runs its detector on GPT-6 Astra. The main model is still used with native Anthropic or OpenAI inference, custom endpoints, connector inference and `engine.model-catalog: false`. This takes effect when a workflow is recompiled. To keep the old behavior, set `safe-outputs.threat-detection.model` to the main model.
