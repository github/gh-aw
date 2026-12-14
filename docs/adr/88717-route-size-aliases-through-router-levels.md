# ADR-88717: Route Size Aliases Through Router Levels for Main Agents and Sub-Agents

**Date:** 2026-12-14
**Status:** Draft
**Deciders:** SivaKesava1 (PR author); pending review
**Pull Request:** #88717
**Related Issue:** #88710 (closed by this PR)

## Context

The built-in size aliases `small` and `large` resolve through hand-maintained name-pattern lists. These lists drift whenever vendors add model lines, and they do not use model-router task classification or routing table refreshes. There is no built-in `medium` alias.

Issue #88710 notes that sub-agent routing and the lightweight-first `economy` fallback now exist, so size aliases can use them. Forces in the current code and PR evidence:

- **Consistency:** `small`, `medium`, and `large` should mean the same tier for main agents and inline sub-agents.
- **Compatibility:** ineligible, opted-out, shadowed, parameterized, unsandboxed, or catalogue-disabled workflows must keep legacy alias resolution. They must not fail compilation.
- **Staging limits:** routed sub-agent roles share a 16-role sidecar cap and AWF role-count and payload limits.
- **Eligibility:** `auto` routing is narrower (GitHub-only, per code comments), so size aliases need their own eligibility check that reuses the sidecar's provider and version gates.

Not verified in this draft: test results, the contents of the `model_aliases.json` changes, and the reference-doc wording.

## Decision

Map unshadowed, unparameterized built-in size aliases to router levels:

| Authored alias | Router value | Mode |
|---|---|---|
| `small` | `router/economy` | `economy` |
| `medium` | `router/balanced` | `balanced` |
| `large` | `router/robust` | `robust` |

Apply the mapping in two places:

- **Main agents:** `applySizeAliasRouting` in `pkg/workflow/model_router_value.go` tentatively routes eligible main models. It validates the choice and restores the authored alias if validation fails. Eligible routing then uses the existing main-agent routing startup contract.
- **Inline sub-agents:** `implicitRoutedInlineSubAgentsWithCache` in `pkg/workflow/model_routing_subagents.go` admits size-alias prompts for startup classification, next to `auto` prompts. Existing `auto` slots are kept first. Size-alias sub-agents fill the remaining slots in filename order. At launch, they resolve through the shared sub-agent selector.

Routing is skipped, and legacy resolution is kept, when any of these is true: `model-routing: false`, `engine.fallback-models` is set, `models.small`/`medium`/`large` is shadowed, the alias carries query parameters (for example `small?effort=low`), or enclaves are enabled.

The authored alias is kept in `CopilotModelRoutingConfig.sizeAlias`. Pi backend resolution and threat-detection inheritance use it after the routed main model is cleared. Detection therefore keeps the legacy alias path.

## Alternatives Considered

1. **Keep static name-pattern builtins and add `medium` as another pattern list.** Rejected. Drift continues, and the aliases still do not use router classification or routing table refreshes.
2. **Extend `auto` routing to cover size aliases.** Rejected. `auto` eligibility is narrower (GitHub-only, per code comments), so most size-alias workflows would stay on legacy resolution.
3. **Require explicit `router/*` values (opt-in only).** Rejected. Most workflows would keep the drifting `small` and `large` patterns, and size names would not share one meaning.
4. **Hard cutover with no legacy path.** Rejected. Opted-out, shadowed, unsandboxed, catalogue-disabled, and older-AWF workflows would break, and some would fail compilation instead of rolling back.

## Consequences

**Positive**

- A size name has one meaning across main agents and sub-agents, and `medium` is now defined.
- Size aliases follow live routing tables and task classification instead of hand-maintained name patterns.
- Ineligible workflows keep legacy behavior through validation and rollback, so compilation does not fail.

**Negative**

- **Cost and behavior shift:** `large` sub-agents move from Sonnet-tier to `router/robust`, which may select Opus-class models. Workflows that want balanced cost must change to `medium`.
- **More compiler and launch complexity:** there are new rollback paths, a staging-slot ordering rule under the 16-role cap, and fallback-chain changes. These add test surface.
- **Large generated diff:** about 380 compiled `.lock.yml` files embed the model catalogue and change with it.
- **Repo workflows need review:** existing workflows such as `smoke-copilot-small`, and `large` sub-agent uses, must be checked for intended behavior.
