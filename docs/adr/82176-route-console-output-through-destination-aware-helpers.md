# ADR-82176: Route Console Output Through Destination-Aware Helpers

**Date**: 2026-11-29
**Status**: Draft
**Deciders**: PR #82176 author and gh-aw maintainers (to confirm)

---

### Context

Follow-up audit #82149 (historical context: #81878) found that console output in `pkg/console`, `pkg/cli`, and `pkg/workflow` drifted from the formatter contracts:

- `RenderErrorBox` and `RenderInfoSection` emitted lipgloss color in their TTY branch without `colorwriter.Degrade`, so `NO_COLOR` and `TERM=dumb` were ignored for error boxes. Callers print the result with `fmt.Fprintln(os.Stderr, ...)`.
- `displayDetailedToolInfo` in `pkg/cli/mcp_inspect_mcp.go` printed Markdown markers (`**Name:**`) and fenced JSON to stderr, with no Markdown renderer on that path.
- Hand-typed severity prefixes (`Warning:`, `Error`, `Note:`) bypassed formatters. A checkmark literal passed to `FormatInfoMessage` rendered as `i ✓`. Headings used info styling.
- `pkg/cli/secret_set_command.go` detected an interactive stdin with `os.Stdin.Stat()` and `os.ModeCharDevice`, which treats `/dev/null` as a terminal.
- About 52 call sites used `fmt.Fprintf(os.Stderr, "%s\n", console.X(...))`, and horizontal rules and bullets were hand-rolled in several places.

Prior decisions constrain the fix. ADR-67423 requires destination-aware formatters and a stderr analyzer. ADR-42945 routes lipgloss output through the color-profile writer. Neither covers the raw TTY branches in the box and section renderers, nor the missing shared helpers for rules, headings, and stdout error formatting.

Forces: the fix must honor `NO_COLOR` and `TERM` consistently, keep the `*Stdout` / `*Stderr` split from ADR-67423, and avoid a per-call-site patch series that would reintroduce the same drift.

### Decision

Make `pkg/console` the single source of styled console text, and make `pkg/tty` the single source of terminal detection:

1. **Degrade color in boxes and sections.** `RenderErrorBox` and `RenderInfoSection` delegate to `renderErrorBoxWithTTY` and `renderInfoSectionWithTTY`, which take an injectable TTY check and environment. TTY output passes through `colorwriter.Degrade`, matching `RenderComposedSections`.
2. **Add shared helpers.** Add `RenderRule` and `FormatErrorMessageStdout`, with WASM stubs. Use `FormatSectionHeader` for headings and `FormatListItem` for bullets.
3. **Use `pkg/tty` for stdin detection.** `resolveSecretValueForSet` calls `tty.IsStdinTerminal()`.
4. **Sweep call sites.** Replace `fmt.Fprintf(os.Stderr, "%s\n", console.X(...))` with `fmt.Fprintln(os.Stderr, console.X(...))`. Remove hand-typed severity labels and checkmark literals from formatter arguments, and render MCP tool details as plain label/value text without Markdown or fences.
5. **Lock behavior with tests.** Add `TestBoxAndInfoSectionColorProfiles`, `TestDisplayDetailedToolInfoPlainConsoleOutput`, and `TestResolveSecretValueFromDevNull`.

### Alternatives Considered

#### Alternative 1: Patch only the reported sites

Fix the three error-box callers, the two Markdown-style lines, and the `/dev/null` check. This is the smallest diff, but the audit found about 52 `%s\n` wrappers and at least seven mislabeled formatter calls. Per-site fixes would leave the drift that ADR-67423 was meant to prevent.

#### Alternative 2: Enforce with a linter only

Extend `consolestderr` or add a new analyzer to flag hand-typed prefixes and raw TTY checks, without changing current output. This would catch regressions, but it does not fix the existing `NO_COLOR` / `TERM` bug in error boxes. The current linter checks only stdout-versus-stderr formatter choice. A linter can follow the fix as a guard.

#### Alternative 3: Render MCP details as Markdown

Add a Markdown rendering step to the MCP inspect path so `**Name:**` and fenced JSON display correctly. This adds a rendering dependency to a path that only needs label/value text. A plain key-value console helper is simpler.

### Consequences

#### Positive

- `NO_COLOR` and `TERM=dumb` are honored by error boxes and info sections, matching composed sections.
- A `/dev/null` stdin no longer triggers the interactive secret prompt.
- Severity labels, rules, headings, and bullets come from one set of helpers, which reduces future drift.
- Regression tests cover all three reported behaviors.

#### Negative

- The mechanical sweep touches about 40 files. This raises review load and merge-conflict risk for concurrent CLI work.
- Users who copied or parsed the previous Markdown-style MCP inspect output will see different text.
- New public helpers (`RenderRule`, `FormatErrorMessageStdout`) add API surface that must stay in sync with the WASM stub file.

#### Neutral

- The `*Stdout` / `*Stderr` split from ADR-67423 is unchanged.
- Unknown: the diff summary does not establish whether `consolestderr` now flags stdout misuse of `FormatErrorMessage`. Verify this before merge, and update `pkg/console/README.md` if companions are documented as missing.
