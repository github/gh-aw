---
"gh-aw": minor
---

Add the source-mutating LSP MCP `refactor` tool for native rename, move, and extract operations, with guarded multi-file WorkspaceEdit validation and rollback. LSP MCP now mounts the primary worktree read-write unless an agent filesystem policy disables mutations; other container isolation remains unchanged.
