# ADR-92268: Use One Duration Parser for CLI `--timeout` Flags

**Date**: 2026-12-23
**Status**: Draft
**PR**: [#92268](https://github.com/github/gh-aw/pull/92268)

## Context

`--timeout` flags across the `gh aw` CLI use three different granularities and parsers:

- `logs`, `forecast`, and `trial` used an integer-minute flag (`minuteTimeoutValue` in `pkg/cli/flags.go`) that accepted bare minutes and whole-minute durations (`10`, `10m`, `1h`). Sub-minute values such as `30s` were rejected.
- `audit`, `health`, `value`, `logs episode`, and `connector test` already accepted Go durations, including seconds.
- `connector test` is capped at `20s`, but its flag placeholder read `minutes|duration`, which implied bare minutes were valid.
- The value `0` means different things by command (no timeout, no additional deadline, disables the deadline, or rejected).

Issue #92264 (CLI consistency review) reports this as a medium-priority inconsistency. The `logs` continuation record (`ContinuationData`) stored only a whole-minute `timeout`, so a resume command could not carry a sub-minute budget.

Not established from the PR evidence: whether external scripts depend on `30s` being rejected by `logs`, `forecast`, or `trial`, and whether any consumer reads the continuation `timeout` field.

## Decision

Register every `--timeout` flag as a `time.Duration` flag that accepts Go durations, and keep bare integers as whole minutes for compatibility:

1. `addMinuteTimeoutFlag` registers a duration flag and attaches the existing `durationTimeoutValue` wrapper through `allowMinuteDurationTimeout`. The sub-minute-rejecting `minuteTimeoutValue` wrapper is removed.
2. `logs`, `forecast`, and `trial` read the flag with `GetDuration`. Their option structs gain a `Timeout` or `TimeoutDuration` field. The existing minute field is used only when the duration is zero.
3. `ContinuationData` keeps `timeout` for whole-minute budgets and adds `timeout_duration` for other budgets. The resume message includes `--timeout <duration>`.
4. Help text names the accepted units for each command. `connector test` uses the `duration` placeholder because bare minutes are never valid there.

Out of scope: the zero-value semantics across commands are not unified, and shell completion (issue #92264, finding 1) is not changed. The PR body lists both as unresolved.

## Alternatives Considered

1. **Keep integer-minute flags and add a separate sub-minute flag** (for example, a seconds flag). Rejected: it creates two flags for one concept. `logs` already has a hidden `--timeout-seconds` flag, and extending that pattern would add more special cases.
2. **Keep `minuteTimeoutValue` and only correct the help text and docs.** Rejected: three granularities remain, the continuation resume cannot carry sub-minute budgets, and help would describe the rejection as intended behavior.
3. **Accept Go durations only and drop bare integers.** Rejected: it breaks existing `--timeout 10` usage shown in `docs/src/content/docs/setup/cli.md`. Bare integers stay as minutes.

## Consequences

Positive:

- One parser serves all `--timeout` flags. Sub-minute budgets such as `30s` work for `logs`, `forecast`, and `trial`.
- Continuation records resume with the exact budget through `timeout_duration`.
- Default effective values are unchanged: `trial` remains 30 minutes, and `logs` and `forecast` remain no timeout.

Negative:

- Option structs (`LogsDownloadOptions`, `StdinLogsOptions`, `ForecastConfig`, `TrialOptions`, `continuationOptions`) carry both a minute field and a duration field with precedence rules. This adds maintenance surface.
- Consumers that read `ContinuationData.timeout` see `0` for sub-minute budgets and must read `timeout_duration` instead.
- Inputs that were previously rejected (`30s`, `1.5m`) are now accepted, so any script that relied on the rejection will change behavior.
- Zero-value semantics still differ between commands, so the inconsistency in issue #92264 is only partly resolved.
