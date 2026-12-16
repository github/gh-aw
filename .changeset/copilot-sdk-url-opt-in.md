---
"gh-aw": major
---

Honor the literal `--allow-all-urls` opt-in in the built-in Copilot SDK driver without exposing the native `web_fetch` tool.

**Breaking change:** The built-in SDK driver rejects Actions expressions in generated sidecar arguments and tool configuration, the `--allow-all-urls=<value>` form, and `--allow-all-urls` combined with `--deny-url`.

**Migration:** Replace affected expressions in `engine.agent`, `engine.args`, shell rules, or `max-tool-calls` with literals, or use Copilot CLI mode. Use the standalone `--allow-all-urls` flag without `--deny-url`; retain network restrictions through AWF or another network control. CLI mode and custom SDK drivers are unchanged.
