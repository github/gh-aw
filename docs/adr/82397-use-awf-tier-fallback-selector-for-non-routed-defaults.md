# ADR-82397: Use AWF Tier-Fallback Selector for Built-in Non-Routed Defaults and Auto

**Date:** 2026-11-30
**Status:** Draft
**Pull Request:** [#82397](https://github.com/github/gh-aw/pull/82397)

## Context

Routable main-agent `model: auto` and `model: copilot/auto` already route through AWF's router and deterministic coding-tier fallback (#81820). Built-in engines that do not use the router (`copilot`, `claude`, `codex`, `pi`) still relied on separate ad-hoc selection logic:

- `actions/setup/js/model_fallback.cjs` runs `resolveClaudeAutoModel`, which maps native Anthropic `auto` to `sonnet` and walks a hardcoded `sonnet`/`opus`/`haiku` list on Copilot.
- `claude_harness.cjs`, `codex_harness.cjs`, `pi_runtime.cjs`, and `pi_models_json.cjs` pass `preserveAuto: true` to `resolve_model_alias.cjs`, forwarding a literal `auto` downstream.
- `pi_models_json.cjs` synthesizes a special `auto` gateway model for Copilot.
- Copilot's non-routed default (`CopilotBYOKDefaultModel = "auto"`), `model-routing: false`, `engine.fallback-models`, and rolled-back routing runs used the legacy `auto` to `large` wildcard chain.

As a result, a non-routed run and a routed fallback could choose different models, endpoints, and reasoning effort for the same request. AWF v0.29.22 exposes a read-only `POST /select-model` endpoint that returns the same tier decision used by router fallback. Issue #82372 tracks moving non-routed selection onto it.

Forces:

- Routed and non-routed launches must share one selection authority.
- Sandboxed AWF v0.29.22+ runs must be supported. Unsandboxed runs, AWF pins without `/select-model`, and pre-AW-2a `.lock.yml` files must keep working.
- Static launch constraints (provider, endpoints, supported efforts) must match on both paths.

## Decision

Non-routed main-agent runs use AWF `POST /select-model` for automatic selection:

1. **Selection trigger.** When `AWF_REFLECT_ENABLED` is active, `/reflect` advertises `/select-model`, the model catalog is enabled, and no concrete pin is present, an omitted `model` or unshadowed `auto` (`auto`, `copilot/auto`, `github-copilot/auto`, `auto?effort=...`) calls `/select-model`. The result (`effort`, `tier`, `selection_source: "tier_fallback"`) is recorded in `agent/model-resolution.json`.
2. **Concrete pins are preserved.** Environment variables, CLI flags (including `-m` and `-c model=`), Codex TOML `model`, and authored `models[""]` / `models.auto` bypass selection.
3. **Shared static constraints.** Sandboxed Claude emits `AWF_REFLECT_ENABLED=1`, matching Copilot, Codex, and Pi. Static `endpoints` narrow Copilot SDK on native Anthropic and Pi with `engine.config.model.api`. Pi 1.0 to 1.2 excludes `max` from `supportedEfforts`.
4. **Unlisted concrete pins.** When a concrete pin is absent from a complete `/reflect` catalogue and AWF has active recovery or `engine.fallback-models`, Copilot SDK and Pi hand off unambiguous bindings to AWF. Ambiguous bindings (for example, an unprefixed unknown model across multiple Copilot SDK providers) and Pi runs missing API metadata fail at launch.
5. **`engine.model-catalog: false` is self-contained.** It omits `apiProxy.models`, makes no selector calls, and passes literal `auto` through.
6. **Legacy paths are isolated.** `resolveClaudeAutoModel`, `preserveAuto: true`, and Pi's synthetic `auto` entry remain only in compatibility branches: unsandboxed runs, AWF pins without `/select-model`, pre-AW-2a lock files, and `unsupported_provider`.

## Alternatives Considered

1. **Keep per-engine client-side selection and patch the Claude list.** Extending the hardcoded `sonnet`/`opus`/`haiku` list in `resolveClaudeAutoModel` and keeping Pi's synthetic `auto` entry is the smallest change. Rejected because non-routed selection would remain a second copy of the tier logic that can drift from AWF, and routed and non-routed runs could still disagree.
2. **Remove legacy selection outright.** Deleting `resolveClaudeAutoModel`, `preserveAuto`, and the `auto` to `large` chain is the cleanest end state. Rejected for this change because it would break unsandboxed runs, AWF pins older than v0.29.22, and existing pre-AW-2a `.lock.yml` files. The legacy paths are kept as isolated compatibility branches and can be removed later.

## Consequences

**Positive**

- Non-routed defaults and unshadowed `auto` select the same model, endpoint, and effort as router fallback, with one selection authority in AWF.
- `agent/model-resolution.json` records the concrete selection and its provenance (`selection_source: "tier_fallback"`), so non-routed choices are auditable.
- Unlisted pins that AWF can bind unambiguously get the same recovery behavior on every built-in engine.

**Negative**

- Sandboxed runs now depend on AWF v0.29.22+ `/select-model`. The legacy selection code stays in the tree until its compatibility branches are removed, so two selection paths remain.
- Ambiguous Copilot SDK pins and Pi runs without API metadata now fail at launch instead of falling back silently. This is a user-visible behavior change.
- Whether Claude Code sends an effort parameter when `CLAUDE_CODE_EFFORT_LEVEL` is unset is unverified in the PR evidence, so `allow_no_effort` handling for Claude-on-Copilot is unconfirmed.
- The change recompiles 98 `.lock.yml` files, a wide generated-output diff to review.
