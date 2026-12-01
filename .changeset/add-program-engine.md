---
"gh-aw": minor
---

Add the experimental `program` engine (`shared/program.md`) and top-level `program:` field. A program engine runs a deterministic TypeScript or JavaScript file in the agent sandbox instead of a model, with the agent's read-only token and no secrets; it stages safe outputs and work-queue intents through the `safeoutputs` and `work-queue` CLIs, and the unchanged `safe_outputs` job commits them.
