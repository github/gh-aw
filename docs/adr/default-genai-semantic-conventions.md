# ADR: Default to GenAI Semantic Conventions

**Date**: 2026-12-14\
**Status**: Proposed\
**Deciders**: sudivate (PR author)\
**Related**: [ADR-80298](./80298-report-byok-provider-in-genai-telemetry.md), [OTel observability spec §6.7](../../specs/otel-observability-spec.md#67-semantic-convention-stability-opt-in)

## Context

Spec version 0.8.0 added `OTEL_SEMCONV_STABILITY_OPT_IN=gen_ai_v1`. Without that value, the runtime kept the shipped GenAI shape: the agent span `gh-aw.<job>.agent` (`CLIENT`, operation `chat`, child of the conclusion span) plus `gen_ai.system`, `gen_ai.workflow.name`, `gen_ai.usage.total_tokens`, `gen_ai.usage.cache_creation.input_tokens` and the `gen_ai.client.token.usage` metric. §6.7 kept that output as the default for three minor releases and six months, followed by a deprecation release.

Because the shape is opt-in, backends that follow OpenTelemetry GenAI conventions, such as Azure Monitor's agent views and queries keyed on `invoke_agent` spans, see no agent spans from default gh-aw exports, even though the metrics already use the current names. The §6.7 schedule's published-release precondition for changing the default is not met: this spec pins semantic-conventions-genai commit `e6658f1`, which has no release tag. This ADR proceeds with the default change in a major release because gh-aw has no long-lived consumers outside workflow telemetry and the previous output remains available through `gen_ai_compat`.

OpenTelemetry recommends that instrumentations not change their default and provides no GenAI `/dup` mode; HTTP used `http`/`http/dup` and changed the default only in a major release. gh-aw has no long-lived consumers outside workflow telemetry, and the legacy output can be restored with a single environment variable, so waiting for the full schedule costs more than it protects. Waiting for an upstream release would not make the output stable either, because GenAI mode already tracks the experimental conventions at a pinned commit and is the shape GenAI-aware backends query today.

## Decision

- Make GenAI mode the runtime default. `isGenAiV1()` returns true unless `OTEL_SEMCONV_STABILITY_OPT_IN` contains `gen_ai_compat`.
- Add `gen_ai_compat` as the opt-out. It restores the pre-0.12.0 default export exactly (T-OT-020) and takes precedence over any other GenAI value in the list. It is deprecated on introduction as a migration aid; removing it requires a later major release, a changeset and a §6.7 amendment.
- Keep accepting `gen_ai_v1` and accept OpenTelemetry's `gen_ai_latest_experimental`; both select GenAI mode and are not required. `gen_ai_v1` users see no change; earlier releases ignored `gen_ai_latest_experimental`, so workflows that set only that value change like the default.
- Release the change as a major (breaking) change and amend spec §6.7 to supersede the version 0.8.0 schedule, including its upstream-release precondition. Record the change as the only exception to the §2.3 additive rule. Compatibility-only names are not removed.
- Keep the switch in the JavaScript runtime only. The compiler does not inject or validate the variable, so no lock files change and no frontmatter field is added.

## Alternatives Considered

- **Follow the §6.7 schedule (deprecate first, flip in 2027).** Keeps the contract, but agent spans stay invisible to GenAI-aware backends for months.
- **Compiler-injected default (`gen_ai_v1` in workflow `env:`).** Adds the variable to every lock file and spreads the default across compiled output; a runtime default needs no compiler change and keeps one source of truth.
- **A frontmatter field such as `observability.otlp.semconv`.** Adds schema surface for a temporary migration switch; the standard environment variable already covers it.
- **A dual-emit (`/dup`) mode.** OpenTelemetry defines none for GenAI, and emitting both agent span shapes would double-count spans and token metrics.

## Consequences

- Default exports use `invoke_agent <workflow>` (`INTERNAL`, sibling of the conclusion span), status `UNSET` on success, cache-inclusive `gen_ai.usage.input_tokens`, and the scope `schemaUrl`. Compatibility-only attributes, `gen_ai.client.token.usage` and `deployment.environment` are no longer emitted by default.
- Dashboards, alerts and cost queries keyed on `gh-aw.*.agent` spans, `gen_ai.system`, `gen_ai.client.token.usage` or the old input-token meaning must migrate (§6.7.1) or set `gen_ai_compat`.
- Workflows that already set `gen_ai_v1` see no change. Workflows that set nothing change when they are recompiled with a gh-aw release that includes this change, because compiled workflows pin the setup action version. Owners control the timing and can add `gen_ai_compat` in the same recompile.
- GenAI mode tracks experimental upstream conventions, so later releases may change its output again.
