---
"gh-aw": major
---

**Breaking change:** OpenTelemetry exports now use the current GenAI semantic conventions by default. The built-in agent span is `invoke_agent <workflow>` (`INTERNAL`, sibling of the conclusion span), `gen_ai.usage.input_tokens` includes cache tokens, and `gen_ai.system`, `gen_ai.workflow.name`, `gen_ai.usage.total_tokens`, `gen_ai.usage.cache_creation.input_tokens`, `deployment.environment` and the `gen_ai.client.token.usage` metric are no longer emitted by default.

To keep the previous shape while migrating dashboards and queries, set `OTEL_SEMCONV_STABILITY_OPT_IN: gen_ai_compat` in workflow `env:`. `gen_ai_v1` and `gen_ai_latest_experimental` are still accepted but no longer required. Earlier releases ignored `gen_ai_latest_experimental`, so workflows that set only that value also change. The new default reaches a workflow when it is recompiled with this release; add `gen_ai_compat` in the same recompile to keep the previous shape. See the "Migrating to GenAI Semantic Conventions" guide for steps.
