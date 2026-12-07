---
"gh-aw": minor
---

Added custom LSP MCP servers. With `tools.lsp.agent: false` and `tools.lsp.mcp: true`, each `tools.lsp.servers` entry (`command`, `args`, `fileExtensions`) now runs as an additional read-only backend in the isolated LSP MCP container. Install the server in workflow `steps:` under `${RUNNER_TEMP}/gh-aw/lsp-mcp/custom/<name>`.
