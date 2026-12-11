# ADR-87275: Clarify CLI Help Semantics Without Changing Flag Behavior

**Date**: 2026-12-11
**Status**: Draft
**PR**: [#87275](https://github.com/github/gh-aw/pull/87275)

## Context

CLI help for `gh aw` disagreed with itself and with the behavior of sibling commands. The consistency report in #87272 found:

- **Timeouts.** `--timeout` takes whole minutes on `forecast`, `logs`, and `trial`, but Go durations such as `30s` on `health`, `audit`, `value`, `logs episode`, and `connector test`. Zero means "no timeout" in some commands and is rejected in others. The help text did not say which rule applied.
- **Auto-merge.** `--auto-merge-prs` (on `run` and `trial`) and `--auto-merge` (on `add`, `deploy`, and related commands) govern related features. Neither help text pointed to the other.
- **Root defaults.** `connectors plan --root` defaults to `.`, while `connector --root` detects the Git root. Neither help text explained its default.
- **Wording.** Repository formats, default-value phrasing, RFC 3339 spelling, placeholder names, and example coverage varied from command to command.

Forces: the CLI surface is used by scripts and workflows, so flag names, accepted inputs, and defaults carry a compatibility cost if they change. Help text is where users learn these differences.

## Decision

Keep flag parsing, accepted inputs, defaults, and runtime behavior unchanged. Make the help text describe the actual behavior:

- Each `--timeout` help text states its accepted units and whether `0` disables the deadline. For example, `logs --timeout` documents whole minutes with `0 = no timeout`, and `connector test --timeout` documents a positive duration and that `0 is rejected`.
- `--auto-merge` and `--auto-merge-prs` cross-reference each other. `--auto-merge` names `--create-pull-request` as its requirement.
- `--root` help states its default: `connectors plan` uses the current working directory, and `connector` uses the detected Git root.
- Repository format, default-value wording, RFC 3339 spelling, and positional placeholders are standardized, and commands that lacked examples gained them.
- Help tests (`pkg/cli/cli_consistency_help_test.go`, `cmd/gh-aw/main_help_text_test.go`) lock in the new wording.

Open items: the timeout unit policy (#87272, M1) and the `connectors plan --root` default (#87272, M3) are documented here, not changed.

## Alternatives Considered

1. **Unify timeout units and zero semantics across commands.** This would let `logs --timeout 30s` work and give every command one zero rule. Rejected for this change because it alters which inputs are accepted, and existing invocations that pass whole minutes or rely on zero would change behavior.
2. **Merge `--auto-merge` and `--auto-merge-prs` into one flag.** This would remove the naming split. Rejected because both are public flags, and renaming them breaks existing callers. Cross-referencing in help is the lower-risk fix.
3. **Make `connectors plan --root` detect the Git root, as `connector` does.** This would make the two commands consistent. Rejected because it changes which paths are confined for invocations run from a subdirectory. The current-directory default is documented instead.
4. **Generate timeout help from the flag mode.** This would keep help in sync with the flag helpers (`addMinuteTimeoutFlag`, `DurationVar`) automatically. Not taken here because it means refactoring flag registration across many commands. It is a candidate follow-up.

## Consequences

**Positive**

- Help text matches runtime behavior, so users can determine timeout units, zero handling, and defaults without trial and error.
- No flag, default, or accepted input changes, so scripts and workflows carry no compatibility risk.
- The new help tests fail if the documented timeout, cross-reference, or `--root` wording drifts from the code.

**Negative**

- Timeout inconsistency between commands remains. `--timeout 30s` works on `health` and is rejected on `logs`, so users still need to read per-command help.
- Help strings are longer, and several usage lines are more verbose.
- Exact-substring help tests require matching test updates for future wording changes, which adds maintenance cost.
