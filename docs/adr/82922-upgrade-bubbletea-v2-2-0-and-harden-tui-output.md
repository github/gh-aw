# ADR-82922: Upgrade Bubble Tea to v2.2.0 and Harden TUI Output

**Date:** 2026-12-01
**Status:** Draft
**Deciders:** pelikhan (PR author)
**Pull Request:** [#82922](https://github.com/github/gh-aw/pull/82922)
**Related Issue:** [#82832](https://github.com/github/gh-aw/issues/82832)

## Context

gh-aw pins `charm.land/bubbletea/v2` at v2.1.1 and `github.com/charmbracelet/x/ansi` at v0.11.10. The PR body states that v2.1.1 predates the upstream renderer fix for malformed ANSI sequences and later fixes to `Program.Run` error handling and re-entry.

Three gh-aw code paths render or print untrusted or runtime text through Bubble Tea or manual ANSI writes:

- **Inline spinner** (`pkg/console/spinner.go`). It runs with `WithoutRenderer()` and writes frames by hand. `Stop` and `StopWithMessage` called `program.Quit()`. Write errors and `Run` errors were discarded. Restart after stop was not supported, which the removed comment in `pkg/cli/add_interactive_workflow.go` ("spinner can't be restarted after stop") records.
- **Org rollout TUI** (`pkg/cli/org_rollout_tui.go`). It used `os.Stdin` and `os.Stderr` directly. The `--interactive` precondition checked for a stderr terminal. The Cobra command's input and output streams were not used, so the TUI could not be driven or tested through them.
- **Work queue details** (`pkg/cli/work_command_inspection.go`). Most free-text fields were rendered through `workQueueText`, which escapes control bytes. The `State` and `Reason` fields of work, claim, and dispatch were interpolated without that escape. Escape sequences in those fields could reach the terminal.

Forces:

- Upstream renderer and `Run` fixes are needed for the ANSI handling in use, so the dependency must move forward.
- The spinner must stop cleanly even when `Stop` races with program startup.
- Interactive and unattended rollout modes must stay distinguishable, and the TUI must be testable through Cobra streams.
- Terminal output from work queue state must not carry raw control sequences.

## Decision

Upgrade the TUI stack to Bubble Tea v2.2.0 (with `x/ansi` v0.12.0), and make three coupled changes in the same PR:

1. **Spinner lifecycle.** Stop by sending `tea.QuitMsg{}` through `program.Send` instead of calling `program.Quit()`. Route manual writes through `writeSpinnerOutput`, which logs write errors. Log `Run` errors instead of discarding them. Serialize lifecycle calls and create a fresh program for each start so a stopped `SpinnerWrapper` can restart without reusing a canceled context. Add bounded tests for immediate stops after restart and concurrent start/stop calls.
2. **Org rollout stream wiring.** Store `cmd.InOrStdin()` and `cmd.OutOrStdout()` in `orgRolloutOptions`. `runOrgRolloutTUI` uses those streams and falls back to `os.Stdin` and `os.Stdout` when they are nil. The `--interactive` precondition checks the resolved command input and output streams, including inherited stderr output.
3. **Escaping work queue state.** Wrap `work.State`, `work.Reason`, `claim.State`, and `dispatch.State` in `workQueueText` wherever they are rendered. Add a test asserting that escape bytes do not appear in the details pane.

The dependency bump and these changes ship together so the TUI code compiles and tests run against a single Bubble Tea version.

## Alternatives Considered

1. **Stay on Bubble Tea v2.1.1 and escape output at call sites.** This would avoid the dependency change. It was rejected because the upstream renderer fix for malformed ANSI sequences and the `Run` error and re-entry fixes are not available in v2.1.1, and the PR body names them as the reason for the upgrade.
2. **Upgrade only, leaving spinner `Quit()`, `os.Stderr` output, and unescaped state fields unchanged.** This would be the smallest diff. It was rejected because the spinner race and restart behaviour need explicit handling, the org rollout TUI cannot be driven through Cobra streams, and the unescaped fields remain a terminal-output gap.
3. **Keep the org rollout TUI on `os.Stderr`.** This preserves the current `--interactive` precondition. It was rejected because the TUI could not be tested through the command's streams, and the precondition would stay inconsistent with the stream it validates for user output.

## Consequences

Positive:

- The TUI and console packages pick up the upstream renderer and `Run` fixes for Bubble Tea and the `x/ansi` changes.
- The spinner can stop before startup completes and can restart after a stop. Write and `Run` errors appear in the debug log instead of being dropped.
- The org rollout TUI can be exercised through Cobra input and output streams, and `TestOrgRolloutUsesCommandStreams` covers the wiring.
- Escape bytes in work queue state are neutralised in the details pane.

Negative:

- The `x/ansi` bump from v0.11.10 to v0.12.0 is transitive for other Charm packages that import it (for example `huh`, `lipgloss`, and `bubbles`). Rendering differences in those packages are possible and are not covered by a dedicated test in this PR.
- `--interactive` requires terminal input and output streams outside CI. Redirecting the command's resolved output stream is rejected; redirecting an unrelated stream does not prevent interaction.
- Free-text formatting of the four newly escaped fields changes in the details pane, which may affect anyone scraping that output.
- Validation status of this draft: the PR diff and tests are the source for these claims. This drafting step did not run the test suite.
