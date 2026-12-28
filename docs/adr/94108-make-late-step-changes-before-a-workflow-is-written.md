# ADR-94108: Make Late Step Changes Before a Workflow Is Written

**Date**: 2026-12-28
**Status**: Draft
**Deciders**: @rabeckett (PR author)
**Pull Request**: #94108
**Related Issue**: #94106

## Context

The compiler rendered each workflow to text and then edited the finished text in several passes. Artifact retention found upload steps in the YAML and rewrote their `retention-days`. Dry-run telemetry stripping, action version mapping and runner temp path rewriting also searched the rendered document. The same pattern was repeated for the supporting workflows (maintenance, auto-update, the command router and the work queue workflows).

Text edits of this kind can match content that is not a step setting, such as a line inside a script body. They also force the compiler to serialize a workflow and then search it again. Issue #94106 asks for these changes to be made while steps are still data, so each workflow is written once.

Reusable workflow references, comments and version notes next to an action must keep their current behavior. Lock files, supporting workflows, warnings and errors are expected to be unchanged. The PR body states that no generated file changes are intended. This gate did not run the test suite, so that expectation is unverified here.

## Decision

Describe the step changes as a value (`workflowyaml.StepChanges`, with `CompanionChanges` for supporting workflows and `jobChanges` for compiled jobs). Apply them to each job's step fields inside the job writer, before the YAML is rendered. Steps that must keep their own retention set `FixedRetention` on the action step.

Action version mapping uses a step-only entry point (`actionrefs.MapStepPin`). It resolves the `uses` field and keeps the existing `# version` comment. Reusable workflow references are not changed by this path. Dry-run telemetry is removed from the workflow, job, container, service and step environments through the same job-level change set. The finalization pass now validates that runner temp usage is valid instead of rewriting the document text. The dry-run inert job is built from typed run steps rather than legacy text.

## Alternatives Considered

**Keep text-level passes after rendering.** This is the current behavior before this PR. It is cheap to add a pass, but each pass repeats a search over the finished document and can match text that is not a step setting. Keeping it would leave the three-way split between setting, serialization and search in place.

**Apply each setting inside every step producer.** Each generator could set retention, pins and telemetry when it creates its steps. This keeps the change local to each producer, but it copies the same rules into compiled workflows and six supporting workflows. A missed producer would then silently skip a setting. The chosen approach keeps the rules in one change set and passes it to each job writer.

## Consequences

**Positive**

- Settings change typed step fields before writing. Authored steps and generated steps receive the same treatment.
- Reusable workflow references keep their version, and the header inventory still lists them (covered by `TestLateChangesPreserveReusableWorkflowAndVersionNotes`).
- Comments and version notes next to an action are kept, because the pin is resolved from the `uses` field alone.
- One dry-run path removes telemetry from every environment scope.

**Negative**

- Many builder functions gain a `changes` parameter, and their tests change with them.
- Jobs whose steps change are decoded from YAML nodes and rendered again. This adds work for each affected job.
- Byte-identical lock files are an acceptance criterion. Regressions would show up only in compile and test output, not in this review.
