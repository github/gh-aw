# ADR-83087: Enable Task Routing for DeepSeek Harness on GitHub Copilot

**Date:** 2026-12-01\
**Status:** Draft\
**Deciders:** rabeckett (PR author; to be confirmed)\
**Pull Request:** [#83087](https://github.com/github/gh-aw/pull/83087)\
**Related Issue:** [#83078](https://github.com/github/gh-aw/issues/83078)\
**Related ADRs:** [ADR-82980](82980-use-shared-tier-selector-for-deepseek-harness.md), [ADR-83051](83051-let-aider-opt-into-task-routing-on-copilot.md)

## Context

DeepSeek Harness already applies the model that AWF selects through the shared tier selector (`POST /select-model`) for unshadowed `copilot/auto`. It writes the selected model, protocol (`/v1/messages`, `/responses`, or `/chat/completions`), and effort into `cordis.patch.yml`. That selection is not task-aware. Aider received an explicit task-routing opt-in in ADR-83051, but DeepSeek Harness had no equivalent. Its `model: router` value was rejected as task routing.

The forces are:

- The launcher must apply AWF's task-ranked choice once and must not select again, so that routing decisions stay in AWF.
- Definitions that predate routing support must not silently receive routed choices.
- The pinned `dsh` v0.2.0-rc.2 cannot send explicit `reasoning_effort: "none"`, so an explicit `none` cannot be honored.

The PR body reports local launcher fixture validation on `4db3b3c115c0`. This gate did not re-run that validation.

## Decision

Allow explicit `router`, `router/economy`, `router/balanced`, and `router/robust` for the main DeepSeek Harness agent when all of the following hold:

- The definition declares `behaviors.capabilities.task-model-routing: true` (`shared/deepseek-harness.md`).
- Inference uses the default GitHub Copilot target inside the AWF sandbox.
- The model catalogue is enabled.
- AWF and the `apiProxy` image are v0.29.22 or later.

The compiler emits DeepSeek Harness's endpoint constraints (`/v1/messages`, `/responses`, `/chat/completions`) and supported efforts (`minimal` through `max`, or omitted) for both ranking and fallback. At launch, when `GH_AW_MODEL_ROUTING=1`, the harness calls `resolveDeclarativeModelRouting` on the `/reflect` result instead of `selectDeclarativeModelFromAWF`. It applies the selected wire model, protocol, and effort (preserving omission) once, makes no `/select-model` call, and logs `mode=awf-router`. A missing or incompatible selection, a non-GitHub provider, or a missing `AWF_REFLECT_ENABLED` stops launch. Explicit `none` effort is rejected before launch.

Engine ID alone does not enable routing. Implicit routing, `copilot/auto` normalization, fixed models, and direct provider credentials are unchanged. Generated workflows set `GH_AW_MODEL_ROUTING: 0` unless routing is requested. The Aider-specific validation and test helpers are generalized through the `declarativeTaskRoutingEngines` map and `validateDeclarativeModelRoutingTarget`.

## Alternatives Considered

- **Enable routing by engine ID, for all declarative engines, or by default.** This would change existing `copilot/auto` workflows and could send routed choices to older definitions that cannot apply them. ADR-83051 rejected the same approach for Aider.
- **Re-run selection in the launcher with a task hint.** This would duplicate AWF's selection policy, could replace the router's choice, and would make `/select-model` calls in routed mode.
- **Keep the tier selector only and document it.** This leaves DeepSeek Harness without task-aware selection, although AWF already supports its endpoints, and it does not meet issue #83078.
- **Treat explicit `none` as omitted effort.** This would silently change the author's requested setting. The issue states that `none` is not another spelling of omission, so the launch is stopped instead.

## Consequences

**Positive**

- Authors can opt a DeepSeek Harness main agent into task-aware selection with `model: router`. The launched model, protocol, and effort match what AWF selected and recorded.
- Aider and DeepSeek Harness share one validation and binding path, which reduces duplicated engine-specific logic.

**Negative**

- Routed workflows must pin AWF and `apiProxy` to v0.29.22 or later and enable the model catalogue. Otherwise compilation or launch fails rather than falling back.
- Explicit `effort: none` cannot be combined with routing on this pinned `dsh` version. Authors must omit the effort or choose a different setting.
- The Aider and DeepSeek Harness test suites now share a helper. Changes to that pattern affect both engines.

---

*This ADR is a draft generated from PR evidence and is pending author review.*
