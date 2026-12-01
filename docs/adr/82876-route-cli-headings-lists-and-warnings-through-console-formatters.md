# ADR-82876: Route CLI Headings, List Items, and Warnings Through Console Formatters

**Date:** 2026-12-01
**Status:** Draft
**Deciders:** Not stated in PR evidence (PR author: gh-aw-bot)
**Pull Request:** [#82876](https://github.com/github/gh-aw/pull/82876)
**Related Issue:** [#82844](https://github.com/github/gh-aw/issues/82844)

## Context

Several `gh aw` stderr outputs in `pkg/cli` drew section headings, bullet lists, and warnings with the wrong or hand-built primitives:

- Section headings (for example "Model Routing", "MCP Server Health", "Issues by type:") used `console.FormatInfoMessage`. That formatter prefixes the text with an `i ` glyph, so headings read like informational messages.
- Bullets were hand-written as `"  • %s\n"` in several files instead of going through `console.FormatListItem`.
- Warning markers were hand-typed. `pkg/cli/deps_report.go` appended a raw `⚠️` to two inline lines and prefixed a third line with a raw `⚠️`.
- `pkg/cli/mcp_validation.go` passed `"  ✗ " + name` into `console.FormatWarningMessage`, which produced a double marker (`⚠ ✗ name`).

The console package already provides `FormatSectionHeader`, `FormatListItem`, and `FormatWarningMessage` (plus `*Stderr` aliases). The follow-up issue #82844 tracked these four inconsistencies as low-severity items.

Forces:

- Output is user-facing CLI text on stderr. Changes should fix the rendering without changing which lines are printed.
- Existing tests in `pkg/cli` assert on rendered strings, so the fix must keep the helpers' output stable and testable.
- The four issues share one root cause: formatter choice is made per call site and no test checks it.

## Decision

Use the existing console formatters for each class of output, and cover the rendered lines with unit tests:

1. **Headings.** Section headings use `console.FormatSectionHeader`, not `console.FormatInfoMessage`. This covers the five cross-run audit headings in `audit_cross_run_render.go` and the `Issues by type:` heading in `actionlint.go`.
2. **List items.** Hand-built bullets are replaced with `console.FormatListItem` (`actionlint.go`, `mcp_inspect_list.go`, `mcp_inspect_inspector.go`, `add_interactive_orchestrator.go`, `run_interactive.go`, and the new `mcp_validation.go` secret list). Each item is printed with `fmt.Fprintln`.
3. **Warnings.** Warning lines use `console.FormatWarningMessage`. Inline v0.x markers in `deps_report.go` use `console.FormatWarningMessage("")`, so the glyph comes from the console package and not from a literal emoji.
4. **Single marker.** In `validateServerSecrets`, the summary line keeps the warning prefix and each missing secret is printed as a list item, so each warning has exactly one glyph.
5. **Tests.** `stderr_console_formatting_test.go` asserts the exact rendered lines for headings, the actionlint list, the workflow input list, the dependency warnings, and the missing-secret list. It also checks that the `i ` info glyph is absent from headings and that the warning glyph count is correct.

## Alternatives Considered

1. **Keep the hand-built strings and add only tests.** This is the smallest change, but tests would lock in the wrong formatter, and the `•` and `⚠️` literals would stay scattered across call sites. Rejected because the issue asks for consistent formatting, not just coverage.
2. **Add new console helpers for the inline warning glyph and bullet indent.** This would give one function per visual element. Rejected because `FormatListItem`, `FormatSectionHeader`, and `FormatWarningMessage` already cover these cases, and the PR only needs call-site changes.
3. **Add a lint rule that forbids literal `•`, `⚠️`, and `FormatInfoMessage` for headings.** This would stop regressions in CI. Rejected for this PR because it needs a new check and an exception list; the unit tests cover the current call sites.

## Consequences

**Positive**

- Headings no longer carry the `i ` info glyph, so section titles read as headings in the CLI output.
- Bullet indentation and glyphs come from one place. A future change to list styling applies everywhere.
- The missing-secret warning shows one warning marker, not two.
- The new tests pin the rendered lines, so a regression in these call sites fails unit tests.

**Negative**

- Inline v0.x markers are built with `FormatWarningMessage("")`, which leaves a trailing space after the glyph and uses the console glyph (`⚠ `) in place of the previous emoji (`⚠️`). The visible output changes slightly.
- The list indent now comes from the console formatter. The issue asks for a check that the indent matches the old output. The tests verify the formatter output, not a visual comparison against the old bullets.
- Tests now depend on the exact formatter output. Any future change to the console styling will need test updates.

---

*Draft generated from PR #82876 evidence. Complete the Context, Decision, and Alternatives sections before merging.*
