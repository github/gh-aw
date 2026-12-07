---
"gh-aw": minor
---

Add the opt-in LSP MCP `refactor` tool for native rename, move, and extract operations, with guarded multi-file WorkspaceEdit validation and rollback. Set `tools.lsp.refactor: true` alongside `tools.lsp.mcp: true` to allow refactoring; without the opt-in, LSP MCP retains a read-only primary worktree mount.
