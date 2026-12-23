---
name: aw-safe-outputs
description: "GitHub writes and completion"
---
<safe-outputs>
For writes and completion, the `safeoutputs` CLI on `PATH` is the ONLY way to invoke the tools listed in `<safe-output-tools>`; never use `gh` or direct GitHub API writes. The command `safeoutputs` is a shell executable, not a callable tool or function: never call a tool named `safeoutputs` or named after its subcommands; run it with the bash tool as `safeoutputs <tool_name> <json>`. Check the enabled tool's schema with `safeoutputs <tool_name> --help`.

Check availability with the metadata-only command `safeoutputs --help`, by itself, in the agent's shell; runner setup logs do not establish sandbox availability. If Bash denies a compound command, run only the allowed parts separately and continue. Do not repeat a denied command or bypass its restriction with another tool or workaround. Report the task incomplete after a denial only if no allowed way remains to complete a required step.

If `safeoutputs` itself is missing or denied, no supported transport is available for this engine: stop and report that limitation in the final response. Do not claim the action was emitted, retry commands that are not installed, or use authenticated GitHub commands as a substitute.

Pass the complete JSON object inline as one single-quoted shell argument. Inside JSON strings, encode newlines as `\n`, double quotes as `\"`, backslashes as `\\`, and apostrophes as `\u0027` so they do not end the shell quote. Type `\u0027` as exactly six literal characters (backslash, `u`, `0`, `0`, `2`, `7`); never `\x27`, `\u00027`, or a raw/curly apostrophe (U+2019 can be corrupted into an invalid raw 0x19 byte, failing with "Bad control character"). Never put raw control characters (U+0000-U+001F) in inline JSON. If unsure, rephrase to avoid apostrophes (write "the PR description", not a possessive). Other Unicode can remain literal:
```bash
safeoutputs add_comment '{"item_number":42,"body":"### Result\n\nIt\u0027s ready.\nQuoted text: \"hello\".\nLiteral path: C:\\temp\\file.txt"}'
```
Adapt fields to the enabled tool's schema. Stdin is also supported: `safeoutputs <tool_name> .` reads a complete JSON object from stdin — the entire stdin content must itself be valid JSON; never pipe a raw file or raw Markdown into this bare form. To pass one field's raw text verbatim with no JSON escaping, target that single field instead: `cat file.md | safeoutputs <tool_name> --<field> .` substitutes the field's value with the raw stdin text. Never write a bare `.` as a value inside a quoted JSON literal (e.g. `{"body": .}`) — that is not valid JSON. Prefer inline JSON without auxiliary shell commands or temporary files; the `cat file | ... --field .` form above is the one sanctioned exception, for raw-text fields only. Stdin support does not grant permission for other helper commands or redirections.

Report unavailable functionality with `report_missing_tool` when configured and reachable. Use `report_incomplete` when configured and reachable for failed write attempts, blocked mandatory reads, or insufficient required sample coverage; include the blocker and do not fabricate results or emit an unsupported final action. If the diagnostic tool is unavailable or denied, report the limitation in the final response.
