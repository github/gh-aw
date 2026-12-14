# Make model-routing resolution transactional

- **Status:** Draft
- **Deciders:** rabeckett (PR author)
- **Date:** 2026-12-14
- **PR:** [#88720](https://github.com/github/gh-aw/pull/88720)
- **Issue:** [#88711](https://github.com/github/gh-aw/issues/88711)

## Context

Three model-routing paths resolve routing for a workflow: implicit default routing (`model_routing_default.go`), `model: copilot/auto` or `model: auto` normalization (`model_routing_auto.go`), and dynamic `model` selectors (`model_routing_dynamic.go`). Each path changed shared compiler state before validation and then restored that state if validation rejected the routing.

`WorkflowData.EngineConfig` points to the same config object as the engine setup result, so these tentative writes affected shared state. The auto path on Claude had to save and restore three values by hand: the model, the inferred GitHub provider, and the routing config. Each path carried its own rollback protocol, and nothing enforced that a new path restored everything it changed. The PR description and issue #88711 describe this duplicated rollback as the source of the risk.

## Decision

Add one resolution helper, `tryModelRouting`, in `model_routing_default.go`. It works as follows:

- It builds a candidate copy of the workflow data and a by-value copy of `EngineConfig`.
- It runs the path's existing eligibility and validation logic against the candidate.
- If the candidate is rejected, the live `WorkflowData` and `EngineConfig` are unchanged.
- If the candidate is accepted, the helper publishes only `Model`, `EngineConfig.LLMProvider`, and `EngineConfig.ModelRouting` back to the live objects. The shared `EngineConfig` pointer is kept.

All three paths use this helper. Routing order, warnings, diagnostics, and fallback behavior do not change. Resolution code must treat the other fields that the shallow copies share as read-only.

## Alternatives Considered

- **Keep per-path manual rollback.** This is the current behavior. Each path has to restore every field it changed, and the auto path already has three restore steps. This was rejected because the rule is not enforced in one place.
- **Deep-copy the whole workflow and engine state for each candidate.** This would make isolation stronger, but it copies more than routing needs and makes the publish step harder to review. The chosen design copies only the routing-related fields that are published.

## Consequences

- **Positive:** The three routing paths use one commit point for live routing state. A rejected candidate leaves the original model, provider, and routing config unchanged. Table-driven tests cover accepted and rejected default, auto, and dynamic cases, including the Claude GitHub provider case, which is published only on acceptance.
- **Negative:** The rule that shallow-copied fields are read-only is a convention, not something the type system enforces. Any pointer, slice, or map inside `EngineConfig` or `WorkflowData` is still shared, so a future resolver that mutates one of them could leak rejected state. The AST guard proposed in issue #88711 to catch direct live-state writes is not part of this PR.
