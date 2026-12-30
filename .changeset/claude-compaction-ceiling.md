---
"gh-aw": patch
---

Long Claude sessions now compact before a model's long-context price increase. For example, `claude-haiku-5.5` costs five times more above 100,000 tokens. Its sessions now compact at about 80,000 tokens instead of growing toward a million. Set `CLAUDE_CODE_AUTO_COMPACT_WINDOW` in `engine.env` to choose a different window.
