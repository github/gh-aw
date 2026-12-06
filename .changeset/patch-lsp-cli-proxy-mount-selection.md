---
"gh-aw": patch
---

Mount the read-only `lsp` MCP CLI wrapper only when the compiler selects it, i.e. when both `tools.cli-proxy` and `tools.lsp.mcp` are enabled. Other CLI wrappers and native MCP access keep their existing selection rules.
