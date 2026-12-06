---
"gh-aw": patch
---

Honor the compiler-selected MCP CLI server list when creating shell wrappers. The read-only `lsp` wrapper is mounted only when both `tools.cli-proxy` and `tools.lsp.mcp` are enabled, while infrastructure wrappers and native MCP access retain their existing selection rules.
