# ADR-82980: Use the Shared AWF Tier Selector for DeepSeek Harness Launches

**Date:** 2026-12-01
**Status:** Draft
**Deciders:** rabeckett (PR author)
**Pull Request:** [#82980](https://github.com/github/gh-aw/pull/82980)
**Related Issue:** [#82961](https://github.com/github/gh-aw/issues/82961)
**Parent Issue:** [#80508](https://github.com/github/gh-aw/issues/80508)
**Related ADR:** [ADR-82814](82814-pilot-shared-tier-selector-for-declarative-engines.md)

## Context

DeepSeek Harness (`dsh`, pinned at v0.2.0-rc.2) runs inside the AWF sandbox. Its launcher writes a per-run `cordis.patch.yml` that sets one concrete model, one `llm-pi-ai` protocol, and one endpoint. When a workflow sets `model: copilot/auto` inside AWF, the launcher writes `model: "auto"` on `openai-completions`. AWF's prelaunch selection never runs on this path. The run therefore has no `model.resolution` record, and the harness cannot use the reasoning effort that AWF chooses.

AWF v0.29.22+ exposes a non-routed `POST /select-model` endpoint backed by a model catalogue. The Aider pilot in ADR-82814 showed that a declarative engine can use this endpoint through an opt-in entry in the shared engine table, with the endpoint and effort constraints set by the launcher. The DeepSeek Harness smoke test checks that the engine starts, but it does not check AWF's prelaunch choice. Issue #82961 asks for the same opt-in on DeepSeek Harness, with the selected tuple reaching the generated `dsh` configuration.

Forces:

- Concrete pins (`copilot/claude-haiku-5.5`), shadowed `models.auto` aliases, `engine.model-catalog: false`, AWF proxies without `/select-model`, and direct Anthropic/OpenAI BYOK runs must keep their current passthrough behaviour.
- A selected model is usable only if `dsh` can apply it. The launcher's supported protocols are `/v1/messages` (`anthropic-messages`), `/responses` (`openai-responses`), and `/chat/completions` (`openai-completions`). The supported efforts are `minimal` through `max`.
- `dsh` v0.2.0-rc.2's `llm-pi-ai` adapter cannot declare an `off`-only model or send `reasoning_effort: "none"`. An explicit `none` answer therefore cannot be applied.
- `usage/aw_session.jsonl` must record what was selected and why, using the same `model.resolution` shape as the other engines.
- Repository `.dsh/settings.yaml` must not be overwritten. Per-run configuration must stay in the private `$DSH_HOME`.

## Decision

Opt DeepSeek Harness's GitHub Copilot path into the shared `selectDeclarativeModelFromAWF` helper, using the same table-driven mechanism as ADR-82814. Apply the selected tuple only when the launcher can honour it. Retain the existing passthrough for all other cases.

1. **Opt-in data.** `pkg/workflow/data/model_routing_engines.json`, synced to `actions/setup/js/model_routing_engines.json`, gets a `deepseek-harness` entry. It declares `endpoints: ["/v1/messages", "/responses", "/chat/completions"]`, `allow_endpoint_override: false`, `supported_efforts: ["minimal", "low", "medium", "high", "xhigh", "max"]` (no `none`), and `selector_providers: ["copilot"]`.
2. **Launcher.** The `dsh` launcher in `.github/workflows/shared/deepseek-harness.md` calls `selectDeclarativeModelFromAWF` only in the AWF branch. When the helper returns `selected`, the launcher:
   - replaces the model with `wire_model`;
   - maps the endpoint to `anthropic-messages`, `openai-responses`, or `openai-completions`;
   - sets `agent-default-model.reasoningEffort` and the model's `reasoningEfforts` map when an effort is selected, leaving reasoning unset when it is omitted;
   - sets `compat.forceAdaptiveThinking` on `anthropic-messages` when an effort is selected.
3. **Provenance.** The selection is published only after `cordis.patch.yml` is written, as a `model.resolution` record in `usage/aw_session.jsonl` (`engine: "deepseek-harness"`, `role: "main"`, `configured_model`, `resolved_model`, `provider`, `effort`, `tier`, `selection_source`).
4. **Bypass.** Concrete pins, shadowed `models.auto`, `engine.model-catalog: false`, older AWF proxies without `/select-model`, and non-Copilot providers make no selector call and keep their existing behaviour.
5. **Scope.** The two compiled DeepSeek Harness lockfiles are regenerated. The documentation in `.github/workflows/shared/deepseek-harness.md` and `docs/src/content/docs/reference/third-party-agent.md` is updated. Threat detection and the defaults of all other engines are unchanged.

## Alternatives Considered

1. **Pin the default to a concrete Copilot model.** This removes the dependency on AWF's selector. It was rejected because it changes automatic selection for every `copilot/auto` workflow that uses this engine, and the issue requires the verified Copilot path to stay automatic.
2. **Keep the status quo (AWF passthrough as `model: "auto"`).** This needs no code change. It was rejected because AWF then chooses the model without the harness's endpoint or effort constraints, and the run records no `model.resolution` provenance.
3. **Add a DeepSeek-specific ranking or picker in the launcher.** This would let the launcher choose among eligible models itself. It was rejected because the issue asks for the shared selector with no harness-specific picker, so later engines can reuse the same contract.
4. **Include `none` in `supported_efforts`.** This would let the selector return `none` answers. It was rejected because `dsh` v0.2.0-rc.2 cannot declare an `off`-only model or send `reasoning_effort: "none"`. Accepting those answers would select a tuple that the harness silently cannot apply.

## Consequences

**Positive**

- The opt-in is explicit and data-driven. The shared selector serves DeepSeek Harness and Aider with no engine-specific ranking rule.
- Copilot runs on DeepSeek Harness now emit a `model.resolution` record, so the selected model, protocol, and effort can be audited.
- Concrete pins, BYOK runs, shadowed aliases, and older AWF proxies make zero selector calls and keep their current behaviour.
- Repository `.dsh/settings.yaml` is preserved because the selected tuple is written only to the per-run `cordis.patch.yml`.

**Negative**

- The selector path requires AWF v0.29.22+ with `/select-model`. An empty eligible pool or an out-of-constraint answer fails closed, so the run stops rather than degrading to passthrough.
- Explicit `none` effort is unavailable on this path. Users who want no reasoning must omit effort, and the selector cannot select a `none`-only model for this engine.
- The launcher depends on the `dsh` v0.2.0-rc.2 `llm-pi-ai` protocol and effort mapping. Upgrading `dsh` requires re-checking the endpoint table and the `forceAdaptiveThinking` compatibility flag.
- Both DeepSeek Harness lockfiles change, and the committed `actions/setup/js/model_routing_engines.json` copy must stay in sync with the compiler copy. Tests detect drift, but the copy can be stale until they run.

---

*Draft generated by the Design Decision Gate from PR #82980 evidence. The PR author must review and complete it before merge.*
