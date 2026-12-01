# ADR-82978: Use the Shared AWF Tier Selector for OpenCode Launches

**Date:** 2026-12-01
**Status:** Accepted
**Deciders:** rabeckett (PR author)
**Pull Request:** [#82978](https://github.com/github/gh-aw/pull/82978)
**Related Issue:** [#82960](https://github.com/github/gh-aw/issues/82960)
**Related ADR:** [ADR-82814](82814-pilot-shared-tier-selector-for-declarative-engines.md)

## Context

OpenCode runs inside the AWF sandbox. When a workflow sets `model: copilot/auto`, the OpenCode harness previously passed `awf-proxy/auto` straight through to OpenCode. AWF then resolved the model on its own. That bypassed the endpoint and reasoning-effort constraints of the OpenCode Copilot adapter (`@opencode/ai/providers/openai-compatible`, which speaks Chat Completions), and the run recorded no `model.resolution` entry in `usage/aw_session.jsonl`.

AWF v0.29.22+ exposes a non-routed `POST /select-model` tier selector. ADR-82814 piloted it for Aider and made declarative engines opt in through `pkg/workflow/data/model_routing_engines.json`. Issue #82960 asks OpenCode to use the same opt-in on its verified GitHub Copilot launch path.

Forces:

- A higher-ranked model may be eligible only on Responses, which the OpenCode Copilot path cannot speak. The selected model must be one the adapter can use.
- Explicit pins, the optional `GH_AW_OPENCODE_MODELS` roster, non-Copilot adapters (`anthropic`, `openai`, `codex`), shadowed `models.auto` overrides, `engine.model-catalog: false`, and AWF proxies older than v0.29.22 must keep their current behavior.
- If the launcher cannot apply a selection, the current path must be kept rather than adding a second picker (issue #82960).
- The launch choice must be recorded in `usage/aw_session.jsonl`.
- AWF owns catalog ranking. OpenCode specifies what it can use without changing how AWF ranks eligible models.

## Decision

Opt OpenCode into the shared declarative tier selector for its GitHub Copilot path only.

1. **Opt-in data.** `pkg/workflow/data/model_routing_engines.json`, synced to `actions/setup/js/model_routing_engines.json`, gets an `opencode` entry with `endpoints: ["/chat/completions"]`, `allow_endpoint_override: false`, the full effort list, and `selector_providers: ["copilot"]`.
2. **Shared helper.** The OpenCode harness in `.github/workflows/shared/opencode.md` calls `selectDeclarativeModelFromAWF` from `awf_model_routing.cjs` inside the AWF branch. The helper makes a selector call only for unshadowed `copilot/auto` and `copilot/auto?effort=...` on AWF v0.29.22+. For every other case it returns `skipped`, and the configured model is used unchanged.
3. **Launch binding.** When a selection is returned, the harness uses the selected wire model as the lead model and binds it to the Chat Completions adapter. The mapped effort controls the request. When AWF returns `null`, it clears any repository effort setting and OpenCode omits `reasoning_effort` from the request. Optional roster entries are kept.
4. **Provenance.** `model.resolution` is published to `usage/aw_session.jsonl` immediately before OpenCode launches. `/tmp/gh-aw/agent/model-resolution.json` is added to the artifact paths and recovery roots.
5. **Scope.** The shared OpenCode definition, its compiled workflows, and the third-party agent reference reflect the change. Task-level routing and threat detection are unchanged.

## Alternatives Considered

1. **Pin OpenCode's `copilot/auto` default to a concrete model.** This would remove the dependency on AWF's selector. It was rejected because issue #82960 states that a fixed model is not a replacement for workflows that ask AWF to select one.
2. **Leave `copilot/auto` as an AWF passthrough (status quo).** This needs no change. It was rejected because AWF picks the model without the adapter's endpoint and effort constraints, and the run records no `model.resolution` provenance.
3. **Add an OpenCode-specific picker in the harness.** This would let the launcher rank eligible models itself. It was rejected because issue #82960 asks that the current path be kept, not a second picker added, when the launcher cannot apply the selection. ADR-82814 also rejected engine-specific ranking rules.
4. **Accept any endpoint the selector returns (allow endpoint override).** This would widen the eligible model set. It was rejected because the selection must bind to the API the OpenCode adapter actually uses, not to any endpoint that advertises the same model.

## Consequences

**Positive**

- OpenCode's Copilot path with `copilot/auto` now honors the Chat Completions endpoint and the reasoning-effort constraints that the adapter can apply.
- Each launch that applies a selection records it in `usage/aw_session.jsonl` with the configured model, resolved model, provider, effort, tier, and selection source.
- The opt-in is data-driven, and the selection logic is shared with Aider rather than duplicated.
- Explicit pins, the optional roster, non-Copilot adapters, shadowed `models.auto`, disabled catalogs, and older AWF proxies make no selector call and keep their current behavior.

**Negative**

- For existing `copilot/auto` OpenCode workflows, the model a run uses now depends on AWF's catalog ranking. It can change without a workflow edit. The PR does not measure how often this changes results.
- Models available only on Responses are excluded from automatic selection on this path, even when they rank higher.
- On AWF proxies older than v0.29.22, or with the catalog disabled, `copilot/auto` still uses the passthrough. Constraints and provenance are absent in those cases.
- The engine's effort list constrains the request to AWF, which maps the requested effort for the selected model. The tests cover forwarding a mapped effort and omitting effort, not live inference at every listed effort.

*This ADR was reviewed by the PR author.*
