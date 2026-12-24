# ADR-92577: Build Publishing, Custom Job and Gateway Check Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92577, issue #92568, ADR-92511, ADR-92508, ADR-92509, ADR-92510, ADR-92513

## Context

Several compiler-generated jobs write YAML text by hand: publishing files and coverage, custom jobs, custom graders, code scanning upload, structural diffs, gateway admission and provenance checks, and the unlock job. Each builder handles indentation, quoting and field order in its own way. Values such as asset branch names, coverage paths, grader manifests and file-type lists are interpolated into text, so quoting mistakes change the structure of a step rather than only its value.

The repository guards this with a step linter. Its allowlists (`pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`) record legacy text-building helpers. Issue #92568 asks that these builders take named fields, that author-written custom job steps pass through unchanged, that compiler steps keep their positions, and that lock files stay byte-for-byte identical. Whether lock files are actually unchanged is not verified by the diff alone; it is the PR's stated acceptance criterion.

## Decision

Build these generated steps from named fields using the `actions` step types (`actions.GitHubScript`, `actions.ActionStep`, `actions.RunStep`) and the `jobsteps` list and slot types, instead of writing YAML lines. Examples from the diff:

- Custom graders build the "Run isolated custom graders" step with `actions.GitHubScript` and pass the manifest through `SetEnv` chunks. The upload step is an `actions.ActionStep` with `SetWith` fields and `if: always()`.
- Custom job execution and gateway checks attach compiler steps through `jobsteps` slots, so authored steps are passed through unchanged and compiler steps keep their positions.
- The step linter now permits `ConvertStepToYAML` only from `renderGeneratedStep`, and `AuthoredStep` only from `checkAuthoredTemplateInjection` and `extractPinnedJobSteps`. The legacy exception entries for converted builders are removed.

This follows the same direction as ADR-92511 (activation steps) and the sibling ADRs for checkout, memory and language-server steps.

## Alternatives Considered

- **Keep text builders and extend the allowlists.** This needs no new code paths, but each builder keeps its own quoting, and the allowlists already hold 1,414 and 790 lines. New builders would add more.
- **Convert only custom jobs and graders, and leave publishing and gateway checks as text.** This gives a smaller diff, but the same quoting risk remains in publish and gateway steps, and the linter exceptions would still need to stay.
- **Convert every generated step, including gating steps, in one change.** This gives one representation, but the issue excludes merging jobs and changing what they check, and gating steps carry the most risk to get wrong in a single review.

## Consequences

**Positive**

- Values such as branches, paths, file types and grader manifests are written through typed fields and are quoted by the renderer, so they cannot change step structure.
- Exception entries shrink (the diff removes 47 lines from `broadparam/exceptions.txt` and 104 lines from `stepyaml/steps.txt`), and the linter now enforces the owner-specific rules.
- Authored custom job steps are passed through unchanged, so author-visible behavior is unchanged.

**Negative**

- The change is wide: 51 files, +589 and -861 lines, including many test updates for the new helper signatures.
- Mixed representations remain (`jobsteps.LegacyText` and `AuthoredStep`) until the other builders are converted, so reviewers must check both forms.
- Byte-for-byte lock file equality is not demonstrated by the diff. It needs a recompile check before merge.

Drafted by the Design Decision Gate from PR and issue evidence. Review and complete it before merging.
