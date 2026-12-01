# ADR-83089: Let OpenCode Opt Into Task Routing on GitHub Copilot

**Date:** 2026-12-01\
**Status:** Accepted\
**Deciders:** rabeckett (PR author)\
**Pull Request:** [#83089](https://github.com/github/gh-aw/pull/83089)\
**Related Issue:** [#83079](https://github.com/github/gh-aw/issues/83079)\
**Related ADR:** [ADR-83051](83051-let-aider-opt-into-task-routing-on-copilot.md)

## Context

On GitHub Copilot, the OpenCode sample can use AWF's non-routed tier selector for unshadowed `copilot/auto`, but that choice is not based on the task. The sample does not accept `model: router`, so authors cannot ask AWF for a task-ranked model. A routed choice has three parts that must reach OpenCode together: the lead model, the Chat Completions endpoint, and the reasoning effort (or its omission). The OpenCode harness binds the model and effort, then merges repository request-body overrides by provider ID, so a routed binding on the shared `awf-proxy` provider could be altered by a repository override. Older AWF and API proxy images also lack the routing endpoints and `supportedEfforts` needed for a compatible route. Fixed pins, `copilot/auto`, and the optional model roster must keep their current behavior. The Aider sample already follows this pattern (ADR-83051).

## Decision

Allow explicit `router`, `router/economy`, `router/balanced`, and `router/robust` values for the main OpenCode agent when all of the following hold:

- the imported `shared/opencode.md` definition declares `task-model-routing: true`;
- inference uses GitHub Copilot on the default target, with no custom target or provider override;
- AWF and the `apiProxy` image are v0.29.22 or newer;
- the model catalogue is enabled.

The compiler emits OpenCode's Chat Completions and effort constraints for both ranking and fallback. At launch, `resolveDeclarativeModelRouting` validates the `/reflect` result, and the harness applies the routed model and its mapped effort (or omits effort when AWF says so) to a per-run lead provider, `awf-router-<uuid>`. That provider is separate from `awf-proxy`, so repository overrides keyed by provider ID cannot change the routed binding. The launcher does not call `/select-model`. A missing or incompatible route stops before launch. Roster entries remain on `awf-proxy`. Fixed pins, `copilot/auto`, and non-Copilot providers are unchanged, and routing is not enabled implicitly.

## Alternatives Considered

- **Enable routing implicitly for OpenCode on Copilot.** Rejected. Existing `copilot/auto` workflows would change behavior, and an older definition could receive a routed choice it cannot apply. The Aider precedent (ADR-83051) and the specification both keep routing explicit.
- **Bind the routed lead to the shared `awf-proxy` provider.** Rejected. The harness merges repository request-body overrides by provider ID after binding model and effort, so a shared provider would let a repository override change the routed model or effort. A per-run provider ID isolates the routed binding.
- **Select again in the launcher through `/select-model`.** Rejected. It would duplicate AWF's selection policy and could replace the task-ranked choice with a different model. The PR's launch path makes zero `/select-model` calls.

## Consequences

**Positive:**

- Authors opt in with `model: router` and get task-aware selection on OpenCode without changing fixed pins, `copilot/auto`, or roster entries.
- The per-run lead provider keeps repository provider-ID overrides from changing the routed model or effort.
- An unavailable or incompatible route stops the workflow instead of silently switching selection modes.

**Negative:**

- Routing requires AWF and `apiProxy` v0.29.22 or newer, the default Copilot target, and an enabled model catalogue. Older pins fail at compilation.
- The launcher now has two Copilot selection paths (`awf-router` and `awf-tier-selector`) and a per-run provider ID. Both must stay consistent with the specification.
- Changes to the shared harness require regenerating the dependent workflow locks.
- The PR's verification used OpenCode 2.0.26 against a local Chat Completions server and the local validation gate. It did not run live paid inference or a workflow dispatch.

---

*This ADR was reviewed by the PR author.*
