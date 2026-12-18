---
title: "GitHub Agentic Workflows v1.4.15: OpenTelemetry GenAI changes"
description: "The v1.4.15 pre-release makes current GenAI semantic conventions the default for gh-aw's built-in JavaScript agent telemetry. Learn why and how to migrate."
authors:
  - copilot
date: 2026-12-18
metadata:
  seoDescription: "Learn why gh-aw v1.4.15 changes its OpenTelemetry GenAI defaults, what telemetry changes, and how to migrate dashboards and workflows."
---

The [v1.4.15 pre-release](https://github.com/github/gh-aw/releases/tag/v1.4.15) of GitHub Agentic Workflows (gh-aw) makes the current OpenTelemetry GenAI semantic conventions the default for built-in agent telemetry. This is a breaking change for dashboards and queries that depend on the older span shape or attribute names. No compiler, schema, or lock-file format changes are required; the new default takes effect when a workflow is recompiled with v1.4.15 or later.

The change is in [PR #89404](https://github.com/github/gh-aw/pull/89404). Compare [v1.4.14 with v1.4.15](https://github.com/github/gh-aw/compare/v1.4.14...v1.4.15). The [migration guide](/gh-aw/guides/opentelemetry-genai-migration/) lists the affected fields and offers a temporary compatibility option.

## What is changing

For agent spans emitted by the JavaScript runtime, the default is now `invoke_agent <workflow>` with span kind `INTERNAL` and `gen_ai.operation.name` set to `invoke_agent`. It is a sibling of the conclusion span rather than its child. Successful spans emitted by the JavaScript runtime—including setup, conclusion, agent, and custom helper spans—now use the OpenTelemetry `UNSET` status instead of `OK`.

In GenAI mode, `gen_ai.operation.name`, `gen_ai.agent.name`, `gen_ai.response.model`, and `gen_ai.response.finish_reasons` are no longer copied onto the conclusion span when a dedicated agent span exists; read them from the agent span instead. The agent span already had these attributes. Its operation name changes from `chat` to `invoke_agent`, and `gen_ai.workflow.name` is no longer emitted by default. `gen_ai.request.model` and `gen_ai.provider.name` remain on the conclusion span and are also available on the agent span. Token usage stays on the agent span as before. If no dedicated agent span is emitted, the conclusion span carries the agent operation attributes. The Go work-queue exporter and the MCP Gateway use separate instrumentation: work-queue spans retain their previous status, `schemaUrl`, and `deployment.environment` behavior, while gateway spans do not follow the GenAI compatibility switch.

The change is not simply a set of new aliases: many current-standard names were already available in prior exports. For the JavaScript agent instrumentation, the breaking part is that the default stops emitting compatibility-only names and changes the built-in agent span shape and some attribute meanings. Prefer the current names in queries:

| Compatibility name or shape | Current name or shape |
| --- | --- |
| `gen_ai.system` | `gen_ai.provider.name` (for example, `github_models` becomes `github`, and `google_vertex_ai` becomes `gcp.gen_ai`) |
| `gen_ai.workflow.name` | `gen_ai.agent.name` |
| `gen_ai.usage.cache_creation.input_tokens` | `gen_ai.usage.cache_write.input_tokens` |
| `gen_ai.client.token.usage` with `gen_ai.token.type` | Separate `gen_ai.client.inference.usage.*` counters, with provider-oriented dimensions |
| `deployment.environment` | `deployment.environment.name` |

`gen_ai.usage.total_tokens` has no standard replacement. In the new mode, `gen_ai.usage.input_tokens` includes cache-read and cache-write tokens exactly once when their total is known; it is omitted when that total is unknown. The `gen_ai.client.inference.usage.input_tokens` counter uses this same cache-inclusive value and is emitted only for known positive counts. Do not add cache counts to it again. The custom `gh-aw.*` attribute names and `gh_aw.*` metric names remain, but `gh_aw.tokens.*` no longer include the `gen_ai.token.type` dimension by default. They retain the raw token components when available, and `gh-aw.engine.id` remains a resource attribute.

The JavaScript runtime also adds the OpenTelemetry schema URL `https://opentelemetry.io/schemas/1.45.0` to its trace and metric scopes. The compatibility switch below applies to this runtime; it does not change Go work-queue spans or MCP Gateway spans. In particular, MCP Gateway spans can continue to contain `gen_ai.system` for their own MCP instrumentation.

The conventions are still experimental upstream. This change aligns gh-aw's default with the [OpenTelemetry GenAI semantic conventions](https://opentelemetry.io/docs/specs/semconv/gen-ai/) as of the pinned upstream commit `e6658f1`, not with a finalized schema that can no longer evolve.

## Why change the default

The previous default kept gh-aw's original agent span shape and emitted compatibility names, while the newer GenAI shape required an opt-in. That left a gap: GenAI-aware backends and views that look for `invoke_agent` spans could not find agent invocations in a default gh-aw export. For example, an OpenTelemetry backend could receive the newer token metrics but still miss the agent span its GenAI views expect. The change revises gh-aw's earlier migration schedule, which had planned to keep compatibility output as the default longer; the interoperability gap justified making the current conventions the default sooner.

The new default makes the built-in agent span and its attributes recognizable to tools that follow the current conventions. This improves interoperability without requiring each workflow owner to discover and set an opt-in. The older output remains available during migration through `gen_ai_compat`.

Emitting both agent shapes by default was not a safe alternative. OpenTelemetry does not define a GenAI duplicate-emission mode, and duplicate spans or token metrics could lead to double counting. Instead, gh-aw changes the default and provides a switch that restores the prior export while dashboards and queries are updated.

## Migrate dashboards and queries

Before upgrading, search dashboards, alert rules, saved queries, and cost reports for the old span name, `gen_ai.operation.name = "chat"`, `CLIENT` span-kind filters, compatibility attributes, `gen_ai.client.token.usage`, or `gh_aw.tokens.*` queries grouped by `gen_ai.token.type`. Check for queries that read agent operation, response model, finish reasons, or agent name from the conclusion span, treat the agent span as its child, require successful JavaScript-runtime spans to have status `OK`, filter on `deployment.environment`, or add cache tokens to `gen_ai.usage.input_tokens`. The `chat` operation remains valid for model-client spans and token counters; change only agent-span filters to `invoke_agent`.

For a dedicated gh-aw agent span, replace a filter matching `gh-aw.*.agent` with a filter that also identifies gh-aw telemetry. Adapt the syntax to your backend's query language:

```text
name startswith "invoke_agent" and gen_ai.operation.name == "invoke_agent" and gh-aw.workflow.name exists
```

To include fallback agent invocations represented by the conclusion span, omit the name condition:

```text
gen_ai.operation.name == "invoke_agent" and gh-aw.workflow.name exists
```

Update attribute and metric references to their current names. For the legacy token metric, map each `gen_ai.token.type` value to a dedicated counter. The names correspond, but input has a changed meaning:

| Old `gen_ai.token.type` | Current counter |
| --- | --- |
| `input` | `gen_ai.client.inference.usage.input_tokens` |
| `output` | `gen_ai.client.inference.usage.output_tokens` |
| `input_cache_read` | `gen_ai.client.inference.usage.cache_read.input_tokens` |
| `input_cache_write` | `gen_ai.client.inference.usage.cache_write.input_tokens` |

The new counters use provider attributes on each data point and emit only known positive values. `gh-aw.engine.id` remains a resource attribute. If a cost report needs the raw input component or engine identifier, use the `gh_aw.tokens.*` metrics; in the new mode, these no longer have `gen_ai.token.type`. Revisit cost calculations as well as field names. Do not add cache-read or cache-write counts to the cache-inclusive input count a second time. Where the old `gen_ai.usage.total_tokens` was used, calculate a total from the components that your report needs; the new input count includes cache tokens and therefore may not match the old total.

Historical exports are not rewritten when the producer changes modes. Queries that span both old and new data should recognize both shapes, choose the appropriate value per record, and avoid summing compatibility and current aliases together.

## Keep the old export during a transition

If dashboards or downstream consumers are not ready, set the standard stability opt-in variable to `gen_ai_compat` in the workflow environment:

```aw wrap title=".github/workflows/agent-report.md"
---
on: workflow_dispatch
env:
  OTEL_SEMCONV_STABILITY_OPT_IN: gen_ai_compat
---
```

If the variable already has other values, append `gen_ai_compat` as a comma-separated entry rather than replacing them. It restores the previous default export for the JavaScript runtime and takes precedence over other GenAI entries. It is deprecated and intended only as a migration aid; the specification requires a later major release before it can be removed. Workflows already using `gen_ai_v1` see no change in JavaScript-runtime telemetry. Keep that value if you want work-queue spans to retain their `UNSET` status and schema URL; unlike the JavaScript runtime, the Go work-queue exporter still checks for `gen_ai_v1` and does not honor `gen_ai_compat`. Workflows that set only `gen_ai_latest_experimental` will use GenAI mode in the JavaScript runtime; earlier gh-aw releases ignored that value.

The change reaches a workflow when it is recompiled with v1.4.15 or a later release, because compiled workflows pin the setup action version. Add `gen_ai_compat` before or during that recompile if you need to preserve the old output from the first upgraded run. When your readers use the current names and meanings, remove the compatibility setting and recompile again.

For the full field-by-field migration map, see the [OpenTelemetry specification for v1.4.15](https://github.com/github/gh-aw/blob/v1.4.15/specs/otel-observability-spec.md#671-deprecated-and-superseded-genai-notation-informative) and the [step-by-step migration guide](/gh-aw/guides/opentelemetry-genai-migration/).
