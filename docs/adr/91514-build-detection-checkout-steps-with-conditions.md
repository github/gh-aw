# ADR-91514: Build Detection Checkout Steps with Their Execution Conditions

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91514, issue #91509

## Context

Threat-detection checkout replay (`renderDetectionCheckouts` in `pkg/workflow/threat_detection_checkout.go`) runs only when the agent produced a patch (`always() && needs.agent.outputs.has_patch == 'true'`). Each recorded checkout must also be present (`checkout_state...sha != ''`). Runtime (multi-repository) checkouts add a second gate: the local action and its finalize step may run only if `steps.checkout-validate-N.outcome == 'success'`.

Before this change, these conditions were added after the steps were rendered. The code spliced `if:` lines into printed YAML with `injectStepCondition`. It also added `continue-on-error: true` by searching for the first newline in each step string. Which steps ran therefore depended on text layout and field order. Issue #91509 asks to remove that coupling while keeping three guarantees:

- The patch and recorded-checkout presence checks still apply to static and runtime replay.
- Credential verification (`Verify detection checkout credentials`, `if: always()`) still runs after failure. The detector still depends on it succeeding.
- Captured repositories, detector verdicts, credential selection, and safe-output job conditions do not change.

## Decision

Represent the detection replay gate as a typed value, `replayGate`, in `pkg/workflow/threat_detection_checkout.go`. Each step producer receives the gate when it is constructed and emits its own `if:` and `continue-on-error: true` fields:

- `renderCheckoutAction` (static checkout) through `checkoutActionOptions.replay`.
- `generateDynamicCheckoutSteps` (runtime prepare, checkout, and finalize) through `dynamicCheckoutOptions.replay`. The checkout and finalize steps also add the preparation-outcome guard.
- GitHub App token mint and owner-resolution steps through `appTokenMintOptions.replay`.
- The static restore-refs step through `present.fields("")`.

The gate composes the patch condition, the recorded-checkout presence check, and any operation-specific guard into one expression. The credential verification step is built separately and stays unconditional, with `if: always()` and no `continue-on-error`. The detection-state validation step also uses the patch condition and `continue-on-error: true`.

Printed step text is no longer edited after rendering on this path.

## Alternatives Considered

1. **Keep post-render injection and extend it.** This keeps the current `injectStepCondition` approach and adds more string handling. Rejected because the outcome depends on YAML layout and field order, which is the coupling issue #91509 asks to remove.
2. **Apply one block-level condition around the whole detection checkout section.** This is simpler to write. Rejected because it would also gate the credential verification step, which must run even after failure. It also cannot express the per-checkout presence check.

## Consequences

### Positive

- Conditions and failure handling are set in structured form at step construction. Formatting changes cannot change which steps run.
- The credential verification step keeps its mandatory `if: always()` behavior and is not affected by replay conditions.
- Tests assert exact `if` expressions and `continue-on-error` values per step (for example `TestDetectionReplayAppConditions`).

### Negative

- Several producer signatures change (`buildGitHubAppScopeResolutionSteps`, `buildDynamicCheckoutScriptStep`, `buildStaticDetectionCheckoutSteps`, and the app-token mint path). Contributors must pass the gate to every new producer. `DEVGUIDE.md` now documents this.
- The generated `if:` expressions are longer and more nested. Tests pin the exact strings, so changes to the expression shape require test updates.
- Runtime checkout steps now depend on the detection state being passed through `dynamicCheckoutOptions`. Any caller that forgets to set it skips the preparation-outcome guard.
