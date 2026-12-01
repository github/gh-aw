# ADR-83076: Generate Model-Selection Capabilities from Engine Definitions

**Date:** 2026-12-01
**Status:** Draft
**Deciders:** rabeckett (PR author)
**Pull Request:** [#83076](https://github.com/github/gh-aw/pull/83076)
**Related Issue:** [#83048](https://github.com/github/gh-aw/issues/83048)
**Related ADR:** [ADR-82688](82688-share-built-in-engine-capability-table.md) (partially superseded: source of truth for engine capability data)

## Context

[ADR-82688](82688-share-built-in-engine-capability-table.md) made `pkg/workflow/data/model_routing_engines.json` the hand-maintained source of truth for built-in engine capabilities. The compiler embeds it, and the setup action gets a copy. Changing what an engine can use still meant editing that JSON separately from the engine's own definition in `pkg/workflow/data/engines/` or `.github/workflows/shared/`. Issue #83048 asks for each engine's static model-selection facts to live in its own frontmatter: supported endpoints and whether they can be overridden, candidate model families, supported efforts, version minimums for efforts, effort spelling, and selector provider opt-ins.

Forces:

- Pi's `max` effort requires version 1.3.0, and Pi receives `none` as `off`. Both rules must stay exact.
- Goose's empty effort list means no explicit effort on its existing Copilot selector path. It must not mean unrestricted effort.
- Emitted `apiProxy.routing` constraints and `POST /select-model` requests must not change for existing workflows.
- Existing locks and engine imports without the new keys must keep working. No new workflow options and no version-floor changes are allowed.
- The setup action computes constraints at launch, so it needs the same facts even when no compile step runs.

## Decision

Declare static model-selection capabilities under `engine.options.model-selection` in each engine's YAML frontmatter. The existing `engine.options` map keeps older imports parseable.

1. **Definitions.** Bundled engines (`claude`, `codex`, `copilot`, `pi`) declare their facts in `pkg/workflow/data/engines/`. Repository-maintained engines (`aider`, `crush`, `deepseek-harness`, `goose`, `opencode`) declare them in `.github/workflows/shared/`.
2. **Generator.** `scripts/generate_model_routing_engines` reads the listed definitions and writes `pkg/workflow/data/model_routing_engines.json`. `make sync-model-routing-engines` (run during `make build`) copies that file byte-identically to `actions/setup/js/model_routing_engines.json`.
3. **Consumers.** The compiler and setup action read the generated data keyed by engine ID. Workflow frontmatter cannot override these capabilities.
4. **Generated files are not hand-edited.** Release packaging (`scripts/build-release.sh`) checks that both copies match the definitions before it builds the binaries.
5. **Narrowing stays in code.** Workflow- and runtime-dependent rules (Copilot SDK on native Anthropic, the Copilot CLI wire API, Pi's configured model API) remain in Go and JavaScript and apply on top of the generated values.

## Alternatives Considered

1. **Keep the JSON hand-maintained and have each engine definition reference it.** This reverses the dependency direction. It keeps one file for all capabilities, but a capability change still starts outside the engine's own definition, which is the problem issue #83048 describes. Rejected.
2. **Resolve capabilities at compile time and pass them to the setup action through workflow config.** This would keep the data Go-only. Rejected because the setup scripts compute constraints at launch from runtime inputs (wire API, Pi model API), so they need the capability values regardless. This matches the reasoning in ADR-82688.

## Consequences

**Positive**

- A capability change is made in the engine's own definition. The JSON is regenerated, not edited by hand.
- Pi's `max` version boundary, the `none` to `off` mapping, and Goose's empty effort list are stated next to the engine they describe.
- The compiler and the setup action read the same generated values, so the facts are no longer written twice.
- Existing locks and imports keep working without the new metadata.

**Negative**

- Two byte-identical generated copies must stay in sync. Release packaging checks them, but a local copy can be stale until `make build` runs.
- The generator has a fixed source list. A new engine must be added to `scripts/generate_model_routing_engines/` by hand.
- Metadata hash changes mean lock files that import the migrated definitions must be recompiled. The PR author reports 18 dependent locks were refreshed. This ADR did not re-verify that count.
- Runtime narrowing rules still live in both Go and JavaScript. The table is data-driven only for the static part.

**Not verified in this draft**

- The PR author reports that the focused Go and JavaScript suites, the integration build, and the full local gate passed. This draft does not re-run them.
