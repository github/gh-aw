---
"gh-aw": major
---

Remove native Copilot language server support. Run `gh aw fix <workflow> --write` to migrate recognized built-in servers to read-only `tools.lsp.mcp`, then recompile. Structural diffs remain available. Custom servers and native-only capabilities such as rename and diagnostics do not migrate automatically.
