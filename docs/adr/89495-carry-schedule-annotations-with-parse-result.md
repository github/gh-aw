# Carry schedule annotations with each parse result

- **Status:** Accepted
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-16
- **PR:** [#89495](https://github.com/github/gh-aw/pull/89495)
- **Issue:** [#89493](https://github.com/github/gh-aw/issues/89493)

## Context

Frontmatter preprocessing converts friendly schedules to cron expressions.
For a fuzzy schedule such as `daily`, work queue backoff needs the original
expression and scatter seed. Trigger rendering needs the friendly text for
the inline comment. Both used to depend on the compiler's current run still
holding the annotations from the same parse.

## Decision

Return schedule annotations as an explicit value from each parse and pass that
value through the parse result to trigger rendering.

- `preprocessScheduleFields` returns a `scheduleAnnotations` value containing
  the ordered sources and a map from schedule index to friendly text. Every
  cron entry, including a literal cron, occupies a source slot.
- File-based parsing (`parseFrontmatterSection`) and in-memory parsing
  (`parseStringFrontmatter`) both store the value on `frontmatterParseResult`.
- The workflow build context passes that value to `populateWorkflowBuildContext`,
  which adds comments to the extracted trigger YAML and gives the ordered
  sources to `Triggers.ScheduleSources`. A literal cron between `daily` and
  `weekly` keeps its slot without receiving either comment.
- Schedule warnings still go to the batch report in encounter order, even
  when a later entry fails validation.

## Alternatives Considered

Keeping the fields on `workflowRun` would still require a fresh run for each
parse. Reconstructing the annotations from generated cron expressions would
lose both the authored wording and the seed.

## Consequences

An unsuccessful parse can discard its annotations without resetting the
compiler. New parse entry points must carry the annotations through the build
context. This changes ownership, not generated output: later steps that
rebuild the trigger YAML, such as command lowering, still replace its comments.

*Drafted by the Design Decision Gate and reviewed by the PR author.*
