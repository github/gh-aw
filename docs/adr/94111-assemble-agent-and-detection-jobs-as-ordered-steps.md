# ADR-94111: Assemble Agent and Detection Jobs as Ordered Steps

**Date**: 2026-12-28
**Status**: Draft
**Deciders**: @rabeckett (PR author)
**Pull Request**: #94111
**Related Issue**: #94104

## Context

The agent job and the threat-detection job were built by joining step text. Each step was rendered to YAML text, and its position was recorded as a byte or character offset into that text (for example `agentInsertion{offset: len(first)}`). Helpers such as `result.insert(yaml, name, step)` wrote into a shared `strings.Builder`, and `stepSlots`/`fillSteps` later mapped those offsets back onto the list. Adding a step that was written earlier could shift the position of a later step, so the offsets had to be kept in sync by hand.

The steps were already typed data (`actions.Step`) before they were rendered, so the text join discarded structure that the compiler could have used. Setup steps for the detection job were also written to text and then read back. Engines registered from outside the compiler still return YAML text and cannot be converted without changing their output.

Issue #94104 asks for both jobs to collect their steps in one ordered list with no recorded positions in text. It also requires that setup steps stay as data through to the detection job, that the secret-masking step cover every secret used by earlier steps, that author steps keep their documented positions, that external engine text still becomes steps in a single named place, and that lock files and warnings are unchanged. Step order and generated scripts must not change.

## Decision

Build the agent and threat-detection jobs as a single ordered `jobsteps.List`, appended in the order the steps run.

1. **Append, do not insert by offset.** Generators call `result.add(step)` or `list.Append(...)` in place of `result.insert(yaml, name, step)`. Examples are `generateGitHubMCPLockdownDetectionStep`, `generateStructuralSnapshotStep`, and `buildMainJob`, which no longer uses `steps []string`, `stepBuilder`, or `Slots` with `Before: len(steps)`.
2. **Keep setup steps as data.** `generateInitialAndCheckoutSteps`, `generateEngineInstallAndPreAgentSteps`, `installDetectorEngine`, and `emitRuntimeSetupSteps` write into the list directly. The detection job no longer writes them out as text and reads them back.
3. **One named text boundary for external engines.** `jobsteps.External` (new file `pkg/workflow/jobsteps/external.go`) parses the line-based engine block once. It keeps each unchanged mapping's original source text, including comments, scalar styles and block scripts, and returns a `List` that joins the agent list in order. `EnginePrerequisites` gains a typed `Steps` field next to the raw `PreAgentSteps` string.
4. **Remove the text exceptions.** `pkg/linters/stepyaml/steps.txt` drops the `LegacyText` entries for `compiler_main_job.go buildMainJob` and `threat_detection_job.go assembleDetectionJob`.

## Alternatives Considered

1. **Keep text fragments and record offsets.** This is the existing approach. It keeps the `agentInsertion`, `stepSlots`, and `fillSteps` machinery, which makes every new step a possible source of position drift. Issue #94104 asks for this bookkeeping to go away, so this option was rejected.
2. **Convert every external engine to typed steps in the same change.** This would remove `LegacyText` completely. It would widen the change to every externally registered engine, and the issue keeps one named adapter for those engines. The adapter is the lower-risk boundary.

## Consequences

### Positive

- Step order is the order of `Append` calls. New steps cannot move earlier steps because no text offset is recorded.
- Setup steps for the agent and detection jobs remain typed, so the compiler can read their `env`, `if`, timeout, and `id` fields until they are lowered.
- Two lint exceptions in `pkg/linters/stepyaml/steps.txt` are removed, and the test helpers (`renderAgentSteps`, `testRenderedList`) no longer rebuild lists from text and slots.

### Negative

- External engine output now passes through a YAML parse step. Parse failures are reported as `external engine steps: ...` errors, which is a new failure mode for malformed external output. Byte-for-byte output for well-formed engine text is the main risk and must be checked by the test suite and by comparing generated lock files.
- 30 test files change (of 54 files in the PR), mostly signature updates (for example `generateMCPSetup`, `generateEngineInstallAndPreAgentSteps`, and `emitCustomSteps` no longer take a `*strings.Builder`), which adds review churn.
- Lock file equality and unchanged warnings are acceptance criteria from issue #94104. They are not verified in this ADR draft and need confirmation in CI before the PR merges.

## Status Notes

- This draft was generated from PR evidence (PR body, `pr-files.json` patches, and issue #94104). The author should confirm the alternatives and consequences and set the status to `Accepted` before merge.
