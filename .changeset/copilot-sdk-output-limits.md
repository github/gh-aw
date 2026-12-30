---
"gh-aw": patch
---

Copilot SDK runs now use each model's real output limit from AWF instead of Copilot's 16,000-token default, so long replies are no longer cut off early. For example, `claude-haiku-5.5` can use up to 128,000 output tokens. With `engine.fallback-models`, the limit is capped at the lowest limit among the fallbacks.
