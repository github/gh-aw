# Carry schedule annotations with each parse result

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-16
- **PR:** [#89495](https://github.com/github/gh-aw/pull/89495)
- **Issue:** [#89493](https://github.com/github/gh-aw/issues/89493)

## Context

Friendly schedule expressions (for example `daily at 09:00`) are converted to
cron expressions during frontmatter preprocessing. Two pieces of information
are produced at that point: the schedule sources used for fuzzy scattering and
batch warnings, and the original friendly text used for the inline
`# Friendly format:` comment.

Before this PR, both pieces were written to compiler-wide fields
(`scheduleSources` and `scheduleFriendlyFormats`). They were read later, after
other compilation steps had run. Parsing a second workflow on the same compiler
could therefore overwrite or leak the first workflow's annotations. For example,
a daily and a weekly friendly schedule with a literal cron between them needed
each description to stay beside its own generated time.

## Decision

Return schedule annotations as an explicit value from each parse and pass that
value through the parse result to trigger rendering.

- `preprocessScheduleFields` returns a `scheduleAnnotations` value containing
  the ordered sources and a map from schedule index to friendly text. Every
  cron entry, including a literal cron, occupies a source slot.
- File-based parsing (`parseFrontmatterSection`) and in-memory parsing
  (`parseStringFrontmatter`) both store the value on `frontmatterParseResult`.
- `populateWorkflowBuildContext` renders the friendly comments into
  `Triggers.YAML` and sets `Triggers.ScheduleSources` from that same value.
- The compiler-wide `scheduleSources` and `scheduleFriendlyFormats` fields are
  removed, including from `workflowRun`.

## Alternatives Considered

1. **Keep compiler-wide fields and reset them at each entry point.** This is
   close to the pre-PR shape. Results would still depend on which parse ran
   last, and the reset would need to happen before every consumer. It does not
   remove the ordering dependency that caused the bug.
2. **Move the lists into per-run `workflowRun` state.** This would scope them to
   one compilation, but preprocessing runs during frontmatter parsing, before the
   build context exists. The value would still have to be returned to the caller,
   so this adds a second place to keep in sync without removing the need to thread
   the data.

## Consequences

**Positive**

- Each parse carries its own schedule sources and friendly comments. Parsing a
  workflow with no schedule no longer needs to clear another workflow's data.
- File and in-memory parses produce the same sources and YAML for the same
  input. The new test `TestScheduleAnnotationsAcrossSources` checks this.
- The compiler has fewer mutable fields to reset.

**Negative**

- The signatures of `preprocessScheduleFields` and `normalizeScheduleString`
  change, and the 38 call sites in production and test code are updated.
- Friendly comments are now added in `populateWorkflowBuildContext`, not inside
  `extractTopLevelYAMLSection`. Any new caller that renders the `on` section
  without that step will silently omit the comments.
- Callers must keep the returned annotations with the workflow they describe.
  Dropping that value would lose scheduling provenance without a compile error.

*Drafted by the Design Decision Gate for author review.*
