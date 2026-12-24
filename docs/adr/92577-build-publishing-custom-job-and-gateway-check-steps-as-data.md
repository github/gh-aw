# ADR-92577: Build Publishing, Custom Job and Gateway Check Steps as Data

**Date**: 2026-12-24\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92577, issue #92568, ADR-92511, ADR-92508, ADR-92509, ADR-92510, ADR-92513

## Context

Several compiler-generated jobs write YAML text by hand: publishing files and coverage, custom jobs, custom graders, code scanning upload, structural diffs, gateway admission and provenance checks, and the unlock job. Each builder handles indentation, quoting and field order in its own way. Values such as asset branch names, coverage paths, grader manifests and file-type lists are interpolated into text, so quoting mistakes change the structure of a step rather than only its value.

Issue #92568 requires preserving authored steps, job conditions, warnings and lock files while removing the exceptions for these builders.

## Decision

Build generated steps from named fields and use ordered step lists and slots to place them in jobs.

- Custom graders build the "Run isolated custom graders" step with `actions.GitHubScript` and pass the manifest through `SetEnv` chunks. The upload step is an `actions.ActionStep` with `SetWith` fields and `if: always()`.
- Keep authored custom job mappings separate after pinning and sanitization. Set shell and working directory defaults only on generated run steps. Cache-only restores stay before setup needed solely for sandboxed steps.
- Keep the existing authored-step renderer for these mappings. The step linter restricts where mappings enter the job and where they are rendered. Generated steps cannot use the authored path.

This follows the same direction as ADR-92511 (activation steps) and the sibling ADRs for checkout, memory and language-server steps.

## Alternatives Considered

- **Keep text builders.** Each builder would still need to handle its own quoting and indentation.
- **Convert only custom jobs and graders, and leave publishing and gateway checks as text.** This gives a smaller diff, but the same quoting risk remains in publish and gateway steps, and the linter exceptions would still need to stay.
- **Rebuild authored steps as generated steps.** This would impose generated-script restrictions on user code and risk changing concurrent step forms.

## Consequences

**Positive**

- Values such as branches, paths, file types and grader manifests are written through typed fields and are quoted by the renderer, so they cannot change step structure.
- The converted builders no longer need exceptions for step text or broad parameters.
- Authored custom job steps are passed through unchanged, so author-visible behavior is unchanged.

**Negative**

- Other jobs still use legacy fragments. Shared authorization steps must keep their position relative to these fragments until those jobs are converted.

Drafted by the Design Decision Gate and reviewed by the PR author.
