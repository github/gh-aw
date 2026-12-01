# ADR-82814: Pilot the Shared Tier Selector for Declarative Engines with Aider

**Date:** 2026-12-01
**Status:** Accepted
**Deciders:** rabeckett (PR author)
**Pull Request:** [#82814](https://github.com/github/gh-aw/pull/82814)
**Related Issue:** [#82765](https://github.com/github/gh-aw/issues/82765)
**Related ADR:** [ADR-82688](82688-share-built-in-engine-capability-table.md)

## Context

Aider runs inside the AWF sandbox. When a workflow sets `model: copilot/auto`, Aider launches with `AIDER_MODEL=openai/auto`. AWF then resolves the model on its own. That resolution bypasses Aider's `/chat/completions` endpoint and its reasoning-effort handling, and it records no `model.resolution` event. Replacing `auto` with a fixed pin would change automatic selection in the daily code-debt and Go test-stub workflows, so that is not an acceptable fix.

AWF v0.29.22+ exposes a non-routed `POST /select-model` endpoint with a model catalogue. Built-in engines can use it through the shared capability table, but declarative engines cannot yet opt in.

Forces:

- Existing concrete pins, non-Copilot Aider providers, and non-opted-in declarative engines must keep their current launch behaviour.
- Selection must be constrained to what the Aider launcher can actually apply: the `/chat/completions` endpoint, Aider's supported reasoning efforts, and effort omission where the launcher allows it.
- `usage/aw_session.jsonl` must record what was selected and why.
- The opt-in should be reusable by later engines without an Aider-specific ranking rule.
- Router classification, threat detection, and the default behaviour of all declarative engines are out of scope.

## Decision

Let an AWF-backed declarative engine opt in to the existing `POST /select-model` tier selector by declaring `selector_providers` in the shared engine table. Pilot this on Aider's GitHub Copilot path only.

1. **Opt-in data.** `pkg/workflow/data/model_routing_engines.json`, synced to `actions/setup/js/model_routing_engines.json`, gets an `aider` entry. It has `endpoints: ["/chat/completions"]`, `allow_endpoint_override: false`, the full list of Aider-supported efforts, and `selector_providers: ["copilot"]`.
2. **Shared helper.** `selectDeclarativeModelFromAWF` in `actions/setup/js/awf_model_routing.cjs` is the entry point for declarative engines. It returns `skipped` unless the engine, provider, and phase all opt in. It also skips when the model is a concrete pin, when `models.auto` is shadowed, when `GH_AW_MODEL_CATALOG=false`, or when the AWF proxy has no `/select-model`. For skipped cases it makes no selector call and invents no fallback.
3. **Launcher.** The Aider harness in `.github/workflows/shared/aider.md` calls the helper only inside the AWF branch. When a tuple is selected, it launches with `--model openai/<wire_model>` and `--openai-api-base <baseURL>` so repository `.env` settings cannot override the selected model or proxy endpoint. It adds `--reasoning-effort <mapped> --no-check-model-accepts-settings` when an effort is selected. When no effort is selected, it sets `GH_AW_AIDER_OMIT_REASONING_EFFORT=1`, and the entrypoint validates the pinned Aider `Model` interface and strips `reasoning_effort` from outgoing requests.
4. **Provenance.** The selection is published to `usage/aw_session.jsonl` as a `model.resolution` record with `configured_model`, `resolved_model`, `provider`, `effort`, `tier`, and `selection_source`. The record is written only after the launcher has applied the tuple. Failed or out-of-constraint answers write a `failed` record and throw `ModelAliasResolutionError`.
5. **Scope.** Aider workflow lock files are regenerated. Concrete pins, non-Copilot Aider providers, and all other engines are unchanged. Threat detection is unchanged.

## Alternatives Considered

1. **Pin Aider's default to a concrete model (for example `copilot/claude-haiku-5.5`).** This would remove the dependency on AWF's selector. It was rejected because it changes automatic selection for the daily code-debt and Go test-stub workflows, which the issue names as a constraint.
2. **Leave `copilot/auto` as an AWF passthrough (status quo).** This needs no change. It was rejected because AWF then picks the model without Aider's endpoint or effort constraints, and the run records no `model.resolution` provenance.
3. **Enable the selector for all declarative engines at once.** This would reach more engines sooner. It was rejected because the issue asks for a pilot on one path first, opted in per engine through the table, so that the default for other engines does not change.
4. **Add an Aider-specific ranking rule in the launcher.** This would let Aider choose among eligible models itself. It was rejected because the issue asks that later engines reuse the same selector and launch contract without an engine-specific ranking rule.

## Consequences

**Positive**

- The opt-in is explicit and data-driven. Later engines can opt in by adding a table entry, not by copying launcher logic.
- Aider on the Copilot path now uses the same constrained selector as the built-in engines. Its endpoint and effort constraints are enforced, and each launch leaves a `model.resolution` record.
- Concrete pins, non-Copilot providers, older AWF proxies, and disabled catalogues make zero selector calls and keep their existing behaviour.

**Negative**

- The selector path depends on AWF v0.29.22+ with `/select-model`. Runs that expect a selection fail closed when the eligible pool is empty or the answer is out of constraint. The PR does not add a fallback, so these runs fail rather than degrade.
- The entrypoint guards and hooks Aider internals (`Model.set_reasoning_effort` and `Model.send_completion`) to omit reasoning effort. This couples the launcher to Aider 0.86.2 internals and must be re-checked on any Aider upgrade; an incompatible interface now fails loudly with an explicit compatibility error.
- Aider workflow lock files change, and the committed copy `actions/setup/js/model_routing_engines.json` must be kept in sync with the compiler copy. Tests catch drift, but the copy can be stale until they run.

---

*This ADR was reviewed by the PR author.*
