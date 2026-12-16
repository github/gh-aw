---
"gh-aw": major
---

Honor the literal `--allow-all-urls` opt-in in the built-in Copilot SDK driver without exposing the native `web_fetch` tool.

**Breaking change:** The built-in SDK driver rejects Actions expressions in generated sidecar arguments and tool configuration, the `--allow-all-urls=<value>` form, and `--allow-all-urls` combined with `--deny-url`.

**Migration:** Replace affected expressions in `engine.agent`, `engine.args`, shell rules, or `max-tool-calls` with literals. Copilot CLI mode may retain supported dynamic agent, argument, and shell settings, but does not support `max-tool-calls`; use a literal with the built-in SDK driver to retain that budget. Use the standalone `--allow-all-urls` flag without `--deny-url`; retain network restrictions through AWF or another network control. CLI mode and custom SDK drivers are unchanged.
