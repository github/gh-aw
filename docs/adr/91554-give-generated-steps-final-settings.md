# ADR-91554: Give Generated Steps Their Final Settings When They Are Built

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91554, issue #91545, ADR-91514 (same construction-time approach for the detection replay gate)

## Context

Several generated workflow steps were written first and then changed afterward by searching their printed YAML text:

- `injectIfConditionAfterName` added an `if:` line after the first `- name:` line. `addSameRepoIfConditionToSteps` used it for the activation checkout's same-repository condition.
- `buildActionSteps` found the `if:` line of a safe output action and appended the authorization condition to it.
- `isolateBrokerReportStepTemp` searched the joined step text for `env:` lines to add runner temporary folders to the experiment report steps.
- The activation job read secret-check step IDs back by searching for `        id: ` lines.
- The log redaction step ID was inserted with `strings.Replace` on the rendered text.

Each search depended on indentation, field order, and text layout. A change to how a step is printed could silently drop a condition, an ID, or an environment entry. Issue #91545 asks to remove these searches and to build each step with its final settings. Three constraints apply:

- Conditions, IDs, and environment values must not change in meaning.
- Private and cross-repository workflows, authorized actions, experiment reports, and failed secret checks must produce the same lock files. The issue's acceptance criteria require this.
- Log redaction still reads the agent job's text to find every secret. This is out of scope.

## Decision

Pass the final settings into each step builder and stop editing rendered step text. The changes are:

- `generateActivationCheckoutStep` takes a `condition` argument. The same-repository condition is supplied when the checkout step is built.
- `buildActionStep` takes the complete `condition`. For an action that needs authorization, the caller builds the authorization condition once and passes it in.
- `checkoutActionsFolder`, `initializeBrokerExperimentStateStep`, and `buildArtifactDownloadStepsWithEnv` take an `env` slice. A shared `appendStepEnv` helper writes the `env:` block only when values exist.
- `setupStep` gains a `stepEnv` field, so setup steps receive environment values as they are built.
- `buildFallbackProviderValidationSteps` returns a `fallbackValidationStep{id, lines}` value. The activation job takes the secret-check ID from that value and does not read it back from text.
- The log redaction step writes `id: redact_secrets` directly.
- `injectIfConditionAfterName`, `addSameRepoIfConditionToSteps`, `isolateBrokerReportStepTemp`, and `generateScriptModeActionsCheckout` are removed.

## Alternatives Considered

1. **Keep text-based post-render editing and add tests.** This keeps the current helpers, which search step text for `- name:`, `if:`, `env:`, and `id:` lines. Rejected because the result still depends on layout and field order, which is the coupling issue #91545 asks to remove. No discussion from the PR review is recorded, so this rejection rests on the issue text.
2. **Model every generated step as a structured value and render YAML once at the end.** This would give one place for all settings and remove the text edits entirely. It is a larger refactor than the issue asks for, and it would touch step generators that this PR does not change. Not chosen in this PR. It remains an option for later work.

## Consequences

### Positive

- Conditions, IDs, and environment values are set when each step is built. A change to step layout cannot remove them.
- The activation job no longer reads secret-check IDs back from text.
- The experiment report steps get their temporary folders from the same `env` slice used to build them.
- The removed helpers were the only code that searched step text for these settings. Tests now check the built values directly (for example `TestActivationCheckoutCondition` and the `fallbackValidationStep` assertions).

### Negative

- Several function signatures change (`generateActivationCheckoutStep`, `checkoutActionsFolder`, `initializeBrokerExperimentStateStep`, `buildActionStep`, `renderSetupStep` through `setupStep`). Callers must now pass a condition or environment value, even when it is empty.
- `buildArtifactDownloadStepsWithEnv` adds a second entry point next to `buildArtifactDownloadSteps`. Contributors must choose between them.
- The `injectIfConditionAfterName` unit tests are removed. Coverage for the activation condition moves to the new per-builder tests, so any gap in those tests is not caught by the old helper tests.
- The compiler still produces YAML as text. Layout still matters for the output, but no longer for which settings a step receives.
