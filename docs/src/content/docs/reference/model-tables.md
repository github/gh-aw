---
title: Model Aliases
description: Reference tables for the built-in model alias map used by GitHub Agentic Workflows.
sidebar:
  order: 297
---

This page lists the built-in model aliases used by GitHub Agentic Workflows.

Copilot catalogs can differ by organization and lag Copilot seats; an exact ID missing from a complete live catalog is not offered to this workflow, so prefer `opus` or `sonnet` aliases. Run `gh aw audit <run-url> --models` for detailed model information from that run; see [workflow-specific catalog availability](/gh-aw/reference/engines/#model-aliases).

## Model Aliases

Model aliases let you write `engine: copilot` with a human-friendly model name such as `sonnet` or `mini`, and gh-aw resolves it to the best available concrete model when the workflow runs, before the engine starts. Each alias holds an ordered list of patterns; the first pattern that matches an available model wins.

Wildcard patterns only match models the firewall lets gh-aw choose automatically. They skip models the provider says can't run an agent, such as an evaluation model that only serves `/v1/decisions` or a model disabled in the Copilot model picker. Exact model names, and alias entries without `*` such as `evals`, still resolve as written.

For details on the alias syntax, fallback resolution algorithm, and how to define your own aliases in workflow frontmatter, see the [Model Alias Format Specification](/gh-aw/specs/model-alias-specification/).

`router` and `router/*` are reserved and are not aliases. `model: router`, `router/economy`, `router/balanced`, and `router/robust` choose [model routing](/gh-aw/reference/model-routing/) for the main agent; they can't be defined in `models:` or used in `models.allowed`, `models.blocked`, or `fallback-models`.

Authored main-agent `model: auto` and `model: copilot/auto` are deprecated in favor of `model: router`. On eligible workflows with AWF v0.29.21 or newer, they route as `model: router` (and fall back deterministically to the highest-tier compatible model, such as picking `gpt-5.3-codex` over `gpt-5-nano`, when no router-known model is available). On sandboxed built-in engines running non-routed (`model-routing: false`, `engine.fallback-models`, or rolled-back runs) with AWF v0.29.22 or newer, omitted `model` and unshadowed `auto` also use AWF's coding-tier selector (`POST /select-model`) rather than the legacy `auto -> large` wildcard chain. Run `gh aw fix --write` to migrate eligible routed workflows; for non-routed workflows, omit `model` (with `model-routing: false`, setting `engine.model-provider: github` on Claude or Codex if migrating from `copilot/auto` to keep GitHub Copilot inference) or pin an explicit model or alias. The built-in `auto` alias below remains for unsandboxed runs, older AWF pins, unsupported providers, sub-agents, threat detection, and evals, and a workflow's own `models.auto` alias is left untouched.

### Vendor Aliases

Vendor aliases map a short name to one or more provider-scoped glob patterns. The Copilot gateway is always tried first.

| Alias | Fallback patterns (tried in order) |
|-------|-------------------------------------|
| `sonnet` | `copilot/*sonnet*`, `anthropic/*sonnet*` |
| `sonnet-6x` | `copilot/*sonnet-4.5*`, `copilot/*sonnet-4.6*`, `copilot/*sonnet-5*`, `copilot/*sonnet-4-5-*`, `anthropic/*sonnet-4-5-*`, `copilot/*sonnet-4-6*`, `anthropic/*sonnet-4-6*`, `anthropic/*sonnet-5*` |
| `haiku` | `copilot/*haiku*`, `anthropic/*haiku*` |
| `opus` | `copilot/*opus*`, `anthropic/*opus*` |
| `gpt-5` | `copilot/gpt-5*`, `openai/gpt-5*` |
| `gpt-5.5` | `copilot/gpt-5.5*`, `openai/gpt-5.5*` |
| `gpt-5.6` | `copilot/gpt-5.6*`, `openai/gpt-5.6*` |
| `gpt-6` | `copilot/gpt-6*`, `openai/gpt-6*` |
| `gpt-5.4` | `copilot/gpt-5.4*`, `openai/gpt-5.4*` |
| `gpt-5.3` | `copilot/gpt-5.3*`, `openai/gpt-5.3*` |
| `gpt-5.2` | `copilot/gpt-5.2*`, `openai/gpt-5.2*` |
| `gpt-5.1` | `copilot/gpt-5.1*`, `openai/gpt-5.1*` |
| `gpt-5-mini` | `copilot/gpt-5*mini*`, `openai/gpt-5*mini*` |
| `gpt-5-nano` | `copilot/gpt-5*nano*`, `openai/gpt-5*nano*` |
| `gpt-5-codex` | `copilot/gpt-5*codex*`, `openai/gpt-5*codex*` |
| `coding` | `copilot/gpt-5*codex*`, `openai/gpt-5*codex*`, `gpt-5-codex`, `kimi` |
| `mai-code` | `copilot/MAI-Code*`, `copilot/mai-code*`, `openai/MAI-Code*` |
| `kimi` | `copilot/kimi*`, `openai/kimi*` |
| `kiwi` | `copilot/kiwi*`, `openai/kiwi*` |
| `raptor-mini` | `copilot/raptor*`, `openai/raptor*` |
| `gpt-5-pro` | `copilot/gpt-5*pro*`, `openai/gpt-5*pro*` |
| `reasoning` | `copilot/o1*`, `copilot/o3*`, `copilot/o4*`, `openai/o1*`, `openai/o3*`, `openai/o4*` |
| `gemini-flash` | `copilot/gemini-*flash*`, `google/gemini-*flash*`, `gemini/gemini-*flash*` |
| `gemini-omni` | `copilot/gemini-omni*`, `google/gemini-omni*`, `gemini/gemini-omni*` |
| `gemini-flash-lite` | `copilot/gemini-*flash*lite*`, `google/gemini-*flash*lite*`, `gemini/gemini-*flash*lite*` |
| `gemini-pro` | `copilot/gemini-*pro*`, `google/gemini-*pro*`, `gemini/gemini-*pro*` |
| `vision` | `copilot/gemini-*image*`, `google/gemini-*image*`, `gemini/gemini-*image*`, `copilot/gemini-*flash*`, `google/gemini-*flash*`, `gemini/gemini-*flash*` |
| `image-generation` | `copilot/gpt-image*`, `openai/gpt-image*`, `openai/chatgpt-image*`, `copilot/gemini-*image*`, `google/gemini-*image*`, `gemini/gemini-*image*`, `google/imagen*` |
| `gemma` | `copilot/gemma*`, `google/gemma*`, `gemini/gemma*` |
| `deep-research` | `copilot/deep-research*`, `copilot/o3-deep-research*`, `copilot/o4-mini-deep-research*`, `google/deep-research*`, `gemini/deep-research*`, `openai/o3-deep-research*`, `openai/o4-mini-deep-research*` |
| `detection` | `small`, `copilot/gpt-*-luna`, `openai/gpt-*-luna`, `small-agent`, `agent` |
| `evals` | `copilot/gpt-6-luna-decisions` |
| `fable` | `copilot/*fable*`, `anthropic/*fable*` |
| `auto` | `copilot/auto`, `large` |
| `any` | `copilot/*`, `anthropic/*`, `openai/*`, `google/*`, `gemini/*` |
| `gemini-3-pro` | `copilot/gemini-3*pro*`, `google/gemini-3*pro*`, `google/nano-banana*`, `gemini/gemini-3*pro*` |
| `gemini-3-flash` | `copilot/gemini-3*flash*`, `google/gemini-3*flash*`, `gemini/gemini-3*flash*` |
| `gemini-3.1-pro` | `copilot/gemini-3.1*pro*`, `google/gemini-3.1*pro*`, `gemini/gemini-3.1*pro*` |
| `gemini-3.1-flash` | `copilot/gemini-3.1*flash*`, `google/gemini-3.1*flash*`, `gemini/gemini-3.1*flash*` |
| `gemini-3.5-flash` | `copilot/gemini-3.5*flash*`, `google/gemini-3.5*flash*`, `gemini/gemini-3.5*flash*` |
| `gemini-3.6-flash` | `copilot/gemini-3.6*flash*`, `google/gemini-3.6*flash*`, `gemini/gemini-3.6*flash*` |
| `gemini-3.7-flash` | `copilot/gemini-3.7*flash*`, `google/gemini-3.7*flash*`, `gemini/gemini-3.7*flash*` |
| `gemini-3.8-flash` | `copilot/gemini-3.8*flash*`, `google/gemini-3.8*flash*`, `gemini/gemini-3.8*flash*` |
| `antigravity` | `copilot/antigravity*`, `google/antigravity*`, `gemini/antigravity*` |
| `nano-banana` | `copilot/nano-banana*`, `google/nano-banana*`, `gemini/nano-banana*` |
| `computer-use` | `copilot/*computer-use*`, `google/*computer-use*`, `gemini/*computer-use*`, `openai/*computer-use*` |
| `robotics` | `copilot/*robotics*`, `google/*robotics*`, `gemini/*robotics*` |
| `veo` | `google/veo*`, `gemini/veo*` |
| `lyria` | `google/lyria*`, `gemini/lyria*`, `copilot/lyria*` |
| `grok` | `copilot/*grok*`, `openai/*grok*` |

### Meta-Aliases

Meta-aliases reference other aliases by name. They are resolved recursively until a concrete pattern is reached.

For direct, unshadowed size choices on eligible main agents and inline sub-agents, [model routing](/gh-aw/reference/model-routing/#choose-a-routing-level) takes precedence over the fallback chains below: `small` favors economy, `medium` balanced, and `large` robust. Use `medium` to avoid opting into robust routing when moving from the previous `large` alias.

| Meta-alias | Expands to |
|------------|------------|
| `opusplan` | `opus?effort=high` |
| `small` | `mini` |
| `medium` | `sonnet` → `gpt-6` → `gpt-5-pro` → `gpt-5` → `gemini-pro` |
| `mini` | `haiku` → `gpt-5-mini` → `gpt-5-nano` → `gemini-flash-lite` |
| `large` | `sonnet` → `gpt-6` → `gpt-5-pro` → `gpt-5` → `gemini-pro` |
| `agent` | `sonnet-6x` → `gpt-6` → `gpt-5.4` → `gpt-5.5` → `gpt-5.6` → `gpt-5.3` → `gemini-pro` → `any` |
| `small-agent` | `haiku` → `gpt-5-mini` → `gemini-flash` |
| `copilot` | `agent` |
| `claude` | `agent` |
| `codex` | `agent` |
| `gemini` | `agent` |
| `summarization` | `haiku` → `gpt-5-mini` → `gemini-flash-lite` → `mini` |
