# ADR-94463: Use the Detection Default for Copilot Threat Detection

**Date**: 2026-12-29
**Status**: Accepted
**Deciders**: SivaKesava1 (PR author)
**Pull Request**: [#94463](https://github.com/github/gh-aw/pull/94463)
**Related Issue**: [#94459](https://github.com/github/gh-aw/issues/94459)

## Context

Bundled threat detection runs a short classification job. Before this change, a workflow that pinned its main model also ran detection on that model. On GitHub Copilot inference, a frontier pin therefore set the cost of detection.

Evidence from the linked issue (#94459, figures as reported there, not re-measured here):

- Most detection runs use the lightweight `detection` default, at about 1 AIC per run.
- Over three weeks, 31 pinned workflows averaged 3 or more AIC per detection run and made up 42% of detection spend.
- Smoke OTel Backends paid about 52 AIC per detection run on GPT-6 Astra. None of these workflows set a detector model.

Forces in tension:

- Cost of detection versus unchanged behavior for custom endpoints, bring-your-own-key providers, connector inference, and `engine.model-catalog: false`, where the `detection` alias may not resolve.
- `models.allowed` and `models.blocked` have never applied to detection. Before this change, detection stayed inside a pin's list only because it copied the pin.

## Decision

On GitHub Copilot inference with the model catalogue enabled, bundled threat detection uses the `detection` default when no detector model is set, even if the main model is pinned.

Implementation in the PR diff:

- `pkg/workflow/threat_detection_helpers.go`: `inheritedDetectionModel` returns `""` when `usesCopilotDetectionDefault` is true. `detectorUsesCustomInference` keeps inheritance for custom endpoints, auth, API targets, and connector inference.
- The same file: a `copilot/` main model selects GitHub inference for a Claude or Codex detector, so the detector keeps Copilot provider routing when it stops copying the model.
- `pkg/workflow/configured_model_validation.go`: the detection-settings warning resolves the detection provider the same way.

Precedence is unchanged. An explicit `safe-outputs.threat-detection.model` and the detection model variables still win. The change takes effect when a workflow is recompiled.

## Alternatives Considered

1. **Keep inheriting the main model and require each workflow to set `safe-outputs.threat-detection.model`.** Rejected because the examples in #94459 show that pinned workflows set no detector model, so the default would keep frontier spend in place without any opt-in.
2. **Use the `detection` default for every detector, with no inheritance carve-outs.** Rejected because the `detection` alias may not resolve on custom or BYOK endpoints, connector inference, or with the model catalogue disabled. The diff keeps inheritance for those cases.

## Consequences

Positive:

- Pinned Copilot workflows stop paying frontier prices for detection. The issue estimates about 1 AIC per run at the `detection` default, compared with about 52 AIC for the Smoke OTel Backends example.
- Two live runs on this branch confirmed the runtime behavior. A Claude detector resolved `detection` to `claude-haiku-5.5`, and a Codex detector resolved it to `gpt-6-luna`. Both used GitHub Copilot inference, completed the scan, and cost less than 0.5 AIC.
- Explicit detector settings and non-Copilot inference keep their current behavior, so existing overrides are unaffected.

Negative:

- Detection on Copilot inference no longer uses the pinned model. This change does not evaluate detection quality. It relies on the default that most workflows in this repository already use.
- Workflows that relied on a pin to keep detection within an approved model list now run detection on the `detection` default. Teams that need an approved detector must set `safe-outputs.threat-detection.model`.
- A main model of `auto` no longer reaches detection on Copilot inference. Setting the detector model to `auto` still opts in.

---

*Drafted by the Design Decision Gate workflow and reviewed by the PR author.*
