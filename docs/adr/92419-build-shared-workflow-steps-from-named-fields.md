# ADR-92419: Build Shared Workflow Steps from Named Fields

**Date**: 2026-12-23\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: PR #92419, PR #92406 (quote normalization, prerequisite), issue #92356, ADR-91674 (keep agent steps as structured lists), ADR-92320 (read structured steps wherever job steps are read)

## Context

The compiler still builds many generated workflow steps by assembling YAML text lines. Each builder decides its own indentation, quoting, and field order, and the result is only checked when the lock file is written. Shared pieces such as artifact downloads, checkout identity, and setup steps are repeated as text in several places.

This refactor must not change workflow behavior. Secret redaction, recovery validation, CLI setup, the queue summary, tokens and runtimes are separate work.

Shared components:

- `pkg/workflow/actions/step_render.go` renders a typed `Step` through a YAML encoder (`RenderStep(step, fields)`). A post-processing pass normalizes quoting and block-scalar indicators to match the formatter.
- New shared builders return typed steps: `checkoutActionsFolder` (returns `[]actions.Step`), `mergedArtifactDownload` (returns `actions.ActionStep`), and `gitConfigurationStep` (returns `actions.RunStep`).
- Text-allowlist entries for the replaced builders are removed from `pkg/linters/broadparam/exceptions.txt` and `pkg/linters/stepyaml/steps.txt`.
- `pkg/workflow/actions/README.md` documents the builders to use before adding a generated step.
- `pkg/workflow/actions/step_render_test.go` checks that rendered steps decode to the same environment values and that scalar quoting and escapes round-trip.

## Decision

Build generated workflow steps from named, typed fields and render them through one renderer. Do not assemble YAML lines for these steps.

- A generated step is an `actions.Step` (`RunStep` or `ActionStep`), with its environment and `with` values set as typed fields. `LowerStep` converts it to YAML-compatible values, and `RenderStep` produces the text.
- Shared builders (`checkoutActionsFolder`, `restoreActionsSetupStep`, `gitConfigurationStep`, `mergedArtifactDownload`) return typed steps. Callers add these steps with `jobsteps.Generated`, or with `generatedAt` between legacy text fragments.
- Quoting and block-scalar style follow the formatter's rules inside `RenderStep`. Comments and block scripts are not rewritten.
- Remove the text-allowlist entries for the replaced builders. Do not add new allowlist entries for typed builders.

## Alternatives Considered

- **Keep text builders and grow the lint allowlists.** This needs no new renderer, but every new builder adds an allowlist entry and quoting bugs stay in each builder.
- **Convert every legacy text step to typed steps in one change.** This gives one representation everywhere. It is out of scope for this PR, which excludes token and runtime setup, and it would make the lock-file diff much larger.
- **Keep text builders and format the assembled YAML afterward.** This would use one formatter for all text, but it cannot tell a field's value from its layout, so it keeps the quoting ambiguity this change removes.

## Consequences

**Positive**

- Field values, quoting, and block-scalar style are decided in one renderer. The new tests check that values decode to the same content, including Unicode and escape cases.
- Shared builders can be reused across jobs without copying YAML text, and the allowlists shrink.

**Negative**

- Two representations remain during the transition: `LegacyText` fragments and typed steps. Readers must handle both until the legacy builders are converted.
- `RenderStep` now depends on a formatting pass that must match the YAML encoder's behavior. A future encoder change could require changes here.
- The lock-file guarantee is not established by this ADR. Merge depends on PR #92406 and on verifying that generated workflows are unchanged.

Drafted by the Design Decision Gate and reviewed by the PR author.
