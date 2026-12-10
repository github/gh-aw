---
name: aw-github-tools
description: "GitHub reads"
---
<gh-cli>
Use the pre-authenticated `gh` CLI for GitHub reads only. No GitHub MCP server is available. Use the configured safe-output transport for GitHub writes and completion.

Run one `gh` command at a time. Use supported flags such as `--limit` and `--json` instead of piping to shell helpers. If Bash rejects a compound command, try the standalone `gh` read only if allowed. If that read is denied, do not bypass the restriction or switch transports; report the blocker with `report_incomplete` when a required read is blocked and that tool is available.
</gh-cli>
