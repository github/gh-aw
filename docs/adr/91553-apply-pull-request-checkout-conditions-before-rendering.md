# ADR-91553: Apply Pull Request Checkout Conditions Before Rendering

**Date**: 2026-12-22\
**Status**: Draft\
**Deciders**: rabeckett (PR author)\
**Related**: PR #91553, issue #91542

## Context

The safe-output job checks out the pull request workspace when a pull request output needs it (`appendSharedPRCheckoutSteps` in `pkg/workflow/compiler_safe_outputs_steps.go`). Before this change, `appendSharedPRCheckoutLayout` rendered the token, checkout, manifest and fetch steps first. It then added the pull request condition to each rendered step with `injectStepCondition`. That splices `if:` into printed YAML and depends on each step's text layout, the same coupling that ADR-91514 removed from detection replay.

Issue #91542 asks for the condition to be supplied when each operation is generated. The forces are:

- A run that only posts a comment should skip pull request checkout work.
- A requested branch push still needs credentials for the selected destination only.
- Existing guards must still apply: optional App token credential checks, runtime repository validation, sparse-checkout cleanup, fetch steps and target-only checkout.
- Pull request creation, branch updates and unrelated outputs must still compile, and write access must not broaden.

## Decision

The safe-output job sets one pull request gate on `CheckoutManager` (`prGate`, rendered once from `buildPRCheckoutCondition`). Each generator that emits a workspace operation uses that gate directly:

- `prFields()` writes the gate as an `if:` line for the default checkout, the manifest step, fetch steps, sparse-checkout cleanup and the runtime repository validation step.
- `appTokenMintOptions.checkoutCondition` combines the gate with an existing guard as `(gate) && (guard)`. An optional App token keeps its credential check in the same expression.
- `generateCheckoutStepLines` replaces `renderCheckoutStepLines`. It also owns the unsigned-push path, which previously had its own branch in `GenerateAdditionalCheckoutSteps`. Unsigned-push destinations still persist credentials scoped to the selected checkout through `dynamicCheckoutToken`.
- `injectStepCondition` is no longer applied to these safe-output checkout operations.

`TestSharedPRCheckoutGuards` checks that every generated step's `if:` equals the gate. The two App token steps are the exception: their `if:` contains both the gate and the `vars.APP_ID` guard. `DEVGUIDE.md` documents the rule.

## Alternatives Considered

1. **Keep post-render splicing.** Continue to call `injectStepCondition` on whole step lists. Rejected: it keeps the text-layout coupling, and the App token steps need per-step combination with their own guards.
2. **Gate the whole safe-output job.** Add the pull request condition at job level. Rejected: a job-level condition would also gate outputs that do not need the pull request workspace, which changes behavior the issue asks to preserve.
3. **Pass the gate as an argument to every generator.** Rejected: the generators already share checkout state (`keepCredentialsForPush`, `pushToken`, `unsignedPushRepositories`), so storing the gate on the manager keeps it in one place. The cost is that a zero-value `CheckoutManager` has no gate, which the updated tests rely on.

## Consequences

**Positive**

- Each workspace operation carries its own `if:`, and all of them come from one gate. Condition changes happen in one field, and no rendered YAML is edited after the fact.
- `renderCheckoutStepLines` and the separate unsigned-push branch are merged into `generateCheckoutStepLines`, which removes one duplicate path.
- `TestSharedPRCheckoutGuards` checks each generated step's `if:` against the gate and confirms that the two App token steps combine it with their `vars.APP_ID` guard.

**Negative**

- Several package functions became `CheckoutManager` methods, so agent and detection tests now call `new(CheckoutManager).generateFetchStepLines(...)`. A zero-value manager silently has no gate, which is easy to misuse.
- In `generateDynamicCheckoutSteps`, the detection-state branch builds the runtime checkout condition from the replay gate and the prepare-step outcome only, without the PR gate. The safe-output path does not set `detectionState` in this diff, so the gap is not reached there today.
