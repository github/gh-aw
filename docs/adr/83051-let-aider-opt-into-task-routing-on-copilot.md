# ADR-83051: Let Aider Opt Into Task Routing on GitHub Copilot

**Date:** 2026-12-01\
**Status:** Accepted\
**Deciders:** rabeckett (PR author)\
**Pull Request:** [#83051](https://github.com/github/gh-aw/pull/83051)\
**Related Issue:** [#83036](https://github.com/github/gh-aw/issues/83036)\
**Related ADR:** [ADR-82814](82814-pilot-shared-tier-selector-for-declarative-engines.md)

## Context

Aider can use AWF's tier selector for `copilot/auto`, but that choice is not based on the task. Task routing must choose a model Aider can use on Chat Completions, even when no router rank is available. An older imported Aider definition can have the same engine ID without knowing how to apply a routed choice.

## Decision

Allow explicit `router` and `router/*` presets for the main Aider agent using a routing-capable definition, sandboxed GitHub Copilot inference on the default target, an enabled model catalogue, and AWF and API proxy v0.29.22 or later. AWF uses Aider's endpoint and effort constraints for both ranking and fallback. Aider validates the `/reflect` result and applies the selected model and effort once, preserving omission. A missing or incompatible choice stops launch. The unified session records what AWF selected and what the launcher applied.

## Alternatives Considered

- **Enable routing by engine ID or default.** This would change existing workflows and could send a routed choice to older definitions that cannot apply it.
- **Select again in the launcher.** This would duplicate AWF's selection policy and could replace the task-ranked choice with a different model.

## Consequences

Authors can opt into task-aware selection without changing fixed pins, `copilot/auto`, or omitted models. Routed workflows need a compatible import and sandbox; an unavailable route stops the workflow instead of silently switching selection modes. Other engines, roles, and providers are unaffected.

---

*This ADR was reviewed by the PR author.*
