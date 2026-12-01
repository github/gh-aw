# ADR-82976: Use the Shared Tier Selector for Goose GitHub Copilot Launches

**Date:** 2026-12-01\
**Status:** Accepted\
**Deciders:** rabeckett (PR author)\
**Pull Request:** [#82976](https://github.com/github/gh-aw/pull/82976)\
**Related Issue:** [#82962](https://github.com/github/gh-aw/issues/82962)\
**Related ADR:** [ADR-82814](82814-pilot-shared-tier-selector-for-declarative-engines.md)

## Context

The daily team evolution workflow uses `copilot/auto` with Goose. Passing `auto` through to AWF does not constrain the choice to models compatible with Goose's Chat Completions adapter and does not record how the model was selected. A fixed pin would remove automatic selection from the workflow.

## Decision

Opt Goose's AWF-backed GitHub Copilot path into the shared tier selector piloted with Aider. Request a Chat Completions model without a reasoning effort. Goose v1.54.0 does not apply the same effort setting consistently across Copilot model families, so the launch also clears inherited effort settings after selection. The harness binds the selected wire model and records `model.resolution` before launch.

The shared selector stays on the AWF management origin and does not follow redirects. An unavailable or incompatible selection fails before launch rather than silently relaxing the constraints. Explicit pins, authored alias overrides, other providers, and launches without selector capability keep their existing behavior. Goose does not opt into task-level routing or threat detection changes.

## Alternatives Considered

- **Pin the workflow to a concrete model.** Simpler to configure, but it removes automatic selection.
- **Keep passing `auto` through or add a Goose-specific picker.** Passthrough lacks the compatibility check and provenance. A local picker would duplicate the shared selector's admission rules without solving effort handling.

## Consequences

Goose can skip an incompatible top-tier candidate without changing the workflow's model setting, and the session records the resulting choice or failure. The trade-off is that an automatic selector run stops when no eligible model remains. Effort support can be revisited independently when the adapter can apply it consistently.

---

*This ADR was reviewed by the PR author.*
