# ADR-85069: Support Multi-Day Fuzzy Weekly Schedules with Morning Windows

**Date:** 2026-12-06\
**Status:** Draft (PR review is separate)\
**Deciders:** [@pelikhan](https://github.com/pelikhan) (PR author; states the goal in the PR body)\
**Pull Request:** [#85069](https://github.com/github/gh-aw/pull/85069)

## Context

Running an editorial workflow on several mornings a week required a hand-written cron day list and an exact hour, as in [#84959](https://github.com/github/gh-aw/pull/84959). The existing `weekly on <weekday>` fuzzy syntax accepted exactly one weekday, and `weekly on <weekday> around <time>` required an exact target time. No supported form let an author name several days and get a scattered time within a broad part of the day.

The scheduler already picks a stable time per workflow from a hash of the workflow identifier, so each workflow gets a deterministic time. The list form of `on.schedule` already accepts an IANA `timezone` for cron items. The PR body does not record rejected alternatives, so the alternatives below are inferred from the diff and the stated goal of keeping the existing `weekly on` syntax.

## Decision

Extend the `weekly on` grammar in `pkg/parser/schedule_parser.go` with two optional parts:

- A weekday list joined by `and`, using full names or three-letter abbreviations. Duplicate days are rejected.
- An optional time constraint: `around <time>` (existing), or one of the windows `morning` (06:00 to 12:00), `early morning` (06:00 to 09:00), or `late morning` (09:00 to 12:00). Each window excludes its end time.

The compiler emits one cron entry for all named days. Every named day shares one scattered time, chosen deterministically per workflow inside the window. The internal placeholders are:

- `FUZZY:WEEKLY:DAYS * * *` for a day list with no window, for example `weekly on tuesday and thursday and saturday` becomes `FUZZY:WEEKLY:2,4,6 * * *`.
- `FUZZY:WEEKLY_AROUND:DAYS:HH:MM * * *` for a day list with `around`.
- `FUZZY:WEEKLY_MORNING:DAYS:WINDOW * * *` for a named window.

The `weekly` prefix is required, so `tuesday and wednesday morning` is rejected. For local time, authors set the `timezone` field on a list-form schedule item. The PR's docs state that the compiler preserves that timezone in generated YAML and that GitHub Actions applies daylight saving rules.

## Alternatives Considered

1. **Keep hand-written cron day lists and exact hours (status quo).** This needs no grammar change. Authors must write cron syntax and choose one exact hour, which is the workaround #84959 used.
2. **Repeat a fuzzy entry per weekday** (for example, one `weekly on <day> morning` entry for each day). This reuses the single-day grammar. The scatter inputs in the diff are the workflow identifier and the window, not the day, so each entry would get the same time. The change therefore mainly avoids repeated entries. The PR evidence does not record why this option was rejected.
3. **Add structured frontmatter keys** such as `days:` and `window:`. This would be explicit and schema-checkable. The PR body states the goal is to extend the existing `weekly on` syntax, so the author chose string grammar.

## Consequences

**Positive**

- Editorial schedules can name several mornings in one line, such as `weekly on tuesday and wednesday morning`, without a cron day list or an exact hour.
- One cron entry covers all named days, and each workflow gets a stable time inside the window. The scatter tests call each seed twice and expect identical cron output.
- The window works with the existing `timezone` field. The PR adds a Pacific-time compiler test.

**Negative**

- The grammar is larger: `and` lists, abbreviations, `early` and `late` modifiers, and `around` on day lists. The parser, the fuzzy specification, and the schedule reference must stay in sync.
- The placeholder format changes. `weekly on <day>` now yields `FUZZY:WEEKLY:<day> * * *` instead of `FUZZY:WEEKLY:<day> * * <day>`. The only in-repo consumer is `ScatterSchedule` in the same package, and the scatter output for a single day is unchanged. The `FUZZY:WEEKLY` placeholder used by auto-update workflows is not changed.
- The PR's docs now say the compiler preserves the timezone in generated YAML and defers DST to GitHub Actions. Earlier docs described compiler-side UTC conversion. The diff contains no timezone-handling code change, so the author should confirm that the documented behavior matches the existing code.
- Validation is author-reported: the PR body says focused parser, scatter, and YAML compiler tests passed, plus `make fmt` and `make agent-report-progress`. The gate did not re-run them.
