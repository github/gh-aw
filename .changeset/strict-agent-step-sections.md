---
"gh-aw": patch
---

Strict mode now checks agent setup and pre-step hooks and imported agent steps. Workflows that previously compiled may need changes. Use `gh aw fix --write` to update Markdown workflows and edit imported YAML by hand. Separate secret bindings from writes to `$GITHUB_ENV` manually, set `GH_TOKEN` for `gh`, and pass `runner.tool_cache` through step `env:`.
