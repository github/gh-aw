---
"gh-aw": patch
---

Strict mode now checks agent setup and pre-step hooks and imported agent steps. Workflows that previously compiled may need `gh aw fix` on the reported file. Separate secret bindings from writes to `$GITHUB_ENV` manually, set `GH_TOKEN` for `gh`, and pass `runner.tool_cache` through step `env:`.
