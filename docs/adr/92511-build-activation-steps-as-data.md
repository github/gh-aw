# ADR-92511: Build Activation Steps as Data

**Date**: 2026-12-24\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92511, issue #92482, ADR-92414, ADR-92419, ADR-92449

## Context

The activation job prepares each run and posts the start or status comment. Many features add steps to it: reactions, status comments, issue locks, ambient folder staging, continuation evidence, steering issues, the daily AIC quota guard, and artifact uploads.

Before this PR, each feature appended YAML text lines to the job's step list and wrote its own indentation, quoting, and `if:` lines. Step order came from append order across features. Text-allowlist entries for these builders were recorded in `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.

Issue #92482 asks that the activation job's steps be built from named fields and that the job alone decide their order. Steps that decide whether a workflow may run are excluded, and the content posted or saved must not change.

## Decision

Build each activation job step as a typed `actions.ActionStep` or `actions.RunStep` from named fields. Environment values are set with `SetEnv`, `with` values with `SetWith`, and one renderer produces the YAML.

- Each optional feature returns its own steps. For example, `generateResolveHostRepoStep(pin)` returns an `actions.ActionStep`, and the skill install builder returns its steps to the job.
- `buildActivationJob` alone decides placement, through `ctx.addGenerated` and `ctx.addArtifactSteps`.
- Builders take only the settings and workflow sections they use. `generateResolveHostRepoStep`, for example, takes only the action pin.
- Text-allowlist entries for the replaced builders are removed. Steps added to this job are typed; no new text builder or allowlist entry is added for them.

## Alternatives Considered

- **Keep text builders and extend the allowlists.** This needs no new types, but each builder keeps its own indentation and quoting, and the allowlists keep growing.
- **Let each feature insert its steps at a fixed position.** This keeps ordering local, but the final order becomes implicit across features and is hard to review.
- **Convert every activation step, including the gating steps, in one change.** This gives one representation everywhere, but the issue excludes the steps that decide whether a workflow may run, and the change would be much larger.

## Consequences

**Positive**

- Quoting, escaping, and field order are decided by one renderer, so a feature cannot misplace a value.
- Each feature's steps can be tested on their own, and the job owns step order in one place.
- Text-allowlist entries are removed: 125 lines from `steps.txt` and 27 from `exceptions.txt`.
- The PR reports that all 384 workflows compile without changing generated files. This claim still needs confirmation against the lock files in CI.

**Negative**

- The job still mixes typed steps with `LegacyText` fragments (for example, `command_failure_status.go`), so readers must handle both until the rest is converted.
- Rendered output depends on a formatting pass. An encoder change could require changes here.
- The diff removes the `Activation success` fallback for an empty step list from `buildActivationJob`. Its replacement is not visible in the PR's patches, so whether it is preserved is unverified.

Drafted by the Design Decision Gate from PR evidence. The PR author should review, complete the Context and Alternatives, and link this ADR in the PR body.
