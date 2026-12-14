# ADR-87398: Route Unshadowed `model: auto` Sub-Agents Through the AWF Router

**Date**: 2026-12-11\
**Status**: Accepted\
**Deciders**: rabeckett (PR author)\
**Related**: [Issue #87384](https://github.com/github/gh-aw/issues/87384), [PR #87398](https://github.com/github/gh-aw/pull/87398)

## Context

On eligible workflows, the main agent's built-in `model: auto` already uses router rankings first and falls back to coding tiers. Sub-agents using `auto` previously skipped the router and used tiers directly, even though inline `model: router` sub-agents could already use the rankings. The same setting should express the same preference without requiring authors to change existing workflows.

## Decision

- Eligible inline sub-agents using unshadowed `auto` reuse the explicit `router` staging path. This includes matching provider-qualified values and preserves effort overrides. Host staging prioritizes explicit router roles; only compiler-admitted automatic roles can fill the remaining slots in filename order. Automatic prompts that are empty or exceed the remaining payload capacity after activation are skipped. If no automatic prompts remain, AWF starts without their staging file and retains main-agent routing only if it was independently configured.
- The launch-time selector asks for the `auto` objective when AWF advertises router-backed selection, sending a role only when its name is valid. Repository-tracked sub-agents use that selection path when the router is already active; they do not activate it. Claude repository agents remain warned and skipped.
- Explicit `model-routing: false`, a direct `models.auto` override, and workflows that cannot activate routing preserve the existing tier or compatibility behavior. Overriding `models.large` alone does not shadow `auto`. When explicit router roles keep the sidecar active despite `model-routing: false`, the runtime opt-out still prevents automatic roles from using router rankings.
- Static role classification stays on the trusted startup path. The launch-time selection endpoint remains read-only and makes no LLM calls.

## Alternatives Considered

- **Keep sub-agent `auto` tier-only.** This avoids changing existing model choices, but leaves authors with different meanings of `auto` for main agents and sub-agents.
- **Require an explicit `router` value.** This makes adoption voluntary, but requires users to update workflows to get the same automatic selection they already get for the main agent.
- **Publish a separate allowlist for staged `auto` roles.** This would distinguish overflow roles at runtime, but adds a compiler-to-runtime contract. An unstaged role can instead use the same neutral-conversation lookup as repository-tracked roles when the router is already active.

## Consequences

- Eligible workflows can choose different sub-agent models without editing their workflow. Authors can retain tier-only automatic selection with `model-routing: false`.
- Invalid or over-cap automatic roles are not staged. An unstaged role can still use neutral router ranking when routing is already active and permitted; without an available router choice, selection falls back to coding tiers.
- Workflows without an active router sidecar do not get a routing opt-out flag or unrelated lockfile changes. No change to AWF, native Gemini wiring, or size aliases is required.

---

*Based on the Design Decision Gate's draft decision summary and finalized on behalf of the PR author.*
