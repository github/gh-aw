# ADR-92645: Build Safe Output and Work Queue Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92645, issue #92579

## Context

Safe output and work queue jobs hold write access, so their tokens, settings, and queue controls need to be easy to review. Many of their steps were built as YAML text fragments (`[]string`) and environment-variable lists. The linters tracked these builders in exception lists (`pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`). Text-built steps also made quoting fragile: the PR body reports that a custom action value such as `release #2: ready` was cut off at the comment marker. The forces are that write permissions, step order, authorization text, lock files, and warnings must not change.

## Decision

Build the safe output and work queue steps as typed step data (`actions.Step` and `jobsteps.List`) instead of YAML text. Environment values are collected in a shared `scriptEnv` accumulator. Builders receive only the settings they use, such as `*SafeOutputsConfig` or the trial-mode flag, instead of the whole `*WorkflowData`. The renderer handles quoting. Job permissions and authorization step text stay the same.

## Alternatives Considered

1. **Keep YAML text and add quoting or escaping helpers.** This fixes one value at a time, such as the comment-marker truncation. It still leaves each builder responsible for YAML structure, so a reviewer has to read indentation to see which token a step uses.
2. **Convert all jobs in one change.** The sibling ADRs in this series convert one job family at a time (for example, ADR-92593 for the conclusion job). Converting everything at once would make the 42-file diff harder to review and to isolate if generated workflows change.

## Consequences

**Positive**

- Tokens, settings, artifact names, and queue steps are named fields, so a check can read which token a step uses without parsing text.
- The renderer handles quoting, so values such as `release #2: ready` are no longer cut at comment markers.
- The linter exception lists shrink: 23 entries are removed from `broadparam/exceptions.txt` and 48 from `stepyaml/steps.txt`.
- Builders declare narrower inputs, which makes their dependencies explicit.

**Negative**

- The custom script setup still returns YAML text (`buildCustomScriptFilesStep` returns `[]string`, and `handler.scripts` is added with `jobsteps.LegacyText`), so the conversion is incomplete for that path.
- The authorization evidence fragment is added to the step-conversion allowlist as an exception.
- Signature changes touch 20 test files, so review must confirm behavior is unchanged, not only that the code compiles.
- Lock-file stability is the stated acceptance criterion. The Design Decision Gate did not run the compiler to confirm it.

Drafted by the Design Decision Gate from PR #92645 evidence. Review and complete it before merging.
