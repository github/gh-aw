---
"gh-aw": patch
---

Deprecated native Copilot agent LSP (`tools.lsp.agent`, `tools.lsp.servers`, and the legacy top-level `lsp` map). The compiler now warns when a workflow enables it. Run `gh aw fix --write` to apply the new `lsp-agent-to-mcp` codemod, which switches to the read-only LSP MCP server (`tools.lsp.mcp: true`, `tools.lsp.agent: false`) and converts built-in server entries to `tools.lsp.languages`.
