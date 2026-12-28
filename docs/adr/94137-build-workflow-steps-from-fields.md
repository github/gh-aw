# ADR-94137: Build Generated Workflow Steps From Fields, Not Finished YAML

**Date**: 2026-12-28
**Status**: Draft
**Pull Request**: [#94137](https://github.com/github/gh-aw/pull/94137)
**Related Issue**: [#94133](https://github.com/github/gh-aw/issues/94133)

## Context

The compiler generated some workflow steps as YAML text. Helpers joined lines into a metadata chunk, then later passes parsed, quoted, and repaired that text. The same job could also receive steps through a typed `WorkflowStep` struct with `MapToStep`, `SliceToSteps`, and `StepsToSlice` converters, and through a `jobsteps.LegacyText` entry point.

Two paths for the same job made it easy for new code to pick the wrong one. Issue #94133 notes that adding a line of YAML to a job would still compile, and that a contributor has to create a step instead.

Forces at play:

- Generated steps must compile to the same lock-file output (the issue requires lock files to stay byte-for-byte unchanged).
- Author steps and engines registered from outside the compiler must keep working through their named paths.
- The `stepyaml` lint check carried exception lists (`steps.txt`, `jobs.txt`) that allowed existing violations to remain.
- Compile time must not regress by more than 5 percent (from the issue; not measured in this draft).

## Decision

Generated steps are built as structured values and rendered by one renderer:

- Generated steps use `actions.RunStep` or `actions.ActionStep`, placed in `jobsteps.Slot.Steps` at a reserved index in the job builder.
- Script expressions pass through `Env` rather than being interpolated into text.
- The text-based path is removed: `jobsteps.LegacyText`, the `WorkflowStep` struct and its converters, the step-format and step-conversion helpers, and the pass that reformatted finished YAML.
- Split workflows build their verification step from fields, in its final form.
- The `stepyaml` linter has no exceptions. The `steps.txt` and `jobs.txt` baselines are emptied, and `//nolint` has no effect.
- Authored steps and externally registered engines keep their own reader and adapter paths. Generated steps must not pass through them.

This is recorded in the developer guide and the linter README, which now name `actions.RunStep` and `actions.ActionStep` as the only way to build generated steps.

## Alternatives Considered

1. **Keep `LegacyText` with an owner allowlist.** The existing `stepyaml` check already allowed named owners (for example `engine_execution.go:legacySteps`) and baseline entries. Keeping this would preserve two ways to write steps, and new code could still choose the text path. The issue rejects this.

2. **Keep the typed `WorkflowStep` struct as the single intermediate and convert on output.** The removed `MapToStep`, `SliceToSteps`, and `StepsToSlice` show this was the earlier design. It still requires converting between map, struct, and YAML forms at several points, so repair and quoting logic stays in the pipeline.

Not evaluated in this draft: a general YAML AST builder. It does not appear in the PR evidence.

## Consequences

### Positive

- Only one way exists to create a generated step, so new code has no text path to choose by mistake.
- The `stepyaml` check has no exception baselines to maintain.
- Large parts of the step-repair logic are removed, including quoting helpers and the finished-YAML reformat pass.
- Split workflows and generated steps share the same structured rendering.

### Negative

- The change is broad, touching about 110 files across `pkg/workflow`, `pkg/linters`, and `pkg/cli`.
- Contributors must build steps with `actions.RunStep` or `actions.ActionStep` rather than writing YAML lines.
- Regressions in generated output will surface through lock-file diffs and compile-time checks. This draft has not verified byte-for-byte lock-file equality or the 5 percent compile-time budget.
- External engines and authored steps still depend on their named paths, so those paths need separate coverage.
