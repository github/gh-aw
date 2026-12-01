# ADR-82688: Share Built-in Engine Capability Table Between Compiler and Setup Scripts

**Date:** 2026-12-01
**Status:** Draft
**Deciders:** rabeckett (PR author)
**Pull Request:** [#82688](https://github.com/github/gh-aw/pull/82688)
**Related Issue:** [#82666](https://github.com/github/gh-aw/issues/82666)

## Context

The built-in engines (`copilot`, `claude`, `codex`, `pi`) have automatic model selection and routing constraints: the AWF API endpoints each engine can drive, the reasoning efforts it accepts, candidate model families (for example Claude's `claude-*`), version-gated effort minimums (Pi's `max` requires 1.3.0), and effort spellings (Pi writes `none` as `off`).

Before this PR, these facts lived in two places:

- The Go compiler, in `pkg/workflow/model_routing_endpoints.go`.
- The JavaScript setup scripts, in `actions/setup/js/awf_model_routing.cjs`, `pi_runtime.cjs`, and `engine_subagent_models.cjs`.

Each side kept its own copy, and cross-language tests were the only guard against drift. Adding an engine or effort meant editing both sides. The Pi rule that versions before 1.3 cannot use `max` was written once in Go and once in JavaScript.

Forces:

- Emitted `apiProxy.routing` constraints and `POST /select-model` requests must not change for existing workflows.
- Some narrowing depends on workflow or launch inputs that static data cannot express: Copilot SDK on native Anthropic, a configured Copilot CLI wire API, and Pi's static `engine.config.model.api`.
- The setup scripts compute constraints at runtime (`getAWFSelectorConstraints`, effort mapping), so they need the values even when no compile step runs.
- The repo already syncs `pkg/workflow/data/model_aliases.json` into `actions/setup/js/` at build time, which gives a precedent for shipping compiler data to the setup action.

## Decision

Add one data file, `pkg/workflow/data/model_routing_engines.json`, as the source of truth for built-in engine capabilities. It holds top-level `reasoning_efforts` and `endpoints`, plus per-engine `endpoints`, `allow_endpoint_override`, optional `candidate_models`, `supported_efforts`, optional `effort_min_versions`, and optional `effort_map`.

1. **Compiler.** Go embeds the file with `//go:embed` and loads it once through `loadModelRoutingEngines()`. `modelRoutingEngineEndpointsForWorkflow` and `modelRoutingEngineSupportedEffortsForWorkflow` read from the table.
2. **Setup action.** `make build` runs `sync-model-routing-engines`, which copies the file to `actions/setup/js/model_routing_engines.json` alongside `sync-model-aliases`. `awf_model_routing.cjs` requires the copy and builds frozen per-engine policies from it.
3. **Narrowing stays in code.** Workflow- and runtime-dependent rules (Copilot SDK on native Anthropic, the Copilot CLI wire API, Pi's configured `model.api`, and Pi version checks) apply on top of table values.
4. **Tests enforce the contract.** `TestModelRoutingEnginesTable` checks schema invariants. `TestBundledModelRoutingEnginesMatchSetupAction` and the JavaScript identity test check that the synced copy is byte-identical to the source.

## Alternatives Considered

1. **Keep separate Go and JavaScript tables and rely on cross-language tests.** This is the status quo and the smallest change. Every new engine or effort still needs edits in two languages, and tests only detect drift after it happens. Rejected because the goal is one place for these facts.
2. **Generate a JavaScript module from the Go source at build time.** This would avoid a copied JSON file and give the JavaScript side typed constants. Rejected because it adds a new code-generation step, while the repo already has a sync-and-copy pattern for `model_aliases.json` and the JSON file needs no transform for Go's `embed`.
3. **Resolve all constraints at compile time and pass them to the setup scripts through the workflow config.** This would keep the table Go-only. Rejected because `getAWFSelectorConstraints` and effort mapping run in JavaScript at launch, using runtime inputs such as the wire API and Pi's model API, so the setup scripts need the capability values regardless.

## Consequences

**Positive**

- One place to change endpoints, efforts, candidate model families, version gates, and effort spellings. Adding an engine or effort becomes a data edit plus tests.
- The compiler and setup scripts read the same values, so the Pi `max` rule is no longer written twice.
- Existing workflows should see no change in emitted `apiProxy.routing` constraints or `POST /select-model` requests. The PR body reports zero lock-file drift from `./scripts/check-workflow-drift.sh`.

**Negative**

- The setup action carries a committed copy (`actions/setup/js/model_routing_engines.json`) that must be refreshed with `make build` or `make sync-model-routing-engines`. Tests catch drift, but the copy can be stale until they run.
- The table does not capture every rule. Workflow- and runtime-specific narrowing remains in Go and JavaScript, so some logic still exists in both languages.
- Version comparison is still implemented separately in Go (`versionAtLeast`) and JavaScript (`verifyPiVersion`). The minimum version values are now table-driven, but both sides must agree on comparison semantics.

---

*Draft generated from PR #82688 evidence (PR body, diff, and linked issue #82666). The PR author should review and complete it before merge.*
