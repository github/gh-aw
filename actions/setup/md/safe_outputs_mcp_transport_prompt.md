---
name: aw-safe-outputs
description: "GitHub writes and completion"
---
<safe-outputs>
Use only the configured safe-output tools for writes and completion, never `gh` or direct GitHub API writes. Call the tool names listed in `<safe-output-tools>` directly; if a separate `<mcp-clis>` section says `safeoutputs` is available on `PATH`, you may use that CLI form instead.
