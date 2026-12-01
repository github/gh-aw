# ADR-83088: Let Crush Opt Into Task Routing on GitHub Copilot

**Date:** 2026-12-01\
**Status:** Draft\
**Deciders:** rabeckett (PR author)\
**Pull Request:** [#83088](https://github.com/github/gh-aw/pull/83088)\
**Related Issue:** [#83080](https://github.com/github/gh-aw/issues/83080)\
**Related ADR:** [ADR-83051](83051-let-aider-opt-into-task-routing-on-copilot.md)

## Context

Crush can use AWF's tier selector for `copilot/auto`, but that choice is not based on the task. Crush also chooses an API wire protocol from the model name, so a fixed pin to a model that exists on both Chat Completions and Responses can use Responses. A routed launch must instead use the Chat Completions model and effort that AWF selected, including when AWF falls back. Today the Crush harness only accepts an AWF-selected choice through the non-routed tier selector, and it has no way to require a routed choice.

## Decision

Allow an explicit `model: router` for the main Crush agent when the workflow imports a routing-capable `shared/crush.md` definition, uses the default GitHub Copilot inference target, enables the model catalogue, and runs AWF and `apiProxy` v0.29.22 or later. The compiler rejects routed Crush workflows that do not meet these requirements. At launch, the Crush harness reads the required selection from `/reflect`, binds the selected model to the `awf-proxy` provider with `openai-compat` (Chat Completions), applies the selected effort or omits it, and stops before launch if the choice is missing or incompatible. It does not call `POST /select-model` for a routed launch. Fixed models, `copilot/auto`, and other providers keep their current behavior.

## Alternatives Considered

- **Enable routing implicitly for `copilot/auto` on Crush.** This would change existing workflows and could send a routed choice to older Crush definitions that cannot apply it.
- **Select again inside the Crush launcher.** This would duplicate AWF's selection policy and could replace the task-ranked choice with a different model.

## Consequences

**Positive:** Crush authors can opt into task-aware selection on Copilot without changing fixed pins, `copilot/auto`, or workflows that omit a model. The routed path uses the same binding rules as the Aider precedent, so the two declarative engines behave consistently. Crush's wire protocol follows AWF's Chat Completions choice rather than the model-name heuristic.

**Negative:** Routed Crush workflows need a compatible import, the Copilot default target, an enabled catalogue, and AWF and `apiProxy` v0.29.22 or later, so an unavailable route stops the workflow instead of falling back silently. The shared target validation now also rejects `--copilot-api-target` and `COPILOT_API_BASE_PATH` for routed Aider and Crush workflows, which tightens the Aider rule as well. The harness logic is duplicated in `shared/crush.md` and the generated `.lock.yml` files, so future harness edits must be made in each place.

---

*Draft generated from PR evidence. Review and complete before merging.*
