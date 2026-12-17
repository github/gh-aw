---
title: Migrating to GenAI Semantic Conventions
description: How to update OpenTelemetry dashboards, alerts, and queries now that gh-aw emits the current GenAI semantic conventions by default.
sidebar:
  order: 297
---

gh-aw now exports built-in OpenTelemetry telemetry using the current [GenAI semantic conventions](https://opentelemetry.io/docs/specs/semconv/gen-ai/) by default. Earlier releases emitted the current shape only when a workflow set `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_v1`. This guide shows how to find queries that depend on the earlier shape, keep them working during the move, and update them.

The change reaches a workflow when you upgrade gh-aw and recompile it, because compiled workflows pin the gh-aw setup action version. To keep the earlier shape from the first run on the new version, add the fallback below in the same recompile.

## What changes

The built-in agent span changes shape, and several compatibility names are no longer emitted:

| Earlier default | Current default |
| --- | --- |
| Agent span `gh-aw.<job>.agent`, kind `CLIENT` | `invoke_agent <workflow>`, kind `INTERNAL` |
| Agent span is a child of the conclusion span | Agent span is a sibling of the conclusion span |
| `gen_ai.operation.name` = `chat` | `gen_ai.operation.name` = `invoke_agent` |
| Successful spans have status `OK` | Successful spans have status `UNSET` |
| `gen_ai.usage.input_tokens` keeps the source's meaning | `gen_ai.usage.input_tokens` includes cache-read and cache-write tokens once when that total is known; otherwise it is omitted |
| `gen_ai.system` | `gen_ai.provider.name` (some values differ, for example `github_models` → `github`) |
| `gen_ai.workflow.name` | `gen_ai.agent.name` |
| `gen_ai.usage.cache_creation.input_tokens` | `gen_ai.usage.cache_write.input_tokens` |
| `gen_ai.usage.total_tokens` | No replacement; add the token components you need |
| `gen_ai.client.token.usage` metric with `gen_ai.token.type` | `gen_ai.client.inference.usage.*` counters |
| `deployment.environment` resource attribute | `deployment.environment.name` |

`gh-aw.*` attributes, `gh_aw.*` metrics, and the other built-in span names are unchanged. The specification's [GenAI migration map](https://github.com/github/gh-aw/blob/main/specs/otel-observability-spec.md#671-deprecated-and-superseded-genai-notation-informative) lists every replacement in detail.

## Find affected queries

Search your dashboards, alerts, saved queries, and cost reports for any of these:

- span names matching `gh-aw.*.agent`, or filters on span kind `CLIENT`
- `gen_ai.operation.name == "chat"`
- `gen_ai.system`, `gen_ai.workflow.name`, `gen_ai.usage.total_tokens`, or `gen_ai.usage.cache_creation.input_tokens`
- the `gen_ai.client.token.usage` metric
- joins that find the agent span as a child of the conclusion span
- success checks that require status `OK`
- cost calculations that add cache tokens to `gen_ai.usage.input_tokens`

If none match, no action is needed.

## Keep the earlier shape while you migrate

To keep the earlier output until your queries are updated, set `OTEL_SEMCONV_STABILITY_OPT_IN` to `gen_ai_compat` in the workflow's `env:`:

```aw wrap
---
on: workflow_dispatch
env:
  OTEL_SEMCONV_STABILITY_OPT_IN: gen_ai_compat
---
```

`gen_ai_compat` restores the earlier default export exactly. It wins over other GenAI values in the comma-separated list, so `gen_ai_v1, gen_ai_compat` also selects the earlier shape. Workflows that already set `gen_ai_v1` see no change and can remove that setting. Previously, `gen_ai_latest_experimental` alone selected the earlier shape; migrate those queries or set `gen_ai_compat` to keep that output.

## Update queries

Update each affected query to use the current names. For example, a filter that selected agent spans by name:

```text
name startswith "gh-aw." and name endswith ".agent"
```

becomes:

```text
name startswith "invoke_agent"
```

or, more robustly, `gen_ai.operation.name == "invoke_agent"`.

Exports from before and after the change stay in your backend side by side. Until older data ages out, queries over long time ranges should match either shape, and should pick one name per record rather than adding the earlier and current values together. Input-token totals need particular care: current `gen_ai.usage.input_tokens` already includes cache tokens, so don't add cache counts to it again.

## Remove the fallback

When your queries handle the current shape, remove `OTEL_SEMCONV_STABILITY_OPT_IN: gen_ai_compat` from each workflow. `gen_ai_compat` is deprecated: it remains supported in this major version, but a later major release can remove it. The current GenAI conventions are still experimental upstream, so later gh-aw releases may change this output again when those conventions change.

## Related documentation

- [OpenTelemetry](/gh-aw/reference/open-telemetry/)
- [OpenTelemetry attribute reference](/gh-aw/reference/open-telemetry-attributes/)
