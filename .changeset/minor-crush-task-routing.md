---
"gh-aw": minor
---

Let workflows using the updated Crush sample set `model: router` for GitHub Copilot inference. Crush applies AWF's Chat Completions model and reasoning effort without selecting again, including when AWF falls back by coding tier. Fixed models and `copilot/auto` keep their existing behavior.

Explicit task routing on Aider and Crush rejects overrides of the default Copilot host or base path, including `--copilot-api-target` and `COPILOT_API_BASE_PATH`.
