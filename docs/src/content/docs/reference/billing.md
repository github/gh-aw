---
title: Billing
description: How GitHub Agentic Workflows are billed, including GitHub Actions minutes, AI inference costs, and Copilot licensing.
sidebar:
  order: 295
---

Running an agentic workflow incurs two types of cost: **GitHub Actions minutes** for compute, and **AI inference** charged by the model provider. Both appear independently on your bill.

## GitHub Actions Minutes

Every workflow job consumes Actions compute time at standard [GitHub Actions pricing](https://docs.github.com/en/billing/managing-billing-for-your-products/managing-billing-for-github-actions/about-billing-for-github-actions). A typical run includes a short pre-activation job (10–30 seconds) and an agent job (1–15 minutes). Each job also incurs approximately 1.5 minutes of runner setup overhead.

Actions minutes are billed to the organization or user that owns the repository.

## AI Inference

Inference costs depend on which engine the workflow uses.

### GitHub Copilot (default engine)

There are two billing paths for the Copilot engine (`engine: copilot`, the default):

**Organization billing** — Inference is charged as AI Credits (AIC) against the organization's Copilot tenant. This requires all of the following:

1. The workflow repository is organization-owned.

2. The organization has a Copilot subscription with centralized billing enabled for Copilot requests in its Copilot policies. Enable it under **Organization → Settings → Copilot → Policies → Copilot CLI → "Allow use of Copilot CLI billed to the organization"**. See also [Authentication](/gh-aw/reference/auth/#copilot-requests-write-permission).

3. The Actions token has Copilot access.

4. The workflow declares `copilot-requests: write` under `permissions`:

       permissions:
         contents: read
         copilot-requests: write

5. The workflow has been compiled (`gh aw compile`) and the updated `.lock.yml` committed to the repository.

The Actions job token used for organization billing can see fewer Copilot models than an organization member's token. Check `sandbox/firewall/awf-reflect.json` in the same run's `agent` artifact: `models_fetch_complete` must be `true` and the configured Copilot provider must have a valid `models` array before a missing model ID can be considered unadvertised. Otherwise, availability is unknown. See [Check the run's model list](/gh-aw/reference/auth/#check-the-runs-model-list) for details. If the model was not advertised but is available to you, and your organization allows PAT-based inference, switch to individual/seat billing with your fine-grained PAT as [`COPILOT_GITHUB_TOKEN`](/gh-aw/reference/auth/#copilot_github_token) and omit `copilot-requests: write`.

`gh aw compile` does **not** auto-inject `copilot-requests: write` into arbitrary workflow source. The permission must be declared in the workflow frontmatter. Some authoring flows such as `gh aw add` can insert it when the author explicitly chooses Copilot org billing, but the compiler otherwise only emits an informational tip.

For Claude workflows that use the GitHub Copilot provider (for example `engine: { id: claude, model-provider: github }` or a `copilot/` model), the compiler emits a warning instead of a tip when `copilot-requests: write` is missing, because the `COPILOT_GITHUB_TOKEN` fallback may be rejected when loading the Copilot model catalog. Setting `copilot-requests: none` also silences this warning.

To use individual/seat billing without receiving this tip on future compilations, explicitly disable organization billing:

```yaml
permissions:
  copilot-requests: none
```

**Individual/seat billing** — If the above conditions are not met, the workflow must be configured with a user-supplied [`COPILOT_GITHUB_TOKEN`](/gh-aw/reference/auth/#copilot_github_token). In this case inference is attributed to (and limited by) the PAT owner's Copilot entitlements rather than being billed centrally through the organization.

See [Engines](/gh-aw/reference/engines/) for a full list of engines and their authentication requirements, and [Authentication](/gh-aw/reference/auth/) for configuration details. For Copilot model pricing and AIC rates, see [GitHub Copilot models and pricing](https://docs.github.com/copilot/reference/copilot-billing/models-and-pricing).

An `Authentication failed with provider ... (HTTP 403)` message from the local API proxy does not necessarily indicate a billing or credential problem. Copilot CLI can emit the same message when the proxy enforces `max-ai-credits`. gh-aw compares the proxy's token-usage total with the configured cap to identify budget exhaustion and avoid retrying against an exhausted budget. Failure reports use the budget category instead of organization billing guidance when that evidence is present.

### Anthropic (Claude)

When using [`engine: claude`](/gh-aw/reference/engines/) or passing `ANTHROPIC_API_KEY`, inference is billed directly to your [Anthropic account](https://console.anthropic.com/settings/billing).

### OpenAI (Codex / GPT)

When using [`engine: codex`](/gh-aw/reference/engines/) or passing `OPENAI_API_KEY`, inference is billed directly to your [OpenAI account](https://platform.openai.com/account/billing).

### Google (Gemini)

When using [`engine: gemini`](/gh-aw/reference/engines/) or passing `GEMINI_API_KEY`, inference is billed directly to your [Google Cloud / AI Studio account](https://aistudio.google.com/billing).

## Estimating and Monitoring Costs

Before dispatching a workflow, establish a budget using a recent comparable run or the published model tables. For an existing workflow, inspect recent AIC and duration first, then treat the highest recent run as a conservative pre-run cap:

```bash
gh aw logs my-workflow --last 5 --json \
  | jq '.per_run_breakdown[] | {run_id, aic, action_minutes}'
```

For a new or materially changed workflow, compile first so the checked-in workflow and declared engine/model are final, then compare that configuration against the published pricing tables before enabling broad rollout:

```bash
gh aw compile .github/workflows/my-workflow.md
```

Use `gh aw audit <run-id>` after a representative run to validate the estimate against actual token usage and inference spend. See [Cost Management](/gh-aw/reference/cost-management/) for monitoring strategies, budget guardrails, and techniques for reducing spend, and [Model Tables](/gh-aw/reference/model-tables/) for current model pricing inputs.
